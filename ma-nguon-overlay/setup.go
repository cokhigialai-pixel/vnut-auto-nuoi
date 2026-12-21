//go:build windows

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"unsafe"
)

func fatal(msg string) {
	logf("FATAL: %s", msg)
	splashClose()
	restoreTaskbar()
	msgBox(appName, msg, 0x10) // MB_ICONERROR
	os.Exit(1)
}

func initDPI() {
	// Per-monitor v2; nếu Windows cũ thì dùng SetProcessDPIAware.
	if pSetProcessDpiAwarenessCtx.Find() == nil {
		r, _, _ := pSetProcessDpiAwarenessCtx.Call(^uintptr(3)) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = -4
		if r != 0 {
			return
		}
	}
	pSetProcessDPIAware.Call()
}

func dpiOf(h uintptr) float64 {
	if h != 0 && pGetDpiForWindow.Find() == nil {
		if d, _, _ := pGetDpiForWindow.Call(h); d > 0 {
			return float64(d) / 96
		}
	}
	return 1
}

// flagJS: biến báo cho tool biết đang chạy trong app (không phải trình duyệt thường).
func flagJS() string {
	// 7/12: vừa tự cập nhật → trang bật lại Tự động nuôi nếu trước đó đang bật
	// z79: + mọi lần app bị mở lại ngoài ý người chơi (mở đè, lỗi tắt đột ngột, tự mở lại) trong vòng 10 phút → cũng bật lại
	langWait() // 20/12: lần đầu chờ Trạm trả quốc gia (tự chọn tiếng Việt / tiếng Anh)
	return langFlags() + fmt.Sprintf("window.__VNUT_APP__=true;window.__VNUT_SLOT__=%d;window.__VNUT_UPDATED__=%v;window.__VNUT_RESUME__=%v;window.__VNUT_PREV_AGO__=%d;window.__VNUT_PREV_EXIT__=%s;",
		slot, justUpdated(), prevResumable() || hasArg("--after-crash"), prevAliveAgo, jsStr(prevExitWhy))
}

// writeExtension ghi tiện ích Edge gắn tool vào mọi trang your-server.example.com (chạy cả khi CDP chưa kịp gắn).
func writeExtension(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	man := map[string]any{
		"manifest_version": 3,
		"name":             appName,
		"version":          appVersion,
		"description":      "App được lập trình bởi Zeroth",
		"content_scripts": []map[string]any{{
			"matches": []string{"https://your-server.example.com/*"},
			"js":      []string{"app-flag.js", "tool.js"},
			"run_at":  "document_idle",
			"world":   "MAIN",
		}},
	}
	b, _ := json.MarshalIndent(man, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), b, 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "app-flag.js"), []byte(flagJS()), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "tool.js"), []byte(toolJS), 0o644)
}

// disableTranslatePref tắt gợi ý dịch trang của Edge trong hồ sơ của app.
func disableTranslatePref(profile string) {
	p := filepath.Join(profile, "Default", "Preferences")
	m := map[string]any{}
	if b, err := os.ReadFile(p); err == nil {
		d := json.NewDecoder(bytes.NewReader(b))
		d.UseNumber() // giữ nguyên số lớn trong Preferences
		if d.Decode(&m) != nil {
			return
		}
	}
	tr, _ := m["translate"].(map[string]any)
	if tr == nil {
		tr = map[string]any{}
	}
	tr["enabled"] = false
	m["translate"] = tr
	m["translate_blocked_languages"] = []string{"vi", "en"}
	if br, ok := m["browser"].(map[string]any); ok {
		delete(br, "app_window_placement")
		delete(br, "window_placement")
	}
	b, err := json.Marshal(m)
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	_ = os.WriteFile(p, b, 0o644)
}

var _ = unsafe.Sizeof(0)
