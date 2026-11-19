package main

// 浏览模式左侧文件夹树：根节点 = 压缩包名，点击文件夹切换右侧目录。

import (
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"unsafe"
)

const (
	treeW    int32 = 220
	treeRowH int32 = 26
)

type treeNode struct {
	name     string
	path     string // "" = 根
	kids     []*treeNode
	expanded bool
	depth    int
}

var (
	gTreeHwnd uintptr
	gTreeRoot *treeNode
	gTreeRows []*treeNode
	gTreeTop  int
	gTreeHov  = -1

	gTreeDrag  bool
	gTreeDragY int32
	gTreeDragT int
)

func buildTree() {
	root := &treeNode{name: filepath.Base(gBrowse), expanded: true}
	m := map[string]*treeNode{"": root}
	var ensure func(path string) *treeNode
	ensure = func(path string) *treeNode {
		if n, ok := m[path]; ok {
			return n
		}
		parent, name := "", path
		if i := strings.LastIndex(path, "\\"); i >= 0 {
			parent, name = path[:i], path[i+1:]
		}
		pn := ensure(parent)
		n := &treeNode{name: name, path: path, depth: pn.depth + 1}
		pn.kids = append(pn.kids, n)
		m[path] = n
		return n
	}
	for _, e := range gEntries {
		if e.Dir {
			ensure(e.Path)
		}
	}
	var sortKids func(n *treeNode)
	sortKids = func(n *treeNode) {
		sort.Slice(n.kids, func(i, j int) bool {
			return strings.ToLower(n.kids[i].name) < strings.ToLower(n.kids[j].name)
		})
		for _, k := range n.kids {
			sortKids(k)
		}
	}
	sortKids(root)
	gTreeRoot = root
	gTreeTop = 0
	flattenTree()
}

func flattenTree() {
	gTreeRows = nil
	var walk func(n *treeNode)
	walk = func(n *treeNode) {
		gTreeRows = append(gTreeRows, n)
		if n.expanded {
			for _, k := range n.kids {
				walk(k)
			}
		}
	}
	if gTreeRoot != nil {
		walk(gTreeRoot)
	}
}

// expandTo：展开到某路径的所有祖先，保证选中节点可见
func expandTo(path string) {
	if gTreeRoot == nil {
		return
	}
	parts := strings.Split(path, "\\")
	cur := gTreeRoot
	cur.expanded = true
	acc := ""
	for _, p := range parts {
		if p == "" {
			continue
		}
		if acc == "" {
			acc = p
		} else {
			acc += "\\" + p
		}
		for _, k := range cur.kids {
			if k.path == acc {
				k.expanded = true
				cur = k
				break
			}
		}
	}
}

func treeVisible() int {
	var rc rect
	pGetClientRect.Call(gTreeHwnd, uintptr(unsafe.Pointer(&rc)))
	n := int(rc.Bottom / treeRowH)
	if n < 1 {
		n = 1
	}
	return n
}

func treeClampTop() {
	max := len(gTreeRows) - treeVisible()
	if max < 0 {
		max = 0
	}
	if gTreeTop > max {
		gTreeTop = max
	}
	if gTreeTop < 0 {
		gTreeTop = 0
	}
}

func treeThumb(w, h int32) rect {
	n := len(gTreeRows)
	vis := treeVisible()
	trackH := h - 2*sbArrow
	if n <= vis || trackH <= 0 {
		return rect{w - sbW + 2, sbArrow, w - 2, h - sbArrow}
	}
	th := trackH * int32(vis) / int32(n)
	if th < 24 {
		th = 24
	}
	if th > trackH {
		th = trackH
	}
	ty := sbArrow + (trackH-th)*int32(gTreeTop)/int32(n-vis)
	return rect{w - sbW + 2, ty, w - 2, ty + th}
}

