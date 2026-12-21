package main

// z159 (13/12 23:04, chủ server): POPUP "NHÓM ĐÔNG" — chống liên minh. Trạm chuyển tiếp v26 báo khi ≥ 20 người đứng / đi sát nhau
// liên tục 2 phút. Cùng họ với popup nghi liên minh mẫu 10 (đầu bảng "TRẠM GIÁM SÁT", nền tối, góc vuông), cao hơn 1 dòng.
//   · dgSpec.Kind "dg"  — cả server: bao nhiêu người, gồm bang nào, đang làm gì, cách mình bao xa + hướng nào
//   · dgSpec.Kind "dgn" — riêng người ở gần nhóm: cách bao xa, hướng nào, có đang tiến về phía mình không (đầu bảng đỏ)
// Chỉ vẽ (không gọi Windows) → xem trước được trên máy khác. Đơn vị: khung dgW × dgH. Chữ người chơi thấy: không nhắc chủ server / app quản lý.

import "math"

const (
	dgW, dgH   = 460.0, 112.0
	dgMX, dgMY = 10.0, 10.0
	dgCW, dgCH = dgW - 2*dgMX, dgH - 2*dgMY
)

type dgComp struct {
	T string // tag bang ("" = không vào bang)
	C string // màu bang "#rrggbb"
	N int
}

type dgSpec struct {
	Kind string // "dg" · "dgn"
	Ev   string // dg: new · grow · move · hunt — dgn: near · appr
	N    int
	Act  string // stay · move · fight · hunt
	K    int    // số người bị hạ trong 5 phút qua
	Comp []dgComp
	D    int    // cách mép nhóm (m), < 0 = không biết
	Dir  string // hướng từ mình tới nhóm (Bắc, Đông Bắc…), "" = không biết
	Head string // hướng nhóm đang đi
	Me   bool   // mình đang ở trong nhóm
	Test bool
}

func dgDistTxt(m int) string {
	if m < 1000 {
		return itoa(int(math.Round(float64(m)/10))*10) + " m"
	}
	k := int(math.Round(float64(m) / 100))
	if k%10 == 0 || k >= 100 {
		return itoa(int(math.Round(float64(k)/10))) + " km"
	}
	return itoa(k/10) + "," + itoa(k%10) + " km"
}

func dgActTxt(sp dgSpec) string {
	switch sp.Act {
	case "move":
		if sp.Head != "" {
			return "Đang di chuyển về hướng " + sp.Head
		}
		return "Đang di chuyển"
	case "fight":
		return "Đang giao tranh"
	case "hunt":
		if sp.K > 0 {
			return "Đang đi săn · vừa hạ " + itoa(sp.K) + " người"
		}
		return "Đang đi săn"
	}
	return "Đang đứng tụ tập"
}

func dgTitle(sp dgSpec) string {
	if sp.Kind == "dgn" {
		if sp.Ev == "appr" {
			return "NHÓM ĐÔNG ĐANG TỚI GẦN BẠN"
		}
		return "NHÓM ĐÔNG Ở GẦN BẠN"
	}
	switch sp.Ev {
	case "grow":
		return "NHÓM ĐÔNG TĂNG LÊN"
	case "move":
		return "NHÓM ĐÔNG ĐANG DI CHUYỂN"
	case "hunt":
		return "NHÓM ĐÔNG ĐANG ĐI SĂN"
	}
	return "PHÁT HIỆN NHÓM ĐÔNG"
}

