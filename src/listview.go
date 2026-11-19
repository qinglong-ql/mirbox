package main

// 自绘文件列表。管理器恒为详细信息行；浏览模式支持 8 种 Windows 视图：
// 0 超大图标 1 大图标 2 中图标 3 小图标 4 列表 5 详细信息 6 平铺 7 内容。
// 滚动条自绘：轨道面板色 + 圆角滑块（列表视图为横向）。

import (
	"syscall"
	"unsafe"
)

const (
	rowH    = 42
	listPad = 26
	sbW     = 12
	sbArrow = 14

	wmPaint          = 0x000F
	wmEraseBkgnd     = 0x0014
	wmSize           = 0x0005
	wmMouseWheel     = 0x020A
	wmMouseMove      = 0x0200
	wmMouseLeave     = 0x02A3
	wmLButtonDown    = 0x0201
	wmLButtonDbl     = 0x0203
	wmCaptureChanged = 0x0215
	wmKeyDown        = 0x0100

	vkUp    = 0x26
	vkDown  = 0x28
	vkHome  = 0x24
	vkEnd   = 0x23
	vkPrior = 0x21
	vkNext  = 0x22
	vkRet   = 0x0D
	vkBack  = 0x08
)

type uiCol struct {
	title string
	width int32 // 0 = 弹性列
	right bool
}

type uiRow struct {
	cells []string
	badge string
}

var (
	pSetFocus       = user32.NewProc("SetFocus")
	pSetCapture     = user32.NewProc("SetCapture")
	pReleaseCapture = user32.NewProc("ReleaseCapture")
	pGetKeyState    = user32.NewProc("GetKeyState")

	gListHwnd  uintptr
	gRows      []uiRow
	gCols      []uiCol
	gSel       = -1
	gHover     = -1
	gTop       int
	gLeft      int
	gListError string

	gScrollDrag bool
	gDragY      int32
	gDragX      int32
	gDragTop    int
	gDragLeft   int
)

// viewSpec：cellW/cellH/icon 尺寸，kind 0=网格 1=列表(列优先) 2=详细信息 3=内容
func viewSpec() (cellW, cellH, icon int32, kind int) {
	switch gView {
	case 0:
		return 128, 128, 64, 0
	case 1:
		return 100, 100, 48, 0
	case 2:
		return 84, 92, 32, 0
	case 3:
		return 210, 26, 16, 0
	case 4:
		return 220, 24, 16, 1
	case 6:
		return 280, 64, 48, 0
	case 7:
		return 0, 56, 32, 3
	default:
		return 0, rowH, 0, 2
	}
}

func listVisible() int {
	var rc rect
	pGetClientRect.Call(gListHwnd, uintptr(unsafe.Pointer(&rc)))
	n := int(rc.Bottom / rowH)
	if n < 1 {
		n = 1
	}
	return n
}

func listCount() int {
	if gBrowse != "" {
		return len(gItems)
	}
	return len(gRows)
}

// listScroll：当前视图的滚动模型（total/vis/top 为纵向；列表视图用横向字段）
type listScroll struct {
	total, vis, top       int
	horiz                 bool
	hTotal, hVis, hLeft   int
}

func listScrollModel(w, h int32) listScroll {
	if gBrowse == "" {
		return listScroll{total: len(gRows), vis: listVisible(), top: gTop}
	}
	cw, ch, _, kind := viewSpec()
	n := len(gItems)
	switch kind {
	case 2:
		v := int(h / rowH)
		if v < 1 {
			v = 1
		}
		return listScroll{total: n, vis: v, top: gTop}
	case 3:
		v := int(h / 56)
		if v < 1 {
			v = 1
		}
		return listScroll{total: n, vis: v, top: gTop}
	case 1:
		rpc := int((h - sbW) / ch)
		if rpc < 1 {
			rpc = 1
		}
		vc := int(w / cw)
		if vc < 1 {
			vc = 1
		}
		tc := (n + rpc - 1) / rpc
		return listScroll{horiz: true, hTotal: tc, hVis: vc, hLeft: gLeft, total: rpc, vis: rpc}
	default:
		cols := int((w - sbW) / cw)
		if cols < 1 {
			cols = 1
		}
		v := int(h / ch)
		if v < 1 {
			v = 1
		}
		tr := (n + cols - 1) / cols
		return listScroll{total: tr, vis: v, top: gTop}
	}
}

