package main

// Vẽ khung dưới đáy màn hình game (khung TỰ NUÔI + thông báo) thật nét:
//   - vẽ ở gấp đôi độ phân giải rồi thu nhỏ (khử răng cưa chữ, viền, hình tròn)
//   - góc bo tròn có độ trong suốt mượt từng điểm ảnh (UpdateLayeredWindow), không còn mép răng cưa
//   - hoạt ảnh khủng long thu nhỏ bằng bộ lọc trung bình vùng (không vỡ hạt), chạy ~40 khung hình/giây

import (
	"image"
	"math"
	"time"
	"unsafe"
)


type dib struct {
	w, h int32
	dc   uintptr
	bmp  uintptr
	pix  []byte
}

func newDIB(w, h int32) *dib {
	scr, _, _ := pGetDC.Call(0)
	defer pReleaseDC.Call(0, scr)
	bi := bitmapInfoHeader{Size: 40, Width: w, Height: -h, Planes: 1, BitCount: 32}
	var bits unsafe.Pointer
	hb, _, _ := pCreateDIBSection.Call(scr, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if hb == 0 || bits == nil {
		return nil
	}
	dc, _, _ := pCreateCompatibleDC.Call(scr)
	pSelectObject.Call(dc, hb)
	return &dib{w: w, h: h, dc: dc, bmp: hb, pix: unsafe.Slice((*byte)(bits), int(w*h*4))}
}

func (d *dib) free() {
	if d != nil {
		pDeleteDC.Call(d.dc)
		pDeleteObject.Call(d.bmp)
	}
}

var hudBufs = map[[2]int32]*dib{}

func hudBuf(w, h int32) *dib {
	k := [2]int32{w, h}
	if d := hudBufs[k]; d != nil {
		return d
	}
	if len(hudBufs) > 8 {
		for kk, d := range hudBufs {
			d.free()
			delete(hudBufs, kk)
		}
	}
	d := newDIB(w, h)
	hudBufs[k] = d
	return d
}

// hudNoDino: đang vẽ ở độ phân giải gấp đôi → bỏ qua khủng long (ghép sau bằng ảnh chất lượng cao)
var hudNoDino bool
var hudDinoRect RECT // vùng khủng long (toạ độ khung đã thu nhỏ), ovPaint ghi lại

const hudSS = 2 // hệ số vẽ phóng to

type ulwPoint struct{ X, Y int32 }
type ulwSize struct{ W, H int32 }

// hudRender: vẽ khung `name` ("ov" | "pop") kích thước w×h rồi đặt lên màn hình tại (x, y).
func hudRender(hwnd uintptr, name string, x, y, w, h int32, rad float64) {
	if w <= 0 || h <= 0 {
		return
	}
	big := hudBuf(w*hudSS, h*hudSS)
	out := hudBuf(w, h)
	if big == nil || out == nil {
		return
	}
	cr := RECT{0, 0, w * hudSS, h * hudSS}
	pSetBkMode.Call(big.dc, 1)
	hudNoDino = true
	hudPen = hudSS
	if name == "pop" {
		popPaint(big.dc, cr)
	} else {
		ovPaint(big.dc, cr)
	}
	hudPen = 1
	hudNoDino = false
	// thu nhỏ 2×2 → 1
	bw := int(w * hudSS)
	for yy := 0; yy < int(h); yy++ {
		r0 := (yy * 2) * bw * 4
		r1 := r0 + bw*4
		o := yy * int(w) * 4
		for xx := 0; xx < int(w); xx++ {
			i := r0 + xx*8
			j := r1 + xx*8
			for c := 0; c < 3; c++ {
				out.pix[o+c] = byte((int(big.pix[i+c]) + int(big.pix[i+4+c]) + int(big.pix[j+c]) + int(big.pix[j+4+c]) + 2) / 4)
			}
			out.pix[o+3] = 255
			o += 4
		}
	}
	// khủng long
	if name == "ov" {
		dr := RECT{hudDinoRect.Left / hudSS, hudDinoRect.Top / hudSS, hudDinoRect.Right / hudSS, hudDinoRect.Bottom / hudSS}
		hudDino(out, dr)
	}
	// góc bo tròn: độ phủ từng điểm ảnh + độ trong suốt chung 245/255, nhân trước alpha
	const ga = 255 // đặc hoàn toàn, không thấy nền game xuyên qua
	fw, fh := float64(w), float64(h)
	for yy := 0; yy < int(h); yy++ {
		py := float64(yy) + 0.5
		dy := math.Max(0, math.Max(rad-py, py-(fh-rad)))
		o := yy * int(w) * 4
		for xx := 0; xx < int(w); xx++ {
			cov := 1.0
			if dy > 0 {
				pxf := float64(xx) + 0.5
				dx := math.Max(0, math.Max(rad-pxf, pxf-(fw-rad)))
				if dx > 0 {
					d := math.Sqrt(dx*dx + dy*dy)
					cov = math.Max(0, math.Min(1, rad-d+0.5))
				}
			}
			a := int(cov*ga + 0.5)
			out.pix[o] = byte(int(out.pix[o]) * a / 255)
			out.pix[o+1] = byte(int(out.pix[o+1]) * a / 255)
			out.pix[o+2] = byte(int(out.pix[o+2]) * a / 255)
			out.pix[o+3] = byte(a)
			o += 4
		}
	}
	pt, sz, src := ulwPoint{x, y}, ulwSize{w, h}, ulwPoint{0, 0}
	blend := uint32(0x01FF0000) // AC_SRC_OVER, 0, 255, AC_SRC_ALPHA
	pUpdateLayeredWindow.Call(hwnd, 0, uintptr(unsafe.Pointer(&pt)), uintptr(unsafe.Pointer(&sz)), out.dc,
		uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), 2) // ULW_ALPHA
}

