package main

// GDI+ 绘制层：系统自带组件（gdiplus.dll），不增加发行体积。
// 负责抗锯齿的圆角矩形 / 圆点 / logo 绘制；文字仍走 GDI DrawText（ClearType）。

import (
	_ "embed"
	"math"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

//go:embed logo.png
var logoPNG []byte

func f32(v float32) uintptr { return uintptr(math.Float32bits(v)) }

var (
	gdiplus = syscall.NewLazyDLL("gdiplus.dll")

	pGdiplusStartup      = gdiplus.NewProc("GdiplusStartup")
	pGdipCreateFromHDC   = gdiplus.NewProc("GdipCreateFromHDC")
	pGdipDeleteGraphics  = gdiplus.NewProc("GdipDeleteGraphics")
	pGdipSetSmoothingMode = gdiplus.NewProc("GdipSetSmoothingMode")
	pGdipCreateSolidFill = gdiplus.NewProc("GdipCreateSolidFill")
	pGdipDeleteBrush     = gdiplus.NewProc("GdipDeleteBrush")
	pGdipFillRectangleI  = gdiplus.NewProc("GdipFillRectangleI")
	pGdipCreatePen1      = gdiplus.NewProc("GdipCreatePen1")
	pGdipDeletePen       = gdiplus.NewProc("GdipDeletePen")
	pGdipDrawRectangleI  = gdiplus.NewProc("GdipDrawRectangleI")
	pGdipFillEllipseI    = gdiplus.NewProc("GdipFillEllipseI")
	pGdipDrawEllipseI    = gdiplus.NewProc("GdipDrawEllipseI")
	pGdipCreatePath      = gdiplus.NewProc("GdipCreatePath")
	pGdipDeletePath      = gdiplus.NewProc("GdipDeletePath")
	pGdipAddPathArcI     = gdiplus.NewProc("GdipAddPathArcI")
	pGdipClosePathFigure = gdiplus.NewProc("GdipClosePathFigure")
	pGdipFillPath        = gdiplus.NewProc("GdipFillPath")
	pGdipDrawPath        = gdiplus.NewProc("GdipDrawPath")
	pGdipSetClipPath     = gdiplus.NewProc("GdipSetClipPath")
	pGdipResetClip       = gdiplus.NewProc("GdipResetClip")
	pGdipLoadImageFromFile = gdiplus.NewProc("GdipLoadImageFromFile")
	pGdipLoadImageFromStream = gdiplus.NewProc("GdipLoadImageFromStream")
	pGdipDisposeImage    = gdiplus.NewProc("GdipDisposeImage")
	pGdipDrawImageRectI  = gdiplus.NewProc("GdipDrawImageRectI")

	pSHCreateMemStream = shlwapi.NewProc("SHCreateMemStream")

	pCreateCompatibleDC     = gdi32.NewProc("CreateCompatibleDC")
	pCreateCompatibleBitmap = gdi32.NewProc("CreateCompatibleBitmap")
	pBitBlt                 = gdi32.NewProc("BitBlt")
	pDeleteDC               = gdi32.NewProc("DeleteDC")
	pGetTextExtentPoint32   = gdi32.NewProc("GetTextExtentPoint32W")
	pSetCursor              = user32.NewProc("SetCursor")
	pTrackMouseEvent        = user32.NewProc("TrackMouseEvent")
	pInvalidateRect         = user32.NewProc("InvalidateRect")
	pGetDC                  = user32.NewProc("GetDC")
	pReleaseDC              = user32.NewProc("ReleaseDC")
)

type gpStartupInput struct {
	Version                  uint32
	_                        uint32
	DebugEventCallback       uintptr
	SuppressBackgroundThread int32
	SuppressExternalCodecs   int32
}

var (
	gpToken uintptr
	gLogo   uintptr // GDI+ Image（mirbox.png）
)

func gpInit() {
	in := gpStartupInput{Version: 1}
	pGdiplusStartup.Call(uintptr(unsafe.Pointer(&gpToken)), uintptr(unsafe.Pointer(&in)), 0)
	// 内嵌 logo：不依赖安装目录里的 png 文件，任何机器都清晰
	if len(logoPNG) > 0 {
		if st, _, _ := pSHCreateMemStream.Call(uintptr(unsafe.Pointer(&logoPNG[0])), uintptr(len(logoPNG))); st != 0 {
			var img uintptr
			if r, _, _ := pGdipLoadImageFromStream.Call(st, uintptr(unsafe.Pointer(&img))); r == 0 && img != 0 {
				gLogo = img
			}
			comRelease(st)
		}
	}
	if gLogo == 0 {
		if exe, err := os.Executable(); err == nil {
			dir := filepath.Dir(exe)
			for _, p := range []string{filepath.Join(dir, "mirbox.png"), filepath.Join(dir, "assets", "mirbox.png")} {
				var img uintptr
				if r, _, _ := pGdipLoadImageFromFile.Call(uintptr(unsafe.Pointer(u16(p))), uintptr(unsafe.Pointer(&img))); r == 0 && img != 0 {
					gLogo = img
					break
				}
			}
		}
	}
}

func col(c uint32) uintptr { return uintptr(0xFF000000 | c) }

func gpBrush(c uint32) uintptr {
	var br uintptr
	pGdipCreateSolidFill.Call(col(c), uintptr(unsafe.Pointer(&br)))
	return br
}

func gpPen(c uint32) uintptr {
	var pen uintptr
	pGdipCreatePen1.Call(col(c), f32(1), 2 /*UnitPixel*/, uintptr(unsafe.Pointer(&pen)))
	return pen
}

func gpFillRect(g uintptr, rc rect, c uint32) {
	br := gpBrush(c)
	pGdipFillRectangleI.Call(g, br, uintptr(rc.Left), uintptr(rc.Top), uintptr(rc.Right-rc.Left), uintptr(rc.Bottom-rc.Top))
	pGdipDeleteBrush.Call(br)
}

func roundRectPath(rc rect, r int32) uintptr {
	w, h := rc.Right-rc.Left, rc.Bottom-rc.Top
	if r > w/2 {
		r = w / 2
	}
	if r > h/2 {
		r = h / 2
	}
	if r < 0 {
		r = 0
	}
	var p uintptr
	pGdipCreatePath.Call(0, uintptr(unsafe.Pointer(&p)))
	d := r * 2
	x, y := rc.Left, rc.Top
	pGdipAddPathArcI.Call(p, uintptr(x), uintptr(y), uintptr(d), uintptr(d), f32(180), f32(90))
	pGdipAddPathArcI.Call(p, uintptr(x+w-d), uintptr(y), uintptr(d), uintptr(d), f32(270), f32(90))
	pGdipAddPathArcI.Call(p, uintptr(x+w-d), uintptr(y+h-d), uintptr(d), uintptr(d), f32(0), f32(90))
	pGdipAddPathArcI.Call(p, uintptr(x), uintptr(y+h-d), uintptr(d), uintptr(d), f32(90), f32(90))
	pGdipClosePathFigure.Call(p)
	return p
}

func gpFillRound(g uintptr, rc rect, r int32, c uint32) {
	p := roundRectPath(rc, r)
	br := gpBrush(c)
	pGdipFillPath.Call(g, br, p)
	pGdipDeleteBrush.Call(br)
	pGdipDeletePath.Call(p)
}

func gpDrawRound(g uintptr, rc rect, r int32, c uint32) {
	// 边框画在像素内侧，避免 1px  pen 被裁掉半像素
	inner := rect{rc.Left, rc.Top, rc.Right - 1, rc.Bottom - 1}
	p := roundRectPath(inner, r)
	pen := gpPen(c)
	pGdipDrawPath.Call(g, pen, p)
	pGdipDeletePen.Call(pen)
	pGdipDeletePath.Call(p)
}

func gpFillEllipse(g uintptr, rc rect, c uint32) {
	br := gpBrush(c)
	pGdipFillEllipseI.Call(g, br, uintptr(rc.Left), uintptr(rc.Top), uintptr(rc.Right-rc.Left), uintptr(rc.Bottom-rc.Top))
	pGdipDeleteBrush.Call(br)
}

func gpDrawEllipse(g uintptr, rc rect, c uint32) {
	pen := gpPen(c)
	pGdipDrawEllipseI.Call(g, pen, uintptr(rc.Left), uintptr(rc.Top), uintptr(rc.Right-rc.Left-1), uintptr(rc.Bottom-rc.Top-1))
	pGdipDeletePen.Call(pen)
}

// gpText 用 GDI 画文字（ClearType），flags 用 DrawText 常量
func gpText(hdc uintptr, s string, rc rect, font uintptr, color uint32, flags uintptr) {
	if s == "" {
		return
	}
	old, _, _ := pSelectObject.Call(hdc, font)
	pSetBkMode.Call(hdc, 1)
	pSetTextColor.Call(hdc, uintptr(color))
	pDrawText.Call(hdc, uintptr(unsafe.Pointer(u16(s))), ^uintptr(0), uintptr(unsafe.Pointer(&rc)), flags)
	pSelectObject.Call(hdc, old)
}

const (
	dtLeft     = 0x00000000
	dtCenter   = 0x00000001
	dtRight    = 0x00000002
	dtVCenter  = 0x00000004
	dtSingle   = 0x00000020
	dtEllipsis = 0x00008000
	dtNoPrefix = 0x00000100
)

func textWidth(hdc uintptr, font uintptr, s string) int32 {
	old, _, _ := pSelectObject.Call(hdc, font)
	var sz point
	pGetTextExtentPoint32.Call(hdc, uintptr(unsafe.Pointer(u16(s))), uintptr(len([]rune(s))), uintptr(unsafe.Pointer(&sz)))
	pSelectObject.Call(hdc, old)
	return sz.X
}

// paintBuffered：双缓冲绘制，先画到内存位图再一次性贴出，避免闪烁
func paintBuffered(hwnd uintptr, draw func(hdc, g uintptr, rc rect)) {
	guiLog("paint enter hwnd=%x", hwnd)
	var ps [128]byte
	hdc, _, _ := pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps[0])))
	guiLog("paint begin hdc=%x", hdc)
	var rc rect
	pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	w, h := rc.Right, rc.Bottom
	guiLog("paint size %dx%d", w, h)
	if w > 0 && h > 0 {
		mem, _, _ := pCreateCompatibleDC.Call(hdc)
		bmp, _, _ := pCreateCompatibleBitmap.Call(hdc, uintptr(w), uintptr(h))
		old, _, _ := pSelectObject.Call(mem, bmp)
		var g uintptr
		pGdipCreateFromHDC.Call(mem, uintptr(unsafe.Pointer(&g)))
		pGdipSetSmoothingMode.Call(g, 4 /*AntiAlias*/)
		draw(mem, g, rc)
		guiLog("paint drawn")
		pGdipDeleteGraphics.Call(g)
		pBitBlt.Call(hdc, 0, 0, uintptr(w), uintptr(h), mem, 0, 0, 0x00CC0020 /*SRCCOPY*/)
		pSelectObject.Call(mem, old)
		pDeleteObject.Call(bmp)
		pDeleteDC.Call(mem)
	}
	pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps[0])))
	guiLog("paint end")
}

