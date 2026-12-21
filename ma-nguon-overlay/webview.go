//go:build windows

package main

// App có cửa sổ riêng, bên trong nhúng WebView2 (bộ hiển thị web có sẵn trong Windows).
// Không còn mở cửa sổ Edge riêng. Gọi WebView2 qua COM trực tiếp (không cần WebView2Loader.dll).

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	ole32            = syscall.NewLazyDLL("ole32.dll")
	pCoInitializeEx  = ole32.NewProc("CoInitializeEx")
	pCoTaskMemFree   = ole32.NewProc("CoTaskMemFree")
	pRegOpenKeyExW   = advapi32.NewProc("RegOpenKeyExW")
	pRegQueryValueEx = advapi32.NewProc("RegQueryValueExW")
	pRegCloseKey     = advapi32.NewProc("RegCloseKey")
	pLoadLibraryExW  = kernel32.NewProc("LoadLibraryExW")
	pGetProcAddress  = kernel32.NewProc("GetProcAddress")
)

var (
	wvMode  bool    // app đang chạy bằng WebView2
	mainWnd uintptr // cửa sổ app
	wvEnv   uintptr // ICoreWebView2Environment*
	wvCreateFn uintptr // 7.9.171: hàm tạo môi trường WebView2 (dùng lại cho hồ sơ Synstack riêng)
	wvCtrl  uintptr // ICoreWebView2Controller*
	wvView  uintptr // ICoreWebView2*
	wvSess  *session
)

/* ---------- Gọi COM ---------- */

// ptrAt: địa chỉ do COM/Windows trả về (bộ nhớ ngoài Go) → con trỏ.
func ptrAt(a uintptr) unsafe.Pointer { return unsafe.Add(unsafe.Pointer(nil), a) }

func comCall(obj uintptr, idx int, args ...uintptr) uintptr {
	if obj == 0 { // z79: khung đã đóng / chưa tạo → trả lỗi E_POINTER thay vì làm cả app tắt đột ngột
		return 0x80004003
	}
	vtbl := *(*uintptr)(ptrAt(obj))
	fn := *(*uintptr)(ptrAt(vtbl + uintptr(idx)*unsafe.Sizeof(uintptr(0))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{obj}, args...)...)
	return r
}

func hrErr(hr uintptr, what string) error {
	if int32(hr) < 0 {
		return fmt.Errorf("%s: HRESULT 0x%08X", what, uint32(hr))
	}
	return nil
}

func wstr(p uintptr) string {
	if p == 0 {
		return ""
	}
	var u []uint16
	for i := uintptr(0); ; i += 2 {
		c := *(*uint16)(ptrAt(p + i))
		if c == 0 {
			break
		}
		u = append(u, c)
	}
	return syscall.UTF16ToString(u)
}

func wstrFree(p uintptr) string {
	s := wstr(p)
	if p != 0 {
		pCoTaskMemFree.Call(p)
	}
	return s
}

/* ---------- Đối tượng COM do Go cài (handler) ---------- */
// Mọi handler WebView2 dùng đều có dạng Invoke(this, a, b). Dùng một bảng hàm chung.

type comHandler struct {
	vtbl uintptr
	fn   func(a, b uintptr) uintptr
	once bool
}

var (
	hMu      sync.Mutex
	handlers = map[uintptr]*comHandler{}
	hVtbl    [4]uintptr
)

func init() {
	hVtbl[0] = syscall.NewCallback(func(this, riid, ppv uintptr) uintptr { // QueryInterface
		if ppv != 0 {
			*(*uintptr)(ptrAt(ppv)) = this
		}
		return 0
	})
	hVtbl[1] = syscall.NewCallback(func(this uintptr) uintptr { return 1 }) // AddRef
	hVtbl[2] = syscall.NewCallback(func(this uintptr) uintptr { return 1 }) // Release
	hVtbl[3] = syscall.NewCallback(func(this, a, b uintptr) uintptr { // Invoke
		hMu.Lock()
		h := handlers[this]
		if h != nil && h.once {
			delete(handlers, this)
		}
		hMu.Unlock()
		if h == nil {
			return 0
		}
		return h.fn(a, b)
	})
}

