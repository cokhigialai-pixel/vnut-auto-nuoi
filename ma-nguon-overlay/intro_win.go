package main

// z250 (15/12 04:16, chủ server): bảng giới thiệu TỰ ĐỘNG TRÙNG SINH hiện giữa màn hình game (mẫu D), kèm giọng Trợ lý AI.
// Ngày 15/12/2026: ai mở app cũng thấy 1 lần. Từ 16/12: chỉ máy mới cài app lần đầu mới thấy (1 lần).

import (
	"bytes"
	_ "embed"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"
)

//go:embed intro_rb.png
var introPNG []byte

const introSec = 25

var intro struct {
	want  atomic.Bool
	since time.Time // điều kiện hiện đã đủ từ lúc nào (chờ ổn định vài giây rồi mới hiện)
	src   *image.NRGBA
	bad   bool
	w, h  int32
	pix   []byte // BGRA đã nhân alpha, cỡ w×h
}

func introMark() string    { return filepath.Join(baseDir, "intro-trung-sinh.txt") }
func introPending() string { return filepath.Join(baseDir, "intro-trung-sinh-cho.txt") }

func introExists(p string) bool { _, err := os.Stat(p); return err == nil }

// introInit: gọi lúc khởi động, TRƯỚC khi đổi tên nhật ký. fresh = máy chưa từng chạy app (không có nhật ký nào).
func introInit(fresh bool) {
	defer func() { recover() }()
	if baseDir == "" || introExists(introMark()) {
		return
	}
	day := time.Now().In(time.FixedZone("ICT", 7*3600)).Format("2006-01-02")
	switch {
	case day == "2026-12-15", introExists(introPending()):
		intro.want.Store(true)
	case fresh && day > "2026-12-15":
		_ = os.WriteFile(introPending(), []byte(day), 0o644) // máy mới cài: giữ tới khi hiện được
		intro.want.Store(true)
	default: // máy cũ, đã qua ngày 15/12 → không hiện nữa
		_ = os.WriteFile(introMark(), []byte("bo qua "+day), 0o644)
	}
}

// introTick: chạy trên luồng giao diện mỗi nhịp. Đang ở trong server, không mở TAB, không có thông báo khác → hiện 1 lần.
func introTick() {
	if !intro.want.Load() {
		return
	}
	_, inGame := gameForeground()
	ok := inGame && !overlayMode() && !tabIsOn() && isRevealed() && !srvLocked() && srvInWorld() && !lifeDead() && len(kpActive) == 0 && !popupActive()
	if !ok {
		intro.since = time.Time{}
		return
	}
	if intro.since.IsZero() {
		intro.since = time.Now()
		return
	}
	if time.Since(intro.since) < 8*time.Second {
		return
	}
	intro.want.Store(false)
	_ = os.WriteFile(introMark(), []byte(time.Now().Format(time.RFC3339)), 0o644)
	_ = os.Remove(introPending())
	popupShow(hostMsg{Cmd: "popup", Kind: "intro", Title: "TỰ ĐỘNG TRÙNG SINH", Line: "Tính năng đầu tiên trên thế giới cho game The Isle · chỉ có tại Viet Nam Ultra · nhấn TAB → Tự động nuôi", Sec: introSec})
	go voiceSayExact("Viet Nam Ultra giới thiệu tính năng đầu tiên trên thế giới dành cho game The Isle: Tự động trùng sinh. App tự nuôi, tự trùng sinh từ F0 tới F3, tự cất kho con đủ 16 đột biến, rồi báo về điện thoại cho bạn. Nhấn TAB, vào Tự động nuôi để bật nhé!")
	logf("giới thiệu Tự động trùng sinh: đã hiện bảng giữa màn hình game")
}

func introIsPop() bool {
	pop.Lock()
	defer pop.Unlock()
	return pop.m.Kind == "intro"
}

// introSize: cỡ bảng theo màn hình game (rộng tối đa 1080 điểm ảnh ở 100% DPI, không quá 92% bề ngang).
func introSize(areaW int32, k float64) (int32, int32) {
	w := int32(1080 * k)
	if lim := areaW * 92 / 100; w > lim {
		w = lim
	}
	if w < 320 {
		w = 320
	}
	return w, w * 434 / 1080
}

// introBlit: vẽ hình bảng giới thiệu vào cửa sổ thông báo. false = không vẽ được (dùng khung thông báo thường).
func introBlit(hwnd uintptr, x, y, w, h int32) (ok bool) {
	defer func() {
		if r := recover(); r != nil {
			intro.bad, ok = true, false
			logf("giới thiệu Tự động trùng sinh: lỗi khi vẽ: %v — dùng khung thông báo thường", r)
		}
	}()
	if intro.bad || w <= 0 || h <= 0 {
		return false
	}
	if intro.src == nil {
		im, err := png.Decode(bytes.NewReader(introPNG))
		if err != nil {
			intro.bad = true
			return false
		}
		n := image.NewNRGBA(im.Bounds())
		draw.Draw(n, n.Bounds(), im, im.Bounds().Min, draw.Src)
		intro.src = n
	}
	if intro.pix == nil || intro.w != w || intro.h != h {
		s := intro.src
		sw, sh := s.Bounds().Dx(), s.Bounds().Dy()
		pix := make([]byte, int(w)*int(h)*4)
		for j := 0; j < int(h); j++ {
			fy := (float64(j)+0.5)*float64(sh)/float64(h) - 0.5
			if fy < 0 {
				fy = 0
			}
			y0 := int(fy)
			y1 := y0 + 1
			if y1 >= sh {
				y1 = sh - 1
			}
			ty := fy - float64(y0)
			for i := 0; i < int(w); i++ {
				fx := (float64(i)+0.5)*float64(sw)/float64(w) - 0.5
				if fx < 0 {
					fx = 0
				}
				x0 := int(fx)
				x1 := x0 + 1
				if x1 >= sw {
					x1 = sw - 1
				}
				tx := fx - float64(x0)
				a, b := s.PixOffset(x0, y0), s.PixOffset(x1, y0)
				c, d := s.PixOffset(x0, y1), s.PixOffset(x1, y1)
				var ch [4]float64 // R G B A
				for q := 0; q < 4; q++ {
					top := float64(s.Pix[a+q])*(1-tx) + float64(s.Pix[b+q])*tx
					bot := float64(s.Pix[c+q])*(1-tx) + float64(s.Pix[d+q])*tx
					ch[q] = top*(1-ty) + bot*ty
				}
				al := ch[3] / 255
				o := (j*int(w) + i) * 4
				pix[o], pix[o+1], pix[o+2], pix[o+3] = byte(ch[2]*al+0.5), byte(ch[1]*al+0.5), byte(ch[0]*al+0.5), byte(ch[3]+0.5)
			}
		}
		intro.pix, intro.w, intro.h = pix, w, h
	}
	out := hudBuf(w, h)
	if out == nil || len(out.pix) < len(intro.pix) {
		return false
	}
	copy(out.pix, intro.pix)
	jpBlit(hwnd, out, x, y, w, h)
	return true
}
