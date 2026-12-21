package main

import (
	"bufio"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"os"
	"path/filepath"
	"time"
)

type target struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	URL  string `json:"url"`
	WS   string `json:"webSocketDebuggerUrl"`
}

// localGet: GET http://127.0.0.1:port/path (cổng debug cục bộ) — không cần net/http
func localGet(port int, path string) ([]byte, error) {
	c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 2*time.Second)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err := io.WriteString(c, "GET "+path+" HTTP/1.0\r\nHost: 127.0.0.1\r\n\r\n"); err != nil {
		return nil, err
	}
	b, err := io.ReadAll(io.LimitReader(c, 4<<20))
	if err != nil && len(b) == 0 {
		return nil, err
	}
	i := strings.Index(string(b), "\r\n\r\n")
	if i < 0 || !strings.Contains(string(b[:i]), " 200") {
		return nil, errors.New("debug port: bad response")
	}
	return b[i+4:], nil
}

func listTargets(port int) ([]target, error) {
	b, err := localGet(port, "/json/list")
	if err != nil {
		return nil, err
	}
	var ts []target
	return ts, json.Unmarshal(b, &ts)
}

// closeBrowser đóng Edge (của app) qua cổng debug.
func closeBrowser(port int) {
	b, err := localGet(port, "/json/version")
	if err != nil {
		return
	}
	var v struct {
		WS string `json:"webSocketDebuggerUrl"`
	}
	_ = json.Unmarshal(b, &v)
	if v.WS == "" {
		return
	}
	ws, err := wsDial(v.WS)
	if err != nil {
		return
	}
	defer ws.Close()
	b, _ = json.Marshal(map[string]any{"id": 1, "method": "Browser.close"})
	_ = ws.WriteText(b)
	time.Sleep(300 * time.Millisecond)
}

/* ---------- Phiên CDP gắn với một trang ---------- */

type session struct {
	wv      bool // chạy trong WebView2 của app (không qua cổng debug của Edge)
	ws      *wsConn
	wmu     sync.Mutex
	id      int
	pmu     sync.Mutex
	pending map[int]chan json.RawMessage
	target  target
	winID   int
}

var (
	curSessMu sync.Mutex
	curSess   *session // phiên của trang your-server.example.com đang hiện
)

func currentSession() *session {
	curSessMu.Lock()
	defer curSessMu.Unlock()
	return curSess
}

func (s *session) send(method string, params any) (json.RawMessage, error) {
	if s.wv {
		return wvSend(method, params)
	}
	s.pmu.Lock()
	s.id++
	id := s.id
	ch := make(chan json.RawMessage, 1)
	s.pending[id] = ch
	s.pmu.Unlock()
	m := map[string]any{"id": id, "method": method}
	if params != nil {
		m["params"] = params
	}
	b, _ := json.Marshal(m)
	s.wmu.Lock()
	err := s.ws.WriteText(b)
	s.wmu.Unlock()
	if err != nil {
		return nil, err
	}
	select {
	case r := <-ch:
		var e struct {
			Error  *struct{ Message string } `json:"error"`
			Result json.RawMessage           `json:"result"`
		}
		_ = json.Unmarshal(r, &e)
		if e.Error != nil {
			return nil, errors.New(e.Error.Message)
		}
		return e.Result, nil
	case <-time.After(10 * time.Second):
		s.pmu.Lock()
		delete(s.pending, id)
		s.pmu.Unlock()
		return nil, errors.New("timeout")
	}
}

// eval chạy JS trong trang (không chờ kết quả).
func (s *session) eval(js string) {
	if s.wv {
		wvEval(js)
		return
	}
	go func() { _, _ = s.send("Runtime.evaluate", map[string]any{"expression": js}) }()
}

func jsStr(v any) string { b, _ := json.Marshal(v); return string(b) }

// evalApp chạy JS trong trang app hiện tại (nếu có).
func evalApp(js string) {
	if s := currentSession(); s != nil {
		s.eval(js)
	}
}

// earlyJS: che trang web ngay từ đầu (tránh nháy), tắt dịch trang.
// studioEarlyJS: Skin Studio mở trong khung của app → ẩn thanh tiêu đề/menu của trang ngay từ đầu (không nháy).
// rafGateJS: chạy sớm trong mọi khung trang (cả iframe). Cho phép app tạm dừng vẽ (requestAnimationFrame)
// của khung nào không hiện trên màn hình → đỡ tốn CPU/GPU, game không bị tụt FPS. Bật lại là chạy tiếp.
const rafGateJS = `(function(){var w=window;if(w.__vnutGate)return;try{var o=w.requestAnimationFrame.bind(w),oc=w.cancelAnimationFrame.bind(w),q=new Map(),n=1e9,g={off:false};g.set=function(off){off=!!off;if(g.off===off)return;g.off=off;try{var d=document.documentElement;if(d)d.classList.toggle('vnut-off',off)}catch(e){}if(!off){var c=Array.from(q.values());q.clear();c.forEach(function(cb){o(cb)})}};w.requestAnimationFrame=function(cb){if(g.off){var id=++n;q.set(id,cb);return id}return o(cb)};w.cancelAnimationFrame=function(id){if(q.has(id))q.delete(id);else oc(id)};w.__vnutGate=g;var st=function(){var d=document.documentElement;if(!d)return setTimeout(st,0);if(document.getElementById('vnut-off-css'))return;var s=document.createElement('style');s.id='vnut-off-css';s.textContent='html.vnut-off *,html.vnut-off *::before,html.vnut-off *::after{animation-play-state:paused!important;transition:none!important}*{backdrop-filter:none!important;-webkit-backdrop-filter:none!important}';d.appendChild(s)};st()}catch(e){}})();`

