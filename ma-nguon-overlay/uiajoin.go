package main

// z88: TỰ VÀO SERVER KHÔNG DÙNG CHUỘT / BÀN PHÍM — bản chạy thật (xem phần giải thích cách làm ở đầu uia.go).
//
// Trình tự (đã dò + chạy thật trên bản game 0.22.164, giao diện tiếng Anh, 12/12/2026):
//   1. Màn hình chính: nút Play là một nút không tên ("SButton") nằm ngay trước chữ "Play" trong cây → bảo game tự bấm (Invoke).
//   2. Màn hình danh sách server: ô chọn Session Filter (combobox) → đặt tiêu điểm (kiểm tra game đã nhận tiêu điểm) rồi gửi
//      tin nhắn phím Enter thẳng vào cửa sổ game (không qua bàn phím thật) để mở danh sách → bảo game chọn dòng "Unofficial".
//   3. Ô "Server Name Filter" → đặt chữ lọc (SetValue) → bấm Refresh (Invoke).
//   4. Dòng server có tên chứa chữ lọc → bấm (Invoke) → bảng bên phải hiện nút Connect → bấm (Invoke).
//   5. Đọc nhật ký game: thấy "LogNet: Browse: <IP Viet Nam Ultra>" là game đang vào server.
//
// Game chỉ trả lời Windows mỗi khung hình MỘT câu hỏi (30–120 câu / giây) → mọi bước đều hỏi ít nhất có thể:
// đi lần lượt các phần tử con của cửa sổ, mỗi phần tử chỉ hỏi loại + chữ, dừng ngay khi đủ thứ cần.
//
// Chạy trong một tiến trình phụ riêng (--uiajoin) do launcher gọi: có lỗi gì cũng không đụng tới overlay đang tự nuôi.
// Overlay chỉ đọc tiến trình (join-status.txt) để hiện màn hình chờ + đọc giọng (autojoin.go).

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const (
	ujMatch  = "vietnamultra"           // chữ lọc tên server (tên server: "VietNamUltra.Com - Free Dino - X5 Growth")
	ujPrefer = "your-server.example.com"       // nhiều dòng cùng khớp → ưu tiên dòng có tên bắt đầu như thế này
	ujFilter = "Unofficial"             // lựa chọn trong ô Session Filter
	ujMutex  = "Local\\VNUTTuVaoServer" // đang có một lượt tự vào server chạy (overlay / launcher dựa vào đây để biết nó còn sống)
)

var (
	errUjCancel  = errors.New("người chơi bấm ESC, tự chọn server")
	errUjAlready = errors.New("đang ở trong Viet Nam Ultra rồi")
	errUjNoTree  = errors.New("game đang chạy nhưng chưa nhận cài đặt trợ năng (game được mở trước khi launcher ghi cài đặt)")
)

func ujStatusFile() string { return filepath.Join(baseDir, "join-status.txt") }
func ujCancelFile() string { return filepath.Join(baseDir, "join-huy.txt") }

// ujCancelled: overlay ghi tệp này khi người chơi bấm ESC trên màn hình chờ.
func ujCancelled() bool {
	if baseDir == "" {
		return false
	}
	_, err := os.Stat(ujCancelFile())
	return err == nil
}

var pUjOpenMutexW = kernel32.NewProc("OpenMutexW")

// ujHelperAlive: tiến trình phụ tự vào server có đang chạy không.
func ujHelperAlive() bool {
	h, _, err := pUjOpenMutexW.Call(0x00100000, 0, uintptr(unsafe.Pointer(u16(ujMutex)))) // SYNCHRONIZE
	if h != 0 {
		pCloseHandle.Call(h)
		return true
	}
	return err == syscall.Errno(5) // có nhưng không được mở (khác mức quyền) → vẫn là đang chạy
}

/* ---------- nhật ký game ---------- */

var ujL struct {
	st   ujLogSt
	path string
	off  int64
}

