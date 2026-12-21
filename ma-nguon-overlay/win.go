//go:build windows

package main

import (
	"sync"
	"syscall"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	advapi32 = syscall.NewLazyDLL("advapi32.dll")
	crypt32  = syscall.NewLazyDLL("crypt32.dll")
	dwmapi   = syscall.NewLazyDLL("dwmapi.dll")
	msimg32  = syscall.NewLazyDLL("msimg32.dll")
	shcore   = syscall.NewLazyDLL("shcore.dll")

	pEnumWindows                = user32.NewProc("EnumWindows")
	pGetWindowThreadProcessId   = user32.NewProc("GetWindowThreadProcessId")
	pGetWindowTextW             = user32.NewProc("GetWindowTextW")
	pGetClassNameW              = user32.NewProc("GetClassNameW")
	pIsWindowVisible            = user32.NewProc("IsWindowVisible")
	pIsWindow                   = user32.NewProc("IsWindow")
	pIsIconic                   = user32.NewProc("IsIconic")
	pGetForegroundWindow        = user32.NewProc("GetForegroundWindow")
	pSetForegroundWindow        = user32.NewProc("SetForegroundWindow")
	pBringWindowToTop           = user32.NewProc("BringWindowToTop")
	pShowWindow                 = user32.NewProc("ShowWindow")
	pShowWindowAsync            = user32.NewProc("ShowWindowAsync") // z206: ẩn khung 3D không chờ luồng giao diện
	pSetWindowPos               = user32.NewProc("SetWindowPos")
	pGetWindowRect              = user32.NewProc("GetWindowRect")
	pGetClientRect              = user32.NewProc("GetClientRect")
	pSetWindowRgn               = user32.NewProc("SetWindowRgn")
	pGetWindowRgnBox            = user32.NewProc("GetWindowRgnBox")
	pGetWindowLongPtrW          = user32.NewProc("GetWindowLongPtrW")
	pSetWinEventHook            = user32.NewProc("SetWinEventHook")
	pSetWindowLongPtrW          = user32.NewProc("SetWindowLongPtrW")
	pRegisterHotKey             = user32.NewProc("RegisterHotKey")
	pUnregisterHotKey           = user32.NewProc("UnregisterHotKey")
	pGetMessageW                = user32.NewProc("GetMessageW")
	pPeekMessageW               = user32.NewProc("PeekMessageW")
	pTranslateMessage           = user32.NewProc("TranslateMessage")
	pDispatchMessageW           = user32.NewProc("DispatchMessageW")
	pPostMessageW               = user32.NewProc("PostMessageW")
	pSendMessageW               = user32.NewProc("SendMessageW")
	pPostQuitMessage            = user32.NewProc("PostQuitMessage")
	pDefWindowProcW             = user32.NewProc("DefWindowProcW")
	pRegisterClassExW           = user32.NewProc("RegisterClassExW")
	pCreateWindowExW            = user32.NewProc("CreateWindowExW")
	pDestroyWindow              = user32.NewProc("DestroyWindow")
	pSetTimer                   = user32.NewProc("SetTimer")
	pKillTimer                  = user32.NewProc("KillTimer")
	pInvalidateRect             = user32.NewProc("InvalidateRect")
	pBeginPaint                 = user32.NewProc("BeginPaint")
	pEndPaint                   = user32.NewProc("EndPaint")
	pGetDC                      = user32.NewProc("GetDC")
	pReleaseDC                  = user32.NewProc("ReleaseDC")
	pFillRect                   = user32.NewProc("FillRect")
	pDrawTextW                  = &txProc{user32.NewProc("DrawTextW"), 0} // 20/12: tiếng Anh → dịch lúc vẽ (i18n_win.go)
	pLoadCursorW                = user32.NewProc("LoadCursorW")
	pLoadImageW                 = user32.NewProc("LoadImageW")
	pLoadIconW                  = user32.NewProc("LoadIconW")
	pFindWindowW                = user32.NewProc("FindWindowW")
	pMonitorFromWindow          = user32.NewProc("MonitorFromWindow")
	pMonitorFromPoint           = user32.NewProc("MonitorFromPoint")
	pGetMonitorInfoW            = user32.NewProc("GetMonitorInfoW")
	pSystemParametersInfoW      = user32.NewProc("SystemParametersInfoW")
	pSetProcessDPIAware         = user32.NewProc("SetProcessDPIAware")
	pSetProcessDpiAwarenessCtx  = user32.NewProc("SetProcessDpiAwarenessContext")
	pGetDpiForWindow            = user32.NewProc("GetDpiForWindow")
	pFlashWindowEx              = user32.NewProc("FlashWindowEx")
	pSendInput                  = user32.NewProc("SendInput")
	pMapVirtualKeyW             = user32.NewProc("MapVirtualKeyW")
	pMessageBoxW                = user32.NewProc("MessageBoxW")
	pAllowSetForegroundWindow   = user32.NewProc("AllowSetForegroundWindow")
	pAttachThreadInput          = user32.NewProc("AttachThreadInput")
	pGetCursorPos               = user32.NewProc("GetCursorPos")
	pUpdateLayeredWindow        = user32.NewProc("UpdateLayeredWindow")
	pSetLayeredWindowAttributes = user32.NewProc("SetLayeredWindowAttributes")
	pReleaseCapture             = user32.NewProc("ReleaseCapture")

	pCreateSolidBrush       = gdi32.NewProc("CreateSolidBrush")
	pCreatePen              = gdi32.NewProc("CreatePen")
	pDeleteObject           = gdi32.NewProc("DeleteObject")
	pSelectObject           = gdi32.NewProc("SelectObject")
	pCreateFontW            = gdi32.NewProc("CreateFontW")
	pSetTextColor           = gdi32.NewProc("SetTextColor")
	pSetTextCharacterExtra  = gdi32.NewProc("SetTextCharacterExtra")
	pSetBkMode              = gdi32.NewProc("SetBkMode")
	pCreateCompatibleDC     = gdi32.NewProc("CreateCompatibleDC")
	pCreateCompatibleBitmap = gdi32.NewProc("CreateCompatibleBitmap")
	pCreateDIBSection       = gdi32.NewProc("CreateDIBSection")
	pDeleteDC               = gdi32.NewProc("DeleteDC")
	pBitBlt                 = gdi32.NewProc("BitBlt")
	pRoundRect              = gdi32.NewProc("RoundRect")
	pCreateRoundRectRgn     = gdi32.NewProc("CreateRoundRectRgn")
	pCreateRectRgn          = gdi32.NewProc("CreateRectRgn")
	pGetTextExtentPoint32W  = &txProc{gdi32.NewProc("GetTextExtentPoint32W"), 1}
	pGdiFlush               = gdi32.NewProc("GdiFlush")
	pGetStockObject         = gdi32.NewProc("GetStockObject")
	pEllipse                = gdi32.NewProc("Ellipse")

	pAlphaBlend = msimg32.NewProc("AlphaBlend")

	pOpenProcess                = kernel32.NewProc("OpenProcess")
	pCloseHandle                = kernel32.NewProc("CloseHandle")
	pCreateToolhelp32Snapshot   = kernel32.NewProc("CreateToolhelp32Snapshot")
	pProcess32FirstW            = kernel32.NewProc("Process32FirstW")
	pProcess32NextW             = kernel32.NewProc("Process32NextW")
	pTerminateProcess           = kernel32.NewProc("TerminateProcess")
	pQueryFullProcessImageNameW = kernel32.NewProc("QueryFullProcessImageNameW")
	pWaitForSingleObject        = kernel32.NewProc("WaitForSingleObject")
	pGetCurrentThreadId         = kernel32.NewProc("GetCurrentThreadId")
	pLocalFree                  = kernel32.NewProc("LocalFree")
	pGetModuleHandleW           = kernel32.NewProc("GetModuleHandleW")
	pGetExitCodeProcess         = kernel32.NewProc("GetExitCodeProcess")
	pGetCurrentProcess          = kernel32.NewProc("GetCurrentProcess")

	pShellExecuteW    = shell32.NewProc("ShellExecuteW")
	pShellNotifyIconW = shell32.NewProc("Shell_NotifyIconW")

	pOpenProcessToken    = advapi32.NewProc("OpenProcessToken")
	pGetTokenInformation = advapi32.NewProc("GetTokenInformation")

	pCryptProtectData   = crypt32.NewProc("CryptProtectData")
	pCryptUnprotectData = crypt32.NewProc("CryptUnprotectData")

	pDwmSetWindowAttribute = dwmapi.NewProc("DwmSetWindowAttribute")
)

