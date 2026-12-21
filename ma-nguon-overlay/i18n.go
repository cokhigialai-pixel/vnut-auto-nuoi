package main

// 20/12 (chủ server): bản tiếng Anh cho phần chữ app tự vẽ (popup, bong bóng trợ lý, khay đồng hồ, thẻ Discord, launcher…).
// Ngôn ngữ: lang.txt (auto | vi | en — người chơi chọn trong CÀI ĐẶT, trang gửi lệnh "lang"); auto = theo mạng Internet:
// Trạm trả quốc gia của IP (/v1/geo, nhớ ở geo.txt) — Việt Nam → tiếng Việt, ngoài Việt Nam → tiếng Anh;
// chưa hỏi được Trạm thì theo vùng của Windows. Tiếng Anh: tắt giọng nói AI (giọng chỉ có tiếng Việt).

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"
)

//go:embed i18n_en.json.gz
var i18nGz []byte

//go:embed i18n.js
var i18nJS string

var (
	i18nOnce sync.Once
	i18nD    map[string]string
	i18nRoot *trNode
	langIsEN atomic.Bool
	langSetV atomic.Value // "auto" | "vi" | "en"
	langAutoV atomic.Value // "vi" | "en"
	geoDone  = make(chan struct{})
	trCache  sync.Map
	trN      atomic.Int64
)

type trNode struct {
	kids map[string]*trNode
	t    string
	end  bool
}

var viRx = regexp.MustCompile(`[àáạảãâầấậẩẫăằắặẳẵèéẹẻẽêềếệểễìíịỉĩòóọỏõôồốộổỗơờớợởỡùúụủũưừứựửữỳýỵỷỹđÀÁẠẢÃÂẦẤẬẨẪĂẰẮẶẲẴÈÉẸẺẼÊỀẾỆỂỄÌÍỊỈĨÒÓỌỎÕÔỒỐỘỔỖƠỜỚỢỞỠÙÚỤỦŨƯỪỨỰỬỮỲÝỴỶỸĐ]`)

func i18nLoad() {
	i18nOnce.Do(func() {
		i18nD = map[string]string{}
		i18nRoot = &trNode{}
		r, err := gzip.NewReader(bytes.NewReader(i18nGz))
		if err != nil {
			return
		}
		b, _ := io.ReadAll(r)
		_ = json.Unmarshal(b, &i18nD)
		for k, v := range i18nD {
			n := i18nRoot
			for _, tk := range trToks(k) {
				c := n.kids[tk.s]
				if c == nil {
					if n.kids == nil {
						n.kids = map[string]*trNode{}
					}
					c = &trNode{}
					n.kids[tk.s] = c
				}
				n = c
			}
			if n != i18nRoot {
				n.t, n.end = v, true
			}
		}
	})
}

type trTok struct {
	s    string
	a, b int // vị trí byte
}

// trToks: "từ" = dãy chữ cái (kèm dấu) | dãy chữ số | 1 ký tự khác (không tính khoảng trắng) — giống re/i18n.js
func trToks(s string) []trTok {
	var out []trTok
	i := 0
	for i < len(s) {
		r, w := decodeRune(s[i:])
		if unicode.IsSpace(r) {
			i += w
			continue
		}
		j := i + w
		if unicode.IsLetter(r) || unicode.IsMark(r) {
			for j < len(s) {
				r2, w2 := decodeRune(s[j:])
				if !(unicode.IsLetter(r2) || unicode.IsMark(r2)) {
					break
				}
				j += w2
			}
		} else if unicode.IsNumber(r) {
			for j < len(s) {
				r2, w2 := decodeRune(s[j:])
				if !unicode.IsNumber(r2) {
					break
				}
				j += w2
			}
		}
		out = append(out, trTok{s[i:j], i, j})
		i = j
	}
	return out
}

func decodeRune(s string) (rune, int) { return utf8.DecodeRuneInString(s) }

