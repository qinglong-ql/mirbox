package main

// 右键压缩的进度小窗：与主窗口同款自绘皮肤（标题栏皮肤点/红绿黄点、源文件卡、
// 圆角进度条、圆角按钮），读 ui.json 实时跟随主题；取消会删半成品，完成后可打开文件夹。

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

const (
	pwW = 480
	pwH = 240
)

var (
	pwHwnd              uintptr
	pwOut               string
	pwName              string
	pwMeta              string
	pwSrcSize           int64
	pwDstSize           int64
	pwStart             time.Time
	pwCancelFn          context.CancelFunc
	pwDone, pwTotal     atomic.Int64
	pwMu                sync.Mutex
	pwFinished          bool
	pwCanceled          bool
	pwFinalized         bool
	pwErr               error
	pwHov               string
	pwExtract           bool
	pwCreated           bool
	pwMultiN            int
	pwIdx               atomic.Int64
	pwSrcRc             = rect{24, 60, pwW - 24, 112}
	pwBarRc             = rect{24, 130, pwW - 24, 140}
	pwStatRc            = rect{24, 150, pwW - 24, 172}
	pwBtnOpen           = vButton{id: 2, rc: rect{pwW - 144 - 110, 188, pwW - 144, 220}}
	pwBtnCancel         = vButton{id: 1, rc: rect{pwW - 120, 188, pwW - 24, 220}, primary: true}
)

func pwState() (fin, canceled bool, err error) {
	pwMu.Lock()
	defer pwMu.Unlock()
	return pwFinished, pwCanceled, pwErr
}

func pwHuman(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.2f GB", float64(n)/float64(int64(1)<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/float64(int64(1)<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/float64(int64(1)<<10))
	}
	return fmt.Sprintf("%d B", n)
}

