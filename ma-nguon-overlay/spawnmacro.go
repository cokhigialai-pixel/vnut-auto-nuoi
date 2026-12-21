package main

// Tự spawn con non (7.3.3): ghi lại các lần bấm chuột trái của người chơi trên màn hình chọn khủng long
// của game (ghi theo tỉ lệ trong khung game nên đổi độ phân giải vẫn dùng được), rồi bấm lại y như vậy.
//
//   spawn_rec  → ẩn app, đưa game lên trước, bắt đầu ghi. Người chơi tự bấm chọn loài / điểm spawn / Spawn,
//                xong bấm TAB → dừng ghi, lưu spawn_macro.json, mở lại app.
//   spawn_play → ẩn app, đưa game lên trước, bấm lại các lần đã ghi (giữ khoảng nghỉ giữa các lần bấm).

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

var (
	pClientToScreen  = user32.NewProc("ClientToScreen")
	pSetCursorPos    = user32.NewProc("SetCursorPos")
	pWindowFromPoint = user32.NewProc("WindowFromPoint")
	pGetAncestorW    = user32.NewProc("GetAncestor")
)

type spawnStep struct {
	FX float64 `json:"fx"` // vị trí theo tỉ lệ trong khung game (0..1)
	FY float64 `json:"fy"`
	Ms int     `json:"ms"`           // nghỉ bao lâu trước lần bấm này
	Wh int     `json:"wh,omitempty"` // 7.4.3: ≠ 0 → lăn chuột (120 = 1 nấc lên, -120 = 1 nấc xuống) thay vì bấm
}

type spawnMacro struct {
	W     int32       `json:"w"`
	H     int32       `json:"h"`
	Steps []spawnStep `json:"steps"`
	At    int64       `json:"at"`
}

var spawnRec struct {
	sync.Mutex
	on    bool
	game  uintptr
	last  time.Time
	steps []spawnStep
	hook  uintptr
	tid   uint32
	until time.Time
	key   string
}

// spawnFile: mỗi loài một file thao tác (7.4.1); key rỗng = file chung của bản 7.3.3
func spawnFile(key string) string {
	k := spawnKey(key)
	if k == "" {
		return filepath.Join(baseDir, "spawn_macro.json")
	}
	return filepath.Join(baseDir, "spawn_macro_"+k+".json")
}

func spawnKey(key string) string {
	var b []rune
	for _, r := range strings.ToLower(key) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' { // 7.4.4: Loài_m / Loài_f (đực / cái)
			b = append(b, r)
		}
	}
	return string(b)
}

// spawnList: số lần bấm đã ghi của từng loài (key = tên loài viết thường, bỏ dấu cách)
func spawnList() map[string]int {
	out := map[string]int{}
	ents, _ := os.ReadDir(baseDir)
	for _, e := range ents {
		n := e.Name()
		if !strings.HasPrefix(n, "spawn_macro_") || !strings.HasSuffix(n, ".json") {
			continue
		}
		k := strings.TrimSuffix(strings.TrimPrefix(n, "spawn_macro_"), ".json")
		if m, err := spawnLoad(k); err == nil {
			out[k] = len(m.Steps)
		}
	}
	return out
}

func spawnLoad(key string) (*spawnMacro, error) {
	b, err := os.ReadFile(spawnFile(key))
	if err != nil {
		return nil, err
	}
	var m spawnMacro
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	if len(m.Steps) == 0 {
		return nil, errors.New("chưa ghi thao tác spawn")
	}
	return &m, nil
}

// gameClient: khung vẽ của cửa sổ game trên màn hình (toạ độ thật).
func gameClient(g uintptr) (RECT, bool) {
	var r RECT
	if ok, _, _ := pGetClientRect.Call(g, uintptr(unsafe.Pointer(&r))); ok == 0 || r.W() <= 0 || r.H() <= 0 {
		return r, false
	}
	pt := struct{ X, Y int32 }{0, 0}
	pClientToScreen.Call(g, uintptr(unsafe.Pointer(&pt)))
	return RECT{Left: pt.X, Top: pt.Y, Right: pt.X + r.W(), Bottom: pt.Y + r.H()}, true
}

type msllHook struct {
	X, Y  int32
	Data  uint32
	Flags uint32
	Time  uint32
	Extra uintptr
}

var mouseHookCB uintptr