func listClamp(w, h int32) {
	m := listScrollModel(w, h)
	if m.horiz {
		max := m.hTotal - m.hVis
		if max < 0 {
			max = 0
		}
		if gLeft > max {
			gLeft = max
		}
		if gLeft < 0 {
			gLeft = 0
		}
		return
	}
	max := m.total - m.vis
	if max < 0 {
		max = 0
	}
	if gTop > max {
		gTop = max
	}
	if gTop < 0 {
		gTop = 0
	}
}

func listSyncScroll() {
	var rc rect
	pGetClientRect.Call(gListHwnd, uintptr(unsafe.Pointer(&rc)))
	listClamp(rc.Right, rc.Bottom)
}

func listEnsureVisible(i int) {
	var rc rect
	pGetClientRect.Call(gListHwnd, uintptr(unsafe.Pointer(&rc)))
	m := listScrollModel(rc.Right, rc.Bottom)
	if m.horiz {
		return
	}
	if i < gTop {
		gTop = i
	} else if i >= gTop+m.vis {
		gTop = i - m.vis + 1
	}
	listClamp(rc.Right, rc.Bottom)
}

func colRects(w int32) []rect {
	fixed := int32(0)
	flex := 0
	for i, c := range gCols {
		if c.width == 0 {
			flex = i
		} else {
			fixed += c.width
		}
	}
	flexW := w - 2*listPad - fixed
	if flexW < 60 {
		flexW = 60
	}
	out := make([]rect, len(gCols))
	x := int32(listPad)
	for i, c := range gCols {
		cw := c.width
		if i == flex {
			cw = flexW
		}
		out[i] = rect{x, 0, x + cw, 0}
		x += cw
	}
	return out
}

func thumbV(w, h int32, total, vis, top int) rect {
	trackH := h - 2*sbArrow
	if total <= vis || trackH <= 0 {
		return rect{w - sbW + 2, sbArrow, w - 2, h - sbArrow}
	}
	th := trackH * int32(vis) / int32(total)
	if th < 24 {
		th = 24
	}
	if th > trackH {
		th = trackH
	}
	ty := sbArrow + (trackH-th)*int32(top)/int32(total-vis)
	return rect{w - sbW + 2, ty, w - 2, ty + th}
}

func thumbH(w, h int32, total, vis, left int) rect {
	trackW := w - 2*sbArrow
	y := h - sbW
	if total <= vis || trackW <= 0 {
		return rect{sbArrow, y + 2, w - sbArrow, h - 2}
	}
	tw := trackW * int32(vis) / int32(total)
	if tw < 24 {
		tw = 24
	}
	if tw > trackW {
		tw = trackW
	}
	tx := sbArrow + (trackW-tw)*int32(left)/int32(total-vis)
	return rect{tx, y + 2, tx + tw, h - 2}
}

func drawScrollV(hdc, g uintptr, rc rect, sk skin, m listScroll) {
	sbx := rc.Right - sbW
	gpFillRect(g, rect{sbx, 0, rc.Right, rc.Bottom}, sk.panel)
	gpFillRect(g, rect{sbx, 0, sbx + 1, rc.Bottom}, sk.border)
	if m.total > m.vis {
		gpText(hdc, "▴", rect{sbx, 0, rc.Right, sbArrow}, fBadge, sk.text3, dtCenter|dtVCenter|dtSingle|dtNoPrefix)
		gpText(hdc, "▾", rect{sbx, rc.Bottom - sbArrow, rc.Right, rc.Bottom}, fBadge, sk.text3, dtCenter|dtVCenter|dtSingle|dtNoPrefix)
	}
	col := blend(sk.text, sk.bg, .45)
	if gScrollDrag {
		col = blend(sk.text, sk.bg, .7)
	}
	gpFillRound(g, thumbV(rc.Right, rc.Bottom, m.total, m.vis, gTop), 5, col)
}

func drawScrollH(hdc, g uintptr, rc rect, sk skin, m listScroll) {
	sby := rc.Bottom - sbW
	gpFillRect(g, rect{0, sby, rc.Right, rc.Bottom}, sk.panel)
	gpFillRect(g, rect{0, sby, rc.Right, sby + 1}, sk.border)
	if m.hTotal > m.hVis {
		gpText(hdc, "◂", rect{0, sby, sbArrow, rc.Bottom}, fBadge, sk.text3, dtCenter|dtVCenter|dtSingle|dtNoPrefix)
		gpText(hdc, "▸", rect{rc.Right - sbArrow, sby, rc.Right, rc.Bottom}, fBadge, sk.text3, dtCenter|dtVCenter|dtSingle|dtNoPrefix)
	}
	col := blend(sk.text, sk.bg, .45)
	if gScrollDrag {
		col = blend(sk.text, sk.bg, .7)
	}
	gpFillRound(g, thumbH(rc.Right, rc.Bottom, m.hTotal, m.hVis, gLeft), 5, col)
}

