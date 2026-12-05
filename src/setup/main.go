package main

// 镜匣 Mirbox 双击安装器：单文件、自带全部组件，GUI 子系统（无控制台黑窗）。
// 非管理员时自动请求 UAC 提权；全自动安装到 C:\Program Files\Mirbox；
// 调用 Mirbox.exe --install 写关联/图标/右键菜单；桌面与开始菜单建「镜匣」快捷方式；
// 登记卸载入口；完成后弹一个完成提示框。/uninstall 还原关联并删除；/silent 不弹框（供自动化）。

import (
	"bytes"
	_ "embed"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// 载荷以 7z 固实压缩后内嵌：7.7MB 的文件体压到约 3.8MB，
// 安装器因此从 9.7MB 降到 6MB 以内，功能与界面完全不变。
//
//go:embed payload.7z
var payloadArchive []byte

// extractor.exe 是随包的解压器（7-Zip 控制台版，x64），负责把 payload.7z 展开。
//
//go:embed extractor.exe
var extractorExe []byte

// 7z.dll 是 extractor.exe 的解码库（LZMA2/BCJ2）；精简版 7z.exe 启动时必须与它同目录，
// 否则会报 "Codec Load Error" 并以退出码 2 失败。
//
//go:embed 7z.dll
var extractorDll []byte

// 安装向导窗口图标单独内嵌（不参与 7z 载荷，窗口创建时直接写临时文件加载）。
//
//go:embed payload/Mirbox.ico
var setupIcon []byte

var (
	advapi32 = syscall.NewLazyDLL("advapi32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	user32   = syscall.NewLazyDLL("user32.dll")

	pOpenProcessToken    = advapi32.NewProc("OpenProcessToken")
	pGetTokenInformation = advapi32.NewProc("GetTokenInformation")
	pShellExecuteW       = shell32.NewProc("ShellExecuteW")
	pMoveFileExW         = kernel32.NewProc("MoveFileExW")
	pMessageBoxW         = user32.NewProc("MessageBoxW")
)

func u16(s string) *uint16 {
	p, _ := syscall.UTF16PtrFromString(s)
	return p
}

var logw *os.File

func say(a ...any) {
	fmt.Fprintln(os.Stdout, a...)
	if logw != nil {
		fmt.Fprintln(logw, a...)
	}
}

func isAdmin() bool {
	var tok syscall.Token
	// TOKEN_QUERY = 0x0008
	r, _, _ := pOpenProcessToken.Call(^uintptr(0), 0x0008, uintptr(unsafe.Pointer(&tok)))
	if r == 0 {
		return false
	}
	defer tok.Close()
	var elev uint32
	var ret uint32
	// TokenElevation = 20
	r, _, _ = pGetTokenInformation.Call(uintptr(tok), 20, uintptr(unsafe.Pointer(&elev)), 4, uintptr(unsafe.Pointer(&ret)))
	return r != 0 && elev != 0
}

func elevate(args []string) {
	exe, _ := os.Executable()
	params := strings.Join(args, " ")
	pShellExecuteW.Call(0, uintptr(unsafe.Pointer(u16("runas"))), uintptr(unsafe.Pointer(u16(exe))),
		uintptr(unsafe.Pointer(u16(params))), 0, 1)
}

func run(name string, args ...string) string {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, _ := cmd.CombinedOutput()
	return string(out)
}

func targetDir() string {
	pf := os.Getenv("ProgramFiles")
	if pf == "" {
		pf = `C:\Program Files`
	}
	return filepath.Join(pf, "Mirbox")
}

// detectWinFsp：判断 WinFsp 运行时是否已就绪。
// 以 winfsp-x64.dll 为准（挂载真正依赖它），驱动文件作为补充判据。
func detectWinFsp() bool {
	for _, c := range []string{
		filepath.Join(os.Getenv("ProgramFiles"), `WinFsp\bin\winfsp-x64.dll`),
		filepath.Join(os.Getenv("ProgramFiles(x86)"), `WinFsp\bin\winfsp-x64.dll`),
		`C:\Windows\System32\drivers\winfsp.sys`,
	} {
		if c == "" {
			continue
		}
		if _, err := os.Stat(c); err == nil {
			return true
		}
	}
	return false
}

// installWinFsp：用随包的 winfsp.msi 静默安装挂载运行时。
// 已装则立即返回；装完最多等 20 秒让 MSI 落盘，返回最终是否可用。
func installWinFsp(dir string) bool {
	if detectWinFsp() {
		return true
	}
	msi := filepath.Join(dir, "winfsp.msi")
	if _, err := os.Stat(msi); err != nil {
		return false
	}
	run("msiexec", "/i", msi, "/qn", "/norestart")
	for i := 0; i < 40; i++ {
		if detectWinFsp() {
			os.Remove(msi) // 装完就把 2MB 的安装包清掉，别留在程序目录
			return true
		}
		time.Sleep(500 * time.Millisecond)
	}
	os.Remove(msi)
	return detectWinFsp()
}

// runErr 与 run 相同，但返回错误（解压等需要判断成败的步骤用）。
func runErr(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Run()
}

// writePayload：把内嵌的 payload.7z 展开到临时目录，再逐个落到安装目录。
// 与旧实现一样保留「内容未变则跳过」和「占用中的文件先改名」两个行为。
func writePayload(dir string, prog func(done, total int)) error {
	tmp, err := os.MkdirTemp("", "mirbox-payload-")
	if err != nil {
		return fmt.Errorf("创建临时目录失败: %w", err)
	}
	defer os.RemoveAll(tmp)

	z7 := filepath.Join(tmp, "7z.exe")
	if err := os.WriteFile(z7, extractorExe, 0755); err != nil {
		return fmt.Errorf("写入解压器失败: %w", err)
	}
	dll := filepath.Join(tmp, "7z.dll")
	if err := os.WriteFile(dll, extractorDll, 0644); err != nil {
		return fmt.Errorf("写入解压库失败: %w", err)
	}
	arc := filepath.Join(tmp, "payload.7z")
	if err := os.WriteFile(arc, payloadArchive, 0644); err != nil {
		return fmt.Errorf("写入载荷失败: %w", err)
	}

	out := filepath.Join(tmp, "out")
	if err := os.MkdirAll(out, 0755); err != nil {
		return err
	}
	if err := runErr(z7, "x", arc, "-o"+out, "-y", "-bso0", "-bsp0"); err != nil {
		return fmt.Errorf("解压组件失败: %w", err)
	}

	entries, err := os.ReadDir(out)
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		return fmt.Errorf("载荷为空，安装包可能损坏")
	}

	for i, e := range entries {
		name := e.Name()
		// 载荷为编译期固定文件名；仍校验不含路径分量，确保只落在安装目录内
		if name != filepath.Base(name) || strings.Contains(name, "..") || e.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(out, name))
		if err != nil {
			return err
		}
		dst := filepath.Join(dir, name)
		if filepath.Dir(dst) != dir {
			continue
		}
		// 内容没变的文件跳过：避免占用中的 dll 被改名后留下 .old 残骸
		if old, err := os.ReadFile(dst); err == nil && bytes.Equal(old, data) {
			if prog != nil {
				prog(i+1, len(entries))
			}
			continue
		}
		// 运行中的 exe / 被资源管理器加载的右键 DLL 无法直接覆盖：
		// 先改名挪走再写新文件；改名都失败（被锁）就登记到重启时替换，不让整次更新失败。
		if _, err := os.Stat(dst); err == nil {
			if rerr := os.Rename(dst, dst+".old"); rerr != nil {
				newPath := dst + ".new"
				if werr := os.WriteFile(newPath, data, 0755); werr == nil {
					r, _, _ := pMoveFileExW.Call(uintptr(unsafe.Pointer(u16(newPath))), uintptr(unsafe.Pointer(u16(dst))), 5) // REPLACE_EXISTING|DELAY_UNTIL_REBOOT
					if r != 0 {
						if prog != nil {
							prog(i+1, len(entries))
						}
						continue
					}
					os.Remove(newPath)
				}
				return fmt.Errorf("写入 %s 失败：文件被占用，请重启后再更新", name)
			}
		}
		if err := os.WriteFile(dst, data, 0755); err != nil {
			os.Rename(dst+".old", dst) // 写失败就还原，别把用户原来的文件弄丢
			return fmt.Errorf("写入 %s 失败: %w", name, err)
		}
		os.Remove(dst + ".old")
		if prog != nil {
			prog(i+1, len(entries))
		}
	}
	return nil
}

