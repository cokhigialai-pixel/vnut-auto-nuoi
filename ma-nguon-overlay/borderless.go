package main

// z288 (16/12, chủ server): BẮT BUỘC GAME Ở CHẾ ĐỘ KHÔNG VIỀN để app hiện đúng vị trí trên màn hình game.
//
// Cách 1 — lúc game đang chạy (bdlWatch): cửa sổ game còn thanh tiêu đề / viền (người chơi để chế độ cửa sổ) → bỏ viền và kéo
//   cửa sổ ra kín màn hình đang chứa nó. Chỉ đổi kiểu + vị trí cửa sổ từ bên ngoài, KHÔNG đụng vào bên trong game.
//   Chỉ làm khi người chơi đã ở trong Viet Nam Ultra. Lúc đang tự vào server thì không đụng (tránh làm lệch bước tự bấm nút);
//   người vào bằng launcher đã được sửa sẵn tệp cài đặt (cách 2) nên game mở lên là không viền.
//   Không làm khi: đang ở server khác (app vốn tự ẩn ở đó), game đang thu nhỏ xuống thanh tác vụ, game chạy quyền cao hơn app.
//   Game tự trả viền lại nhiều lần liên tiếp (4 lần trong 60 giây) → thôi ép 10 phút để khỏi giằng co làm nháy màn hình.
//   Game đang toàn màn hình hoặc không viền sẵn (cửa sổ không có thanh tiêu đề) → không đụng.
// Cách 2 — trước khi launcher mở game và lúc app vừa mở mà game chưa chạy (gusBorderless): GameUserSettings.ini của game đang
//   ghi chế độ cửa sổ (FullscreenMode=2) → sửa thành không viền (=1). Sao lưu bản gốc 1 lần vào thư mục app.

import (
	"os"
	"path/filepath"
	"sync"
	"time"
	"unsafe"
)

const (
	bdlCaption = 0x00C00000 // WS_CAPTION
	bdlThick   = 0x00040000 // WS_THICKFRAME
	bdlMinBox  = 0x00020000
	bdlMaxBox  = 0x00010000
	bdlSysMenu = 0x00080000
	bdlPopup   = 0x80000000
	bdlExEdges = 0x00000001 | 0x00000100 | 0x00000200 | 0x00020000 // DLGMODALFRAME | WINDOWEDGE | CLIENTEDGE | STATICEDGE
)

var (
	pIsZoomed = user32.NewProc("IsZoomed")
	bdl       struct {
		sync.Mutex
		wnd      uintptr     // cửa sổ game đang theo dõi
		seen     time.Time   // lần đầu thấy cửa sổ này
		hits     []time.Time // các lần đã ép gần đây
		offUntil time.Time   // thôi ép tới lúc này
		told     uint32      // tiến trình game đã được báo
		iniTried bool
		warned   bool
	}
)

func gusPath() string { return filepath.Join(filepath.Dir(uiaIniPath()), "GameUserSettings.ini") }

// gusBorderless: sửa GameUserSettings.ini (xem gusFix). Trả về true nếu có đổi.
func gusBorderless() (bool, error) {
	p := gusPath()
	src, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	out, ch := gusFix(src)
	if !ch {
		return false, nil
	}
	if bak := filepath.Join(baseDir, "GameUserSettings.ini.goc"); baseDir != "" {
		if _, e := os.Stat(bak); e != nil {
			_ = os.WriteFile(bak, src, 0o644)
		}
	}
	attr, _, _ := pUiaGetFileAttrs.Call(uintptr(unsafe.Pointer(u16(p))))
	ro := uint32(attr) != 0xFFFFFFFF && attr&1 != 0
	if ro {
		pUiaSetFileAttrs.Call(uintptr(unsafe.Pointer(u16(p))), attr&^1)
	}
	werr := os.WriteFile(p, out, 0o644)
	if ro {
		pUiaSetFileAttrs.Call(uintptr(unsafe.Pointer(u16(p))), attr)
	}
	if werr != nil {
		return false, werr
	}
	return true, nil
}

func gusBorderlessLog(when string) {
	if ch, err := gusBorderless(); err != nil {
		logf("không viền (%s): không sửa được GameUserSettings.ini của game: %v", when, err)
	} else if ch {
		logf("không viền (%s): GameUserSettings.ini đang ghi chế độ cửa sổ → đã đổi thành không viền", when)
	}
}

// bdlGameWnd: cửa sổ chính của game (lớp UnrealWindow, đang hiện, to nhất)
func bdlGameWnd() uintptr {
	var best uintptr
	var area int64
	enumWindows(func(h uintptr) bool {
		if isVisible(h) && className(h) == "UnrealWindow" && isGameProcess(windowPID(h)) {
			if r, ok := windowRect(h); ok {
				if a := int64(r.W()) * int64(r.H()); a > area {
					area, best = a, h
				}
			}
		}
		return true
	})
	return best
}

