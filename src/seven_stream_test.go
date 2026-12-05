package main

import (
	"bytes"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
)

// 7z 引擎的边解压边读：随机位置读到的内容必须正确，且不依赖文件大小。
func TestSevenStreamRead(t *testing.T) {
	t.Setenv("MIRBOX_7Z", filepath.Join("..", "vendor", "Mirbox7z.exe"))
	sz := find7z()
	if sz == "" {
		t.Skip("没有 7z.exe")
	}
	dir := t.TempDir()
	data := make([]byte, 2<<20)
	rand.New(rand.NewSource(7)).Read(data)
	src := filepath.Join(dir, "data.bin")
	if err := os.WriteFile(src, data, 0644); err != nil {
		t.Fatal(err)
	}
	arcPath := filepath.Join(dir, "x.7z")
	cmd := exec.Command(sz, "a", "-t7z", "-mx1", arcPath, src)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("生成 7z 失败: %v %s", err, out)
	}

	a, err := openArchivePw(arcPath, "")
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	n := a.Root.kids["data.bin"]
	if n == nil {
		t.Fatal("找不到 data.bin")
	}

	for _, off := range []int64{0, 1 << 20, 2<<20 - 4096, 512, 1 << 19} {
		buf := make([]byte, 4096)
		m, err := a.readSeven(n, buf, off)
		if m == 0 {
			t.Fatalf("偏移 %d 读失败: %v", off, err)
		}
		if !bytes.Equal(buf[:m], data[off:off+int64(m)]) {
			t.Fatalf("偏移 %d 内容不符", off)
		}
	}
}
