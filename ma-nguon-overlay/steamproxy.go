package main

// z119: VƯỢT CHẶN STEAM NGAY TRONG APP (không qua Trạm, không qua máy chủ nào khác)
// Từ 10/2026 nhà mạng VN chặn Steam ở tầng kết nối (đọc tên trang Steam trong gói bắt tay TLS đầu tiên rồi cắt) → đổi DNS
// không đủ. Trang đăng nhập Steam là đường bắt buộc để đăng nhập kho / ngoại hình IslePilot (và đăng nhập app).
// Cách làm (giống GoodbyeDPI / SpoofDPI, chạy hoàn toàn trên máy người chơi):
//   - App mở 1 cổng trung chuyển nhỏ ở 127.0.0.1. Mọi khung web của app chỉ đi qua cổng này cho các trang của Steam
//     (steamcommunity.com, *.steampowered.com, *.steamstatic.com) — trang khác đi thẳng như cũ (tệp PAC).
//   - Cổng trung chuyển hỏi địa chỉ Steam bằng DNS an toàn (DoH), nối thẳng tới Steam, rồi CẮT gói bắt tay đầu tiên
//     (ClientHello) làm 2 mảnh TLS ngay giữa tên trang → bộ lọc của nhà mạng không đọc được tên Steam. Nội dung vẫn
//     mã hoá đầu-cuối giữa khung web và Steam (app không đọc được mật khẩu / phiên Steam).
//   - Cắt mảnh không qua được (máy chủ không trả lời) → tự thử lại kiểu thường; nhớ kiểu nào chạy cho từng trang.

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

var (
	spPort  int
	spModes sync.Map // host → "frag" | "plain"
	spDNS   sync.Map // host → spDNSEnt
	spLogMu sync.Mutex
	spLog   = map[string]bool{}
	spUpPort = "443" // cổng Steam (đổi được khi chạy thử)
)

type spDNSEnt struct {
	ips []string
	at  time.Time
}

// spSteamHost: chỉ các tên miền của Steam mới đi qua cổng trung chuyển
func spSteamHost(h string) bool {
	h = strings.ToLower(strings.TrimSuffix(h, "."))
	for _, d := range []string{"steamcommunity.com", "steampowered.com", "steamstatic.com", "steam.tv", "steamusercontent.com", "steamcontent.com", "steamserver.net"} {
		if h == d || strings.HasSuffix(h, "."+d) {
			return true
		}
	}
	switch h { // z181: ảnh / tệp của trang đăng nhập Steam còn nằm ở vài máy Akamai cũ
	case "steamcommunity-a.akamaihd.net", "steamcdn-a.akamaihd.net", "steamuserimages-a.akamaihd.net", "cdn.cloudflare.steamstatic.com":
		return true
	}
	return false
}

const spPAC = `function FindProxyForURL(url, host) {
  host = host.toLowerCase();
  if (host == "steamcommunity.com" || dnsDomainIs(host, ".steamcommunity.com") ||
      host == "steampowered.com" || dnsDomainIs(host, ".steampowered.com") ||
      host == "steamstatic.com" || dnsDomainIs(host, ".steamstatic.com") ||
      host == "steam.tv" || dnsDomainIs(host, ".steam.tv") ||
      dnsDomainIs(host, ".steamusercontent.com") || dnsDomainIs(host, ".steamcontent.com") || dnsDomainIs(host, ".steamserver.net") ||
      host == "steamcommunity-a.akamaihd.net" || host == "steamcdn-a.akamaihd.net" || host == "steamuserimages-a.akamaihd.net")
    return "PROXY 127.0.0.1:%d; DIRECT";
  return "DIRECT";
}`

