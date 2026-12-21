package main

// 12/12 23:05: popup HẠ GỤC kiểu "bảng tỉ số" (mẫu 6, tông màu app) — chủ server chọn.
//   [dải màu bang][ảnh][tên / tag + loài %]   [ô giữa: K.O + nhãn]   [tên / loài % + tag][ảnh][dải màu bang]
// Chuyển động: ô giữa bung ra trước (phóng to vượt đà rồi về), sau đó 2 nửa trượt từ 2 bên vào áp sát ô giữa;
// đứng 5 giây; rời đi (12/12 23:18): cả bảng trượt lên trên, mờ dần ở cuối.
// Vẽ sẵn 3 lớp (nửa trái · ô giữa · nửa phải) rồi ghép theo thời gian → mỗi hình chỉ dịch / phóng lớp đã vẽ, không vẽ lại chữ.
// Phần này không gọi Windows (xem trước được trên máy khác); cửa sổ + hàng đợi ở killpop.go.

import (
	"image"
	"math"
	"strings"
	"time"
	"unicode"
)

// toạ độ gốc: bảng 660 × 83 (viền trên 3) nằm giữa khung 800 × 103 (chừa 70 mỗi bên cho 2 nửa trượt vào, 10 trên dưới cho bóng)
const (
	kpBMX, kpBMY = 70.0, 10.0
	kpBCW, kpBCH = 660.0, 83.0
	kpBW, kpBH   = kpBCW + 2*kpBMX, kpBCH + 2*kpBMY
	kpBMid       = 100.0 // bề rộng ô giữa
	kpBOn        = true  // bật kiểu bảng tỉ số (tắt = kiểu Neon)
)

var (
	kbBg    = jpColor{0.016, 0.075, 0.090} // #041317
	kbBg2   = jpColor{0.008, 0.039, 0.047} // #020a0c
	kbAc    = jpColor{0.557, 0.925, 0.961} // #8eecf5
	kbFg    = jpColor{0.788, 0.969, 0.984} // #c9f7fb
	kbMute  = jpColor{0.373, 0.651, 0.682} // #5fa6ae
	kbBd    = jpColor{0.306, 0.510, 0.529} // #4e8287
	kbLava  = jpColor{0.878, 0.392, 0.169} // #e0642b
	kbFern  = jpColor{0.373, 0.604, 0.290} // #5f9a4a
	kbLeafC = jpColor{0.62, 0.94, 0.66}
)

type kpBoard struct {
	w, h          int
	u             float64
	L, C, R       []byte  // 3 lớp BGRA nhân trước alpha, cỡ cả khung
	cx0, cx1      float64 // ô giữa (điểm ảnh)
	cy0, cy1      float64
	lx1, rx0      float64 // mép trong 2 nửa
	lStart, rStop float64 // mép ngoài bảng
	ramp          []float64
}

// màu dải bang: có bang → màu bang; không có → xanh ngọc (người hạ) / cam (người bị hạ)
func kbStrip(tag string, col jpColor, killer bool) jpColor {
	if tag != "" {
		return col
	}
	if killer {
		return kbAc
	}
	return kbLava
}

