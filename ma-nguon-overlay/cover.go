package main

// 9/12: MÀN HÌNH CHỜ lúc app đang tự vào server — phủ kín khung game bằng hình kiểu launcher (không có nút),
// 4 bước: mở game → tìm máy chủ → kết nối → tải bản đồ (+ hình thứ 5: chưa vào được server).
// 11/12 (z56) bỏ; 12/12 (z88) dùng lại cho bản tự vào server không dùng chuột / bàn phím (uiajoin.go):
//   · app không còn bấm chuột vào game nên màn hình chờ KHÔNG cho chuột đi xuyên qua nữa — người chơi lỡ bấm chuột
//     trong lúc chờ cũng không bấm nhầm vào menu game đang bị che ở dưới;
//   · app không còn phải chụp màn hình để nhìn menu game nên bỏ luôn chế độ "không bị chụp".
// Vào hẳn bản đồ / tự vào thất bại / người chơi bấm ESC → tắt màn hình chờ.
//
// THỨ TỰ TRÊN DƯỚI (z91–z92):
//   · Game đang là cửa sổ người chơi dùng → màn hình chờ "luôn nằm trên", đưa lên MỘT lần (không giành chỗ liên tục với lớp phủ
//     của Discord nữa → lớp phủ Discord hết nhấp nháy, nằm yên phía trên).
//   · Người chơi mở / chuyển sang app khác → màn hình chờ KHÔNG tắt nữa (trước: tắt hẳn, lộ menu game đang tự bấm ở dưới) mà
//     thôi "luôn nằm trên" và nằm ngay trên cửa sổ game, dưới app kia — như thể nó là một phần của game.
//
// VÒNG XOAY (z93): ở bước đang chạy, ô vuông vàng đứng yên được thay bằng vòng xoay 2 cung ngược chiều (spin.go), ~64 khung hình / giây,
// mỗi khung chỉ vẽ lại một mảnh nhỏ quanh ô đó (ở 1920x1080: 40x44 điểm ảnh). Sang bước nào thì vòng xoay nằm ở bước đó.
// Bước 4 (chưa vào được server) không có vòng xoay. Không chuẩn bị được mảnh (màn hình hẹp hơn 16:9 làm ô vuông bị cắt mất,
// hình chờ đổi bố cục…) → hiện ô vàng đứng yên như trước.

