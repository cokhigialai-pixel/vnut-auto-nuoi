//go:build windows

package main

// 7/12: nhãn nhỏ cố định góc dưới bên trái màn hình game: "F4 · TRỢ LÝ AI" (bấm F4 mở trợ lý).
// Chỉ hiện khi đang ở trong server Viet Nam Ultra, app đang ẩn, không có popup hạ gục.

import (
	"bytes"
	_ "embed"
	"image"
	"image/png"
	"math"
	"math/rand"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"
)

//go:embed ai_avatar.png
var aiAvatarPNG []byte

var aiAvatar image.Image

func aiAvatarImg() image.Image {
	if aiAvatar == nil {
		if im, err := png.Decode(bytes.NewReader(aiAvatarPNG)); err == nil {
			aiAvatar = im
		}
	}
	return aiAvatar
}

var (
	aiLblWnd   uintptr
	aiLblShown bool
)

func aiLabelInit() {
	exs := uintptr(WS_EX_TOPMOST | WS_EX_TOOLWINDOW | WS_EX_LAYERED | WS_EX_NOACTIVATE | WS_EX_TRANSPARENT)
	aiLblWnd, _, _ = pCreateWindowExW.Call(exs, uintptr(unsafe.Pointer(u16("VNUTOverlay"))), uintptr(unsafe.Pointer(u16("VNUT AI"))),
		WS_POPUP, 0, 0, 10, 10, 0, 0, hInst, 0)
	aiFigInit()
	// 7/12: bong bóng hỏi thăm — tạo sẵn ở đây (luồng giao diện). Bản 121–127 tạo lúc chạy trên luồng phụ không có vòng nhận tin
	// → lệnh ẩn / hiện từ luồng khác chờ mãi → kẹt cả app (F4 / TAB không mở lại được).
	aiCloudWnd, _, _ = pCreateWindowExW.Call(exs, uintptr(unsafe.Pointer(u16("VNUTOverlay"))), uintptr(unsafe.Pointer(u16("VNUT AI Cloud"))),
		WS_POPUP, 0, 0, 10, 10, 0, 0, hInst, 0)
	aiCoverWnd, _, _ = pCreateWindowExW.Call(exs, uintptr(unsafe.Pointer(u16("VNUTOverlay"))), uintptr(unsafe.Pointer(u16("VNUT AI Cover"))),
		WS_POPUP, 0, 0, 10, 10, 0, 0, hInst, 0)
	go aiLabelLoop()
	go rexLoop() // 7/12: T-Rex đánh xong hồi máu
	go aiLabelAnim()
}

func aiLabelLoop() {
	var last RECT
	for {
		time.Sleep(400 * time.Millisecond)
		aiFigTick()
		g, inGame := gameForeground()
		want := inGame && !overlayMode() && !tabIsOn() && isRevealed() && !srvLocked() && srvInWorld() && len(kpActive) == 0 && !lifeDead()
		if !want {
			if aiLblShown {
				pShowWindow.Call(aiLblWnd, SW_HIDE)
				aiLblShown = false
				aiLblMu.Lock()
				aiCloudHideNow()
				aiLblMu.Unlock()
			}
			continue
		}
		area, ok := windowRect(g)
		if !ok {
			continue
		}
		k := dpiOf(g)
		h := int32(92 * k)   // hình cô trợ lý đứng bên trái + thanh chữ nhỏ phía dưới
		w := aiLabelWidth(h) // đo chữ thật → thanh vừa đủ dài, không bị cắt chữ
		x, y := area.Left+int32(12*k), area.Bottom-h-int32(12*k)
		r := RECT{x, y, x + w, y + h}
		if r != last || !aiLblShown {
			aiLblMu.Lock()
			aiLabelBuild(w, h)
			aiLblPos = r
			aiLabelFrame()
			aiLblMu.Unlock()
			setPos(aiLblWnd, HWND_TOPMOST, x, y, w, h, SWP_NOACTIVATE|SWP_SHOWWINDOW)
			last = r
		} else if !isVisible(aiLblWnd) {
			pShowWindow.Call(aiLblWnd, 8) // SW_SHOWNA
		}
		aiLblShown = true
	}
}

var aiLblBuf *dib

/*
7/12: nhãn F4 có hiệu ứng: viền + quầng sáng xanh nhịp thở, vệt sáng lướt qua thanh chữ, ô F4 sáng nhấp nháy.

	Vẽ lại ~25 hình/giây trên ô nhỏ (~280×90) chỉ khi nhãn đang hiện → tốn rất ít CPU.
*/
var (
	aiLblMu   sync.Mutex
	aiLblPos  RECT
	aiLblBase []byte    // thanh chữ (chưa hiệu ứng), nhân trước alpha
	aiLblFig  []byte    // hình cô trợ lý (nhân trước alpha), cỡ w×h, chỗ trống = 0
	aiLblGlow []float32 // độ sáng quầng (0..1) quanh thanh
	aiLblEdge []bool    // điểm ảnh viền thanh
	aiLblKey  RECT
	aiLblBar  RECT
	aiLblT0   = time.Now()
)

func aiLabelBuild(w, h int32) {
	if aiLblBuf == nil || aiLblBuf.w != w || aiLblBuf.h != h {
		if aiLblBuf != nil {
			aiLblBuf.free()
		}
		aiLblBuf = newDIB(w, h)
	}
	d := aiLblBuf
	if d == nil {
		return
	}
	for i := range d.pix {
		d.pix[i] = 0
	}
	fig := h
	bh := h * 24 / 92
	g := h / 12 // chỗ cho quầng sáng
	kx := fig + h/40
	kh := bh * 66 / 100
	fh := int32(float64(bh) * 0.5)
	f, _, _ := pCreateFontW.Call(uintptr(-fh), 0, 0, 0, 800, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(u16("Segoe UI"))))
	of, _, _ := pSelectObject.Call(d.dc, f)
	txt := aiLblText
	mr := RECT{0, 0, 3000, 200}
	pDrawTextW.Call(d.dc, uintptr(unsafe.Pointer(u16(txt))), ^uintptr(0), uintptr(unsafe.Pointer(&mr)), 0x400|0x20)
	br := kx + kh*13/10 + bh/4 + (mr.Right - mr.Left) + bh/3 + 2 + fh*7/10 // thanh vừa khít chữ (dư chút cho dấu)
	if br > w-g {
		br = w - g
	}
	bar := RECT{fig * 60 / 100, h - bh - g, br, h - g}
	bg, _, _ := pCreateSolidBrush.Call(rgb(0x05, 0x24, 0x13))
	pFillRect.Call(d.dc, uintptr(unsafe.Pointer(&bar)), bg)
	pDeleteObject.Call(bg)
	key := RECT{kx, bar.Top + (bh-kh)/2, kx + kh*13/10, bar.Top + (bh-kh)/2 + kh}
	pSetBkMode.Call(d.dc, 1)
	tr := RECT{key.Right + bh/4, bar.Top, bar.Right - bh/5, bar.Bottom}
	pSetTextColor.Call(d.dc, rgb(0xe4, 0xff, 0xec))
	pDrawTextW.Call(d.dc, uintptr(unsafe.Pointer(u16(txt))), ^uintptr(0), uintptr(unsafe.Pointer(&tr)), 0x24)
	pSelectObject.Call(d.dc, of)
	pDeleteObject.Call(f)
	pGdiFlush.Call()
	n := int(w * h)
	aiLblBase = make([]byte, n*4)
	aiLblGlow = make([]float32, n)
	aiLblEdge = make([]bool, n)
	bw := h / 46
	if bw < 1 {
		bw = 1
	}
	for yy := int32(0); yy < h; yy++ {
		for xx := int32(0); xx < w; xx++ {
			i := int(yy)*int(w) + int(xx)
			o := i * 4
			in := xx >= bar.Left && xx < bar.Right && yy >= bar.Top && yy < bar.Bottom
			if in {
				aiLblBase[o], aiLblBase[o+1], aiLblBase[o+2], aiLblBase[o+3] = d.pix[o], d.pix[o+1], d.pix[o+2], 255
				if xx < bar.Left+bw || xx >= bar.Right-bw || yy < bar.Top+bw || yy >= bar.Bottom-bw {
					aiLblEdge[i] = true
				}
				continue
			}
			dx := math.Max(0, math.Max(float64(bar.Left-xx), float64(xx-bar.Right+1)))
			dy := math.Max(0, math.Max(float64(bar.Top-yy), float64(yy-bar.Bottom+1)))
			dd := math.Sqrt(dx*dx + dy*dy)
			if dd < float64(g) {
				q := 1 - dd/float64(g)
				aiLblGlow[i] = float32(q * q)
			}
		}
	}
	// hình cô trợ lý
	aiLblFig = make([]byte, n*4)
	for i := range d.pix {
		d.pix[i] = 0
	}
	aiFigBlend(d, fig)
	copy(aiLblFig, d.pix)
	aiLblKey, aiLblBar = key, bar
	aiLblBW = w
	aiLblBH = h
}

