//go:build windows

package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

/* ---------- Tìm cửa sổ app (Edge --app) ---------- */

var (
	appMu   sync.Mutex
	appHWND uintptr
)

func appTitleMatch(t string) bool {
	if !strings.HasPrefix(t, "VNUT Auto Nu") && !strings.HasPrefix(t, "Overlay Vietnam Ultra") { // 8/12: tên mới (vẫn nhận tên cũ)
		return false
	}
	if slot > 1 {
		return strings.Contains(t, fmt.Sprintf(" #%d", slot))
	}
	return !strings.Contains(t, " #")
}

// findAppWindow: cửa sổ Edge của app (theo pid trình duyệt, hoặc theo tiêu đề).
func findAppWindow() uintptr {
	appMu.Lock()
	h := appHWND
	appMu.Unlock()
	if h != 0 && isWindow(h) {
		return h
	}
	var byPid, byTitle uintptr
	enumWindows(func(w uintptr) bool {
		if className(w) != "Chrome_WidgetWin_1" {
			return true
		}
		t := windowText(w)
		if t == "" {
			return true
		}
		if browserPID != 0 && int(windowPID(w)) == browserPID && byPid == 0 {
			byPid = w
		}
		if appTitleMatch(t) && byTitle == 0 {
			byTitle = w
		}
		return true
	})
	h = byPid
	if h == 0 {
		h = byTitle
	}
	if h != 0 {
		appMu.Lock()
		appHWND = h
		appMu.Unlock()
	}
	return h
}

var (
	pEnumChildWindows = user32.NewProc("EnumChildWindows")
	childCB           uintptr
	childFn           func(h uintptr) bool
	childMu           sync.Mutex
)

func init() {
	childCB = syscall.NewCallback(func(h, _ uintptr) uintptr {
		if childFn != nil && childFn(h) {
			return 1
		}
		return 0
	})
}

// contentRect: vùng trang web (cửa sổ con Chrome_RenderWidgetHostHWND) trên màn hình.
func contentRect(parent uintptr) (RECT, bool) {
	childMu.Lock()
	defer childMu.Unlock()
	var best RECT
	var area int32
	childFn = func(h uintptr) bool {
		if className(h) == "Chrome_RenderWidgetHostHWND" {
			if r, ok := windowRect(h); ok && r.W()*r.H() > area {
				best, area = r, r.W()*r.H()
			}
		}
		return true
	}
	pEnumChildWindows.Call(parent, childCB, 0)
	childFn = nil
	return best, area > 0
}

/* ---------- Bỏ thanh tiêu đề: chỉ cho hiện phần trang web ---------- */

var (
	frameMu    sync.Mutex
	lastRegion RECT // vùng đã cắt (toạ độ trong cửa sổ)
	lastMetric hostMsg
	haveMetric bool
	revealed   bool
	revealOnce sync.Once
)

func applyFrameless(why string) bool {
	if wvMode {
		return true
	}
	h := findAppWindow()
	if h == 0 {
		return false
	}
	wr, ok := windowRect(h)
	if !ok {
		return false
	}
	var reg RECT
	if cr, ok := contentRect(h); ok {
		reg = RECT{cr.Left - wr.Left, cr.Top - wr.Top, cr.Right - wr.Left, cr.Bottom - wr.Top}
	} else {
		frameMu.Lock()
		m, have := lastMetric, haveMetric
		frameMu.Unlock()
		if !have || m.DPR <= 0 {
			return false
		}
		k := m.DPR
		top := (m.OH - m.IH) * k
		left := (m.OW - m.IW) / 2 * k
		if m.MT != nil {
			top = *m.MT * k
		}
		if m.ML != nil {
			left = *m.ML * k
		}
		// GetWindowRect có viền vô hình; screenX của trình duyệt thì không → bù phần chênh.
		ox := float64(wr.W()) - m.OW*k
		bx := int32(math.Max(0, ox/2))
		reg = RECT{bx + int32(math.Round(left)), int32(math.Round(top)), bx + int32(math.Round(left+m.IW*k)), int32(math.Round(top + m.IH*k))}
	}
	if reg.W() < 50 || reg.H() < 50 {
		return false
	}
	frameMu.Lock()
	same := reg == lastRegion
	frameMu.Unlock()
	if !same || why == "force" {
		rg, _, _ := pCreateRectRgn.Call(uintptr(reg.Left), uintptr(reg.Top), uintptr(reg.Right), uintptr(reg.Bottom))
		pSetWindowRgn.Call(h, rg, 1)
		frameMu.Lock()
		lastRegion = reg
		frameMu.Unlock()
		logf("frameless[%s]: win=%v region=%v", why, wr, reg)
		noFrameDecor(h)
	}
	return true
}

func noFrameDecor(h uintptr) {
	pref := uint32(1) // DWMWCP_DONOTROUND
	pDwmSetWindowAttribute.Call(h, 33, uintptr(unsafe.Pointer(&pref)), 4)
	none := uint32(0xFFFFFFFE) // DWMWA_COLOR_NONE
	pDwmSetWindowAttribute.Call(h, 34, uintptr(unsafe.Pointer(&none)), 4)
	setWindowIcon(h)
}

func onMetrics(s *session, m hostMsg) {
	if s != nil && s.wv {
		revealOnce.Do(func() { revealWindow("metrics") })
		pageReboot() // z79: trang vừa tải lại giữa chừng (tiến trình vẽ chết) → gửi lại trạng thái đang mở / server
		return
	}
	frameMu.Lock()
	lastMetric, haveMetric = m, true
	frameMu.Unlock()
	logf("metrics: inner=%.0fx%.0f outer=%.0fx%.0f dpr=%.3f", m.IW, m.IH, m.OW, m.OH, m.DPR)
	if applyFrameless("metrics") {
		revealOnce.Do(func() { revealWindow("metrics") })
	}
}

// watchFrame chạy định kỳ: Edge đôi khi đặt lại vùng cửa sổ → cắt lại.
func watchFrame() {
	h := findAppWindow()
	if h == 0 || !isVisible(h) || isIconic(h) {
		return
	}
	applyFrameless("watch")
}

/* ---------- Ẩn ngoài màn hình tới khi tool sẵn sàng, rồi hiện đúng chỗ cũ ---------- */

func offscreenPos() (int32, int32) { return -32000, -32000 }

func keepOffscreen(d time.Duration) {
	go func() {
		end := time.Now().Add(d)
		for time.Now().Before(end) && !isRevealed() {
			time.Sleep(60 * time.Millisecond)
			h := findAppWindow()
			if h == 0 {
				continue
			}
			r, _ := windowRect(h)
			if r.Left > -20000 && !isRevealed() {
				setPos(h, 0, -32000, -32000, 0, 0, SWP_NOSIZE|SWP_NOZORDER|SWP_NOACTIVATE)
				logf("reveal: pushed early window off-screen")
			}
		}
	}()
}

func isRevealed() bool {
	frameMu.Lock()
	defer frameMu.Unlock()
	return revealed
}

