package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"
)

/* ---------- z75: MỤC NGOẠI HÌNH CÓ CỬA SỔ RIÊNG (khung thứ 2, tải sẵn) ----------
 * Trước đây kho và ngoại hình dùng chung 1 khung IslePilot: mỗi lần đổi KHO ↔ NGOẠI HÌNH khung phải chuyển trang (trong app,
 * WebView2 tải lại cả trang ~0,5–1 giây → thấy chữ ĐANG MỞ…). Nay trang ngoại hình nằm trong cửa sổ riêng, tải sẵn 1 lần sau khi
 * IslePilot đăng nhập đúng tài khoản → bấm mục nào cũng hiện ngay, không tải lại.
 * Khung kho vẫn lo việc đăng nhập (tự đăng nhập, khớp tài khoản…). Khung ngoại hình riêng chỉ dùng khi đã đăng nhập đúng; chưa
 * đăng nhập / lỗi → mục Ngoại hình dùng khung kho như cũ (không bao giờ kẹt).
 * Mở app mà người chơi xem mục khác: khung cất ngoài màn hình + vẽ chậm lại (2–3 hình/giây) → không tốn card đồ hoạ, bấm là hiện.
 * Đóng app (TAB): ẩn hẳn, trang ngừng vẽ. */

var (
	sk2Wnd, sk2Ctrl, sk2View uintptr
	sk2Busy                  bool
	sk2On                    bool // đang hiện đúng chỗ
	sk2Parked                bool // đang cất ngoài màn hình (vẽ chậm)
	sk2Ready                 bool // trang hiện tại đã vẽ xong kiểu app
	sk2Loaded                bool // đã tải xong trang ít nhất 1 lần
	sk2Bad                   bool // trang báo chưa đăng nhập IslePilot → tạm dùng khung kho
	sk2Err                   bool // lần tải trang gần nhất bị lỗi mạng → lần hiện tới tải lại
	sk2Rect                  RECT
	sk2ReadySeq              int
	sk2CutKey                string
	sk2AuthKey               string // tài khoản IslePilot lúc khung tải trang — đổi tài khoản thì tải lại
	sk2PreAt                 time.Time
)

// sk2Use: mục Ngoại hình dùng cửa sổ riêng được không
func sk2Use() bool {
	// z77: chỉ dùng khi khung kho báo IslePilot đã đăng nhập đúng ("ok"). Đang đăng nhập / cần người chơi đăng nhập / mạng lỗi → luôn về khung kho,
	// vì trang đăng nhập Steam + bảng lỗi nằm ở khung kho (nếu giữ khung riêng thì người chơi bấm ĐĂNG NHẬP mà không thấy ô đăng nhập).
	if wvEnv == 0 || sk2Bad || skAuth.st != "ok" || skAuth.manual || skAuth.onSteam || sk2View == 0 || !sk2Loaded {
		return false
	}
	// khung kho đang ở trang đăng nhập (người chơi vừa bấm ĐỔI TÀI KHOẢN / ĐĂNG NHẬP — trạng thái "ok" cũ chưa kịp đổi) → cũng về khung kho
	if !skIsIPPage(strings.ToLower(skLastURL)) {
		return false
	}
	if !sk2On && skOn && skMode == 0 { // khung kho đang hiện trang ngoại hình (cách cũ) → để yên tới lúc người chơi rời mục
		return false
	}
	return true
}

func sk2AuthNow() string { return skIPName + "|" + skAuth.want }

// sk2AuthNote: khung kho vừa báo trạng thái đăng nhập IslePilot (gọi trên luồng giao diện)
func sk2AuthNote(st string) {
	if st != "ok" {
		return
	}
	vcAuthOK() // z80: trang voice dùng chung phiên đăng nhập
	k := sk2AuthNow()
	if sk2Wnd == 0 {
		if !sk2Busy && time.Since(sk2PreAt) > 30*time.Second {
			sk2PreAt = time.Now()
			go func() { // tải sau 4 giây (không tải cùng lúc với trang kho)
				time.Sleep(4 * time.Second)
				sk2Preload()
			}()
		}
		return
	}
	if sk2AuthKey != k || sk2Bad {
		logf("khung ngoại hình riêng: tài khoản IslePilot đổi / vừa đăng nhập lại → tải lại trang ngoại hình")
		sk2AuthKey = k
		sk2Bad = false
		sk2Reload("đổi tài khoản")
	}
}