func kpBoardBuild(w, h int, sp jpSpec) *kpBoard {
	u := float64(w) / kpBW
	U := func(v float64) float64 { return v * u }
	B := &kpBoard{w: w, h: h, u: u}
	jb := &jpBase{w: w, h: h, s: u * 0.62} // chỉ để dùng hình chiếc lá / hình loài có sẵn
	x0, y0 := U(kpBMX), U(kpBMY)
	x1, y1 := x0+U(kpBCW), y0+U(kpBCH)
	bt := U(3)      // viền trên xanh ngọc
	mw := U(kpBMid) // ô giữa
	mx0, mx1 := (x0+x1)/2-mw/2, (x0+x1)/2+mw/2
	B.cx0, B.cx1, B.cy0, B.cy1 = mx0, mx1, y0, y1
	B.lx1, B.rx0, B.lStart, B.rStop = mx0, mx1, x0, x1
	A := y1 - (y0 + bt) // ảnh vuông cao bằng thân bảng
	strip := U(7)
	env := sp.KLeaf

	// bóng đổ mềm dưới cả 3 phần (mỗi lớp tự mang bóng của mình)
	shadow := func(c *jpCanvas, ax0, ax1 float64) {
		for y := int(y0); y < int(math.Min(float64(h), y1+U(10))); y++ {
			for x := int(ax0 - U(6)); x < int(ax1+U(6)); x++ {
				dx := math.Max(0, math.Max(ax0-float64(x)-0.5, float64(x)+0.5-ax1))
				dy := math.Max(0, float64(y)+0.5-y1)
				d := math.Sqrt(dx*dx + dy*dy)
				if d > 0 {
					c.over(x, y, jpColor{0, 0, 0}, float32(math.Exp(-d/U(3.2))*0.5))
				}
			}
		}
	}
	avatar := func(c *jpCanvas, av, ico *image.NRGBA, name string, ax float64, dead, leaf bool) {
		ay := y0 + bt
		fill := mixc(kbBg2, jpColor{0, 0, 0}, 0.3)
		if leaf {
			fill = jpColor{0.071, 0.227, 0.133} // #123a22
		}
		xsRect(c, ax, ay, ax+A, ay+A, fill, 1)
		switch {
		case leaf:
			jb.icon(c, ax+A/2, ay+A/2, A*0.30, "leaf", kbLeafC)
		case av != nil:
			kpSquare(c, av, ax, ay, A, dead)
		case ico != nil:
			jb.iconAt(c, ico, ax+A/2, ay+A/2, A*0.86, A*0.70, false)
			if dead {
				kpDim(c, ax, ay, A)
			}
		default:
			r := []rune(strings.TrimSpace(name))
			if len(r) > 0 {
				m := jpText(string(unicode.ToUpper(r[0])), "sans", A*0.56, 700)
				xsTxt(c, m, ax+A/2-m.adv/2, ay+A/2+m.cap/2, kbFg)
			}
		}
	}
	// chữ một nửa: tên (to) + dòng tag + loài %; right = canh phải
	texts := func(c *jpCanvas, tx0, tx1 float64, name, sub, tag string, tagC jpColor, right bool) {
		avail := tx1 - tx0
		nm, _ := jpFit(name, "sans", U(27), avail, 0.6, 700)
		nb := y0 + bt + U(31)
		if right {
			xsTxt(c, nm, tx1-nm.adv, nb, kbFg)
		} else {
			xsTxt(c, nm, tx0, nb, kbFg)
		}
		sb := y0 + bt + U(57)
		em := U(13)
		cw := 0.0
		if tag != "" {
			mt := jpText(tag, "sans", em*0.92, 800)
			cw = mt.adv + em*0.8
		}
		ms, _ := jpFit(sub, "sans", em, math.Max(U(20), avail-cw-U(8)), 0.72, 600)
		if right {
			x := tx1
			if tag != "" {
				x -= cw
				kbChip(c, tag, tagC, x, sb-em*0.36, em)
				x -= U(8)
			}
			xsTxt(c, ms, x-ms.adv, sb, kbMute)
		} else {
			x := tx0
			if tag != "" {
				kbChip(c, tag, tagC, x, sb-em*0.36, em)
				x += cw + U(8)
			}
			xsTxt(c, ms, x, sb, kbMute)
		}
	}
	// ---- nửa trái: người hạ ----
	{
		c := &jpCanvas{w, h, make([]float32, w*h*4)}
		shadow(c, x0, mx0)
		xsRect(c, x0, y0, mx0, y1, kbBg, 1)
		xsRect(c, x0, y0, mx0, y0+bt, kbAc, 1)
		sc := kbStrip(sp.KTag, sp.KTagC, true)
		if env {
			sc = kbFern
		}
		xsRect(c, x0, y0+bt, x0+strip, y1, sc, 1)
		xsRect(c, x0-U(1), y0, x0, y1, kbBd, 1) // viền ngoài
		xsRect(c, x0, y1, mx0, y1+U(1), kbBd, 1)
		avatar(c, sp.AvK, sp.Img2, sp.KName, x0+strip, false, env)
		texts(c, x0+strip+A+U(14), mx0-U(12), sp.KName, sp.KSub, sp.KTag, sp.KTagC, false)
		B.L = make([]byte, w*h*4)
		xsToBGRA(c, B.L)
	}
	// ---- nửa phải: người bị hạ ----
	{
		c := &jpCanvas{w, h, make([]float32, w*h*4)}
		shadow(c, mx1, x1)
		xsRect(c, mx1, y0, x1, y1, kbBg, 1)
		xsRect(c, mx1, y0, x1, y0+bt, kbAc, 1)
		xsRect(c, x1-strip, y0+bt, x1, y1, kbStrip(sp.VTag, sp.VTagC, false), 1)
		xsRect(c, x1, y0, x1+U(1), y1, kbBd, 1)
		xsRect(c, mx1, y1, x1, y1+U(1), kbBd, 1)
		avatar(c, sp.AvV, sp.Img, sp.VName, x1-strip-A, false, false)
		texts(c, mx1+U(12), x1-strip-A-U(14), sp.VName, sp.VSub, sp.VTag, sp.VTagC, true)
		B.R = make([]byte, w*h*4)
		xsToBGRA(c, B.R)
	}
	// ---- ô giữa: K.O (môi trường: dấu thánh giá) + nhãn ----
	{
		c := &jpCanvas{w, h, make([]float32, w*h*4)}
		shadow(c, mx0, mx1)
		xsRect(c, mx0, y0, mx1, y1, jpColor{0, 0, 0}, 1)
		xsRect(c, mx0, y0, mx1, y0+bt, kbAc, 1)
		xsFrame(c, mx0, y0+bt, mx1, y1, math.Max(1, U(1)), kbBd)
		big, bigC := "K.O", kbAc
		if sp.VSide == "purple" { // hạ đồng đội / người cùng bang
			bigC = kbLava
		}
		cxm := (mx0 + mx1) / 2
		if env {
			// dấu thánh giá vẽ bằng 2 thanh
			cw, ch, th := U(26), U(34), U(5.5)
			cy := y0 + bt + U(26)
			xsRect(c, cxm-th/2, cy-ch/2, cxm+th/2, cy+ch/2, kbAc, 1)
			xsRect(c, cxm-cw/2, cy-ch/2+U(9), cxm+cw/2, cy-ch/2+U(9)+th, kbAc, 1)
		} else {
			mb := jpText(big, "sans", U(31), 800)
			xsTxt(c, mb, cxm-mb.adv/2, y0+bt+U(26)+mb.cap/2, bigC)
		}
		tag := strings.TrimSpace(sp.Tag)
		if tag == "" {
			tag = "ĐÃ HẠ"
		}
		mt, _ := jpFit(tag, "sans", U(11), mw-U(12), 0.62, 800)
		xsTxt(c, mt, cxm-mt.adv/2, y1-U(13), kbLava)
		B.C = make([]byte, w*h*4)
		xsToBGRA(c, B.C)
	}
	return B
}

