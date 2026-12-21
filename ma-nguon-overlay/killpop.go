package main

// Popup HẠ GỤC trên đỉnh màn hình game: mỗi lượt hạ gục (cả người chơi lẫn môi trường) hiện 1 khung kiểu rừng.
// 7.6.7: chạy từ trái vào giữa, đứng 5 giây rồi vụt sang phải biến mất; chỉ 1 khung đứng giữa — lượt sau chạy vào
// đá khung trước văng sang phải; tối đa 3 lượt chờ (chuyển động tính ở kpanim.go).

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/draw"
	"image/png"
	"math"
	"strings"
	"sync"
	"time"
	"unsafe"
)

const (
	tmrKill  = 4
	kpQueueN = kpWait // tối đa 3 lượt chờ (nhiều hơn → giữ 3 lượt mới nhất)
	kpWinN   = 4      // khung đang đứng + khung đang chạy vào + khung đang văng / vụt ra (dư 1)
)

type kpData struct {
	Kind   string `json:"kind"` // pvp | env | tk
	Victim string `json:"victim"`
	VSp    string `json:"vsp"`
	VG     string `json:"vg"`
	Killer string `json:"killer"`
	KSp    string `json:"ksp"`
	KG     string `json:"kg"`
	VIcon  string `json:"vicon"` // data:image/png;base64,...
	KIcon  string `json:"kicon"`
	Ks     int    `json:"ks"`  // 13/12: chuỗi hạ gục của người hạ (Trạm đếm; ≥ 2 → popup chuỗi bên phải, kstreak_win.go)
	Age    int    `json:"age"` // z86: lượt hạ gục xảy ra cách đây bao nhiêu giây (nguồn bảng tin; -1 / 0 = không rõ) — để đo độ trễ popup
}

type kpItem struct {
	d      kpData
	vIco   *image.NRGBA
	kIco   *image.NRGBA
	vAv    *image.NRGBA // 12/12 tối: ảnh đại diện Steam (kpav.go)
	kAv    *image.NRGBA
	vTag   string // z110: tag bang hội (kptag.go)
	kTag   string
	vTagC  jpColor
	kTagC  jpColor
	at     time.Time // lúc nhận
	an     kpAnim    // chuyển động (kpanim.go)
	buf    *dib      // ảnh khung (vẽ lại mỗi khung hình: thanh thời gian + vòng đếm)
	bw, bh int32
	jb     *jpBase // khung kiểu rừng đã dựng sẵn (jpop.go)
	kb     *kbSlot // 12/12 23:05: kiểu bảng tỉ số (kpboard.go) — vị trí trong chồng 3 bảng + chuyển động
	tmp    []byte  // bộ đệm ghép trước khi thu nhỏ
	wnd    uintptr
}

var kp struct {
	sync.Mutex
	queue []*kpItem
}

var (
	kpWnds   [kpWinN]uintptr
	kpUsed   [kpWinN]bool
	kpActive []*kpItem // mới nhất ở đầu
	kpTimer  bool
	kpLastIn time.Time // lúc lượt gần nhất bắt đầu chạy vào
)

// tạo 3 cửa sổ trong suốt (bấm xuyên qua) — gọi trên luồng giao diện
func kpInit(exs uintptr) {
	for i := range kpWnds {
		kpWnds[i], _, _ = pCreateWindowExW.Call(exs|WS_EX_TRANSPARENT, uintptr(unsafe.Pointer(u16("VNUTOverlay"))), uintptr(unsafe.Pointer(u16("VNUT Kill"))),
			WS_POPUP, 0, 0, 10, 10, 0, 0, hInst, 0)
	}
}

func kpDecode(dataURL string) *image.NRGBA {
	i := strings.Index(dataURL, ",")
	if i < 0 {
		return nil
	}
	raw, err := base64.StdEncoding.DecodeString(dataURL[i+1:])
	if err != nil {
		return nil
	}
	src, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil
	}
	b := src.Bounds()
	img := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(img, img.Bounds(), src, b.Min, draw.Src)
	return img
}