func sk2Preload() {
	onUI(func() {
		if sk2Wnd != 0 || sk2Busy || wvEnv == 0 || skAuth.st != "ok" {
			return
		}
		app := findAppWindow()
		if app == 0 {
			return
		}
		logf("ngoại hình: tải sẵn trang ngoại hình (khung riêng, ẩn) → lần đầu mở là hiện ngay")
		sk2On = false
		sk2Rect = skParkRect()
		sk2Create(app)
	})
}

func sk2Exec(js string) {
	if sk2View != 0 {
		comCall(sk2View, 29, uintptr(unsafe.Pointer(u16(js))), newHandler(true, func(a, b uintptr) uintptr { return 0 })) // ExecuteScript
	}
}

func sk2Reload(why string) {
	if sk2View == 0 {
		return
	}
	sk2Err = false
	sk2NotReady(why)
	comCall(sk2View, 5, uintptr(unsafe.Pointer(u16(skURL)))) // Navigate
}

func sk2Key() {
	if sk2Wnd == 0 || sk2Parked {
		return
	}
	a := uintptr(255)
	if !sk2Ready {
		a = 0 // trang đang tải → trong suốt hẳn, app hiện chữ ĐANG MỞ… ở dưới
	}
	pSetLayeredWindowAttributes.Call(sk2Wnd, 0, a, 2) // LWA_ALPHA
}

func sk2NotReady(why string) {
	logf("khung ngoại hình riêng: chờ trang (%s) lúc %s", why, time.Now().Format("15:04:05.000"))
	sk2Ready = false
	sk2Key()
	sk2ReadySeq++
	seq := sk2ReadySeq
	go func() {
		time.Sleep(6 * time.Second)
		onUI(func() {
			if sk2ReadySeq == seq && !sk2Ready {
				logf("khung ngoại hình riêng: trang chưa báo xong sau 6 giây (%s) → vẫn hiện", why)
				sk2Ready = true
				sk2Key()
			}
		})
	}()
}

// skReShow: z281 — làm như lúc bấm TAB mở lại app: bỏ trạng thái "đang hiện" của 2 khung trang web để lần báo kế tiếp (250 ms) dựng lại từ đầu
func skReShow() {
	if !tabIsOn() {
		return
	}
	logf("khung trang web: vừa đăng nhập / trang vừa xong → dựng lại khung đang mở")
	if skWnd != 0 && skOn {
		skOn = false
		pShowWindow.Call(skWnd, SW_HIDE)
		skParked = false
	}
	if sk2Wnd != 0 && sk2On {
		sk2On = false
		pShowWindow.Call(sk2Wnd, SW_HIDE)
	}
}

func sk2SetReady(kind string) {
	if sk2On && !sk2Ready && kind == "skin" { // z281: trang ngoại hình xong lúc khung đang mở → dựng lại cho chắc hiện
		time.AfterFunc(300*time.Millisecond, func() { onUI(skReShow) })
	}
	if !sk2Ready {
		logf("khung ngoại hình riêng: trang đã sẵn sàng (%s) lúc %s", kind, time.Now().Format("15:04:05.000"))
	}
	sk2Ready = true
	sk2Key()
	if kind == "skin" {
		skOptPush() // z160: ô tuỳ chọn Ngoại hình theo gói
	}
}

// sk2Show: hiện khung ngoại hình riêng đúng chỗ r (điểm màn hình)
func sk2Show(r RECT) {
	if sk2Wnd == 0 {
		app := findAppWindow()
		if app == 0 || sk2Busy {
			return
		}
		sk2Rect, sk2On = r, true
		sk2Create(app)
		return
	}
	if !sk2On {
		logf("khung ngoại hình riêng: hiện lúc %s (trang %s)", time.Now().Format("15:04:05.000"), map[bool]string{true: "sẵn sàng", false: "đang tải"}[sk2Ready])
		sk2Exec("window.__vkWake&&window.__vkWake()")
		if sk2Err { // lần trước mạng lỗi → tải lại (khung trong suốt tới khi xong)
			sk2Reload("tải lại sau lỗi mạng")
		}
	}
	sk2Rect, sk2On, sk2Parked = r, true, false
	sk2Key()
	skPosW(sk2Wnd, r, 0)
	skApplyCutW(sk2Wnd, r, &sk2CutKey)
}

