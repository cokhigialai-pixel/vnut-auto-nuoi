package main

// z87: PHÒNG THỬ "TỰ VÀO SERVER KHÔNG DÙNG CHUỘT / BÀN PHÍM".
//
// Cách làm chính: Unreal Engine có sẵn phần "trợ năng" (cho trình đọc màn hình của người khiếm thị). Bật nó bằng một dòng trong
// tệp cài đặt của game (Engine.ini: Accessibility.Enable=1) thì Windows cho app hỏi game "trên màn hình đang có những nút gì" và
// bảo game TỰ bấm nút của chính nó (Windows UI Automation). Không di chuột, không gõ phím, không sửa tệp game, không cài mod,
// không đụng vào bộ nhớ game.
// Cách dự phòng: gửi thẳng tin nhắn "bấm tại điểm x,y" vào cửa sổ game (PostMessage) — con trỏ thật không nhúc nhích.
//
// Chạy theo kịch bản để thử từ xa: thả tệp uia-plan.txt vào thư mục app → overlay gọi chính nó với tham số --uia (tiến trình phụ:
// lỡ có lỗi cũng không kéo overlay tắt theo) → kết quả ghi vào uia-log.txt + các tệp uia-<tên>.txt (cây giao diện) trong thư mục app.
// Tệp uia-on.txt / uia-off.txt: bật / gỡ dòng trợ năng trong Engine.ini của game.
// Người chơi bình thường không bao giờ gặp: không có các tệp trên thì phần này không làm gì cả.

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

var (
	uiaOleaut          = syscall.NewLazyDLL("oleaut32.dll")
	pUiaSysAllocString = uiaOleaut.NewProc("SysAllocString")
	pUiaSysFreeString  = uiaOleaut.NewProc("SysFreeString")
	pUiaSysStringLen   = uiaOleaut.NewProc("SysStringLen")
	pUiaVariantClear   = uiaOleaut.NewProc("VariantClear")
	pUiaScreenToClient = user32.NewProc("ScreenToClient")
	pUiaGetFileAttrs   = kernel32.NewProc("GetFileAttributesW")
	pUiaSetFileAttrs   = kernel32.NewProc("SetFileAttributesW")
	uiaClsid           = mkGUID("ff48dba4-60ef-4201-aa87-54103eef594e") // CUIAutomation
	uiaIID             = mkGUID("30cbe57d-d9d0-452a-ab13-7ac5ac4825ee") // IUIAutomation
	uiaIIDInvoke       = mkGUID("fb377fbe-8ea6-46d5-9c73-6499642d3059")
	uiaIIDValue        = mkGUID("a94cd8b1-0844-4cd6-9d2d-640537ab39e9")
	uiaIIDSelItem      = mkGUID("a8efa66a-0fda-421a-9194-38021f3578ea")
	uiaIIDToggle       = mkGUID("94cf8058-9b8d-4ab9-8bfd-4cd0a33c8c70")
	uiaIIDExpand       = mkGUID("619be086-1f4e-4ee4-bafa-210128738730")
	uiaIIDLegacy       = mkGUID("828055ad-355b-4435-86d5-3b51c14a9b1b")
	uiaIIDScrollItem   = mkGUID("b488300f-d015-4f19-9c29-bb595e3645ef")
)

/* ================= PHẦN CHẠY TRONG OVERLAY ================= */

func uiaIniPath() string {
	return filepath.Join(os.Getenv("LOCALAPPDATA"), "TheIsle", "Saved", "Config", "WindowsClient", "Engine.ini")
}

// uiaCvar: bật (on) / gỡ (off) dòng Accessibility.Enable=1 trong Engine.ini của game. Chỉ thêm / bớt đúng dòng đó,
// giữ nguyên mọi thứ khác + thuộc tính chỉ-đọc của tệp. Sao lưu bản gốc một lần vào thư mục app (Engine.ini.goc).
func uiaCvar(on bool) (changed bool, err error) {
	p := uiaIniPath()
	src, err := os.ReadFile(p)
	if err != nil {
		if !os.IsNotExist(err) {
			return false, err
		}
		if !on {
			return false, nil
		}
		if _, e := os.Stat(filepath.Dir(filepath.Dir(p))); e != nil {
			return false, errors.New("chưa thấy thư mục cài đặt của game (game chưa chạy lần nào trên máy này?)")
		}
		if e := os.MkdirAll(filepath.Dir(p), 0o755); e != nil {
			return false, e
		}
		src = nil
	}
	out := src
	for _, sec := range []string{"ConsoleVariables", "SystemSettings"} {
		var c bool
		if on {
			out, c = iniEnsure(out, sec, "Accessibility.Enable", "1")
		} else {
			out, c = iniDrop(out, sec, "Accessibility.Enable")
		}
		changed = changed || c
	}
	if !changed {
		return false, nil
	}
	if bak := filepath.Join(baseDir, "Engine.ini.goc"); len(src) > 0 && baseDir != "" {
		if _, e := os.Stat(bak); e != nil {
			_ = os.WriteFile(bak, src, 0o644)
		}
	}
	attr, _, _ := pUiaGetFileAttrs.Call(uintptr(unsafe.Pointer(u16(p))))
	ro := uint32(attr) != 0xFFFFFFFF && attr&1 != 0
	if ro {
		pUiaSetFileAttrs.Call(uintptr(unsafe.Pointer(u16(p))), attr&^1)
	}
	werr := os.WriteFile(p, out, 0o644)
	if ro {
		pUiaSetFileAttrs.Call(uintptr(unsafe.Pointer(u16(p))), attr)
	}
	if werr != nil {
		return false, werr
	}
	return true, nil
}

// uiaWatch (overlay): 2 giây xem một lần có tệp điều khiển phòng thử không (chỉ hỏi tệp có tồn tại không → không tốn gì).
func uiaWatch() {
	plan := filepath.Join(baseDir, "uia-plan.txt")
	onF, offF := filepath.Join(baseDir, "uia-on.txt"), filepath.Join(baseDir, "uia-off.txt")
	waiting := false
	for {
		time.Sleep(2 * time.Second)
		if _, err := os.Stat(onF); err == nil {
			_ = os.Remove(onF)
			ch, err := uiaCvar(true)
			logf("uia: bật trợ năng trong Engine.ini của game → đổi=%v lỗi=%v (có hiệu lực từ lần mở game kế tiếp)", ch, err)
		}
		if _, err := os.Stat(offF); err == nil {
			_ = os.Remove(offF)
			ch, err := uiaCvar(false)
			logf("uia: gỡ trợ năng khỏi Engine.ini của game → đổi=%v lỗi=%v", ch, err)
		}
		if _, err := os.Stat(plan); err != nil {
			waiting = false
			continue
		}
		g := ajGameWindow()
		if g == 0 {
			if !waiting {
				logf("uia: có kịch bản nhưng game chưa mở → chờ cửa sổ game")
				waiting = true
			}
			continue
		}
		waiting = false
		run := filepath.Join(baseDir, "uia-plan.run.txt")
		_ = os.Remove(run)
		if err := os.Rename(plan, run); err != nil {
			logf("uia: không nhận được kịch bản: %v", err)
			continue
		}
		uiaSpawn(g, run)
	}
}

func uiaSpawn(g uintptr, plan string) {
	self, err := os.Executable()
	if err != nil {
		logf("uia: %v", err)
		return
	}
	cmd := exec.Command(self, "--uia", strconv.FormatUint(uint64(g), 10), plan, baseDir)
	cmd.Dir = filepath.Dir(self)
	t0 := time.Now()
	if err := cmd.Start(); err != nil {
		logf("uia: không chạy được tiến trình phụ: %v", err)
		return
	}
	logf("uia: chạy kịch bản (tiến trình phụ %d · cửa sổ game %#x)", cmd.Process.Pid, g)
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		logf("uia: kịch bản kết thúc sau %.0f giây · %v", time.Since(t0).Seconds(), err)
	case <-time.After(20 * time.Minute):
		_ = cmd.Process.Kill()
		logf("uia: kịch bản chạy quá 20 phút → tắt tiến trình phụ")
	}
}