func dgBuild(w, h int, sp dgSpec) []byte {
	u := float64(w) / dgW
	U := func(v float64) float64 { return v * u }
	X := func(v float64) float64 { return U(dgMX + v) }
	Y := func(v float64) float64 { return U(dgMY + v) }
	c := &jpCanvas{w, h, make([]float32, w*h*4)}
	white, soft := jpColor{1, 1, 1}, ksHex("e6dcf0")
	near := sp.Kind == "dgn"
	box := kpPoly{{X(0), Y(0)}, {X(dgCW), Y(0)}, {X(dgCW), Y(dgCH)}, {X(0), Y(dgCH)}}
	lm2Shadow(c, w, h, func(px, py float64) float32 { return cov(box.sd(px, py)) }, u)
	top, bot := "0f1a1f", "070d10"
	if near {
		top, bot = "1f1110", "0d0706"
	}
	ksPolyFill(c, box, func(_, py float64) jpColor {
		return ksGrad((py-Y(0))/U(dgCH), []float64{0, 1}, []jpColor{ksHex(top), ksHex(bot)})
	})
	// đầu bảng
	bar, ink, hot := ksHex("1d3a44"), ksHex("8eecf5"), ksHex("ff6b4a")
	if near {
		bar, ink = ksHex("5a1a12"), ksHex("ffc2b3")
		xsFrame(c, X(0), Y(0), X(dgCW), Y(dgCH), math.Max(1, U(1.4)), hot)
	}
	xsRect(c, X(0), Y(0), X(dgCW), Y(22), bar, 1)
	badge := jpText(itoa(sp.N)+" NGƯỜI", "sans", U(11.5), 800)
	bx0 := X(dgCW-6) - badge.adv - U(10)
	xsRect(c, bx0, Y(4), X(dgCW-6), Y(18), hot, 1)
	xsTxt(c, badge, bx0+U(5), Y(15.5), ksHex("1a0603"))
	ht, _ := jpFit("TRẠM GIÁM SÁT  ·  "+dgTitle(sp), "sans", U(11), bx0-U(10)-X(10), 0.7, 800)
	xsTxt(c, ht, X(10), Y(15.5), ink)

	// ô bang: [TAG] số người · không bang: "Không bang N" — hết chỗ thì "+N bang"
	chips := func(x, yb, em float64, maxX float64) {
		for i, k := range sp.Comp {
			if x > maxX-U(60) {
				if left := len(sp.Comp) - i; left > 0 {
					xsTxt(c, jpText("+"+itoa(left)+" nhóm khác", "sans", em*0.78, 700), x, yb, soft)
				}
				return
			}
			if k.T == "" {
				m := jpText("Không bang "+itoa(k.N), "sans", em*0.82, 700)
				xsTxt(c, m, x, yb, soft)
				x += m.adv + U(12)
				continue
			}
			col := ksHex("8eecf5")
			if len(k.C) == 7 && k.C[0] == '#' {
				col = ksHex(k.C[1:])
			}
			x += lm2Chip(c, x, yb, em, k.T, col, u) + U(5)
			m := jpText(itoa(k.N), "sans", em*0.92, 800)
			xsTxt(c, m, x, yb, white)
			x += m.adv + U(12)
		}
	}
	rel := ""
	if sp.Me {
		rel = "Bạn đang ở trong nhóm này — cả server đã được báo"
	} else if sp.D >= 0 {
		rel = "Cách bạn " + dgDistTxt(sp.D)
		if sp.Dir != "" {
			rel += " về phía " + sp.Dir
		}
	}
	if near {
		// dòng to: cách bao xa · hướng nào
		big := "Cách bạn " + dgDistTxt(sp.D)
		if sp.D < 0 {
			big = "Ở rất gần bạn"
		}
		if sp.Dir != "" {
			big += "  ·  phía " + sp.Dir
		}
		bm, _ := jpFit(big, "sans", U(19), U(dgCW-20), 0.6, 800)
		xsTxt(c, bm, X(10), Y(46), white)
		line := itoa(sp.N) + " người  ·  "
		lc := soft
		if sp.Ev == "appr" {
			line += "Đang tiến về phía bạn"
			lc = ksHex("ff9a80")
		} else {
			line += dgActTxt(sp)
		}
		lm, _ := jpFit(line, "sans", U(13), U(dgCW-20), 0.7, 700)
		xsTxt(c, lm, X(10), Y(66), lc)
		chips(X(10), Y(86), U(13), X(dgCW-10))
	} else {
		chips(X(10), Y(46), U(15), X(dgCW-10))
		am, _ := jpFit(dgActTxt(sp), "sans", U(13), U(dgCW-20), 0.7, 700)
		xsTxt(c, am, X(10), Y(67), soft)
		if rel != "" {
			rc := ksHex("ffb38a")
			if sp.Me {
				rc = ksHex("ff8a70")
			}
			rm, _ := jpFit(rel, "sans", U(13), U(dgCW-20), 0.7, 800)
			xsTxt(c, rm, X(10), Y(87), rc)
		}
	}
	out := make([]byte, w*h*4)
	xsToBGRA(c, out)
	return out
}