func revealFallback(d time.Duration) {
	go func() {
		time.Sleep(d)
		if !isRevealed() && findAppWindow() != 0 {
			revealOnce.Do(func() { revealWindow("timeout") })
		}
	}()
}

func posFile() string { return filepath.Join(dataDir, "winpos.txt") }

func revealTarget(h uintptr) (int32, int32) {
	r, _ := windowRect(h)
	var x, y int32
	if b, err := os.ReadFile(posFile()); err == nil {
		if n, _ := fmt.Sscanf(string(b), "%d %d", &x, &y); n == 2 {
			if _, ok := monitorAt(x+40, y+20); ok {
				return x, y
			}
		}
	}
	w := primaryWork()
	return w.Left + (w.W()-r.W())/2, w.Top + (w.H()-r.H())/2
}

// revealWindow: tool đã sẵn sàng. Từ 4.1.2 app không hiện cửa sổ riêng nữa:
// cửa sổ ẩn, chỉ hiện khi nhấn TAB trong game (hoặc bấm biểu tượng ở khay).
func revealWindow(why string) {
	h := findAppWindow()
	frameMu.Lock()
	revealed = true
	frameMu.Unlock()
	if instMode.Load() {
		instDone()
	} else {
		splashClose()
	} // 8/12: lần đầu cài → báo xong rồi mới đóng
	if h == 0 {
		return
	}
	pShowWindow.Call(h, SW_HIDE)
	x, y := revealTarget(h)
	setPos(h, 0, x, y, 0, 0, SWP_NOSIZE|SWP_NOZORDER|SWP_NOACTIVATE|SWP_HIDEWINDOW)
	ovMu.Lock()
	appHidden = true
	ovMu.Unlock()
	if false { // 7/12: bỏ thông báo "đã sẵn sàng" lúc khởi động
		trayShowMsg("Overlay Vietnam Ultra đã sẵn sàng", "Vào server Viet Nam Ultra rồi nhấn TAB để mở app. App chỉ hoạt động trong server Viet Nam Ultra.")
	}
	go trayIcon() // 11/12: vẫn có biểu tượng ở khay (không thông báo) — bấm vào: chưa ở trong server thì mở launcher
	go func() {
		time.Sleep(800 * time.Millisecond)
		if s := currentSession(); s != nil && !tabIsOn() {
			tabPrepare(s, h, tabArea(h))
		}
	}()
	logf("reveal(%s): app sẵn sàng (ẩn ở khay) — mở app mất %s", why, time.Since(started).Round(10*time.Millisecond))
}

func saveWindowPos() {
	h := findAppWindow()
	if h == 0 || !isRevealed() || tabIsOn() {
		return
	}
	r, ok := windowRect(h)
	if !ok || r.Left < -10000 || isIconic(h) {
		return
	}
	if _, ok := monitorAt(r.Left+40, r.Top+20); !ok {
		return
	}
	_ = os.WriteFile(posFile(), []byte(fmt.Sprintf("%d %d %d %d", r.Left, r.Top, r.W(), r.H())), 0o644)
}

/* ---------- Kéo / thu nhỏ / nháy ---------- */

var dragFrom RECT

func dragStart() {
	if h := findAppWindow(); h != 0 {
		dragFrom, _ = windowRect(h)
	}
}

func dragMove(dx, dy, dpr float64) {
	h := findAppWindow()
	if h == 0 || tabIsOn() {
		return
	}
	if dpr <= 0 {
		dpr = 1
	}
	x := dragFrom.Left + int32(math.Round(dx*dpr))
	y := dragFrom.Top + int32(math.Round(dy*dpr))
	setPos(h, 0, x, y, 0, 0, SWP_NOSIZE|SWP_NOZORDER|SWP_NOACTIVATE)
	go func() { time.Sleep(400 * time.Millisecond); saveWindowPos() }()
}

func appMinimize() {
	if tabIsOn() {
		tabToggle(false)
		return
	}
	if h := findAppWindow(); h != 0 {
		pShowWindow.Call(h, SW_HIDE)
		return
	}
	if overlayMode() {
		toggleApp()
		return
	}
	if h := findAppWindow(); h != 0 {
		pShowWindow.Call(h, SW_MINIMIZE)
	}
}

type flashInfo struct {
	Size    uint32
	Hwnd    uintptr
	Flags   uint32
	Count   uint32
	Timeout uint32
}

func flashWindow() {
	h := findAppWindow()
	if h == 0 || foreground() == h {
		return
	}
	fi := flashInfo{Size: uint32(unsafe.Sizeof(flashInfo{})), Hwnd: h, Flags: 0x2 | 0xC, Count: 3} // TRAY|TIMERNOFG
	pFlashWindowEx.Call(uintptr(unsafe.Pointer(&fi)))
}

/* ---------- Ẩn/hiện Taskbar ---------- */

var (
	tbMu     sync.Mutex
	tbHidden bool
)

func setTaskbarHidden(hide bool) {
	tbMu.Lock()
	defer tbMu.Unlock()
	if hide == tbHidden {
		return
	}
	cmd := uintptr(SW_SHOWNA)
	if hide {
		cmd = SW_HIDE
	}
	for _, c := range []string{"Shell_TrayWnd", "Shell_SecondaryTrayWnd"} {
		enumWindows(func(w uintptr) bool {
			if className(w) == c {
				pShowWindow.Call(w, cmd)
			}
			return true
		})
	}
	tbHidden = hide
}

func restoreTaskbar() { setTaskbarHidden(false) }

/* ---------- F4: hiện app nổi trên game ---------- */

var (
	ovMu      sync.Mutex
	ovMode    bool // app đang nổi trên game (F4)
	appHidden bool // app đang ẩn xuống khay (F4 lần 2)
)

func overlayMode() bool { ovMu.Lock(); defer ovMu.Unlock(); return ovMode }

func endAppOverlay() {
	ovMu.Lock()
	was := ovMode
	ovMode = false
	ovMu.Unlock()
	if !was {
		return
	}
	setTaskbarHidden(false)
	if h := findAppWindow(); h != 0 {
		setPos(h, HWND_NOTOPMOST, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE)
	}
}

// toggleApp: F4 trong game. Đang nổi → ẩn xuống khay, quay lại game. Chưa nổi → hiện trên game.
func toggleApp() {
	if tabIsOn() {
		tabToggle(false)
	}
	h := findAppWindow()
	if h == 0 {
		return
	}
	ovMu.Lock()
	on := ovMode
	ovMu.Unlock()
	if on {
		endAppOverlay()
		pShowWindow.Call(h, SW_HIDE)
		ovMu.Lock()
		appHidden = true
		ovMu.Unlock()
		trayShow()
		if g := findGameWindow(); g != 0 {
			forceForeground(g)
		}
		logf("F4: hide app")
		return
	}
	trayHide()
	ovMu.Lock()
	ovMode, appHidden = true, false
	ovMu.Unlock()
	setTaskbarHidden(true)
	if isIconic(h) {
		pShowWindow.Call(h, SW_RESTORE)
	} else {
		pShowWindow.Call(h, SW_SHOW)
	}
	setPos(h, HWND_TOP, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_SHOWWINDOW)
	forceForeground(h)
	logf("F4: show app (nổi trên game, hiện chuột)")
}

