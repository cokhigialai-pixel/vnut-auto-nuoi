package main

// Tự mở / tự tắt theo game (7.2.7)
//
//   - App (slot 1) ghi đường dẫn file .exe đang chạy vào app_path.txt.
//   - Bật tính năng → chép app sang VNUT-GameWatch.exe, tạo tác vụ Windows (chạy khi đăng nhập, quyền cao nhất)
//     chạy "VNUT-GameWatch.exe --watch" và chạy luôn trình theo dõi đó.
//   - Trình theo dõi (--watch): rất nhẹ, không giao diện; cứ 3 giây xem game có chạy không →
//     game bật mà app chưa chạy thì mở app (đã có quyền cao nhất nên không hỏi UAC).
//   - App: đã thấy game rồi game tắt quá 60 giây → tự thoát.
//   - Người chơi tự đóng app khi game còn chạy → không tự mở lại cho tới lần bật game sau.
//   - Tắt tính năng → xoá tác vụ, tắt trình theo dõi.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

const watchTask = "VNUT Auto Nuoi - tu mo theo game"
const watchExeName = "VNUT-GameWatch.exe"

var pCreateMutexW = kernel32.NewProc("CreateMutexW")

func agWatchExe() string { return filepath.Join(baseDir, watchExeName) }
func agPathFile() string { return filepath.Join(baseDir, "app_path.txt") }
func agOffFile() string  { return filepath.Join(baseDir, "autogame.off") }
func agQuitFile() string { return filepath.Join(baseDir, "userquit.txt") }

func hasArg(a string) bool {
	for _, x := range os.Args[1:] {
		if x == a {
			return true
		}
	}
	return false
}

// procList: (pid, tên file exe viết thường) của mọi tiến trình đang chạy.
func procList() map[uint32]string {
	out := map[uint32]string{}
	snap, _, _ := pCreateToolhelp32Snapshot.Call(0x2, 0) // TH32CS_SNAPPROCESS
	if snap == 0 || snap == ^uintptr(0) {
		return out
	}
	defer pCloseHandle.Call(snap)
	var pe processEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	for r, _, _ := pProcess32FirstW.Call(snap, uintptr(unsafe.Pointer(&pe))); r != 0; r, _, _ = pProcess32NextW.Call(snap, uintptr(unsafe.Pointer(&pe))) {
		out[pe.ProcessID] = strings.ToLower(syscall.UTF16ToString(pe.ExeFile[:]))
	}
	return out
}

// gamePIDs: các tiến trình game The Isle đang chạy.
func gamePIDs(pl map[uint32]string) []uint32 {
	var g []uint32
	for pid, n := range pl {
		if strings.Contains(n, "theisle") {
			g = append(g, pid)
		}
	}
	return g
}

