package main

// 7/12: số người đang chơi trong máy chủ (hiện trên khung TỰ NUÔI dưới đáy màn hình game).
// Lấy từ Trạm /v1/online (z25; trước lấy từ your-server.example.com/api/status — web cũ đã tắt), 1 lần / phút,
// chỉ khi người chơi đang ở trong server.

import (
	"encoding/json"
	"net/http"
	"sync/atomic"
	"time"
)

var srvPlayers atomic.Int64   // -1 = chưa biết
var srvRestartAt atomic.Int64 // giờ khởi động lại (unix giây), 0 = chưa biết

// z166 (14/12, chủ server): số người đang chơi lấy THẲNG từ trạm chuyển tiếp VPS (relay v27 đẩy {"t":"on","n":N} lúc nối,
// khi số đổi và mỗi phút). Trạm /v1/online chỉ còn là dự phòng khi 3 phút không nghe relay báo.
// Số này đẩy luôn vào trang (window.__vnutOn) cho ô ĐANG CHƠI ở tab KHỦNG LONG — trang không tự hỏi Trạm nữa.
var srvOnRelayAt atomic.Int64 // unix giây lần cuối relay báo số người
var srvMaxPl atomic.Int64     // số chỗ tối đa (0 = chưa biết)
var srvOnPushAt atomic.Int64  // unix giây lần cuối đẩy số vào trang

func onFromRelay(js string) {
	var v struct {
		N *int64 `json:"n"`
		M int64  `json:"m"`
	}
	if json.Unmarshal([]byte(js), &v) != nil || v.N == nil || *v.N < 0 {
		return
	}
	srvOnRelayAt.Store(time.Now().Unix())
	if v.M > 0 {
		srvMaxPl.Store(v.M)
	}
	srvPlayersPut(*v.N)
}

func srvPlayersPut(n int64) {
	if srvPlayers.Swap(n) != n {
		onPush()
	}
}

// onPush: đẩy số người đang chơi vào trang (tab KHỦNG LONG · ĐANG CHƠI)
func onPush() {
	if wvView == 0 {
		return
	}
	n := srvPlayers.Load()
	if n < 0 {
		return
	}
	srvOnPushAt.Store(time.Now().Unix())
	wvEval("window.__vnutOn={n:" + itoa(int(n)) + ",m:" + itoa(int(srvMaxPl.Load())) + ",at:Date.now()};try{window.__vnutOnUp&&window.__vnutOnUp()}catch(e){}")
}

func onlineLoop() {
	srvPlayers.Store(-1)
	cl := &http.Client{Timeout: 8 * time.Second}
	var last time.Time
	for {
		time.Sleep(5 * time.Second)
		if srvPlayers.Load() >= 0 && time.Now().Unix()-srvOnPushAt.Load() >= 30 { // z166: trang tải lại / vừa mở → vẫn có số (đẩy lại mỗi 30 giây)
			onPush()
		}
		if !srvInWorld() || time.Since(last) < 60*time.Second {
			continue
		}
		last = time.Now()
		// 11/12 (z25): web cũ your-server.example.com (Synstack) đã tắt → khung TỰ NUÔI mất dòng "Máy chủ: N người đang chơi".
		// Lấy số người từ Trạm /v1/online (đếm theo getplayerdata của trạm chuyển tiếp trên VPS, giống màn hình vào game).
		var on struct {
			Ok bool            `json:"ok"`
			N  *int64          `json:"n"`
			Av [][]string      `json:"av"` // 12/12 tối: [tên, link ảnh đại diện Steam] của người đang chơi (popup hạ gục kiểu Neon)
			Gt [][]string      `json:"gt"` // z110: [tên, tag bang, màu, cấp] của người đang chơi có bang
			Gw [][]string      `json:"gw"` // z110: các cặp tag bang đang chiến tranh
			Xs json.RawMessage `json:"xs"` // z111: giá vé / giải / kết quả xổ số (nhãn quảng cáo + popup 20:00)
			Rs json.RawMessage `json:"rs"` // 13/12: lịch khởi động lại máy chủ (popup đếm ngược, restart_win.go)
		}
		if tramGetJSON(cl, "/v1/online?av=1", &on) == nil && on.Ok && on.N != nil && *on.N >= 0 && time.Now().Unix()-srvOnRelayAt.Load() > 180 {
			srvPlayersPut(*on.N) // z166: chỉ dùng số của Trạm khi 3 phút không nghe trạm chuyển tiếp VPS báo
		}
		if len(on.Av) > 0 {
			kpAvSet(on.Av)
		}
		if on.Ok {
			kpTagSet(on.Gt, on.Gw) // z110: tag bang hội cho popup hạ gục
			xsOnlineSet(on.Xs)     // z111
			rsOnlineSet(on.Rs)     // 13/12
		}
	}
}

// onlineText: "Máy chủ: 37 người đang chơi" (rỗng khi chưa biết)
func onlineText() string {
	n := srvPlayers.Load()
	if n < 0 {
		return ""
	}
	return "Máy chủ: " + itoa(int(n)) + " người đang chơi"
}

// 7/12: app chạy ngầm cả khi chưa vào game → báo cho trang biết đang ở trong game hay không,
// để các lệnh hỏi Trạm liên tục (bảng hạ gục 3 giây…) chỉ chạy khi đang chơi.
func ingameLoop() {
	last := ""
	n := 0
	for {
		time.Sleep(4 * time.Second)
		v := "false"
		if srvInWorld() || len(gamePIDs(procList())) > 0 {
			v = "true"
		}
		n++
		if wvView == 0 || (v == last && n%5 != 0) { // gửi lại mỗi 20 giây phòng khi trang vừa tải lại
			continue
		}
		last = v
		wvEval("window.__vnutInGame=" + v)
	}
}
