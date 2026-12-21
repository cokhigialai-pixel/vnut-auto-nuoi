package main

// envopts.go — z179 (14/12): đối tượng ICoreWebView2EnvironmentOptions do Go cài.
//
// App tạo môi trường WebView2 bằng cách gọi THẲNG hàm nội bộ CreateWebViewEnvironmentWithOptionsInternal của
// EmbeddedBrowserWebView.dll (không qua WebView2Loader.dll). Biến môi trường WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS là do
// WebView2Loader đọc rồi nhét vào tuỳ chọn — app truyền tuỳ chọn = 0 nên trình duyệt KHÔNG BAO GIỜ nhận được
// "--proxy-pac-url=..." → cổng vượt chặn Steam (steamproxy.go) chưa từng được dùng (log 14/12: cổng mở nhưng không ai tải PAC).
//
// Đối tượng này chỉ trả lời 2 giao diện: IUnknown và ICoreWebView2EnvironmentOptions. Mọi giao diện khác (Options2, Options3…)
// trả E_NOINTERFACE → WebView2 dùng mặc định, không bao giờ gọi lạc sang hàm không có.

import (
	"syscall"
	"unsafe"
)

var pCoTaskMemAlloc = ole32.NewProc("CoTaskMemAlloc")

var (
	iidIUnknownG = guid{0, 0, 0, 0, 0, 0, 0, 0, 0xC0, 0, 0, 0, 0, 0, 0, 0x46}
	// ICoreWebView2EnvironmentOptions {2FDE08A8-1E9A-4766-8C05-95A9CEB9D1C5}
	iidEnvOptsG = guid{0xa8, 0x08, 0xde, 0x2f, 0x9a, 0x1e, 0x66, 0x47, 0x8c, 0x05, 0x95, 0xa9, 0xce, 0xb9, 0xd1, 0xc5}
)

type envOpts struct {
	vtbl uintptr
}

var (
	eoVtbl [11]uintptr
	eoObj  *envOpts // giữ sống suốt đời app (WebView2 có thể hỏi lại bất cứ lúc nào)
	eoArgs string
)

// coStr: chuỗi UTF-16 cấp bằng CoTaskMemAlloc — WebView2 tự giải phóng bằng CoTaskMemFree
func coStr(s string) uintptr {
	u, err := syscall.UTF16FromString(s)
	if err != nil {
		u = []uint16{0}
	}
	p, _, _ := pCoTaskMemAlloc.Call(uintptr(len(u) * 2))
	if p == 0 {
		return 0
	}
	copy(unsafe.Slice((*uint16)(ptrAt(p)), len(u)), u)
	return p
}

func init() {
	const sOK, eNoIf, ePtr, eOOM = 0, 0x80004002, 0x80004003, 0x8007000E
	outStr := func(out uintptr, s string) uintptr {
		if out == 0 {
			return ePtr
		}
		p := coStr(s)
		*(*uintptr)(ptrAt(out)) = p
		if p == 0 {
			return eOOM
		}
		return sOK
	}
	eoVtbl[0] = syscall.NewCallback(func(this, riid, ppv uintptr) uintptr { // QueryInterface
		if ppv == 0 {
			return ePtr
		}
		if riid != 0 {
			g := *(*guid)(ptrAt(riid))
			if g == iidIUnknownG || g == iidEnvOptsG {
				*(*uintptr)(ptrAt(ppv)) = this
				return sOK
			}
		}
		*(*uintptr)(ptrAt(ppv)) = 0
		return eNoIf
	})
	eoVtbl[1] = syscall.NewCallback(func(this uintptr) uintptr { return 1 }) // AddRef (đối tượng sống mãi)
	eoVtbl[2] = syscall.NewCallback(func(this uintptr) uintptr { return 1 }) // Release
	eoVtbl[3] = syscall.NewCallback(func(this, out uintptr) uintptr { return outStr(out, eoArgs) }) // get_AdditionalBrowserArguments
	eoVtbl[4] = syscall.NewCallback(func(this, v uintptr) uintptr { return sOK })                   // put_AdditionalBrowserArguments
	eoVtbl[5] = syscall.NewCallback(func(this, out uintptr) uintptr { return outStr(out, "") })     // get_Language (mặc định của máy)
	eoVtbl[6] = syscall.NewCallback(func(this, v uintptr) uintptr { return sOK })                   // put_Language
	eoVtbl[7] = syscall.NewCallback(func(this, out uintptr) uintptr { // get_TargetCompatibleBrowserVersion
		return outStr(out, "86.0.616.0") // bản WebView2 đầu tiên — máy nào có WebView2 cũng đạt
	})
	eoVtbl[8] = syscall.NewCallback(func(this, v uintptr) uintptr { return sOK }) // put_TargetCompatibleBrowserVersion
	eoVtbl[9] = syscall.NewCallback(func(this, out uintptr) uintptr { // get_AllowSingleSignOnUsingOSPrimaryAccount
		if out == 0 {
			return ePtr
		}
		*(*int32)(ptrAt(out)) = 0
		return sOK
	})
	eoVtbl[10] = syscall.NewCallback(func(this, v uintptr) uintptr { return sOK }) // put_AllowSingleSignOnUsingOSPrimaryAccount
}

