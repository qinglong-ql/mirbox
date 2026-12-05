package main

import (
	"context"
	"crypto/rand"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestCompressPasswordAndSplit(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "big.bin")
	data := make([]byte, 25<<20)
	if _, err := rand.Read(data); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, data, 0644); err != nil {
		t.Fatal(err)
	}
	if abs, err := filepath.Abs(filepath.Join("..", "vendor", "Mirbox7z.exe")); err == nil {
		t.Setenv("MIRBOX_7Z", abs)
	}
	sz := find7z()
	if sz == "" {
		t.Skip("no 7z.exe")
	}
	// 7z + 密码 + 分卷：随机数据压不动，25MB 应切出 3 卷
	out := filepath.Join(dir, "enc.7z")
	if err := doCompress(context.Background(), []string{src}, out, true, false, "auto", 16, 2, false, "7z", "pw123", 10<<20, nil); err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{".001", ".002", ".003"} {
		if _, err := os.Stat(out + part); err != nil {
			t.Fatalf("缺分卷 %s: %v", part, err)
		}
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatal("分卷后原文件应删除")
	}
	if b, err := exec.Command(sz, "t", "-ppw123", out+".001").CombinedOutput(); err != nil {
		t.Fatalf("分卷+加密校验失败: %v %s", err, b)
	}
	if b, err := exec.Command(sz, "t", "-pwrong", out+".001").CombinedOutput(); err == nil {
		t.Fatalf("错误密码竟通过: %s", b)
	}

	// 不加密分卷：Mirbox 自己要能打开 .001 首卷
	out2 := filepath.Join(dir, "plain.7z")
	if err := doCompress(context.Background(), []string{src}, out2, true, false, "auto", 16, 2, false, "7z", "", 10<<20, nil); err != nil {
		t.Fatal(err)
	}
	arc, err := openArchivePw(out2+".001", "")
	if err != nil {
		t.Fatalf("Mirbox 打开自己的分卷失败: %v", err)
	}
	if _, ok := arc.Root.kids["big.bin"]; !ok {
		t.Fatal("分卷里看不到 big.bin")
	}
	arc.close()

	// zip + 密码（AES256）
	out3 := filepath.Join(dir, "enc.zip")
	if err := doCompress(context.Background(), []string{src}, out3, true, false, "auto", 16, 2, false, "zip", "pw123", 0, nil); err != nil {
		t.Fatal(err)
	}
	if b, err := exec.Command(sz, "t", "-ppw123", out3).CombinedOutput(); err != nil {
		t.Fatalf("zip 加密校验失败: %v %s", err, b)
	}

	// mb + 密码：载荷必须是带密码的 7z
	out4 := filepath.Join(dir, "enc.mb")
	if err := doCompress(context.Background(), []string{src}, out4, true, false, "auto", 16, 2, false, "mb", "pw123", 0, nil); err != nil {
		t.Fatal(err)
	}
	payload, method, err := unwrapMB(out4)
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(payload)
	if method != mbLzma2 {
		t.Fatal("加密 mb 应走 LZMA2 载荷")
	}
	if b, err := exec.Command(sz, "t", "-ppw123", payload).CombinedOutput(); err != nil {
		t.Fatalf("mb 加密校验失败: %v %s", err, b)
	}
	// .mb 挂载：整包解到缓存（不再逐文件起 7z 引擎），密码校验走解压本身
	if _, err := openArchivePw(out4, ""); err != errNeedPassword {
		t.Fatalf("无密码应要求密码，实际: %v", err)
	}
	if _, err := openArchivePw(out4, "wrong"); err != errWrongPassword {
		t.Fatalf("错密码应返回 errWrongPassword，实际: %v", err)
	}
	arcMB, err := openArchivePw(out4, "pw123")
	if err != nil {
		t.Fatalf(".mb 正确密码应打开成功: %v", err)
	}
	if arcMB.Kind != "dir" {
		t.Fatalf(".mb 应整包解到缓存（dir），实际: %s", arcMB.Kind)
	}
	if n := arcMB.Root.kids["big.bin"]; n == nil || n.Size != int64(len(data)) {
		t.Fatalf("解出的文件不符: %+v", n)
	}
	arcMB.close()

	// tar + 密码：明确报错
	out5 := filepath.Join(dir, "no.tar")
	if err := doCompress(context.Background(), []string{src}, out5, true, false, "auto", 16, 2, false, "tar", "pw123", 0, nil); err == nil {
		t.Fatal("tar+密码 应报错")
	}
}