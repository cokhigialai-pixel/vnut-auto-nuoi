//go:build windows

package main

// 13/12 (z124): tin NGHI LIÊN MINH của trạm chuyển tiếp v17+ → popup bảng thép tím mép phải (chỉ app chủ server).
// Trạm chuyển tiếp chỉ gửi cho vé của chủ server; app kiểm thêm 1 lần (vé phải là tài khoản chủ) rồi mới hiện.
// Chạy thử: chỉ báo — không cảnh báo, không kick ai. Bằng chứng (vết đi, các lần cắn chung) xem trong app quản lý.

import (
	"encoding/json"
	"strconv"
	"strings"
)

func lmOwnerTicket() bool {
	hrMu.Lock()
	s := hrSid
	hrMu.Unlock()
	for _, o := range f2Owners {
		if s == o {
			return true
		}
	}
	return false
}

// lmShort: "Khang Rex, Tuấn Spino, Bảo Troodon +2" → "Khang Rex +4" (popup hẹp: 1 tên mỗi nhóm + số người còn lại)
func lmShort(s string) string {
	s = strings.TrimSpace(s)
	extra := 0
	if i := strings.LastIndex(s, " +"); i > 0 {
		if n, err := strconv.Atoi(strings.TrimSpace(s[i+2:])); err == nil {
			extra, s = n, s[:i]
		}
	}
	parts := strings.Split(s, ", ")
	first := strings.TrimSpace(parts[0])
	if r := []rune(first); len(r) > 16 {
		first = string(r[:15]) + "…"
	}
	if first == "" {
		first = "?"
	}
	if n := len(parts) - 1 + extra; n > 0 {
		return first + " +" + itoa(n)
	}
	return first
}

func lmFromRelay(js string) {
	var v struct {
		R struct {
			ID string `json:"id"`
			At int64  `json:"at"`
			P  int    `json:"p"`
			A  string `json:"a"`
			B  string `json:"b"`
			Na int    `json:"na"`
			Nb int    `json:"nb"`
			Ev int    `json:"ev"`
			Ta string `json:"ta"` // v24+: tag 2 bang
			Tb string `json:"tb"`
			Ca string `json:"ca"` // v25+: màu bang · số lần cùng cắn / cùng hạ / lượt đi cùng
			Cb string `json:"cb"`
			Nd int    `json:"nd"`
			Nh int    `json:"nh"`
			Nt int    `json:"nt"`
		} `json:"r"`
	}
	if json.Unmarshal([]byte(js), &v) != nil || v.R.ID == "" {
		return
	}
	owner := lmOwnerTicket()
	// 7.9.257 (13/12 21:27, chủ server): cả server cùng thấy popup nghi liên minh BANG với BANG (trạm chuyển tiếp v25 gửi mọi app).
	// Báo cáo kiểu cũ (người với người, không có tag bang) vẫn chỉ app chủ server hiện.
	if v.R.Ta == "" && v.R.Tb == "" {
		if !owner {
			logf("liên minh: bỏ qua báo cáo %s (kiểu cũ, chỉ chủ server)", v.R.ID)
			return
		}
		logf("liên minh: báo cáo %s · %s + %s · %d điểm · %d lần", v.R.ID, v.R.A, v.R.B, v.R.P, v.R.Ev)
		lmAdd(lmSpec{A: lmShort(v.R.A), B: lmShort(v.R.B), P: v.R.P})
		return
	}
	logf("liên minh: báo cáo %s · bang [%s] + [%s] · %d điểm · cắn %d · hạ %d · đi cùng %d", v.R.ID, v.R.Ta, v.R.Tb, v.R.P, v.R.Nd, v.R.Nh, v.R.Nt)
	lmAdd(lmSpec{TA: v.R.Ta, TB: v.R.Tb, CA: v.R.Ca, CB: v.R.Cb, NA: v.R.Na, NB: v.R.Nb, ND: v.R.Nd, NH: v.R.Nh, NT: v.R.Nt, Ev: v.R.Ev, P: v.R.P, Owner: owner})
}

func lmCountFromRelay(js string) {
	var v struct {
		N    int    `json:"n"`
		Last string `json:"last"`
	}
	if json.Unmarshal([]byte(js), &v) != nil {
		return
	}
	if v.N > 0 {
		logf("liên minh: %d báo cáo trong 24 giờ qua (mới nhất %s) — xem trong app quản lý", v.N, v.Last)
	}
}
