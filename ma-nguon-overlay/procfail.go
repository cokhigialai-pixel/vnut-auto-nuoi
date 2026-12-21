package main

// z79 (12/12): XỬ LÝ SỰ KIỆN "ProcessFailed" CỦA WEBVIEW2 THEO ĐÚNG LOẠI LỖI.
//
// Trước đây: bất cứ tiến trình con nào của WebView2 có chuyện — tiến trình đồ hoạ (GPU) tự khởi động lại khi card đồ hoạ quá tải,
// tiến trình âm thanh / mạng chết, hay chỉ là trang "chậm phản hồi" vì máy đang bận chạy game (sự kiện này lặp lại vài giây / lần) —
// app đều TẢI LẠI CẢ TRANG APP. Người chơi thấy: mở app lên thì app tự tắt rồi hiện lại như tải lại website.
//
// Theo tài liệu WebView2 chỉ có 2 loại app phải tự xử lý:
//   0 = trình duyệt nền chết hẳn  → mọi khung của app đã đóng, phải dựng lại (app tự mở lại, giữ Tự động nuôi);
//   1 = tiến trình vẽ của CHÍNH khung đó chết → tải lại riêng khung đó.
// Các loại còn lại (2 chậm phản hồi, 3 khung con, 4 phụ trợ, 5 sandbox, 6 GPU, 7–9) WebView2 tự hồi phục → chỉ ghi nhật ký.

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"
)

var pfKinds = [...]string{"trình duyệt nền chết", "tiến trình vẽ trang chết", "trang chậm phản hồi", "tiến trình vẽ khung con chết",
	"tiến trình phụ trợ (âm thanh / mạng…) chết", "tiến trình sandbox chết", "tiến trình đồ hoạ (GPU) chết", "plugin chết", "plugin broker chết", "tiến trình khác chết"}
var pfReasons = [...]string{"không rõ", "không phản hồi", "bị tắt", "lỗi (crash)", "không khởi động được", "hết bộ nhớ", "hồ sơ bị xoá"}

type pfInfo struct {
	kind, reason, exit int32
	desc               string
	ext                bool // có thông tin mở rộng (lý do, mã thoát)
}

func (i pfInfo) String() string {
	k := fmt.Sprintf("loại %d", i.kind)
	if i.kind >= 0 && int(i.kind) < len(pfKinds) {
		k = pfKinds[i.kind]
	}
	if !i.ext {
		return k
	}
	r := fmt.Sprintf("lý do %d", i.reason)
	if i.reason >= 0 && int(i.reason) < len(pfReasons) {
		r = pfReasons[i.reason]
	}
	s := fmt.Sprintf("%s · %s · mã thoát %d (0x%08X)", k, r, i.exit, uint32(i.exit))
	if i.desc != "" {
		s += " · " + i.desc
	}
	return s
}

// pfRead: đọc loại lỗi (+ lý do, mã thoát nếu WebView2 đủ mới) từ tham số sự kiện.
func pfRead(args uintptr) pfInfo {
	i := pfInfo{kind: -1}
	if args == 0 {
		return i
	}
	comCall(args, 3, uintptr(unsafe.Pointer(&i.kind))) // get_ProcessFailedKind
	// ICoreWebView2ProcessFailedEventArgs2 {4dab9422-46fa-4c3e-a5d2-41d2071d3680}: 4 get_Reason · 5 get_ExitCode · 6 get_ProcessDescription
	iid := [16]byte{0x22, 0x94, 0xab, 0x4d, 0xfa, 0x46, 0x3e, 0x4c, 0xa5, 0xd2, 0x41, 0xd2, 0x07, 0x1d, 0x36, 0x80}
	var a2 uintptr
	if hr := comCall(args, 0, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&a2))); int32(hr) >= 0 && a2 != 0 {
		i.ext = true
		comCall(a2, 4, uintptr(unsafe.Pointer(&i.reason)))
		comCall(a2, 5, uintptr(unsafe.Pointer(&i.exit)))
		var p uintptr
		if hr := comCall(a2, 6, uintptr(unsafe.Pointer(&p))); int32(hr) >= 0 && p != 0 {
			i.desc = wstrFree(p)
		}
		comCall(a2, 2) // Release
	}
	return i
}