// listHit：像素坐标 → 条目下标（-1 = 空白/滚动条）
func listHit(x, y, w, h int32) int {
	if gBrowse == "" {
		if x >= w-sbW {
			return -1
		}
		i := gTop + int(y/rowH)
		if i < len(gRows) {
			return i
		}
		return -1
	}
	cw, ch, _, kind := viewSpec()
	n := len(gItems)
	switch kind {
	case 2:
		if x >= w-sbW {
			return -1
		}
		i := gTop + int(y/rowH)
		if i < n {
			return i
		}
		return -1
	case 3:
		if x >= w-sbW {
			return -1
		}
		i := gTop + int(y/56)
		if i < n {
			return i
		}
		return -1
	case 1:
		if y >= h-sbW {
			return -1
		}
		rpc := int((h - sbW) / ch)
		if rpc < 1 {
			rpc = 1
		}
		r := int(y / ch)
		if r >= rpc {
			return -1
		}
		i := (gLeft+int(x/cw))*rpc + r
		if i < n {
			return i
		}
		return -1
	default:
		if x >= w-sbW {
			return -1
		}
		cols := int((w - sbW) / cw)
		if cols < 1 {
			cols = 1
		}
		c := int(x / cw)
		if c >= cols {
			return -1
		}
		i := (gTop+int(y/ch))*cols + c
		if i < n {
			return i
		}
		return -1
	}
}

func selBg(g uintptr, cell rect, sel, hov bool, sk skin) {
	if sel {
		gpFillRect(g, cell, sk.rowSel)
	} else if hov {
		gpFillRect(g, cell, sk.accentSoft)
	}
}

func drawGridCell(hdc, g uintptr, it listItem, cell rect, icon int32, sel, hov bool, sk skin) {
	selBg(g, cell, sel, hov, sk)
	cw := cell.Right - cell.Left
	switch gView {
	case 6: // 平铺：图标左，名称+类型右
		drawIcon(hdc, itemIcon(it, icon), cell.Left+10, cell.Top+(cell.Bottom-cell.Top-icon)/2, icon)
		gpText(hdc, it.name, rect{cell.Left + icon + 20, cell.Top + 10, cell.Right - 8, cell.Top + 30}, fName, sk.text, dtVCenter|dtSingle|dtEllipsis|dtNoPrefix)
		gpText(hdc, it.typ, rect{cell.Left + icon + 20, cell.Top + 32, cell.Right - 8, cell.Top + 50}, fType, sk.text3, dtVCenter|dtSingle|dtEllipsis|dtNoPrefix)
	case 3: // 小图标：图标左 + 名称右
		drawIcon(hdc, itemIcon(it, icon), cell.Left+6, cell.Top+(cell.Bottom-cell.Top-icon)/2, icon)
		gpText(hdc, it.name, rect{cell.Left + 28, cell.Top, cell.Right - 6, cell.Bottom}, fType, sk.text, dtVCenter|dtSingle|dtEllipsis|dtNoPrefix)
	default: // 超大/大/中：图标居中上，名称居中下
		ix := cell.Left + (cw-icon)/2
		iy := cell.Top + 10
		drawIcon(hdc, itemIcon(it, icon), ix, iy, icon)
		gpText(hdc, it.name, rect{cell.Left + 4, iy + icon + 4, cell.Right - 4, cell.Bottom - 4}, fType, sk.text, dtCenter|dtSingle|dtEllipsis|dtNoPrefix)
	}
}

