//go:build windows

package main

// 12/12 tối (z111): XỔ SỐ VIỆT NAM ULTRA.
//   - F3 trong game (chỉ trong server VNUT): cửa sổ app thu nhỏ thành khung đứng bên phải màn hình (giống khung chat F4),
//     trang chỉ hiện bảng xổ số (xs.js). F3 / ESC / nút × đóng, quay lại game. Không nằm trong app TAB.
//   - Nhãn quảng cáo luôn hiện bên phải màn hình game: "F3 · XỔ SỐ 20:00", giải nhất, đếm ngược khoá sổ / kết quả vừa quay.
//   - Popup kết quả 20:00 cho mọi người (trang báo qua lệnh xspop sau khi xem mình có trúng không).
// Số liệu (giá vé, giải, kết quả) đi kèm /v1/online?av=1 mà app vẫn hỏi 1 lần / phút → không thêm lượt hỏi Trạm.

import (
	_ "embed"
	"encoding/json"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"
)

/* ---------------- số liệu từ Trạm ---------------- */

type xsRes struct {
	D  string     `json:"d"`
	At int64      `json:"at"`
	N  []int      `json:"n"`
	C  []int      `json:"c"`
	Nm [][]string `json:"nm"`
	S  int        `json:"s"`
}

type xsInfoT struct {
	P int    `json:"p"`
	Z []int  `json:"z"`
	H int    `json:"h"`
	R *xsRes `json:"r"`
}

var (
	xsMu   sync.Mutex
	xsInfo = xsInfoT{P: 10, Z: []int{1000, 500, 300}, H: 20}
)

// online.go gọi mỗi phút: cập nhật nhãn + báo trang (trang xem mình có trúng không rồi nhờ hiện popup)
func xsOnlineSet(raw json.RawMessage) {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return
	}
	var v xsInfoT
	if json.Unmarshal(raw, &v) != nil {
		return
	}
	xsMu.Lock()
	if v.P > 0 {
		xsInfo.P = v.P
	}
	if len(v.Z) == 3 {
		xsInfo.Z = v.Z
	}
	if v.H > 0 && v.H < 24 {
		xsInfo.H = v.H
	}
	xsInfo.R = v.R
	xsMu.Unlock()
	if v.R != nil && len(v.R.N) == 3 {
		wvEval("window.__vnutXsDraw&&window.__vnutXsDraw(" + jsStr(s) + ")")
	}
}

func xsInfoGet() xsInfoT {
	xsMu.Lock()
	defer xsMu.Unlock()
	return xsInfo
}

// dòng 3 của nhãn: kết quả vừa quay (1 giờ) · đang quay · đếm ngược tới khoá sổ 19:59
func xsLine3(now time.Time, inf xsInfoT) string {
	vn := now.UTC().Add(7 * time.Hour)
	day := vn.Format("2006-01-02")
	due := time.Date(vn.Year(), vn.Month(), vn.Day(), inf.H, 0, 0, 0, time.UTC).Add(-7 * time.Hour)
	cls := due.Add(-time.Minute)
	if r := inf.R; r != nil && len(r.N) == 3 && now.Unix()-r.At < 3600 && now.Unix() >= r.At {
		return "Kết quả: " + xsNum3(r.N[0]) + " · " + xsNum3(r.N[1]) + " · " + xsNum3(r.N[2])
	}
	if !now.Before(cls) && now.Before(due.Add(15*time.Minute)) && (inf.R == nil || inf.R.D != day) {
		return "Đang quay số…"
	}
	next := cls
	if !now.Before(cls) {
		next = cls.Add(24 * time.Hour)
	}
	s := int(next.Sub(now).Seconds())
	if s < 0 {
		s = 0
	}
	h, m, x := s/3600, s%3600/60, s%60
	two := func(v int) string {
		if v < 10 {
			return "0" + itoa(v)
		}
		return itoa(v)
	}
	return "Khoá sổ sau " + two(h) + ":" + two(m) + ":" + two(x)
}

/* ---------------- cửa sổ ---------------- */

