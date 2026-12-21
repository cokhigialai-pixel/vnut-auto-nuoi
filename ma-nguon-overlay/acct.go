//go:build windows

package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
	"unsafe"
)

/* ---------- Nhiều tài khoản Steam: lưu cookie đăng nhập (mã hoá DPAPI) ---------- */

type savedAcct struct {
	Sid    string `json:"sid"`
	Name   string `json:"name"`
	Avatar string `json:"avatar"`
	Blob   string `json:"blob"`
	Saved  int64  `json:"saved"`
}

type cdpCookie struct {
	Name     string  `json:"name"`
	Value    string  `json:"value"`
	Domain   string  `json:"domain"`
	Path     string  `json:"path"`
	Expires  float64 `json:"expires"`
	HTTPOnly bool    `json:"httpOnly"`
	Secure   bool    `json:"secure"`
	Session  bool    `json:"session"`
	SameSite string  `json:"sameSite"`
}

type cookieParam struct {
	Name     string  `json:"name"`
	Value    string  `json:"value"`
	URL      string  `json:"url,omitempty"`
	Domain   string  `json:"domain,omitempty"`
	Path     string  `json:"path"`
	Secure   bool    `json:"secure"`
	HTTPOnly bool    `json:"httpOnly"`
	SameSite string  `json:"sameSite,omitempty"`
	Expires  float64 `json:"expires,omitempty"`
}

var acctMu sync.Mutex

// Tài khoản dùng chung cho mọi slot (lưu ở thư mục gốc).
func acctFile() string { return filepath.Join(baseDir, "accounts.dat") }

func acctLoad() []savedAcct {
	var a []savedAcct
	if b, err := os.ReadFile(acctFile()); err == nil {
		_ = json.Unmarshal(b, &a)
	}
	return a
}

func acctStore(a []savedAcct) error {
	b, err := json.Marshal(a)
	if err != nil {
		return err
	}
	tmp := acctFile() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, acctFile())
}

type dataBlob struct {
	Size uint32
	Data *byte
}

func blobOf(b []byte) *dataBlob {
	if len(b) == 0 {
		return &dataBlob{}
	}
	return &dataBlob{Size: uint32(len(b)), Data: &b[0]}
}

func (b *dataBlob) bytes() []byte {
	if b.Data == nil || b.Size == 0 {
		return nil
	}
	out := make([]byte, b.Size)
	copy(out, unsafe.Slice(b.Data, b.Size))
	return out
}

func protect(b []byte) ([]byte, error) {
	var out dataBlob
	r, _, err := pCryptProtectData.Call(uintptr(unsafe.Pointer(blobOf(b))), 0, 0, 0, 0, 1, uintptr(unsafe.Pointer(&out)))
	if r == 0 {
		return nil, errors.New("CryptProtectData: " + err.Error())
	}
	defer pLocalFree.Call(uintptr(unsafe.Pointer(out.Data)))
	return out.bytes(), nil
}

func unprotect(b []byte) ([]byte, error) {
	var out dataBlob
	r, _, err := pCryptUnprotectData.Call(uintptr(unsafe.Pointer(blobOf(b))), 0, 0, 0, 0, 1, uintptr(unsafe.Pointer(&out)))
	if r == 0 {
		return nil, errors.New("CryptUnprotectData: " + err.Error())
	}
	defer pLocalFree.Call(uintptr(unsafe.Pointer(out.Data)))
	return out.bytes(), nil
}

// 11/12: + islepilot.eu — đăng nhập gộp: tài khoản IslePilot (khung Ngoại hình) lưu / đổi / xoá cùng tài khoản app
var cookieURLs = []string{"https://your-server.example.com/", "https://steamcommunity.com/", "https://store.steampowered.com/", "https://login.steampowered.com/", "https://islepilot.eu/"}

func toParams(cs []cdpCookie) []cookieParam {
	var out []cookieParam
	for _, c := range cs {
		p := cookieParam{Name: c.Name, Value: c.Value, Domain: c.Domain, Path: c.Path, Secure: c.Secure, HTTPOnly: c.HTTPOnly, SameSite: c.SameSite}
		if !c.Session && c.Expires > 0 {
			p.Expires = c.Expires
		}
		if p.Path == "" {
			p.Path = "/"
		}
		out = append(out, p)
	}
	return out
}

