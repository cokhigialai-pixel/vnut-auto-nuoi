package main

// 7.9.26: khung đổi sang kiểu bảng TAB trong game (đen, viền xanh ngọc, góc vuông). Trước đó: khung kiểu "rừng nguyên sinh" (7.6.6: ảnh khung mới của Zeroth): khung gỗ chạm vàng phủ rêu, sọ khủng long
// góc trái, T-rex + thác nước giữa, ô bát giác có vòng tròn bên phải; ô nhãn, thanh thời gian, vòng tròn có sẵn trong ảnh —
// code chỉ vẽ chữ, màu nhãn, phần sáng của thanh thời gian và vòng đếm lên đúng các ô đó.
// Phần này chỉ dùng thư viện chuẩn của Go (không gọi Win32): chữ lấy qua jpTextFn (Windows: GDI).
// Dùng chung cho popup thông báo dưới đáy màn hình game và popup HẠ GỤC trên đỉnh màn hình.

import (
	"bytes"
	_ "embed"
	"image"
	"image/jpeg"
	"image/png"
	"math"
	"strconv"
	"strings"
	"sync"
)

//go:embed jpop_art.jpg
var jpArtJPG []byte

//go:embed jpop_alpha.png
var jpArtAlphaPNG []byte

// 7.9.30: khung không có ô vuông bên phải (popup hạ gục)
//
//go:embed jpop_art_nb.jpg
var jpArtNBJPG []byte

//go:embed jpop_alpha_nb.png
var jpArtNBAlphaPNG []byte

// vùng cắt trong ảnh khung gốc (2172×724, gồm cả lá dương xỉ thò ra ngoài khung); mọi toạ độ bố cục tính theo ảnh gốc
// jpPopW: chiều ngang popup ở 100% DPI (7.0.9: 640 → 500 cho gọn)
const jpPopW = 554.0 // 7.9.40: hẹp lại (cùng tỉ lệ chữ)

const (
	jpOX, jpOY = 8.0, 168.0 // 7.9.39: thấp lại
	jpCW, jpCH = 2400.0, 390.0
	jpCHnb     = 330.0 // 7.9.31: killfeed không có thanh thời gian → thấp hơn
)

// các ô có sẵn trong ảnh khung (toạ độ ảnh gốc, đo trên ảnh)
const (
	jpTitleX, jpTitleR, jpTitleMid = 71.5, 1836.0, 268.0 // tiêu đề: sau sọ + dương xỉ → trước mõm T-rex; giữa dải đá tối phía trên ô nhãn
	jpSlotCX, jpSlotCY             = 252.5, 409.5        // lòng ô nhãn viền vàng (bo tròn 2 đầu)
	jpSlotHW, jpSlotHH             = 181.0, 39.5
	jpMsgX, jpMsgR                 = 476.0, 1836.0 // nội dung: bên phải ô nhãn → trước cổ T-rex
	jpBarX0, jpBarX1               = 71.5, 1836.0  // lòng thanh thời gian (đen, viền vàng)
	jpBarY0, jpBarY1               = 487.0, 516.5
	jpRingX, jpRingY, jpRingR      = 2090.0, 360.0, 102.3 // vòng tròn vàng mảnh trong ô bát giác
)

// mặt nạ chữ (độ phủ 0..1) + vị trí dòng chữ trong mặt nạ
type jpMask struct {
	w, h int
	a    []float32
	bx   float64 // mép trái dòng chữ
	by   float64 // đường chân chữ
	adv  float64 // độ rộng dòng chữ
	cap  float64 // chiều cao chữ hoa
}

// jpTextFn(chữ, kiểu: "serif" | "sans", cỡ chữ em (px), độ đậm) — Windows: vẽ bằng GDI (jpop_win.go)
var jpTextFn func(s, face string, em float64, weight int) *jpMask

type jpSpec struct {
	Title  string // tiêu đề vàng (in hoa)
	Pill   string // chữ trong nhãn phát sáng
	Kind   string // ok | bad | warn | info | tk — màu neon
	Icon   string // v (dấu tích) | x | ! | i | leaf
	Msg    string // nội dung
	Label  string // chữ dưới ô đếm ("TỰ ẨN", "ĐỨNG YÊN", "88%"...)
	Img    *image.NRGBA
	ImgID  string
	TitleK float64      // cỡ chữ tiêu đề (0 = mặc định 1)
	BigK   float64      // cỡ chữ trong vòng tròn (0 = mặc định 1)
	Msg2   string       // có dòng 2: Msg là dòng chính (to, sáng), Msg2 dòng phụ nhỏ bên dưới
	NoBox  bool         // 7.9.30: bỏ ô vuông bên phải (popup hạ gục)
	Bare   bool         // z197: khung TỰ NUÔI — bỏ viền ngoài + nền mờ phía sau (chủ server yêu cầu 14/12)
	Img2   *image.NRGBA // 7.9.45: killfeed — hình loài người hạ (Img = người bị hạ)
	Tint   string       // 7.9.153: "red" = cả popup chuyển tông đỏ (khoá combat)
	// 12/12 tối: popup hạ gục kiểu Neon (kpneon.go)
	Neon         bool
	KName, VName string // tên người hạ / người bị hạ
	KSub, VSub   string // dòng loài + % hai bên
	Tag          string // nhãn trắng giữa mép trên ("ĐÃ HẠ")
	KSide, VSide string // màu neon: cyan | red | purple | green
	AvK, AvV     *image.NRGBA // ảnh đại diện Steam
	KLeaf        bool // chết do môi trường: ô bên trái vẽ chiếc lá
	KTag, VTag   string  // z110: tag bang hội 2 bên (rỗng = không có bang)
	KTagC, VTagC jpColor // màu bang
}

func (s jpSpec) key() string {
	return s.Title + "\x00" + s.Pill + "\x00" + s.Kind + "\x00" + s.Icon + "\x00" + s.Msg + "\x00" + s.Label + "\x00" + s.ImgID + "\x00" + strconv.FormatFloat(s.TitleK, 'g', -1, 64) + "\x00" + strconv.FormatFloat(s.BigK, 'g', -1, 64) + "\x00" + s.Msg2 + "\x00" + strconv.FormatBool(s.NoBox) + "\x00" + s.Tint + "\x00" + strconv.FormatBool(s.Bare)
}

type jpDyn struct {
	Big     string  // số giây / đồng hồ trong ô ("1s", "00:08", "✓"); rỗng = không vẽ
	BigKind string  // "" vàng | warn | ok
	Bar     float64 // 0..1 phần thanh thời gian còn lại; < 0 = không vẽ phần sáng
	Ring    float64 // 0..1 phần vòng sáng
}

type jpColor [3]float32

var jpKinds = map[string][3]jpColor{ // neon · nền nhãn · chữ nhãn
	"ok":   {{0.36, 1, 0.24}, {0.02, 0.14, 0.035}, {0.82, 1, 0.78}},
	"bad":  {{1, 0.30, 0.22}, {0.18, 0.03, 0.02}, {1, 0.82, 0.77}},
	"warn": {{1, 0.62, 0.16}, {0.18, 0.09, 0.02}, {1, 0.88, 0.70}},
	"info": {{0.56, 0.93, 0.96}, {0.02, 0.10, 0.12}, {0.80, 0.97, 0.98}},
	"tk":   {{0.80, 0.52, 1}, {0.12, 0.05, 0.18}, {0.93, 0.86, 1}},
}

/* ---------- ảnh khung ---------- */