func paintBrowse(hdc, g uintptr, rc rect, sk skin) {
	cw, ch, icon, kind := viewSpec()
	n := len(gItems)
	m := listScrollModel(rc.Right, rc.Bottom)
	switch kind {
	case 2: // 详细信息
		contentW := rc.Right - sbW
		cols := colRects(contentW)
		for r := 0; r < m.vis; r++ {
			i := gTop + r
			if i >= n {
				break
			}
			it := gItems[i]
			y := int32(r) * rowH
			row := rect{0, y, contentW, y + rowH}
			selBg(g, row, i == gSel, i == gHover, sk)
			if i == gSel {
				gpFillRect(g, rect{0, y, 3, y + rowH}, sk.accent)
			}
			if i < n-1 {
				gpFillRect(g, rect{0, y + rowH - 1, contentW, y + rowH}, sk.border)
			}
			drawIcon(hdc, itemIcon(it, 16), listPad, y+13, 16)
			for c, cell := range []string{it.name, it.typ, humanSize(it.size)} {
				if c >= len(cols) {
					break
				}
				cr := cols[c]
				tr := rect{cr.Left, y, cr.Right, y + rowH}
				font, color := fType, sk.text2
				flags := uintptr(dtVCenter | dtSingle | dtEllipsis | dtNoPrefix)
				if c == 0 {
					tr.Left = listPad + 24
					tr.Right -= 8
					font, color = fName, sk.text
				} else if gCols[c].right {
					flags |= dtRight
					tr.Right -= 2
					font = fSize
				}
				gpText(hdc, cell, tr, font, color, flags)
			}
		}
		drawScrollV(hdc, g, rc, sk, m)
	case 3: // 内容
		contentW := rc.Right - sbW
		for r := 0; r < m.vis; r++ {
			i := gTop + r
			if i >= n {
				break
			}
			it := gItems[i]
			y := int32(r) * 56
			row := rect{0, y, contentW, y + 56}
			selBg(g, row, i == gSel, i == gHover, sk)
			if i == gSel {
				gpFillRect(g, rect{0, y, 3, y + 56}, sk.accent)
			}
			if i < n-1 {
				gpFillRect(g, rect{0, y + 55, contentW, y + 56}, sk.border)
			}
			drawIcon(hdc, itemIcon(it, icon), 16, y+12, icon)
			gpText(hdc, it.name, rect{60, y + 8, contentW - 16, y + 28}, fName, sk.text, dtVCenter|dtSingle|dtEllipsis|dtNoPrefix)
			sub := it.typ
			if !it.dir {
				sub += " · " + humanSize(it.size)
			}
			gpText(hdc, sub, rect{60, y + 30, contentW - 16, y + 48}, fType, sk.text3, dtVCenter|dtSingle|dtEllipsis|dtNoPrefix)
		}
		drawScrollV(hdc, g, rc, sk, m)
	case 1: // 列表（列优先）
		rpc := m.total
		for c := 0; c < m.hVis; c++ {
			gc := gLeft + c
			for r := 0; r < rpc; r++ {
				i := gc*rpc + r
				if i >= n {
					break
				}
				x := int32(c) * cw
				y := int32(r) * ch
				cell := rect{x, y, x + cw, y + ch}
				selBg(g, cell, i == gSel, i == gHover, sk)
				drawIcon(hdc, itemIcon(gItems[i], icon), x+6, y+(ch-icon)/2, icon)
				gpText(hdc, gItems[i].name, rect{x + 28, y, x + cw - 6, y + ch}, fType, sk.text, dtVCenter|dtSingle|dtEllipsis|dtNoPrefix)
			}
		}
		drawScrollH(hdc, g, rc, sk, m)
	default: // 网格
		contentW := rc.Right - sbW
		cols := int(contentW / cw)
		if cols < 1 {
			cols = 1
		}
		for r := 0; r < m.vis; r++ {
			gr := gTop + r
			for c := 0; c < cols; c++ {
				i := gr*cols + c
				if i >= n {
					break
				}
				x := int32(c) * cw
				y := int32(r) * ch
				drawGridCell(hdc, g, gItems[i], rect{x, y, x + cw, y + ch}, icon, i == gSel, i == gHover, sk)
			}
		}
		drawScrollV(hdc, g, rc, sk, m)
	}
}

func paintManager(hdc, g uintptr, rc rect, sk skin) {
	cw := rc.Right - sbW
	cols := colRects(cw)
	v := listVisible()
	for i := gTop; i < len(gRows) && i < gTop+v; i++ {
		y := int32(i-gTop) * rowH
		row := rect{0, y, cw, y + rowH}
		switch {
		case i == gSel:
			gpFillRect(g, row, sk.rowSel)
			gpFillRect(g, rect{0, y, 3, y + rowH}, sk.accent)
		case i == gHover:
			gpFillRect(g, row, sk.accentSoft)
		}
		if i < len(gRows)-1 {
			gpFillRect(g, rect{0, y + rowH - 1, cw, y + rowH}, sk.border)
		}
		r := gRows[i]
		badge := rect{listPad, y + 8, listPad + 26, y + 34}
		gpFillRound(g, badge, 6, sk.accentSoft)
		gpText(hdc, r.badge, badge, fBadge, sk.accent, dtCenter|dtVCenter|dtSingle|dtNoPrefix)
		for c, cell := range r.cells {
			if c >= len(cols) {
				break
			}
			cr := cols[c]
			tr := rect{cr.Left, y, cr.Right, y + rowH}
			font, color := fType, sk.text2
			flags := uintptr(dtVCenter | dtSingle | dtEllipsis | dtNoPrefix)
			if c == 0 {
				tr.Left = listPad + 26 + 11
				tr.Right -= 8
				font, color = fName, sk.text
			} else if gCols[c].right {
				flags |= dtRight
				tr.Right -= 2
				font = fSize
			}
			gpText(hdc, cell, tr, font, color, flags)
		}
	}
	m := listScroll{total: len(gRows), vis: v, top: gTop}
	drawScrollV(hdc, g, rc, sk, m)
}