// nhận từ tool.js
type kpSeenAt struct {
	t     time.Time
	named bool // lượt đã hiện có tên nạn nhân hay không
}

var kpSeen = map[string]kpSeenAt{} // 11/12: lượt hạ gục vừa hiện popup (giữ khoá kp) — khoá "n|tên nạn nhân" và "s|loài nạn nhân"

const kpDupWin = 75 * time.Second

// kpSpKey: tên loài gọn để so giữa 2 nguồn ("BP_Tyrannosaurus_C" = "Tyrannosaurus" = "tyrannosaurus")
func kpSpKey(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.TrimSuffix(strings.TrimPrefix(s, "bp_"), "_c")
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// kpDup: lượt này đã hiện popup chưa? Cùng 1 lượt hạ gục đến từ 2 nguồn (plugin trên server — tức thì; bảng tin IslePilot qua Trạm —
// chậm 10–40 giây) → chỉ hiện 1 lần.
//   - có tên nạn nhân: trùng tên trong 75 giây = trùng
//   - z87: nạn nhân KHÔNG có tên ở ít nhất một nguồn (khủng long của người đã thoát game…): trùng loài nạn nhân trong 75 giây = trùng
//     (bản trước chỉ so tên → lượt không tên hiện popup 2 lần)
//
// Gọi khi đang giữ khoá kp.
func kpDup(d *kpData, now time.Time) (bool, time.Duration) {
	v, sp := strings.ToLower(strings.TrimSpace(d.Victim)), kpSpKey(d.VSp)
	if v != "" {
		if e, ok := kpSeen["n|"+v]; ok && now.Sub(e.t) < kpDupWin {
			return true, now.Sub(e.t)
		}
	}
	if sp != "" {
		if e, ok := kpSeen["s|"+sp]; ok && now.Sub(e.t) < kpDupWin && (v == "" || !e.named) {
			return true, now.Sub(e.t)
		}
	}
	if v == "" && sp == "" { // không tên, không loài → so theo kẻ hạ
		k := "u|" + strings.ToLower(strings.TrimSpace(d.Killer))
		if e, ok := kpSeen[k]; ok && now.Sub(e.t) < kpDupWin {
			return true, now.Sub(e.t)
		}
		kpSeen[k] = kpSeenAt{now, false}
		return false, 0
	}
	if v != "" {
		kpSeen["n|"+v] = kpSeenAt{now, true}
	}
	if sp != "" {
		kpSeen["s|"+sp] = kpSeenAt{now, v != ""}
	}
	return false, 0
}

func killAdd(items []kpData) { killAddSrc(items, "bảng tin (hỏi Trạm 10 giây/lần)") }

// killAddSrc (z86): ghi nhật ký từng lượt hạ gục đến từ nguồn nào + trễ bao lâu → biết popup chậm ở khâu nào
func killAddSrc(items []kpData, src string) {
	now := time.Now()
	kp.Lock()
	for k, e := range kpSeen {
		if now.Sub(e.t) > 2*time.Minute {
			delete(kpSeen, k)
		}
	}
	for _, d := range items {
		who := d.Victim
		if strings.TrimSpace(who) == "" {
			who = "(không rõ tên · " + d.VSp + ")"
		}
		if dup, ago := kpDup(&d, now); dup {
			logf("hạ gục [%s]: %s — đã hiện popup %s trước rồi (nguồn này đến sau, tin xảy ra cách đây %d giây) → bỏ", src, who, ago.Round(100*time.Millisecond), d.Age)
			continue
		}
		logf("hạ gục [%s]: %s ← %s · tin xảy ra cách đây %d giây · đang chờ hiện %d popup", src, who, d.Killer, d.Age, len(kp.queue))
		it := &kpItem{d: d, at: now, vIco: kpDecode(d.VIcon), kIco: kpDecode(d.KIcon), vAv: kpAvImg(d.Victim), kAv: kpAvImg(d.Killer)}
		it.vTag, it.vTagC = kpTagOf(d.Victim)
		it.kTag, it.kTagC = kpTagOf(d.Killer)
		ksFromKill(it) // 13/12: chuỗi ≥ 2 → popup chuỗi hạ gục bên phải
		it.d.VIcon, it.d.KIcon = "", ""
		kp.queue = append(kp.queue, it)
	}
	if len(kp.queue) > kpQueueN {
		kp.queue = kp.queue[len(kp.queue)-kpQueueN:]
	}
	kp.Unlock()
	pPostMessageW.Call(hostWnd, wmWake, 0, 0)
}

// gọi trong mainTick (luồng giao diện)
func killTick() {
	kp.Lock()
	n := len(kp.queue)
	kp.Unlock()
	if (n > 0 || len(kpActive) > 0 || ksBusy() || sbBusy()) && !kpTimer {
		kpTimer = true
		pSetTimer.Call(hostWnd, tmrKill, 25, 0)
	}
}

func kpStop() {
	if ksBusy() || sbBusy() { // 13/12: popup chuỗi hạ gục / bảng thép (liên minh, vùng x8) còn đang chạy / đang chờ → giữ đồng hồ
		return
	}
	if kpTimer {
		kpTimer = false
		pKillTimer.Call(hostWnd, tmrKill)
	}
}

func kpHideAll() {
	for _, it := range kpActive {
		pShowWindow.Call(it.wnd, SW_HIDE)
		it.buf.free()
	}
	kpActive = nil
	kpUsed = [kpWinN]bool{}
}

// mỗi 25 ms khi có popup: thêm khung mới, tính vị trí, trượt
func killStep() {
	if srvLocked() { // 7.7.1: đang ở server khác Viet Nam Ultra → bỏ hết popup hạ gục
		ksHide(true)
		sbHide(true)
		kpHideAll()
		kp.Lock()
		kp.queue = nil
		kp.Unlock()
		kpStop()
		return
	}
	g, inGame := gameForeground()
	if !inGame || tabIsOn() || overlayMode() || lifeDead() { // 7/12: màn chọn khủng long sau khi chết → ẩn hết
		ksHide(false)
		sbHide(false)
		kpHideAll()
		kp.Lock() // ngoài game: bỏ các lượt đã cũ (> 20 giây)
		keep := kp.queue[:0]
		for _, it := range kp.queue {
			if time.Since(it.at) < 20*time.Second {
				keep = append(keep, it)
			}
		}
		kp.queue = keep
		n := len(keep)
		kp.Unlock()
		if n == 0 {
			kpStop() // còn lượt bảng thép đang chờ (liên minh giữ 3 phút) → kpStop tự giữ đồng hồ
		}
		return
	}
	area, _ := windowRect(g)
	k := dpiOf(g)
	ksStep(area, time.Now()) // 13/12: popup chuỗi hạ gục (mép phải)
	sbStep(area, time.Now()) // 13/12 (z124): popup bảng thép — nghi liên minh (chủ server) · vùng x8
	if kpBOn { // 12/12 23:05: kiểu bảng tỉ số — ô giữa bung ra, 2 nửa trượt từ 2 bên vào (kpboard_win.go)
		kpBoardStep(area, k, time.Now())
		return
	}
	w, h := kpSize(k)
	geo := kpGeo{left: float64(area.Left), right: float64(area.Right), cx: float64(area.Left + (area.W()-w)/2),
		top: float64(area.Top) + 16*k, k: k}
	now := time.Now()

	// lượt mới: chỉ khi lượt trước đã chạy vào xong và cách đủ lâu (nhiều lượt cùng lúc → vào lần lượt, lượt sau đá lượt trước văng sang phải)
	var anims []*kpAnim
	for _, it := range kpActive {
		anims = append(anims, &it.an)
	}
	if !kpEntering(anims) && now.Sub(kpLastIn) >= kpGapIn {
		slot := -1
		for i := range kpUsed {
			if !kpUsed[i] {
				slot = i
				break
			}
		}
		var it *kpItem
		if slot >= 0 {
			kp.Lock()
			if len(kp.queue) > 0 {
				it = kp.queue[0]
				kp.queue = kp.queue[1:]
			}
			kp.Unlock()
		}
		if it != nil {
			kpUsed[slot] = true
			it.wnd = kpWnds[slot]
			it.bw, it.bh = w, h
			func() {
				defer func() {
					if r := recover(); r != nil {
						logf("jpop: lỗi khi vẽ popup hạ gục: %v", r)
						it.jb = nil
					}
				}()
				it.jb = jpBuild(kpSpec(it), int(w), int(h))
			}()
			if it.jb != nil {
				it.buf = newDIB(w, h)
			} else {
				it.buf = kpRender(it, w, h, 16*k)
			}
			anims = kpStart(anims, &it.an, now)
			kpActive = append([]*kpItem{it}, kpActive...)
			kpLastIn = now
		}
	}
	xs, ys, al := kpTick(anims, geo, float64(w), now)
	var keep []*kpItem
	for i, it := range kpActive {
		if it.an.gone {
			pShowWindow.Call(it.wnd, SW_HIDE)
			for j := range kpWnds {
				if kpWnds[j] == it.wnd {
					kpUsed[j] = false
				}
			}
			it.buf.free()
			continue
		}
		if it.buf != nil {
			kpFrame(it, now)
			pt, sz, src := ulwPoint{int32(math.Round(xs[i])), int32(math.Round(ys[i]))}, ulwSize{it.bw, it.bh}, ulwPoint{0, 0}
			a := uint32(math.Round(255 * math.Max(0, math.Min(1, al[i]))))
			blend := uint32(0x01000000) | a<<16 // AC_SRC_OVER, độ đậm chung, AC_SRC_ALPHA
			pUpdateLayeredWindow.Call(it.wnd, 0, uintptr(unsafe.Pointer(&pt)), uintptr(unsafe.Pointer(&sz)), it.buf.dc,
				uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), 2)
		}
		keep = append(keep, it)
	}
	kpActive = keep
	// khung mới nhất nằm trên (đặt sau cùng) — lúc chạy vào đá khung cũ thì đè lên khung cũ
	for i := len(kpActive) - 1; i >= 0 && !switcherBusy(); i-- {
		if kpActive[i].buf != nil {
			setPos(kpActive[i].wnd, HWND_TOPMOST, 0, 0, 0, 0, SWP_NOACTIVATE|SWP_SHOWWINDOW|0x0001|0x0002) // SWP_NOSIZE|SWP_NOMOVE
		}
	}
	kp.Lock()
	n := len(kp.queue)
	kp.Unlock()
	if len(kpActive) == 0 && n == 0 {
		kpStop()
	}
}