func newHandler(once bool, fn func(a, b uintptr) uintptr) uintptr {
	h := &comHandler{vtbl: uintptr(unsafe.Pointer(&hVtbl[0])), fn: fn, once: once}
	p := uintptr(unsafe.Pointer(h))
	hMu.Lock()
	handlers[p] = h
	hMu.Unlock()
	return p
}

/* ---------- Chạy việc trên luồng giao diện ---------- */

var (
	uiQueue = make(chan func(), 256)
	wmRun   = WM_APP + 3
)

func onUI(f func()) {
	uiQueue <- f
	pPostMessageW.Call(hostWnd, uintptr(wmRun), 0, 0)
}

func drainUI() {
	for {
		select {
		case f := <-uiQueue:
			f()
		default:
			return
		}
	}
}

/* ---------- Tìm WebView2 Runtime ---------- */

func regString(root uintptr, key, name string) string {
	var hk uintptr
	if r, _, _ := pRegOpenKeyExW.Call(root, uintptr(unsafe.Pointer(u16(key))), 0, 0x20019|0x0100, uintptr(unsafe.Pointer(&hk))); r != 0 {
		return ""
	}
	defer pRegCloseKey.Call(hk)
	buf := make([]uint16, 1024)
	n := uint32(len(buf) * 2)
	var typ uint32
	if r, _, _ := pRegQueryValueEx.Call(hk, uintptr(unsafe.Pointer(u16(name))), 0, uintptr(unsafe.Pointer(&typ)), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n))); r != 0 {
		return ""
	}
	return syscall.UTF16ToString(buf)
}

