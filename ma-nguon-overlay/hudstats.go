//go:build windows

package main

// 10/12 (z14): BẢNG CHỈ SỐ khủng long trong game — phương án A (chủ server duyệt trên ảnh mẫu):
//   - số gắn vào các ô lục giác của game ở góc dưới bên phải: Thể lực (ô bàn chân), Dạ dày, Nước, α tinh bột, β đạm, γ mỡ
//   - 2 ô mới cùng kiểu ô của game: Máu (trái tim) và Gãy xương (đỏ, chỉ hiện khi đang gãy; số = % đã lành nếu game có)
//   - số dưới 25% hiện màu đỏ
// Dữ liệu: Trạm trả kèm /v1/pos (cùng 1 dòng RCON getplayerdata + cùng danh sách IslePilot đã lấy cho bản đồ, không hỏi thêm
// máy chủ); gãy xương do plugin trên server đọc, đi qua trạm chuyển tiếp VPS (cùng đường với sát thương).
// Toạ độ đo trên màn 2560×1440 của chủ server, tính từ góc dưới bên phải, co theo chiều cao màn hình (HUD của game co như vậy).
// Cửa sổ layered xuyên chuột, vẽ bằng hàm khoảng cách → viền mịn, có quầng sáng như ô loa/mic voice chat.

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"math"
	"strconv"
	"sync"
	"time"
	"unsafe"
)

type hsStats struct {
	H, S, F, W, A, B, G *float64 // máu, thể lực, dạ dày (đói), nước (khát), α, β, γ — %
}

func (s hsStats) any() bool {
	return s.H != nil || s.S != nil || s.F != nil || s.W != nil || s.A != nil || s.B != nil || s.G != nil
}

type hsPos struct{ dx, dy, w float64 } // tâm ô tính từ góc dưới bên phải (đơn vị màn 1440), bề rộng ô

var (
	hsFoot  = hsPos{243, 163, 154} // ô bàn chân = thể lực
	hsStom  = hsPos{164, 271, 104} // dạ dày
	hsWater = hsPos{112, 174, 105} // nước
	hsAlpha = hsPos{111, 344, 70}
	hsBeta  = hsPos{40, 344, 70}
	hsGamma = hsPos{75, 282, 70}
	hsHeart = hsPos{206, 356.4, 78} // ô mới: Máu · z63: 3 ô xương + ô máu + mic/loa cùng tổ ong, mọi khe giữa 2 ô kề nhau đều 4 điểm ảnh (màn 1440)
	// z61: kiểu "hoa quanh tim" (chủ server chọn): 3 ô xương ôm bên trái ô máu theo tổ ong — CỔ trên, THÂN giữa, CHÂN dưới
	hsBone  = hsPos{259, 292.3, 78} // ô CHÂN (plugin cũ chưa gửi từng vùng → 1 ô xương chung ở chỗ này) — sát ô bàn chân + dạ dày
	hsBoneB = hsPos{288, 370.3, 78} // ô THÂN
	hsBoneH = hsPos{235.1, 434.4, 78} // ô ĐẦU / CỔ
)

const (
	hsLeft   = 425 // vùng cửa sổ: từ góc dưới bên phải sang trái 425, lên trên 400, chừa 80 dưới đáy
	hsTop    = 500 // z61/z63: ô CỔ nằm cao hơn (cũ 440)
	hsBottom = 80
)

var (
	hsWnd    uintptr
	hsShown  bool
	hsMu     sync.Mutex
	hsCur    hsStats
	hsAt     time.Time
	hsFr     *float64 // gãy xương: nil = không gãy / chưa có dữ liệu; 0–100 = % đã lành; > 100 = đang gãy, không rõ %
	hsFrAt   time.Time
	hsFrReg  [3]float64 // z58: gãy theo vùng [cổ/đầu, thân, chân]: -1 lành, 0–100 % đã lành, 999 gãy
	hsFrRegOK bool
	hsWanted bool
	hsWantAt time.Time
)

func hsInit() {
	exs := uintptr(WS_EX_TOPMOST | WS_EX_TOOLWINDOW | WS_EX_LAYERED | WS_EX_NOACTIVATE | WS_EX_TRANSPARENT)
	hsWnd, _, _ = pCreateWindowExW.Call(exs, uintptr(unsafe.Pointer(u16("VNUTPopup"))), uintptr(unsafe.Pointer(u16("VNUT Dino Stats"))),
		WS_POPUP, 0, 0, 10, 10, 0, 0, hInst, 0)
	go hsLoop()
}