// drawLogo：圆角裁切画 PNG；没有 PNG 时退回图标资源
func drawLogo(hdc, g uintptr, rc rect) {
	if gLogo != 0 {
		p := roundRectPath(rc, 10)
		pGdipSetClipPath.Call(g, p, 0 /*CombineModeReplace*/)
		pGdipDrawImageRectI.Call(g, gLogo, uintptr(rc.Left), uintptr(rc.Top), uintptr(rc.Right-rc.Left), uintptr(rc.Bottom-rc.Top))
		pGdipResetClip.Call(g)
		pGdipDeletePath.Call(p)
		return
	}
	icon := gAppIcon
	if icon == 0 {
		icon, _, _ = pLoadIcon.Call(0, 32512)
	}
	pDrawIconEx.Call(hdc, uintptr(rc.Left), uintptr(rc.Top), icon, uintptr(rc.Right-rc.Left), uintptr(rc.Bottom-rc.Top), 0, 0, 3)
}

type trackMouseEvent struct {
	Size      uint32
	Flags     uint32
	HwndTrack uintptr
	HoverTime uint32
}

func trackLeave(hwnd uintptr) {
	t := trackMouseEvent{Size: uint32(unsafe.Sizeof(trackMouseEvent{})), Flags: 2 /*TME_LEAVE*/, HwndTrack: hwnd}
	pTrackMouseEvent.Call(uintptr(unsafe.Pointer(&t)))
}

func invalidate(hwnd uintptr) { pInvalidateRect.Call(hwnd, 0, 1) }