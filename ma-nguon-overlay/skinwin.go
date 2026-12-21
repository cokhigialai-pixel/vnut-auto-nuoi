package main

// 10/12 (z31): MỤC NGOẠI HÌNH = trang "Chỉnh sửa skin" của IslePilot, mở trong một khung WebView2 riêng đặt đè đúng chỗ mục đó
// trong app (trang web cắt bỏ thanh menu trái + thanh trên). Khung riêng = trang chạy ở cấp cao nhất → cookie đăng nhập Steam
// của IslePilot dùng được (nhúng iframe thì trình duyệt chặn cookie). Dùng chung hồ sơ WebView2 của app → đăng nhập 1 lần là nhớ.

import (
	"encoding/json"
	"regexp"
	"fmt"
	"strconv"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

const skURL = "https://islepilot.eu/p/your-islepilot-server/skin"
const skGarPath = "/p/your-islepilot-server/garage"
const skGarURL = "https://islepilot.eu" + skGarPath

// z58: chế độ 2 = trang KHO của IslePilot (mục Kho khủng long của app) — người chơi tự lấy ra / cất kho trên trang IslePilot
var skLastURL string

func skCurPath() string {
	if skMode == 2 {
		return skGarPath
	}
	return skPath
}
func skCurURL() string {
	if skMode == 2 {
		return skGarURL
	}
	return skURL
}

// ẩn menu trái + thanh trên + chân trang của IslePilot, phần chỉnh skin giãn hết khung
const skCSS = `(function(){if(location.hostname.indexOf('islepilot.eu')<0)return;var c='[data-slot=sidebar],[data-slot=sidebar-gap],[data-slot=sidebar-container]{display:none!important}[data-slot=sidebar-inset]>header,[data-slot=sidebar-inset]>footer{display:none!important}[data-slot=sidebar-wrapper]{--sidebar-width:0px!important}' +
':root,.dark,html{--background:#0b1418!important;--foreground:#e6f6f8!important;--card:#0f1c21!important;--card-foreground:#e6f6f8!important;--popover:#0f1c21!important;--popover-foreground:#e6f6f8!important;--primary:#8eecf5!important;--primary-foreground:#04161a!important;--secondary:#13252b!important;--secondary-foreground:#e6f6f8!important;--muted:#13252b!important;--muted-foreground:#8fb3ba!important;--accent:#163039!important;--accent-foreground:#e6f6f8!important;--border:#28464e!important;--input:#28464e!important;--ring:#8eecf5!important;--radius:0px!important}' +
'*{border-radius:0!important;box-shadow:none!important}html,body{overflow:hidden!important;background:#0b1418!important}' +
'[data-slot=card-title],label,h2,h3{text-transform:uppercase!important;letter-spacing:.08em!important;color:#8eecf5!important;font-weight:800!important}button[data-slot=button]{text-transform:uppercase!important;font-weight:800!important}input,select{background:#081014!important}' +
'.v2-nav,.v2-footer,header.v2-nav,footer.v2-footer,body>div.site-v2>*:not(main),body>section{display:none!important}body>div.site-v2{display:block!important}div.site-v2,.v2-main{padding:0!important;margin:0!important;background:#0b1418!important;min-height:0!important;width:100vw!important;max-width:100vw!important}' +
'main,main>div,[data-slot=sidebar-inset]{padding:0!important;margin:0!important;width:100vw!important;max-width:100vw!important;gap:0!important}main>div>*:not(.vnut-g){display:none!important}' +
'.vnut-g{display:grid!important;grid-template-columns:minmax(0,1fr) 330px!important;gap:0!important;height:100vh!important;width:100vw!important;align-items:stretch!important}' +
'.vnut-vc{height:100vh!important;border:0!important;padding:0!important;--card-py:0!important;gap:0!important;background:#0b1418!important}.vnut-vc>*{flex:1!important;min-height:0!important}.vnut-vc>*:last-child:not(:first-child){display:none!important}.vnut-vc select,.vnut-vc [data-slot=select-trigger],.vnut-vc button{display:none!important}' +
'.vnut-rc{height:100vh!important;max-height:none!important;overflow:hidden!important;box-sizing:border-box!important;width:330px!important;background:#0f1c21!important;border-left:2px solid #28464e!important;padding:10px 12px!important;display:flex!important;flex-direction:column!important;gap:10px!important}' +
'.vnut-rc *{min-width:0!important;box-sizing:border-box!important}' +
'.vnut-rc>[data-slot=card]{border:0!important;border-bottom:1px solid #28464e!important;background:#0f1c21!important;--card-py:0!important;--card-gap:.5rem!important;padding:0 0 10px!important;flex:0 0 auto!important}.vnut-rc>[data-slot=card]>*{padding-left:0!important;padding-right:0!important}.vnut-rc>.vnut-presets{display:none!important}' +
'.vnut-rc>.vnut-colors{flex:1 1 auto!important;display:flex!important;flex-direction:column!important;min-height:0!important}.vnut-rc>.vnut-colors>*:last-child{flex:1!important;min-height:0!important}' +
'.vnut-rc>.vnut-apply{border-bottom:0!important}.vnut-rc>.vnut-apply button{height:40px!important}' +
'html:not([data-vkopt="1"]) .vnut-opts{display:none!important}' +
'.vnut-apply button.vk-ipap{display:none!important}#vnut-apmsg{font:700 13px/1.35 "Segoe UI",sans-serif;color:#9fc3c9;text-transform:none;letter-spacing:0}#vnut-apmsg:empty{display:none}#vnut-apmsg.ok{color:#7fe6a4}#vnut-apmsg.bad{color:#ff9d8a}#vnut-apbtn[disabled]{opacity:.6;cursor:wait}' +
'.vnut-rc input,.vnut-rc [data-slot=select-trigger],.vnut-rc select{height:32px!important;min-height:0!important;width:100%!important}' +
'.vnut-cl{grid-template-columns:minmax(0,1fr)!important;grid-auto-rows:1fr!important;height:100%!important;gap:5px!important}.vnut-cl>div{padding:0 8px!important;gap:10px!important;height:auto!important}.vnut-cl>div>button{display:none!important}.vnut-cl>div>*:nth-child(2){flex:1!important}.vnut-cl>div input:not(.absolute){width:92px!important;flex:0 0 92px!important;font-size:12px!important;height:28px!important}.vnut-cl>div label{width:26px!important;height:26px!important}' +
'html[data-vnut=view] body{visibility:hidden!important}html[data-vnut=view] .vnut-vc,html[data-vnut=view] .vnut-vc *{visibility:visible!important}html[data-vnut=view] .vnut-vc,html[data-vnut=view] .vnut-vc *{background-image:none!important}html[data-vnut=view] .vnut-vc *{background-color:transparent!important;box-shadow:none!important}html[data-vnut=view] .vnut-vc,html[data-vnut=view] body,html[data-vnut=view]{background:#142529!important}html[data-vnut=view] .vnut-rc{display:none!important}html[data-vnut=view] .vnut-g{grid-template-columns:1fr!important}'+
/* z266 (15/12 20:31, chủ server): ô 3D Skin bang chỉ được thấy KHỦNG LONG — trước đây lúc trang vừa mở (chưa kịp đánh dấu khung) lộ bảng chọn màu */
'html[data-vnut=view] body *:not(canvas),html[data-vnut=view] body .vnut-vc.vnut-vc,html[data-vnut=view] body .vnut-vc.vnut-vc *:not(canvas){visibility:hidden!important}html[data-vnut=view] body canvas.vnut-cv,html[data-vnut=view] body .vnut-vc canvas{visibility:visible!important}html[data-vnut=view]{background:#142529!important}'+
/* z269: Skin Studio nổi trên game — chỉ còn bảng màu (không 3D), thanh tiêu đề có nút ✕; có gói nâng cao → 2 cột */
''+
'#vnut-acct{display:flex;align-items:center;gap:10px;padding:8px 10px;margin:0 0 8px;border:1px solid rgba(142,236,245,.35);background:#0f1c21;color:#cfe3e6;font:600 12.5px/1.4 "Segoe UI",sans-serif;border-radius:0!important}#vnut-acct b{color:#8eecf5}#vnut-acct span{flex:1;min-width:0}#vnut-acct button{flex:none;height:30px;padding:0 12px;border:1px solid #8eecf5;background:#8eecf5;color:#04161a;font:800 12px "Segoe UI",sans-serif;cursor:pointer;border-radius:0!important}#vnut-acct.vnut-acct-fix{position:fixed;top:8px;right:8px;left:8px;z-index:2147483647}.vnut-vc{position:relative!important}#vnut-accthtml[data-vnut=view] #vnut-acct{display:none!important}.vnut-acct-abs{position:absolute!important;top:10px;left:10px;right:auto;max-width:calc(100% - 20px);z-index:60;margin:0;background:rgba(11,20,24,.88)}html[data-vnut=view] #vnut-acct{display:none!important}';
var T={'Species':'Loài','Gender':'Giới tính','Female':'Cái','Male':'Đực','Mode':'Chế độ','Standard':'Tiêu chuẩn','Variation':'Biến thể','Pattern (0-4)':'Hoạ tiết (0-4)','Theme':'Chủ đề','Colors':'Màu sắc','Body':'Thân','Markings':'Hoa văn','Flank':'Hông','Underbelly':'Bụng dưới','Detail':'Chi tiết','Eyes':'Mắt','Teeth':'Răng','Mouth':'Miệng','Claws':'Móng vuốt','Apply in-game':'Áp dụng trong game','Copy JSON':'Sao chép JSON','Download':'Tải xuống','Import in-game skin code':'Nhập mã skin trong game','Import':'Nhập','Fading zone':'Vùng phai màu','No fade':'Không phai','Sex':'Giới tính','Import in-game code':'Nhập mã skin trong game','Paste a skin code':'Dán mã skin','Glitch':'Glitch'};
try{var mm=localStorage.getItem('vnut3dmode');if(mm)document.documentElement.setAttribute('data-vnut',mm);}catch(e){}
function tr(){try{var w=document.createTreeWalker(document.body,NodeFilter.SHOW_TEXT),n;while(n=w.nextNode()){var t=n.nodeValue.trim(),v=T[t]||(/^Pattern \((\d+-\d+)\)$/.test(t)?t.replace(/^Pattern/,'Hoạ tiết'):'');if(v&&v!==t)n.nodeValue=n.nodeValue.replace(t,v);}[].forEach.call(document.querySelectorAll('input[placeholder]'),function(i){var p=i.placeholder;if(/^Paste/.test(p))i.placeholder='Dán mã skin';});}catch(e){}}
function mark(){try{if(GAR)return;var cv=document.querySelector('canvas');if(cv){var vc=cv.closest('[data-slot=card]');if(vc&&vc.parentElement){vc.classList.add('vnut-vc');var g=vc.parentElement;g.classList.add('vnut-g');if(g.children[1])g.children[1].classList.add('vnut-rc');}}var rc0=document.querySelector('.vnut-rc');if(rc0)[].forEach.call(rc0.children,function(cd){if(!cd.matches||!cd.matches('[data-slot=card]'))return;var tx=cd.textContent||'';if(/preset/i.test(tx)&&!/p dụng trong game|Apply in-game/i.test(tx))cd.classList.add('vnut-presets');else if(/p dụng trong game|Apply in-game|Sao chép JSON|Copy JSON/i.test(tx))cd.classList.add('vnut-apply');else if([].filter.call(cd.querySelectorAll('input'),function(i){return /^#?[0-9a-f]{6}$/i.test(i.value)}).length>=6)cd.classList.add('vnut-colors');});var inp=[].slice.call((document.querySelector('.vnut-rc>.vnut-colors')||document).querySelectorAll('input')).filter(function(i){return /^#?[0-9a-f]{6}$/i.test(i.value)})[0];if(inp){var row=inp.closest('div.flex');if(row&&row.parentElement)row.parentElement.classList.add('vnut-cl');}vkOpts();vkApBtn();}catch(e){}}
/* z162 (14/12 00:16, chủ server): TẮT áp skin trên web IslePilot, chỉ áp trong app → nút "Áp dụng trong game" của trang bị ẩn, thay bằng nút của app:
   đọc trình chỉnh (loài · màu · biến thể · hoạ tiết · chủ đề) → app → Trạm áp bằng quyền admin (giữ luật màu bang + gói). Trên web giá áp skin đặt rất cao. */
function vkApMsg(t,ok){var m=document.getElementById('vnut-apmsg');if(!m)return;m.textContent=t||'';m.className=ok===true?'ok':ok===false?'bad':''}
function vkExport(cb){var done=false,fin=function(v){if(done)return;done=true;try{delete navigator.clipboard.writeText}catch(x){}cb(v)};try{var cd=document.querySelector('.vnut-apply'),bt=cd&&[].filter.call(cd.querySelectorAll('button'),function(x){return /^(sao chép json|copy json)$/i.test((x.textContent||'').replace(/\s+/g,' ').trim())})[0];if(!bt||!navigator.clipboard)return fin(null);navigator.clipboard.writeText=function(t){var o=null;try{o=JSON.parse(String(t))}catch(x){}fin(o);return Promise.resolve()};bt.click();setTimeout(function(){fin(null)},700)}catch(e){fin(null)}}
function vkTramApply(e){try{if(e){e.preventDefault();e.stopPropagation()}var mb=document.getElementById('vnut-apbtn');if(!mb||mb.disabled)return;var r=palRead();if(!r){vkApMsg('Chưa đọc được trình chỉnh skin — thử lại sau giây lát.',false);return}mb.disabled=true;vkApMsg('Đang áp skin…');vkExport(function(x){vkPost('ip-apply|'+JSON.stringify({r:r,x:x}))});clearTimeout(window.__vkApT);window.__vkApT=setTimeout(function(){var b=document.getElementById('vnut-apbtn');if(b&&b.disabled){b.disabled=false;vkApMsg('Trạm chưa trả lời — bấm lại.',false)}},15000)}catch(x){}}
function vkApBtn(){try{if(GAR)return;var cd=document.querySelector('.vnut-apply');if(!cd)return;var ib=[].filter.call(cd.querySelectorAll('button'),function(x){return x.id!=='vnut-apbtn'&&/^(áp dụng trong game|apply in-game)/i.test((x.textContent||'').replace(/\s+/g,' ').trim())})[0];if(!ib)return;ib.classList.add('vk-ipap');var mb=document.getElementById('vnut-apbtn');if(!mb||mb.parentElement!==ib.parentElement){if(mb)mb.remove();mb=document.createElement('button');mb.id='vnut-apbtn';mb.type='button';mb.textContent='Áp dụng trong game';mb.addEventListener('click',vkTramApply);ib.parentElement.insertBefore(mb,ib)}if(mb.className!==ib.className.replace(/\bvk-ipap\b/,'').trim())mb.className=ib.className.replace(/\bvk-ipap\b/,'').trim();var ms=document.getElementById('vnut-apmsg');if(!ms||ms.parentElement!==mb.parentElement){if(ms)ms.remove();ms=document.createElement('div');ms.id='vnut-apmsg';mb.parentElement.insertBefore(ms,mb.nextSibling)}}catch(e){}}
window.__vkApplyRes=function(ok,m){try{clearTimeout(window.__vkApT);var b=document.getElementById('vnut-apbtn');if(b)b.disabled=false;vkApMsg(m,!!ok)}catch(x){}};
/* z160 (14/12, chủ server): Giới tính · Vùng phai màu · Biến thể · Hoạ tiết · Nhập mã skin · Chủ đề chỉ cho người có gói Skin Nâng Cao / gói Cao Cấp 999k.
   Gắn nhãn mọi phần của thẻ Loài trừ ô chọn loài; CSS ẩn tới khi app báo __vkOpt(1). Ẩn bằng CSS nên trang vẫn giữ giá trị cũ (áp skin vẫn đúng giới tính con đang chơi). */
function vkOpts(){try{var rc=document.querySelector('.vnut-rc');if(!rc)return;var sc=rc.querySelector('button[role=combobox]');if(!sc)return;var cd=sc.closest('[data-slot=card]');if(!cd)return;[].forEach.call(cd.children,function(ch){if(!ch.contains(sc)&&ch.querySelector('input,button,select'))ch.classList.add('vnut-opts')})}catch(e){}}
window.__vkOpt=function(v){try{document.documentElement.setAttribute('data-vkopt',v?'1':'0')}catch(e){}};
var cg=':root,.dark,html{--background:#132326!important;--foreground:#e6eef0!important;--card:#0a1213!important;--card-foreground:#e6eef0!important;--popover:#0a1213!important;--popover-foreground:#e6eef0!important;--primary:#8eecf5!important;--primary-foreground:#04161a!important;--secondary:#12282c!important;--secondary-foreground:#e6eef0!important;--muted:#12282c!important;--muted-foreground:#93b8bd!important;--accent:#143034!important;--accent-foreground:#e6eef0!important;--border:#3c6a70!important;--input:#3c6a70!important;--ring:#8eecf5!important;--radius:0px!important}*{border-radius:0!important;box-shadow:none!important}html,body{background:#132326!important;overflow:hidden!important}[data-slot=sidebar],[data-slot=sidebar-gap],[data-slot=sidebar-container]{display:none!important}[data-slot=sidebar-inset]>header,[data-slot=sidebar-inset]>footer{display:none!important}[data-slot=sidebar-wrapper]{--sidebar-width:0px!important}.v2-nav,.v2-footer,header.v2-nav,footer.v2-footer,body>div.site-v2>*:not(main),body>section{display:none!important}body>div.site-v2{display:block!important}div.site-v2{background:#132326!important;min-height:0!important;width:100vw!important;max-width:100vw!important;padding:0!important;margin:0!important}main,main.v2-main{background:#132326!important;width:100vw!important;max-width:100vw!important;height:100vh!important;min-height:0!important;padding:14px 14px 40px!important;margin:0!important;box-sizing:border-box!important;overflow:hidden!important}main>div>div:first-child{display:none!important}main>div{max-width:none!important;width:100%!important;height:100%!important;display:flex!important;flex-direction:column!important;gap:10px!important}main [data-slot=card]:not([data-garage-card]){position:fixed!important;right:14px;bottom:5px;z-index:6;width:auto!important;max-width:62vw;margin:0!important;padding:0!important;border:0!important;background:transparent!important}main [data-slot=card]:not([data-garage-card])>[data-slot=card-content]{padding:0!important;gap:0!important}main [data-slot=card]:not([data-garage-card])>[data-slot=card-content]>div:first-child{flex-wrap:nowrap!important;gap:12px!important}main [data-slot=card]:not([data-garage-card])>[data-slot=card-content]>div:first-child>div{display:flex!important;align-items:baseline!important;gap:10px!important;white-space:nowrap!important}main [data-slot=card]:not([data-garage-card]) h2{margin:0!important;font:800 11px/1 Consolas,monospace!important;letter-spacing:.14em!important;text-transform:uppercase!important;color:#8eecf5!important}main [data-slot=card]:not([data-garage-card]) p{margin:0!important;font:600 11.5px/1 "Segoe UI",sans-serif!important;color:#93b8bd!important}main [data-slot=card]:not([data-garage-card]) button{height:28px!important;padding:0 12px!important;border:1px solid #8eecf5!important;background:#0a1213!important;color:#8eecf5!important;font:800 11px/1 "Segoe UI",sans-serif!important;letter-spacing:.1em!important;text-transform:uppercase!important}main [data-slot=card][data-vk-map]{left:14px;top:14px;right:14px;bottom:40px;max-width:none;z-index:20;border:1px solid #3c6a70!important;background:#0a1213!important}main [data-slot=card][data-vk-map]>[data-slot=card-content]{height:100%!important;padding:10px 12px!important;gap:8px!important;box-sizing:border-box!important;display:flex!important;flex-direction:column!important}main [data-slot=card][data-vk-map]>[data-slot=card-content]>div:nth-child(2){flex:1 1 auto!important;min-height:0!important}main [data-slot=card][data-vk-map] [class*=aspect-square]{aspect-ratio:auto!important;width:100%!important;max-width:none!important;height:100%!important}main div:has(>details){flex:1 1 auto!important;min-height:0!important;display:grid!important;grid-auto-flow:column!important;grid-template-rows:repeat(2,minmax(0,1fr))!important;grid-auto-columns:calc((100% - 42px) / 4)!important;gap:14px!important;overflow-x:auto!important;overflow-y:hidden!important;counter-reset:vk;scrollbar-width:thin;scrollbar-color:#3c6a70 transparent}main details{display:contents!important}main details>summary{display:none!important}main details::details-content{display:contents!important;content-visibility:visible!important}main details>div{display:contents!important}[data-garage-card]{position:relative!important;display:flex!important;flex-direction:column!important;min-width:0!important;min-height:0!important;height:100%!important;padding:0!important;margin:0!important;gap:0!important;border:1px solid #3c6a70!important;background:#0a1213!important;overflow:hidden!important;counter-increment:vk;color:#e6eef0!important}[data-garage-card]::before{content:"Ô " counter(vk,decimal-leading-zero);position:absolute;left:12px;top:10px;z-index:3;font:600 11px/1 Consolas,monospace;letter-spacing:.08em;color:#7fa9ae}[data-garage-card]::after{content:attr(data-vk-stg);position:absolute;right:10px;top:8px;z-index:3;padding:4px 9px;border:1px solid #7fa9ae;background:rgba(10,18,19,.85);font:800 10.5px/1 "Segoe UI",sans-serif;letter-spacing:.12em;color:#e0e6e6}[data-garage-card][data-vk-young]::after{border-color:#f2c94c;color:#f2c94c}[data-garage-card]>div:first-child{position:relative!important;flex:1 1 auto!important;min-height:0!important;height:auto!important;width:auto!important;margin:0!important;background:#060d0e!important;border-bottom:1px solid #3c6a70!important;overflow:hidden!important}[data-garage-card]>div:first-child>*{position:relative}[data-garage-card]>div:first-child div{width:100%!important;height:100%!important}[data-garage-card]>div:first-child canvas{display:block;width:100%!important;height:100%!important}[data-garage-card] [data-slot=card-content]{position:static!important;flex:none!important;height:196px!important;padding:14px 18px 0!important;box-sizing:border-box!important}[data-garage-card] [data-slot=card-content]>div:first-child>div:first-child{font:300 30px/1.05 "Segoe UI Light","Segoe UI",sans-serif!important;text-transform:uppercase!important;letter-spacing:.02em!important;color:#eef3f4!important}[data-garage-card] [data-slot=card-content]>div:first-child>div:nth-child(2){margin-top:4px!important;font:600 10px/1.2 Consolas,monospace!important;letter-spacing:.2em!important;text-transform:uppercase!important;color:#7fa9ae!important}[data-garage-card] [data-slot=card-content]>div:nth-child(2){display:inline-flex!important;margin:10px 6px 0 0!important}[data-garage-card] [data-slot=card-content]>div:nth-child(2)>span:first-child,[data-garage-card] [data-slot=card-content]>div:nth-child(3)>span:first-child{display:none!important}[data-garage-card] [data-slot=card-content]>div:nth-child(2)>span:last-child{padding:4px 8px!important;border:1px solid #528a90!important;font:700 11px/1 "Segoe UI",sans-serif!important;letter-spacing:.06em!important;text-transform:uppercase!important;color:#c9d4d6!important}[data-garage-card][data-vk-sex=m] [data-slot=card-content]>div:nth-child(2)>span:last-child::before{content:"♂ "}[data-garage-card][data-vk-sex=f] [data-slot=card-content]>div:nth-child(2)>span:last-child::before{content:"♀ "}[data-garage-card] [data-slot=card-content]>div:nth-child(3){margin:0!important}[data-garage-card] [data-slot=card-content]>div:nth-child(3)>span:last-child{position:absolute!important;right:18px;bottom:210px;z-index:3;font:700 26px/1 Bahnschrift,"Segoe UI",sans-serif!important;color:#7fc8cf!important;text-shadow:0 2px 6px #000}[data-garage-card] [data-slot=card-content]>div:has(>button){position:absolute!important;left:0;right:0;bottom:0;margin:0!important;display:grid!important;grid-template-columns:repeat(6,minmax(0,1fr))!important;gap:0!important}[data-garage-card] [data-slot=card-content]>div:has(>button)>*{grid-row:2;grid-column:span 2;min-width:0!important;height:38px!important;margin:0!important;padding:0 4px!important;display:flex!important;align-items:center!important;justify-content:center!important;gap:6px!important;border:0!important;border-top:1px solid #1d3a3f!important;border-right:1px solid #2f5459!important;background:#0a1213!important;color:#eef3f4!important;font:800 11.5px/1 "Segoe UI",sans-serif!important;letter-spacing:.12em!important;text-transform:uppercase!important;white-space:nowrap!important;overflow:hidden!important;cursor:pointer}[data-garage-card] [data-slot=card-content]>div:has(>button)>*:last-child{border-right:0!important}[data-garage-card] [data-slot=card-content]>div:has(>button)>*:hover:not(:disabled){background:#12282c!important;color:#f2c94c!important}[data-garage-card] [data-slot=card-content]>div:has(>button)>[data-vk-b=out],[data-garage-card] [data-slot=card-content]>div:has(>button)>[data-vk-b=mut]{grid-row:1;grid-column:span 3;height:36px!important;margin:0 5px 12px 18px!important;border:1px solid #528a90!important;background:#0a1213!important;font-size:12.5px!important;letter-spacing:.08em!important}[data-garage-card] [data-slot=card-content]>div:has(>button)>[data-vk-b=mut]{margin:0 18px 12px 5px!important}[data-garage-card] [data-slot=card-content]>div:has(>button)>[data-vk-b=out]{grid-column:1/4}[data-garage-card] [data-slot=card-content]>div:has(>button)>[data-vk-b=mut]{grid-column:4/7}[data-garage-card] [data-slot=card-content]>div:has(>button)>[data-vk-b=out]::before{content:"⇪";font-size:14px}[data-garage-card] [data-slot=card-content]>div:has(>button)>[data-vk-b=del]{color:#f87171!important}[data-garage-card] [data-slot=card-content]>div:has(>button) svg{width:13px!important;height:13px!important}[data-garage-card] [data-slot=card-content]>div:has(>button)>[data-vk-b=name] svg,[data-garage-card] [data-slot=card-content]>div:has(>button)>[data-vk-b=del] svg{display:none!important}[role=dialog],[role=alertdialog]{border:1px solid #3c6a70!important;background:#0a1213!important}#vnut-kft{position:fixed;left:14px;right:14px;bottom:8px;height:24px;display:flex;align-items:center;gap:8px;white-space:nowrap;font:700 14px/1 Consolas,monospace;letter-spacing:.1em;color:#fff;z-index:5;pointer-events:none}#vnut-kft b{color:#fff;font-size:16px}#vnut-kft i{font-style:normal;color:#fff;display:none}#vnut-kft.more i{display:inline}#vnut-acct{display:flex;align-items:center;gap:10px;padding:7px 10px;border:1px solid #3c6a70;background:#0a1213;color:#cfe3e6;font:600 12.5px/1.4 "Segoe UI",sans-serif}#vnut-acct b{color:#8eecf5}#vnut-acct span{flex:1;min-width:0}#vnut-acct button{flex:none;height:28px;padding:0 12px;border:1px solid #8eecf5;background:transparent;color:#8eecf5;font:800 11.5px "Segoe UI",sans-serif;letter-spacing:.06em;cursor:pointer}#vnut-acct.vnut-acct-fix{position:fixed;top:10px;right:14px;left:14px;z-index:2147483647}[data-garage-card] [data-slot=card-content]>div:nth-child(n+5):not(:has(>button)){display:none!important}[data-garage-card] [data-slot=card-content]>div:nth-child(2)::after{margin-left:6px;padding:4px 8px;border:1px solid #528a90;font:700 11px/1 "Segoe UI",sans-serif;letter-spacing:.06em;color:#c9d4d6}[data-garage-card][data-rarity=common] [data-slot=card-content]>div:nth-child(2)::after{content:"THƯỜNG"}[data-garage-card][data-rarity=uncommon] [data-slot=card-content]>div:nth-child(2)::after{content:"KHÁ HIẾM";color:#7fd88a;border-color:#3c6b44}[data-garage-card][data-rarity=rare] [data-slot=card-content]>div:nth-child(2)::after{content:"HIẾM";color:#8eecf5;border-color:#3d6f78}[data-garage-card][data-rarity=epic] [data-slot=card-content]>div:nth-child(2)::after{content:"SỬ THI";color:#c7a2ff;border-color:#5b4a80}[data-garage-card][data-rarity=legendary] [data-slot=card-content]>div:nth-child(2)::after{content:"HUYỀN THOẠI";background:#f2c94c;border-color:#f2c94c;color:#1a1300}html[data-vnut-need] main,html[data-vnut-need] main.v2-main{padding-top:56px!important}html[data-vnut-need] main [data-slot=card][data-vk-map]{top:56px}[data-garage-card] [data-slot=card-content]>div:has(>button)>[data-vk-b=sell]{font-size:0!important;letter-spacing:0!important}[data-garage-card] [data-slot=card-content]>div:has(>button)>[data-vk-b=sell]::after{content:"VỊ TRÍ";font:800 11.5px/1 "Segoe UI",sans-serif;letter-spacing:.12em}main [data-slot=card]:not([data-garage-card]):not([data-vk-map]){left:-99999px!important;right:auto!important;bottom:auto!important;top:0!important;opacity:0!important;pointer-events:none!important}.vk-hl{background:#8eecf5!important;color:#04161a!important;padding:2px 6px!important;outline:2px solid #fff!important;animation:vkhl 1s ease-in-out 3}@keyframes vkhl{50%{transform:scale(1.25)}}#vnut-kmsg{position:fixed;left:50%;top:18px;transform:translateX(-50%);z-index:2147483646;padding:9px 14px;border:1px solid #f2c94c;background:#0a1213;color:#f2c94c;font:700 12.5px/1.3 "Segoe UI",sans-serif;pointer-events:none}[data-garage-card] [data-slot=card-content]>div:has(>button)>[data-vk-b=sell] svg{display:none!important}html[data-vk-auto] [role=alertdialog],html[data-vk-auto] [role=dialog],html[data-vk-auto] [data-slot$=overlay]{opacity:0!important;transition:none!important;animation:none!important}';
var GAR=/\/garage(\/|$)/.test(location.pathname);
function add(){try{if(!document.getElementById('vnut-sk-css')){var s=document.createElement('style');s.id='vnut-sk-css';s.textContent=GAR?cg:c;(document.head||document.documentElement).appendChild(s);}}catch(e){}}
/* z59: kho IslePilot vẽ lại theo kiểu thẻ kho cũ của app: mở các nhóm loài, gắn nhãn giai đoạn / giới tính / loại nút cho CSS, chân trang đếm số con, lăn chuột = kéo ngang */function gar(){try{if(!GAR)return;garImg();[].forEach.call(document.querySelectorAll('main details:not([data-vnut-open])'),function(d){d.setAttribute('data-vnut-open','1');d.open=true});var cs=document.querySelectorAll('[data-garage-card]');[].forEach.call(cs,function(c){var sex='',g=null;[].forEach.call(c.querySelectorAll('[data-slot=card-content]>div'),function(r){var sp=r.querySelectorAll('span');if(sp.length<2)return;var l=(sp[0].textContent||'').toLowerCase(),v=(sp[sp.length-1].textContent||'').trim();if(/giới tính|gender|sex/.test(l))sex=/^(cái|female|f)/i.test(v)?'f':/^(đực|male|m)/i.test(v)?'m':'';if(/trưởng thành|growth/.test(l)){var n=parseFloat(v);if(isFinite(n))g=n}});if(sex&&c.getAttribute('data-vk-sex')!==sex)c.setAttribute('data-vk-sex',sex);var st=g==null?'':g>=100?'TRƯỞNG THÀNH':'ĐANG LỚN';if(c.getAttribute('data-vk-stg')!==st)c.setAttribute('data-vk-stg',st);if(g!=null&&g<100){if(!c.hasAttribute('data-vk-young'))c.setAttribute('data-vk-young','')}else if(c.hasAttribute('data-vk-young'))c.removeAttribute('data-vk-young');[].forEach.call(c.querySelectorAll('button'),function(b){var t=(b.textContent||'').replace(/\s+/g,' ').trim().toLowerCase();var k=/^(lấy ra|restore|retrieve|spawn)/.test(t)?'out':/đổi tên|rename/.test(t)?'name':/^nhập vào/.test(t)?'mg':/đột biến|mutat/.test(t)?'mut':/^(bán|sell)/.test(t)?'sell':/^(xóa|xoá|delete|remove)/.test(t)?'del':'x';if(b.getAttribute('data-vk-b')!==k)b.setAttribute('data-vk-b',k)})});var f=document.getElementById('vnut-kft');if(!f){f=document.createElement('div');f.id='vnut-kft';document.body.appendChild(f)}var L=document.querySelector('main div:has(>details)'),cap=+window.__vnutCap||0;if(!cap&&Date.now()-(window.__vnutCapAsk||0)>5000){window.__vnutCapAsk=Date.now();vkPost('garcap?')}var h=cap?'TRONG KHO: <b>'+cs.length+'</b> KHỦNG LONG &nbsp;·&nbsp; SỐ SLOT CỦA BẠN: <b>'+cap+'</b> &nbsp;·&nbsp; '+(cs.length>=cap?'<b>ĐÃ ĐẦY</b>':'CÒN TRỐNG: <b>'+(cap-cs.length)+'</b>')+' <i>· LĂN CHUỘT ĐỂ XEM THÊM ›</i>':cs.length?'ĐANG CÓ <b>'+cs.length+'</b> KHỦNG LONG TRONG KHO <i>· LĂN CHUỘT ĐỂ XEM THÊM ›</i>':'';if(f.__h!==h){f.__h=h;f.innerHTML=h}f.className=L&&L.scrollLeft+L.clientWidth<L.scrollWidth-4?'more':'';var lc=[].filter.call(document.querySelectorAll('main [data-slot=card]'),function(x){return !x.hasAttribute('data-garage-card')})[0];if(lc){var mp=!!lc.querySelector('.maplibregl-map');if(mp!==lc.hasAttribute('data-vk-map')){if(mp)lc.setAttribute('data-vk-map','');else lc.removeAttribute('data-vk-map');setTimeout(function(){try{window.dispatchEvent(new Event('resize'))}catch(x){}},80)}}}catch(e){}}document.addEventListener('wheel',function(e){try{if(!GAR)return;if(e.target.closest&&e.target.closest('[role=dialog],[role=alertdialog]'))return;var L=document.querySelector('main div:has(>details)');if(!L||L.scrollWidth<=L.clientWidth+2)return;L.scrollLeft+=(Math.abs(e.deltaY)>Math.abs(e.deltaX)?e.deltaY:e.deltaX);e.preventDefault()}catch(x){}},{passive:false,capture:true});setInterval(gar,400);document.addEventListener('click',function(e){try{if(!GAR)return;var b=e.target&&e.target.closest&&e.target.closest('[data-garage-card] [data-vk-b=sell]');if(!b)return;e.preventDefault();e.stopPropagation();e.stopImmediatePropagation();var c=b.closest('[data-garage-card]'),t=c.querySelector('[data-slot=card-content]>div:first-child'),nm=[].map.call(t?t.children:[],function(x){return(x.textContent||'').trim().toLowerCase()}).filter(Boolean);var lc=[].filter.call(document.querySelectorAll('main [data-slot=card]'),function(x){return!x.hasAttribute('data-garage-card')})[0];var msg=function(h){var m=document.getElementById('vnut-kmsg');if(!m){m=document.createElement('div');m.id='vnut-kmsg';document.body.appendChild(m)}m.textContent=h;clearTimeout(m.__t);m.__t=setTimeout(function(){m.remove()},4500)};if(!lc){msg('Chưa có vị trí cất giữ nào.');return}if(!lc.querySelector('.maplibregl-map')){var ob=[].filter.call(lc.querySelectorAll('button'),function(x){return/hiện bản đồ|show map/i.test(x.textContent||'')})[0];if(ob)ob.click()}var n0=Date.now(),look=function(){var mp=lc.querySelector('.maplibregl-map');if(mp){[].forEach.call(mp.querySelectorAll('.vk-hl'),function(x){x.classList.remove('vk-hl')});var L=[].filter.call(mp.querySelectorAll('div,span'),function(x){return!x.children.length&&nm.indexOf((x.textContent||'').trim().toLowerCase())>=0});if(L.length){L.forEach(function(x){x.classList.add('vk-hl')});return}}if(Date.now()-n0<3000)return setTimeout(look,300);msg('Con này chưa có vị trí cất giữ (chỉ con cất kho khi đang đứng trên bản đồ mới có vị trí).')};setTimeout(look,400)}catch(x){}},true);
/* z67: bấm LẤY RA trên thẻ → tự bấm luôn nút xác nhận của hộp hỏi (hộp không hiện ra), báo app đóng về game; lỗi của trang thì chuyển về app báo bằng tiếng Việt */
var VKO=0;function vkPost(m){try{window.chrome.webview.postMessage(m)}catch(x){}}
function vkToasts(t0){var seen=[];(function w(){[].forEach.call(document.querySelectorAll('[data-sonner-toast]'),function(n){if(seen.indexOf(n)>=0)return;seen.push(n);var tx=(n.textContent||'').replace(/\s+/g,' ').trim(),er=n.getAttribute('data-type')==='error'||/error|fail|cannot|can.t|must|not |no dino|lỗi|không|chưa/i.test(tx);if(tx&&er)vkPost('ip-toast|'+tx.slice(0,300))});if(Date.now()-t0<30000)setTimeout(w,400)})()}
function vkDone(){document.documentElement.removeAttribute('data-vk-auto');vkPost('ip-restore');vkToasts(Date.now())}
function vkAuto(){var t0=VKO;(function look(){if(VKO!==t0)return;var d=document.querySelector('[role=alertdialog],[role=dialog]');if(d){var bs=[].filter.call(d.querySelectorAll('button'),function(x){var q=(x.textContent||'').replace(/\s+/g,' ').trim();return q&&!/hủy|huỷ|cancel|close|đóng|^no$|^không/i.test(q)&&/yes|restore|lấy ra|confirm|xác nhận|đồng ý|^ok$/i.test(q)});if(bs.length){var y=bs[bs.length-1];setTimeout(function(){VKO=0;y.click();vkDone()},30);return}}if(Date.now()-t0<2500)return setTimeout(look,40);VKO=0;var bad=[].some.call(document.querySelectorAll('[data-sonner-toast]'),function(n){return n.getAttribute('data-type')==='error'});if(d){document.documentElement.removeAttribute('data-vk-auto');return}if(bad){document.documentElement.removeAttribute('data-vk-auto');vkToasts(t0);return}vkDone()})()}
/* z129: bấm LẤY RA → hỏi Trạm có đang giao tranh không (qua app); đang giao tranh thì chặn + báo, không thì bấm lại nút và chạy tiếp như cũ. App không trả lời trong 5 giây → cho lấy ra */
function vkCbtMsg(t){var m=document.getElementById('vnut-kcbt');if(!m){m=document.createElement('div');m.id='vnut-kcbt';m.style.cssText='position:fixed;left:50%;top:22px;transform:translateX(-50%);z-index:2147483646;max-width:86vw;padding:14px 22px;border:2px solid #ff6b5a;background:#0a1213;color:#ffd2cc;font:700 18px/1.35 "Segoe UI",sans-serif;text-align:center;pointer-events:none';document.body.appendChild(m)}m.textContent=t;clearTimeout(m.__t);m.__t=setTimeout(function(){m.remove()},6000)}
window.__vkCbt=function(lock,msg){var a=window.__vkAsk;window.__vkAsk=null;if(!a)return;if(lock>0){vkCbtMsg(msg||'Đang giao tranh — chờ một lát rồi mới lấy khủng long trong kho ra được.');return}if(!document.contains(a.b))return;window.__vkPass=a.b;a.b.click()};
document.addEventListener('click',function(e){try{if(!GAR)return;var b=e.target&&e.target.closest&&e.target.closest('button');if(!b||!b.closest('[data-garage-card]'))return;var tx=(b.textContent||'').replace(/\s+/g,' ').trim();if(!/^(lấy ra|restore|retrieve|spawn)$/i.test(tx))return;if(b===window.__vkPass){window.__vkPass=null;VKO=Date.now();document.documentElement.setAttribute('data-vk-auto','');vkAuto();return}if(!e.isTrusted)return;e.preventDefault();e.stopPropagation();e.stopImmediatePropagation();if(window.__vkAsk&&Date.now()-window.__vkAsk.t<6000)return;var A={b:b,t:Date.now()};window.__vkAsk=A;vkPost('cbt?');setTimeout(function(){if(window.__vkAsk===A)window.__vkCbt(0,'')},5000)}catch(x){}},true);
/* z67: tải lại danh sách kho (không tải lại trang) — app gọi khi mở mục KHO, sau khi cất / lấy ra */
window.__vkRef=function(){try{if(GAR&&window.next&&window.next.router&&window.next.router.refresh)window.next.router.refresh()}catch(x){}};
/* z236 (15/12 03:20, chủ server): con F3 do Tự động trùng sinh đưa vào kho — trang kho chưa hiện đột biến (Trạm nhớ, cộng lại khi lấy ra) → gắn nhãn tím lên đúng thẻ đó. Mã con trong kho đọc từ dữ liệu của chính thẻ. */
function vkId(c){try{var k=Object.keys(c).filter(function(x){return x.indexOf('__reactFiber')===0})[0],f=k&&c[k],n=0;while(f&&n<16){var p=f.memoizedProps;if(p&&typeof p==='object'){for(var q in p){var v=p[q];if(v&&typeof v==='object'&&!Array.isArray(v)&&v.id&&(v.className||v.species||v.growth!=null))return String(v.id)}}f=f.return;n++}}catch(e){}return''}
window.__rbP=[];window.__vkRb=function(js){try{var a=JSON.parse(js);window.__rbP=Array.isArray(a)?a:[]}catch(e){}garRb()};
function garRb(){try{if(!GAR)return;if(!document.getElementById('vnut-rb-css')){var s=document.createElement('style');s.id='vnut-rb-css';s.textContent='[data-garage-card]{position:relative}[data-garage-card]>.vk-rb{position:absolute;left:12px;right:12px;top:40px;z-index:6;padding:8px 10px;background:linear-gradient(135deg,#3a1458,#1a1036);border:1px solid #e3b5ff;box-shadow:0 0 18px rgba(190,120,255,.5);color:#f4dcff;font:800 12px/1.35 "Segoe UI",sans-serif;letter-spacing:.06em;text-align:center;pointer-events:none}';(document.head||document.documentElement).appendChild(s)}var P=window.__rbP||[];[].forEach.call(document.querySelectorAll('[data-garage-card]'),function(c){var id=vkId(c),q=null;for(var i=0;i<P.length;i++)if(P[i]&&P[i].id===id){q=P[i];break}var b=c.querySelector(':scope>.vk-rb');if(!q){if(b)b.remove();return}var h='TỰ ĐỘNG TRÙNG SINH · ĐỜI F'+(q.st|0)+' · '+(q.muts|0)+' ĐỘT BIẾN';if(!b){b=document.createElement('div');b.className='vk-rb';c.appendChild(b)}if(b.__h!==h){b.__h=h;b.textContent=h}})}catch(e){}}
function rbOf(c){var id=vkId(c),P=window.__rbP||[];for(var i=0;i<P.length;i++)if(P[i]&&P[i].id===id)return P[i];return null}
/* z237 (15/12 03:23, chủ server): bỏ nhãn "nhớ" — bấm nút ĐỘT BIẾN trên thẻ con F3 của Tự động trùng sinh → hiện đúng 16 đột biến của nó (lấy ra là có đủ) */
document.addEventListener('click',function(e){try{if(!GAR)return;var b=e.target&&e.target.closest&&e.target.closest('[data-garage-card] [data-vk-b=mut]');if(!b)return;var q=rbOf(b.closest('[data-garage-card]'));if(!q)return;e.preventDefault();e.stopPropagation();e.stopImmediatePropagation();var M=q.mv||q.m||{},G=[['active','Ô CHÍNH'],['parent','CHA MẸ'],['elderA','TỔ TIÊN A'],['elderB','TỔ TIÊN B']],h='<h3>ĐỘT BIẾN</h3><p class="sub">'+mgEsc(q.sp)+' · đời F'+(q.st|0)+' · '+(q.muts|0)+' đột biến</p>';G.forEach(function(g){var L=(M[g[0]]||[]).filter(function(x){return x&&!/^none$/i.test(x)});h+='<h4 class="y">'+g[1]+'</h4>'+(L.length?'<ul><li>'+L.map(mgEsc).join('</li><li>')+'</li></ul>':'<p style="color:#7f9a9f;margin:2px 0 0">— trống —</p>')});if(!q.m&&!q.mv)h+='<p>Đang tải danh sách — đóng rồi bấm lại sau vài giây.</p>';mgBox(h+'<div class="bt"><button data-mg="no">ĐÓNG</button></div>')}catch(x){}},true);
setInterval(garRb,700);setInterval(function(){if(GAR&&!document.hidden)vkPost('rb?')},20000);setTimeout(function(){if(GAR)vkPost('rb?')},2500);
/* z228 (15/12, chủ server): nút thứ 3 trên thẻ kho — NHẬP VÀO CON ĐANG CHƠI. Bấm → hỏi Trạm xem nhập được gì / không được gì → bảng chú thích → NHẬP / HUỶ */
function mgEsc(t){return String(t==null?'':t).replace(/[&<>"]/g,function(c){return{'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;'}[c]})}
function garMg(){try{if(!GAR)return;if(!document.getElementById('vnut-mg-css')){var s=document.createElement('style');s.id='vnut-mg-css';var P='[data-garage-card] [data-slot=card-content]>div:has(>button)>';s.textContent=P+'[data-vk-b=out]{grid-column:1/3!important;margin:0 3px 12px 18px!important;font-size:11.5px!important;letter-spacing:.05em!important;padding:0 2px!important}'+P+'[data-vk-b=mut]{grid-column:3/5!important;margin:0 3px 12px 3px!important;font-size:11.5px!important;letter-spacing:.05em!important;padding:0 2px!important}'+P+'[data-vk-b=mg]{grid-row:1;grid-column:5/7!important;height:36px!important;margin:0 18px 12px 3px!important;padding:0 3px!important;border:1px solid #8eecf5!important;background:#0a1213!important;color:#8eecf5!important;font:800 9.5px/1.2 "Segoe UI",sans-serif!important;letter-spacing:.04em!important;white-space:normal!important;text-align:center!important;cursor:pointer}'+P+'[data-vk-b=mg]:hover{background:#12292c!important}#vnut-mg{position:fixed;inset:0;z-index:2147483647;background:rgba(3,8,9,.72);display:flex;align-items:center;justify-content:center;font-family:"Segoe UI",sans-serif}#vnut-mg .bx{width:min(620px,92vw);max-height:90vh;overflow:auto;background:#0a1213;border:1px solid #528a90;padding:22px 26px;color:#e6eef0}#vnut-mg h3{margin:0 0 4px;font:800 20px/1.2 "Segoe UI",sans-serif;letter-spacing:.06em;color:#fff}#vnut-mg .sub{margin:0 0 14px;font-size:14px;color:#9fc3c8}#vnut-mg h4{margin:14px 0 6px;font:800 13px/1.2 "Segoe UI",sans-serif;letter-spacing:.1em}#vnut-mg h4.y{color:#6fe39a}#vnut-mg h4.n{color:#ff8a7a}#vnut-mg ul{margin:0;padding:0 0 0 20px}#vnut-mg li{margin:5px 0;font-size:15px;line-height:1.4}#vnut-mg li b{color:#fff}#vnut-mg p{margin:8px 0;font-size:15px;line-height:1.45}#vnut-mg p.bad{color:#ffb3a8}#vnut-mg p.ok{color:#9af0b8}#vnut-mg .warn{margin:16px 0 0;padding:10px 12px;border:1px solid #ff6b5a;color:#ffd2cc;font-size:14.5px;font-weight:700}#vnut-mg .qt{margin:10px 0 0;font-size:13px;color:#9fc3c8}#vnut-mg .bt{display:flex;gap:10px;justify-content:flex-end;margin-top:18px}#vnut-mg .bt button{height:40px;padding:0 24px;border:1px solid #528a90;background:#0a1213;color:#e6eef0;font:800 13px/1 "Segoe UI",sans-serif;letter-spacing:.1em;cursor:pointer}#vnut-mg .bt button[data-mg=yes]{border-color:#8eecf5;background:#8eecf5;color:#06282c}';(document.head||document.documentElement).appendChild(s)}[].forEach.call(document.querySelectorAll('[data-garage-card]'),function(c){var o=c.querySelector('[data-vk-b=out]');if(!o||!o.parentNode||o.parentNode.querySelector('[data-vk-b=mg]'))return;var n=document.createElement('button');n.type='button';n.setAttribute('data-vk-b','mg');n.textContent='NHẬP VÀO CON ĐANG CHƠI';var m=o.parentNode.querySelector('[data-vk-b=mut]')||o;m.parentNode.insertBefore(n,m.nextSibling)})}catch(e){}}setInterval(garMg,400);
function mgBox(h,wt){var m=document.getElementById('vnut-mg');if(!m){m=document.createElement('div');m.id='vnut-mg';document.body.appendChild(m);m.addEventListener('click',function(e){var b=e.target&&e.target.closest&&e.target.closest('[data-mg]');if(!b)return;var k=b.getAttribute('data-mg');if(k==='no'){m.remove();return}if(k==='yes'&&window.__mgId){var id=window.__mgId;window.__mgId='';window.__mgT=Date.now();vkPost('mg!|'+id);mgBox('<h3>ĐANG NHẬP…</h3><p>Chờ vài giây, đừng đóng kho.</p>',1);mgWait('do')}})}m.setAttribute('data-st',wt?'wait':'');m.innerHTML='<div class="bx">'+h+'</div>'}
function mgWait(step){var t=window.__mgT;setTimeout(function(){var m=document.getElementById('vnut-mg');if(m&&m.getAttribute('data-st')==='wait'&&window.__mgT===t)mgBox('<h3>CHƯA CÓ TRẢ LỜI</h3><p class="bad">'+(step==='do'?'Chưa nhận được kết quả. Đóng mở lại kho để xem con này còn trong kho không rồi mới thử lại.':'Máy chủ chưa trả lời — thử lại sau vài giây.')+'</p><div class="bt"><button data-mg="no">ĐÓNG</button></div>')},step==='do'?25000:12000)}
window.__vkMg=function(step,js){try{var r=null;try{r=JSON.parse(js)}catch(x){}var cl='<div class="bt"><button data-mg="no">ĐÓNG</button></div>';if(step!=='ask'){var ok=r&&r.ok;mgBox('<h3>'+(ok?'ĐÃ NHẬP XONG':r&&r.code==='partial'?'ĐÃ NHẬP NHƯNG CÒN LỖI':'CHƯA NHẬP ĐƯỢC')+'</h3><p class="'+(ok?'ok':'bad')+'">'+mgEsc(r&&r.message||'Chưa kết nối được máy chủ — thử lại sau.')+'</p>'+cl);window.__vkRef&&window.__vkRef();setTimeout(function(){window.__vkRef&&window.__vkRef()},3500);return}if(!r||!r.ok||r.code!=='ask'){mgBox('<h3>CHƯA NHẬP ĐƯỢC</h3><p class="bad">'+mgEsc(r&&r.message||'Chưa kết nối được máy chủ — thử lại sau.')+'</p>'+cl);return}var J=function(a){return(a||[]).map(mgEsc).join(', ')},mv=r.mutsVi||r.muts||[],dv=r.dupVi||r.dup||[],fv=r.fullVi||r.full||[],Y=[],N=[];if(r.to>r.from)Y.push('Trưởng thành: <b>'+r.from+'% → '+r.to+'%</b>');if(mv.length)Y.push('Thêm <b>'+mv.length+'</b> đột biến vào ô còn trống: <b>'+J(mv)+'</b>');if(!(r.to>r.from))N.push('Trưởng thành: con trong kho ('+r.src+'%) không cao hơn con đang chơi ('+r.from+'%) — giữ nguyên <b>'+r.from+'%</b>');else if(r.cap)N.push('Con trong kho '+r.src+'% nhưng mức nhập tối đa là <b>'+r.cap+'%</b> — phần trên '+r.cap+'% bị mất');if(dv.length)N.push('Đột biến trùng với con đang chơi, bỏ qua: <b>'+J(dv)+'</b>');if(fv.length)N.push('Đột biến không còn ô trống để điền, bỏ qua: <b>'+J(fv)+'</b>');N.push('Đột biến con đang chơi đã có: giữ nguyên, không bị thay');N.push('Skin, tên, giới tính của con trong kho: không chuyển sang');window.__mgId=r.id;mgBox('<h3>NHẬP VÀO CON ĐANG CHƠI</h3><p class="sub">'+mgEsc(r.name||r.species)+' trong kho → '+mgEsc(r.species)+' đang chơi</p><h4 class="y">ĐƯỢC ÁP DỤNG</h4><ul><li>'+Y.join('</li><li>')+'</li></ul><h4 class="n">KHÔNG ÁP DỤNG</h4><ul><li>'+N.join('</li><li>')+'</li></ul><div class="warn">Con trong kho sẽ MẤT khỏi kho sau khi nhập — không hoàn lại.</div><div class="qt">'+(r.vip?'Gói Cao Cấp: không giới hạn số lần nhập.':'Hôm nay còn '+r.left+' / '+r.max+' lần nhập.')+'</div><div class="bt"><button data-mg="no">HUỶ</button><button data-mg="yes">NHẬP</button></div>')}catch(e){}};
document.addEventListener('click',function(e){try{if(!GAR)return;var b=e.target&&e.target.closest&&e.target.closest('[data-garage-card] [data-vk-b=mg]');if(!b)return;e.preventDefault();e.stopPropagation();e.stopImmediatePropagation();var key=function(c){var t=c.querySelector('[data-slot=card-content]>div:first-child'),nm=[].map.call(t?t.children:[],function(x){return(x.textContent||'').trim().toLowerCase()}).filter(Boolean),g=null;[].forEach.call(c.querySelectorAll('[data-slot=card-content]>div'),function(r){var sp=r.querySelectorAll('span');if(sp.length<2)return;if(/trưởng thành|growth/.test((sp[0].textContent||'').toLowerCase())){var n=parseFloat((sp[sp.length-1].textContent||'').trim());if(isFinite(n))g=n}});var im=c.querySelector('img.vnut-kimg'),d=c.closest('details'),su=d&&d.querySelector('summary');if(im&&im.getAttribute('data-sp'))nm.push(im.getAttribute('data-sp').toLowerCase());if(su)nm.push((su.textContent||'').replace(/[^A-Za-z ]/g,'').trim().toLowerCase());nm=nm.filter(Boolean).slice(0,6);var o={names:nm};if(g!=null)o.growth=g;return o};var c=b.closest('[data-garage-card]'),k=key(c),ks=JSON.stringify(k),ix=0,cs=document.querySelectorAll('[data-garage-card]');for(var i=0;i<cs.length;i++){if(cs[i]===c)break;if(JSON.stringify(key(cs[i]))===ks)ix++}k.idx=ix;var at=vkId(c).slice(0,80);if(at.length>3)k.attr=at;window.__mgId='';window.__mgT=Date.now();mgBox('<h3>ĐANG KIỂM TRA…</h3><p>Đang xem con này nhập được những gì.</p>',1);vkPost('mg?|'+JSON.stringify(k));mgWait('ask')}catch(x){}},true);
var IPD=Math.random().toString(36).slice(2),IPL='',IPT=0;function ipst(){var tb=[].slice.call(document.querySelectorAll('.v2-nav__right button[data-slot=dropdown-menu-trigger]')).filter(function(x){return x.querySelector('img,[class*=avatar]')})[0],nb=tb&&tb.querySelector('span.font-medium'),nm=nb?nb.textContent.trim():'',lo=document.querySelector('a[href*="/api/player/steam/login"]'),im=tb&&tb.querySelector('img'),av=im?String(im.currentSrc||im.src||''):'',hm=av.match(/([0-9a-f]{40})(?:_full|_medium)?\.(?:jpg|jpeg|png|gif)/i);if(nm&&!lo)return{in:true,n:nm,a:hm?hm[1].toLowerCase():''};if(lo&&!nm)return{in:false};return null}function iprep(){try{var s=ipst();if(!s)return;var k=JSON.stringify(s);if(k!==IPL||Date.now()-IPT>5000){IPL=k;IPT=Date.now();s.d=IPD;window.chrome.webview.postMessage('ipst|'+JSON.stringify(s))}}catch(e){}}window.__vnutIPP=function(){acct()};function acct(){try{if(document.documentElement.getAttribute('data-vnut')==='view')return;var s=ipst();if(!s){var t0=window.__vnutT0||(window.__vnutT0=Date.now());if(Date.now()-t0<6000)return;}var G=window.__vnutIPS||{},need=!s?!/steamcommunity\.com$/.test(location.hostname):(!s.in&&(G.st==='manual'||G.st==='blocked'))||(s.in&&G.st==='wrongstop'),b=document.getElementById('vnut-acct'),d=document.documentElement;/* z63: dòng tài khoản bỏ khỏi khung — tài khoản Kho & Ngoại hình nằm trong HỒ SƠ của app; chỉ hiện 1 dòng nhắc khi người chơi phải làm tay */if(!need){if(b)b.remove();if(d.hasAttribute('data-vnut-need'))d.removeAttribute('data-vnut-need');return}var h='<span><b>CẦN ĐĂNG NHẬP</b> — bấm vào tên tài khoản ở góc trên bên trái app</span>';if(!b){b=document.createElement('div');b.id='vnut-acct'}if(b.__h!==h){b.__h=h;b.innerHTML=h}if(b.parentElement!==document.body)document.body.appendChild(b);b.className='vnut-acct-fix';if(!d.hasAttribute('data-vnut-need'))d.setAttribute('data-vnut-need','1')}catch(e){}}document.addEventListener('keydown',function(e){if(!e.isTrusted)return;if((e.key==='Tab'||e.key==='Escape')&&!e.ctrlKey&&!e.altKey){e.preventDefault();e.stopPropagation();if(e.repeat||document.documentElement.getAttribute('data-vnut')==='view')return;try{window.chrome.webview.postMessage('tab')}catch(x){}}},true);document.addEventListener('click',function(e){try{var b=e.target&&e.target.closest&&e.target.closest('button');if(!b)return;var tx=(b.textContent||'').replace(/\s+/g,' ').trim();if(b.id==='vnut-apbtn'||!/^(áp dụng trong game|apply in-game)$/i.test(tx))return;var old=[].slice.call(document.querySelectorAll('[data-sonner-toast]')),t0=Date.now(),iv=setInterval(function(){var dt=Date.now()-t0,ts=[].slice.call(document.querySelectorAll('[data-sonner-toast]')).filter(function(x){return old.indexOf(x)<0}),bad=ts.some(function(x){return x.getAttribute('data-type')==='error'||/error|fail|could not|unable|not online|not in game|lỗi/i.test(x.textContent||'')}),good=ts.some(function(x){return x.getAttribute('data-type')==='success'}),go=function(){clearInterval(iv);try{window.chrome.webview.postMessage('skin-applied')}catch(x){}};if(bad){clearInterval(iv);return}if(good)return go();if(b.disabled){if(dt>6000)go();return}if(dt>=1200)go()},150)}catch(x){}},true);add();document.addEventListener('DOMContentLoaded',add);setInterval(function(){add();mark();},150);setInterval(function(){tr();vkOpts()},700);setInterval(function(){iprep();acct()},800);
/* z70: báo app khi trang đã vẽ xong kiểu app (thẻ kho đã gắn nhãn / trang skin đủ ô 3D + nút) → app mới cho khung hiện ra, không lộ trang web đang tải */
(function(){var t0=Date.now(),sent=0,want='';function post(k){if(sent)return;sent=1;var d=0,g=function(){if(d)return;d=1;try{window.chrome.webview.postMessage('sk-ready|'+k+'|'+location.pathname)}catch(x){}};try{requestAnimationFrame(function(){requestAnimationFrame(g)})}catch(x){}setTimeout(g,150)}
function chk(){if(sent)return;if(want&&location.pathname.indexOf(want)!==0&&Date.now()-t0<6000){setTimeout(chk,50);return}var k='other',ok=false,m=document.querySelector('main');try{add()}catch(x){}
if(GAR){k='gar';ok=/\/garage(\/|$)/.test(location.pathname)&&(!!document.querySelector('[data-garage-card]')||!!(m&&!m.querySelector('.animate-pulse,[data-slot=skeleton]')&&(m.innerText||'').trim().length>12));if(ok)try{gar()}catch(x){}}
else if(/\/skin(\/|$)/.test(location.pathname)){k='skin';ok=!!document.querySelector('canvas')&&document.querySelectorAll('button,input,select').length>6&&!document.querySelector('main .animate-pulse');if(ok)try{mark()}catch(x){}}
else ok=document.readyState!=='loading'&&!!document.body&&document.body.children.length>0;
if(ok||Date.now()-t0>6000)post(k);else setTimeout(chk,50)}chk();
/* z73: đổi KHO ↔ NGOẠI HÌNH không tải lại cả trang: chuyển trang ngay trong ứng dụng web của trang (nhanh hơn nhiều), đổi kiểu giao diện + báo lại khi xong */
window.__vkGo=function(p){try{var r=window.next&&window.next.router;GAR=/\/garage(\/|$)/.test(p);var s=document.getElementById('vnut-sk-css');if(s)s.textContent=GAR?cg:c;sent=0;want=p;t0=Date.now();if(r&&r.push){r.push(p);setTimeout(chk,30)}else location.assign(p)}catch(x){location.assign(p)}}})();
/* z158: SKIN BANG — app gửi bộ màu bang → tô lên trình chỉnh skin trong khung (chỉ để XEM khủng long 3D: KHÔNG bấm Áp dụng, KHÔNG lưu).
   Lần đầu tô thì nhớ trạng thái cũ của trình chỉnh; app gửi null (rời mục Skin bang) → trả lại đúng như cũ. */
var PALT=0,PALS=null,PALZN=0,PALK=['body','markings','flank','underbelly','detail1','male_display','eyes','teeth','mouth','claws'];
/* ô 3D của Skin bang gần vuông → kéo camera ra xa (lăn chuột) cho thấy trọn con khủng long; rời mục thì kéo lại như cũ */
var PALCV=null;function palZoom(n){var cv=document.querySelector('canvas');if(!cv)return;if(cv!==PALCV){PALCV=cv;PALZN=0}var r=cv.getBoundingClientRect(),d=n-PALZN;for(var i=0;i<Math.abs(d);i++)cv.dispatchEvent(new WheelEvent('wheel',{bubbles:true,cancelable:true,deltaY:d>0?120:-120,deltaMode:0,clientX:r.left+r.width/2,clientY:r.top+r.height/2}));PALZN=n}
function palFit(tk){setTimeout(function(){if(tk!==PALT)return;var cv=document.querySelector('canvas');if(!cv||cv.clientWidth<50||cv.clientHeight<50)return;var a=cv.clientWidth/cv.clientHeight;palZoom(Math.max(0,Math.min(8,Math.round((2.2-a)*5))))},700)}
function palSetv(el,v){if(!el||String(el.value).toLowerCase()===String(v).toLowerCase())return;var d=Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,'value');d.set.call(el,v);el.dispatchEvent(new Event('input',{bubbles:true}));el.dispatchEvent(new Event('change',{bubbles:true}))}
function palSex(){var f=null,m=null;[].forEach.call(document.querySelectorAll('button'),function(b){var t=(b.textContent||'').trim();if(/^(cái|female)$/i.test(t))f=b;else if(/^(đực|male)$/i.test(t))m=b});if(!f||!m)return null;var on=function(b){return/\bbg-background\b/.test(b.className)};return{f:f,m:m,fem:on(f)&&!on(m)}}
function palCols(){var L=document.querySelectorAll('[data-slot=card]');for(var i=0;i<L.length;i++){var cs=L[i].querySelectorAll('input[type=color]');if(cs.length>=10)return cs}return document.querySelectorAll('input[type=color]')}
function palRead(){var tr=document.querySelector('button[role=combobox]'),cs=palCols(),ns=document.querySelectorAll('input[type=number]'),sx=palSex();if(!tr||cs.length<10||ns.length<3||!sx)return null;var c={};for(var i=0;i<10;i++)c[PALK[i]]=cs[i].value;return{sp:(tr.textContent||'').trim(),fem:sx.fem,c:c,v:+ns[0].value||0,p:+ns[1].value||0,t:+ns[2].value||0}}
function palPick(name,done){var tr=document.querySelector('button[role=combobox]');if(!tr||!name||(tr.textContent||'').trim().toLowerCase()===String(name).toLowerCase())return done();tr.dispatchEvent(new PointerEvent('pointerdown',{bubbles:true,cancelable:true,button:0,pointerType:'mouse'}));var n=0;(function w(){var os=document.querySelectorAll('[role=option]');if(!os.length&&n++<30)return setTimeout(w,30);var it=[].filter.call(os,function(o){return(o.textContent||'').trim().toLowerCase()===String(name).toLowerCase()})[0];if(!it){try{(document.activeElement||document.body).dispatchEvent(new KeyboardEvent('keydown',{key:'Escape',bubbles:true}))}catch(x){}return done()}it.dispatchEvent(new PointerEvent('pointerdown',{bubbles:true,cancelable:true,button:0,pointerType:'touch'}));it.dispatchEvent(new PointerEvent('pointerup',{bubbles:true,cancelable:true,button:0,pointerType:'touch'}));it.click();setTimeout(done,150)})()}
function palApply(p,tk){palPick(p.sp,function(){if(tk!==PALT)return;var sx=palSex();if(sx&&sx.fem!==!!p.fem)(p.fem?sx.f:sx.m).click();setTimeout(function(){if(tk!==PALT)return;var cs=palCols(),ns=document.querySelectorAll('input[type=number]');for(var i=0;i<10&&i<cs.length;i++){var v=p.c&&p.c[PALK[i]];if(/^#[0-9a-f]{6}$/i.test(v||''))palSetv(cs[i],v)}if(ns.length>=3){palSetv(ns[0],String(p.v|0));palSetv(ns[1],String(p.p|0));palSetv(ns[2],String(p.t|0))}if(p.zoom!==false)palFit(tk)},80)})}
window.__vkPal=function(p){var tk=++PALT;if(!/\/skin(\/|$)/.test(location.pathname)){if(!p)PALS=null;return}var n=0;(function w(){if(tk!==PALT)return;var cur=palRead();if(!cur){if(n++<120)setTimeout(w,80);return}if(!p){var s=PALS;PALS=null;if(PALZN)palZoom(0);if(s){s.zoom=false;palApply(s,tk)}return}if(!PALS)PALS=cur;palApply(p,tk)})()};
})();
`

var (
	skWnd, skCtrl, skView uintptr
	skBusy, skClassOK     bool
	skOn                  bool
	skRect                RECT
	skMode                = -1
	skModeAt              time.Time
)

// z52: mục Thông tin: nền ô 3D (#142529) thành trong suốt (khoá màu) → thấy chữ của app phía sau; mục Ngoại hình: đặc
func skKey() {
	if skWnd == 0 {
		return
	}
	if !skReady || (skMode == 1 && time.Now().Before(skHold)) { // z70 · z270: chờ 5 giây ở Skin bang: trang đang tải → khung trong suốt hẳn (không lộ trang web chưa sửa giao diện)
		// 14/12 (z192): trước đây ô 3D Skin bang (chế độ 1) bỏ qua bước này → lộ nguyên trang chỉnh skin đang tải (nhấp nháy "tab Ngoại hình")
		pSetLayeredWindowAttributes.Call(skWnd, 0, 0, 2)
	} else if skMode == 1 {
		pSetLayeredWindowAttributes.Call(skWnd, rgb(0x14, 0x25, 0x29), 0, 1) // LWA_COLORKEY
	} else {
		pSetLayeredWindowAttributes.Call(skWnd, 0, 255, 2) // LWA_ALPHA đặc
	}
}

// z70: khung kho / ngoại hình chỉ hiện khi trang đã vẽ xong kiểu app (trang báo "sk-ready"). Trong lúc chờ: khung trong suốt,
// app hiện chữ ĐANG MỞ… ở dưới. Quá 6 giây trang chưa báo thì vẫn cho hiện (không để trống mãi).
var (
	skReady    bool
	skReadySeq int
)

// skWatchReady: trang bắt đầu chuyển (mở kho, sang skin, đăng nhập xong quay lại…) → khung trong suốt tới khi trang mới báo xong.
// Trang Steam (đăng nhập) thì hiện ngay — người chơi phải thấy để đăng nhập.
func skWatchReady(view uintptr) {
	var tok [8]byte
	comCall(view, 7, newHandler(false, func(sender, args uintptr) uintptr { // add_NavigationStarting
		var p uintptr
		u := ""
		if int32(comCall(args, 3, uintptr(unsafe.Pointer(&p)))) >= 0 && p != 0 {
			u = strings.ToLower(wstrFree(p))
		}
		if skIsIPPage(u) { // z77: không tính bảng lỗi dựng sẵn của app (data: / about:)
			skNotReady(u)
		} else {
			skSetReady("trang ngoài")
		}
		return 0
	}), uintptr(unsafe.Pointer(&tok[0])))
}

func skNotReady(why string) {
	logf("khung IslePilot: chờ trang (%s) lúc %s", why, time.Now().Format("15:04:05.000"))
	skReady = false
	skKey()
	skReadySeq++
	skViewSeq++ // z268
	seq := skReadySeq
	go func() {
		time.Sleep(6 * time.Second)
		onUI(func() {
			if skReadySeq == seq && !skReady {
				logf("khung IslePilot: trang chưa báo xong sau 6 giây (%s) → vẫn hiện", why)
				skReady = true
				skKey()
			}
		})
	}()
}

// skPreload: z70 — mở app xong thì tải sẵn trang KHO (khung ẩn) → lần đầu bấm KHO là hiện ngay, không chờ trang tải.
// Chỉ tải 1 trang 1 lần mỗi lần mở app (như mở trang web bình thường) → không thêm tải đều đặn cho trang kho / server.
func skPreload() {
	onUI(func() {
		if skWnd != 0 || skBusy || wvEnv == 0 {
			return
		}
		app := findAppWindow()
		if app == 0 {
			return
		}
		skMode = 2
		skOn = false
		skRect = skParkRect() // z76: đúng cỡ khung thật (lần trước) → trang kho xếp sẵn đúng cỡ
		logf("kho: tải sẵn trang kho (ẩn) → lần đầu mở là hiện ngay")
		skCreate(app)
	})
}

var skViewSeq int
var skHold time.Time // z270

// skReveal: z268 — trang đã đúng kiểu → cho khung hiện
func skReveal() {
	skReady = true
	skKey()
	skOptPush()
}

func skSetReady(kind string) {
	if !skReady {
		logf("khung IslePilot: trang đã sẵn sàng (%s) lúc %s", kind, time.Now().Format("15:04:05.000"))
	}
	if kind == "skin" && skMode == 1 && skPal != "" { // z158: trang chỉnh skin vừa vẽ xong → tô lại bộ màu bang (14/12: tô TRƯỚC khi hiện khung)
		skPalPush()
	}
	// z267/z268 (15/12, chủ server: mở Skin bang thấy bảng chọn màu rồi mới ra khủng long): khung tải sẵn trang KHO nên mỗi lần trang tải lại,
	// đoạn mã gắn lúc tạo khung đặt lại kiểu "kho" → trang skin hiện đủ bảng chỉnh. Trang vừa xong → đặt lại đúng kiểu đang xem; trang tự kiểm
	// (sau 2 khung hình) rồi báo "sk-view|…" → lúc đó mới hiện khung. Quá 2 giây không báo thì vẫn hiện (ghi nhật ký).
	if kind == "skin" && skMode >= 0 {
		skApplyMode()
		skViewSeq++
		vs := skViewSeq
		if skMode == 1 {
			skExec("try{var d=document.documentElement;if(d.getAttribute('data-vnut')!=='view'){d.setAttribute('data-vnut','view');window.dispatchEvent(new Event('resize'))}try{mark()}catch(x){}var n=0,f=function(){var rc=document.querySelector('.vnut-rc'),cv=document.querySelector('.vnut-vc canvas'),rv=rc?getComputedStyle(rc).display!=='none':false,ok=d.getAttribute('data-vnut')==='view'&&!!cv&&!rv;if(ok||++n>40){window.chrome.webview.postMessage('sk-view|" + strconv.Itoa(vs) + "|'+(ok?'ok':'het')+'|'+d.getAttribute('data-vnut')+'|'+(cv?1:0)+'|'+(rv?1:0))}else requestAnimationFrame(f)};requestAnimationFrame(function(){requestAnimationFrame(f)})}catch(e){}")
		}
		go func() {
			wait := 250 * time.Millisecond
			if skMode == 1 {
				wait = 2 * time.Second
			}
			time.Sleep(wait)
			onUI(func() {
				if skViewSeq == vs && !skReady {
					if wait > time.Second {
						logf("khung IslePilot: ô 3D Skin bang chưa báo đúng kiểu sau 2 giây → vẫn hiện")
					}
					skReveal()
				}
			})
		}()
		return
	}
	skReady = true
	skKey()
	if kind == "skin" {
		skOptPush()
	}
}

// z158: SKIN BANG — khủng long 3D của IslePilot (khung ô 3D, chế độ 1) mang bộ màu bang. App gửi {sp, fem, c:{10 vùng}, v, p, t};
// rời mục Skin bang (khung đổi sang kho / ngoại hình) → trình chỉnh skin trả lại như cũ. Chỉ đổi phần XEM trên trang, không áp vào game.
var skPal string

var reSkPalHex = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
var reSkPalSp = regexp.MustCompile(`^[A-Za-z][A-Za-z ]{0,39}$`)

func skPalSet(js string) {
	var in struct {
		Sp      string            `json:"sp"`
		Fem     bool              `json:"fem"`
		C       map[string]string `json:"c"`
		V, P, T int
	}
	out := ""
	if strings.TrimSpace(js) != "" && js != "null" && json.Unmarshal([]byte(js), &in) == nil { // làm sạch trước khi đưa vào trang
		c := map[string]string{}
		for _, k := range []string{"body", "markings", "flank", "underbelly", "detail1", "male_display", "eyes", "teeth", "mouth", "claws"} {
			if v := in.C[k]; reSkPalHex.MatchString(v) {
				c[k] = strings.ToLower(v)
			}
		}
		if !reSkPalSp.MatchString(in.Sp) {
			in.Sp = ""
		}
		cl := func(n, hi int) int {
			if n < 0 {
				return 0
			}
			if n > hi {
				return hi
			}
			return n
		}
		b, _ := json.Marshal(map[string]any{"sp": in.Sp, "fem": in.Fem, "c": c, "v": cl(in.V, 20), "p": cl(in.P, 5), "t": cl(in.T, 20)})
		out = string(b)
	}
	onUI(func() {
		if out == skPal {
			return
		}
		skPal = out
		skPalPush()
	})
}

func skPalPush() {
	if skView == 0 {
		return
	}
	if skPal == "" || skMode != 1 {
		skExec("window.__vkPal&&window.__vkPal(null)")
		return
	}
	skExec("window.__vkPal&&window.__vkPal(" + skPal + ")")
}

// z160 (14/12 00:12, chủ server): Giới tính · Vùng phai màu · Biến thể · Hoạ tiết · Nhập mã skin · Chủ đề trong mục NGOẠI HÌNH chỉ hiện
// cho người có gói Skin Nâng Cao hoặc gói Cao Cấp + Battle Pass (999k). App gửi "opt":1 kèm vị trí khung; chưa biết / không có → ẩn.
var skOptV = -1

func skOptPush() {
	js := "window.__vkOpt&&window.__vkOpt(0)"
	if skOptV == 1 {
		js = "window.__vkOpt&&window.__vkOpt(1)"
	}
	skExec(js)
	sk2Exec(js)
}

// z162 (14/12 00:16, chủ server): áp skin chỉ trong app — trang IslePilot gửi trạng thái trình chỉnh {sp, fem, c:{10 vùng}, v, p, t}
// (chuỗi từ trang web → lọc kỹ, chỉ giữ đúng các trường), app chuyển cho bảng của app → Trạm /v1/ipskin (áp bằng quyền admin).
func skIpApply(js string) {
	if len(js) > 12000 {
		return
	}
	var wrap struct {
		R json.RawMessage `json:"r"`
		X json.RawMessage `json:"x"`
	}
	if json.Unmarshal([]byte(js), &wrap) != nil {
		return
	}
	var in struct {
		Sp  string            `json:"sp"`
		Fem bool              `json:"fem"`
		C   map[string]string `json:"c"`
		V   float64           `json:"v"`
		P   float64           `json:"p"`
		T   float64           `json:"t"`
	}
	json.Unmarshal(wrap.R, &in)
	keys := []string{"body", "markings", "flank", "underbelly", "detail1", "male_display", "eyes", "teeth", "mouth", "claws"}
	cl := func(v float64, hi int) int {
		n := int(math.Round(v))
		if n < 0 {
			n = 0
		}
		if n > hi {
			n = hi
		}
		return n
	}
	c01 := func(raw json.RawMessage) []float64 { // màu tuyến tính [r,g,b,1], mỗi số 0–1
		var a []float64
		if json.Unmarshal(raw, &a) != nil || len(a) < 3 {
			return nil
		}
		o := make([]float64, 4)
		for i := 0; i < 3; i++ {
			v := a[i]
			if math.IsNaN(v) || v < 0 {
				v = 0
			}
			if v > 1 {
				v = 1
			}
			o[i] = math.Round(v*1e6) / 1e6
		}
		o[3] = 1
		return o
	}
	out := map[string]any{}
	sp := strings.TrimSpace(in.Sp)
	if !reSkPalSp.MatchString(sp) {
		sp = ""
	}
	out["sp"], out["fem"] = sp, in.Fem
	c := map[string]string{}
	for _, k := range keys {
		if v := in.C[k]; reSkPalHex.MatchString(v) {
			c[k] = strings.ToLower(v)
		}
	}
	out["c"] = c
	out["v"], out["p"], out["t"] = cl(in.V, 20), cl(in.P, 5), cl(in.T, 20)
	// bản xuất JSON của trình chỉnh IslePilot (đúng định dạng Trạm gửi đi): loài, 10 màu tuyến tính, Vùng phai màu (anim)
	var x map[string]json.RawMessage
	if len(wrap.X) > 4 && json.Unmarshal(wrap.X, &x) == nil {
		var cls string
		if json.Unmarshal(x["class"], &cls) == nil && reSkCls.MatchString(cls) {
			out["cls"] = cls
		}
		var f float64
		if json.Unmarshal(x["variation"], &f) == nil {
			out["v"] = cl(f, 20)
		}
		if json.Unmarshal(x["pattern"], &f) == nil {
			out["p"] = cl(f, 5)
		}
		if json.Unmarshal(x["theme"], &f) == nil {
			out["t"] = cl(f, 20)
		}
		lc := map[string][]float64{}
		for _, k := range keys {
			if v := c01(x[k]); v != nil {
				lc[k] = v
			}
		}
		if len(lc) == len(keys) {
			out["lc"] = lc
		}
		var an struct {
			Channel  string          `json:"channel"`
			A        json.RawMessage `json:"a"`
			B        json.RawMessage `json:"b"`
			PeriodMs float64         `json:"periodMs"`
		}
		if raw, ok := x["anim"]; ok && json.Unmarshal(raw, &an) == nil && reSkAnim.MatchString(an.Channel) {
			if a, b := c01(an.A), c01(an.B); a != nil && b != nil {
				pm := int(math.Round(an.PeriodMs))
				if pm < 200 {
					pm = 2000
				}
				if pm > 20000 {
					pm = 20000
				}
				out["anim"] = map[string]any{"channel": an.Channel, "a": a, "b": b, "periodMs": pm}
			}
		}
	}
	b, err := json.Marshal(out)
	if err != nil {
		return
	}
	logf("skin: bấm Áp dụng trong game (app) → Trạm (%s, xuất JSON=%v, phai màu=%v)", sp, out["lc"] != nil, out["anim"] != nil)
	go evalApp("window.__vnutIpApply&&window.__vnutIpApply(" + string(b) + ")")
}

var reSkCls = regexp.MustCompile(`^BP_[A-Za-z0-9]{2,40}_C$`)
var reSkAnim = regexp.MustCompile(`^(body|markings|flank|underbelly|detail|display|eyes|teeth|mouth|claws)$`)

// z162: kết quả áp skin từ Trạm (bảng của app gửi lại) → báo dưới nút trên trang; áp xong thì đóng app về game như trước
func skIpApplyRes(js string) {
	var in struct {
		Ok bool   `json:"ok"`
		M  string `json:"m"`
	}
	if json.Unmarshal([]byte(js), &in) != nil {
		return
	}
	m := strings.TrimSpace(in.M)
	if r := []rune(m); len(r) > 200 {
		m = string(r[:200])
	}
	mb, _ := json.Marshal(m)
	ok := "false"
	if in.Ok {
		ok = "true"
	}
	call := "window.__vkApplyRes&&window.__vkApplyRes(" + ok + "," + string(mb) + ")"
	logf("skin: Trạm trả lời áp skin: ok=%v %s", in.Ok, m)
	onUI(func() {
		skExec(call)
		sk2Exec(call)
	})
	if in.Ok {
		go func() {
			time.Sleep(900 * time.Millisecond)
			if tabIsOn() {
				tabCloseBoth()
			}
		}()
	}
}

// skNoPermPrompt: z163 (14/12 00:27, chủ server) — trong app hiện hộp "islepilot.eu wants to: See text and images copied to the clipboard".
// Khung IslePilot không cần quyền gì (đọc bộ nhớ tạm, thông báo, micro, vị trí…) → mọi lần xin quyền đều từ chối ngay, không hỏi người chơi.
// Dán mã skin bằng Ctrl+V vẫn dùng được (dán bằng phím không cần quyền này).
func skNoPermPrompt(view uintptr) {
	var tok [8]byte
	comCall(view, 23, newHandler(false, func(sender, args uintptr) uintptr { // add_PermissionRequested
		var kind int32
		comCall(args, 4, uintptr(unsafe.Pointer(&kind))) // get_PermissionKind
		comCall(args, 7, 2)                              // put_State(DENY)
		logf("khung IslePilot: trang xin quyền %d → từ chối (không hiện hộp hỏi)", kind)
		return 0
	}), uintptr(unsafe.Pointer(&tok[0])))
}

// z44: 0 = trang chỉnh skin (bỏ menu), 1 = chỉ ô 3D
func skApplyMode() {
	if skView == 0 || skMode < 0 {
		return
	}
	m := "full"
	if skMode == 1 {
		m = "view"
	} else if skMode == 2 {
		m = "kho"
	}
	// 11/12: chỉ báo "resize" khi đổi kiểu hiển thị thật — trước đây báo mỗi 3 giây làm ô chọn LOÀI của IslePilot tự đóng (không chọn được loài)
	js := "try{localStorage.setItem('vnut3dmode','" + m + "');var d=document.documentElement;if(d.getAttribute('data-vnut')!=='" + m + "'){d.setAttribute('data-vnut','" + m + "');window.dispatchEvent(new Event('resize'))}}catch(e){}"
	skModeAt = time.Now()
	skKey()
	comCall(skView, 29, uintptr(unsafe.Pointer(u16(js))), newHandler(true, func(a, b uintptr) uintptr { return 0 })) // ExecuteScript
}

func skProc(h, m, wp, lp uintptr) uintptr {
	if m == 0x0005 { // WM_SIZE
		if h == sk2Wnd && sk2Wnd != 0 {
			sk2Resize()
		} else {
			skResize()
		}
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(h, m, wp, lp)
	return r
}

func skResize() {
	if skCtrl == 0 || skWnd == 0 {
		return
	}
	var r RECT
	pGetClientRect.Call(skWnd, uintptr(unsafe.Pointer(&r)))
	comCall(skCtrl, 6, uintptr(unsafe.Pointer(&r))) // put_Bounds
}

// skHideNow: ẩn ngay khung IslePilot (gọi trên luồng giao diện) — app vừa ẩn
// z206 (14/12 17:50, chủ server): đang ở mục Skin bang bấm Back của game → app ẩn ngay nhưng khung khủng long 3D (cửa sổ riêng)
// còn hiện thêm ~1 giây: khung chỉ ẩn khi tabToggle chạy tới skHideNow (sau lúc chờ chống bấm đúp + hàng đợi giao diện), trong lúc đó
// trang vẫn báo "đang mở" (250 ms / lần) nên khung còn được giữ. Giờ: lúc app bị che là ẩn khung ngay (không chờ luồng giao diện)
// và chặn mọi lệnh hiện khung tới khi app mở lại.
var skGone atomic.Bool

var skGoneAt, skDbgAt time.Time // z282

func skHideFast() {
	skGone.Store(true)
	skGoneAt = time.Now()
	if skWnd != 0 {
		pShowWindowAsync.Call(skWnd, SW_HIDE)
	}
	if sk2Wnd != 0 {
		pShowWindowAsync.Call(sk2Wnd, SW_HIDE)
	}
	onUI(skHideNow)
}

func skHideNow() {
	skOn = false
	skParked = false
	if skWnd != 0 {
		pShowWindow.Call(skWnd, SW_HIDE)
		skExec("window.__vkPark=1")
	}
	sk2Hide()
}

// z72: CẤT KHUNG KHO RA NGOÀI MÀN HÌNH (thay vì ẩn hẳn) trong lúc app đang mở mà người chơi xem mục khác.
// Ẩn hẳn (SW_HIDE) làm trang kho ngừng vẽ → mở lại mục KHO phải chờ trang vẽ lại các ô 3D (thấy trống / khựng ~0,5–1 giây).
// Cất ra ngoài màn hình + trong suốt → trang vẫn vẽ sẵn, bấm KHO là hiện ngay. Đóng app (TAB) thì mới ẩn hẳn (không tốn card đồ hoạ
// lúc đang chơi). Chỉ làm với trang KHO (trang NGOẠI HÌNH là cảnh 3D lớn, để chạy ngầm sẽ nặng).
var skParked bool

func skParkNow() {
	if skWnd == 0 || skParked {
		return
	}
	w, h := skFrameSize() // z76: cỡ khung thật lần gần nhất
	pSetLayeredWindowAttributes.Call(skWnd, 0, 0, 2) // trong suốt hẳn
	// z78: KHÔNG đổi thứ tự lớp (trước đây đặt HWND_BOTTOM): khung là cửa sổ con-thuộc của app, Windows kéo luôn cửa sổ app xuống dưới
	// cùng theo → app tụt ra sau game, người chơi rời mục Kho / Ngoại hình là app BIẾN MẤT (chỉ còn bảng TAB của game). Khung đã nằm
	// ngoài màn hình + trong suốt nên nằm lớp nào cũng được.
	setPos(skWnd, 0, -30000, -30000, w, h, SWP_NOZORDER|SWP_NOACTIVATE|SWP_SHOWWINDOW)
	skParked = true
	skParkSlow(skExec, func() bool { return skParked && !skOn })
}

// skPrewarm: vừa mở app (TAB) → trang kho đã tải sẵn thì cho vẽ sẵn ngoài màn hình, lát nữa bấm KHO là hiện ngay
func skPrewarm() {
	skNetRetry() // z77: lần trước mạng chặn / trang kho chưa trả lời → mở app thì tự thử lại
	if sk2Wnd != 0 && sk2View != 0 && !sk2On && sk2Loaded && !sk2Bad { // z75: khung ngoại hình riêng cũng vẽ sẵn ngoài màn hình
		if sk2Err {
			sk2Reload("tải lại sau lỗi mạng")
		}
		sk2Park()
	}
	if skWnd != 0 && skView != 0 && !skOn && skMode == 2 && skReady {
		skParkNow()
		// làm mới danh sách kho lúc khung còn ngoài màn hình (người chơi không thấy trang đổi). 7.9.249: 3 phút / lần (trước 45 giây) —
		// kho chỉ đổi khi cất / lấy ra / nhận quà / mua khủng long, mà các việc đó đều tự làm mới ngay (ipgarref) → không cần tải lại trang kho
		// mỗi lần bấm TAB. 100 người chơi bấm TAB liên tục: tối đa 0,55 lượt tải trang / giây (trước 2,2), thực tế thấp hơn nhiều.
		if time.Since(skGarRefAt) > 3*time.Minute {
			skGarRefresh()
		}
	}
}

// skinWinSet: trang báo mục Ngoại hình đang hiện hay không + vị trí khung (điểm CSS, kèm tỉ lệ màn hình)
var skLastSet string // lần báo gần nhất của app (khung ngoại hình riêng hỏng → xét lại ngay)

func skinWinSet(js string) {
	skLastSet = js
	var v struct {
		On            bool
		X, Y, W, H, D float64
	}
	// z66: "cut" = các lỗ khoét [x,y,w,h] (điểm CSS, tính từ góc khung) chỗ bảng nổi của app đè lên → đọc riêng, phần còn lại là số
	var rr map[string]json.RawMessage
	if json.Unmarshal([]byte(js), &rr) != nil {
		return
	}
	raw := map[string]float64{}
	for k, b := range rr {
		var f float64
		if json.Unmarshal(b, &f) == nil {
			raw[k] = f
		}
	}
	var cuts [][]float64 // [x,y,w,h] hoặc [x,y,w,h,1] (1 = khoét theo dáng hình cô trợ lý)
	if b, ok := rr["cut"]; ok {
		json.Unmarshal(b, &cuts)
	}
	v.On = raw["on"] > 0
	v.X, v.Y, v.W, v.H, v.D = raw["x"], raw["y"], raw["w"], raw["h"], raw["d"]
	opt := 0
	if raw["opt"] > 0 {
		opt = 1
	}
	if v.D <= 0 {
		v.D = 1
	}
	onUI(func() {
		if opt != skOptV { // z160: có / mất gói Skin Nâng Cao · Cao Cấp → hiện / ẩn các ô tuỳ chọn trong mục Ngoại hình
			skOptV = opt
			skOptPush()
		}
		app := findAppWindow()
		ovMu.Lock()
		if skGone.Load() && !appHidden && tabIsOn() && time.Since(skGoneAt) > 1500*time.Millisecond { // z282 (15/12, chủ server: Skin Studio kẹt "ĐANG MỞ…" tới khi bấm TAB 2 lần): app đã hiện lại bằng đường khác (vào lại server, quay lại sau khi nhường chỗ…) → bỏ chặn
			skGone.Store(false)
			logf("khung trang web: app đã hiện lại → bỏ chặn hiện khung")
		}
		hid := appHidden || skGone.Load() // z206: app vừa bị che (Back / TAB) → không hiện lại khung
		ovMu.Unlock()
		if v.On && (hid || app == 0) && time.Since(skDbgAt) > 5*time.Second { // z282: ghi lý do khung không hiện (5 giây / lần)
			skDbgAt = time.Now()
			logf("khung trang web: mục đang mở nhưng không hiện khung — appHidden=%v skGone=%v app=%v tab=%v", appHidden, skGone.Load(), app != 0, tabIsOn())
		}
		if !v.On || hid || app == 0 || v.W < 50 || v.H < 50 { // 11/12: app đang ẩn (đã bấm TAB đóng) → không bao giờ hiện khung IslePilot
			if !hid && app != 0 && tabIsOn() { // z75: app vẫn mở → khung ngoại hình riêng cất ngoài màn hình (bấm lại là hiện ngay)
				sk2Park()
			} else {
				sk2Hide()
			}
			skOn = false
			if skWnd != 0 {
				if !hid && app != 0 && tabIsOn() && skMode == 2 && skReady { // z72: app đang mở, xem mục khác → cất khung kho ra ngoài màn hình (vẽ sẵn)
					skParkNow()
				} else {
					pShowWindow.Call(skWnd, SW_HIDE)
					skParked = false
				}
			}
			return
		}
		pt := struct{ X, Y int32 }{int32(math.Round(v.X * v.D)), int32(math.Round(v.Y * v.D))}
		pClientToScreen.Call(app, uintptr(unsafe.Pointer(&pt)))
		nr := RECT{pt.X, pt.Y, pt.X + int32(math.Round(v.W*v.D)), pt.Y + int32(math.Round(v.H*v.D))}
		skNoteSize(nr) // z76: nhớ cỡ khung thật → khung đang cất / tải sẵn đổi cỡ theo
		if int(raw["m"]) == 0 && sk2Use() { // z74: mục NGOẠI HÌNH có cửa sổ riêng (tải sẵn) → hiện ngay, khung kho cất đi
			skCutFrom(cuts, v.D)
			if skWnd != 0 && skOn {
				skOn = false
				if tabIsOn() && skMode == 2 && skReady {
					skParkNow()
				} else {
					pShowWindow.Call(skWnd, SW_HIDE)
					skParked = false
				}
			}
			sk2Show(nr)
			return
		}
		if int(raw["m"]) == 0 && time.Since(skDbgAt) > 5*time.Second { // z282: Skin Studio không dùng được khung riêng → ghi lý do
			skDbgAt = time.Now()
			logf("khung trang web: Skin Studio dùng khung kho — đăng nhập=%q tay=%v trangSteam=%v khungRiêng=%v tảiXong=%v lỗi=%v trang=%s", skAuth.st, skAuth.manual, skAuth.onSteam, sk2View != 0, sk2Loaded, sk2Bad, skLastURL)
		}
		sk2Park()
		skRect = nr
		// z73: KHÔNG tải lại danh sách kho lúc vừa bấm KHO nữa (đôi khi trang tải lại cả trang → thấy "ĐANG MỞ…" ~1 giây mỗi lần mở).
		// Danh sách được làm mới lúc mở app (TAB, khung kho đang cất ngoài màn hình — skPrewarm) và ngay sau khi cất / lấy ra.
		if !skOn {
			logf("khung IslePilot: hiện (%s) lúc %s", map[bool]string{true: "kho", false: "ngoại hình"}[int(raw["m"]) == 2], time.Now().Format("15:04:05.000"))
			skExec("window.__vkWake&&window.__vkWake()") // z75: trang đang vẽ chậm (cất / ẩn) → vẽ lại bình thường ngay
			if int(raw["m"]) == 2 {
				skAuthRetryOpen() // z120: đang chờ đăng nhập tay → mở kho là tự đăng nhập lại
			}
		}
		if skParked { // z72: đang cất ngoài màn hình → đưa về chỗ, trả độ trong suốt theo trạng thái trang
			skParked = false
			defer skKey()
		}
		skCutFrom(cuts, v.D)
		if nm := int(raw["m"]); nm == 1 && (!skOn || skMode != 1) { // z270 (15/12, chủ server): mở Skin bang → giữ chữ "đang tải hình ảnh khủng long" 5 giây rồi mới hiện 3D
			skHold = time.Now().Add(5 * time.Second)
			hs := skHold
			defer skKey()
			go func() {
				time.Sleep(5*time.Second + 50*time.Millisecond)
				onUI(func() {
					if skHold == hs {
						skKey()
					}
				})
			}()
		}
		skOn = true
		if nm := int(raw["m"]); nm != skMode || time.Since(skModeAt) > 600*time.Millisecond {
			chg := nm != skMode
			skMode = nm
			if chg && nm == 1 && skAuth.onSteam { // đang chờ đăng nhập Steam tay mà chuyển sang ô 3D nhỏ → về trang IslePilot
				skAuth.onSteam = false
				skNav(skURL)
			}
			// z58: kho ↔ skin: đang ở trang IslePilot khác loại thì chuyển (trang đăng nhập Steam / OpenID thì để yên)
			if lu := strings.ToLower(skLastURL); skView != 0 && skIsIPPage(lu) {
				onGar := strings.Contains(lu, "/garage")
				if (nm == 2) != onGar {
					skNotReady("đổi kho / ngoại hình")
					// z73: chuyển trang ngay trong trang web (không tải lại cả trang) — trang báo sk-ready khi đã vẽ xong
					p := skPath
					if nm == 2 {
						p = skGarPath
					}
					skLastURL = "https://islepilot.eu" + p
					skExec("window.__vkGo?window.__vkGo(" + jsStr(p) + "):location.assign(" + jsStr(skLastURL) + ")")
				}
			}
			skApplyMode()
			if chg { // z158: vào ô 3D Skin bang → tô bộ màu bang · rời ra → trình chỉnh skin trả lại như cũ
				skPalPush()
			}
			if chg && skWnd != 0 { // đổi kiểu hiển thị: ẩn khung 0,35 giây cho trang kịp đổi rồi mới hiện (không thấy trang cũ)
				pShowWindow.Call(skWnd, SW_HIDE)
				go func() {
					time.Sleep(350 * time.Millisecond)
					onUI(func() {
						if skOn && skWnd != 0 {
							r := skRect
							skPos(r, 0)
						}
					})
				}()
				return
			}
		}
		if skWnd == 0 {
			skCreate(app)
			return
		}
		skPos(skRect, 0)
	})
}

// skPos: đặt khung IslePilot (kho / ngoại hình) đúng chỗ. z60: app đang nhường chỗ cho cửa sổ khác (người chơi bấm sang app
// khác) → khung thôi "luôn nằm trên", nằm ngay trên app — trước đây khung vẫn nổi trên cùng, đè lên app người chơi đang xem.
func skPos(r RECT, extra uintptr) {
	if skWnd == 0 {
		return
	}
	skPosW(skWnd, r, extra)
	skApplyCut(r)
}

// skPosW: đặt một khung (kho hoặc ngoại hình — z74 mỗi trang một cửa sổ riêng) đúng chỗ + đúng lớp (theo app)
func skPosW(w uintptr, r RECT, extra uintptr) {
	after, fl := uintptr(HWND_TOPMOST), uintptr(SWP_NOACTIVATE|SWP_SHOWWINDOW)|extra
	if tabYielded.Load() {
		if ex, _, _ := pGetWindowLongPtrW.Call(w, ^uintptr(19)); ex&WS_EX_TOPMOST != 0 {
			setPos(w, HWND_NOTOPMOST, 0, 0, 0, 0, SWP_NOMOVE|SWP_NOSIZE|SWP_NOACTIVATE)
		}
		after = 0 // HWND_TOP: trên cùng nhóm cửa sổ thường
		if app := findAppWindow(); app != 0 {
			prev, _, _ := pGetWindow.Call(app, 3) // GW_HWNDPREV: cửa sổ ngay trên app
			if prev == w {
				fl |= SWP_NOZORDER
			} else if prev != 0 {
				if px, _, _ := pGetWindowLongPtrW.Call(prev, ^uintptr(19)); px&WS_EX_TOPMOST == 0 {
					after = prev // nằm ngay dưới cửa sổ đang đè lên app = ngay trên app
				}
			}
		}
	}
	setPos(w, after, r.Left, r.Top, r.Right-r.Left, r.Bottom-r.Top, fl)
}

// z66: khoét lỗ trên cửa sổ khung (kho / ngoại hình) đúng chỗ bảng nổi của app (TRỢ LÝ AI F4, menu HỒ SƠ…) đang mở
// → bảng của app hiện nằm TRÊN khung; khung giữ nguyên cỡ, trang bên trong không vẽ lại. Hết bảng → bỏ lỗ.
// skCutFrom: đổi danh sách lỗ (điểm CSS) ra điểm màn hình
func skCutFrom(cuts [][]float64, d float64) {
	skCutWant = skCutWant[:0]
	for _, c := range cuts {
		if len(c) < 4 {
			continue
		}
		x0, y0 := int32(math.Floor(c[0]*d)), int32(math.Floor(c[1]*d))
		x1, y1 := int32(math.Ceil((c[0]+c[2])*d)), int32(math.Ceil((c[1]+c[3])*d))
		if x1 > x0 && y1 > y0 {
			skCutWant = append(skCutWant, skCutT{RECT{x0, y0, x1, y1}, len(c) > 4 && c[4] == 1})
		}
	}
}

type skCutT struct {
	r   RECT
	fig bool // khoét theo dáng hình cô trợ lý (ảnh trong suốt), không phải cả ô chữ nhật
}

var (
	skCutWant []skCutT
	skCutKey  string
)

var pOffsetRgn = syscall.NewLazyDLL("gdi32.dll").NewProc("OffsetRgn")

// skFigRgn: vùng dáng hình cô trợ lý (theo độ trong suốt của ảnh) cỡ w×h, góc trên trái ở (0,0) — nhớ theo cỡ
var skFigRgnC = map[[2]int32]uintptr{}

func skFigRgn(w, h int32) uintptr {
	if r, ok := skFigRgnC[[2]int32{w, h}]; ok {
		return r
	}
	im := aiAvatarImg()
	if im == nil || w <= 0 || h <= 0 {
		return 0
	}
	b := im.Bounds()
	sw, sh := int32(b.Dx()), int32(b.Dy())
	rg, _, _ := pCreateRectRgn.Call(0, 0, 0, 0)
	for y := int32(0); y < h; y++ {
		sy := b.Min.Y + int(y*sh/h)
		x := int32(0)
		for x < w {
			for x < w {
				if _, _, _, a := im.At(b.Min.X+int(x*sw/w), sy).RGBA(); a > 0x3000 {
					break
				}
				x++
			}
			x0 := x
			for x < w {
				if _, _, _, a := im.At(b.Min.X+int(x*sw/w), sy).RGBA(); a <= 0x3000 {
					break
				}
				x++
			}
			if x > x0 {
				run, _, _ := pCreateRectRgn.Call(uintptr(x0), uintptr(y), uintptr(x), uintptr(y+1))
				pCombineRgnCv.Call(rg, rg, run, 2) // RGN_OR
				pDeleteObject.Call(run)
			}
		}
	}
	if len(skFigRgnC) > 8 {
		for k, v := range skFigRgnC {
			pDeleteObject.Call(v)
			delete(skFigRgnC, k)
		}
	}
	skFigRgnC[[2]int32{w, h}] = rg
	return rg
}

func skApplyCut(r RECT) {
	if skWnd == 0 {
		return
	}
	skApplyCutW(skWnd, r, &skCutKey)
}

func skApplyCutW(wnd uintptr, r RECT, ck *string) {
	w, h := r.Right-r.Left, r.Bottom-r.Top
	key := ""
	if len(skCutWant) > 0 {
		key = fmt.Sprint(w, h, skCutWant)
	}
	if key == *ck {
		return
	}
	*ck = key
	if key == "" {
		pSetWindowRgn.Call(wnd, 0, 1)
		return
	}
	full, _, _ := pCreateRectRgn.Call(0, 0, uintptr(w), uintptr(h))
	for _, c := range skCutWant {
		if c.fig {
			if fr := skFigRgn(c.r.Right-c.r.Left, c.r.Bottom-c.r.Top); fr != 0 {
				tmp, _, _ := pCreateRectRgn.Call(0, 0, 0, 0)
				pCombineRgnCv.Call(tmp, fr, 0, 5) // RGN_COPY
				pOffsetRgn.Call(tmp, uintptr(c.r.Left), uintptr(c.r.Top))
				pCombineRgnCv.Call(full, full, tmp, 4) // RGN_DIFF
				pDeleteObject.Call(tmp)
			}
			continue
		}
		hr, _, _ := pCreateRectRgn.Call(uintptr(c.r.Left), uintptr(c.r.Top), uintptr(c.r.Right), uintptr(c.r.Bottom))
		pCombineRgnCv.Call(full, full, hr, 4) // RGN_DIFF
		pDeleteObject.Call(hr)
	}
	pSetWindowRgn.Call(wnd, full, 1) // Windows giữ vùng này
}

// skFollowZ: app vừa nhường chỗ / vừa quay lại → khung IslePilot theo ngay (không chờ trang báo lại sau 3 giây)
func skFollowZ() {
	onUI(func() {
		if skOn && skWnd != 0 {
			skPos(skRect, SWP_NOMOVE|SWP_NOSIZE)
		}
		if sk2On && sk2Wnd != 0 {
			skPosW(sk2Wnd, sk2Rect, SWP_NOMOVE|SWP_NOSIZE)
		}
	})
}

func skRegClass() {
	if !skClassOK {
		bg, _, _ := pCreateSolidBrush.Call(rgb(0x13, 0x23, 0x26)) // z70: cùng màu nền trang kho (không loé ô màu khác lúc mới hiện)
		wc := WNDCLASSEX{Size: uint32(unsafe.Sizeof(WNDCLASSEX{})), WndProc: syscall.NewCallback(skProc), Instance: hInst, ClassName: u16("VNUTSkin"), Background: bg}
		pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		skClassOK = true
	}
}

func skCreate(owner uintptr) { // trên luồng giao diện
	if skBusy || wvEnv == 0 {
		return
	}
	skRegClass()
	r := skRect
	skWnd, _, _ = pCreateWindowExW.Call(WS_EX_TOOLWINDOW|WS_EX_LAYERED, uintptr(unsafe.Pointer(u16("VNUTSkin"))), uintptr(unsafe.Pointer(u16("Ngoại hình khủng long"))),
		WS_POPUP, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), owner, 0, hInst, 0)
	if skWnd == 0 {
		return
	}
	skReady = false
	skKey()
	if skOn {
		skPos(r, 0)
	} // z78: tải sẵn (chưa hiện) thì KHÔNG đưa khung lên lớp trên cùng — đổi lớp khung sẽ kéo theo cả cửa sổ app (đang cất sau game)
	skBusy = true
	hwnd := skWnd
	done := newHandler(true, func(hr, ctrl uintptr) uintptr {
		skBusy = false
		if hrErr(hr, "skin controller") != nil || ctrl == 0 || skWnd != hwnd {
			return 0
		}
		comCall(ctrl, 1)
		skCtrl = ctrl
		{ // z70: nền mặc định của khung = màu nền trang kho (trước đây trắng / xanh navy loé lên lúc trang chưa vẽ)
			iid := [16]byte{0x3e, 0x90, 0x79, 0xc9, 0xca, 0xd4, 0x28, 0x42, 0x92, 0xeb, 0x47, 0xee, 0x3f, 0xa9, 0x6e, 0xab}
			var c2 uintptr
			if hr := comCall(ctrl, 0, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&c2))); int32(hr) >= 0 && c2 != 0 {
				comCall(c2, 27, uintptr(0xFF|0x13<<8|0x23<<16|0x26<<24))
				comCall(c2, 2)
			}
		}
		comCall(ctrl, 4, 1) // put_IsVisible
		skResize()
		var view uintptr
		comCall(ctrl, 25, uintptr(unsafe.Pointer(&view)))
		if view == 0 {
			return 0
		}
		skView = view
		wvNoStatus(view) // z126: không hiện dòng "Waiting for ..."
		pfWatch(view, "kho", func() { skNav(skCurURL()) }) // z79: tiến trình vẽ của khung kho chết → tải lại riêng khung kho
		skWatchReady(view)
		navErrWatch(view, skCurURL, func(u string, st int32) { skNavFailed(u) }) // z71: trang không mở được → bảng tiếng Việt + THỬ LẠI; z77: hồ sơ app báo rõ
		var settings uintptr
		comCall(view, 3, uintptr(unsafe.Pointer(&settings)))
		if settings != 0 {
			comCall(settings, 12, 0) // DevTools off
		}
		if skMode >= 0 { // chế độ đúng ngay từ lúc tải trang
			m := "full"
			if skMode == 1 {
				m = "view"
			} else if skMode == 2 {
				m = "kho"
			}
			pre := "try{localStorage.setItem('vnut3dmode','" + m + "')}catch(e){}"
			comCall(view, 27, uintptr(unsafe.Pointer(u16("(function(){"+pre+"})()"))), 0)
		}
		comCall(view, 27, uintptr(unsafe.Pointer(u16(skGarNo3D))), 0) // z198: kho không vẽ khủng long 3D
		skNoPermPrompt(view) // z163: trang IslePilot xin quyền (đọc bộ nhớ tạm…) → từ chối luôn, không hiện hộp hỏi
		var tok [8]byte                                                          // z49: TAB / ESC trong khung skin → đóng app như bình thường (khung skin đang giữ bàn phím)
		comCall(view, 34, newHandler(false, func(sender, args uintptr) uintptr { // add_WebMessageReceived
			var p uintptr
			if int32(comCall(args, 5, uintptr(unsafe.Pointer(&p)))) < 0 {
				return 0
			}
			msg := wstrFree(p)
			switch {
			case msg == "tab":
				if tabIsOn() {
					logf("khung IslePilot: phím TAB / ESC trong khung → đóng app")
					go tabCloseBoth()
				}
			case strings.HasPrefix(msg, "ip-apply|"): // z162: nút áp skin của app (áp qua Trạm)
				skIpApply(msg[9:])
			case msg == "skin-applied": // 11/12 (z27): bấm "Áp dụng trong game" (không báo lỗi) → đóng app, quay về màn hình game
				logf("skin: đã bấm Áp dụng trong game → đóng app, về game")
				if tabIsOn() {
					go tabCloseBoth()
				}
			case msg == "steam-nologin": // 11/12: đăng nhập gộp — phiên Steam trong app hết hạn
				skSteamNoLogin()
			case msg == "ip-relogin":
				skRelogin()
			case strings.HasPrefix(msg, "ippark|"): // z63: kết quả cất kho thẳng IslePilot
				ipParkDone(msg[7:])
			case strings.HasPrefix(msg, "sk-view|"): // z268: ô 3D Skin bang đã đúng kiểu (chỉ khủng long) → hiện khung
				pp := strings.Split(msg[8:], "|")
				logf("khung IslePilot: ô 3D Skin bang báo %s", msg[8:])
				if len(pp) >= 2 && pp[0] == strconv.Itoa(skViewSeq) && !skReady {
					skReveal()
				}
			case strings.HasPrefix(msg, "sk-ready|"): // z70: trang kho / skin đã vẽ xong kiểu app → cho khung hiện
				pp := strings.SplitN(msg[9:], "|", 2)
				if len(pp) == 2 && strings.HasPrefix(pp[1], "/") { // z73: trang đổi bằng chuyển trang trong ứng dụng web → nhớ địa chỉ mới
					skLastURL = "https://islepilot.eu" + pp[1]
				}
				skSetReady(pp[0])
				if !skOn { // z75: trang mới tải lúc khung đang cất / ẩn → vẽ chậm
					skExec("window.__vkPark=1")
				}
			case strings.HasPrefix(msg, "ipparkstep|"): // z68: từng bước cất kho → ghi nhật ký (biết kẹt ở đâu)
				logf("cất kho: %s", msg[11:])
			case strings.HasPrefix(msg, "ipparkwait|"):
				if n, err := strconv.Atoi(strings.TrimSpace(msg[11:])); err == nil && n > 0 && n < 120 {
					ipParkWaitS = n
					parkWatchStart(n) // z202: canh di chuyển trong lúc chờ cất kho
				}
				go evalApp("window.__vnutIpParkWait&&window.__vnutIpParkWait(" + jsStr(msg[11:]) + ")")
			case msg == "ip-restore": // z58: bấm LẤY RA trên trang kho IslePilot → app hỏi Trạm cấp Prime nếu là con quà
				// z67: trang đã tự xác nhận (không hiện hộp hỏi) → đóng app về game ngay; trợ lý AI im 90 giây (đổi con không đọc linh tinh)
				logf("kho IslePilot: lấy ra → đóng app về game")
				aiQuietFor(90 * time.Second)
				go evalApp("window.__vnutGarRestore&&window.__vnutGarRestore()")
				if tabIsOn() {
					go tabCloseBoth()
				}
				go func() {
					for _, d := range []time.Duration{6, 15} {
						time.Sleep(d * time.Second)
						onUI(skGarRefresh)
					}
				}()
			case msg == "rb?": // z236: trang kho hỏi các con F3 Trạm đang nhớ đột biến (Tự động trùng sinh)
				go evalApp("window.__vnutRbPend&&window.__vnutRbPend()")
			case strings.HasPrefix(msg, "mg?|"): // z228: bấm NHẬP VÀO CON ĐANG CHƠI trên thẻ kho → app hỏi Trạm xem nhập được gì
				go evalApp("window.__vnutMg&&window.__vnutMg('ask'," + jsStr(msg[4:]) + ")")
			case strings.HasPrefix(msg, "mg!|"): // z228: người chơi bấm NHẬP trong bảng chú thích
				logf("kho: nhập vào con đang chơi: %s", msg[4:])
				go evalApp("window.__vnutMg&&window.__vnutMg('do'," + jsStr(msg[4:]) + ")")
			case msg == "cbt?": // z129: bấm LẤY RA trên trang kho → app hỏi Trạm có đang giao tranh không, trả về trang (__vkCbt)
				go evalApp("window.__vnutCbtAsk&&window.__vnutCbtAsk()")
			case strings.HasPrefix(msg, "ip-toast|"): // z67: trang kho báo lỗi lúc lấy ra → app báo bằng tiếng Việt
				logf("kho IslePilot: lỗi lấy ra: %s", msg[9:])
				go evalApp("window.__vnutIpToast&&window.__vnutIpToast(" + jsStr(msg[9:]) + ")")
			case strings.HasPrefix(msg, "ipst|"):
				skIPReport(msg[5:])
			case msg == "garcap?": // trang kho hỏi số slot của người chơi
				skGarCapSend()
			}
			return 0
		}), uintptr(unsafe.Pointer(&tok[0])))
		// z51: chờ đăng ký xong đoạn mã rồi mới mở trang (không thì trang đầu tiên thiếu mã → lộ trang chỉnh skin)
		ipWatchNav(view) // 11/12: đăng nhập gộp — biết Steam ID IslePilot vừa đăng nhập
		comCall(view, 27, uintptr(unsafe.Pointer(u16(skRafJS+skSteamEscJS+skSteamJS+skCSS+skPickJS))), newHandler(true, func(hr, id uintptr) uintptr {
			comCall(view, 5, uintptr(unsafe.Pointer(u16(skCurURL())))) // Navigate (z58: kho hoặc skin theo mục đang mở)
			return 0
		})) // AddScriptToExecuteOnDocumentCreated
		if !skOn {
			pShowWindow.Call(skWnd, SW_HIDE)
		}
		logf("ngoại hình: mở Skin Studio IslePilot")
		return 0
	})
	if err := hrErr(comCall(wvEnv, 3, skWnd, done), "skin CreateController"); err != nil {
		skBusy = false
		logf("%v", err)
	}
}

