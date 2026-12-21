package main

// Mở bản mới → tự tắt các bản cũ đang chạy (app VNUT chạy từ file .exe KHÁC file đang mở).
// App phụ (App #2, #3… mở từ cùng file với --slot) chạy cùng file nên không bị tắt.

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

type processEntry32 struct {
	Size            uint32
	Usage           uint32
	ProcessID       uint32
	DefaultHeapID   uintptr
	ModuleID        uint32
	Threads         uint32
	ParentProcessID uint32
	PriClassBase    int32
	Flags           uint32
	ExeFile         [260]uint16
}

var oldKillPending uint32

// launcherWnd: cửa sổ launcher đang mở (0 = không có)
func launcherWnd() uintptr {
	h, _, _ := pFindWindowW.Call(uintptr(unsafe.Pointer(u16("VNUTLauncher"))), 0)
	return h
}

func launcherOpen() bool { return launcherWnd() != 0 }

func killOldCopies() {
	self, err := os.Executable()
	if err != nil {
		return
	}
	if p, e := filepath.EvalSymlinks(self); e == nil {
		self = p
	}
	selfL := strings.ToLower(filepath.Clean(self))
	myPid := uint32(os.Getpid())
	lchPid := uint32(0)
	if h := launcherWnd(); h != 0 {
		lchPid = windowPID(h)
	}
	snap, _, _ := pCreateToolhelp32Snapshot.Call(0x2, 0) // TH32CS_SNAPPROCESS
	if snap == 0 || snap == ^uintptr(0) {
		return
	}
	defer pCloseHandle.Call(snap)
	var pe processEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	var victims []uint32
	for r, _, _ := pProcess32FirstW.Call(snap, uintptr(unsafe.Pointer(&pe))); r != 0; r, _, _ = pProcess32NextW.Call(snap, uintptr(unsafe.Pointer(&pe))) {
		if pe.ProcessID == myPid || pe.ProcessID == 0 {
			continue
		}
		name := strings.ToLower(syscall.UTF16ToString(pe.ExeFile[:]))
		if !vnutNameOK(name) { // 13/12: nhận cả tên mới VNUT-Launcher.exe / file đã đổi tên
			continue
		}
		raw := processPath(pe.ProcessID)
		path := strings.ToLower(filepath.Clean(raw))
		if raw == "" {
			logf("bản cũ? pid %d (%s): không đọc được đường dẫn → tắt luôn", pe.ProcessID, name)
		} else if path == selfL {
			logf("giữ pid %d: cùng file với bản đang mở (app phụ / đang nâng quyền)", pe.ProcessID)
			continue // cùng file (app phụ khác slot / tiến trình đang tự nâng quyền) → giữ (cùng slot thì main.go xử lý qua launcher.pid)
		} else if pe.ProcessID == lchPid && strings.HasPrefix(path, selfL+".old") {
			// z79: app vừa tự cập nhật (file cũ đổi tên thành .old) mà CỬA SỔ LAUNCHER của lần mở trước còn đang mở → GIỮ.
			// Trước đây launcher bị tắt theo rồi bản mới mở launcher khác → người chơi thấy launcher tự tắt rồi bật lại ngay lúc vừa mở app.
			logf("giữ pid %d: cửa sổ launcher đang mở (app vừa tự cập nhật) — không tắt, không mở lại", pe.ProcessID)
			continue
		}
		victims = append(victims, pe.ProcessID)
	}
	for _, pid := range victims {
		killVnutPid(pid, "bản cũ đang chạy")
	}
	if len(victims) > 0 {
		time.Sleep(300 * time.Millisecond) // đợi Windows gỡ phím tắt / hook của bản cũ
	}
}

// killVnutPid: tắt một tiến trình app VNUT (bản cũ) rồi gỡ biểu tượng khay của nó
// (Windows không tự gỡ biểu tượng khay của tiến trình bị tắt ngang → trông như app cũ vẫn chạy).
func killVnutPid(pid uint32, why string) {
	var hosts []uintptr
	enumWindows(func(h uintptr) bool {
		if windowPID(h) == pid && className(h) == "VNUTHost" {
			hosts = append(hosts, h)
		}
		return true
	})
	hp, _, err := pOpenProcess.Call(0x0001|0x00100000, 0, uintptr(pid)) // PROCESS_TERMINATE|SYNCHRONIZE
	if hp == 0 {
		logf("không tắt được %s (pid %d): %v", why, pid, err)
		return
	}
	pTerminateProcess.Call(hp, 0)
	pWaitForSingleObject.Call(hp, 3000)
	pCloseHandle.Call(hp)
	for _, h := range hosts {
		nid := notifyIconData{Size: uint32(unsafe.Sizeof(notifyIconData{})), Wnd: h, ID: 1}
		pShellNotifyIconW.Call(2, uintptr(unsafe.Pointer(&nid))) // NIM_DELETE
	}
	logf("đã tắt %s (pid %d, gỡ %d biểu tượng khay)", why, pid, len(hosts))
}

// isVnutApp: pid này đúng là app VNUT Auto Nuôi (tránh tắt nhầm tiến trình khác dùng lại số pid cũ)
func isVnutApp(pid uint32) bool {
	return vnutNameOK(filepath.Base(processPath(pid))) // 13/12: nhận cả file đã đổi tên (xem vnutNameOK)
}

// pidWatch (7.5.3): app mới cùng slot được mở (launcher.pid đổi) → app này tự thoát gọn
// (trước đây chỉ bản chạy bằng Edge mới có; bản WebView2 thì phải chờ app mới tắt ngang).
func pidWatch(pidFile string) {
	me := os.Getpid()
	for {
		time.Sleep(1500 * time.Millisecond)
		b, err := os.ReadFile(pidFile)
		if err != nil {
			continue
		}
		other, err := strconv.Atoi(strings.TrimSpace(string(b)))
		if err != nil || other == me || other <= 0 || !processAlive(other) {
			continue
		}
		logf("app mới cùng slot đã mở (pid %d) → app này thoát", other)
		exitNote("app mới mở đè")
		restoreTaskbar()
		trayHide()
		os.Exit(0)
	}
}
