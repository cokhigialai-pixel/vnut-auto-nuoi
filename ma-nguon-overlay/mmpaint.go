package main

// 10/12: phần vẽ của bản đồ tròn (không phụ thuộc Windows → chạy thử được để xem trước ảnh)
// Mẫu 4 (người chơi chọn): bản đồ ở giữa, vòng la bàn bên ngoài có vạch 10° (vạch dài mỗi 30°), chữ B Đ N T vàng;
// nền vòng = cảnh game phía sau làm mờ + tối đi (kính mờ). Không chụp được cảnh game → nền vòng tối đặc.

import (
	"image"
	"math"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

// mmFixed: người chơi chọn bản đồ tròn đứng yên (nhẹ máy hơn — quay góc nhìn không phải vẽ lại cả bản đồ liên tục)
var mmFixed atomic.Bool

func mmCov(d float64) float64 { return math.Max(0, math.Min(1, 0.5-d)) }

func mmSeg(px, py, ax, ay, bx, by float64) float64 {
	pax, pay, bax, bay := px-ax, py-ay, bx-ax, by-ay
	h := math.Max(0, math.Min(1, (pax*bax+pay*bay)/(bax*bax+bay*bay)))
	return math.Hypot(pax-bax*h, pay-bay*h)
}

// mmBlur: ảnh chụp BGRA cỡ D×D → ảnh nhỏ (1/4) đã làm mờ + tối, RGB float; trả về cạnh ảnh nhỏ
func mmBlur(src []byte, D int) ([]float32, int) {
	n := (D + 3) / 4
	a := make([]float32, n*n*3)
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			var r, g, b, c float32
			for j := 0; j < 4; j++ {
				for i := 0; i < 4; i++ {
					sx, sy := x*4+i, y*4+j
					if sx >= D || sy >= D {
						continue
					}
					o := (sy*D + sx) * 4
					b += float32(src[o])
					g += float32(src[o+1])
					r += float32(src[o+2])
					c++
				}
			}
			if c > 0 {
				o := (y*n + x) * 3
				a[o], a[o+1], a[o+2] = r/c, g/c, b/c
			}
		}
	}
	tmp := make([]float32, len(a))
	rad := 2
	for pass := 0; pass < 3; pass++ { // 3 lượt làm mờ hộp ngang + dọc ≈ làm mờ Gauss
		for y := 0; y < n; y++ {
			for x := 0; x < n; x++ {
				var s [3]float32
				var c float32
				for k := -rad; k <= rad; k++ {
					xx := x + k
					if xx < 0 || xx >= n {
						continue
					}
					o := (y*n + xx) * 3
					s[0] += a[o]
					s[1] += a[o+1]
					s[2] += a[o+2]
					c++
				}
				o := (y*n + x) * 3
				tmp[o], tmp[o+1], tmp[o+2] = s[0]/c, s[1]/c, s[2]/c
			}
		}
		for y := 0; y < n; y++ {
			for x := 0; x < n; x++ {
				var s [3]float32
				var c float32
				for k := -rad; k <= rad; k++ {
					yy := y + k
					if yy < 0 || yy >= n {
						continue
					}
					o := (yy*n + x) * 3
					s[0] += tmp[o]
					s[1] += tmp[o+1]
					s[2] += tmp[o+2]
					c++
				}
				o := (y*n + x) * 3
				a[o], a[o+1], a[o+2] = s[0]/c*0.55, s[1]/c*0.55, s[2]/c*0.55
			}
		}
		if pass < 2 { // chỉ tối đi 1 lần
			for i := range a {
				a[i] /= 0.55
			}
		}
	}
	return a, n
}

