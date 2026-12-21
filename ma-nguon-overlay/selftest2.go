package main

// z79: TỰ TEST VÒNG ĐỜI APP — thả selftest.txt với nội dung "life:<việc>" (xem selfLife). Dùng để kiểm tra THẬT trên máy:
//   life:state   ghi trạng thái (Tự động nuôi bật / tắt, trang chạy được bao lâu, số lỗi WebView2 theo loại)
//   life:gpu     làm chết tiến trình đồ hoạ (GPU) của WebView2 → trang app KHÔNG được tải lại (life:gpu3 = 3 lần liên tiếp)
//   life:slow    cho trang app đứng 35 giây + gửi chuột liên tục → WebView2 báo "chậm phản hồi" → KHÔNG được tải lại
//   life:render  làm chết tiến trình vẽ của trang app → app tải lại riêng trang, Tự động nuôi giữ nguyên, app đang mở vẫn mở
//   life:all     gpu → slow → render lần lượt
//   life:update  app tự mở lại y như lúc tự cập nhật xong → Tự động nuôi phải tự bật lại
//   life:panic   gây lỗi thật làm app tắt đột ngột → crash.txt có ghi; trình theo dõi mở lại app (khi game đang chạy) → tự bật lại
//   life:kill    app tắt ngang không để lại dấu thoát (như bị tắt bằng Task Manager)
// Chỉ chạy khi có tệp selftest.txt do người hỗ trợ thả vào; người chơi bình thường không bao giờ gặp.

import (
	"os"
	"strings"
	"time"
)

func selfLifeState(tag string) {
	n := ""
	for k := range pfCount {
		if c := pfCount[k].Load(); c > 0 {
			n += " · " + pfKinds[k] + " ×" + itoa(int(c))
		}
	}
	if n == "" {
		n = " · chưa có lỗi WebView2 nào"
	}
	logf("selftest: [%s] app chạy được %s%s", tag, time.Since(started).Round(time.Second), n)
	evalApp("window.__vnutLifeState&&window.__vnutLifeState(" + jsStr(tag) + ")")
	gpuProbeAt.Store(0)
	gpuProbe(tag, 0)
}

// selfPokeMouse: gửi tin nhắn chuột tới cửa sổ con của WebView2 (không động vào con trỏ thật) → trang có việc phải trả lời
func selfPokeMouse(n int) {
	h := findAppWindow()
	if h == 0 {
		return
	}
	var kids []uintptr
	childMu.Lock()
	childFn = func(c uintptr) bool {
		if cn := className(c); strings.HasPrefix(cn, "Chrome_WidgetWin") || cn == "Chrome_RenderWidgetHostHWND" {
			kids = append(kids, c)
		}
		return true
	}
	pEnumChildWindows.Call(h, childCB, 0)
	childFn = nil
	childMu.Unlock()
	x, y := uintptr(200+(n%40)*5), uintptr(200+(n%30)*5)
	for _, c := range kids {
		pPostMessageW.Call(c, 0x0200, 0, y<<16|x) // WM_MOUSEMOVE
	}
}

func selfLife(plan string) bool {
	if !strings.HasPrefix(plan, "life:") {
		return false
	}
	what := strings.TrimPrefix(plan, "life:")
	logf("selftest: VÒNG ĐỜI — %s", what)
	gpu := func() {
		selfLifeState("trước khi GPU chết")
		evalApp("window.__vnutLifeMark=Date.now()")
		time.Sleep(500 * time.Millisecond)
		go func() {
			if _, err := wvSend("Browser.crashGpuProcess", nil); err != nil {
				logf("selftest: lệnh làm chết GPU: %v", err)
			}
		}()
		time.Sleep(6 * time.Second)
		evalApp("(function(){try{window.vnutHost(JSON.stringify({cmd:'jslog',msg:'selftest: sau khi GPU chết — trang ' + (window.__vnutLifeMark ? 'KHÔNG tải lại (ĐÚNG)' : 'ĐÃ TẢI LẠI (SAI)')}))}catch(e){}})()")
		time.Sleep(700 * time.Millisecond)
		selfLifeState("sau khi GPU chết")
	}
	slow := func() {
		selfLifeState("trước khi trang đứng 35 giây")
		evalApp("window.__vnutLifeMark=Date.now();setTimeout(function(){var t=Date.now()+35000;while(Date.now()<t){}},300)")
		t0 := time.Now()
		for i := 0; time.Since(t0) < 41*time.Second; i++ {
			selfPokeMouse(i)
			time.Sleep(300 * time.Millisecond)
		}
		evalApp("(function(){try{window.vnutHost(JSON.stringify({cmd:'jslog',msg:'selftest: sau khi trang đứng 35 giây — trang ' + (window.__vnutLifeMark ? 'KHÔNG tải lại (ĐÚNG)' : 'ĐÃ TẢI LẠI (SAI)')}))}catch(e){}})()")
		time.Sleep(700 * time.Millisecond)
		selfLifeState("sau khi trang đứng")
	}
	render := func() {
		if !tabIsOn() {
			logf("selftest: app đang ẩn → mở như bấm TAB (để xem tải lại xong app có còn mở không)")
			tabPress()
			time.Sleep(1500 * time.Millisecond)
		}
		selfLifeState("trước khi tiến trình vẽ chết")
		selfShot("truoc-khi-ve-chet")
		go func() { _, _ = wvSend("Page.crash", nil) }()
		for _, d := range []time.Duration{400, 600, 1000, 2000, 4000} {
			time.Sleep(d * time.Millisecond)
			selfShot("ve-chet-sau-" + itoa(int(d)) + "ms")
		}
		selfLifeState("sau khi tiến trình vẽ chết 8 giây")
		selfShot("ve-chet-xong")
		time.Sleep(700 * time.Millisecond)
		logf("selftest: app %s sau khi tải lại trang", map[bool]string{true: "VẪN ĐANG MỞ", false: "đã đóng"}[tabIsOn()])
	}
	switch what {
	case "state":
		selfLifeState("trạng thái")
	case "gpu":
		gpu()
	case "gpu3": // 3 lần liên tiếp → xem WebView2 có rơi về vẽ bằng CPU không (dòng "đồ hoạ của app …" trong nhật ký)
		for i := 0; i < 3; i++ {
			gpu()
			time.Sleep(18 * time.Second)
		}
	case "slow":
		slow()
	case "render":
		render()
	case "all":
		gpu()
		time.Sleep(2 * time.Second)
		slow()
		time.Sleep(2 * time.Second)
		render()
	case "update":
		selfLifeState("trước khi mở lại kiểu cập nhật")
		time.Sleep(1200 * time.Millisecond)
		selfRestart("tự test: mở lại kiểu cập nhật", "--after-update")
	case "panic":
		selfLifeState("trước khi gây lỗi tắt đột ngột")
		time.Sleep(1200 * time.Millisecond)
		logf("selftest: gây lỗi thật → app sẽ tắt đột ngột")
		go func() {
			var m map[string]int
			m["cố ý"] = 1 // ghi vào bảng chưa tạo → Go báo lỗi và tắt cả app (giống một lỗi lập trình thật)
		}()
	case "kill":
		selfLifeState("trước khi tắt ngang")
		time.Sleep(1200 * time.Millisecond)
		logf("selftest: tắt ngang (không ghi dấu thoát)")
		os.Exit(7)
	default:
		logf("selftest: không biết việc %q", what)
	}
	logf("selftest: VÒNG ĐỜI — xong %s", what)
	return true
}
