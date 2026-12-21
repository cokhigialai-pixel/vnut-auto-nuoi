package main

// VÒNG XOAY ở BƯỚC ĐANG CHẠY của màn hình chờ (12/12, z93) — mẫu 6 chủ server chọn: HAI VÒNG NGƯỢC CHIỀU
//   · cung vàng ngoài xoay theo chiều kim đồng hồ, 1,1 giây / vòng;
//   · cung tím trong xoay ngược lại, 0,8 giây / vòng.
// File này KHÔNG gọi Windows: chỉ tính trên mảng điểm ảnh BGRA → chạy thử / dựng hình xem trước được trên máy làm việc.
//
// Cách làm: hình chờ (cover0..3.jpg) có sẵn Ô VUÔNG VÀNG ở bước đang chạy. Lúc vẽ, cover.go lấy đúng mảnh hình quanh ô đó
// (đã co giãn theo cỡ cửa sổ), spErase XOÁ ô vàng + quầng sáng bằng màu nền nội suy từ mấy hàng điểm ảnh sạch ngay trên / ngay dưới,
// rồi mỗi khung hình spinner.draw vẽ 2 cung tròn lên mảnh đã xoá. Có gì không ổn (cỡ cửa sổ lạ, hình đổi…) → cover.go bỏ qua,
// màn hình chờ vẫn hiện ô vàng đứng yên như trước.

import "math"

// Toạ độ trong HÌNH GỐC 2560x1440 (đo trên cover0..3.jpg — mẫu thiết kế 1920x1080 phóng 4/3).
const (
	spMarkX      = 105.3 // tâm ô vuông theo chiều ngang (ô: 96..114,7)
	spEraseHalfW = 25.5  // xoá ngang 79,8..130,8 (quầng sáng 83..125; chữ của dòng bắt đầu từ 133)
	spEraseHalfH = 24.5  // xoá dọc tâm ± 24,5 (quầng sáng ± 21; đường kẻ giữa các dòng ở ± 35)
	spDiam       = 42.0  // đường kính khung vòng xoay (mép ngoài của cung vàng: 38,5) — to hơn ô vuông 18,7 cho cân với cỡ chữ của dòng
	spMinDiam    = 11.0  // cửa sổ nhỏ tới mức vòng xoay < 11 điểm ảnh → thôi, để ô vàng
)

var spMarkY = [4]float64{905.0, 975.5, 1046.0, 1117.0} // tâm ô vuông của 4 bước (mở game, tìm máy chủ, kết nối, tải bản đồ)

// cvCrop: phần hình gốc (sw x sh) được hiện trong cửa sổ dw x dh — phủ kín, giữ tỉ lệ, cắt bớt mép (như background-size: cover).
func cvCrop(sw, sh, dw, dh int32) (cx, cy, cw, ch int32) {
	cw, ch = sw, sh
	if dw <= 0 || dh <= 0 {
		return
	}
	if int64(dw)*int64(sh) > int64(dh)*int64(sw) { // khung rộng hơn hình → cắt trên dưới
		ch = int32(int64(sw) * int64(dh) / int64(dw))
		cy = (sh - ch) / 2
	} else {
		cw = int32(int64(sh) * int64(dw) / int64(dh))
		cx = (sw - cw) / 2
	}
	return
}

// spGeom: mảnh hình chứa vòng xoay, tính theo điểm ảnh của cửa sổ.
type spGeom struct {
	X, Y, W, H int     // mảnh trong cửa sổ, gồm cả mấy hàng lề sạch ở trên và ở dưới
	Margin     int     // số hàng lề sạch (mỗi phía) — không bị xoá, dùng để lấy màu nền
	CX, CY     float64 // tâm vòng xoay, tính trong mảnh
	D          float64 // đường kính vòng xoay
}

