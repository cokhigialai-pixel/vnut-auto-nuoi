package main

// 11/12: ĐĂNG NHẬP GỘP — tài khoản Steam của app cũng là tài khoản IslePilot (khung Ngoại hình + ô 3D mục Thông tin).
// App và khung IslePilot dùng chung hồ sơ WebView2 nên chung phiên Steam:
//   - Đăng nhập app (cửa sổ đăng nhập Steam) xong → cửa sổ đó tự đi tiếp sang IslePilot, tự bấm "Sign In" của Steam rồi mới đóng.
//   - Khung IslePilot thấy chưa đăng nhập → tự đăng nhập bằng phiên Steam của app (không hỏi gì).
//   - IslePilot đang là tài khoản khác tài khoản app → tự đăng xuất IslePilot rồi đăng nhập lại cho khớp.
//   - Chỉ khi phiên Steam trong app đã hết hạn mới phải đăng nhập Steam tay 1 lần (khung hiện trang Steam + dòng nhắc đúng tài khoản).
// Steam ID IslePilot đang dùng lấy từ chính lượt đăng nhập (Steam trả về IslePilot kèm openid.claimed_id) → so chính xác với tài khoản app.

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unsafe"
)

const skPath = "/p/your-islepilot-server/skin"

var (
	ipURLs    = []string{"https://islepilot.eu/"}
	steamURLs = []string{"https://steamcommunity.com/", "https://login.steampowered.com/", "https://store.steampowered.com/", "https://help.steampowered.com/"}
	reSid64   = regexp.MustCompile(`^7656119\d{10}$`)
	reSidIn   = regexp.MustCompile(`7656119\d{10}`)
	reAvHash  = regexp.MustCompile(`(?i)([0-9a-f]{40})(?:_full|_medium)?\.(?:jpg|jpeg|png|gif)`) // tên tệp ảnh đại diện Steam
)

var pSetWindowTextW = user32.NewProc("SetWindowTextW")

const avDefault = "fef49e7fa7e1997310d705b2a6158ff8dc1cdfeb" // ảnh đại diện mặc định của Steam (nhiều người trùng)

func ipLoginURL(path string) string {
	return "https://islepilot.eu/api/player/steam/login?redirect=" + url.QueryEscape(path)
}

/* ---------- Steam ID IslePilot đang đăng nhập (nhớ theo hồ sơ WebView2 của slot) ---------- */

var (
	ipMu      sync.Mutex
	ipSidV    string
	ipSidRd   bool
	appMeV    appMeT
	appMeSeen bool
)

type appMeT struct{ Sid, Name, Av string }

func ipSidPath() string { return filepath.Join(dataDir, "ipsid.txt") }

func ipSidGet() string {
	ipMu.Lock()
	defer ipMu.Unlock()
	if !ipSidRd {
		ipSidRd = true
		if b, err := os.ReadFile(ipSidPath()); err == nil {
			if s := strings.TrimSpace(string(b)); reSid64.MatchString(s) {
				ipSidV = s
			}
		}
	}
	return ipSidV
}

func ipSidSet(s string) {
	if s != "" && !reSid64.MatchString(s) {
		return
	}
	ipMu.Lock()
	ipSidRd = true
	same := ipSidV == s
	ipSidV = s
	ipMu.Unlock()
	if same {
		return
	}
	if s == "" {
		_ = os.Remove(ipSidPath())
	} else {
		_ = os.WriteFile(ipSidPath(), []byte(s), 0o600)
	}
}

func sidTail(s string) string {
	if len(s) > 4 {
		return "…" + s[len(s)-4:]
	}
	return s
}

