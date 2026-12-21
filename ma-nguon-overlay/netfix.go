package main

// z71: VƯỢT CHẶN STEAM Ở VIỆT NAM (tự động, người chơi không phải làm gì)
// Nhà mạng VN chặn Steam chủ yếu bằng DNS (máy hỏi tên steamcommunity.com thì DNS nhà mạng trả "không có" → trang đăng nhập
// Steam không mở được → không đăng nhập được app / kho / ngoại hình). Cách xử lý:
//   1. Mọi khung web của app (app, cửa sổ đăng nhập, khung kho / ngoại hình, voice) dùng DNS AN TOÀN qua HTTPS (DoH) của
//      Cloudflare / Google: hỏi tên miền qua kết nối mã hoá, nhà mạng không đọc / không sửa được. Chế độ "tự động": DoH hỏng thì
//      vẫn dùng DNS thường (không bao giờ làm app mất mạng). Ghi vào "Local State" của hồ sơ WebView2 trước khi mở trình duyệt.
//   2. Mở app xong ~12 giây: app tự so DNS nhà mạng với DNS an toàn cho steamcommunity.com → biết mạng có chặn Steam không,
//      ghi nhật ký; khung web thử mở Steam để biết DoH có tác dụng không.
//   3. Mạng chặn Steam → đăng nhập Steam (khi web cũ sập, đăng nhập qua Trạm) mở trong CỬA SỔ CỦA APP (có DoH) thay vì
//      trình duyệt của máy (trình duyệt dùng DNS nhà mạng → bị chặn).

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"
)

const dohTemplates = "https://chrome.cloudflare-dns.com/dns-query https://dns.google/dns-query{?dns}"

var steamDNSBlocked atomic.Bool

// wvSecureDNS: bật DoH (tự động, có dự phòng) trong Local State của hồ sơ WebView2 — gọi TRƯỚC khi tạo môi trường WebView2
func wvSecureDNS(udf string) {
	if os.Getenv("VNUT_NO_DOH") == "1" {
		return
	}
	dir := filepath.Join(udf, "EBWebView")
	p := filepath.Join(dir, "Local State")
	m := map[string]any{}
	if b, err := os.ReadFile(p); err == nil {
		dec := json.NewDecoder(bytes.NewReader(b))
		dec.UseNumber() // giữ nguyên số lớn (không làm tròn kiểu float)
		if dec.Decode(&m) != nil {
			logf("dns: không đọc được Local State → giữ nguyên (không bật DNS an toàn lần này)")
			return
		}
	} else if !os.IsNotExist(err) {
		return
	}
	d, _ := m["dns_over_https"].(map[string]any)
	if d == nil {
		d = map[string]any{}
	}
	if d["mode"] == "automatic" && d["templates"] == dohTemplates {
		logf("dns: DNS an toàn (DoH) đã bật")
		return
	}
	d["mode"], d["templates"] = "automatic", dohTemplates
	m["dns_over_https"] = d
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if enc.Encode(m) != nil {
		return
	}
	_ = os.MkdirAll(dir, 0o755)
	tmp := p + ".vnut"
	if os.WriteFile(tmp, bytes.TrimSpace(buf.Bytes()), 0o644) != nil {
		return
	}
	if err := os.Rename(tmp, p); err != nil {
		_ = os.Remove(tmp)
		logf("dns: không ghi được Local State: %v", err)
		return
	}
	logf("dns: đã bật DNS an toàn (DoH Cloudflare / Google, tự động, có dự phòng) cho mọi khung web của app")
}

