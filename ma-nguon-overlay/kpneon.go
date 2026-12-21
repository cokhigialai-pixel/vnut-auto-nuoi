package main

// 12/12 tối: popup HẠ GỤC kiểu "Neon" (mẫu 7 chủ server chọn) — 2 khung hình bình hành: trái viền xanh neon (người hạ),
// phải viền đỏ neon (người bị hạ), ảnh đại diện Steam 2 bên (ảnh người bị hạ chuyển xám), nhãn trắng "ĐÃ HẠ" giữa mép trên.
// Vẽ hẳn bằng code (không dùng ảnh khung rừng), góc vuông. Không có ảnh đại diện → dùng hình loài, không có nữa → chữ cái đầu tên.

import (
	"image"
	"math"
	"strings"
	"unicode"
)

// khung vẽ theo đơn vị của mẫu: 924 × 160 (2 khung bình hành 900 × 124 + lề cho quầng sáng + nhãn trên)
const kpNW, kpNH = 924.0, 160.0

type kpNeonSide struct {
	neon, name, sub, fill jpColor
}

var kpNeonSides = map[string]kpNeonSide{
	"cyan":   {jpColor{0.224, 0.902, 1}, jpColor{0.79, 0.97, 1}, jpColor{0.56, 0.88, 0.94}, jpColor{0.016, 0.055, 0.078}},
	"red":    {jpColor{1, 0.239, 0.431}, jpColor{1, 0.816, 0.863}, jpColor{1, 0.66, 0.75}, jpColor{0.086, 0.016, 0.039}},
	"purple": {jpColor{0.80, 0.52, 1}, jpColor{0.93, 0.86, 1}, jpColor{0.80, 0.66, 1}, jpColor{0.06, 0.02, 0.09}},
	"green":  {jpColor{0.36, 1, 0.45}, jpColor{0.82, 1, 0.85}, jpColor{0.60, 0.90, 0.66}, jpColor{0.02, 0.075, 0.035}},
}

type kpPoly [][2]float64

// khoảng cách có dấu tới đa giác lồi (âm = bên trong); đỉnh xếp theo chiều kim đồng hồ trên màn hình (trục y hướng xuống)
func (p kpPoly) sd(x, y float64) float64 {
	d := -math.MaxFloat64
	for i := range p {
		ax, ay := p[i][0], p[i][1]
		bx, by := p[(i+1)%len(p)][0], p[(i+1)%len(p)][1]
		ex, ey := bx-ax, by-ay
		l := math.Hypot(ex, ey)
		if l == 0 {
			continue
		}
		if v := ((x-ax)*ey - (y-ay)*ex) / l; v > d {
			d = v
		}
	}
	return d
}

