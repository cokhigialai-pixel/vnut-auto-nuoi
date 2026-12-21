package main

// 12/12 tối (z111): XỔ SỐ — vẽ nhãn quảng cáo (luôn hiện bên phải màn hình game) và popup kết quả 20:00.
// Chỉ vẽ (không gọi Windows) để xem trước được trên máy khác; cửa sổ + vòng lặp ở xs.go.
// Kiểu vé số: đỏ vé số #D81E2C, vàng kim #FFC21A, mực xanh đậm #14215B, giấy trắng hoa văn bảo an xanh bạc hà / hồng. Góc vuông.

import (
	"math"
	"strconv"
	"strings"
)

var (
	xsRed   = jpColor{0.847, 0.118, 0.173}
	xsRedD  = jpColor{0.490, 0.043, 0.078}
	xsGold  = jpColor{1, 0.761, 0.102}
	xsInk   = jpColor{0.078, 0.129, 0.357}
	xsWhite = jpColor{1, 1, 1}
	xsGrey  = jpColor{0.36, 0.40, 0.56}
	xsMint  = jpColor{0.749, 0.910, 0.831}
	xsPink  = jpColor{0.965, 0.804, 0.839}
)

// ô chữ nhật khử răng cưa (toạ độ thực)
func xsRect(c *jpCanvas, x0, y0, x1, y1 float64, col jpColor, a float32) {
	for y := int(math.Floor(y0)); y < int(math.Ceil(y1)); y++ {
		cy := clamp01(float32(math.Min(float64(y)+1-y0, y1-float64(y))))
		for x := int(math.Floor(x0)); x < int(math.Ceil(x1)); x++ {
			cx := clamp01(float32(math.Min(float64(x)+1-x0, x1-float64(x))))
			c.over(x, y, col, cx*cy*a)
		}
	}
}

// viền khung (độ dày t, nằm trong ô)
func xsFrame(c *jpCanvas, x0, y0, x1, y1, t float64, col jpColor) {
	xsRect(c, x0, y0, x1, y0+t, col, 1)
	xsRect(c, x0, y1-t, x1, y1, col, 1)
	xsRect(c, x0, y0+t, x0+t, y1-t, col, 1)
	xsRect(c, x1-t, y0+t, x1, y1-t, col, 1)
}

// chữ không bóng (nền sáng); x = mép trái dòng chữ, b = đường chân chữ
func xsTxt(c *jpCanvas, m *jpMask, x, b float64, col jpColor) {
	if m == nil || m.w == 0 {
		return
	}
	ox, oy := int(math.Round(x-m.bx)), int(math.Round(b-m.by))
	for y := 0; y < m.h; y++ {
		for xx := 0; xx < m.w; xx++ {
			if v := m.a[y*m.w+xx]; v > 0 {
				c.over(ox+xx, oy+y, col, v)
			}
		}
	}
}

// z192: chữ chỉ vẽ trong dải [cy0, cy1) (ô số của guồng quay), toạ độ thực — mép cắt khử răng cưa, chữ trượt mượt từng phần điểm ảnh
func xsTxtClip(c *jpCanvas, m *jpMask, x, b float64, col jpColor, cy0, cy1 float64) {
	if m == nil || m.w == 0 {
		return
	}
	ox := int(math.Round(x - m.bx))
	fy := b - m.by
	oy := int(math.Floor(fy))
	fr := float32(fy - float64(oy)) // phần lẻ theo chiều dọc → trộn 2 hàng
	for y := -1; y < m.h; y++ {
		Y := oy + y + 1
		cov := clamp01(float32(math.Min(float64(Y)+1-cy0, cy1-float64(Y))))
		if cov <= 0 {
			continue
		}
		for xx := 0; xx < m.w; xx++ {
			var v float32
			if y >= 0 {
				v += m.a[y*m.w+xx] * fr
			}
			if y+1 < m.h {
				v += m.a[(y+1)*m.w+xx] * (1 - fr)
			}
			if v > 0 {
				c.over(ox+xx, Y, col, v*cov)
			}
		}
	}
}

