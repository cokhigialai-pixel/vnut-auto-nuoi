package main

// Nối khung thông báo kiểu rừng (jpop.go) với Windows: chữ vẽ bằng GDI, đặt lên màn hình bằng UpdateLayeredWindow.

import (
	"fmt"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"
)

var pGetTextMetricsW = gdi32.NewProc("GetTextMetricsW")

type textMetricW struct {
	Height, Ascent, Descent, InternalLeading, ExternalLeading, AveCharWidth, MaxCharWidth, Weight, Overhang, DigitizedAspectX, DigitizedAspectY int32
	FirstChar, LastChar, DefaultChar, BreakChar                                                                                                 uint16
	Italic, Underlined, StruckOut, PitchAndFamily, CharSet                                                                                      byte
}

const jpDTNoClip = 0x100

var jpTextCache = map[string]*jpMask{}

func init() { jpTextFn = jpTextGDI }

// mặt nạ chữ: vẽ chữ trắng trên nền đen ở cỡ gấp đôi rồi thu nhỏ (chữ mượt)
// z111: nhãn + popup xổ số vẽ chữ trên luồng riêng (cùng lúc với popup hạ gục trên luồng giao diện) → khoá bộ nhớ chữ
var jpTextMu sync.Mutex

func jpTextGDI(s, face string, em float64, weight int) *jpMask {
	jpTextMu.Lock()
	defer jpTextMu.Unlock()
	// z205 (14/12 17:45, chủ server: viền số to bị rỗ): GDI không khử răng cưa chữ quá lớn ("too large" — xem LOGFONT) → trước đây
	// vẽ gấp 2 rồi gộp 2×2 chỉ còn 5 mức mép → số % to của khung tự nuôi lởm chởm. Chữ to vẽ dày hơn: ≥ 30 điểm ảnh gấp 4 (17 mức),
	// ≥ 60 điểm ảnh gấp 6 (37 mức) → mép mịn. Chữ nhỏ giữ gấp 2 như cũ.
	ss := int32(2)
	if em >= 30 {
		ss = 4
	}
	if em >= 60 {
		ss = 6
	}
	size := int32(math.Round(em * float64(ss)))
	if size < 6 {
		size = 6
	}
	ff, capK := "Bahnschrift", 0.70
	if face == "serif" {
		ff, capK = "Palatino Linotype", 0.69
	}
	key := fmt.Sprintf("%s|%s|%d|%d|%d", s, ff, size, weight, ss)
	if m := jpTextCache[key]; m != nil {
		return m
	}
	if len(jpTextCache) > 400 {
		jpTextCache = map[string]*jpMask{}
	}
	f := fontFace(size, weight, ff)
	scr, _, _ := pGetDC.Call(0)
	mdc, _, _ := pCreateCompatibleDC.Call(scr)
	pReleaseDC.Call(0, scr)
	pSelectObject.Call(mdc, f)
	var tm textMetricW
	pGetTextMetricsW.Call(mdc, uintptr(unsafe.Pointer(&tm)))
	tw := textW(mdc, s, f)
	pDeleteDC.Call(mdc)
	if tm.Height <= 0 {
		tm.Height, tm.Ascent = size*5/4, size
	}
	pad := size/4 + 2
	W, H := tw+2*pad+2, tm.Height+2*pad
	W += (ss - W%ss) % ss
	H += (ss - H%ss) % ss
	d := newDIB(W, H)
	if d == nil {
		return &jpMask{}
	}
	defer d.free()
	for i := range d.pix {
		d.pix[i] = 0
	}
	pSetBkMode.Call(d.dc, 1)
	drawText(d.dc, s, RECT{pad, pad, W, H}, f, 0xFFFFFF, DT_SINGLELINE|jpDTNoClip)
	pGdiFlush.Call()
	n := int(ss)
	w, h := int(W)/n, int(H)/n
	m := &jpMask{w: w, h: h, a: make([]float32, w*h)}
	row := int(W) * 4
	norm := float32(255 * n * n)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			v := 0
			for dy := 0; dy < n; dy++ {
				i := (y*n+dy)*row + x*n*4 + 1 // kênh xanh lá (chữ trắng trên nền đen)
				for dx := 0; dx < n; dx++ {
					v += int(d.pix[i+dx*4])
				}
			}
			m.a[y*w+x] = float32(v) / norm
		}
	}
	m.bx = float64(pad) / float64(ss)
	m.by = float64(pad+tm.Ascent) / float64(ss)
	m.adv = float64(tw) / float64(ss)
	m.cap = em * capK
	jpTextCache[key] = m
	return m
}

