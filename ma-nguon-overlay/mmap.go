//go:build windows

package main

// 10/12: BẢN ĐỒ TRÒN góc trên bên trái màn hình game (phím M bật / tắt).
//   Nền: ảnh đảo trang ghép 1 lần gửi sang (cmd "mmimg"). Bắc luôn ở trên, bản đồ không xoay.
//   Chấm: vị trí của CHÍNH MÌNH, trang hỏi Trạm (RCON máy chủ mình) 2 giây / lần (cmd "mmpos"), app cho trượt mượt ở giữa.
//   Mũi tên: xoay theo chuột (đọc chuyển động chuột thô của Windows — không đọc bộ nhớ game) và tự chỉnh lại
//   theo hướng chạy thật mỗi khi khủng long chạy thẳng; tỉ lệ "độ / lần kéo chuột" tự học dần rồi lưu lại.
// Cửa sổ layered xuyên chuột, không lấy focus của game.

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"
)

var (
	mmWnd   uintptr
	mmShown bool
	mmOn    atomic.Bool  // người chơi bật bằng phím M (mặc định bật)
	mmDX    atomic.Int64 // tổng chuyển động chuột ngang (đếm thô) khi đang điều khiển camera trong game
	mmMu    sync.Mutex
	mmPic   *image.NRGBA
	mmPicK  float64 // px ảnh nền / px mặt phẳng bản đồ
	mmHave  bool
	mmFrom  [2]float64 // điểm bắt đầu trượt
	mmTo    [2]float64 // vị trí mới nhất
	mmAt    time.Time  // lúc nhận vị trí mới nhất
	mmLastQ time.Time
	mmOkAt  time.Time // 11/12: lần cuối Trạm trả vị trí được
	// hướng
	mmTheta     float64  // radian, 0 = sang phải (Đông), tăng theo chiều kim đồng hồ trên màn hình
	mmK         = 0.0025 // radian / 1 đếm chuột (tự học)
	mmDXUsed    int64    // mmDX đã cộng vào mmTheta
	mmWanted    bool     // đã báo trang cần dữ liệu
	mmCurOK     bool
	mmHeadOK    bool // đã biết hướng thật (chạy thẳng ít nhất 1 lần) — chưa biết thì vẽ chấm tròn, không vẽ mũi tên
	mmAnc       [2]float64
	mmAncDX     int64
	mmAncAt     time.Time
	mmAncOK     bool
	mmSegOK     bool
	mmSegPhi    float64
	mmStableOK  bool
	mmStablePhi float64
	mmStableDX  int64
	mmYawOK     bool
	mmYawPrev   float64
	mmYawDX     int64
	mmMouseAt   atomic.Int64 // lần cuối chuột kéo camera (ns)
)

var (
	pRegisterRawInputDevices = user32.NewProc("RegisterRawInputDevices")
	pGetRawInputData         = user32.NewProc("GetRawInputData")
	pGetCursorInfo           = user32.NewProc("GetCursorInfo")
)

func mmKFile() string {
	base, _ := os.UserConfigDir()
	return filepath.Join(base, "VNUT-AutoNuoi", "minimap-k.txt")
}

func mmInit() {
	mmOn.Store(true)
	// z183b: hệ số đổi toạ độ game → px bản đồ là hằng số cố định (VM_CAL0 trong vmap.js: x = 256 + gx·K, y = 256 + gy·K, cs = 1)
	// → đặt sẵn ngay lúc mở app. Trước đây phải chờ trang gửi "mmcal" 1 lần; mở app lúc ĐANG ở trong game thì tin đó có thể đi trước
	// khi trang sẵn sàng rồi mất hẳn (trang tưởng đã gửi, không gửi lại) → bản đồ tròn không bao giờ hiện cho tới khi mở lại app.
	const mmK0 = 0.0002616532909335865
	mmMu.Lock()
	if !mmCalOK {
		mmCal, mmCalOK = [7]float64{mmK0, 0, 256, 0, mmK0, 256, 1}, true
	}
	mmMu.Unlock()
	mmCfgLoad() // 7.9.257: vị trí / cỡ / phóng to người chơi đã chỉnh
	if b, err := os.ReadFile(mmKFile()); err == nil {
		if v, err := strconv.ParseFloat(strings.TrimSpace(string(b)), 64); err == nil && math.Abs(v) > 0.0002 && math.Abs(v) < 0.03 {
			mmK = v
		}
	}
	exs := uintptr(WS_EX_TOPMOST | WS_EX_TOOLWINDOW | WS_EX_LAYERED | WS_EX_NOACTIVATE | WS_EX_TRANSPARENT)
	mmWnd, _, _ = pCreateWindowExW.Call(exs, uintptr(unsafe.Pointer(u16("VNUTPopup"))), uintptr(unsafe.Pointer(u16("VNUT Minimap"))),
		WS_POPUP, 0, 0, 10, 10, 0, 0, hInst, 0)
	if r, _, _ := pSetWindowDisplayAffinity.Call(mmWnd, 0x11); r != 0 { // WDA_EXCLUDEFROMCAPTURE: không tự chụp chính mình
		mmExcl = true
		mmExclOK = true
	}
	go mmStreamLoop() // 12/12: đang livestream → cho phần mềm phát trực tiếp thấy bản đồ (mmstream.go)
	// chuột thô: nhận cả khi app không ở trước (RIDEV_INPUTSINK) — chỉ đọc, không chặn gì của game
	d := struct {
		page, usage uint16
		flags       uint32
		target      uintptr
	}{1, 2, 0x100, hostWnd}
	if r, _, err := pRegisterRawInputDevices.Call(uintptr(unsafe.Pointer(&d)), 1, unsafe.Sizeof(d)); r == 0 {
		logf("bản đồ tròn: không đăng ký được chuột thô: %v", err)
	}
	go mmLoop()
}

// mmRaw: WM_INPUT (luồng giao diện). Chỉ cộng khi game đang ở trước và con trỏ chuột đang ẩn (đang xoay camera, không mở menu).
func mmRaw(lp uintptr) {
	var buf [64]byte
	sz := uint32(len(buf))
	r, _, _ := pGetRawInputData.Call(lp, 0x10000003, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&sz)), 24) // RID_INPUT, sizeof(RAWINPUTHEADER)
	if int32(r) <= 0 || *(*uint32)(unsafe.Pointer(&buf[0])) != 0 {                                                       // RIM_TYPEMOUSE
		return
	}
	if *(*uint16)(unsafe.Pointer(&buf[24]))&1 != 0 { // MOUSE_MOVE_ABSOLUTE (bút / remote) → bỏ
		return
	}
	dx := *(*int32)(unsafe.Pointer(&buf[36]))
	if dx == 0 || !mmCam() {
		return
	}
	mmDX.Add(int64(dx))
	if dx > 2 || dx < -2 {
		mmMouseAt.Store(time.Now().UnixNano())
	}
}

var mmCamAt atomic.Int64
var mmCamOK atomic.Bool

// mmCam: đang điều khiển camera trong game (game ở trước + con trỏ ẩn) — kiểm tra tối đa 10 lần / giây
func mmCam() bool {
	now := time.Now().UnixNano()
	if now-mmCamAt.Load() < int64(100*time.Millisecond) {
		return mmCamOK.Load()
	}
	mmCamAt.Store(now)
	ok := false
	if _, g := gameForeground(); g && !tabIsOn() {
		ci := struct {
			cb, flags uint32
			cur       uintptr
			x, y      int32
		}{}
		ci.cb = uint32(unsafe.Sizeof(ci))
		if r, _, _ := pGetCursorInfo.Call(uintptr(unsafe.Pointer(&ci))); r != 0 {
			ok = ci.flags&1 == 0 // CURSOR_SHOWING tắt → đang xoay camera
		}
	}
	mmCamOK.Store(ok)
	return ok
}

// mmKey: phím M (chỉ xem, không nuốt phím) — bật / tắt khi đang trong game
var mmMDown atomic.Bool
var mmKeyAt atomic.Int64