func pwElapsed() string {
	s := int(time.Since(pwStart).Seconds())
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

func pwCloseOrCancel() {
	fin, _, _ := pwState()
	if fin {
		pDestroyWindow.Call(pwHwnd)
		return
	}
	pwMu.Lock()
	pwCanceled = true
	pwMu.Unlock()
	if pwCancelFn != nil {
		pwCancelFn()
	}
	invalidate(pwHwnd)
}

func pwFinish() {
	fin, canceled, err := pwState()
	if !fin || pwFinalized {
		return
	}
	pwFinalized = true
	if canceled {
		if pwExtract {
			if pwCreated {
				os.RemoveAll(pwOut)
			}
		} else {
			os.Remove(pwOut)
		}
		pDestroyWindow.Call(pwHwnd)
		return
	}
	if err == nil {
		if st, e := os.Stat(pwOut); e == nil {
			pwDstSize = st.Size()
		}
	}
	kDone, kFail := "progDoneTitle", "progFailTitle"
	if pwExtract {
		kDone, kFail = "extDoneTitle", "extFailTitle"
	}
	cap := T(kDone)
	if err != nil {
		cap = T(kFail)
	}
	pSetWindowText.Call(pwHwnd, uintptr(unsafe.Pointer(u16(cap))))
	invalidate(pwHwnd)
}

func paintPw(hdc, g uintptr, rc rect) {
	sk := cur()
	w := rc.Right
	gpFillRect(g, rc, sk.bg)
	gpFillRect(g, rect{0, 0, w, tbH}, sk.title)
	gpFillRect(g, rect{0, tbH - 1, w, tbH}, sk.border)
	th := -1
	if len(pwHov) == 2 && pwHov[0] == 't' {
		th = int(pwHov[1] - '0')
	}
	paintTraffic(hdc, g, w, th, false)
	fin, canceled, err := pwState()
	kTitle, kDone, kFail := "progTitle", "progDoneTitle", "progFailTitle"
	if pwExtract {
		kTitle, kDone, kFail = "extTitle", "extDoneTitle", "extFailTitle"
	}
	title := T(kTitle)
	if fin {
		if err != nil {
			title = T(kFail)
		} else {
			title = T(kDone)
		}
	}
	gpText(hdc, title, rect{96, 0, w - 96, tbH}, fTitle, sk.text2, dtCenter|dtVCenter|dtSingle|dtNoPrefix)
	paintSkinDots(hdc, g)

	gpFillRound(g, pwSrcRc, 10, sk.panel)
	gpDrawRound(g, pwSrcRc, 10, sk.border)
	badge := rect{pwSrcRc.Left + 14, pwSrcRc.Top + 16, pwSrcRc.Left + 46, pwSrcRc.Top + 36}
	gpFillRound(g, badge, 6, sk.accentSoft)
	gpText(hdc, T("dlgSrcBadge"), badge, fBadge, sk.accent, dtCenter|dtVCenter|dtSingle|dtNoPrefix)
	gpText(hdc, pwName, rect{badge.Right + 10, pwSrcRc.Top + 8, pwSrcRc.Right - 14, pwSrcRc.Top + 28}, fChipName, sk.text, dtSingle|dtVCenter|dtEllipsis|dtNoPrefix)
	gpText(hdc, pwMeta, rect{badge.Right + 10, pwSrcRc.Top + 26, pwSrcRc.Right - 14, pwSrcRc.Bottom - 8}, fChipMeta, sk.text3, dtSingle|dtVCenter|dtEllipsis|dtNoPrefix)

	gpFillRound(g, pwBarRc, 5, sk.panel)
	gpDrawRound(g, pwBarRc, 5, sk.border)
	bw := pwBarRc.Right - pwBarRc.Left
	switch {
	case fin && err == nil && !canceled:
		gpFillRound(g, pwBarRc, 5, sk.accent)
	case !fin:
		done, total := pwDone.Load(), pwTotal.Load()
		if total > 0 && done > 0 {
			fw := int32(float64(bw) * float64(done) / float64(total))
			if fw > 4 {
				gpFillRound(g, rect{pwBarRc.Left, pwBarRc.Top, pwBarRc.Left + fw, pwBarRc.Bottom}, 5, sk.accent)
			}
		} else {
			off := int32(time.Since(pwStart).Milliseconds()/8)%(bw+80) - 80
			l, r := pwBarRc.Left+off, pwBarRc.Left+off+80
			if l < pwBarRc.Left {
				l = pwBarRc.Left
			}
			if r > pwBarRc.Right {
				r = pwBarRc.Right
			}
			if r > l {
				gpFillRound(g, rect{l, pwBarRc.Top, r, pwBarRc.Bottom}, 5, sk.accent)
			}
		}
	}

	flags := uintptr(dtSingle | dtVCenter | dtEllipsis | dtNoPrefix)
	switch {
	case fin && err != nil:
		gpText(hdc, err.Error(), pwStatRc, fStatus, 0xC0392B, flags)
	case fin && pwExtract:
		gpText(hdc, fmt.Sprintf(T("extDoneFmt"), pwHuman(pwSrcSize), pwElapsed()), pwStatRc, fStatus, sk.accent, flags)
	case fin:
		pct := 0.0
		if pwSrcSize > 0 {
			pct = float64(pwDstSize) / float64(pwSrcSize) * 100
		}
		gpText(hdc, fmt.Sprintf(T("progDoneFmt"), pwHuman(pwSrcSize), pwHuman(pwDstSize), pct), pwStatRc, fStatus, sk.accent, flags)
	case canceled:
		gpText(hdc, T("progCancelling"), pwStatRc, fStatus, sk.text2, flags)
	default:
		done, total := pwDone.Load(), pwTotal.Load()
		switch {
		case pwExtract && pwMultiN > 1:
			gpText(hdc, fmt.Sprintf(T("extRunMulti"), pwIdx.Load(), pwMultiN, pwElapsed()), pwStatRc, fStatus, sk.text2, flags)
		case total > 0:
			gpText(hdc, fmt.Sprintf(T("progRunFmt"), done*100/total, pwElapsed(), pwHuman(pwSrcSize)), pwStatRc, fStatus, sk.text2, flags)
		case pwExtract:
			gpText(hdc, fmt.Sprintf(T("extRunIndet"), pwElapsed(), pwHuman(pwSrcSize)), pwStatRc, fStatus, sk.text2, flags)
		default:
			gpText(hdc, fmt.Sprintf(T("progRunIndet"), pwElapsed(), pwHuman(pwSrcSize)), pwStatRc, fStatus, sk.text2, flags)
		}
	}

	pwBtnOpen.label = T("progOpen")
	pwBtnCancel.label = T("progCancel")
	if fin {
		pwBtnCancel.label = T("progClose")
	}
	pwBtnCancel.disabled = canceled && !fin
	pwBtnOpen.disabled = !(fin && err == nil && !canceled)
	pwBtnOpen.hover = pwHov == "open" && !pwBtnOpen.disabled
	pwBtnCancel.hover = pwHov == "cancel" && !pwBtnCancel.disabled
	drawBtn(hdc, g, pwBtnOpen)
	drawBtn(hdc, g, pwBtnCancel)
}

func pwHit(pt point) string {
	for i := 0; i < 3; i++ {
		tr := trafficRect(i, pwW)
		if inRect(pt, rect{tr.Left - 2, tr.Top - 2, tr.Right + 2, tr.Bottom + 2}) {
			return fmt.Sprintf("t%d", i)
		}
	}
	for i := range skins {
		dr := skinDotRect(i)
		if inRect(pt, rect{dr.Left - 2, dr.Top - 2, dr.Right + 2, dr.Bottom + 2}) {
			return fmt.Sprintf("s%d", i)
		}
	}
	if inRect(pt, pwBtnOpen.rc) {
		return "open"
	}
	if inRect(pt, pwBtnCancel.rc) {
		return "cancel"
	}
	return ""
}

func pwProc(hwnd uintptr, m uint32, wp, lp uintptr) uintptr {
	switch m {
	case wmEraseBkgnd:
		return 1
	case wmPaint:
		paintBuffered(hwnd, paintPw)
		return 0
	case wmMouseMove:
		pt := point{int32(int16(lp & 0xFFFF)), int32(int16((lp >> 16) & 0xFFFF))}
		hov := pwHit(pt)
		sh := -1
		if len(hov) == 2 && hov[0] == 's' {
			sh = int(hov[1] - '0')
		}
		if sh != gSkinHov {
			gSkinHov = sh
			invalidate(hwnd)
		}
		if hov != pwHov {
			pwHov = hov
			invalidate(hwnd)
		}
		trackLeave(hwnd)
		return 0
	case wmMouseLeave:
		pwHov = ""
		gSkinHov = -1
		invalidate(hwnd)
		return 0
	case wmLButtonDown:
		pt := point{int32(int16(lp & 0xFFFF)), int32(int16((lp >> 16) & 0xFFFF))}
		hov := pwHit(pt)
		switch {
		case hov == "t0":
			pShowWindow.Call(hwnd, 6) // SW_MINIMIZE
		case hov == "t2":
			pwCloseOrCancel()
		case strings.HasPrefix(hov, "s"):
			i := int(hov[1] - '0')
			if i >= 0 && i < len(skins) {
				gSkin = i
				saveSkin()
				applyFrameColor(hwnd)
				invalidate(hwnd)
			}
		case hov == "open":
			fin, canceled, err := pwState()
			if fin && err == nil && !canceled {
				if pwExtract {
					exec.Command("explorer.exe", pwOut).Start()
				} else {
					exec.Command("explorer.exe", "/select,"+pwOut).Start()
				}
				pDestroyWindow.Call(hwnd)
			}
		case hov == "cancel":
			pwCloseOrCancel()
		}
		return 0
	case wmKeyDown:
		switch wp {
		case 0x1B, 0x0D: // ESC / Enter = 取消或关闭
			pwCloseOrCancel()
		}
		return 0
	case wmTimer:
		if wp == 1 {
			if reloadSkinIfChanged() {
				applyFrameColor(hwnd)
				invalidate(hwnd)
			}
			fin, _, _ := pwState()
			if fin {
				pwFinish()
			} else {
				invalidate(hwnd)
			}
		}
		return 0
	case 0x10: // WM_CLOSE
		pwCloseOrCancel()
		return 0
	case wmDestroy:
		pKillTimer.Call(hwnd, 1)
		pPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := pDefWindowProc.Call(hwnd, uintptr(m), wp, lp)
	return r
}

func runCompressUI(paths []string, out string, fast, forceMax bool, kind string, dictMB, threads int, format string) {
	runtime.LockOSThread()
	if len(paths) == 0 {
		return
	}
	loadSkin()
	gpInit()
	createFonts()
	out = resolveOut(paths, commonBase(paths), out, format)
	pwOut = out
	for _, p := range paths {
		pwSrcSize += pathSize(p)
	}
	pwName = filepath.Base(paths[0])
	pwMeta = pwHuman(pwSrcSize) + " · " + paths[0]
	if len(paths) > 1 {
		pwName = fmt.Sprintf(T("dlgMultiN"), len(paths))
		pwMeta = pwName + " · " + pwHuman(pwSrcSize)
	}
	pwStart = time.Now()

	pwShow(T("progTitle"))
	if pwHwnd == 0 {
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	pwCancelFn = cancel
	go func() {
		err := doCompress(ctx, paths, out, fast, forceMax, kind, dictMB, threads, false, format, "", 0, func(d, t int64) {
			pwDone.Store(d)
			pwTotal.Store(t)
		})
		pwMu.Lock()
		pwErr = err
		pwFinished = true
		pwMu.Unlock()
	}()
	messageLoop()
}

// pwShow 创建并显示进度小窗（压缩/解压共用），100ms 心跳负责进度刷新与主题跟随
func pwShow(title string) {
	hInst, _, _ := pGetModuleHandle.Call(0)
	gAppIcon, _, _ = pLoadIcon.Call(hInst, 1)
	var wc wndClassEx
	wc.Size = uint32(unsafe.Sizeof(wc))
	wc.WndProc = syscall.NewCallback(pwProc)
	wc.Instance = hInst
	wc.Icon = gAppIcon
	wc.Cursor, _, _ = pLoadCursor.Call(0, idcArrow)
	wc.ClassName = u16("MirboxProg")
	pRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc)))

	var work rect
	pSysParamsInfo.Call(48, 0, uintptr(unsafe.Pointer(&work)), 0)
	x := work.Left + (work.Right-work.Left-pwW)/2
	y := work.Top + (work.Bottom-work.Top-pwH)/2
	pwHwnd, _, _ = pCreateWindowEx.Call(0, uintptr(unsafe.Pointer(u16("MirboxProg"))), uintptr(unsafe.Pointer(u16(title))),
		wsPopup|wsVisible, uintptr(x), uintptr(y), pwW, pwH, 0, 0, hInst, 0)
	if pwHwnd == 0 {
		return
	}
	round := int32(2)
	pDwmSetAttr.Call(pwHwnd, 33, uintptr(unsafe.Pointer(&round)), 4)
	applyFrameColor(pwHwnd)
	pShowWindow.Call(pwHwnd, swShow)
	pUpdateWindow.Call(pwHwnd)
	pSetTimer.Call(pwHwnd, 1, 100, 0)
}

