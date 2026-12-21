package main

// 13/12: POPUP ĐẾM NGƯỢC KHỞI ĐỘNG LẠI MÁY CHỦ — mẫu A "Bảng thép" (chủ server chọn trên ảnh mẫu).
//   Khối nghiêng bên trái có biểu tượng khởi động lại · nhãn "MÁY CHỦ KHỞI ĐỘNG LẠI SAU" · số đếm mm:ss to, nghiêng ·
//   ô "LÚC 06:00" · dòng nhắc "Cất khủng long vào kho hoặc tìm chỗ an toàn" · vạch chấm ở đáy ngắn dần theo thời gian còn lại.
//   Từ 15:00 tới 01:01 màu vàng · 60 giây cuối màu đỏ · về 0: "ĐANG KHỞI ĐỘNG LẠI".
// Phần tĩnh (bóng đổ, bảng, khối, chữ) dựng 1 lần cho mỗi màu; mỗi giây chỉ vẽ lại số + vạch chấm.
// Không gọi Windows (xem trước được trên máy khác); cửa sổ ở restart_win.go.

import (
	"math"
)

// 13/12 02:32: cỡ BẰNG NHÃN XỔ SỐ (chủ server thấy to quá): khung 304 × 100 đơn vị, thẻ 284 × 80 + lề 10 cho bóng.
const (
	rsMX, rsMY = 10.0, 10.0
	rsCW, rsCH = 385.0, 80.0 // z194 (14/12, chủ server): dài thêm 1/3 chiều ngang (284 → 385, khung 304 → 405)
	rsW, rsH   = 405.0, 100.0
	rsTicks    = 12
)

type rsTheme struct{ c, c1, c2, ink jpColor }

func rsThemeOf(red bool) rsTheme {
	if red {
		return rsTheme{ksHex("ff4d5e"), ksHex("ffb3ba"), ksHex("c9184a"), ksHex("2a0008")}
	}
	return rsTheme{ksHex("ffb547"), ksHex("ffe3a3"), ksHex("e8860c"), ksHex("1d1000")}
}

// rsBase: phần tĩnh của popup (mode 0 đang đếm · 1 đang khởi động lại)
type rsBase struct {
	w, h int
	red  bool
	mode int
	at   string
	c    *jpCanvas
	u    float64
}

func rsBuildBase(w, h int, red bool, mode int, at string) *rsBase {
	u := float64(w) / rsW
	U := func(v float64) float64 { return v * u }
	X := func(v float64) float64 { return U(rsMX + v) }
	Y := func(v float64) float64 { return U(rsMY + v) }
	c := &jpCanvas{w, h, make([]float32, w*h*4)}
	t := rsThemeOf(red)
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
	// bảng thép + vệt sáng mép trên
	cols := []jpColor{ksHex("1b2a31"), ksHex("0c161b"), ksHex("0a1216")}
	ksPolyFill(c, slab, func(_, py float64) jpColor { return ksGrad((py-Y(0))/U(rsCH), []float64{0, 0.48, 1}, cols) })
	for x := int(X(bw)); x < int(X(rsCW)); x++ {
		f := (float64(x) - X(bw)) / (X(rsCW) - X(bw))
		a := float32(0.35 * math.Max(0, 1-math.Abs(f-0.5)*2))
		for y := int(Y(0)); y < int(Y(0)+math.Max(1, U(1.5))); y++ {
			c.over(x, y, jpColor{1, 1, 1}, a)
		}
	}
	// khối màu (chéo 135°) + biểu tượng
	bcx, bcy, L := X(bw/2), Y(rsCH/2), U((bw+rsCH)*0.7071)
	ksPolyFill(c, blk, func(px, py float64) jpColor {
		return ksGrad(((px-bcx)*0.7071+(py-bcy)*0.7071)/L+0.5, []float64{0, 1}, []jpColor{t.c1, t.c2})
	})
	rsIcon(c, X(bw/2-4)-U(21), Y(rsCH/2)-U(21), U(42), t.ink)
	// nhãn
	lbl := "KHỞI ĐỘNG LẠI SAU"
	switch {
	case mode == 1:
		lbl = "ĐANG KHỞI ĐỘNG LẠI"
	case red:
		lbl = "SẮP KHỞI ĐỘNG LẠI"
	}
	// z195 (14/12, chủ server: "sắp xếp bố cục + chữ cho hợp lý, dễ đọc" sau khi khung dài thêm 1/3):
	//   dòng 1: nhãn (trái) · ô "LÚC 06:00" (sát phải) — dòng 2: số đếm to (trái) │ 2 dòng nhắc (phải) — đáy: vạch chấm thời gian
	tx := X(bw + 3)
	right := X(rsCW) - U(8)
	if at != "" {
		rsChipR(c, "LÚC "+at, right, Y(20), U(14), t.c, t.ink, U)
	}
	ksSpaced(c, lbl, U(15), 700, 0.88, 0.2, tx, Y(20), t.c, 1, U(0.9))
	tip1, tip2 := "Cất khủng long vào kho", "hoặc tìm chỗ an toàn"
	if mode == 1 {
		tip1, tip2 = "Máy chủ đang bật lại", "Vào lại sau 2 – 3 phút"
	}
	dw := ksT("00:00", U(41), 700, 0.80, 0.2).adv
	ux := tx + dw + U(12) // vạch ngăn số đếm │ dòng nhắc
	xsRect(c, ux, Y(30), ux+math.Max(1, U(1.2)), Y(59), jpColor{1, 1, 1}, 0.18)
	tx2 := ux + U(11)
	m1, _ := jpFit(tip1, "sans", U(17), right-tx2, 0.7, 700)
	xsTxt(c, m1, tx2, Y(42), ksHex("f2f7f8"))
	m2, _ := jpFit(tip2, "sans", U(14), right-tx2, 0.7, 600)
	xsTxt(c, m2, tx2, Y(59), ksHex("9fb4ba"))
	return &rsBase{w: w, h: h, red: red, mode: mode, at: at, c: c, u: u}
}