/* ================= PHẦN CHẠY TRONG TIẾN TRÌNH PHỤ (--uia) ================= */

var (
	uiaAuto    uintptr // IUIAutomation
	uiaGame    uintptr // cửa sổ game
	uiaRoot    uintptr // phần tử gốc của cửa sổ game (giữ suốt kịch bản: mỗi lần hỏi lại gốc là một lần Windows gõ cửa game)
	uiaOutDir  string
	uiaLogFile *os.File
	uiaLogMu   sync.Mutex
	uiaCalls   atomic.Int64
	uiaErrs    atomic.Int64
	uiaWorkers = 4 // game chỉ trả lời mỗi khung hình một câu hỏi nên nhiều luồng cũng không nhanh hơn
	uiaQ       chan uiaTask
	uiaQOnce   sync.Once
	uiaLogPos  int64
	uiaT0      = time.Now()
)

func uiaLog(format string, a ...any) {
	uiaLogMu.Lock()
	defer uiaLogMu.Unlock()
	if uiaLogFile == nil {
		return
	}
	now := time.Now()
	fmt.Fprintf(uiaLogFile, "%s +%6.1fs  %s\r\n", now.Format("15:04:05.000"), now.Sub(uiaT0).Seconds(), fmt.Sprintf(format, a...))
}

// uiaCall: gọi một hàm COM của UI Automation (đếm số lần gọi + số lần lỗi).
func uiaCall(obj uintptr, idx int, args ...uintptr) uintptr {
	uiaCalls.Add(1)
	hr := comCall(obj, idx, args...)
	if int32(hr) < 0 {
		uiaErrs.Add(1)
	}
	return hr
}

func uiaBstr(p uintptr) string {
	if p == 0 {
		return ""
	}
	n, _, _ := pUiaSysStringLen.Call(p)
	if n == 0 {
		return ""
	}
	if n > 2000 {
		n = 2000
	}
	u := make([]uint16, n)
	copy(u, unsafe.Slice((*uint16)(ptrAt(p)), int(n)))
	return string(utf16.Decode(u))
}

func uiaStr(el uintptr, idx int) string {
	var b uintptr
	if int32(uiaCall(el, idx, uintptr(unsafe.Pointer(&b)))) < 0 || b == 0 {
		return ""
	}
	s := uiaBstr(b)
	pUiaSysFreeString.Call(b)
	return s
}

func uiaInt(el uintptr, idx int) (int32, bool) {
	var v int32
	ok := int32(uiaCall(el, idx, uintptr(unsafe.Pointer(&v)))) >= 0
	return v, ok
}

// VARIANT trên Windows 64-bit = 24 byte: kiểu (2) + dự trữ (6) + giá trị (16).
type uiaVariant struct {
	VT   uint16
	_    [6]byte
	Val  uint64
	Val2 uint64
}

func uiaBoolProp(el uintptr, id int) bool {
	var v uiaVariant
	if int32(uiaCall(el, 10, uintptr(id), uintptr(unsafe.Pointer(&v)))) < 0 {
		return false
	}
	ok := v.VT == 11 && int16(v.Val) != 0 // VT_BOOL
	pUiaVariantClear.Call(uintptr(unsafe.Pointer(&v)))
	return ok
}

func uiaStrProp(el uintptr, id int) string {
	var v uiaVariant
	if int32(uiaCall(el, 10, uintptr(id), uintptr(unsafe.Pointer(&v)))) < 0 {
		return ""
	}
	s := ""
	if v.VT == 8 { // VT_BSTR
		s = uiaBstr(uintptr(v.Val))
	}
	pUiaVariantClear.Call(uintptr(unsafe.Pointer(&v)))
	return s
}

var uiaPatProps = []struct {
	id int
	ch string
}{
	{30031, "I"}, // bấm (Invoke)
	{30043, "V"}, // gõ chữ (Value)
	{30036, "S"}, // chọn (SelectionItem)
	{30041, "T"}, // bật / tắt (Toggle)
	{30028, "E"}, // mở / đóng (ExpandCollapse)
	{30090, "L"}, // kiểu cũ (LegacyIAccessible)
	{30035, "C"}, // cuộn tới (ScrollItem)
}

// Mức đọc một phần tử. Game chỉ trả lời Windows mỗi khung hình MỘT câu hỏi → càng ít câu hỏi càng nhanh.
const (
	uiaLean = 0 // gọn: loại + chữ + khung (3 câu hỏi) — "làm được gì" suy từ loại; dùng để tìm + bấm
	uiaMid  = 1 // vừa: + đang bật / đang ẩn + hỏi thật "làm được gì" cho phần tử không phải chữ / hình
	uiaFull = 2 // đủ: + mã, lớp, gợi ý, giá trị (để in cây khi dò giao diện)
)

// uiaLeaf: loại điều khiển mà Unreal không bao giờ cho có phần tử con → khỏi hỏi "con đầu tiên".
func uiaLeaf(ct int) bool {
	switch ct {
	case 50000, 50002, 50004, 50005, 50006, 50015, 50020: // nút, ô đánh dấu, ô gõ, liên kết, hình, thanh trượt, chữ
		return true // (ô chọn KHÔNG nằm ở đây: khi mở ra, danh sách lựa chọn là phần tử con của nó)
	}
	return false
}

// uiaReadNode: đọc thuộc tính của một phần tử theo mức đọc.
func uiaReadNode(n *uiNode, mode int) {
	el := n.el
	ct, ok := uiaInt(el, 21) // get_CurrentControlType
	if !ok {
		return
	}
	n.CT = int(ct)
	n.Name = uiaStr(el, 23) // get_CurrentName
	var r RECT
	if int32(uiaCall(el, 43, uintptr(unsafe.Pointer(&r)))) >= 0 { // get_CurrentBoundingRectangle
		n.L, n.T, n.R, n.B = r.Left, r.Top, r.Right, r.Bottom
	}
	n.Enabled, n.Read = true, true
	if mode == uiaLean {
		n.Pats = uiPatsByCT(n.CT)
		return
	}
	en, _ := uiaInt(el, 28) // get_CurrentIsEnabled
	n.Enabled = en != 0
	off, _ := uiaInt(el, 38) // get_CurrentIsOffscreen (game báo: phần tử đang ẩn)
	n.Off = off != 0
	if mode == uiaFull || (n.CT != 50020 && n.CT != 50006) { // chữ / hình: bỏ qua phần "làm được gì" cho nhanh (in cây thì vẫn hỏi)
		for _, p := range uiaPatProps {
			if uiaBoolProp(el, p.id) {
				n.Pats += p.ch
			}
		}
	}
	if mode == uiaFull {
		n.AID = uiaStr(el, 29)   // get_CurrentAutomationId
		n.Class = uiaStr(el, 30) // get_CurrentClassName
		n.Help = uiaStr(el, 31)  // get_CurrentHelpText
		if strings.Contains(n.Pats, "V") {
			n.Value = uiaStrProp(el, 30045) // ValueValue
		}
	}
}

type uiaTree struct {
	n    uiNode
	kids []*uiaTree
}

type uiaTask struct {
	t    *uiaTree
	mode int
	wg   *sync.WaitGroup
	cnt  *atomic.Int32
	max  int32
	dl   time.Time
}

