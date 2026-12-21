//go:build windows

package main

// 9/12: bấm sang tab MUTATIONS trong bảng TAB của game → phủ vùng bên phải (chỗ bảng tổ ong) một khung chú thích
// TIẾNG VIỆT cho tất cả đột biến loài đang chơi mang được: tên game (tiếng Anh) · tên Việt · tác dụng.
// Trang app gửi danh sách (cmd "mutinfo": dòng 1 = tên loài, mỗi dòng sau "Tên Anh\tTên Việt\tChú thích").
// Cửa sổ layered xuyên chuột (bấm xuyên vào game), góc vuông, nền tối, viền xanh như khung của game.

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"
)

type miEntry struct{ en, vi, desc string }

var (
	miWnd   uintptr
	miMu    sync.Mutex
	miSp    string
	miList  []miEntry
	miSig   string // nội dung + vị trí đã vẽ
	miShown bool
)

// 14/12 (chủ server): nút "✕ TẮT CHÚ THÍCH" ở góc phải khung → tắt khung (nhớ trên máy); khi tắt, góc đó còn 1 nút nhỏ
// "HIỆN CHÚ THÍCH ĐỘT BIẾN" để bật lại. Khung vẫn xuyên chuột; cú bấm vào nút do hook chuột của bảng TAB game bắt (rồi nuốt, game không nhận).
var (
	miOff      atomic.Bool
	miUpEat    atomic.Bool
	miBtnOn    atomic.Bool
	miBtnL     atomic.Int32
	miBtnT     atomic.Int32
	miBtnR     atomic.Int32
	miBtnB     atomic.Int32
	miChipWnd  uintptr
	miChipSig  string
	miChipShow bool
)

func miOffFile() string { return filepath.Join(baseDir, "mutinfo_off.txt") }

func miInit() {
	exs := uintptr(WS_EX_TOPMOST | WS_EX_TOOLWINDOW | WS_EX_LAYERED | WS_EX_NOACTIVATE | WS_EX_TRANSPARENT)
	miWnd, _, _ = pCreateWindowExW.Call(exs, uintptr(unsafe.Pointer(u16("VNUTPopup"))), uintptr(unsafe.Pointer(u16("VNUT Mutation Info"))),
		WS_POPUP, 0, 0, 10, 10, 0, 0, hInst, 0)
	miChipWnd, _, _ = pCreateWindowExW.Call(exs, uintptr(unsafe.Pointer(u16("VNUTPopup"))), uintptr(unsafe.Pointer(u16("VNUT Mutation Info Chip"))),
		WS_POPUP, 0, 0, 10, 10, 0, 0, hInst, 0)
	if baseDir != "" {
		if _, err := os.Stat(miOffFile()); err == nil {
			miOff.Store(true)
		}
	}
}

// miHookClick: hook chuột (bảng TAB game) gọi khi bấm trái — trúng nút của khung chú thích → đổi bật / tắt, trả true để nuốt cú bấm
func miHookClick(down bool, x, y int32) bool {
	if !down && miUpEat.Swap(false) { // nhả chuột của cú bấm vừa nuốt
		return true
	}
	if !miBtnOn.Load() || x < miBtnL.Load() || x >= miBtnR.Load() || y < miBtnT.Load() || y >= miBtnB.Load() {
		return false
	}
	if down {
		miUpEat.Store(true)
		off := !miOff.Load()
		miOff.Store(off)
		if baseDir != "" {
			if off {
				os.WriteFile(miOffFile(), []byte("1"), 0o644)
			} else {
				os.Remove(miOffFile())
			}
		}
		miBtnOn.Store(false) // chờ vẽ lại rồi mới nhận nút mới
		go logf("chú thích đột biến: người chơi %s khung", map[bool]string{true: "TẮT", false: "BẬT lại"}[off])
	}
	return true
}

func miBtnSet(r RECT) {
	miBtnL.Store(r.Left)
	miBtnT.Store(r.Top)
	miBtnR.Store(r.Right)
	miBtnB.Store(r.Bottom)
	miBtnOn.Store(true)
}