/* ---------- z63: CẤT KHO đi thẳng IslePilot (bằng phiên đăng nhập của người chơi trong khung IslePilot, không qua Trạm) ----------
 * Trang kho IslePilot làm: POST /api/player/garage/park {slug, step:"start"} → (đứng yên delaySec giây → step "finalize")
 * → commandId → hỏi /api/player/command-status?id= mỗi 1,5 giây tới khi "done" / "failed". App làm y như vậy, chạy trong khung
 * IslePilot (cùng trang, có sẵn cookie người chơi). Khung chưa mở → tạo ẩn ngoài màn hình. Chưa đăng nhập đúng tài khoản game
 * sau 20 giây → báo trang "no_session" → trang dùng Trạm như cũ. */
const ipParkJS = `(async function(){var S='your-islepilot-server';function post(o){try{window.chrome.webview.postMessage('ippark|'+JSON.stringify(o))}catch(e){}}
function step(t){try{window.chrome.webview.postMessage('ipparkstep|'+t)}catch(e){}}
function F(u,o){var c=new AbortController(),k=setTimeout(function(){c.abort()},15000);o=o||{};o.signal=c.signal;o.cache='no-store';o.credentials='include';return fetch(u,o).finally(function(){clearTimeout(k)})}
function P(st){return F('/api/player/garage/park',{method:'POST',headers:{'content-type':'application/json'},body:JSON.stringify({slug:S,step:st})}).then(function(r){return r.json().catch(function(){return{ok:false,error:'http '+r.status}})})}
function slp(ms){return new Promise(function(r){setTimeout(r,ms)})}
try{var e=null;for(var n=0;n<3;n++){step('start '+(n+1));e=await P('start');var cd=!e||e.ok?null:String(e.error||e.message||'').match(/cooldown[^0-9]*([0-9]+)\s*s/i);if(cd&&Number(cd[1])<=20){step('cooldown '+cd[1]+'s → thử lại');await slp(Number(cd[1])*1000+700);continue}break}
if(!e||!e.ok)return post({ok:false,code:(e&&e.code)||'',message:(e&&(e.error||e.message))||''});
if(e.pending&&e.delaySec){window.__vkParkCancel=0;try{window.chrome.webview.postMessage('ipparkwait|'+e.delaySec)}catch(x){}var tw=Date.now()+e.delaySec*1000;while(Date.now()<tw){if(window.__vkParkCancel){step('huỷ: người chơi di chuyển');return post({ok:false,code:'moved',message:'moved'})}await slp(200)}step('finalize');e=await P('finalize');if(!e||!e.ok||!e.commandId)return post({ok:false,code:(e&&e.code)||'',message:(e&&(e.error||e.message))||'cancelled'})}
if(!e.commandId)return post({ok:false,message:e.error||''});
var t0=Date.now(),ls='';while(Date.now()-t0<25000){await slp(1500);try{var r=await F('/api/player/command-status?id='+encodeURIComponent(e.commandId));if(r.ok){var j=await r.json();if(j.status!==ls){ls=j.status;step('trạng thái '+ls)}if(j.status==='done')return post({ok:true});if(j.status==='failed')return post({ok:false,message:j.error||'failed'})}}catch(x){}}
post({ok:false,code:'timeout',message:'timeout'})}catch(x){post({ok:false,net:true,message:String(x&&x.message||x)})}})()`