func runExtractUI(paths []string, all bool) {
	runtime.LockOSThread()
	if len(paths) == 0 {
		return
	}
	loadSkin()
	gpInit()
	createFonts()
	pwExtract = true
	dst := ""
	if all {
		dst = uniqueDir(filepath.Dir(paths[0]), "批量解压")
	} else {
		dst = filepath.Join(filepath.Dir(paths[0]), archiveSubName(filepath.Base(paths[0])))
	}
	_, e := os.Stat(dst)
	pwCreated = os.IsNotExist(e)
	pwOut = dst
	for _, p := range paths {
		pwSrcSize += pathSize(p)
	}
	pwName = filepath.Base(paths[0])
	pwMeta = pwHuman(pwSrcSize) + " · " + dst
	if len(paths) > 1 {
		pwName = fmt.Sprintf(T("dlgMultiN"), len(paths))
		pwMeta = pwName + " · " + pwHuman(pwSrcSize)
		pwMultiN = len(paths)
	}
	pwStart = time.Now()

	pwShow(T("extTitle"))
	if pwHwnd == 0 {
		return
	}
	if err := os.MkdirAll(dst, 0755); err != nil {
		pwMu.Lock()
		pwErr = err
		pwFinished = true
		pwMu.Unlock()
		messageLoop()
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	pwCancelFn = cancel
	go func() {
		var err error
		if pwMultiN > 1 {
			for i, p := range paths {
				pwIdx.Store(int64(i + 1))
				sub := uniqueDir(dst, archiveSubName(filepath.Base(p)))
				if e := os.MkdirAll(sub, 0755); e != nil {
					err = e
					break
				}
				if e := extractTo(ctx, p, sub, nil); e != nil {
					err = fmt.Errorf("%s: %v", filepath.Base(p), e)
					break
				}
			}
		} else {
			err = extractTo(ctx, paths[0], dst, func(d, t int64) {
				pwDone.Store(d)
				pwTotal.Store(t)
			})
		}
		pwMu.Lock()
		pwErr = err
		pwFinished = true
		pwMu.Unlock()
	}()
	messageLoop()
}