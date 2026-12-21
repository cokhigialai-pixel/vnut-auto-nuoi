//go:build windows

package main

// 13/12: cửa sổ popup CHUỖI HẠ GỤC (mẫu G, vẽ ở kstreak.go) — mép phải màn hình game, 42% chiều cao, cả server cùng thấy.
// 1 cửa sổ trong suốt xuyên chuột + hàng đợi tối đa 4 lượt. Trượt vào từ mép phải (300 ms, chậm dần + hiện dần), đứng 4,2 giây
// (HUYỀN THOẠI 5,5 giây; đang có lượt chờ thì 2,6 giây), trượt ra phải + mờ dần (260 ms). Ảnh dựng 1 lần cho mỗi lượt,
// mỗi khung hình chỉ đổi vị trí + độ đậm. Phần trượt quá mép phải bị cắt (không lấn sang màn hình bên cạnh).
// Chạy theo đồng hồ của popup hạ gục (killStep, 25 ms) — không thêm luồng / đồng hồ mới.

import (
	"math"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"
)

const ksQueueN = 4

type ksItem struct {
	sp   ksSpec
	at   time.Time // lúc nhận
	t0   time.Time // lúc bắt đầu trượt vào (0 = đang chờ chỗ trống ở mép phải)
	y    int32     // chỗ đứng (chọn lúc bắt đầu, giữ nguyên tới khi rời)
	test bool      // F2 của chủ server
}

var ksCancelTest atomic.Bool // F2 bấm tiếp → bỏ lượt thử đang hiện

var ksQ struct {
	sync.Mutex
	queue []*ksItem
}

var (
	kstWnd    uintptr
	kstCur    *ksItem
	kstBuf    *dib
	kstBufKey string
	kstShown  bool
)

// ksAdd: thêm 1 lượt (gọi từ luồng bất kỳ)
func ksAdd(sp ksSpec, test bool) {
	if sp.N < 2 {
		return
	}
	ksQ.Lock()
	ksQ.queue = append(ksQ.queue, &ksItem{sp: sp, at: time.Now(), test: test})
	if len(ksQ.queue) > ksQueueN {
		ksQ.queue = ksQ.queue[len(ksQ.queue)-ksQueueN:]
	}
	ksQ.Unlock()
	pPostMessageW.Call(hostWnd, wmWake, 0, 0)
}

// ksBusy: còn lượt đang hiện / đang chờ → đồng hồ popup hạ gục phải chạy tiếp
func ksBusy() bool {
	if kstCur != nil {
		return true
	}
	ksQ.Lock()
	defer ksQ.Unlock()
	return len(ksQ.queue) > 0
}

// ksHide: ngoài game / mở app / đang chết… — ẩn ngay; lượt đang hiện bỏ, lượt chờ cũ quá 20 giây bỏ
func ksHide(drop bool) {
	if kstShown {
		pShowWindow.Call(kstWnd, SW_HIDE)
		kstShown = false
	}
	kstCur = nil
	rsideDel("ks")
	ksQ.Lock()
	if drop {
		ksQ.queue = nil
	} else {
		keep := ksQ.queue[:0]
		for _, it := range ksQ.queue {
			if time.Since(it.at) < 20*time.Second {
				keep = append(keep, it)
			}
		}
		ksQ.queue = keep
	}
	ksQ.Unlock()
}

