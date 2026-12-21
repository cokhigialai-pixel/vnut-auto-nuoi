package main

// TỰ VÀO SERVER — phần chạy trong OVERLAY: MÀN HÌNH CHỜ + GIỌNG ĐỌC.
//
// 9/12: bản đầu — overlay tự "mượn chuột" bấm trên menu của game. 11/12 (z56–z57): bỏ màn hình chờ, giọng đọc rồi bỏ hẳn.
// 12/12 (z88): làm lại theo cách KHÔNG dùng chuột / bàn phím (Windows bảo game tự bấm nút của chính nó — uiajoin.go, chạy trong
// tiến trình phụ --uiajoin do launcher gọi). Overlay không bấm gì nữa, chỉ:
//   · hiện lại màn hình chờ (cover.go) theo từng bước của tiến trình phụ: mở game → tìm máy chủ → kết nối → tải bản đồ;
//   · đọc lại giọng AI từng bước (lj0 … lj4; z89: lj0 cắt bỏ câu chào mừng, lj3 cắt bỏ "chúc bạn chơi vui" theo yêu cầu);
//   · tắt tiếng game trong lúc màn hình chờ đang hiện, bật lại khi tắt màn hình chờ (như bản cũ).
//
// Launcher bấm VÀO SERVER → ghi autojoin.txt ("giờ|giọng") + chạy tiến trình phụ. Tiến trình phụ ghi join-status.txt
// ("giai đoạn|chữ") và kết quả cuối autojoin-result.txt ("1|…" / "0|…"). Người chơi bấm ESC trên màn hình chờ → overlay ghi
// join-huy.txt để tiến trình phụ dừng.

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

func ajReqFile() string    { return filepath.Join(baseDir, "autojoin.txt") }
func ajResultFile() string { return filepath.Join(baseDir, "autojoin-result.txt") }

// ajRequest: launcher gọi khi bấm VÀO SERVER.
func ajRequest(voice bool) {
	v := "0"
	if voice {
		v = "1"
	}
	_ = os.WriteFile(ajReqFile(), []byte(strconv.FormatInt(time.Now().Unix(), 10)+"|"+v), 0o644)
}

var ajVoice atomic.Bool

// ajSay: đọc câu thu sẵn trong app (voice/<k>.mp3) nếu người chơi bật "Giọng đọc khi vào server" trong launcher.
//
//	lj0 "Launcher đang tự động vào server, bạn chờ một chút nhé" (màn hình chờ vừa hiện)
//	lj1 "Đang tìm máy chủ Viet Nam Ultra" · lj2 "Đã tìm thấy máy chủ, đang kết nối" · lj3 "Vào server thành công"
//	lj4 "Không tìm thấy máy chủ, bạn hãy nhấn nút ESC để tìm server thủ công nhé"
var (
	ajSayMu  sync.Mutex
	ajSayEnd time.Time
	ajSayLen = map[string]time.Duration{"lj0": 3600 * time.Millisecond, "lj1": 2500 * time.Millisecond, "lj2": 2900 * time.Millisecond, "lj3": 1700 * time.Millisecond, "lj4": 4900 * time.Millisecond}
)

// ajSay: không cắt ngang câu đang đọc — câu sau đợi câu trước đọc xong (câu cuối "vào thành công" thì đọc ngay).
func ajSay(k string) {
	if !ajVoice.Load() || baseDir == "" {
		return
	}
	ajSayMu.Lock()
	wait := time.Until(ajSayEnd)
	if k == "lj3" || wait < 0 {
		wait = 0
	}
	ajSayEnd = time.Now().Add(wait + ajSayLen[k] + 300*time.Millisecond)
	ajSayMu.Unlock()
	logf("tự vào server: giọng đọc %s", k)
	if wait > 0 {
		go func() { time.Sleep(wait); ajSayNow(k) }()
		return
	}
	ajSayNow(k)
}

func ajSayNow(k string) {
	b, err := voiceFS.ReadFile("voice/" + k + ".mp3")
	if err != nil {
		return // chưa có file giọng → im
	}
	dir := filepath.Join(baseDir, "voice")
	f := filepath.Join(dir, k+".mp3")
	if st, e := os.Stat(f); e != nil || st.Size() != int64(len(b)) {
		_ = os.MkdirAll(dir, 0o755)
		if os.WriteFile(f, b, 0o644) != nil {
			return
		}
	}
	voicePush("\x00" + f)
}

func ajResult(ok bool, msg string) {
	s := "0|"
	if ok {
		s = "1|"
	}
	_ = os.WriteFile(ajResultFile(), []byte(s+msg), 0o644)
	logf("tự vào server: %v %s", ok, msg)
}

