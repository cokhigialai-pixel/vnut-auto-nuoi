package main

// 7.7.1: App chỉ hoạt động trong server Viet Nam Ultra.
// Đọc nhật ký của game (%LOCALAPPDATA%\TheIsle\Saved\Logs\TheIsle.log) để biết đang ở server nào:
//   - game tắt / đang ở menu, danh sách server → cho dùng bình thường
//   - đang vào / đang ở server Viet Nam Ultra   → cho dùng
//   - đang vào / đang ở server khác (IP khác)   → khoá toàn bộ app (kể cả chủ)
// Chỉ khoá khi chắc chắn là IP của server khác; địa chỉ lạ không phải IP (P2P, tên miền lạ) → không khoá.

import (
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// IP server Viet Nam Ultra (lấy từ TheIsle.log của Zeroth: "RemoteAddr: 203.0.113.10:7777").
// Server đổi IP → thêm IP mới vào đây.
var vnutHosts = []string{"203.0.113.10", "203.0.113.10"} // 10/12/2026: chuyển sang VPS riêng 203.0.113.10 (giữ IP XGaming cũ tới khi hết hạn)

type srvLog struct {
	state  string // "" chưa thấy gì / "menu" / "vnut" / "other" / "unknown"
	host   string
	sticky bool // 7.9.127: phiên game này đã vào server khác (hoặc là bản game của launcher server khác) → khoá tới khi tắt game
	world  bool // 7.9.188: đã vào hẳn trong server (đã tải bản đồ chơi: "LoadMap: <ip>/Game/TheIsle/Maps/Game/..."), không phải màn hình chính
}

var (
	reSrvBrowse = regexp.MustCompile(`LogNet: Browse: (\S+)`)
	reSrvLoad   = regexp.MustCompile(`LogLoad: LoadMap: (\S+)`)
	reSrvRemote = regexp.MustCompile(`SendInitialJoin: .*RemoteAddr: ([^\s,]+)`)
	reSrvFail   = regexp.MustCompile(`LogNet: (?:Warning: |Error: )?(?:NetworkFailure|TravelFailure|UPendingNetGame::.*(?:Fail|fail))`)
	reSrvClose  = regexp.MustCompile(`LogNet: (?:Warning: )?UNetConnection::Close: .*RemoteAddr: ([^\s,]+)`)
	reSrvIPv4   = regexp.MustCompile(`^\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3}$`)
	reSrvBase   = regexp.MustCompile(`LogInit: Base Directory: (.+)$`)
	reSrvSeq    = regexp.MustCompile(`[?&]SeqJoinHost=([^?&\s]+)`)
	reSrvIsland = regexp.MustCompile(`isleisland-srv(\d+)`)
	// 7.9.188: bản đồ đang tải — "/Maps/Game/" = bản đồ chơi (trong server), "TitleMap" = màn hình chính
	reSrvWorld = regexp.MustCompile(`/Maps/Game/`)
	// 7.9.186: Steam ID của chính người chơi, game ghi mỗi lần vào server: "LogNet: Browse: <ip>/...?7656119…" / "LoadMap: <ip>/...?7656119…"
	reGameSid = regexp.MustCompile(`(?:LogNet: Browse: |LogLoad: LoadMap: )\S*\?(7656119\d{10})\b`)
	// 7.9.158: mod Synstack trong game ghi mỗi đòn mình đánh trúng con khác: "[FleetDmg] hit seq=.. vk=.. dmg=.."
	reDmgHit = regexp.MustCompile(`^\[(\d{4})\.(\d{2})\.(\d{2})-(\d{2})\.(\d{2})\.(\d{2}):(\d{3})\].*\[FleetDmg\] hit seq=(\d+) vk=(\d+) dmg=([\d.]+)`)
)

// 7.9.162: chết / lấy con mới / dính đòn (đọc từ nhật ký game).
// Web (/api/live) có lúc vẫn báo con cũ còn sống thêm 1–2 phút sau khi chết → khoá combat của con đã chết bị giữ lại.
// Nhật ký game biết ngay: "[FleetDeath] card opened" (chết), "RequestInitialSpawn for <steam>: ... loadSaved=0" (con mới).
var (
	reLogTime   = regexp.MustCompile(`^\[(\d{4})\.(\d{2})\.(\d{2})-(\d{2})\.(\d{2})\.(\d{2}):(\d{3})\]`)
	reLifeSpawn = regexp.MustCompile(`RequestInitialSpawn for (\d+): classPath=\S*?\.BP_([A-Za-z0-9]+)_C loadSaved=(\d)`)
)

var lifeEv struct {
	sync.Mutex
	death int64  // lần chết gần nhất (ms, giờ máy)
	spawn int64  // lần lấy con mới gần nhất (loadSaved=0)
	dmg   int64  // lần gần nhất đánh trúng / bị đánh trúng
	sp    string // loài con mới
	sid   string // Steam ID của tài khoản đang chơi game
	anyCls string // 7/12: loài vừa vào (đọc từ nhật ký game, có ngay lúc spawn)
	anySp int64  // 7/12: lần vào khủng long gần nhất (cả con mới lẫn lấy từ kho / vào lại)
	join  int64  // 7/12: lần vào server gần nhất (chưa chọn khủng long)
	rp    string // 7/12: trạng thái Steam của game: TI_Surviving (đang có khủng long) · TI_Selecting (màn chọn / vừa chết) · TI_Loading · TI_MainMenu
	sent  string
	push  int64
}

func logTimeMs(l string) (int64, bool) {
	m := reLogTime.FindStringSubmatch(l)
	if m == nil {
		return 0, false
	}
	n := func(i int) int { v, _ := strconv.Atoi(m[i]); return v }
	return time.Date(n(1), time.Month(n(2)), n(3), n(4), n(5), n(6), n(7)*1e6, time.UTC).UnixMilli(), true // giờ trong nhật ký game là giờ UTC
}

func lifeJoin(l string) {
	if at, ok := logTimeMs(l); ok {
		lifeEv.Lock()
		if at > lifeEv.join {
			lifeEv.join = at
		}
		lifeEv.Unlock()
	}
}

// lifeDead: 7/12 — chưa có khủng long trên bản đồ: vừa chết, hoặc vừa vào server mà đang ở màn chọn loài / chỉnh màu
// (chưa spawn) → ẩn hết mọi khung trên màn hình game. Có khủng long = đã spawn (hoặc vừa dính / ra đòn) sau lần chết / vào server.
func lifeDead() bool {
	lifeEv.Lock()
	d, s, g, j, rp := lifeEv.death, lifeEv.anySp, lifeEv.dmg, lifeEv.join, lifeEv.rp
	lifeEv.Unlock()
	if rp != "" { // game đã báo trạng thái → tin trạng thái này (chính xác nhất)
		return rp != "TI_Surviving"
	}
	gone := max(d, j)
	return gone > 0 && max(s, g) < gone
}

func lifeLine(l string) {
	at, ok := logTimeMs(l)
	if !ok {
		return
	}
	lifeEv.Lock()
	defer lifeEv.Unlock()
	switch {
	case strings.Contains(l, "[FleetDeath] card opened"):
		if at > lifeEv.death {
			lifeEv.death = at
			if fresh(at) { // 7/12: nhãn F4 động viên (thua trận / chết)
				go aiLblOnDeath(at-lifeEv.dmg < 90000 && lifeEv.dmg > 0)
			}
		}
	case strings.Contains(l, "RequestInitialSpawn for"):
		m := reLifeSpawn.FindStringSubmatch(l)
		if m == nil {
			return
		}
		lifeEv.sid = m[1]
		if at > lifeEv.anySp {
			lifeEv.anySp, lifeEv.anyCls = at, m[2]
		}
		if m[3] != "0" { // loadSaved=1: vào lại server với con đang chơi dở — không phải con mới
			return
		}
		if at > lifeEv.spawn {
			lifeEv.spawn, lifeEv.sp = at, m[2]
			if fresh(at) { // 7/12: nhãn F4 chào con non mới
				go aiLblOnSpawn(m[2])
			}
		}
	default: // [FleetDmg] hit / taken
		if at > lifeEv.dmg {
			lifeEv.dmg = at
		}
	}
}

// lifeNotify: có chết / con mới / dính đòn mới → báo tool.js (báo lại mỗi 30 giây trong 20 phút: app mở lại / trang tải lại không bị lọt)
func lifeNotify() {
	now := time.Now().UnixMilli()
	lifeEv.Lock()
	d, s, g, sp, sid, an := lifeEv.death, lifeEv.spawn, lifeEv.dmg, lifeEv.sp, lifeEv.sid, lifeEv.anySp
	at := max(d, s, an)
	sig := strconv.FormatInt(d, 10) + "/" + strconv.FormatInt(s, 10) + "/" + strconv.FormatInt(g, 10) + "/" + strconv.FormatInt(an, 10)
	fresh := sig != lifeEv.sent
	again := !fresh && now-lifeEv.push > 30e3
	if fresh || again {
		lifeEv.sent, lifeEv.push = sig, now
	}
	lifeEv.Unlock()
	if at == 0 || now-at > 20*60e3 || !(fresh || again) {
		return
	}
	if fresh {
		f := func(ms int64) string {
			if ms == 0 {
				return "-"
			}
			return time.UnixMilli(ms).Format("15:04:05")
		}
		logf("life: chết %s · con mới %s %s · dính đòn %s", f(d), f(s), sp, f(g))
	}
	evalApp("window.__vnutLife&&window.__vnutLife(" + jsStr(map[string]any{"death": d, "spawn": s, "dmg": g, "sp": sp, "sid": sid, "any": an}) + ")")
}

// 7.9.158: lần gần nhất người chơi GÂY sát thương cho con khác (đọc từ nhật ký game) → tính là dính combat
var dmgOut struct {
	sync.Mutex
	at   int64   // giờ đánh trúng (ms, theo giờ máy)
	dmg  float64 // sát thương đòn đó
	hits int     // số đòn trong 60 giây gần nhất
	vk   string
	sent int64 // lần cuối đã báo cho tool.js
	push int64 // giờ máy lúc báo gần nhất (báo lại mỗi 30 giây trong 15 phút: app mở lại / trang tải lại không bị lọt)
}

func dmgLine(l string) {
	m := reDmgHit.FindStringSubmatch(l)
	if m == nil {
		return
	}
	n := func(i int) int { v, _ := strconv.Atoi(m[i]); return v }
	at := time.Date(n(1), time.Month(n(2)), n(3), n(4), n(5), n(6), n(7)*1e6, time.UTC).UnixMilli() // giờ trong nhật ký game là giờ UTC
	d, _ := strconv.ParseFloat(m[10], 64)
	if d <= 0 {
		return
	}
	dmgOut.Lock()
	if at-dmgOut.at > 60e3 {
		dmgOut.hits = 0
	}
	if at >= dmgOut.at {
		dmgOut.at, dmgOut.dmg, dmgOut.vk = at, d, m[9]
	}
	dmgOut.hits++
	dmgOut.Unlock()
}

// dmgNotify: có đòn đánh trúng mới → báo tool.js (tool.js tự quyết khoá combat)
func dmgNotify() {
	now := time.Now().UnixMilli()
	dmgOut.Lock()
	at, d, hits, vk, sent, push := dmgOut.at, dmgOut.dmg, dmgOut.hits, dmgOut.vk, dmgOut.sent, dmgOut.push
	fresh := at > sent
	again := !fresh && at > 0 && now-at < 15*60e3 && now-push > 30e3
	if fresh || again {
		dmgOut.sent, dmgOut.push = at, now
	}
	dmgOut.Unlock()
	if at == 0 || !(fresh || again) {
		return
	}
	if time.Since(time.UnixMilli(at)) > 20*time.Minute { // đòn cũ (đọc lại nhật ký từ đầu) → bỏ
		return
	}
	if fresh {
		logf("combat: gây sát thương %.0f (vk %s, %d đòn/60s) lúc %s", d, vk, hits, time.UnixMilli(at).Format("15:04:05"))
	}
	evalApp("window.__vnutDmgOut&&window.__vnutDmgOut(" + jsStr(map[string]any{"at": at, "dmg": d, "hits": hits}) + ")")
}

// 7.9.127: thư mục bản game cho biết launcher nào mở game.
// Launcher Synstack của Viet Nam Ultra cài vào "IsleIsland-srv0184"; launcher của server khác (IsleIsland-srv khác,
// IsleVN "ModdedClient"...) → coi như đang chơi server khác ngay từ lúc mở game.
var vnutIslandIDs = []string{"0184"}

func srvBaseOther(dir string) bool {
	d := strings.ToLower(strings.ReplaceAll(dir, "\\", "/"))
	if m := reSrvIsland.FindStringSubmatch(d); m != nil {
		for _, id := range vnutIslandIDs {
			if m[1] == id {
				return false
			}
		}
		return true
	}
	return strings.Contains(d, "islevn") || strings.Contains(d, "moddedclient")
}

// srvHost: phần máy chủ trong địa chỉ du hành của game ("203.0.113.10/Game/..." hay "1.2.3.4:7777/Game/...").
// Địa chỉ bắt đầu bằng "/" là bản đồ trong máy (menu) → "".
func srvHost(u string) string {
	if u == "" || strings.HasPrefix(u, "/") {
		return ""
	}
	if i := strings.IndexAny(u, "/?"); i >= 0 {
		u = u[:i]
	}
	u = strings.Trim(u, "\"'")
	if strings.HasPrefix(u, "[") { // IPv6 [::1]:7777
		if j := strings.Index(u, "]"); j > 0 {
			return strings.ToLower(u[1:j])
		}
	}
	if i := strings.LastIndex(u, ":"); i > 0 && strings.Count(u, ":") == 1 {
		u = u[:i]
	}
	return strings.ToLower(u)
}

// srvClass: "menu" (không ở server nào) / "vnut" / "other" (IP khác) / "unknown" (không chắc → không khoá)
func srvClass(h string) string {
	switch {
	case h == "" || h == "127.0.0.1" || h == "localhost" || h == "::1":
		return "menu"
	case strings.Contains(h, "vietnamultra"):
		return "vnut"
	}
	for _, v := range vnutHosts {
		if h == v {
			return "vnut"
		}
	}
	if reSrvIPv4.MatchString(h) {
		return "other"
	}
	return "unknown"
}

// srvLine: đọc một dòng nhật ký, cập nhật trạng thái (dòng sau cùng quyết định).
func (s *srvLog) line(l string) {
	if m := reSrvBase.FindStringSubmatch(l); m != nil { // dòng đầu nhật ký: bản game nào đang chạy
		if srvBaseOther(strings.TrimSpace(m[1])) {
			s.state, s.host, s.sticky = "other", "client:"+strings.TrimSpace(m[1]), true
		}
		return
	}
	if strings.Contains(l, "[FleetDmg] hit") {
		dmgLine(l)
		lifeLine(l)
		return
	}
	if i := strings.Index(l, "steam_display=#"); i >= 0 { // 7/12: game tự ghi trạng thái: đang sống / màn chọn khủng long (chết)
		v := l[i+len("steam_display=#"):]
		if j := strings.IndexAny(v, ") \r\n"); j >= 0 {
			v = v[:j]
		}
		lifeEv.Lock()
		changed := lifeEv.rp != v
		lifeEv.rp = v
		lifeEv.Unlock()
		if changed && hostWnd != 0 {
			pPostMessageW.Call(hostWnd, wmWake, 0, 0)
		}
		return
	}
	if strings.Contains(l, "[FleetDmg] taken seq=") || strings.Contains(l, "[FleetDeath] card opened") || strings.Contains(l, "RequestInitialSpawn for") {
		lifeLine(l)
		return
	}
	if !strings.Contains(l, "LogNet") && !strings.Contains(l, "LogLoad") {
		return
	}
	if m := reGameSid.FindStringSubmatch(l); m != nil {
		gameSid.Store(m[1])
	}
	set := func(h string) {
		c := srvClass(h)
		switch {
		case c == "other":
			s.sticky = true
		case c == "vnut":
			s.sticky = false
		case s.sticky: // đã vào server khác trong phiên này → về menu / mất kết nối vẫn khoá
			return
		}
		s.state, s.host = c, h
	}
	back := func() { // rời server / mất kết nối
		s.world = false
		if s.sticky {
			s.state = "other"
			return
		}
		s.state, s.host = "menu", ""
	}
	if m := reSrvRemote.FindStringSubmatch(l); m != nil {
		set(srvHost(m[1]))
		return
	}
	if m := reSrvBrowse.FindStringSubmatch(l); m != nil {
		if q := reSrvSeq.FindStringSubmatch(m[1]); q != nil { // launcher Synstack: màn hình chờ đã ghi sẵn server sẽ vào
			set(srvHost(q[1]))
			return
		}
		set(srvHost(m[1]))
		return
	}
	if strings.Contains(l, "LogNet: Welcomed by server") { // 7.9.188: server nhận vào → đang trong server
		s.world = true
		lifeJoin(l)
		return
	}
	if m := reSrvLoad.FindStringSubmatch(l); m != nil {
		s.world = reSrvWorld.MatchString(m[1]) // 7.9.188: bản đồ chơi → trong server; TitleMap → màn hình chính
		if q := reSrvSeq.FindStringSubmatch(m[1]); q != nil {
			set(srvHost(q[1]))
			return
		}
		set(srvHost(m[1]))
		return
	}
	if m := reSrvClose.FindStringSubmatch(l); m != nil { // chỉ tính khi đóng đúng kết nối tới server đang ở
		if h := srvHost(m[1]); h == s.host {
			back()
		}
		return
	}
	if reSrvFail.MatchString(l) {
		back()
	}
}

// trạng thái dùng cho khoá (đọc từ luồng giao diện, chỉ giữ khoá rất ngắn)
var srv struct {
	sync.Mutex
	state string // "none" (game tắt) / "menu" / "vnut" / "other" / "unknown"
	host  string
}

// phần đọc nhật ký: chỉ luồng srvWatch dùng (không cần khoá → đọc file lớn không làm giật giao diện)
var srvRd struct {
	log  srvLog
	off  int64 // đã đọc tới đâu trong file nhật ký
	part string
	born int64 // thời điểm tạo file nhật ký (game mở lại → file mới)
	tick int
}

// 7.9.128: mặc định khoá ngay từ lúc mở app (chưa đọc xong nhật ký game = chưa chắc đang ở VNUT)
func init() { srvOther.Store(true) }

var (
	srvOther  atomic.Bool  // 7.9.128: KHÔNG ở trong Viet Nam Ultra (game tắt / menu / server khác / chưa rõ)
	srvLiveAt atomic.Int64 // lần cuối web thấy khủng long đang sống ở VNUT (tool.js báo "srv_live")
	srvWorld  atomic.Bool  // 7.9.188: đã vào hẳn trong server (không phải màn hình chính / chọn server)
)

// srvInWorld: khung tự nuôi / popup trên màn hình game chỉ hiện khi đã vào trong server Viet Nam Ultra.
// 7.9.189: chỉ dựa vào nhật ký game (vừa thoát server ra màn hình chính thì web vẫn thấy khủng long "đang sống" thêm
// vài chục giây → khung vẫn hiện ở màn hình chính). Lưới an toàn web chỉ dùng khi không đọc được nhật ký game.
var srvLogOK atomic.Bool

func srvInWorld() bool {
	if srvWorld.Load() {
		return true
	}
	return !srvLogOK.Load() && time.Since(time.Unix(0, srvLiveAt.Load())) < 45*time.Second
}

// srvLocked: đang ở server khác → app tự ẩn, không làm gì. Lưới an toàn: web vẫn thấy khủng long
// đang sống ở VNUT trong 45 giây gần đây (VNUT đổi IP mà app chưa cập nhật) → không khoá.
// Không giữ khoá → gọi được trong hook bàn phím / luồng giao diện.
func srvLocked() bool {
	return srvOther.Load() && time.Since(time.Unix(0, srvLiveAt.Load())) > 45*time.Second
}

// srvHideApp: đang mở app (TAB hay mở từ khay) → ẩn đi, trả lại game.
func srvHideApp() {
	if tabIsOn() {
		tabToggle(false)
	}
	if overlayMode() {
		endAppOverlay()
	}
	if h := findAppWindow(); h != 0 && isRevealed() && isVisible(h) && !tabIsOn() { // 7.9.128: đang mở như cửa sổ thường → ẩn xuống khay
		pShowWindow.Call(h, SW_HIDE)
		ovMu.Lock()
		appHidden = true
		ovMu.Unlock()
		trayShow()
	}
}

func srvLogPath() string {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		return ""
	}
	dir := filepath.Join(base, "TheIsle", "Saved", "Logs")
	// 7.9.189: TheIsle.log đang bị khoá (vd mở 2 game / game cũ chưa tắt hẳn) → game ghi sang TheIsle_2.log, TheIsle_3.log...
	// → đọc file nhật ký được ghi gần nhất
	best, bt := filepath.Join(dir, "TheIsle.log"), int64(0)
	if fi, err := os.Stat(best); err == nil {
		bt = fi.ModTime().UnixNano()
	}
	if ms, _ := filepath.Glob(filepath.Join(dir, "TheIsle_*.log")); len(ms) > 0 {
		for _, m := range ms {
			if fi, err := os.Stat(m); err == nil && fi.ModTime().UnixNano() > bt+int64(2*time.Second) {
				best, bt = m, fi.ModTime().UnixNano()
			}
		}
	}
	return best
}

