package main

// z200 (14/12, chủ server chọn MẪU E "Vòng lục giác tiến độ") · z202: dùng chung cho mọi popup thông báo dưới đáy màn hình.
// Vẽ bằng code theo tông xanh ngọc của các ô trạng thái trong game:
//   Trái: ô lục giác — viền sáng chạy quanh (bắt đầu ở đỉnh, theo chiều kim đồng hồ): khung tự nuôi = % lớn; thông báo = thời gian
//   còn lại trước khi tự ẩn (cạn dần) / thời gian đã chờ game (đầy dần) / thời gian phải đứng yên (cạn dần). Giữa ô: số to (92%,
//   0:12, 00:25) hoặc biểu tượng (✓ ✕ ! i, chiếc lá) + chữ nhỏ bên dưới.
//   Phải: tiêu đề to · dòng trạng thái (chấm màu + chữ) │ số người đang chơi · dòng nội dung / nhắc.
//   z201: không có lớp nền tối sau khung — chỉ bóng tối mềm ôm sát từng chữ / biểu tượng cho dễ đọc trên nền sáng.
//   z203 (14/12 17:32, chủ server): BỎ ô lục giác + viền chạy + chữ nhỏ trong ô. Bên trái chỉ còn SỐ to (khung tự nuôi: 89%;
//   thông báo: số giây đang chờ / phải đứng yên) hoặc biểu tượng to (✓ ✕ ! i), cao đúng bằng khối 3 dòng chữ bên phải.
// Phần tĩnh (chữ, rãnh lục giác, tham số từng điểm ảnh của viền) dựng 1 lần cho mỗi nội dung; mỗi khung hình chỉ chép phần tĩnh,
// tô đoạn viền sáng + giữa ô rồi đưa lên cửa sổ. Không gọi Windows (xem trước được trên máy khác): chữ lấy qua jpText.

import (
	"math"
	"strconv"
	"strings"
)

// cỡ khung (đơn vị vẽ). 1 đơn vị ≈ 1 điểm ảnh khi khung cũ rộng 700 (màn 2560×1440 của chủ server)
const ovEW, ovEH = 640.0, 150.0

// lề: mẫu E (vẽ trên khung 700 × 124) dời vào trong để quầng sáng / bóng chữ không bị cắt ở mép cửa sổ
const ovEOX, ovEOY = 14.0, 13.0

var (
	eCyan  = jpColor{143.0 / 255, 232.0 / 255, 240.0 / 255}
	eWhite = jpColor{236.0 / 255, 250.0 / 255, 250.0 / 255}
	eDim   = jpColor{40.0 / 255, 86.0 / 255, 92.0 / 255}
	eFill  = jpColor{12.0 / 255, 38.0 / 255, 44.0 / 255}
	eMut   = jpColor{178.0 / 255, 214.0 / 255, 218.0 / 255}
	eNote  = jpColor{150.0 / 255, 196.0 / 255, 202.0 / 255}
	eYel   = jpColor{1, 214.0 / 255, 102.0 / 255}
	eRed   = jpColor{1, 112.0 / 255, 100.0 / 255}
)

// màu theo loại: chấm trạng thái · chữ trạng thái · màu nhấn (viền sáng / biểu tượng / chữ nhỏ trong ô)
func eKindColors(kind string) (dot, pill, acc jpColor) {
	switch kind {
	case "ok":
		return jpColor{120.0 / 255, 1, 150.0 / 255}, jpColor{205.0 / 255, 1, 215.0 / 255}, jpColor{120.0 / 255, 240.0 / 255, 170.0 / 255}
	case "bad":
		return jpColor{1, 90.0 / 255, 90.0 / 255}, jpColor{1, 190.0 / 255, 190.0 / 255}, jpColor{1, 100.0 / 255, 100.0 / 255}
	case "warn":
		return jpColor{1, 190.0 / 255, 80.0 / 255}, jpColor{1, 225.0 / 255, 170.0 / 255}, jpColor{1, 190.0 / 255, 80.0 / 255}
	}
	return eCyan, jpColor{200.0 / 255, 244.0 / 255, 248.0 / 255}, eCyan
}