func jpBlit(hwnd uintptr, buf *dib, x, y, w, h int32) {
	pt, sz, src := ulwPoint{x, y}, ulwSize{w, h}, ulwPoint{0, 0}
	blend := uint32(0x01FF0000) // AC_SRC_OVER, 0, 255, AC_SRC_ALPHA
	pUpdateLayeredWindow.Call(hwnd, 0, uintptr(unsafe.Pointer(&pt)), uintptr(unsafe.Pointer(&sz)), buf.dc,
		uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), 2) // ULW_ALPHA
}

/* ---------- popup thông báo dưới đáy màn hình game ---------- */

var jpPop struct {
	b   *jpBase
	key string
}

var jpPopFail bool // khung mới bị lỗi → dùng lại khung cũ cho chắc chắn vẫn hiện thông báo

func jpRenderPop(hwnd uintptr, x, y, w, h int32) {
	if jpPopFail {
		hudRender(hwnd, "pop", x, y, w, h, 16*float64(h)/122)
		return
	}
	defer func() {
		if r := recover(); r != nil {
			jpPopFail = true
			logf("jpop: lỗi khi vẽ popup kiểu rừng: %v — chuyển sang khung cũ", r)
			hudRender(hwnd, "pop", x, y, w, h, 16*float64(h)/122)
		}
	}()
	pop.Lock()
	m, until, holdEnd, holdWhy, holdDur, seq := pop.m, pop.until, pop.holdEnd, pop.holdWhy, pop.holdDur, pop.seq
	pop.Unlock()
	if m.Kind == "intro" && introBlit(hwnd, x, y, w, h) { // z250
		return
	}
	sp, dy := popJP(m, until, holdEnd, holdWhy, holdDur)
	splash := popSplash.Load()
	if !popEFail { // z202: mẫu E
		st := 0
		switch {
		case splash:
			st = 4
		case !holdEnd.IsZero() && time.Until(holdEnd) > 0:
			st = 2
		case !holdEnd.IsZero():
			st = 3
		case m.Kind == "wait":
			st = 1
		}
		if popERender(hwnd, x, y, w, h, sp, dy, st) {
			return
		}
	}
	fw := w
	if splash { // popup chào: dựng khung đủ rộng rồi cắt khoảng giữa cho hẹp lại
		fw = int32(math.Round(float64(w) / jpSplashK))
		dy.Bar *= 0.54
	}
	key := fmt.Sprintf("%d|%dx%d|%s|L%d", seq, fw, h, sp.key(), langGen.Load())
	if jpPop.b == nil || jpPop.key != key {
		t0 := time.Now()
		jpPop.b = jpBuild(sp, int(fw), int(h))
		jpPop.key = key
		logf("jpop: dựng popup %dx%d tại (%d,%d) trong %v: %s", w, h, x, y, time.Since(t0).Round(time.Millisecond), sp.Title)
	}
	out := hudBuf(w, h)
	if out == nil {
		return
	}
	if splash {
		full := make([]byte, int(fw)*int(h)*4)
		jpPop.b.frame(dy, full)
		copy(out.pix, jpSplashSlice(full, int(fw), int(h), int(w)))
	} else {
		jpPop.b.frame(dy, out.pix)
	}
	jpBlit(hwnd, out, x, y, w, h)
}