func regAdd(args ...string) { run("reg", append([]string{"add"}, args...)...) }

// stopRunning：结束正在运行的镜匣进程。更新时旧版还占着 Mirbox.exe，
// 不先退出就会出现「点了安装但装不上」。
func stopRunning() {
	for _, name := range []string{"Mirbox.exe", "MirboxZpaq.exe", "Mirbox7z.exe"} {
		run("taskkill", "/im", name, "/f")
	}
	time.Sleep(800 * time.Millisecond)
}

// writeUpdateResult：把安装结果留给更新器读取（成功 OK / 失败 ERR 原因）。
func writeUpdateResult(s string) {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		return
	}
	d := filepath.Join(base, "Mirbox")
	os.MkdirAll(d, 0755)
	os.WriteFile(filepath.Join(d, "update-result.txt"), []byte(s), 0644)
}

func msgBox(text string) {
	// MB_OK | MB_ICONINFORMATION | MB_SETFOREGROUND
	pMessageBoxW.Call(0, uintptr(unsafe.Pointer(u16(text))), uintptr(unsafe.Pointer(u16("镜匣 Mirbox"))), 0x40|0x10000)
}

// makeShortcuts：桌面 / 开始菜单建「镜匣」快捷方式（按勾选）。
// 桌面必须问系统要真实路径（可能被重定向到别的盘/OneDrive），写死 %USERPROFILE%\Desktop 会放错地方。
func makeShortcuts(exe, dir string, desk, sm bool) {
	var folders []string
	if desk {
		folders = append(folders, `[Environment]::GetFolderPath('Desktop')`)
	}
	if sm {
		folders = append(folders, `[Environment]::GetFolderPath('Programs')`)
	}
	if len(folders) == 0 {
		return
	}
	ps := `$ws=New-Object -ComObject WScript.Shell; ` +
		`foreach($p in @(` + strings.Join(folders, ",") + `)){ ` +
		`Remove-Item (Join-Path $p 'Mirbox.lnk') -Force -ErrorAction SilentlyContinue; ` +
		`$sc=$ws.CreateShortcut((Join-Path $p '镜匣.lnk')); ` +
		`$sc.TargetPath='` + exe + `'; $sc.WorkingDirectory='` + dir + `'; $sc.IconLocation='` + filepath.Join(dir, "Mirbox.ico") + `,0'; $sc.Save() }`
	if sm {
		// 开始菜单里给一个看得见的卸载入口，不用去「设置 → 应用」里翻
		ps += `; Remove-Item (Join-Path ([Environment]::GetFolderPath('Programs')) '卸载镜匣.lnk') -Force -ErrorAction SilentlyContinue; ` +
			`$u=$ws.CreateShortcut((Join-Path ([Environment]::GetFolderPath('Programs')) '卸载镜匣.lnk')); ` +
			`$u.TargetPath='` + exe + `'; $u.Arguments='--uninstall-full'; ` +
			`$u.WorkingDirectory='` + dir + `'; $u.IconLocation='` + filepath.Join(dir, "Mirbox.ico") + `,0'; $u.Save()`
	}
	run("powershell", "-NoProfile", "-Command", ps)
}