// trayOpenApp: bấm biểu tượng ở khay → mở lại app như cửa sổ thường.
func trayOpenApp() {
	logf("tray: open app")
	if srvLocked() { // 7.9.128: chỉ mở được khi đang ở trong server Viet Nam Ultra
		// 11/12: chưa ở trong server (đã thoát game…) → bấm app = mở LAUNCHER để vào game (trước đây chỉ hiện thông báo)
		if openLauncher() {
			return
		}
		trayShowMsg("App chỉ mở được trong server Viet Nam Ultra", "Vào server Viet Nam Ultra rồi nhấn TAB để mở app.")
		return
	}
	tabToggle(true)
}

// openLauncher: mở cửa sổ launcher (đang mở sẵn thì launcher tự đưa lên trước)
func openLauncher() bool {
	self, err := os.Executable()
	if err != nil {
		return false
	}
	c := exec.Command(self, "--launcher")
	c.Dir = filepath.Dir(self)
	if err := c.Start(); err != nil {
		logf("mở launcher lỗi: %v", err)
		return false
	}
	pAllowSetForegroundWindow.Call(uintptr(c.Process.Pid))
	logf("mở cửa sổ launcher (pid %d)", c.Process.Pid)
	return true
}

// checkAppOverlay: người chơi chuyển sang app khác (không phải game, không phải app) → bỏ chế độ nổi.
func checkAppOverlay() {
	if !overlayMode() || tabIsOn() {
		return
	}
	fg := foreground()
	h := findAppWindow()
	if fg == 0 || fg == h || isOwnWindow(fg) {
		return
	}
	if isGameProcess(windowPID(fg)) {
		return
	}
	endAppOverlay()
}

// Khi giữ phím H: app đang nổi trên game thì tạm ẩn để game nhận phím.
var keysHid bool

func hideAppForKeys() {
	keysHid = false
	if tabIsOn() {
		tabToggle(false)
	}
	if overlayMode() {
		if h := findAppWindow(); h != 0 {
			endAppOverlay()
			pShowWindow.Call(h, SW_HIDE)
			keysHid = true
		}
	}
}

// Sau khi giữ phím: app đã bị ẩn thì để ở khay (F4 để mở lại), không chen lên trên game.
func restoreAfterKeys() {
	if keysHid {
		keysHid = false
		ovMu.Lock()
		appHidden = true
		ovMu.Unlock()
	}
}

// checkTab: đang mở app (TAB) mà người chơi chuyển hẳn sang app khác (quá 1,5 giây) → ẩn app.
// Công cụ chụp màn hình / Game Bar / khay hệ thống ở trước thì giữ nguyên để chụp được.
var tabAwaySince time.Time
var fixingFS atomic.Bool
var capLowered bool
var capSeenAt, capPlacedAt time.Time

func checkTab() {
	tabState.Lock()
	on, since := tabState.on, tabState.since
	tabState.Unlock()
	if !on {
		return
	}
	if time.Since(since) < 2*time.Second {
		tabFgCheck(foreground())
		return
	}
	// app đang hiện mà không còn toàn màn hình (Edge tự thoát) → phóng lại
	if h := findAppWindow(); h != 0 && isVisible(h) && !fixingFS.Load() && !tabYielded.Load() {
		mon := tabAreaNow(h)
		if r, ok := windowRect(h); ok && (r.W() < mon.W()-4 || r.H() < mon.H()-4 || (tabIsWindowed(mon, h) && (abs32(r.Left-mon.Left) > 4 || abs32(r.Top-mon.Top) > 4 || abs32(r.W()-mon.W()) > 4 || abs32(r.H()-mon.H()) > 4))) {
			fixingFS.Store(true)
			go func() {
				defer fixingFS.Store(false)
				if s := currentSession(); s != nil && tabIsOn() {
					fsState.Lock()
					fsState.ready = false
					fsState.Unlock()
					tabPrepare(s, h, mon)
					setPos(h, HWND_TOP, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_SHOWWINDOW)
					logf("tab: đặt lại cỡ app theo %v", mon)
				}
			}()
		}
	}
	fg := foreground()
	// Công cụ chụp màn hình (Win+Shift+S, PrintScreen, Snipping Tool...) đang mở → bỏ "luôn nằm trên"
	// để khung chọn vùng chụp nằm trên app; chụp xong thì app nằm trên lại.
	if h := findAppWindow(); h != 0 {
		capNow := fg != 0 && isCaptureTool(fg)
		if capNow { // 6/12: thanh Taskbar không phải công cụ chụp — không hạ app (trước đây đặt app dưới Taskbar làm app thành "luôn nằm trên", đè cả cửa sổ kéo sang)
			switch className(fg) {
			case "Shell_TrayWnd", "Shell_SecondaryTrayWnd", "NotifyIconOverflowWindow", "TopLevelWindowForOverflowXamlIsland":
				capNow = false
			}
		}
		if capNow {
			capSeenAt = time.Now()
		}
		if capNow && (!capLowered || time.Since(capPlacedAt) > 400*time.Millisecond) {
			// 7.9.198: máy nhiều màn hình — công cụ chụp tạo MỖI MÀN HÌNH một khung tối. Trước đây app chỉ nằm dưới khung
			// đang được chọn (thường ở màn hình kia) → vẫn đè lên khung của màn hình có app → không kéo chọn vùng được.
			// Giờ app nằm dưới khung THẤP NHẤT của công cụ chụp (dưới mọi khung chụp), làm lại liên tục khi khung mới hiện ra.
			first := !capLowered
			capLowered, capPlacedAt = true, time.Now()
			after := capLowestWindow(fg)
			if first {
				setPos(h, HWND_NOTOPMOST, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE)
			}
			setPos(h, after, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE)
			// đặt sau một khung "luôn nằm trên" thì Windows tự biến app thành "luôn nằm trên" → gỡ ngay, vẫn giữ chỗ dưới khung chụp
			if ex, _, _ := pGetWindowLongPtrW.Call(h, ^uintptr(19)); ex&WS_EX_TOPMOST != 0 {
				setPos(h, HWND_NOTOPMOST, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE)
			}
			if first {
				logf("tab: công cụ chụp màn hình đang mở → hạ app xuống dưới mọi khung chụp")
			}
		} else if !capNow && capLowered && tabYielded.Load() && time.Since(capSeenAt) > 4*time.Second {
			// chụp xong mà người chơi đang ở app khác → app thôi "luôn nằm trên", nằm dưới cửa sổ đang dùng
			capLowered = false
			setPos(h, HWND_NOTOPMOST, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE)
			if fg != 0 && fg != h && !isOwnWindow(fg) {
				setPos(h, fg, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE)
			}
		} else if !capNow && capLowered && !tabYielded.Load() && time.Since(capSeenAt) > 4*time.Second && (fg == h || isGameProcess(windowPID(fg))) {
			// 7.9.198: chờ 4 giây sau lần cuối thấy công cụ chụp — khung chụp của Windows 11 nhả/nhận lại focus liên tục
			// lúc đang kéo chọn vùng; trước đây app bị đẩy lên trên ngay → che mất khung chụp, không chụp được.
			capLowered = false
			setPos(h, HWND_TOP, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE)
		}
	}
	tabFgCheck(fg)
}

