//go:build windows

package main

// 13/12: cửa sổ popup ĐẾM NGƯỢC KHỞI ĐỘNG LẠI MÁY CHỦ (mẫu A, vẽ ở rsdraw.go) — mép phải, 17% chiều cao màn hình game.
//   • Lịch lấy từ Trạm (/v1/online, 1 lần / phút, có sẵn): "rs" = {on: bật/tắt, t: các giờ khởi động lại (phút kể từ 00:00
//     giờ Việt Nam), w: hiện trước bao nhiêu giây, now: giờ của Trạm để chỉnh lệch đồng hồ máy}. Trạm tắt → không hiện gì.
//   • Hiện từ 15 phút trước (trượt vào từ mép phải), đếm từng giây; 60 giây cuối chuyển đỏ; về 0 ghi "ĐANG KHỞI ĐỘNG LẠI"
//     20 giây rồi trượt ra. Đang hiện thì nhãn quảng cáo xổ số (cùng góc phải) tạm ẩn.
//   • Chỉ hiện khi đang chơi trong server VNUT (như nhãn xổ số). F2 của chủ server: chạy thử 1 lượt ngắn (rsTestStart).

import (
	"encoding/json"
	"math"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"
)

type rsSched struct {
	On  bool  `json:"on"`
	T   []int `json:"t"`
	W   int   `json:"w"`
	Now int64 `json:"now"`
}

var (
	rsMu     sync.Mutex
	rsCfg    rsSched
	rsOff    atomic.Int64 // giây: giờ Trạm − giờ máy
	rsWnd    uintptr
	rsShown  bool
	rsActive atomic.Bool // popup đang hiện / đang trượt → nhãn xổ số nhường chỗ
	rsTest   struct {
		sync.Mutex
		t0 time.Time
	}
)

var rsVN = time.FixedZone("ICT", 7*3600)

// 13/12 (relay v16): trạm chuyển tiếp trên VPS tự khởi động lại máy chủ theo giờ và báo giờ đó cho app (khớp đồng hồ máy chủ)
var (
	rsRelayAt atomic.Int64 // unix giây
	rsRelayW  atomic.Int64
	rsRelayT  atomic.Int64 // lúc nhận (unix giây, giờ máy)
)

func rsRelaySet(at int64, w int, st int64) {
	if w <= 0 || w > 3600 {
		w = 900
	}
	if st > 0 { // giờ máy chủ → chỉnh lệch đồng hồ máy người chơi (máy lệch vài chục giây thì đếm ngược vẫn khớp)
		if d := st - time.Now().Unix(); d > -86400 && d < 86400 {
			rsOff.Store(d)
		}
	}
	if rsRelayAt.Swap(at) != at && at > 0 {
		logf("khởi động lại: trạm chuyển tiếp báo máy chủ khởi động lại lúc %s (hiện trước %d giây)", time.Unix(at, 0).In(rsVN).Format("15:04:05"), w)
	}
	rsRelayW.Store(int64(w))
	rsRelayT.Store(time.Now().Unix())
}

// rsOnlineSet: lịch khởi động lại từ /v1/online
func rsOnlineSet(raw json.RawMessage) {
	if len(raw) == 0 {
		return
	}
	var s rsSched
	if json.Unmarshal(raw, &s) != nil {
		return
	}
	if s.W <= 0 || s.W > 3600 {
		s.W = 900
	}
	if s.Now > 0 {
		if d := s.Now - time.Now().Unix(); d > -86400 && d < 86400 {
			rsOff.Store(d)
		}
	}
	rsMu.Lock()
	old := rsCfg
	rsCfg = s
	rsMu.Unlock()
	if old.On != s.On || len(old.T) != len(s.T) {
		logf("khởi động lại: lịch Trạm bật=%v giờ=%v (hiện trước %d giây)", s.On, s.T, s.W)
	}
}

func rsNow() time.Time { return time.Now().Add(time.Duration(rsOff.Load()) * time.Second) }

