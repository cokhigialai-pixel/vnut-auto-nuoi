//go:build windows

package main

// 10/12: POP-UP SÁT THƯƠNG trên màn hình game (mẫu A người chơi chọn): số bay lên giữa màn hình rồi mờ dần.
//   Xanh = sát thương mình gây cho con khác · Đỏ = sát thương mình nhận. Chỉ có con số, không dấu, không tên loài.
//   Dữ liệu: combat-log IslePilot qua Trạm (trang hỏi 2 giây / lần) → trễ hơn cú đánh thật khoảng 2–4 giây.
// Cửa sổ layered xuyên chuột, không lấy focus của game.

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"
)

type hpHit struct {
	D float64 `json:"d"`
	O bool    `json:"o"`
	T int64   `json:"t"`
}

type hpItem struct {
	txt  string
	out  bool
	born time.Time
	dx   float64
	val  float64   // 10/12 (z13): tổng sát thương đã gộp vào số này
	last time.Time // lần trúng gần nhất được gộp vào
}

// 10/12 (z13): 1 cú đánh có thể trúng 2–3 lần liền (vd húc sừng Triceratops: 377 + 330 + 236 trong cùng 1 giây)
// → các lần trúng cùng phía cách nhau ≤ 0,4 giây gộp thành 1 số; số hiện ngay rồi tự tăng lên thành tổng.
const (
	hpMergeGap = 400 * time.Millisecond
	hpMergeMax = 1200 * time.Millisecond // gộp tối đa 1,2 giây kể từ lần trúng đầu (chảy máu liên tục không thành 1 số mãi)
)

func hpPushLocked(d float64, out bool, at time.Time) {
	for i := len(hpItems) - 1; i >= 0; i-- {
		it := &hpItems[i]
		if it.out != out {
			continue
		}
		if g := at.Sub(it.last); g <= hpMergeGap && g >= -hpMergeGap && at.Sub(it.born) <= hpMergeMax {
			it.val += d
			it.txt = strconv.Itoa(int(math.Round(it.val)))
			if at.After(it.last) {
				it.last = at
			}
			return
		}
		break // chỉ gộp vào số gần nhất cùng phía
	}
	hpItems = append(hpItems, hpItem{txt: strconv.Itoa(int(math.Round(d))), out: out, born: at, dx: rand.Float64()*2 - 1, val: d, last: at})
	if len(hpItems) > 24 {
		hpItems = hpItems[len(hpItems)-24:]
	}
}

type hpMask struct {
	w, h int
	cov  []float64 // chữ
	edge []float64 // viền đen quanh chữ
}

var (
	hpWnd    uintptr
	hpShown  bool
	hpMu     sync.Mutex
	hpItems  []hpItem
	hpWanted bool
	hpMasks  = map[string]*hpMask{}
	hpMaskK  float64
)

const hpLife = 1400 * time.Millisecond

var pTimeBeginPeriod = winmm.NewProc("timeBeginPeriod")

func hpInit() {
	pTimeBeginPeriod.Call(1) // 10/12: hẹn giờ 1 ms → khung hình đều (mặc định Windows ~15,6 ms làm số bay bị khựng)
	exs := uintptr(WS_EX_TOPMOST | WS_EX_TOOLWINDOW | WS_EX_LAYERED | WS_EX_NOACTIVATE | WS_EX_TRANSPARENT)
	hpWnd, _, _ = pCreateWindowExW.Call(exs, uintptr(unsafe.Pointer(u16("VNUTPopup"))), uintptr(unsafe.Pointer(u16("VNUT Damage"))),
		WS_POPUP, 0, 0, 10, 10, 0, 0, hInst, 0)
	go hpLoop()
	go hrLoop() // 10/12: sát thương nhanh qua trạm VPS
}

// hpAdd: trang gửi các cú đánh mới (JSON). Giữ đúng khoảng cách thời gian giữa các cú (tối đa 1,5 giây) cho tự nhiên.
// z33: các cú trạm VPS đã báo (để đối chiếu với nhật ký IslePilot, bù những cú plugin không bắt được)
type hrSeenHit struct {
	t    time.Time
	d    float64
	out  bool
	used bool
}

var hrSeen []hrSeenHit

