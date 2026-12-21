//go:build windows

package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

/* ---------- Nhận diện game The Isle ---------- */

var gameCache = struct {
	sync.Mutex
	m map[uint32]bool
}{m: map[uint32]bool{}}

func isGameProcess(pid uint32) bool {
	if pid == 0 {
		return false
	}
	gameCache.Lock()
	v, ok := gameCache.m[pid]
	gameCache.Unlock()
	if ok {
		return v
	}
	p := processPath(pid)
	if p == "" {
		return false // không mở được (vd game chạy quyền cao hơn) → không lưu, thử lại sau
	}
	g := strings.Contains(strings.ToLower(filepath.Base(p)), "theisle")
	gameCache.Lock()
	if len(gameCache.m) > 500 {
		gameCache.m = map[uint32]bool{}
	}
	gameCache.m[pid] = g
	gameCache.Unlock()
	return g
}

// gameForeground: cửa sổ đang ở trước có phải game không.
func gameForeground() (uintptr, bool) {
	h := foreground()
	if h == 0 {
		return 0, false
	}
	return h, isGameProcess(windowPID(h))
}

func findGameWindow() uintptr {
	if h, ok := gameForeground(); ok {
		return h
	}
	var found, best uintptr
	var bestArea int32
	enumWindows(func(h uintptr) bool {
		if !isVisible(h) || !isGameProcess(windowPID(h)) {
			return true
		}
		r, _ := windowRect(h)
		if a := r.W() * r.H(); a > bestArea {
			bestArea, best = a, h
		}
		return true
	})
	if best != 0 {
		found = best
	}
	return found
}

/* ---------- Quyền Administrator ---------- */

func tokenElevated(hp uintptr) bool {
	var tok uintptr
	r, _, _ := pOpenProcessToken.Call(hp, 0x0008, uintptr(unsafe.Pointer(&tok))) // TOKEN_QUERY
	if r == 0 {
		return false
	}
	defer pCloseHandle.Call(tok)
	var elev, n uint32
	r, _, _ = pGetTokenInformation.Call(tok, 20, uintptr(unsafe.Pointer(&elev)), 4, uintptr(unsafe.Pointer(&n))) // TokenElevation
	return r != 0 && elev != 0
}

func isAdmin() bool {
	hp, _, _ := pGetCurrentProcess.Call()
	return tokenElevated(hp)
}

// gameElevatedOverUs: game chạy quyền Admin mà app thì không → Windows chặn SendInput.
func gameElevatedOverUs(h uintptr) bool {
	if isAdmin() {
		return false
	}
	pid := windowPID(h)
	hp, _, _ := pOpenProcess.Call(0x1000, 0, uintptr(pid))
	if hp == 0 {
		return true // không mở được tiến trình game → nhiều khả năng game chạy quyền cao hơn
	}
	defer pCloseHandle.Call(hp)
	return tokenElevated(hp)
}

func quoteArg(s string) string {
	if s == "" || strings.ContainsAny(s, " \t\"") {
		return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
	}
	return s
}

