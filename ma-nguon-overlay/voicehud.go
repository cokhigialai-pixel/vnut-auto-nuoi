//go:build windows

package main

// 9/12: 2 ô lục giác LOA + MIC của voice chat trên màn hình game, kiểu các ô chỉ số của game (mẫu 8 + 7, vị trí 8:
// góc trên bên trái cụm ô lục giác ở góc dưới bên phải màn hình). Chỉ hiện khi đang trong phòng voice.
//   Loa: sáng = đang nghe; mờ + gạch chéo = âm lượng nghe 0.
//   Mic: sáng + phần xanh dâng theo tiếng nói = mic đang mở; mờ + gạch chéo = mic đang tắt.
// Cửa sổ layered xuyên chuột (bấm xuyên qua vào game), vẽ bằng hàm khoảng cách (SDF) → viền mịn, có quầng sáng.

import (
	"math"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unsafe"
)

var (
	vhWnd   uintptr
	vhShown bool
	vhLevel atomic.Int64 // mức tiếng mic 0–1000 (trang voice đo)
)

func vhInit() {
	exs := uintptr(WS_EX_TOPMOST | WS_EX_TOOLWINDOW | WS_EX_LAYERED | WS_EX_NOACTIVATE | WS_EX_TRANSPARENT)
	vhWnd, _, _ = pCreateWindowExW.Call(exs, uintptr(unsafe.Pointer(u16("VNUTPopup"))), uintptr(unsafe.Pointer(u16("VNUT Voice HUD"))),
		WS_POPUP, 0, 0, 10, 10, 0, 0, hInst, 0)
	go vhLoop()
}

func vhLoop() {
	sig := ""
	lastQ := time.Time{}
	for {
		time.Sleep(90 * time.Millisecond)
		if vhWnd == 0 {
			continue
		}
		ph, _ := vcPhase.Load().(string)
		c := vcGet()
		g, inGame := gameForeground()
		want := vcWnd != 0 && ph == "in" && inGame && !overlayMode() && !tabIsOn() && isRevealed() && !srvLocked() && srvInWorld() && !lifeDead()
		if !want {
			if vhShown {
				pShowWindow.Call(vhWnd, SW_HIDE)
				vhShown = false
				sig = ""
			}
			vhLevel.Store(0)
			continue
		}
		talk := vcTalk.Load() || c.Mode == "open"
		if talk && time.Since(lastQ) > 90*time.Millisecond { // đo mức tiếng mic từ trang voice
			lastQ = time.Now()
			vcQuery("String(window.__vnutLv||0)", func(r string) {
				if v, err := strconv.ParseFloat(strings.Trim(r, "\""), 64); err == nil {
					vhLevel.Store(int64(math.Max(0, math.Min(1, v)) * 1000))
				}
			})
		}
		lvl := 0.0
		if talk {
			lvl = float64(vhLevel.Load()) / 1000
		}
		area, ok := windowRect(g)
		if !ok {
			continue
		}
		k := float64(area.Bottom-area.Top) / 1440 // HUD của game co theo chiều cao màn hình, bám góc dưới bên phải
		R := 38.1 * k // z63: ô to hơn (rộng 66, cũ 55)
		pad := 10 * k
		// z63: cùng tổ ong với ô máu / 3 ô xương — loa nằm giữa ô CỔ và ô máu, mic trên loa; khe giữa các ô đều 4 điểm ảnh
		cx1, cy1 := float64(area.Right)-159.1*k, float64(area.Bottom)-417.1*k
		cx2, cy2 := float64(area.Right)-176.1*k, float64(area.Bottom)-488.1*k
		x0, y0 := int32(cx2-R-pad), int32(cy2-R-pad)
		w, h := int32(cx1+R+pad)-x0, int32(cy1+R+pad)-y0
		ns := strconv.Itoa(int(x0)) + "," + strconv.Itoa(int(y0)) + "," + strconv.Itoa(int(w)) + "," + strconv.FormatBool(c.Out > 0) + strconv.FormatBool(talk) + strconv.Itoa(int(lvl*20))
		if ns != sig || !vhShown {
			vhDraw(x0, y0, w, h, cx1-float64(x0), cx2-float64(x0), cy1-float64(y0), cy2-float64(y0), R, c.Out > 0, talk, lvl)
			sig = ns
		}
		if !vhShown {
			pShowWindow.Call(vhWnd, 8) // SW_SHOWNA
			vhShown = true
		}
	}
}