type jpArtT struct {
	once sync.Once
	w, h int
	p    []float32 // RGBA nhân trước alpha
}

var jpArt, jpArtNB jpArtT

func (A *jpArtT) load(src, alpha []byte) {
	A.once.Do(func() {
		img, err := jpeg.Decode(bytes.NewReader(src))
		if err != nil {
			return
		}
		am, err := png.Decode(bytes.NewReader(alpha))
		if err != nil {
			return
		}
		b := img.Bounds()
		w, h := b.Dx(), b.Dy()
		p := make([]float32, w*h*4)
		ga, _ := am.(*image.Gray)
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				r, g, bb, _ := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
				a := float32(1)
				if ga != nil {
					a = float32(ga.Pix[y*ga.Stride+x]) / 255
				}
				i := (y*w + x) * 4
				p[i] = float32(r) / 65535 * a
				p[i+1] = float32(g) / 65535 * a
				p[i+2] = float32(bb) / 65535 * a
				p[i+3] = a
			}
		}
		A.w, A.h, A.p = w, h, p
	})
}

func jpLoadArt() { jpArt.load(jpArtJPG, jpArtAlphaPNG) }

// z197 (14/12, chủ server: "bỏ cái khung viền bên ngoài và hiệu ứng nền phía sau"): ảnh khung cho khung TỰ NUÔI — tách từ ảnh khung
// gốc: bỏ viền ngoài (13 điểm ảnh sát mép) + bỏ lớp nền tối mờ (độ phủ ~50%); giữ vạch ngăn, ô nhãn, rãnh thanh thời gian
// (tách đúng phần đã trộn lên nền ở mép các nét).
var jpArtBare jpArtT

func jpLoadArtBare() {
	jpLoadArt()
	jpArtBare.once.Do(func() {
		if jpArt.p == nil {
			return
		}
		w, h := jpArt.w, jpArt.h
		p := make([]float32, len(jpArt.p))
		const ab, edge = float32(127.0 / 255), 13
		cb := [3]float32{3.0 / 255, 14.0 / 255, 16.0 / 255} // màu lớp nền tối
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				i := (y*w + x) * 4
				if x < edge || y < edge || x >= w-edge || y >= h-edge {
					continue // viền ngoài → trong suốt
				}
				a := jpArt.p[i+3]
				e := (a - ab) / (1 - ab) // phần nét nằm trên lớp nền
				if e <= 0.004 {
					continue
				}
				if e > 1 {
					e = 1
				}
				for k := 0; k < 3; k++ {
					v := jpArt.p[i+k] - cb[k]*ab*(1-e)
					if v < 0 {
						v = 0
					}
					if v > e {
						v = e
					}
					p[i+k] = v
				}
				p[i+3] = e
			}
		}
		jpArtBare.w, jpArtBare.h, jpArtBare.p = w, h, p
	})
}

// đổi cỡ ảnh RGBA (lọc tam giác — thu nhỏ mượt, phóng to song tuyến)
type jpWt struct {
	i0 int
	w  []float32
}

func jpWeights(sn, dn int) []jpWt {
	sc := float64(sn) / float64(dn)
	r := math.Max(1, sc)
	out := make([]jpWt, dn)
	for d := 0; d < dn; d++ {
		c := (float64(d)+0.5)*sc - 0.5
		lo, hi := int(math.Floor(c-r))+1, int(math.Ceil(c+r))-1
		if lo < 0 {
			lo = 0
		}
		if hi > sn-1 {
			hi = sn - 1
		}
		var ws []float32
		sum := float32(0)
		for i := lo; i <= hi; i++ {
			t := float32(1 - math.Abs(float64(i)-c)/r)
			if t < 0 {
				t = 0
			}
			ws = append(ws, t)
			sum += t
		}
		if sum == 0 {
			ws, lo, sum = []float32{1}, int(math.Max(0, math.Min(float64(sn-1), math.Round(c)))), 1
		}
		for i := range ws {
			ws[i] /= sum
		}
		out[d] = jpWt{lo, ws}
	}
	return out
}

func jpResample(src []float32, sw, sh, dw, dh int) []float32 {
	wx, wy := jpWeights(sw, dw), jpWeights(sh, dh)
	tmp := make([]float32, dw*sh*4)
	for y := 0; y < sh; y++ {
		row := src[y*sw*4:]
		for x := 0; x < dw; x++ {
			var r, g, b, a float32
			k := wx[x]
			for j, t := range k.w {
				s := row[(k.i0+j)*4:]
				r += s[0] * t
				g += s[1] * t
				b += s[2] * t
				a += s[3] * t
			}
			o := (y*dw + x) * 4
			tmp[o], tmp[o+1], tmp[o+2], tmp[o+3] = r, g, b, a
		}
	}
	out := make([]float32, dw*dh*4)
	for y := 0; y < dh; y++ {
		k := wy[y]
		for x := 0; x < dw; x++ {
			var r, g, b, a float32
			for j, t := range k.w {
				s := tmp[((k.i0+j)*dw+x)*4:]
				r += s[0] * t
				g += s[1] * t
				b += s[2] * t
				a += s[3] * t
			}
			o := (y*dw + x) * 4
			out[o], out[o+1], out[o+2], out[o+3] = r, g, b, a
		}
	}
	return out
}

/* ---------- vẽ ---------- */

type jpCanvas struct {
	w, h int
	p    []float32
}

func clamp01(v float32) float32 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// phủ màu (src-over) với độ phủ a
func (c *jpCanvas) over(x, y int, col jpColor, a float32) {
	if a <= 0 || x < 0 || y < 0 || x >= c.w || y >= c.h {
		return
	}
	if a > 1 {
		a = 1
	}
	i := (y*c.w + x) * 4
	k := 1 - a
	c.p[i] = col[0]*a + c.p[i]*k
	c.p[i+1] = col[1]*a + c.p[i+1]*k
	c.p[i+2] = col[2]*a + c.p[i+2]*k
	c.p[i+3] = a + c.p[i+3]*k
}

// cộng ánh sáng (phát sáng) — chỉ làm sáng phần đã có hình
func (c *jpCanvas) glow(x, y int, col jpColor, a float32) {
	if a <= 0 || x < 0 || y < 0 || x >= c.w || y >= c.h {
		return
	}
	i := (y*c.w + x) * 4
	pa := c.p[i+3]
	c.p[i] = minf(pa, c.p[i]+col[0]*a*pa)
	c.p[i+1] = minf(pa, c.p[i+1]+col[1]*a*pa)
	c.p[i+2] = minf(pa, c.p[i+2]+col[2]*a*pa)
}

// làm tối (bóng đổ)
func (c *jpCanvas) shade(x, y int, a float32) {
	if a <= 0 || x < 0 || y < 0 || x >= c.w || y >= c.h {
		return
	}
	i := (y*c.w + x) * 4
	k := 1 - clamp01(a)
	c.p[i] *= k
	c.p[i+1] *= k
	c.p[i+2] *= k
}

func maxf(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}

func minf(a, b float32) float32 {
	if a < b {
		return a
	}
	return b
}

func mixc(a, b jpColor, t float32) jpColor {
	return jpColor{a[0] + (b[0]-a[0])*t, a[1] + (b[1]-a[1])*t, a[2] + (b[2]-a[2])*t}
}

func scalec(a jpColor, k float32) jpColor { return jpColor{a[0] * k, a[1] * k, a[2] * k} }