// srvRead: đọc phần mới của nhật ký (file mới / ngắn lại → đọc lại từ đầu).
func srvRead() {
	r := &srvRd
	p := srvLogPath()
	fi, err := os.Stat(p)
	if p == "" || err != nil {
		r.log, r.off, r.part = srvLog{}, 0, ""
		srvLogOK.Store(false)
		return
	}
	srvLogOK.Store(true)
	size := fi.Size()
	var born int64
	if a, ok := fi.Sys().(*syscall.Win32FileAttributeData); ok {
		born = a.CreationTime.Nanoseconds()
	}
	if size < r.off || born != r.born { // game mở lại → nhật ký mới
		r.log, r.off, r.part = srvLog{}, 0, ""
		r.born = born
		gameSid.Store("")
	}
	if size == r.off {
		return
	}
	f, err := os.Open(p)
	if err != nil {
		return
	}
	defer f.Close()
	if _, err := f.Seek(r.off, io.SeekStart); err != nil {
		return
	}
	const max = 32 << 20 // mỗi lần đọc tối đa 32 MB (nhật ký rất dài → đọc dần qua nhiều lượt)
	n := size - r.off
	if n > max {
		n = max
	}
	buf := make([]byte, n)
	k, _ := io.ReadFull(f, buf)
	buf = buf[:k]
	r.off += int64(k)
	txt := r.part + string(buf)
	last := strings.LastIndexByte(txt, '\n')
	if last < 0 {
		r.part = txt
		return
	}
	r.part = txt[last+1:]
	for _, l := range strings.Split(txt[:last], "\n") {
		r.log.line(l)
	}
}

