package main

import (
	"archive/zip"
	"bytes"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
)

// 验证 ZIP 随机读缓存：乱序、后跳、重开都能读到正确内容。
func TestZipRandomReadCache(t *testing.T) {
	dir := t.TempDir()
	archivePath := filepath.Join(dir, "r.zip")
	data := make([]byte, 3<<20)
	rnd := rand.New(rand.NewSource(42))
	rnd.Read(data)

	zf, err := os.Create(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zf)
	w, err := zw.Create("data.bin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(data); err != nil {
		t.Fatal(err)
	}
	zw.Close()
	zf.Close()

	a, err := openArchivePw(archivePath, "")
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	a.ensureCacheDir()

	n := a.Root.kids["data.bin"]
	if n == nil {
		t.Fatal("找不到 data.bin")
	}

	// 故意乱序：先读尾部，再跳回开头，再读中间
	r := newZipReader(n, a.ensureCacheDir(), "/data.bin")
	r.acquire()
	offsets := []int64{3<<20 - 4096, 0, 1 << 20, 512, 2<<20 + 777, 3<<20 - 1}
	for _, off := range offsets {
		want := int64(4096)
		if int64(len(data))-off < want {
			want = int64(len(data)) - off
		}
		got := make([]byte, want)
		m, err := r.read(got, off)
		if err != nil && m == 0 {
			t.Fatalf("偏移 %d 读失败: %v", off, err)
		}
		if !bytes.Equal(got[:m], data[off:off+int64(m)]) {
			t.Fatalf("偏移 %d 内容不符", off)
		}
	}
	r.release()

	// 关闭归档再重开：缓存文件复用时内容仍然正确
	a.close()
	a2, err := openArchivePw(archivePath, "")
	if err != nil {
		t.Fatal(err)
	}
	defer a2.close()
	n2 := a2.Root.kids["data.bin"]
	r2 := newZipReader(n2, a2.ensureCacheDir(), "/data.bin")
	r2.acquire()
	got := make([]byte, 4096)
	m, err := r2.read(got, 1<<20)
	if err != nil && m == 0 {
		t.Fatalf("重开读失败: %v", err)
	}
	if !bytes.Equal(got[:m], data[1<<20:1<<20+int64(m)]) {
		t.Fatal("重开后内容不符")
	}
	r2.release()
}

// 验证缓存上限：写入超过上限时最久未用的文件会被淘汰。
func TestCacheEviction(t *testing.T) {
	dir := t.TempDir()
	oldLimit := diskCache.limit
	diskCache.limit = 1 << 20
	defer func() { diskCache.limit = oldLimit }()

	p1 := filepath.Join(dir, "a.bin")
	p2 := filepath.Join(dir, "b.bin")
	os.WriteFile(p1, make([]byte, 700<<10), 0644)
	cacheTouch(p1, 700<<10)
	os.WriteFile(p2, make([]byte, 700<<10), 0644)
	cacheTouch(p2, 700<<10)

	if _, err := os.Stat(p1); !os.IsNotExist(err) {
		t.Fatalf("p1 应被淘汰，实际仍存在")
	}
	if _, err := os.Stat(p2); err != nil {
		t.Fatalf("p2 不该被淘汰: %v", err)
	}
	cacheForgetDir(dir)
}
