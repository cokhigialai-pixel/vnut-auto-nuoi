//go:build windows

package main

// z220 (15/12, chủ server): THẺ LỚN 88% không còn là ô trong tab thông tin — vừa spawn con non mà còn thẻ thì hiện bảng hỏi
// dưới đáy màn hình game: nhấn Y = dùng thẻ, N = để sau, 30 giây không bấm thì tự đóng (thẻ vẫn còn). Có giọng AI hỏi.
// Phím Y / N chỉ bị giữ trong lúc bảng đang hiện và đang ở trong game.

import (
	"strings"
	"sync/atomic"
	"time"
)

const (
	hkAskY = 6
	hkAskN = 7
)

var (
	ask88Until atomic.Int64 // unix ms: bảng hỏi còn hiện tới lúc này
	ask88HkOn  bool
)

func ask88Show(msg string) {
	if strings.HasPrefix(msg, "rf|") { // z221: khôi phục khi chết (Gói Cao Cấp) cũng hỏi trước
		q := strings.Split(msg, "|")
		sp, left := "Khủng long", ""
		if len(q) > 1 && strings.TrimSpace(q[1]) != "" {
			sp = strings.TrimSpace(q[1])
		}
		if len(q) > 2 && strings.TrimSpace(q[2]) != "" {
			left = " · còn " + strings.TrimSpace(q[2]) + " lần hôm nay"
		}
		ask88Until.Store(time.Now().Add(30 * time.Second).UnixMilli())
		popupShow(hostMsg{Cmd: "popup", Kind: "ask88", Title: "KHÔI PHỤC LÊN 88% + ĐỘT BIẾN CŨ?", Note: "Gói Cao Cấp · " + sp + strings.Replace(left, " · còn", " · còn", 1), Line: "NHẤN Y ĐỂ DÙNG · N ĐỂ SAU", Sec: 30})
		go voiceSayExactCat("ask", aiLblOne("Bạn có muốn khôi phục khủng long vừa mất không? Con này sẽ lên 88% và nhận lại đột biến cũ. Nhấn Y để dùng, nhấn N để sau nhé!",
			"Gói Cao Cấp có thể khôi phục con vừa mất lên 88% kèm đột biến cũ. Nhấn Y để dùng, N để sau."))
		logf("khôi phục khi chết: hỏi người chơi (%s)", msg)
		wake()
		return
	}
	if strings.HasPrefix(msg, "fz|") { // z289: khoá tăng trưởng ở 88% (Gói Cao Cấp) cũng hỏi trước, không tự khoá
		sp := strings.TrimSpace(strings.TrimPrefix(msg, "fz|"))
		if sp == "" {
			sp = "Khủng long"
		}
		ask88Until.Store(time.Now().Add(30 * time.Second).UnixMilli())
		popupShow(hostMsg{Cmd: "popup", Kind: "ask88", Title: "KHOÁ TĂNG TRƯỞNG Ở 88%?", Note: "Gói Cao Cấp · " + sp, Line: "NHẤN Y ĐỂ KHOÁ · N ĐỂ LỚN TIẾP", Sec: 30})
		go voiceSayExactCat("ask", aiLblOne("Khủng long của bạn đã tới 88%. Bạn có muốn khoá tăng trưởng không? Nhấn Y để khoá, nhấn N để lớn tiếp nhé!",
			"Con này vừa tới 88%. Nhấn Y để khoá tăng trưởng, N để lớn tiếp."))
		logf("khoá tăng trưởng 88%%: hỏi người chơi (%s)", msg)
		wake()
		return
	}
	p := strings.Split(msg, "|")
	sp, n := "Khủng long", "1"
	if len(p) > 0 && strings.TrimSpace(p[0]) != "" {
		sp = strings.TrimSpace(p[0])
	}
	if len(p) > 1 && strings.TrimSpace(p[1]) != "" {
		n = strings.TrimSpace(p[1])
	}
	left := "còn " + n + " thẻ"
	if n == "99" {
		left = "còn ∞ thẻ"
	}
	ask88Until.Store(time.Now().Add(30 * time.Second).UnixMilli())
	popupShow(hostMsg{Cmd: "popup", Kind: "ask88", Title: "DÙNG THẺ LỚN 88% CHO CON NÀY?", Note: "Thẻ lớn 88% · " + sp + " · " + left, Line: "NHẤN Y ĐỂ DÙNG · N ĐỂ SAU", Sec: 30})
	go voiceSayExactCat("ask", aiLblOne("Bạn có muốn dùng thẻ lớn 88% cho con này không? Nhấn Y để dùng, nhấn N để sau nhé!",
		"Bạn đang có thẻ lớn 88%, dùng cho con này luôn không? Nhấn Y để dùng, N để sau."))
	logf("thẻ lớn 88%%: hỏi người chơi (%s)", msg)
	wake()
}

func ask88Answer(yes bool) {
	if time.Now().UnixMilli() >= ask88Until.Load() {
		return
	}
	ask88Until.Store(0)
	pop.Lock()
	if pop.m.Kind == "ask88" {
		pop.until = time.Now()
	}
	pop.Unlock()
	logf("thẻ lớn 88%%: người chơi chọn %v", yes)
	if yes {
		if s := currentSession(); s != nil {
			s.eval("window.__vnutAsk88&&window.__vnutAsk88(1)")
		}
	}
	wake()
}

// gọi trong syncHotkeys (luồng UI)
func ask88Hotkeys(inGame bool) {
	want := inGame && time.Now().UnixMilli() < ask88Until.Load()
	if want == ask88HkOn {
		return
	}
	if want {
		r1, _, _ := pRegisterHotKey.Call(hostWnd, hkAskY, MOD_NOREPEAT, 0x59) // Y
		r2, _, _ := pRegisterHotKey.Call(hostWnd, hkAskN, MOD_NOREPEAT, 0x4E) // N
		if r1 == 0 || r2 == 0 {
			logf("thẻ lớn 88%%: chưa giữ được phím Y / N")
		}
		ask88HkOn = true
	} else {
		pUnregisterHotKey.Call(hostWnd, hkAskY)
		pUnregisterHotKey.Call(hostWnd, hkAskN)
		ask88HkOn = false
	}
}
