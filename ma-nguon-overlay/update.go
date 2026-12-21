package main

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// Khoá công khai ký bản cập nhật (khoá mới từ bản 4.0.0).
const updPubB64 = "THAY_BANG_KHOA_CONG_KHAI_CUA_BAN"

// Bản 4.x đọc latest2.json (bản 3.x vẫn đọc latest.json cũ nên không bị lỗi chữ ký).
func mirrors() []string {
	t := fmt.Sprintf("?t=%d", time.Now().Unix()/60)
	return []string{
		"https://tram.example.com/latest2.json" + t,
		"https://raw.githubusercontent.com/YOUR_GITHUB/YOUR_REPO/main/release/latest2.json" + t,
		"https://cdn.jsdelivr.net/gh/YOUR_GITHUB/YOUR_REPO@main/release/latest2.json",
	}
}

type updManifest struct {
	Version string `json:"version"`
	URL     string `json:"url"`
	SHA256  string `json:"sha256"`
	Size    int64  `json:"size"`
	Notes   string `json:"notes"`
	Sig     string `json:"sig"`
}

func (m *updManifest) signedText() string {
	return "VNUTUPD2|" + m.Version + "|" + m.URL + "|" + strings.ToLower(m.SHA256) + "|" + strconv.FormatInt(m.Size, 10) + "|" + m.Notes
}

func (m *updManifest) verify() error {
	pub, err := base64.RawURLEncoding.DecodeString(updPubB64)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return errors.New("chưa cấu hình nơi cập nhật")
	}
	sig, err := base64.RawURLEncoding.DecodeString(m.Sig)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return errors.New("chữ ký sai định dạng")
	}
	if !ed25519.Verify(pub, []byte(m.signedText()), sig) {
		return errors.New("chữ ký không hợp lệ")
	}
	if m.Version == "" || m.URL == "" || len(m.SHA256) != 64 || m.Size <= 0 {
		return errors.New("thông tin bản cập nhật không hợp lệ")
	}
	return nil
}

func verParts(v string) []int {
	var out []int
	for _, p := range strings.Split(strings.TrimPrefix(v, "v"), ".") {
		n, _ := strconv.Atoi(p)
		out = append(out, n)
	}
	return out
}

func verNewer(a, b string) bool { // a > b
	pa, pb := verParts(a), verParts(b)
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var x, y int
		if i < len(pa) {
			x = pa[i]
		}
		if i < len(pb) {
			y = pb[i]
		}
		if x != y {
			return x > y
		}
	}
	return false
}

// 7.9.185: tải qua WinINet của Windows (bỏ net/http + crypto/tls của Go → exe nhẹ hơn ~2 MB).
// Bản cập nhật vẫn được kiểm chữ ký ed25519 + SHA-256 như cũ.
var (
	wininet              = syscall.NewLazyDLL("wininet.dll")
	pInternetOpenW       = wininet.NewProc("InternetOpenW")
	pInternetOpenUrlW    = wininet.NewProc("InternetOpenUrlW")
	pInternetReadFile    = wininet.NewProc("InternetReadFile")
	pInternetCloseHandle = wininet.NewProc("InternetCloseHandle")
	pInternetSetOptionW  = wininet.NewProc("InternetSetOptionW")
	pHttpQueryInfoW      = wininet.NewProc("HttpQueryInfoW")
)

