package main

// 加密压缩包支持：
//   - 挂载/解压遇到加密包时弹出密码输入框（自绘小窗 + 原生 EDIT 密码框）
//   - zip 加密包不走 archive/zip（它不支持解密），改道 7-Zip 引擎按需提取
//   - 密码只在本次挂载的进程内存里，不落盘；输错最多重试 3 次

import (
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

var (
	errNeedPassword  = errors.New("需要密码")
	errWrongPassword = errors.New("密码错误")
)

// verifyPassword：用 7-Zip 测试命令校验密码（zip 加密改道 7-Zip 引擎后统一走这里）
func verifyPassword(path, pw string) error {
	sz := find7z()
	if sz == "" {
		return errors.New("需要 7-Zip CLI：请把 7z.exe 放在程序同目录，或安装 7-Zip")
	}
	cmd := exec.Command(sz, "t", "-y", "-sccUTF-8", "-bd", "-p"+pw, path)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	// 大归档的校验输出可能上百 MB，只留尾部用于判断错误
	var tail tailBuf
	tail.max = 4096
	cmd.Stdout = &tail
	cmd.Stderr = &tail
	if err := cmd.Run(); err != nil {
		msg := strings.ToLower(tail.String())
		if strings.Contains(msg, "wrong password") || strings.Contains(msg, "密码不正确") ||
			strings.Contains(msg, "can not open encrypted") {
			return errWrongPassword
		}
		return fmt.Errorf("7-Zip 校验失败: %v %s", err, strings.TrimSpace(tail.String()))
	}
	return nil
}

// checkEncrypted：7-Zip 引擎列表成功后的二次确认（内容加密时列表不需要密码）
func (a *Archive) checkEncrypted() error {
	if !a.Encrypted {
		return nil
	}
	if a.Password == "" {
		return errNeedPassword
	}
	if err := verifyPassword(a.Path, a.Password); err != nil {
		a.close()
		return err
	}
	return nil
}

// acquireArchive：打开归档；遇到加密包弹密码框（最多试 3 次），错密码提示后重试。
func acquireArchive(p string) (*Archive, error) {
	pw := ""
	for attempt := 0; attempt < 3; attempt++ {
		a, err := openArchivePw(p, pw)
		if err == nil {
			return a, nil
		}
		if err == errNeedPassword || err == errWrongPassword {
			npw, ok := askPassword(filepath.Base(p), err == errWrongPassword)
			if !ok {
				return nil, errors.New("已取消：该压缩包已加密，需要密码才能打开")
			}
			pw = npw
			continue
		}
		return nil, err
	}
	return nil, errors.New("密码连续输错 3 次，已取消")
}

// ---------------- 密码输入小窗 ----------------

const (
	passW        = 400
	passH        = 178
	idPassOK     = 1001
	idPassCancel = 1002
)

var (
	pSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	pSetWindowLongPtrW   = user32.NewProc("SetWindowLongPtrW")
	pCallWindowProc      = user32.NewProc("CallWindowProcW")

	passHwnd     uintptr
	passEdit     uintptr
	passEditPrev uintptr
	passResult   string
	passOK       bool
	passWrong    bool
	passName     string
)

// askPassword：弹出密码输入框，返回 (密码, 是否确认)
func askPassword(archiveName string, wrong bool) (string, bool) {
	runtime.LockOSThread()
	loadSkin()
	gpInit()
	createFonts()
	passResult, passOK, passWrong, passName = "", false, wrong, archiveName

	hInst, _, _ := pGetModuleHandle.Call(0)
	gAppIcon, _, _ = pLoadIcon.Call(hInst, 1)
	var wc wndClassEx
	wc.Size = uint32(unsafe.Sizeof(wc))
	wc.WndProc = syscall.NewCallback(passProc)
	wc.Instance = hInst
	wc.Icon = gAppIcon
	wc.Cursor, _, _ = pLoadCursor.Call(0, idcArrow)
	wc.ClassName = u16("MirboxPass")
	pRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc)))

	var work rect
	pSysParamsInfo.Call(48, 0, uintptr(unsafe.Pointer(&work)), 0)
	x := work.Left + (work.Right-work.Left-passW)/2
	y := work.Top + (work.Bottom-work.Top-passH)/2
	passHwnd, _, _ = pCreateWindowEx.Call(0x00000001 /*WS_EX_DLGMODALFRAME*/, uintptr(unsafe.Pointer(u16("MirboxPass"))),
		uintptr(unsafe.Pointer(u16("镜匣 Mirbox"))), wsPopup|wsVisible, uintptr(x), uintptr(y), passW, passH, 0, 0, hInst, 0)
	if passHwnd == 0 {
		return "", false
	}
	// daemon 没有主窗口，不置顶会被资源管理器挡住
	pSetWindowPos.Call(passHwnd, ^uintptr(0) /*HWND_TOPMOST*/, 0, 0, 0, 0, 0x0001|0x0002|0x0010)
	round := int32(2)
	pDwmSetAttr.Call(passHwnd, 33, uintptr(unsafe.Pointer(&round)), 4)
	applyFrameColor(passHwnd)

	// 密码输入框（原生 EDIT，ES_PASSWORD 打码），子类化接管回车/ESC
	passEdit, _, _ = pCreateWindowEx.Call(0x00000200 /*WS_EX_CLIENTEDGE*/, uintptr(unsafe.Pointer(u16("EDIT"))), 0,
		0x50010020 /*WS_CHILD|WS_VISIBLE|WS_TABSTOP|ES_AUTOHSCROLL|ES_PASSWORD*/,
		24, 74, passW-48, 28, passHwnd, 0, hInst, 0)
	setFont(passEdit)
	pSendMessage.Call(passEdit, 0x1501 /*EM_SETCUEBANNER*/, 1, uintptr(unsafe.Pointer(u16("输入密码"))))
	passEditPrev, _, _ = pSetWindowLongPtrW.Call(passEdit, ^uintptr(3) /*GWL_WNDPROC = -4*/, syscall.NewCallback(passEditProc))

	// 按钮（原生 BUTTON）
	mkBtn := func(text string, id, x uintptr) uintptr {
		h, _, _ := pCreateWindowEx.Call(0, uintptr(unsafe.Pointer(u16("BUTTON"))), uintptr(unsafe.Pointer(u16(text))),
			uintptr(0x50010001), // WS_CHILD|WS_VISIBLE|WS_TABSTOP|BS_DEFPUSHBUTTON
			x, 128, 92, 30, passHwnd, id, hInst, 0)
		setFont(h)
		return h
	}
	mkBtn(T("dlgCancel"), idPassCancel, passW-116)
	mkBtn(T("dlgOk"), idPassOK, passW-232)

	pShowWindow.Call(passHwnd, swShow)
	pUpdateWindow.Call(passHwnd)
	pSetFocus.Call(passEdit)

	pSetForegroundWindow.Call(passHwnd)

	messageLoop()
	return passResult, passOK
}

