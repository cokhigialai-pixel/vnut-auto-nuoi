//go:build windows

package main

// 13/12: cửa sổ POPUP BẢNG THÉP MÉP PHẢI dùng chung cho
//   · NGHI LIÊN MINH (lmdraw.go) — chỉ app chủ server, trạm chuyển tiếp v17+ gửi "lm"
//   · VÙNG TĂNG TRƯỞNG x8 (zxdraw.go) — mọi người: vùng vừa mở / mình vừa vào / vừa ra khỏi vùng
// 1 cửa sổ trong suốt xuyên chuột + hàng đợi tối đa 4 lượt, hiện lần lượt. Né các popup mép phải khác (rside.go).
// Trượt vào từ mép phải 300 ms, đứng (mỗi loại 1 thời gian, có lượt chờ thì ngắn lại), trượt ra 260 ms.
// Chạy theo đồng hồ của popup hạ gục (killStep, 25 ms) — không thêm luồng / đồng hồ mới.

import (
	"math"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"
)

const sbQueueN = 4

type sbItem struct {
	uw    float64 // bề ngang khung (đơn vị vẽ) — 0 = rsW; popup liên minh mẫu 10 rộng lm2W
	uh    float64 // z159: chiều cao (đơn vị vẽ) — 0 = rsH; popup nhóm đông cao dgH
	kind  string  // "lm" · "zx"
	build func(w, h int) []byte
	what  string        // ghi nhật ký
	hold  time.Duration // thời gian đứng yên
	keep  time.Duration // chờ chỗ trống / chờ vào lại game tối đa bao lâu
	at    time.Time
	t0    time.Time
	y     int32
	test  bool
}

var sbCancelTest atomic.Bool // F2 bấm tiếp → bỏ lượt thử đang hiện

var sbQ struct {
	sync.Mutex
	queue []*sbItem
}

var (
	sbWnd    uintptr
	sbCur    *sbItem
	sbBuf    *dib
	sbBufKey string
	sbShown  bool
)

func sbAdd(it *sbItem) {
	it.at = time.Now()
	sbQ.Lock()
	if it.kind == "zx" || it.kind == "dgn" { // vùng x8 / z159 nhóm đông ở gần: chỉ giữ thông báo mới nhất (không xếp hàng dài)
		keep := sbQ.queue[:0]
		for _, o := range sbQ.queue {
			if o.kind != it.kind {
				keep = append(keep, o)
			}
		}
		sbQ.queue = keep
	}
	sbQ.queue = append(sbQ.queue, it)
	if len(sbQ.queue) > sbQueueN {
		sbQ.queue = sbQ.queue[len(sbQ.queue)-sbQueueN:]
	}
	sbQ.Unlock()
	pPostMessageW.Call(hostWnd, wmWake, 0, 0)
}

// lmAdd: popup NGHI LIÊN MINH — 7.9.257: bang với bang (mẫu 10, rộng hơn), cả server cùng thấy (trạm chuyển tiếp v25 gửi mọi app)
func lmAdd(sp lmSpec) {
	if sp.TA != "" || sp.TB != "" {
		sbAdd(&sbItem{kind: "lm", uw: lm2W, build: func(w, h int) []byte { return lmClanBuild(w, h, sp) }, what: "nghi liên minh bang [" + sp.TA + "] + [" + sp.TB + "] (" + itoa(sp.P) + " điểm)",
			hold: 9 * time.Second, keep: 3 * time.Minute, test: sp.Test})
		return
	}
	sbAdd(&sbItem{kind: "lm", build: func(w, h int) []byte { return lmBuild(w, h, sp) }, what: "nghi liên minh " + sp.A + " + " + sp.B + " (" + itoa(sp.P) + " điểm)",
		hold: 9 * time.Second, keep: 3 * time.Minute, test: sp.Test})
}

// zxAdd: popup VÙNG x8
func zxAdd(sp zxSpec) {
	hold := 6 * time.Second
	if sp.Mode == 2 {
		hold = 4 * time.Second
	}
	sbAdd(&sbItem{kind: "zx", build: func(w, h int) []byte { return zxBuild(w, h, sp) }, what: [3]string{"vùng x8 mở", "vào vùng x8", "ra khỏi vùng x8"}[sp.Mode%3] + " " + sp.Name,
		hold: hold, keep: 25 * time.Second, test: sp.Test})
}

// sbBusy: còn lượt đang hiện / đang chờ → đồng hồ popup hạ gục phải chạy tiếp
func sbBusy() bool {
	if sbCur != nil {
		return true
	}
	sbQ.Lock()
	defer sbQ.Unlock()
	return len(sbQ.queue) > 0
}

func sbOff() {
	if sbShown {
		pShowWindow.Call(sbWnd, SW_HIDE)
		sbShown = false
	}
	rsideDel("sb")
}

// sbHide: ngoài game / mở app / đang chết… — ẩn ngay; lượt đang hiện quay lại đầu hàng (liên minh) hoặc bỏ; lượt chờ quá hạn bỏ
func sbHide(drop bool) {
	sbOff()
	if sbCur != nil && !drop && (sbCur.kind == "lm" || sbCur.kind == "dg") && !sbCur.test { // z159: nhóm đông (cả server) cũng hiện lại
		sbCur.t0 = time.Time{}
		sbQ.Lock()
		sbQ.queue = append([]*sbItem{sbCur}, sbQ.queue...)
		sbQ.Unlock()
	}
	sbCur = nil
	sbQ.Lock()
	if drop {
		sbQ.queue = nil
	} else {
		keep := sbQ.queue[:0]
		for _, it := range sbQ.queue {
			if time.Since(it.at) < it.keep {
				keep = append(keep, it)
			}
		}
		sbQ.queue = keep
	}
	sbQ.Unlock()
}

