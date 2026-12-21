package main

import (
	"fmt"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"
)

// 9/12: thanh nút dưới bảng TAB của game, cạnh nút Back của game: BẢNG ĐIỀU KHIỂN · NHẬT KÝ · MÃ KÍCH HOẠT · CẤP QUYỀN
// (hàng nút đầu mục TỰ ĐỘNG NUÔI chuyển xuống đây → trong app nội dung đẩy lên cao, các ô không bị chữ đè lên nhau).
// Trang báo danh sách nút + nút đang chọn (cmd "vbar"); app vẽ bằng cửa sổ layered riêng (giống ô VIETNAMULTRA.COM):
// nội dung đặt thẳng bằng UpdateLayeredWindow, ẩn / hiện bằng che DWM → hiện ngay cùng app. Bấm nút → bấm nút tương ứng trong trang.

type vbItem struct {
	t   string
	act bool
	x0  int32 // vị trí trong cửa sổ
	x1  int32
}

var (
	vbMu      sync.Mutex
	vbOn      bool // trang: đang xem TỰ ĐỘNG NUÔI và đang dùng thanh dưới
	vbItems   []vbItem
	vbSig     string
	vbShown   bool
	vbVisible atomic.Bool
	vbHover   atomic.Int32 // 9/12: nút đang rê chuột (game: rê lên nút Back → ô tô xanh, chữ tối); -1 = không
)

func init() { vbHover.Store(-1) }

var pTrackMouseEvent = user32.NewProc("TrackMouseEvent")

// vbarMouse: chuột di trên thanh (luồng giao diện) → đăng ký báo khi rời thanh, tô sáng nút đang rê như nút Back của game
func vbarMouse(x int32, leave bool) {
	if leave {
		go vbarHover(-1)
		return
	}
	t := struct { // đăng ký lại mỗi lần di chuột (rẻ) → luôn nhận được báo rời thanh
		cb, fl uint32
		h      uintptr
		tm     uint32
	}{fl: 2, h: vbarWnd} // TME_LEAVE
	t.cb = uint32(unsafe.Sizeof(t))
	pTrackMouseEvent.Call(uintptr(unsafe.Pointer(&t)))
	go vbarHover(x)
}

func vbarHover(x int32) {
	vbMu.Lock()
	idx := int32(-1)
	if x >= 0 {
		for i, it := range vbItems {
			if x >= it.x0 && x < it.x1 {
				idx = int32(i)
				break
			}
		}
	}
	vbMu.Unlock()
	ch := vbHover.Swap(idx) != idx
	if ch {
		vbarRefresh()
	}
}


// vbarSet: trang gửi danh sách nút ("1" = đang chọn + tên nút, mỗi dòng một nút)
func vbarSet(on bool, msg string) {
	vbMu.Lock()
	vbOn = on
	vbItems = vbItems[:0]
	if on {
		for _, l := range strings.Split(msg, "\n") {
			l = strings.TrimSpace(l)
			if len(l) < 2 {
				continue
			}
			vbItems = append(vbItems, vbItem{t: l[1:], act: l[0] == '1'})
		}
	}
	vbMu.Unlock()
	vbarRefresh()
}

// vbarHide: che ngay (vd lúc bắt đầu đóng app + bảng game)
func vbarHide() {
	vbHover.Store(-1)
	if vbarWnd != 0 && vbVisible.Swap(false) {
		dwmCloak(vbarWnd, true)
	}
}

