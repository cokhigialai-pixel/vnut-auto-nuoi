//go:build windows

package main

// 12/12 22:51: người chơi livestream mà người xem không thấy bản đồ tròn.
// Bình thường bản đồ tròn tự loại mình khỏi ảnh chụp màn hình (WDA_EXCLUDEFROMCAPTURE) để chụp nền game phía sau làm nền mờ
// mà không tự chụp chính mình — nhưng như vậy phần mềm phát trực tiếp (chụp màn hình) cũng không thấy bản đồ.
// Thấy phần mềm phát trực tiếp / quay màn hình đang chạy → cho chụp (WDA_NONE), bản đồ dùng nền tối (không chụp nền);
// tắt phần mềm đó → trở lại như cũ. Kiểm 8 giây / lần (danh sách tiến trình, rất nhẹ).

import (
	"sync/atomic"
	"time"
)

var mmStreamSw = map[string]bool{
	"obs64.exe": true, "obs32.exe": true, "obs.exe": true, // OBS Studio
	"streamlabs obs.exe": true, "streamlabs desktop.exe": true, // Streamlabs
	"xsplit.core.exe": true, "prismlivestudio.exe": true, "twitch studio.exe": true,
	"tiktok live studio.exe": true, "meld studio.exe": true, "vmix64.exe": true, "vmix.exe": true,
	"bandicam.exe": true, "action.exe": true, // quay màn hình
}

var (
	mmStreaming atomic.Bool
	mmExclOK    bool // lúc tạo bản đồ đã loại được khỏi ảnh chụp (Windows 10 2004 trở lên)
)

func mmStreamLoop() {
	for {
		time.Sleep(8 * time.Second)
		if mmWnd == 0 || !mmExclOK {
			continue
		}
		on := false
		for _, n := range procList() {
			if mmStreamSw[n] {
				on = true
				break
			}
		}
		if on == mmStreaming.Load() {
			continue
		}
		mmStreaming.Store(on)
		onUI(func() {
			if mmWnd == 0 {
				return
			}
			if on {
				pSetWindowDisplayAffinity.Call(mmWnd, 0) // WDA_NONE: phần mềm phát trực tiếp chụp được bản đồ
				mmExcl = false                           // không chụp nền game nữa (tránh tự chụp chính mình) → nền tối
			} else {
				pSetWindowDisplayAffinity.Call(mmWnd, 0x11) // WDA_EXCLUDEFROMCAPTURE
				mmExcl = true
			}
		})
		if on {
			logf("bản đồ tròn: thấy phần mềm livestream / quay màn hình → cho hiện bản đồ trên luồng phát (nền tối)")
		} else {
			logf("bản đồ tròn: đã tắt phần mềm livestream → trở lại nền mờ")
		}
	}
}
