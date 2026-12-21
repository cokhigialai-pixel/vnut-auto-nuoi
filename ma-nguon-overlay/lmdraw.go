package main

// 13/12: POPUP "NGHI LIÊN MINH" — chỉ app chủ server (Zeroth / Seven). Trạm chuyển tiếp v17 chấm điểm 2 nhóm khác nhau
// đi cùng / cùng cắn 1 người; đủ điểm → báo riêng app chủ server (chạy thử: không cảnh báo, không kick ai).
// Cùng kiểu "Bảng thép" + cùng cỡ với popup đếm ngược / nhãn xổ số (304 × 100 đơn vị), màu tím để không lẫn.
//   Khối nghiêng bên trái có 2 vòng móc vào nhau · "NGHI LIÊN MINH" + ô "8 ĐIỂM" · tên 2 nhóm to · dòng nhắc mở TAB.
// Không gọi Windows (xem trước được trên máy khác); cửa sổ ở lmpop_win.go.

import "math"

type lmSpec struct {
	A, B string // tên vài người của 2 nhóm
	P    int    // điểm
	Test bool
	// 7.9.257 (13/12 21:27, chủ server chọn MẪU 10 "Trạm giám sát" + cho cả server thấy): dữ liệu BANG với BANG (trạm chuyển tiếp v25)
	TA, TB         string // tag bang
	CA, CB         string // màu bang "#rrggbb"
	NA, NB         int    // số thành viên 2 bang đang online
	ND, NH, NT, Ev int    // số lần cùng cắn · cùng hạ · lượt đi cùng (5 phút / lượt) · tổng bằng chứng
	Owner          bool   // app chủ server (z156: popup bang với bang không còn dòng riêng cho chủ — cả server thấy giống nhau)
}

// lmClanBuild: popup MẪU 10 (lmdraw3.go) với dữ liệu thật
func lmClanBuild(w, h int, sp lmSpec) []byte {
	col := func(s, def string) jpColor {
		if len(s) == 7 && s[0] == '#' {
			return ksHex(s[1:])
		}
		return ksHex(def)
	}
	var parts []string
	if sp.ND > 0 {
		parts = append(parts, "Cùng cắn "+itoa(sp.ND)+" lần")
	}
	if sp.NH > 0 {
		parts = append(parts, "cùng hạ "+itoa(sp.NH)+" người")
	}
	if sp.NT > 0 {
		parts = append(parts, "đi cùng "+itoa(sp.NT*5)+" phút")
	}
	info := ""
	for i, p := range parts {
		if i > 0 {
			info += " · "
		}
		info += p
	}
	if info == "" && sp.Ev > 0 {
		info = itoa(sp.Ev) + " lần có bằng chứng"
	}
	if r := []rune(info); len(r) > 0 && r[0] >= 'a' && r[0] <= 'z' {
		info = string(r[0]-32) + string(r[1:])
	}
	ta, tb := sp.TA, sp.TB
	if ta == "" {
		ta = "?"
	}
	if tb == "" {
		tb = "?"
	}
	return lm3Build(w, h, lm2Spec{TA: ta, TB: tb, CA: col(sp.CA, "5b9cf5"), CB: col(sp.CB, "e0503f"), NA: sp.NA, NB: sp.NB, P: sp.P, Info: info}, 20) // z277: mẫu 5 chung chung (trước: mẫu 10)
}