var (
	ajCancel atomic.Bool  // người chơi bấm ESC trên màn hình chờ
	ajStep   atomic.Int32 // bước đang hiện trên màn hình chờ (0 mở game · 1 tìm máy chủ · 2 kết nối · 3 tải bản đồ)
	ajActive atomic.Bool  // màn hình chờ đang được giữ
)

// ajReadResult: kết quả của tiến trình phụ cho lượt bấm lúc reqAt ("1|…" / "0|…"); chưa có → "".
func ajReadResult(reqAt time.Time) string {
	fi, err := os.Stat(ajResultFile())
	if err != nil || fi.ModTime().Before(reqAt.Add(-2*time.Second)) {
		return ""
	}
	b, err := os.ReadFile(ajResultFile())
	if err != nil || len(b) < 2 || b[1] != '|' {
		return ""
	}
	return string(b)
}

// ajStage: giai đoạn tiến trình phụ đang làm (xem ujSay) → "" nếu chưa ghi.
func ajStage() string {
	b, err := os.ReadFile(ujStatusFile())
	if err != nil {
		return ""
	}
	if i := strings.IndexByte(string(b), '|'); i > 0 {
		return string(b[:i])
	}
	return ""
}

// ajLoop (chạy trong overlay): có yêu cầu từ launcher → theo tiến trình phụ, hiện màn hình chờ + đọc giọng.
func ajLoop() {
	first := true
	for {
		time.Sleep(500 * time.Millisecond)
		b, err := os.ReadFile(ajReqFile())
		if err != nil {
			first = false
			continue
		}
		raw := string(b)
		parts := strings.SplitN(strings.TrimSpace(raw), "|", 2)
		at, _ := strconv.ParseInt(parts[0], 10, 64)
		reqAt := time.Unix(at, 0)
		age := time.Since(reqAt)
		// yêu cầu quá cũ / giờ sai / app vừa mở mà thấy yêu cầu của lượt trước đã xong → bỏ
		if age > 8*time.Minute || age < -2*time.Minute || (first && age > time.Minute && !ujHelperAlive()) {
			_ = os.Remove(ajReqFile())
			first = false
			continue
		}
		first = false
		ajVoice.Store(len(parts) < 2 || parts[1] != "0")
		ajFollow(reqAt, raw)
		if nb, err := os.ReadFile(ajReqFile()); err == nil && string(nb) == raw { // xong lượt này (không có lượt bấm mới hơn)
			_ = os.Remove(ajReqFile())
		}
	}
}

// ajFollow: theo một lượt tự vào server từ đầu tới cuối.
func ajFollow(reqAt time.Time, raw string) {
	logf("tự vào server: launcher vừa bấm VÀO SERVER → màn hình chờ + giọng đọc (giọng: %v)", ajVoice.Load())
	ajCancel.Store(false)
	ajStep.Store(0)
	step := int32(0)
	seenHelper, said0, said1, said2 := false, false, false, false
	var goneAt, doneAt, coverAt time.Time
	for {
		time.Sleep(250 * time.Millisecond)
		if nb, err := os.ReadFile(ajReqFile()); err != nil || string(nb) != raw { // ESC (vòng màn hình chờ đã xoá yêu cầu) / người chơi bấm lại
			ajCoverStop()
			return
		}
		srv.Lock()
		state := srv.state
		srv.Unlock()
		// 1. đã vào hẳn trong server
		if srvWorld.Load() {
			if ajActive.Load() && state == "vnut" {
				ajCoverStop()
				ajSay("lj3")
				logf("tự vào server: đã vào Viet Nam Ultra → tắt màn hình chờ")
			} else {
				ajCoverStop() // đang ở sẵn trong server lúc bấm / vào server khác → không hiện gì
			}
			return
		}
		// 2. kết quả của tiến trình phụ
		res := ajReadResult(reqAt)
		if strings.HasPrefix(res, "0|") {
			logf("tự vào server: tiến trình phụ báo chưa vào được (%s)", res[2:])
			ajFailWait()
			return
		}
		if res == "1|"+errUjAlready.Error() { // lúc bấm game đang ở sẵn trong Viet Nam Ultra → không hiện gì
			ajCoverStop()
			return
		}
		if strings.HasPrefix(res, "1|") && doneAt.IsZero() {
			doneAt = time.Now()
		}
		// 3. tiến trình phụ không chạy / chết giữa chừng mà không để lại kết quả → thôi
		alive := ujHelperAlive()
		if alive {
			seenHelper, goneAt = true, time.Time{}
		} else if res == "" {
			if goneAt.IsZero() {
				goneAt = time.Now()
			}
			if (seenHelper && time.Since(goneAt) > 3*time.Second) || time.Since(reqAt) > 25*time.Second {
				logf("tự vào server: không thấy tiến trình phụ → tắt màn hình chờ")
				ajCoverStop()
				return
			}
		}
		// 4. đã bấm Connect + game đang vào mà 90 giây chưa vào hẳn
		if !doneAt.IsZero() && time.Since(doneAt) > 90*time.Second {
			ajResult(false, "đã bấm Connect nhưng chưa thấy game vào server")
			ajFailWait()
			return
		}
		if time.Since(reqAt) > 9*time.Minute {
			ajCoverStop()
			return
		}
		// bước của màn hình chờ theo giai đoạn của tiến trình phụ
		stage := ajStage()
		ns := step
		switch stage {
		case "play", "loc", "tim":
			ns = 1
		case "vao":
			ns = 2
		case "xong":
			ns = 3
		case "molai": // game phải mở lại → quay về bước "mở game"
			step, ns = 0, 0
		case "hang": // máy chủ đầy, đã vào hàng chờ → cất màn hình chờ cho người chơi thấy số thứ tự trong game
			logf("tự vào server: máy chủ đầy, đã vào hàng chờ → tắt màn hình chờ")
			ajCoverStop()
			return
		}
		if !doneAt.IsZero() {
			ns = 3
		}
		if ns > step {
			step = ns
		}
		ajStep.Store(step)
		if g := ajGameWindow(); g != 0 {
			ajCoverStart()
			if coverAt.IsZero() {
				coverAt = time.Now()
			}
		}
		// câu mở đầu: 1,5 giây sau khi màn hình chờ hiện lần đầu (đã sang bước tìm máy chủ rồi thì thôi, khỏi đọc ngược thứ tự)
		if !said0 && !coverAt.IsZero() && time.Since(coverAt) >= 1500*time.Millisecond {
			said0 = true
			if step == 0 {
				ajSay("lj0")
			}
		}
		if step >= 1 && !said1 && (said0 || coverAt.IsZero()) {
			said1 = true
			ajSay("lj1")
		}
		if step >= 2 && !said2 {
			said2 = true
			ajSay("lj2")
		}
	}
}