func hpAdd(js string) {
	var L []hpHit
	if json.Unmarshal([]byte(js), &L) != nil || len(L) == 0 {
		return
	}
	if hrLive.Load() { // 10/12 (z13): đang nhận thẳng từ trạm VPS → chỉ hiện những cú trạm KHÔNG báo (z33: bù cú bị sót, tránh hiện trùng)
		nowMs := time.Now().UnixMilli()
		hpMu.Lock()
		var K []hpHit
		for _, h := range L {
			if h.D <= 0 || nowMs-h.T > 30000 || h.T-nowMs > 30000 {
				continue
			}
			tol := math.Max(2, h.D*0.03)
			hit := false
			for i := range hrSeen {
				e := &hrSeen[i]
				if !e.used && e.out == h.O && math.Abs(e.d-h.D) <= tol && time.Since(e.t) < 40*time.Second {
					e.used, hit = true, true
					break
				}
			}
			if !hit {
				K = append(K, h)
			}
		}
		hpMu.Unlock()
		if len(K) == 0 {
			return
		}
		logf("sát thương: bù %d cú trạm VPS không báo", len(K))
		L = K
	}
	logf("sát thương: nhận %d cú", len(L))
	sort.Slice(L, func(i, j int) bool { return L[i].T < L[j].T })
	// gộp các lần trúng cùng phía cách nhau ≤ 0,4 giây (theo giờ IslePilot) thành 1 số
	type grp struct {
		d      float64
		o      bool
		t0, t1 int64
	}
	var G []grp
	for _, h := range L {
		if h.D <= 0 {
			continue
		}
		merged := false
		for j := len(G) - 1; j >= 0; j-- {
			if G[j].o != h.O {
				continue
			}
			if h.T-G[j].t1 <= 400 && h.T-G[j].t0 <= 1200 {
				G[j].d += h.D
				G[j].t1 = h.T
				merged = true
			}
			break
		}
		if !merged {
			G = append(G, grp{h.D, h.O, h.T, h.T})
		}
	}
	if len(G) == 0 {
		return
	}
	t0 := G[0].t0
	now := time.Now()
	hpMu.Lock()
	for _, g := range G {
		// 10/12 (c): chỉ so le tối đa 0,3 giây
		off := time.Duration(g.t0-t0) * time.Millisecond / 4
		if off > 300*time.Millisecond || off < 0 {
			off = 300 * time.Millisecond
		}
		at := now.Add(off)
		hpItems = append(hpItems, hpItem{txt: strconv.Itoa(int(math.Round(g.d))), out: g.o, born: at, dx: rand.Float64()*2 - 1, val: g.d, last: at})
	}
	if len(hpItems) > 24 {
		hpItems = hpItems[len(hpItems)-24:]
	}
	hpMu.Unlock()
}

var hpWantAt time.Time

func hpWant(on bool) {
	if on == hpWanted && (!on || time.Since(hpWantAt) < 5*time.Second) { // đang cần → nhắc lại trang mỗi 5 giây (trang có thể vừa tải lại)
		return
	}
	hpWanted, hpWantAt = on, time.Now()
	evalApp("window.__vnutHits&&window.__vnutHits(" + strconv.FormatBool(on) + ")")
}

func hpLoop() {
	next := time.Now()
	for {
		// 10/12 (b): 60 khung/giây khi có số đang bay (giữ nhịp đều theo đồng hồ), 20 khung/giây khi rảnh
		step := 50 * time.Millisecond
		hpMu.Lock()
		if len(hpItems) > 0 {
			step = 16667 * time.Microsecond
		}
		hpMu.Unlock()
		next = next.Add(step)
		if d := time.Until(next); d > 0 {
			time.Sleep(d)
		} else if d < -100*time.Millisecond {
			next = time.Now()
		}
		if hpWnd == 0 {
			continue
		}
		g, inGame := gameForeground()
		inWorld := !srvLocked() && srvInWorld() && !lifeDead()
		hpWant(inWorld) // z33: luôn đọc thêm nhật ký IslePilot để bù những cú trạm VPS không bắt được (đối chiếu, không hiện trùng)
		now := time.Now()
		hpMu.Lock()
		live := hpItems[:0]
		for _, it := range hpItems {
			if now.Sub(it.born) < hpLife {
				live = append(live, it)
			}
		}
		hpItems = live
		items := append([]hpItem(nil), hpItems...)
		hpMu.Unlock()
		show := inGame && inWorld && !tabIsOn()
		vis := false
		for _, it := range items {
			if !now.Before(it.born) {
				vis = true
				break
			}
		}
		if !show || !vis {
			if hpShown {
				pShowWindow.Call(hpWnd, SW_HIDE)
				hpShown = false
			}
			continue
		}
		area, ok := windowRect(g)
		if !ok {
			continue
		}
		k := float64(area.Bottom-area.Top) / 1440
		W, H := int32(760*k), int32(520*k)
		x0 := area.Left + (area.Right-area.Left-W)/2
		y0 := area.Top + int32(float64(area.Bottom-area.Top)*0.42) - H/2
		hpDraw(items, now, x0, y0, W, H, k)
	}
}