// eSpec: phần tĩnh của khung
type eSpec struct {
	Title   string
	TitleEm float64 // 0 = 32
	Pill    string
	DotC    jpColor
	PillC   jpColor
	Acc     jpColor // viền sáng + biểu tượng + chữ nhỏ trong ô
	Info    string  // dòng 2 sau vạch (rỗng = không ghi) — z202: khung tự nuôi = trạng thái dừng tăng trưởng
	InfoIco string  // "" · "pause" · "person"
	InfoC   jpColor
	Msg     string  // dòng 3: "\x01" phần sau tô vàng · "\x02" phần sau tô đỏ
	MsgEm   float64 // 0 = 13.5
	MsgC    jpColor
	Swap    bool   // z203 (14/12, chủ server): khung tự nuôi đổi chỗ 2 dòng — dòng 2 (sau vạch) = Msg, dòng 3 = Info (kèm biểu tượng)
	LeadT   string // z203: mẫu số bên trái để chừa chỗ (chữ số → "0", vd "00", "0:00"); rỗng = biểu tượng
	LeadS   string // z203: số mũ cạnh số ("%", "s")
	LeadI   string // z203: biểu tượng bên trái khi không có số (v x ! i leaf) — để chừa đúng chỗ
}

func (s eSpec) key() string {
	f := func(c jpColor) string {
		return strconv.Itoa(int(c[0]*255)) + "," + strconv.Itoa(int(c[1]*255)) + "," + strconv.Itoa(int(c[2]*255))
	}
	return s.Title + "|" + strconv.FormatFloat(s.TitleEm, 'f', 1, 64) + "|" + s.Pill + "|" + f(s.DotC) + "|" + f(s.PillC) + "|" + f(s.Acc) + "|" +
		s.Info + "|" + s.InfoIco + "|" + f(s.InfoC) + "|" + s.Msg + "|" + strconv.FormatFloat(s.MsgEm, 'f', 1, 64) + "|" + f(s.MsgC) + "|" + strconv.FormatBool(s.Swap) + "|" + s.LeadT + "|" + s.LeadS + "|" + s.LeadI
}

// eDyn: phần đổi theo thời gian (vẽ mỗi khung hình)
type eDyn struct {
	Ring float64 // 0..1 phần viền sáng
	Big  string  // chữ to giữa ô; rỗng = vẽ biểu tượng Icon
	Sup  string  // chữ nhỏ cạnh số ("%")
	Cap  string  // chữ nhỏ dưới
	Icon string  // v · x · ! · i · leaf
}

type eBase struct {
	w, h       int
	u          float64
	base, work []float32
	ico        jpColor // màu nhấn: biểu tượng / dấu "%" bên trái
	// z203: ô bên trái (không còn lục giác): mép trái · đỉnh chữ hoa tiêu đề · chân dòng chữ thứ 3 · cỡ số to / số mũ · cỡ biểu tượng
	lx, top, bot, bigEm, supEm, ik, icx float64
	outKey                         string // khung đã đổi sang BGRA cho giá trị bên trái đang hiện → khung hình sau chỉ chép lại
	outC                           []byte
}

