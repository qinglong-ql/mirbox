package main

// Mirbox 原生 Win32 界面（不依赖第三方 UI 库，绘制走系统 GDI+）
// 外观对齐 v2-skins.html：自定义标题栏（红黄绿圆点）+ 品牌区 + 信息卡 +
// 圆角工具栏 + 自绘文件列表 + 状态栏 + toast。
// 两种模式：挂载管理器 / 浏览压缩包。

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

var (
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	comdlg32 = syscall.NewLazyDLL("comdlg32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	dwmapi   = syscall.NewLazyDLL("dwmapi.dll")

	pRegisterClassEx = user32.NewProc("RegisterClassExW")
	pCreateWindowEx  = user32.NewProc("CreateWindowExW")
	pDefWindowProc   = user32.NewProc("DefWindowProcW")
	pGetMessage      = user32.NewProc("GetMessageW")
	pTranslateMsg    = user32.NewProc("TranslateMessage")
	pDispatchMsg     = user32.NewProc("DispatchMessageW")
	pPostQuitMessage = user32.NewProc("PostQuitMessage")
	pShowWindow      = user32.NewProc("ShowWindow")
	pUpdateWindow    = user32.NewProc("UpdateWindow")
	pSendMessage     = user32.NewProc("SendMessageW")
	pSetWindowText   = user32.NewProc("SetWindowTextW")
	pGetModuleHandle = kernel32.NewProc("GetModuleHandleW")
	pLoadIcon        = user32.NewProc("LoadIconW")
	pLoadCursor      = user32.NewProc("LoadCursorW")
	pSetWindowPos    = user32.NewProc("SetWindowPos")
	pGetClientRect   = user32.NewProc("GetClientRect")
	pDragAcceptFiles = shell32.NewProc("DragAcceptFiles")
	pDragQueryFile   = shell32.NewProc("DragQueryFileW")
	pShellExecute    = shell32.NewProc("ShellExecuteW")
	pSHChangeNotify  = shell32.NewProc("SHChangeNotify")
	pGetOpenFileName = comdlg32.NewProc("GetOpenFileNameW")
	pCreateFont      = gdi32.NewProc("CreateFontW")
	pSetBkMode       = gdi32.NewProc("SetBkMode")
	pSetTextColor    = gdi32.NewProc("SetTextColor")
	pDrawText        = user32.NewProc("DrawTextW")
	pDrawIconEx      = user32.NewProc("DrawIconEx")
	pBeginPaint      = user32.NewProc("BeginPaint")
	pEndPaint        = user32.NewProc("EndPaint")
	pPostMessage     = user32.NewProc("PostMessageW")
	pSetTimer        = user32.NewProc("SetTimer")
	pKillTimer       = user32.NewProc("KillTimer")
	pSelectObject    = gdi32.NewProc("SelectObject")
	pDeleteObject    = gdi32.NewProc("DeleteObject")
	pDestroyWindow   = user32.NewProc("DestroyWindow")
	pScreenToClient  = user32.NewProc("ScreenToClient")
	pIsZoomed        = user32.NewProc("IsZoomed")
	pSysParamsInfo   = user32.NewProc("SystemParametersInfoW")
	pDwmSetAttr      = dwmapi.NewProc("DwmSetWindowAttribute")
	pClientToScreen  = user32.NewProc("ClientToScreen")
)

const (
	wsPopup        = 0x80000000
	wsThickframe   = 0x00040000
	wsVisible      = 0x10000000
	wsChild        = 0x40000000
	wsTabStop      = 0x00010000
	wsBorder       = 0x00800000
	wsClipChildren = 0x02000000
	bsPushButton   = 0x00000000
	esAutoVScroll  = 0x00000040
	esPassword     = 0x00000020

	wmCreate      = 0x0001
	wmDestroy     = 0x0002
	wmCommand     = 0x0111
	wmSetFont     = 0x0030
	wmDropFiles   = 0x0233
	wmNcHitTest   = 0x0084
	wmNcCalcSize  = 0x0083
	wmGetMinMax   = 0x0024
	wmLButtonUp   = 0x0202
	wmTimer       = 0x0113
	wmAppLoad     = 0x0401

	cwUseDefault = 0x80000000
	swShow       = 5
	idcArrow     = 32512
	idcHand      = 32649

	// 布局（对齐设计稿 px）
	tbH = 44 // 标题栏
	hdH = 78 // 品牌区
	tlH = 52 // 工具栏
	lhH = 32 // 列表表头
	stH = 37 // 状态栏

	idBtnA = 1101
	idBtnB = 1102
	idBtnC = 1103
	idBtnD = 1104
	idBtnView  = 1105
	idBtnAssoc = 1106
	idBtnLang  = 1107
	idBtnUpdate = 1108
)

type wndClassEx struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}

type rect struct{ Left, Top, Right, Bottom int32 }

type point struct{ X, Y int32 }

type msg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
}

type minMaxInfo struct {
	Reserved     point
	MaxSize      point
	MaxPosition  point
	MinTrackSize point
	MaxTrackSize point
}

type openFileName struct {
	StructSize      uint32
	Owner           uintptr
	Instance        uintptr
	Filter          *uint16
	CustomFilter    *uint16
	MaxCustomFilter uint32
	FilterIndex     uint32
	File            *uint16
	MaxFile         uint32
	FileTitle       *uint16
	MaxFileTitle    uint32
	InitialDir      *uint16
	Title           *uint16
	Flags           uint32
	FileOffset      uint16
	FileExtension   uint16
	DefExt          *uint16
	CustData        uintptr
	FnHook          uintptr
	TemplateName    *uint16
	PvReserved      uintptr
	DwReserved      uint32
	FlagsEx         uint32
}

var (
	fBrand, fSub, fTitle, fChipName, fChipMeta   uintptr
	fBtn, fBtnP, fHead, fName, fType, fSize     uintptr
	fBadge, fStatus, fEtag, fMeta, fToast, fHint uintptr
	fGlyph, gFont                               uintptr
	gAppIcon                                    uintptr

	gHwnd    uintptr
	gBrowse  string // 非空 = 浏览模式
	gEntries []browseEntry
	gItems   []listItem // 当前目录的直接子项（浏览模式右侧列表）
	gCurDir  string     // 当前目录（"" = 压缩包根）
	gClientW int32
	gClientH int32

	gChipName  string
	gChipMeta  string
	gEngineTag string
	gEngineMeta string

	gBtns        []vButton
	gTrafficHov  = -1
	gSkinHov     = -1
	gWasZoomed   bool
	gToastMsg    string
	gToastUntil  time.Time
	gOpCh        chan opResult
	gOpRunning   bool
)

type browseEntry struct {
	Path string
	Size int64
	Dir  bool
}

type listItem struct {
	name string
	path string
	dir  bool
	size int64
	typ  string
}

type vButton struct {
	id       int
	label    string
	rc       rect
	primary  bool
	disabled bool
	hover    bool
	pressed  bool
}

type opResult struct {
	kind string
	rec  Record
	err  error
	bd   *browseData
	dst  string
}

func u16(s string) *uint16 {
	p, _ := syscall.UTF16PtrFromString(s)
	return p
}

func createFontFace(size, weight int32, face string) uintptr {
	r, _, _ := pCreateFont.Call(uintptr(size), 0, 0, 0, uintptr(weight), 0, 0, 0, 1 /*DEFAULT_CHARSET*/, 0, 0, 5 /*CLEARTYPE*/, 0, uintptr(unsafe.Pointer(u16(face))))
	return r
}

func createFonts() {
	ui, mono := "Segoe UI", "Consolas"
	fBrand = createFontFace(-20, 600, ui)
	fSub = createFontFace(-11, 400, ui)
	fTitle = createFontFace(-12, 500, ui)
	fChipName = createFontFace(-12, 500, mono)
	fChipMeta = createFontFace(-10, 400, ui)
	fBtn = createFontFace(-12, 500, ui)
	fBtnP = createFontFace(-12, 600, ui)
	fHead = createFontFace(-10, 600, ui)
	fName = createFontFace(-12, 400, mono)
	fType = createFontFace(-11, 400, ui)
	fSize = createFontFace(-11, 400, mono)
	fBadge = createFontFace(-8, 700, mono)
	fStatus = createFontFace(-11, 400, ui)
	fEtag = createFontFace(-10, 600, ui)
	fMeta = createFontFace(-10, 400, ui)
	fToast = createFontFace(-12, 400, ui)
	fHint = createFontFace(-10, 400, ui)
	fGlyph = createFontFace(-10, 700, ui)
	gFont = createFontFace(-14, 400, ui)
}

func setFont(h uintptr) {
	if gFont != 0 {
		pSendMessage.Call(h, wmSetFont, gFont, 1)
	}
}