// miBtnRect: vị trí nút "✕ TẮT CHÚ THÍCH" trong khung (toạ độ trong khung) — tiêu đề nằm bên trái, nút sát mép phải
func miBtnRect(w int32, sc float64) RECT {
	px := func(v float64) int32 { return int32(v*sc + 0.5) }
	return RECT{w - px(28) - px(250), px(18), w - px(28), px(60)}
}

func miSet(msg string) {
	ls := strings.Split(strings.ReplaceAll(msg, "\r", ""), "\n")
	if len(ls) == 0 {
		return
	}
	var L []miEntry
	for _, l := range ls[1:] {
		p := strings.Split(l, "\t")
		if len(p) < 3 || strings.TrimSpace(p[0]) == "" {
			continue
		}
		L = append(L, miEntry{strings.TrimSpace(p[0]), strings.TrimSpace(p[1]), strings.TrimSpace(p[2])})
	}
	miMu.Lock()
	miSp, miList = strings.TrimSpace(ls[0]), L
	miMu.Unlock()
}

// miUpdate: gọi mỗi nhịp theo dõi bảng game (idx = tab đang mở của game, -1 = không có bảng)
func miUpdate(idx int) {
	if miWnd == 0 {
		return
	}
	miMu.Lock()
	n := len(miList)
	miMu.Unlock()
	if idx != 2 || n == 0 || !miListOpen() {
		if miShown {
			pShowWindow.Call(miWnd, SW_HIDE)
			miShown = false
		}
		if miChipShow {
			pShowWindow.Call(miChipWnd, SW_HIDE)
			miChipShow = false
		}
		miBtnOn.Store(false)
		return
	}
	m, ok := gtMapOf(tabMonitor(findAppWindow()))
	if !ok {
		return
	}
	r := RECT{m.x(880), m.y(150), m.x(2470), m.y(1170)} // vùng bảng tổ ong bên phải (đo trên màn 2560x1440), trên nút Confirm
	if r.W() < 200 || r.H() < 150 {
		return
	}
	sc := float64(m.fw) / 2560
	if miOff.Load() { // đã tắt → chỉ còn nút nhỏ "HIỆN CHÚ THÍCH ĐỘT BIẾN" ở góc phải trên
		if miShown {
			pShowWindow.Call(miWnd, SW_HIDE)
			miShown = false
			miSig = ""
		}
		cw, ch := int32(360*sc+0.5), int32(46*sc+0.5)
		cr := RECT{r.Right - cw, r.Top, r.Right, r.Top + ch}
		csig := itoa(int(cr.Left)) + "," + itoa(int(cr.Top)) + "," + itoa(int(cw)) + "," + itoa(int(ch))
		if csig != miChipSig {
			miChipRender(cr, sc)
			miChipSig = csig
		}
		if !miChipShow {
			pShowWindow.Call(miChipWnd, 8) // SW_SHOWNA
			setPos(miChipWnd, HWND_TOPMOST, cr.Left, cr.Top, cw, ch, SWP_NOACTIVATE|SWP_SHOWWINDOW)
			miChipShow = true
		}
		miBtnSet(cr)
		return
	}
	if miChipShow {
		pShowWindow.Call(miChipWnd, SW_HIDE)
		miChipShow = false
	}
	miMu.Lock()
	sig := miSp + "|" + strings.Join([]string{itoa(int(r.Left)), itoa(int(r.Top)), itoa(int(r.W())), itoa(int(r.H())), itoa(len(miList))}, ",")
	for _, e := range miList {
		sig += e.en
	}
	sp, list := miSp, append([]miEntry(nil), miList...)
	miMu.Unlock()
	if sig != miSig {
		miRender(r, float64(m.fw)/2560, sp, list)
		miSig = sig
	}
	if !miShown {
		pShowWindow.Call(miWnd, 8) // SW_SHOWNA
		setPos(miWnd, HWND_TOPMOST, r.Left, r.Top, r.W(), r.H(), SWP_NOACTIVATE|SWP_SHOWWINDOW)
		miShown = true
	}
	b := miBtnRect(r.W(), sc)
	miBtnSet(RECT{r.Left + b.Left, r.Top + b.Top, r.Left + b.Right, r.Top + b.Bottom})
}