// 12/12 22:42: nhãn không hiện liên tục — 10 phút hiện 1 lần (phút :00, :10, :20…), mỗi lần 1 phút,
// trượt vào từ mép phải màn hình game rồi trượt ra phải và ẩn (phần trượt quá mép bị cắt, không lấn sang màn hình bên cạnh)
const (
	xsLblCycle = 600 // giây
	xsLblOnFor = 60
	xsSlideIn  = 450 * time.Millisecond
	xsSlideOut = 380 * time.Millisecond
)

func xsLblSched(now time.Time) bool { return now.Unix()%xsLblCycle < xsLblOnFor }

var (
	xsLblPhase int // 0 ẩn · 1 đang trượt vào · 2 đang hiện · 3 đang trượt ra
	xsLblPhT0  time.Time
	xsLblPhS0  float64 // phần trượt (0..1) lúc bắt đầu pha (đổi hướng giữa chừng không giật)
	xsLblSlide = 1.0   // 0 = nằm đúng chỗ · 1 = đã trượt hẳn ra ngoài (lúc đầu: đang ẩn ngoài mép)
)

var (
	xsLblWnd   uintptr
	xsPopWnd   uintptr
	xsLblShown bool
	xsLblMu    sync.Mutex
	xsLblCur   *xsLbl
	xsLblBuf   *dib
	xsLblPos   RECT
	xsLblKey   string
	xsLblT0    = time.Now()
)

func xsInit() {
	exs := uintptr(WS_EX_TOPMOST | WS_EX_TOOLWINDOW | WS_EX_LAYERED | WS_EX_NOACTIVATE | WS_EX_TRANSPARENT)
	xsLblWnd, _, _ = pCreateWindowExW.Call(exs, uintptr(unsafe.Pointer(u16("VNUTOverlay"))), uintptr(unsafe.Pointer(u16("VNUT Xo So"))),
		WS_POPUP, 0, 0, 10, 10, 0, 0, hInst, 0)
	xsPopWnd, _, _ = pCreateWindowExW.Call(exs, uintptr(unsafe.Pointer(u16("VNUTOverlay"))), uintptr(unsafe.Pointer(u16("VNUT Xo So Ket Qua"))),
		WS_POPUP, 0, 0, 10, 10, 0, 0, hInst, 0)
	go xsLabelLoop()
	go xsLabelAnim()
	go xsPopLoop()
}

// cỡ theo chiều cao màn hình game (HUD của game cũng co theo chiều cao, không theo DPI của Windows)
func xsScale(area RECT) float64 {
	k := float64(area.H()) / 1080 * 1.1
	if k < 0.85 {
		k = 0.85
	}
	return k
}

// nhãn: mép phải, 20% chiều cao; popup kết quả ngay dưới nhãn (trên cụm ô HUD góc dưới bên phải của game)
func xsLblRect(area RECT) (k float64, r RECT) {
	k = xsScale(area)
	kl := k * 0.78 // 12/12 22:42: nhãn nhỏ lại (chủ server yêu cầu)
	w, h := int32(xsLblW*kl), int32(xsLblH*kl)
	x := area.Right - w - int32(10*k)
	y := area.Top + int32(float64(area.H())*0.20)
	return k, RECT{x, y, x + w, y + h}
}

