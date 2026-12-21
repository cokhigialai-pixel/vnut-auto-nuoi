//go:build windows

package main

import "unsafe"

// 7.9.13: nền app trong suốt — WebView2 không tô nền, cửa sổ app làm mờ phần game phía sau
// (giống bảng TAB trong game). Không hỗ trợ thì vẫn là nền đen như cũ.
var (
	pSetWindowCompositionAttribute = user32.NewProc("SetWindowCompositionAttribute")
	pDwmExtendFrameIntoClientArea  = dwmapi.NewProc("DwmExtendFrameIntoClientArea")
)

type accentPolicy struct {
	State, Flags, Gradient, AnimID uint32
}

type wcaData struct {
	Attr uint32
	_    uint32
	Data uintptr
	Size uintptr
}

func enableGlass(h uintptr) {
	if h == 0 || pSetWindowCompositionAttribute.Find() != nil {
		logf("glass: không có SetWindowCompositionAttribute")
		return
	}
	try := func(state, grad uint32) bool {
		ap := accentPolicy{State: state, Flags: 2, Gradient: grad}
		d := wcaData{Attr: 19, Data: uintptr(unsafe.Pointer(&ap)), Size: unsafe.Sizeof(ap)} // WCA_ACCENT_POLICY
		r, _, _ := pSetWindowCompositionAttribute.Call(h, uintptr(unsafe.Pointer(&d)))
		return r != 0
	}
	// 4 = ACCENT_ENABLE_ACRYLICBLURBEHIND (màu phủ AABBGGRR: đen 35%), 3 = ACCENT_ENABLE_BLURBEHIND
	// 7.9.16: dùng làm mờ thường (thấy rõ cảnh game như bảng TAB trong game); acrylic của Windows 11 mờ quá thành nền xám trơn
	if try(3, 0) {
		logf("glass: blur")
	} else if try(4, 0x30000000) {
		logf("glass: acrylic")
	} else {
		logf("glass: không bật được")
	}
}
