package main

// 8/12: giọng nói AI (Thùy Trang · EverAI) cho các trò chơi trong tab TRÒ CHƠI.
// Trang trò chơi gửi {cmd:"gv", msg:"bc_s0,bc_x_bau_cua_nai,bc_w1_0"} → đọc lần lượt từng câu;
// lệnh mới thay lệnh cũ (câu đang đọc dừng ngay); msg rỗng = im lặng.
// Âm lượng theo thanh GIỌNG NÓI của app. Dùng kênh MCI riêng (vnutgv) nên không cắt giọng trợ lý.

import (
	"embed"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

//go:embed gvoice/*.mp3
var gvFS embed.FS

var gvCh = make(chan string, 8)

func init() { go gvLoop() }

func gvSay(keys string) {
	if langIsEN.Load() { // 20/12: tiếng Anh không có giọng AI
		return
	}
	select {
	case gvCh <- keys:
	default:
		select { // đầy → bỏ lệnh cũ nhất, giữ lệnh mới
		case <-gvCh:
		default:
		}
		select {
		case gvCh <- keys:
		default:
		}
	}
}

func gvFile(k string) string {
	if baseDir == "" || strings.ContainsAny(k, `/\.`) {
		return ""
	}
	b, err := gvFS.ReadFile("gvoice/" + k + ".mp3")
	if err != nil {
		return ""
	}
	dir := filepath.Join(baseDir, "gvoice")
	f := filepath.Join(dir, k+".mp3")
	if st, e := os.Stat(f); e != nil || st.Size() != int64(len(b)) {
		os.MkdirAll(dir, 0o755)
		if os.WriteFile(f, b, 0o644) != nil {
			return ""
		}
	}
	return f
}

func gvMode() string {
	buf := make([]uint16, 64)
	p, _ := syscall.UTF16PtrFromString("status vnutgv mode")
	r, _, _ := procMciSend.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&buf[0])), 64, 0)
	if r != 0 {
		return ""
	}
	return syscall.UTF16ToString(buf)
}

func gvLoop() {
	runtime.LockOSThread()
	open := false
	stop := func() {
		if open {
			mci("stop vnutgv")
			mci("close vnutgv")
			open = false
		}
	}
	var queue []string
	for {
		var msg string
		if len(queue) == 0 {
			msg = <-gvCh
		} else {
			select {
			case msg = <-gvCh:
			default:
				goto play
			}
		}
		// lệnh mới: bỏ hàng đợi cũ, dừng câu đang đọc
	drain:
		for {
			select {
			case msg = <-gvCh:
			default:
				break drain
			}
		}
		stop()
		queue = queue[:0]
		for _, k := range strings.Split(msg, ",") {
			if k = strings.TrimSpace(k); k != "" {
				queue = append(queue, k)
			}
		}
		continue
	play:
		{
			k := queue[0]
			queue = queue[1:]
			vol := voiceVolNow()
			f := gvFile(k)
			if f == "" || vol <= 0 {
				continue
			}
			stop()
			if r := mci(`open "` + f + `" type mpegvideo alias vnutgv`); r != 0 {
				logf("giọng trò chơi: không mở được %s (mci %d)", k, r)
				continue
			}
			open = true
			mci("setaudio vnutgv volume to " + strconv.Itoa(vol*10))
			mci("play vnutgv")
			// chờ đọc xong, nhưng có lệnh mới thì dừng ngay
			t0 := time.Now()
			for time.Since(t0) < 15*time.Second {
				select {
				case m := <-gvCh:
					gvSay(m) // đẩy lại để vòng ngoài xử lý như lệnh mới
					goto next
				case <-time.After(40 * time.Millisecond):
				}
				if md := gvMode(); md != "playing" && md != "seeking" && time.Since(t0) > 150*time.Millisecond {
					break
				}
			}
			stop()
		next:
		}
	}
}
