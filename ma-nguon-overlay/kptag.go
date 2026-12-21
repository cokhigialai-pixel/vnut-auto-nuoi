package main

// z110 (12/12): TAG BANG HỘI trên popup hạ gục.
// Trạm gửi kèm trong /v1/online?av=1 (app vẫn hỏi 1 lần/phút như cũ, không thêm lượt hỏi Trạm):
//   gt: [[tên người đang chơi, tag bang, màu bang #rrggbb, cấp bang], ...]   gw: [[tag A, tag B], ...] các cặp bang đang chiến tranh
// Lúc có lượt hạ gục, popup tra theo tên → vẽ ô tag màu bang trước dòng loài; cùng bang → "HẠ NGƯỜI CÙNG BANG", 2 bang đang đánh nhau → "CHIẾN TRANH BANG".

import (
	"strconv"
	"strings"
	"sync"
)

type kpTagV struct {
	tag string
	col jpColor
}

var kpTg struct {
	sync.Mutex
	m   map[string]kpTagV
	war map[string]bool
}

func kpTagKey(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

func kpHexCol(h string) (jpColor, bool) {
	h = strings.TrimPrefix(strings.TrimSpace(h), "#")
	if len(h) != 6 {
		return jpColor{}, false
	}
	v, err := strconv.ParseUint(h, 16, 32)
	if err != nil {
		return jpColor{}, false
	}
	return jpColor{float32(v>>16&255) / 255, float32(v>>8&255) / 255, float32(v&255) / 255}, true
}

func kpTagSet(gt, gw [][]string) {
	m := map[string]kpTagV{}
	for _, r := range gt {
		if len(r) < 3 || strings.TrimSpace(r[0]) == "" || strings.TrimSpace(r[1]) == "" {
			continue
		}
		tag := strings.ToUpper(strings.TrimSpace(r[1]))
		if len(tag) > 4 {
			tag = tag[:4]
		}
		c, ok := kpHexCol(r[2])
		if !ok {
			c = jpColor{0.91, 0.71, 0.31}
		}
		m[kpTagKey(r[0])] = kpTagV{tag, c}
	}
	w := map[string]bool{}
	for _, r := range gw {
		if len(r) >= 2 {
			w[kpWarKey(r[0], r[1])] = true
		}
	}
	kpTg.Lock()
	kpTg.m, kpTg.war = m, w
	kpTg.Unlock()
}

func kpWarKey(a, b string) string {
	a, b = strings.ToUpper(strings.TrimSpace(a)), strings.ToUpper(strings.TrimSpace(b))
	if a > b {
		a, b = b, a
	}
	return a + "|" + b
}

// kpTagOf: tag + màu bang của người chơi theo tên (rỗng nếu không ở bang nào)
func kpTagOf(name string) (string, jpColor) {
	kpTg.Lock()
	defer kpTg.Unlock()
	if v, ok := kpTg.m[kpTagKey(name)]; ok {
		return v.tag, v.col
	}
	return "", jpColor{}
}

func kpAtWar(a, b string) bool {
	if a == "" || b == "" || a == b {
		return false
	}
	kpTg.Lock()
	defer kpTg.Unlock()
	return kpTg.war[kpWarKey(a, b)]
}
