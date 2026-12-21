/* 20/12 (chủ server): bản tiếng Anh. Chạy TRƯỚC mọi mã khác của app.
 * Ngôn ngữ: cài đặt người chơi (localStorage vnut_lang_set: auto | vi | en; mặc định auto) — auto = theo mạng Internet
 * (app hỏi Trạm quốc gia của IP: Việt Nam → tiếng Việt, ngoài Việt Nam → tiếng Anh; app gửi kết quả qua __VNUT_LANG_AUTO__).
 * Tiếng Anh: dịch ngay lúc app ghi chữ vào trang (innerHTML / textContent / chữ trên canvas…), đọc lại vẫn trả câu tiếng Việt
 * gốc → mọi chỗ so sánh chữ trong mã cũ chạy đúng như trước. Tiếng Việt: không cài gì cả. */
(function () {
  if (window.__vnutI18n) return;
  var SET = 'auto';
  try { SET = localStorage.getItem('vnut_lang_set') || window.__VNUT_LANG_SET__ || 'auto'; } catch (e) {}
  if (SET !== 'vi' && SET !== 'en') SET = 'auto';
  var AUTO = window.__VNUT_LANG_AUTO__ === 'en' ? 'en' : 'vi';
  var LANG = SET === 'auto' ? AUTO : SET;
  var D = window.__VNUT_I18N_EN || {};
  var I = window.__vnutI18n = { lang: LANG, set: SET, auto: AUTO, tr: function (s) { return s; }, trHTML: function (s) { return s; } };
  window.VNUT_LANG = LANG;
  I.setLang = function (v) { // nút NGÔN NGỮ trong CÀI ĐẶT
    if (v !== 'vi' && v !== 'en') v = 'auto';
    try { localStorage.setItem('vnut_lang_set', v); } catch (e) {}
    try { if (window.vnutHost) window.vnutHost(JSON.stringify({ cmd: 'lang', msg: v })); } catch (e) {}
    setTimeout(function () { try { location.reload(); } catch (e) {} }, 250);
  };
  try { document.documentElement.setAttribute('lang', LANG); } catch (e) {}
  if (LANG !== 'en') return;

  /* ---------- bộ dịch: so khớp theo "từ" (chữ / số / từng dấu), ưu tiên câu dài nhất ---------- */
  var VI = /[àáạảãâầấậẩẫăằắặẳẵèéẹẻẽêềếệểễìíịỉĩòóọỏõôồốộổỗơờớợởỡùúụủũưừứựửữỳýỵỷỹđÀÁẠẢÃÂẦẤẬẨẪĂẰẮẶẲẴÈÉẸẺẼÊỀẾỆỂỄÌÍỊỈĨÒÓỌỎÕÔỒỐỘỔỖƠỜỚỢỞỠÙÚỤỦŨƯỪỨỰỬỮỲÝỴỶỸĐ]/;
  var TOK = /([\p{L}\p{M}]+|\p{N}+|\S)/gu;
  var ROOT = new Map(), END = '\u0000';
  function toks(s) { var a = [], m; TOK.lastIndex = 0; while ((m = TOK.exec(s))) a.push(m[0]); return a; }
  for (var k in D) {
    if (!D[k]) continue;
    var tk = toks(k); if (!tk.length) continue;
    var n = ROOT;
    for (var i = 0; i < tk.length; i++) { var c = n.get(tk[i]); if (!c) { c = new Map(); n.set(tk[i], c); } n = c; }
    n.set(END, D[k]);
  }
  var NOVI = {}, NOVIK = []; // câu không dấu (CUA, NAI, KHO…): chỉ dịch khi khớp nguyên câu
  for (var k2 in D) if (D[k2] && !VI.test(k2)) { NOVI[k2] = D[k2]; NOVIK.push(k2.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')); }
  var NOVI_RX = NOVIK.length ? new RegExp('(^|[>\\s])(' + NOVIK.join('|') + ')(?=$|[<\\s])') : /$^/;
  function noVi(s) { var k = s.trim(), v = NOVI[k]; if (v == null) return s; return s.slice(0, s.indexOf(k)) + v + s.slice(s.indexOf(k) + k.length); }
  var CACHE = new Map();
  function trText(s) {
    if (!s || !VI.test(s)) return s;
    var ex = D[s.trim()];
    if (ex) { var lead = s.match(/^\s*/)[0], tail = s.match(/\s*$/)[0]; return lead + ex + tail; }
    var A = [], m; TOK.lastIndex = 0; while ((m = TOK.exec(s))) A.push([m.index, m.index + m[0].length, m[0]]);
    /* phủ tham lam (câu dài nhất ở mỗi chỗ); một dãy câu liền nhau chỉ được thay khi hai đầu dãy không dính vào chữ
       tiếng Việt chưa dịch được (tránh dịch lẻ từng chữ trong một câu lạ → ra câu vô nghĩa) */
    var M = [], i = 0;
    while (i < A.length) {
      var n = ROOT, j = i, best = -1, bestT = null;
      while (j < A.length) { n = n.get(A[j][2]); if (!n) break; j++; var t = n.get(END); if (t != null) { best = j; bestT = t; } }
      if (best > 0) { M.push([i, best, bestT]); i = best; } else i++;
    }
    if (!M.length) return s;
    var out = '', pos = 0, hit = false, r0 = 0;
    while (r0 < M.length) {
      var r1 = r0; while (r1 + 1 < M.length && M[r1 + 1][0] === M[r1][1]) r1++;
      var L = M[r0][0] - 1, R = M[r1][1];
      if (!(L >= 0 && viWord(A[L][2])) && !(R < A.length && viWord(A[R][2]))) {
        for (var q = r0; q <= r1; q++) { out += s.slice(pos, A[M[q][0]][0]) + M[q][2]; pos = A[M[q][1] - 1][1]; }
        hit = true;
      }
      r0 = r1 + 1;
    }
    if (!hit) return s;
    return out + s.slice(pos);
  }
  var LETTERS = /^[\p{L}\p{M}]+$/u;
  function viWord(w) { return LETTERS.test(w) && (VI.test(w) || (w.length > 2 && /^[a-z]+$/.test(w))); }
  function tr(s) {
    if (typeof s !== 'string' || !s) return s;
    if (!VI.test(s)) return NOVIK.length && s.length < 60 ? noVi(s) : s;
    var c = CACHE.get(s); if (c != null) return c;
    var r = trText(s);
    if (CACHE.size > 6000) CACHE.clear();
    if (s.length < 300000) CACHE.set(s, r);
    return r;
  }
  var ATTR = /(\s(?:title|placeholder|aria-label|alt|data-tip|label)\s*=\s*)("([^"]*)"|'([^']*)')/gi;
  function trHTML(h) {
    if (typeof h !== 'string' || !h || (!VI.test(h) && !NOVI_RX.test(h))) return h;
    var key = '\u0001' + h, c = CACHE.get(key); if (c != null) return c;
    var out = '', i = 0, L = h.length;
    while (i < L) {
      var lt = h.indexOf('<', i);
      if (lt < 0) { out += trSeg(h.slice(i)); break; }
      out += trSeg(h.slice(i, lt));
      var gt = h.indexOf('>', lt);
      if (gt < 0) { out += h.slice(lt); break; }
      var tag = h.slice(lt, gt + 1);
      if (VI.test(tag)) tag = tag.replace(ATTR, function (all, pre, q, a, b) { var v = a != null ? a : b, qq = a != null ? '"' : "'"; return pre + qq + trText(v) + qq; });
      out += tag; i = gt + 1;
      if (/^<script\b/i.test(tag)) { var se = h.toLowerCase().indexOf('</script', i); if (se < 0) se = L; out += h.slice(i, se); i = se; }
    }
    if (CACHE.size > 6000) CACHE.clear();
    if (h.length < 300000) CACHE.set(key, out);
    return out;
  }
  var ENT = { quot: '"', amp: '&', lt: '<', gt: '>', apos: "'", nbsp: '\u00a0', '#39': "'", '#34': '"' };
  function trSeg(x) { // đoạn chữ trong HTML: giải mã &quot; &amp;… để so khớp, ghi lại an toàn
    if (!x) return x;
    if (!VI.test(x)) return NOVIK.length && x.length < 60 ? noVi(x) : x;
    if (x.indexOf('&') < 0) { var y = trText(x); return y === x ? x : y.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;'); }
    var plain = x.replace(/&(#?\w+);/g, function (a, e) { if (ENT[e] != null) return ENT[e]; if (e.charAt(0) === '#') { var c = e.charAt(1) === 'x' ? parseInt(e.slice(2), 16) : parseInt(e.slice(1), 10); return isFinite(c) ? String.fromCharCode(c) : a; } return a; });
    var z = trText(plain); if (z === plain) z = trText(x); else return z.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/\u00a0/g, '&nbsp;');
    return z === x ? x : z;
  }
  I.tr = tr; I.trHTML = trHTML;

  /* ---------- gắn vào các chỗ ghi chữ; đọc lại trả câu gốc ---------- */
  var ORIG = new WeakMap(); // node → { vi: câu gốc, en: câu đang có trên trang (đọc lại từ trang) }
  function remember(node, vi, en) { if (vi !== en) ORIG.set(node, { vi: vi, en: en }); else ORIG.delete(node); }
  var AT = { title: 1, placeholder: 1, 'aria-label': 1, alt: 1, 'data-tip': 1, label: 1 };
  function hookProp(proto, prop, conv) {
    var d = proto && Object.getOwnPropertyDescriptor(proto, prop); if (!d || !d.set || !d.get) return;
    Object.defineProperty(proto, prop, {
      configurable: true, enumerable: d.enumerable,
      get: function () { var v = d.get.call(this), r = ORIG.get(this); return r && r.en === v ? r.vi : v; },
      set: function (v) {
        if (typeof v !== 'string' || (!VI.test(v) && !NOVI_RX.test(v)) || this.nodeName === 'TEXTAREA' || this.nodeName === 'SCRIPT' || (this.parentNode && this.parentNode.nodeName === 'SCRIPT')) { ORIG.delete(this); return d.set.call(this, v); }
        d.set.call(this, conv(v)); remember(this, v, d.get.call(this));
      }
    });
  }
  /* mỗi cửa sổ (trang chính + khung trò chơi cùng nguồn…) có bộ prototype riêng → gắn cho từng cửa sổ */
  function hookWin(W) {
    try { if (!W || W.__vnutI18nHooked) return; W.__vnutI18nHooked = 1; } catch (e) { return; }
    try {
      hookProp(W.Element.prototype, 'innerHTML', trHTML);
      hookProp(W.Node.prototype, 'textContent', tr);
      hookProp(W.HTMLElement.prototype, 'innerText', tr);
      hookProp(W.HTMLElement.prototype, 'outerText', tr);
      hookProp(W.Node.prototype, 'nodeValue', tr);
      hookProp(W.CharacterData.prototype, 'data', tr);
      hookProp(W.HTMLElement.prototype, 'title', tr);
      hookProp(W.HTMLInputElement.prototype, 'placeholder', tr);
      hookProp(W.HTMLTextAreaElement.prototype, 'placeholder', tr);
      var EP = W.Element.prototype;
      var oIA = EP.insertAdjacentHTML;
      EP.insertAdjacentHTML = function (p, h) { return oIA.call(this, p, trHTML(h)); };
      var oIT = EP.insertAdjacentText;
      if (oIT) EP.insertAdjacentText = function (p, s) { return oIT.call(this, p, tr(s)); };
      var oOH = Object.getOwnPropertyDescriptor(EP, 'outerHTML');
      if (oOH && oOH.set) Object.defineProperty(EP, 'outerHTML', { configurable: true, get: oOH.get, set: function (v) { oOH.set.call(this, trHTML(v)); } });
      var oCT = W.Document.prototype.createTextNode;
      W.Document.prototype.createTextNode = function (s) { s = String(s); var en = tr(s), n = oCT.call(this, en); if (en !== s) remember(n, s, en); return n; };
      var oSA = EP.setAttribute;
      EP.setAttribute = function (a, v) { if (AT[String(a).toLowerCase()] && typeof v === 'string') v = tr(v); return oSA.call(this, a, v); };
      var fixArgs = function (args) { for (var i = 0; i < args.length; i++) if (typeof args[i] === 'string') args[i] = tr(args[i]); return args; };
      ['append', 'prepend', 'replaceChildren', 'before', 'after', 'replaceWith'].forEach(function (f) {
        var o = EP[f]; if (o) EP[f] = function () { return o.apply(this, fixArgs([].slice.call(arguments))); };
      });
      var dT = Object.getOwnPropertyDescriptor(W.Document.prototype, 'title');
      if (dT && dT.set) Object.defineProperty(W.Document.prototype, 'title', { configurable: true, get: dT.get, set: function (v) { dT.set.call(this, tr(String(v))); } });
      ['fillText', 'strokeText', 'measureText'].forEach(function (f) {
        var CP = W.CanvasRenderingContext2D && W.CanvasRenderingContext2D.prototype, o = CP && CP[f]; if (!o) return;
        CP[f] = function (s) { var a = [].slice.call(arguments); a[0] = tr(String(s)); return o.apply(this, a); };
      });
      ['alert', 'confirm', 'prompt'].forEach(function (f) {
        var o = W[f]; if (!o) return;
        W[f] = function (s) { var a = [].slice.call(arguments); if (typeof a[0] === 'string') a[0] = tr(a[0]); return o.apply(W, a); };
      });
      if (W.Option) { var OO = W.Option; W.Option = function (t, v, d, s) { return new OO(tr(t == null ? '' : String(t)), v, d, s); }; W.Option.prototype = OO.prototype; }
      var dCD = Object.getOwnPropertyDescriptor(W.HTMLIFrameElement.prototype, 'contentDocument');
      if (dCD && dCD.get) Object.defineProperty(W.HTMLIFrameElement.prototype, 'contentDocument', { configurable: true, enumerable: dCD.enumerable, get: function () { var d = dCD.get.call(this); if (d) { try { var w = d.defaultView; if (w && !w.__vnutI18nHooked) { hookWin(w); watch(w); } } catch (e) {} } return d; } });
      var dCW = Object.getOwnPropertyDescriptor(W.HTMLIFrameElement.prototype, 'contentWindow');
      if (dCW && dCW.get) Object.defineProperty(W.HTMLIFrameElement.prototype, 'contentWindow', { configurable: true, enumerable: dCW.enumerable, get: function () { var w = dCW.get.call(this); try { if (w && w.document && !w.__vnutI18nHooked) { hookWin(w); watch(w); } } catch (e) {} return w; } });
    } catch (e) { try { console.log('i18n hook', e); } catch (x) {} }
  }
  /* giọng nói AI chỉ có tiếng Việt → bản tiếng Anh tắt hẳn (không tạo / không phát giọng đọc) */
  try {
    var oF = window.fetch;
    window.fetch = function (u, o) {
      var s = typeof u === 'string' ? u : (u && u.url) || '';
      if (/\/v1\/ai\/tts\b/.test(s)) return Promise.resolve(new Response('{"ok":false,"off":true,"message":"Voice is only available in Vietnamese."}', { status: 200, headers: { 'content-type': 'application/json' } }));
      if (/\/v1\/ai\/ask\b/.test(s) && o && typeof o.body === 'string' && o.body.charAt(0) === '{') { try { var b = JSON.parse(o.body); b.lang = 'en'; o = Object.assign({}, o, { body: JSON.stringify(b) }); } catch (e) {} }
      return oF.call(this, u, o);
    };
  } catch (e) {}

  /* giọng đọc thu sẵn (data:audio/mpeg dài, tiếng Việt) → không phát; tiếng click / hiệu ứng ngắn vẫn phát */
  try {
    var oPl = HTMLMediaElement.prototype.play;
    HTMLMediaElement.prototype.play = function () { var s = String(this.currentSrc || this.src || ''); if (s.length > 10000 && /^data:audio\/mpeg/.test(s)) { try { this.muted = true; } catch (e) {} return Promise.resolve(); } return oPl.apply(this, arguments); };
  } catch (e) {}
  /* lưới an toàn: chữ vào trang theo đường khác (trang web tĩnh, thư viện ngoài) */
  function walk(root) {
    try {
      var D0 = root.ownerDocument || root, w = D0.createTreeWalker(root, 5), n; // SHOW_ELEMENT | SHOW_TEXT
      while ((n = w.nextNode())) {
        if (n.nodeType === 3) { if (VI.test(n.data) && !ORIG.get(n) && !(n.parentNode && /^(SCRIPT|TEXTAREA)$/.test(n.parentNode.nodeName)) && tr(n.data) !== n.data) n.data = n.data; }
        else if (n.nodeType === 1) {
          for (var a in AT) { var av = n.getAttribute(a); if (av && VI.test(av) && tr(av) !== av) n.setAttribute(a, av); }
          if (n.nodeName === 'IFRAME') { try { var cw = n.contentWindow; if (cw) n.addEventListener('load', function () { try { var x = this.contentWindow; hookWin(x); watch(x); } catch (e) {} }); } catch (e) {} }
        }
      }
    } catch (e) {}
  }
  function watch(W) {
    try {
      if (!W || W.__vnutI18nWatch) return; W.__vnutI18nWatch = 1;
      var go = function () {
        var d = W.document; if (!d || !d.documentElement) return setTimeout(go, 50);
        walk(d.documentElement);
        new W.MutationObserver(function (L) {
          for (var i = 0; i < L.length; i++) {
            var r = L[i];
            if (r.type === 'characterData') { var t = r.target; if (VI.test(t.data) && !ORIG.get(t) && !(t.parentNode && /^(SCRIPT|TEXTAREA|STYLE)$/.test(t.parentNode.nodeName)) && tr(t.data) !== t.data) t.data = t.data; }
            else for (var j = 0; j < r.addedNodes.length; j++) { var a = r.addedNodes[j]; if (a.nodeType === 1 && !/^(SCRIPT|TEXTAREA)$/.test(a.nodeName)) walk(a); else if (a.nodeType === 3 && VI.test(a.data) && !ORIG.get(a) && !(a.parentNode && /^(SCRIPT|TEXTAREA)$/.test(a.parentNode.nodeName)) && tr(a.data) !== a.data) a.data = a.data; }
          }
        }).observe(d.documentElement, { childList: true, subtree: true, characterData: true });
        if (VI.test(d.title) && tr(d.title) !== d.title) d.title = d.title;
      };
      go();
    } catch (e) {}
  }
  hookWin(window); watch(window);
})();