// aiLabelFrame: ghép 1 hình theo thời gian rồi đưa lên màn hình (gọi khi đang giữ aiLblMu)
func aiLabelFrame() {
	d := aiLblBuf
	if d == nil || len(aiLblBase) != len(d.pix) {
		return
	}
	w, h := d.w, d.h
	t := time.Since(aiLblT0).Seconds()
	pulse := 0.5 + 0.5*math.Sin(t*2*math.Pi/1.6) // nhịp thở 1,6 giây
	cr := aiLblCurRight()                        // mép phải thanh lúc đang thu / mở (có thể dựng lại thanh theo câu mới → tính trước khi chép)
	if len(aiLblBase) != len(d.pix) {
		return
	}
	copy(d.pix, aiLblBase)
	animating := cr < aiLblBar.Right
	// viền: xanh → xanh sáng
	er, eg, eb := 95+(190-95)*pulse, 211+(255-211)*pulse, 138+(215-138)*pulse
	// quầng sáng
	ga := 0.35 + 0.55*pulse
	// vệt sáng lướt qua thanh mỗi 2,8 giây
	bar := aiLblBar
	bwid := float64(bar.H()) * 1.4
	span := float64(bar.W()) + bwid*2
	ph := math.Mod(t, 2.8) / 1.1 // lướt trong 1,1 giây đầu, nghỉ phần còn lại
	sx := float64(bar.Left) - bwid + ph*span
	key := aiLblKey
	kb := 0.75 + 0.25*pulse
	for yy := int32(0); yy < h; yy++ {
		for xx := int32(0); xx < w; xx++ {
			i := int(yy)*int(w) + int(xx)
			o := i * 4
			if animating {
				inV := yy >= aiLblBar.Top && yy < aiLblBar.Bottom
				if xx >= cr || !inV {
					d.pix[o], d.pix[o+1], d.pix[o+2], d.pix[o+3] = 0, 0, 0, 0
					continue
				}
				if xx >= cr-2 || xx < aiLblBar.Left+2 || yy < aiLblBar.Top+2 || yy >= aiLblBar.Bottom-2 {
					d.pix[o], d.pix[o+1], d.pix[o+2] = byte(eb), byte(eg), byte(er)
				} else if xx >= key.Left && xx < key.Right && yy >= key.Top && yy < key.Bottom {
					d.pix[o], d.pix[o+1], d.pix[o+2] = byte(138*kb+40*pulse), byte(math.Min(255, 211*kb+44*pulse)), byte(95*kb+60*pulse)
				}
				continue
			}
			if aiLblEdge[i] {
				d.pix[o], d.pix[o+1], d.pix[o+2] = byte(eb), byte(eg), byte(er)
			} else if gl := aiLblGlow[i]; gl > 0 {
				a := float64(gl) * ga
				d.pix[o], d.pix[o+1], d.pix[o+2], d.pix[o+3] = byte(138*a), byte(211*a), byte(95*a), byte(255*a)
			}
			if xx >= key.Left && xx < key.Right && yy >= key.Top && yy < key.Bottom {
				d.pix[o], d.pix[o+1], d.pix[o+2] = byte(138*kb+40*pulse), byte(math.Min(255, 211*kb+44*pulse)), byte(95*kb+60*pulse)
			}
			if ph < 1 && xx >= bar.Left && xx < bar.Right && yy >= bar.Top && yy < bar.Bottom {
				c := float64(xx) - float64(yy-bar.Top)*0.6 - sx
				if c > 0 && c < bwid {
					v := 1 - math.Abs(c/bwid*2-1)
					v = v * v * 0.55
					d.pix[o] = byte(math.Min(255, float64(d.pix[o])+255*v))
					d.pix[o+1] = byte(math.Min(255, float64(d.pix[o+1])+255*v))
					d.pix[o+2] = byte(math.Min(255, float64(d.pix[o+2])+255*v))
				}
			}
		}
	}
	// chữ F4 (vẽ sau ô sáng)
	if animating && cr < key.Right {
		goto fig
	}
	{
		fh := int32(float64(aiLblBar.H()) * 0.5)
		f, _, _ := pCreateFontW.Call(uintptr(-fh), 0, 0, 0, 900, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(u16("Segoe UI"))))
		of, _, _ := pSelectObject.Call(d.dc, f)
		pSetBkMode.Call(d.dc, 1)
		pSetTextColor.Call(d.dc, rgb(0x03, 0x1c, 0x0d))
		pDrawTextW.Call(d.dc, uintptr(unsafe.Pointer(u16("F4"))), ^uintptr(0), uintptr(unsafe.Pointer(&key)), 0x25)
		pSelectObject.Call(d.dc, of)
		pDeleteObject.Call(f)
		pGdiFlush.Call()
		for yy := key.Top; yy < key.Bottom; yy++ { // GDI xoá alpha chỗ chữ → đặt lại đặc
			for xx := key.Left; xx < key.Right; xx++ {
				d.pix[(int(yy)*int(w)+int(xx))*4+3] = 255
			}
		}
	}
fig:
	// hình cô trợ lý đè lên trên
	for i := 0; i+3 < len(d.pix); i += 4 {
		fa := aiLblFig[i+3]
		if fa == 0 {
			continue
		}
		ia := 255 - int(fa)
		d.pix[i] = byte(int(aiLblFig[i]) + int(d.pix[i])*ia/255)
		d.pix[i+1] = byte(int(aiLblFig[i+1]) + int(d.pix[i+1])*ia/255)
		d.pix[i+2] = byte(int(aiLblFig[i+2]) + int(d.pix[i+2])*ia/255)
		d.pix[i+3] = byte(int(fa) + int(d.pix[i+3])*ia/255)
	}
	p := aiLblPos
	pt, sz, src := ulwPoint{p.Left, p.Top}, ulwSize{w, h}, ulwPoint{0, 0}
	blend := uint32(0x01FF0000)
	pUpdateLayeredWindow.Call(aiLblWnd, 0, uintptr(unsafe.Pointer(&pt)), uintptr(unsafe.Pointer(&sz)), d.dc,
		uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), 2)
}

func aiLabelAnim() {
	for {
		time.Sleep(40 * time.Millisecond)
		if !aiLblShown {
			time.Sleep(300 * time.Millisecond)
			continue
		}
		aiLblMu.Lock()
		aiLblSchedule()
		aiLabelFrame()
		if aiCloudVis || aiCloudOn {
			aiCloudTick()
		}
		aiLblMu.Unlock()
	}
}