func listProc(hwnd uintptr, m uint32, wp, lp uintptr) uintptr {
	guiLog("list msg %x wp=%x lp=%x", m, wp, lp)
	switch m {
	case wmPaint:
		paintBuffered(hwnd, func(hdc, g uintptr, rc rect) {
			sk := cur()
			gpFillRect(g, rc, sk.bg)
			if listCount() == 0 {
				msg := gListError
				if msg == "" {
					if gBrowse != "" {
						msg = T("emptyArchive")
					} else {
						msg = T("emptyMounts")
					}
				}
				gpText(hdc, msg, rect{24, 0, rc.Right - 24, rc.Bottom}, fType, sk.text3, dtCenter|dtVCenter|dtSingle)
				drawToast(hdc, g, rc.Right, rc.Bottom+37)
				return
			}
			if gBrowse != "" {
				paintBrowse(hdc, g, rc, sk)
			} else {
				paintManager(hdc, g, rc, sk)
			}
			drawToast(hdc, g, rc.Right, rc.Bottom+37)
		})
		return 0

	case wmEraseBkgnd:
		return 1

	case wmSize:
		listSyncScroll()
		invalidate(hwnd)
		return 0

	case wmMouseWheel:
		delta := int(int16((wp >> 16) & 0xFFFF))
		var rc rect
		pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
		sm := listScrollModel(rc.Right, rc.Bottom)
		if sm.horiz {
			gLeft -= delta / 120
		} else if gBrowse != "" {
			_, _, _, kind := viewSpec()
			if kind == 0 {
				gTop -= delta / 120
			} else {
				gTop -= delta / 120 * 3
			}
		} else {
			gTop -= delta / 120 * 3
		}
		listClamp(rc.Right, rc.Bottom)
		invalidate(hwnd)
		return 0

	case wmMouseMove:
		var rc rect
		pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
		x := int32(int16(lp & 0xFFFF))
		y := int32(int16((lp >> 16) & 0xFFFF))
		if gScrollDrag {
			sm := listScrollModel(rc.Right, rc.Bottom)
			if sm.horiz {
				if sm.hTotal > sm.hVis {
					th := thumbH(rc.Right, rc.Bottom, sm.hTotal, sm.hVis, gLeft)
					trackW := rc.Right - 2*sbArrow - (th.Right - th.Left)
					if trackW > 0 {
						gLeft = gDragLeft + int((x-gDragX)*int32(sm.hTotal-sm.hVis)/trackW)
					}
				}
			} else if sm.total > sm.vis {
				th := thumbV(rc.Right, rc.Bottom, sm.total, sm.vis, gTop)
				trackH := rc.Bottom - 2*sbArrow - (th.Bottom - th.Top)
				if trackH > 0 {
					gTop = gDragTop + int((y-gDragY)*int32(sm.total-sm.vis)/trackH)
				}
			}
			listClamp(rc.Right, rc.Bottom)
			invalidate(hwnd)
			return 0
		}
		h := listHit(x, y, rc.Right, rc.Bottom)
		if h != gHover {
			gHover = h
			invalidate(hwnd)
		}
		trackLeave(hwnd)
		return 0

	case wmMouseLeave:
		if gHover != -1 {
			gHover = -1
			invalidate(hwnd)
		}
		return 0

	case wmLButtonDown:
		pSetFocus.Call(hwnd)
		var rc rect
		pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
		x := int32(int16(lp & 0xFFFF))
		y := int32(int16((lp >> 16) & 0xFFFF))
		sm := listScrollModel(rc.Right, rc.Bottom)
		if sm.horiz {
			if y >= rc.Bottom-sbW {
				th := thumbH(rc.Right, rc.Bottom, sm.hTotal, sm.hVis, gLeft)
				switch {
				case x < sbArrow:
					gLeft--
				case x >= rc.Right-sbArrow:
					gLeft++
				case x >= th.Left && x < th.Right:
					gScrollDrag = true
					gDragX = x
					gDragLeft = gLeft
					pSetCapture.Call(hwnd)
				case x < th.Left:
					gLeft -= sm.hVis
				default:
					gLeft += sm.hVis
				}
				listClamp(rc.Right, rc.Bottom)
				invalidate(hwnd)
				return 0
			}
		} else if x >= rc.Right-sbW {
			th := thumbV(rc.Right, rc.Bottom, sm.total, sm.vis, gTop)
			switch {
			case y < sbArrow:
				gTop--
			case y >= rc.Bottom-sbArrow:
				gTop++
			case y >= th.Top && y < th.Bottom:
				gScrollDrag = true
				gDragY = y
				gDragTop = gTop
				pSetCapture.Call(hwnd)
			case y < th.Top:
				gTop -= sm.vis
			default:
				gTop += sm.vis
			}
			listClamp(rc.Right, rc.Bottom)
			invalidate(hwnd)
			return 0
		}
		i := listHit(x, y, rc.Right, rc.Bottom)
		if i >= 0 {
			gSel = i
			invalidate(hwnd)
			uiSelChanged()
		}
		return 0

	case wmLButtonUp:
		if gScrollDrag {
			gScrollDrag = false
			pReleaseCapture.Call()
			invalidate(hwnd)
		}
		return 0

	case wmCaptureChanged:
		gScrollDrag = false
		return 0

	case wmLButtonDbl:
		var rc rect
		pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
		x := int32(int16(lp & 0xFFFF))
		y := int32(int16((lp >> 16) & 0xFFFF))
		i := listHit(x, y, rc.Right, rc.Bottom)
		if i >= 0 {
			gSel = i
			uiSelChanged()
			uiOpenRow(i)
		}
		return 0

	case wmKeyDown:
		// Ctrl+1..4：大图标/小图标/列表/详细信息（对齐 7-Zip）
		if ks, _, _ := pGetKeyState.Call(0x11); int16(ks) < 0 {
			switch wp {
			case '1':
				setView(1)
				return 0
			case '2':
				setView(3)
				return 0
			case '3':
				setView(4)
				return 0
			case '4':
				setView(5)
				return 0
			}
		}
		if wp == vkBack && gBrowse != "" {
			browseUp()
			return 0
		}
		var rc rect
		pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
		sm := listScrollModel(rc.Right, rc.Bottom)
		n := listCount()
		switch int(wp) {
		case vkUp:
			if gBrowse != "" && gView == 4 {
				gLeft--
			} else if gSel > 0 {
				gSel--
			}
		case vkDown:
			if gBrowse != "" && gView == 4 {
				gLeft++
			} else if gSel < n-1 {
				gSel++
			}
		case vkHome:
			gSel = 0
		case vkEnd:
			gSel = n - 1
		case vkPrior:
			gSel -= sm.vis
			if gSel < 0 {
				gSel = 0
			}
		case vkNext:
			gSel += sm.vis
			if gSel > n-1 {
				gSel = n - 1
			}
		case vkRet:
			if gSel >= 0 && gSel < n {
				uiOpenRow(gSel)
			}
			return 0
		default:
			return 0
		}
		if n > 0 {
			listEnsureVisible(gSel)
			listClamp(rc.Right, rc.Bottom)
			invalidate(hwnd)
			uiSelChanged()
		}
		return 0
	}
	r, _, _ := pDefWindowProc.Call(hwnd, uintptr(m), wp, lp)
	return r
}

func registerListClass(hInst uintptr) {
	cls := u16("MirboxList")
	var wc wndClassEx
	wc.Size = uint32(unsafe.Sizeof(wc))
	wc.Style = 0x0008 // CS_DBLCLKS
	wc.WndProc = syscall.NewCallback(listProc)
	wc.Instance = hInst
	wc.Cursor, _, _ = pLoadCursor.Call(0, idcArrow)
	wc.ClassName = cls
	pRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc)))
}

func setListData(cols []uiCol, rows []uiRow) {
	gCols = cols
	gRows = rows
	gSel = -1
	gHover = -1
	gTop = 0
	gLeft = 0
	gScrollDrag = false
	gListError = ""
	listSyncScroll()
	invalidate(gListHwnd)
	uiSelChanged()
}