// ujLogPoll: đọc phần nhật ký game mới ghi thêm (game mở lại → tệp mới / ngắn lại → đọc lại từ đầu).
func ujLogPoll() *ujLogSt {
	p := srvLogPath()
	fi, err := os.Stat(p)
	if p == "" || err != nil {
		return &ujL.st
	}
	if p != ujL.path || fi.Size() < ujL.off {
		ujL.st, ujL.path, ujL.off = ujLogSt{}, p, 0
	}
	if fi.Size() == ujL.off {
		return &ujL.st
	}
	f, err := os.Open(p)
	if err != nil {
		return &ujL.st
	}
	defer f.Close()
	for ujL.off < fi.Size() {
		n := fi.Size() - ujL.off
		if n > 8<<20 {
			n = 8 << 20
		}
		buf := make([]byte, n)
		k, _ := f.ReadAt(buf, ujL.off)
		if k <= 0 {
			break
		}
		ujL.off += int64(k)
		ujL.st.feed(string(buf[:k]))
	}
	return &ujL.st
}

/* ---------- đi cây giao diện của game ---------- */

var ujWalker uintptr // bộ duyệt cây (dùng trên một luồng)

type ujEl struct {
	el   uintptr
	ct   int
	name string
}

func ujNorm(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

func (e ujEl) is(ct int, name string) bool { return e.ct == ct && ujNorm(e.name) == ujNorm(name) }

func (e ujEl) has(ct int, prefix string) bool {
	return e.ct == ct && strings.HasPrefix(ujNorm(e.name), ujNorm(prefix))
}

func ujRelease(el *uintptr) {
	if *el != 0 {
		comCall(*el, 2)
		*el = 0
	}
}

// ujKids: đi lần lượt các con trực tiếp của p. fn trả về (giữ tham chiếu, dừng). Trả về số phần tử đã xem.
func ujKids(p uintptr, max int, fn func(k ujEl) (keep, stop bool)) (int, error) {
	if ujWalker == 0 {
		if int32(uiaCall(uiaAuto, 16, uintptr(unsafe.Pointer(&ujWalker)))) < 0 || ujWalker == 0 { // get_RawViewWalker
			ujWalker = 0
			return 0, errors.New("Windows không cho bộ duyệt cây")
		}
	}
	var ch uintptr
	if hr := uiaCall(ujWalker, 4, p, uintptr(unsafe.Pointer(&ch))); int32(hr) < 0 { // GetFirstChildElement
		return 0, fmt.Errorf("game không trả lời (0x%08X)", uint32(hr))
	}
	n := 0
	for ch != 0 && n < max {
		n++
		k := ujEl{el: ch}
		if ct, ok := uiaInt(ch, 21); ok { // get_CurrentControlType
			k.ct = int(ct)
			k.name = uiaStr(ch, 23) // get_CurrentName
		}
		keep, stop := fn(k)
		var nx uintptr
		if !stop {
			uiaCall(ujWalker, 6, ch, uintptr(unsafe.Pointer(&nx))) // GetNextSiblingElement
		}
		if !keep {
			comCall(ch, 2)
		}
		ch = nx
		if stop {
			break
		}
	}
	if ch != 0 {
		comCall(ch, 2)
	}
	return n, nil
}

// ujRect: khung của phần tử trên màn hình; vis=false khi phần tử đang ẩn (game trả khung 0×0).
func ujRect(el uintptr) (RECT, bool) {
	var r RECT
	if el == 0 || int32(uiaCall(el, 43, uintptr(unsafe.Pointer(&r)))) < 0 { // get_CurrentBoundingRectangle
		return r, false
	}
	return r, r.W() > 0 && r.H() > 0
}

func ujFirstChild(el uintptr) uintptr {
	var ch uintptr
	if ujWalker == 0 || el == 0 || int32(uiaCall(ujWalker, 4, el, uintptr(unsafe.Pointer(&ch)))) < 0 {
		return 0
	}
	return ch
}

func ujNext(el uintptr) uintptr {
	var nx uintptr
	if ujWalker == 0 || el == 0 || int32(uiaCall(ujWalker, 6, el, uintptr(unsafe.Pointer(&nx)))) < 0 {
		return 0
	}
	return nx
}

func ujInvoke(el uintptr, what string) error {
	if el == 0 {
		return fmt.Errorf("không có %s", what)
	}
	p := uiaPattern(el, 10000, &uiaIIDInvoke)
	if p == 0 {
		return fmt.Errorf("game không cho bấm %s", what)
	}
	defer comCall(p, 2)
	return uiaHr(uiaCall(p, 3), "bấm "+what)
}

// ujSay: báo tiến trình (launcher + overlay đọc tệp join-status.txt "giai đoạn|chữ") + ghi nhật ký.
// Giai đoạn: mo (chờ game mở) · menu (chờ màn hình chính) · molai (mở lại game) · play (đã bấm Play) · loc (chọn Unofficial)
// · tim (tìm trong danh sách) · vao (đã thấy server, đang bấm Connect) · hang (vào hàng chờ) · xong (game đang vào server).
var ujStatusFn func(stage, msg string)

func ujSay(stage, msg string) {
	uiaLog("[%s] %s", stage, msg)
	if ujStatusFn != nil {
		ujStatusFn(stage, msg)
	}
}

type ujBrowser struct {
	refresh, combo, edit, connect, joinq, marker uintptr
	seen                                         int
}

func (b *ujBrowser) free() {
	for _, p := range []*uintptr{&b.refresh, &b.combo, &b.edit, &b.connect, &b.joinq, &b.marker} {
		ujRelease(p)
	}
}

// ujScanBrowser: một lượt đi qua các phần tử của màn hình danh sách server, giữ lại những thứ cần bấm.
// Thứ tự trong cây (đã dò): … Refresh, Back, các nút tiêu đề cột …, Discord, Favorite, Leave Queue, Join Queue, Connect (bảng bên
// phải, ẩn tới khi chọn một dòng), chữ "Session Filter:", Ô CHỌN, các ô đánh dấu, ô gõ "Server Name Filter", (bảng mật khẩu ẩn:
// Connect, Cancel, ô gõ "Type Password"), chữ "Data Acquisition Failed", rồi tới các dòng server (mỗi dòng một nút), rồi "Quit"…
// Chưa ở màn hình danh sách (không thấy ô chọn đang hiện) → ok=false.
func ujScanBrowser(root uintptr) (b ujBrowser, ok bool, err error) {
	var pre []uintptr // các nút đứng trước ô chọn (theo thứ tự) — dự phòng khi giao diện không phải tiếng Anh
	edits := 0
	n, err := ujKids(root, 600, func(k ujEl) (bool, bool) {
		switch {
		case k.ct == 50000 && b.combo == 0: // nút, trước ô chọn
			switch {
			case b.refresh == 0 && k.has(50000, "refresh"):
				b.refresh = k.el
				comCall(k.el, 1)
			case k.has(50000, "join queue"):
				ujRelease(&b.joinq)
				b.joinq = k.el
				comCall(k.el, 1)
			case k.has(50000, "connect"):
				ujRelease(&b.connect)
				b.connect = k.el
				comCall(k.el, 1)
			}
			pre = append(pre, k.el)
			return true, false
		case k.ct == 50003 && b.combo == 0: // ô chọn Session Filter (ô chọn duy nhất của màn hình)
			if _, vis := ujRect(k.el); vis {
				b.combo = k.el
				return true, false
			}
		case k.ct == 50004 && b.combo != 0: // ô gõ: cái đầu = lọc tên server, cái sau = mật khẩu
			edits++
			if edits == 1 {
				b.edit = k.el
				return true, false
			}
		case k.ct == 50020 && edits >= 2 && b.marker == 0: // chữ đầu tiên sau ô mật khẩu = "Data Acquisition Failed": ngay sau nó là các dòng server
			b.marker = k.el
			return true, true
		}
		return false, false
	})
	b.seen = n
	// dự phòng theo vị trí (giao diện không phải tiếng Anh): Connect = nút cuối trước ô chọn; Join Queue = nút kề trước; Refresh = nút đang hiện đầu tiên
	if b.combo != 0 && len(pre) >= 5 {
		if b.connect == 0 {
			b.connect = pre[len(pre)-1]
			comCall(b.connect, 1)
		}
		if b.joinq == 0 {
			b.joinq = pre[len(pre)-2]
			comCall(b.joinq, 1)
		}
		if b.refresh == 0 {
			for _, p := range pre {
				if _, vis := ujRect(p); vis {
					b.refresh = p
					comCall(p, 1)
					break
				}
			}
		}
	}
	for _, p := range pre {
		comCall(p, 2)
	}
	if err != nil {
		b.free()
		return b, false, err
	}
	if b.combo == 0 || b.edit == 0 || b.refresh == 0 {
		b.free()
		return b, false, nil
	}
	return b, true, nil
}

// ujFindPlay: nút Play của màn hình chính (nút đứng ngay trước chữ "Play" và chứa chữ đó; không thấy chữ Play thì lấy nút cuối
// trước chữ "V:" — số phiên bản). Trả về thêm inBrowser=true nếu đang ở màn hình danh sách server rồi (thấy ô chọn đang hiện).
func ujFindPlay(root uintptr) (btn uintptr, inBrowser bool, seen int, err error) {
	var last, byPos uintptr
	seen, err = ujKids(root, 600, func(k ujEl) (bool, bool) {
		switch {
		case k.ct == 50003:
			if _, vis := ujRect(k.el); vis {
				inBrowser = true
				return false, true
			}
		case k.ct == 50000:
			ujRelease(&last)
			last = k.el
			return true, false
		case k.is(50020, "Play") && last != 0:
			if br, ok := ujRect(last); ok {
				if tr, ok2 := ujRect(k.el); ok2 && (tr.Left+tr.Right)/2 >= br.Left && (tr.Left+tr.Right)/2 < br.Right && (tr.Top+tr.Bottom)/2 >= br.Top && (tr.Top+tr.Bottom)/2 < br.Bottom {
					btn, last = last, 0
					return false, true
				}
			}
		case k.is(50020, "V:") && last != 0 && byPos == 0:
			byPos = last
			comCall(byPos, 1)
		}
		return false, false
	})
	ujRelease(&last)
	if btn == 0 && !inBrowser && byPos != 0 {
		if _, vis := ujRect(byPos); vis {
			btn, byPos = byPos, 0
			uiaLog("không thấy chữ Play (game không để tiếng Anh?) → lấy nút cuối cùng trước số phiên bản")
		}
	}
	ujRelease(&byPos)
	return
}

// ujComboList: danh sách lựa chọn của ô chọn đang MỞ (phần tử con loại "list"); ô chọn đang đóng → 0.
func ujComboList(combo uintptr) uintptr {
	var list, first uintptr
	ujKids(combo, 6, func(k ujEl) (bool, bool) {
		if k.ct == 50008 { // list
			list = k.el
			return true, true
		}
		if first == 0 {
			first = k.el
			return true, false
		}
		return false, false
	})
	if list == 0 { // không có phần tử loại "list" → lấy phần tử con đầu tiên (nếu có)
		list, first = first, 0
	}
	ujRelease(&first)
	return list
}

// ujSetFilter: đặt ô Session Filter sang lựa chọn mong muốn. Mở danh sách bằng tiêu điểm + tin nhắn phím Enter gửi thẳng vào
// cửa sổ game (không đụng bàn phím thật), rồi bảo game tự chọn dòng. AN TOÀN: chỉ gửi Enter khi game xác nhận ô chọn đang
// giữ tiêu điểm (Enter rơi vào chỗ khác có thể bấm nhầm thứ khác).
func ujSetFilter(combo uintptr, want string) error {
	for try := 0; try < 4; try++ {
		if ujCancelled() {
			return errUjCancel
		}
		list := ujComboList(combo) // ô chọn đang đóng thì không có phần tử con; mở ra thì có danh sách lựa chọn
		if list == 0 {
			if hr := uiaCall(combo, 3); int32(hr) < 0 { // SetFocus
				return fmt.Errorf("không đặt được tiêu điểm vào ô Session Filter (0x%08X)", uint32(hr))
			}
			focused := false
			for t := 0; t < 10 && !focused; t++ {
				time.Sleep(120 * time.Millisecond)
				v, ok := uiaInt(combo, 26) // get_CurrentHasKeyboardFocus
				focused = ok && v != 0
			}
			if !focused {
				uiaLog("ô Session Filter chưa nhận tiêu điểm (lần %d) → không gửi phím, thử lại", try+1)
				continue
			}
			if err := uiaVKey(0x0D); err != nil { // Enter (tin nhắn gửi thẳng vào cửa sổ game)
				return err
			}
			for t := 0; t < 20 && list == 0; t++ {
				time.Sleep(150 * time.Millisecond)
				list = ujComboList(combo)
			}
			if list == 0 {
				uiaLog("ô Session Filter chưa mở sau lần %d → thử lại", try+1)
				continue
			}
		}
		var item, second uintptr
		idx := 0
		var names []string
		ujKids(list, 20, func(k ujEl) (bool, bool) {
			idx++
			names = append(names, k.name)
			if item == 0 && strings.HasPrefix(ujNorm(k.name), ujNorm(want)) {
				item = k.el
				return true, true
			}
			if idx == 2 {
				second = k.el
				return true, false
			}
			return false, false
		})
		comCall(list, 2)
		if item == 0 && second != 0 { // không thấy chữ "Unofficial" (không phải tiếng Anh) → lựa chọn thứ hai
			item, second = second, 0
			uiaLog("không thấy lựa chọn %q trong %q → lấy lựa chọn thứ hai", want, names)
		}
		ujRelease(&second)
		if item == 0 {
			uiaLog("danh sách Session Filter mở rồi nhưng chưa có dòng nào → thử lại")
			time.Sleep(400 * time.Millisecond)
			continue
		}
		p := uiaPattern(item, 10010, &uiaIIDSelItem)
		if p == 0 {
			comCall(item, 2)
			return errors.New("game không cho chọn dòng trong ô Session Filter")
		}
		hr := uiaCall(p, 3) // Select
		if int32(hr) < 0 {
			comCall(p, 2)
			comCall(item, 2)
			return fmt.Errorf("chọn %s: game trả lỗi 0x%08X", want, uint32(hr))
		}
		// chọn xong game tự đóng danh sách. Còn mở → chờ thêm, rồi chọn lại một lần (không gửi phím mù).
		closed := false
		for t := 0; t < 10 && !closed; t++ {
			time.Sleep(150 * time.Millisecond)
			l2 := ujComboList(combo)
			if closed = l2 == 0; !closed {
				comCall(l2, 2)
				if t == 5 {
					uiaCall(p, 3)
				}
			}
		}
		comCall(p, 2)
		comCall(item, 2)
		if !closed {
			uiaLog("đã chọn %s nhưng danh sách lựa chọn còn mở (vẫn làm tiếp — các bước sau không cần nó đóng)", want)
		}
		return nil
	}
	return errors.New("không mở được ô Session Filter")
}

// ujFindRow: dòng server có tên chứa chữ lọc (nhiều dòng khớp → ưu tiên dòng có tên bắt đầu bằng ujPrefer).
// Đi từ mốc (ngay trước các dòng server); không có mốc thì đi cả cây. rows = số dòng server đang có (-1 = không đếm).
func ujFindRow(root, marker uintptr, match string) (row uintptr, rows int) {
	match = strings.ToLower(match)
	var fallback uintptr
	take := func(k ujEl) (found bool) { // true = đúng dòng ưu tiên → dừng
		if k.ct != 50000 || !strings.Contains(strings.ToLower(k.name), match) {
			return false
		}
		if strings.HasPrefix(ujNorm(k.name), ujPrefer) {
			row = k.el
			comCall(row, 1)
			return true
		}
		if fallback == 0 {
			fallback = k.el
			comCall(fallback, 1)
		}
		return false
	}
	if marker != 0 {
		el := ujNext(marker)
		for i := 0; el != 0 && i < 400; i++ {
			k := ujEl{el: el}
			if ct, ok := uiaInt(el, 21); ok {
				k.ct = int(ct)
				k.name = uiaStr(el, 23)
			}
			if k.ct != 50000 || k.has(50000, "quit") { // hết các dòng server
				break
			}
			rows++
			if take(k) {
				break
			}
			nx := ujNext(el)
			comCall(el, 2)
			el = nx
		}
		ujRelease(&el)
	} else {
		rows = -1
		ujKids(root, 800, func(k ujEl) (bool, bool) { return false, take(k) })
	}
	if row == 0 {
		row, fallback = fallback, 0
	}
	ujRelease(&fallback)
	return row, rows
}

// ujRun: chạy trọn trình tự từ lúc game mở tới lúc game bắt đầu vào server. maxWait = thời gian tối đa cho cả việc.
func ujRun(match string, maxWait time.Duration) error {
	t0 := time.Now()
	deadline := t0.Add(maxWait)
	left := func() bool { return time.Now().Before(deadline) && !ujCancelled() }
	fail := func(msg string) error {
		if ujCancelled() {
			return errUjCancel
		}
		return errors.New(msg)
	}
	uiaWinClass, uiaAnyProc, uiaPin = "UnrealWindow", false, 0
	uiaDropRoot()
	ujRelease(&ujWalker)
	ujL.path = ""               // đọc lại nhật ký game từ đầu cho lượt này
	fresh := uiaUEWindow() == 0 // lúc bắt đầu game chưa có cửa sổ chính (launcher vừa bảo Steam mở game)

	// 0. cửa sổ chính của game
	ujSay("mo", "Đang chờ game mở…")
	for uiaHwnd() == 0 {
		if !left() {
			return fail("game chưa mở cửa sổ")
		}
		if time.Since(t0) > 90*time.Second && len(gamePIDs(procList())) == 0 {
			return fail("Steam chưa mở được The Isle (kiểm tra Steam đang chạy và game không đang cập nhật)")
		}
		time.Sleep(700 * time.Millisecond)
	}
	// 0b. chờ nhật ký game báo đã tới màn hình chính rồi mới hỏi game lần đầu (không gõ cửa game lúc nó còn đang khởi động).
	// Game vừa được mở cho lượt này → chỉ tin dòng trạng thái ghi SAU lúc bắt đầu (nhật ký của lần chơi trước còn dòng cũ).
	ujSay("menu", "Đang chờ màn hình chính của game…")
	for {
		st := ujLogPoll()
		if !fresh && st.InSrv { // game mở sẵn và đang ở trong một server
			if srvIsVnutHost(st.Host) {
				return errUjAlready
			}
			return fail("game đang ở trong server khác — thoát ra màn hình chính rồi bấm lại")
		}
		if st.RP == "TI_MainMenu" && (!fresh || st.RPAt == 0 || st.RPAt >= t0.UnixMilli()-3000) {
			break
		}
		if !left() {
			return fail("game chưa tới màn hình chính")
		}
		if uiaHwnd() == 0 && len(gamePIDs(procList())) == 0 {
			return fail("game đã đóng")
		}
		time.Sleep(500 * time.Millisecond)
	}
	time.Sleep(1500 * time.Millisecond)

	// 1. màn hình chính → bấm Play
	var b ujBrowser
	defer b.free()
	inBrowser, empty := false, 0
	phase := time.Now().Add(75 * time.Second)
	for {
		if !left() || time.Now().After(phase) {
			return fail("không thấy nút Play ở màn hình chính của game")
		}
		if uiaHwnd() == 0 {
			return fail("game đã đóng")
		}
		root, err := uiaGetRoot()
		if err != nil {
			time.Sleep(time.Second)
			continue
		}
		btn, inB, seen, err := ujFindPlay(root)
		if err != nil {
			uiaDropRoot()
			time.Sleep(time.Second)
			continue
		}
		if inB {
			inBrowser = true
			uiaLog("game đang ở sẵn màn hình danh sách server")
			break
		}
		if btn != 0 {
			err := ujInvoke(btn, "nút Play")
			comCall(btn, 2)
			if err != nil {
				return fail(err.Error())
			}
			ujSay("play", "Đã bấm Play, đang mở danh sách server…")
			break
		}
		if seen < 8 { // game chưa đưa giao diện ra (chưa bật trợ năng, hoặc vừa mới hỏi lần đầu)
			if empty++; empty >= 22 && ujLogPoll().RP == "TI_MainMenu" {
				return errUjNoTree
			}
		} else {
			empty = 0
		}
		time.Sleep(900 * time.Millisecond)
	}

	// 2. màn hình danh sách server
	phase = time.Now().Add(35 * time.Second)
	again := false
	for {
		if !left() || time.Now().After(phase) {
			return fail("bấm Play nhưng không thấy danh sách server")
		}
		root, err := uiaGetRoot()
		if err != nil {
			return fail(err.Error())
		}
		var ok bool
		b, ok, err = ujScanBrowser(root)
		if err != nil {
			uiaDropRoot()
			time.Sleep(700 * time.Millisecond)
			continue
		}
		if ok {
			break
		}
		if !inBrowser && !again && time.Until(phase) < 20*time.Second { // 15 giây chưa thấy danh sách → bấm Play lần nữa
			again = true
			if btn, inB, _, _ := ujFindPlay(root); btn != 0 {
				uiaLog("15 giây chưa thấy danh sách server → bấm Play lần nữa")
				_ = ujInvoke(btn, "nút Play")
				comCall(btn, 2)
			} else if inB {
				inBrowser = true
			}
		}
		time.Sleep(700 * time.Millisecond)
	}
	uiaLog("màn hình danh sách server: đã thấy ô chọn, ô lọc tên, nút Refresh (xem %d phần tử) · Connect=%v JoinQueue=%v mốc=%v", b.seen, b.connect != 0, b.joinq != 0, b.marker != 0)

	// 3. Session Filter → Unofficial
	ujSay("loc", "Đang chọn nhóm server Unofficial…")
	if err := ujSetFilter(b.combo, ujFilter); err != nil {
		return fail(err.Error())
	}

	// 4. lọc tên + Refresh. Mỗi lần Refresh game tải danh sách lại từ đầu → mỗi lần chờ 15 giây rồi mới Refresh lại.
	bs, _, _ := pUiaSysAllocString.Call(uintptr(unsafe.Pointer(u16(match))))
	if p := uiaPattern(b.edit, 10002, &uiaIIDValue); p != 0 && bs != 0 {
		hr := uiaCall(p, 3, bs) // SetValue
		comCall(p, 2)
		if int32(hr) < 0 {
			uiaLog("đặt chữ lọc tên server lỗi 0x%08X → vẫn tìm trong cả danh sách", uint32(hr))
		}
	}
	if bs != 0 {
		pUiaSysFreeString.Call(bs)
	}
	ujSay("tim", "Đang tìm Viet Nam Ultra trong danh sách…")
	root, err := uiaGetRoot()
	if err != nil {
		return fail(err.Error())
	}
	var row uintptr
	defer ujRelease(&row)
	tFind := time.Now()
	for round := 0; row == 0; round++ {
		if !left() || round >= 5 {
			return fail("không thấy Viet Nam Ultra trong danh sách (máy chủ đang tắt / đang khởi động lại?)")
		}
		if round == 2 { // 2 lượt chưa thấy → có thể ô Session Filter chưa nhận lựa chọn → chọn lại một lần
			if err := ujSetFilter(b.combo, ujFilter); err != nil {
				uiaLog("chọn lại Session Filter: %v", err)
			}
		}
		if err := ujInvoke(b.refresh, "nút Refresh"); err != nil {
			return fail(err.Error())
		}
		rows := 0
		for t := 0; t < 30 && row == 0 && left(); t++ {
			time.Sleep(500 * time.Millisecond)
			row, rows = ujFindRow(root, b.marker, match)
		}
		if row == 0 {
			uiaLog("Refresh lần %d: 15 giây chưa thấy server (danh sách đang có %d dòng) → Refresh lại", round+1, rows)
		}
	}
	uiaLog("thấy Viet Nam Ultra trong danh sách sau %.1f giây", time.Since(tFind).Seconds())

	// 5. bấm dòng server → bảng bên phải hiện nút Connect → bấm
	ujSay("vao", "Đã thấy Viet Nam Ultra, đang vào…")
	br0 := ujLogPoll().Browses
	queued := false
	for try := 0; ; try++ {
		if !left() || try >= 6 {
			return fail("đã chọn server nhưng nút Connect không hiện")
		}
		if err := ujInvoke(row, "dòng Viet Nam Ultra"); err != nil { // dòng vừa bị danh sách vẽ lại → tìm lại
			uiaLog("%v → tìm lại dòng", err)
			ujRelease(&row)
			for t := 0; t < 12 && row == 0 && left(); t++ {
				time.Sleep(400 * time.Millisecond)
				row, _ = ujFindRow(root, b.marker, match)
			}
			if row == 0 {
				return fail("dòng Viet Nam Ultra vừa biến mất khỏi danh sách")
			}
			continue
		}
		done := false
		for t := 0; t < 14 && !done; t++ {
			time.Sleep(200 * time.Millisecond)
			if t == 7 { // 1,4 giây chưa thấy nút → đọc lại màn hình (phòng khi game dựng lại bảng bên phải)
				if nb, ok, _ := ujScanBrowser(root); ok {
					b.free()
					b = nb
				}
			}
			if _, vis := ujRect(b.connect); vis {
				if err := ujInvoke(b.connect, "nút Connect"); err != nil {
					return fail(err.Error())
				}
				done = true
			} else if _, vis := ujRect(b.joinq); vis {
				if err := ujInvoke(b.joinq, "nút Join Queue"); err != nil {
					return fail(err.Error())
				}
				done, queued = true, true
			}
		}
		if done {
			break
		}
	}
	if queued {
		ujSay("hang", "Máy chủ đang đầy → đã vào hàng chờ, tới lượt game sẽ tự vào")
	}

	// 6. nhật ký game: game bắt đầu vào đúng Viet Nam Ultra chưa
	wait := 45 * time.Second
	if queued {
		wait = 20 * time.Minute
	}
	end := time.Now().Add(wait)
	for time.Now().Before(end) {
		if st := ujLogPoll(); st.Browses > br0 && st.Host != "" {
			if srvIsVnutHost(st.Host) {
				ujSay("xong", "Đang vào Viet Nam Ultra…")
				return nil
			}
			return fail("game lại vào server khác (" + st.Host + ")")
		}
		if ujCancelled() {
			return errUjCancel
		}
		if uiaHwnd() == 0 {
			return fail("game đã đóng")
		}
		time.Sleep(400 * time.Millisecond)
	}
	return fail("đã bấm Connect nhưng game chưa vào server")
}

/* ---------- tiến trình phụ của launcher: --uiajoin ---------- */

// uiaJoinMain: launcher gọi sau khi bấm VÀO SERVER. Tự chạy trình tự, ghi tiến trình vào join-status.txt ("giai đoạn|chữ"),
// kết quả cuối vào autojoin-result.txt ("1|…" / "0|…") để launcher + overlay hiện.
func uiaJoinMain() {
	runtime.LockOSThread()
	initDPI()
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		os.Exit(2)
	}
	baseDir = filepath.Join(base, "VNUTAutoNuoi")
	uiaOutDir = baseDir
	_ = os.MkdirAll(baseDir, 0o755)
	if h, _, err := pCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(u16(ujMutex)))); h == 0 || err == syscall.Errno(183) { // ERROR_ALREADY_EXISTS
		os.Exit(0) // đang có một lượt tự vào server chạy rồi
	}
	_ = os.Remove(ujCancelFile())
	uiaLogFile, _ = os.OpenFile(filepath.Join(baseDir, "join-log.txt"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	uiaT0 = time.Now()
	ujStatusFn = func(stage, msg string) {
		_ = os.WriteFile(ujStatusFile(), []byte(stage+"|"+msg), 0o644)
	}
	code := 0
	defer func() {
		if r := recover(); r != nil {
			uiaLog("LỖI BẤT NGỜ: %v", r)
			ajResult(false, "lỗi bất ngờ trong lúc tự vào server")
			code = 3
		}
		uiaDropRoot()
		ujRelease(&ujWalker)
		uiaLog("KẾT THÚC (mã %d) · %d câu hỏi · %d lỗi", code, uiaCalls.Load(), uiaErrs.Load())
		_ = os.Remove(ujStatusFile())
		_ = os.Remove(ujCancelFile())
		os.Exit(code)
	}()
	uiaLog("tự vào server · bản %s %s · tiến trình %d", appVersion, buildTag, os.Getpid())
	if err := uiaInitCOM(); err != nil {
		uiaLog("%v", err)
		ajResult(false, "Windows không cho dùng trợ năng")
		code = 2
		return
	}
	err := ujRun(ujMatch, 6*time.Minute)
	if err == errUjNoTree { // game mở từ trước khi có cài đặt → đang ở màn hình chính thì đóng + mở lại game một lần rồi làm lại
		uiaLog("%v → đóng game (đang ở màn hình chính) rồi mở lại", err)
		ujSay("molai", "Đang mở lại game để nhận cài đặt mới…")
		uiaDropRoot()
		ujRelease(&ujWalker)
		if _, e := uiaStep(uiCmd{Op: "closegame", Arg: "45"}, new(int)); e == nil {
			time.Sleep(4 * time.Second)
			if _, e2 := uiaStep(uiCmd{Op: "launchgame"}, new(int)); e2 == nil {
				err = ujRun(ujMatch, 6*time.Minute)
				if err == errUjNoTree {
					err = errors.New("game không nhận cài đặt trợ năng")
				}
			} else {
				err = e2
			}
		} else {
			err = e
		}
	}
	switch {
	case err == nil:
		ajResult(true, "đang vào Viet Nam Ultra")
	case err == errUjAlready:
		uiaLog("%v", err)
		ajResult(true, err.Error())
	case err == errUjCancel:
		uiaLog("DỪNG: %v", err)
		ajResult(false, err.Error())
		code = 4
	default:
		uiaLog("KHÔNG VÀO ĐƯỢC: %v", err)
		ajResult(false, err.Error())
		code = 1
	}
}
