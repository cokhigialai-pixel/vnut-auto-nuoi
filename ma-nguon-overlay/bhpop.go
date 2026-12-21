package main

// z37: popup HỒI SỨC SĂN MỒI — T-Rex cắn Triceratops > 500 sát thương → plugin trên máy chủ hồi 2% máu + 2% thể lực (14/12)
// rồi báo qua trạm chuyển tiếp (khoá "bh" trong chỉ số thêm). Trang app vẽ khung (canvas, đúng mẫu đã duyệt) → app hiện
// 3 giây ngay phía trên cụm ô lục giác của game (góc phải dưới), bấm xuyên qua được.

import (
	"image"
	"math"
	"sync"
	"time"
	"unsafe"
)

var (
	bhWnd   uintptr
	bhMu    sync.Mutex
	bhImg   *image.NRGBA
	bhUntil time.Time
	bhLast  = -1.0 // số lần hồi gần nhất plugin báo (đếm từ lúc server chạy)
	bhBuf   *dib
)

// bhEx: gọi khi nhận chỉ số thêm của mình từ trạm chuyển tiếp (hitpop.go)
func bhEx(ex map[string]float64) {
	ehEx(ex) // 19/12: ăn hồi máu (plugin eatheal.lua)
	tsEx(ex) // 19/12: Triceratops húc trúng người +5% thể lực (plugin tricest.lua)
	n, ok := ex["bh"]
	if !ok {
		return
	}
	bhMu.Lock()
	prev := bhLast
	bhLast = n
	bhMu.Unlock()
	if n == prev {
		return
	}
	// mở app giữa chừng: chỉ hiện nếu lần hồi vừa xảy ra (≤ 20 giây)
	if prev < 0 && math.Abs(float64(time.Now().Unix())-ex["bht"]) > 20 {
		return
	}
	g := findGameWindow()
	h := 1080
	if g != 0 {
		if r, ok := gameClient(g); ok {
			h = int(r.H())
		}
	}
	evalApp("window.__vnutBH&&window.__vnutBH(" + jsStr(ex["bhx"]) + "," + jsStr(ex["bhd"]) + "," + jsStr(h) + ")")
}

// bhShow: trang gửi ảnh khung đã vẽ (data:image/png)
func bhShow(dataURL string) {
	img := kpDecode(dataURL)
	if img == nil {
		return
	}
	bhMu.Lock()
	bhImg, bhUntil = img, time.Now().Add(3200*time.Millisecond)
	bhMu.Unlock()
	onUI(bhPaint)
	time.AfterFunc(3300*time.Millisecond, func() { onUI(bhPaint) })
}

func bhPaint() {
	if bhWnd == 0 {
		exs := uintptr(WS_EX_TOPMOST | WS_EX_TOOLWINDOW | WS_EX_LAYERED | WS_EX_NOACTIVATE | WS_EX_TRANSPARENT)
		bhWnd, _, _ = pCreateWindowExW.Call(exs, uintptr(unsafe.Pointer(u16("VNUTOverlay"))), uintptr(unsafe.Pointer(u16("VNUT BH"))),
			WS_POPUP, 0, 0, 10, 10, 0, 0, hInst, 0)
		if bhWnd == 0 {
			return
		}
	}
	bhMu.Lock()
	img, until := bhImg, bhUntil
	bhMu.Unlock()
	g, fg := gameForeground()
	if img == nil || time.Now().After(until) || !fg || tabIsOn() || srvLocked() || !srvInWorld() {
		pShowWindow.Call(bhWnd, SW_HIDE)
		rsideDel("bh")
		return
	}
	r, ok := gameClient(g)
	if !ok {
		pShowWindow.Call(bhWnd, SW_HIDE)
		return
	}
	w, h := int32(img.Bounds().Dx()), int32(img.Bounds().Dy())
	if bhBuf == nil || bhBuf.w != w || bhBuf.h != h {
		if bhBuf != nil {
			bhBuf.free()
		}
		bhBuf = newDIB(w, h)
	}
	buf := bhBuf
	if buf == nil {
		return
	}
	// NRGBA → BGRA nhân sẵn alpha (UpdateLayeredWindow)
	p := img.Pix
	for i := 0; i+3 < len(p) && i+3 < len(buf.pix); i += 4 {
		a := uint32(p[i+3])
		buf.pix[i] = byte(uint32(p[i+2]) * a / 255)
		buf.pix[i+1] = byte(uint32(p[i+1]) * a / 255)
		buf.pix[i+2] = byte(uint32(p[i]) * a / 255)
		buf.pix[i+3] = byte(a)
	}
	x := r.Right - w - int32(float64(r.W())*0.085)
	y := r.Top + int32(float64(r.H())*0.56) - h
	rsideSet("bh", RECT{x, y, x + w, y + h}) // 13/12: chỗ đứng chung mép phải (rside.go)
	pShowWindow.Call(bhWnd, 8) // SW_SHOWNA
	jpBlit(bhWnd, buf, x, y, w, h)
}

// bhStop: F2 thử popup khác → cất popup hồi sức đang hiện
func bhStop() {
	bhMu.Lock()
	bhUntil = time.Now()
	bhMu.Unlock()
	onUI(bhPaint)
}

// 19/12 23:00 (chủ server): ĂN HỒI MÁU — plugin báo eh (số lần), ehp (% máu vừa cộng), ehh (% máu hiện tại), eht (giờ). Khung dùng chung cửa sổ với hồi sức săn mồi.
var ehLast float64 = -1

func ehEx(ex map[string]float64) {
	n, ok := ex["eh"]
	if !ok {
		return
	}
	bhMu.Lock()
	prev := ehLast
	ehLast = n
	bhMu.Unlock()
	if n == prev || (prev < 0 && math.Abs(float64(time.Now().Unix())-ex["eht"]) > 20) {
		return
	}
	h := 1080
	if g := findGameWindow(); g != 0 {
		if r, ok := gameClient(g); ok {
			h = int(r.H())
		}
	}
	hh := -1.0
	if v, ok := ex["ehh"]; ok {
		hh = v
	}
	evalApp("window.__vnutEH&&window.__vnutEH(" + jsStr(ex["ehp"]) + "," + jsStr(hh) + "," + jsStr(h) + ")")
}

// 19/12 23:30 (chủ server): TRICERATOPS HÚC TRÚNG NGƯỜI CHƠI > 500 sát thương → +5% thể lực — plugin báo ts (số lần), tsd (sát thương), tsp (%), tst (giờ)
var tsLast float64 = -1

func tsEx(ex map[string]float64) {
	n, ok := ex["ts"]
	if !ok {
		return
	}
	bhMu.Lock()
	prev := tsLast
	tsLast = n
	bhMu.Unlock()
	if n == prev || (prev < 0 && math.Abs(float64(time.Now().Unix())-ex["tst"]) > 20) {
		return
	}
	h := 1080
	if g := findGameWindow(); g != 0 {
		if r, ok := gameClient(g); ok {
			h = int(r.H())
		}
	}
	p := ex["tsp"]
	if p <= 0 {
		p = 5
	}
	evalApp("window.__vnutTS&&window.__vnutTS(" + jsStr(p) + "," + jsStr(ex["tsd"]) + "," + jsStr(h) + ")")
}