// nút nhỏ khi khung đang tắt: nền tối, viền xanh, chữ xanh
func miChipRender(cr RECT, sc float64) {
	w, h := cr.W(), cr.H()
	mc, d := newDIB(w, h), newDIB(w, h)
	if mc == nil || d == nil {
		if mc != nil {
			mc.free()
		}
		if d != nil {
			d.free()
		}
		return
	}
	defer mc.free()
	defer d.free()
	fillRect(mc.dc, RECT{0, 0, w, h}, rgb(0, 0, 0))
	pSetBkMode.Call(mc.dc, 1)
	pSetTextColor.Call(mc.dc, rgb(255, 255, 255))
	ft := fontFace(int32(22*sc+0.5), 600, "Bahnschrift")
	of, _, _ := pSelectObject.Call(mc.dc, ft)
	tr := RECT{0, 0, w, h}
	miText(mc.dc, "»  HIỆN CHÚ THÍCH ĐỘT BIẾN", &tr, dtSingle|dtVCenter|dtCenter)
	pSelectObject.Call(mc.dc, of)
	pGdiFlush.Call()
	bw := int32(2*sc + 0.5)
	if bw < 1 {
		bw = 1
	}
	for y := int32(0); y < h; y++ {
		for x := int32(0); x < w; x++ {
			o := (int(y)*int(w) + int(x)) * 4
			var cr2, cg, cb, a float64 = 2, 11, 13, 0.9
			if x < bw || y < bw || x >= w-bw || y >= h-bw {
				cr2, cg, cb, a = 142, 236, 245, 1
			}
			if tc := float64(mc.pix[o+1]) / 255; tc > 0 {
				cr2, cg, cb = cr2*(1-tc)+142*tc, cg*(1-tc)+236*tc, cb*(1-tc)+245*tc
				a = a + tc*(1-a)
			}
			d.pix[o], d.pix[o+1], d.pix[o+2], d.pix[o+3] = byte(cb*a+.5), byte(cg*a+.5), byte(cr2*a+.5), byte(a*255+.5)
		}
	}
	pt, sz, src := ulwPoint{cr.Left, cr.Top}, ulwSize{w, h}, ulwPoint{0, 0}
	blend := uint32(0x01FF0000)
	pUpdateLayeredWindow.Call(miChipWnd, 0, uintptr(unsafe.Pointer(&pt)), uintptr(unsafe.Pointer(&sz)), d.dc,
		uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), 2)
}

const (
	dtWordBreak = 0x10
	dtCalcRect  = 0x400
	dtNoPrefix  = 0x800
	dtCenter    = 0x1
	dtVCenter   = 0x4
	dtSingle    = 0x20
)

func miText(dc uintptr, s string, rc *RECT, fl uintptr) int32 {
	r, _, _ := pDrawTextW.Call(dc, uintptr(unsafe.Pointer(u16(s))), ^uintptr(0), uintptr(unsafe.Pointer(rc)), fl|dtNoPrefix)
	return int32(r)
}