// khoảng cách có dấu tới hình chữ nhật bo góc (tâm cx, cy; nửa rộng/cao hw, hh; bán kính r)
func sdRRect(px, py, cx, cy, hw, hh, r float64) float64 {
	qx := math.Abs(px-cx) - hw + r
	qy := math.Abs(py-cy) - hh + r
	ox, oy := math.Max(qx, 0), math.Max(qy, 0)
	return math.Hypot(ox, oy) + math.Min(math.Max(qx, qy), 0) - r
}

func sdSeg(px, py, ax, ay, bx, by float64) float64 {
	vx, vy, wx, wy := bx-ax, by-ay, px-ax, py-ay
	t := (wx*vx + wy*vy) / (vx*vx + vy*vy)
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	return math.Hypot(wx-vx*t, wy-vy*t)
}

func cov(d float64) float32 { return clamp01(float32(0.5 - d)) }

// làm mờ mặt nạ (3 lần lọc hộp ≈ Gauss), có viền đệm pad
func jpBlur(a []float32, w, h int, r int) []float32 {
	if r < 1 {
		out := make([]float32, len(a))
		copy(out, a)
		return out
	}
	cur := make([]float32, len(a))
	copy(cur, a)
	tmp := make([]float32, len(a))
	n := float32(2*r + 1)
	for pass := 0; pass < 3; pass++ {
		for y := 0; y < h; y++ {
			row := cur[y*w : y*w+w]
			var s float32
			for x := -r; x <= r; x++ {
				if x >= 0 && x < w {
					s += row[x]
				}
			}
			for x := 0; x < w; x++ {
				tmp[y*w+x] = s / n
				if x-r >= 0 {
					s -= row[x-r]
				}
				if x+r+1 < w {
					s += row[x+r+1]
				}
			}
		}
		for x := 0; x < w; x++ {
			var s float32
			for y := -r; y <= r; y++ {
				if y >= 0 && y < h {
					s += tmp[y*w+x]
				}
			}
			for y := 0; y < h; y++ {
				cur[y*w+x] = s / n
				if y-r >= 0 {
					s -= tmp[(y-r)*w+x]
				}
				if y+r+1 < h {
					s += tmp[(y+r+1)*w+x]
				}
			}
		}
	}
	return cur
}

// mặt nạ có đệm thêm viền (để làm mờ / phát sáng không bị cắt)
func jpPad(m *jpMask, pad int) (a []float32, w, h int) {
	w, h = m.w+2*pad, m.h+2*pad
	a = make([]float32, w*h)
	for y := 0; y < m.h; y++ {
		copy(a[(y+pad)*w+pad:], m.a[y*m.w:(y+1)*m.w])
	}
	return
}

// vẽ chữ vàng ánh kim (bóng đổ, viền tối, phát sáng ấm, dải màu vàng theo chiều cao chữ, ánh sáng mép trên)
func (c *jpCanvas) goldText(m *jpMask, ox, oy int, em float64, tone string) {
	if m == nil || m.w == 0 {
		return
	}
	pad := int(math.Ceil(em*0.35)) + 2
	a, w, h := jpPad(m, pad)
	gl := jpBlur(a, w, h, int(math.Max(1, em*0.12)))
	sh := jpBlur(a, w, h, int(math.Max(1, em*0.035)))
	ol := jpBlur(a, w, h, int(math.Max(1, em*0.025)))
	dy := int(math.Max(1, math.Round(em*0.055)))
	hd := int(math.Max(1, math.Round(em*0.03)))
	base := float64(oy) + m.by
	capTop := base - m.cap
	stops := []struct {
		t float64
		c jpColor
	}{{-0.45, jpColor{0.92, 1, 1}}, {0, jpColor{0.86, 0.99, 1}}, {0.45, jpColor{0.62, 0.94, 0.97}}, {1.0, jpColor{0.44, 0.84, 0.90}}, {1.4, jpColor{0.40, 0.78, 0.84}}}
	glowC := jpColor{0.4, 0.9, 0.96}
	if tone == "warn" {
		stops[1].c, stops[2].c, stops[3].c, stops[4].c = jpColor{1, 0.93, 0.78}, jpColor{1, 0.74, 0.36}, jpColor{0.95, 0.56, 0.18}, jpColor{0.85, 0.48, 0.14}
		glowC = jpColor{1, 0.6, 0.2}
	} else if tone == "ok" {
		stops = stops[:0]
		stops = append(stops, struct {
			t float64
			c jpColor
		}{-0.5, jpColor{0.90, 1, 0.86}}, struct {
			t float64
			c jpColor
		}{0.4, jpColor{0.52, 1, 0.40}}, struct {
			t float64
			c jpColor
		}{1.4, jpColor{0.18, 0.62, 0.12}})
		glowC = jpColor{0.3, 1, 0.2}
	}
	grad := func(t float64) jpColor {
		if t <= stops[0].t {
			return stops[0].c
		}
		for i := 1; i < len(stops); i++ {
			if t <= stops[i].t {
				k := (t - stops[i-1].t) / (stops[i].t - stops[i-1].t)
				return mixc(stops[i-1].c, stops[i].c, float32(k))
			}
		}
		return stops[len(stops)-1].c
	}
	x0, y0 := ox-pad, oy-pad
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := y*w + x
			cx, cy := x0+x, y0+y
			// bóng đổ (lệch xuống)
			if y-dy >= 0 {
				if s := sh[(y-dy)*w+x]; s > 0 {
					c.shade(cx, cy, s*0.85)
				}
			}
			if g := gl[i]; g > 0 {
				c.glow(cx, cy, glowC, g*0.26)
			}
			if o := ol[i]; o > 0 {
				c.over(cx, cy, jpColor{0.01, 0.05, 0.06}, clamp01(o*2.4)*0.9)
			}
			if v := a[i]; v > 0 {
				t := (float64(cy) + 0.5 - capTop) / math.Max(1, m.cap)
				col := grad(t)
				// mép trên sáng, mép dưới tối (nổi khối)
				if y-hd >= 0 {
					up := a[(y-hd)*w+x]
					col = mixc(col, jpColor{1, 1, 1}, clamp01(v-up)*0.35)
				}
				if y+hd < h {
					dn := a[(y+hd)*w+x]
					col = scalec(col, 1-clamp01(v-dn)*0.35)
				}
				c.over(cx, cy, col, v)
			}
		}
	}
}

// vẽ chữ một màu (kèm bóng mờ, tuỳ chọn phát sáng)
func (c *jpCanvas) plainText(m *jpMask, ox, oy int, col jpColor, em float64, glowCol *jpColor, glowK float32) {
	if m == nil || m.w == 0 {
		return
	}
	pad := int(math.Ceil(em*0.45)) + 2
	a, w, h := jpPad(m, pad)
	sh := jpBlur(a, w, h, int(math.Max(1, em*0.06)))
	var gl []float32
	if glowCol != nil {
		gl = jpBlur(a, w, h, int(math.Max(1, em*0.16)))
	}
	dy := int(math.Max(1, math.Round(em*0.06)))
	x0, y0 := ox-pad, oy-pad
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := y*w + x
			cx, cy := x0+x, y0+y
			if y-dy >= 0 {
				if s := sh[(y-dy)*w+x]; s > 0 {
					c.shade(cx, cy, s*0.8)
				}
			}
			if gl != nil && gl[i] > 0 {
				c.glow(cx, cy, *glowCol, gl[i]*glowK)
			}
			if v := a[i]; v > 0 {
				c.over(cx, cy, col, v)
			}
		}
	}
}

/* ---------- bố cục ---------- */

