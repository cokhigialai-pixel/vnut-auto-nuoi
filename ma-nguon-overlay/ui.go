//go:build windows

package main

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"math"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

// Toàn bộ cửa sổ riêng của app (cửa sổ nhận phím tắt, khung trên game, thông báo, màn chờ, khay)
// đều được tạo và vẽ trên một luồng duy nhất. Các goroutine khác chỉ đổi trạng thái rồi để
// bộ hẹn giờ của luồng này vẽ lại.

var (
	hInst     uintptr
	hostWnd   uintptr
	ovWnd     uintptr
	popWnd    uintptr
	webTabWnd uintptr // 9/12: ô thứ 5 "your-server.example.com" trên hàng tab của bảng TAB game
	vbarWnd   uintptr // 9/12: thanh nút dưới bảng TAB game (cạnh nút Back): Bảng điều khiển / Nhật ký… của TỰ ĐỘNG NUÔI
	splashWnd uintptr
	appIcon   uintptr
	appIconSm uintptr
	uiReady   = make(chan struct{})
)

const (
	tmrMain  = 1
	tmrAnim  = 2
	tmrSlide = 3
	hkF4     = 1
	hkTab    = 2
	hkF3     = 3 // z111: bảng xổ số
	wmTray   = WM_APP + 1
	wmWake   = WM_APP + 2
)

func isOwnWindow(h uintptr) bool {
	if h == 0 {
		return false
	}
	for _, w := range kpWnds {
		if h == w {
			return true
		}
	}
	// 11/12: + khung IslePilot (Ngoại hình / ô 3D) và cửa sổ đăng nhập — bấm vào đó không phải "dùng app khác" (trước đây app tự nhường chỗ rồi bị đóng)
	return h == hostWnd || h == ovWnd || h == popWnd || h == splashWnd || h == aiLblWnd || h == aiFigWnd || h == aiCoverWnd || (skWnd != 0 && h == skWnd) || (sk2Wnd != 0 && h == sk2Wnd) || (lgWnd != 0 && h == lgWnd)
}

func wake() {
	if hostWnd != 0 {
		pPostMessageW.Call(hostWnd, wmWake, 0, 0)
	}
}