// vẽ khung 1 lần (gấp đôi độ phân giải rồi thu nhỏ, góc bo tròn trong suốt mượt, ghép ảnh loài)
func kpRender(it *kpItem, w, h int32, rad float64) *dib {
	big := newDIB(w*hudSS, h*hudSS)
	out := newDIB(w, h)
	if big == nil || out == nil {
		big.free()
		out.free()
		return nil
	}
	defer big.free()
	cr := RECT{0, 0, w * hudSS, h * hudSS}
	pSetBkMode.Call(big.dc, 1)
	hudPen = hudSS
	icoV, icoK := kpPaint(big.dc, cr, it)
	hudPen = 1
	bw := int(w * hudSS)
	for yy := 0; yy < int(h); yy++ {
		r0 := (yy * 2) * bw * 4
		r1 := r0 + bw*4
		o := yy * int(w) * 4
		for xx := 0; xx < int(w); xx++ {
			i := r0 + xx*8
			j := r1 + xx*8
			for c := 0; c < 3; c++ {
				out.pix[o+c] = byte((int(big.pix[i+c]) + int(big.pix[i+4+c]) + int(big.pix[j+c]) + int(big.pix[j+4+c]) + 2) / 4)
			}
			out.pix[o+3] = 255
			o += 4
		}
	}
	kpBlit(out, it.vIco, RECT{icoV.Left / hudSS, icoV.Top / hudSS, icoV.Right / hudSS, icoV.Bottom / hudSS})
	if it.kIco != nil && icoK.W() > 0 {
		kpBlit(out, it.kIco, RECT{icoK.Left / hudSS, icoK.Top / hudSS, icoK.Right / hudSS, icoK.Bottom / hudSS})
	}
	fw, fh := float64(w), float64(h)
	for yy := 0; yy < int(h); yy++ {
		py := float64(yy) + 0.5
		dy := math.Max(0, math.Max(rad-py, py-(fh-rad)))
		o := yy * int(w) * 4
		for xx := 0; xx < int(w); xx++ {
			cov := 1.0
			if dy > 0 {
				pxf := float64(xx) + 0.5
				dx := math.Max(0, math.Max(rad-pxf, pxf-(fw-rad)))
				if dx > 0 {
					cov = math.Max(0, math.Min(1, rad-math.Sqrt(dx*dx+dy*dy)+0.5))
				}
			}
			a := int(cov*255 + 0.5)
			out.pix[o] = byte(int(out.pix[o]) * a / 255)
			out.pix[o+1] = byte(int(out.pix[o+1]) * a / 255)
			out.pix[o+2] = byte(int(out.pix[o+2]) * a / 255)
			out.pix[o+3] = byte(a)
			o += 4
		}
	}
	return out
}