// hsSet: chỉ số từ Trạm (qua trang): {"h":95,"s":64,"f":71,"w":38,"a":45,"b":92,"g":12} — null = không có
func hsSet(js string) {
	var v struct {
		H *float64 `json:"h"`
		S *float64 `json:"s"`
		F *float64 `json:"f"`
		W *float64 `json:"w"`
		A *float64 `json:"a"`
		B *float64 `json:"b"`
		G *float64 `json:"g"`
	}
	if js == "" || js == "null" || json.Unmarshal([]byte(js), &v) != nil {
		return
	}
	for _, q := range []**float64{&v.H, &v.S, &v.F, &v.W, &v.A, &v.B, &v.G} { // z15: quá 100% là số sai → không hiện
		if *q != nil && **q > 100.5 {
			*q = nil
		}
	}
	hsMu.Lock()
	hsCur, hsAt = hsStats{v.H, v.S, v.F, v.W, v.A, v.B, v.G}, time.Now()
	hsMu.Unlock()
}

// hsSetFrReg: z58 — plugin v11.4 gửi riêng từng vùng (fh = đầu/cổ, fb = thân, fl = chân)
func hsSetFrReg(ex map[string]float64) {
	h, ok1 := ex["fh"]
	b, ok2 := ex["fb"]
	l, ok3 := ex["fl"]
	if !ok1 && !ok2 && !ok3 {
		return
	}
	if !ok1 {
		h = -1
	}
	if !ok2 {
		b = -1
	}
	if !ok3 {
		l = -1
	}
	hsMu.Lock()
	hsFrReg, hsFrRegOK = [3]float64{h, b, l}, true
	for i, v := range hsFrReg { // z61: nhớ vùng nào đã thật sự GÃY (999) — đầy lại (-1) thì quên
		if v > 100 {
			hsBrk[i] = true
		} else if v < 0 {
			hsBrk[i] = false
		}
	}
	hsMu.Unlock()
}

// z61: xương chỉ bị mất độ bền (va chạm, ngã) mà chưa từng về 0 thì KHÔNG phải gãy — trước đây Trợ lý AI vẫn nói
// "gãy chân, lành được 85% rồi". Chỉ khi đã thấy vùng đó GÃY thì số 0–100 sau đó mới là "đang lành".
var hsBrk [3]bool
var hsBrkAll bool // plugin cũ (không gửi từng vùng): đã thấy gãy chung

// hsFrEff: số từng vùng để vẽ ô xương / gửi trang: chưa từng gãy mà chỉ mất độ bền → coi như lành (-1). Gọi khi đang giữ hsMu.
func hsFrEff() [3]float64 {
	e := hsFrReg
	for i, v := range e {
		if v >= 0 && v <= 100 && !hsBrk[i] {
			e[i] = -1
		}
	}
	return e
}

// hsFrEffEx: bản sao số phụ của trạm VPS với fh/fb/fl đã lọc như trên (bảng Thông tin đọc window.__vnutEx)
func hsFrEffEx(ex map[string]float64) map[string]float64 {
	hsMu.Lock()
	e, ok := hsFrEff(), hsFrRegOK
	hsMu.Unlock()
	if !ok {
		return ex
	}
	out := make(map[string]float64, len(ex))
	for k, v := range ex {
		out[k] = v
	}
	for i, k := range []string{"fh", "fb", "fl"} {
		if _, has := ex[k]; has {
			out[k] = e[i]
		}
	}
	return out
}

// hsFrAI: số gửi sang trang cho Trợ lý AI / ô tình trạng: 999 = đang gãy, 0–100 = đang lành sau khi gãy, 100 = không gãy
func hsFrAI(fr *float64) float64 {
	if fr == nil {
		hsBrkAll = false
		return 100
	}
	v := *fr
	if v > 100 {
		hsBrkAll = true
		return 999
	}
	if hsFrRegOK {
		ai := 100.0
		for i, rv := range hsFrReg {
			if rv > 100 {
				return 999
			}
			if hsBrk[i] && rv >= 0 && rv < ai {
				ai = rv
			}
		}
		return ai
	}
	if hsBrkAll {
		return v
	}
	return 100
}

// hsFrTxt: chữ dưới ô 1 vùng: "100%" / "45%" / "GÃY" (z61: biểu tượng trong ô cho biết vùng nào)
func hsFrTxt(i int, v float64) string {
	_ = i
	if v > 100 {
		return "GÃY"
	}
	if v < 0 {
		return "100%"
	}
	return strconv.Itoa(int(math.Round(math.Max(0, v)))) + "%"
}

// hsSetFr: tình trạng gãy xương từ trạm chuyển tiếp VPS (plugin trên server đọc thẳng từ con khủng long)
func hsSetFr(fr *float64) {
	hsMu.Lock()
	if fr != nil && *fr < 0 {
		fr = nil
	}
	hsFr, hsFrAt = fr, time.Now()
	v := hsFrAI(fr) // 7.9.241: đưa sang bảng Thông tin (ô ĐỘ LÀNH XƯƠNG GÃY): 100 = lành, 0–100 = đang lành, 999 = đang gãy · z61: chỉ tính "đang lành" khi đã thấy gãy
	hsMu.Unlock()
	if v != hsFrJs || time.Since(hsFrJsAt) > 5*time.Second {
		hsFrJs, hsFrJsAt = v, time.Now()
		go evalApp(fmt.Sprintf("window.__vnutFr={v:%g,at:Date.now()}", v))
	}
}