const studioEarlyJS = `(function g(){if(window.top===window||!/^\/studio/.test(location.pathname))return;var d=document.documentElement;if(!d){return setTimeout(g,0)}if(document.getElementById('vnut-skin-css'))return;var s=document.createElement('style');s.id='vnut-skin-css';s.textContent='html:root,html:root[data-agent-look][data-agent-look],html[data-site-theme] body.studiolab,body.studiolab.lab{--bg:#121313!important;--bg-2:#181a18!important;--bg-deep:#0d0e0e!important;--surface:#1b1d1a!important;--surface-2:#24271f!important;--surface-3:#2e3229!important;--surface-sink:#0f100f!important;--surface-hover:rgba(224,100,43,.09)!important;--fg:#ecede7!important;--fg-dim:#c4c9bd!important;--fg-mute:#9aa196!important;--border:#33372f!important;--border-2:#4b5047!important;--edge:#5f6559!important;--edge-lit:#8f9787!important;--chisel:rgba(143,151,135,.3)!important;--accent:#e0642b!important;--accent-hi:#f08a50!important;--accent-rgb:224,100,43!important;--accent-wash:rgba(224,100,43,.09)!important;--accent-wash-2:rgba(224,100,43,.13)!important;--accent-glow:rgba(224,100,43,.28)!important;--primary:#e0642b!important;--on-primary:#1e0a02!important;--grad-btn-primary:linear-gradient(180deg,#f08a50,#c24d1c)!important;--grad-btn-primary-hover:linear-gradient(180deg,#f59a64,#d2581f)!important;--grad-cta:linear-gradient(180deg,#2e3229,#24271f)!important;--grad-card:linear-gradient(180deg,#1b1d1a,#0f100f)!important;--op-0:#0f100f!important;--op-1:#151715!important;--op-2:#1d201b!important;--op-fg:#ecede7!important;--op-dim:#b1baae!important;--op-mute:#858d80!important;--op-glass:rgba(21,23,21,.92)!important;--op-solid:rgba(21,23,21,.97)!important;--op-hair:rgba(160,170,150,.15)!important;--op-hair-hi:rgba(160,170,150,.28)!important;--op-blur:none!important;--av-ink:#ecede7!important;--av-ink-2:#c4c9bd!important;--av-ink-3:#9aa196!important;--av-panel:#1b1d1a!important;--av-panel-2:#24271f!important;--av-line:#4b5047!important;--av-line-dim:#33372f!important;--av-jade:#e0642b!important;--av-jade-lt:#f08a50!important;--av-jade-hot:#f08a50!important;--av-amber:#e0642b!important;--av-on-jade:#1e0a02!important;--stage-floor:radial-gradient(75% 60% at 50% 82%,rgba(95,154,74,.16),transparent 70%),radial-gradient(50% 34% at 76% 6%,rgba(224,100,43,.10),transparent 65%),linear-gradient(180deg,#1b1d1a 0%,#0d0e0e 88%)!important;--backdrop-layers:radial-gradient(1100px 620px at 82% -8%,rgba(224,100,43,.10),transparent 62%),linear-gradient(180deg,#121313 0%,#0d0e0e 100%)!important}html body.studiolab *{backdrop-filter:none!important;-webkit-backdrop-filter:none!important}html body.studiolab .btn-primary,html body.studiolab #apply-ingame{background:linear-gradient(180deg,#f08a50,#c24d1c)!important;color:#1e0a02!important;border-color:#e0642b!important}html body.studiolab .chip.on{background:#e0642b!important;border-color:#e0642b!important;color:#1e0a02!important}html body.studiolab #sg-open{background:#24271f!important;border-color:#5f6559!important}html #sd-view.sd-view{width:640px!important;max-width:calc(100% - 32px)!important;box-sizing:border-box!important}html,body{overflow:hidden!important;background:#121313!important}header.nav,header.ag-top,.ag-scrim,#ag-side,.ag-scene,#wc-livebar,.skip,.ag-on{display:none!important}#workspace,.lab-workspace{position:fixed!important;inset:0!important;top:0!important;height:100vh!important;width:100vw!important;margin:0!important}#main.lab-main,#stage-wrap{height:100%!important}';d.appendChild(s)})();`