// ghép ảnh loài (thu nhỏ trung bình vùng, giữ tỉ lệ, căn giữa ô)
func kpBlit(out *dib, img *image.NRGBA, r RECT) {
	if img == nil || r.W() <= 0 || r.H() <= 0 {
		return
	}
	sw, sh := img.Rect.Dx(), img.Rect.Dy()
	if sw == 0 || sh == 0 {
		return
	}
	sc := math.Min(float64(r.W())/float64(sw), float64(r.H())/float64(sh))
	dw, dh := int(float64(sw)*sc), int(float64(sh)*sc)
	ox, oy := int(r.Left)+(int(r.W())-dw)/2, int(r.Top)+(int(r.H())-dh)/2
	for y := 0; y < dh; y++ {
		sy0, sy1 := int(float64(y)/sc), int(float64(y+1)/sc)
		if sy1 <= sy0 {
			sy1 = sy0 + 1
		}
		for x := 0; x < dw; x++ {
			sx0, sx1 := int(float64(x)/sc), int(float64(x+1)/sc)
			if sx1 <= sx0 {
				sx1 = sx0 + 1
			}
			var R, G, B, A, n float64
			for yy := sy0; yy < sy1 && yy < sh; yy++ {
				for xx := sx0; xx < sx1 && xx < sw; xx++ {
					p := img.Pix[yy*img.Stride+xx*4:]
					a := float64(p[3]) / 255
					R += float64(p[0]) * a
					G += float64(p[1]) * a
					B += float64(p[2]) * a
					A += a
					n++
				}
			}
			if n == 0 || A == 0 {
				continue
			}
			R, G, B, A = R/n, G/n, B/n, A/n
			dx, dy := ox+x, oy+y
			if dx < 0 || dy < 0 || dx >= int(out.w) || dy >= int(out.h) {
				continue
			}
			o := (dy*int(out.w) + dx) * 4
			out.pix[o] = byte(B + float64(out.pix[o])*(1-A))
			out.pix[o+1] = byte(G + float64(out.pix[o+1])*(1-A))
			out.pix[o+2] = byte(R + float64(out.pix[o+2])*(1-A))
		}
	}
}