const (
	SW_HIDE           = 0
	SW_SHOWNORMAL     = 1
	SW_MINIMIZE       = 6
	SW_SHOWNA         = 8
	SW_RESTORE        = 9
	SW_SHOW           = 5
	SW_SHOWNOACTIVATE = 4

	SWP_NOSIZE       = 0x0001
	SWP_NOMOVE       = 0x0002
	SWP_NOZORDER     = 0x0004
	SWP_NOACTIVATE   = 0x0010
	SWP_FRAMECHANGED = 0x0020
	SWP_SHOWWINDOW   = 0x0040
	SWP_HIDEWINDOW   = 0x0080

	WM_DESTROY       = 0x0002
	WM_PAINT         = 0x000F
	WM_CLOSE         = 0x0010
	WM_TIMER         = 0x0113
	WM_HOTKEY        = 0x0312
	WM_USER          = 0x0400
	WM_APP           = 0x8000
	WM_LBUTTONUP     = 0x0202
	WM_LBUTTONDOWN   = 0x0201
	WM_RBUTTONUP     = 0x0205
	WM_SETICON       = 0x0080
	WM_NCHITTEST     = 0x0084
	WM_MOUSEACTIVATE = 0x0021
	WM_ERASEBKGND    = 0x0014

	WS_POPUP          = 0x80000000
	WS_VISIBLE        = 0x10000000
	WS_EX_TOPMOST     = 0x00000008
	WS_EX_TOOLWINDOW  = 0x00000080
	WS_EX_LAYERED     = 0x00080000
	WS_EX_TRANSPARENT = 0x00000020
	WS_EX_NOACTIVATE  = 0x08000000

	MOD_NOREPEAT = 0x4000
	VK_TAB       = 0x09
	VK_F4        = 0x73
	VK_MENU      = 0x12
	VK_ESCAPE    = 0x1B
)

