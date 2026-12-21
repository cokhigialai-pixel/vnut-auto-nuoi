package main

// z331 (20/12, chủ server): hiện "Việt Nam Ultra" trên hồ sơ Discord của người chơi đang mở app
// (logo + dòng trạng thái + loài đang nuôi · % + đồng hồ + nút vào Discord server).
// Nói chuyện với ứng dụng Discord đang chạy trên máy qua đường ống nội bộ discord-ipc-0…9. Không có Discord thì thôi, không báo lỗi.

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	drpcAppID  = "0" // mã ứng dụng "Việt Nam Ultra" trên trang nhà phát triển Discord — trống = tắt chức năng
	drpcInvite = "https://discord.gg/your-invite"
)

var (
	drpcMu    sync.Mutex
	drpcOff   bool // người chơi tắt trong trang Cài đặt
	drpcSp    string
	drpcG     = -1.0
	drpcDirty = true
	drpcStart = time.Now().Unix()
)

// trang báo loài + % (msg "Tyrannosaurus|72.4"; rỗng = chưa có khủng long)
func drpcSet(msg string) {
	sp, g := "", -1.0
	if i := strings.LastIndex(msg, "|"); i > 0 {
		sp = strings.TrimSpace(msg[:i])
		fmt.Sscanf(msg[i+1:], "%g", &g)
	}
	if len([]rune(sp)) > 40 {
		sp = string([]rune(sp)[:40])
	}
	drpcMu.Lock()
	if sp != drpcSp || int(g) != int(drpcG) {
		drpcSp, drpcG, drpcDirty = sp, g, true
	}
	drpcMu.Unlock()
}

func drpcEnable(on bool) {
	drpcMu.Lock()
	if drpcOff == on {
		drpcOff, drpcDirty = !on, true
	}
	drpcMu.Unlock()
}

func drpcSend(f *os.File, op uint32, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	h := make([]byte, 8)
	binary.LittleEndian.PutUint32(h[0:], op)
	binary.LittleEndian.PutUint32(h[4:], uint32(len(b)))
	_, err = f.Write(append(h, b...))
	return err
}

func drpcOpen() *os.File {
	for i := 0; i < 10; i++ {
		if f, err := os.OpenFile(fmt.Sprintf(`\\.\pipe\discord-ipc-%d`, i), os.O_RDWR, 0); err == nil {
			return f
		}
	}
	return nil
}

func drpcActivity() any {
	drpcMu.Lock()
	sp, g, off := drpcSp, drpcG, drpcOff
	drpcMu.Unlock()
	if off {
		return nil
	}
	// z338 (20/12, chủ server chọn kiểu 5): dòng 1 = số người đang chơi · dòng 2 = loài + % · dòng cuối = "Đang sử dụng tự động nuôi khủng long" (chữ gắn với hình logo — Discord hiện làm dòng thứ 3)
	tag := Tf("Đang sử dụng tự động nuôi khủng long", "Using dino Auto-Grow") // 20/12: thẻ Discord theo ngôn ngữ app
	a := map[string]any{
		"timestamps": map[string]any{"start": drpcStart},
		"assets":     map[string]any{"large_image": "logo", "large_text": tag},
		"buttons":    []map[string]string{{"label": Tf("Vào Discord server", "Join Discord server"), "url": drpcInvite}, {"label": Tf("Truy cập website", "Visit website"), "url": "https://your-server.example.com"}},
	}
	l1, l2 := "", ""
	if n := drpcPlayers(); n >= 0 {
		l1 = fmt.Sprintf(Tf("👥 %d người đang chơi", "👥 %d players online"), n)
	}
	l2 = Tf("🦖 Đang tự động nuôi khủng long", "🦖 Auto-growing dino") // z339 (chủ server): dòng 2 không còn tên loài + %, thay bằng câu này (giữ hình khủng long)
	_, _ = sp, g
	if l1 == "" { // chưa biết số người chơi → không để trống dòng đầu
		l1, l2 = l2, ""
	}
	if l1 != "" {
		a["details"] = l1
	}
	if l2 != "" {
		a["state"] = l2
	}
	return a
}