func humanSize(n int64) string {
	const k = 1024.0
	f := float64(n)
	switch {
	case f >= 1024*1024*1024:
		return fmt.Sprintf("%.2f GB", f/1024/1024/1024)
	case f >= 1024*1024:
		return fmt.Sprintf("%.2f MB", f/1024/1024)
	case f >= 1024:
		return fmt.Sprintf("%.1f KB", f/1024)
	}
	return fmt.Sprintf("%d B", n)
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

// ---------------- 数据加载 ----------------

func browseCols() []uiCol {
	return []uiCol{{T("colName"), 0, false}, {T("colType"), 180, false}, {T("colSize"), 100, true}}
}

func managerCols() []uiCol {
	return []uiCol{{T("colFile"), 260, false}, {T("colDrive"), 70, false}, {T("colEngine"), 180, false}, {T("colPath"), 0, false}}
}

func typeName(path string, dir bool) string {
	if dir {
		return T("typeDir")
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".exe", ".dll", ".sys":
		return T("typeExe")
	case ".ps1":
		return T("typePs1")
	case ".bat", ".cmd":
		return T("typeBat")
	case ".md":
		return T("typeMd")
	case ".txt", ".log":
		return T("typeTxt")
	case ".ico":
		return T("typeIco")
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp":
		return T("typeImg")
	case ".zip", ".7z", ".rar", ".mb", ".tar", ".gz", ".bz2", ".xz", ".cab", ".wim", ".iso":
		return T("typeArc")
	case ".go":
		return T("typeGo")
	case ".py":
		return T("typePy")
	case ".json", ".yaml", ".yml", ".toml", ".ini":
		return T("typeCfg")
	case ".html", ".css", ".js":
		return T("typeWeb")
	case ".pdf":
		return T("typePdf")
	case ".doc", ".docx":
		return T("typeWord")
	case ".xls", ".xlsx":
		return T("typeExcel")
	case ".mp3", ".wav", ".flac":
		return T("typeAudio")
	case ".mp4", ".mkv", ".avi":
		return T("typeVideo")
	}
	if ext := filepath.Ext(path); ext != "" {
		return Tf("typeFileFmt", strings.ToUpper(ext[1:]))
	}
	return T("typeFile")
}

func badgeText(path string, dir bool) string {
	if dir {
		return "DIR"
	}
	ext := strings.ToUpper(strings.TrimPrefix(filepath.Ext(path), "."))
	if ext == "" {
		return "FILE"
	}
	if len(ext) > 4 {
		ext = ext[:4]
	}
	return ext
}

func kindOfPath(p string) string {
	low := strings.ToLower(filepath.Base(p))
	switch {
	case strings.HasSuffix(low, ".mb"), strings.HasSuffix(low, ".7z"), strings.HasSuffix(low, ".xz"),
		strings.HasSuffix(low, ".rar"), strings.HasSuffix(low, ".cab"), strings.HasSuffix(low, ".iso"),
		strings.HasSuffix(low, ".wim"), strings.HasSuffix(low, ".001"):
		return "seven"
	case strings.HasSuffix(low, ".zip"):
		return "zip"
	case strings.HasSuffix(low, ".tar"), strings.HasSuffix(low, ".tar.gz"), strings.HasSuffix(low, ".tgz"):
		return "tar"
	case strings.HasSuffix(low, ".gz"):
		return "gz"
	case strings.HasSuffix(low, ".bz2"):
		return "bz2"
	}
	return ""
}

func engineInfo(kind, path string) (string, string) {
	low := strings.ToLower(path)
	switch kind {
	case "zip":
		return T("engZip"), T("engDescStream")
	case "tar":
		if strings.HasSuffix(low, ".tar.gz") || strings.HasSuffix(low, ".tgz") {
			return T("engTarGz"), T("engDescIndex")
		}
		return T("engTar"), T("engDescStream")
	case "gz":
		return T("engGzip"), T("engDescCache")
	case "bz2":
		return T("engBzip2"), T("engDescCache")
	case "dir":
		return "MB · ZPAQ", T("engDescCached")
	case "seven":
		if strings.HasSuffix(low, ".mb") {
			return "MB · LZMA2", T("engDescOnDemand")
		}
		return T("eng7z"), T("engDescOnDemand")
	}
	return "", ""
}

type browseData struct {
	entries                []browseEntry
	name, meta, tag, tagMeta string
	errMsg                 string
}

// computeBrowse 在后台 goroutine 跑（开包/列目录可能很慢），不碰任何 UI 全局量。
func computeBrowse(path string) *browseData {
	bd := &browseData{name: filepath.Base(path)}
	a, err := openArchive(path)
	if err != nil {
		bd.errMsg = Tf("browseOpenFailFmt", err.Error())
		bd.meta = T("unreadable")
		return bd
	}
	defer a.close()
	var walk func(n *Node, prefix string)
	walk = func(n *Node, prefix string) {
		names := make([]string, 0, len(n.kids))
		for k := range n.kids {
			names = append(names, k)
		}
		sortStrings(names)
		for _, k := range names {
			ch := n.kids[k]
			p := k
			if prefix != "" {
				p = prefix + "\\" + k
			}
			bd.entries = append(bd.entries, browseEntry{Path: p, Size: ch.Size, Dir: ch.Dir})
			if ch.Dir {
				walk(ch, p)
			}
		}
	}
	walk(a.Root, "")
	bd.meta = Tf("entriesFmt", len(bd.entries))
	if st, err := os.Stat(path); err == nil {
		bd.meta = humanSize(st.Size()) + " · " + bd.meta
	}
	bd.tag, bd.tagMeta = engineInfo(a.Kind, path)
	return bd
}

func applyBrowse(bd *browseData) {
	gEntries = bd.entries
	gChipName, gChipMeta = bd.name, bd.meta
	gEngineTag, gEngineMeta = bd.tag, bd.tagMeta
	pShowWindow.Call(gTreeHwnd, swShow)
	makeButtons()
	layout(gClientW, gClientH)
	buildTree()
	setCurDir("")
	if bd.errMsg != "" {
		gListError = bd.errMsg
		invalidate(gListHwnd)
	}
	invalidate(gHwnd)
}

func startBrowse(path string) {
	if gOpRunning {
		return
	}
	gOpRunning = true
	toastHold(Tf("loadingFmt", filepath.Base(path)))
	gOpCh = make(chan opResult, 1)
	go func() {
		gOpCh <- opResult{kind: "browse", bd: computeBrowse(path)}
	}()
	pSetTimer.Call(gHwnd, 3, 200, 0)
}

func refreshMounts() {
	rs := loadRecords()
	rows := make([]uiRow, 0, len(rs))
	for _, r := range rs {
		eng, _ := engineInfo(kindOfPath(r.Source), r.Source)
		if eng == "" {
			eng = r.Engine
		}
		rows = append(rows, uiRow{
			cells: []string{filepath.Base(r.Source), r.Drive, eng, r.Source},
			badge: strings.TrimSuffix(r.Drive, ":"),
		})
	}
	setListData(managerCols(), rows)
	gChipName, gChipMeta = T("chipManager"), Tf("chipMountsFmt", len(rs))
	gEngineTag, gEngineMeta = "WinFsp", T("metaMount")
	invalidate(gHwnd)
}

// ---------------- 列表回调 ----------------

func uiSelChanged() {
	if gBrowse != "" {
		for i := range gBtns {
			if gBtns[i].id == idBtnB {
				gBtns[i].disabled = gSel < 0 || gSel >= len(gItems) || gItems[gSel].dir
			}
		}
	}
	invalidate(gHwnd)
}

func uiOpenRow(i int) {
	if gBrowse != "" {
		if i < 0 || i >= len(gItems) {
			return
		}
		if gItems[i].dir {
			setCurDir(gItems[i].path)
			return
		}
		startOpen(gBrowse, gItems[i].path)
		return
	}
	rs := loadRecords()
	if i < 0 || i >= len(rs) {
		return
	}
	pShellExecute.Call(0, uintptr(unsafe.Pointer(u16("open"))), uintptr(unsafe.Pointer(u16("explorer.exe"))), uintptr(unsafe.Pointer(u16(rs[i].Drive+"\\"))), 0, 1)
}

// ---------------- 浏览导航 / 视图 / 语言 ----------------

// rebuildItems：取 gCurDir 的直接子项，文件夹优先、各自按名称排序
func rebuildItems() {
	gItems = nil
	for _, e := range gEntries {
		rel := e.Path
		if gCurDir != "" {
			if !strings.HasPrefix(rel, gCurDir+"\\") {
				continue
			}
			rel = rel[len(gCurDir)+1:]
		}
		if strings.Contains(rel, "\\") {
			continue
		}
		gItems = append(gItems, listItem{name: rel, path: e.Path, dir: e.Dir, size: e.Size, typ: typeName(e.Path, e.Dir)})
	}
	sort.SliceStable(gItems, func(i, j int) bool {
		if gItems[i].dir != gItems[j].dir {
			return gItems[i].dir
		}
		return strings.ToLower(gItems[i].name) < strings.ToLower(gItems[j].name)
	})
	gSel = -1
	gHover = -1
	gTop = 0
	gLeft = 0
	gCols = browseCols()
	listSyncScroll()
}

func setCurDir(path string) {
	gCurDir = path
	rebuildItems()
	expandTo(path)
	flattenTree()
	treeClampTop()
	invalidate(gTreeHwnd)
	invalidate(gListHwnd)
	invalidate(gHwnd)
	uiSelChanged()
}

func browseUp() {
	if gCurDir == "" {
		return
	}
	parent := ""
	if i := strings.LastIndex(gCurDir, "\\"); i >= 0 {
		parent = gCurDir[:i]
	}
	setCurDir(parent)
}

func setView(v int) {
	gView = v
	saveUI()
	gTop = 0
	gLeft = 0
	listSyncScroll()
	invalidate(gListHwnd)
	invalidate(gHwnd)
	closeDrop()
}

func setLang(i int) {
	gLang = i
	saveUI()
	if gHwnd != 0 {
		t := appBrand()
		if gBrowse != "" {
			t += " — " + filepath.Base(gBrowse)
		}
		pSetWindowText.Call(gHwnd, uintptr(unsafe.Pointer(u16(t))))
	}
	makeButtons()
	layout(gClientW, gClientH)
	if gBrowse != "" {
		// 芯片/引擎文案是缓存串，换语言必须重算，否则界面半中半英
		gChipMeta = Tf("entriesFmt", len(gEntries))
		if st, err := os.Stat(gBrowse); err == nil {
			gChipMeta = humanSize(st.Size()) + " · " + gChipMeta
		}
		gEngineTag, gEngineMeta = engineInfo(kindOfPath(gBrowse), gBrowse)
		rebuildItems()
		invalidate(gTreeHwnd)
		invalidate(gListHwnd)
	} else {
		refreshMounts()
	}
	if gAssocHwnd != 0 {
		assocMakeButtons()
		invalidate(gAssocHwnd)
	}
	invalidate(gHwnd)
	closeDrop()
}

// ---------------- toast / 异步操作 ----------------

func toast(msg string) {
	gToastMsg = msg
	gToastUntil = time.Now().Add(2200 * time.Millisecond)
	pSetTimer.Call(gHwnd, 2, 2200, 0)
	invalidate(gHwnd)
	invalidate(gListHwnd)
}

func toastHold(msg string) {
	gToastMsg = msg
	gToastUntil = time.Time{}
	invalidate(gHwnd)
	invalidate(gListHwnd)
}

func startMount(path string) {
	if gOpRunning {
		return
	}
	gOpRunning = true
	toastHold(Tf("mountingFmt", filepath.Base(path)))
	gOpCh = make(chan opResult, 1)
	go func() {
		r, err := spawn(path)
		gOpCh <- opResult{kind: "mount", rec: r, err: err}
	}()
	pSetTimer.Call(gHwnd, 3, 200, 0)
}

func startExtract(path string) {
	if gOpRunning {
		return
	}
	gOpRunning = true
	toastHold(Tf("extractingFmt", filepath.Base(path)))
	gOpCh = make(chan opResult, 1)
	go func() {
		gOpCh <- opResult{kind: "extract", err: doExtract(path)}
	}()
	pSetTimer.Call(gHwnd, 3, 200, 0)
}

func pollOp() {
	select {
	case r := <-gOpCh:
		gOpRunning = false
		pKillTimer.Call(gHwnd, 3)
		switch r.kind {
		case "mount":
			if r.err != nil {
				toast(Tf("mountFailFmt", r.err.Error()))
			} else {
				toast(Tf("mountOkFmt", r.rec.Drive, filepath.Base(r.rec.Source)))
				if gBrowse == "" {
					refreshMounts()
				}
			}
		case "extract":
			if r.err != nil {
				toast(Tf("extractFailFmt", r.err.Error()))
			} else {
				toast(T("extractOk"))
			}
		case "browse":
			applyBrowse(r.bd)
			if r.bd.errMsg != "" {
				toast(r.bd.errMsg)
			} else {
				toast(Tf("loadedFmt", len(r.bd.entries)))
			}
		case "open":
			if r.err != nil {
				toast(Tf("openFailFmt", r.err.Error()))
			} else {
				pShellExecute.Call(0, uintptr(unsafe.Pointer(u16("open"))), uintptr(unsafe.Pointer(u16(r.dst))), 0, 0, 1)
				toast(Tf("openedFmt", filepath.Base(r.dst)))
			}
		}
	default:
	}
}

// ---------------- 布局与绘制 ----------------

func trafficRect(i int, w int32) rect {
	x := w - 16 - 55 + int32(i*21)
	return rect{x, 15, x + 13, 28}
}

func skinDotRect(i int) rect {
	x := int32(16 + i*22)
	return rect{x, 15, x + 14, 29}
}

// paintTraffic：绿=最小化 黄=最大化 红=关闭；固定尺寸弹窗的黄点按系统惯例置灰禁用
func paintTraffic(hdc, g uintptr, w int32, hov int, maxEnabled bool) {
	sk := cur()
	cols := [3][2]uint32{{0x28C840, 0x1AAB29}, {0xFEBC2E, 0xDEA123}, {0xFF5F57, 0xE0443E}}
	glyphs := [3]string{"−", "+", "×"}
	for i := 0; i < 3; i++ {
		tr := trafficRect(i, w)
		f, b := cols[i][0], cols[i][1]
		if i == 1 && !maxEnabled {
			f = blend(f, sk.title, .45)
			b = blend(b, sk.title, .45)
		}
		gpFillEllipse(g, tr, f)
		gpDrawEllipse(g, tr, b)
		if hov == i && (i != 1 || maxEnabled) {
			gpText(hdc, glyphs[i], tr, fGlyph, 0x3A3A3A, dtCenter|dtVCenter|dtSingle|dtNoPrefix)
		}
	}
}

func paintSkinDots(hdc, g uintptr) {
	sk := cur()
	for i := range skins {
		dr := skinDotRect(i)
		gpFillEllipse(g, dr, skins[i].bg)
		gpDrawEllipse(g, dr, skins[i].border)
		gpFillEllipse(g, rect{dr.Left + 4, dr.Top + 4, dr.Right - 4, dr.Bottom - 4}, skins[i].accent)
		if i == gSkin {
			gpDrawEllipse(g, rect{dr.Left - 3, dr.Top - 3, dr.Right + 3, dr.Bottom + 3}, sk.accent)
			gpDrawEllipse(g, rect{dr.Left - 2, dr.Top - 2, dr.Right + 2, dr.Bottom + 2}, sk.accent)
		} else if i == gSkinHov {
			gpDrawEllipse(g, rect{dr.Left - 2, dr.Top - 2, dr.Right + 2, dr.Bottom + 2}, blend(sk.text2, sk.title, .55))
		}
	}
}

func upBtnRect() rect {
	y := int32(tbH + hdH + tlH)
	return rect{treeW + 16, y, treeW + 56, y + lhH}
}

// colorref：代码里色值是 0xRRGGBB，Win32 COLORREF 是 0x00BBGGRR
func colorref(c uint32) int32 {
	return int32((c&0xFF)<<16 | (c & 0xFF00) | (c>>16)&0xFF)
}

// applyFrameColor：把系统窗口边框/标题栏染成皮肤色，去掉白边
func applyFrameColor(hwnd uintptr) {
	col := colorref(cur().title)
	pDwmSetAttr.Call(hwnd, 34, uintptr(unsafe.Pointer(&col)), 4)
	pDwmSetAttr.Call(hwnd, 35, uintptr(unsafe.Pointer(&col)), 4)
}

func inRect(p point, rc rect) bool {
	return p.X >= rc.Left && p.X < rc.Right && p.Y >= rc.Top && p.Y < rc.Bottom
}

func layout(w, h int32) {
	gClientW, gClientH = w, h
	top := int32(tbH + hdH + tlH + lhH)
	listH := h - top - stH
	if gBrowse != "" && gTreeHwnd != 0 {
		pSetWindowPos.Call(gTreeHwnd, 0, 0, uintptr(top), uintptr(treeW), uintptr(listH), 0x0004)
		pSetWindowPos.Call(gListHwnd, 0, uintptr(treeW), uintptr(top), uintptr(w-treeW), uintptr(listH), 0x0004)
	} else if gListHwnd != 0 {
		pSetWindowPos.Call(gListHwnd, 0, 0, uintptr(top), uintptr(w), uintptr(listH), 0x0004)
	}
	// 按钮尺寸：前 4 个动作按钮靠左，其余工具按钮靠右
	hdc, _, _ := pGetDC.Call(gHwnd)
	widths := make([]int32, len(gBtns))
	for i := range gBtns {
		f := fBtn
		if gBtns[i].primary {
			f = fBtnP
		}
		bw := textWidth(hdc, f, gBtns[i].label) + 32
		if bw < 72 {
			bw = 72
		}
		widths[i] = bw
	}
	y := int32(tbH + hdH + 10)
	x := int32(24)
	for i := 0; i < 4 && i < len(gBtns); i++ {
		gBtns[i].rc = rect{x, y, x + widths[i], y + 32}
		x += widths[i] + 10
	}
	rx := w - 24
	for i := len(gBtns) - 1; i >= 4; i-- {
		rx -= widths[i]
		gBtns[i].rc = rect{rx, y, rx + widths[i], y + 32}
		rx -= 10
	}
	pReleaseDC.Call(gHwnd, hdc)
}

func makeButtons() {
	var labels []string
	if gBrowse != "" {
		labels = []string{T("btnMountThis"), T("btnOpenSel"), T("btnExtractAll"), T("btnRefresh")}
	} else {
		labels = []string{T("btnMountFile"), T("btnUnmount"), T("btnOpen"), T("btnRefresh")}
	}
	ids := []int{idBtnA, idBtnB, idBtnC, idBtnD}
	gBtns = nil
	for i, s := range labels {
		gBtns = append(gBtns, vButton{id: ids[i], label: s, primary: i == 0})
	}
	if gBrowse != "" {
		gBtns = append(gBtns, vButton{id: idBtnView, label: T("btnView")})
	}
	gBtns = append(gBtns, vButton{id: idBtnAssoc, label: T("btnAssoc")})
	gBtns = append(gBtns, vButton{id: idBtnLang, label: T("btnLang")})
	gBtns = append(gBtns, vButton{id: idBtnUpdate, label: T("btnUpdate")})
}

func drawBtn(hdc, g uintptr, b vButton) {
	sk := cur()
	bg, fg, bd := sk.panel, sk.text, sk.border
	font := fBtn
	if b.primary {
		bg, fg, bd = sk.primary, sk.ptext, sk.primary
		font = fBtnP
	}
	if b.disabled {
		bg = blend(bg, sk.bg, .45)
		fg = blend(fg, sk.bg, .45)
		bd = blend(bd, sk.bg, .45)
	} else if b.hover {
		bg = brighten(bg, 1.12)
		if b.primary {
			bd = bg
		}
	}
	rc := b.rc
	if b.pressed {
		rc = rect{rc.Left, rc.Top + 1, rc.Right, rc.Bottom + 1}
	}
	gpFillRound(g, rc, 8, bg)
	gpDrawRound(g, rc, 8, bd)
	gpText(hdc, b.label, rc, font, fg, dtCenter|dtVCenter|dtSingle|dtNoPrefix)
}

func statusText() string {
	if gBrowse != "" {
		s := Tf("statusReadyFmt", len(gEntries))
		if gSel >= 0 && gSel < len(gItems) {
			s += Tf("statusSelFmt", gItems[gSel].name)
		}
		return s
	}
	return Tf("statusMountsFmt", len(gRows))
}

func paintMain(hdc, g uintptr, rc rect) {
	sk := cur()
	w, h := rc.Right, rc.Bottom
	gpFillRect(g, rc, sk.bg)

	// ---- 标题栏 ----
	gpFillRect(g, rect{0, 0, w, tbH}, sk.title)
	gpFillRect(g, rect{0, tbH - 1, w, tbH}, sk.border)
	paintTraffic(hdc, g, w, gTrafficHov, true)
	title := appBrand()
	if gBrowse != "" {
		title = appBrand() + " — " + filepath.Base(gBrowse)
	}
	gpText(hdc, title, rect{96, 0, w - 96, tbH}, fTitle, sk.text2, dtCenter|dtVCenter|dtSingle|dtEllipsis|dtNoPrefix)
	paintSkinDots(hdc, g)

	// ---- 品牌区 ----
	hy := int32(tbH)
	drawLogo(hdc, g, rect{26, hy + 16, 72, hy + 62})
	gpText(hdc, "镜匣 Mirbox", rect{88, hy + 14, 500, hy + 38}, fBrand, sk.text, dtVCenter|dtSingle|dtNoPrefix)
	gpText(hdc, T("tagline"), rect{88, hy + 42, 640, hy + 58}, fSub, sk.text2, dtVCenter|dtSingle|dtNoPrefix)
	// 信息卡
	chipW := int32(220)
	if cw := textWidth(hdc, fChipName, gChipName) + 30; cw > chipW {
		chipW = cw
	}
	if cw := textWidth(hdc, fChipMeta, gChipMeta) + 30; cw > chipW {
		chipW = cw
	}
	if chipW > 340 {
		chipW = 340
	}
	if w > chipW+380 {
		cr := rect{w - 26 - chipW, hy + 13, w - 26, hy + 65}
		gpFillRound(g, cr, 10, sk.accent)
		gpFillRound(g, rect{cr.Left + 3, cr.Top, cr.Right, cr.Bottom}, 10, sk.panel)
		gpDrawRound(g, cr, 10, sk.border)
		gpText(hdc, gChipName, rect{cr.Left + 14, cr.Top + 8, cr.Right - 10, cr.Top + 26}, fChipName, sk.text, dtVCenter|dtSingle|dtEllipsis|dtNoPrefix)
		gpText(hdc, gChipMeta, rect{cr.Left + 14, cr.Top + 28, cr.Right - 10, cr.Top + 44}, fChipMeta, sk.text2, dtVCenter|dtSingle|dtEllipsis|dtNoPrefix)
	}
	gpFillRect(g, rect{0, hy + hdH - 1, w, hy + hdH}, sk.border)

	// ---- 工具栏 ----
	ty := hy + hdH
	for _, b := range gBtns {
		drawBtn(hdc, g, b)
	}
	gpFillRect(g, rect{0, ty + tlH - 1, w, ty + tlH}, sk.border)

	// ---- 列表表头 / 面包屑 ----
	ly := ty + tlH
	off := int32(0)
	if gBrowse != "" {
		off = treeW
		gpText(hdc, T("typeDir"), rect{16, ly, treeW - 8, ly + lhH}, fHead, sk.text3, dtVCenter|dtSingle|dtNoPrefix)
		gpFillRect(g, rect{treeW - 1, ly, treeW, ly + lhH}, sk.border)
	}
	if gBrowse != "" && gView != 5 {
		if gCurDir != "" {
			gpText(hdc, "←", upBtnRect(), fBtn, sk.accent, dtCenter|dtVCenter|dtSingle|dtNoPrefix)
		}
		path := filepath.Base(gBrowse)
		if gCurDir != "" {
			path += "  ›  " + strings.ReplaceAll(gCurDir, "\\", "  ›  ")
		}
		gpText(hdc, path, rect{off + 64, ly, w - 24, ly + lhH}, fHead, sk.text2, dtVCenter|dtSingle|dtEllipsis|dtNoPrefix)
	} else {
		cols := colRects(w - off - sbW)
		for i, c := range gCols {
			if i >= len(cols) {
				break
			}
			flags := uintptr(dtVCenter | dtSingle | dtNoPrefix)
			if c.right {
				flags |= dtRight
			}
			cr := cols[i]
			gpText(hdc, c.title, rect{cr.Left + off, ly, cr.Right + off, ly + lhH}, fHead, sk.text3, flags)
		}
	}
	gpFillRect(g, rect{0, ly + lhH - 1, w, ly + lhH}, sk.border)

	// ---- 状态栏 ----
	sy := h - stH
	gpFillRect(g, rect{0, sy, w, h}, sk.title)
	gpFillRect(g, rect{0, sy, w, sy + 1}, sk.border)
	gpFillEllipse(g, rect{24, sy + 15, 31, sy + 22}, sk.accent)
	gpText(hdc, statusText(), rect{40, sy, w - 260, h}, fStatus, sk.text2, dtVCenter|dtSingle|dtEllipsis|dtNoPrefix)
	right := w - 24
	if gEngineMeta != "" {
		mw := textWidth(hdc, fMeta, gEngineMeta)
		gpText(hdc, gEngineMeta, rect{right - mw, sy, right, h}, fMeta, sk.text3, dtVCenter|dtSingle|dtNoPrefix)
		right -= mw + 10
	}
	if gEngineTag != "" {
		ew := textWidth(hdc, fEtag, gEngineTag) + 18
		er := rect{right - ew, sy + 8, right, sy + 29}
		gpFillRound(g, er, 5, sk.accentSoft)
		gpText(hdc, gEngineTag, er, fEtag, sk.accent, dtCenter|dtVCenter|dtSingle|dtNoPrefix)
	}

}

// drawToast：画在列表子窗口上层（主窗口绘制会被 WS_CLIPCHILDREN 裁掉）
func drawToast(hdc, g uintptr, w, h int32) {
	if gToastMsg == "" {
		return
	}
	sk := cur()
	tw := textWidth(hdc, fToast, gToastMsg) + 32
	th := int32(34)
	tx := (w - tw) / 2
	ty2 := h - 52 - th
	gpFillRound(g, rect{tx - 2, ty2 + 4, tx + tw + 2, ty2 + th + 6}, 10, 0x40000000)
	tr := rect{tx, ty2, tx + tw, ty2 + th}
	gpFillRound(g, tr, 8, sk.panel)
	gpDrawRound(g, tr, 8, sk.border)
	gpText(hdc, gToastMsg, tr, fToast, sk.text, dtCenter|dtVCenter|dtSingle|dtNoPrefix)
}

// ---------------- 窗口过程 ----------------

func guiLog(f string, a ...any) {
	if os.Getenv("MIRBOX_GUI_DEBUG") == "" {
		return
	}
	fh, err := os.OpenFile(filepath.Join(os.TempDir(), "mirbox-gui.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return
	}
	defer fh.Close()
	fmt.Fprintf(fh, f+"\n", a...)
}

func wndProc(hwnd uintptr, m uint32, wp, lp uintptr) uintptr {
	guiLog("main msg %x wp=%x lp=%x", m, wp, lp)
	switch m {
	case wmCreate:
		gHwnd = hwnd
		createFonts()
		makeButtons()
		gListHwnd, _, _ = pCreateWindowEx.Call(0, uintptr(unsafe.Pointer(u16("MirboxList"))), 0,
			wsChild|wsVisible|wsTabStop, 0, 0, 100, 100, hwnd, 0, 0, 0)
		gTreeHwnd, _, _ = pCreateWindowEx.Call(0, uintptr(unsafe.Pointer(u16("MirboxTree"))), 0,
			wsChild|wsVisible|wsTabStop, 0, 0, 100, 100, hwnd, 0, 0, 0)
		if gBrowse == "" {
			pShowWindow.Call(gTreeHwnd, 0 /*SW_HIDE*/)
		}
		pDragAcceptFiles.Call(hwnd, 1)
		return 0

	case wmSize:
		var rc rect
		pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
		layout(rc.Right, rc.Bottom)
		invalidate(hwnd)
		// 最大化恢复后 DWM 偶发把系统边框带加回来（白边），强制重算一次边框
		if z, _, _ := pIsZoomed.Call(hwnd); z != 0 {
			gWasZoomed = true
		} else if gWasZoomed {
			gWasZoomed = false
			pSetWindowPos.Call(hwnd, 0, 0, 0, 0, 0, 0x0001|0x0002|0x0004|0x0010|0x0020)
		}
		return 0

	case wmEraseBkgnd:
		return 1

	case wmPaint:
		paintBuffered(hwnd, paintMain)
		return 0

	case wmAppLoad:
		if wp == 0 && gBrowse != "" {
			startBrowse(gBrowse)
		} else {
			refreshMounts()
		}
		return 0

	case wmNcCalcSize:
		// 收回系统缩放边框带：客户区=整个窗口，顶部不再出现系统边框横线；缩放改由 NcHitTest 手动命中
		if wp != 0 {
			return 0
		}

	case wmNcHitTest:
		pt := point{int32(int16(lp & 0xFFFF)), int32(int16((lp >> 16) & 0xFFFF))}
		pScreenToClient.Call(hwnd, uintptr(unsafe.Pointer(&pt)))
		if z, _, _ := pIsZoomed.Call(hwnd); z == 0 {
			const b = 6
			l, r := pt.X < b, pt.X >= gClientW-b
			t, bo := pt.Y < b, pt.Y >= gClientH-b
			switch {
			case t && l:
				return 13 // HTTOPLEFT
			case t && r:
				return 14 // HTTOPRIGHT
			case bo && l:
				return 16 // HTBOTTOMLEFT
			case bo && r:
				return 17 // HTBOTTOMRIGHT
			case l:
				return 10 // HTLEFT
			case r:
				return 11 // HTRIGHT
			case t:
				return 12 // HTTOP
			case bo:
				return 15 // HTBOTTOM
			}
		}
		r, _, _ := pDefWindowProc.Call(hwnd, uintptr(m), wp, lp)
		if r == 1 { // HTCLIENT：标题栏空白处允许拖动窗口
			if pt.Y < tbH {
				overTraffic := false
				for i := 0; i < 3; i++ {
					tr := trafficRect(i, gClientW)
					if inRect(pt, rect{tr.Left - 2, tr.Top - 2, tr.Right + 2, tr.Bottom + 2}) {
						overTraffic = true
					}
				}
				overDots := false
				for i := range skins {
					dr := skinDotRect(i)
					if inRect(pt, rect{dr.Left - 3, dr.Top - 3, dr.Right + 3, dr.Bottom + 3}) {
						overDots = true
					}
				}
				if !overTraffic && !overDots {
					return 2 // HTCAPTION
				}
			}
		}
		return r

	case wmGetMinMax:
		mm := (*minMaxInfo)(unsafe.Pointer(lp))
		var work rect
		pSysParamsInfo.Call(48 /*SPI_GETWORKAREA*/, 0, uintptr(unsafe.Pointer(&work)), 0)
		mm.MaxPosition = point{work.Left, work.Top}
		mm.MaxSize = point{work.Right - work.Left, work.Bottom - work.Top}
		mm.MinTrackSize = point{760, 520}
		return 0

	case wmLButtonDown:
		closeDrop()
		pt := point{int32(int16(lp & 0xFFFF)), int32(int16((lp >> 16) & 0xFFFF))}
		if gBrowse != "" && gCurDir != "" && inRect(pt, upBtnRect()) {
			browseUp()
			return 0
		}
		for i := range skins {
			dr := skinDotRect(i)
			if inRect(pt, rect{dr.Left - 3, dr.Top - 3, dr.Right + 3, dr.Bottom + 3}) {
				gSkin = i
				saveSkin()
				applyFrameColor(hwnd)
				invalidate(hwnd)
				invalidate(gListHwnd)
				invalidate(gTreeHwnd)
				return 0
			}
		}
		for i := range gBtns {
			if !gBtns[i].disabled && inRect(pt, gBtns[i].rc) {
				gBtns[i].pressed = true
				invalidate(hwnd)
				return 0
			}
		}
		return 0

	case wmLButtonUp:
		pt := point{int32(int16(lp & 0xFFFF)), int32(int16((lp >> 16) & 0xFFFF))}
		for i := 0; i < 3; i++ {
			tr := trafficRect(i, gClientW)
			if inRect(pt, rect{tr.Left - 2, tr.Top - 2, tr.Right + 2, tr.Bottom + 2}) {
				switch i {
				case 0:
					pShowWindow.Call(hwnd, 6 /*SW_MINIMIZE*/)
				case 1:
					if z, _, _ := pIsZoomed.Call(hwnd); z != 0 {
						pShowWindow.Call(hwnd, 9 /*SW_RESTORE*/)
					} else {
						pShowWindow.Call(hwnd, 3 /*SW_MAXIMIZE*/)
					}
				case 2:
					pDestroyWindow.Call(hwnd)
				}
				return 0
			}
		}
		for i := range gBtns {
			if gBtns[i].pressed {
				gBtns[i].pressed = false
				if !gBtns[i].disabled && inRect(pt, gBtns[i].rc) {
					runBtn(gBtns[i].id)
				}
				invalidate(hwnd)
				return 0
			}
		}
		return 0

	case wmMouseMove:
		pt := point{int32(int16(lp & 0xFFFF)), int32(int16((lp >> 16) & 0xFFFF))}
		hov := -1
		for i := 0; i < 3; i++ {
			tr := trafficRect(i, gClientW)
			if inRect(pt, rect{tr.Left - 2, tr.Top - 2, tr.Right + 2, tr.Bottom + 2}) {
				hov = i
			}
		}
		if hov != gTrafficHov {
			gTrafficHov = hov
			invalidate(hwnd)
		}
		dotHov := -1
		for i := range skins {
			dr := skinDotRect(i)
			if inRect(pt, rect{dr.Left - 3, dr.Top - 3, dr.Right + 3, dr.Bottom + 3}) {
				dotHov = i
			}
		}
		if dotHov != gSkinHov {
			gSkinHov = dotHov
			invalidate(hwnd)
		}
		btnHov := false
		for i := range gBtns {
			h := !gBtns[i].disabled && inRect(pt, gBtns[i].rc)
			if h != gBtns[i].hover {
				gBtns[i].hover = h
				invalidate(hwnd)
			}
			btnHov = btnHov || h
		}
		if btnHov || hov >= 0 || dotHov >= 0 {
			c, _, _ := pLoadCursor.Call(0, idcHand)
			pSetCursor.Call(c)
		}
		trackLeave(hwnd)
		return 0

	case wmMouseLeave:
		if gTrafficHov != -1 {
			gTrafficHov = -1
			invalidate(hwnd)
		}
		if gSkinHov != -1 {
			gSkinHov = -1
			invalidate(hwnd)
		}
		for i := range gBtns {
			if gBtns[i].hover {
				gBtns[i].hover = false
				invalidate(hwnd)
			}
		}
		return 0

	case wmTimer:
		switch wp {
		case 2:
			if !gToastUntil.IsZero() && time.Now().After(gToastUntil) {
				gToastMsg = ""
				pKillTimer.Call(hwnd, 2)
				invalidate(hwnd)
				invalidate(gListHwnd)
			}
		case 3:
			pollOp()
		case 4:
			if reloadSkinIfChanged() {
				applyFrameColor(hwnd)
				makeButtons()
				layout(gClientW, gClientH)
				cap := appBrand()
				if gBrowse != "" {
					cap += " — " + filepath.Base(gBrowse)
				}
				pSetWindowText.Call(hwnd, uintptr(unsafe.Pointer(u16(cap))))
				invalidate(hwnd)
				invalidate(gListHwnd)
				invalidate(gTreeHwnd)
			}
		}
		return 0

	case wmDropFiles:
		n, _, _ := pDragQueryFile.Call(lp, 0xFFFFFFFF, 0, 0)
		for i := uintptr(0); i < n; i++ {
			buf := make([]uint16, 1024)
			pDragQueryFile.Call(lp, i, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
			f := syscall.UTF16ToString(buf)
			if f == "" {
				continue
			}
			if st, err := os.Stat(f); err == nil && !st.IsDir() {
				if gBrowse != "" {
					gBrowse = f
					pSetWindowText.Call(hwnd, uintptr(unsafe.Pointer(u16(appBrand()+" — "+filepath.Base(f)))))
					startBrowse(f)
				} else {
					startMount(f)
				}
			}
		}
		return 0

	case wmDestroy:
		pPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := pDefWindowProc.Call(hwnd, uintptr(m), wp, lp)
	return r
}

func runBtn(id int) {
	switch id {
	case idBtnView:
		openDrop(1, btnRect(id))
		return
	case idBtnAssoc:
		openAssoc()
		return
	case idBtnLang:
		openDrop(2, btnRect(id))
		return
	case idBtnUpdate:
		checkUpdateUI()
		return
	}
	if gBrowse != "" {
		switch id {
		case idBtnA:
			startMount(gBrowse)
		case idBtnB:
			if gSel >= 0 && gSel < len(gItems) && !gItems[gSel].dir {
				startOpen(gBrowse, gItems[gSel].path)
			}
		case idBtnC:
			startExtract(gBrowse)
		case idBtnD:
			startBrowse(gBrowse)
		}
		return
	}
	switch id {
	case idBtnA:
		if f := pickFile(); f != "" {
			startMount(f)
		}
	case idBtnB:
		rs := loadRecords()
		if gSel >= 0 && gSel < len(rs) {
			if err := stopMount(rs[gSel].Drive); err != nil {
				toast(Tf("unmountFailFmt", err.Error()))
			} else {
				toast(Tf("unmountOkFmt", rs[gSel].Drive))
			}
			refreshMounts()
		}
	case idBtnC:
		uiOpenRow(gSel)
	case idBtnD:
		refreshMounts()
		toast(Tf("refreshedFmt", len(gRows)))
	}
}

func btnRect(id int) rect {
	for _, b := range gBtns {
		if b.id == id {
			return b.rc
		}
	}
	return rect{}
}

func pickFile() string {
	buf := make([]uint16, 32768)
	filter := T("pickFilterArc") + " (*.mb;*.zip;*.7z;*.rar;*.tar;*.gz;*.bz2;*.xz)\x00*.mb;*.zip;*.7z;*.rar;*.tar;*.tar.gz;*.tgz;*.gz;*.bz2;*.xz\x00" + T("pickFilterAll") + " (*.*)\x00*.*\x00\x00"
	var ofn openFileName
	ofn.StructSize = uint32(unsafe.Sizeof(ofn))
	ofn.Filter = u16(filter)
	ofn.File = &buf[0]
	ofn.MaxFile = uint32(len(buf))
	ofn.Title = u16(T("pickMountTitle"))
	ofn.Flags = 0x00080000 | 0x00001000 | 0x00000008
	r, _, _ := pGetOpenFileName.Call(uintptr(unsafe.Pointer(&ofn)))
	if r == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf)
}

// startOpen：浏览模式里双击/打开某个条目 → 后台解到临时目录，回 UI 线程再交给系统打开
func startOpen(archive, entry string) {
	if gOpRunning {
		return
	}
	gOpRunning = true
	toastHold(Tf("extractOneFmt", filepath.Base(entry)))
	gOpCh = make(chan opResult, 1)
	go func() {
		dst, err := extractToTemp(archive, entry)
		gOpCh <- opResult{kind: "open", dst: dst, err: err}
	}()
	pSetTimer.Call(gHwnd, 3, 200, 0)
}

func extractToTemp(archive, entry string) (string, error) {
	tmp := filepath.Join(os.TempDir(), "mirbox-open")
	os.MkdirAll(tmp, 0755)
	a, err := openArchive(archive)
	if err != nil {
		return "", err
	}
	defer a.close()
	p := "/" + strings.ReplaceAll(entry, "\\", "/")
	n := a.lookupNode(p)
	if n == nil || n.Dir {
		return "", fmt.Errorf(T("errNoSuchEntry"))
	}
	dst := filepath.Join(tmp, filepath.Base(entry))
	f, err := os.Create(dst)
	if err != nil {
		return "", err
	}
	buf := make([]byte, 1<<20)
	var off int64
	for off < n.Size {
		want := int64(len(buf))
		if off+want > n.Size {
			want = n.Size - off
		}
		m, _ := a.readAt(n, buf[:want], off)
		if m <= 0 {
			break
		}
		f.Write(buf[:m])
		off += int64(m)
	}
	f.Close()
	return dst, nil
}

func (a *Archive) lookupNode(p string) *Node {
	cur := a.Root
	for _, seg := range strings.Split(strings.Trim(p, "/"), "/") {
		if seg == "" || cur == nil {
			continue
		}
		cur = cur.kids[seg]
		if cur == nil {
			return nil
		}
	}
	return cur
}

func hideConsole() {
	if h, _, _ := procGetConsoleWindow.Call(); h != 0 {
		pShowWindow.Call(h, 0)
	}
}

func runGUI(openFile string) {
	// Win32 窗口有线程亲和性：创建窗口与消息循环必须在同一 OS 线程，
	// 否则 Go 调度器把 goroutine 迁到别的线程后消息队列无人派发 → 随机卡死。
	runtime.LockOSThread()
	gBrowse = openFile
	hideConsole()
	loadSkin()
	cleanStaleDriveIcons()
	gpInit()

	hInst, _, _ := pGetModuleHandle.Call(0)
	cursor, _, _ := pLoadCursor.Call(0, idcArrow)
	icon, _, _ := pLoadIcon.Call(hInst, 1)
	gAppIcon = icon

	cls := u16("MirboxMain")
	var wc wndClassEx
	wc.Size = uint32(unsafe.Sizeof(wc))
	wc.Style = 0x0002 | 0x0001 | 0x0008 // CS_HREDRAW | CS_VREDRAW | CS_DBLCLKS
	wc.WndProc = syscall.NewCallback(wndProc)
	wc.Instance = hInst
	wc.Icon = icon
	wc.Cursor = cursor
	wc.ClassName = cls
	pRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc)))
	registerListClass(hInst)
	registerTreeClass(hInst)
	registerDropClass(hInst)

	hwnd, _, _ := pCreateWindowEx.Call(0, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(u16(appBrand()+" v"+appVersion))),
		wsPopup|wsThickframe|wsVisible|wsClipChildren, cwUseDefault, cwUseDefault, 980, 620, 0, 0, hInst, 0)
	if hwnd == 0 {
		msgBox("Mirbox", T("winFail"))
		return
	}
	// Win11 圆角窗口（Win10 上调用失败也不影响）
	round := int32(2)
	pDwmSetAttr.Call(hwnd, 33, uintptr(unsafe.Pointer(&round)), 4)
	applyFrameColor(hwnd)

	if gBrowse != "" {
		pSetWindowText.Call(hwnd, uintptr(unsafe.Pointer(u16(appBrand()+" — "+filepath.Base(gBrowse)))))
	}
	pShowWindow.Call(hwnd, swShow)
	pUpdateWindow.Call(hwnd)
	pSetTimer.Call(hwnd, 4, 500, 0)

	// 数据放到窗口显示之后再加载，避免创建期阻塞导致「未响应」
	if gBrowse != "" {
		pPostMessage.Call(hwnd, wmAppLoad, 0, 0)
	} else {
		pPostMessage.Call(hwnd, wmAppLoad, 1, 0)
	}
	messageLoop()
}