// appRunning: app chính (slot 1) đang chạy?
func appRunning(pl map[uint32]string) bool {
	b, err := os.ReadFile(filepath.Join(baseDir, "launcher.pid"))
	if err != nil {
		return false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || pid <= 0 {
		return false
	}
	n, ok := pl[uint32(pid)]
	if !ok {
		return false
	}
	if vnutNameOK(n) {
		return true
	}
	// 13/12: tên file lạ nhưng app vẫn ghi nhịp sống (alive.txt, 20 giây/lần) → vẫn là app đang chạy
	if fi, err := os.Stat(filepath.Join(baseDir, "alive.txt")); err == nil && time.Since(fi.ModTime()) < 70*time.Second && n != strings.ToLower(watchExeName) {
		return true
	}
	return false
}

// vnutNameOK: tên file exe này là app VNUT? 13/12: trước đây chỉ nhận tên có chữ "autonuoi" → người chơi đổi tên file
// (VNUT-Launcher.exe…) thì trình theo dõi tưởng app chưa chạy, cứ 1 phút mở 1 app mới đè lên → app đang mở bị tắt liên tục.
// Giờ nhận thêm: trùng tên file app đã ghi trong app_path.txt, hoặc trùng tên file của chính tiến trình này.
func vnutNameOK(n string) bool {
	n = strings.ToLower(strings.TrimSpace(n))
	if n == "" || n == strings.ToLower(watchExeName) {
		return false
	}
	if c := strings.NewReplacer("-", "", "_", "", " ", "").Replace(n); strings.HasPrefix(c, "vnut") && (strings.Contains(c, "autonuoi") || strings.Contains(c, "launcher")) {
		return true // 13/12: từ 7.9.256 file app tên VNUT-Launcher.exe
	}
	if b, err := os.ReadFile(agPathFile()); err == nil {
		if p := strings.TrimSpace(string(b)); p != "" && strings.EqualFold(n, filepath.Base(p)) {
			return true
		}
	}
	if exe, err := os.Executable(); err == nil && strings.EqualFold(n, filepath.Base(exe)) {
		return true
	}
	return false
}

func hiddenCmd(name string, args ...string) *exec.Cmd {
	c := exec.Command(name, args...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	return c
}

/* ---------------- Trình theo dõi (--watch) ---------------- */

func watchMain() {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		base, _ = os.UserConfigDir()
	}
	baseDir = filepath.Join(base, "VNUTAutoNuoi")
	dataDir = baseDir
	_ = os.MkdirAll(baseDir, 0o755)
	// mỗi máy chỉ một trình theo dõi
	h, _, err := pCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(u16("Local\\VNUTGameWatch"))))
	if h == 0 || err == syscall.Errno(183) { // ERROR_ALREADY_EXISTS
		return
	}
	logFile, _ = os.OpenFile(filepath.Join(baseDir, "watch-log.txt"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o666)
	logf("trình theo dõi game %s · quyền cao: %v", appVersion, isAdmin())
	var lastLaunch time.Time
	missing := false
	bootDone := false // 7/12: mở máy → chạy app ngầm luôn (chưa cần bật game) để vào game nhấn TAB là có sẵn mọi thứ
	for {
		if _, err := os.Stat(agOffFile()); err == nil {
			logf("tính năng tự mở theo game đã tắt → thoát")
			return
		}
		pl := procList()
		gp := gamePIDs(pl)
		if !bootDone {
			bootDone = true
			if !appRunning(pl) {
				if b, _ := os.ReadFile(agPathFile()); len(strings.TrimSpace(string(b))) > 0 {
					path := strings.TrimSpace(string(b))
					if _, err := os.Stat(path); err == nil {
						c := exec.Command(path, "--bg")
						c.Dir = filepath.Dir(path)
						if err := c.Start(); err == nil {
							logf("mở máy → chạy app ngầm %s (pid %d)", path, c.Process.Pid)
							go c.Wait()
							lastLaunch = time.Now()
						}
					}
				}
			}
		}
		if len(gp) == 0 {
			_ = os.Remove(agQuitFile()) // game tắt → lần bật game sau lại tự mở app
		} else if !appRunning(pl) && time.Since(lastLaunch) > 60*time.Second && !userQuitFor(gp) {
			b, _ := os.ReadFile(agPathFile())
			path := strings.TrimSpace(string(b))
			if path == "" {
				if !missing {
					logf("chưa biết app nằm ở đâu (chưa mở app lần nào)")
				}
				missing = true
			} else if _, err := os.Stat(path); err != nil {
				if !missing {
					logf("không thấy file app %s (đã bị xoá?) — mở bản mới 1 lần để cập nhật", path)
				}
				missing = true
			} else {
				missing = false
				c := exec.Command(path)
				c.Dir = filepath.Dir(path)
				if err := c.Start(); err != nil {
					logf("mở app lỗi: %v", err)
				} else {
					logf("game đang chạy → mở app %s (pid %d)", path, c.Process.Pid)
					go c.Wait()
				}
				lastLaunch = time.Now()
			}
		}
		time.Sleep(3 * time.Second)
	}
}