/* ---------- nhìn màn hình game (chỉ còn lệnh "screen" của phòng thử dùng) ---------- */

var ajBuf *dib

const ajW, ajH = 256, 144

// ajBlue: tỉ lệ điểm ảnh màu xanh menu (B lớn, trội hơn R/G) trong một vùng của khung game.
func ajBlue(g uintptr, x0, y0, x1, y1 float64) float64 {
	r, ok := gameClient(g)
	if !ok || r.W() < 320 || r.H() < 180 {
		return -1
	}
	if ajBuf == nil {
		if ajBuf = newDIB(ajW, ajH); ajBuf == nil {
			return -1
		}
	}
	scr, _, _ := pGetDC.Call(0)
	if scr == 0 {
		return -1
	}
	pSetStretchBltMode.Call(ajBuf.dc, 4)
	pStretchBlt.Call(ajBuf.dc, 0, 0, ajW, ajH, scr, uintptr(r.Left), uintptr(r.Top), uintptr(r.W()), uintptr(r.H()), 0x00CC0020|0x40000000)
	pReleaseDC.Call(0, scr)
	n, hit := 0, 0
	for y := int(y0 * ajH); y < int(y1*ajH); y++ {
		for x := int(x0 * ajW); x < int(x1*ajW); x++ {
			i := (y*ajW + x) * 4
			b, gg, rr := int(ajBuf.pix[i]), int(ajBuf.pix[i+1]), int(ajBuf.pix[i+2])
			n++
			if b > 120 && b-max(rr, gg) > 60 {
				hit++
			}
		}
	}
	if n == 0 {
		return -1
	}
	return float64(hit) / float64(n)
}

// ajScreen: "menu" (màn hình chính) / "browser" (danh sách server) / "" (khác).
func ajScreen(g uintptr) (string, string) {
	globe := ajBlue(g, .03, .04, .19, .33)
	drop := ajBlue(g, .82, .378, .915, .398)
	d := "globe=" + strconv.FormatFloat(globe, 'f', 2, 64) + " drop=" + strconv.FormatFloat(drop, 'f', 2, 64)
	switch {
	case drop > 0.6:
		return "browser", d
	case globe > 0.35 && drop < 0.2:
		return "menu", d
	}
	return "", d
}

