package main

// 10/12 (z25): KHUNG HẠ SÁT giữa màn hình — mẫu 6 kiểu 3 (chủ server duyệt trên ảnh mẫu):
// ô lục giác đỏ + dấu chân khủng long + viền đôi mảnh, không chữ. Bật ngay khi trạm VPS báo cú đánh
// của mình giết chết con mồi (người chơi hay AI đều được), cùng lúc với số sát thương cuối cùng.
// Hiện ~1,8 giây rồi mờ dần. Cửa sổ layered xuyên chuột.

import (
	"embed"
	"math"
	"math/rand"
	"sync"
	"time"
	"unsafe"
)

//go:embed ksnd/*.wav
var ksSnd embed.FS

var ksPlaying []byte // giữ bộ nhớ âm thanh đang phát
var ksLastSnd = -1

// ksSay: giọng trợ lý AI nói 1 câu ngẫu nhiên khi hạ sát (theo thanh GIỌNG TRỢ LÝ AI)
func ksSay() {
	vol := voiceVolNow()
	if vol <= 0 {
		return
	}
	i := rand.Intn(6)
	if i == ksLastSnd {
		i = (i + 1) % 6
	}
	ksLastSnd = i
	b, err := ksSnd.ReadFile("ksnd/k" + string(rune('1'+i)) + ".wav")
	if err != nil || len(b) < 44 {
		return
	}
	const sndAsync, sndNoDefault, sndMemory = 0x0001, 0x0002, 0x0004
	w := wavScale(b, vol)
	ksPlaying = w
	procPlaySound.Call(uintptr(unsafe.Pointer(&w[0])), 0, sndAsync|sndNoDefault|sndMemory)
}

// ksSayDie: lúc mình bị người khác giết → nói 1 trong 10 câu
var ksLastDie = -1
var ksDieAt time.Time

func ksSayDie() {
	if time.Since(ksDieAt) < 3*time.Second { // nhiều đòn cùng lúc báo chết → chỉ nói 1 lần
		return
	}
	ksDieAt = time.Now()
	vol := voiceVolNow()
	if vol <= 0 {
		return
	}
	i := rand.Intn(10)
	if i == ksLastDie {
		i = (i + 1) % 10
	}
	ksLastDie = i
	b, err := ksSnd.ReadFile("ksnd/d" + string(rune('0'+i)) + ".wav")
	if err != nil || len(b) < 44 {
		return
	}
	const sndAsync, sndNoDefault, sndMemory = 0x0001, 0x0002, 0x0004
	w := wavScale(b, vol)
	ksPlaying = w
	procPlaySound.Call(uintptr(unsafe.Pointer(&w[0])), 0, sndAsync|sndNoDefault|sndMemory)
	logf("bị hạ sát: nói câu %d", i)
}

//go:embed footmask.png
var ksFootPNG []byte

var (
	ksWnd   uintptr
	ksMu    sync.Mutex
	ksAt    time.Time // lúc hạ sát gần nhất
	ksFoot  *hsMaskT
	ksPic   []byte // ảnh đã vẽ sẵn (BGRA premultiplied) theo cỡ ksD
	ksD     int32
	ksShown bool
)

func ksInit() {
	exs := uintptr(WS_EX_TOPMOST | WS_EX_TOOLWINDOW | WS_EX_LAYERED | WS_EX_NOACTIVATE | WS_EX_TRANSPARENT)
	ksWnd, _, _ = pCreateWindowExW.Call(exs, uintptr(unsafe.Pointer(u16("VNUTPopup"))), uintptr(unsafe.Pointer(u16("VNUT Kill"))),
		WS_POPUP, 0, 0, 10, 10, 0, 0, hInst, 0)
	ksFoot = hsLoadMask(ksFootPNG)
	go ksLoop()
}

// ksKill: gọi khi trạm báo mình vừa hạ sát
func ksKill() {
	ksMu.Lock()
	ksAt = time.Now()
	ksMu.Unlock()
	ksSay()
	logf("hạ sát: hiện khung giữa màn hình")
}