// ipSeeURL: mọi địa chỉ sắp mở trong cửa sổ đăng nhập / khung IslePilot (kể cả bước chuyển hướng).
// Steam trả người chơi về IslePilot kèm openid.claimed_id = Steam ID vừa đăng nhập → ghi nhớ.
func ipSeeURL(raw string) {
	u, err := url.Parse(raw)
	if err != nil {
		return
	}
	h := strings.ToLower(u.Hostname())
	if h != "islepilot.eu" && !strings.HasSuffix(h, ".islepilot.eu") {
		return
	}
	q := u.Query()
	c := q.Get("openid.claimed_id")
	if c == "" {
		c = q.Get("openid.identity")
	}
	if c == "" || !strings.HasPrefix(c, "https://steamcommunity.com/openid/id/") {
		return
	}
	if s := reSidIn.FindString(c); s != "" {
		if ipSidGet() != s {
			logf("IslePilot: đăng nhập bằng Steam ID %s", sidTail(s))
		}
		ipSidSet(s)
	}
}

// ipWatchNav: theo dõi địa chỉ sắp mở của một khung WebView2 (NavigationStarting — có cả các bước chuyển hướng)
func ipWatchNav(view uintptr) {
	var tok [8]byte
	comCall(view, 7, newHandler(false, func(sender, args uintptr) uintptr { // add_NavigationStarting
		var p uintptr
		if int32(comCall(args, 3, uintptr(unsafe.Pointer(&p)))) >= 0 && p != 0 { // get_Uri
			u := wstrFree(p)
			// z58: biết khung IslePilot đang ở trang nào (kho / skin / Steam). z77: CHỈ khung kho mới ghi — trước đây cửa sổ đăng nhập
			// Steam của app cũng ghi đè lên → sau khi đăng nhập app, app tưởng khung kho đang ở trang ngoài (không chuyển kho ↔ ngoại hình)
			if view == skView && skView != 0 {
				skLastURL = u
			}
			ipSeeURL(u)
		}
		return 0
	}), uintptr(unsafe.Pointer(&tok[0])))
}

/* ---------- Tài khoản app (trang báo lên) ---------- */

func avHash(av string) string {
	m := reAvHash.FindStringSubmatch(av)
	if m == nil {
		return ""
	}
	h := strings.ToLower(m[1])
	if h == avDefault {
		return ""
	}
	return h
}

func appMeGet() appMeT {
	ipMu.Lock()
	defer ipMu.Unlock()
	return appMeV
}

// ipWant: tài khoản IslePilot cần khớp = tài khoản ĐANG CHƠI GAME (skin áp vào khủng long đang chơi); chưa biết thì theo tài khoản web của app.
// (your-server.example.com sập → app chạy không có web, vẫn biết tài khoản game từ nhật ký game)
func ipWant() appMeT {
	me := appMeGet()
	g, _ := gameSid.Load().(string)
	if g == "" || g == me.Sid {
		return me
	}
	w := appMeT{Sid: g}
	acctMu.Lock()
	for _, a := range acctLoad() {
		if a.Sid == g {
			w.Name, w.Av = strings.TrimSpace(a.Name), avHash(a.Avatar)
		}
	}
	acctMu.Unlock()
	return w
}

var ipGameV string // tài khoản game lần trước (ipMu)

// ipGameSidSeen: vòng đọc nhật ký game báo tài khoản đang chơi (10 giây/lần) — đổi tài khoản game thì khung IslePilot kiểm tra lại
func ipGameSidSeen(s string) {
	if s == "" { // z182: nhật ký game tạm chưa có tài khoản (đang vào server…) → giữ tài khoản cũ, khỏi coi lần thấy lại là "đổi tài khoản"
		return
	}
	ipMu.Lock()
	prev := ipGameV
	ipGameV = s
	ipMu.Unlock()
	if s == prev || ipSidGet() == s {
		return
	}
	logf("tài khoản đang chơi game %s: khung IslePilot kiểm tra lại cho khớp", sidTail(s))
	onUI(func() {
		if skOnSteamLogin() { // z181: người chơi đang gõ đăng nhập Steam → KHÔNG tải lại khung (trước đây xoá mất trang đăng nhập đang gõ dở)
			logf("IslePilot: đang ở trang đăng nhập Steam → giữ nguyên, đăng nhập xong mới kiểm tra tài khoản")
			return
		}
		skAuth = skAuthT{}
		if skView != 0 {
			skNav(skCurURL())
		}
	})
}

