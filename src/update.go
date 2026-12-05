package main

// 更新检查：启动时问 GitHub 最新 Release，比版本号；有新版本就提示。
// 用户可选：自动更新（下载安装包 -> 校验 SHA256 -> 静默安装 -> 重启）
// 或手动打开 Release 页面。

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// appVersion 由构建时注入：-ldflags "-X main.appVersion=0.1.1"
var appVersion = "0.1.0"

const updateAPI = "https://api.github.com/repos/qinglong-ql/mirbox/releases/latest"
const updatePage = "https://github.com/qinglong-ql/mirbox/releases/latest"

type ghAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
}

type ghRelease struct {
	TagName string    `json:"tag_name"`
	Name    string    `json:"name"`
	Body    string    `json:"body"`
	Assets  []ghAsset `json:"assets"`
}

func httpGet(url string, timeout time.Duration) ([]byte, error) {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mirbox-Updater/"+appVersion)
	req.Header.Set("Accept", "application/vnd.github+json")
	cli := &http.Client{Timeout: timeout}
	resp, err := cli.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 8<<20))
}

func parseVer(s string) [3]int {
	s = strings.TrimSpace(strings.TrimPrefix(strings.ToLower(s), "v"))
	// 去掉 -20261202 这类后缀
	if i := strings.IndexAny(s, "-+"); i >= 0 {
		s = s[:i]
	}
	var out [3]int
	for i, p := range strings.Split(s, ".") {
		if i >= 3 {
			break
		}
		n, _ := strconv.Atoi(strings.TrimSpace(p))
		out[i] = n
	}
	return out
}

func isNewer(cur, latest string) bool {
	a, b := parseVer(cur), parseVer(latest)
	for i := 0; i < 3; i++ {
		if b[i] > a[i] {
			return true
		}
		if b[i] < a[i] {
			return false
		}
	}
	return false
}

func fetchLatest() (*ghRelease, error) {
	data, err := httpGet(updateAPI, 8*time.Second)
	if err != nil {
		return nil, err
	}
	var r ghRelease
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, err
	}
	if r.TagName == "" {
		return nil, fmt.Errorf("empty tag")
	}
	return &r, nil
}

func openURL(url string) {
	u, _ := syscall.UTF16PtrFromString(url)
	op, _ := syscall.UTF16PtrFromString("open")
	pShellExecuteW.Call(0, uintptr(unsafe.Pointer(op)), uintptr(unsafe.Pointer(u)), 0, 0, 5)
}

func findAsset(r *ghRelease, name string) string {
	for _, a := range r.Assets {
		if strings.EqualFold(a.Name, name) {
			return a.BrowserDownloadURL
		}
	}
	return ""
}

// findSetupAsset：安装包允许带版本号命名（MirboxSetup-0.1.4.exe），
// 不再因为资产改名就判定「Release 里没有安装包」。
func findSetupAsset(r *ghRelease) string {
	if u := findAsset(r, "MirboxSetup.exe"); u != "" {
		return u
	}
	for _, a := range r.Assets {
		n := strings.ToLower(a.Name)
		if strings.HasPrefix(n, "mirboxsetup") && strings.HasSuffix(n, ".exe") {
			return a.BrowserDownloadURL
		}
	}
	return ""
}

func updateResultPath() string { return filepath.Join(dataDir(), "update-result.txt") }

// downloadTo 下载到文件并返回 SHA256。
func downloadTo(url, dst string) (string, error) {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mirbox-Updater/"+appVersion)
	cli := &http.Client{Timeout: 10 * time.Minute}
	resp, err := cli.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	f, err := os.Create(dst)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(f, h), resp.Body); err != nil {
		f.Close()
		return "", err
	}
	f.Close()
	return hex.EncodeToString(h.Sum(nil)), nil
}