func vhCov(d float64) float64 { return math.Max(0, math.Min(1, 0.5-d)) }

// khoảng cách tới lục giác đáy phẳng (ri = bán kính trong)
func vhHex(px, py, ri float64) float64 {
	kx, ky, kz := -0.866025404, 0.5, 0.577350269
	px, py = math.Abs(px), math.Abs(py)
	// lục giác đỉnh trái/phải (đáy phẳng): đổi trục
	px, py = py, px
	d := math.Min(kx*px+ky*py, 0)
	px -= 2 * d * kx
	py -= 2 * d * ky
	cx := math.Max(-kz*ri, math.Min(kz*ri, px))
	px -= cx
	py -= ri
	l := math.Hypot(px, py)
	if py < 0 {
		return -l
	}
	return l
}

func vhSeg(px, py, ax, ay, bx, by float64) float64 {
	pax, pay, bax, bay := px-ax, py-ay, bx-ax, by-ay
	h := math.Max(0, math.Min(1, (pax*bax+pay*bay)/(bax*bax+bay*bay)))
	return math.Hypot(pax-bax*h, pay-bay*h)
}

func vhBox(px, py, hx, hy, r float64) float64 {
	qx, qy := math.Abs(px)-hx+r, math.Abs(py)-hy+r
	return math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) + math.Min(math.Max(qx, qy), 0) - r
}

// cung tròn tâm (0,0) bán kính rad, nét dày t, giới hạn góc quanh hướng (dx,dy) ±half (radian)
func vhArc(px, py, rad, t, dirx, diry, half float64) float64 {
	a := math.Atan2(py, px) - math.Atan2(diry, dirx)
	for a > math.Pi {
		a -= 2 * math.Pi
	}
	for a < -math.Pi {
		a += 2 * math.Pi
	}
	if math.Abs(a) <= half {
		return math.Abs(math.Hypot(px, py)-rad) - t/2
	}
	e := math.Atan2(diry, dirx) + math.Copysign(half, a)
	return math.Hypot(px-rad*math.Cos(e), py-rad*math.Sin(e)) - t/2
}

// hình loa (s = R/34)
func sdSpeaker(px, py, s float64, on bool) float64 {
	px, py = px/s, py/s
	d := vhBox(px+10.5, py, 3.5, 6, 0.5)
	// loa hình phễu: tam giác (-7,-6)(3,-15)(3,15)(-7,6) xấp xỉ bằng hộp nghiêng
	if px >= -7 && px <= 3 {
		hh := 6 + (px+7)*0.9
		d = math.Min(d, math.Max(math.Abs(py)-hh, math.Max(-7-px, px-3)))
	}
	if on {
		d = math.Min(d, vhArc(px-1, py, 9, 3, 1, 0, 0.95))
		d = math.Min(d, vhArc(px-1, py, 15, 3, 1, 0, 0.95))
	} else {
		d = math.Min(d, vhSeg(px, py, 8, -6, 18, 6)-1.6)
		d = math.Min(d, vhSeg(px, py, 18, -6, 8, 6)-1.6)
	}
	return d * s
}

// hình mic
func sdMic(px, py, s float64, on bool) float64 {
	px, py = px/s, py/s
	d := vhBox(px, py+6, 6, 11, 6)
	d = math.Min(d, vhArc(px, py+1, 11, 3, 0, 1, 1.6))
	d = math.Min(d, vhSeg(px, py, 0, 11, 0, 17)-1.5)
	d = math.Min(d, vhSeg(px, py, -6, 17, 6, 17)-1.5)
	if !on {
		d = math.Min(d, vhSeg(px, py, -15, -17, 15, 17)-2)
	}
	return d * s
}