func popJP(m hostMsg, until, holdEnd time.Time, holdWhy string, holdDur float64) (jpSpec, jpDyn) {
	title := strings.ToUpper(strings.TrimSpace(m.Title))
	if hl := strings.TrimSpace(m.HL); hl != "" {
		if title != "" {
			title += " · "
		}
		title += strings.ToUpper(hl)
	}
	kind := m.Kind
	label := map[string]string{"ok": "THÀNH CÔNG", "bad": "LỖI", "warn": "CHÚ Ý", "wait": "ĐANG CHỜ GAME"}[kind]
	icon := map[string]string{"ok": "v", "bad": "x", "warn": "!", "wait": "i"}[kind]
	if kind == "wait" { // 7/12: cất kho / lấy ra / hạ sát đang chờ game xử lý — đồng hồ đếm lên
		kind = "info"
	}
	if label == "" {
		label, kind, icon = "THÔNG BÁO", "info", "i"
	}
	if title == "" {
		title = label
	}
	txt := m.Line
	for _, x := range []string{m.Why, m.Fix, m.Next} {
		if x != "" {
			if txt != "" {
				txt += " · "
			}
			txt += x
		}
	}
	if txt == "" {
		txt = m.Note
	}
	sp := jpSpec{Title: title, Pill: label, Kind: kind, Icon: icon, Msg: txt, TitleK: 0.74}
	if popSplash.Load() { // 6/12: popup chào khi mở app
		sp.Kind, sp.Icon, sp.Pill, sp.Label, sp.Msg, sp.TitleK = "ok", "v", "VIET NAM ULTRA", "ĐANG MỞ", "", 0.5
	}
	if kind == "bad" && strings.Contains(title, "COMBAT") { // 7.9.153: popup khoá combat → cả khung màu đỏ
		sp.Tint = "red"
	}
	if m.Kind == "wait" || !holdEnd.IsZero() { // 8/12: đang cất kho / lấy ra / hạ sát / đứng yên → khung vàng cam cho dễ chú ý
		sp.Tint = "amber"
	}
	redDont := func(t string) string { // 8/12: chữ "đừng bấm lại" màu đỏ
		if i := strings.Index(t, "đừng bấm lại"); i >= 0 && !strings.ContainsAny(t, "\x01\x02") {
			return t[:i] + "\x02" + t[i:]
		}
		return t
	}
	sp.Msg = redDont(sp.Msg)
	var dy jpDyn
	total := 6.0
	if m.Sec > 0 {
		total = m.Sec
	}
	switch {
	case !holdEnd.IsZero() && time.Until(holdEnd) > 0: // đang phải đứng yên: đồng hồ đếm ngược
		left := time.Until(holdEnd)
		sp.Kind, sp.Icon, sp.Label, sp.Pill = "warn", "!", "ĐỨNG YÊN", "ĐỨNG YÊN"
		if holdWhy != "" {
			sp.Pill = strings.ToUpper(holdWhy)
		}
		s := int(math.Ceil(left.Seconds()))
		dy.Big, dy.BigKind = fmt.Sprintf("%02d:%02d", s/60, s%60), "warn"
		f := 1.0
		if holdDur > 0 {
			f = left.Seconds() / holdDur
		}
		dy.Bar, dy.Ring = f, f
	case !holdEnd.IsZero(): // đứng yên xong, chờ game xác nhận
		sp.Kind, sp.Icon, sp.Label = "ok", "v", "CHỜ GAME"
		if holdWhy != "" {
			sp.Pill = strings.ToUpper(holdWhy)
		}
		dy.Big, dy.BigKind, dy.Bar, dy.Ring = "✓", "ok", 1, 1
	case m.Kind == "ask88": // z220: bảng hỏi THẺ LỚN 88% — số 88% lớn, thanh đếm ngược 30 giây
		sp.Pill = "THẺ LỚN 88%"
		if n := strings.TrimSpace(m.Note); n != "" { // z222: dòng 2 = còn mấy thẻ / mấy lần
			sp.Pill = strings.ToUpper(n)
		}
		rem := time.Until(until).Seconds()
		if rem < 0 {
			rem = 0
		}
		dy.Big, dy.BigKind = "88%", "tab"
		f := math.Min(1, rem/total)
		dy.Bar, dy.Ring = f, f
	case m.Kind == "wait":
		el := total - time.Until(until).Seconds()
		if el < 0 {
			el = 0
		}
		s := int(el)
		dy.Big, dy.BigKind = fmt.Sprintf("%d:%02d", s/60, s%60), "tab"
		f := math.Min(1, el/30)
		dy.Bar, dy.Ring = f, f
		if el > 35 {
			sp.Pill = "GAME ĐANG BẬN"
			sp.Msg = redDont("Game đang bận · vẫn đang chờ, đừng bấm lại")
		}
	default:
		rem := time.Until(until).Seconds()
		if rem < 0 {
			rem = 0
		}
		dy.Big = fmt.Sprintf("%ds", int(math.Ceil(rem)))
		f := math.Min(1, rem/total)
		dy.Bar, dy.Ring = f, f
	}
	return sp, dy
}

