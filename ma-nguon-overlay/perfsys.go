package main

// z211 (14/12, chủ server: "tối ưu giật lag, nhất là máy cấu hình thấp"): ĐO MÁY NGƯỜI CHƠI.
// Mỗi 60 giây: CPU (% của cả máy) + RAM (MB) mà app dùng — gồm cả các tiến trình WebView2 con của app (chiếm phần lớn).
// Gửi cho trang (window.__vnutPerfSys) → perf.js gộp lại, ~10 phút gửi Trạm 1 lần (app quản lý · Hiệu năng máy người chơi).

import (
	"fmt"
	"os"
	"runtime"
	"time"
	"unsafe"
)

var (
	pGetProcessTimes      = kernel32.NewProc("GetProcessTimes")
	pK32GetProcessMemInfo = kernel32.NewProc("K32GetProcessMemoryInfo")
	pGlobalMemoryStatusEx = kernel32.NewProc("GlobalMemoryStatusEx")
)

type psMemCounters struct {
	cb                         uint32
	PageFaultCount             uint32
	PeakWorkingSetSize         uintptr
	WorkingSetSize             uintptr
	QuotaPeakPagedPoolUsage    uintptr
	QuotaPagedPoolUsage        uintptr
	QuotaPeakNonPagedPoolUsage uintptr
	QuotaNonPagedPoolUsage     uintptr
	PagefileUsage              uintptr
	PeakPagefileUsage          uintptr
}

// psTree: pid của app + mọi tiến trình con cháu (WebView2)
func psTree() []uint32 {
	me := uint32(os.Getpid())
	snap, _, _ := pCreateToolhelp32Snapshot.Call(0x2, 0)
	if snap == 0 || snap == ^uintptr(0) {
		return []uint32{me}
	}
	defer pCloseHandle.Call(snap)
	par := map[uint32]uint32{}
	var pe processEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	for r, _, _ := pProcess32FirstW.Call(snap, uintptr(unsafe.Pointer(&pe))); r != 0; r, _, _ = pProcess32NextW.Call(snap, uintptr(unsafe.Pointer(&pe))) {
		par[pe.ProcessID] = pe.ParentProcessID
	}
	in := map[uint32]bool{me: true}
	for ch := true; ch; {
		ch = false
		for p, pp := range par {
			if !in[p] && in[pp] && p != pp {
				in[p] = true
				ch = true
			}
		}
	}
	out := make([]uint32, 0, len(in))
	for p := range in {
		out = append(out, p)
	}
	return out
}

// psSample: tổng thời gian CPU (100ns) + RAM đang dùng (byte) của các tiến trình
func psSample(pids []uint32) (cpu uint64, mem uint64) {
	for _, pid := range pids {
		h, _, _ := pOpenProcess.Call(0x1000|0x0010, 0, uintptr(pid)) // QUERY_LIMITED_INFORMATION | VM_READ
		if h == 0 {
			h, _, _ = pOpenProcess.Call(0x1000, 0, uintptr(pid))
			if h == 0 {
				continue
			}
		}
		var c, e, k, u [2]uint32
		if r, _, _ := pGetProcessTimes.Call(h, uintptr(unsafe.Pointer(&c)), uintptr(unsafe.Pointer(&e)), uintptr(unsafe.Pointer(&k)), uintptr(unsafe.Pointer(&u))); r != 0 {
			cpu += uint64(k[1])<<32 | uint64(k[0])
			cpu += uint64(u[1])<<32 | uint64(u[0])
		}
		var m psMemCounters
		m.cb = uint32(unsafe.Sizeof(m))
		if r, _, _ := pK32GetProcessMemInfo.Call(h, uintptr(unsafe.Pointer(&m)), uintptr(m.cb)); r != 0 {
			mem += uint64(m.WorkingSetSize)
		}
		pCloseHandle.Call(h)
	}
	return
}

// psTotalRAM: RAM của máy (GB, làm tròn)
func psTotalRAM() int {
	var ms struct {
		Len, Load                     uint32
		Total, Avail, PTot, PAv, VTot uint64
		VAv, VExt                     uint64
	}
	ms.Len = uint32(unsafe.Sizeof(ms))
	if r, _, _ := pGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&ms))); r == 0 {
		return 0
	}
	return int((ms.Total + (1 << 29)) >> 30)
}

func perfSysLoop() {
	defer func() { recover() }()
	ram := psTotalRAM()
	cores := runtime.NumCPU()
	var lastCPU uint64
	lastT := time.Now()
	for {
		pids := psTree()
		cpu, mem := psSample(pids)
		now := time.Now()
		pct := -1.0
		if lastCPU > 0 && cpu >= lastCPU {
			wall := now.Sub(lastT).Seconds() * 1e7 // 100ns
			if wall > 0 && cores > 0 {
				pct = float64(cpu-lastCPU) / wall / float64(cores) * 100
			}
		}
		lastCPU, lastT = cpu, now
		if pct >= 0 {
			evalApp(fmt.Sprintf("window.__vnutPerfSys&&window.__vnutPerfSys(%.1f,%d,%d,%d,%d,%q)", pct, mem>>20, ram, cores, len(pids), appVersion))
		}
		if n := mmPfN.Swap(0); n > 0 {
			evalApp(fmt.Sprintf("window.__vnutPerfMm&&window.__vnutPerfMm(%d,%d,%d)", n, mmPfSlow.Swap(0), mmPfMax.Swap(0)))
		}
		time.Sleep(60 * time.Second)
	}
}
