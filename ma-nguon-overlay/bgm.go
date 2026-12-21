package main

// z196 (14/12, chủ server): NHẠC NỀN MỤC BANG HỘI — mở mục Bang hội (app đang hiện) → phát đoạn nhạc "Dragon Clan" (Battle Realms, 1 phút 12 giây, chủ server cắt sẵn),
// âm lượng mặc định 15% (người chơi tự kéo lên tới 100%, thấp nhất 10%), to dần trong ~0,8 giây. Rời mục Bang hội / ẩn app → nhỏ dần rồi tạm dừng; lần sau mở lại phát tiếp từ chỗ đang dở,
// hết bài thì tự phát lại từ đầu. Trang báo bằng lệnh "bgm" (tab.js). File nhạc nằm sẵn trong app, lần đầu chép ra thư mục dữ liệu.

import (
	_ "embed"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"time"
)

//go:embed bgm/banghoi.mp3
var bgmBangHoi []byte

// z199: âm lượng người chơi chỉnh trong mục Bang hội (10–100%, mặc định 15% từ z200, thấp nhất 10% — không tắt hẳn được)
type bgmReq struct {
	on  bool
	vol int // MCI 0–1000
}

var bgmCh = make(chan bgmReq, 8)

func bgmSet(on bool, pct int) {
	if pct <= 0 {
		pct = 15 // z200: mặc định 15% (chủ server 14/12 16:57)
	}
	if pct < 10 {
		pct = 10
	}
	if pct > 100 {
		pct = 100
	}
	select {
	case bgmCh <- bgmReq{on, pct * 10}:
	default:
	}
}

func init() { go bgmLoop() }

func bgmLoop() {
	runtime.LockOSThread() // lệnh MCI phải cùng một luồng với lúc mở file
	open, playing, failed := false, false, false
	vol, target := 0, 0
	var tick <-chan time.Time
	var tk *time.Ticker
	startTick := func() {
		if tk == nil {
			tk = time.NewTicker(40 * time.Millisecond)
			tick = tk.C
		}
	}
	stopTick := func() {
		if tk != nil {
			tk.Stop()
			tk, tick = nil, nil
		}
	}
	for {
		select {
		case rq := <-bgmCh:
		drain:
			for {
				select {
				case rq = <-bgmCh:
				default:
					break drain
				}
			}
			on := rq.on
			if !on {
				target = 0
				if playing {
					startTick()
				}
				continue
			}
			target = rq.vol
			if !open && !failed {
				f := bgmFile()
				if f == "" {
					failed = true
					continue
				}
				if r := mci(`open "` + f + `" type mpegvideo alias vnutbgm`); r != 0 {
					failed = true
					logf("nhạc bang hội: không mở được file nhạc (mci %d)", r)
					continue
				}
				open = true
			}
			if open && !playing {
				mci("setaudio vnutbgm volume to " + strconv.Itoa(vol))
				mci("play vnutbgm repeat") // đang tạm dừng → phát tiếp từ chỗ dở
				playing = true
				logf("nhạc bang hội: phát (mở mục Bang hội)")
			}
			startTick()
		case <-tick:
			step := 25 // to dần ~0,8 giây cho 50%
			if target < vol {
				step = 40 // nhỏ dần nhanh hơn (~0,5 giây)
			}
			switch {
			case vol < target:
				vol = min(target, vol+step)
			case vol > target:
				vol = max(target, vol-step)
			}
			if open {
				mci("setaudio vnutbgm volume to " + strconv.Itoa(vol))
			}
			if vol == target {
				if target == 0 && playing {
					mci("pause vnutbgm")
					playing = false
					logf("nhạc bang hội: tạm dừng (rời mục Bang hội)")
				}
				stopTick()
			}
		}
	}
}

// bgmFile: chép file nhạc ra thư mục dữ liệu app (1 lần) — MCI chỉ phát được file trên ổ đĩa
func bgmFile() string {
	if baseDir == "" || len(bgmBangHoi) == 0 {
		return ""
	}
	dir := filepath.Join(baseDir, "bgm")
	f := filepath.Join(dir, "banghoi.mp3")
	if st, err := os.Stat(f); err != nil || st.Size() != int64(len(bgmBangHoi)) {
		os.MkdirAll(dir, 0o755)
		if err := os.WriteFile(f, bgmBangHoi, 0o644); err != nil {
			logf("nhạc bang hội: không chép được file nhạc: %v", err)
			return ""
		}
	}
	return f
}