const gamesEarlyJS = `(function g(){if(window.top===window||!/^\/games/.test(location.pathname))return;var d=document.documentElement;if(!d){return setTimeout(g,0)}if(document.getElementById('vnut-games-css'))return;var s=document.createElement('style');s.id='vnut-games-css';s.textContent='html:root,html:root[data-agent-look][data-agent-look],html[data-site-theme] body.studiolab,body.studiolab.lab{--bg:#121313!important;--bg-2:#181a18!important;--bg-deep:#0d0e0e!important;--surface:#1b1d1a!important;--surface-2:#24271f!important;--surface-3:#2e3229!important;--surface-sink:#0f100f!important;--surface-hover:rgba(224,100,43,.09)!important;--fg:#ecede7!important;--fg-dim:#c4c9bd!important;--fg-mute:#9aa196!important;--border:#33372f!important;--border-2:#4b5047!important;--edge:#5f6559!important;--edge-lit:#8f9787!important;--chisel:rgba(143,151,135,.3)!important;--accent:#e0642b!important;--accent-hi:#f08a50!important;--accent-rgb:224,100,43!important;--accent-wash:rgba(224,100,43,.09)!important;--accent-wash-2:rgba(224,100,43,.13)!important;--accent-glow:rgba(224,100,43,.28)!important;--primary:#e0642b!important;--on-primary:#1e0a02!important;--grad-btn-primary:linear-gradient(180deg,#f08a50,#c24d1c)!important;--grad-btn-primary-hover:linear-gradient(180deg,#f59a64,#d2581f)!important;--grad-cta:linear-gradient(180deg,#2e3229,#24271f)!important;--grad-card:linear-gradient(180deg,#1b1d1a,#0f100f)!important;--op-0:#0f100f!important;--op-1:#151715!important;--op-2:#1d201b!important;--op-fg:#ecede7!important;--op-dim:#b1baae!important;--op-mute:#858d80!important;--op-glass:rgba(21,23,21,.92)!important;--op-solid:rgba(21,23,21,.97)!important;--op-hair:rgba(160,170,150,.15)!important;--op-hair-hi:rgba(160,170,150,.28)!important;--op-blur:none!important;--av-ink:#ecede7!important;--av-ink-2:#c4c9bd!important;--av-ink-3:#9aa196!important;--av-panel:#1b1d1a!important;--av-panel-2:#24271f!important;--av-line:#4b5047!important;--av-line-dim:#33372f!important;--av-jade:#e0642b!important;--av-jade-lt:#f08a50!important;--av-jade-hot:#f08a50!important;--av-amber:#e0642b!important;--av-on-jade:#1e0a02!important;--stage-floor:radial-gradient(75% 60% at 50% 82%,rgba(95,154,74,.16),transparent 70%),radial-gradient(50% 34% at 76% 6%,rgba(224,100,43,.10),transparent 65%),linear-gradient(180deg,#1b1d1a 0%,#0d0e0e 88%)!important;--backdrop-layers:radial-gradient(1100px 620px at 82% -8%,rgba(224,100,43,.10),transparent 62%),linear-gradient(180deg,#121313 0%,#0d0e0e 100%)!important}html body.studiolab *{backdrop-filter:none!important;-webkit-backdrop-filter:none!important}html body.studiolab .btn-primary,html body.studiolab #apply-ingame{background:linear-gradient(180deg,#f08a50,#c24d1c)!important;color:#1e0a02!important;border-color:#e0642b!important}html body.studiolab .chip.on{background:#e0642b!important;border-color:#e0642b!important;color:#1e0a02!important}html body.studiolab #sg-open{background:#24271f!important;border-color:#5f6559!important}html,body{background:#121313!important}header.nav,header.ag-top,.ag-scrim,#ag-side,.ag-scene,#wc-livebar,.skip,.ag-on,footer.foot,.night{display:none!important}body{padding:0!important;margin:0!important;overflow:hidden!important}main#main.gm-page{max-width:none!important;width:100vw!important;height:100vh!important;margin:0!important;padding:18px 26px 20px!important;box-sizing:border-box;display:flex!important;flex-direction:column;gap:12px;overflow:hidden}.gm-scene{opacity:.6!important;filter:sepia(.55) saturate(1.15) hue-rotate(22deg) brightness(1.3)}.gm-head{display:none!important}.gm-strip{display:flex!important;align-items:center;gap:14px;margin:0!important;padding:0!important;border:0!important}.gm-tabs{display:flex!important;flex-wrap:nowrap;gap:10px!important;margin:0!important}.gm-tab{background:radial-gradient(120% 90% at 30% 10%,#42463f 0%,#2c2e28 60%,#1f201b 100%)!important;border:1px solid #555a50!important;border-bottom-color:#1c1d19!important;border-radius:12px!important;padding:12px 20px!important;height:auto!important;box-shadow:inset 0 1px 0 rgba(255,255,255,.08),inset 0 -5px 10px rgba(0,0,0,.45),0 4px 10px rgba(0,0,0,.5)!important;gap:10px!important}.gm-tab .gm-tab-n{font:700 12px JetBrains Mono,monospace!important;color:#8a9186!important}.gm-tab .gm-tab-t{font:700 16px Palatino Linotype,Book Antiqua,Georgia,serif!important;letter-spacing:.06em!important;text-transform:uppercase;color:#d8dbd1!important}.gm-tab[aria-selected=true]{background:radial-gradient(130% 110% at 50% 120%,#a8441a 0%,#5a2810 50%,#2c1a12 100%)!important;border-color:#e0642b!important;box-shadow:0 0 16px rgba(224,100,43,.45),inset 0 0 12px rgba(255,120,40,.3)!important}.gm-tab[aria-selected=true] .gm-tab-t,.gm-tab[aria-selected=true] .gm-tab-n{color:#ffe3cc!important}.gm-tab:before,.gm-tab:after{display:none!important}#gm-panels{flex:1;min-height:0;display:flex;flex-direction:column}#gm-panel-casino{flex:1;min-height:0;display:flex!important;flex-direction:column}#cg-root{margin:0!important;flex:1;min-height:0;display:flex;flex-direction:column}#cg-main{flex:1;min-height:0;display:flex;flex-direction:column;gap:10px}#cg-main>.sec-head,#cg-lobby{display:none!important}#cg-strip{display:flex!important;gap:10px;margin:0!important}#cg-strip .cas-chip{background:radial-gradient(120% 90% at 30% 10%,#3d413a 0%,#23251f 100%)!important;border:1px solid #4b5047!important;border-radius:10px!important;padding:10px 16px!important;box-shadow:inset 0 1px 0 rgba(255,255,255,.07)}.cas-panel.cas-duo{flex:1;min-height:0;grid-template-columns:minmax(0,1fr) clamp(320px,21vw,420px)!important;gap:16px!important;margin:0!important;height:auto!important}.cas-stage{min-height:0!important;height:100%!important;border-radius:18px!important;border:1px solid #4b5047!important;box-shadow:inset 0 0 60px rgba(0,0,0,.35),0 12px 30px rgba(0,0,0,.55)!important}.cas-side{height:100%!important;box-sizing:border-box;border-radius:18px!important;border:1px solid #4b5047!important;background:radial-gradient(120% 90% at 30% 10%,#2e3229 0%,#1b1d1a 60%,#121313 100%)!important;padding:22px!important;gap:16px!important;box-shadow:inset 0 1px 0 rgba(255,255,255,.06),0 12px 30px rgba(0,0,0,.55)!important}.cas-input,.cas-side input,.cas-side select{background:#0f100f!important;border:1px solid #4b5047!important;border-radius:10px!important;color:#ecede7!important;font-size:18px!important;padding:12px 14px!important}.cas-side button{border-radius:10px!important}.cas-side .btn-primary{background:linear-gradient(180deg,#f08a50,#c24d1c)!important;color:#1e0a02!important;border:1px solid #e0642b!important;font:800 17px Palatino Linotype,Georgia,serif!important;letter-spacing:.08em;padding:14px!important}.gm-scene{display:none!important}body::before,body::after,html[data-agent-look][data-agent-look][data-agent-look] body::before,html:root:root:root body::before{display:none!important;background:none!important;content:none!important}';d.appendChild(s)})();`