// ajYield: cửa sổ đang dùng (fg) là của app khác (trình duyệt, Discord, thư mục… cả launcher của mình) → màn hình chờ phải
// nhường: nằm ngay trên game, dưới cửa sổ đó (cover.go). Không tính: chính game / màn hình chờ / cửa sổ của app này, màn hình nền +
// thanh tác vụ, và cửa sổ kiểu "luôn nằm trên" (lớp phủ Discord, thông báo, bảng âm lượng… — chúng tự nổi trên màn hình chờ).
func ajYield(fg, g uintptr) bool {
	if fg == 0 || fg == g || fg == cv.wnd {
		return false
	}
	pid := windowPID(fg)
	if pid == 0 || pid == windowPID(g) || int(pid) == os.Getpid() {
		return false
	}
	switch className(fg) {
	case "Shell_TrayWnd", "Shell_SecondaryTrayWnd", "Progman", "WorkerW", "":
		return false
	}
	return !cvTopmost(fg)
}

/* ---------- màn hình chờ ---------- */

// ajCoverStart: bắt đầu giữ màn hình chờ trên khung game (luồng riêng: bám theo cửa sổ game, nghe phím ESC).
func ajCoverStart() {
	if ajActive.Swap(true) {
		return
	}
	logf("tự vào server: hiện màn hình chờ (bước %d)", ajStep.Load())
	go func() {
		var g uintptr
		for i := 0; ajActive.Load(); i++ {
			if i%5 == 0 { // 4 lần / giây: tìm lại cửa sổ game LỚN NHẤT (lúc mới bật game chỉ có khung logo nhỏ)
				if g = ajGameWindow(); g == 0 {
					break
				}
				gmTick() // tắt tiếng game trong lúc màn hình chờ đang hiện
			}
			if i%2 == 0 { // 10 lần / giây: bám cửa sổ game + vẽ bước hiện tại. Người chơi sang app khác → màn hình chờ nằm dưới app đó
				// (vẫn che game, không tắt); quay lại game → lên trên lại.
				under := uintptr(0)
				if fg := foreground(); ajYield(fg, g) {
					under = fg
				}
				cvShow(g, int(ajStep.Load()), under)
			}
			if cvOn.Load() && cvFront.Load() && cvEsc() { // 20 lần / giây: phím ESC (chỉ khi game đang là cửa sổ đang dùng — bấm ESC ở app khác không tính)
				ajCancel.Store(true)
				_ = os.WriteFile(ujCancelFile(), []byte("esc"), 0o644) // bảo tiến trình phụ dừng
				_ = os.Remove(ajReqFile())                             // không tự vào nữa trong lần này
				ajResult(false, "người chơi bấm ESC, tự chọn server")
				logf("tự vào server: người chơi bấm ESC → tắt màn hình chờ")
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		ajActive.Store(false)
		cvHide()
		gameMute(false) // màn hình chờ tắt (vào hẳn server / lỗi / ESC) → bật lại tiếng game
	}()
}

func ajCoverStop() {
	if ajActive.Swap(false) {
		logf("tự vào server: tắt màn hình chờ")
	}
	cvHide()
}

// ajGameWindow: cửa sổ game đang hiện có diện tích lớn nhất (bỏ qua khung logo nhỏ lúc game mới bật).
func ajGameWindow() uintptr {
	var best uintptr
	var bestArea int32
	enumWindows(func(h uintptr) bool {
		if !isVisible(h) || !isGameProcess(windowPID(h)) {
			return true
		}
		if r, ok := gameClient(h); ok {
			if a := r.W() * r.H(); a > bestArea {
				bestArea, best = a, h
			}
		}
		return true
	})
	return best
}

// ajFailWait: tự vào thất bại → màn hình chờ chuyển sang "CHƯA VÀO ĐƯỢC SERVER · NHẤN ESC", đọc câu hướng dẫn,
// giữ tới khi người chơi bấm ESC (tối đa 25 giây) rồi tắt. Bấm TAB / tắt game cũng tắt luôn.
func ajFailWait() {
	if ajCancel.Load() { // chính người chơi bấm ESC → không cần nhắc
		ajCoverStop()
		return
	}
	g := ajGameWindow()
	if g == 0 {
		ajCoverStop()
		return
	}
	ajActive.Store(false) // dừng vòng màn hình chờ cũ (nó tự bật lại tiếng game)
	time.Sleep(300 * time.Millisecond)
	ajSay("lj4")
	end := time.Now().Add(25 * time.Second)
	for i := 0; time.Now().Before(end); i++ {
		if i%4 == 0 {
			if g = ajGameWindow(); g == 0 {
				break
			}
			under := uintptr(0)
			if fg := foreground(); ajYield(fg, g) {
				under = fg // người chơi đang ở cửa sổ khác → màn hình chờ nằm dưới cửa sổ đó
			}
			cvShow(g, 4, under)
		}
		if (cvOn.Load() && cvFront.Load() && cvEsc()) || tabIsOn() {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	cvHide()
	gameMute(false)
}

func srvIsVnutHost(h string) bool {
	for _, v := range vnutHosts {
		if h == v {
			return true
		}
	}
	return false
}