// Game chỉ trả lời Windows mỗi khung hình một đợt → hỏi tuần tự rất chậm (mỗi câu hỏi ≈ 1 khung hình).
// Nhiều luồng cùng hỏi thì mỗi khung hình game trả lời được nhiều câu → đọc cả cây nhanh gấp nhiều lần.
func uiaPool() {
	uiaQOnce.Do(func() {
		uiaQ = make(chan uiaTask, 40000)
		// z87d: một bộ duyệt cây dùng chung, tạo sẵn trên luồng chính (bản trước mỗi luồng tự xin một bộ ngay lúc khởi động →
		// xin cùng lúc thì vài luồng bị từ chối → các phần tử rơi vào luồng đó không đọc được).
		var shared uintptr
		for try := 0; try < 20 && shared == 0; try++ {
			if int32(comCall(uiaAuto, 16, uintptr(unsafe.Pointer(&shared)))) < 0 || shared == 0 { // get_RawViewWalker
				shared = 0
				time.Sleep(50 * time.Millisecond)
			}
		}
		if shared == 0 {
			uiaLog("không lấy được bộ duyệt cây của Windows")
		}
		for i := 0; i < uiaWorkers; i++ {
			go func() {
				runtime.LockOSThread()
				pCoInitializeEx.Call(0, 0) // COINIT_MULTITHREADED
				for k := range uiaQ {
					uiaDo(k, shared)
				}
			}()
		}
	})
}

func uiaDo(k uiaTask, walker uintptr) {
	defer k.wg.Done()
	t := k.t
	if walker == 0 || time.Now().After(k.dl) {
		return
	}
	uiaReadNode(&t.n, k.mode)
	if k.mode != uiaFull && (t.n.Off || (t.n.Read && uiaLeaf(t.n.CT))) {
		return // phần đang ẩn / loại không bao giờ có con: khi chỉ cần chọn + bấm thì không hỏi sâu vào trong
	}
	var ch uintptr
	if int32(uiaCall(walker, 4, t.n.el, uintptr(unsafe.Pointer(&ch)))) < 0 { // GetFirstChildElement
		return
	}
	for ch != 0 {
		if k.cnt.Add(1) > k.max || time.Now().After(k.dl) {
			comCall(ch, 2)
			return
		}
		c := &uiaTree{}
		c.n.el = ch
		t.kids = append(t.kids, c)
		k.wg.Add(1)
		uiaQ <- uiaTask{t: c, mode: k.mode, wg: k.wg, cnt: k.cnt, max: k.max, dl: k.dl}
		var nx uintptr
		if int32(uiaCall(walker, 6, ch, uintptr(unsafe.Pointer(&nx)))) < 0 { // GetNextSiblingElement
			return
		}
		ch = nx
	}
}

func uiaFlatten(root *uiaTree) []uiNode {
	var out []uiNode
	var rec func(t *uiaTree, depth, parent int)
	rec = func(t *uiaTree, depth, parent int) {
		t.n.Idx, t.n.Depth, t.n.Parent = len(out), depth, parent
		out = append(out, t.n)
		me := t.n.Idx
		if depth > 200 {
			return
		}
		for _, c := range t.kids {
			rec(c, depth+1, me)
		}
	}
	rec(root, 0, -1)
	return out
}

var (
	uiaWinClass = "UnrealWindow" // lớp cửa sổ đích (Unreal Engine đặt tên lớp cửa sổ game là UnrealWindow)
	uiaAnyProc  bool             // true = cửa sổ của chương trình nào cũng được (lệnh usewin, chỉ để thử phần đọc cây)
)