func mmKey(vk uint32, down bool) {
	mmChatKey(vk, down) // 7.9.257: đang gõ chat trong game thì phím M không mở bản đồ
	if vk != 0x4D {
		return
	}
	if !down {
		mmMDown.Store(false)
		return
	}
	if mmMDown.Swap(true) { // giữ phím (lặp phím) → chỉ tính 1 lần
		return
	}
	if now := time.Now().UnixNano(); now-mmKeyAt.Load() < int64(400*time.Millisecond) { // chống bấm đúp / phím gửi trùng
		return
	} else {
		mmKeyAt.Store(now)
	}
	// z22: phím M = mở / đóng BẢN ĐỒ ĐẢO to (mục Bản đồ của app) ngay trong game; lúc mở thì bản đồ tròn tự ẩn
	if mmBig.Load() {
		// 7.9.257 (13/12 21:21): che app NGAY (DWM) trước khi trang rời chế độ bản đồ → không loé mục THÔNG TIN lúc đóng
		if h := findAppWindow(); h != 0 {
			dwmCloak(h, true)
		}
		tabHideFast.Store(true)
		if tabIsOn() {
			go tabToggle(false)
		}
		mmBigOff()
		logf("bản đồ to: đóng (phím M)")
		return
	}
	// 7.9.257: BẬT LẠI phím M (chủ server yêu cầu 13/12) — trừ lúc đang gõ chat trong game
	if why := mmTypingWhy(); why != "" {
		logf("bản đồ to: bỏ qua phím M (đang gõ chữ trong game: %s)", why)
		return
	}
	if _, g := gameForeground(); !g || tabIsOn() || srvLocked() {
		return
	}
	mmBig.Store(true)
	mmBigAt.Store(time.Now().UnixNano())
	go mmOpen(mmOpenSeq.Add(1))
}

// 7.9.257 (13/12 21:21, chủ server: "nhấn M ban đầu hiện tab thông tin rồi mới hiện bản đồ, đè cả khung chat F4, mở chậm"):
// cửa sổ app lúc ẩn vẫn giữ khung hình cũ (mục THÔNG TIN / khung chat F4) → nếu hiện ngay thì loé khung cũ rồi mới thành bản đồ.
// Giờ: che app → tắt khung chat F4 / bảng xổ số nếu đang mở → đặt cỡ phủ màn hình game NGAY TRONG LÚC CHE → trang vào chế độ
// bản đồ, vẽ xong thì báo "mmready" → mới hiện app. Khung hình đầu tiên người chơi thấy đã là bản đồ.
var (
	mmOpenSeq  atomic.Int64
	mmReadyCh  = make(chan struct{}, 1)
	mmReadySeq atomic.Int64
)

func mmReady() {
	select {
	case mmReadyCh <- struct{}{}:
	default:
	}
}

func mmOpen(seq int64) {
	t0 := time.Now()
	h := findAppWindow()
	if h == 0 || currentSession() == nil {
		mmBig.Store(false)
		return
	}
	tabMu.Lock()
	dwmCloak(h, true)
	tabStashed = true
	tabMu.Unlock()
	if aiOnly.Swap(false) { // đang mở khung chat riêng (F4) → tắt + giấu nhân vật trợ lý
		evalApp("window.__vnutAiOnly&&window.__vnutAiOnly(false)")
		aiFigHide()
	}
	aiLabelHide()
	if xsOnly.Swap(false) { // đang ở bảng xổ số
		evalApp("window.__vnutXsOnly&&window.__vnutXsOnly(false)")
		xsOffAt = time.Now()
	}
	aiStale.Store(false) // không cần tấm ảnh phủ: chờ trang vẽ xong bản đồ rồi mới hiện
	mon := tabMonitor(h)
	if r, ok := windowRect(h); !ok || r != mon {
		setPos(h, 0, mon.Left, mon.Top, mon.W(), mon.H(), SWP_NOZORDER|SWP_NOACTIVATE)
	}
	// 14/12 (z192, chủ server: "nhấn M mất hơn 1 giây"): lúc cửa sổ bị DWM che, trình duyệt của app coi như bị ẩn → ngừng vẽ, trang không
	// bao giờ kịp báo "mmready" (luôn chờ hết 450ms) rồi hiện ra mới bắt đầu vẽ bản đồ. Giờ: đặt vùng hiện RỖNG (không thấy gì, chuột xuyên
	// qua), đưa cửa sổ lên trên game và bỏ che → trang vẫn vẽ bình thường; vẽ xong bản đồ (~2 khung hình) mới mở vùng hiện bản đồ.
	if er, _, _ := pCreateRectRgn.Call(0, 0, 0, 0); er != 0 {
		pSetWindowRgn.Call(h, er, 1)
		mmRgnOn.Store(true)
		setPos(h, HWND_TOPMOST, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE|SWP_SHOWWINDOW)
		dwmCloak(h, false)
	}
	select {
	case <-mmReadyCh: // bỏ tin cũ
	default:
	}
	evalApp("window.__vnutMMCfg&&window.__vnutMMCfg(" + mmCfgOpenJSON() + ")") // vị trí / cỡ bản đồ tròn để vẽ bản xem trước đúng chỗ
	evalApp("window.__vnutMapMode&&window.__vnutMapMode(true)")
	evalApp("window.__vnutMMReady&&window.__vnutMMReady(" + strconv.Itoa(int(mon.W())) + "," + strconv.Itoa(int(mon.H())) + ")")
	ready := false
	select {
	case <-mmReadyCh:
		ready = true
	case <-time.After(450 * time.Millisecond):
	}
	mmRegionInit() // chỉ hiện khung bản đồ giữa màn hình + bản đồ tròn (không phủ kín) — trang gửi vùng chính xác ngay sau (mmrgn)
	if seq != mmOpenSeq.Load() || !mmBig.Load() { // đã nhấn M đóng trong lúc chờ
		dwmCloak(h, true)
		setPos(h, HWND_NOTOPMOST, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE)
		mmRegionClear(h)
		logf("bản đồ to: huỷ mở (đã đóng trong lúc chờ)")
		return
	}
	for i := 0; i < 3 && !tabIsOn(); i++ {
		if d := tabDebounce + 5*time.Millisecond - time.Since(tabLastGet()); d > 0 {
			time.Sleep(d)
		}
		tabToggle(true)
	}
	if tabIsOn() { // bỏ "luôn trên cùng" tạm lúc chờ trang vẽ (vẫn nằm trên game)
		setPos(h, HWND_NOTOPMOST, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE)
		setPos(h, HWND_TOP, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE)
	}
	logf("bản đồ to: mở (phím M) sau %dms · trang vẽ sẵn=%v", time.Since(t0).Milliseconds(), ready)
}

var mmBig atomic.Bool
var mmBigAt atomic.Int64

// 7.9.257: KHUNG CHAT CỦA GAME — Enter mở khung chat / gửi tin (đóng), Esc đóng. Đang gõ chat thì phím M không mở bản đồ to.
// Không đọc được game nên đoán theo phím.
// z208 (14/12 18:59, chủ server: "nhấn Enter hiện khung chat, gõ tới chữ M thì lại hiện bản đồ"): trước đây mỗi lần Enter đảo bật/tắt,
// lệch 1 lần là ngược luôn (Enter ở chỗ khác, trạng thái đã quá 60 giây nhưng chưa ai xoá, mất phím nhả Enter → Enter sau không tính…)
// → Enter mở khung chat lại bị tính là đóng → gõ chữ M mở bản đồ. Giờ phím M KHÔNG mở bản đồ khi có MỘT trong các dấu hiệu đang gõ chữ:
//   1. khung chat đang mở theo phím Enter (còn gõ chữ trong 90 giây gần nhất); trạng thái hết hạn thì Enter kế tiếp luôn tính là MỞ
//   2. vừa bấm Enter (3 giây) — chữ M là chữ đầu tiên gõ sau Enter
//   3. vừa gõ 2+ chữ không dùng để điều khiển (khác W A S D E Q F C M) trong 2,5 giây
var (
	mmChatOn  atomic.Bool
	mmChatAt  atomic.Int64 // lần gần nhất thấy đang gõ chat (Enter mở khung chat / gõ chữ lúc khung đang mở)
	mmEnterDn atomic.Bool
	mmEnterEv atomic.Int64 // phím Enter xuống gần nhất (kể cả lặp phím)
	mmEnterAt atomic.Int64 // lần bấm Enter mới gần nhất trong game
	mmTypeAt  [8]atomic.Int64
	mmTypeI   atomic.Uint32
)