func messageLoop() {
	var m msg
	for {
		r, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		pTranslateMsg.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMsg.Call(uintptr(unsafe.Pointer(&m)))
	}
}

// ---------------- 添加到压缩包 对话框（右键菜单调用，自绘跟随皮肤） ----------------

func runDialogOnly(paths []string) {
	runtime.LockOSThread()
	loadSkin()
	gpInit()
	createFonts()
	openCompressDialog(paths)
	if gDlgHwnd == 0 {
		return
	}
	messageLoop()
}

const (
	dlgW = 560
	dlgH = 586

	wmCtlColorEdit = 0x0133
)

var (
	pSetBkColor      = gdi32.NewProc("SetBkColor")
	pCreateSolidBrush = gdi32.NewProc("CreateSolidBrush")
	pEnableWindow    = user32.NewProc("EnableWindow")
	pGetWindowText   = user32.NewProc("GetWindowTextW")
)

var (
	gDlgHwnd  uintptr
	gDlgEdit  uintptr
	gDlgPass  uintptr
	gDlgSrcs  []string
	gDlgState int // 0 编辑 1 压缩中 2 完成 3 失败/取消
	gDlgFmt   int
	gDlgLevel = 1
	gDlgDict  = 0
	gDlgThr   int
	gDlgSplit int
	gDlgSplitBytes int64
	gDlgKind  int // 0 通用自动 1 文字/代码 2 图片/视频/已压缩
	gDlgOpen  bool
	gDlgDrop  int // 0 无 1 格式 2 等级 3 字典 4 线程 5 分卷 6 类型
	gDlgDropHov int
	gDlgHov   string
	gDlgOut   string
	gDlgErr   string
	gDlgNote  string
	gDlgStart time.Time
	gDlgCancel context.CancelFunc
	gDlgCh    chan error
	gDlgDone  atomic.Int64
	gDlgTotal atomic.Int64
	gDlgBtns  [2]vButton // 0 取消/停止/关闭 1 确定/打开文件夹/重试
	gEditBrush uintptr
	gEditBrushCol uint32
	gDlgClassDone bool
)

