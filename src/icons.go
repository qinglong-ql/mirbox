package main

// 系统文件图标：SHGetFileInfo 按扩展名取图标并缓存，大尺寸用 32px 图标拉伸。

import (
	"path/filepath"
	"strings"
	"unsafe"
)

var (
	pSHGetFileInfo = shell32.NewProc("SHGetFileInfoW")
	pDestroyIcon   = user32.NewProc("DestroyIcon")
)

const (
	shgfiIcon         = 0x00000100
	shgfiSmallIcon    = 0x00000001
	shgfiUseFileAttrs = 0x00000010
	fileAttrNormal    = 0x00000080
	fileAttrDirectory = 0x00000010
	diNormal          = 0x0003
)

type shFileInfo struct {
	HIcon         uintptr
	IIcon         int32
	Attributes    uint32
	DisplayName   [260]uint16
	TypeName      [80]uint16
}

var iconCache = map[string]uintptr{}

// iconFor：dir=true 取文件夹图标；small=true 取 16px，否则 32px。
func iconFor(ext string, dir, small bool) uintptr {
	key := strings.ToLower(ext)
	if dir {
		key = "<dir>"
	}
	if small {
		key += "|s"
	}
	if h, ok := iconCache[key]; ok {
		return h
	}
	var fi shFileInfo
	flags := uintptr(shgfiIcon | shgfiUseFileAttrs)
	attr := uintptr(fileAttrNormal)
	name := "x" + ext
	if dir {
		attr = fileAttrDirectory
		name = "dir"
	}
	if small {
		flags |= shgfiSmallIcon
	}
	pSHGetFileInfo.Call(uintptr(unsafe.Pointer(u16(name))), attr,
		uintptr(unsafe.Pointer(&fi)), uintptr(unsafe.Sizeof(fi)), flags)
	iconCache[key] = fi.HIcon
	return fi.HIcon
}

// itemIcon：按列表项与目标像素尺寸取图标句柄（>32 用大图标拉伸）。
func itemIcon(it listItem, size int32) uintptr {
	if it.dir {
		return iconFor("", true, size <= 16)
	}
	return iconFor(filepath.Ext(it.name), false, size <= 16)
}

func drawIcon(hdc, h uintptr, x, y, size int32) {
	if h == 0 {
		return
	}
	pDrawIconEx.Call(hdc, uintptr(x), uintptr(y), h, uintptr(size), uintptr(size), 0, 0, diNormal)
}