// 7.9.129: tắt mọi âm thanh (web + app), chỉ chừa giọng nói (file data:audio của app), tiếng khi bật TAB (__vnutSndAllow)
// và toàn bộ âm thanh mini game (khung /games giữ nguyên tiếng)
const muteEarlyJS = `(function(){if(window.__vnutMute)return;try{if(window.top!==window&&(/^\/games/.test(location.pathname)||location.href==='about:srcdoc')){var AC=window.AudioContext||window.webkitAudioContext,L=window.__vnutACs=[],GQ=false,TM=0;function gg(c){if(!c.__qg){var g=c.createGain();g.gain.value=GQ?0:1;oc.call(g,c.destination);c.__qg=g}return c.__qg}var AN=window.AudioNode&&AudioNode.prototype,oc=AN&&AN.connect,od=AN&&AN.disconnect;function isD(d){return d&&window.AudioDestinationNode&&d instanceof AudioDestinationNode}if(AC){var W=function(){var c=new (Function.prototype.bind.apply(AC,[null].concat([].slice.call(arguments))))();L.push(c);return c};W.prototype=AC.prototype;window.AudioContext=W;if(window.webkitAudioContext)window.webkitAudioContext=W}if(AN){AN.connect=function(d){try{if(isD(d)&&this!==d.context.__qg){var a=[].slice.call(arguments);a[0]=gg(d.context);oc.apply(this,a);return d}}catch(e){}return oc.apply(this,arguments)};AN.disconnect=function(d){try{if(isD(d)&&this!==d.context.__qg){var a=[].slice.call(arguments);a[0]=gg(d.context);return od.apply(this,a)}}catch(e){}return od.apply(this,arguments)}}function ramp(v,s){L.forEach(function(c){try{var g=gg(c),t=c.currentTime;g.gain.cancelScheduledValues(t);g.gain.setValueAtTime(g.gain.value,t);if(s)g.gain.linearRampToValueAtTime(v,t+s);else g.gain.setValueAtTime(v,t)}catch(e){}})}function med(q){try{[].forEach.call(document.querySelectorAll('audio,video'),function(m){try{if(q){if(!m.paused){m.__vq=true;m.pause()}}else if(m.__vq){m.__vq=false;m.play()}}catch(e){}})}catch(e){}}window.__vnutGamesQuiet=function(q){q=!!q;if(q===GQ)return;GQ=q;clearTimeout(TM);if(q){ramp(0,.06);med(true);TM=setTimeout(function(){L.forEach(function(c){try{c.suspend()}catch(e){}})},100)}else{ramp(0,0);L.forEach(function(c){try{c.resume()}catch(e){}});TM=setTimeout(function(){if(GQ)return;ramp(1,.25);med(false)},450)}};return}}catch(e){}window.__vnutMute=1;var gates=[],until=0;function now(){return Date.now()}var AN=window.AudioNode&&AudioNode.prototype,oc=AN&&AN.connect,od=AN&&AN.disconnect;function gate(c){if(c.__vg)return c.__vg;var g=c.createGain();g.gain.value=sOpen()?1:0;oc.call(g,c.destination);c.__vg=g;gates.push(g);return g}function isDest(d){return d&&window.AudioDestinationNode&&d instanceof AudioDestinationNode}if(AN){AN.connect=function(d){try{if(isDest(d)&&this!==d.context.__vg){var a=[].slice.call(arguments);a[0]=gate(d.context);oc.apply(this,a);return d}}catch(e){}return oc.apply(this,arguments)};AN.disconnect=function(d){try{if(isDest(d)&&this!==d.context.__vg){var a=[].slice.call(arguments);a[0]=gate(d.context);return od.apply(this,a)}}catch(e){}return od.apply(this,arguments)}}function setG(v){gates.forEach(function(g){try{g.gain.cancelScheduledValues(0);g.gain.value=v}catch(e){}})}function held(){try{return !!(window.top.__vnutSndHeld)}catch(e){return false}}function sOpen(){return now()<until||held()}window.__vnutSndHold=function(on){window.__vnutSndHeld=!!on;setG(on||now()<until?1:0)};if(window.top!==window){var lh=false;setInterval(function(){var h=held();if(h!==lh){lh=h;setG(h||now()<until?1:0)}},400)}window.__vnutSndAllow=function(ms){ms=ms||700;until=now()+ms;setG(1);setTimeout(function(){if(!sOpen())setG(0)},ms+60)};var P=window.HTMLMediaElement&&HTMLMediaElement.prototype,pl=P&&P.play;if(P)P.play=function(){try{var s=String(this.currentSrc||this.src||'');if(s.indexOf('data:audio/')!==0){if(!sOpen())this.muted=true;else if(this.__vm!==0)this.muted=false}}catch(e){}return pl.apply(this,arguments)}})();`

const earlyJS = muteEarlyJS + rafGateJS + studioEarlyJS + gamesEarlyJS + `(function h(){if(window.top!==window)return;var d=document.documentElement;if(!d){return setTimeout(h,0)}if(location.hostname==='your-server.example.com'&&!document.getElementById('vnut-early')){var s=document.createElement('style');s.id='vnut-early';s.textContent='html{background:#121313!important}html:not(.vnut-info) body>*:not(#vnut):not(#vnut-tabbar):not(#vnut-tablock):not(#vnut-skin):not(#vnut-games):not(#vnut-combat):not(#vnut-tbpop):not(#vnut-mut):not(#vnut-mutpop):not(#vnut-inf):not(#vnut-ipop):not(#vnut-itoast):not(#vnut-srv):not(#vnut-kho):not(#vnut-off):not(#vnut-offpop){display:none!important}html:not(.vnut-tab) #vnut{visibility:hidden!important}html:not(.vnut-ready)::after{content:"'+((function(){try{var s=localStorage.getItem('vnut_lang_set')||window.__VNUT_LANG_SET__||'auto';return (s==='auto'?window.__VNUT_LANG_AUTO__:s)==='en'}catch(e){return false}})()?'VIETNAM ULTRA  ·  LOADING…':'VNUT AUTO NUÔI  ·  ĐANG TẢI…')+'";position:fixed;inset:0;z-index:2147483647;display:grid;place-items:center;background:#05080a;color:#8eecf5;font:700 15px/1 Segoe UI,Arial,sans-serif;letter-spacing:.3em;pointer-events:none}html:not(.vnut-ready) body{background:#05080a!important}';d.appendChild(s);var t0=Date.now(),rd=function(){if(document.getElementById('vnut-tabbar')&&document.getElementById('vnut')||Date.now()-t0>30000){setTimeout(function(){d.classList.add('vnut-ready')},Date.now()-t0>30000?0:350);return}setTimeout(rd,100)};rd();d.setAttribute('translate','no');d.classList.add('notranslate');var m=document.createElement('meta');m.name='google';m.content='notranslate';(document.head||d).appendChild(m)}})();`

func wrapDOMReady(js string) string {
	return "(function(){var run=function(){try{" + js + "\n}catch(e){console.error('VNUT',e)}};" +
		"if(document.readyState==='loading')document.addEventListener('DOMContentLoaded',run);else run();})();"
}