func xsLabelLoop() {
	for {
		time.Sleep(400 * time.Millisecond)
		xsTbTick()
		g, inGame := gameForeground()
		want := inGame && !overlayMode() && !tabIsOn() && !aiOnly.Load() && !xsOnly.Load() && isRevealed() && !srvLocked() && srvInWorld()
		var area RECT
		ok := false
		if want {
			area, ok = windowRect(g)
			ok = ok && area.W() >= 400
		}
		if !want || !ok {
			xsLblMu.Lock()
			xsLblPhase, xsLblSlide = 0, 1
			xsLblMu.Unlock()
			if xsLblShown {
				pShowWindow.Call(xsLblWnd, SW_HIDE)
				xsLblShown = false
			}
			continue
		}
		_, lr := xsLblRect(area)
		w, h := lr.W(), lr.H()
		inf := xsInfoGet()
		l2 := "Giải nhất " + xsN(xsAt(inf.Z, 0, 1000)) + " ULTRA"
		l3 := xsLine3(time.Now(), inf)
		hr := itoa(inf.H) + ":00"
		key := itoa(int(w)) + "x" + itoa(int(h)) + "|" + hr + "|" + l2 + "|" + l3
		// 13/12: F2 của chủ server ép hiện 20 giây · popup đếm ngược khởi động lại đang hiện (cùng góc phải) → nhãn nhường chỗ
		vis := (xsLblSched(time.Now()) || time.Now().UnixNano() < xsLblForce.Load()) && !rsActive.Load()
		xsLblMu.Lock()
		if key != xsLblKey || xsLblCur == nil {
			xsLblCur = xsLblBuild(int(w), int(h), "XỔ SỐ", hr, l2, l3)
			xsLblKey = key
		}
		xsLblPos = lr
		if vis && (xsLblPhase == 0 || xsLblPhase == 3) {
			xsLblPhase, xsLblPhT0, xsLblPhS0 = 1, time.Now(), xsLblSlide
		} else if !vis && (xsLblPhase == 1 || xsLblPhase == 2) {
			xsLblPhase, xsLblPhT0, xsLblPhS0 = 3, time.Now(), xsLblSlide
		}
		xsLblMu.Unlock()
	}
}

// vẽ + đặt nhãn: 25 hình / giây khi đứng yên (viền nhịp thở, vệt sáng, đồng hồ), 60 hình / giây lúc trượt
func xsLabelAnim() {
	for {
		xsLblMu.Lock()
		ph := xsLblPhase
		xsLblMu.Unlock()
		if ph == 1 || ph == 3 {
			time.Sleep(15 * time.Millisecond)
		} else {
			time.Sleep(40 * time.Millisecond)
		}
		if ph == 0 && !xsLblShown {
			time.Sleep(200 * time.Millisecond)
			continue
		}
		xsLblMu.Lock()
		vw := xsLabelFrame()
		done := xsLblPhase == 0
		pos := xsLblPos
		xsLblMu.Unlock()
		if done || vw <= 0 {
			if xsLblShown {
				pShowWindow.Call(xsLblWnd, SW_HIDE)
				xsLblShown = false
			}
			rsideDel("xslbl")
			continue
		}
		rsideSet("xslbl", pos) // 13/12: chỗ đứng chung mép phải (rside.go)
		if !xsLblShown || !isVisible(xsLblWnd) {
			setPos(xsLblWnd, HWND_TOPMOST, pos.Right-vw, pos.Top, vw, pos.H(), SWP_NOACTIVATE|SWP_SHOWWINDOW)
			xsLblShown = true
		}
	}
}

// phần trượt theo pha + thời gian (gọi khi đang giữ xsLblMu)
func xsLblSlideNow() float64 {
	switch xsLblPhase {
	case 1: // vào: chậm dần
		f := float64(time.Since(xsLblPhT0)) / float64(xsSlideIn)
		if f >= 1 {
			xsLblPhase, xsLblSlide = 2, 0
			return 0
		}
		e := 1 - math.Pow(1-f, 3)
		xsLblSlide = xsLblPhS0 * (1 - e)
	case 2:
		xsLblSlide = 0
	case 3: // ra: nhanh dần
		f := float64(time.Since(xsLblPhT0)) / float64(xsSlideOut)
		if f >= 1 {
			xsLblPhase, xsLblSlide = 0, 1
			return 1
		}
		xsLblSlide = xsLblPhS0 + (1-xsLblPhS0)*f*f*f
	default:
		xsLblSlide = 1
	}
	return xsLblSlide
}