var ipParkBusy bool
var ipParkAt time.Time

func ipParkStart() {
	onUI(func() {
		if ipParkBusy && time.Since(ipParkAt) < 70*time.Second {
			return
		}
		ipParkBusy, ipParkAt = true, time.Now()
		if parkViaTram { // z279: kho chạy qua Trạm — app tự canh đứng yên 30 giây rồi để Trạm cất (không cần trang kho đăng nhập)
			aiQuietTill.Store(0)
			go ipParkTram()
			return
		}
		aiQuietTill.Store(0) // z68: người chơi tự bấm CẤT KHO → trợ lý nói bình thường lại (câu "Đứng yên 10 giây…" phải đọc)
		if skView == 0 && skWnd == 0 && !skBusy {
			if app := findAppWindow(); app != 0 && wvEnv != 0 {
				logf("cất kho IslePilot: mở ẩn khung IslePilot")
				skOn = false
				skRect = skParkRect()
				skCreate(app)
			}
		}
		go func() {
			t0 := time.Now()
			for time.Since(t0) < 20*time.Second {
				ready := make(chan bool, 1)
				onUI(func() {
					lu := strings.ToLower(skLastURL)
					ready <- skView != 0 && skIPok && time.Since(skIPokAt) < 10*time.Minute && skIsIPPage(lu)
				})
				if <-ready {
					logf("cất kho: gửi thẳng IslePilot (phiên người chơi)")
					onUI(func() { ipParkSeq++; ipParkWaitS = 0; skExec(ipParkJS) })
					ipParkWatch()
					return
				}
				time.Sleep(500 * time.Millisecond)
			}
			logf("cất kho: khung IslePilot chưa đăng nhập đúng tài khoản → dùng Trạm")
			ipParkDone(`{"ok":false,"code":"no_session"}`)
		}()
	})
}

