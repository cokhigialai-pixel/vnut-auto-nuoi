package main

// 13/12 21:23: thêm 10 mẫu popup NGHI LIÊN MINH (bang với bang) — mẫu 4…13 — để chủ server chọn. Chỉ vẽ, không gọi Windows.
// Cùng khung lm2W × lm2H (rộng gấp rưỡi bản cũ), góc vuông.

import "math"

// tô vùng chữ nhật theo hàm (màu, độ phủ) từng điểm ảnh
func lm3Fill(c *jpCanvas, x0, y0, x1, y1 float64, f func(px, py float64) (jpColor, float32)) {
	for y := int(math.Floor(y0)); y < int(math.Ceil(y1)); y++ {
		for x := int(math.Floor(x0)); x < int(math.Ceil(x1)); x++ {
			col, a := f(float64(x)+0.5, float64(y)+0.5)
			if a > 0 {
				c.over(x, y, col, a)
			}
		}
	}
}

// chữ căn giữa
func lm3TxtC(c *jpCanvas, m *jpMask, cx, b float64, col jpColor) { xsTxt(c, m, cx-m.adv/2, b, col) }

func lm3Build(w, h int, sp lm2Spec, mau int) []byte {
	u := float64(w) / lm2W
	U := func(v float64) float64 { return v * u }
	X := func(v float64) float64 { return U(lm2MX + v) }
	Y := func(v float64) float64 { return U(lm2MY + v) }
	c := &jpCanvas{w, h, make([]float32, w*h*4)}
	tc, tc1, tc2, ink := ksHex("d29bff"), ksHex("ecd3ff"), ksHex("7b2cbf"), ksHex("1a0030")
	white, soft := jpColor{1, 1, 1}, ksHex("e6dcf0")
	need := sp.Need
	if need <= 0 {
		need = 8
	}
	people := func(n int) string {
		if n <= 0 {
			return ""
		}
		return itoa(n) + " người"
	}
	info := sp.Info
	if info == "" && mau != 10 { // z156: mẫu 10 cả server thấy → không nhắc app quản lý / chủ server
		info = "Xem bằng chứng trong app quản lý"
	}
	pts := itoa(sp.P) + " ĐIỂM"
	box := kpPoly{{X(0), Y(0)}, {X(lm2CW), Y(0)}, {X(lm2CW), Y(lm2CH)}, {X(0), Y(lm2CH)}}
	shadow := func(p kpPoly) {
		lm2Shadow(c, w, h, func(px, py float64) float32 { return cov(p.sd(px, py)) }, u)
	}
	dark := func(p kpPoly, top, bot string) {
		ksPolyFill(c, p, func(_, py float64) jpColor {
			return ksGrad((py-Y(0))/U(lm2CH), []float64{0, 1}, []jpColor{ksHex(top), ksHex(bot)})
		})
	}
	switch mau {
	case 4: // NEON 2 MÀU BANG — viền trái màu bang A, viền phải màu bang B, giữa chữ tím
		shadow(box)
		dark(box, "120c1b", "07050b")
		t := math.Max(1.5, U(2))
		mid := X(lm2CW / 2)
		lm3Fill(c, X(0), Y(0), X(lm2CW), Y(lm2CH), func(px, py float64) (jpColor, float32) {
			e := math.Min(math.Min(px-X(0), X(lm2CW)-px), math.Min(py-Y(0), Y(lm2CH)-py))
			if e > t {
				if g := 1 - (e-t)/U(9); g > 0 { // quầng sáng bên trong
					col := sp.CA
					if px > mid {
						col = sp.CB
					}
					return col, float32(g * g * 0.35)
				}
				return jpColor{}, 0
			}
			col := sp.CA
			if px > mid {
				col = sp.CB
			}
			return col, 1
		})
		lmIcon(c, mid-U(17), Y(7), U(34), tc)
		lm3TxtC(c, jpText("NGHI LIÊN MINH · "+pts, "sans", U(11), 800), mid, Y(56), tc)
		lm3TxtC(c, jpText(info, "sans", U(10), 600), mid, Y(72), soft)
		ta, _ := jpFit("["+sp.TA+"]", "sans", U(24), U(150), 0.6, 800)
		tb, _ := jpFit("["+sp.TB+"]", "sans", U(24), U(150), 0.6, 800)
		xsTxt(c, ta, X(18), Y(40), white)
		xsTxt(c, jpText(people(sp.NA), "sans", U(12), 700), X(18), Y(62), sp.CA)
		xsTxt(c, tb, X(lm2CW-18)-tb.adv, Y(40), white)
		nb := jpText(people(sp.NB), "sans", U(12), 700)
		xsTxt(c, nb, X(lm2CW-18)-nb.adv, Y(62), sp.CB)
	case 5: // BĂNG CẢNH BÁO — sọc vàng đen bên trái
		shadow(box)
		dark(box, "1b1610", "0b0906")
		sw := U(56)
		lm3Fill(c, X(0), Y(0), X(0)+sw, Y(lm2CH), func(px, py float64) (jpColor, float32) {
			k := math.Mod((px-X(0))+(py-Y(0)), U(18))
			if k < U(9) {
				return ksHex("f5c400"), 1
			}
			return ksHex("111111"), 1
		})
		xsRect(c, X(0)+sw, Y(0), X(0)+sw+U(3), Y(lm2CH), ksHex("f5c400"), 1)
		tx := X(0) + sw + U(14)
		ex := tx + ksSpaced(c, "CẢNH BÁO LIÊN MINH", U(13.5), 800, 0.85, 0, tx, Y(18), ksHex("f5c400"), 1, U(1.3))
		pm := jpText(pts, "sans", U(12), 800)
		xsRect(c, ex+U(10), Y(18)-pm.cap-U(5), ex+U(20)+pm.adv, Y(18)+U(3), ksHex("f5c400"), 1)
		xsTxt(c, pm, ex+U(15), Y(18)-U(1), ksHex("111111"))
		x := tx
		x += lm2Chip(c, x, Y(46), U(17), sp.TA, sp.CA, u) + U(8)
		pl := jpText("+", "sans", U(20), 800)
		xsTxt(c, pl, x, Y(47), ksHex("f5c400"))
		x += pl.adv + U(8)
		x += lm2Chip(c, x, Y(46), U(17), sp.TB, sp.CB, u) + U(10)
		xsTxt(c, jpText(people(sp.NA)+" + "+people(sp.NB), "sans", U(12), 700), x, Y(46), soft)
		mt, _ := jpFit(info+"  ·  mở app quản lý", "sans", U(12), X(lm2CW)-U(8)-tx, 0.7, 700)
		xsTxt(c, mt, tx, Y(70), soft)
	case 6: // HUY HIỆU TRÒN — 2 huy hiệu bang chồng nhau
		shadow(box)
		dark(box, "1d1428", "0c0812")
		r := U(28)
		ca, cb, cy := X(46), X(46)+r*1.45, Y(lm2CH/2)
		lm3Fill(c, X(0), Y(0), X(150), Y(lm2CH), func(px, py float64) (jpColor, float32) {
			da, db := math.Hypot(px-ca, py-cy)-r, math.Hypot(px-cb, py-cy)-r
			if a := cov(db); a > 0 { // huy hiệu B đè lên A
				col := mixc(sp.CB, jpColor{0, 0, 0}, 0.35)
				if math.Abs(db+U(2)) < U(2) {
					col = sp.CB
				}
				return col, a
			}
			if a := cov(da); a > 0 {
				col := mixc(sp.CA, jpColor{0, 0, 0}, 0.35)
				if math.Abs(da+U(2)) < U(2) {
					col = sp.CA
				}
				return col, a
			}
			return jpColor{}, 0
		})
		ta, _ := jpFit(sp.TA, "sans", U(14), r*1.3, 0.6, 800)
		tb, _ := jpFit(sp.TB, "sans", U(14), r*1.3, 0.6, 800)
		lm3TxtC(c, ta, ca-U(4), cy+U(5), white)
		lm3TxtC(c, tb, cb+U(2), cy+U(5), white)
		tx := X(150)
		ksSpaced(c, "NGHI LIÊN MINH", U(13), 800, 0.85, 0, tx, Y(18), tc, 1, U(1.3))
		nm, _ := jpFit("["+sp.TA+"]  +  ["+sp.TB+"]", "sans", U(22), X(lm2CW)-U(90)-tx, 0.6, 800)
		xsTxt(c, nm, tx, Y(46), white)
		mt, _ := jpFit(people(sp.NA)+" · "+people(sp.NB)+"  ·  "+info, "sans", U(11.5), X(lm2CW)-U(84)-tx, 0.7, 600)
		xsTxt(c, mt, tx, Y(70), soft)
		pb := jpText(itoa(sp.P), "sans", U(30), 800)
		lm3TxtC(c, pb, X(lm2CW-40), Y(46), tc)
		lm3TxtC(c, jpText("ĐIỂM", "sans", U(10), 800), X(lm2CW-40), Y(60), soft)
	case 7: // THẺ ĐỎ — tông đỏ cảnh báo
		shadow(box)
		dark(box, "2a0d0d", "120505")
		xsRect(c, X(0), Y(0), X(8), Y(lm2CH), ksHex("ff3b3b"), 1)
		xsRect(c, X(8), Y(0), X(lm2CW), Y(26), ksHex("b3121b"), 1)
		ksSpaced(c, "NGHI LIÊN MINH GIỮA 2 BANG", U(13), 800, 0.85, 0, X(20), Y(18), white, 1, U(1.3))
		pm := jpText(pts, "sans", U(12.5), 800)
		xsTxt(c, pm, X(lm2CW-12)-pm.adv, Y(18), white)
		x := X(20)
		x += lm2Chip(c, x, Y(52), U(17), sp.TA, sp.CA, u) + U(6)
		sa := jpText(people(sp.NA), "sans", U(12.5), 700)
		xsTxt(c, sa, x, Y(52), soft)
		x += sa.adv + U(12)
		pl := jpText("+", "sans", U(20), 800)
		xsTxt(c, pl, x, Y(53), ksHex("ff6b6b"))
		x += pl.adv + U(12)
		x += lm2Chip(c, x, Y(52), U(17), sp.TB, sp.CB, u) + U(6)
		xsTxt(c, jpText(people(sp.NB), "sans", U(12.5), 700), x, Y(52), soft)
		mt, _ := jpFit(info+"  ·  mở app quản lý để xem", "sans", U(11.5), U(lm2CW-30), 0.7, 600)
		xsTxt(c, mt, X(20), Y(72), ksHex("f0c8c8"))
	case 8: // TỐI GIẢN — 1 dòng tag thật to
		shadow(box)
		dark(box, "141019", "0a080d")
		xsRect(c, X(0), Y(lm2CH-3), X(lm2CW), Y(lm2CH), tc, 1)
		lmIcon(c, X(12), Y(lm2CH/2)-U(17), U(34), tc)
		xsTxt(c, jpText("NGHI LIÊN MINH", "sans", U(10.5), 800), X(56), Y(20), tc)
		nm, _ := jpFit("["+sp.TA+"]  +  ["+sp.TB+"]", "sans", U(28), U(270), 0.55, 800)
		xsTxt(c, nm, X(56), Y(52), white)
		xsTxt(c, jpText(info, "sans", U(10.5), 600), X(56), Y(70), soft)
		cw := U(70)
		xsRect(c, X(lm2CW)-cw, Y(0), X(lm2CW), Y(lm2CH-3), ksHex("2a1d3a"), 1)
		lm3TxtC(c, jpText(itoa(sp.P), "sans", U(30), 800), X(lm2CW)-cw/2, Y(44), white)
		lm3TxtC(c, jpText("ĐIỂM", "sans", U(10), 800), X(lm2CW)-cw/2, Y(60), tc)
	case 9: // HAI NỬA MÀU BANG — nền chia chéo 2 màu bang, giữa dấu ×
		shadow(box)
		cut := func(px, py float64) bool { return px-X(lm2CW/2) < (py-Y(lm2CH/2))*0.35 }
		lm3Fill(c, X(0), Y(0), X(lm2CW), Y(lm2CH), func(px, py float64) (jpColor, float32) {
			col := sp.CB
			if cut(px, py) {
				col = sp.CA
			}
			g := float32(0.28 + 0.12*(1-(py-Y(0))/U(lm2CH)))
			return mixc(jpColor{0.03, 0.02, 0.05}, col, g), 1
		})
		ta, _ := jpFit("["+sp.TA+"]", "sans", U(26), U(160), 0.6, 800)
		tb, _ := jpFit("["+sp.TB+"]", "sans", U(26), U(160), 0.6, 800)
		xsTxt(c, ta, X(18), Y(44), white)
		xsTxt(c, jpText(people(sp.NA), "sans", U(12), 700), X(18), Y(64), white)
		xsTxt(c, tb, X(lm2CW-18)-tb.adv, Y(44), white)
		nb := jpText(people(sp.NB), "sans", U(12), 700)
		xsTxt(c, nb, X(lm2CW-18)-nb.adv, Y(64), white)
		lm3TxtC(c, jpText("NGHI LIÊN MINH", "sans", U(11), 800), X(lm2CW/2), Y(16), white)
		lm3TxtC(c, jpText("×", "sans", U(30), 800), X(lm2CW/2), Y(52), white)
		lm3TxtC(c, jpText(pts, "sans", U(11), 800), X(lm2CW/2), Y(72), white)
	case 10: // BẢNG TIN — đầu bảng "TRẠM GIÁM SÁT" + 2 dòng bằng chứng
		shadow(box)
		dark(box, "0f1a1f", "070d10")
		xsRect(c, X(0), Y(0), X(lm2CW), Y(22), ksHex("1d3a44"), 1)
		xsTxt(c, jpText("TRẠM GIÁM SÁT  ·  NGHI LIÊN MINH", "sans", U(11), 800), X(10), Y(15.5), ksHex("8eecf5"))
		pm := jpText(pts, "sans", U(11), 800)
		xsRect(c, X(lm2CW-16)-pm.adv, Y(4), X(lm2CW-6), Y(18), tc, 1)
		xsTxt(c, pm, X(lm2CW-11)-pm.adv, Y(15.5), ink)
		// z156 (13/12 21:37, chủ server): bỏ dòng cuối ("chủ server đang xem bằng chứng" / "xem trong app quản lý") — cả server thấy popup này.
		// Còn 2 dòng: tag 2 bang + số người, và tóm tắt (cùng cắn · cùng hạ · đi cùng) — dàn đều trong khung.
		yb, yi := Y(50), Y(71)
		if info == "" {
			yb = Y(58)
		}
		x := X(10)
		x += lm2Chip(c, x, yb, U(16), sp.TA, sp.CA, u) + U(6)
		pl := jpText("+", "sans", U(18), 800)
		xsTxt(c, pl, x, yb+U(1), ksHex("8eecf5"))
		x += pl.adv + U(6)
		x += lm2Chip(c, x, yb, U(16), sp.TB, sp.CB, u) + U(10)
		xsTxt(c, jpText(people(sp.NA)+" · "+people(sp.NB), "sans", U(13), 700), x, yb, soft)
		if info != "" {
			it, _ := jpFit(info, "sans", U(12.5), U(lm2CW-20), 0.7, 600)
			xsTxt(c, it, X(10), yi, soft)
		}
	case 20: // z277 (15/12, chủ server chọn MẪU 5): chung chung — không tên bang, không điểm, không bằng chứng
		n := sp.NA + sp.NB
		if n >= 10 {
			n = n / 10 * 10
		}
		shadow(box)
		lm3Fill(c, X(0), Y(0), X(lm2CW), Y(lm2CH), func(px, py float64) (jpColor, float32) { return ksHex("101a1d"), 0.96 })
		xsFrame(c, X(0), Y(0), X(lm2CW), Y(lm2CH), math.Max(1, U(1)), ksHex("3a5a60"))
		xsRect(c, X(0), Y(0), X(5), Y(lm2CH), ksHex("c58bff"), 1)
		ksSpaced(c, "TRẠM GIÁM SÁT AI THÔNG BÁO", U(10), 800, 0.85, 0, X(20), Y(17), ksHex("c58bff"), 1, U(1.4)) // z278: tiêu đề trên cùng (chủ server)
		_ = n
		// 19/12 22:13 (chủ server): cả server thấy, CÓ GHI TÊN 2 BANG + số người từng bang
		t1, _ := jpFit("Nghi liên minh: ["+sp.TA+"] + ["+sp.TB+"]", "sans", U(19), U(lm2CW-34), 0.6, 800)
		xsTxt(c, t1, X(20), Y(43), ksHex("e8f2f4"))
		x2 := X(20)
		for i, pt := range []struct {
			s   string
			col jpColor
		}{{"[" + sp.TA + "] " + itoa(sp.NA) + " người", sp.CA}, {"  +  ", ksHex("a9c3c8")}, {"[" + sp.TB + "] " + itoa(sp.NB) + " người", sp.CB}, {"  đang đi chung", ksHex("a9c3c8")}} {
			m := jpText(pt.s, "sans", U(14), 700)
			if i == 3 && x2+m.adv > X(lm2CW-10) {
				break
			}
			xsTxt(c, m, x2, Y(66), pt.col)
			x2 += m.adv
		}
	case 11: // KÍNH MỜ — nền trong mờ, vạch tím bên trái
		lm3Fill(c, X(0), Y(0), X(lm2CW), Y(lm2CH), func(px, py float64) (jpColor, float32) {
			return ksHex("1a1424"), 0.62
		})
		xsFrame(c, X(0), Y(0), X(lm2CW), Y(lm2CH), math.Max(1, U(1)), ksHex("b98be8"))
		xsRect(c, X(0), Y(0), X(5), Y(lm2CH), tc, 1)
		lmIcon(c, X(16), Y(10), U(26), tc)
		ksSpaced(c, "NGHI LIÊN MINH", U(12.5), 800, 0.85, 0, X(48), Y(28), tc1, 1, U(1.3))
		pm := jpText(pts, "sans", U(12), 800)
		xsTxt(c, pm, X(lm2CW-12)-pm.adv, Y(28), tc1)
		nm, _ := jpFit("["+sp.TA+"] "+people(sp.NA)+"   +   ["+sp.TB+"] "+people(sp.NB), "sans", U(19), U(lm2CW-30), 0.6, 800)
		xsTxt(c, nm, X(16), Y(54), white)
		mt, _ := jpFit(info+"  ·  mở app quản lý để xem", "sans", U(11), U(lm2CW-30), 0.7, 600)
		xsTxt(c, mt, X(16), Y(72), soft)
	case 12: // ĐỒNG HỒ ĐIỂM — vòng điểm bên trái
		shadow(box)
		dark(box, "1a1224", "0a070e")
		gx, gy, gr := X(40), Y(lm2CH/2), U(28)
		f := math.Min(1, float64(sp.P)/float64(need))
		lm3Fill(c, gx-gr-U(4), gy-gr-U(4), gx+gr+U(4), gy+gr+U(4), func(px, py float64) (jpColor, float32) {
			d := math.Abs(math.Hypot(px-gx, py-gy)-gr) - U(4)
			a := cov(d)
			if a <= 0 {
				return jpColor{}, 0
			}
			ang := math.Atan2(px-gx, -(py - gy))
			if ang < 0 {
				ang += 2 * math.Pi
			}
			if ang/(2*math.Pi) <= f {
				return tc, a
			}
			return ksHex("2e2340"), a
		})
		lm3TxtC(c, jpText(itoa(sp.P), "sans", U(20), 800), gx, gy+U(4), white)
		lm3TxtC(c, jpText("ĐIỂM", "sans", U(8), 800), gx, gy+U(15), soft)
		tx := X(84)
		ksSpaced(c, "NGHI LIÊN MINH", U(12.5), 800, 0.85, 0, tx, Y(18), tc, 1, U(1.3))
		x := tx
		x += lm2Chip(c, x, Y(46), U(17), sp.TA, sp.CA, u) + U(6)
		sa := jpText(people(sp.NA), "sans", U(12), 700)
		xsTxt(c, sa, x, Y(46), soft)
		x += sa.adv + U(10)
		pl := jpText("+", "sans", U(20), 800)
		xsTxt(c, pl, x, Y(47), tc)
		x += pl.adv + U(10)
		x += lm2Chip(c, x, Y(46), U(17), sp.TB, sp.CB, u) + U(6)
		xsTxt(c, jpText(people(sp.NB), "sans", U(12), 700), x, Y(46), soft)
		mt, _ := jpFit(info+"  ·  mở app quản lý", "sans", U(11.5), X(lm2CW)-U(10)-tx, 0.7, 600)
		xsTxt(c, mt, tx, Y(70), soft)
	default: // 13 · RUY BĂNG — dải "LIÊN MINH?" chéo góc trái, tag giữa, dải bằng chứng dưới
		shadow(box)
		dark(box, "1c1427", "0b0810")
		rib := kpPoly{{X(0), Y(0)}, {X(118), Y(0)}, {X(104), Y(24)}, {X(0), Y(24)}}
		ksPolyFill(c, rib, func(px, _ float64) jpColor {
			return ksGrad((px-X(0))/U(118), []float64{0, 1}, []jpColor{tc2, tc})
		})
		xsTxt(c, jpText("LIÊN MINH?", "sans", U(13), 800), X(10), Y(17), white)
		pm := jpText(pts, "sans", U(12), 800)
		xsTxt(c, pm, X(lm2CW-12)-pm.adv, Y(17), tc)
		nm, _ := jpFit("["+sp.TA+"]   +   ["+sp.TB+"]", "sans", U(26), U(lm2CW-30), 0.6, 800)
		lm3TxtC(c, nm, X(lm2CW/2), Y(52), white)
		xsRect(c, X(0), Y(58), X(lm2CW), Y(lm2CH), ksHex("241a33"), 1)
		mt, _ := jpFit(people(sp.NA)+" · "+people(sp.NB)+"  ·  "+info+"  ·  mở app quản lý", "sans", U(11), U(lm2CW-20), 0.7, 600)
		lm3TxtC(c, mt, X(lm2CW/2), Y(74), soft)
	}
	out := make([]byte, w*h*4)
	xsToBGRA(c, out)
	return out
}