func miRender(r RECT, sc float64, sp string, list []miEntry) {
	w, h := r.W(), r.H()
	px := func(v float64) int32 {
		x := int32(v*sc + 0.5)
		if x < 1 {
			x = 1
		}
		return x
	}
	// 2 lớp chữ (trắng trên đen): xanh = tiêu đề + tên đột biến, trắng = chú thích → lấy độ phủ rồi tô màu
	mc, mw := newDIB(w, h), newDIB(w, h)
	d := newDIB(w, h)
	if mc == nil || mw == nil || d == nil {
		for _, x := range []*dib{mc, mw, d} {
			if x != nil {
				x.free()
			}
		}
		return
	}
	defer mc.free()
	defer mw.free()
	defer d.free()
	for _, x := range []*dib{mc, mw} {
		fillRect(x.dc, RECT{0, 0, w, h}, rgb(0, 0, 0))
		pSetBkMode.Call(x.dc, 1)
		pSetTextColor.Call(x.dc, rgb(255, 255, 255))
	}
	pad := px(28)
	// tiêu đề
	ft := fontFace(px(34), 400, "Bahnschrift")
	of, _, _ := pSelectObject.Call(mc.dc, ft)
	title := "CHÚ THÍCH ĐỘT BIẾN"
	if sp != "" {
		title += " · " + strings.ToUpper(sp)
	}
	btn := miBtnRect(w, sc)
	tr := RECT{pad, px(14), btn.Left - px(16), px(62)}
	miText(mc.dc, title, &tr, dtSingle|dtVCenter)
	pSelectObject.Call(mc.dc, of)
	fb := fontFace(px(21), 600, "Bahnschrift") // 14/12: nút tắt khung
	ob, _, _ := pSelectObject.Call(mc.dc, fb)
	brc := btn
	miText(mc.dc, "×  TẮT CHÚ THÍCH", &brc, dtSingle|dtVCenter|dtCenter)
	pSelectObject.Call(mc.dc, ob)
	top := px(74)
	colGap := px(30)
	// thu nhỏ chữ tới khi vừa (2 cột, không vừa thì 3 cột)
	type pos struct {
		col    int
		y, hn  int32
		hd     int32
		fn, fd uintptr
	}
	var P []pos
	var colW int32
	done := false
	// 2 cột nếu chữ còn to (≥ 80%), nhiều đột biến quá thì 3 cột cho chữ khỏi nhỏ
	for _, nc := range []int32{2, 3} {
		colW = (w - 2*pad - (nc-1)*colGap) / nc
		kmin := 0.78
		if nc == 3 {
			kmin = 0.5
		}
		for k := 1.0; k > kmin && !done; k -= 0.05 {
			fn := fontFace(px(25*k), 600, "Segoe UI")
			fd := fontFace(px(21*k), 400, "Segoe UI")
			P = P[:0]
			col, y := 0, top
			fit := true
			gap := px(14 * k)
			for _, e := range list {
				o1, _, _ := pSelectObject.Call(mc.dc, fn)
				rn := RECT{0, 0, colW, 2000}
				hn := miText(mc.dc, e.en+"  ·  "+e.vi, &rn, dtWordBreak|dtCalcRect)
				pSelectObject.Call(mc.dc, o1)
				o2, _, _ := pSelectObject.Call(mw.dc, fd)
				rd := RECT{0, 0, colW, 2000}
				hd := miText(mw.dc, e.desc, &rd, dtWordBreak|dtCalcRect)
				pSelectObject.Call(mw.dc, o2)
				if y+hn+hd > h-pad && col < int(nc)-1 {
					col, y = col+1, top
				}
				if y+hn+hd > h-pad {
					fit = false
					break
				}
				P = append(P, pos{col, y, hn, hd, fn, fd})
				y += hn + px(3*k) + hd + gap
			}
			done = fit
		}
		if done {
			break
		}
	}
	for i, p := range P {
		x0 := pad + int32(p.col)*(colW+colGap)
		e := list[i]
		o1, _, _ := pSelectObject.Call(mc.dc, p.fn)
		rn := RECT{x0, p.y, x0 + colW, p.y + p.hn}
		miText(mc.dc, e.en+"  ·  "+e.vi, &rn, dtWordBreak)
		pSelectObject.Call(mc.dc, o1)
		o2, _, _ := pSelectObject.Call(mw.dc, p.fd)
		rd := RECT{x0, p.y + p.hn + px(3), x0 + colW, p.y + p.hn + px(3) + p.hd + px(4)}
		miText(mw.dc, e.desc, &rd, dtWordBreak)
		pSelectObject.Call(mw.dc, o2)
	}
	pGdiFlush.Call()
	// ghép: nền tối 92%, viền xanh 2 px, vạch dưới tiêu đề, chữ xanh / trắng
	bw := px(2)
	for y := int32(0); y < h; y++ {
		for x := int32(0); x < w; x++ {
			o := (int(y)*int(w) + int(x)) * 4
			var cr, cg, cb, a float64 = 2, 11, 13, 0.92
			if x < bw || y < bw || x >= w-bw || y >= h-bw || (y >= px(66) && y < px(66)+1 && x >= pad && x < w-pad) {
				cr, cg, cb, a = 142, 236, 245, 1
			}
			if x >= btn.Left && x < btn.Right && y >= btn.Top && y < btn.Bottom { // nút tắt: nền xanh mờ + viền
				cr, cg, cb, a = 18, 52, 58, 0.97
				if x < btn.Left+bw || x >= btn.Right-bw || y < btn.Top+bw || y >= btn.Bottom-bw {
					cr, cg, cb, a = 142, 236, 245, 1
				}
			}
			tc := float64(mc.pix[o+1]) / 255
			tw := float64(mw.pix[o+1]) / 255
			if tc > 0 {
				cr, cg, cb = cr*(1-tc)+142*tc, cg*(1-tc)+236*tc, cb*(1-tc)+245*tc
				a = a + tc*(1-a)
			}
			if tw > 0 {
				cr, cg, cb = cr*(1-tw)+222*tw, cg*(1-tw)+232*tw, cb*(1-tw)+234*tw
				a = a + tw*(1-a)
			}
			d.pix[o], d.pix[o+1], d.pix[o+2], d.pix[o+3] = byte(cb*a+.5), byte(cg*a+.5), byte(cr*a+.5), byte(a*255+.5)
		}
	}
	pt, sz, src := ulwPoint{r.Left, r.Top}, ulwSize{w, h}, ulwPoint{0, 0}
	blend := uint32(0x01FF0000)
	pUpdateLayeredWindow.Call(miWnd, 0, uintptr(unsafe.Pointer(&pt)), uintptr(unsafe.Pointer(&sz)), d.dc,
		uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), 2)
}

