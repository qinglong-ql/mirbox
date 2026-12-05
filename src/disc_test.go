package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 把标准 ISO 包装成 MODE1/2352 的裸 BIN（每扇区 16 字节头 + 2048 数据 + 288 ECC）
func isoToRaw2352(iso []byte) []byte {
	sectors := (len(iso) + 2047) / 2048
	out := make([]byte, sectors*2352)
	for i := 0; i < sectors; i++ {
		copy(out[i*2352+16:i*2352+16+2048], iso[i*2048:minInt((i+1)*2048, len(iso))])
	}
	return out
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func TestCueBinMount(t *testing.T) {
	t.Setenv("MIRBOX_7Z", filepath.Join("..", "vendor", "Mirbox7z.exe"))
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "readme.txt"), []byte("cue bin payload 777"), 0644); err != nil {
		t.Fatal(err)
	}
	iso := filepath.Join(dir, "src.iso")
	if err := writeISO(context.Background(), dir, []string{"readme.txt"}, iso, nil); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(iso)
	if err != nil {
		t.Fatal(err)
	}
	binPath := filepath.Join(dir, "game.bin")
	if err := os.WriteFile(binPath, isoToRaw2352(raw), 0644); err != nil {
		t.Fatal(err)
	}
	cuePath := filepath.Join(dir, "game.cue")
	cue := "FILE \"game.bin\" BINARY\r\n  TRACK 01 MODE1/2352\r\n    INDEX 01 00:00:00\r\n"
	if err := os.WriteFile(cuePath, []byte(cue), 0644); err != nil {
		t.Fatal(err)
	}

	a, err := openArchivePw(cuePath, "")
	if err != nil {
		t.Fatalf("挂载 .cue 失败: %v", err)
	}
	defer a.close()
	if a.Kind != "seven" {
		t.Fatalf("CUE/BIN 应走 seven 引擎，实际 %q", a.Kind)
	}
	var target *Node
	for name, n := range a.Root.kids {
		if !n.Dir && strings.Contains(strings.ToLower(name), "readme") {
			target = n
			break
		}
	}
	if target == nil {
		t.Fatal("转换后的 ISO 里找不到 readme.txt")
	}
	buf := make([]byte, target.Size)
	m, err := a.readAt(target, buf, 0)
	if m == 0 {
		t.Fatalf("读取失败: %v", err)
	}
	if !bytes.Contains(buf[:m], []byte("cue bin payload 777")) {
		t.Fatalf("内容不符: %q", buf[:m])
	}
}

// 直接挂 .bin 时，应在同目录里找到引用它的 .cue
func TestBinFindsSiblingCue(t *testing.T) {
	t.Setenv("MIRBOX_7Z", filepath.Join("..", "vendor", "Mirbox7z.exe"))
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "x.txt"), []byte("bin only"), 0644)
	iso := filepath.Join(dir, "s.iso")
	if err := writeISO(context.Background(), dir, []string{"x.txt"}, iso, nil); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(iso)
	binPath := filepath.Join(dir, "disc.bin")
	os.WriteFile(binPath, isoToRaw2352(raw), 0644)
	// cue 故意不叫 disc.cue，验证按 FILE 内容匹配
	os.WriteFile(filepath.Join(dir, "other.cue"), []byte("FILE \"disc.bin\" BINARY\n TRACK 01 MODE1/2352\n INDEX 01 00:00:00\n"), 0644)

	a, err := openArchivePw(binPath, "")
	if err != nil {
		t.Fatalf("挂载 .bin 失败: %v", err)
	}
	defer a.close()
	if len(a.Root.kids) == 0 {
		t.Fatal("没有索引到任何文件")
	}
}
