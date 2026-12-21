package main

// 13/12: CHỖ ĐỨNG CHUNG CỦA CÁC POPUP MÉP PHẢI màn hình game — nhãn xổ số, kết quả xổ số, đếm ngược khởi động lại,
// chuỗi hạ gục, hồi sức T-Rex. Mỗi popup đang hiện ghi lại khung mình chiếm; popup đến sau tìm chỗ trống từ vị trí
// của nó trở xuống (né xuống dưới khung đang chiếm) → không bao giờ đè lên nhau (chủ server thấy 2 popup đè nhau khi bấm F2).

import "sync"

var (
	rsideMu sync.Mutex
	rsideM  = map[string]RECT{}
)

func rsideSet(id string, r RECT) {
	rsideMu.Lock()
	rsideM[id] = r
	rsideMu.Unlock()
}

func rsideDel(id string) {
	rsideMu.Lock()
	delete(rsideM, id)
	rsideMu.Unlock()
}

// rsideFindY: chỗ trống đầu tiên từ y0 trở xuống cho khung [x0, x1) cao h (bỏ qua khung của chính id);
// ok = false nếu phải xuống quá yMax (hết chỗ → chờ).
func rsideFindY(id string, x0, x1, y0, h, gap, yMax int32) (int32, bool) {
	rsideMu.Lock()
	defer rsideMu.Unlock()
	y := y0
	for i := 0; i < 10; i++ {
		moved := false
		for k, r := range rsideM {
			if k == id || r.Right <= x0 || r.Left >= x1 {
				continue
			}
			if y < r.Bottom+gap && y+h+gap > r.Top {
				y = r.Bottom + gap
				moved = true
			}
		}
		if !moved {
			break
		}
	}
	return y, y+h <= yMax
}