func getURL(u string, max int64) ([]byte, error) {
	hi, _, e1 := pInternetOpenW.Call(uintptr(unsafe.Pointer(u16("VNUT-AutoNuoi/"+appVersion))), 0, 0, 0, 0)
	if hi == 0 {
		return nil, fmt.Errorf("InternetOpen: %v", e1)
	}
	defer pInternetCloseHandle.Call(hi)
	to := uint32(60000)
	for _, opt := range []uintptr{2, 5, 6} { // CONNECT / SEND / RECEIVE_TIMEOUT
		pInternetSetOptionW.Call(hi, opt, uintptr(unsafe.Pointer(&to)), 4)
	}
	hdr := "Cache-Control: no-cache\r\n"
	const flags = 0x80000000 | 0x04000000 | 0x00000100 // RELOAD | NO_CACHE_WRITE | PRAGMA_NOCACHE
	hu, _, e2 := pInternetOpenUrlW.Call(hi, uintptr(unsafe.Pointer(u16(u))), uintptr(unsafe.Pointer(u16(hdr))), uintptr(len(hdr)), flags, 0)
	if hu == 0 {
		return nil, fmt.Errorf("tải %s: %v", u, e2)
	}
	defer pInternetCloseHandle.Call(hu)
	var code, sz uint32 = 0, 4
	if r, _, _ := pHttpQueryInfoW.Call(hu, 19|0x20000000, uintptr(unsafe.Pointer(&code)), uintptr(unsafe.Pointer(&sz)), 0); r != 0 && code != 200 { // STATUS_CODE | FLAG_NUMBER
		return nil, fmt.Errorf("HTTP %d", code)
	}
	var out []byte
	buf := make([]byte, 64<<10)
	for int64(len(out)) < max {
		var n uint32
		if r, _, e3 := pInternetReadFile.Call(hu, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(unsafe.Pointer(&n))); r == 0 {
			return nil, fmt.Errorf("đọc %s: %v", u, e3)
		}
		if n == 0 {
			break
		}
		out = append(out, buf[:n]...)
	}
	if int64(len(out)) > max {
		out = out[:max]
	}
	return out, nil
}

func fetchManifest() (*updManifest, error) {
	var last error
	for _, u := range mirrors() {
		b, err := getURL(u, 1<<16)
		if err != nil {
			last = err
			logf("update manifest %s: %v", u, err)
			continue
		}
		var m updManifest
		if err := json.Unmarshal(b, &m); err != nil {
			last = err
			continue
		}
		if err := m.verify(); err != nil {
			last = err
			logf("update manifest %s: %v", u, err)
			continue
		}
		return &m, nil
	}
	if last == nil {
		last = errors.New("không có nguồn cập nhật")
	}
	return nil, last
}

// Tải file zip (thử thêm bản sao trên jsDelivr nếu GitHub lỗi), kiểm tra SHA-256, lấy exe bên trong.
func downloadUpdate(m *updManifest) (string, error) {
	urls := []string{m.URL}
	if strings.HasPrefix(m.URL, "https://raw.githubusercontent.com/YOUR_GITHUB/YOUR_REPO/main/") {
		urls = append(urls, "https://cdn.jsdelivr.net/gh/YOUR_GITHUB/YOUR_REPO@main/"+strings.TrimPrefix(m.URL, "https://raw.githubusercontent.com/YOUR_GITHUB/YOUR_REPO/main/"))
	}
	var last error
	for _, u := range urls {
		b, err := getURL(u, 64<<20)
		if err != nil {
			last = err
			logf("update download %s: %v", u, err)
			continue
		}
		sum := sha256.Sum256(b)
		if int64(len(b)) != m.Size || hex.EncodeToString(sum[:]) != strings.ToLower(m.SHA256) {
			last = errors.New("file tải về không khớp (sai kích thước / SHA-256)")
			continue
		}
		exe, err := unzipExe(b)
		if err != nil {
			return "", err
		}
		p := filepath.Join(dataDir, "update-"+m.Version+".exe")
		if err := os.WriteFile(p, exe, 0o755); err != nil {
			return "", fmt.Errorf("không ghi được file exe mới: %w", err)
		}
		_ = os.WriteFile(p+".json", mustJSON(m), 0o644)
		logf("update %s downloaded", m.Version)
		return p, nil
	}
	return "", last
}

func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }

func unzipExe(b []byte) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return nil, err
	}
	for _, f := range zr.File {
		if strings.HasSuffix(strings.ToLower(f.Name), ".exe") {
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			defer rc.Close()
			return io.ReadAll(io.LimitReader(rc, 64<<20))
		}
	}
	return nil, errors.New("trong file .zip không có exe")
}