// mmPlayKey: phím chữ dùng để điều khiển khi chơi (không tính là đang gõ chữ)
func mmPlayKey(vk uint32) bool {
	switch vk {
	case 'W', 'A', 'S', 'D', 'E', 'Q', 'F', 'C', 'M':
		return true
	}
	return false
}

// mmChatKey: chạy trong hook bàn phím (phải nhẹ) — mọi phím thật, xuống và nhả
func mmChatKey(vk uint32, down bool) {
	now := time.Now().UnixNano()
	if vk == 0x0D { // Enter
		if !down {
			mmEnterDn.Store(false)
			return
		}
		last := mmEnterEv.Swap(now)
		if mmEnterDn.Swap(true) && now-last < int64(700*time.Millisecond) { // giữ Enter (lặp phím) → 1 lần; mất phím nhả thì lần sau vẫn tính
			return
		}
		if _, g := gameForeground(); !g || tabIsOn() {
			mmChatOn.Store(false)
			return
		}
		mmEnterAt.Store(now)
		on := !mmChatting() // chưa mở / đã hết hạn → Enter này là MỞ khung chat
		mmChatOn.Store(on)
		if on {
			mmChatAt.Store(now)
		}
		return
	}
	if !down {
		return
	}
	if vk == 0x1B { // Esc
		mmChatOn.Store(false)
		return
	}
	if vk >= 'A' && vk <= 'Z' && !mmPlayKey(vk) {
		mmTypeAt[mmTypeI.Add(1)%uint32(len(mmTypeAt))].Store(now)
		if mmChatOn.Load() {
			mmChatAt.Store(now) // đang gõ chat → khung chat vẫn mở
		}
	}
}

func mmChatting() bool {
	if !mmChatOn.Load() {
		return false
	}
	if time.Now().UnixNano()-mmChatAt.Load() > int64(90*time.Second) {
		mmChatOn.Store(false)
		return false
	}
	return true
}

// mmTypingWhy: phím M lúc này là đang gõ chữ (không mở bản đồ) — trả lý do, "" = không
func mmTypingWhy() string {
	if mmChatting() {
		return "khung chat đang mở"
	}
	now := time.Now().UnixNano()
	if now-mmEnterAt.Load() < int64(3*time.Second) {
		return "vừa bấm Enter"
	}
	n := 0
	for i := range mmTypeAt {
		if t := mmTypeAt[i].Load(); t > 0 && now-t < int64(2500*time.Millisecond) {
			n++
		}
	}
	if n >= 2 {
		return "vừa gõ chữ"
	}
	return ""
}

// 7.9.257: VỊ TRÍ / CỠ / MỨC PHÓNG TO của bản đồ tròn — người chơi chỉnh trong khung bản đồ to (phím M), lưu trong máy.
// FX, FY: góc trên-trái theo phần của cửa sổ game (< 0 = chỗ mặc định góc trên-trái) · FS: đường kính / chiều cao cửa sổ game
// (0 = mặc định 300/1440) · Z: phóng to (1 = như cũ).
// z321: số đo vẽ bản đồ tròn trong 1 phút (perfSysLoop đọc rồi đặt lại)
var mmPfN, mmPfSlow, mmPfMax atomic.Int64

type mmCfgT struct {
	FX float64 `json:"fx"`
	FY float64 `json:"fy"`
	FS float64 `json:"fs"`
	Z  float64 `json:"z"`
}

var (
	mmCfgMu sync.Mutex
	mmCfgV  = mmCfgT{FX: -1, FY: -1, FS: 0, Z: 1}
)

func mmCfgFile() string {
	base, _ := os.UserConfigDir()
	return filepath.Join(base, "VNUT-AutoNuoi", "minimap-cfg.json")
}

func mmCfgClamp(c mmCfgT) mmCfgT {
	if !(c.Z >= 0.5) {
		if c.Z > 0 {
			c.Z = 0.5
		} else {
			c.Z = 1
		}
	}
	if c.Z > 3 {
		c.Z = 3
	}
	if c.FS != 0 && !(c.FS >= 0.09) {
		c.FS = 0.09
	}
	if c.FS > 0.5 {
		c.FS = 0.5
	}
	if c.FX < 0 || c.FY < 0 || math.IsNaN(c.FX) || math.IsNaN(c.FY) {
		c.FX, c.FY = -1, -1
	} else {
		c.FX, c.FY = math.Min(c.FX, 1), math.Min(c.FY, 1)
	}
	return c
}

func mmCfgLoad() {
	b, err := os.ReadFile(mmCfgFile())
	if err != nil {
		return
	}
	var c mmCfgT
	if json.Unmarshal(b, &c) == nil {
		mmCfgMu.Lock()
		mmCfgV = mmCfgClamp(c)
		mmCfgMu.Unlock()
	}
}

func mmCfgGet() mmCfgT {
	mmCfgMu.Lock()
	defer mmCfgMu.Unlock()
	return mmCfgV
}

func mmCfgJSON() string {
	b, _ := json.Marshal(mmCfgGet())
	return string(b)
}

// mmCfgOpenJSON: cấu hình + vị trí cửa sổ game so với app lúc mở bản đồ to (ga = [trái, trên, rộng, cao] theo phần của app;
// game toàn màn hình = [0,0,1,1]) — trang vẽ bản xem trước đúng chỗ bản đồ tròn thật sẽ hiện
func mmCfgOpenJSON() string {
	ga := [4]float64{0, 0, 1, 1}
	if h, g := findAppWindow(), findGameWindow(); h != 0 && g != 0 {
		a := tabMonitor(h)
		if r, ok := windowRect(g); ok && a.W() > 0 && a.H() > 0 && r.W() > 0 && r.H() > 0 {
			ga = [4]float64{float64(r.Left-a.Left) / float64(a.W()), float64(r.Top-a.Top) / float64(a.H()), float64(r.W()) / float64(a.W()), float64(r.H()) / float64(a.H())}
		}
	}
	b, _ := json.Marshal(struct {
		mmCfgT
		GA [4]float64 `json:"ga"`
	}{mmCfgGet(), ga})
	return string(b)
}

// mmRect: chỗ + cỡ bản đồ tròn trên màn hình (theo cửa sổ game + cấu hình người chơi) — mmLoop và vùng hiện lúc mở bản đồ to dùng chung
func mmRect(area RECT, cf mmCfgT) (x0, y0, D int32) {
	k := float64(area.Bottom-area.Top) / 1440
	aw, ah := float64(area.Right-area.Left), float64(area.Bottom-area.Top)
	D = int32(300*k + 0.5) // 10/12: mẫu 4, to hơn (220 → 300)
	if cf.FS > 0 {
		D = int32(cf.FS*ah + 0.5)
	}
	if D < 120 {
		D = 120
	}
	x0, y0 = area.Left+int32(22*k), area.Top+int32(22*k)
	if cf.FX >= 0 && cf.FY >= 0 {
		x0, y0 = area.Left+int32(cf.FX*aw+0.5), area.Top+int32(cf.FY*ah+0.5)
	}
	if x0+D > area.Right { // không cho ra ngoài cửa sổ game
		x0 = area.Right - D
	}
	if y0+D > area.Bottom {
		y0 = area.Bottom - D
	}
	if x0 < area.Left {
		x0 = area.Left
	}
	if y0 < area.Top {
		y0 = area.Top
	}
	return
}

// 7.9.257 (13/12 20:40, chủ server yêu cầu): BẢN ĐỒ TO KHÔNG PHỦ KÍN MÀN HÌNH — app vẫn phủ màn hình game (để vẽ bản đồ tròn đúng chỗ)
// nhưng cửa sổ bị cắt chỉ còn: khung bản đồ ở giữa (1/2 màn hình) + bản đồ tròn + khung chỉnh. Ngoài các ô đó nhìn thấy game.
var mmRgnOn atomic.Bool
var pCreateEllipticRgn = gdi32.NewProc("CreateEllipticRgn")