type jpBase struct {
	bare  bool // z197: khung TỰ NUÔI — không viền ngoài, không nền, không ô đếm giờ bên phải
	post []func(c *jpCanvas) // 8/12: vẽ sau khi đổi tông màu (chữ đỏ "đừng bấm lại" giữ nguyên màu đỏ)
	key    string
	tint   int  // 7.9.153: 1 = popup tông đỏ · 8/12: 2 = tông vàng cam (đang chờ cất kho / lấy ra)
	w, h   int
	s      float64
	base   []float32
	work   []float32
	neon   jpColor
	lab    *jpMask
	hasLab bool // có chữ dưới số đếm → số + hình loài dời lên, chữ nằm phần dưới vòng tròn
	bigK   float64
	labX   int
	labY   int
	labEm  float64
	bigs   map[string]*jpMask
	hasImg bool
	noBox  bool
	right  float64 // mép phải tiêu đề / nội dung / thanh thời gian (toạ độ ảnh gốc)
}

func (b *jpBase) px(ax float64) float64 { return (ax - jpOX) * b.s }
func (b *jpBase) py(ay float64) float64 { return (ay - jpOY) * b.s }
func (b *jpBase) ps(v float64) float64  { return v * b.s }

// z192: nhớ sẵn chữ đã dựng (mặt nạ chỉ đọc) — popup xổ số vẽ lại ~50 khung / giây, không dựng lại chữ bằng GDI mỗi khung
var jpTextC = struct {
	sync.Mutex
	m map[string]*jpMask
}{m: map[string]*jpMask{}}

func jpText(s, face string, em float64, weight int) *jpMask {
	s = T(s) // 20/12: tiếng Anh — dịch trước khi tra bộ nhớ chữ đã vẽ (đổi ngôn ngữ giữa chừng không còn hiện chữ cũ)
	if jpTextFn == nil || strings.TrimSpace(s) == "" {
		return &jpMask{}
	}
	key := face + "|" + strconv.FormatFloat(em, 'f', 3, 64) + "|" + strconv.Itoa(weight) + "|" + s
	jpTextC.Lock()
	if m, ok := jpTextC.m[key]; ok {
		jpTextC.Unlock()
		return m
	}
	jpTextC.Unlock()
	m := jpTextFn(s, face, em, weight)
	if m == nil {
		return &jpMask{}
	}
	jpTextC.Lock()
	if len(jpTextC.m) > 600 {
		jpTextC.m = map[string]*jpMask{}
	}
	jpTextC.m[key] = m
	jpTextC.Unlock()
	return m
}

// chữ vừa khung: thu nhỏ tới minK; vẫn dài thì cắt bớt và thêm "…"
func jpFit(s, face string, em, avail, minK float64, weight int) (*jpMask, float64) {
	m := jpText(s, face, em, weight)
	if m.adv <= avail || m.adv == 0 {
		return m, em
	}
	e := math.Max(em*minK, em*avail/m.adv*0.98)
	m = jpText(s, face, e, weight)
	for i := 0; i < 4 && m.adv > avail && e*0.94 >= em*minK; i++ { // chữ nhỏ không co đúng tỉ lệ → thu thêm vài bước
		e *= 0.94
		m = jpText(s, face, e, weight)
	}
	if m.adv <= avail {
		return m, e
	}
	r := []rune(s)
	lo, hi := 1, len(r)
	best := jpText("…", face, e, weight)
	for lo <= hi {
		mid := (lo + hi) / 2
		t := strings.TrimRight(string(r[:mid]), " ·,—-") + "…"
		mm := jpText(t, face, e, weight)
		if mm.adv <= avail {
			best, lo = mm, mid+1
		} else {
			hi = mid - 1
		}
	}
	return best, e
}