func (b *jpBase) killNeon(c *jpCanvas, sp jpSpec) {
	u := float64(b.w) / kpNW
	U := func(v float64) float64 { return v * u }
	sk, ok := kpNeonSides[sp.KSide]
	if !ok {
		sk = kpNeonSides["cyan"]
	}
	sv, ok := kpNeonSides[sp.VSide]
	if !ok {
		sv = kpNeonSides["red"]
	}
	y0, y1 := U(24), U(148)
	L := kpPoly{{U(12), y0}, {U(475), y0}, {U(435), y1}, {U(12), y1}}
	R := kpPoly{{U(489), y0}, {U(912), y0}, {U(912), y1}, {U(449), y1}}
	t := math.Max(1.2, U(2.2)) // độ dày viền neon
	sides := []struct {
		p kpPoly
		s kpNeonSide
	}{{L, sk}, {R, sv}}
	// 1) quầng sáng ngoài
	for y := 0; y < c.h; y++ {
		for x := 0; x < c.w; x++ {
			for _, sd := range sides {
				if d := sd.p.sd(float64(x)+0.5, float64(y)+0.5); d > 0 {
					c.over(x, y, sd.s.neon, float32(math.Exp(-d/U(8))*0.42))
				}
			}
		}
	}
	// 2) nền tối trong suốt + ánh neon hắt vào trong + viền
	for _, sd := range sides {
		hi := mixc(sd.s.neon, jpColor{1, 1, 1}, 0.25)
		for y := 0; y < c.h; y++ {
			for x := 0; x < c.w; x++ {
				d := sd.p.sd(float64(x)+0.5, float64(y)+0.5)
				if d > t+1 {
					continue
				}
				if cv := cov(d); cv > 0 {
					c.over(x, y, sd.s.fill, cv*0.9)
					c.over(x, y, sd.s.neon, cv*float32(math.Exp(d/U(11))*0.22))
				}
				c.over(x, y, hi, cov(math.Abs(d+t/2)-t/2))
			}
		}
	}
	// 3) ảnh đại diện 2 bên (khung vuông 92, viền neon)
	A := U(92)
	ay := U(24) + (U(124)-A)/2
	kx, vx := U(30), U(912-18-92)
	b.kpAvatar(c, sp.AvK, sp.Img2, sp.KName, kx, ay, A, sk, false, sp.KLeaf)
	b.kpAvatar(c, sp.AvV, sp.Img, sp.VName, vx, ay, A, sv, true, false)
	// 4) tên + loài
	nEm, sEm := U(36), U(19)
	cy := U(24 + 62)
	gap := U(9)
	nameCap, subCap := nEm*0.70, sEm*0.70
	top := cy - (nameCap+gap+subCap)/2
	nb, sb := top+nameCap, top+nameCap+gap+subCap
	lx := kx + A + U(18)
	lAvail := U(475-40*(86-24)/124.0-16) - lx
	rx := vx - U(18)
	rAvail := rx - U(489-40*(86-24)/124.0+16)
	if m, e := jpFit(sp.KName, "sans", nEm, lAvail, 0.55, 700); m.w > 0 {
		c.plainText(m, int(math.Round(lx-m.bx)), int(math.Round(nb-m.by)), sk.name, e, &sk.neon, 0.6)
	}
	// z110: ô tag bang hội (màu của bang) đứng trước dòng loài
	kl, kAv2 := lx, lAvail
	if sp.KTag != "" {
		w := b.kpTagChip(c, sp.KTag, sp.KTagC, lx, sb-subCap/2, sEm, false)
		kl, kAv2 = lx+w+U(8), lAvail-w-U(8)
	}
	if m, e := jpFit(sp.KSub, "sans", sEm, kAv2, 0.7, 600); m.w > 0 {
		c.plainText(m, int(math.Round(kl-m.bx)), int(math.Round(sb-m.by)), sk.sub, e, nil, 0)
	}
	if m, e := jpFit(sp.VName, "sans", nEm, rAvail, 0.55, 700); m.w > 0 {
		c.plainText(m, int(math.Round(rx-m.adv-m.bx)), int(math.Round(nb-m.by)), sv.name, e, &sv.neon, 0.6)
	}
	vr, vAv2 := rx, rAvail
	if sp.VTag != "" {
		w := b.kpTagChip(c, sp.VTag, sp.VTagC, rx, sb-subCap/2, sEm, true)
		vr, vAv2 = rx-w-U(8), rAvail-w-U(8)
	}
	if m, e := jpFit(sp.VSub, "sans", sEm, vAv2, 0.7, 600); m.w > 0 {
		c.plainText(m, int(math.Round(vr-m.adv-m.bx)), int(math.Round(sb-m.by)), sv.sub, e, nil, 0)
	}
	// 5) nhãn trắng giữa mép trên
	if strings.TrimSpace(sp.Tag) != "" {
		m := jpText(sp.Tag, "sans", U(17), 700)
		bw, bh := m.adv+U(30), U(30)
		bx0, by0 := U(462)-bw/2, U(9)
		for y := int(math.Floor(by0)); y < int(math.Ceil(by0+bh)); y++ {
			for x := int(math.Floor(bx0)); x < int(math.Ceil(bx0+bw)); x++ {
				cx := clamp01(float32(math.Min(float64(x)+1-bx0, bx0+bw-float64(x))))
				cy := clamp01(float32(math.Min(float64(y)+1-by0, by0+bh-float64(y))))
				c.over(x, y, jpColor{1, 1, 1}, cx*cy)
			}
		}
		c.plainText(m, int(math.Round(U(462)-m.adv/2-m.bx)), int(math.Round(by0+bh/2+m.cap/2-m.by)), jpColor{0.02, 0.03, 0.04}, U(17), nil, 0)
	}
}

// z110: ô tag bang hội — nền màu bang, chữ tối, góc vuông; cy = tâm dòng chữ; right = canh theo mép phải x. Trả bề rộng ô.
func (b *jpBase) kpTagChip(c *jpCanvas, tag string, col jpColor, x, cy, em float64, right bool) float64 {
	m := jpText(tag, "sans", em*0.84, 800)
	h, w := em*1.18, m.adv+em*0.72
	x0 := x
	if right {
		x0 = x - w
	}
	y0 := cy - h/2
	for y := int(math.Floor(y0)); y < int(math.Ceil(y0+h)); y++ {
		for xx := int(math.Floor(x0)); xx < int(math.Ceil(x0+w)); xx++ {
			ax := clamp01(float32(math.Min(float64(xx)+1-x0, x0+w-float64(xx))))
			ay := clamp01(float32(math.Min(float64(y)+1-y0, y0+h-float64(y))))
			c.over(xx, y, col, ax*ay)
		}
	}
	c.plainText(m, int(math.Round(x0+w/2-m.adv/2-m.bx)), int(math.Round(cy+m.cap/2-m.by)), jpColor{0.05, 0.04, 0.03}, em*0.84, nil, 0)
	return w
}