func eBuild(sp eSpec, w, h int) *eBase {
	u := float64(w) / ovEW
	U := func(v float64) float64 { return v * u }
	X := func(v float64) float64 { return U(ovEOX + v) }
	Y := func(v float64) float64 { return U(ovEOY + v) }
	b := &eBase{w: w, h: h, u: u, ico: sp.Acc}
	c := &jpCanvas{w, h, make([]float32, w*h*4)}

	// 1) z203 (14/12 17:32, chủ server): bỏ ô lục giác + chữ nhỏ trong ô — bên trái chỉ còn SỐ (vd 89%) hoặc biểu tượng,
	// cao đúng bằng khối 3 dòng chữ bên phải: từ đỉnh chữ hoa của tiêu đề tới chân dòng thứ 3.
	tem := sp.TitleEm
	if tem <= 0 {
		tem = 32
	}
	capT := U(tem) * 0.7
	if m := jpText("H", "sans", U(tem), 800); m != nil && m.cap > 0 {
		capT = m.cap
	}
	b.top, b.bot = Y(52)-capT, Y(98)
	hh := b.bot - b.top
	b.bigEm = hh / 0.7
	if pr := jpText("0", "sans", U(100), 800); pr != nil && pr.cap > 0 {
		b.bigEm = U(100) * hh / pr.cap
	}
	b.supEm = b.bigEm * 0.42
	b.lx = X(2)
	slot := 0.55 * hh
	if sp.LeadT == "" { // biểu tượng: cao đúng bằng khối chữ, chỗ chừa tối thiểu 0,55 chiều cao (biểu tượng hẹp như ! i nằm giữa)
		bx := eIcoBox(sp.LeadI)
		b.ik = hh / bx[1]
		slot = math.Max(slot, bx[0]*b.ik)
		b.icx = b.lx + slot/2
	} else { // chỗ cho số: đo theo mẫu (chữ số đều nhau) → số đổi giá trị chữ bên phải không xê dịch
		if m := jpText(sp.LeadT, "sans", b.bigEm, 800); m != nil {
			slot = m.adv
		}
		if sp.LeadS != "" {
			if m := jpText(sp.LeadS, "sans", b.supEm, 800); m != nil {
				slot += U(3) + m.adv
			}
		}
	}

	// 2) chữ bên phải (bóng tối ôm sát chữ) — bắt đầu ngay sau ô số
	tx, right := b.lx+slot+U(22), X(612)
	if sp.LeadT != "" { // z228 (15/12 01:40, chủ server): gạch đứng màu trắng ngăn giữa SỐ và khối chữ
		bx, bw := b.lx+slot+U(15), math.Max(2, U(2.2))
		tx = bx + bw + U(15)
		ovShadowed(c, U(2.6), 0.9, func(t *jpCanvas) { xsRect(t, bx, b.top, bx+bw, b.bot, eWhite, 1) })
	}
	title := sp.Title
	if strings.TrimSpace(title) == "" {
		title = "VIET NAM ULTRA"
	}
	nm, _ := jpFit(title, "sans", U(tem), right-tx, 0.55, 800)
	ovShadowed(c, U(3.2), 0.95, func(t *jpCanvas) { xsTxt(t, nm, tx, Y(52), eWhite) })
	x := tx
	ovShadowed(c, U(2.6), 0.92, func(t *jpCanvas) {
		if sp.Pill != "" {
			ksPolyFill(t, kpPoly(ovEll(x+U(4.5), Y(70.5), U(4.5), U(4.5))), func(float64, float64) jpColor { return sp.DotC })
			mp, _ := jpFit(sp.Pill, "sans", U(15), right-x-U(15), 0.7, 800)
			xsTxt(t, mp, x+U(15), Y(76), sp.PillC)
			x += U(15) + mp.adv + U(14)
		}
		if sp.Swap { // z203: dòng 2 = ghi chú (cỡ / độ đậm của dòng 2, giữ màu của ghi chú)
			if m := strings.TrimSpace(sp.Msg); m != "" {
				if sp.Pill != "" {
					xsRect(t, x, Y(64), x+math.Max(1, U(1)), Y(78), jpColor{120.0 / 255, 170.0 / 255, 176.0 / 255}, 1)
					x += U(14)
				}
				eRichW(t, m, x, Y(76), U(15), right-x, sp.MsgC, 700)
			}
			return
		}
		if sp.Info != "" {
			if sp.Pill != "" {
				xsRect(t, x, Y(64), x+math.Max(1, U(1)), Y(78), jpColor{120.0 / 255, 170.0 / 255, 176.0 / 255}, 1)
				x += U(14)
			}
			switch sp.InfoIco {
			case "person":
				ovPerson(t, x+U(2), Y(75), U(10), sp.InfoC)
				x += U(15)
			case "pause": // 2 vạch đứng = đang dừng
				xsRect(t, x, Y(65), x+U(3.2), Y(76), sp.InfoC, 1)
				xsRect(t, x+U(6), Y(65), x+U(9.2), Y(76), sp.InfoC, 1)
				x += U(15)
			}
			mpl, _ := jpFit(sp.Info, "sans", U(15), right-x, 0.7, 700)
			xsTxt(t, mpl, x, Y(76), sp.InfoC)
		}
	})
	if sp.Swap { // z203: dòng 3 = trạng thái dừng tăng trưởng (cỡ của dòng 3, giữ màu + biểu tượng)
		if sp.Info != "" {
			ovShadowed(c, U(2.4), 0.92, func(t *jpCanvas) {
				k, x3 := 13.5/15.0, tx
				switch sp.InfoIco {
				case "person":
					ovPerson(t, x3+U(2*k), Y(97), U(10*k), sp.InfoC)
					x3 += U(15 * k)
				case "pause":
					xsRect(t, x3, Y(98-11*k), x3+U(3.2*k), Y(98), sp.InfoC, 1)
					xsRect(t, x3+U(6*k), Y(98-11*k), x3+U(9.2*k), Y(98), sp.InfoC, 1)
					x3 += U(15 * k)
				}
				m3, _ := jpFit(sp.Info, "sans", U(13.5), right-x3, 0.7, 600)
				xsTxt(t, m3, x3, Y(98), sp.InfoC)
			})
		}
	} else if strings.TrimSpace(sp.Msg) != "" {
		em := sp.MsgEm
		if em <= 0 {
			em = 13.5
		}
		my := 98.0
		if em > 16 { // z224: chữ to (bảng hỏi Y / N) → hạ dòng xuống cho khỏi đè lên dòng 2
			my = 98 + (em-14.5)*0.8
		}
		ovShadowed(c, U(2.4), 0.92, func(t *jpCanvas) { eRich(t, sp.Msg, tx, Y(my), U(em), right-tx, sp.MsgC) })
	}
	// z217 (14/12 22:40, chủ server: "popup ở dưới đáy màn hình chỗ thông tin khủng long đang bị lệch sang trái"): cửa sổ khung đã đặt
	// giữa màn hình, nhưng số + 3 dòng chữ vẽ canh trái trong khung rộng cố định → chữ ngắn thì cả khối lệch trái. Đo mép phải của chữ
	// thật rồi dời cả khối (số bên trái + chữ) vào đúng giữa khung. Áp cho mọi popup dưới đáy (cùng mẫu E).
	if dx := eCenterDX(c, b.lx); dx != 0 {
		eShiftX(c, dx)
		b.lx += float64(dx)
		if b.icx != 0 {
			b.icx += float64(dx)
		}
	}
	b.base = c.p
	b.work = make([]float32, len(c.p))
	return b
}