// mmPaint: vẽ đĩa tròn (BGRA nhân sẵn alpha). bg: nền vòng đã làm mờ (mmBlur) hoặc nil · lt: độ phủ chữ B Đ N T (D×D) hoặc nil
// zone: vùng tăng trưởng x8 [x, y, bán kính] theo px ảnh nền (nil = không có) — z124
func mmPaint(pix []byte, pic *image.NRGBA, Di int, cx, cy, th, k float64, bg []float32, bn int, lt []byte, hm []byte, team [][3]float64, names []string, zone []float64, cc [3]float64, zm float64) {
	if !(zm > 0.05) { // 7.9.257: phóng to / thu nhỏ bản đồ tròn (1 = như cũ: 1 px ảnh nền = 1 px màn hình)
		zm = 1
	}
	D := int32(Di)
	// z20: la bàn xoay theo hướng nhìn — bản đồ + vành xoay, mũi tên luôn chỉ lên
	phi := 0.0
	if !math.IsNaN(th) && !mmFixed.Load() { // z316 (20/12, chủ server): chế độ BẢN ĐỒ ĐỨNG YÊN — bản đồ không xoay (Bắc ở trên), chỉ mũi tên xoay theo hướng đi
		phi = th + math.Pi/2
		th = -math.Pi / 2
	}
	cph, sph := math.Cos(phi), math.Sin(phi)
	rot := func(px, py float64) (float64, float64) { return px*cph - py*sph, px*sph + py*cph }
	ltAt := func(wx, wy float64, ch int) float64 { // chữ/số trên vành (ảnh theo hướng Bắc), lấy mẫu song tuyến
		if lt == nil {
			return 0
		}
		fx, fy := wx+float64(D)/2-0.5, wy+float64(D)/2-0.5
		ix, iy := int(math.Floor(fx)), int(math.Floor(fy))
		ax, ay := fx-float64(ix), fy-float64(iy)
		g := func(i, j int) float64 {
			if i < 0 || j < 0 || i >= int(D) || j >= int(D) {
				return 0
			}
			return float64(lt[(j*int(D)+i)*2+ch])
		}
		return (g(ix, iy)*(1-ax)*(1-ay) + g(ix+1, iy)*ax*(1-ay) + g(ix, iy+1)*(1-ax)*ay + g(ix+1, iy+1)*ax*ay) / 255
	}
	// tâm các nhãn (B Đ N T + số độ) trên vành, tính theo màn hình; chữ luôn đứng thẳng
	type lab struct{ wx, wy, sx, sy float64 }
	var labs []lab
	{
		rr := float64(D)/2 - 14*float64(D)/300
		for a := 0; a < 360; a += 30 {
			an := float64(a-90) * math.Pi / 180
			wx, wy := rr*math.Cos(an), rr*math.Sin(an)
			sx, sy := wx*cph+wy*sph, -wx*sph+wy*cph // xoay ngược
			labs = append(labs, lab{wx, wy, sx, sy})
		}
	}
	labAt := func(px, py float64, ch int) float64 {
		lim := 16 * float64(D) / 300
		for _, l := range labs {
			if dx, dy := px-l.sx, py-l.sy; math.Abs(dx) < lim && math.Abs(dy) < lim {
				return ltAt(l.wx+dx, l.wy+dy, ch)
			}
		}
		return 0
	}
	R := float64(D) / 2
	ring := float64(D) * 28 / 300 // bề dày vòng la bàn
	Rin := R - ring
	W, H := pic.Bounds().Dx(), pic.Bounds().Dy()
	sea := [3]float64{11, 38, 81}
	sample := func(fx, fy float64) [3]float64 { // song tuyến
		if fx < 0 || fy < 0 || fx >= float64(W-1) || fy >= float64(H-1) {
			return sea
		}
		ix, iy := int(fx), int(fy)
		ax, ay := fx-float64(ix), fy-float64(iy)
		var c [3]float64
		for j := 0; j < 3; j++ {
			o := iy*pic.Stride + ix*4 + j
			a := float64(pic.Pix[o])*(1-ax) + float64(pic.Pix[o+4])*ax
			b := float64(pic.Pix[o+pic.Stride])*(1-ax) + float64(pic.Pix[o+pic.Stride+4])*ax
			v := (a*(1-ay)+b*ay)*1.22 + 10 // z55: bản đồ tròn sáng hơn một chút (chủ server yêu cầu)
			if v > 255 {
				v = 255
			}
			c[j] = v
		}
		return c
	}
	bgAt := func(x, y float64) [3]float64 {
		if bg == nil {
			return [3]float64{14, 16, 22}
		}
		fx, fy := x/4-0.5, y/4-0.5
		if fx < 0 {
			fx = 0
		}
		if fy < 0 {
			fy = 0
		}
		if fx > float64(bn-1) {
			fx = float64(bn - 1)
		}
		if fy > float64(bn-1) {
			fy = float64(bn - 1)
		}
		ix, iy := int(fx), int(fy)
		ix2, iy2 := ix+1, iy+1
		if ix2 >= bn {
			ix2 = bn - 1
		}
		if iy2 >= bn {
			iy2 = bn - 1
		}
		ax, ay := fx-float64(ix), fy-float64(iy)
		var c [3]float64
		for j := 0; j < 3; j++ {
			a := float64(bg[(iy*bn+ix)*3+j])*(1-ax) + float64(bg[(iy*bn+ix2)*3+j])*ax
			b := float64(bg[(iy2*bn+ix)*3+j])*(1-ax) + float64(bg[(iy2*bn+ix2)*3+j])*ax
			c[j] = a*(1-ay) + b*ay
		}
		return c
	}
	// mũi tên (hướng th): đầu nhọn phía trước, đuôi lõm · chưa biết hướng (NaN) → chấm tròn
	as := 18 * float64(D) / 300
	cs, sn := math.Cos(th), math.Sin(th)
	pts := [][2]float64{{as, 0}, {-0.75 * as, 0.7 * as}, {-0.35 * as, 0}, {-0.75 * as, -0.7 * as}}
	tri := func(px, py float64) float64 { // khoảng cách có dấu tới mũi tên (âm = bên trong)
		if math.IsNaN(th) {
			return math.Hypot(px, py) - 0.5*as
		}
		u := px*cs + py*sn
		v := -px*sn + py*cs
		in := false
		dmin := math.Inf(1)
		for i := range pts {
			a, b := pts[i], pts[(i+1)%len(pts)]
			if (a[1] > v) != (b[1] > v) && u < (b[0]-a[0])*(v-a[1])/(b[1]-a[1])+a[0] {
				in = !in
			}
			dmin = math.Min(dmin, mmSeg(u, v, a[0], a[1], b[0], b[1]))
		}
		if in {
			return -dmin
		}
		return dmin
	}
	sc := float64(D) / 300
	gold := [3]float64{255, 212, 94}
	// 11/12 (v11): đồng đội — chấm xanh lá viền trắng; ở xa ngoài khung thì nằm sát mép, chỉ đúng hướng
	type tmDot struct {
		x, y float64
		edge bool
		col  [3]float64 // z145: xanh lá = đồng đội cùng nhóm · màu bang = thành viên cùng bang
	}
	var dots []tmDot
	for _, t := range team {
		dx, dy := (t[0]-cx)*zm, (t[1]-cy)*zm    // 7.9.257: theo mức phóng to
		sx, sy := dx*cph+dy*sph, -dx*sph+dy*cph // ngược với rot()
		lim := Rin - 9*sc
		e := false
		if d := math.Hypot(sx, sy); d > lim {
			sx, sy, e = sx/d*lim, sy/d*lim, true
		}
		col := [3]float64{50, 210, 110}
		if t[2] == 1 {
			col = cc
		}
		dots = append(dots, tmDot{sx, sy, e, col})
	}
	dp := make([]mmDotP, len(dots)) // z156: tên thành viên cùng bang — xếp chỗ nhãn trước, vẽ sau cùng (mmNameDraw)
	for i, d := range dots {
		dp[i] = mmDotP{d.x, d.y, d.edge, d.col}
	}
	labs2 := mmNamePlace(dp, names, R, Rin, sc, as)
	// z124: vùng x8 — vòng xanh lá + tô nhạt bên trong; cả vùng ở ngoài khung → vòng nhỏ sát mép chỉ hướng tới vùng
	zOn, zEdge := len(zone) == 3 && zone[2] > 0, false
	var zx, zy, zr, zex, zey float64
	if zOn {
		zx, zy, zr = zone[0], zone[1], zone[2]
		dx, dy := (zx-cx)*zm, (zy-cy)*zm
		sx, sy := dx*cph+dy*sph, -dx*sph+dy*cph
		if d := math.Hypot(sx, sy); d-zr*zm > Rin-2*sc && d > 0 {
			lim := Rin - 11*sc
			zEdge, zex, zey = true, sx/d*lim, sy/d*lim
		}
	}
	zg := [3]float64{92, 240, 140}
	nw := runtime.NumCPU() // z21: vẽ song song nhiều luồng → mượt hơn khi xoay
	if nw > 8 {
		nw = 8
	}
	var wg sync.WaitGroup
	for w := 0; w < nw; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for y := int32(w); y < D; y += int32(nw) {
				for x := int32(0); x < D; x++ {
					px, py := float64(x)+0.5-R, float64(y)+0.5-R
					r := math.Hypot(px, py)
					cov := mmCov(r - R + 0.5)
					o := (int(y)*int(D) + int(x)) * 4
					if cov <= 0 {
						pix[o], pix[o+1], pix[o+2], pix[o+3] = 0, 0, 0, 0
						continue
					}
					var c [3]float64
					alpha := cov
					mi := mmCov(r - Rin) // 1 = trong bản đồ
					if mi > 0 {
						mx, my := rot(px, py)
						m := sample(cx+mx/zm, cy+my/zm)
						for j := 0; j < 3; j++ {
							m[j] *= 0.9
						}
						if zOn && !zEdge {
							dz := (math.Hypot(cx+mx/zm-zx, cy+my/zm-zy) - zr) * zm // theo px màn hình
							if dz < 0 {                                            // trong vùng: phủ xanh nhạt
								for j := 0; j < 3; j++ {
									m[j] = m[j]*0.8 + zg[j]*0.2
								}
							}
							if t := mmCov(math.Abs(dz)-1.3*sc) * 0.95; t > 0 { // viền vùng
								for j := 0; j < 3; j++ {
									m[j] = m[j]*(1-t) + zg[j]*t
								}
							}
						}
						c = m
					}
					ra := 1.0
					if mi < 1 { // vòng la bàn: nền tối trong mờ (thấy cảnh game phía sau)
						_ = bgAt
						b := [3]float64{15, 22, 26}
						ra = 0.22 // 19/12 22:45 (chủ server): vòng la bàn bớt đen 50% (0,45 → 0,22) để nhìn xuyên ra cảnh game phía sau
						wx, wy := rot(px, py)
						// vạch nhỏ ở mép ngoài mỗi 10° (bỏ chỗ có số/chữ mỗi 30°)
						ang := math.Atan2(wy, wx)
						step := math.Pi / 18
						ti := math.Round(ang / step)
						if int(math.Abs(ti))%3 != 0 {
							ta := ti * step
							ux, uy := math.Cos(ta), math.Sin(ta)
							d := mmSeg(wx, wy, ux*(R-6*sc), uy*(R-6*sc), ux*(R-1.5*sc), uy*(R-1.5*sc)) - 0.6*sc
							if t := mmCov(d); t > 0 {
								for j := 0; j < 3; j++ {
									b[j] = b[j]*(1-t) + 200*t
								}
								ra = ra*(1-t) + t
							}
						}
						if t := labAt(px, py, 0); t > 0 { // B Đ N T vàng
							for j := 0; j < 3; j++ {
								b[j] = b[j]*(1-t) + gold[j]*t
							}
							ra = ra*(1-t) + t
						}
						if t := labAt(px, py, 1); t > 0 { // số độ trắng
							for j := 0; j < 3; j++ {
								b[j] = b[j]*(1-t) + 235*t
							}
							ra = ra*(1-t) + t
						}
						for j := 0; j < 3; j++ {
							c[j] = c[j]*mi + b[j]*(1-mi)
						}
						alpha = cov * (mi + ra*(1-mi))
					}
					// 2 đường viền mảnh: mép ngoài và mép bản đồ
					for _, e := range [][2]float64{{R - 0.8, 0.27}, {Rin, 0.35}} {
						if t := mmCov(math.Abs(r-e[0])-0.5*sc) * e[1]; t > 0 {
							for j := 0; j < 3; j++ {
								c[j] = c[j]*(1-t) + 255*t
							}
						}
					}
					// ô số hướng (cố định trên đỉnh vòng) + mũi tam giác đỏ chỉ xuống
					if hm != nil {
						bw, bh := 25*sc, 11*sc
						if math.Abs(px) <= bw && py >= -R+1.5*sc && py <= -R+1.5*sc+2*bh {
							t := mmCov(math.Max(math.Abs(px)-bw, math.Max(-R+1.5*sc-py, py-(-R+1.5*sc+2*bh))) + 0.5)
							bx := [3]float64{10, 20, 25}
							e := math.Min(math.Abs(math.Abs(px)-bw), math.Min(math.Abs(py-(-R+1.5*sc)), math.Abs(py-(-R+1.5*sc+2*bh))))
							if e < 1*sc {
								bx = [3]float64{110, 235, 245}
							}
							if i := int(y)*int(D) + int(x); i < len(hm) {
								if tt := float64(hm[i]) / 255; tt > 0 {
									for j := 0; j < 3; j++ {
										bx[j] = bx[j]*(1-tt) + 245*tt
									}
								}
							}
							for j := 0; j < 3; j++ {
								c[j] = c[j]*(1-t) + bx[j]*t
							}
							alpha = alpha*(1-t) + cov*t
						}
						// tam giác đỏ: đỉnh nhọn chỉ vào bản đồ
						ty0, ty1 := -R+1.5*sc+2*bh, -Rin+5*sc
						if py >= ty0-1 && py <= ty1+1 {
							hw := 7 * sc * (ty1 - py) / (ty1 - ty0)
							if t := mmCov(math.Max(math.Abs(px)-hw, math.Max(ty0-py, py-ty1)) + 0.5); t > 0 {
								red := [3]float64{240, 60, 70}
								for j := 0; j < 3; j++ {
									c[j] = c[j]*(1-t) + red[j]*t
								}
								alpha = alpha*(1-t) + cov*t
							}
						}
					}
					for _, dt := range dots {
						if math.Abs(px-dt.x) > 10*sc || math.Abs(py-dt.y) > 10*sc {
							continue
						}
						dd := math.Hypot(px-dt.x, py-dt.y)
						rr := 5.5 * sc
						if dt.edge {
							rr = 4.2 * sc
						}
						if ow := mmCov(dd - rr - 1.4*sc); ow > 0 {
							for j := 0; j < 3; j++ {
								c[j] = c[j]*(1-ow) + 255*ow
							}
							alpha = math.Max(alpha, cov*ow)
						}
						if iw := mmCov(dd - rr); iw > 0 {
							for j := 0; j < 3; j++ {
								c[j] = c[j]*(1-iw) + dt.col[j]*iw
							}
						}
					}
					if zEdge && math.Abs(px-zex) < 12*sc && math.Abs(py-zey) < 12*sc { // dấu vùng x8 ở mép: vòng xanh viền tối
						dd := math.Abs(math.Hypot(px-zex, py-zey) - 6.2*sc)
						if ow := mmCov(dd - 2.9*sc); ow > 0 {
							for j := 0; j < 3; j++ {
								c[j] = c[j] * (1 - ow)
							}
							alpha = math.Max(alpha, cov*ow)
						}
						if iw := mmCov(dd - 1.8*sc); iw > 0 {
							for j := 0; j < 3; j++ {
								c[j] = c[j]*(1-iw) + zg[j]*iw
							}
						}
					}
					// z56: mũi tên xanh ngọc phát sáng (mẫu 2 chủ server chọn): quầng sáng · viền tối mảnh · ruột xanh ngọc
					if r < as*1.4+8*sc {
						if t := tri(px, py); t < 7*sc {
							cy := [3]float64{142, 236, 245}
							if t > 0 { // quầng sáng ngoài
								g := 0.55 * math.Exp(-t/(2.6*sc))
								for j := 0; j < 3; j++ {
									c[j] = c[j]*(1-g) + cy[j]*g
								}
							}
							ow := mmCov(t - 1.2*sc)
							iw := mmCov(t + 0.3)
							dk := [3]float64{4, 22, 26}
							for j := 0; j < 3; j++ {
								c[j] = c[j]*(1-ow) + dk[j]*ow
							}
							for j := 0; j < 3; j++ {
								c[j] = c[j]*(1-iw) + cy[j]*iw
							}
						}
					}
					a := alpha
					pix[o] = byte(math.Min(255, c[2]*a+.5))
					pix[o+1] = byte(math.Min(255, c[1]*a+.5))
					pix[o+2] = byte(math.Min(255, c[0]*a+.5))
					pix[o+3] = byte(a*255 + .5)
				}
			}
		}(w)
	}
	wg.Wait()
	mmNameDraw(pix, int(D), R, sc, labs2)
}