// aiFigBlend: vẽ hình cô trợ lý cỡ fig×fig ở góc trên trái của d (thu nhỏ trung bình theo vùng, nhân trước alpha).
func aiFigBlend(d *dib, fig int32) {
	w, h := d.w, d.h
	if im := aiAvatarImg(); im != nil {
		bb := im.Bounds()
		sw, sh := float64(bb.Dx())/float64(fig), float64(bb.Dy())/float64(fig)
		for yy := int32(0); yy < fig && yy < h; yy++ {
			for xx := int32(0); xx < fig && xx < w; xx++ {
				x0, y0 := int(float64(xx)*sw), int(float64(yy)*sh)
				x1, y1 := int(float64(xx+1)*sw), int(float64(yy+1)*sh)
				if x1 <= x0 {
					x1 = x0 + 1
				}
				if y1 <= y0 {
					y1 = y0 + 1
				}
				var R, G, B, A, n float64
				for sy := y0; sy < y1; sy++ {
					for sx := x0; sx < x1; sx++ {
						r, g, b, a := im.At(bb.Min.X+sx, bb.Min.Y+sy).RGBA() // đã nhân trước alpha
						R += float64(r >> 8)
						G += float64(g >> 8)
						B += float64(b >> 8)
						A += float64(a >> 8)
						n++
					}
				}
				R, G, B, A = R/n, G/n, B/n, A/n
				if A < 1 {
					continue
				}
				o := (int(yy)*int(w) + int(xx)) * 4
				ia := 1 - A/255
				d.pix[o] = byte(math.Min(255, B+float64(d.pix[o])*ia))
				d.pix[o+1] = byte(math.Min(255, G+float64(d.pix[o+1])*ia))
				d.pix[o+2] = byte(math.Min(255, R+float64(d.pix[o+2])*ia))
				d.pix[o+3] = byte(math.Min(255, A+float64(d.pix[o+3])*ia))
			}
		}
	}
}

/* ---------- 7/12: hình cô trợ lý đứng ngoài khung chat riêng (F4) — cửa sổ trong suốt riêng ---------- */
var (
	aiFigWnd   uintptr
	aiFigShown bool
	aiFigBuf   *dib
	aiFigLast  RECT
	aiTbHid    bool
)

func aiFigInit() {
	exs := uintptr(WS_EX_TOPMOST | WS_EX_TOOLWINDOW | WS_EX_LAYERED | WS_EX_NOACTIVATE | WS_EX_TRANSPARENT)
	aiFigWnd, _, _ = pCreateWindowExW.Call(exs, uintptr(unsafe.Pointer(u16("VNUTOverlay"))), uintptr(unsafe.Pointer(u16("VNUT AI Fig"))),
		WS_POPUP, 0, 0, 10, 10, 0, 0, hInst, 0)
}

func aiFigHide() {
	if aiFigShown {
		pShowWindow.Call(aiFigWnd, SW_HIDE)
		aiFigShown = false
	}
}

// aiFigTick: gọi định kỳ — chỉ hiện khi khung chat riêng đang ở trước
func aiFigTick() {
	if aiFigWnd == 0 {
		return
	}
	app := findAppWindow()
	fg := foreground()
	if !aiOnly.Load() || app == 0 || !(aiFigForce || fg == app || fg == aiFigWnd) {
		aiFigHide()
		if aiTbHid && !aiOnlyClosing() {
			aiTbHid = false
			setTaskbarHidden(false) // rời khung chat (bấm vào game / phím Windows / app khác) → trả lại thanh Taskbar
		}
		return
	}
	if !aiTbHid {
		aiTbHid = true
		setTaskbarHidden(true) // 7/12: đang chat F4 trên game → ẩn thanh Taskbar của Windows
	}
	r, ok := windowRect(app)
	if !ok {
		aiFigHide()
		return
	}
	k := dpiOf(app)
	sz := int32(170 * k)
	x, y := r.Left-sz+int32(14*k), r.Top+int32(4*k)
	nr := RECT{x, y, x + sz, y + sz}
	if nr != aiFigLast || !aiFigShown {
		if aiFigBuf == nil || aiFigBuf.w != sz {
			if aiFigBuf != nil {
				aiFigBuf.free()
			}
			aiFigBuf = newDIB(sz, sz)
		}
		if aiFigBuf == nil {
			return
		}
		for i := range aiFigBuf.pix {
			aiFigBuf.pix[i] = 0
		}
		aiFigBlend(aiFigBuf, sz)
		pt, s2, src := ulwPoint{x, y}, ulwSize{sz, sz}, ulwPoint{0, 0}
		blend := uint32(0x01FF0000)
		pUpdateLayeredWindow.Call(aiFigWnd, 0, uintptr(unsafe.Pointer(&pt)), uintptr(unsafe.Pointer(&s2)), aiFigBuf.dc,
			uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), 2)
		setPos(aiFigWnd, HWND_TOPMOST, x, y, sz, sz, SWP_NOACTIVATE|SWP_SHOWWINDOW)
		aiFigLast = nr
		aiFigShown = true
	}
}

/* ---------- 7/12: tấm phủ tối che app trong lúc đổi sang / ra khỏi khung chat riêng (không loé menu tab) ---------- */
var (
	aiCoverWnd uintptr
	aiCoverBuf *dib
)