// hpGetMask: chữ số (GDI, đậm) → độ phủ + viền đen dày ~3 px, lưu lại theo chuỗi
func hpGetMask(txt string, k float64) *hpMask {
	if k != hpMaskK {
		hpMasks, hpMaskK = map[string]*hpMask{}, k
	}
	if m := hpMasks[txt]; m != nil {
		return m
	}
	if len(hpMasks) > 400 { // 10/12 (z13): số gộp tạo nhiều số khác nhau → dọn bớt cho khỏi phình bộ nhớ
		hpMasks = map[string]*hpMask{}
	}
	fs := int32(58 * k)
	if fs < 22 {
		fs = 22
	}
	pad := int32(6 * math.Max(k, 0.6))
	w, h := fs*int32(len(txt))*7/10+2*pad+8, fs+2*pad+6
	d := newDIB(w, h)
	if d == nil {
		return nil
	}
	defer d.free()
	fillRect(d.dc, RECT{0, 0, w, h}, rgb(0, 0, 0))
	pSetBkMode.Call(d.dc, 1)
	pSetTextColor.Call(d.dc, rgb(255, 255, 255))
	f := fontFace(fs, 900, "Bahnschrift")
	of, _, _ := pSelectObject.Call(d.dc, f)
	tr := RECT{0, 0, w, h}
	pDrawTextW.Call(d.dc, uintptr(unsafe.Pointer(u16(txt))), ^uintptr(0), uintptr(unsafe.Pointer(&tr)), 0x25)
	pSelectObject.Call(d.dc, of)
	pGdiFlush.Call()
	n := int(w * h)
	m := &hpMask{w: int(w), h: int(h), cov: make([]float64, n), edge: make([]float64, n)}
	for i := 0; i < n; i++ {
		m.cov[i] = float64(d.pix[i*4+1]) / 255
	}
	r := int(pad / 2)
	if r < 2 {
		r = 2
	}
	for y := 0; y < m.h; y++ { // viền: lấy độ phủ lớn nhất trong bán kính r
		for x := 0; x < m.w; x++ {
			best := 0.0
			for j := -r; j <= r; j++ {
				yy := y + j
				if yy < 0 || yy >= m.h {
					continue
				}
				for i := -r; i <= r; i++ {
					xx := x + i
					if xx < 0 || xx >= m.w || i*i+j*j > r*r+1 {
						continue
					}
					if c := m.cov[yy*m.w+xx]; c > best {
						best = c
					}
				}
			}
			m.edge[y*m.w+x] = best
		}
	}
	hpMasks[txt] = m
	return m
}

// hpBuf: bộ đệm vẽ dùng lại (không tạo / huỷ mỗi khung) · chỉ xoá + vẽ + đưa lên màn hình phần có số (khung bao) → nhẹ, mượt
var (
	hpBuf     *dib
	hpPrevBox RECT
	hpPosAt   time.Time
)