// đọc 1 câu trả lời của Discord (8 byte đầu = loại + độ dài, rồi tới nội dung)
func drpcRead(f *os.File) (string, error) {
	h := make([]byte, 8)
	if _, err := io.ReadFull(f, h); err != nil {
		return "", err
	}
	n := binary.LittleEndian.Uint32(h[4:])
	if n > 1<<20 {
		return "", fmt.Errorf("trả lời quá dài")
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(f, b); err != nil {
		return "", err
	}
	return string(b), nil
}

func drpcCut(s string) string {
	if r := []rune(s); len(r) > 220 {
		return string(r[:220])
	}
	return s
}

// z332: gửi xong mới đọc trả lời, lần lượt từng bước — bản z331 vừa đọc vừa ghi cùng lúc trên 1 đường ống nên Windows giữ lệnh ghi lại, Discord không nhận được gì
func drpcLoop() {
	if drpcAppID == "" {
		return
	}
	go drpcOutLoop()
	said := ""
	say := func(m string) {
		if m != said {
			said = m
			logf("Discord: %s", m)
		}
	}
	for {
		f := drpcOpen()
		if f == nil {
			say("chưa thấy ứng dụng Discord đang chạy trên máy")
			time.Sleep(30 * time.Second)
			continue
		}
		err := drpcSend(f, 0, map[string]any{"v": 1, "client_id": drpcAppID})
		var hello string
		if err == nil {
			hello, err = drpcRead(f)
		}
		if err == nil && !strings.Contains(hello, "READY") {
			err = fmt.Errorf("Discord không nhận: %s", drpcCut(hello))
		}
		if err == nil {
			say("đã nối")
			n, last, lastTxt, lastPl := 0, time.Time{}, "", int64(-2)
			for err == nil {
				time.Sleep(3 * time.Second)
				drpcMu.Lock()
				d := drpcDirty
				drpcMu.Unlock()
				if pl := drpcPlayers(); pl != lastPl { // z337: số người chơi vừa có / vừa đổi → gửi lại sớm (vẫn cách lần trước ít nhất 15 giây)
					d = true
				}
				if time.Since(last) < 15*time.Second && n > 0 && lastPl < 0 && drpcPlayers() >= 0 && time.Since(last) >= 4*time.Second { // lần đầu biết số người chơi: không bắt chờ đủ 15 giây
					last = time.Time{}
				}
				if time.Since(last) < 15*time.Second || (!d && time.Since(last) < 60*time.Second) { // Discord chỉ nhận 5 lần đổi / 20 giây · 60 giây nhắc lại 1 lần để biết Discord còn mở
					continue
				}
				n++
				lastPl = drpcPlayers()
				drpcMu.Lock()
				drpcDirty = false
				drpcMu.Unlock()
				if err = drpcSend(f, 1, map[string]any{"cmd": "SET_ACTIVITY", "nonce": fmt.Sprintf("vnut-%d-%d", drpcStart, n), "args": map[string]any{"pid": os.Getpid(), "activity": drpcActivity()}}); err != nil {
					break
				}
				var ans string
				if ans, err = drpcRead(f); err != nil {
					break
				}
				last = time.Now()
				if t := drpcCut(ans); strings.Contains(ans, "\"evt\":\"ERROR\"") && t != lastTxt {
					lastTxt = t
					logf("Discord từ chối trạng thái: %s", t)
				} else if n == 1 {
					logf("Discord: đã đặt trạng thái Việt Nam Ultra")
				}
			}
		}
		if err != nil {
			say("mất nối (" + drpcCut(err.Error()) + ")")
		}
		f.Close()
		time.Sleep(20 * time.Second)
	}
}

// z340 (20/12, chủ server): chưa vào game / vừa thoát game thì app không còn nghe số người chơi → thẻ Discord mất dòng số người.
// Ngoài game: tự hỏi Trạm 2 phút / lần (1 lệnh nhẹ) để thẻ vẫn có số.
var drpcOutPl atomic.Int64

func drpcPlayers() int64 {
	if srvInWorld() {
		if n := srvPlayers.Load(); n >= 0 {
			return n
		}
	}
	if n := drpcOutPl.Load(); n > 0 {
		return n - 1
	}
	return srvPlayers.Load()
}

func drpcOutLoop() {
	cl := &http.Client{Timeout: 8 * time.Second}
	for {
		if !srvInWorld() {
			var on struct {
				Ok bool   `json:"ok"`
				N  *int64 `json:"n"`
			}
			if tramGetJSON(cl, "/v1/online", &on) == nil && on.Ok && on.N != nil && *on.N >= 0 {
				drpcOutPl.Store(*on.N + 1) // +1: 0 = chưa biết
			}
			time.Sleep(120 * time.Second)
			continue
		}
		time.Sleep(10 * time.Second)
	}
}
