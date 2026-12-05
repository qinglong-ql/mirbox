package main

/*
Mirbox — 轻量级只读归档挂载工具

  ZIP / TAR / TAR.GZ / GZ / BZ2 : Go 原生，按需读（ZIP 带块级缓存，随机读不重解压）
  7Z / XZ / RAR / CAB          : 7-Zip CLI，按单个文件按需提取（不整包解压）
  ISO / VHD / VHDX / WIM       : 本版未实现（请用资源管理器右键「装载」）

挂载由 WinFsp（用户态文件系统）提供，进程常驻；卸载走 -u / -U。
*/

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/bzip2"
	"compress/gzip"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"
	"unsafe"

	"github.com/winfsp/cgofuse/fuse"
)

// ---------------- win32 ----------------

var (
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	user32   = syscall.NewLazyDLL("user32.dll")
	advapi32 = syscall.NewLazyDLL("advapi32.dll")

	procGetLogicalDrives = kernel32.NewProc("GetLogicalDrives")
	procOpenProcess      = kernel32.NewProc("OpenProcess")
	procCloseHandle      = kernel32.NewProc("CloseHandle")
	procMessageBoxW      = user32.NewProc("MessageBoxW")
	procGetConsoleWindow = kernel32.NewProc("GetConsoleWindow")
	procAttachConsole    = kernel32.NewProc("AttachConsole")

	pRegOpenKeyEx = advapi32.NewProc("RegOpenKeyExW")
	pRegDeleteKey = advapi32.NewProc("RegDeleteKeyW")
	pRegCloseKey  = advapi32.NewProc("RegCloseKey")

	pShellExecuteW       = shell32.NewProc("ShellExecuteW")
	pMoveFileExW         = kernel32.NewProc("MoveFileExW")
	pOpenProcessToken    = advapi32.NewProc("OpenProcessToken")
	pGetTokenInformation = advapi32.NewProc("GetTokenInformation")
)

// 双击运行时没有控制台；从 cmd 运行时把父进程控制台接回来，保证 CLI 输出可见
func attachParentConsole() {
	const attachParentProcess = ^uintptr(0) // (DWORD)-1
	if r, _, _ := procAttachConsole.Call(attachParentProcess); r != 0 {
		if f, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0); err == nil {
			os.Stdout = f
			os.Stderr = f
		}
	}
}

func hasConsole() bool {
	h, _, _ := procGetConsoleWindow.Call()
	return h != 0
}

func logicalDrivesMask() uint32 {
	r, _, _ := procGetLogicalDrives.Call()
	return uint32(r)
}

func pidAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	const PROCESS_QUERY_LIMITED_INFORMATION = 0x1000
	h, _, _ := procOpenProcess.Call(uintptr(PROCESS_QUERY_LIMITED_INFORMATION), 0, uintptr(pid))
	if h == 0 {
		return false
	}
	procCloseHandle.Call(h)
	return true
}

func msgBox(title, text string) {
	t, _ := syscall.UTF16PtrFromString(title)
	m, _ := syscall.UTF16PtrFromString(text)
	procMessageBoxW.Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), 0x40)
}

// msgBoxYesNo：MB_YESNO | MB_ICONQUESTION，返回是否点了「是」。
func msgBoxYesNo(title, text string) bool {
	t, _ := syscall.UTF16PtrFromString(title)
	m, _ := syscall.UTF16PtrFromString(text)
	r, _, _ := procMessageBoxW.Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), 0x04|0x20)
	return r == 6 // IDYES
}

// isPortable：便携版目录里带 portable.txt 标记。
func isPortable() bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	_, err = os.Stat(filepath.Join(filepath.Dir(exe), "portable.txt"))
	return err == nil
}

// portableRegistered：右键菜单 CLSID 是否指向「当前目录」的 MirboxMenu.dll。
func portableRegistered() bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	dll := filepath.Join(filepath.Dir(exe), "MirboxMenu.dll")
	cur := regQueryDefault(`HKCU\Software\Classes\CLSID\{8F3C9D64-2B5E-4F80-AC7B-4D9E6F3A2B13}\InprocServer32`)
	mount := regQuery(`HKCU\Software\Classes\*\shell\MirboxECMount`, "ExplorerCommandHandler")
	return strings.EqualFold(cur, dll) && mount != ""
}

// ---------------- 日志 / 数据目录 ----------------

func dataDir() string {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		base = os.TempDir()
	}
	d := filepath.Join(base, "Mirbox")
	os.MkdirAll(d, 0755)
	return d
}

var logMu sync.Mutex

func logf(format string, a ...any) {
	logMu.Lock()
	defer logMu.Unlock()
	f, err := os.OpenFile(filepath.Join(dataDir(), "mirbox.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s %s\n", time.Now().Format("2006-01-02 15:04:05"), fmt.Sprintf(format, a...))
}

func lastError(msg string) {
	os.WriteFile(filepath.Join(dataDir(), "last-error.txt"), []byte(msg), 0644)
	logf("ERROR %s", msg)
}

// ---------------- 挂载记录 ----------------

type Record struct {
	Drive  string    `json:"drive"`
	Source string    `json:"source"`
	Engine string    `json:"engine"`
	PID    int       `json:"pid"`
	Cache  string    `json:"cache"`
	At     time.Time `json:"at"`
}

var recMu sync.Mutex

func recordsPath() string { return filepath.Join(dataDir(), "mounts.json") }

func loadRecords() []Record {
	recMu.Lock()
	defer recMu.Unlock()
	return loadRecordsLocked()
}

func loadRecordsLocked() []Record {
	b, err := os.ReadFile(recordsPath())
	if err != nil {
		return nil
	}
	var rs []Record
	if json.Unmarshal(b, &rs) != nil {
		return nil
	}
	// 剔掉死进程
	out := rs[:0]
	for _, r := range rs {
		if pidAlive(r.PID) {
			out = append(out, r)
		}
	}
	return out
}

func saveRecordsLocked(rs []Record) {
	b, _ := json.MarshalIndent(rs, "", "  ")
	tmp := recordsPath() + ".tmp"
	os.WriteFile(tmp, b, 0644)
	os.Rename(tmp, recordsPath())
}

func upsertRecord(r Record) {
	recMu.Lock()
	defer recMu.Unlock()
	rs := loadRecordsLocked()
	for i := range rs {
		if strings.EqualFold(rs[i].Drive, r.Drive) {
			rs[i] = r
			saveRecordsLocked(rs)
			return
		}
	}
	saveRecordsLocked(append(rs, r))
}

func dropRecord(drive string) {
	recMu.Lock()
	defer recMu.Unlock()
	rs := loadRecordsLocked()
	out := rs[:0]
	for _, r := range rs {
		if !strings.EqualFold(r.Drive, drive) {
			out = append(out, r)
		}
	}
	saveRecordsLocked(out)
}

func findRecord(drive string) *Record {
	for _, r := range loadRecords() {
		if strings.EqualFold(strings.TrimSuffix(r.Drive, ":"), strings.TrimSuffix(drive, ":")) {
			rr := r
			return &rr
		}
	}
	return nil
}

func findRecordBySource(src string) *Record {
	for _, r := range loadRecords() {
		if strings.EqualFold(r.Source, src) {
			rr := r
			return &rr
		}
	}
	return nil
}

// ---------------- 树 ----------------

type Node struct {
	Name string
	Dir  bool
	Size int64
	Mod  time.Time

	kids map[string]*Node

	// zip / tar / 7z 各自的取数信息
	Zip *zip.File
	Off int64
	Raw string
}

func newDir(name string) *Node { return &Node{Name: name, Dir: true, kids: map[string]*Node{}} }

// safeRel 拒绝绝对路径、盘符、以及任何 .. 逃逸
func safeRel(p string) (string, bool) {
	p = strings.ReplaceAll(p, "\\", "/")
	p = strings.TrimPrefix(p, "./")
	if p == "" || p == "." || p == "/" {
		return "", false
	}
	if strings.HasPrefix(p, "/") || strings.Contains(p, ":") {
		return "", false
	}
	c := path.Clean(p)
	if c == "." || c == ".." || strings.HasPrefix(c, "../") {
		return "", false
	}
	for _, seg := range strings.Split(c, "/") {
		if seg == ".." || seg == "" {
			return "", false
		}
	}
	return c, true
}

func (a *Archive) ensureDir(p string) *Node {
	cur := a.Root
	if p == "" {
		return cur
	}
	for _, seg := range strings.Split(p, "/") {
		nxt := cur.kids[seg]
		if nxt == nil {
			nxt = newDir(seg)
			cur.kids[seg] = nxt
		}
		if !nxt.Dir { // 同名文件先出现，退化处理
			return cur
		}
		cur = nxt
	}
	return cur
}

func (a *Archive) addNode(p string, n *Node) {
	dir, base := path.Split(p)
	d := a.ensureDir(strings.TrimSuffix(dir, "/"))
	if base == "" {
		return
	}
	if ex := d.kids[base]; ex != nil && ex.Dir && n.Dir {
		return
	}
	d.kids[base] = n
}

// ---------------- Archive ----------------

type Archive struct {
	Path   string
	Kind   string // zip | tar | seven
	Root   *Node
	Engine string

	zr      *zip.ReadCloser
	tarFile *os.File

	cacheDir string
	mu       sync.Mutex
	open     map[string]io.ReadSeeker // zip: 复用的 entry reader
	spool    map[string]string        // seven: 已提取到本地的文件
	jobs     map[string]*sevenJob      // seven: 边解压边读的任务
	seven    string

	Password  string // 加密包密码，仅内存
	Encrypted bool   // 列表/标志位检测到加密
	DictMB    int    // 7z 列表里的字典大小（MB），用于提示解压内存

	rejected int
}

func (a *Archive) close() {
	a.closeSevenJobs()
	if a.zr != nil {
		a.zr.Close()
	}
	if a.tarFile != nil {
		a.tarFile.Close()
	}
	if a.cacheDir != "" {
		cacheForgetDir(a.cacheDir)
		os.RemoveAll(a.cacheDir)
	}
}

func openArchivePw(p, pw string) (*Archive, error) {
	a := &Archive{Path: p, Root: newDir(""), open: map[string]io.ReadSeeker{}, spool: map[string]string{}, Password: pw}
	low := strings.ToLower(filepath.Base(p))

	switch {
	case strings.HasSuffix(low, ".mb"):
		payload, method, err := unwrapMB(p)
		if err != nil {
			return nil, err
		}
		if method == mbLzma2 {
			a.Path = payload
			a.Kind, a.Engine = "seven", "MB · LZMA2（按需提取）"
			if err := a.indexSeven(); err != nil {
				return nil, err
			}
			if a.Encrypted && a.Password == "" {
				return nil, errNeedPassword
			}
			// .mb 是镜匣自己的容器：整包解到缓存再挂。
			// 以前按需逐文件起 7z：资源管理器浏览一个 28 个文件的目录就触发了 300+ 次
			// 引擎启停（每次重解固实块、加密包要 730MB 内存），表现为「镜匣压缩引擎」
			// 反复开关、盘符像卡死。整包只解一次，之后所有读取都是本地文件。
			var total int64
			walk(a.Root, func(n *Node) {
				if !n.Dir {
					total += n.Size
				}
			})
			if total <= 24<<30 {
				dir := filepath.Join(dataDir(), "cache", fmt.Sprintf("%s-%d", filepath.Base(p), os.Getpid()))
				os.MkdirAll(dir, 0755)
				logf("%s: 整包解压到缓存（解出约 %dMB）", filepath.Base(p), total>>20)
				if err := a.extractSevenAll(dir); err != nil {
					os.RemoveAll(dir)
					return nil, err
				}
				os.Remove(payload)
				os.Remove(filepath.Dir(payload)) // mb-<pid> 空目录
				a.cacheDir = dir
				a.Root = newDir("")
				a.Kind, a.Engine = "dir", "MB · LZMA2（已解到缓存）"
				a.indexDir(dir)
			}
		} else {
			dir := filepath.Join(dataDir(), "cache", fmt.Sprintf("%s-%d", filepath.Base(p), os.Getpid()))
			os.MkdirAll(dir, 0755)
			if err := extractZpaq(context.Background(), payload, dir); err != nil {
				return nil, err
			}
			a.cacheDir = dir
			a.Kind, a.Engine = "dir", "MB · ZPAQ（最大压缩，已解到缓存）"
			a.indexDir(dir)
			os.Remove(payload)
		}
	case strings.HasSuffix(low, ".zip"):
		if err := a.indexZip(); err != nil {
			return nil, err
		}
		if a.Encrypted {
			// archive/zip 不支持解密：改道 7-Zip 引擎按需提取（ZipCrypto/AES 都支持）
			if pw == "" {
				a.close()
				return nil, errNeedPassword
			}
			if err := verifyPassword(a.Path, pw); err != nil {
				a.close()
				return nil, err
			}
			a.zr.Close()
			a.zr, a.Root, a.rejected = nil, newDir(""), 0
			a.Kind, a.Engine = "seven", "7-Zip 按需提取（加密 zip）"
			if err := a.indexSeven(); err != nil {
				return nil, err
			}
		} else {
			a.Kind, a.Engine = "zip", "ZIP 原生（块缓存）"
		}
	case strings.HasSuffix(low, ".tar"):
		a.Kind, a.Engine = "tar", "TAR 原生流式（不落盘）"
		if err := a.indexTar(p); err != nil {
			return nil, err
		}
	case strings.HasSuffix(low, ".tar.gz"), strings.HasSuffix(low, ".tgz"):
		a.Kind, a.Engine = "tar", "TAR.GZ 解压索引（流式格式）"
		if err := a.indexTarGz(p); err != nil {
			return nil, err
		}
	case strings.HasSuffix(low, ".gz"):
		a.Kind, a.Engine = "gz", "GZIP 单文件"
		if err := a.indexGz(p); err != nil {
			return nil, err
		}
	case strings.HasSuffix(low, ".bz2"):
		a.Kind, a.Engine = "bz2", "BZIP2 单文件"
		if err := a.indexBz2(p); err != nil {
			return nil, err
		}
	case strings.HasSuffix(low, ".cue"):
		iso, err := a.convertDisc(p)
		if err != nil {
			return nil, err
		}
		a.Path = iso
		a.Kind, a.Engine = "seven", "CUE/BIN（已转 ISO）"
		if err := a.indexSeven(); err != nil {
			return nil, err
		}
		if err := a.checkEncrypted(); err != nil {
			return nil, err
		}
	case strings.HasSuffix(low, ".bin"):
		cue := strings.TrimSuffix(p, filepath.Ext(p)) + ".cue"
		if _, err := os.Stat(cue); err != nil {
			cue = findCueForBin(p)
		}
		if cue == "" {
			return nil, fmt.Errorf(".bin 需要同名的 .cue 才能确定扇区格式；如果是标准 ISO 数据，把扩展名改成 .iso 再挂")
		}
		iso, err := a.convertDisc(cue)
		if err != nil {
			return nil, err
		}
		a.Path = iso
		a.Kind, a.Engine = "seven", "CUE/BIN（已转 ISO）"
		if err := a.indexSeven(); err != nil {
			return nil, err
		}
		if err := a.checkEncrypted(); err != nil {
			return nil, err
		}
	case strings.HasSuffix(low, ".7z"), strings.HasSuffix(low, ".xz"),
		strings.HasSuffix(low, ".rar"), strings.HasSuffix(low, ".cab"),
		strings.HasSuffix(low, ".iso"), strings.HasSuffix(low, ".wim"),
		strings.HasSuffix(low, ".001"),
		// 虚拟磁盘 / 光盘镜像：7-Zip 26 的 7z.dll 原生支持，按需读出里面的文件
		strings.HasSuffix(low, ".vhd"), strings.HasSuffix(low, ".vhdx"),
		strings.HasSuffix(low, ".vdi"), strings.HasSuffix(low, ".vmdk"),
		strings.HasSuffix(low, ".dmg"), strings.HasSuffix(low, ".qcow"),
		strings.HasSuffix(low, ".qcow2"), strings.HasSuffix(low, ".img"):
		a.Kind, a.Engine = "seven", "7-Zip 按需提取"
		if err := a.indexSeven(); err != nil {
			return nil, err
		}
		if err := a.checkEncrypted(); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("不支持的格式: %s", filepath.Ext(p))
	}
	if a.rejected > 0 {
		logf("%s: 拒绝 %d 个非法路径条目（绝对路径 / .. 逃逸）", p, a.rejected)
	}
	return a, nil
}

func (a *Archive) indexZip() error {
	zr, err := zip.OpenReader(a.Path)
	if err != nil {
		return fmt.Errorf("不是有效的 ZIP: %w", err)
	}
	a.zr = zr
	for _, f := range zr.File {
		if zipEntryEncrypted(f) {
			a.Encrypted = true
		}
		name := decodeANSI(f.Name)
		rel, ok := safeRel(name)
		if !ok {
			a.rejected++
			continue
		}
		if strings.HasSuffix(name, "/") || f.FileInfo().IsDir() {
			a.ensureDir(rel)
			continue
		}
		a.addNode(rel, &Node{Name: path.Base(rel), Size: int64(f.UncompressedSize64), Mod: f.Modified, Zip: f})
	}
	return nil
}

// zipEntryEncrypted：识别三种加密形态，避免漏检后「挂载成功但直读失败」。
//   1. 通用位 0（ZipCrypto / 传统加密）
//   2. 通用位 6（strong encryption，AES 常同时置位）
//   3. 压缩方法 99 或 extra field 0x9901（WinZip AES，部分工具不置通用位）
func zipEntryEncrypted(f *zip.File) bool {
	if f.Flags&0x1 != 0 || f.Flags&0x40 != 0 {
		return true
	}
	if f.Method == 99 {
		return true
	}
	for i := 0; i+4 <= len(f.Extra); {
		id := binary.LittleEndian.Uint16(f.Extra[i:])
		sz := int(binary.LittleEndian.Uint16(f.Extra[i+2:]))
		if i+4+sz > len(f.Extra) {
			break
		}
		if id == 0x9901 {
			return true
		}
		i += 4 + sz
	}
	return false
}

// tailBuf：只保留最后 N 字节。7z 对几万个文件的列表/校验输出可能上百 MB，
// 以前用 cmd.Output() 会把整段留在内存里，这里换成环形尾部缓冲。
type tailBuf struct {
	buf []byte
	max int
}

func (t *tailBuf) Write(p []byte) (int, error) {
	if t.max <= 0 {
		t.max = 4096
	}
	t.buf = append(t.buf, p...)
	if len(t.buf) > t.max {
		t.buf = append(t.buf[:0], t.buf[len(t.buf)-t.max:]...)
	}
	return len(p), nil
}

func (t *tailBuf) String() string { return string(t.buf) }

var procMultiByteToWideChar = kernel32.NewProc("MultiByteToWideChar")

// decodeANSI：没打 UTF-8 标记的字节按 ANSI 码页转码（中文系统即 GBK）。
// ZIP 文件名、reg.exe 输出都走这里：非法 UTF-8 会被 WinFsp 丢弃或显示成乱码。
func decodeANSI(raw string) string {
	if utf8.ValidString(raw) {
		return raw
	}
	b := []byte(raw)
	for _, cp := range []uintptr{936, 0} { // 先 GBK，再系统 ANSI
		n, _, _ := procMultiByteToWideChar.Call(cp, 8 /*MB_ERR_INVALID_CHARS*/, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), 0, 0)
		if n == 0 {
			continue
		}
		buf := make([]uint16, n)
		r, _, _ := procMultiByteToWideChar.Call(cp, 8, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), uintptr(unsafe.Pointer(&buf[0])), n)
		if r > 0 {
			return syscall.UTF16ToString(buf)
		}
	}
	return raw
}

