package main

// 13/12: POPUP CHUỖI HẠ GỤC (mẫu G "Bảng thép" — chủ server chọn) ở mép phải màn hình game, cả server cùng thấy.
//   ×2 … ×5: khối nghiêng bên trái tô màu theo mức chuỗi (xanh → vàng → cam → đỏ), số nghiêng khổng lồ;
//   từ 6 mạng: HUYỀN THOẠI — khối vàng ngả hồng tím + vương miện, nền tím, quầng sáng tím quanh bảng.
//   Bên phải: ảnh đại diện · "CHUỖI HẠ GỤC" · tên + tag bang · loài % · "vừa hạ <tên>" · vạch chấm màu chuỗi ở đáy.
// Số mạng do Trạm đếm (mỗi lượt hạ +1 cho người hạ, ai chết thì về 0) → mọi máy thấy cùng một số.
// Phần này không gọi Windows (xem trước được trên máy khác); cửa sổ + hàng đợi ở kstreak_win.go.

import (
	"image"
	"math"
	"strings"
)

// 13/12 02:32: chủ server thấy popup to quá → cỡ BẰNG NHÃN XỔ SỐ: khung 304 × 100 đơn vị (thẻ 284 × 80 + lề 10 cho bóng),
// cùng tỉ lệ với nhãn xổ số (xsLblRect). Bỏ ảnh đại diện + dòng loài cho gọn; giữ khối số nghiêng + bảng thép + vạch chấm.
const (
	ksW, ksH   = 405.0, 100.0 // z194 (14/12, chủ server): dài thêm 1/3 chiều ngang (khung 304 → 405, thẻ 284 → 385)
	ksMX, ksMY = 10.0, 10.0
	ksCW, ksCH = 385.0, 80.0
	ksLegendN  = 6 // từ 6 mạng: HUYỀN THOẠI
)

type ksSpec struct {
	N    int    // số mạng liên tiếp (≥ 2)
	Name string // người hạ
	Tag  string // tag bang (có thể rỗng)
	TagC jpColor
	Sub  string // loài + % của người hạ
	Vic  string // vừa hạ ai
	Av   *image.NRGBA
	Ico  *image.NRGBA // hình loài (khi không có ảnh đại diện)
}

type ksTier struct{ c, c1, c2 jpColor }

func ksHex(s string) jpColor {
	s = strings.TrimPrefix(s, "#")
	v := 0
	for _, r := range s {
		v <<= 4
		switch {
		case r >= '0' && r <= '9':
			v |= int(r - '0')
		case r >= 'a' && r <= 'f':
			v |= int(r-'a') + 10
		case r >= 'A' && r <= 'F':
			v |= int(r-'A') + 10
		}
	}
	return jpColor{float32(v>>16&255) / 255, float32(v>>8&255) / 255, float32(v&255) / 255}
}

func ksTierOf(n int) ksTier {
	switch {
	case n <= 2:
		return ksTier{ksHex("8eecf5"), ksHex("c8fbff"), ksHex("2fb3c4")}
	case n == 3:
		return ksTier{ksHex("ffd166"), ksHex("fff0b3"), ksHex("e09f3e")}
	case n == 4:
		return ksTier{ksHex("ff9f43"), ksHex("ffd0a1"), ksHex("e8590c")}
	default:
		return ksTier{ksHex("ff5d6c"), ksHex("ffb3ba"), ksHex("c9184a")}
	}
}