// appMeSet: trang app báo tài khoản web đang đăng nhập (Steam ID + tên + ảnh đại diện)
func appMeSet(sid, name, av string) {
	if sid != "" && !reSid64.MatchString(sid) {
		return
	}
	ipMu.Lock()
	prev, seen := appMeV.Sid, appMeSeen
	appMeV = appMeT{Sid: sid, Name: strings.TrimSpace(name), Av: avHash(av)}
	appMeSeen = true
	ipMu.Unlock()
	if seen && sid != prev && sid != "" {
		logf("tài khoản app đổi %s → %s: khung IslePilot đổi theo", sidTail(prev), sidTail(sid))
		hrAcctChanged(sid) // z26: vé VPS theo tài khoản mới
		onUI(func() {
			if skOnSteamLogin() { // z181: đang đăng nhập Steam tay → giữ trang đăng nhập, xong mới khớp tài khoản
				logf("IslePilot: đang ở trang đăng nhập Steam → giữ nguyên, đăng nhập xong mới khớp tài khoản")
				return
			}
			skAuth = skAuthT{}
			if skView != 0 {
				skNav(skCurURL())
			}
		})
	}
}

/* ---------- Xoá / nạp cookie (hồ sơ WebView2 chung) ---------- */

func ipCookiesDel(urls []string) int {
	s := currentSession()
	if s == nil {
		return 0
	}
	r, err := s.send("Network.getCookies", map[string]any{"urls": urls})
	if err != nil {
		return 0
	}
	var v struct {
		Cookies []cdpCookie `json:"cookies"`
	}
	if json.Unmarshal(r, &v) != nil {
		return 0
	}
	n := 0
	for _, c := range v.Cookies {
		if _, err := s.send("Network.deleteCookies", map[string]any{"name": c.Name, "domain": c.Domain, "path": c.Path}); err == nil {
			n++
		}
	}
	return n
}

// ipRestoreSteam: nạp lại phiên Steam đã lưu (accounts.dat) của tài khoản app vào hồ sơ — dùng khi phiên Steam hiện tại là tài khoản khác
func ipRestoreSteam(sid string) bool {
	if sid == "" {
		return false
	}
	ps, err := acctCookies(sid)
	if err != nil {
		return false
	}
	var st []cookieParam
	for _, p := range ps {
		if strings.Contains(strings.ToLower(p.Domain), "steam") {
			st = append(st, p)
		}
	}
	s := currentSession()
	if len(st) == 0 || s == nil {
		return false
	}
	ipCookiesDel(steamURLs)
	_, err = s.send("Network.setCookies", map[string]any{"cookies": st})
	return err == nil
}

/* ---------- Khung IslePilot: tự đăng nhập / tự khớp tài khoản (chạy trên luồng giao diện) ---------- */

type skAuthT struct {
	autoN   int       // số lần tự đăng nhập liên tiếp chưa thành công
	autoAt  time.Time // lần tự đăng nhập gần nhất
	skipDoc string    // trang cũ (đã rời đi để đăng nhập) — bỏ qua báo cáo còn sót của nó
	manual  bool      // phiên Steam hết hạn → chờ người chơi đăng nhập Steam tay
	onSteam bool      // khung đang ở trang đăng nhập Steam (chờ đăng nhập tay)
	fixStep int       // các bước sửa khi IslePilot khác tài khoản app
	fixAt   time.Time
	pickAt  time.Time // người chơi tự bấm ĐỔI TÀI KHOẢN → 30 phút không tự đổi lại tài khoản IslePilot
	st      string    // trạng thái đã đẩy cho trang
	want    string
	pushDoc string
}

var skAuth skAuthT

// z63: khung IslePilot đang đăng nhập đúng tài khoản game (đối chiếu Steam ID) → cất kho đi thẳng IslePilot bằng phiên người chơi
var skIPok bool
var skIPokAt time.Time

// z63: tài khoản Kho & Ngoại hình hiện trong HỒ SƠ của app (bỏ dòng tài khoản trong khung) — gửi khi đổi, nhắc lại mỗi 20 giây
var skIPName, skIPAppKey string
var skIPAppAt time.Time