func trViWord(w string) bool {
	for _, r := range w {
		if !(unicode.IsLetter(r) || unicode.IsMark(r)) {
			return false
		}
	}
	if viRx.MatchString(w) {
		return true
	}
	if len(w) <= 2 {
		return false
	}
	for _, r := range w {
		if r < 'a' || r > 'z' {
			return false
		}
	}
	return true
}

func trText(s string) string {
	if t, ok := i18nD[strings.TrimSpace(s)]; ok {
		lead := s[:len(s)-len(strings.TrimLeftFunc(s, unicode.IsSpace))]
		tail := s[len(strings.TrimRightFunc(s, unicode.IsSpace)):]
		return lead + t + tail
	}
	A := trToks(s)
	type mt struct {
		i, j int
		t    string
	}
	var M []mt
	for i := 0; i < len(A); {
		n, best, bt := i18nRoot, -1, ""
		for j := i; j < len(A); j++ {
			n = n.kids[A[j].s]
			if n == nil {
				break
			}
			if n.end {
				best, bt = j+1, n.t
			}
		}
		if best > 0 {
			M = append(M, mt{i, best, bt})
			i = best
		} else {
			i++
		}
	}
	if len(M) == 0 {
		return s
	}
	var sb strings.Builder
	pos, hit := 0, false
	for r0 := 0; r0 < len(M); {
		r1 := r0
		for r1+1 < len(M) && M[r1+1].i == M[r1].j {
			r1++
		}
		L, R := M[r0].i-1, M[r1].j
		if !(L >= 0 && trViWord(A[L].s)) && !(R < len(A) && trViWord(A[R].s)) {
			for q := r0; q <= r1; q++ {
				sb.WriteString(s[pos:A[M[q].i].a])
				sb.WriteString(M[q].t)
				pos = A[M[q].j-1].b
			}
			hit = true
		}
		r0 = r1 + 1
	}
	if !hit {
		return s
	}
	sb.WriteString(s[pos:])
	return sb.String()
}

// T: dịch câu sang tiếng Anh khi app đang dùng tiếng Anh (tiếng Việt: trả nguyên câu)
func T(s string) string {
	if s == "" || !langIsEN.Load() {
		return s
	}
	if !viRx.MatchString(s) { // câu không dấu (KHO, CUA…): chỉ dịch khi khớp nguyên câu
		if len(s) > 60 {
			return s
		}
		i18nLoad()
		if v, ok := i18nD[strings.TrimSpace(s)]; ok && !viRx.MatchString(strings.TrimSpace(s)) {
			return strings.Replace(s, strings.TrimSpace(s), v, 1)
		}
		return s
	}
	if v, ok := trCache.Load(s); ok {
		return v.(string)
	}
	i18nLoad()
	r := trText(s)
	if trN.Add(1) > 20000 {
		trCache = sync.Map{}
		trN.Store(0)
	}
	trCache.Store(s, r)
	return r
}

// Tf: chọn câu theo ngôn ngữ (cho chữ cái đơn, mẫu có %d…)
func Tf(vi, en string) string {
	if langIsEN.Load() {
		return en
	}
	return vi
}

func langEN() bool { return langIsEN.Load() }

func langSet() string {
	if v, ok := langSetV.Load().(string); ok {
		return v
	}
	return "auto"
}
func langAuto() string {
	if v, ok := langAutoV.Load().(string); ok {
		return v
	}
	return "vi"
}

func langApply() {
	s := langSet()
	if s == "auto" {
		s = langAuto()
	}
	langIsEN.Store(s == "en")
}

