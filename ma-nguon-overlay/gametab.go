//go:build windows

package main

// 6/12: nút BẢNG TAB TRONG GAME → phím TAB kế tiếp "đóng hết": ẩn app + đóng bảng TAB (Status Report) của game.
// App không đọc được bảng của game đang mở hay đã đóng (người chơi có thể đã tự đóng bằng nút Back / chuột),
// nên app tự so ảnh: chụp nhỏ màn hình lúc CHƯA mở bảng (gtRef0) và lúc bảng ĐANG mở (gtRef1).
// Khi cần đóng: chụp lại → giống ảnh "đang mở" hơn → bấm TAB cho game để đóng (vẫn còn → bấm ESC);
// giống ảnh "chưa mở" hơn → bảng đã đóng sẵn → không gửi gì vào game (gửi TAB lúc này sẽ MỞ LẠI bảng của game).

import (
	_ "embed"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

var gtRefMu sync.Mutex
var gtRef0, gtRef1 []byte
var gtOpenedAt atomic.Int64

const gtW, gtH = 64, 36

// gtThumb: ảnh xám 64x36 của màn hình đang chơi game
func gtThumb() []byte {
	mon := tabMonitor(findAppWindow())
	if mon.W() < 100 || mon.H() < 100 {
		return nil
	}
	d := newDIB(gtW, gtH)
	if d == nil {
		return nil
	}
	defer d.free()
	scr, _, _ := pGetDC.Call(0)
	if scr == 0 {
		return nil
	}
	pSetStretchBltMode.Call(d.dc, 4) // HALFTONE
	r, _, _ := pStretchBlt.Call(d.dc, 0, 0, gtW, gtH, scr, uintptr(mon.Left), uintptr(mon.Top), uintptr(mon.W()), uintptr(mon.H()), 0x00CC0020)
	pReleaseDC.Call(0, scr)
	if r == 0 {
		return nil
	}
	out := make([]byte, gtW*gtH)
	sum := 0
	for i := range out {
		p := d.pix[i*4 : i*4+3]
		v := (int(p[0]) + int(p[1]) + int(p[2])) / 3
		out[i] = byte(v)
		sum += v
	}
	if sum == 0 {
		return nil
	}
	return out
}

// gtDist: độ lệch trung bình giữa 2 ảnh (0–255)
func gtDist(a, b []byte) float64 {
	if len(a) != gtW*gtH || len(b) != gtW*gtH {
		return -1
	}
	t := 0
	for i := range a {
		x := int(a[i]) - int(b[i])
		if x < 0 {
			x = -x
		}
		t += x
	}
	return float64(t) / float64(len(a))
}

// gtPanelOpen: bảng TAB của game còn mở không (so ảnh hiện tại với 2 ảnh mẫu)
func gtPanelOpen() (bool, string) {
	if idx, ok := gtActive(); ok {
		return idx >= 0, fmt.Sprintf("hàng tab game: %d", idx)
	}
	gtRefMu.Lock()
	r0, r1 := gtRef0, gtRef1
	gtRefMu.Unlock()
	cur := gtThumb()
	d0, d1, dr := gtDist(cur, r0), gtDist(cur, r1), gtDist(r0, r1)
	info := ""
	if d0 >= 0 && d1 >= 0 {
		info = fmt.Sprintf("lệch chưa mở %.1f · lệch đang mở %.1f · mẫu %.1f", d0, d1, dr)
	}
	if d0 < 0 || d1 < 0 || dr < 4 { // không có ảnh mẫu / 2 mẫu gần như giống nhau → coi như còn mở (cách cũ)
		return true, info + " (không so được)"
	}
	return d1 < d0*0.8, info
}

// gtPanelStill: sau khi đã bấm TAB đóng, bảng vẫn còn rõ ràng (ngưỡng chặt hơn — tránh bấm ESC nhầm mở menu game)
func gtPanelStill() (bool, string) {
	if idx, ok := gtActive(); ok {
		return idx >= 0, fmt.Sprintf("hàng tab game: %d", idx)
	}
	gtRefMu.Lock()
	r0, r1 := gtRef0, gtRef1
	gtRefMu.Unlock()
	cur := gtThumb()
	d0, d1, dr := gtDist(cur, r0), gtDist(cur, r1), gtDist(r0, r1)
	if d0 < 0 || d1 < 0 || dr < 4 {
		return false, "không so được"
	}
	return d1 < d0*0.5, fmt.Sprintf("lệch chưa mở %.1f · lệch đang mở %.1f", d0, d1)
}

// gtTap: bấm-nhả 1 phím cho game (phím TAB giả được hook cho đi qua)
func gtTap(vk uint16) {
	gameTabPass.Store(true)
	sendKeyScan(vk, false)
	time.Sleep(70 * time.Millisecond)
	sendKeyScan(vk, true)
	time.Sleep(120 * time.Millisecond)
	gameTabPass.Store(false)
}

// gameTabStale: trạng thái "bảng game đang mở" quá cũ (20 phút) → bỏ
func gameTabStale() bool {
	t := gtOpenedAt.Load()
	return t == 0 || time.Since(time.Unix(0, t)) > 20*time.Minute
}

// gameTabCloseAll: đóng bảng TAB của game (nếu còn mở), app giữ ẩn.
// openIfClosed: bảng game đã đóng sẵn (người chơi bấm Back) và app đang ẩn → lần TAB này mở app như bình thường.
func gameTabCloseAll(openIfClosed bool) {
	keyHoldMu.Lock()
	reopen := false
	func() {
		defer keyHoldMu.Unlock()
		defer gameTabOpen.Store(false)
		g := findGameWindow()
		if g == 0 {
			return
		}
		for i := 0; tabDown && i < 50; i++ { // chờ người chơi nhả phím TAB thật (tối đa 1 giây)
			time.Sleep(20 * time.Millisecond)
		}
		if foreground() != g {
			forceForeground(g)
			time.Sleep(150 * time.Millisecond)
		}
		open, info := gtPanelOpen()
		if !open {
			logf("game_tab: bảng của game đã đóng sẵn (%s) → không gửi TAB vào game", info)
			reopen = openIfClosed
			return
		}
		tabCursorAway(g) // z208: như lúc đóng bằng TAB — ô "Click to copy" không kẹt lại
		gtTap(VK_TAB)
		time.Sleep(700 * time.Millisecond)
		if still, info2 := gtPanelStill(); still {
			gtTap(VK_ESCAPE)
			logf("game_tab: TAB chưa đóng được bảng của game (%s) → bấm ESC", info2)
		}
		logf("game_tab: TAB → đóng hết: app ẩn, đã đóng bảng của game (%s)", info)
	}()
	if reopen {
		tabHotkey()
	}
}

// tabOpenBoth: 9/12 — TAB trong game khi app đang ẩn: bấm TAB cho game (mở bảng Status Report của game),
// chờ tới khi hàng tab của game hiện thật rồi mới hiện app → hai bảng hiện cùng lúc.
var gtNoBoardAt atomic.Int64 // z192: lúc gần nhất bấm TAB mà game không mở bảng (bay admin / quan sát / màn hình chọn khủng long)

// z207 (14/12, chủ server: "một số người nhấn TAB thi thoảng chỉ hiện app, không hiện bảng TAB của game ở đằng sau"):
// app đã hiện mà bảng game không có (game lỡ phím TAB, hoặc nhận 2 lần TAB liền → mở rồi đóng ngay) → bấm TAB lại cho game 1 lần.
var (
	tabLate    atomic.Int64 // hook: phím TAB thật tới hook trễ bao nhiêu ms (máy giật → game có thể đã nhận luôn phím đó)
	gtExpectAt atomic.Int64 // lúc app hiện sau khi bấm TAB cho game mà bảng game phải có (0 = không chờ)
	gtHealNoAt atomic.Int64 // ms: lần gần nhất bấm lại TAB mà game vẫn không có bảng → thôi bấm lại tới khi vào khủng long mới / thấy bảng game
	gtPageNB   atomic.Bool  // app đang xếp kiểu "không có bảng game" (vbarPage(false)) → thấy bảng game hiện thì xếp lại
)

// lifeSpawnedAfter: đã vào khủng long (con mới / lấy từ kho / vào lại server) sau mốc ms này và đang có khủng long trên bản đồ
func lifeSpawnedAfter(ms int64) bool {
	lifeEv.Lock()
	sp, rp := lifeEv.anySp, lifeEv.rp
	lifeEv.Unlock()
	return ms > 0 && sp > ms && (rp == "" || rp == "TI_Surviving")
}

// gtHealDue: đang chờ bảng game mà bảng không có: đủ lâu sau khi bấm TAB (máy yếu bảng hiện chậm — không bấm chồng)
func gtHealDue() bool {
	t := gtExpectAt.Load()
	if t == 0 {
		return false
	}
	el := time.Since(time.Unix(0, t))
	if el < 1000*time.Millisecond || el > 6*time.Second {
		return false
	}
	if n := gtHealNoAt.Load(); n > 0 && time.Now().UnixMilli()-n < 15*60*1000 && !lifeSpawnedAfter(n) {
		return false // vừa bấm lại mà game vẫn không có bảng (bay admin / quan sát / đang mở menu ESC…) → không bấm nữa
	}
	return true
}

// gtHeal: app đang hiện một mình → giữ app nằm trên, đưa game lên trước, bấm TAB cho game, chờ bảng game hiện rồi trả app lên trước
// (giống lúc đóng: app vẫn hiện suốt, chỉ đổi cửa sổ đang nhận phím trong chốc lát)
func gtHeal(h uintptr) bool {
	gw := findGameWindow()
	if h == 0 || gw == 0 || gameElevatedOverUs(gw) {
		return false
	}
	keyHoldMu.Lock()
	defer keyHoldMu.Unlock()
	setPos(h, HWND_TOPMOST, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE)
	if foreground() != gw {
		forceForeground(gw)
		for i := 0; i < 15 && foreground() != gw; i++ {
			time.Sleep(10 * time.Millisecond)
		}
	}
	got := false
	if foreground() == gw {
		tabCursorAway(gw) // z208: không để chuột nằm trên tên người chơi lúc bảng game mở (ô "Click to copy" kẹt lại)
		gtTapFast(VK_TAB)
		gtOpenedAt.Store(time.Now().UnixNano())
		got = gtWaitPanel(true, 600*time.Millisecond)
	}
	setPos(h, HWND_NOTOPMOST, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_SHOWWINDOW)
	setPos(h, HWND_TOP, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_SHOWWINDOW)
	forceForeground(h)
	return got
}

func tabOpenBoth() {
	if tabIsOn() || !isRevealed() || currentSession() == nil || srvLocked() {
		tabHotkey()
		return
	}
	g := findGameWindow()
	if g == 0 || !tabFgIsGame() || gameElevatedOverUs(g) {
		logf("tab: không mở bảng game (game=%v game-ở-trước=%v)", g != 0, tabFgIsGame())
		vbarPage(false) // app hiện không có bảng game → trang giữ hàng nút của nó
		tabHotkey()
		return
	}
	if idx, ok := gtActive(); ok && idx >= 0 { // bảng game đã mở sẵn → chỉ hiện app
		gameTabOpen.Store(true)
		gtExpectAt.Store(0)
		gtPageNB.Store(false)
		vbarPage(true)
		webTabPrepare()
		tabShowNow()
		webTabReveal()
		go gtWatch()
		return
	}
	// z207: phím TAB tới hook trễ (máy giật) → Windows có thể đã đưa luôn phím TAB thật cho game → game tự mở bảng.
	// Bấm thêm 1 TAB lúc này = game nhận 2 lần → mở rồi đóng ngay → app hiện một mình. Chờ xem game tự mở bảng chưa đã.
	if late := tabLate.Swap(0); late > 150 && tabFgIsGame() {
		if gtWaitPanel(true, 260*time.Millisecond) {
			logf("tab: phím TAB tới trễ %dms, game đã tự mở bảng → chỉ hiện app", late)
			gameTabOpen.Store(true)
			gtOpenedAt.Store(time.Now().UnixNano())
			gtNoBoardAt.Store(0)
			gtHealNoAt.Store(0)
			gtExpectAt.Store(time.Now().UnixNano())
			gtPageNB.Store(false)
			vbarPage(true)
			webTabPrepare()
			tabShowNow()
			webTabReveal()
			go gtWatch()
			return
		}
	}
	keyHoldMu.Lock()
	t0 := time.Now()
	// z192 (14/12, chủ server: "bay admin trên trời, nhấn TAB 3 giây mới hiện"): chế độ quan sát / bay của admin, màn hình chọn
	// khủng long… thì game KHÔNG có bảng TAB → trước đây lần nào cũng chờ 450ms + bấm TAB lần 2 + chờ 600ms nữa (~1,2 giây) mới hiện app.
	// Giờ: lần trước game không mở bảng → lần này chỉ bấm TAB 1 lần, chờ tối đa 300ms (bảng game thường hiện sau ~150ms) rồi hiện app luôn.
	noBoard := time.Now().UnixNano()-gtNoBoardAt.Load() < int64(15*time.Minute)
	// z207: lần game không có bảng TAB là lúc ở màn hình chọn khủng long / vừa chết, giờ đã vào khủng long → game có bảng trở lại.
	// Trước đây vẫn bấm TAB 1 lần không bấm lại (tới 15 phút) → game lỡ phím là app hiện một mình.
	if noBoard && lifeSpawnedAfter(gtNoBoardAt.Load()/1e6) {
		noBoard = false
		gtNoBoardAt.Store(0)
		logf("tab: đã vào khủng long sau lần game không có bảng TAB → chờ bảng game như bình thường")
	}
	tabCursorAway(g) // z208: bảng game mở ra không có chuột nằm trên tên người chơi → không hiện ô "Click to copy" (bảng admin) rồi kẹt lại
	gtTapFast(VK_TAB)
	vbarPage(true) // trang xếp lại (ẩn hàng nút, chuyển xuống thanh dưới của game) trong lúc chờ bảng game hiện
	gameTabOpen.Store(true)
	gtOpenedAt.Store(time.Now().UnixNano())
	wait := 450 * time.Millisecond
	if noBoard {
		wait = 300 * time.Millisecond
	}
	got := gtWaitPanel(true, wait)
	bn := noBoard // đang ở chế độ không có bảng game → không bấm TAB lần 2
	if !got && !bn {
		if m, ok := gtMapOf(tabMonitor(findAppWindow())); ok && gtBanner(m) {
			bn = true // z160: khung thông báo của server che hàng tab → không đoán được bảng game đã mở chưa → không bấm TAB lần 2
			logf("tab: khung thông báo của server đang che hàng tab của game → không bấm TAB lần 2")
		}
	}
	if !got && !bn && tabFgIsGame() { // z70: game bỏ lỡ phím TAB (bấm liên tục quá nhanh) → đọc được hàng tab mà bảng chưa mở thì bấm lại 1 lần
		if idx, ok := gtActive(); ok && idx < 0 {
			logf("tab: game chưa mở bảng sau 450ms → bấm TAB lại cho game")
			gtTapFast(VK_TAB)
			got = gtWaitPanel(true, 400*time.Millisecond) // z192: 600 → 400ms (bảng game hiện sau ~150ms)
		}
	}
	keyHoldMu.Unlock()
	if got {
		gtNoBoardAt.Store(0)
		gtHealNoAt.Store(0)
	} else if !bn || noBoard {
		gtNoBoardAt.Store(time.Now().UnixNano()) // nhớ: game đang không có bảng TAB → lần sau hiện app ngay
	}
	if !got {
		vbarPage(false)
	}
	gtPageNB.Store(!got)
	// z207: chờ bảng game ở lại sau khi app hiện: đã thấy bảng game mở, hoặc người chơi đang có khủng long trên bản đồ (game phải có bảng)
	// → bảng game không có thì vòng theo dõi bấm TAB lại cho game 1 lần (gtHeal)
	if got || !lifeDead() {
		gtExpectAt.Store(time.Now().UnixNano())
	} else {
		gtExpectAt.Store(0)
	}
	if got {
		webTabPrepare() // 9/12: vẽ sẵn ô VIETNAMULTRA.COM (đang che) → hiện cùng lúc với app, không lên sau
	}
	tabShowNow() // app hiện → ô website bỏ che ngay sau đó (trong tabToggle)
	webTabReveal()
	logf("tab: mở bảng game + app (bảng game hiện sau %s, thấy=%v, chế độ không bảng game=%v)", time.Since(t0).Round(time.Millisecond), got, noBoard)
	go gtWatch()
}

// gtTapFast: bấm-nhả 1 phím cho game, nhanh (không chờ thêm sau khi nhả)
func gtTapFast(vk uint16) {
	gameTabPass.Store(true)
	sendKeyScan(vk, false)
	// z207 (14/12, "nhấn TAB thi thoảng chỉ hiện app, không hiện bảng game"): 25 → 70ms. Máy yếu (FPS thấp) bấm-nhả 25ms nằm gọn
	// trong 1 khung hình → game đôi khi không nhận. Game mở / đóng bảng lúc phím XUỐNG nên giữ lâu hơn không làm bảng hiện chậm hơn.
	time.Sleep(70 * time.Millisecond)
	sendKeyScan(vk, true)
	go func() { time.Sleep(120 * time.Millisecond); gameTabPass.Store(false) }()
}

// gtWaitPanel: chờ hàng tab của game hiện (open=true) hoặc mất (open=false)
func gtWaitPanel(open bool, max time.Duration) bool {
	end := time.Now().Add(max)
	for time.Now().Before(end) {
		if idx, ok := gtActive(); ok && (idx >= 0) == open {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

// gtMap: quy toạ độ đo trên màn 2560x1440 của người chơi (khung 16:9 ở giữa màn hình / cửa sổ game) ra toạ độ màn hình thật
type gtMapT struct{ ox, oy, fw, fh int64 }

func (m gtMapT) x(v int64) int32 { return int32(m.ox + m.fw*v/2560) }
func (m gtMapT) y(v int64) int32 { return int32(m.oy + m.fh*v/1440) }

func gtMapOf(a RECT) (gtMapT, bool) {
	w, hh := int64(a.W()), int64(a.H())
	if w < 640 || hh < 400 {
		return gtMapT{}, false
	}
	fw, fh := w, hh
	if w*9 > hh*16 {
		fw = hh * 16 / 9
	} else {
		fh = w * 9 / 16
	}
	return gtMapT{int64(a.Left) + (w-fw)/2, int64(a.Top) + (hh-fh)/2, fw, fh}, true
}

var gtLastIdx atomic.Int32
var gtCapMu sync.Mutex
var gtCap *dib

// ---- 9/12: bấm chuột vào hàng tab của game → đọc hàng tab dày hơn (10ms/lần) trong ~0,7 giây → app ẩn / hiện gần như ngay
// khi game đổi tab (trước: đọc 100ms/lần → chậm). Hook chuột chỉ cài khi app đang nằm trong bảng TAB của game.
var (
	gtMouseCB   uintptr
	gtMouseTid  atomic.Uint32
	gtMouseWant atomic.Bool
	gtFastUntil atomic.Int64
	gtRowL      atomic.Int32
	gtRowT      atomic.Int32
	gtRowR      atomic.Int32
	gtRowB      atomic.Int32
)

func gtMouseProc(code, wp, lp uintptr) uintptr {
	if int32(code) == 0 && (wp == 0x0201 || wp == 0x0202) { // WM_LBUTTONDOWN / WM_LBUTTONUP
		p := *(**struct{ X, Y int32 })(unsafe.Pointer(&lp)) // MSLLHOOKSTRUCT.pt
		if miHookClick(wp == 0x0201, p.X, p.Y) { // 14/12: nút bật / tắt khung chú thích đột biến → nuốt cú bấm (game không nhận)
			return 1
		}
		if p.Y >= gtRowT.Load() && p.Y < gtRowB.Load() && p.X >= gtRowL.Load() && p.X < gtRowR.Load() {
			gtFastUntil.Store(time.Now().Add(700 * time.Millisecond).UnixNano())
		}
	}
	r, _, _ := pCallNextHookEx.Call(0, code, wp, lp)
	return r
}

func gtMouseStart() {
	gtMouseWant.Store(true)
	if gtMouseTid.Load() != 0 {
		return
	}
	go func() {
		runtime.LockOSThread()
		pSetThreadPriority.Call(^uintptr(1), 15) // ưu tiên cao: không làm chuột trong game bị trễ
		if gtMouseCB == 0 {
			gtMouseCB = syscall.NewCallback(gtMouseProc)
		}
		h, _, err := pSetWindowsHookExW.Call(14, gtMouseCB, hInst, 0) // WH_MOUSE_LL
		if h == 0 {
			logf("tab: không cài được hook chuột: %v", err)
			return
		}
		tid, _, _ := pGetCurrentThreadId.Call()
		if !gtMouseTid.CompareAndSwap(0, uint32(tid)) {
			pUnhookHook.Call(h)
			return
		}
		if !gtMouseWant.Load() { // đã tắt trong lúc đang cài
			pPostThreadMsg.Call(tid, 0x0012, 0, 0)
		}
		var msg MSG
		for {
			r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
			if int32(r) <= 0 {
				if gtMouseWant.Load() { // vừa bật lại ngay sau lệnh tắt → chạy tiếp
					continue
				}
				break
			}
		}
		pUnhookHook.Call(h)
		gtMouseTid.Store(0)
	}()
}

func gtMouseStop() {
	gtMouseWant.Store(false)
	if t := gtMouseTid.Load(); t != 0 {
		pPostThreadMsg.Call(uintptr(t), 0x0012, 0, 0) // WM_QUIT
	}
}

// gtActive: đọc hàng 4 tab của bảng TAB game (STATUS REPORT · GROUP · MUTATIONS · NEST — nằm trên app, không bị che).
// 9/12: nhận "bảng game đang mở" bằng các vạch viền xanh giữa các ô (luôn có khi bảng mở, không đổi khi rê chuột / đổi tab)
// → không còn nháy tắt-bật lúc chuyển tab. Tab đang chọn = ô có nền xanh sáng nhất.
// Trả về 0..3 = tab đang chọn, -1 = bảng game không mở; ok=false khi không đọc được.
func gtActive() (int, bool) {
	m, ok := gtMapOf(tabMonitor(findAppWindow()))
	if !ok {
		return -1, false
	}
	x0, x1 := m.x(30), m.x(1926) // tới hết ô NEST (ô website của app bắt đầu từ 1928, không chụp lẫn)
	ya, yb := m.y(40), m.y(92)   // 2 hàng ngang trong hàng tab của game, tránh chữ (chữ nằm khoảng y 50–75)
	W, H := x1-x0, yb-ya+1
	if W < 200 || H < 2 {
		return -1, false
	}
	gtCapMu.Lock()
	defer gtCapMu.Unlock()
	if gtCap == nil || gtCap.w != W || gtCap.h != H {
		if gtCap != nil {
			gtCap.free()
		}
		gtCap = newDIB(W, H)
	}
	d := gtCap
	if d == nil {
		return -1, false
	}
	scr, _, _ := pGetDC.Call(0)
	if scr == 0 {
		return -1, false
	}
	r, _, _ := pBitBlt.Call(d.dc, 0, 0, uintptr(W), uintptr(H), scr, uintptr(x0), uintptr(ya), 0x00CC0020) // 1 lần chụp (nhanh hơn 2 lần)
	pReleaseDC.Call(0, scr)
	if r == 0 {
		return -1, false
	}
	rows := [2]int32{0, H - 1}
	at := func(x int32, row int) (int, int, int) {
		x -= x0
		if x < 0 {
			x = 0
		}
		if x >= W {
			x = W - 1
		}
		o := (int(rows[row])*int(W) + int(x)) * 4
		return int(d.pix[o+2]), int(d.pix[o+1]), int(d.pix[o])
	}
	// vạch viền xanh: khung trái · giữa các ô (đo trên màn 2560x1440)
	hits, total := 0, 0
	for _, c := range []int64{51, 531, 989, 997, 1455, 1463, 1922} {
		cx := m.x(c)
		for row := 0; row < 2; row++ {
			total++
			for dx := int32(-2); dx <= 2; dx++ {
				rr, gg, bb := at(cx+dx, row)
				if gg > 170 && bb > 180 && rr > 90 && rr < 215 && gg-rr > 35 {
					hits++
					break
				}
			}
		}
	}
	var lum [4]int
	dark := 0
	for k, c := range [][2]int64{{80, 510}, {550, 970}, {1015, 1440}, {1480, 1905}} {
		s, n := 0, 0
		a, b := m.x(c[0]), m.x(c[1])
		step := (b - a) / 40
		if step < 1 {
			step = 1
		}
		for x := a; x < b; x += step {
			for row := 0; row < 2; row++ {
				rr, gg, bb := at(x, row)
				s += (rr + gg + bb) / 3
				n++
			}
		}
		if n > 0 {
			lum[k] = s / n
		}
		if lum[k] <= 120 {
			dark++
		}
	}
	// bảng mở = đủ vạch viền xanh + ít nhất 2 ô nền tối (trời sáng / cảnh sáng màu không bị nhận nhầm)
	if hits*4 < total*3 || dark < 2 {
		// 9/12: chữ thông báo của game hiện đè lên hàng tab (vd lúc server vừa làm đầy đói / khát) làm mất các vạch ở hàng tab
		// → xem thêm khung trái + phải của bảng (xa hàng tab): còn khung thì bảng vẫn mở, giữ tab cũ (tối đa 4 giây)
		if time.Since(time.Unix(0, gtOkAt.Load())) < 4*time.Second && gtFrameOpen(m) {
			return int(gtLastIdx.Load()), true
		}
		// 14/12 (z160): khung ANNOUNCEMENT (thông báo của server) đè lên gần hết hàng tab → trước đây coi là bảng game CHƯA mở
		// → bấm TAB lần 2 cho game = đóng mất bảng game, app hiện một mình sau ~1 giây. Có khung thông báo thì chỉ xem khung trái + phải.
		if gtBanner(m) {
			if gtFrameOpen(m) {
				return int(gtLastIdx.Load()), true
			}
			return -1, true
		}
		return -1, true
	}
	gtOkAt.Store(time.Now().UnixNano())
	best, second := 0, -1
	for k := 1; k < 4; k++ {
		if lum[k] > lum[best] {
			best = k
		}
	}
	for k := 0; k < 4; k++ {
		if k != best && (second < 0 || lum[k] > lum[second]) {
			second = k
		}
	}
	if lum[best] >= 140 && lum[best]-lum[second] >= 50 {
		gtLastIdx.Store(int32(best))
		return best, true
	}
	return int(gtLastIdx.Load()), true // đang chuyển tab / rê chuột (chưa rõ ô nào) → giữ tab cũ
}

var gtIdxN int          // số lần liên tiếp thấy đang ở tab khác của game (chưa ẩn app)
var gtOkAt atomic.Int64 // lần cuối thấy rõ hàng tab của bảng game

// gtBanner: 14/12 (z160) — khung ANNOUNCEMENT của server (viền xanh dương đậm ở giữa phía trên màn hình) đang hiện.
// Nhận ra bằng viền trên của khung: 1 vạch xanh dương MỎNG (ngay trên / dưới không xanh) ở y ≈ 36–41, thấy ở ≥ 16/20 cột mẫu
// x 700–1850 (đo trên màn 2560x1440). Thử trên 296 ảnh chụp màn hình cũ: ảnh có khung thông báo 20/20, các ảnh khác ≤ 3/20.
var gtBnMu sync.Mutex
var gtBnCap *dib

func gtBanner(m gtMapT) bool {
	x0, x1 := m.x(700), m.x(1850)
	ya, yb := m.y(26), m.y(52)
	W, H := x1-x0, yb-ya+1
	if W < 100 || H < 8 {
		return false
	}
	gtBnMu.Lock()
	defer gtBnMu.Unlock()
	if gtBnCap == nil || gtBnCap.w != W || gtBnCap.h != H {
		if gtBnCap != nil {
			gtBnCap.free()
		}
		gtBnCap = newDIB(W, H)
	}
	d := gtBnCap
	if d == nil {
		return false
	}
	scr, _, _ := pGetDC.Call(0)
	if scr == 0 {
		return false
	}
	r, _, _ := pBitBlt.Call(d.dc, 0, 0, uintptr(W), uintptr(H), scr, uintptr(x0), uintptr(ya), 0x00CC0020)
	pReleaseDC.Call(0, scr)
	if r == 0 {
		return false
	}
	blue := func(x, y int32) bool {
		if y < 0 || y >= H {
			return false
		}
		o := (int(y)*int(W) + int(x)) * 4
		rr, gg, bb := int(d.pix[o+2]), int(d.pix[o+1]), int(d.pix[o])
		return bb > 200 && rr < 90 && gg > 60 && gg < 160 && bb-gg > 90
	}
	fh := int32(m.fh)
	d1, d2 := fh*7/1440, fh*9/1440
	if d1 < 3 {
		d1 = 3
	}
	if d2 < 4 {
		d2 = 4
	}
	hits := 0
	for k := int32(0); k < 20; k++ {
		x := W * (2*k + 1) / 40
		for y := int32(0); y < H; y++ {
			if blue(x, y) && !blue(x, y-d1) && !blue(x, y+d2) {
				hits++
				break
			}
		}
	}
	return hits >= 16
}

// gtFrameOpen: khung dọc bên trái (x 48–54) và bên phải (x 2512–2518) của bảng TAB game còn hiện ở giữa màn hình không
func gtFrameOpen(m gtMapT) bool {
	ya, yb := m.y(300), m.y(1200)
	H := yb - ya
	if H < 20 {
		return false
	}
	side := func(xc int64) bool {
		x0 := m.x(xc) - 4
		W := int32(9)
		d := newDIB(W, H)
		if d == nil {
			return false
		}
		defer d.free()
		scr, _, _ := pGetDC.Call(0)
		if scr == 0 {
			return false
		}
		r, _, _ := pBitBlt.Call(d.dc, 0, 0, uintptr(W), uintptr(H), scr, uintptr(x0), uintptr(ya), 0x00CC0020)
		pReleaseDC.Call(0, scr)
		if r == 0 {
			return false
		}
		hit := 0
		for k := 0; k < 12; k++ {
			y := int(H) * (2*k + 1) / 24
			for x := 0; x < int(W); x++ {
				o := (y*int(W) + x) * 4
				rr, gg, bb := int(d.pix[o+2]), int(d.pix[o+1]), int(d.pix[o])
				if gg > 150 && bb > 160 && gg-rr > 35 {
					hit++
					break
				}
			}
		}
		return hit >= 9
	}
	return side(51) && side(2515)
}

// gtWatch: 9/12 — trong lúc app đang mở: người chơi bấm sang GROUP / MUTATIONS / NEST của game → app tạm ẩn,
// bấm lại STATUS REPORT → app hiện lại; bảng game bị đóng (Back / ESC) → ẩn luôn app.
var gtWatching atomic.Bool
var gtCloaked bool

func gtWatch() {
	for {
		if !gtWatching.CompareAndSwap(false, true) {
			return
		}
		gtWatchLoop()
		gtWatching.Store(false)
		if !tabIsOn() {
			return
		}
		// app vừa mở lại đúng lúc vòng theo dõi cũ thoát → theo dõi tiếp
	}
}

func gtWatchLoop() {
	gone, seen := 0, false
	wasYield := false // 12/12 (z53): vừa nhường chỗ (sang app khác: trình duyệt của ô VIETNAMULTRA.COM, Discord…) rồi quay lại
	gtMouseStart()
	defer gtMouseStop()
	defer miUpdate(-1)
	for tabIsOn() {
		if m, ok := gtMapOf(tabMonitor(findAppWindow())); ok {
			gtRowL.Store(m.x(56))
			gtRowT.Store(m.y(14))
			gtRowR.Store(m.x(1926))
			gtRowB.Store(m.y(113))
		}
		if time.Now().UnixNano() < gtFastUntil.Load() {
			time.Sleep(10 * time.Millisecond) // vừa bấm vào hàng tab của game → đọc dày
		} else {
			time.Sleep(50 * time.Millisecond)
		}
		if tabBusy.Load() {
			continue
		}
		if tabYielded.Load() {
			webTabShow(false)
			wasYield = true
			gtExpectAt.Store(0) // z207: người chơi sang app khác → không tự bấm TAB cho game nữa
			continue
		}
		if wasYield {
			// Lúc game nằm dưới app khác, game có thể tự đóng bảng TAB của nó → quay lại app thì không còn thấy bảng game.
			// Trước đây coi là "bảng game đã đóng" → app tự ẩn ngay khi người chơi vừa quay lại (rồi bấm TAB lại tự hiện).
			// Giờ: quay lại thì giữ app, chỉ tự ẩn khi đã thấy lại bảng game rồi bảng đó mới đóng.
			wasYield, seen, gone = false, false, 0
			logf("tab: quay lại app sau khi nhường chỗ → giữ app, chờ thấy lại bảng game")
		}
		if fg := foreground(); (fg != 0 && isCaptureTool(fg)) || capLowered || time.Since(capSeenAt) < 3*time.Second {
			gone = 0 // 9/12: đang chụp màn hình (khung chụp phủ lên màn hình) → không đoán bảng game, giữ nguyên app
			continue
		}
		h := findAppWindow()
		idx, ok := gtActive()
		if ok {
			miUpdate(idx) // 9/12: tab MUTATIONS của game → khung chú thích đột biến tiếng Việt bên phải
		}
		if h == 0 || !ok {
			continue
		}
		if idx >= 0 {
			seen = true
			gtNoBoardAt.Store(0) // game có bảng TAB trở lại → lần sau chờ bảng game như bình thường
			gtHealNoAt.Store(0)
			gtExpectAt.Store(0)
			if gtPageNB.Swap(false) { // z207: app hiện kiểu "không có bảng game" rồi bảng game mới hiện (máy yếu / vừa bấm lại) → xếp lại trang
				vbarPage(true)
			}
			webTabShow(true)
		}
		switch {
		case idx == 0:
			gtIdxN = 0
			gone = 0
			if gtCloaked {
				gtCloaked = false
				setPos(h, HWND_TOPMOST, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_SHOWWINDOW|SWP_NOACTIVATE) // lên trên game trước
				dwmCloak(h, false)                                                                       // rồi bỏ che → thấy ngay
				vbarRefresh()
				setPos(h, HWND_NOTOPMOST, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_SHOWWINDOW)
				setPos(h, HWND_TOP, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_SHOWWINDOW)
				forceForeground(h) // 9/12: game đang ở trước (vừa bấm tab của game) → kéo app lên trước, nếu không app nằm dưới game
				logf("tab: bảng game về STATUS REPORT → hiện lại app")
			}
		case idx > 0:
			gone = 0
			// 9/12: không có cú bấm chuột vào hàng tab của game → chờ thấy 3 lần liên tiếp (chữ thông báo của game làm sáng nhầm 1 ô)
			if !gtCloaked && time.Now().UnixNano() > gtFastUntil.Load() {
				if gtIdxN++; gtIdxN < 3 {
					break
				}
			}
			gtIdxN = 0
			if !gtCloaked {
				gtCloaked = true
				dwmCloak(h, true)
				vbarHide()
				logf("tab: người chơi xem tab %d của game → tạm ẩn app", idx)
			}
		default:
			gtIdxN = 0
			gone++
			if gone >= 2 {
				vbarHide()
				webTabShow(false) // chỉ ẩn ô website khi chắc chắn bảng game đã đóng (không nháy lúc chuyển tab)
			}
			// z207: app hiện một mình mà bảng game phải có (game lỡ phím TAB / nhận 2 lần TAB → mở rồi đóng) → bấm TAB lại cho game 1 lần
			if !seen && gone >= 6 && gtHealDue() && tabBusy.CompareAndSwap(false, true) {
				gtExpectAt.Store(0) // mỗi lần mở app chỉ bấm lại 1 lần
				ok2 := gtHeal(h)
				if !ok2 {
					gtHealNoAt.Store(time.Now().UnixMilli())
				}
				logf("tab: app hiện mà không có bảng game → bấm TAB lại cho game (bảng game hiện=%v)", ok2)
				gone = 0
				tabDrain()
				continue
			}
			// bảng game đã đóng (Back / ESC của game) → ẩn app. Chỉ khi đã thấy bảng game mở trong lần này
			// (app mở lúc game không có bảng TAB — vd đang ở màn hình chọn khủng long — thì không tự ẩn)
			if gone >= 3 && seen && tabBusy.CompareAndSwap(false, true) {
				gameTabOpen.Store(false)
				gtCloaked = false
				dwmCloak(h, true) // ẩn ngay
				tabHideFast.Store(true)
				tabHideNow()
				logf("tab: bảng game đã đóng → ẩn app")
				tabDrain()
			}
		}
		vbarRefresh()
	}
	gtCloaked = false
	gtExpectAt.Store(0) // z207: app đã ẩn → thôi chờ bảng game
	webTabShow(false)
	vbarRefresh()
}

// 9/12: một lần TAB = một việc, không chồng lệnh. Bấm TAB / ESC trong lúc đang xử lý lần trước → XẾP HÀNG
// (trước đây bị bỏ qua → bấm nhanh thấy như trễ / không ăn), làm ngay khi lần trước xong.
var tabBusy atomic.Bool
var tabPend atomic.Int32     // số lần TAB bấm thêm lúc đang bận
var tabPendClose atomic.Bool // ESC / nút VÀO GAME / CẤT KHO… lúc đang bận → đóng sau khi xong
var tabPressAt atomic.Int64

func tabPress() {
	now := time.Now().UnixNano()
	if now-tabPressAt.Swap(now) < int64(60*time.Millisecond) { // cùng 1 lần nhấn tới 2 đường (hook + phím tắt) → chỉ tính 1
		return
	}
	if !tabBusy.CompareAndSwap(false, true) {
		tabPend.Add(1)
		logf("tab: đang xử lý lần TAB trước → xếp hàng")
		return
	}
	tabPressOnce()
	tabDrain()
}

func tabPressOnce() {
	t0 := time.Now()
	defer func() {
		d := time.Since(t0)
		logf("tab: xong sau %s", d.Round(time.Millisecond))
		if tabIsOn() { // z211: thời gian nhấn TAB → app hiện (đo giật lag máy người chơi)
			go evalApp(fmt.Sprintf("window.__vnutPerfTab&&window.__vnutPerfTab(%d)", d.Milliseconds()))
		}
	}()
	if tabIsOn() { // app đang hiện (kể cả đang nhường chỗ) → đóng cả hai
		tabCloseBothLocked()
		return
	}
	if gameTabOpen.Load() { // app ẩn mà bảng game còn ghi là mở → xem thật sự còn mở không
		if open, info := gtPanelOpen(); open {
			logf("tab: bảng game còn mở (%s) → chỉ hiện app", info)
			vbarPage(true)
			webTabPrepare()
			tabShowNow()
			webTabReveal()
			go gtWatch()
			return
		}
		gameTabOpen.Store(false)
	}
	tabOpenBoth()
}

// tabDrain: làm nốt các lần bấm đã xếp hàng rồi mới nhả "đang bận"
func tabDrain() {
	for {
		for {
			if tabPendClose.Swap(false) {
				tabPend.Store(0)
				if tabIsOn() || gameTabOpen.Load() {
					tabCloseBothLocked()
				}
				continue
			}
			n := tabPend.Swap(0)
			if n == 0 {
				break
			}
			if n%2 == 1 { // bấm chẵn lần thì triệt tiêu nhau (mở rồi đóng)
				tabPressOnce()
			}
		}
		tabBusy.Store(false)
		if tabPend.Load() == 0 && !tabPendClose.Load() {
			return
		}
		if !tabBusy.CompareAndSwap(false, true) { // lần bấm mới vừa tự nhận việc
			return
		}
	}
}

// tabCloseBoth: đóng app + bảng TAB của game (ESC, nút VÀO GAME, CẤT KHO / LẤY RA / HẠ SÁT…)
func tabCloseBoth() {
	if !tabBusy.CompareAndSwap(false, true) {
		tabPendClose.Store(true)
		return
	}
	tabCloseBothLocked()
	tabDrain()
}

func tabCloseBothLocked() {
	vbarHide()
	defer vbarRefresh()
	defer webTabShow(false)
	h, gw := findAppWindow(), findGameWindow()
	idx, ok := gtActive()
	if h != 0 && gw != 0 && ok && idx >= 0 && !gameElevatedOverUs(gw) {
		// 9/12: giữ app nằm trên, đưa game lên trước, bấm TAB cho game → khi hàng tab của game mất thì ẩn app ngay
		keyHoldMu.Lock()
		setPos(h, HWND_TOPMOST, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE)
		tabCursorAway(gw) // z135: chuột đang nằm trên tên người chơi trong bảng TAB của game → game hiện "Click to copy" (bảng admin) rồi kẹt lại trên màn hình
		if foreground() != gw {
			forceForeground(gw)
			for i := 0; i < 15 && foreground() != gw; i++ {
				time.Sleep(10 * time.Millisecond)
			}
		}
		gtTapFast(VK_TAB) // 9/12: không chờ nhả phím TAB thật nữa (phím thật đã bị app giữ lại, game không thấy)
		got := gtWaitPanel(false, 450*time.Millisecond)
		if !got && tabFgIsGame() { // z70: game bỏ lỡ phím TAB → bảng game vẫn mở thì bấm lại 1 lần (không để app ẩn mà bảng game còn)
			if idx, ok := gtActive(); ok && idx >= 0 {
				logf("tab: bảng game chưa đóng sau 450ms → bấm TAB lại cho game")
				gtTapFast(VK_TAB)
				got = gtWaitPanel(false, 600*time.Millisecond)
			}
		}
		dwmCloak(h, true)
		webTabShow(false)
		setPos(h, HWND_NOTOPMOST, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE)
		keyHoldMu.Unlock()
		gtCloaked = false
		gameTabOpen.Store(false)
		tabHideFast.Store(true) // app đã được che → ẩn ngay, không chờ trang vẽ
		tabHideNow()
		logf("tab: đóng bảng game + app (bảng game mất=%v)", got)
		return
	}
	gtCloaked = false
	if h != 0 {
		dwmCloak(h, true) // ẩn ngay, không chờ
		tabHideFast.Store(true)
	}
	tabHideNow()
	if gameTabOpen.Load() {
		if ok { // đọc được hàng tab của game: bảng game đã đóng sẵn → không cần bấm gì cho game
			gameTabOpen.Store(false)
		} else {
			time.Sleep(150 * time.Millisecond)
			gameTabCloseAll(false)
		}
	}
}

// ---------- 9/12: ô thứ 5 "your-server.example.com" cạnh NEST trên hàng tab của bảng TAB game ----------

const webTabURL = "https://your-server.example.com"

var webTabOn atomic.Bool

//go:embed montserrat_web.ttf
var montserratWeb []byte
var webFontOnce sync.Once

func webTabFont() {
	webFontOnce.Do(func() {
		var n uint32
		p := gdi32.NewProc("AddFontMemResourceEx")
		r, _, _ := p.Call(uintptr(unsafe.Pointer(&montserratWeb[0])), uintptr(len(montserratWeb)), 0, uintptr(unsafe.Pointer(&n)))
		logf("tab: nạp phông Montserrat cho ô website: %v", r != 0)
	})
}

func webTabRect() RECT {
	m, ok := gtMapOf(tabMonitor(findAppWindow()))
	if !ok {
		return RECT{}
	}
	// đo trên màn 2560x1440: ô NEST x 1459–1926 (viền phải sáng tới 1924), giữa 2 ô của game cách ~1 điểm ảnh;
	// khung xanh phải từ 2512 → ô mới từ 1928 tới 2506, cách khung đúng bằng ô STATUS REPORT cách khung trái (5 điểm ảnh)
	return RECT{m.x(1928), m.y(16), m.x(2507), m.y(111)}
}

// 9/12: ô website là cửa sổ layered: nội dung đặt thẳng bằng UpdateLayeredWindow (không chờ luồng giao diện vẽ),
// luôn để "hiện" nhưng che bằng DWM khi không dùng → bỏ che là thấy ngay, cùng lúc với app.
var webTabReady atomic.Bool // đã vẽ sẵn cho lần mở này, chờ hiện cùng app
var webTabShown bool        // cửa sổ đã SHOWWINDOW (ẩn / hiện bằng che DWM)
var webTabLast RECT
var webTabZAt time.Time
var webTabMu sync.Mutex

// webTabPrepare: chụp nền game phía sau + vẽ ô vào cửa sổ (vẫn đang che). Gọi ngay khi bảng game vừa hiện, trước khi hiện app.
func webTabPrepare() bool {
	if webTabWnd == 0 {
		webTabMiss("chưa tạo cửa sổ")
		return false
	}
	r := webTabRect()
	if r.W() < 40 || r.H() < 12 {
		webTabMiss(fmt.Sprintf("không đo được chỗ đặt %v", r))
		return false
	}
	webTabMu.Lock()
	defer webTabMu.Unlock()
	if !webTabOn.Load() { // đang che → ảnh chụp không lẫn chính ô này
		webTabGrab(r)
	}
	webTabRender(r)
	webTabReady.Store(true)
	return true
}

func webTabRender(r RECT) {
	w, h := r.W(), r.H()
	d := newDIB(w, h)
	if d == nil {
		return
	}
	defer d.free()
	pSetBkMode.Call(d.dc, 1) // TRANSPARENT: chữ không có nền trắng
	webTabPaint(d.dc, RECT{0, 0, w, h})
	pGdiFlush.Call()
	for i := 3; i < len(d.pix); i += 4 {
		d.pix[i] = 255
	}
	if !webTabShown {
		dwmCloak(webTabWnd, true)
	}
	pt, sz, src := ulwPoint{r.Left, r.Top}, ulwSize{w, h}, ulwPoint{0, 0}
	blend := uint32(0x01FF0000)
	pUpdateLayeredWindow.Call(webTabWnd, 0, uintptr(unsafe.Pointer(&pt)), uintptr(unsafe.Pointer(&sz)), d.dc,
		uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), 2)
	if !webTabShown || r != webTabLast {
		setPos(webTabWnd, HWND_TOPMOST, r.Left, r.Top, w, h, SWP_NOACTIVATE|SWP_SHOWWINDOW)
		webTabShown, webTabZAt = true, time.Now()
	}
	webTabLast = r
}

// webTabReveal: bỏ che ô website đã vẽ sẵn (gọi ngay sau khi app vừa hiện)
func webTabReveal() {
	if !webTabReady.Swap(false) {
		return
	}
	if !webTabOn.Swap(true) {
		dwmCloak(webTabWnd, false)
		logf("tab: hiện ô VIETNAMULTRA.COM tại %v", webTabLast)
	}
}

func webTabShow(on bool) {
	if webTabWnd == 0 {
		return
	}
	if !on {
		webTabReady.Store(false)
		if webTabOn.Swap(false) {
			dwmCloak(webTabWnd, true)
			logf("tab: ẩn ô VIETNAMULTRA.COM")
		}
		vbarHide()
		return
	}
	if webTabOn.Load() {
		r := webTabRect()
		if r.W() < 40 || r.H() < 12 {
			return
		}
		webTabMu.Lock()
		if r != webTabLast {
			webTabRender(r) // đổi chỗ (đổi màn hình / cỡ game) → vẽ lại
		} else if time.Since(webTabZAt) > 2*time.Second {
			setPos(webTabWnd, HWND_TOPMOST, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE) // giữ nằm trên game
			webTabZAt = time.Now()
		}
		webTabMu.Unlock()
		return
	}
	if webTabPrepare() {
		webTabReveal()
	}
}

// ---- nền mờ (blur) giống các ô GROUP / MUTATIONS / NEST của game ----
var wtMu sync.Mutex
var wtBg *dib
var wtGrabAt time.Time

func webTabGrab(r RECT) {
	wtGrabAt = time.Now()
	w, h := r.W(), r.H()
	if w < 4 || h < 4 {
		return
	}
	d := newDIB(w, h)
	if d == nil {
		return
	}
	scr, _, _ := pGetDC.Call(0)
	ok := false
	if scr != 0 {
		rr, _, _ := pBitBlt.Call(d.dc, 0, 0, uintptr(w), uintptr(h), scr, uintptr(r.Left), uintptr(r.Top), 0x00CC0020)
		pReleaseDC.Call(0, scr)
		ok = rr != 0
	}
	if !ok {
		d.free()
		return
	}
	wtBlur(d.pix, int(w), int(h), int(h)/6+1)
	wtBlur(d.pix, int(w), int(h), int(h)/6+1)
	// 9/12: phần nền chụp được đã là nền tối của bảng game → chỉ nâng sáng nhẹ cho bằng ô GROUP / NEST (đo: ~ RGB 32,41,46)
	for y := 0; y < int(h); y++ {
		k := 0.95
		if y%3 == 0 {
			k = 0.88 // sọc ngang rất mờ như ô của game
		}
		for x := 0; x < int(w); x++ {
			o := (y*int(w) + x) * 4
			d.pix[o] = wtClamp(float64(d.pix[o])*k + 10)     // B
			d.pix[o+1] = wtClamp(float64(d.pix[o+1])*k + 11) // G
			d.pix[o+2] = wtClamp(float64(d.pix[o+2])*k + 11) // R
		}
	}
	wtMu.Lock()
	if wtBg != nil {
		wtBg.free()
	}
	wtBg = d
	wtMu.Unlock()
}

// wtBlur: làm mờ hộp (ngang rồi dọc), bán kính rad
func wtBlur(p []byte, w, h, rad int) {
	tmp := make([]int, len(p))
	for y := 0; y < h; y++ {
		for c := 0; c < 3; c++ {
			s, n := 0, 0
			for x := -rad; x < w+rad; x++ {
				if x+rad < w && x+rad >= 0 {
					s += int(p[(y*w+x+rad)*4+c])
					n++
				}
				if x-rad-1 >= 0 && x-rad-1 < w {
					s -= int(p[(y*w+x-rad-1)*4+c])
					n--
				}
				if x >= 0 && x < w && n > 0 {
					tmp[(y*w+x)*4+c] = s / n
				}
			}
		}
	}
	for x := 0; x < w; x++ {
		for c := 0; c < 3; c++ {
			s, n := 0, 0
			for y := -rad; y < h+rad; y++ {
				if y+rad < h && y+rad >= 0 {
					s += tmp[((y+rad)*w+x)*4+c]
					n++
				}
				if y-rad-1 >= 0 && y-rad-1 < h {
					s -= tmp[((y-rad-1)*w+x)*4+c]
					n--
				}
				if y >= 0 && y < h && n > 0 {
					p[(y*w+x)*4+c] = byte(s / n)
				}
			}
		}
	}
}

// webTabPaint: vẽ giống ô GROUP / MUTATIONS / NEST của game: nền xám đen, 1 viền xanh dày ~4% chiều cao (mép mờ), chữ in hoa Montserrat
func webTabPaint(dc uintptr, cr RECT) {
	webTabFont()
	w, h := cr.W(), cr.H()
	wtMu.Lock()
	if wtBg != nil && wtBg.w == w && wtBg.h == h {
		pBitBlt.Call(dc, 0, 0, uintptr(w), uintptr(h), wtBg.dc, 0, 0, 0x00CC0020) // nền game làm mờ + tối
	} else {
		fillRect(dc, cr, rgb(20, 26, 30))
	}
	wtMu.Unlock()
	t := h * 4 / 95
	if t < 2 {
		t = 2
	}
	box := func(r RECT, th int32, c uintptr) {
		fillRect(dc, RECT{r.Left, r.Top, r.Right, r.Top + th}, c)
		fillRect(dc, RECT{r.Left, r.Bottom - th, r.Right, r.Bottom}, c)
		fillRect(dc, RECT{r.Left, r.Top, r.Left + th, r.Bottom}, c)
		fillRect(dc, RECT{r.Right - th, r.Top, r.Right, r.Bottom}, c)
	}
	// viền xanh sát mép ô, đo từng điểm ảnh trên ô NEST của game: mép ngoài mờ · 2 lớp sáng · mép trong mờ · bóng tối
	cols := []uintptr{rgb(130, 192, 203), rgb(158, 231, 243), rgb(160, 235, 247), rgb(121, 175, 185), rgb(44, 59, 65)}
	u := t / 4
	if u < 1 {
		u = 1
	}
	for k, c := range cols {
		in := int32(k) * u
		box(RECT{in, in, w - in, h - in}, u, c)
	}
	fsz := h * 42 / 100
	f := fontFace(fsz, 400, "VNUT Montserrat")
	of, _, _ := pSelectObject.Call(dc, f)
	pSetTextColor.Call(dc, rgb(153, 224, 236))
	tr := cr
	pDrawTextW.Call(dc, uintptr(unsafe.Pointer(u16("VIETNAMULTRA.COM"))), ^uintptr(0), uintptr(unsafe.Pointer(&tr)), 0x25)
	pSelectObject.Call(dc, of)
}

func webTabClick() {
	logf("tab: bấm ô your-server.example.com → mở website")
	shellOpen(webTabURL)
}

// tabShowNow: 9/12 — hiện app ngay cả khi vừa ẩn xong (<250ms, tabToggle bỏ qua lần bấm quá sát) → chờ đủ rồi hiện,
// trước đây bấm TAB liên tục thì bảng game hiện mà app không lên, phải bấm thêm lần nữa.
func tabShowNow() {
	for i := 0; i < 4 && !tabIsOn(); i++ {
		if d := tabDebounce + 5*time.Millisecond - time.Since(tabLastGet()); d > 0 {
			time.Sleep(d)
		}
		tabHotkey()
	}
}

// tabHideNow: ẩn app ngay cả khi vừa mở (<tabDebounce) — chờ đủ rồi ẩn
func tabHideNow() {
	skHideFast() // z206: khung khủng long 3D (cửa sổ riêng) ẩn cùng lúc với app
	for i := 0; i < 4 && tabIsOn(); i++ {
		if d := tabDebounce + 5*time.Millisecond - time.Since(tabLastGet()); d > 0 {
			time.Sleep(d)
		}
		tabToggle(false)
	}
	tabHideFast.Store(false)
}

func wtClamp(v float64) byte {
	if v > 255 {
		return 255
	}
	if v < 0 {
		return 0
	}
	return byte(v)
}

// 12/12 (z51): ghi lý do ô VIETNAMULTRA.COM không hiện (tối đa 1 lần / 30 giây) — để tra nhật ký khi người chơi báo thiếu ô
var webTabMissAt time.Time

func webTabMiss(why string) {
	if time.Since(webTabMissAt) > 30*time.Second {
		webTabMissAt = time.Now()
		logf("tab: không hiện được ô VIETNAMULTRA.COM: %s", why)
	}
}

// 7.9.257: mở app bằng TAB → đưa chuột vào GIỮA màn hình game (lúc đóng app chuột bị dời ra góc trên-phải — z135 —
// nên lần mở sau chuột hiện ở góc, người chơi phải kéo xa). Không có cửa sổ game → giữa cửa sổ app.
func tabCursorCenter(gw, h uintptr) {
	var r RECT
	ok := uintptr(0)
	if gw != 0 {
		ok, _, _ = pGetWindowRect.Call(gw, uintptr(unsafe.Pointer(&r)))
	}
	if (ok == 0 || r.Right-r.Left < 200) && h != 0 {
		ok, _, _ = pGetWindowRect.Call(h, uintptr(unsafe.Pointer(&r)))
	}
	if ok == 0 || r.Right-r.Left < 200 || r.Bottom-r.Top < 200 {
		return
	}
	cx, cy := int(r.Left+r.Right)/2, int(r.Top+r.Bottom)/2
	pSetCursorPos.Call(uintptr(cx), uintptr(cy))
	// 13/12 20:54 (chủ server báo vẫn bị): bảng TAB của game hiện chuột ở chỗ game nhớ — góc trên-phải, chỗ app dời chuột ra lúc đóng
	// (tabCursorAway) — và có thể đặt lại SAU khi app đã đưa chuột vào giữa. Kiểm tra lại vài lần trong ~1,3 giây: chuột còn nằm ở góc đó
	// (người chơi chưa đụng chuột) thì đưa lại vào giữa. Người chơi đã di chuột đi chỗ khác thì thôi.
	px, py := int(r.Right)-3, int(r.Top)+3
	go func() {
		fixed := 0
		for _, d := range []int{60, 120, 200, 350, 600} {
			time.Sleep(time.Duration(d) * time.Millisecond)
			if !tabIsOn() {
				break
			}
			var p POINT
			if g, _, _ := pGetCursorPos.Call(uintptr(unsafe.Pointer(&p))); g == 0 {
				continue
			}
			if dx, dy := int(p.X)-px, int(p.Y)-py; dx > -90 && dx < 90 && dy > -90 && dy < 90 {
				pSetCursorPos.Call(uintptr(cx), uintptr(cy))
				fixed++
			}
		}
		if fixed > 0 {
			logf("tab: game đặt lại chuột về góc trên-phải %d lần → đã đưa lại vào giữa màn hình", fixed)
		}
	}()
}

// z135 (13/12): trước khi trả lại game và đóng bảng TAB, dời chuột ra góc trên-phải cửa sổ game (chỗ trống)
// → game không bắt chuột đang trỏ vào tên người chơi (bảng admin hiện ô "Click to copy" và để kẹt lại khi bảng đóng).
func tabCursorAway(gw uintptr) {
	var r RECT
	if ok, _, _ := pGetWindowRect.Call(gw, uintptr(unsafe.Pointer(&r))); ok == 0 || r.Right-r.Left < 200 {
		return
	}
	pSetCursorPos.Call(uintptr(int(r.Right)-3), uintptr(int(r.Top)+3))
}
