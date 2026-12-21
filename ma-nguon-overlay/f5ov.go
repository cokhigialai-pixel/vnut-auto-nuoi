//go:build windows

package main

// 6/12: bảng F5 "VIET NAM ULTRA · Evrima Live" (lớp phủ của web, mở bằng phím F5 trong game) đang hiện mà người chơi
// bấm TAB mở app → tự ẩn bảng F5 (bấm F5 giúp người chơi; bảng vẫn còn thì ẩn cửa sổ của nó).

import (
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
)

const VK_F5 = 0x74

var f5LogN atomic.Int32

// 7/12: trình duyệt / app chat của người chơi KHÔNG BAO GIỜ là bảng F5 — trước đây tab Chrome có chữ
// "Viet Nam Ultra" / "Evrima" (web server, Discord web...) bị nhận nhầm → bấm TAB là cửa sổ Chrome bị ẩn mất.
var f5NeverExe = []string{"chrome.exe", "msedge.exe", "firefox.exe", "brave.exe", "opera.exe", "opera_gx.exe", "vivaldi.exe",
	"coccoc.exe", "browser.exe", "iexplore.exe", "discord.exe", "discordptb.exe", "discordcanary.exe", "zalo.exe", "explorer.exe", "steam.exe", "steamwebhelper.exe"}

func f5Browser(exe string) bool {
	e := strings.ToLower(exe)
	for _, x := range f5NeverExe {
		if e == x {
			return true
		}
	}
	return false
}

func f5Match(title, exe string) bool {
	t := strings.ToLower(title)
	e := strings.ToLower(exe)
	if e == "" || f5Browser(e) || strings.HasPrefix(e, "vnut") {
		return false
	}
	return strings.Contains(t, "evrima") || strings.Contains(t, "viet nam ultra") || strings.Contains(t, "vietnam ultra") ||
		strings.Contains(e, "evrima") || strings.Contains(e, "synstack")
}

// f5Find: cửa sổ bảng F5 đang hiện (không phải app VNUT, không phải game)
func f5Find(logAll bool) uintptr {
	me := uint32(os.Getpid())
	g := findGameWindow()
	gp := uint32(0)
	if g != 0 {
		gp = windowPID(g)
	}
	mon := tabMonitor(findAppWindow())
	found := uintptr(0)
	n := 0
	enumWindows(func(h uintptr) bool {
		if !isVisible(h) || isIconic(h) {
			return true
		}
		pid := windowPID(h)
		if pid == me || pid == gp {
			return true
		}
		r, ok := windowRect(h)
		if !ok || r.W() < 200 || r.H() < 120 {
			return true
		}
		// phải nằm trên màn hình đang chơi game
		if r.Right <= mon.Left || r.Left >= mon.Right || r.Bottom <= mon.Top || r.Top >= mon.Bottom {
			return true
		}
		title := windowText(h)
		exe := filepath.Base(processPath(pid))
		if f5Match(title, exe) {
			found = h
			if !logAll {
				return false
			}
		}
		if logAll && n < 10 {
			ex, _, _ := pGetWindowLongPtrW.Call(h, ^uintptr(19))
			if ex&WS_EX_TOPMOST != 0 || ex&0x80000 != 0 { // chỉ ghi cửa sổ nổi trên cùng / trong suốt (kiểu lớp phủ)
				n++
				logf("f5: cửa sổ nổi: %q · %s · %s · %dx%d", title, className(h), exe, r.W(), r.H())
			}
		}
		return true
	})
	return found
}

// f5HideOnTab: gọi ngay trước khi app hiện (TAB)
func f5HideOnTab() {
	logAll := f5LogN.Add(1) <= 2 // 2 lần đầu mỗi phiên: ghi các cửa sổ lớp phủ để dò bảng F5
	h := f5Find(logAll)
	if h == 0 {
		return
	}
	title := windowText(h)
	gameTabPass.Store(true)
	sendKeyScan(VK_F5, false)
	time.Sleep(60 * time.Millisecond)
	sendKeyScan(VK_F5, true)
	gameTabPass.Store(false)
	go func() {
		time.Sleep(400 * time.Millisecond)
		if isVisible(h) && !isIconic(h) {
			pShowWindow.Call(h, 0) // SW_HIDE
			logf("f5: bấm F5 chưa ẩn được %q → ẩn cửa sổ", title)
			return
		}
		logf("f5: đã ẩn bảng F5 %q khi mở app", title)
	}()
}

// f5RestoreHidden: bản cũ (≤ 7.9.222) có thể đã ẩn nhầm cửa sổ trình duyệt của người chơi khi bấm TAB
// → mở app lên thì hiện lại các cửa sổ trình duyệt bị ẩn có tiêu đề kiểu "... Viet Nam Ultra ... - Google Chrome".
func f5RestoreHidden() {
	n := 0
	enumWindows(func(h uintptr) bool {
		if isVisible(h) {
			return true
		}
		c := className(h)
		if c != "Chrome_WidgetWin_1" && c != "MozillaWindowClass" {
			return true
		}
		t := windowText(h)
		lt := strings.ToLower(t)
		if !(strings.Contains(lt, "evrima") || strings.Contains(lt, "viet nam ultra") || strings.Contains(lt, "vietnam ultra")) {
			return true
		}
		if !(strings.HasSuffix(t, "Google Chrome") || strings.HasSuffix(t, "Microsoft Edge") || strings.HasSuffix(t, "Mozilla Firefox") || strings.HasSuffix(t, "Brave") || strings.HasSuffix(t, "Cốc Cốc") || strings.HasSuffix(t, "Opera")) {
			return true
		}
		if !f5Browser(filepath.Base(processPath(windowPID(h)))) {
			return true
		}
		r, ok := windowRect(h)
		if !ok || r.W() < 200 || r.H() < 120 {
			return true
		}
		pShowWindow.Call(h, SW_SHOWNA)
		n++
		logf("f5: hiện lại cửa sổ trình duyệt bị bản cũ ẩn nhầm: %q", t)
		return true
	})
	_ = n
}