func (a *Archive) indexTar(file string) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	a.tarFile = f
	_, err = a.scanTar(f)
	return err
}

func (a *Archive) scanTar(f *os.File) (int64, error) {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return 0, err
	}
	br := &countReader{r: f}
	tr := tar.NewReader(br)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return br.n, err
		}
		rel, ok := safeRel(h.Name)
		if !ok {
			a.rejected++
			io.Copy(io.Discard, tr)
			continue
		}
		if h.Typeflag == tar.TypeDir {
			a.ensureDir(rel)
			continue
		}
		if h.Typeflag != tar.TypeReg && h.Typeflag != tar.TypeRegA {
			io.Copy(io.Discard, tr)
			continue
		}
		off := br.n // 数据起始（countReader 已含 512 头）
		a.addNode(rel, &Node{Name: path.Base(rel), Size: h.Size, Mod: h.ModTime, Off: off})
		if _, err := io.Copy(io.Discard, tr); err != nil {
			return br.n, err
		}
	}
	return br.n, nil
}

type countReader struct {
	r io.Reader
	n int64
}

func (c *countReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

func (a *Archive) indexTarGz(file string) error {
	in, err := os.Open(file)
	if err != nil {
		return err
	}
	defer in.Close()
	gz, err := gzip.NewReader(in)
	if err != nil {
		return err
	}
	defer gz.Close()

	a.cacheDir = filepath.Join(dataDir(), "cache", fmt.Sprintf("%s-%d", filepath.Base(file), os.Getpid()))
	os.MkdirAll(a.cacheDir, 0755)
	tmp := filepath.Join(a.cacheDir, "inner.tar")
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, gz); err != nil {
		out.Close()
		return err
	}
	out.Close()
	f, err := os.Open(tmp)
	if err != nil {
		return err
	}
	a.tarFile = f
	_, err = a.scanTar(f)
	return err
}

// 单文件 gz：靠尾部 ISIZE 拿大小（<4GB 准确），首次读取时解压到缓存
func (a *Archive) indexGz(file string) error {
	st, err := os.Stat(file)
	if err != nil {
		return err
	}
	var size int64
	if st.Size() >= 4 {
		buf := make([]byte, 4)
		f, err := os.Open(file)
		if err == nil {
			f.ReadAt(buf, st.Size()-4)
			f.Close()
			size = int64(binary.LittleEndian.Uint32(buf))
		}
	}
	name := strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
	a.cacheDir = filepath.Join(dataDir(), "cache", fmt.Sprintf("%s-%d", filepath.Base(file), os.Getpid()))
	os.MkdirAll(a.cacheDir, 0755)
	a.addNode(name, &Node{Name: name, Size: size, Mod: st.ModTime(), Raw: name})
	return nil
}

func (a *Archive) indexBz2(file string) error {
	in, err := os.Open(file)
	if err != nil {
		return err
	}
	defer in.Close()
	a.cacheDir = filepath.Join(dataDir(), "cache", fmt.Sprintf("%s-%d", filepath.Base(file), os.Getpid()))
	os.MkdirAll(a.cacheDir, 0755)
	name := strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
	tmp := filepath.Join(a.cacheDir, "_"+name)
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, bzip2.NewReader(in)); err != nil {
		out.Close()
		return err
	}
	out.Close()
	st, _ := os.Stat(tmp)
	a.spool[name] = tmp
	a.addNode(name, &Node{Name: name, Size: st.Size(), Mod: st.ModTime(), Raw: name})
	return nil
}

// 压缩用：优先随包引擎（任务管理器显示「镜匣压缩引擎」，且不依赖系统装没装 7-Zip）
func find7zCreate() string {
	return find7z()
}

func find7z() string {
	// 随包 Mirbox7z.exe + 7z.dll 是完整版分体构建（格式/编码与系统 7-Zip 26.02 完全一致），
	// 优先用它：进程名统一为「镜匣压缩引擎」，也避免依赖系统 7-Zip。系统版仅作兜底。
	if p := os.Getenv("MIRBOX_7Z"); p != "" {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	var cands []string
	if exe, err := os.Executable(); err == nil {
		d := filepath.Dir(exe)
		cands = append(cands, filepath.Join(d, "Mirbox7z.exe"), filepath.Join(d, "7z.exe"))
	}
	cands = append(cands,
		`C:\Program Files\7-Zip\7z.exe`,
		`C:\Program Files (x86)\7-Zip\7z.exe`,
	)
	for _, c := range cands {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	if p, err := exec.LookPath("7z"); err == nil {
		return p
	}
	return ""
}

func (a *Archive) indexSeven() error {
	a.seven = find7z()
	if a.seven == "" {
		return errors.New("需要 7-Zip CLI：请把 7z.exe 放在程序同目录，或安装 7-Zip")
	}
	args := []string{"l", "-slt", "-sccUTF-8", "-bd"}
	if a.Password != "" {
		args = append(args, "-p"+a.Password)
	}
	args = append(args, a.Path)
	cmd := exec.Command(a.seven, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}

	var outTail, errTail tailBuf
	outTail.max, errTail.max = 4096, 8192
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	cmd.Stderr = &errTail
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("启动 7-Zip 失败: %v", err)
	}

	// 流式解析：几万条目的列表也不整段进内存
	first := true
	var block []string
	flush := func() {
		if len(block) == 0 {
			return
		}
		fields := map[string]string{}
		for _, line := range block {
			if i := strings.Index(line, " = "); i > 0 {
				fields[strings.TrimSpace(line[:i])] = strings.TrimSpace(line[i+3:])
			}
		}
		block = block[:0]
		raw, ok := fields["Path"]
		if !ok || raw == "" {
			return
		}
		if first && strings.HasSuffix(raw, filepath.Ext(a.Path)) { // 归档自身那条
			first = false
			return
		}
		first = false
		size, _ := strconv.ParseInt(fields["Size"], 10, 64)
		mod := time.Now()
		if s := fields["Modified"]; s != "" {
			if t, e := time.Parse("2006-01-02 15:04:05", s); e == nil {
				mod = t
			}
		}
		rel, ok := safeRel(raw)
		if !ok {
			a.rejected++
			return
		}
		if fields["Encrypted"] == "+" {
			a.Encrypted = true
		}
		if m := fields["Method"]; m != "" {
			if i := strings.Index(m, ":"); i > 0 {
				d := 0
				for _, c := range m[i+1:] {
					if c < '0' || c > '9' {
						break
					}
					d = d*10 + int(c-'0')
				}
				if d > a.DictMB {
					a.DictMB = d
				}
			}
		}
		if fields["Folder"] == "+" || strings.Contains(fields["Attributes"], "D") || strings.HasSuffix(raw, "\\") || strings.HasSuffix(raw, "/") {
			a.ensureDir(rel)
			return
		}
		a.addNode(rel, &Node{Name: path.Base(rel), Size: size, Mod: mod, Raw: raw})
	}

	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		outTail.Write([]byte(line))
		outTail.Write([]byte("\n"))
		if line == "" {
			flush()
			continue
		}
		block = append(block, line)
	}
	flush()
	waitErr := cmd.Wait()
	if waitErr != nil {
		msg := strings.ToLower(outTail.String() + errTail.String())
		if a.Password == "" {
			// 加密头的 7z/rar 不给密码列不出目录
			return errNeedPassword
		}
		if strings.Contains(msg, "wrong password") {
			return errWrongPassword
		}
		return fmt.Errorf("7-Zip 无法读取该文件（RAR/CAB 需要完整版 7-Zip）: %v", waitErr)
	}
	if a.DictMB >= 256 {
		// LZMA/LZMA2 解压必须分配等于字典大小的内存，这是格式固有开销，只能提示
		a.Engine += fmt.Sprintf("（解压约需 %dMB 内存）", a.DictMB)
		logf("%s: 字典 %dMB，解压引擎会占用相近内存", filepath.Base(a.Path), a.DictMB)
	}
	return nil
}

