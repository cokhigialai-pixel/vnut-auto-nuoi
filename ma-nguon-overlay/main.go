// VNUT Auto Nuôi — trình khởi chạy cho Windows (dựng lại từ bản 3.9.71, thêm popup TAB).
// Mở your-server.example.com/live trong một cửa sổ Edge riêng (hồ sơ đăng nhập riêng, giữ nguyên
// thư mục dữ liệu của bản cũ để không mất mã kích hoạt / cài đặt), gắn tool Auto Nuôi,
// vẽ khung thông báo trên màn hình game, phím TAB (mở app toàn màn hình, thay cho F4 từ 4.1.0).
package main

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"io"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed tool.js.gz
var toolJSgz []byte // 7.9.72: mã giao diện nén gzip cho exe nhẹ hơn

var toolJS = func() string {
	r, err := gzip.NewReader(bytes.NewReader(toolJSgz))
	if err != nil {
		return ""
	}
	b, _ := io.ReadAll(r)
	return string(b)
}()

const (
	appVersion = "9.22"
	buildTag = "z347" // bản dựng thử (ghi vào nhật ký để phân biệt với bản phát hành cùng số)
	startURL   = "https://your-server.example.com/live"
	appName    = "Overlay Vietnam Ultra"
)

var (
	slot       = 1
	dataDir    string // %LOCALAPPDATA%\VNUTAutoNuoi[\slotN]
	baseDir    string // %LOCALAPPDATA%\VNUTAutoNuoi
	debugPort  int
	logMu      sync.Mutex
	logFile    *os.File
	started    = time.Now()
	browserPID int
)

func logf(format string, a ...any) {
	logMu.Lock()
	defer logMu.Unlock()
	line := time.Now().Format("15:04:05 ") + fmt.Sprintf(format, a...) + "\n"
	if logFile != nil {
		logFile.WriteString(line)
	}
}

func parseSlot() {
	for _, a := range os.Args[1:] {
		if strings.HasPrefix(a, "--slot=") {
			if n, err := strconv.Atoi(a[7:]); err == nil && n >= 1 && n <= 3 {
				slot = n
			}
		}
	}
	debugPort = 39270 + slot
}