// tabFgCheck: gọi mỗi khi cửa sổ đang dùng thay đổi (bắt sự kiện Windows ngay lập tức + kiểm tra định kỳ).
func tabFgCheck(fg uintptr) {
	if !tabIsOn() {
		return
	}
	// Người chơi chuyển sang app khác (Discord, trình duyệt...) → app VNUT nhường chỗ: hết nằm trên cùng,
	// nằm ngay dưới app kia để dùng app kia bình thường. Quay lại app VNUT (bấm vào / Taskbar / TAB) → nằm trên lại.
	h := findAppWindow()
	if h == 0 || !isVisible(h) || fg == 0 {
		return
	}
	tabFgLog(fg, h)
	if isCaptureTool(fg) || isSwitcher(fg) { // 6/12: bảng Alt+Tab đang mở → không đổi thứ tự cửa sổ (Windows sẽ huỷ bảng)
		return
	}
	if fg == h || isOwnWindow(fg) {
		if tabYielded.Load() && !tabBackPending.Swap(true) {
			// 7.2.1: chỉ nằm trên lại khi app ở trước THẬT (giữ ~0,35 giây) — lúc Alt+Tab Windows có thể
			// trả app lên trước trong chớp mắt rồi mới chuyển sang app kia → trước đây app nhảy lên đè lại.
			go func() {
				time.Sleep(350 * time.Millisecond)
				tabBackPending.Store(false)
				if tabIsOn() && tabYielded.Load() && foreground() == h {
					tabYielded.Store(false)
					skFollowZ()
					setPos(h, HWND_TOP, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE)
					logf("tab: quay lại app → nằm trên cùng")
				}
			}()
		}
		return
	}
	if isGameProcess(windowPID(fg)) {
		// 11/12: app đang nhường chỗ (người chơi vừa sang Discord / trình duyệt…) mà người chơi quay lại GAME → app nằm dưới game,
		// không thấy được nhưng vẫn tính là "đang mở" → bản đồ tròn, bảng chỉ số, khung tự nuôi bị ẩn tới khi bấm TAB 2 lần.
		// Quay lại game = chơi tiếp → đóng hẳn app (và bảng TAB của game nếu còn mở) để trả lại các khung trên game.
		if tabYielded.Load() && !tabBackGame.Swap(true) {
			go func() {
				time.Sleep(450 * time.Millisecond) // lúc Alt+Tab Windows có thể đưa game lên trước trong chớp mắt
				defer tabBackGame.Store(false)
				if !tabIsOn() || !tabYielded.Load() {
					return
				}
				if g := foreground(); g == 0 || !isGameProcess(windowPID(g)) {
					return
				}
				h := findAppWindow()
				if h != 0 && time.Since(time.Unix(0, tabYieldAt.Load())) < 2500*time.Millisecond {
					// chỉ lướt qua (bấm phím Windows / Alt+Tab rồi quay lại ngay) → đưa app lên lại như cũ, không đóng
					tabYielded.Store(false)
					skFollowZ()
					setTaskbarHidden(true)
					setPos(h, HWND_TOP, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_SHOWWINDOW)
					forceForeground(h)
					logf("tab: vừa nhường chỗ chốc lát rồi quay lại game → đưa app lên lại")
					return
				}
				if h != 0 {
					dwmCloak(h, true) // che ngay (app đang nằm dưới game, không để loé lên lúc đóng bảng game)
				}
				logf("tab: app đang nhường chỗ mà người chơi quay lại game → đóng app, hiện lại bản đồ tròn + bảng chỉ số")
				tabCloseBoth()
			}()
		}
		return // game: app vẫn nằm trên game như cũ (trừ khi đang nhường chỗ)
	}
	if tabYielded.Load() && !capLowered {
		// 6/12: đang nhường chỗ mà app bị thành "luôn nằm trên" (do đổi thứ tự cửa sổ ở chỗ khác) → đè cả cửa sổ người chơi
		// kéo từ màn hình khác sang. Gỡ ngay và nằm dưới cửa sổ đang dùng.
		if ex, _, _ := pGetWindowLongPtrW.Call(h, ^uintptr(19)); ex&WS_EX_TOPMOST != 0 {
			setPos(h, HWND_NOTOPMOST, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE)
			if fx, _, _ := pGetWindowLongPtrW.Call(fg, ^uintptr(19)); fx&WS_EX_TOPMOST == 0 {
				setPos(h, fg, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE)
			}
			logf("tab: app đang nhường chỗ mà vẫn nằm trên cùng → hạ xuống dưới cửa sổ đang dùng")
		}
		return
	}
	if !tabYielded.Load() {
		tabYielded.Store(true)
		skFollowZ() // z60: khung kho / ngoại hình thôi nổi trên app khác
		tabYieldAt.Store(time.Now().UnixNano())
		setPos(h, HWND_NOTOPMOST, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE)
		ex, _, _ := pGetWindowLongPtrW.Call(fg, ^uintptr(19)) // GWL_EXSTYLE (-20)
		if ex&WS_EX_TOPMOST != 0 {
			setPos(h, 1, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE) // HWND_BOTTOM
		} else {
			setPos(h, fg, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE) // ngay dưới app kia
		}
		setTaskbarHidden(false) // 9/12: dùng app khác → trả lại thanh Taskbar
		logf("tab: người chơi dùng app khác → nhường chỗ")
	}
}

var tabBackPending atomic.Bool
var tabYieldAt atomic.Int64 // 11/12: lúc bắt đầu nhường chỗ
var tabBackGame atomic.Bool // 11/12: đang chờ đóng app vì người chơi quay lại game lúc app nhường chỗ

// tabYieldNow: bấm Alt+Tab / phím Windows khi app đang ở trước → nhường chỗ NGAY (bỏ "luôn nằm trên")
// để bảng chọn app và app được chọn nằm trên app VNUT như cửa sổ thường.
func tabYieldNow(why string) {
	if !tabIsOn() || tabYielded.Load() {
		return
	}
	h := findAppWindow()
	if h == 0 {
		return
	}
	tabYielded.Store(true)
	skFollowZ() // z60: khung kho / ngoại hình thôi nổi trên app khác
	tabYieldAt.Store(time.Now().UnixNano())
	setPos(h, HWND_NOTOPMOST, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE)
	setTaskbarHidden(false)
	logf("tab: %s → nhường chỗ ngay", why)
}

// tabFgLog: ghi lại mỗi lần đổi cửa sổ ở trước khi app đang mở (để dò lỗi Alt+Tab).
var tabFgLast uintptr

func tabFgLog(fg, h uintptr) {
	if fg == tabFgLast {
		return
	}
	tabFgLast = fg
	who := "app khác"
	switch {
	case fg == h:
		who = "app VNUT"
	case isOwnWindow(fg):
		who = "cửa sổ phụ VNUT"
	case isGameProcess(windowPID(fg)):
		who = "game"
	case isCaptureTool(fg):
		who = "công cụ chụp/hệ thống"
	}
	logf("tab: cửa sổ trước = %s (%s · %s) · nhường=%v", who, className(fg), filepath.Base(processPath(windowPID(fg))), tabYielded.Load())
}

