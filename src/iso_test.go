package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteISO(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "子目录", "深层"), 0755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"你好.txt":           "hello mirbox iso root",
		"子目录/资料.txt":      "nested chinese content",
		"子目录/深层/数据.bin": "deep payload 12345",
	}
	var rels []string
	for rel, content := range files {
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
		rels = append(rels, rel)
	}
	out := filepath.Join(dir, "test.iso")
	if err := writeISO(context.Background(), dir, rels, out, nil); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out)
	if err != nil || len(data) == 0 {
		t.Fatalf("iso missing or empty")
	}
	// ISO9660 主卷描述符 "CD001" 位于 0x8001
	if len(data) < 0x8800 || string(data[0x8001:0x8006]) != "CD001" {
		t.Fatalf("not a valid ISO9660 image")
	}
	for _, content := range files {
		if !bytes.Contains(data, []byte(content)) {
			t.Fatalf("iso missing content %q", content)
		}
	}
	t.Logf("iso size=%d, all %d file payloads present", len(data), len(files))
}

// 回归：.img 这类"光盘/磁盘镜像"扩展名要路由到 7-Zip 引擎，而不是直接报"不支持的格式"。
func TestImgExtensionRoutesToSeven(t *testing.T) {
	t.Setenv("MIRBOX_7Z", filepath.Join("..", "vendor", "Mirbox7z.exe"))
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "payload.txt"), []byte("img payload 123"), 0644); err != nil {
		t.Fatal(err)
	}
	iso := filepath.Join(dir, "x.iso")
	if err := writeISO(context.Background(), dir, []string{"payload.txt"}, iso, nil); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(iso)
	if err != nil {
		t.Fatal(err)
	}
	img := filepath.Join(dir, "x.img")
	if err := os.WriteFile(img, data, 0644); err != nil {
		t.Fatal(err)
	}

	a, err := openArchivePw(img, "")
	if err != nil {
		t.Fatalf(".img 应交给 7-Zip 引擎: %v", err)
	}
	defer a.close()
	if a.Kind != "seven" {
		t.Fatalf(".img 引擎应为 seven，实际 %q", a.Kind)
	}
	var target *Node
	for name, n := range a.Root.kids {
		if !n.Dir && strings.Contains(strings.ToLower(name), "payload") {
			target = n
			break
		}
	}
	if target == nil {
		t.Fatal("镜像里找不到 payload.txt")
	}
	buf := make([]byte, target.Size)
	m, err := a.readAt(target, buf, 0)
	if m == 0 {
		t.Fatalf("读取失败: %v", err)
	}
	if !bytes.Contains(buf[:m], []byte("img payload 123")) {
		t.Fatalf("内容不符: %q", buf[:m])
	}
}

func TestWriteISODir(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "子目录"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "你好.txt"), []byte("ISO 根文件内容"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "子目录", "资料.txt"), []byte("ISO 嵌套内容"), 0644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "dir.iso")
	if err := writeISO(context.Background(), dir, []string{"."}, out, nil); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"ISO 根文件内容", "ISO 嵌套内容"} {
		if !bytes.Contains(data, []byte(want)) {
			t.Fatalf("directory iso missing payload %q", want)
		}
	}
	t.Logf("dir iso size=%d, payloads present", len(data))
}