package main

// 9/12: TẮT TIẾNG GAME trong lúc màn che "Đang vào Viet Nam Ultra" đang hiện (không nghe tiếng chuột / phím của menu
// game khi app tự bấm). Chỉ tắt phiên âm thanh CỦA GAME trong Bộ trộn âm lượng Windows (Volume Mixer),
// không đụng âm lượng chung / Discord / nhạc. Vào hẳn trong server (hoặc màn che tắt) → bật tiếng lại đúng như cũ.

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unsafe"
)

var pCoCreateInstance = ole32.NewProc("CoCreateInstance")

type guid [16]byte

func mkGUID(s string) guid {
	s = strings.ReplaceAll(s, "-", "")
	hex := func(i int) byte {
		h := func(c byte) byte {
			switch {
			case c >= '0' && c <= '9':
				return c - '0'
			case c >= 'a' && c <= 'f':
				return c - 'a' + 10
			default:
				return c - 'A' + 10
			}
		}
		return h(s[i])<<4 | h(s[i+1])
	}
	var g guid
	// Data1 (4 byte, little-endian), Data2, Data3 (2 byte LE), Data4 (8 byte giữ nguyên)
	g[0], g[1], g[2], g[3] = hex(6), hex(4), hex(2), hex(0)
	g[4], g[5] = hex(10), hex(8)
	g[6], g[7] = hex(14), hex(12)
	for i := 0; i < 8; i++ {
		g[8+i] = hex(16 + i*2)
	}
	return g
}

var (
	clsidMMDevEnum   = mkGUID("BCDE0395-E52F-467C-8E3D-C4579291692E")
	iidMMDevEnum     = mkGUID("A95664D2-9614-4F35-A746-DE8DB63617E6")
	iidSessMgr2      = mkGUID("77AA99A0-1BD6-484F-8BC7-2C654C9A9B6F")
	iidSessCtl2      = mkGUID("BFB7FF88-7239-4FC9-8FA2-07C950BE9C6D")
	iidSimpleVolume  = mkGUID("87CE5498-68D6-44E5-9215-6DA47EF883D8")
	gmMu             sync.Mutex
	gmMuted          = map[uint32]bool{} // pid game mà app đã tắt tiếng (để bật lại đúng những cái đó)
	gmReq            = make(chan bool, 4)
	gmOnce           sync.Once
)

// gameMute(true) = tắt tiếng game (gọi lặp lại được: game mới mở chưa có phiên âm thanh → lần sau sẽ bắt được).
// gameMute(false) = bật lại những phiên app đã tắt.
func gameMute(on bool) {
	gmOnce.Do(func() { go gmThread() })
	if on {
		select {
		case gmReq <- on:
		default:
		}
		return
	}
	select { // bật tiếng lại: không được rơi lệnh
	case gmReq <- on:
	case <-time.After(3 * time.Second):
	}
}

func gmMark() string { return filepath.Join(baseDir, "gamemute.txt") }

// gmStartup: lần trước app tắt ngang khi game đang bị tắt tiếng → bật lại tiếng mọi phiên game.
func gmStartup() {
	if _, err := os.Stat(gmMark()); err != nil {
		return
	}
	gmMu.Lock()
	for pid, name := range procList() {
		if strings.Contains(name, "theisle") {
			gmMuted[pid] = true
		}
	}
	gmMu.Unlock()
	logf("tắt tiếng game: lần trước chưa bật lại → bật lại tiếng")
	gameMute(false)
}

// gmThread: luồng COM riêng (Core Audio cần CoInitialize trên luồng gọi).
func gmThread() {
	runtime.LockOSThread()
	pCoInitializeEx.Call(0, 0) // COINIT_MULTITHREADED
	for on := range gmReq {
		gmApply(on)
	}
}