// tabYielded: app đang hiện nhưng nhường chỗ cho app khác (không nằm trên cùng).
var tabYielded atomic.Bool

/* ---------- TAB: bảng khủng long /live toàn màn hình ---------- */

var tabState struct {
	sync.Mutex
	on        bool
	rect      RECT
	wasHidden bool
	wasIconic bool
	wasOver   bool
	game      uintptr
	since     time.Time
}

func tabIsOn() bool { tabState.Lock(); defer tabState.Unlock(); return tabState.on }

// tabOnA: bản sao không khoá của tabState.on — đọc trong hook bàn phím (hook không được chờ khoá)
var tabOnA atomic.Bool

func setBounds(s *session, b map[string]any) error {
	if s == nil || s.winID == 0 {
		return fmt.Errorf("no window id")
	}
	_, err := s.send("Browser.setWindowBounds", map[string]any{"windowId": s.winID, "bounds": b})
	return err
}

// tabToggle bật/tắt bảng /live toàn màn hình. on=true chỉ có tác dụng khi đang tắt và ngược lại;
// gọi với on=false khi đang tắt thì không làm gì. Phím TAB gọi tabHotkey().
var fsState struct {
	sync.Mutex
	ready bool
	mon   RECT
}

// tabPrepare: khi app đang ẩn, đặt sẵn cửa sổ toàn màn hình trên màn hình mon
// → lúc nhấn TAB chỉ việc hiện ra, không bị nháy cửa sổ nhỏ.
func tabPrepare(s *session, h uintptr, mon RECT) {
	fsState.Lock()
	ok := fsState.ready && fsState.mon == mon
	fsState.Unlock()
	if ok {
		return
	}
	if wvMode { // cửa sổ của app: chỉ việc đặt phủ kín màn hình
		setPos(h, 0, mon.Left, mon.Top, mon.W(), mon.H(), SWP_NOZORDER|SWP_NOACTIVATE)
		fsState.Lock()
		fsState.ready, fsState.mon = true, mon
		fsState.Unlock()
		return
	}
	wasVisible := isVisible(h)
	if isIconic(h) {
		pShowWindow.Call(h, SW_RESTORE)
		pShowWindow.Call(h, SW_HIDE)
	}
	if err := setBounds(s, map[string]any{"windowState": "normal"}); err != nil {
		logf("tab: normal: %v", err)
	}
	if tabIsWindowed(mon, h) { // 7.9.189: game chạy cửa sổ → app đúng bằng khung game, không bật toàn màn hình
		setPos(h, 0, mon.Left, mon.Top, mon.W(), mon.H(), SWP_NOZORDER|SWP_NOACTIVATE)
		if !wasVisible && !tabIsOn() {
			pShowWindow.Call(h, SW_HIDE)
		}
		applyFrameless("windowed")
		fsState.Lock()
		fsState.ready, fsState.mon = true, mon
		fsState.Unlock()
		logf("tab: theo cửa sổ game %v", mon)
		return
	}
	setPos(h, 0, mon.Left+40, mon.Top+40, 0, 0, SWP_NOSIZE|SWP_NOZORDER|SWP_NOACTIVATE)
	if err := setBounds(s, map[string]any{"windowState": "fullscreen"}); err != nil {
		logf("tab: fullscreen: %v", err)
		setPos(h, 0, mon.Left-8, mon.Top-40, mon.W()+16, mon.H()+48, SWP_NOZORDER|SWP_NOACTIVATE)
	}
	if !wasVisible && !tabIsOn() {
		pShowWindow.Call(h, SW_HIDE)
	}
	time.Sleep(150 * time.Millisecond)
	applyFrameless("fullscreen")
	fsState.Lock()
	fsState.ready, fsState.mon = true, mon
	fsState.Unlock()
	logf("tab: fullscreen ready on %v", mon)
}

// tabMonitor: chỗ app hiện khi bấm TAB. Game toàn màn hình → phủ cả màn hình; 7.9.189: game chạy CỬA SỔ
// (khung game nhỏ hơn màn hình) → app phủ đúng khung vẽ của cửa sổ game, không bung ra toàn màn hình.
func tabMonitor(h uintptr) RECT {
	if g := findGameWindow(); g != 0 {
		mon := monitorOf(g).Monitor
		if !isIconic(g) {
			if c, ok := gameClient(g); ok && c.W() >= 640 && c.H() >= 400 && (c.W() < mon.W()-8 || c.H() < mon.H()-8) {
				return c
			}
		}
		return mon
	}
	return monitorOf(h).Monitor
}

// tabArea: 9/12 — app KHÔNG phủ cả màn hình nữa mà nằm gọn trong khung bảng TAB của game (vùng dưới hàng
// 4 tab STATUS REPORT · GROUP · MUTATIONS · NEST). Toạ độ đo trên màn 2560x1440, quy theo khung 16:9 ở giữa.
func tabArea(h uintptr) RECT { return tabPanel(tabMonitor(h)) }

// tabAreaNow: chỗ app phải nằm lúc này — bình thường là khung bảng TAB của game; đang mở BẢN ĐỒ TO bằng phím M thì phủ kín
// màn hình game (7.9.257: khung chỉnh bản đồ tròn vẽ bản xem trước đúng chỗ thật, kể cả góc trên-trái ngoài khung bảng TAB)
func tabAreaNow(h uintptr) RECT {
	if mmBig.Load() {
		return tabMonitor(h)
	}
	return tabArea(h)
}

func tabPanel(a RECT) RECT {
	m, ok := gtMapOf(a)
	if !ok {
		return a
	}
	// 9/12: đo trên màn 2560x1440: khung xanh của bảng game ở x 48–54 (trái) và 2512–2518 (phải), hàng tab tới y 110,
	// khung dưới từ y 1294; ô STATUS REPORT bắt đầu ở x 60 → cạnh trái app thẳng hàng với ô STATUS REPORT,
	// cả 4 cạnh app cách khung / hàng tab của game đúng 5 điểm ảnh như nhau
	return RECT{m.x(60), m.y(116), m.x(2507), m.y(1289)}
}

// tabIsWindowed: chỗ hiện app không phải cả màn hình (game chạy cửa sổ)
func tabIsWindowed(r RECT, h uintptr) bool {
	m := monitorOf(h).Monitor
	if g := findGameWindow(); g != 0 {
		m = monitorOf(g).Monitor
	}
	return r != m
}

// tabToggle: TAB mở app toàn màn hình nổi trên game / ẩn app quay lại game.
var tabMu sync.Mutex // một lần bật/tắt tại một thời điểm (bấm phím liên tục không làm rối)
var tabLast time.Time

// 9/12: khoảng chặn 2 lần bật/tắt sát nhau (trước 250ms) — giờ có tabBusy chặn chồng lệnh nên rút còn 100ms
const tabDebounce = 100 * time.Millisecond

var tabHideFast atomic.Bool