func (s *session) getCookies() ([]cdpCookie, error) {
	r, err := s.send("Network.getCookies", map[string]any{"urls": cookieURLs})
	if err != nil {
		return nil, err
	}
	var v struct {
		Cookies []cdpCookie `json:"cookies"`
	}
	err = json.Unmarshal(r, &v)
	return v.Cookies, err
}

func (s *session) clearCookies() {
	cs, err := s.getCookies()
	if err != nil {
		return
	}
	for _, c := range cs {
		_, _ = s.send("Network.deleteCookies", map[string]any{"name": c.Name, "domain": c.Domain, "path": c.Path})
	}
}

func (s *session) acctList(msg string) {
	acctMu.Lock()
	a := acctLoad()
	acctMu.Unlock()
	sort.Slice(a, func(i, j int) bool { return a[i].Saved > a[j].Saved })
	type pub struct {
		Sid    string `json:"sid"`
		Name   string `json:"name"`
		Avatar string `json:"avatar"`
	}
	list := []pub{}
	for _, x := range a {
		list = append(list, pub{x.Sid, x.Name, x.Avatar})
	}
	s.eval("window.__vnutAccts&&window.__vnutAccts(" + jsStr(list) + "," + jsStr(msg) + ")")
}

func (s *session) acctSave(sid, name, avatar string) {
	if sid == "" {
		return
	}
	cs, err := s.getCookies()
	msg := ""
	if err == nil && len(cs) > 0 {
		var raw []byte
		raw, err = json.Marshal(toParams(cs))
		if err == nil {
			var enc []byte
			enc, err = protect(raw)
			if err == nil {
				acctMu.Lock()
				a := acctLoad()
				out := a[:0]
				for _, x := range a {
					if x.Sid != sid {
						out = append(out, x)
					}
				}
				out = append(out, savedAcct{Sid: sid, Name: name, Avatar: avatar, Blob: base64.StdEncoding.EncodeToString(enc), Saved: time.Now().Unix()})
				err = acctStore(out)
				acctMu.Unlock()
			}
		}
	}
	if err != nil || len(cs) == 0 {
		msg = "save_failed"
	}
	logf("account save %s: %v (%d cookies)", sid, err, len(cs))
	s.acctList(msg)
}

func acctRemove(sid string) {
	acctMu.Lock()
	defer acctMu.Unlock()
	a := acctLoad()
	out := a[:0]
	for _, x := range a {
		if x.Sid != sid {
			out = append(out, x)
		}
	}
	_ = acctStore(out)
}

func acctCookies(sid string) ([]cookieParam, error) {
	acctMu.Lock()
	a := acctLoad()
	acctMu.Unlock()
	for _, x := range a {
		if x.Sid != sid {
			continue
		}
		enc, err := base64.StdEncoding.DecodeString(x.Blob)
		if err != nil {
			return nil, err
		}
		raw, err := unprotect(enc)
		if err != nil {
			logf("account load: %v", err)
			return nil, err
		}
		var ps []cookieParam
		err = json.Unmarshal(raw, &ps)
		return ps, err
	}
	return nil, errors.New("missing")
}

func (s *session) acctSwitch(sid string) {
	ps, err := acctCookies(sid)
	if err != nil || len(ps) == 0 {
		s.acctList("missing")
		return
	}
	s.clearCookies()
	if _, err := s.send("Network.setCookies", map[string]any{"cookies": ps}); err != nil {
		logf("account switch setCookies: %v", err)
	}
	ipSidSet("") // IslePilot của tài khoản này: chưa biết chắc Steam ID → khung IslePilot tự kiểm tra lại
	logf("account switch -> %s", sid)
	_, _ = s.send("Page.navigate", map[string]any{"url": startURL})
}

func (s *session) acctNew() {
	s.clearCookies()
	ipSidSet("")
	logf("account: add new (cleared site + steam + IslePilot cookies)")
	if s.wv && wvEnv != 0 { // 7.9.135: đăng nhập trong cửa sổ pop-up riêng
		_, _ = s.send("Page.navigate", map[string]any{"url": startURL})
		loginPopup()
		return
	}
	_, _ = s.send("Page.navigate", map[string]any{"url": "https://your-server.example.com/auth/steam/login?next=%2Flive"})
}