func removeShortcuts() {
	ps := `foreach($p in @([Environment]::GetFolderPath('Desktop'),[Environment]::GetFolderPath('Programs'))){ ` +
		`Remove-Item (Join-Path $p '镜匣.lnk') -Force -ErrorAction SilentlyContinue; ` +
		`Remove-Item (Join-Path $p '卸载镜匣.lnk') -Force -ErrorAction SilentlyContinue; ` +
		`Remove-Item (Join-Path $p 'Mirbox.lnk') -Force -ErrorAction SilentlyContinue }`
	run("powershell", "-NoProfile", "-Command", ps)
}

// removeWinFsp：卸载随包安装的 WinFsp（按注册表 DisplayName 找 MSI 产品码）。
func removeWinFsp() {
	ps := `$p=@('HKLM:\Software\Microsoft\Windows\CurrentVersion\Uninstall','HKLM:\Software\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall'); ` +
		`Get-ChildItem $p -ErrorAction SilentlyContinue | Where-Object { $_.GetValue('DisplayName') -like '*WinFsp*' } | ForEach-Object { $_.PSChildName }`
	out := run("powershell", "-NoProfile", "-Command", ps)
	for _, line := range strings.Split(out, "\n") {
		code := strings.TrimSpace(line)
		if strings.HasPrefix(code, "{") {
			run("msiexec", "/x", code, "/qn", "/norestart")
		}
	}
}