// dohLookup: hỏi địa chỉ IPv4 của tên miền qua DNS an toàn (JSON) — Cloudflare, hỏng thì Google
func dohLookup(name string) ([]string, error) {
	cl := &http.Client{Timeout: 5 * time.Second}
	var last error
	for _, u := range []string{"https://cloudflare-dns.com/dns-query?type=A&name=", "https://dns.google/resolve?type=A&name="} {
		req, _ := http.NewRequest("GET", u+name, nil)
		req.Header.Set("Accept", "application/dns-json")
		r, err := cl.Do(req)
		if err != nil {
			last = err
			continue
		}
		b, _ := io.ReadAll(io.LimitReader(r.Body, 64<<10))
		r.Body.Close()
		var v struct {
			Status int `json:"Status"`
			Answer []struct {
				Type int    `json:"type"`
				Data string `json:"data"`
			} `json:"Answer"`
		}
		if json.Unmarshal(b, &v) != nil {
			last = io.ErrUnexpectedEOF
			continue
		}
		var out []string
		for _, a := range v.Answer {
			if a.Type == 1 {
				out = append(out, a.Data)
			}
		}
		return out, nil
	}
	return nil, last
}

// bogusIP: địa chỉ không thể là máy chủ Steam (nhà mạng trả về để chặn: 0.0.0.0, 127.x, mạng nội bộ…)
func bogusIP(s string) bool {
	ip := net.ParseIP(s)
	return ip == nil || ip.IsUnspecified() || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()
}

// netDiag: mở app ~12 giây → so DNS nhà mạng với DNS an toàn cho các tên miền đăng nhập Steam / IslePilot
func netDiag() {
	time.Sleep(12 * time.Second)
	blocked := false
	var rep []string
	for _, h := range []string{"steamcommunity.com", "login.steampowered.com", "islepilot.eu"} {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		sys, err := net.DefaultResolver.LookupHost(ctx, h)
		cancel()
		doh, derr := dohLookup(h)
		bad := false
		switch {
		case err != nil && derr == nil && len(doh) > 0:
			bad = true // DNS nhà mạng nói "không có", DNS an toàn có → bị chặn
		case err == nil:
			for _, s := range sys {
				if bogusIP(s) {
					bad = true
				}
			}
		}
		if bad && h != "islepilot.eu" {
			blocked = true
		}
		st := "bình thường"
		if bad {
			st = "BỊ CHẶN"
		}
		sysS := strings.Join(sys, ",")
		if err != nil {
			sysS = "lỗi (" + shortErr(err) + ")"
		}
		dohS := strings.Join(doh, ",")
		if derr != nil {
			dohS = "lỗi (" + shortErr(derr) + ")"
		}
		rep = append(rep, h+": mạng="+sysS+" · an toàn="+dohS+" → "+st)
	}
	steamDNSBlocked.Store(blocked)
	logf("mạng: %s", strings.Join(rep, " | "))
	if blocked {
		logf("mạng: nhà mạng đang chặn Steam bằng DNS → khung web của app dùng DNS an toàn; đăng nhập Steam mở trong cửa sổ app")
	}
	// khung web của app thử mở Steam (qua DNS an toàn của WebView2)
	go evalApp(`(async()=>{const t=async u=>{try{await fetch(u,{mode:'no-cors',cache:'no-store'});return 1}catch(e){return 0}};const q='?'+Date.now();const r={steam:await t('https://steamcommunity.com/favicon.ico'+q),login:await t('https://login.steampowered.com/favicon.ico'+q),islepilot:await t('https://islepilot.eu/favicon.ico'+q)};try{host({cmd:'jslog',msg:'mạng (khung web của app, có DNS an toàn): '+JSON.stringify(r)})}catch(e){}})()`)
}

func shortErr(err error) string {
	s := err.Error()
	if i := strings.LastIndex(s, ": "); i >= 0 {
		s = s[i+2:]
	}
	if len(s) > 60 {
		s = s[:60]
	}
	return s
}