/* ---------- popup HẠ GỤC trên đỉnh màn hình game ---------- */

func kpSize(k float64) (int32, int32) {
	if kpBOn { // 12/12 23:05: kiểu bảng tỉ số — khung 800 × 103 đơn vị (bảng 660), rộng 740 điểm ảnh ở 100% DPI
		w := int32(math.Round(740 * k))
		return w, int32(math.Round(float64(w) * kpBH / kpBW))
	}
	if kpNeonOn { // 12/12 tối: kiểu Neon — khung 924 × 160 đơn vị, rộng 600 điểm ảnh ở 100% DPI
		w := int32(math.Round(600 * k))
		return w, int32(math.Round(float64(w) * kpNH / kpNW))
	}
	w := int32(math.Round(jpPopW * k))
	return w, int32(math.Round(float64(w) * jpCHnb / jpCW)) // 7.9.31: killfeed thấp hơn (không có thanh thời gian)
}

func kpSpec(it *kpItem) jpSpec {
	d := it.d
	name := strings.TrimSpace(d.Victim)
	if name == "" {
		name = "Không rõ"
	}
	who := strings.TrimSpace(d.Killer)
	if who == "" && strings.TrimSpace(d.KSp) != "" { // 7.9.153: không có tên người chơi mà có loài → bị động vật AI giết
		who = "AI"
	} else if who == "" {
		who = "Không rõ"
	}
	vs := strings.TrimSpace(d.VSp + " " + d.VG)
	ks := strings.TrimSpace(d.KSp + " " + d.KG)
	// 7.9.32: dòng 1 = NGƯỜI HẠ → NẠN NHÂN, dòng 2 = loài hai bên
	sp := jpSpec{NoBox: true, ImgID: fmt.Sprintf("%p", it), Img: it.vIco, Img2: it.kIco} // 7.9.45: hình loài 2 bên
	switch d.Kind {
	case "pvp", "tk":
		sp.Pill, sp.Kind, sp.Icon = "HẠ GỤC", "bad", "x"
		if d.Kind == "tk" {
			sp.Pill, sp.Kind = "ĐỒNG ĐỘI", "tk"
		}
		sp.Title = strings.ToUpper(who) + "  →  " + strings.ToUpper(name)
		switch {
		case ks != "" && vs != "":
			sp.Msg = ks + "  hạ  " + vs
		case ks != "":
			sp.Msg = ks
		case vs != "":
			sp.Msg = "Nạn nhân: " + vs
		}
	default:
		sp.Pill, sp.Kind, sp.Icon = "MÔI TRƯỜNG", "ok", "leaf"
		sp.Title = strings.ToUpper(name)
		sp.Msg = "Chết do môi trường hoặc cất kho"
		if vs != "" {
			sp.Msg = vs + "  ·  " + sp.Msg
		}
	}
	if kpNeonOn { // 12/12 tối: kiểu Neon — ảnh đại diện 2 bên
		sp.Neon, sp.AvK, sp.AvV = true, it.kAv, it.vAv
		sp.KName, sp.VName = who, name
		sp.KSub, sp.VSub = strings.ToUpper(ks), strings.ToUpper(vs)
		sp.KSide, sp.VSide, sp.Tag = "cyan", "red", "ĐÃ HẠ"
		switch d.Kind {
		case "pvp":
			if who == "AI" {
				sp.KName = "KHỦNG LONG AI"
			}
		case "tk":
			sp.VSide, sp.Tag = "purple", "HẠ ĐỒNG ĐỘI"
		default:
			sp.KName, sp.KSub, sp.KSide, sp.KLeaf, sp.Img2, sp.AvK, sp.Tag = "MÔI TRƯỜNG", "HOẶC CẤT KHO", "green", true, nil, nil, "TỬ VONG"
		}
		// z110: tag bang hội 2 bên; cùng bang → HẠ NGƯỜI CÙNG BANG, 2 bang đang chiến tranh → CHIẾN TRANH BANG
		sp.VTag, sp.VTagC = it.vTag, it.vTagC
		if d.Kind == "pvp" || d.Kind == "tk" {
			sp.KTag, sp.KTagC = it.kTag, it.kTagC
			if sp.KTag != "" && sp.KTag == sp.VTag {
				sp.VSide, sp.Tag = "purple", "HẠ NGƯỜI CÙNG BANG"
			} else if kpAtWar(sp.KTag, sp.VTag) {
				sp.Tag = "CHIẾN TRANH BANG"
			}
		}
	}
	return sp
}