// 1.000 kiểu Việt Nam
func xsN(v int) string {
	s := strconv.Itoa(v)
	neg := strings.HasPrefix(s, "-")
	if neg {
		s = s[1:]
	}
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "." + s[i:]
	}
	if neg {
		return "-" + s
	}
	return s
}

func xsNum3(n int) string {
	if n < 0 {
		n = 0
	}
	s := strconv.Itoa(n % 1000)
	for len(s) < 3 {
		s = "0" + s
	}
	return s
}

func xsToBGRA(c *jpCanvas, out []byte) {
	n := c.w * c.h
	for i := 0; i < n; i++ {
		p := c.p[i*4:]
		a := clamp01(p[3])
		out[i*4] = byte(clamp01(minf(p[2], a))*255 + 0.5)
		out[i*4+1] = byte(clamp01(minf(p[1], a))*255 + 0.5)
		out[i*4+2] = byte(clamp01(minf(p[0], a))*255 + 0.5)
		out[i*4+3] = byte(a*255 + 0.5)
	}
}

/* ---------------- nhãn quảng cáo ---------------- */

// cỡ gốc 304×100 (k = 1): quầng sáng 10 quanh thẻ đỏ 284×80
const xsLblW, xsLblH = 304.0, 100.0

type xsLbl struct {
	w, h   int
	base   []byte    // ảnh tĩnh BGRA nhân trước alpha
	edge   []bool    // viền vàng
	glow   []float32 // quầng sáng ngoài (0..1)
	card   []bool    // trong thẻ (vệt sáng lướt)
	keyBg  []bool    // nền ô F3 (nhấp nháy)
	cx0    float64
	cx1    float64
	cardH  float64
	cardY0 float64
}

// l3: dòng thứ 3 (đếm ngược / đang quay / kết quả); hot = dòng 3 màu vàng đậm
func xsLblBuild(w, h int, title, hour, l2, l3 string) *xsLbl {
	u := float64(w) / xsLblW
	U := func(v float64) float64 { return v * u }
	c := &jpCanvas{w, h, make([]float32, w*h*4)}
	g := U(10)
	x0, y0, x1, y1 := g, g, float64(w)-g, float64(h)-g
	// thẻ đỏ có vân chéo mảnh
	lin := mixc(xsRed, xsWhite, 0.09)
	for y := int(y0); y < int(math.Ceil(y1)); y++ {
		for x := int(x0); x < int(math.Ceil(x1)); x++ {
			col := xsRed
			if (x+y)%int(math.Max(6, U(9))) < int(math.Max(1, U(2))) {
				col = lin
			}
			c.over(x, y, col, 1)
		}
	}
	bt := math.Max(1.5, U(2.5))
	xsFrame(c, x0, y0, x1, y1, bt, xsGold)
	// ô phím F3
	ks := U(56)
	kx0, ky0 := x0+U(12), (y0+y1)/2-ks/2
	xsRect(c, kx0, ky0, kx0+ks, ky0+ks, xsGold, 1)
	km := jpText("F3", "sans", U(27), 800)
	xsTxt(c, km, kx0+ks/2-km.adv/2, ky0+ks/2+km.cap/2, xsRedD)
	// chữ
	tx := kx0 + ks + U(12)
	avail := x1 - U(10) - tx
	m1, e1 := jpFit(title, "sans", U(25), avail*0.68, 0.7, 800)
	xsTxt(c, m1, tx, y0+U(29), xsWhite)
	if hour != "" {
		mh, _ := jpFit(hour, "sans", U(21), avail-m1.adv-U(8), 0.7, 700)
		xsTxt(c, mh, tx+m1.adv+U(8), y0+U(29), xsGold)
	}
	_ = e1
	m2, _ := jpFit(l2, "sans", U(15.5), avail, 0.7, 600)
	xsTxt(c, m2, tx, y0+U(50), mixc(xsWhite, xsGold, 0.12))
	m3, _ := jpFit(l3, "sans", U(16.5), avail, 0.65, 700)
	xsTxt(c, m3, tx, y0+U(71), xsGold)
	L := &xsLbl{w: w, h: h, base: make([]byte, w*h*4), edge: make([]bool, w*h), glow: make([]float32, w*h), card: make([]bool, w*h), keyBg: make([]bool, w*h), cx0: x0, cx1: x1, cardY0: y0, cardH: y1 - y0}
	xsToBGRA(c, L.base)
	// mặt nạ hiệu ứng
	fx := func(x, y int, rx0, ry0, rx1, ry1 float64) bool {
		return float64(x)+0.5 >= rx0 && float64(x)+0.5 < rx1 && float64(y)+0.5 >= ry0 && float64(y)+0.5 < ry1
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := y*w + x
			in := fx(x, y, x0, y0, x1, y1)
			if in {
				L.card[i] = true
				if !fx(x, y, x0+bt, y0+bt, x1-bt, y1-bt) {
					L.edge[i] = true
				}
				if fx(x, y, kx0, ky0, kx0+ks, ky0+ks) {
					// chỗ không có chữ F3 (điểm ảnh còn vàng)
					o := i * 4
					if L.base[o+2] > 200 && L.base[o+1] > 150 {
						L.keyBg[i] = true
					}
				}
				continue
			}
			dx := math.Max(0, math.Max(x0-float64(x)-0.5, float64(x)+0.5-x1))
			dy := math.Max(0, math.Max(y0-float64(y)-0.5, float64(y)+0.5-y1))
			d := math.Sqrt(dx*dx + dy*dy)
			if d < g {
				q := 1 - d/g
				L.glow[i] = float32(q * q)
			}
		}
	}
	return L
}

