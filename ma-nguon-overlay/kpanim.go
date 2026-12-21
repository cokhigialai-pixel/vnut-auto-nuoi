package main

// Chuyển động popup HẠ GỤC (7.6.7, theo ý Zeroth):
//   - lượt mới chạy từ bên trái vào giữa (hơi trớn quá rồi dừng), đứng giữa 5 giây, rồi vụt sang phải, mờ dần biến mất;
//   - chỉ 1 khung đứng giữa: lượt sau chạy vào chạm khung đang đứng thì đá nó văng sang phải (bay vụt + hất nhẹ lên);
//   - nhiều lượt cùng lúc: vào lần lượt, cách nhau một chút; tối đa 3 lượt chờ (nhiều hơn thì bỏ lượt cũ, giữ 3 lượt mới nhất).
// Phần này chỉ tính toán vị trí (không gọi Win32) → chạy thử được ở máy khác để xem trước.

import (
	"math"
	"time"
)

const (
	kpShow    = 5 * time.Second         // đứng giữa màn hình 5 giây
	kpInDur   = 430 * time.Millisecond  // chạy từ trái vào giữa
	kpOutDur  = 320 * time.Millisecond  // hết giờ: vụt sang phải
	kpKickDur = 420 * time.Millisecond  // bị đá: văng sang phải
	kpGapIn   = 1300 * time.Millisecond // nhiều lượt cùng lúc: lượt sau vào cách lượt trước
	kpWait    = 3                       // tối đa 3 lượt chờ
)

type kpAnim struct {
	inAt, shownAt, outAt time.Time
	kicked               bool    // lượt đang chạy vào đã đá khung cũ chưa
	byKick               bool    // khung này rời đi vì bị đá
	outX                 float64 // x lúc bắt đầu rời đi
	gone                 bool
}

// vùng màn hình game: mép trái / phải, x giữa (mép trái khung), đỉnh, hệ số DPI
type kpGeo struct{ left, right, cx, top, k float64 }

func kpClamp(v float64) float64 { return math.Max(0, math.Min(1, v)) }

func kpEaseOutCubic(p float64) float64 { q := 1 - p; return 1 - q*q*q }

func kpEaseInCubic(p float64) float64 { return p * p * p }

// vượt quá đích một chút rồi lùi về (s = độ quá đà)
func kpEaseOutBack(p, s float64) float64 { q := p - 1; return 1 + q*q*((s+1)*q+s) }

func kpFrac(now, t0 time.Time, d time.Duration) float64 {
	return kpClamp(float64(now.Sub(t0)) / float64(d))
}

// thêm lượt mới vào đầu danh sách (mới nhất ở đầu)
func kpStart(list []*kpAnim, a *kpAnim, now time.Time) []*kpAnim {
	a.inAt = now
	return append([]*kpAnim{a}, list...)
}

// đang có lượt chạy vào chưa tới giữa?
func kpEntering(list []*kpAnim) bool {
	for _, a := range list {
		if !a.gone && a.outAt.IsZero() && a.shownAt.IsZero() {
			return true
		}
	}
	return false
}

// tính vị trí từng khung lúc now: x (mép trái), y (mép trên), độ đậm 0..1. Khung xong việc → gone = true.
func kpTick(list []*kpAnim, g kpGeo, w float64, now time.Time) (xs, ys, al []float64) {
	// hết 5 giây → vụt ra
	for _, a := range list {
		if !a.gone && a.outAt.IsZero() && !a.shownAt.IsZero() && now.Sub(a.shownAt) >= kpShow {
			a.outAt, a.outX = now, g.cx
		}
	}
	x0 := g.left - w - 30*g.k
	xs, ys, al = make([]float64, len(list)), make([]float64, len(list)), make([]float64, len(list))
	// khung đang chạy vào: tính trước để biết lúc chạm khung đang đứng
	for i, a := range list {
		if a.gone || !a.outAt.IsZero() || !a.shownAt.IsZero() {
			continue
		}
		p := kpFrac(now, a.inAt, kpInDur)
		x := x0 + (g.cx-x0)*kpEaseOutBack(p, 0.9)
		if !a.kicked && (x+w >= g.cx+6*g.k || p >= 1) { // mép phải chạm khung đang đứng → đá văng sang phải
			a.kicked = true
			for _, o := range list {
				if o != a && !o.gone && o.outAt.IsZero() && !o.shownAt.IsZero() {
					o.outAt, o.outX, o.byKick = now, g.cx, true
				}
			}
		}
		if p >= 1 {
			a.shownAt = now
		}
		xs[i], ys[i], al[i] = x, g.top, kpClamp(p/0.3) // hiện dần lúc mới vào (máy 2 màn hình: không lộ khung ở màn hình bên cạnh)
	}
	for i, a := range list {
		if a.gone || (a.outAt.IsZero() && a.shownAt.IsZero()) {
			continue
		}
		x, y, alpha := g.cx, g.top, 1.0
		if !a.outAt.IsZero() {
			if a.byKick { // bị đá: văng nhanh ngay từ đầu, hất nhẹ lên, mờ dần
				p := kpFrac(now, a.outAt, kpKickDur)
				x = a.outX + (g.right+60*g.k-a.outX)*kpEaseOutCubic(p)
				y = g.top - 26*g.k*math.Sin(math.Pi*0.5*p)
				alpha = 1 - kpClamp((p-0.35)/0.65)
				if p >= 1 {
					a.gone = true
				}
			} else { // hết giờ: vụt sang phải, nhanh dần
				p := kpFrac(now, a.outAt, kpOutDur)
				x = a.outX + (g.right+40*g.k-a.outX)*kpEaseInCubic(p)
				alpha = 1 - kpClamp((p-0.45)/0.55)
				if p >= 1 {
					a.gone = true
				}
			}
		}
		xs[i], ys[i], al[i] = x, y, alpha
	}
	return
}