func jpBuild(sp jpSpec, w, h int) *jpBase {
	jpLoadArt()
	b := &jpBase{w: w, h: h, s: float64(w) / jpCW, bigs: map[string]*jpMask{}, noBox: sp.NoBox, right: jpTitleR, tint: map[string]int{"red": 1, "amber": 2}[sp.Tint]}
	if sp.Neon { // 12/12 tối: popup hạ gục kiểu Neon — vẽ hẳn bằng code trên nền trong suốt
		b.noBox, b.s = true, float64(w)/kpNW
		b.base = make([]float32, w*h*4)
		b.killNeon(&jpCanvas{w, h, b.base}, sp)
		b.work = make([]float32, len(b.base))
		return b
	}
	art := &jpArt
	b.bare = sp.Bare && !sp.NoBox && !sp.Neon
	if sp.Bare && !sp.NoBox {
		jpLoadArtBare()
		if jpArtBare.p != nil {
			art = &jpArtBare
		}
	}
	if sp.NoBox {
		jpArtNB.load(jpArtNBJPG, jpArtNBAlphaPNG)
		art, b.right = &jpArtNB, 2280
		sp.Label = ""
	}
	kc, ok := jpKinds[sp.Kind]
	if !ok {
		kc = jpKinds["info"]
	}
	b.neon = kc[0]
	b.hasLab = strings.TrimSpace(sp.Label) != ""
	b.bigK = 1
	if sp.BigK > 0 {
		b.bigK = sp.BigK
	}
	if art.p != nil {
		b.base = jpResample(art.p, art.w, art.h, w, h)
	} else {
		b.base = make([]float32, w*h*4)
	}
	c := &jpCanvas{w, h, b.base}
	if sp.NoBox { // 7.9.32: killfeed — bố cục riêng 2 dòng
		b.killLayout(c, sp, kc)
		b.work = make([]float32, len(b.base))
		return b
	}

	// tiêu đề vàng: dải đá tối phía trên ô nhãn, căn giữa dải theo chiều dọc
	tEm := b.ps(136)
	if sp.TitleK > 0 {
		tEm *= sp.TitleK
	}
	tm, tEm := jpFit(sp.Title, "sans", tEm, b.ps(b.right-jpTitleX), 0.6, 700)
	c.goldText(tm, int(math.Round(b.px(jpTitleX)-tm.bx)), int(math.Round(b.py(jpTitleMid)+tm.cap/2-tm.by)), tEm, "")

	// ô nhãn viền vàng: phủ màu theo loại thông báo, biểu tượng + chữ căn giữa ô
	b.slot(c, kc)
	scx, scy := b.px(jpSlotCX), b.py(jpSlotCY)
	R, gap := b.ps(24), b.ps(12)
	inner := b.ps(2*jpSlotHW - 2*16) // chừa 2 đầu bo tròn
	pm, pEm := jpFit(sp.Pill, "sans", b.ps(50), inner-2*R-gap, 0.62, 700)
	gw := 2*R + gap + pm.adv
	gx := math.Max(scx-gw/2, scx-b.ps(jpSlotHW)+b.ps(16))
	b.icon(c, gx+R, scy, R, sp.Icon, kc[0])
	c.plainText(pm, int(math.Round(gx+2*R+gap-pm.bx)), int(math.Round(scy+pm.cap/2-pm.by)), kc[2], pEm, &kc[0], 0.55)

	// nội dung bên phải ô nhãn (nền dương xỉ sáng → lót một lớp tối mờ sau chữ cho dễ đọc)
	type line struct {
		m        *jpMask
		em, base float64
		col      jpColor
	}
	var ls []line
	msgX, avail := b.px(jpMsgX), b.ps(b.right-jpMsgX)
	mcol := jpColor{0.80, 0.97, 0.98}
	mEm := b.ps(46 * 1.12)
	// 7/12: "\x01" trong Msg → phần sau tô vàng (vd "· Bấm TAB hỏi Trợ lý AI")
	hiPre, hiTxt, hiRed := "", "", false
	if i := strings.Index(sp.Msg, "\x02"); i >= 0 { // 8/12: "\x02" → phần sau tô ĐỎ (không bị đổi tông)
		hiPre, hiTxt, hiRed = sp.Msg[:i], sp.Msg[i+1:], true
		sp.Msg = hiPre + hiTxt
	} else if i := strings.Index(sp.Msg, "\x01"); i >= 0 {
		hiPre, hiTxt = sp.Msg[:i], sp.Msg[i+1:]
		sp.Msg = hiPre + hiTxt
	}
	if sp.Msg2 != "" { // 2 dòng: chính to + phụ nhỏ, cả khối căn giữa theo ô nhãn
		ma, e1 := jpFit(sp.Msg, "sans", b.ps(56), avail, 0.6, 700)
		mb, e2 := jpFit(sp.Msg2, "sans", b.ps(50), avail, 0.7, 600)
		g := b.ps(15)
		top := scy - (ma.cap+g+mb.cap)/2
		ls = append(ls, line{ma, e1, top + ma.cap, jpColor{0.86, 0.99, 1}}, line{mb, e2, top + ma.cap + g + mb.cap, jpColor{0.56, 0.84, 0.87}})
	} else if m1 := jpText(sp.Msg, "sans", mEm, 600); m1.adv <= avail {
		ls = append(ls, line{m1, mEm, scy + m1.cap/2, mcol})
	} else if m2 := jpText(sp.Msg, "sans", mEm*0.88, 600); m2.adv <= avail {
		ls = append(ls, line{m2, mEm * 0.88, scy + m2.cap/2, mcol})
	} else {
		e := mEm * 0.78
		l1, l2 := jpSplit(sp.Msg, func(s string) float64 { return jpText(s, "sans", e, 600).adv }, avail)
		ma, _ := jpFit(l1, "sans", e, avail, 1, 600)
		mb, _ := jpFit(l2, "sans", e, avail, 1, 600)
		g := b.ps(17)
		top := scy - (ma.cap+g+mb.cap)/2
		ls = append(ls, line{ma, e, top + ma.cap, mcol}, line{mb, e, top + ma.cap + g + mb.cap, mcol})
	}
	if len(ls) > 0 {
		wmax, y0, y1 := 0.0, scy-b.ps(40), scy+b.ps(40)
		for _, l := range ls {
			wmax = math.Max(wmax, l.m.adv)
			y0 = math.Min(y0, l.base-l.m.cap-0.3*l.em-b.ps(6))
			y1 = math.Max(y1, l.base+0.26*l.em+b.ps(6))
		}
		if wmax > 0 {
			_, _ = y0, y1 // 7.9.26: nền khung đã tối, không cần lớp lót
		}
		for _, l := range ls {
			if hiTxt != "" && len(ls) == 1 {
				ma, mb := jpText(hiPre, "sans", l.em, 600), jpText(hiTxt, "sans", l.em, 600)
				c.plainText(ma, int(math.Round(msgX-ma.bx)), int(math.Round(l.base-ma.by)), l.col, l.em, nil, 0)
				if hiRed {
					x, y, em := int(math.Round(msgX+ma.adv-mb.bx)), int(math.Round(l.base-mb.by)), l.em
					b.post = append(b.post, func(c *jpCanvas) { c.plainText(mb, x, y, jpColor{1, 0.22, 0.18}, em, nil, 0) })
				} else {
					c.plainText(mb, int(math.Round(msgX+ma.adv-mb.bx)), int(math.Round(l.base-mb.by)), jpColor{1, 0.84, 0.30}, l.em, nil, 0)
				}
				continue
			}
			c.plainText(l.m, int(math.Round(msgX-l.m.bx)), int(math.Round(l.base-l.m.by)), l.col, l.em, nil, 0)
		}
	}

	// hình loài (popup hạ gục) trong vòng tròn
	if sp.Img != nil {
		b.hasImg = true
		b.drawImg(c, sp.Img)
	}
	// chữ dưới số đếm: phần dưới vòng tròn (vẽ sau vòng sáng)
	b.labEm = b.ps(42)
	b.lab, b.labEm = jpFit(sp.Label, "sans", b.labEm, b.ps(158), 0.5, 600)
	if b.lab.w > 0 {
		b.labX = int(math.Round(b.px(jpRingX) - b.lab.adv/2 - b.lab.bx))
		b.labY = int(math.Round(b.py(jpRingY+108) - b.lab.by))
	}
	b.work = make([]float32, len(b.base))
	return b
}

// tách 2 dòng tại khoảng trắng gần giữa nhất mà dòng 1 vẫn vừa
func jpSplit(s string, measure func(string) float64, avail float64) (string, string) {
	words := strings.Fields(s)
	if len(words) < 2 {
		return s, ""
	}
	best := 1
	for i := 1; i < len(words); i++ {
		if measure(strings.Join(words[:i], " ")) <= avail {
			best = i
		} else {
			break
		}
	}
	return strings.Join(words[:best], " "), strings.Join(words[best:], " ")
}

// ô nhãn có sẵn trong ảnh khung: phủ màu theo loại thông báo + ánh neon dọc viền trong
func (b *jpBase) slot(c *jpCanvas, kc [3]jpColor) {
	cx, cy, hw, hh := b.px(jpSlotCX), b.py(jpSlotCY), b.ps(jpSlotHW), b.ps(jpSlotHH)
	sg := b.ps(15)
	for y := int(cy-hh) - 1; y <= int(cy+hh)+1; y++ {
		for x := int(cx-hw) - 1; x <= int(cx+hw)+1; x++ {
			d := sdRRect(float64(x)+0.5, float64(y)+0.5, cx, cy, hw, hh, 0)
			a := cov(d)
			if a <= 0 {
				continue
			}
			t := float32((float64(y) + 0.5 - (cy - hh)) / (2 * hh))
			c.over(x, y, mixc(scalec(kc[1], 1.6), scalec(kc[1], 0.75), t), a*0.62)
			c.glow(x, y, kc[0], float32(math.Exp(-(d*d)/(sg*sg))*0.32)*a)
		}
	}
}

// lớp tối mờ (mép tan dần) sau chữ nội dung
func (b *jpBase) scrim(c *jpCanvas, x0, y0, x1, y1 float64) {
	cx, cy, hw, hh := (x0+x1)/2, (y0+y1)/2, (x1-x0)/2, (y1-y0)/2
	f := b.ps(24)
	for y := int(y0-f) - 1; y <= int(y1+f)+1; y++ {
		for x := int(x0-f) - 1; x <= int(x1+f)+1; x++ {
			d := sdRRect(float64(x)+0.5, float64(y)+0.5, cx, cy, hw, hh, hh)
			k := 0.5 - d/(2*f)
			if k <= 0 {
				continue
			}
			if k > 1 {
				k = 1
			}
			c.shade(x, y, float32(k*k*(3-2*k)*0.6))
		}
	}
}