// 1 hình theo thời gian t (giây): viền + quầng vàng nhịp thở, ô F3 sáng nhấp nháy, vệt sáng lướt qua thẻ mỗi 3,2 giây
func (L *xsLbl) frame(t float64, out []byte) {
	copy(out, L.base)
	pulse := 0.5 + 0.5*math.Sin(t*2*math.Pi/1.6)
	er, eg, eb := 255.0, 194+(246-194)*pulse, 26+(150-26)*pulse
	ga := 0.28 + 0.5*pulse
	kb := 0.82 + 0.18*pulse
	ph := math.Mod(t, 3.2) / 0.95
	bw := L.cardH * 1.1
	span := (L.cx1 - L.cx0) + bw*2
	sx := L.cx0 - bw + ph*span
	for y := 0; y < L.h; y++ {
		for x := 0; x < L.w; x++ {
			i := y*L.w + x
			o := i * 4
			if g := L.glow[i]; g > 0 {
				a := float64(g) * ga
				out[o], out[o+1], out[o+2], out[o+3] = byte(26*a), byte(194*a), byte(255*a), byte(255*a)
				continue
			}
			if !L.card[i] {
				continue
			}
			if L.edge[i] {
				out[o], out[o+1], out[o+2] = byte(eb), byte(eg), byte(er)
			} else if L.keyBg[i] {
				out[o], out[o+1], out[o+2] = byte(math.Min(255, 26*kb+60*pulse)), byte(math.Min(255, 194*kb+46*pulse)), byte(255*kb+0*pulse)
			}
			if ph < 1 {
				cc := float64(x) - float64(y)*0.55 - sx
				if cc > 0 && cc < bw {
					v := 1 - math.Abs(cc/bw*2-1)
					v = v * v * 0.42
					out[o] = byte(math.Min(255, float64(out[o])+255*v))
					out[o+1] = byte(math.Min(255, float64(out[o+1])+255*v))
					out[o+2] = byte(math.Min(255, float64(out[o+2])+255*v))
				}
			}
		}
	}
}

/* ---------------- popup kết quả ---------------- */

const xsPopW, xsPopH = 420.0, 316.0

type xsWin struct {
	P int `json:"p"`
	N int `json:"n"`
	A int `json:"a"`
}

type xsPopSpec struct {
	D   string     `json:"d"`
	N   []int      `json:"n"`
	C   []int      `json:"c"`
	Nm  [][]string `json:"nm"`
	S   int        `json:"s"`
	Z   []int      `json:"z"`
	Me  []xsWin    `json:"me"`
	Prc int        `json:"-"`
}

func xsAt(a []int, i, def int) int {
	if i < len(a) {
		return a[i]
	}
	return def
}