// mmRegionSet: mỗi ô [x, y, rộng, cao] hoặc [x, y, rộng, cao, 1] (1 = hình tròn / elip — bản đồ tròn)
func mmRegionSet(h uintptr, rs [][]float64) {
	var rg uintptr
	for _, r := range rs {
		if len(r) < 4 {
			continue
		}
		x0, y0 := int32(math.Floor(r[0])), int32(math.Floor(r[1]))
		x1, y1 := int32(math.Ceil(r[0]+r[2])), int32(math.Ceil(r[1]+r[3]))
		if x0 < 0 {
			x0 = 0
		}
		if y0 < 0 {
			y0 = 0
		}
		if x1 <= x0 || y1 <= y0 {
			continue
		}
		var one uintptr
		if len(r) >= 5 && r[4] == 1 {
			one, _, _ = pCreateEllipticRgn.Call(uintptr(x0), uintptr(y0), uintptr(x1+1), uintptr(y1+1))
		} else {
			one, _, _ = pCreateRectRgn.Call(uintptr(x0), uintptr(y0), uintptr(x1), uintptr(y1))
		}
		if one == 0 {
			continue
		}
		if rg == 0 {
			rg = one
			continue
		}
		pCombineRgnCv.Call(rg, rg, one, 2) // RGN_OR
		pDeleteObject.Call(one)
	}
	if rg == 0 {
		return
	}
	pSetWindowRgn.Call(h, rg, 1) // Windows giữ vùng này, không xoá
	mmRgnOn.Store(true)
}

// mmRegionClear: trả cửa sổ app về nguyên vẹn (gọi lúc app đã ẩn / mở app bình thường)
func mmRegionClear(h uintptr) {
	if !mmRgnOn.Swap(false) {
		return
	}
	if h == 0 {
		h = findAppWindow()
	}
	if h != 0 {
		pSetWindowRgn.Call(h, 0, 1)
	}
}

// mmRegion: trang gửi các ô được hiện (JSON [[x,y,rộng,cao],…], điểm ảnh tính từ góc trên-trái cửa sổ app)
func mmRegion(js string) {
	if !mmBig.Load() {
		return
	}
	var rs [][]float64
	if json.Unmarshal([]byte(js), &rs) != nil || len(rs) == 0 {
		return
	}
	if h := findAppWindow(); h != 0 {
		mmRegionSet(h, rs)
	}
}

// mmRegionInit: vùng hiện tạm lúc vừa nhấn M (trang chưa kịp gửi) — khung bản đồ giữa màn hình + bản đồ tròn → không chớp cả màn hình
func mmRegionInit() {
	h := findAppWindow()
	if h == 0 {
		return
	}
	a := tabMonitor(h)
	W, H := float64(a.W()), float64(a.H())
	if W <= 0 || H <= 0 {
		return
	}
	rs := [][]float64{{W*0.15 - 2, H*0.15 - 2, W*0.7 + 4, H*0.7 + 4}} // khung bản đồ 70% màn hình, ở giữa (vmap.js)
	if g := findGameWindow(); g != 0 {
		if area, ok := windowRect(g); ok && area.W() > 0 && area.H() > 0 {
			x0, y0, D := mmRect(area, mmCfgGet())
			rs = append(rs, []float64{float64(x0-a.Left) - 2, float64(y0-a.Top) - 2, float64(D) + 4, float64(D) + 4, 1})
		}
	}
	mmRegionSet(h, rs)
}

// mmCfgSet: trang gửi cấu hình mới (JSON) → lưu + dùng ngay
func mmCfgSet(js string) {
	var c mmCfgT
	if json.Unmarshal([]byte(js), &c) != nil {
		return
	}
	c = mmCfgClamp(c)
	mmCfgMu.Lock()
	mmCfgV = c
	mmCfgMu.Unlock()
	if b, err := json.Marshal(c); err == nil {
		_ = os.MkdirAll(filepath.Dir(mmCfgFile()), 0o755)
		_ = os.WriteFile(mmCfgFile(), b, 0o644)
	}
	logf("bản đồ tròn: chỉnh vị trí %.3f,%.3f · cỡ %.3f · phóng to %.2f", c.FX, c.FY, c.FS, c.Z)
}

func mmBigOff() {
	if mmBig.Swap(false) {
		evalApp("window.__vnutMapMode&&window.__vnutMapMode(false)")
	}
}

// mmSetImage: trang gửi ảnh nền (data URL) · ow = cỡ mặt phẳng toạ độ bản đồ (px)
func mmSetImage(dataURL string, iw, ow float64) {
	i := strings.Index(dataURL, ",")
	if i < 0 {
		return
	}
	raw, err := base64.StdEncoding.DecodeString(dataURL[i+1:])
	if err != nil {
		return
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		logf("bản đồ tròn: ảnh nền lỗi: %v", err)
		return
	}
	b := img.Bounds()
	n := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(n, n.Bounds(), img, b.Min, draw.Src)
	if ow <= 0 {
		ow = 1024
	}
	mmMu.Lock()
	mmPic, mmPicK = n, float64(b.Dx())/ow
	mmMu.Unlock()
	logf("bản đồ tròn: có ảnh nền %dx%d", b.Dx(), b.Dy())
}

// ---- 10/12 (e): vị trí + hướng, làm lại sau khi điều tra độ trễ ----
// VỊ TRÍ: RCON máy chủ mình (mới nhất). Mỗi mẫu có "tuổi" → biết đúng lúc đo; vẽ theo dự đoán (vị trí + vận tốc × thời gian),
//
//	kéo mượt dần tới điểm dự đoán → chấm không còn chạy sau khủng long thật 2 giây như trước.
//
// HƯỚNG: chuột kéo bao nhiêu thì mũi tên xoay ngay bấy nhiêu. Mẫu hướng mặt của IslePilot thường CŨ vài giây, nên không đặt
//
//	thẳng mũi tên = yaw cũ (gây giật ngược, "trễ"); mà lấy yaw lúc đo + phần chuột đã kéo TỪ LÚC ĐÓ tới giờ (lịch sử chuột).
//	Chỉ chỉnh theo yaw khi khủng long đang di chuyển (lúc đó con vật quay theo camera); lần đầu thì đặt luôn.
type mmSamp struct {
	t    time.Time
	x, y float64
}

var (
	mmS1, mmS2 mmSamp // 2 mẫu vị trí gần nhất (t = lúc đo thật)
	mmS2OK     bool
	mmV        [2]float64 // vận tốc (px bản đồ / giây)
	mmDisp     [2]float64 // vị trí đang vẽ
	mmDispAt   time.Time
	mmHist     []mmSamp // lịch sử chuột: t + x = tổng đếm chuột (y bỏ)
	mmCapLast  time.Time
	mmYawPrevT time.Time
)

// mmCountsAt: tổng đếm chuột tại thời điểm t (lịch sử 20 giây) — gọi khi đang giữ mmMu
func mmCountsAt(t time.Time) int64 {
	n := len(mmHist)
	if n == 0 {
		return mmDX.Load()
	}
	for i := n - 1; i >= 0; i-- {
		if !mmHist[i].t.After(t) {
			return int64(mmHist[i].x)
		}
	}
	return int64(mmHist[0].x)
}