// vẽ lại khung hạ gục (thanh thời gian + vòng đếm chạy theo 5 giây)
func kpFrame(it *kpItem, now time.Time) {
	if it.jb == nil || it.buf == nil {
		return
	}
	defer func() {
		if r := recover(); r != nil {
			logf("jpop: lỗi khi vẽ lại popup hạ gục: %v", r)
			it.jb = nil
		}
	}()
	rem := kpShow.Seconds() // đang chạy vào: thanh thời gian còn đầy; tới giữa mới bắt đầu đếm 5 giây
	if !it.an.outAt.IsZero() {
		rem = 0
	} else if !it.an.shownAt.IsZero() {
		rem = math.Max(0, kpShow.Seconds()-now.Sub(it.an.shownAt).Seconds())
	}
	f := rem / kpShow.Seconds()
	dy := jpDyn{Bar: f, Ring: f}
	if it.vIco == nil {
		dy.Big = fmt.Sprintf("%ds", int(math.Ceil(rem)))
	}
	it.jb.frame(dy, it.buf.pix)
}

/* ---------- khung TỰ NUÔI dưới đáy màn hình game (cùng kiểu rừng với popup) ---------- */

var jpOv struct {
	b   *jpBase
	key string
}

var jpOvFail bool

func ovClock(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	s := int(d.Seconds())
	if s < 3600 {
		return fmt.Sprintf("%02d:%02d", s/60, s%60)
	}
	return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
}

// 13/12: loài máy chủ đang báo trên khung ("LOÀI · 45%" / "LOÀI") + lúc loài đó xuất hiện lần đầu (ms). Dòng trạng thái
// ("ĐANG LẤY DỮ LIỆU KHỦNG LONG", "CHỜ CON MỚI", "KHOÁ COMBAT"...) không phải loài → giữ loài đã biết.
var ovSrvSp struct {
	sync.Mutex
	sp string
	at int64
}

func ovSrvSpSeen(title string) int64 {
	sp := strings.TrimSpace(title)
	if i := strings.Index(sp, " · "); i > 0 {
		sp = strings.TrimSpace(sp[:i])
	}
	isSp := len(sp) >= 3
	for _, r := range sp {
		if !(r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_') {
			isSp = false
			break
		}
	}
	ovSrvSp.Lock()
	defer ovSrvSp.Unlock()
	if isSp && sp != ovSrvSp.sp {
		ovSrvSp.sp, ovSrvSp.at = sp, time.Now().UnixMilli()
	}
	return ovSrvSp.at
}