// findWebViewDLL: EmbeddedBrowserWebView.dll của WebView2 Runtime (hoặc của Edge nếu không có Runtime).
func findWebViewDLL() string {
	const guid = `{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`
	const HKLM, HKCU = uintptr(0x80000002), uintptr(0x80000001)
	var cands []string
	for _, k := range []struct {
		root uintptr
		path string
	}{{HKLM, `SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\` + guid}, {HKLM, `SOFTWARE\Microsoft\EdgeUpdate\Clients\` + guid}, {HKCU, `Software\Microsoft\EdgeUpdate\Clients\` + guid}} {
		if pv := regString(k.root, k.path, "pv"); pv != "" && pv != "0.0.0.0" {
			loc := regString(k.root, k.path, "location")
			if loc == "" {
				loc = filepath.Join(os.Getenv("ProgramFiles(x86)"), `Microsoft\EdgeWebView\Application`)
			}
			cands = append(cands, filepath.Join(loc, pv, `EBWebView\x64\EmbeddedBrowserWebView.dll`))
		}
	}
	for _, base := range []string{
		filepath.Join(os.Getenv("ProgramFiles(x86)"), `Microsoft\EdgeWebView\Application`),
		filepath.Join(os.Getenv("ProgramFiles"), `Microsoft\EdgeWebView\Application`),
		filepath.Join(os.Getenv("ProgramFiles(x86)"), `Microsoft\Edge\Application`),
		filepath.Join(os.Getenv("ProgramFiles"), `Microsoft\Edge\Application`),
	} {
		ents, _ := os.ReadDir(base)
		var vers []string
		for _, e := range ents {
			if e.IsDir() && len(e.Name()) > 0 && e.Name()[0] >= '0' && e.Name()[0] <= '9' {
				vers = append(vers, e.Name())
			}
		}
		sort.Slice(vers, func(i, j int) bool { return verNewer(vers[i], vers[j]) })
		for _, v := range vers {
			cands = append(cands, filepath.Join(base, v, `EBWebView\x64\EmbeddedBrowserWebView.dll`))
		}
	}
	for _, c := range cands {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	return ""
}

/* ---------- Chuyển hồ sơ đăng nhập của bản cũ (Edge) sang WebView2 ---------- */

func copyTree(src, dst string, skip map[string]bool) {
	_ = filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(src, p)
		if skip[strings.ToLower(info.Name())] && info.IsDir() {
			return filepath.SkipDir
		}
		t := filepath.Join(dst, rel)
		if info.IsDir() {
			_ = os.MkdirAll(t, 0o755)
			return nil
		}
		in, err := os.Open(p)
		if err != nil {
			return nil
		}
		defer in.Close()
		out, err := os.Create(t)
		if err != nil {
			return nil
		}
		_, _ = io.Copy(out, in)
		out.Close()
		return nil
	})
}

func migrateProfile(udf string) {
	ebw := filepath.Join(udf, "EBWebView")
	if _, err := os.Stat(ebw); err == nil {
		return
	}
	old := filepath.Join(dataDir, "profile")
	if _, err := os.Stat(filepath.Join(old, "Default")); err != nil {
		return
	}
	_ = os.MkdirAll(ebw, 0o755)
	skip := map[string]bool{"cache": true, "code cache": true, "gpucache": true, "dawncache": true, "dawngraphitecache": true,
		"dawnwebgpucache": true, "grshadercache": true, "shadercache": true, "cachestorage": true, "crashpad": true}
	copyTree(filepath.Join(old, "Default"), filepath.Join(ebw, "Default"), skip)
	if b, err := os.ReadFile(filepath.Join(old, "Local State")); err == nil {
		_ = os.WriteFile(filepath.Join(ebw, "Local State"), b, 0o644)
	}
	logf("webview: đã chuyển hồ sơ đăng nhập cũ sang %s", ebw)
}

/* ---------- Cửa sổ app ---------- */

func appProc(h, m, wp, lp uintptr) uintptr {
	switch m {
	case 0x0005: // WM_SIZE
		wvResize()
		return 0
	case WM_CLOSE:
		go appQuit()
		return 0
	case 0x0016: // WM_ENDSESSION — z79: Windows đang tắt máy / đăng xuất → ghi dấu thoát (lần sau không tưởng app bị lỗi)
		if wp != 0 {
			exitNote("Windows tắt máy / đăng xuất")
		}
	case 0x0006: // WM_ACTIVATE
		if wp&0xffff != 0 && wvCtrl != 0 {
			comCall(wvCtrl, 12, 0) // MoveFocus(PROGRAMMATIC)
		}
	}
	r, _, _ := pDefWindowProcW.Call(h, m, wp, lp)
	return r
}

func wvResize() {
	if wvCtrl == 0 || mainWnd == 0 {
		return
	}
	var r RECT
	pGetClientRect.Call(mainWnd, uintptr(unsafe.Pointer(&r)))
	comCall(wvCtrl, 6, uintptr(unsafe.Pointer(&r))) // put_Bounds
}

func wvNudge() {
	if wvCtrl == 0 || mainWnd == 0 {
		return
	}
	var r RECT
	pGetClientRect.Call(mainWnd, uintptr(unsafe.Pointer(&r)))
	if r.W() < 4 || r.H() < 4 {
		return
	}
	// 7.9.106: trang của app (your-server.example.com) không nhích khung nữa — nhích 1px làm trang tính lại bố cục → nhấp nháy.
	// Chỉ báo WebView2 vẽ lại; trang ngoài (đăng nhập Steam) vẫn nhích khung như cũ để không bị kẹt.
	src := ""
	if wvView != 0 {
		var p uintptr
		if int32(comCall(wvView, 4, uintptr(unsafe.Pointer(&p)))) >= 0 && p != 0 { // get_Source
			src = strings.ToLower(wstrFree(p))
		}
	}
	if src == "" || strings.Contains(src, "your-server.example.com") {
		comCall(wvCtrl, 23) // NotifyParentWindowPositionChanged (không đổi kích thước)
		pInvalidateRect.Call(mainWnd, 0, 0)
		return
	}
	r2 := r
	r2.Bottom--
	comCall(wvCtrl, 6, uintptr(unsafe.Pointer(&r2))) // put_Bounds (thấp hơn 1px)
	comCall(wvCtrl, 6, uintptr(unsafe.Pointer(&r)))  // trả lại
	pInvalidateRect.Call(mainWnd, 0, 0)
}

func appQuit() {
	logf("close requested")
	exitNote("quit") // z79: người chơi tự tắt app → lần mở sau KHÔNG tự bật lại Tự động nuôi
	agUserQuit()
	restoreTaskbar()
	trayHide()
	if wvCtrl != 0 {
		done := make(chan struct{})
		onUI(func() { comCall(wvCtrl, 24); close(done) }) // Close
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	}
	os.Exit(0)
}

/* ---------- Khởi tạo ---------- */

// wvStart chạy trên luồng giao diện; báo kết quả qua ready.
func wvStart(ready chan error) {
	dll := findWebViewDLL()
	if dll == "" {
		ready <- errors.New("không tìm thấy WebView2 Runtime")
		return
	}
	logf("webview: %s", dll)
	pCoInitializeEx.Call(0, 2) // COINIT_APARTMENTTHREADED
	// nạp kèm thư mục của DLL để Windows tìm được các DLL đi kèm
	mod, _, lerr := pLoadLibraryExW.Call(uintptr(unsafe.Pointer(u16(dll))), 0, 0x00000008) // LOAD_WITH_ALTERED_SEARCH_PATH
	if mod == 0 {
		ready <- fmt.Errorf("LoadLibrary: %v", lerr)
		return
	}
	pname, _ := syscall.BytePtrFromString("CreateWebViewEnvironmentWithOptionsInternal")
	createFn, _, _ := pGetProcAddress.Call(mod, uintptr(unsafe.Pointer(pname)))
	if createFn == 0 {
		ready <- errors.New("không thấy CreateWebViewEnvironmentWithOptionsInternal")
		return
	}
	wvCreateFn = createFn
	udf := filepath.Join(dataDir, "wv")
	_ = os.MkdirAll(udf, 0o755)
	migrateProfile(udf)
	wvSecureDNS(udf) // z71: DNS an toàn (DoH) — vượt chặn Steam bằng DNS của nhà mạng
	os.Setenv("WEBVIEW2_DEFAULT_BACKGROUND_COLOR", "FF1D343A") // 8/12: nền ĐẶC #1d343a (bỏ nền trong suốt — Windows ghép hình nhẹ hơn, app mượt hơn)
	wvArgs := "--disable-background-timer-throttling --disable-renderer-backgrounding " +
		"--disable-backgrounding-occluded-windows --autoplay-policy=no-user-gesture-required " +
		"--disable-features=Translate,TranslateUI,msEdgeTranslate,msTranslate,CalculateNativeWinOcclusion"
	wvProxyArg := ""
	if pac := steamProxyStart(); pac != "" { // z119: trang Steam đi qua cổng vượt chặn ngay trên máy (steamproxy.go), trang khác đi thẳng
		wvArgs += " --proxy-pac-url=" + pac
		wvProxyArg = "--proxy-pac-url=" + pac // z179: phải truyền qua đối tượng tuỳ chọn (envopts.go) thì trình duyệt mới nhận
	}
	os.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", wvArgs)

	// cửa sổ app (ẩn, không viền, sẽ phóng toàn màn hình khi nhấn TAB)
	cursor, _, _ := pLoadCursorW.Call(0, 32512)
	bg, _, _ := pCreateSolidBrush.Call(rgb(0, 0, 0))
	wc := WNDCLASSEX{Size: uint32(unsafe.Sizeof(WNDCLASSEX{})), WndProc: syscall.NewCallback(appProc), Instance: hInst, Cursor: cursor,
		ClassName: u16("VNUTApp"), Icon: appIcon, IconSm: appIconSm, Background: bg}
	pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	title := "Overlay Vietnam Ultra — by Zeroth"
	if slot > 1 {
		title = fmt.Sprintf("Overlay Vietnam Ultra #%d — by Zeroth", slot)
	}
	w := primaryWork()
	mainWnd, _, _ = pCreateWindowExW.Call(0, uintptr(unsafe.Pointer(u16("VNUTApp"))), uintptr(unsafe.Pointer(u16(title))),
		WS_POPUP, uintptr(w.Left), uintptr(w.Top), uintptr(w.W()), uintptr(w.H()), 0, 0, hInst, 0)
	if mainWnd == 0 {
		ready <- errors.New("không tạo được cửa sổ app")
		return
	}
	appMu.Lock()
	appHWND = mainWnd
	appMu.Unlock()

	// z179: tạo môi trường KÈM đối tượng tuỳ chọn (mang --proxy-pac-url); lỗi → tự tạo lại kiểu cũ (không tuỳ chọn) như trước
	var tryCreate func(opts uintptr)
	envBody := func(opts uintptr) func(hr, env uintptr) uintptr {
		return func(hr, env uintptr) uintptr {
		if opts != 0 && (int32(hr) < 0 || env == 0) {
			logf("vượt chặn Steam: tạo khung web kèm tham số lỗi (HRESULT 0x%08X) → tạo lại kiểu cũ", uint32(hr))
			tryCreate(0)
			return 0
		}
		if opts != 0 {
			logf("vượt chặn Steam: khung web đã tạo KÈM tham số proxy")
		}
		if err := hrErr(hr, "CreateEnvironment"); err != nil || env == 0 {
			if err == nil {
				err = errors.New("CreateEnvironment: env rỗng")
			}
			ready <- err
			return 0
		}
		comCall(env, 1) // AddRef
		wvEnv = env
		ctrlDone := newHandler(true, func(hr, ctrl uintptr) uintptr {
			if err := hrErr(hr, "CreateController"); err != nil || ctrl == 0 {
				if err == nil {
					err = errors.New("CreateController: rỗng")
				}
				ready <- err
				return 0
			}
			comCall(ctrl, 1)
			wvCtrl = ctrl
			// 7.9.14: nền WebView2 trong suốt (ICoreWebView2Controller2::put_DefaultBackgroundColor = 0x00000000)
			iid := [16]byte{0x3e, 0x90, 0x79, 0xc9, 0xca, 0xd4, 0x28, 0x42, 0x92, 0xeb, 0x47, 0xee, 0x3f, 0xa9, 0x6e, 0xab}
			var c2 uintptr
			if hr := comCall(ctrl, 0, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&c2))); int32(hr) >= 0 && c2 != 0 {
				hr2 := comCall(c2, 27, uintptr(0xFF|0x1D<<8|0x34<<16|0x3A<<24)) // COREWEBVIEW2_COLOR {A,R,G,B} = nền đặc #1d343a
				logf("glass: DefaultBackgroundColor=#1d343a (đặc) hr=0x%08X", uint32(hr2))
				comCall(c2, 2)
			} else {
				logf("glass: không có ICoreWebView2Controller2 hr=0x%08X", uint32(hr))
			}
			var view uintptr
			comCall(ctrl, 25, uintptr(unsafe.Pointer(&view))) // get_CoreWebView2
			if view == 0 {
				ready <- errors.New("get_CoreWebView2 rỗng")
				return 0
			}
			wvView = view
			wvSetup()
			wvLogBrowserCmd(view) // z179: ghi tham số thật của trình duyệt (proxy có vào không)
			ready <- nil
			return 0
		})
		if err := hrErr(comCall(env, 3, mainWnd, ctrlDone), "CreateCoreWebView2Controller"); err != nil {
			ready <- err
		}
		return 0
		}
	}
	tryCreate = func(opts uintptr) {
		hr, _, _ := syscall.SyscallN(createFn, 1, 0, uintptr(unsafe.Pointer(u16(udf))), opts, newHandler(true, envBody(opts)))
		if int32(hr) < 0 && opts != 0 {
			logf("vượt chặn Steam: tạo khung web kèm tham số bị từ chối (HRESULT 0x%08X) → tạo lại kiểu cũ", uint32(hr))
			tryCreate(0)
			return
		}
		if err := hrErr(hr, "CreateWebViewEnvironment"); err != nil {
			ready <- err
		}
	}
	tryCreate(envOptsFor(wvProxyArg))
}

// wvNoStatus (z126, 13/12): tắt dòng chữ báo đang tải / địa chỉ ở góc dưới ("Waiting for www.google.com.vn...")
// cho các khung web phụ (kho / ngoại hình IslePilot, đăng nhập...) — trang IslePilot tải đồ của Google nên dòng này hay lọt ra.
func wvNoStatus(view uintptr) {
	if view == 0 {
		return
	}
	var settings uintptr
	comCall(view, 3, uintptr(unsafe.Pointer(&settings)))
	if settings != 0 {
		comCall(settings, 10, 0) // put_IsStatusBarEnabled(false)
	}
}

// wvSetup: cài đặt, gắn tool, nhận tin nhắn từ tool, mở trang /live.
func wvSetup() {
	var settings uintptr
	comCall(wvView, 3, uintptr(unsafe.Pointer(&settings)))
	if settings != 0 {
		comCall(settings, 10, 0) // put_IsStatusBarEnabled(false)
		comCall(settings, 12, 0) // put_AreDevToolsEnabled(false)
		comCall(settings, 14, 0) // put_AreDefaultContextMenusEnabled(false)
		comCall(settings, 18, 0) // put_IsZoomControlEnabled(false)
	}
	comCall(wvCtrl, 4, 1) // put_IsVisible(true)
	wvResize()
	// 20/12: chỉ cho trang app dùng micro trong ít giây sau khi người chơi mở chọn loa / mic hoặc bấm THỬ MIC
	var tokPm [8]byte
	comCall(wvView, 23, newHandler(false, func(sender, args uintptr) uintptr { // add_PermissionRequested
		var kind int32
		comCall(args, 4, uintptr(unsafe.Pointer(&kind))) // get_PermissionKind
		if kind == 1 && time.Now().UnixNano() < devProbeUntil.Load() { // MICROPHONE
			comCall(args, 7, 1) // put_State(ALLOW)
		}
		return 0
	}), uintptr(unsafe.Pointer(&tokPm[0])))

	wvSess = &session{wv: true, pending: map[int]chan json.RawMessage{}}
	bridge := "if(window.top===window){window.vnutHost=function(s){try{window.chrome.webview.postMessage(String(s))}catch(e){}};}"
	src := flagJS() + bridge + earlyJS + wrapDOMReady(toolJS)
	comCall(wvView, 27, uintptr(unsafe.Pointer(u16(src))), newHandler(true, func(hr, id uintptr) uintptr { // AddScriptToExecuteOnDocumentCreated
		if err := hrErr(hr, "AddScript"); err != nil {
			logf("webview: %v", err)
		}
		comCall(wvView, 5, uintptr(unsafe.Pointer(u16(startURL)))) // Navigate — sau khi đã gắn tool
		return 0
	}))
	var tok [8]byte
	comCall(wvView, 34, newHandler(false, func(sender, args uintptr) uintptr { // add_WebMessageReceived
		var p uintptr
		if int32(comCall(args, 5, uintptr(unsafe.Pointer(&p)))) >= 0 { // TryGetWebMessageAsString
			msg := wstrFree(p)
			go wvSess.handle(msg)
		}
		return 0
	}), uintptr(unsafe.Pointer(&tok[0])))
	// 7.9.60: nền trong suốt làm WebView2 không vẽ lại trang mới (vd trang đăng nhập Steam) cho tới khi có chuột/phím
	// → khi trang mới bắt đầu hiện / tải xong: nhích khung 1px rồi trả lại để buộc vẽ lại
	nudge := func(sender, args uintptr) uintptr {
		for _, ms := range []int{30, 200, 600, 1500, 3000} {
			d := time.Duration(ms) * time.Millisecond
			time.AfterFunc(d, func() { onUI(wvNudge) })
		}
		return 0
	}
	var tok3, tok4 [8]byte
	comCall(wvView, 9, newHandler(false, nudge), uintptr(unsafe.Pointer(&tok3[0])))  // add_ContentLoading
	comCall(wvView, 15, newHandler(false, nudge), uintptr(unsafe.Pointer(&tok4[0]))) // add_NavigationCompleted
	var tok5, tok6 [8]byte
	comCall(wvView, 15, newHandler(false, wvNavDone), uintptr(unsafe.Pointer(&tok5[0])))  // 7.9.199: web sập → app chạy chế độ không có web
	comCall(wvView, 55, newHandler(false, wvResReq), uintptr(unsafe.Pointer(&tok6[0]))) // add_WebResourceRequested (chỉ có bộ lọc khi đang không có web)
	// z33: BỎ HẲN WEB CŨ — app luôn chạy chế độ không có web ngay từ đầu (không ra mạng tới your-server.example.com nữa;
	// tên miền chỉ còn là chỗ giữ dữ liệu đã lưu trong máy: tài khoản, cài đặt...). Đăng nhập Steam qua Trạm.
	wvOffline.Store(true)
	wvOffSince = time.Now()
	comCall(wvView, 57, uintptr(unsafe.Pointer(u16(wvFilter))), 0) // AddWebResourceRequestedFilter
	// z79: trước đây lỗi của BẤT KỲ tiến trình con nào (GPU tự khởi động lại, âm thanh, trang chậm phản hồi vì máy bận…) cũng tải lại cả trang app
	// → app tự tắt rồi hiện lại như tải lại website. Nay chỉ tải lại khi tiến trình vẽ của chính trang app chết (xem procfail.go).
	pfWatch(wvView, "app", func() {
		wvReloadAt.Store(time.Now().UnixNano())
		comCall(wvView, 5, uintptr(unsafe.Pointer(u16(startURL)))) // Navigate /live (trang vỏ của app, không ra mạng)
	})
	curSessMu.Lock()
	curSess = wvSess
	curSessMu.Unlock()
	logf("webview: sẵn sàng, mở %s", startURL)
	go func() { time.Sleep(4 * time.Second); vcStartup(wvSess) }() // 8/12: voice chat
	go func() { time.Sleep(9 * time.Second); skPreload() }() // z70: tải sẵn trang kho (ẩn)
	go func() { time.Sleep(25 * time.Second); gpuProbe("lúc mở app", 0) }() // z79: ghi vào nhật ký app đang vẽ bằng card đồ hoạ hay CPU
	go selfTestWatch()
	go tabZWatch() // z78: app mở mà tụt dưới game → đưa lên lại // z71: chế độ tự test (tệp selftest.txt)
	go netDiag() // z71: kiểm tra mạng có chặn Steam không
}

// wvSend gọi một lệnh DevTools Protocol (cookie, điều hướng...) qua WebView2.
func wvSend(method string, params any) (json.RawMessage, error) {
	if params == nil {
		params = map[string]any{}
	}
	pj, _ := json.Marshal(params)
	ch := make(chan struct {
		r   string
		err error
	}, 1)
	onUI(func() {
		h := newHandler(true, func(hr, res uintptr) uintptr {
			ch <- struct {
				r   string
				err error
			}{wstr(res), hrErr(hr, method)}
			return 0
		})
		if hr := comCall(wvView, 36, uintptr(unsafe.Pointer(u16(method))), uintptr(unsafe.Pointer(u16(string(pj)))), h); int32(hr) < 0 {
			ch <- struct {
				r   string
				err error
			}{"", hrErr(hr, method)}
		}
	})
	select {
	case v := <-ch:
		return json.RawMessage(v.r), v.err
	case <-time.After(10 * time.Second):
		return nil, errors.New("timeout")
	}
}

func wvEval(js string) {
	onUI(func() {
		comCall(wvView, 29, uintptr(unsafe.Pointer(u16(js))), newHandler(true, func(a, b uintptr) uintptr { return 0 }))
	})
}

// wvRun: thử chạy bằng WebView2. Thành công thì chặn tới khi app thoát (trả true).
func wvRun() bool {
	<-uiReady
	ready := make(chan error, 4)
	onUI(func() { wvStart(ready) })
	var err error
	select {
	case err = <-ready:
	case <-time.After(30 * time.Second):
		err = errors.New("WebView2 khởi động quá lâu")
	}
	if err != nil {
		logf("webview: %v → dùng Edge như bản cũ", err)
		if mainWnd != 0 {
			onUI(func() { pDestroyWindow.Call(mainWnd) })
			appMu.Lock()
			appHWND = 0
			appMu.Unlock()
			mainWnd = 0
		}
		return false
	}
	wvMode = true
	revealFallback(25 * time.Second)
	select {}
}

