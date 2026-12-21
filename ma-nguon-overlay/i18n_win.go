//go:build windows

package main

import (
	"runtime"
	"syscall"
	"unsafe"
)

var (
	pGetUserGeoID             = kernel32.NewProc("GetUserGeoID")
	pGetUserDefaultUILanguage = kernel32.NewProc("GetUserDefaultUILanguage")
)

// winRegionLang: chưa hỏi được Trạm → Windows đặt vùng Việt Nam (GeoID 251) hoặc giao diện tiếng Việt → "vi"
func winRegionLang() string {
	if pGetUserGeoID.Find() == nil {
		if g, _, _ := pGetUserGeoID.Call(16); g == 251 { // GEOCLASS_NATION
			return "vi"
		}
	}
	if pGetUserDefaultUILanguage.Find() == nil {
		if l, _, _ := pGetUserDefaultUILanguage.Call(); l&0x3ff == 0x2a { // LANG_VIETNAMESE
			return "vi"
		}
	}
	return "en"
}

// txProc: bọc DrawTextW / GetTextExtentPoint32W — tiếng Anh thì dịch chữ ngay lúc vẽ / đo (mọi chỗ app tự vẽ chữ)
type txProc struct {
	p    *syscall.LazyProc
	kind int // 0 = DrawTextW(dc, str, cch, rect, fmt) · 1 = GetTextExtentPoint32W(dc, str, cch, size)
}

func (x *txProc) Find() error { return x.p.Find() }

func (x *txProc) Call(a ...uintptr) (uintptr, uintptr, error) {
	if !langIsEN.Load() || len(a) < 3 || a[1] == 0 {
		return x.p.Call(a...)
	}
	if x.kind == 0 && len(a) >= 5 && a[4]&0x10000 != 0 { // DT_MODIFYSTRING: để nguyên
		return x.p.Call(a...)
	}
	n := int(int32(a[2]))
	var w []uint16
	if n < 0 {
		for i := 0; i < 1<<16; i++ {
			c := *(*uint16)(unsafe.Pointer(a[1] + uintptr(i)*2))
			if c == 0 {
				break
			}
			w = append(w, c)
		}
	} else {
		if n > 1<<16 {
			return x.p.Call(a...)
		}
		w = unsafe.Slice((*uint16)(unsafe.Pointer(a[1])), n)
	}
	s := syscall.UTF16ToString(w)
	e := T(s)
	if e == s {
		return x.p.Call(a...)
	}
	b, _ := syscall.UTF16FromString(e)
	b2 := make([]uintptr, len(a))
	copy(b2, a)
	b2[1] = uintptr(unsafe.Pointer(&b[0]))
	b2[2] = uintptr(len(b) - 1)
	r1, r2, err := x.p.Call(b2...)
	runtime.KeepAlive(b)
	return r1, r2, err
}