func mmSetPos(ok bool, x, y float64, yaw *float64, posAge, yawAge float64) {
	mmMu.Lock()
	defer mmMu.Unlock()
	now := time.Now()
	mmLastQ = now
	if now.Sub(mmLiveAt) < 3*time.Second { // 11/12 (v11): đang có vị trí thời gian thực từ máy chủ → bỏ qua vị trí cũ hơn của Trạm
		return
	}
	if !ok {
		// 11/12: 1 lần hỏi Trạm lỗi (mạng chập chờn, Trạm bận, RCON thiếu dòng…) không ẩn bản đồ ngay nữa —
		// giữ vị trí cũ, chỉ ẩn khi lỗi liên tục quá 8 giây (chết / về màn chọn thì đã có nhật ký game lo ẩn).
		if now.Sub(mmOkAt) > 8*time.Second {
			mmCurOK = false
		}
		return
	}
	mmOkAt = now
	used := mmDX.Load()
	newSamp := false
	tPos := now.Add(-time.Duration(posAge+150) * time.Millisecond) // +150 ms: đường Trạm → app
	// vị trí
	if !mmS2OK || math.Hypot(x-mmS2.x, y-mmS2.y) >= 60 { // lần đầu / dịch chuyển / hồi sinh → nhảy luôn
		mmS1, mmS2, mmS2OK = mmSamp{tPos, x, y}, mmSamp{tPos, x, y}, true
		mmSegOK = false
		mmV, mmDisp, mmDispAt = [2]float64{}, [2]float64{x, y}, now
		mmHave, mmCurOK = true, true
	} else if tPos.Sub(mmS2.t) > 400*time.Millisecond { // mẫu mới thật (không phải bản cache cũ)
		newSamp = true
		mmS1, mmS2 = mmS2, mmSamp{tPos, x, y}
		dt := mmS2.t.Sub(mmS1.t).Seconds()
		if dt > 0.3 && dt < 8 {
			v := [2]float64{(mmS2.x - mmS1.x) / dt, (mmS2.y - mmS1.y) / dt}
			mmV = [2]float64{mmV[0]*0.3 + v[0]*0.7, mmV[1]*0.3 + v[1]*0.7}
		} else {
			mmV = [2]float64{}
		}
		mmHave, mmCurOK = true, true
	}
	speed := math.Hypot(mmV[0], mmV[1]) // px bản đồ / giây (~0,09 px = 1 m)
	// hướng
	mmTheta = mmWrap(mmTheta + float64(used-mmDXUsed)*mmK)
	mmDXUsed = used
	// 10/12 (f): đo thật (ipdiag) cho thấy IslePilot chỉ cập nhật vị trí + hướng ~10 giây / lần → hướng IslePilot cũ tới 10 giây.
	// Chỉ dùng nó để ĐẶT hướng lần đầu. Sau đó chỉnh theo hướng chạy đo từ RCON (mới, 2 giây / lần), và chỉ khi camera đứng yên
	// ≥ 2,5 giây quanh lúc đo (khủng long to quay người chậm: lúc vừa xoay chuột, con vật chưa quay kịp theo camera).
	steady := func(t time.Time) bool { return abs64(mmCountsAt(t)-mmCountsAt(t.Add(-2500*time.Millisecond))) < 60 }
	apply := func(phi float64, tm time.Time, src string, age float64) {
		cAt := mmCountsAt(tm)
		thNew := mmWrap(phi + float64(used-cAt)*mmK)
		if !mmHeadOK {
			mmTheta, mmHeadOK = thNew, true
			logf("bản đồ tròn: đặt hướng %.0f° theo %s (dữ liệu cũ %.1f giây)", thNew*180/math.Pi, src, age)
		} else {
			d := mmWrap(thNew - mmTheta)
			mmTheta = mmWrap(mmTheta + d*0.5)
			if math.Abs(d) > 20*math.Pi/180 {
				logf("bản đồ tròn: chỉnh hướng %.0f° theo %s (cũ %.1f giây, %.1f m/s, tỉ lệ chuột %.5f)", d*180/math.Pi, src, age, speed/0.0877, mmK)
			}
		}
		if mmYawOK { // học tỉ lệ chuột giữa 2 lần đo ổn định
			c := cAt - mmYawDX
			if dy := mmWrap(phi - mmYawPrev); abs64(c) > 300 && math.Abs(dy) > 20*math.Pi/180 && tm.Sub(mmYawPrevT) < 30*time.Second {
				if k := dy / float64(c); k > 0.0002 && k < 0.03 && (k > mmK*0.4 && k < mmK*2.5) {
					logf("bản đồ tròn: học tỉ lệ chuột %.5f → %.5f", mmK, mmK*0.7+k*0.3)
					mmK = mmK*0.7 + k*0.3
					go func(v float64) {
						_ = os.MkdirAll(filepath.Dir(mmKFile()), 0o755)
						_ = os.WriteFile(mmKFile(), []byte(strconv.FormatFloat(v, 'g', 6, 64)), 0o644)
					}(mmK)
				}
			}
		}
		mmYawOK, mmYawPrev, mmYawDX, mmYawPrevT = true, phi, cAt, tm
	}
	// a) hướng IslePilot: đặt lần đầu; về sau chỉ khi dữ liệu còn mới (< 3 giây), đang đi và camera đứng yên
	if yaw != nil && yawAge >= 0 && yawAge < 15000 {
		tCap := now.Add(-time.Duration(yawAge+150) * time.Millisecond)
		if tCap.Sub(mmCapLast) > 300*time.Millisecond {
			mmCapLast = tCap
			if !mmHeadOK || (yawAge < 3000 && speed > 0.25 && steady(tCap)) {
				apply(*yaw, tCap, "IslePilot", yawAge/1000)
			}
		}
	}
	// b) hướng chạy đo từ 2 mẫu RCON liền nhau: đang đi thẳng (2 đoạn cùng hướng ±20°) và camera đứng yên
	if newSamp && speed > 0.25 {
		phi := math.Atan2(mmS2.y-mmS1.y, mmS2.x-mmS1.x)
		tm := mmS1.t.Add(mmS2.t.Sub(mmS1.t) / 2)
		if mmSegOK && math.Abs(mmWrap(phi-mmSegPhi)) < 20*math.Pi/180 && steady(mmS2.t) && math.Hypot(mmS2.x-mmS1.x, mmS2.y-mmS1.y) > 0.3 {
			apply(phi, tm, "hướng chạy", now.Sub(tm).Seconds())
		}
		mmSegOK, mmSegPhi = true, phi
	} else if newSamp {
		mmSegOK = false
	}
}

func mmWrap(a float64) float64 {
	for a > math.Pi {
		a -= 2 * math.Pi
	}
	for a < -math.Pi {
		a += 2 * math.Pi
	}
	return a
}

// mmCurXY: vị trí vẽ = mẫu mới nhất + vận tốc × thời gian từ lúc đo (tối đa 3 giây), kéo mượt tới đó — gọi khi đang giữ mmMu
func mmCurXY() [2]float64 {
	now := time.Now()
	el := now.Sub(mmS2.t).Seconds()
	if el > 3 {
		el = 3
	}
	if el < 0 {
		el = 0
	}
	pred := [2]float64{mmS2.x + mmV[0]*el, mmS2.y + mmV[1]*el}
	dt := now.Sub(mmDispAt).Seconds()
	mmDispAt = now
	a := math.Min(1, dt*5)
	mmDisp = [2]float64{mmDisp[0] + (pred[0]-mmDisp[0])*a, mmDisp[1] + (pred[1]-mmDisp[1])*a}
	return mmDisp
}

var mmWantAt time.Time

func mmWant(on bool) {
	if on == mmWanted && (!on || time.Since(mmWantAt) < 5*time.Second) {
		return
	}
	if on != mmWanted { // z183b: ghi nhật ký lúc bản đồ tròn bật / tắt (để soi khi người chơi báo mất bản đồ)
		mmMu.Lock()
		cal, pic := mmCalOK, mmPic != nil
		mmMu.Unlock()
		logf("bản đồ tròn: %s (hệ số=%v · ảnh nền=%v)", map[bool]string{true: "cần hiện", false: "ẩn"}[on], cal, pic)
	}
	mmWanted, mmWantAt = on, time.Now()
	evalApp("window.__vnutMM&&window.__vnutMM(" + strconv.FormatBool(on) + ")")
}