var hsFrJs = -2.0
var hsFrJsAt time.Time

func hsWant(on bool) {
	if on == hsWanted && (!on || time.Since(hsWantAt) < 5*time.Second) { // đang cần → nhắc lại trang mỗi 5 giây (trang có thể vừa tải lại)
		return
	}
	hsWanted, hsWantAt = on, time.Now()
	evalApp("window.__vnutStats&&window.__vnutStats(" + strconv.FormatBool(on) + ")")
}

func hsLoop() {
	sig := ""
	for {
		time.Sleep(120 * time.Millisecond)
		if hsWnd == 0 {
			continue
		}
		g, inGame := gameForeground()
		inWorld := !srvLocked() && srvInWorld() && !lifeDead()
		hsWant(inWorld)
		hsMu.Lock()
		st, at, fr, frAt := hsCur, hsAt, hsFr, hsFrAt
		frReg, frRegOK := hsFrEff(), hsFrRegOK // z61: chỉ "đang lành" khi vùng đó đã thật sự gãy
		brkAll := hsBrkAll
		hsMu.Unlock()
		if fr != nil && !frRegOK && !brkAll && *fr <= 100 { // plugin cũ: mất độ bền mà chưa gãy → không hiện là gãy
			fr = nil
		}
		if fr != nil && time.Since(frAt) > 90*time.Second { // lâu không nghe trạm VPS báo → bỏ ô gãy xương
			fr = nil
		}
		fresh := !at.IsZero() && time.Since(at) < 20*time.Second && st.any()
		show := inGame && inWorld && !overlayMode() && !tabIsOn() && isRevealed() && (fresh || fr != nil)
		if !show {
			if hsShown {
				pShowWindow.Call(hsWnd, SW_HIDE)
				hsShown = false
				sig = ""
			}
			continue
		}
		if !fresh {
			st = hsStats{}
		}
		area, ok := windowRect(g)
		if !ok {
			continue
		}
		k := float64(area.Bottom-area.Top) / 1440
		w, h := int32(hsLeft*k), int32((hsTop-hsBottom)*k)
		x0, y0 := area.Right-w, area.Bottom-int32(hsTop*k)
		bl := ""
		if (fr != nil && *fr > 100) || (st.H != nil && *st.H < 20) {
			bl = strconv.FormatInt(time.Now().UnixMilli()/450%2, 10)
		}
		// z59: 3 ô xương riêng CỔ · THÂN · CHÂN (plugin v11.4 gửi từng vùng; -1 = lành). Plugin cũ (chưa có vùng) mà đang gãy → 1 ô chung như trước
		var reg *[3]float64
		if fr == nil || frRegOK {
			r := [3]float64{-1, -1, -1}
			if fr != nil {
				r = frReg
			}
			reg = &r
		}
		ns := fmt.Sprintf("%d,%d,%d,%d|%s|%s|%v", x0, y0, w, h, hsSig(st, fr), bl, reg)
		if ns != sig || !hsShown {
			hsDraw(x0, y0, w, h, area.Bottom-y0, k, st, fr, reg)
			sig = ns
		}
		if !hsShown {
			pShowWindow.Call(hsWnd, 8) // SW_SHOWNA
			hsShown = true
		}
	}
}

func hsNum(v *float64) string {
	if v == nil {
		return "-"
	}
	return strconv.Itoa(int(math.Round(math.Max(0, math.Min(999, *v)))))
}

func hsSig(s hsStats, fr *float64) string {
	return hsNum(s.H) + "," + hsNum(s.S) + "," + hsNum(s.F) + "," + hsNum(s.W) + "," + hsNum(s.A) + "," + hsNum(s.B) + "," + hsNum(s.G) + "," + hsNum(fr)
}

// ---------- vẽ ----------

type hsTextMask struct {
	w, h, x0, x1 int // x0..x1 = phần có nét chữ
	cov          []float64
}

var (
	hsTexts  = map[string]*hsTextMask{}
	hsTextPx int32
)