// userQuitFor: người chơi đã tự đóng app trong lúc một trong các game này đang chạy.
func userQuitFor(gp []uint32) bool {
	b, err := os.ReadFile(agQuitFile())
	if err != nil {
		return false
	}
	for _, f := range strings.Fields(string(b)) {
		for _, p := range gp {
			if f == strconv.Itoa(int(p)) {
				return true
			}
		}
	}
	return false
}

/* ---------------- Phía app ---------------- */

var agState struct {
	sync.Mutex
	on       bool
	known    bool // đã nhận cài đặt từ giao diện
	seen     bool // đã thấy game chạy
	goneAt   time.Time
	quitting bool
}

// agStartup: app slot 1 ghi lại đường dẫn của mình (trình theo dõi dùng để mở app).
func agStartup() {
	if slot != 1 || hasArg("--watch") {
		return
	}
	if exe, err := os.Executable(); err == nil {
		if p, e := filepath.EvalSymlinks(exe); e == nil {
			exe = p
		}
		if !strings.EqualFold(filepath.Base(exe), watchExeName) {
			_ = os.WriteFile(agPathFile(), []byte(exe), 0o644)
		}
	}
	go agLoop()
	go func() { time.Sleep(4 * time.Second); agSet(true) }() // 7.3.5: luôn bật cho cả app (không còn nút gạt)
}

// agSet: giao diện bật/tắt tính năng (gửi lúc mở app và mỗi lần đổi).
func agSet(on bool) {
	if slot != 1 {
		return
	}
	agState.Lock()
	changed := !agState.known || agState.on != on
	agState.on, agState.known = on, true
	agState.Unlock()
	if !changed {
		return
	}
	if on {
		_ = os.Remove(agOffFile())
		agInstall()
	} else {
		_ = os.WriteFile(agOffFile(), []byte("off"), 0o644)
		agUninstall()
	}
}

func killWatchers() {
	for pid, n := range procList() {
		if n == strings.ToLower(watchExeName) {
			hp, _, _ := pOpenProcess.Call(0x0001|0x00100000, 0, uintptr(pid))
			if hp != 0 {
				pTerminateProcess.Call(hp, 0)
				pWaitForSingleObject.Call(hp, 2000)
				pCloseHandle.Call(hp)
			}
		}
	}
}

func agInstall() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	dst := agWatchExe()
	si, e1 := os.Stat(exe)
	di, e2 := os.Stat(dst)
	if e1 == nil && (e2 != nil || si.Size() != di.Size()) && !strings.EqualFold(exe, dst) {
		killWatchers() // bản theo dõi cũ đang chạy thì file bị khoá → tắt rồi chép bản mới
		b, err := os.ReadFile(exe)
		if err == nil {
			err = os.WriteFile(dst, b, 0o755)
		}
		if err != nil {
			logf("tự mở theo game: không chép được trình theo dõi: %v", err)
		}
	}
	out, err := agCreateTask(dst)
	if err != nil {
		logf("tự mở theo game: tạo tác vụ Windows lỗi: %v %s", err, strings.TrimSpace(string(out)))
	} else {
		logf("tự mở theo game: đã bật (tác vụ khi đăng nhập Windows)")
	}
	if !watcherRunning() {
		if err := hiddenCmd(dst, "--watch").Start(); err != nil {
			logf("tự mở theo game: chạy trình theo dõi lỗi: %v", err)
		}
	}
}