var srvRunAt time.Time
var srvRun bool

func srvStep() {
	if time.Since(srvRunAt) > 2*time.Second { // danh sách tiến trình: 2 giây/lần là đủ
		srvRunAt = time.Now()
		srvRun = len(gamePIDs(procList())) > 0
	}
	running := srvRun
	r := &srvRd
	st, host := "none", ""
	if !running {
		r.log, r.off, r.part = srvLog{}, 0, "" // lần mở game sau đọc lại từ đầu
	} else {
		srvRead()
		st, host = r.log.state, r.log.host
		if st == "" {
			st = "menu"
		}
	}
	world := running && r.log.world
	if wasW := srvWorld.Load(); wasW != world {
		srvWorld.Store(world)
		logf("server: %s", map[bool]string{true: "đã vào trong server (hiện khung / popup trên game)", false: "ở màn hình chính (ẩn khung / popup trên game)"}[world])
		pPostMessageW.Call(hostWnd, wmWake, 0, 0)
	}
	srv.Lock()
	prev := srv.state
	srv.state, srv.host = st, host
	srv.Unlock()
	wasLocked := srvLocked()
	srvOther.Store(st != "vnut") // 7.9.128: chỉ mở khoá khi chắc chắn đang ở / đang vào Viet Nam Ultra
	nowLocked := srvLocked()
	r.tick++
	if st != prev {
		logf("server: %s %s", st, host)
	}
	if nowLocked != wasLocked {
		logf("server: app %s", map[bool]string{true: "tự ẩn (không ở trong Viet Nam Ultra)", false: "mở khoá (đang ở Viet Nam Ultra)"}[nowLocked])
		if nowLocked {
			go srvHideApp()
			onUI(func() { // z29: bảng đăng nhập đang mở mà rời Viet Nam Ultra → ẩn luôn
				if lgWnd != 0 {
					pShowWindow.Call(lgWnd, SW_HIDE)
				}
			})
		}
		pPostMessageW.Call(hostWnd, wmWake, 0, 0) // cập nhật khung trong game ngay (ẩn / hiện lại)
	}
	if st != prev || r.tick%20 == 0 { // 10 giây/lần (vòng đọc giờ 0,5 giây)
		srvNotify()
		gameSidNotify()
	}
	if running && st == "vnut" {
		dmgNotify()
		lifeNotify()
	}
}

