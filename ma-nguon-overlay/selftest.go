package main

// z71: CHẾ ĐỘ TỰ TEST — thả tệp selftest.txt vào thư mục app (AppData\Local\VNUTAutoNuoi) → app tự mở (như bấm TAB), trang tự bấm
// lần lượt các mục + F4 + hồ sơ (selftest.js), app chụp màn hình từng bước vào thư mục selftest\, cuối cùng tự bấm TAB liên tục
// rồi xem app và bảng TAB của game có khớp nhau không. Mọi số liệu ghi vào nhật ký (log.txt) dòng "selftest: …".
// Dùng để chủ server / người hỗ trợ kiểm tra độ mượt + lỗi hình ảnh mà không cần ai bấm tay (app chạy quyền admin nên công cụ
// điều khiển từ xa thường không bấm được vào app).

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unsafe"
)

var (
	selfSeq  atomic.Int32
	selfBusy atomic.Bool
)

func selfDir() string { return filepath.Join(dataDir, "selftest") }

// selfTestWatch: mỗi 2 giây xem có tệp selftest.txt không (rất nhẹ: chỉ hỏi tệp có tồn tại không)
func selfTestWatch() {
	p := filepath.Join(dataDir, "selftest.txt")
	for {
		time.Sleep(2 * time.Second)
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		_ = os.Remove(p)
		plan := strings.TrimSpace(string(b))
		if plan == "" {
			plan = "all"
		}
		selfTestRun(plan)
	}
}

func selfTestRun(plan string) {
	if !selfBusy.CompareAndSwap(false, true) {
		logf("selftest: đang chạy rồi")
		return
	}
	go func() {
		defer func() { time.Sleep(2 * time.Second); selfBusy.Store(false) }()
		if !isRevealed() || currentSession() == nil {
			logf("selftest: app chưa sẵn sàng (chưa vào server Viet Nam Ultra?) → bỏ")
			return
		}
		_ = os.MkdirAll(selfDir(), 0o755)
		if selfLife(plan) { // z79: tự test vòng đời (life:…) — không chạy bộ bấm các mục
			return
		}
		if old, _ := filepath.Glob(filepath.Join(selfDir(), "*.jpg")); len(old) > 0 {
			for _, f := range old {
				_ = os.Remove(f)
			}
		}
		selfSeq.Store(0)
		logf("selftest: bắt đầu kế hoạch %q", plan)
		if !tabIsOn() {
			logf("selftest: app đang ẩn → mở như bấm TAB")
			tabPress()
			time.Sleep(1500 * time.Millisecond)
		}
		selfShot("mo-app")
		if s := currentSession(); s != nil {
			s.eval("window.__vnutSelfTest&&window.__vnutSelfTest(" + jsStr(plan) + ")")
		}
	}()
}

// selfShot: chụp màn hình chứa app (cả các cửa sổ nổi: HUD, khung kho / skin, hình cô trợ lý) → selftest\NN-ten.jpg (nửa cỡ)
func selfShot(name string) {
	h := findAppWindow()
	if h == 0 {
		h = findGameWindow()
	}
	mon := tabMonitor(h)
	if mon.W() < 100 || mon.H() < 100 {
		return
	}
	w := mon.W() / 2
	hh := mon.H() / 2
	d := newDIB(w, hh)
	if d == nil {
		return
	}
	defer d.free()
	scr, _, _ := pGetDC.Call(0)
	if scr == 0 {
		return
	}
	pSetStretchBltMode.Call(d.dc, 4)                                                                                                                                      // HALFTONE
	r, _, _ := pStretchBlt.Call(d.dc, 0, 0, uintptr(w), uintptr(hh), scr, uintptr(mon.Left), uintptr(mon.Top), uintptr(mon.W()), uintptr(mon.H()), 0x00CC0020|0x40000000) // SRCCOPY|CAPTUREBLT
	pReleaseDC.Call(0, scr)
	if r == 0 {
		logf("selftest: chụp %s lỗi", name)
		return
	}
	img := image.NewRGBA(image.Rect(0, 0, int(w), int(hh)))
	for i := 0; i+3 < len(d.pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = d.pix[i+2], d.pix[i+1], d.pix[i], 255
	}
	var buf bytes.Buffer
	if jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}) != nil {
		return
	}
	n := selfSeq.Add(1)
	safe := strings.Map(func(c rune) rune {
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '.' {
			return c
		}
		return '-'
	}, strings.ToLower(name))
	f := filepath.Join(selfDir(), strconv.Itoa(int(n) + 100)[1:]+"-"+safe+".jpg")
	_ = os.MkdirAll(selfDir(), 0o755)
	if os.WriteFile(f, buf.Bytes(), 0o644) == nil {
		logf("selftest: chụp %s · %s", filepath.Base(f), selfZ())
	}
}