func ksLoop() {
	for {
		ksMu.Lock()
		at := ksAt
		ksMu.Unlock()
		el := time.Since(at)
		const hold, fade = 1800 * time.Millisecond, 450 * time.Millisecond
		g, inGame := gameForeground()
		if at.IsZero() || el > hold+fade || !inGame || ksWnd == 0 {
			if ksShown {
				pShowWindow.Call(ksWnd, SW_HIDE)
				ksShown = false
			}
			time.Sleep(30 * time.Millisecond)
			continue
		}
		area, ok := windowRect(g)
		if !ok {
			time.Sleep(30 * time.Millisecond)
			continue
		}
		k := float64(area.Bottom-area.Top) / 1440
		D := int32(260*k + 0.5)
		if D != ksD || ksPic == nil {
			ksPic, ksD = ksRender(D, k), D
		}
		// hiện nhanh (0,12 s) → giữ → mờ dần
		a := 1.0
		if el < 120*time.Millisecond {
			a = float64(el) / float64(120*time.Millisecond)
		} else if el > hold {
			a = 1 - float64(el-hold)/float64(fade)
		}
		a = math.Max(0, math.Min(1, a))
		x0 := area.Left + (area.Right-area.Left-D)/2
		y0 := area.Top + int32(float64(area.Bottom-area.Top)*0.40) - D/2
		ksBlit(x0, y0, D, byte(a*255+0.5))
		if !ksShown {
			pShowWindow.Call(ksWnd, 8) // SW_SHOWNA
			ksShown = true
		}
		time.Sleep(16 * time.Millisecond)
	}
}

func ksBlit(x0, y0, D int32, alpha byte) {
	d := newDIB(D, D)
	if d == nil {
		return
	}
	defer d.free()
	copy(d.pix, ksPic)
	pt, sz, src := ulwPoint{x0, y0}, ulwSize{D, D}, ulwPoint{0, 0}
	blend := uint32(0x01000000) | uint32(alpha)<<16
	pUpdateLayeredWindow.Call(ksWnd, 0, uintptr(unsafe.Pointer(&pt)), uintptr(unsafe.Pointer(&sz)), d.dc,
		uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), 2)
	setPos(ksWnd, HWND_TOPMOST, x0, y0, D, D, SWP_NOACTIVATE|SWP_SHOWWINDOW)
}

// ksRender: vẽ sẵn 1 lần cho mỗi cỡ màn hình
func ksRender(D int32, k float64) []byte {
	w, h := int(D), int(D)
	pix := make([]byte, w*h*4)
	glow := make([]byte, w*h*4)
	cx, cy := float64(D)/2, float64(D)/2
	ri := 72.7 * k         // lục giác chính (bán kính trong)
	ro := ri * 1.19        // viền mảnh bên ngoài
	bw := math.Max(2, 4*k) // độ dày viền chính
	tw := math.Max(1, 1.6*k)
	fh := 96 * k // chiều cao dấu chân
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			px, py := float64(x)+0.5-cx, float64(y)+0.5-cy
			o := (y*w + x) * 4
			dh := vhHex(px, py, ri)
			if dh < 2 {
				hsOver(pix, o, 60, 8, 10, vhCov(dh)*0.84)
				bd := vhCov(math.Abs(dh+bw/2) - bw/2)
				hsOver(pix, o, 235, 45, 55, bd)
				if bd > 0 {
					if v := byte(bd * 255); v > glow[o] {
						glow[o] = v
					}
				}
			}
			if t := vhCov(math.Abs(vhHex(px, py, ro)) - tw/2); t > 0 {
				hsOver(pix, o, 255, 80, 80, t*0.62)
			}
			if ksFoot != nil && dh < 0 {
				if c := ksFoot.at(float64(x)+0.5, float64(y)+0.5, cx, cy+2*k, fh); c > 0 {
					hsOver(pix, o, 255, 110, 110, c)
					if v := byte(c * 200); v > glow[o] {
						glow[o] = v
					}
				}
			}
		}
	}
	rad := int(6*k + 1)
	wtBlur(glow, w, h, rad)
	wtBlur(glow, w, h, rad)
	for i := 0; i < w*h; i++ {
		ga := float64(glow[i*4]) / 255 * 0.6
		if ga < 0.004 {
			continue
		}
		o := i * 4
		a := float64(pix[o+3]) / 255
		pix[o] = byte(math.Min(255, float64(pix[o])+55*ga*(1-a)))
		pix[o+1] = byte(math.Min(255, float64(pix[o+1])+45*ga*(1-a)))
		pix[o+2] = byte(math.Min(255, float64(pix[o+2])+235*ga*(1-a)))
		pix[o+3] = byte(math.Min(255, (a+ga*(1-a))*255+.5))
	}
	return pix
}