// gọi khi đang giữ xsLblMu; trả bề rộng phần đang hiện (0 = đã trượt hết ra ngoài)
func xsLabelFrame() int32 {
	L := xsLblCur
	if L == nil {
		return 0
	}
	w, h := int32(L.w), int32(L.h)
	if xsLblBuf == nil || xsLblBuf.w != w || xsLblBuf.h != h {
		if xsLblBuf != nil {
			xsLblBuf.free()
		}
		xsLblBuf = newDIB(w, h)
	}
	d := xsLblBuf
	if d == nil || len(d.pix) != len(L.base) {
		return 0
	}
	s := int32(math.Round(xsLblSlideNow() * float64(w)))
	vw := w - s
	if vw <= 0 {
		return 0
	}
	L.frame(time.Since(xsLblT0).Seconds(), d.pix)
	p := xsLblPos
	// trượt sang phải: phần bên trái của nhãn hiện từ x + s, phần quá mép phải bị cắt
	pt, sz, src := ulwPoint{p.Left + s, p.Top}, ulwSize{vw, h}, ulwPoint{0, 0}
	blend := uint32(0x01FF0000)
	pUpdateLayeredWindow.Call(xsLblWnd, 0, uintptr(unsafe.Pointer(&pt)), uintptr(unsafe.Pointer(&sz)), d.dc,
		uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), 2)
	return vw
}

func xsLabelHideNow() {
	xsLblMu.Lock()
	xsLblPhase, xsLblSlide = 0, 1
	xsLblMu.Unlock()
	rsideDel("xslbl")
	if xsLblWnd != 0 && xsLblShown {
		pShowWindow.Call(xsLblWnd, SW_HIDE)
		xsLblShown = false
	}
}

/* ---------------- popup kết quả ---------------- */

// 14/12 (chủ server): tiếng guồng số khi quay — "cạch" mỗi nấc chữ số sắp dừng, "CẠCH" khi chốt 1 chữ số (tự tổng hợp, không bản quyền)
//
//go:embed xsclick.wav
var xsClickWav []byte

//go:embed xslock.wav
var xsLockWav []byte

func xsSnd(b []byte) {
	if len(b) == 0 {
		return
	}
	const sndAsync, sndNoDefault, sndMemory = 0x0001, 0x0002, 0x0004
	procPlaySound.Call(uintptr(unsafe.Pointer(&b[0])), 0, sndAsync|sndNoDefault|sndMemory)
}

// giọng Thùy Trang báo tới giờ quay (Trạm / EverAI, câu đã lưu sẵn trên Trạm → không tốn lượt), tải trước khi có kết quả kỳ mới
const xsVoiceLine = "Đã đến giờ quay xổ số Viet Nam Ultra! Mời các bạn cùng xem kết quả!"
const xsIntro = 4500 * time.Millisecond // chờ giọng đọc xong rồi mới quay

var xsPopQ struct {
	sync.Mutex
	sp  *xsPopSpec
	at  time.Time
	key string
}

// trang gửi (lệnh xspop): kết quả kỳ vừa quay + giải mình trúng (nếu có)
func xsPopShow(msg string) {
	var sp xsPopSpec
	if json.Unmarshal([]byte(msg), &sp) != nil || len(sp.N) != 3 {
		return
	}
	sp.Prc = xsInfoGet().P
	xsPopQ.Lock()
	if xsPopQ.key != sp.D {
		xsPopQ.sp, xsPopQ.at, xsPopQ.key = &sp, time.Now(), sp.D
	}
	xsPopQ.Unlock()
	logf("xổ số: kết quả kỳ %s %v · mình trúng %d giải", sp.D, sp.N, len(sp.Me))
	go voiceTTS(xsVoiceLine, 0) // tải trước giọng đọc (có sẵn ở máy thì thôi)
}

// chờ lúc đang ở trong game (không mở app / bảng F3) rồi hiện: trượt vào từ mép phải, đứng 16 giây (trúng: 26 giây), trượt ra
func xsPopLoop() {
	for {
		time.Sleep(300 * time.Millisecond)
		xsPopQ.Lock()
		sp, at := xsPopQ.sp, xsPopQ.at
		xsPopQ.Unlock()
		if sp == nil {
			continue
		}
		if time.Since(at) > 30*time.Minute { // lâu quá không vào game → thôi
			xsPopQ.Lock()
			xsPopQ.sp = nil
			xsPopQ.Unlock()
			continue
		}
		g, inGame := gameForeground()
		if !inGame || tabIsOn() || aiOnly.Load() || xsOnly.Load() || !isRevealed() || srvLocked() || !srvInWorld() {
			continue
		}
		area, ok := windowRect(g)
		if !ok || area.W() < 400 {
			continue
		}
		xsPopQ.Lock()
		xsPopQ.sp = nil
		xsPopQ.Unlock()
		xsPopRun(g, area, *sp)
	}
}