// ---------------- .mb 容器 ----------------
// 格式: "MBX1" + 1 字节方法 + 3 字节保留 + 裸归档载荷

const mbMagic = "MBX1"

const (
	mbZpaq  byte = 1 // zpaq -m5，极限档：最省空间但慢，仅手动选择
	mbLzma2 byte = 2 // 7-Zip LZMA2，默认档：快且比 zip 小
)

func findZpaq() string {
	var cands []string
	if exe, err := os.Executable(); err == nil {
		d := filepath.Dir(exe)
		cands = append(cands, filepath.Join(d, "MirboxZpaq.exe"), filepath.Join(d, "zpaq.exe"), filepath.Join(d, "zpaq64.exe"))
	}
	cands = append(cands, `C:\Program Files\zpaq\zpaq.exe`, `C:\Program Files\zpaq\zpaq64.exe`)
	for _, c := range cands {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	if p, err := exec.LookPath("zpaq"); err == nil {
		return p
	}
	return ""
}

func wrapMB(payload string, method byte, out string) error {
	in, err := os.Open(payload)
	if err != nil {
		return err
	}
	defer in.Close()
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	defer f.Close()
	hdr := []byte(mbMagic)
	hdr = append(hdr, method, 0, 0, 0)
	if _, err := f.Write(hdr); err != nil {
		return err
	}
	_, err = io.Copy(f, in)
	return err
}

// unwrapMB 把载荷落到临时文件，返回 (路径, 方法)
func unwrapMB(src string) (string, byte, error) {
	f, err := os.Open(src)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	hdr := make([]byte, 8)
	if _, err := io.ReadFull(f, hdr); err != nil {
		return "", 0, errors.New("不是 Mirbox 文件（头太短）")
	}
	if string(hdr[:4]) != mbMagic {
		return "", 0, errors.New("不是 Mirbox 文件（签名不符）")
	}
	dir := filepath.Join(dataDir(), "cache", fmt.Sprintf("mb-%d", os.Getpid()))
	os.MkdirAll(dir, 0755)
	dst := filepath.Join(dir, "payload.bin")
	out, err := os.Create(dst)
	if err != nil {
		return "", 0, err
	}
	defer out.Close()
	if _, err := io.Copy(out, f); err != nil {
		return "", 0, err
	}
	return dst, hdr[4], nil
}

// extractSevenAll：把整个 7z 载荷一次解到 dst（.mb 挂载用）。
// 密码错时返回 errWrongPassword，让上层重新弹密码框。
func (a *Archive) extractSevenAll(dst string) error {
	if a.seven == "" {
		a.seven = find7z()
	}
	if a.seven == "" {
		return errors.New("需要 7-Zip CLI：请把 7z.exe 放在程序同目录，或安装 7-Zip")
	}
	args := []string{"x", "-y", "-sccUTF-8", "-bd", "-o" + dst}
	if a.Password != "" {
		args = append(args, "-p"+a.Password)
	}
	args = append(args, a.Path)
	cmd := exec.Command(a.seven, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	var tail tailBuf
	tail.max = 4096
	cmd.Stdout, cmd.Stderr = &tail, &tail
	if err := cmd.Run(); err != nil {
		msg := strings.ToLower(tail.String())
		if strings.Contains(msg, "wrong password") || strings.Contains(msg, "密码不正确") ||
			strings.Contains(msg, "can not open encrypted") {
			return errWrongPassword
		}
		return fmt.Errorf("7-Zip 解压失败: %v %s", err, strings.TrimSpace(tail.String()))
	}
	return nil
}

func extractZpaq(ctx context.Context, payload, dst string) error {
	z := findZpaq()
	if z == "" {
		return errors.New("缺少 MirboxZpaq.exe：ZPAQ 格式的 .mb 需要它解压（放同目录即可）")
	}
	cmd := exec.CommandContext(ctx, z, "x", payload, "-to", dst, "-force")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("zpaq 解压失败: %v %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// indexDir 把已解压目录建成树，读的时候直接 ReadAt
func (a *Archive) indexDir(root string) {
	filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil || p == root {
			return nil
		}
		rel, e := filepath.Rel(root, p)
		if e != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if info.IsDir() {
			a.ensureDir(rel)
		} else {
			a.addNode(rel, &Node{Name: info.Name(), Size: info.Size(), Mod: info.ModTime(), Raw: p})
		}
		return nil
	})
}

// readAt 读取 [off, off+len(buf))；zip 走 per-handle 的流式读（见 zipHandle）
func (a *Archive) readAt(n *Node, buf []byte, off int64) (int, error) {
	switch a.Kind {
	case "tar":
		return a.tarFile.ReadAt(buf, n.Off+off)
	case "dir":
		f, err := os.Open(n.Raw)
		if err != nil {
			return 0, err
		}
		defer f.Close()
		return f.ReadAt(buf, off)
	case "gz", "bz2":
		p, err := a.spoolFile(n)
		if err != nil {
			return 0, err
		}
		f, err := os.Open(p)
		if err != nil {
			return 0, err
		}
		defer f.Close()
		return f.ReadAt(buf, off)
	case "seven":
		return a.readSeven(n, buf, off)
	}
	return 0, errors.New("未知引擎")
}

func (a *Archive) spoolFile(n *Node) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if p, ok := a.spool[n.Raw]; ok {
		// 缓存可能已被 LRU 淘汰，落盘文件在才算命中
		if fi, err := os.Stat(p); err == nil && fi.Size() == n.Size {
			cacheTouch(p, fi.Size())
			return p, nil
		}
		delete(a.spool, n.Raw)
	}
	dir := a.ensureCacheDir()
	safeName := fmt.Sprintf("f%d", len(a.spool))
	dst := filepath.Join(dir, safeName)

	switch a.Kind {
	case "gz":
		in, err := os.Open(a.Path)
		if err != nil {
			return "", err
		}
		defer in.Close()
		gz, err := gzip.NewReader(in)
		if err != nil {
			return "", err
		}
		defer gz.Close()
		out, err := os.Create(dst)
		if err != nil {
			return "", err
		}
		if _, err := io.Copy(out, gz); err != nil {
			out.Close()
			return "", err
		}
		out.Close()
	case "seven":
		// 直接流式落盘：以前用 cmd.Output() 把整个文件读进内存，
		// 一个 2GB 的游戏数据包会把进程抬到 4-5GB（bytes.Buffer 指数扩容）。
		part := dst + ".part"
		var lastErr error
		for _, cand := range []string{n.Raw, strings.ReplaceAll(n.Raw, "\\", "/"), strings.ReplaceAll(n.Raw, "/", "\\")} {
			xargs := []string{"x", "-so", "-y", "-sccUTF-8", "-bd"}
			if a.Password != "" {
				xargs = append(xargs, "-p"+a.Password)
			}
			xargs = append(xargs, a.Path, cand)
			cmd := exec.Command(a.seven, xargs...)
			cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
			var errTail tailBuf
			errTail.max = 4096
			cmd.Stderr = &errTail

			out, err := os.Create(part)
			if err != nil {
				return "", err
			}
			cmd.Stdout = out
			runErr := cmd.Run()
			closeErr := out.Close()
			if runErr == nil && closeErr == nil {
				if e := os.Rename(part, dst); e != nil {
					os.Remove(part)
					return "", e
				}
				lastErr = nil
				break
			}
			os.Remove(part)
			if runErr == nil {
				runErr = closeErr
			}
			lastErr = fmt.Errorf("%v %s", runErr, strings.TrimSpace(errTail.String()))
		}
		if lastErr != nil {
			return "", fmt.Errorf("7-Zip 提取失败: %v", lastErr)
		}
	}
	if fi, err := os.Stat(dst); err == nil {
		cacheTouch(dst, fi.Size())
	}
	a.spool[n.Raw] = dst
	return dst, nil
}

// ensureCacheDir：每个挂载进程一个缓存目录（含 pid 后缀，便于启动时清理残留）。
func (a *Archive) ensureCacheDir() string {
	if a.cacheDir == "" {
		a.cacheDir = filepath.Join(dataDir(), "cache", fmt.Sprintf("%s-%d", filepath.Base(a.Path), os.Getpid()))
		os.MkdirAll(a.cacheDir, 0755)
	}
	return a.cacheDir
}

// ---------------- FUSE ----------------

type stowFS struct {
	fuse.FileSystemBase
	a *Archive

	hmu     sync.Mutex
	nextFH  uint64
	open    map[uint64]*zipReader
	readers map[string]*zipReader // 同一文件共享一份解压缓存

	// 可写覆盖层（overlay.go）
	ovRoot    string
	ovWhite   map[string]bool
	ovMu      sync.Mutex
	ovHandles map[uint64]*ovFile
	ovNext    uint64
}

// zipHandle：Go 的 zip reader 不支持 Seek，用「顺序流 + 记住当前位置」实现随机读。
// 每次 Open 一个句柄，顺序读只解压一遍；向后跳才重开。
type zipHandle struct {
	mu sync.Mutex // 资源管理器会并发 Read 同一句柄，顺序流必须串行
	n  *Node
	rc io.ReadCloser
	at int64
}

func (h *zipHandle) read(buf []byte, off int64) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.rc == nil {
		rc, err := h.n.Zip.Open()
		if err != nil {
			return 0, err
		}
		h.rc, h.at = rc, 0
	}
	if off < h.at {
		h.rc.Close()
		rc, err := h.n.Zip.Open()
		if err != nil {
			h.rc = nil
			return 0, err
		}
		h.rc, h.at = rc, 0
	}
	if off > h.at {
		n, err := io.CopyN(io.Discard, h.rc, off-h.at)
		h.at += n
		if err != nil {
			h.rc.Close()
			h.rc = nil
			return 0, err
		}
	}
	n, err := io.ReadFull(h.rc, buf)
	h.at += int64(n)
	if err == io.ErrUnexpectedEOF || err == io.EOF {
		err = nil
	}
	return n, err
}

func attr(n *Node) *fuse.Stat_t {
	st := &fuse.Stat_t{Nlink: 1, Blksize: 4096, Size: n.Size, Uid: 1001, Gid: 1001}
	mt := fuse.NewTimespec(n.Mod)
	if n.Mod.IsZero() {
		mt = fuse.NewTimespec(time.Now())
	}
	st.Mtim, st.Ctim, st.Atim = mt, mt, mt
	if n.Dir {
		st.Mode = fuse.S_IFDIR | 0777
		st.Size = 0
	} else {
		st.Mode = fuse.S_IFREG | 0777
	}
	return st
}

func (f *stowFS) lookup(p string) *Node {
	if p == "/" || p == "" {
		return f.a.Root
	}
	cur := f.a.Root
	for _, seg := range strings.Split(strings.Trim(p, "/"), "/") {
		if cur == nil || cur.kids == nil {
			return nil
		}
		nxt := cur.kids[seg]
		if nxt == nil {
			// Windows 路径大小写不敏感：精确查找失败后做一次 EqualFold 兜底
			for k, v := range cur.kids {
				if strings.EqualFold(k, seg) {
					nxt = v
					break
				}
			}
		}
		cur = nxt
	}
	return cur
}
func (f *stowFS) Statfs(p string, st *fuse.Statfs_t) int {
	st.Bsize, st.Frsize = 4096, 4096
	var total int64
	walk(f.a.Root, func(n *Node) {
		if !n.Dir {
			total += n.Size
		}
	})
	st.Blocks = uint64(total/4096) + 1
	st.Bfree, st.Bavail = st.Blocks, st.Blocks
	st.Files, st.Ffree = 1024, 0
	st.Namemax = 255
	return 0
}

func walk(n *Node, fn func(*Node)) {
	fn(n)
	for _, k := range n.kids {
		walk(k, fn)
	}
}

func (f *stowFS) Getattr(p string, st *fuse.Stat_t, fh uint64) int {
	if f.ovRoot != "" {
		if f.ovWhite[p] {
			return -fuse.ENOENT
		}
		if f.ovStat(p, st) {

			return 0
		}
	}
	n := f.lookup(p)
	if n == nil {
		return -fuse.ENOENT
	}
	*st = *attr(n)

	return 0
}
func (f *stowFS) Opendir(p string) (int, uint64) {
	n := f.lookup(p)
	if n == nil {
		// 只存在于 overlay 的目录（用户新建，归档树里没有）
		if f.ovRoot != "" {
			if fi, err := os.Stat(f.ovPath(p)); err == nil && fi.IsDir() && !f.ovWhite[p] {
				return 0, 0
			}
		}
		return -fuse.ENOENT, 0
	}
	if !n.Dir {
		return -fuse.ENOTDIR, 0
	}
	return 0, 0
}