// chữ số (GDI, Bahnschrift đậm) → độ phủ, lưu lại theo chuỗi + cỡ
func hsText(txt string, px int32) *hsTextMask {
	if px != hsTextPx || len(hsTexts) > 300 {
		hsTexts, hsTextPx = map[string]*hsTextMask{}, px
	}
	key := txt + "|" + strconv.Itoa(int(px))
	if m := hsTexts[key]; m != nil {
		return m
	}
	pad := int32(4)
	w, h := px*int32(len([]rune(txt))+1)*7/10+2*pad, px*14/10+2*pad
	d := newDIB(w, h)
	if d == nil {
		return nil
	}
	defer d.free()
	fillRect(d.dc, RECT{0, 0, w, h}, rgb(0, 0, 0))
	pSetBkMode.Call(d.dc, 1)
	pSetTextColor.Call(d.dc, rgb(255, 255, 255))
	f := fontFace(px, 700, "Bahnschrift")
	of, _, _ := pSelectObject.Call(d.dc, f)
	tr := RECT{0, 0, w, h}
	pDrawTextW.Call(d.dc, uintptr(unsafe.Pointer(u16(txt))), ^uintptr(0), uintptr(unsafe.Pointer(&tr)), 0x25) // giữa, giữa dọc, 1 dòng
	pSelectObject.Call(d.dc, of)
	pGdiFlush.Call()
	m := &hsTextMask{w: int(w), h: int(h), cov: make([]float64, int(w*h)), x0: int(w), x1: -1}
	for y := 0; y < m.h; y++ {
		for x := 0; x < m.w; x++ {
			c := float64(d.pix[(y*m.w+x)*4+1]) / 255
			m.cov[y*m.w+x] = c
			if c > 0.05 {
				if x < m.x0 {
					m.x0 = x
				}
				if x > m.x1 {
					m.x1 = x
				}
			}
		}
	}
	if m.x1 < m.x0 {
		m.x0, m.x1 = 0, m.w-1
	}
	hsTexts[key] = m
	return m
}

// phủ màu (r,g,b) với độ phủ a lên điểm ảnh BGRA đã nhân trước alpha
func hsOver(p []byte, o int, r, g, b, a float64) {
	if a <= 0.002 {
		return
	}
	if a > 1 {
		a = 1
	}
	ia := 1 - a
	p[o] = byte(math.Min(255, b*a+float64(p[o])*ia+0.5))
	p[o+1] = byte(math.Min(255, g*a+float64(p[o+1])*ia+0.5))
	p[o+2] = byte(math.Min(255, r*a+float64(p[o+2])*ia+0.5))
	p[o+3] = byte(math.Min(255, 255*a+float64(p[o+3])*ia+0.5))
}

// trái tim (tâm cx,cy; cỡ s) — giống ảnh mẫu: 2 hình tròn + tam giác
//
//go:embed heartmask.png
var hsHeartPNG []byte

//go:embed bonemask.png
var hsBonePNG []byte

//go:embed bonemask_ok.png
var hsBoneOkPNG []byte

var hsBMok *hsMaskT // xương liền (từ 80% trở lên)

type hsMaskT struct {
	w, h int
	v    []float64
}

var hsBM *hsMaskT

// z61: biểu tượng riêng từng vùng gãy: sọ (đầu / cổ), lồng ngực (thân), chân sau (chân) — bản liền + bản có vết nứt
//
//go:embed frneck_ok.png
var hsFrNeckOK []byte

//go:embed frneck_cr.png
var hsFrNeckCr []byte

//go:embed frbody_ok.png
var hsFrBodyOK []byte

//go:embed frbody_cr.png
var hsFrBodyCr []byte

//go:embed frleg_ok.png
var hsFrLegOK []byte

//go:embed frleg_cr.png
var hsFrLegCr []byte

var hsRegOK, hsRegCr [3]*hsMaskT

func hsLoadMask(b []byte) *hsMaskT {
	im, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		return nil
	}
	r := im.Bounds()
	m := &hsMaskT{w: r.Dx(), h: r.Dy()}
	m.v = make([]float64, m.w*m.h)
	for y := 0; y < m.h; y++ {
		for x := 0; x < m.w; x++ {
			g, _, _, _ := im.At(r.Min.X+x, r.Min.Y+y).RGBA()
			m.v[y*m.w+x] = float64(g) / 65535
		}
	}
	return m
}

// độ phủ mặt nạ tại (x,y), cao hh px, tâm (cx,cy), lấy mẫu song tuyến
func (m *hsMaskT) at(x, y, cx, cy, hh float64) float64 {
	if m == nil {
		return 0
	}
	sc := float64(m.h) / hh
	u := (x-cx)*sc + float64(m.w)/2 - 0.5
	v := (y-cy)*sc + float64(m.h)/2 - 0.5
	if u < -1 || v < -1 || u > float64(m.w) || v > float64(m.h) {
		return 0
	}
	g := func(i, j int) float64 {
		if i < 0 || j < 0 || i >= m.w || j >= m.h {
			return 0
		}
		return m.v[j*m.w+i]
	}
	i, j := int(math.Floor(u)), int(math.Floor(v))
	fu, fv := u-float64(i), v-float64(j)
	return g(i, j)*(1-fu)*(1-fv) + g(i+1, j)*fu*(1-fv) + g(i, j+1)*(1-fu)*fv + g(i+1, j+1)*fu*fv
}

var (
	hsHM         []float64 // mặt nạ quả tim (0..1), có bóng sáng tối
	hsHMW, hsHMH int
	hsHMOnce     bool
)