// sbStep: mỗi 25 ms khi đang ở trong game (gọi trong killStep, luồng giao diện)
func sbStep(area RECT, now time.Time) {
	if sbCur == nil {
		sbQ.Lock()
		for len(sbQ.queue) > 0 && sbCur == nil {
			it := sbQ.queue[0]
			sbQ.queue = sbQ.queue[1:]
			if now.Sub(it.at) < it.keep {
				sbCur = it
			}
		}
		sbQ.Unlock()
		if sbCur == nil {
			sbOff()
			return
		}
	}
	if sbCancelTest.Swap(false) && sbCur.test { // F2 bấm tiếp: cất lượt thử ngay
		sbCur = nil
		sbOff()
		return
	}
	if sbWnd == 0 {
		exs := uintptr(WS_EX_TOPMOST | WS_EX_TOOLWINDOW | WS_EX_LAYERED | WS_EX_NOACTIVATE | WS_EX_TRANSPARENT)
		sbWnd, _, _ = pCreateWindowExW.Call(exs, uintptr(unsafe.Pointer(u16("VNUTOverlay"))), uintptr(unsafe.Pointer(u16("VNUT Bang Thep"))),
			WS_POPUP, 0, 0, 10, 10, 0, 0, hInst, 0)
		if sbWnd == 0 {
			sbCur = nil
			return
		}
	}
	// cỡ + mép phải giống hệt nhãn xổ số / đếm ngược (xsLblRect); đứng từ 30% chiều cao, né popup khác xuống dưới
	kx := xsScale(area)
	kl := kx * 0.78
	uw := sbCur.uw
	if uw <= 0 {
		uw = rsW
	}
	uh := sbCur.uh
	if uh <= 0 {
		uh = rsH
	}
	w, h := int32(uw*kl), int32(uh*kl)
	rest32 := area.Right - w - int32(10*kx)
	if sbCur.t0.IsZero() {
		y, ok := rsideFindY("sb", rest32, area.Right, area.Top+int32(float64(area.H())*0.30), h, int32(8*kx), area.Top+int32(float64(area.H())*0.80))
		if !ok {
			if now.Sub(sbCur.at) > sbCur.keep {
				sbCur = nil
			}
			return
		}
		sbCur.y, sbCur.t0 = y, now
		rsideSet("sb", RECT{rest32, y, area.Right, y + h})
	}
	key := itoa(int(w)) + "x" + itoa(int(h)) + "|" + sbCur.kind + "|" + sbCur.at.String()
	if sbBuf == nil || sbBufKey != key {
		var pix []byte
		func() {
			defer func() {
				if r := recover(); r != nil {
					logf("popup bảng thép: lỗi khi vẽ (%s): %v", sbCur.what, r)
					pix = nil
				}
			}()
			pix = sbCur.build(int(w), int(h))
		}()
		if pix == nil || len(pix) != int(w*h*4) {
			sbCur = nil
			return
		}
		if sbBuf == nil || sbBuf.w != w || sbBuf.h != h {
			sbBuf.free()
			sbBuf = newDIB(w, h)
			if sbBuf == nil {
				sbCur = nil
				return
			}
		}
		copy(sbBuf.pix, pix)
		sbBufKey = key
		logf("popup bảng thép: hiện %s%s", sbCur.what, map[bool]string{true: " · F2 thử", false: ""}[sbCur.test])
	}
	sbQ.Lock()
	waiting := len(sbQ.queue)
	sbQ.Unlock()
	hold := sbCur.hold
	if waiting > 0 && hold > 3500*time.Millisecond {
		hold = 3500 * time.Millisecond
	}
	const tin, tout = 300 * time.Millisecond, 260 * time.Millisecond
	t := now.Sub(sbCur.t0)
	rest := float64(rest32)
	off := float64(area.Right) - rest + 4
	x, a := rest, 1.0
	switch {
	case t < tin:
		p := float64(t) / float64(tin)
		x = rest + (1-kpEaseOutCubic(p))*off
		a = math.Min(1, p*1.6)
	case t < tin+hold:
	case t < tin+hold+tout:
		p := float64(t-tin-hold) / float64(tout)
		x = rest + kpEaseInCubic(p)*off
		a = 1 - p
	default:
		sbCur = nil
		sbOff()
		return
	}
	xi := int32(math.Round(x))
	vw := w
	if xi+vw > area.Right {
		vw = area.Right - xi
	}
	if vw <= 0 || a <= 0 {
		if sbShown {
			pShowWindow.Call(sbWnd, SW_HIDE)
			sbShown = false
		}
		return
	}
	pt, sz, src := ulwPoint{xi, sbCur.y}, ulwSize{vw, h}, ulwPoint{0, 0}
	ai := uint32(math.Round(255 * math.Max(0, math.Min(1, a))))
	blend := uint32(0x01000000) | ai<<16
	pUpdateLayeredWindow.Call(sbWnd, 0, uintptr(unsafe.Pointer(&pt)), uintptr(unsafe.Pointer(&sz)), sbBuf.dc,
		uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), 2)
	if !sbShown && !switcherBusy() {
		setPos(sbWnd, HWND_TOPMOST, 0, 0, 0, 0, SWP_NOACTIVATE|SWP_SHOWWINDOW|0x0001|0x0002)
		sbShown = true
	}
}
