package main

// z79 (12/12): THEO DÕI VÒNG ĐỜI APP — để app bị mở lại (cập nhật / người chơi bấm mở đè / lỗi tắt đột ngột) thì
// Tự động nuôi đang bật vẫn bật tiếp, và lần sau có người báo "app tự tắt" thì nhật ký nói rõ vì sao.
//  • exit.txt  : "dấu thoát" — app ghi lý do mỗi lần TỰ thoát có chủ đích (cập nhật, app mới mở đè, người chơi bấm Thoát…).
//                Lần mở sau đọc rồi xoá. Không có dấu = tắt máy / bị tắt ngang / lỗi.
//  • alive.txt : nhịp sống 20 giây/lần → lần mở sau biết lần chạy trước còn sống cách đây bao lâu.
//  • crash.txt : lỗi làm app tắt đột ngột (panic / lỗi bộ nhớ trong lệnh gọi Windows) — Go tự ghi vào đây trước khi chết;
//                lần mở sau chép sang crash-truoc.txt + ghi tóm tắt vào log.txt.
//  • Trang app nhận __VNUT_PREV_AGO__ (giây) + __VNUT_PREV_EXIT__ (xem flagJS) → quyết định có bật lại Tự động nuôi không.

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

var (
	prevAliveAgo int64  = -1 // lần chạy trước còn sống cách đây bao nhiêu giây (-1: không rõ / lần đầu mở trên máy này)
	prevExitWhy  string      // dấu thoát của lần chạy trước ("" = không có)
	exitNoted    atomic.Bool
)

func aliveFile() string { return filepath.Join(dataDir, "alive.txt") }
func exitFile() string  { return filepath.Join(dataDir, "exit.txt") }
func crashFile() string { return filepath.Join(dataDir, "crash.txt") }

// runStatePre: gọi TRƯỚC khi đổi tên log.txt → log-truoc.txt (giờ ghi cuối của nhật ký cũ = lần cuối bản cũ còn sống,
// dùng cho các bản trước z79 chưa có alive.txt).
func runStatePre() {
	now := time.Now()
	var last time.Time
	for _, f := range []string{aliveFile(), filepath.Join(dataDir, "log.txt")} {
		if st, err := os.Stat(f); err == nil && st.ModTime().After(last) {
			last = st.ModTime()
		}
	}
	if !last.IsZero() {
		prevAliveAgo = int64(now.Sub(last) / time.Second)
		if prevAliveAgo < 0 {
			prevAliveAgo = 0
		}
	}
	if b, err := os.ReadFile(exitFile()); err == nil {
		prevExitWhy = strings.SplitN(strings.TrimSpace(string(b)), "|", 2)[0]
		if len(prevExitWhy) > 60 {
			prevExitWhy = prevExitWhy[:60]
		}
		_ = os.Remove(exitFile())
	}
}

// runStatePost: gọi SAU khi đã mở log.txt mới.
func runStatePost() {
	why := prevExitWhy
	if why == "" {
		why = "không có dấu thoát (tắt máy / bị tắt ngang / lỗi)"
	}
	if prevAliveAgo >= 0 {
		logf("lần chạy trước: còn sống cách đây %s · tắt vì: %s", (time.Duration(prevAliveAgo) * time.Second).String(), why)
	} else {
		logf("lần chạy trước: không rõ (lần đầu mở app trên máy này)")
	}
	if b, err := os.ReadFile(crashFile()); err == nil && len(bytes.TrimSpace(b)) > 0 {
		_ = os.WriteFile(filepath.Join(dataDir, "crash-truoc.txt"), b, 0o644)
		lines := strings.Split(strings.ReplaceAll(string(b), "\r", ""), "\n")
		logf("LẦN CHẠY TRƯỚC BỊ LỖI TẮT ĐỘT NGỘT — %d dòng, đủ chi tiết trong crash-truoc.txt:", len(lines))
		n := 0
		for _, l := range lines {
			if strings.TrimSpace(l) == "" {
				continue
			}
			if n++; n > 45 {
				break
			}
			if len(l) > 300 {
				l = l[:300]
			}
			logf("  lỗi| %s", l)
		}
	}
	debug.SetTraceback("all") // ghi đủ mọi luồng việc lúc lỗi (mặc định chỉ ghi luồng bị lỗi)
	if f, err := os.OpenFile(crashFile(), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644); err == nil {
		if err := debug.SetCrashOutput(f, debug.CrashOptions{}); err != nil {
			logf("crash.txt: %v", err)
		}
		_ = f.Close() // SetCrashOutput giữ bản sao riêng của tệp
	}
	go func() {
		for {
			now := time.Now()
			if os.Chtimes(aliveFile(), now, now) != nil {
				_ = os.WriteFile(aliveFile(), []byte(strconv.Itoa(os.Getpid())), 0o644)
			}
			time.Sleep(20 * time.Second)
		}
	}()
}