// ô tag bang: nền màu bang, chữ tối, góc vuông; (x, cy) = mép trái, tâm dòng
func kbChip(c *jpCanvas, tag string, col jpColor, x, cy, em float64) {
	m := jpText(tag, "sans", em*0.92, 800)
	w, h := m.adv+em*0.8, em*1.3
	xsRect(c, x, cy-h/2, x+w, cy+h/2, col, 1)
	xsTxt(c, m, x+w/2-m.adv/2, cy+m.cap/2, jpColor{0.03, 0.04, 0.05})
}

/* ---------------- chuyển động ---------------- */

const (
	kbPopDur  = 230 * time.Millisecond // ô giữa bung ra
	kbSideAt  = 150 * time.Millisecond // 2 nửa bắt đầu trượt vào (ô giữa đã bung gần xong)
	kbSideDur = 430 * time.Millisecond
	kbInDur   = kbSideAt + kbSideDur
	kbOutDur  = 340 * time.Millisecond // rời: cả bảng trượt lên trên
)

// trạng thái lúc t (tính từ lúc vào) hoặc lúc rời (sinceOut ≥ 0: tính từ lúc rời):
// scale / alpha ô giữa; độ lệch ngang 2 nửa (0 = đúng chỗ, 1 = ra hẳn ngoài) + alpha 2 nửa; up = phần trượt lên (0..1)
func kbAnim(sinceIn, sinceOut time.Duration) (cs, ca, sOff, sa, up float64) {
	if sinceOut < 0 {
		p := kpClamp(float64(sinceIn) / float64(kbPopDur))
		cs = kpEaseOutBack(p, 1.6)
		ca = kpClamp(float64(sinceIn) / float64(110*time.Millisecond))
		q := kpClamp(float64(sinceIn-kbSideAt) / float64(kbSideDur))
		sOff = 1 - kpEaseOutCubic(q)
		sa = kpClamp(float64(sinceIn-kbSideAt) / float64(200*time.Millisecond))
		return
	}
	// rời: cả bảng (3 phần cùng lúc) trượt lên trên, nhanh dần, mờ dần nửa sau
	q := kpClamp(float64(sinceOut) / float64(kbOutDur))
	up = kpEaseInCubic(q)
	fade := 1 - kpClamp((q-0.45)/0.55)
	return 1, fade, 0, fade, up
}