// vbarRefresh: hiện khi app đang hiện trong bảng TAB của game (tab STATUS REPORT) và trang đang ở TỰ ĐỘNG NUÔI
func vbarRefresh() {
	if vbarWnd == 0 {
		return
	}
	vbMu.Lock()
	defer vbMu.Unlock()
	if !(vbOn && len(vbItems) > 0 && tabIsOn() && !tabYielded.Load() && !gtCloaked && webTabOn.Load()) {
		vbarHide()
		return
	}
	m, ok := gtMapOf(tabMonitor(findAppWindow()))
	if !ok {
		vbarHide()
		return
	}
	// 9/12: đo trên màn 2560x1440 (ảnh chụp thanh dưới): vạch trên y 1320–1322, vạch dưới y 1403–1405;
	// nút Back: dải sọc x 99–123 · vạch trái 126 · ruột 128–295 · viền phải 296–298, chữ "Back" giữa ô, có quầng sáng.
	// Các nút của app làm y hệt: cao kín giữa 2 vạch, cùng dải sọc, viền, chữ phát sáng; nằm ngay sau nút Back.
	sc := float64(m.fw) / 2560
	px := func(v float64) int32 {
		r := int32(v*sc + 0.5)
		if r < 1 {
			r = 1
		}
		return r
	}
	// ô Back cao từ vạch trên tới vạch dưới (y 1320–1404, dải sọc + viền phải phủ cả 2 vạch); ruột trong suốt → thấy luôn 2 vạch của game
	// z166 (14/12, chủ server): mép trên các nút của app cao hơn mép trên ô Back 1 px (ảnh 2560x1440: Back từ y 1321) → hạ xuống 1 px cho thẳng hàng
	X0, Y0, Y1 := m.x(306), m.y(1321), m.y(1405)
	// z49: thanh Taskbar của Windows đang hiện (app đang mở nên game không che nó) → không đè lên Taskbar
	// z54: chỉ khi Taskbar THẬT SỰ đang hiện (app đang mở thì app đã ẩn Taskbar → nút cao bằng nút Back của game)
	tbMu.Lock()
	tbHid := tbHidden
	tbMu.Unlock()
	if g := findGameWindow(); g != 0 && !tbHid && taskbarVisible() {
		if mi := monitorOf(g); mi.Work.Bottom < mi.Monitor.Bottom && Y1 > mi.Work.Bottom {
			Y1 = mi.Work.Bottom
		}
	}
	h := Y1 - Y0
	if h < 16 {
		vbarHide()
		return
	}
	// 9/12: nhiều nút (vd 10 trò chơi + 2 nút) không vừa tới mép phải bảng game → thu nhỏ khoảng đệm rồi cỡ chữ cho vừa
	var f uintptr
	var fsz int32
	var x int32
	var sig string
	maxW := m.x(2500) - X0
	gap, stripe := px(8), px(25)
	for step := 0; step < 12; step++ {
		k := 1 - float64(step)*0.06
		fsz = px(43 * math.Max(k, 0.62))
		pad, minIn := px(30*k), px(150*k)
		if step >= 6 {
			pad, minIn = px(12), px(80)
		}
		f = fontFace(fsz, 400, "Bahnschrift") // 9/12: nét chữ mảnh như chữ "Back" của game (đo: nét dọc 5 px)
		scr, _, _ := pGetDC.Call(0)
		mdc, _, _ := pCreateCompatibleDC.Call(scr)
		of, _, _ := pSelectObject.Call(mdc, f)
		x = 0
		sig = fmt.Sprintf("%d,%d,%d,%d,%d|", X0, Y0, Y1, fsz, vbHover.Load())
		for i := range vbItems {
			var sz struct{ cx, cy int32 }
			t := u16(vbItems[i].t)
			pGetTextExtentPoint32W.Call(mdc, uintptr(unsafe.Pointer(t)), uintptr(utf16Count(vbItems[i].t)), uintptr(unsafe.Pointer(&sz)))
			in := sz.cx + 2*pad
			if in < minIn {
				in = minIn
			}
			w := stripe + px(4) + in + px(3) // dải sọc · khe + vạch trái · ruột · viền phải
			if i > 0 {
				x += gap
			}
			vbItems[i].x0, vbItems[i].x1 = x, x+w
			x += w
			sig += fmt.Sprintf("%v%s;", vbItems[i].act, vbItems[i].t)
		}
		pSelectObject.Call(mdc, of)
		pDeleteDC.Call(mdc)
		pReleaseDC.Call(0, scr)
		if x <= maxW {
			break
		}
	}
	W := x
	if W < 4 {
		vbarHide()
		return
	}
	if sig != vbSig {
		ty0, ty1 := m.y(1320)-Y0, m.y(1399)-Y0 // chữ vẫn giữ đúng chỗ cũ (thẳng hàng chữ "Back")
		if ty1 > h {
			ty0, ty1 = 0, h-h*6/85
		}
		vbarRender(RECT{X0, Y0, X0 + W, Y1}, f, stripe, px(4), px(3), px(6), ty0, ty1)
		vbSig = sig
	}
	if !vbVisible.Swap(true) {
		dwmCloak(vbarWnd, false)
	}
}

