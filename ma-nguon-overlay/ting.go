package main

import (
	_ "embed"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"unsafe"
)

// 7.9.168: tiếng "ting" khi mở / đóng app bằng TAB — phát thẳng từ app (Windows), không chờ trang web hiện lên nên không trễ.
// Âm thanh dựng lại từ tiếng "tab" của giao diện your-server.example.com.

//go:embed ting.wav
var tingWav []byte

// 7.9.186: tiếng pop-up đã bỏ theo yêu cầu; vẫn nhớ nút GIỌNG NÓI (lệnh "snd") để dùng sau
var sndOff atomic.Bool

var (
	winmm         = syscall.NewLazyDLL("winmm.dll")
	procPlaySound = winmm.NewProc("PlaySoundW")
)

func playTing() {
	if len(tingWav) == 0 {
		return
	}
	const sndAsync, sndNoDefault, sndMemory = 0x0001, 0x0002, 0x0004
	procPlaySound.Call(uintptr(unsafe.Pointer(&tingWav[0])), 0, sndAsync|sndNoDefault|sndMemory)
}

// 6/12: giọng nói khi popup "ĐANG MỞ ỨNG DỤNG" hiện lên — mỗi máy chỉ phát tối đa 5 lần mở app đầu tiên
//
//go:embed splash.wav
var splashWav []byte

func playSplashVoice() {
	if len(splashWav) == 0 {
		return
	}
	f := filepath.Join(baseDir, "splash_voice.txt")
	n := 0
	if b, err := os.ReadFile(f); err == nil {
		n, _ = strconv.Atoi(strings.TrimSpace(string(b)))
	}
	if n >= 5 {
		return
	}
	os.WriteFile(f, []byte(strconv.Itoa(n+1)), 0644)
	const sndAsync, sndNoDefault, sndMemory = 0x0001, 0x0002, 0x0004
	vol := voiceVolNow()
	if vol <= 0 {
		return
	}
	w := wavScale(splashWav, vol) // 7/12: theo thanh GIỌNG TRỢ LÝ AI
	splashPlaying = w
	procPlaySound.Call(uintptr(unsafe.Pointer(&w[0])), 0, sndAsync|sndNoDefault|sndMemory)
	logf("giọng mở app: lần %d/5", n+1)
}

// giữ bộ nhớ âm thanh đang phát (PlaySound đọc thẳng từ bộ nhớ này)
var splashPlaying []byte

// wavScale: bản sao WAV PCM 16-bit với âm lượng vol% (100 = giữ nguyên)
func wavScale(b []byte, vol int) []byte {
	if vol >= 100 || len(b) < 44 || string(b[0:4]) != "RIFF" {
		return b
	}
	out := append([]byte(nil), b...)
	bits := 16
	for i := 12; i+8 <= len(out); {
		id, n := string(out[i:i+4]), int(uint32(out[i+4])|uint32(out[i+5])<<8|uint32(out[i+6])<<16|uint32(out[i+7])<<24)
		d := i + 8
		if id == "fmt " && d+16 <= len(out) {
			bits = int(out[d+14]) | int(out[d+15])<<8
		}
		if id == "data" {
			if bits != 16 {
				return b
			}
			end := d + n
			if end > len(out) {
				end = len(out)
			}
			for j := d; j+1 < end; j += 2 {
				v := int32(int16(uint16(out[j]) | uint16(out[j+1])<<8))
				v = v * int32(vol) / 100
				out[j], out[j+1] = byte(uint16(v)), byte(uint16(v)>>8)
			}
			return out
		}
		i = d + n + n&1
	}
	return b
}
