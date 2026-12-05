package main

// 可写覆盖层（copy-on-write）：
// 挂载盘对程序表现为可写，但写入落到本地 overlay 目录，压缩包本体保持只读。
//   - 读：先 overlay，后压缩包
//   - 写：首次写时把压缩包里的原文件整个复制到 overlay，再改 overlay
//   - 删：压缩包里的文件用 .whiteout 标记隐藏；overlay 里的直接删
//
// overlay 根目录：%LOCALAPPDATA%\Mirbox\overlay\<盘符>\
// 想“恢复出厂”直接删这个目录即可。

import (
	"crypto/sha1"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/winfsp/cgofuse/fuse"
)

// ovFile：overlay 打开文件句柄，带路径供 Unlink 时按路径关闭。
type ovFile struct {
	f *os.File
	p string
}

func (f *stowFS) ovPath(p string) string {
	return filepath.Join(f.ovRoot, filepath.FromSlash(strings.TrimPrefix(p, "/")))
}

func (f *stowFS) ovWhitePath(p string) string {
	return filepath.Join(f.ovRoot, ".whiteout", filepath.FromSlash(strings.TrimPrefix(p, "/")))
}

func (f *stowFS) ovStat(p string, st *fuse.Stat_t) bool {
	if f.ovWhite[p] {
		return false
	}
	fi, err := os.Stat(f.ovPath(p))
	if err != nil {
		return false
	}
	*st = *statFromInfo(fi)
	return true
}

func statFromInfo(fi os.FileInfo) *fuse.Stat_t {
	st := &fuse.Stat_t{Nlink: 1, Blksize: 4096, Size: fi.Size(), Uid: 1001, Gid: 1001}
	mt := fuse.NewTimespec(fi.ModTime())
	st.Mtim, st.Ctim, st.Atim = mt, mt, mt
	if fi.IsDir() {
		st.Mode = fuse.S_IFDIR | 0777
		st.Size = 0
	} else {
		st.Mode = fuse.S_IFREG | 0777
	}
	return st
}

// ensureParents：在 overlay 里建好父目录。
func (f *stowFS) ensureParents(rel string) error {
	rel = strings.TrimPrefix(rel, "/")
	d := filepath.Dir(filepath.FromSlash(rel))
	if d == "." || d == "" {
		return nil
	}
	return os.MkdirAll(filepath.Join(f.ovRoot, d), 0777)
}

// copyUp：把压缩包里的原文件整体复制到 overlay（已存在则跳过）。
func (f *stowFS) copyUp(p string) error {
	if f.ovRoot == "" {
		return os.ErrInvalid
	}
	if fi, err := os.Stat(f.ovPath(p)); err == nil && !fi.IsDir() {
		return nil
	}
	n := f.lookup(p)
	if n == nil {
		return os.ErrNotExist
	}
	if n.Dir {
		return os.MkdirAll(f.ovPath(p), 0777)
	}
	if err := f.ensureParents(p); err != nil {
		logf("copyUp %s: parents %v", p, err)
		return err
	}
	data, err := f.readWhole(n)
	if err != nil {
		logf("copyUp %s: readWhole %v", p, err)
		return err
	}
	tmp := f.ovPath(p) + ".tmp"
	if err := os.MkdirAll(filepath.Dir(tmp), 0777); err != nil {
		return err
	}
	if err := os.WriteFile(tmp, data, 0777); err != nil {
		return err
	}
	return os.Rename(tmp, f.ovPath(p))
}

// readWhole：把一个归档节点整个读出来。
func (f *stowFS) readWhole(n *Node) ([]byte, error) {
	if n.Zip != nil {
		rc, err := n.Zip.Open()
		if err != nil {
			return nil, err
		}
		defer rc.Close()
		return io.ReadAll(rc)
	}
	out := make([]byte, 0, n.Size)
	buf := make([]byte, 1<<20)
	var off int64
	for int64(len(out)) < n.Size {
		want := int64(len(buf))
		if off+want > n.Size {
			want = n.Size - off
		}
		m, err := f.a.readAt(n, buf[:want], off)
		if m > 0 {
			out = append(out, buf[:m]...)
			off += int64(m)
		}
		if err != nil {
			return out, err
		}
		if m == 0 {
			break
		}
	}
	return out, nil
}