func ovJP() (jpSpec, jpDyn) {
	ov.Lock()
	on, start, line, sub, lockEnd := ov.on, ov.start, ov.line, ov.sub, ov.lockEnd
	ov.Unlock()
	title := strings.TrimSpace(line)
	if title == "" {
		title = "TỰ ĐỘNG NUÔI"
	}
	dy := jpDyn{Bar: -1}
	// "LOÀI · 45%" → thanh dưới = % trưởng thành
	if i := strings.LastIndex(title, " · "); i > 0 {
		var pct float64
		if _, err := fmt.Sscanf(strings.TrimSuffix(title[i+len(" · "):], "%"), "%g", &pct); err == nil {
			dy.Bar = math.Max(0, math.Min(1, pct/100))
		}
	}
	// 7/12: vừa spawn con khác mà web chưa gửi dữ liệu con mới → tên trên khung vẫn là con cũ. Lấy loài theo nhật ký game (có ngay)
	// 13/12: CHỈ khi lần vào khủng long trong nhật ký MỚI HƠN lần máy chủ đổi loài. Con nở từ tổ (dưới 25%) / đổi loài tại chỗ
	// không ghi nhật ký → trước đây khung đè loài đúng của máy chủ bằng loài con trước đó.
	srvAt := ovSrvSpSeen(title)
	if cls, at := lifeSpawnInfo(); cls != "" && at > srvAt {
		k := strings.ToUpper(cls)
		if len(k) > 5 {
			k = k[:5]
		}
		if !strings.Contains(strings.ToUpper(title), k) {
			title, dy.Bar = strings.ToUpper(cls), -1
		}
	}
	sp := jpSpec{Title: title, Msg: strings.TrimSpace(sub), TitleK: 0.66, BigK: 0.72}
	switch {
	case !lockEnd.IsZero() && time.Until(lockEnd) > 0:
		left := time.Until(lockEnd)
		sp.Pill, sp.Kind, sp.Icon = "KHOÁ COMBAT", "bad", "x"
		s := int(math.Ceil(left.Seconds()))
		dy.Big, dy.BigKind = fmt.Sprintf("%02d:%02d", s/60, s%60), ""
		dy.Ring = math.Min(1, left.Seconds()/900)
	case on:
		sp.Pill, sp.Kind, sp.Icon = "ĐANG TỰ ĐỘNG NUÔI KHỦNG LONG", "ok", "leaf" // z205 (14/12 17:46, chủ server): trước "ĐANG TỰ NUÔI"
		dy.Big, dy.BigKind = "00:00", "ok"
		if !start.IsZero() {
			dy.Big = ovClock(time.Since(start))
		}
		dy.Ring = 1
	default:
		sp.Pill, sp.Kind, sp.Icon = "ĐANG TẮT", "warn", "!"
		dy.Big, dy.BigKind = time.Now().Format("15:04"), "tab" // 7.9.55: giờ hiện tại thay chữ TẮT
		sp.Msg = "Tự động nuôi đang tắt"                       // 7.9.53
	}
	// 7/12: bỏ dòng nhắc "Bấm F4 hỏi Trợ lý AI" (đã có nhãn F4 có hình cô trợ lý ở góc màn hình)
	// 7/12: số người đang chơi trong máy chủ (chữ vàng)
	if t := onlineText(); t != "" && (lockEnd.IsZero() || time.Until(lockEnd) <= 0) {
		if sp.Msg == "" {
			sp.Msg = "\x01" + t
		} else if len([]rune(sp.Msg)) <= 24 {
			sp.Msg += " \x01· " + t
		}
	}
	sp.Bare = true // z197: khung tự nuôi không viền ngoài, không nền mờ phía sau
	return sp, dy
}