// uiaUEWindow: cửa sổ chính của game (đang hiện, lớn nhất) — bỏ qua khung logo lúc mới bật.
func uiaUEWindow() uintptr {
	var best uintptr
	var bestArea int32
	enumWindows(func(h uintptr) bool {
		if !isVisible(h) || className(h) != uiaWinClass || (!uiaAnyProc && !isGameProcess(windowPID(h))) {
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

var uiaPin uintptr // lệnh usehwnd / usepopup: nhắm cứng vào một cửa sổ (0 = tự tìm cửa sổ chính)

// uiaHwnd: cửa sổ chính của game hiện tại (game đổi cửa sổ thì tìm lại). 0 = game chưa có cửa sổ chính.
func uiaHwnd() uintptr {
	if uiaPin != 0 {
		if r, _, _ := pIsWindow.Call(uiaPin); r != 0 {
			if uiaGame != uiaPin {
				uiaLog("cửa sổ đích: %#x → %#x (nhắm cứng)", uiaGame, uiaPin)
				uiaGame = uiaPin
				uiaDropRoot()
			}
			return uiaPin
		}
		uiaLog("cửa sổ nhắm cứng %#x đã đóng → quay về cửa sổ chính", uiaPin)
		uiaPin = 0
	}
	if r, _, _ := pIsWindow.Call(uiaGame); r != 0 && uiaGame != 0 && className(uiaGame) == uiaWinClass {
		return uiaGame
	}
	g := uiaUEWindow()
	if g != uiaGame {
		uiaLog("cửa sổ đích: %#x → %#x", uiaGame, g)
		uiaGame = g
		uiaDropRoot()
	}
	return g
}

func uiaDropRoot() {
	if uiaRoot != 0 {
		comCall(uiaRoot, 2)
		uiaRoot = 0
	}
}

// uiaGetRoot: phần tử gốc của cửa sổ game. Không hỏi khi cửa sổ đang ẩn / đang đóng.
func uiaGetRoot() (uintptr, error) {
	g := uiaHwnd()
	if g == 0 {
		return 0, errors.New("không thấy cửa sổ game")
	}
	if uiaRoot != 0 {
		return uiaRoot, nil
	}
	if !isVisible(g) {
		return 0, errors.New("cửa sổ game đang ẩn")
	}
	var root uintptr
	hr := uiaCall(uiaAuto, 6, g, uintptr(unsafe.Pointer(&root))) // ElementFromHandle
	if int32(hr) < 0 || root == 0 {
		return 0, fmt.Errorf("Windows không lấy được phần tử gốc của game (0x%08X)", uint32(hr))
	}
	uiaRoot = root
	return root, nil
}

// uiaSnap: chụp cả cây giao diện của game tại thời điểm này. Nhớ gọi uiaFree sau khi dùng.
func uiaSnap(mode int, maxN int, budget time.Duration) ([]uiNode, error) {
	uiaPool()
	root, err := uiaGetRoot()
	if err != nil {
		return nil, err
	}
	comCall(root, 1) // AddRef: cây giữ một tham chiếu, uiaFree sẽ trả
	t := &uiaTree{}
	t.n.el = root
	var wg sync.WaitGroup
	var cnt atomic.Int32
	cnt.Store(1)
	wg.Add(1)
	uiaQ <- uiaTask{t: t, mode: mode, wg: &wg, cnt: &cnt, max: int32(maxN), dl: time.Now().Add(budget)}
	wg.Wait()
	nodes := uiaFlatten(t)
	if len(nodes) > 0 && !nodes[0].Read { // gốc không còn dùng được (game đổi màn hình / đóng) → lần sau hỏi lại gốc
		uiaFree(nodes)
		uiaDropRoot()
		return nil, errors.New("phần tử gốc của game không trả lời")
	}
	// Game chỉ dựng cây trợ năng sau khi có người hỏi lần đầu (mất vài khung hình) → lần hỏi đầu tiên có thể chỉ thấy mỗi cửa sổ.
	if len(nodes) <= 1 && uiaEmptyTry < 8 {
		uiaEmptyTry++
		uiaFree(nodes)
		time.Sleep(500 * time.Millisecond)
		return uiaSnap(mode, maxN, budget)
	}
	uiaEmptyTry = 0
	return nodes, nil
}

var uiaEmptyTry int

func uiaFree(nodes []uiNode) {
	for i := range nodes {
		if nodes[i].el != 0 {
			comCall(nodes[i].el, 2)
			nodes[i].el = 0
		}
	}
}

func uiaWinRect() (RECT, bool) {
	g := uiaHwnd()
	if g == 0 {
		return RECT{}, false
	}
	return gameClient(g)
}

var uiaFindMode = uiaLean // mức đọc khi tìm phần tử để bấm (lệnh "mode gon|vua|du" đổi được)

// uiaFind: chụp cây rồi chọn một phần tử theo bộ chọn. Trả về cây (để còn bấm) + chỉ số phần tử (-1 = không có).
func uiaFind(selText string) ([]uiNode, int, int, error) {
	sel, err := uiParseSel(selText)
	if err != nil {
		return nil, -1, 0, err
	}
	nodes, err := uiaSnap(uiaFindMode, 8000, 60*time.Second)
	if err != nil {
		return nil, -1, 0, err
	}
	w, _ := uiaWinRect()
	m := uiMatch(nodes, sel, w.Left, w.Top, w.Right, w.Bottom)
	return nodes, uiPick(nodes, sel, m), len(m), nil
}

func uiaPattern(el uintptr, patID int, iid *guid) uintptr {
	var p uintptr
	if int32(uiaCall(el, 14, uintptr(patID), uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&p)))) < 0 { // GetCurrentPatternAs
		return 0
	}
	return p
}

func uiaHr(hr uintptr, what string) error {
	if int32(hr) < 0 {
		return fmt.Errorf("%s: game trả lỗi 0x%08X", what, uint32(hr))
	}
	return nil
}

// uiaAct: bảo game tự làm một việc trên phần tử (không chuột, không phím).
func uiaAct(n *uiNode, op, text string) error {
	el := n.el
	one := func(patID int, iid *guid, idx int, what string, args ...uintptr) error {
		p := uiaPattern(el, patID, iid)
		if p == 0 {
			return fmt.Errorf("phần tử này không cho %s", what)
		}
		defer comCall(p, 2)
		return uiaHr(uiaCall(p, idx, args...), what)
	}
	switch op {
	case "invoke":
		return one(10000, &uiaIIDInvoke, 3, "bấm (Invoke)")
	case "select":
		return one(10010, &uiaIIDSelItem, 3, "chọn (Select)")
	case "toggle":
		return one(10015, &uiaIIDToggle, 3, "bật/tắt (Toggle)")
	case "expand":
		return one(10005, &uiaIIDExpand, 3, "mở (Expand)")
	case "collapse":
		return one(10005, &uiaIIDExpand, 4, "đóng (Collapse)")
	case "default":
		return one(10018, &uiaIIDLegacy, 4, "bấm kiểu cũ (DoDefaultAction)")
	case "lselect":
		return one(10018, &uiaIIDLegacy, 3, "chọn kiểu cũ (Select)", 3) // SELFLAG_TAKEFOCUS | TAKESELECTION
	case "scrollinto":
		return one(10017, &uiaIIDScrollItem, 3, "cuộn tới (ScrollIntoView)")
	case "setvalue":
		b, _, _ := pUiaSysAllocString.Call(uintptr(unsafe.Pointer(u16(text))))
		if b == 0 {
			return errors.New("hết bộ nhớ")
		}
		defer pUiaSysFreeString.Call(b)
		return one(10002, &uiaIIDValue, 3, "gõ chữ (SetValue)", b)
	case "lsetvalue":
		return one(10018, &uiaIIDLegacy, 5, "gõ chữ kiểu cũ (SetValue)", uintptr(unsafe.Pointer(u16(text))))
	case "focus":
		return uiaHr(uiaCall(el, 3), "đặt tiêu điểm (SetFocus)")
	}
	return fmt.Errorf("không biết việc %q", op)
}

/* ---------- cú bấm ảo: gửi tin nhắn thẳng vào cửa sổ game (con trỏ thật không nhúc nhích) ---------- */

var uiaVScale = 1.0 // hệ số nhân toạ độ cú bấm ảo (lệnh vscale)

func uiaLP(x, y int32) uintptr {
	x, y = int32(float64(x)*uiaVScale+0.5), int32(float64(y)*uiaVScale+0.5)
	return uintptr(uint32(uint16(x)) | uint32(uint16(y))<<16)
}

func uiaVClick(x, y int32, dbl bool) error {
	g := uiaHwnd()
	if g == 0 {
		return errors.New("không thấy cửa sổ chính của game")
	}
	lp := uiaLP(x, y)
	pPostMessageW.Call(g, 0x0200, 0, lp) // WM_MOUSEMOVE
	time.Sleep(60 * time.Millisecond)
	pPostMessageW.Call(g, 0x0201, 1, lp) // WM_LBUTTONDOWN
	time.Sleep(80 * time.Millisecond)
	pPostMessageW.Call(g, 0x0202, 0, lp) // WM_LBUTTONUP
	if dbl {
		time.Sleep(70 * time.Millisecond)
		pPostMessageW.Call(g, 0x0203, 1, lp) // WM_LBUTTONDBLCLK
		time.Sleep(80 * time.Millisecond)
		pPostMessageW.Call(g, 0x0202, 0, lp)
	}
	return nil
}

func uiaVType(s string) error {
	g := uiaHwnd()
	if g == 0 {
		return errors.New("không thấy cửa sổ chính của game")
	}
	for _, u := range utf16.Encode([]rune(s)) {
		pPostMessageW.Call(g, 0x0102, uintptr(u), 1) // WM_CHAR
		time.Sleep(35 * time.Millisecond)
	}
	return nil
}

func uiaVKey(vk int) error {
	g := uiaHwnd()
	if g == 0 {
		return errors.New("không thấy cửa sổ chính của game")
	}
	sc, _, _ := pMapVirtualKeyW.Call(uintptr(vk), 0)
	pPostMessageW.Call(g, 0x0100, uintptr(vk), 1|sc<<16) // WM_KEYDOWN
	time.Sleep(60 * time.Millisecond)
	pPostMessageW.Call(g, 0x0101, uintptr(vk), 1|sc<<16|0xC0000000) // WM_KEYUP
	return nil
}

// uiaClientPt: điểm trên màn hình → toạ độ trong khung game.
func uiaClientPt(sx, sy int32) (int32, int32) {
	pt := struct{ X, Y int32 }{sx, sy}
	pUiaScreenToClient.Call(uiaHwnd(), uintptr(unsafe.Pointer(&pt)))
	return pt.X, pt.Y
}

/* ---------- nhật ký của game (để biết game đã làm gì sau mỗi bước) ---------- */

func uiaGameLog() string {
	return filepath.Join(os.Getenv("LOCALAPPDATA"), "TheIsle", "Saved", "Logs", "TheIsle.log")
}

func uiaGameLogSize() int64 {
	if st, err := os.Stat(uiaGameLog()); err == nil {
		return st.Size()
	}
	return 0
}

// uiaGameLogNew: phần nhật ký game ghi thêm kể từ lúc kịch bản bắt đầu (tối đa 4 MB cuối).
func uiaGameLogNew() string {
	f, err := os.Open(uiaGameLog())
	if err != nil {
		return ""
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return ""
	}
	if st.Size() < uiaLogPos { // game mở lại → nhật ký mới: từ giờ đọc từ đầu tệp
		uiaLogPos = 0
	}
	from := uiaLogPos
	if st.Size()-from > 4<<20 {
		from = st.Size() - 4<<20
	}
	b := make([]byte, st.Size()-from)
	n, _ := f.ReadAt(b, from)
	return string(b[:n])
}

var reUiaRP = regexp.MustCompile(`steam_display=#(TI_\w+)`)

// uiaLastRP: trạng thái game tự ghi gần nhất trong nhật ký (TI_MainMenu = màn hình chính · TI_Surviving = đang chơi …).
func uiaLastRP() string {
	f, err := os.Open(uiaGameLog())
	if err != nil {
		return "không đọc được nhật ký game"
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return "không đọc được nhật ký game"
	}
	from := int64(0)
	if st.Size() > 1<<20 {
		from = st.Size() - 1<<20
	}
	b := make([]byte, st.Size()-from)
	n, _ := f.ReadAt(b, from)
	m := reUiaRP.FindAllStringSubmatch(string(b[:n]), -1)
	if len(m) == 0 {
		return "chưa ghi trạng thái"
	}
	return m[len(m)-1][1]
}

/* ---------- chạy kịch bản ---------- */

var errUiaEnd = errors.New("hết kịch bản (end)")

func uiaStep(c uiCmd, pc *int) (string, error) {
	switch c.Op {
	case "log":
		return c.Arg, nil
	case "end":
		return "", errUiaEnd
	case "sleep":
		ms, _, ok := uiNumArg(c.Arg)
		if !ok {
			return "", errors.New("sleep <mili giây>")
		}
		time.Sleep(time.Duration(ms) * time.Millisecond)
		return "", nil
	case "workers":
		n, _, ok := uiNumArg(c.Arg)
		if !ok || n < 1 || n > 96 {
			return "", errors.New("workers <1…96>")
		}
		if uiaQ != nil {
			return "", errors.New("đã bắt đầu đọc cây rồi, không đổi số luồng được nữa")
		}
		uiaWorkers = int(n)
		return fmt.Sprintf("%d luồng đọc", uiaWorkers), nil
	case "bench":
		return uiaBench()
	case "vaoserver": // làm đúng những việc launcher làm khi bấm VÀO SERVER (không mở cửa sổ launcher): ghi cài đặt trợ năng,
		// bảo Steam mở game (nếu chưa chạy), chạy tiến trình phụ --uiajoin, báo overlay hiện màn hình chờ + đọc giọng ("vaoserver 0" = tắt giọng)
		if ujHelperAlive() {
			return "", errors.New("đang có một lượt tự vào server chạy rồi")
		}
		ch, err := uiaCvar(true)
		if err != nil {
			return "", fmt.Errorf("ghi cài đặt trợ năng: %v", err)
		}
		opened := "game đang chạy sẵn"
		if len(gamePIDs(procList())) == 0 {
			if _, err := uiaStep(uiCmd{Op: "launchgame"}, pc); err != nil {
				return "", err
			}
			opened = "đã bảo Steam mở game"
		}
		self, err := os.Executable()
		if err != nil {
			return "", err
		}
		_ = os.Remove(ajResultFile())
		_ = os.Remove(ujStatusFile())
		_ = os.Remove(ujCancelFile())
		cmd := exec.Command(self, "--uiajoin")
		cmd.Dir = filepath.Dir(self)
		if err := cmd.Start(); err != nil {
			return "", err
		}
		go cmd.Wait()
		ajRequest(!strings.Contains(c.Arg, "0"))
		return fmt.Sprintf("cài đặt trợ năng vừa thêm: %v · %s · tiến trình phụ %d · đã báo overlay", ch, opened, cmd.Process.Pid), nil
	case "waitjoin": // chờ tiến trình phụ tự vào server chạy xong rồi in kết quả + nhật ký của nó
		secs, _, ok := uiNumArg(c.Arg)
		if !ok {
			secs = 420
		}
		dl := time.Now().Add(time.Duration(secs * float64(time.Second)))
		time.Sleep(1500 * time.Millisecond)
		for ujHelperAlive() {
			if time.Now().After(dl) {
				return "", fmt.Errorf("%.0f giây tiến trình phụ vẫn chưa xong", secs)
			}
			time.Sleep(500 * time.Millisecond)
		}
		res, _ := os.ReadFile(ajResultFile())
		if b, err := os.ReadFile(filepath.Join(baseDir, "join-log.txt")); err == nil {
			for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
				uiaLog("    | %s", strings.TrimRight(l, "\r"))
			}
		}
		if !strings.HasPrefix(string(res), "1|") {
			return "", fmt.Errorf("kết quả: %q", string(res))
		}
		return fmt.Sprintf("kết quả: %q", string(res)), nil
	case "join": // chạy trọn trình tự tự vào server của bản chạy thật (uiajoin.go)
		m := strings.TrimSpace(c.Arg)
		if m == "" {
			m = ujMatch
		}
		t0, c0 := time.Now(), uiaCalls.Load()
		if err := ujRun(m, 6*time.Minute); err != nil {
			return "", err
		}
		return fmt.Sprintf("game đang vào server sau %.1f giây · %d câu hỏi", time.Since(t0).Seconds(), uiaCalls.Load()-c0), nil
	case "mode":
		switch strings.TrimSpace(c.Arg) {
		case "gon":
			uiaFindMode = uiaLean
		case "vua":
			uiaFindMode = uiaMid
		case "du":
			uiaFindMode = uiaFull
		default:
			return "", errors.New("mode gon|vua|du")
		}
		return "mức đọc khi tìm: " + c.Arg, nil
	case "vscale": // hệ số nhân toạ độ của cú bấm ảo (thử khi game và app khác cách tính điểm ảnh do Windows phóng to màn hình)
		f, _, ok := uiNumArg(c.Arg)
		if !ok || f < 0.25 || f > 4 {
			return "", errors.New("vscale <0.25…4>")
		}
		uiaVScale = f
		return fmt.Sprintf("hệ số toạ độ bấm ảo = %.3f", f), nil
	case "props": // đọc kỹ một phần tử (giá trị, mô tả kiểu cũ…) để biết ô chọn đang chọn gì
		nodes, i, n, err := uiaFind(c.Arg)
		if err != nil {
			return "", err
		}
		defer uiaFree(nodes)
		if i < 0 {
			return "", fmt.Errorf("không thấy phần tử nào khớp (cây có %d phần tử, %d khớp)", len(nodes), n)
		}
		el := nodes[i].el
		en, _ := uiaInt(el, 28)
		off, _ := uiaInt(el, 38)
		kf, _ := uiaInt(el, 27)
		hf, _ := uiaInt(el, 26)
		pats := ""
		for _, p := range uiaPatProps {
			if uiaBoolProp(el, p.id) {
				pats += p.ch
			}
		}
		return fmt.Sprintf("%s · làm thật:%s · bật=%v ẩn=%v nhận-phím=%v đang-giữ-phím=%v · lớp=%q mã=%q gợi-ý=%q trạng-thái-mục=%q · giá-trị=%q · cũ: tên=%q giá-trị=%q mô-tả=%q việc-mặc-định=%q",
			nodes[i].String(), pats, en != 0, off != 0, kf != 0, hf != 0, uiaStr(el, 30), uiaStr(el, 29), uiaStr(el, 31), uiaStr(el, 42),
			uiaStrProp(el, 30045), uiaStrProp(el, 30092), uiaStrProp(el, 30093), uiaStrProp(el, 30094), uiaStrProp(el, 30100)), nil
	case "dump":
		tag, mode, _ := strings.Cut(c.Arg, " ")
		if tag == "" {
			tag = "cay"
		}
		t0, c0 := time.Now(), uiaCalls.Load()
		dm := uiaFull
		switch strings.TrimSpace(mode) {
		case "nhanh", "gon":
			dm = uiaLean
		case "vua":
			dm = uiaMid
		}
		nodes, err := uiaSnap(dm, 8000, 150*time.Second)
		if err != nil {
			return "", err
		}
		defer uiaFree(nodes)
		w, _ := uiaWinRect()
		hdr := fmt.Sprintf("%s · cửa sổ game %#x · khung (%d,%d %dx%d) · đọc mất %.1f giây · %d câu hỏi\r\n",
			time.Now().Format("15:04:05"), uiaGame, w.Left, w.Top, w.W(), w.H(), time.Since(t0).Seconds(), uiaCalls.Load()-c0)
		f := filepath.Join(uiaOutDir, "uia-"+uiaSafe(tag)+".txt")
		if err := os.WriteFile(f, []byte(hdr+uiDump(nodes)), 0o644); err != nil {
			return "", err
		}
		named, act := 0, 0
		for i := range nodes {
			if nodes[i].Name != "" {
				named++
			}
			if nodes[i].Pats != "" {
				act++
			}
		}
		return fmt.Sprintf("%d phần tử · %d có chữ · %d bấm/chọn/gõ được · %.1f giây · %d câu hỏi → %s",
			len(nodes), named, act, time.Since(t0).Seconds(), uiaCalls.Load()-c0, filepath.Base(f)), nil
	case "list":
		nodes, _, n, err := uiaFind(c.Arg)
		if err != nil {
			return "", err
		}
		defer uiaFree(nodes)
		sel, _ := uiParseSel(c.Arg)
		w, _ := uiaWinRect()
		for k, i := range uiMatch(nodes, sel, w.Left, w.Top, w.Right, w.Bottom) {
			if k >= 60 {
				uiaLog("    …")
				break
			}
			uiaLog("    %s", nodes[i].String())
		}
		return fmt.Sprintf("%d phần tử khớp (cây có %d)", n, len(nodes)), nil
	case "wait", "waitgone":
		secs, selText, ok := uiNumArg(c.Arg)
		if !ok || selText == "" {
			return "", errors.New(c.Op + " <giây> <bộ chọn>")
		}
		if _, err := uiParseSel(selText); err != nil {
			return "", err
		}
		dl := time.Now().Add(time.Duration(secs * float64(time.Second)))
		last, tries := "", 0
		for {
			tries++
			nodes, i, n, err := uiaFind(selText)
			desc := ""
			if err == nil && i >= 0 {
				desc = nodes[i].String()
			}
			cnt := len(nodes)
			uiaFree(nodes)
			if err != nil {
				last = err.Error()
			} else {
				last = fmt.Sprintf("cây có %d phần tử, %d khớp", cnt, n)
				if c.Op == "wait" && i >= 0 {
					return fmt.Sprintf("thấy sau %d lần xem: %s", tries, desc), nil
				}
				if c.Op == "waitgone" && i < 0 {
					return fmt.Sprintf("đã hết sau %d lần xem (%s)", tries, last), nil
				}
			}
			if time.Now().After(dl) {
				return "", fmt.Errorf("hết %.0f giây (%s)", secs, last)
			}
			time.Sleep(500 * time.Millisecond)
		}
	case "skipif", "skipifnot":
		k, selText, ok := uiNumArg(c.Arg)
		if !ok || selText == "" {
			return "", errors.New(c.Op + " <số dòng bỏ qua> <bộ chọn>")
		}
		nodes, i, _, err := uiaFind(selText)
		if err != nil {
			return "", err
		}
		uiaFree(nodes)
		if (i >= 0) == (c.Op == "skipif") {
			*pc += int(k)
			return fmt.Sprintf("bỏ qua %d dòng kế", int(k)), nil
		}
		return "không bỏ qua", nil
	case "invoke", "select", "toggle", "expand", "collapse", "default", "lselect", "scrollinto", "focus", "setvalue", "lsetvalue", "vclick", "vdbl":
		selText, text := uiSplitText(c.Arg)
		nodes, i, n, err := uiaFind(selText)
		if err != nil {
			return "", err
		}
		defer uiaFree(nodes)
		if i < 0 {
			return "", fmt.Errorf("không thấy phần tử nào khớp (cây có %d phần tử, %d khớp trước khi chọn)", len(nodes), n)
		}
		nd := &nodes[i]
		if c.Op == "vclick" || c.Op == "vdbl" {
			if nd.area() == 0 {
				return "", errors.New("phần tử không có khung để bấm: " + nd.String())
			}
			x, y := uiaClientPt((nd.L+nd.R)/2, (nd.T+nd.B)/2)
			if err := uiaVClick(x, y, c.Op == "vdbl"); err != nil {
				return "", err
			}
			return fmt.Sprintf("bấm ảo tại (%d,%d) trong khung game · %s", x, y, nd.String()), nil
		}
		if err := uiaAct(nd, c.Op, text); err != nil {
			return "", fmt.Errorf("%v · %s", err, nd.String())
		}
		return nd.String(), nil
	case "vclickat", "vdblat":
		p := strings.Fields(c.Arg)
		if len(p) != 2 {
			return "", errors.New(c.Op + " <x 0…1> <y 0…1>")
		}
		fx, e1 := strconv.ParseFloat(p[0], 64)
		fy, e2 := strconv.ParseFloat(p[1], 64)
		w, ok := uiaWinRect()
		if e1 != nil || e2 != nil || !ok {
			return "", errors.New("toạ độ sai hoặc không thấy khung game")
		}
		x, y := int32(fx*float64(w.W())+0.5), int32(fy*float64(w.H())+0.5)
		if err := uiaVClick(x, y, c.Op == "vdblat"); err != nil {
			return "", err
		}
		return fmt.Sprintf("bấm ảo tại (%d,%d) trong khung %dx%d", x, y, w.W(), w.H()), nil
	case "vtype":
		if err := uiaVType(c.Arg); err != nil {
			return "", err
		}
		return fmt.Sprintf("gửi %d ký tự", len([]rune(c.Arg))), nil
	case "vkey":
		vk, err := strconv.ParseInt(strings.TrimSpace(c.Arg), 0, 32)
		if err != nil {
			return "", errors.New("vkey <mã phím, vd 0x0D>")
		}
		if err := uiaVKey(int(vk)); err != nil {
			return "", err
		}
		return fmt.Sprintf("gửi phím ảo %#x", vk), nil
	case "wins": // liệt kê mọi cửa sổ đang hiện của game (danh sách thả xuống của Unreal có thể là một cửa sổ riêng)
		n := 0
		enumWindows(func(h uintptr) bool {
			if !isVisible(h) || !isGameProcess(windowPID(h)) {
				return true
			}
			var r RECT
			pGetWindowRect.Call(h, uintptr(unsafe.Pointer(&r)))
			mark := ""
			if h == uiaGame {
				mark = " ← đang dùng"
			}
			uiaLog("    cửa sổ %#x lớp %q khung (%d,%d %dx%d)%s", h, className(h), r.Left, r.Top, r.W(), r.H(), mark)
			n++
			return true
		})
		return fmt.Sprintf("%d cửa sổ đang hiện của game", n), nil
	case "usehwnd": // nhắm vào đúng một cửa sổ (mã lấy từ lệnh wins); "usehwnd 0" = quay về cửa sổ chính
		v, err := strconv.ParseUint(strings.TrimPrefix(strings.TrimSpace(c.Arg), "0x"), 16, 64)
		if err != nil {
			return "", errors.New("usehwnd <mã cửa sổ dạng 0x…>")
		}
		uiaDropRoot()
		uiaPin = uintptr(v)
		uiaGame = 0
		g := uiaHwnd()
		if g == 0 {
			return "", errors.New("không thấy cửa sổ đó")
		}
		return fmt.Sprintf("cửa sổ đích %#x lớp %q", g, className(g)), nil
	case "usepopup": // nhắm vào cửa sổ game đang hiện KHÔNG phải cửa sổ chính (danh sách thả xuống); không có thì báo lỗi
		main := uiaUEWindow()
		var pop uintptr
		enumWindows(func(h uintptr) bool {
			if h != main && isVisible(h) && isGameProcess(windowPID(h)) && className(h) == "UnrealWindow" {
				pop = h
				return false
			}
			return true
		})
		if pop == 0 {
			return "", errors.New("game không có cửa sổ phụ nào đang hiện")
		}
		uiaDropRoot()
		uiaPin, uiaGame = pop, 0
		uiaHwnd()
		return fmt.Sprintf("cửa sổ phụ %#x", pop), nil
	case "usewin":
		cls := strings.TrimSpace(c.Arg)
		if cls == "" || cls == "game" {
			uiaWinClass, uiaAnyProc = "UnrealWindow", false
		} else {
			uiaWinClass, uiaAnyProc = cls, true
		}
		uiaDropRoot()
		uiaGame, uiaPin = 0, 0
		g := uiaHwnd()
		if g == 0 {
			return "", fmt.Errorf("không thấy cửa sổ lớp %q", uiaWinClass)
		}
		w, _ := gameClient(g)
		return fmt.Sprintf("cửa sổ đích %#x lớp %q khung %dx%d", g, uiaWinClass, w.W(), w.H()), nil
	case "waitwin":
		secs, _, ok := uiNumArg(c.Arg)
		if !ok {
			return "", errors.New("waitwin <giây>")
		}
		dl := time.Now().Add(time.Duration(secs * float64(time.Second)))
		for uiaHwnd() == 0 {
			if time.Now().After(dl) {
				return "", fmt.Errorf("hết %.0f giây chưa thấy cửa sổ chính của game", secs)
			}
			time.Sleep(500 * time.Millisecond)
		}
		w, _ := uiaWinRect()
		return fmt.Sprintf("cửa sổ game %#x khung (%d,%d %dx%d)", uiaGame, w.Left, w.Top, w.W(), w.H()), nil
	case "waitnogame":
		secs, _, ok := uiNumArg(c.Arg)
		if !ok {
			return "", errors.New("waitnogame <giây>")
		}
		dl := time.Now().Add(time.Duration(secs * float64(time.Second)))
		for len(gamePIDs(procList())) > 0 {
			if time.Now().After(dl) {
				return "", fmt.Errorf("hết %.0f giây game vẫn đang chạy", secs)
			}
			time.Sleep(time.Second)
		}
		return "game không chạy", nil
	case "rp":
		return "trạng thái game ghi gần nhất: " + uiaLastRP(), nil
	case "cvar":
		on := strings.TrimSpace(c.Arg) != "off"
		ch, err := uiaCvar(on)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("Engine.ini của game: trợ năng bật=%v · tệp có đổi=%v · %s", on, ch, uiaIniPath()), nil
	case "launchgame":
		pl := procList()
		if len(gamePIDs(pl)) > 0 {
			return "", errors.New("game đang chạy rồi")
		}
		steam := false
		for _, n := range pl {
			if n == "steam.exe" {
				steam = true
			}
		}
		st := lchSteamExe()
		if !steam || st == "" {
			return "", fmt.Errorf("Steam chưa chạy hoặc không thấy steam.exe (%q)", st)
		}
		cmd := exec.Command(st, "-applaunch", lchAppID)
		cmd.Dir = filepath.Dir(st)
		if err := cmd.Start(); err != nil {
			return "", err
		}
		go cmd.Wait()
		return "đã bảo Steam mở The Isle", nil
	case "closegame":
		secs, _, ok := uiNumArg(c.Arg)
		if !ok {
			secs = 45
		}
		if len(gamePIDs(procList())) == 0 {
			return "game không chạy", nil
		}
		if rp := uiaLastRP(); rp != "TI_MainMenu" && !(rp == "TI_Selecting" && strings.Contains(c.Arg, "chon")) {
			return "", fmt.Errorf("game không ở màn hình chính (%s) → không tự tắt game", rp) // "closegame 45 chon": cho tắt cả khi đang ở màn chọn khủng long (chưa có con nào trên bản đồ)
		}
		uiaWinClass, uiaAnyProc = "UnrealWindow", false
		g := uiaHwnd()
		if g == 0 {
			return "", errors.New("không thấy cửa sổ chính của game")
		}
		uiaDropRoot()
		pPostMessageW.Call(g, 0x0010, 0, 0) // WM_CLOSE: như bấm nút X của cửa sổ
		dl := time.Now().Add(time.Duration(secs * float64(time.Second)))
		for len(gamePIDs(procList())) > 0 {
			if time.Now().After(dl) {
				return "", fmt.Errorf("đã gửi lệnh đóng, %.0f giây sau game vẫn chạy", secs)
			}
			time.Sleep(time.Second)
		}
		return "game đã đóng", nil
	case "screen":
		g := uiaHwnd()
		if g == 0 {
			return "", errors.New("không thấy cửa sổ game")
		}
		s, d := ajScreen(g)
		return fmt.Sprintf("nhìn màn hình: %q (%s) · cửa sổ đang dùng: %v", s, d, foreground() == g), nil
	case "waitlog":
		secs, pat, ok := uiNumArg(c.Arg)
		if !ok || pat == "" {
			return "", errors.New("waitlog <giây> <mẫu>")
		}
		re, err := regexp.Compile(pat)
		if err != nil {
			return "", err
		}
		dl := time.Now().Add(time.Duration(secs * float64(time.Second)))
		for {
			if m := re.FindStringIndex(uiaGameLogNew()); m != nil {
				txt := uiaGameLogNew()
				s, e := m[0], m[1]
				for s > 0 && txt[s-1] != '\n' {
					s--
				}
				for e < len(txt) && txt[e] != '\n' && txt[e] != '\r' {
					e++
				}
				return "nhật ký game: " + uiClip(txt[s:e], 220), nil
			}
			if time.Now().After(dl) {
				return "", fmt.Errorf("hết %.0f giây, nhật ký game chưa có dòng khớp", secs)
			}
			time.Sleep(400 * time.Millisecond)
		}
	case "gamelog":
		re, err := regexp.Compile(c.Arg)
		if err != nil || c.Arg == "" {
			return "", errors.New("gamelog <mẫu>")
		}
		n := 0
		for _, l := range strings.Split(uiaGameLogNew(), "\n") {
			if re.MatchString(l) {
				if n++; n <= 40 {
					uiaLog("    %s", uiClip(l, 240))
				}
			}
		}
		return fmt.Sprintf("%d dòng nhật ký game khớp (từ lúc kịch bản bắt đầu)", n), nil
	}
	return "", fmt.Errorf("không biết lệnh %q", c.Op)
}

func uiaSafe(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "cay"
	}
	return b.String()
}