// installCore：安装核心逻辑，界面向导与静默安装共用。report 收进度(0-100)与状态文字。
func installCore(dir string, desk, sm bool, report func(pos int, status string)) (winfspOK bool, err error) {
	if report == nil {
		report = func(int, string) {}
	}
	report(2, "正在创建安装目录…")
	if err := os.MkdirAll(dir, 0755); err != nil {
		return false, fmt.Errorf("无法创建安装目录: %w", err)
	}
	// 更新场景：旧版还在跑，exe / 右键 DLL 被占用会写不进去，先结束它们
	report(3, "正在结束旧版进程…")
	stopRunning()
	report(5, "正在释放组件…")
	if err := writePayload(dir, func(n, total int) {
		report(5+n*40/total, "正在释放组件…")
	}); err != nil {
		return false, err
	}

	// 挂载运行时随包安装：用户装完就能直接挂盘符，不用自己去找 WinFsp。
	report(46, "正在安装挂载运行时 WinFsp…")
	winfspOK = installWinFsp(dir)
	// 无论本次是否真的跑了 MSI，安装包里那份 2.2MB 的 winfsp.msi 都不该留在程序目录。
	os.Remove(filepath.Join(dir, "winfsp.msi"))

	exe := filepath.Join(dir, "Mirbox.exe")
	report(52, "正在注册文件关联与右键菜单…")
	run(exe, "--install")

	// 安装器不再自留副本（卸载入口改由 Mirbox.exe 承担），并清掉旧版残骸。
	// 注意：MirboxMenu.dll 是右键菜单的本体，必须保留，绝不能删。
	report(70, "正在清理旧版残骸…")
	os.Remove(filepath.Join(dir, "MirboxSetup.exe"))
	os.Remove(filepath.Join(dir, "MirboxSetup.exe.old"))
	// 引擎已改名 MirboxZpaq.exe / Mirbox7z.exe，清掉旧名避免任务管理器里出现裸第三方名
	for _, old := range []string{"zpaq.exe", "zpaq64.exe", "7z.exe"} {
		os.Remove(filepath.Join(dir, old))
	}
	if olds, err := filepath.Glob(filepath.Join(dir, "*.old")); err == nil {
		for _, p := range olds {
			os.Remove(p)
		}
	}

	report(78, "正在登记卸载入口…")
	arp := `HKLM\Software\Microsoft\Windows\CurrentVersion\Uninstall\Mirbox`
	regAdd(arp, "/v", "DisplayName", "/t", "REG_SZ", "/d", "镜匣 Mirbox", "/f")
	regAdd(arp, "/v", "DisplayIcon", "/t", "REG_SZ", "/d", filepath.Join(dir, "Mirbox.ico"), "/f")
	regAdd(arp, "/v", "Publisher", "/t", "REG_SZ", "/d", "Mirbox", "/f")
	regAdd(arp, "/v", "UninstallString", "/t", "REG_SZ", "/d", `"`+exe+`" --uninstall-full`, "/f")
	regAdd(arp, "/v", "InstallLocation", "/t", "REG_SZ", "/d", dir, "/f")

	report(85, "正在创建快捷方式…")
	makeShortcuts(exe, dir, desk, sm)

	report(95, "检查挂载运行时…")
	winfspOK = detectWinFsp()
	report(100, "安装完成")
	return winfspOK, nil
}