func tabLastGet() time.Time {
	tabMu.Lock()
	defer tabMu.Unlock()
	return tabLast
}

func tabToggle(on bool) {
	if on && srvLocked() { // 7.7.1: đang ở server khác → app tự ẩn, không mở
		return
	}
	tabMu.Lock()
	defer tabMu.Unlock()
	if time.Since(tabLast) < tabDebounce {
		return
	}
	tabState.Lock()
	cur := tabState.on
	tabState.Unlock()
	if on == cur {
		return
	}
	h := findAppWindow()
	s := currentSession()
	if h == 0 || s == nil {
		return
	}
	tabLast = time.Now()
	// 9/12: bỏ tiếng "ting" khi bấm TAB (người chơi yêu cầu)
	if on {
		skGone.Store(false) // z206: mở app → khung 3D / kho được hiện lại
		if xsOnly.Swap(false) { // z111: đang ở bảng xổ số → TAB mở cả app
			s.eval("window.__vnutXsOnly&&window.__vnutXsOnly(false)")
			dwmCloak(h, true)
			tabStashed = true
			time.Sleep(60 * time.Millisecond)
			aiStale.Store(true)
			xsOffAt = time.Now()
		}
		if aiOnly.Swap(false) { // 7/12: đang ở khung chat riêng → TAB mở cả app
			s.eval("window.__vnutAiOnly&&window.__vnutAiOnly(false)")
			aiFigHide()
			dwmCloak(h, true) // giấu khung chat trước khi chụp ảnh game làm tấm phủ
			tabStashed = true
			time.Sleep(60 * time.Millisecond)
			aiStale.Store(true)
		}
		if aiStale.Swap(false) && !mmBig.Load() { // 7/12: app còn giữ hình khung chat → phủ ảnh game đứng yên tới khi app vẽ lại xong (bản đồ to M: đã chờ trang vẽ xong, không cần)
			if aiCoverShot(tabMonitor(h)) {
				go func() { time.Sleep(450 * time.Millisecond); aiCoverHide() }()
			}
		}
		g := findGameWindow()
		tabState.Lock()
		tabState.on, tabState.game, tabState.since = true, g, time.Now()
		tabState.Unlock()
		tabOnA.Store(true)
		tabYielded.Store(false)
		skFollowZ()
		aiLabelHide()        // 7/12: mở app → ẩn ngay nhãn F4 góc màn hình
		f5HideOnTab()        // 6/12: bảng F5 (Evrima Live) đang hiện → ẩn đi
		mon := tabAreaNow(h) // 7.9.257: phím M → phủ kín màn hình game
		if !mmBig.Load() {
			mmRegionClear(h) // 7.9.257: mở app bình thường → bỏ vùng cắt của bản đồ to (nếu còn)
		}
		// 8/12: bỏ nền mờ ảnh game (nặng card đồ hoạ + chụp màn hình làm chậm lúc mở app) → nền màu đặc #1d343a
		_ = captureScreenBG
		s.eval("window.__vnutTab&&window.__vnutTab(true)")
		if r, ok := windowRect(h); ok && (r.W() < mon.W()-4 || r.H() < mon.H()-4) {
			fsState.Lock()
			fsState.ready = false // mất trạng thái toàn màn hình (vd bị thoát) → đặt lại
			fsState.Unlock()
		}
		noTransitions(h)
		tabPrepare(s, h, mon)
		tabUnstash(h, mon)
		webTabReveal()         // 9/12: ô VIETNAMULTRA.COM đã vẽ sẵn → hiện cùng lúc với app
		vbarRefresh()          // thanh nút dưới bảng game (nếu đang ở TỰ ĐỘNG NUÔI)
		setTaskbarHidden(true) // 9/12: app nằm trong khung bảng TAB của game → ẩn thanh Taskbar của Windows (ẩn app thì trả lại)
		setPos(h, HWND_TOP, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_SHOWWINDOW)
		forceForeground(h)
		tabCursorCenter(g, h) // 7.9.257: chuột vào giữa màn hình (không còn kẹt ở góc trên-phải)
		go tabOverGame(h, g)  // z77: chắc chắn app nằm TRÊN cửa sổ game
		ovMu.Lock()
		appHidden = false
		ovMu.Unlock()
		go func() {
			time.Sleep(300 * time.Millisecond)
			applyFrameless("tab")
		}()
		onUI(skPrewarm) // z72: trang kho vẽ sẵn ngoài màn hình → bấm KHO là hiện ngay
		logf("TAB: show app")
		return
	}
	tabYielded.Store(false)
	skFollowZ()
	tabState.Lock()
	tabState.on = false
	g := tabState.game
	tabState.Unlock()
	tabOnA.Store(false)
	// chuyển về mục THÔNG TIN trước khi ẩn: cửa sổ ẩn giữ nguyên khung hình cuối, nếu ẩn ngay thì
	// lần mở sau sẽ thấy loé mục cũ (vd NGOẠI HÌNH) rồi mới đổi. Chờ ~2 khung hình cho trang vẽ xong rồi ẩn.
	// (đã chuyển về mục THÔNG TIN trước khi ẩn)
	if !tabHideFast.Load() { // 9/12: app đã được che sẵn (đóng cùng bảng game) → không cần chờ
		time.Sleep(90 * time.Millisecond)
	}
	// 7.9.174: không ẩn hẳn (SW_HIDE làm trang ngừng vẽ → lần mở sau phải vẽ / tải lại) mà cất cửa sổ ra ngoài màn hình
	// + che bằng DWM (không hiện trên Taskbar / Alt+Tab, không nhận chuột) → trang vẫn sống, bấm TAB là hiện ngay
	tabStash(h)
	mmRegionClear(h) // 7.9.257: app đã cất đi → trả cửa sổ nguyên vẹn (bỏ vùng cắt của bản đồ to)
	vbarHide()
	ovMu.Lock()
	appHidden = true
	ovMu.Unlock()
	skHideFast() // 11/12: khung IslePilot (Ngoại hình / ô 3D) là cửa sổ riêng → ẩn cùng lúc với app · z206: ẩn ngay, chặn hiện lại
	setTaskbarHidden(false)
	s.eval("window.__vnutTab&&window.__vnutTab(false)")
	if g == 0 || !isWindow(g) {
		g = findGameWindow()
	}
	if g != 0 {
		forceForeground(g)
	}
	logf("TAB: hide app")
}

// tabHotkey: phím TAB (trong game hoặc khi đang mở bảng).
func tabHotkey() {
	if spawnRecording() { // đang ghi thao tác spawn → TAB = dừng ghi, mở lại app
		spawnRecStop()
	}
	if spawnPlaying.Load() { // 7.4.3: đang tự spawn mà người chơi bấm TAB → dừng bấm lại
		spawnCancel.Store(true)
		logf("spawn: người chơi bấm TAB → dừng tự spawn")
	}
	if tabIsOn() && tabYielded.Load() {
		// app đang nhường chỗ (nằm dưới) → TAB đưa app lên lại thay vì ẩn
		if h := findAppWindow(); h != 0 {
			tabYielded.Store(false)
			skFollowZ()
			setTaskbarHidden(true)
			setPos(h, HWND_TOP, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_SHOWWINDOW)
			forceForeground(h)
			logf("TAB: đưa app lên lại")
		}
		return
	}
	if tabIsOn() {
		tabToggle(false)
		return
	}
	if !isRevealed() || currentSession() == nil {
		return
	}
	tabToggle(true)
}