func treeProc(hwnd uintptr, m uint32, wp, lp uintptr) uintptr {
	switch m {
	case wmPaint:
		paintBuffered(hwnd, func(hdc, g uintptr, rc rect) {
			sk := cur()
			gpFillRect(g, rc, sk.bg)
			gpFillRect(g, rect{rc.Right - 1, 0, rc.Right, rc.Bottom}, sk.border)
			v := treeVisible()
			for i := gTreeTop; i < len(gTreeRows) && i < gTreeTop+v; i++ {
				n := gTreeRows[i]
				y := int32(i-gTreeTop) * treeRowH
				row := rect{0, y, rc.Right - sbW, y + treeRowH}
				if n.path == gCurDir {
					gpFillRect(g, row, sk.rowSel)
					gpFillRect(g, rect{0, y, 3, y + treeRowH}, sk.accent)
				} else if i == gTreeHov {
					gpFillRect(g, row, sk.accentSoft)
				}
				x0 := int32(8 + n.depth*14)
				if len(n.kids) > 0 {
					ar := "▸"
					if n.expanded {
						ar = "▾"
					}
					gpText(hdc, ar, rect{x0, y, x0 + 12, y + treeRowH}, fBadge, sk.text3, dtCenter|dtVCenter|dtSingle|dtNoPrefix)
				}
				drawIcon(hdc, iconFor("", true, true), x0+14, y+5, 16)
				gpText(hdc, n.name, rect{x0 + 34, y, rc.Right - sbW - 6, y + treeRowH}, fType, sk.text, dtVCenter|dtSingle|dtEllipsis|dtNoPrefix)
			}
			// 滚动条
			sbx := rc.Right - sbW
			gpFillRect(g, rect{sbx, 0, rc.Right, rc.Bottom}, sk.bg)
			if len(gTreeRows) > v {
				col := blend(sk.text, sk.bg, .45)
				if gTreeDrag {
					col = blend(sk.text, sk.bg, .7)
				}
				gpFillRound(g, treeThumb(rc.Right, rc.Bottom), 5, col)
			}
		})
		return 0

	case wmEraseBkgnd:
		return 1

	case wmSize:
		treeClampTop()
		invalidate(hwnd)
		return 0

	case wmMouseWheel:
		delta := int(int16((wp >> 16) & 0xFFFF))
		gTreeTop -= delta / 120 * 3
		treeClampTop()
		invalidate(hwnd)
		return 0

	case wmMouseMove:
		var rc rect
		pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
		x := int32(int16(lp & 0xFFFF))
		y := int32(int16((lp >> 16) & 0xFFFF))
		if gTreeDrag {
			n := len(gTreeRows)
			vis := treeVisible()
			if n > vis {
				th := treeThumb(rc.Right, rc.Bottom)
				trackH := rc.Bottom - 2*sbArrow - (th.Bottom - th.Top)
				if trackH > 0 {
					gTreeTop = gTreeDragT + int((y-gTreeDragY)*int32(n-vis)/trackH)
				}
			}
			treeClampTop()
			invalidate(hwnd)
			return 0
		}
		h := gTreeTop + int(y/treeRowH)
		if x >= rc.Right-sbW || h >= len(gTreeRows) {
			h = -1
		}
		if h != gTreeHov {
			gTreeHov = h
			invalidate(hwnd)
		}
		trackLeave(hwnd)
		return 0

	case wmMouseLeave:
		if gTreeHov != -1 {
			gTreeHov = -1
			invalidate(hwnd)
		}
		return 0

	case wmLButtonDown:
		pSetFocus.Call(hwnd)
		var rc rect
		pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
		x := int32(int16(lp & 0xFFFF))
		y := int32(int16((lp >> 16) & 0xFFFF))
		if x >= rc.Right-sbW {
			th := treeThumb(rc.Right, rc.Bottom)
			switch {
			case y < sbArrow:
				gTreeTop--
			case y >= rc.Bottom-sbArrow:
				gTreeTop++
			case y >= th.Top && y < th.Bottom:
				gTreeDrag = true
				gTreeDragY = y
				gTreeDragT = gTreeTop
				pSetCapture.Call(hwnd)
			case y < th.Top:
				gTreeTop -= treeVisible()
			default:
				gTreeTop += treeVisible()
			}
			treeClampTop()
			invalidate(hwnd)
			return 0
		}
		i := gTreeTop + int(y/treeRowH)
		if i < 0 || i >= len(gTreeRows) {
			return 0
		}
		n := gTreeRows[i]
		x0 := int32(8 + n.depth*14)
		if len(n.kids) > 0 && x >= x0 && x < x0+12 {
			n.expanded = !n.expanded
			flattenTree()
			treeClampTop()
			invalidate(hwnd)
			return 0
		}
		setCurDir(n.path)
		return 0

	case wmLButtonUp:
		if gTreeDrag {
			gTreeDrag = false
			pReleaseCapture.Call()
			invalidate(hwnd)
		}
		return 0

	case wmCaptureChanged:
		gTreeDrag = false
		return 0
	}
	r, _, _ := pDefWindowProc.Call(hwnd, uintptr(m), wp, lp)
	return r
}

func registerTreeClass(hInst uintptr) {
	cls := u16("MirboxTree")
	var wc wndClassEx
	wc.Size = uint32(unsafe.Sizeof(wc))
	wc.Style = 0x0008
	wc.WndProc = syscall.NewCallback(treeProc)
	wc.Instance = hInst
	wc.Cursor, _, _ = pLoadCursor.Call(0, idcArrow)
	wc.ClassName = cls
	pRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc)))
}