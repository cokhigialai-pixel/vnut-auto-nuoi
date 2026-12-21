//go:build windows

package main

// z192 (14/12, chủ server: "cho tao xem tất cả các popup bên phải để tao sửa lại kích thước chiều ngang"):
// Ctrl+F2 (chỉ chủ server, trong game) → hiện CÙNG LÚC mọi popup mép phải, đúng cỡ thật trên màn hình này, mỗi cái đánh số + ghi
// bề ngang (điểm ảnh). Cột phải = các popup đứng sát mép phải như lúc chơi; cột trái = các popup rộng (liên minh, nhóm đông,
// kết quả xổ số). Đứng 45 giây (bấm F2 / Ctrl+F2 / mở app là cất). Ảnh mẫu lưu kèm: popup-mau.png trong thư mục dữ liệu app.

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"time"
	"unsafe"
)

const hkF2All = 5

var (
	f2AllWnd  uintptr
	f2AllSeq  atomic.Int64
	f2AllOnAt atomic.Int64
)

type f2AllItem struct {
	name string
	w, h int
	pix  []byte
	x, y int // vị trí trong tấm ghép
}

func f2AllHide() {
	f2AllSeq.Add(1)
	if f2AllOnAt.Swap(0) != 0 {
		onUI(func() {
			if f2AllWnd != 0 {
				pShowWindow.Call(f2AllWnd, SW_HIDE)
			}
		})
	}
}