import (
	"bytes"
	_ "embed"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

//go:embed cover0.jpg
var cover0 []byte

//go:embed cover1.jpg
var cover1 []byte

//go:embed cover2.jpg
var cover2 []byte

//go:embed cover3.jpg
var cover3 []byte

//go:embed cover4.jpg
var cover4 []byte

var (
	pSetWindowDisplayAffinity = user32.NewProc("SetWindowDisplayAffinity") // mmap.go dùng
	pGetAsyncKeyStateCv       = user32.NewProc("GetAsyncKeyState")
	pUpdateWindowCv           = user32.NewProc("UpdateWindow")
	pGetWindowCv              = user32.NewProc("GetWindow")
	pSaveDCCv                 = gdi32.NewProc("SaveDC")
	pRestoreDCCv              = gdi32.NewProc("RestoreDC")
	pExcludeClipRectCv        = gdi32.NewProc("ExcludeClipRect")
)

const cvSpinTimer = 0x5601 // số hiệu đồng hồ của vòng xoay

// cvSp: trạng thái vòng xoay — CHỈ dùng trên luồng giao diện (WM_PAINT, WM_TIMER, cvShow, cvHide).
var cvSp struct {
	ok     bool // đã chuẩn bị xong mảnh cho (step, dw, dh) bên dưới
	tried  bool // đã thử chuẩn bị cho (step, dw, dh) — không được thì thôi, không thử lại mỗi lần vẽ
	step   int
	dw, dh int32
	g      spGeom
	buf    *dib   // mảnh đang hiện (mỗi khung hình vẽ lại rồi chép lên cửa sổ)
	clean  []byte // mảnh nền đã xoá ô vàng
	sp     *spinner
	t0     time.Time // mốc thời gian quay (giữ nguyên qua các bước → sang bước mới vòng xoay không giật về góc đầu)
	timer  bool
	frames int // số khung hình đã vẽ kể từ lúc màn hình chờ hiện ra (ghi nhật ký lúc tắt)
	since  time.Time
	spent  time.Duration // tổng thời gian vẽ các khung hình đó (tính + chép lên cửa sổ)
}

// cvSpinPrep (luồng giao diện, trong WM_PAINT): chuẩn bị mảnh vòng xoay cho bước step ở cỡ cửa sổ dw x dh.
// Kết quả ở cvSp.ok; false → vẽ như cũ (ô vàng đứng yên).
func cvSpinPrep(f *dib, step int, dw, dh, cx, cy, cw, ch int32) {
	if cvSp.tried && cvSp.step == step && cvSp.dw == dw && cvSp.dh == dh {
		return
	}
	cvSp.ok, cvSp.tried, cvSp.step, cvSp.dw, cvSp.dh = false, true, step, dw, dh
	if step > 3 {
		return // hình "chưa vào được server": không có bước đang chạy
	}
	g, ok := spLayout(step, int(dw), int(dh), int(cx), int(cy), int(cw), int(ch))
	if !ok {
		logf("màn hình chờ: bước %d không có vòng xoay ở cỡ %dx%d (ô vuông nằm ngoài cửa sổ hoặc cửa sổ quá nhỏ) → để ô vàng đứng yên", step, dw, dh)
		return
	}
	if cvSp.buf == nil || cvSp.buf.w != int32(g.W) || cvSp.buf.h != int32(g.H) {
		cvSp.buf.free()
		cvSp.buf = newDIB(int32(g.W), int32(g.H))
		if cvSp.buf == nil {
			return
		}
	}
	// Vẽ đúng phần hình của mảnh: CÙNG phép co giãn như cả khung, chỉ dời gốc toạ độ → từng điểm ảnh trùng với hình trên cửa sổ.
	pSetStretchBltMode.Call(cvSp.buf.dc, 4)
	pStretchBlt.Call(cvSp.buf.dc, uintptr(int32(-g.X)), uintptr(int32(-g.Y)), uintptr(dw), uintptr(dh), f.dc, uintptr(cx), uintptr(cy), uintptr(cw), uintptr(ch), 0x00CC0020)
	pGdiFlush.Call()
	if !spIsMarker(cvSp.buf.pix, g.W, g.H, g) {
		logf("màn hình chờ: bước %d — không thấy ô vàng ở chỗ đặt vòng xoay (%dx%d) → để nguyên hình", step, dw, dh)
		return
	}
	var pre []byte
	if buildTag != "phát hành" {
		pre = append(pre, cvSp.buf.pix...)
	}
	spErase(cvSp.buf.pix, g.W, g.H, g.Margin)
	cvSp.clean = append(cvSp.clean[:0], cvSp.buf.pix...)
	cvSp.sp = newSpinner(g.W, g.H, g.CX, g.CY, g.D)
	cvSp.g, cvSp.ok = g, true
	logf("màn hình chờ: vòng xoay ở bước %d · mảnh %dx%d tại (%d,%d) · đường kính %.1f", step, g.W, g.H, g.X, g.Y, g.D)
	if pre != nil {
		cvSpinCheck(f, step, dw, dh, cx, cy, cw, ch, pre)
	}
}

// cvSpinFrame (luồng giao diện): vẽ khung hình hiện tại của vòng xoay lên hdc của màn hình chờ.
func cvSpinFrame(hdc uintptr) {
	if !cvSp.ok || cvSp.buf == nil || cvSp.sp == nil || hdc == 0 {
		return
	}
	g := cvSp.g
	t := time.Now()
	cvSp.sp.draw(cvSp.buf.pix, cvSp.clean, t.Sub(cvSp.t0).Seconds())
	pBitBlt.Call(hdc, uintptr(g.X), uintptr(g.Y), uintptr(g.W), uintptr(g.H), cvSp.buf.dc, 0, 0, 0x00CC0020)
	cvSp.frames++
	cvSp.spent += time.Since(t)
}

// cvSpinCheck (CHỈ bản dựng thử, bản phát hành không chạy): tự kiểm trên máy thật để xem lại từ xa —
//
//	· vẽ cả khung vào bộ nhớ bằng đúng phép co giãn của màn hình chờ rồi so mảnh vòng xoay (lúc chưa xoá) với đúng vùng đó:
//	  lệch 0 = mảnh trùng khít từng điểm ảnh với hình trên cửa sổ;
//	· lưu hình cả khung đã có vòng xoay ra tệp cover-thu-b<bước>.png trong thư mục app.
func cvSpinCheck(f *dib, step int, dw, dh, cx, cy, cw, ch int32, pre []byte) {
	t := time.Now()
	full := newDIB(dw, dh)
	if full == nil {
		return
	}
	defer full.free()
	pSetStretchBltMode.Call(full.dc, 4)
	pStretchBlt.Call(full.dc, 0, 0, uintptr(dw), uintptr(dh), f.dc, uintptr(cx), uintptr(cy), uintptr(cw), uintptr(ch), 0x00CC0020)
	pGdiFlush.Call()
	g, w := cvSp.g, int(dw)
	worst, diffN := 0, 0
	for y := 0; y < g.H; y++ {
		for x := 0; x < g.W; x++ {
			i, o := (y*g.W+x)*4, ((g.Y+y)*w+g.X+x)*4
			for c := 0; c < 3; c++ {
				d := int(pre[i+c]) - int(full.pix[o+c])
				if d < 0 {
					d = -d
				}
				if d > 0 {
					diffN++
				}
				if d > worst {
					worst = d
				}
			}
		}
	}
	cur := make([]byte, len(cvSp.clean))
	cvSp.sp.draw(cur, cvSp.clean, time.Since(cvSp.t0).Seconds())
	for y := 0; y < g.H; y++ {
		copy(full.pix[((g.Y+y)*w+g.X)*4:((g.Y+y)*w+g.X+g.W)*4], cur[y*g.W*4:(y+1)*g.W*4])
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, int(dh)))
	for i := 0; i < w*int(dh); i++ {
		img.Pix[i*4], img.Pix[i*4+1], img.Pix[i*4+2], img.Pix[i*4+3] = full.pix[i*4+2], full.pix[i*4+1], full.pix[i*4], 255
	}
	logf("màn hình chờ [tự kiểm bản thử] bước %d: mảnh vòng xoay so với hình cả khung lệch tối đa %d / 255 (%d giá trị khác) · mất %d ms", step, worst, diffN, time.Since(t).Milliseconds())
	go func() {
		var buf bytes.Buffer
		enc := png.Encoder{CompressionLevel: png.BestSpeed}
		if enc.Encode(&buf, img) == nil {
			_ = os.WriteFile(filepath.Join(baseDir, fmt.Sprintf("cover-thu-b%d.png", step)), buf.Bytes(), 0o644)
		}
	}()
}