// 14/12 (chủ server): QUAY SỐ TỪNG CHỮ — popup không hiện hết số một lúc nữa. Máy quay lần lượt số thứ 1 (giải nhất) → thứ 2 → thứ 3,
// mỗi chữ số chạy vài vòng rồi dừng hẳn; giải nào quay xong mới hiện người trúng; chân popup ghi "máy chủ quay tự động".
// (Số đã do Trạm quay ngẫu nhiên tự động lúc 20:00 — popup chỉ mở ra từng số cho người chơi xem.)
type xsRoll struct {
	Show [3][3]int  // chữ số đang hiện ở ô; -1 = "?" (chưa tới lượt)
	Lock [3][3]bool // ô đã dừng ở số thật
	Seen [3]bool    // giải đã quay xong → hiện người trúng
	Cur  int        // giải đang quay (0..2)
	Done bool       // quay xong cả 3 → chân như cũ (trúng / mua vé kỳ sau)
	Cd   int        // > 0: đang chờ quay (sau tiếng "ting" + giọng đọc) — còn mấy giây
	Tick int        // nấc của chữ số sắp dừng — đổi là phát tiếng "cạch"
	Lk   int        // số ô đã dừng — tăng là phát tiếng "CẠCH" chốt số
	Pos  [3][3]float64 // z192: vị trí guồng số (số thực) của ô đang quay — vẽ trượt mượt giữa 2 chữ số
}

// nền popup (bóng, giấy hoa văn, dải đỏ đầu, tiêu đề) vẽ 1 lần rồi giữ — các khung hình quay số chỉ vẽ lại phần số + chân
var xsPopBgC struct {
	w, h int
	d    string
	p    []float32
}

func xsPopBuild(w, h int, sp xsPopSpec) []byte { return xsPopFrame(w, h, sp, nil) }

func xsPopFrame(w, h int, sp xsPopSpec, rl *xsRoll) []byte {
	u := float64(w) / xsPopW
	U := func(v float64) float64 { return v * u }
	c := &jpCanvas{w, h, nil}
	g := U(16)
	x0, y0, x1, y1 := g, g, float64(w)-g, float64(h)-g
	hb := y0 + U(50)
	if xsPopBgC.w == w && xsPopBgC.h == h && xsPopBgC.d == sp.D && xsPopBgC.p != nil {
		c.p = append([]float32(nil), xsPopBgC.p...)
	} else {
		c.p = make([]float32, w*h*4)
		xsPopBg(c, sp, U, x0, y0, x1, y1, hb)
		xsPopBgC.w, xsPopBgC.h, xsPopBgC.d, xsPopBgC.p = w, h, sp.D, append([]float32(nil), c.p...)
	}
	xsPopBody(c, sp, rl, U, x0, y0, x1, y1, hb)
	out := make([]byte, w*h*4)
	xsToBGRA(c, out)
	return out
}

