//go:build windows

package main

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/jpeg"
)

// 7.9.19: ngay trước khi app hiện (bấm TAB), chụp nhỏ màn hình game rồi gửi cho trang làm nền mờ (đứng yên)
func captureScreenBG(mon RECT) string {
	if mon.W() < 100 || mon.H() < 100 {
		return ""
	}
	w := int32(640)
	h := int32(int64(w) * int64(mon.H()) / int64(mon.W()))
	d := newDIB(w, h)
	if d == nil {
		return ""
	}
	defer d.free()
	scr, _, _ := pGetDC.Call(0)
	if scr == 0 {
		return ""
	}
	pSetStretchBltMode.Call(d.dc, 4) // HALFTONE
	r, _, _ := pStretchBlt.Call(d.dc, 0, 0, uintptr(w), uintptr(h), scr, uintptr(mon.Left), uintptr(mon.Top), uintptr(mon.W()), uintptr(mon.H()), 0x00CC0020)
	pReleaseDC.Call(0, scr)
	if r == 0 {
		return ""
	}
	img := image.NewRGBA(image.Rect(0, 0, int(w), int(h)))
	sum := 0
	for i := 0; i+3 < len(d.pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = d.pix[i+2], d.pix[i+1], d.pix[i], 255
		sum += int(d.pix[i]) + int(d.pix[i+1]) + int(d.pix[i+2])
	}
	if sum == 0 {
		logf("gamebg: ảnh chụp đen")
		return ""
	}
	var buf bytes.Buffer
	if jpeg.Encode(&buf, img, &jpeg.Options{Quality: 72}) != nil {
		return ""
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}