func (f *stowFS) Readdir(p string, fill func(string, *fuse.Stat_t, int64) bool, ofst int64, fh uint64) int {
	n := f.lookup(p)
	if n == nil {
		// 只存在于 overlay 的目录（用户新建，归档树里没有）
		if f.ovRoot != "" {
			if fi, err := os.Stat(f.ovPath(p)); err == nil && fi.IsDir() && !f.ovWhite[p] {
				st := statFromInfo(fi)
				fill(".", st, 0)
				fill("..", st, 0)
				f.ovMergeNames(p, nil, fill)
				return 0
			}
		}
		return -fuse.ENOENT
	}
	if !n.Dir {
		return -fuse.ENOTDIR
	}
	fill(".", attr(n), 0)
	fill("..", attr(n), 0)
	if f.ovRoot != "" {
		f.ovMergeNames(p, n.kids, fill)
	} else {
		names := make([]string, 0, len(n.kids))
		for k := range n.kids {
			names = append(names, k)
		}
		sort.Strings(names)
		for _, k := range names {
			if !fill(k, attr(n.kids[k]), 0) {
				break
			}
		}
	}
	return 0
}

func (f *stowFS) Open(p string, flags int) (int, uint64) {
	if f.ovRoot != "" {
		if f.ovWhite[p] {
			return -fuse.ENOENT, 0
		}
		if fi, err := os.Stat(f.ovPath(p)); err == nil && !fi.IsDir() {
			if flags&(fuse.O_WRONLY|fuse.O_RDWR) != 0 {
				return f.ovOpen(p, flags, flags&fuse.O_CREAT != 0)
			}
			return f.ovOpenRO(p)
		}
	}
	n := f.lookup(p)
	if n == nil {
		return -fuse.ENOENT, 0
	}
	if n.Dir {
		return -fuse.EISDIR, 0
	}
	if flags&(fuse.O_WRONLY|fuse.O_RDWR) != 0 {
		if f.ovRoot != "" {
			return f.ovOpen(p, flags, flags&fuse.O_CREAT != 0)
		}
		return -fuse.EROFS, 0
	}
	if f.a.Kind != "zip" {
		return 0, 1
	}
	f.hmu.Lock()
	defer f.hmu.Unlock()
	if f.open == nil {
		f.open = map[uint64]*zipReader{}
	}
	if f.readers == nil {
		f.readers = map[string]*zipReader{}
	}
	r := f.readers[p]
	if r == nil {
		r = newZipReader(n, f.a.cacheDir, p)
		f.readers[p] = r
	}
	r.acquire()
	f.nextFH++
	fh := f.nextFH
	f.open[fh] = r
	return 0, fh
}
func (f *stowFS) Read(p string, buf []byte, ofst int64, fh uint64) int {
	if f.ovRoot != "" {
		if m, ok := f.ovRead(p, buf, ofst); ok {
			return m
		}
	}
	n := f.lookup(p)
	if n == nil {
		return -fuse.ENOENT
	}
	if ofst >= n.Size {
		return 0
	}
	want := int64(len(buf))
	if ofst+want > n.Size {
		want = n.Size - ofst
	}
	var m int
	var err error
	if f.a.Kind == "zip" {
		f.hmu.Lock()
		h := f.open[fh]
		f.hmu.Unlock()
		if h == nil {
			// 少数调用方不带 fh：临时建一个，读完就释放
			h = newZipReader(n, f.a.cacheDir, p)
			h.acquire()
			m, err = h.read(buf[:want], ofst)
			h.release()
		} else {
			m, err = h.read(buf[:want], ofst)
		}
	} else {
		m, err = f.a.readAt(n, buf[:want], ofst)
	}
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		logf("read %s @%d: %v", p, ofst, err)
		return -fuse.EIO
	}
	return m
}
func (f *stowFS) Release(p string, fh uint64) int {
	if fh > 1000 {
		f.ovMu.Lock()
		h := f.ovHandles[fh]
		delete(f.ovHandles, fh)
		f.ovMu.Unlock()
		if h != nil {
			h.f.Close()
		}
		return 0
	}
	f.hmu.Lock()
	defer f.hmu.Unlock()
	if h := f.open[fh]; h != nil {
		h.release()
		delete(f.open, fh)
	}
	return 0
}

func (f *stowFS) Access(p string, mask uint32) int {
	if f.lookup(p) == nil {
		return -fuse.ENOENT
	}
	return 0
}

// ---------------- 盘符 ----------------

// 避免刚卸载的盘符立刻复用（Windows/WinFsp 会缓存旧卷的目录内容）
func lastDrive() byte {
	b, err := os.ReadFile(filepath.Join(dataDir(), "lastdrive.txt"))
	if err != nil || len(b) == 0 {
		return 'E'
	}
	c := b[0]
	if c < 'F' || c > 'Z' {
		return 'E'
	}
	return c
}

func rememberDrive(d string) {
	if len(d) > 0 {
		os.WriteFile(filepath.Join(dataDir(), "lastdrive.txt"), []byte{d[0]}, 0644)
	}
}

// 卷标：压缩包名（去掉扩展名，过滤非法字符）
func volumeLabel(src string) string {
	base := filepath.Base(src)
	ext := filepath.Ext(base)
	name := strings.TrimSuffix(base, ext)
	if strings.HasSuffix(strings.ToLower(base), ".tar.gz") {
		name = strings.TrimSuffix(base, ".tar.gz")
	}
	name = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`\/:*?"<>|`, r) {
			return '-'
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	if name == "" {
		name = "Mirbox"
	}
	if len([]rune(name)) > 32 {
		name = string([]rune(name)[:32])
	}
	return name
}

// removeMirboxDriveIcons：清掉旧版本写下的盘符图标，只删 DefaultIcon 指向 Mirbox 的键，
// 盘符恢复系统默认图标。盘符 logo 功能已整体移除，这里只负责收尾不留残留。
func removeMirboxDriveIcons() {
	for c := byte('A'); c <= 'Z'; c++ {
		base := `HKCU\Software\Microsoft\Windows\CurrentVersion\Explorer\DriveIcons\` + string(c)
		out, err := runHidden("reg", "query", base+`\DefaultIcon`, "/ve")
		if err != nil || !strings.Contains(strings.ToLower(out), "mirbox") {
			continue
		}
		runHidden("reg", "delete", base, "/f")
	}
	runHidden("ie4uinit.exe", "-show")
	pSHChangeNotify.Call(0x08000000, 0, 0, 0) // SHCNE_ASSOCCHANGED：让资源管理器重读盘符图标
}

func pickDrive() string {
	mask := logicalDrivesMask()
	start := lastDrive() + 1
	if start < 'F' {
		start = 'F'
	}
	order := []byte{}
	for c := start; c <= 'Z'; c++ {
		order = append(order, c)
	}
	for c := byte('F'); c < start; c++ {
		order = append(order, c)
	}
	for _, c := range order {
		if mask&(uint32(1)<<(c-'A')) == 0 {
			return string(c) + ":"
		}
	}
	return ""
}

// ---------------- 挂载 / 卸载 ----------------

func doMount(src, drive string) error {
	st, err := os.Stat(src)
	if err != nil {
		return fmt.Errorf("文件不存在: %s", src)
	}
	if st.IsDir() {
		return fmt.Errorf("这是文件夹，不是镜像: %s", src)
	}
	if drive == "" {
		drive = pickDrive()
	}
	if drive == "" {
		return errors.New("没有可用盘符（F~Z 全被占用）")
	}
	// .mb 的 ZPAQ 载荷要先解到缓存，可能很久：先把「准备中」落盘，父进程才知道它在干活
	upsertRecord(Record{Drive: drive, Source: src, Engine: "准备中…", PID: os.Getpid(), At: time.Now()})

	cacheInit()
	tIndex := time.Now()

	arc, err := acquireArchive(src)
	if err != nil {
		dropRecord(drive)
		return err
	}
	arc.ensureCacheDir()

	fs := &stowFS{a: arc}
	fs.initOverlay2(src)
	host := fuse.NewFileSystemHost(fs)

	upsertRecord(Record{Drive: drive, Source: src, Engine: arc.Engine, PID: os.Getpid(), Cache: arc.cacheDir, At: time.Now()})
	rememberDrive(drive)
	logf("mount %s -> %s (%s) index=%dms", src, drive, arc.Engine, time.Since(tIndex).Milliseconds())

	stopFile := filepath.Join(dataDir(), "stop-"+strings.TrimSuffix(drive, ":"))
	os.Remove(stopFile)
	go func() {
		for {
			if _, err := os.Stat(stopFile); err == nil {
				os.Remove(stopFile)
				time.Sleep(150 * time.Millisecond)
				host.Unmount()
				return
			}
			time.Sleep(250 * time.Millisecond)
		}
	}()

	ok := host.Mount(drive, []string{"-o", "volname=" + volumeLabel(src), "-o", "FileSecurity=D:P(A;;FA;;;WD)", "-o", "DirSecurity=D:P(A;;FA;;;WD)"})
	dropRecord(drive)
	os.Remove(stopFile)
	arc.close()
	if !ok {
		return fmt.Errorf("WinFsp 挂载失败：请确认已安装 WinFsp 运行时（winfsp.dev）")
	}
	logf("unmount %s", drive)
	return nil
}

func stopMount(drive string) error {
	r := findRecord(drive)
	if r == nil {
		return fmt.Errorf("没有 %s 的挂载记录", drive)
	}
	// 守护进程已经退了：不能再写 stop 文件，否则下次挂到同一盘符会被立刻卸掉
	if !pidAlive(r.PID) {
		if r.Cache != "" {
			os.RemoveAll(r.Cache)
		}
		dropRecord(r.Drive)
		return nil
	}
	stopFile := filepath.Join(dataDir(), "stop-"+strings.TrimSuffix(strings.ToUpper(r.Drive), ":"))
	os.WriteFile(stopFile, []byte("1"), 0644)
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if !pidAlive(r.PID) {
			os.Remove(stopFile)
			dropRecord(r.Drive)
			if r.Cache != "" {
				os.RemoveAll(r.Cache)
			}
			return nil
		}
		time.Sleep(150 * time.Millisecond)
	}
	os.Remove(stopFile)
	// 兜底：强杀
	if p, err := os.FindProcess(r.PID); err == nil {
		p.Kill()
	}
	dropRecord(r.Drive)
	if r.Cache != "" {
		os.RemoveAll(r.Cache)
	}
	return nil
}

func spawn(src string) (Record, error) {
	exe, err := os.Executable()
	if err != nil {
		return Record{}, err
	}
	os.Remove(filepath.Join(dataDir(), "last-error.txt"))
	cmd := exec.Command(exe, "--daemon", src)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x00000008} // DETACHED_PROCESS
	if err := cmd.Start(); err != nil {
		return Record{}, err
	}
	limit := 90 * time.Second // 加密包要等用户输密码；错误路径走 last-error.txt 很快返回
	if strings.HasSuffix(strings.ToLower(src), ".mb") {
		limit = 600 * time.Second // .mb 要整包解到缓存，大盘可能好几分钟
	}
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) {
		if r := findRecordBySource(src); r != nil && pidAlive(r.PID) {
			if r.Engine == "准备中…" {
				time.Sleep(200 * time.Millisecond)
				continue
			}
			// 等盘符真正可见
			for i := 0; i < 30; i++ {
				if _, err := os.Stat(r.Drive + "\\"); err == nil {
					break
				}
				time.Sleep(100 * time.Millisecond)
			}
			return *r, nil
		}
		if b, err := os.ReadFile(filepath.Join(dataDir(), "last-error.txt")); err == nil {
			return Record{}, errors.New(string(b))
		}
		time.Sleep(150 * time.Millisecond)
	}
	return Record{}, errors.New("挂载超时，详见 mirbox.log")
}

// ---------------- CLI ----------------

const doc = `Mirbox — 只读归档挂载
用法:
  Mirbox.exe                   打开界面
  Mirbox.exe <文件>            打开并浏览（不挂载）
  Mirbox.exe --mount <文件...> 挂载
  Mirbox.exe -l              列出已挂载
  Mirbox.exe --compress <文件|目录> [-o x.mb] [--max|--fast] [--kind auto|text|media]   生成 .mb
  Mirbox.exe --extract x.mb  解压到同名文件夹
  Mirbox.exe --extractall <压缩包...>  批量解压：总文件夹+每包一个子文件夹
  Mirbox.exe --setdefault    打开「打开方式」选择器
  Mirbox.exe --mount <文件...>   挂载
  Mirbox.exe -u F:           卸载 F:
  Mirbox.exe -U              全部卸载
说明:
  ZIP/TAR/TAR.GZ/GZ/BZ2 原生按需读（ZIP 解压结果进有上限的块缓存）；7Z/XZ/RAR/CAB 走 7-Zip 按文件按需提取。
  需要 WinFsp 运行时（https://winfsp.dev），未安装会明确报错。`

// ---------------- 安装辅助：解压 / 卸载 ----------------

var allExts = []string{"mb", "zip", "7z", "rar", "tar", "tgz", "cab", "iso", "img", "bin", "dd", "raw",
	"nrg", "mdf", "mds", "cue", "sub", "wim", "vhd", "vhdx", "vmdk", "qcow", "qcow2", "gz", "bz2", "xz"}

// assocExts：真正能打开/挂载的格式才做双击关联与图标；allExts 里其余光盘镜像格式
// （vhd/bin/cue 等）本版打不开，不抢它们的默认程序。tar.bz2/tar.xz 由 bz2/xz 覆盖。
var assocExts = []string{"mb", "zip", "7z", "rar", "tar", "tgz", "cab", "iso", "wim", "gz", "bz2", "xz"}

func runHidden(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	return strings.TrimSpace(out.String()), err
}

func regQuery(key, name string) string {
	out, err := runHidden("reg", "query", key, "/v", name)
	if err != nil {
		return ""
	}
	out = decodeANSI(out)
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "REG_SZ") {
			f := strings.Fields(line)
			if len(f) >= 3 {
				return strings.Join(f[2:], " ")
			}
		}
	}
	return ""
}