func inject(t target) error {
	ws, err := wsDial(t.WS)
	if err != nil {
		return err
	}
	defer ws.Close()
	s := &session{ws: ws, pending: map[int]chan json.RawMessage{}, target: t}
	readErr := make(chan error, 1)
	go func() {
		for {
			data, err := ws.ReadText()
			if err != nil {
				readErr <- err
				return
			}
			var m struct {
				ID     int             `json:"id"`
				Method string          `json:"method"`
				Params json.RawMessage `json:"params"`
			}
			if json.Unmarshal(data, &m) != nil {
				continue
			}
			if m.ID != 0 {
				s.pmu.Lock()
				ch := s.pending[m.ID]
				delete(s.pending, m.ID)
				s.pmu.Unlock()
				if ch != nil {
					ch <- data
				}
				continue
			}
			switch m.Method {
			case "Runtime.bindingCalled":
				var p struct {
					Name    string `json:"name"`
					Payload string `json:"payload"`
				}
				if json.Unmarshal(m.Params, &p) == nil && p.Name == "vnutHost" {
					go s.handle(p.Payload)
				}
			case "Page.frameNavigated":
				var p struct {
					Frame struct {
						ParentID string `json:"parentId"`
						URL      string `json:"url"`
					} `json:"frame"`
				}
				if json.Unmarshal(m.Params, &p) == nil && p.Frame.ParentID == "" {
					s.target.URL = p.Frame.URL
					if strings.Contains(p.Frame.URL, "your-server.example.com") {
						curSessMu.Lock()
						curSess = s
						curSessMu.Unlock()
					}
				}
			}
		}
	}()

	flags := flagJS()
	src := "if(window.top===window){" + flags + earlyJS + wrapDOMReady(toolJS) + "\n}" // 6/12: không chạy app trong khung trang con (iframe các tab quản trị trong bảng MÁY CHỦ)
	steps := []struct {
		m string
		p any
	}{
		{"Page.enable", nil},
		{"Runtime.enable", nil},
		{"Runtime.addBinding", map[string]any{"name": "vnutHost"}},
		{"Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": src}},
	}
	for _, st := range steps {
		if _, err := s.send(st.m, st.p); err != nil {
			logf("%s: %v", st.m, err)
		}
	}
	if strings.Contains(t.URL, "your-server.example.com") {
		curSessMu.Lock()
		curSess = s
		curSessMu.Unlock()
	}
	// Trang đã tải trước khi gắn: chạy tool ngay (tool tự bỏ qua nếu tiện ích đã chạy).
	_, _ = s.send("Runtime.evaluate", map[string]any{"expression": flags + earlyJS + wrapDOMReady(toolJS)})
	logf("injected into %s", t.URL)
	// Tool đã chạy trước khi có window.vnutHost (tiện ích chạy sớm) → tải lại trang một lần cho đủ chức năng app.
	if strings.Contains(t.URL, "your-server.example.com") {
		if r, err := s.send("Runtime.evaluate", map[string]any{"returnByValue": true,
			"expression": "(function(){var v=document.getElementById('vnut');return !!(v&&v.classList.contains('app')&&!v.classList.contains('host'))})()"}); err == nil {
			var v struct {
				Result struct {
					Value bool `json:"value"`
				} `json:"result"`
			}
			if json.Unmarshal(r, &v) == nil && v.Result.Value {
				logf("tool chạy trước khi có vnutHost → tải lại trang")
				_, _ = s.send("Page.reload", nil)
			}
		}
	}
	if r, err := s.send("Browser.getWindowForTarget", map[string]any{"targetId": t.ID}); err == nil {
		var w struct {
			WindowID int `json:"windowId"`
		}
		_ = json.Unmarshal(r, &w)
		s.winID = w.WindowID
	}
	err = <-readErr
	curSessMu.Lock()
	if curSess == s {
		curSess = nil
	}
	curSessMu.Unlock()
	return err
}

/* ---------- Lệnh từ tool (window.vnutHost) ---------- */

type hostMsg struct {
	Cmd    string   `json:"cmd"`
	Msg    string   `json:"msg"`
	Sid    string   `json:"sid"`
	Name   string   `json:"name"`
	Avatar string   `json:"avatar"`
	Key    string   `json:"key"`
	Tap    int      `json:"tap"`
	Ms     int      `json:"ms"`
	X      float64  `json:"x"`
	Y      float64  `json:"y"`
	Dx     float64  `json:"dx"`
	Dy     float64  `json:"dy"`
	DPR    float64  `json:"dpr"`
	IH     float64  `json:"ih"`
	IW     float64  `json:"iw"`
	OH     float64  `json:"oh"`
	OW     float64  `json:"ow"`
	MT     *float64 `json:"mt"`
	Yaw    *float64 `json:"yaw"` // 10/12: hướng mặt khủng long trên bản đồ (radian)
	YawAge float64  `json:"ya"`  // tuổi dữ liệu hướng (ms)
	PosAge float64  `json:"pa"`  // tuổi dữ liệu vị trí (ms)
	ML     *float64 `json:"ml"`
	// overlay
	On    bool    `json:"on"`
	Start float64 `json:"start"`
	Line  string  `json:"line"`
	Sub   string  `json:"sub"`
	Kind  string  `json:"kind"`
	Lock  float64 `json:"lock"`
	// popup
	Title string  `json:"title"`
	HL    string  `json:"hl"`
	Note  string  `json:"note"`
	Why   string  `json:"why"`
	Fix   string  `json:"fix"`
	Next  string  `json:"next"`
	Sym   string  `json:"sym"`
	Sec   float64 `json:"sec"`
	Hold  float64 `json:"hold"`
	// dino
	URL    string  `json:"url"`
	DKey   string  `json:"dkey"`
	PNG    string  `json:"png"`
	Frames int     `json:"frames"`
	Dur    float64 `json:"dur"`
	// popup hạ gục
	Kills []kpData `json:"kills"`
}