func hsHeartMask() {
	if hsHMOnce {
		return
	}
	hsHMOnce = true
	hsBM = hsLoadMask(hsBonePNG) // z18: xương thật có vết nứt (kiểu A)
	hsBMok = hsLoadMask(hsBoneOkPNG)
	hsRegOK = [3]*hsMaskT{hsLoadMask(hsFrNeckOK), hsLoadMask(hsFrBodyOK), hsLoadMask(hsFrLegOK)}
	hsRegCr = [3]*hsMaskT{hsLoadMask(hsFrNeckCr), hsLoadMask(hsFrBodyCr), hsLoadMask(hsFrLegCr)}
	im, err := png.Decode(bytes.NewReader(hsHeartPNG))
	if err != nil {
		return
	}
	b := im.Bounds()
	hsHMW, hsHMH = b.Dx(), b.Dy()
	hsHM = make([]float64, hsHMW*hsHMH)
	for y := 0; y < hsHMH; y++ {
		for x := 0; x < hsHMW; x++ {
			r, _, _, _ := im.At(b.Min.X+x, b.Min.Y+y).RGBA()
			hsHM[y*hsHMW+x] = float64(r) / 65535
		}
	}
	_ = image.Point{}
}

// độ phủ quả tim tại điểm (x,y); cao hh px, tâm (cx,cy); lấy mẫu song tuyến
func hsHeartAt(x, y, cx, cy, hh float64) float64 {
	if hsHM == nil {
		return 0
	}
	sc := float64(hsHMH) / hh
	u := (x-cx)*sc + float64(hsHMW)/2 - 0.5
	v := (y-cy)*sc + float64(hsHMH)/2 - 0.5
	if u < -1 || v < -1 || u > float64(hsHMW) || v > float64(hsHMH) {
		return 0
	}
	g := func(i, j int) float64 {
		if i < 0 || j < 0 || i >= hsHMW || j >= hsHMH {
			return 0
		}
		return hsHM[j*hsHMW+i]
	}
	i, j := int(math.Floor(u)), int(math.Floor(v))
	fu, fv := u-float64(i), v-float64(j)
	return g(i, j)*(1-fu)*(1-fv) + g(i+1, j)*fu*(1-fv) + g(i, j+1)*(1-fu)*fv + g(i+1, j+1)*fu*fv
}

func hsInHeart(x, y, cx, cy, s float64) bool {
	r := s * 0.28
	if dx, dy := x-(cx-r), y-(cy-0.6*r); dx*dx+dy*dy <= r*r {
		return true
	}
	if dx, dy := x-(cx+r), y-(cy-0.6*r); dx*dx+dy*dy <= r*r {
		return true
	}
	// tam giác (cx-1.95r, cy-0.35r) (cx+1.95r, cy-0.35r) (cx, cy+2r)
	top := cy - 0.35*r
	if y < top || y > cy+2*r {
		return false
	}
	half := 1.95 * r * (cy + 2*r - y) / (2.35 * r)
	return math.Abs(x-cx) <= half
}

// khúc xương nghiêng 35° có vết nứt (cỡ N) — giống ảnh mẫu
func hsInBone(x, y, cx, cy, N float64) bool {
	ca, sa := math.Cos(35*math.Pi/180), math.Sin(35*math.Pi/180)
	px, py := x-cx, y-cy
	u := px*ca - py*sa // dọc thân xương (lên bên phải)
	v := px*sa + py*ca // ngang thân
	half, th, lr := 0.30*N, 0.075*N, 0.088*N
	in := math.Abs(u) <= half && math.Abs(v) <= th
	if !in {
		for _, ex := range []float64{-half - 0.02*N, half + 0.02*N} {
			for _, ey := range []float64{-0.07 * N, 0.07 * N} {
				if dx, dy := u-ex, v-ey; dx*dx+dy*dy <= lr*lr {
					in = true
				}
			}
		}
	}
	if !in {
		return false
	}
	// vết nứt zig-zag cắt ngang giữa thân
	z := [][2]float64{{-0.02 * N, -th - 1}, {0.035 * N, -0.02 * N}, {-0.03 * N, 0.025 * N}, {0.02 * N, th + 1}}
	for i := 0; i+1 < len(z); i++ {
		if vhSeg(u, v, z[i][0], z[i][1], z[i+1][0], z[i+1][1]) < 0.0175*N {
			return false
		}
	}
	return true
}