func regSet(key, name, val string) {
	runHidden("reg", "add", key, "/v", name, "/t", "REG_SZ", "/d", val, "/f")
}

func regDelValue(key, name string) {
	runHidden("reg", "delete", key, "/v", name, "/f")
}

func regDelKey(key string) {
	runHidden("reg", "delete", key, "/f")
}

// doExtract：「右键 → Mirbox → 解压到…」的落点：解到同名文件夹，然后打开资源管理器
func doExtract(src string) error {
	st, err := os.Stat(src)
	if err != nil || st.IsDir() {
		return fmt.Errorf("文件不存在: %s", src)
	}
	dst := filepath.Join(filepath.Dir(src), archiveSubName(filepath.Base(src)))
	if err := os.MkdirAll(dst, 0755); err != nil {
		return err
	}
	if err := extractTo(context.Background(), src, dst, nil); err != nil {
		return err
	}
	exec.Command("explorer.exe", dst).Start()
	return nil
}

func archiveSubName(base string) string {
	name := strings.TrimSuffix(base, filepath.Ext(base))
	if strings.HasSuffix(strings.ToLower(base), ".tar.gz") {
		name = strings.TrimSuffix(base, ".gz")
	}
	return name
}

func uniqueDir(parent, name string) string {
	dst := filepath.Join(parent, name)
	for i := 2; ; i++ {
		if _, err := os.Stat(dst); os.IsNotExist(err) {
			return dst
		}
		dst = filepath.Join(parent, fmt.Sprintf("%s (%d)", name, i))
	}
}

func isArchive(p string) bool {
	low := strings.ToLower(p)
	if strings.HasSuffix(low, ".tgz") {
		return true
	}
	ext := strings.TrimPrefix(filepath.Ext(low), ".")
	for _, e := range allExts {
		if ext == e {
			return true
		}
	}
	return false
}

func extractTo(ctx context.Context, src, dst string, prog func(done, total int64)) error {
	low := strings.ToLower(filepath.Base(src))
	srcSize := int64(0)
	if st, err := os.Stat(src); err == nil {
		srcSize = st.Size()
	}
	switch {
	case strings.HasSuffix(low, ".mb"):
		payload, method, err := unwrapMB(src)
		if err != nil {
			return err
		}
		defer os.Remove(payload)
		if method == mbLzma2 {
			sz := find7z()
			if sz == "" {
				return errors.New("找不到 7z.exe")
			}
			if err := runEngine(ctx, sz, "", []string{"x", "-y", "-bsp1", "-o" + dst, payload}, srcSize, prog); err != nil {
				return fmt.Errorf("解压失败: %v", err)
			}
		} else if err := extractZpaq(ctx, payload, dst); err != nil {
			return err
		}
	case strings.HasSuffix(low, ".zip"):
		if err := extractZip(ctx, src, dst, prog); err != nil {
			return err
		}
	case strings.HasSuffix(low, ".tar"):
		f, err := os.Open(src)
		if err != nil {
			return err
		}
		defer f.Close()
		if err := extractTar(ctx, f, dst); err != nil {
			return err
		}
	case strings.HasSuffix(low, ".tar.gz"), strings.HasSuffix(low, ".tgz"):
		f, err := os.Open(src)
		if err != nil {
			return err
		}
		defer f.Close()
		gz, err := gzip.NewReader(f)
		if err != nil {
			return err
		}
		defer gz.Close()
		if err := extractTar(ctx, gz, dst); err != nil {
			return err
		}
	default:
		sz := find7z()
		if sz == "" {
			return errors.New("找不到 7z.exe（RAR/CAB 需要完整版 7-Zip）")
		}
		if err := runEngine(ctx, sz, "", []string{"x", "-y", "-bsp1", "-o" + dst, src}, srcSize, prog); err != nil {
			return fmt.Errorf("解压失败: %v", err)
		}
	}
	return nil
}

func runExtractAll(paths []string) {
	master := uniqueDir(filepath.Dir(paths[0]), "批量解压")
	if err := os.MkdirAll(master, 0755); err != nil {
		msgBox("Mirbox", "创建总文件夹失败："+err.Error())
		return
	}
	exec.Command("explorer.exe", master).Start()
	okN := 0
	var fails []string
	for _, p := range paths {
		sub := uniqueDir(master, archiveSubName(filepath.Base(p)))
		if err := os.MkdirAll(sub, 0755); err != nil {
			fails = append(fails, filepath.Base(p)+"："+err.Error())
			continue
		}
		if err := extractTo(context.Background(), p, sub, nil); err != nil {
			fails = append(fails, filepath.Base(p)+"："+err.Error())
			continue
		}
		okN++
	}
	sum := fmt.Sprintf("解压完成：成功 %d 个，结果在「%s」。", okN, master)
	if len(fails) > 0 {
		sum += fmt.Sprintf("\n失败 %d 个：\n%s", len(fails), strings.Join(fails, "\n"))
	}
	msgBox("Mirbox", sum)
}

// Explorer 多选时按"每个文件各启动一次本程序"调用动词，无法一次拿到全部路径。
// 这里用锁文件选队长：队长等收集箱安静 600ms 收齐同伴路径，统一解压；同伴放下路径即退出。
func batchExtractAll(p string, ui bool) {
	dir := dataDir()
	lock := filepath.Join(dir, "extractall.lock")
	spool := filepath.Join(dir, "extractall-spool")
	if st, err := os.Stat(lock); err == nil && time.Since(st.ModTime()) > 30*time.Second {
		os.Remove(lock)
		os.RemoveAll(spool)
	}
	os.MkdirAll(spool, 0755)
	drop := func() {
		os.WriteFile(filepath.Join(spool, fmt.Sprintf("%d-%d", os.Getpid(), time.Now().UnixNano())), []byte(p), 0644)
	}
	f, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		drop()
		return
	}
	f.Close()
	drop()
	last := time.Now()
	deadline := last.Add(3 * time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(150 * time.Millisecond)
		entries, _ := os.ReadDir(spool)
		newest := last
		for _, e := range entries {
			if st, err := e.Info(); err == nil && st.ModTime().After(newest) {
				newest = st.ModTime()
			}
		}
		if newest.After(last) {
			last = newest
			continue
		}
		if time.Since(last) > 600*time.Millisecond {
			break
		}
	}
	var paths []string
	seen := map[string]bool{}
	entries, _ := os.ReadDir(spool)
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(spool, e.Name()))
		if err != nil {
			continue
		}
		q := strings.TrimSpace(string(b))
		if q == "" || seen[q] {
			continue
		}
		seen[q] = true
		paths = append(paths, q)
	}
	os.Remove(lock)
	os.RemoveAll(spool)
	if len(paths) > 0 {
		if ui {
			runExtractUI(paths, true)
		} else {
			runExtractAll(paths)
		}
	}
}

// ---------------- 压缩 ----------------

func commonBase(paths []string) string {
	if len(paths) == 0 {
		return "."
	}
	base := filepath.Dir(paths[0])
	for _, p := range paths[1:] {
		for {
			sep := string(os.PathSeparator)
			if p == base || strings.HasPrefix(p, base+sep) {
				break
			}
			parent := filepath.Dir(base)
			if parent == base {
				break
			}
			base = parent
		}
	}
	return base
}

func pathSize(p string) int64 {
	var n int64
	st, err := os.Stat(p)
	if err != nil {
		return 0
	}
	if !st.IsDir() {
		return st.Size()
	}
	filepath.Walk(p, func(_ string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			n += info.Size()
		}
		return nil
	})
	return n
}

// packedExts：出厂已压缩的格式，再压几乎无收益，自动模式下改为仅打包
var packedExts = map[string]bool{
	".jpg": true, ".jpeg": true, ".png": true, ".gif": true, ".webp": true, ".heic": true, ".heif": true, ".avif": true,
	".mp4": true, ".mkv": true, ".avi": true, ".mov": true, ".wmv": true, ".flv": true, ".webm": true, ".m4v": true,
	".mp3": true, ".aac": true, ".flac": true, ".ogg": true, ".m4a": true, ".wma": true, ".opus": true,
	".zip": true, ".7z": true, ".rar": true, ".gz": true, ".bz2": true, ".xz": true, ".zst": true, ".mb": true, ".cab": true,
	".jar": true, ".war": true, ".apk": true, ".ipa": true, ".docx": true, ".xlsx": true, ".pptx": true, ".odt": true, ".ods": true, ".epub": true,
	".woff": true, ".woff2": true,
}

func packedShare(paths []string) float64 {
	var total, packed int64
	for _, p := range paths {
		filepath.Walk(p, func(_ string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() {
				return nil
			}
			total += info.Size()
			if packedExts[strings.ToLower(filepath.Ext(info.Name()))] {
				packed += info.Size()
			}
			return nil
		})
	}
	if total == 0 {
		return 0
	}
	return float64(packed) / float64(total)
}

// readSelList 读右键 DLL 写下的多选清单（一行一个路径），读后即删
func readSelList(f string) []string {
	if f == "" {
		return nil
	}
	b, err := os.ReadFile(f)
	os.Remove(f)
	if err != nil {
		return nil
	}
	var ps []string
	for _, ln := range strings.Split(string(b), "\n") {
		ln = strings.TrimSpace(ln)
		if ln != "" {
			ps = append(ps, ln)
		}
	}
	return ps
}

// resolveOut 推导默认输出路径：单文件=同名换扩展名，目录=目录名.mb，多选=base\archive.mb
func resolveOut(paths []string, base, out, format string) string {
	if out == "" {
		if len(paths) == 1 {
			p := filepath.Clean(paths[0])
			if st, _ := os.Stat(p); st != nil && st.IsDir() {
				out = filepath.Join(filepath.Dir(p), filepath.Base(p)+".mb")
			} else {
				out = strings.TrimSuffix(p, filepath.Ext(p)) + ".mb"
			}
		} else {
			out = filepath.Join(base, "archive.mb")
		}
	}
	if format != "" && format != "mb" {
		ext := "." + format
		lower := strings.ToLower(out)
		for _, known := range []string{".tar.gz", ".tar.bz2", ".tar.xz", ".mb", ".7z", ".zip", ".tar", ".wim", ".gz", ".bz2", ".xz", ".iso"} {
			if strings.HasSuffix(lower, known) {
				out = out[:len(out)-len(known)]
				break
			}
		}
		out += ext
	} else if strings.ToLower(filepath.Ext(out)) != ".mb" {
		out += ".mb"
	}
	return out
}

// doCompress 生成 .mb：默认 LZMA2 快速档；--max/极限档才用 zpaq -m5（最省空间但慢）

// 先打 tar，再用 gzip/bzip2/xz 压（7-Zip 不直接支持目录 → tar.gz）
// run 的 phase：0=打 tar（进度占 15%），1=压缩（占 85%）
func doTarThenCompress(run func(phase int, args ...string) error, sz, mt, base string, rels []string, out, sub, cache string) error {
	tarPath := filepath.Join(cache, "inner.tar")
	os.Remove(tarPath)
	args := append([]string{"a", "-y", "-ttar", tarPath}, rels...)
	if err := run(0, args...); err != nil {
		return err
	}
	// 7-Zip 不认 .tar.gz 这种双扩展输出名：先压到 .gz/.bz2/.xz 再改名
	t7 := map[string]string{"gz": "gzip", "bz2": "bzip2", "xz": "xz"}[sub]
	ext := map[string]string{"gz": ".gz", "bz2": ".bz2", "xz": ".xz"}[sub]
	tmp := filepath.Join(cache, "inner"+ext)
	os.Remove(tmp)
	os.Remove(out)
	args2 := []string{"a", "-y", "-t" + t7, "-mx9", mt, tmp, tarPath}
	if err := run(1, args2...); err != nil {
		return err
	}
	return os.Rename(tmp, out)
}

var rePct = regexp.MustCompile(`(\d+(?:\.\d+)?)%`)

// runEngine 跑外部压缩引擎并流式解析百分比进度（7z -bsp1 / zpaq -s1 都输出 "12.3%"）。
// stdout/stderr 合并读取，取消时 CommandContext 杀进程。
func runEngine(ctx context.Context, exe, dir string, args []string, total int64, prog func(done, total int64)) error {
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	pr, pw, err := os.Pipe()
	if err != nil {
		return err
	}
	cmd.Stdout = pw
	cmd.Stderr = pw
	if err := cmd.Start(); err != nil {
		pr.Close()
		pw.Close()
		return err
	}
	pw.Close()
	var tail []string
	sc := bufio.NewScanner(pr)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	sc.Split(func(data []byte, atEOF bool) (int, []byte, error) {
		if atEOF && len(data) == 0 {
			return 0, nil, nil
		}
		if i := bytes.IndexAny(data, "\r\n"); i >= 0 {
			return i + 1, data[:i], nil
		}
		if atEOF {
			return len(data), data, nil
		}
		return 0, nil, nil
	})
	for sc.Scan() {
		line := sc.Text()
		if line != "" {
			tail = append(tail, line)
			if len(tail) > 6 {
				tail = tail[1:]
			}
		}
		if prog != nil && total > 0 {
			if m := rePct.FindStringSubmatch(line); m != nil {
				p, _ := strconv.ParseFloat(m[1], 64)
				if p > 100 {
					p = 100
				}
				prog(int64(p*float64(total)/100), total)
			}
		}
	}
	pr.Close()
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("%v %s", err, strings.TrimSpace(strings.Join(tail, " ")))
	}
	return nil
}