// sk2Park: app đang mở, người chơi xem mục khác → cất ngoài màn hình, vẽ chậm (bấm lại NGOẠI HÌNH là hiện ngay)
func sk2Park() {
	if sk2Wnd == 0 || sk2Parked {
		return
	}
	sk2On = false
	w, h := skFrameSize()                             // z76: cỡ khung thật lần gần nhất (hiện ra không phải xếp lại trang)
	pSetLayeredWindowAttributes.Call(sk2Wnd, 0, 0, 2) // trong suốt hẳn
	setPos(sk2Wnd, 0, -30000, -30000, w, h, SWP_NOZORDER|SWP_NOACTIVATE|SWP_SHOWWINDOW) // z78: không đổi thứ tự lớp (xem skParkNow)
	sk2Parked = true
	skParkSlow(sk2Exec, func() bool { return sk2Parked })
}

// sk2Hide: đóng app → ẩn hẳn (trang ngừng vẽ)
func sk2Hide() {
	if sk2Wnd == 0 || (!sk2On && !sk2Parked) {
		return
	}
	sk2On, sk2Parked = false, false
	pShowWindow.Call(sk2Wnd, SW_HIDE)
	sk2Exec("window.__vkPark=1")
}

// skParkSlow: khung vừa cất ngoài màn hình → 1,5 giây sau cho trang vẽ chậm lại (để trang kịp vẽ xong khung hình đầu)
func skParkSlow(exec func(string), still func() bool) {
	go func() {
		time.Sleep(1500 * time.Millisecond)
		onUI(func() {
			if still() {
				exec("window.__vkPark=1")
			}
		})
	}()
}