func jpRenderOv(hwnd uintptr, x, y, w, h int32) {
	if jpOvFail {
		hudRender(hwnd, "ov", x, y, w, h, 16*float64(h)/122)
		return
	}
	defer func() {
		if r := recover(); r != nil {
			jpOvFail = true
			logf("jpop: lỗi khi vẽ khung tự nuôi kiểu rừng: %v — chuyển sang khung cũ", r)
			hudRender(hwnd, "ov", x, y, w, h, 16*float64(h)/122)
		}
	}()
	sp, dy := ovJP()
	if !ovEFail && ovERender(hwnd, x, y, w, h, sp, dy) { // z200: mẫu E (vòng lục giác tiến độ)
		return
	}
	key := fmt.Sprintf("%dx%d|%s|L%d", w, h, sp.key(), langGen.Load())
	if jpOv.b == nil || jpOv.key != key {
		t0 := time.Now()
		jpOv.b = jpBuild(sp, int(w), int(h))
		jpOv.key = key
		logf("jpop: dựng khung tự nuôi %dx%d tại (%d,%d) trong %v: %s", w, h, x, y, time.Since(t0).Round(time.Millisecond), sp.Title)
	}
	out := hudBuf(w, h)
	if out == nil {
		return
	}
	jpOv.b.frame(dy, out.pix)
	jpBlit(hwnd, out, x, y, w, h)
}

// z200: khung tự nuôi MẪU E (ovframe.go) · z202: popup thông báo dưới đáy cũng theo mẫu E.
// Phần tĩnh dựng lại khi nội dung đổi; mỗi khung hình chỉ chép phần tĩnh + tô đoạn viền sáng + giữa ô rồi đưa lên cửa sổ.
var (
	ovE struct {
		key string
		b   *eBase
	}
	ovEFail bool // vẽ mẫu E bị lỗi → quay về khung cũ
	popE    struct {
		key string
		b   *eBase
	}
	popEFail bool
	ovFrozen atomic.Int32 // z202: 1 = con đang chơi đang có lệnh dừng tăng trưởng · 0 = chưa · -1 = chưa biết (trang báo bằng lệnh "frz")
)

func init() { ovFrozen.Store(-1) }

func ovERender(hwnd uintptr, x, y, w, h int32, sp jpSpec, dy jpDyn) (ok bool) {
	defer func() {
		if r := recover(); r != nil {
			ovEFail, ok = true, false
			logf("khung tự nuôi (mẫu E): lỗi khi vẽ: %v — dùng khung cũ", r)
		}
	}()
	es, ed := ovEFrom(sp, dy, int(ovFrozen.Load()))
	key := fmt.Sprintf("%dx%d|%s|L%d", w, h, es.key(), langGen.Load())
	if ovE.b == nil || ovE.key != key {
		t0 := time.Now()
		ovE.b = eBuild(es, int(w), int(h))
		ovE.key = key
		logf("khung tự nuôi (mẫu E): dựng %dx%d trong %v: %s · %s · %s · %s", w, h, time.Since(t0).Round(time.Millisecond), es.Title, es.Pill, es.Info, es.Msg)
	}
	out := hudBuf(w, h)
	if out == nil {
		return true
	}
	ovE.b.frame(ed, out.pix)
	jpBlit(hwnd, out, x, y, w, h)
	return true
}

func popERender(hwnd uintptr, x, y, w, h int32, sp jpSpec, dy jpDyn, state int) (ok bool) {
	defer func() {
		if r := recover(); r != nil {
			popEFail, ok = true, false
			logf("popup dưới đáy (mẫu E): lỗi khi vẽ: %v — dùng khung cũ", r)
		}
	}()
	es, ed := popEFrom(sp, dy, state)
	key := fmt.Sprintf("%dx%d|%s|L%d", w, h, es.key(), langGen.Load())
	if popE.b == nil || popE.key != key {
		t0 := time.Now()
		popE.b = eBuild(es, int(w), int(h))
		popE.key = key
		logf("popup dưới đáy (mẫu E): dựng %dx%d trong %v: %s · %s", w, h, time.Since(t0).Round(time.Millisecond), es.Title, es.Pill)
	}
	out := hudBuf(w, h)
	if out == nil {
		return true
	}
	popE.b.frame(ed, out.pix)
	jpBlit(hwnd, out, x, y, w, h)
	return true
}