// z68: canh giờ cất kho — trang kho không trả kết quả (mạng treo, trang bị tải lại…) thì sau 35 giây + thời gian đứng yên báo lại cho người chơi,
// không để nút CẤT KHO "đứng" 75 giây rồi im lặng như trước
var ipParkSeq, ipParkWaitS int

func ipParkWatch() {
	var seq int
	onUI(func() { seq = ipParkSeq })
	go func() {
		t0 := time.Now()
		for {
			time.Sleep(time.Second)
			var busy bool
			var wait, cur int
			ch := make(chan bool, 1)
			onUI(func() { busy, wait, cur = ipParkBusy, ipParkWaitS, ipParkSeq; ch <- true })
			<-ch
			if !busy || cur != seq {
				return
			}
			if time.Since(t0) > time.Duration(35+wait)*time.Second {
				logf("cất kho: quá %ds chưa có kết quả", 35+wait)
				ipParkDone(`{"ok":false,"code":"timeout","message":"timeout"}`)
				return
			}
		}
	}()
}

// z279 (15/12, chủ server: kho qua Trạm): CẤT KHO = đứng yên parkTramSec giây (di chuyển quá 2,5 m là huỷ) → báo trang app
// "no_session" để trang gọi Trạm /v1/ippark (quyền admin, chỉ đúng Steam ID trong mã kích hoạt).
const parkViaTram = true
const parkTramSec = 30