// ===== z156 (13/12 21:39, chủ server: "nhìn thấy tên của người trong clan trên minimap luôn") =====
// TÊN thành viên cùng bang cạnh chấm màu bang trên bản đồ tròn: hộp nền tối góc vuông + vạch màu bang bên trái + chữ trắng đậm.
// Mấy người đứng sát nhau (chấm chồng lên nhau) → 1 hộp ghi tên từng người, mỗi người 1 dòng (trên xuống theo vị trí chấm).
// Hộp luôn đứng thẳng (bản đồ xoay thì chữ vẫn thẳng), không đè mũi tên của mình / ô số hướng / hộp khác; hộp phải dời xa
// khỏi chấm thì kẻ vạch nối mảnh. Không bao giờ vẽ ra ngoài đĩa tròn. Ai có chấm cũng có tên (không bỏ người nào).
type mmDotP struct {
	x, y float64
	edge bool
	col  [3]float64
}

type mmNameLab struct {
	x0, y0, x1, y1   float64   // hộp (px màn hình, tính từ tâm đĩa)
	bx, bar          float64   // chữ: mép trái · bề rộng vạch màu
	ms               []*jpMask // mỗi người 1 dòng
	base             []float64 // đường chân chữ từng dòng
	col              [3]float64
	lead             bool    // hộp phải dời xa chấm → vạch nối
	alpha            float64 // z158: độ hiện (đổi chỗ xa: hộp cũ mờ dần, hộp mới hiện dần)
	ax, ay, bx2, by2 float64 // vạch nối: từ mép chấm (nhóm chấm) → mép hộp
}

