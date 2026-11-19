package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"
)

var (
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	comctl32 = syscall.NewLazyDLL("comctl32.dll")
	ole32    = syscall.NewLazyDLL("ole32.dll")

	pCreateWindowExW    = user32.NewProc("CreateWindowExW")
	pRegisterClassExW   = user32.NewProc("RegisterClassExW")
	pDefWindowProcW     = user32.NewProc("DefWindowProcW")
	pGetMessageW        = user32.NewProc("GetMessageW")
	pTranslateMessage   = user32.NewProc("TranslateMessage")
	pDispatchMessageW   = user32.NewProc("DispatchMessageW")
	pPostQuitMessage    = user32.NewProc("PostQuitMessage")
	pSendMessageW       = user32.NewProc("SendMessageW")
	pSetWindowTextW     = user32.NewProc("SetWindowTextW")
	pGetWindowTextW     = user32.NewProc("GetWindowTextW")
	pGetWindowTextLenW  = user32.NewProc("GetWindowTextLengthW")
	pEnableWindow       = user32.NewProc("EnableWindow")
	pSetTimer           = user32.NewProc("SetTimer")
	pKillTimer          = user32.NewProc("KillTimer")
	pDestroyWindow      = user32.NewProc("DestroyWindow")
	pSetFocus           = user32.NewProc("SetFocus")
	pGetSystemMetrics   = user32.NewProc("GetSystemMetrics")
	pAdjustWindowRectEx = user32.NewProc("AdjustWindowRectEx")
	pLoadImageW         = user32.NewProc("LoadImageW")
	pCreateFontW        = gdi32.NewProc("CreateFontW")
	pInitCommonControlsEx = comctl32.NewProc("InitCommonControlsEx")
	pCoInitializeEx     = ole32.NewProc("CoInitializeEx")
	pCoTaskMemFree      = ole32.NewProc("CoTaskMemFree")
	pSHBrowseForFolderW = shell32.NewProc("SHBrowseForFolderW")
	pSHGetPathFromIDListW = shell32.NewProc("SHGetPathFromIDListW")
	pGetModuleHandleW   = kernel32.NewProc("GetModuleHandleW")
)

const (
	idEditDir  = 101
	idBrowse   = 102
	idChkDesk  = 103
	idChkSM    = 104
	idProgress = 105
	idStatus   = 106
	idInstall  = 107
	idCancel   = 108
)

type uiState struct {
	mu     sync.Mutex
	pos    int
	status string
	phase  int // 0 待安装 1 安装中 2 结束
	failed bool
}

var ust uiState

var (
	hMain, hEdit, hBrowse, hChkDesk, hChkSM, hProg, hStatus, hInstall, hCancel uintptr
	fontNormal, fontBold                                                    uintptr
	uiFinalized                                                             bool
)

type wndClassEx struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type winMsg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      struct{ x, y int32 }
}

type rect struct{ left, top, right, bottom int32 }

type browseInfo struct {
	hwndOwner      uintptr
	pidlRoot       uintptr
	pszDisplayName *uint16
	lpszTitle      *uint16
	ulFlags        uint32
	lpfn           uintptr
	lParam         uintptr
	iImage         int32
}

func setText(h uintptr, s string) {
	pSetWindowTextW.Call(h, uintptr(unsafe.Pointer(u16(s))))
}

func getText(h uintptr) string {
	n, _, _ := pGetWindowTextLenW.Call(h)
	buf := make([]uint16, n+1)
	pGetWindowTextW.Call(h, uintptr(unsafe.Pointer(&buf[0])), n+1)
	return syscall.UTF16ToString(buf)
}

func send(h uintptr, m uint32, w, l uintptr) uintptr {
	r, _, _ := pSendMessageW.Call(h, uintptr(m), w, l)
	return r
}

func ctl(class, text string, style uint32, x, y, w, h int32, id uintptr) uintptr {
	r, _, _ := pCreateWindowExW.Call(0, uintptr(unsafe.Pointer(u16(class))), uintptr(unsafe.Pointer(u16(text))),
		uintptr(style), uintptr(x), uintptr(y), uintptr(w), uintptr(h), hMain, id, 0, 0)
	send(r, 0x0030 /*WM_SETFONT*/, fontNormal, 1)
	return r
}