// ksItalic: chữ nghiêng (Bahnschrift không có bản nghiêng) — trượt từng hàng theo độ cao so với chân chữ
func ksItalic(m *jpMask, sh float64) *jpMask {
	if m == nil || m.w == 0 || sh == 0 {
		return m
	}
	minS := (m.by - float64(m.h-1)) * sh // hàng dưới cùng (dưới chân chữ) lệch trái nhiều nhất
	off := -minS
	extra := int(math.Ceil(m.by*sh+off)) + 2
	w := m.w + extra
	o := &jpMask{w: w, h: m.h, a: make([]float32, w*m.h), bx: m.bx + off, by: m.by, adv: m.adv, cap: m.cap}
	for y := 0; y < m.h; y++ {
		s := (m.by-float64(y))*sh + off
		i0 := int(math.Floor(s))
		f := float32(s - float64(i0))
		row := m.a[y*m.w : y*m.w+m.w]
		for x := 0; x < m.w; x++ {
			v := row[x]
			if v == 0 {
				continue
			}
			X := x + i0
			if X >= 0 && X < w {
				o.a[y*w+X] += v * (1 - f)
			}
			if X+1 >= 0 && X+1 < w {
				o.a[y*w+X+1] += v * f
			}
		}
	}
	for i, v := range o.a {
		if v > 1 {
			o.a[i] = 1
		}
	}
	return o
}

// ksCondense: chữ hẹp = chữ Bahnschrift thường ép ngang còn k (không phụ thuộc máy có bản Condensed hay không)
func ksCondense(m *jpMask, k float64) *jpMask {
	if m == nil || m.w == 0 || k >= 0.999 {
		return m
	}
	w := int(math.Ceil(float64(m.w)*k)) + 1
	o := &jpMask{w: w, h: m.h, a: make([]float32, w*m.h), bx: m.bx * k, by: m.by, adv: m.adv * k, cap: m.cap}
	inv := 1 / k
	for y := 0; y < m.h; y++ {
		row := m.a[y*m.w : (y+1)*m.w]
		for X := 0; X < w; X++ {
			s0, s1 := float64(X)*inv, float64(X+1)*inv
			acc := 0.0
			for sx := int(s0); sx < m.w && float64(sx) < s1; sx++ {
				lo, hi := math.Max(s0, float64(sx)), math.Min(s1, float64(sx+1))
				if hi > lo {
					acc += float64(row[sx]) * (hi - lo)
				}
			}
			o.a[y*w+X] = float32(math.Min(1, acc*k))
		}
	}
	return o
}

// ksT: chữ của popup — cond < 1: ép hẹp · sh ≠ 0: nghiêng
func ksT(s string, em float64, weight int, cond, sh float64) *jpMask {
	m := jpText(s, "sans", em, weight)
	if cond > 0 && cond < 1 {
		m = ksCondense(m, cond)
	}
	if sh != 0 {
		m = ksItalic(m, sh)
	}
	return m
}

// ksSpaced: chữ giãn khoảng cách từng ký tự (nhãn "CHUỖI HẠ GỤC"); trả bề rộng đã vẽ
func ksSpaced(c *jpCanvas, s string, em float64, weight int, cond, sh float64, x, b float64, col jpColor, a float32, spacing float64) float64 {
	x0 := x
	for _, r := range s {
		if r == ' ' {
			x += em*0.28*math.Max(cond, 0.5) + spacing
			continue
		}
		m := ksT(string(r), em, weight, cond, sh)
		ksTxtA(c, m, x, b, col, a)
		x += m.adv + spacing
	}
	return x - x0 - spacing
}

// chữ có độ đậm a (0..1)
func ksTxtA(c *jpCanvas, m *jpMask, x, b float64, col jpColor, a float32) {
	if m == nil || m.w == 0 {
		return
	}
	ox, oy := int(math.Round(x-m.bx)), int(math.Round(b-m.by))
	for y := 0; y < m.h; y++ {
		for xx := 0; xx < m.w; xx++ {
			if v := m.a[y*m.w+xx]; v > 0 {
				c.over(ox+xx, oy+y, col, v*a)
			}
		}
	}
}

// đa giác lồi tô màu theo hàm màu (khử răng cưa bằng khoảng cách có dấu)
func ksPolyFill(c *jpCanvas, p kpPoly, colAt func(x, y float64) jpColor) {
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, v := range p {
		x0, y0 = math.Min(x0, v[0]), math.Min(y0, v[1])
		x1, y1 = math.Max(x1, v[0]), math.Max(y1, v[1])
	}
	for y := int(math.Floor(y0)) - 1; y <= int(math.Ceil(y1)); y++ {
		for x := int(math.Floor(x0)) - 1; x <= int(math.Ceil(x1)); x++ {
			px, py := float64(x)+0.5, float64(y)+0.5
			a := cov(p.sd(px, py))
			if a > 0 {
				c.over(x, y, colAt(px, py), a)
			}
		}
	}
}