// autoUpdate：下载安装包 -> 校验 SHA256 -> 静默安装（会弹 UAC）。
func autoUpdate(r *ghRelease) error {
	exeURL := findSetupAsset(r)
	if exeURL == "" {
		return fmt.Errorf("Release 里没有 MirboxSetup.exe")
	}
	// 每次用新文件名：上一次下载的安装包可能还在运行，复用会被占用
	tmp := filepath.Join(os.TempDir(), fmt.Sprintf("MirboxSetup-update-%d.exe", time.Now().UnixNano()))
	logf("update: 开始下载 %s -> %s", exeURL, tmp)
	got, err := downloadTo(exeURL, tmp)
	if err != nil {
		logf("update: 下载失败 %v", err)
		return err
	}
	// 校验：优先用 Release 里的 SHA256.txt
	if shaURL := findAsset(r, "SHA256.txt"); shaURL != "" {
		if data, err := httpGet(shaURL, 15*time.Second); err == nil {
			want := ""
			for _, line := range strings.Split(string(data), "\n") {
				line = strings.TrimSpace(line)
				if len(line) >= 64 && isHex(line[:64]) {
					want = strings.ToLower(line[:64])
					break
				}
			}
			if want != "" && want != strings.ToLower(got) {
				os.Remove(tmp)
				return fmt.Errorf("安装包 SHA256 校验失败")
			}
		}
	}
	// 静默安装（安装器自己会请求管理员）；/restart 让安装器装完直接拉起新版本。
	// 安装前先清掉上次结果，安装器结束时写入 OK 或 ERR 原因。
	resPath := updateResultPath()
	os.Remove(resPath)
	u, _ := syscall.UTF16PtrFromString(tmp)
	op, _ := syscall.UTF16PtrFromString("runas")
	args, _ := syscall.UTF16PtrFromString("/silent /restart")
	ret, _, _ := pShellExecuteW.Call(0, uintptr(unsafe.Pointer(op)), uintptr(unsafe.Pointer(u)), uintptr(unsafe.Pointer(args)), 0, 1)
	if ret <= 32 {
		return fmt.Errorf("启动安装器失败（可能取消了 UAC）")
	}
	// 等安装结果：安装器会先结束旧进程，所以成功时本进程可能已被关闭；
	// 只要还能走到这里，就把失败原因带回去，避免「点了安装却没反应」。
	deadline := time.Now().Add(3 * time.Minute)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(resPath); err == nil {
			s := strings.TrimSpace(string(b))
			if strings.HasPrefix(s, "OK") {
				os.Remove(resPath)
				logf("update: 安装完成")
				return nil
			}
			if strings.HasPrefix(s, "ERR") {
				os.Remove(resPath)
				return fmt.Errorf("%s", strings.TrimSpace(strings.TrimPrefix(s, "ERR")))
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
	return fmt.Errorf("安装器没有返回结果（可能被安全软件拦截）")
}

func isHex(s string) bool {
	for _, c := range s {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

// promptUpdate：是=自动更新，否=打开下载页，取消=以后再说。
func promptUpdate(r *ghRelease) {
	title := "镜匣 Mirbox 发现新版本"
	text := fmt.Sprintf("发现新版本：%s\n当前版本：v%s\n\n%s\n\n是：自动下载并安装\n否：打开下载页面\n取消：以后再说",
		r.TagName, appVersion, firstLines(r.Body, 6))
	t, _ := syscall.UTF16PtrFromString(title)
	m, _ := syscall.UTF16PtrFromString(text)
	ret, _, _ := procMessageBoxW.Call(0, uintptr(unsafe.Pointer(m)), uintptr(unsafe.Pointer(t)), 0x03|0x40) // MB_YESNOCANCEL|MB_ICONINFORMATION
	switch ret {
	case 6: // IDYES
		if err := autoUpdate(r); err != nil {
			msgBox("镜匣 Mirbox", "自动更新失败："+err.Error()+"\n\n将为你打开下载页面。")
			openURL(updatePage)
		}
	case 7: // IDNO
		openURL(updatePage)
	}
}

func firstLines(s string, n int) string {
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	if len(lines) > n {
		lines = lines[:n]
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// startUpdateCheck：启动 3 秒后后台检查，不阻塞界面；失败静默。
func startUpdateCheck() {
	go func() {
		time.Sleep(3 * time.Second)
		r, err := fetchLatest()
		if err != nil || r == nil {
			return
		}
		if isNewer(appVersion, r.TagName) {
			promptUpdate(r)
		}
	}()
}

// cmdCheckUpdate：命令行检查，打印结果（给自动化/排查用）。
func cmdCheckUpdate() {
	out := filepath.Join(dataDir(), "update-check.txt")
	r, err := fetchLatest()
	if err != nil {
		fmt.Println("CHECK_ERR", err.Error())
		os.WriteFile(out, []byte("CHECK_ERR "+err.Error()+"\n"), 0644)
		return
	}
	if isNewer(appVersion, r.TagName) {
		line := fmt.Sprintf("NEW %s current=v%s url=%s\n", r.TagName, appVersion, updatePage)
		fmt.Print(line)
		os.WriteFile(out, []byte(line), 0644)
	} else {
		line := fmt.Sprintf("LATEST %s current=v%s\n", r.TagName, appVersion)
		fmt.Print(line)
		os.WriteFile(out, []byte(line), 0644)
	}
}

// checkUpdateUI：点「检查更新」按钮时调用；不阻塞界面。
func checkUpdateUI() {
	go func() {
		r, err := fetchLatest()
		if err != nil {
			msgBox("检查更新", "检查失败："+err.Error()+"\n\n请检查网络后重试。")
			return
		}
		if isNewer(appVersion, r.TagName) {
			promptUpdate(r)
		} else {
			msgBox("检查更新", "已是最新版本 v"+appVersion)
		}
	}()
}