func hpDraw(items []hpItem, now time.Time, x0, y0, W, H int32, k float64) {
	if hpBuf == nil || hpBuf.w != W || hpBuf.h != H {
		if hpBuf != nil {
			hpBuf.free()
		}
		hpBuf = newDIB(W, H)
		if hpBuf == nil {
			return
		}
		for i := range hpBuf.pix {
			hpBuf.pix[i] = 0
		}
		hpPrevBox = RECT{}
	}
	d := hpBuf
	// xoá vùng khung trước
	for y := hpPrevBox.Top; y < hpPrevBox.Bottom; y++ {
		o := (int(y)*int(W) + int(hpPrevBox.Left)) * 4
		e := (int(y)*int(W) + int(hpPrevBox.Right)) * 4
		for i := o; i < e; i++ {
			d.pix[i] = 0
		}
	}
	green, red := [3]float64{70, 235, 120}, [3]float64{255, 70, 70}
	box := RECT{W, H, 0, 0}
	for _, it := range items {
		age := now.Sub(it.born)
		if age < 0 {
			continue
		}
		t := float64(age) / float64(hpLife)
		m := hpGetMask(it.txt, k)
		if m == nil {
			continue
		}
		a := 1.0
		if t < 0.08 {
			a = t / 0.08
		} else if t > 0.6 {
			a = 1 - (t-0.6)/0.4
		}
		col := red
		cx := float64(W)*0.5 + it.dx*120*k
		cy := float64(H) * 0.62
		if it.out { // mình gây: lệch sang phải, trên cao hơn
			col = green
			cx += 90 * k
			cy -= 40 * k
		} else {
			cx -= 90 * k
		}
		e := 1 - (1-t)*(1-t)*(1-t) // bay lên nhanh lúc đầu rồi chậm dần (mượt hơn bay đều)
		cy -= e * 160 * k
		ox, oy := int(math.Round(cx))-m.w/2, int(math.Round(cy))-m.h/2
		for y := 0; y < m.h; y++ {
			py := oy + y
			if py < 0 || py >= int(H) {
				continue
			}
			for x := 0; x < m.w; x++ {
				px := ox + x
				if px < 0 || px >= int(W) {
					continue
				}
				c, ed := m.cov[y*m.w+x]*a, m.edge[y*m.w+x]*a*0.85
				if c <= 0 && ed <= 0 {
					continue
				}
				o := (py*int(W) + px) * 4
				sa := c + ed*(1-c)
				src := [3]float64{col[2] * c, col[1] * c, col[0] * c}
				da := float64(d.pix[o+3]) / 255
				for j := 0; j < 3; j++ {
					d.pix[o+j] = byte(math.Min(255, src[j]+float64(d.pix[o+j])*(1-sa)+.5))
				}
				d.pix[o+3] = byte(math.Min(255, (sa+da*(1-sa))*255+.5))
			}
		}
		// khung bao của số này
		bx0, by0, bx1, by1 := int32(ox), int32(oy), int32(ox+m.w), int32(oy+m.h)
		if bx0 < box.Left {
			box.Left = bx0
		}
		if by0 < box.Top {
			box.Top = by0
		}
		if bx1 > box.Right {
			box.Right = bx1
		}
		if by1 > box.Bottom {
			box.Bottom = by1
		}
	}
	if box.Left < 0 {
		box.Left = 0
	}
	if box.Top < 0 {
		box.Top = 0
	}
	if box.Right > W {
		box.Right = W
	}
	if box.Bottom > H {
		box.Bottom = H
	}
	if box.Right <= box.Left || box.Bottom <= box.Top {
		return
	}
	// đưa lên màn hình đúng khung bao (gộp khung trước để xoá sạch phần cũ trên màn hình)
	up := box
	if hpShown && hpPrevBox.Right > hpPrevBox.Left {
		if hpPrevBox.Left < up.Left {
			up.Left = hpPrevBox.Left
		}
		if hpPrevBox.Top < up.Top {
			up.Top = hpPrevBox.Top
		}
		if hpPrevBox.Right > up.Right {
			up.Right = hpPrevBox.Right
		}
		if hpPrevBox.Bottom > up.Bottom {
			up.Bottom = hpPrevBox.Bottom
		}
	}
	hpPrevBox = box
	pGdiFlush.Call()
	pt, sz, src := ulwPoint{x0 + up.Left, y0 + up.Top}, ulwSize{up.Right - up.Left, up.Bottom - up.Top}, ulwPoint{up.Left, up.Top}
	blend := uint32(0x01FF0000)
	pUpdateLayeredWindow.Call(hpWnd, 0, uintptr(unsafe.Pointer(&pt)), uintptr(unsafe.Pointer(&sz)), d.dc,
		uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), 2)
	if !hpShown || time.Since(hpPosAt) > time.Second { // giữ trên cùng, không đặt lại mỗi khung
		setPos(hpWnd, HWND_TOPMOST, pt.X, pt.Y, sz.W, sz.H, SWP_NOACTIVATE|SWP_SHOWWINDOW)
		hpPosAt = time.Now()
	}
	if !hpShown {
		pShowWindow.Call(hpWnd, 8) // SW_SHOWNA
		hpShown = true
	}
}

