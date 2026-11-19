package main

// 自绘下拉菜单（查看视图 / 语言），弹出式小窗口，跟随皮肤。

import (
	"syscall"
	"unsafe"
)

const wmKillFocus = 0x0008

var (
	gDropHwnd  uintptr
	gDropKind  int // 1 = 视图，2 = 语言
	gDropHov   = -1
	gDropItems []string
	gDropSel   int
)

func openDrop(kind int, anchor rect) {
	closeDrop()
	gDropKind = kind
	gDropHov = -1
	if kind == 1 {
		gDropItems = []string{T("viewXL"), T("viewL"), T("viewM"), T("viewS"), T("viewList"), T("viewDetails"), T("viewTiles"), T("viewContent")}
		gDropSel = gView
	} else {
		gDropItems = append([]string{}, langNames...)
		gDropSel = gLang
	}
	hdc, _, _ := pGetDC.Call(gHwnd)
	wmax := int32(180)
	for _, s := range gDropItems {
		if tw := textWidth(hdc, fBtn, s) + 52; tw > wmax {
			wmax = tw
		}
	}
	pReleaseDC.Call(gHwnd, hdc)
	h := int32(len(gDropItems)*28 + 8)

	pt := point{anchor.Left, anchor.Bottom + 2}
	pClientToScreen.Call(gHwnd, uintptr(unsafe.Pointer(&pt)))
	x, y := pt.X, pt.Y
	var work rect
	pSysParamsInfo.Call(48, 0, uintptr(unsafe.Pointer(&work)), 0)
	if x+wmax > work.Right {
		x = work.Right - wmax
	}
	if y+h > work.Bottom {
		pt2 := point{anchor.Left, anchor.Top}
		pClientToScreen.Call(gHwnd, uintptr(unsafe.Pointer(&pt2)))
		y = pt2.Y - h - 2
	}
	hInst, _, _ := pGetModuleHandle.Call(0)
	gDropHwnd, _, _ = pCreateWindowEx.Call(0x00000080 /*WS_EX_TOOLWINDOW*/, uintptr(unsafe.Pointer(u16("MirboxDrop"))), 0,
		wsPopup|wsVisible, uintptr(x), uintptr(y), uintptr(wmax), uintptr(h), 0, 0, hInst, 0)
	if gDropHwnd != 0 {
		pSetFocus.Call(gDropHwnd)
	}
}

func closeDrop() {
	if gDropHwnd != 0 {
		pDestroyWindow.Call(gDropHwnd)
		gDropHwnd = 0
	}
}

func dropProc(hwnd uintptr, m uint32, wp, lp uintptr) uintptr {
	switch m {
	case wmPaint:
		paintBuffered(hwnd, func(hdc, g uintptr, rc rect) {
			sk := cur()
			gpFillRect(g, rc, sk.panel)
			gpDrawRound(g, rect{0, 0, rc.Right - 1, rc.Bottom - 1}, 6, sk.border)
			for i, s := range gDropItems {
				ir := rect{4, 4 + int32(i)*28, rc.Right - 4, 4 + int32(i)*28 + 28}
				if i == gDropHov {
					gpFillRound(g, ir, 6, sk.accentSoft)
				}
				col := sk.text
				if i == gDropSel {
					col = sk.accent
					gpText(hdc, "✓", rect{ir.Left + 4, ir.Top, ir.Left + 22, ir.Bottom}, fBtn, col, dtCenter|dtVCenter|dtSingle|dtNoPrefix)
				}
				gpText(hdc, s, rect{ir.Left + 24, ir.Top, ir.Right - 8, ir.Bottom}, fBtn, col, dtVCenter|dtSingle|dtEllipsis|dtNoPrefix)
			}
		})
		return 0

	case wmEraseBkgnd:
		return 1

	case wmMouseMove:
		y := int32(int16((lp >> 16) & 0xFFFF))
		h := int((y - 4) / 28)
		if h < 0 || h >= len(gDropItems) {
			h = -1
		}
		if h != gDropHov {
			gDropHov = h
			invalidate(hwnd)
		}
		return 0

	case wmMouseLeave:
		if gDropHov != -1 {
			gDropHov = -1
			invalidate(hwnd)
		}
		return 0

	case wmLButtonDown:
		y := int32(int16((lp >> 16) & 0xFFFF))
		i := int((y - 4) / 28)
		if i >= 0 && i < len(gDropItems) {
			if gDropKind == 1 {
				setView(i)
			} else {
				setLang(i)
			}
		} else {
			closeDrop()
		}
		return 0

	case wmKeyDown:
		if wp == 0x1B { // Escape
			closeDrop()
		}
		return 0

	case wmKillFocus:
		closeDrop()
		return 0

	case wmDestroy:
		if hwnd == gDropHwnd {
			gDropHwnd = 0
		}
		return 0
	}
	r, _, _ := pDefWindowProc.Call(hwnd, uintptr(m), wp, lp)
	return r
}

func registerDropClass(hInst uintptr) {
	cls := u16("MirboxDrop")
	var wc wndClassEx
	wc.Size = uint32(unsafe.Sizeof(wc))
	wc.WndProc = syscall.NewCallback(dropProc)
	wc.Instance = hInst
	wc.Cursor, _, _ = pLoadCursor.Call(0, idcArrow)
	wc.ClassName = cls
	pRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc)))
}