var parkTramSeq atomic.Int32
var parkTramMoved atomic.Bool

func ipParkTram() {
	seq := parkTramSeq.Add(1)
	parkTramMoved.Store(false)
	parkTramHurt.Store(false)
	logf("cất kho (Trạm): chờ đứng yên %d giây", parkTramSec)
	go evalApp("window.__vnutIpParkWait&&window.__vnutIpParkWait(" + strconv.Itoa(parkTramSec) + ")")
	parkWatchStart(parkTramSec)
	t0 := time.Now()
	for time.Since(t0) < parkTramSec*time.Second {
		time.Sleep(300 * time.Millisecond)
		if parkTramSeq.Load() != seq {
			return
		}
		if parkTramMoved.Load() {
			ipParkDone(`{"ok":false,"code":"moved"}`)
			return
		}
		if parkTramHurt.Load() {
			ipParkDone(`{"ok":false,"code":"hurt"}`)
			return
		}
	}
	if parkTramSeq.Load() != seq {
		return
	}
	logf("cất kho (Trạm): đã đứng yên đủ %d giây → gửi Trạm", parkTramSec)
	ipParkDone(`{"ok":false,"code":"no_session"}`)
}

func ipParkDone(js string) {
	parkWatchStop()
	onUI(func() { ipParkBusy = false })
	if len(js) > 2000 {
		js = js[:2000]
	}
	logf("cất kho IslePilot: %s", js)
	go evalApp("window.__vnutIpPark&&window.__vnutIpPark(" + jsStr(js) + ")")
	if strings.Contains(js, `"ok":true`) { // z67: cất xong → trang kho cập nhật luôn
		go func() {
			for _, d := range []time.Duration{2, 8} {
				time.Sleep(d * time.Second)
				onUI(skGarRefresh)
			}
		}()
	}
}