var (
	HWND_TOPMOST   = ^uintptr(0)     // -1
	HWND_TOP       = uintptr(0)      // 7.9.75: app chỉ nằm trên cùng như cửa sổ thường (không "luôn nằm trên")
	HWND_NOTOPMOST = ^uintptr(0) - 1 // -2
	HWND_BOTTOM    = uintptr(1)      // 7.9.174
)

type RECT struct{ Left, Top, Right, Bottom int32 }

func (r RECT) W() int32 { return r.Right - r.Left }
func (r RECT) H() int32 { return r.Bottom - r.Top }

type POINT struct{ X, Y int32 }

type MSG struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      POINT
	_       uint32
}

type WNDCLASSEX struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}

type PAINTSTRUCT struct {
	Hdc         uintptr
	Erase       int32
	RcPaint     RECT
	Restore     int32
	IncUpdate   int32
	RgbReserved [32]byte
}

type MONITORINFO struct {
	Size    uint32
	Monitor RECT
	Work    RECT
	Flags   uint32
}

func u16(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }

func rgb(r, g, b byte) uintptr { return uintptr(r) | uintptr(g)<<8 | uintptr(b)<<16 }

func windowRect(h uintptr) (RECT, bool) {
	var r RECT
	ok, _, _ := pGetWindowRect.Call(h, uintptr(unsafe.Pointer(&r)))
	return r, ok != 0
}

func windowPID(h uintptr) uint32 {
	var pid uint32
	pGetWindowThreadProcessId.Call(h, uintptr(unsafe.Pointer(&pid)))
	return pid
}

func windowThread(h uintptr) uintptr {
	t, _, _ := pGetWindowThreadProcessId.Call(h, 0)
	return t
}

func windowText(h uintptr) string {
	buf := make([]uint16, 256)
	n, _, _ := pGetWindowTextW.Call(h, uintptr(unsafe.Pointer(&buf[0])), 256)
	return syscall.UTF16ToString(buf[:n])
}

func className(h uintptr) string {
	buf := make([]uint16, 128)
	n, _, _ := pGetClassNameW.Call(h, uintptr(unsafe.Pointer(&buf[0])), 128)
	return syscall.UTF16ToString(buf[:n])
}

func isVisible(h uintptr) bool { r, _, _ := pIsWindowVisible.Call(h); return r != 0 }
func isWindow(h uintptr) bool  { r, _, _ := pIsWindow.Call(h); return r != 0 }
func isIconic(h uintptr) bool  { r, _, _ := pIsIconic.Call(h); return r != 0 }
func foreground() uintptr      { r, _, _ := pGetForegroundWindow.Call(); return r }