func skIPApp(st, want string) {
	k := st + "|" + want + "|" + skIPName
	if k == skIPAppKey && time.Since(skIPAppAt) < 20*time.Second {
		return
	}
	skIPAppKey, skIPAppAt = k, time.Now()
	js := "window.__vnutIPA=" + jsStr(map[string]string{"st": st, "want": want, "n": skIPName}) + ";try{window.__vnutIPAup&&window.__vnutIPAup()}catch(e){}"
	// z77: gửi lần lượt qua 1 hàng đợi (trước đây mỗi lần gửi 1 luồng riêng → 2 trạng thái sát nhau có thể tới trang ngược thứ tự,
	// hồ sơ kẹt chữ "Đang tự đăng nhập…" tới lần nhắc sau 20 giây dù đã đăng nhập xong)
	skIPAppOnce.Do(func() {
		go func() {
			for j := range skIPAppQ {
				evalApp(j)
			}
		}()
	})
	select {
	case skIPAppQ <- js:
	default: // hàng đợi đầy (trang app treo) → bỏ, lần nhắc 20 giây sau gửi lại
	}
}

var (
	skIPAppQ    = make(chan string, 32)
	skIPAppOnce sync.Once
)

// skNetFailAt: lần gần nhất khung không mở được trang (mạng chặn Steam / trang kho không trả lời)
var skNetFailAt time.Time

// skBlockedAt: lần gần nhất không mở được trang Steam — trong 5 phút sau đó, lúc cần người chơi bấm thì hồ sơ ghi "mạng chặn Steam"
// (đúng nguyên nhân) chứ không ghi "cần đăng nhập Steam"
var skBlockedAt time.Time

// skNavFailed: z77 — khung Kho & Ngoại hình không mở được trang. Trước đây chỉ khung hiện bảng lỗi, còn hồ sơ trong app vẫn ghi
// "Đang tự đăng nhập…" mãi (người chơi không biết vì sao). Nay hồ sơ báo rõ: "blocked" = không mở được Steam (mạng chặn),
// "neterr" = trang kho chưa trả lời — kèm nút THỬ LẠI; mở app lần sau (TAB) app tự thử lại.
func skNavFailed(u string) {
	lu := strings.ToLower(u)
	st := "neterr"
	if strings.Contains(lu, "steamcommunity.com") || strings.Contains(lu, "steampowered.com") {
		st = "blocked"
	} else if !strings.Contains(lu, "islepilot.eu") {
		return
	}
	a := &skAuth
	a.onSteam = false
	skNetFailAt = time.Now()
	if st == "blocked" {
		skBlockedAt = time.Now()
	}
	if a.st != st {
		logf("IslePilot: %s → hồ sơ app báo %q + nút THỬ LẠI", map[string]string{"blocked": "không mở được trang đăng nhập Steam (mạng chặn?)", "neterr": "trang kho chưa trả lời / mất mạng"}[st], st)
	}
	skIPPush("", st, ipWant().Name)
	skIPApp(st, a.want)
}

// skNetRetry: vừa mở app (TAB) mà lần trước khung không mở được trang → tự thử lại (cách ít nhất 20 giây), người chơi khỏi phải bấm
func skNetRetry() {
	a := &skAuth
	if (a.st != "blocked" && a.st != "neterr") || skView == 0 || time.Since(skNetFailAt) < 20*time.Second {
		return
	}
	skNetFailAt = time.Now()
	logf("IslePilot: lần trước không mở được trang (%s) → mở app thì tự thử lại", a.st)
	if a.st == "blocked" {
		a.manual, a.autoN = false, 0
	}
	skNav(skCurURL())
}

// skIPLoginNow: người chơi bấm ĐĂNG NHẬP trong hồ sơ → khung IslePilot vào trang đăng nhập (app tự chuyển sang mục Ngoại hình cho thấy khung)
func skIPLoginNow() {
	st := skAuth.st
	skAuth.manual, skAuth.autoN = false, 0
	if skView != 0 {
		if st == "neterr" { // z77: trang kho lúc nãy chưa trả lời → THỬ LẠI = mở lại trang kho (đang đăng nhập sẵn thì vào luôn)
			skNav(skCurURL())
			return
		}
		skNav(ipLoginURL(skCurPath()))
	}
}