// eCenterDX: số điểm ảnh dời sang phải (âm = sang trái) để khối từ mép trái ô số (lx) tới mép phải chữ rõ (alpha > 0,25, bỏ bóng mờ)
// nằm giữa khung. Không có chữ → 0. Không cho khối tràn ra ngoài khung.
func eCenterDX(c *jpCanvas, lx float64) int {
	right := -1
	for x := c.w - 1; x >= 0 && right < 0; x-- {
		for y := 0; y < c.h; y++ {
			if c.p[(y*c.w+x)*4+3] > 0.25 {
				right = x
				break
			}
		}
	}
	if right < 0 {
		return 0
	}
	dx := int(math.Round(float64(c.w)/2 - (lx+float64(right+1))/2))
	if lo := 2 - int(lx); dx < lo {
		dx = lo
	}
	if hi := c.w - 3 - right; dx > hi {
		dx = hi
	}
	return dx
}

// eShiftX: dời cả ảnh sang ngang dx điểm ảnh (phần trống để trong suốt)
func eShiftX(c *jpCanvas, dx int) {
	if dx == 0 || dx >= c.w || -dx >= c.w {
		return
	}
	row := c.w * 4
	for y := 0; y < c.h; y++ {
		r := c.p[y*row : (y+1)*row]
		if dx > 0 {
			copy(r[dx*4:], r[:row-dx*4])
			for i := 0; i < dx*4; i++ {
				r[i] = 0
			}
		} else {
			d := -dx * 4
			copy(r, r[d:])
			for i := row - d; i < row; i++ {
				r[i] = 0
			}
		}
	}
}

// frame: phần tĩnh + số / biểu tượng bên trái → ảnh BGRA (nhân trước alpha).
// z203: phần bên trái chỉ đổi khi giá trị đổi (vd 89 → 90, đếm ngược mỗi giây) → vẽ lại + đổi BGRA lúc đó, còn lại chỉ chép ảnh đã có.
func (b *eBase) frame(d eDyn, out []byte) {
	key := d.Big + "\x00" + d.Sup + "\x00" + d.Icon
	if b.outKey == key && len(b.outC) == len(out) {
		copy(out, b.outC)
		return
	}
	copy(b.work, b.base)
	c := &jpCanvas{b.w, b.h, b.work}
	U := func(v float64) float64 { return v * b.u }
	ovShadowed(c, U(3.4), 0.95, func(t *jpCanvas) {
		if d.Big != "" {
			mn := jpText(d.Big, "sans", b.bigEm, 800)
			if mn == nil {
				return
			}
			xsTxt(t, mn, b.lx, b.bot, eWhite)
			if d.Sup != "" {
				if mp := jpText(d.Sup, "sans", b.supEm, 800); mp != nil {
					xsTxt(t, mp, b.lx+mn.adv+U(3), b.top+mp.cap, b.ico) // số mũ: đỉnh ngang đỉnh chữ số
				}
			}
			return
		}
		ic := d.Icon
		if ic == "" {
			ic = "i"
		}
		bx := eIcoBox(ic)
		k := (b.bot - b.top) / bx[1]
		cx := b.icx
		if cx == 0 {
			cx = b.lx + bx[0]*k/2
		}
		eIcon(t, ic, cx-bx[2]*k, (b.top+b.bot)/2-bx[3]*k, k, b.ico)
	})
	if len(b.outC) != len(out) {
		b.outC = make([]byte, len(out))
	}
	xsToBGRA(c, b.outC)
	b.outKey = key
	copy(out, b.outC)
}

// eIcoBox: khung mực của biểu tượng ở k = 1 (rộng, cao, lệch tâm x, lệch tâm y) — đo trên eIcon
func eIcoBox(ic string) [4]float64 {
	switch ic {
	case "v":
		return [4]float64{32, 25, 0, 0.5}
	case "x":
		return [4]float64{26, 26, 0, 0}
	case "!":
		return [4]float64{8, 33, 0, -0.5}
	case "leaf":
		return [4]float64{46, 32, 3, 0}
	}
	return [4]float64{8, 32, 0, 0} // i
}