// ghép 3 lớp vào out (BGRA nhân trước alpha) theo chuyển động
func (B *kpBoard) frame(cs, ca, sOff, sa, up float64, out []byte) {
	for i := range out {
		out[i] = 0
	}
	dy := -int(math.Round(up * (B.cy1 + 14*B.u))) // trượt lên quá mép trên khung (cả bóng đổ)
	if sa > 0.003 {
		travelL := B.lx1 - B.lStart + kpBMX*B.u // ra hẳn khỏi khung (cả phần chừa 2 bên)
		travelR := B.rStop - B.rx0 + kpBMX*B.u
		if len(B.ramp) != B.w { // mờ dần trong phần chừa 2 bên: nửa đang trượt vào không bị cắt cứng ở mép khung
			B.ramp = make([]float64, B.w)
			m := kpBMX * B.u
			for x := range B.ramp {
				B.ramp[x] = math.Min(1, math.Min((float64(x)+0.5)/m, (float64(B.w)-float64(x)-0.5)/m))
			}
		}
		kbBlit(out, B.L, B.w, B.h, -int(math.Round(sOff*travelL)), dy, sa, B.ramp)
		kbBlit(out, B.R, B.w, B.h, int(math.Round(sOff*travelR)), dy, sa, B.ramp)
	}
	if ca > 0.003 && cs > 0.02 {
		if up > 0 { // đang trượt lên: ô giữa đi cùng 2 nửa (không phóng)
			kbBlit(out, B.C, B.w, B.h, 0, dy, ca, nil)
		} else {
			kbBlitScale(out, B.C, B.w, B.h, (B.cx0+B.cx1)/2, (B.cy0+B.cy1)/2, (B.cx1-B.cx0)/2+12*B.u, (B.cy1-B.cy0)/2+14*B.u, cs, ca)
		}
	}
}

// dán lớp lệch ngang dx, độ đậm a
func kbBlit(out, src []byte, w, h, dx, dy int, a float64, ramp []float64) {
	if a <= 0 {
		return
	}
	var colA [2048]int
	for x := 0; x < w && x < len(colA); x++ {
		v := a
		if x < len(ramp) {
			v *= ramp[x]
		}
		colA[x] = int(math.Round(math.Min(1, v) * 256))
	}
	for y := 0; y < h; y++ {
		sy := y - dy
		if sy < 0 || sy >= h {
			continue
		}
		row, srow := y*w, sy*w
		for x := 0; x < w && x < len(colA); x++ {
			sx := x - dx
			if sx < 0 || sx >= w {
				continue
			}
			A := colA[x]
			if A <= 0 {
				continue
			}
			s := src[(srow+sx)*4:]
			sa := int(s[3]) * A >> 8
			if sa == 0 {
				continue
			}
			o := out[(row+x)*4:]
			k := 255 - sa
			o[0] = byte((int(s[0])*A>>8 + int(o[0])*k/255))
			o[1] = byte((int(s[1])*A>>8 + int(o[1])*k/255))
			o[2] = byte((int(s[2])*A>>8 + int(o[2])*k/255))
			o[3] = byte(sa + int(o[3])*k/255)
		}
	}
}