// ---- 10/12 (d): SÁT THƯƠNG NHANH — nối thẳng tới trạm chuyển tiếp trên VPS (plugin UE4SS bắt cú đánh ngay trên server) ----
// App xin "vé" ở Trạm (qua trang), rồi giữ 1 kết nối HTTP mở tới VPS; cú đánh tới là hiện ngay (thường < 0,2 giây).
// Đang nối được thì tắt cách cũ (hỏi IslePilot qua Trạm mỗi giây); mất nối thì tự quay về cách cũ.
var (
	hrMu     sync.Mutex
	hrURL    string
	hrTicket string
	hrExp    int64
	hrLive   atomic.Bool
	hrLineAt atomic.Int64 // 8.1: lúc nhận dòng gần nhất từ trạm chuyển tiếp (kể cả tín hiệu giữ nối 15 giây) — unix ms
	hrConnAt atomic.Int64 // 8.1: lúc nối trạm chuyển tiếp lần gần nhất — unix ms
	hrDownNs atomic.Int64             // 10/12 (z13): lúc mất nối trạm VPS
	hrRenew  = make(chan struct{}, 1) // 10/12 (z13): có vé mới → chuyển sang vé mới ngay
	hrAskNs  atomic.Int64             // lần xin vé gần nhất (chống xin dồn)
	hrSid    string                   // 11/12 (z26): Steam ID ghi trong vé đang dùng
)

// vpsCmd: 11/12 (z61) LÀM ĐẦY THẲNG TRÊN VPS — gọi trạm chuyển tiếp (GET /cmd?t=<vé>&w=<loại>), plugin trong server đặt chỉ số = tối đa.
// Kết quả trả về trang: window.__vnutVpsRes(id, json). Chưa có vé / trạm cũ (404) → trang tự dùng Trạm như trước.
func vpsCmd(id, w string) {
	hrMu.Lock()
	u, t, x := hrURL, hrTicket, hrExp
	hrMu.Unlock()
	res := `{"ok":false,"code":"no_relay","message":"Chưa nối trạm VPS"}`
	if t != "" && time.Now().Unix() < x-5 && strings.HasSuffix(u, "/hits") {
		cl := &http.Client{Timeout: 7 * time.Second, Transport: &http.Transport{Proxy: nil}}
		r, err := cl.Get(strings.TrimSuffix(u, "/hits") + "/cmd?t=" + url.QueryEscape(t) + "&w=" + url.QueryEscape(w))
		if err != nil {
			res = `{"ok":false,"code":"net","message":` + jsStr(err.Error()) + `}`
		} else {
			b := make([]byte, 4096)
			n, _ := io.ReadFull(r.Body, b)
			r.Body.Close()
			if r.StatusCode == 200 && json.Valid(b[:n]) {
				res = string(b[:n])
			} else {
				res = fmt.Sprintf(`{"ok":false,"code":"http","status":%d}`, r.StatusCode)
			}
		}
	}
	logf("làm đầy VPS %s: %s", w, res)
	evalApp("window.__vnutVpsRes&&window.__vnutVpsRes(" + jsStr(id) + "," + res + ")")
}

func hrSetTicket(js string) {
	var v struct {
		U string `json:"u"`
		T string `json:"t"`
		X int64  `json:"x"`
	}
	if json.Unmarshal([]byte(js), &v) != nil || v.U == "" || v.T == "" {
		return
	}
	sid := ticketSid(v.T)
	hrMu.Lock()
	changed := v.T != hrTicket
	hrURL, hrTicket, hrExp, hrSid = v.U, v.T, v.X, sid
	hrMu.Unlock()
	if changed {
		select {
		case hrRenew <- struct{}{}:
		default:
		}
	}
}

// ticketSid: Steam ID trong vé "VR1.<payload base64url>.<chữ ký>" (payload {"s":"7656…","x":hạn}); "" nếu không đọc được
func ticketSid(t string) string {
	p := strings.Split(t, ".")
	if len(p) != 3 {
		return ""
	}
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(p[1], "="))
	if err != nil {
		return ""
	}
	var v struct {
		S string `json:"s"`
	}
	if json.Unmarshal(b, &v) != nil {
		return ""
	}
	return v.S
}