// Khung hình khủng long đã thu nhỏ sẵn đúng cỡ hiển thị (nhân trước alpha, BGRA)
var hudDinoCache struct {
	img    *image.NRGBA
	w, h   int
	frames [][]byte
}

func hudDino(out *dib, r RECT) {
	dino.Lock()
	img, frames, dur := dino.img, dino.frames, dino.dur
	dino.Unlock()
	if img == nil || frames <= 0 || dur <= 0 || r.W() <= 0 || r.H() <= 0 {
		return
	}
	fw, fh := img.Rect.Dx()/frames, img.Rect.Dy()
	if fw <= 0 || fh <= 0 {
		return
	}
	sc := math.Min(float64(r.W())/float64(fw), float64(r.H())/float64(fh))
	dw, dh := int(float64(fw)*sc), int(float64(fh)*sc)
	if dw <= 0 || dh <= 0 {
		return
	}
	c := &hudDinoCache
	if c.img != img || c.w != dw || c.h != dh || len(c.frames) != frames {
		c.img, c.w, c.h = img, dw, dh
		c.frames = make([][]byte, frames)
		for f := 0; f < frames; f++ {
			c.frames[f] = resampleFrame(img, f*fw, fw, fh, dw, dh)
		}
	}
	t := time.Since(started).Seconds()
	f := int(math.Mod(t, dur)/dur*float64(frames)) % frames
	src := c.frames[f]
	ox, oy := int(r.Left)+(int(r.W())-dw)/2, int(r.Top)+(int(r.H())-dh)/2
	W := int(out.w)
	for yy := 0; yy < dh; yy++ {
		ty := oy + yy
		if ty < 0 || ty >= int(out.h) {
			continue
		}
		for xx := 0; xx < dw; xx++ {
			tx := ox + xx
			if tx < 0 || tx >= W {
				continue
			}
			s := (yy*dw + xx) * 4
			a := int(src[s+3])
			if a == 0 {
				continue
			}
			o := (ty*W + tx) * 4
			for k := 0; k < 3; k++ {
				out.pix[o+k] = byte(int(src[s+k]) + int(out.pix[o+k])*(255-a)/255)
			}
		}
	}
}

// resampleFrame: thu nhỏ 1 khung hình bằng trung bình vùng có trọng số (nét, không vỡ hạt). Trả về BGRA nhân trước alpha.
func resampleFrame(img *image.NRGBA, x0, sw, sh, dw, dh int) []byte {
	out := make([]byte, dw*dh*4)
	sx, sy := float64(sw)/float64(dw), float64(sh)/float64(dh)
	for y := 0; y < dh; y++ {
		fy0, fy1 := float64(y)*sy, float64(y+1)*sy
		for x := 0; x < dw; x++ {
			fx0, fx1 := float64(x)*sx, float64(x+1)*sx
			var r, g, b, a, wsum float64
			for yy := int(fy0); yy < int(math.Ceil(fy1)) && yy < sh; yy++ {
				wy := math.Min(fy1, float64(yy+1)) - math.Max(fy0, float64(yy))
				if wy <= 0 {
					continue
				}
				for xx := int(fx0); xx < int(math.Ceil(fx1)) && xx < sw; xx++ {
					wx := math.Min(fx1, float64(xx+1)) - math.Max(fx0, float64(xx))
					if wx <= 0 {
						continue
					}
					wgt := wx * wy
					i := img.PixOffset(x0+xx, yy)
					pa := float64(img.Pix[i+3]) / 255
					r += float64(img.Pix[i]) * pa * wgt
					g += float64(img.Pix[i+1]) * pa * wgt
					b += float64(img.Pix[i+2]) * pa * wgt
					a += pa * wgt
					wsum += wgt
				}
			}
			if wsum <= 0 {
				continue
			}
			o := (y*dw + x) * 4
			out[o] = byte(math.Min(255, b/wsum+0.5))
			out[o+1] = byte(math.Min(255, g/wsum+0.5))
			out[o+2] = byte(math.Min(255, r/wsum+0.5))
			out[o+3] = byte(math.Min(255, a/wsum*255+0.5))
		}
	}
	return out
}