// rsNext: giờ khởi động lại gần nhất chưa qua quá 25 giây (đang ghi "ĐANG KHỞI ĐỘNG LẠI")
func rsNext(now time.Time) (time.Time, int, bool) {
	// ưu tiên giờ trạm chuyển tiếp báo (máy chủ thật sự khởi động lại lúc đó); nhận trong 30 phút gần đây
	if at := rsRelayAt.Load(); at > 0 && time.Now().Unix()-rsRelayT.Load() < 1800 {
		t := time.Unix(at, 0)
		if t.After(now.Add(-25 * time.Second)) {
			return t, int(rsRelayW.Load()), true
		}
	}
	rsMu.Lock()
	cfg := rsCfg
	rsMu.Unlock()
	if !cfg.On || len(cfg.T) == 0 {
		return time.Time{}, 0, false
	}
	n := now.In(rsVN)
	day0 := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, rsVN)
	var best time.Time
	for d := -1; d <= 1; d++ {
		for _, m := range cfg.T {
			if m < 0 || m >= 1440 {
				continue
			}
			t := day0.AddDate(0, 0, d).Add(time.Duration(m) * time.Minute)
			if t.After(now.Add(-25*time.Second)) && (best.IsZero() || t.Before(best)) {
				best = t
			}
		}
	}
	return best, cfg.W, !best.IsZero()
}

// rsTestStart: F2 của chủ server — 1 lượt thử ngắn: 04:59 vàng 3,5 giây → 00:12 đỏ đếm về 0 → "ĐANG KHỞI ĐỘNG LẠI" 3 giây
func rsTestStart() {
	rsTest.Lock()
	rsTest.t0 = time.Now()
	rsTest.Unlock()
	logf("khởi động lại: F2 chạy thử popup đếm ngược")
}

// rsTestState: (còn bao nhiêu giây, tổng, đang thử?)
func rsTestState(now time.Time) (float64, bool) {
	rsTest.Lock()
	t0 := rsTest.t0
	rsTest.Unlock()
	if t0.IsZero() {
		return 0, false
	}
	e := now.Sub(t0).Seconds()
	switch {
	case e < 3.5:
		return 299.99 - e, true
	case e < 3.5+12:
		return 12 - (e - 3.5), true
	case e < 3.5+12+3:
		return -(e - 15.5), true
	}
	rsTest.Lock()
	rsTest.t0 = time.Time{}
	rsTest.Unlock()
	return 0, false
}

func rsInit(exs uintptr) {
	rsWnd, _, _ = pCreateWindowExW.Call(exs, uintptr(unsafe.Pointer(u16("VNUTOverlay"))), uintptr(unsafe.Pointer(u16("VNUT Khoi Dong Lai"))),
		WS_POPUP, 0, 0, 10, 10, 0, 0, hInst, 0)
	if rsWnd != 0 {
		go rsLoop()
	}
}

func rsHide() {
	if rsShown {
		pShowWindow.Call(rsWnd, SW_HIDE)
		rsShown = false
	}
}