// ovOpen：打开 overlay 里的文件，返回句柄。
func (f *stowFS) ovOpen(p string, flags int, create bool) (int, uint64) {

	if create {
		if err := f.ensureParents(p); err != nil {
			return -fuse.EIO, 0
		}
	} else if err := f.copyUp(p); err != nil {
		if !os.IsNotExist(err) {
			logf("ovOpen %s: copyUp %v", p, err)
			return -fuse.EIO, 0
		}
		return -fuse.ENOENT, 0
	}
	flag := os.O_RDWR
	if flags&fuse.O_WRONLY != 0 && flags&fuse.O_RDWR == 0 {
		flag = os.O_WRONLY
	}
	if create {
		flag |= os.O_CREATE
	}
	if flags&fuse.O_TRUNC != 0 {
		flag |= os.O_TRUNC
	}
	fhFile, err := os.OpenFile(f.ovPath(p), flag, 0777)
	if err != nil {
		logf("ovOpen %s flags=%#x: open %v", p, flags, err)
		return -fuse.EIO, 0
	}
	f.ovMu.Lock()
	f.ovNext++
	fh := f.ovNext + 1000
	f.ovHandles[fh] = &ovFile{f: fhFile, p: f.ovPath(p)}
	f.ovMu.Unlock()
	return 0, fh
}

func (f *stowFS) ovHandle(fh uint64) *os.File {
	f.ovMu.Lock()
	defer f.ovMu.Unlock()
	if h := f.ovHandles[fh]; h != nil {
		return h.f
	}
	return nil
}

// closeByPath：关闭某 overlay 路径的所有打开句柄（Unlink/Rmdir 前调用，
// 否则 os.Remove 会因自身句柄未开 FILE_SHARE_DELETE 而失败）。
func (f *stowFS) closeByPath(p string) {
	full := f.ovPath(p)
	f.ovMu.Lock()
	defer f.ovMu.Unlock()
	for fh, h := range f.ovHandles {
		if h != nil && strings.EqualFold(h.p, full) {
			h.f.Close()
			delete(f.ovHandles, fh)
		}
	}
}

// ovOpenRO：只读打开 overlay 里已存在的文件，句柄进统一管理（随 Release 关闭）。
func (f *stowFS) ovOpenRO(p string) (int, uint64) {
	fhFile, err := os.Open(f.ovPath(p))
	if err != nil {
		return -fuse.ENOENT, 0
	}
	f.ovMu.Lock()
	f.ovNext++
	fh := f.ovNext + 1000
	f.ovHandles[fh] = &ovFile{f: fhFile, p: f.ovPath(p)}
	f.ovMu.Unlock()
	return 0, fh
}

// ovRead：从 overlay 文件读。
func (f *stowFS) ovRead(p string, buf []byte, ofst int64) (int, bool) {
	fh, err := os.Open(f.ovPath(p))
	if err != nil {
		return 0, false
	}
	defer fh.Close()
	n, _ := fh.ReadAt(buf, ofst)
	return n, true
}

// ovReaddir：把 overlay 目录项合并进归档目录，去掉白障。
func (f *stowFS) ovReaddir(p string, fill func(string, *fuse.Stat_t, int64) bool) {
	if f.ovRoot == "" {
		return
	}
	entries, err := os.ReadDir(f.ovPath(p))
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.Name() == ".whiteout" {
			continue
		}
		rel := strings.TrimSuffix(p, "/") + "/" + e.Name()
		if f.ovWhite[rel] {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		if !fill(e.Name(), statFromInfo(fi), 0) {
			return
		}
	}
}

// ovChildren：overlay 里某个目录的子项名集合（用于从归档列表里排除被覆盖的项）。
func (f *stowFS) ovChildren(p string) map[string]bool {
	out := map[string]bool{}
	entries, err := os.ReadDir(f.ovPath(p))
	if err != nil {
		return out
	}
	for _, e := range entries {
		if e.Name() == ".whiteout" {
			continue
		}
		out[e.Name()] = true
	}
	return out
}

func (f *stowFS) addWhite(p string) {
	f.ovMu.Lock()
	f.ovWhite[p] = true
	f.ovMu.Unlock()
	wp := f.ovWhitePath(p)
	os.MkdirAll(filepath.Dir(wp), 0777)
	os.WriteFile(wp, []byte("deleted\n"), 0644)
}

func (f *stowFS) removeWhite(p string) {
	f.ovMu.Lock()
	delete(f.ovWhite, p)
	f.ovMu.Unlock()
	os.Remove(f.ovWhitePath(p))
}

// ---- 覆盖写操作的 FUSE 回调 ----

func (f *stowFS) Create(p string, flags int, mode uint32) (int, uint64) {

	return f.ovOpen(p, flags, true)
}

func (f *stowFS) Write(p string, buf []byte, ofst int64, fh uint64) int {

	h := f.ovHandle(fh)
	if h == nil {
		code, nfh := f.ovOpen(p, fuse.O_RDWR, true)
		if code != 0 {
			return code
		}
		fh = nfh
		h = f.ovHandle(fh)
		if h == nil {
			return -fuse.EIO
		}
	}
	n, err := h.WriteAt(buf, ofst)
	if err != nil {
		return -fuse.EIO
	}
	return n
}