func aiCoverShow(x, y, w, h int32) {
	if aiCoverWnd == 0 || w <= 0 || h <= 0 {
		return
	}
	if aiCoverBuf == nil || aiCoverBuf.w != w || aiCoverBuf.h != h {
		if aiCoverBuf != nil {
			aiCoverBuf.free()
		}
		aiCoverBuf = newDIB(w, h)
	}
	d := aiCoverBuf
	if d == nil {
		return
	}
	// 7/12: vẽ sẵn khung chat (tiêu đề, ô nhập, nút GỬI) giống khung thật → bấm F4 lần đầu cũng thấy khung chat ngay
	k := float64(w) / 450
	px := func(v float64) int32 { return int32(v*k + 0.5) }
	fill := func(r RECT, c uintptr) {
		b, _, _ := pCreateSolidBrush.Call(c)
		pFillRect.Call(d.dc, uintptr(unsafe.Pointer(&r)), b)
		pDeleteObject.Call(b)
	}
	frame := func(r RECT, c uintptr, t int32) {
		fill(RECT{r.Left, r.Top, r.Right, r.Top + t}, c)
		fill(RECT{r.Left, r.Bottom - t, r.Right, r.Bottom}, c)
		fill(RECT{r.Left, r.Top, r.Left + t, r.Bottom}, c)
		fill(RECT{r.Right - t, r.Top, r.Right, r.Bottom}, c)
	}
	text := func(r RECT, s string, size float64, weight int, c uintptr, flags uintptr) {
		f, _, _ := pCreateFontW.Call(uintptr(-px(size)), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(u16("Segoe UI"))))
		of, _, _ := pSelectObject.Call(d.dc, f)
		pSetBkMode.Call(d.dc, 1)
		pSetTextColor.Call(d.dc, c)
		pDrawTextW.Call(d.dc, uintptr(unsafe.Pointer(u16(s))), ^uintptr(0), uintptr(unsafe.Pointer(&r)), flags)
		pSelectObject.Call(d.dc, of)
		pDeleteObject.Call(f)
	}
	fill(RECT{0, 0, w, h}, rgb(0x03, 0x14, 0x18))
	hd := px(78)
	fill(RECT{0, 0, w, hd}, rgb(0x0a, 0x2c, 0x26))
	fill(RECT{0, hd, w, hd + 1}, rgb(0x2e, 0x5a, 0x60))
	text(RECT{px(18), px(14), w - px(70), px(46)}, "TRỢ LÝ VNUT", 21, 800, rgb(0xff, 0xff, 0xff), 0x20|0x4)
	text(RECT{px(18), px(46), w - px(70), px(68)}, "Hỏi về app, nhiệm vụ, gói thành viên", 13, 500, rgb(0xc8, 0xe6, 0xea), 0x20)
	xb := RECT{w - px(58), px(20), w - px(18), px(60)}
	fill(xb, rgb(0x02, 0x0a, 0x0c))
	frame(xb, rgb(0x5a, 0x9a, 0xa2), 1)
	text(xb, "✕", 16, 600, rgb(0xff, 0xff, 0xff), 0x25)
	gr := RECT{px(18), hd + px(18), w - px(18), hd + px(150)}
	fill(gr, rgb(0x08, 0x26, 0x1e))
	frame(gr, rgb(0x2f, 0x7a, 0x52), 1)
	text(RECT{gr.Left + px(16), gr.Top + px(12), gr.Right - px(10), gr.Top + px(40)}, "👋 Chào bạn!", 16, 800, rgb(0xff, 0xff, 0xff), 0x20)
	ft := h - px(120)
	fill(RECT{0, ft, w, ft + 1}, rgb(0x2e, 0x5a, 0x60))
	in := RECT{px(18), ft + px(16), w - px(124), h - px(40)}
	fill(in, rgb(0, 0, 0))
	frame(in, rgb(0x55, 0x8f, 0x96), 1)
	text(RECT{in.Left + px(12), in.Top + px(8), in.Right - px(6), in.Top + px(36)}, "Nhập câu hỏi… (Enter để gửi)", 15, 500, rgb(0x8a, 0x9a, 0xa0), 0x20)
	gb := RECT{w - px(112), ft + px(16), w - px(18), h - px(40)}
	fill(gb, rgb(0x5f, 0xd3, 0x8a))
	text(gb, "GỬI", 16, 800, rgb(0x04, 0x21, 0x0f), 0x25)
	frame(RECT{0, 0, w, h}, rgb(0x8e, 0xec, 0xf5), 2)
	pGdiFlush.Call()
	for i := 3; i < len(d.pix); i += 4 {
		d.pix[i] = 255
	}
	pt, sz, src := ulwPoint{x, y}, ulwSize{w, h}, ulwPoint{0, 0}
	blend := uint32(0x01FF0000)
	pUpdateLayeredWindow.Call(aiCoverWnd, 0, uintptr(unsafe.Pointer(&pt)), uintptr(unsafe.Pointer(&sz)), d.dc,
		uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), 2)
	setPos(aiCoverWnd, HWND_TOPMOST, x, y, w, h, SWP_NOACTIVATE|SWP_SHOWWINDOW)
}

func aiCoverHide() {
	if aiCoverWnd != 0 {
		pShowWindow.Call(aiCoverWnd, SW_HIDE)
	}
}

// aiCoverShot: chụp màn hình hiện tại (game) lên tấm phủ → mở app (TAB) ngay sau khi dùng khung chat riêng:
// app còn giữ khung hình cũ (khung chat) thì người chơi chỉ thấy game đứng yên trong lúc app vẽ lại.
var aiStale atomic.Bool

func aiCoverShot(mon RECT) bool {
	w, h := mon.W(), mon.H()
	if aiCoverWnd == 0 || w < 100 || h < 100 {
		return false
	}
	if aiCoverBuf == nil || aiCoverBuf.w != w || aiCoverBuf.h != h {
		if aiCoverBuf != nil {
			aiCoverBuf.free()
		}
		aiCoverBuf = newDIB(w, h)
	}
	d := aiCoverBuf
	if d == nil {
		return false
	}
	scr, _, _ := pGetDC.Call(0)
	if scr == 0 {
		return false
	}
	r, _, _ := pBitBlt.Call(d.dc, 0, 0, uintptr(w), uintptr(h), scr, uintptr(mon.Left), uintptr(mon.Top), 0x00CC0020)
	pReleaseDC.Call(0, scr)
	if r == 0 {
		return false
	}
	for i := 3; i < len(d.pix); i += 4 {
		d.pix[i] = 255
	}
	pt, sz, src := ulwPoint{mon.Left, mon.Top}, ulwSize{w, h}, ulwPoint{0, 0}
	blend := uint32(0x01FF0000)
	pUpdateLayeredWindow.Call(aiCoverWnd, 0, uintptr(unsafe.Pointer(&pt)), uintptr(unsafe.Pointer(&sz)), d.dc,
		uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), 2)
	setPos(aiCoverWnd, HWND_TOPMOST, mon.Left, mon.Top, w, h, SWP_NOACTIVATE|SWP_SHOWWINDOW)
	return true
}

// 7/12: ảnh chụp khung chat lần trước → bấm F4 hiện ngay ảnh này (giống hệt khung chat) trong lúc app đổi giao diện
var aiSnap *dib

func aiSnapTake(r RECT) {
	w, h := r.W(), r.H()
	if w < 50 || h < 50 {
		return
	}
	if aiSnap == nil || aiSnap.w != w || aiSnap.h != h {
		if aiSnap != nil {
			aiSnap.free()
		}
		aiSnap = newDIB(w, h)
	}
	if aiSnap == nil {
		return
	}
	scr, _, _ := pGetDC.Call(0)
	if scr == 0 {
		return
	}
	pBitBlt.Call(aiSnap.dc, 0, 0, uintptr(w), uintptr(h), scr, uintptr(r.Left), uintptr(r.Top), 0x00CC0020)
	pReleaseDC.Call(0, scr)
	for i := 3; i < len(aiSnap.pix); i += 4 {
		aiSnap.pix[i] = 255
	}
}

// aiCoverSnap: hiện ảnh khung chat lần trước đúng chỗ (x, y); không có ảnh / khác cỡ → nền tối
func aiCoverSnap(x, y, w, h int32) {
	if aiSnap == nil || aiSnap.w != w || aiSnap.h != h || aiCoverWnd == 0 {
		aiCoverShow(x, y, w, h)
		return
	}
	pt, sz, src := ulwPoint{x, y}, ulwSize{w, h}, ulwPoint{0, 0}
	blend := uint32(0x01FF0000)
	pUpdateLayeredWindow.Call(aiCoverWnd, 0, uintptr(unsafe.Pointer(&pt)), uintptr(unsafe.Pointer(&sz)), aiSnap.dc,
		uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), 2)
	setPos(aiCoverWnd, HWND_TOPMOST, x, y, w, h, SWP_NOACTIVATE|SWP_SHOWWINDOW)
}

// aiFigShowNow: hiện hình cô trợ lý ngay (không chờ vòng 0,4 giây)
func aiFigShowNow() {
	aiFigLast = RECT{}
	aiFigShown = false
	aiFigForce = true
	aiFigTick()
	aiFigForce = false
}

var aiFigForce bool

var aiOffAt time.Time

func aiOnlyClosing() bool { return time.Since(aiOffAt) < 400*time.Millisecond }

// aiLabelHide: ẩn nhãn ngay lập tức (gọi khi bấm TAB mở app), không chờ vòng kiểm tra 0,4 giây.
func aiLabelHide() {
	if aiLblWnd != 0 {
		pShowWindow.Call(aiLblWnd, SW_HIDE)
		aiLblShown = false
	}
	aiCloudHideNow()
}

const aiLblText = "TRỢ LÝ AI · hỏi gì cũng được"

// aiLabelWidth: chiều ngang nhãn vừa khít chữ (đo bằng đúng phông sẽ vẽ)
var aiLblWKey string
var aiLblWVal int32

func aiLabelWidth(h int32) int32 {
	all := []string{aiLblText}
	key := strings.Join(all, "\n") + "|" + strconv.Itoa(int(h))
	if key == aiLblWKey {
		return aiLblWVal
	}
	v := aiLabelWidthOf(h, all)
	aiLblWKey, aiLblWVal = key, v
	return v
}