// eIcon: biểu tượng (khung ~40 × 40 đơn vị quanh tâm, k = cỡ) (khung 40 × 40 đơn vị quanh tâm)
func eIcon(c *jpCanvas, ic string, cx, cy, k float64, col jpColor) {
	P := func(x, y float64) [2]float64 { return [2]float64{cx + x*k, cy + y*k} }
	wd := 6.5 * k
	switch ic {
	case "v":
		ovStroke(c, [][2]float64{P(-13, 1), P(-4, 10), P(13, -9)}, wd, col, 1, 0)
	case "x":
		ovStroke(c, [][2]float64{P(-10, -10), P(10, 10)}, wd, col, 1, 0)
		ovStroke(c, [][2]float64{P(10, -10), P(-10, 10)}, wd, col, 1, 0)
	case "!":
		ovStroke(c, [][2]float64{P(0, -14), P(0, 4)}, wd, col, 1, 0)
		ksPolyFill(c, kpPoly(ovEll(cx, cy+12*k, 3.8*k, 3.8*k)), func(float64, float64) jpColor { return col })
	case "leaf":
		ksPolyFill(c, kpPoly(ovLeafPts(cx, cy+2*k, 24*k)), func(float64, float64) jpColor { return jpColor{214.0 / 255, 250.0 / 255, 250.0 / 255} })
		ovStroke(c, ovLeafVein(cx, cy+2*k, 24*k), 2*k, eFill, 1, 0)
	default: // i
		ksPolyFill(c, kpPoly(ovEll(cx, cy-12*k, 3.8*k, 3.8*k)), func(float64, float64) jpColor { return col })
		ovStroke(c, [][2]float64{P(0, -3), P(0, 13)}, wd, col, 1, 0)
	}
}

// eRich: 1 dòng chữ nhiều màu ("\x01" phần sau vàng · "\x02" phần sau đỏ), thu nhỏ tới 72% cho vừa, vẫn dài thì cắt "…"
func eRich(c *jpCanvas, s string, x, b, em, avail float64, col jpColor) {
	eRichW(c, s, x, b, em, avail, col, 600)
}

func eRichW(c *jpCanvas, s string, x, b, em, avail float64, col jpColor, wt int) {
	type seg struct {
		t string
		c jpColor
	}
	var ss []seg
	cur, cc := "", col
	for _, r := range s {
		switch r {
		case '\x01', '\x02':
			if cur != "" {
				ss = append(ss, seg{cur, cc})
			}
			cur = ""
			if r == '\x01' {
				cc = eYel
			} else {
				cc = eRed
			}
		default:
			cur += string(r)
		}
	}
	if cur != "" {
		ss = append(ss, seg{cur, cc})
	}
	measure := func(e float64) ([]*jpMask, float64) {
		ms := make([]*jpMask, len(ss))
		tw := 0.0
		for i, g := range ss {
			ms[i] = jpText(g.t, "sans", e, wt)
			tw += ms[i].adv
		}
		return ms, tw
	}
	ms, tw := measure(em)
	if tw > avail && tw > 0 {
		e2 := math.Max(em*0.72, em*avail/tw*0.98)
		ms, tw = measure(e2)
		em = e2
	}
	for tw > avail && len(ss) > 0 { // vẫn dài: cắt bớt chữ cuối, thêm "…"
		l := len(ss) - 1
		rs := []rune(strings.TrimSuffix(ss[l].t, "…"))
		if len(rs) <= 1 {
			ss = ss[:l]
		} else {
			ss[l].t = strings.TrimSpace(string(rs[:len(rs)-1])) + "…"
		}
		ms, tw = measure(em)
	}
	for i, g := range ss {
		xsTxt(c, ms[i], x, b, g.c)
		x += ms[i].adv
	}
}

