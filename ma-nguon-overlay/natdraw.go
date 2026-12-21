//go:build windows

package main

// z171 (14/12): nền vẽ thẳng bằng Windows (GDI) cho các mục app — dùng lại cho việc bỏ dần WebView.
// Chỉ các hàm vẽ cơ bản: phông chữ, ô nền + viền, chữ. Vẽ vào DIB (type dib ở hud.go) rồi mới đưa lên màn.

import "unsafe"

// natFont: tạo phông chữ GDI cao px điểm ảnh, độ đậm weight (400 thường, 700/800 đậm), kiểu chữ face.
func natFont(px int32, weight int, face string) uintptr {
	f, _, _ := pCreateFontW.Call(uintptr(-px), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(u16(face))))
	return f
}

// natBox: tô ô r — nền fill, viền border dày bw điểm ảnh (bw=0 thì chỉ tô nền).
func natBox(dc uintptr, r RECT, fill, border uintptr, bw int32) {
	if bw > 0 {
		b, _, _ := pCreateSolidBrush.Call(border)
		pFillRect.Call(dc, uintptr(unsafe.Pointer(&r)), b)
		pDeleteObject.Call(b)
	}
	in := RECT{r.Left + bw, r.Top + bw, r.Right - bw, r.Bottom - bw}
	f, _, _ := pCreateSolidBrush.Call(fill)
	pFillRect.Call(dc, uintptr(unsafe.Pointer(&in)), f)
	pDeleteObject.Call(f)
}

// natText: viết chữ t trong ô r bằng phông font, màu col; flags = cờ DrawText (căn trái/giữa/phải...).
func natText(dc uintptr, r RECT, t string, font uintptr, col uintptr, flags uintptr) {
	of, _, _ := pSelectObject.Call(dc, font)
	pSetBkMode.Call(dc, 1)
	pSetTextColor.Call(dc, col)
	pDrawTextW.Call(dc, uintptr(unsafe.Pointer(u16(t))), ^uintptr(0), uintptr(unsafe.Pointer(&r)), flags)
	pSelectObject.Call(dc, of)
}

// natTextLS: như natText nhưng giãn chữ thêm ls điểm ảnh mỗi ký tự (cho các nhãn giãn cách).
func natTextLS(dc uintptr, r RECT, t string, font, col uintptr, flags uintptr, ls int32) {
	of, _, _ := pSelectObject.Call(dc, font)
	pSetBkMode.Call(dc, 1)
	pSetTextColor.Call(dc, col)
	if ls != 0 {
		pSetTextCharacterExtra.Call(dc, uintptr(ls))
	}
	pDrawTextW.Call(dc, uintptr(unsafe.Pointer(u16(t))), ^uintptr(0), uintptr(unsafe.Pointer(&r)), flags)
	if ls != 0 {
		pSetTextCharacterExtra.Call(dc, 0)
	}
	pSelectObject.Call(dc, of)
}

// natTW: bề rộng chữ t với phông font (điểm ảnh), giãn ls mỗi ký tự.
func natTW(dc uintptr, t string, font uintptr, ls int32) int32 {
	of, _, _ := pSelectObject.Call(dc, font)
	if ls != 0 {
		pSetTextCharacterExtra.Call(dc, uintptr(ls))
	}
	var sz struct{ cx, cy int32 }
	w := u16(t)
	pGetTextExtentPoint32W.Call(dc, uintptr(unsafe.Pointer(w)), uintptr(utf16Count(t)), uintptr(unsafe.Pointer(&sz)))
	if ls != 0 {
		pSetTextCharacterExtra.Call(dc, 0)
	}
	pSelectObject.Call(dc, of)
	return sz.cx
}