// z181: khung đang ở trang đăng nhập Steam (người chơi đang gõ tài khoản / mật khẩu / mã Steam Guard)
func skOnSteamLogin() bool {
	if skView == 0 {
		return false
	}
	if skAuth.onSteam {
		return true
	}
	// z182: khung đang ở bất kỳ trang đăng nhập Steam nào (kể cả lúc app đang tự đăng nhập) → coi như đang đăng nhập dở
	lu := strings.ToLower(skLastURL)
	return strings.Contains(lu, "steamcommunity.com/openid") || strings.Contains(lu, "steamcommunity.com/login") || strings.Contains(lu, "login.steampowered.com")
}

func skNav(u string) {
	if skView != 0 {
		comCall(skView, 5, uintptr(unsafe.Pointer(u16(u)))) // Navigate
	}
}

func skExec(js string) {
	if skView != 0 {
		comCall(skView, 29, uintptr(unsafe.Pointer(u16(js))), newHandler(true, func(a, b uintptr) uintptr { return 0 })) // ExecuteScript
	}
}

// skIPPush: báo trạng thái đăng nhập cho dòng tài khoản trên trang IslePilot
func skIPPush(doc, st, want string) {
	a := &skAuth
	if st == a.st && want == a.want && doc == a.pushDoc {
		return
	}
	prev := a.st
	a.st, a.want, a.pushDoc = st, want, doc
	sk2AuthNote(st)
	if st == "ok" && prev != "ok" { // z281 (15/12, chủ server): vừa đăng nhập xong → mục đang mở (Skin Studio…) hiện lại ngay, không phải bấm TAB 2 lần
		time.AfterFunc(1500*time.Millisecond, func() { onUI(skReShow) })
	} // z75: đăng nhập đúng → tải sẵn / tải lại khung ngoại hình riêng
	skExec("window.__vnutIPS=" + jsStr(map[string]string{"st": st, "want": want}) + ";try{window.__vnutIPP&&window.__vnutIPP()}catch(e){}")
}

// ipMatch: IslePilot có đúng tài khoản app không
func ipMatch(me appMeT, n, av string) (bool, string) {
	if me.Sid == "" {
		return true, "" // chưa biết tài khoản app
	}
	if s := ipSidGet(); s != "" {
		return s == me.Sid, "Steam ID " + sidTail(s) + " ≠ " + sidTail(me.Sid)
	}
	// đăng nhập IslePilot từ bản cũ (chưa biết Steam ID) → so ảnh đại diện + tên Steam
	if me.Name == "" && me.Av == "" {
		return true, ""
	}
	if (me.Av != "" && avHash(av) == me.Av) || (me.Name != "" && strings.EqualFold(strings.TrimSpace(n), me.Name)) {
		ipSidSet(me.Sid)
		return true, ""
	}
	return false, "tên/ảnh khác tài khoản app"
}