var pDwmGetWindowAttribute = dwmapi.NewProc("DwmGetWindowAttribute")

// selfZ: z76 — thứ tự lớp cửa sổ lúc chụp (app có nằm trên game không, có bị DWM che không) → biết ảnh chụp thiếu app là do
// cách chụp (app vẽ thẳng lên màn hình, không qua bộ ghép hình) hay app thật sự bị khuất
func selfZ() string {
	app, game := findAppWindow(), findGameWindow()
	fg, _, _ := pGetForegroundWindow.Call()
	idx := map[uintptr]int{}
	i := 0
	enumWindows(func(w uintptr) bool {
		if isVisible(w) {
			i++
			if w == app || w == game || w == fg || (skWnd != 0 && w == skWnd) || (sk2Wnd != 0 && w == sk2Wnd) {
				idx[w] = i
			}
		}
		return true
	})
	desc := func(name string, w uintptr) string {
		if w == 0 {
			return name + "=không có"
		}
		ex, _, _ := pGetWindowLongPtrW.Call(w, ^uintptr(19))
		var cl int32
		pDwmGetWindowAttribute.Call(w, 14, uintptr(unsafe.Pointer(&cl)), 4) // DWMWA_CLOAKED
		r, _ := windowRect(w)
		return fmt.Sprintf("%s#%d(nổi=%v,hiện=%v,che=%d,%dx%d@%d,%d)", name, idx[w], ex&WS_EX_TOPMOST != 0, isVisible(w), cl, r.W(), r.H(), r.Left, r.Top)
	}
	bad := ""
	if app != 0 && game != 0 && tabOnA.Load() && idx[app] > idx[game] && idx[game] > 0 { // z78: app đang mở mà nằm sau game = người chơi không thấy app
		bad = " · LỖI: APP NẰM DƯỚI GAME (người chơi không thấy app)"
	}
	return desc("app", app) + " " + desc("game", game) + " trước#" + strconv.Itoa(idx[fg]) + bad
}

// selfTab: bấm TAB liên tục như người chơi (n lần, cách ms) rồi xem app và bảng TAB của game có khớp nhau không
func selfTab(arg string) {
	p := strings.SplitN(arg, "|", 2)
	n, _ := strconv.Atoi(p[0])
	ms := 170
	if len(p) > 1 {
		if v, err := strconv.Atoi(p[1]); err == nil && v >= 60 && v <= 2000 {
			ms = v
		}
	}
	if n <= 0 || n > 20 {
		n = 7
	}
	go func() {
		logf("selftest: bấm TAB %d lần, cách %dms", n, ms)
		t0 := time.Now()
		for i := 0; i < n; i++ {
			go tabPress()
			time.Sleep(time.Duration(ms) * time.Millisecond)
		}
		// chờ các lần bấm xếp hàng làm xong
		for i := 0; i < 60 && tabBusy.Load(); i++ {
			time.Sleep(100 * time.Millisecond)
		}
		time.Sleep(900 * time.Millisecond)
		idx, ok := gtActive()
		app := tabIsOn()
		panel := ok && idx >= 0
		logf("selftest: TAB xong sau %s · app %s · bảng game %s · %s", time.Since(t0).Round(time.Millisecond),
			map[bool]string{true: "đang mở", false: "đã đóng"}[app],
			map[bool]string{true: "đang mở", false: "đã đóng"}[panel]+map[bool]string{true: "", false: " (không đọc được)"}[ok],
			map[bool]string{true: "KHỚP", false: "LỆCH"}[!ok || app == panel])
		selfShot("tab-xong")
		logf("selftest: KẾT THÚC")
	}()
}