func uiThread() {
	runtime.LockOSThread()
	hInst, _, _ = pGetModuleHandleW.Call(0)
	appIcon, _, _ = pLoadImageW.Call(hInst, 1, 1, 48, 48, 0)
	appIconSm, _, _ = pLoadImageW.Call(hInst, 1, 1, 16, 16, 0)
	cursor, _, _ := pLoadCursorW.Call(0, 32512)

	reg := func(name string, proc uintptr) {
		wc := WNDCLASSEX{Size: uint32(unsafe.Sizeof(WNDCLASSEX{})), WndProc: proc, Instance: hInst, Cursor: cursor,
			ClassName: u16(name), Icon: appIcon, IconSm: appIconSm}
		pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	}
	reg("VNUTHost", syscall.NewCallback(hostProc))
	reg("VNUTOverlay", syscall.NewCallback(paintProc))
	reg("VNUTPopup", syscall.NewCallback(paintProc))
	reg("VNUTSplash", syscall.NewCallback(paintProc))

	hostWnd, _, _ = pCreateWindowExW.Call(0, uintptr(unsafe.Pointer(u16("VNUTHost"))), uintptr(unsafe.Pointer(u16("VNUT Host"))),
		0, 0, 0, 0, 0, 0, 0, hInst, 0)
	exs := uintptr(WS_EX_TOPMOST | WS_EX_TOOLWINDOW | WS_EX_LAYERED | WS_EX_NOACTIVATE)
	ovWnd, _, _ = pCreateWindowExW.Call(exs|WS_EX_TRANSPARENT, uintptr(unsafe.Pointer(u16("VNUTOverlay"))), uintptr(unsafe.Pointer(u16("VNUT Overlay"))),
		WS_POPUP, 0, 0, 10, 10, 0, 0, hInst, 0)
	popWnd, _, _ = pCreateWindowExW.Call(exs, uintptr(unsafe.Pointer(u16("VNUTPopup"))), uintptr(unsafe.Pointer(u16("VNUT Popup"))),
		WS_POPUP, 0, 0, 10, 10, 0, 0, hInst, 0)
	webTabWnd, _, _ = pCreateWindowExW.Call(uintptr(WS_EX_TOPMOST|WS_EX_TOOLWINDOW|WS_EX_NOACTIVATE|WS_EX_LAYERED), uintptr(unsafe.Pointer(u16("VNUTPopup"))), uintptr(unsafe.Pointer(u16("VNUT Web Tab"))),
		WS_POPUP, 0, 0, 10, 10, 0, 0, hInst, 0)
	vbarWnd, _, _ = pCreateWindowExW.Call(uintptr(WS_EX_TOPMOST|WS_EX_TOOLWINDOW|WS_EX_NOACTIVATE|WS_EX_LAYERED), uintptr(unsafe.Pointer(u16("VNUTPopup"))), uintptr(unsafe.Pointer(u16("VNUT Tab Bar"))),
		WS_POPUP, 0, 0, 10, 10, 0, 0, hInst, 0)
	kpInit(exs)
	aiLabelInit() // 7/12: nhãn F4 · TRỢ LÝ AI góc màn hình game
	xsInit()      // z111: nhãn quảng cáo xổ số + popup kết quả
	rsInit(exs | WS_EX_TRANSPARENT) // 13/12: popup đếm ngược khởi động lại máy chủ (mép phải)
	miInit()
	vhInit()      // 9/12: 2 ô LOA + MIC của voice chat cạnh cụm ô lục giác của game
	mmInit()      // 10/12: bản đồ tròn góc trên trái màn hình game (phím M)
	hpInit()      // 10/12: pop-up sát thương (combat-log IslePilot)
	hsInit()
	ksInit()      // 10/12 (z14): bảng chỉ số khủng long gắn vào các ô của game (góc dưới bên phải)
	splashWnd, _, _ = pCreateWindowExW.Call(WS_EX_TOOLWINDOW|WS_EX_LAYERED|WS_EX_TOPMOST, uintptr(unsafe.Pointer(u16("VNUTSplash"))), uintptr(unsafe.Pointer(u16(appName))),
		WS_POPUP, 0, 0, 10, 10, 0, 0, hInst, 0)
	for _, w := range []uintptr{splashWnd} { // khung đáy màn hình dùng UpdateLayeredWindow (hud.go)
		pSetLayeredWindowAttributes.Call(w, 0, 245, 2) // LWA_ALPHA
	}
	go keyHookThread()
	// biết ngay khi người chơi chuyển cửa sổ (Alt+Tab, Taskbar...) thay vì chờ lần kiểm tra định kỳ
	pSetWinEventHook.Call(3, 3, 0, syscall.NewCallback(func(hook, ev, hwnd, idObj, idChild, thr, tm uintptr) uintptr {
		if hwnd != 0 && int32(idObj) == 0 {
			tabFgCheck(hwnd)
		}
		return 0
	}), 0, 0, 0) // EVENT_SYSTEM_FOREGROUND, WINEVENT_OUTOFCONTEXT
	pSetTimer.Call(hostWnd, tmrMain, 150, 0)
	pSetTimer.Call(hostWnd, tmrAnim, 80, 0)
	close(uiReady)
	splashShowNow()

	var msg MSG
	for {
		r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

/* ---------- Cửa sổ ẩn: phím tắt, hẹn giờ, khay ---------- */

var (
	hkF4On, hkTabOn bool
	hkF2On          bool // 13/12
	hkF3On          bool
	frameTick       int
)

func hostProc(h, m, wp, lp uintptr) uintptr {
	switch m {
	case WM_TIMER:
		if wp == tmrMain {
			mainTick()
		} else if wp == tmrAnim {
			animTick()
		} else if wp == tmrSlide {
			bottomPlace()
		} else if wp == tmrKill {
			killStep()
		}
		return 0
	case 0x00FF: // WM_INPUT: chuột thô cho mũi tên bản đồ tròn
		mmRaw(lp)
		r, _, _ := pDefWindowProcW.Call(h, m, wp, lp)
		return r
	case WM_HOTKEY:
		switch wp {
		case hkF4:
			go f4Ai()
		case hkF2: // 13/12: chủ server thử popup bên phải
			go f2Test()
		case hkF2All: // z192: Ctrl+F2 — chủ server xem tất cả popup mép phải cùng lúc
			go f2ShowAll()
		case hkF3:
			go f3Xs()
		case hkAskY: // z220: bảng hỏi THẺ LỚN 88%
			go ask88Answer(true)
		case hkAskN:
			go ask88Answer(false)
		case hkTab:
			go tabPress()
		}
		return 0
	case wmTray:
		switch lp & 0xffff {
		case WM_LBUTTONUP, 0x0405: // NIN_BALLOONUSERCLICK
			go trayOpenApp()
		case WM_RBUTTONUP: // chuột phải: menu Mở app / Thoát (nút ✕ ở thanh bên đã bỏ từ 7.2.8)
			trayMenu(h)
		}
		return 0
	case wmWake:
		mainTick()
		return 0
	case uintptr(wmRun):
		drainUI()
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(h, m, wp, lp)
	return r
}

// syncHotkeys: F4/TAB chỉ chiếm phím khi đang ở trong game (hoặc khi app đang nổi / đang mở bảng),
// ở app khác phím vẫn hoạt động bình thường.
func syncHotkeys() {
	fg := foreground()
	inGame := fg != 0 && isGameProcess(windowPID(fg))
	app := findAppWindow()
	// 7.9.118: F4 = mở thẳng bảng MÁY CHỦ — chỉ máy chủ server (có khoá chủ), chỉ khi đang ở trong game / trong app
	wantF4 := inGame || ((tabIsOn() || aiOnly.Load() || xsOnly.Load()) && fg != 0 && (fg == app || isOwnWindow(fg))) // 7/12: F4 = Trợ lý AI cho mọi người
	// z111: F3 = bảng xổ số — chỉ giữ phím khi đang chơi trong server VNUT (server khác: phím về game), hoặc khi bảng đang mở
	wantF3 := (inGame && srvInWorld() && !srvLocked() && isRevealed()) || (xsOnly.Load() && fg != 0 && (fg == app || isOwnWindow(fg)))
	// TAB được chặn bằng hook bàn phím (game không nhận được phím TAB) → không đăng ký hotkey.
	wantTab := keyHook == 0 && (inGame || (tabIsOn() && fg != 0 && (fg == app || isOwnWindow(fg))))
	hookGame.Store(inGame)
	if inGame {
		gameHWND.Store(uint64(fg))
		gamePID.Store(windowPID(fg))
	}
	hookApp.Store((tabIsOn() || aiOnly.Load() || xsOnly.Load()) && fg != 0 && (fg == app || isOwnWindow(fg))) // 7/12: khung chat riêng (F4) cũng nhận PrintScreen / ESC
	_ = app
	if wantF4 != hkF4On {
		if wantF4 {
			r, _, err := pRegisterHotKey.Call(hostWnd, hkF4, MOD_NOREPEAT, VK_F4)
			if r == 0 {
				logf("F4 hotkey not registered (đang bị app khác dùng?): %v", err)
			} else {
				hkF4On = true
			}
		} else {
			pUnregisterHotKey.Call(hostWnd, hkF4)
			hkF4On = false
		}
	}
	ask88Hotkeys(inGame) // z220
	if wantF3 != hkF3On {
		if wantF3 {
			r, _, err := pRegisterHotKey.Call(hostWnd, hkF3, MOD_NOREPEAT, 0x72) // VK_F3
			if r == 0 {
				logf("F3 hotkey not registered (đang bị app khác dùng?): %v", err)
			} else {
				hkF3On = true
			}
		} else {
			pUnregisterHotKey.Call(hostWnd, hkF3)
			hkF3On = false
		}
	}
	// 13/12: F2 = chủ server thử popup bên phải — chỉ giữ phím khi tài khoản đang chơi là chủ server và đang ở trong server VNUT
	wantF2 := inGame && srvInWorld() && !srvLocked() && ownerPlaying()
	if wantF2 != hkF2On {
		if wantF2 {
			if r, _, err := pRegisterHotKey.Call(hostWnd, hkF2, MOD_NOREPEAT, 0x71); r == 0 { // VK_F2
				logf("F2 hotkey not registered (đang bị app khác dùng?): %v", err)
			} else {
				hkF2On = true
				logf("F2: chủ server — bấm F2 trong game để thử popup bên phải")
			}
			if r, _, err := pRegisterHotKey.Call(hostWnd, hkF2All, MOD_NOREPEAT|0x0002, 0x71); r == 0 { // z192: Ctrl+F2 = hiện tất cả popup mép phải
				logf("Ctrl+F2 hotkey not registered: %v", err)
			}
		} else {
			pUnregisterHotKey.Call(hostWnd, hkF2)
			pUnregisterHotKey.Call(hostWnd, hkF2All)
			hkF2On = false
		}
	}
	if wantTab != hkTabOn {
		if wantTab {
			r, _, err := pRegisterHotKey.Call(hostWnd, hkTab, MOD_NOREPEAT, VK_TAB)
			if r == 0 {
				logf("TAB hotkey not registered: %v", err)
			} else {
				hkTabOn = true
			}
		} else {
			pUnregisterHotKey.Call(hostWnd, hkTab)
			hkTabOn = false
		}
	}
}

func mainTick() {
	syncHotkeys()
	killTick()
	hookWatch()
	checkAppOverlay()
	checkTab()
	frameTick++
	if frameTick%4 == 0 && isRevealed() && !tabIsOn() {
		watchFrame()
	}
	introTick() // z250
	bottomPlace()
}

func animTick() {
	if splashOn() {
		pInvalidateRect.Call(splashWnd, 0, 0)
	}
}

/* ---------- Vẽ ---------- */

func paintProc(h, m, wp, lp uintptr) uintptr {
	switch m {
	case WM_PAINT:
		var ps PAINTSTRUCT
		dc, _, _ := pBeginPaint.Call(h, uintptr(unsafe.Pointer(&ps)))
		var cr RECT
		pGetClientRect.Call(h, uintptr(unsafe.Pointer(&cr)))
		mdc, _, _ := pCreateCompatibleDC.Call(dc)
		bmp, _, _ := pCreateCompatibleBitmap.Call(dc, uintptr(cr.W()), uintptr(cr.H()))
		old, _, _ := pSelectObject.Call(mdc, bmp)
		pSetBkMode.Call(mdc, 1) // TRANSPARENT
		switch h {
		case ovWnd:
			ovPaint(mdc, cr)
		case popWnd:
			popPaint(mdc, cr)
		case splashWnd:
			splashPaint(mdc, cr)
		case webTabWnd:
			webTabPaint(mdc, cr)
		}
		pBitBlt.Call(dc, 0, 0, uintptr(cr.W()), uintptr(cr.H()), mdc, 0, 0, 0x00CC0020)
		pSelectObject.Call(mdc, old)
		pDeleteObject.Call(bmp)
		pDeleteDC.Call(mdc)
		pEndPaint.Call(h, uintptr(unsafe.Pointer(&ps)))
		return 0
	case WM_ERASEBKGND:
		return 1
	case WM_MOUSEACTIVATE:
		return 3 // MA_NOACTIVATE
	case 0x0200, 0x02A3: // WM_MOUSEMOVE / WM_MOUSELEAVE — 9/12: nút thanh dưới sáng lên khi rê chuột (như nút Back của game)
		if h == vbarWnd {
			vbarMouse(int32(int16(lp&0xffff)), m == 0x02A3)
			return 0
		}
	case WM_LBUTTONUP:
		if h == popWnd {
			popDismiss()
		}
		if h == webTabWnd {
			go webTabClick()
		}
		if h == vbarWnd {
			go vbarClick(int32(int16(lp & 0xffff)))
		}
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(h, m, wp, lp)
	return r
}

type fontKey struct {
	size   int32
	weight int
	face   string
}

var fonts = map[fontKey]uintptr{}

func font(size int32, weight int) uintptr { return fontFace(size, weight, "Bahnschrift") }

var fontsMu sync.Mutex

func fontFace(size int32, weight int, face string) uintptr {
	fontsMu.Lock()
	defer fontsMu.Unlock()
	k := fontKey{size, weight, face}
	if f, ok := fonts[k]; ok {
		return f
	}
	f, _, _ := pCreateFontW.Call(uintptr(-int32(size)), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 4, 0, uintptr(unsafe.Pointer(u16(face))))
	fonts[k] = f
	return f
}

func fillRect(dc uintptr, r RECT, c uintptr) {
	b, _, _ := pCreateSolidBrush.Call(c)
	pFillRect.Call(dc, uintptr(unsafe.Pointer(&r)), b)
	pDeleteObject.Call(b)
}

var hudPen = 1

func roundBox(dc uintptr, r RECT, rad int32, fill, border uintptr) {
	rad = 0 // 8/12: chủ app muốn MỌI khung góc vuông
	b, _, _ := pCreateSolidBrush.Call(fill)
	p, _, _ := pCreatePen.Call(0, uintptr(hudPen), border)
	ob, _, _ := pSelectObject.Call(dc, b)
	op, _, _ := pSelectObject.Call(dc, p)
	pRoundRect.Call(dc, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right), uintptr(r.Bottom), uintptr(rad), uintptr(rad))
	pSelectObject.Call(dc, ob)
	pSelectObject.Call(dc, op)
	pDeleteObject.Call(b)
	pDeleteObject.Call(p)
}

func circle(dc uintptr, cx, cy, rad int32, fill uintptr) {
	b, _, _ := pCreateSolidBrush.Call(fill)
	p, _, _ := pCreatePen.Call(0, 1, fill)
	ob, _, _ := pSelectObject.Call(dc, b)
	op, _, _ := pSelectObject.Call(dc, p)
	pEllipse.Call(dc, uintptr(cx-rad), uintptr(cy-rad), uintptr(cx+rad), uintptr(cy+rad))
	pSelectObject.Call(dc, ob)
	pSelectObject.Call(dc, op)
	pDeleteObject.Call(b)
	pDeleteObject.Call(p)
}

const (
	DT_LEFT         = 0x0
	DT_CENTER       = 0x1
	DT_RIGHT        = 0x2
	DT_VCENTER      = 0x4
	DT_WORDBREAK    = 0x10
	DT_SINGLELINE   = 0x20
	DT_NOPREFIX     = 0x800
	DT_CALCRECT     = 0x400
	DT_END_ELLIPSIS = 0x8000
)

func drawText(dc uintptr, s string, r RECT, f uintptr, color uintptr, flags uintptr) RECT {
	if s == "" {
		return RECT{r.Left, r.Top, r.Left, r.Top}
	}
	pSelectObject.Call(dc, f)
	pSetTextColor.Call(dc, color)
	w, _ := syscall.UTF16FromString(s)
	pDrawTextW.Call(dc, uintptr(unsafe.Pointer(&w[0])), uintptr(len(w)-1), uintptr(unsafe.Pointer(&r)), flags|DT_NOPREFIX)
	return r
}

func measure(dc uintptr, s string, width int32, f uintptr) int32 {
	if s == "" {
		return 0
	}
	r := RECT{0, 0, width, 0}
	pSelectObject.Call(dc, f)
	w, _ := syscall.UTF16FromString(s)
	pDrawTextW.Call(dc, uintptr(unsafe.Pointer(&w[0])), uintptr(len(w)-1), uintptr(unsafe.Pointer(&r)), DT_CALCRECT|DT_WORDBREAK|DT_NOPREFIX)
	return r.H()
}

func textW(dc uintptr, s string, f uintptr) int32 {
	r := RECT{0, 0, 4000, 0}
	pSelectObject.Call(dc, f)
	w, _ := syscall.UTF16FromString(s)
	if len(w) <= 1 {
		return 0
	}
	pDrawTextW.Call(dc, uintptr(unsafe.Pointer(&w[0])), uintptr(len(w)-1), uintptr(unsafe.Pointer(&r)), DT_CALCRECT|DT_SINGLELINE|DT_NOPREFIX)
	return r.W()
}

var (
	cBg    = rgb(0x17, 0x19, 0x17)
	cBg2   = rgb(0x24, 0x27, 0x21)
	cLine  = rgb(0x4b, 0x50, 0x47)
	cText  = rgb(0xec, 0xed, 0xe7)
	cMuted = rgb(0x9a, 0xa1, 0x96)
	cGold  = rgb(0xe0, 0x64, 0x2b)
	cGreen = rgb(0x4a, 0xde, 0x80)
	cRed   = rgb(0xf8, 0x71, 0x71)
	cBlue  = rgb(0x60, 0xa5, 0xfa)
)

func kindColor(k string) uintptr {
	switch k {
	case "ok":
		return cGreen
	case "bad":
		return cRed
	case "warn":
		return cGold
	}
	return cBlue
}

func setRoundRgn(h uintptr, w, hh, rad int32) {
	rad = 0 // 8/12: góc vuông
	rg, _, _ := pCreateRoundRectRgn.Call(0, 0, uintptr(w+1), uintptr(hh+1), uintptr(rad), uintptr(rad))
	pSetWindowRgn.Call(h, rg, 1)
}

/* ---------- Khung trên màn hình game ---------- */

var ov struct {
	sync.Mutex
	have    bool
	on      bool
	start   time.Time
	line    string
	sub     string
	msg     string
	kind    string
	msgAt   time.Time
	lockEnd time.Time
}

var ovShown bool
var ovSize RECT

func overlayUpdate(m hostMsg) {
	ov.Lock()
	ov.have = true
	ov.on = m.On
	if m.Start > 0 {
		ov.start = time.UnixMilli(int64(m.Start))
	} else {
		ov.start = time.Time{}
	}
	ov.line, ov.sub = m.Line, m.Sub
	if m.Msg != "" {
		ov.msg, ov.kind, ov.msgAt = m.Msg, m.Kind, time.Now()
	}
	if m.Lock > 0 {
		ov.lockEnd = time.Now().Add(time.Duration(m.Lock) * time.Second)
	} else {
		ov.lockEnd = time.Time{}
	}
	ov.Unlock()
	wake()
}

// ovWanted: khung TỰ NUÔI có được hiện không (chỉ khi đang ở trong game) + vùng game.
func ovWanted() (bool, uintptr) {
	ov.Lock()
	have := ov.have
	ov.Unlock()
	g, inGame := gameForeground()
	if !inGame && (ovShown || popShown) && isCaptureTool(g) { // đang chụp màn hình → giữ khung trên game
		if gw := findGameWindow(); gw != 0 {
			g, inGame = gw, true
		}
	}
	return have && inGame && !overlayMode() && !tabIsOn() && isRevealed() && !srvLocked() && srvInWorld() && !lifeDead(), g // 7.9.188: chỉ khi đã vào trong server
}

/* ---------- Ô dưới đáy màn hình game: khung TỰ NUÔI và thông báo dùng chung 1 chỗ ----------
   Có thông báo → khung đang hiện trượt xuống, thông báo trượt từ dưới lên; hết thông báo → ngược lại. */

const slideDur = 220 * time.Millisecond

var slide struct {
	cur   string // "ov" | "pop" | ""
	next  string
	phase int // 0 đứng yên, 1 đang trượt xuống (ẩn), 2 đang trượt lên (hiện)
	t0    time.Time
	seq   int // thông báo đang hiện (đổi → trượt lại)
	timer bool
	base  RECT
	n     int // đếm khung hình (giữ chỗ trên cùng định kỳ)
}

func slideWin(name string) uintptr {
	if name == "pop" {
		return popWnd
	}
	return ovWnd
}

func slideEase(p float64) float64 { // ease-out
	if p >= 1 {
		return 1
	}
	if p <= 0 {
		return 0
	}
	return 1 - math.Pow(1-p, 3)
}

func bottomPlace() {
	ovOK, g := ovWanted()
	pop.Lock()
	pseq := pop.seq
	pop.Unlock()
	popOK := popupActive() && (!tabIsOn() || popSplash.Load()) && !lifeDead() // 7/12: đang ở màn chọn khủng long sau khi chết → không hiện
	if len(kpActive) > 0 { // 7.9.44: popup hạ gục đang hiện → ẩn thanh tự nuôi và thông báo dưới đáy
		ovOK, popOK = false, false
	}
	want := ""
	if popOK {
		want = "pop"
	} else if ovOK {
		want = "ov"
	}
	// vị trí chung: giữa đáy màn hình game (không có game → màn hình của app)
	var area RECT
	var k float64
	if ovOK && g != 0 {
		area, _ = windowRect(g)
		k = dpiOf(g)
	} else {
		area, k = popAnchor()
	}
	// khung TỰ NUÔI 560×78; khung thông báo kiểu rừng theo tỉ lệ ảnh khung (640 × ~122)
	ovW, ovH := int32(560*k), int32(78*k)
	pw := int32(math.Round(jpPopW * k))
	ph := int32(math.Round(float64(pw) * jpCH / jpCW))
	_, _ = ovW, ovH                                              // khung cũ 560×78 (chỉ còn dùng khi khung mới lỗi)
	// z200: khung TỰ NUÔI mẫu E (ovframe.go) có cỡ riêng, theo tỉ lệ khung cũ (khung cũ rộng ≈ 700 đơn vị vẽ của mẫu)
	ovEw, ovEh := int32(math.Round(float64(pw)*ovEW/700)), int32(math.Round(float64(pw)*ovEH/700))
	sizeOf := func(name string) (int32, int32) {
		if (name == "ov" && !ovEFail) || (name == "pop" && !popEFail) { // z202: thông báo dưới đáy cũng theo mẫu E
			return ovEw, ovEh
		}
		return pw, ph // khung kiểu rừng cũ (chỉ khi mẫu E bị lỗi)
	}
	drop := ph + int32(24*k)
	if ovEh > ph {
		drop = ovEh + int32(24*k)
	}

	hideAll := func() {
		if ovShown {
			pShowWindow.Call(ovWnd, SW_HIDE)
			ovShown = false
		}
		if popShown {
			pShowWindow.Call(popWnd, SW_HIDE)
			popShown = false
		}
		slide.cur, slide.next, slide.phase = "", "", 0
	}
	// rời game / mở app / không còn gì để hiện → ẩn ngay, không trượt
	if want == "" && (tabIsOn() || slide.cur != "pop" || len(kpActive) > 0) {
		if (ovShown || popShown) && len(kpActive) > 0 {
			logf("đáy: ẩn khung dưới đáy khi đang có popup hạ gục (ovOK=%v popOK=%v tab=%v)", ovOK, popOK, tabIsOn())
		}
		hideAll()
		slideTimer(false)
		return
	}
	now := time.Now()
	if slide.phase == 0 {
		switch {
		case want != slide.cur:
			if slide.cur == "" {
				slide.cur, slide.phase, slide.t0 = want, 2, now
			} else {
				slide.next, slide.phase, slide.t0 = want, 1, now
			}
		case want == "pop" && pseq != slide.seq: // thông báo mới đè thông báo cũ → trượt xuống rồi lên lại
			slide.next, slide.phase, slide.t0 = "pop", 1, now
		}
	}
	off := int32(0)
	p := float64(now.Sub(slide.t0)) / float64(slideDur)
	switch slide.phase {
	case 1:
		off = int32(float64(drop) * slideEase(p))
		if p >= 1 {
			pShowWindow.Call(slideWin(slide.cur), SW_HIDE)
			if slide.cur == "pop" {
				popShown = false
			} else {
				ovShown = false
			}
			slide.cur = slide.next
			slide.next = ""
			if slide.cur != "" {
				slide.phase, slide.t0 = 2, now
				off = drop
			} else {
				slide.phase = 0
			}
		}
	case 2:
		off = drop - int32(float64(drop)*slideEase(p))
		if p >= 1 {
			slide.phase, off = 0, 0
		}
	}
	if slide.cur == "pop" && slide.phase == 2 && off == drop {
		slide.seq = pseq
	}
	if slide.cur == "pop" && slide.phase != 1 {
		slide.seq = pseq
	}
	if slide.cur == "" {
		slideTimer(false)
		return
	}
	hw := slideWin(slide.cur)
	w, h := sizeOf(slide.cur)
	bx, by := area.Left+(area.W()-w)/2, area.Bottom-h-int32(16*k)
	if slide.cur == "pop" && !intro.bad && introIsPop() { // z250: bảng giới thiệu to, nằm giữa màn hình game
		w, h = introSize(area.W(), k)
		bx, by = area.Left+(area.W()-w)/2, area.Top+(area.H()-h)/2
	}
	if slide.cur == "pop" && popSplash.Load() {
		if popEFail {
			w = int32(math.Round(float64(w) * jpSplashK)) // popup chào kiểu rừng: hẹp hơn
		}
		bx, by = area.Left+(area.W()-w)/2, area.Top+(area.H()-h)/2 // giữa màn hình
	}
	r := RECT{bx, by + off, bx + w, by + h + off}
	shown := &ovShown
	last := &ovSize
	if slide.cur == "pop" {
		shown, last = &popShown, &popRect
		jpRenderPop(hw, r.Left, r.Top, w, h)
	} else {
		jpRenderOv(hw, r.Left, r.Top, w, h)
	}
	if !*shown {
		setPos(hw, HWND_TOPMOST, r.Left, r.Top, w, h, SWP_NOACTIVATE|SWP_SHOWWINDOW)
	} else if slide.n++; (len(kpActive) > 0 || slide.n%20 == 0) && !switcherBusy() {
		// popup hạ gục liên tục đẩy mình lên trên cùng → khung dưới đáy cũng phải giữ chỗ trên cùng, không thì bị game che mất
		setPos(hw, HWND_TOPMOST, 0, 0, 0, 0, SWP_NOACTIVATE|SWP_SHOWWINDOW|0x0001|0x0002) // SWP_NOSIZE|SWP_NOMOVE
	}
	*shown, *last = true, r
	slideTimer(true) // ~40 khung hình/giây khi đang hiện (hoạt ảnh khủng long, đồng hồ, trượt)
}

func slideTimer(on bool) {
	if on == slide.timer {
		return
	}
	slide.timer = on
	if on {
		pSetTimer.Call(hostWnd, tmrSlide, 25, 0)
	} else {
		pKillTimer.Call(hostWnd, tmrSlide)
	}
}

func fmtClock(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	s := int(d.Seconds())
	return fmt.Sprintf("%02d:%02d:%02d", s/3600, s/60%60, s%60)
}

func ovPaint(dc uintptr, cr RECT) {
	// Giao diện theo mẫu: TÊN LOÀI  %  ·  [● ĐANG TỰ NUÔI] [⏱ 00:00:00]  ·  khủng long chạy  ·  [TAB / ẨN/HIỆN APP]
	k := float64(cr.H()) / 78
	px := func(v float64) int32 { return int32(math.Round(v * k)) }
	ov.Lock()
	on, start, line, lockEnd := ov.on, ov.start, ov.line, ov.lockEnd
	ov.Unlock()
	fillRect(dc, cr, cBg)
	roundBox(dc, RECT{0, 0, cr.Right, cr.Bottom}, px(16), cBg, cBg) // không viền sáng ở mép

	// ô phím bên phải
	kb := RECT{cr.Right - px(80), px(11), cr.Right - px(12), cr.Bottom - px(11)}
	roundBox(dc, kb, px(12), cBg2, rgb(0x34, 0x37, 0x31))
	drawText(dc, "TAB", RECT{kb.Left, kb.Top + px(9), kb.Right, kb.Top + px(29)}, fontFace(px(15), 700, "Bahnschrift"), cText, DT_CENTER|DT_SINGLELINE|DT_VCENTER)
	drawText(dc, "ẨN/HIỆN", RECT{kb.Left, kb.Top + px(32), kb.Right, kb.Bottom - px(6)}, fontFace(px(9), 600, "Bahnschrift"), cMuted, DT_CENTER|DT_SINGLELINE|DT_VCENTER)

	// khủng long (ảnh động) giữa
	dl := RECT{px(262), px(4), kb.Left - px(14), cr.Bottom - px(4)}
	hudDinoRect = dl
	if !hudNoDino {
		dinoDraw(dc, dl)
	}

	// tên loài + % trưởng thành
	sp, pct := line, ""
	if i := strings.LastIndex(line, " · "); i > 0 {
		sp, pct = line[:i], line[i+len(" · "):]
	}
	x0 := px(16)
	nameR := RECT{x0, px(10), px(262), px(36)}
	// chữ dài (vd "ĐANG LẤY DỮ LIỆU KHỦNG LONG") → thu nhỏ cỡ chữ cho vừa, không cắt
	pctW := int32(0)
	if pct != "" {
		pctW = textW(dc, pct, fontFace(px(19), 700, "Palatino Linotype")) + px(9)
	}
	fs := 19.0
	fName := fontFace(px(fs), 700, "Palatino Linotype")
	for fs > 11 && textW(dc, sp, fName)+pctW > nameR.W() {
		fs -= 0.5
		fName = fontFace(px(fs), 700, "Palatino Linotype")
	}
	drawText(dc, sp, nameR, fName, cText, DT_LEFT|DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
	if pct != "" {
		nw := textW(dc, sp, fName)
		drawText(dc, pct, RECT{x0 + nw + px(9), px(10), x0 + nw + px(80), px(36)}, fName, cGreen, DT_LEFT|DT_SINGLELINE|DT_VCENTER)
	}

	// hàng nút trạng thái
	stTxt, stCol, stBg := "ĐANG TẮT", cMuted, cBg2
	clock, clkCol := "--:--:--", cMuted
	if on {
		stTxt, stCol, stBg = "ĐANG TỰ NUÔI", cGreen, rgb(0x0f, 0x2a, 0x1d)
		clkCol = cGreen
		if !start.IsZero() {
			clock = fmtClock(time.Since(start))
		}
	}
	if left := time.Until(lockEnd); !lockEnd.IsZero() && left > 0 {
		stTxt, stCol, stBg = "KHOÁ COMBAT", cRed, rgb(0x2a, 0x12, 0x16)
		clkCol = cRed
		s := int(left.Seconds())
		clock = fmt.Sprintf("%02d:%02d", s/60, s%60)
	}
	py0, py1 := px(44), px(64)
	fPill := fontFace(px(10), 700, "Bahnschrift")
	tw := textW(dc, stTxt, fPill)
	p1 := RECT{x0, py0, x0 + px(26) + tw + px(10), py1}
	roundBox(dc, p1, py1-py0, stBg, stBg) // nút trạng thái: chỉ tô nền, không viền
	circle(dc, p1.Left+px(13), (py0+py1)/2, px(3), stCol)
	drawText(dc, stTxt, RECT{p1.Left + px(22), py0, p1.Right - px(6), py1}, fPill, stCol, DT_LEFT|DT_SINGLELINE|DT_VCENTER)

	fClk := fontFace(px(11), 700, "Consolas")
	cw := textW(dc, clock, fClk)
	p2 := RECT{p1.Right + px(8), py0, p1.Right + px(8) + px(26) + cw + px(10), py1}
	roundBox(dc, p2, py1-py0, cBg2, cBg2)
	// biểu tượng đồng hồ: vòng tròn + 2 kim
	cx, cy, r := p2.Left+px(13), (py0+py1)/2, px(6)
	circle(dc, cx, cy, r, clkCol)
	circle(dc, cx, cy, r-px(1.6), cBg2)
	fillRect(dc, RECT{cx - px(0.6), cy - px(3.5), cx + px(0.9), cy + px(0.6)}, clkCol)
	fillRect(dc, RECT{cx - px(0.6), cy - px(0.6), cx + px(3), cy + px(0.9)}, clkCol)
	drawText(dc, clock, RECT{p2.Left + px(23), py0, p2.Right - px(6), py1}, fClk, cText, DT_LEFT|DT_SINGLELINE|DT_VCENTER)
}

/* ---------- Ảnh động khủng long (sprite PNG từ tool) ---------- */

var dino struct {
	sync.Mutex
	key    string
	img    *image.NRGBA
	frames int
	dur    float64
	hbmp   uintptr
	bdc    uintptr
	fw, fh int32
	dirty  bool
}

func dinoSet(key, dataURL string, frames int, dur float64) {
	if key == "" || dataURL == "" {
		dino.Lock()
		dino.key, dino.img, dino.dirty = "", nil, true
		dino.Unlock()
		return
	}
	i := strings.Index(dataURL, ",")
	if i < 0 {
		return
	}
	raw, err := base64.StdEncoding.DecodeString(dataURL[i+1:])
	if err != nil {
		return
	}
	src, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		logf("dino: png: %v", err)
		return
	}
	b := src.Bounds()
	img := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(img, img.Bounds(), src, b.Min, draw.Src)
	if frames < 1 {
		frames = 1
	}
	if dur <= 0 {
		dur = 1
	}
	dino.Lock()
	dino.key, dino.img, dino.frames, dino.dur, dino.dirty = key, img, frames, dur, true
	dino.Unlock()
	logf("dino: %s %dx%d, %d khung hình, %.2fs", key, b.Dx(), b.Dy(), frames, dur)
}

type bitmapInfoHeader struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

// dinoDraw vẽ khung hình hiện tại vào ô r (chạy trên luồng giao diện).
func dinoDraw(dc uintptr, r RECT) bool {
	dino.Lock()
	defer dino.Unlock()
	if dino.dirty {
		if dino.bdc != 0 {
			pDeleteDC.Call(dino.bdc)
			pDeleteObject.Call(dino.hbmp)
			dino.bdc, dino.hbmp = 0, 0
		}
		dino.dirty = false
		if dino.img != nil {
			w, h := int32(dino.img.Rect.Dx()), int32(dino.img.Rect.Dy())
			bi := bitmapInfoHeader{Size: 40, Width: w, Height: -h, Planes: 1, BitCount: 32}
			var bits unsafe.Pointer
			hb, _, _ := pCreateDIBSection.Call(0, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
			if hb != 0 && bits != nil {
				px := unsafe.Slice((*byte)(bits), int(w*h*4))
				s := dino.img.Pix
				for i := 0; i+3 < len(s) && i+3 < len(px); i += 4 {
					a := uint32(s[i+3])
					px[i+0] = byte(uint32(s[i+2]) * a / 255)
					px[i+1] = byte(uint32(s[i+1]) * a / 255)
					px[i+2] = byte(uint32(s[i+0]) * a / 255)
					px[i+3] = byte(a)
				}
				bdc, _, _ := pCreateCompatibleDC.Call(dc)
				pSelectObject.Call(bdc, hb)
				dino.bdc, dino.hbmp = bdc, hb
				dino.fw, dino.fh = w/int32(dino.frames), h
			}
		}
	}
	if dino.bdc == 0 || dino.fw <= 0 {
		return false
	}
	t := time.Since(started).Seconds()
	f := int32(math.Mod(t, dino.dur)/dino.dur*float64(dino.frames)) % int32(dino.frames)
	// giữ tỉ lệ ảnh, căn giữa trong ô
	sw, sh := float64(dino.fw), float64(dino.fh)
	sc := math.Min(float64(r.W())/sw, float64(r.H())/sh)
	dw, dh := int32(sw*sc), int32(sh*sc)
	dx, dy := r.Left+(r.W()-dw)/2, r.Top+(r.H()-dh)/2
	blend := uintptr(0x01FF0000) // AC_SRC_OVER, 0, 255, AC_SRC_ALPHA
	pAlphaBlend.Call(dc, uintptr(dx), uintptr(dy), uintptr(dw), uintptr(dh), dino.bdc, uintptr(f*dino.fw), 0, uintptr(dino.fw), uintptr(dino.fh), blend)
	return true
}

/* ---------- Khung thông báo dưới đáy màn hình ---------- */

var pop struct {
	sync.Mutex
	m       hostMsg
	until   time.Time
	shownAt time.Time
	holdEnd time.Time
	holdWhy string
	holdDur float64 // tổng số giây phải đứng yên (để vẽ thanh thời gian)
	active  bool
	seq     int
}

var popShown bool
var popRect RECT
var popSeq int

// 6/12: popup chào khi mở app — hiện giữa màn hình, không cần đang ở trong server
var popSplash atomic.Bool
var splashOnce atomic.Bool

func splashShow() {
	if true { // 7/12: chủ server bỏ popup "ĐANG MỞ ỨNG DỤNG" (và giọng nói) lúc khởi động
		return
	}
	if justUpdated() {
		logf("splash: bỏ qua (vừa tự cập nhật)")
		return
	}
	popupShow(hostMsg{Title: "ĐANG MỞ ỨNG DỤNG", Line: "Đang vào Viet Nam Ultra...", Kind: "info", Sec: 4.5})
	popSplash.Store(true)
	go playSplashVoice()
}

func popupShow(m hostMsg) {
	popSplash.Store(false)
	pop.Lock()
	pop.m = m
	sec := m.Sec
	if sec <= 0 {
		sec = 6
	}
	pop.shownAt = time.Now()
	pop.until = time.Now().Add(time.Duration(sec * float64(time.Second)))
	if m.Hold > 0 {
		pop.holdEnd = time.Now().Add(time.Duration(m.Hold) * time.Second)
		pop.holdWhy = ""
		pop.holdDur = m.Hold
	} else {
		pop.holdEnd = time.Time{}
	}
	pop.active = true
	pop.seq++
	pop.Unlock()
	wake()
}

func popupHold(hold float64, why string) {
	pop.Lock()
	if hold > 0 {
		pop.holdDur = hold
		pop.holdEnd = time.Now().Add(time.Duration(hold) * time.Second)
		if e := pop.holdEnd.Add(8 * time.Second); e.After(pop.until) {
			pop.until = e
		}
	} else {
		pop.holdEnd = time.Time{}
	}
	pop.holdWhy = why
	pop.Unlock()
	wake()
}

func popDismiss() {
	pop.Lock()
	pop.active = false
	pop.Unlock()
	wake()
}

func popupActive() bool {
	pop.Lock()
	defer pop.Unlock()
	if popSplash.Load() && pop.active && time.Now().Before(pop.until) {
		return true
	}
	return pop.active && time.Now().Before(pop.until) && !srvLocked() && srvInWorld()
}

// popAnchor: màn hình hiện thông báo — màn hình của game nếu có, không thì màn hình của app.
func popAnchor() (RECT, float64) {
	if g := findGameWindow(); g != 0 {
		if r, ok := windowRect(g); ok && r.W() > 200 && !isIconic(g) {
			return r, dpiOf(g)
		}
		return monitorOf(g).Monitor, dpiOf(g)
	}
	if h := findAppWindow(); h != 0 && isRevealed() {
		return monitorOf(h).Work, dpiOf(h)
	}
	mi, _ := monitorAt(0, 0)
	return mi.Work, 1
}

type popBlock struct {
	label string
	text  string
	color uintptr
}

func popBlocks(m hostMsg) []popBlock {
	var b []popBlock
	if m.Why != "" {
		b = append(b, popBlock{"LÝ DO", m.Why, cRed})
	}
	if m.Fix != "" {
		b = append(b, popBlock{"CÁCH KHẮC PHỤC", m.Fix, cGold})
	}
	if m.Next != "" {
		b = append(b, popBlock{"TIẾP THEO", m.Next, cBlue})
	}
	return b
}

func popMeasure(w int32, k float64) int32 {
	px := func(v float64) int32 { return int32(math.Round(v * k)) }
	pop.Lock()
	m := pop.m
	hold := !pop.holdEnd.IsZero()
	pop.Unlock()
	dc, _, _ := pGetDC.Call(0)
	defer pReleaseDC.Call(0, dc)
	inner := w - px(96)
	h := px(16) + px(26) // lề trên + tiêu đề
	h += measure(dc, m.Line, inner, font(px(15), 400)) + px(4)
	for _, b := range popBlocks(m) {
		h += px(18) + measure(dc, b.text, inner-px(12), font(px(13), 400)) + px(8)
	}
	if hold {
		h += px(48)
	}
	if m.Note != "" {
		h += measure(dc, m.Note, inner, font(px(12), 400)) + px(4)
	}
	h += px(22) // thanh thời gian
	if h < px(96) {
		h = px(96)
	}
	return h
}

// màu popup kiểu rừng nguyên sinh (khung đồng, chữ vàng) — dùng chung cho popup thông báo và popup hạ gục
var (
	jBg     = rgb(0x1d, 0x18, 0x11)
	jBg2    = rgb(0x2b, 0x23, 0x18)
	jBronze = rgb(0x9a, 0x74, 0x3c)
	jInner  = rgb(0x4e, 0x3d, 0x24)
	jGold   = rgb(0xf3, 0xcd, 0x7a)
	jText   = rgb(0xf5, 0xea, 0xd4)
	jMuted  = rgb(0xc9, 0xb4, 0x8f)
)

// khung: nền nâu tối + đường chỉ đồng tối bên trong (không viền vàng ở mép ngoài)
func jFrame(dc uintptr, cr RECT, rad int32, px func(float64) int32) {
	fillRect(dc, cr, jBg)
	roundBox(dc, RECT{0, 0, cr.Right, cr.Bottom}, rad, jBg, jBg) // không viền vàng ở mép ngoài
	roundBox(dc, RECT{px(2), px(2), cr.Right - px(2), cr.Bottom - px(2)}, rad-px(2), jBg, jInner)
}

func popPaint(dc uintptr, cr RECT) {
	// Cùng kiểu với khung TỰ NUÔI: TIÊU ĐỀ + phần nhấn mạnh  ·  [● loại] nội dung  ·  ô bên phải: giây còn lại
	k := float64(cr.H()) / 78
	px := func(v float64) int32 { return int32(math.Round(v * k)) }
	pop.Lock()
	m, until, holdEnd, holdWhy := pop.m, pop.until, pop.holdEnd, pop.holdWhy
	pop.Unlock()
	col := kindColor(m.Kind)
	if m.Kind != "ok" && m.Kind != "bad" && m.Kind != "warn" {
		col = jGold // thông báo thường: vàng đồng thay cho xanh dương
	}
	jFrame(dc, cr, px(16), px)

	// ô bên phải: đếm ngược (đứng yên) hoặc số giây tự ẩn
	kb := RECT{cr.Right - px(80), px(11), cr.Right - px(12), cr.Bottom - px(11)}
	roundBox(dc, kb, px(12), jBg2, jBronze)
	big, small, bigCol := "", "TỰ ẨN", jGold
	if !holdEnd.IsZero() {
		if left := time.Until(holdEnd); left > 0 {
			s := int(math.Ceil(left.Seconds()))
			big, small, bigCol = fmt.Sprintf("%02d:%02d", s/60, s%60), "ĐỨNG YÊN", cGold
		} else {
			big, small, bigCol = "✓", "CHỜ GAME", cGreen
		}
	} else if rem := time.Until(until).Seconds(); rem > 0 {
		big = fmt.Sprintf("%ds", int(math.Ceil(rem)))
		if m.Sym == "retry" { // 8/12: lấy ra đang chờ Synstack nhận con mới → đếm ngược tới lần thử lại
			small = "THỬ LẠI"
		}
	}
	drawText(dc, big, RECT{kb.Left, kb.Top + px(9), kb.Right, kb.Top + px(29)}, fontFace(px(15), 700, "Bahnschrift"), bigCol, DT_CENTER|DT_SINGLELINE|DT_VCENTER)
	drawText(dc, small, RECT{kb.Left, kb.Top + px(32), kb.Right, kb.Bottom - px(6)}, fontFace(px(9), 600, "Bahnschrift"), jMuted, DT_CENTER|DT_SINGLELINE|DT_VCENTER)

	x0, x1 := px(16), kb.Left-px(12)
	// hàng 1: tiêu đề (trắng) + phần nhấn mạnh (màu theo loại)
	fName := fontFace(px(19), 700, "Palatino Linotype")
	title := strings.ToUpper(m.Title)
	drawText(dc, title, RECT{x0, px(10), x1, px(36)}, fName, jGold, DT_LEFT|DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
	if m.HL != "" {
		tw := textW(dc, title, fName)
		if x0+tw+px(9) < x1 {
			drawText(dc, strings.ToUpper(m.HL), RECT{x0 + tw + px(9), px(10), x1, px(36)}, fName, col, DT_LEFT|DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
		}
	}
	// hàng 2: ô loại thông báo + nội dung
	label := map[string]string{"ok": "THÀNH CÔNG", "bad": "LỖI", "warn": "CHÚ Ý"}[m.Kind]
	if label == "" {
		label = "THÔNG BÁO"
	}
	if !holdEnd.IsZero() && holdWhy != "" {
		label = strings.ToUpper(holdWhy)
	}
	bg := map[string]uintptr{"ok": rgb(0x14, 0x2c, 0x12), "bad": rgb(0x34, 0x12, 0x0e), "warn": rgb(0x36, 0x22, 0x0c)}[m.Kind]
	if bg == 0 {
		bg = rgb(0x12, 0x0e, 0x09)
	}
	py0, py1 := px(44), px(64)
	fPill := fontFace(px(10), 700, "Bahnschrift")
	lw := textW(dc, label, fPill)
	p1 := RECT{x0, py0, x0 + px(26) + lw + px(10), py1}
	if p1.Right > x1 {
		p1.Right = x1
	}
	roundBox(dc, p1, py1-py0, bg, jInner)
	circle(dc, p1.Left+px(13), (py0+py1)/2, px(3), col)
	drawText(dc, label, RECT{p1.Left + px(22), py0, p1.Right - px(6), py1}, fPill, col, DT_LEFT|DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
	txt := m.Line
	for _, x := range []string{m.Why, m.Fix, m.Next} {
		if x != "" {
			if txt != "" {
				txt += " · "
			}
			txt += x
		}
	}
	if txt == "" {
		txt = m.Note
	}
	drawText(dc, txt, RECT{p1.Right + px(10), py0 - px(2), x1, py1 + px(2)}, fontFace(px(12), 400, "Bahnschrift"), jText, DT_LEFT|DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
	// thanh thời gian mảnh dưới đáy
	if !until.IsZero() {
		total, rem := 6.0, time.Until(until).Seconds()
		if m.Sec > 0 {
			total = m.Sec
		}
		if holdEnd.IsZero() && rem > 0 {
			bar := RECT{x0, cr.Bottom - px(6), x1, cr.Bottom - px(4)}
			fillRect(dc, bar, jBg2)
			fillRect(dc, RECT{bar.Left, bar.Top, bar.Left + int32(float64(bar.W())*math.Min(1, rem/total)), bar.Bottom}, col)
		}
	}
}

/* ---------- Màn chờ lúc mở app ---------- */

var splash struct {
	sync.Mutex
	on bool
}

func splashOn() bool { splash.Lock(); defer splash.Unlock(); return splash.on }

func splashStart() {
	splash.Lock()
	splash.on = true
	splash.Unlock()
}

/* 8/12: khung "ĐANG CÀI ĐẶT" lần đầu cài app (đếm ngược) */
var (
	instMode  atomic.Bool
	instFin   atomic.Int64 // lúc cài xong (unix ms), 0 = chưa xong
	instStart time.Time
)

const instSecs = 20 // thời gian đếm ngược dự kiến

func instDone() {
	if instFin.Load() != 0 {
		return
	}
	instFin.Store(time.Now().UnixMilli())
	logf("cài đặt lần đầu: xong sau %.1fs", time.Since(instStart).Seconds())
	go func() {
		time.Sleep(4500 * time.Millisecond)
		instMode.Store(false)
		splashClose()
	}()
}

func splashShowNow() {
	if !splashOn() {
		return
	}
	w := primaryWork()
	k := 1.0
	if hostWnd != 0 {
		k = dpiOf(hostWnd)
	}
	sw, sh := int32(440*k), int32(200*k)
	if instMode.Load() {
		sw, sh = int32(520*k), int32(250*k)
	}
	setRoundRgn(splashWnd, sw, sh, int32(20*k))
	setPos(splashWnd, HWND_TOPMOST, w.Left+(w.W()-sw)/2, w.Top+(w.H()-sh)/2, sw, sh, SWP_SHOWWINDOW|SWP_NOACTIVATE)
}

func splashClose() {
	splash.Lock()
	was := splash.on
	splash.on = false
	splash.Unlock()
	if was && splashWnd != 0 {
		pShowWindow.Call(splashWnd, SW_HIDE)
	}
}

func instPaint(dc uintptr, cr RECT) {
	k := float64(cr.W()) / 520
	px := func(v float64) int32 { return int32(math.Round(v * k)) }
	bg, acc := rgb(0x1d, 0x34, 0x3a), rgb(0x8e, 0xec, 0xf5)
	fillRect(dc, cr, bg)
	roundBox(dc, RECT{0, 0, cr.Right, cr.Bottom}, px(20), bg, acc)
	el := time.Since(instStart).Seconds()
	fin := instFin.Load() != 0
	frac := el / instSecs
	if fin || frac > 1 {
		frac = 1
	}
	main, hi := acc, cText
	badge, line := "CÀI ĐẶT LẦN ĐẦU", "Đang cài đặt ứng dụng"
	left, right := "Đang chuẩn bị dữ liệu", ""
	note := "Vui lòng không tắt máy hoặc đóng ứng dụng"
	if fin {
		main, hi = cGreen, cGreen
		badge, line = "HOÀN TẤT", "✓  Cài đặt thành công"
		left, right = "Vào server Viet Nam Ultra", "Nhấn TAB để mở"
		note = "Cửa sổ này sẽ tự đóng"
	} else if n := instSecs - int(el); n > 0 {
		right = fmt.Sprintf("Còn %d giây", n)
	} else {
		left, right, frac = "Sắp xong", "Vui lòng chờ thêm", 0.96
	}
	// nhãn nhỏ phía trên
	drawText(dc, badge, RECT{0, px(26), cr.Right, px(44)}, font(px(12), 700), main, DT_CENTER|DT_SINGLELINE)
	// tên
	drawText(dc, "VIETNAM ULTRA", RECT{0, px(46), cr.Right, px(92)}, font(px(38), 700), cText, DT_CENTER|DT_SINGLELINE)
	// trạng thái
	drawText(dc, line, RECT{0, px(100), cr.Right, px(126)}, font(px(17), 600), hi, DT_CENTER|DT_SINGLELINE)
	// thanh tiến trình
	bx, by, bw, bh := px(48), px(140), cr.Right-px(96), px(10)
	roundBox(dc, RECT{bx, by, bx + bw, by + bh}, bh/2, rgb(0x10, 0x22, 0x26), rgb(0x2c, 0x4e, 0x55))
	if fw := int32(float64(bw) * frac); fw > bh {
		roundBox(dc, RECT{bx, by, bx + fw, by + bh}, bh/2, main, main)
	}
	// dưới thanh: trái = đang làm gì, phải = còn bao lâu
	drawText(dc, left, RECT{bx, px(158), bx + bw, px(178)}, font(px(13), 400), cMuted, DT_LEFT|DT_SINGLELINE)
	drawText(dc, right, RECT{bx, px(158), bx + bw, px(178)}, font(px(13), 700), hi, DT_RIGHT|DT_SINGLELINE)
	// ghi chú + chân
	drawText(dc, note, RECT{0, px(194), cr.Right, px(214)}, font(px(12), 400), cMuted, DT_CENTER|DT_SINGLELINE)
	drawText(dc, "Phát triển bởi Zeroth · "+appVersion, RECT{0, cr.Bottom - px(28), cr.Right, cr.Bottom - px(12)}, font(px(10), 400), rgb(0x6f, 0x86, 0x8a), DT_CENTER|DT_SINGLELINE)
}

func splashPaint(dc uintptr, cr RECT) {
	if instMode.Load() {
		instPaint(dc, cr)
		return
	}
	k := float64(cr.W()) / 440
	px := func(v float64) int32 { return int32(math.Round(v * k)) }
	fillRect(dc, cr, cBg)
	roundBox(dc, RECT{0, 0, cr.Right, cr.Bottom}, px(20), cBg, cBg)
	drawText(dc, "V I E T   N A M   U L T R A", RECT{0, px(34), cr.Right, px(54)}, font(px(12), 700), cGold, DT_CENTER|DT_SINGLELINE)
	drawText(dc, "OVERLAY VIETNAM ULTRA", RECT{0, px(58), cr.Right, px(104)}, font(px(36), 700), cText, DT_CENTER|DT_SINGLELINE)
	dots := strings.Repeat("•", 1+int(time.Since(started).Seconds()*3)%3)
	drawText(dc, "Đang mở app "+dots, RECT{0, px(116), cr.Right, px(138)}, font(px(14), 400), cMuted, DT_CENTER|DT_SINGLELINE)
	drawText(dc, "Tool được phát triển và phát hành bởi Zeroth · "+appVersion, RECT{0, cr.Bottom - px(34), cr.Right, cr.Bottom - px(14)}, font(px(11), 400), cMuted, DT_CENTER|DT_SINGLELINE)
}

/* ---------- Biểu tượng khay hệ thống ---------- */

type notifyIconData struct {
	Size            uint32
	Wnd             uintptr
	ID              uint32
	Flags           uint32
	CallbackMessage uint32
	Icon            uintptr
	Tip             [128]uint16
	State           uint32
	StateMask       uint32
	Info            [256]uint16
	Version         uint32
	InfoTitle       [64]uint16
	InfoFlags       uint32
	GUID            [16]byte
	BalloonIcon     uintptr
}

var trayOn bool
var trayMu sync.Mutex

func copyU16(dst []uint16, s string) {
	w, _ := syscall.UTF16FromString(T(s))
	if len(w) > len(dst) {
		w = w[:len(dst)]
		w[len(w)-1] = 0
	}
	copy(dst, w)
}

func trayShow() {
	trayShowMsg("Overlay Vietnam Ultra vẫn đang chạy", "App đang ẩn ở đây. Nhấn TAB trong game hoặc bấm vào biểu tượng này để mở.")
}

// trayIcon: chỉ đặt biểu tượng ở khay (không hiện thông báo) — 11/12: bản 7/12 bỏ thông báo "đã sẵn sàng" lúc mở app
// thì bỏ luôn cả biểu tượng → app chạy mà không thấy ở đâu (không có trên thanh Taskbar lẫn khay).
func trayIcon() {
	<-uiReady
	trayMu.Lock()
	defer trayMu.Unlock()
	nid := notifyIconData{Size: uint32(unsafe.Sizeof(notifyIconData{})), Wnd: hostWnd, ID: 1,
		Flags: 0x1 | 0x2 | 0x4, CallbackMessage: wmTray, Icon: appIconSm} // NIF_MESSAGE | NIF_ICON | NIF_TIP
	title := appName
	if slot > 1 {
		title += fmt.Sprintf(" #%d", slot)
	}
	copyU16(nid.Tip[:], title+" — bấm để mở (hoặc TAB trong game)")
	op := uintptr(0) // NIM_ADD
	if trayOn {
		op = 1 // NIM_MODIFY
	}
	if r, _, err := pShellNotifyIconW.Call(op, uintptr(unsafe.Pointer(&nid))); r == 0 {
		logf("tray: đặt biểu tượng lỗi: %v", err)
		return
	}
	trayOn = true
}

func trayShowMsg(infoTitle, info string) {
	<-uiReady
	trayMu.Lock()
	defer trayMu.Unlock()
	nid := notifyIconData{Size: uint32(unsafe.Sizeof(notifyIconData{})), Wnd: hostWnd, ID: 1,
		Flags: 0x1 | 0x2 | 0x4 | 0x10, CallbackMessage: wmTray, Icon: appIconSm, InfoFlags: 0x1}
	title := appName
	if slot > 1 {
		title += fmt.Sprintf(" #%d", slot)
	}
	copyU16(nid.Tip[:], title+" — bấm để mở (hoặc TAB trong game)")
	copyU16(nid.InfoTitle[:], infoTitle)
	copyU16(nid.Info[:], info)
	op := uintptr(0) // NIM_ADD
	if trayOn {
		op = 1 // NIM_MODIFY
	}
	r, _, err := pShellNotifyIconW.Call(op, uintptr(unsafe.Pointer(&nid)))
	if r == 0 {
		logf("tray: NIM_ADD failed: %v", err)
		return
	}
	trayOn = true
}

func trayHide() {
	trayMu.Lock()
	defer trayMu.Unlock()
	if !trayOn {
		return
	}
	nid := notifyIconData{Size: uint32(unsafe.Sizeof(notifyIconData{})), Wnd: hostWnd, ID: 1}
	pShellNotifyIconW.Call(2, uintptr(unsafe.Pointer(&nid))) // NIM_DELETE
	trayOn = false
}

// setWindowIcon: icon cửa sổ Edge = icon app.
func setWindowIcon(h uintptr) {
	if appIcon != 0 {
		pSendMessageW.Call(h, WM_SETICON, 1, appIcon)
	}
	if appIconSm != 0 {
		pSendMessageW.Call(h, WM_SETICON, 0, appIconSm)
	}
}

var _ = draw.Src

/* ---------- Hook bàn phím: TAB mở/ẩn app, game không nhận phím TAB ---------- */

var (
	pSetWindowsHookExW = user32.NewProc("SetWindowsHookExW")
	pCallNextHookEx    = user32.NewProc("CallNextHookEx")
	pUnhookHook        = user32.NewProc("UnhookWindowsHookEx")
	pPostThreadMsg     = user32.NewProc("PostThreadMessageW")
	pAsyncKey          = user32.NewProc("GetAsyncKeyState")
	hookGame, hookApp  atomic.Bool
	gameHWND           atomic.Uint64
	gamePID            atomic.Uint32
	hookThread         atomic.Uint32
	hookRestartAt      time.Time
	hookRestartN       int
	hookStuckUntil     time.Time
	tabLastEv          time.Time
	keyHookCB          uintptr
	tabDown, escDown   bool
	prtDown            bool
	keyHook            uintptr
)

type kbdLL struct {
	VK    uint32
	Scan  uint32
	Flags uint32
	Time  uint32
	Extra uintptr
}

func keyHookProc(code, wp, lp uintptr) uintptr {
	if int32(code) == 0 {
		k := *(**kbdLL)(unsafe.Pointer(&lp))
		if k.Extra == hookProbeTag { // z70: phím thử của app (xem hook còn sống không) → nhận rồi nuốt, không ai thấy
			hookProbeAck.Store(time.Now().UnixNano())
			return 1
		}
		if k.Flags&0x10 == 0 { // 8/12: phím voice chat (chỉ xem, không nuốt phím)
			switch wp {
			case 0x0100, 0x0104:
				vcKey(k.VK, true)
				mmKey(uint32(k.VK), true)
				if k.VK == 0x2C || (k.VK == 0x53 && keyIsDown(0x10) && (keyIsDown(0x5B) || keyIsDown(0x5C))) || (k.VK == 0x70 && keyIsDown(0x12)) { // PrintScreen · Win+Shift+S · Alt+F1 (NVIDIA)
					mmCapture() // 11/12: người chơi chụp màn hình → ảnh có cả bản đồ tròn
				}
			case 0x0101, 0x0105:
				vcKey(k.VK, false)
				mmKey(uint32(k.VK), false)
			}
		}
		// phím TAB giả do app bấm cho game (mở bảng trạng thái của game) → cho đi qua
		if k.VK == VK_TAB && k.Flags&0x10 != 0 && gameTabPass.Load() { // LLKHF_INJECTED
			r, _, _ := pCallNextHookEx.Call(keyHook, code, wp, lp)
			return r
		}
		// 6/12: bảng TAB của game đang mở (từ nút BẢNG TAB TRONG GAME) → TAB = ĐÓNG HẾT (app + bảng của game).
		// ESC vào game / Alt+Tab → người chơi tự xử lý, bỏ trạng thái này.
		if (!hookApp.Load() && k.VK == VK_ESCAPE && k.Flags&0x10 == 0 && (wp == 0x0100 || wp == 0x0104)) || (k.VK == VK_TAB && k.Flags&0x20 != 0) {
			gameTabOpen.Store(false)
		}
		if gameTabOpen.Load() && gameTabStale() {
			gameTabOpen.Store(false)
		}
		if gameTabPassUp && k.VK == VK_TAB && k.Flags&0x10 == 0 && (wp == 0x0101 || wp == 0x0105) {
			gameTabPassUp = false
			r, _, _ := pCallNextHookEx.Call(keyHook, code, wp, lp)
			return r
		}
		// app đang ẩn + bảng game đang mở → nuốt TAB, app tự đóng bảng của game (nếu người chơi đã tự đóng bằng Back thì mở app)
		if k.VK == VK_TAB && k.Flags&0x10 == 0 && k.Flags&0x20 == 0 && (wp == 0x0100 || wp == 0x0104) && !tabDown && !hookApp.Load() && gameTabOpen.Load() && (hookGame.Load() || tabFgIsGame()) {
			tabDown = true
			tabLastEv = time.Now()
			go tabPress()
			return 1
		}
		// ESC khi app đang mở: app tự xử lý (ẩn app); không cho trình duyệt nhận ESC
		// (ESC làm Edge thoát toàn màn hình → giao diện vỡ).
		if k.VK == VK_ESCAPE && hookApp.Load() {
			switch wp {
			case 0x0100, 0x0104:
				if !escDown {
					escDown = true
					if aiOnly.Load() {
						go aiOnlyOff()
					} else if xsOnly.Load() {
						go xsOnlyOff() // z111: ESC ở bảng xổ số
					} else {
						logf("app: phím ESC → đóng app")
						go tabCloseBoth() // 9/12: ESC ẩn app → đóng luôn bảng TAB của game phía sau
					}
				}
			case 0x0101, 0x0105:
				escDown = false
			}
			return 1
		}
		// PrintScreen khi app đang hiện: tự mở khung chụp vùng của Windows (ảnh có cả giao diện app,
		// lưu vào bộ nhớ tạm). Windows không tự mở được khi app toàn màn hình đang nằm trên cùng.
		if k.VK == 0x2C && hookApp.Load() { // VK_SNAPSHOT
			switch wp {
			case 0x0100, 0x0104:
				prtDown = true
			case 0x0101, 0x0105:
				prtDown = false
				go shellOpen("ms-screenclip:")
			}
			return 1
		}
		// Alt+Tab / phím Windows khi app đang ở trước → app nhường chỗ ngay (phím vẫn chuyển tiếp cho Windows)
		if (wp == 0x0100 || wp == 0x0104) && hookApp.Load() && ((k.VK == VK_TAB && k.Flags&0x20 != 0) || k.VK == 0x5B || k.VK == 0x5C) {
			go tabYieldNow("Alt+Tab / phím Windows")
		}
		// bỏ qua Alt+Tab (LLKHF_ALTDOWN); Ctrl+Tab / Shift+Tab vẫn tính là TAB
		// Phím nhả / phím lặp của 1 lần nhấn TAB đã bị nuốt thì cũng nuốt luôn — kể cả khi cửa sổ đang
		// đổi giữa app và game (trước đây game đôi khi nhận được phím nhả TAB → bật bảng TAB của game).
		if k.VK == VK_TAB && tabDown && time.Since(tabLastEv) > 800*time.Millisecond && (wp == 0x0100 || wp == 0x0104) {
			tabDown = false // mất phím nhả (hiếm) → coi đây là lần nhấn mới, không kẹt TAB
		}
		// 7.9.117: đang giữ Alt (Alt+Tab) → không bao giờ nuốt, bỏ luôn trạng thái "TAB đang giữ" (tránh kẹt không Alt+Tab được)
		if k.VK == VK_TAB && k.Flags&0x20 != 0 {
			tabDown = false
			r, _, _ := pCallNextHookEx.Call(keyHook, code, wp, lp)
			return r
		}
		if k.VK == VK_TAB && tabDown {
			tabLastEv = time.Now()
			if wp == 0x0101 || wp == 0x0105 {
				tabDown = false
			}
			return 1
		}
		if k.VK == VK_TAB && k.Flags&0x20 == 0 && !srvLocked() && (hookGame.Load() || hookApp.Load() || tabFgIsGame() || tabFgIsOwn()) {
			switch wp {
			case 0x0100, 0x0104: // WM_KEYDOWN, WM_SYSKEYDOWN
				if !tabDown {
					tabDown = true
					tabLastEv = time.Now()
					tabLate.Store(0)
					if lag, _, _ := pGetTickCount.Call(); uint32(lag)-k.Time > 150 && uint32(lag)-k.Time < 10000 {
						d := uint32(lag) - k.Time
						tabLate.Store(int64(d)) // z207: tabOpenBoth chờ xem game đã tự mở bảng chưa rồi mới bấm TAB cho game
						if d > 200 {
							go logf("keyboard hook: TAB tới trễ %dms (game có thể đã nhận TAB)", d)
						}
					}
					go tabPress() // 9/12: 1 lần TAB = mở cả bảng game + app, hoặc đóng cả hai
				}
			case 0x0101, 0x0105: // WM_KEYUP, WM_SYSKEYUP
				tabDown = false
			}
			return 1 // nuốt phím: game không thấy TAB
		}
	}
	r, _, _ := pCallNextHookEx.Call(keyHook, code, wp, lp)
	return r
}

// tabFgIsOwn: z70 — app đang mở (TAB) và cửa sổ trước mặt là app / cửa sổ phụ của app. Cờ hookApp chỉ cập nhật mỗi 150 ms:
// bấm TAB ngay sau khi app vừa hiện thì phím lọt vào app (không đóng được, Windows ghi TAB đang giữ → tưởng hook bị gỡ → cài lại
// → trong lúc cài lại phím TAB lọt vào game → bảng game và app lệch nhau). Kiểm tra trực tiếp, chạy được trong hook.
func tabFgIsOwn() bool {
	if !tabOnA.Load() && !tabBusy.Load() {
		return false
	}
	fg := foreground()
	if fg == 0 {
		return false
	}
	var app uintptr
	if appMu.TryLock() {
		app = appHWND
		appMu.Unlock()
	}
	return (app != 0 && fg == app) || isOwnWindow(fg)
}

// tabFgIsGame: cửa sổ đang trước mặt thuộc tiến trình game (kể cả khi game vừa tạo lại cửa sổ,
// chưa kịp tới lần kiểm tra 150ms) — kiểm tra nhanh, chạy được trong hook.
func tabFgIsGame() bool {
	fg := foreground()
	if fg == 0 {
		return false
	}
	if gameHWND.Load() != 0 && uint64(fg) == gameHWND.Load() {
		return true
	}
	pid := gamePID.Load()
	return pid != 0 && windowPID(fg) == pid
}

// hookWatch: Windows có thể âm thầm gỡ hook bàn phím (máy giật / game chiếm CPU) → game lại nhận TAB.
// Thấy Windows ghi phím TAB đang giữ (hook còn sống thì phím đã bị nuốt) → z70: KHÔNG đoán nữa mà bấm 1 phím thử (mã 0x88, không
// game nào dùng, có dấu riêng): hook nhận được trong 0,3 giây = còn sống → thôi; không nhận được = bị gỡ thật → cài hook mới
// TRƯỚC rồi mới gỡ hook cũ (không có khe hở cho TAB lọt vào game). Trước đây đoán nhầm lúc bấm TAB liên tục → cài lại liên tục
// → mỗi lần cài lại TAB lọt vào game → bảng game và app lệch nhau, phải chờ ~1 giây.
const hookProbeTag = 0x564E5554 // "VNUT"

var (
	hookProbeAck atomic.Int64
	hookProbing  atomic.Bool
	hookPassLog  time.Time
)

func hookWatch() {
	if keyHook == 0 || tabDown || !hookGame.Load() || gameTabPass.Load() || gameTabPassUp {
		return
	}
	r, _, _ := pAsyncKey.Call(VK_TAB)
	if r&0x8000 == 0 {
		return
	}
	if a, _, _ := pAsyncKey.Call(0x12); a&0x8000 != 0 { // 9/12: đang giữ Alt (Alt+Tab) → TAB đi qua là đúng, không phải hook bị gỡ
		return
	}
	if time.Since(hookRestartAt) < 2*time.Second || !hookProbing.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer hookProbing.Store(false)
		t0 := time.Now().UnixNano()
		in := keyInput{Type: 1, VK: 0x88, Extra: hookProbeTag}
		pSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
		in.Flags = 2 // KEYEVENTF_KEYUP
		pSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
		for i := 0; i < 30; i++ {
			if hookProbeAck.Load() >= t0 {
				onUI(func() {
					if time.Since(hookPassLog) > 30*time.Second {
						hookPassLog = time.Now()
						fg := foreground()
						logf("keyboard hook: vẫn sống (phím thử tới sau %dms) — TAB lọt qua lúc cửa sổ trước là %s", (time.Now().UnixNano()-t0)/1e6, className(fg))
					}
				})
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		onUI(hookReinstall)
	}()
}

// hookReinstall: cài hook mới trước, gỡ hook cũ sau (trên luồng giao diện)
func hookReinstall() {
	hookRestartAt = time.Now()
	old, oldT := keyHook, hookThread.Load()
	logf("keyboard hook: Windows đã gỡ thật (phím thử không tới) — cài hook mới")
	go keyHookThread()
	go func() {
		for i := 0; i < 50 && keyHook == old; i++ {
			time.Sleep(10 * time.Millisecond)
		}
		if old != 0 {
			pUnhookHook.Call(old)
		}
		if oldT != 0 && oldT != hookThread.Load() {
			pPostThreadMsg.Call(uintptr(oldT), 0x0012, 0, 0) // WM_QUIT luồng hook cũ
		}
	}()
}

// keyHookThread: hook chạy trên luồng riêng chỉ để bơm tin nhắn — luồng bận việc khác quá lâu
// thì Windows sẽ âm thầm gỡ hook (và game lại nhận được phím TAB).
func keyHookThread() {
	runtime.LockOSThread()
	// 7.9.192: luồng hook ưu tiên cao nhất — game chiếm hết CPU làm luồng này chạy trễ, Windows hết giờ chờ hook
	// thì tự cho phím TAB đi tiếp vào game (vừa bật app vừa bật bảng TAB của game).
	pSetThreadPriority.Call(^uintptr(1), 15) // GetCurrentThread() = -2, THREAD_PRIORITY_TIME_CRITICAL
	if keyHookCB == 0 {
		keyHookCB = syscall.NewCallback(keyHookProc)
	}
	h, _, err := pSetWindowsHookExW.Call(13, keyHookCB, hInst, 0) // WH_KEYBOARD_LL
	if h == 0 {
		logf("keyboard hook: %v — dùng phím tắt thường", err)
		return
	}
	keyHook = h
	tid, _, _ := pGetCurrentThreadId.Call()
	hookThread.Store(uint32(tid))
	logf("keyboard hook: ok")
	if splashOnce.CompareAndSwap(false, true) { // 7/12: chỉ lần cài hook đầu tiên — cài lại hook (Windows gỡ) không hiện lại popup mở app
		go func() { time.Sleep(300 * time.Millisecond); splashShow() }()
	}
	var msg MSG
	for {
		r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

var (
	pSetThreadPriority = kernel32.NewProc("SetThreadPriority")
	pSetPriorityClass  = kernel32.NewProc("SetPriorityClass")
	pGetTickCount      = kernel32.NewProc("GetTickCount")
)

var (
	pCreatePopupMenu = user32.NewProc("CreatePopupMenu")
	pAppendMenuW     = user32.NewProc("AppendMenuW")
	pTrackPopupMenu  = user32.NewProc("TrackPopupMenu")
	pDestroyMenu     = user32.NewProc("DestroyMenu")
)

// trayMenu: chuột phải vào biểu tượng ở khay → Mở app / Thoát app.
func trayMenu(h uintptr) {
	m, _, _ := pCreatePopupMenu.Call()
	if m == 0 {
		go trayOpenApp()
		return
	}
	defer pDestroyMenu.Call(m)
	pAppendMenuW.Call(m, 0, 1, uintptr(unsafe.Pointer(u16(T("Mở Overlay Vietnam Ultra")))))
	pAppendMenuW.Call(m, 0x800, 0, 0) // MF_SEPARATOR
	pAppendMenuW.Call(m, 0, 2, uintptr(unsafe.Pointer(u16(T("Thoát app")))))
	var pt struct{ X, Y int32 }
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	pSetForegroundWindow.Call(h)                                                                    // để menu tự đóng khi bấm ra ngoài
	r, _, _ := pTrackPopupMenu.Call(m, 0x0100|0x0002|0x0020, uintptr(pt.X), uintptr(pt.Y), 0, h, 0) // TPM_RETURNCMD|TPM_RIGHTBUTTON|TPM_BOTTOMALIGN
	switch r {
	case 1:
		go trayOpenApp()
	case 2:
		logf("khay: người chơi chọn Thoát app")
		go appQuit()
	}
}
