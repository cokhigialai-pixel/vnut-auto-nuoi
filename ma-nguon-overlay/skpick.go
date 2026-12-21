package main

// 14/12 (8.1): BẢNG CHỌN MÀU NGAY TRONG TRANG cho mục NGOẠI HÌNH / KHO (trang IslePilot trong khung WebView2 riêng).
// Ô màu gốc (<input type=color>) mở hộp chọn màu của Windows = một cửa sổ hệ điều hành riêng. Khung của app nằm trên game
// (luôn trên cùng, không lấy tiêu điểm) → hộp đó bị game che / làm app tự ẩn → người chơi bấm ô màu mà không thấy gì.
// Ở đây chặn hộp của Windows, hiện bảng chọn màu vẽ bằng HTML ngay trên trang: ô sáng-đậm, thanh sắc độ, ô mã #RRGGBB,
// màu vừa dùng + bảng màu sẵn. Kéo chuột thì màu đổi ngay trên khủng long (gửi tối đa ~12 lần/giây cho máy yếu), thả chuột thì chốt.
const skPickJS = `(function(){try{if(window.top!==window||window.__vkPick||location.hostname.indexOf('islepilot.eu')<0)return;window.__vkPick=1;
var D=document,P=null,T=null,T0='',H=0,S=0,V=0,last=0,tm=0,RK='vk_recent_cols';
var SET=Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,'value').set;
function hex2(n){n=Math.max(0,Math.min(255,Math.round(n)));return(n<16?'0':'')+n.toString(16)}
function rgb2hex(r,g,b){return'#'+hex2(r)+hex2(g)+hex2(b)}
function hsv2hex(h,s,v){var c=v*s,x=c*(1-Math.abs((h/60)%2-1)),m=v-c,r=0,g=0,b=0;if(h<60){r=c;g=x}else if(h<120){r=x;g=c}else if(h<180){g=c;b=x}else if(h<240){g=x;b=c}else if(h<300){r=x;b=c}else{r=c;b=x}return rgb2hex((r+m)*255,(g+m)*255,(b+m)*255)}
function hex2hsv(hx){var m=/^#?([0-9a-f]{6})$/i.exec(hx||'');if(!m)return[0,0,0];var n=parseInt(m[1],16),r=(n>>16&255)/255,g=(n>>8&255)/255,b=(n&255)/255,mx=Math.max(r,g,b),mn=Math.min(r,g,b),d=mx-mn,h=0;if(d){if(mx===r)h=60*(((g-b)/d)%6);else if(mx===g)h=60*((b-r)/d+2);else h=60*((r-g)/d+4)}if(h<0)h+=360;return[h,mx?d/mx:0,mx]}
function recent(){try{return JSON.parse(localStorage.getItem(RK)||'[]').filter(function(x){return/^#[0-9a-f]{6}$/i.test(x)}).slice(0,8)}catch(e){return[]}}
function remember(c){try{var L=recent().filter(function(x){return x.toLowerCase()!==c.toLowerCase()});L.unshift(c);localStorage.setItem(RK,JSON.stringify(L.slice(0,8)))}catch(e){}}
function put(c,fin){if(!T)return;var now=Date.now();if(!fin&&now-last<80){clearTimeout(tm);tm=setTimeout(function(){put(c,false)},85);return}last=now;clearTimeout(tm);
 if(T.value.toLowerCase()!==c.toLowerCase()){SET.call(T,c);T.dispatchEvent(new Event('input',{bubbles:true}))}if(fin)T.dispatchEvent(new Event('change',{bubbles:true}))}
var PRE=['#000000','#3a3a3a','#7a7a7a','#ffffff','#5b3a1e','#8b5a2b','#c19a6b','#e8d5b0','#2f4f2f','#556b2f','#8fbc5a','#c8e07a','#7a1f1f','#c0392b','#e67e22','#f1c40f','#1f3a5f','#2e86c1','#5dade2','#76d7ea','#4a235a','#8e44ad','#d98ccf','#f5b7d0'];
function css(){if(D.getElementById('vk-pick-css'))return;var s=D.createElement('style');s.id='vk-pick-css';s.textContent=
'#vk-pick{position:fixed;z-index:2147483646;width:248px;background:#070b0d;border:1px solid #2fb9c9;box-shadow:0 8px 28px rgba(0,0,0,.7);padding:10px;font:12px/1.3 system-ui,Segoe UI,sans-serif;color:#d8f3f7;user-select:none;-webkit-user-select:none;contain:layout paint}'+
'#vk-pick .sv{position:relative;height:150px;cursor:crosshair;touch-action:none}#vk-pick .sv .w{position:absolute;inset:0;background:linear-gradient(90deg,#fff,rgba(255,255,255,0))}#vk-pick .sv .k{position:absolute;inset:0;background:linear-gradient(0deg,#000,rgba(0,0,0,0))}'+
'#vk-pick .dot{position:absolute;width:12px;height:12px;margin:-7px 0 0 -7px;border:2px solid #fff;border-radius:50%;box-shadow:0 0 0 1px #000;pointer-events:none}'+
'#vk-pick .hu{position:relative;height:14px;margin-top:9px;cursor:pointer;touch-action:none;background:linear-gradient(90deg,#f00,#ff0 17%,#0f0 33%,#0ff 50%,#00f 67%,#f0f 83%,#f00)}#vk-pick .hu .bar{position:absolute;top:-2px;bottom:-2px;width:4px;margin-left:-2px;background:#fff;box-shadow:0 0 0 1px #000;pointer-events:none}'+
'#vk-pick .row{display:flex;align-items:center;gap:8px;margin-top:9px}#vk-pick .now{width:34px;height:26px;border:1px solid #2fb9c9}#vk-pick input.hx{flex:1;min-width:0;height:26px;box-sizing:border-box;background:#0d171b;border:1px solid #28464e;color:#e8fbff;padding:0 7px;font:13px Consolas,monospace;text-transform:uppercase;outline:none}#vk-pick input.hx:focus{border-color:#2fb9c9}'+
'#vk-pick .ok{height:26px;padding:0 12px;background:#12343a;border:1px solid #2fb9c9;color:#e8fbff;cursor:pointer;font-weight:700}#vk-pick .ok:hover{background:#1b4a52}'+
'#vk-pick .lb{margin-top:9px;color:#7fa9b1;font-size:11px}#vk-pick .sw{display:grid;grid-template-columns:repeat(8,1fr);gap:4px;margin-top:4px}#vk-pick .sw b{height:20px;border:1px solid rgba(255,255,255,.18);cursor:pointer}#vk-pick .sw b:hover{outline:1px solid #2fb9c9}';
(D.head||D.documentElement).appendChild(s)}
function draw(){if(!P)return;var c=hsv2hex(H,S,V);P.querySelector('.sv').style.background=hsv2hex(H,1,1);var d=P.querySelector('.dot');d.style.left=(S*100)+'%';d.style.top=((1-V)*100)+'%';d.style.background=c;P.querySelector('.bar').style.left=(H/360*100)+'%';P.querySelector('.now').style.background=c;var hx=P.querySelector('.hx');if(D.activeElement!==hx)hx.value=c.toUpperCase();return c}
function drag(el,fn){el.addEventListener('pointerdown',function(e){e.preventDefault();try{el.setPointerCapture(e.pointerId)}catch(x){}fn(e);put(draw(),false);function mv(ev){fn(ev);put(draw(),false)}function up(ev){el.removeEventListener('pointermove',mv);el.removeEventListener('pointerup',up);el.removeEventListener('pointercancel',up);put(draw(),true)}el.addEventListener('pointermove',mv);el.addEventListener('pointerup',up);el.addEventListener('pointercancel',up)})}
function sw(L){return L.map(function(c){return'<b data-c="'+c+'" style="background:'+c+'"></b>'}).join('')}
function close(fin){if(!P)return;if(T&&T.value.toLowerCase()!==T0.toLowerCase())remember(T.value);P.remove();P=null;T=null}
function open(inp){close(false);css();T=inp;T0=inp.value||'';var hsv=hex2hsv(inp.value);H=hsv[0];S=hsv[1];V=hsv[2];P=D.createElement('div');P.id='vk-pick';
 var rc=recent();P.innerHTML='<div class="sv"><div class="w"></div><div class="k"></div><div class="dot"></div></div><div class="hu"><div class="bar"></div></div>'+
 '<div class="row"><div class="now"></div><input class="hx" maxlength="7" spellcheck="false"><button class="ok" type="button">XONG</button></div>'+
 (rc.length?'<div class="lb">Vừa dùng</div><div class="sw">'+sw(rc)+'</div>':'')+'<div class="lb">Màu có sẵn</div><div class="sw">'+sw(PRE)+'</div>';
 D.body.appendChild(P);var r=inp.getBoundingClientRect(),w=P.offsetWidth,h=P.offsetHeight,x=r.left,y=r.bottom+6;if(x+w>innerWidth-6)x=innerWidth-w-6;if(y+h>innerHeight-6)y=r.top-h-6;if(y<6)y=Math.max(6,Math.min(innerHeight-h-6,r.top));P.style.left=Math.max(6,x)+'px';P.style.top=y+'px';
 var sv=P.querySelector('.sv'),hu=P.querySelector('.hu');
 drag(sv,function(e){var b=sv.getBoundingClientRect();S=Math.max(0,Math.min(1,(e.clientX-b.left)/b.width));V=1-Math.max(0,Math.min(1,(e.clientY-b.top)/b.height))});
 drag(hu,function(e){var b=hu.getBoundingClientRect();H=Math.max(0,Math.min(359.9,(e.clientX-b.left)/b.width*360))});
 var hx=P.querySelector('.hx');hx.addEventListener('input',function(){var v=hx.value.trim();if(v[0]!=='#')v='#'+v;if(/^#[0-9a-f]{6}$/i.test(v)){var q=hex2hsv(v);H=q[0];S=q[1];V=q[2];draw();put(v.toLowerCase(),true)}});
 hx.addEventListener('keydown',function(e){if(e.key==='Enter'){e.preventDefault();close()}});
 P.querySelector('.ok').addEventListener('click',function(){close()});
 P.addEventListener('click',function(e){var b=e.target.closest&&e.target.closest('b[data-c]');if(!b)return;var c=b.getAttribute('data-c'),q=hex2hsv(c);H=q[0];S=q[1];V=q[2];draw();put(c,true)});
 draw()}
D.addEventListener('click',function(e){var t=e.target;if(P&&P.contains(t))return;var inp=t&&t.closest?(t.matches&&t.matches('input[type=color]')?t:(t.closest('label')&&t.closest('label').querySelector('input[type=color]'))):null;
 if(inp&&!inp.disabled){e.preventDefault();e.stopPropagation();if(T===inp)close();else open(inp);return}if(P)close()},true);
D.addEventListener('keydown',function(e){if(!P)return;if(e.key==='Escape'){e.preventDefault();e.stopPropagation();close()}},true);
window.addEventListener('resize',function(){if(P)close()});
}catch(e){}})();`