// ---- khung TỰ NUÔI: dữ liệu ovJP → mẫu E ----
// frozen: 1 = đang có lệnh dừng tăng trưởng · 0 = chưa · < 0 = chưa biết (không ghi)
func ovEFrom(sp jpSpec, dy jpDyn, frozen int) (eSpec, eDyn) {
	name := strings.TrimSpace(sp.Title)
	if i := strings.LastIndex(name, " · "); i > 0 {
		name = strings.TrimSpace(name[:i])
	}
	if name == "" {
		name = "TỰ ĐỘNG NUÔI"
	}
	dot, pill, _ := eKindColors(sp.Kind)
	if sp.Kind == "" || sp.Kind == "ok" {
		dot, pill = jpColor{120.0 / 255, 1, 150.0 / 255}, jpColor{205.0 / 255, 1, 215.0 / 255}
	}
	pct := -1.0
	if dy.Bar >= 0 {
		pct = math.Max(0, math.Min(100, dy.Bar*100))
	}
	note := sp.Msg
	if i := strings.Index(note, "\x01"); i >= 0 { // phần số người chơi (đã có ở dòng 2)
		note = note[:i]
	}
	note = strings.TrimSpace(strings.TrimRight(strings.TrimSpace(note), "·"))
	// z204 (14/12 17:41, chủ server): bỏ dòng "Còn X% nữa là trưởng thành" / "Đã trưởng thành" — số % to bên trái đã đủ
	es := eSpec{Title: name, Pill: sp.Pill, DotC: dot, PillC: pill, Acc: eCyan, Msg: note, MsgEm: 13.5, MsgC: eNote, Swap: true}
	// z202 (14/12, chủ server): bỏ số người đang chơi → trạng thái DỪNG TĂNG TRƯỞNG của con đang chơi
	switch {
	case frozen > 0:
		es.Info, es.InfoIco, es.InfoC = "Đang có lệnh dừng tăng trưởng", "pause", jpColor{1, 214.0 / 255, 140.0 / 255}
	default: // z206 (14/12 17:50, chủ server): luôn hiện dòng này — chưa nhận được tin từ trang (vừa mở app) thì coi như chưa có lệnh dừng
		es.Info, es.InfoC = "Chưa có lệnh dừng tăng trưởng", eMut
	}
	ed := eDyn{Icon: "leaf"}
	es.LeadI = "leaf"
	if pct >= 0 { // z203: chỉ còn số % (bỏ chữ ĐANG LỚN / TRƯỞNG THÀNH)
		v := strconv.Itoa(int(math.Floor(pct + 1e-6)))
		ed.Big, ed.Sup, ed.Icon = v, "%", ""
		es.LeadT, es.LeadS, es.LeadI = eZero(v), "%", ""
	}
	return es, ed
}

// ---- popup THÔNG BÁO dưới đáy: dữ liệu popJP → mẫu E ----
// trạng thái: 0 thông báo thường (viền cạn dần tới lúc tự ẩn) · 1 đang chờ game (đầy dần) · 2 đang đứng yên (cạn dần)
// · 3 đứng yên xong, chờ game · 4 popup chào lúc mở app
func popEFrom(sp jpSpec, dy jpDyn, state int) (eSpec, eDyn) {
	kind := sp.Kind
	switch sp.Tint {
	case "red":
		kind = "bad"
	case "amber":
		kind = "warn"
	}
	dot, pill, acc := eKindColors(kind)
	es := eSpec{Title: sp.Title, TitleEm: 29, Pill: sp.Pill, DotC: dot, PillC: pill, Acc: acc, Msg: sp.Msg, MsgEm: 14.5,
		MsgC: jpColor{214.0 / 255, 234.0 / 255, 236.0 / 255}}
	// z203 (14/12 17:32, chủ server): bỏ ô lục giác + chữ nhỏ (ĐANG CHỜ / ĐỨNG YÊN / CHỜ GAME / 6s) — bên trái chỉ còn số giây
	// (đang chờ game: đếm lên · đang đứng yên: đếm ngược) hoặc biểu tượng to (✓ ✕ ! i), cao bằng khối 3 dòng chữ
	ed := eDyn{}
	if state == 0 && strings.HasSuffix(dy.Big, "%") { // z220: bảng hỏi THẺ LỚN 88% — số % lớn bên trái
		state = 9
	}
	switch state {
	case 9:
		ed.Big, ed.Sup = strings.TrimSuffix(dy.Big, "%"), "%"
		es.MsgEm = 21 // z222 (chủ server): dòng "NHẤN Y / N" phải to, dễ đọc
		es.MsgC = jpColor{1, 0.33, 0.33} // chủ server: chữ đỏ cho dễ nhìn
		es.LeadT, es.LeadS = eZero(ed.Big), ed.Sup
	case 1, 2:
		if n, ok := eSecs(dy.Big); ok {
			if n < 100 {
				ed.Big, ed.Sup = eTwo(n), "s"
			} else {
				ed.Big = strconv.Itoa(n/60) + ":" + eTwo(n%60)
			}
		} else {
			ed.Big = strings.TrimSpace(dy.Big)
		}
		es.LeadT, es.LeadS = eZero(ed.Big), ed.Sup
		if ed.Big == "" {
			ed.Icon, es.LeadT, es.LeadS = "!", "", ""
		}
		es.LeadI = ed.Icon
	case 3, 4:
		ed.Icon = "v"
		if state == 4 {
			es.Msg = ""
		}
	default:
		ed.Icon = sp.Icon
		if ed.Icon == "" {
			ed.Icon = "i"
		}
	}
	if ed.Big == "" {
		es.LeadI = ed.Icon
	}
	return es, ed
}