// exitNote: ghi dấu thoát (chỉ dấu đầu tiên có hiệu lực — vd "cập nhật" rồi mới tới os.Exit).
func exitNote(why string) {
	if !exitNoted.CompareAndSwap(false, true) {
		return
	}
	_ = os.WriteFile(exitFile(), []byte(why+"|"+strconv.FormatInt(time.Now().Unix(), 10)), 0o644)
	now := time.Now()
	_ = os.Chtimes(aliveFile(), now, now)
}

// prevResumable: lần chạy trước vừa mới còn sống (≤ 10 phút) và KHÔNG phải do người chơi tự bấm Thoát app / tự tắt máy
// → nếu lúc đó Tự động nuôi đang bật thì lần này bật lại.
func prevResumable() bool {
	return prevAliveAgo >= 0 && prevAliveAgo <= 600 && prevExitWhy != "quit" && !strings.HasPrefix(prevExitWhy, "Windows")
}

/* ---------- Tự mở lại app (trình duyệt nền của app chết hẳn → không cứu được trong tiến trình này) ---------- */

func selfRestartFile() string { return filepath.Join(dataDir, "selfrestart.txt") }

// selfRestartOK: chặn vòng lặp mở lại — tối đa 3 lần / 10 phút.
func selfRestartOK() bool {
	now := time.Now().Unix()
	var keep []string
	if b, err := os.ReadFile(selfRestartFile()); err == nil {
		for _, f := range strings.Fields(string(b)) {
			if t, err := strconv.ParseInt(f, 10, 64); err == nil && now-t < 600 && now-t >= 0 {
				keep = append(keep, f)
			}
		}
	}
	if len(keep) >= 3 {
		return false
	}
	keep = append(keep, strconv.FormatInt(now, 10))
	_ = os.WriteFile(selfRestartFile(), []byte(strings.Join(keep, " ")), 0o644)
	return true
}

var selfRestarting atomic.Bool

// selfRestart: mở lại chính app (giữ nguyên tham số, thêm cờ extra) rồi thoát. Trả false nếu không mở lại (đã quá số lần).
func selfRestart(why string, extra ...string) bool {
	if !selfRestarting.CompareAndSwap(false, true) {
		return true
	}
	if !selfRestartOK() {
		logf("mở lại app (%s): đã mở lại 3 lần trong 10 phút → thôi, để yên", why)
		selfRestarting.Store(false)
		return false
	}
	exe, err := os.Executable()
	if err != nil {
		selfRestarting.Store(false)
		return false
	}
	args := []string{}
	for _, a := range os.Args[1:] {
		if a != "--after-update" && a != "--show-launcher" && a != "--after-crash" {
			args = append(args, a)
		}
	}
	args = append(args, extra...)
	logf("mở lại app (%s): %s %v", why, exe, args)
	exitNote(why)
	saveWindowPos()
	restoreTaskbar()
	trayHide()
	c := exec.Command(exe, args...)
	c.Dir = filepath.Dir(exe)
	if err := c.Start(); err != nil {
		logf("mở lại app lỗi: %v", err)
	}
	os.Exit(0)
	return true
}
