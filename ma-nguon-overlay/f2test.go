//go:build windows

package main

// 13/12: PHÍM F2 — CHỈ CHỦ SERVER: thử các popup bên phải màn hình (và popup hồi sức T-Rex) ngay trong game.
// Mỗi lần bấm hiện 1 mục rồi chuyển sang mục kế tiếp:
//   ×2 → ×3 → ×4 → ×5 → HUYỀN THOẠI → đếm ngược khởi động lại → hồi sức T-Rex (đấu Triceratops) → nhãn xổ số → kết quả xổ số
//   → nghi liên minh → vùng x8 (đã vào vùng) → lại ×2…   (z124: thêm 2 mục cuối)
// Popup thử chỉ hiện trên máy này (không gửi Trạm, người khác không thấy). Chỉ giữ phím F2 khi tài khoản đang chơi game là chủ server
// và đang ở trong server VNUT — lúc khác F2 về game như bình thường.

import (
	"strings"
	"sync/atomic"
	"time"
)

const hkF2 = 4

var f2Owners = []string{"0", "0"} // Zeroth (chủ server) · Seven (tài khoản thử của chủ)

var (
	f2Step     atomic.Int32
	xsLblForce atomic.Int64 // unix nano: nhãn xổ số hiện tới lúc này (F2 thử)
	xsPopAbort atomic.Bool  // F2 bấm tiếp → cất popup kết quả xổ số đang hiện
)

// f2Clear: bấm F2 lần mới → cất mọi popup thử đang hiện (mỗi lần chỉ thấy 1 cái, không chồng lên nhau)
func f2Clear() {
	ksQ.Lock()
	keep := ksQ.queue[:0]
	for _, it := range ksQ.queue {
		if !it.test {
			keep = append(keep, it)
		}
	}
	ksQ.queue = keep
	ksQ.Unlock()
	ksCancelTest.Store(true)
	sbQ.Lock()
	keep2 := sbQ.queue[:0]
	for _, it := range sbQ.queue {
		if !it.test {
			keep2 = append(keep2, it)
		}
	}
	sbQ.queue = keep2
	sbQ.Unlock()
	sbCancelTest.Store(true)
	pPostMessageW.Call(hostWnd, wmWake, 0, 0)
	rsTestStop()
	bhStop()
	xsLblForce.Store(0)
	xsPopAbort.Store(true)
	f2AllHide() // z192: tấm xem tất cả popup (Ctrl+F2)
}

// ownerPlaying: tài khoản Steam đang chơi game là chủ server?
func ownerPlaying() bool {
	s, _ := gameSid.Load().(string)
	s = strings.TrimSpace(s)
	for _, o := range f2Owners {
		if s == o {
			return true
		}
	}
	return false
}

func f2Test() {
	if !ownerPlaying() {
		return
	}
	f2Clear()
	time.Sleep(320 * time.Millisecond) // chờ popup cũ trượt ra
	i := int(f2Step.Add(1)-1) % 13
	who := "Zeroth"
	tag, tagC := kpTagOf(who)
	sp := ksSpec{Name: who, Tag: tag, TagC: tagC, Sub: "Tyrannosaurus 100%", Vic: "Người chơi thử", Av: kpAvImg(who)}
	names := []string{"chuỗi ×2", "chuỗi ×3", "chuỗi ×4", "chuỗi ×5", "HUYỀN THOẠI (×7)", "đếm ngược khởi động lại", "hồi sức T-Rex đấu Triceratops", "nhãn xổ số", "kết quả xổ số", "nghi liên minh", "vùng x8", "nhóm đông (cả server)", "nhóm đông ở gần"}
	logf("F2 thử popup %d/13: %s", i+1, names[i])
	switch {
	case i <= 3:
		sp.N = i + 2
		ksAdd(sp, true)
	case i == 4:
		sp.N = 7
		ksAdd(sp, true)
	case i == 5:
		rsTestStart()
	case i == 6:
		h := 1080
		if g := findGameWindow(); g != 0 {
			if r, ok := gameClient(g); ok {
				h = int(r.H())
			}
		}
		evalApp("window.__vnutBH&&window.__vnutBH(2,612," + itoa(h) + ")")
	case i == 7:
		xsLblForce.Store(time.Now().Add(20 * time.Second).UnixNano())
	case i == 9:
		lmAdd(lmSpec{TA: "FOR", TB: "RLPN", CA: "#5b9cf5", CB: "#e0503f", NA: 6, NB: 3, ND: 3, NT: 2, P: 12, Test: true, Owner: true})
	case i == 10:
		z := zxNow()
		sp := zxSpec{Mode: 1, K: 8, Name: "Forks Plains", To: "06:00", Test: true}
		if z.On {
			sp.K, sp.Name, sp.To = z.K, z.Name, zxHHMM(z.To)
		}
		zxAdd(sp)
	case i == 11: // z159: NHÓM ĐÔNG — popup cả server thấy
		dgAdd(dgSpec{Kind: "dg", Ev: "new", N: 22, Act: "move", Head: "Đông Bắc", D: 1400, Dir: "Tây Nam", Test: true,
			Comp: []dgComp{{T: "FOR", C: "#5b9cf5", N: 12}, {T: "RLPN", C: "#e0503f", N: 7}, {N: 3}}})
	case i == 12: // z159: NHÓM ĐÔNG — báo riêng người ở gần (kèm giọng đọc)
		dgAdd(dgSpec{Kind: "dgn", Ev: "appr", N: 22, Act: "move", Head: "Tây", D: 450, Dir: "Đông", Test: true,
			Comp: []dgComp{{T: "FOR", C: "#5b9cf5", N: 12}, {T: "RLPN", C: "#e0503f", N: 7}, {N: 3}}})
		go voiceSayExact("Cẩn thận, nhóm đông người đang tiến về phía bạn, phía Đông.")
	case i == 8:
		xsPopShow(`{"d":"thử F2 ` + time.Now().Format("15:04:05") + `","n":[123,456,789],"c":[1,2,3],"nm":[["Zeroth"],["Seven","Tèo"],["Đu Đủ","GUCCI","Gareth"]],"s":57,"z":[1000,500,300],"me":[{"p":0,"n":123,"a":1000}]}`)
	}
}
