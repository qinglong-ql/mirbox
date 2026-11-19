package main

// 格式关联管理（仿 7-Zip 选项→系统）：勾选格式 → 应用，仅写 HKCU，无需管理员。

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"unsafe"
)

const (
	assocW   = 640
	assocH   = 548
	assocRow = 30
	assocY0  = 136
)

var (
	gAssocHwnd uintptr
	gAssocChk  []bool
	gAssocCur  []string
	gAssocOn   []bool
	gAssocHov  = -1
	gAssocBtns []vButton
	gAssocBusy bool
	assocMu    sync.Mutex
)

// 一次读齐 UserChoice / HKCU / HKLM，同时得出"是否已关联"和"当前默认程序"。
func assocRead(e string) (bool, string) {
	uc := regQuery(`HKCU\Software\Microsoft\Windows\CurrentVersion\Explorer\FileExts\.`+e+`\UserChoice`, "ProgId")
	hk := regQueryDefault(`HKCU\Software\Classes\.` + e)
	lm := regQueryDefault(`HKLM\Software\Classes\.` + e)
	on := strings.EqualFold(hk, "Mirbox."+e) || strings.EqualFold(uc, "Mirbox."+e)
	prog := uc
	if prog == "" {
		prog = hk
	}
	if prog == "" {
		prog = lm
	}
	switch {
	case prog == "":
		return on, T("assocSysDefault")
	case strings.HasPrefix(prog, "Mirbox."):
		return on, "Mirbox"
	case strings.EqualFold(prog, "CompressedFolder"):
		return on, "Windows Explorer"
	case strings.HasPrefix(prog, "7-Zip"):
		return on, "7-Zip"
	case strings.HasPrefix(prog, "WinRAR"):
		return on, "WinRAR"
	}
	if fn := regQueryDefault(`HKCU\Software\Classes\` + prog); fn != "" {
		return on, fn
	}
	if fn := regQueryDefault(`HKLM\Software\Classes\` + prog); fn != "" {
		return on, fn
	}
	return on, prog
}

func refreshAssoc(keepChk bool) {
	chk := make([]bool, len(assocExts))
	cur := make([]string, len(assocExts))
	on := make([]bool, len(assocExts))
	for i, e := range assocExts {
		on[i], cur[i] = assocRead(e)
		chk[i] = on[i]
	}
	assocMu.Lock()
	if keepChk && len(gAssocChk) == len(chk) {
		chk = gAssocChk
	}
	gAssocChk, gAssocCur, gAssocOn = chk, cur, on
	assocMu.Unlock()
}

// 只写勾选状态有变化的格式；注册表操作放后台线程，界面不卡。
func assocStartApply() {
	assocMu.Lock()
	if gAssocBusy || len(gAssocChk) == 0 {
		assocMu.Unlock()
		return
	}
	type change struct {
		ext string
		on  bool
	}
	var todo []change
	for i, e := range assocExts {
		if gAssocChk[i] != gAssocOn[i] {
			todo = append(todo, change{e, gAssocChk[i]})
		}
	}
	if len(todo) == 0 {
		assocMu.Unlock()
		return
	}
	gAssocBusy = true
	assocMu.Unlock()
	invalidate(gAssocHwnd)
	go func() {
		if exe, err := os.Executable(); err == nil {
			ico := filepath.Join(filepath.Dir(exe), "Mirbox.ico")
			if _, err := os.Stat(ico); err != nil {
				ico = exe
			}
			for _, c := range todo {
				if c.on {
					associateExt(c.ext, exe, ico)
				} else {
					unassociateExt(c.ext)
				}
			}
		}
		refreshAssoc(true)
		assocMu.Lock()
		gAssocBusy = false
		more := false
		for i := range gAssocChk {
			if gAssocChk[i] != gAssocOn[i] {
				more = true
				break
			}
		}
		assocMu.Unlock()
		pSHChangeNotify.Call(0x08000000, 0, 0, 0)
		invalidate(gAssocHwnd)
		// 忙的时候用户的勾选不丢：本轮结束后有差异就自动再 apply 一轮
		if more {
			assocStartApply()
		}
	}()
}

func assocAll(on bool) {
	assocMu.Lock()
	for i := range gAssocChk {
		gAssocChk[i] = on
	}
	assocMu.Unlock()
	assocStartApply()
}

func assocRowRect(i int) rect {
	y := int32(assocY0 + i*assocRow)
	return rect{20, y, assocW - 20, y + assocRow}
}

func assocCheckRect(i int) rect {
	y := int32(assocY0 + i*assocRow)
	return rect{28, y + 7, 44, y + 23}
}

func paintAssoc(hdc, g uintptr, rc rect) {
	assocMu.Lock()
	defer assocMu.Unlock()
	sk := cur()
	w := rc.Right
	gpFillRect(g, rc, sk.bg)
	gpFillRect(g, rect{0, 0, w, tbH}, sk.title)
	gpFillRect(g, rect{0, tbH - 1, w, tbH}, sk.border)
	tr0 := trafficRect(0, w)
	gpFillEllipse(g, tr0, 0x28C840)
	gpDrawEllipse(g, tr0, 0x1AAB29)
	if gAssocHov == -3 {
		gpText(hdc, "−", tr0, fGlyph, 0x3A3A3A, dtCenter|dtVCenter|dtSingle|dtNoPrefix)
	}
	tr1 := trafficRect(1, w)
	gpFillEllipse(g, tr1, blend(0xFEBC2E, sk.title, .45))
	gpDrawEllipse(g, tr1, blend(0xDEA123, sk.title, .45))
	tr := trafficRect(2, w)
	gpFillEllipse(g, tr, 0xFF5F57)
	gpDrawEllipse(g, tr, 0xE0443E)
	if gAssocHov == -2 {
		gpText(hdc, "×", tr, fGlyph, 0x3A3A3A, dtCenter|dtVCenter|dtSingle|dtNoPrefix)
	}
	gpText(hdc, T("assocTitle"), rect{24, 0, w - 60, tbH}, fTitle, sk.text2, dtVCenter|dtSingle|dtNoPrefix)

	gpText(hdc, T("assocTitle"), rect{24, 56, 400, 80}, fBrand, sk.text, dtVCenter|dtSingle|dtNoPrefix)
	hint := T("assocHint")
	if gAssocBusy || len(gAssocChk) == 0 {
		hint = T("assocBusy")
	}
	gpText(hdc, hint, rect{24, 84, w - 24, 100}, fHint, sk.text3, dtVCenter|dtSingle|dtNoPrefix)

	// 表头
	gpText(hdc, T("assocColExt"), rect{56, 108, 140, 132}, fHead, sk.text3, dtVCenter|dtSingle|dtNoPrefix)
	gpText(hdc, T("assocColCur"), rect{150, 108, 430, 132}, fHead, sk.text3, dtVCenter|dtSingle|dtNoPrefix)
	gpText(hdc, T("assocColState"), rect{440, 108, w - 24, 132}, fHead, sk.text3, dtVCenter|dtSingle|dtNoPrefix)
	gpFillRect(g, rect{20, 133, w - 20, 134}, sk.border)

	for i, e := range assocExts {
		row := assocRowRect(i)
		if i == gAssocHov {
			gpFillRect(g, row, sk.accentSoft)
		}
		cr := assocCheckRect(i)
		chk, cur, on := false, "…", false
		if i < len(gAssocChk) {
			chk, cur, on = gAssocChk[i], gAssocCur[i], gAssocOn[i]
		}
		if chk {
			gpFillRound(g, cr, 4, sk.accent)
			gpText(hdc, "✓", cr, fBadge, sk.ptext, dtCenter|dtVCenter|dtSingle|dtNoPrefix)
		} else {
			gpFillRound(g, cr, 4, sk.panel)
			gpDrawRound(g, cr, 4, sk.border)
		}
		y := row.Top
		gpText(hdc, "."+e, rect{56, y, 140, y + assocRow}, fName, sk.text, dtVCenter|dtSingle|dtNoPrefix)
		gpText(hdc, cur, rect{150, y, 430, y + assocRow}, fType, sk.text2, dtVCenter|dtSingle|dtEllipsis|dtNoPrefix)
		state, col := T("assocNo"), sk.text3
		if on {
			state, col = T("assocYes"), sk.accent
		}
		gpText(hdc, state, rect{440, y, w - 24, y + assocRow}, fType, col, dtVCenter|dtSingle|dtNoPrefix)
	}

	for _, b := range gAssocBtns {
		drawBtn(hdc, g, b)
	}
}

func assocHit(pt point) string {
	tr := trafficRect(2, assocW)
	if inRect(pt, rect{tr.Left - 2, tr.Top - 2, tr.Right + 2, tr.Bottom + 2}) {
		return "close"
	}
	tr0 := trafficRect(0, assocW)
	if inRect(pt, rect{tr0.Left - 2, tr0.Top - 2, tr0.Right + 2, tr0.Bottom + 2}) {
		return "min"
	}
	for i := range assocExts {
		if inRect(pt, assocRowRect(i)) {
			return "row"
		}
	}
	for _, b := range gAssocBtns {
		if inRect(pt, b.rc) {
			return b.label
		}
	}
	return ""
}

func assocProc(hwnd uintptr, m uint32, wp, lp uintptr) uintptr {
	switch m {
	case wmPaint:
		paintBuffered(hwnd, paintAssoc)
		return 0
	case wmEraseBkgnd:
		return 1
	case wmMouseMove:
		pt := point{int32(int16(lp & 0xFFFF)), int32(int16((lp >> 16) & 0xFFFF))}
		hov := -1
		tr := trafficRect(2, assocW)
		if inRect(pt, rect{tr.Left - 2, tr.Top - 2, tr.Right + 2, tr.Bottom + 2}) {
			hov = -2
		}
		tr0 := trafficRect(0, assocW)
		if inRect(pt, rect{tr0.Left - 2, tr0.Top - 2, tr0.Right + 2, tr0.Bottom + 2}) {
			hov = -3
		}
		for i := range assocExts {
			if inRect(pt, assocRowRect(i)) {
				hov = i
			}
		}
		btnHov := false
		for i := range gAssocBtns {
			h := inRect(pt, gAssocBtns[i].rc)
			if h != gAssocBtns[i].hover {
				gAssocBtns[i].hover = h
				invalidate(hwnd)
			}
			btnHov = btnHov || h
		}
		if hov != gAssocHov {
			gAssocHov = hov
			invalidate(hwnd)
		}
		if btnHov || hov != -1 {
			c, _, _ := pLoadCursor.Call(0, idcHand)
			pSetCursor.Call(c)
		}
		trackLeave(hwnd)
		return 0
	case wmMouseLeave:
		if gAssocHov != -1 {
			gAssocHov = -1
			invalidate(hwnd)
		}
		for i := range gAssocBtns {
			gAssocBtns[i].hover = false
		}
		return 0
	case wmLButtonDown:
		pt := point{int32(int16(lp & 0xFFFF)), int32(int16((lp >> 16) & 0xFFFF))}
		h := assocHit(pt)
		if h == "close" {
			pDestroyWindow.Call(hwnd)
			return 0
		}
		if h == "min" {
			pShowWindow.Call(hwnd, 6)
			return 0
		}
		if h == "row" {
			assocMu.Lock()
			for i := range assocExts {
				if i < len(gAssocChk) && inRect(pt, assocRowRect(i)) {
					gAssocChk[i] = !gAssocChk[i]
					break
				}
			}
			assocMu.Unlock()
			invalidate(hwnd)
			return 0
		}
		for i := range gAssocBtns {
			if inRect(pt, gAssocBtns[i].rc) {
				gAssocBtns[i].pressed = true
				invalidate(hwnd)
			}
		}
		return 0
	case wmLButtonUp:
		pt := point{int32(int16(lp & 0xFFFF)), int32(int16((lp >> 16) & 0xFFFF))}
		for i := range gAssocBtns {
			if gAssocBtns[i].pressed {
				gAssocBtns[i].pressed = false
				if inRect(pt, gAssocBtns[i].rc) {
					switch gAssocBtns[i].id {
					case 1:
						assocAll(true)
					case 2:
						assocAll(false)
					case 3:
						assocStartApply()
					case 4:
						pDestroyWindow.Call(hwnd)
					}
				}
				invalidate(hwnd)
			}
		}
		return 0
	case wmKeyDown:
		if wp == 0x1B {
			pDestroyWindow.Call(hwnd)
		}
		return 0
	case wmDestroy:
		if hwnd == gAssocHwnd {
			gAssocHwnd = 0
		}
		return 0
	}
	r, _, _ := pDefWindowProc.Call(hwnd, uintptr(m), wp, lp)
	return r
}

func assocMakeButtons() {
	gAssocBtns = []vButton{
		{id: 1, label: T("assocAll")},
		{id: 2, label: T("assocNone")},
		{id: 3, label: T("assocApply"), primary: true},
		{id: 4, label: T("assocClose")},
	}
	hdc, _, _ := pGetDC.Call(gHwnd)
	x := int32(24)
	y := int32(assocH - 52)
	for i := range gAssocBtns {
		bw := textWidth(hdc, fBtn, gAssocBtns[i].label) + 32
		if bw < 88 {
			bw = 88
		}
		gAssocBtns[i].rc = rect{x, y, x + bw, y + 32}
		x += bw + 10
	}
	pReleaseDC.Call(gHwnd, hdc)
}

func openAssoc() {
	if gAssocHwnd != 0 {
		pSetFocus.Call(gAssocHwnd)
		go func() {
			refreshAssoc(false)
			invalidate(gAssocHwnd)
		}()
		return
	}
	assocMakeButtons()

	hInst, _, _ := pGetModuleHandle.Call(0)
	if !gAssocClassDone {
		cls := u16("MirboxAssoc")
		var wc wndClassEx
		wc.Size = uint32(unsafe.Sizeof(wc))
		wc.WndProc = syscall.NewCallback(assocProc)
		wc.Instance = hInst
		wc.Cursor, _, _ = pLoadCursor.Call(0, idcArrow)
		wc.ClassName = cls
		pRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc)))
		gAssocClassDone = true
	}
	var work rect
	pSysParamsInfo.Call(48, 0, uintptr(unsafe.Pointer(&work)), 0)
	x := work.Left + (work.Right-work.Left-assocW)/2
	y := work.Top + (work.Bottom-work.Top-assocH)/2
	gAssocHwnd, _, _ = pCreateWindowEx.Call(0, uintptr(unsafe.Pointer(u16("MirboxAssoc"))), uintptr(unsafe.Pointer(u16(T("assocTitle")))),
		wsPopup|wsVisible, uintptr(x), uintptr(y), assocW, assocH, 0, 0, hInst, 0)
	if gAssocHwnd == 0 {
		return
	}
	round := int32(2)
	pDwmSetAttr.Call(gAssocHwnd, 33, uintptr(unsafe.Pointer(&round)), 4)
	applyFrameColor(gAssocHwnd)
	pShowWindow.Call(gAssocHwnd, swShow)
	pUpdateWindow.Call(gAssocHwnd)
	pSetFocus.Call(gAssocHwnd)
	go func() {
		refreshAssoc(false)
		invalidate(gAssocHwnd)
	}()
}

var gAssocClassDone bool