/* ---------- Mở thêm app (slot khác) ---------- */

func openSlot() {
	for n := 1; n <= 3; n++ {
		if n == slot {
			continue
		}
		if _, err := listTargets(39270 + n); err == nil {
			continue // slot đang dùng
		}
		exe, err := os.Executable()
		if err != nil {
			logf("open slot: %v", err)
			return
		}
		c := exec.Command(exe, fmt.Sprintf("--slot=%d", n))
		if err := c.Start(); err != nil {
			logf("open slot %d: %v", n, err)
			return
		}
		logf("opened app slot %d (pid %d)", n, c.Process.Pid)
		return
	}
	logf("open slot: all slots busy")
}

var _ = json.Marshal

// f4Server: F4 → mở app (nếu đang ẩn / đang nhường chỗ) rồi mở thẳng bảng MÁY CHỦ.
var srvKeyOn atomic.Bool

func f4Server() {
	opened := false // app vừa được mở bằng F4 → luôn mở bảng (không đóng)
	if tabIsOn() && tabYielded.Load() {
		if h := findAppWindow(); h != 0 {
			tabYielded.Store(false)
			skFollowZ()
			setPos(h, HWND_TOP, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_SHOWWINDOW)
			forceForeground(h)
			opened = true
		}
	} else if !tabIsOn() {
		if !isRevealed() || currentSession() == nil {
			return
		}
		tabToggle(true)
		opened = true
	}
	if s := currentSession(); s != nil {
		s.eval(fmt.Sprintf("window.__vnutSrvF4&&window.__vnutSrvF4(%v)", opened))
	}
}

// f4Ai (7/12): F4.
//   - đang trong game (app ẩn) → chỉ hiện khung chat Trợ lý AI: cửa sổ app thu nhỏ thành khung bên phải màn hình game
//   - đang ở khung chat riêng → F4 đóng, quay lại game (game đang ở trước thì F4 đưa khung chat lên lại)
//   - đang mở cả app (TAB) → F4 mở / đóng khung Trợ lý trong app
var aiOnly atomic.Bool
var aiReady = make(chan struct{}, 4)

func f4Ai() {
	if xsOnly.Load() { // z111: đang mở bảng xổ số → đóng rồi mở khung chat
		xsOnlyOff()
		xsTbHid = false
		time.Sleep(120 * time.Millisecond)
	}
	if aiOnly.Load() {
		h := findAppWindow()
		if h != 0 && foreground() != h {
			setPos(h, HWND_TOP, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_SHOWWINDOW)
			forceForeground(h)
			return
		}
		aiOnlyOff()
		return
	}
	if tabIsOn() {
		if tabYielded.Load() {
			if h := findAppWindow(); h != 0 {
				tabYielded.Store(false)
				skFollowZ()
				setPos(h, HWND_TOP, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_SHOWWINDOW)
				forceForeground(h)
			}
		}
		if s := currentSession(); s != nil {
			s.eval("window.__vnutAiF4&&window.__vnutAiF4(false)")
		}
		return
	}
	aiOnlyOn()
}

func aiOnlyOn() {
	if srvLocked() || !isRevealed() || !wvMode {
		return
	}
	h := findAppWindow()
	s := currentSession()
	if h == 0 || s == nil {
		return
	}
	tabMu.Lock()
	defer tabMu.Unlock()
	mon := tabMonitor(h)
	ref := findGameWindow()
	if ref == 0 {
		ref = h
	}
	k := dpiOf(ref)
	w := int32(450 * k) // hình cô trợ lý: cửa sổ trong suốt riêng bên trái (ailabel.go)
	hh := mon.H() - int32(180*k)
	if mx := int32(860 * k); hh > mx {
		hh = mx
	}
	x := mon.Right - w - int32(24*k)
	y := mon.Top + (mon.H()-hh)/2
	aiOnly.Store(true)
	mmRegionClear(0) // 7.9.257: bỏ vùng cắt của bản đồ to (nếu còn)
	aiLabelHide()
	fsState.Lock()
	fsState.ready = false // lần bấm TAB sau: đặt lại cỡ toàn màn hình
	fsState.Unlock()
	noTransitions(h)
	tabStashed = true // để TAB sau đặt lại đúng chỗ + cỡ
	// 7/12: cửa sổ app còn giữ khung hình cũ (cả menu tab) → phủ 1 tấm nền tối (cửa sổ trong suốt riêng, không làm
	// trang ngừng vẽ) lên đúng chỗ khung chat, đổi app sang khung chat, chờ trang vẽ xong rồi mới bỏ tấm phủ.
	for len(aiReady) > 0 {
		<-aiReady
	}
	aiCoverSnap(x, y, w, hh) // hiện ngay ảnh khung chat lần trước
	setPos(h, HWND_TOP, x, y, w, hh, SWP_NOACTIVATE)
	aiFigShowNow()
	s.eval("window.__vnutAiOnly&&window.__vnutAiOnly(true)")
	if q := aiLblAskFresh(); q != "" { // vừa hỏi thăm ở nhãn F4 → trợ lý mở đầu bằng câu đó
		s.eval("window.__vnutAiGreet&&window.__vnutAiGreet(" + jsStr(q) + ")")
	}
	aiTbHid = true
	setTaskbarHidden(true) // 7/12: chỉ hiện khung chat, không hiện thanh Taskbar
	dwmCloak(h, false)
	setPos(h, HWND_TOP, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_SHOWWINDOW)
	forceForeground(h)
	go func() {
		select {
		case <-aiReady:
		case <-time.After(600 * time.Millisecond):
		}
		time.Sleep(80 * time.Millisecond)
		aiCoverHide()
		time.Sleep(350 * time.Millisecond) // chụp sẵn khung chat thật cho lần F4 sau (hiện ngay, giống hệt)
		if aiOnly.Load() {
			if hw := findAppWindow(); hw != 0 && foreground() == hw {
				if r, ok := windowRect(hw); ok {
					aiSnapTake(r)
				}
			}
		}
	}()
	go playTing()
	logf("F4: khung chat Trợ lý AI riêng %dx%d", w, hh)
}

func aiOnlyOff() {
	if !aiOnly.Swap(false) {
		return
	}
	aiOffAt = time.Now()
	h := findAppWindow()
	aiCoverHide()
	if r, ok := windowRect(h); ok && h != 0 && foreground() == h {
		aiSnapTake(r) // giữ ảnh khung chat cho lần F4 sau
	}
	// tắt ngay: giấu cửa sổ trước, đổi giao diện trang sau (lần TAB sau có tấm phủ ảnh game nên không loé hình cũ)
	aiFigHide()
	if h != 0 {
		tabStash(h)
	}
	if g := findGameWindow(); g != 0 {
		forceForeground(g)
	}
	if aiTbHid { // trả Taskbar sau khi game đã lên trước (game toàn màn hình che Taskbar) → không loé thanh Taskbar
		go func() {
			time.Sleep(350 * time.Millisecond)
			if !aiOnly.Load() && aiTbHid {
				aiTbHid = false
				setTaskbarHidden(false)
			}
		}()
	}
	if s := currentSession(); s != nil {
		s.eval("window.__vnutAiOnly&&window.__vnutAiOnly(false,true)")
	}
	aiStale.Store(true)
	logf("F4: đóng khung chat Trợ lý AI")
}

