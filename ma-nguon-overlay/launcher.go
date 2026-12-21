package main

// 9/12: LAUNCHER (mẫu A) — chỉ có một việc: mở game vào server Viet Nam Ultra.
// Chạy bằng: VNUT-AutoNuoi.exe --launcher (lối tắt "Viet Nam Ultra" trên Desktop).
// Overlay KHÔNG hiện trong launcher: bấm VÀO SERVER → bật overlay chạy ngầm (nếu chưa chạy) + mở game;
// vào game nhấn TAB thì overlay hiện như cũ.

import (
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

//go:embed launcher.html
var lchHTML string

//go:embed launcher_bg.jpg
var lchBG []byte

const (
	lchServerIP   = "203.0.113.10"
	lchServerPort = "7777"
	lchDiscord    = "https://discord.gg/your-invite"
	lchAppID      = "376210" // The Isle (Steam)
)

var (
	lchWnd, lchCtrl, lchView uintptr
	pGetDpiForSystem         = syscall.NewLazyDLL("user32.dll").NewProc("GetDpiForSystem")
	pIcmpCreateFile          = syscall.NewLazyDLL("iphlpapi.dll").NewProc("IcmpCreateFile")
	pIcmpSendEcho            = syscall.NewLazyDLL("iphlpapi.dll").NewProc("IcmpSendEcho")
	pIcmpCloseHandle         = syscall.NewLazyDLL("iphlpapi.dll").NewProc("IcmpCloseHandle")
)

func lchMain() {
	initDPI()
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		base, _ = os.UserConfigDir()
	}
	baseDir = filepath.Join(base, "VNUTAutoNuoi")
	dataDir = baseDir
	_ = os.MkdirAll(dataDir, 0o755)
	logFile, _ = os.OpenFile(filepath.Join(dataDir, "launcher-log.txt"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o666)
	logf("Launcher %s", appVersion)
	langInit() // 20/12: launcher cũng theo ngôn ngữ app

	// đã có launcher đang mở → đưa nó lên trước rồi thoát
	if h, _, _ := pFindWindowW.Call(uintptr(unsafe.Pointer(u16("VNUTLauncher"))), 0); h != 0 {
		pShowWindow.Call(h, SW_RESTORE)
		setPos(h, HWND_TOPMOST, 0, 0, 0, 0, 0x0001|0x0002|SWP_SHOWWINDOW) // 11/12: đưa hẳn lên trên (kể cả khi đang khuất sau cửa sổ khác)
		forceForeground(h)
		setPos(h, HWND_NOTOPMOST, 0, 0, 0, 0, 0x0001|0x0002|0x0010)
		return
	}

	runtime.LockOSThread()
	hInst, _, _ = pGetModuleHandleW.Call(0)
	appIcon, _, _ = pLoadImageW.Call(hInst, 1, 1, 48, 48, 0)
	appIconSm, _, _ = pLoadImageW.Call(hInst, 1, 1, 16, 16, 0)
	cursor, _, _ := pLoadCursorW.Call(0, 32512)
	bg, _, _ := pCreateSolidBrush.Call(rgb(13, 7, 22))
	wc := WNDCLASSEX{Size: uint32(unsafe.Sizeof(WNDCLASSEX{})), WndProc: syscall.NewCallback(lchProc), Instance: hInst, Cursor: cursor,
		ClassName: u16("VNUTLauncher"), Icon: appIcon, IconSm: appIconSm, Background: bg}
	pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	w := primaryWork()
	dpi := 1.0
	if d, _, _ := pGetDpiForSystem.Call(); d > 0 {
		dpi = float64(d) / 96
	}
	ww, wh := int32(1280*dpi), int32(720*dpi)
	if ww > w.W()*92/100 { // màn hình nhỏ → thu cả cửa sổ, giữ tỉ lệ 16:9
		ww = w.W() * 92 / 100
		wh = ww * 9 / 16
	}
	if wh > w.H()*92/100 {
		wh = w.H() * 92 / 100
		ww = wh * 16 / 9
	}
	x, y := w.Left+(w.W()-ww)/2, w.Top+(w.H()-wh)/2
	const wsMinBox, wsSysMenu = 0x00020000, 0x00080000
	lchWnd, _, _ = pCreateWindowExW.Call(0, uintptr(unsafe.Pointer(u16("VNUTLauncher"))), uintptr(unsafe.Pointer(u16("Viet Nam Ultra"))),
		WS_POPUP|WS_VISIBLE|wsMinBox|wsSysMenu, uintptr(x), uintptr(y), uintptr(ww), uintptr(wh), 0, 0, hInst, 0)
	if lchWnd == 0 {
		fatal("Không mở được cửa sổ launcher.")
	}
	hostWnd = lchWnd // onUI() gửi việc về cửa sổ này
	// 11/12: có máy mở launcher lên mà cửa sổ nằm khuất sau trình duyệt / thư mục vừa tải app (Windows không cho tiến trình con
	// tự lên trước) hoặc bị khung "đang cài đặt" lần đầu đè lên → người chơi tưởng launcher không mở. Ép lên trước + nằm trên cùng 8 giây đầu.
	setPos(lchWnd, HWND_TOPMOST, 0, 0, 0, 0, 0x0001|0x0002|SWP_SHOWWINDOW) // SWP_NOSIZE|SWP_NOMOVE
	forceForeground(lchWnd)
	go func() {
		for i := 0; i < 4; i++ {
			time.Sleep(700 * time.Millisecond)
			onUI(func() {
				if lchWnd != 0 && foreground() != lchWnd {
					forceForeground(lchWnd)
				}
			})
		}
		time.Sleep(5 * time.Second)
		onUI(func() {
			if lchWnd != 0 {
				setPos(lchWnd, HWND_NOTOPMOST, 0, 0, 0, 0, 0x0001|0x0002|0x0010) // + SWP_NOACTIVATE
			}
		})
	}()

	if err := lchWebView(); err != nil {
		logf("launcher webview: %v", err)
		fatal("Máy chưa có Microsoft Edge WebView2.\nHãy cài WebView2 Runtime rồi mở lại.")
	}
	var msg MSG
	for {
		r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 {
			os.Exit(0)
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

func lchProc(h, m, wp, lp uintptr) uintptr {
	switch m {
	case uintptr(wmRun):
		drainUI()
		return 0
	case 0x0005: // WM_SIZE
		lchResize()
		return 0
	case WM_CLOSE:
		os.Exit(0)
	case 0x0002: // WM_DESTROY
		pPostQuitMessage.Call(0)
		return 0
	case 0x0006: // WM_ACTIVATE
		if wp&0xffff != 0 && lchCtrl != 0 {
			comCall(lchCtrl, 12, 0) // MoveFocus
		}
	}
	r, _, _ := pDefWindowProcW.Call(h, m, wp, lp)
	return r
}

func lchResize() {
	if lchCtrl == 0 || lchWnd == 0 {
		return
	}
	var r RECT
	pGetClientRect.Call(lchWnd, uintptr(unsafe.Pointer(&r)))
	comCall(lchCtrl, 6, uintptr(unsafe.Pointer(&r))) // put_Bounds
}

// lchWebView: tạo WebView2 (thư mục hồ sơ riêng "lwv", không đụng hồ sơ của overlay) rồi hiện trang launcher.
func lchWebView() error {
	dll := findWebViewDLL()
	if dll == "" {
		return errors.New("không tìm thấy WebView2 Runtime")
	}
	pCoInitializeEx.Call(0, 2)
	mod, _, lerr := pLoadLibraryExW.Call(uintptr(unsafe.Pointer(u16(dll))), 0, 0x00000008)
	if mod == 0 {
		return fmt.Errorf("LoadLibrary: %v", lerr)
	}
	pname, _ := syscall.BytePtrFromString("CreateWebViewEnvironmentWithOptionsInternal")
	createFn, _, _ := pGetProcAddress.Call(mod, uintptr(unsafe.Pointer(pname)))
	if createFn == 0 {
		return errors.New("không thấy CreateWebViewEnvironmentWithOptionsInternal")
	}
	udf := filepath.Join(dataDir, "lwv")
	_ = os.MkdirAll(udf, 0o755)
	os.Setenv("WEBVIEW2_DEFAULT_BACKGROUND_COLOR", "FF0D0716")
	html := strings.Replace(lchHTML, "{{BG}}", "data:image/jpeg;base64,"+base64.StdEncoding.EncodeToString(lchBG), 1)
	if langWait(); langEN() { // 20/12: bản tiếng Anh — gắn bộ dịch vào trang launcher
		var ex []string
		for _, n := range lchDefaultNews {
			ex = append(ex, n.K, n.T, n.D)
		}
		html = strings.Replace(html, "<head>", "<head><script>"+langLauncherJS(lchHTML, ex...)+"</script>", 1)
		html = strings.Replace(html, `<html lang="vi">`, `<html lang="en">`, 1)
	}

	envDone := newHandler(true, func(hr, env uintptr) uintptr {
		if hrErr(hr, "CreateEnvironment") != nil || env == 0 {
			fatal("Không khởi động được WebView2.")
			return 0
		}
		comCall(env, 1)
		ctrlDone := newHandler(true, func(hr, ctrl uintptr) uintptr {
			if hrErr(hr, "CreateController") != nil || ctrl == 0 {
				fatal("Không khởi động được WebView2.")
				return 0
			}
			comCall(ctrl, 1)
			lchCtrl = ctrl
			var view uintptr
			comCall(ctrl, 25, uintptr(unsafe.Pointer(&view)))
			lchView = view
			var settings uintptr
			comCall(view, 3, uintptr(unsafe.Pointer(&settings)))
			if settings != 0 {
				comCall(settings, 10, 0) // thanh trạng thái
				comCall(settings, 12, 0) // DevTools
				comCall(settings, 14, 0) // menu chuột phải
				comCall(settings, 18, 0) // phóng to bằng Ctrl
			}
			comCall(ctrl, 4, 1) // IsVisible
			lchResize()
			var tok [8]byte
			comCall(view, 34, newHandler(false, func(sender, args uintptr) uintptr { // add_WebMessageReceived
				var p uintptr
				if int32(comCall(args, 5, uintptr(unsafe.Pointer(&p)))) >= 0 {
					lchMsg(wstrFree(p))
				}
				return 0
			}), uintptr(unsafe.Pointer(&tok[0])))
			// z79: trước đây lỗi của bất kỳ tiến trình con nào (vd tiến trình đồ hoạ tự khởi động lại lúc game vừa mở chiếm card đồ hoạ)
			// cũng tải lại cả trang launcher → launcher chớp như tải lại website. Nay chỉ dựng lại trang khi tiến trình vẽ của nó chết thật.
			pfWatchX(view, "launcher", func() {
				comCall(view, 6, uintptr(unsafe.Pointer(u16(html)))) // NavigateToString
			}, func() { // trình duyệt nền của launcher chết hẳn → mở lại launcher 1 lần
				if os.Getenv("VNUT_LCH_RETRY") == "1" {
					logf("launcher: trình duyệt nền lại chết → đóng launcher")
					os.Exit(0)
				}
				if lchWnd != 0 {
					pDestroyWindow.Call(lchWnd) // để bản mở lại không tưởng launcher cũ còn mở
					lchWnd = 0
				}
				if self, err := os.Executable(); err == nil {
					c := exec.Command(self, "--launcher")
					c.Dir = filepath.Dir(self)
					c.Env = append(os.Environ(), "VNUT_LCH_RETRY=1")
					_ = c.Start()
				}
				os.Exit(0)
			})
			comCall(view, 6, uintptr(unsafe.Pointer(u16(html)))) // NavigateToString
			return 0
		})
		comCall(env, 3, lchWnd, ctrlDone) // CreateCoreWebView2Controller
		return 0
	})
	hr, _, _ := syscall.SyscallN(createFn, 1, 0, uintptr(unsafe.Pointer(u16(udf))), 0, envDone)
	return hrErr(hr, "CreateWebViewEnvironment")
}

func lchEval(js string) {
	onUI(func() {
		if lchView != 0 {
			comCall(lchView, 29, uintptr(unsafe.Pointer(u16(js))), newHandler(true, func(a, b uintptr) uintptr { return 0 }))
		}
	})
}

func lchPush(v map[string]any) {
	b, _ := json.Marshal(v)
	lchEval("window.lchSet&&window.lchSet(" + string(b) + ")")
}

var lchStarted bool

var (
	lchPlayed  atomic.Bool
	lchResSeen time.Time
)

// lchMsg chạy trên luồng giao diện (tin nhắn từ trang launcher).
func lchMsg(m string) {
	switch {
	case m == "ready":
		if !lchStarted {
			lchStarted = true
			go lchDataLoop()
		}
	case m == "min":
		pShowWindow.Call(lchWnd, SW_MINIMIZE)
	case m == "close":
		os.Exit(0)
	case m == "drag":
		pReleaseCapture.Call()
		pSendMessageW.Call(lchWnd, 0x00A1, 2, 0) // WM_NCLBUTTONDOWN + HTCAPTION → kéo cửa sổ
	case m == "discord":
		lchOpen(lchDiscord)
	case strings.HasPrefix(m, "play"):
		p := strings.Split(m, ":")
		connect := len(p) > 1 && p[1] == "1"
		minimize := len(p) > 2 && p[2] == "1"
		voice := len(p) < 4 || p[3] != "0"
		go lchPlay(connect, minimize, voice)
	}
}

func lchOpen(target string) {
	pShellExecuteW.Call(0, uintptr(unsafe.Pointer(u16("open"))), uintptr(unsafe.Pointer(u16(target))), 0, 0, SW_SHOWNORMAL)
}

// lchPlay: bật overlay chạy ngầm (nếu chưa chạy) rồi mở The Isle qua Steam.
func lchPlay(connect, minimize, voice bool) {
	if !appRunning(procList()) {
		if self, err := os.Executable(); err == nil {
			cmd := exec.Command(self, "--bg") // z79: chạy ngầm (không tham số thì overlay tưởng người chơi bấm mở app → gọi launcher lên lần nữa)
			cmd.Dir = filepath.Dir(self)
			if err := cmd.Start(); err != nil {
				logf("không bật được overlay: %v", err)
			} else {
				logf("đã bật overlay (pid %d)", cmd.Process.Pid)
			}
		}
	} else {
		logf("overlay đang chạy sẵn")
	}
	lchPlayed.Store(true)
	lchResSeen = time.Now()
	_ = voice // 11/12 (z57): bỏ hẳn bản tự vào server cũ (mượn chuột để bấm)
	// z88: TỰ VÀO SERVER KHÔNG DÙNG CHUỘT / BÀN PHÍM (uiajoin.go). Trước khi mở game: bảo đảm tệp cài đặt của game có dòng bật
	// "trợ năng" (Accessibility.Enable=1) — nhờ nó Windows mới bảo được game tự bấm nút của chính nó.
	if ch, err := uiaCvar(true); err != nil {
		logf("tự vào server: không ghi được cài đặt trợ năng vào Engine.ini của game: %v", err)
	} else if ch {
		logf("tự vào server: đã thêm dòng trợ năng vào Engine.ini của game")
	}
	gusBorderlessLog("trước khi launcher mở game") // z288: game đang đặt chế độ cửa sổ → đổi sẵn thành không viền
	// 9/12: gọi thẳng steam.exe -applaunch (lệnh khởi động chính thức của Steam) → không hiện bảng
	// "Khởi động trò chơi với tùy chọn riêng" như khi mở bằng link steam://. Không tìm thấy steam.exe thì mới dùng link.
	args := []string{"-applaunch", lchAppID}
	if connect {
		args = append(args, "+connect", lchServerIP+":"+lchServerPort)
	}
	if st := lchSteamExe(); st != "" {
		c := exec.Command(st, args...)
		c.Dir = filepath.Dir(st)
		if err := c.Start(); err == nil {
			logf("mở game: %s %v", st, args)
			go c.Wait()
		} else {
			logf("steam.exe lỗi: %v → dùng link", err)
			lchOpen("steam://rungameid/" + lchAppID)
		}
	} else {
		logf("không thấy steam.exe → dùng link")
		lchOpen("steam://rungameid/" + lchAppID)
	}
	lchPush(map[string]any{"msg": "Đang mở The Isle… tới màn hình chính app sẽ tự vào Viet Nam Ultra, đừng bấm gì nhé"})
	lchJoinStart(voice)
	if minimize {
		time.Sleep(4 * time.Second)
		onUI(func() { pShowWindow.Call(lchWnd, SW_MINIMIZE) })
	}
}

// lchJoinStart (z88): chạy tiến trình phụ tự vào server (--uiajoin), báo overlay hiện màn hình chờ + đọc giọng (autojoin.txt),
// và đưa tiến trình của nó lên dòng chữ dưới nút VÀO SERVER.
var lchJoinBusy atomic.Bool

func lchJoinStart(voice bool) {
	if lchJoinBusy.Load() || ujHelperAlive() { // người chơi bấm VÀO SERVER lần nữa khi lượt trước còn đang chạy → để lượt đó làm tiếp
		logf("tự vào server: đang có một lượt chạy rồi")
		return
	}
	self, err := os.Executable()
	if err != nil {
		return
	}
	_ = os.Remove(ajResultFile())
	_ = os.Remove(ujStatusFile())
	_ = os.Remove(ujCancelFile())
	cmd := exec.Command(self, "--uiajoin")
	cmd.Dir = filepath.Dir(self)
	if err := cmd.Start(); err != nil {
		logf("tự vào server: không chạy được tiến trình phụ: %v", err)
		return
	}
	lchJoinBusy.Store(true)
	ajRequest(voice) // overlay: màn hình chờ + giọng đọc
	logf("tự vào server: tiến trình phụ %d", cmd.Process.Pid)
	go func() {
		defer lchJoinBusy.Store(false)
		done := make(chan struct{})
		go func() { _ = cmd.Wait(); close(done) }()
		last := ""
		for {
			select {
			case <-done:
				logf("tự vào server: tiến trình phụ kết thúc (%v)", cmd.ProcessState)
				return // kết quả cuối: lchDataLoop đọc autojoin-result.txt rồi hiện
			case <-time.After(700 * time.Millisecond):
			}
			if b, err := os.ReadFile(ujStatusFile()); err == nil {
				if p := strings.SplitN(string(b), "|", 2); len(p) == 2 && p[1] != last {
					last = p[1]
					lchPush(map[string]any{"msg": last})
				}
			}
		}
	}()
}

/* ---------- số liệu trên launcher ---------- */

type lchNews struct {
	K string `json:"k"`
	T string `json:"t"`
	D string `json:"d"`
}

var lchDefaultNews = []lchNews{
	{"Cập nhật", "Máy chủ đã nâng cấp", "Server chạy mượt hơn, khủng long của bạn được giữ nguyên."},
	{"Hướng dẫn", "Nhấn TAB trong game", "Mở Overlay: thông tin khủng long, đột biến, nhiệm vụ."},
	{"Cộng đồng", "Tham gia Discord", "Nhận tin mới, sự kiện và hỗ trợ khi gặp lỗi."},
}

func lchDataLoop() {
	lchPush(map[string]any{"ver": appVersion, "news": lchDefaultNews})
	cl := &http.Client{Timeout: 8 * time.Second}
	go func() { // tin mới: tệp news.json trên GitHub (sửa tệp là đổi tin, không cần ra bản mới)
		var n []lchNews
		if getJSON(cl, "https://raw.githubusercontent.com/YOUR_GITHUB/YOUR_REPO/main/release/news.json", &n) == nil && len(n) > 0 {
			lchPush(map[string]any{"news": n})
		}
	}()
	var lastOn time.Time
	for i := 0; ; i++ {
		v := map[string]any{}
		pl := procList()
		steam := false
		for _, n := range pl {
			if n == "steam.exe" {
				steam = true
				break
			}
		}
		if !lchPlayed.Load() { // sau khi bấm VÀO SERVER dòng dưới nút dùng để báo tiến trình tự vào server
			v["steam"] = steam
		}
		// z90: launcher đang thu nhỏ (mặc định tự thu nhỏ sau khi bấm VÀO SERVER rồi nằm đó cả buổi) → không ai nhìn số liệu:
		// hỏi Trạm + đo ping 5 phút / lần thay vì 15 giây / lần. Mở lại cửa sổ là cập nhật ngay trong ≤ 15 giây.
		small := lchWnd != 0 && isIconic(lchWnd)
		if (!small && i%3 == 0) || (small && time.Since(lastOn) > 5*time.Minute) {
			lastOn = time.Now()
			var on struct {
				Ok  bool   `json:"ok"`
				N   *int64 `json:"n"`
				Max *int64 `json:"max"`
			}
			if tramGetJSON(cl, "/v1/online", &on) == nil && on.Ok && on.N != nil {
				v["n"], v["max"], v["srv"] = *on.N, on.Max, true
			} else {
				v["n"], v["srv"] = nil, lchPortOpen()
			}
			if ms := lchPing(lchServerIP); ms > 0 {
				v["ping"] = ms
			}
		}
		if fi, err := os.Stat(ajResultFile()); err == nil && lchPlayed.Load() && fi.ModTime().After(lchResSeen) {
			lchResSeen = fi.ModTime()
			b, _ := os.ReadFile(ajResultFile()) // kết quả tự vào server (overlay ghi)
			if p := strings.SplitN(string(b), "|", 2); len(p) == 2 {
				if p[0] == "1" {
					v["msg"] = "Đang vào Viet Nam Ultra. Chúc chơi vui!"
					if p[1] == errUjAlready.Error() {
						v["msg"] = "Bạn đang ở trong Viet Nam Ultra rồi. Chúc chơi vui!"
					}
				} else {
					v["msg"] = "Chưa tự vào được: " + p[1] + ". Trong game: Play → Session Filter: Unofficial → tìm VietNamUltra."
					if p[1] == errUjCancel.Error() {
						v["msg"] = "Bạn đã bấm ESC để tự chọn server. Trong game: Play → Session Filter: Unofficial → tìm VietNamUltra."
					}
				}
			}
		}
		lchPush(v)
		time.Sleep(5 * time.Second)
	}
}

// 7.9.260 (14/12): Trạm chạy trên VPS riêng — gọi thẳng tram.example.com; lỗi thì thử Trạm Cloudflare cũ (chuyển tiếp sang VPS),
// lỗi mạng thì đi đường Cloudflare 60 giây rồi mới thử lại VPS.
const tramVPS, tramCF = "https://tram.example.com", "https://tram.example.com"

var tramBadUntil atomic.Int64

func tramGetJSON(cl *http.Client, path string, out any) error {
	if time.Now().Unix() >= tramBadUntil.Load() {
		err := getJSON(cl, tramVPS+path, out)
		if err == nil {
			return nil
		}
		if !strings.HasPrefix(err.Error(), "http 4") {
			tramBadUntil.Store(time.Now().Unix() + 60)
		}
	}
	return getJSON(cl, tramCF+path, out)
}

func getJSON(cl *http.Client, url string, out any) error {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := cl.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("http %d", resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// lchPortOpen: không lấy được số người → thử cổng RCON (TCP) để biết máy chủ còn sống.
func lchPortOpen() bool {
	c, err := net.DialTimeout("tcp", lchServerIP+":2456", 3*time.Second)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// lchPing: đo ping tới máy chủ (ICMP, không cần quyền admin). 0 = không đo được.
func lchPing(ip string) int {
	p := net.ParseIP(ip).To4()
	if p == nil {
		return 0
	}
	h, _, _ := pIcmpCreateFile.Call()
	if h == 0 || h == ^uintptr(0) {
		return 0
	}
	defer pIcmpCloseHandle.Call(h)
	addr := uint32(p[0]) | uint32(p[1])<<8 | uint32(p[2])<<16 | uint32(p[3])<<24
	data := []byte("vnut")
	reply := make([]byte, 64+len(data))
	best := 0
	for i := 0; i < 3; i++ {
		r, _, _ := pIcmpSendEcho.Call(h, uintptr(addr), uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), 0,
			uintptr(unsafe.Pointer(&reply[0])), uintptr(len(reply)), 2000)
		if r == 0 {
			continue
		}
		status := *(*uint32)(unsafe.Pointer(&reply[4]))
		rtt := int(*(*uint32)(unsafe.Pointer(&reply[8])))
		if status == 0 && (best == 0 || rtt < best) {
			if rtt == 0 {
				rtt = 1
			}
			best = rtt
		}
	}
	if best == 0 { // 16/12: tường lửa VPS chặn ICMP (ping luôn "—") → đo thời gian bắt tay TCP tới cổng 7790 (trạm chuyển tiếp, app nào cũng nối được)
		best = lchTcpPing(ip)
	}
	return best
}

func lchTcpPing(ip string) int {
	best := 0
	for i := 0; i < 3; i++ {
		t0 := time.Now()
		c, err := net.DialTimeout("tcp", ip+":7790", 2*time.Second)
		if err != nil {
			continue
		}
		ms := int(time.Since(t0).Milliseconds())
		c.Close()
		if ms < 1 {
			ms = 1
		}
		if best == 0 || ms < best {
			best = ms
		}
	}
	return best
}

// lchShortcut: tạo lối tắt "Viet Nam Ultra" trên Desktop trỏ tới launcher (mỗi máy 1 lần; người chơi xoá thì không tạo lại).
func lchShortcut() {
	mark := filepath.Join(baseDir, "lch-shortcut.txt")
	self, err := os.Executable()
	if err != nil {
		return
	}
	// 11/12: lối tắt trỏ vào file .exe lúc tạo — file đó bị xoá / đổi chỗ (tải bản mới về chỗ khác) thì lối tắt hỏng, không mở được launcher.
	// Giờ ghi đường dẫn vào dấu; app chạy từ chỗ khác → tạo lại lối tắt trỏ đúng file đang chạy.
	if b, err := os.ReadFile(mark); err == nil && strings.EqualFold(strings.TrimSpace(string(b)), self) {
		return
	}
	q := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
	ps := "$d=[Environment]::GetFolderPath('Desktop');$s=(New-Object -ComObject WScript.Shell).CreateShortcut((Join-Path $d 'Viet Nam Ultra.lnk'));" +
		"$s.TargetPath=" + q(self) + ";$s.Arguments='--launcher';$s.WorkingDirectory=" + q(filepath.Dir(self)) + ";$s.IconLocation=" + q(self+",0") + ";$s.Description='Viet Nam Ultra - vào server';$s.Save()"
	if err := hiddenCmd("powershell", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", ps).Run(); err != nil {
		logf("lối tắt launcher: %v", err)
		return
	}
	_ = os.WriteFile(mark, []byte(self), 0o644)
	logf("đã tạo lối tắt Viet Nam Ultra trên Desktop → %s", self)
}

// lchSteamExe: đường dẫn steam.exe (registry của Steam, rồi thư mục cài mặc định).
func lchSteamExe() string {
	const HKLM, HKCU = uintptr(0x80000002), uintptr(0x80000001)
	cands := []string{
		regString(HKCU, `Software\Valve\Steam`, "SteamExe"),
		filepath.Join(regString(HKCU, `Software\Valve\Steam`, "SteamPath"), "steam.exe"),
		filepath.Join(regString(HKLM, `SOFTWARE\WOW6432Node\Valve\Steam`, "InstallPath"), "steam.exe"),
		filepath.Join(regString(HKLM, `SOFTWARE\Valve\Steam`, "InstallPath"), "steam.exe"),
		`C:\Program Files (x86)\Steam\steam.exe`,
	}
	for _, c := range cands {
		c = filepath.FromSlash(strings.TrimSpace(c))
		if c == "" || c == "steam.exe" {
			continue
		}
		if fi, err := os.Stat(c); err == nil && !fi.IsDir() {
			return c
		}
	}
	return ""
}