func f2ShowAll() {
	if !ownerPlaying() {
		return
	}
	if f2AllOnAt.Load() != 0 { // đang hiện → bấm lại là cất
		f2AllHide()
		return
	}
	f2Clear()
	g := findGameWindow()
	if g == 0 {
		return
	}
	area, ok := windowRect(g)
	if !ok || area.W() < 400 {
		return
	}
	defer func() {
		if r := recover(); r != nil {
			logf("Ctrl+F2: lỗi khi vẽ tấm mẫu: %v", r)
		}
	}()
	k := xsScale(area)
	kl := k * 0.78
	who := "Zeroth"
	tag, tagC := kpTagOf(who)
	ks := ksSpec{Name: who, Tag: tag, TagC: tagC, Sub: "Tyrannosaurus 100%", Vic: "Người chơi thử", Av: kpAvImg(who)}
	inf := xsInfoGet()
	mk := func(name string, uw, uh, sc float64, build func(w, h int) []byte) *f2AllItem {
		w, h := int(uw*sc), int(uh*sc)
		return &f2AllItem{name: name, w: w, h: h, pix: build(w, h)}
	}
	colA := []*f2AllItem{
		mk("NHÃN XỔ SỐ", xsLblW, xsLblH, kl, func(w, h int) []byte {
			l := xsLblBuild(w, h, "XỔ SỐ", itoa(inf.H)+":00", "Giải nhất "+xsN(xsAt(inf.Z, 0, 1000))+" ULTRA", xsLine3(time.Now(), inf))
			return l.base
		}),
		mk("ĐẾM NGƯỢC KHỞI ĐỘNG LẠI", xsLblW, xsLblH, kl, func(w, h int) []byte {
			out := make([]byte, w*h*4)
			rsFrame(rsBuildBase(w, h, false, 0, "06:00"), 298, 360, out)
			return out
		}),
		mk("SẮP KHỞI ĐỘNG LẠI (1 PHÚT CUỐI)", xsLblW, xsLblH, kl, func(w, h int) []byte {
			out := make([]byte, w*h*4)
			rsFrame(rsBuildBase(w, h, true, 0, "06:00"), 9, 360, out)
			return out
		}),
		mk("CHUỖI HẠ GỤC ×3", ksW, ksH, kl, func(w, h int) []byte { s := ks; s.N = 3; return ksBuild(w, h, s) }),
		mk("HUYỀN THOẠI ×7", ksW, ksH, kl, func(w, h int) []byte { s := ks; s.N = 7; return ksBuild(w, h, s) }),
		mk("VÙNG x8 (ĐÃ VÀO VÙNG)", rsW, rsH, kl, func(w, h int) []byte {
			return zxBuild(w, h, zxSpec{Mode: 1, K: 8, Name: "Forks Plains", To: "06:00", Test: true})
		}),
	}
	comp := []dgComp{{T: "FOR", C: "#5b9cf5", N: 12}, {T: "RLPN", C: "#e0503f", N: 7}, {N: 3}}
	colB := []*f2AllItem{
		mk("NGHI LIÊN MINH", lm2W, rsH, kl, func(w, h int) []byte {
			return lmClanBuild(w, h, lmSpec{TA: "FOR", TB: "RLPN", CA: "#5b9cf5", CB: "#e0503f", NA: 6, NB: 3, ND: 3, NT: 2, P: 12, Test: true, Owner: true})
		}),
		mk("NHÓM ĐÔNG (CẢ SERVER)", dgW, dgH, kl, func(w, h int) []byte {
			return dgBuild(w, h, dgSpec{Kind: "dg", Ev: "new", N: 22, Act: "move", Head: "Đông Bắc", D: 1400, Dir: "Tây Nam", Test: true, Comp: comp})
		}),
		mk("NHÓM ĐÔNG Ở GẦN", dgW, dgH, kl, func(w, h int) []byte {
			return dgBuild(w, h, dgSpec{Kind: "dgn", Ev: "appr", N: 22, Act: "move", Head: "Tây", D: 450, Dir: "Đông", Test: true, Comp: comp})
		}),
		mk("KẾT QUẢ XỔ SỐ", xsPopW, xsPopH, k, func(w, h int) []byte {
			return xsPopBuild(w, h, xsPopSpec{D: "mẫu", N: []int{123, 456, 789}, C: []int{1, 2, 3}, Nm: [][]string{{"Zeroth"}, {"Seven", "Tèo"}, {"Đu Đủ", "GUCCI", "Gareth"}}, S: 57, Z: []int{1000, 500, 300}, Prc: inf.P})
		}),
	}
	// xếp chỗ: chữ đánh số nằm trên mỗi popup
	capH := int(24 * k)
	gap := int(8 * k)
	right := int(area.Right) // mép phải thật của màn hình game
	marR := int(10 * k)      // các popup cách mép phải 10·k như lúc chơi
	top := int(area.Top) + int(float64(area.H())*0.06)
	wA, wB := 0, 0
	for _, it := range colA {
		wA = maxI(wA, it.w)
	}
	for _, it := range colB {
		wB = maxI(wB, it.w)
	}
	xA1 := right - marR         // mép phải cột A (đúng chỗ thật)
	xB1 := xA1 - wA - int(30*k) // mép phải cột B
	sx0 := xB1 - wB - int(10*k) // mép trái tấm ghép (toạ độ màn hình)
	if sx0 < int(area.Left) {
		sx0 = int(area.Left)
	}
	y := top
	for _, it := range colA {
		y += capH
		it.x, it.y = xA1-it.w, y
		y += it.h + gap
	}
	hA := y
	y = top
	for _, it := range colB {
		y += capH
		it.x, it.y = xB1-it.w, y
		y += it.h + gap
	}
	sy1 := maxI(hA, y)
	W, H := right-sx0, sy1-top
	if W <= 0 || H <= 0 {
		return
	}
	sheet := make([]byte, W*H*4)
	n := 0
	all := append(append([]*f2AllItem{}, colA...), colB...)
	for _, it := range all {
		n++
		if len(it.pix) < it.w*it.h*4 {
			continue
		}
		f2Blit(sheet, W, H, it.pix, it.w, it.h, it.x-sx0, it.y-top)
		f2Caption(sheet, W, H, strconv.Itoa(n)+". "+it.name+" · ngang "+strconv.Itoa(it.w)+" px", it.x-sx0, it.y-top-capH, it.x-sx0+it.w, capH, k)
	}
	// lưu ảnh mẫu (Claude / chủ server xem lại được)
	fn := filepath.Join(dataDir, "popup-mau.png")
	if err := f2SavePNG(fn, sheet, W, H); err != nil {
		logf("Ctrl+F2: không lưu được ảnh mẫu: %v", err)
	}
	ws := ""
	for i, it := range all {
		ws += " · " + strconv.Itoa(i+1) + "=" + strconv.Itoa(it.w) + "x" + strconv.Itoa(it.h)
	}
	logf("Ctrl+F2: hiện tất cả popup mép phải (màn hình %dx%d, k=%.3f)%s · ảnh mẫu %s", area.W(), area.H(), k, ws, fn)
	seq := f2AllSeq.Add(1)
	x0, y0 := int32(sx0), int32(top)
	onUI(func() {
		if seq != f2AllSeq.Load() {
			return
		}
		if f2AllWnd == 0 {
			exs := uintptr(WS_EX_TOPMOST | WS_EX_TOOLWINDOW | WS_EX_LAYERED | WS_EX_NOACTIVATE | WS_EX_TRANSPARENT)
			f2AllWnd, _, _ = pCreateWindowExW.Call(exs, uintptr(unsafe.Pointer(u16("VNUTOverlay"))), uintptr(unsafe.Pointer(u16("VNUT Mau Popup"))),
				WS_POPUP, 0, 0, 10, 10, 0, 0, hInst, 0)
			if f2AllWnd == 0 {
				return
			}
		}
		d := newDIB(int32(W), int32(H))
		if d == nil {
			return
		}
		copy(d.pix, sheet)
		pt, sz, src := ulwPoint{x0, y0}, ulwSize{int32(W), int32(H)}, ulwPoint{0, 0}
		blend := uint32(0x01FF0000)
		setPos(f2AllWnd, HWND_TOPMOST, x0, y0, int32(W), int32(H), SWP_NOACTIVATE|SWP_SHOWWINDOW)
		pUpdateLayeredWindow.Call(f2AllWnd, 0, uintptr(unsafe.Pointer(&pt)), uintptr(unsafe.Pointer(&sz)), d.dc,
			uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), 2)
		d.free()
		f2AllOnAt.Store(time.Now().UnixNano())
	})
	go func() { // tự cất sau 45 giây / khi mở app / rời game
		for i := 0; i < 225; i++ {
			time.Sleep(200 * time.Millisecond)
			if seq != f2AllSeq.Load() {
				return
			}
			if _, inGame := gameForeground(); !inGame || tabIsOn() {
				break
			}
		}
		if seq == f2AllSeq.Load() {
			f2AllHide()
		}
	}()
}