// z67: trang kho (nhúng) tải lại danh sách khủng long mà không tải lại cả trang — gọi khi mở mục KHO, sau khi cất / lấy ra.
// Chỉ 1 lần tải / lần mở kho (không hỏi đều đều) → 100+ người chơi vẫn nhẹ cho trang kho.
var skGarRefAt time.Time

func skGarRefresh() {
	if skView == 0 || time.Since(skGarRefAt) < 2*time.Second || !strings.Contains(strings.ToLower(skLastURL), "/garage") {
		return
	}
	skGarRefAt = time.Now()
	skExec("window.__vkRef&&window.__vkRef()")
}

// số slot gara của người chơi (app báo sau mỗi lần đọc kho) → dòng dưới cùng trang kho: số con / số slot
var skGarCap atomic.Int32

func skGarCapSet(v string) {
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || n < 1 || n > 999 {
		return
	}
	skGarCap.Store(int32(n))
	onUI(skGarCapSend)
}

func skGarCapSend() {
	if n := skGarCap.Load(); n > 0 {
		skExec("window.__vnutCap=" + strconv.Itoa(int(n)))
	}
}

// z198 (14/12, chủ server: "bỏ hết hiệu ứng 3D trong kho, cả khủng long 3D, thay bằng hình khủng long tĩnh cho nhẹ"):
// IslePilot có sẵn tuỳ chọn "render3d" (tắt thì mỗi thẻ kho chỉ còn ô trống + tên loài, không tạo WebGL, không tải mô hình 3D).
// Chạy lúc tạo trang, CHỈ khi đang ở trang kho (/garage): đọc tuỳ chọn → luôn thấy render3d = tắt (không gửi gì lên IslePilot, không đổi
// cài đặt thật của người chơi — trang Ngoại hình / Skin bang vẫn 3D như cũ). garImg() đặt ảnh khủng long tĩnh của IslePilot vào ô trống.
const skGarNo3D = `(function(){try{var K='islepilot.viewPrefs',GR=/\/garage(\/|$)/,ls=window.localStorage,S=Storage.prototype,gi=S.getItem,si=S.setItem;
function g(){return GR.test(location.pathname)}
S.getItem=function(k){var v=gi.apply(this,arguments);if(k===K&&this===ls&&g()){try{var o=v?JSON.parse(v):{};o.render3d=false;return JSON.stringify(o)}catch(e){}}return v};
S.setItem=function(k,v){if(k===K&&this===ls&&g()){try{var o=JSON.parse(v),c=JSON.parse(gi.call(this,K)||'{}');o.render3d=('render3d' in c)?c.render3d:true;v=JSON.stringify(o)}catch(e){}}return si.call(this,k,v)};
var f0=window.fetch;window.fetch=function(u,o){var s=typeof u==='string'?u:(u&&u.url)||'';if(g()&&/\/api\/player\/prefs\?/.test(s)&&!(o&&o.method&&String(o.method).toUpperCase()!=='GET')){return Promise.resolve(new Response('{"prefs":{"render3d":false}}',{status:200,headers:{'content-type':'application/json'}}))}return f0.apply(this,arguments)};
}catch(e){}})();
function garImg(){try{if(!document.getElementById('vnut-kimg-css')){var s=document.createElement('style');s.id='vnut-kimg-css';s.textContent='[data-garage-card] *{transition:none!important;animation:none!important}[data-garage-card]>div:first-child canvas{display:none!important}[data-garage-card] .vnut-kph{padding:0!important;gap:0!important;background:#060d0e!important}[data-garage-card] .vnut-kph>svg,[data-garage-card] .vnut-kph>span{display:none!important}[data-garage-card] img.vnut-kimg{position:absolute!important;left:6%!important;top:8%!important;width:88%!important;height:84%!important;max-width:none!important;object-fit:contain!important;object-position:center center!important;filter:drop-shadow(0 10px 16px rgba(0,0,0,.6));pointer-events:none;z-index:1}';(document.head||document.documentElement).appendChild(s)}
[].forEach.call(document.querySelectorAll('[data-garage-card]>div:first-child'),function(v){var ph=v.classList.contains('bg-neutral-900')?v:v.querySelector('div.bg-neutral-900');if(!ph){var cv=v.querySelector('canvas');if(cv&&!cv.__vkLost){cv.__vkLost=1;try{var gl=cv.getContext('webgl2')||cv.getContext('webgl');var x=gl&&gl.getExtension('WEBGL_lose_context');if(x)x.loseContext()}catch(e){}}return}
if(!ph.classList.contains('vnut-kph'))ph.classList.add('vnut-kph');var sn=ph.querySelector(':scope>span');var sp=((sn||{}).textContent||'').replace(/[^A-Za-z]/g,'');if(!sp)return;var im=ph.querySelector('img.vnut-kimg');if(im&&im.getAttribute('data-sp')===sp)return;if(!im){im=document.createElement('img');im.className='vnut-kimg';im.alt='';im.decoding='async';im.onerror=function(){if(!this.__b){this.__b=1;this.src='/cdn/dino-art/render/'+this.getAttribute('data-sp')+'.webp'}else this.style.visibility='hidden'};ph.appendChild(im)}im.__b=0;im.setAttribute('data-sp',sp);im.src='/cdn/dino-art/render-sm/'+sp+'.webp'})}catch(e){}}`

