package main

// z87: PHẦN "THUẦN LOGIC" của phòng thử tự vào server không dùng chuột / bàn phím (xem uia.go).
// Không gọi Windows ở đây → chạy thử được trên máy dựng (Linux): đọc kịch bản, chọn phần tử, in cây, sửa tệp ini.

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// uiNode: một phần tử giao diện của game do Windows (UI Automation) trả về.
type uiNode struct {
	Idx, Parent, Depth int
	CT                 int    // loại điều khiển (50000 = nút bấm …)
	Name               string // chữ trên phần tử
	AID, Class         string
	Help, Value        string
	L, T, R, B         int32 // khung trên màn hình (toạ độ thật)
	Enabled, Off       bool
	Pats               string // việc làm được: I bấm · V gõ chữ · S chọn · T bật/tắt · E mở/đóng · L kiểu cũ · C cuộn tới
	Read               bool   // đã đọc được thuộc tính (false = hỏi bị lỗi / hết giờ)
	el                 uintptr
}

var uiCtNames = map[int]string{
	50000: "button", 50001: "calendar", 50002: "checkbox", 50003: "combobox", 50004: "edit", 50005: "hyperlink",
	50006: "image", 50007: "listitem", 50008: "list", 50009: "menu", 50010: "menubar", 50011: "menuitem",
	50012: "progressbar", 50013: "radiobutton", 50014: "scrollbar", 50015: "slider", 50016: "spinner",
	50017: "statusbar", 50018: "tab", 50019: "tabitem", 50020: "text", 50021: "toolbar", 50022: "tooltip",
	50023: "tree", 50024: "treeitem", 50025: "custom", 50026: "group", 50027: "thumb", 50028: "datagrid",
	50029: "dataitem", 50030: "document", 50031: "splitbutton", 50032: "window", 50033: "pane", 50034: "header",
	50035: "headeritem", 50036: "table", 50037: "titlebar", 50038: "separator",
}

func uiCtName(ct int) string {
	if s, ok := uiCtNames[ct]; ok {
		return s
	}
	return strconv.Itoa(ct)
}

// uiPatsByCT: việc thường làm được theo loại điều khiển (dùng khi đọc gọn — bấm thử mới biết chắc).
func uiPatsByCT(ct int) string {
	switch ct {
	case 50000, 50005, 50011, 50031: // nút, liên kết, mục menu
		return "I"
	case 50004, 50003: // ô gõ chữ, ô chọn
		return "V"
	case 50002: // ô đánh dấu
		return "T"
	case 50007, 50013, 50019, 50024, 50029: // dòng danh sách, nút chọn một, thẻ, dòng cây, dòng dữ liệu
		return "S"
	}
	return ""
}

func uiCtByName(s string) int {
	s = strings.ToLower(strings.TrimSpace(s))
	for k, v := range uiCtNames {
		if v == s {
			return k
		}
	}
	n, _ := strconv.Atoi(s)
	return n
}

func (n *uiNode) area() int64 {
	w, h := int64(n.R-n.L), int64(n.B-n.T)
	if w <= 0 || h <= 0 {
		return 0
	}
	return w * h
}

func (n *uiNode) String() string {
	fl := ""
	if !n.Enabled {
		fl += " TẮT"
	}
	if n.Off {
		fl += " ngoài-màn"
	}
	if !n.Read {
		fl += " (không đọc được)"
	}
	s := fmt.Sprintf("#%d %s %q (%d,%d %dx%d)", n.Idx, uiCtName(n.CT), uiClip(n.Name, 70), n.L, n.T, n.R-n.L, n.B-n.T)
	if n.Pats != "" {
		s += " làm:" + n.Pats
	}
	if n.AID != "" {
		s += " id=" + uiClip(n.AID, 40)
	}
	if n.Class != "" {
		s += " lớp=" + uiClip(n.Class, 40)
	}
	if n.Value != "" {
		s += " giá-trị=" + strconv.Quote(uiClip(n.Value, 50))
	}
	if n.Help != "" {
		s += " gợi-ý=" + strconv.Quote(uiClip(n.Help, 50))
	}
	return s + fl
}