// skIPReport: trang IslePilot báo trạng thái đăng nhập {in, n (tên), a (ảnh đại diện), d (mã trang)}
func skIPReport(raw string) {
	var v struct {
		In bool   `json:"in"`
		N  string `json:"n"`
		A  string `json:"a"`
		D  string `json:"d"`
	}
	if json.Unmarshal([]byte(raw), &v) != nil || skView == 0 {
		return
	}
	a := &skAuth
	if v.D != "" && v.D == a.skipDoc {
		return
	}
	defer func() { skIPApp(a.st, a.want) }() // z63: hồ sơ trong app hiện tài khoản Kho & Ngoại hình
	if v.In {
		skIPName = v.N
	}
	a.onSteam = false
	me := ipWant()
	skIPok = false
	if !v.In {
		need := "manual"
		if !skBlockedAt.IsZero() && time.Since(skBlockedAt) < 5*time.Minute { // z77: vừa không mở được Steam → nói đúng nguyên nhân
			need = "blocked"
		}
		switch {
		case a.manual:
			skIPPush(v.D, need, me.Name)
		case a.autoN >= 2 && time.Since(a.autoAt) < 10*time.Minute:
			a.manual = true
			logf("IslePilot: tự đăng nhập 2 lần không được → chờ đăng nhập Steam tay")
			skIPPush(v.D, need, me.Name)
		default:
			a.autoN++
			a.autoAt = time.Now()
			a.skipDoc = v.D
			skIPPush(v.D, "auto", me.Name)
			logf("IslePilot: chưa đăng nhập → tự đăng nhập bằng phiên Steam của app (lần %d)", a.autoN)
			skNav(ipLoginURL(skCurPath()))
		}
		return
	}
	a.autoN, a.manual = 0, false
	ok, why := ipMatch(me, v.N, v.A)
	skIPok, skIPokAt = ok && me.Sid != "", time.Now() // z63: chỉ cất kho thẳng IslePilot khi chắc chắn đúng tài khoản đang chơi
	if !ok && time.Since(a.pickAt) < 30*time.Minute { // tài khoản do người chơi tự chọn → giữ nguyên
		ok = true
	}
	if ok {
		if a.fixStep > 0 {
			logf("IslePilot: đã khớp tài khoản app")
		}
		a.fixStep = 0
		skIPPush(v.D, "ok", me.Name)
		return
	}
	if time.Since(a.fixAt) > 10*time.Minute {
		a.fixStep = 0
	}
	a.fixAt = time.Now()
	a.skipDoc = v.D
	step := a.fixStep
	both := append(append([]string{}, ipURLs...), steamURLs...)
	// xoá / nạp cookie đi qua kênh DevTools của trang app (phải chờ luồng giao diện) → làm trong goroutine, xong mới mở trang
	switch {
	case step == 0:
		logf("IslePilot: khác tài khoản app (%s) → đăng xuất IslePilot rồi đăng nhập lại bằng phiên Steam của app", why)
		a.fixStep = 1
		skIPPush(v.D, "wrong", me.Name)
		go func() {
			ipCookiesDel(ipURLs)
			ipSidSet("")
			onUI(func() { skNav(ipLoginURL(skCurPath())) })
		}()
	case step == 1:
		a.fixStep = 2
		skIPPush(v.D, "wrong", me.Name)
		go func() {
			if ipRestoreSteam(me.Sid) {
				logf("IslePilot: phiên Steam đang là tài khoản khác → nạp lại phiên Steam đã lưu của tài khoản app rồi đăng nhập lại")
				ipCookiesDel(ipURLs)
				ipSidSet("")
				onUI(func() { skNav(ipLoginURL(skCurPath())) })
				return
			}
			logf("IslePilot: phiên Steam là tài khoản khác, không có phiên Steam đã lưu của tài khoản app → xoá phiên Steam, chờ đăng nhập tay")
			ipCookiesDel(both)
			ipSidSet("")
			onUI(func() {
				skAuth.manual, skAuth.fixStep = true, 3
				skNav(ipLoginURL(skCurPath()))
			})
		}()
	case step <= 3:
		logf("IslePilot: vẫn khác tài khoản app (%s) → xoá phiên Steam, chờ đăng nhập tay đúng tài khoản app", why)
		a.fixStep = step + 1
		a.manual = true
		skIPPush(v.D, "wrong", me.Name)
		go func() {
			ipCookiesDel(both)
			ipSidSet("")
			onUI(func() { skNav(ipLoginURL(skCurPath())) })
		}()
	default: // đã thử đủ cách → để người chơi tự bấm ĐĂNG NHẬP LẠI
		skIPPush(v.D, "wrongstop", me.Name)
	}
}