func mmLoop() {
	sig := ""
	lastImgAsk := time.Time{}
	for {
		time.Sleep(22 * time.Millisecond) // z21: ~40 khung/giây
		if mmWnd == 0 {
			continue
		}
		mmMu.Lock() // lịch sử chuột ghi liên tục (cả lúc bản đồ đang ẩn) để bù độ trễ dữ liệu ngay từ lúc mới vào
		mmHist = append(mmHist, mmSamp{t: time.Now(), x: float64(mmDX.Load())})
		if len(mmHist) > 700 { // ~23 giây
			mmHist = mmHist[len(mmHist)-600:]
		}
		mmMu.Unlock()
		if mmBig.Load() && !tabIsOn() && time.Now().UnixNano()-mmBigAt.Load() > int64(1500*time.Millisecond) {
			mmBigOff() // đã đóng bằng TAB / cách khác → trả mục cũ của app
		}
		g, inGame := gameForeground()
		want := mmOn.Load() && inGame && !tabIsOn() && !srvLocked() && srvInWorld() && !lifeDead()
		mmWant(want)
		mmMu.Lock()
		pic, havePos := mmPic, mmHave && mmCurOK && time.Since(mmOkAt) < 12*time.Second
		mmMu.Unlock()
		if want && pic == nil && time.Since(lastImgAsk) > 20*time.Second {
			lastImgAsk = time.Now()
			evalApp("window.__vnutMMImg&&window.__vnutMMImg()")
		}
		if !want || pic == nil || !havePos {
			if mmShown {
				pShowWindow.Call(mmWnd, SW_HIDE)
				mmShown = false
				sig = ""
			}
			continue
		}
		area, ok := windowRect(g)
		if !ok {
			continue
		}
		// hướng: cộng phần chuột mới kéo
		mmMu.Lock()
		dxAll := mmDX.Load()
		mmTheta = mmWrap(mmTheta + float64(dxAll-mmDXUsed)*mmK)
		mmDXUsed = dxAll
		p, th, pk := mmCurXY(), mmTheta, mmPicK
		if !mmHeadOK {
			th = math.NaN()
		}
		if mmFixed.Load() && !math.IsNaN(th) { // bản đồ đứng yên: hướng mũi tên làm tròn 3° → quay góc nhìn ít phải vẽ lại hơn
			th = math.Round(th*20) / 20
		}
		team, names := mmTeamPic(pk)
		zone := mmZonePic(pk) // z124: vùng tăng trưởng x8
		cc := mmClanRGB
		mmMu.Unlock()
		k := float64(area.Bottom-area.Top) / 1440
		cf := mmCfgGet() // 7.9.257: người chơi chỉnh vị trí / cỡ / phóng to (phím M)
		x0, y0, D := mmRect(area, cf)
		zm := cf.Z
		if !(zm > 0) {
			zm = 1
		}
		// z21: vành giờ trong mờ thật, không cần chụp nền game nữa (đỡ tốn, mượt hơn)
		ns := strconv.Itoa(int(x0)) + "," + strconv.Itoa(int(y0)) + "," + strconv.Itoa(int(D)) + "," +
			strconv.Itoa(int(p[0]*pk*4)) + "," + strconv.Itoa(int(p[1]*pk*4)) + "," + strconv.Itoa(int(th*90)) + strconv.FormatBool(math.IsNaN(th)) + "," + strconv.Itoa(int(zm*100))
		for i, t := range team {
			ns += "|" + strconv.Itoa(int(t[0]*2)) + "," + strconv.Itoa(int(t[1]*2)) + "," + strconv.Itoa(int(t[2])) + "," + names[i]
		}
		if zone != nil {
			ns += "|z" + strconv.Itoa(int(zone[0])) + "," + strconv.Itoa(int(zone[1])) + "," + strconv.Itoa(int(zone[2]))
		}
		if ns != sig || !mmShown || mmNameAnim.Load() { // z158: hộp tên đang trượt sang chỗ mới → vẽ tiếp cho tới khi đứng yên
			mmDraw(pic, x0, y0, D, p[0]*pk, p[1]*pk, th, k, team, names, zone, cc, zm)
			sig = ns
		}
		if !mmShown {
			pShowWindow.Call(mmWnd, 8) // SW_SHOWNA
			mmShown = true
		}
	}
}

// mmDraw: vẽ đĩa tròn (mmPaint) rồi đặt lên màn hình
func mmDraw(pic *image.NRGBA, x0, y0, D int32, cx, cy, th, k float64, team [][3]float64, names []string, zone []float64, cc [3]float64, zm float64) {
	t0 := time.Now() // z321: đo thời gian vẽ bản đồ tròn (gửi kèm số đo hiệu năng — biết máy nào vẽ chậm lúc đang chơi)
	defer func() {
		ms := time.Since(t0).Milliseconds()
		mmPfN.Add(1)
		if ms > 25 {
			mmPfSlow.Add(1)
		}
		for {
			o := mmPfMax.Load()
			if ms <= o || mmPfMax.CompareAndSwap(o, ms) {
				break
			}
		}
	}()
	d := newDIB(D, D)
	if d == nil {
		return
	}
	defer d.free()
	var hm []byte
	if !math.IsNaN(th) {
		deg := int(math.Round(mmWrap(th+math.Pi/2)*180/math.Pi+360)) % 360
		hm = mmHeadText(D, fmt.Sprintf("%03d°", deg))
	}
	mmPaint(d.pix, pic, int(D), cx, cy, th, k, mmBg, mmBgN, mmLetters(D), hm, team, names, zone, cc, zm)
	pt, sz, src := ulwPoint{x0, y0}, ulwSize{D, D}, ulwPoint{0, 0}
	blend := uint32(0x01FF0000)
	pUpdateLayeredWindow.Call(mmWnd, 0, uintptr(unsafe.Pointer(&pt)), uintptr(unsafe.Pointer(&sz)), d.dc,
		uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), 2)
	setPos(mmWnd, HWND_TOPMOST, x0, y0, D, D, SWP_NOACTIVATE|SWP_SHOWWINDOW)
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// ---- nền vòng la bàn: chụp cảnh game ngay dưới bản đồ (bản đồ không bị chụp), làm mờ + tối ----
var (
	mmBg   []float32
	mmBgN  int
	mmBgD  int32
	mmBgAt time.Time
	mmExcl bool
)

// mmCapture: người chơi bấm chụp màn hình (PrintScreen / Win+Shift+S) → 15 giây cho phép chụp cả bản đồ tròn
// (bình thường bản đồ "không bị chụp" để app chụp cảnh game ngay dưới làm nền vòng la bàn). Trong lúc đó giữ nguyên nền cũ.
var mmCapUntil atomic.Int64

func keyIsDown(vk uintptr) bool { r, _, _ := pAsyncKey.Call(vk); return r&0x8000 != 0 }

func mmCapture() {
	if mmWnd == 0 || !mmExcl {
		return
	}
	now := time.Now().UnixNano()
	first := now > mmCapUntil.Load()
	mmCapUntil.Store(now + int64(15*time.Second))
	if !first {
		return
	}
	onUI(func() {
		if mmWnd != 0 {
			pSetWindowDisplayAffinity.Call(mmWnd, 0) // WDA_NONE: chụp được
		}
	})
	logf("bản đồ tròn: người chơi chụp màn hình → cho chụp cả bản đồ (15 giây)")
	go func() {
		for time.Now().UnixNano() < mmCapUntil.Load() {
			time.Sleep(500 * time.Millisecond)
		}
		onUI(func() {
			if mmWnd != 0 && !mmStreaming.Load() { // đang livestream thì để bản đồ hiện trên luồng phát
				pSetWindowDisplayAffinity.Call(mmWnd, 0x11) // WDA_EXCLUDEFROMCAPTURE
			}
		})
	}()
}

func mmGrab(x0, y0, D int32) {
	if mmCapUntil.Load() > time.Now().UnixNano() { // đang cho người chơi chụp màn hình (bản đồ lúc này bị chụp) → giữ nguyên nền cũ
		return
	}
	mmBgAt, mmBgD = time.Now(), D
	if !mmExcl { // không thể loại bản đồ khỏi ảnh chụp → không chụp (tránh tự chụp chính mình), dùng nền tối
		mmBg = nil
		return
	}
	d := newDIB(D, D)
	if d == nil {
		mmBg = nil
		return
	}
	defer d.free()
	scr, _, _ := pGetDC.Call(0)
	r, _, _ := pBitBlt.Call(d.dc, 0, 0, uintptr(D), uintptr(D), scr, uintptr(x0), uintptr(y0), 0x00CC0020)
	pReleaseDC.Call(0, scr)
	pGdiFlush.Call()
	if r == 0 {
		mmBg = nil
		return
	}
	var sum int
	for i := 0; i < len(d.pix); i += 64 {
		sum += int(d.pix[i]) + int(d.pix[i+1]) + int(d.pix[i+2])
	}
	if sum == 0 { // toàn đen: game toàn màn hình độc quyền, không chụp được → nền tối
		mmBg = nil
		return
	}
	mmBg, mmBgN = mmBlur(d.pix, int(D))
}