func (b *jpBase) icon(c *jpCanvas, cx, cy, R float64, kind string, neon jpColor) {
	th := b.ps(5.5)
	sg := b.ps(9)
	lw := b.ps(7) / 2
	white := mixc(neon, jpColor{1, 1, 1}, 0.55)
	u := R / 33
	var segs [][4]float64
	dot := [3]float64{}
	switch kind {
	case "v":
		segs = [][4]float64{{-13 * u, 1 * u, -4 * u, 10 * u}, {-4 * u, 10 * u, 14 * u, -10 * u}}
	case "x":
		segs = [][4]float64{{-10 * u, -10 * u, 10 * u, 10 * u}, {10 * u, -10 * u, -10 * u, 10 * u}}
	case "!":
		segs = [][4]float64{{0, -14 * u, 0, 4 * u}}
		dot = [3]float64{0, 13 * u, 4.2 * u}
	case "i":
		segs = [][4]float64{{0, -2 * u, 0, 14 * u}}
		dot = [3]float64{0, -12 * u, 4.2 * u}
	}
	X0, X1 := int(cx-R-3*sg)-1, int(cx+R+3*sg)+2
	Y0, Y1 := int(cy-R-3*sg)-1, int(cy+R+3*sg)+2
	for y := Y0; y <= Y1; y++ {
		for x := X0; x <= X1; x++ {
			px, py := float64(x)+0.5-cx, float64(y)+0.5-cy
			r := math.Hypot(px, py)
			_, _ = r, th // 7.9.29: bỏ vòng tròn quanh biểu tượng
			// biểu tượng bên trong
			dg := 1e9
			for _, sgm := range segs {
				dg = math.Min(dg, sdSeg(px, py, sgm[0], sgm[1], sgm[2], sgm[3])-lw)
			}
			if dot[2] > 0 {
				dg = math.Min(dg, math.Hypot(px-dot[0], py-dot[1])-dot[2])
			}
			vein := 1e9
			if kind == "leaf" { // lá: giao của 2 hình tròn (đầu nhọn), xoay chéo lên phải + gân + cuống
				qx, qy := (px-py)*0.7071, (px+py)*0.7071
				rr, dd := 23*u, 12.5*u
				dg = math.Max(math.Hypot(qx, qy-dd)-rr, math.Hypot(qx, qy+dd)-rr)
				dg = math.Min(dg, sdSeg(px, py, -12*u, 12*u, -17*u, 17*u)-lw*0.6)
				vein = sdSeg(px, py, -12*u, 12*u, 9*u, -9*u) - b.ps(0.8)
			}
			if dg >= 1e8 {
				continue
			}
			if dg > 0 {
				if dg < 3*sg {
					c.glow(x, y, neon, float32(math.Exp(-(dg*dg)/(sg*sg*0.5))*0.5))
				}
				continue
			}
			c.over(x, y, white, cov(dg))
			if vein < 1e8 {
				c.over(x, y, scalec(neon, 0.45), cov(vein))
			}
		}
	}
}

// vòng tròn vàng trong ô bát giác (có sẵn trong ảnh) — vòng sáng đếm giờ vẽ chồng đúng lên đó
func (b *jpBase) ringGeom() (cx, cy, R, th float64) {
	return b.px(jpRingX), b.py(jpRingY), b.ps(jpRingR), b.ps(7)
}