// spLayout: vị trí mảnh vòng xoay của bước step (0..3) trong cửa sổ dw x dh; (cx, cy, cw, ch) = cvCrop.
// ok = false: bước không có vòng xoay, ô vuông bị cắt ra ngoài cửa sổ (màn hình hẹp hơn 16:9), hoặc cửa sổ quá nhỏ.
func spLayout(step, dw, dh, cx, cy, cw, ch int) (g spGeom, ok bool) {
	if step < 0 || step > 3 || dw <= 0 || dh <= 0 || cw <= 0 || ch <= 0 {
		return
	}
	sx, sy := float64(dw)/float64(cw), float64(dh)/float64(ch)
	g.D = spDiam * sx
	if g.D < spMinDiam {
		return
	}
	g.Margin = 3
	if sy < 0.45 { // hình thu nhỏ nhiều: 3 hàng lề sẽ chạm đường kẻ giữa các dòng
		g.Margin = 2
	}
	mx, my := (spMarkX-float64(cx))*sx, (spMarkY[step]-float64(cy))*sy
	x0 := int(math.Floor(mx - spEraseHalfW*sx))
	x1 := int(math.Ceil(mx + spEraseHalfW*sx))
	y0 := int(math.Floor(my-spEraseHalfH*sy)) - g.Margin
	y1 := int(math.Ceil(my+spEraseHalfH*sy)) + g.Margin
	if x0 < 0 || y0 < 0 || x1 > dw || y1 > dh {
		return
	}
	g.X, g.Y, g.W, g.H = x0, y0, x1-x0, y1-y0
	g.CX, g.CY = mx-float64(x0), my-float64(y0)
	if g.W < 8 || g.H-2*g.Margin < 8 {
		return
	}
	return g, true
}

// spIsMarker: điểm ảnh ở tâm mảnh có đúng là ô vàng của bước đang chạy không (#ffd45e). Hình chờ mà đổi bố cục thì chỗ này
// không còn vàng → cover.go không xoá / không vẽ gì, tránh vẽ bậy lên hình.
func spIsMarker(pix []byte, w, h int, g spGeom) bool {
	x, y := int(g.CX), int(g.CY)
	if x < 0 || y < 0 || x >= w || y >= h || len(pix) < w*h*4 {
		return false
	}
	i := (y*w + x) * 4
	b, gr, r := pix[i], pix[i+1], pix[i+2]
	return r > 200 && gr > 150 && gr < 245 && b < 170
}

// spErase: xoá ô vàng + quầng sáng trong mảnh pix (BGRA, w x h). Các hàng [m, h-m) được thay bằng màu nền nội suy giữa trung bình
// m hàng trên cùng và m hàng dưới cùng; hai dãy màu đó được làm mượt theo chiều ngang (± 3 điểm) để nhiễu JPEG không thành sọc dọc.
func spErase(pix []byte, w, h, m int) {
	if m < 1 || h <= 2*m || w < 1 || len(pix) < w*h*4 {
		return
	}
	edge := func(y0 int) []float32 { // trung bình theo cột của m hàng bắt đầu từ y0, rồi làm mượt theo chiều ngang
		col := make([]float32, w*3)
		for x := 0; x < w; x++ {
			for c := 0; c < 3; c++ {
				var s float32
				for y := y0; y < y0+m; y++ {
					s += float32(pix[(y*w+x)*4+c])
				}
				col[x*3+c] = s / float32(m)
			}
		}
		out := make([]float32, w*3)
		for x := 0; x < w; x++ {
			a, b := x-3, x+3
			if a < 0 {
				a = 0
			}
			if b > w-1 {
				b = w - 1
			}
			for c := 0; c < 3; c++ {
				var s float32
				for k := a; k <= b; k++ {
					s += col[k*3+c]
				}
				out[x*3+c] = s / float32(b-a+1)
			}
		}
		return out
	}
	top, bot := edge(0), edge(h-m)
	n := float32(h - 2*m)
	for y := m; y < h-m; y++ {
		t := (float32(y-m) + 0.5) / n
		for x := 0; x < w; x++ {
			i := (y*w + x) * 4
			for c := 0; c < 3; c++ {
				v := top[x*3+c] + (bot[x*3+c]-top[x*3+c])*t
				pix[i+c] = byte(v + 0.5)
			}
			pix[i+3] = 255
		}
	}
}

// spRing: một cung tròn — danh sách điểm ảnh nằm trong bề dày của vòng, tính sẵn một lần; mỗi khung hình chỉ còn việc xét góc.
type spRing struct {
	idx     []int32   // vị trí điểm ảnh trong mảnh (y*w + x)
	cov     []float32 // độ phủ theo bán kính 0..1 (khử răng cưa mép trong / mép ngoài)
	ang     []float32 // góc của điểm ảnh (rad; 0 = hướng 3 giờ, tăng theo chiều kim đồng hồ trên màn hình)
	rad     []float32 // khoảng cách tới tâm (điểm ảnh) — để khử răng cưa 2 đầu cung
	half    float64   // nửa chiều dài cung (rad)
	per     float64   // giây / vòng; âm = xoay ngược chiều kim đồng hồ
	b, g, r float32   // màu
}