var dlgFmts = []struct{ label, format, ext string }{
	{"fmtMb", "mb", ".mb"},
	{"fmt7z", "7z", ".7z"},
	{"fmtZip", "zip", ".zip"},
	{"fmtTar", "tar", ".tar"},
	{"tar.gz", "tar.gz", ".tar.gz"},
	{"tar.bz2", "tar.bz2", ".tar.bz2"},
	{"tar.xz", "tar.xz", ".tar.xz"},
	{"fmtWim", "wim", ".wim"},
	{"fmtIso", "iso", ".iso"},
}

var (
	dlgSrcRc  = rect{24, 60, 536, 108}
	dlgEditRc = rect{24, 142, 448, 174}
	dlgBrowseRc = rect{456, 142, 536, 174}
	dlgPassRc = rect{292, 336, 536, 368}
	dlgDropRc = [7]rect{
		{},
		{24, 208, 268, 240},
		{292, 208, 536, 240},
		{24, 274, 268, 306},
		{292, 274, 536, 306},
		{24, 336, 268, 368},
		{24, 402, 268, 434},
	}
	dlgChkRc = rect{24, 450, 42, 468}
	dlgBarRc = rect{24, 450, 536, 460}
)

func dlgDropItems(which int) []string {
	switch which {
	case 1:
		s := make([]string, len(dlgFmts))
		for i, f := range dlgFmts {
			s[i] = T(f.label)
		}
		return s
	case 2:
		return []string{T("lvlFast"), T("lvlStd"), T("lvlMax")}
	case 3:
		return []string{"16 MB", "32 MB", "64 MB", "128 MB", "256 MB"}
	case 5:
		return []string{T("splitNone"), "10 MB", "100 MB", T("splitCD"), T("splitDVD"), T("splitUSB")}
	case 6:
		return []string{T("kindAuto"), T("kindText"), T("kindMedia")}
	default:
		return []string{T("thrAuto"), "2", "4", "8", "16"}
	}
}