func passPaint(hdc, g uintptr, rc rect) {
	sk := cur()
	w := rc.Right
	gpFillRect(g, rc, sk.bg)
	gpFillRect(g, rect{0, 0, w, tbH}, sk.title)
	gpFillRect(g, rect{0, tbH - 1, w, tbH}, sk.border)
	gpText(hdc, "该压缩包已加密", rect{96, 0, w - 96, tbH}, fTitle, sk.text2, dtCenter|dtVCenter|dtSingle|dtNoPrefix)
	paintSkinDots(hdc, g)

	msg := "此压缩包受密码保护，输入密码后即可挂载浏览。"
	if passWrong {
		msg = "上次输入的密码不正确，请重试。"
	}
	gpText(hdc, msg, rect{24, 30, w - 24, 58}, fStatus, sk.text2, dtSingle|dtVCenter|dtNoPrefix)
	gpText(hdc, passName, rect{24, 46, w - 24, 66}, fBadge, sk.text3, dtSingle|dtVCenter|dtEllipsis|dtNoPrefix)
}

// passEditProc：EDIT 子类化——回车=确定，ESC=取消
func passEditProc(hwnd uintptr, m uint32, wp, lp uintptr) uintptr {
	switch m {
	case 0x0100: // WM_KEYDOWN
		switch wp {
		case 0x0D: // Enter
			pSendMessage.Call(passHwnd, wmCommand, idPassOK, 0)
			return 0
		case 0x1B: // ESC
			pSendMessage.Call(passHwnd, wmCommand, idPassCancel, 0)
			return 0
		}
	}
	r, _, _ := pCallWindowProc.Call(passEditPrev, hwnd, uintptr(m), wp, lp)
	return r
}

func passProc(hwnd uintptr, m uint32, wp, lp uintptr) uintptr {
	switch m {
	case wmEraseBkgnd:
		return 1
	case wmPaint:
		passHwnd = hwnd
		paintBuffered(hwnd, passPaint)
		return 0
	case wmCommand:
		switch wp & 0xFFFF {
		case idPassOK, 1:
			buf := make([]uint16, 256)
			pGetWindowText.Call(passEdit, uintptr(unsafe.Pointer(&buf[0])), 256)
			passResult = syscall.UTF16ToString(buf)
			passOK = true
			pDestroyWindow.Call(hwnd)
		case idPassCancel, 2:
			passOK = false
			pDestroyWindow.Call(hwnd)
		}
		return 0
	case 0x0010: // WM_CLOSE
		passOK = false
		pDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		pPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := pDefWindowProc.Call(hwnd, uintptr(m), wp, lp)
	return r
}
