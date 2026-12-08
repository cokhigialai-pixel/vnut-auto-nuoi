(function () {
  function mutKey(n) { return String(n || '').toLowerCase().replace(/[^a-z]/g, ''); }
  var MD = {
    cellularregeneration: ['Tái tạo tế bào', 'hp', 'Hồi máu nhanh hơn mọi lúc, mọi loài, mọi thời tiết. Lựa chọn an toàn vì lúc nào cũng có tác dụng.', [15, 20, 25], '%'],
    hydroregenerative: ['Hồi máu khi mưa', 'hp', 'Hồi máu nhanh hơn khi trời mưa. Trời nắng thì không có tác dụng.', [25, 50, 75], '%'],
    nocturnal: ['Sống về đêm', 'hp', 'Ban đêm hồi máu và cả phần máu bị khoá nhanh hơn. Không còn tăng tốc chạy (game bỏ từ 10/2025).', [5, 7, 10], '%'],
    photosynthetictissue: ['Mô quang hợp', 'hp', 'Ban ngày hồi máu và cả phần máu bị khoá nhanh hơn. Ghép với Sống về đêm thì hồi nhanh cả ngày lẫn đêm. Không còn tăng tốc chạy.', [5, 7, 10], '%'],
    photosyntheticregeneration: ['Quang hợp hồi sức', 'hp', 'Chỉ loài ăn cỏ / ăn tạp. Ban ngày thể lực hồi nhanh hơn.', [10, 10, 10], '%'],
    gastronomicregeneration: ['Ăn hồi máu', 'hp', 'Mỗi lần ăn hồi lại một ít máu. Đánh xong ăn xác là vừa no vừa lành vết thương.', [5, 10, 15], '%', [2, 4]],
    osteosclerosis: ['Xương chắc', 'hp', 'Giảm sát thương do gãy xương gây ra.', [20, 25, 30], '%'],
    osteophagic: ['Ăn xương', 'hp', 'Chỉ loài ăn thịt. Ăn xương khi đang gãy xương giúp vết gãy lành nhanh hơn hẳn. Mở khoá: ăn xương lúc đang bị gãy.', null],
    epidermalfibrosis: ['Da dày', 'hp', 'Kháng chảy máu: máu chảy ít và cạn chậm hơn. Rất đáng khi hay đánh với loài cắn gây chảy máu.', [15, 20, 25], '%'],
    traumaticthrombosis: ['Đông máu nhanh', 'hp', 'Nằm nghỉ thì không chết vì chảy hết máu — nằm xuống là cầm được máu.', null],
    hemomania: ['Cuồng máu', 'cb', 'Chỉ loài ăn thịt. Gây thêm sát thương lên con đang chảy máu.', [5, 7, 10], '%'],
    acceleratedpreydrive: ['Bản năng săn mồi', 'cb', 'Chỉ loài ăn thịt. Gây thêm sát thương lên con vật còn dưới 35% máu — kết liễu nhanh hơn.', [10, 15, 20], '%'],
    hypermetabolicinanition: ['Liều mạng', 'cb', 'Chỉ loài ăn thịt. Càng đói thì cắn càng đau (bản cũ tính theo máu thấp; game đã đổi sang mức đói).', [15, 20, 25], '%', [2, 4]],
    congenitalhypoalgesia: ['Chịu đau', 'cb', 'Nhận ít sát thương hơn khi bị loài TO hơn mình đánh. Rất đáng cho loài nhỏ / vừa.', [15, 20, 25], '%'],
    truculency: ['Hung hăng', 'cb', 'Chỉ loài ăn cỏ / ăn tạp. Dễ hất văng con đang bám trên lưng hơn.', [5, 10, 15], '%'],
    tactileendurance: ['Hất mạnh', 'cb', 'Chỉ loài ăn cỏ / ăn tạp. Chuyển một phần sát thương nhận vào thành thể lực — bị đánh vẫn còn sức chạy.', [25, 35, 50], '%', [2, 4]],
    cannibalistic: ['Ăn đồng loại', 'cb', 'Chỉ loài ăn thịt (không có cho Deinosuchus, Ceratosaurus). Đồng loại thành con mồi ưa thích, ăn được dinh dưỡng tốt.', null, '', [2, 4]],
    efficientdigestion: ['Tiêu hoá tốt', 'an', 'Thanh đói giảm chậm hơn — đi xa, đánh lâu mà ít phải tìm đồ ăn.', [20, 25, 30], '%'],
    enhanceddigestion: ['Tiêu hoá nâng cao', 'an', 'Ba chỉ số dinh dưỡng giảm chậm hơn, dễ giữ dinh dưỡng tốt để lên Prime. Mở khoá: giữ dinh dưỡng tốt 60 phút.', [10, 15, 25], '%', [2, 3]],
    sustainedhydration: ['Giữ nước lâu', 'an', 'Thanh khát giảm chậm hơn — hợp vùng khô, ít nước.', [20, 25, 30], '%'],
    heightenedghrelin: ['Ăn khoẻ', 'an', 'Ăn quá no được nhiều hơn mỗi lần, no lâu hơn trước khi đi xa. Mở khoá: giữ đói trên 80% trong 30 phút.', [25, 50, 75], '%', [2]],
    hematophagy: ['Hút máu', 'an', 'Chỉ loài ăn thịt. Ăn xác được hồi thêm thanh khát — ít phải ra sông uống.', [15, 25, 35], '%'],
    xerocoleadaptation: ['Thích nghi khô hạn', 'an', 'Chỉ loài ăn cỏ / ăn tạp. Ăn cây được hồi thêm thanh khát.', [15, 20, 25], '%'],
    reabsorption: ['Tái hấp thu nước', 'an', 'Hồi nước từ từ khi trời mưa hoặc khi bơi trong nước ngọt.', [1, 2, 3], ' mức'],
    reniculatekidneys: ['Thận lọc muối', 'an', 'Uống được nước mặn (nước biển). Mở khoá: uống nước mặn cho tới khi hết trạng thái thiếu nước.', null, '', [2, 3]],
    featherweight: ['Nhẹ bước', 'dc', 'Dấu chân biến mất nhanh hơn — kẻ săn khó lần theo.', [50, 50, 50], '%'],
    wader: ['Lội nước', 'dc', 'Ít bị chậm khi đi trong nước nông — qua sông, đầm lầy nhanh hơn.', [25, 50, 75], '%'],
    hydrodynamic: ['Bơi giỏi', 'dc', 'Bơi nhanh hơn. Hợp loài hay xuống nước như Spino, Deino.', [15, 20, 25], '%'],
    increasedinspiratorycapacity: ['Phổi lớn', 'dc', 'Tăng lượng ô-xy — lặn được lâu hơn trước khi ngạt.', [15, 20, 25], '%'],
    multichamberedlungs: ['Phổi nhiều ngăn', 'dc', 'Thể lực hồi nhanh hơn sau khi chạy / bơi nhanh liên tục. Mở khoá: tiêu 4.500 thể lực khi chạy hoặc bơi nhanh.', [5, 10, 15], '%', [2, 3]],
    reinforcedtendons: ['Gân chắc', 'dc', 'Nhảy (và Pteranodon cất cánh) tốn ít thể lực hơn. Mở khoá: nhảy 50 lần.', [25, 35, 50], '%'],
    enlargedmeniscus: ['Sụn gối lớn', 'dc', 'Ngã từ trên cao thì trừ thể lực trước, hết thể lực mới trừ máu — ít bị gãy chân vì ngã.', null],
    submergedopticalretention: ['Mắt dưới nước', 'dc', 'Nhìn xa hơn khi ở dưới nước.', [5, 10, 20], '%'],
    augmentedtapetum: ['Mắt nhìn đêm', 'dc', 'Chỉ loài ăn thịt. Nhìn rõ hơn vào ban đêm. Mở khoá: hạ người chơi vào ban đêm.', [1, 2, 3], ' mức', [2]],
    hypervigilance: ['Cảnh giác cao', 'dc', 'Chỉ loài ăn cỏ / ăn tạp. Xoay camera thoải mái hơn khi đang ăn / uống, nghe tiếng bước chân rõ hơn.', [50, 60, 70], '%'],
    infrasoundcommunication: ['Gọi hạ âm', 'dc', 'Gõ chat gây ít tiếng ồn hơn — nói chuyện mà con khác khó nghe thấy.', [50, 60, 70], '%'],
    barometricsensitivity: ['Cảm nhận thời tiết', 'dc', 'Chỉ loài ăn cỏ / ăn tạp. Được báo trước khi sắp có bão hoặc hạn hán.', null],
    advancedgestation: ['Sinh sản nhanh', 'ss', 'Chỉ con cái. Mang trứng, ấp trứng và chờ lứa sau nhanh hơn.', [50, 75, 75], '%', null, 'f'],
    prolificreproduction: ['Sinh sản khoẻ', 'ss', 'Chỉ con cái. Con non hồi phục tốt hơn, cần ít thức ăn hơn và lớn nhanh hơn. Mở khoá: ấp nở và nuôi con.', null, '', [2], 'f'],
    parthenogenesis: ['Sinh sản đơn tính', 'ss', 'Chỉ con cái. Làm tổ đẻ trứng không cần bạn đời. Không di truyền cho con.', null, '', [2], 'f'],
    sequentialhermaphroditism: ['Đổi giới tính', 'ss', 'Đổi giới tính (đực ↔ cái) một lần. Không di truyền cho con.', null],
    socialbehavior: ['Sống bầy đàn', 'ss', 'Chỉ loài ăn cỏ / ăn tạp, khi là trưởng nhóm. Nhóm chứa được nhiều thành viên hơn.', [1.5, 2, 3], '×']
  };
  MD.heightenedgrelin = MD.heightenedghrelin;
  var MD_NOCANNI = /deinosuchus|ceratosaurus/i;
  function mdRow(n) { return MD[mutKey(n)] || null; }
  function mdSlots(n) { var r = mdRow(n); return r && r[5] ? r[5].map(function (s) { return s - 1; }) : null; } // chỉ số 0–3
  function mdSlotOK(n, i) { var s = mdSlots(n); return !s || s.indexOf(i) >= 0; }

  var WEB = { me: null };
  function vnPaneOn() {} function vnPaneOff() {}
  function tramCode() { return WEB.me ? 'web' : ''; }
  function tramPost(path, body) {
    return fetch('/api', { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) })
      .then(function (r) { return r.json().catch(function () { return { ok: false, message: 'Lỗi máy chủ (' + r.status + ').' }; }); })
      .then(function (r) { if (r && r.code === 'login') { WEB.me = null; webBar(); } if (r && r.bal != null) webBal(r.bal); return r; });
  }
  /* ---------- 8/12: tab CỬA HÀNG — mua bằng ULTRA: nước, thể lực, dinh dưỡng, chữa gãy xương, Prime, xác khủng long, khủng long (vào thẳng kho), skin.
     Giá + bật/tắt từng món do CHỦ SERVER đặt ngay trong tab này (nút CÀI ĐẶT GIÁ), Trạm lưu lại, đổi lúc nào cũng được. */
  var SH = { on: false, el: null, list: null, cat: 'all', busy: '', cfg: null, msg: '' };
  function shPost(op, b) {
    if (typeof tramPost !== 'function' || typeof tramCode !== 'function' || !tramCode()) return Promise.resolve({ ok: false, code: 'no_code', message: 'Đăng nhập Steam để mua hàng.' });
    return tramPost('/v1/shop', Object.assign({ op: op }, b || {})).catch(function () { return { ok: false, message: 'Không kết nối được Trạm.' }; });
  }
  function shEsc(s) { return String(s == null ? '' : s).replace(/[&<>"']/g, function (c) { return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]; }); }
  function shNum(n) { return Math.round(Number(n) || 0).toLocaleString('vi-VN'); }
  var SH_CAT = [['all', 'Tất cả'], ['care', 'Chăm sóc'], ['food', 'Thức ăn'], ['dino', 'Khủng long'], ['skin', 'Skin']];
  var SH_SVG = {
    water: '<path d="M12 3c3 4 6 7.5 6 11a6 6 0 0 1-12 0c0-3.5 3-7 6-11z"/>',
    stam: '<path d="M13 2 4 14h7l-1 8 9-12h-7z"/>',
    diet: '<path d="M12 21c-5-3-8-7-8-11a5 5 0 0 1 8-4 5 5 0 0 1 8 4c0 4-3 8-8 11z"/><path d="M12 6v9"/>',
    bone: '<path d="M7 17 17 7"/><circle cx="5.5" cy="18.5" r="2"/><circle cx="8" cy="21" r="1.5"/><circle cx="18.5" cy="5.5" r="2"/><circle cx="16" cy="3" r="1.5"/>',
    prime: '<path d="M3 8l4 4 5-7 5 7 4-4-2 11H5z"/>',
    body: '<path d="M4 15c2-5 6-7 10-7 3 0 5 1 6 3l-3 1-1 4H8l-4-1z"/><path d="M9 16v3M14 16v3"/>',
    dino: '<path d="M4 20v-5c0-4 3-7 7-7h2l2-4 3 1-1 4c2 1 3 3 3 5v6"/><path d="M8 20v-3M16 20v-3"/>',
    skin: '<circle cx="12" cy="12" r="9"/><circle cx="8.5" cy="10" r="1.3"/><circle cx="12" cy="7.5" r="1.3"/><circle cx="15.5" cy="10" r="1.3"/><path d="M12 21c-1.5-2 0-4 2-4h2a3 3 0 0 0 3-3"/>'
  };
  /* 8/12: HÌNH MINH HOẠ cho từng món (vẽ bằng SVG, không cần tải ảnh) */
  var SH_CARN = /tyranno|rex|allo|carno|cerato|utah|raptor|herrera|omni|dilo|troodon|deino|sucho|spino|giga|acro/i;
  function shRex(f, acc, extra) {
    return '<g>' + '<path d="M6 66 Q48 52 94 50 L94 68 Q48 72 6 66Z" fill="' + f + '"/>' +
      '<path d="M100 66 Q88 86 98 96 L101 110 L92 114 L114 114 L111 96 Q118 82 114 66Z" fill="' + f + '" opacity=".75"/>' +
      '<ellipse cx="106" cy="58" rx="32" ry="18" fill="' + f + '"/>' +
      '<path d="M88 66 Q78 88 88 98 L90 110 L80 114 L104 114 L100 96 Q106 82 104 68Z" fill="' + f + '"/>' +
      '<path d="M122 46 Q138 34 152 32 L184 34 Q194 37 192 46 L180 50 L190 55 Q187 62 174 60 L152 58 Q140 62 130 68Z" fill="' + f + '"/>' +
      '<path d="M134 64 l9 6 l-3 3" stroke="' + f + '" stroke-width="3" fill="none" stroke-linecap="round"/>' +
      (extra || '') + '<circle cx="166" cy="40" r="2.6" fill="' + acc + '"/></g>';
  }
  function shTrice(f, acc, extra) {
    return '<g>' + '<path d="M6 60 Q32 50 56 54 L56 68 Q32 68 6 60Z" fill="' + f + '"/>' +
      '<rect x="62" y="70" width="14" height="40" rx="5" fill="' + f + '" opacity=".75"/><rect x="112" y="70" width="14" height="40" rx="5" fill="' + f + '" opacity=".75"/>' +
      '<ellipse cx="94" cy="62" rx="46" ry="25" fill="' + f + '"/>' +
      '<rect x="74" y="72" width="15" height="40" rx="5" fill="' + f + '"/><rect x="124" y="72" width="15" height="40" rx="5" fill="' + f + '"/>' +
      '<path d="M128 40 Q148 16 162 38 Q166 56 154 70 Q140 66 130 60Z" fill="' + f + '" opacity=".85"/>' +
      '<path d="M140 52 L184 58 Q190 64 180 72 L152 76 Q140 72 138 60Z" fill="' + f + '"/>' +
      '<path d="M158 50 L194 32 L166 56Z M150 48 L184 30 L158 54Z M178 60 l9 -9 l-2 11z" fill="' + acc + '"/>' +
      (extra || '') + '<circle cx="160" cy="58" r="2.4" fill="' + acc + '"/></g>';
  }
  function shHue(s) { var h = 0; for (var i = 0; i < s.length; i++) h = (h * 31 + s.charCodeAt(i)) % 360; return h; }
  function shArt(it) {
    var id = 'a' + String(it.id).replace(/[^a-z0-9]/gi, ''), G = function (n, a, b, x) { return '<linearGradient id="' + id + n + '" x1="0" y1="0" x2="' + (x ? 1 : 0) + '" y2="' + (x ? 0 : 1) + '"><stop offset="0" stop-color="' + a + '"/><stop offset="1" stop-color="' + b + '"/></linearGradient>'; }, U = function (n) { return 'url(#' + id + n + ')'; };
    var sv = function (vb, defs, body) { return '<svg viewBox="' + vb + '" xmlns="http://www.w3.org/2000/svg"><defs>' + defs + '</defs>' + body + '</svg>'; };
    var glow = '#8eecf5', art;
    if (it.id === 'water') { glow = '#4fc3ff'; art = sv('0 0 100 100', G('g', '#bff3ff', '#1677d2'), '<path d="M50 10C62 28 76 42 76 60a26 26 0 0 1-52 0c0-18 14-32 26-50z" fill="' + U('g') + '"/><path d="M38 52c-2 8 0 16 8 20" stroke="#fff" stroke-width="4" stroke-linecap="round" fill="none" opacity=".75"/><ellipse cx="50" cy="94" rx="26" ry="3.5" fill="#4fc3ff" opacity=".35"/>'); }
    else if (it.id === 'stam') { glow = '#ffcf3a'; art = sv('0 0 100 100', G('g', '#fff2a8', '#ff8a1a'), '<path d="M58 6 22 56h24l-8 38 40-54H52z" fill="' + U('g') + '" stroke="#fff6c8" stroke-width="2" stroke-linejoin="round"/>'); }
    else if (it.id === 'diet') { glow = '#9cf07a'; art = sv('0 0 100 100', G('a', '#ffe48a', '#e0a21a') + G('b', '#ff9a8a', '#c8322a') + G('c', '#c8ff9a', '#3fa83a'), '<circle cx="50" cy="30" r="20" fill="' + U('a') + '"/><circle cx="30" cy="66" r="20" fill="' + U('b') + '"/><circle cx="70" cy="66" r="20" fill="' + U('c') + '"/><g fill="#fff" opacity=".55"><circle cx="43" cy="23" r="5"/><circle cx="23" cy="59" r="5"/><circle cx="63" cy="59" r="5"/></g>'); }
    else if (it.id === 'bone') { glow = '#7ef0b0'; art = sv('0 0 100 100', G('g', '#ffffff', '#cfd6dc'), '<g transform="rotate(-35 50 50)"><path d="M22 40a9 9 0 1 1 10-10h36a9 9 0 1 1 10 10v20a9 9 0 1 1-10 10H32a9 9 0 1 1-10-10z" fill="' + U('g') + '" stroke="#9aa5ae" stroke-width="1.5"/><rect x="42" y="34" width="16" height="32" rx="3" fill="#3fd98a"/><path d="M50 42v16M42 50h16" stroke="#fff" stroke-width="4" stroke-linecap="round"/></g>'); }
    else if (it.id === 'prime') { glow = '#ffd45e'; art = sv('0 0 100 100', G('g', '#fff0a8', '#d99a1a'), '<path d="M14 34l18 16 18-28 18 28 18-16-8 46H22z" fill="' + U('g') + '" stroke="#fff3c0" stroke-width="2" stroke-linejoin="round"/><rect x="22" y="80" width="56" height="8" rx="3" fill="#c98a10"/><circle cx="50" cy="56" r="6" fill="#e2384a"/><circle cx="32" cy="62" r="4" fill="#3fa8ff"/><circle cx="68" cy="62" r="4" fill="#3fd98a"/>'); }
    else if (it.id === 'body' || it.cat === 'food') { glow = '#ff7a5a'; art = sv('0 0 100 100', G('g', '#ff8f7a', '#a82a22'), '<path d="M30 24c20-10 46 2 50 24 4 20-12 34-30 34-10 0-16-4-22-10-8-8-12-22 2-48z" fill="' + U('g') + '"/><path d="M44 38c8-4 18 0 20 8" stroke="#ffd0c4" stroke-width="5" stroke-linecap="round" fill="none" opacity=".7"/><path d="M30 70l-14 14" stroke="#f3eee2" stroke-width="9" stroke-linecap="round"/><circle cx="13" cy="80" r="6" fill="#f3eee2"/><circle cx="20" cy="88" r="6" fill="#f3eee2"/>'); }
    else if (it.cat === 'dino') { glow = '#7ee08a'; art = sv('0 0 100 100', G('g', '#d8ffd0', '#3f9a52'), '<g fill="' + U('g') + '"><ellipse cx="50" cy="68" rx="17" ry="15"/><ellipse cx="29" cy="44" rx="7" ry="15" transform="rotate(-32 29 44)"/><ellipse cx="50" cy="34" rx="7.5" ry="17"/><ellipse cx="71" cy="44" rx="7" ry="15" transform="rotate(32 71 44)"/><path d="M20 30l-4-10 10 6zM50 15l-3-11 6 0zM80 30l4-10-10 6z"/></g><ellipse cx="44" cy="63" rx="6" ry="4" fill="#fff" opacity=".45"/>'); }
    else if (it.cat === 'skin') {
      var k = String(it.id);
      if (/death/i.test(k)) { glow = '#ff3b3b'; art = sv('0 0 100 100', G('g', '#ffffff', '#c9ccd2'), '<path d="M50 12c-20 0-34 14-34 32 0 11 5 19 12 24v12c0 3 2 5 5 5h34c3 0 5-2 5-5V68c7-5 12-13 12-24 0-18-14-32-34-32z" fill="' + U('g') + '"/><ellipse cx="37" cy="46" rx="9" ry="10" fill="#c8121c"/><ellipse cx="63" cy="46" rx="9" ry="10" fill="#c8121c"/><path d="M50 56l-5 10h10z" fill="#1a1a1f"/><path d="M38 76v8M46 76v8M54 76v8M62 76v8" stroke="#1a1a1f" stroke-width="3"/>'); }
      else if (/cyber/i.test(k)) { glow = '#00e5ff'; art = sv('0 0 100 100', G('g', '#1b2a6a', '#0b1030'), '<rect x="26" y="26" width="48" height="48" rx="6" fill="' + U('g') + '" stroke="#00e5ff" stroke-width="3"/><rect x="38" y="38" width="24" height="24" rx="3" fill="none" stroke="#ff3df2" stroke-width="3"/><g stroke="#00e5ff" stroke-width="3" stroke-linecap="round"><path d="M36 26V12M50 26V8M64 26V12M36 74v14M50 74v18M64 74v14M26 36H12M26 50H8M26 64H12M74 36h14M74 50h18M74 64h14"/></g><circle cx="50" cy="50" r="5" fill="#ff3df2"/>'); }
      else if (/c_u_v_ng|rainbow|cau_vong|cauvong/i.test(k)) { glow = '#ff7ad9'; var cols = ['#ff4d4d', '#ffb84d', '#fff04d', '#4dff88', '#4db8ff', '#b84dff']; art = sv('0 0 100 100', '', cols.map(function (cl, i) { var r = 44 - i * 6; return '<path d="M' + (50 - r) + ' 74a' + r + ' ' + r + ' 0 0 1 ' + (2 * r) + ' 0" fill="none" stroke="' + cl + '" stroke-width="6"/>'; }).join('') + '<ellipse cx="20" cy="76" rx="14" ry="7" fill="#fff" opacity=".9"/><ellipse cx="80" cy="76" rx="14" ry="7" fill="#fff" opacity=".9"/>'); }
      else if (/yakuza/i.test(k)) { glow = '#ff4040'; art = sv('0 0 100 100', G('g', '#f2f4f7', '#9aa3ad'), '<g transform="rotate(45 50 50)"><rect x="47" y="6" width="6" height="62" rx="2" fill="' + U('g') + '"/><rect x="40" y="66" width="20" height="5" rx="2" fill="#e8b84a"/><rect x="46" y="71" width="8" height="22" rx="2" fill="#c8121c"/></g><g transform="rotate(-45 50 50)"><rect x="47" y="6" width="6" height="62" rx="2" fill="' + U('g') + '"/><rect x="40" y="66" width="20" height="5" rx="2" fill="#e8b84a"/><rect x="46" y="71" width="8" height="22" rx="2" fill="#c8121c"/></g><circle cx="50" cy="50" r="9" fill="#c8121c" stroke="#e8b84a" stroke-width="2"/>'); }
      else { var h = shHue(k); glow = 'hsl(' + h + ',85%,60%)'; art = sv('0 0 100 100', '', '<path d="M50 12C28 12 12 28 12 48s16 38 34 38c5 0 7-3 7-7s-3-6 0-9 9-1 13-3c8-3 22-10 22-25C88 24 72 12 50 12z" fill="hsl(' + h + ',45%,85%)"/><circle cx="32" cy="44" r="7" fill="hsl(' + h + ',85%,55%)"/><circle cx="46" cy="28" r="7" fill="hsl(' + ((h + 60) % 360) + ',85%,55%)"/><circle cx="66" cy="32" r="7" fill="hsl(' + ((h + 120) % 360) + ',85%,55%)"/><circle cx="72" cy="52" r="7" fill="hsl(' + ((h + 200) % 360) + ',85%,55%)"/>'); }
    } else art = sv('0 0 24 24', '', '<g fill="none" stroke="#8eecf5" stroke-width="1.6">' + (SH_SVG[it.id] || SH_SVG.diet) + '</g>');
    return { svg: art, glow: glow };
  }
  function shIcon(it) { var k = SH_SVG[it.id] ? it.id : it.cat === 'dino' ? 'dino' : it.cat === 'skin' ? 'skin' : it.cat === 'food' ? 'body' : 'diet'; return '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round">' + SH_SVG[k] + '</svg>'; }
  function shCss() {
    if (document.getElementById('vnut-sh-css')) return;
    var T = 'html body #vnut-sh#vnut-sh', H = 'Oswald,Impact,"Segoe UI",sans-serif', U = 'Montserrat,Inter,"Segoe UI",sans-serif';
    var css = T + '{position:fixed;left:var(--sbw,330px);top:0;right:0;bottom:0;z-index:2147483640;display:none;flex-direction:column;gap:16px;padding:22px 30px;box-sizing:border-box;font:15px/1.45 ' + U + ';color:#c9f7fb;overflow:hidden;background:#142428!important}' +
      'html.vnut-xsh.vnut-xsh body #vnut#vnut#vnut#vnut{content-visibility:hidden!important;visibility:hidden!important;pointer-events:none!important}' +
      T + ' *{box-sizing:border-box}' + T + ' button,' + T + ' input,' + T + ' select{font-family:' + U + '}' +
      T + ' .sh-hd{display:flex;align-items:flex-end;gap:18px}' + T + ' .sh-hd h2{margin:0;font:700 40px ' + H + ';color:#8eecf5;letter-spacing:.08em;text-transform:uppercase;text-shadow:0 0 18px rgba(142,236,245,.35);line-height:1}' + T + ' .sh-hd p{margin:0 0 4px;color:#6fb3bb;font-size:13px}' +
      T + ' .sh-sp{flex:1}' + T + ' .sh-bal{padding:9px 16px;border:1px solid rgba(142,236,245,.55);border-radius:4px;font-weight:700;font-size:18px;color:#c9f7fb;white-space:nowrap}' + T + ' .sh-bal small{font-size:12px;color:#8fd6de;font-weight:500}' +
      T + ' .sh-btn{height:42px;padding:0 16px;border:1px solid rgba(142,236,245,.55);border-radius:4px;background:transparent;color:#8eecf5;font-weight:700;font-size:13px;letter-spacing:.06em;cursor:pointer}' + T + ' .sh-btn:hover{border-color:#8eecf5}' + T + ' .sh-btn:disabled{opacity:.45;cursor:default}' +
      T + ' .sh-grid .sh-pri:disabled{background:rgba(142,236,245,.12);color:#8fd6de;border:1px solid rgba(142,236,245,.3);opacity:1;font-variant-numeric:tabular-nums;cursor:not-allowed}' + T + ' .sh-pri{border:0;background:linear-gradient(180deg,#c9f7fb,#8eecf5);color:#021014}' + T + ' .sh-pri:hover{filter:brightness(1.06)}' +
      T + ' .sh-cats{display:flex;gap:6px;border-bottom:1px solid rgba(142,236,245,.25);padding-bottom:12px}' + T + ' .sh-cats button{padding:9px 18px;border:1px solid transparent;text-transform:uppercase;letter-spacing:.08em;font-weight:700;border-radius:6px;background:transparent;color:#8fd6de;font-size:14px;cursor:pointer}' + T + ' .sh-cats button:hover{color:#c9f7fb}' + T + ' .sh-cats button.on{background:#8eecf5;color:#021014;font-weight:700}' +
      T + ' .sh-body{flex:1;min-height:0;overflow-y:auto;scrollbar-width:thin;scrollbar-color:rgba(142,236,245,.55) transparent;padding-right:4px}' +
      T + ' .sh-grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(230px,1fr));gap:14px}' +
      T + ' .sh-it{position:relative;display:flex;flex-direction:column;gap:10px;padding:18px;border:1px solid rgba(142,236,245,.25);border-radius:6px;background:#0a181b;transition:border-color .15s}' + T + ' .sh-it:hover{border-color:rgba(142,236,245,.55)}' + T + ' .sh-it.off{opacity:.5}' +
      T + ' .sh-ic{width:54px;height:54px;border-radius:50%;display:grid;place-items:center;border:1px solid rgba(142,236,245,.35);color:#8eecf5;background:radial-gradient(circle at 40% 35%,#06262a,#000)}' + T + ' .sh-ic svg{width:28px;height:28px}' +
      T + ' .sh-nm{font:600 21px/1.2 ' + H + ';color:#c9f7fb;letter-spacing:.03em;text-transform:uppercase}' + T + ' .sh-ds{font-size:12.5px;color:#6fb3bb;min-height:18px}' +
      T + ' .sh-ft{margin-top:auto;display:flex;align-items:center;justify-content:space-between;gap:10px}' + T + ' .sh-pr{font-weight:800;font-size:19px;color:#8eecf5}' + T + ' .sh-pr small{font-size:11px;color:#8fd6de;font-weight:600;margin-left:3px}' +
      T + ' .sh-tag{position:absolute;top:14px;right:14px;font-size:10.5px;letter-spacing:.12em;color:#8fd6de;border:1px solid rgba(142,236,245,.25);border-radius:4px;padding:2px 7px}' +
      T + ' .sh-e{padding:40px 10px;text-align:center;color:#6fb3bb}' +
      T + ' .sh-pop{position:absolute;inset:0;display:none;place-items:center;background:rgba(5,5,7,.72);z-index:5}' + T + ' .sh-pop.on{display:grid}' +
      T + ' .sh-dlg{width:min(460px,92%);max-height:88%;overflow:auto;display:flex;flex-direction:column;gap:14px;padding:26px;border:1px solid rgba(142,236,245,.35);border-radius:4px;background:#020809;box-shadow:0 30px 80px rgba(0,0,0,.6),0 0 30px rgba(142,236,245,.12)}' + T + ' .sh-dlg h3{margin:0;font:700 26px ' + H + ';color:#8eecf5;letter-spacing:.06em;text-transform:uppercase}' + T + ' .sh-dlg p{margin:0;color:#8fd6de}' +
      T + ' .sh-row{display:flex;gap:10px}' + T + ' .sh-row>*{flex:1}' + T + ' .sh-lb{font-size:11px;letter-spacing:.14em;text-transform:uppercase;color:#6fb3bb}' +
      T + ' .sh-in{height:42px;padding:0 12px;border:1px solid rgba(142,236,245,.55);border-radius:4px;background:#000;color:#e8fdff;font-size:15px;outline:none;width:100%}' + T + ' .sh-in:focus{border-color:#8eecf5}' +
      T + ' .sh-seg{display:flex;gap:6px}' + T + ' .sh-seg button{flex:1;height:42px;border:1px solid rgba(142,236,245,.55);border-radius:4px;background:transparent;color:#8fd6de;cursor:pointer;font-weight:600}' + T + ' .sh-seg button.on{background:#8eecf5;color:#021014;border-color:#8eecf5}' +
      T + ' .sh-ok{color:#8fd6a6}' + T + ' .sh-bad{color:#ec9a8a}' +
      T + ' .sh-cfg{width:min(980px,96%)}' + T + ' .sh-tb{width:100%;border-collapse:collapse;font-size:13.5px}' + T + ' .sh-tb th{text-align:left;font-size:11px;letter-spacing:.12em;color:#6fb3bb;font-weight:600;padding:6px 6px;border-bottom:1px solid rgba(142,236,245,.25)}' + T + ' .sh-tb td{padding:5px 6px;border-bottom:1px solid rgba(142,236,245,.12);vertical-align:middle}' + T + ' .sh-tb .sh-in{height:34px;font-size:13.5px}' + T + ' .sh-tb input[type=checkbox]{width:18px;height:18px;accent-color:#8eecf5}' +
      T + ' .sh-x{width:34px;height:34px;border:1px solid rgba(142,236,245,.55);border-radius:6px;background:transparent;color:#ec9a8a;cursor:pointer}' +
      T + ' .sh-add{display:grid;grid-template-columns:1.4fr .7fr .7fr auto;gap:8px;align-items:end}';
    css += T + ' .sh-grid{grid-template-columns:repeat(auto-fill,minmax(250px,1fr));gap:16px}' + T + ' .sh-it{padding:0;gap:0;overflow:hidden;transition:border-color .2s,box-shadow .2s,transform .2s}' +
      T + ' .sh-it:hover{border-color:var(--gl);box-shadow:0 0 26px color-mix(in srgb,var(--gl) 28%,transparent);transform:translateY(-2px)}' +
      T + ' .sh-art{position:relative;aspect-ratio:16/10;display:grid;place-items:center;overflow:hidden;background:radial-gradient(55% 65% at 50% 55%,color-mix(in srgb,var(--gl) 32%,transparent),transparent 72%),repeating-linear-gradient(0deg,rgba(142,236,245,.035) 0 1px,transparent 1px 3px),linear-gradient(180deg,#0e2226,#071417);border-bottom:1px solid rgba(142,236,245,.18)}' +
      T + ' .sh-art svg{width:58%;height:76%;overflow:visible;filter:drop-shadow(0 0 14px color-mix(in srgb,var(--gl) 70%,transparent)) drop-shadow(0 10px 12px rgba(0,0,0,.6));transition:transform .3s}' +
      T + ' .sh-it:hover .sh-art svg{transform:scale(1.08) translateY(-3px)}' +
      T + ' .sh-chip{position:absolute;top:10px;left:10px;padding:3px 9px;border:1px solid var(--gl);border-radius:3px;background:rgba(0,0,0,.55);color:var(--gl);font:700 10.5px ' + U + ';letter-spacing:.14em;text-transform:uppercase}' +
      T + ' .sh-art .sh-tag{top:10px;right:10px;background:rgba(0,0,0,.6)}' +
      T + ' .sh-inf{flex:1;display:flex;flex-direction:column;gap:6px;padding:14px 16px 16px}' + T + ' .sh-ft{margin-top:8px}';
    css += T + ' .sh-body{flex:1;min-height:0;overflow:hidden;padding:0}' + T + ' .sh-cols{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:20px;height:100%}' +
      T + ' .sh-col{display:flex;flex-direction:column;min-height:0;border:1px solid rgba(142,236,245,.18);border-radius:8px;background:rgba(0,0,0,.12)}' +
      T + ' .sh-colh{display:flex;align-items:center;justify-content:space-between;gap:10px;padding:14px 16px;border-bottom:1px solid rgba(142,236,245,.2)}' + T + ' .sh-colh b{font:700 26px ' + H + ';letter-spacing:.08em;text-transform:uppercase;color:#8eecf5;text-shadow:0 0 14px rgba(142,236,245,.3)}' + T + ' .sh-colh .sh-btn{height:34px;padding:0 12px;font-size:12px}' +
      T + ' .sh-list{flex:1;min-height:0;overflow-y:auto;display:flex;flex-direction:column;gap:12px;padding:14px;scrollbar-width:thin;scrollbar-color:rgba(142,236,245,.4) transparent}' +
      T + ' .sh-list .sh-it{flex-direction:row;flex:none;min-height:150px}' + T + ' .sh-list .sh-art{flex:none;width:130px;aspect-ratio:auto;align-self:stretch;border-bottom:0;border-right:1px solid rgba(142,236,245,.18)}' + T + ' .sh-list .sh-art svg{width:74%;height:74%}' +
      T + ' .sh-list .sh-inf{padding:12px 14px;gap:4px;min-width:0}' + T + ' .sh-list .sh-chip{position:static;align-self:flex-start;margin-bottom:2px}' + T + ' .sh-list .sh-nm{font-size:20px}' +
      T + ' .sh-acts{display:flex;gap:8px;margin-left:auto}' + T + ' .sh-list .sh-ft{flex-wrap:wrap;gap:8px}' + T + ' .sh-list .sh-btn{white-space:nowrap}' + T + ' .sh-list .sh-pri{height:42px;padding:0 16px}' + T + ' .sh-gia{height:42px;padding:0 12px;font-size:12px}' + T + ' .sh-del{color:#ec9a8a;border-color:rgba(236,154,138,.5)}' + T + ' .sh-list .sh-e{padding:30px 10px}';
    css += T + ' .sh-mg{display:grid;grid-template-columns:1fr 1fr;gap:8px}' + T + ' .sh-mg label{display:flex;flex-direction:column;gap:3px}' + T + ' .sh-mg label span{font-size:11px;color:#6fb3bb;letter-spacing:.1em}' + T + ' .sh-mg .sh-in{height:38px;font-size:13px}';
    var st = document.createElement('style'); st.id = 'vnut-sh-css'; st.textContent = css; (document.head || document.documentElement).appendChild(st);
  }
  function shBox() {
    if (SH.el && SH.el.isConnected) return SH.el;
    var o = document.createElement('div'); o.id = 'vnut-sh'; o.setAttribute('translate', 'no');
    o.innerHTML = '<div class="sh-body"></div><div class="sh-pop"><div class="sh-dlg"></div></div>';
    document.body.appendChild(o); SH.el = o;
    o.addEventListener('click', function (e) {
      var b = e.target.closest && e.target.closest('[data-sh]'); if (!b || b.disabled) { if (e.target.classList && e.target.classList.contains('sh-pop') && !SH.busy) shClose(); return; }
      var a = b.getAttribute('data-sh');
            if (a === 'buy') return shAsk(b.getAttribute('data-id'));
      if (a === 'close') return shClose();
      if (a === 'sex') { b.parentNode.querySelectorAll('button').forEach(function (x) { x.classList.toggle('on', x === b); }); return; }
      if (a === 'go') return shBuy(b.getAttribute('data-id'), b);
      if (a === 'edit') return shEdit(b.getAttribute('data-id'));
      if (a === 'add') return shAdd(b.getAttribute('data-k'));
      if (a === 'esave') return shEditSave(b, b.getAttribute('data-id'));
      if (a === 'edel') return shEditDel(b, b.getAttribute('data-id'));
      if (a === 'asave') return shAddSave(b, b.getAttribute('data-k'));
      if (a === 'cdel') { var i = +b.getAttribute('data-i'); shCfgRead(); SH.cfg.items.splice(i, 1); shCfgPaint(); return; }
      if (a === 'cadd') return shCfgAdd(b.getAttribute('data-k'));
      if (a === 'csave') return shCfgSave(b);
    });
    return o;
  }
  function shBal(v) { if (!SH.el) return; var e = SH.el.querySelector('.sh-bal'); if (e) e.innerHTML = (v == null ? '—' : shNum(v)) + ' <small>ULTRA</small>'; }
  function shLoad() {
    return shPost('list').then(function (r) {
      if (r && r.ok) { SH.list = r; SH.msg = ''; SH.cd = SH.cd || {}; r.items.forEach(function (x) { if (x.cd > 0) SH.cd[x.id] = Date.now() + x.cd * 1000; }); } else if (!SH.list) SH.msg = r && r.message && r.message !== 'Không có.' ? r.message : 'Cửa hàng chưa mở — đang chờ cập nhật máy chủ.';
      shPaint();
    });
  }
  function shDesc(it) {
    if (it.cat === 'dino') return 'Vào thẳng kho · ' + (it.growth || 100) + '% trưởng thành';
    if (it.cat === 'skin') return (it.sp ? 'Cho ' + it.sp + ' · ' : '') + (it.uses > 1 ? it.uses + ' lần dùng' : '1 lần dùng');
    if (it.pick === 'species') return 'Chọn loài · thả ngay cạnh bạn để ăn';
    return { body: 'Xác 1 con Triceratops trưởng thành · thả ngay cạnh bạn để ăn', water: 'Làm đầy cơn khát', stam: 'Hồi đầy thể lực', diet: 'Làm đầy cả 3 chất dinh dưỡng', bone: 'Chữa lành chân và đầu bị gãy', prime: 'Set Prime cho con đang chơi' }[it.id] || 'Dùng cho con đang chơi';
  }
  function shLeft(id) { var t = SH.cd && SH.cd[id]; return t ? Math.max(0, Math.ceil((t - Date.now()) / 1000)) : 0; }
  function shClock(n) { return Math.floor(n / 60) + ':' + ('0' + n % 60).slice(-2); }
  function shBuyBtn(id) { var n = shLeft(id); return '<button class="sh-btn sh-pri" data-sh="buy" data-id="' + shEsc(id) + '"' + (n ? ' disabled title="Mỗi 10 phút mua được 1 lần"' : '') + '>' + (n ? 'CHỜ ' + shClock(n) : 'MUA') + '</button>'; }
  setInterval(function () { // 8/12: đếm ngược nút MUA đang khoá 10 phút
    if (!SH.on || !SH.el || !SH.cd) return;
    SH.el.querySelectorAll('.sh-grid [data-sh=buy]').forEach(function (b) { var n = shLeft(b.getAttribute('data-id')); if (n) { b.disabled = true; b.textContent = 'CHỜ ' + shClock(n); } else if (b.disabled) { b.disabled = false; b.textContent = 'MUA'; b.removeAttribute('title'); } });
  }, 1000);
  function shCard(x, own) {
    var A = shArt(x), TAG = { care: 'Chăm sóc', food: 'Thức ăn', dino: 'Khủng long', skin: 'Skin' };
    return '<div class="sh-it sh-c-' + x.cat + (x.on ? '' : ' off') + '" style="--gl:' + A.glow + '"><div class="sh-art">' + (x.on ? '' : '<span class="sh-tag">ĐANG TẮT</span>') + A.svg + '</div>' +
      '<div class="sh-inf"><span class="sh-chip">' + TAG[x.cat] + '</span><div class="sh-nm">' + shEsc(x.name) + '</div><div class="sh-ds">' + shEsc(shDesc(x)) + '</div>' +
      '<div class="sh-ft"><span class="sh-pr">' + shNum(x.real) + '<small>ULTRA</small></span><span class="sh-acts">' + (own ? '<button class="sh-btn sh-gia" data-sh="edit" data-id="' + shEsc(x.id) + '" title="Sửa giá, tên, bật/tắt hoặc xoá món này">SỬA</button>' : '') + shBuyBtn(x.id) + '</span></div></div></div>';
  }
  function shPaint() { // 8/12: 3 cột — Khủng long · Chăm sóc · Skin
    var o = SH.el; if (!o) return; var L = SH.list, body = o.querySelector('.sh-body');
    if (!L) { body.innerHTML = '<div class="sh-e">' + shEsc(SH.msg || 'Đang tải cửa hàng…') + '</div>'; return; }
    var own = !!L.owner, cols = [['dino', 'Khủng long', 'Chưa có khủng long nào được bán.'], ['care', 'Chăm sóc', 'Chưa có món chăm sóc.'], ['skin', 'Skin', 'Chưa có skin nào.']];
    body.innerHTML = '<div class="sh-cols">' + cols.map(function (c) {
      var it = L.items.filter(function (x) { return c[0] === 'care' ? (x.cat === 'care' || x.cat === 'food') : x.cat === c[0]; });
      return '<section class="sh-col"><div class="sh-colh"><b>' + c[1] + '</b>' + (own && c[0] !== 'care' ? '<button class="sh-btn" data-sh="add" data-k="' + c[0] + '">+ THÊM</button>' : '') + '</div><div class="sh-list">' +
        (it.length ? it.map(function (x) { return shCard(x, own); }).join('') : '<div class="sh-e">' + c[2] + '</div>') + '</div></section>';
    }).join('') + '</div>';
  }
  function shDlg(h) { var p = SH.el.querySelector('.sh-pop'); p.querySelector('.sh-dlg').className = 'sh-dlg'; p.querySelector('.sh-dlg').innerHTML = h; p.classList.add('on'); return p.querySelector('.sh-dlg'); }
  function shClose() { if (SH.el) SH.el.querySelector('.sh-pop').classList.remove('on'); }
  function shFind(id) { return SH.list && SH.list.items.filter(function (x) { return x.id === id; })[0]; }
  /* 8/12: người mua khủng long tự chọn tối đa 4 đột biến (giới tính ngẫu nhiên → bỏ đột biến chỉ dành cho con cái) */
  var SH_CARN_SP = /tyranno|allo|carno|cerato|deino|dilo|herrera|omni|ptera|troodon|spino|giga|baryonyx|austro|alberto|acro|suchomimus|utah/i, SH_OMNI_SP = /beipiao|gallimimus|oviraptor/i;
  var SH_MUT0 = [['Cellular Regeneration'], ['Hydroregenerative'], ['Nocturnal'], ['Photosynthetic Tissue', 'herbivore'], ['Photosynthetic Regeneration', 'herbivore'], ['Gastronomic Regeneration'], ['Osteosclerosis'], ['Osteophagic', 'carnivore'], ['Epidermal Fibrosis'], ['Traumatic Thrombosis'], ['Hemomania'], ['Accelerated Prey Drive', 'carnivore'], ['Hypermetabolic Inanition'], ['Congenital Hypoalgesia'], ['Truculency'], ['Tactile Endurance'], ['Cannibalistic', 'carnivore'], ['Efficient Digestion'], ['Enhanced Digestion'], ['Sustained Hydration'], ['Heightened Ghrelin'], ['Hematophagy', 'carnivore'], ['Xerocole Adaptation'], ['Reabsorption'], ['Reniculate Kidneys'], ['Featherweight'], ['Wader'], ['Hydrodynamic'], ['Increased Inspiratory Capacity'], ['Multichambered Lungs'], ['Reinforced Tendons'], ['Enlarged Meniscus'], ['Submerged Optical Retention'], ['Augmented Tapetum'], ['Hypervigilance'], ['Infrasound Communication'], ['Barometric Sensitivity']].map(function (x) { return { key: x[0], diet: x[1] || 'any' }; });
  function shMutList(sp) {
    var L = typeof MUT_FB !== 'undefined' && MUT_FB.length ? MUT_FB : SH_MUT0, diet = SH_CARN_SP.test(sp) ? 'carnivore' : SH_OMNI_SP.test(sp) ? 'omnivore' : 'herbivore';
    return L.filter(function (p) {
      if (!(p.diet === 'any' || diet === 'omnivore' || p.diet === diet)) return false;
      var r = typeof mdRow === 'function' ? mdRow(p.key) : null; if (r && r[6] === 'f') return false;
      if (/^(Advanced Gestation|Prolific Reproduction|Parthenogenesis|Sequential Hermaphroditism)$/.test(p.key)) return false;
      if (p.key === 'Cannibalistic' && /deinosuchus|ceratosaurus/i.test(sp)) return false;
      return true;
    }).map(function (p) { var r = typeof mdRow === 'function' ? mdRow(p.key) : null; return { k: p.key, vi: r ? r[0] : p.key }; });
  }
  function shSlotOK(k, i) { try { return typeof mdSlotOK !== 'function' || mdSlotOK(k, i); } catch (e) { return true; } }
  function shMutPick(x) {
    var L = shMutList(x.sp || x.name || '');
    return '<div><div class="sh-lb">Đột biến (tuỳ chọn, tối đa 4)</div><div class="sh-mg">' + [0, 1, 2, 3].map(function (i) {
      return '<label><span>Ô ' + (i + 1) + '</span><select class="sh-in sh-mut" data-i="' + i + '"><option value="">— Không —</option>' + L.filter(function (m) { return shSlotOK(m.k, i); }).map(function (m) { return '<option value="' + shEsc(m.k) + '">' + shEsc(m.vi) + '</option>'; }).join('') + '</select></label>';
    }).join('') + '</div><div class="sh-ds" style="margin-top:6px">Giới tính ngẫu nhiên · không trùng sinh · ' + (x.growth || 75) + '% trưởng thành</div></div>';
  }
  function shAsk(id) {
    var x = shFind(id); if (!x) return;
    var opt = '';
    if (x.cat === 'dino') opt = shMutPick(x);
    else if (x.pick === 'sex') opt = '<div><div class="sh-lb">Giới tính</div><div class="sh-seg"><button data-sh="sex" data-v="female" class="on">Cái</button><button data-sh="sex" data-v="male">Đực</button></div></div>';
    if (x.pick === 'species') opt = '<div><div class="sh-lb">Loài khủng long</div><select class="sh-in" id="sh-sp">' + ((SH.list.species || []).map(function (s) { return '<option value="' + shEsc(s.id) + '">' + shEsc(s.name) + '</option>'; }).join('')) + '</select></div>';
    var note = x.cat === 'dino' ? 'Khủng long sẽ vào kho của bạn, lấy ra ở tab KHO KHỦNG LONG.' : x.cat === 'skin' ? 'Skin sẽ vào Skin Studio của bạn.' : (x.id === 'prime' ? 'Bạn cần đang ở trong game với khủng long còn sống.<br><b style="color:#ffd45e">Lưu ý: sau khi xác nhận mua, trong vòng 15 phút khủng long của bạn sẽ tự động có Prime.</b>' : 'Bạn cần đang ở trong game với khủng long còn sống.');
    shDlg('<h3>' + shEsc(x.name) + '</h3><p>' + note + '</p>' + opt +
      '<p>Giá: <b style="color:#8eecf5">' + shNum(x.price) + ' ULTRA</b>' + (SH.list.owner ? ' (chủ server: miễn phí)' : '') + '</p><div class="sh-msg"></div>' +
      '<div class="sh-row"><button class="sh-btn" data-sh="close">HUỶ</button><button class="sh-btn sh-pri" data-sh="go" data-id="' + shEsc(x.id) + '">XÁC NHẬN MUA</button></div>');
  }
  function shBuy(id, btn) {
    if (SH.busy) return; var x = shFind(id); if (!x) return;
    var d = SH.el.querySelector('.sh-dlg'), b = {};
    if (x.cat === 'dino') { var ms = [].map.call(d.querySelectorAll('.sh-mut'), function (q) { return q.value; }), dup = ms.filter(function (v, i) { return v && ms.indexOf(v) !== i; }); if (dup.length) { var mm = d.querySelector('.sh-msg'); mm.className = 'sh-msg sh-bad'; mm.textContent = 'Mỗi đột biến chỉ chọn 1 lần.'; return; } b.muts = ms; }
    else if (x.pick === 'sex') { var s = d.querySelector('[data-sh=sex].on'); b.sex = s ? s.getAttribute('data-v') : 'female'; }
    if (x.pick === 'species') { var sp = d.querySelector('#sh-sp'); b.species = sp ? sp.value : ''; }
    b.id = id; SH.busy = id; btn.disabled = true; btn.textContent = 'ĐANG XỬ LÝ…';
    var m = d.querySelector('.sh-msg'); m.className = 'sh-msg'; m.textContent = 'Thường mất 5 – 20 giây, đừng đóng trang.';
    shPost('buy', b).then(function (r) {
      SH.busy = '';
      if (r && r.ok) {
        if (r.bal != null && SH.list) SH.list.bal = r.bal; shBal(SH.list && SH.list.bal); if (r.cd > 0) { SH.cd = SH.cd || {}; SH.cd[id] = Date.now() + r.cd * 1000; shPaint(); }
        shDlg('<h3>Mua thành công</h3><p class="sh-ok">' + shEsc(r.message || 'Đã mua.') + '</p>' + (id === 'prime' ? '<p style="color:#ffd45e">Trong vòng 15 phút khủng long của bạn sẽ tự động có Prime.</p>' : '') + '<p>Đã trừ ' + shNum(r.fee) + ' ULTRA.</p><div class="sh-row"><button class="sh-btn sh-pri" data-sh="close">ĐÓNG</button></div>');
      } else {
        m.className = 'sh-msg sh-bad'; m.textContent = (r && r.message) || 'Không mua được.'; if (r && r.code === 'too_soon' && r.retry_in > 0) { SH.cd = SH.cd || {}; SH.cd[id] = Date.now() + r.retry_in * 1000; shPaint(); btn.textContent = 'ĐANG KHOÁ'; } else { btn.disabled = false; btn.textContent = 'THỬ LẠI'; }
      }
    });
  }
  /* ----- CHỦ SERVER: đặt giá / bật tắt / thêm khủng long, skin ----- */
  function shCfgOpen() {
    shDlg('<h3>Cài đặt giá</h3><p>Đang tải…</p>').classList.add('sh-cfg');
    shPost('cfg').then(function (r) {
      if (!r || !r.ok) { shDlg('<h3>Cài đặt giá</h3><p class="sh-bad">' + shEsc((r && r.message) || 'Không tải được.') + '</p><div class="sh-row"><button class="sh-btn" data-sh="close">ĐÓNG</button></div>'); return; }
      SH.cfg = { items: r.items, species: r.species || [] }; shCfgPaint();
    });
  }
  function shCfgPaint() {
    var C = SH.cfg, CN = { care: 'Chăm sóc', food: 'Thức ăn', dino: 'Khủng long', skin: 'Skin' };
    var rows = C.items.map(function (x, i) {
      var ex = x.cat === 'dino' ? (x.g.species.replace(/^BP_|_C$/g, '') + ' · ' + x.g.growth_pct + '%') : x.cat === 'skin' ? x.g.skin_id : '';
      return '<tr data-i="' + i + '"><td><input type="checkbox" data-f="on"' + (x.on ? ' checked' : '') + '></td><td><input class="sh-in" data-f="name" value="' + shEsc(x.name) + '"></td><td style="color:#8c867a">' + CN[x.cat] + (ex ? '<br><small>' + shEsc(ex) + '</small>' : '') + '</td><td style="width:120px"><input class="sh-in" data-f="price" type="number" min="0" value="' + (x.price | 0) + '"></td><td>' + (x.cat === 'dino' || x.cat === 'skin' ? '<button class="sh-x" data-sh="cdel" data-i="' + i + '" title="Xoá">✕</button>' : '') + '</td></tr>';
    }).join('');
    var spo = C.species.map(function (s) { return '<option value="' + shEsc(s.cls) + '">' + shEsc(s.name) + '</option>'; }).join('');
    var d = shDlg('<h3>Cài đặt giá</h3><p>Sửa giá (ULTRA), bỏ tích để tạm ngừng bán. Bấm LƯU là áp dụng ngay cho mọi người.</p>' +
      '<table class="sh-tb"><thead><tr><th>BÁN</th><th>TÊN MÓN</th><th>LOẠI</th><th>GIÁ</th><th></th></tr></thead><tbody>' + rows + '</tbody></table>' +
      '<div class="sh-lb">Thêm khủng long (vào thẳng kho người mua)</div><div class="sh-add"><select class="sh-in" id="sh-asp">' + spo + '</select><input class="sh-in" id="sh-agr" type="number" min="1" max="100" value="75" placeholder="% lớn"><input class="sh-in" id="sh-apr" type="number" min="0" placeholder="Giá"><button class="sh-btn" data-sh="cadd" data-k="dino">THÊM</button></div>' +
      '<div class="sh-lb">Thêm skin (mã skin trên web, vd staff-yakuza)</div><div class="sh-add"><input class="sh-in" id="sh-asid" placeholder="Mã skin"><input class="sh-in" id="sh-anm" placeholder="Tên hiện"><input class="sh-in" id="sh-aspr" type="number" min="0" placeholder="Giá"><button class="sh-btn" data-sh="cadd" data-k="skin">THÊM</button></div>' +
      '<div class="sh-msg"></div><div class="sh-row"><button class="sh-btn" data-sh="close">HUỶ</button><button class="sh-btn sh-pri" data-sh="csave">LƯU GIÁ</button></div>');
    d.classList.add('sh-cfg');
  }
  function shCfgRead() {
    var d = SH.el.querySelector('.sh-dlg'); if (!d || !SH.cfg) return;
    d.querySelectorAll('tr[data-i]').forEach(function (tr) {
      var x = SH.cfg.items[+tr.getAttribute('data-i')]; if (!x) return;
      x.on = tr.querySelector('[data-f=on]').checked; x.name = tr.querySelector('[data-f=name]').value.trim() || x.name;
      x.price = Math.max(0, Math.round(Number(tr.querySelector('[data-f=price]').value) || 0));
    });
  }
  function shCfgAdd(k) {
    shCfgRead(); var d = SH.el.querySelector('.sh-dlg'), m = d.querySelector('.sh-msg'), id;
    if (k === 'dino') {
      var cx = (d.querySelector('#sh-acls') || {}).value || '', cls = /^BP_[A-Za-z0-9_]{2,60}_C$/.test(cx.trim()) ? cx.trim() : d.querySelector('#sh-asp').value, gr = Math.max(1, Math.min(100, Math.round(Number(d.querySelector('#sh-agr').value) || 75))), pr = Math.round(Number(d.querySelector('#sh-apr').value) || 0);
      if (!cls || pr <= 0) { m.className = 'sh-msg sh-bad'; m.textContent = 'Chọn loài và nhập giá.'; return; }
      var nm = cls.replace(/^BP_|_C$/g, ''); id = ('d_' + nm + '_' + gr).toLowerCase().replace(/[^a-z0-9_]/g, '').slice(0, 40);
      SH.cfg.items = SH.cfg.items.filter(function (x) { return x.id !== id; });
      SH.cfg.items.push({ id: id, cat: 'dino', name: nm + ' ' + gr + '%', price: pr, on: true, g: { kind: 'dino', species: cls, growth_pct: gr } });
    } else {
      var sk = d.querySelector('#sh-asid').value.trim(), sn = d.querySelector('#sh-anm').value.trim(), sp2 = Math.round(Number(d.querySelector('#sh-aspr').value) || 0);
      if (!/^[A-Za-z0-9_\-]{2,80}$/.test(sk) || sp2 <= 0) { m.className = 'sh-msg sh-bad'; m.textContent = 'Nhập mã skin và giá.'; return; }
      id = ('s_' + sk).toLowerCase().replace(/[^a-z0-9_]/g, '_').slice(0, 40);
      SH.cfg.items = SH.cfg.items.filter(function (x) { return x.id !== id; });
      SH.cfg.items.push({ id: id, cat: 'skin', name: sn || ('Skin ' + sk), price: sp2, on: true, g: { kind: 'skin', skin_id: sk, uses: 1 } });
    }
    shCfgPaint();
  }
  function shCfgSave(btn) {
    shCfgRead(); btn.disabled = true; btn.textContent = 'ĐANG LƯU…';
    shPost('save', { items: SH.cfg.items }).then(function (r) {
      btn.disabled = false; btn.textContent = 'LƯU GIÁ';
      var m = SH.el.querySelector('.sh-dlg .sh-msg');
      if (r && r.ok) { shClose(); shLoad(); } else if (m) { m.className = 'sh-msg sh-bad'; m.textContent = (r && r.message) || 'Không lưu được.'; }
    });
  }
  function shCfgGet() { if (SH.cfg) return Promise.resolve(SH.cfg); return shPost('cfg').then(function (r) { if (r && r.ok) { SH.cfg = { items: r.items, species: r.species || [] }; return SH.cfg; } throw new Error((r && r.message) || 'Không tải được cài đặt.'); }); }
  function shSaveAll(btn, msg) {
    btn.disabled = true; var t = btn.textContent; btn.textContent = 'ĐANG LƯU…';
    return shPost('save', { items: SH.cfg.items }).then(function (r) { btn.disabled = false; btn.textContent = t;
      if (r && r.ok) { SH.cfg.items = r.items; shClose(); shLoad(); } else { SH.cfg = null; msg.className = 'sh-msg sh-bad'; msg.textContent = (r && r.message) || 'Không lưu được.'; } });
  }
  function shEdit(id) {
    shDlg('<h3>Cài đặt giá</h3><p>Đang tải…</p>');
    shCfgGet().then(function (C) {
      var x = C.items.filter(function (y) { return y.id === id; })[0]; if (!x) { shClose(); return; }
      shDlg('<h3>Sửa · ' + shEsc(x.name) + '</h3>' +
        '<div><div class="sh-lb">Tên món</div><input class="sh-in" id="sh-enm" value="' + shEsc(x.name) + '"></div>' +
        '<div class="sh-row"><div><div class="sh-lb">Giá (ULTRA)</div><input class="sh-in" id="sh-epr" type="number" min="0" value="' + (x.price | 0) + '"></div>' +
        '<div><div class="sh-lb">Trạng thái</div><div class="sh-seg" id="sh-eon"><button data-sh="sex" data-v="1"' + (x.on ? ' class="on"' : '') + '>Đang bán</button><button data-sh="sex" data-v="0"' + (x.on ? '' : ' class="on"') + '>Tạm ngừng</button></div></div></div>' +
        (x.cat === 'dino' ? '<div><div class="sh-lb">% trưởng thành (1 – 100) · ' + shEsc(String(x.g && x.g.species || '').replace(/^BP_|_C$/g, '')) + '</div><input class="sh-in" id="sh-egr" type="number" min="1" max="100" value="' + ((x.g && x.g.growth_pct) || 75) + '"></div>' : '') +
        (x.cat === 'skin' ? '<div><div class="sh-lb">Số lần dùng (1 – 999)</div><input class="sh-in" id="sh-euse" type="number" min="1" max="999" value="' + ((x.g && x.g.uses) || 1) + '"></div>' : '') +
        '<div class="sh-msg"></div><div class="sh-row">' + (x.cat === 'dino' || x.cat === 'skin' ? '<button class="sh-btn sh-del" data-sh="edel" data-id="' + shEsc(id) + '">XOÁ MÓN</button>' : '') + '<button class="sh-btn" data-sh="close">HUỶ</button><button class="sh-btn sh-pri" data-sh="esave" data-id="' + shEsc(id) + '">LƯU</button></div>');
    }).catch(function (e) { shDlg('<h3>Cài đặt giá</h3><p class="sh-bad">' + shEsc(e.message) + '</p><div class="sh-row"><button class="sh-btn" data-sh="close">ĐÓNG</button></div>'); });
  }
  function shEditSave(btn, id) {
    var d = SH.el.querySelector('.sh-dlg'), x = SH.cfg.items.filter(function (y) { return y.id === id; })[0]; if (!x) return;
    x.name = d.querySelector('#sh-enm').value.trim() || x.name; x.price = Math.max(0, Math.round(Number(d.querySelector('#sh-epr').value) || 0));
    var on = d.querySelector('#sh-eon .on'); x.on = !on || on.getAttribute('data-v') === '1';
    var ge = d.querySelector('#sh-egr'); if (ge && x.g) { var og = x.g.growth_pct, ng = Math.max(1, Math.min(100, Math.round(Number(ge.value) || 75))); x.g.growth_pct = ng; if (og !== ng) x.name = String(x.name).replace(new RegExp('\\b' + og + '%'), ng + '%'); }
    var ue = d.querySelector('#sh-euse'); if (ue && x.g) x.g.uses = Math.max(1, Math.min(999, Math.round(Number(ue.value) || 1)));
    shSaveAll(btn, d.querySelector('.sh-msg'));
  }
  function shEditDel(btn, id) {
    if (btn.getAttribute('data-ok') !== '1') { btn.setAttribute('data-ok', '1'); btn.textContent = 'BẤM LẦN NỮA ĐỂ XOÁ'; return; }
    SH.cfg.items = SH.cfg.items.filter(function (y) { return y.id !== id; }); shSaveAll(btn, SH.el.querySelector('.sh-dlg .sh-msg'));
  }
  /* 8/12: danh sách loài để bán = loài Trạm trả + loài trên web (có loài MOD) + loài đang có trong kho (đúng mã) */
  function shSpAll(base) {
    var M = {}, add = function (cls, name) { if (!/^BP_[A-Za-z0-9_]{2,60}_C$/.test(cls)) return; if (!M[cls]) M[cls] = { cls: cls, name: name || cls.replace(/^BP_|_C$/g, '') }; };
    (base || []).forEach(function (x) { add(x.cls, x.name); });
    try { (INF && INF.vault && INF.vault.slots || []).forEach(function (x) { add(String(x.species_class || ''), String(x.species || '')); }); } catch (e) {}
    var web = typeof getJ === 'function' ? getJ('/api/species') : Promise.resolve(null);
    return Promise.resolve(web).then(function (j) {
      (j && j.species || []).forEach(function (x) { var lb = String(x.label || x.species || '').replace(/[^A-Za-z0-9]/g, ''); var known = Object.keys(M).filter(function (c) { return c.toLowerCase() === ('bp_' + lb + '_c').toLowerCase() || c.toLowerCase() === ('bp_' + String(x.species || '') + '_c').toLowerCase(); })[0]; if (!known && lb) add('BP_' + lb + '_C', String(x.label || x.species)); });
      return Object.keys(M).map(function (k) { return M[k]; }).sort(function (a, b) { return a.name.localeCompare(b.name); });
    }).catch(function () { return Object.keys(M).map(function (k) { return M[k]; }); });
  }
  function shAdd(k) {
    shDlg('<h3>Thêm ' + (k === 'dino' ? 'khủng long' : 'skin') + '</h3><p>Đang tải…</p>');
    shCfgGet().then(function (C) { return k === 'dino' ? shSpAll(C.species).then(function (sp) { return { C: C, sp: sp }; }) : { C: C, sp: [] }; }).then(function (Q) {
      var C = Q.C, body = k === 'dino'
        ? '<div><div class="sh-lb">Loài (' + Q.sp.length + ' loài, có loài MOD)</div><select class="sh-in" id="sh-asp">' + Q.sp.map(function (s) { return '<option value="' + shEsc(s.cls) + '">' + shEsc(s.name) + '</option>'; }).join('') + '</select></div>' +
          '<div><div class="sh-lb">Hoặc nhập mã loài (vd BP_Puerta_C) — để trống nếu đã chọn ở trên</div><input class="sh-in" id="sh-acls" placeholder="BP_..._C"></div>' +
          '<div class="sh-row"><div><div class="sh-lb">% trưởng thành</div><input class="sh-in" id="sh-agr" type="number" min="1" max="100" value="75"></div><div><div class="sh-lb">Giá (ULTRA)</div><input class="sh-in" id="sh-apr" type="number" min="1" placeholder="Giá"></div></div>'
        : '<div><div class="sh-lb">Mã skin (trên web, vd staff-yakuza)</div><input class="sh-in" id="sh-asid" placeholder="Mã skin"></div><div><div class="sh-lb">Tên hiện</div><input class="sh-in" id="sh-anm" placeholder="Vd: Skin Yakuza"></div>' +
          '<div class="sh-row"><div><div class="sh-lb">Cho loài</div><input class="sh-in" id="sh-asp2" placeholder="Vd: Tyrannosaurus"></div><div><div class="sh-lb">Giá (ULTRA)</div><input class="sh-in" id="sh-aspr" type="number" min="1" placeholder="Giá"></div></div>' +
          '<div><div class="sh-lb">Số lần dùng (1 – 999)</div><input class="sh-in" id="sh-ause" type="number" min="1" max="999" value="1"></div>';
      shDlg('<h3>Thêm ' + (k === 'dino' ? 'khủng long' : 'skin') + '</h3>' + body + '<div class="sh-msg"></div><div class="sh-row"><button class="sh-btn" data-sh="close">HUỶ</button><button class="sh-btn sh-pri" data-sh="asave" data-k="' + k + '">THÊM</button></div>');
    }).catch(function (e) { shDlg('<h3>Thêm</h3><p class="sh-bad">' + shEsc(e.message) + '</p><div class="sh-row"><button class="sh-btn" data-sh="close">ĐÓNG</button></div>'); });
  }
  function shAddSave(btn, k) {
    var d = SH.el.querySelector('.sh-dlg'), m = d.querySelector('.sh-msg'), id;
    if (k === 'dino') {
      var cls = d.querySelector('#sh-asp').value, gr = Math.max(1, Math.min(100, Math.round(Number(d.querySelector('#sh-agr').value) || 75))), pr = Math.round(Number(d.querySelector('#sh-apr').value) || 0);
      if (!cls || pr <= 0) { m.className = 'sh-msg sh-bad'; m.textContent = 'Chọn loài và nhập giá.'; return; }
      var nm = cls.replace(/^BP_|_C$/g, ''); id = ('d_' + nm + '_' + gr).toLowerCase().replace(/[^a-z0-9_]/g, '').slice(0, 40);
      SH.cfg.items = SH.cfg.items.filter(function (x) { return x.id !== id; }).concat([{ id: id, cat: 'dino', name: nm + ' ' + gr + '%', price: pr, on: true, g: { kind: 'dino', species: cls, growth_pct: gr } }]);
    } else {
      var sk = d.querySelector('#sh-asid').value.trim(), sn = d.querySelector('#sh-anm').value.trim(), sp = d.querySelector('#sh-asp2').value.trim(), p2 = Math.round(Number(d.querySelector('#sh-aspr').value) || 0);
      if (!/^[A-Za-z0-9_\-]{2,80}$/.test(sk) || p2 <= 0) { m.className = 'sh-msg sh-bad'; m.textContent = 'Nhập mã skin và giá.'; return; }
      id = ('s_' + sk).toLowerCase().replace(/[^a-z0-9_]/g, '_').slice(0, 40);
      SH.cfg.items = SH.cfg.items.filter(function (x) { return x.id !== id; }).concat([{ id: id, cat: 'skin', name: sn || ('Skin ' + sk), price: p2, on: true, sp: sp, g: { kind: 'skin', skin_id: sk, uses: Math.max(1, Math.min(999, Math.round(Number(d.querySelector('#sh-ause').value) || 1))) } }]);
    }
    shSaveAll(btn, m);
  }
  function shPane(on) {
    SH.on = !!on; try { document.documentElement.classList.toggle('vnut-xsh', SH.on); } catch (e) {}
    if (!on) { if (SH.el) vnPaneOff(SH.el); return; }
    SH.cfg = null; shCss(); shBox(); SH.el.style.setProperty('display', 'flex', 'important'); vnPaneOn(SH.el);
    shPaint(); shLoad();
  }

  function $(q) { return document.querySelector(q); }
  function webBal(v) { var e = $('#wb-bal'); if (e) e.innerHTML = (v == null ? '—' : shNum(v)) + ' <small>ULTRA</small>'; }
  function webBar() {
    var u = $('#wb-user'), g = $('#wb-gate');
    if (WEB.me) {
      u.innerHTML = '<span id="wb-bal">— <small>ULTRA</small></span>' + (WEB.me.a ? '<img src="' + shEsc(WEB.me.a) + '" alt="">' : '') + '<b>' + shEsc(WEB.me.n) + '</b><button id="wb-out">ĐĂNG XUẤT</button>';
      g.style.display = 'none'; shPane(true);
      $('#wb-out').onclick = function () { fetch('/logout', { method: 'POST', credentials: 'same-origin' }).then(function () { location.href = '/'; }); };
    } else {
      u.innerHTML = '<a class="wb-login" href="/login">ĐĂNG NHẬP STEAM</a>';
      g.style.display = 'flex'; shPane(false); if (SH.el) SH.el.style.display = 'none';
    }
  }
  var err = new URLSearchParams(location.search).get('err');
  if (err) { var m = $('#wb-err'); m.textContent = err; m.style.display = 'block'; history.replaceState(null, '', '/'); }
  fetch('/me', { credentials: 'same-origin' }).then(function (r) { return r.json(); }).then(function (r) { WEB.me = r && r.ok ? r : null; webBar(); }).catch(function () { webBar(); });
})();