// utf16Count: số đơn vị UTF-16 của chuỗi (độ dài truyền cho GetTextExtentPoint32W)
func utf16Count(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// vbarRender: vẽ các nút giống hệt nút Back của game: dải sọc xanh bên trái, vạch trái mảnh, ruột trong suốt
// (thấy nền mờ của game phía sau), viền phải, chữ xanh có quầng sáng. Nút đang chọn: ruột tô xanh, chữ tối (như game khi chọn).
func vbarRender(r RECT, f uintptr, stripe, leftW, rightW, glowR, ty0, ty1 int32) {
	w, h := r.W(), r.H()
	d := newDIB(w, h)
	mk := newDIB(w, h)
	if d == nil || mk == nil {
		if d != nil {
			d.free()
		}
		if mk != nil {
			mk.free()
		}
		return
	}
	defer d.free()
	defer mk.free()
	// lớp chữ (trắng trên đen) → độ phủ của chữ + quầng sáng
	fillRect(mk.dc, RECT{0, 0, w, h}, rgb(0, 0, 0))
	pSetBkMode.Call(mk.dc, 1)
	pSetTextColor.Call(mk.dc, rgb(255, 255, 255))
	of, _, _ := pSelectObject.Call(mk.dc, f)
	for _, it := range vbItems {
		tr := RECT{it.x0 + stripe + leftW, ty0, it.x1 - rightW, ty1} // 9/12: chữ cao lên 3 px cho thẳng hàng chữ "Back" (z166: tính theo toạ độ game)
		pDrawTextW.Call(mk.dc, uintptr(unsafe.Pointer(u16(it.t))), ^uintptr(0), uintptr(unsafe.Pointer(&tr)), 0x25)
	}
	pSelectObject.Call(mk.dc, of)
	pGdiFlush.Call()
	n := int(w) * int(h)
	cov := make([]byte, n)
	gl := make([]byte, n*4)
	for i := 0; i < n; i++ {
		c := mk.pix[i*4+1]
		cov[i] = c
		gl[i*4], gl[i*4+1], gl[i*4+2] = c, c, c
	}
	wtBlur(gl, int(w), int(h), int(glowR))
	wtBlur(gl, int(w), int(h), int(glowR))
	type px3 struct{ r, g, b float64 }
	cyan, bright, dark := px3{153, 224, 236}, px3{162, 237, 249}, px3{8, 20, 24}
	put := func(o int, c px3, a float64) { // a: 0..1 · màu nhân sẵn alpha (UpdateLayeredWindow)
		d.pix[o] = byte(c.b*a + .5)
		d.pix[o+1] = byte(c.g*a + .5)
		d.pix[o+2] = byte(c.r*a + .5)
		d.pix[o+3] = byte(a*255 + .5)
	}
	for i, it := range vbItems {
		hot := it.act || int32(i) == vbHover.Load() // đang chọn / đang rê chuột → ô tô xanh, chữ tối (như game)
		cw := it.x1 - it.x0
		for y := int32(0); y < h; y++ {
			for x := it.x0; x < it.x1 && x < w; x++ {
				o := (int(y)*int(w) + int(x)) * 4
				lx := x - it.x0
				switch {
				case lx < stripe: // dải sọc: xanh, cứ 8 hàng có vạch sáng hơn
					c := cyan
					if y%8 < 2 { // cứ 8 hàng có 2 hàng sáng hơn (như nút Back)
						c = bright
					}
					if lx == 0 {
						c = px3{114, 157, 156}
					}
					put(o, c, 1)
				case lx < stripe+leftW/2: // khe giữa dải sọc và vạch trái
					put(o, px3{128, 181, 183}, 1)
				case lx < stripe+leftW: // vạch trái
					if lx == stripe+leftW-1 {
						put(o, px3{110, 152, 149}, 1)
					} else if y%8 < 2 {
						put(o, bright, 1)
					} else {
						put(o, cyan, 1)
					}
				case lx >= cw-rightW: // viền phải
					k := lx - (cw - rightW)
					c := cyan
					if y%8 < 2 {
						c = bright
					}
					if k == 0 {
						c = px3{136, 194, 199}
					} else if k == rightW-1 {
						c = px3{105, 144, 141}
					}
					put(o, c, 1)
				default: // ruột
					t := float64(cov[int(y)*int(w)+int(x)]) / 255
					if hot {
						put(o, px3{dark.r*t + cyan.r*(1-t), dark.g*t + cyan.g*(1-t), dark.b*t + cyan.b*(1-t)}, 1)
						continue
					}
					g := float64(gl[(int(y)*int(w)+int(x))*4+1]) / 255 * 0.9
					if g > 0.75 {
						g = 0.75
					}
					a := g + t*(1-g) // quầng sáng, chữ phủ lên trên
					if a < 1.0/255 {
						a = 1.0 / 255 // gần như trong suốt nhưng vẫn bấm được
					}
					put(o, cyan, a)
				}
			}
		}
	}
	if !vbShown {
		dwmCloak(vbarWnd, true)
	}
	pt, sz, src := ulwPoint{r.Left, r.Top}, ulwSize{w, h}, ulwPoint{0, 0}
	blend := uint32(0x01FF0000)
	pUpdateLayeredWindow.Call(vbarWnd, 0, uintptr(unsafe.Pointer(&pt)), uintptr(unsafe.Pointer(&sz)), d.dc,
		uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), 2)
	setPos(vbarWnd, HWND_TOPMOST, r.Left, r.Top, w, h, SWP_NOACTIVATE|SWP_SHOWWINDOW)
	vbShown = true
}

// vbarClick: bấm vào thanh → bấm nút tương ứng trong trang
func vbarClick(x int32) {
	vbMu.Lock()
	idx := -1
	for i, it := range vbItems {
		if x >= it.x0 && x < it.x1 {
			idx = i
			break
		}
	}
	vbMu.Unlock()
	if idx < 0 {
		return
	}
	logf("tab: bấm nút thanh dưới #%d", idx)
	evalApp(fmt.Sprintf("window.__vnutVbarClick&&window.__vnutVbarClick(%d)", idx))
}

// vbarPage: báo trang app đang nằm trong bảng TAB của game (có thanh dưới) hay không → trang ẩn / hiện hàng nút của nó
func vbarPage(on bool) {
	evalApp(fmt.Sprintf("window.__vnutVbar&&window.__vnutVbar(%v)", on))
}

// taskbarVisible: thanh Taskbar chính của Windows đang hiện trên màn hình
func taskbarVisible() bool {
	vis := false
	enumWindows(func(w uintptr) bool {
		if className(w) == "Shell_TrayWnd" && isVisible(w) {
			vis = true
			return false
		}
		return true
	})
	return vis
}