func setPos(h, after uintptr, x, y, w, hh int32, flags uintptr) {
	pSetWindowPos.Call(h, after, uintptr(x), uintptr(y), uintptr(w), uintptr(hh), flags)
}

func monitorOf(h uintptr) MONITORINFO {
	mi := MONITORINFO{Size: uint32(unsafe.Sizeof(MONITORINFO{}))}
	m, _, _ := pMonitorFromWindow.Call(h, 2) // MONITOR_DEFAULTTONEAREST
	pGetMonitorInfoW.Call(m, uintptr(unsafe.Pointer(&mi)))
	return mi
}

func monitorAt(x, y int32) (MONITORINFO, bool) {
	mi := MONITORINFO{Size: uint32(unsafe.Sizeof(MONITORINFO{}))}
	m, _, _ := pMonitorFromPoint.Call(uintptr(uint32(x))|uintptr(uint32(y))<<32, 0) // DEFAULTTONULL
	if m == 0 {
		return mi, false
	}
	pGetMonitorInfoW.Call(m, uintptr(unsafe.Pointer(&mi)))
	return mi, true
}

func primaryWork() RECT {
	mi, ok := monitorAt(0, 0)
	if !ok {
		return RECT{0, 0, 1920, 1080}
	}
	return mi.Work
}

func msgBox(title, text string, flags uintptr) uintptr {
	title, text = T(title), T(text)
	r, _, _ := pMessageBoxW.Call(0, uintptr(unsafe.Pointer(u16(text))), uintptr(unsafe.Pointer(u16(title))), flags)
	return r
}

// forceForeground đưa một cửa sổ lên trước (mẹo bấm Alt để Windows cho phép).
func forceForeground(h uintptr) bool {
	if isIconic(h) {
		pShowWindow.Call(h, SW_RESTORE)
	}
	sendKeyVK(VK_MENU, false)
	sendKeyVK(VK_MENU, true)
	pSetForegroundWindow.Call(h)
	pBringWindowToTop.Call(h)
	if foreground() == h {
		return true
	}
	cur, _, _ := pGetCurrentThreadId.Call()
	fg := foreground()
	if fg != 0 {
		ft := windowThread(fg)
		pAttachThreadInput.Call(cur, ft, 1)
		pSetForegroundWindow.Call(h)
		pBringWindowToTop.Call(h)
		pAttachThreadInput.Call(cur, ft, 0)
	}
	return foreground() == h
}

// processName trả về tên file exe (chữ thường) của tiến trình.
func processPath(pid uint32) string {
	hp, _, _ := pOpenProcess.Call(0x1000, 0, uintptr(pid)) // PROCESS_QUERY_LIMITED_INFORMATION
	if hp == 0 {
		return ""
	}
	defer pCloseHandle.Call(hp)
	buf := make([]uint16, 520)
	n := uint32(len(buf))
	r, _, _ := pQueryFullProcessImageNameW.Call(hp, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)))
	if r == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:n])
}

func processAlive(pid int) bool {
	hp, _, _ := pOpenProcess.Call(0x00100000|0x1000, 0, uintptr(pid)) // SYNCHRONIZE|QUERY_LIMITED
	if hp == 0 {
		return false
	}
	defer pCloseHandle.Call(hp)
	r, _, _ := pWaitForSingleObject.Call(hp, 0)
	return r == 0x102 // WAIT_TIMEOUT → còn chạy
}

func waitProcess(pid int, ms uint32) {
	hp, _, _ := pOpenProcess.Call(0x00100000, 0, uintptr(pid))
	if hp == 0 {
		return
	}
	pWaitForSingleObject.Call(hp, uintptr(ms))
	pCloseHandle.Call(hp)
}

// enumWindows gọi f cho mọi cửa sổ cấp cao; f trả false để dừng.
func enumWindows(f func(h uintptr) bool) {
	enumMu.Lock()
	defer enumMu.Unlock()
	enumFn = f
	pEnumWindows.Call(enumCB, 0)
	enumFn = nil
}

var enumCB uintptr
var enumFn func(h uintptr) bool
var enumMu sync.Mutex

func init() {
	// syscall.NewCallback có giới hạn số lượng → dùng một callback dùng chung.
	enumCB = syscall.NewCallback(func(h, _ uintptr) uintptr {
		if enumFn != nil && enumFn(h) {
			return 1
		}
		return 0
	})
}