// rsChipR: ô chữ nền màu, chữ tối, mép phải tại xr, chân chữ tại base (cùng hàng với nhãn) — trả mép trái
func rsChipR(c *jpCanvas, s string, xr, base, em float64, bg, ink jpColor, U func(float64) float64) float64 {
	m := jpText(s, "sans", em, 700)
	if m.w == 0 {
		return xr
	}
	pw, ph := U(6), U(4)
	x0 := xr - m.adv - 2*pw
	xsRect(c, x0, base-m.cap-ph, xr, base+ph, bg, 1)
	xsTxt(c, m, x0+pw, base, ink)
	return x0
}

// rsIcon: biểu tượng khởi động lại (vòng cung có mũi tên + vạch giữa) trong ô vuông cạnh s, toạ độ gốc theo khung 100 × 100
func rsIcon(c *jpCanvas, x0, y0, s float64, col jpColor) {
	k := s / 100
	P := func(x, y float64) [2]float64 { return [2]float64{x0 + x*k, y0 + y*k} }
	cx, cy := x0+50*k, y0+50*k
	r0, hw := 36*k, 5.5*k
	const g0, g1 = -142.0, -90.0 // khe hở của vòng cung (độ)
	for y := int(y0); y <= int(y0+s); y++ {
		for x := int(x0); x <= int(x0+s); x++ {
			px, py := float64(x)+0.5, float64(y)+0.5
			dx, dy := px-cx, py-cy
			r := math.Hypot(dx, dy)
			a := cov(math.Abs(r-r0) - hw)
			if a <= 0 {
				continue
			}
			ang := math.Atan2(dy, dx) * 180 / math.Pi
			if ang > g0 && ang < g1 { // trong khe: mờ theo khoảng cách tới 2 mép khe (đầu vòng cung cắt thẳng)
				d := math.Min(ang-g0, g1-ang) * math.Pi / 180 * r
				a *= cov(d)
			}
			if a > 0 {
				c.over(x, y, col, a)
			}
		}
	}
	tri := kpPoly{P(6, 16), P(38, 12), P(26, 44)}
	ksPolyFill(c, tri, func(float64, float64) jpColor { return col })
	xsRect(c, x0+44*k, y0+34*k, x0+56*k, y0+66*k, col, 1)
}

// rsFrame: ghép phần tĩnh + số đếm + vạch chấm → ảnh BGRA (nhân trước alpha) đưa thẳng cho cửa sổ
func rsFrame(b *rsBase, left, total int, out []byte) {
	u := b.u
	U := func(v float64) float64 { return v * u }
	X := func(v float64) float64 { return U(rsMX + v) }
	Y := func(v float64) float64 { return U(rsMY + v) }
	t := rsThemeOf(b.red)
	c := &jpCanvas{b.w, b.h, make([]float32, len(b.c.p))}
	copy(c.p, b.c.p)
	if left < 0 {
		left = 0
	}
	mm, ss := left/60, left%60
	two := func(v int) string {
		if v < 10 {
			return "0" + itoa(v)
		}
		return itoa(v)
	}
	dg := ksT(two(mm)+":"+two(ss), U(41), 700, 0.80, 0.2)
	tx, base := X(73), Y(59) // z195: số đếm thẳng hàng với 2 dòng nhắc bên phải
	// quầng sáng dưới số
	{
		pad := 10
		gw, gh := dg.w+2*pad, dg.h+2*pad
		gm := make([]float32, gw*gh)
		for y := 0; y < dg.h; y++ {
			for x := 0; x < dg.w; x++ {
				gm[(y+pad)*gw+x+pad] = dg.a[y*dg.w+x]
			}
		}
		gl := jpBlur(gm, gw, gh, int(math.Max(2, math.Round(U(4)))))
		ox, oy := int(math.Round(tx-dg.bx))-pad, int(math.Round(base-dg.by))-pad
		for y := 0; y < gh; y++ {
			for x := 0; x < gw; x++ {
				if v := gl[y*gw+x]; v > 0 {
					c.over(ox+x, oy+y, t.c, v*0.75)
				}
			}
		}
	}
	ksTxtA(c, dg, tx, base, jpColor{1, 1, 1}, 1)
	// z195: ô "LÚC 06:00" đã nằm sát phải dòng nhãn (phần tĩnh)
	// vạch chấm: phần còn lại sáng, phần đã qua tối
	on := rsTicks
	if total > 0 {
		on = int(math.Ceil(float64(left) / float64(total) * rsTicks))
	}
	if on < 1 && left > 0 {
		on = 1
	}
	x0, x1 := X(73), X(rsCW-7)
	gap := U(3.5)
	sw := (x1 - x0 - gap*(rsTicks-1)) / rsTicks
	for i := 0; i < rsTicks; i++ {
		sx := x0 + float64(i)*(sw+gap)
		if i < on {
			xsRect(c, sx, Y(rsCH-5), sx+sw, Y(rsCH-3), t.c, 1)
		} else {
			xsRect(c, sx, Y(rsCH-5), sx+sw, Y(rsCH-3), jpColor{1, 1, 1}, 0.13)
		}
	}
	xsToBGRA(c, out)
}