func dlgDropSel(which int) int {
	switch which {
	case 1:
		return gDlgFmt
	case 2:
		return gDlgLevel
	case 3:
		return gDlgDict
	case 5:
		return gDlgSplit
	case 6:
		return gDlgKind
	default:
		return gDlgThr
	}
}

func dlgDropSet(which, i int) {
	switch which {
	case 1:
		gDlgFmt = i
	case 2:
		gDlgLevel = i
	case 3:
		gDlgDict = i
	case 5:
		gDlgSplit = i
	case 6:
		gDlgKind = i
	default:
		gDlgThr = i
	}
}

func dlgDropOverlay(which int) rect {
	rc := dlgDropRc[which]
	n := int32(len(dlgDropItems(which)))
	h := n*28 + 8
	if rc.Bottom+4+h > dlgH-8 {
		top := rc.Top - 4 - h
		// 上翻列表会被路径输入框（真实子窗口）盖住，避开它的下缘
		if top < dlgEditRc.Bottom+4 {
			top = dlgEditRc.Bottom + 4
		}
		return rect{rc.Left, top, rc.Right, top + h}
	}
	return rect{rc.Left, rc.Bottom + 4, rc.Right, rc.Bottom + 4 + h}
}

func dlgLayout() {
	cancel, ok := T("dlgCancel"), T("dlgOk")
	okPrimary, okDisabled := true, false
	switch gDlgState {
	case 1:
		cancel, ok, okDisabled = T("dlgStop"), T("dlgCompressing"), true
	case 2:
		cancel, ok = T("dlgClose"), T("dlgOpenFolder")
	case 3:
		cancel, ok = T("dlgClose"), T("dlgRetry")
	}
	gDlgBtns[0] = vButton{id: 0, label: cancel, rc: rect{348, 528, 436, 564}, hover: gDlgHov == "cancel"}
	gDlgBtns[1] = vButton{id: 1, label: ok, rc: rect{448, 528, 536, 564}, primary: okPrimary, disabled: okDisabled, hover: gDlgHov == "ok"}
}