/* ---------- Trạng thái cập nhật gửi cho tool ---------- */

var upd struct {
	sync.Mutex
	man        *updManifest
	staged     string
	required   bool
	ready      bool
	installing bool
	err        string
	skipped    bool
}

func updateNotifyJS() {
	upd.Lock()
	if upd.man == nil || upd.skipped {
		upd.Unlock()
		return
	}
	st := map[string]any{"ver": upd.man.Version, "cur": appVersion, "notes": upd.man.Notes, "required": upd.required,
		"ready": upd.ready, "installing": upd.installing, "err": upd.err}
	upd.Unlock()
	evalApp("window.__vnutUpdState && window.__vnutUpdState(" + jsStr(st) + ")")
	updGamePop(st)
}

// 7.9.119: báo cập nhật bằng popup ngay trên màn hình game (không phải mở app mới thấy)
var updPopLast string

func updGamePop(st map[string]any) {
	ver, _ := st["ver"].(string)
	ready, _ := st["ready"].(bool)
	inst, _ := st["installing"].(bool)
	errS, _ := st["err"].(string)
	// 7.9.159: mở app gặp bản mới → popup "ĐANG CẬP NHẬT" đứng trên màn hình game suốt lúc tải + cài (app tự tắt, mở lại)
	m := hostMsg{Title: "ĐANG CẬP NHẬT APP · BẢN " + ver, Kind: "info", Sec: 45}
	switch {
	case errS != "":
		m.Title, m.Kind, m.Line, m.Sec = "CẬP NHẬT APP "+ver, "bad", "Không tải được bản mới · mở lại app để thử", 12
	case inst && ready:
		m.Line, m.Sec = "Đang cài bản mới · app sẽ tự tắt rồi mở lại sau vài giây, không cần bấm gì", 30
	case inst:
		m.Line = "Đang tải bản mới · tải xong app tự cài và mở lại, không cần bấm gì"
	default:
		m.Title, m.Line, m.Sec = "CÓ BẢN CẬP NHẬT "+ver, "Có bản mới · mở app để cập nhật", 12
	}
	key := ver + "|" + m.Line
	if key == updPopLast {
		return
	}
	updPopLast = key
	popupShow(m)
}

func updateResend() { updateNotifyJS() }

func updateSkip() {
	upd.Lock()
	upd.skipped = true
	upd.Unlock()
}

func fetchAndStage(required bool) { fetchAndStageQ(required, false) }

// fetchAndStageQ: quiet = kiểm tra định kỳ trong lúc đang dùng → chỉ tải sẵn, KHÔNG hiện thông báo
// (bản đã tải sẵn sẽ tự cài ở lần mở app sau; thông báo cập nhật chỉ hiện lúc vừa mở app).
func fetchAndStageQ(required, quiet bool) {
	m, err := fetchManifest()
	if err != nil {
		logf("update check: %v", err)
		return
	}
	if !verNewer(m.Version, appVersion) {
		logf("update: up to date (%s, latest %s)", appVersion, m.Version)
		return
	}
	upd.Lock()
	if upd.man != nil && upd.man.Version == m.Version && (upd.ready || upd.installing) {
		upd.Unlock()
		return
	}
	upd.man, upd.required, upd.ready, upd.err, upd.skipped = m, required || upd.required, false, "", false
	upd.installing = true // 7.9.109: có bản mới → tự tải + cài + mở lại, không cần bấm (7.9.186: cả lúc đang dùng app)
	if quiet {
		upd.skipped = true // không hiện màn hình cập nhật to trong app — chỉ báo popup trên màn hình game
	}
	upd.Unlock()
	updateNotifyJS()
	p, err := downloadUpdate(m)
	upd.Lock()
	if err != nil {
		upd.err = err.Error()
	} else {
		upd.staged, upd.ready = p, true
	}
	inst := upd.installing && upd.ready
	ok := upd.ready
	upd.Unlock()
	updateNotifyJS()
	// 7.9.120: bản mới phát hiện lúc đang chơi → báo ngay trên màn hình game
	// 7.9.186: bản mới phát hiện lúc đang dùng → báo trên màn hình game rồi tự cài + mở lại; tự động nuôi đang bật thì vẫn bật sau khi mở lại
	if quiet {
		mm := hostMsg{Title: "CÓ BẢN CẬP NHẬT " + m.Version, Kind: "info", Sec: 15}
		if ok {
			mm.Line = "App sẽ tự cài khi bạn ra menu hoặc tắt game · tự động nuôi giữ nguyên"
		} else {
			mm.Kind, mm.Line = "bad", "Có bản mới nhưng tải lỗi · mở lại app để thử"
		}
		if k := m.Version + "|" + mm.Line; k != updPopLast {
			updPopLast = k
			popupShow(mm)
		}
	}
	if inst {
		if quiet {
			time.Sleep(4 * time.Second) // để người chơi kịp đọc popup
			// 11/12: đang ở trong đảo thì KHÔNG cài ngay (app tắt rồi mở lại giữa trận) → chờ ra menu / tắt game / tắt app
			for srvInWorld() && !lifeDead() {
				time.Sleep(15 * time.Second)
			}
		}
		installAndRestart()
	}
}