// miListOpen: 9/12 — chỉ hiện khung khi người chơi đã bấm vào 1 ô cộng đột biến (game mở danh sách chọn đột biến:
// có 2 nút Cancel / Confirm ở đáy bảng). Màn hình bảng tổ ong ban đầu (chưa bấm ô) không có 2 nút này → không che.
func miListOpen() bool {
	m, ok := gtMapOf(tabMonitor(findAppWindow()))
	if !ok {
		return false
	}
	box := func(xa, xb int64) bool { // vạch viền trên của nút (y 1194, đo trên màn 2560x1440)
		x0, x1 := m.x(xa), m.x(xb)
		y0 := m.y(1194) - 5
		W, H := x1-x0, int32(11)
		if W < 20 {
			return false
		}
		d := newDIB(W, H)
		if d == nil {
			return false
		}
		defer d.free()
		scr, _, _ := pGetDC.Call(0)
		if scr == 0 {
			return false
		}
		r, _, _ := pBitBlt.Call(d.dc, 0, 0, uintptr(W), uintptr(H), scr, uintptr(x0), uintptr(y0), 0x00CC0020)
		pReleaseDC.Call(0, scr)
		if r == 0 {
			return false
		}
		for y := 0; y < int(H); y++ {
			hit := 0
			for x := 0; x < int(W); x++ {
				o := (y*int(W) + x) * 4
				rr, gg, bb := int(d.pix[o+2]), int(d.pix[o+1]), int(d.pix[o])
				if gg > 150 && bb > 160 && gg-rr > 35 {
					hit++
				}
			}
			if hit*10 >= int(W)*6 {
				return true
			}
		}
		return false
	}
	return box(2160, 2372) && box(932, 1119)
}