// số lần đã đưa màn hình chờ lên trên / xuống dưới app khác (ghi nhật ký để kiểm tra không còn đổi chỗ liên tục)
var (
	cvRaises  int
	cvRaiseAt time.Time
	cvYields  int
	cvYieldAt time.Time
	cvFront   atomic.Bool    // màn hình chờ đang ở chế độ "game là cửa sổ đang dùng" (khi đó mới nghe phím ESC)
	cvGame    atomic.Uintptr // cửa sổ game màn hình chờ đang che
)

// cvUnder: cửa sổ a nằm DƯỚI cửa sổ b — đi từ b xuống dưới theo thứ tự cửa sổ của Windows, gặp a là đúng.
func cvUnder(a, b uintptr) bool {
	h := b
	for i := 0; h != 0 && i < 4000; i++ {
		h, _, _ = pGetWindowCv.Call(h, 2) // GW_HWNDNEXT: cửa sổ ngay bên dưới
		if h == a {
			return true
		}
	}
	return false
}

func cvTopmost(h uintptr) bool {
	ex, _, _ := pGetWindowLongPtrW.Call(h, ^uintptr(19)) // GWL_EXSTYLE
	return ex&WS_EX_TOPMOST != 0
}

var cv struct {
	sync.Mutex
	wnd    uintptr
	frames [5]*dib
	step   int
	shown  bool
	rect   RECT
}