// dán lớp phóng to / thu nhỏ quanh (cx, cy) với tỉ lệ s (lấy mẫu song tuyến), độ đậm a
func kbBlitScale(out, src []byte, w, h int, cx, cy, hw, hh, s, a float64) {
	if s <= 0 {
		return
	}
	// chỉ duyệt vùng ô giữa (± bóng) sau khi phóng
	x0 := int(math.Max(0, math.Floor(cx-hw*s)))
	x1 := int(math.Min(float64(w), math.Ceil(cx+hw*s)))
	y0 := int(math.Max(0, math.Floor(cy-hh*s)))
	y1 := int(math.Min(float64(h), math.Ceil(cy+hh*s)))
	for y := y0; y < y1; y++ {
		fy := cy + (float64(y)+0.5-cy)/s - 0.5
		iy := int(math.Floor(fy))
		ty := fy - float64(iy)
		if iy < -1 || iy >= h {
			continue
		}
		for x := x0; x < x1; x++ {
			fx := cx + (float64(x)+0.5-cx)/s - 0.5
			ix := int(math.Floor(fx))
			tx := fx - float64(ix)
			if ix < -1 || ix >= w {
				continue
			}
			var p [4]float64
			sample := func(xx, yy int, wt float64) {
				if xx < 0 || yy < 0 || xx >= w || yy >= h || wt == 0 {
					return
				}
				q := src[(yy*w+xx)*4:]
				p[0] += float64(q[0]) * wt
				p[1] += float64(q[1]) * wt
				p[2] += float64(q[2]) * wt
				p[3] += float64(q[3]) * wt
			}
			sample(ix, iy, (1-tx)*(1-ty))
			sample(ix+1, iy, tx*(1-ty))
			sample(ix, iy+1, (1-tx)*ty)
			sample(ix+1, iy+1, tx*ty)
			sa := p[3] * a
			if sa < 0.5 {
				continue
			}
			o := out[(y*w+x)*4:]
			k := 1 - sa/255
			o[0] = byte(math.Min(255, p[0]*a+float64(o[0])*k))
			o[1] = byte(math.Min(255, p[1]*a+float64(o[1])*k))
			o[2] = byte(math.Min(255, p[2]*a+float64(o[2])*k))
			o[3] = byte(math.Min(255, sa+float64(o[3])*k))
		}
	}
}

/* ---------------- 12/12 23:20: nhiều lượt hạ gục → tối đa 3 bảng xếp chồng ----------------
   Bảng cũ nhất ở trên cùng, bảng mới nhất ở dưới cùng. Từ 2 bảng trở lên: mọi bảng thu nhỏ còn 85% (thu mượt, neo mép trên).
   Bảng đứng đủ 5 giây thì trượt lên và mờ đi; rời xong thì các bảng bên dưới trượt lên lấp chỗ.
   Đang đủ 3 bảng mà còn lượt chờ → bảng cũ nhất rời sớm sau 1,5 giây. 2 lượt vào liền nhau cách nhau 280 ms. */

const (
	kbMaxShow = 3
	kbStackK  = 0.85
	kbGapU    = 6.0 // khoảng cách giữa 2 bảng (đơn vị gốc)
	kbStagger = 280 * time.Millisecond
	kbEarly   = 1500 * time.Millisecond
)

type kbSlot struct {
	B           *kpBoard
	in, out     time.Time
	yTop, yTgt  float64 // mép trên bảng (toạ độ màn hình)
	scale, sTgt float64
	lastT       time.Time
	// kết quả tính cho hình hiện tại
	cs, ca, so, sa, up float64
	key                [7]float64
	keyOK              bool
}

// đích vị trí: xếp từ trên xuống theo cỡ đích (bảng đang rời vẫn giữ chỗ tới khi rời xong)
func kbLayout(list []*kbSlot, top0, boardH, gap float64) {
	y := top0
	for _, s := range list {
		s.yTgt = y
		y += s.sTgt*boardH + gap
	}
}

