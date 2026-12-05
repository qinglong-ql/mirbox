package main

// CUE + BIN 光盘镜像：把数据轨的裸扇区（2352/2336）转换成标准 2048 扇区的临时 ISO，
// 再交给 7-Zip 引擎按需读取。只处理第一条数据轨，后续音轨忽略。

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

type cueTrack struct {
	mode  string // MODE1/2352 / MODE2/2352 / MODE2/2336 / MODE1/2048
	file  string
	start int64 // INDEX 01 的帧号
}

var (
	cueFileRe  = regexp.MustCompile(`(?mi)^\s*FILE\s+"?([^"\r\n]+?)"?\s+(BINARY|MOTOROLA|AIFF|WAVE|MP3)\s*$`)
	cueTrackRe = regexp.MustCompile(`(?mi)^\s*TRACK\s+(\d+)\s+(\S+)\s*$`)
	cueIndexRe = regexp.MustCompile(`(?mi)^\s*INDEX\s+(\d+)\s+(\d+):(\d+):(\d+)\s*$`)
)

// parseCue：返回数据轨、它所在的 bin 文件、该轨结束帧（下一轨起点或 0 表示到文件尾）。
func parseCue(cuePath string) (cueTrack, string, int64, error) {
	raw, err := os.ReadFile(cuePath)
	if err != nil {
		return cueTrack{}, "", 0, err
	}
	text := decodeANSI(string(raw))
	base := filepath.Dir(cuePath)

	var (
		curFile string
		tracks  []cueTrack
		haveIdx = map[int]bool{}
		dataIdx = -1
	)
	lines := strings.Split(text, "\n")
	for _, line := range lines {
		if m := cueFileRe.FindStringSubmatch(line); m != nil {
			curFile = strings.TrimSpace(m[1])
			continue
		}
		if m := cueTrackRe.FindStringSubmatch(line); m != nil {
			tracks = append(tracks, cueTrack{mode: strings.ToUpper(m[2]), file: curFile})
			continue
		}
		if m := cueIndexRe.FindStringSubmatch(line); m != nil {
			if strings.TrimSpace(m[1]) != "01" || len(tracks) == 0 || haveIdx[len(tracks)-1] {
				continue
			}
			mm, _ := strconv.Atoi(m[2])
			ss, _ := strconv.Atoi(m[3])
			ff, _ := strconv.Atoi(m[4])
			tracks[len(tracks)-1].start = int64(mm*60+ss)*75 + int64(ff)
			haveIdx[len(tracks)-1] = true
		}
	}
	if len(tracks) == 0 {
		return cueTrack{}, "", 0, fmt.Errorf("CUE 里没有 TRACK")
	}
	for i, tr := range tracks {
		if !strings.HasPrefix(tr.mode, "AUDIO") {
			dataIdx = i
			break
		}
	}
	if dataIdx < 0 {
		return cueTrack{}, "", 0, fmt.Errorf("CUE 里没有数据轨（只有音轨）")
	}
	dt := tracks[dataIdx]
	if dt.file == "" {
		return cueTrack{}, "", 0, fmt.Errorf("CUE 没有 FILE 行")
	}
	var end int64
	for i := dataIdx + 1; i < len(tracks); i++ {
		if tracks[i].file == dt.file {
			end = tracks[i].start
			break
		}
	}
	bin := dt.file
	if !filepath.IsAbs(bin) {
		bin = filepath.Join(base, bin)
	}
	return dt, bin, end, nil
}

func sectorLayout(mode string) (size, off int64, err error) {
	switch mode {
	case "MODE1/2048":
		return 2048, 0, nil
	case "MODE1/2352":
		return 2352, 16, nil
	case "MODE2/2352":
		return 2352, 24, nil
	case "MODE2/2336":
		return 2336, 8, nil
	}
	return 0, 0, fmt.Errorf("暂不支持的轨道模式: %s", mode)
}

func convertBinToISO(bin string, t cueTrack, endFrame int64, out string) error {
	sec, off, err := sectorLayout(t.mode)
	if err != nil {
		return err
	}
	in, err := os.Open(bin)
	if err != nil {
		return err
	}
	defer in.Close()
	fi, err := in.Stat()
	if err != nil {
		return err
	}
	total := fi.Size() / sec
	if endFrame > 0 && endFrame < total {
		total = endFrame
	}
	if _, err := in.Seek(t.start*sec, io.SeekStart); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(out), 0755); err != nil {
		return err
	}
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	w := bufio.NewWriterSize(f, 4<<20)
	buf := make([]byte, int(sec)*256) // 一次 256 个扇区
	remain := total - t.start
	for remain > 0 {
		n := int64(len(buf)) / sec
		if n > remain {
			n = remain
		}
		want := int(n * sec)
		got, err := io.ReadFull(in, buf[:want])
		if err != nil && err != io.ErrUnexpectedEOF {
			f.Close()
			os.Remove(out)
			return err
		}
		sectors := int64(got) / sec
		for i := int64(0); i < sectors; i++ {
			s := i * sec
			if _, err := w.Write(buf[s+off : s+off+2048]); err != nil {
				f.Close()
				os.Remove(out)
				return err
			}
		}
		remain -= sectors
		if got < want {
			break
		}
	}
	if err := w.Flush(); err != nil {
		f.Close()
		os.Remove(out)
		return err
	}
	return f.Close()
}

// convertDisc：把 CUE 引用的数据轨转成临时 ISO（放挂载缓存目录，卸载即删）。
func (a *Archive) convertDisc(cuePath string) (string, error) {
	tr, bin, end, err := parseCue(cuePath)
	if err != nil {
		return "", err
	}
	out := filepath.Join(a.ensureCacheDir(), "disc.iso")
	if err := convertBinToISO(bin, tr, end, out); err != nil {
		return "", fmt.Errorf("CUE/BIN 转换失败: %v", err)
	}
	if fi, err := os.Stat(out); err == nil {
		cacheTouch(out, fi.Size())
		cachePin(out) // 挂载期间不允许被 LRU 淘汰
	}
	return out, nil
}

// findCueForBin：同名 .cue 不在时，扫同目录的 cue，看哪条 FILE 指向这个 bin。
func findCueForBin(binPath string) string {
	dir := filepath.Dir(binPath)
	want := strings.ToLower(filepath.Base(binPath))
	ents, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".cue") {
			continue
		}
		p := filepath.Join(dir, e.Name())
		if _, bin, _, err := parseCue(p); err == nil && strings.ToLower(filepath.Base(bin)) == want {
			return p
		}
	}
	return ""
}