func wndProc(hwnd uintptr, m uint32, w, l uintptr) uintptr {
	switch m {
	case 0x0113: // WM_TIMER
		ust.mu.Lock()
		pos, status, phase, failed := ust.pos, ust.status, ust.phase, ust.failed
		ust.mu.Unlock()
		send(hProg, 0x0402 /*PBM_SETPOS*/, uintptr(pos), 0)
		setText(hStatus, status)
		if phase == 2 && !uiFinalized {
			uiFinalized = true
			pEnableWindow.Call(hInstall, 1)
			pEnableWindow.Call(hCancel, 1)
			if failed {
				setText(hInstall, "关闭")
			} else {
				setText(hInstall, "完成")
			}
			setText(hCancel, "关闭")
		}
		return 0
	case 0x0111: // WM_COMMAND
		switch w & 0xffff {
		case idBrowse:
			disp := make([]uint16, 260)
			bi := browseInfo{hwndOwner: hwnd, pszDisplayName: &disp[0], lpszTitle: u16("选择安装位置"), ulFlags: 0x40 | 0x1}
			pidl, _, _ := pSHBrowseForFolderW.Call(uintptr(unsafe.Pointer(&bi)))
			if pidl != 0 {
				buf := make([]uint16, 260)
				pSHGetPathFromIDListW.Call(pidl, uintptr(unsafe.Pointer(&buf[0])))
				setText(hEdit, syscall.UTF16ToString(buf))
				pCoTaskMemFree.Call(pidl)
			}
			return 0
		case idInstall:
			ust.mu.Lock()
			phase := ust.phase
			ust.mu.Unlock()
			if phase == 2 {
				pDestroyWindow.Call(hwnd)
				return 0
			}
			if phase == 0 {
				startInstall(hwnd)
			}
			return 0
		case idCancel:
			ust.mu.Lock()
			phase := ust.phase
			ust.mu.Unlock()
			if phase != 1 {
				pDestroyWindow.Call(hwnd)
			}
			return 0
		}
	case 0x0010: // WM_CLOSE
		ust.mu.Lock()
		phase := ust.phase
		ust.mu.Unlock()
		if phase == 1 {
			return 0
		}
		pDestroyWindow.Call(hwnd)
		return 0
	case 0x0002: // WM_DESTROY
		pKillTimer.Call(hwnd, 1)
		pPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, uintptr(m), w, l)
	return r
}

func startInstall(hwnd uintptr) {
	dir := strings.TrimSpace(getText(hEdit))
	if dir == "" || !filepath.IsAbs(dir) {
		setText(hStatus, "请先填写完整的安装位置，例如 D:\\Tools\\Mirbox")
		return
	}
	dir = filepath.Clean(dir)
	if ents, err := os.ReadDir(dir); err == nil && len(ents) > 0 {
		hasMirbox := false
		for _, e := range ents {
			if strings.EqualFold(e.Name(), "Mirbox.exe") {
				hasMirbox = true
			}
		}
		if !hasMirbox {
			r, _, _ := pMessageBoxW.Call(hwnd, uintptr(unsafe.Pointer(u16("该文件夹不为空，且不是镜匣的旧安装目录。\n仍要安装到这里吗？"))),
				uintptr(unsafe.Pointer(u16("镜匣 Mirbox 安装"))), 0x4|0x20|0x10000)
			if r != 6 {
				return
			}
		}
	}
	desk := send(hChkDesk, 0x00F0 /*BM_GETCHECK*/, 0, 0) == 1
	sm := send(hChkSM, 0x00F0, 0, 0) == 1
	ust.mu.Lock()
	ust.phase = 1
	ust.status = "正在准备…"
	ust.mu.Unlock()
	for _, h := range []uintptr{hEdit, hBrowse, hChkDesk, hChkSM, hInstall, hCancel} {
		pEnableWindow.Call(h, 0)
	}
	report := func(pos int, status string) {
		ust.mu.Lock()
		ust.pos, ust.status = pos, status
		ust.mu.Unlock()
	}
	go func() {
		winfspOK, err := installCore(dir, desk, sm, report)
		ust.mu.Lock()
		defer ust.mu.Unlock()
		ust.phase = 2
		if err != nil {
			ust.failed = true
			ust.status = "安装失败：" + err.Error()
			return
		}
		ust.pos = 100
		ust.status = "安装完成！桌面 / 开始菜单快捷方式与格式关联已就绪。"
		if !winfspOK {
			ust.status += "（挂载需另装 WinFsp）"
		}
	}()
}

