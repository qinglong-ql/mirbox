package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// makeEncZip：用自带 7z 生成 ZipCrypto 加密包（content: hello pw:1234）
func makeEncZip(t *testing.T) string {
	t.Helper()
	t.Setenv("MIRBOX_7Z", filepath.Join("..", "vendor", "Mirbox7z.exe"))
	sz := find7z()
	if sz == "" {
		t.Skip("本机没有 7z.exe")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "hello.txt")
	os.WriteFile(src, []byte("hello encrypted"), 0644)
	zipPath := filepath.Join(dir, "enc.zip")
	cmd := exec.Command(sz, "a", "-tzip", "-p1234", "-mx=1", zipPath, src)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("生成加密 zip 失败: %v %s", err, out)
	}
	return zipPath
}

func TestEncryptedZipNeedsPassword(t *testing.T) {
	p := makeEncZip(t)
	if _, err := openArchivePw(p, ""); err != errNeedPassword {
		t.Fatalf("无密码应返回 errNeedPassword，实际: %v", err)
	}
}

func TestEncryptedZipWrongPassword(t *testing.T) {
	p := makeEncZip(t)
	_, err := openArchivePw(p, "wrong")
	if err != errWrongPassword {
		t.Fatalf("错密码应返回 errWrongPassword，实际: %v", err)
	}
}

func TestEncryptedZipOpenAndRead(t *testing.T) {	p := makeEncZip(t)
	a, err := openArchivePw(p, "1234")
	if err != nil {
		t.Fatalf("正确密码应打开成功: %v", err)
	}
	defer a.close()
	if a.Kind != "seven" {
		t.Fatalf("加密 zip 应改道 seven 引擎，实际: %s", a.Kind)
	}
	n := a.Root.kids["hello.txt"]
	if n == nil {
		t.Fatal("找不到 hello.txt")
	}
	buf := make([]byte, n.Size)
	m, err := a.readAt(n, buf, 0)
	if err != nil || m == 0 {
		t.Fatalf("读失败: m=%d err=%v", m, err)
	}
	if !strings.Contains(string(buf[:m]), "hello encrypted") {
		t.Fatalf("内容不符: %q", string(buf[:m]))
	}
}

// makeAESZip：生成 WinZip AES-256 加密包（压缩方法 99，最容易漏检的形态）
func makeAESZip(t *testing.T) string {
	t.Helper()
	t.Setenv("MIRBOX_7Z", filepath.Join("..", "vendor", "Mirbox7z.exe"))
	sz := find7z()
	if sz == "" {
		t.Skip("本机没有 7z.exe")
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "secret.txt")
	os.WriteFile(src, []byte("aes content"), 0644)
	zipPath := filepath.Join(dir, "aes.zip")
	cmd := exec.Command(sz, "a", "-tzip", "-mem=AES256", "-p1234", zipPath, src)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("生成 AES zip 失败: %v %s", err, out)
	}
	return zipPath
}

func TestAESZipDetectedAsEncrypted(t *testing.T) {
	p := makeAESZip(t)
	if _, err := openArchivePw(p, ""); err != errNeedPassword {
		t.Fatalf("AES 加密包应要求密码，实际: %v", err)
	}
}

func TestAESZipOpenWithPassword(t *testing.T) {
	p := makeAESZip(t)
	a, err := openArchivePw(p, "1234")
	if err != nil {
		t.Fatalf("AES 正确密码应打开成功: %v", err)
	}
	defer a.close()
	if a.Kind != "seven" {
		t.Fatalf("AES 包应改道 seven 引擎，实际: %s", a.Kind)
	}
	n := a.Root.kids["secret.txt"]
	if n == nil {
		t.Fatal("找不到 secret.txt")
	}
	buf := make([]byte, n.Size)
	if m, err := a.readAt(n, buf, 0); err != nil || m == 0 {
		t.Fatalf("AES 读失败: m=%d err=%v", m, err)
	}
	if !strings.Contains(string(buf), "aes content") {
		t.Fatalf("AES 内容不符: %q", string(buf))
	}
}