func mouseHookProc(code, wp, lp uintptr) uintptr {
	if int32(code) == 0 && wp == 0x020A { // WM_MOUSEWHEEL (7.4.3: ghi cả lăn chuột)
		k := *(**msllHook)(unsafe.Pointer(&lp))
		if k.Flags&1 == 0 {
			d := int(int16(k.Data >> 16))
			spawnRec.Lock()
			g := spawnRec.game
			if spawnRec.on && g != 0 && d != 0 && foreground() == g {
				if r, ok := gameClient(g); ok && k.X >= r.Left && k.X < r.Right && k.Y >= r.Top && k.Y < r.Bottom {
					fx, fy := float64(k.X-r.Left)/float64(r.W()), float64(k.Y-r.Top)/float64(r.H())
					n := len(spawnRec.steps)
					if n > 0 && spawnRec.steps[n-1].Wh != 0 && (spawnRec.steps[n-1].Wh > 0) == (d > 0) &&
						time.Since(spawnRec.last) < 700*time.Millisecond && absf(spawnRec.steps[n-1].FX-fx) < 0.03 && absf(spawnRec.steps[n-1].FY-fy) < 0.03 {
						spawnRec.steps[n-1].Wh += d // lăn liền mạch tại một chỗ → gộp thành một bước
					} else {
						ms := int(time.Since(spawnRec.last) / time.Millisecond)
						spawnRec.steps = append(spawnRec.steps, spawnStep{FX: fx, FY: fy, Ms: ms, Wh: d})
					}
					spawnRec.last = time.Now()
				}
			}
			spawnRec.Unlock()
		}
	}
	if int32(code) == 0 && wp == 0x0201 { // WM_LBUTTONDOWN
		k := *(**msllHook)(unsafe.Pointer(&lp))
		if k.Flags&1 == 0 { // bỏ qua lần bấm giả (do app bấm)
			spawnRec.Lock()
			g := spawnRec.game
			if spawnRec.on && g != 0 && foreground() == g {
				if r, ok := gameClient(g); ok && k.X >= r.Left && k.X < r.Right && k.Y >= r.Top && k.Y < r.Bottom {
					ms := int(time.Since(spawnRec.last) / time.Millisecond)
					spawnRec.steps = append(spawnRec.steps, spawnStep{
						FX: float64(k.X-r.Left) / float64(r.W()), FY: float64(k.Y-r.Top) / float64(r.H()), Ms: ms})
					spawnRec.last = time.Now()
				}
			}
			spawnRec.Unlock()
		}
	}
	r, _, _ := pCallNextHookEx.Call(0, code, wp, lp)
	return r
}

// spawnRecStart: bắt đầu ghi (tối đa 3 phút). Trả lỗi nếu không thấy game.
func spawnRecStart(key string) error {
	g := findGameWindow()
	if g == 0 {
		return errors.New("không thấy cửa sổ game The Isle (game chưa mở?)")
	}
	spawnRec.Lock()
	if spawnRec.on {
		spawnRec.Unlock()
		return nil
	}
	spawnRec.on, spawnRec.game, spawnRec.steps, spawnRec.key = true, g, nil, key
	spawnRec.last, spawnRec.until = time.Now(), time.Now().Add(3*time.Minute)
	spawnRec.Unlock()
	ready := make(chan bool, 1)
	go func() { // hook chuột trên luồng riêng (có vòng lặp tin nhắn)
		runtime.LockOSThread()
		if mouseHookCB == 0 {
			mouseHookCB = syscall.NewCallback(mouseHookProc)
		}
		h, _, err := pSetWindowsHookExW.Call(14, mouseHookCB, hInst, 0) // WH_MOUSE_LL
		if h == 0 {
			logf("spawn: không cài được hook chuột: %v", err)
			ready <- false
			return
		}
		tid, _, _ := pGetCurrentThreadId.Call()
		spawnRec.Lock()
		spawnRec.hook, spawnRec.tid = h, uint32(tid)
		spawnRec.Unlock()
		ready <- true
		var msg MSG
		for {
			r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
			if int32(r) <= 0 {
				break
			}
		}
		pUnhookHook.Call(h)
	}()
	if !<-ready {
		spawnRec.Lock()
		spawnRec.on = false
		spawnRec.Unlock()
		return errors.New("Windows không cho app ghi chuột")
	}
	for i := 0; i < 4 && tabIsOn(); i++ {
		tabToggle(false)
		if tabIsOn() {
			time.Sleep(260 * time.Millisecond)
		}
	}
	time.Sleep(250 * time.Millisecond)
	if foreground() != g {
		forceForeground(g)
	}
	spawnRec.Lock()
	spawnRec.last = time.Now()
	spawnRec.Unlock()
	logf("spawn: bắt đầu ghi thao tác (bấm TAB để dừng)")
	go func() { // 7.4.3: nhắc nếu lúc bắt đầu ghi game chưa ở màn hình chọn khủng long
		time.Sleep(500 * time.Millisecond)
		if ok, sc := spawnScreenNow(g); !ok {
			logf("spawn: bắt đầu ghi nhưng chưa thấy màn hình chọn khủng long (giống %.2f)", sc)
			if s := currentSession(); s != nil {
				s.eval("window.__vnutSpawnRecWarn&&window.__vnutSpawnRecWarn()")
			}
		}
	}()
	go func() { // quá 3 phút thì tự dừng
		for {
			time.Sleep(2 * time.Second)
			spawnRec.Lock()
			on, until := spawnRec.on, spawnRec.until
			spawnRec.Unlock()
			if !on {
				return
			}
			if time.Now().After(until) {
				spawnRecStop()
				return
			}
		}
	}()
	return nil
}