func xsPopRun(g uintptr, area RECT, sp xsPopSpec) {
	k, lr := xsLblRect(area)
	w, h := int32(xsPopW*k), int32(xsPopH*k)
	// 14/12: mở ra bằng hiệu ứng quay từng chữ số (xsRollAt) — khung đầu: giải nhất đang quay, giải nhì / ba còn "?"
	seed := uint64(time.Now().UnixNano())
	rnd := func(i int) int { x := seed + uint64(i)*0x9E3779B97F4A7C15; x ^= x >> 29; x *= 0xBF58476D1CE4E5B9; x ^= x >> 32; return int(x % 10) }
	r0, _ := xsRollAt(sp, -int64(xsIntro), rnd)
	pix := xsPopFrame(int(w), int(h), sp, &r0)
	d := newDIB(w, h)
	if d == nil {
		return
	}
	defer d.free()
	copy(d.pix, pix)
	tx := area.Right - w - int32(6*k)
	y, _ := rsideFindY("xspop", tx, area.Right, lr.Bottom+int32(14*k), h, int32(8*k), area.Bottom) // 13/12: né popup mép phải đang hiện
	rsideSet("xspop", RECT{tx, y, area.Right, y + h})
	defer rsideDel("xspop")
	xsPopAbort.Store(false)
	put := func(x int32) { // x = mép trái lúc trượt; phần quá mép phải của khung bị cắt
		s := x - tx
		if s < 0 {
			s = 0
		}
		vw := w - s
		if vw < 1 {
			vw = 1
		}
		pt, sz, src := ulwPoint{tx + s, y}, ulwSize{vw, h}, ulwPoint{0, 0}
		blend := uint32(0x01FF0000)
		pUpdateLayeredWindow.Call(xsPopWnd, 0, uintptr(unsafe.Pointer(&pt)), uintptr(unsafe.Pointer(&sz)), d.dc,
			uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), 2)
	}
	x0 := tx + w
	put(x0)
	setPos(xsPopWnd, HWND_TOPMOST, x0-1, y, 1, h, SWP_NOACTIVATE|SWP_SHOWWINDOW)
	go playTing()        // "ting" báo popup hiện
	go voiceSayExactCat("xs", xsVoiceLine) // "Đã đến giờ quay xổ số…" (theo âm lượng GIỌNG NÓI của app)
	slide := func(from, to int32, dur time.Duration, out bool) {
		t0 := time.Now()
		for {
			f := float64(time.Since(t0)) / float64(dur)
			if f >= 1 {
				put(to)
				return
			}
			e := 1 - math.Pow(1-f, 3) // vào: chậm dần
			if out {
				e = f * f * f // ra: nhanh dần
			}
			put(from + int32(float64(to-from)*e))
			time.Sleep(12 * time.Millisecond)
		}
	}
	slide(x0, tx, 300*time.Millisecond, false)
	// quay số: ~25 khung / giây tới khi dừng đủ 9 chữ số (≈ 9 giây); mở app / rời game giữa chừng → cất popup luôn
	quit := func() bool {
		_, inGame := gameForeground()
		return !inGame || tabIsOn() || xsOnly.Load() || aiOnly.Load() || xsPopAbort.Load()
	}
	tr := time.Now().Add(xsIntro - 300*time.Millisecond) // tính cả lúc trượt vào
	tick, lk := -1, 0
	nf := time.Now()
	for {
		r, _ := xsRollAt(sp, time.Since(tr).Nanoseconds(), rnd)
		copy(d.pix, xsPopFrame(int(w), int(h), sp, &r))
		put(tx)
		if r.Lk > lk {
			xsSnd(xsLockWav)
		} else if r.Cd == 0 && r.Tick != tick && !r.Done {
			xsSnd(xsClickWav)
		}
		tick, lk = r.Tick, r.Lk
		if r.Done {
			break
		}
		if quit() {
			slide(tx, tx+w, 240*time.Millisecond, true)
			pShowWindow.Call(xsPopWnd, SW_HIDE)
			logf("xổ số: popup kết quả kỳ %s bị cất giữa lúc quay (mở app / rời game)", sp.D)
			return
		}
		// z192: ~60 khung / giây theo nhịp cố định (trước: nghỉ 40ms + thời gian vẽ ≈ 20 khung / giây → giật)
		nf = nf.Add(16 * time.Millisecond)
		if d := time.Until(nf); d > 0 {
			time.Sleep(d)
		} else {
			nf = time.Now()
		}
	}
	if len(sp.Me) > 0 {
		go playTing()
	}
	hold := 16 * time.Second
	if len(sp.Me) > 0 {
		hold = 26 * time.Second
	}
	t0 := time.Now()
	for time.Since(t0) < hold {
		time.Sleep(200 * time.Millisecond)
		if _, inGame := gameForeground(); !inGame || tabIsOn() || xsOnly.Load() || aiOnly.Load() || xsPopAbort.Load() { // mở app / rời game / F2 thử tiếp → cất ngay
			break
		}
	}
	slide(tx, tx+w, 240*time.Millisecond, true)
	pShowWindow.Call(xsPopWnd, SW_HIDE)
}