func aiLabelWidthOf(h int32, all []string) int32 {
	bh := h * 24 / 92
	g := h / 12
	fh := int32(float64(bh) * 0.5)
	kx := h + h/40
	kh := bh * 66 / 100
	scr, _, _ := pGetDC.Call(0)
	dc, _, _ := pCreateCompatibleDC.Call(scr)
	pReleaseDC.Call(0, scr)
	f, _, _ := pCreateFontW.Call(uintptr(-fh), 0, 0, 0, 800, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(u16("Segoe UI"))))
	of, _, _ := pSelectObject.Call(dc, f)
	tw := int32(0)
	for _, tx := range all { // cửa sổ đủ rộng cho câu dài nhất
		r := RECT{0, 0, 3000, 200}
		pDrawTextW.Call(dc, uintptr(unsafe.Pointer(u16(tx))), ^uintptr(0), uintptr(unsafe.Pointer(&r)), 0x400|0x20) // DT_CALCRECT|DT_SINGLELINE
		if r.Right-r.Left > tw {
			tw = r.Right - r.Left
		}
	}
	pSelectObject.Call(dc, of)
	pDeleteObject.Call(f)
	pDeleteDC.Call(dc)
	if tw <= 0 {
		tw = int32(float64(fh) * 15)
	}
	return kx + kh*13/10 + bh/4 + tw + bh/3 + g + 2 + fh*7/10 // dư chút cho chữ có dấu không bị cắt
}

/* ---------- 7/12: 10 phút / lần nhãn thu vào cô trợ lý rồi mở ra hỏi thăm người chơi ---------- */
var aiLblAsks = []string{} // 19/12 22:17 (chủ server): xoá hết 17 câu hỏi thăm 10 phút / lần

// câu theo giờ trong ngày
func aiLblTimeAsk() string {
	h := time.Now().Hour()
	switch {
	case h >= 23 || h < 5:
		return "Khuya rồi, nhớ ngủ sớm giữ sức khoẻ nha!"
	case h >= 5 && h < 9:
		return "Chào buổi sáng! Bạn ăn sáng chưa?"
	case h >= 11 && h < 13:
		return "Trưa rồi, bạn ăn cơm chưa?"
	case h >= 18 && h < 20:
		return "Tối rồi, bạn ăn tối chưa?"
	}
	return ""
}

// câu theo tình trạng khủng long đang chơi (trang gửi sang, 30 giây / lần)
var (
	aiLblCtxMu sync.Mutex
	aiLblCtx   []string
)

func aiLblSetCtx(msg string) {
	var L []string
	for _, x := range strings.Split(msg, "\n") {
		if x = strings.TrimSpace(x); x != "" && len([]rune(x)) <= 70 {
			L = append(L, x)
		}
	}
	aiLblCtxMu.Lock()
	aiLblCtx = L
	aiLblCtxMu.Unlock()
}

func aiLblAllTexts() []string {
	out := append([]string{aiLblText}, aiLblAsks...)
	if t := aiLblTimeAsk(); t != "" {
		out = append(out, t)
	}
	aiLblCtxMu.Lock()
	out = append(out, aiLblCtx...)
	aiLblCtxMu.Unlock()
	out = append(out, "Nguy hiểm! Có con khác trong vòng 500m quanh bạn!", "Sắp reset server (5 phút)! Bạn nhấn H ngủ hoặc cất khủng long vào kho nha!", "Trận vừa rồi bạn chiến đấu hay lắm, đừng buồn nhé!") // câu dài nhất của lời động viên
	return out
}

// aiLblPick: ưu tiên hỏi về khủng long đang chơi (đói, khát, gãy xương...), rồi tới câu theo giờ, còn lại hỏi thăm chung
func aiLblPick() string {
	r := rand.Intn(100)
	aiLblCtxMu.Lock()
	ctx := append([]string(nil), aiLblCtx...)
	aiLblCtxMu.Unlock()
	if len(ctx) > 0 && r < 45 {
		return ctx[rand.Intn(len(ctx))]
	}
	if t := aiLblTimeAsk(); t != "" && r < 58 {
		return t
	}
	if len(aiLblAsks) == 0 {
		return ""
	}
	return aiLblAsks[rand.Intn(len(aiLblAsks))]
}

var (
	aiLblCur   string // câu đang hiện ("" = câu mặc định)
	aiLblBW    int32  // cỡ cửa sổ lúc dựng
	aiLblBH    int32
	aiLblAnimA time.Time // bắt đầu thu vào
	aiLblNext  string    // câu sẽ hiện sau khi thu vào
	aiLblAsk   string    // câu hỏi thăm gần nhất (F4 trong 1 phút → trợ lý mở bằng câu này)
	aiLblAskAt time.Time
	aiLblCycle = time.Now()
)

const aiLblAnimD = 450 * time.Millisecond

// 8 phút hỏi thăm 1 lần, mỗi câu giữ 20 giây
var (
	aiLblEvery = 8 * time.Minute
	aiLblHold  = 20 * time.Second
)

// aiLblCurRight: mép phải thanh neon. Hỏi thăm: thanh thu về cô trợ lý → hiện đám mây suy nghĩ trên đầu cô;
// hết câu: mây mờ đi → thanh mở ra lại.
func aiLblCurRight() int32 {
	l, r := float64(aiLblBar.Left), float64(aiLblBar.Right)
	if aiLblAnimA.IsZero() {
		if aiLblCur != "" {
			return aiLblBar.Left
		}
		return aiLblBar.Right
	}
	e := time.Since(aiLblAnimA)
	if aiLblNext != "\x00" && aiLblNext != "" { // đang thu vào để hiện mây
		if e < aiLblAnimD {
			p := e.Seconds() / aiLblAnimD.Seconds()
			p = p * p
			return int32(r - (r-l)*p)
		}
		aiLblCur, aiLblNext = aiLblNext, "\x00"
		aiLblAnimA = time.Time{}
		aiCloudShow(aiLblCur)
		return aiLblBar.Left
	}
	if aiLblNext == "" { // bắt đầu tắt mây
		aiLblNext, aiLblCur = "\x00", ""
		aiCloudHide()
	}
	e -= 280 * time.Millisecond // chờ mây mờ hẳn
	if e < 0 {
		return aiLblBar.Left
	}
	if e < aiLblAnimD { // thanh mở ra
		p := e.Seconds() / aiLblAnimD.Seconds()
		p = 1 - (1-p)*(1-p)
		return int32(l + (r-l)*p)
	}
	aiLblAnimA = time.Time{}
	return aiLblBar.Right
}

// aiLblSwap: q != "" → thu thanh, hiện mây câu q; q == "" → tắt mây, mở thanh (gọi khi giữ aiLblMu)
func aiLblSwap(q string) {
	if q != "" && aiLblCur != "" { // mây đang hiện → chỉ đổi câu trong mây
		aiLblCur = q
		aiCloudShow(q)
		return
	}
	aiLblNext = q
	aiLblAnimA = time.Now()
}

// aiLblSchedule: 10 phút hỏi thăm 1 lần, giữ câu hỏi 20 giây rồi trả về câu mặc định (gọi khi giữ aiLblMu)
func aiLblSchedule() {
	if !aiLblAnimA.IsZero() {
		return
	}
	aiLblCombatCheck()
	aiLblRestartCheck()
	if aiLblCur == "" || time.Since(aiLblCycle) > 3*time.Second { // có lời động viên → hiện ngay (câu đang hiện ít nhất 3 giây)
		if q := aiLblPop(); q != "" {
			aiLblAsk, aiLblAskAt = q, time.Now()
			aiLblSwap(q)
			aiLblCycle = time.Now()
			return
		}
	}
	if aiLblCur == "" && time.Since(aiLblCycle) > aiLblEvery {
		q := aiLblPick()
		aiLblCycle = time.Now()
		if q != "" {
			aiLblAsk, aiLblAskAt = q, time.Now()
			aiLblSwap(q)
			logf("nhãn F4: hỏi thăm %q", q)
		}
	} else if aiLblCur != "" && time.Since(aiLblCycle) > aiLblHold {
		aiLblSwap("")
		aiLblCycle = time.Now()
	}
}