// ensureAdmin: mở lại app bằng quyền Administrator (giống bản cũ).
func ensureAdmin() {
	if isAdmin() || os.Getenv("VNUT_NO_ADMIN") == "1" {
		return
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	var args []string
	for _, a := range os.Args[1:] {
		args = append(args, quoteArg(a))
	}
	dir := filepath.Dir(exe)
	r, _, _ := pShellExecuteW.Call(0, uintptr(unsafe.Pointer(u16("runas"))), uintptr(unsafe.Pointer(u16(exe))),
		uintptr(unsafe.Pointer(u16(strings.Join(args, " ")))), uintptr(unsafe.Pointer(u16(dir))), SW_SHOWNORMAL)
	if r > 32 {
		os.Exit(0)
	}
	fatal("Overlay Vietnam Ultra cần chạy bằng quyền Administrator.\n\nHãy mở lại app và bấm \"Có\" (Yes) khi Windows hỏi,\nhoặc chuột phải vào app → Run as administrator.")
}

/* ---------- Bấm phím trong game ---------- */

type keyInput struct {
	Type  uint32
	_     uint32
	VK    uint16
	Scan  uint16
	Flags uint32
	Time  uint32
	_     uint32
	Extra uintptr
	_     [8]byte
}

func sendKeyVK(vk uint16, up bool) bool {
	in := keyInput{Type: 1, VK: vk}
	if up {
		in.Flags = 2 // KEYEVENTF_KEYUP
	}
	n, _, _ := pSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
	return n == 1
}

// sendKeyScan bấm bằng mã quét (game DirectInput/Raw Input cần mã quét).
func sendKeyScan(vk uint16, up bool) bool {
	sc, _, _ := pMapVirtualKeyW.Call(uintptr(vk), 0)                 // MAPVK_VK_TO_VSC
	in := keyInput{Type: 1, VK: vk, Scan: uint16(sc), Flags: 0x0008} // KEYEVENTF_SCANCODE
	if up {
		in.Flags |= 2
	}
	n, _, _ := pSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
	return n == 1
}

var keyHoldMu sync.Mutex

// gameKeyHold: đưa game lên trước, bấm-nhả phím, đợi tapMs, rồi giữ phím holdMs.
func gameKeyHold(key string, tapMs, holdMs int) error {
	keyHoldMu.Lock()
	defer keyHoldMu.Unlock()
	if key == "" {
		key = "H"
	}
	vk := uint16(strings.ToUpper(key)[0])
	if tapMs < 100 {
		tapMs = 100
	}
	if tapMs > 5000 {
		tapMs = 5000
	}
	if holdMs < 100 {
		holdMs = 100
	}
	if holdMs > 6000 {
		holdMs = 6000
	}
	g := findGameWindow()
	if g == 0 {
		logf("key_hold: không thấy cửa sổ game")
		return errors.New("không thấy cửa sổ game The Isle (game chưa mở?)")
	}
	if gameElevatedOverUs(g) {
		logf("key_hold: game chạy quyền Admin")
		return errors.New("game đang chạy bằng quyền Administrator nên Windows chặn app bấm phím — hãy chuột phải app → Run as administrator")
	}
	hideAppForKeys()
	time.Sleep(400 * time.Millisecond)
	if !forceForeground(g) {
		time.Sleep(250 * time.Millisecond)
		if !forceForeground(g) {
			logf("key_hold: không đưa được game lên trước")
			return errors.New("Windows không cho đưa cửa sổ game lên trước")
		}
	}
	time.Sleep(250 * time.Millisecond)
	// bấm nhả 1 lần (nằm xuống)
	if !sendKeyScan(vk, false) {
		return errors.New("Windows chặn lệnh bấm phím (SendInput bị từ chối)")
	}
	time.Sleep(120 * time.Millisecond)
	sendKeyScan(vk, true)
	logf("key_hold: bấm nhả phím %d, đợi %d ms rồi giữ", vk, tapMs)
	time.Sleep(time.Duration(tapMs) * time.Millisecond)
	if foreground() != g {
		forceForeground(g)
		time.Sleep(150 * time.Millisecond)
	}
	if !sendKeyScan(vk, false) {
		return errors.New("Windows chặn lệnh bấm phím (SendInput bị từ chối)")
	}
	end := time.Now().Add(time.Duration(holdMs) * time.Millisecond)
	moved := false
	for time.Now().Before(end) {
		time.Sleep(60 * time.Millisecond)
		if foreground() != g {
			moved = true
		}
	}
	sendKeyScan(vk, true)
	if moved {
		return errors.New("cửa sổ game bị chuyển đi trong lúc đang bấm phím")
	}
	logf("key_hold: đã giữ phím %d trong %d ms", vk, holdMs)
	return nil
}

var _ = syscall.EINVAL

// isCaptureTool: công cụ chụp/quay màn hình đang ở trước (Snipping Tool, Win+Shift+S, Game Bar, ShareX...)
// → app giữ nguyên giao diện để chụp được.
var captureNames = map[string]bool{
	"screenclippinghost.exe": true, "snippingtool.exe": true, "screensketch.exe": true, "sharex.exe": true,
	"lightshot.exe": true, "greenshot.exe": true, "snagit32.exe": true, "snagiteditor.exe": true,
	"gamebar.exe": true, "gamebarft.exe": true, "gamebarpresencewriter.exe": true, "nvidia share.exe": true,
	"nvidia overlay.exe": true, "obs64.exe": true, "monosnap.exe": true, "picpick.exe": true, "flameshot.exe": true,
	"textinputhost.exe": true, "snipping tool.exe": true, "screenclipping.exe": true, "lightshot64.exe": true, "printscreen.exe": true, "shellexperiencehost.exe": true, "startmenuexperiencehost.exe": true,
}

var capCache = struct {
	sync.Mutex
	m map[uint32]bool
}{m: map[uint32]bool{}}

// 6/12: đang chuyển cửa sổ (giữ Alt / bảng Alt+Tab / Task View đang mở) → các khung của app không được tự đẩy lên
// trên cùng hay đổi thứ tự cửa sổ, nếu không Windows 11 tự huỷ bảng Alt+Tab và trả về cửa sổ cũ.
func switcherBusy() bool {
	if r, _, _ := pAsyncKey.Call(VK_MENU); r&0x8000 != 0 {
		return true
	}
	return isSwitcher(foreground())
}

func isSwitcher(h uintptr) bool {
	if h == 0 {
		return false
	}
	switch className(h) {
	case "XamlExplorerHostIslandWindow", "ForegroundStaging", "MultitaskingViewFrame", "TaskSwitcherWnd", "TaskSwitcherOverlayWnd", "Windows.UI.Core.CoreWindow":
		return true
	}
	return false
}

func isCaptureTool(h uintptr) bool {
	if h == 0 {
		return false
	}
	if c := className(h); c == "Shell_TrayWnd" || c == "Shell_SecondaryTrayWnd" || c == "NotifyIconOverflowWindow" || c == "TopLevelWindowForOverflowXamlIsland" {
		return true
	}
	pid := windowPID(h)
	capCache.Lock()
	v, ok := capCache.m[pid]
	capCache.Unlock()
	if ok {
		return v
	}
	p := processPath(pid)
	v = captureNames[strings.ToLower(filepath.Base(p))]
	if p != "" {
		capCache.Lock()
		if len(capCache.m) > 500 {
			capCache.m = map[uint32]bool{}
		}
		capCache.m[pid] = v
		capCache.Unlock()
	}
	return v
}

// shellOpen mở đường dẫn bằng trình duyệt mặc định của Windows.
func shellOpen(u string) {
	pShellExecuteW.Call(0, uintptr(unsafe.Pointer(u16("open"))), uintptr(unsafe.Pointer(u16(u))), 0, 0, 1)
}

// gameTabPass: đang bấm phím TAB giả cho game → hook bàn phím để phím này đi qua (không bật app).
var gameTabPass atomic.Bool

// 7.9.186: gameTabOpen: bảng TAB của game đang mở do nút BẢNG TAB TRONG GAME → lần bấm TAB thật kế tiếp
// cho đi thẳng vào game để đóng bảng của game, app vẫn ẩn (người chơi ở lại game).
var gameTabOpen atomic.Bool
var gameTabPassUp bool

// gameOpenTab: ẩn app, đưa game lên trước rồi bấm phím TAB cho game → mở bảng Status Report của game
// (bình thường phím TAB bị app giữ lại để bật/tắt app nên game không nhận được).
func gameOpenTab() error {
	keyHoldMu.Lock()
	defer keyHoldMu.Unlock()
	g := findGameWindow()
	if g == 0 {
		logf("game_tab: không thấy cửa sổ game")
		return errors.New("không thấy cửa sổ game The Isle (game chưa mở?)")
	}
	if gameElevatedOverUs(g) {
		logf("game_tab: game chạy quyền Admin")
		return errors.New("game đang chạy bằng quyền Administrator nên Windows chặn app bấm phím — hãy chuột phải app → Run as administrator")
	}
	for i := 0; i < 4 && tabIsOn(); i++ { // tabToggle bỏ qua lần bấm quá sát nhau (250ms) → thử lại
		tabToggle(false)
		if tabIsOn() {
			time.Sleep(260 * time.Millisecond)
		}
	}
	time.Sleep(300 * time.Millisecond)
	if foreground() != g {
		forceForeground(g)
		time.Sleep(200 * time.Millisecond)
	}
	if foreground() != g {
		logf("game_tab: không đưa được game lên trước")
		return errors.New("Windows không cho đưa cửa sổ game lên trước")
	}
	ref0 := gtThumb() // ảnh game lúc CHƯA mở bảng
	gameTabPass.Store(true)
	ok := sendKeyScan(VK_TAB, false)
	time.Sleep(70 * time.Millisecond)
	sendKeyScan(VK_TAB, true)
	time.Sleep(120 * time.Millisecond)
	gameTabPass.Store(false)
	if !ok {
		return errors.New("Windows chặn lệnh bấm phím (SendInput bị từ chối)")
	}
	// TAB thật kế tiếp đi vào game để đóng bảng của game (app vẫn ẩn → đóng hết).
	// 6/12: người chơi bấm chuột trong game (nút Back của bảng) → coi như bảng game đã đóng, TAB kế tiếp mở app.
	gameTabOpen.Store(true)
	gtOpenedAt.Store(time.Now().UnixNano())
	go func() { // ảnh game lúc bảng ĐANG mở (chờ bảng hiện hẳn)
		time.Sleep(650 * time.Millisecond)
		ref1 := gtThumb()
		gtRefMu.Lock()
		gtRef0, gtRef1 = ref0, ref1
		gtRefMu.Unlock()
		logf("game_tab: ảnh mẫu chưa mở/đang mở lệch %.1f", gtDist(ref0, ref1))
	}()
	logf("game_tab: đã bấm TAB cho game (mở bảng trạng thái của game)")
	return nil
}

// gameCloseTab: đóng bảng TAB của game bằng cách đưa game lên trước rồi tự bấm TAB cho game (app vẫn ẩn).
func gameCloseTab() {
	keyHoldMu.Lock()
	defer keyHoldMu.Unlock()
	g := findGameWindow()
	if g == 0 {
		return
	}
	if foreground() != g {
		forceForeground(g)
		time.Sleep(150 * time.Millisecond)
	}
	for tabDown { // chờ người chơi nhả phím TAB thật (tối đa ~1 giây)
		if time.Since(tabLastEv) > time.Second {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	gameTabPass.Store(true)
	sendKeyScan(VK_TAB, false)
	time.Sleep(70 * time.Millisecond)
	sendKeyScan(VK_TAB, true)
	time.Sleep(120 * time.Millisecond)
	gameTabPass.Store(false)
	logf("game_tab: game chưa ở trước → app tự bấm TAB đóng bảng của game, app vẫn ẩn")
}