func updateNow() {
	upd.Lock()
	if upd.man == nil {
		upd.Unlock()
		return
	}
	upd.installing = true
	ready := upd.ready
	failed := upd.err != ""
	upd.err = ""
	upd.Unlock()
	updateNotifyJS()
	if ready {
		installAndRestart()
	} else if failed {
		go fetchAndStage(true)
	}
}

func copyFile(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, b, 0o755)
}

// installAndRestart: thay exe đang chạy bằng bản mới rồi mở lại app.
func installAndRestart() {
	upd.Lock()
	p := upd.staged
	upd.Unlock()
	exe, err := os.Executable()
	if err != nil || p == "" {
		return
	}
	old := exe + ".old"
	if os.Remove(old) != nil {
		if _, e := os.Stat(old); e == nil { // z79: file .old của lần cập nhật trước còn bị giữ (launcher cũ vẫn mở) → dùng tên khác, không để cập nhật hỏng
			old = exe + ".old" + strconv.FormatInt(time.Now().Unix()%100000, 10)
		}
	}
	if err := os.Rename(exe, old); err != nil {
		logf("update install: %v", err)
		upd.Lock()
		upd.installing, upd.err = false, "Không cài được: không đổi tên được file exe cũ: "+err.Error()
		upd.Unlock()
		updateNotifyJS()
		return
	}
	if err := copyFile(p, exe); err != nil {
		_ = os.Rename(old, exe)
		upd.Lock()
		upd.installing, upd.err = false, "Không cài được: "+err.Error()
		upd.Unlock()
		updateNotifyJS()
		return
	}
	_ = os.Remove(p)
	_ = os.Remove(p + ".json")
	upd.Lock()
	newVer := ""
	if upd.man != nil {
		newVer = upd.man.Version
	}
	upd.Unlock()
	_ = os.WriteFile(filepath.Join(dataDir, "updated.json"), mustJSON(map[string]any{"from": appVersion, "to": newVer, "at": time.Now().Unix()}), 0o644)
	if isRevealed() { // app đã chạy (không phải lúc vừa khởi động) → để người chơi kịp thấy popup "đang cài"
		time.Sleep(1500 * time.Millisecond)
	}
	logf("update installed → restarting %s", exe)
	exitNote("cập nhật")
	saveWindowPos()
	closeBrowser(debugPort)
	restoreTaskbar()
	trayHide()
	args := []string{}
	for _, a := range os.Args[1:] {
		if a != "--after-update" && a != "--show-launcher" && a != "--after-crash" {
			args = append(args, a)
		}
	}
	// 11/12: người chơi vừa bấm mở app (không tham số) mà app tự cập nhật ngay lúc mở → bản mới vẫn phải hiện launcher
	// (trước đây mở lại bằng "--after-update" nên launcher không hiện — người tải app bản cũ về bấm mở thì không thấy gì)
	if (len(os.Args) == 1 || hasArg("--show-launcher")) && time.Since(procStart) < 3*time.Minute {
		args = append(args, "--show-launcher")
	}
	c := exec.Command(exe, append(args, "--after-update")...)
	_ = c.Start()
	os.Exit(0)
}