// uiaBench: đo game trả lời một câu hỏi mất bao lâu (tuần tự) và nhiều luồng cùng hỏi thì nhanh hơn bao nhiêu.
func uiaBench() (string, error) {
	root, err := uiaGetRoot()
	if err != nil {
		return "", err
	}
	const n = 30
	t0 := time.Now()
	for i := 0; i < n; i++ {
		uiaInt(root, 21)
	}
	seq := time.Since(t0)
	uiaPool()
	var wg sync.WaitGroup
	t1 := time.Now()
	par := uiaWorkers
	for w := 0; w < par; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			pCoInitializeEx.Call(0, 0)
			for i := 0; i < 10; i++ {
				uiaInt(root, 21)
			}
		}()
	}
	wg.Wait()
	pt := time.Since(t1)
	return fmt.Sprintf("hỏi tuần tự: %.1f mili giây / câu · %d luồng cùng hỏi: %d câu mất %.0f mili giây (= %.1f mili giây / câu)",
		float64(seq.Microseconds())/1000/n, par, par*10, float64(pt.Microseconds())/1000, float64(pt.Microseconds())/1000/float64(par*10)), nil
}

func uiaRunPlan(plan []uiCmd) bool {
	for pc := 0; pc < len(plan); pc++ {
		c := plan[pc]
		t0, c0, e0 := time.Now(), uiaCalls.Load(), uiaErrs.Load()
		msg, err := uiaStep(c, &pc)
		if err == errUiaEnd {
			uiaLog("■ dòng %d: end", c.Line)
			return true
		}
		stat := fmt.Sprintf("%.1f giây · %d câu hỏi · %d lỗi", time.Since(t0).Seconds(), uiaCalls.Load()-c0, uiaErrs.Load()-e0)
		if err != nil {
			uiaLog("✗ dòng %d: %s %s → %v [%s]", c.Line, c.Op, c.Arg, err, stat)
			if !c.Opt {
				uiaLog("DỪNG kịch bản tại dòng %d → in cây hiện tại ra uia-dung.txt", c.Line)
				if m, e := uiaStep(uiCmd{Op: "dump", Arg: "dung vua"}, &pc); e != nil {
					uiaLog("  in cây lỗi: %v", e)
				} else {
					uiaLog("  %s", m)
				}
				return false
			}
			continue
		}
		uiaLog("✓ dòng %d: %s %s → %s [%s]", c.Line, c.Op, c.Arg, msg, stat)
	}
	return true
}