func vhDraw(x0, y0, w, h int32, c1, c2, cy1, cy2, R float64, spkOn, micOn bool, lvl float64) {
	d := newDIB(w, h)
	if d == nil {
		return
	}
	defer d.free()
	n := int(w) * int(h)
	line := make([]float64, n) // độ phủ viền + hình (để làm quầng sáng)
	type cell struct {
		cx   float64
		cy   float64
		on   bool
		mic  bool
		fill float64
	}
	cells := []cell{{c1, cy1, spkOn, false, 0}, {c2, cy2, micOn, true, lvl}}
	ri := R * 0.866
	s := R / 34
	col := func(on bool) (float64, float64, float64) {
		if on {
			return 142, 236, 245
		}
		return 70, 120, 126
	}
	for _, c := range cells {
		r0, g0, b0 := col(c.on)
		for y := 0; y < int(h); y++ {
			for x := 0; x < int(w); x++ {
				px, py := float64(x)+0.5-c.cx, float64(y)+0.5-c.cy
				dh := vhHex(px, py, ri)
				if dh > 3 {
					continue
				}
				o := (y*int(w) + x) * 4
				inside := vhCov(dh)
				// z63: nền như ô game — gần trong suốt, phủ nhẹ màu ô, mép trong sáng dần (cũ: nền tối 78%)
				e := math.Max(0, 1-math.Max(0, -dh)/(7*s))
				a := inside * 0.45
				rr, gg, bb := 10*a, 88*a, 98*a // lớp nền sẫm trong suốt như ô game
				if !c.on {
					rr, gg, bb = 6*a, 40*a, 46*a
				}
				if eg := inside * 0.12 * e * e; eg > 0 { // sáng nhẹ mép trong
					rr, gg, bb = r0*eg+rr*(1-eg), g0*eg+gg*(1-eg), b0*eg+bb*(1-eg)
					a = eg + a*(1-eg)
				}
				// phần xanh dâng theo tiếng nói (mic)
				if c.mic && c.on && c.fill > 0.02 && py > ri-2*ri*c.fill {
					fa := inside * 0.43
					rr, gg, bb = rr*(1-fa)+142*fa, gg*(1-fa)+236*fa, bb*(1-fa)+245*fa
					a = a + fa*(1-a)
				}
				// viền dày dịu màu (như ô game)
				bd := vhCov(math.Abs(dh+1.6*s)-1.6*s) * 0.95
				var gd float64
				if c.mic {
					gd = vhCov(sdMic(px, py+1*s, s, c.on))
				} else {
					gd = vhCov(sdSpeaker(px, py, s, c.on))
				}
				over := func(cr, cg, cb, ca float64) { // phủ màu lên điểm ảnh (đã nhân trước độ trong)
					rr, gg, bb = cr*ca+rr*(1-ca), cg*ca+gg*(1-ca), cb*ca+bb*(1-ca)
					a = ca + a*(1-ca)
				}
				over(r0*0.8, g0*0.8, b0*0.8, bd*0.97)
				wt := 0.72 // hình trắng ánh màu ô; đang tắt → giữ màu tối
				if !c.on {
					wt = 0.15
				}
				over(r0+(255-r0)*wt, g0+(255-g0)*wt, b0+(255-b0)*wt, gd)
				if c.on {
					line[y*int(w)+x] = math.Max(line[y*int(w)+x], math.Max(bd*0.4, gd))
				}
				d.pix[o], d.pix[o+1], d.pix[o+2], d.pix[o+3] = byte(bb+.5), byte(gg+.5), byte(rr+.5), byte(a*255+.5)
			}
		}
	}
	// quầng sáng xanh quanh viền + hình
	gl := make([]byte, n*4)
	for i := 0; i < n; i++ {
		v := byte(line[i] * 255)
		gl[i*4], gl[i*4+1], gl[i*4+2] = v, v, v
	}
	rad := int(4*s + 1)
	wtBlur(gl, int(w), int(h), rad)
	wtBlur(gl, int(w), int(h), rad)
	for i := 0; i < n; i++ {
		ga := float64(gl[i*4+1]) / 255 * 0.55
		if ga < 0.004 {
			continue
		}
		o := i * 4
		a := float64(d.pix[o+3]) / 255
		na := a + ga*(1-a)
		d.pix[o] = byte(float64(d.pix[o]) + 245*ga*(1-a))
		d.pix[o+1] = byte(float64(d.pix[o+1]) + 236*ga*(1-a))
		d.pix[o+2] = byte(float64(d.pix[o+2]) + 142*ga*(1-a))
		d.pix[o+3] = byte(na*255 + .5)
	}
	pt, sz, src := ulwPoint{x0, y0}, ulwSize{w, h}, ulwPoint{0, 0}
	blend := uint32(0x01FF0000)
	pUpdateLayeredWindow.Call(vhWnd, 0, uintptr(unsafe.Pointer(&pt)), uintptr(unsafe.Pointer(&sz)), d.dc,
		uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), 2)
	setPos(vhWnd, HWND_TOPMOST, x0, y0, w, h, SWP_NOACTIVATE|SWP_SHOWWINDOW)
}
