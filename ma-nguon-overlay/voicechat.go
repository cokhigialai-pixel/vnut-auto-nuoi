//go:build windows

package main

// 8/12: Voice chat theo khoảng cách — dùng XG Voice của nhà cung cấp máy chủ (XGamingServer, phạm vi do chủ server đặt trên panel).
// App mở trang voice trong một WebView2 riêng (cửa sổ "VOICE CHAT"): lần đầu người chơi nhập tên trong game + bấm Join,
// sau đó đóng cửa sổ thì voice vẫn chạy ngầm. Micro do app điều khiển theo 3 chế độ:
//   toggle = bấm phím để bật/tắt micro · ptt = giữ phím để nói · open = micro luôn mở.
// App chỉ bật/tắt luồng micro (track.enabled) — không đổi gì trên trang của XG.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

// z80 (12/12): bỏ XG Voice của máy chủ cũ → dùng trang voice theo khoảng cách của máy chủ mới (cùng phiên đăng nhập với Kho / Ngoại hình).
// Trang tự lấy vị trí khủng long từ game; app chỉ: tự bấm Kết nối, giữ quyền bật / tắt micro theo phím, chỉnh tầm nói + âm thanh 3D.
const vcURL = "https://islepilot.eu/p/your-islepilot-server/voice"

type vcConfig struct {
	Mode string `json:"mode"` // toggle | ptt | open
	Key  int    `json:"key"`  // mã phím Windows (VK)
	On   bool   `json:"on"`   // đang bật voice (mở lại app thì tự vào lại)
	Out  int    `json:"out"`  // 8/12: âm lượng nghe (0–200 %)
	In   int    `json:"in"`   // 8/12: âm lượng nói / micro (0–200 %)
	NsInOff  bool `json:"nsin_off"`  // 8/12: TẮT chống ồn micro (mặc định bật)
	NsOutOff bool `json:"nsout_off"` // 8/12: TẮT lọc ồn tiếng người khác (mặc định bật)
	Sp3dOff  bool `json:"sp3d_off"`  // z80: TẮT âm thanh 3D (mặc định bật — nghe được hướng + khoảng cách)
	Range    int  `json:"range"`     // z80: tầm nói 1 = thì thầm 8 m · 2 = thường 30 m · 3 = hét 80 m (0 = chưa chọn → 2)
	OutDev   string `json:"outdev"` // 20/12: loa / tai nghe đã chọn (tên thiết bị, rỗng = mặc định Windows)
	InDev    string `json:"indev"`  // 20/12: micro đã chọn
}

func vcRange(c vcConfig) int {
	if c.Range < 1 || c.Range > 3 {
		return 2
	}
	return c.Range
}

var (
	vcMu      sync.Mutex
	vcCfg     = vcConfig{Mode: "ptt", Key: 0x56, Out: 100, In: 100} // mặc định: giữ V để nói, âm lượng 100 %
	vcWnd     uintptr
	vcCtrl    uintptr
	vcView    uintptr
	vcReady   atomic.Bool
	devProbeUntil atomic.Int64 // 20/12: tạm cho trang app xin micro (đọc tên loa / mic, thử mic)
	vcTalk    atomic.Bool // micro đang mở
	vcKeyDown atomic.Bool
	vcCapture atomic.Bool // đang chờ người chơi bấm phím để đặt phím voice
	vcSess    *session    // trang chính (để báo trạng thái về giao diện)
	vcName    atomic.Value // tên trong game (tên Steam) — app tự điền vào trang voice
	vcPhase   atomic.Value // "" | joining | in | code | fail — trạng thái vào phòng (hiện trong bảng VOICE CHAT)
	vcJoinGen atomic.Int32
)

func vcPath() string { return filepath.Join(dataDir, "voice.json") }

func vcLoad() {
	b, err := os.ReadFile(vcPath())
	if err != nil {
		return
	}
	c := vcConfig{Mode: "ptt", Key: 0x56, Out: 100, In: 100}
	if json.Unmarshal(b, &c) == nil {
		c.Out, c.In = vcClamp(c.Out), vcClamp(c.In)
		if c.Mode != "toggle" && c.Mode != "ptt" && c.Mode != "open" {
			c.Mode = "ptt"
		}
		if c.Key <= 0 || c.Key > 0xFE {
			c.Key = 0x56
		}
		vcMu.Lock()
		vcCfg = c
		vcMu.Unlock()
	}
}

func vcSave() {
	vcMu.Lock()
	b, _ := json.Marshal(vcCfg)
	vcMu.Unlock()
	_ = os.WriteFile(vcPath(), b, 0o644)
}

func vcGet() vcConfig { vcMu.Lock(); defer vcMu.Unlock(); return vcCfg }