// skSteamNoLogin: trang Steam báo chưa đăng nhập (phiên Steam trong app đã hết hạn) → chờ đăng nhập tay
func skSteamNoLogin() {
	skBlockedAt = time.Time{} // trang Steam mở được → mạng không còn chặn
	a := &skAuth
	if !a.manual {
		logf("IslePilot: phiên Steam trong app đã hết hạn → cần đăng nhập Steam tay 1 lần")
	}
	a.manual = true
	if skMode == 1 { // ô 3D nhỏ ở mục Thông tin: không để trang đăng nhập Steam ở đó
		skNav(skCurURL())
		return
	}
	a.onSteam = true
	if me := ipWant(); me.Name != "" {
		skExec("window.__vnutWant&&window.__vnutWant(" + jsStr(me.Name) + ")")
	}
}

// z120: người chơi mở KHO lúc khung đang "chờ đăng nhập tay" → app tự đăng nhập lại 1 lần nữa (mỗi lần mở kho cách nhau ≥ 2 phút).
// Tối 12/12: IslePilot chặn người chưa vào Discord làm 2 lần tự đăng nhập hỏng → app thôi tự đăng nhập tới khi tắt app mở lại,
// người chơi chỉ thấy trang "Garage của bạn — Đăng nhập bằng Steam" dù chặn đã gỡ.
func skAuthRetryOpen() {
	a := &skAuth
	if !a.manual || skIPok || a.onSteam || a.fixStep > 0 || time.Since(a.autoAt) < 2*time.Minute || time.Since(a.pickAt) < 30*time.Minute {
		return
	}
	if !skIsIPPage(strings.ToLower(skLastURL)) { // đang ở trang Steam / bảng lỗi → để người chơi tự làm tiếp
		return
	}
	logf("IslePilot: mở kho lúc đang chờ đăng nhập tay → tự đăng nhập lại 1 lần")
	a.manual, a.autoN = false, 1
	a.autoAt = time.Now()
	a.skipDoc = a.pushDoc
	skIPPush(a.pushDoc, "auto", ipWant().Name)
	skNav(ipLoginURL(skCurPath()))
}

// skRelogin: người chơi bấm ĐĂNG NHẬP LẠI (IslePilot khác tài khoản app) → xoá phiên IslePilot + Steam, mở trang đăng nhập Steam
func skRelogin() {
	skAuth.manual = true
	skAuth.fixStep = 0
	skAuth.pickAt = time.Now()
	go func() {
		n := ipCookiesDel(append(append([]string{}, ipURLs...), steamURLs...))
		ipSidSet("")
		logf("IslePilot: đăng nhập lại (xoá %d cookie IslePilot + Steam)", n)
		onUI(func() { skNav(ipLoginURL(skCurPath())) })
	}()
}

// skAfterLogin: vừa đăng nhập app (cửa sổ đăng nhập Steam đóng) → khung IslePilot tải lại, đi theo tài khoản mới
func skAfterLogin() {
	skAuth = skAuthT{}
	if skView != 0 {
		skNav(skCurURL())
	}
}

// skSteamEscJS: (chỉ khung Ngoại hình) Steam đưa lạc sang trang khác (hồ sơ, cửa hàng…) sau khi đăng nhập → quay về trang skin IslePilot
const skSteamEscJS = `(function(){try{window.__vnutSkin=1;if(window.top===window&&/(^|\.)(steamcommunity\.com|steampowered\.com)$/.test(location.hostname)&&!/^\/(openid|login|jwt)/.test(location.pathname)&&!/^login\./.test(location.hostname)&&window.chrome&&window.chrome.webview){location.replace('https://islepilot.eu/p/your-islepilot-server/skin');return}}catch(e){}})();`