// aiLblAskFresh: câu hỏi thăm vừa hiện (trong 60 giây) → mở trợ lý thì trợ lý hỏi câu đó
func aiLblAskFresh() string {
	aiLblMu.Lock()
	defer aiLblMu.Unlock()
	if aiLblAsk != "" && time.Since(aiLblAskAt) < 60*time.Second {
		q := aiLblAsk
		aiLblAsk = ""
		return q
	}
	return ""
}

/* ---------- 7/12: lời động viên theo sự kiện (thua trận, chết, con non mới, vừa đánh nhau xong) ---------- */
var (
	aiLblEvMu  sync.Mutex
	aiLblEvQ   []aiLblEv
	aiLblDmgOK int64 // lần đánh nhau đã hỏi thăm
)

type aiLblEv struct {
	t  string
	at time.Time
}

// z67: vừa LẤY RA khủng long từ kho (đổi con) → trợ lý im một lúc: không chào "con non mới", không đọc Prime quà / khoá tăng trưởng /
// làm đầy chỉ số của con vừa lấy ra (trước đây đọc dồn một loạt, nghe lung tung). Việc vẫn làm, chỉ không nói. Cảnh báo nguy hiểm vẫn nói.
var aiQuietTill atomic.Int64

func aiQuietFor(d time.Duration) { aiQuietTill.Store(time.Now().Add(d).UnixMilli()) }

func aiQuiet(t string) bool {
	if time.Now().UnixMilli() < aiQuietTill.Load() {
		logf("nhãn F4: vừa lấy kho ra → không nói %q", t)
		return true
	}
	return false
}

func aiLblPush(t string) {
	if aiQuiet(t) {
		return
	}
	aiLblEvMu.Lock()
	defer aiLblEvMu.Unlock()
	if len(aiLblEvQ) > 3 {
		aiLblEvQ = aiLblEvQ[1:]
	}
	aiLblEvQ = append(aiLblEvQ, aiLblEv{t, time.Now()})
	logf("nhãn F4: động viên %q", t)
}

func aiLblPop() string {
	aiLblEvMu.Lock()
	defer aiLblEvMu.Unlock()
	for len(aiLblEvQ) > 0 {
		e := aiLblEvQ[0]
		aiLblEvQ = aiLblEvQ[1:]
		if time.Since(e.at) < 5*time.Minute {
			return e.t
		}
	}
	return ""
}

func aiLblOne(a ...string) string { return a[rand.Intn(len(a))] }

func aiLblOnDeath(combat bool) {
	if combat {
		aiLblPush(aiLblOne("Thua trận rồi, không sao đâu! Lần sau sẽ thắng!", "Trận vừa rồi bạn chiến đấu hay lắm, đừng buồn nhé!",
			"Thắng thua là chuyện thường, cố lên bạn ơi!", "Đối thủ mạnh thật, mình làm lại mạnh hơn nhé!"))
		return
	}
	aiLblPush(aiLblOne("Ôi, khủng long ra đi rồi... Bình tĩnh làm lại nhé!", "Không sao đâu, mình cùng nuôi con mới nha!", "Buồn ghê, nhưng đừng bỏ cuộc nhé bạn!"))
}

func aiLblOnSpawn(cls string) {
	if aiQuiet("chào con mới " + cls) { // lấy kho ra không phải con mới → không chào, không xin hoàn
		return
	}
	go func() { // Gói Cao Cấp: chờ khủng long mới vào game rồi xin Trạm hoàn % + đột biến con vừa chết
		time.Sleep(20 * time.Second)
		if s := currentSession(); s != nil {
			s.eval("window.__vnutRefund&&window.__vnutRefund()")
		}
	}()
	_ = cls // 19/12 22:17 (chủ server): xoá hết câu chào khi spawn con mới (vẫn xin Trạm khôi phục như cũ)
}

var aiLblSpLast = -1 // câu chào con non lần trước (không lặp lại liền)

// aiLblCombatCheck: vừa đánh nhau xong (im 60 giây, không chết) → hỏi thăm 1 lần
func aiLblCombatCheck() {
	lifeEv.Lock()
	dmg, death, sp := lifeEv.dmg, lifeEv.death, lifeEv.anySp
	lifeEv.Unlock()
	if dmg == 0 || dmg == aiLblDmgOK {
		return
	}
	if sp >= dmg || lifeDead() { // 7/12: đánh xong mà đã chết / lấy con mới → không nhắc chuyện trận cũ
		aiLblDmgOK = dmg
		return
	}
	q := time.Now().UnixMilli() - dmg
	if q < 60000 || q > 180000 || death >= dmg {
		return
	}
	aiLblDmgOK = dmg
	// 7/12: máu dưới 30% → nhắc kiểm tra máu; máu từ 30% trở lên → khen sống sót (trang báo máu qua ai_hp; chưa biết máu thì im)
	hp := aiHP.Load()
	if hp < 0 || time.Now().UnixMilli()-aiHPAt.Load() > 60000 {
		return
	}
	if hp < 30 {
		aiLblPush(aiLblOne("Vừa đánh nhau xong, bạn ổn chứ? Nghỉ hồi máu nhé!", "Trận vừa rồi căng ghê! Kiểm tra máu đi bạn!"))
		return
	}
	aiLblPush("Sống sót sau trận đánh, giỏi lắm!")
}

/* ---------- 7/12: đám mây suy nghĩ trên đầu cô trợ lý (cửa sổ trong suốt riêng, hiện / mờ dần) ---------- */
var (
	aiCloudWnd uintptr
	aiCloudBuf *dib
	aiCloudOn  bool      // đang hiện (hoặc đang hiện dần)
	aiCloudAt  time.Time // lúc bắt đầu hiện / tắt
	aiCloudVis bool      // cửa sổ đang hiện trên màn hình
	aiCloudPos RECT
)