// eZero: chữ số → "0" (đo chỗ cho số: chữ số rộng đều nhau)
func eZero(s string) string {
	r := []rune(s)
	for i, c := range r {
		if c >= '0' && c <= '9' {
			r[i] = '0'
		}
	}
	return string(r)
}

func eTwo(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

// eSecs: "00:25" / "0:05" / "6s" → số giây
func eSecs(s string) (int, bool) {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, ':'); i > 0 {
		m, e1 := strconv.Atoi(s[:i])
		x, e2 := strconv.Atoi(s[i+1:])
		return m*60 + x, e1 == nil && e2 == nil
	}
	n, err := strconv.Atoi(strings.TrimSuffix(s, "s"))
	return n, err == nil
}

// eRenderOnce: dựng + vẽ 1 khung (xem trước / thử)
func eRenderOnce(s eSpec, d eDyn, w, h int) []byte {
	b := eBuild(s, w, h)
	out := make([]byte, w*h*4)
	b.frame(d, out)
	return out
}

// lục giác đỉnh nhọn ở trên, các đỉnh theo chiều kim đồng hồ (bắt đầu ở đỉnh trên) — đúng chiều điểm của kpPoly
func ovHexPts(cx, cy, R float64) [][2]float64 {
	p := make([][2]float64, 6)
	for i := 0; i < 6; i++ {
		a := (-90 + 60*float64(i)) * math.Pi / 180
		p[i] = [2]float64{cx + R*math.Cos(a), cy + R*math.Sin(a)}
	}
	return p
}

func ovEll(cx, cy, rx, ry float64) [][2]float64 {
	p := make([][2]float64, 32)
	for i := range p {
		t := 2 * math.Pi * float64(i) / 32
		p[i] = [2]float64{cx + rx*math.Cos(t), cy + ry*math.Sin(t)}
	}
	return p
}

// chiếc lá hình thấu kính nhọn 2 đầu, nghiêng 35° (chiều điểm theo kpPoly)
func ovLeafPts(cx, cy, s float64) [][2]float64 {
	a := -35 * math.Pi / 180
	var q [][2]float64
	for k := 0; k <= 40; k++ { // mép trên: x từ -1 tới 1 (y âm) — chiều kim đồng hồ trên màn hình
		x := -1 + float64(k)/20
		q = append(q, [2]float64{x, -0.42 * (1 - x*x)})
	}
	for k := 1; k < 40; k++ { // mép dưới: x từ 1 về -1
		x := 1 - float64(k)/20
		q = append(q, [2]float64{x, 0.42 * (1 - x*x)})
	}
	out := make([][2]float64, len(q))
	for i, v := range q {
		out[i] = [2]float64{cx + s*(v[0]*math.Cos(a)-v[1]*math.Sin(a)), cy + s*(v[0]*math.Sin(a)+v[1]*math.Cos(a))}
	}
	return out
}

func ovLeafVein(cx, cy, s float64) [][2]float64 {
	a := -35 * math.Pi / 180
	return [][2]float64{{cx - s*0.85*math.Cos(a), cy - s*0.85*math.Sin(a)}, {cx + s*1.25*math.Cos(a), cy + s*1.25*math.Sin(a)}}
}

// biểu tượng người: đầu tròn + vai (nửa hình tròn); (x, y) = tâm dưới, s = cao
func ovPerson(c *jpCanvas, x, y, s float64, col jpColor) {
	ksPolyFill(c, kpPoly(ovEll(x, y-s*0.68, s*0.32, s*0.32)), func(float64, float64) jpColor { return col })
	var p [][2]float64
	cx, cy, r := x, y+s*0.31, s*0.62
	for k := 0; k <= 16; k++ { // nửa trên: góc 180° → 360° (theo chiều kim đồng hồ trên màn hình)
		t := math.Pi + math.Pi*float64(k)/16
		p = append(p, [2]float64{cx + r*math.Cos(t), cy + r*math.Sin(t)})
	}
	ksPolyFill(c, kpPoly(p), func(float64, float64) jpColor { return col })
}