// gameSid: Steam ID đang chơi game (đọc từ nhật ký game của phiên game hiện tại) — app so với tài khoản web đang đăng nhập
var gameSid atomic.Value

func gameSidNotify() {
	s, _ := gameSid.Load().(string)
	evalApp("window.__vnutGameSid&&window.__vnutGameSid(" + jsStr(s) + ")")
	ipGameSidSeen(s) // 11/12: khung IslePilot (Ngoại hình) theo tài khoản đang chơi game
}

// srvNotify: báo trạng thái cho tool.js (khoá / mở giao diện app).
func srvNotify() {
	srv.Lock()
	st, host := srv.state, srv.host
	srv.Unlock()
	evalApp("window.__vnutSrv&&window.__vnutSrv(" + jsStr(map[string]string{"state": st, "host": host}) + ")")
}

func srvWatch() {
	for {
		srvStep()
		time.Sleep(500 * time.Millisecond) // 7/12: đọc nhật ký game 0,5 giây/lần → chết là ẩn khung gần như ngay
	}
}

// fresh: sự kiện trong nhật ký game vừa xảy ra (không phải dòng cũ đọc lại lúc mở app)
func fresh(atMs int64) bool {
	d := time.Now().UnixMilli() - atMs
	return d > -60000 && d < 120000
}

// lifeSpecies: loài khủng long đang chơi theo nhật ký game (vừa spawn / lấy ra / vào lại) — rỗng nếu chưa biết
func lifeSpecies() string {
	s, _ := lifeSpawnInfo()
	return s
}

// lifeSpawnInfo: 13/12 — loài + lúc vào khủng long gần nhất theo nhật ký game (ms). Con nở từ tổ (sơ sinh, dưới 25%)
// và con đổi loài ngay tại chỗ (lấy từ kho, đổi loài) KHÔNG có dòng RequestInitialSpawn → loài ở đây có thể là con trước đó.
func lifeSpawnInfo() (string, int64) {
	lifeEv.Lock()
	defer lifeEv.Unlock()
	if lifeEv.rp != "" && lifeEv.rp != "TI_Surviving" {
		return "", 0
	}
	return lifeEv.anyCls, lifeEv.anySp
}