func xsPopBg(c *jpCanvas, sp xsPopSpec, U func(float64) float64, x0, y0, x1, y1, hb float64) {
	w, h := c.w, c.h
	g := U(16)
	// bóng đổ mềm
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dx := math.Max(0, math.Max(x0-float64(x)-0.5, float64(x)+0.5-x1))
			dy := math.Max(0, math.Max(y0+U(4)-float64(y)-0.5, float64(y)+0.5-y1-U(4)))
			d := math.Sqrt(dx*dx + dy*dy)
			if d > 0 && d < g {
				c.over(x, y, jpColor{0, 0, 0}, float32(math.Exp(-d/U(5))*0.5))
			}
		}
	}
	// giấy trắng + hoa văn bảo an
	per := U(36)
	for y := int(y0); y < int(math.Ceil(y1)); y++ {
		for x := int(x0); x < int(math.Ceil(x1)); x++ {
			c.over(x, y, xsWhite, 1)
			fy := math.Mod(float64(y)-y0, U(18))
			s := math.Sin(2 * math.Pi * (float64(x) - x0) / per)
			if d := math.Abs(fy - (U(9) - U(4)*s)); d < U(0.8) {
				c.over(x, y, xsMint, float32(1-d/U(0.8))*0.9)
			}
			if d := math.Abs(fy - (U(13) - U(4)*s)); d < U(0.7) {
				c.over(x, y, xsPink, float32(1-d/U(0.7))*0.8)
			}
		}
	}
	// đầu: dải đỏ + vạch vàng
	lin := mixc(xsRed, xsWhite, 0.08)
	for y := int(y0); y < int(math.Ceil(hb)); y++ {
		for x := int(x0); x < int(math.Ceil(x1)); x++ {
			col := xsRed
			if (x+y)%int(math.Max(6, U(9))) < int(math.Max(1, U(2))) {
				col = lin
			}
			c.over(x, y, col, 1)
		}
	}
	xsRect(c, x0, hb, x1, hb+U(5), xsGold, 1)
	mt, _ := jpFit("KẾT QUẢ XỔ SỐ", "sans", U(25), U(240), 0.7, 800)
	xsTxt(c, mt, x0+U(16), y0+U(25)+mt.cap/2, xsWhite)
	dd := sp.D
	if len(dd) >= 10 {
		dd = dd[8:10] + "/" + dd[5:7]
	}
	mk, _ := jpFit("KỲ "+dd+" · 20:00", "sans", U(16), U(130), 0.7, 700)
	xsTxt(c, mk, x1-U(14)-mk.adv, y0+U(25)+mk.cap/2, xsGold)
}

