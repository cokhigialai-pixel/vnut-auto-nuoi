//go:build windows

package main

// Popup hạ gục kiểu bảng tỉ số (kpboard.go) trên màn hình: tối đa 3 bảng xếp chồng ở giữa đỉnh màn hình game,
// mỗi bảng 1 cửa sổ trong suốt xuyên chuột. Chuyển động nằm trong hình (ô giữa bung · 2 nửa trượt vào · trượt lên khi rời);
// cửa sổ chỉ dời khi các bảng trượt lên lấp chỗ. Đứng yên thì không ghép / đặt lại hình.

import (
	"math"
	"time"
	"unsafe"
)

func kpBoardStep(area RECT, k float64, now time.Time) {
	w, h := kpSize(k)
	u := float64(w) / kpBW
	myPx := kpBMY * u
	boardH, gap := kpBCH*u, kbGapU*u
	x := area.Left + (area.W()-w)/2
	top0 := float64(area.Top) + 16*k

	// 1) bảng đã rời xong → cất cửa sổ; bảng hết giờ / nhường chỗ → bắt đầu rời
	kp.Lock()
	nq := len(kp.queue)
	kp.Unlock()
	var slots []*kbSlot
	for _, it := range kpActive {
		slots = append(slots, it.kb)
	}
	slots = kbStackPrune(slots, nq, now)
	alive := map[*kbSlot]bool{}
	for _, s := range slots {
		alive[s] = true
	}
	keep := kpActive[:0]
	for _, it := range kpActive {
		if alive[it.kb] {
			keep = append(keep, it)
			continue
		}
		pShowWindow.Call(it.wnd, SW_HIDE)
		for j := range kpWnds {
			if kpWnds[j] == it.wnd {
				kpUsed[j] = false
			}
		}
		it.buf.free()
	}
	kpActive = keep

	// 2) lượt mới vào chỗ dưới cùng (tối đa 3 bảng, 2 lượt vào cách nhau 280 ms)
	if nq > 0 && kbCanAdd(slots, kpLastIn, now) {
		slot := -1
		for i := range kpUsed {
			if !kpUsed[i] {
				slot = i
				break
			}
		}
		if slot >= 0 {
			kp.Lock()
			it := kp.queue[0]
			kp.queue = kp.queue[1:]
			nq = len(kp.queue)
			kp.Unlock()
			var B *kpBoard
			func() {
				defer func() {
					if r := recover(); r != nil {
						logf("popup hạ gục (bảng tỉ số): lỗi khi vẽ: %v", r)
						B = nil
					}
				}()
				B = kpBoardBuild(int(w), int(h), kpSpec(it))
			}()
			if B != nil {
				kpUsed[slot] = true
				it.wnd, it.bw, it.bh = kpWnds[slot], w, h
				it.buf = newDIB(w, h)
				it.tmp = make([]byte, int(w)*int(h)*4)
				it.kb = &kbSlot{B: B}
				slots = kbStackAdd(slots, it.kb, now, top0, boardH, gap)
				kpActive = append(kpActive, it)
				kpLastIn = now
			}
		}
	}
	if len(kpActive) == 0 {
		if nq == 0 {
			kpStop()
		}
		return
	}

	// 3) chuyển động + đặt từng bảng
	kbStackTick(slots, now, top0, boardH, gap)
	for _, it := range kpActive {
		s := it.kb
		if it.buf == nil || s == nil || s.B == nil || s.B.w != int(w) {
			continue
		}
		key := s.stateKey()
		if s.keyOK && key == s.key && isVisible(it.wnd) {
			continue
		}
		s.render(it.buf.pix, it.tmp)
		s.key, s.keyOK = key, true
		wy := int32(math.Round(s.yTop - myPx))
		pt, sz, src := ulwPoint{x, wy}, ulwSize{w, h}, ulwPoint{0, 0}
		blend := uint32(0x01FF0000)
		pUpdateLayeredWindow.Call(it.wnd, 0, uintptr(unsafe.Pointer(&pt)), uintptr(unsafe.Pointer(&sz)), it.buf.dc,
			uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), 2)
		if !isVisible(it.wnd) && !switcherBusy() {
			setPos(it.wnd, HWND_TOPMOST, x, wy, w, h, SWP_NOACTIVATE|SWP_SHOWWINDOW)
		}
	}
}