// envOptsFor: trả con trỏ đối tượng tuỳ chọn mang tham số trình duyệt args (0 nếu args rỗng → tạo kiểu cũ)
func envOptsFor(args string) uintptr {
	if args == "" {
		return 0
	}
	eoArgs = args
	if eoObj == nil {
		eoObj = &envOpts{vtbl: uintptr(unsafe.Pointer(&eoVtbl[0]))}
	}
	return uintptr(unsafe.Pointer(eoObj))
}

// wvLogBrowserCmd: ghi vào log tham số THẬT của tiến trình trình duyệt WebView2 (để biết chắc proxy có được dùng không)
func wvLogBrowserCmd(view uintptr) {
	defer func() { recover() }()
	if view == 0 {
		return
	}
	var pid uint32
	if int32(comCall(view, 37, uintptr(unsafe.Pointer(&pid)))) < 0 || pid == 0 { // get_BrowserProcessId
		return
	}
	cmd := procCmdLine(pid)
	if cmd == "" {
		logf("trình duyệt: tiến trình %d (không đọc được dòng lệnh)", pid)
		return
	}
	has := func(s string) string {
		if containsFold(cmd, s) {
			return "CÓ"
		}
		return "không"
	}
	logf("trình duyệt: tiến trình %d · proxy-pac-url: %s · disable-background-timer-throttling: %s · autoplay-policy: %s",
		pid, has("--proxy-pac-url="), has("--disable-background-timer-throttling"), has("--autoplay-policy="))
}

var pNtQueryInformationProcess = syscall.NewLazyDLL("ntdll.dll").NewProc("NtQueryInformationProcess")

// procCmdLine: dòng lệnh của tiến trình pid (Windows 8.1 trở lên — ProcessCommandLineInformation = 60)
func procCmdLine(pid uint32) string {
	h, _, _ := pOpenProcess.Call(0x1000, 0, uintptr(pid)) // PROCESS_QUERY_LIMITED_INFORMATION
	if h == 0 {
		return ""
	}
	defer pCloseHandle.Call(h)
	buf := make([]byte, 64*1024)
	var ret uint32
	st, _, _ := pNtQueryInformationProcess.Call(h, 60, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(unsafe.Pointer(&ret)))
	if int32(st) < 0 {
		return ""
	}
	n := int(*(*uint16)(unsafe.Pointer(&buf[0]))) // UNICODE_STRING.Length (byte)
	p := *(*uintptr)(unsafe.Pointer(&buf[8]))      // UNICODE_STRING.Buffer (x64: sau 4 byte đệm) — trỏ vào ngay trong buf
	base := uintptr(unsafe.Pointer(&buf[0]))
	if n <= 0 || p < base || p+uintptr(n) > base+uintptr(len(buf)) {
		return ""
	}
	off := int(p - base)
	u := make([]uint16, n/2)
	for i := range u {
		u[i] = uint16(buf[off+2*i]) | uint16(buf[off+2*i+1])<<8
	}
	return syscall.UTF16ToString(u)
}

func containsFold(s, sub string) bool {
	ls, lsub := len(s), len(sub)
	for i := 0; i+lsub <= ls; i++ {
		if equalFoldASCII(s[i:i+lsub], sub) {
			return true
		}
	}
	return false
}

func equalFoldASCII(a, b string) bool {
	for i := 0; i < len(a); i++ {
		x, y := a[i], b[i]
		if 'A' <= x && x <= 'Z' {
			x += 32
		}
		if 'A' <= y && y <= 'Z' {
			y += 32
		}
		if x != y {
			return false
		}
	}
	return true
}