type spinner struct {
	w, h  int
	rings [2]spRing
}

// newSpinner: vòng xoay đường kính d, tâm (cx, cy) trong mảnh w x h. Kích thước lấy đúng theo hình mẫu (khung 24 đơn vị):
// vòng ngoài bán kính 10, nét 2, cung dài 22; vòng trong bán kính 5,8, nét 2,2, cung dài 12.
func newSpinner(w, h int, cx, cy, d float64) *spinner {
	s := &spinner{w: w, h: h}
	u := d / 24
	def := [2]struct {
		r, sw, arc, per float64
		cr, cg, cb      float32
	}{
		{10, 2, 22, 1.1, 0xff, 0xd4, 0x5e},     // vàng, theo chiều kim đồng hồ
		{5.8, 2.2, 12, -0.8, 0x9b, 0x5c, 0xff}, // tím, ngược chiều
	}
	for k, df := range def {
		R, sw := df.r*u, df.sw*u
		if sw < 1.5 {
			sw = 1.5 // cửa sổ nhỏ: nét không mảnh hơn 1,5 điểm ảnh cho khỏi mờ
		}
		rg := spRing{half: df.arc / df.r / 2, per: df.per, b: df.cb, g: df.cg, r: df.cr}
		x0, x1 := int(math.Floor(cx-R-sw-1)), int(math.Ceil(cx+R+sw+1))
		y0, y1 := int(math.Floor(cy-R-sw-1)), int(math.Ceil(cy+R+sw+1))
		for y := y0; y <= y1; y++ {
			if y < 0 || y >= h {
				continue
			}
			for x := x0; x <= x1; x++ {
				if x < 0 || x >= w {
					continue
				}
				dx, dy := float64(x)+0.5-cx, float64(y)+0.5-cy
				r := math.Hypot(dx, dy)
				c := sw/2 + 0.5 - math.Abs(r-R)
				if c <= 0 {
					continue
				}
				if c > 1 {
					c = 1
				}
				rg.idx = append(rg.idx, int32(y*w+x))
				rg.cov = append(rg.cov, float32(c))
				rg.ang = append(rg.ang, float32(math.Atan2(dy, dx)))
				rg.rad = append(rg.rad, float32(r))
			}
		}
		s.rings[k] = rg
	}
	return s
}

// spCenter: góc (rad) của điểm giữa cung thứ k tại thời điểm t giây. Lúc t = 0 cung bắt đầu từ hướng 3 giờ như hình mẫu.
func (s *spinner) spCenter(k int, t float64) float64 {
	rg := &s.rings[k]
	a := rg.half + 2*math.Pi*math.Mod(t/rg.per, 1)
	return math.Mod(a, 2*math.Pi)
}

// draw: chép mảnh nền sạch clean vào dst rồi vẽ 2 cung ở thời điểm t (giây). dst, clean: BGRA, cỡ w x h.
func (s *spinner) draw(dst, clean []byte, t float64) {
	if len(dst) < s.w*s.h*4 || len(clean) < s.w*s.h*4 {
		return
	}
	copy(dst, clean[:s.w*s.h*4])
	for k := range s.rings {
		rg := &s.rings[k]
		ac := float32(s.spCenter(k, t))
		half := float32(rg.half)
		for j, ix := range rg.idx {
			d := rg.ang[j] - ac
			for d > math.Pi {
				d -= 2 * math.Pi
			}
			for d < -math.Pi {
				d += 2 * math.Pi
			}
			if d < 0 {
				d = -d
			}
			a := (half-d)*rg.rad[j] + 0.5 // còn cách đầu cung bao nhiêu điểm ảnh (+0,5: mép mềm 1 điểm)
			if a <= 0 {
				continue
			}
			if a > 1 {
				a = 1
			}
			a *= rg.cov[j]
			i := int(ix) * 4
			dst[i] = byte(float32(dst[i]) + (rg.b-float32(dst[i]))*a + 0.5)
			dst[i+1] = byte(float32(dst[i+1]) + (rg.g-float32(dst[i+1]))*a + 0.5)
			dst[i+2] = byte(float32(dst[i+2]) + (rg.r-float32(dst[i+2]))*a + 0.5)
		}
	}
}