func gmApply(on bool) {
	var en uintptr
	if hr, _, _ := pCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidMMDevEnum)), 0, 0x17, // CLSCTX_ALL
		uintptr(unsafe.Pointer(&iidMMDevEnum)), uintptr(unsafe.Pointer(&en))); int32(hr) < 0 || en == 0 {
		logf("tắt tiếng game: không mở được Core Audio (0x%08X)", uint32(hr))
		return
	}
	defer comCall(en, 2)
	var coll uintptr
	if int32(comCall(en, 3, 0, 1, uintptr(unsafe.Pointer(&coll)))) < 0 || coll == 0 { // EnumAudioEndpoints(eRender, ACTIVE)
		return
	}
	defer comCall(coll, 2)
	var n uint32
	comCall(coll, 3, uintptr(unsafe.Pointer(&n)))
	games := map[uint32]bool{}
	if on {
		for pid, name := range procList() {
			if strings.Contains(name, "theisle") {
				games[pid] = true
			}
		}
	}
	changed := 0
	for i := uint32(0); i < n; i++ {
		var dev uintptr
		if int32(comCall(coll, 4, uintptr(i), uintptr(unsafe.Pointer(&dev)))) < 0 || dev == 0 {
			continue
		}
		var mgr uintptr
		comCall(dev, 3, uintptr(unsafe.Pointer(&iidSessMgr2)), 0x17, 0, uintptr(unsafe.Pointer(&mgr))) // Activate
		comCall(dev, 2)
		if mgr == 0 {
			continue
		}
		var se uintptr
		comCall(mgr, 5, uintptr(unsafe.Pointer(&se))) // GetSessionEnumerator
		comCall(mgr, 2)
		if se == 0 {
			continue
		}
		var cnt int32
		comCall(se, 3, uintptr(unsafe.Pointer(&cnt)))
		for j := int32(0); j < cnt; j++ {
			var ctl uintptr
			if int32(comCall(se, 4, uintptr(j), uintptr(unsafe.Pointer(&ctl)))) < 0 || ctl == 0 {
				continue
			}
			var c2 uintptr
			comCall(ctl, 0, uintptr(unsafe.Pointer(&iidSessCtl2)), uintptr(unsafe.Pointer(&c2)))
			comCall(ctl, 2)
			if c2 == 0 {
				continue
			}
			var pid uint32
			comCall(c2, 14, uintptr(unsafe.Pointer(&pid))) // GetProcessId
			gmMu.Lock()
			want := (on && games[pid]) || (!on && gmMuted[pid])
			gmMu.Unlock()
			if want {
				var vol uintptr
				comCall(c2, 0, uintptr(unsafe.Pointer(&iidSimpleVolume)), uintptr(unsafe.Pointer(&vol)))
				if vol != 0 {
					var cur int32
					comCall(vol, 6, uintptr(unsafe.Pointer(&cur))) // GetMute
					gmMu.Lock()
					if on && cur == 0 { // chỉ tắt (và nhớ để bật lại) phiên đang có tiếng — người chơi tự tắt sẵn thì để nguyên
						comCall(vol, 5, 1, 0) // SetMute(TRUE)
						gmMuted[pid] = true
						changed++
					} else if !on && cur != 0 {
						comCall(vol, 5, 0, 0) // SetMute(FALSE)
						changed++
					}
					gmMu.Unlock()
					comCall(vol, 2)
				}
			}
			comCall(c2, 2)
		}
		comCall(se, 2)
	}
	if !on {
		gmMu.Lock()
		gmMuted = map[uint32]bool{}
		gmMu.Unlock()
		_ = os.Remove(gmMark())
	} else if changed > 0 {
		_ = os.WriteFile(gmMark(), []byte("1"), 0o644)
	}
	if changed > 0 {
		if on {
			logf("tắt tiếng game (%d phiên âm thanh)", changed)
		} else {
			logf("bật lại tiếng game (%d phiên âm thanh)", changed)
		}
	}
}

// gmTick: gọi mỗi vòng màn che (bắt cả phiên âm thanh game vừa tạo), không gọi dày quá 1 lần/giây.
var gmLast time.Time

func gmTick() {
	if time.Since(gmLast) < time.Second {
		return
	}
	gmLast = time.Now()
	gameMute(true)
}