func xsPopBody(c *jpCanvas, sp xsPopSpec, rl *xsRoll, U func(float64) float64, x0, y0, x1, y1, hb float64) {
	// 3 giải
	pn := []string{"GIẢI NHẤT", "GIẢI NHÌ", "GIẢI BA"}
	zd := []int{1000, 500, 300}
	won := map[int]bool{}
	for _, m := range sp.Me {
		won[m.P] = true
	}
	ry := hb + U(5) + U(8)
	rh := U(56)
	for p := 0; p < 3; p++ {
		top := ry + float64(p)*rh
		if p > 0 {
			xsRect(c, x0+U(14), top-U(1), x1-U(14), top, jpColor{0.93, 0.80, 0.83}, 1)
		}
		ml := jpText(pn[p], "sans", U(14), 800)
		xsTxt(c, ml, x0+U(16), top+U(22), xsRed)
		ma, _ := jpFit(xsN(xsAt(sp.Z, p, zd[p]))+" ULTRA", "sans", U(14.5), U(100), 0.7, 700)
		xsTxt(c, ma, x0+U(16), top+U(42), xsInk)
		// 3 ô số
		n := xsNum3(xsAt(sp.N, p, 0))
		bx := x0 + U(122)
		cw, ch, gap := U(34), U(44), U(4)
		me := won[p]
		seen := rl == nil || rl.Seen[p]
		for i := 0; i < 3; i++ {
			cx := bx + float64(i)*(cw+gap)
			fill, bord, txt := xsWhite, xsRed, xsRed
			ds := string(n[i])
			if rl != nil && !rl.Lock[p][i] && rl.Show[p][i] >= 0 { // z192: đang quay → guồng số trượt mượt (số sau đẩy số trước lên)
				cy0, cy1 := top+U(5), top+U(5)+ch
				xsRect(c, cx, cy0, cx+cw, cy1, xsRed, 1)
				pos := rl.Pos[p][i]
				d0 := int(math.Floor(pos))
				f := pos - float64(d0)
				pitch := ch * 0.92
				for j := 0; j < 2; j++ { // chữ đang ở giữa ô (lên dần) + chữ kế tiếp từ dưới lên
					md := jpText(strconv.Itoa((d0+j)%10), "sans", U(36), 800)
					b := cy0 + ch/2 + md.cap/2 + (float64(j)-f)*pitch
					xsTxtClip(c, md, cx+cw/2-md.adv/2, b, xsWhite, cy0+U(2), cy1-U(2))
				}
				sh := ch * 0.28 // bóng trên / dưới như mặt guồng cong
				for k := 0; k < int(sh); k++ {
					a := float32(0.55 * (1 - float64(k)/sh) * (1 - float64(k)/sh))
					xsRect(c, cx, cy0+float64(k), cx+cw, cy0+float64(k)+1, xsRedD, a)
					xsRect(c, cx, cy1-float64(k)-1, cx+cw, cy1-float64(k), xsRedD, a)
				}
				xsFrame(c, cx, cy0, cx+cw, cy1, math.Max(1.2, U(2)), xsRedD)
				continue
			}
			if rl != nil && !rl.Lock[p][i] { // chưa tới lượt
				fill, bord, txt, ds = mixc(xsWhite, xsInk, 0.06), mixc(xsRed, xsWhite, 0.45), mixc(xsRed, xsWhite, 0.45), "?"
			} else if me && seen {
				fill, bord, txt = xsGold, xsInk, xsInk
			}
			xsRect(c, cx, top+U(5), cx+cw, top+U(5)+ch, fill, 1)
			xsFrame(c, cx, top+U(5), cx+cw, top+U(5)+ch, math.Max(1.2, U(2)), bord)
			md := jpText(ds, "sans", U(36), 800)
			xsTxt(c, md, cx+cw/2-md.adv/2, top+U(5)+ch/2+md.cap/2, txt)
		}
		// người trúng
		wx := bx + 3*cw + 2*gap + U(12)
		avail := x1 - U(14) - wx
		if !seen { // giải chưa quay xong → chưa hiện người trúng
			lbl := "Chờ quay…"
			if rl.Cur == p && rl.Cd == 0 {
				lbl = "Đang quay số thứ " + strconv.Itoa(p+1) + "…"
			}
			mw, _ := jpFit(lbl, "sans", U(15), avail, 0.7, 700)
			xsTxt(c, mw, wx, top+U(32), xsGrey)
			continue
		}
		cnt := xsAt(sp.C, p, 0)
		var nm []string
		if p < len(sp.Nm) {
			nm = sp.Nm[p]
		}
		if cnt <= 0 {
			mw, _ := jpFit("Chưa ai trúng", "sans", U(15), avail, 0.7, 600)
			xsTxt(c, mw, wx, top+U(32), xsGrey)
			continue
		}
		names := strings.Join(nm[:minInt(2, len(nm))], ", ")
		if cnt > 2 {
			names += " +" + strconv.Itoa(cnt-2)
		}
		mw, _ := jpFit(names, "sans", U(15.5), avail, 0.62, 700)
		xsTxt(c, mw, wx, top+U(23), xsInk)
		mc, _ := jpFit(strconv.Itoa(cnt)+" người trúng", "sans", U(13), avail, 0.7, 600)
		xsTxt(c, mc, wx, top+U(42), xsGrey)
	}
	// chân: mình trúng → dải vàng; không thì mời mua vé kỳ sau
	fy0 := y1 - U(46)
	if rl != nil && !rl.Done { // đang quay: dải mực + chữ "máy chủ quay tự động"
		xsRect(c, x0, fy0, x1, y1, xsInk, 1)
		lb := "MÁY CHỦ TỰ QUAY NGẪU NHIÊN · SỐ THỨ " + strconv.Itoa(rl.Cur+1) + "/3"
		if rl.Cd > 0 {
			lb = "MÁY CHỦ CHUẨN BỊ QUAY SỐ · " + strconv.Itoa(rl.Cd)
		}
		mm, _ := jpFit(lb, "sans", U(16), (x1-x0)-U(28), 0.6, 800)
		xsTxt(c, mm, (x0+x1)/2-mm.adv/2, fy0+U(23)+mm.cap/2, xsGold)
	} else if len(sp.Me) > 0 {
		xsRect(c, x0, fy0, x1, y1, xsGold, 1)
		xsRect(c, x0, fy0, x1, fy0+U(2), xsInk, 1)
		amt, nm := 0, []string{}
		for _, m := range sp.Me {
			amt += m.A
			if m.P >= 0 && m.P < 3 {
				nm = append(nm, strings.ToUpper(pn[m.P]))
			}
		}
		mm, _ := jpFit("BẠN TRÚNG "+strings.Join(nm, " + ")+" · +"+xsN(amt)+" ULTRA", "sans", U(19), (x1-x0)-U(28), 0.6, 800)
		xsTxt(c, mm, (x0+x1)/2-mm.adv/2, fy0+U(23)+mm.cap/2, xsInk)
	} else {
		xsRect(c, x0, fy0, x1, y1, xsInk, 1)
		ks := U(28)
		kx, ky := x0+U(14), fy0+U(23)-ks/2
		xsRect(c, kx, ky, kx+ks*1.3, ky+ks, xsGold, 1)
		mf := jpText("F3", "sans", U(16), 800)
		xsTxt(c, mf, kx+ks*0.65-mf.adv/2, ky+ks/2+mf.cap/2, xsRedD)
		price := sp.Prc
		if price <= 0 {
			price = 10
		}
		mm, _ := jpFit("Mua vé kỳ sau · "+strconv.Itoa(price)+" ULTRA một vé", "sans", U(16), (x1-U(14))-(kx+ks*1.3+U(12)), 0.65, 700)
		xsTxt(c, mm, kx+ks*1.3+U(12), fy0+U(23)+mm.cap/2, xsWhite)
	}
}