// spawnRecStop: dừng ghi và lưu. Trả số lần bấm đã ghi (-1 nếu không đang ghi).
func spawnRecStop() int {
	spawnRec.Lock()
	if !spawnRec.on {
		spawnRec.Unlock()
		return -1
	}
	spawnRec.on = false
	steps, g, tid, key := spawnRec.steps, spawnRec.game, spawnRec.tid, spawnRec.key
	spawnRec.hook, spawnRec.tid = 0, 0
	spawnRec.Unlock()
	if tid != 0 {
		pPostThreadMsg.Call(uintptr(tid), 0x0012, 0, 0) // WM_QUIT → gỡ hook
	}
	if len(steps) > 0 {
		steps[0].Ms = 1200 // lần bấm đầu: chờ game sẵn sàng
	}
	m := spawnMacro{Steps: steps, At: time.Now().Unix()}
	if r, ok := gameClient(g); ok {
		m.W, m.H = r.W(), r.H()
	}
	if len(steps) > 0 {
		if b, err := json.Marshal(m); err == nil {
			_ = os.WriteFile(spawnFile(key), b, 0o644)
		}
	}
	logf("spawn: dừng ghi (%s) — %d lần bấm", key, len(steps))
	if s := currentSession(); s != nil {
		s.eval("window.__vnutSpawnRec&&window.__vnutSpawnRec(" + itoa(len(steps)) + ",''," + jsStr(key) + ")")
	}
	return len(steps)
}

func spawnRecording() bool { spawnRec.Lock(); defer spawnRec.Unlock(); return spawnRec.on }

type mouseInput struct {
	Type  uint32
	_     uint32
	DX    int32
	DY    int32
	Data  uint32
	Flags uint32
	Time  uint32
	_     uint32
	Extra uintptr
}

func mouseClick() bool {
	in := [2]mouseInput{{Type: 0, Flags: 0x0002}, {Type: 0, Flags: 0x0004}} // LEFTDOWN, LEFTUP
	n, _, _ := pSendInput.Call(1, uintptr(unsafe.Pointer(&in[0])), unsafe.Sizeof(in[0]))
	time.Sleep(60 * time.Millisecond)
	n2, _, _ := pSendInput.Call(1, uintptr(unsafe.Pointer(&in[1])), unsafe.Sizeof(in[1]))
	return n == 1 && n2 == 1
}

var spawnPlayMu sync.Mutex

var spawnPlaying, spawnCancel atomic.Bool

func absf(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

// pointOnGame: cửa sổ nằm trên cùng tại điểm (x,y) có phải cửa sổ game không
func pointOnGame(x, y int32, g uintptr) bool {
	w, _, _ := pWindowFromPoint.Call(uintptr(uint32(x)) | uintptr(uint32(y))<<32)
	if w == 0 {
		return false
	}
	root, _, _ := pGetAncestorW.Call(w, 2) // GA_ROOT
	if root == 0 {
		root = w
	}
	if root == g {
		return true
	}
	return !isOwnWindow(root) && isGameProcess(windowPID(root))
}

// mouseWheel: lăn chuột d (120 = 1 nấc) — gửi từng nấc một để game nhận đủ
func mouseWheel(d int) bool {
	for d != 0 {
		step := d
		if step > 120 {
			step = 120
		} else if step < -120 {
			step = -120
		}
		in := mouseInput{Type: 0, Flags: 0x0800, Data: uint32(int32(step))} // MOUSEEVENTF_WHEEL
		if n, _, _ := pSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in)); n != 1 {
			return false
		}
		d -= step
		time.Sleep(55 * time.Millisecond)
	}
	return true
}