// hrAcctChanged: 11/12 (z26) — đổi tài khoản Steam giữa chừng: vé VPS cũ vẫn ghi tài khoản trước → làm đầy qua VPS báo
// "không thấy khủng long", cú đánh / bản đồ của tài khoản mới không về. Bỏ vé cũ, xin vé mới ngay (thử vài lần trong ~20 giây,
// vì trang có thể chưa kịp đổi mã kích hoạt sang tài khoản mới).
func hrAcctChanged(sid string) {
	hrMu.Lock()
	old := hrSid
	if old != "" && old != sid {
		hrTicket, hrExp, hrSid = "", 0, ""
	}
	hrMu.Unlock()
	if old == "" || old == sid {
		return
	}
	logf("sát thương nhanh: tài khoản đổi %s → %s → bỏ vé VPS cũ, xin vé mới", sidTail(old), sidTail(sid))
	select { // ngắt kết nối đang dùng vé cũ
	case hrRenew <- struct{}{}:
	default:
	}
	go func() {
		for i := 0; i < 4; i++ {
			time.Sleep(time.Duration(2+i*6) * time.Second)
			hrMu.Lock()
			cur := hrSid
			hrMu.Unlock()
			if cur == sid {
				return
			}
			hrAskNs.Store(0)
			hrAsk()
		}
	}()
}

// trạm VPS coi như còn nối: đang nối, hoặc vừa mất nối chưa quá 6 giây (đang nối lại)
func hrOK() bool {
	if hrLive.Load() {
		return true
	}
	d := hrDownNs.Load()
	return d != 0 && time.Since(time.Unix(0, d)) < 6*time.Second
}

var errRenew = errors.New("đổi vé mới")

// xin vé (qua trang) — tối đa 1 lần / 10 giây
func hrAsk() {
	now := time.Now().UnixNano()
	last := hrAskNs.Load()
	if now-last < int64(10*time.Second) || !hrAskNs.CompareAndSwap(last, now) {
		return
	}
	evalApp("window.__vnutRelayTicket&&window.__vnutRelayTicket()")
}

func hpAddOne(d float64, out bool) {
	if d <= 0 {
		return
	}
	hpMu.Lock()
	hpPushLocked(d, out, time.Now())
	hrSeen = append(hrSeen, hrSeenHit{t: time.Now(), d: d, out: out})
	if len(hrSeen) > 200 {
		hrSeen = hrSeen[len(hrSeen)-150:]
	}
	hpMu.Unlock()
}

var errBadTicket = errors.New("vé bị từ chối")

func hrLoop() {
	back := 2 * time.Second
	for {
		if !(srvInWorld() && !srvLocked()) {
			time.Sleep(2 * time.Second)
			continue
		}
		hrMu.Lock()
		u, t, x := hrURL, hrTicket, hrExp
		hrMu.Unlock()
		if t == "" || time.Now().Unix() > x-30 {
			hrAsk()
			time.Sleep(time.Second)
			continue
		}
		select { // bỏ tín hiệu "vé mới" cũ trước khi nối
		case <-hrRenew:
		default:
		}
		err := hrStream(u, t, x)
		if err == errRenew { // 10/12 (z13): đã có vé mới trước khi vé cũ hết hạn → nối lại ngay, không bật cách cũ
			logf("sát thương nhanh: đổi sang vé mới")
			back = 2 * time.Second
			continue
		}
		if hrLive.Load() {
			hrDownNs.Store(time.Now().UnixNano())
		}
		hrLive.Store(false)
		if err == errBadTicket {
			hrMu.Lock()
			hrTicket = ""
			hrMu.Unlock()
		}
		if err != nil {
			logf("sát thương nhanh: %v → thử lại sau %v", err, back)
			time.Sleep(back)
			if back < 30*time.Second {
				back *= 2
			}
		} else {
			back = 2 * time.Second
		}
	}
}