// ovStroke: đường gấp khúc dày wd (đầu / chỗ gấp tròn), khử răng cưa; glow > 0 → thêm quầng sáng bán kính glow
func ovStroke(c *jpCanvas, pts [][2]float64, wd float64, col jpColor, a float32, glow float64) {
	if len(pts) < 2 {
		return
	}
	pad := wd/2 + 2 + glow*3
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, p := range pts {
		x0, y0, x1, y1 = math.Min(x0, p[0]), math.Min(y0, p[1]), math.Max(x1, p[0]), math.Max(y1, p[1])
	}
	ix0, iy0 := int(math.Max(0, math.Floor(x0-pad))), int(math.Max(0, math.Floor(y0-pad)))
	ix1, iy1 := int(math.Min(float64(c.w-1), math.Ceil(x1+pad))), int(math.Min(float64(c.h-1), math.Ceil(y1+pad)))
	bw, bh := ix1-ix0+1, iy1-iy0+1
	if bw <= 0 || bh <= 0 {
		return
	}
	m := make([]float32, bw*bh)
	for y := 0; y < bh; y++ {
		for x := 0; x < bw; x++ {
			px, py := float64(ix0+x)+0.5, float64(iy0+y)+0.5
			d := math.Inf(1)
			for i := 0; i+1 < len(pts); i++ {
				d = math.Min(d, ovSegDist(px, py, pts[i], pts[i+1]))
			}
			m[y*bw+x] = cov(d - wd/2)
		}
	}
	if glow > 0 {
		g := jpBlur(m, bw, bh, int(math.Max(1, math.Round(glow))))
		for i, v := range g {
			if v > 0 {
				c.over(ix0+i%bw, iy0+i/bw, col, float32(math.Min(1, float64(v)*1.6))*a)
			}
		}
	}
	for i, v := range m {
		if v > 0 {
			c.over(ix0+i%bw, iy0+i/bw, col, v*a)
		}
	}
}

func ovSegDist(px, py float64, a, b [2]float64) float64 {
	dx, dy := b[0]-a[0], b[1]-a[1]
	l2 := dx*dx + dy*dy
	t := 0.0
	if l2 > 0 {
		t = math.Max(0, math.Min(1, ((px-a[0])*dx+(py-a[1])*dy)/l2))
	}
	qx, qy := a[0]+t*dx-px, a[1]+t*dy-py
	return math.Sqrt(qx*qx + qy*qy)
}

// khoảng cách có dấu tới hình chữ nhật bo góc (âm = bên trong)
func ovSdRoundRect(px, py, x0, y0, x1, y1, r float64) float64 {
	cx, cy := (x0+x1)/2, (y0+y1)/2
	hx, hy := (x1-x0)/2-r, (y1-y0)/2-r
	qx, qy := math.Abs(px-cx)-hx, math.Abs(py-cy)-hy
	ox, oy := math.Max(qx, 0), math.Max(qy, 0)
	return math.Sqrt(ox*ox+oy*oy) + math.Min(math.Max(qx, qy), 0) - r
}

// chữ có bóng tối mềm phía sau (dễ đọc trên nền game sáng)
func ovTextShadow(c *jpCanvas, m *jpMask, x, b float64, col jpColor, r float64) {
	if m == nil || m.w == 0 {
		return
	}
	pad := int(math.Ceil(r*3)) + 2
	ox, oy := int(math.Round(x-m.bx))-pad, int(math.Round(b-m.by))-pad
	bw, bh := m.w+2*pad, m.h+2*pad
	s := make([]float32, bw*bh)
	for y := 0; y < m.h; y++ {
		for xx := 0; xx < m.w; xx++ {
			s[(y+pad)*bw+xx+pad] = m.a[y*m.w+xx]
		}
	}
	g := jpBlur(s, bw, bh, int(math.Max(1, math.Round(r))))
	for i, v := range g {
		if v > 0 {
			c.over(ox+i%bw, oy+i/bw, jpColor{0, 0, 0}, float32(math.Min(1, float64(v)*1.3))*0.85)
		}
	}
	xsTxt(c, m, x, b, col)
}

// ovShadowed: vẽ các thứ trong draw lên một lớp riêng, đổ bóng tối mềm ôm sát đúng hình đó (bán kính r, độ đậm a) rồi mới đặt lên khung
func ovShadowed(c *jpCanvas, r float64, a float32, draw func(t *jpCanvas)) {
	t := &jpCanvas{c.w, c.h, make([]float32, len(c.p))}
	draw(t)
	n := c.w * c.h
	m := make([]float32, n)
	for i := 0; i < n; i++ {
		m[i] = t.p[i*4+3]
	}
	g := jpBlur(m, c.w, c.h, int(math.Max(1, math.Round(r))))
	for i, v := range g {
		if v > 0 {
			c.over(i%c.w, i/c.w, jpColor{0, 0, 0}, float32(math.Min(1, float64(v)*1.8))*a)
		}
	}
	for i := 0; i < n; i++ {
		p := t.p[i*4:]
		al := p[3]
		if al <= 0 {
			continue
		}
		q := c.p[i*4:]
		// src-over, cả hai đều nhân trước alpha
		q[0] = p[0] + q[0]*(1-al)
		q[1] = p[1] + q[1]*(1-al)
		q[2] = p[2] + q[2]*(1-al)
		q[3] = al + q[3]*(1-al)
	}
}
