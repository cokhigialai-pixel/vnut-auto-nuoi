package main

import (
	"sync"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

/* ---------- 7.9.135: cửa sổ đăng nhập Steam riêng (pop-up giữa màn hình) ----------
   Dùng chung môi trường WebView2 với app (chung cookie) → đăng nhập xong thì đóng pop-up và tải lại app. */

const loginURL = "https://your-server.example.com/auth/steam/login?next=%2Flive"

var (
	lgWnd, lgCtrl, lgView uintptr
	lgClassOK             bool
	lgDone                bool
	lgURL, lgDoneP        string // 7.9.170: cửa sổ đăng nhập dùng chung cho Steam / Synstack
	lgReload              bool
	lgEnv                 uintptr // môi trường WebView2 của cửa sổ (app hoặc hồ sơ Synstack riêng)
	lgIP                  bool    // 11/12: đăng nhập gộp — đang ở bước 2 (đăng nhập IslePilot bằng phiên Steam vừa đăng nhập)
)

func loginProc(h, m, wp, lp uintptr) uintptr {
	switch m {
	case 0x0005: // WM_SIZE
		lgResize()
		return 0
	case WM_CLOSE:
		loginClose(lgIP) // đóng lúc đang đăng nhập IslePilot: app đã đăng nhập xong rồi → vẫn tải lại app
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(h, m, wp, lp)
	return r
}

func lgResize() {
	if lgCtrl == 0 || lgWnd == 0 {
		return
	}
	var r RECT
	pGetClientRect.Call(lgWnd, uintptr(unsafe.Pointer(&r)))
	comCall(lgCtrl, 6, uintptr(unsafe.Pointer(&r))) // put_Bounds
}

// loginClose đóng pop-up; ok = đăng nhập xong → tải lại app.
func loginClose(ok bool) {
	if lgCtrl != 0 {
		comCall(lgCtrl, 24) // Close
		comCall(lgCtrl, 2)  // Release
	}
	lgCtrl, lgView, lgEnv = 0, 0, 0
	if lgWnd != 0 {
		pDestroyWindow.Call(lgWnd)
	}
	lgWnd = 0
	if ok && wvView != 0 && lgReload {
		logf("login: đăng nhập xong → tải lại app")
		comCall(wvView, 5, uintptr(unsafe.Pointer(u16(startURL)))) // Navigate /live
	}
	if ok && lgDoneP == "" {
		skAfterLogin() // khung IslePilot (nếu đang mở) tải lại theo tài khoản vừa đăng nhập
	}
	lgIP = false
}

// loginPopup mở cửa sổ đăng nhập Steam (gọi từ bất kỳ goroutine nào).
var lgTram bool

// loginTramPopup: z34 — mở trang đăng nhập Steam của Trạm trong cửa sổ đăng nhập riêng.
func loginTramPopup(u string) {
	if !strings.HasPrefix(u, "https://tram.example.com/v1/steam/login?r=") {
		return
	}
	// z40: mở trang đăng nhập Steam bằng TRÌNH DUYỆT của máy (Steam hay chặn đăng nhập trong cửa sổ app — lỗi e20 / "không chính xác"),
	// không cần đang ở trong server; app tự hỏi Trạm tới khi đăng nhập xong rồi tự vào.
	r := u[len("https://tram.example.com/v1/steam/login?r="):]
	if i := strings.IndexAny(r, "&#"); i >= 0 {
		r = r[:i]
	}
	if steamDNSBlocked.Load() { // z71: mạng chặn Steam → trình duyệt của máy (DNS nhà mạng) không mở được Steam → mở trong cửa sổ app (DNS an toàn)
		logf("login: mạng chặn Steam → đăng nhập Steam trong cửa sổ app (DNS an toàn) thay vì trình duyệt")
		lgTram = true
		loginPopupAt(u, "Đăng nhập Steam", "", false)
		return
	}
	// z280 (15/12 22:12, chủ server: "cho đăng nhập Steam ngay trong app, khỏi mở Chrome"): trang Steam mở trong Chrome hay nằm SAU game
	// → người chơi tưởng bấm không ăn. Giờ mở cửa sổ đăng nhập của app (luôn nằm trên game). Bảng chờ vẫn có nút mở bằng trình duyệt để dự phòng.
	logf("login: mở đăng nhập Steam trong cửa sổ app (nằm trên game)")
	lgTram = true
	loginPopupAt(u, "Đăng nhập Steam", "", false)
	slMu.Lock()
	slWant = r
	slMu.Unlock()
	// z77: bảng nhắc trong app "đang chờ đăng nhập Steam trên trình duyệt" + nút đăng nhập ngay trong app (khi trình duyệt không mở được Steam)
	go evalApp("window.__vnutSlWait&&window.__vnutSlWait(1)")
	go func() {
		for i := 0; i < 300; i++ { // tối đa 10 phút
			time.Sleep(2 * time.Second)
			slMu.Lock()
			cur := slWant
			slMu.Unlock()
			if cur != r {
				return // đã bấm đăng nhập lần khác
			}
			b, err := getURL("https://tram.example.com/v1/steam/who?peek=1&r="+r, 4096)
			if err != nil || !strings.Contains(string(b), `"ready":true`) {
				continue
			}
			logf("login: Steam (trình duyệt) xong → nạp lại trang app với mã (đổi địa chỉ để trang tải lại thật, chỉ đổi #… thì trang không chạy lại)")
			slMu.Lock()
			if slWant == r {
				slWant = ""
			}
			slMu.Unlock()
			onUI(func() {
				comCall(wvView, 5, uintptr(unsafe.Pointer(u16("https://your-server.example.com/live?sl="+r+"#vnsl="+r))))
			})
			go trayShowMsg("Đăng nhập Steam thành công", "Quay lại app Overlay Vietnam Ultra (nhấn TAB trong game) để dùng tiếp.")
			return
		}
		logf("login: hết 10 phút chờ đăng nhập Steam")
		slMu.Lock()
		if slWant == r {
			slWant = ""
		}
		slMu.Unlock()
		evalApp("window.__vnutSlWait&&window.__vnutSlWait(0)")
	}()
}

// loginTramAgain: z77 — người chơi bấm MỞ LẠI TRÌNH DUYỆT trên bảng chờ đăng nhập
func loginTramAgain() {
	slMu.Lock()
	r := slWant
	slMu.Unlock()
	if r == "" {
		return
	}
	logf("login: mở lại trang đăng nhập Steam trên trình duyệt")
	shellOpen("https://tram.example.com/v1/steam/login?r=" + r + "&b=1")
}

// loginTramApp: z77 — trình duyệt của máy không mở được Steam (mạng chặn…) → người chơi bấm ĐĂNG NHẬP TRONG APP: mở đúng lượt đăng nhập
// đang chờ trong cửa sổ đăng nhập của app (dùng DNS an toàn). Vòng chờ của trình duyệt vẫn chạy — bên nào xong trước thì dùng.
func loginTramApp() {
	slMu.Lock()
	r := slWant
	slMu.Unlock()
	if r == "" {
		return
	}
	logf("login: người chơi chọn đăng nhập Steam trong cửa sổ app (trình duyệt không mở được)")
	lgTram = true
	loginPopupAt("https://tram.example.com/v1/steam/login?r="+r, "Đăng nhập Steam", "", false)
}

var (
	slMu   sync.Mutex
	slWant string
)

func loginPopup() {
	if wvOffline.Load() { // z33: không còn web cũ → đăng nhập Steam qua Trạm ngay trong trang app
		if srvLocked() {
			logf("login: bỏ qua đăng nhập — không ở trong Viet Nam Ultra")
			return
		}
		go func() {
			time.Sleep(1500 * time.Millisecond)
			evalApp("window.__vnutOffLogin&&window.__vnutOffLogin()")
		}()
		return
	}
	loginPopupAt(loginURL, "Đăng nhập Steam", "", true)
}

// loginPopupAt: url mở trong cửa sổ; doneP = tiền tố địa chỉ coi là đăng nhập xong ("" = cách cũ của Steam); reload = tải lại app sau khi xong.
func loginPopupAt(url, title, doneP string, reload bool) {
	if srvLocked() { // z29: chỉ hiện khi đang ở trong server Viet Nam Ultra (server khác / màn hình chính → không bật bảng đăng nhập)
		logf("login: bỏ qua bảng đăng nhập (%s) — không ở trong Viet Nam Ultra", title)
		return
	}
	onUI(func() {
		lgURL, lgDoneP, lgReload = url, doneP, reload
		if !strings.HasPrefix(url, "https://tram.example.com/") {
			lgTram = false
		}
		if lgEnv == 0 {
			lgEnv = wvEnv
		}
		if lgEnv == 0 {
			return
		}
		if lgWnd != 0 { // đã mở → đưa lên trên
			pShowWindow.Call(lgWnd, 5)
			pSetForegroundWindow.Call(lgWnd)
			return
		}
		if !lgClassOK {
			cursor, _, _ := pLoadCursorW.Call(0, 32512)
			bg, _, _ := pCreateSolidBrush.Call(rgb(23, 26, 33))
			wc := WNDCLASSEX{Size: uint32(unsafe.Sizeof(WNDCLASSEX{})), WndProc: syscall.NewCallback(loginProc), Instance: hInst, Cursor: cursor,
				ClassName: u16("VNUTLogin"), Icon: appIcon, IconSm: appIconSm, Background: bg}
			pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
			lgClassOK = true
		}
		w := primaryWork()
		ww, hh := int32(560), int32(780)
		if hh > w.H()-40 {
			hh = w.H() - 40
		}
		x, y := w.Left+(w.W()-ww)/2, w.Top+(w.H()-hh)/2
		const style = 0x00C00000 | 0x00080000 | 0x00040000 | 0x00020000 | 0x10000000 // WS_CAPTION|WS_SYSMENU|WS_THICKFRAME|WS_MINIMIZEBOX|WS_VISIBLE
		lgWnd, _, _ = pCreateWindowExW.Call(WS_EX_TOPMOST, uintptr(unsafe.Pointer(u16("VNUTLogin"))), uintptr(unsafe.Pointer(u16(title))),
			style, uintptr(x), uintptr(y), uintptr(ww), uintptr(hh), 0, 0, hInst, 0)
		if lgWnd == 0 {
			logf("login: không tạo được cửa sổ → mở trong app")
			comCall(wvView, 5, uintptr(unsafe.Pointer(u16(url))))
			return
		}
		setPos(lgWnd, HWND_TOPMOST, 0, 0, 0, 0, SWP_SHOWWINDOW|0x0001|0x0002)
		pSetForegroundWindow.Call(lgWnd)
		lgDone, lgIP = false, false
		hwnd := lgWnd
		done := newHandler(true, func(hr, ctrl uintptr) uintptr {
			if hrErr(hr, "login controller") != nil || ctrl == 0 || lgWnd != hwnd {
				if ctrl != 0 && lgWnd != hwnd {
					comCall(ctrl, 1)
					comCall(ctrl, 24)
					comCall(ctrl, 2)
				}
				return 0
			}
			comCall(ctrl, 1)
			lgCtrl = ctrl
			// nền đặc (môi trường của app để nền trong suốt) → trang Steam vẽ ngay, không bị kẹt
			iid := [16]byte{0x3e, 0x90, 0x79, 0xc9, 0xca, 0xd4, 0x28, 0x42, 0x92, 0xeb, 0x47, 0xee, 0x3f, 0xa9, 0x6e, 0xab}
			var c2 uintptr
			if hr := comCall(ctrl, 0, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&c2))); int32(hr) >= 0 && c2 != 0 {
				comCall(c2, 27, uintptr(0xFF|0x17<<8|0x1a<<16|0x21<<24))
				comCall(c2, 2)
			}
			comCall(ctrl, 4, 1) // put_IsVisible
			lgResize()
			var view uintptr
			comCall(ctrl, 25, uintptr(unsafe.Pointer(&view)))
			if view == 0 {
				return 0
			}
			lgView = view
			wvNoStatus(view) // z126
			var settings uintptr
			comCall(view, 3, uintptr(unsafe.Pointer(&settings)))
			if settings != 0 {
				comCall(settings, 12, 0) // DevTools off
				comCall(settings, 14, 0) // menu chuột phải off
			}
			check := func(sender, args uintptr) uintptr {
				if lgView == 0 || lgDone {
					return 0
				}
				var p uintptr
				src := ""
				if int32(comCall(lgView, 4, uintptr(unsafe.Pointer(&p)))) >= 0 && p != 0 {
					src = strings.ToLower(wstrFree(p))
				}
				// z34: đăng nhập Steam qua Trạm trong cửa sổ riêng (trang Steam chạy sạch, không có tool.js — trước đây mở trong app
				// bị Steam báo "Lỗi kết nối e20") → Trạm trả về your-server.example.com/live#vnsl=<mã> → đóng cửa sổ, đưa mã cho trang app
				if lgTram {
					if i := strings.Index(src, "#vnsl="); i >= 0 && strings.HasPrefix(src, "https://your-server.example.com/") {
						lgDone = true
						frag := src[i:]
						slMu.Lock()
						slWant = "" // z77: xong bằng cửa sổ app → vòng chờ của trình duyệt dừng (không nạp lại trang lần 2)
						slMu.Unlock()
						logf("login: Steam qua Trạm xong → đưa mã về app")
						time.AfterFunc(150*time.Millisecond, func() {
							onUI(func() {
								loginClose(false)
								comCall(wvView, 5, uintptr(unsafe.Pointer(u16("https://your-server.example.com/live?sl=1"+frag)))) // trang vỏ của app đọc mã (offSteamBack)
							})
						})
					}
				} else if lgIP {
					if strings.HasPrefix(src, "https://islepilot.eu/") && !strings.Contains(src, "/api/player/steam/") {
						lgDone = true
						logf("login: IslePilot cũng đã đăng nhập (cùng phiên Steam)")
						time.AfterFunc(200*time.Millisecond, func() { onUI(func() { loginClose(true) }) })
					}
				} else if lgDoneP == "" && strings.HasPrefix(src, "https://your-server.example.com/") && !strings.Contains(src, "/auth/") {
					// quay về your-server.example.com (không còn ở /auth) = Steam đã đăng nhập xong → đi tiếp sang IslePilot bằng chính phiên Steam này
					// (trang xác nhận của Steam tự bấm "Sign In" — skSteamJS) → người chơi chỉ đăng nhập 1 lần cho cả app + khung Ngoại hình
					logf("login: về lại %s → đăng nhập IslePilot luôn", src)
					lgIP = true
					hw := lgWnd
					pSetWindowTextW.Call(lgWnd, uintptr(unsafe.Pointer(u16(T("Đang đăng nhập (ngoại hình khủng long)…")))))
					comCall(lgView, 5, uintptr(unsafe.Pointer(u16(ipLoginURL(skPath))))) // Navigate
					time.AfterFunc(20*time.Second, func() {
						onUI(func() {
							if lgWnd == hw && lgIP && !lgDone {
								logf("login: đăng nhập IslePilot quá lâu → bỏ qua (khung Ngoại hình tự đăng nhập sau)")
								lgDone = true
								loginClose(true)
							}
						})
					})
				} else if lgDoneP != "" && strings.HasPrefix(src, lgDoneP) {
					lgDone = true
					logf("login: về lại %s", src)
					time.AfterFunc(300*time.Millisecond, func() { onUI(func() { loginClose(true) }) })
				}
				// buộc vẽ lại (giống app chính)
				if lgCtrl != 0 {
					comCall(lgCtrl, 23)
				}
				return 0
			}
			if lgEnv == wvEnv { // 11/12: cùng hồ sơ app → tự bấm "Sign In" ở trang Steam dẫn về IslePilot + nhớ Steam ID vừa đăng nhập
				comCall(view, 27, uintptr(unsafe.Pointer(u16(skSteamJS))), 0) // AddScriptToExecuteOnDocumentCreated
				ipWatchNav(view)
			}
			var t1, t2 [8]byte
			comCall(view, 15, newHandler(false, check), uintptr(unsafe.Pointer(&t1[0]))) // add_NavigationCompleted
			navErrWatch(view, func() string { return lgURL }) // z71: Steam bị chặn / mất mạng → bảng tiếng Việt + THỬ LẠI
			comCall(view, 11, newHandler(false, check), uintptr(unsafe.Pointer(&t2[0]))) // add_SourceChanged
			comCall(view, 5, uintptr(unsafe.Pointer(u16(lgURL))))                        // Navigate
			comCall(ctrl, 12, 0)                                                         // MoveFocus
			logf("login: mở cửa sổ đăng nhập Steam")
			return 0
		})
		if err := hrErr(comCall(lgEnv, 3, lgWnd, done), "login CreateController"); err != nil {
			logf("%v", err)
		}
	})
}