// ---- chữ B Đ N T (vẽ bằng GDI 1 lần cho mỗi cỡ) ----
var (
	mmLtD   int32
	mmLtBuf []byte
)

func mmLetters(D int32) []byte {
	if mmLtD == D && mmLtBuf != nil {
		return mmLtBuf
	}
	mk := newDIB(D, D)
	if mk == nil {
		return nil
	}
	defer mk.free()
	fillRect(mk.dc, RECT{0, 0, D, D}, rgb(0, 0, 0))
	pSetBkMode.Call(mk.dc, 1)
	pSetTextColor.Call(mk.dc, rgb(255, 255, 255))
	sc := float64(D) / 300
	pSetTextColor.Call(mk.dc, rgb(0, 255, 0)) // kênh xanh lá = chữ B Đ N T
	f := fontFace(int32(15*sc+0.5), 700, "Segoe UI")
	of, _, _ := pSelectObject.Call(mk.dc, f)
	R := float64(D) / 2
	rr := R - 14*sc
	for _, it := range []struct {
		t string
		a float64
	}{{Tf("B", "N"), -90}, {Tf("Đ", "E"), 0}, {Tf("N", "S"), 90}, {Tf("T", "W"), 180}} {
		cx := R + rr*math.Cos(it.a*math.Pi/180)
		cy := R + rr*math.Sin(it.a*math.Pi/180)
		h := int32(12 * sc)
		tr := RECT{int32(cx) - h, int32(cy) - h, int32(cx) + h, int32(cy) + h}
		pDrawTextW.Call(mk.dc, uintptr(unsafe.Pointer(u16(it.t))), ^uintptr(0), uintptr(unsafe.Pointer(&tr)), 0x25) // giữa, 1 dòng
	}
	pSetTextColor.Call(mk.dc, rgb(255, 0, 0)) // kênh đỏ = số độ
	f2 := fontFace(int32(10*sc+0.5), 600, "Segoe UI")
	pSelectObject.Call(mk.dc, f2)
	for a := 30; a < 360; a += 30 {
		if a%90 == 0 {
			continue
		}
		an := float64(a-90) * math.Pi / 180
		cx := R + rr*math.Cos(an)
		cy := R + rr*math.Sin(an)
		h := int32(12 * sc)
		tr := RECT{int32(cx) - h - 4, int32(cy) - h, int32(cx) + h + 4, int32(cy) + h}
		pDrawTextW.Call(mk.dc, uintptr(unsafe.Pointer(u16(strconv.Itoa(a)))), ^uintptr(0), uintptr(unsafe.Pointer(&tr)), 0x25)
	}
	pSelectObject.Call(mk.dc, of)
	pGdiFlush.Call()
	buf := make([]byte, int(D)*int(D)*2)
	for i := 0; i < int(D)*int(D); i++ {
		buf[i*2] = mk.pix[i*4+1]   // G (DIB là BGRA)
		buf[i*2+1] = mk.pix[i*4+2] // R
	}
	mmLtD, mmLtBuf = D, buf
	return buf
}

// ô số hướng "045°" (cố định trên đỉnh vòng), cache theo chữ
var mmHT = map[string][]byte{}
var mmHTD int32

func mmHeadText(D int32, txt string) []byte {
	if mmHTD != D {
		mmHT, mmHTD = map[string][]byte{}, D
	}
	if b, ok := mmHT[txt]; ok {
		return b
	}
	mk := newDIB(D, D)
	if mk == nil {
		return nil
	}
	defer mk.free()
	fillRect(mk.dc, RECT{0, 0, D, D}, rgb(0, 0, 0))
	pSetBkMode.Call(mk.dc, 1)
	pSetTextColor.Call(mk.dc, rgb(255, 255, 255))
	sc := float64(D) / 300
	f := fontFace(int32(14*sc+0.5), 700, "Segoe UI")
	of, _, _ := pSelectObject.Call(mk.dc, f)
	tr := RECT{0, int32(1.5 * sc), D, int32(1.5*sc + 22*sc)}
	pDrawTextW.Call(mk.dc, uintptr(unsafe.Pointer(u16(txt))), ^uintptr(0), uintptr(unsafe.Pointer(&tr)), 0x25)
	pSelectObject.Call(mk.dc, of)
	pGdiFlush.Call()
	H := int(26*sc) + 2 // chỉ giữ phần trên cùng (ô số) cho nhẹ
	buf := make([]byte, int(D)*H)
	for i := range buf {
		buf[i] = mk.pix[i*4+1]
	}
	if len(mmHT) > 400 {
		mmHT = map[string][]byte{}
	}
	mmHT[txt] = buf
	return buf
}

// ---- 11/12 (v11): BẢN ĐỒ TRÒN THỜI GIAN THỰC ----
// Plugin trên máy chủ đọc vị trí + hướng camera của chính mình 4 lần/giây, trạm chuyển tiếp đẩy thẳng về app (cùng đường với
// popup sát thương). Trang gửi 1 lần hệ số đổi toạ độ game → px bản đồ (cmd "mmcal"). Có dữ liệu này thì bỏ qua vị trí của Trạm.
var (
	mmCal     [7]float64 // ax, bx, cx, ay, by, cy, cs
	mmCalOK   bool
	mmLiveAt  time.Time
	mmLiveN   int
	mmLiveYaw struct {
		ok  bool
		phi float64
		cnt int64
		at  time.Time
	}
)

func mmSetCal(js string) {
	var c struct{ Ax, Bx, Cx, Ay, By, Cy, Cs float64 }
	if json.Unmarshal([]byte(js), &c) != nil || c.Cs == 0 || (c.Ax == 0 && c.Bx == 0) {
		return
	}
	mmMu.Lock()
	first := !mmCalOK
	mmCal, mmCalOK = [7]float64{c.Ax, c.Bx, c.Cx, c.Ay, c.By, c.Cy, c.Cs}, true
	mmMu.Unlock()
	if first {
		logf("bản đồ tròn: có hệ số toạ độ cho dữ liệu thời gian thực")
	}
}