func (s *session) handle(payload string) {
	var m hostMsg
	if err := json.Unmarshal([]byte(payload), &m); err != nil {
		return
	}
	// 7.7.1: đang ở server khác Viet Nam Ultra → không làm gì trong game (popup, phím, chọn khủng long...)
	if srvLocked() {
		switch m.Cmd {
		case "overlay", "popup", "popup_hold", "kill", "ovdino", "spawn_rec", "spawn_play", "game_tab":
			return
		case "key_hold":
			s.eval("window.__vnutKey&&window.__vnutKey(false," + jsStr("App chỉ hoạt động trong server Viet Nam Ultra") + ")")
			return
		}
	}
	switch m.Cmd {
	case "srv_hello":
		srvNotify()
	case "srv_live":
		srvLiveAt.Store(time.Now().UnixNano())
	case "metrics":
		onMetrics(s, m)
	case "min":
		appMinimize()
	case "close":
		if s.wv {
			appQuit()
			return
		}
		logf("close requested")
		agUserQuit()
		saveWindowPos()
		restoreTaskbar()
		trayHide()
		closeBrowser(debugPort)
	case "dragstart":
		dragStart()
	case "move":
		dragMove(m.Dx, m.Dy, m.DPR)
	case "flash":
		flashWindow()
	case "cbt": // z129: Trạm trả lời có đang giao tranh không → báo trang kho (Msg = "giây|lời báo")
		pp := strings.SplitN(m.Msg, "|", 2)
		n, _ := strconv.Atoi(strings.TrimSpace(pp[0]))
		t := ""
		if len(pp) == 2 {
			t = pp[1]
		}
		js := "window.__vkCbt&&window.__vkCbt(" + strconv.Itoa(n) + "," + jsStr(t) + ")"
		onUI(func() { skExec(js) })
	case "probeout": // z230: kết quả dò lệnh đặt đời (chỉ tài khoản chủ) → ghi ra tệp cạnh app để xem lại
		if exe, err := os.Executable(); err == nil {
			_ = os.WriteFile(filepath.Join(filepath.Dir(exe), "VNUT-do-doi.txt"), []byte(time.Now().Format("2006-01-02 15:04:05")+"\n"+m.Msg+"\n"), 0o644)
		}
	case "rbpend": // z236: danh sách con F3 Trạm đang nhớ đột biến → báo trang kho gắn nhãn
		js := "window.__vkRb&&window.__vkRb(" + jsStr(m.Msg) + ")"
		onUI(func() { skExec(js) })
	case "mg": // z228: Trạm trả lời việc nhập kho vào con đang chơi → báo trang kho (Msg = "ask|json" hoặc "do|json")
		pp := strings.SplitN(m.Msg, "|", 2)
		if len(pp) == 2 {
			js := "window.__vkMg&&window.__vkMg(" + jsStr(pp[0]) + "," + jsStr(pp[1]) + ")"
			onUI(func() { skExec(js) })
		}
	case "jslog":
		logf("tool: %s", m.Msg)
	case "nhe": // z212: chế độ máy yếu bật / tắt (trang tự nhận hoặc người chơi gạt công tắc)
		nheSet(m.On, m.Msg)
	case "overlay":
		overlayUpdate(m)
	case "popup":
		popupShow(m)
	case "ask88": // z220: hỏi dùng THẺ LỚN 88% (vừa spawn con non)
		ask88Show(m.Msg)
	case "snd": // 7.9.186: nút GIỌNG NÓI của app bật / tắt luôn tiếng pop-up
		sndOff.Store(m.Msg == "off")
	case "popup_hold":
		popupHold(m.Hold, m.Why)
	case "srvkey": // 7.9.118: máy có khoá chủ → bật phím F4 mở bảng MÁY CHỦ
		srvKeyOn.Store(m.Msg == "1")
	case "kill":
		killAdd(m.Kills)
	case "mmimg": // 10/12: bản đồ tròn
		go mmSetImage(m.PNG, m.IW, m.OW)
	case "skinwin": // 10/12 (z31): khung Skin Studio IslePilot đè lên mục Ngoại hình
		skinWinSet(m.Msg)
	case "skres": // z162: Trạm trả lời áp skin (mục Ngoại hình)
		skIpApplyRes(m.Msg)
	case "skpal": // z158: SKIN BANG — bộ màu bang tô lên khủng long 3D của IslePilot (ô 3D trong mục Skin bang)
		skPalSet(m.Msg)
	case "garcap": // số slot gara của người chơi → trang kho hiện số con / số slot
		skGarCapSet(m.Msg)
	case "ippark": // z63: CẤT KHO đi thẳng IslePilot
		ipParkStart()
	case "ipgarref": // 7.9.249: kho vừa đổi ở chỗ khác (nhận quà khủng long, mua khủng long trong Cửa hàng…) → trang kho nhúng làm mới ngay
		onUI(skGarRefresh)
	case "iprelogin": // z63: hồ sơ → ĐỔI TÀI KHOẢN Kho & Ngoại hình
		onUI(skRelogin)
	case "iplogin": // z63: hồ sơ → ĐĂNG NHẬP Kho & Ngoại hình
		onUI(skIPLoginNow)
	case "stats": // 10/12 (z14): chỉ số khủng long cho bảng trong game (phương án A)
		hsSet(m.Msg)
	case "relay": // 10/12: vé vào trạm chuyển tiếp sát thương trên VPS
		hrSetTicket(m.Msg)
	case "hits": // 10/12: pop-up sát thương
		hpAdd(m.Msg)
	case "mmpos":
		mmSetPos(m.On, m.X, m.Y, m.Yaw, m.PosAge, m.YawAge)
	case "mmcal": // 11/12 (v11): hệ số đổi toạ độ game → px bản đồ (cho vị trí thời gian thực)
		mmSetCal(m.Msg)
	case "mmready": // 7.9.257: trang đã vẽ xong bản đồ to (phím M) → hiện app
		mmReady()
	case "mmrgn": // 7.9.257: bản đồ to (phím M) — các ô cửa sổ app được hiện, ngoài đó là game
		mmRegion(m.Msg)
	case "lang": // 20/12: người chơi đổi ngôn ngữ trong CÀI ĐẶT (auto | vi | en) — trang tự tải lại
		langCmd(m.Msg)
	case "drpc": // z331: loài + % cho trạng thái trên Discord
		drpcSet(m.Msg)
	case "drpc_on": // z331: người chơi bật / tắt hiện trạng thái trên Discord
		drpcEnable(m.Msg != "0")
	case "mmfix": // z316: bản đồ tròn đứng yên (1) / xoay theo hướng nhìn (0)
		mmFixed.Store(m.Msg == "1")
		logf("bản đồ tròn: chế độ %s", map[bool]string{true: "đứng yên", false: "xoay"}[m.Msg == "1"])
	case "mmcfg": // 7.9.257: người chơi chỉnh vị trí / cỡ / phóng to bản đồ tròn (khung chỉnh trong bản đồ to, phím M)
		mmCfgSet(m.Msg)
	case "ovdino":
		dinoSet(m.DKey, m.PNG, m.Frames, m.Dur)
	case "key_hold":
		err := gameKeyHold(m.Key, m.Tap, m.Ms)
		restoreAfterKeys()
		why := ""
		if err != nil {
			why = err.Error()
		}
		s.eval(fmt.Sprintf("window.__vnutKey&&window.__vnutKey(%v,%s)", err == nil, jsStr(why)))
	case "acct_list":
		s.acctList("")
	case "acct_save":
		s.acctSave(m.Sid, m.Name, m.Avatar)
	case "acct_remove":
		acctRemove(m.Sid)
		s.acctList("")
	case "acct_switch":
		s.acctSwitch(m.Sid)
	case "acct_new":
		s.acctNew()
	case "bhpop": // z37: popup hồi sức săn mồi (ảnh trang vẽ sẵn)
		go bhShow(m.Msg)
	case "steam_tram": // z34: đăng nhập Steam qua Trạm trong cửa sổ riêng
		go loginTramPopup(m.Msg)
	case "steam_tram_again": // z77: bảng chờ đăng nhập → mở lại trình duyệt
		go loginTramAgain()
	case "steam_tram_app": // z77: bảng chờ đăng nhập → đăng nhập trong cửa sổ app
		go loginTramApp()
	case "ipget": // z29: tải ô ảnh bản đồ IslePilot cho trang (key = mã yêu cầu, msg = đường dẫn)
		go ipGet(m.Key, m.Msg)
	case "vps": // 11/12 (z61): làm đầy thẳng trên VPS (key = mã yêu cầu, msg = loại)
		go vpsCmd(m.Key, m.Msg)
	case "acct_me": // 11/12: tài khoản web đang đăng nhập → khung IslePilot đi theo
		appMeSet(m.Sid, m.Name, m.Avatar)
	case "steam_login":
		go loginPopup()
	case "isl_fetch": // 7.9.170: giờ thật trong game (app của chủ)
		islFetch(s)
	case "syn_login":
		synLogin() // hồ sơ WebView2 riêng; đóng khi trang báo đọc được giờ (syn_close)
	case "syn_close":
		onUI(func() {
			if lgWnd != 0 && lgURL == synLoginURL {
				loginClose(false)
			}
		})
	case "open_slot":
		openSlot()
	case "update_hello":
		updateResend()
	case "update_now":
		updateNow()
	case "update_skip":
		updateSkip()
	case "frz": // z202: con đang chơi có lệnh dừng tăng trưởng không (khung tự nuôi dòng 2)
		if m.On {
			ovFrozen.Store(1)
		} else {
			ovFrozen.Store(0)
		}
	case "bgm": // z196: nhạc nền mục BANG HỘI (on = đang mở mục Bang hội và app đang hiện)
		v, _ := strconv.Atoi(strings.TrimSpace(m.Msg))
		bgmSet(m.On, v)
	case "vbar": // 9/12: nút đầu mục TỰ ĐỘNG NUÔI → thanh dưới bảng TAB của game
		go vbarSet(m.On, m.Msg)
	case "tab":
		if tabIsOn() {
			logf("app: trang xin đóng app (%s)", m.Msg) // 14/12: ghi lại ai đóng app (chẩn đoán tự ẩn)
			go tabCloseBoth() // 9/12: app ẩn (VÀO GAME, CẤT KHO / LẤY RA / HẠ SÁT, ESC…) → đóng luôn bảng TAB của game
		}
	case "aionly_off": // 7/12: nút ✕ / ESC ở khung chat riêng
		aiOnlyOff()
	case "xsonly_off": // z111: nút × / ESC / F3 ở bảng xổ số
		go xsOnlyOff()
	case "xsonly_ready":
		select {
		case xsReady <- struct{}{}:
		default:
		}
	case "xspop": // z111: kết quả xổ số vừa quay (trang đã xem mình có trúng không)
		xsPopShow(m.Msg)
	case "ai_rex": // 7/12: T-Rex đánh xong đã hồi máu
		aiLblRex(m.Msg)
	case "ai_freeze": // 7/12: đã tự khoá tăng trưởng ở 88% (Gói Cao Cấp)
		aiLblFreeze(m.Msg)
	case "ai_refund": // 7/12: kết quả hoàn khủng long khi chết (Gói Cao Cấp)
		aiLblRefund(m.Msg)
	case "gpuprobe": // z79: trang báo app đang vẽ bằng card đồ hoạ hay bằng CPU
		gpuProbeResult(m.Msg)
	case "selfshot": // z71: bộ tự test nhờ chụp màn hình
		go selfShot(m.Msg)
	case "selftab": // z71: bộ tự test: bấm TAB liên tục rồi xem app + bảng game có khớp không
		selfTab(m.Msg)
	case "ai_win": // 7/12: thắng combat → Trạm đã hồi +20% máu, thể lực
		aiLblWin()
	case "life_dead": // 7/12: Trạm (console máy chủ) báo khủng long của mình vừa chết → ẩn hết khung trên màn hình game
		if v, err := strconv.ParseInt(strings.TrimSpace(m.Msg), 10, 64); err == nil && v > 0 {
			lifeEv.Lock()
			if v > lifeEv.death {
				lifeEv.death = v
			}
			lifeEv.Unlock()
			pPostMessageW.Call(hostWnd, wmWake, 0, 0)
		}
	case "ai_hp": // 7/12: % máu con đang chơi (cho câu nhắc sau trận đánh)
		if v, err := strconv.ParseFloat(strings.TrimSpace(m.Msg), 64); err == nil {
			aiHP.Store(int64(v))
			aiHPAt.Store(time.Now().UnixMilli())
		}
	case "gv": // 8/12: giọng AI trong các trò chơi
		gvSay(m.Msg)
	case "voice": // 8/12: voice chat theo khoảng cách (XG Voice)
		vcCmd(s, m.Msg, m.Name)
	case "ai_say": // 7/12: thông báo của các chức năng tự động → cô trợ lý nói (1 lần)
		aiLblSay(m.Msg)
	case "mutinfo": // 9/12: danh sách đột biến của loài đang chơi (tiếng Việt) cho khung chú thích ở tab MUTATIONS của game
		miSet(m.Msg)
	case "ai_speak": // 9/12: đọc ngay đúng câu này (vd bảng LẤY SAI LOÀI đang hiện trong app), không đợi bong bóng
		go voiceSayExact(m.Msg)
	case "ai_voice": // 9/12: trang trả giọng đọc đúng câu (Trạm / EverAI) cho câu m.Key
		go voiceTTSDone(m.Key, m.Msg)
	case "ai_mute": // z320: các mục giọng trợ lý người chơi đã tắt (cách nhau dấu phẩy)
		voiceMuteSet(m.Msg)
	case "ai_danger": // 7/12: Trạm báo có khủng long khác trong 500 m
		aiLblDanger()
	case "ai_vol": // 7/12: thanh âm lượng giọng trợ lý (0–100); kéo xong thì đọc thử 1 câu
		if v, err := strconv.Atoi(strings.TrimSpace(m.Msg)); err == nil {
			voiceSetVol(v)
			if m.Key == "test" {
				voiceSay("Cảm ơn bạn đã chơi ở Viet Nam Ultra!")
			}
		}
	case "ai_asks": // 7/12: câu hỏi thăm theo tình trạng khủng long đang chơi
		aiLblSetCtx(m.Msg)
	case "aionly_ready":
		select {
		case aiReady <- struct{}{}:
		default:
		}
	case "spawn_rec":
		if err := spawnRecStart(m.Key); err != nil {
			s.eval(fmt.Sprintf("window.__vnutSpawnRec&&window.__vnutSpawnRec(-1,%s,%s)", jsStr(err.Error()), jsStr(m.Key)))
		}
	case "spawn_play":
		err := spawnPlay(m.Key)
		why := ""
		if err != nil {
			why = err.Error()
			logf("spawn: %v", err)
		}
		s.eval(fmt.Sprintf("window.__vnutSpawnPlay&&window.__vnutSpawnPlay(%v,%s)", err == nil, jsStr(why)))
	case "spawn_arm":
		spawnArmSet(m.On, m.Key)
	case "spawn_info":
		b, _ := json.Marshal(spawnList())
		s.eval("window.__vnutSpawnInfo&&window.__vnutSpawnInfo(" + string(b) + ")")
	case "autogame":
		go agSet(m.On)
	case "game_tab":
		err := gameOpenTab()
		why := ""
		if err != nil {
			why = err.Error()
		}
		s.eval(fmt.Sprintf("window.__vnutGameTab&&window.__vnutGameTab(%v,%s)", err == nil, jsStr(why)))
	case "open_url":
		// chỉ mở trang your-server.example.com trong trình duyệt mặc định của người dùng
		if strings.HasPrefix(m.URL, "https://your-server.example.com/") || m.URL == "https://your-server.example.com" || strings.HasPrefix(m.URL, "https://discord.gg/") || strings.HasPrefix(m.URL, "https://synstack.gg/owner-hub/") || strings.HasPrefix(m.URL, "https://www.paypal.com/") { // 5/12: + link mời vào server Discord · 6/12: + trang thanh toán PayPal
			go shellOpen(m.URL)
			tabToggle(false)
		}
	case "open_dl":
		// 7.9.123: tải bản sao lưu máy chủ — chỉ mở link https của panel xgamingserver.com
		if u, err := url.Parse(m.URL); err == nil && u.Scheme == "https" && (u.Hostname() == "xgamingserver.com" || strings.HasSuffix(u.Hostname(), ".xgamingserver.com")) {
			go shellOpen(m.URL)
		}
	case "discord":
		// thông báo Discord: chưa bật (để sau)
	}
}