func (f *stowFS) Truncate(p string, size int64, fh uint64) int {
	if f.ovRoot == "" {
		return -fuse.EROFS
	}
	if err := f.copyUp(p); err != nil && !os.IsNotExist(err) {
		return -fuse.EIO
	}
	if err := os.Truncate(f.ovPath(p), size); err != nil {
		return -fuse.EIO
	}
	return 0
}

func (f *stowFS) Unlink(p string) int {
	logf("UNLINK %s", p)
	if f.ovRoot == "" {
		return -fuse.EROFS
	}
	f.closeByPath(p)
	if fi, err := os.Stat(f.ovPath(p)); err == nil && !fi.IsDir() {
		if err := os.Remove(f.ovPath(p)); err != nil {
			logf("UNLINK %s: remove %v", p, err)
			return -fuse.EIO
		}
		logf("UNLINK %s: overlay removed", p)
	}
	if n := f.lookup(p); n != nil && !n.Dir {
		f.addWhite(p)
	}
	return 0
}

func (f *stowFS) Rename(oldp, newp string) int {
	if f.ovRoot == "" {
		return -fuse.EROFS
	}
	if err := f.copyUp(oldp); err != nil {
		if os.IsNotExist(err) {
			return -fuse.ENOENT
		}
		return -fuse.EIO
	}
	if err := f.ensureParents(newp); err != nil {
		return -fuse.EIO
	}
	// 目标若在归档里已存在，清掉它的白障让 overlay 版本生效
	if n := f.lookup(newp); n != nil {
		f.removeWhite(newp)
	}
	f.closeByPath(oldp)
	if err := os.Rename(f.ovPath(oldp), f.ovPath(newp)); err != nil {
		logf("RENAME %s -> %s: %v", oldp, newp, err)
		return -fuse.EIO
	}
	// 归档里的旧路径要用白障隐藏
	if n := f.lookup(oldp); n != nil {
		f.addWhite(oldp)
	}
	return 0
}

func (f *stowFS) Mkdir(p string, mode uint32) int {
	if f.ovRoot == "" {
		return -fuse.EROFS
	}
	if err := os.MkdirAll(f.ovPath(p), 0777); err != nil {
		return -fuse.EIO
	}
	return 0
}

func (f *stowFS) Rmdir(p string) int {
	if f.ovRoot == "" {
		return -fuse.EROFS
	}
	os.Remove(f.ovPath(p))
	if n := f.lookup(p); n != nil && n.Dir {
		f.addWhite(p)
	}
	return 0
}

func (f *stowFS) Chmod(p string, mode uint32) int            { return 0 }
func (f *stowFS) Chown(p string, uid, gid uint32) int        { return 0 }
func (f *stowFS) Utimens(p string, tmsp []fuse.Timespec) int { return 0 }

// ovMergeNames：合并归档子项与 overlay 子项（去白障），排序后回调。
func (f *stowFS) ovMergeNames(p string, base map[string]*Node, fill func(string, *fuse.Stat_t, int64) bool) {
	names := map[string]bool{}
	for k := range base {
		names[k] = true
	}
	for k := range f.ovChildren(p) {
		names[k] = true
	}
	list := make([]string, 0, len(names))
	for k := range names {
		rel := strings.TrimSuffix(p, "/") + "/" + k
		if f.ovWhite[rel] {
			continue
		}
		list = append(list, k)
	}
	sort.Strings(list)
	for _, k := range list {
		rel := strings.TrimSuffix(p, "/") + "/" + k
		var st *fuse.Stat_t
		if fi, err := os.Stat(f.ovPath(rel)); err == nil {
			st = statFromInfo(fi)
		} else if n := base[k]; n != nil {
			st = attr(n)
		}
		if st == nil {
			continue
		}
		if !fill(k, st, 0) {
			return
		}
	}
}

// initOverlay2：按压缩包路径哈希建覆盖层，换盘符挂载也能沿用同一份写入。
func (f *stowFS) initOverlay2(src string) {
	h := sha1.Sum([]byte(strings.ToLower(filepath.Clean(src))))
	key := hex.EncodeToString(h[:])[:12]
	root := filepath.Join(dataDir(), "overlay", key)
	if os.MkdirAll(root, 0755) != nil {
		return
	}
	f.ovRoot = root
	f.ovWhite = map[string]bool{}
	f.ovHandles = map[uint64]*ovFile{}
	whDir := filepath.Join(root, ".whiteout")
	filepath.Walk(whDir, func(p string, info os.FileInfo, err error) error {
		if err != nil || info == nil || info.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(whDir, p)
		f.ovWhite["/"+filepath.ToSlash(rel)] = true
		return nil
	})
}