func doCompress(ctx context.Context, paths []string, out string, fast, forceMax bool, kind string, dictMB, threads int, openFolder bool, format, password string, split int64, prog func(done, total int64)) error {
	if len(paths) == 0 {
		return errors.New("没有要压缩的文件")
	}
	for _, p := range paths {
		if _, err := os.Stat(p); err != nil {
			return fmt.Errorf("找不到: %s", p)
		}
	}
	base := commonBase(paths)
	rels := make([]string, 0, len(paths))
	for _, p := range paths {
		r, err := filepath.Rel(base, p)
		if err != nil {
			return err
		}
		rels = append(rels, r)
	}

	out = resolveOut(paths, base, out, format)

	if password != "" && format != "" && format != "mb" && format != "7z" && format != "zip" {
		return fmt.Errorf("%s 格式不支持加密，请改用 mb / 7z / zip", format)
	}
	wantOpen := openFolder
	if split > 0 {
		openFolder = false
	}
	finishSplit := func() error {
		if split <= 0 {
			return nil
		}
		if err := splitVolumes(ctx, out, split); err != nil {
			return err
		}
		if wantOpen {
			exec.Command("explorer.exe", "/select,"+out+".001").Start()
		}
		return nil
	}

	var srcSize int64
	for _, p := range paths {
		srcSize += pathSize(p)
	}

	store := false
	switch kind {
	case "media":
		store = true
	default:
		if !fast && !forceMax && packedShare(paths) >= 0.9 {
			store = true
		}
	}

	cache := filepath.Join(dataDir(), "cache", fmt.Sprintf("cmp-%d", os.Getpid()))
	os.MkdirAll(cache, 0755)
	defer os.RemoveAll(cache)

	// 其它格式：zip/tar/tar.gz/iso 原生写出，其余交给完整版 7-Zip（默认仍是 .mb）
	if format != "" && format != "mb" {
		var nativeErr error
		nativeDone := false
		switch format {
		case "zip":
			if password == "" {
				nativeErr = writeZipNative(ctx, base, rels, out, prog)
				nativeDone = true
			}
		case "tar":
			nativeErr = writeTarNative(ctx, base, rels, out, "", prog)
			nativeDone = true
		case "tar.gz":
			nativeErr = writeTarNative(ctx, base, rels, out, "gz", prog)
			nativeDone = true
		case "iso":
			nativeErr = writeISO(ctx, base, rels, out, prog)
			nativeDone = true
		}
		if nativeErr != nil {
			return nativeErr
		}
		if nativeDone {
			if openFolder {
				exec.Command("explorer.exe", "/select,"+out).Start()
			}
			st, _ := os.Stat(out)
			var dst int64
			if st != nil {
				dst = st.Size()
			}
			fmt.Printf("压缩完成: %s\n  格式 %s · 原始 %d B → 结果 %d B\n", out, format, srcSize, dst)
			return finishSplit()
		}
		sz := find7zCreate()
		if sz == "" {
			return errors.New("找不到 7z.exe")
		}
		mt := "-mmt"
		if threads > 0 {
			mt = fmt.Sprintf("-mmt=%d", threads)
		}
		run := func(phase int, args ...string) error {
			off, scale := 0.0, 1.0
			switch phase {
			case 0:
				off, scale = 0, 0.15
			case 1:
				off, scale = 0.15, 0.85
			}
			return runEngine(ctx, sz, base, append(args, "-bsp1"), srcSize, func(done, total int64) {
				if prog != nil {
					prog(int64(off*float64(total)+scale*float64(done)), total)
				}
			})
		}
		os.Remove(out)
		switch format {
		case "7z", "zip", "tar", "wim":
			mx := "-mx9"
			if store && (format == "7z" || format == "zip") {
				mx = "-mx0"
			}
			args := []string{"a", "-y", "-t" + format, mx, mt}
			if password != "" {
				args = append(args, "-p"+password)
				if format == "7z" {
					args = append(args, "-mhe=on")
				} else if format == "zip" {
					args = append(args, "-mem=AES256")
				}
			}
			args = append(args, out)
			args = append(args, rels...)
			if err := run(2, args...); err != nil {
				return err
			}
		case "gz", "bz2", "xz":
			// 单文件才能直接压；目录先打 tar
			if len(paths) == 1 {
				if st, err := os.Stat(paths[0]); err == nil && st.IsDir() {
					return doTarThenCompress(run, sz, mt, base, rels, out, format, cache)
				}
			}
			t7 := map[string]string{"gz": "gzip", "bz2": "bzip2", "xz": "xz"}[format]
			args := append([]string{"a", "-y", "-t" + t7, "-mx9", mt, out}, rels...)
			if err := run(2, args...); err != nil {
				return err
			}
		case "tar.gz", "tar.bz2", "tar.xz":
			sub := strings.TrimPrefix(format, "tar.")
			return doTarThenCompress(run, sz, mt, base, rels, out, sub, cache)
		default:
			return fmt.Errorf("不支持的压缩格式: %s", format)
		}
		if openFolder {
			exec.Command("explorer.exe", "/select,"+out).Start()
		}
		st, _ := os.Stat(out)
		var dst int64
		if st != nil {
			dst = st.Size()
		}
		fmt.Printf("压缩完成: %s\n  格式 %s · 原始 %d B → 结果 %d B\n", out, format, srcSize, dst)
		return finishSplit()
	}

	method := mbLzma2
	if forceMax && password == "" && !store && srcSize >= 32*1024 {
		method = mbZpaq
	}
	payload := filepath.Join(cache, "payload.7z")
	engine := "LZMA2"
	var runErr error
	if method == mbZpaq {
		z := findZpaq()
		if z == "" {
			method = mbLzma2
			runErr = errors.New("缺少 MirboxZpaq.exe")
		} else {
			args := append([]string{"a", payload}, rels...)
			args = append(args, "-m5", "-s1", "-force")
			// zpaq 的 % 是开头扫描阶段的进度（秒报 100%），不是压缩进度 → 走不定进度
			if err := runEngine(ctx, z, base, args, 0, nil); err != nil {
				runErr = fmt.Errorf("zpaq 压缩失败: %v", err)
				method = mbLzma2
			} else {
				engine = "ZPAQ -m5（极限）"
			}
		}
	}
	if method == mbLzma2 {
		sz := find7z()
		if sz == "" {
			return errors.New("找不到压缩引擎（Mirbox7z.exe / MirboxZpaq.exe）")
		}
		d := dictMB
		if d <= 0 {
			d = 16
		}
		if d > 256 {
			d = 256 // 字典越大解压越吃内存，.mb 自己封顶 256MB
		}
		mx := "-mx7"
		if fast {
			mx = "-mx1"
		}
		m0 := fmt.Sprintf("-m0=lzma2:d=%dm", d)
		mt := "-mmt"
		if threads > 0 {
			mt = fmt.Sprintf("-mmt=%d", threads)
		}
		args := []string{"a", "-t7z", mx, mt, m0, "-bsp1"}
		if store {
			args = []string{"a", "-t7z", "-mx0", mt, "-bsp1"}
		}
		if password != "" {
			args = append(args, "-p"+password, "-mhe=on")
		}
		args = append(args, payload)
		args = append(args, rels...)
		if err := runEngine(ctx, sz, base, args, srcSize, prog); err != nil {
			return fmt.Errorf("7z 压缩失败: %v", err)
		}
		if store {
			engine = "LZMA2 -mx0（仅打包）"
		} else {
			engine = fmt.Sprintf("LZMA2 %s d=%dm", mx, d)
		}
	}
	if runErr != nil {
		logf("zpaq 不可用，已降级 LZMA2: %v", runErr)
	}

	if err := wrapMB(payload, method, out); err != nil {
		return err
	}
	st, _ := os.Stat(out)
	var dstSize int64
	if st != nil {
		dstSize = st.Size()
	}
	ratio := 0.0
	if srcSize > 0 {
		ratio = float64(dstSize) / float64(srcSize) * 100
	}
	if srcSize < 10240 {
		if openFolder {
			exec.Command("explorer.exe", "/select,"+out).Start()
		}
		fmt.Printf("压缩完成: %s\n  方法 %s · 原始 %d B → 结果 %d B（容器头开销对小文件不划算，建议攒大点再压）\n",
			out, engine, srcSize, dstSize)
	} else if srcSize < 1048576 {
		if openFolder {
			exec.Command("explorer.exe", "/select,"+out).Start()
		}
		fmt.Printf("压缩完成: %s\n  方法 %s · 原始 %.1f KB → 结果 %.1f KB（%.1f%%）\n",
			out, engine, float64(srcSize)/1024, float64(dstSize)/1024, ratio)
	} else {
		if openFolder {
			exec.Command("explorer.exe", "/select,"+out).Start()
		}
		fmt.Printf("压缩完成: %s\n  方法 %s · 原始 %.2f MB → 结果 %.2f MB（%.1f%%）\n",
			out, engine, float64(srcSize)/1048576, float64(dstSize)/1048576, ratio)
	}
	return finishSplit()
}

// splitVolumes：把成品按 size 切成 out.001/.002… 连号分卷（7-Zip 通用分卷格式），
// 切完删原文件；Mirbox 与 7-Zip 都能直接打开 .001 首卷。
func splitVolumes(ctx context.Context, out string, size int64) error {
	f, err := os.Open(out)
	if err != nil {
		return err
	}
	defer f.Close()
	var parts []string
	cleanup := func() {
		for _, p := range parts {
			os.Remove(p)
		}
	}
	for i := 1; ; i++ {
		if err := ctx.Err(); err != nil {
			cleanup()
			return err
		}
		part := fmt.Sprintf("%s.%03d", out, i)
		pf, err := os.Create(part)
		if err != nil {
			cleanup()
			return err
		}
		n, err := io.CopyN(pf, f, size)
		pf.Close()
		if n > 0 {
			parts = append(parts, part)
		} else {
			os.Remove(part)
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			cleanup()
			return err
		}
	}
	if len(parts) == 0 {
		return errors.New("分卷失败：空文件")
	}
	f.Close() // Windows 下读句柄不关掉就删不了原文件
	if err := os.Remove(out); err != nil {
		cleanup()
		return err
	}
	fmt.Printf("分卷完成: 共 %d 卷，首卷 %s.001（Mirbox / 7-Zip 可直接打开首卷）\n", len(parts), out)
	return nil
}

// doSetDefault：打开 Windows「打开方式」对话框，让用户一次性把Mirbox设为默认。
// Windows 的 UserChoice 有哈希保护，程序不能替用户改，只能把选择器递到面前。
func doSetDefault(target string) error {
	if target == "" {
		target = filepath.Join(os.TempDir(), "mirbox-sample.zip")
		f, err := os.Create(target)
		if err != nil {
			return err
		}
		zw := zip.NewWriter(f)
		w, _ := zw.Create("readme.txt")
		w.Write([]byte("Mirbox sample\n"))
		zw.Close()
		f.Close()
	}
	if _, err := os.Stat(target); err != nil {
		return err
	}
	return exec.Command("rundll32.exe", "shell32.dll,OpenAs_RunDLL", target).Start()
}

func extractZip(ctx context.Context, src, dst string, prog func(done, total int64)) error {
	zr, err := zip.OpenReader(src)
	if err != nil {
		return err
	}
	defer zr.Close()
	var total, done int64
	for _, f := range zr.File {
		if _, ok := safeRel(decodeANSI(f.Name)); ok && !f.FileInfo().IsDir() {
			total += int64(f.UncompressedSize64)
		}
	}
	for _, f := range zr.File {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := decodeANSI(f.Name)
		rel, ok := safeRel(name)
		if !ok {
			continue
		}
		target := filepath.Join(dst, filepath.FromSlash(rel))
		if f.FileInfo().IsDir() || strings.HasSuffix(name, "/") {
			os.MkdirAll(target, 0755)
			continue
		}
		os.MkdirAll(filepath.Dir(target), 0755)
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.Create(target)
		if err != nil {
			rc.Close()
			return err
		}
		_, err = io.Copy(out, rc)
		out.Close()
		rc.Close()
		if err != nil {
			return err
		}
		done += int64(f.UncompressedSize64)
		if prog != nil {
			prog(done, total)
		}
	}
	return nil
}

func extractTar(ctx context.Context, r io.Reader, dst string) error {
	tr := tar.NewReader(r)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		rel, ok := safeRel(h.Name)
		if !ok {
			continue
		}
		target := filepath.Join(dst, filepath.FromSlash(rel))
		switch h.Typeflag {
		case tar.TypeDir:
			os.MkdirAll(target, 0755)
		case tar.TypeReg, tar.TypeRegA:
			os.MkdirAll(filepath.Dir(target), 0755)
			out, err := os.Create(target)
			if err != nil {
				return err
			}
			_, err = io.Copy(out, tr)
			out.Close()
			if err != nil {
				return err
			}
		}
	}
}

func isAdmin() bool {
	var tok syscall.Token
	r, _, _ := pOpenProcessToken.Call(^uintptr(0), 0x0008, uintptr(unsafe.Pointer(&tok)))
	if r == 0 {
		return false
	}
	defer tok.Close()
	var elev, ret uint32
	r, _, _ = pGetTokenInformation.Call(uintptr(tok), 20, uintptr(unsafe.Pointer(&elev)), 4, uintptr(unsafe.Pointer(&ret)))
	return r != 0 && elev != 0
}