func main() {
	if hasArg("--launcher") { // 9/12: cửa sổ launcher (chỉ mở game)
		lchMain()
		return
	}
	if hasArg("--watch") { // trình theo dõi game (tự mở app khi game chạy)
		watchMain()
		return
	}
	if hasArg("--uiajoin") { // z88: tiến trình phụ của launcher — tự vào server không dùng chuột / bàn phím (uiajoin.go)
		uiaJoinMain()
		return
	}
	if hasArg("--uia") || uiaIsLabExe() { // z87: phòng thử tự vào server (xem uia.go) — tiến trình phụ của overlay, hoặc exe "phong-thu" chạy riêng
		uiaMain()
		return
	}
	ensureAdmin()
	pSetPriorityClass.Call(^uintptr(0), 0x8000) // 7.9.192: ABOVE_NORMAL — phím TAB không bị trễ khi game ngốn CPU (GetCurrentProcess() = -1)
	initDPI()
	parseSlot()
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		base, _ = os.UserConfigDir()
	}
	baseDir = filepath.Join(base, "VNUTAutoNuoi")
	dataDir = baseDir
	if slot > 1 {
		dataDir = filepath.Join(baseDir, fmt.Sprintf("slot%d", slot))
	}
	_ = os.MkdirAll(dataDir, 0o755)
	langInit() // 20/12: tiếng Việt / tiếng Anh (i18n.go)

	// 7.3.1: bỏ màn chờ "Đang mở app" lúc khởi động (splashStart) theo yêu cầu
	// 8/12: LẦN ĐẦU CÀI (máy chưa có hồ sơ trình duyệt của app) → hiện khung "đang cài đặt" giữa màn hình, có đếm ngược
	if _, err := os.Stat(filepath.Join(dataDir, "wv")); err != nil && slot == 1 {
		instMode.Store(true)
		instStart = time.Now()
		splashStart()
		logf("cài đặt lần đầu: hiện khung đang cài đặt")
	}

	profile := filepath.Join(dataDir, "profile")
	extDir := filepath.Join(dataDir, "ext")
	_ = os.MkdirAll(profile, 0o755)

	// Một app cho mỗi slot: ghi pid; app cũ thấy pid đổi sẽ tự thoát.
	pidFile := filepath.Join(dataDir, "launcher.pid")
	if b, err := os.ReadFile(pidFile); err == nil {
		if old, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil && old != os.Getpid() && processAlive(old) {
			_ = os.WriteFile(pidFile, []byte(strconv.Itoa(os.Getpid())), 0o644)
			waitProcess(old, 3000) // bản mới (7.5.3+) tự thoát khi thấy pid đổi
			if processAlive(old) && isVnutApp(uint32(old)) {
				oldKillPending = uint32(old) // bản cũ không tự thoát (cùng file / bản ≤ 7.5.2) → tắt sau khi mở log
			}
		}
	}
	_ = os.WriteFile(pidFile, []byte(strconv.Itoa(os.Getpid())), 0o644)
	go pidWatch(pidFile)

	introInit(!introExists(filepath.Join(dataDir, "log.txt")) && !introExists(filepath.Join(dataDir, "log-truoc.txt"))) // z250: bảng giới thiệu Tự động trùng sinh
	runStatePre() // z79: lần chạy trước còn sống tới lúc nào, tắt vì gì (đọc trước khi đổi tên nhật ký)
	_ = os.Rename(filepath.Join(dataDir, "log.txt"), filepath.Join(dataDir, "log-truoc.txt")) // 11/12: giữ nhật ký lần chạy trước (app tự tắt → xem được lý do)
	logFile, _ = os.OpenFile(filepath.Join(dataDir, "log.txt"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o666)
	logf("VNUT Auto Nuoi %s (slot %d) · bản dựng %s · tham số %v", appVersion, slot, buildTag, os.Args[1:])
	runStatePost() // z79: ghi lỗi tắt đột ngột của lần trước vào nhật ký, bật ghi lỗi + nhịp sống cho lần này
	go func() { time.Sleep(3 * time.Second); f5RestoreHidden() }() // 7/12: hiện lại cửa sổ trình duyệt bị bản cũ ẩn nhầm khi bấm TAB
	agStartup() // tự mở / tự tắt theo game
	if oldKillPending != 0 && processAlive(int(oldKillPending)) {
		killVnutPid(oldKillPending, "app cũ cùng slot")
	}
	killOldCopies() // mở bản mới → tắt các bản cũ (file .exe khác) đang chạy

	// bản cũ có thể đã ẩn Taskbar rồi thoát đột ngột → luôn hiện lại Taskbar khi mở app
	tbHidden = true
	setTaskbarHidden(false)
	updaterStartup() // có bản mới đã tải sẵn → cài rồi mở lại
	go uiThread()    // cửa sổ ẩn nhận phím tắt, overlay, popup, khay hệ thống
	go srvWatch()    // 7.7.1: đọc TheIsle.log → khoá app khi đang ở server khác Viet Nam Ultra
	go bdlWatch()    // z288: game đang ở chế độ cửa sổ → tự chuyển sang không viền (borderless.go)
	go updaterLoop()
	go onlineLoop() // 7/12: số người đang chơi trong máy chủ
	go ingameLoop() // 7/12: báo trang đang ở trong game hay không (app chạy ngầm từ lúc mở máy)
	go perfSysLoop() // z211: CPU / RAM của app (cả WebView2) → trang gộp gửi Trạm (đo giật lag máy người chơi)
	go drpcLoop()    // z331: trạng thái "Việt Nam Ultra" trên hồ sơ Discord của người chơi
	go nheCPULoop()  // z212: đang chơi mà CPU cả máy luôn đầy → báo trang bật chế độ máy yếu (khi người chơi để TỰ ĐỘNG)
	go idleLoop() // 6/12: thời gian không bấm phím (thoát hiểm khi treo máy)
	go ajLoop() // z88: màn hình chờ + giọng đọc lúc launcher tự vào server (việc bấm trong game do tiến trình phụ --uiajoin làm, không dùng chuột / bàn phím)
	// z87: phòng thử tự vào server không dùng chuột / bàn phím (uia.go) chạy bằng exe riêng "phong-thu" → overlay không làm gì thêm.
	go gmStartup()
	if slot == 1 {
		go lchShortcut() // 9/12: lối tắt launcher trên Desktop
		// 9/12: người chơi tự bấm mở app (không có tham số, game chưa chạy) → hiện luôn cửa sổ launcher; overlay vẫn chạy ngầm như cũ
		if hasArg("--after-update") || hasArg("--after-crash") {
			// z79: app vừa TỰ mở lại (cập nhật / lỗi). Launcher của lần mở trước vẫn còn nguyên (không còn bị tắt theo) → không mở thêm,
			// không kéo launcher đè lên game. Chỉ mở khi người chơi vừa bấm mở app (--show-launcher) mà chưa có launcher và game chưa chạy.
			if hasArg("--show-launcher") && !launcherOpen() && len(gamePIDs(procList())) == 0 {
				openLauncher()
			}
		} else if len(os.Args) == 1 || hasArg("--show-launcher") { // 11/12: + mở lại sau khi tự cập nhật lúc vừa bấm mở
			if len(gamePIDs(procList())) == 0 {
				openLauncher()
			} else {
				// 11/12: game đang chạy nhưng KHÔNG ở trong server Viet Nam Ultra (sảnh chính, vừa thoát server…) → vẫn mở launcher để vào server
				go func() {
					time.Sleep(2500 * time.Millisecond) // chờ đọc xong nhật ký game (biết đang ở đâu)
					if srvLocked() {
						openLauncher()
					}
				}()
			}
		}
	}

	// Cửa sổ riêng của app (WebView2). Máy không có WebView2 thì mới dùng Edge như bản cũ.
	if os.Getenv("VNUT_EDGE") != "1" {
		// cửa sổ Edge của bản cũ còn mở → đóng để không dùng chung hồ sơ
		if _, err := listTargets(debugPort); err == nil {
			closeBrowser(debugPort)
			time.Sleep(800 * time.Millisecond)
		}
	}
	if os.Getenv("VNUT_EDGE") != "1" && wvRun() {
		return
	}

	browser := findBrowser()
	logf("browser: %q", browser)
	if browser == "" {
		fatal("Không tìm thấy Microsoft Edge hoặc Google Chrome trên máy.\nHãy cài Edge rồi mở lại.")
	}
	if err := writeExtension(extDir); err != nil {
		logf("extension: %v", err)
	}

	// Edge của lần mở trước còn chạy (cùng cổng debug) → đóng để mở lại sạch.
	if _, err := listTargets(debugPort); err == nil {
		logf("edge already running with port: %v", debugPort)
		closeBrowser(debugPort)
		time.Sleep(200 * time.Millisecond)
		for i := 0; i < 30; i++ {
			if _, err := listTargets(debugPort); err != nil {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		logf("previous app browser closed: %v", debugPort)
		time.Sleep(500 * time.Millisecond)
	}
	disableTranslatePref(profile)

	px, py := offscreenPos()
	args := []string{
		fmt.Sprintf("--remote-debugging-port=%d", debugPort),
		"--app=" + startURL,
		"--autoplay-policy=no-user-gesture-required",
		"--user-data-dir=" + profile,
		"--remote-allow-origins=*",
		"--load-extension=" + extDir,
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-features=Translate,TranslateUI,msEdgeTranslate,msTranslate",
		"--disable-translate",
		"--disable-direct-composition",
		"--disable-gpu-compositing",
		"--window-size=800,900",
		fmt.Sprintf("--window-position=%d,%d", px, py),
		"--disable-backgrounding-occluded-windows",
		"--disable-renderer-backgrounding",
		"--disable-background-timer-throttling",
	}
	cmd := exec.Command(browser, args...)
	if err := cmd.Start(); err != nil {
		fatal("Không mở được trình duyệt: " + err.Error())
	}
	browserPID = cmd.Process.Pid
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	keepOffscreen(25 * time.Second)
	revealFallback(25 * time.Second)

	// Theo dõi pid: một app mới cùng slot được mở → app này thoát.
	go func() {
		for {
			time.Sleep(2 * time.Second)
			b, err := os.ReadFile(pidFile)
			if err != nil {
				continue
			}
			if s := strings.TrimSpace(string(b)); s != "" && s != strconv.Itoa(os.Getpid()) {
				logf("another launcher started (pid %s), exiting", s)
				restoreTaskbar()
				os.Exit(0)
			}
		}
	}()

	attached := map[string]bool{}
	var mu sync.Mutex
	portOpen := false
	lastOK := time.Now()
	everInjected := false
	tick := time.NewTicker(700 * time.Millisecond)
	defer tick.Stop()
	for range tick.C {
		targets, err := listTargets(debugPort)
		if err != nil {
			if !portOpen && time.Since(started) > 60*time.Second {
				logf("debug port never opened: %v", err)
				fatal("Không kết nối được tới cửa sổ Edge để gắn tool.\nHãy đóng hết cửa sổ Overlay Vietnam Ultra rồi mở lại app.\n\nNhật ký: " + filepath.Join(dataDir, "log.txt"))
			}
			if portOpen && time.Since(lastOK) > 4*time.Second {
				logf("debug port gone, exiting")
				break
			}
			continue
		}
		if !portOpen {
			portOpen = true
			logf("debug port open after %s", time.Since(started).Round(time.Millisecond))
		}
		lastOK = time.Now()
		pages := 0
		for _, t := range targets {
			if t.Type != "page" || t.WS == "" {
				continue
			}
			pages++
			mu.Lock()
			seen := attached[t.ID]
			attached[t.ID] = true
			mu.Unlock()
			if !seen {
				logf("attach %s %s", t.ID, t.URL)
				go func(t target) {
					err := inject(t)
					logf("session %s ended: %v", t.ID, err)
					mu.Lock()
					delete(attached, t.ID)
					mu.Unlock()
				}(t)
				everInjected = true
			}
		}
		if pages == 0 && isClosed(done) && time.Since(lastOK) > 0 {
			// Edge còn mở cổng nhưng không còn trang → coi như đã đóng
			if everInjected {
				logf("no pages left, exiting")
				break
			}
		}
	}
	saveWindowPos()
	restoreTaskbar()
	trayHide()
}

func isClosed(c chan struct{}) bool {
	select {
	case <-c:
		return true
	default:
		return false
	}
}

func findBrowser() string {
	var cands []string
	for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles", "LOCALAPPDATA"} {
		b := os.Getenv(env)
		if b == "" {
			continue
		}
		cands = append(cands, filepath.Join(b, `Microsoft\Edge\Application\msedge.exe`))
	}
	for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles", "LOCALAPPDATA"} {
		b := os.Getenv(env)
		if b == "" {
			continue
		}
		cands = append(cands, filepath.Join(b, `Google\Chrome\Application\chrome.exe`))
	}
	for _, c := range cands {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	return ""
}
