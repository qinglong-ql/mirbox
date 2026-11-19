package main

// ISO 创建：系统自带 IMAPI2（imapi2fs.dll），IDispatch 晚绑定，零第三方依赖。
// CLSID 经注册表 HKEY_CLASSES_ROOT\IMAPI2FS.MsftFileSystemImage\CLSID 核实。

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

var (
	ole32    = syscall.NewLazyDLL("ole32.dll")
	oleaut32 = syscall.NewLazyDLL("oleaut32.dll")
	shlwapi  = syscall.NewLazyDLL("shlwapi.dll")

	pCoInitializeEx         = ole32.NewProc("CoInitializeEx")
	pCoCreateInstance       = ole32.NewProc("CoCreateInstance")
	pCoUninitialize         = ole32.NewProc("CoUninitialize")
	pSysAllocStringLen      = oleaut32.NewProc("SysAllocStringLen")
	pSysFreeString          = oleaut32.NewProc("SysFreeString")
	pSHCreateStreamOnFileEx = shlwapi.NewProc("SHCreateStreamOnFileEx")
)

type comGuid struct {
	d1 uint32
	d2 uint16
	d3 uint16
	d4 [8]byte
}

var (
	clsidFsImage = comGuid{0x2C941FC5, 0x975B, 0x59BE, [8]byte{0xA9, 0x60, 0x9A, 0x2A, 0x26, 0x28, 0x53, 0xA5}}
	iidDispatch  = comGuid{0x00020400, 0, 0, [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidStream    = comGuid{0x0000000C, 0, 0, [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidNull      = comGuid{}
)

const (
	vtEmpty    = 0
	vtI4       = 3
	vtBstr     = 8
	vtDispatch = 9
	vtBool     = 11
	vtUnknown  = 13

	dispMethod = 1
	dispGet    = 2
	dispPut    = 4
)

// IFsiDirectoryItem 早绑定 vtable 槽位（IUnknown 3 + IDispatch 4 + IFsiItem 12 之后）。
// 该接口为单继承 dual，IDispatch* 与 IFsiDirectoryItem* 同址，可直接按槽调用。
// 晚绑定 IDispatch::Invoke 对第二个参数 marshal 有缺陷（DISP_E_BADVARTYPE），故 AddFile/AddDirectory 走早绑定。
const (
	fsiGetItem      = 20
	fsiAddDirectory = 23
	fsiAddFile      = 24
)

type comVariant struct {
	vt  uint16
	_   [6]byte
	val uint64
}

type comDispParams struct {
	rgvarg        *comVariant
	rgdispidNamed *int32
	cArgs         uint32
	cNamedArgs    uint32
}

func comCall(obj uintptr, slot int, args ...uintptr) uintptr {
	vt := *(*uintptr)(unsafe.Pointer(obj))
	fn := *(*uintptr)(unsafe.Pointer(vt + uintptr(slot)*unsafe.Sizeof(uintptr(0))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{obj}, args...)...)
	return r
}

func comRelease(obj uintptr) {
	if obj != 0 {
		comCall(obj, 2)
	}
}

func comBstr(s string) uintptr {
	u := syscall.StringToUTF16(s)
	r, _, _ := pSysAllocStringLen.Call(uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1))
	return r
}

func comFreeBstr(b uintptr) {
	if b != 0 {
		pSysFreeString.Call(b)
	}
}

// fileStream 以只读共享方式打开磁盘文件为 IStream（STGM_READ|STGM_SHARE_DENY_NONE）。
func fileStream(path string) (uintptr, error) {
	u := syscall.StringToUTF16(path)
	var stm uintptr
	hr, _, _ := pSHCreateStreamOnFileEx.Call(uintptr(unsafe.Pointer(&u[0])), 0x40, 0x80, 0, 0, uintptr(unsafe.Pointer(&stm)))
	if hr != 0 || stm == 0 {
		return 0, fmt.Errorf("打开文件流失败 (hr=%x)", hr)
	}
	return stm, nil
}

func comDispid(obj uintptr, name string) (int32, error) {
	p := u16(name)
	var id int32
	hr := comCall(obj, 5, uintptr(unsafe.Pointer(&iidNull)), uintptr(unsafe.Pointer(&p)), 1, 0, uintptr(unsafe.Pointer(&id)))
	if hr != 0 {
		return 0, fmt.Errorf("COM 成员 %s 不存在 (hr=%x)", name, hr)
	}
	return id, nil
}

func comInvoke(obj uintptr, id int32, flags uintptr, args []comVariant, named []int32) (comVariant, error) {
	var dp comDispParams
	if len(args) > 0 {
		dp.rgvarg = &args[0]
	}
	dp.cArgs = uint32(len(args))
	if len(named) > 0 {
		dp.rgdispidNamed = &named[0]
		dp.cNamedArgs = uint32(len(named))
	}
	var res comVariant
	hr := comCall(obj, 6, uintptr(id), uintptr(unsafe.Pointer(&iidNull)), 0, flags,
		uintptr(unsafe.Pointer(&dp)), uintptr(unsafe.Pointer(&res)), 0, 0)
	if hr != 0 {
		return res, fmt.Errorf("COM 调用失败 (hr=%x)", hr)
	}
	return res, nil
}

func comPut(obj uintptr, name string, v comVariant) error {
	id, err := comDispid(obj, name)
	if err != nil {
		return err
	}
	_, err = comInvoke(obj, id, dispPut, []comVariant{v}, []int32{-3})
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

func comGet(obj uintptr, name string) (comVariant, error) {
	id, err := comDispid(obj, name)
	if err != nil {
		return comVariant{}, err
	}
	v, err := comInvoke(obj, id, dispGet, nil, nil)
	if err != nil {
		return v, fmt.Errorf("%s: %w", name, err)
	}
	return v, nil
}

// comMethod 参数按声明顺序传入（内部反转为 DISPPARAMS 顺序）
func comMethod(obj uintptr, name string, args ...comVariant) (comVariant, error) {
	id, err := comDispid(obj, name)
	if err != nil {
		return comVariant{}, err
	}
	rev := make([]comVariant, len(args))
	for i, a := range args {
		rev[len(args)-1-i] = a
	}
	v, err := comInvoke(obj, id, dispMethod, rev, nil)
	if err != nil {
		return v, fmt.Errorf("%s: %w", name, err)
	}
	return v, nil
}

func writeISO(ctx context.Context, base string, rels []string, out string, prog func(done, total int64)) error {
	if r, _, _ := pCoInitializeEx.Call(0, 2); r != 0 && r != 1 {
		return fmt.Errorf("COM 初始化失败 (hr=%x)", r)
	}
	defer pCoUninitialize.Call()

	var img uintptr
	hr, _, _ := pCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidFsImage)), 0, 1,
		uintptr(unsafe.Pointer(&iidDispatch)), uintptr(unsafe.Pointer(&img)))
	if hr != 0 || img == 0 {
		return fmt.Errorf("系统缺少 IMAPI2，无法创建 ISO (hr=%x)", hr)
	}
	defer comRelease(img)

	if err := comPut(img, "FileSystemsToCreate", comVariant{vt: vtI4, val: 7}); err != nil { // ISO9660+Joliet+UDF
		return err
	}
	vn := comBstr("Mirbox")
	err := comPut(img, "VolumeName", comVariant{vt: vtBstr, val: uint64(vn)})
	comFreeBstr(vn)
	if err != nil {
		return err
	}
	rv, err := comGet(img, "Root")
	if err != nil {
		return err
	}
	root := uintptr(rv.val)
	defer comRelease(root)

	dirs := map[string]uintptr{"": root}
	defer func() {
		for k, d := range dirs {
			if k != "" {
				comRelease(d)
			}
		}
	}()
	var ensureDir func(rel string) (uintptr, error)
	ensureDir = func(rel string) (uintptr, error) {
		if rel == "." {
			rel = ""
		}
		if d, ok := dirs[rel]; ok {
			return d, nil
		}
		parent, err := ensureDir(filepath.Dir(rel))
		if err != nil {
			return 0, err
		}
		name := filepath.Base(rel)
		nb := comBstr(name)
		hr := comCall(parent, fsiAddDirectory, nb)
		if hr != 0 {
			comFreeBstr(nb)
			return 0, fmt.Errorf("创建目录 %s 失败 (hr=%x)", name, hr)
		}
		var child uintptr
		hrI := comCall(parent, fsiGetItem, nb, uintptr(unsafe.Pointer(&child)))
		comFreeBstr(nb)
		if hrI != 0 || child == 0 {
			return 0, fmt.Errorf("读取目录 %s 失败 (hr=%x)", name, hrI)
		}
		dirs[rel] = child
		return child, nil
	}
	err = eachEntry(ctx, base, rels, func(full, name string, st os.FileInfo) error {
		rel := filepath.FromSlash(strings.TrimSuffix(name, "/"))
		if st.IsDir() {
			_, derr := ensureDir(rel)
			return derr
		}
		parent, derr := ensureDir(filepath.Dir(rel))
		if derr != nil {
			return derr
		}
		stm, serr := fileStream(full)
		if serr != nil {
			return serr
		}
		nb := comBstr(filepath.Base(rel))
		hr := comCall(parent, fsiAddFile, nb, stm)
		comFreeBstr(nb)
		comRelease(stm)
		if hr != 0 {
			return fmt.Errorf("添加文件 %s 失败 (hr=%x)", rel, hr)
		}
		return nil
	})
	if err != nil {
		return err
	}

	resv, err := comMethod(img, "CreateResultImage")
	if err != nil {
		return err
	}
	res := uintptr(resv.val)
	defer comRelease(res)
	tb, err := comGet(res, "TotalBlocks")
	if err != nil {
		return err
	}
	bs, err := comGet(res, "BlockSize")
	if err != nil {
		return err
	}
	total := int64(uint32(tb.val)) * int64(uint32(bs.val))

	sv, err := comGet(res, "ImageStream")
	if err != nil {
		return err
	}
	var stream uintptr
	hr = comCall(uintptr(sv.val), 0, uintptr(unsafe.Pointer(&iidStream)), uintptr(unsafe.Pointer(&stream)))
	comRelease(uintptr(sv.val))
	if hr != 0 || stream == 0 {
		return fmt.Errorf("取 ISO 流失败 (hr=%x)", hr)
	}
	defer comRelease(stream)

	f, err := os.Create(out)
	if err != nil {
		return err
	}
	defer f.Close()
	buf := make([]byte, 1<<16)
	var done int64
	for {
		if err := ctx.Err(); err != nil {
			os.Remove(out)
			return err
		}
		var got uint32
		hr := comCall(stream, 3, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(unsafe.Pointer(&got)))
		if hr != 0 {
			os.Remove(out)
			return fmt.Errorf("读 ISO 流失败 (hr=%x)", hr)
		}
		if got == 0 {
			break
		}
		if _, err := f.Write(buf[:got]); err != nil {
			os.Remove(out)
			return err
		}
		done += int64(got)
		if prog != nil {
			prog(done, total)
		}
	}
	return nil
}