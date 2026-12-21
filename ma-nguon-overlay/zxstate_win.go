//go:build windows

package main

// 13/12 (z124): VÙNG TĂNG TRƯỞNG x8 phía app người chơi.
// Trạm chuyển tiếp v18 gửi {"t":"zx",on,x,y,r (mét),n (tên),to (giờ đóng, unix giây),k (hệ số)} lúc nối + mỗi lần vùng đổi.
//   · Bản đồ tròn: vòng xanh lá quanh vùng (ra ngoài khung thì có dấu ở mép chỉ hướng) — mmZonePic + mmpaint.go
//   · Bản đồ trong TAB (vmap.js): vòng xanh + nhãn + thẻ "VÙNG x8" ở cột phải (window.__vnutZx)
//   · Popup bảng thép mép phải (zxdraw.go, sbpop_win.go): vùng vừa mở · mình vừa vào · vừa ra khỏi vùng
// Vào / ra tính bằng vị trí thời gian thực của chính mình (plugin → trạm chuyển tiếp, 4 lần/giây), có khoảng đệm
// (vào: sâu 5 m · ra: cách mép 15 m) + mỗi popup vào / ra cách nhau ít nhất 20 giây → đứng ở mép vùng không bị báo liên tục.
// Máy chủ tự nhân tốc độ lớn (plugin) — app chỉ hiển thị, không gửi gì lên.

import (
	"encoding/json"
	"math"
	"strconv"
	"sync"
	"time"
)

var zxSt struct {
	sync.Mutex
	z        zxZone
	key      string
	shownKey string // vùng đã báo "đang mở" (nối lại / đổi vé không báo lại)
	in       int8   // -1 chưa biết · 0 ngoài · 1 trong
	lastPop  time.Time
	pending  bool // vùng mới mở, chờ vị trí đầu tiên để chọn báo "đang mở" hay "đã vào"
}

var vnTZ = time.FixedZone("VN", 7*3600)

func zxHHMM(unix int64) string {
	if unix <= 0 {
		return ""
	}
	return time.Unix(unix, 0).In(vnTZ).Format("15:04")
}

// zxFromRelay: dòng "data: {"t":"zx",...}" của trạm chuyển tiếp
func zxFromRelay(js string) {
	var v struct {
		On int     `json:"on"`
		X  float64 `json:"x"`
		Y  float64 `json:"y"`
		R  float64 `json:"r"`
		N  string  `json:"n"`
		To int64   `json:"to"`
		K  int     `json:"k"`
	}
	if json.Unmarshal([]byte(js), &v) != nil {
		return
	}
	z := zxZone{On: v.On == 1 && v.R > 0, X: v.X, Y: v.Y, R: v.R, Name: v.N, To: v.To, K: v.K}
	if z.K < 2 {
		z.K = 8
	}
	zxSet(z)
}

func zxSet(z zxZone) {
	key := "off"
	if z.On {
		key = strconv.FormatFloat(z.X, 'f', 0, 64) + "," + strconv.FormatFloat(z.Y, 'f', 0, 64) + "," + strconv.FormatFloat(z.R, 'f', 0, 64) + "|" + z.Name + "|" + strconv.FormatInt(z.To, 10) + "|" + itoa(z.K)
	}
	zxSt.Lock()
	same := key == zxSt.key
	if !same {
		zxSt.z, zxSt.key, zxSt.in = z, key, -1
		zxSt.pending = z.On && key != zxSt.shownKey
	}
	zxSt.Unlock()
	if same {
		return
	}
	if z.On {
		logf("vùng x%d: %s (tâm %.0f, %.0f · bán kính %.0f m · đến %s)", z.K, map[bool]string{true: z.Name, false: "không tên"}[z.Name != ""], z.X, z.Y, z.R, zxHHMM(z.To))
		b, _ := json.Marshal(map[string]any{"on": 1, "x": z.X, "y": z.Y, "r": z.R, "n": z.Name, "to": z.To, "k": z.K})
		go evalApp("window.__vnutZx=Object.assign(" + string(b) + ",{at:Date.now()})")
	} else {
		logf("vùng x8: không có vùng đang mở")
		go evalApp("window.__vnutZx={on:0,at:Date.now()}")
	}
}

// zxPos: vị trí thời gian thực của chính mình (toạ độ game, cm) — gọi từ luồng nhận trạm chuyển tiếp
func zxPos(gx, gy float64) {
	zxSt.Lock()
	z := zxSt.z
	if !z.On {
		zxSt.Unlock()
		return
	}
	d := z.dist(gx, gy)
	if math.IsNaN(d) {
		zxSt.Unlock()
		return
	}
	in := zxSt.in
	switch {
	case in == -1:
		if d < 0 {
			in = 1
		} else {
			in = 0
		}
	case d < -5:
		in = 1
	case d > 15:
		in = 0
	}
	mode := -1
	if zxSt.pending {
		zxSt.pending, zxSt.shownKey = false, zxSt.key
		mode = 0
		if in == 1 {
			mode = 1
		}
	} else if zxSt.in != -1 && in != zxSt.in && time.Since(zxSt.lastPop) > 20*time.Second {
		mode = 1
		if in == 0 {
			mode = 2
		}
	}
	if zxSt.in != -1 && in != zxSt.in {
		logf("vùng x%d: %s vùng (cách mép %.0f m)", z.K, map[bool]string{true: "vào", false: "ra khỏi"}[in == 1], d)
	}
	zxSt.in = in
	if mode >= 0 {
		zxSt.lastPop = time.Now()
	}
	zxSt.Unlock()
	if mode >= 0 && srvInWorld() && !srvLocked() && !lifeDead() {
		zxAdd(zxSpec{Mode: mode, K: z.K, Name: z.Name, To: zxHHMM(z.To)})
	}
}

// zxNow: vùng đang mở (bản sao)
func zxNow() zxZone {
	zxSt.Lock()
	defer zxSt.Unlock()
	if z := zxSt.z; z.On && (z.To == 0 || time.Now().Unix() < z.To+60) {
		return z
	}
	return zxZone{}
}

// mmZonePic: vùng x8 theo px ảnh nền bản đồ tròn [x, y, bán kính] hoặc nil (đang giữ mmMu)
func mmZonePic(pk float64) []float64 {
	if !mmCalOK {
		return nil
	}
	z := zxNow()
	if !z.On {
		return nil
	}
	c := mmCal
	f := func(gx, gy float64) (float64, float64) {
		return (c[0]*gx + c[1]*gy + c[2]) / c[6], (c[3]*gx + c[4]*gy + c[5]) / c[6]
	}
	gx, gy, gr := z.X*100, z.Y*100, z.R*100
	x, y := f(gx, gy)
	x1, y1 := f(gx+gr, gy)
	x2, y2 := f(gx, gy+gr)
	r := (math.Hypot(x1-x, y1-y) + math.Hypot(x2-x, y2-y)) / 2
	if r <= 0 || math.IsNaN(r) {
		return nil
	}
	return []float64{x * pk, y * pk, r * pk}
}