func hrStream(u, t string, exp int64) error {
	cl := &http.Client{Transport: &http.Transport{
		Proxy:                 nil,
		DialContext:           (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
		ResponseHeaderTimeout: 8 * time.Second,
	}}
	resp, err := cl.Get(u + "?t=" + url.QueryEscape(t))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 403 {
		return errBadTicket
	}
	if resp.StatusCode != 200 {
		return fmt.Errorf("trạm VPS trả mã %d", resp.StatusCode)
	}
	hrLive.Store(true)
	hrConnAt.Store(time.Now().UnixMilli())
	hrLineAt.Store(time.Now().UnixMilli())
	logf("sát thương nhanh: đã nối trạm VPS")
	dog := time.AfterFunc(40*time.Second, func() { resp.Body.Close() }) // 40 giây không có gì (kể cả tín hiệu giữ nối 15 giây) → nối lại
	defer dog.Stop()
	// 10/12 (z13): còn 90 giây là vé hết hạn → xin vé mới (thử lại mỗi 10 giây); có vé mới → đóng kết nối này, nối lại ngay bằng vé mới
	var renewed atomic.Bool
	done := make(chan struct{})
	defer close(done)
	go func() {
		tk := time.NewTicker(5 * time.Second)
		defer tk.Stop()
		for {
			select {
			case <-done:
				return
			case <-hrRenew:
				renewed.Store(true)
				resp.Body.Close()
				return
			case <-tk.C:
				if time.Now().Unix() > exp-90 {
					hrAsk()
				}
			}
		}
	}()
	sc := bufio.NewScanner(resp.Body)
	n := 0
	for sc.Scan() {
		dog.Reset(40 * time.Second)
		hrLineAt.Store(time.Now().UnixMilli())
		line := sc.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		// 13/12 (z124): các tin có trường trùng tên khác kiểu với khung chung bên dưới ("n" là tên vùng) → đọc riêng
		if js := line[6:]; strings.HasPrefix(js, `{"t":"zx",`) { // relay v18: vùng tăng trưởng x8 đang mở
			zxFromRelay(js)
			continue
		} else if strings.HasPrefix(js, `{"t":"lm",`) { // relay v17: NGHI LIÊN MINH — chỉ app chủ server nhận
			lmFromRelay(js)
			continue
		} else if strings.HasPrefix(js, `{"t":"lmn",`) { // relay v17: số báo cáo liên minh 24 giờ qua (lúc nối)
			lmCountFromRelay(js)
			continue
		} else if strings.HasPrefix(js, `{"t":"dg",`) || strings.HasPrefix(js, `{"t":"dgn",`) { // z159 (relay v26): NHÓM ĐÔNG — cả server / người ở gần
			_ = js // 19/12 22:20 (chủ server): bỏ hẳn popup NHÓM ĐÔNG (đã có popup Trạm giám sát AI)
			continue
		} else if strings.HasPrefix(js, `{"t":"on",`) { // z166 (relay v27): số người đang chơi đẩy thẳng từ trạm chuyển tiếp VPS
			onFromRelay(js)
			continue
		}
		var h struct {
			T  string   `json:"t"`
			D  float64  `json:"d"`
			O  int      `json:"o"`
			K  int      `json:"k"`
			Fr *float64 `json:"fr"`
			Ex map[string]float64 `json:"ex"`
			V  *float64           `json:"v"`
			KS string   `json:"ks"`
			VS string   `json:"vs"`
			KN string   `json:"kn"`
			VN string   `json:"vn"`
			P  int      `json:"pvp"`
			N  int      `json:"n"` // 13/12 (relay v15): chuỗi hạ gục của kẻ giết (≥ 2 → popup chuỗi bên phải)
			At int64    `json:"at"` // 13/12 (relay v16): giờ khởi động lại máy chủ (unix giây)
			Wn int      `json:"w"`  // 13/12 (relay v16): hiện đếm ngược trước bao nhiêu giây
			St int64    `json:"st"` // 13/12 (relay v16): giờ máy chủ lúc gửi → chỉnh lệch đồng hồ máy
			X  *float64 `json:"x"`
			Y  *float64 `json:"y"`
			CY *float64 `json:"cy"`
			Tg string   `json:"g"` // z145 (relay v21): tag bang của mình (event "clan")
			Co string   `json:"c"` // z145: màu bang "#rrggbb"
			M  []struct {
				N string  `json:"n"`
				S string  `json:"s"`
				X float64 `json:"x"`
				Y float64 `json:"y"`
				A float64 `json:"a"`
			} `json:"m"`
		}
		if json.Unmarshal([]byte(line[6:]), &h) == nil {
			if h.T == "kf" { // 11/12: bảng tin hạ gục đọc thẳng từ plugin trên server
				kind := "env"
				if h.P == 1 {
					kind = "pvp"
				}
				killAddSrc([]kpData{{Kind: kind, Victim: h.VN, VSp: h.VS, Killer: h.KN, KSp: h.KS, Ks: h.N}}, "máy chủ đẩy thẳng (tức thì)")
				continue
			}
			if h.T == "rs" { // 13/12 (relay v16): máy chủ sắp tự khởi động lại → popup đếm ngược
				rsRelaySet(h.At, h.Wn, h.St)
				continue
			}
			if h.T == "clan" { // z145 (relay v21): vị trí thành viên CÙNG BANG đang trong game
				m := make([]mmMate, 0, len(h.M))
				for _, t := range h.M {
					m = append(m, mmMate{N: t.N, S: t.S, X: t.X, Y: t.Y, A: t.A})
				}
				mmSetClan(m, h.Tg, h.Co)
				continue
			}
			if h.T == "team" { // 11/12 (v11): vị trí đồng đội cùng nhóm
				m := make([]mmMate, 0, len(h.M))
				for _, t := range h.M {
					m = append(m, mmMate{N: t.N, S: t.S, X: t.X, Y: t.Y, A: t.A})
				}
				mmSetTeam(m)
				continue
			}
						if h.T == "pos" { // 11/12 (v11): vị trí + hướng camera thời gian thực của chính mình (plugin trên máy chủ, 4 lần/giây)
				if h.X != nil && h.Y != nil {
					cy, has := -999.0, false
					if h.CY != nil && *h.CY > -900 {
						cy, has = *h.CY, true
					}
					mmLive(*h.X, *h.Y, cy, has)
					parkPos(*h.X, *h.Y) // z202: đang chờ cất kho mà di chuyển → huỷ
					zxPos(*h.X, *h.Y) // z124: vào / ra vùng tăng trưởng x8
					if t := time.Now(); t.Sub(lifePosAt) >= 3*time.Second { // z49: quãng đường đã đi của đời này (3 giây / lần)
						lifePosAt = t
						go evalApp(fmt.Sprintf("window.__vnutLife&&window.__vnutLife('pos',%g,%g)", *h.X, *h.Y))
					}
				}
				continue
			}
						if h.T == "tod" && h.V != nil { // v9: giờ trong game đọc thẳng từ máy chủ
				go evalApp(fmt.Sprintf("window.__vnutTod={v:%g,at:Date.now()};try{window.__vnutIslLoad&&window.__vnutIslLoad()}catch(e){}", *h.V))
				continue
			}
			if h.T == "st" { // 10/12 (z14): tình trạng gãy xương (plugin trên server đọc thẳng)
				if len(h.Ex) > 0 {
					hsSetFrReg(h.Ex) // z58: gãy theo vùng (cổ / thân / chân) — đặt trước để lần vẽ kế tiếp có đủ
				}
				hsSetFr(h.Fr)
				if len(h.Ex) > 0 {
					bhEx(h.Ex) // z37: hồi sức săn mồi (T-Rex cắn Triceratops)
				}
				if len(h.Ex) > 0 { // v9: chảy máu / tốc độ / sát thương cắn... → bảng Thông tin
					if b, e := json.Marshal(hsFrEffEx(h.Ex)); e == nil { // z61: fh/fb/fl đã lọc (mất độ bền chưa gãy = lành)
						go evalApp("window.__vnutEx={v:" + string(b) + ",at:Date.now()}")
					}
				}
				continue
			}
			hpAddOne(h.D, h.O == 1)
			if h.O == 0 && h.D > 0 { // 19/12: bị đánh trong lúc chờ cất kho → huỷ
				parkHurt(h.D)
			}
			if h.P == 1 && h.D > 0 { // z60: trạm VPS báo cú đánh giữa 2 người chơi → khoá combat ngay
				go evalApp(fmt.Sprintf("window.__vnutPvpNow&&window.__vnutPvpNow({d:%g,o:%t,src:'VPS'})", h.D, h.O == 1))
			}
			if h.O == 1 && h.K == 1 { // z25: cú này giết chết con mồi → khung hạ sát giữa màn hình
				ksKill()
				go evalApp(fmt.Sprintf("window.__vnutLife&&window.__vnutLife('kill',%d)", h.P)) // z49: đếm hạ gục / động vật hoang dã của đời này
			}
			if h.O == 0 && h.K == 1 { // z28: mình bị giết → trợ lý AI nói 1 câu
				ksSayDie()
				go evalApp("window.__vnutLife&&window.__vnutLife('die',0)") // z49: hết đời này
			}
			n++
			if n <= 3 || n%100 == 0 {
				logf("sát thương nhanh: cú thứ %d (%.0f, %s)", n, h.D, map[bool]string{true: "mình gây", false: "mình nhận"}[h.O == 1])
			}
		}
	}
	if renewed.Load() {
		return errRenew
	}
	return errors.New("trạm VPS đóng kết nối")
}

var lifePosAt time.Time // z49