// skSteamJS: chạy sớm trong mọi trang của khung IslePilot + cửa sổ đăng nhập. Chỉ làm việc ở trang xác nhận đăng nhập Steam
// (OpenID) dẫn về IslePilot: che trang, tự bấm "Sign In" nếu Steam đã đăng nhập; chưa đăng nhập thì mở che + hiện dòng nhắc.
const skSteamJS = `(function(){try{if(window.top!==window||location.hostname!=='steamcommunity.com'||location.pathname.indexOf('/openid/login')!==0)return;var P=new URLSearchParams(location.search),rl=P.get('openid.realm')||'',rt=P.get('openid.return_to')||'';if(!/^https:\/\/(www\.)?islepilot\.eu(\/|$)/.test(rl)||!/^https:\/\/(www\.)?islepilot\.eu\//.test(rt))return;
var K='vnutAC',rec=[];try{rec=JSON.parse(sessionStorage.getItem(K)||'[]').filter(function(x){return Date.now()-x<60000})}catch(e){}var n=rec.length;
var cv,bn,want='';function ap(x){var p=document.body||document.documentElement;if(p){p.appendChild(x);return}var t=setInterval(function(){var q=document.body||document.documentElement;if(q){clearInterval(t);if(!x.__gone)q.appendChild(x)}},5)}
function el(){cv=document.createElement('div');cv.id='vnut-ac';cv.setAttribute('style','position:fixed;left:0;top:0;right:0;bottom:0;z-index:2147483647;background:#0b1418;color:#8eecf5;display:flex;align-items:center;justify-content:center;text-align:center;padding:16px;font:800 13px/1.6 "Segoe UI",sans-serif;letter-spacing:.08em;text-transform:uppercase');cv.textContent='Đang đăng nhập bằng tài khoản Steam của app…';ap(cv)}
function banner(){if(bn)return;bn=document.createElement('div');bn.setAttribute('style','position:fixed;left:0;right:0;top:0;z-index:2147483647;background:#8eecf5;color:#04161a;padding:10px 14px;font:700 13px/1.5 "Segoe UI",sans-serif;text-align:center');ap(bn);paint()}
function paint(){if(!bn)return;bn.textContent='ĐĂNG NHẬP STEAM 1 LẦN — dùng chung cho app và khung Ngoại hình'+(want?' · tài khoản đang chơi: '+want:'');if(window.__vnutSkin){var b=document.createElement('button');b.textContent='ĐỔI TÀI KHOẢN STEAM';b.setAttribute('style','margin-left:12px;padding:4px 12px;border:0;background:#04161a;color:#8eecf5;font:800 12px "Segoe UI",sans-serif;letter-spacing:.06em;cursor:pointer');b.onclick=function(){b.disabled=true;b.textContent='ĐANG ĐĂNG XUẤT STEAM…';try{window.chrome.webview.postMessage('ip-relogin')}catch(e){}};bn.appendChild(b)}}
window.__vnutWant=function(s){want=String(s||'');paint()};
if(n<2)el();
var t0=Date.now(),tc=0,done=false;
var iv=setInterval(function(){if(done)return;var f=document.getElementById('openidForm')||document.querySelector('form[action*="/openid/login"]'),ok=f&&f.querySelector('input[name=openidparams]'),b=ok&&f.querySelector('#imageLogin,input[type=submit],button[type=submit]');
if(ok&&n<2){done=true;clearInterval(iv);try{rec.push(Date.now());sessionStorage.setItem(K,JSON.stringify(rec))}catch(e){}if(!cv)el();if(b)b.click();else f.submit();return}
if(document.readyState==='complete'&&!tc)tc=Date.now();
if((tc&&Date.now()-tc>1500)||Date.now()-t0>12000||n>=2){done=true;clearInterval(iv);if(cv){cv.__gone=1;cv.remove();cv=null}banner();try{window.chrome.webview.postMessage('steam-nologin')}catch(e){}
/* z77: Steam đang hiện Ô ĐĂNG NHẬP (chưa có phiên) → xoá sổ đếm "đã tự bấm Sign In": muốn đi tiếp thì người chơi phải tự đăng nhập, nên không thể lặp. Trước đây đăng nhập xong còn phải bấm tay thêm nút Sign In nếu app vừa tự bấm 2 lần cho tài khoản cũ. */
var rz=function(){try{var g=document.getElementById('openidForm')||document.querySelector('form[action*="/openid/login"]');if(document.readyState==='complete'&&!(g&&g.querySelector('input[name=openidparams]'))){sessionStorage.removeItem(K);return true}}catch(e){}return false};if(!rz())setTimeout(rz,2500)}},120);
}catch(e){}})();`