// nội dung: vạch màu · ảnh nạn nhân · Tên nạn nhân  Loài  % · [HẠ GỤC] bởi Kẻ hạ gục (Loài %) · ảnh kẻ hạ gục
func kpPaint(dc uintptr, cr RECT, it *kpItem) (RECT, RECT) {
	k := float64(cr.H()) / 78
	px := func(v float64) int32 { return int32(math.Round(v * k)) }
	jFrame(dc, cr, px(16), px)
	d := it.d
	acc, tag, tagBg := rgb(0x7a, 0xd1, 0x3a), "MÔI TRƯỜNG", rgb(0x14, 0x2c, 0x12)
	switch d.Kind {
	case "pvp":
		acc, tag, tagBg = cRed, "HẠ GỤC", rgb(0x34, 0x12, 0x0e)
	case "tk":
		acc, tag, tagBg = rgb(0xc0, 0x84, 0xfc), "ĐỒNG ĐỘI", rgb(0x2c, 0x1a, 0x44)
	}
	// không vạch màu bên trái — cùng kiểu với popup thông báo
	// ảnh nạn nhân
	icoV := RECT{px(12), px(11), px(68), px(67)}
	roundBox(dc, icoV, px(12), jBg2, jInner)
	x0 := px(80)
	right := cr.Right - px(20)
	var icoK RECT
	if d.Kind != "env" {
		icoK = RECT{cr.Right - px(70), px(13), cr.Right - px(18), px(65)}
		roundBox(dc, icoK, px(12), jBg2, jInner)
		right = icoK.Left - px(12)
	}
	// dòng 1: tên nạn nhân + loài + %
	fName := fontFace(px(19), 700, "Palatino Linotype")
	vn := d.Victim
	if vn == "" {
		vn = "Không rõ"
	}
	vn = strings.ToUpper(vn)
	drawText(dc, vn, RECT{x0, px(10), right, px(36)}, fName, jGold, DT_LEFT|DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
	nx := x0 + textW(dc, vn, fName) + px(10)
	if nx < right {
		fSp := fontFace(px(12), 600, "Bahnschrift")
		if d.VSp != "" {
			drawText(dc, d.VSp, RECT{nx, px(12), right, px(38)}, fSp, jMuted, DT_LEFT|DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
			nx += textW(dc, d.VSp, fSp) + px(8)
		}
		if d.VG != "" && nx < right {
			drawText(dc, d.VG, RECT{nx, px(12), right, px(38)}, fontFace(px(12), 700, "Consolas"), cGreen, DT_LEFT|DT_SINGLELINE|DT_VCENTER)
		}
	}
	// dòng 2: nhãn + mô tả
	fPill := fontFace(px(10), 700, "Bahnschrift")
	py0, py1 := px(44), px(64)
	tw := textW(dc, tag, fPill)
	p1 := RECT{x0, py0, x0 + px(26) + tw + px(10), py1}
	roundBox(dc, p1, py1-py0, tagBg, jInner)
	circle(dc, p1.Left+px(13), (py0+py1)/2, px(3), acc)
	drawText(dc, tag, RECT{p1.Left + px(22), py0, p1.Right - px(6), py1}, fPill, acc, DT_LEFT|DT_SINGLELINE|DT_VCENTER)
	desc := "Chết do môi trường (đói, khát, ngã, chết đuối, AI…)"
	if d.Kind != "env" {
		kn := d.Killer
		if kn == "" && d.KSp != "" {
			kn = "AI"
		} else if kn == "" {
			kn = "Không rõ"
		}
		desc = "bởi " + kn
		if d.KSp != "" || d.KG != "" {
			desc += "  ·  " + strings.TrimSpace(d.KSp+" "+d.KG)
		}
	}
	drawText(dc, desc, RECT{p1.Right + px(10), py0, right, py1}, fontFace(px(12), 400, "Bahnschrift"), jText, DT_LEFT|DT_SINGLELINE|DT_VCENTER|DT_END_ELLIPSIS)
	if d.Kind == "env" || it.kIco == nil {
		icoK = RECT{}
	}
	icoV.Left, icoV.Top, icoV.Right, icoV.Bottom = icoV.Left+px(4), icoV.Top+px(4), icoV.Right-px(4), icoV.Bottom-px(4)
	if icoK.W() > 0 {
		icoK.Left, icoK.Top, icoK.Right, icoK.Bottom = icoK.Left+px(4), icoK.Top+px(4), icoK.Right-px(4), icoK.Bottom-px(4)
	}
	return icoV, icoK
}