func lmBuild(w, h int, sp lmSpec) []byte {
	u := float64(w) / rsW
	U := func(v float64) float64 { return v * u }
	X := func(v float64) float64 { return U(rsMX + v) }
	Y := func(v float64) float64 { return U(rsMY + v) }
	c := &jpCanvas{w, h, make([]float32, w*h*4)}
	tc, tc1, tc2, ink := ksHex("d29bff"), ksHex("ecd3ff"), ksHex("7b2cbf"), ksHex("1a0030")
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
	// bảng thép tím đậm + vệt sáng mép trên
	cols := []jpColor{ksHex("261b33"), ksHex("120c1b"), ksHex("0d0914")}
	ksPolyFill(c, slab, func(_, py float64) jpColor { return ksGrad((py-Y(0))/U(rsCH), []float64{0, 0.48, 1}, cols) })
	for x := int(X(bw)); x < int(X(rsCW)); x++ {
		f := (float64(x) - X(bw)) / (X(rsCW) - X(bw))
		a := float32(0.35 * math.Max(0, 1-math.Abs(f-0.5)*2))
		for y := int(Y(0)); y < int(Y(0)+math.Max(1, U(1.5))); y++ {
			c.over(x, y, jpColor{1, 1, 1}, a)
		}
	}
	// khối màu + 2 vòng móc vào nhau
	bcx, bcy, L := X(bw/2), Y(rsCH/2), U((bw+rsCH)*0.7071)
	ksPolyFill(c, blk, func(px, py float64) jpColor {
		return ksGrad(((px-bcx)*0.7071+(py-bcy)*0.7071)/L+0.5, []float64{0, 1}, []jpColor{tc1, tc2})
	})
	lmIcon(c, X(bw/2-4)-U(22), Y(rsCH/2)-U(22), U(44), ink)
	// nhãn + ô điểm
	tx := X(bw + 3)
	ex := tx + ksSpaced(c, "NGHI LIÊN MINH", U(14.5), 700, 0.82, 0.2, tx, Y(17.5), tc, 1, U(1.2))
	if sp.P > 0 {
		mc := jpText(itoa(sp.P)+" ĐIỂM", "sans", U(12.5), 700)
		cx0, cy1 := ex+U(8), Y(17.5)+U(2)
		cy0 := cy1 - mc.cap - U(6)
		if cx0+mc.adv+U(10) < X(rsCW)-U(4) {
			xsRect(c, cx0, cy0, cx0+mc.adv+U(10), cy1, tc, 1)
			xsTxt(c, mc, cx0+U(5), cy1-U(3), ink)
		}
	}
	// tên 2 nhóm (to nhất có thể, co lại nếu dài)
	names := sp.A + "  +  " + sp.B
	nm, _ := jpFit(names, "sans", U(21), X(rsCW)-U(7)-tx, 0.55, 800)
	xsTxt(c, nm, tx, Y(48), jpColor{1, 1, 1})
	// dòng nhắc
	tip := "Mở app quản lý để xem bằng chứng"
	if sp.Test {
		tip = "F2 thử · " + tip
	}
	mt, _ := jpFit(tip, "sans", U(14.5), X(rsCW)-U(7)-tx, 0.7, 700)
	xsTxt(c, mt, tx, Y(70.5), ksHex("e6dcf0"))
	out := make([]byte, w*h*4)
	xsToBGRA(c, out)
	return out
}

// lmIcon: 2 vòng móc vào nhau (liên minh) trong ô vuông cạnh s
func lmIcon(c *jpCanvas, x0, y0, s float64, col jpColor) {
	k := s / 100
	r0, hw := 24*k, 6*k
	cx1, cx2, cy := x0+36*k, x0+64*k, y0+50*k
	for y := int(y0); y <= int(y0+s); y++ {
		for x := int(x0); x <= int(x0+s); x++ {
			px, py := float64(x)+0.5, float64(y)+0.5
			a1 := cov(math.Abs(math.Hypot(px-cx1, py-cy)-r0) - hw)
			a2 := cov(math.Abs(math.Hypot(px-cx2, py-cy)-r0) - hw)
			// móc vào nhau: nửa trên vòng phải nằm dưới vòng trái (khe hở nhỏ quanh chỗ giao)
			if a1 > 0 && a2 > 0 && py < cy {
				a2 = 0
			}
			a := a1
			if a2 > a {
				a = a2
			}
			if a > 0 {
				c.over(x, y, col, a)
			}
		}
	}
}