/* ---------------- F3: bảng xổ số riêng ---------------- */

var (
	xsOnly  atomic.Bool
	xsReady = make(chan struct{}, 4)
	xsTbHid bool
	xsOffAt time.Time
	xsSnap  *dib
)

func f3Xs() {
	if xsOnly.Load() {
		h := findAppWindow()
		if h != 0 && foreground() != h {
			setPos(h, HWND_TOP, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_SHOWWINDOW)
			forceForeground(h)
			return
		}
		xsOnlyOff()
		return
	}
	if tabIsOn() {
		return // đang mở app TAB: xổ số không nằm trong app (trang tự nhắc)
	}
	if aiOnly.Load() {
		aiOnlyOff()
		aiTbHid = false // bảng xổ số tự giữ Taskbar ẩn
		time.Sleep(120 * time.Millisecond)
	}
	xsOnlyOn()
}

func xsOnlyOn() {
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
	hh := mon.H() - int32(110*k)
	if mx := int32(900 * k); hh > mx {
		hh = mx
	}
	w := hh * 540 / 900
	x := mon.Right - w - int32(24*k)
	y := mon.Top + (mon.H()-hh)/2
	xsOnly.Store(true)
	mmRegionClear(0) // 7.9.257: bỏ vùng cắt của bản đồ to (nếu còn)
	aiLabelHide()
	xsLabelHideNow()
	fsState.Lock()
	fsState.ready = false // lần bấm TAB sau: đặt lại cỡ toàn màn hình
	fsState.Unlock()
	noTransitions(h)
	tabStashed = true
	for len(xsReady) > 0 {
		<-xsReady
	}
	xsCoverSnap(x, y, w, hh) // hiện ngay ảnh bảng lần trước trong lúc trang đổi giao diện
	setPos(h, HWND_TOP, x, y, w, hh, SWP_NOACTIVATE)
	s.eval("window.__vnutXsOnly&&window.__vnutXsOnly(true)")
	xsTbHid = true
	setTaskbarHidden(true)
	dwmCloak(h, false)
	setPos(h, HWND_TOP, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_SHOWWINDOW)
	forceForeground(h)
	go func() {
		select {
		case <-xsReady:
		case <-time.After(700 * time.Millisecond):
		}
		time.Sleep(80 * time.Millisecond)
		aiCoverHide()
		time.Sleep(350 * time.Millisecond)
		if xsOnly.Load() {
			if hw := findAppWindow(); hw != 0 && foreground() == hw {
				if r, ok := windowRect(hw); ok {
					xsSnapTake(r)
				}
			}
		}
	}()
	go playTing()
	logf("F3: bảng xổ số %dx%d", w, hh)
}

