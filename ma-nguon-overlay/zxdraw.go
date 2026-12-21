package main

// 13/12: POPUP VÙNG TĂNG TRƯỞNG x8 — mọi người chơi. Trạm chuyển tiếp v18 mở vùng theo giờ chủ server đặt (app quản lý);
// plugin trên máy chủ nhân tốc độ trưởng thành của ai đứng trong vòng tròn.
// Cùng kiểu "Bảng thép" + cùng cỡ với popup đếm ngược / chuỗi hạ gục / nghi liên minh (304 × 100 đơn vị), màu xanh lá.
//   Khối nghiêng bên trái ghi "x8" · tiêu đề + ô "ĐẾN 06:00" · dòng to · dòng nhắc.
//   3 kiểu: 0 = vùng vừa mở · 1 = mình vừa vào vùng · 2 = mình vừa ra khỏi vùng (màu nhạt hơn).
// Không gọi Windows (xem trước được trên máy khác); cửa sổ ở sbpop_win.go.

import "math"

type zxSpec struct {
	Mode int    // 0 mở · 1 vào · 2 ra
	K    int    // hệ số (8)
	Name string // tên vùng ("" = không đặt tên)
	To   string // giờ đóng "06:00" ("" = không ghi)
	Test bool
}

func zxBuild(w, h int, sp zxSpec) []byte {
	u := float64(w) / rsW
	U := func(v float64) float64 { return v * u }
	X := func(v float64) float64 { return U(rsMX + v) }
	Y := func(v float64) float64 { return U(rsMY + v) }
	c := &jpCanvas{w, h, make([]float32, w*h*4)}
	k := sp.K
	if k < 2 {
		k = 8
	}
	kx := "x" + itoa(k)
	tc, tc1, tc2, ink := ksHex("7dffa0"), ksHex("d4ffe0"), ksHex("1f9d4c"), ksHex("05230f")
	if sp.Mode == 2 { // ra khỏi vùng: xám xanh, dịu hơn
		tc, tc1, tc2, ink = ksHex("b8c7bd"), ksHex("e3ebe5"), ksHex("6f8577"), ksHex("17201a")
	}
	const bw, sl = 70.0, 18.0
	slab := kpPoly{{X(bw - 30), Y(0)}, {X(rsCW), Y(0)}, {X(rsCW), Y(rsCH)}, {X(bw - 30 - sl), Y(rsCH)}}
	blk := kpPoly{{X(sl), Y(0)}, {X(bw), Y(0)}, {X(bw - sl), Y(rsCH)}, {X(0), Y(rsCH)}}
	// bóng đổ
	{
		m := make([]float32, w*h)
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				px, py := float64(x)+0.5, float64(y)+0.5
				m[y*w+x] = float32(math.Max(float64(cov(slab.sd(px, py))), float64(cov(blk.sd(px, py)))))
			}
		}
		sh := jpBlur(m, w, h, int(math.Max(2, math.Round(U(4)))))
		dy := int(math.Round(U(3)))
		for y := dy; y < h; y++ {
			for x := 0; x < w; x++ {
				if v := sh[(y-dy)*w+x]; v > 0 {
					c.over(x, y, jpColor{0, 0, 0}, v*0.6)
				}
			}
		}
	}
	// bảng thép xanh rêu đậm + vệt sáng mép trên
	cols := []jpColor{ksHex("17291d"), ksHex("0b1810"), ksHex("08110b")}
	if sp.Mode == 2 {
		cols = []jpColor{ksHex("1f2522"), ksHex("121614"), ksHex("0d100e")}
	}
	ksPolyFill(c, slab, func(_, py float64) jpColor { return ksGrad((py-Y(0))/U(rsCH), []float64{0, 0.48, 1}, cols) })
	for x := int(X(bw)); x < int(X(rsCW)); x++ {
		f := (float64(x) - X(bw)) / (X(rsCW) - X(bw))
		a := float32(0.35 * math.Max(0, 1-math.Abs(f-0.5)*2))
		for y := int(Y(0)); y < int(Y(0)+math.Max(1, U(1.5))); y++ {
			c.over(x, y, jpColor{1, 1, 1}, a)
		}
	}
	// khối màu + chữ "x8" nghiêng theo khối
	bcx, bcy, L := X(bw/2), Y(rsCH/2), U((bw+rsCH)*0.7071)
	ksPolyFill(c, blk, func(px, py float64) jpColor {
		return ksGrad(((px-bcx)*0.7071+(py-bcy)*0.7071)/L+0.5, []float64{0, 1}, []jpColor{tc1, tc2})
	})
	{
		em := U(34)
		if k >= 10 {
			em = U(27)
		}
		m := ksT(kx, em, 900, 0.86, 0.22)
		if m != nil && m.w > 0 {
			ksTxtA(c, m, X(bw/2-4)-m.adv/2, Y(rsCH/2)+m.cap/2, ink, 1)
		}
	}
	// tiêu đề + ô giờ đóng
	title := "VÙNG " + kx + " ĐANG MỞ"
	switch sp.Mode {
	case 1:
		title = "ĐÃ VÀO VÙNG " + kx
	case 2:
		title = "ĐÃ RA KHỎI VÙNG " + kx
	}
	// z195 (khung dài thêm 1/3): dòng 1 nhãn (trái) · ô "ĐẾN 06:00" sát phải — dòng 2 chữ to — dòng 3 tên vùng (màu) + lời nhắc
	tx := X(bw + 3)
	right := X(rsCW) - U(8)
	if sp.To != "" {
		rsChipR(c, "ĐẾN "+sp.To, right, Y(20), U(14), tc, ink, U)
	}
	ksSpaced(c, title, U(15), 700, 0.88, 0.2, tx, Y(20), tc, 1, U(0.9))
	// dòng to + dòng nhắc (tên vùng tô màu cho dễ thấy)
	name := sp.Name
	big, hl, tip := name, "", "Lớn nhanh gấp "+itoa(k)+" lần · xem trên bản đồ"
	if name == "" {
		big = "Vùng tăng trưởng"
	}
	switch sp.Mode {
	case 1:
		big, hl, tip = "Lớn nhanh gấp "+itoa(k)+" lần", name, "Đang ở trong vòng tròn xanh"
	case 2:
		big, hl, tip = "Hết tăng trưởng "+kx, name, "Quay lại vòng tròn xanh để lớn nhanh"
	}
	nm, _ := jpFit(big, "sans", U(26), right-tx, 0.55, 800)
	xsTxt(c, nm, tx, Y(50), jpColor{1, 1, 1})
	tipc := ksHex("a9c9b3")
	if sp.Mode == 2 {
		tipc = ksHex("aab5ae")
	}
	x := tx
	if hl != "" {
		mh, _ := jpFit(hl, "sans", U(15), (right-tx)*0.55, 0.7, 700)
		xsTxt(c, mh, x, Y(70), tc)
		x += mh.adv
		tip = " · " + tip
	}
	mt, _ := jpFit(tip, "sans", U(15), right-x, 0.7, 600)
	xsTxt(c, mt, x, Y(70), tipc)
	out := make([]byte, w*h*4)
	xsToBGRA(c, out)
	return out
}

// ---- vùng x8 đang mở (Trạm chuyển tiếp gửi "zx" lúc nối + mỗi lần đổi) ----

type zxZone struct {
	On      bool
	X, Y, R float64 // mét (toạ độ game / 100)
	Name    string
	To      int64 // unix giây: giờ đóng
	K       int
}

// zxIn: điểm (gx, gy: toạ độ game, cm) cách tâm vùng bao xa so với bán kính (âm = ở trong); NaN nếu không có vùng
func (z zxZone) dist(gx, gy float64) float64 {
	if !z.On || z.R <= 0 {
		return math.NaN()
	}
	return math.Hypot(gx/100-z.X, gy/100-z.Y) - z.R
}
