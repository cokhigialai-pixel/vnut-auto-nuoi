/* 8/12: shop.vietnamultra.com — GÓI THÀNH VIÊN trên web (giống tab GÓI THÀNH VIÊN trong app). Mọi lệnh gửi /api (phiên đăng nhập Steam). */
(function () {
  var S = { me: null, info: null, ord: null, kind: '', bank: 1, poll: 0, done: false };
  function $(q) { return document.querySelector(q); }
  function esc(s) { return String(s == null ? '' : s).replace(/[&<>"']/g, function (c) { return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]; }); }
  function vnd(n) { return String(Math.round(Number(n) || 0)).replace(/\B(?=(\d{3})+(?!\d))/g, '.') + 'đ'; }
  function api(b) {
    return fetch('/api', { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(b) })
      .then(function (r) { return r.json().catch(function () { return { ok: false, message: 'Lỗi máy chủ (' + r.status + ').' }; }); })
      .then(function (r) { if (r && r.code === 'login') { S.me = null; bar(); } return r; })
      .catch(function () { return { ok: false, message: 'Không kết nối được — kiểm tra mạng rồi thử lại.' }; });
  }
  var PERK = {
    auto: ['Tự ăn, uống no · đủ dinh dưỡng', 'Tự hồi máu, thể lực · chữa gãy xương', 'Tự Set Prime · tự cộng đột biến', 'Tự cất kho khi lớn · tự spawn con non', 'Tự dịch chuyển khu · gọi tiếp tế thịt · báo Discord'],
    g2: ['Gara chứa tổng 5 khủng long'], g7: ['Gara chứa tổng 10 khủng long'], g17: ['Gara chứa tổng 20 khủng long'],
    skin: ['Mở khoá Skin Studio: Nâng cao · Cầu vồng · Glitch', 'Hình xăm, viết tên, mặt nạ đầu lâu'],
    bp: ['Mở hàng thưởng Premium ở mỗi cấp Battle Pass'],
    vip: ['Battle Pass Premium', 'Gara chứa tổng 12 khủng long', 'Skin nâng cao', '+20% điểm kiếm được', 'Chỉnh đột biến miễn phí ở gara (1 lượt/ngày)', 'Cảnh báo nguy hiểm · khôi phục khủng long khi chết', 'Tự khoá tăng trưởng ở 88%']
  };
  function left(e) { var s = e - Date.now() / 1000; if (s <= 0) return ''; var d = Math.floor(s / 86400), h = Math.floor(s % 86400 / 3600); return d > 0 ? d + ' ngày ' + h + ' giờ' : h + ' giờ ' + Math.max(1, Math.floor(s % 3600 / 60)) + ' phút'; }
  function dur(d) { return d === 1 ? '24 giờ' : d + ' ngày'; }
  function opRow(kind, k, title, sub, price, on) {
    return '<div class="op' + (on === false ? ' off' : '') + '"><div class="t"><b>' + esc(title) + '</b>' + (sub ? '<small>' + esc(sub) + '</small>' : '') + '</div><span class="pr">' + vnd(price) + '</span>' +
      '<button class="bt p" data-buy="' + kind + '" data-k="' + esc(k) + '"' + (on === false ? ' disabled title="Sắp mở bán"' : '') + '>' + (on === false ? 'SẮP MỞ' : 'MUA') + '</button></div>';
  }
  function card(img, title, perks, own, ops, wide, cls) {
    return '<section class="cd' + (wide ? ' w' : '') + '"><img src="/ds/c-' + img + '.jpg" alt=""><div class="cb"><h3>' + esc(title) + '</h3>' +
      (own ? '<div class="own">' + own + '</div>' : '') + (perks && perks.length ? '<ul>' + perks.map(function (x) { return '<li>' + esc(x) + '</li>'; }).join('') + '</ul>' : '') +
      '<div class="ops' + (cls ? ' ' + cls : '') + '">' + ops + '</div></div></section>';
  }
  function paint() {
    var M = $('#main'), I = S.info;
    if (!I) { M.innerHTML = '<div class="ld">Đang tải gói thành viên…</div>'; return; }
    var m = I.mem || {}, a = I.auto || {}, mine = {}, pk = {}; (m.mine || []).forEach(function (x) { mine[x.k] = x; }); (m.pkgs || []).forEach(function (p) { pk[p.k] = p; });
    var ownTxt = function (ks) { var r = ks.map(function (k) { var x = mine[k], l = x && left(x.e); return l ? (pk[k] ? pk[k].name : k) + ': còn ' + l : ''; }).filter(Boolean); return r.length ? '✔ Đang có · ' + r.join(' · ') : ''; };
    var h = '<div class="hd"><h2>Gói thành viên</h2><p>Quét QR chuyển khoản là xong · tiền về tự kích hoạt cho tài khoản Steam <b>' + esc(S.me.n) + '</b>. Mua thêm khi còn hạn thì cộng dồn hạn.</p></div>';
    if (!I.discord) h += '<div class="note">Gói Gara, Skin, Battle Pass và Gói Cao Cấp gắn quyền lợi vào <b>Discord</b>. Tài khoản Steam này chưa liên kết Discord trên vietnamultra.com — <a href="' + esc(I.link) + '" target="_blank" rel="noopener">bấm vào đây để liên kết</a> rồi tải lại trang. Tự động nuôi và nạp ULTRA không cần Discord.</div>';
    h += '<div class="gr">';
    var ap = (a.pkgs || []).map(function (p, i) { return { p: p, i: i }; }).filter(function (x) { return !x.p.test; });
    if (a.ready && ap.length) h += card('auto', 'Tự động nuôi', PERK.auto, I.lic && I.lic.e === 0 ? '✔ Đang dùng vĩnh viễn' : I.lic && left(I.lic.e) ? '✔ Đang có · còn ' + left(I.lic.e) : '',
      ap.map(function (x) { return opRow('auto', x.i, 'Dùng ' + dur(x.p.days), x.p.days >= 7 ? '≈ ' + vnd(Math.round(x.p.vnd / x.p.days / 1000) * 1000) + ' / ngày' : 'Mở app Overlay là dùng', x.p.vnd); }).join(''));
    var gar = ['g2', 'g7', 'g17'].filter(function (k) { return pk[k]; });
    if (gar.length) h += card('gara', 'Mở rộng gara', ['Mặc định 3 slot — mua thêm slot để cất nhiều khủng long hơn', 'Hết hạn tự về 3 slot'], ownTxt(gar), gar.map(function (k) { var p = pk[k]; return opRow('mem', k, (PERK[k] || [p.name])[0], 'Dùng ' + dur(p.days), p.vnd, p.on); }).join(''));
    var sb = ['skin', 'bp'].filter(function (k) { return pk[k]; });
    if (sb.length) h += card('skin', 'Skin nâng cao · Battle Pass', PERK.skin.concat(PERK.bp), ownTxt(sb), sb.map(function (k) { var p = pk[k]; return opRow('mem', k, p.name, 'Dùng ' + dur(p.days), p.vnd, p.on); }).join(''));
    if (pk.vip) { var v = pk.vip; h += card('vip', 'Gói Cao Cấp + Battle Pass', PERK.vip, ownTxt(['vip']), opRow('mem', 'vip', v.name, 'Dùng ' + dur(v.days) + ' · đủ quyền lợi trong 1 lần mua', v.vnd, v.on)); }
    var U = m.ultra || [];
    if (U.length) h += card('ultra', 'Nạp ULTRA', ['1.000đ = 1 ULTRA · gói lớn được thưởng thêm', 'ULTRA tự vào ví khi tiền về, dùng mua đồ trong Cửa hàng của app'], '',
      U.map(function (p) { return '<div class="op">' + (p.bonus ? '<span class="bn">+' + p.bonus + '%</span>' : '<span class="bn" style="visibility:hidden">+0%</span>') + '<div class="t"><b>' + p.pts + ' ULTRA</b><small>' + esc(p.name) + '</small></div><span class="pr">' + vnd(p.vnd) + '</span><button class="bt p" data-buy="ultra" data-k="' + esc(p.k) + '">MUA</button></div>'; }).join(''), true, 'u');
    if (!a.ready && !m.ready && !U.length) h += '<div class="note" style="grid-column:1/-1">Chủ server đang tạm đóng bán gói — quay lại sau nhé.</div>';
    M.innerHTML = h + '</div>';
  }
  function load() { S.info = null; paint(); api({ op: 'info' }).then(function (r) { if (r && r.ok) { S.info = r; paint(); } else $('#main').innerHTML = '<div class="ld">' + esc((r && r.message) || 'Không tải được.') + '</div>'; }); }
  function bar() {
    var u = $('#wb-user');
    if (S.me) {
      u.innerHTML = (S.me.a ? '<img src="' + esc(S.me.a) + '" alt="">' : '') + '<b>' + esc(S.me.n) + '</b><button class="bt" id="wb-out">Đăng xuất</button>';
      $('#gate').style.display = 'none'; $('#main').style.display = 'block'; load();
      $('#wb-out').onclick = function () { fetch('/logout', { method: 'POST', credentials: 'same-origin' }).then(function () { location.href = '/'; }); };
    } else {
      u.innerHTML = '<a class="bt p" href="/login">Đăng nhập Steam</a>';
      $('#gate').style.display = 'flex'; $('#main').style.display = 'none'; close();
    }
  }
  /* ----- bảng thanh toán ----- */
  function close() { $('#pop').classList.remove('on'); clearInterval(S.poll); S.poll = 0; S.ord = null; if (S.done) { S.done = false; load(); } }
  function title(o) { return o.kind === 'ultra' ? 'Nạp ' + o.r.pts + ' ULTRA' : o.kind === 'auto' ? 'Tự động nuôi · ' + dur(o.r.days) : (o.r.pname || 'Gói thành viên'); }
  function payPaint(msg, cls) {
    var o = S.ord; if (!o) return; var r = o.r, b2 = r.alt2, use2 = !!(r.b1off || S.bank === 2) && b2;
    var B = use2 ? b2 : r, qr = use2 ? b2.qr : r.qr;
    var cp = function (lb, v) { return '<span>' + lb + '</span><b>' + esc(v) + '</b><button data-cp="' + esc(v) + '">CHÉP</button>'; };
    $('#dlg').innerHTML = '<h3>' + esc(title(o)) + '</h3><div class="amt">' + vnd(r.vnd) + (r.pp ? ' <small style="font-size:14px;color:#7fa8ac">hoặc ' + esc(r.pp.usd) + ' USD</small>' : '') + '</div>' +
      (b2 && !r.b1off ? '<div class="tabs"><button data-bank="1" class="' + (use2 ? '' : 'on') + '">NGÂN HÀNG 1 · TỰ KÍCH HOẠT</button><button data-bank="2" class="' + (use2 ? 'on' : '') + '">NGÂN HÀNG 2 · ADMIN DUYỆT</button></div>' : '') +
      (use2 ? '<div class="alt">' + esc(b2.note || 'Ngân hàng 2: admin duyệt ngay khi nhận được tiền.') + '</div>' : '') +
      '<p>Mở app ngân hàng → quét mã QR (số tiền và nội dung đã điền sẵn). Chuyển tay thì ghi <b style="color:#ffd45e">đúng nội dung</b>.</p>' +
      '<div class="qr"><img src="' + esc(qr) + '" alt="QR"></div>' +
      '<div class="kv">' + cp('Ngân hàng', B.bank) + cp('Số tài khoản', B.acc) + cp('Chủ tài khoản', B.holder) + cp('Nội dung', r.des) + '</div>' +
      (r.pp ? '<button class="bt c" data-pp="1" style="height:44px">Thanh toán thẻ quốc tế / PayPal (' + esc(r.pp.usd) + ' USD)</button>' : '') +
      '<div class="st' + (cls ? ' ' + cls : '') + '">' + (msg || '⏳ Đang chờ tiền về… trang tự cập nhật, không cần bấm gì.') + '</div>' +
      '<div class="row"><button class="bt" data-close="1">' + (S.done ? 'Xong' : 'Đóng') + '</button></div>';
  }
  function doneText(r) {
    if (r.kind === 'ultra') return r.given ? '✅ Đã nhận tiền — +' + r.pts + ' ULTRA đã vào ví. Cảm ơn bạn đã ủng hộ server!' : '✅ Đã nhận tiền — +' + r.pts + ' ULTRA sẽ vào ví trong ít phút.';
    if (r.kind === 'mem') return r.err ? '✅ Đã nhận tiền — đang gắn quyền lợi. Sau 10 phút chưa có thì báo admin (mã đơn ' + esc(r.order) + ').' : '✅ Đã nhận tiền — ' + esc(r.pname || 'gói') + ' đã kích hoạt' + (r.e ? ', hạn tới ' + new Date(r.e * 1000).toLocaleString('vi-VN') : '') + '. Cảm ơn bạn!';
    return '✅ Đã nhận tiền — Tự động nuôi đã kích hoạt' + (r.e ? ' tới ' + new Date(r.e * 1000).toLocaleString('vi-VN') : '') + '. Mở app Overlay Vietnam Ultra bằng tài khoản Steam này là tự nhận (vài phút).';
  }
  function check() {
    if (!S.ord) return; var code = S.ord.r.order;
    api({ op: 'status', order: code }).then(function (r) {
      if (!S.ord || S.ord.r.order !== code || !r || !r.ok) return;
      if (r.st === 'paid') { clearInterval(S.poll); S.poll = 0; S.done = true; payPaint(doneText(r), 'ok'); }
      else if (r.st === 'short') payPaint('⚠️ Mới nhận ' + vnd(r.paid) + ' / ' + vnd(r.vnd) + ' — chuyển thêm phần còn thiếu với cùng nội dung.', 'bad');
    });
  }
  function buy(kind, k, btn) {
    btn.disabled = true; var t0 = btn.textContent; btn.textContent = '…';
    api({ op: 'new', kind: kind, pkg: k }).then(function (r) {
      btn.disabled = false; btn.textContent = t0;
      if (!r || !r.ok) {
        $('#dlg').innerHTML = '<h3>Chưa mua được</h3><div class="st bad">' + esc((r && r.message) || 'Thử lại sau.') + '</div>' + (r && r.link ? '<a class="bt c" style="height:44px" href="' + esc(r.link) + '" target="_blank" rel="noopener">Liên kết Steam + Discord</a>' : '') + '<div class="row"><button class="bt" data-close="1">Đóng</button></div>';
        $('#pop').classList.add('on'); return;
      }
      S.ord = { kind: kind, r: r }; S.bank = 1; S.done = false; payPaint(); $('#pop').classList.add('on');
      clearInterval(S.poll); S.poll = setInterval(check, 5000);
    });
  }
  document.addEventListener('click', function (e) {
    var t = e.target.closest ? e.target.closest('[data-buy],[data-close],[data-bank],[data-cp],[data-pp]') : null;
    if (!t) { if (e.target.id === 'pop') close(); return; }
    if (t.hasAttribute('data-buy')) return buy(t.getAttribute('data-buy'), t.getAttribute('data-k'), t);
    if (t.hasAttribute('data-close')) return close();
    if (t.hasAttribute('data-cp')) { var v = t.getAttribute('data-cp'); try { navigator.clipboard.writeText(v); t.textContent = 'ĐÃ CHÉP'; setTimeout(function () { t.textContent = 'CHÉP'; }, 1500); } catch (x) {} return; }
    if (t.hasAttribute('data-bank')) { var n = +t.getAttribute('data-bank'); if (n === S.bank) return; S.bank = n; payPaint(); if (n === 2 && S.ord) api({ op: 'alt', order: S.ord.r.order }); return; }
    if (t.hasAttribute('data-pp') && S.ord) { t.disabled = true; t.textContent = 'Đang mở PayPal…'; api({ op: 'pp', order: S.ord.r.order }).then(function (r) { if (r && r.ok && r.url) { location.href = r.url; } else { t.disabled = false; t.textContent = (r && r.message) || 'PayPal lỗi — thử lại'; } }); }
  });
  document.addEventListener('keydown', function (e) { if (e.key === 'Escape' && S.ord && !S.done) close(); });
  var err = new URLSearchParams(location.search).get('err');
  if (err) { var m = $('#err'); m.textContent = err; m.style.display = 'block'; history.replaceState(null, '', '/'); }
  fetch('/me', { credentials: 'same-origin' }).then(function (r) { return r.json(); }).then(function (r) { S.me = r && r.ok ? r : null; bar(); }).catch(function () { bar(); });
})();