func dlgEditGet() string {
	buf := make([]uint16, 1024)
	pGetWindowText.Call(gDlgEdit, uintptr(unsafe.Pointer(&buf[0])), 1024)
	return strings.TrimSpace(syscall.UTF16ToString(buf))
}

func dlgEditSet(s string) {
	pSetWindowText.Call(gDlgEdit, uintptr(unsafe.Pointer(u16(s))))
}

func dlgPassGet() string {
	buf := make([]uint16, 256)
	pGetWindowText.Call(gDlgPass, uintptr(unsafe.Pointer(&buf[0])), 256)
	return syscall.UTF16ToString(buf)
}

type browseInfo struct {
	Owner       uintptr
	Root        uintptr
	DisplayName *uint16
	Title       *uint16
	Flags       uint32
	_           uint32
	Callback    uintptr
	LParam      uintptr
	Image       int32
	_           int32
}

var (
	pSHBrowseForFolder   = shell32.NewProc("SHBrowseForFolderW")
	pSHGetPathFromIDList = shell32.NewProc("SHGetPathFromIDListW")
	pCoTaskMemFree       = ole32.NewProc("CoTaskMemFree")
)

// dlgBrowseFolder：系统文件夹选择器，选完只换目录、保留文件名
func dlgBrowseFolder() {
	var bi browseInfo
	bi.Owner = gDlgHwnd
	bi.Title = u16(T("dlgPickFolder"))
	bi.Flags = 0x00000041 // BIF_RETURNONLYFSDIRS | BIF_NEWDIALOGSTYLE
	pidl, _, _ := pSHBrowseForFolder.Call(uintptr(unsafe.Pointer(&bi)))
	if pidl == 0 {
		return
	}
	defer pCoTaskMemFree.Call(pidl)
	buf := make([]uint16, 1024)
	if ok, _, _ := pSHGetPathFromIDList.Call(pidl, uintptr(unsafe.Pointer(&buf[0]))); ok != 0 {
		folder := syscall.UTF16ToString(buf)
		dlgEditSet(filepath.Join(folder, filepath.Base(dlgEditGet())))
	}
}

func dlgFixExt() {
	out := dlgEditGet()
	lower := strings.ToLower(out)
	for _, known := range []string{".tar.gz", ".tar.bz2", ".tar.xz", ".mb", ".7z", ".zip", ".tar", ".wim", ".iso"} {
		if strings.HasSuffix(lower, known) {
			out = out[:len(out)-len(known)]
			break
		}
	}
	dlgEditSet(out + dlgFmts[gDlgFmt].ext)
}