var (
	mmNameMu sync.Mutex
	mmNameC  = map[string]*jpMask{}
	mmNameEm float64
	// z158 (13/12 22:36, chủ server: "tên người trong clan trên mini map bị giật lag khi xoay bản đồ"):
	// chỗ đặt hộp tính theo HƯỚNG VÀO TÂM của từng nhóm chấm (xoay cùng bản đồ) thay vì phải/trái/trên/dưới cố định theo
	// màn hình → bản đồ xoay thì hộp lướt theo chấm, không nhảy chỗ. Phải đổi chỗ (đè hộp khác / mũi tên / ô số hướng) thì
	// hộp trượt vòng quanh chấm trong ~0,2 giây chứ không nhảy cóc.
	mmNameStMu sync.Mutex
	mmNameSt   = map[string]*mmNameState{}
	mmNameAnim atomic.Bool          // còn hộp đang trượt → mmLoop vẽ thêm khung dù không có gì khác đổi
	mmNameNow  = func() time.Time { return time.Now() } // xem trước (không phải Windows) giả giờ để thử từng khung
)

type mmNameState struct {
	a, e   float64   // đang vẽ: góc lệch so với hướng vào tâm (độ) · khoảng dời thêm ra xa chấm (px)
	ta, te float64   // đích (chỗ đang chọn)
	fa, fe float64   // đổi chỗ xa (đường trượt sẽ cắt ngang giữa đĩa / hộp khác): hộp cũ mờ dần ở chỗ cũ…
	fp     float64   // …trong lúc hộp mới hiện dần ở chỗ mới: 0 → 1 (1 = không đang đổi)
	at     time.Time // lần vẽ trước
}