// aiCloudShow: dựng mây cho câu q (gọi khi giữ aiLblMu)
func aiCloudShow(q string) {
	if aiCloudWnd == 0 { // cửa sổ phải tạo trên luồng giao diện (aiLabelInit) — tạo ở luồng khác không có vòng nhận tin → treo app
		return
	}
	k := float64(aiLblBH) / 92
	if k <= 0 {
		k = 1
	}
	px := func(v float64) int32 { return int32(v*k + 0.5) }
	sub := "Hãy nhấn F4 để nói chuyện với mình nhé"
	f1h, f2h := px(15), px(12)
	scr, _, _ := pGetDC.Call(0)
	mdc, _, _ := pCreateCompatibleDC.Call(scr)
	pReleaseDC.Call(0, scr)
	meas := func(t string, fh int32, wt int) int32 {
		f, _, _ := pCreateFontW.Call(uintptr(-fh), 0, 0, 0, uintptr(wt), 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(u16("Segoe UI"))))
		of, _, _ := pSelectObject.Call(mdc, f)
		r := RECT{0, 0, 3000, 200}
		pDrawTextW.Call(mdc, uintptr(unsafe.Pointer(u16(t))), ^uintptr(0), uintptr(unsafe.Pointer(&r)), 0x400|0x20)
		pSelectObject.Call(mdc, of)
		pDeleteObject.Call(f)
		return r.Right - r.Left
	}
	badgeW, badgeH := px(28), px(18)
	tw := meas(q, f1h, 800) + f1h*6/10
	if t2 := badgeW + px(8) + meas(sub, f2h, 600) + f2h*6/10; t2 > tw {
		tw = t2
	}
	pDeleteDC.Call(mdc)
	// 7/12: bong bóng lời nói (khung trắng bo tròn, viền xanh, đuôi chỉ vào tay cô trợ lý)
	tailW := px(22)
	pad := px(16)
	bw := tw + 2*pad
	bh := px(60)
	W := tailW + bw
	H := bh + px(6)
	rad := float64(px(18))
	bx0, by0, bx1, by1 := float64(tailW), 0.0, float64(W), float64(bh)
	type pt2 struct{ x, y float64 }
	tri := [3]pt2{{float64(tailW) + float64(px(4)), float64(bh) - float64(px(26))}, {float64(tailW) + float64(px(12)), float64(bh) - float64(px(8))}, {0, float64(bh) + float64(px(3))}}
	inTri := func(x, y float64) bool {
		sgn := func(a, b pt2) float64 { return (x-b.x)*(a.y-b.y) - (a.x-b.x)*(y-b.y) }
		d1, d2, d3 := sgn(tri[0], tri[1]), sgn(tri[1], tri[2]), sgn(tri[2], tri[0])
		neg := d1 < 0 || d2 < 0 || d3 < 0
		pos := d1 > 0 || d2 > 0 || d3 > 0
		return !(neg && pos)
	}
	inRR := func(x, y, in float64) bool {
		x0, y0, x1, y1, r := bx0+in, by0+in, bx1-in, by1-in, rad-in
		if x < x0 || x > x1 || y < y0 || y > y1 {
			return false
		}
		cx := math.Max(x0+r, math.Min(x, x1-r))
		cy := math.Max(y0+r, math.Min(y, y1-r))
		return math.Hypot(x-cx, y-cy) <= r
	}
	inside := func(x, y float64) bool { return inRR(x, y, 0) || inTri(x, y) }
	bwid := float64(px(3))
	if aiCloudBuf == nil || aiCloudBuf.w != W || aiCloudBuf.h != H {
		if aiCloudBuf != nil {
			aiCloudBuf.free()
		}
		aiCloudBuf = newDIB(W, H)
	}
	d := aiCloudBuf
	if d == nil {
		return
	}
	cov := make([]float32, int(W*H))
	edge := make([]float32, int(W*H))
	for yy := int32(0); yy < H; yy++ {
		for xx := int32(0); xx < W; xx++ {
			var c, e float64
			for sy := 0; sy < 2; sy++ {
				for sx := 0; sx < 2; sx++ {
					fx, fy := float64(xx)+0.25+0.5*float64(sx), float64(yy)+0.25+0.5*float64(sy)
					if !inside(fx, fy) {
						continue
					}
					c += 0.25
					// viền: gần mép ngoài (thử lệch theo 8 hướng)
					for a := 0; a < 8; a++ {
						an := float64(a) * math.Pi / 4
						if !inside(fx+bwid*math.Cos(an), fy+bwid*math.Sin(an)) {
							e += 0.25
							break
						}
					}
				}
			}
			i := int(yy)*int(W) + int(xx)
			cov[i], edge[i] = float32(c), float32(e)
		}
	}
	for i := 0; i < int(W*H); i++ {
		o := i * 4
		d.pix[o], d.pix[o+1], d.pix[o+2], d.pix[o+3] = 0xfa, 0xfd, 0xfb, 255
	}
	text := func(r RECT, t string, fh int32, wt int, c uintptr, fl uintptr) {
		f, _, _ := pCreateFontW.Call(uintptr(-fh), 0, 0, 0, uintptr(wt), 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(u16("Segoe UI"))))
		of, _, _ := pSelectObject.Call(d.dc, f)
		pSetBkMode.Call(d.dc, 1)
		pSetTextColor.Call(d.dc, c)
		pDrawTextW.Call(d.dc, uintptr(unsafe.Pointer(u16(t))), ^uintptr(0), uintptr(unsafe.Pointer(&r)), fl)
		pSelectObject.Call(d.dc, of)
		pDeleteObject.Call(f)
	}
	lx := int32(bx0) + pad
	text(RECT{lx, px(7), W - px(6), px(31)}, q, f1h, 800, rgb(0x0b, 0x1e, 0x14), 0x24)
	bt := px(35)
	badge := RECT{lx, bt, lx + badgeW, bt + badgeH}
	bb, _, _ := pCreateSolidBrush.Call(rgb(0x5f, 0xd3, 0x8a))
	pFillRect.Call(d.dc, uintptr(unsafe.Pointer(&badge)), bb)
	pDeleteObject.Call(bb)
	text(badge, "F4", f2h, 800, rgb(0x04, 0x21, 0x0f), 0x25)
	text(RECT{badge.Right + px(8), bt - px(2), W - px(6), bt + badgeH + px(2)}, sub, f2h, 600, rgb(0x3c, 0x5a, 0x50), 0x24)
	pGdiFlush.Call()
	for i := 0; i < int(W*H); i++ {
		o := i * 4
		a := float64(cov[i])
		e := 0.0
		if a > 0 {
			e = math.Min(1, float64(edge[i])/a)
		}
		r, g, b := float64(d.pix[o+2]), float64(d.pix[o+1]), float64(d.pix[o])
		r, g, b = r*(1-e)+95*e, g*(1-e)+211*e, b*(1-e)+138*e
		d.pix[o], d.pix[o+1], d.pix[o+2], d.pix[o+3] = byte(b*a), byte(g*a), byte(r*a), byte(255*a)
	}
	// chỗ đặt: mũi đuôi chạm tay cô trợ lý (tay giơ lên bên phải hình)
	lp := aiLblPos
	fig := float64(aiLblBH)
	x := lp.Left + int32(fig*0.93)
	y := lp.Top + int32(fig*0.40) - int32(tri[2].y)
	if y < 0 {
		y = 0
	}
	aiCloudPos = RECT{x, y, x + W, y + H}
	aiCloudOn, aiCloudAt = true, time.Now()
	aiCloudTick()
	voiceSay(q) // 7/12: giọng Thùy Trang đọc câu này
}

func aiCloudHide() {
	if aiCloudOn {
		aiCloudOn, aiCloudAt = false, time.Now()
	}
}

func aiCloudHideNow() {
	aiCloudOn = false
	if aiCloudVis && aiCloudWnd != 0 {
		pShowWindow.Call(aiCloudWnd, SW_HIDE)
	}
	aiCloudVis = false
}

// aiCloudTick: hiện dần + nảy nhẹ khi xuất hiện, mờ dần khi tắt (gọi mỗi khung hình, khi giữ aiLblMu)
func aiCloudTick() {
	if aiCloudWnd == 0 || aiCloudBuf == nil {
		return
	}
	e := time.Since(aiCloudAt).Seconds()
	var a, dy float64
	if aiCloudOn {
		p := math.Min(1, e/0.28)
		a = p
		dy = (1 - p) * 10 * (1 + 0.25*math.Sin(p*math.Pi)) // trồi lên
		dy += 1.5 * math.Sin(e*2*math.Pi/2.2)              // lơ lửng nhẹ
	} else {
		p := math.Min(1, e/0.25)
		a = 1 - p
		if a <= 0 {
			if aiCloudVis {
				pShowWindow.Call(aiCloudWnd, SW_HIDE)
				aiCloudVis = false
			}
			return
		}
	}
	d := aiCloudBuf
	p := aiCloudPos
	pt, sz, src := ulwPoint{p.Left, p.Top + int32(dy)}, ulwSize{d.w, d.h}, ulwPoint{0, 0}
	blend := uint32(0x01000000) | uint32(byte(a*255))<<16
	pUpdateLayeredWindow.Call(aiCloudWnd, 0, uintptr(unsafe.Pointer(&pt)), uintptr(unsafe.Pointer(&sz)), d.dc,
		uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), 2)
	if !aiCloudVis {
		setPos(aiCloudWnd, HWND_TOPMOST, pt.X, pt.Y, d.w, d.h, SWP_NOACTIVATE|SWP_SHOWWINDOW|SWP_NOMOVE|SWP_NOSIZE)
		aiCloudVis = true
	}
}