// navErrWatch: z71 — trang chính của khung (kho / ngoại hình / cửa sổ đăng nhập) không mở được (mạng chặn Steam, máy chủ trang
// không trả lời, mất mạng…) → thay trang lỗi tiếng Anh của trình duyệt bằng bảng tiếng Việt + nút THỬ LẠI (không để khung trắng / treo)
//
// z87: SỬA VÒNG LẶP VÔ TẬN. Bản trước: khi 2 lượt chuyển trang chồng nhau mà một lượt hỏng (vd đang tự đăng nhập Steam thì app đổi
// tài khoản / mở kho), bảng báo lỗi của app chen vào làm lượt kia bị huỷ → lượt bị huỷ lại báo "hỏng" → app lại thay bảng báo lỗi →
// bảng mới huỷ bảng cũ → … khoảng 100 lần / giây không dừng tới khi tắt app (kho không mở được nữa, tốn CPU, nhật ký phình 30 MB / giờ).
// Giờ: (1) nhớ mã từng lượt chuyển trang — lượt do chính bảng báo lỗi tạo ra thì bỏ qua; (2) mỗi khung tối đa 3 bảng báo lỗi / 10 giây.
func navErrWatch(view uintptr, retry func() string, onFail ...func(u string, st int32)) {
	var (
		mu      sync.Mutex
		mine    = map[uint64]bool{}   // lượt chuyển trang của chính bảng báo lỗi (NavigateToString)
		uris    = map[uint64]string{} // địa chỉ của từng lượt đang chạy
		recent  []time.Time           // các lần vừa thay bảng báo lỗi
		skipped int
	)
	var tok0, tok [8]byte
	comCall(view, 7, newHandler(false, func(sender, args uintptr) uintptr { // add_NavigationStarting
		var id uint64
		comCall(args, 9, uintptr(unsafe.Pointer(&id))) // get_NavigationId
		var p uintptr
		u := ""
		if int32(comCall(args, 3, uintptr(unsafe.Pointer(&p)))) >= 0 && p != 0 { // get_Uri
			u = wstrFree(p)
		}
		lu := strings.ToLower(u)
		if len(lu) > 12 {
			lu = lu[:12]
		}
		mu.Lock()
		if len(uris) > 64 { // không để phình: các lượt cũ không còn dùng
			uris, mine = map[uint64]string{}, map[uint64]bool{}
		}
		if len(u) > 300 {
			u = u[:300]
		}
		uris[id] = u
		if strings.HasPrefix(lu, "data:") || strings.HasPrefix(lu, "about:") {
			mine[id] = true
		}
		mu.Unlock()
		return 0
	}), uintptr(unsafe.Pointer(&tok0[0])))
	comCall(view, 15, newHandler(false, func(sender, args uintptr) uintptr { // add_NavigationCompleted
		var id uint64
		comCall(args, 5, uintptr(unsafe.Pointer(&id))) // get_NavigationId
		mu.Lock()
		own, u0 := mine[id], uris[id]
		delete(mine, id)
		delete(uris, id)
		mu.Unlock()
		if own { // bảng báo lỗi của app (hiện xong, hoặc bị trang khác chen ngang) — không phải trang hỏng
			return 0
		}
		var ok int32
		comCall(args, 3, uintptr(unsafe.Pointer(&ok))) // get_IsSuccess
		if ok != 0 {
			return 0
		}
		var st int32
		comCall(args, 4, uintptr(unsafe.Pointer(&st))) // get_WebErrorStatus
		if st == 14 { // bị huỷ vì đã chuyển sang trang khác — bình thường
			return 0
		}
		u := u0
		if u == "" {
			var p uintptr
			if int32(comCall(sender, 4, uintptr(unsafe.Pointer(&p)))) >= 0 && p != 0 { // get_Source
				u = wstrFree(p)
			}
		}
		lu := strings.ToLower(u)
		if strings.HasPrefix(lu, "data:") || strings.HasPrefix(lu, "about:") {
			return 0
		}
		now := time.Now()
		mu.Lock()
		k := 0
		for _, t := range recent {
			if now.Sub(t) < 10*time.Second {
				recent[k] = t
				k++
			}
		}
		recent = recent[:k]
		if len(recent) >= 3 { // lỗi dồn dập → không thay bảng báo lỗi nữa (bảng đang hiện vẫn còn đó), chỉ ghi nhật ký 1 dòng
			skipped++
			first := skipped == 1
			mu.Unlock()
			if first {
				logf("khung web: lỗi lặp lại quá nhanh (%s · mã lỗi %d) → tạm không thay bảng báo lỗi", u, st)
			}
			return 0
		}
		recent = append(recent, now)
		sk := skipped
		skipped = 0
		mu.Unlock()
		if sk > 0 {
			logf("khung web: đã bỏ qua %d lần lỗi lặp", sk)
		}
		logf("khung web: không mở được %s (mã lỗi %d)", u, st)
		for _, f := range onFail { // z77: báo cho nơi dùng khung (vd hồ sơ app hiện "mạng chặn Steam" thay vì "đang tự đăng nhập…" mãi)
			f(lu, st)
		}
		comCall(sender, 6, uintptr(unsafe.Pointer(u16(navErrHTML(lu, st, retry()))))) // NavigateToString
		return 0
	}), uintptr(unsafe.Pointer(&tok[0])))
}