func mmNameMask(s string, em, maxW float64) *jpMask {
	mmNameMu.Lock()
	defer mmNameMu.Unlock()
	if em != mmNameEm || len(mmNameC) > 200 {
		mmNameC, mmNameEm = map[string]*jpMask{}, em
	}
	if m, ok := mmNameC[s]; ok {
		return m
	}
	m, _ := jpFit(s, "sans", em, maxW, 0.82, 700)
	mmNameC[s] = m
	return m
}

// hộp (nửa cạnh hw×hh) đặt theo hướng (vx,vy) từ tâm nhóm: tâm hộp = tâm nhóm + v·t, t nhỏ nhất để mọi điểm của hộp
// cách tâm nhóm ≥ gap. Hướng đổi dần thì hộp cũng dời dần (liên tục) — không có chỗ nhảy.
func mmNameOff(vx, vy, gap, hw, hh float64) (float64, float64) {
	ax, ay := math.Abs(vx), math.Abs(vy)
	f := func(t float64) float64 { return math.Hypot(math.Max(ax*t-hw, 0), math.Max(ay*t-hh, 0)) }
	lo, hi := 0.0, gap+hw+hh+1
	for n := 0; f(hi) < gap && n < 20; n++ {
		hi *= 2
	}
	for i := 0; i < 24; i++ {
		m := (lo + hi) / 2
		if f(m) >= gap {
			hi = m
		} else {
			lo = m
		}
	}
	return vx * hi, vy * hi
}

// diện tích phần chung của 2 hình chữ nhật
func mmOvl(ax0, ay0, ax1, ay1, bx0, by0, bx1, by1 float64) float64 {
	w := math.Min(ax1, bx1) - math.Max(ax0, bx0)
	h := math.Min(ay1, by1) - math.Max(ay0, by0)
	if w <= 0 || h <= 0 {
		return 0
	}
	return w * h
}

func mmWrapDeg(a float64) float64 {
	for a > 180 {
		a -= 360
	}
	for a <= -180 {
		a += 360
	}
	return a
}