/* ---------- WebSocket client tối giản (RFC 6455, chỉ ws:// cục bộ) ---------- */

type wsConn struct {
	conn net.Conn
	br   *bufio.Reader
}

func wsDial(raw string) (*wsConn, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	c, err := net.DialTimeout("tcp", u.Host, 3*time.Second)
	if err != nil {
		return nil, err
	}
	kb := make([]byte, 16)
	_, _ = rand.Read(kb)
	key := base64.StdEncoding.EncodeToString(kb)
	req := "GET " + u.RequestURI() + " HTTP/1.1\r\nHost: " + u.Host +
		"\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: " + key +
		"\r\nSec-WebSocket-Version: 13\r\n\r\n"
	if _, err := c.Write([]byte(req)); err != nil {
		c.Close()
		return nil, err
	}
	br := bufio.NewReaderSize(c, 1<<16)
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	status, err := br.ReadString('\n')
	if err != nil || !strings.Contains(status, "101") {
		c.Close()
		return nil, fmt.Errorf("websocket handshake: %q %v", status, err)
	}
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			c.Close()
			return nil, err
		}
		if line == "\r\n" {
			break
		}
	}
	c.SetReadDeadline(time.Time{})
	return &wsConn{conn: c, br: br}, nil
}

func (w *wsConn) Close() { w.conn.Close() }