// agCreateTask: tác vụ Windows chạy trình theo dõi khi đăng nhập, quyền cao nhất, không giới hạn thời gian,
// chạy cả khi dùng pin (tạo bằng schtasks /TR thường bị dừng sau 3 ngày / không chạy khi dùng pin).
func agCreateTask(dst string) ([]byte, error) {
	user := os.Getenv("USERNAME")
	if d := os.Getenv("USERDOMAIN"); d != "" && user != "" {
		user = d + "\\" + user
	}
	esc := func(t string) string {
		r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\"", "&quot;")
		return r.Replace(t)
	}
	uid := ""
	if user != "" {
		uid = "<UserId>" + esc(user) + "</UserId>"
	}
	x := `<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
<RegistrationInfo><Description>VNUT Auto Nuoi: tu mo app khi game The Isle chay</Description></RegistrationInfo>
<Triggers><LogonTrigger><Enabled>true</Enabled>` + uid + `</LogonTrigger></Triggers>
<Principals><Principal id="Author">` + uid + `<LogonType>InteractiveToken</LogonType><RunLevel>HighestAvailable</RunLevel></Principal></Principals>
<Settings><MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy><DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries><StopIfGoingOnBatteries>false</StopIfGoingOnBatteries><AllowHardTerminate>true</AllowHardTerminate><StartWhenAvailable>false</StartWhenAvailable><RunOnlyIfNetworkAvailable>false</RunOnlyIfNetworkAvailable><IdleSettings><StopOnIdleEnd>false</StopOnIdleEnd><RestartOnIdle>false</RestartOnIdle></IdleSettings><AllowStartOnDemand>true</AllowStartOnDemand><Enabled>true</Enabled><Hidden>false</Hidden><RunOnlyIfIdle>false</RunOnlyIfIdle><WakeToRun>false</WakeToRun><ExecutionTimeLimit>PT0S</ExecutionTimeLimit><Priority>7</Priority></Settings>
<Actions Context="Author"><Exec><Command>` + esc(dst) + `</Command><Arguments>--watch</Arguments></Exec></Actions>
</Task>`
	u := utf16.Encode([]rune(x))
	b := make([]byte, 2+2*len(u))
	b[0], b[1] = 0xFF, 0xFE // BOM UTF-16LE
	for i, c := range u {
		b[2+2*i], b[3+2*i] = byte(c), byte(c>>8)
	}
	f := filepath.Join(baseDir, "watch-task.xml")
	if err := os.WriteFile(f, b, 0o644); err != nil {
		return nil, err
	}
	defer os.Remove(f)
	return hiddenCmd("schtasks", "/Create", "/F", "/TN", watchTask, "/XML", f).CombinedOutput()
}

func watcherRunning() bool {
	for _, n := range procList() {
		if n == strings.ToLower(watchExeName) {
			return true
		}
	}
	return false
}

func agUninstall() {
	_, _ = hiddenCmd("schtasks", "/Delete", "/F", "/TN", watchTask).CombinedOutput()
	killWatchers()
	logf("tự mở theo game: đã tắt")
}

// agUserQuit: người chơi tự đóng app → ghi lại game đang chạy để trình theo dõi không mở lại ngay.
func agUserQuit() {
	if slot != 1 {
		return
	}
	agState.Lock()
	q := agState.quitting
	agState.Unlock()
	if q {
		return
	}
	gp := gamePIDs(procList())
	if len(gp) == 0 {
		return
	}
	s := make([]string, len(gp))
	for i, p := range gp {
		s[i] = strconv.Itoa(int(p))
	}
	_ = os.WriteFile(agQuitFile(), []byte(strings.Join(s, " ")), 0o644)
}

// agLoop: đã thấy game rồi game tắt quá 60 giây → app tự thoát (chờ nếu người chơi đang dùng app).
const keepBg = true

func agLoop() {
	for {
		time.Sleep(3 * time.Second)
		agState.Lock()
		on := agState.on && agState.known
		agState.Unlock()
		running := len(gamePIDs(procList())) > 0
		agState.Lock()
		if running {
			agState.seen = true
			agState.goneAt = time.Time{}
		} else if agState.seen && agState.goneAt.IsZero() {
			agState.goneAt = time.Now()
		}
		gone := agState.goneAt
		agState.Unlock()
		if keepBg || !on || gone.IsZero() || time.Since(gone) < 60*time.Second { // 7/12: luôn chạy ngầm, không tự tắt khi tắt game
			continue
		}
		if h := findAppWindow(); h != 0 && foreground() == h && isVisible(h) {
			continue // người chơi đang dùng app → để yên, chờ lúc khác
		}
		logf("tự tắt: game đã tắt hơn 60 giây")
		agState.Lock()
		agState.quitting = true
		agState.Unlock()
		appQuit()
	}
}