func uiClip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// uiDump: in cả cây (mỗi dòng một phần tử, thụt theo tầng).
func uiDump(nodes []uiNode) string {
	var b strings.Builder
	named, act := 0, 0
	for i := range nodes {
		n := &nodes[i]
		if n.Name != "" {
			named++
		}
		if n.Pats != "" {
			act++
		}
		d := n.Depth
		if d > 30 {
			d = 30
		}
		b.WriteString(strings.Repeat("  ", d))
		b.WriteString(n.String())
		b.WriteString("\r\n")
	}
	return fmt.Sprintf("tổng %d phần tử · %d có chữ · %d bấm/chọn/gõ được\r\n", len(nodes), named, act) + b.String()
}

/* ---------- bộ chọn phần tử ---------- */

// Bộ chọn = các điều kiện cách nhau bằng dấu cách:
//
//	n=Play         chữ đúng bằng (không phân biệt hoa thường)      n~^play     chữ khớp mẫu (regexp)
//	t=button       loại điều khiển                                   p=I         phải làm được việc I (bấm), V, S, T, E, L, C
//	id~mẫu  c~mẫu  v~mẫu   mã / lớp / giá trị khớp mẫu
//	has~mẫu        chính nó hoặc phần tử con có chữ khớp mẫu        anc~mẫu     có phần tử cha / ông có chữ khớp mẫu
//	at=0.07,0.40   khung chứa điểm (tỉ lệ theo khung game)           i=2         lấy cái thứ 3 (i=-1: cái cuối)
//	small=1 / big=1  lấy cái khung nhỏ nhất / lớn nhất               any=1       tính cả phần tử không có khung
//	en=1           chỉ phần tử đang bật
type uiSel struct {
	raw                                      string
	nameEq                                   string
	hasNameEq                                bool
	nameRe, idRe, clsRe, valRe, hasRe, ancRe *regexp.Regexp
	overRe                                   *regexp.Regexp // khung của nó chứa tâm một phần tử KHÁC có chữ khớp mẫu (nút không tên nằm dưới chữ "Play")
	ct                                       int
	pats                                     string
	at                                       bool
	ax, ay                                   float64
	idx                                      int
	any, en, small, big                      bool
}

// uiTokens: tách "khoá=giá trị" (giá trị có dấu cách thì đặt trong "…").
func uiTokens(s string) ([][3]string, error) {
	var out [][3]string
	i := 0
	for i < len(s) {
		for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		if i >= len(s) {
			break
		}
		j := i
		for j < len(s) && s[j] != '=' && s[j] != '~' && s[j] != ' ' && s[j] != '\t' {
			j++
		}
		if j >= len(s) || s[j] == ' ' || s[j] == '\t' {
			return nil, fmt.Errorf("thiếu dấu = hoặc ~ sau %q", s[i:j])
		}
		key, op := strings.ToLower(s[i:j]), string(s[j])
		j++
		var val string
		if j < len(s) && s[j] == '"' {
			j++
			var b strings.Builder
			closed := false
			for j < len(s) {
				if s[j] == '\\' && j+1 < len(s) && s[j+1] == '"' {
					b.WriteByte('"')
					j += 2
					continue
				}
				if s[j] == '"' {
					closed = true
					j++
					break
				}
				b.WriteByte(s[j])
				j++
			}
			if !closed {
				return nil, fmt.Errorf("thiếu dấu \" đóng ở %q", key)
			}
			val = b.String()
		} else {
			k := j
			for k < len(s) && s[k] != ' ' && s[k] != '\t' {
				k++
			}
			val = s[j:k]
			j = k
		}
		out = append(out, [3]string{key, op, val})
		i = j
	}
	return out, nil
}

func uiRe(v string) (*regexp.Regexp, error) {
	if !strings.HasPrefix(v, "(?") {
		v = "(?i)" + v
	}
	return regexp.Compile(v)
}

