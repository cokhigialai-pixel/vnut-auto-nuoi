package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

/* ---------- 7.9.170: GIỜ THẬT TRONG GAME ----------
   Chỉ bảng điều khiển Synstack (owner hub, tài khoản chủ đăng nhập synstack.gg) có giờ trong game.
   App của chủ: lấy cookie synstack.gg trong WebView2 (chung hồ sơ với cửa sổ đăng nhập) → gọi /api/ownerhub/island-time
   → trả cho trang (window.__vnutIsl); trang ký bằng khoá chủ rồi gửi lên Trạm để mọi người chơi cùng thấy. */

const islURL = "https://synstack.gg/api/ownerhub/island-time?serverId=srv_your_server"
const synLoginURL = "https://synstack.gg/owner-hub/server/srv_your_server#g=time&f=island_time"

/* 7.9.171: Synstack dùng HỒ SƠ WEBVIEW2 RIÊNG (thư mục wvsyn) — đăng nhập Synstack / Steam ở đây không đụng tới
   tài khoản your-server.example.com của app. Đọc giờ: một WebView ẩn trong hồ sơ riêng mở thẳng địa chỉ API (cùng nguồn → có cookie),
   đọc chữ trên trang bằng ExecuteScript. */
var (
	synEnv, synCtrl, synView, synWnd uintptr
	synEnvBusy, synViewBusy          bool
	synWaitEnv                       []func()
	synSess                          *session
	synClassOK                       bool
)

func synEnsure(cb func()) { // gọi trên luồng giao diện
	if synEnv != 0 {
		cb()
		return
	}
	synWaitEnv = append(synWaitEnv, cb)
	if synEnvBusy || wvCreateFn == 0 {
		return
	}
	synEnvBusy = true
	udf := filepath.Join(dataDir, "wvsyn")
	_ = os.MkdirAll(udf, 0o755)
	done := newHandler(true, func(hr, env uintptr) uintptr {
		synEnvBusy = false
		if hrErr(hr, "syn env") != nil || env == 0 {
			synWaitEnv = nil
			return 0
		}
		comCall(env, 1)
		synEnv = env
		w := synWaitEnv
		synWaitEnv = nil
		for _, f := range w {
			f()
		}
		return 0
	})
	if hr, _, _ := syscall.SyscallN(wvCreateFn, 1, 0, uintptr(unsafe.Pointer(u16(udf))), 0, done); int32(hr) < 0 {
		synEnvBusy = false
		logf("syn env: hr=0x%08X", uint32(hr))
	}
}

func synLogin() {
	onUI(func() {
		synEnsure(func() {
			lgEnv = synEnv
			loginPopupAt(synLoginURL, "Đăng nhập Synstack", "about:never", false)
		})
	})
}

func wstrNoFree(p uintptr) string { return wstr(p) } // chuỗi do WebView2 giữ, không giải phóng

func synRead() { // trên luồng giao diện: đọc chữ trang API rồi gửi kết quả cho app
	if synView == 0 {
		return
	}
	js := "(document.body?document.body.innerText:'')"
	comCall(synView, 29, uintptr(unsafe.Pointer(u16(js))), newHandler(true, func(hr, res uintptr) uintptr {
		raw := wstrNoFree(res)
		var txt string
		_ = json.Unmarshal([]byte(raw), &txt)
		go islDeliver(txt)
		return 0
	}))
}

func islFetch(s *session) {
	synSess = s
	onUI(func() {
		synEnsure(func() {
			if synView != 0 {
				comCall(synView, 5, uintptr(unsafe.Pointer(u16(islURL))))
				return
			}
			if synViewBusy {
				return
			}
			synViewBusy = true
			if !synClassOK {
				wc := WNDCLASSEX{Size: uint32(unsafe.Sizeof(WNDCLASSEX{})), WndProc: syscall.NewCallback(func(h, m, wp, lp uintptr) uintptr { r, _, _ := pDefWindowProcW.Call(h, m, wp, lp); return r }), Instance: hInst, ClassName: u16("VNUTSyn")}
				pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
				synClassOK = true
			}
			synWnd, _, _ = pCreateWindowExW.Call(0, uintptr(unsafe.Pointer(u16("VNUTSyn"))), 0, WS_POPUP, 0, 0, 200, 200, 0, 0, hInst, 0) // không hiện
			done := newHandler(true, func(hr, ctrl uintptr) uintptr {
				synViewBusy = false
				if hrErr(hr, "syn controller") != nil || ctrl == 0 {
					return 0
				}
				comCall(ctrl, 1)
				synCtrl = ctrl
				var view uintptr
				comCall(ctrl, 25, uintptr(unsafe.Pointer(&view)))
				if view == 0 {
					return 0
				}
				wvNoStatus(view) // z126
				synView = view
				var t1 [8]byte
				comCall(view, 15, newHandler(false, func(a, b uintptr) uintptr { synRead(); return 0 }), uintptr(unsafe.Pointer(&t1[0]))) // NavigationCompleted
				comCall(view, 5, uintptr(unsafe.Pointer(u16(islURL))))
				return 0
			})
			if err := hrErr(comCall(synEnv, 3, synWnd, done), "syn CreateController"); err != nil {
				synViewBusy = false
				logf("%v", err)
			}
		})
	})
}

// islDeliver: chữ trang API → kết quả cho trang app
func islDeliver(txt string) {
	s := synSess
	if s == nil {
		s = currentSession()
	}
	if s == nil {
		return
	}
	res := map[string]any{"ok": false}
	var d map[string]any
	t := strings.TrimSpace(txt)
	if t == "" || !strings.HasPrefix(t, "{") || json.Unmarshal([]byte(t), &d) != nil {
		res["err"] = "login" // chưa đăng nhập → Synstack trả trang đăng nhập / lỗi
	} else if line, _ := d["clockLine"].(string); strings.HasPrefix(line, "v1;") {
		res["ok"], res["line"], res["mode"], res["lockMinute"] = true, line, d["mode"], d["lockMinute"]
	} else if d["ok"] == false || d["error"] != nil {
		res["err"] = "login"
	} else {
		res["err"] = "noline"
	}
	s.eval("window.__vnutIsl&&window.__vnutIsl(" + jsStr(res) + ")")
}