var (
	pfMu      sync.Mutex
	pfLogKey  string
	pfLogAt   time.Time
	pfSlowN   int // số lần "chậm phản hồi" liên tiếp (chỉ ghi nhật ký thưa)
	pfSlowAt  time.Time
	pfCount   [10]atomic.Int32 // đếm theo loại (ghi vào nhật ký lúc tự test / lúc thoát)
	pfDeadOne atomic.Bool
)

// pfLog: cùng một lỗi được báo cho MỌI khung (app, kho, ngoại hình, voice…) → chỉ ghi 1 dòng.
func pfLog(name string, i pfInfo) {
	pfMu.Lock()
	defer pfMu.Unlock()
	now := time.Now()
	if i.kind == 2 { // chậm phản hồi: lặp vài giây / lần tới khi hết → ghi lần đầu rồi 30 giây / lần
		if now.Sub(pfSlowAt) > 60*time.Second {
			pfSlowN = 0
		}
		pfSlowN++
		if pfSlowN > 1 && now.Sub(pfLogAt) < 30*time.Second {
			pfSlowAt = now
			return
		}
		pfSlowAt = now
		pfLogAt = now
		logf("webview[%s]: %s (lần %d) — máy đang bận, KHÔNG tải lại trang, chờ trang tự chạy tiếp", name, i, pfSlowN)
		return
	}
	k := i.String()
	if k == pfLogKey && now.Sub(pfLogAt) < 3*time.Second {
		return
	}
	pfLogKey, pfLogAt = k, now
	switch i.kind {
	case 0:
		logf("webview: %s → mọi khung của app đã đóng, app tự mở lại", i)
	case 1:
		logf("webview[%s]: %s → tải lại riêng khung này", name, i)
	default:
		logf("webview: %s → WebView2 tự hồi phục, app KHÔNG tải lại trang", i)
	}
}

// pfHandler: tạo bộ nhận sự kiện cho 1 khung. reload = việc làm (trên luồng giao diện) khi tiến trình vẽ của chính khung đó chết;
// dead = việc làm khi trình duyệt nền chết hẳn (nil = app overlay tự mở lại).
func pfHandler(name string, reload func(), dead func()) uintptr {
	var recent []time.Time // các lần tải lại gần đây → chặn vòng lặp tải lại
	return newHandler(false, func(sender, args uintptr) uintptr {
		i := pfRead(args)
		if i.kind >= 0 && int(i.kind) < len(pfCount) {
			pfCount[i.kind].Add(1)
		}
		pfLog(name, i)
		if i.kind == 6 { // tiến trình đồ hoạ vừa chết → vài giây sau hỏi lại xem app còn được vẽ bằng card đồ hoạ không
			gpuProbe("sau khi tiến trình đồ hoạ chết", 8*time.Second)
		}
		switch i.kind {
		case 0:
			if dead != nil {
				if pfDeadOne.CompareAndSwap(false, true) {
					go func() { time.Sleep(300 * time.Millisecond); onUI(dead) }()
				}
			} else if pfDeadOne.CompareAndSwap(false, true) {
				go func() {
					time.Sleep(600 * time.Millisecond)
					if !selfRestart("trình duyệt nền của app chết", "--after-crash") {
						pfDeadOne.Store(false)
					}
				}()
			}
		case 1:
			now := time.Now()
			keep := recent[:0]
			for _, t := range recent {
				if now.Sub(t) < 2*time.Minute {
					keep = append(keep, t)
				}
			}
			recent = keep
			if len(recent) >= 3 {
				logf("webview[%s]: đã tải lại 3 lần trong 2 phút → thôi không tải lại nữa (tránh vòng lặp)", name)
				return 0
			}
			recent = append(recent, now)
			if reload != nil {
				go func() { // không làm việc nặng ngay trong bộ nhận sự kiện
					time.Sleep(250 * time.Millisecond)
					onUI(reload)
				}()
			}
		}
		return 0
	})
}