func mmNamePlace(dots []mmDotP, names []string, R, Rin, sc, as float64) []mmNameLab {
	if len(names) != len(dots) {
		mmNameAnim.Store(false)
		return nil
	}
	var idx []int
	for i := range dots {
		if names[i] != "" {
			idx = append(idx, i)
		}
	}
	if len(idx) == 0 {
		mmNameAnim.Store(false)
		return nil
	}
	dotR := func(d mmDotP) float64 {
		if d.edge {
			return 4.2*sc + 1.4*sc
		}
		return 5.5*sc + 1.4*sc
	}
	// gom nhóm: chấm cách nhau < 16 px (theo cỡ bản đồ) là 1 nhóm
	par := map[int]int{}
	for _, i := range idx {
		par[i] = i
	}
	var find func(int) int
	find = func(i int) int {
		for par[i] != i {
			par[i] = par[par[i]]
			i = par[i]
		}
		return i
	}
	thr := 16 * sc
	for a := 0; a < len(idx); a++ {
		for b := a + 1; b < len(idx); b++ {
			p, q := dots[idx[a]], dots[idx[b]]
			if math.Hypot(p.x-q.x, p.y-q.y) < thr {
				par[find(idx[a])] = find(idx[b])
			}
		}
	}
	grp := map[int][]int{}
	var roots []int
	for _, i := range idx {
		r := find(i)
		if _, ok := grp[r]; !ok {
			roots = append(roots, r)
		}
		grp[r] = append(grp[r], i)
	}
	type cl struct {
		m      []int
		cx, cy float64
		r, d   float64
	}
	var cls []cl
	for _, r := range roots {
		m := grp[r]
		sort.Slice(m, func(a, b int) bool { // trên xuống theo vị trí chấm
			if dots[m[a]].y != dots[m[b]].y {
				return dots[m[a]].y < dots[m[b]].y
			}
			return dots[m[a]].x < dots[m[b]].x
		})
		var c cl
		c.m = m
		for _, i := range m {
			c.cx += dots[i].x / float64(len(m))
			c.cy += dots[i].y / float64(len(m))
		}
		for _, i := range m {
			c.r = math.Max(c.r, math.Hypot(dots[i].x-c.cx, dots[i].y-c.cy)+dotR(dots[i]))
		}
		c.d = math.Hypot(c.cx, c.cy)
		cls = append(cls, c)
	}
	sort.Slice(cls, func(a, b int) bool { // nhóm gần mình được chỗ đẹp trước (khoảng cách tới tâm không đổi khi xoay)
		if math.Abs(cls[a].d-cls[b].d) > 0.5 {
			return cls[a].d < cls[b].d
		}
		return names[cls[a].m[0]] < names[cls[b].m[0]]
	})
	em := math.Max(11, 13*sc)
	padX, bar := 4*sc, math.Max(2, 2.5*sc)
	lh := math.Round(em * 1.3)
	padY := math.Max(1, math.Round(sc))
	arrow := as*1.1 + 2*sc
	lim, rim := Rin-1.5*sc, R-3*sc
	hx, hy := 27*sc, -Rin+6*sc // ô số hướng + mũi đỏ trên đỉnh vòng
	k2 := 1 / (sc * sc)
	const maxLines = 6
	type cand struct{ a, e, base float64 }
	var angs []float64 // 16 hướng (mỗi 22,5°) quanh nhóm chấm
	for a := -157.5; a <= 180; a += 22.5 {
		angs = append(angs, a)
	}
	now := mmNameNow()
	mmNameStMu.Lock()
	defer mmNameStMu.Unlock()
	anim := false
	type box struct{ x0, y0, x1, y1 float64 }
	var placed []box // chỗ ĐÍCH của các hộp đã xếp (nhóm sau tránh)
	var out []mmNameLab
	for _, c := range cls {
		mem := c.m
		inCl := map[int]bool{}
		for _, i := range mem {
			inCl[i] = true
		}
		var ms []*jpMask
		wmax := 0.0
		for j, i := range mem {
			if j == maxLines-1 && len(mem) > maxLines {
				m := mmNameMask("+"+itoaMM(len(mem)-j)+" người", em, 110*sc)
				ms = append(ms, m)
				wmax = math.Max(wmax, m.adv)
				break
			}
			m := mmNameMask(names[i], em, 110*sc)
			if m == nil || m.w == 0 {
				m = mmNameMask("?", em, 110*sc)
			}
			ms = append(ms, m)
			wmax = math.Max(wmax, m.adv)
		}
		bw := math.Ceil(bar + padX + wmax + padX)
		bh := float64(len(ms))*lh + 2*padY
		hw, hh := bw/2, bh/2
		gap := c.r + 3*sc
		// hướng vào tâm của nhóm (độ, theo màn hình, y hướng xuống). Nhóm sát mũi tên của mình: trộn dần với 1 hướng cố định
		ux, uy := -1.0, 0.0
		if c.d > 1e-6 {
			wr := math.Max(0, math.Min(1, (c.d-10*sc)/(14*sc)))
			rx, ry := -c.cx/c.d, -c.cy/c.d
			vx, vy := rx*wr+ux*(1-wr), ry*wr+uy*(1-wr)
			if n := math.Hypot(vx, vy); n > 1e-6 {
				ux, uy = vx/n, vy/n
			}
		}
		fin := math.Atan2(uy, ux) * 180 / math.Pi
		// xa tâm → ưu tiên phía trong (không lòi ra ngoài đĩa); gần tâm → ưu tiên phía ngoài (không đè mũi tên)
		win := math.Max(0, math.Min(1, (c.d-0.30*Rin)/(0.30*Rin)))
		win = win * win * (3 - 2*win)
		// chỗ thử: 16 hướng quanh nhóm, tính THEO HƯỚNG VÀO TÂM (xoay cùng bản đồ). Bản đồ xoay = cả cụm chấm xoay quanh mình
		// → cách xếp đang ổn vẫn ổn, hộp lướt theo chấm (không phải đổi bên, không đè nhau khi 2 nhóm ở 2 mép đối diện).
		var cs []cand
		for _, r := range angs {
			dIn := math.Abs(r) / 180 // 0 = đúng hướng vào tâm
			b := 5.4 * (win*dIn + (1-win)*(1-dIn))
			cs = append(cs, cand{r, 0, b}, cand{r, math.Round(1.6 * lh), b + 3.5})
		}
		boxAt := func(r, e float64) box {
			a := (fin + r) * math.Pi / 180
			vx, vy := math.Cos(a), math.Sin(a)
			ox, oy := mmNameOff(vx, vy, gap+e, hw, hh)
			x0, y0 := c.cx+ox-hw, c.cy+oy-hh // 8.1: không làm tròn — hộp tên lướt mượt cùng chấm khi xoay (trước nhảy từng nấc 1 điểm ảnh)
			return box{x0, y0, x0 + bw, y0 + bh}
		}
		costOf := func(l box) float64 {
			cost := 0.0
			cost += 0.05 * k2 * mmOvl(l.x0, l.y0, l.x1, l.y1, -arrow, -arrow, arrow, arrow) // mũi tên của mình
			// giữ hộp cách xa giữa đĩa (mũi tên của mình): đỡ cảnh 2 nhóm 2 bên mép cùng dồn hộp vào giữa rồi đè nhau khi xoay
			if q := math.Hypot(math.Max(0, math.Max(l.x0, -l.x1)), math.Max(0, math.Max(l.y0, -l.y1))); q < 52*sc {
				cost += 0.25 * (52*sc - q) / sc
			}
			cost += 0.05 * k2 * mmOvl(l.x0, l.y0, l.x1, l.y1, -hx, -R, hx, hy)              // ô số hướng trên đỉnh
			for _, p := range placed {                                                    // hộp khác
				cost += 0.08 * k2 * mmOvl(l.x0-1, l.y0-1, l.x1+1, l.y1+1, p.x0, p.y0, p.x1, p.y1)
			}
			for j, d := range dots { // che chấm người khác (chừa thêm khoảng — khỏi trông như hộp của chấm đó)
				if inCl[j] {
					continue
				}
				r := dotR(d) + 5*sc
				nx, ny := math.Max(l.x0, math.Min(d.x, l.x1)), math.Max(l.y0, math.Min(d.y, l.y1))
				if q := math.Hypot(d.x-nx, d.y-ny); q < r {
					cost += 10 * (r - q) / r
				}
			}
			far := 0.0
			for _, p := range [][2]float64{{l.x0, l.y0}, {l.x1, l.y0}, {l.x0, l.y1}, {l.x1, l.y1}} {
				far = math.Max(far, math.Hypot(p[0], p[1]))
			}
			cost += math.Max(0, far-lim)*0.3 + math.Max(0, far-rim)*2.5 // lấn vành la bàn / ra ngoài đĩa
			return cost
		}
		key := ""
		for _, i := range mem {
			key += names[i] + "\x00"
		}
		st := mmNameSt[key]
		bi, bc, pi, pc := -1, math.Inf(1), -1, math.Inf(1)
		cost := make([]float64, len(cs))
		for ci, cd := range cs {
			cost[ci] = cd.base + costOf(boxAt(cd.a, cd.e))
			if cost[ci] < bc {
				bi, bc = ci, cost[ci]
			}
			if st != nil && cd.a == st.ta && math.Abs(cd.e-st.te) < 0.5 {
				pi, pc = ci, cost[ci]
			}
		}
		if pi >= 0 && pi != bi && bc > pc-3 { // chỗ cũ vẫn ổn (chỉ kém chút) → giữ, khỏi đổi qua đổi lại
			bi = pi
		}
		tg := cs[bi]
		if st == nil {
			if len(mmNameSt) > 300 {
				mmNameSt = map[string]*mmNameState{}
			}
			st = &mmNameState{a: tg.a, e: tg.e, fp: 1}
			mmNameSt[key] = st
		} else {
			dt := now.Sub(st.at).Seconds()
			if dt < 0 || dt > 1 {
				dt = 1
			}
			if tg.a != st.ta || math.Abs(tg.e-st.te) >= 0.5 { // vừa đổi chỗ đích
				// trượt vòng quanh chấm nếu đường trượt thông thoáng (mọi chỗ ở giữa không tệ hơn 2 đầu bao nhiêu);
				// đường trượt cắt qua giữa đĩa / hộp khác → hộp cũ mờ dần tại chỗ, hộp mới hiện dần ở chỗ mới
				lo := math.Max(bc, cost[bi])
				if pi >= 0 {
					lo = math.Max(lo, pc)
				}
				ok := math.Abs(tg.e-st.e) < 30*sc
				span := mmWrapDeg(tg.a - st.a)
				for ci, cd := range cs {
					if !ok {
						break
					}
					if math.Abs(cd.e-tg.e) >= 0.5 {
						continue
					}
					d := mmWrapDeg(cd.a - st.a)
					if d*span > 0 && math.Abs(d) < math.Abs(span) && cost[ci] > lo+6 {
						ok = false
					}
				}
				if !ok || math.Abs(span) > 95 {
					st.fa, st.fe, st.fp = st.a, st.e, 0
					st.a, st.e = tg.a, tg.e
				}
			}
			kk := 1 - math.Exp(-dt/0.08)
			// trượt mượt + giới hạn tốc độ (≤ 400°/giây quanh chấm, ≤ 260 px/giây ra xa/lại gần) → không khung nào giật mạnh
			da := mmWrapDeg(tg.a-st.a) * kk
			if lim := 400 * dt; math.Abs(da) > lim {
				da = math.Copysign(lim, da)
			}
			st.a = mmWrapDeg(st.a + da)
			de := (tg.e - st.e) * kk
			if lim := 260 * sc * dt; math.Abs(de) > lim {
				de = math.Copysign(lim, de)
			}
			st.e += de
			if math.Abs(mmWrapDeg(tg.a-st.a)) < 0.4 && math.Abs(tg.e-st.e) < 0.4 {
				st.a, st.e = tg.a, tg.e
			} else {
				anim = true
			}
			if st.fp < 1 {
				st.fp = math.Min(1, st.fp+dt/0.2)
				anim = anim || st.fp < 1
			}
		}
		st.ta, st.te, st.at = tg.a, tg.e, now
		placed = append(placed, boxAt(tg.a, tg.e))
		mk := func(r, e, alpha float64) mmNameLab {
			db := boxAt(r, e)
			var l mmNameLab
			l.x0, l.y0, l.x1, l.y1, l.alpha = db.x0, db.y0, db.x1, db.y1, alpha
			l.bx, l.bar, l.ms, l.col = l.x0+bar+padX, bar, ms, dots[mem[0]].col
			for j, m := range ms {
				l.base = append(l.base, l.y0+padY+float64(j)*lh+(lh+m.cap)/2)
			}
			nx, ny := math.Max(l.x0, math.Min(c.cx, l.x1)), math.Max(l.y0, math.Min(c.cy, l.y1))
			vx, vy := nx-c.cx, ny-c.cy
			if d := math.Hypot(vx, vy); d > gap+4*sc { // hộp phải dời xa chấm → vạch nối
				l.lead = true
				l.ax, l.ay, l.bx2, l.by2 = c.cx+vx/d*(c.r-0.5), c.cy+vy/d*(c.r-0.5), nx, ny
			}
			return l
		}
		if st.fp < 1 {
			sm := st.fp * st.fp * (3 - 2*st.fp)
			out = append(out, mk(st.fa, st.fe, 1-sm), mk(st.a, st.e, sm))
		} else {
			out = append(out, mk(st.a, st.e, 1))
		}
	}
	mmNameAnim.Store(anim)
	return out
}