func install(silent, restart bool) int {
	dir := targetDir()
	// 旧版更新器（0.1.3 及以前）只传 /silent：从 %TEMP%\MirboxSetup-update*.exe
	// 启动时也当作自动更新，装完自动拉起新版本，否则用户会以为没装上。
	if self, err := os.Executable(); err == nil {
		if strings.HasPrefix(strings.ToLower(filepath.Base(self)), "mirboxsetup-update") {
			restart = true
		}
	}
	say("=== 镜匣 Mirbox 安装 ===")
	say("安装目录:", dir)
	winfspOK, err := installCore(dir, true, true, nil)
	if err != nil {
		say("[错误]", err)
		writeUpdateResult("ERR " + err.Error())
		return 1
	}
	say("[ok] 组件 / 关联 / 右键 / 快捷方式 / 卸载入口 全部就绪")
	if !winfspOK {
		say("[!] 随包的 WinFsp 安装未成功（可能被安全软件拦截），挂载不可用；可手动安装 https://winfsp.dev/rel/")
	} else {
		say("[ok] 挂载运行时 WinFsp 已就绪，双击压缩包即可挂成盘符")
	}
	say("安装完成。压缩包双击即用镜匣打开，图标为镜匣。")
	writeUpdateResult("OK")
	if !silent {
		msg := "镜匣安装完成！\n\n" +
			"· 安装位置：" + dir + "\n" +
			"· 桌面和开始菜单已创建「镜匣」快捷方式\n" +
			"· 支持的压缩格式已关联，双击即用镜匣打开\n" +
			"· 右键菜单已就位（解压 / 挂载 / 压缩）\n" +
			"· 挂载运行时 WinFsp 已随包安装"
		if !winfspOK {
			msg += "\n\n注意：随包的 WinFsp 安装未成功（可能被安全软件拦截），挂载为盘符暂时不可用；" +
				"浏览压缩包与解压不受影响。也可手动安装 https://winfsp.dev/rel/"
		}
		msgBox(msg)
	}
	// 自动更新时旧界面已被结束，装完直接把新版本拉起来，避免用户以为没装上。
	// 用 explorer 启动：安装器是提权进程，直接 Start 会让新界面也带管理员权限（拖放会失效）。
	if silent && restart {
		exe := filepath.Join(dir, "Mirbox.exe")
		if _, err := os.Stat(exe); err == nil {
			_ = exec.Command("explorer.exe", exe).Start()
		}
	}
	return 0
}

func uninstall(silent bool) int {
	if !silent {
		// MB_YESNO | MB_ICONQUESTION | MB_SETFOREGROUND
		r, _, _ := pMessageBoxW.Call(0, uintptr(unsafe.Pointer(u16("确定要卸载镜匣吗？\n\n将还原你安装前的默认程序、删除快捷方式和安装目录。"))),
			uintptr(unsafe.Pointer(u16("镜匣 Mirbox 卸载"))), 0x4|0x20|0x10000)
		if r != 6 { // IDYES
			return 0
		}
	}
	dir := targetDir()
	say("=== Mirbox 卸载 ===")
	exe := filepath.Join(dir, "Mirbox.exe")
	if _, err := os.Stat(exe); err == nil {
		// --uninstall-full 会一并还原关联、卸载挂载并移除 WinFsp
		run(exe, "--uninstall-full")
		say("[ok] 关联已还原、挂载已卸载、WinFsp 已移除")
	}
	removeWinFsp() // 保险：安装目录已损坏/Mirbox.exe 缺失时也要清掉 WinFsp
	run("reg", "delete", `HKLM\Software\Microsoft\Windows\CurrentVersion\Uninstall\Mirbox`, "/f")
	removeShortcuts()
	os.RemoveAll(dir)
	// 正在运行的安装器自身删不掉，重启时清理
	if self, err := os.Executable(); err == nil {
		pMoveFileExW.Call(uintptr(unsafe.Pointer(u16(self))), 0, 4 /*MOVEFILE_DELAY_UNTIL_REBOOT*/)
	}
	say("卸载完成。")
	if !silent {
		msgBox("镜匣已卸载。\n\n关联已还原为你安装前的默认程序，快捷方式已删除。")
	}
	return 0
}

func main() {
	args := os.Args[1:]
	silent := false
	uninst := false
	restart := false
	for _, a := range args {
		switch strings.ToLower(a) {
		case "/silent", "-silent", "--silent":
			silent = true
		case "/uninstall", "-uninstall", "--uninstall":
			uninst = true
		case "/restart", "-restart", "--restart":
			restart = true
		}
	}
	if !isAdmin() {
		elevate(args)
		return
	}
	if f, err := os.Create(filepath.Join(os.TempDir(), "mirbox-setup.log")); err == nil {
		logw = f
		defer f.Close()
	}
	if uninst {
		os.Exit(uninstall(silent))
	}
	if silent {
		os.Exit(install(true, restart))
	}
	os.Exit(runUI())
}