var cvOn atomic.Bool

func cvDecode(b []byte) *dib {
	img, err := jpeg.Decode(bytes.NewReader(b))
	if err != nil {
		return nil
	}
	r := img.Bounds()
	rgba := image.NewRGBA(r)
	draw.Draw(rgba, r, img, r.Min, draw.Src)
	d := newDIB(int32(r.Dx()), int32(r.Dy()))
	if d == nil {
		return nil
	}
	for i := 0; i < r.Dx()*r.Dy(); i++ {
		d.pix[i*4], d.pix[i*4+1], d.pix[i*4+2], d.pix[i*4+3] = rgba.Pix[i*4+2], rgba.Pix[i*4+1], rgba.Pix[i*4], 255
	}
	return d
}

func cvProc(h, m, wp, lp uintptr) uintptr {
	switch m {
	case 0x000F: // WM_PAINT
		var ps PAINTSTRUCT
		hdc, _, _ := pBeginPaint.Call(h, uintptr(unsafe.Pointer(&ps)))
		var rc RECT
		pGetClientRect.Call(h, uintptr(unsafe.Pointer(&rc)))
		cv.Lock()
		step := cv.step
		f := cv.frames[step]
		cv.Unlock()
		if f != nil && hdc != 0 {
			// phủ kín, giữ tỉ lệ (cắt bớt mép như background-size: cover)
			dw, dh := rc.W(), rc.H()
			cx, cy, cw, ch := cvCrop(f.w, f.h, dw, dh)
			cvSpinPrep(f, step, dw, dh, cx, cy, cw, ch)
			saved := uintptr(0)
			if cvSp.ok { // chừa mảnh của vòng xoay ra → ô vàng đứng yên trong hình không bao giờ lọt lên màn hình (không nháy lúc đổi bước)
				saved, _, _ = pSaveDCCv.Call(hdc)
				g := cvSp.g
				pExcludeClipRectCv.Call(hdc, uintptr(g.X), uintptr(g.Y), uintptr(g.X+g.W), uintptr(g.Y+g.H))
			}
			pSetStretchBltMode.Call(hdc, 4)
			pStretchBlt.Call(hdc, 0, 0, uintptr(dw), uintptr(dh), f.dc, uintptr(cx), uintptr(cy), uintptr(cw), uintptr(ch), 0x00CC0020)
			if cvSp.ok {
				if saved != 0 {
					pRestoreDCCv.Call(hdc, saved)
				}
				cvSpinFrame(hdc)
			}
		}
		pEndPaint.Call(h, uintptr(unsafe.Pointer(&ps)))
		return 0
	case 0x0113: // WM_TIMER: khung hình kế tiếp của vòng xoay — chỉ vẽ lại mảnh nhỏ, không đụng phần còn lại
		if wp == cvSpinTimer {
			if cvSp.ok {
				if hdc, _, _ := pGetDC.Call(h); hdc != 0 {
					cvSpinFrame(hdc)
					pReleaseDC.Call(h, hdc)
				}
			}
			return 0
		}
	case 0x0014: // WM_ERASEBKGND: WM_PAINT vẽ kín cả khung → khỏi xoá nền (không nháy)
		return 1
	case 0x0201: // WM_LBUTTONDOWN: đang ở app khác mà bấm vào màn hình chờ = muốn quay lại game → đưa game lên làm cửa sổ đang dùng
		if g := cvGame.Load(); g != 0 && !cvFront.Load() {
			pSetForegroundWindow.Call(g)
		}
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(h, m, wp, lp)
	return r
}

// cvInit (luồng giao diện): tạo cửa sổ + giải mã 5 hình. Lỗi → không có màn hình chờ (app vẫn tự vào server bình thường).
func cvInit() bool {
	if cv.wnd != 0 {
		return true
	}
	for i, b := range [][]byte{cover0, cover1, cover2, cover3, cover4} {
		cv.frames[i] = cvDecode(b)
		if cv.frames[i] == nil {
			logf("màn hình chờ: không giải mã được hình %d", i)
			return false
		}
	}
	cursor, _, _ := pLoadCursorW.Call(0, 32512)
	wc := WNDCLASSEX{Size: uint32(unsafe.Sizeof(WNDCLASSEX{})), Style: 0x0003, WndProc: syscall.NewCallback(cvProc), Instance: hInst, Cursor: cursor,
		ClassName: u16("VNUTCover"), Icon: appIcon, IconSm: appIconSm}
	pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	// luôn nằm trên · không có nút trên thanh tác vụ · bấm vào không làm game mất tiêu điểm (NOACTIVATE). KHÔNG có WS_EX_TRANSPARENT:
	// chuột bấm vào màn hình chờ dừng ở đây, không rơi xuống menu game.
	exs := uintptr(WS_EX_TOPMOST | WS_EX_TOOLWINDOW | WS_EX_LAYERED | WS_EX_NOACTIVATE)
	cv.wnd, _, _ = pCreateWindowExW.Call(exs, uintptr(unsafe.Pointer(u16("VNUTCover"))), uintptr(unsafe.Pointer(u16("Viet Nam Ultra"))),
		WS_POPUP, 0, 0, 10, 10, 0, 0, hInst, 0)
	if cv.wnd == 0 {
		return false
	}
	pSetLayeredWindowAttributes.Call(cv.wnd, 0, 255, 2) // LWA_ALPHA đặc
	logf("màn hình chờ: sẵn sàng")
	return true
}

// cvShow: hiện / cập nhật màn hình chờ trên khung game g ở bước step (0..3; 4 = chưa vào được server).
// under ≠ 0: người chơi đang dùng cửa sổ đó của app khác → màn hình chờ nằm ngay trên game, dưới cửa sổ đó.
func cvShow(g uintptr, step int, under uintptr) {
	onUI(func() {
		if !cvInit() {
			return
		}
		r, ok := gameClient(g)
		if !ok {
			return
		}
		cv.Lock()
		first, moved := !cv.shown, cv.rect != r
		changed := cv.step != step || first || moved // đổi bước / đổi cỡ khung game → vẽ lại TOÀN BỘ
		cv.step, cv.shown, cv.rect = step, true, r
		cv.Unlock()
		if first { // vừa hiện ra: bật đồng hồ vòng xoay (15 ms ≈ mỗi nhịp đồng hồ hệ thống ≈ 64 khung hình / giây)
			cvSp.tried, cvSp.ok, cvSp.frames, cvSp.spent, cvSp.since = false, false, 0, 0, time.Now()
			if cvSp.t0.IsZero() {
				cvSp.t0 = cvSp.since
			}
			if !cvSp.timer {
				if t, _, _ := pSetTimer.Call(cv.wnd, cvSpinTimer, 15, 0); t != 0 {
					cvSp.timer = true
				}
			}
		}
		cvGame.Store(g)
		if under != 0 && cvTopmost(g) { // cửa sổ game tự nó "luôn nằm trên" → màn hình chờ cũng phải thế mới che được
			under = 0
		}
		x, y, w, h := uintptr(r.Left), uintptr(r.Top), uintptr(r.W()), uintptr(r.H())
		if under != 0 {
			// NGƯỜI CHƠI ĐANG DÙNG APP KHÁC: thôi "luôn nằm trên", chèn màn hình chờ vào ngay trên cửa sổ game.
			need := first || cvTopmost(cv.wnd) || !cvUnder(g, cv.wnd) || !cvUnder(cv.wnd, under)
			if need && (first || cvFront.Load() || time.Since(cvYieldAt) > time.Second) {
				cvYields++
				cvYieldAt = time.Now()
				prev, _, _ := pGetWindowCv.Call(g, 3) // GW_HWNDPREV: cửa sổ ngay trên game
				if prev == cv.wnd {
					prev, _, _ = pGetWindowCv.Call(cv.wnd, 3)
				}
				if prev == 0 {
					prev = under
				}
				// chèn ngay sau prev (= ngay trên game). prev là cửa sổ thường → Windows tự bỏ "luôn nằm trên" của màn hình chờ.
				pSetWindowPos.Call(cv.wnd, prev, x, y, w, h, SWP_NOACTIVATE|SWP_SHOWWINDOW)
				if cvTopmost(cv.wnd) { // vẫn còn "luôn nằm trên" (prev lại là cửa sổ luôn-nằm-trên) → gỡ rồi đặt ngay dưới cửa sổ người chơi đang dùng
					pSetWindowPos.Call(cv.wnd, HWND_NOTOPMOST, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE)
					pSetWindowPos.Call(cv.wnd, under, x, y, w, h, SWP_NOACTIVATE)
				}
				logf("màn hình chờ: người chơi đang dùng cửa sổ khác (%s · %s) → nằm ngay trên game, dưới cửa sổ đó (lần %d)", className(under), filepath.Base(processPath(windowPID(under))), cvYields)
			} else if moved {
				pSetWindowPos.Call(cv.wnd, 0, x, y, w, h, SWP_NOACTIVATE|SWP_NOZORDER)
			}
			cvFront.Store(false)
		} else {
			// GAME LÀ CỬA SỔ ĐANG DÙNG: "luôn nằm trên", đưa lên MỘT lần lúc hiện ra / lúc quay lại game, hoặc khi thấy nó đang nằm
			// dưới cửa sổ game (tối đa 1 lần / giây). Không đưa lên liên tục → không giành chỗ với lớp phủ Discord.
			if first || !cvTopmost(cv.wnd) || (!cvUnder(g, cv.wnd) && time.Since(cvRaiseAt) > time.Second) {
				cvRaises++
				cvRaiseAt = time.Now()
				pSetWindowPos.Call(cv.wnd, HWND_TOPMOST, x, y, w, h, SWP_NOACTIVATE|SWP_SHOWWINDOW)
				logf("màn hình chờ: đưa lên trên game (lần %d)", cvRaises)
			} else if moved {
				pSetWindowPos.Call(cv.wnd, 0, x, y, w, h, SWP_NOACTIVATE|SWP_NOZORDER)
			}
			cvFront.Store(true)
		}
		if changed {
			var wr, cr RECT
			pGetWindowRect.Call(cv.wnd, uintptr(unsafe.Pointer(&wr)))
			pGetClientRect.Call(cv.wnd, uintptr(unsafe.Pointer(&cr)))
			var gw RECT
			pGetWindowRect.Call(g, uintptr(unsafe.Pointer(&gw)))
			logf("màn hình chờ: bước %d · khung game %v (cửa sổ %v) · màn hình chờ %v (trong %dx%d) · dpi game %.2f", step, r, gw, wr, cr.W(), cr.H(), dpiOf(g))
			pInvalidateRect.Call(cv.wnd, 0, 0)
			pUpdateWindowCv.Call(cv.wnd)
		}
		cvOn.Store(true)
	})
}

func cvHide() {
	cvOn.Store(false)
	cvFront.Store(false)
	onUI(func() {
		if cv.wnd != 0 {
			if cvSp.timer {
				pKillTimer.Call(cv.wnd, cvSpinTimer)
				cvSp.timer = false
			}
			pShowWindow.Call(cv.wnd, SW_HIDE)
		}
		cv.Lock()
		was := cv.shown
		cv.shown = false
		cv.Unlock()
		if was && cvSp.frames > 0 {
			sec := time.Since(cvSp.since).Seconds()
			logf("màn hình chờ: vòng xoay đã vẽ %d khung hình trong %.0f giây (%.0f khung / giây) · mỗi khung mất trung bình %.0f micrô giây", cvSp.frames, sec,
				float64(cvSp.frames)/math.Max(sec, 0.001), float64(cvSp.spent.Microseconds())/float64(cvSp.frames))
		}
		cvSp.ok, cvSp.tried, cvSp.frames, cvSp.spent = false, false, 0, 0
	})
}

// cvEsc: người chơi đang bấm ESC (màn hình chờ đang hiện → tự chọn server).
func cvEsc() bool {
	r, _, _ := pGetAsyncKeyStateCv.Call(0x1B)
	return r&0x8000 != 0
}

var pCombineRgnCv = syscall.NewLazyDLL("gdi32.dll").NewProc("CombineRgn") // skinwin.go dùng