// mmLive: gx, gy = toạ độ trong game; camYaw = hướng camera (độ, như yaw của game); hasCam = đọc được hướng camera
func mmLive(gx, gy, camYaw float64, hasCam bool) {
	mmMu.Lock()
	defer mmMu.Unlock()
	if !mmCalOK {
		return
	}
	c := mmCal
	x, y := (c[0]*gx+c[1]*gy+c[2])/c[6], (c[3]*gx+c[4]*gy+c[5])/c[6]
	now := time.Now()
	tPos := now.Add(-180 * time.Millisecond) // plugin đo ≤ 0,25 giây trước + đường truyền
	mmLastQ, mmOkAt, mmLiveAt = now, now, now
	if mmLiveN++; mmLiveN == 1 {
		logf("bản đồ tròn: nhận vị trí thời gian thực từ máy chủ (4 lần/giây)")
	}
	if !mmS2OK || math.Hypot(x-mmS2.x, y-mmS2.y) >= 60 { // lần đầu / dịch chuyển / hồi sinh → nhảy luôn
		mmS1, mmS2, mmS2OK = mmSamp{tPos, x, y}, mmSamp{tPos, x, y}, true
		mmSegOK = false
		mmV, mmDisp, mmDispAt = [2]float64{}, [2]float64{x, y}, now
	} else if tPos.Sub(mmS2.t) > 100*time.Millisecond {
		mmS1, mmS2 = mmS2, mmSamp{tPos, x, y}
		dt := mmS2.t.Sub(mmS1.t).Seconds()
		if dt > 0.08 && dt < 3 {
			v := [2]float64{(mmS2.x - mmS1.x) / dt, (mmS2.y - mmS1.y) / dt}
			mmV = [2]float64{mmV[0]*0.5 + v[0]*0.5, mmV[1]*0.5 + v[1]*0.5}
		} else {
			mmV = [2]float64{}
		}
	}
	mmHave, mmCurOK = true, true
	// hướng: chuột kéo bao nhiêu xoay ngay bấy nhiêu; hướng camera thật của máy chủ chỉnh lại độ lệch mỗi khi chuột đứng yên
	used := mmDX.Load()
	mmTheta = mmWrap(mmTheta + float64(used-mmDXUsed)*mmK)
	mmDXUsed = used
	if !hasCam {
		return
	}
	r := camYaw * math.Pi / 180
	dx, dy := math.Cos(r), math.Sin(r)
	phi := math.Atan2(c[3]*dx+c[4]*dy, c[0]*dx+c[1]*dy) // hướng trên bản đồ (cùng quy ước với yaw IslePilot cũ)
	cAt := mmCountsAt(tPos)
	thNew := mmWrap(phi + float64(used-cAt)*mmK)
	steady := abs64(used-mmCountsAt(tPos.Add(-350*time.Millisecond))) < 30
	if !mmHeadOK {
		mmTheta, mmHeadOK = thNew, true
		logf("bản đồ tròn: đặt hướng theo camera thật trên máy chủ (%.0f°)", thNew*180/math.Pi)
	} else if steady {
		mmTheta = mmWrap(mmTheta + mmWrap(thNew-mmTheta)*0.4)
	}
	// học tỉ lệ chuột: 2 lần đo lúc chuột đứng yên, giữa 2 lần đã kéo chuột nhiều
	if steady {
		Y := &mmLiveYaw
		if Y.ok {
			cnt := cAt - Y.cnt
			if d := mmWrap(phi - Y.phi); abs64(cnt) > 400 && math.Abs(d) > 25*math.Pi/180 && math.Abs(d) < 150*math.Pi/180 && tPos.Sub(Y.at) < 20*time.Second {
				if k := d / float64(cnt); k > 0.0002 && k < 0.03 && k > mmK*0.4 && k < mmK*2.5 {
					nk := mmK*0.7 + k*0.3
					if math.Abs(nk-mmK)/mmK > 0.03 {
						logf("bản đồ tròn: học tỉ lệ chuột %.5f → %.5f (camera máy chủ)", mmK, nk)
					}
					mmK = nk
					go func(v float64) {
						_ = os.MkdirAll(filepath.Dir(mmKFile()), 0o755)
						_ = os.WriteFile(mmKFile(), []byte(strconv.FormatFloat(v, 'g', 6, 64)), 0o644)
					}(mmK)
				}
			}
		}
		Y.ok, Y.phi, Y.cnt, Y.at = true, phi, cAt, tPos
	}
}

// ---- 11/12 (v11): ĐỒNG ĐỘI trên bản đồ tròn + bản đồ trong TAB ----
// Trạm chuyển tiếp gửi vị trí các thành viên khác trong nhóm của mình (khi có thay đổi, ≤ 2 lần/giây).
type mmMate struct {
	N string  `json:"n"`
	S string  `json:"s"`
	X float64 `json:"x"` // toạ độ trong game
	Y float64 `json:"y"`
	A float64 `json:"a"` // hướng khủng long (độ)
}

var (
	mmTeam   []mmMate
	mmTeamAt time.Time
	mmTeamJS time.Time
	// z145: thành viên cùng bang (trạm chuyển tiếp v21) — chấm màu bang trên bản đồ tròn + lớp "Thành viên clan" trong tab Bản đồ
	mmClan    []mmMate
	mmClanAt  time.Time
	mmClanJS  time.Time
	mmClanTag string
	mmClanRGB = [3]float64{242, 194, 122}
)

// 8.1 (14/12, chủ server: "tên đồng đội trong clan trên minimap / bản đồ TAB thỉnh thoảng tự mất, lát sau mới hiện lại"):
// trạm chuyển tiếp chỉ gửi vị trí đồng đội / người cùng bang KHI CÓ THAY ĐỔI — mọi người đứng yên thì không gửi gì, trước đây
// app coi 12 giây không có tin là hết → xoá chấm + tên. Nay: tin nhận được trong lần nối hiện tại vẫn còn đúng chừng nào trạm
// chuyển tiếp còn nối (có dòng mới, kể cả tín hiệu giữ nối 15 giây/lần) — người rời game / rời bang thì trạm gửi danh sách mới.
func mmMateFresh(at time.Time) bool {
	if time.Since(at) <= 12*time.Second {
		return true
	}
	if !hrLive.Load() {
		return false
	}
	now := time.Now().UnixMilli()
	return now-hrLineAt.Load() < 45000 && at.UnixMilli() >= hrConnAt.Load()
}

var mmMateTickOnce sync.Once

// mmMateTick: bản đồ trong TAB (vmap.js) cũng bỏ tin cũ hơn 12 giây → còn nối trạm chuyển tiếp thì cứ 4 giây đánh dấu tin vẫn còn đúng
func mmMateTick() {
	for {
		time.Sleep(4 * time.Second)
		mmMu.Lock()
		c, t := len(mmClan) > 0 && mmMateFresh(mmClanAt), len(mmTeam) > 0 && mmMateFresh(mmTeamAt)
		mmMu.Unlock()
		if c || t {
			js := ""
			if c {
				js += "if(window.__vnutClan)window.__vnutClan.at=Date.now();"
			}
			if t {
				js += "if(window.__vnutTeam)window.__vnutTeam.at=Date.now();"
			}
			evalApp(js)
		}
	}
}

func mmSetClan(m []mmMate, tag, col string) {
	mmMateTickOnce.Do(func() { go mmMateTick() })
	mmMu.Lock()
	mmClan, mmClanAt, mmClanTag = m, time.Now(), tag
	if len(col) == 7 && col[0] == '#' {
		if v, err := strconv.ParseUint(col[1:], 16, 32); err == nil {
			mmClanRGB = [3]float64{float64(v >> 16 & 255), float64(v >> 8 & 255), float64(v & 255)}
		}
	}
	send := time.Since(mmClanJS) > 900*time.Millisecond || len(m) == 0
	if send {
		mmClanJS = time.Now()
	}
	mmMu.Unlock()
	if send { // bản đồ trong TAB (vmap.js đọc window.__vnutClan)
		if b, err := json.Marshal(m); err == nil {
			go evalApp("window.__vnutClan={at:Date.now(),tag:" + jsStr(tag) + ",col:" + jsStr(col) + ",m:" + string(b) + "}")
		}
	}
}

func mmSetTeam(m []mmMate) {
	mmMateTickOnce.Do(func() { go mmMateTick() })
	mmMu.Lock()
	mmTeam, mmTeamAt = m, time.Now()
	send := time.Since(mmTeamJS) > 900*time.Millisecond || len(m) == 0
	if send {
		mmTeamJS = time.Now()
	}
	mmMu.Unlock()
	if send { // bản đồ trong TAB (vmap.js đọc window.__vnutTeam)
		if b, err := json.Marshal(m); err == nil {
			go evalApp("window.__vnutTeam={at:Date.now(),m:" + string(b) + "}")
		}
	}
}

// mmTeamPic: vị trí đồng đội (k = 0) + thành viên cùng bang (k = 1, z145) theo px ảnh nền (đang giữ mmMu)
// z156: kèm tên (thành viên cùng bang có tên cạnh chấm; đồng đội cùng nhóm để trống như cũ)
func mmTeamPic(pk float64) ([][3]float64, []string) {
	if !mmCalOK {
		return nil, nil
	}
	c := mmCal
	out := make([][3]float64, 0, len(mmTeam)+len(mmClan))
	nm := make([]string, 0, cap(out))
	if len(mmTeam) > 0 && mmMateFresh(mmTeamAt) {
		for _, t := range mmTeam {
			x, y := (c[0]*t.X+c[1]*t.Y+c[2])/c[6], (c[3]*t.X+c[4]*t.Y+c[5])/c[6]
			out = append(out, [3]float64{x * pk, y * pk, 0})
			nm = append(nm, "")
		}
	}
	if len(mmClan) > 0 && mmMateFresh(mmClanAt) {
		for _, t := range mmClan {
			x, y := (c[0]*t.X+c[1]*t.Y+c[2])/c[6], (c[3]*t.X+c[4]*t.Y+c[5])/c[6]
			out = append(out, [3]float64{x * pk, y * pk, 1})
			nm = append(nm, strings.TrimSpace(t.N))
		}
	}
	return out, nm
}