// ksStep: mỗi 25 ms khi đang ở trong game (gọi trong killStep, luồng giao diện)
func ksStep(area RECT, now time.Time) {
	if kstCur == nil {
		ksQ.Lock()
		if len(ksQ.queue) > 0 {
			kstCur = ksQ.queue[0]
			ksQ.queue = ksQ.queue[1:]
		}
		ksQ.Unlock()
		if kstCur == nil {
			if kstShown {
				pShowWindow.Call(kstWnd, SW_HIDE)
				kstShown = false
			}
			rsideDel("ks")
			return
		}
	}
	if ksCancelTest.Swap(false) && kstCur.test { // F2 bấm tiếp: cất lượt thử ngay
		kstCur = nil
		if kstShown {
			pShowWindow.Call(kstWnd, SW_HIDE)
			kstShown = false
		}
		rsideDel("ks")
		return
	}
	if kstWnd == 0 {
		exs := uintptr(WS_EX_TOPMOST | WS_EX_TOOLWINDOW | WS_EX_LAYERED | WS_EX_NOACTIVATE | WS_EX_TRANSPARENT)
		kstWnd, _, _ = pCreateWindowExW.Call(exs, uintptr(unsafe.Pointer(u16("VNUTOverlay"))), uintptr(unsafe.Pointer(u16("VNUT Chuoi Ha Guc"))),
			WS_POPUP, 0, 0, 10, 10, 0, 0, hInst, 0)
		if kstWnd == 0 {
			kstCur = nil
			return
		}
	}
	// 13/12 02:32: cỡ + mép phải giống hệt nhãn xổ số (xsLblRect); đứng ở 30% chiều cao (nhãn xổ số / đếm ngược ở 20%)
	kx := xsScale(area)
	w, h := int32(ksW*kx*0.78), int32(ksH*kx*0.78)
	rest32 := area.Right - w - int32(10*kx)
	if kstCur.t0.IsZero() { // chọn chỗ trống: né các popup mép phải đang hiện
		y, ok := rsideFindY("ks", rest32, area.Right, area.Top+int32(float64(area.H())*0.30), h, int32(8*kx), area.Top+int32(float64(area.H())*0.80))
		if !ok {
			if now.Sub(kstCur.at) > 20*time.Second {
				kstCur = nil
			}
			return
		}
		kstCur.y, kstCur.t0 = y, now
		rsideSet("ks", RECT{rest32, y, area.Right, y + h})
	}
	key := itoa(int(w)) + "x" + itoa(int(h)) + "|" + kstCur.at.String()
	if kstBuf == nil || kstBufKey != key {
		var pix []byte
		func() {
			defer func() {
				if r := recover(); r != nil {
					logf("chuỗi hạ gục: lỗi khi vẽ: %v", r)
					pix = nil
				}
			}()
			pix = ksBuild(int(w), int(h), kstCur.sp)
		}()
		if pix == nil {
			kstCur = nil
			return
		}
		if kstBuf == nil || kstBuf.w != w || kstBuf.h != h {
			kstBuf.free()
			kstBuf = newDIB(w, h)
			if kstBuf == nil {
				kstCur = nil
				return
			}
		}
		copy(kstBuf.pix, pix)
		kstBufKey = key
		logf("chuỗi hạ gục: hiện ×%d · %s (vừa hạ %s)%s", kstCur.sp.N, kstCur.sp.Name, kstCur.sp.Vic, map[bool]string{true: " · F2 thử", false: ""}[kstCur.test])
	}
	ksQ.Lock()
	waiting := len(ksQ.queue)
	ksQ.Unlock()
	hold := 4200 * time.Millisecond
	if kstCur.sp.N >= ksLegendN {
		hold = 5500 * time.Millisecond
	}
	if waiting > 0 {
		hold = 2600 * time.Millisecond
	}
	const tin, tout = 300 * time.Millisecond, 260 * time.Millisecond
	t := now.Sub(kstCur.t0)
	rest := float64(rest32)
	off := float64(area.Right) - rest + 4 // trượt hẳn ra ngoài mép phải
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
		kstCur = nil // xong lượt này → lần sau lấy lượt kế tiếp
		if kstShown {
			pShowWindow.Call(kstWnd, SW_HIDE)
			kstShown = false
		}
		rsideDel("ks")
		return
	}
	xi := int32(math.Round(x))
	vw := w
	if xi+vw > area.Right { // phần đã ra ngoài mép phải: cắt bớt
		vw = area.Right - xi
	}
	if vw <= 0 || a <= 0 {
		if kstShown {
			pShowWindow.Call(kstWnd, SW_HIDE)
			kstShown = false
		}
		return
	}
	pt, sz, src := ulwPoint{xi, kstCur.y}, ulwSize{vw, h}, ulwPoint{0, 0}
	ai := uint32(math.Round(255 * math.Max(0, math.Min(1, a))))
	blend := uint32(0x01000000) | ai<<16
	pUpdateLayeredWindow.Call(kstWnd, 0, uintptr(unsafe.Pointer(&pt)), uintptr(unsafe.Pointer(&sz)), kstBuf.dc,
		uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), 2)
	if !kstShown && !switcherBusy() {
		setPos(kstWnd, HWND_TOPMOST, 0, 0, 0, 0, SWP_NOACTIVATE|SWP_SHOWWINDOW|0x0001|0x0002)
		kstShown = true
	}
}

// ksFromKill: lượt hạ gục có chuỗi ≥ 2 (Trạm đếm) → popup chuỗi của người hạ
func ksFromKill(it *kpItem) {
	d := it.d
	if d.Kind != "pvp" || d.Ks < 2 || d.Killer == "" {
		return
	}
	sub := d.KSp
	if d.KG != "" {
		sub += " " + d.KG
	}
	ksAdd(ksSpec{N: d.Ks, Name: d.Killer, Tag: it.kTag, TagC: it.kTagC, Sub: sub, Vic: d.Victim, Av: it.kAv, Ico: it.kIco}, false)
}