// spawnPlay: bấm lại các lần đã ghi trên game.
func spawnPlay(key string) error {
	spawnPlayMu.Lock()
	defer spawnPlayMu.Unlock()
	m, err := spawnLoad(key)
	if err != nil {
		return errors.New("chưa ghi thao tác spawn cho loài " + key + " — bấm GHI THAO TÁC trước")
	}
	g := findGameWindow()
	if g == 0 {
		return errors.New("không thấy cửa sổ game The Isle")
	}
	if gameElevatedOverUs(g) {
		return errors.New("game đang chạy bằng quyền Administrator nên Windows chặn app bấm chuột")
	}
	keyHoldMu.Lock()
	defer keyHoldMu.Unlock()
	for i := 0; i < 4 && tabIsOn(); i++ {
		tabToggle(false)
		if tabIsOn() {
			time.Sleep(260 * time.Millisecond)
		}
	}
	time.Sleep(300 * time.Millisecond)
	if foreground() != g {
		forceForeground(g)
		time.Sleep(400 * time.Millisecond)
	}
	// 7.4.2: chỉ bấm khi đang ở màn hình chọn khủng long của game (Herbivore / Carnivore / ...)
	if ok, sc := spawnScreenNow(g); !ok {
		logf("spawn: không thấy màn hình chọn khủng long (giống %.2f) → không bấm chuột", sc)
		return errors.New("không thấy màn hình chọn khủng long trong game (Herbivore / Carnivore...) — app không bấm chuột")
	}
	logf("spawn: bắt đầu bấm lại %d thao tác (%s)", len(m.Steps), key)
	spawnPlaying.Store(true)
	spawnCancel.Store(false)
	defer spawnPlaying.Store(false)
	for i, st := range m.Steps {
		ms, lo := st.Ms, 350
		if st.Wh != 0 {
			lo = 150
		}
		if ms < lo {
			ms = lo
		}
		if ms > 8000 {
			ms = 8000
		}
		time.Sleep(time.Duration(ms) * time.Millisecond)
		// 7.4.3: người chơi bấm TAB / app hiện lên giữa chừng → dừng ngay (trước đây lần bấm rơi vào app)
		if spawnCancel.Load() || tabIsOn() {
			logf("spawn: dừng giữa chừng ở thao tác %d/%d (bấm TAB / app hiện lên)", i+1, len(m.Steps))
			return errors.New("đã dừng tự spawn giữa chừng vì app được mở lên (TAB) — không bấm tiếp")
		}
		if foreground() != g {
			forceForeground(g)
			time.Sleep(250 * time.Millisecond)
			if foreground() != g {
				return errors.New("Windows không cho đưa cửa sổ game lên trước")
			}
		}
		r, ok := gameClient(g)
		if !ok {
			return errors.New("không đọc được khung cửa sổ game")
		}
		x := r.Left + int32(st.FX*float64(r.W())+0.5)
		y := r.Top + int32(st.FY*float64(r.H())+0.5)
		// 7.4.3: điểm sắp bấm phải là cửa sổ game, không phải app VNUT hay cửa sổ khác đang che
		if !pointOnGame(x, y, g) {
			logf("spawn: điểm (%d,%d) đang bị cửa sổ khác che → dừng", x, y)
			return errors.New("có cửa sổ khác (app VNUT / Discord...) che game ở chỗ cần bấm — dừng, không bấm")
		}
		pSetCursorPos.Call(uintptr(x), uintptr(y))
		time.Sleep(90 * time.Millisecond)
		if st.Wh != 0 {
			if !mouseWheel(st.Wh) {
				return errors.New("Windows chặn lệnh lăn chuột (SendInput bị từ chối)")
			}
			logf("spawn: lăn %+d nấc %d/%d tại (%d,%d)", st.Wh/120, i+1, len(m.Steps), x, y)
			continue
		}
		if !mouseClick() {
			return errors.New("Windows chặn lệnh bấm chuột (SendInput bị từ chối)")
		}
		logf("spawn: bấm %d/%d tại (%d,%d)", i+1, len(m.Steps), x, y)
	}
	return nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	if neg {
		b = append([]byte{'-'}, b...)
	}
	return string(b)
}