// vcStartup: gọi sau khi WebView2 của app đã chạy.
// z64: mở app là TỰ VÀO VOICE CHAT (chủ server yêu cầu) — kể cả lần trước đã tắt. Mic theo kiểu đã chọn (mặc định giữ V
// mới nói) → vào phòng chỉ nghe, không tự phát tiếng. Tắt trong bảng GIỌNG NÓI thì chỉ tắt tới lần mở app sau.
func vcStartup(s *session) {
	vcSess = s
	vcLoad()
	if c := vcGet(); !c.On && c.Mode == "open" { // lần trước đã tắt voice mà đang để mic luôn mở → tự vào phòng thì để mic TẮT (bấm phím mới nói), không phát tiếng bất ngờ
		vcMu.Lock()
		vcCfg.Mode = "toggle"
		vcMu.Unlock()
		vcTalk.Store(false)
		vcSave()
		logf("voice: lần trước đã tắt voice + mic luôn mở → tự vào phòng với mic tắt (bấm phím để nói)")
	}
	logf("voice: mở app → tự vào voice chat")
	onUI(func() { vcOpen(false) })
	vcStatus()
}

/* ---------- cửa sổ + WebView2 riêng cho trang voice ---------- */

var vcClassOnce sync.Once

func vcProc(h, m, wp, lp uintptr) uintptr {
	switch m {
	case 0x0005: // WM_SIZE
		if vcCtrl != 0 {
			var r RECT
			pGetClientRect.Call(h, uintptr(unsafe.Pointer(&r)))
			comCall(vcCtrl, 6, uintptr(unsafe.Pointer(&r))) // put_Bounds
		}
		return 0
	case WM_CLOSE: // đóng cửa sổ = cất xuống chạy ngầm (voice vẫn chạy)
		pShowWindow.Call(h, SW_HIDE)
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(h, m, wp, lp)
	return r
}

// vcOpen: tạo (nếu chưa có) và — show=true — hiện cửa sổ voice giữa màn hình chính. Chạy trên luồng giao diện.
func vcOpen(show bool) {
	if wvEnv == 0 {
		logf("voice: app không chạy bằng WebView2 → không mở được voice")
		return
	}
	if vcWnd == 0 {
		vcClassOnce.Do(func() {
			cursor, _, _ := pLoadCursorW.Call(0, 32512)
			bg, _, _ := pCreateSolidBrush.Call(rgb(16, 16, 16))
			wc := WNDCLASSEX{Size: uint32(unsafe.Sizeof(WNDCLASSEX{})), WndProc: syscall.NewCallback(vcProc), Instance: hInst, Cursor: cursor,
				ClassName: u16("VNUTVoice"), Icon: appIcon, IconSm: appIconSm, Background: bg}
			pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		})
		w := primaryWork()
		ww, hh := int32(520), int32(760)
		if hh > w.H()-40 {
			hh = w.H() - 40
		}
		x, y := w.Left+(w.W()-ww)/2, w.Top+(w.H()-hh)/2
		const style = 0x00CF0000 // WS_OVERLAPPEDWINDOW
		vcWnd, _, _ = pCreateWindowExW.Call(0x00000080, uintptr(unsafe.Pointer(u16("VNUTVoice"))), uintptr(unsafe.Pointer(u16("VNUT · VOICE CHAT (đóng cửa sổ thì voice vẫn chạy)"))),
			style, uintptr(x), uintptr(y), uintptr(ww), uintptr(hh), 0, 0, hInst, 0) // WS_EX_TOPMOST: nằm trên app
		if vcWnd == 0 {
			logf("voice: không tạo được cửa sổ")
			return
		}
		done := newHandler(true, func(hr, ctrl uintptr) uintptr {
			if err := hrErr(hr, "voice controller"); err != nil || ctrl == 0 {
				logf("voice: %v", err)
				return 0
			}
			comCall(ctrl, 1)
			vcCtrl = ctrl
			var view uintptr
			comCall(ctrl, 25, uintptr(unsafe.Pointer(&view)))
			if view == 0 {
				return 0
			}
			vcView = view
			pfWatch(view, "voice", func() { // z79: tiến trình vẽ của trang voice chết → mở lại trang voice (tự vào phòng lại)
				if vcView != 0 {
					vcReady.Store(false)
					comCall(vcView, 5, uintptr(unsafe.Pointer(u16(vcURL))))
				}
			})
			vcSetup()
			return 0
		})
		comCall(wvEnv, 3, vcWnd, done) // CreateCoreWebView2Controller (dùng chung hồ sơ với app → nhớ tên đã nhập)
	}
	_ = show // 8/12: không bao giờ hiện cửa sổ voice — app tự đăng nhập, mọi thứ điều khiển từ bảng VOICE CHAT
	vcMu.Lock()
	vcCfg.On = true
	vcMu.Unlock()
	vcSave()
	vcStatus()
}

// vcClose: thoát voice hẳn (rời phòng, tắt micro).
func vcClose() {
	if vcCtrl != 0 {
		comCall(vcCtrl, 24) // Close
		comCall(vcCtrl, 2)
	}
	if vcWnd != 0 {
		pDestroyWindow.Call(vcWnd)
	}
	vcWnd, vcCtrl, vcView = 0, 0, 0
	vcReady.Store(false)
	vcTalk.Store(false)
	vcMu.Lock()
	vcCfg.On = false
	vcMu.Unlock()
	vcSave()
	vcStatus()
	logf("voice: đã tắt")
}

// Script gắn vào trang voice: giữ lại các luồng micro mà trang xin, cho app bật/tắt (track.enabled),
// tiếng "tách" nhỏ khi bật/tắt micro (chỉ mình nghe, không gửi đi).
const vcInjectJS = `(function(){if(window.__vnutMic)return;var T=[],want=false,LITE=false,LV=[];
function ap(){T.forEach(function(t){try{t.enabled=want}catch(e){}});LV.forEach(function(f){try{f()}catch(e){}})}
var VO=1,VI=1,GS=[],MG=[],ME=[],OF=[],IF=[],NI=true,NO=true;
/* 20/12: loa / micro người chơi chọn trong app (theo tên thiết bị) */
var OD='',ID='',CXS=[],CH=[];
function did(k,lab){if(!lab)return Promise.resolve('');try{return navigator.mediaDevices.enumerateDevices().then(function(L){for(var i=0;i<L.length;i++)if(L[i].kind===k&&L[i].label===lab)return L[i].deviceId;return ''}).catch(function(){return ''})}catch(e){return Promise.resolve('')}}
function sk(o,id){try{if(o&&o.setSinkId){var r=o.setSinkId(id||'');if(r&&r.catch)r.catch(function(){})}}catch(e){}}
function sinkAll(){did('audiooutput',OD).then(function(id){CXS.forEach(function(c){sk(c,id)});ME.forEach(function(el){sk(el,id)})})}
/* 8/12: lọc ồn tiếng người khác: cắt tiếng ù trầm (<120 Hz) + tiếng rít cao (>7 kHz) + nén nhẹ cho đều giọng */
function nsOut(){OF.forEach(function(a){try{a[0].frequency.value=NO?120:10;a[1].frequency.value=NO?7000:22000;a[2].threshold.value=NO?-28:0;a[2].ratio.value=NO?3:1;a[2].knee.value=NO?20:0}catch(e){}})}
/* chống ồn micro: bộ chống ồn có sẵn của trình duyệt + lọc ù / rít + cổng chặn tiếng nền khi không nói */
function nsIn(){IF.forEach(function(f){try{f.hp.frequency.value=NI?100:10;f.lp.frequency.value=NI?8000:22000;f.on=NI;(f.tr||[]).forEach(function(t){try{t.applyConstraints({noiseSuppression:NI,echoCancellation:true,autoGainControl:NI})}catch(e){}})}catch(e){}})}
var dc=AudioNode.prototype.connect;AudioNode.prototype.connect=function(t){try{if(t instanceof AudioDestinationNode){var cx=t.context;if(!cx.__vnG){var gg=cx.createGain();gg.gain.value=VO;var oh=cx.createBiquadFilter();oh.type='highpass';var ol=cx.createBiquadFilter();ol.type='lowpass';var oc=cx.createDynamicsCompressor();
dc.call(gg,oh);dc.call(oh,ol);dc.call(ol,oc);dc.call(oc,t);cx.__vnG=gg;GS.push(gg);CXS.push(cx);if(OD)sinkAll();OF.push([oh,ol,oc]);nsOut()}if(this!==cx.__vnG){var a=[].slice.call(arguments);a[0]=cx.__vnG;return dc.apply(this,a)}}}catch(e){}return dc.apply(this,arguments)};
var vd=Object.getOwnPropertyDescriptor(HTMLMediaElement.prototype,'volume');function cl(x){return Math.max(0,Math.min(1,x))}
function reg(el){if(ME.indexOf(el)<0){ME.push(el);if(OD)did('audiooutput',OD).then(function(id){sk(el,id)})}}
Object.defineProperty(HTMLMediaElement.prototype,'volume',{configurable:true,get:function(){return this.__vb==null?vd.get.call(this):this.__vb},set:function(v){this.__vb=v;reg(this);vd.set.call(this,cl(v*VO))}});
var pl=HTMLMediaElement.prototype.play;HTMLMediaElement.prototype.play=function(){try{reg(this);if(this.__vb==null)this.__vb=vd.get.call(this);vd.set.call(this,cl(this.__vb*VO))}catch(e){}return pl.apply(this,arguments)};
var md=navigator.mediaDevices;if(md&&md.getUserMedia){var g=md.getUserMedia.bind(md);md.getUserMedia=function(c){try{if(c&&c.audio){if(c.audio===true)c.audio={};if(typeof c.audio==='object'){c.audio.noiseSuppression=NI;c.audio.echoCancellation=true;c.audio.autoGainControl=NI}}}catch(e){}var p0=(ID&&c&&typeof c.audio==='object')?did('audioinput',ID).then(function(id){if(id)c.audio.deviceId={exact:id}}):Promise.resolve();return p0.then(function(){return g(c)}).then(function(s){try{var at=s.getAudioTracks();if(!at.length)return s;at.forEach(function(t){T.push(t);t.enabled=want});
var ac=new AudioContext();try{ac.resume()}catch(e){}var src=ac.createMediaStreamSource(s),mg=ac.createGain();mg.gain.value=VI;var dst=ac.createMediaStreamDestination();
var hp=ac.createBiquadFilter();hp.type='highpass';var lp=ac.createBiquadFilter();lp.type='lowpass';var gt=ac.createGain();var an=ac.createAnalyser();an.fftSize=1024;
src.connect(hp);hp.connect(lp);lp.connect(an);lp.connect(gt);gt.connect(mg);mg.connect(dst);MG.push(mg);
var F={hp:hp,lp:lp,on:NI,tr:at};IF.push(F);var E={ac:ac,src:src,hp:hp,at:at,F:F};CH.push(E);nsIn();var buf=new Float32Array(an.fftSize),lastV=0,iv=0;
var lvT=function(){try{an.getFloatTimeDomainData(buf);var q=0;for(var i=0;i<buf.length;i++)q+=buf[i]*buf[i];var db=10*Math.log10(q/buf.length+1e-12);window.__vnutLv=Math.max(0,Math.min(1,(db+58)/40));if(!F.on){gt.gain.setTargetAtTime(1,ac.currentTime,0.01);return}var now=Date.now();if(db>-52)lastV=now;gt.gain.setTargetAtTime(now-lastV<250?1:0.02,ac.currentTime,now-lastV<250?0.005:0.08)}catch(e){}};
/* z212 máy yếu: chỉ đo tiếng micro (50 lần/giây) lúc đang mở mic — tắt mic thì nghỉ hẳn */
var lvRun=function(){var need=!LITE||want;if(need&&!iv)iv=setInterval(lvT,20);else if(!need&&iv){clearInterval(iv);iv=0;window.__vnutLv=0;try{gt.gain.setTargetAtTime(F.on?0.02:1,ac.currentTime,0.01)}catch(e){}}};LV.push(lvRun);lvRun();
var nt=dst.stream.getAudioTracks()[0];T.push(nt);nt.enabled=want;var st0=nt.stop.bind(nt);nt.stop=function(){try{E.at.forEach(function(t){t.stop()});ac.close()}catch(e){}st0()};
return new MediaStream([nt].concat(s.getVideoTracks()))}catch(e){return s}})}}
/* z212 máy yếu: trang voice chạy ngầm (không bao giờ hiện) → thôi vẽ giao diện + tắt hiệu ứng; âm thanh, vị trí 3D vẫn chạy như thường */
window.__vnutVcLite=function(on){LITE=!!on;LV.forEach(function(f){try{f()}catch(e){}});try{var d=document.documentElement,s=document.getElementById('vnut-vclite');if(LITE&&d&&!s){s=document.createElement('style');s.id='vnut-vclite';s.textContent='body{display:none!important}*,*::before,*::after{animation:none!important;transition:none!important}';d.appendChild(s)}else if(!LITE&&s)s.remove()}catch(e){}return LITE};
function swapMic(){did('audioinput',ID).then(function(id){CH.forEach(function(E){var a={noiseSuppression:NI,echoCancellation:true,autoGainControl:NI};if(id)a.deviceId={exact:id};g({audio:a}).then(function(ns){try{var na=ns.getAudioTracks();if(!na.length)return;var s2=E.ac.createMediaStreamSource(ns);try{E.src.disconnect()}catch(e){}s2.connect(E.hp);E.src=s2;E.at.forEach(function(t){var k=T.indexOf(t);if(k>=0)T.splice(k,1);try{t.stop()}catch(e){}});na.forEach(function(t){T.push(t);t.enabled=want});E.at=na;E.F.tr=na}catch(e){}}).catch(function(){})})})}
window.__vnutDev=function(o,i){var ci=(i||'')!==ID;OD=o||'';ID=i||'';sinkAll();if(ci&&CH.length)swapMic()};
window.__vnutNs=function(i,o){NI=!!i;NO=!!o;nsIn();nsOut()};
window.__vnutVol=function(o,i){VO=o;VI=i;GS.forEach(function(x){try{x.gain.value=VO}catch(e){}});MG.forEach(function(x){try{x.gain.value=VI}catch(e){}});
ME.forEach(function(el){try{var b=el.__vb==null?vd.get.call(el):el.__vb;el.__vb=b;vd.set.call(el,cl(b*VO))}catch(e){}});[].forEach.call(document.querySelectorAll('audio,video'),function(el){try{reg(el);if(el.__vb==null)el.__vb=vd.get.call(el);vd.set.call(el,cl(el.__vb*VO))}catch(e){}})};
var ac=null;function tick(on){try{ac=ac||new AudioContext();var o=ac.createOscillator(),v=ac.createGain();o.frequency.value=on?880:520;v.gain.value=0.06;o.connect(v);v.connect(ac.destination);o.start();o.stop(ac.currentTime+0.06)}catch(e){}}
window.__vnutMic=function(on,snd){on=!!on;var ch=on!==want;want=on;ap();if(ch&&snd)tick(on);return T.length};
setInterval(ap,1000);
/* z80: điều khiển trang voice của máy chủ mới bằng cấu trúc nút (không dựa vào chữ → trang đổi ngôn ngữ vẫn chạy) */
function Q(x){return [].slice.call(document.querySelectorAll('main '+x))}
function cb(){return Q('button[data-variant="default"][data-size="lg"]')[0]} /* nút Kết nối */
function mb(){return Q('button[data-size="icon"]')[0]} /* nút tắt mic: chỉ bấm được khi đã vào phòng */
window.__vnutVState=function(){var m=mb();if(m&&!m.disabled)return 'in';if(cb())return 'lobby';return document.querySelector('main')?'login':'load'};
window.__vnutAuto=function(){if(window.__vnutVState()!=='lobby')return;var b=cb();if(b&&!b.disabled)b.click()};
/* cách nói của trang = luôn bật (app tự bật / tắt micro theo phím) · âm thanh 3D · tầm nói 1–3 */
window.__vnutIpSet=function(sp,rg){try{var P=Q('button[aria-pressed]'),md=P.filter(function(b){return !/\d\s*m\b/.test(b.innerText||'')});if(md.length>=3&&md[2].getAttribute('aria-pressed')!=='true')md[2].click();
var ck=Q('input[type="checkbox"]');if(!ck.length){var g=Q('button[data-variant="ghost"][data-size="sm"]')[0];if(g){g.click();setTimeout(function(){window.__vnutIpSet(sp,rg)},400)}return 'mở thêm'}
if(ck[0]&&ck[0].checked!==!!sp)ck[0].click();
var R=P.filter(function(b){return /\d\s*m\b/.test(b.innerText||'')}),r=R[rg-1];if(r&&!r.disabled&&r.getAttribute('aria-pressed')!=='true')r.click();
return 'ok '+md.length+' '+ck.length+' '+R.length}catch(e){return 'lỗi '+e}};
})();`

func vcSetup() {
	var settings uintptr
	comCall(vcView, 3, uintptr(unsafe.Pointer(&settings)))
	if settings != 0 {
		comCall(settings, 10, 0) // put_IsStatusBarEnabled(false)
		comCall(settings, 12, 0) // put_AreDevToolsEnabled(false)
	}
	comCall(vcCtrl, 4, 1) // put_IsVisible(true) — cửa sổ ẩn vẫn giữ trang chạy (âm thanh không bị ngắt)
	var r RECT
	pGetClientRect.Call(vcWnd, uintptr(unsafe.Pointer(&r)))
	comCall(vcCtrl, 6, uintptr(unsafe.Pointer(&r)))
	// cho phép micro (chỉ micro) không cần hỏi
	var tokP [8]byte
	comCall(vcView, 23, newHandler(false, func(sender, args uintptr) uintptr { // add_PermissionRequested
		var kind int32
		comCall(args, 4, uintptr(unsafe.Pointer(&kind))) // get_PermissionKind
		if kind == 1 {                                     // MICROPHONE
			comCall(args, 7, 1) // put_State(ALLOW)
		}
		return 0
	}), uintptr(unsafe.Pointer(&tokP[0])))
	var tokN [8]byte
	comCall(vcView, 15, newHandler(false, func(sender, args uintptr) uintptr { // add_NavigationCompleted
		vcReady.Store(true)
		vcApply(false)
		vcVol()
		vcDev()
		vcLiteApply() // z212: chế độ máy yếu
		go vcAutoJoin()
		return 0
	}), uintptr(unsafe.Pointer(&tokN[0])))
	comCall(vcView, 27, uintptr(unsafe.Pointer(u16(vcInjectJS))), newHandler(true, func(hr, id uintptr) uintptr {
		comCall(vcView, 5, uintptr(unsafe.Pointer(u16(vcURL)))) // Navigate
		return 0
	}))
	logf("voice: mở %s", vcURL)
}

/* ---------- micro: bật / tắt theo chế độ ---------- */

func vcEval(js string) {
	onUI(func() {
		if vcView != 0 {
			comCall(vcView, 29, uintptr(unsafe.Pointer(u16(js))), newHandler(true, func(a, b uintptr) uintptr { return 0 }))
		}
	})
}

// vcApply: đẩy trạng thái micro hiện tại xuống trang voice.
func vcApply(snd bool) {
	c := vcGet()
	on := vcTalk.Load()
	if c.Mode == "open" {
		on = true
		vcTalk.Store(true)
	}
	if !vcReady.Load() {
		return
	}
	s := "false"
	if snd {
		s = "true"
	}
	if on {
		vcEval("window.__vnutMic&&window.__vnutMic(true," + s + ")")
	} else {
		vcEval("window.__vnutMic&&window.__vnutMic(false," + s + ")")
	}
}

// vcKey: gọi từ hook bàn phím cho MỌI phím (không nuốt phím — game vẫn nhận). down = nhấn, false = nhả.
func vcKey(vk uint32, down bool) {
	if vcCapture.Load() {
		if down {
			if vk == VK_ESCAPE {
				vcCapture.Store(false)
				vcStatus()
				return
			}
			vcCapture.Store(false)
			vcMu.Lock()
			vcCfg.Key = int(vk)
			vcMu.Unlock()
			vcSave()
			logf("voice: đặt phím voice = %s", vcKeyName(int(vk)))
			vcStatus()
		}
		return
	}
	c := vcGet()
	if vcWnd == 0 || c.Mode == "open" || int(vk) != c.Key {
		return
	}
	if down {
		if vcKeyDown.Swap(true) {
			return // phím lặp khi giữ
		}
		if c.Mode == "ptt" {
			vcTalk.Store(true)
		} else {
			vcTalk.Store(!vcTalk.Load())
		}
		vcApply(true)
		vcStatus()
		return
	}
	vcKeyDown.Store(false)
	if c.Mode == "ptt" {
		vcTalk.Store(false)
		vcApply(true)
		vcStatus()
	}
}

func vcKeyName(vk int) string {
	switch {
	case vk >= 0x41 && vk <= 0x5A, vk >= 0x30 && vk <= 0x39:
		return string(rune(vk))
	case vk >= 0x70 && vk <= 0x87:
		return "F" + itoa(vk-0x6F)
	case vk >= 0x60 && vk <= 0x69:
		return "Num " + itoa(vk-0x60)
	}
	names := map[int]string{0x20: "Space", 0x10: "Shift", 0xA0: "Shift trái", 0xA1: "Shift phải", 0x11: "Ctrl", 0xA2: "Ctrl trái", 0xA3: "Ctrl phải",
		0x12: "Alt", 0xA4: "Alt trái", 0xA5: "Alt phải", 0x14: "Caps Lock", 0xC0: "`", 0xBD: "-", 0xBB: "=", 0xDB: "[", 0xDD: "]", 0xDC: "\\",
		0xBA: ";", 0xDE: "'", 0xBC: ",", 0xBE: ".", 0xBF: "/", 0x2D: "Insert", 0x2E: "Delete", 0x24: "Home", 0x23: "End", 0x21: "Page Up", 0x22: "Page Down",
		0x26: "↑", 0x28: "↓", 0x25: "←", 0x27: "→", 0x13: "Pause", 0x91: "Scroll Lock"}
	if n, ok := names[vk]; ok {
		return n
	}
	return "Phím " + itoa(vk)
}

// vcStatus: báo trạng thái voice về giao diện app (window.__vnutVoice).
func vcStatus() {
	if vcSess == nil {
		return
	}
	c := vcGet()
	talk := vcTalk.Load() || c.Mode == "open"
	ph, _ := vcPhase.Load().(string)
	st := map[string]any{"on": vcWnd != 0, "mode": c.Mode, "key": vcKeyName(c.Key), "talk": talk && vcWnd != 0, "cap": vcCapture.Load(), "phase": ph, "out": c.Out, "in": c.In, "nsin": !c.NsInOff, "nsout": !c.NsOutOff, "ns3d": !c.Sp3dOff, "range": vcRange(c), "outdev": c.OutDev, "indev": c.InDev}
	b, _ := json.Marshal(st)
	vcSess.eval("window.__vnutVoice&&window.__vnutVoice(" + string(b) + ")")
}

// vcCmd: lệnh từ giao diện app (host cmd "voice", msg = "open" | "show" | "close" | "mode:ptt" | "key" | "state").
func vcCmd(s *session, msg, name string) {
	vcSess = s
	if n := strings.TrimSpace(name); n != "" {
		vcName.Store(n)
	}
	switch {
	case msg == "open":
		vcRetry.Store(0)
		onUI(func() { vcOpen(false) })
	case msg == "retry":
		vcRetry.Store(0)
		onUI(func() {
			if vcView != 0 {
				comCall(vcView, 5, uintptr(unsafe.Pointer(u16(vcURL))))
			} else {
				vcOpen(false)
			}
		})
	case strings.HasPrefix(msg, "code:"):
		code := strings.TrimSpace(strings.TrimPrefix(msg, "code:"))
		if code == "" {
			return
		}
		b, _ := json.Marshal(code)
		vcEval("window.__vnutCode&&window.__vnutCode(" + string(b) + ")")
		vcSetPhase("joining")
		go func() { time.Sleep(4 * time.Second); vcAutoJoinCheck() }()
	case msg == "close":
		vcJoinGen.Add(1)
		vcPhase.Store("")
		onUI(vcClose)
	case strings.HasPrefix(msg, "mode:"):
		md := strings.TrimPrefix(msg, "mode:")
		if md != "toggle" && md != "ptt" && md != "open" {
			return
		}
		vcMu.Lock()
		vcCfg.Mode = md
		vcMu.Unlock()
		vcTalk.Store(md == "open")
		vcSave()
		vcApply(false)
		vcStatus()
	case msg == "key":
		vcCapture.Store(true)
		vcStatus()
		go func() { // 10 giây không bấm gì → huỷ
			time.Sleep(10 * time.Second)
			if vcCapture.Swap(false) {
				vcStatus()
			}
		}()
	case strings.HasPrefix(msg, "vol_out:"), strings.HasPrefix(msg, "vol_in:"):
		i := strings.IndexByte(msg, ':')
		n := 0
		for _, ch := range msg[i+1:] {
			if ch < '0' || ch > '9' {
				break
			}
			n = n*10 + int(ch-'0')
		}
		vcMu.Lock()
		if strings.HasPrefix(msg, "vol_out:") {
			vcCfg.Out = vcClamp(n)
		} else {
			vcCfg.In = vcClamp(n)
		}
		vcMu.Unlock()
		vcSave()
		vcVol()
	case strings.HasPrefix(msg, "ns_in:"), strings.HasPrefix(msg, "ns_out:"):
		off := strings.HasSuffix(msg, ":0")
		vcMu.Lock()
		if strings.HasPrefix(msg, "ns_in:") {
			vcCfg.NsInOff = off
		} else {
			vcCfg.NsOutOff = off
		}
		vcMu.Unlock()
		vcSave()
		vcVol()
		vcStatus()
	case strings.HasPrefix(msg, "ns_3d:"): // z80: âm thanh 3D
		vcMu.Lock()
		vcCfg.Sp3dOff = strings.HasSuffix(msg, ":0")
		vcMu.Unlock()
		vcSave()
		vcIpApply()
		vcStatus()
	case strings.HasPrefix(msg, "range:"): // z80: tầm nói 1–3
		if n := int(msg[len(msg)-1] - '0'); n >= 1 && n <= 3 {
			vcMu.Lock()
			vcCfg.Range = n
			vcMu.Unlock()
			vcSave()
			vcIpApply()
			vcStatus()
		}
	case msg == "devprobe": // 20/12: trang app sắp đọc danh sách loa / mic hoặc thử mic
		devProbeUntil.Store(time.Now().Add(15 * time.Second).UnixNano())
	case strings.HasPrefix(msg, "outdev:"), strings.HasPrefix(msg, "indev:"):
		i := strings.IndexByte(msg, ':')
		v := strings.TrimSpace(msg[i+1:])
		if len(v) > 200 {
			v = v[:200]
		}
		vcMu.Lock()
		if strings.HasPrefix(msg, "outdev:") {
			vcCfg.OutDev = v
		} else {
			vcCfg.InDev = v
		}
		vcMu.Unlock()
		vcSave()
		vcDev()
		vcStatus()
	case msg == "state":
		vcStatus()
	}
}

// vcAutoJoin (z80): trang voice của máy chủ mới — tự bấm Kết nối rồi đặt cách nói / âm thanh 3D / tầm nói theo cài đặt trong app.
// Chưa đăng nhập Kho & Ngoại hình (cùng phiên đăng nhập) → chờ; đăng nhập xong app tự tải lại trang voice (vcAuthOK).
func vcAutoJoin() {
	gen := vcJoinGen.Add(1)
	vcSetPhase("joining")
	said := false
	for i := 0; i < 48; i++ { // ~2 phút
		time.Sleep(2500 * time.Millisecond)
		if vcJoinGen.Load() != gen || vcWnd == 0 {
			return
		}
		ch := make(chan string, 1)
		vcQuery("window.__vnutVState?window.__vnutVState():''", func(r string) { ch <- r })
		var r string
		select {
		case r = <-ch:
		case <-time.After(3 * time.Second):
		}
		switch {
		case strings.Contains(r, "in"): // "in" — đã vào phòng ("login" không chứa … xét sau)
			if strings.Contains(r, "login") {
				if !said {
					said = true
					logf("voice: chưa đăng nhập Kho & Ngoại hình → chờ đăng nhập xong sẽ tự vào voice")
				}
				vcSetPhase("login")
				continue
			}
			vcSetPhase("in")
			logf("voice: đã vào phòng (voice theo khoảng cách của máy chủ)")
			vcIpApply()
			vcApply(false)
			vcVol()
			return
		case strings.Contains(r, "lobby"):
			vcSetPhase("joining")
			vcEval("window.__vnutAuto&&window.__vnutAuto()")
		}
	}
	if ph, _ := vcPhase.Load().(string); ph == "login" {
		return // vẫn chờ đăng nhập — không tính là lỗi
	}
	n := vcRetry.Add(1)
	if n <= 2 {
		logf("voice: chưa vào được phòng → tải lại trang voice, thử lần %d", n+1)
		onUI(func() {
			if vcView != 0 {
				comCall(vcView, 5, uintptr(unsafe.Pointer(u16(vcURL)))) // Navigate → NavigationCompleted → vcAutoJoin
			}
		})
		return
	}
	vcSetPhase("fail")
	logf("voice: thử 3 lần vẫn chưa vào được phòng")
}

// vcIpApply: đặt cách nói của trang = luôn bật (app giữ quyền bật / tắt micro), âm thanh 3D, tầm nói. Gọi 2 lần vì lần đầu có thể
// phải mở phần cài đặt thêm của trang.
func vcIpApply() {
	c := vcGet()
	js := "window.__vnutIpSet&&window.__vnutIpSet(" + map[bool]string{true: "false", false: "true"}[c.Sp3dOff] + "," + itoa(vcRange(c)) + ")"
	vcEval(js)
	go func() { time.Sleep(1200 * time.Millisecond); vcEval(js) }()
}

// vcAuthOK: Kho & Ngoại hình vừa báo đã đăng nhập đúng tài khoản (gọi trên luồng giao diện) → trang voice đang chờ đăng nhập thì tải lại.
func vcAuthOK() {
	if ph, _ := vcPhase.Load().(string); ph == "login" && vcView != 0 {
		logf("voice: đã đăng nhập → tải lại trang voice")
		comCall(vcView, 5, uintptr(unsafe.Pointer(u16(vcURL))))
	}
}

var vcRetry atomic.Int32

func vcSetPhase(p string) {
	vcPhase.Store(p)
	if p == "in" {
		vcRetry.Store(0)
	}
	vcStatus()
}

// vcQuery: chạy JS trong trang voice và lấy kết quả (gọi fn trên luồng giao diện).
func vcQuery(js string, fn func(string)) {
	onUI(func() {
		if vcView == 0 {
			return
		}
		comCall(vcView, 29, uintptr(unsafe.Pointer(u16(js))), newHandler(true, func(hr, res uintptr) uintptr {
			fn(wstr(res))
			return 0
		}))
	})
}

// vcAutoJoinCheck: sau khi nhập mã — xem đã vào phòng chưa.
func vcAutoJoinCheck() {
	vcQuery("window.__vnutVState?window.__vnutVState():''", func(r string) {
		switch {
		case strings.Contains(r, "code"):
			vcSetPhase("code")
		case strings.Contains(r, "in"):
			vcSetPhase("in")
		default:
			go vcAutoJoin()
		}
	})
}

func vcClamp(v int) int {
	if v < 0 {
		return 0
	}
	if v > 200 {
		return 200
	}
	return v
}

// vcDev (20/12): đẩy loa / micro đã chọn xuống trang voice (theo tên thiết bị — mã thiết bị mỗi trang mỗi khác).
func vcDev() {
	c := vcGet()
	if !vcReady.Load() {
		return
	}
	o, _ := json.Marshal(c.OutDev)
	i, _ := json.Marshal(c.InDev)
	vcEval("window.__vnutDev&&window.__vnutDev(" + string(o) + "," + string(i) + ")")
}

// vcVol: đẩy âm lượng nghe / nói xuống trang voice.
func vcVol() {
	c := vcGet()
	if !vcReady.Load() {
		return
	}
	vcEval("window.__vnutVol&&window.__vnutVol(" + itoa(c.Out) + "/100," + itoa(c.In) + "/100)")
	b := func(x bool) string {
		if x {
			return "false"
		}
		return "true"
	}
	vcEval("window.__vnutNs&&window.__vnutNs(" + b(c.NsInOff) + "," + b(c.NsOutOff) + ")")
}