func sk2Create(owner uintptr) { // trên luồng giao diện
	if sk2Busy || wvEnv == 0 {
		return
	}
	skRegClass()
	r := sk2Rect
	sk2Wnd, _, _ = pCreateWindowExW.Call(WS_EX_TOOLWINDOW|WS_EX_LAYERED, uintptr(unsafe.Pointer(u16("VNUTSkin"))), uintptr(unsafe.Pointer(u16("Ngoại hình khủng long"))),
		WS_POPUP, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), owner, 0, hInst, 0)
	if sk2Wnd == 0 {
		return
	}
	sk2Ready, sk2Loaded, sk2Bad, sk2Err = false, false, false, false
	sk2AuthKey = sk2AuthNow()
	pSetLayeredWindowAttributes.Call(sk2Wnd, 0, 0, 2)
	if sk2On {
		skPosW(sk2Wnd, r, 0)
	}
	sk2Busy = true
	hwnd := sk2Wnd
	done := newHandler(true, func(hr, ctrl uintptr) uintptr {
		sk2Busy = false
		if hrErr(hr, "skin2 controller") != nil || ctrl == 0 || sk2Wnd != hwnd {
			return 0
		}
		comCall(ctrl, 1)
		sk2Ctrl = ctrl
		{ // nền mặc định = màu nền app (không loé trắng lúc trang chưa vẽ)
			iid := [16]byte{0x3e, 0x90, 0x79, 0xc9, 0xca, 0xd4, 0x28, 0x42, 0x92, 0xeb, 0x47, 0xee, 0x3f, 0xa9, 0x6e, 0xab}
			var c2 uintptr
			if hr := comCall(ctrl, 0, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&c2))); int32(hr) >= 0 && c2 != 0 {
				comCall(c2, 27, uintptr(0xFF|0x13<<8|0x23<<16|0x26<<24))
				comCall(c2, 2)
			}
		}
		comCall(ctrl, 4, 1) // put_IsVisible
		sk2Resize()
		var view uintptr
		comCall(ctrl, 25, uintptr(unsafe.Pointer(&view)))
		if view == 0 {
			return 0
		}
		sk2View = view
		wvNoStatus(view) // z126
		pfWatch(view, "ngoại hình", func() { sk2Reload("tiến trình vẽ chết") }) // z79
		var settings uintptr
		comCall(view, 3, uintptr(unsafe.Pointer(&settings)))
		if settings != 0 {
			comCall(settings, 12, 0) // DevTools off
		}
		var t1, t2, t3 [8]byte
		comCall(view, 7, newHandler(false, func(sender, args uintptr) uintptr { // add_NavigationStarting
			var p uintptr
			u := ""
			if int32(comCall(args, 3, uintptr(unsafe.Pointer(&p)))) >= 0 && p != 0 {
				u = strings.ToLower(wstrFree(p))
			}
			if skIsIPPage(u) {
				sk2NotReady(u)
			} else {
				sk2SetReady("trang ngoài")
			}
			return 0
		}), uintptr(unsafe.Pointer(&t1[0])))
		comCall(view, 15, newHandler(false, func(sender, args uintptr) uintptr { // add_NavigationCompleted: nhớ lỗi mạng → lần hiện tới tải lại
			var ok int32
			comCall(args, 3, uintptr(unsafe.Pointer(&ok)))
			if ok == 0 {
				var st int32
				comCall(args, 4, uintptr(unsafe.Pointer(&st)))
				if st != 14 {
					sk2Err = true
				}
				return 0
			}
			var p uintptr
			if int32(comCall(sender, 4, uintptr(unsafe.Pointer(&p)))) >= 0 && p != 0 {
				if strings.Contains(strings.ToLower(wstrFree(p)), "islepilot.eu") {
					sk2Err = false
				}
			}
			return 0
		}), uintptr(unsafe.Pointer(&t2[0])))
		navErrWatch(view, func() string { return skURL })
		skNoPermPrompt(view) // z163: trang IslePilot xin quyền (đọc bộ nhớ tạm…) → từ chối luôn, không hiện hộp hỏi
		comCall(view, 34, newHandler(false, func(sender, args uintptr) uintptr { // add_WebMessageReceived
			var p uintptr
			if int32(comCall(args, 5, uintptr(unsafe.Pointer(&p)))) < 0 {
				return 0
			}
			msg := wstrFree(p)
			switch {
			case msg == "tab":
				if tabIsOn() {
					logf("khung Ngoại hình: phím TAB / ESC trong khung → đóng app")
					go tabCloseBoth()
				}
			case strings.HasPrefix(msg, "ip-apply|"): // z162: nút áp skin của app (áp qua Trạm)
				skIpApply(msg[9:])
			case msg == "skin-applied":
				logf("skin: đã bấm Áp dụng trong game → đóng app, về game")
				if tabIsOn() {
					go tabCloseBoth()
				}
			case strings.HasPrefix(msg, "sk-ready|"):
				pp := strings.SplitN(msg[9:], "|", 2)
				first := !sk2Loaded
				sk2Loaded = true
				sk2SetReady(pp[0])
				if first {
					logf("khung ngoại hình riêng: đã tải xong trang (dùng cho mục Ngoại hình)")
				}
				if !sk2On { // trang mới tải lúc khung đang cất / ẩn → vẽ chậm
					sk2Exec("window.__vkPark=1")
				}
			case strings.HasPrefix(msg, "ipst|"):
				var v struct {
					In bool   `json:"in"`
					N  string `json:"n"`
				}
				if json.Unmarshal([]byte(msg[5:]), &v) != nil {
					return 0
				}
				if !v.In && !sk2Bad {
					logf("khung ngoại hình riêng: trang báo chưa đăng nhập IslePilot → mục Ngoại hình tạm dùng khung kho")
					sk2Bad = true
					if sk2On {
						sk2Park()
						skinWinSet(skLastSet)
					}
				}
			case msg == "steam-nologin" || msg == "ip-relogin":
				logf("khung ngoại hình riêng: %s (bỏ qua — khung kho lo đăng nhập)", msg)
			}
			return 0
		}), uintptr(unsafe.Pointer(&t3[0])))
		// chế độ "full" ngay từ lúc tải trang (dùng chung bộ nhớ trang với khung kho — mỗi khung tự đặt lại kiểu của mình)
		comCall(view, 27, uintptr(unsafe.Pointer(u16("(function(){try{localStorage.setItem('vnut3dmode','full')}catch(e){}})()"))), 0)
		comCall(view, 27, uintptr(unsafe.Pointer(u16(skRafJS+skSteamEscJS+skSteamJS+skCSS+skPickJS))), newHandler(true, func(hr, id uintptr) uintptr {
			sk2NotReady("tải trang ngoại hình")
			comCall(view, 5, uintptr(unsafe.Pointer(u16(skURL)))) // Navigate
			return 0
		}))
		if !sk2On {
			if tabOnA.Load() && findAppWindow() != 0 {
				sk2Park()
			} else {
				pShowWindow.Call(sk2Wnd, SW_HIDE)
			}
		}
		return 0
	})
	if err := hrErr(comCall(wvEnv, 3, sk2Wnd, done), "skin2 CreateController"); err != nil {
		sk2Busy = false
		logf("%v", err)
	}
}