func (b *jpBase) drawImg(c *jpCanvas, img *image.NRGBA) {
	iw, ih := img.Rect.Dx(), img.Rect.Dy()
	if iw == 0 || ih == 0 {
		return
	}
	cx, cy, R, _ := b.ringGeom()
	box, yc := R*1.38, cy
	if b.hasLab { // chừa phần dưới vòng tròn cho chữ
		box, yc = R*1.12, cy-b.ps(22)
	}
	sc := math.Min(box/float64(iw), box/float64(ih))
	dw, dh := int(math.Max(1, math.Round(float64(iw)*sc))), int(math.Max(1, math.Round(float64(ih)*sc)))
	src := make([]float32, iw*ih*4)
	for y := 0; y < ih; y++ {
		for x := 0; x < iw; x++ {
			p := img.Pix[y*img.Stride+x*4:]
			a := float32(p[3]) / 255
			i := (y*iw + x) * 4
			src[i], src[i+1], src[i+2], src[i+3] = float32(p[0])/255*a, float32(p[1])/255*a, float32(p[2])/255*a, a
		}
	}
	d := jpResample(src, iw, ih, dw, dh)
	ox, oy := int(math.Round(cx-float64(dw)/2)), int(math.Round(yc-float64(dh)/2))
	for y := 0; y < dh; y++ {
		for x := 0; x < dw; x++ {
			i := (y*dw + x) * 4
			a := d[i+3]
			if a <= 0 {
				continue
			}
			X, Y := ox+x, oy+y
			if X < 0 || Y < 0 || X >= c.w || Y >= c.h {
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

// khung hình mỗi lần vẽ: thanh thời gian, vòng sáng, số giây → ghi ra BGRA nhân trước alpha
func (b *jpBase) frame(d jpDyn, out []byte) {
	copy(b.work, b.base)
	c := &jpCanvas{b.w, b.h, b.work}
	if d.Bar >= 0 && !b.noBox { // 7.9.31: killfeed không có thanh thời gian
		b.barFill(c, math.Max(0, math.Min(1, d.Bar)))
	}
	// 7.9.29: bỏ vòng tròn đếm giờ (thanh thời gian đã thể hiện)
	if b.bare { // z197 (14/12, chủ server): khung tự nuôi bỏ hẳn ô đếm giờ bên phải
	} else if d.BigKind == "tab" && !b.noBox { // 7.9.55: khung giống ô TAB/ESC, trong là giờ hiện tại
		b.tabBox(c, "TAB · MỞ APP", d.Big)
	} else if d.Big != "" && !b.noBox {
		b.boxFrame(c) // 7.9.57: khung vuông quanh số
		b.bigText(c, d.Big, d.BigKind)
	}
	if b.lab != nil && b.lab.w > 0 {
		c.plainText(b.lab, b.labX, b.labY, jpColor{0.56, 0.84, 0.87}, b.labEm, nil, 0)
	}
	n := b.w * b.h
	if b.tint == 1 { // 7.9.153: tông đỏ — xanh ngọc → đỏ, trắng → hồng nhạt, nền tối → đỏ sẫm
		for i := 0; i < n; i++ {
			p := b.work[i*4:]
			hi, lo := maxf(p[0], maxf(p[1], p[2])), minf(p[0], minf(p[1], p[2]))
			p[0], p[1], p[2] = hi, lo*0.55, lo*0.5
		}
	} else if b.tint == 2 { // 8/12: tông vàng cam rực — xanh ngọc → vàng cam, trắng → kem, nền tối → nâu sẫm
		for i := 0; i < n; i++ {
			p := b.work[i*4:]
			hi, lo := maxf(p[0], maxf(p[1], p[2])), minf(p[0], minf(p[1], p[2]))
			p[0], p[1], p[2] = hi, hi*0.70+lo*0.25, lo*0.35
		}
	}
	for _, f := range b.post {
		f(c)
	}
	for i := 0; i < n; i++ {
		p := b.work[i*4:]
		a := clamp01(p[3])
		out[i*4] = byte(clamp01(minf(p[2], a))*255 + 0.5)
		out[i*4+1] = byte(clamp01(minf(p[1], a))*255 + 0.5)
		out[i*4+2] = byte(clamp01(minf(p[0], a))*255 + 0.5)
		out[i*4+3] = byte(a*255 + 0.5)
	}
}

func (b *jpBase) barFill(c *jpCanvas, f float64) {
	x0, x1, y0, y1 := b.px(jpBarX0), b.px(b.right), b.py(jpBarY0), b.py(jpBarY1)
	ins := b.ps(3)
	x0, x1, y0, y1 = x0+ins, x1-ins, y0+ins, y1-ins
	hh := (y1 - y0) / 2
	xe := x0 + (x1-x0)*f
	if f <= 0 {
		return
	}
	if xe-x0 < 2 {
		xe = x0 + 2
	}
	cx, cy, hw := (x0+xe)/2, (y0+y1)/2, (xe-x0)/2
	sg := b.ps(12)
	neon := b.neon
	hi := mixc(neon, jpColor{1, 1, 1}, 0.55)
	for y := int(y0 - 3*sg); y <= int(y1+3*sg)+1; y++ {
		for x := int(x0 - 3*sg); x <= int(xe+3*sg)+1; x++ {
			d := sdRRect(float64(x)+0.5, float64(y)+0.5, cx, cy, hw, hh, 0)
			if d > 0 {
				c.glow(x, y, neon, float32(math.Exp(-(d*d)/(sg*sg))*0.45))
				continue
			}
			t := (float64(y) + 0.5 - y0) / (y1 - y0)
			col := neon
			switch {
			case t < 0.45:
				col = mixc(hi, neon, float32(t/0.45))
			default:
				col = scalec(neon, float32(1-(t-0.45)*0.5))
			}
			c.over(x, y, col, cov(d))
		}
	}
}

func (b *jpBase) ringArc(c *jpCanvas, f float64) {
	cx, cy, R, th := b.ringGeom()
	sg := b.ps(10)
	span := f * 2 * math.Pi
	ex, ey := cx+R*math.Sin(span), cy-R*math.Cos(span)
	sx, sy := cx, cy-R
	gold := jpColor{0.50, 0.90, 0.95}
	core := jpColor{0.86, 0.99, 1}
	ext := R + th + 3*sg
	for y := int(cy - ext); y <= int(cy+ext)+1; y++ {
		for x := int(cx - ext); x <= int(cx+ext)+1; x++ {
			px, py := float64(x)+0.5-cx, float64(y)+0.5-cy
			r := math.Hypot(px, py)
			ang := math.Atan2(px, -py)
			if ang < 0 {
				ang += 2 * math.Pi
			}
			var d float64
			if ang <= span || f >= 1 {
				d = math.Abs(r-R) - th/2
			} else {
				d = math.Min(math.Hypot(float64(x)+0.5-sx, float64(y)+0.5-sy), math.Hypot(float64(x)+0.5-ex, float64(y)+0.5-ey)) - th/2
			}
			if d > 0 {
				if d < 3*sg {
					c.glow(x, y, gold, float32(math.Exp(-(d*d)/(sg*sg))*0.7))
				}
				continue
			}
			k := float32(math.Min(1, -d/(th/2)))
			c.over(x, y, mixc(gold, core, k), cov(d))
		}
	}
}

func (b *jpBase) bigText(c *jpCanvas, s, kind string) {
	cx, cy, R, _ := b.ringGeom()
	if s == "✓" { // dấu tích xanh to
		ccy := cy
		if b.hasLab {
			ccy = cy - b.ps(18)
		}
		u := R / 33
		lw := b.ps(9) / 2
		neon := jpKinds["ok"][0]
		sg := b.ps(10)
		for y := int(cy - R); y <= int(cy+R); y++ {
			for x := int(cx - R); x <= int(cx+R); x++ {
				px, py := float64(x)+0.5-cx, float64(y)+0.5-ccy
				d := math.Min(sdSeg(px, py, -14*u*0.55, 1*u*0.55, -4*u*0.55, 11*u*0.55), sdSeg(px, py, -4*u*0.55, 11*u*0.55, 15*u*0.55, -11*u*0.55)) - lw
				if d > 0 {
					c.glow(x, y, neon, float32(math.Exp(-(d*d)/(sg*sg))*0.6))
					continue
				}
				c.over(x, y, mixc(neon, jpColor{1, 1, 1}, 0.4), cov(d))
			}
		}
		return
	}
	m := b.bigs[s]
	if m == nil {
		if len(b.bigs) > 24 { // đồng hồ đổi mỗi giây → không giữ mãi chữ cũ
			b.bigs = map[string]*jpMask{}
		}
		em := b.ps(150) // 7.9.56: số to hơn
		if len([]rune(s)) > 3 {
			em = b.ps(120)
		}
		m, _ = jpFit(s, "sans", em, 3.7*R, 0.3, 700)
		b.bigs[s] = m
	}
	em := m.cap / 0.70
	base := cy + m.cap/2 // không có chữ dưới: số nằm đúng tâm vòng
	if b.hasLab {
		base = cy - b.ps(28) + m.cap/2
	}
	c.goldText(m, int(math.Round(cx-m.adv/2-m.bx)), int(math.Round(base-m.by)), em, kind)
}

// 7.9.32: bố cục killfeed (không ô vuông, không thanh thời gian):
// dòng 1: [NHÃN] NGƯỜI HẠ → NẠN NHÂN (to) · dòng 2: loài + % hai bên (nhỏ, dịu) — cả 2 dòng căn trái thẳng hàng
// vẽ hình loài trong ô vuông cạnh box, tâm (cx, cy); flip = quay mặt sang trái
func (b *jpBase) iconAt(c *jpCanvas, img *image.NRGBA, cx, cy, bw, bh float64, flip bool) {
	if img == nil {
		return
	}
	img = jpCrop(img)
	iw, ih := img.Rect.Dx(), img.Rect.Dy()
	if iw == 0 || ih == 0 {
		return
	}
	sc := math.Min(bw/float64(iw), bh/float64(ih))
	dw, dh := int(math.Max(1, math.Round(float64(iw)*sc))), int(math.Max(1, math.Round(float64(ih)*sc)))
	src := make([]float32, iw*ih*4)
	for y := 0; y < ih; y++ {
		for x := 0; x < iw; x++ {
			sx := x
			if flip {
				sx = iw - 1 - x
			}
			p := img.Pix[y*img.Stride+sx*4:]
			a := float32(p[3]) / 255
			i := (y*iw + x) * 4
			src[i], src[i+1], src[i+2], src[i+3] = float32(p[0])/255*a, float32(p[1])/255*a, float32(p[2])/255*a, a
		}
	}
	d := jpResample(src, iw, ih, dw, dh)
	ox, oy := int(math.Round(cx-float64(dw)/2)), int(math.Round(cy-float64(dh)/2))
	for y := 0; y < dh; y++ {
		for x := 0; x < dw; x++ {
			i := (y*dw + x) * 4
			a := d[i+3]
			if a <= 0 {
				continue
			}
			X, Y := ox+x, oy+y
			if X < 0 || Y < 0 || X >= c.w || Y >= c.h {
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

func (b *jpBase) killLayout(c *jpCanvas, sp jpSpec, kc [3]jpColor) {
	// 7.9.46: hình loài to, sát 2 mép khung; tên + dòng loài căn giữa phần còn lại
	_ = kc
	left, right := sp.Img2, sp.Img
	if left == nil && right != nil && !strings.Contains(sp.Title, "→") {
		left, right = right, nil
	}
	bw, bh := b.ps(400), b.ps(250)
	edgeL, edgeR := b.px(40), b.px(8+jpCW-40)
	yc := b.py(8 + jpOY + jpCHnb/2 - 8)
	if left != nil {
		b.iconAt(c, left, edgeL+bw/2, yc, bw, bh, false)
	}
	if right != nil {
		b.iconAt(c, right, edgeR-bw/2, yc, bw, bh, true)
	}
	xl, xr := b.px(181.5), b.px(b.right)
	if left != nil || right != nil {
		xl, xr = edgeL+bw+b.ps(20), edgeR-bw-b.ps(20)
	}
	mid := b.px(8 + jpCW/2)
	half := math.Min(mid-xl, xr-mid)
	// vạch ngăn 2 dòng: chỉ nằm giữa 2 hình (7.9.47)
	ly, lw := b.py(362), math.Max(1, b.ps(2.8))
	for y := int(ly - lw); y <= int(ly+lw)+1; y++ {
		cv := clamp01(float32(lw/2 + 0.5 - math.Abs(float64(y)+0.5-ly)))
		if cv <= 0 {
			continue
		}
		for x := int(mid - half); x < int(mid+half); x++ {
			c.over(x, y, jpColor{0.24, 0.51, 0.55}, cv*0.8)
		}
	}
	y1, y2 := b.py(282), b.py(445)
	tm, tEm := jpFit(sp.Title, "sans", b.ps(136*0.66), 2*half, 0.45, 700)
	c.goldText(tm, int(math.Round(mid-tm.adv/2-tm.bx)), int(math.Round(y1+tm.cap/2-tm.by)), tEm, "")
	if strings.TrimSpace(sp.Msg) != "" {
		mm, mEm := jpFit(sp.Msg, "sans", b.ps(54), 2*half, 0.5, 600)
		c.plainText(mm, int(math.Round(mid-mm.adv/2-mm.bx)), int(math.Round(y2+mm.cap/2-mm.by)), jpColor{0.62, 0.88, 0.91}, mEm, nil, 0)
	}
}

// cắt bỏ phần trong suốt quanh hình
func jpCrop(img *image.NRGBA) *image.NRGBA {
	r := img.Rect
	x0, y0, x1, y1 := r.Max.X, r.Max.Y, r.Min.X, r.Min.Y
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if img.Pix[(y-r.Min.Y)*img.Stride+(x-r.Min.X)*4+3] > 8 {
				if x < x0 {
					x0 = x
				}
				if x >= x1 {
					x1 = x + 1
				}
				if y < y0 {
					y0 = y
				}
				if y >= y1 {
					y1 = y + 1
				}
			}
		}
	}
	if x1 <= x0 || y1 <= y0 {
		return img
	}
	out := image.NewNRGBA(image.Rect(0, 0, x1-x0, y1-y0))
	for y := y0; y < y1; y++ {
		copy(out.Pix[(y-y0)*out.Stride:], img.Pix[(y-r.Min.Y)*img.Stride+(x0-r.Min.X)*4:(y-r.Min.Y)*img.Stride+(x1-r.Min.X)*4])
	}
	return out
}

// khung viền xanh ngọc + dòng chữ trên + nút xanh ngọc đặc (giống ô "TAB / ESC · ẨN" trong app)
func (b *jpBase) tabBox(c *jpCanvas, head, btn string) {
	cx, cy, _, _ := b.ringGeom()
	cyan := jpColor{0.56, 0.93, 0.96}
	hw, hh := b.ps(215), b.ps(158)
	bw := math.Max(1.2, b.ps(4))
	x0, y0, y1 := cx-hw, cy-hh, cy+hh
	_ = x0
	b.boxFrame(c)
	// dòng chữ trên
	hm, hEm := jpFit(head, "sans", b.ps(50), 2*hw-b.ps(40), 0.5, 700)
	hy := y0 + b.ps(70)
	c.plainText(hm, int(math.Round(cx-hm.adv/2-hm.bx)), int(math.Round(hy+hm.cap/2-hm.by)), jpColor{0.86, 0.99, 1}, hEm, nil, 0)
	// nút xanh ngọc đặc
	bx0, bx1, by0, by1 := cx-b.ps(150), cx+b.ps(150), y0+b.ps(128), y1-b.ps(34)
	sh := math.Max(1, b.ps(4))
	for y := int(by0); y < int(by1); y++ {
		col := cyan
		if int((float64(y)-by0)/sh)%3 == 0 {
			col = scalec(cyan, 0.88)
		}
		for x := int(bx0); x < int(bx1); x++ {
			c.over(x, y, col, 0.32) // 7.9.51: nền nút mờ
		}
	}
	// 7.9.109: viền ngoài nút vẽ chống răng cưa, đủ 4 cạnh, dày tối thiểu 2px (trước đây cỡ nhỏ mất cạnh phải/dưới)
	{
		bw2 := math.Max(2, b.ps(6))
		mx, my, mw, mh := (bx0+bx1)/2, (by0+by1)/2, (bx1-bx0)/2, (by1-by0)/2
		for y := int(by0) - 2; y <= int(by1)+2; y++ {
			for x := int(bx0) - 2; x <= int(bx1)+2; x++ {
				d := sdRRect(float64(x)+0.5, float64(y)+0.5, mx, my, mw, mh, 0)
				if e := math.Abs(d+bw2/2) - bw2/2; e < 1 {
					c.over(x, y, cyan, cov(e)*0.95)
				}
			}
		}
	}
	_ = bw
	bm, bEm := jpFit(btn, "sans", b.ps(80), bx1-bx0-b.ps(20), 0.5, 800)
	c.plainText(bm, int(math.Round(cx-bm.adv/2-bm.bx)), int(math.Round((by0+by1)/2+bm.cap/2-bm.by)), jpColor{0.90, 1, 1}, bEm, &cyan, 0.35)
}

// khung vuông viền xanh ngọc, nền tối mờ (ô bên phải)
func (b *jpBase) boxFrame(c *jpCanvas) {
	cx, cy, _, _ := b.ringGeom()
	cyan := jpColor{0.56, 0.93, 0.96}
	hw, hh := b.ps(215), b.ps(158)
	bw := math.Max(1.2, b.ps(4))
	for y := int(cy-hh) - 1; y <= int(cy+hh)+1; y++ {
		for x := int(cx-hw) - 1; x <= int(cx+hw)+1; x++ {
			d := sdRRect(float64(x)+0.5, float64(y)+0.5, cx, cy, hw, hh, 0)
			if a := cov(d); a > 0 {
				c.over(x, y, jpColor{0.01, 0.03, 0.04}, a*0.55)
			}
			if e := math.Abs(d+bw/2) - bw/2; e < 1 {
				c.over(x, y, scalec(cyan, 0.7), cov(e)*0.85)
			}
		}
	}
}

// 6/12: popup chào khi mở app — hẹp hơn popup thường: dựng khung đủ rộng rồi cắt bỏ khoảng trống ở giữa
// (giữ phần trái: tiêu đề + nhãn; phần phải: ô đếm ngược)
const jpSplashK = 0.66

func jpSplashSlice(full []byte, fw, h, w int) []byte {
	out := make([]byte, w*h*4)
	keepR := int(float64(fw) * 0.245) // ô đếm ngược bên phải + mép khung
	keepL := w - keepR
	for y := 0; y < h; y++ {
		r := y * fw * 4
		o := y * w * 4
		copy(out[o:o+keepL*4], full[r:r+keepL*4])
		copy(out[o+keepL*4:o+w*4], full[r+(fw-keepR)*4:r+fw*4])
	}
	// làm mờ đường nối (8 cột) cho liền nét
	for y := 0; y < h; y++ {
		for dx := -4; dx < 4; dx++ {
			x := keepL + dx
			if x <= 0 || x >= w-1 {
				continue
			}
			i, a, b := (y*w+x)*4, (y*w+x-1)*4, (y*w+x+1)*4
			for c := 0; c < 4; c++ {
				out[i+c] = uint8((int(out[a+c]) + 2*int(out[i+c]) + int(out[b+c])) / 4)
			}
		}
	}
	return out
}