// bỏ bảng đã rời xong; bắt đầu rời khi hết giờ (hoặc nhường chỗ); trả danh sách còn lại
func kbStackPrune(list []*kbSlot, queued int, now time.Time) []*kbSlot {
	keep := list[:0]
	for _, s := range list {
		if !s.out.IsZero() && now.Sub(s.out) >= kbOutDur {
			continue
		}
		keep = append(keep, s)
	}
	for i, s := range keep {
		if !s.out.IsZero() {
			continue
		}
		shown := now.Sub(s.in) - kbInDur
		if shown >= kpShow || (i == 0 && queued > 0 && len(keep) >= kbMaxShow && shown >= kbEarly) {
			s.out = now
		}
	}
	return keep
}

// có thêm được bảng mới không (dưới 3 bảng, cách lượt trước đủ lâu)
func kbCanAdd(list []*kbSlot, lastIn, now time.Time) bool {
	return len(list) < kbMaxShow && now.Sub(lastIn) >= kbStagger
}

// thêm bảng mới vào dưới cùng; từ 2 bảng trở lên thì mọi bảng thu về 85%
func kbStackAdd(list []*kbSlot, s *kbSlot, now time.Time, top0, boardH, gap float64) []*kbSlot {
	s.in, s.scale, s.sTgt = now, 1, 1
	if len(list) > 0 {
		s.scale, s.sTgt = kbStackK, kbStackK
		for _, o := range list {
			o.sTgt = kbStackK
		}
	}
	list = append(list, s)
	kbLayout(list, top0, boardH, gap)
	s.yTop = s.yTgt
	return list
}

// tính chuyển động lúc now cho từng bảng (trượt dọc / thu nhỏ mượt + hiệu ứng vào / rời); trả true nếu bảng cần vẽ lại
func kbStackTick(list []*kbSlot, now time.Time, top0, boardH, gap float64) {
	kbLayout(list, top0, boardH, gap)
	for _, s := range list {
		dt := 0.025
		if !s.lastT.IsZero() {
			dt = math.Min(0.2, now.Sub(s.lastT).Seconds())
		}
		s.lastT = now
		f := 1 - math.Exp(-dt*16)
		s.yTop += (s.yTgt - s.yTop) * f
		if math.Abs(s.yTgt-s.yTop) < 0.4 {
			s.yTop = s.yTgt
		}
		s.scale += (s.sTgt - s.scale) * f
		if math.Abs(s.sTgt-s.scale) < 0.003 {
			s.scale = s.sTgt
		}
		if s.out.IsZero() {
			s.cs, s.ca, s.so, s.sa, s.up = kbAnim(now.Sub(s.in), -1)
		} else {
			s.cs, s.ca, s.so, s.sa, s.up = kbAnim(0, now.Sub(s.out))
		}
	}
}

// khoá trạng thái để biết hình có đổi không (đứng yên thì không ghép / đặt lại)
func (s *kbSlot) stateKey() [7]float64 {
	r := func(v, q float64) float64 { return math.Round(v*q) / q }
	return [7]float64{r(s.cs, 400), r(s.ca, 255), r(s.so, 1000), r(s.sa, 255), r(s.up, 1000), r(s.scale, 1000), math.Round(s.yTop)}
}

// ghép hình bảng (đã thu nhỏ theo scale, neo giữa mép trên bảng) vào out; tmp = bộ đệm tạm cùng cỡ
func (s *kbSlot) render(out, tmp []byte) {
	B := s.B
	if math.Abs(s.scale-1) < 0.004 {
		B.frame(s.cs, s.ca, s.so, s.sa, s.up, out)
		return
	}
	B.frame(s.cs, s.ca, s.so, s.sa, s.up, tmp)
	for i := range out {
		out[i] = 0
	}
	ax, ay := float64(B.w)/2, kpBMY*B.u
	kbBlitScale(out, tmp, B.w, B.h, ax, ay, float64(B.w)/2, float64(B.h), s.scale, 1)
}
