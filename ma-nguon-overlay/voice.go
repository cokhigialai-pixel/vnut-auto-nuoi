package main

// 7/12: GIỌNG ĐỌC cho bong bóng Trợ lý AI (giọng Thùy Trang miền Bắc, tạo sẵn ở EverAI, nhúng vào app).
// Câu có tên loài / con số → đọc bản chung chung. Phát bằng MCI (mp3) trên luồng riêng.

import (
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

//go:embed voice/*.mp3
var voiceFS embed.FS

var procMciSend = winmm.NewProc("mciSendStringW")

var voiceExact = map[string]string{
	"Chơi lâu rồi, nghỉ mắt chút nhé!":                                           "a09",
	"Mỏi tay chưa? Thả lỏng vai chút nha!":                                       "a10",
	"Muốn lớn nhanh hơn? Hỏi mình nha!":                                          "a11",
	"Có ai bắt nạt bạn không đó?":                                                "a12",
	"Rủ bạn bè vào chơi cùng cho vui nhé!":                                       "a13",
	"Bạn thích loài khủng long nào nhất?":                                        "a14",
	"Hôm nay có chuyện gì vui không?":                                            "a15",
	"Cảm ơn bạn đã chơi ở Viet Nam Ultra!":                                       "a16",
	"Gặp lỗi gì cứ bấm F4 hỏi mình nha!":                                         "a17",
	"Công việc hôm nay của bạn ổn chứ?":                                          "a18",
	"Hôm nay đi làm có gì vất vả không?":                                         "a19",
	"Bạn có gặp áp lực gì không? Kể mình nghe nè!":                               "a20",
	"Cuối tuần này bạn có dự định gì chưa?":                                      "a21",
	"Thời tiết chỗ bạn hôm nay thế nào?":                                         "a22",
	"Bạn có thú cưng không? Kể mình nghe với!":                                   "a23",
	"Mệt thì nghỉ ngơi chút, sức khoẻ là trên hết!":                              "a24",
	"Có mục tiêu gì cho tuần này không bạn?":                                     "a25",
	"Khuya rồi, nhớ ngủ sớm giữ sức khoẻ nha!":                                   "t0",
	"Chào buổi sáng! Bạn ăn sáng chưa?":                                          "t1",
	"Trưa rồi, bạn ăn cơm chưa?":                                                 "t2",
	"Tối rồi, bạn ăn tối chưa?":                                                  "t3",
	"Thua trận rồi, không sao đâu! Lần sau sẽ thắng!":                            "dc0",
	"Trận vừa rồi bạn chiến đấu hay lắm, đừng buồn nhé!":                         "dc1",
	"Thắng thua là chuyện thường, cố lên bạn ơi!":                                "dc2",
	"Đối thủ mạnh thật, mình làm lại mạnh hơn nhé!":                              "dc3",
	"Ôi, khủng long ra đi rồi... Bình tĩnh làm lại nhé!":                         "de0",
	"Không sao đâu, mình cùng nuôi con mới nha!":                                 "de1",
	"Buồn ghê, nhưng đừng bỏ cuộc nhé bạn!":                                      "de2",
	"Vừa đánh nhau xong, bạn ổn chứ? Nghỉ hồi máu nhé!":                          "cb0",
	"Trận vừa rồi căng ghê! Kiểm tra máu đi bạn!":                                "cb1",
	"Sống sót sau trận đánh, giỏi lắm!":                                          "cb2",
	"Còn 5 phút nữa máy chủ khởi động lại! Nhấn H để ngủ hoặc cất vào kho nhé!":  "rs0",
	"Còn 1 phút reset server! Nhấn H để ngủ hoặc cất vào kho ngay nhé!":          "rs2",
	"Cẩn thận! Có khủng long khác đang ở gần bạn!":                               "dg0",
	"Coi chừng! Có khủng long đang lại gần bạn đó!":                              "dg2",
	"Hôm nay đã khôi phục đủ 5 lần rồi, cẩn thận nhé!":                           "rf0",
	"Hôm nay đã tự khoá tăng trưởng đủ 5 lần rồi!":                               "fz0",
	"Khủng long khát nước rồi, đi uống nhé!":                                     "th0",
	"Khát rồi kìa, tìm hồ nước thôi!":                                            "th1",
	"Nhớ cho khủng long uống nước nha bạn!":                                      "th2",
	"Khủng long trưởng thành rồi, oai quá!":                                      "ad0",
	"Chơi khủng long này có vui không bạn?":                                      "ad1",
	"Khủng long của bạn đẹp ghê!":                                                "ad2",
	"Sắp reset server (5 phút)! Bạn nhấn H ngủ hoặc cất khủng long vào kho nha!": "rs1",
	"Nguy hiểm! Có con khác trong vòng 500m quanh bạn!":                          "dg1",
	"Dạ dày của bạn đã được hệ thống bơm no rồi nhé!": "ok0",
	"Cơn khát của bạn đã được hệ thống làm đầy rồi nhé!": "ok1",
	"Dạ dày và cơn khát của bạn đã được hệ thống làm đầy rồi nhé!": "ok2",
	"Dinh dưỡng của bạn đã được làm đầy rồi nhé!": "ok3",
	"Máu của bạn đã được hồi rồi nhé!": "ok4",
	"Thể lực của bạn đã được hồi đầy rồi nhé!": "ok5",
	"Xương gãy của bạn đã được chữa lành rồi nhé!": "ok6",
	"Khủng long của bạn đã được Set Prime rồi nhé!": "ok7",
	"Tiếp tế thịt đã được thả xuống chỗ bạn rồi nhé!": "ok8",
	"Hệ thống đã xử lý xong cho bạn rồi nhé!": "ok9",
	"Khủng long đã lớn 25%, nhớ cộng đột biến nhé!": "mu25",
	"Khủng long đã lớn 50%, nhớ cộng đột biến nhé!": "mu50",
	"Khủng long đã lớn 75%, nhớ cộng đột biến nhé!": "mu75",
}

var voiceRx = []struct {
	re *regexp.Regexp
	k  string
}{
	{regexp.MustCompile("^Chào bé .+ mới!"), "sp0"},
	{regexp.MustCompile("con mới đây rồi, cùng nuôi"), "sp1"},
	{regexp.MustCompile("^Khởi đầu mới! Bé"), "sp2"},
	{regexp.MustCompile("^Con non mới nè"), "sp3"},
	{regexp.MustCompile("^Spawn lại "), "rf1"},
	{regexp.MustCompile("^Đã khôi phục "), "rf2"},
	{regexp.MustCompile("^Đã khoá tăng trưởng "), "fz1"},
	{regexp.MustCompile("^Đánh Triceratops xong"), "rx0"},
	{regexp.MustCompile(" còn \\d+% máu"), "hp0"},
	{regexp.MustCompile("^Máu đang thấp"), "hp1"},
	{regexp.MustCompile("bị thương nặng"), "hp2"},
	{regexp.MustCompile("đang đói \\("), "hu0"},
	{regexp.MustCompile("^Bụng "), "hu1"},
	{regexp.MustCompile("^Đói \\d+%"), "hu2"},
	{regexp.MustCompile("khát nước rồi \\("), "th0"},
	{regexp.MustCompile("^Khát \\d+%"), "th1"},
	{regexp.MustCompile("^Nhớ cho .* uống nước"), "th2"},
	{regexp.MustCompile("^Thể lực sắp cạn"), "st0"},
	{regexp.MustCompile("mệt rồi, đi chậm"), "st1"},
	{regexp.MustCompile("^Sắp hết ô-xy"), "ox0"},
	{regexp.MustCompile("ngộp nước"), "ox1"},
	{regexp.MustCompile("^Ôi, .* bị gãy"), "fr0"},
	{regexp.MustCompile("lành được"), "fr1"},
	{regexp.MustCompile("^Gãy .* đau lắm"), "fr2"},
	{regexp.MustCompile("đang chảy máu"), "bl0"},
	{regexp.MustCompile("^Chảy máu rồi"), "bl1"},
	{regexp.MustCompile("đang ốm"), "sk0"},
	{regexp.MustCompile("bị bệnh rồi"), "sk1"},
	{regexp.MustCompile("lớn được \\d+%"), "gr0"},
	{regexp.MustCompile("^Sắp trưởng thành rồi"), "gr1"},
	{regexp.MustCompile("^Nuôi .* vui không"), "gr2"},
	{regexp.MustCompile("trưởng thành rồi, oai"), "ad0"},
	{regexp.MustCompile("^Chơi .* có vui không"), "ad1"},
	{regexp.MustCompile("của bạn đẹp ghê"), "ad2"},
}

func voiceKey(t string) string {
	if k, ok := voiceExact[t]; ok {
		return k
	}
	for _, r := range voiceRx {
		if r.re.MatchString(t) {
			return r.k
		}
	}
	if strings.Contains(t, "kho") && (strings.Contains(t, "cất") || strings.Contains(t, "Cất")) { // 8/12: cất kho xong → không đọc câu "Hệ thống đã xử lý xong…"
		return ""
	}
	if _, ok := aiSayGen.Load(t); ok { // 7/12: thông báo khác của chức năng tự động (có tên / số) → câu chung
		return "ok9"
	}
	return ""
}

var voiceCh = make(chan string, 4)

// aiSayGen: các câu thông báo của chức năng tự động (ai_say) — không có bản ghi riêng thì đọc câu chung ok9
var aiSayGen sync.Map

// âm lượng 0–100 (người chơi chỉnh ở khung Trợ lý AI), mặc định 50
var voiceVol atomic.Int32

var voiceVolOnce sync.Once

// voiceVolNow: âm lượng hiện tại (lần đầu đọc mức đã lưu — giọng mở app phát trước khi trang kịp gửi)
func voiceVolNow() int {
	if langIsEN.Load() { // 20/12: bản tiếng Anh tắt giọng nói AI (giọng chỉ có tiếng Việt)
		return 0
	}
	voiceVolOnce.Do(func() {
		voiceVol.Store(50) // 7/12: mặc định 50%
		if b, err := os.ReadFile(filepath.Join(baseDir, "ai_vol.txt")); err == nil {
			if v, e := strconv.Atoi(strings.TrimSpace(string(b))); e == nil && v >= 0 && v <= 100 {
				voiceVol.Store(int32(v))
			}
		}
	})
	return int(voiceVol.Load())
}

func voiceSetVol(v int) {
	if v < 0 {
		v = 0
	}
	if v > 100 {
		v = 100
	}
	voiceVolNow()
	if int(voiceVol.Swap(int32(v))) != v && baseDir != "" {
		os.WriteFile(filepath.Join(baseDir, "ai_vol.txt"), []byte(strconv.Itoa(v)), 0o644)
	}
}

func init() { go voiceLoop() }

func mci(cmd string) uintptr {
	p, _ := syscall.UTF16PtrFromString(cmd)
	r, _, _ := procMciSend.Call(uintptr(unsafe.Pointer(p)), 0, 0, 0)
	return r
}

func voiceLoop() {
	runtime.LockOSThread()
	open := false
	for t := range voiceCh {
	drain: // chỉ đọc câu mới nhất
		for {
			select {
			case t = <-voiceCh:
			default:
				break drain
			}
		}
		vol := voiceVolNow()
		if vol <= 0 {
			continue
		}
		var f, k string
		if strings.HasPrefix(t, "\x00") { // 9/12: file giọng đọc đúng câu (tạo qua Trạm, đã lưu ở máy)
			f, k = t[1:], "đúng câu"
		} else {
			k = voiceKey(t)
			if k == "" {
				continue
			}
			b, err := voiceFS.ReadFile("voice/" + k + ".mp3")
			if err != nil || baseDir == "" {
				continue
			}
			dir := filepath.Join(baseDir, "voice")
			f = filepath.Join(dir, k+".mp3")
			if st, e := os.Stat(f); e != nil || st.Size() != int64(len(b)) {
				os.MkdirAll(dir, 0o755)
				if os.WriteFile(f, b, 0o644) != nil {
					continue
				}
			}
		}
		if open {
			mci("close vnutvoice")
		}
		if r := mci(`open "` + f + `" type mpegvideo alias vnutvoice`); r != 0 {
			open = false
			logf("giọng trợ lý: không mở được %s (mci %d)", k, r)
			continue
		}
		open = true
		mci("setaudio vnutvoice volume to " + strconv.Itoa(vol*10)) // MCI: 0–1000
		mci("play vnutvoice")
	}
}

// voiceSay: đọc câu bong bóng (không chặn). 9/12: câu thông báo không có bản ghi sẵn (vd "Đã cộng đột biến Hồi máu khi mưa
// cho bạn rồi nhé!") → đọc ĐÚNG câu đó (giọng tạo qua Trạm); chỉ khi không tạo được ngay mới đọc câu chung như trước.
func voiceSay(t string) {
	if voiceCatMuted(t) {
		return
	}
	_, want := voiceTTSLines.Load(t)
	if _, rec := voiceExact[t]; !rec && (want || voiceKey(t) == "ok9") && voiceVolNow() > 0 && baseDir != "" {
		go func() {
			t0 := time.Now()
			if f := voiceTTS(t, 9*time.Second); f != "" {
				voicePush("\x00" + f)
			} else if time.Since(t0) < 2*time.Second { // lỗi ngay (mất mạng, hết lượt…) → câu chung; chờ lâu rồi mới lỗi → thôi không đọc (chữ đã hiện từ lâu)
				voicePush(t)
			}
		}()
		return
	}
	voicePush(t)
}

// voiceTTSLines: câu có tên loài… (vd lời chào con non) đọc ĐÚNG câu bằng giọng tạo qua Trạm; không tạo được ngay → bản ghi
// chung theo mẫu (voiceRx) nếu có, không có thì im
var voiceTTSLines sync.Map

// voiceSayExact: đọc đúng câu t (bản ghi sẵn nếu trùng, không thì tạo qua Trạm); không tạo được → im (không đọc câu chung)
func voiceSayExact(t string) {
	t = strings.TrimSpace(t)
	if voiceCatMuted(t) {
		return
	}
	if t == "" || voiceVolNow() <= 0 {
		return
	}
	if _, ok := voiceExact[t]; ok {
		voicePush(t)
		return
	}
	if f := voiceTTS(t, 12*time.Second); f != "" {
		voicePush("\x00" + f)
	}
}

func voicePush(t string) {
	if langIsEN.Load() {
		return
	}
	select {
	case voiceCh <- t:
	default:
	}
}

/* ---------- 9/12: GIỌNG ĐỌC ĐÚNG CÂU ----------
 * Câu không có bản ghi sẵn trong app → app nhờ trang tạo bằng giọng Thùy Trang qua Trạm (/v1/ai/tts — EverAI, như trợ lý AI
 * đọc câu trả lời; câu giống hệt Trạm trả bản đã lưu, không tốn credit lần 2), rồi lưu ở máy (voice/tts/<mã>.mp3) → lần sau đọc ngay. */
type ttsJob struct {
	once sync.Once
	done chan struct{}
	path string
}

func (j *ttsJob) finish(p string) { j.once.Do(func() { j.path = p; close(j.done) }) }

var (
	ttsJobs sync.Map // câu → *ttsJob đang tạo
	ttsFail sync.Map // câu → lúc tạo lỗi (3 phút không thử lại)
)

func ttsFile(t string) string {
	h := sha256.Sum256([]byte("tt1|" + t))
	return filepath.Join(baseDir, "voice", "tts", hex.EncodeToString(h[:10])+".mp3")
}

// voiceTTS: file giọng đọc đúng câu t — có sẵn ở máy thì trả ngay, chưa có thì nhờ trang tạo (chờ tối đa wait; wait 0 = chỉ tải trước)
func voiceTTS(t string, wait time.Duration) string {
	if baseDir == "" || strings.TrimSpace(t) == "" {
		return ""
	}
	f := ttsFile(t)
	if st, err := os.Stat(f); err == nil && st.Size() > 500 {
		return f
	}
	if v, ok := ttsFail.Load(t); ok && time.Since(v.(time.Time)) < 3*time.Minute {
		return ""
	}
	j := &ttsJob{done: make(chan struct{})}
	if v, loaded := ttsJobs.LoadOrStore(t, j); loaded {
		j = v.(*ttsJob)
	} else {
		go func() {
			evalApp("window.__vnutTts&&window.__vnutTts(" + jsStr(t) + ")")
			select {
			case <-j.done:
			case <-time.After(30 * time.Second):
				j.finish("")
			}
			if j.path == "" {
				ttsFail.Store(t, time.Now())
				logf("giọng đọc đúng câu: chưa tạo được %q", t)
			}
			ttsJobs.Delete(t)
		}()
	}
	if wait <= 0 {
		return ""
	}
	select {
	case <-j.done:
		return j.path
	case <-time.After(wait):
		return ""
	}
}

// voiceTTSDone: trang trả giọng đọc (data:audio/mpeg;base64,…; rỗng = lỗi) cho câu t → lưu file, báo bên đang chờ
func voiceTTSDone(t, data string) {
	v, ok := ttsJobs.Load(t)
	if !ok {
		return
	}
	j := v.(*ttsJob)
	p := ""
	if i := strings.Index(data, "base64,"); i >= 0 {
		if b, err := base64.StdEncoding.DecodeString(data[i+7:]); err == nil && len(b) > 500 && len(b) < 4<<20 {
			f := ttsFile(t)
			os.MkdirAll(filepath.Dir(f), 0o755)
			if os.WriteFile(f+".tmp", b, 0o644) == nil && os.Rename(f+".tmp", f) == nil {
				p = f
			}
		}
	}
	j.finish(p)
}

// ===== z320 (20/12, chủ server): người chơi bật / tắt giọng Trợ lý AI THEO TỪNG MỤC (trang CÀI ĐẶT) =====
// Mục: auto (tự động nuôi) · mut (đột biến) · kho (kho + trùng sinh) · danger (cảnh báo nguy hiểm) · radar (trạm giám sát AI)
// · ask (câu hỏi Y/N) · chat (trò chuyện) · xs (xổ số). Câu không thuộc mục nào tắt được (đọc thử âm lượng, bảng trong app) luôn đọc.
var (
	voiceMuteV   atomic.Value // map[string]bool
	voiceCatHint sync.Map     // câu → mục (nơi gọi biết rõ mục, vd câu hỏi 88% có chữ "khôi phục" nhưng là mục ask)
)

func voiceMuteSet(csv string) {
	m := map[string]bool{}
	for _, k := range strings.Split(csv, ",") {
		if k = strings.TrimSpace(k); k != "" {
			m[k] = true
		}
	}
	voiceMuteV.Store(m)
	logf("giọng trợ lý: mục đang tắt = %q", csv)
}

func voiceCat(t string) string {
	if c, ok := voiceCatHint.Load(t); ok {
		return c.(string)
	}
	l := strings.ToLower(t)
	has := func(a ...string) bool {
		for _, x := range a {
			if strings.Contains(l, x) {
				return true
			}
		}
		return false
	}
	switch {
	case has("cảm ơn bạn đã chơi ở viet nam ultra"):
		return "sys"
	case has("nhóm đông", "người chơi ở gần", "đang tiến về phía bạn", "trạm giám sát"):
		return "radar"
	case has("ô-xy", "ngoi lên", "nguy hiểm", "máu thấp", "bị tấn công", "cẩn thận", "thoát hiểm"):
		return "danger"
	case has("xổ số"):
		return "xs"
	case has("nhấn y", "bấm y"):
		return "ask"
	case has("đột biến"):
		return "mut"
	case has("vào kho", "cất kho", "trong kho", "lấy ra", "trùng sinh", "dịch chuyển", "khôi phục"):
		return "kho"
	case has("đã được hồi", "bơm no", "làm đầy", "tiếp tế", "chữa lành", "set prime", "hồi đầy"):
		return "auto"
	}
	return "chat"
}

func voiceCatMuted(t string) bool {
	m, _ := voiceMuteV.Load().(map[string]bool)
	if len(m) == 0 {
		return false
	}
	c := voiceCat(strings.TrimSpace(t))
	return c != "sys" && m[c]
}

// voiceSayExactCat: nơi gọi nói rõ mục của câu này
func voiceSayExactCat(cat, t string) {
	t = strings.TrimSpace(t)
	voiceCatHint.Store(t, cat)
	voiceSayExact(t)
}