// steamProxyStart: mở cổng trung chuyển, trả địa chỉ tệp PAC cho khung web (rỗng = không bật được → mọi thứ đi thẳng như cũ)
func steamProxyStart() string {
	if os.Getenv("VNUT_NO_STEAMPROXY") == "1" {
		return ""
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		logf("vượt chặn Steam: không mở được cổng trung chuyển: %v", err)
		return ""
	}
	spPort = ln.Addr().(*net.TCPAddr).Port
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				time.Sleep(200 * time.Millisecond)
				continue
			}
			go spHandle(c)
		}
	}()
	logf("vượt chặn Steam: cổng trung chuyển 127.0.0.1:%d (chỉ dùng cho trang Steam)", spPort)
	return fmt.Sprintf("http://127.0.0.1:%d/vnut.pac", spPort)
}

func spHandle(c net.Conn) {
	defer func() {
		if r := recover(); r != nil {
			logf("vượt chặn Steam: lỗi lạ %v", r)
		}
	}()
	_ = c.SetDeadline(time.Now().Add(40 * time.Second))
	br := bufio.NewReader(c)
	req, err := http.ReadRequest(br)
	if err != nil {
		c.Close()
		return
	}
	if req.Method != http.MethodConnect {
		if req.URL.Path == "/vnut.pac" && (req.URL.Host == "" || strings.HasPrefix(req.Host, "127.0.0.1")) {
			spNote("pac", "vượt chặn Steam: khung web đã tải tệp PAC (cổng trung chuyển đang được dùng)") // z173 chẩn đoán
			body := fmt.Sprintf(spPAC, spPort)
			fmt.Fprintf(c, "HTTP/1.1 200 OK\r\nContent-Type: application/x-ns-proxy-autoconfig\r\nContent-Length: %d\r\nCache-Control: no-store\r\nConnection: close\r\n\r\n%s", len(body), body)
			c.Close()
			return
		}
		// trang Steam gọi bằng http:// → chuyển sang https:// (đi lại qua CONNECT)
		h := req.URL.Hostname()
		if h == "" {
			h = req.Host
		}
		if spSteamHost(h) {
			loc := "https://" + h + req.URL.RequestURI()
			fmt.Fprintf(c, "HTTP/1.1 302 Found\r\nLocation: %s\r\nContent-Length: 0\r\nConnection: close\r\n\r\n", loc)
		} else {
			io.WriteString(c, "HTTP/1.1 403 Forbidden\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
		}
		c.Close()
		return
	}
	host, port, err := net.SplitHostPort(req.Host)
	if err != nil || port != "443" || !spSteamHost(host) {
		io.WriteString(c, "HTTP/1.1 403 Forbidden\r\nContent-Length: 0\r\n\r\n")
		c.Close()
		return
	}
	spNote("connect|"+strings.ToLower(host), "vượt chặn Steam: nhận CONNECT tới "+host+" (khung web đi qua cổng trung chuyển)") // z173 chẩn đoán
	io.WriteString(c, "HTTP/1.1 200 Connection Established\r\n\r\n")
	// gói bắt tay đầu tiên của khung web (ClientHello — 1 bản ghi TLS)
	hello, err := spReadRecord(br)
	if err != nil {
		c.Close()
		return
	}
	// khung web có thể gửi thêm dữ liệu ngay sau (0-RTT) → lấy phần đã nằm sẵn trong bộ đệm
	if n := br.Buffered(); n > 0 {
		extra, _ := br.Peek(n)
		hello = append(hello, extra...)
		br.Discard(n)
	}
	key := strings.ToLower(host)
	// z172: nhiều kiểu vượt chặn (DPI của nhà mạng khác nhau) — thử lần lượt, kiểu nào qua được thì nhớ lại cho host đó.
	order := []string{"sni", "small", "rec", "tcp2", "plain"}
	if m, ok := spModes.Load(key); ok {
		s := m.(string)
		no := []string{s}
		for _, x := range order {
			if x != s {
				no = append(no, x)
			}
		}
		order = no
	}
	var up net.Conn
	var first []byte
	for i, strat := range order {
		up, first, err = spTry(host, hello, strat)
		if err == nil {
			spModes.Store(key, strat)
			spNote(key+"|"+strat, fmt.Sprintf("vượt chặn Steam: %s → qua được (kiểu %s)", host, strat))
			break
		}
		if i == 0 {
			spNote(key+"|fail1|"+strat, fmt.Sprintf("vượt chặn Steam: %s → kiểu %s không qua (%v), thử kiểu khác", host, strat, err))
		}
	}
	if err != nil {
		spNote(key+"|fail", fmt.Sprintf("vượt chặn Steam: %s → không qua được cả 2 kiểu (%v) — mạng chặn theo địa chỉ, cần VPN / WARP", host, err))
		c.Close()
		return
	}
	_ = c.SetDeadline(time.Time{})
	_ = up.SetDeadline(time.Time{})
	if len(first) > 0 {
		if _, err := c.Write(first); err != nil {
			c.Close()
			up.Close()
			return
		}
	}
	go func() {
		io.Copy(up, br)
		if tc, ok := up.(*net.TCPConn); ok {
			tc.CloseWrite()
		} else {
			up.Close()
		}
	}()
	io.Copy(c, up)
	c.Close()
	up.Close()
}

// spReadRecord: đọc trọn 1 bản ghi TLS (5 byte đầu + nội dung)
func spReadRecord(r *bufio.Reader) ([]byte, error) {
	hdr := make([]byte, 5)
	if _, err := io.ReadFull(r, hdr); err != nil {
		return nil, err
	}
	n := int(hdr[3])<<8 | int(hdr[4])
	if n <= 0 || n > 18432 {
		return nil, fmt.Errorf("bản ghi lạ")
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(r, body); err != nil {
		return nil, err
	}
	return append(hdr, body...), nil
}

// spSplit: cắt 1 bản ghi bắt tay TLS thành 2 bản ghi, chỗ cắt nằm giữa tên trang (SNI)
func spSplit(rec []byte, host string) [][]byte {
	if len(rec) < 10 || rec[0] != 0x16 {
		return [][]byte{rec}
	}
	n := int(rec[3])<<8 | int(rec[4])
	if 5+n > len(rec) {
		return [][]byte{rec}
	}
	body, rest := rec[5:5+n], rec[5+n:]
	at := bytes.Index(body, []byte(host))
	if at > 0 {
		at += len(host) / 2
	} else {
		at = len(body) / 2
	}
	if at <= 0 || at >= len(body) {
		return [][]byte{rec}
	}
	mk := func(b []byte) []byte {
		h := []byte{rec[0], rec[1], rec[2], byte(len(b) >> 8), byte(len(b))}
		return append(h, b...)
	}
	out := [][]byte{mk(body[:at]), mk(body[at:])}
	if len(rest) > 0 {
		out = append(out, rest)
	}
	return out
}

// spSendHello: gửi gói bắt tay (ClientHello) tới Steam theo từng kiểu cắt mảnh để qua bộ lọc DPI của nhà mạng.
func spSendHello(c net.Conn, hello []byte, host, strat string) error {
	w := func(b []byte) error { _, e := c.Write(b); return e }
	gap := func() { time.Sleep(3 * time.Millisecond) }
	switch strat {
	case "plain":
		return w(hello)
	case "rec": // tách thành 2 bản ghi TLS, byte đầu tách thêm ở tầng TCP (kiểu cũ)
		for i, p := range spSplit(hello, host) {
			if i == 0 && len(p) > 2 {
				if e := w(p[:2]); e != nil {
					return e
				}
				gap()
				if e := w(p[2:]); e != nil {
					return e
				}
			} else if e := w(p); e != nil {
				return e
			}
			gap()
		}
		return nil
	case "tcp2": // cắt 3 byte đầu ra 1 gói TCP riêng
		if len(hello) > 3 {
			if e := w(hello[:3]); e != nil {
				return e
			}
			gap()
			return w(hello[3:])
		}
		return w(hello)
	case "sni": // cắt ngay giữa tên trang (SNI) ở tầng TCP — DPI không đọc trọn tên
		p := spSNIOff(hello, host)
		if p > 0 && p < len(hello) {
			if e := w(hello[:p]); e != nil {
				return e
			}
			gap()
			return w(hello[p:])
		}
		return w(hello)
	case "small": // cắt cả gói thành nhiều mảnh nhỏ (6 byte) — DPI không ghép lại kịp
		for i := 0; i < len(hello); i += 6 {
			j := i + 6
			if j > len(hello) {
				j = len(hello)
			}
			if e := w(hello[i:j]); e != nil {
				return e
			}
			if i%24 == 0 {
				gap()
			}
		}
		return nil
	}
	return w(hello)
}

// spSNIOff: vị trí giữa tên trang trong gói bắt tay (để cắt ngay chỗ đó).
func spSNIOff(hello []byte, host string) int {
	at := bytes.Index(hello, []byte(host))
	if at <= 0 {
		return len(hello) / 2
	}
	return at + len(host)/2
}

// spTry: nối tới Steam, gửi gói bắt tay (cắt mảnh hoặc thường), chờ Steam trả lời những byte đầu
func spTry(host string, hello []byte, strat string) (net.Conn, []byte, error) {
	ips := spResolve(host)
	if len(ips) == 0 {
		return nil, nil, fmt.Errorf("không tìm được địa chỉ")
	}
	var last error
	if len(ips) > 2 {
		ips = ips[:2] // mỗi kiểu thử tối đa 2 địa chỉ (bị chặn thì thường hỏng ngay, khỏi chờ lâu)
	}
	for _, ip := range ips {
		d := net.Dialer{Timeout: 4 * time.Second}
		c, err := d.Dial("tcp", net.JoinHostPort(ip, spUpPort))
		if err != nil {
			last = err
			continue
		}
		if tc, ok := c.(*net.TCPConn); ok {
			tc.SetNoDelay(true)
		}
		_ = c.SetDeadline(time.Now().Add(5 * time.Second))
		werr := spSendHello(c, hello, host, strat)
		if werr != nil {
			c.Close()
			last = werr
			continue
		}
		buf := make([]byte, 16384)
		n, err := c.Read(buf)
		if err != nil || n == 0 {
			c.Close()
			if err == nil {
				err = io.EOF
			}
			last = err
			continue
		}
		if buf[0] == 0x15 { // máy chủ báo lỗi TLS (không nhận gói cắt mảnh)
			c.Close()
			last = fmt.Errorf("máy chủ từ chối gói bắt tay")
			continue
		}
		return c, buf[:n], nil
	}
	return nil, nil, last
}

// spResolve: địa chỉ Steam qua DNS an toàn (bỏ địa chỉ giả nhà mạng trả về), nhớ 10 phút
func spResolve(host string) []string {
	key := strings.ToLower(host)
	if v, ok := spDNS.Load(key); ok {
		e := v.(spDNSEnt)
		if time.Since(e.at) < 10*time.Minute && len(e.ips) > 0 {
			return e.ips
		}
	}
	var ips []string
	if l, err := dohLookup(host); err == nil {
		for _, s := range l {
			if !bogusIP(s) {
				ips = append(ips, s)
			}
		}
	}
	if len(ips) == 0 {
		if l, err := net.LookupHost(host); err == nil {
			for _, s := range l {
				if ip := net.ParseIP(s); ip != nil && ip.To4() != nil && !bogusIP(s) {
					ips = append(ips, s)
				}
			}
		}
	}
	if len(ips) > 4 {
		ips = ips[:4]
	}
	if len(ips) > 0 {
		spDNS.Store(key, spDNSEnt{ips, time.Now()})
	}
	return ips
}

func spNote(k, msg string) {
	spLogMu.Lock()
	seen := spLog[k]
	spLog[k] = true
	spLogMu.Unlock()
	if !seen {
		logf("%s", msg)
	}
}