// lịch quay (14/12, chủ server: "hồi hộp hơn"): cả 3 chữ số của 1 giải cùng chạy, nhảy LẦN LƯỢT 0→1→…→9→0 như guồng số,
// chậm dần rồi dừng hẳn từ trái sang phải (2,0 s · 3,2 s · 4,6 s); nghỉ 1 giây rồi quay giải kế. t < 0: đang chờ quay (giọng đọc).
// Trả về trạng thái ở thời điểm t (nano giây, tính từ lúc bắt đầu quay) và tổng thời gian quay.
var xsRollLock = [3]int64{2000e6, 3200e6, 4600e6}

const xsRollGap = int64(1000e6)

func xsRollAt(sp xsPopSpec, t int64, rnd func(int) int) (xsRoll, int64) {
	var r xsRoll
	per := xsRollLock[2] + xsRollGap
	total := 3*per - xsRollGap
	if t < 0 {
		for p := 0; p < 3; p++ {
			for i := 0; i < 3; i++ {
				r.Show[p][i] = -1
			}
		}
		r.Cd = int((-t + 999e6) / 1e9)
		if r.Cd < 1 {
			r.Cd = 1
		}
		return r, total
	}
	lead := -1
	for p := 0; p < 3; p++ {
		n := xsNum3(xsAt(sp.N, p, 0))
		st := int64(p) * per
		for i := 0; i < 3; i++ {
			tg := int(n[i] - '0')
			s0 := rnd(p*3 + i)
			// z192 (chủ server: "đang quay về số 2, 3, 4 mà sau lại hiện ra số 9"): trước đây số nấc 18 + 9i + … không chia hết cho 10
			// → guồng dừng LỆCH chữ thật rồi mới nhảy sang. Giờ: 20 / 30 / 40 nấc (bội của 10) + phần lẻ → guồng chậm dần và DỪNG ĐÚNG
			// chữ số trúng, không nhảy số lúc chốt.
			N := (2+i)*10 + (tg-s0+10)%10
			lockAt := st + xsRollLock[i]
			switch {
			case t >= lockAt:
				r.Lock[p][i], r.Show[p][i] = true, tg
				r.Pos[p][i] = float64(tg)
				r.Lk++
			case t >= st:
				x := float64(t-st) / float64(xsRollLock[i])
				e := 1 - (1-x)*(1-x)*(1-x) // chậm dần (bậc 3): đầu quay nhanh, cuối bò từ từ vào số
				pos := float64(s0) + float64(N)*e
				if pos > float64(s0+N) {
					pos = float64(s0 + N)
				}
				r.Pos[p][i] = pos
				k := int(math.Floor(pos - float64(s0)))
				r.Show[p][i] = int(math.Floor(pos+0.5)) % 10 // chữ số đang nằm giữa ô nhiều nhất
				if lead < 0 {
					lead = 1
					r.Tick = p*1000 + i*100 + k
				}
			default:
				r.Show[p][i] = -1
			}
		}
		if t >= st+xsRollLock[2] {
			r.Seen[p] = true
		}
		if t >= st {
			r.Cur = p
		}
	}
	r.Done = t >= total
	return r, total
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