func runUI() int {
	runtime.LockOSThread()
	pCoInitializeEx.Call(0, 2)
	icc := struct{ dwSize, dwICC uint32 }{8, 0x20 | 0x4000}
	pInitCommonControlsEx.Call(uintptr(unsafe.Pointer(&icc)))

	icoPath := filepath.Join(os.TempDir(), "mirbox-setup-ui.ico")
	if data := setupIcon; len(data) > 0 {
		os.WriteFile(icoPath, data, 0644)
	}
	hInst, _, _ := pGetModuleHandleW.Call(0)
	hIcon, _, _ := pLoadImageW.Call(0, uintptr(unsafe.Pointer(u16(icoPath))), 1, 32, 32, 0x10)
	hIconSm, _, _ := pLoadImageW.Call(0, uintptr(unsafe.Pointer(u16(icoPath))), 1, 16, 16, 0x10)

	fontNormal, _, _ = pCreateFontW.Call(^uintptr(11), 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 0, 0, uintptr(unsafe.Pointer(u16("Microsoft YaHei"))))
	fontBold, _, _ = pCreateFontW.Call(^uintptr(17), 0, 0, 0, 700, 0, 0, 0, 1, 0, 0, 0, 0, uintptr(unsafe.Pointer(u16("Microsoft YaHei"))))

	wc := wndClassEx{cbSize: uint32(unsafe.Sizeof(wndClassEx{})), lpfnWndProc: syscall.NewCallback(wndProc),
		hInstance: hInst, hIcon: hIcon, hCursor: 0, hbrBackground: 16, lpszClassName: u16("MirboxSetupUI"), hIconSm: hIconSm}
	// IDC_ARROW 标准箭头光标
	wc.hCursor, _, _ = user32.NewProc("LoadCursorW").Call(0, 32512)
	pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	style := uint32(0x00C00000 | 0x00080000 | 0x00020000) // CAPTION|SYSMENU|MINIMIZEBOX
	r := rect{0, 0, 470, 282}
	pAdjustWindowRectEx.Call(uintptr(unsafe.Pointer(&r)), uintptr(style), 0, 0)
	w, h := r.right-r.left, r.bottom-r.top
	sx, _, _ := pGetSystemMetrics.Call(0)
	sy, _, _ := pGetSystemMetrics.Call(1)
	x, y := (int32(sx)-w)/2, (int32(sy)-h)/2
	hMain, _, _ = pCreateWindowExW.Call(0, uintptr(unsafe.Pointer(u16("MirboxSetupUI"))), uintptr(unsafe.Pointer(u16("镜匣 Mirbox 安装"))),
		uintptr(style|0x10000000), uintptr(x), uintptr(y), uintptr(w), uintptr(h), 0, 0, hInst, 0)

	hIco := ctl("STATIC", "", 0x50000003 /*SS_ICON*/, 16, 14, 32, 32, 0)
	send(hIco, 0x0170 /*STM_SETICON*/, hIcon, 0)
	send(hMain, 0x0080 /*WM_SETICON*/, 1, hIcon)
	send(hMain, 0x0080, 0, hIconSm)
	hTitle := ctl("STATIC", "镜匣 Mirbox", 0x50000000, 58, 12, 300, 26, 0)
	send(hTitle, 0x0030, fontBold, 1)
	ctl("STATIC", "压缩 · 解压 · 只读镜像挂载", 0x50000000, 58, 40, 396, 18, 0)
	ctl("STATIC", "安装位置", 0x50000000, 16, 72, 200, 18, 0)
	hEdit = ctl("EDIT", targetDir(), 0x50810080, 16, 92, 364, 24, idEditDir)
	hBrowse = ctl("BUTTON", "浏览…", 0x50010000, 388, 91, 66, 26, idBrowse)
	hChkDesk = ctl("BUTTON", "创建桌面快捷方式「镜匣」", 0x50010003, 16, 128, 240, 20, idChkDesk)
	hChkSM = ctl("BUTTON", "创建开始菜单快捷方式「镜匣」", 0x50010003, 16, 152, 260, 20, idChkSM)
	send(hChkDesk, 0x00F1 /*BM_SETCHECK*/, 1, 0)
	send(hChkSM, 0x00F1, 1, 0)
	hProg = ctl("msctls_progress32", "", 0x50000000, 16, 186, 438, 16, idProgress)
	send(hProg, 0x0406 /*PBM_SETRANGE32*/, 0, 100)
	hStatus = ctl("STATIC", "选择安装位置后点击「安装」。", 0x50000000, 16, 208, 438, 20, idStatus)
	hInstall = ctl("BUTTON", "安装", 0x50010001, 298, 240, 76, 28, idInstall)
	hCancel = ctl("BUTTON", "取消", 0x50010000, 382, 240, 72, 28, idCancel)
	pSetFocus.Call(hInstall)
	pSetTimer.Call(hMain, 1, 80, 0)

	var m winMsg
	for {
		r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
	return 0
}