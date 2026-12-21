//go:build windows

package main

// z212 (14/12, chủ server xem trực tiếp máy phòng net MAY15: i5-9400F 6 nhân 6 luồng, game chiếm ~3,4 nhân, CPU cả máy 92–94%):
// CHẾ ĐỘ MÁY YẾU. Trang (perf.js) tự nhận máy yếu / người chơi gạt công tắc ở cột menu trái → báo app ("nhe").
//   · Go đo CPU cả máy lúc đang chơi: luôn ≥ 85% suốt 1 phút → báo trang "máy yếu" (chỉ có tác dụng khi người chơi để TỰ ĐỘNG).
//   · Bật → trang voice (chạy ngầm, không bao giờ hiện) thôi vẽ giao diện + chỉ đo tiếng micro lúc đang nói.
// Máy mạnh (chế độ tắt) chạy y như cũ.

import (
	"fmt"
	"strconv"
	"sync/atomic"
	"time"
	"unsafe"
)

var (
	nheOn           atomic.Bool
	nheKnown        atomic.Bool
	pGetSystemTimes = kernel32.NewProc("GetSystemTimes")
)

// nheSet: trang báo chế độ máy yếu bật / tắt (why = chế độ · lý do tự nhận · ai đổi)
func nheSet(on bool, why string) {
	was := nheOn.Swap(on)
	if was != on || !nheKnown.Load() {
		logf("chế độ máy yếu: %s (%s)", map[bool]string{true: "BẬT", false: "TẮT"}[on], why)
	}
	nheKnown.Store(true)
	vcLiteApply()
}

// vcLiteApply: báo trang voice đang ở chế độ máy yếu hay không (trang voice chưa tải xong thì lúc tải xong sẽ áp)
func vcLiteApply() {
	if !vcReady.Load() {
		return
	}
	vcEval("window.__vnutVcLite&&window.__vnutVcLite(" + strconv.FormatBool(nheOn.Load()) + ")")
}

func ftU64(f [2]uint32) uint64 { return uint64(f[1])<<32 | uint64(f[0]) }

// sysTimes: thời gian rảnh + tổng thời gian CPU của cả máy (100 ns)
func sysTimes() (idle, total uint64, ok bool) {
	var i, k, u [2]uint32
	r, _, _ := pGetSystemTimes.Call(uintptr(unsafe.Pointer(&i)), uintptr(unsafe.Pointer(&k)), uintptr(unsafe.Pointer(&u)))
	if r == 0 {
		return 0, 0, false
	}
	return ftU64(i), ftU64(k) + ftU64(u), true // thời gian kernel đã gồm thời gian rảnh
}

// nheCPULoop: đang chơi game mà CPU cả máy luôn đầy (≥ 85% trung bình 1 phút, không lúc nào dưới 65%) → máy yếu.
// Báo trang 1 lần mỗi lần mở app (trang nhớ lại cho lần mở sau).
func nheCPULoop() {
	defer func() { recover() }()
	time.Sleep(90 * time.Second) // chờ app mở xong (lúc mở app CPU cao là chuyện thường)
	li, lt, _ := sysTimes()
	var win []float64
	for {
		time.Sleep(5 * time.Second)
		i, t, ok := sysTimes()
		if !ok || t <= lt {
			continue
		}
		busy := 100 * (1 - float64(i-li)/float64(t-lt))
		li, lt = i, t
		if nheOn.Load() || findGameWindow() == 0 {
			win = win[:0]
			continue
		}
		win = append(win, busy)
		if len(win) > 12 {
			win = win[1:]
		}
		if len(win) < 12 {
			continue
		}
		sum, mn := 0.0, 100.0
		for _, v := range win {
			sum += v
			if v < mn {
				mn = v
			}
		}
		avg := sum / float64(len(win))
		if avg >= 85 && mn >= 65 {
			logf("chế độ máy yếu: CPU cả máy ~%.0f%% suốt 1 phút lúc chơi (thấp nhất %.0f%%) → báo trang là máy yếu", avg, mn)
			evalApp("window.__vnutNheAuto&&window.__vnutNheAuto(" + jsStr(fmt.Sprintf("CPU cả máy ~%.0f%% lúc chơi", avg)) + ")")
			return
		}
	}
}
