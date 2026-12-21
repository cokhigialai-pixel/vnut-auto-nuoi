package main

// 12/12 tối: ảnh đại diện Steam của người đang chơi — cho popup hạ gục kiểu Neon (kpneon.go).
// Trạm trả kèm [tên, link ảnh] trong /v1/online?av=1 (app vẫn hỏi 1 lần/phút như cũ, không thêm lượt hỏi Trạm).
// App tải ảnh thẳng từ máy chủ ảnh của Steam, lần lượt từng ảnh, giữ trong bộ nhớ cả phiên
// → lúc có lượt hạ gục là có ảnh ngay, popup không phải chờ.

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

var kpNeonOn = true // popup hạ gục kiểu Neon (tắt = quay lại khung rừng cũ)

var kpAv struct {
	sync.Mutex
	url  map[string]string    // tên (chữ thường) → link ảnh
	raw  map[string][]byte    // link → ảnh gốc (jpg)
	fail map[string]time.Time // link tải lỗi → thử lại sau 10 phút
	q    []string
	busy bool
}

func kpAvKey(n string) string { return strings.ToLower(strings.TrimSpace(n)) }

// chỉ nhận link ảnh của Steam
func kpAvOK(u string) bool {
	p, err := url.Parse(u)
	if err != nil || p.Scheme != "https" {
		return false
	}
	h := strings.ToLower(p.Hostname())
	return strings.HasSuffix(h, ".steamstatic.com") || strings.HasSuffix(h, ".akamaihd.net") || strings.HasSuffix(h, ".steamcontent.com")
}

func kpAvSet(list [][]string) {
	kpAv.Lock()
	if kpAv.url == nil || len(kpAv.url) > 3000 {
		kpAv.url = map[string]string{}
	}
	if kpAv.raw == nil || len(kpAv.raw) > 600 {
		kpAv.raw, kpAv.fail = map[string][]byte{}, map[string]time.Time{}
	}
	for _, p := range list {
		if len(p) < 2 {
			continue
		}
		k, u := kpAvKey(p[0]), strings.TrimSpace(p[1])
		if k == "" || !kpAvOK(u) {
			continue
		}
		kpAv.url[k] = u
		if _, ok := kpAv.raw[u]; ok {
			continue
		}
		if t, ok := kpAv.fail[u]; ok && time.Since(t) < 10*time.Minute {
			continue
		}
		dup := false
		for _, q := range kpAv.q {
			if q == u {
				dup = true
				break
			}
		}
		if !dup && len(kpAv.q) < 400 {
			kpAv.q = append(kpAv.q, u)
		}
	}
	start := !kpAv.busy && len(kpAv.q) > 0
	if start {
		kpAv.busy = true
	}
	kpAv.Unlock()
	if start {
		go kpAvLoop()
	}
}

func kpAvLoop() {
	defer func() {
		if r := recover(); r != nil {
			logf("ảnh đại diện: lỗi %v", r)
			kpAv.Lock()
			kpAv.busy = false
			kpAv.Unlock()
		}
	}()
	cl := &http.Client{Timeout: 8 * time.Second}
	n, bad := 0, 0
	for {
		kpAv.Lock()
		if len(kpAv.q) == 0 {
			kpAv.busy = false
			kpAv.Unlock()
			if n+bad > 0 {
				logf("ảnh đại diện: tải xong %d ảnh (%d lỗi)", n, bad)
			}
			return
		}
		u := kpAv.q[0]
		kpAv.q = kpAv.q[1:]
		kpAv.Unlock()
		b, err := kpAvGet(cl, u)
		kpAv.Lock()
		if err != nil || len(b) == 0 {
			kpAv.fail[u] = time.Now()
			bad++
		} else {
			kpAv.raw[u] = b
			n++
		}
		kpAv.Unlock()
		time.Sleep(150 * time.Millisecond)
	}
}

func kpAvGet(cl *http.Client, u string) ([]byte, error) {
	resp, err := cl.Get(u)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("http %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 400<<10))
}

// ảnh đại diện theo tên người chơi (nil = chưa có)
func kpAvImg(name string) *image.NRGBA {
	k := kpAvKey(name)
	if k == "" {
		return nil
	}
	kpAv.Lock()
	var raw []byte
	if kpAv.url != nil {
		raw = kpAv.raw[kpAv.url[k]]
	}
	kpAv.Unlock()
	if len(raw) == 0 {
		return nil
	}
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil
	}
	bd := src.Bounds()
	img := image.NewNRGBA(image.Rect(0, 0, bd.Dx(), bd.Dy()))
	draw.Draw(img, img.Bounds(), src, bd.Min, draw.Src)
	return img
}