func navErrHTML(u string, st int32, again string) string {
	steam := strings.Contains(u, "steamcommunity.com") || strings.Contains(u, "steampowered.com")
	t, d := "KHÔNG MỞ ĐƯỢC TRANG", "Mạng đang chập chờn hoặc trang chưa trả lời. Bấm THỬ LẠI."
	switch {
	case steam:
		t = "KHÔNG MỞ ĐƯỢC TRANG ĐĂNG NHẬP STEAM"
		d = "Nhà mạng đang chặn Steam. App đã tự bật đường vượt chặn — bấm THỬ LẠI. Nếu vẫn không được: bật ứng dụng 1.1.1.1 (chế độ WARP) hoặc VPN, đăng nhập 1 lần (xong tắt đi cũng được) rồi bấm THỬ LẠI."
	case strings.Contains(u, "islepilot.eu"):
		t = "MÁY CHỦ KHO / NGOẠI HÌNH CHƯA TRẢ LỜI"
		d = "Trang kho khủng long đang bận hoặc mạng chập chờn. Bấm THỬ LẠI sau vài giây."
	}
	if st == 13 && !steam { // không tìm thấy tên miền
		d = "Không tìm thấy địa chỉ trang (lỗi DNS của mạng). Kiểm tra mạng rồi bấm THỬ LẠI."
	}
	esc := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")
	return `<!doctype html><html><head><meta charset="utf-8"><style>html,body{margin:0;height:100%;background:#132326;color:#e6eef0;font:600 15px/1.6 "Segoe UI",Arial,sans-serif}` +
		`.b{position:absolute;left:50%;top:50%;transform:translate(-50%,-50%);width:min(560px,90vw);padding:26px 28px;border:1px solid #528a90;background:#0a1213;text-align:center}` +
		`h1{margin:0 0 10px;color:#8eecf5;font:800 16px/1.4 "Segoe UI",Arial,sans-serif;letter-spacing:.12em}p{margin:0 0 18px;color:#c9d4d6}` +
		`a{display:inline-block;padding:10px 26px;border:1px solid #8eecf5;background:#8eecf5;color:#04161a;text-decoration:none;font:800 13px "Segoe UI",Arial,sans-serif;letter-spacing:.14em}` +
		`small{display:block;margin-top:14px;color:#7fa9ae;font:500 11px "Segoe UI",Arial,sans-serif}</style></head><body><div class="b"><h1>` + esc.Replace(t) + `</h1><p>` + esc.Replace(d) +
		`</p><a href="` + esc.Replace(again) + `">THỬ LẠI</a><small>mã lỗi ` + itoa(int(st)) + `</small></div></body></html>`
}
