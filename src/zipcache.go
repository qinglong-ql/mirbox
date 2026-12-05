package main

// ZIP 随机读：Go 的 archive/zip 不支持 Seek，老实现每次向后跳都要从头解压，
// 游戏随机小读会退化成 O(n²)（单核跑满、Ctrl 卡住）。
//
// 新实现：顺序解压一遍，把解出来的字节按前缀写进缓存文件（缓存目录有上限），
// 之后任意偏移都能直接 ReadAt；同一文件的所有句柄共享一份缓存。
// 只有超大文件（超过缓存上限一半）退回流式读，避免把整个缓存挤爆。

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
)

type zipReader struct {
	mu     sync.Mutex
	n      *Node
	path   string
	file   *os.File
	mat    int64 // 已写入缓存的前缀长度
	rc     io.ReadCloser
	done   bool
	refs   int
	stream *zipHandle // 超大文件兜底
}

func newZipReader(n *Node, baseDir, key string) *zipReader {
	r := &zipReader{n: n}
	if baseDir == "" || (diskCache.limit > 0 && n.Size > diskCache.limit) {
		// 单个文件就超过缓存上限：走流式，避免把别人的缓存全挤掉
		r.stream = &zipHandle{n: n}
		return r
	}
	sum := sha1.Sum([]byte(key))
	r.path = filepath.Join(baseDir, "zip", hex.EncodeToString(sum[:8])+".bin")
	return r
}

// openFile：打开（或复用）缓存文件，mat 取现有长度。
func (r *zipReader) openFile() error {
	if r.file != nil {
		return nil
	}
	if r.path == "" {
		return fmt.Errorf("没有缓存路径")
	}
	if err := os.MkdirAll(filepath.Dir(r.path), 0755); err != nil {
		return err
	}
	f, err := os.OpenFile(r.path, os.O_RDWR|os.O_CREATE, 0644)
	if err != nil {
		return err
	}
	r.file = f
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	r.mat = fi.Size()
	if r.mat > r.n.Size {
		// 归档内容变了（同一路径换了包）：复用会读到脏数据，直接重建
		f.Truncate(0)
		r.mat = 0
	}
	if r.mat >= r.n.Size {
		r.done = true
	}
	cacheTouch(r.path, r.mat)
	return nil
}

// startStream：打开解压流，并把读取位置推进到 mat（复用半截缓存时只发生一次）。
func (r *zipReader) startStream() error {
	if r.rc != nil {
		return nil
	}
	rc, err := r.n.Zip.Open()
	if err != nil {
		return err
	}
	skip := r.mat
	buf := make([]byte, 256<<10)
	for skip > 0 {
		want := int64(len(buf))
		if skip < want {
			want = skip
		}
		n, err := rc.Read(buf[:want])
		skip -= int64(n)
		if err == io.EOF {
			r.done = true
			break
		}
		if err != nil {
			rc.Close()
			return err
		}
	}
	r.rc = rc
	return nil
}

// materialize：把缓存前缀补齐到 target 字节。
func (r *zipReader) materialize(target int64) error {
	if r.done || r.mat >= target {
		return nil
	}
	if err := r.startStream(); err != nil {
		return err
	}
	cachePin(r.path)
	defer cacheUnpin(r.path)
	buf := make([]byte, 1<<20)
	for r.mat < target && !r.done {
		n, err := r.rc.Read(buf)
		if n > 0 {
			if _, we := r.file.WriteAt(buf[:n], r.mat); we != nil {
				return we
			}
			r.mat += int64(n)
			cacheGrow(r.path, int64(n))
		}
		if err == io.EOF {
			r.done = true
			break
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (r *zipReader) read(buf []byte, off int64) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stream != nil {
		return r.stream.read(buf, off)
	}
	if off >= r.n.Size {
		return 0, io.EOF
	}
	if err := r.openFile(); err != nil {
		return 0, err
	}
	// 缓存文件可能已被淘汰（未打开的），检测到就重建
	if _, ok := cacheStat(r.path); !ok {
		r.file.Close()
		r.file = nil
		r.mat, r.done = 0, false
		if r.rc != nil {
			r.rc.Close()
			r.rc = nil
		}
		if err := r.openFile(); err != nil {
			return 0, err
		}
	}
	if err := r.materialize(off + int64(len(buf))); err != nil && err != io.EOF {
		return 0, err
	}
	n, err := r.file.ReadAt(buf, off)
	if err == io.EOF && n > 0 {
		err = nil
	}
	return n, err
}

// acquire/release：同一文件的多个句柄共享 reader；最后一个关掉文件句柄。
func (r *zipReader) acquire() {
	r.mu.Lock()
	r.refs++
	r.mu.Unlock()
}

func (r *zipReader) release() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.refs > 0 {
		r.refs--
	}
	if r.refs > 0 {
		return
	}
	if r.stream != nil {
		r.stream.mu.Lock()
		if r.stream.rc != nil {
			r.stream.rc.Close()
			r.stream.rc = nil
		}
		r.stream.mu.Unlock()
		return
	}
	if r.rc != nil {
		r.rc.Close()
		r.rc = nil
	}
	if r.file != nil {
		r.file.Close()
		r.file = nil
	}
}