func uiParseSel(s string) (*uiSel, error) {
	toks, err := uiTokens(s)
	if err != nil {
		return nil, err
	}
	if len(toks) == 0 {
		return nil, fmt.Errorf("bộ chọn trống")
	}
	sel := &uiSel{raw: strings.TrimSpace(s)}
	for _, t := range toks {
		k, op, v := t[0], t[1], t[2]
		var re *regexp.Regexp
		if op == "~" {
			if re, err = uiRe(v); err != nil {
				return nil, fmt.Errorf("mẫu %q sai: %v", v, err)
			}
		}
		switch k {
		case "n":
			if op == "~" {
				sel.nameRe = re
			} else {
				sel.nameEq, sel.hasNameEq = strings.ToLower(strings.TrimSpace(v)), true
			}
		case "id":
			if re == nil {
				re, _ = uiRe("^" + regexp.QuoteMeta(v) + "$")
			}
			sel.idRe = re
		case "c":
			if re == nil {
				re, _ = uiRe("^" + regexp.QuoteMeta(v) + "$")
			}
			sel.clsRe = re
		case "v":
			if re == nil {
				re, _ = uiRe("^" + regexp.QuoteMeta(v) + "$")
			}
			sel.valRe = re
		case "has":
			if re == nil {
				re, _ = uiRe(regexp.QuoteMeta(v))
			}
			sel.hasRe = re
		case "anc":
			if re == nil {
				re, _ = uiRe(regexp.QuoteMeta(v))
			}
			sel.ancRe = re
		case "over":
			if re == nil {
				re, _ = uiRe("^" + regexp.QuoteMeta(v) + "$")
			}
			sel.overRe = re
		case "t":
			if sel.ct = uiCtByName(v); sel.ct == 0 {
				return nil, fmt.Errorf("không biết loại %q", v)
			}
		case "p":
			sel.pats = strings.ToUpper(v)
		case "at":
			p := strings.Split(v, ",")
			if len(p) != 2 {
				return nil, fmt.Errorf("at=x,y (tỉ lệ 0…1)")
			}
			x, e1 := strconv.ParseFloat(p[0], 64)
			y, e2 := strconv.ParseFloat(p[1], 64)
			if e1 != nil || e2 != nil {
				return nil, fmt.Errorf("at=x,y (tỉ lệ 0…1)")
			}
			sel.at, sel.ax, sel.ay = true, x, y
		case "i":
			n, e := strconv.Atoi(v)
			if e != nil {
				return nil, fmt.Errorf("i= phải là số")
			}
			sel.idx = n
		case "any":
			sel.any = v != "0"
		case "en":
			sel.en = v != "0"
		case "small":
			sel.small = v != "0"
		case "big":
			sel.big = v != "0"
		default:
			return nil, fmt.Errorf("không biết điều kiện %q", k)
		}
	}
	return sel, nil
}