// màu theo các mốc (t 0..1)
func ksGrad(t float64, stops []float64, cols []jpColor) jpColor {
	t = math.Max(0, math.Min(1, t))
	for i := 1; i < len(stops); i++ {
		if t <= stops[i] {
			k := (t - stops[i-1]) / math.Max(1e-6, stops[i]-stops[i-1])
			return mixc(cols[i-1], cols[i], float32(k))
		}
	}
	return cols[len(cols)-1]
}

// ksBuild: vẽ cả popup vào ảnh BGRA (nhân trước alpha) cỡ w × h (tỉ lệ 304 × 100)
func ksBuild(w, h int, sp ksSpec) []byte {
	u := float64(w) / ksW
	U := func(v float64) float64 { return v * u }
	c := &jpCanvas{w, h, make([]float32, w*h*4)}
	X := func(v float64) float64 { return U(ksMX + v) }
	Y := func(v float64) float64 { return U(ksMY + v) }
	leg := sp.N >= ksLegendN
	t := ksTierOf(sp.N)
	acc := t.c
	gold := ksHex("ffd166")
	if leg {
		acc = gold
	}
	bw := 84.0 // bề rộng khối số
	if leg {
		bw = 112
	}
	const sl = 18.0 // độ nghiêng
	slab := kpPoly{{X(bw - 30), Y(0)}, {X(ksCW), Y(0)}, {X(ksCW), Y(ksCH)}, {X(bw - 30 - sl), Y(ksCH)}}
	blk := kpPoly{{X(sl), Y(0)}, {X(bw), Y(0)}, {X(bw - sl), Y(ksCH)}, {X(0), Y(ksCH)}}

	// 1) bóng đổ (+ quầng tím cho HUYỀN THOẠI)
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
		if leg {
			gl := jpBlur(m, w, h, int(math.Max(2, math.Round(U(5)))))
			pur := ksHex("c77dff")
			for i, v := range gl {
				if v > 0 {
					c.over(i%w, i/w, pur, v*0.8)
				}
			}
		}
	}

	// 2) bảng thép (tím với HUYỀN THOẠI) + vệt sáng mép trên
	slabCols := []jpColor{ksHex("1b2a31"), ksHex("0c161b"), ksHex("0a1216")}
	slabStops := []float64{0, 0.48, 1}
	if leg {
		slabCols = []jpColor{ksHex("3a1260"), ksHex("1d0836"), ksHex("14052a")}
		slabStops = []float64{0, 0.55, 1}
	}
	ksPolyFill(c, slab, func(_, py float64) jpColor { return ksGrad((py-Y(0))/U(ksCH), slabStops, slabCols) })
	for x := int(X(bw)); x < int(X(ksCW)); x++ {
		f := (float64(x) - X(bw)) / (X(ksCW) - X(bw))
		a := float32(0.35 * math.Max(0, 1-math.Abs(f-0.5)*2))
		for y := int(Y(0)); y < int(Y(0)+math.Max(1, U(1.5))); y++ {
			c.over(x, y, jpColor{1, 1, 1}, a)
		}
	}

	// 3) khối số (chéo 135°)
	bcols, bstops := []jpColor{t.c1, t.c2}, []float64{0, 1}
	if leg {
		bcols, bstops = []jpColor{ksHex("fff3c4"), gold, ksHex("b5179e")}, []float64{0, 0.4, 1}
	}
	bcx, bcy, L := X(bw/2), Y(ksCH/2), U((bw+ksCH)*0.7071)
	ksPolyFill(c, blk, func(px, py float64) jpColor {
		return ksGrad(((px-bcx)*0.7071+(py-bcy)*0.7071)/L+0.5, bstops, bcols)
	})
	ink := ksHex("06141a")
	if !leg {
		// z196 (14/12, chủ server: "đẩy ×3 sang phải một xíu, chữ × bé tí thế"): × to + đậm gần bằng nửa chữ số, cả cụm dịch phải
		//   × vẽ bằng 2 thanh chéo dày (không phụ thuộc phông — phông chữ vẽ × rất nhỏ), cao ~ nửa chữ số, nghiêng theo chữ
		mn := ksT(itoa(sp.N), U(64), 700, 0.80, 0.2)
		base := Y(ksCH/2) + mn.cap/2
		r := mn.cap * 0.25 // nửa cạnh dấu ×
		gx := U(4)         // khe giữa × và số
		tw := 2*r + gx + mn.adv
		x0 := X(bw/2+1) - tw/2
		cx, cy := x0+r, base-mn.cap*0.36
		th := math.Max(1.5, U(6)) // độ dày nét
		sk := func(x, y float64) [2]float64 { return [2]float64{x + (base-y)*0.2, y} }
		bar := func(dx, dy float64) kpPoly {
			l := math.Hypot(dx, dy)
			nx, ny := dy/l*th/2, -dx/l*th/2 // chiều điểm theo kiểu kpPoly (thuận chiều kim đồng hồ trên màn hình)
			return kpPoly{sk(cx-dx+nx, cy-dy+ny), sk(cx+dx+nx, cy+dy+ny), sk(cx+dx-nx, cy+dy-ny), sk(cx-dx-nx, cy-dy-ny)}
		}
		ksTxtA(c, mn, x0+2*r+gx, base+U(1.2), jpColor{1, 1, 1}, 0.35) // vệt sáng dưới chữ
		for _, pb := range []kpPoly{bar(r, r), bar(r, -r)} {
			ksPolyFill(c, pb, func(float64, float64) jpColor { return ink })
		}
		ksTxtA(c, mn, x0+2*r+gx, base, ink, 1)
	} else {
		deep := ksHex("2b0a3d") // 13/12 02:40: bỏ vương miện (chủ server yêu cầu) — 2 dòng chữ to, căn giữa khối
		m1 := ksT("HUYỀN", U(27), 700, 0.80, 0.2)
		m2 := ksT("THOẠI", U(27), 700, 0.80, 0.2)
		cx := X(bw/2 - 6)
		b1 := Y(ksCH/2) - U(3)
		b2 := b1 + m1.cap + U(10)
		ksTxtA(c, m1, cx-m1.adv/2+U(3), b1, deep, 1)
		ksTxtA(c, m2, cx-m2.adv/2-U(3), b2, deep, 1)
	}

	// 4) chữ — 13/12 02:39: chủ server muốn chữ to nhất có thể, bỏ tên loài + người bị hạ:
	//    dòng 1 nhãn "CHUỖI HẠ GỤC" (+ tag bang) · dòng 2 tên người chơi thật to
	tx := X(bw + 3)
	right := X(ksCW) - U(7)
	lbl := "CHUỖI HẠ GỤC"
	if leg {
		lbl = itoa(sp.N) + " MẠNG LIÊN TIẾP"
	}
	// z195: khung dài thêm 1/3 → nhãn bớt giãn chữ (dễ đọc), tên to hơn, tên dài không còn bị thu nhỏ
	lw := ksSpaced(c, lbl, U(16), 700, 0.88, 0.2, tx, Y(22), acc, 1, U(0.9))
	if sp.Tag != "" && tx+lw+U(10)+U(40) < right {
		kbChip(c, sp.Tag, sp.TagC, tx+lw+U(10), Y(22)-U(5.5), U(14))
	}
	nm, _ := jpFit(strings.TrimSpace(sp.Name), "sans", U(35), right-tx, 0.5, 700)
	xsTxt(c, nm, tx, Y(59), jpColor{1, 1, 1})
	// 5) vạch chấm màu chuỗi ở đáy
	ty0, ty1 := Y(ksCH-9), Y(ksCH-6.5)
	for x := tx; x < right; x += U(15) {
		xsRect(c, x, ty0, math.Min(x+U(11), right), ty1, acc, 0.85)
	}
	out := make([]byte, w*h*4)
	xsToBGRA(c, out)
	return out
}
