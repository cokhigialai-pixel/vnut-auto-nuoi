package main

// 13/12 21:20: POPUP "NGHI LIÊN MINH" kiểu BANG với BANG, khung rộng hơn (chủ server: "kéo dài chiều ngang, cho xem vài mẫu").
// 3 mẫu để chủ server chọn — chỉ vẽ (không gọi Windows), xem trước được trên máy khác. Đơn vị: khung lm2W × lm2H.
//   Mẫu 1 "Bảng thép rộng": khối tím nghiêng + nhãn + 2 ô tag bang (màu bang) + dòng tóm tắt bằng chứng.
//   Mẫu 2 "Đối đầu": 2 ô bang 2 bên (màu bang), giữa là vòng móc + điểm.
//   Mẫu 3 "Thanh điểm": nhãn + 2 tag bang + thanh điểm (đủ ngưỡng là đầy).

import "math"

const (
	lm2W, lm2H   = 460.0, 100.0
	lm2MX, lm2MY = 10.0, 10.0
	lm2CW, lm2CH = lm2W - 2*lm2MX, lm2H - 2*lm2MY
)

type lm2Spec struct {
	TA, TB string  // tag bang (không có ngoặc)
	CA, CB jpColor // màu bang
	NA, NB int     // số thành viên đang online
	P      int     // điểm
	Need   int     // ngưỡng điểm (mặc định 8)
	Info   string  // tóm tắt bằng chứng, vd "Cùng cắn 3 người · đi cùng 10 phút"
	Foot   string  // dòng cuối — z156: không dùng nữa (mẫu 10 cả server thấy, đã bỏ dòng cuối)
}

// ô tag bang: nền màu bang mờ + viền màu bang + chữ "[TAG]" trắng · trả bề rộng
func lm2Chip(c *jpCanvas, x, yb, em float64, tag string, col jpColor, u float64) float64 {
	m := jpText("["+tag+"]", "sans", em, 800)
	pad := u * 7
	y0, y1 := yb-m.cap-u*6, yb+u*5
	w := m.adv + 2*pad
	xsRect(c, x, y0, x+w, y1, col, 0.30)
	xsFrame(c, x, y0, x+w, y1, math.Max(1, u*1.4), col)
	xsTxt(c, m, x+pad, yb, jpColor{1, 1, 1})
	return w
}

func lm2Shadow(c *jpCanvas, w, h int, cover func(px, py float64) float32, u float64) {
	m := make([]float32, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			m[y*w+x] = cover(float64(x)+0.5, float64(y)+0.5)
		}
	}
	sh := jpBlur(m, w, h, int(math.Max(2, math.Round(u*4))))
	dy := int(math.Round(u * 3))
	for y := dy; y < h; y++ {
		for x := 0; x < w; x++ {
			if v := sh[(y-dy)*w+x]; v > 0 {
				c.over(x, y, jpColor{0, 0, 0}, v*0.6)
			}
		}
	}
}