// doUninstallFull 控制面板卸载入口：提权后还原关联、删登记与快捷方式、清安装目录。
// 占用中的文件（自身 exe、资源管理器占用的菜单 dll）延迟到重启清理。
func doUninstallFull() {
	exe, _ := os.Executable()
	if !isAdmin() {
		pShellExecuteW.Call(0, uintptr(unsafe.Pointer(u16("runas"))), uintptr(unsafe.Pointer(u16(exe))),
			uintptr(unsafe.Pointer(u16("--uninstall-full"))), 0, 1)
		return
	}
	doUninstall()
	removeMirboxDriveIcons() // 旧版本可能留下盘符图标，卸载时一并清掉
	runHidden("reg", "delete", `HKLM\Software\Microsoft\Windows\CurrentVersion\Uninstall\Mirbox`, "/f")
	os.Remove(filepath.Join(os.Getenv("APPDATA"), `Microsoft\Windows\Start Menu\Programs\Mirbox.lnk`))
	os.Remove(filepath.Join(os.Getenv("APPDATA"), `Microsoft\Windows\Start Menu\Programs\镜匣.lnk`))
	os.Remove(filepath.Join(os.Getenv("APPDATA"), `Microsoft\Windows\Start Menu\Programs\卸载镜匣.lnk`))
	removeWinFsp() // WinFsp 随镜匣走：卸载时一并移除，不留给系统残留
	dir := filepath.Dir(exe)
	if entries, err := os.ReadDir(dir); err == nil {
		for _, e := range entries {
			p := filepath.Join(dir, e.Name())
			if os.Remove(p) != nil {
				pMoveFileExW.Call(uintptr(unsafe.Pointer(u16(p))), 0, 4)
			}
		}
	}
	os.Remove(dir)
	if !hasConsole() {
		msgBox("镜匣 Mirbox", "已卸载：关联已还原，安装目录已删除（占用中的文件重启后自动清理）。")
	}
}

// removeWinFsp：卸载随包安装的 WinFsp 运行时，按注册表 DisplayName 找 MSI 产品码。
func removeWinFsp() {
	ps := `$p=@('HKLM:\Software\Microsoft\Windows\CurrentVersion\Uninstall','HKLM:\Software\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall'); ` +
		`Get-ChildItem $p -ErrorAction SilentlyContinue | Where-Object { $_.GetValue('DisplayName') -like '*WinFsp*' } | ForEach-Object { $_.PSChildName }`
	out, err := exec.Command("powershell", "-NoProfile", "-Command", ps).Output()
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(out), "\n") {
		code := strings.TrimSpace(line)
		if !strings.HasPrefix(code, "{") {
			continue
		}
		runHidden("msiexec", "/x", code, "/qn", "/norestart")
	}
}

// doUninstall：清掉关联、还原安装前备份、卸掉所有挂载
func doUninstall() int {
	n := 0
	for _, r := range loadRecords() {
		if stopMount(r.Drive) == nil {
			n++
		}
	}
	for _, e := range allExts {
		unassociateExt(e)
	}
	// 升级用户：清掉旧名字 StowImg 留下的关联（只清仍指向旧类的）
	for _, e := range allExts {
		cur := regQuery(`HKCU\Software\Classes\.`+e, "")
		if strings.HasPrefix(cur, "StowImg.") {
			regDelValue(`HKCU\Software\Classes\.`+e, "")
		}
		regDelValue(`HKCU\Software\Classes\.`+e+`\OpenWithProgids`, "StowImg."+e)
		regDelValue(`HKCU\Software\Classes\.`+e+`\OpenWithList`, "StowImg."+e)
		regDelKey(`HKCU\Software\Classes\StowImg.` + e)
	}
	regDelKey(`HKCU\Software\Classes\Drive\shell\MirboxUnmount`)
	regDelKey(`HKCU\Software\Classes\CLSID\{7A3F9C21-5B4E-4C8A-9E51-2D77410B8E63}`)
	regDelKey(`HKCU\Software\Classes\Drive\shellex\ContextMenuHandlers\Mirbox`)
	regDelKey(`HKCU\Software\Classes\CLSID\{5E8A2C41-9D3B-4F6A-8C2E-1A9B7D5E3F01}`)
	regDelKey(`HKCU\Software\Classes\*\shellex\ContextMenuHandlers\MirboxMenu`)
	regDelKey(`HKCU\Software\Classes\Directory\shellex\ContextMenuHandlers\MirboxMenu`)
	regDelKey(`HKCU\Software\Classes\*\shell\MirboxECExtract`)
	regDelKey(`HKCU\Software\Classes\*\shell\MirboxECMount`)
	regDelKey(`HKCU\Software\Classes\CLSID\{7E2B8C53-1A4D-4E7F-9B6A-3C8D5E2F1A02}`)
	regDelKey(`HKCU\Software\Classes\CLSID\{8F3C9D64-2B5E-4F80-AC7B-4D9E6F3A2B13}`)
	for _, k := range []string{
		`HKCU\Software\Classes\*\shell\MirboxECAdd`, `HKCU\Software\Classes\*\shell\MirboxECMb`, `HKCU\Software\Classes\*\shell\MirboxECZip`,
		`HKCU\Software\Classes\Directory\shell\MirboxECAdd`, `HKCU\Software\Classes\Directory\shell\MirboxECMb`, `HKCU\Software\Classes\Directory\shell\MirboxECZip`,
		`HKCU\Software\Classes\CLSID\{5D8E9F76-3C2B-4A82-9E4C-6D8F7A4B3C25}`,
		`HKCU\Software\Classes\CLSID\{6E9F0A87-4D3C-4B93-AF5D-7E908B5C4D36}`,
		`HKCU\Software\Classes\CLSID\{7F0A1B98-5E4D-4CA4-B06E-8FA19C6D5E47}`,
	} {
		regDelKey(k)
	}
	regDelKey(`HKCU\Software\Classes\*\shell\MirboxExtractAll`)
	regDelKey(`HKCU\Software\Classes\*\shell\MirboxCompress`)
	regDelKey(`HKCU\Software\Classes\*\shell\MirboxAdd`)
	regDelKey(`HKCU\Software\Classes\*\shell\MirboxZip`)
	regDelKey(`HKCU\Software\Classes\Directory\shell\MirboxCompress`)
	regDelKey(`HKCU\Software\Classes\Directory\shell\MirboxAdd`)
	regDelKey(`HKCU\Software\Classes\Directory\shell\MirboxZip`)
	regDelKey(`HKCU\Software\Classes\Applications\StowImg.exe`)
	regDelKey(`HKCU\Software\StowImg`)

	regDelKey(`HKCU\Software\Mirbox`)
	os.Remove(recordsPath())
	os.RemoveAll(filepath.Join(dataDir(), "cache"))
	pSHChangeNotify.Call(0x08000000, 0, 0, 0)
	return n
}

// unassociateExt：取消单个格式的关联，还原安装前备份的默认程序
func unassociateExt(e string) {
	key := `HKCU\Software\Classes\.` + e
	old := regQuery(`HKCU\Software\Mirbox\backup\.`+e, "(default)")
	if old != "" && !strings.EqualFold(old, "Mirbox."+e) {
		regSet(key, "", old) // 还原用户原来的默认程序
	} else if e == "zip" {
		regSet(key, "", "CompressedFolder") // Windows 自带 ZIP 关联
	} else {
		regDelValue(key, "")
	}
	regDelValue(key+`\OpenWithProgids`, "Mirbox."+e)
	regDelValue(key+`\OpenWithList`, "Mirbox."+e)
	regDelKey(key + `\DefaultIcon`)
	// 还原安装前备份的 UserChoice（用户原来的默认程序）
	bk := `HKCU\Software\Mirbox\backup\UserChoice\.` + e
	if prog := regQuery(bk, "ProgId"); prog != "" {
		uc := `HKCU\Software\Microsoft\Windows\CurrentVersion\Explorer\FileExts\.` + e + `\UserChoice`
		regAddKey(uc)
		regSet(uc, "ProgId", prog)
		regSet(uc, "Hash", regQuery(bk, "Hash"))
	}
	regDelValue(`HKCU\Software\Microsoft\Windows\CurrentVersion\Explorer\FileExts\.`+e+`\OpenWithList`, "Mirbox."+e)
	regDelKey(`HKCU\Software\Classes\Mirbox.` + e)
	regDelKey(`HKCU\Software\Classes\SystemFileAssociations\.` + e + `\shell\MirboxMount`)
	regDelKey(`HKCU\Software\Classes\SystemFileAssociations\.` + e + `\shell\MirboxExtract`)
}

