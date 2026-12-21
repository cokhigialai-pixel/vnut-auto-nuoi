package main

// 7.9.199: CHẾ ĐỘ KHÔNG CÓ WEB — your-server.example.com sập / bảo trì / mạng lỗi.
// App vẫn mở như thường: WebView2 không ra mạng cho your-server.example.com nữa mà app tự trả lời:
//   - trang /live → một trang vỏ tối giản (tool.js vẫn chạy, cùng tên miền nên còn localStorage: tài khoản đã nhớ, cài đặt...)
//   - /api/*      → 503 "website đang bảo trì" (các mục cần dữ liệu web tự báo, không treo)
// Mục không cần web vẫn dùng được: mua gói / nạp ULTRA (qua Trạm), bảng TAB game, bản đồ, trò chơi...
// Cứ 20 giây app thử lại web; vào được là tắt chế độ này và tải lại trang thật.

import (
	"net/url"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

var (
	wvOffline    atomic.Bool
	wvOffSince   time.Time
	wvOffBack    = startURL
	pSHCreateMem = shlwapi.NewProc("SHCreateMemStream")
)

var shlwapi = syscall.NewLazyDLL("shlwapi.dll")

const wvFilter = "https://your-server.example.com/*"

func wvNavDone(sender, args uintptr) uintptr {
	{ // z53: đăng nhập Steam lạc sang trang khác của Steam (hồ sơ, cửa hàng…) → quay về app
		var p uintptr
		comCall(wvView, 4, uintptr(unsafe.Pointer(&p))) // get_Source
		src := wstrFree(p)
		if (strings.HasPrefix(src, "https://steamcommunity.com") || strings.HasPrefix(src, "https://store.steampowered.com") || strings.HasPrefix(src, "https://help.steampowered.com")) &&
			!strings.Contains(src, "openid") && !strings.Contains(src, "/login") {
			logf("webview: lạc sang %s → về app", src)
			comCall(wvView, 5, uintptr(unsafe.Pointer(u16("https://your-server.example.com/live")))) // Navigate
			return 0
		}
	}
	var ok int32
	comCall(args, 3, uintptr(unsafe.Pointer(&ok))) // get_IsSuccess
	if ok != 0 {
		// z31: web cũ trả trang lỗi Cloudflare (HTTP 525 / 5xx) vẫn tính là "tải xong" → app tưởng web sống, mọi mục báo
		// "Mất kết nối máy chủ". Tải xong trang your-server.example.com thì hỏi thử /api/me: lỗi 5xx / không vào được → chế độ không có web.
		var p uintptr
		comCall(wvView, 4, uintptr(unsafe.Pointer(&p))) // get_Source
		if src := wstrFree(p); strings.HasPrefix(src, "https://your-server.example.com") && !wvOffline.Load() {
			go func(src string) {
				if _, err := getURL("https://your-server.example.com/api/me", 4096); err == nil || strings.HasPrefix(err.Error(), "HTTP 4") {
					return
				} else {
					logf("webview: your-server.example.com tải được nhưng web lỗi (%v) → chế độ không có web", err)
				}
				onUI(func() {
					if !wvOffline.Load() {
						wvOffBack = src
						wvOfflineOn()
					}
				})
			}(src)
		}
		return 0
	}
	var st int32
	comCall(args, 4, uintptr(unsafe.Pointer(&st))) // get_WebErrorStatus
	if st == 14 || (st >= 1 && st <= 5) || st == 17 || st == 18 { // huỷ / lỗi chứng chỉ / cần đăng nhập → để Edge xử lý
		return 0
	}
	var p uintptr
	comCall(wvView, 4, uintptr(unsafe.Pointer(&p))) // get_Source
	src := wstrFree(p)
	if !strings.HasPrefix(src, "https://your-server.example.com") || wvOffline.Load() {
		return 0
	}
	logf("webview: không vào được your-server.example.com (mã lỗi %d) → chế độ không có web", st)
	wvOffBack = src
	wvOfflineOn()
	return 0
}

// wvOfflineOn: chạy trên luồng giao diện.
func wvOfflineOn() {
	if wvOffline.Swap(true) {
		return
	}
	wvOffSince = time.Now()
	comCall(wvView, 57, uintptr(unsafe.Pointer(u16(wvFilter))), 0) // AddWebResourceRequestedFilter(ALL)
	comCall(wvView, 5, uintptr(unsafe.Pointer(u16(startURL))))      // mở lại /live → app tự trả trang vỏ
	// z33: web cũ đã bỏ hẳn → không thử vào lại nữa (wvOfflineProbe không chạy)
}

func wvOfflineProbe() {
	for wvOffline.Load() {
		time.Sleep(20 * time.Second)
		// WinINet (getURL) thay cho net/http: app nhẹ hơn ~3 MB. Trả 200 hoặc 4xx (chưa đăng nhập) = web đã sống lại
		if _, err := getURL("https://your-server.example.com/api/me", 4096); err != nil && !strings.HasPrefix(err.Error(), "HTTP 4") {
			continue
		}
		logf("webview: your-server.example.com đã vào lại được sau %s → tải lại trang thật", time.Since(wvOffSince).Round(time.Second))
		onUI(func() {
			if !wvOffline.Swap(false) {
				return
			}
			comCall(wvView, 58, uintptr(unsafe.Pointer(u16(wvFilter))), 0) // RemoveWebResourceRequestedFilter
			comCall(wvView, 29, uintptr(unsafe.Pointer(u16(`try{window.__vnutOnline&&window.__vnutOnline()}catch(e){}`))), 0)
			time.AfterFunc(2500*time.Millisecond, func() {
				onUI(func() { comCall(wvView, 5, uintptr(unsafe.Pointer(u16(wvOffBack)))) })
			})
		})
		return
	}
}

// wvResReq: add_WebResourceRequested — chỉ nhận yêu cầu khi đang có bộ lọc (chế độ không có web).
func wvResReq(sender, args uintptr) uintptr {
	if !wvOffline.Load() {
		return 0
	}
	var req uintptr
	comCall(args, 3, uintptr(unsafe.Pointer(&req))) // get_Request
	if req == 0 {
		return 0
	}
	var up uintptr
	comCall(req, 3, uintptr(unsafe.Pointer(&up))) // get_Uri
	comCall(req, 2)
	u, err := url.Parse(wstrFree(up))
	if err != nil || u.Host != "your-server.example.com" {
		return 0
	}
	var ctx int32
	comCall(args, 7, uintptr(unsafe.Pointer(&ctx))) // get_ResourceContext (1 = trang)
	switch {
	case strings.HasPrefix(u.Path, "/api/"):
		wvRespond(args, 503, "Service Unavailable", "Content-Type: application/json; charset=utf-8\r\nCache-Control: no-store",
			`{"ok":false,"offline":true,"error":"website_offline","message":"Website your-server.example.com đang bảo trì — mục này tạm khoá, app tự kết nối lại."}`)
	case ctx == 1 && u.Path != "/live" && u.Path != "/live/":
		// trang khác của web (liên kết Discord, đăng nhập Steam...) không mở được khi web sập → quay về /live của app,
		// tránh kẹt ở màn hình "ĐANG TẢI" (trước đây bấm LIÊN KẾT DISCORD là kẹt, TAB không thoát được)
		wvRespond(args, 200, "OK", "Content-Type: text/html; charset=utf-8\r\nCache-Control: no-store", `<!doctype html><meta charset="utf-8"><script>location.replace('/live#offline')</script>`)
	case ctx == 1:
		wvRespond(args, 200, "OK", "Content-Type: text/html; charset=utf-8\r\nCache-Control: no-store", offlineShell)
	default:
		wvRespond(args, 404, "Not Found", "Content-Type: text/plain\r\nCache-Control: no-store", "")
	}
	return 0
}

func wvRespond(args uintptr, code int, reason, headers, body string) {
	b := []byte(body)
	var bp uintptr
	if len(b) > 0 {
		bp = uintptr(unsafe.Pointer(&b[0]))
	}
	stream, _, _ := pSHCreateMem.Call(bp, uintptr(len(b)))
	if stream == 0 {
		return
	}
	var resp uintptr
	comCall(wvEnv, 4, stream, uintptr(code), uintptr(unsafe.Pointer(u16(reason))), uintptr(unsafe.Pointer(u16(headers))), uintptr(unsafe.Pointer(&resp))) // CreateWebResourceResponse
	if resp != 0 {
		comCall(args, 5, resp) // put_Response
		comCall(resp, 2)
	}
	comCall(stream, 2)
}

// Trang vỏ khi không có web: tool.js tự dựng giao diện app lên trên. Tài khoản lấy từ bản đã nhớ (localStorage).
const offlineShell = `<!doctype html><html lang="vi"><head><meta charset="utf-8"><title>Viet Nam Ultra</title>
<style>html,body{margin:0;background:#0b0d0a;color:#fff;font-family:Inter,"Segoe UI",Arial,sans-serif}
#vnut-off{position:fixed;left:50%;bottom:14px;transform:translateX(-50%);z-index:2147483647;display:flex;align-items:center;gap:10px;padding:9px 18px;border-radius:999px;background:rgba(40,26,4,.92);border:1px solid rgba(245,184,46,.55);box-shadow:0 0 24px rgba(245,166,35,.25);font:600 13.5px Inter,"Segoe UI",sans-serif;color:#ffe7a8;pointer-events:none}
#vnut-off i{width:9px;height:9px;border-radius:50%;background:#f5b82e;box-shadow:0 0 10px #f5b82e;animation:vo 1.2s ease-in-out infinite}@keyframes vo{50%{opacity:.25}}
#vnut-off.ok{background:rgba(6,40,20,.92);border-color:rgba(95,211,138,.6);color:#c9ffdc}#vnut-off.ok i{background:#5fd38a;box-shadow:0 0 10px #5fd38a}
</style>
<script>
window.__VNUT_OFFLINE__ = true;
(function () {
  var f = window.fetch;
  window.fetch = function (u, o) {
    var s = String(u && u.url || u || '');
    if (/^(https:\/\/vietnamultra\.com)?\/api\/me(\?|$)/.test(s)) {
      var c = null; try { c = localStorage.getItem('vnut_me_cache_v1'); } catch (e) {}
      if (c) return Promise.resolve(new Response(c, { status: 200, headers: { 'Content-Type': 'application/json' } }));
    }
    return f.apply(this, arguments);
  };
  window.__vnutOnline = function () { var b = document.getElementById('vnut-off'); if (b) { b.className = 'ok'; b.lastChild.textContent = 'Website đã hoạt động lại — đang tải lại…'; } };
})();
</script></head><body>
<section id="live-server" data-online="0"></section>
</body></html>`