// uiMatch: các phần tử khớp bộ chọn (theo thứ tự trong cây). wl,wt,wr,wb = khung game trên màn hình.
func uiMatch(nodes []uiNode, s *uiSel, wl, wt, wr, wb int32) []int {
	var out []int
	px := float64(wl) + s.ax*float64(wr-wl)
	py := float64(wt) + s.ay*float64(wb-wt)
	// phần tử đang ẩn = chính nó ẩn hoặc có cha / ông đang ẩn (cha luôn đứng trước con trong danh sách)
	hid := make([]bool, len(nodes))
	for i := range nodes {
		p := nodes[i].Parent
		hid[i] = nodes[i].Off || (p >= 0 && p < i && hid[p])
	}
	var overPts [][3]int32 // tâm (x, y) + chỉ số của các phần tử có chữ khớp over~
	if s.overRe != nil {
		for i := range nodes {
			n := &nodes[i]
			if n.area() > 0 && !hid[i] && s.overRe.MatchString(strings.TrimSpace(n.Name)) {
				overPts = append(overPts, [3]int32{(n.L + n.R) / 2, (n.T + n.B) / 2, int32(i)})
			}
		}
	}
	for i := range nodes {
		n := &nodes[i]
		if !s.any && (n.area() == 0 || hid[i]) {
			continue
		}
		if s.overRe != nil {
			hit := false
			for _, p := range overPts {
				if int(p[2]) != i && p[0] >= n.L && p[0] < n.R && p[1] >= n.T && p[1] < n.B {
					hit = true
					break
				}
			}
			if !hit {
				continue
			}
		}
		if s.en && !n.Enabled {
			continue
		}
		if s.ct != 0 && n.CT != s.ct {
			continue
		}
		name := strings.TrimSpace(n.Name)
		if s.hasNameEq && strings.ToLower(name) != s.nameEq {
			continue
		}
		if s.nameRe != nil && !s.nameRe.MatchString(name) {
			continue
		}
		if s.idRe != nil && !s.idRe.MatchString(n.AID) {
			continue
		}
		if s.clsRe != nil && !s.clsRe.MatchString(n.Class) {
			continue
		}
		if s.valRe != nil && !s.valRe.MatchString(n.Value) {
			continue
		}
		ok := true
		for _, p := range s.pats {
			if !strings.ContainsRune(n.Pats, p) {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		if s.at && !(px >= float64(n.L) && px < float64(n.R) && py >= float64(n.T) && py < float64(n.B)) {
			continue
		}
		if s.hasRe != nil {
			hit := s.hasRe.MatchString(name)
			for j := i + 1; !hit && j < len(nodes) && nodes[j].Depth > n.Depth; j++ {
				hit = s.hasRe.MatchString(nodes[j].Name)
			}
			if !hit {
				continue
			}
		}
		if s.ancRe != nil {
			hit := false
			for p, guard := n.Parent, 0; p >= 0 && p < len(nodes) && guard < 200; p, guard = nodes[p].Parent, guard+1 {
				if s.ancRe.MatchString(nodes[p].Name) {
					hit = true
					break
				}
			}
			if !hit {
				continue
			}
		}
		out = append(out, i)
	}
	return out
}

// uiPick: chọn một phần tử trong các phần tử khớp (-1 = không có).
func uiPick(nodes []uiNode, s *uiSel, m []int) int {
	if len(m) == 0 {
		return -1
	}
	if s.small || s.big {
		c := append([]int(nil), m...)
		sort.SliceStable(c, func(a, b int) bool {
			if s.small {
				return nodes[c[a]].area() < nodes[c[b]].area()
			}
			return nodes[c[a]].area() > nodes[c[b]].area()
		})
		m = c
	}
	i := s.idx
	if i < 0 {
		i = len(m) + i
	}
	if i < 0 || i >= len(m) {
		return -1
	}
	return m[i]
}

/* ---------- kịch bản ---------- */

type uiCmd struct {
	Line int
	Opt  bool // dòng bắt đầu bằng ? → lỗi cũng chạy tiếp
	Op   string
	Arg  string
}

func uiParsePlan(text string) []uiCmd {
	var out []uiCmd
	for i, l := range strings.Split(strings.ReplaceAll(text, "\r", ""), "\n") {
		l = strings.TrimSpace(strings.TrimPrefix(l, "\ufeff"))
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		c := uiCmd{Line: i + 1}
		if strings.HasPrefix(l, "?") {
			c.Opt = true
			l = strings.TrimSpace(l[1:])
		}
		op, arg, _ := strings.Cut(l, " ")
		c.Op, c.Arg = strings.ToLower(op), strings.TrimSpace(arg)
		out = append(out, c)
	}
	return out
}

// uiSplitText: "bộ chọn :: chữ" → (bộ chọn, chữ).
func uiSplitText(arg string) (string, string) {
	a, b, ok := strings.Cut(arg, "::")
	if !ok {
		return strings.TrimSpace(arg), ""
	}
	return strings.TrimSpace(a), strings.TrimSpace(b)
}

// uiNumArg: "12 phần còn lại" → (12, "phần còn lại").
func uiNumArg(arg string) (float64, string, bool) {
	a, b, _ := strings.Cut(strings.TrimSpace(arg), " ")
	f, err := strconv.ParseFloat(a, 64)
	if err != nil {
		return 0, arg, false
	}
	return f, strings.TrimSpace(b), true
}

/* ---------- sửa tệp ini của game ---------- */

type iniLine struct{ s, e, next int } // text[s:e] = nội dung dòng (không gồm \r\n) · next = đầu dòng kế

func iniLines(text string) []iniLine {
	var out []iniLine
	for i := 0; i < len(text); {
		j := strings.IndexByte(text[i:], '\n')
		if j < 0 {
			out = append(out, iniLine{i, len(text), len(text)})
			break
		}
		e := i + j
		if e > i && text[e-1] == '\r' {
			e--
		}
		out = append(out, iniLine{i, e, i + j + 1})
		i += j + 1
	}
	return out
}

func iniFind(text string, ls []iniLine, section, key string) (sec, hit int) {
	sec, hit = -1, -1
	hdr := "[" + strings.ToLower(section) + "]"
	for i, l := range ls {
		if strings.ToLower(strings.TrimSpace(text[l.s:l.e])) == hdr {
			sec = i
			break
		}
	}
	if sec < 0 {
		return
	}
	for i := sec + 1; i < len(ls); i++ {
		t := strings.TrimSpace(text[ls[i].s:ls[i].e])
		if strings.HasPrefix(t, "[") {
			break
		}
		if k, _, ok := strings.Cut(t, "="); ok && strings.EqualFold(strings.TrimSpace(k), key) {
			hit = i
			break
		}
	}
	return
}

// iniEnsure: bảo đảm trong tệp ini có [section] với dòng key=value. Chỉ chèn / sửa đúng một dòng, mọi byte khác giữ nguyên.
// Trả về nội dung mới + có thay đổi hay không.
func iniEnsure(src []byte, section, key, value string) ([]byte, bool) {
	text := string(src)
	nl := "\r\n"
	if !strings.Contains(text, "\r\n") && strings.Contains(text, "\n") {
		nl = "\n"
	}
	want := key + "=" + value
	ls := iniLines(text)
	sec, hit := iniFind(text, ls, section, key)
	if hit >= 0 {
		l := ls[hit]
		if _, v, _ := strings.Cut(strings.TrimSpace(text[l.s:l.e]), "="); strings.TrimSpace(v) == value {
			return src, false
		}
		return []byte(text[:l.s] + want + text[l.e:]), true
	}
	if sec >= 0 {
		h := ls[sec]
		if h.next == h.e { // tiêu đề là dòng cuối tệp, chưa có xuống dòng
			return []byte(text[:h.e] + nl + want + nl), true
		}
		return []byte(text[:h.next] + want + nl + text[h.next:]), true
	}
	out := text
	if out != "" && !strings.HasSuffix(out, "\n") {
		out += nl
	}
	if out != "" {
		out += nl
	}
	return []byte(out + "[" + section + "]" + nl + want + nl), true
}

// iniDrop: bỏ dòng key trong [section] (gỡ thay đổi của app). Mục không còn dòng nào thì bỏ luôn tiêu đề + dòng trắng app đã thêm.
func iniDrop(src []byte, section, key string) ([]byte, bool) {
	text := string(src)
	ls := iniLines(text)
	_, hit := iniFind(text, ls, section, key)
	if hit < 0 {
		return src, false
	}
	text = text[:ls[hit].s] + text[ls[hit].next:]
	ls = iniLines(text)
	sec, _ := iniFind(text, ls, section, key)
	if sec < 0 {
		return []byte(text), true
	}
	end := len(ls)
	for i := sec + 1; i < len(ls); i++ {
		t := strings.TrimSpace(text[ls[i].s:ls[i].e])
		if strings.HasPrefix(t, "[") {
			end = i
			break
		}
		if t != "" {
			return []byte(text), true // mục còn dòng khác → giữ
		}
	}
	from := ls[sec].s
	if sec > 0 && strings.TrimSpace(text[ls[sec-1].s:ls[sec-1].e]) == "" {
		from = ls[sec-1].s
	}
	to := len(text)
	if end < len(ls) {
		to = ls[end].s
	}
	return []byte(text[:from] + text[to:]), true
}

/* ---------- nhật ký game: game đang ở đâu (bản tự vào server chạy thật — uiajoin.go) ---------- */

// ujLogSt: trạng thái game đọc dần từ nhật ký TheIsle.log (mỗi lần đưa thêm phần mới ghi vào feed).
type ujLogSt struct {
	Part     string // dòng đang ghi dở ở cuối phần vừa đọc
	RP       string // trạng thái game tự ghi gần nhất: TI_MainMenu (màn hình chính) · TI_Loading · TI_Selecting · TI_Surviving
	RPAt     int64  // lúc ghi dòng đó (mili giây, giờ UTC của máy; 0 = không đọc được giờ)
	Host     string // IP của dòng "LogNet: Browse: <IP>…" gần nhất ("" = lần gần nhất là về bản đồ màn hình chính)
	BrowseAt int64
	Browses  int  // số dòng Browse tới một IP đã thấy (tăng lên = game vừa bắt đầu vào một server)
	InSrv    bool // server đã nhận vào (Welcomed by server) và chưa về màn hình chính
	Lines    int
}

var (
	reUjStamp  = regexp.MustCompile(`^\[(\d{4})\.(\d\d)\.(\d\d)-(\d\d)\.(\d\d)\.(\d\d):(\d{3})\]`)
	reUjRP     = regexp.MustCompile(`steam_display=#(TI_\w+)`)
	reUjBrowse = regexp.MustCompile(`LogNet: Browse: (\S+)`)
	reUjIP     = regexp.MustCompile(`^(\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3})(?::\d+)?(?:[/?]|$)`)
)

// ujStampMs: giờ ở đầu một dòng nhật ký game "[2026.12.12-07.27.54:467]" (UTC) → mili giây. Không đọc được → 0.
func ujStampMs(l string) int64 {
	m := reUjStamp.FindStringSubmatch(strings.TrimLeft(l, "\ufeff \t"))
	if m == nil {
		return 0
	}
	n := func(s string) int { v, _ := strconv.Atoi(s); return v }
	return time.Date(n(m[1]), time.Month(n(m[2])), n(m[3]), n(m[4]), n(m[5]), n(m[6]), n(m[7])*int(time.Millisecond), time.UTC).UnixMilli()
}

func (s *ujLogSt) feed(chunk string) {
	txt := s.Part + chunk
	last := strings.LastIndexByte(txt, '\n')
	if last < 0 {
		s.Part = txt
		return
	}
	s.Part = txt[last+1:]
	for _, l := range strings.Split(txt[:last], "\n") {
		s.line(l)
	}
}

func (s *ujLogSt) line(l string) {
	s.Lines++
	if i := strings.Index(l, "steam_display=#"); i >= 0 {
		if m := reUjRP.FindStringSubmatch(l[i:]); m != nil {
			s.RP, s.RPAt = m[1], ujStampMs(l)
			if m[1] == "TI_MainMenu" {
				s.InSrv = false
			}
		}
		return
	}
	if !strings.Contains(l, "LogNet: ") {
		return
	}
	if m := reUjBrowse.FindStringSubmatch(l); m != nil {
		if ip := reUjIP.FindStringSubmatch(m[1]); ip != nil {
			s.Host, s.BrowseAt = ip[1], ujStampMs(l)
			s.Browses++
		} else { // về bản đồ trong máy (màn hình chính)
			s.Host, s.BrowseAt, s.InSrv = "", ujStampMs(l), false
		}
		return
	}
	if strings.Contains(l, "LogNet: Welcomed by server") {
		s.InSrv = true
	}
}