func (w *wsConn) WriteText(p []byte) error {
	hdr := []byte{0x81}
	n := len(p)
	switch {
	case n < 126:
		hdr = append(hdr, byte(0x80|n))
	case n < 65536:
		hdr = append(hdr, 0x80|126, byte(n>>8), byte(n))
	default:
		hdr = append(hdr, 0x80|127)
		var b [8]byte
		binary.BigEndian.PutUint64(b[:], uint64(n))
		hdr = append(hdr, b[:]...)
	}
	mask := make([]byte, 4)
	_, _ = rand.Read(mask)
	hdr = append(hdr, mask...)
	body := make([]byte, n)
	for i := range p {
		body[i] = p[i] ^ mask[i%4]
	}
	_, err := w.conn.Write(append(hdr, body...))
	return err
}

func (w *wsConn) ReadText() ([]byte, error) {
	var msg []byte
	for {
		h := make([]byte, 2)
		if _, err := io.ReadFull(w.br, h); err != nil {
			return nil, err
		}
		fin, op := h[0]&0x80 != 0, h[0]&0x0f
		masked := h[1]&0x80 != 0
		n := uint64(h[1] & 0x7f)
		if n == 126 {
			b := make([]byte, 2)
			if _, err := io.ReadFull(w.br, b); err != nil {
				return nil, err
			}
			n = uint64(binary.BigEndian.Uint16(b))
		} else if n == 127 {
			b := make([]byte, 8)
			if _, err := io.ReadFull(w.br, b); err != nil {
				return nil, err
			}
			n = binary.BigEndian.Uint64(b)
		}
		var mk []byte
		if masked {
			mk = make([]byte, 4)
			if _, err := io.ReadFull(w.br, mk); err != nil {
				return nil, err
			}
		}
		p := make([]byte, n)
		if _, err := io.ReadFull(w.br, p); err != nil {
			return nil, err
		}
		if masked {
			for i := range p {
				p[i] ^= mk[i%4]
			}
		}
		if op == 0x8 {
			return nil, io.EOF
		}
		if op == 0x9 || op == 0xA {
			continue
		}
		msg = append(msg, p...)
		if fin {
			return msg, nil
		}
	}
}