func paintDlg(hdc, g uintptr, rc rect) {
	sk := cur()
	w := rc.Right
	gpFillRect(g, rc, sk.bg)

	gpFillRect(g, rect{0, 0, w, tbH}, sk.title)
	gpFillRect(g, rect{0, tbH - 1, w, tbH}, sk.border)
	th := -1
	if len(gDlgHov) == 2 && gDlgHov[0] == 't' {
		th = int(gDlgHov[1] - '0')
	}
	paintTraffic(hdc, g, w, th, false)
	gpText(hdc, T("dlgTitle"), rect{96, 0, w - 96, tbH}, fTitle, sk.text2, dtCenter|dtVCenter|dtSingle|dtNoPrefix)
	paintSkinDots(hdc, g)

	// 源文件卡
	gpFillRound(g, dlgSrcRc, 10, sk.panel)
	gpDrawRound(g, dlgSrcRc, 10, sk.border)
	badge := rect{dlgSrcRc.Left + 14, dlgSrcRc.Top + 14, dlgSrcRc.Left + 46, dlgSrcRc.Top + 34}
	gpFillRound(g, badge, 6, sk.accentSoft)
	gpText(hdc, T("dlgSrcBadge"), badge, fBadge, sk.accent, dtCenter|dtVCenter|dtSingle|dtNoPrefix)
	srcName := filepath.Base(gDlgSrcs[0])
	meta := T("typeDir")
	if st, err := os.Stat(gDlgSrcs[0]); err == nil && !st.IsDir() {
		meta = humanSize(st.Size())
	}
	srcFull := gDlgSrcs[0]
	if len(gDlgSrcs) > 1 {
		srcName = fmt.Sprintf(T("dlgMultiN"), len(gDlgSrcs))
		meta = srcName
		srcFull = strings.Join(gDlgSrcs, ", ")
	}
	gpText(hdc, srcName, rect{badge.Right + 10, dlgSrcRc.Top + 8, dlgSrcRc.Right - 14, dlgSrcRc.Top + 28}, fChipName, sk.text, dtSingle|dtVCenter|dtEllipsis|dtNoPrefix)
	gpText(hdc, meta+" · "+srcFull, rect{badge.Right + 10, dlgSrcRc.Top + 26, dlgSrcRc.Right - 14, dlgSrcRc.Bottom - 8}, fChipMeta, sk.text3, dtSingle|dtVCenter|dtEllipsis|dtNoPrefix)

	label := func(s string, x, y int32) {
		gpText(hdc, s, rect{x, y, x + 240, y + 16}, fHead, sk.text3, dtSingle|dtVCenter|dtNoPrefix)
	}
	label(T("dlgOutName"), 24, 122)
	gpFillRound(g, dlgEditRc, 8, sk.panel)
	gpDrawRound(g, dlgEditRc, 8, sk.border)
	if gDlgState == 0 {
		drawBtn(hdc, g, vButton{id: 2, label: T("dlgBrowse"), rc: dlgBrowseRc, hover: gDlgHov == "browse"})
	}
	gpFillRound(g, dlgPassRc, 8, sk.panel)
	pbd := sk.border
	if gDlgHov == "pass" {
		pbd = sk.accent
	}
	gpDrawRound(g, dlgPassRc, 8, pbd)

	label(T("dlgFmt"), 24, 188)
	label(T("dlgLevel"), 292, 188)
	label(T("dlgDict"), 24, 254)
	label(T("dlgThreads"), 292, 254)
	label(T("dlgSplit"), 24, 320)
	label(T("dlgPass"), 292, 320)
	label(T("dlgKind"), 24, 386)
	gpText(hdc, T([]string{"kindHintAuto", "kindHintText", "kindHintMedia"}[gDlgKind]), rect{292, 402, 536, 434}, fHint, sk.text3, dtSingle|dtVCenter|dtEllipsis|dtNoPrefix)
	for which := 1; which <= 6; which++ {
		drc := dlgDropRc[which]
		bd := sk.border
		if gDlgDrop == which || gDlgHov == fmt.Sprintf("d%d", which) {
			bd = sk.accent
		}
		gpFillRound(g, drc, 8, sk.panel)
		gpDrawRound(g, drc, 8, bd)
		items := dlgDropItems(which)
		sel := dlgDropSel(which)
		txt := items[sel]
		gpText(hdc, txt, rect{drc.Left + 12, drc.Top, drc.Right - 30, drc.Bottom}, fBtn, sk.text, dtSingle|dtVCenter|dtEllipsis|dtNoPrefix)
		gpText(hdc, "▾", rect{drc.Right - 26, drc.Top, drc.Right - 8, drc.Bottom}, fGlyph, sk.text3, dtCenter|dtVCenter|dtSingle|dtNoPrefix)
	}

	if gDlgState == 1 {
		gpFillRound(g, dlgBarRc, 5, sk.panel)
		gpDrawRound(g, dlgBarRc, 5, sk.border)
		done, total := gDlgDone.Load(), gDlgTotal.Load()
		bw := dlgBarRc.Right - dlgBarRc.Left
		if total > 0 && done > 0 {
			fw := int32(float64(bw) * float64(done) / float64(total))
			if fw > 4 {
				gpFillRound(g, rect{dlgBarRc.Left, dlgBarRc.Top, dlgBarRc.Left + fw, dlgBarRc.Bottom}, 5, sk.accent)
			}
		} else {
			off := int32(time.Since(gDlgStart).Milliseconds()/8) % (bw + 80) - 80
			l := dlgBarRc.Left + off
			r := l + 80
			if l < dlgBarRc.Left {
				l = dlgBarRc.Left
			}
			if r > dlgBarRc.Right {
				r = dlgBarRc.Right
			}
			if r > l {
				gpFillRound(g, rect{l, dlgBarRc.Top, r, dlgBarRc.Bottom}, 5, sk.accent)
			}
		}
	} else {
		ck := dlgChkRc
		if gDlgOpen {
			gpFillRound(g, ck, 5, sk.accent)
			gpText(hdc, "✓", ck, fGlyph, sk.ptext, dtCenter|dtVCenter|dtSingle|dtNoPrefix)
		} else {
			gpFillRound(g, ck, 5, sk.panel)
			gpDrawRound(g, ck, 5, sk.border)
		}
		gpText(hdc, T("dlgOpenAfter"), rect{ck.Right + 10, ck.Top - 2, 300, ck.Bottom + 2}, fBtn, sk.text, dtSingle|dtVCenter|dtNoPrefix)
	}

	// 状态行
	statusRc := rect{24, 476, 536, 516}
	switch gDlgState {
	case 0:
		note := gDlgNote
		if note == "" {
			note = T("dlgHint")
		}
		col := sk.text3
		if gDlgNote != "" {
			col = 0xC0392B
		}
		gpText(hdc, note, statusRc, fHint, col, dtSingle|dtVCenter|dtEllipsis|dtNoPrefix)
	case 1:
		done, total := gDlgDone.Load(), gDlgTotal.Load()
		sec := int(time.Since(gDlgStart).Seconds())
		s := Tf("dlgWorkingSecFmt", sec)
		if total > 0 {
			s = Tf("dlgWorkingFmt", done*100/total, humanSize(done), humanSize(total), sec)
		}
		gpText(hdc, s, statusRc, fStatus, sk.text2, dtSingle|dtVCenter|dtEllipsis|dtNoPrefix)
	case 2:
		var sz int64
		if st, err := os.Stat(gDlgOut); err == nil {
			sz = st.Size()
		}
		s := Tf("dlgDoneFmt", gDlgOut, humanSize(sz))
		gpText(hdc, s, statusRc, fStatus, sk.accent, dtSingle|dtVCenter|dtEllipsis|dtNoPrefix)
	case 3:
		gpText(hdc, gDlgErr, statusRc, fStatus, 0xC0392B, dtSingle|dtVCenter|dtEllipsis|dtNoPrefix)
	}

	dlgLayout()
	drawBtn(hdc, g, gDlgBtns[0])
	drawBtn(hdc, g, gDlgBtns[1])

	// 下拉面板最后画（覆盖在其它控件上）
	if gDlgDrop != 0 {
		ov := dlgDropOverlay(gDlgDrop)
		gpFillRound(g, rect{ov.Left - 2, ov.Top + 4, ov.Right + 2, ov.Bottom + 6}, 10, 0x30000000)
		gpFillRound(g, ov, 10, sk.panel)
		gpDrawRound(g, ov, 10, sk.border)
		items := dlgDropItems(gDlgDrop)
		sel := dlgDropSel(gDlgDrop)
		for i, it := range items {
			ir := rect{ov.Left + 4, ov.Top + 4 + int32(i)*28, ov.Right - 4, ov.Top + 4 + int32(i)*28 + 28}
			if i == gDlgDropHov {
				gpFillRound(g, ir, 6, sk.accentSoft)
			}
			col := sk.text
			if i == sel {
				col = sk.accent
			}
			gpText(hdc, it, rect{ir.Left + 10, ir.Top, ir.Right - 10, ir.Bottom}, fBtn, col, dtSingle|dtVCenter|dtEllipsis|dtNoPrefix)
		}
	}
}

func dlgHit(pt point) string {
	for i := 0; i < 3; i++ {
		tr := trafficRect(i, dlgW)
		if inRect(pt, rect{tr.Left - 2, tr.Top - 2, tr.Right + 2, tr.Bottom + 2}) {
			return fmt.Sprintf("t%d", i)
		}
	}
	for i := range skins {
		dr := skinDotRect(i)
		if inRect(pt, rect{dr.Left - 3, dr.Top - 3, dr.Right + 3, dr.Bottom + 3}) {
			return fmt.Sprintf("s%d", i)
		}
	}
	if gDlgDrop != 0 {
		ov := dlgDropOverlay(gDlgDrop)
		if inRect(pt, ov) {
			return "item"
		}
		return "close-drop"
	}
	if gDlgState == 0 {
		if inRect(pt, dlgEditRc) {
			return "edit"
		}
		if inRect(pt, dlgBrowseRc) {
			return "browse"
		}
		if inRect(pt, dlgPassRc) {
			return "pass"
		}
		for which := 1; which <= 6; which++ {
			if inRect(pt, dlgDropRc[which]) {
				return fmt.Sprintf("d%d", which)
			}
		}
		if inRect(pt, rect{dlgChkRc.Left, dlgChkRc.Top, 300, dlgChkRc.Bottom}) {
			return "check"
		}
	}
	if inRect(pt, gDlgBtns[0].rc) {
		return "cancel"
	}
	if inRect(pt, gDlgBtns[1].rc) && !gDlgBtns[1].disabled {
		return "ok"
	}
	return ""
}

func dlgClose() {
	if gDlgCancel != nil {
		gDlgCancel()
	}
	user32.NewProc("DestroyWindow").Call(gDlgHwnd)
}

func dlgStart() {
	out := dlgEditGet()
	if out == "" {
		gDlgNote = T("dlgNeedName")
		invalidate(gDlgHwnd)
		return
	}
	lower := strings.ToLower(out)
	for _, known := range []string{".tar.gz", ".tar.bz2", ".tar.xz", ".mb", ".7z", ".zip", ".tar", ".wim", ".iso"} {
		if strings.HasSuffix(lower, known) {
			out = out[:len(out)-len(known)]
			break
		}
	}
	out += dlgFmts[gDlgFmt].ext
	gDlgOut = out
	gDlgNote = ""
	gDlgErr = ""
	gDlgState = 1
	gDlgDone.Store(0)
	gDlgTotal.Store(0)
	gDlgStart = time.Now()
	pEnableWindow.Call(gDlgEdit, 0)
	pEnableWindow.Call(gDlgPass, 0)
	ctx, cancel := context.WithCancel(context.Background())
	gDlgCancel = cancel
	gDlgCh = make(chan error, 1)
	fast, forceMax := gDlgLevel == 0, gDlgLevel == 2
	kind := []string{"auto", "text", "media"}[gDlgKind]
	dicts := []int{16, 32, 64, 128, 256}
	thrs := []int{0, 2, 4, 8, 16}
	splits := []int64{0, 10 << 20, 100 << 20, 700000000, 4700000000, 8 << 30}
	src, format := gDlgSrcs, dlgFmts[gDlgFmt].format
	d, t := dicts[gDlgDict], thrs[gDlgThr]
	split := splits[gDlgSplit]
	pass := dlgPassGet()
	gDlgSplitBytes = split
	go func() {
		var e error
		func() {
			defer func() {
				if r := recover(); r != nil {
					e = fmt.Errorf(T("dlgInternalFmt"), r)
				}
			}()
			e = doCompress(ctx, src, out, fast, forceMax, kind, d, t, false, format, pass, split, func(done, total int64) {
				gDlgDone.Store(done)
				gDlgTotal.Store(total)
			})
		}()
		gDlgCh <- e
	}()
	pSetTimer.Call(gDlgHwnd, 1, 200, 0)
	invalidate(gDlgHwnd)
}