// z202 (14/12, chủ server: "trong thời gian cất kho không được di chuyển, di chuyển là huỷ lệnh cất kho"): máy chủ (IslePilot) cho
// lệch tối đa 50 m trong lúc chờ. App chặt hơn: lúc chờ cất kho, vị trí thời gian thực của chính mình (plugin máy chủ, 4 lần/giây)
// lệch quá 2,5 m so với lúc bắt đầu chờ → báo trang huỷ (không gửi bước cuối "finalize" → lệnh cất kho không thành).
var parkWatch struct {
	sync.Mutex
	on, have bool
	x0, y0   float64
	until    time.Time
}

const parkMoveMax = 250.0 // đơn vị trong game (cm) = 2,5 m

func parkWatchStart(sec int) {
	parkWatch.Lock()
	parkWatch.on, parkWatch.have = true, false
	parkWatch.until = time.Now().Add(time.Duration(sec+3) * time.Second)
	parkWatch.Unlock()
	logf("cất kho: chờ đứng yên %d giây — canh di chuyển (quá %.1f m là huỷ)", sec, parkMoveMax/100)
}

func parkWatchStop() {
	parkWatch.Lock()
	parkWatch.on = false
	parkWatch.Unlock()
}

// parkPos: vị trí thời gian thực của chính mình (toạ độ game)
func parkPos(x, y float64) {
	parkWatch.Lock()
	if !parkWatch.on {
		parkWatch.Unlock()
		return
	}
	if time.Now().After(parkWatch.until) {
		parkWatch.on = false
		parkWatch.Unlock()
		return
	}
	if !parkWatch.have {
		parkWatch.x0, parkWatch.y0, parkWatch.have = x, y, true
		parkWatch.Unlock()
		return
	}
	d := math.Hypot(x-parkWatch.x0, y-parkWatch.y0)
	if d <= parkMoveMax {
		parkWatch.Unlock()
		return
	}
	parkWatch.on = false
	parkWatch.Unlock()
	logf("cất kho: người chơi di chuyển %.1f m trong lúc chờ → huỷ lệnh cất kho", d/100)
	if parkViaTram {
		parkTramMoved.Store(true)
		return
	}
	onUI(func() { skExec("window.__vkParkCancel=1") })
}

// 19/12 22:14 (chủ server): đang chờ cất kho mà BỊ NHẬN SÁT THƯƠNG → huỷ lệnh cất kho ngay
var parkTramHurt atomic.Bool

func parkHurt(d float64) {
	parkWatch.Lock()
	on := parkWatch.on && time.Now().Before(parkWatch.until)
	if on {
		parkWatch.on = false
	}
	parkWatch.Unlock()
	if !on {
		return
	}
	logf("cất kho: bị nhận sát thương (%.0f) trong lúc chờ → huỷ lệnh cất kho", d)
	if parkViaTram {
		parkTramHurt.Store(true)
		return
	}
	onUI(func() { skExec("window.__vkParkCancel=1") })
}

