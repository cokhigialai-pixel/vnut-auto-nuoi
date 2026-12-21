//go:build windows

package main

// 6/12: báo cho trang app biết người chơi đã bao lâu không bấm phím / chuột (cho chức năng "Thoát hiểm khi treo máy").

import (
	"strconv"
	"time"
	"unsafe"
)

var (
	pGetLastInputInfo = user32.NewProc("GetLastInputInfo")
)

type lastInputInfo struct {
	cbSize uint32
	dwTime uint32
}

func idleSeconds() int {
	li := lastInputInfo{cbSize: 8}
	if r, _, _ := pGetLastInputInfo.Call(uintptr(unsafe.Pointer(&li))); r == 0 {
		return -1
	}
	now, _, _ := pGetTickCount.Call()
	return int((uint32(now) - li.dwTime) / 1000)
}

func idleLoop() {
	last := -2
	for {
		time.Sleep(5 * time.Second)
		n := idleSeconds()
		if n < 0 {
			continue
		}
		b := n / 5 * 5
		if b == last {
			continue
		}
		last = b
		evalApp("window.__vnutIdle=" + strconv.Itoa(n))
	}
}
