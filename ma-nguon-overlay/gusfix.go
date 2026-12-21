package main

import (
	"strings"
	"unicode/utf16"
)

// gusFix (z288): trong nội dung GameUserSettings.ini của game, các dòng FullscreenMode / LastConfirmedFullscreenMode đang = 2
// (chế độ cửa sổ) → đổi thành 1 (không viền). Chỉ đụng đúng các dòng đó, trong mục có tên chứa "UserSettings"; giữ nguyên mọi
// thứ khác, kiểu xuống dòng và bảng mã của tệp (UTF-8, UTF-8 có BOM, UTF-16 LE có BOM).
func gusFix(src []byte) (out []byte, changed bool) {
	u16le := len(src) >= 2 && src[0] == 0xFF && src[1] == 0xFE
	var text, bom string
	if u16le {
		b := src[2:]
		u := make([]uint16, 0, len(b)/2)
		for i := 0; i+1 < len(b); i += 2 {
			u = append(u, uint16(b[i])|uint16(b[i+1])<<8)
		}
		text = string(utf16.Decode(u))
	} else {
		text = string(src)
		if strings.HasPrefix(text, "\xEF\xBB\xBF") {
			bom, text = "\xEF\xBB\xBF", text[3:]
		}
	}
	lines := strings.Split(text, "\n")
	inSec := false
	for i, ln := range lines {
		t := strings.TrimSpace(ln)
		if strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") {
			inSec = strings.Contains(strings.ToLower(t), "usersettings")
			continue
		}
		if !inSec {
			continue
		}
		eq := strings.IndexByte(ln, '=')
		if eq <= 0 {
			continue
		}
		key := strings.TrimSpace(ln[:eq])
		if !strings.EqualFold(key, "FullscreenMode") && !strings.EqualFold(key, "LastConfirmedFullscreenMode") {
			continue
		}
		if strings.TrimSpace(ln[eq+1:]) != "2" {
			continue
		}
		nl := ln[:eq+1] + "1"
		if strings.HasSuffix(ln, "\r") {
			nl += "\r"
		}
		lines[i], changed = nl, true
	}
	if !changed {
		return src, false
	}
	text = strings.Join(lines, "\n")
	if u16le {
		u := utf16.Encode([]rune(text))
		out = make([]byte, 2, 2+len(u)*2)
		out[0], out[1] = 0xFF, 0xFE
		for _, c := range u {
			out = append(out, byte(c), byte(c>>8))
		}
		return out, true
	}
	return []byte(bom + text), true
}