var procStart = time.Now() // 11/12: lúc tiến trình này bắt đầu

// updaterStartup: dọn bản cũ; có bản đã tải sẵn → cài luôn; rồi kiểm tra định kỳ.
func updaterStartup() {
	if exe, err := os.Executable(); err == nil {
		_ = os.Remove(exe + ".old")
		if ms, _ := filepath.Glob(exe + ".old*"); len(ms) > 0 { // z79: các bản .old tên khác (còn bị launcher cũ giữ thì lần sau xoá)
			for _, m := range ms {
				_ = os.Remove(m)
			}
		}
	}
	if ms, _ := filepath.Glob(filepath.Join(dataDir, "update-*.exe")); len(ms) > 0 {
		for _, p := range ms {
			var m updManifest
			b, err := os.ReadFile(p + ".json")
			if err == nil && json.Unmarshal(b, &m) == nil && m.verify() == nil && verNewer(m.Version, appVersion) {
				upd.Lock()
				upd.man, upd.staged, upd.ready, upd.required, upd.installing = &m, p, true, true, true
				upd.Unlock()
				logf("update: có bản đã tải sẵn %s → cài sau khi hiện popup", m.Version)
				updStaged = true // 7.9.159: chờ giao diện sẵn sàng, hiện popup "ĐANG CẬP NHẬT" trên màn hình game rồi mới cài
				return
			}
			_ = os.Remove(p)
			_ = os.Remove(p + ".json")
		}
	}
}

// justUpdated: app vừa được tự cập nhật mở lại (cờ --after-update, hoặc bản cũ chỉ để lại updated.json mới ghi) → không hiện popup "ĐANG MỞ ỨNG DỤNG" / giọng chào.
func justUpdated() bool {
	if hasArg("--after-update") {
		return true
	}
	b, err := os.ReadFile(filepath.Join(dataDir, "updated.json"))
	if err != nil {
		return false
	}
	var d struct {
		To string `json:"to"`
		At int64  `json:"at"`
	}
	return json.Unmarshal(b, &d) == nil && d.To == appVersion && time.Since(time.Unix(d.At, 0)) < 3*time.Minute
}

// updDonePop: app vừa tự cập nhật xong (bản cũ ghi dấu updated.json trước khi mở lại) → báo trên màn hình game.
func updDonePop() {
	f := filepath.Join(dataDir, "updated.json")
	b, err := os.ReadFile(f)
	if err != nil {
		return
	}
	_ = os.Remove(f)
	var d struct {
		From string `json:"from"`
		To   string `json:"to"`
		At   int64  `json:"at"`
	}
	if json.Unmarshal(b, &d) != nil || d.To != appVersion || time.Since(time.Unix(d.At, 0)) > 10*time.Minute {
		return
	}
	line := "Overlay Vietnam Ultra đã lên bản " + appVersion
	if d.From != "" {
		line += " (từ bản " + d.From + ")"
	}
	logf("update: vừa cập nhật %s → %s", d.From, appVersion)
	popupShow(hostMsg{Title: "ĐÃ CẬP NHẬT APP XONG", Line: line + " · dùng tiếp bình thường", Kind: "ok", Sec: 10})
}

var updStaged bool

func updaterLoop() {
	time.Sleep(3 * time.Second)
	updDonePop()
	if updStaged {
		updateNotifyJS() // popup "ĐANG CẬP NHẬT · đang cài bản mới"
		time.Sleep(500 * time.Millisecond)
		installAndRestart()
	}
	fetchAndStage(true)
	for {
		time.Sleep(5 * time.Minute)
		fetchAndStageQ(false, true)
	}
}