func sk2Resize() {
	if sk2Ctrl == 0 || sk2Wnd == 0 {
		return
	}
	var r RECT
	pGetClientRect.Call(sk2Wnd, uintptr(unsafe.Pointer(&r)))
	comCall(sk2Ctrl, 6, uintptr(unsafe.Pointer(&r))) // put_Bounds
}

// skRafJS: khung đang cất ngoài màn hình (window.__vkPark) → các vòng vẽ của trang (requestAnimationFrame) chạy chậm 2–3 lần/giây,
// không tốn card đồ hoạ; hiện lại (__vkWake) → chạy ngay các lượt vẽ đang chờ, về tốc độ bình thường.
const skRafJS = `(function(){try{if(window.top!==window||window.__vkRaf)return;window.__vkRaf=1;var R=window.requestAnimationFrame.bind(window),C=window.cancelAnimationFrame.bind(window),n=1e9,P={};window.requestAnimationFrame=function(cb){if(!window.__vkPark)return R(cb);var k=++n;P[k]={cb:cb,t:setTimeout(function(){var e=P[k];if(!e)return;delete P[k];R(e.cb)},400)};return k};window.cancelAnimationFrame=function(k){var e=P[k];if(e){clearTimeout(e.t);delete P[k];return}C(k)};window.__vkWake=function(){window.__vkPark=0;Object.keys(P).forEach(function(k){var e=P[k];delete P[k];clearTimeout(e.t);R(e.cb)})}}catch(e){}})();`

// ---------- z76: nhớ cỡ khung kho / ngoại hình (lưu ra tệp) ----------
// Trước đây khung tải sẵn / cất ngoài màn hình ở cỡ tạm 1000x700 → lần đầu hiện ra phải đổi cỡ, trang ngoại hình xếp lại
// (thấy ô 3D tràn hết khung, chưa có cột chỉnh màu ~0,3 giây). Nay dùng cỡ thật lần trước; biết cỡ thật thì khung đang cất đổi cỡ theo
// ngay (trang xếp lại lúc chưa ai thấy).
var (
	skFW, skFH int32
	skFLoaded  bool
)

func skFramePath() string { return filepath.Join(dataDir, "skframe.txt") }

func skFrameSize() (int32, int32) {
	if !skFLoaded {
		skFLoaded = true
		if b, err := os.ReadFile(skFramePath()); err == nil {
			var w, h int32
			if n, _ := fmt.Sscanf(strings.TrimSpace(string(b)), "%d %d", &w, &h); n == 2 && w >= 200 && h >= 200 && w < 20000 && h < 20000 {
				skFW, skFH = w, h
			}
		}
	}
	if skFW >= 200 && skFH >= 200 {
		return skFW, skFH
	}
	return 1600, 900
}

// skNoteSize: khung vừa hiện đúng chỗ r → nhớ cỡ; cỡ đổi thì lưu tệp + đổi cỡ khung đang cất
func skNoteSize(r RECT) {
	w, h := r.Right-r.Left, r.Bottom-r.Top
	if w < 200 || h < 200 {
		return
	}
	skFrameSize()
	if w == skFW && h == skFH {
		return
	}
	skFW, skFH = w, h
	go os.WriteFile(skFramePath(), []byte(fmt.Sprintf("%d %d", w, h)), 0o644)
	if skParked && skWnd != 0 {
		setPos(skWnd, 0, 0, 0, w, h, SWP_NOMOVE|SWP_NOZORDER|SWP_NOACTIVATE)
	}
	if sk2Parked && sk2Wnd != 0 {
		setPos(sk2Wnd, 0, 0, 0, w, h, SWP_NOMOVE|SWP_NOZORDER|SWP_NOACTIVATE)
	}
}

// skParkRect: chỗ cất / tải sẵn ngoài màn hình, đúng cỡ khung thật
func skParkRect() RECT {
	w, h := skFrameSize()
	return RECT{-32000, -32000, -32000 + w, -32000 + h}
}

// skIsIPPage: địa chỉ (chữ thường) là một trang của máy chủ kho / ngoại hình — không tính bước đăng nhập Steam, không tính bảng lỗi dựng sẵn
// của app (địa chỉ data: / about:, trong đó có chứa địa chỉ trang kho ở nút THỬ LẠI)
func skIsIPPage(lu string) bool {
	return strings.Contains(lu, "islepilot.eu") && !strings.Contains(lu, "/api/player/steam") && !strings.HasPrefix(lu, "data:") && !strings.HasPrefix(lu, "about:")
}