func lm2Build(w, h int, sp lm2Spec, mau int) []byte {
	u := float64(w) / lm2W
	U := func(v float64) float64 { return v * u }
	X := func(v float64) float64 { return U(lm2MX + v) }
	Y := func(v float64) float64 { return U(lm2MY + v) }
	c := &jpCanvas{w, h, make([]float32, w*h*4)}
	tc, tc1, tc2, ink := ksHex("d29bff"), ksHex("ecd3ff"), ksHex("7b2cbf"), ksHex("1a0030")
	white := jpColor{1, 1, 1}
	need := sp.Need
	if need <= 0 {
		need = 8
	}
	cols := []jpColor{ksHex("261b33"), ksHex("120c1b"), ksHex("0d0914")}
	steel := func(_, py float64) jpColor { return ksGrad((py-Y(0))/U(lm2CH), []float64{0, 0.48, 1}, cols) }
	people := func(n int) string {
		if n <= 0 {
			return ""
		}
		return itoa(n) + " người"
	}
	switch mau {
	case 2: // ĐỐI ĐẦU
		slab := kpPoly{{X(14), Y(0)}, {X(lm2CW), Y(0)}, {X(lm2CW - 14), Y(lm2CH)}, {X(0), Y(lm2CH)}}
		lm2Shadow(c, w, h, func(px, py float64) float32 { return cov(slab.sd(px, py)) }, u)
		ksPolyFill(c, slab, steel)
		half := lm2CW / 2
		// 2 ô bang (dải màu bang nghiêng ở 2 mép)
		la := kpPoly{{X(14), Y(0)}, {X(24), Y(0)}, {X(10), Y(lm2CH)}, {X(0), Y(lm2CH)}}
		lb := kpPoly{{X(lm2CW - 10), Y(0)}, {X(lm2CW), Y(0)}, {X(lm2CW - 14), Y(lm2CH)}, {X(lm2CW - 24), Y(lm2CH)}}
		ksPolyFill(c, la, func(_, _ float64) jpColor { return sp.CA })
		ksPolyFill(c, lb, func(_, _ float64) jpColor { return sp.CB })
		// giữa: ô tím + vòng móc + điểm
		cx := X(half)
		md := kpPoly{{cx - U(34), Y(0)}, {cx + U(40), Y(0)}, {cx + U(34), Y(lm2CH)}, {cx - U(40), Y(lm2CH)}}
		bcx, bcy, L := cx, Y(lm2CH/2), U(80)
		ksPolyFill(c, md, func(px, py float64) jpColor {
			return ksGrad(((px-bcx)*0.7071+(py-bcy)*0.7071)/L+0.5, []float64{0, 1}, []jpColor{tc1, tc2})
		})
		lmIcon(c, cx-U(19), Y(6), U(38), ink)
		pm := jpText(itoa(sp.P)+" ĐIỂM", "sans", U(12.5), 800)
		xsTxt(c, pm, cx-pm.adv/2, Y(66), ink)
		// tên bang 2 bên
		side := func(x0, x1 float64, tag string, col jpColor, n int, right bool) {
			t, _ := jpFit("["+tag+"]", "sans", U(26), x1-x0, 0.6, 800)
			s := jpText(people(n), "sans", U(13), 700)
			if right {
				xsTxt(c, t, x1-t.adv, Y(42), white)
				xsTxt(c, s, x1-s.adv, Y(64), col)
			} else {
				xsTxt(c, t, x0, Y(42), white)
				xsTxt(c, s, x0, Y(64), col)
			}
		}
		side(X(30), cx-U(46), sp.TA, sp.CA, sp.NA, false)
		side(cx+U(46), X(lm2CW-30), sp.TB, sp.CB, sp.NB, true)
		// nhãn trên cùng giữa 2 bên (nhỏ)
		lb2 := jpText("NGHI LIÊN MINH", "sans", U(10.5), 800)
		_ = lb2
		ksSpaced(c, "NGHI LIÊN MINH", U(10.5), 800, 0.85, 0, X(30), Y(15), tc, 1, U(1.4))
		info := sp.Info
		if info == "" {
			info = "Xem bằng chứng trong app quản lý"
		}
		im, _ := jpFit(info, "sans", U(11.5), cx-U(46)-X(30)+U(120), 0.7, 600)
		_ = im
		ri, _ := jpFit("Xem bằng chứng trong app quản lý", "sans", U(10.5), X(lm2CW-30)-(cx+U(46)), 0.7, 600)
		xsTxt(c, ri, X(lm2CW-30)-ri.adv, Y(15), ksHex("e6dcf0"))
	case 3: // THANH ĐIỂM
		slab := kpPoly{{X(10), Y(0)}, {X(lm2CW), Y(0)}, {X(lm2CW - 10), Y(lm2CH)}, {X(0), Y(lm2CH)}}
		lm2Shadow(c, w, h, func(px, py float64) float32 { return cov(slab.sd(px, py)) }, u)
		ksPolyFill(c, slab, steel)
		// dải nhãn tím trên cùng
		band := kpPoly{{X(10), Y(0)}, {X(lm2CW), Y(0)}, {X(lm2CW - 3.3), Y(26)}, {X(3.3), Y(26)}}
		ksPolyFill(c, band, func(px, _ float64) jpColor {
			return ksGrad((px-X(0))/U(lm2CW), []float64{0, 1}, []jpColor{tc1, tc2})
		})
		lmIcon(c, X(12), Y(1), U(24), ink)
		ex := X(40) + ksSpaced(c, "NGHI LIÊN MINH", U(13), 800, 0.85, 0, X(40), Y(18), ink, 1, U(1.4))
		_ = ex
		pm := jpText(itoa(sp.P)+" / "+itoa(need)+" ĐIỂM", "sans", U(12.5), 800)
		xsTxt(c, pm, X(lm2CW-14)-pm.adv, Y(18), ink)
		// hàng 2 tag bang
		x := X(8)
		x += lm2Chip(c, x, Y(48), U(16), sp.TA, sp.CA, u) + U(6)
		sa := jpText(people(sp.NA), "sans", U(12), 700)
		xsTxt(c, sa, x, Y(48), ksHex("e6dcf0"))
		x += sa.adv + U(12)
		amp := jpText("+", "sans", U(20), 800)
		xsTxt(c, amp, x, Y(49), tc)
		x += amp.adv + U(12)
		x += lm2Chip(c, x, Y(48), U(16), sp.TB, sp.CB, u) + U(6)
		sb := jpText(people(sp.NB), "sans", U(12), 700)
		xsTxt(c, sb, x, Y(48), ksHex("e6dcf0"))
		// thanh điểm
		f := math.Min(1, float64(sp.P)/float64(need))
		bx0, bx1, by0, by1 := X(6), X(lm2CW-14), Y(57), Y(62)
		xsRect(c, bx0, by0, bx1, by1, ksHex("2a1f38"), 1)
		xsRect(c, bx0, by0, bx0+(bx1-bx0)*f, by1, tc, 1)
		info := sp.Info
		if info == "" {
			info = "Xem bằng chứng trong app quản lý"
		}
		im, _ := jpFit(info+"  ·  xem bằng chứng trong app quản lý", "sans", U(10.5), bx1-bx0, 0.7, 600)
		xsTxt(c, im, bx0, Y(75), ksHex("cdbfe0"))
	default: // 1 · BẢNG THÉP RỘNG
		const bw, sl = 70.0, 18.0
		slab := kpPoly{{X(bw - 30), Y(0)}, {X(lm2CW), Y(0)}, {X(lm2CW), Y(lm2CH)}, {X(bw - 30 - sl), Y(lm2CH)}}
		blk := kpPoly{{X(sl), Y(0)}, {X(bw), Y(0)}, {X(bw - sl), Y(lm2CH)}, {X(0), Y(lm2CH)}}
		lm2Shadow(c, w, h, func(px, py float64) float32 {
			return float32(math.Max(float64(cov(slab.sd(px, py))), float64(cov(blk.sd(px, py)))))
		}, u)
		ksPolyFill(c, slab, steel)
		bcx, bcy, L := X(bw/2), Y(lm2CH/2), U((bw+lm2CH)*0.7071)
		ksPolyFill(c, blk, func(px, py float64) jpColor {
			return ksGrad(((px-bcx)*0.7071+(py-bcy)*0.7071)/L+0.5, []float64{0, 1}, []jpColor{tc1, tc2})
		})
		lmIcon(c, X(bw/2-4)-U(22), Y(lm2CH/2)-U(22), U(44), ink)
		tx := X(bw + 3)
		ex := tx + ksSpaced(c, "NGHI LIÊN MINH GIỮA 2 BANG", U(13.5), 700, 0.82, 0.2, tx, Y(17), tc, 1, U(1.2))
		mc := jpText(itoa(sp.P)+" ĐIỂM", "sans", U(12.5), 700)
		cx0, cy1 := ex+U(10), Y(17)+U(2)
		xsRect(c, cx0, cy1-mc.cap-U(6), cx0+mc.adv+U(10), cy1, tc, 1)
		xsTxt(c, mc, cx0+U(5), cy1-U(3), ink)
		x := tx
		x += lm2Chip(c, x, Y(46), U(17), sp.TA, sp.CA, u) + U(6)
		sa := jpText(people(sp.NA), "sans", U(12.5), 700)
		xsTxt(c, sa, x, Y(46), ksHex("e6dcf0"))
		x += sa.adv + U(12)
		pl := jpText("+", "sans", U(20), 800)
		xsTxt(c, pl, x, Y(47), tc)
		x += pl.adv + U(12)
		x += lm2Chip(c, x, Y(46), U(17), sp.TB, sp.CB, u) + U(6)
		sb := jpText(people(sp.NB), "sans", U(12.5), 700)
		xsTxt(c, sb, x, Y(46), ksHex("e6dcf0"))
		info := sp.Info
		if info != "" {
			info += "  ·  "
		}
		mt, _ := jpFit(info+"Mở app quản lý để xem bằng chứng", "sans", U(12.5), X(lm2CW)-U(7)-tx, 0.7, 700)
		xsTxt(c, mt, tx, Y(70.5), ksHex("e6dcf0"))
	}
	out := make([]byte, w*h*4)
	xsToBGRA(c, out)
	return out
}
