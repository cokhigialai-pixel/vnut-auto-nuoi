package main

// z29: ẢNH NỀN BẢN ĐỒ (IslePilot) cho bản đồ tròn trong game.
// Trang app không ghép được ảnh khác nguồn vào canvas (bị khoá "tainted") → app tải giúp ô ảnh bản đồ,
// lưu vào máy (ô ảnh có số phiên bản trong đường dẫn nên không đổi) rồi trả về trang dạng data: URL.
// Chỉ nhận đường dẫn ảnh bản đồ của IslePilot.

import (
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

var ipGetMu sync.Mutex
var ipGetBusy = map[string]bool{}

func ipGet(id, u string) {
	reply := func(data string) {
		evalApp("window.__vnutIpGet&&window.__vnutIpGet(" + jsStr(id) + "," + jsStr(data) + ")")
	}
	if (!strings.HasPrefix(u, "https://islepilot.eu/cdn/maps/") && !strings.HasPrefix(u, "https://islepilot.eu/cdn/dino-art/")) || strings.Contains(u, "..") { // z80: + hình khủng long theo loài (bóng mốc trưởng thành)
		reply("")
		return
	}
	h := sha1.Sum([]byte(u))
	dir := filepath.Join(dataDir, "maptiles")
	fp := filepath.Join(dir, hex.EncodeToString(h[:])+filepath.Ext(u))
	b, err := os.ReadFile(fp)
	if err != nil || len(b) == 0 {
		ipGetMu.Lock()
		ipGetBusy[u] = true
		ipGetMu.Unlock()
		b, err = getURL(u, 4<<20)
		ipGetMu.Lock()
		delete(ipGetBusy, u)
		ipGetMu.Unlock()
		if err != nil || len(b) == 0 {
			logf("bản đồ: không tải được %s: %v", u, err)
			reply("")
			return
		}
		if !strings.HasSuffix(u, ".json") {
			_ = os.MkdirAll(dir, 0o755)
			_ = os.WriteFile(fp, b, 0o644)
		}
	}
	mime := "image/webp"
	switch {
	case strings.HasSuffix(u, ".json"):
		mime = "application/json"
	case strings.HasSuffix(u, ".png"):
		mime = "image/png"
	case strings.HasSuffix(u, ".jpg"):
		mime = "image/jpeg"
	}
	reply("data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(b))
}