func rsLoop() {
	var (
		base      *rsBase
		baseKey   string
		buf       *dib
		lastKey   string
		slide     = 1.0 // 0 = đúng chỗ · 1 = ngoài mép phải
		phT0      time.Time
		phS0      = 1.0
		phase     int // 0 ẩn · 1 trượt vào · 2 đứng · 3 trượt ra
		lastAt    string
		lastTotal = 900
	)
	for {
		if phase == 1 || phase == 3 {
			time.Sleep(15 * time.Millisecond)
		} else {
			time.Sleep(100 * time.Millisecond)
		}
		now := rsNow()
		left, test := rsTestState(time.Now())
		total, at, want := 900, "", false
		if test {
			total, at, want = 300, "06:00", true
		} else if t, w, ok := rsNext(now); ok {
			left = t.Sub(now).Seconds()
			total, at = w, t.In(rsVN).Format("15:04")
			want = left <= float64(w) && left > -20
		}
		g, inGame := gameForeground()
		show := want && inGame && !overlayMode() && !tabIsOn() && !aiOnly.Load() && !xsOnly.Load() && isRevealed() && !srvLocked() && srvInWorld()
		var area RECT
		if show {
			var ok bool
			area, ok = windowRect(g)
			show = ok && area.W() >= 400 && area.H() >= 300
		}
		// pha trượt
		switch {
		case show && (phase == 0 || phase == 3):
			phase, phT0, phS0 = 1, time.Now(), slide
		case !show && (phase == 1 || phase == 2):
			if !inGame || tabIsOn() || overlayMode() { // rời game / mở app: ẩn ngay, không trượt
				phase, slide = 0, 1
			} else {
				phase, phT0, phS0 = 3, time.Now(), slide
			}
		}
		switch phase {
		case 1:
			f := float64(time.Since(phT0)) / float64(350*time.Millisecond)
			if f >= 1 {
				phase, slide = 2, 0
			} else {
				slide = phS0 * (1 - kpEaseOutCubic(f))
			}
		case 2:
			slide = 0
		case 3:
			f := float64(time.Since(phT0)) / float64(300*time.Millisecond)
			if f >= 1 {
				phase, slide = 0, 1
			} else {
				slide = phS0 + (1-phS0)*kpEaseInCubic(f)
			}
		default:
			slide = 1
		}
		rsActive.Store(phase != 0)
		if phase == 0 {
			rsHide()
			rsideDel("rs")
			lastKey = ""
			continue
		}
		if area.W() == 0 { // đang trượt ra mà vừa rời game → lấy lại khung game
			if ag, ok := windowRect(g); ok {
				area = ag
			} else {
				rsHide()
				continue
			}
		}
		if at != "" {
			lastAt, lastTotal = at, total
		}
		// 13/12 02:32: cỡ + chỗ đứng y hệt nhãn xổ số (xsLblRect) — nhãn xổ số nhường chỗ khi popup này hiện
		kx, lr := xsLblRect(area)
		// z194: popup dài thêm 1/3 (rsW) — cao + mép phải + chỗ đứng vẫn như nhãn xổ số
		if rw := int32(rsW * kx * 0.78); rw > lr.W() {
			lr.Left = lr.Right - rw
		}
		w, h := int(lr.W()), int(lr.H())
		sec := int(math.Ceil(left))
		red, mode := sec <= 60, 0
		if sec <= 0 {
			mode, sec = 1, 0
		}
		bk := itoa(w) + "x" + itoa(h) + "|" + map[bool]string{true: "r", false: "y"}[red] + itoa(mode) + "|" + lastAt
		if base == nil || bk != baseKey {
			func() {
				defer func() {
					if r := recover(); r != nil {
						logf("khởi động lại: lỗi khi vẽ popup: %v", r)
						base = nil
					}
				}()
				base = rsBuildBase(w, h, red, mode, lastAt)
			}()
			if base == nil {
				continue
			}
			baseKey, lastKey = bk, ""
		}
		if buf == nil || int(buf.w) != w || int(buf.h) != h {
			buf.free()
			buf = newDIB(int32(w), int32(h))
			if buf == nil {
				continue
			}
			lastKey = ""
		}
		fk := bk + "|" + itoa(sec)
		if fk != lastKey {
			rsFrame(base, sec, lastTotal, buf.pix)
			lastKey = fk
		}
		rest := float64(lr.Left)
		_ = kx
		x := int32(math.Round(rest + slide*(float64(area.Right)-rest+4)))
		vw := int32(w)
		if x+vw > area.Right {
			vw = area.Right - x
		}
		if vw <= 0 {
			rsHide()
			continue
		}
		y := lr.Top
		rsideSet("rs", RECT{lr.Left, lr.Top, lr.Right, lr.Bottom})
		a := 1 - slide*0.6
		pt, sz, src := ulwPoint{x, y}, ulwSize{vw, int32(h)}, ulwPoint{0, 0}
		blend := uint32(0x01000000) | uint32(math.Round(255*math.Max(0, math.Min(1, a))))<<16
		pUpdateLayeredWindow.Call(rsWnd, 0, uintptr(unsafe.Pointer(&pt)), uintptr(unsafe.Pointer(&sz)), buf.dc,
			uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), 2)
		if !rsShown && !switcherBusy() {
			setPos(rsWnd, HWND_TOPMOST, 0, 0, 0, 0, SWP_NOACTIVATE|SWP_SHOWWINDOW|0x0001|0x0002)
			rsShown = true
			if !test {
				logf("khởi động lại: hiện popup đếm ngược (còn %d giây, khởi động lại lúc %s)", sec, lastAt)
			}
		}
	}
}

// rsTestStop: F2 thử popup khác → dừng lượt thử đếm ngược (popup trượt ra)
func rsTestStop() {
	rsTest.Lock()
	rsTest.t0 = time.Time{}
	rsTest.Unlock()
}