// tabOverGame: z77 — app vừa mở mà lại nằm DƯỚI cửa sổ game (gặp khi app tự mở không qua phím bấm của người chơi: Windows không
// cho một chương trình tự chen lên trên cửa sổ đang dùng → bảng TAB của game hiện mà không thấy app). Kiểm 3 lần trong 1 giây đầu;
// đang dưới game thì đặt "luôn trên cùng" rồi bỏ ngay — cách này Windows luôn cho, app lên trên game mà không thành cửa sổ nổi.
func tabOverGame(h, g uintptr) {
	for _, d := range []int{60, 250, 700} {
		time.Sleep(time.Duration(d) * time.Millisecond)
		if !tabOnA.Load() || tabYielded.Load() || g == 0 || !isWindow(g) || !isWindow(h) {
			return
		}
		if dwmCloaked(h) { // app đang được che có chủ ý (người chơi xem tab GROUP / MUTATIONS / NEST của game) → không đụng
			continue
		}
		below := false
		w := h
		for n := 0; n < 500; n++ {
			w, _, _ = pGetWindow.Call(w, 3) // GW_HWNDPREV: cửa sổ ngay phía trên
			if w == 0 {
				break
			}
			if w == g {
				below = true
				break
			}
		}
		if !below {
			continue
		}
		logf("tab: app đang nằm dưới cửa sổ game → đưa app lên trên")
		setPos(h, HWND_TOPMOST, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE)
		setPos(h, HWND_NOTOPMOST, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE)
		skFollowZ()
	}
}

// tabZWatch: z78 — lưới an toàn: app đang mở (TAB) mà vì lý do gì đó tụt xuống dưới cửa sổ game (người chơi chỉ thấy bảng TAB của game,
// không thấy app) → 2 lần kiểm liền nhau (0,4 giây/lần) đều vậy thì đưa app lên lại. Kiểm rất nhẹ (đi vài chục cửa sổ), chỉ chạy lúc app mở.
func tabZWatch() {
	n := 0
	for {
		time.Sleep(400 * time.Millisecond)
		if !tabOnA.Load() || tabYielded.Load() || tabBusy.Load() {
			n = 0
			continue
		}
		ovMu.Lock()
		hid := appHidden
		ovMu.Unlock()
		h, g := findAppWindow(), findGameWindow()
		if hid || h == 0 || g == 0 || !isVisible(h) || dwmCloaked(h) { // che có chủ ý (đang xem tab khác của game) → không đụng
			n = 0
			continue
		}
		below := false
		w := h
		for i := 0; i < 500; i++ {
			w, _, _ = pGetWindow.Call(w, 3) // GW_HWNDPREV
			if w == 0 {
				break
			}
			if w == g {
				below = true
				break
			}
		}
		if !below {
			n = 0
			continue
		}
		if n++; n < 2 {
			continue
		}
		n = 0
		logf("tab: app đang mở nhưng nằm dưới cửa sổ game → đưa app lên trên (lưới an toàn)")
		setPos(h, HWND_TOPMOST, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE)
		setPos(h, HWND_NOTOPMOST, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE)
		skFollowZ()
	}
}

/* ---------- 7.9.174: cất app ra ngoài màn hình thay vì ẩn hẳn ---------- */
var tabStashed bool

func dwmCloak(h uintptr, on bool) {
	v := int32(0)
	if on {
		v = 1
	}
	pDwmSetWindowAttribute.Call(h, 13, uintptr(unsafe.Pointer(&v)), 4) // DWMWA_CLOAK
}

// dwmCloaked: cửa sổ đang bị che bằng DWM (không thấy, không nhận chuột)
func dwmCloaked(h uintptr) bool {
	var cl int32
	pDwmGetWindowAttribute.Call(h, 14, uintptr(unsafe.Pointer(&cl)), 4) // DWMWA_CLOAKED
	return cl != 0
}

func noTransitions(h uintptr) { // tắt hiệu ứng phóng to / thu nhỏ của Windows khi cửa sổ hiện / bỏ che
	v := int32(1)
	pDwmSetWindowAttribute.Call(h, 3, uintptr(unsafe.Pointer(&v)), 4) // DWMWA_TRANSITIONS_FORCEDISABLED
}

func tabStash(h uintptr) {
	noTransitions(h)
	dwmCloak(h, true)
	// 7.9.176: KHÔNG dời ra ngoài màn hình nữa (dời về lại làm Windows co giãn cửa sổ → hiệu ứng phóng to / thu nhỏ):
	// giữ nguyên chỗ + cỡ, chỉ che (DWM) và đặt xuống dưới cùng, nằm sau game
	setPos(h, HWND_BOTTOM, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE)
	tabStashed = true
}

// tabUnstash: đưa cửa sổ đã cất về đúng màn hình (giữ nguyên cỡ toàn màn hình) rồi bỏ che
func tabUnstash(h uintptr, mon RECT) {
	if !tabStashed {
		return
	}
	tabStashed = false
	noTransitions(h)
	if r, ok := windowRect(h); !ok || r.Left != mon.Left || r.Top != mon.Top || r.W() != mon.W() || r.H() != mon.H() {
		setPos(h, HWND_TOP, mon.Left, mon.Top, mon.W(), mon.H(), SWP_NOACTIVATE) // chỉ đặt lại khi lệch (vd đổi màn hình)
	} else {
		setPos(h, HWND_TOP, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE)
	}
	dwmCloak(h, false)
}

func abs32(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

var pGetWindow = user32.NewProc("GetWindow")

// capLowestWindow: đi xuống theo thứ tự cửa sổ từ khung chụp đang được chọn, trả về cửa sổ thấp nhất (đang hiện)
// thuộc cùng tiến trình công cụ chụp → đặt app ngay dưới nó thì mọi khung chụp (mọi màn hình) đều nằm trên app.
func capLowestWindow(fg uintptr) uintptr {
	pid := windowPID(fg)
	app := findAppWindow()
	low := fg
	w := fg
	for i := 0; i < 400; i++ {
		n, _, _ := pGetWindow.Call(w, 2) // GW_HWNDNEXT
		if n == 0 {
			break
		}
		w = n
		if w == app {
			continue
		}
		if isGameProcess(windowPID(w)) { // tới game thì dừng: app phải luôn nằm trên game (ảnh chụp có giao diện app)
			break
		}
		if isVisible(w) && !isIconic(w) && (windowPID(w) == pid || isCaptureTool(w) && className(w) != "Shell_TrayWnd" && className(w) != "Shell_SecondaryTrayWnd") {
			low = w
		}
	}
	return low
}