func xsOnlyOff() {
	if !xsOnly.Swap(false) {
		return
	}
	xsOffAt = time.Now()
	h := findAppWindow()
	aiCoverHide()
	if r, ok := windowRect(h); ok && h != 0 && foreground() == h {
		xsSnapTake(r)
	}
	if h != 0 {
		tabStash(h)
	}
	if g := findGameWindow(); g != 0 {
		forceForeground(g)
	}
	if xsTbHid {
		go func() {
			time.Sleep(350 * time.Millisecond)
			if !xsOnly.Load() && xsTbHid {
				xsTbHid = false
				setTaskbarHidden(false)
			}
		}()
	}
	if s := currentSession(); s != nil {
		s.eval("window.__vnutXsOnly&&window.__vnutXsOnly(false)")
	}
	aiStale.Store(true)
	logf("F3: đóng bảng xổ số")
}

// Taskbar: ẩn khi bảng xổ số đang ở trước; bấm ra game / app khác → trả lại
func xsTbTick() {
	app := findAppWindow()
	fg := foreground()
	if !xsOnly.Load() || app == 0 || fg != app {
		if xsTbHid && time.Since(xsOffAt) > 400*time.Millisecond {
			xsTbHid = false
			setTaskbarHidden(false)
		}
		return
	}
	if !xsTbHid {
		xsTbHid = true
		setTaskbarHidden(true)
	}
}

func xsSnapTake(r RECT) {
	w, h := r.W(), r.H()
	if w < 50 || h < 50 {
		return
	}
	if xsSnap == nil || xsSnap.w != w || xsSnap.h != h {
		if xsSnap != nil {
			xsSnap.free()
		}
		xsSnap = newDIB(w, h)
	}
	if xsSnap == nil {
		return
	}
	scr, _, _ := pGetDC.Call(0)
	if scr == 0 {
		return
	}
	pBitBlt.Call(xsSnap.dc, 0, 0, uintptr(w), uintptr(h), scr, uintptr(r.Left), uintptr(r.Top), 0x00CC0020)
	pReleaseDC.Call(0, scr)
	for i := 3; i < len(xsSnap.pix); i += 4 {
		xsSnap.pix[i] = 255
	}
}

// ảnh bảng lần trước đúng chỗ; chưa có ảnh / khác cỡ → tấm phủ trắng có dải đỏ (giống bảng)
func xsCoverSnap(x, y, w, h int32) {
	if aiCoverWnd == 0 || w <= 0 || h <= 0 {
		return
	}
	src := xsSnap
	if src == nil || src.w != w || src.h != h {
		if aiCoverBuf == nil || aiCoverBuf.w != w || aiCoverBuf.h != h {
			if aiCoverBuf != nil {
				aiCoverBuf.free()
			}
			aiCoverBuf = newDIB(w, h)
		}
		src = aiCoverBuf
		if src == nil {
			return
		}
		fill := func(r RECT, c uintptr) {
			b, _, _ := pCreateSolidBrush.Call(c)
			pFillRect.Call(src.dc, uintptr(unsafe.Pointer(&r)), b)
			pDeleteObject.Call(b)
		}
		hd := h * 92 / 900
		fill(RECT{0, 0, w, h}, rgb(0xff, 0xff, 0xff))
		fill(RECT{0, 0, w, hd}, rgb(0xd8, 0x1e, 0x2c))
		fill(RECT{0, hd, w, hd + h*5/900 + 1}, rgb(0xff, 0xc2, 0x1a))
		fill(RECT{0, h - h*34/900, w, h}, rgb(0x14, 0x21, 0x5b))
		pGdiFlush.Call()
		for i := 3; i < len(src.pix); i += 4 {
			src.pix[i] = 255
		}
	}
	pt, sz, sp := ulwPoint{x, y}, ulwSize{w, h}, ulwPoint{0, 0}
	blend := uint32(0x01FF0000)
	pUpdateLayeredWindow.Call(aiCoverWnd, 0, uintptr(unsafe.Pointer(&pt)), uintptr(unsafe.Pointer(&sz)), src.dc,
		uintptr(unsafe.Pointer(&sp)), 0, uintptr(unsafe.Pointer(&blend)), 2)
	setPos(aiCoverWnd, HWND_TOPMOST, x, y, w, h, SWP_NOACTIVATE|SWP_SHOWWINDOW)
}