// hsDraw: vẽ toàn bộ bảng. bh = khoảng từ mép trên cửa sổ tới đáy màn hình (để đổi toạ độ "tính từ đáy")
func hsDraw(x0, y0, w, h, bh int32, k float64, st hsStats, fr *float64, reg *[3]float64) {
	d := newDIB(w, h)
	if d == nil {
		return
	}
	defer d.free()
	n := int(w) * int(h)
	for i := range d.pix {
		d.pix[i] = 0
	}
	at := func(p hsPos) (float64, float64) { return float64(w) - p.dx*k, float64(bh) - p.dy*k }
	glow := make([]byte, n*4) // quầng sáng: kênh 0 = xanh, 1 = đỏ, 2 = màu ô máu (wtBlur chỉ làm mờ 3 kênh đầu)
	var glowY []byte          // z59: quầng vàng (ô xương đang lành 50–79%) — mảng riêng, chỉ tạo khi cần

	// 2 ô mới cùng kiểu ô của game
	// màu ô xương theo giá trị (-1 = lành): xanh ≥80%, vàng 50–79%, đỏ <50% hoặc gãy (gãy → nhấp nháy); kênh quầng; hình nứt
	cCyan, cRed, cYel := [3]float64{142, 236, 245}, [3]float64{255, 72, 72}, [3]float64{255, 200, 60}
	blink := time.Now().UnixMilli()/450%2 == 1
	frCol := func(v float64) (c [3]float64, gch int, dim, crack bool) {
		switch {
		case v > 100:
			return cRed, 1, blink, true
		case v >= 0 && v < 50:
			return cRed, 1, false, true
		case v >= 0 && v < 80:
			return cYel, 3, false, true
		}
		return cCyan, 0, false, false
	}
	frV := -1.0
	if fr != nil {
		frV = *fr
	}
	hsHeartMask()
	// màu ô máu: xanh ≥80%, vàng 20–79%, đỏ nhấp nháy <20%
	hR, hG, hB := 142.0, 236.0, 245.0
	hDim := false
	if st.H != nil {
		if *st.H < 20 {
			hR, hG, hB = 255, 72, 72
			hDim = time.Now().UnixMilli()/450%2 == 1
		} else if *st.H < 80 {
			hR, hG, hB = 255, 200, 60
		}
	}
	hex := func(p hsPos, ch int, col [3]float64, dim bool, icon func(x, y, cx, cy float64) bool, mask func(x, y, cx, cy float64) float64, ir, ig, ib float64) {
		cx, cy := at(p)
		ri := p.w / 2 * k
		R := ri / 0.866
		// z63: giống ô có sẵn của game — nền gần như trong suốt (chỉ phủ nhẹ màu ô, thấy cỏ phía sau), mép trong sáng dần,
		// viền dày dịu màu, quầng sáng chủ yếu quanh hình (trước: nền tối 60%, viền mảnh sáng gắt)
		bw := math.Max(2, 3.2*k)
		cR, cG, cB := col[0], col[1], col[2]
		er, eg, eb, ea := cR*0.8, cG*0.8, cB*0.8, 0.92
		tR, tG, tB := cR*0.38, cG*0.38, cB*0.38 // nền: lớp màu ô sẫm trong suốt (đo trên ảnh ô dạ dày của game: ≈ 10,88,98 phủ 45%)
		if cR == 142 {
			tR, tG, tB = 10, 88, 98
		}
		ta, ga := 0.45, 0.12 // phủ nền, sáng nhẹ mép trong
		if dim {
			ea, ta, ga = 0.5, 0.3, 0.05
		}
		icx, icy := cx, cy-3*k // z15: hình to giữa ô, ô số đè lên trước (như ô dạ dày)
		xa, xb := int(cx-ri-2), int(cx+ri+3)
		ya, yb := int(cy-R-2), int(cy+R+3)
		for y := ya; y < yb; y++ {
			if y < 0 || y >= int(h) {
				continue
			}
			for x := xa; x < xb; x++ {
				if x < 0 || x >= int(w) {
					continue
				}
				px, py := float64(x)+0.5-cx, float64(y)+0.5-cy
				dh := vhHex(px, py, ri)
				if dh > 2 {
					continue
				}
				o := (y*int(w) + x) * 4
				if in := vhCov(dh); in > 0 {
					e := math.Max(0, 1-math.Max(0, -dh)/(7*k))
					hsOver(d.pix, o, tR, tG, tB, in*ta)
					hsOver(d.pix, o, cR, cG, cB, in*ga*e*e)
				}
				bd := vhCov(math.Abs(dh+bw/2) - bw/2)
				hsOver(d.pix, o, er, eg, eb, bd*ea)
				// hình: lấy mẫu 4×4 cho mịn
				cov := 0.0
				if mask != nil {
					cov = mask(float64(x)+0.5, float64(y)+0.5, icx, icy) * 16
				} else {
					for sy := 0; sy < 4; sy++ {
						for sx := 0; sx < 4; sx++ {
							if icon(float64(x)+(float64(sx)+0.5)/4, float64(y)+(float64(sy)+0.5)/4, icx, icy) {
								cov++
							}
						}
					}
				}
				cov /= 16
				hsOver(d.pix, o, ir, ig, ib, cov)
				gv := math.Max(bd*0.4, cov) // quầng sáng: hình sáng rõ, viền chỉ hơi sáng (như ô game)
				gb, c := glow, ch
				if ch == 3 {
					if glowY == nil {
						glowY = make([]byte, n*4)
					}
					gb, c = glowY, 0
				}
				if v := byte(gv * 255); v > gb[o+c] {
					gb[o+c] = v
				}
			}
		}
	}
	{
		ir, ig, ib := hR+(255-hR)*0.72, hG+(255-hG)*0.72, hB+(255-hB)*0.72 // z63: hình trắng ánh màu ô (như hình ô game)
		if hDim {
			ir, ig, ib = hR*0.5, hG*0.5, hB*0.5
		}
		hex(hsHeart, 2, [3]float64{hR, hG, hB}, hDim, nil, func(x, y, cx, cy float64) float64 { return hsHeartAt(x, y, cx, cy, 60*k*hsHeart.w/84) }, ir, ig, ib) // z61: hình co theo cỡ ô
	}
	boneHex := func(p hsPos, v float64, reg int) { // reg: 0 cổ, 1 thân, 2 chân; -1 = ô xương chung (plugin cũ)
		c, gch, dim, crack := frCol(v)
		ir, ig, ib := c[0]+(255-c[0])*0.72, c[1]+(255-c[1])*0.72, c[2]+(255-c[2])*0.72
		if dim {
			ir, ig, ib = c[0]*0.5, c[1]*0.5, c[2]*0.5
		}
		bm := hsBMok // xương lành / ≥80% → liền; dưới 80% hoặc gãy → nứt
		if crack {
			bm = hsBM
		}
		if reg >= 0 && reg < 3 && hsRegOK[reg] != nil && hsRegCr[reg] != nil {
			bm = hsRegOK[reg]
			if crack {
				bm = hsRegCr[reg]
			}
		}
		isz, up := 56.0, 0.0
		if reg >= 0 {
			isz, up = 72, 4 // z61: biểu tượng vùng (sọ / lồng ngực / chân) có lề trong ảnh → vẽ to hơn cho rõ, nhích lên nhường chỗ ô số
		}
		hex(p, gch, c, dim, nil, func(x, y, cx, cy float64) float64 { return bm.at(x, y, cx, cy-up*k, isz*k*p.w/84) }, ir, ig, ib)
	}
	bonePos := [3]hsPos{hsBoneH, hsBoneB, hsBone}
	if reg != nil {
		for i, v := range reg {
			boneHex(bonePos[i], v, i)
		}
	} else {
		boneHex(hsBone, frV, -1)
	}
	// quầng sáng quanh viền + hình (thêm phía sau)
	rad := int(4*k + 1)
	wtBlur(glow, int(w), int(h), rad)
	wtBlur(glow, int(w), int(h), rad)
	if glowY != nil {
		wtBlur(glowY, int(w), int(h), rad)
		wtBlur(glowY, int(w), int(h), rad)
	}
	for i := 0; i < n; i++ {
		gc, gr, gh := float64(glow[i*4])/255*0.55, float64(glow[i*4+1])/255*0.55, float64(glow[i*4+2])/255*0.55
		o := i * 4
		gy := 0.0
		if glowY != nil {
			gy = float64(glowY[i*4]) / 255 * 0.55
		}
		if gc < 0.004 && gr < 0.004 && gh < 0.004 && gy < 0.004 {
			continue
		}
		for _, q := range [][4]float64{{cCyan[0], cCyan[1], cCyan[2], gc}, {cRed[0], cRed[1], cRed[2], gr}, {hR, hG, hB, gh}, {cYel[0], cYel[1], cYel[2], gy}} { // q = R,G,B,độ phủ
			ga := q[3]
			if ga < 0.004 {
				continue
			}
			a := float64(d.pix[o+3]) / 255
			d.pix[o] = byte(math.Min(255, float64(d.pix[o])+q[2]*ga*(1-a)))
			d.pix[o+1] = byte(math.Min(255, float64(d.pix[o+1])+q[1]*ga*(1-a)))
			d.pix[o+2] = byte(math.Min(255, float64(d.pix[o+2])+q[0]*ga*(1-a)))
			d.pix[o+3] = byte(math.Min(255, (a+ga*(1-a))*255+.5))
		}
	}

	// ô số (góc vuông): nền tối, viền 1 px, chữ trắng (đỏ khi dưới 25%)
	badge := func(p hsPos, dyf float64, txt string, px float64, red bool, fc *[3]float64) {
		heart := p == hsHeart
		cx, cy := at(p)
		cy += p.w * dyf * k
		m := hsText(txt, int32(math.Max(9, math.Round(px*k))))
		if m == nil {
			return
		}
		tw := float64(m.x1 - m.x0 + 1)
		bh2 := px * k * 1.15
		pw := 6 * k
		bx0, bx1 := cx-tw/2-pw, cx+tw/2+pw
		by0, by1 := cy-bh2/2, cy+bh2/2
		er, eg, eb := 95.0, 225.0, 235.0
		tr, tg, tb := 255.0, 255.0, 255.0
		if heart {
			er, eg, eb = hR, hG, hB
			tr, tg, tb = math.Min(255, hR+40), math.Min(255, hG+60), math.Min(255, hB+60)
		} else if fc != nil {
			er, eg, eb = fc[0], fc[1], fc[2]
			tr, tg, tb = math.Min(255, fc[0]+40), math.Min(255, fc[1]+60), math.Min(255, fc[2]+60)
		} else if red {
			tr, tg, tb = 255, 72, 72
		}
		bwd := math.Max(1, math.Round(k))
		for y := int(math.Floor(by0)); y <= int(math.Ceil(by1)); y++ {
			if y < 0 || y >= int(h) {
				continue
			}
			for x := int(math.Floor(bx0)); x <= int(math.Ceil(bx1)); x++ {
				if x < 0 || x >= int(w) {
					continue
				}
				fx, fy := float64(x)+0.5, float64(y)+0.5
				// độ phủ của hình chữ nhật (mép mịn)
				cxv := math.Max(0, math.Min(1, math.Min(fx-bx0, bx1-fx)+0.5))
				cyv := math.Max(0, math.Min(1, math.Min(fy-by0, by1-fy)+0.5))
				in := cxv * cyv
				if in <= 0 {
					continue
				}
				o := (y*int(w) + x) * 4
				hsOver(d.pix, o, 6, 22, 26, in*0.85)
				edge := math.Min(fx-bx0, math.Min(bx1-fx, math.Min(fy-by0, by1-fy)))
				if edge < bwd {
					hsOver(d.pix, o, er, eg, eb, in)
				}
			}
		}
		// chữ: canh giữa ô theo phần có nét
		ox := int(math.Round(cx - tw/2 - float64(m.x0)))
		oy := int(math.Round(cy - float64(m.h)/2 + 0.5*k))
		for y := 0; y < m.h; y++ {
			py := oy + y
			if py < 0 || py >= int(h) {
				continue
			}
			for x := m.x0; x <= m.x1; x++ {
				pxx := ox + x
				if pxx < 0 || pxx >= int(w) {
					continue
				}
				if c := m.cov[y*m.w+x]; c > 0.01 {
					hsOver(d.pix, (py*int(w)+pxx)*4, tr, tg, tb, c)
				}
			}
		}
	}
	pct := func(v *float64) (string, bool) {
		if v == nil {
			return "", false
		}
		x := math.Max(0, math.Min(999, *v))
		return strconv.Itoa(int(math.Round(x))) + "%", x < 25
	}
	big, small := 17.0, 14.0
	if t, r := pct(st.S); t != "" {
		badge(hsFoot, 0.36, t, big, r, nil)
	}
	if t, r := pct(st.F); t != "" {
		badge(hsStom, 0.36, t, big, r, nil)
	}
	if t, r := pct(st.W); t != "" {
		badge(hsWater, 0.36, t, big, r, nil)
	}
	if t, r := pct(st.A); t != "" {
		badge(hsAlpha, 0.27, t, small, r, nil)
	}
	if t, r := pct(st.B); t != "" {
		badge(hsBeta, 0.27, t, small, r, nil)
	}
	if t, r := pct(st.G); t != "" {
		badge(hsGamma, 0.27, t, small, r, nil)
	}
	if t, _ := pct(st.H); t != "" {
		badge(hsHeart, 0.25, t, 12.5*math.Min(1, hsHeart.w/84+0.1), false, nil)
	} else {
		badge(hsHeart, 0.25, "–", 12.5*math.Min(1, hsHeart.w/84+0.1), false, nil)
	}
	if reg != nil { // z59: mỗi vùng 1 ô riêng · z61: biểu tượng nói vùng nào → chữ dưới ô chỉ còn "100%" / "40%" / "GÃY"
		for i, v := range reg {
			c, _, _, _ := frCol(v)
			badge(bonePos[i], 0.215, hsFrTxt(i, v), 12.5*math.Min(1, bonePos[i].w/84+0.1), false, &c) // z61: ô số đẩy lên, không lẹm viền tổ ong
		}
	} else {
		t := "GÃY" // plugin cũ: 1 ô chung
		if frV <= 100 {
			t = strconv.Itoa(int(math.Round(math.Max(0, frV)))) + "%"
		}
		c, _, _, _ := frCol(frV)
		badge(hsBone, 0.215, t, 12.5*math.Min(1, hsBone.w/84+0.1), false, &c)
	}

	pt, sz, src := ulwPoint{x0, y0}, ulwSize{w, h}, ulwPoint{0, 0}
	blend := uint32(0x01FF0000)
	pUpdateLayeredWindow.Call(hsWnd, 0, uintptr(unsafe.Pointer(&pt)), uintptr(unsafe.Pointer(&sz)), d.dc,
		uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), 2)
	setPos(hsWnd, HWND_TOPMOST, x0, y0, w, h, SWP_NOACTIVATE|SWP_SHOWWINDOW)
}
