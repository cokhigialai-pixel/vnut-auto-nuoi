//go:build windows

package main

// z159 (13/12 23:04, chủ server): NHÓM ĐÔNG — trạm chuyển tiếp v26 báo khi ≥ 20 người đứng / đi sát nhau liên tục 2 phút.
//   "dg"  → popup bảng thép mép phải cho CẢ SERVER (dgdraw.go): bao nhiêu người, gồm bang nào, đang làm gì, cách mình bao xa + hướng nào
//   "dgn" → riêng người ở gần nhóm (không ở trong nhóm): popup đầu bảng đỏ + giọng đọc (câu cố định theo 8 hướng → giọng tạo 1 lần, dùng lại)
// Hướng (Bắc / Đông…) đổi từ toạ độ game bằng hệ số bản đồ (mmCal) — chưa có hệ số thì chỉ ghi khoảng cách (và xin trang gửi hệ số).

import (
	"encoding/json"
	"math"
	"strings"
	"time"
)

var dgDirs = []string{"Bắc", "Đông Bắc", "Đông", "Đông Nam", "Nam", "Tây Nam", "Tây", "Tây Bắc"}

// hướng theo ảnh bản đồ (trên = Bắc, y hướng xuống)
func dgCompass(dx, dy float64) string {
	if math.Hypot(dx, dy) < 1e-9 {
		return ""
	}
	a := math.Atan2(dx, -dy) * 180 / math.Pi
	if a < 0 {
		a += 360
	}
	return dgDirs[int(math.Round(a/45))%8]
}

// toạ độ game (m) → px bản đồ
func dgPic(gx, gy float64) (float64, float64, bool) {
	mmMu.Lock()
	c, ok := mmCal, mmCalOK
	mmMu.Unlock()
	if !ok || c[6] == 0 {
		return 0, 0, false
	}
	gx, gy = gx*100, gy*100
	return (c[0]*gx + c[1]*gy + c[2]) / c[6], (c[3]*gx + c[4]*gy + c[5]) / c[6], true
}

func dgFromRelay(js string) {
	var v struct {
		T   string   `json:"t"`
		ID  string   `json:"id"`
		Ev  string   `json:"ev"`
		N   int      `json:"n"`
		Act string   `json:"act"`
		K   int      `json:"k"`
		Kt  int      `json:"kt"`
		Gx  float64  `json:"gx"`
		Gy  float64  `json:"gy"`
		R   float64  `json:"r"`
		Vx  float64  `json:"vx"`
		Vy  float64  `json:"vy"`
		Dur int      `json:"dur"`
		Me  int      `json:"me"`
		Mx  *float64 `json:"mx"`
		My  *float64 `json:"my"`
		D   *float64 `json:"d"`
		C   []struct {
			T string `json:"t"`
			C string `json:"c"`
			N int    `json:"n"`
		} `json:"c"`
	}
	if json.Unmarshal([]byte(js), &v) != nil || v.ID == "" || v.N <= 0 {
		return
	}
	sp := dgSpec{Kind: v.T, Ev: v.Ev, N: v.N, Act: v.Act, K: v.K, D: -1, Me: v.Me == 1}
	for _, c := range v.C {
		sp.Comp = append(sp.Comp, dgComp{T: strings.TrimSpace(c.T), C: c.C, N: c.N})
	}
	if v.D != nil {
		sp.D = int(math.Round(*v.D))
	}
	if v.Mx != nil && v.My != nil && !sp.Me {
		if x0, y0, ok := dgPic(*v.Mx, *v.My); ok {
			x1, y1, _ := dgPic(v.Gx, v.Gy)
			sp.Dir = dgCompass(x1-x0, y1-y0)
		}
	}
	if math.Hypot(v.Vx, v.Vy) >= 2 {
		mmMu.Lock()
		c, ok := mmCal, mmCalOK
		mmMu.Unlock()
		if ok && c[6] != 0 {
			sp.Head = dgCompass((c[0]*v.Vx+c[1]*v.Vy)/c[6], (c[3]*v.Vx+c[4]*v.Vy)/c[6])
		}
	}
	mmMu.Lock()
	calOK := mmCalOK
	mmMu.Unlock()
	if !calOK { // chưa có hệ số bản đồ → xin trang gửi (lần báo sau có hướng)
		evalApp("window.__vnutMMCal&&window.__vnutMMCal()")
	}
	logf("nhóm đông: %s %s · %d người · %s · cách %d m %s · trong nhóm %v", v.T, v.Ev, v.N, v.Act, sp.D, sp.Dir, sp.Me)
	dgAdd(sp)
	if v.T == "dgn" { // giọng đọc: câu cố định (8 hướng + đang tiến tới) → giọng tạo 1 lần rồi dùng lại cho mọi người
		t := "Cẩn thận, có nhóm đông người ở gần bạn"
		if sp.Ev == "appr" {
			t = "Cẩn thận, nhóm đông người đang tiến về phía bạn"
		}
		if sp.Dir != "" {
			t += ", phía " + sp.Dir
		}
		go voiceSayExact(t + ".")
	}
}

// dgAdd: popup NHÓM ĐÔNG — cả server (dg) đứng 9 giây, chờ chỗ tối đa 3 phút; báo riêng (dgn) đứng 8 giây, chỉ giữ tin mới nhất (tối đa 1 phút)
func dgAdd(sp dgSpec) {
	if sp.Kind == "dgn" {
		sbAdd(&sbItem{kind: "dgn", uw: dgW, uh: dgH, build: func(w, h int) []byte { return dgBuild(w, h, sp) }, what: "nhóm đông ở gần (" + itoa(sp.N) + " người)",
			hold: 8 * time.Second, keep: time.Minute, test: sp.Test})
		return
	}
	sbAdd(&sbItem{kind: "dg", uw: dgW, uh: dgH, build: func(w, h int) []byte { return dgBuild(w, h, sp) }, what: "nhóm đông " + itoa(sp.N) + " người (" + sp.Ev + ")",
		hold: 9 * time.Second, keep: 3 * time.Minute, test: sp.Test})
}