func dlgFinish(e error) {
	pKillTimer.Call(gDlgHwnd, 1)
	pEnableWindow.Call(gDlgEdit, 1)
	pEnableWindow.Call(gDlgPass, 1)
	if e != nil {
		if errors.Is(e, context.Canceled) {
			gDlgErr = T("dlgCancelled")
			os.Remove(gDlgOut)
		} else {
			gDlgErr = Tf("dlgFailFmt", e.Error())
		}
		gDlgState = 3
	} else {
		if gDlgSplitBytes > 0 {
			gDlgOut += ".001"
		}
		gDlgState = 2
		if gDlgOpen {
			pShellExecute.Call(0, uintptr(unsafe.Pointer(u16("open"))), uintptr(unsafe.Pointer(u16("explorer.exe"))), uintptr(unsafe.Pointer(u16("/select,"+gDlgOut))), 0, 1)
		}
	}
	invalidate(gDlgHwnd)
}

func dlgOK() {
	switch gDlgState {
	case 0:
		dlgStart()
	case 2:
		pShellExecute.Call(0, uintptr(unsafe.Pointer(u16("open"))), uintptr(unsafe.Pointer(u16("explorer.exe"))), uintptr(unsafe.Pointer(u16("/select,"+gDlgOut))), 0, 1)
	case 3:
		gDlgState = 0
		gDlgErr = ""
		invalidate(gDlgHwnd)
	}
}

func dlgCancel() {
	switch gDlgState {
	case 1:
		if gDlgCancel != nil {
			gDlgCancel()
		}
	default:
		dlgClose()
	}
}

func dlgProc(hwnd uintptr, m uint32, wp, lp uintptr) uintptr {
	switch m {
	case wmCreate:
		gDlgHwnd = hwnd
		gDlgEdit, _, _ = pCreateWindowEx.Call(0, uintptr(unsafe.Pointer(u16("EDIT"))), 0,
			wsChild|wsVisible|esAutoVScroll, 26, 144, 420, 28, hwnd, 2001, 0, 0)
		setFont(gDlgEdit)
		gDlgPass, _, _ = pCreateWindowEx.Call(0, uintptr(unsafe.Pointer(u16("EDIT"))), 0,
			wsChild|wsVisible|esAutoVScroll|esPassword, 294, 338, 240, 28, hwnd, 2002, 0, 0)
		setFont(gDlgPass)
		pSendMessage.Call(gDlgPass, 0x1501, 1, uintptr(unsafe.Pointer(u16(T("dlgPassCue")))))
		if len(gDlgSrcs) == 1 {
			base := filepath.Base(gDlgSrcs[0])
			name := strings.TrimSuffix(base, filepath.Ext(base)) + ".mb"
			if st, err := os.Stat(gDlgSrcs[0]); err == nil && st.IsDir() {
				name = base + ".mb"
			}
			dlgEditSet(filepath.Join(filepath.Dir(gDlgSrcs[0]), name))
		} else {
			dlgEditSet(filepath.Join(commonBase(gDlgSrcs), "archive.mb"))
		}
		dlgLayout()
		return 0

	case wmCtlColorEdit:
		sk := cur()
		if gEditBrush == 0 || gEditBrushCol != sk.panel {
			if gEditBrush != 0 {
				pDeleteObject.Call(gEditBrush)
			}
			gEditBrush, _, _ = pCreateSolidBrush.Call(uintptr(sk.panel))
			gEditBrushCol = sk.panel
		}
		pSetTextColor.Call(wp, uintptr(sk.text))
		pSetBkColor.Call(wp, uintptr(sk.panel))
		return gEditBrush

	case wmEraseBkgnd:
		return 1

	case wmPaint:
		paintBuffered(hwnd, paintDlg)
		return 0

	case wmMouseMove:
		pt := point{int32(int16(lp & 0xFFFF)), int32(int16((lp >> 16) & 0xFFFF))}
		hov := dlgHit(pt)
		sh := -1
		if len(hov) == 2 && hov[0] == 's' {
			sh = int(hov[1] - '0')
		}
		if sh != gSkinHov {
			gSkinHov = sh
			invalidate(hwnd)
		}
		if gDlgDrop != 0 && hov == "item" {
			ov := dlgDropOverlay(gDlgDrop)
			gDlgDropHov = int((pt.Y - ov.Top - 4) / 28)
			n := len(dlgDropItems(gDlgDrop))
			if gDlgDropHov < 0 {
				gDlgDropHov = 0
			}
			if gDlgDropHov >= n {
				gDlgDropHov = n - 1
			}
		}
		if hov != gDlgHov {
			gDlgHov = hov
			invalidate(hwnd)
		} else if gDlgDrop != 0 {
			invalidate(hwnd)
		}
		trackLeave(hwnd)
		return 0

	case wmMouseLeave:
		gDlgHov = ""
		gSkinHov = -1
		invalidate(hwnd)
		return 0

	case wmLButtonDown:
		pt := point{int32(int16(lp & 0xFFFF)), int32(int16((lp >> 16) & 0xFFFF))}
		hov := dlgHit(pt)
		guiLog("dlg click pt=%d,%d hov=%s state=%d drop=%d", pt.X, pt.Y, hov, gDlgState, gDlgDrop)
		var wr rect
		user32.NewProc("GetWindowRect").Call(hwnd, uintptr(unsafe.Pointer(&wr)))
		guiLog("dlg rect=%d,%d,%d,%d", wr.Left, wr.Top, wr.Right, wr.Bottom)
		switch {
		case hov == "t0":
			pShowWindow.Call(hwnd, 6) // SW_MINIMIZE
		case hov == "t2":
			dlgClose()
		case strings.HasPrefix(hov, "s"):
			i := int(hov[1] - '0')
			if i >= 0 && i < len(skins) {
				gSkin = i
				saveSkin()
				applyFrameColor(hwnd)
				invalidate(hwnd)
				invalidate(gHwnd)
				invalidate(gListHwnd)
				invalidate(gTreeHwnd)
			}
		case hov == "item":
			ov := dlgDropOverlay(gDlgDrop)
			i := int((pt.Y - ov.Top - 4) / 28)
			items := dlgDropItems(gDlgDrop)
			if i >= 0 && i < len(items) {
				dlgDropSet(gDlgDrop, i)
				if gDlgDrop == 1 {
					dlgFixExt()
				}
			}
			gDlgDrop = 0
			invalidate(hwnd)
		case hov == "close-drop":
			gDlgDrop = 0
			invalidate(hwnd)
		case hov == "edit":
			pSetFocus.Call(gDlgEdit)
		case hov == "browse":
			dlgBrowseFolder()
		case hov == "pass":
			pSetFocus.Call(gDlgPass)
		case strings.HasPrefix(hov, "d"):
			which := int(hov[1] - '0')
			if gDlgDrop == which {
				gDlgDrop = 0
			} else {
				gDlgDrop = which
				gDlgDropHov = dlgDropSel(which)
				pSetFocus.Call(hwnd)
			}
			invalidate(hwnd)
		case hov == "check":
			gDlgOpen = !gDlgOpen
			invalidate(hwnd)
		case hov == "ok":
			dlgOK()
		case hov == "cancel":
			dlgCancel()
		}
		return 0

	case wmKeyDown:
		switch wp {
		case 0x1B: // ESC
			if gDlgDrop != 0 {
				gDlgDrop = 0
				invalidate(hwnd)
			} else {
				dlgCancel()
			}
		case 0x0D: // Enter
			if gDlgDrop != 0 {
				dlgDropSet(gDlgDrop, gDlgDropHov)
				if gDlgDrop == 1 {
					dlgFixExt()
				}
				gDlgDrop = 0
				invalidate(hwnd)
			} else {
				dlgOK()
			}
		case 0x26: // Up
			if gDlgDrop != 0 && gDlgDropHov > 0 {
				gDlgDropHov--
				invalidate(hwnd)
			}
		case 0x28: // Down
			if gDlgDrop != 0 && gDlgDropHov < len(dlgDropItems(gDlgDrop))-1 {
				gDlgDropHov++
				invalidate(hwnd)
			}
		}
		return 0

	case wmTimer:
		if wp == 1 && gDlgState == 1 {
			select {
			case e := <-gDlgCh:
				dlgFinish(e)
			default:
				invalidate(hwnd)
			}
		}
		return 0

	case wmDestroy:
		gDlgHwnd = 0
		pPostQuitMessage.Call(0)
		return 0

	case 0x0003, 0x0047: // WM_MOVE / WM_WINDOWPOSCHANGED
		var wr rect
		user32.NewProc("GetWindowRect").Call(hwnd, uintptr(unsafe.Pointer(&wr)))
		guiLog("dlg poschg m=%x rect=%d,%d,%d,%d", m, wr.Left, wr.Top, wr.Right, wr.Bottom)
	}
	r, _, _ := pDefWindowProc.Call(hwnd, uintptr(m), wp, lp)
	return r
}

func openCompressDialog(paths []string) {
	gDlgSrcs = paths
	pCoInitializeEx.Call(0, 2) // SHBrowseForFolder 需要 COM
	hInst, _, _ := pGetModuleHandle.Call(0)
	if !gDlgClassDone {
		cls := u16("MirboxAdd")
		var wc wndClassEx
		wc.Size = uint32(unsafe.Sizeof(wc))
		wc.WndProc = syscall.NewCallback(dlgProc)
		wc.Instance = hInst
		wc.Cursor, _, _ = pLoadCursor.Call(0, idcArrow)
		wc.ClassName = cls
		pRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc)))
		gDlgClassDone = true
	}
	var work rect
	pSysParamsInfo.Call(48, 0, uintptr(unsafe.Pointer(&work)), 0)
	x := work.Left + (work.Right-work.Left-dlgW)/2
	y := work.Top + (work.Bottom-work.Top-dlgH)/2
	hwnd, _, _ := pCreateWindowEx.Call(0, uintptr(unsafe.Pointer(u16("MirboxAdd"))), uintptr(unsafe.Pointer(u16(T("dlgTitle")))),
		wsPopup|wsVisible, uintptr(x), uintptr(y), dlgW, dlgH, 0, 0, hInst, 0)
	if hwnd == 0 {
		return
	}
	round := int32(2)
	pDwmSetAttr.Call(hwnd, 33, uintptr(unsafe.Pointer(&round)), 4)
	applyFrameColor(hwnd)
	pShowWindow.Call(hwnd, swShow)
	pUpdateWindow.Call(hwnd)
	pSetFocus.Call(gDlgEdit)
}