// aiLblRestartCheck: còn 5 phút (và 1 phút) tới giờ máy chủ khởi động lại → nhắc nhấn H ngủ hoặc cất vào kho
var aiLblRstDone = map[int64]int{}

func aiLblRestartCheck() {
	at := srvRestartAt.Load()
	if at == 0 {
		return
	}
	left := at - time.Now().Unix()
	if left <= 0 || left > 300 {
		return
	}
	lv := 1
	if left <= 75 {
		lv = 2
	}
	if aiLblRstDone[at/60] >= lv { // giờ khởi động lại có thể lệch vài giây giữa các lần hỏi → gom theo phút
		return
	}
	aiLblRstDone[at/60] = lv
	if lv == 1 {
		aiLblPush(aiLblOne("Còn 5 phút nữa máy chủ khởi động lại! Nhấn H để ngủ hoặc cất vào kho nhé!",
			"Sắp reset server (5 phút)! Bạn nhấn H ngủ hoặc cất khủng long vào kho nha!"))
	} else {
		aiLblPush("Còn 1 phút reset server! Nhấn H để ngủ hoặc cất vào kho ngay nhé!")
	}
}

// aiLblDanger: có khủng long khác trong 500 m → nhắc ngay (đứng đầu hàng chờ)
func aiLblDanger() {
	t := aiLblOne("Cẩn thận! Có khủng long khác đang ở gần bạn!", "Nguy hiểm! Có con khác trong vòng 500m quanh bạn!", "Coi chừng! Có khủng long đang lại gần bạn đó!")
	aiLblEvMu.Lock()
	aiLblEvQ = append([]aiLblEv{{t, time.Now()}}, aiLblEvQ...)
	aiLblEvMu.Unlock()
	logf("nhãn F4: cảnh báo nguy hiểm")
}

// aiLblWin: hạ gục được người chơi khác (Gói Cao Cấp đã được hồi máu) → chúc mừng ngay
func aiLblWin() {
	t := aiLblOne("Chiến thắng! Bạn được hồi +20% máu và thể lực!", "Hạ gục đẹp lắm! Đã hồi +20% máu, thể lực cho bạn!", "Quá đỉnh! Thưởng nóng +20% máu và thể lực nè!")
	aiLblEvMu.Lock()
	aiLblEvQ = append([]aiLblEv{{t, time.Now()}}, aiLblEvQ...)
	aiLblEvMu.Unlock()
	logf("nhãn F4: thắng combat, đã hồi máu")
}

// aiLblRefund: "Loài|%|còn" (đã hoàn) · "other|Loài" (spawn khác loài) · "limit" (hết lượt hôm nay)
func aiLblRefund(msg string) {
	p := strings.Split(msg, "|")
	var t string
	switch {
	case p[0] == "limit":
		t = "Hôm nay đã khôi phục đủ 5 lần rồi, cẩn thận nhé!"
	case p[0] == "other" && len(p) > 1:
		t = "Spawn lại " + p[1] + " để được khôi phục khủng long nha!"
	case len(p) >= 3 && (p[1] == "" || p[1] == "null"): // z130: chỉ trả lại được đột biến (máy chủ chưa đổi %)
		t = "Đã trả lại đột biến cho " + p[0] + "! Còn " + p[2] + " lần hôm nay."
	case len(p) >= 3:
		t = "Đã khôi phục " + p[0] + " về " + p[1] + "%! Còn " + p[2] + " lần hôm nay."
	default:
		return
	}
	if aiQuiet(t) {
		return
	}
	aiLblEvMu.Lock()
	aiLblEvQ = append([]aiLblEv{{t, time.Now()}}, aiLblEvQ...)
	aiLblEvMu.Unlock()
	logf("nhãn F4: hoàn khủng long: %s", msg)
}

// aiLblFreeze: "Loài|còn" (đã khoá) · "limit" (hết lượt hôm nay)
func aiLblFreeze(msg string) {
	p := strings.Split(msg, "|")
	var t string
	if p[0] == "limit" {
		t = "Hôm nay đã tự khoá tăng trưởng đủ 5 lần rồi!"
	} else if len(p) >= 2 {
		t = "Đã khoá tăng trưởng " + p[0] + " ở 88%! Còn " + p[1] + " lần hôm nay."
	} else {
		return
	}
	if aiQuiet(t) {
		return
	}
	aiLblEvMu.Lock()
	aiLblEvQ = append([]aiLblEv{{t, time.Now()}}, aiLblEvQ...)
	aiLblEvMu.Unlock()
	logf("nhãn F4: tự khoá tăng trưởng: %s", msg)
}

// aiLblRex: "máu cũ|máu mới|thể lực cũ|thể lực mới" → trợ lý báo ngay
func aiLblRex(msg string) {
	p := strings.Split(msg, "|")
	if len(p) < 4 {
		return
	}
	t := "Đánh Triceratops xong! Đã hồi máu " + p[1] + "%, thể lực " + p[3] + "%!"
	if aiQuiet(t) {
		return
	}
	aiLblEvMu.Lock()
	aiLblEvQ = append([]aiLblEv{{t, time.Now()}}, aiLblEvQ...)
	aiLblEvMu.Unlock()
	logf("nhãn F4: T-Rex hồi máu %s", msg)
}

// rexLoop: vừa hết trao đổi đòn 25 giây mà còn sống → nhờ trang xin Trạm hồi máu cho T-Rex (trang tự kiểm tra loài)
func rexLoop() {
	var done int64
	for {
		time.Sleep(5 * time.Second)
		lifeEv.Lock()
		dmg, death := lifeEv.dmg, lifeEv.death
		lifeEv.Unlock()
		if dmg == 0 || dmg == done || death >= dmg {
			continue
		}
		q := time.Now().UnixMilli() - dmg
		if q < 25000 || q > 180000 {
			continue
		}
		done = dmg
		if s := currentSession(); s != nil {
			s.eval("window.__vnutRexHeal&&window.__vnutRexHeal()")
		}
	}
}

// aiLblSay: 7/12 — thông báo của chức năng tự động (đã làm đầy đói, hồi máu...) → cô trợ lý nói ngay (chen lên đầu hàng)
func aiLblSay(t string) {
	t = strings.TrimSpace(t)
	if t == "" || aiQuiet(t) {
		return
	}
	aiLblEvMu.Lock()
	for _, e := range aiLblEvQ {
		if e.t == t {
			aiLblEvMu.Unlock()
			return
		}
	}
	aiLblEvQ = append(aiLblEvQ, aiLblEv{t, time.Now()})
	if len(aiLblEvQ) > 6 {
		aiLblEvQ = aiLblEvQ[len(aiLblEvQ)-6:]
	}
	aiLblEvMu.Unlock()
	aiSayGen.Store(t, true)
	logf("nhãn F4: thông báo %q", t)
	if voiceKey(t) == "ok9" && voiceVolNow() > 0 { // 9/12: tạo sẵn giọng đọc đúng câu trong lúc chờ tới lượt hiện bong bóng
		go voiceTTS(t, 0)
	}
}

// aiHP: % máu khủng long đang chơi do trang gửi (ai_hp), -1 = chưa biết
var aiHP, aiHPAt atomic.Int64

func init() { aiHP.Store(-1) }