// ô ảnh đại diện: ảnh Steam (cắt vuông giữa) → hình loài → chữ cái đầu; người bị hạ: ảnh xám, tối đi
func (b *jpBase) kpAvatar(c *jpCanvas, av, ico *image.NRGBA, name string, x0, y0, A float64, s kpNeonSide, dead, leaf bool) {
	// nền ô
	for y := int(math.Floor(y0)); y < int(math.Ceil(y0+A)); y++ {
		for x := int(math.Floor(x0)); x < int(math.Ceil(x0+A)); x++ {
			c.over(x, y, mixc(s.fill, jpColor{0, 0, 0}, 0.3), 1)
		}
	}
	switch {
	case leaf:
		b.icon(c, x0+A/2, y0+A/2, A*0.32, "leaf", s.neon)
	case av != nil:
		kpSquare(c, av, x0, y0, A, dead)
	case ico != nil:
		b.iconAt(c, ico, x0+A/2, y0+A/2, A*0.86, A*0.70, false)
		if dead {
			kpDim(c, x0, y0, A)
		}
	default:
		r := []rune(strings.TrimSpace(name))
		if len(r) > 0 {
			l := string(unicode.ToUpper(r[0]))
			m := jpText(l, "sans", A*0.56, 700)
			c.plainText(m, int(math.Round(x0+A/2-m.adv/2-m.bx)), int(math.Round(y0+A/2+m.cap/2-m.by)), s.name, A*0.56, &s.neon, 0.5)
		}
	}
	// viền neon quanh ô
	t := math.Max(1, A*2/92)
	for y := int(math.Floor(y0 - t)); y < int(math.Ceil(y0+A+t)); y++ {
		for x := int(math.Floor(x0 - t)); x < int(math.Ceil(x0+A+t)); x++ {
			d := sdRRect(float64(x)+0.5, float64(y)+0.5, x0+A/2, y0+A/2, A/2, A/2, 0)
			c.over(x, y, s.neon, cov(math.Abs(d)-t/2))
		}
	}
}

// dán ảnh vuông (cắt giữa cho vuông, thu phóng vừa ô)
func kpSquare(c *jpCanvas, img *image.NRGBA, x0, y0, A float64, gray bool) {
	iw, ih := img.Rect.Dx(), img.Rect.Dy()
	n := iw
	if ih < n {
		n = ih
	}
	if n <= 0 {
		return
	}
	ox, oy := (iw-n)/2, (ih-n)/2
	src := make([]float32, n*n*4)
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			p := img.Pix[(oy+y)*img.Stride+(ox+x)*4:]
			a := float32(p[3]) / 255
			r, g, bb := float32(p[0])/255, float32(p[1])/255, float32(p[2])/255
			if gray {
				l := (0.30*r + 0.59*g + 0.11*bb) * 0.72
				r, g, bb = l, l, l
			}
			i := (y*n + x) * 4
			src[i], src[i+1], src[i+2], src[i+3] = r*a, g*a, bb*a, a
		}
	}
	S := int(math.Max(1, math.Round(A)))
	d := jpResample(src, n, n, S, S)
	bx, by := int(math.Round(x0)), int(math.Round(y0))
	for y := 0; y < S; y++ {
		for x := 0; x < S; x++ {
			i := (y*S + x) * 4
			a := d[i+3]
			X, Y := bx+x, by+y
			if a <= 0 || X < 0 || Y < 0 || X >= c.w || Y >= c.h {
				continue
			}
			o := (Y*c.w + X) * 4
			k := 1 - a
			c.p[o] = d[i] + c.p[o]*k
			c.p[o+1] = d[i+1] + c.p[o+1]*k
			c.p[o+2] = d[i+2] + c.p[o+2]*k
			c.p[o+3] = a + c.p[o+3]*k
		}
	}
}

// làm xám + tối phần đã vẽ trong ô (hình loài của người bị hạ)
func kpDim(c *jpCanvas, x0, y0, A float64) {
	for y := int(math.Floor(y0)); y < int(math.Ceil(y0+A)); y++ {
		for x := int(math.Floor(x0)); x < int(math.Ceil(x0+A)); x++ {
			if x < 0 || y < 0 || x >= c.w || y >= c.h {
				continue
			}
			p := c.p[(y*c.w+x)*4:]
			l := (0.30*p[0] + 0.59*p[1] + 0.11*p[2]) * 0.72
			p[0], p[1], p[2] = l, l, l
		}
	}
}