func bdlStep() {
	h := bdlGameWnd()
	now := time.Now()
	bdl.Lock()
	defer bdl.Unlock()
	if h == 0 {
		bdl.wnd = 0
		if !bdl.iniTried { // app vừa mở, game chưa chạy → sửa sẵn tệp cài đặt cho lần mở game tới
			bdl.iniTried = true
			gusBorderlessLog("lúc mở app")
		}
		return
	}
	bdl.iniTried = true
	if h != bdl.wnd {
		bdl.wnd, bdl.seen, bdl.hits, bdl.offUntil, bdl.warned = h, now, nil, time.Time{}, false
		return
	}
	if now.Sub(bdl.seen) < 6*time.Second || now.Before(bdl.offUntil) || srvLocked() || isIconic(h) {
		return
	}
	if !srvInWorld() {
		return // chưa ở trong Viet Nam Ultra (màn hình chính, đang tự vào server, hoặc định vào server khác) → chưa đụng
	}
	st, _, _ := pGetWindowLongPtrW.Call(h, ^uintptr(15)) // GWL_STYLE (-16)
	if st&bdlCaption != bdlCaption && st&bdlThick == 0 {
		return // toàn màn hình hoặc không viền sẵn
	}
	if gameElevatedOverUs(h) {
		if !bdl.warned {
			bdl.warned = true
			logf("không viền: game chạy quyền cao hơn app → không đổi được kiểu cửa sổ game")
		}
		bdl.offUntil = now.Add(10 * time.Minute)
		return
	}
	keep := bdl.hits[:0]
	for _, t := range bdl.hits {
		if now.Sub(t) < 60*time.Second {
			keep = append(keep, t)
		}
	}
	bdl.hits = keep
	if len(bdl.hits) >= 4 {
		bdl.offUntil, bdl.hits = now.Add(10*time.Minute), nil
		logf("không viền: game tự trả viền lại 4 lần trong 60 giây → thôi ép 10 phút")
		return
	}
	m := monitorOf(h).Monitor
	if m.W() <= 0 || m.H() <= 0 {
		return
	}
	r0, _ := windowRect(h)
	if z, _, _ := pIsZoomed.Call(h); z != 0 {
		pShowWindow.Call(h, 9) // SW_RESTORE: đang phóng to kiểu cửa sổ → về thường rồi mới đổi kiểu
	}
	ns := (st &^ uintptr(bdlCaption|bdlThick|bdlMinBox|bdlMaxBox|bdlSysMenu)) | uintptr(bdlPopup)
	pSetWindowLongPtrW.Call(h, ^uintptr(15), ns)
	if ex, _, _ := pGetWindowLongPtrW.Call(h, ^uintptr(19)); ex&bdlExEdges != 0 { // GWL_EXSTYLE (-20)
		pSetWindowLongPtrW.Call(h, ^uintptr(19), ex&^uintptr(bdlExEdges))
	}
	setPos(h, 0, m.Left, m.Top, m.W(), m.H(), 0x0020|0x0004|0x0200|0x0010) // FRAMECHANGED | NOZORDER | NOOWNERZORDER | NOACTIVATE
	bdl.hits = append(bdl.hits, now)
	time.Sleep(350 * time.Millisecond)
	st2, _, _ := pGetWindowLongPtrW.Call(h, ^uintptr(15))
	r1, _ := windowRect(h)
	ok := st2&bdlCaption != bdlCaption && st2&bdlThick == 0 && r1 == m
	logf("không viền: cửa sổ game %dx%d tại %d,%d (kiểu %#x) → %dx%d tại %d,%d (kiểu %#x) · màn hình %dx%d · %v",
		r0.W(), r0.H(), r0.Left, r0.Top, st, r1.W(), r1.H(), r1.Left, r1.Top, st2, m.W(), m.H(), map[bool]string{true: "được", false: "CHƯA được"}[ok])
	if !ok {
		return
	}
	if pid := windowPID(h); pid != bdl.told {
		bdl.told = pid
		go func() {
			gusBorderlessLog("sau khi ép")
			time.Sleep(1500 * time.Millisecond)
			popupShow(hostMsg{Cmd: "popup", Kind: "info", Title: "ĐÃ CHUYỂN GAME SANG KHÔNG VIỀN", Line: "App cần chế độ không viền để hiện đúng trên màn hình game", Sec: 8})
		}()
	}
}

func bdlWatch() {
	time.Sleep(5 * time.Second)
	for {
		func() {
			defer func() {
				if e := recover(); e != nil {
					logf("không viền: lỗi %v", e)
				}
			}()
			bdlStep()
		}()
		time.Sleep(2 * time.Second)
	}
}