// pfWatch: gắn bộ nhận ProcessFailed cho 1 khung (ICoreWebView2 vtable 25 = add_ProcessFailed).
func pfWatch(view uintptr, name string, reload func()) { pfWatchX(view, name, reload, nil) }

func pfWatchX(view uintptr, name string, reload, dead func()) {
	if view == 0 {
		return
	}
	pfViews.Add(1)
	var tok [8]byte
	comCall(view, 25, pfHandler(name, reload, dead), uintptr(unsafe.Pointer(&tok[0])))
}

// pageReboot: trang app vừa tải lại trong lúc app đang chạy (tiến trình vẽ chết → tải lại) → báo lại ngay các trạng thái
// mà app chỉ gửi khi có thay đổi: app đang mở (TAB), đang ở server nào, tài khoản đang chơi.
var wvReloadAt atomic.Int64 // lúc app chủ động tải lại trang chính (0 = không)

func pageReboot() {
	at := wvReloadAt.Swap(0)
	if at == 0 {
		return
	}
	logf("webview[app]: trang đã tải lại xong sau %s → gửi lại trạng thái (app đang mở: %v)", time.Since(time.Unix(0, at)).Round(10*time.Millisecond), tabIsOn())
	srvNotify()
	gameSidNotify()
	// trang vừa khởi động tự đặt mình về trạng thái "đang ẩn" ở cuối lúc nạp → báo lại "đang mở" SAU đó (2 lần cho chắc; lệnh chỉ làm khi lệch)
	go func() {
		for _, d := range []time.Duration{500, 2000} {
			time.Sleep(d * time.Millisecond)
			evalApp(fmt.Sprintf("window.__vnutTabSync&&window.__vnutTabSync(%v)", tabIsOn()))
		}
	}()
}

/* ---------- App đang vẽ bằng card đồ hoạ hay bằng CPU ----------
 * Tiến trình đồ hoạ của WebView2 chết nhiều lần liên tiếp thì WebView2 tự chuyển sang vẽ bằng CPU cho tới khi app mở lại
 * (app sẽ chậm hẳn, ăn CPU của game). App hỏi trang tên bộ vẽ lúc khởi động và sau mỗi lần tiến trình đồ hoạ chết → ghi vào
 * nhật ký, để có người báo "app lag" thì nhìn nhật ký biết ngay có phải do máy đã rơi về vẽ bằng CPU không. Chỉ ghi nhật ký. */

var (
	gpuSoft    atomic.Bool  // lần hỏi gần nhất: đang vẽ bằng CPU
	gpuProbeAt atomic.Int64 // lần hỏi gần nhất (chống hỏi dồn)
)

// gpuProbe: hỏi trang (sau delay) app đang vẽ bằng gì. Tối đa 1 lần / 20 giây.
func gpuProbe(tag string, delay time.Duration) {
	now := time.Now().UnixNano()
	if last := gpuProbeAt.Load(); now-last < int64(20*time.Second) || !gpuProbeAt.CompareAndSwap(last, now) {
		return
	}
	go func() {
		time.Sleep(delay)
		evalApp("window.__vnutGpuProbe&&window.__vnutGpuProbe(" + jsStr(tag) + ")")
	}()
}

func gpuProbeResult(msg string) {
	p := strings.SplitN(msg, "|", 3)
	if len(p) < 3 {
		return
	}
	soft := p[0] == "1"
	gpuSoft.Store(soft)
	mode := "card đồ hoạ (bình thường)"
	if soft {
		mode = "CPU — KHÔNG có tăng tốc đồ hoạ, app sẽ chậm cho tới khi mở lại"
	}
	logf("đồ hoạ của app [%s]: %s · vẽ bằng %s · tiến trình đồ hoạ đã chết %d lần từ lúc mở app", p[1], p[2], mode, pfCount[6].Load()/int32(max(1, pfViews.Load())))
}

var pfViews atomic.Int32 // số khung đang nhận sự kiện (1 lỗi GPU được báo cho mọi khung → chia ra số lần thật)