// langInit: đọc cài đặt + quốc gia đã nhớ; hỏi Trạm quốc gia của IP ở nền (lần đầu chờ tối đa ~2,5 giây lúc dựng trang)
func langInit() {
	langSetV.Store("auto")
	if b, err := os.ReadFile(filepath.Join(baseDir, "lang.txt")); err == nil {
		if v := strings.TrimSpace(string(b)); v == "vi" || v == "en" || v == "auto" {
			langSetV.Store(v)
		}
	}
	cached := false
	if b, err := os.ReadFile(filepath.Join(baseDir, "geo.txt")); err == nil {
		if cc := strings.ToUpper(strings.TrimSpace(string(b))); len(cc) == 2 {
			langAutoV.Store(map[bool]string{true: "vi", false: "en"}[cc == "VN"])
			cached = true
		}
	}
	if !cached {
		langAutoV.Store(winRegionLang())
	}
	langApply()
	go func() {
		defer func() {
			select {
			case <-geoDone:
			default:
				close(geoDone)
			}
		}()
		if cached {
			close(geoDone) // đã có kết quả cũ → trang dùng ngay; hỏi lại để lần sau đúng
		}
		cl := &http.Client{Timeout: 6 * time.Second}
		for _, u := range []string{"https://tram.example.com/v1/geo", "https://tram.example.com/v1/geo"} {
			var j struct {
				OK bool   `json:"ok"`
				C  string `json:"c"`
			}
			if getJSON(cl, u, &j) == nil && len(j.C) == 2 {
				cc := strings.ToUpper(j.C)
				_ = os.WriteFile(filepath.Join(baseDir, "geo.txt"), []byte(cc), 0o644)
				if !cached {
					langAutoV.Store(map[bool]string{true: "vi", false: "en"}[cc == "VN"])
					langApply()
				}
				logf("ngôn ngữ: quốc gia %s · cài đặt %s · đang dùng %s", cc, langSet(), map[bool]string{true: "en", false: "vi"}[langEN()])
				return
			}
		}
		logf("ngôn ngữ: chưa hỏi được Trạm quốc gia · theo vùng Windows %s · cài đặt %s", langAuto(), langSet())
	}()
}

// langWait: lần đầu (chưa nhớ quốc gia) chờ Trạm trả lời một chút trước khi dựng trang
var langWaitOnce sync.Once

func langWait() {
	langWaitOnce.Do(func() {
		select {
		case <-geoDone:
		case <-time.After(2500 * time.Millisecond):
		}
	})
}

// langGen: tăng mỗi lần đổi ngôn ngữ — khung vẽ sẵn (khung tự nuôi, popup dưới đáy) thấy khác số là vẽ lại
var langGen atomic.Int32

// langCmd: trang đổi ngôn ngữ trong CÀI ĐẶT
func langCmd(v string) {
	if v != "vi" && v != "en" {
		v = "auto"
	}
	langSetV.Store(v)
	_ = os.WriteFile(filepath.Join(baseDir, "lang.txt"), []byte(v), 0o644)
	langApply()
	trCache = sync.Map{}
	langGen.Add(1) // 21/12: vẽ lại khung / popup đang hiện theo ngôn ngữ mới
	logf("ngôn ngữ: người chơi chọn %s → đang dùng %s", v, map[bool]string{true: "en", false: "vi"}[langEN()])
}

// langFlags: biến cho trang (re/i18n.js đọc)
func langFlags() string {
	return "window.__VNUT_LANG_SET__=" + jsStr(langSet()) + ";window.__VNUT_LANG_AUTO__=" + jsStr(langAuto()) + ";"
}

// langLauncherJS: bộ dịch cho trang launcher (chỉ gắn khi đang dùng tiếng Anh) — từ điển rút gọn: câu có trong trang + tin mặc định
func langLauncherJS(page string, extra ...string) string {
	i18nLoad()
	sub := map[string]string{}
	all := page + "\n" + strings.Join(extra, "\n")
	for k, v := range i18nD {
		if strings.Contains(all, k) {
			sub[k] = v
		}
	}
	b, _ := json.Marshal(sub)
	return "window.__VNUT_LANG_SET__='en';window.__VNUT_I18N_EN=" + string(b) + ";" + i18nJS
}