func itoaMM(n int) string {
	if n <= 0 {
		return "0"
	}
	s := ""
	for n > 0 {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	return s
}

// vẽ hộp tên lên đĩa đã vẽ xong (BGRA nhân sẵn alpha), cắt theo mép đĩa
func mmNameDraw(pix []byte, D int, R, sc float64, labs []mmNameLab) {
	bg, white := [3]float64{9, 16, 20}, [3]float64{255, 255, 255}
	blend := func(o int, c [3]float64, t float64) {
		pix[o] = byte(math.Min(255, float64(pix[o])*(1-t)+c[2]*t+.5))
		pix[o+1] = byte(math.Min(255, float64(pix[o+1])*(1-t)+c[1]*t+.5))
		pix[o+2] = byte(math.Min(255, float64(pix[o+2])*(1-t)+c[0]*t+.5))
		pix[o+3] = byte(math.Min(255, float64(pix[o+3])*(1-t)+255*t+.5))
	}
	for _, l := range labs { // vạch nối (dưới hộp): viền tối + lõi màu bang
		if !l.lead || l.alpha <= 0.01 {
			continue
		}
		X0, X1 := int(math.Floor(math.Min(l.ax, l.bx2)+R-3)), int(math.Ceil(math.Max(l.ax, l.bx2)+R+3))
		Y0, Y1 := int(math.Floor(math.Min(l.ay, l.by2)+R-3)), int(math.Ceil(math.Max(l.ay, l.by2)+R+3))
		for y := Y0; y < Y1; y++ {
			for x := X0; x < X1; x++ {
				if x < 0 || y < 0 || x >= D || y >= D {
					continue
				}
				px, py := float64(x)+0.5-R, float64(y)+0.5-R
				clip := mmCov(math.Hypot(px, py) - (R - 1.5))
				if clip <= 0 {
					continue
				}
				d := mmSeg(px, py, l.ax, l.ay, l.bx2, l.by2)
				o := (y*D + x) * 4
				if t := mmCov(d-1.6*sc) * 0.55 * clip * l.alpha; t > 0 {
					blend(o, bg, t)
				}
				if t := mmCov(d-0.7*sc) * clip * l.alpha; t > 0 {
					blend(o, l.col, t)
				}
			}
		}
	}
	for _, l := range labs {
		if l.alpha <= 0.01 {
			continue
		}
		X0, X1 := int(math.Floor(l.x0+R))-1, int(math.Ceil(l.x1+R))+1
		Y0, Y1 := int(math.Floor(l.y0+R))-1, int(math.Ceil(l.y1+R))+1
		type org struct{ x, y float64 }
		og := make([]org, len(l.ms))
		for j, m := range l.ms {
			og[j] = org{l.bx + R - m.bx, l.base[j] + R - m.by} // 8.1: vị trí lẻ điểm ảnh → chữ lấy mẫu nội suy (lướt mượt)
		}
		for y := Y0; y < Y1; y++ {
			if y < 0 || y >= D {
				continue
			}
			for x := X0; x < X1; x++ {
				if x < 0 || x >= D {
					continue
				}
				px, py := float64(x)+0.5-R, float64(y)+0.5-R
				clip := mmCov(math.Hypot(px, py) - (R - 1.5))
				if clip <= 0 {
					continue
				}
				o := (y*D + x) * 4
				d := math.Max(math.Max(l.x0-px, px-l.x1), math.Max(l.y0-py, py-l.y1))
				if t := mmCov(d) * clip * l.alpha; t > 0 { // hộp góc vuông
					blend(o, bg, t*0.76)
					if b := mmCov(px - (l.x0 + l.bar)); b > 0 { // vạch màu bang
						blend(o, l.col, t*b)
					}
				}
				for j, m := range l.ms {
					if v := mmMaskAt(m, float64(x)-og[j].x, float64(y)-og[j].y) * clip * l.alpha; v > 0 {
						blend(o, white, v)
					}
				}
			}
		}
	}
}

// mmMaskAt: độ phủ chữ tại toạ độ lẻ (u, v) trong mặt nạ — nội suy 4 điểm ảnh lân cận (chữ đặt ở vị trí lẻ vẫn mịn, không nhảy nấc)
func mmMaskAt(m *jpMask, u, v float64) float64 {
	if m == nil || u <= -1 || v <= -1 || u >= float64(m.w) || v >= float64(m.h) {
		return 0
	}
	x0, y0 := int(math.Floor(u)), int(math.Floor(v))
	tx, ty := u-float64(x0), v-float64(y0)
	at := func(x, y int) float64 {
		if x < 0 || y < 0 || x >= m.w || y >= m.h {
			return 0
		}
		return float64(m.a[y*m.w+x])
	}
	a := at(x0, y0)*(1-tx) + at(x0+1, y0)*tx
	b := at(x0, y0+1)*(1-tx) + at(x0+1, y0+1)*tx
	return a*(1-ty) + b*ty
}