func maxI(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// f2Blit: chép ảnh BGRA nhân trước alpha vào tấm ghép (đè kiểu src-over)
func f2Blit(dst []byte, W, H int, src []byte, w, h, x0, y0 int) {
	for y := 0; y < h; y++ {
		Y := y0 + y
		if Y < 0 || Y >= H {
			continue
		}
		for x := 0; x < w; x++ {
			X := x0 + x
			if X < 0 || X >= W {
				continue
			}
			s := src[(y*w+x)*4:]
			a := int(s[3])
			if a == 0 {
				continue
			}
			d := dst[(Y*W+X)*4:]
			for c := 0; c < 4; c++ {
				d[c] = byte(int(s[c]) + int(d[c])*(255-a)/255)
			}
		}
	}
}

// f2Caption: dòng chữ trắng trên nền đen mờ, căn phải theo mép phải của popup
func f2Caption(dst []byte, W, H int, s string, x0, y0, x1, h int, k float64) {
	m := jpText(s, "sans", 14*k, 700)
	if m.w == 0 {
		return
	}
	pw := int(m.adv+16*k) + 1
	cw := maxI(pw, 10)
	c := &jpCanvas{cw, h, make([]float32, cw*h*4)}
	xsRect(c, 0, 2*k, float64(cw), float64(h)-3*k, jpColor{0, 0, 0}, 0.78)
	xsTxt(c, m, 8*k, float64(h)/2+m.cap/2, jpColor{1, 0.86, 0.36})
	out := make([]byte, cw*h*4)
	xsToBGRA(c, out)
	f2Blit(dst, W, H, out, cw, h, x1-cw, y0)
}

func f2SavePNG(fn string, pix []byte, W, H int) error {
	img := image.NewNRGBA(image.Rect(0, 0, W, H))
	for i := 0; i < W*H; i++ {
		b, g, r, a := pix[i*4], pix[i*4+1], pix[i*4+2], pix[i*4+3]
		o := img.Pix[i*4:]
		if a == 0 {
			o[0], o[1], o[2], o[3] = 18, 24, 28, 255 // nền tối như game (xem ảnh dễ)
			continue
		}
		un := func(v byte) byte {
			x := int(v) * 255 / int(a)
			if x > 255 {
				x = 255
			}
			return byte(x)
		}
		// trộn lên nền tối để ảnh lưu giống lúc hiện trên game
		fa := float64(a) / 255
		mix := func(v byte, bg float64) byte { return byte(float64(un(v))*fa + bg*(1-fa) + 0.5) }
		o[0], o[1], o[2], o[3] = mix(r, 18), mix(g, 24), mix(b, 28), 255
	}
	f, err := os.Create(fn)
	if err != nil {
		return err
	}
	defer f.Close()
	return (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(f, img)
}