// uiaIsLabExe: tệp exe được đặt tên "…phong-thu…" → chạy thẳng phòng thử (không mở overlay, không xin quyền admin, không đụng app đang chạy).
func uiaIsLabExe() bool {
	return strings.Contains(strings.ToLower(filepath.Base(os.Args[0])), "phong-thu")
}

func uiaOpenLog() {
	uiaLogMu.Lock()
	defer uiaLogMu.Unlock()
	if uiaLogFile != nil {
		uiaLogFile.Close()
	}
	cur := filepath.Join(uiaOutDir, "uia-log.txt")
	if st, err := os.Stat(cur); err == nil && st.Size() > 0 {
		_ = os.Remove(filepath.Join(uiaOutDir, "uia-log-truoc.txt"))
		_ = os.Rename(cur, filepath.Join(uiaOutDir, "uia-log-truoc.txt"))
	}
	uiaLogFile, _ = os.OpenFile(cur, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	uiaT0 = time.Now()
}

func uiaInitCOM() error {
	if uiaAuto != 0 {
		return nil
	}
	pCoInitializeEx.Call(0, 0)                                                   // COINIT_MULTITHREADED
	hr, _, _ := pCoCreateInstance.Call(uintptr(unsafe.Pointer(&uiaClsid)), 0, 1, // CLSCTX_INPROC_SERVER
		uintptr(unsafe.Pointer(&uiaIID)), uintptr(unsafe.Pointer(&uiaAuto)))
	if int32(hr) < 0 || uiaAuto == 0 {
		return fmt.Errorf("Windows không cho dùng UI Automation (0x%08X)", uint32(hr))
	}
	return nil
}

// uiaRunFile: chạy một tệp kịch bản. Trả về 0 = chạy hết · 1 = dừng giữa chừng · 2 = không chạy được · 3 = lỗi bất ngờ.
func uiaRunFile(planFile string) (code int) {
	uiaOpenLog()
	c0, e0 := uiaCalls.Load(), uiaErrs.Load()
	defer func() {
		if r := recover(); r != nil {
			uiaLog("LỖI BẤT NGỜ: %v\r\n%s", r, strings.ReplaceAll(string(debug.Stack()), "\n", "\r\n"))
			code = 3
		}
		uiaDropRoot()
		uiaLog("KẾT THÚC (mã %d) · tổng %d câu hỏi · %d lỗi", code, uiaCalls.Load()-c0, uiaErrs.Load()-e0)
		uiaLogMu.Lock()
		if uiaLogFile != nil {
			uiaLogFile.Sync()
		}
		uiaLogMu.Unlock()
		_ = os.WriteFile(filepath.Join(uiaOutDir, "uia-xong.txt"), []byte(fmt.Sprintf("%s mã %d\r\n", time.Now().Format("15:04:05"), code)), 0o644)
	}()
	_ = os.Remove(filepath.Join(uiaOutDir, "uia-xong.txt"))
	uiaLog("phòng thử tự vào server · bản %s %s · tiến trình %d", appVersion, buildTag, os.Getpid())
	b, err := os.ReadFile(planFile)
	if err != nil {
		uiaLog("không đọc được kịch bản: %v", err)
		return 2
	}
	plan := uiParsePlan(string(b))
	uiaLog("kịch bản %d dòng lệnh", len(plan))
	if err := uiaInitCOM(); err != nil {
		uiaLog("%v", err)
		return 2
	}
	uiaWinClass, uiaAnyProc, uiaPin, uiaVScale = "UnrealWindow", false, 0, 1
	uiaLogPos = uiaGameLogSize()
	if !uiaRunPlan(plan) {
		return 1
	}
	return 0
}

// uiaMain:
//
//	--uia <cửa sổ game> <tệp kịch bản> <thư mục ghi kết quả>  → overlay gọi: chạy một kịch bản rồi thoát
//	tệp exe tên "…phong-thu…" (không tham số)                 → phòng thử chạy riêng: nằm chờ tệp uia-plan.txt trong thư mục app,
//	                                                            có là chạy; thả uia-thoat.txt (hoặc 3 giờ không có gì) thì thoát.
func uiaMain() {
	runtime.LockOSThread()
	initDPI()
	var a []string
	for i, x := range os.Args {
		if x == "--uia" {
			a = os.Args[i+1:]
			break
		}
	}
	if len(a) >= 3 {
		h, _ := strconv.ParseUint(a[0], 10, 64)
		uiaGame, uiaOutDir = uintptr(h), a[2]
		baseDir = uiaOutDir
		os.Exit(uiaRunFile(a[1]))
	}
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		os.Exit(2)
	}
	uiaOutDir = filepath.Join(base, "VNUTAutoNuoi")
	baseDir = uiaOutDir
	_ = os.MkdirAll(uiaOutDir, 0o755)
	if h, _, err := pCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(u16("Local\\VNUTPhongThu")))); h == 0 || err == syscall.Errno(183) { // ERROR_ALREADY_EXISTS
		os.Exit(0) // đang có một phòng thử chạy rồi
	}
	plan, run, quit := filepath.Join(uiaOutDir, "uia-plan.txt"), filepath.Join(uiaOutDir, "uia-plan.run.txt"), filepath.Join(uiaOutDir, "uia-thoat.txt")
	_ = os.Remove(quit)
	_ = os.WriteFile(filepath.Join(uiaOutDir, "uia-song.txt"), []byte(fmt.Sprintf("phòng thử %s %s đang chạy từ %s (tiến trình %d)\r\n", appVersion, buildTag, time.Now().Format("15:04:05"), os.Getpid())), 0o644)
	defer os.Remove(filepath.Join(uiaOutDir, "uia-song.txt"))
	idle := time.Now()
	for {
		time.Sleep(time.Second)
		if _, err := os.Stat(quit); err == nil {
			_ = os.Remove(quit)
			return
		}
		if time.Since(idle) > 3*time.Hour {
			return
		}
		if _, err := os.Stat(plan); err != nil {
			continue
		}
		_ = os.Remove(run)
		if err := os.Rename(plan, run); err != nil {
			continue
		}
		uiaRunFile(run)
		idle = time.Now()
	}
}