// associateExt：单个格式的关联写入（安装与关联管理界面共用）
func associateExt(e, exe, ico string) {
	base := `HKCU\Software\Classes`
	cls := "Mirbox." + e
	extKey := base + `\.` + e
	clsKey := base + `\` + cls
	regAddKey(extKey)
	regAddKey(clsKey)
	regAddKey(clsKey + `\DefaultIcon`)
	regAddKey(clsKey + `\shell`)

	// 备份用户原来的默认程序（只备份一次，且不备份自己）
	cur := regQueryDefault(extKey)
	if cur != "" && !strings.HasPrefix(cur, "Mirbox.") {
		bk := `HKCU\Software\Mirbox\backup\.` + e
		if regQueryDefault(bk) == "" {
			regAddKey(bk)
			regSetDefault(bk, cur)
		}
	}

	// UserChoice 优先级高于上面的默认关联：先备份再清掉抢占的默认程序，
	// 否则双击/图标仍归旧程序（如 OmniZip/7-Zip）。卸载时按备份还原。
	uc := `HKCU\Software\Microsoft\Windows\CurrentVersion\Explorer\FileExts\.` + e + `\UserChoice`
	if prog := regQuery(uc, "ProgId"); prog != "" && !strings.HasPrefix(prog, "Mirbox.") {
		bk := `HKCU\Software\Mirbox\backup\UserChoice\.` + e
		if regQuery(bk, "ProgId") == "" {
			regAddKey(bk)
			regSet(bk, "ProgId", prog)
			regSet(bk, "Hash", regQuery(uc, "Hash"))
		}
		regDeleteUserChoice(e)
	}
	regSetDefault(extKey, cls)
	regSetDefault(clsKey, "Mirbox File")
	regSetDefault(clsKey+`\DefaultIcon`, ico+",0")
	// 扩展名级 DefaultIcon 优先级高于 ProgID：Win11 在 HKLM 给 zip/rar/tar/gz
	// 挂了系统压缩文件夹类，只写 ProgID 图标会被它抢成空白页
	regAddKey(extKey + `\DefaultIcon`)
	regSetDefault(extKey+`\DefaultIcon`, ico+",0")
	regSetDefault(clsKey+`\shell`, "a_open")

	// ProgID 只保留「打开」（双击默认）
	k := clsKey + `\shell\a_open`
	regAddKey(k)
	regAddKey(k + `\command`)
	regSetDefault(k, "打开")
	regSetDefault(k+`\command`, `"`+exe+`" "%1"`)

	// 清旧版残留动词（如指向旧安装路径的 b_mount/c_extract），
	// 否则右键「挂载」会命中失效命令，Windows 兜底弹「选择应用」
	for _, sub := range regSubKeys(clsKey + `\shell`) {
		if sub != "a_open" {
			regDelKey(clsKey + `\shell\` + sub)
		}
	}

	// 挂载/解压动词改由 MirboxMenu.dll 的 IExplorerCommand 提供（按选中个数换文案、带 logo），
	// 清掉旧静态动词，否则老菜单里重复出现
	regDelKey(base + `\SystemFileAssociations\.` + e + `\shell\MirboxMount`)
	regDelKey(base + `\SystemFileAssociations\.` + e + `\shell\MirboxExtract`)
}

func regSetDefault(key, val string) {
	runHidden("reg", "add", key, "/ve", "/t", "REG_SZ", "/d", val, "/f")
}

func regQueryDefault(key string) string {
	out, err := runHidden("reg", "query", key, "/ve")
	if err != nil {
		return ""
	}
	out = decodeANSI(out)
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "REG_SZ") {
			f := strings.Fields(line)
			if len(f) >= 3 {
				return strings.Join(f[2:], " ")
			}
		}
	}
	return ""
}

func regAddKey(key string) { runHidden("reg", "add", key, "/f") }

// regDeleteUserChoice：UserChoice 子键带「禁写」保护，reg delete / .NET 先按写权限
// 开子键会被拒；用父键句柄 RegDeleteKey 直接删（DELETE 权限是放行的）。
func regDeleteUserChoice(ext string) {
	parent := `Software\Microsoft\Windows\CurrentVersion\Explorer\FileExts\.` + ext
	var h uintptr
	r, _, _ := pRegOpenKeyEx.Call(0x80000001, uintptr(unsafe.Pointer(u16(parent))), 0, 0x00020019, uintptr(unsafe.Pointer(&h)))
	if r != 0 || h == 0 {
		regDelKey(`HKCU\` + parent + `\UserChoice`)
		return
	}
	pRegDeleteKey.Call(h, uintptr(unsafe.Pointer(u16("UserChoice"))))
	pRegCloseKey.Call(h)
}

func regSubKeys(key string) []string {
	out, err := runHidden("reg", "query", key)
	if err != nil {
		return nil
	}
	// reg 输出用全名（HKEY_CURRENT_USER），入参可能是缩写（HKCU）
	full := strings.Replace(key, `HKCU\`, `HKEY_CURRENT_USER\`, 1)
	full = strings.Replace(full, `HKLM\`, `HKEY_LOCAL_MACHINE\`, 1)
	var subs []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, full+`\`) {
			subs = append(subs, strings.TrimPrefix(line, full+`\`))
		}
	}
	return subs
}

// doInstall：全部注册表写入放在 Go 里，避免 PowerShell 引号/通配符坑
func doInstall() int {
	exe, err := os.Executable()
	if err != nil {
		return 0
	}
	ico := filepath.Join(filepath.Dir(exe), "Mirbox.ico")
	if _, err := os.Stat(ico); err != nil {
		ico = exe
	}
	base := `HKCU\Software\Classes`
	ok := 0
	for _, e := range assocExts {
		associateExt(e, exe, ico)
		ok++
	}

	// 打开方式 / 默认应用列表
	app := base + `\Applications\Mirbox.exe`
	regAddKey(app)
	regAddKey(app + `\shell\open\command`)
	regAddKey(app + `\SupportedTypes`)
	regSetDefault(app+`\shell\open\command`, `"`+exe+`" "%1"`)
	regSet(app, "FriendlyAppName", "镜匣 Mirbox")
	for _, e := range allExts {
		runHidden("reg", "add", app+`\SupportedTypes`, "/v", "."+e, "/t", "REG_SZ", "/d", "", "/f")
	}

	// 压缩菜单改由 MirboxMenu.dll 的 IExplorerCommand 提供（文件/文件夹/多选都支持），清掉旧静态动词
	for _, k := range []string{
		base + `\*\shell\MirboxCompress`, base + `\*\shell\MirboxAdd`, base + `\*\shell\MirboxZip`,
		base + `\Directory\shell\MirboxCompress`, base + `\Directory\shell\MirboxAdd`, base + `\Directory\shell\MirboxZip`,
	} {
		regDelKey(k)
	}

	// 多选「解压全部」改由 MirboxMenu.dll 的 IExplorerCommand 提供，清掉旧静态动词
	regDelKey(base + `\*\shell\MirboxExtractAll`)

	// 盘符右键：静态动词（Win11 现代菜单直接可见）。
	// 不加 AppliesTo：Win11 现代菜单不算该条件，会把菜单项整个隐藏；改由 --unmount 识别 Mirbox 盘
	clsid := `{7A3F9C21-5B4E-4C8A-9E51-2D77410B8E63}`
	dkey := base + `\Drive\shell\MirboxUnmount`
	regAddKey(dkey)
	regAddKey(dkey + `\command`)
	regSetDefault(dkey, "卸载 Mirbox 磁盘")
	regDelValue(dkey, "AppliesTo")
	regSet(dkey, "MultiSelectModel", "Single")
	if _, err := os.Stat(filepath.Join(filepath.Dir(exe), "Mirbox.ico")); err == nil {
		regSet(dkey, "Icon", filepath.Join(filepath.Dir(exe), "Mirbox.ico"))
	}
	regSetDefault(dkey+`\command`, `"`+exe+`" --unmount "%1"`)
	// 旧版经典 shell 扩展 DLL 在 Win11 现代菜单里不显示，清掉注册
	regDelKey(base + `\Drive\shellex\ContextMenuHandlers\Mirbox`)
	regDelKey(base + `\CLSID\` + clsid)

	// 右键菜单扩展：IExplorerCommand 新老菜单都认，且能拿到选中个数——
	// 压缩包：单选「解压 文件名」+「挂载为盘符」，多选「解压全部」；
	// 文件/文件夹（含多选）：「添加到压缩包...」「压缩为 .mb」「压缩为 .zip」，均带 logo
	mclsidE := `{7E2B8C53-1A4D-4E7F-9B6A-3C8D5E2F1A02}`
	mclsidM := `{8F3C9D64-2B5E-4F80-AC7B-4D9E6F3A2B13}`
	mclsidA := `{5D8E9F76-3C2B-4A82-9E4C-6D8F7A4B3C25}`
	mclsidB := `{6E9F0A87-4D3C-4B93-AF5D-7E908B5C4D36}`
	mclsidZ := `{7F0A1B98-5E4D-4CA4-B06E-8FA19C6D5E47}`
	dll := filepath.Join(filepath.Dir(exe), "MirboxMenu.dll")
	if _, err := os.Stat(dll); err == nil {
		for _, c := range []string{mclsidE, mclsidM, mclsidA, mclsidB, mclsidZ} {
			ck := base + `\CLSID\` + c + `\InprocServer32`
			regAddKey(ck)
			regSetDefault(ck, dll)
			regSet(ck, "ThreadingModel", "Apartment")
		}
		ek := base + `\*\shell\MirboxECExtract`
		regAddKey(ek)
		regSet(ek, "ExplorerCommandHandler", mclsidE)
		mk := base + `\*\shell\MirboxECMount`
		regAddKey(mk)
		regSet(mk, "ExplorerCommandHandler", mclsidM)
		for _, p := range []struct{ key, clsid string }{
			{`\*\shell\MirboxECAdd`, mclsidA},
			{`\*\shell\MirboxECMb`, mclsidB},
			{`\*\shell\MirboxECZip`, mclsidZ},
			{`\Directory\shell\MirboxECAdd`, mclsidA},
			{`\Directory\shell\MirboxECMb`, mclsidB},
			{`\Directory\shell\MirboxECZip`, mclsidZ},
		} {
			k := base + p.key
			regAddKey(k)
			regSet(k, "ExplorerCommandHandler", p.clsid)
		}
	}
	// 旧 IContextMenu 注册与 EC 在老菜单里重复，清掉
	regDelKey(base + `\*\shellex\ContextMenuHandlers\MirboxMenu`)
	regDelKey(base + `\Directory\shellex\ContextMenuHandlers\MirboxMenu`)
	regDelKey(base + `\CLSID\{5E8A2C41-9D3B-4F6A-8C2E-1A9B7D5E3F01}`)
	pSHChangeNotify.Call(0x08000000, 0, 0, 0) // SHCNE_ASSOCCHANGED：让资源管理器立刻重读图标/默认程序
	return ok
}

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		startUpdateCheck()
		// 便携版：没有关联到本机时先提示，用户同意后只写 HKCU（不需要管理员）。
		if isPortable() && !portableRegistered() {
			if msgBoxYesNo("镜匣 Mirbox（便携版）",
				"镜匣还没有关联到本机。\n\n"+
					"右键菜单（挂载为盘符 / 解压 / 压缩）和文件格式关联都还没有注册，\n"+
					"所以现在右键压缩包看不到 Mirbox 的菜单。\n\n"+
					"要现在关联吗？\n"+
					"只写当前用户的注册表，不需要管理员权限；\n"+
					"以后可以用 Mirbox.exe --unregister 撤销。") {
				doInstall()
			}
		}
		runGUI("")
		return
	}
	attachParentConsole()

	switch args[0] {
	case "-h", "--help":
		fmt.Println(doc)
		return
	case "--gui":
		runGUI("")
		return
	case "--register":
		doInstall()
		return
	case "--unregister":
		doUninstall()
		return
	case "--check-update":
		cmdCheckUpdate()
		return
	case "--unmount":
		for _, a := range args[1:] {
			a = strings.TrimSpace(a)
			if a == "" {
				continue
			}
			letter := strings.ToUpper(string(a[0])) + ":"
			if findRecord(letter) == nil {
				msgBox("Mirbox", letter+" 不是 Mirbox 挂载的磁盘，无需卸载。")
				continue
			}
			if err := stopMount(letter); err != nil {
				msgBox("Mirbox", "卸载失败："+err.Error())
			} else {
				fmt.Println("已卸载", letter)
			}
		}
		return
	case "--extractall":
		var paths []string
		for _, a := range args[1:] {
			a = strings.TrimSpace(a)
			if a == "" {
				continue
			}
			abs, err := filepath.Abs(a)
			if err != nil {
				continue
			}
			if st, err := os.Stat(abs); err != nil || st.IsDir() || !isArchive(abs) {
				continue
			}
			paths = append(paths, abs)
		}
		if len(paths) == 0 {
			msgBox("Mirbox", "没有可解压的压缩包。")
			return
		}
		if len(paths) == 1 {
			batchExtractAll(paths[0], !hasConsole())
		} else if !hasConsole() {
			runExtractUI(paths, true)
		} else {
			runExtractAll(paths)
		}
		return
	case "--compressdlg":
		var paths []string
		listFile := ""
		for i := 1; i < len(args); i++ {
			if args[i] == "--list" && i+1 < len(args) {
				listFile = args[i+1]
				i++
			} else {
				paths = append(paths, args[i])
			}
		}
		paths = append(paths, readSelList(listFile)...)
		if len(paths) == 0 {
			os.Exit(2)
		}
		runDialogOnly(paths)
		return
	case "--mount":
		rc := 0
		for _, f := range args[1:] {
			abs, err := filepath.Abs(f)
			if err != nil {
				abs = f
			}
			if r := findRecordBySource(abs); r != nil {
				fmt.Printf("已挂载 %s -> %s\n", abs, r.Drive)
				continue
			}
			r, err := spawn(abs)
			if err != nil {
				fmt.Printf("挂载失败 %s: %v\n", abs, err)
				rc = 1
				continue
			}
			fmt.Printf("挂载 %s -> %s  [%s]\n", abs, r.Drive, r.Engine)
		}
		if rc != 0 {
			os.Exit(1)
		}
		return
	case "-l":
		rs := loadRecords()
		if len(rs) == 0 {
			fmt.Println("（没有挂载）")
		}
		for _, r := range rs {
			fmt.Printf("%s  <-  %s  [%s] pid=%d\n", r.Drive, r.Source, r.Engine, r.PID)
		}
		return
	case "-u":
		if len(args) < 2 {
			fmt.Println("用法: Mirbox.exe -u F:")
			os.Exit(2)
		}
		if err := stopMount(args[1]); err != nil {
			fmt.Println("失败:", err)
			os.Exit(1)
		}
		fmt.Println("已卸载", args[1])
		return
	case "-U":
		rs := loadRecords()
		n := 0
		for _, r := range rs {
			if stopMount(r.Drive) == nil {
				n++
			}
		}
		fmt.Println("全部卸载:", n)
		return
	case "--daemon":
		if len(args) < 2 {
			os.Exit(2)
		}
		drive := ""
		if len(args) > 2 {
			drive = strings.ToUpper(args[2])
		}
		if err := doMount(args[1], drive); err != nil {
			lastError(err.Error())
			os.Exit(1)
		}
		return
	case "--compress":
		var paths []string
		out, fast, forceMax := "", false, false
		dictMB, threads, openFolder := 0, 0, false
		format, kind, listFile := "", "auto", ""
		for i := 1; i < len(args); i++ {
			switch args[i] {
			case "-o":
				if i+1 < len(args) {
					out = args[i+1]
					i++
				}
			case "--fast":
				fast = true
			case "--max":
				forceMax = true
			case "--dict":
				if i+1 < len(args) {
					dictMB, _ = strconv.Atoi(args[i+1])
					i++
				}
			case "--threads":
				if i+1 < len(args) {
					threads, _ = strconv.Atoi(args[i+1])
					i++
				}
			case "--open":
				openFolder = true
			case "--format":
				if i+1 < len(args) {
					format = args[i+1]
					i++
				}
			case "--kind":
				if i+1 < len(args) {
					kind = args[i+1]
					i++
				}
			case "--list":
				if i+1 < len(args) {
					listFile = args[i+1]
					i++
				}
			default:
				paths = append(paths, args[i])
			}
		}
		paths = append(paths, readSelList(listFile)...)
		if !hasConsole() {
			runCompressUI(paths, out, fast, forceMax, kind, dictMB, threads, format)
			return
		}
		if err := doCompress(context.Background(), paths, out, fast, forceMax, kind, dictMB, threads, openFolder, format, "", 0, nil); err != nil {
			fmt.Println("压缩失败:", err)
			lastError(err.Error())
			os.Exit(1)
		}
		return
	case "--extract":
		if len(args) < 2 {
			os.Exit(2)
		}
		if !hasConsole() {
			runExtractUI([]string{args[1]}, false)
			return
		}
		if err := doExtract(args[1]); err != nil {
			lastError(err.Error())
			msgBox("Mirbox 解压失败", err.Error())
			os.Exit(1)
		}
		return
	case "--setdefault":
		t := ""
		if len(args) > 1 {
			t = args[1]
		}
		if err := doSetDefault(t); err != nil {
			fmt.Println("打开「打开方式」失败:", err)
			os.Exit(1)
		}
		fmt.Println("已打开「打开方式」：选『Mirbox』并勾选『始终使用此应用』")
		return
	case "--install":
		n := doInstall()
		fmt.Println("已注册扩展名:", n)
		return
	case "--uninstall-full":
		doUninstallFull()
		return
	case "--uninstall":
		n := doUninstall()
		fmt.Println("已卸载，清理挂载:", n)
		if !hasConsole() {
			msgBox("Mirbox", "已卸载：文件关联已清除，安装前的默认程序已还原。")
		}
		return
	}

	// 位置参数 = 用「打开方式」打开 → 浏览窗口（不挂载）
	if len(args) == 1 {
		if st, err := os.Stat(args[0]); err == nil && !st.IsDir() {
			runGUI(args[0])
			return
		}
	}
	// 其它情况保持 CLI 挂载
	rc := 0
	for _, f := range args {
		abs, err := filepath.Abs(f)
		if err != nil {
			abs = f
		}
		if r := findRecordBySource(abs); r != nil {
			fmt.Printf("已挂载 %s -> %s\n", abs, r.Drive)
			continue
		}
		r, err := spawn(abs)
		if err != nil {
			fmt.Printf("挂载失败 %s: %v\n", abs, err)
			logf("spawn fail %s: %v", abs, err)
			rc = 1
			continue
		}
		fmt.Printf("挂载 %s -> %s  [%s]\n", abs, r.Drive, r.Engine)
	}
	if rc != 0 && len(args) == 1 && !hasConsole() {
		// 双击场景：给个可见提示
		if b, err := os.ReadFile(filepath.Join(dataDir(), "last-error.txt")); err == nil {
			msgBox("Mirbox 挂载失败", string(b))
		}
	}
	if rc != 0 {
		os.Exit(1)
	}
}
