import { connect } from 'cloudflare:sockets';
// VNUT Trạm 24/7 — chạy trên Cloudflare Workers.
// App người chơi gửi yêu cầu kèm MÃ KÍCH HOẠT của chính họ; trạm kiểm chữ ký mã (khoá công khai của app),
// rồi dùng API chính thức của Synstack (khoá API lưu ở secret SQM_KEY) để làm thay cho đúng Steam ID trong mã.
//   GET  /v1/ping                                   → { ok, v }
//   POST /v1/me { code }                           → khủng long của chính mình theo console (dòng nhân vật mới nhất + lần chết gần nhất)
//   GET  /v1/kills                                  → bảng tin hạ gục đọc thẳng từ console máy chủ game (cần secret PTERO_KEY, chỉ quyền xem console)
//   POST /v1/feed { code, hunger, thirst }           → làm đầy Đói / Khát của khủng long đang chơi
//   POST /v1/grow { code, growth }                  → sửa % trưởng thành, thu 15 Ultra (game từ chối → hoàn)
//   POST /v1/sex { code, sex: male|female }         → đổi giới tính, thu 15 Ultra (game từ chối → hoàn)
//   POST /v1/zones { code }                         → danh sách khu vực được dịch chuyển
//   POST /v1/tp { code, zone }                      → dịch chuyển tới khu vực, thu 30 Ultra, chờ 5 phút/lần
//   POST /v1/tppt { code, a, b, z }                 → dịch chuyển tới toạ độ tự chọn (Copy Location), cùng phí / giới hạn với /v1/tp (TP_POINTS=off để tắt)
//   POST /v1/care { code, what: stamina|heal }       → hồi thể lực / chữa lành (gãy xương)
//   POST /v1/mutlive { code, own[4], parent[4], elder[8], wait } → điền đột biến vào ô trống của con đang chơi (null = giữ)
//   POST /v1/entomb { code, op, ... }              → TRÙNG SINH 3 bước (start / move / finish, lỗi thì restore): app kiểm trên web sau mỗi bước
//   POST /v1/mut  { code, dino_id, species, growth, plan[] } → điền đột biến vào ô trống của con trong Kho
//   POST /v1/pos  { code }                          → vị trí khủng long đang chơi (cần khoá API có quyền location:read) — app ghi lại chỗ cất kho
//   POST /v1/del { code, dino_id }                 → xoá vĩnh viễn 1 con trong Kho của chính người chơi
//   POST /v1/garage { code }                        → danh sách Kho (kèm vị trí cất nếu server có lưu)
//   POST /v1/admin { t, n, cmd, a, sig }            → lệnh của CHỦ SERVER (ký bằng khoá chủ): status, pause, ban, revoke
// Bảo mật: chỉ nhận yêu cầu từ trang vietnamultra.com · mã kích hoạt ký bằng khoá chủ, kiểm hạn · có thể thu hồi mã / cấm Steam ID /
// tạm dừng trạm · giới hạn lệnh trả phí mỗi ngày · giới hạn tần suất theo IP · nhật ký lệnh trả phí (cần KV để lưu lâu dài).

const V = 1; // 9/12 15:29: dựng lại để nạp RCON_PASS mới
const SITE = 'https://vietnamultra.com/api/v1';
const PUB = { kty: 'EC', crv: 'P-256', x: 'EMeaypMRlsKBLG9mMoG3qf8ueuov_cKhg89lvzb4Ygw', y: 'EaAhhh7Szuh61luEW7rySV7epE-NoZeLsjv9l-aRZ9M' };
const ECDSA = { name: 'ECDSA', hash: 'SHA-256' };
const last = new Map(); // "kind:sid" → thời điểm (chống gửi dồn)

let pubP = null;
const pub = () => pubP || (pubP = crypto.subtle.importKey('jwk', PUB, { name: 'ECDSA', namedCurve: 'P-256' }, false, ['verify']));
const unb64u = (t) => { t = t.replace(/-/g, '+').replace(/_/g, '/'); while (t.length % 4) t += '='; const x = atob(t); const b = new Uint8Array(x.length); for (let i = 0; i < x.length; i++) b[i] = x.charCodeAt(i); return b; };

async function verifyCode(text, env) {
  const m = String(text || '').match(/VNUT1\.([A-Za-z0-9_-]+)\.([A-Za-z0-9_-]+)/);
  if (!m) return null;
  try {
    const body = unb64u(m[1]), sig = unb64u(m[2]);
    let okSig = await crypto.subtle.verify(ECDSA, await pub(), sig, body);
    if (!okSig && env) { const sk = await shopKey(env, false).catch(() => null); if (sk) okSig = await crypto.subtle.verify(ECDSA, sk.pub, sig, body); } // mã do Trạm tự cấp sau khi thanh toán
    if (!okSig) return null;
    const pl = JSON.parse(new TextDecoder().decode(body));
    if (!/^7656119\d{10}$/.test(String(pl.s))) return null;
    const e = Number(pl.e);
    if (!isFinite(e) || (e !== 0 && e * 1000 < Date.now())) return null; // hết hạn
    return pl;
  } catch (e) { return null; }
}

async function api(env, method, path, body, idem) {
  // 12/12: API của web cũ (Synstack) đã bỏ hẳn — web đó tắt từ 11/12 — và vietnamultra.com nay do chính Trạm phát, nên KHÔNG gọi ra nữa
  // (gọi là Trạm tự gọi lại chính mình, tốn lượt vô ích). Trả lỗi 503 như lúc web đang tắt: mọi chỗ gọi cũ đi tiếp nhánh "web lỗi" như mấy ngày nay.
  return { status: 503, data: null };
}
const errMsg = (x) => (x && x.data && (x.data.error && (x.data.error.message || x.data.error.code) || x.data.message)) || ('HTTP ' + x.status);


/* ================= 8/12: CỬA HÀNG (tab CỬA HÀNG trong app) =================
   Người chơi trả ULTRA (points) → Trạm làm lệnh Synstack / giao hàng (/deliveries). Lỗi → tự hoàn ULTRA.
   Giá + bật/tắt từng món do CHỦ SERVER đặt trong app (lưu KV 'shopcfg'), đổi lúc nào cũng được. */
const SHOP_ACTS = { 'dino.vitals': 1, 'dino.fill_diet': 1, 'dino.fracture': 1, 'dino.prime': 1, 'dino.body_drop': 1, 'dino.heal': 1 };
const SHOP_DEF = [
  { id: 'water', cat: 'care', name: 'Nước', price: 5, on: true, a: 'dino.vitals', b: { thirst: 100 } },
  { id: 'diet', cat: 'care', name: 'Dinh dưỡng', price: 15, on: true, a: 'dino.fill_diet', b: {} },
  { id: 'bone', cat: 'care', name: 'Chữa gãy xương', price: 20, on: true, a: 'dino.fracture', b: { target: 'both', clear: true } },
  { id: 'prime', cat: 'care', name: 'Prime', price: 50, on: true, a: 'dino.prime', b: { prime: true } },
  { id: 'body', cat: 'food', name: 'Xác khủng long', price: 20, on: true, a: 'dino.body_drop', b: { species: 'Triceratops' } },
  { id: 's_death_trex', cat: 'skin', name: 'Skin DEATH TREX', price: 200, on: true, g: { kind: 'skin', skin_id: 'staff-death-trex', uses: 1 }, sp: 'Tyrannosaurus' },
  { id: 's_death_trice', cat: 'skin', name: 'Skin DEATH TRICE', price: 200, on: true, g: { kind: 'skin', skin_id: 'staff-death-trice', uses: 1 }, sp: 'Triceratops' },
  { id: 's_cyber_trice', cat: 'skin', name: 'Skin CYBER TRICE', price: 200, on: true, g: { kind: 'skin', skin_id: 'staff-cyber-trice', uses: 1 }, sp: 'Triceratops' },
  { id: 's_rainbow', cat: 'skin', name: 'Skin CẦU VỒNG', price: 20, on: true, g: { kind: 'skin', skin_id: 'staff-c-u-v-ng', uses: 1 }, sp: 'Tyrannosaurus' },
  { id: 's_yakuza', cat: 'skin', name: 'Skin YAKUZA', price: 20, on: true, g: { kind: 'skin', skin_id: 'staff-yakuza', uses: 1 }, sp: 'Tyrannosaurus' },
];
const SHOP_MUTS = ['Cellular Regeneration', 'Hydroregenerative', 'Nocturnal', 'Photosynthetic Tissue', 'Photosynthetic Regeneration', 'Gastronomic Regeneration', 'Osteosclerosis', 'Osteophagic', 'Epidermal Fibrosis', 'Traumatic Thrombosis', 'Hemomania', 'Accelerated Prey Drive', 'Hypermetabolic Inanition', 'Congenital Hypoalgesia', 'Truculency', 'Tactile Endurance', 'Cannibalistic', 'Efficient Digestion', 'Enhanced Digestion', 'Sustained Hydration', 'Heightened Ghrelin', 'Hematophagy', 'Xerocole Adaptation', 'Reabsorption', 'Reniculate Kidneys', 'Featherweight', 'Wader', 'Hydrodynamic', 'Increased Inspiratory Capacity', 'Multichambered Lungs', 'Reinforced Tendons', 'Enlarged Meniscus', 'Submerged Optical Retention', 'Augmented Tapetum', 'Hypervigilance', 'Infrasound Communication', 'Barometric Sensitivity'];
const SHOP_DAY = 60; // mỗi người tối đa 60 lần mua / ngày
const SHOP_GAP = 600e3; // 8/12: món chăm sóc / thức ăn — mỗi món mua cách nhau 10 phút (chống spam)
const shopGapOn = (it) => it.cat === 'care' || it.cat === 'food';
// 25/12 (chủ server 03:08 "cho tao bán thêm nhiều loại xác chết"): chủ server tự thêm món XÁC trong app (nút + THÊM XÁC): chọn loài + giá.
// 23 loài = các loài trong màn chọn của game. Mọi loại xác dùng chung 1 lượt chờ 10 phút (không thì mỗi loài mua 1 con là rải đầy xác).
const XAC_SP = ['Tyrannosaurus', 'Allosaurus', 'Austroraptor', 'Carnotaurus', 'Ceratosaurus', 'Deinosuchus', 'Dilophosaurus', 'Herrerasaurus', 'Omniraptor', 'Pteranodon', 'Troodon',
  'Triceratops', 'Diabloceratops', 'Dryosaurus', 'Hypsilophodon', 'Kentrosaurus', 'Maiasaura', 'Pachycephalosaurus', 'Stegosaurus', 'Tenontosaurus', 'Beipiaosaurus', 'Gallimimus', 'Oviraptor'];
const xacSp = (s) => XAC_SP.find((n) => n.toLowerCase() === String(s || '').trim().toLowerCase()) || '';
const isXac = (it) => !!it && it.a === 'dino.body_drop';
const shopGapKey = (it) => isXac(it) ? 'body' : it.id;
// 16/12 (chủ server): CỬA HÀNG THỰC VẬT — mua là cây mọc thật ngay trước mặt khủng long (plugin trên VPS: trạm chuyển tiếp /adm/plant → plantcmd.lua). Cây to 10, cây nhỏ 5 ULTRA.
const PLANTS = [['cashew', 'Cashew', 1], ['banana', 'Banana Tree', 1], ['jackfruit', 'Jackfruit Tree', 1],
  ['redcurrant', 'Red Currant', 0], ['crimson1', 'Crimson Apollan K Trifolium 01', 0], ['crimson2', 'Crimson Apollan K Trifolium 02', 0], ['azure', 'Azure Apollan K Trifolium', 0],
  ['violet', 'Violet Apollan K Trifolium', 0], ['fireweed', 'Fireweed', 0], ['juvmush', 'Juv Mushroom', 0]].map((x) => ({ id: 'pl_' + x[0], k: x[0], cat: 'plant', name: x[1], big: !!x[2], price: x[2] ? 10 : 5, on: true }));
async function relayPlant(env, sid, k) {
  if (!env.RCON_PASS) return { ok: false, message: 'Máy chủ chưa sẵn sàng.' };
  try {
    const r = await relayAdm(env, 'POST', '/adm/plant', 'sid=' + sid + '\nk=' + k, 9000), j = r && r.json;
    if (j && j.ok) return { ok: true };
    const m = String((j && (j.message || j.code)) || '');
    if (/khong thay khung long|da chet/i.test(m)) return { ok: false, message: 'Chưa thấy khủng long đang sống của bạn trên máy chủ — vào game rồi thử lại.' };
    if (/an thit/i.test(m)) return { ok: false, message: 'Khủng long ăn thịt không ăn được thực vật.' };
    if (/dat bang/i.test(m)) return { ok: false, message: 'Trước mặt bạn không có chỗ đất bằng để cây mọc — đứng chỗ khác rồi thử lại.' };
    return { ok: false, message: 'Không mọc được cây lúc này — thử lại sau.' };
  } catch (e) { return { ok: false, message: 'Không mọc được cây lúc này — thử lại sau.' }; }
}
let shopCfgMem = null, shopCfgAt = 0;
function shopClean(it) {
  if (!it || typeof it !== 'object') return null;
  const id = String(it.id || ''); if (!/^[a-z0-9_]{2,40}$/.test(id)) return null;
  const cat = ['care', 'food', 'dino', 'skin'].includes(it.cat) ? it.cat : 'care';
  const o = { id, cat, name: String(it.name || id).replace(/[<>]/g, '').slice(0, 60), price: Math.max(0, Math.min(1e6, Math.round(Number(it.price) || 0))), on: it.on !== false };
  if (it.sp) o.sp = String(it.sp).replace(/[^A-Za-z0-9_ ]/g, '').slice(0, 40);
  if (it.img) o.img = /^https:\/\/[^\s"'<>]+$/.test(String(it.img)) ? String(it.img).slice(0, 300) : undefined;
  if (it.a) {
    if (!SHOP_ACTS[it.a]) return null;
    o.a = it.a; o.b = {};
    for (const [k, v] of Object.entries(it.b || {})) if (/^[a-z_]{1,20}$/.test(k) && (typeof v === 'number' || typeof v === 'boolean' || (typeof v === 'string' && v.length < 40))) o.b[k] = v;
    if (it.pick === 'species') o.pick = 'species';
    if (o.a === 'dino.body_drop') { o.b = { species: xacSp(o.b.species) || 'Triceratops' }; delete o.pick; } // 8/12: xác 1 con trưởng thành, mặc định Triceratops · 25/12: loài nào cũng được
    return o;
  }
  const g = it.g || {};
  if (g.kind === 'dino') {
    const sp = String(g.species || ''); if (!/^BP_[A-Za-z0-9_]{2,60}_C$/.test(sp)) return null;
    o.cat = 'dino'; o.g = { kind: 'dino', species: sp, growth_pct: Math.max(1, Math.min(100, Math.round(Number(g.growth_pct) || 100))) };
    if (g.prime) o.g.prime = true;
    o.pick = 'muts'; // 8/12: người mua tự chọn tối đa 4 đột biến; giới tính ngẫu nhiên; không trùng sinh
    return o;
  }
  if (g.kind === 'skin') {
    const sk = String(g.skin_id || ''); if (!/^[A-Za-z0-9_\-]{2,80}$/.test(sk)) return null;
    o.cat = 'skin'; o.g = { kind: 'skin', skin_id: sk, uses: Math.max(1, Math.min(999, Math.round(Number(g.uses) || 1))) };
    return o;
  }
  return null;
}
async function shopCfg(env) {
  if (shopCfgMem && Date.now() - shopCfgAt < 20e3) return shopCfgMem;
  let L = null;
  if (env.KV) { try { L = await env.KV.get('shopcfg', 'json'); } catch (e) {} }
  shopCfgMem = (Array.isArray(L) ? L : SHOP_DEF).map(shopClean).filter((x) => x && x.id !== 'stam'); shopCfgAt = Date.now(); // 13/12: chủ server bỏ món THỂ LỰC khỏi Cửa hàng
  return shopCfgMem;
}
const SHOP_SP_DEF = ['Tyrannosaurus', 'Allosaurus', 'Carnotaurus', 'Ceratosaurus', 'Deinosuchus', 'Dilophosaurus', 'Herrerasaurus', 'Omniraptor', 'Pteranodon', 'Troodon', 'Beipiaosaurus', 'Gallimimus', 'Dryosaurus', 'Hypsilophodon', 'Maiasaura', 'Pachycephalosaurus', 'Stegosaurus', 'Tenontosaurus', 'Triceratops', 'Diabloceratops'];
async function shopSpecies(env) {
  if (env.KV) { try { const c = await env.KV.get('shopsp2', 'json'); if (c && c.at && Date.now() - c.at < 6 * 3600e3 && c.L && c.L.length) return c.L; } catch (e) {} }
  let L = [];
  try {
    const r = await api(env, 'GET', '/species');
    const d = r.data && (r.data.data != null ? r.data.data : r.data);
    const rows = Array.isArray(d) ? d : (d && (Array.isArray(d.species) ? d.species : Array.isArray(d.items) ? d.items : Array.isArray(d.rows) ? d.rows : [])) || [];
    L = rows.map((x) => (typeof x === 'string' ? { id: x } : x) || {}).map((x) => {
      const cls = String(x.class || x.class_name || x.blueprint || ''), id = String(x.id || x.key || x.name || cls.replace(/^BP_|_C$/g, '') || '');
      return { id, name: String(x.name || x.display_name || id), cls: /^BP_.+_C$/.test(cls) ? cls : 'BP_' + id.replace(/[^A-Za-z0-9_]/g, '') + '_C', diet: String(x.diet || ''), closed: x.roster === 'closed' };
    }).filter((x) => x.id && !x.closed).slice(0, 80);
  } catch (e) {}
  if (!L.length) L = SHOP_SP_DEF.map((n) => ({ id: n, name: n, cls: 'BP_' + n + '_C', diet: '' })); // Synstack không trả danh sách → dùng danh sách loài Evrima có sẵn
  else if (env.KV) { try { await env.KV.put('shopsp2', JSON.stringify({ at: Date.now(), L }), { expirationTtl: 86400 }); } catch (e) {} }
  return L;
}
async function deliveryResult(env, r) {
  let d = r.data && (r.data.data || r.data);
  for (let i = 0; i < 8; i++) {
    const st = String(d && d.state || '').toLowerCase();
    if (st === 'delivered' || st === 'waiting') return st;
    if (st === 'failed' || st === 'partial') { const g = (d.grants || []).find((x) => x && x.error); return 'fail:' + (g ? (g.error.message || g.error.code) : st); }
    if (!d || !d.id) break;
    await sleep(2000);
    const q = await api(env, 'GET', '/deliveries/' + encodeURIComponent(d.id)); d = q.data && (q.data.data || q.data);
  }
  return 'pending';
}
async function shopLog(env, e) {
  if (!env.KV) return;
  try { const L = (await env.KV.get('shoplog', 'json')) || []; L.unshift(Object.assign({ t: Math.floor(Date.now() / 1000) }, e)); await env.KV.put('shoplog', JSON.stringify(L.slice(0, 300))); } catch (x) {}
}
/* 11/12: CỬA HÀNG CHUYỂN SANG ISLEPILOT (Synstack đã bỏ)
   · ULTRA = tiền chính của server trên IslePilot (ví người chơi) — trừ / hoàn qua POST /players/{sid}/currency (quyền currency:grant)
   · KHỦNG LONG = Shop dino của IslePilot (GET /shop/dinos, mua: POST /shop/dinos/{id}/buy → vào thẳng garage; IslePilot tự trừ tiền)
   · CHĂM SÓC = lệnh IslePilot (setstats / setstamina / setnutrition / setprime / carcass) · Chữa gãy xương: chưa có lệnh → bảo trì
   · SKIN = tạm bảo trì */
const SHOP_SKIN_MAINT = true;
async function ipBal(env, sid, ttl) {
  try {
    // 12/12 (z50): số dư hiện trên app (gWal) đọc chung bộ nhớ 30 giây — mọi lệnh ghi của người đó (tiền, kho, mua) xoá nhớ ngay
    const r = ttl ? await ipGetC(env, '/players/' + sid + '/wallet', ttl, true) : await ipApi(env, 'GET', '/players/' + sid + '/wallet'); if (r.status !== 200 || !r.data) return null;
    const pick = (o, dep) => { if (o == null || dep > 4) return null; if (typeof o === 'number') return o; if (typeof o === 'string' && /^-?\d+(\.\d+)?$/.test(o)) return Number(o);
      if (Array.isArray(o)) { const m = o.find((x) => x && (x.main === true || x.isMain === true || x.currencyId == null)) || o[0]; return pick(m, dep + 1); }
      if (typeof o === 'object') { for (const k of ['balance', 'main', 'amount', 'value', 'current', 'wallet', 'data']) if (o[k] != null) { const v = pick(o[k], dep + 1); if (v != null) return v; } }
      return null; };
    const n = pick(r.data, 0); return n == null || !isFinite(n) ? null : Math.floor(n);
  } catch (e) { return null; }
}
let ipShopMem = null, ipShopAt = 0;
async function ipShopDinos(env) {
  if (ipShopMem && Date.now() - ipShopAt < 300e3) return ipShopMem; // z44: danh sách shop ít đổi → nhớ 5 phút
  const r = await ipApi(env, 'GET', '/shop/dinos');
  if (r.status !== 200 || !r.data) { // máy chủ bận (429) / lỗi → dùng danh sách đọc được gần nhất (KV), không trả danh sách rỗng
    if (ipShopMem) return ipShopMem;
    try { const k = env.KV && (await env.KV.get('ipshop', 'json')); if (k && Array.isArray(k.list) && k.list.length) { ipShopMem = k; ipShopAt = Date.now() - 240e3; return k; } } catch (e) {}
    return { list: [], err: 'Máy chủ ' + r.status + (r.data && r.data.error ? ' · ' + String(r.data.error).slice(0, 80) : ''), raw: '' };
  }
  const a = Array.isArray(r.data) ? r.data : (r.data.dinos || r.data.listings || r.data.items || r.data.data || r.data.shop || []);
  const list = (Array.isArray(a) ? a : []).filter((x) => x && (x.id != null || x.shopDinoId != null) && x.enabled !== false && x.active !== false && x.hidden !== true).slice(0, 60).map((x) => {
    const id = String(x.id != null ? x.id : x.shopDinoId), sp = ipSp(ipPick(x, ['species', 'dino.species', 'className', 'class', 'dino'])) || 'Khủng long';
    const g = ipGr(ipPick(x, ['growth', 'dino.growth'])), pr = Number(ipPick(x, ['price', 'cost', 'amount'])) || 0;
    const nm = String(ipPick(x, ['name', 'title', 'label']) || '') || (sp + (g ? ' ' + Math.round(g) + '%' : ''));
    return { id: 'ipd_' + id.replace(/[^A-Za-z0-9_-]/g, '').slice(0, 40), ipid: id, cat: 'dino', name: nm.replace(/[<>]/g, '').slice(0, 60), price: Math.max(0, Math.round(pr)), on: true, sp, growth: g ? Math.round(g) : 0, ip: 1,
      muts: (() => { const m = ipPick(x, ['mutations', 'dino.mutations', 'mutationSlots.active', 'activeMutations']); return (Array.isArray(m) ? m : []).map((q) => String(q && typeof q === 'object' ? (q.name || q.key || '') : q || '')).filter((q) => q && !/^none$/i.test(q)).slice(0, 8); })(),
      prime: !!ipPick(x, ['isPrimeElder', 'primeElder', 'prime', 'dino.isPrimeElder']),
      // 19/12 22:39 (chủ server): ghi rõ con trong cửa hàng mang 4 / 8 / 12 / 16 đột biến (đếm cả ô cha mẹ + tổ tiên) — người mua tự chọn đúng số đó
      nm: (() => { let c = 0; try { const ms = x.mutationSlots || (x.dino && x.dino.mutationSlots); if (ms && typeof ms === 'object') c = mgCount(mgSlots(ms)); } catch (e) {} if (!c) { const m = ipPick(x, ['mutations', 'dino.mutations', 'activeMutations']); c = (Array.isArray(m) ? m : []).filter((q) => { const s = String(q && typeof q === 'object' ? (q.name || q.key || '') : q || ''); return s && !/^none$/i.test(s); }).length; } return Math.min(16, Math.ceil(c / 4) * 4); })() };
  });
  ipShopMem = { list, err: '', raw: a && a[0] ? JSON.stringify(a[0]).slice(0, 400) : '' }; ipShopAt = Date.now();
  if (env.KV && list.length) { try { await env.KV.put('ipshop', JSON.stringify(ipShopMem), { expirationTtl: 30 * 86400 }); } catch (e) {} }
  return ipShopMem;
}
// chỉ số tối đa của con đang chơi (IslePilot: health/maxHealth, stamina/maxStamina, hunger/maxHunger, thirst/maxThirst)
async function ipMaxes(env, sid) {
  let P = null, L = null; try { L = await ipPlayers(env); P = ipFind(L, sid); } catch (e) {} // danh sách người đang chơi (có chỉ số con đang chơi)
  if (!P) { const r = await ipGetC(env, '/players/' + sid, Array.isArray(L) ? 20e3 : 5e3, 60e3); if (r.status !== 200 || !r.data) return null; P = r.data.data || r.data.player || r.data; } // z46: hỏi riêng nhớ 20 giây
  if (!P || typeof P !== 'object') return null;
  const d = (P.dino && typeof P.dino === 'object') ? P.dino : P, sv = (d && (d.stats || d.vitals)) || d || {};
  const n = (v) => { const x = Number(v && typeof v === 'object' ? (v.max != null ? v.max : v.value) : v); return isFinite(x) && x > 0 ? x : null; };
  const mx = (k) => n(sv['max' + k[0].toUpperCase() + k.slice(1)]) || n(sv[k + 'Max']) || n(sv['max_' + k]) || (sv[k] && typeof sv[k] === 'object' ? n(sv[k].max) : null) ||
    n(P && P['max' + k[0].toUpperCase() + k.slice(1)]);
  return { health: mx('health'), stamina: mx('stamina'), hunger: mx('hunger'), thirst: mx('thirst') };
}
// ---------- 11/12: TỰ ĐỘNG NUÔI qua IslePilot (thay Synstack) ----------
// Các lệnh Synstack cũ của Trạm (dino.vitals, dino.heal, dino.fill_diet, dino.food_pack, dino.prime, dino.growth_freeze, garage.park, dino.mutations)
// đổi sang lệnh IslePilot tương ứng — chỉ cho con của CHÍNH người gọi (Steam ID trong vé Trạm). Trả 'ok' hoặc 'fail:lý do' (như actionResult cũ).
function ipStatsOf(P) {
  const d = P && ((P.dino && typeof P.dino === 'object') ? P.dino : P), sv = (d && (d.stats || d.vitals)) || d || {};
  const num = (v) => { const x = Number(v); return isFinite(x) ? x : null; };
  const get = (o, k) => {
    if (!o) return { v: null, max: null };
    const K = k[0].toUpperCase() + k.slice(1);
    let v = o[k], mx = null;
    if (v && typeof v === 'object') { mx = num(v.max != null ? v.max : v.maximum); v = v.value != null ? v.value : (v.current != null ? v.current : v.now); }
    if (mx == null) mx = num(o['max' + K] != null ? o['max' + K] : (o[k + 'Max'] != null ? o[k + 'Max'] : (o['max_' + k] != null ? o['max_' + k] : o['Max' + K])));
    if (mx == null && P && P !== o) mx = num(P['max' + K]);
    return { v: num(v), max: mx };
  };
  const nut = (sv.nutrition || sv.nutrients || sv.diet || (d && d.nutrition) || {});
  const nget = (names) => { for (const n of names) { const g = get(nut, n); if (g.v != null) return g; const g2 = get(sv, n); if (g2.v != null) return g2; } return { v: null, max: null }; };
  return { health: get(sv, 'health'), hunger: get(sv, 'hunger'), thirst: get(sv, 'thirst'), stamina: get(sv, 'stamina'), oxygen: get(sv, 'oxygen'), blood: get(sv, 'blood'),
    carb: nget(['carb', 'carbs', 'carbohydrate', 'carbohydrates']), protein: nget(['protein', 'proteins']), lipid: nget(['lipid', 'lipids', 'fat', 'fats']) };
}
const ipPct = (o) => (o && o.v != null && o.max) ? Math.max(0, Math.min(100, o.v / o.max * 100)) : (o && o.v != null && o.v >= 0 && o.v <= 1.0001 ? o.v * 100 : null);
async function ipPlayerNow(env, sid) { // con đang chơi: danh sách online (2 giây/lần chung cả server) → thiếu thì hỏi riêng
  let P = null, L = null; try { L = await ipPlayers(env); P = ipFind(L, sid); } catch (e) {}
  if (!P && !Array.isArray(L) && (await ipIsHot())) return null; // 13/12 tối: đang quá tải → không hỏi riêng từng người (20 app × 6 giây = vượt 120 lần/phút)
  if (!P && Array.isArray(L)) return null; // z46: danh sách online đọc được mà không có → chưa vào game / chưa có khủng long, khỏi hỏi riêng (trước: mỗi app ngoài game hỏi riêng 4 giây/lần)
  if (!P) { const r = await ipGetC(env, '/players/' + sid, 10e3, 60e3); if (r.status === 200 && r.data) P = r.data.data || r.data.player || r.data; }
  return P && typeof P === 'object' ? P : null;
}
const IPMAX = new Map(); // 13/12 tối: sid → { at, S } mức tối đa (đói, khát, máu, dinh dưỡng) lần đọc được gần nhất
// 14/12 (trạm chuyển tiếp v28 /adm/fill): LÀM ĐẦY BẰNG PLUGIN TRÊN VPS thay lệnh IslePilot — chủ server: "đẩy hết qua bên plugin".
//   máu (heal) · thể lực (stamina) · đói (hunger) · khát (thirst) · dinh dưỡng (diet: plugin gọi hàm SetNutrientsStruct của game → hiện lên
//   máy người chơi). Trả { ok: true } · { ok: false, hard: true, message } (plugin trả lời: không có khủng long đang sống) · null (trạm
//   chuyển tiếp / plugin chưa sẵn sàng → nơi gọi dùng IslePilot như cũ). Không tốn lượt IslePilot (giới hạn 120 lệnh/phút cả server).
function fillWs(action, body) {
  body = body || {};
  if (action === 'dino.heal') return ['heal'];
  if (action === 'dino.fill_diet') return ['diet'];
  if (action === 'dino.vitals') return body.stamina != null ? ['stamina'] : [body.hunger != null ? 'hunger' : '', body.thirst != null ? 'thirst' : '', body.health != null ? 'heal' : ''].filter(Boolean);
  return null;
}
async function relayFill(env, sid, ws) {
  if (!ws || !ws.length || !env.RCON_PASS) return null;
  let j = null;
  try { const r = await relayAdm(env, 'POST', '/adm/fill', 'sid=' + sid + '\nw=' + ws.join(','), 7000); j = r && r.json; } catch (e) { return null; }
  if (!j) return null;
  if (j.ok) return { ok: true };
  if (j.code === 'dautruong') return { ok: false, hard: true, message: DT_MSG }; // 23/12: con đấu trường không được làm đầy
  if (/khong thay khung long|da chet/i.test(String(j.message || ''))) return { ok: false, hard: true, message: 'Chưa thấy khủng long đang sống của bạn trên máy chủ — vào game rồi thử lại.' };
  return null;
}
// ===== 23/12 (chủ server 18:33): ĐẤU TRƯỜNG — con trong đấu trường là con MƯỢN (100%, Prime sẵn), ra là trả lại con cũ.
// Trạm chuyển tiếp v48 cho biết ai đang ở trong (/adm/dt?ngan=1). Đang ở trong thì Trạm không nhận lệnh nào đụng vào con đang chơi:
// cất kho, lấy ra, nhập, trùng sinh, khôi phục khi chết, cho ăn, hồi máu, dịch chuyển, đổi đột biến, mua món dùng ngay…
// Trạm chuyển tiếp bản cũ hoặc không trả lời: giữ danh sách cũ tối đa 60 giây rồi coi như không có ai (đấu trường cũng không chạy lúc đó).
const DTM = { at: 0, ok: 0, v: null, fly: null };
async function dtNow(env, moi) {
  if (!env.RCON_PASS) return null;
  const tuoi = moi && DTM.v ? 400 : !DTM.v ? 20e3 : DTM.v.on || DTM.v.ds.size ? 3e3 : 15e3;
  if (Date.now() - DTM.at < tuoi) return DTM.v;
  if (!DTM.fly) DTM.fly = (async () => {
    let j = null; try { const r = await relayAdm(env, 'GET', '/adm/dt?ngan=1', '', 2500); j = r && r.json; } catch (e) {}
    DTM.at = Date.now();
    if (j && j.ok && Array.isArray(j.ds)) { const sk = DTM.at - (Number(j.now) || DTM.at); DTM.ok = DTM.at; DTM.v = { on: !!j.on, rieng: !!j.rieng, ds: new Set(j.ds.map(String)), ls: (Array.isArray(j.ls) ? j.ls : []).map((x) => [String(x[0]), Number(x[1]) + sk, Number(x[2]) > 0 ? Number(x[2]) + sk : 0]), canh: Array.isArray(j.canh) ? j.canh : [] }; }
    else if (DTM.v && DTM.at - DTM.ok > 60e3) DTM.v = null;
    return DTM.v;
  })().finally(() => { DTM.fly = null; });
  return DTM.fly;
}
async function dtIn(env, sid, moi) { const v = await dtNow(env, moi); return !!(v && v.ds.has(String(sid))); }
// mạng hạ gục lúc t (mili giây) có phải ở trong đấu trường không (ai trong 2 bên đang ở trong lúc đó, ± 15 giây)
function dtLuc(v, a, b, t) { return !!v && v.ls.some((x) => (x[0] === a || x[0] === b) && t >= x[1] - 15e3 && (!x[2] || t <= x[2] + 15e3)); }
const DT_MSG = 'Đang ở trong đấu trường. Thoát ra rồi dùng.';
const DT_NEN = /^\/v1\/(rfsnap|guard|psnap|pfix|restore|danger|giftprime|notify)$/; // app tự gọi nền → trả lời êm, không hiện gì
const DT_KHOA = /^\/v1\/(feed|mutlive|care|grow|sex|svc|snap|entomb|winheal|refund|autofreeze|tp|ipskin|ipsvc|ipprime|ippark|ipvipmut|ipmerge|iprb|ipg88|iprestore)$/;
async function dtGate(env, sid, path, b) { // null = cho qua
  const nen = DT_NEN.test(path), doi = path === '/v1/gift' || path === '/v1/iprcode';
  if (!nen && !DT_KHOA.test(path) && !(doi && b && b.op === 'mut')) return null;
  if (path === '/v1/ipsvc' && b && b.k === 'free') return null; // chỉ xem còn lượt miễn phí không
  const v = await dtNow(env); if (!v || (!v.on && !v.ds.size)) return null;
  if (!(await dtIn(env, sid, !nen))) return null;
  return [nen ? { ok: true, code: 'dautruong', off: true, events: [] } : { ok: false, code: 'dautruong', message: DT_MSG }, 200];
}
// 15/12 (chủ server): đặt % trưởng thành qua plugin trên VPS (trạm chuyển tiếp v29 /adm/grow → SetGrowth của game). Máy chủ quản lý không có lệnh đặt %.
async function relayGrow(env, sid, pct) {
  if (!env.RCON_PASS) return { ok: false, message: 'chưa nối trạm chuyển tiếp' };
  try { const r = await relayAdm(env, 'POST', '/adm/grow', 'sid=' + sid + '\ng=' + (pct / 100).toFixed(2), 9000), j = r && r.json; if (j && j.ok) { try { await new Promise((z) => setTimeout(z, 600)); await relayFill(env, sid, ['diet', 'hunger', 'thirst']); } catch (e) {} return { ok: true }; } // 15/12 01:14 (chủ server): vừa lên 88% thì dinh dưỡng / đói / khát tụt về gần 0% (mức tối đa tăng theo cỡ) → làm đầy luôn
    return { ok: false, message: String((j && (j.message || j.code)) || 'trạm chuyển tiếp không trả lời') }; }
  catch (e) { return { ok: false, message: String(e && e.message || e) }; }
}
async function ipAct(env, sid, action, body) {
  body = body || {};
  const cmd = (c) => ipApi(env, 'POST', '/commands', Object.assign({ steamId: sid }, c));
  const done = (r) => (r.status >= 200 && r.status < 300 && !(r.data && r.data.error)) ? 'ok' : 'fail:' + ipErr(r);
  if (action === 'garage.park') { await garDrop(sid); return done(await ipApi(env, 'POST', '/players/' + sid + '/garage/park', {})); }
  if (action === 'dino.prime') return done(await cmd({ action: 'setprime', eligible: true }));
  if (action === 'dino.growth_freeze') return done(await cmd({ action: 'setgrowth', frozen: body.freeze !== false }));
  if (action === 'dino.food_pack') return done(await cmd({ action: 'carcass', species: 'Triceratops', growth: 1, aheadM: 4 }));
  if (action === 'dino.fracture') return 'fail:Server mới chưa có lệnh chữa gãy xương.';
  if (action === 'ip.teleport') return done(await ipApi(env, 'POST', '/players/' + sid + '/teleport', { locationId: String(body.locationId || '') })); // 11/12 (z60)
  if (action === 'dino.mutations') { // chỉ điền ô TRỐNG của 4 ô chính, không bao giờ gỡ / đè đột biến đang có
    const r0 = await ipApi(env, 'GET', '/players/' + sid), P0 = r0.data && (r0.data.data || r0.data.player || r0.data);
    const ms = P0 && ((P0.dino && P0.dino.mutationSlots) || P0.mutationSlots), cur = ms && Array.isArray(ms.active) ? ms.active.slice(0, 4).map((x) => String(x || '')) : null;
    if (!cur) return 'fail:Chưa đọc được 4 ô đột biến của con đang chơi — vào game rồi thử lại.';
    while (cur.length < 4) cur.push('None');
    const empty = (x) => !x || /^none$/i.test(x), has = cur.filter((x) => !empty(x)).map((x) => x.toLowerCase());
    const want = (Array.isArray(body.own) ? body.own : []).map((x) => (x == null ? '' : String(x).trim())).filter(Boolean).filter((x) => !has.includes(x.toLowerCase()));
    if (!want.length) return 'ok';
    const out = cur.slice(); let n = 0;
    const pos = Array.isArray(body.pos) ? body.pos.slice(0, 4).map((x) => (x == null ? '' : String(x).trim().toLowerCase())) : null; // z62: ô app đã xếp (đột biến kén ô) — trống thì đặt đúng ô đó
    for (const x of want) { let i = pos ? pos.findIndex((p, k) => p === x.toLowerCase() && empty(out[k])) : -1; if (i < 0) i = out.findIndex(empty); if (i < 0) break; out[i] = x; n++; }
    if (!n) return 'fail:4 ô đột biến chính đã đầy.';
    return done(await cmd({ action: 'mutations', active: out.map((x) => (empty(x) ? 'None' : x)) }));
  }
  { const ws = fillWs(action, body); if (ws && ws.length) { const rf = await relayFill(env, sid, ws); if (rf && rf.ok) return 'ok'; if (rf && rf.hard) return 'fail:' + rf.message; } } // 14/12: plugin trước, IslePilot dự phòng
  const P = await ipPlayerNow(env, sid); let S = P && ipStatsOf(P);
  // 13/12 tối: IslePilot quá tải không đọc được chỉ số → dùng mức tối đa đọc được gần nhất của người này (≤ 30 phút) để lệnh làm đầy vẫn chạy
  const mk = new Request('https://tram-cache.vnut/ipmax/' + sid);
  if (S && S.hunger.max) { if (IPMAX.size > 3000) IPMAX.clear(); IPMAX.set(sid, { at: Date.now(), S }); try { await caches.default.put(mk, new Response(JSON.stringify({ at: Date.now(), S }), { headers: { 'Cache-Control': 'max-age=1800', 'content-type': 'application/json' } })); } catch (e) {} }
  else if (!S) { let m = IPMAX.get(sid); if (!m) { try { const h = await caches.default.match(mk); if (h) m = await h.json(); } catch (e) {} } if (m && m.S && Date.now() - m.at < 1800e3) S = m.S; }
  if (!S) return 'fail:Chưa thấy khủng long của bạn trên máy chủ — vào game với khủng long đang sống rồi thử lại.';
  if (action === 'dino.heal') { if (!S.health.max) return 'fail:Chưa đọc được máu tối đa — vào game rồi thử lại.'; return done(await cmd({ action: 'setstats', health: S.health.max })); }
  if (action === 'dino.fill_diet') {
    const mx = (o) => o.max || S.hunger.max || (o.v != null && o.v <= 1.0001 ? 1 : null); // 11/12 (z60): thang dinh dưỡng = mức đói tối đa (IslePilot trả số tuyệt đối, vd 5,2/18). Trước: ô đang 0 bị hiểu là thang 0–1 → gửi 1 → β γ không lên
    const a = mx(S.carb), b = mx(S.protein), c = mx(S.lipid);
    if (!a || !b || !c) return 'fail:Chưa đọc được dinh dưỡng của con đang chơi — vào game rồi thử lại.';
    return done(await cmd({ action: 'setnutrition', carb: a, protein: b, lipid: c }));
  }
  if (action === 'dino.vitals') {
    if (body.stamina != null) { if (!S.stamina.max) return 'fail:Chưa đọc được thể lực tối đa — vào game rồi thử lại.'; return done(await cmd({ action: 'setstamina', stamina: S.stamina.max, maxStamina: S.stamina.max })); }
    const c = { action: 'setstats' };
    if (body.hunger != null) { if (!S.hunger.max) return 'fail:Chưa đọc được mức đói tối đa — vào game rồi thử lại.'; c.hunger = S.hunger.max; }
    if (body.thirst != null) { if (!S.thirst.max) return 'fail:Chưa đọc được mức khát tối đa — vào game rồi thử lại.'; c.thirst = S.thirst.max; }
    if (body.health != null) { if (!S.health.max) return 'fail:Chưa đọc được máu tối đa — vào game rồi thử lại.'; c.health = S.health.max; }
    if (Object.keys(c).length < 2) return 'fail:Không có gì để làm.';
    return done(await cmd(c));
  }
  return 'fail:Lệnh này chưa có trên server mới.';
}
// chạy 1 lệnh: IslePilot (khi có khoá) hoặc Synstack (cũ). Trả { res: 'ok'|'fail:..'|'pending', id }
async function actRun(env, sid, action, body, reason) {
  if (env.ISLEPILOT_API_KEY) { let res; try { res = await ipAct(env, sid, action, body); } catch (e) { res = 'fail:' + String(e && e.message || e).slice(0, 120); } return { res, id: null }; }
  const r = await api(env, 'POST', '/actions/' + action, Object.assign({ steam_id: sid, reason }, body || {}));
  if (r.status >= 300) return { res: 'fail:' + errMsg(r), id: null };
  const id = r.data && r.data.id;
  return { res: await actionResult(env, id), id };
}
// 14/12 (z211): ĐO GIẬT LAG trên máy người chơi — app gửi bản tóm tắt ~10 phút/lần (máy: số nhân, RAM, card đồ hoạ; app: thời gian
// mở TAB, chuyển mục, khung hình bị khựng, CPU / RAM của app). Mỗi người 1 bản / ngày (gộp dồn), giữ 7 ngày. Chủ server xem ở app quản lý (lệnh q.perf).
const perfDay = (t) => new Date((t || Date.now()) + 7 * 3600e3).toISOString().slice(0, 10).replace(/-/g, '');
async function perfPost(env, pl, b) {
  if (!env.KV) return [{ ok: true }, 200];
  const sid = String(pl.s || ''); if (!/^7656119\d{10}$/.test(sid)) return [{ ok: false }, 400];
  const num = (v, a, z) => { v = Number(v); return isFinite(v) ? Math.max(a, Math.min(z, v)) : null; };
  const d = b && typeof b.d === 'object' && b.d ? b.d : {};
  const key = 'perf:' + perfDay() + ':' + sid, old = (await env.KV.get(key, 'json')) || { sid, n: 0, tab: [], sw: [], jank: 0, jmax: 0, lt: 0, ltmax: 0, cpu: [], mem: [] };
  old.n++; old.at = Date.now(); old.ver = String(d.ver || '').slice(0, 20); old.name = String(d.name || '').slice(0, 40);
  old.hw = { cores: num(d.cores, 0, 256), ram: num(d.ram, 0, 1024), gpu: String(d.gpu || '').slice(0, 120), soft: !!d.soft, res: String(d.res || '').slice(0, 20), low: !!d.low };
  const add = (arr, v, m) => { (Array.isArray(v) ? v : []).slice(0, 60).forEach((x) => { const y = num(x, 0, 60000); if (y != null) arr.push(Math.round(y)); }); while (arr.length > m) arr.shift(); };
  add(old.tab, d.tab, 200); add(old.sw, d.sw, 200); add(old.cpu, d.cpu, 144); add(old.mem, d.mem, 144);
  old.jank += num(d.jank, 0, 1e6) || 0; old.jmax = Math.max(old.jmax, num(d.jmax, 0, 60000) || 0);
  old.lt += num(d.lt, 0, 1e6) || 0; old.ltmax = Math.max(old.ltmax, num(d.ltmax, 0, 60000) || 0);
  old.vis = (old.vis || 0) + (num(d.vis, 0, 3600) || 0);
  { const m = Array.isArray(d.mm) ? d.mm : [], o = Array.isArray(old.mm) ? old.mm : [0, 0, 0]; old.mm = [o[0] + (num(m[0], 0, 1e7) || 0), o[1] + (num(m[1], 0, 1e7) || 0), Math.max(o[2] || 0, num(m[2], 0, 60000) || 0)]; } // z321: bản đồ tròn — số lần vẽ / vẽ chậm / lâu nhất (ms)
  if (Array.isArray(d.st) && d.st.length) old.st = (Array.isArray(old.st) ? old.st : []).concat(d.st.slice(0, 20).map((x) => String(x).replace(/[<>]/g, '').slice(0, 80))).slice(-60); // 9.31: từng lần nghẽn (giờ · cách vẽ · mục · ms · trang bận · card trả lời)
  if (d.ve) old.ve = String(d.ve).replace(/[<>]/g, '').slice(0, 20);
  await env.KV.put(key, JSON.stringify(old), { expirationTtl: 7 * 86400 });
  return [{ ok: true }, 200];
}
async function perfList(env, a) {
  const day = /^\d{8}$/.test(String(a.day || '')) ? String(a.day) : perfDay(), out = []; let cur;
  for (let i = 0; i < 10; i++) { const l = await env.KV.list({ prefix: 'perf:' + day + ':', cursor: cur }); for (const k of l.keys) { const v = await env.KV.get(k.name, 'json'); if (v) out.push(v); } if (l.list_complete) break; cur = l.cursor; }
  return [{ ok: true, day, rows: out }, 200];
}
// /v1/ipstat: chỉ số con đang chơi từ IslePilot (cho vòng Tự động nuôi: dinh dưỡng, ô-xy, máu tối đa)
async function ipStat(env, pl) {
  const sid = String(pl.s), P = await ipPlayerNow(env, sid);
  if (!P) return [{ ok: true, online: false }, 200];
  const S = ipStatsOf(P), pct = {}, max = {};
  for (const k of ['carb', 'protein', 'lipid']) if (S[k].v != null && !S[k].max && S.hunger.max) S[k].max = S.hunger.max; // dinh dưỡng không kèm mức tối đa → thang theo mức đói tối đa (như lệnh làm đầy) · z60: cả khi số ≤ 1
  for (const k of Object.keys(S)) { const p = ipPct(S[k]); if (p != null) pct[k] = Math.round(p * 10) / 10; if (S[k].max) max[k] = S[k].max; }
  const o = { ok: true, online: true, pct, max };
  if (String(pl.s) === KT_OWNER) { // chủ server: tên các trường IslePilot trả về (để dò cấu trúc)
    const d = (P.dino && typeof P.dino === 'object') ? P.dino : null, sv = d && (d.stats || d.vitals);
    o.shape = { p: Object.keys(P).slice(0, 40), d: d ? Object.keys(d).slice(0, 40) : null, s: sv && typeof sv === 'object' ? Object.keys(sv).slice(0, 40) : null };
  }
  return [o, 200];
}
// món chăm sóc → lệnh IslePilot (trước khi trừ tiền: kiểm tra đủ dữ liệu)
async function ipCareCmd(env, sid, it) {
  const a = it.a, B = it.b || {};
  if (a === 'dino.fracture') return { maint: 'Chữa gãy xương đang bảo trì.' };
  if (a === 'dino.prime') return { cmd: { action: 'setprime', steamId: sid, eligible: true } };
  if (a === 'dino.body_drop') return { cmd: { action: 'carcass', steamId: sid, species: String(B.species || 'Triceratops'), growth: 1, aheadM: 4 } };
  const M = await ipMaxes(env, sid);
  if (!M) return { err: 'Không đọc được khủng long của bạn — vào game với khủng long đang sống rồi mua.' };
  if (a === 'dino.fill_diet') { if (!M.hunger) return { err: 'Chưa đọc được chỉ số dinh dưỡng — vào game rồi thử lại.' }; return { cmd: { action: 'setnutrition', steamId: sid, carb: M.hunger, protein: M.hunger, lipid: M.hunger } }; }
  if (a === 'dino.heal') { if (!M.health) return { err: 'Chưa đọc được máu tối đa — vào game rồi thử lại.' }; return { cmd: { action: 'setstats', steamId: sid, health: M.health } }; }
  if (a === 'dino.vitals') {
    if (B.stamina != null) { if (!M.stamina) return { err: 'Chưa đọc được thể lực tối đa — vào game rồi thử lại.' }; return { cmd: { action: 'setstamina', steamId: sid, stamina: M.stamina, maxStamina: M.stamina } }; }
    const c = { action: 'setstats', steamId: sid };
    if (B.thirst != null) { if (!M.thirst) return { err: 'Chưa đọc được mức khát tối đa — vào game rồi thử lại.' }; c.thirst = M.thirst; }
    if (B.hunger != null) { if (!M.hunger) return { err: 'Chưa đọc được mức đói tối đa — vào game rồi thử lại.' }; c.hunger = M.hunger; }
    if (B.health != null) { if (!M.health) return { err: 'Chưa đọc được máu tối đa — vào game rồi thử lại.' }; c.health = M.health; }
    if (Object.keys(c).length <= 2) return { err: 'Món này chưa cài đúng.' };
    return { cmd: c };
  }
  return { maint: 'Món này đang bảo trì.' };
}
const ipErr = (r) => (r && r.status === 429 ? 'Máy chủ đang quá tải lệnh — app sẽ tự thử lại sau ít giây' : r && r.data && (r.data.error || r.data.message) ? String(r.data.error || r.data.message).slice(0, 140) : 'Máy chủ ' + (r && r.status)); // z60: 429 nói rõ
// 20/12 (chủ server): chủ server TỰ TẠO món khủng long bán — chọn loài + số đột biến (0/4/8/12/16) + giá. Con mẫu lấy từ Shop dino cùng loài;
// có món tự tạo thì Cửa hàng chỉ hiện các món này (Shop dino lúc đó chỉ còn là kho con mẫu).
async function vsdGet(env) { try { const L = env.KV && (await env.KV.get('vsd', 'json')); return Array.isArray(L) ? L.map(vsdClean).filter(Boolean) : []; } catch (e) { return []; } }
function vsdClean(it) {
  if (!it || typeof it !== 'object') return null;
  const id = String(it.id || ''), sp = String(it.sp || ''), nm = Number(it.nm) | 0;
  if (!/^vd_[a-z0-9]{4,16}$/.test(id) || !/^[A-Za-z]{3,30}$/.test(sp) || ![0, 4, 8, 12, 16].includes(nm)) return null;
  return { id, sp, nm, price: Math.max(0, Math.min(1e6, Math.round(Number(it.price) || 0))), name: String(it.name || '').replace(/[<>]/g, '').trim().slice(0, 60), on: it.on !== false };
}
const vsdTpl = (list, sp) => (list || []).filter((x) => spKeyT(x.sp) === spKeyT(sp)).sort((a, b) => Math.abs(a.growth - 88) - Math.abs(b.growth - 88) || a.price - b.price)[0] || null;
const vsdName = (v) => v.name || (v.sp + (v.nm ? ' · ' + v.nm + ' đột biến' : ''));
async function shopBuyIP(env, sid, own, it, b) {
  const label = it.name, oid = sid + ':' + it.id + ':' + Date.now() + ':' + Math.random().toString(36).slice(2, 8);
  if (it.cat === 'skin') return [{ ok: false, code: 'maint', message: 'Cửa hàng skin đang tạm bảo trì.' }, 503];
  if (!own && shopGapOn(it)) { const cw = await kvWait(env, 'shop:' + shopGapKey(it) + ':' + sid, SHOP_GAP); if (cw) return [{ ok: false, code: 'too_soon', retry_in: cw, message: 'Món này mỗi 10 phút mua được 1 lần — thử lại sau ' + waitTxt(cw) + '.' }, 429]; }
  const w = throttle('shop:' + sid, 4000); if (w) return [{ ok: false, code: 'too_soon', retry_in: w, message: 'Chờ ' + w + ' giây rồi mua tiếp.' }, 429];
  if (it.ip) { // khủng long: IslePilot tự trừ tiền + đưa vào garage
    // 19/12 22:39 (chủ server): người mua TỰ CHỌN đột biến (đúng số ô của con trong cửa hàng). Con vào kho vẫn mang bộ mặc định;
    // lấy ra chơi rồi bấm CỘNG ĐỘT BIẾN (ô NHẬP CODE) là đổi sang bộ đã chọn — dùng chung hàng chờ của khủng long nhận từ code.
    let pickS = null;
    if (it.nm >= 4 && (it.vd || (Array.isArray(b && b.m) && b.m.some(Boolean)))) { pickS = rcdSlots(b && b.m, it.nm); if (!pickS) { last.delete('shop:' + sid); return [{ ok: false, message: 'Chọn đủ ' + it.nm + ' đột biến (trong mỗi nhóm ô không chọn trùng).' }, 400]; } }
    const fee = it.vd ? (own ? 0 : it.price) : it.price; let adj = 0;
    if (it.vd) { // món chủ server tự tạo: giá do chủ server đặt ≠ giá con mẫu → bù / trừ phần chênh trước khi lấy con mẫu
      if (fee > 0) { const bal = await ipBal(env, sid);
        if (bal == null) { last.delete('shop:' + sid); return [{ ok: false, message: 'Chưa đọc được ví ULTRA — thử lại sau ít giây.' }, 503]; }
        if (bal < fee) { last.delete('shop:' + sid); return [{ ok: false, code: 'pay_failed', message: 'Không đủ ULTRA (cần ' + fee + ', còn ' + bal + ').' }, 402]; } }
      adj = (Number(it.tprice) || 0) - fee;
      if (adj !== 0) { const c = await ipApi(env, 'POST', '/players/' + sid + '/currency', { amount: adj, reason: 'Overlay Vietnam Ultra · Cửa hàng · ' + label }, 'vnsha:' + oid);
        if (!c || c.status >= 300 || (c.data && c.data.error)) { last.delete('shop:' + sid); return [{ ok: false, code: 'pay_failed', message: 'Chưa trừ được ULTRA: ' + ipErr(c) }, 502]; } }
    }
    let G0 = null; if (pickS) { try { G0 = await rbGarIds(env, sid); } catch (e) {} } // 20/12: nhớ kho trước khi mua → biết đúng con vừa mua để lấy ra là TỰ có đột biến đã chọn
    const r = await ipApi(env, 'POST', '/shop/dinos/' + encodeURIComponent(it.ipid) + '/buy', { steamId: sid }, 'vnshop:' + oid);
    if (r.status >= 300 && adj !== 0) { try { await ipApi(env, 'POST', '/players/' + sid + '/currency', { amount: -adj, reason: 'Overlay Vietnam Ultra · hoàn lại (chưa mua được) · ' + label }, 'vnshb:' + oid); } catch (e) {} }
    if (r.status >= 300) { last.delete('shop:' + sid); await shopLog(env, { s: sid, i: it.id, n: label, f: fee, r: 'fail ' + ipErr(r) }); return [{ ok: false, message: /garage is full/i.test(ipErr(r)) ? 'Kho của bạn không đủ chỗ chứa.' : /insufficient|not enough|balance|funds/i.test(ipErr(r)) ? 'Không đủ ULTRA (cần ' + fee + ').' : ipErr(r) }, 502]; }
    if (!own) await useAdd(env, 'shop', sid);
    await shopLog(env, { s: sid, i: it.id, n: label, f: fee, r: 'ok ip' + (it.vd ? ' vd' : '') }); try { await garDrop(sid); } catch (e) {}
    let auto = false;
    if (pickS && G0) { // tìm đúng con vừa vào kho → ghi vào hàng chờ theo MÃ CON (giống con F3 của Tự động trùng sinh): lấy ra khỏi kho là tự cộng, không phải bấm gì
      try { let nid = ''; for (let i = 0; i < 4 && !nid; i++) { if (i) await new Promise((z) => setTimeout(z, 900)); const G1 = await rbGarIds(env, sid); if (G1) { const n = G1.filter((o) => !G0.some((q) => q.id === o.id) && spKeyT(o.sp) === spKeyT(it.sp)); if (n.length) nid = n[n.length - 1].id; } }
        if (nid) { const bk = 'rbpend:' + sid; let B = (await env.KV.get(bk, 'json')) || []; B.push({ id: nid, sp: it.sp, m: pickS, st: 0, g: it.growth, shop: 1, at: Date.now() }); await env.KV.put(bk, JSON.stringify(B.slice(-60)), { expirationTtl: 120 * 86400 }); auto = true; } } catch (e) {}
    }
    if (pickS && !auto) { try { const pk = 'rcdp:' + sid; let P = (await env.KV.get(pk, 'json')) || []; P.push({ sp: it.sp, name: it.name, m: pickS, n: it.nm, code: 'CỬA HÀNG', at: Date.now(), pr: 0 }); if (P.length > 20) P = P.slice(-20); await env.KV.put(pk, JSON.stringify(P), { expirationTtl: 90 * 86400 }); } catch (e) { pickS = null; } }
    return [{ ok: true, fee, state: 'delivered', item: it.id, name: label, cd: 0, bal: await ipBal(env, sid), message: 'Đã mua ' + label + ' — khủng long đã vào kho.' + (pickS && auto ? ' Lấy con này ra khỏi kho là tự có đủ ' + it.nm + ' đột biến bạn đã chọn.' : pickS ? ' Lấy con này ra chơi rồi bấm CỘNG ĐỘT BIẾN ở ô NHẬP CODE (tab Nhiệm vụ) để đổi sang ' + it.nm + ' đột biến bạn đã chọn.' : '') }, 200];
  }
  if (await dtIn(env, sid, true)) { last.delete('shop:' + sid); return [{ ok: false, code: 'dautruong', message: DT_MSG }, 409]; } // 23/12: món dùng ngay cho con đang chơi
  if (it.cat === 'plant') { // 16/12: trừ ULTRA → mọc cây; không mọc được thì hoàn tiền
    const fee = own ? 0 : it.price;
    if (fee > 0) {
      const bal = await ipBal(env, sid);
      if (bal == null) { last.delete('shop:' + sid); return [{ ok: false, message: 'Chưa đọc được ví ULTRA — báo chủ server.' }, 503]; }
      if (bal < fee) { last.delete('shop:' + sid); return [{ ok: false, code: 'pay_failed', message: 'Không đủ ULTRA (cần ' + fee + ', còn ' + bal + ').' }, 402]; }
      const t = await ipApi(env, 'POST', '/players/' + sid + '/currency', { amount: -fee, reason: 'Overlay Vietnam Ultra · Cửa hàng · ' + label }, 'vnsht:' + oid);
      if (t.status >= 300) { last.delete('shop:' + sid); return [{ ok: false, code: 'pay_failed', message: 'Không trừ được ' + fee + ' ULTRA: ' + ipErr(t) }, 502]; }
    }
    const pr = await relayPlant(env, sid, it.k);
    if (!pr.ok) {
      if (fee > 0) await ipApi(env, 'POST', '/players/' + sid + '/currency', { amount: fee, reason: 'Overlay Vietnam Ultra · hoàn tiền Cửa hàng · ' + label }, 'vnshr:' + oid);
      last.delete('shop:' + sid); await shopLog(env, { s: sid, i: it.id, n: label, f: fee, r: 'fail ' + pr.message });
      return [{ ok: false, refunded: fee > 0, message: pr.message + (fee ? ' (đã hoàn ' + fee + ' ULTRA)' : '') }, 409];
    }
    if (!own) await useAdd(env, 'shop', sid);
    await shopLog(env, { s: sid, i: it.id, n: label, f: fee, r: 'ok vps' });
    return [{ ok: true, fee, state: 'delivered', item: it.id, name: label, cd: 0, bal: await ipBal(env, sid), message: 'Đã mua ' + label + ' — cây đã mọc trước mặt bạn.' }, 200];
  }
  const FW = fillWs(it.a, it.b); // 14/12: món làm đầy (máu, thể lực, đói, khát, dinh dưỡng) → plugin trên VPS trước, IslePilot dự phòng
  let C = null;
  if (!FW || !FW.length) {
    C = await ipCareCmd(env, sid, it);
    if (C.maint) { last.delete('shop:' + sid); return [{ ok: false, code: 'maint', message: C.maint }, 503]; }
    if (C.err) { last.delete('shop:' + sid); return [{ ok: false, message: C.err }, 409]; }
  }
  const fee = own ? 0 : it.price;
  if (fee > 0) {
    const bal = await ipBal(env, sid);
    if (bal == null) { last.delete('shop:' + sid); return [{ ok: false, message: 'Chưa đọc được ví ULTRA — báo chủ server.' }, 503]; }
    if (bal < fee) { last.delete('shop:' + sid); return [{ ok: false, code: 'pay_failed', message: 'Không đủ ULTRA (cần ' + fee + ', còn ' + bal + ').' }, 402]; }
    const t = await ipApi(env, 'POST', '/players/' + sid + '/currency', { amount: -fee, reason: 'Overlay Vietnam Ultra · Cửa hàng · ' + label }, 'vnsht:' + oid);
    if (t.status >= 300) { last.delete('shop:' + sid); return [{ ok: false, code: 'pay_failed', message: 'Không trừ được ' + fee + ' ULTRA: ' + ipErr(t) }, 502]; }
  }
  const shopBack = async (why) => {
    if (fee > 0) await ipApi(env, 'POST', '/players/' + sid + '/currency', { amount: fee, reason: 'Overlay Vietnam Ultra · hoàn tiền Cửa hàng · ' + label }, 'vnshr:' + oid);
    last.delete('shop:' + sid); await shopLog(env, { s: sid, i: it.id, n: label, f: fee, r: 'fail ' + why });
    return [{ ok: false, refunded: fee > 0, message: why + (fee ? ' (đã hoàn ' + fee + ' ULTRA)' : '') }, 502];
  };
  let via = 'ip';
  if (FW && FW.length) {
    const rf = await relayFill(env, sid, FW);
    if (rf && rf.ok) via = 'vps';
    else if (rf && rf.hard) return shopBack(rf.message);
    else { C = await ipCareCmd(env, sid, it); if (C.maint || C.err) return shopBack(C.maint || C.err); }
  }
  if (via !== 'vps') {
    const r = await ipApi(env, 'POST', '/commands', C.cmd, 'vnshc:' + oid);
    if (r.status >= 300) return shopBack(ipErr(r));
  }
  if (!own) { await useAdd(env, 'shop', sid); if (shopGapOn(it)) await kvMark(env, 'shop:' + shopGapKey(it) + ':' + sid, SHOP_GAP); }
  await shopLog(env, { s: sid, i: it.id, n: label, f: fee, r: 'ok ' + via });
  return [{ ok: true, fee, state: 'delivered', item: it.id, name: label, cd: !own && shopGapOn(it) ? SHOP_GAP / 1000 : 0, bal: await ipBal(env, sid), message: 'Đã mua ' + label + '.' }, 200];
}
async function shopApi(env, pl, b) {
  const sid = String(pl.s), op = String(b.op || 'list'), S = await getSec(env), own = S.owners.includes(sid);
  if (op === 'list' && env.ISLEPILOT_API_KEY) { // 11/12: qua IslePilot
    const L = (await shopCfg(env)).filter((x) => x.cat === 'care' || x.cat === 'food');
    const vis = L.filter((x) => x.on || own), cds = own ? [] : await Promise.all(vis.map((x) => shopGapOn(x) ? kvWait(env, 'shop:' + shopGapKey(x) + ':' + sid, SHOP_GAP) : 0));
    const ID = await ipShopDinos(env);
    const care = vis.map((x, i) => ({ id: x.id, cat: x.cat, name: x.name, price: own ? 0 : x.price, real: x.price, on: x.on, pick: '', sp: isXac(x) ? x.b.species : x.sp || '', img: x.img || '', growth: 0, uses: 0, cd: cds[i] || 0, maint: x.a === 'dino.fracture', xac: isXac(x) ? 1 : 0 }));
    const V = await vsdGet(env);
    const dinos = V.length
      ? V.map((v) => ({ v, t: vsdTpl(ID.list, v.sp) })).filter((q) => own || (q.v.on && q.t)).map((q) => ({ id: q.v.id, cat: 'dino', name: vsdName(q.v), price: own ? 0 : q.v.price, real: q.v.price, on: q.v.on, pick: '', sp: q.v.sp, img: '', growth: q.t ? q.t.growth : 0, uses: 0, cd: 0, ip: 1, vd: 1, nm: q.v.nm, notpl: !q.t }))
      : ID.list.map((x) => ({ id: x.id, cat: 'dino', name: x.name, price: x.price, real: x.price, on: true, pick: '', sp: x.sp, img: '', growth: x.growth, uses: 0, cd: 0, ip: 1, nm: x.nm || 0 }));
    const plants = PLANTS.map((x) => ({ id: x.id, cat: 'plant', name: x.name, price: own ? 0 : x.price, real: x.price, on: true, pick: '', sp: x.name, img: '', growth: 0, uses: 0, cd: 0, big: x.big }));
    const o = { ok: true, owner: own, ip: true, skin_maint: SHOP_SKIN_MAINT, gap: SHOP_GAP / 1000, items: dinos.concat(care, plants), left: Math.max(0, SHOP_DAY - (await usedToday(env, 'shop', sid))), bal: await ipBal(env, sid) };
    if (own) { o.ip_err = ID.err || ''; o.ip_raw = ID.raw || ''; o.vsd = V; o.vsp = [...new Set(ID.list.map((x) => x.sp))].sort(); o.xsp = XAC_SP; }
    return [o, 200];
  }
  if (op === 'list') {
    const L = await shopCfg(env);
    const vis = L.filter((x) => x.on || own), cds = own ? [] : await Promise.all(vis.map((x) => shopGapOn(x) ? kvWait(env, 'shop:' + shopGapKey(x) + ':' + sid, SHOP_GAP) : 0));
    const o = { ok: true, owner: own, gap: SHOP_GAP / 1000, items: vis.map((x, i) => ({ id: x.id, cat: x.cat, name: x.name, price: own ? 0 : x.price, real: x.price, on: x.on, pick: x.pick || '', sp: x.sp || (x.g && x.g.kind === 'dino' ? String(x.g.species).replace(/^BP_|_C$/g, '') : ''), img: x.img || '', growth: x.g && x.g.growth_pct || 0, uses: x.g && x.g.uses || 0, cd: cds[i] || 0 })), left: Math.max(0, SHOP_DAY - (await usedToday(env, 'shop', sid))), bal: await gBal(env, sid) };
    if (L.some((x) => x.on && x.pick === 'species')) o.species = (await shopSpecies(env)).map((x) => ({ id: x.id, name: x.name }));
    return [o, 200];
  }
  if (op === 'dsave') { // chủ server lưu danh sách khủng long tự tạo để bán
    if (!own) return [{ ok: false, code: 'not_owner', message: 'Chỉ chủ server.' }, 403];
    if (!env.KV) return [{ ok: false, message: 'Trạm chưa có KV.' }, 503];
    if (!Array.isArray(b.items)) return [{ ok: false, message: 'Thiếu danh sách.' }, 400];
    const seen = new Set(), clean = []; for (const it of b.items.slice(0, 80)) { const c = vsdClean(it); if (c && !seen.has(c.id)) { seen.add(c.id); clean.push(c); } }
    await env.KV.put('vsd', JSON.stringify(clean));
    return [{ ok: true, items: clean }, 200];
  }
  if (op === 'xadd') { // 25/12: chủ server thêm nhiều món xác một lần (đã bán rồi thì chỉ đổi giá + bật lại)
    if (!own) return [{ ok: false, code: 'not_owner', message: 'Chỉ chủ server.' }, 403];
    if (!env.KV) return [{ ok: false, message: 'Trạm chưa có KV.' }, 503];
    const sps = [...new Set((Array.isArray(b.sp) ? b.sp.slice(0, 40) : []).map(xacSp).filter(Boolean))], price = Math.round(Number(b.price) || 0);
    if (!sps.length) return [{ ok: false, message: 'Chọn ít nhất 1 loài.' }, 400];
    if (!(price > 0 && price <= 1e6)) return [{ ok: false, message: 'Nhập giá bán (ULTRA).' }, 400];
    shopCfgMem = null; const L = (await shopCfg(env)).slice(); // đọc bản mới nhất, không dùng bản nhớ 20 giây
    for (const sp of sps) {
      const cu = L.find((x) => isXac(x) && x.b.species === sp);
      if (cu) { cu.price = price; cu.on = true; } else L.push(shopClean({ id: 'xac_' + sp.toLowerCase(), cat: 'food', name: 'Xác ' + sp, price, on: true, a: 'dino.body_drop', b: { species: sp } }));
    }
    await env.KV.put('shopcfg', JSON.stringify(L)); shopCfgMem = null;
    return [{ ok: true, n: sps.length }, 200];
  }
  if (op === 'cfg' || op === 'save' || op === 'log') {
    if (!own) return [{ ok: false, code: 'not_owner', message: 'Chỉ chủ server.' }, 403];
    if (op === 'log') { let L = []; try { L = (env.KV && (await env.KV.get('shoplog', 'json'))) || []; } catch (e) {} return [{ ok: true, log: L.slice(0, 120) }, 200]; }
    if (op === 'cfg') return [{ ok: true, items: await shopCfg(env), species: await shopSpecies(env) }, 200];
    if (!env.KV) return [{ ok: false, message: 'Trạm chưa có KV.' }, 503];
    const arr = Array.isArray(b.items) ? b.items.slice(0, 120) : null;
    if (!arr) return [{ ok: false, message: 'Thiếu danh sách.' }, 400];
    const seen = new Set(), clean = [];
    for (const it of arr) { const c = shopClean(it); if (c && !seen.has(c.id)) { seen.add(c.id); clean.push(c); } }
    await env.KV.put('shopcfg', JSON.stringify(clean)); shopCfgMem = null;
    return [{ ok: true, items: clean }, 200];
  }
  if (op !== 'buy') return [{ ok: false, message: 'Không có.' }, 400];
  let it = (await shopCfg(env)).find((x) => x.id === String(b.id || ''));
  if (/^pl_/.test(String(b.id || ''))) it = PLANTS.find((x) => x.id === String(b.id)) || null; // 16/12: cửa hàng thực vật
  if (env.ISLEPILOT_API_KEY && /^ipd_/.test(String(b.id || ''))) it = (await ipShopDinos(env)).list.find((x) => x.id === String(b.id)) || null; // 11/12: khủng long của Shop dino IslePilot
  if (env.ISLEPILOT_API_KEY && /^vd_/.test(String(b.id || ''))) { // 20/12: món khủng long chủ server tự tạo
    const v = (await vsdGet(env)).find((x) => x.id === String(b.id)), t = v ? vsdTpl((await ipShopDinos(env)).list, v.sp) : null;
    if (v && !t) return [{ ok: false, code: 'no_tpl', message: 'Món này tạm chưa bán được — Shop khủng long chưa có con mẫu ' + v.sp + '.' }, 409];
    it = v ? { id: v.id, cat: 'dino', name: vsdName(v), price: v.price, on: v.on, sp: v.sp, growth: t.growth, ip: 1, vd: 1, nm: v.nm, ipid: t.ipid, tprice: t.price } : null;
  }
  if (!it || (!it.on && !own)) return [{ ok: false, code: 'gone', message: 'Món này hiện không bán.' }, 404];
  if (!own && (await usedToday(env, 'shop', sid)) >= SHOP_DAY) return [{ ok: false, code: 'day_limit', message: 'Hôm nay bạn đã mua đủ ' + SHOP_DAY + ' lần — mai quay lại nhé.' }, 429];
  if (!own && shopGapOn(it)) { const cw = await kvWait(env, 'shop:' + shopGapKey(it) + ':' + sid, SHOP_GAP); if (cw) return [{ ok: false, code: 'too_soon', retry_in: cw, message: 'Món này mỗi 10 phút mua được 1 lần — thử lại sau ' + waitTxt(cw) + '.' }, 429]; }
  if (env.ISLEPILOT_API_KEY) return await shopBuyIP(env, sid, own, it, b); // 11/12: Synstack đã bỏ → mua qua IslePilot
  const w = throttle('shop:' + sid, 4000);
  if (w) return [{ ok: false, code: 'too_soon', retry_in: w, message: 'Chờ ' + w + ' giây rồi mua tiếp.' }, 429];
  let body = null, label = it.name;
  if (it.a) {
    body = Object.assign({ steam_id: sid }, it.b);
    if (it.pick === 'species') {
      const sp = (await shopSpecies(env)).find((x) => x.id === String(b.species || ''));
      if (!sp) { last.delete('shop:' + sid); return [{ ok: false, message: 'Chọn loài khủng long.' }, 400]; }
      body.species = sp.id; label += ' · ' + sp.name;
    }
  } else {
    const g = Object.assign({}, it.g);
    if (it.cat === 'dino') {
      const M = Array.isArray(b.muts) ? b.muts.slice(0, 4) : [], seen = new Set(), own4 = [null, null, null, null];
      for (let i = 0; i < M.length; i++) { const n = String(M[i] || '').trim(); if (!n) continue; if (!SHOP_MUTS.includes(n) || seen.has(n)) { last.delete('shop:' + sid); return [{ ok: false, message: 'Đột biến không hợp lệ: ' + n.slice(0, 40) }, 400]; } seen.add(n); own4[i] = n; }
      g.sex = Math.random() < 0.5 ? 'male' : 'female'; delete g.entomb;
      if (seen.size) g.mutations = own4;
      label += ' · ' + (g.sex === 'male' ? 'đực' : 'cái') + (seen.size ? ' · ' + seen.size + ' đột biến' : '');
    } else if (it.pick === 'sex') { const x = String(b.sex || '').toLowerCase(); if (x !== 'male' && x !== 'female') { last.delete('shop:' + sid); return [{ ok: false, message: 'Chọn giới tính.' }, 400]; } g.sex = x; label += ' · ' + (x === 'male' ? 'đực' : 'cái'); }
    body = { steam_id: sid, grants: [g] };
  }
  const fee = own ? 0 : it.price, oid = sid + ':' + it.id + ':' + Date.now() + ':' + Math.random().toString(36).slice(2, 8);
  const why = 'Overlay Vietnam Ultra · Cửa hàng · ' + label;
  if (fee > 0) {
    const take = await api(env, 'POST', '/actions/economy.points_take', { steam_id: sid, amount: fee, reason: why }, 'shopt:' + oid);
    if (take.status >= 300) { last.delete('shop:' + sid); return [{ ok: false, code: 'pay_failed', message: /insufficient|not_enough|balance/i.test(JSON.stringify(take.data || '')) ? 'Không đủ ULTRA (cần ' + fee + ').' : 'Không trừ được ' + fee + ' ULTRA: ' + errMsg(take) }, 402]; }
  }
  const refund = async (m) => { if (fee > 0) await api(env, 'POST', '/actions/economy.points_give', { steam_id: sid, amount: fee, reason: 'Overlay Vietnam Ultra · hoàn tiền Cửa hàng · ' + label + ' (' + m + ')' }, 'shopr:' + oid); };
  let res;
  if (it.a === 'dino.body_drop') { // 8/12: lệnh thả xác báo "not available in standalone mode" → giao xác qua /deliveries; vẫn lỗi thì thả gói thịt tiếp tế
    const r1 = await api(env, 'POST', '/deliveries', { steam_id: sid, grants: [{ kind: 'item', item: 'body_drop' }], note: 'Cửa hàng app · ' + label }, 'shopd:' + oid);
    res = r1.status >= 300 ? 'fail:' + errMsg(r1) : await deliveryResult(env, r1);
    if (res.startsWith('fail')) {
      const r2 = await api(env, 'POST', '/actions/dino.food_pack', { steam_id: sid, mode: 'spawn', reason: why }, 'shopf:' + oid);
      res = r2.status >= 300 ? 'fail:' + errMsg(r2) : await actionResult(env, r2.data && (r2.data.id || (r2.data.data && r2.data.data.id)));
      if (!res.startsWith('fail')) label = 'Gói thịt (thay xác)';
    }
  } else if (it.a) {
    body.reason = why;
    const r = await api(env, 'POST', '/actions/' + it.a, body, 'shopa:' + oid);
    if (r.status >= 300) { await refund('lệnh bị từ chối'); last.delete('shop:' + sid); await shopLog(env, { s: sid, i: it.id, n: label, f: fee, r: 'fail ' + errMsg(r) }); return [{ ok: false, refunded: fee > 0, message: errMsg(r) + (fee ? ' (đã hoàn ' + fee + ' ULTRA)' : '') }, 502]; }
    res = await actionResult(env, r.data && (r.data.id || (r.data.data && r.data.data.id)));
  } else {
    body.note = 'Cửa hàng app · ' + label;
    const r = await api(env, 'POST', '/deliveries', body, 'shopd:' + oid);
    if (r.status >= 300) { await refund('giao hàng bị từ chối'); last.delete('shop:' + sid); await shopLog(env, { s: sid, i: it.id, n: label, f: fee, r: 'fail ' + errMsg(r) }); return [{ ok: false, refunded: fee > 0, message: errMsg(r) + (fee ? ' (đã hoàn ' + fee + ' ULTRA)' : '') }, 502]; }
    res = await deliveryResult(env, r);
  }
  if (res.startsWith('fail')) { await refund('game từ chối'); await shopLog(env, { s: sid, i: it.id, n: label, f: fee, r: res }); return [{ ok: false, refunded: fee > 0, message: res.slice(5) + (fee ? ' (đã hoàn ' + fee + ' ULTRA)' : '') }, 502]; }
  if (!own) { await useAdd(env, 'shop', sid); if (shopGapOn(it)) await kvMark(env, 'shop:' + shopGapKey(it) + ':' + sid, SHOP_GAP); }
  await shopLog(env, { s: sid, i: it.id, n: label, f: fee, r: res });
  return [{ ok: true, fee, state: res, item: it.id, name: label, cd: !own && shopGapOn(it) ? SHOP_GAP / 1000 : 0, bal: await gBal(env, sid), message: res === 'waiting' ? 'Đã mua ' + label + ' — hàng sẽ giao khi bạn vào game với khủng long đang sống.' : 'Đã mua ' + label + '.' }, 200];
}

/* ================= LỚP BẢO MẬT ================= */
const ALLOW_ORIGINS = ['https://vietnamultra.com', 'https://www.vietnamultra.com'];
const PAID_DAY_MAX = 40;
const waitTxt = (s) => s >= 60 ? Math.ceil(s / 60) + ' phút' : s + ' giây';
const PRIME_DAY = 100;        // 8/12: set Prime (gói Tự động nuôi) — 100 lần / ngày, hạn riêng (không tính vào 40 lần chung)
const DIET_DAY = 0;           // 6/12: làm đầy dinh dưỡng — 60 lần / ngày · 14/12 (chủ server): bỏ giới hạn (không còn dùng)
const DIET_GAP = 60e3;        // 14/12: làm đầy dinh dưỡng giờ do plugin trên VPS làm → gói Tự động nuôi cách nhau 1 phút (chủ server: vùng x8 tụt nhanh; trước 10 phút qua IslePilot)
const MEM_GAP = 600e3;        // 6/12: gói Tự động nuôi miễn phí — mỗi lệnh (cùng loại) cách nhau 10 phút        // mỗi Steam ID tối đa 40 lệnh trả phí / ngày (chống bị phá ví khi lộ mã)
const IP_PER_MIN = 300; // 10/12: 90 → 300 (pop-up sát thương 1 giây + bản đồ 2 giây; nhiều người chung 1 mạng)          // mỗi IP tối đa 90 yêu cầu / phút
const ipHits = new Map();
function ipLimited(ip) {
  const m = Math.floor(Date.now() / 60e3), k = ip + ':' + m, n = (ipHits.get(k) || 0) + 1;
  ipHits.set(k, n);
  if (ipHits.size > 20000) ipHits.clear();
  return n > IP_PER_MIN;
}
const listOf = (v) => String(v || '').split(/[\s,;]+/).filter(Boolean);
let secCache = null, secAt = 0;
// Trạng thái bảo mật: { paused, ban: [sid], rev: ['sid:i'] } — lưu ở KV (nếu có) + biến môi trường BANNED / REVOKED / PAUSED
async function getSec(env) {
  if (secCache && Date.now() - secAt < 30e3) return secCache;
  let k = {};
  if (env.KV) { try { k = (await env.KV.get('sec', 'json')) || {}; } catch (e) {} }
  const lim = Object.assign({ grow: 2, sex: 2, tp: 5 }, k.lim || {});
  secCache = { owners: k.owners || [], free: k.free !== false, lim, paused: !!k.paused || env.PAUSED === '1', ban: [...new Set([...(k.ban || []), ...listOf(env.BANNED)])], rev: [...new Set([...(k.rev || []), ...listOf(env.REVOKED)])], kv: !!env.KV, kban: k.ban || [], krev: k.rev || [], kpaused: !!k.paused };
  secAt = Date.now();
  return secCache;
}
async function putSec(env, k) {
  await env.KV.put('sec', JSON.stringify({ paused: !!k.paused, ban: k.ban || [], rev: k.rev || [], free: k.free !== false, lim: k.lim || {}, owners: k.owners || [] }));
  secCache = null;
}
const dayKey = () => new Date(Date.now() + 7 * 3600e3).toISOString().slice(0, 10); // ngày theo giờ Việt Nam
async function paidCount(env, sid) {
  if (!env.KV) { const k = 'pd:' + sid + ':' + dayKey(); return last.get(k) || 0; }
  return Number(await env.KV.get('d:' + sid + ':' + dayKey())) || 0;
}
async function paidAdd(env, sid, entry) {
  const k = 'pd:' + sid + ':' + dayKey(); last.set(k, (last.get(k) || 0) + 1);
  if (!env.KV) return;
  try {
    const dk = 'd:' + sid + ':' + dayKey(), n = (Number(await env.KV.get(dk)) || 0) + 1;
    await env.KV.put(dk, String(n), { expirationTtl: 2 * 86400 });
    const log = (await env.KV.get('log', 'json')) || [];
    log.unshift(Object.assign({ t: Math.floor(Date.now() / 1000), s: sid }, entry));
    await env.KV.put('log', JSON.stringify(log.slice(0, 150)));
  } catch (e) {}
}
// Lượt dùng miễn phí mỗi người / ngày cho từng tính năng
async function usedToday(env, key, sid) {
  const k = 'u:' + key + ':' + sid + ':' + dayKey();
  if (!env.KV) return last.get(k) || 0;
  return Number(await env.KV.get(k)) || 0;
}
async function useAdd(env, key, sid) {
  const k = 'u:' + key + ':' + sid + ':' + dayKey(); last.set(k, (last.get(k) || 0) + 1);
  if (env.KV) { try { await env.KV.put(k, String((Number(await env.KV.get(k)) || 0) + 1), { expirationTtl: 2 * 86400 }); } catch (e) {} }
}
// Thời gian chờ bền (qua mọi máy chủ Cloudflare) cho lệnh trả phí
async function kvWait(env, key, ms) {
  if (!env.KV) return 0;
  const v = Number(await env.KV.get('cd:' + key)) || 0, left = v + ms - Date.now();
  return left > 0 ? Math.ceil(left / 1000) : 0;
}
async function kvMark(env, key, ms) { if (env.KV) { try { await env.KV.put('cd:' + key, String(Date.now()), { expirationTtl: Math.max(60, Math.ceil(ms / 1000)) }); } catch (e) {} } }
// Lệnh của chủ server: chữ ký bằng KHOÁ CHỦ trên "VNUTADM1|t|n|cmd|json(a)", hạn 5 phút, mỗi n chỉ dùng 1 lần
const usedN = new Map();
async function verifyAdmin(env, b) {
  const t = Number(b.t), n = String(b.n || '');
  if (!isFinite(t) || Math.abs(Date.now() / 1000 - t) > 300 || !/^[A-Za-z0-9_-]{8,64}$/.test(n)) return 'Lệnh quá hạn hoặc sai định dạng.';
  if (usedN.has(n)) return 'Lệnh đã được dùng.';
  if (env.KV && (await env.KV.get('n:' + n))) return 'Lệnh đã được dùng.';
  const msg = new TextEncoder().encode('VNUTADM1|' + t + '|' + n + '|' + String(b.cmd || '') + '|' + JSON.stringify(b.a || {}));
  let ok = false;
  try { ok = await crypto.subtle.verify(ECDSA, await pub(), unb64u(String(b.sig || '')), msg); } catch (e) {}
  if (!ok) return 'Chữ ký không hợp lệ (không phải khoá chủ).';
  usedN.set(n, 1); if (usedN.size > 5000) usedN.clear();
  if (env.KV && String(b.cmd || '') !== 'srv' && !(String(b.cmd || '') === 'rcon' && /^(playerlist|playerdata|details|queue|playables)$/.test(String((b.a || {}).op || ''))) && !(String(b.cmd || '') === 'panel' && /^(console|backups|ls|read|schedules|backup_dl|startup|activity)$/.test(String((b.a || {}).op || ''))) && !(String(b.cmd || '') === 'eco' && String((b.a || {}).op || '') === 'wallet') && !(String(b.cmd || '') === 'beacon' && String((b.a || {}).op || '') === 'list') && !(String(b.cmd || '') === 'ultraq' && String((b.a || {}).op || 'list') === 'list') && !(String(b.cmd || '') === 'questrv' && String((b.a || {}).op || 'list') === 'list') && String(b.cmd || '') !== 'payhist' && !(String(b.cmd || '') === 'payexp' && String((b.a || {}).op || 'list') === 'list') && !(String(b.cmd || '') === 'sq' && String((b.a || {}).m || 'GET').toUpperCase() === 'GET')) { try { await env.KV.put('n:' + n, '1', { expirationTtl: 900 }); } catch (e) {} } // srv: chỉ đọc, gọi thường xuyên → không ghi KV
  return '';
}
// 12/12: CODE THƯỞNG — chủ tạo code trong bảng máy chủ (F4), người chơi nhập ở tab NHIỆM VỤ → cộng ULTRA vào ví IslePilot.
// rc:<CODE> = { pts, max (0 = không giới hạn), used, exp (ms, 0 = không hết hạn), at, note } · rcu:<CODE>:<sid> = đã dùng · mỗi tài khoản dùng mỗi code 1 lần.
const RC_RE = /^[A-Z0-9_-]{3,24}$/;
const rcNorm = (x) => String(x || '').trim().toUpperCase().replace(/\s+/g, '');
async function rcRedeem(env, pl, b) {
  if (!env.KV || !env.ISLEPILOT_API_KEY) return [{ ok: false, message: 'Code thưởng đang tạm đóng.' }, 503];
  if (b && (b.op === 'pend' || b.op === 'mut')) return rcdOp(env, String(pl.s), b); // 13/12: khủng long từ code chờ cộng đột biến
  const sid = String(pl.s), code = rcNorm(b && b.rc);
  const w = throttle('rcode:' + sid, 3000); if (w) return [{ ok: false, message: 'Chờ ' + w + ' giây rồi nhập lại.' }, 429];
  if (!RC_RE.test(code)) return [{ ok: false, message: 'Code không đúng — kiểm tra lại chữ và số.' }, 400];
  const C = await env.KV.get('rc:' + code, 'json');
  if (!C || C.off || (C.exp && Date.now() > C.exp)) return [{ ok: false, message: 'Code không đúng hoặc đã hết hạn.' }, 404];
  if (C.max > 0 && (C.used || 0) >= C.max) return [{ ok: false, message: 'Code này đã hết lượt nhập.' }, 409];
  const uk = 'rcu:' + code + ':' + sid;
  // 19/12 22:34 (chủ server): code khủng long có thêm "mỗi người nhận tối đa per lần" (per, mặc định 1). rcu = số lần đã nhận (bản cũ ghi giờ → tính là 1 lần)
  const uv = await env.KV.get(uk), un = !uv ? 0 : Number(uv) > 1e9 ? 1 : Math.max(1, Number(uv) || 1), per = C.t === 'dino' ? Math.max(1, Math.round(Number(C.per) || 1)) : 1;
  if (un >= per) return [{ ok: false, message: per > 1 ? 'Bạn đã nhận code này đủ ' + per + ' lần rồi.' : 'Bạn đã nhập code này rồi.' }, 409];
  if (C.t === 'dino') return await rcDino(env, sid, b, code, C, uk, un); // 13/12: code nhận khủng long
  await env.KV.put(uk, String(Date.now()), { expirationTtl: 400 * 86400 }); // ghi trước để bấm 2 lần không nhận 2 lần
  const r = await ipApi(env, 'POST', '/players/' + sid + '/currency', { amount: Number(C.pts), reason: 'Overlay Vietnam Ultra · code thưởng ' + code }, 'vnrc:' + code + ':' + sid);
  const ok = r.status >= 200 && r.status < 300 && !(r.data && (r.data.ok === false || r.data.error));
  if (!ok) { try { await env.KV.delete(uk); } catch (e) {} return [{ ok: false, message: 'Máy chủ chưa cộng được ULTRA — thử lại sau ít phút.' }, 502]; }
  C.used = (C.used || 0) + 1; C.last = Date.now();
  try { await env.KV.put('rc:' + code, JSON.stringify(C)); } catch (e) {}
  try { const Lg = (await env.KV.get('rclog', 'json')) || []; Lg.push({ at: Date.now(), c: code, s: sid, n: nmStr(b && b.name).slice(0, 24), p: C.pts }); await env.KV.put('rclog', JSON.stringify(Lg.slice(-300)), { expirationTtl: 90 * 86400 }); } catch (e) {}
  return [{ ok: true, pts: Number(C.pts), message: 'Đã cộng ' + Number(C.pts) + ' ULTRA vào ví của bạn.' }, 200];
}
// ===== 13/12 (chủ server): CODE NHẬN KHỦNG LONG 4–16 ĐỘT BIẾN =====
// Chủ tạo code loại KHỦNG LONG + số đột biến N (4–16). Người chơi nhập code → chọn loài (bản % cao nhất trong Shop dino) + chọn N đột biến
// (4 ô chính → 4 ô cha mẹ → 8 ô tổ tiên) → khủng long vào Kho. Lấy ra chơi → bấm CỘNG ĐỘT BIẾN → Trạm ghi đủ 4 nhóm ô bằng lệnh IslePilot "mutations".
const RCD_GRP = [['active', 4], ['parent', 4], ['elderA', 4], ['elderB', 4]];
function rcdSlots(m, nm) { // N tên theo thứ tự ô → { active, parent, elderA, elderB } (ô trống = "None"); sai thì null
  if (!Array.isArray(m)) return null;
  const L = m.slice(0, 16).map((x) => String(x || '').trim());
  if (L.filter(Boolean).length !== nm || L.slice(nm).some(Boolean) || L.slice(0, nm).some((x) => !x)) return null;
  const out = {}; let i = 0;
  for (const [k, n] of RCD_GRP) {
    const g = L.slice(i, i + n); i += n;
    const seen = new Set();
    for (const x of g) { if (!x) continue; if (!SHOP_MUTS.includes(x) || seen.has(x)) return null; seen.add(x); }
    while (g.length < n) g.push('');
    out[k] = g.map((x) => x || 'None');
  }
  return out;
}
const rcdView = (P) => P.map((x) => ({ sp: x.sp, name: x.name, n: x.n, code: x.code, at: x.at }));
async function rcDino(env, sid, b, code, C, uk, un) {
  un = un || 0;
  const nm = Math.max(4, Math.min(16, Math.round(Number(C.nm) || 4)));
  const sh0 = await ipShopDinos(env), list = giftPick(sh0.list, true);
  if (!list.length) return [{ ok: false, message: 'Shop khủng long đang bận — thử lại sau ít phút.' }, 503];
  if (!b.sp) return [{ ok: true, need: 'dino', code, nm, list: list.map((x) => ({ id: x.id, sp: x.sp, name: x.name, growth: x.growth })), muts: SHOP_MUTS, message: 'Chọn loài và ' + nm + ' đột biến cho khủng long của bạn.' }, 200];
  const it = list.find((x) => x.id === String(b.sp)); if (!it) return [{ ok: false, message: 'Loài này không còn trong Shop — chọn loài khác.' }, 404];
  const S = rcdSlots(b.m, nm); if (!S) return [{ ok: false, message: 'Chọn đủ ' + nm + ' đột biến (trong mỗi nhóm ô không chọn trùng).' }, 400];
  await env.KV.put(uk, String(un + 1), { expirationTtl: 400 * 86400 }); // giữ lượt trước — bấm 2 lần không nhận 2 con
  const oid = 'vnrcd:' + code + ':' + sid + (un ? ':' + (un + 1) : ''), undo = async () => { try { if (un) await env.KV.put(uk, String(un), { expirationTtl: 400 * 86400 }); else await env.KV.delete(uk); } catch (e) {} };
  let paid = false;
  if (it.price > 0) {
    const c = await ipApi(env, 'POST', '/players/' + sid + '/currency', { amount: it.price, reason: 'Overlay Vietnam Ultra · code khủng long ' + code }, oid + ':c');
    if (c.status >= 300 || c.status === 0 || (c.data && (c.data.ok === false || c.data.error))) { await undo(); return [{ ok: false, message: 'Chưa nhận được — ' + ipErr(c) }, 502]; }
    paid = true;
  }
  const r = await ipApi(env, 'POST', '/shop/dinos/' + encodeURIComponent(it.ipid) + '/buy', { steamId: sid }, oid + ':b');
  await garDrop(sid);
  if (r.status >= 300 || r.status === 0 || (r.data && (r.data.ok === false || r.data.error))) {
    if (paid) { try { await ipApi(env, 'POST', '/players/' + sid + '/currency', { amount: -it.price, reason: 'Overlay Vietnam Ultra · thu lại code khủng long chưa giao' }, oid + ':r'); } catch (e) {} }
    await undo(); const e = ipErr(r);
    return [{ ok: false, message: /garage is full/i.test(e) ? 'Kho khủng long đã đầy — lấy bớt 1 con ra khỏi Kho rồi nhập lại code.' : 'Chưa giao được khủng long — ' + e }, 502];
  }
  C.used = (C.used || 0) + 1; C.last = Date.now(); try { await env.KV.put('rc:' + code, JSON.stringify(C)); } catch (e) {}
  const pk = 'rcdp:' + sid; let P = []; try { P = (await env.KV.get(pk, 'json')) || []; } catch (e) {}
  P.push({ sp: it.sp, name: it.name, m: S, n: nm, code, at: Date.now(), pr: C.pr === 0 ? 0 : 1 }); if (P.length > 20) P = P.slice(-20); // 15/12: pr = cấp Prime khi lấy ra
  await env.KV.put(pk, JSON.stringify(P), { expirationTtl: 90 * 86400 });
  try { const Lg = (await env.KV.get('rclog', 'json')) || []; Lg.push({ at: Date.now(), c: code, s: sid, n: nmStr(b && b.name).slice(0, 24), p: 0, d: it.sp + ' · ' + nm + ' đột biến' }); await env.KV.put('rclog', JSON.stringify(Lg.slice(-300)), { expirationTtl: 90 * 86400 }); } catch (e) {}
  return [{ ok: true, dino: true, sp: it.sp, nm, pend: rcdView(P), message: 'Đã nhận ' + it.name + ' vào Kho khủng long. Lấy con này ra chơi rồi bấm CỘNG ĐỘT BIẾN ở ô NHẬP CODE để cộng đủ ' + nm + ' đột biến.' }, 200];
}
async function rcdOp(env, sid, b) {
  const pk = 'rcdp:' + sid; let P = []; try { P = (await env.KV.get(pk, 'json')) || []; } catch (e) {}
  if (b.op === 'pend') return [{ ok: true, pend: rcdView(P) }, 200];
  const w = throttle('rcdm:' + sid, 8000); if (w) return [{ ok: false, message: 'Chờ ' + w + ' giây rồi bấm lại.' }, 429];
  const k = gskSp(b.sp), i = P.findIndex((x) => { const a = gskSp(x.sp); return a && k && (a === k || a.includes(k) || k.includes(a)); });
  if (i < 0) return [{ ok: false, code: 'none', pend: rcdView(P), message: 'Con đang chơi không phải khủng long nhận từ code (hoặc đã cộng rồi).' }, 200];
  const x = P[i];
  const r = await ipApi(env, 'POST', '/commands', { action: 'mutations', steamId: sid, active: x.m.active, parent: x.m.parent, elderA: x.m.elderA, elderB: x.m.elderB });
  if (r.status >= 300 || r.status === 0 || (r.data && (r.data.ok === false || r.data.error))) return [{ ok: false, pend: rcdView(P), message: 'Chưa cộng được — ' + ipErr(r) }, 502];
  let pm = '';
  if (x.pr !== 0 && !x.primed) { try { const pr = await ipApi(env, 'POST', '/commands', { action: 'setprime', steamId: sid, eligible: true }); if (pr.status >= 200 && pr.status < 300 && !(pr.data && (pr.data.error || pr.data.ok === false))) pm = ' · đã cấp Prime'; } catch (e) {} } // 15/12: code có Prime
  P.splice(i, 1); await env.KV.put(pk, JSON.stringify(P), { expirationTtl: 90 * 86400 });
  return [{ ok: true, pend: rcdView(P), message: 'Đã cộng ' + x.n + ' đột biến cho ' + x.sp + pm + '.' }, 200];
}
async function rcAdmin(env, cmd, a) {
  if (!env.KV) return [{ ok: false, message: 'Trạm chưa có KV.' }, 503];
  if (cmd === 'rcode_list') {
    const out = []; let cur;
    for (let n = 0; n < 5; n++) { const l = await env.KV.list({ prefix: 'rc:', cursor: cur }); for (const k of l.keys) { const c = await env.KV.get(k.name, 'json'); if (c) out.push(Object.assign({ code: k.name.slice(3) }, c)); } if (l.list_complete) break; cur = l.cursor; }
    out.sort((x, y) => (y.at || 0) - (x.at || 0));
    return [{ ok: true, codes: out.slice(0, 200), log: ((await env.KV.get('rclog', 'json')) || []).slice(-40).reverse() }, 200];
  }
  const code = rcNorm(a.code); if (!RC_RE.test(code)) return [{ ok: false, message: 'Code 3–24 ký tự, chỉ chữ không dấu, số, - và _.' }, 400];
  if (cmd === 'rcode_del') { await env.KV.delete('rc:' + code); return [{ ok: true }, 200]; }
  if (cmd === 'rcode_add') {
    const pts = Math.round(Number(a.pts)), max = Math.max(0, Math.round(Number(a.max) || 0)), days = Math.max(0, Number(a.days) || 0);
    const dino = String(a.t || '') === 'dino', nm = Math.round(Number(a.nm)); // 13/12: code nhận khủng long 4–16 đột biến
    if (dino) { if (!(nm >= 4 && nm <= 16)) return [{ ok: false, message: 'Số đột biến phải từ 4 đến 16.' }, 400]; }
    else if (!(pts >= 1 && pts <= 100000)) return [{ ok: false, message: 'Số ULTRA phải từ 1 đến 100.000.' }, 400];
    const per = dino ? Math.max(1, Math.min(100, Math.round(Number(a.per) || 1))) : 1;
    if (max > 100000 || days > 3650) return [{ ok: false, message: 'Số lượt hoặc số ngày quá lớn.' }, 400];
    if (await env.KV.get('rc:' + code)) return [{ ok: false, message: 'Code này đã có — chọn tên khác hoặc xoá code cũ.' }, 409];
    const C = Object.assign(dino ? { t: 'dino', nm, per, pr: a.pr === false || a.pr === 0 || a.pr === '0' ? 0 : 1 } : { pts }, { max, used: 0, exp: days ? Date.now() + days * 86400e3 : 0, at: Date.now(), note: String(a.note || '').replace(/[\x00-\x1f<>]/g, '').slice(0, 60) });
    await env.KV.put('rc:' + code, JSON.stringify(C));
    return [{ ok: true, code, c: C }, 200];
  }
  return [{ ok: false, message: 'Không có lệnh này.' }, 400];
}
async function admin(env, b) {
  const bad = await verifyAdmin(env, b);
  if (bad) return [{ ok: false, code: 'bad_sig', message: bad }, 403];
  const cmd = String(b.cmd || ''), a = b.a || {}, S = await getSec(env);
  const status = async () => ({ ok: true, kv: !!env.KV, paused: S.paused, free: S.free, lim: S.lim, owners: S.owners, ban: S.ban, rev: S.rev, envBan: listOf(env.BANNED), day_max: PAID_DAY_MAX,
    log: env.KV ? ((await env.KV.get('log', 'json')) || []).slice(0, 60) : [], elog: env.KV ? ((await env.KV.get('elog', 'json')) || []).slice(0, 60) : [] });
  if (cmd === 'isltime') { // giờ thật trong game do app của chủ đọc ở owner hub Synstack
    const line = String(a.line || '').slice(0, 400), f = islParse(line);
    if (!line.startsWith('v1;') || !f) return [{ ok: false, message: 'Dòng giờ không hợp lệ.' }, 400];
    const num = (x, hi) => { const v = Number(x); return isFinite(v) && v > 0 && v < hi ? Math.round(v * 100) / 100 : null; };
    if (!(f.day > 0)) f.day = num(a.day, 1000); if (!(f.nl > 0)) f.nl = num(a.nl, 1000); // Synstack đôi khi thiếu độ dài ngày / đêm → app của chủ gửi số đã biết
    f.rd = num(a.rd, 600); f.rn = num(a.rn, 600); // tốc độ giờ chạy thật (đơn vị / phút) app của chủ đo được
    { const lg = Number(a.lag); f.lag = isFinite(lg) && Math.abs(lg) <= 600e3 ? Math.round(lg) : 0; } // ms giờ Synstack chậm hơn game (chủ chỉnh bù)
    const v = { line, f, at: Date.now(), mode: String(a.mode || '').slice(0, 20), lockMinute: Number.isInteger(a.lockMinute) ? a.lockMinute : null };
    if (env.KV) { try { await env.KV.put('isl', JSON.stringify(v), { expirationTtl: 2 * 86400 }); } catch (e) { return [{ ok: false, message: 'KV: ' + String(e).slice(0, 80) }, 500]; } }
    islMem.at = Date.now(); islMem.v = v;
    return [{ ok: true, f }, 200];
  }
  if (/^rcode_(add|del|list)$/.test(cmd)) return await rcAdmin(env, cmd, a);
  if (cmd === 'giftlog') { let L = null; try { L = await env.KV.get('giftlog', 'json'); } catch (x) {} return [{ ok: true, log: L || [] }, 200]; }
  if (cmd === 'giftreset') { // z42: trả lại lượt nhận quà hôm nay cho mọi người (vd lỗi máy chủ làm mất lượt)
    const pre = 'gift:' + gDay() + ':'; let n = 0, cur; do { const l = await env.KV.list({ prefix: pre, cursor: cur }); for (const k of l.keys) { await env.KV.delete(k.name); n++; } cur = l.list_complete ? null : l.cursor; } while (cur);
    return [{ ok: true, n, message: 'Đã trả lại lượt nhận quà hôm nay cho ' + n + ' người.' }, 200];
  }
  if (cmd === 'iprerr') { // z39: lỗi lấy kho gần nhất của 1 người chơi (chẩn đoán)
    const sid = String(a.sid || ''); if (!/^7656119\d{10}$/.test(sid)) return [{ ok: false, message: 'Sai Steam ID.' }, 400];
    let e = null, p = null; try { e = await env.KV.get('iprerr:' + sid, 'json'); p = await env.KV.get('gpend:' + sid, 'json'); } catch (x) {}
    return [{ ok: true, err: e, pend: p }, 200];
  }
  if (cmd === 'garlink') { // 19/12: rà người đang có gói slot gara (memlist còn hạn) mà trang Kho chưa liên kết Discord / liên kết khác tài khoản
    const L = await memListGet(env), now = Math.floor(Date.now() / 1000), seen = {}, bad = [], M = memCfg(env); let ok = 0, unk = 0;
    for (const m of L) { if (m.off || !(m.e > now) || seen[m.sid]) continue; const cap = GAR_ROLE_CAP[m.k] || GAR_ROLE_EXTRA[String(m.rid)] || 0; if (!cap) continue; seen[m.sid] = 1;
      const gd = await ipDiscordOf(env, m.sid, true);
      if (gd === null) unk++; else if (gd === '') bad.push({ sid: m.sid, k: m.k, cap, why: 'chưa liên kết' }); else if (m.uid && gd !== String(m.uid)) bad.push({ sid: m.sid, k: m.k, cap, why: 'khác tài khoản Discord' }); else ok++;
      if (ok + unk + bad.length >= 120) break; }
    return [{ ok: true, ok_n: ok, unknown: unk, bad }, 200];
  }
  if (cmd === 'rflog') { const by = {}; for (const x of rfLogMem) by[x.code] = (by[x.code] || 0) + 1; return [{ ok: true, n: rfLogMem.length, by, last: rfLogMem.slice(-60).reverse() }, 200]; } // 19/12: lý do các lần hỏi khôi phục khi chết
  if (cmd === 'giftcfg') { // z36: số khủng long quà / ngày — ngày thường (wd) và thứ Bảy / Chủ nhật (we)
    if (!env.KV) return [{ ok: false, message: 'Trạm chưa có KV.' }, 503];
    if (a.set) { const wd = Math.floor(Number(a.wd)), wk = Math.floor(Number(a.we)); if (!(wd >= 0 && wd <= 100 && wk >= 0 && wk <= 100)) return [{ ok: false, message: 'Số con phải từ 0 tới 100.' }, 400]; await env.KV.put('giftcfg', JSON.stringify(Object.assign(await giftCfg(env), { wd, we: wk }))); }
    return [{ ok: true, cfg: await giftCfg(env) }, 200];
  }
  if (cmd === 'rcon') { // lệnh RCON của chủ server (đã kiểm chữ ký khoá chủ ở trên)
    const R = { announce: 0x10, dm: 0x11, ban: 0x20, kick: 0x30, wl_toggle: 0x81, wl_add: 0x82, wl_remove: 0x83, playerlist: 0x40, playerdata: 0x77, details: 0x12,
      save: 0x50, pause: 0x60, ai_toggle: 0x90, ai_density: 0x92, wipecorpses: 0x13, growth_toggle: 0x21, growth_set: 0x22, globalchat: 0x84, humans: 0x86, queue: 0x93, playables: 0x14,
      ai_classes: 0x91, ai_learn: 0x94, migrations: 0x19, set_playables: 0x15, netcheck: 0x23, custom: 0x70 };
    const op = String(a.op || ''), code = R[op];
    if (code === undefined) return [{ ok: false, message: 'Lệnh không hỗ trợ.' }, 400];
    const arg = String(a.arg == null ? '' : a.arg).replace(/[\x00-\x1f]/g, ' ').slice(0, 400);
    if (/^(dm|kick|wl_add|wl_remove)$/.test(op) && !/^7656119\d{10}/.test(arg)) return [{ ok: false, message: 'Thiếu Steam ID.' }, 400];
    if (op === 'ban' && arg.split(',').length < 4) return [{ ok: false, message: 'Ban cần: Tên,SteamID,Lý do,Số phút.' }, 400];
    if (/^(announce|dm|set_playables|custom)$/.test(op) && !arg.trim()) return [{ ok: false, message: 'Chưa có nội dung.' }, 400];
    if (/^(ai_density|growth_set)$/.test(op) && !isFinite(parseFloat(arg))) return [{ ok: false, message: 'Giá trị phải là số.' }, 400];
    if (op === 'wipecorpses') { const w = throttle('rc:wipe', 10000); if (w) return [{ ok: false, code: 'too_soon', message: 'Vừa xoá xác xong — chờ ' + w + ' giây rồi bấm lại.' }, 429]; } // 13/12: nút XOÁ XÁC NGAY ở tab BẢN ĐỒ
    try { const t = await rconQuery(env, code, arg, true, op === 'wipecorpses'); return [{ ok: true, op, text: t.slice(0, 12000) }, 200]; } // 13/12: lệnh xoá xác chạy cả khi RCON_AUTO_OFF (chủ app tự bấm, 1 lệnh)
    catch (e) { return [{ ok: false, message: 'RCON: ' + String(e && e.message || e).slice(0, 120) }, 502]; }
  }
  if (cmd === 'panel') { // điều khiển máy chủ qua panel (khoá PTERO_KEY toàn quyền) — chỉ chủ server (đã kiểm chữ ký)
    if (!env.PTERO_KEY) return [{ ok: false, message: 'Trạm chưa có khoá panel.' }, 503];
    const op = String(a.op || ''), base = PANEL + '/api/client/servers/' + PSRV;
    const H = (ct) => ({ Authorization: 'Bearer ' + env.PTERO_KEY, Accept: 'application/json', ...(ct ? { 'Content-Type': ct } : {}) });
    const J = async (r) => { try { return await r.json(); } catch (e) { return {}; } };
    const fp = (v) => { const x = String(v || '').replace(/\\/g, '/'); return /(^|\/)\.\.(\/|$)/.test(x) || x.length > 300 ? '' : (x.startsWith('/') ? x : '/' + x); };
    const err = async (r) => { const d = await J(r); const e = d.errors && d.errors[0]; return [{ ok: false, message: 'Panel ' + r.status + (e ? ': ' + (e.detail || e.code) : '') }, 502]; };
    try {
      if (op === 'power') {
        const sig = String(a.sig || ''); if (!/^(start|stop|restart|kill)$/.test(sig)) return [{ ok: false, message: 'Lệnh nguồn sai.' }, 400];
        const r = await fetch(base + '/power', { method: 'POST', headers: H('application/json'), body: JSON.stringify({ signal: sig }) });
        return r.ok ? [{ ok: true, op, sig }, 200] : await err(r);
      }
      if (op === 'console') {
        await kfFresh(env);
        return [{ ok: true, op, lines: (kfMem.tail || []).slice(-300), at: kfMem.at, err: kfMem.err || undefined }, 200];
      }
      if (op === 'backups') {
        const r = await fetch(base + '/backups?per_page=50', { headers: H() }); if (!r.ok) return await err(r);
        const d = await J(r), m = (d.meta && d.meta.backup_count) != null ? d.meta.backup_count : null;
        return [{ ok: true, op, limit: m, list: (d.data || []).map((x) => { const t = x.attributes || {}; return { uuid: t.uuid, name: t.name, bytes: t.bytes, ok: t.is_successful, done: t.completed_at, at: t.created_at, locked: t.is_locked }; }) }, 200];
      }
      if (op === 'backup_new') {
        const r = await fetch(base + '/backups', { method: 'POST', headers: H('application/json'), body: JSON.stringify({ name: String(a.name || ('VNUT ' + new Date().toISOString().slice(0, 16).replace('T', ' '))).slice(0, 100) }) });
        return r.ok ? [{ ok: true, op }, 200] : await err(r);
      }
      if (op === 'backup_dl') {
        const u = String(a.uuid || ''); if (!/^[0-9a-f-]{36}$/i.test(u)) return [{ ok: false, message: 'Mã sao lưu sai.' }, 400];
        const r = await fetch(base + '/backups/' + u + '/download', { headers: H() }); if (!r.ok) return await err(r);
        const d = await J(r); return [{ ok: true, op, url: d.attributes && d.attributes.url }, 200];
      }
      if (op === 'ls') {
        const dir = fp(a.path || '/'); if (!dir) return [{ ok: false, message: 'Đường dẫn sai.' }, 400];
        const r = await fetch(base + '/files/list?directory=' + encodeURIComponent(dir), { headers: H() }); if (!r.ok) return await err(r);
        const d = await J(r);
        return [{ ok: true, op, path: dir, list: (d.data || []).map((x) => { const t = x.attributes || {}; return { name: t.name, file: !!t.is_file, size: t.size, at: t.modified_at }; }) }, 200];
      }
      if (op === 'read') {
        const f = fp(a.path); if (!f) return [{ ok: false, message: 'Đường dẫn sai.' }, 400];
        const r = await fetch(base + '/files/contents?file=' + encodeURIComponent(f), { headers: H() }); if (!r.ok) return await err(r);
        const t = await r.text(); if (t.length > 400000) return [{ ok: false, message: 'Tệp quá lớn để mở trong app (' + Math.round(t.length / 1024) + ' KB).' }, 413];
        return [{ ok: true, op, path: f, text: t }, 200];
      }
      if (op === 'write') {
        const f = fp(a.path); if (!f || !/\.(ini|txt|json|cfg|conf|log)$/i.test(f)) return [{ ok: false, message: 'Chỉ sửa được tệp .ini / .txt / .json / .cfg.' }, 400];
        const t = String(a.text == null ? '' : a.text); if (t.length > 400000) return [{ ok: false, message: 'Nội dung quá lớn.' }, 413];
        const r = await fetch(base + '/files/write?file=' + encodeURIComponent(f), { method: 'POST', headers: H('text/plain'), body: t });
        return r.ok ? [{ ok: true, op, path: f, bytes: t.length }, 200] : await err(r);
      }
      if (op === 'schedules') {
        const r = await fetch(base + '/schedules', { headers: H() }); if (!r.ok) return await err(r);
        const d = await J(r);
        return [{ ok: true, op, list: (d.data || []).map((x) => { const t = x.attributes || {}, c = t.cron || {}; return { id: t.id, name: t.name, on: t.is_active, next: t.next_run_at, last: t.last_run_at, cron: [c.minute, c.hour, c.day_of_month, c.month, c.day_of_week].join(' '), tasks: ((t.relationships && t.relationships.tasks && t.relationships.tasks.data) || []).map((k) => { const q = k.attributes || {}; return q.action + (q.payload ? ': ' + String(q.payload).slice(0, 80) : ''); }) }; }) }, 200];
      }
      if (op === 'startup') {
        const r = await fetch(base + '/startup', { headers: H() }); if (!r.ok) return await err(r);
        const d = await J(r);
        return [{ ok: true, op, cmdline: d.meta && d.meta.startup_command, list: (d.data || []).map((x) => { const t = x.attributes || {}; return { name: t.name, key: t.env_variable, val: t.server_value, def: t.default_value, edit: !!t.is_editable, rules: t.rules, desc: t.description }; }) }, 200];
      }
      if (op === 'startup_set') {
        const key = String(a.key || ''); if (!/^[A-Z0-9_]{1,64}$/.test(key)) return [{ ok: false, message: 'Tên biến sai.' }, 400];
        const r = await fetch(base + '/startup/variable', { method: 'PUT', headers: H('application/json'), body: JSON.stringify({ key, value: String(a.value == null ? '' : a.value).slice(0, 1000) }) });
        return r.ok ? [{ ok: true, op, key }, 200] : await err(r);
      }
      if (op === 'activity') {
        const r = await fetch(base + '/activity?per_page=50&sort=-timestamp', { headers: H() }); if (!r.ok) return await err(r);
        const d = await J(r);
        return [{ ok: true, op, list: (d.data || []).map((x) => { const t = x.attributes || {}, u = t.relationships && t.relationships.actor && t.relationships.actor.attributes; return { ev: t.event, at: t.timestamp, ip: t.ip, by: u ? (u.username || u.email) : '', p: t.properties }; }) }, 200];
      }
      if (op === 'sched_new') {
        const c = String(a.cron || '').trim().split(/\s+/); if (c.length !== 5 || !c.every((x) => /^[\d*\/,-]{1,20}$/.test(x))) return [{ ok: false, message: 'Cron phải có 5 phần (phút giờ ngày tháng thứ).' }, 400];
        const act = String(a.act || ''); if (!/^(power|backup|command)$/.test(act)) return [{ ok: false, message: 'Hành động sai.' }, 400];
        const pay = act === 'power' ? (/^(start|stop|restart|kill)$/.test(String(a.payload)) ? String(a.payload) : 'restart') : String(a.payload || '').slice(0, 300);
        const r = await fetch(base + '/schedules', { method: 'POST', headers: H('application/json'), body: JSON.stringify({ name: String(a.name || 'VNUT').slice(0, 100), minute: c[0], hour: c[1], day_of_month: c[2], month: c[3], day_of_week: c[4], is_active: true, only_when_online: false }) });
        if (!r.ok) return await err(r);
        const id = ((await J(r)).attributes || {}).id;
        const t = await fetch(base + '/schedules/' + id + '/tasks', { method: 'POST', headers: H('application/json'), body: JSON.stringify({ action: act, payload: pay, time_offset: 0, continue_on_failure: false }) });
        return t.ok ? [{ ok: true, op, id }, 200] : await err(t);
      }
      if (op === 'sched_del') {
        const id = parseInt(a.id, 10); if (!(id > 0)) return [{ ok: false, message: 'Mã lịch sai.' }, 400];
        const r = await fetch(base + '/schedules/' + id, { method: 'DELETE', headers: H() });
        return r.ok || r.status === 204 ? [{ ok: true, op, id }, 200] : await err(r);
      }
      if (op === 'backup_restore' || op === 'backup_del' || op === 'backup_lock') {
        const u = String(a.uuid || ''); if (!/^[0-9a-f-]{36}$/i.test(u)) return [{ ok: false, message: 'Mã sao lưu sai.' }, 400];
        const r = op === 'backup_del' ? await fetch(base + '/backups/' + u, { method: 'DELETE', headers: H() })
          : op === 'backup_lock' ? await fetch(base + '/backups/' + u + '/lock', { method: 'POST', headers: H() })
          : await fetch(base + '/backups/' + u + '/restore', { method: 'POST', headers: H('application/json'), body: JSON.stringify({ truncate: !!a.truncate }) });
        return r.ok || r.status === 204 ? [{ ok: true, op }, 200] : await err(r);
      }
      return [{ ok: false, message: 'Lệnh panel không hỗ trợ.' }, 400];
    } catch (e) { return [{ ok: false, message: 'Panel: ' + String(e && e.message || e).slice(0, 120) }, 502]; }
  }
  if (cmd === 'eco') { // điểm Synstack của người chơi (chủ server, đã kiểm chữ ký)
    const op = String(a.op || ''), sid = String(a.sid || '');
    if (!/^7656119\d{10}$/.test(sid)) return [{ ok: false, message: 'Steam ID sai.' }, 400];
    if (op === 'wallet') { const w = await api(env, 'GET', '/economy/wallets/' + sid); return [{ ok: w.status < 300, status: w.status, data: w.data, message: w.status < 300 ? undefined : errMsg(w) }, 200]; }
    if (op === 'give' || op === 'take') {
      const amt = Math.floor(Number(a.amount)); if (!(amt > 0 && amt <= 1000000)) return [{ ok: false, message: 'Số điểm phải từ 1 đến 1.000.000.' }, 400];
      const body = { steam_id: sid, amount: amt, reason: 'VNUT · chủ server · ' + String(a.reason || (op === 'give' ? 'tặng' : 'trừ')).slice(0, 120) };
      if (a.currency) body.currency = String(a.currency).slice(0, 40);
      const r = await api(env, 'POST', '/actions/economy.points_' + op, body);
      return [{ ok: r.status < 300, status: r.status, data: r.data, message: r.status < 300 ? undefined : errMsg(r) }, 200];
    }
    return [{ ok: false, message: 'Lệnh điểm không hỗ trợ.' }, 400];
  }
  if (cmd === 'sq') { // cổng chung tới API Synstack cho chủ server (đã kiểm chữ ký khoá chủ) — mọi chức năng Synstack trong 1 thẻ
    const m = String(a.m || 'GET').toUpperCase(), path = String(a.path || '');
    if (!/^(GET|POST)$/.test(m) || !/^\/[a-z0-9_.\/-]{1,120}$/i.test(path) || /\.\./.test(path)) return [{ ok: false, message: 'Đường dẫn sai.' }, 400];
    if (!/^\/(actions|deliveries|dino|economy|garage|logs|map|moderation|players|clans|rcon|server|shops|stats|sandbox)(\/|$)/.test(path)) return [{ ok: false, message: 'Đường dẫn không được phép.' }, 400];
    if (m === 'POST' && !/^\/(actions\/|deliveries$|rcon\/|sandbox\/trigger$)/.test(path)) return [{ ok: false, message: 'Không gửi được tới đường dẫn này.' }, 400];
    let q = '';
    if (a.query && typeof a.query === 'object') { const u = new URLSearchParams(); for (const k of Object.keys(a.query)) { const v = a.query[k]; if (v !== '' && v != null && /^[a-z_]{1,30}$/.test(k)) u.set(k, String(v).slice(0, 200)); } q = u.toString() ? '?' + u.toString() : ''; }
    if (!env.SQM_KEY) return [{ ok: false, message: 'Trạm chưa có khoá Synstack.' }, 503];
    try {
      const r = await api(env, m, path + q, m === 'POST' ? (a.body && typeof a.body === 'object' ? a.body : {}) : undefined);
      return [{ ok: r.status < 300, status: r.status, data: r.data, message: r.status < 300 ? undefined : errMsg(r) }, 200];
    } catch (e) { return [{ ok: false, message: 'Synstack: ' + String(e && e.message || e).slice(0, 120) }, 502]; }
  }
  if (cmd === 'dshop') return dsPost(env, a);
  if (cmd === 'ktpair') return ktPairCmd(env, a); // 8/12: ghép / xoá điện thoại xem KẾ TOÁN (/kt)
  if (cmd === 'payord') return payOrdList(env, a); // 6/12: danh sách đơn bấm mua (ai, gói nào, lúc nào, đã trả chưa) cho tab KẾ TOÁN
  if (cmd === 'cfuse') return cfUse(env, a); // 6/12: mức dùng Cloudflare trong kỳ (gói Workers Paid 5 USD) — cảnh báo đỏ khi gần / vượt phần có sẵn
  if (cmd === 'payalt') return payAltCmd(env, a); // 6/12: tài khoản ngân hàng dự phòng (xác nhận tay)
  if (cmd === 'payexp') return payExpCmd(env, a); // 6/12: khoản ĐÃ CHI do chủ tự ghi (tab KẾ TOÁN)
  if (cmd === 'payhist') { if (!env.KV) return [{ ok: false, message: 'Trạm chưa có KV.' }, 503]; return payHistView(env); }
  if (cmd === 'questrv') { // 6/12: chủ duyệt rương lớn của nhiệm vụ (≥ QST_REVIEW ULTRA)
    if (!env.KV) return [{ ok: false, message: 'Trạm chưa có KV.' }, 503];
    const op = String(a.op || 'list'), R = (await env.KV.get('qst_review', 'json')) || [];
    if (op === 'list') { const rows = []; for (const c of R.slice(-50)) { const g = await qgGet(env, c); if (g && g.review) rows.push({ code: c, sid: g.sid, name: g.name, pts: g.pts, src: g.src, at: g.at }); } return [{ ok: true, rows }, 200]; }
    const code = String(a.code || ''), g = await qgGet(env, code); if (!g || !g.review) return [{ ok: false, message: 'Không có quà chờ duyệt này.' }, 404];
    delete g.review; if (op === 'no') g.hold = 'tuchoi';
    await env.KV.put('qg:' + code, JSON.stringify(g), { expirationTtl: 60 * 86400 });
    await env.KV.put('qst_review', JSON.stringify(R.filter((x) => x !== code)));
    if (op === 'ok') await ultraDue(env, code, true);
    await payLog(env, { k: op === 'ok' ? 'quest_review_ok' : 'quest_review_no', code, sid: g.sid, pts: g.pts, src: g.src });
    return [{ ok: true }, 200];
  }
  if (cmd === 'ultraq') { // 6/12: app của chủ (đang đăng nhập web quản trị) cộng ULTRA thay khi khoá API chưa có quyền
    if (!env.KV) return [{ ok: false, message: 'Trạm chưa có KV.' }, 503];
    const op = String(a.op || 'list'), now = Date.now(), dk = 'ultra_day:' + new Date(now + 7 * 3600e3).toISOString().slice(0, 10);
    const day = Number(await env.KV.get(dk)) || 0;
    if (op === 'list') {
      if (now - (Number(await env.KV.get('ultra_mgr_at')) || 0) > 5 * 60e3) await env.KV.put('ultra_mgr_at', String(now)); // ghi ít (giới hạn KV)
      await ultraDueInit(env);
      const auto = await ultraAuto(env);
      const due = (await env.KV.get('ultra_due', 'json')) || [], keep = [], items = [];
      for (const code of due) {
        if (/^Q[a-z0-9]{6,20}$/.test(code)) { // quà nhiệm vụ
          const g = await qgGet(env, code); if (!g || g.given || g.hold || g.review) continue;
          keep.push(code); items.push({ code, sid: g.sid, name: g.name || '', pts: g.pts, k: 'quest', src: g.src, paidAt: g.at }); continue;
        }
        const o = await env.KV.get('ord:' + code, 'json');
        if (!o || o.kind !== 'ultra' || o.st !== 'paid' || o.given || o.hold) continue;
        keep.push(code);
        // 6/12: Trạm đang cộng qua API (hoặc vừa thử trong 3 phút) → app chủ chờ; API ổn thì đơn mới để Trạm cộng trước 90 giây
        if (!o.oc && (now - (o.lt || 0) < 180e3 || (auto && now - (o.paidAt || 0) < 90e3))) continue;
        items.push({ code, sid: o.sid, name: o.name || '', pts: o.pts, k: o.k, paidAt: o.paidAt || 0 });
      }
      if (keep.length !== due.length) await env.KV.put('ultra_due', JSON.stringify(keep));
      items.sort((x, y) => x.paidAt - y.paidAt);
      return [{ ok: true, items: items.slice(0, 20), day, cap: ULTRA_DAY_CAP, auto }, 200];
    }
    const code = String(a.code || '');
    if (/^Q[a-z0-9]{6,20}$/.test(code)) { // quà nhiệm vụ: không tính vào trần Nạp ULTRA (đã có trần riêng của nhiệm vụ)
      const g = await qgGet(env, code); if (!g) return [{ ok: false, message: 'Không có quà này.' }, 404];
      const gs = () => env.KV.put('qg:' + code, JSON.stringify(g), { expirationTtl: 60 * 86400 });
      if (op === 'claim') {
        if (g.given) { await ultraDue(env, code, false); return [{ ok: false, code: 'given', message: 'Quà đã cộng rồi.' }, 409]; }
        if (g.hold || g.review) return [{ ok: false, code: 'hold', message: 'Quà đang chờ duyệt.' }, 409];
        if (g.claim && now - g.claim < 120e3) return [{ ok: false, code: 'busy', message: 'Quà đang được cộng.' }, 409];
        g.claim = now; g.tries = (g.tries || 0) + 1; await gs();
        return [{ ok: true, code, sid: g.sid, pts: g.pts, note: 'VNUT Nhiem vu · ' + String(g.src || '').normalize('NFD').replace(/[\u0300-\u036f]/g, '').replace(/đ/g, 'd').replace(/Đ/g, 'D').slice(0, 60) }, 200];
      }
      if (op === 'done') { g.given = now; g.bal = Number(a.bal) || null; delete g.err; delete g.claim; await gs(); await ultraDue(env, code, false); await payLog(env, { k: 'quest_give', code, sid: g.sid, pts: g.pts, src: g.src }); return [{ ok: true }, 200]; }
      if (op === 'fail') { g.err = String(a.msg || 'lỗi').slice(0, 120); g.claim = 0; if ((g.tries || 0) >= 5) g.hold = 'fail'; await gs(); if (g.hold) await ultraDue(env, code, false); return [{ ok: true, hold: !!g.hold }, 200]; }
      return [{ ok: false, message: 'Lệnh không hỗ trợ.' }, 400];
    }
    if (!/^VNUT\d{8}$/.test(code)) return [{ ok: false, message: 'Mã đơn sai.' }, 400];
    const o = await env.KV.get('ord:' + code, 'json');
    if (!o || o.kind !== 'ultra' || o.st !== 'paid') return [{ ok: false, message: 'Đơn không ở trạng thái đã trả.' }, 409];
    const save = () => env.KV.put('ord:' + code, JSON.stringify(o), { expirationTtl: 30 * 86400 });
    if (op === 'claim') {
      if (o.given) return [{ ok: false, code: 'given', message: 'Đơn đã cộng rồi.' }, 409];
      if ((o.paidAt || 0) < ULTRA_MANUAL_BEFORE) { o.given = now; o.gv = 2; o.by = 'manual'; await save(); await ultraDue(env, code, false); return [{ ok: false, code: 'given', message: 'Đơn cũ đã cộng tay.' }, 409]; }
      if (!ULTRA_DEF.some((p) => p.k === o.k && p.pts === o.pts) || !/^7656119\d{10}$/.test(String(o.sid))) { o.hold = 'bad'; await save(); return [{ ok: false, code: 'hold', message: 'Đơn lạ — đã giữ lại cho chủ xem.' }, 409]; }
      if (o.claim && now - o.claim < 120e3) return [{ ok: false, code: 'busy', message: 'Đơn đang được cộng.' }, 409];
      if (!o.oc && now - (o.lt || 0) < 180e3) return [{ ok: false, code: 'busy', message: 'Trạm đang cộng đơn này qua API.' }, 409];
      if (o.amb && !o.oc) { o.hold = 'amb'; await save(); await ultraDue(env, code, false); await payLog(env, { k: 'ultra_hold_amb', code, sid: o.sid, pts: o.pts }); return [{ ok: false, code: 'hold', message: 'Đơn ' + code + ': API Synstack mất kết nối giữa chừng, chưa chắc đã cộng — mày kiểm tra ví ' + o.sid + ' rồi cộng tay nếu thiếu.' }, 409]; }
      if (!o.claim && day + o.pts > ULTRA_DAY_CAP) return [{ ok: false, code: 'cap', message: 'Đã chạm trần ' + ULTRA_DAY_CAP + ' ULTRA/ngày — chờ chủ duyệt.' }, 429];
      if (!o.claim) await env.KV.put(dk, String(day + o.pts), { expirationTtl: 3 * 86400 }); // tính trần ngay khi nhận (lần thử lại không tính 2 lần)
      o.claim = now; o.oc = 1; o.tries = (o.tries || 0) + 1; await save();
      return [{ ok: true, code, sid: o.sid, pts: o.pts, note: 'VNUT Nap ULTRA · don ' + code }, 200];
    }
    if (op === 'done') {
      o.given = now; o.gv = 2; o.by = 'owner'; o.bal = Number(a.bal) || null; delete o.err; delete o.claim; await save(); await ultraDue(env, code, false);
      await payLog(env, { k: 'ultra_owner_give', code, sid: o.sid, pts: o.pts, dup: !!a.dup });
      return [{ ok: true }, 200];
    }
    if (op === 'fail') {
      o.err = String(a.msg || 'lỗi').slice(0, 120); o.claim = 0; if ((o.tries || 0) >= 5) o.hold = 'fail'; await save(); if (o.hold) await ultraDue(env, code, false);
      await payLog(env, { k: 'ultra_owner_fail', code, sid: o.sid, name: o.name, pts: o.pts, err: o.err, hold: !!o.hold });
      return [{ ok: true, hold: !!o.hold }, 200];
    }
    return [{ ok: false, message: 'Lệnh không hỗ trợ.' }, 400];
  }
  if (cmd === 'beacon') { // cột mốc dịch chuyển: chủ server đứng ở 1 khu vực, tạo mã trên web → lưu để người chơi bấm dùng
    if (!env.KV) return [{ ok: false, message: 'Trạm chưa có KV.' }, 503];
    let L = ((await env.KV.get('beacons', 'json')) || []).filter((x) => x && x.exp > Date.now());
    const name = String(a.name || '').slice(0, 40).trim(), code = String(a.code || '').toUpperCase().replace(/[^A-Z0-9]/g, '').slice(0, 12);
    if (a.op === 'set') {
      if (!name || !code) return [{ ok: false, message: 'Thiếu tên khu vực hoặc mã.' }, 400];
      const ttl = Math.max(30, Math.min(3600, Number(a.ttl) || 300));
      L = L.filter((x) => x.name !== name); L.unshift({ name, code, exp: Date.now() + ttl * 1000, at: Date.now() });
    } else if (a.op === 'del') L = L.filter((x) => x.name !== name);
    else if (a.op === 'clear') L = [];
    if (a.op !== 'list') await env.KV.put('beacons', JSON.stringify(L.slice(0, 20)));
    return [{ ok: true, beacons: L }, 200];
  }
  if (cmd === 'srv') return env.PTERO_KEY ? await srvInfo(env) : [{ ok: false, code: 'no_key', message: 'Trạm chưa có khoá panel.' }, 503];
  if (cmd === 'status') return [await status(), 200];
  if (cmd === 'ptest') { // thử trừ 1 rồi cộng lại 1 (chủ server cho phép) — trả nguyên văn phản hồi Synstack
    const sid = String(a.sid || '');
    if (!/^7656119\d{10}$/.test(sid)) return [{ ok: false, message: 'Steam ID sai.' }, 400];
    const tk = await api(env, 'POST', '/actions/economy.points_take', { steam_id: sid, amount: 1, currency: 'points', reason: 'VNUT Trạm · thử trừ 1 (sẽ cộng lại)' });
    const gv = tk.status < 300 ? await api(env, 'POST', '/actions/economy.points_give', { steam_id: sid, amount: 1, currency: 'points', reason: 'VNUT Trạm · cộng lại 1 sau khi thử' }) : null;
    return [{ ok: true, take: tk, give: gv }, 200];
  }
  if (cmd === 'pos') { // chẩn đoán (chỉ đọc): vị trí theo Synstack của 1 Steam ID
    const sid = String(a.sid || '');
    if (!/^7656119\d{10}$/.test(sid)) return [{ ok: false, message: 'Steam ID sai.' }, 400];
    const p1 = await api(env, 'GET', '/dino/' + sid + '/position'), p2 = await api(env, 'GET', '/map/positions');
    const mine = p2.data && (p2.data.data || p2.data.positions || p2.data);
    return [{ ok: true, pos: p1, map: { status: p2.status, sample: Array.isArray(mine) ? mine.filter((x) => String(x.steam_id || x.sid || '') === sid).concat(mine.slice(0, 2)) : p2.data } }, 200];
  }
  if (cmd === 'act') { // chẩn đoán (chỉ đọc): kết quả cuối cùng của 1 lệnh đã gửi game
    const id = String(a.id || '');
    if (!/^[A-Za-z0-9_-]{4,80}$/.test(id)) return [{ ok: false, message: 'Mã lệnh sai.' }, 400];
    return [{ ok: true, act: await api(env, 'GET', '/actions/' + encodeURIComponent(id)) }, 200];
  }
  if (cmd === 'diag') { // chẩn đoán (chỉ đọc): ví + loại tiền của 1 Steam ID theo API Synstack
    const sid = String(a.sid || '');
    if (!/^7656119\d{10}$/.test(sid)) return [{ ok: false, message: 'Steam ID sai.' }, 400];
    const w = await api(env, 'GET', '/economy/wallets/' + sid), c = await api(env, 'GET', '/economy/currencies');
    return [{ ok: true, wallet: { status: w.status, data: w.data }, currencies: { status: c.status, data: c.data } }, 200];
  }
  if (!env.KV) return [{ ok: false, code: 'no_kv', message: 'Trạm chưa có bộ nhớ KV — chưa lưu được thay đổi.' }, 409];
  const k = { paused: S.kpaused, ban: S.kban.slice(), rev: S.krev.slice(), free: S.free, lim: Object.assign({}, S.lim), owners: S.owners.slice() };
  const sid = String(a.sid || '');
  if (cmd === 'pause') k.paused = !!a.on;
  else if (cmd === 'owner') { // Steam ID của chủ server: không bị giới hạn thời gian chờ / số lượt (để thử tính năng)
    if (!/^7656119\d{10}$/.test(sid)) return [{ ok: false, message: 'Steam ID sai.' }, 400];
    k.owners = k.owners.filter((x) => x !== sid); if (a.on !== false) k.owners.push(sid);
  }
  else if (cmd === 'config') { // chế độ miễn phí + số lượt mỗi người / ngày cho từng tính năng
    if (a.free != null) k.free = !!a.free;
    for (const f of ['grow', 'sex', 'tp']) { const n = Math.floor(Number(a.lim && a.lim[f])); if (isFinite(n) && n >= 0 && n <= 1000) k.lim[f] = n; }
  }
  else if (cmd === 'ban') {
    if (!/^7656119\d{10}$/.test(sid)) return [{ ok: false, message: 'Steam ID sai.' }, 400];
    k.ban = k.ban.filter((x) => x !== sid); if (a.on) k.ban.push(sid);
  } else if (cmd === 'revoke') {
    if (!/^7656119\d{10}$/.test(sid) || !isFinite(Number(a.i))) return [{ ok: false, message: 'Thiếu Steam ID / mã.' }, 400];
    const key = sid + ':' + Number(a.i); k.rev = k.rev.filter((x) => x !== key); if (a.on !== false) k.rev.push(key);
  } else return [{ ok: false, message: 'Lệnh không có.' }, 400];
  await putSec(env, k);
  secCache = null;
  return [Object.assign(await (async () => { const S2 = await getSec(env); return { ok: true, kv: true, paused: S2.paused, ban: S2.ban, rev: S2.rev, free: S2.free, lim: S2.lim }; })()), 200];
}
/* =============================================== */

function cors(origin) {
  return { 'Access-Control-Allow-Origin': ALLOW_ORIGINS.includes(origin) ? origin : ALLOW_ORIGINS[0], 'Access-Control-Allow-Methods': 'GET,POST,OPTIONS', 'Access-Control-Allow-Headers': 'Content-Type', 'Access-Control-Max-Age': '86400', Vary: 'Origin' };
}
function out(obj, status, origin) {
  return new Response(JSON.stringify(obj), { status: status || 200, headers: { 'Content-Type': 'application/json; charset=utf-8', ...cors(origin) } });
}
function throttle(key, ms) {
  const now = Date.now(), t = last.get(key) || 0;
  if (now - t < ms) return Math.ceil((ms - (now - t)) / 1000);
  last.set(key, now);
  if (last.size > 5000) last.clear();
  return 0;
}
const nameOf = (m) => String(m && typeof m === 'object' ? (m.name || m.label || '') : (m || '')).trim();
const ownOf = (muts) => (Array.isArray(muts) ? muts : (muts && Array.isArray(muts.own) ? muts.own : [])).map(nameOf);

async function feed(env, pl, b) {
  const sid = String(pl.s), wantH = !!b.hunger, wantT = !!b.thirst;
  if (!wantH && !wantT) return [{ ok: false, message: 'Không có gì để làm.' }, 400];
  const wait = throttle('feed:' + sid, 45e3);
  if (wait) return [{ ok: false, code: 'too_soon', retry_in: wait, message: 'Vừa làm đầy xong, thử lại sau ' + wait + ' giây.' }, 429];
  const body = { steam_id: sid, reason: 'Overlay Vietnam Ultra · tự ' + [wantH ? 'cho ăn' : '', wantT ? 'cho uống' : ''].filter(Boolean).join(', ') };
  if (wantH) body.hunger = 100;
  if (wantT) body.thirst = 100;
  if (env.ISLEPILOT_API_KEY) { // 11/12: qua IslePilot
    const res = await ipAct(env, sid, 'dino.vitals', { hunger: body.hunger, thirst: body.thirst });
    if (res.startsWith('fail')) { last.delete('feed:' + sid); return [{ ok: false, message: res.slice(5) }, 502]; }
    return [{ ok: true, state: 'done' }, 200];
  }
  const r = await api(env, 'POST', '/actions/dino.vitals', body);
  if (r.status >= 300) { last.delete('feed:' + sid); return [{ ok: false, message: errMsg(r) }, 502]; }
  return [{ ok: true, state: r.data && r.data.state, action: r.data && r.data.id }, 200];
}

// Sửa % trưởng thành, thu phí GROW_FEE điểm (Ultra) của chính người chơi. Game từ chối → tự hoàn điểm.
const GROW_FEE = 15;
const GROW_DAY = 1; // 6/12: sửa % trưởng thành — mỗi người 1 lần / ngày (trừ chủ server)
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
async function actionResult(env, id) { // chờ game xử lý lệnh (tối đa ~20 giây)
  if (!id) return 'unknown';
  for (let i = 0; i < 10; i++) {
    await sleep(2000);
    const r = await api(env, 'GET', '/actions/' + encodeURIComponent(id));
    const d = r.data && (r.data.data || r.data), st = String(d && (d.state || d.status) || '').toLowerCase();
    if (/^(done|succeeded|success|completed|complete|ok|applied|delivered)$/.test(st)) return 'ok';
    if (/^(failed|failure|error|rejected|refused|expired|cancel+ed|timeout|timed_out)$/.test(st)) return 'fail:' + (d.error && (d.error.message || d.error.code) || d.message || d.reason || st);
  }
  return 'pending';
}
// Nhật ký lỗi (chủ server xem trong trạng thái trạm): ai, tính năng gì, lỗi gì
async function errLog(env, sid, key, what, o) {
  if (!env.KV) return;
  try {
    const log = (await env.KV.get('elog', 'json')) || [];
    log.unshift({ t: Math.floor(Date.now() / 1000), s: sid, k: key, w: what, c: o.code || '', m: String(o.message || '').slice(0, 200) });
    await env.KV.put('elog', JSON.stringify(log.slice(0, 120)));
  } catch (e) {}
}
async function paid(env, sid, key, what, action, body, gap, fee) {
  const out = await paid0(env, sid, key, what, action, body, gap, fee);
  if (!out[0].ok) await errLog(env, sid, key, what, out[0]);
  return out;
}
// Lệnh trả phí: trừ GROW_FEE điểm → gửi lệnh → chờ game → game từ chối thì hoàn
async function paid0(env, sid, key, what, action, body, gap, fee) {
  fee = fee || GROW_FEE; gap = gap || 30e3;
  const S = await getSec(env);
  if (S.owners.includes(sid)) { // CHỦ SERVER: không chờ, không giới hạn lượt, không thu phí
    const a1 = await actRun(env, sid, action, body, 'Overlay Vietnam Ultra · ' + what + ' (chủ server)'), res1 = a1.res; // 11/12: IslePilot khi có khoá
    if (res1.startsWith('fail')) return [{ ok: false, message: res1.slice(5) }, 502];
    await paidAdd(env, sid, { k: key, w: what + ' (chủ)', f: 0, r: res1, a: a1.id });
    return [{ ok: true, fee: 0, free: true, owner: true, state: res1, action: a1.id }, 200];
  }
  gap = Math.max(gap, key === 'diet' ? DIET_GAP : MEM_GAP); // 6/12: mỗi lệnh cách nhau tối thiểu 10 phút · 14/12: dinh dưỡng 1 phút
  const gapTxt = key === 'diet' ? '1 phút' : '10 phút';
  { // 6/12: người dùng gói Tự động nuôi (có mã kích hoạt) → MIỄN PHÍ mọi dịch vụ, không trừ Ultra; vẫn giữ khoảng chờ + tối đa PAID_DAY_MAX lệnh/ngày chống phá
    const kwm = await kvWait(env, key + ':' + sid, gap);
    if (kwm) return [{ ok: false, code: 'too_soon', retry_in: kwm, message: 'Mỗi lệnh cách nhau ' + gapTxt + ' — thử lại sau ' + waitTxt(kwm) + '.' }, 429];
    const noCap = key === 'diet'; // 14/12 (chủ server): làm đầy dinh dưỡng KHÔNG giới hạn lượt / ngày (trước 60 lần) — không tính vào 40 lần chung
    const own60 = key === 'prime'; // 8/12: set Prime hạn riêng 100 lần/ngày (không tính vào 40 lần chung)
    const ownK = 'prime100', ownMax = PRIME_DAY, ownTxt = 'Set Prime';
    if (!noCap && (own60 ? (await usedToday(env, ownK, sid)) >= ownMax : (await paidCount(env, sid)) >= PAID_DAY_MAX)) return [{ ok: false, code: 'day_limit', message: own60 ? ownTxt + ' tối đa ' + ownMax + ' lần mỗi ngày — mai thử lại.' : 'Hôm nay bạn đã dùng hết ' + PAID_DAY_MAX + ' lần miễn phí — mai thử lại.' }, 429];
    const wm = throttle(key + ':' + sid, gap);
    if (wm) return [{ ok: false, code: 'too_soon', retry_in: wm, message: 'Mỗi lệnh cách nhau ' + gapTxt + ' — thử lại sau ' + waitTxt(wm) + '.' }, 429];
    let resm = null, amId = null, viaVps = false;
    if (key === 'diet') { const rf = await relayFill(env, sid, ['diet']); if (rf && rf.ok) { resm = 'ok'; viaVps = true; } else if (rf && rf.hard) resm = 'fail:' + rf.message; } // 14/12: plugin trên VPS trước
    if (!resm) { const am = await actRun(env, sid, action, body, 'Overlay Vietnam Ultra · ' + what + ' (gói Tự động nuôi · miễn phí)'); resm = am.res; amId = am.id; } // 11/12: IslePilot khi có khoá
    if (resm.startsWith('fail')) { last.delete(key + ':' + sid); return [{ ok: false, message: resm.slice(5) }, 502]; }
    if (key === 'diet' && !viaVps) { // 14/12: plugin chưa sẵn sàng → làm bằng IslePilot (dự phòng) thì vẫn chờ 10 phút như cũ, không làm nặng IslePilot
      const extra = MEM_GAP - gap; last.set(key + ':' + sid, Date.now() + extra);
      if (env.KV) { try { await env.KV.put('cd:' + key + ':' + sid, String(Date.now() + extra), { expirationTtl: Math.ceil(MEM_GAP / 1000) }); } catch (e) {} }
    } else await kvMark(env, key + ':' + sid, gap);
    if (own60) await useAdd(env, ownK, sid); else if (!noCap) await paidAdd(env, sid, { k: key, w: what + ' (gói)', f: 0, r: resm, a: amId });
    return [{ ok: true, fee: 0, free: true, member: true, state: resm, action: amId, vps: viaVps || undefined }, 200]; // 14/12: vps → app cũ (≤ z213) chờ 2 phút thay vì 10 phút; z215 chờ 1 phút
  }
  if (S.free) { // MIỄN PHÍ (Synstack chưa cho trừ điểm qua API) — giới hạn số lượt / người / ngày do chủ server đặt
    const kw0 = await kvWait(env, key + ':' + sid, gap);
    if (kw0) return [{ ok: false, code: 'too_soon', retry_in: kw0, message: 'Thử lại sau ' + kw0 + ' giây.' }, 429];
    const max = Number(S.lim[key]) || 0, used = await usedToday(env, key, sid);
    if (used >= max) return [{ ok: false, code: 'day_limit', message: max ? 'Hôm nay bạn đã dùng hết ' + max + ' lượt — mai thử lại.' : 'Chủ server đang tắt tính năng này.' }, 429];
    const w0 = throttle(key + ':' + sid, gap);
    if (w0) return [{ ok: false, code: 'too_soon', retry_in: w0, message: 'Thử lại sau ' + w0 + ' giây.' }, 429];
    const r0 = await api(env, 'POST', '/actions/' + action, Object.assign({ steam_id: sid, reason: 'Overlay Vietnam Ultra · ' + what + ' (miễn phí)' }, body));
    if (r0.status >= 300) { last.delete(key + ':' + sid); return [{ ok: false, message: errMsg(r0) }, 502]; }
    const res0 = await actionResult(env, r0.data && r0.data.id);
    if (res0.startsWith('fail')) { last.delete(key + ':' + sid); return [{ ok: false, message: res0.slice(5) }, 502]; }
    await useAdd(env, key, sid); await kvMark(env, key + ':' + sid, gap);
    await paidAdd(env, sid, { k: key, w: what, f: 0, r: res0, a: r0.data && r0.data.id });
    return [{ ok: true, fee: 0, free: true, left: Math.max(0, max - used - 1), state: res0, action: r0.data && r0.data.id }, 200];
  }
  const kw = await kvWait(env, key + ':' + sid, gap);
  if (kw) return [{ ok: false, code: 'too_soon', retry_in: kw, message: 'Thử lại sau ' + kw + ' giây.' }, 429];
  if ((await paidCount(env, sid)) >= PAID_DAY_MAX) return [{ ok: false, code: 'day_limit', message: 'Hôm nay bạn đã dùng đủ ' + PAID_DAY_MAX + ' lệnh trả phí — mai thử lại.' }, 429];
  const wait = throttle(key + ':' + sid, gap);
  if (wait) return [{ ok: false, code: 'too_soon', retry_in: wait, message: 'Thử lại sau ' + wait + ' giây.' }, 429];
  const take = await api(env, 'POST', '/actions/economy.points_take', { steam_id: sid, amount: fee, reason: 'Overlay Vietnam Ultra · ' + what });
  if (take.status >= 300) { last.delete(key + ':' + sid); return [{ ok: false, code: 'pay_failed', message: 'Không trừ được ' + fee + ' Ultra: ' + errMsg(take) }, 402]; }
  const refund = (why) => api(env, 'POST', '/actions/economy.points_give', { steam_id: sid, amount: fee, reason: 'Overlay Vietnam Ultra · hoàn phí ' + what + ' (' + why + ')' });
  const r = await api(env, 'POST', '/actions/' + action, Object.assign({ steam_id: sid, reason: 'Overlay Vietnam Ultra · ' + what + ' (phí ' + fee + ' Ultra)' }, body));
  if (r.status >= 300) { await refund('lệnh bị từ chối'); last.delete(key + ':' + sid); return [{ ok: false, refunded: true, message: errMsg(r) + ' (đã hoàn ' + fee + ' Ultra)' }, 502]; }
  const res = await actionResult(env, r.data && r.data.id);
  if (res.startsWith('fail')) { await refund('game từ chối'); last.delete(key + ':' + sid); return [{ ok: false, refunded: true, message: res.slice(5) + ' (đã hoàn ' + fee + ' Ultra)' }, 502]; }
  await kvMark(env, key + ':' + sid, gap);
  await paidAdd(env, sid, { k: key, w: what, f: fee, r: res, a: r.data && r.data.id });
  return [{ ok: true, fee: fee, state: res, action: r.data && r.data.id }, 200];
}
// Phí / lượt còn lại của các tính năng trả phí (cho app hiển thị)
async function info(env, pl) {
  const S = await getSec(env), sid = String(pl.s), fees = { grow: GROW_FEE, sex: GROW_FEE, tp: TP_FEE }, out = { ok: true, free: S.free, owner: S.owners.includes(sid), f: {} };
  const usedAll = out.owner ? 0 : await paidCount(env, sid); out.member = true;
  for (const k of ['grow', 'sex', 'tp', 'supply', 'diet', 'prime', 'heal', 'pause']) out.f[k] = out.owner ? { fee: 0, owner: true, max: 0, left: 9999 } : true ? { fee: 0, member: true, max: PAID_DAY_MAX, left: Math.max(0, PAID_DAY_MAX - usedAll) } : S.free ? { fee: 0, max: Number(S.lim[k]) || 0, left: Math.max(0, (Number(S.lim[k]) || 0) - (await usedToday(env, k, sid))) } : { fee: fees[k] };
  if (!out.owner) out.f.diet = { fee: 0, member: true, unlimited: true }; // 14/12: làm đầy dinh dưỡng không giới hạn lượt
  if (!out.owner) out.f.prime = { fee: 0, member: true, max: PRIME_DAY, left: Math.max(0, PRIME_DAY - (await usedToday(env, 'prime100', sid))) };
  if (!out.owner) out.f.grow = { fee: 0, member: true, max: GROW_DAY, left: Math.max(0, GROW_DAY - (await usedToday(env, 'grow1', sid))), day1: true };
  return [out, 200];
}
async function grow(env, pl, b) {
  if (env.ISLEPILOT_API_KEY) return [{ ok: false, code: 'maint', message: 'Sửa % trưởng thành đang bảo trì (server mới chưa có lệnh này).' }, 200]; // 11/12 (z60)
  const g = Math.round(Number(b.growth));
  if (!isFinite(g) || g < 5 || g > 100) return [{ ok: false, message: '% trưởng thành phải từ 5 đến 100.' }, 400];
  const sid = String(pl.s), own = (await getSec(env)).owners.includes(sid);
  if (!own && (await usedToday(env, 'grow1', sid)) >= GROW_DAY) return [{ ok: false, code: 'day_limit', message: 'Sửa % trưởng thành chỉ được ' + GROW_DAY + ' lần mỗi ngày — bạn đã dùng hôm nay, mai thử lại.' }, 429];
  const [o, st] = await paid(env, sid, 'grow', 'sửa % trưởng thành → ' + g + '%', 'dino.growth', { growth: g });
  if (o.ok) { o.growth = g; if (!own) { await useAdd(env, 'grow1', sid); o.left = 0; o.max = GROW_DAY; } }
  return [o, st];
}
// Dịch chuyển: chỉ tới các khu vực chủ server cho phép (toạ độ nằm ở trạm, người chơi chỉ gửi TÊN khu vực)
const ZONE_NAMES = ["South Plains", "West Rail Access", "Highlands", "Cầu Delta", "Đầm Lầy Phía Nam", "Hồ Con Vịt", "Eastern Jungle", "North Plains", "Water Access", "Forks Plains"];
// Toạ độ [a, b, z] chủ server lấy trong game (Copy Location). LƯU Ý: Synstack dùng x = b, y = a (đảo so với Copy Location). Có thể ghi đè bằng biến ZONES_JSON trong Cloudflare.
const ZONE_POS = {"South Plains": [319216.169, -196441.391, 22671.884], "West Rail Access": [34083.454, -299430.794, 25749.48], "Highlands": [-144815.517, -74878.125, 41754.842], "Cầu Delta": [-45428.358, 190605.111, 22482.821], "Đầm Lầy Phía Nam": [335697.972, 162029.838, 20518.862], "Hồ Con Vịt": [-169120.045, 234289.483, 23057.563], "Eastern Jungle": [-170525.837, 439455.916, 28000.81], "North Plains": [-344277.554, 312938.691, 41516.138], "Water Access": [-241519.771, 82522.525, 28444.066], "Forks Plains": [-102225.33, 230097.971, 21071.982]};
function zones(env) {
  let extra = {};
  try { if (env.ZONES_JSON) extra = JSON.parse(env.ZONES_JSON) || {}; } catch (e) {}
  return ZONE_NAMES.map((n) => {
    const p = extra[n] || ZONE_POS[n];
    const ok = Array.isArray(p) && p.length === 3 && p.every((v) => typeof v === 'number' && isFinite(v));
    return { name: n, pos: ok ? p : null };
  });
}
const TP_GAP = 300e3; // 5 phút giữa 2 lần dịch chuyển
const TP_FEE = 30;  // phí mỗi lần dịch chuyển (Ultra)
// 11/12 (z60): DỊCH CHUYỂN qua IslePilot — các điểm dịch chuyển chủ server tạo trên IslePilot (GET /teleport/locations, nhớ 5 phút)
// 20/12: đọc toạ độ điểm dịch chuyển chịu được nhiều kiểu ghi (x/y/z · posX… · position{…} · mảng [x,y,z] · chuỗi "x, y, z") — trước đây chỉ đọc 1 kiểu nên app nhận toạ độ rỗng, chấm trên bản đồ đứng 1 chỗ
const tpXYZ = (o) => {
  const num = (v) => { if (v == null || v === '') return null; const x = typeof v === 'string' ? Number(v.replace(/,/g, '')) : Number(v); return isFinite(x) ? x : null; };
  const tryObj = (q) => {
    if (!q || typeof q !== 'object') return null;
    if (Array.isArray(q)) { const a = q.map(num); return a.length >= 2 && a[0] != null && a[1] != null ? { x: a[0], y: a[1], z: a[2] != null ? a[2] : null } : null; }
    const r = {}; for (const [k, v] of Object.entries(q)) { const m = /^(?:pos(?:ition)?|loc(?:ation)?|world|coord(?:inate)?)?[_-]?([xyz])$/i.exec(k); if (m && num(v) != null) r[m[1].toLowerCase()] = num(v); }
    return r.x != null && r.y != null ? { x: r.x, y: r.y, z: r.z != null ? r.z : null } : null;
  };
  let r = tryObj(o); if (r) return r;
  for (const v of Object.values(o || {})) { if (v && typeof v === 'object') { r = tryObj(v); if (r) return r; } }
  for (const v of Object.values(o || {})) { if (typeof v === 'string' && /-?\d/.test(v)) { const a = v.split(/[\s;,]+/).filter(Boolean).map(Number); if (a.length === 3 && a.every((x) => isFinite(x)) && Math.abs(a[0]) + Math.abs(a[1]) > 1000) return { x: a[0], y: a[1], z: a[2] }; } }
  return null;
};
// Toạ độ 16 điểm chủ server đã đặt (20/12) — chỉ dùng để VẼ CHẤM trên bản đồ của app khi nguồn không trả toạ độ; việc dịch chuyển thật vẫn theo điểm đã lưu ở nguồn
const TP_XY = { "Spiky Isle": [-258531.603, -355763.222, 26401.69], "Núi lửa": [274706.975, -264635.819, 65806.031], "Hồ phía Đông": [478666.758, -129587.766, 36558.972], "Bờ Đông": [509264.493, -44753.179, 22638.173], "Bờ Đông Nam": [514865.384, 74510.248, 22414.557], "Sandbank Bay": [388002.303, 149061.354, 23869.872], "Đường hầm Đầm lầy": [151961.159, 128611.312, 32728.339], "Đầm lầy": [14403.694, 267131.242, 20362.424], "Bờ Nam": [-210111.799, 364526.126, 22046.377], "The Pit": [-393211.924, 305106.414, 22413.891], "Rail Beach": [-357728.633, 33875.526, 26618.348], "West Rail": [-317420.886, 7218.25, 33898.614], "Hồ Landslid": [-214141.844, -65772.242, 64481.358], "Highland": [-76274.992, -158632.224, 40663.222], "Water Access": [121777.062, -201601.461, 35114.148], "Delta": [188275.244, -20338.787, 22433.072] };
let ipTpRaw = '';
async function ipTpLocs(env) {
  const ck = new Request('https://tram-cache.vnut/ip/tplocs3'), c = caches.default;
  let old = null;
  try { const hit = await c.match(ck); if (hit) { const j = await hit.json(); if (Date.now() - j.at < 300e3) return j.v; old = j.v; } } catch (e) {}
  const r = await ipApi(env, 'GET', '/teleport/locations');
  if (r.status !== 200 || !r.data) return old;
  const L0 = Array.isArray(r.data) ? r.data : (r.data.locations || r.data.items || r.data.data || []);
  try { const f0 = (Array.isArray(L0) ? L0 : [])[0]; ipTpRaw = f0 ? JSON.stringify(f0).slice(0, 500) : 'danh sách rỗng · khoá trả về: ' + Object.keys(r.data || {}).join(','); } catch (e) {}
  const v = (Array.isArray(L0) ? L0 : []).filter((o) => o && typeof o === 'object' && o.enabled !== false && o.disabled !== true).map((o) => {
    let q = tpXYZ(o);
    if (!q) { const f = TP_XY[String(o.name || o.title || o.label || '').trim()]; q = f ? { x: f[0], y: f[1], z: f[2] } : { x: null, y: null, z: null }; }
    return { id: String(o.id || o.locationId || o._id || ''), name: String(o.name || o.title || o.label || '').trim().slice(0, 60), x: q.x, y: q.y, z: q.z };
  }).filter((o) => o.id);
  v.forEach((o, i) => { if (!o.name) o.name = 'Điểm ' + (i + 1); });
  try { await c.put(ck, new Response(JSON.stringify({ at: Date.now(), v }), { headers: { 'Cache-Control': 'max-age=3600', 'content-type': 'application/json' } })); } catch (e) {}
  return v;
}
async function ipZones(env) {
  const L = await ipTpLocs(env);
  if (!L) return [{ ok: false, message: 'Chưa đọc được các điểm dịch chuyển — thử lại sau ít phút.' }, 502];
  if (!L.length) return [{ ok: false, message: 'Server chưa có điểm dịch chuyển nào.' }, 200];
  return [{ ok: true, ip: true, fee: 0, gap_s: TP_GAP / 1000, zones: L.map((o) => ({ name: o.name, ready: true, x: o.y, y: o.x })), dbg: ipTpRaw }, 200]; // bản đồ của app dùng thứ tự Copy Location [a, b] = [Y, X] (Synstack: x = b, y = a)
}
async function ipTeleport(env, pl, b) {
  const L = await ipTpLocs(env), want = String(b.zone || '');
  if (!L || !L.length) return [{ ok: false, message: 'Server chưa có điểm dịch chuyển nào.' }, 200];
  const z = L.find((o) => o.name === want) || L.find((o) => o.id === want) || L.find((o) => o.name.toLowerCase() === want.toLowerCase());
  if (!z) return [{ ok: false, code: 'no_zone', message: 'Khu vực "' + want + '" không còn trên server mới — mở lại danh sách và chọn khu vực khác.' }, 200];
  const [o, st] = await paid(env, String(pl.s), 'tp', 'dịch chuyển → ' + z.name, 'ip.teleport', { locationId: z.id }, TP_GAP, TP_FEE);
  if (o.ok) o.zone = z.name;
  return [o, st];
}
async function teleport(env, pl, b) {
  if (env.ISLEPILOT_API_KEY) return ipTeleport(env, pl, b);
  const z = zones(env).find((x) => x.name === String(b.zone || ''));
  if (!z) return [{ ok: false, message: 'Khu vực này không được phép dịch chuyển.' }, 400];
  if (!z.pos) return [{ ok: false, code: 'no_pos', message: 'Khu vực ' + z.name + ' chưa có toạ độ (chủ server chưa cài).' }, 409];
  const [o, st] = await paid(env, String(pl.s), 'tp', 'dịch chuyển → ' + z.name, 'players.teleport', { x: z.pos[1], y: z.pos[0], z: z.pos[2] + 250 }, TP_GAP, TP_FEE);
  if (o.ok) o.zone = z.name;
  return [o, st];
}

// Dịch chuyển tới toạ độ người chơi tự chọn (Copy Location trong game: a, b, z — cùng thứ tự với ZONE_POS),
// cùng phí / giới hạn 5 phút với /v1/tp. Chủ server tắt được bằng biến môi trường TP_POINTS=off.
async function teleportPoint(env, pl, b) {
  if (env.ISLEPILOT_API_KEY) return [{ ok: false, code: 'maint', message: 'Dịch chuyển tới toạ độ tự chọn đang bảo trì (server mới chưa có lệnh này) — chọn 1 khu vực có sẵn.' }, 200]; // 11/12 (z60)
  if (String(env.TP_POINTS || '').toLowerCase() === 'off') return [{ ok: false, code: 'off', message: 'Server không cho dịch chuyển tới toạ độ tự chọn.' }, 403];
  const a = Number(b.a), bb = Number(b.b), z = Number(b.z);
  if (![a, bb, z].every(isFinite) || Math.abs(a) > 900000 || Math.abs(bb) > 900000 || z < -20000 || z > 200000) return [{ ok: false, message: 'Toạ độ không hợp lệ.' }, 400];
  const [o, st] = await paid(env, String(pl.s), 'tp', 'dịch chuyển → toạ độ ' + Math.round(a) + ', ' + Math.round(bb), 'players.teleport', { x: bb, y: a, z: z + 250 }, TP_GAP, TP_FEE);
  if (o.ok) o.point = [a, bb, z];
  return [o, st];
}

// 6/12: dịch vụ trong tab Tự động nuôi cho người dùng gói — làm bằng lệnh quản trị Synstack nên KHÔNG trừ Ultra của người chơi
const SVC = {
  supply: ['gọi tiếp tế thịt', 'dino.food_pack', { mode: 'spawn' }, 120e3],
  diet: ['làm đầy dinh dưỡng', 'dino.fill_diet', {}, 90e3],
  prime: ['set Prime', 'dino.prime', { prime: true }, 600e3],
  heal: ['hồi máu', 'dino.heal', {}, 60e3],
  pause: ['tạm dừng tăng trưởng', 'dino.growth_freeze', { freeze: true }, 20e3],
  resume: ['tiếp tục tăng trưởng', 'dino.growth_freeze', { freeze: false }, 20e3],
  escape: ['thoát hiểm (cất kho khi treo máy)', 'garage.park', {}, 600e3],
};
async function svc(env, pl, b) {
  const w = String(b.what || ''), d = SVC[w];
  if (!d) return [{ ok: false, message: 'Dịch vụ không có.' }, 400];
  let [o, st] = await paid(env, String(pl.s), w, d[0], d[1], Object.assign({}, d[2]), d[3]);
  if (!o.ok && w === 'supply' && st === 502) { // không thả được gói thức ăn → làm đầy cơn đói thay thế
    last.delete('supply:' + String(pl.s));
    [o, st] = await paid(env, String(pl.s), 'supply', 'làm đầy cơn đói (thay tiếp tế)', 'dino.vitals', { hunger: 100 }, d[3]);
  }
  o.what = w;
  return [o, st];
}
// 6/12: BÁO VỀ ĐIỆN THOẠI — bot Discord nhắn riêng cho người chơi (Discord lấy từ tài khoản web của chính Steam ID trong mã kích hoạt)
const NOTE_KIND = {
  hit: [300e3, (v, sp) => '⚠️ **' + sp + '** của bạn đang bị tấn công! Máu còn **' + v + '%**.'],
  lowhp: [600e3, (v, sp) => '🩸 **' + sp + '** sắp chết — máu chỉ còn **' + v + '%**.'],
  oxy: [300e3, (v, sp) => '🫧 **' + sp + '** sắp ngạt nước — ô-xy còn **' + v + '%**. Ngoi lên ngay!'],
  grown: [60e3, (v, sp) => '🦖 **' + sp + '** đã lớn tới **' + v + '%**.'],
  parked: [60e3, (v, sp) => '📦 Đã cất **' + sp + '** vào kho (' + v + '%).'],
  escape: [60e3, (v, sp) => '🛟 Thoát hiểm: bạn treo máy mà **' + sp + '** bị tấn công (máu ' + v + '%) → app đã cất vào kho cứu con.'],
  died: [60e3, (v, sp) => '💀 **' + sp + '** của bạn đã chết.'],
  rbfull: [600e3, (v, sp) => '📦 Tự động trùng sinh đã dừng: **kho của bạn không đủ chỗ chứa** (' + v + ' con). **' + sp + '** đang được cho ngủ — lấy bớt khủng long ra khỏi kho để chạy tiếp.'],
  rbdone: [60e3, (v, sp) => '🧬 Tự động trùng sinh: **' + sp + '** đã lên đời **F' + v + '**.'],
  test: [30e3, () => '✅ Kết nối thành công — từ giờ Overlay Vietnam Ultra sẽ báo về đây.'],
};
async function dcOf(env, sid, hint) {
  { const ln = await dcLinked(env, sid); if (ln) return ln; } // 12/12: người chơi tự liên kết qua Trạm (bấm Ủy quyền trên Discord) — tin trước hết
  const k = 'dcid:' + sid;
  try { const c = env.KV && (await env.KV.get(k)); if (c && c !== '-') return c; if (c === '-' && !hint) return ''; } catch (e) {}
  let id = '';
  if (env.ISLEPILOT_API_KEY) try { // 11/12: Discord đã liên kết trên IslePilot (danh sách người chơi có "linked Discord")
    const P = await ipPlayerNow(env, sid), walk = (o, d) => { if (!o || typeof o !== 'object' || d > 3) return ''; for (const k of Object.keys(o)) { const v = o[k]; if (/discord/i.test(k)) { const t = typeof v === 'object' && v ? String(v.id || v.discordId || v.userId || '') : String(v || ''); if (/^\d{15,21}$/.test(t)) return t; } if (v && typeof v === 'object') { const x = walk(v, d + 1); if (x) return x; } } return ''; };
    id = walk(P, 0);
  } catch (e) {}
  if (!id) try { const r = await api(env, 'GET', '/players/' + sid); if (r.status < 300) id = steamFindDiscord(r.data, 0); } catch (e) {}
  if (!id && env.KV) { try { const L = (await env.KV.get('memlist', 'json')) || []; const m = L.slice().reverse().find((x) => x.sid === sid && /^\d{15,21}$/.test(String(x.uid || ''))); if (m) id = String(m.uid); } catch (e) {} }
  if (!id && /^\d{15,21}$/.test(String(hint || ''))) { // app gửi Discord ID của tài khoản web → hỏi Synstack Discord đó thuộc Steam ID nào, đúng người mới nhận
    try { const r = await api(env, 'GET', '/players/by-discord/' + hint); if (r.status < 300 && JSON.stringify(r.data || {}).indexOf(sid) >= 0) id = String(hint); } catch (e) {}
  }
  try { if (env.KV) await env.KV.put(k, id || '-', { expirationTtl: id ? 86400 : 1800 }); } catch (e) {}
  return id;
}
async function notify(env, pl, b) {
  const sid = String(pl.s), kind = String(b.kind || ''), K = NOTE_KIND[kind];
  if (!K) return [{ ok: false, message: 'Loại báo không có.' }, 400];
  if (!env.DISCORD_BOT_TOKEN) return [{ ok: false, code: 'off', message: 'Trạm chưa bật bot Discord.' }, 503];
  const w = throttle('nt:' + kind + ':' + sid, K[0]);
  if (w) return [{ ok: false, code: 'too_soon', retry_in: w, message: 'Vừa báo xong.' }, 429];
  if ((await usedToday(env, 'note', sid)) >= 100) return [{ ok: false, code: 'day_limit', message: 'Hôm nay đã báo đủ 100 tin.' }, 429];
  const uid = await dcOf(env, sid, String(b.dc || ''));
  if (!uid) { last.delete('nt:' + kind + ':' + sid); return [{ ok: false, code: 'no_discord', message: 'Tài khoản chưa liên kết Discord — vào GÓI THÀNH VIÊN bấm LIÊN KẾT DISCORD.' }, 409]; }
  const v = Math.max(0, Math.min(100, Math.round(Number(b.v) || 0))), sp = String(b.sp || 'Khủng long').replace(/[^\p{L}\p{N} _-]/gu, '').slice(0, 32) || 'Khủng long';
  const H = { Authorization: 'Bot ' + env.DISCORD_BOT_TOKEN, 'content-type': 'application/json' };
  const ch = await fetch('https://discord.com/api/v10/users/@me/channels', { method: 'POST', headers: H, body: JSON.stringify({ recipient_id: uid }) });
  const cj = await ch.json().catch(() => ({}));
  if (!cj.id) { last.delete('nt:' + kind + ':' + sid); return [{ ok: false, code: 'dm_fail', message: 'Bot không nhắn riêng được (bạn cần ở trong server Discord Viet Nam Ultra và mở tin nhắn riêng).' }, 502]; }
  const m = await fetch('https://discord.com/api/v10/channels/' + cj.id + '/messages', { method: 'POST', headers: H, body: JSON.stringify({ content: K[1](v, sp) + '\n-# Overlay Vietnam Ultra · ' + new Date(Date.now() + 7 * 3600e3).toISOString().slice(11, 16), allowed_mentions: { parse: [] } }) });
  if (m.status >= 300) { last.delete('nt:' + kind + ':' + sid); return [{ ok: false, code: 'dm_fail', message: 'Bot không nhắn riêng được (bạn cần mở tin nhắn riêng từ thành viên server).' }, 502]; }
  await useAdd(env, 'note', sid);
  return [{ ok: true }, 200];
}
async function sex(env, pl, b) {
  if (env.ISLEPILOT_API_KEY) return [{ ok: false, code: 'maint', message: 'Đổi giới tính đang bảo trì (server mới chưa có lệnh này).' }, 200]; // 11/12 (z60)
  const x = String(b.sex || '').toLowerCase();
  if (x !== 'male' && x !== 'female') return [{ ok: false, message: 'Giới tính không hợp lệ.' }, 400];
  const [o, st] = await paid(env, String(pl.s), 'sex', 'đổi giới tính → ' + (x === 'male' ? 'đực' : 'cái'), 'dino.sex', { sex: x });
  if (o.ok) o.sex = x;
  return [o, st];
}

// Hồi thể lực / chữa lành (gãy xương) cho con đang chơi
async function care(env, pl, b) {
  const sid = String(pl.s), what = String(b.what || '');
  if (what !== 'stamina' && what !== 'heal') return [{ ok: false, message: 'Không có.' }, 400];
  // 11/12: IslePilot không có lệnh chữa gãy xương ("heal" ở đây = chữa lành xương) → báo app chờ 1 giờ (khỏi hỏi lại liên tục)
  if (env.ISLEPILOT_API_KEY && what === 'heal') return [{ ok: false, code: 'too_soon', retry_in: 3600, message: 'Server mới chưa có lệnh chữa gãy xương.' }, 429];
  if (what === 'stamina' && env.ISLEPILOT_API_KEY) { // 19/12: chỉ hồi khi đứng yên > 30 giây
    let L = null; try { L = await dgList(env, 1500); } catch (e) {}
    const me = L && L.find((q) => q.sid === sid), a = me ? stillMem.get(sid) : null, still = a ? Math.floor((Date.now() - a.at) / 1000) : 0;
    if (!me) return [{ ok: false, code: 'too_soon', retry_in: 15, message: 'Chưa đọc được vị trí khủng long — thử lại sau.' }, 429];
    if (still < STILL_S) return [{ ok: false, code: 'too_soon', retry_in: Math.min(10, Math.max(5, STILL_S - still)), still, message: 'Chỉ hồi thể lực khi khủng long đứng yên trên ' + STILL_S + ' giây.' }, 429];
  }
  const wait = throttle(what + ':' + sid, what === 'heal' ? 60e3 : 30e3);
  if (wait) return [{ ok: false, code: 'too_soon', retry_in: wait, message: 'Thử lại sau ' + wait + ' giây.' }, 429];
  if (env.ISLEPILOT_API_KEY) { // hồi thể lực qua IslePilot
    const res = await ipAct(env, sid, 'dino.vitals', { stamina: 100 });
    if (res.startsWith('fail')) { last.delete(what + ':' + sid); return [{ ok: false, message: res.slice(5) }, 502]; }
    return [{ ok: true, state: 'done' }, 200];
  }
  const r = what === 'heal'
    ? await api(env, 'POST', '/actions/dino.heal', { steam_id: sid, reason: 'Overlay Vietnam Ultra · chữa lành' })
    : await api(env, 'POST', '/actions/dino.vitals', { steam_id: sid, stamina: 100, reason: 'Overlay Vietnam Ultra · hồi thể lực' });
  if (r.status >= 300) { last.delete(what + ':' + sid); return [{ ok: false, message: errMsg(r) }, 502]; }
  return [{ ok: true, state: r.data && r.data.state, action: r.data && r.data.id }, 200];
}

// Đột biến cho con ĐANG CHƠI: own[4] · parent[4] · elder[8] — null = giữ nguyên ô đó (chỉ điền ô trống, không gỡ)
// v2: thêm ô cha mẹ + ô khi chôn; wait:true → chờ game xác nhận (tối đa ~14 giây) để báo đúng kết quả.
// v3 (7.9.157): full:true → app gửi ĐỦ 4 ô chính theo đúng vị trí ('' = ô trống). Lỗi cũ: web chỉ cho người chơi danh sách
//   tên đột biến (không có vị trí ô) → app đoán sai ô trống → ghi đè lên đột biến đang có → mất đột biến, cộng mãi không xong.
async function mutLive(env, pl, b) {
  const sid = String(pl.s), full = b.full === true;
  // z62: app đọc nhầm danh sách đột biến từ RCON ("1=None" = số ô + tên) rồi gửi lại nguyên chữ → bỏ số ô, "None" = ô trống
  const mn = (m) => { const s = nameOf(m).replace(/^(slot\s*)?\d+\s*[=:]\s*/i, '').trim(); return /^(none|null|empty|-)$/i.test(s) ? '' : s; };
  const pick = (a, n, keepEmpty) => { const x = (Array.isArray(a) ? a : []).slice(0, n).map((m) => { if (m == null) return null; const s = mn(m); return s === '' ? (keepEmpty ? '' : null) : s; }); while (x.length < n) x.push(keepEmpty ? '' : null); return x; };
  const own = pick(b.own, 4, full), parent = pick(b.parent, 4, false), elder = pick(b.elder, 8, false), all = own.concat(parent, elder);
  if (!all.some(Boolean)) return [{ ok: false, message: 'Chưa chọn đột biến.' }, 400];
  if (all.some((x) => x && !/^[A-Za-z][A-Za-z '\-]{1,39}$/.test(x))) return [{ ok: false, message: 'Tên đột biến không hợp lệ.' }, 400];
  if (full) { const seen = {}; for (const x of own) { if (!x) continue; const k = x.toLowerCase(); if (seen[k]) return [{ ok: false, message: 'Một đột biến bị chọn 2 lần.' }, 400]; seen[k] = 1; } }
  const wait = throttle('mutl:' + sid, 12e3);
  if (wait) return [{ ok: false, code: 'too_soon', retry_in: wait, message: 'Thử lại sau ' + wait + ' giây.' }, 429];
  if (env.ISLEPILOT_API_KEY) { // 11/12: qua IslePilot — chỉ 4 ô chính, chỉ điền ô trống
    const want = own.filter(Boolean);
    if (!want.length) { last.delete('mutl:' + sid); return [{ ok: false, message: 'Server mới chỉ cộng được 4 ô đột biến chính.' }, 400]; }
    const res = await ipAct(env, sid, 'dino.mutations', { own: want, pos: full ? own : null });
    if (res.startsWith('fail')) { last.delete('mutl:' + sid); return [{ ok: false, v: 3, message: res.slice(5) }, 502]; }
    return [{ ok: true, v: 3, mode: 'ip', added: want, sent: own, final: null, state: 'done' }, 200];
  }
  let sent = own, mode = full ? 'full' : 'keep', final = full ? own.slice() : null;
  if (full) { // đọc 4 ô thật của con đang chơi (nếu Synstack cho đủ vị trí) → chỉ thêm vào ô TRỐNG thật, không bao giờ gỡ / đè đột biến đang có
    try {
      const L = await liveDino(env, sid), t = L && L.muts && Array.isArray(L.muts.own) && L.muts.own.length === 4 ? L.muts.own.map((x) => String(x || '').trim()) : null;
      if (t) {
        const has = t.map((x) => x.toLowerCase()), out = [null, null, null, null], free = t.map((x) => !x);
        const adds = own.map((x, i) => ({ x, i })).filter((o) => o.x && !has.includes(o.x.toLowerCase()));
        if (!adds.length) { last.delete('mutl:' + sid); return [{ ok: true, v: 3, mode: 'diff', added: [], sent: out, final: t, have: t, state: 'done', applied: true }, 200]; }
        let fit = true;
        for (const o of adds) { const j = free[o.i] ? o.i : free.indexOf(true); if (j < 0) { fit = false; break; } out[j] = o.x; free[j] = false; }
        if (!fit) { last.delete('mutl:' + sid); return [{ ok: false, v: 3, code: 'full', have: t, message: '4 ô đột biến chính đã đầy.' }, 409]; }
        sent = out; mode = 'diff'; final = t.map((x, i) => out[i] || x || '');
      }
    } catch (e) {}
  }
  let r = await api(env, 'POST', '/actions/dino.mutations', { steam_id: sid, own: sent, parent, elder, reason: 'Overlay Vietnam Ultra · cộng đột biến' });
  if (mode === 'full' && r.status >= 400 && own.some((x) => x === '')) { // máy chủ không nhận '' → gửi lại, ô trống để null (giữ nguyên)
    sent = own.map((x) => (x === '' ? null : x)); mode = 'full-null'; final = null;
    r = await api(env, 'POST', '/actions/dino.mutations', { steam_id: sid, own: sent, parent, elder, reason: 'Overlay Vietnam Ultra · cộng đột biến' });
  }
  if (r.status >= 300) { last.delete('mutl:' + sid); return [{ ok: false, v: 3, message: errMsg(r) }, 502]; }
  const id = r.data && (r.data.id || (r.data.data && r.data.data.id));
  const want = sent.filter(Boolean).concat(parent.filter(Boolean), elder.filter(Boolean));
  if (b.wait === true && id) {
    for (let i = 0; i < 7; i++) {
      await sleep(2000);
      const q = await api(env, 'GET', '/actions/' + encodeURIComponent(id));
      const d = q.data && (q.data.data || q.data), st = String(d && (d.state || d.status) || '').toLowerCase();
      if (/^(done|succeeded|success|completed|complete|ok|applied|delivered)$/.test(st)) {
        // chỉ để chẩn đoán: đọc lại con đang chơi (app tự kiểm tra lại bằng dữ liệu của web, không dựa vào số này)
        let applied = null, have = null;
        try { await sleep(1200); const L = await liveDino(env, sid); if (L && L.muts) { have = L.muts.own; const h = [].concat(L.muts.own, L.muts.parent, L.muts.elder).map((x) => String(x || '').toLowerCase()); applied = want.every((x) => h.includes(x.toLowerCase())); } } catch (e) {}
        return [{ ok: true, v: 3, mode, added: want, sent, final, state: 'done', applied, have, note: d && (d.message || d.result) || undefined, action: id }, 200];
      }
      if (/^(failed|failure|error|rejected|refused|expired|cancel+ed|timeout|timed_out)$/.test(st)) { last.delete('mutl:' + sid); return [{ ok: false, v: 3, message: 'Game từ chối: ' + (d.error && (d.error.message || d.error.code) || d.message || d.reason || st) }, 502]; }
    }
    return [{ ok: true, v: 3, mode, added: want, sent, final, state: 'pending', action: id }, 200];
  }
  return [{ ok: true, v: 3, mode, added: want, sent, final, state: r.data && r.data.state, action: id }, 200];
}

// ================= TRÙNG SINH (7.9.186) =================
// Giống game (Entomb): con 100% → 4 ô chính dồn xuống ô cha mẹ / đời trước, ô cha mẹ cũ dồn xuống 4 ô trùng sinh đầu,
// 4 ô trùng sinh đầu cũ dồn xuống 4 ô sau (4 ô cuối cũ — đời cũ nhất — bị thay), 4 ô chính trống, đời (entomb) +1 tối đa 3,
// rồi về con non. Web không công bố tên lệnh đặt đời → thử lần lượt vài cách, nhớ cách chạy được (KV 'entact').
const ENT_MAX = 3, ENT_GROW = 25;
const ENT_TRY = [['dino.entomb', (n) => ({ entomb: n })]]; // đã xác nhận chạy được (5/12/2026) — không thử lệnh lạ nữa
async function actWait(env, r) { // chờ lệnh game chạy xong: true = xong, false = bị từ chối, null = chưa rõ
  const id = r.data && (r.data.id || (r.data.data && r.data.data.id)); if (!id) return null;
  for (let i = 0; i < 7; i++) {
    await sleep(2000);
    const q = await api(env, 'GET', '/actions/' + encodeURIComponent(id));
    const d = q.data && (q.data.data || q.data), s = String(d && (d.state || d.status) || '').toLowerCase();
    if (/^(done|succeeded|success|completed|complete|ok|applied|delivered)$/.test(s)) return true;
    if (/^(failed|failure|error|rejected|refused|expired|cancel+ed|timeout|timed_out)$/.test(s)) return false;
  }
  return null;
}
async function dinoRaw(env, sid) {
  const r = await api(env, 'GET', '/dino/' + sid);
  if (r.status >= 300 || !r.data) return null;
  return (r.data.data && typeof r.data.data === 'object' && !Array.isArray(r.data.data)) ? r.data.data : r.data;
}
function entOf(d) { // số lần trùng sinh hiện tại: tìm trong dữ liệu khủng long (kể cả lồng nhau) các khoá entomb / elder_stacks / entomb_stacks
  let found = null;
  const num = (v) => (typeof v === 'number' && isFinite(v)) ? v : (typeof v === 'string' && v.trim() !== '' && isFinite(Number(v)) ? Number(v) : null);
  (function walk(o, depth) {
    if (found != null || !o || typeof o !== 'object' || depth > 3) return;
    for (const k of Object.keys(o)) {
      if (/^(entomb|entombs|entomb_stacks|entomb_count|elder_stacks|stacks)$/i.test(k)) { const v = num(o[k]); if (v != null) { found = v; entOf.key = k; return; } }
    }
    for (const k of Object.keys(o)) if (o[k] && typeof o[k] === 'object') walk(o[k], depth + 1);
  })(d, 0);
  return found;
}
async function entSet(env, sid, n) {
  let order = ENT_TRY.map((x, i) => i);
  if (env.KV) { try { const w = Number(await env.KV.get('entact')); if (isFinite(w) && ENT_TRY[w]) order = [w].concat(order.filter((i) => i !== w)); } catch (e) {} }
  const tried = [];
  for (const i of order) {
    const [act, f] = ENT_TRY[i];
    const r = await api(env, 'POST', '/actions/' + act, Object.assign({ steam_id: sid, reason: 'Overlay Vietnam Ultra · trùng sinh' }, f(n)));
    tried.push(act + ':' + r.status);
    if (r.status < 300) {
      const ok = await actWait(env, r);
      if (ok === false) { tried.push('từ chối'); continue; }
      if (env.KV) { try { await env.KV.put('entact', String(i)); } catch (e) {} }
      return { ok: true, act, tried };
    }
  }
  return { ok: false, tried };
}
// 7.9.188: TRÙNG SINH 3 bước do app điều khiển. Máy chủ game (/dino) KHÔNG trả ô đột biến / % / đời (chỉ in_game, online...),
// nên Trạm không tự kiểm được → app đọc trang web (/api/live mutation_families) sau mỗi bước rồi mới gọi bước sau.
//   op 'start'  : kiểm 100% (RCON), nhớ cách chia ô cũ, xoá 4 ô chính
//   op 'move'   : ghi 4 đột biến cũ xuống ô cha mẹ, ô cha mẹ cũ xuống 4 ô trùng sinh đầu (game cấm 1 đột biến ở 2 ô → phải xoá trước)
//   op 'finish' : đời +1 (dino.entomb chỉ đổi số đời), về 25%
//   op 'restore': trả đột biến về như cũ (dùng bản Trạm đã nhớ, app không gửi lại được tên khác)
// Lần trước gửi 1 lệnh (xoá ô chính + ghi ô cha mẹ cùng lúc) qua máy chủ → game từ chối ô cha mẹ vì trùng → mất hết đột biến.
const entMem = new Map();
async function entRec(env, sid, v) {
  const k = 'ent2:' + sid;
  if (v === undefined) { let r = entMem.get(k); if (!r && env.KV) { try { r = await env.KV.get(k, 'json'); } catch (e) {} } return r && Date.now() - r.at < 15 * 60e3 ? r : null; }
  if (v) entMem.set(k, v); else entMem.delete(k);
  if (env.KV) { try { if (v) await env.KV.put(k, JSON.stringify(v), { expirationTtl: 1200 }); else await env.KV.delete(k); } catch (e) {} }
}
async function entomb(env, pl, b) {
  const sid = String(pl.s), op = String(b.op || '');
  if (!op) return [{ ok: false, code: 'old_app', message: 'Bản app này trùng sinh chưa đúng — tắt app mở lại để tự cập nhật bản mới rồi thử lại.' }, 409];
  const nm = (x) => (x == null ? '' : String(typeof x === 'object' ? (x.name || x.label || x.key || '') : x).trim());
  const fit = (a, n) => { const x = (Array.isArray(a) ? a : []).slice(0, n).map(nm); while (x.length < n) x.push(''); return x; };
  const okName = (x) => !x || /^[A-Za-z][A-Za-z '\-]{1,39}$/.test(x);
  const mut = async (body, why) => {
    let r = await api(env, 'POST', '/actions/dino.mutations', Object.assign({ steam_id: sid, reason: 'Overlay Vietnam Ultra · trùng sinh · ' + why }, body));
    if (r.status >= 400) { // máy chủ không nhận '' ở ô cha mẹ / trùng sinh → ô trống gửi null (giữ nguyên); ô chính cần xoá thì vẫn phải ''
      const nz = (a) => (Array.isArray(a) ? a.map((x) => x || null) : a), b2 = Object.assign({}, body);
      if (b2.parent) b2.parent = nz(b2.parent); if (b2.elder) b2.elder = nz(b2.elder);
      if (JSON.stringify(b2) !== JSON.stringify(body)) r = await api(env, 'POST', '/actions/dino.mutations', Object.assign({ steam_id: sid, reason: 'Overlay Vietnam Ultra · trùng sinh · ' + why }, b2));
    }
    if (r.status >= 300) return { ok: false, message: errMsg(r) };
    if ((await actWait(env, r)) === false) return { ok: false, message: 'Game từ chối.' };
    return { ok: true };
  };
  if (op === 'start') {
    const wait = throttle('ent:' + sid, 30e3);
    if (wait) return [{ ok: false, code: 'too_soon', retry_in: wait, message: 'Thử lại sau ' + wait + ' giây.' }, 429];
    const fail = (o, st) => { last.delete('ent:' + sid); return [Object.assign({ ok: false }, o), st]; };
    const old = await entRec(env, sid);
    if (old && Date.now() - old.at < 6 * 60e3) return fail({ code: 'busy', message: 'Lần trùng sinh trước chưa xong — đợi vài phút rồi thử lại.' }, 409);
    let g = NaN; try { const R = await rconLive(env, sid); if (R && isFinite(Number(R.growth))) g = Number(R.growth); } catch (e) {}
    if (!isFinite(g) && isFinite(Number(b.g))) g = Number(b.g);
    if (!isFinite(g)) return fail({ message: 'Không đọc được % trưởng thành — vào game trước.' }, 502);
    if (g < 99.5) return fail({ code: 'not_elder', growth: g, message: 'Phải lớn đủ 100% (Elder) mới trùng sinh được — đang ' + Math.floor(g) + '%.' }, 409);
    const e = Number(b.cur);
    if (!Number.isInteger(e) || e < 0) return fail({ code: 'no_entomb', message: 'Chưa biết đời hiện tại — mở tab Đột biến chờ vài giây rồi thử lại.' }, 409);
    if (e >= ENT_MAX) return fail({ code: 'max', message: 'Đã ở đời F' + ENT_MAX + ' — tối đa.' }, 409);
    const F = b.fam && typeof b.fam === 'object' ? b.fam : null;
    if (!F) return fail({ code: 'no_slots', message: 'Chưa biết đột biến nằm ở ô nào — mở tab Đột biến chờ vài giây rồi thử lại.' }, 409);
    const own0 = fit(F.own, 4), par0 = fit(F.parent, 4), eld0 = fit(F.elder, 8), all = own0.concat(par0, eld0);
    if (!all.every(okName)) return fail({ message: 'Tên đột biến không hợp lệ.' }, 400);
    const seen = {}; for (const x of all) { if (!x) continue; const k = x.toLowerCase(); if (seen[k]) return fail({ message: 'Danh sách đột biến bị trùng — mở lại tab Đột biến rồi thử lại.' }, 409); seen[k] = 1; }
    await entRec(env, sid, { own0, par0, eld0, e, at: Date.now(), phase: 'clear' });
    if (own0.some(Boolean)) {
      // 7.9.188b: gửi ĐỦ 3 nhóm (ô cha mẹ / trùng sinh giữ đúng như cũ) — chỉ gửi mỗi nhóm ô chính thì máy chủ nhận nhưng game không xoá (thử 5/12 14:15)
      const s = await mut({ own: ['', '', '', ''], parent: par0, elder: eld0 }, 'xoá 4 ô chính');
      if (!s.ok) { await entRec(env, sid, null); return fail({ step: 'clear', message: 'Máy chủ không nhận xoá ô chính: ' + s.message + ' Chưa có gì thay đổi.' }, 502); }
    }
    return [{ ok: true, op, from: e }, 200];
  }
  const rec = await entRec(env, sid);
  if (!rec) return [{ ok: false, code: 'no_rec', message: 'Không còn thông tin lần trùng sinh này (quá 15 phút) — bấm TRÙNG SINH lại từ đầu.' }, 409];
  if (op === 'move') {
    const par1 = rec.own0.slice(), eld1 = rec.par0.concat(rec.eld0.slice(0, 4));
    if (par1.some(Boolean) || eld1.some(Boolean)) {
      const s = await mut({ own: ['', '', '', ''], parent: par1, elder: eld1 }, 'dồn xuống ô đời trước');
      if (!s.ok) return [{ ok: false, step: 'move', message: 'Máy chủ không nhận dồn đột biến: ' + s.message }, 502];
    }
    rec.phase = 'move'; await entRec(env, sid, rec);
    return [{ ok: true, op }, 200];
  }
  if (op === 'restore') {
    // xoá ô cha mẹ / trùng sinh trước (tránh trùng tên), rồi ghi lại đúng như cũ
    if (rec.phase === 'move') { await mut({ own: ['', '', '', ''], parent: ['', '', '', ''], elder: ['', '', '', '', '', '', '', ''] }, 'trả lại (xoá ô đời trước)'); await sleep(4000); }
    const s = await mut({ own: rec.own0, parent: rec.par0, elder: rec.eld0 }, 'trả lại đột biến như cũ');
    if (s.ok) await entRec(env, sid, null);
    last.delete('ent:' + sid);
    return [s.ok ? { ok: true, op } : { ok: false, op, message: s.message }, s.ok ? 200 : 502];
  }
  if (op === 'finish') {
    const s = await entSet(env, sid, rec.e + 1);
    const r3 = await api(env, 'POST', '/actions/dino.growth', { steam_id: sid, growth: ENT_GROW, reason: 'Overlay Vietnam Ultra · trùng sinh (về ' + ENT_GROW + '%)' });
    const grown = r3.status < 300 ? await actWait(env, r3) : false;
    await entRec(env, sid, null);
    return [{ ok: true, op, from: rec.e, to: rec.e + 1, entomb_set: s.ok, act: s.ok ? s.act : null, growth: grown === false ? null : ENT_GROW, lost: rec.eld0.slice(4).filter(Boolean) }, 200];
  }
  return [{ ok: false, message: 'Lệnh không hợp lệ.' }, 400];
}
// tìm toạ độ { x, y, z } trong dữ liệu trả về (khác nhau tuỳ bản API): { x, y } / { position: {...} } / [x, y, z]
function findPos(o, depth) {
  depth = depth || 0; if (!o || typeof o !== 'object' || depth > 3) return null;
  const num = (v) => (typeof v === 'number' && isFinite(v)) ? v : (typeof v === 'string' && v.trim() !== '' && isFinite(Number(v)) ? Number(v) : null);
  if (Array.isArray(o)) return o.length >= 2 && num(o[0]) !== null && num(o[1]) !== null ? { x: num(o[0]), y: num(o[1]), z: o.length > 2 ? num(o[2]) : null } : null;
  const x = num(o.x !== undefined ? o.x : o.X), y = num(o.y !== undefined ? o.y : o.Y);
  if (x !== null && y !== null) return { x, y, z: num(o.z !== undefined ? o.z : o.Z) };
  for (const k of POS_KEYS) if (o[k] != null) { const p = findPos(o[k], depth + 1); if (p) return p; }
  return null;
}
const POS_KEYS = ['data', 'position', 'pos', 'location', 'loc', 'coords', 'coordinates', 'parked_position', 'park_position', 'parked_location', 'park_location', 'parked_at_position', 'stored_position', 'stored_location'];
const PARK_KEYS = POS_KEYS.slice(1); // trong một con của Kho: chỉ xem các trường tên kiểu vị trí

async function position(env, pl) {
  const wait = throttle('pos:' + pl.s, 1500);
  if (wait) return [{ ok: false, code: 'too_soon', retry_in: wait }, 429];
  // 10/12 (c): VỊ TRÍ lấy từ RCON máy chủ mình (mới nhất, 2 giây); HƯỚNG MẶT (yaw) lấy từ IslePilot kèm "tuổi" của dữ liệu
  // (IslePilot cập nhật vị trí theo nhịp plugin → có thể cũ vài giây; app dùng tuổi này để bù độ trễ).
  const ipP = env.ISLEPILOT_API_KEY ? ipPlayers(env).then((a) => ipFind(a, pl.s)).catch(() => null) : Promise.resolve(null);
  let rc = null, rcLine = '';
  if (RCON_LIVE && env.RCON_PASS) {
    try {
      const t = await pdShared(env);
      const line = String(t || '').split(/\r?\n/).find((l) => l.indexOf(String(pl.s)) >= 0);
      rcLine = line || '';
      const m = line && line.match(/Location:\s*X=(-?[\d.]+)\s+Y=(-?[\d.]+)\s+Z=(-?[\d.]+)/);
      if (m) rc = { x: +m[1], y: +m[2], z: +m[3], age: Math.max(0, Date.now() - (pdS.at || Date.now())) };
    } catch (e) {}
  }
  const P = await ipP, q = P && (P.position || P.location);
  const ip = q && isFinite(Number(q.x)) && isFinite(Number(q.y)) ? { x: +q.x, y: +q.y, yaw: isFinite(Number(q.yaw)) && q.yaw !== null ? +q.yaw : null, age: P.lastSeenAt ? Math.max(0, Date.now() - Date.parse(P.lastSeenAt)) : null } : null;
  const st = dinoStats(rcLine, P); // 10/12 (z14): chỉ số cho bảng trong game — cùng dữ liệu đã lấy, không hỏi thêm
  if (rc) return [{ ok: true, x: rc.x, y: rc.y, z: rc.z, age: rc.age, yaw: ip ? ip.yaw : null, yawAge: ip ? ip.age : null, ipx: ip ? ip.x : null, ipy: ip ? ip.y : null, src: 'rcon', st }, 200];
  if (ip) return [{ ok: true, x: ip.x, y: ip.y, z: isFinite(Number(q.z)) ? +q.z : null, age: ip.age, yaw: ip.yaw, yawAge: ip.age, src: 'islepilot', st }, 200];
  if (RCON_LIVE && env.RCON_PASS) return [{ ok: false, code: 'no_dino', message: 'Không thấy khủng long trong game.' }, 404];
  const r = await api(env, 'GET', '/dino/' + String(pl.s) + '/position');
  if (r.status === 401 || r.status === 403) return [{ ok: false, code: 'no_scope', message: 'Khoá API của Trạm chưa có quyền location:read.' }, 403];
  if (r.status === 404) return [{ ok: false, code: 'no_dino', message: 'Không thấy khủng long trong game.' }, 404];
  if (r.status >= 300) return [{ ok: false, message: errMsg(r) }, 502];
  const p = findPos(r.data);
  if (!p) return [{ ok: false, code: 'no_pos', message: 'Server không trả vị trí.' }, 502];
  return [{ ok: true, x: p.x, y: p.y, z: p.z }, 200];
}

// Xoá vĩnh viễn 1 con trong Kho của chính người chơi (kiểm tra con đó đúng là của Steam ID trong mã)
async function delDino(env, pl, b) {
  const id = String((b && b.dino_id) || '').slice(0, 80);
  if (!id) return [{ ok: false, message: 'Thiếu mã khủng long.' }, 400];
  const wait = throttle('del:' + pl.s, 8e3);
  if (wait) return [{ ok: false, code: 'too_soon', retry_in: wait }, 429];
  if (env.ISLEPILOT_API_KEY) return ipDel(env, String(pl.s), id); // z47: kho ở máy chủ mới
  const g = await api(env, 'GET', '/garage/' + String(pl.s));
  if (g.status >= 300) return [{ ok: false, message: errMsg(g) }, 502];
  const row = ((g.data && g.data.data) || []).find((x) => x && String(x.dino_id) === id);
  if (!row) return [{ ok: false, code: 'not_found', message: 'Không thấy con này trong Kho của bạn.' }, 404];
  const r = await api(env, 'POST', '/actions/garage.remove', { dino_id: id, reason: 'Overlay Vietnam Ultra · người chơi tự xoá khỏi Kho' });
  if (r.status === 401 || r.status === 403) return [{ ok: false, code: 'no_scope', message: 'Khoá API của Trạm chưa có quyền xoá khủng long (garage:act).' }, 403];
  if (r.status >= 300) return [{ ok: false, message: errMsg(r) }, 502];
  return [{ ok: true, dino_id: id, state: (r.data && r.data.state) || 'queued' }, 200];
}

async function garage(env, pl) {
  const wait = throttle('gar:' + pl.s, 10e3);
  if (wait) return [{ ok: false, code: 'too_soon', retry_in: wait }, 429];
  const g = await api(env, 'GET', '/garage/' + String(pl.s));
  if (g.status >= 300) return [{ ok: false, message: errMsg(g) }, 502];
  const rows = ((g.data && g.data.data) || []).map((x) => {
    let pos = null; for (const k of PARK_KEYS) if (x && x[k] != null) { pos = findPos(x[k], 1); if (pos) break; }
    return { dino_id: x.dino_id, species: x.species, growth_percent: x.growth_percent, mutations: ownOf(x.mutations), pos };
  });
  return [{ ok: true, rows }, 200];
}

// ===== Lưu & phục hồi khi lấy khủng long ra khỏi Kho (đột biến + % trưởng thành) =====
// Trước khi lấy ra: app gửi /v1/snap {dino_id} → Trạm đọc con đó TRONG KHO (dữ liệu của Synstack, không tin số app gửi) và lưu lại.
// Sau khi lấy ra: app gọi /v1/restore → Trạm so con đang chơi với bản đã lưu; bị mất đột biến / tụt % → tự cài lại (miễn phí, 1 lần).
const SNAP_TTL = 10 * 60e3; // chỉ phục hồi trong 10 phút sau khi lấy ra
const snapMem = new Map();
const pctOf = (v) => { v = Number(v); return !isFinite(v) ? NaN : v <= 1.0001 ? v * 100 : v; };
const spKeyT = (s) => String(s || '').toLowerCase().replace(/^bp_|_c$/g, '').replace(/[^a-z]/g, '');
function mutGroups(m) {
  const g = (a) => (Array.isArray(a) ? a : []).map(nameOf);
  if (Array.isArray(m)) return { own: g(m), parent: [], elder: [] };
  if (m && typeof m === 'object') return { own: g(m.own), parent: g(m.parent || m.parents), elder: g(m.elder || m.elders), full: true };
  return null;
}
async function snapGet(env, sid) {
  const m = snapMem.get(sid); if (m) return m;
  if (!env.KV) return null;
  try { return await env.KV.get('snap:' + sid, 'json'); } catch (e) { return null; }
}
async function snapPut(env, sid, v) {
  if (v) snapMem.set(sid, v); else snapMem.delete(sid);
  if (!env.KV) return;
  try { if (v) await env.KV.put('snap:' + sid, JSON.stringify(v), { expirationTtl: 7200 }); else await env.KV.delete('snap:' + sid); } catch (e) {}
}
async function garageAll(env, sid) {
  let rows = [], cursor = null;
  for (let i = 0; i < 4; i++) {
    const g = await api(env, 'GET', '/garage/' + sid + (cursor ? '?cursor=' + encodeURIComponent(cursor) : ''));
    if (g.status >= 300) return null;
    rows = rows.concat((g.data && g.data.data) || []);
    cursor = g.data && g.data.next_cursor; if (!cursor) break;
  }
  return rows;
}
async function snap(env, pl, b) {
  const sid = String(pl.s), id = String(b.dino_id || '');
  if (!id || id.length > 80) return [{ ok: false, message: 'Thiếu mã khủng long.' }, 400];
  const wait = throttle('snap:' + sid, 3e3);
  if (wait) return [{ ok: false, code: 'too_soon', retry_in: wait }, 429];
  const rows = await garageAll(env, sid);
  if (!rows) return [{ ok: false, message: 'Không đọc được Kho.' }, 502];
  const row = rows.find((x) => x && String(x.dino_id) === id);
  if (!row) return [{ ok: false, code: 'not_found', message: 'Không thấy con này trong Kho.' }, 404];
  const v = { dino_id: id, species: String(row.species || ''), growth: Math.round(pctOf(row.growth_percent) * 10) / 10, muts: mutGroups(row.mutations), at: Date.now() };
  await snapPut(env, sid, v);
  return [{ ok: true, saved: { species: v.species, growth: v.growth, own: v.muts ? v.muts.own.filter(Boolean) : [] } }, 200];
}
async function restore(env, pl) {
  const sid = String(pl.s), s = await snapGet(env, sid);
  if (!s) return [{ ok: true, code: 'none' }, 200];
  if (Date.now() - s.at > SNAP_TTL) { await snapPut(env, sid, null); return [{ ok: true, code: 'expired' }, 200]; }
  const wait = throttle('rst:' + sid, 5e3);
  if (wait) return [{ ok: true, code: 'wait', retry_in: wait }, 200];
  const rows = await garageAll(env, sid);
  if (rows && rows.some((x) => x && String(x.dino_id) === s.dino_id)) return [{ ok: true, code: 'wait', why: 'still_in_vault' }, 200];
  // chống lợi dụng: đã chết (bảng hạ gục trong console) sau lúc lưu → con đang chơi là con mới, không phục hồi
  try {
    await kfFresh(env);
    const died = kfMem.rows.find((x) => x && x.victim_sid === sid && x.at && x.at >= Math.floor(s.at / 1000) - 60);
    if (died) { await snapPut(env, sid, null); return [{ ok: true, code: 'cancel', why: 'died', message: 'Khủng long đã chết sau khi lấy ra — không phục hồi.' }, 200]; }
  } catch (e) {}
  // con đang chơi
  let sp = '', gr = NaN, lm = null, fz = null;
  const r = await api(env, 'GET', '/dino/' + sid);
  if (r.status < 300 && r.data) {
    const d = (r.data.data && typeof r.data.data === 'object' && !Array.isArray(r.data.data)) ? r.data.data : r.data;
    sp = String(d.species || d.class || d.dino || d.species_class || ''); gr = pctOf(d.growth_percent != null ? d.growth_percent : d.growth); lm = mutGroups(d.mutations);
    for (const k of ['frozen', 'growth_frozen', 'growth_paused', 'paused', 'growth_freeze', 'freeze']) if (d[k] != null) { fz = d[k] === true || d[k] === 1 || d[k] === 'true'; break; } // 8/12: con đã tạm dừng tăng trưởng chưa
  }
  if (!sp || !isFinite(gr)) { try { const L = await rconLive(env, sid); if (L) { sp = sp || L.species; if (!isFinite(gr)) gr = Number(L.growth); } } catch (e) {} }
  if (!sp) return [{ ok: true, code: 'wait', why: 'no_dino' }, 200];
  if (spKeyT(sp) !== spKeyT(s.species)) return [{ ok: true, code: 'wait', why: 'other_species', species: sp }, 200];
  const fixed = {};
  // % trưởng thành: chỉ kéo LÊN lại đúng mức đã lưu (không bao giờ cao hơn lúc cất kho)
  if (isFinite(s.growth) && s.growth >= 5 && isFinite(gr) && gr < s.growth - 1) {
    const g = Math.min(100, Math.max(5, Math.round(s.growth)));
    const a = await api(env, 'POST', '/actions/dino.growth', { steam_id: sid, growth: g, reason: 'Overlay Vietnam Ultra · phục hồi % sau khi lấy khỏi Kho' });
    fixed.growth = a.status < 300 ? { from: Math.round(gr * 10) / 10, to: g } : { error: errMsg(a) };
  }
  // đột biến: con đang chơi thiếu đột biến đã lưu (hoặc không đọc được) → cài lại đúng bộ đã lưu
  const want = s.muts && s.muts.own.filter(Boolean);
  if (want && want.length) {
    const have = lm ? lm.own.map((x) => x.toLowerCase()) : null;
    const lost = have ? want.filter((x) => !have.includes(x.toLowerCase())) : want;
    if (lost.length) {
      const pad = (a, n) => { a = (a || []).slice(0, n); while (a.length < n) a.push(null); return a.map((x) => x || null); };
      const body = { steam_id: sid, own: pad(s.muts.own, 4), reason: 'Overlay Vietnam Ultra · phục hồi đột biến sau khi lấy khỏi Kho' };
      if (s.muts.full) { body.parent = pad(s.muts.parent, 4); body.elder = pad(s.muts.elder, 8); } // chỉ gửi nhóm đã biết, không xoá nhầm đột biến cha mẹ / tổ tiên
      const a = await api(env, 'POST', '/actions/dino.mutations', body);
      fixed.muts = a.status < 300 ? { lost } : { lost, error: errMsg(a) };
    }
  }
  await snapPut(env, sid, null);
  if (fixed.growth || fixed.muts) await paidAdd(env, sid, { k: 'restore', w: 'phục hồi sau khi lấy khỏi Kho: ' + s.species, f: 0, r: JSON.stringify(fixed).slice(0, 180) });
  return [{ ok: true, code: 'done', species: s.species, saved: { growth: s.growth, own: want || [] }, now: { growth: isFinite(gr) ? Math.round(gr * 10) / 10 : null }, fixed }, 200];
}

// ===== Lưu & phục hồi khi CẤT vào Kho =====
// Trước khi cất: /v1/psnap → Trạm đọc con ĐANG CHƠI (Synstack) + danh sách Kho hiện có và lưu lại.
// Sau khi cất: /v1/pfix → tìm con mới vào Kho (mã chưa có lúc lưu, cùng loài); tụt % / mất đột biến → sửa thẳng bản ghi trong Kho.
const PSNAP_TTL = 10 * 60e3;
async function liveDino(env, sid) {
  if (env.ISLEPILOT_API_KEY) return ipLiveDino(env, sid); // 13/12: web cũ (Synstack) đã tắt → đọc từ IslePilot
  let sp = '', gr = NaN, lm = null, fz = null; // 8/12: sửa lỗi "fz is not defined" (thiếu khai báo → hàm luôn lỗi khi đọc được khủng long)
  const r = await api(env, 'GET', '/dino/' + sid);
  if (r.status < 300 && r.data) {
    const d = (r.data.data && typeof r.data.data === 'object' && !Array.isArray(r.data.data)) ? r.data.data : r.data;
    sp = String(d.species || d.class || d.dino || d.species_class || ''); gr = pctOf(d.growth_percent != null ? d.growth_percent : d.growth); lm = mutGroups(d.mutations);
    for (const k of ['frozen', 'growth_frozen', 'growth_paused', 'paused', 'growth_freeze', 'freeze']) if (d[k] != null) { fz = d[k] === true || d[k] === 1 || d[k] === 'true'; break; }
  }
  if (!sp || !isFinite(gr)) { try { const L = await rconLive(env, sid); if (L) { sp = sp || L.species; if (!isFinite(gr)) gr = Number(L.growth); } } catch (e) {} }
  return sp ? { species: sp, growth: gr, muts: lm, frozen: fz } : null;
}
// 13/12: con đang chơi theo IslePilot — loài, % trưởng thành (danh sách online chung, không tốn thêm), đột biến (hỏi riêng, nhớ 60 giây),
// đã dừng tăng trưởng chưa (nếu máy chủ có báo). muts = { own: 4 ô chính, parent, elder } — ô cha mẹ / tổ tiên chỉ có nếu máy chủ trả.
async function ipLiveDino(env, sid, noMut) {
  const P = await ipPlayerNow(env, sid); if (!P) return null;
  const d = P.dino && typeof P.dino === 'object' ? Object.assign({}, P, P.dino) : P;
  const sp = ipSp(ipPick(d, ['species', 'class', 'dino'])), gr = ipGr(ipPick(d, ['growth', 'growthPercent']));
  if (!sp) return null;
  let fz = null; for (const k of Object.keys(d)) if (/frozen|growth_?paused|growthPaused/i.test(k) && typeof d[k] !== 'object') { fz = d[k] === true || d[k] === 1 || d[k] === 'true'; break; }
  let muts = null, pr = ipPick(d, ['isPrimeElder', 'primeElder', 'isPrime']); // 16/12: cờ Prime (để khôi phục khi chết trả lại Prime)
  if (!noMut) {
    try {
      const r = await ipGetC(env, '/players/' + sid, 120e3, 300e3), Q = r && r.data && (r.data.data || r.data.player || r.data);
      if (pr == null && Q) pr = ipPick(Q, ['dino.isPrimeElder', 'isPrimeElder', 'dino.primeElder', 'dino.isPrime']);
      const ms = Q && ((Q.dino && Q.dino.mutationSlots) || Q.mutationSlots);
      const nm = (a) => (Array.isArray(a) ? a : []).map((x) => { const t = String(x && typeof x === 'object' ? (x.name || x.key || '') : x || '').trim(); return t && !/^none$/i.test(t) ? t : null; });
      if (ms && Array.isArray(ms.active)) {
        const own = nm(ms.active).slice(0, 4); while (own.length < 4) own.push(null);
        muts = { own, parent: nm(ms.inherited || ms.parent || ms.parents).slice(0, 4), elder: nm(ms.elder || ms.elders || ms.ancestral || ms.ancestors || [].concat(ms.elderA || [], ms.elderB || [])).slice(0, 8) }; // 13/12: máy chủ trả parent + elderA + elderB
        if (fz == null && Q.dino) for (const k of Object.keys(Q.dino)) if (/frozen|growth_?paused|growthPaused/i.test(k) && typeof Q.dino[k] !== 'object') { fz = Q.dino[k] === true || Q.dino[k] === 1; break; }
      }
    } catch (e) {}
  }
  return { species: sp, growth: gr == null ? NaN : Math.round(gr * 10) / 10, muts, frozen: fz, prime: pr == null ? null : (pr === true || pr === 1 || pr === 'true') };
}
async function psnap(env, pl) {
  const sid = String(pl.s);
  const wait = throttle('psnap:' + sid, 3e3);
  if (wait) return [{ ok: false, code: 'too_soon', retry_in: wait }, 429];
  const L = await liveDino(env, sid);
  if (!L) return [{ ok: false, code: 'no_dino', message: 'Không thấy khủng long trong game.' }, 404];
  const rows = (await garageAll(env, sid)) || [];
  const v = { species: L.species, growth: isFinite(L.growth) ? Math.round(L.growth * 10) / 10 : null, muts: L.muts, ids: rows.map((x) => String(x && x.dino_id)).slice(0, 300), at: Date.now() };
  snapMem.set('p:' + sid, v);
  if (env.KV) { try { await env.KV.put('psnap:' + sid, JSON.stringify(v), { expirationTtl: 3600 }); } catch (e) {} }
  return [{ ok: true, saved: { species: v.species, growth: v.growth, own: v.muts ? v.muts.own.filter(Boolean) : null } }, 200];
}
async function pfix(env, pl) {
  const sid = String(pl.s);
  let s = snapMem.get('p:' + sid);
  if (!s && env.KV) { try { s = await env.KV.get('psnap:' + sid, 'json'); } catch (e) {} }
  const drop = async () => { snapMem.delete('p:' + sid); if (env.KV) { try { await env.KV.delete('psnap:' + sid); } catch (e) {} } };
  if (!s) return [{ ok: true, code: 'none' }, 200];
  if (Date.now() - s.at > PSNAP_TTL) { await drop(); return [{ ok: true, code: 'expired' }, 200]; }
  const wait = throttle('pfix:' + sid, 5e3);
  if (wait) return [{ ok: true, code: 'wait', retry_in: wait }, 200];
  const rows = await garageAll(env, sid);
  if (!rows) return [{ ok: true, code: 'wait', why: 'garage' }, 200];
  const had = new Set(s.ids || []);
  const row = rows.find((x) => x && !had.has(String(x.dino_id)) && spKeyT(x.species) === spKeyT(s.species));
  if (!row) return [{ ok: true, code: 'wait', why: 'not_in_vault' }, 200];
  const id = String(row.dino_id), fixed = {}, changes = {};
  const rg = pctOf(row.growth_percent);
  if (isFinite(s.growth) && s.growth >= 5 && isFinite(rg) && rg < s.growth - 1) {
    const raw = Number(row.growth_percent), frac = isFinite(raw) && raw <= 1.0001;
    changes.growth_percent = frac ? Math.round(s.growth * 10) / 1000 : Math.round(s.growth * 10) / 10;
    fixed.growth = { from: Math.round(rg * 10) / 10, to: s.growth };
  }
  const want = s.muts && s.muts.own.filter(Boolean);
  if (want && want.length) {
    const have = ownOf(row.mutations).map((x) => x.toLowerCase());
    const lost = want.filter((x) => !have.includes(x.toLowerCase()));
    if (lost.length) { const own = s.muts.own.slice(0, 4); while (own.length < 4) own.push(null); changes.mutations = own.map((x) => x || null); fixed.muts = { lost }; }
  }
  await drop();
  if (!Object.keys(changes).length) return [{ ok: true, code: 'done', species: s.species, dino_id: id, fixed }, 200];
  const a = await api(env, 'POST', '/actions/garage.edit', { dino_id: id, changes, reason: 'Overlay Vietnam Ultra · phục hồi sau khi cất vào Kho' });
  if (a.status >= 300) { fixed.error = errMsg(a); }
  else { const res = await actionResult(env, a.data && a.data.id); if (res.startsWith('fail')) fixed.error = res.slice(5); }
  await paidAdd(env, sid, { k: 'pfix', w: 'phục hồi sau khi cất Kho: ' + s.species, f: 0, r: JSON.stringify(fixed).slice(0, 180) });
  return [{ ok: true, code: 'done', species: s.species, dino_id: id, fixed }, 200];
}

// ===== Canh Kho (lấy ra / cất vào ở BẤT KỲ đâu: app hay trang web) =====
// App gọi /v1/guard mỗi ~30 giây khi đang trong game. Trạm nhớ Kho + con đang chơi của lần trước:
//  - con biến khỏi Kho (lấy ra) → giữ bản cũ 10 phút; con đang chơi đúng loài mà tụt % / mất đột biến → cài lại (huỷ nếu đã chết)
//  - con mới vào Kho (cất)      → so với con đang chơi lần trước; bản ghi trong Kho tụt % / mất đột biến → sửa bản ghi
const slim = (x) => ({ species: String(x.species || ''), growth: Math.round(pctOf(x.growth_percent) * 10) / 10, muts: mutGroups(x.mutations), raw: x.growth_percent });
async function guard(env, pl) {
  const sid = String(pl.s);
  const wait = throttle('guard:' + sid, 20e3);
  if (wait) return [{ ok: true, code: 'wait', retry_in: wait }, 200];
  if (!env.KV) return [{ ok: false, message: 'Trạm chưa có KV.' }, 503];
  let st = null; try { st = await env.KV.get('g:' + sid, 'json'); } catch (e) {}
  const rows = await garageAll(env, sid);
  if (!rows) return [{ ok: false, message: 'Không đọc được Kho.' }, 502];
  const L = await liveDino(env, sid).catch(() => null);
  const now = Date.now(), cur = {}, out = { ok: true, events: [] };
  for (const x of rows) if (x && x.dino_id != null) cur[String(x.dino_id)] = slim(x);
  const nst = { rows: cur, live: L && isFinite(L.growth) ? { species: L.species, growth: Math.round(L.growth * 10) / 10, muts: L.muts, at: now } : (st && st.live && now - st.live.at < 180e3 ? st.live : null), pend: st && st.pend && now - st.pend.at < 10 * 60e3 ? st.pend : null };
  if (st && st.rows) {
    const gone = Object.keys(st.rows).filter((id) => !cur[id]), added = Object.keys(cur).filter((id) => !st.rows[id]);
    if (gone.length) {
      const id = gone[gone.length - 1];
      // chỉ tính là LẤY RA: con bị tặng / xoá / thả / bán khỏi Kho thì không phục hồi (tránh nhân bản khủng long)
      let how = '';
      try {
        const h = await api(env, 'GET', '/garage/' + sid + '/history');
        const list = (h.data && (h.data.data || h.data.rows || h.data.history)) || [];
        const ev = (Array.isArray(list) ? list : []).find((e) => JSON.stringify(e).indexOf(id) >= 0);
        how = ev ? JSON.stringify(ev).toLowerCase() : '';
      } catch (e) {}
      const bad = /gift|remov|delet|releas|sold|sell|export|transfer|trade|tặng|xoá|xóa/.test(how) || (how && !/redeem|take|claim|spawn|lấy/.test(how));
      if (!bad) nst.pend = Object.assign({ id, at: now }, st.rows[id]);
      else out.events.push({ kind: 'gone', species: st.rows[id].species });
    }
    // CẤT VÀO: so bản ghi mới trong Kho với con đang chơi lần trước
    for (const id of added) {
      const r = cur[id], lv = st.live;
      if (!lv || spKeyT(lv.species) !== spKeyT(r.species) || now - lv.at > 180e3) continue;
      const changes = {}, fixed = {};
      if (isFinite(lv.growth) && lv.growth >= 5 && isFinite(r.growth) && r.growth < lv.growth - 1) {
        const frac = isFinite(Number(r.raw)) && Number(r.raw) <= 1.0001;
        changes.growth_percent = frac ? Math.round(lv.growth * 10) / 1000 : lv.growth; fixed.growth = { from: r.growth, to: lv.growth };
      }
      const want = lv.muts && lv.muts.own.filter(Boolean);
      if (want && want.length) {
        const have = r.muts ? r.muts.own.map((x) => x.toLowerCase()) : [];
        const lost = want.filter((x) => !have.includes(x.toLowerCase()));
        if (lost.length) { const own = lv.muts.own.slice(0, 4); while (own.length < 4) own.push(null); changes.mutations = own.map((x) => x || null); fixed.muts = { lost }; }
      }
      if (Object.keys(changes).length) {
        const a = await api(env, 'POST', '/actions/garage.edit', { dino_id: id, changes, reason: 'Overlay Vietnam Ultra · phục hồi sau khi cất vào Kho' });
        if (a.status >= 300) fixed.error = errMsg(a);
        await paidAdd(env, sid, { k: 'gpark', w: 'canh Kho · cất: ' + r.species, f: 0, r: JSON.stringify(fixed).slice(0, 180) });
      }
      out.events.push({ kind: 'park', species: r.species, fixed });
    }
  }
  // LẤY RA: con đang chơi đúng loài với con vừa rời Kho
  const p = nst.pend;
  if (p && L && spKeyT(L.species) === spKeyT(p.species)) {
    let died = false;
    try { await kfFresh(env); died = !!kfMem.rows.find((x) => x && x.victim_sid === sid && x.at && x.at >= Math.floor(p.at / 1000) - 60); } catch (e) {}
    const fixed = {};
    if (!died) {
      if (isFinite(p.growth) && p.growth >= 5 && isFinite(L.growth) && L.growth < p.growth - 1) {
        const g = Math.min(100, Math.max(5, Math.round(p.growth)));
        const a = await api(env, 'POST', '/actions/dino.growth', { steam_id: sid, growth: g, reason: 'Overlay Vietnam Ultra · phục hồi % sau khi lấy khỏi Kho' });
        fixed.growth = a.status < 300 ? { from: Math.round(L.growth * 10) / 10, to: g } : { error: errMsg(a) };
      }
      const want = p.muts && p.muts.own.filter(Boolean);
      if (want && want.length) {
        const have = L.muts ? L.muts.own.map((x) => x.toLowerCase()) : null;
        const lost = have ? want.filter((x) => !have.includes(x.toLowerCase())) : want;
        if (lost.length) {
          const pad = (a, n) => { a = (a || []).slice(0, n); while (a.length < n) a.push(null); return a.map((x) => x || null); };
          const body = { steam_id: sid, own: pad(p.muts.own, 4), reason: 'Overlay Vietnam Ultra · phục hồi đột biến sau khi lấy khỏi Kho' };
          if (p.muts.full) { body.parent = pad(p.muts.parent, 4); body.elder = pad(p.muts.elder, 8); }
          const a = await api(env, 'POST', '/actions/dino.mutations', body);
          fixed.muts = a.status < 300 ? { lost } : { lost, error: errMsg(a) };
        }
      }
      if (fixed.growth || fixed.muts) await paidAdd(env, sid, { k: 'gredeem', w: 'canh Kho · lấy ra: ' + p.species, f: 0, r: JSON.stringify(fixed).slice(0, 180) });
    }
    out.events.push({ kind: 'redeem', species: p.species, died, fixed });
    nst.pend = null;
    // nếu app đã gửi /v1/snap cho đúng con này thì bỏ luôn (tránh sửa 2 lần)
    try { const s2 = await snapGet(env, sid); if (s2 && String(s2.dino_id) === String(p.id)) await snapPut(env, sid, null); } catch (e) {}
  }
  try { await env.KV.put('g:' + sid, JSON.stringify(nst), { expirationTtl: 6 * 3600 }); } catch (e) {}
  return [out, 200];
}

// ===== Chế độ ăn của từng loài (Synstack /species) =====
const foodMem = new Map();
const spNorm = (s) => String(s || '').toLowerCase().replace(/^bp_|_c$/g, '').replace(/[^a-z]/g, '');
async function speciesFoods(env, sp) {
  const k = spNorm(sp);
  if (!k || k.length > 40) return [{ ok: false, message: 'Thiếu tên loài.' }, 400];
  const c = foodMem.get(k); if (c && Date.now() - c.at < 6 * 3600e3) return [c.v, 200];
  if (env.KV) { try { const v = await env.KV.get('foods:' + k, 'json'); if (v && v.at && Date.now() - v.at < 6 * 3600e3) { foodMem.set(k, { at: v.at, v: v.v }); return [v.v, 200]; } } catch (e) {} }
  let id = sp;
  const L = await api(env, 'GET', '/species');
  const rows = (L.data && (L.data.data || L.data.species)) || [];
  const hit = (Array.isArray(rows) ? rows : []).find((x) => x && [x.id, x.name, x.class, x.species].some((y) => spNorm(y) === k || (spNorm(y) && (spNorm(y).startsWith(k) || k.startsWith(spNorm(y))))));
  if (hit) id = hit.id || hit.name || sp;
  const r = await api(env, 'GET', '/species/' + encodeURIComponent(id));
  if (r.status >= 300 || !r.data) return [{ ok: false, message: errMsg(r) }, r.status === 404 ? 404 : 502];
  const d = (r.data.data && typeof r.data.data === 'object' && !Array.isArray(r.data.data)) ? r.data.data : r.data;
  const foods = (Array.isArray(d.foods) ? d.foods : []).map((x) => (x && typeof x === 'object' ? (x.id || x.key || x.name || '') : String(x || ''))).filter(Boolean).slice(0, 30);
  const v = { ok: true, species: String(d.id || id), diet: String(d.diet || (hit && hit.diet) || '').toLowerCase(), foods };
  foodMem.set(k, { at: Date.now(), v });
  if (env.KV) { try { await env.KV.put('foods:' + k, JSON.stringify({ at: Date.now(), v }), { expirationTtl: 86400 }); } catch (e) {} }
  return [v, 200];
}

async function mut(env, pl, b) {
  const sid = String(pl.s);
  const plan = (Array.isArray(b.plan) ? b.plan : []).map(nameOf).filter(Boolean).slice(0, 4);
  if (!plan.length) return [{ ok: false, message: 'Chưa chọn đột biến.' }, 400];
  const wait = throttle('mut:' + sid, 15e3);
  if (wait) return [{ ok: false, code: 'too_soon', retry_in: wait, message: 'Thử lại sau ' + wait + ' giây.' }, 429];
  // Tìm con trong Kho: đúng mã → hoặc cùng loài + % trưởng thành gần nhất
  let rows = [], cursor = null;
  for (let i = 0; i < 4; i++) {
    const g = await api(env, 'GET', '/garage/' + sid + (cursor ? '?cursor=' + encodeURIComponent(cursor) : ''));
    if (g.status >= 300) return [{ ok: false, message: 'Không đọc được Kho: ' + errMsg(g) }, 502];
    rows = rows.concat((g.data && g.data.data) || []);
    cursor = g.data && g.data.next_cursor;
    if (!cursor) break;
  }
  const pct = (v) => { v = Number(v); return !isFinite(v) ? NaN : v <= 1.0001 ? v * 100 : v; };
  const sp = String(b.species || '').toLowerCase().replace(/^bp_|_c$/g, ''), gr = pct(b.growth);
  let row = rows.find((x) => x && b.dino_id && String(x.dino_id) === String(b.dino_id));
  if (!row) {
    const near = rows.filter((x) => x && String(x.species || '').toLowerCase().replace(/^bp_|_c$/g, '') === sp && (!isFinite(gr) || Math.abs(pct(x.growth_percent) - gr) <= 1.5));
    near.sort((a, c) => ownOf(a.mutations).filter(Boolean).length - ownOf(c.mutations).filter(Boolean).length);
    row = near[0];
  }
  if (!row) return [{ ok: false, code: 'not_found', message: 'Không thấy con ' + (b.species || '') + ' trong Kho.' }, 404];
  const own = ownOf(row.mutations).slice(0, 4);
  while (own.length < 4) own.push('');
  const low = own.map((x) => x.toLowerCase()), added = [];
  for (const n of plan) {
    if (low.includes(n.toLowerCase())) continue;
    const i = own.indexOf('');
    if (i < 0) break;
    own[i] = n; low[i] = n.toLowerCase(); added.push(n);
  }
  if (!added.length) return [{ ok: true, added: [], dino_id: row.dino_id, message: 'Không còn ô trống hoặc đã có đủ.' }, 200];
  const r = await api(env, 'POST', '/actions/garage.edit', { dino_id: String(row.dino_id), changes: { mutations: own.map((x) => x || null) }, reason: 'Overlay Vietnam Ultra · tự cộng đột biến' });
  if (r.status >= 300) { last.delete('mut:' + sid); return [{ ok: false, message: errMsg(r) }, 502]; }
  return [{ ok: true, added, dino_id: row.dino_id, state: r.data && r.data.state }, 200];
}


// ---------- Bảng tin hạ gục đọc thẳng từ console máy chủ game (panel XGamingServer / Pterodactyl) ----------
// Khoá PTERO_KEY (secret) là khoá của TÀI KHOẢN PHỤ chỉ có quyền Websocket → Connect: chỉ xem console, không điều khiển được máy chủ.
const PANEL = 'https://panel.xgamingserver.com';
const PSRV = '73140fc7';
let wsTok = null;            // { token, socket, exp }
let kfMem = { rows: [], raw: [], at: 0, err: '', chars: {}, joins: [], jraw: [] };
let rsMem = { at: 0, v: null };
let kfBusy = null;
async function wsToken(env, force) {
  if (!force && wsTok && wsTok.exp > Date.now()) return wsTok;
  const r = await fetch(PANEL + '/api/client/servers/' + PSRV + '/websocket', { headers: { Authorization: 'Bearer ' + env.PTERO_KEY, Accept: 'application/json' } });
  if (!r.ok) throw new Error('panel ' + r.status);
  const d = (await r.json()).data || {};
  wsTok = { token: d.token, socket: d.socket, exp: Date.now() + 8 * 60e3 };
  return wsTok;
}
function consoleLines(env) {
  return new Promise(async (resolve, reject) => {
    let t;
    try { t = await wsToken(env); } catch (e) { return reject(e); }
    let resp;
    try { resp = await fetch(t.socket.replace(/^wss:/, 'https:').replace(/^ws:/, 'http:'), { headers: { Upgrade: 'websocket', Origin: PANEL } }); } catch (e) { wsTok = null; return reject(e); }
    const ws = resp.webSocket;
    if (!ws) { wsTok = null; return reject(new Error('ws ' + resp.status)); }
    ws.accept();
    const lines = []; let done = false, quiet = 0;
    const fin = () => { if (done) return; done = true; clearTimeout(quiet); clearTimeout(hard); try { ws.close(1000); } catch (e) {} resolve(lines); };
    const hard = setTimeout(fin, 2500);
    ws.addEventListener('message', (ev) => {
      let m; try { m = JSON.parse(ev.data); } catch (e) { return; }
      if (m.event === 'auth success') ws.send(JSON.stringify({ event: 'send logs', args: [null] }));
      else if (m.event === 'console output') { for (const a of m.args || []) for (const l of String(a).split('\n')) lines.push(l); clearTimeout(quiet); quiet = setTimeout(fin, 350); }
      else if (m.event === 'token expired' || m.event === 'jwt error') { wsTok = null; fin(); }
    });
    ws.addEventListener('close', fin);
    ws.addEventListener('error', fin);
    ws.send(JSON.stringify({ event: 'auth', args: [t.token] }));
  });
}
const kfClean = (s) => String(s || '').replace(/^BP_|_C$/g, '').trim();
const kfG = (v) => { const n = Number(v); return isFinite(n) ? Math.round(n <= 1.0001 ? n * 100 : n) : null; };
// [2026.12.03-16.38.02] → giây (giờ máy chủ = UTC)
const kfTs = (s) => { const m = /(\d{4})\.(\d\d)\.(\d\d)-(\d\d)\.(\d\d)\.(\d\d)/.exec(s || ''); return m ? Math.floor(Date.UTC(+m[1], +m[2] - 1, +m[3], +m[4], +m[5], +m[6]) / 1000) : 0; };
function kfParse(line) {
  const i = line.indexOf('LogTheIsleKillData:'); if (i < 0) return null;
  const body = line.slice(i + 19).trim();
  const at = kfTs(body) || kfTs(line);
  const rest = body.replace(/^\[[^\]]*\]\s*/, '');
  // "<tên> [<steamid>] Dino: <loài>, <giới tính>, <growth>"  (tên/steamid có thể rỗng)
  const side = (s) => {
    const m = /^(.*?)\s*\[(\d*)\]\s*,?\s*Dino:\s*([^,]+),\s*(?:Gender:\s*)?([^,]+),\s*(?:Growth:\s*)?([\d.]+)/i.exec(s.trim());
    return m ? { name: m[1].replace(/,\s*$/, '').trim(), sid: m[2], sp: kfClean(m[3]), sex: m[4].trim(), g: kfG(m[5]) } : null;
  };
  const kk = /\s-\s*Killed the following player:\s*/i.exec(rest);
  if (kk) {
    const k = side(rest.slice(0, kk.index)), v = side(rest.slice(kk.index + kk[0].length));
    if (!v) return { at, raw: body };
    return { at, cause: 'pvp', teamkill: false, killer_name: k ? k.name : '', killer_known: !!(k && (k.name || k.sid)), killer_species: k ? k.sp : '', killer_growth: k ? k.g : null, killer_sid: k ? k.sid : '',
      victim_name: v.name, victim_species: v.sp, victim_growth: v.g, victim_sid: v.sid, src: 'console' };
  }
  const dm = /\s-\s*(Died from|Was killed by|Killed by)\s*(.*)$/i.exec(rest);
  const v = side(dm ? rest.slice(0, dm.index) : rest);
  if (!v) return { at, raw: body };
  return { at, cause: 'env', reason: dm ? dm[2].trim() : '', victim_name: v.name, victim_species: v.sp, victim_growth: v.g, victim_sid: v.sid, src: 'console' };
}
async function kfRefresh(env) {
  const lines = await consoleLines(env);
  const raw = lines.filter((l) => l.indexOf('LogTheIsleKillData') >= 0);
  const key = (r) => [r.at, r.victim_sid || r.victim_name, r.victim_species].join('|');
  const have = new Set(kfMem.rows.map(key));
  for (const l of raw) { const r = kfParse(l); if (r && r.victim_species !== undefined && !have.has(key(r))) { kfMem.rows.push(r); have.add(key(r)); } }
  kfMem.rows.sort((a, b) => b.at - a.at); kfMem.rows = kfMem.rows.slice(0, 40);
  // dòng nhân vật: [time] [SID], Dino: X, Gender: Y, Growth: 0.88 → biết ngay loài / % khi người chơi vào game
  for (const l of lines) {
    if (l.indexOf('LogTheIsleCharacter') >= 0) {
      const m = /\[(7656119\d{10})\],?\s*Dino:\s*([^,]+),\s*Gender:\s*([^,]+),\s*Growth:\s*([\d.]+)/i.exec(l);
      if (m) { const at = kfTs(l.slice(l.indexOf('LogTheIsleCharacter'))) || kfTs(l); const o = kfMem.chars[m[1]]; if (!o || at >= o.at) kfMem.chars[m[1]] = { at, species: kfClean(m[2]), sex: m[3].trim(), growth: kfG(m[4]) }; }
    } else if (l.indexOf('LogTheIsleJoinData') >= 0) {
      const body = l.slice(l.indexOf('LogTheIsleJoinData') + 19);
      const m = /([^\]]*?)\s*\[(7656119\d{10})\]\s*(Joined|Left)/i.exec(body.replace(/^\s*\[[^\]]*\]\s*/, ''));
      if (m) {
        const at = kfTs(body) || kfTs(l), ev = /join/i.test(m[3]) ? 'join' : 'leave';
        const d = /Dino:\s*([^,]+),\s*(?:Gender:\s*)?([^,]+),\s*(?:Growth:\s*)?([\d.]+)/i.exec(body);
        const k = at + '|' + m[2] + '|' + ev;
        if (!kfMem.joins.some((x) => x.k === k)) kfMem.joins.push({ k, at, ev, name: m[1].trim(), sid: m[2], species: d ? kfClean(d[1]) : '', growth: d ? kfG(d[3]) : null });
      } else if (!/Deleting save data/i.test(body)) { kfMem.jraw.push(body.trim().slice(0, 300)); kfMem.jraw = kfMem.jraw.slice(-10); }
    }
  }
  kfMem.joins.sort((a, b) => b.at - a.at); kfMem.joins = kfMem.joins.slice(0, 60);
  const ck = Object.keys(kfMem.chars); if (ck.length > 400) for (const k of ck.sort((a, b) => kfMem.chars[a].at - kfMem.chars[b].at).slice(0, ck.length - 300)) delete kfMem.chars[k];
  const rawSet = new Set(kfMem.raw); for (const l of raw) if (!rawSet.has(l)) kfMem.raw.push(l);
  kfMem.raw = kfMem.raw.slice(-30); kfMem.tail = lines.slice(-300); kfMem.at = Date.now(); kfMem.err = ''; kfMem.lines = lines.length;
}
// 5/12 18:05: NGỪNG đọc console máy chủ qua panel (yêu cầu chủ server — nghi gây ping cao). Bảng hạ gục dùng dữ liệu web Synstack (app tự đọc).
const KF_OFF = true; // 8/12 đợt 1: tạm tắt đọc console máy chủ
// (cũ)  // 7/12: chủ server tìm ra nguyên nhân ping cao không phải do đọc máy chủ → bật lại
async function kfFresh(env) {
  if (KF_OFF) return false;
  if (!env.PTERO_KEY) return false;
  if (Date.now() - kfMem.at > 2500) {
    if (!kfBusy) kfBusy = kfRefresh(env).catch((e) => { kfMem.err = String(e && e.message || e); kfMem.at = Date.now() - 1000; }).finally(() => { kfBusy = null; });
    await kfBusy;
  }
  return true;
}
// lịch restart (Synstack /server/restarts) — đọc lại mỗi 60 giây
async function restartInfo(env) {
  if (rsMem.v && Date.now() - rsMem.at < 60e3) { const n = rsMem.v; return { at: n.at, in_seconds: Math.max(0, Math.round(n.at - Date.now() / 1000)), times: n.times }; }
  rsMem.at = Date.now();
  try {
    const r = await api(env, 'GET', '/server/restarts'), d = r.data && (r.data.data || r.data);
    const sec = d && d.next && Number(d.next.in_seconds);
    rsMem.v = r.status < 300 && isFinite(sec) ? { at: Date.now() / 1000 + sec, times: d.times || [] } : null;
  } catch (e) { rsMem.v = null; }
  const n = rsMem.v; return n ? { at: n.at, in_seconds: Math.max(0, Math.round(n.at - Date.now() / 1000)), times: n.times } : null;
}
const kfPlayer = (r) => !!(r.victim_sid || (r.cause === 'pvp' && r.killer_sid));
// ===== 7.9.156: Giờ trong game (ước tính) — số ngày + độ dài ngày/đêm + thời gian máy chủ đã chạy =====
// ===== Giờ thật trong game: app của chủ server đọc ở bảng điều khiển Synstack (owner hub) rồi gửi lên đây (lệnh có chữ ký khoá chủ) =====
// clockLine "v1;on=1;tod=382.3;night=1;...;day=45;nl=20;ts=...;locked=0;paused=0;reason=ok" — tod 0–2400 (= 0–24 giờ), day/nl = số phút thật của ngày / đêm
const islMem = { at: 0, v: null };
function islParse(line) {
  const f = {}; String(line || '').split(';').forEach((kv) => { const i = kv.indexOf('='); if (i > 0) f[kv.slice(0, i)] = kv.slice(i + 1); });
  const n = (x) => { const v = Number(x); return x !== '' && x != null && isFinite(v) ? v : null; };
  const o = { tod: n(f.tod), ts: n(f.ts), day: n(f.day), nl: n(f.nl), locked: f.locked === '1', paused: f.paused === '1', reason: String(f.reason || '').slice(0, 20), mode: String(f.mode || '').slice(0, 20), src: String(f.src || '').slice(0, 40) };
  return o.tod == null || o.ts == null ? null : o;
}
async function islGet(env) {
  if (islMem.v && Date.now() - islMem.at < 30e3) return islMem.v;
  let v = null; if (env.KV) { try { v = await env.KV.get('isl', 'json'); } catch (e) {} }
  islMem.at = Date.now(); islMem.v = v; return v;
}
const clkMem = { at: 0, v: null };
async function gameClock(env) {
  const isl = await islGet(env).catch(() => null);
  const withIsl = (v) => Object.assign({}, v, { island: isl && Date.now() - isl.at < 12 * 3600e3 ? Object.assign({ got: Math.floor(isl.at / 1000), lock_minute: isl.lockMinute }, isl.f) : null });
  if (clkMem.v && Date.now() - clkMem.at < 60e3) return [withIsl(clkMem.v), 200];
  const pick = (o) => { const f = {}; if (o && typeof o === 'object') for (const [k, x] of Object.entries(o)) { if (/pass/i.test(k)) continue; if (/time|day|night|hour|clock|cycle|minute/i.test(k) && (typeof x !== 'object' || x === null)) f[k] = x; } return f; };
  const [R, C, S] = await Promise.all([(SYN_RCON_OFF ? Promise.resolve(null) : api(env, 'GET', '/rcon/details').catch(() => null)), api(env, 'GET', '/species/calendar').catch(() => null), api(env, 'GET', '/server/status').catch(() => null)]);
  const rd = R && R.data && (R.data.data || R.data), cd = C && C.data && (C.data.data || C.data), sd = S && S.data && (S.data.data || S.data);
  const dn = (cd && cd.day_night) || {};
  const num = (x) => { const n = Number(x); return isFinite(n) ? n : null; };
  const day = num(rd && (rd.day ?? rd.current_day ?? rd.ServerCurrentDay));
  const up = num(sd && (sd.uptime_seconds ?? sd.uptime));
  const now = Date.now();
  // mốc: lúc Trạm thấy số ngày tăng lên (đổi ngày trong game) — dùng để tính giờ chính xác hơn
  let anc = null;
  if (env.KV) {
    try {
      anc = (await env.KV.get('clock:anc', 'json')) || null;
      const boot = up != null ? now - up * 1000 : null;
      if (anc && boot && anc.boot && Math.abs(anc.boot - boot) > 10 * 60e3) anc = null; // máy chủ đã khởi động lại
      if (day != null) {
        if (anc && anc.last != null && day > anc.last) anc = { boot, last: day, day, at: now, gap: now - (anc.seen || now) };
        else if (!anc) anc = { boot, last: day, day: null, at: null };
        anc.last = day; anc.seen = now;
        await env.KV.put('clock:anc', JSON.stringify(anc), { expirationTtl: 3 * 86400 });
      }
    } catch (e) {}
  }
  const v = { ok: true, now: Math.floor(now / 1000), day, day_minutes: num(dn.day_minutes ?? (rd && rd.day_minutes)), night_minutes: num(dn.night_minutes ?? (rd && rd.night_minutes)), uptime_s: up,
    anchor: anc && anc.at ? { day: anc.day, at: Math.floor(anc.at / 1000), gap_s: Math.round((anc.gap || 0) / 1000) } : null,
    fields: Object.assign({}, pick(rd)), keys: rd && typeof rd === 'object' ? Object.keys(rd).filter((k) => !/pass/i.test(k)).slice(0, 60) : [], src: { rcon: R ? R.status : 0, cal: C ? C.status : 0, st: S ? S.status : 0 } };
  clkMem.at = now; clkMem.v = v;
  return [withIsl(v), 200];
}
async function killsConsole(env, diag) {
  if (KF_OFF) return [{ ok: true, now: Math.floor(Date.now() / 1000), src: 'off', rows: [], restart: env.SQM_KEY ? await restartInfo(env) : null }, 200];
  if (!(await kfFresh(env))) return [{ ok: false, code: 'no_key', message: 'Trạm chưa có khoá đọc console.' }, 503];
  const o = { ok: !kfMem.err || kfMem.rows.length > 0, now: Math.floor(Date.now() / 1000), src: 'console', rows: kfMem.rows.filter(kfPlayer), err: kfMem.err || undefined, restart: env.SQM_KEY ? await restartInfo(env) : null };
  if (diag) { o.raw = kfMem.raw.slice(-8); o.lines = kfMem.lines; o.all = kfMem.rows.length; }
  return [o, 200];
}
// khủng long của chính người chơi: dòng nhân vật mới nhất + lần chết gần nhất (từ console)
async function meInfo(env, pl) {
  const kfP = kfFresh(env).catch(() => {}); // đọc console song song với RCON
  const sid = String(pl.s);
  // RCON (Synstack /rcon/players/{sid}): dữ liệu sống của con đang chơi, trả lời ngay (không chờ web 10–15 giây)
  let live = null, rerr = '', rdiag = null;
  try { live = await rconLive(env, sid); } catch (e) { rerr = 'rcon:' + String(e && e.message || e).slice(0, 60); }
  if (!live && !rerr) { // 9/12: chẩn đoán (không lộ dữ liệu người khác): số dòng, có thấy SteamID không, tên các trường của dòng mình
    const t = pdS.txt || '', L = t.split(/\r?\n/).filter(Boolean), mine = L.find((l) => l.indexOf(sid) >= 0);
    rdiag = { lines: L.length, len: t.length, found: !!mine, rd: pdS.rd || null, keys: mine ? Object.keys(rcFields(mine)).slice(0, 30) : [], head: mine ? mine.replace(/7656119\d{10}/g, '<sid>').replace(/-?\d+(\.\d+)?/g, '#').slice(0, 200) : (L.length ? L[0].replace(/[^A-Za-z:,= ]/g, '').replace(/:\s*[A-Za-z ]+/g, ':?').slice(0, 120) : '') };
  }
  if (false) try {
    const r = await api(env, 'GET', '/rcon/players/' + sid), f = r.data && (r.data.fields || (r.data.data && r.data.data.fields));
    if (r.status < 300 && f && f.Class) {
      const n = (v) => { const x = Number(v); return isFinite(x) ? Math.round((x <= 1.0001 ? x * 100 : x) * 10) / 10 : null; };
      live = { species: kfClean(f.Class), growth: n(f.Growth), health: n(f.Health), stamina: n(f.Stamina), hunger: n(f.Hunger), thirst: n(f.Thirst) };
    } else rerr = r.status + '';
  } catch (e) { rerr = 'x'; }
  // 11/12 (z38): cân nặng = máu tối đa (IslePilot, vd Máu 9100 / 9350)
  if (live && env.ISLEPILOT_API_KEY) try {
    const P = ipFind(await ipPlayers(env), sid), d = P && ((P.dino && typeof P.dino === 'object') ? P.dino : P), sv = d && (d.stats || d.vitals || d);
    const nm = (v) => { const x = Number(v && typeof v === 'object' ? v.max : v); return isFinite(x) && x > 1 ? x : null; };
    let mx = sv ? (nm(sv.maxHealth) || nm(sv.healthMax) || nm(sv.max_health) || nm(sv.MaxHealth) || (sv.health && typeof sv.health === 'object' ? nm(sv.health) : null)) : null;
    if (mx) live.hpmax = Math.round(mx);
  } catch (e) {}
  await kfP;
  const death = kfMem.rows.find((r) => r.victim_sid === sid) || null;
  return [{ ok: true, now: Math.floor(Date.now() / 1000), char: kfMem.chars[sid] || null, death, live, rerr: rerr || undefined, rdiag: rdiag || undefined }, 200];
}
// chủ server: tình trạng máy chủ (panel) + người vào/ra + lịch restart
async function srvInfo(env) {
  await kfFresh(env);
  let res = null;
  if (!KF_OFF) try {
    const r = await fetch(PANEL + '/api/client/servers/' + PSRV + '/resources', { headers: { Authorization: 'Bearer ' + env.PTERO_KEY, Accept: 'application/json' } });
    const a = r.ok ? ((await r.json()).attributes || {}) : null;
    if (a) res = { state: a.current_state, cpu: a.resources && a.resources.cpu_absolute, mem: a.resources && a.resources.memory_bytes, disk: a.resources && a.resources.disk_bytes, uptime: a.resources && a.resources.uptime };
  } catch (e) {}
  return [{ ok: true, now: Math.floor(Date.now() / 1000), res, joins: kfMem.joins.slice(0, 40), jraw: kfMem.jraw, online: Object.keys(kfMem.chars).length, restart: env.SQM_KEY ? await restartInfo(env) : null, err: kfMem.err || undefined }, 200];
}

// ---------- RCON trực tiếp tới máy chủ game (không qua Synstack) ----------
// Giao thức Evrima: đăng nhập 0x01 + mật khẩu + 0x00 · lệnh 0x02 + mã lệnh + tham số + 0x00
// Trạm CHỈ gửi lệnh đọc: getplayerdata (0x77) và playerlist (0x40). Mật khẩu ở secret RCON_PASS.
let RCON_HOST = '103.110.32.184', RCON_PORT = 2456; // 14/12: Trạm VPS đổi sang 127.0.0.1 bằng biến TRAM_LOCAL_HOST // 10/12/2026: VPS riêng (cũ: 51.79.187.72 XGaming)
const rcCache = new Map(); // sid → { at, v }
// 5/12 18:00: TẮT mọi lệnh RCON tự động (getplayerdata của /v1/guard 30 giây/người, /v1/me, /v1/pvp, trùng sinh) — nghi gây ping cao cho máy chủ.
// Chỉ còn lệnh RCON chủ server tự bấm trong bảng MÁY CHỦ (owner = true).
const RCON_AUTO_OFF = true; // 7/12 23:30: chủ server yêu cầu NGƯNG TOÀN BỘ lệnh RCON → mọi thứ lấy qua Synstack / web
let rconLastRead = null; // 11/12: lần đọc getplayerdata gần nhất: số gói, khoảng cách lớn nhất giữa 2 gói, tổng thời gian
async function rconQuery(env, op, arg, owner, force, want) {
  if (!env.RCON_PASS) throw new Error('no_pass');
  if (RCON_AUTO_OFF && !force) throw new Error('rcon_off'); // 7/12 23:30: tắt cả lệnh chủ server tự bấm (9/12: trừ đọc chung pdShared)
  const sock = connect({ hostname: RCON_HOST, port: RCON_PORT });
  const w = sock.writable.getWriter(), r = sock.readable.getReader(), te = new TextEncoder(), td = new TextDecoder();
  const pkt = (head, body) => { const b = te.encode(body || ''); const o = new Uint8Array(head.length + b.length + 1); o.set(head, 0); o.set(b, head.length); return o; };
  let pend = null;
  const readFor = async (ms, idle, done) => { // đọc tới khi im lặng `idle` ms hoặc hết `ms`; done(out) = đã đủ → chỉ chờ thêm 150 ms im lặng
    let out = '', end = Date.now() + ms, t0 = Date.now(), lastAt = 0, ch = 0, gap = 0;
    while (Date.now() < end) {
      const left = Math.min(end - Date.now(), out ? (done && done(out) ? 150 : idle) : ms);
      if (!pend) pend = r.read().then((x) => { pend = null; return x; }, (e) => { pend = null; return { done: true, err: e }; }); // chỉ 1 lần đọc treo tại một thời điểm
      const res = await Promise.race([pend, new Promise((z) => setTimeout(() => z({ timeout: true }), left))]);
      if (res.timeout) { if (out) break; else continue; }
      if (res.done) break;
      const now = Date.now(); if (lastAt) gap = Math.max(gap, now - lastAt); lastAt = now; ch++;
      out += td.decode(res.value, { stream: true });
    }
    if (op === 0x77) rconLastRead = { ch, gap, ms: Date.now() - t0, want: typeof want === 'function' ? want() : 0 };
    return out;
  };
  try {
    await w.write(pkt([0x01], env.RCON_PASS));
    const auth = await readFor(3000, 250);
    if (/denied|incorrect|invalid|fail/i.test(auth)) throw new Error('bad_pass');
    await w.write(pkt([0x02, op], arg || ''));
    // 11/12: getplayerdata (danh sách tất cả người chơi) — máy chủ có lúc gửi làm nhiều đợt cách nhau quá 0,4 giây → trước đây đọc
    // xong đợt đầu là dừng, người nằm cuối danh sách bị thiếu (bản đồ tròn / bảng chỉ số mất dữ liệu). Giờ chờ tới 1,1 giây im lặng,
    // nhưng đã đủ số người online (IslePilot) thì chỉ chờ thêm 0,15 giây.
    if (op === 0x77) { const wf = typeof want === 'function' ? want : () => 0; return await readFor(4000, 1100, (o) => { const k = wf(); return k > 0 && new Set(o.match(/7656119\d{10}/g) || []).size >= k; }); }
    return await readFor(3500, 400);
  } finally { try { await w.close(); } catch (e) {} try { sock.close(); } catch (e) {} }
}
// "Class: BP_Tyrannosaurus_C, Growth: 0.75, Health: 1, ..." → { Class, Growth, ... }
function rcFields(txt) {
  const f = {}; const re = /([A-Za-z][A-Za-z ]{1,24}):\s*([^,\n\r]*)/g; let m;
  while ((m = re.exec(txt))) f[m[1].trim().replace(/\s+/g, '')] = m[2].trim();
  return f;
}
// 5/12 18:05: dữ liệu sống của con đang chơi lấy từ Synstack (không hỏi thẳng máy chủ game nữa), giữ 30 giây
// 6/12 16:45: THỬ NGHIỆM — Evrima lag dần khi có nhiều kết nối RCON mới → tắt mọi lệnh hỏi máy chủ qua Synstack /rcon/* (dữ liệu khủng long lấy từ /dino/ của web)
const SYN_RCON_OFF = true; // 8/12 đợt 1: tạm tắt hỏi máy chủ qua Synstack /rcon/* để thử xem có làm tụt FPS không
// (cũ)  // 7/12: bật lại hỏi máy chủ qua Synstack /rcon/*
// 9/12: BỎ Synstack — đọc thông tin khủng long thẳng từ RCON, nhưng CHỈ 1 lệnh getplayerdata (tất cả người chơi) cho mọi app,
// giữ chung 4 giây (bộ nhớ + cache Cloudflare theo vùng) → máy chủ game chỉ nhận ~1 lệnh RCON / 4 giây dù bao nhiêu người mở app.
// 11/12: ĐIỀU TRA TỤT FPS — mỗi lần Trạm hỏi RCON = 1 kết nối TCP mới, máy chủ Evrima KHÔNG đóng kết nối cũ (CLOSE_WAIT):
// sau 4 giờ đã treo 11.600 kết nối trong tiến trình server, tăng ~1,3 cái/giây, FPS server tụt đều 30 → 22.
// → 2 → 10 giây và khoá chung cả Cloudflare (chỉ 1 yêu cầu được hỏi máy chủ trong mỗi 10 giây, còn lại dùng bản vừa có).
const RCON_LIVE = true, PD_TTL = 10000; // hỏi thẳng RCON (dự phòng khi trạm chuyển tiếp trên VPS không trả lời)
// 11/12 (v10): trạm chuyển tiếp trên VPS giữ ĐÚNG 1 kết nối RCON cố định, hỏi getplayerdata 2 giây/lần → Trạm lấy qua GET /pd
// (không mở kết nối RCON nào). Khoá: sha256(mật khẩu RCON + "|vnut-pd") — relay tự tính từ Game.ini, không gửi mật khẩu.
let RELAY_HOST = '103.110.32.184', RELAY_PORT = 7790, PD_TTL_RELAY = 2000; // 14/12: như RCON_HOST
let relayDownAt = 0, pdRelayK = '';
async function relayPd(env) {
  if (!pdRelayK) pdRelayK = [...new Uint8Array(await crypto.subtle.digest('SHA-256', new TextEncoder().encode(String(env.RCON_PASS) + '|vnut-pd')))].map((x) => x.toString(16).padStart(2, '0')).join('');
  const sock = connect({ hostname: RELAY_HOST, port: RELAY_PORT });
  const w = sock.writable.getWriter(), r = sock.readable.getReader();
  try {
    await w.write(new TextEncoder().encode('GET /pd HTTP/1.1\r\nHost: ' + RELAY_HOST + ':' + RELAY_PORT + '\r\nX-K: ' + pdRelayK + '\r\nConnection: close\r\n\r\n'));
    const parts = []; let len = 0; const end = Date.now() + 3000; let pend = null;
    while (Date.now() < end) {
      if (!pend) pend = r.read().then((x) => { pend = null; return x; }, (e) => { pend = null; return { done: true, err: e }; });
      const res = await Promise.race([pend, new Promise((z) => setTimeout(() => z({ timeout: true }), Math.max(1, end - Date.now())))]);
      if (res.timeout || res.done) break;
      parts.push(res.value); len += res.value.length;
    }
    const all = new Uint8Array(len); let o = 0; for (const p of parts) { all.set(p, o); o += p.length; }
    let i = -1; for (let k = 0; k + 3 < all.length; k++) if (all[k] === 13 && all[k + 1] === 10 && all[k + 2] === 13 && all[k + 3] === 10) { i = k; break; }
    if (i < 0) throw new Error('relay: không có phản hồi');
    const head = new TextDecoder().decode(all.subarray(0, i)), body = all.subarray(i + 4);
    if (!/^HTTP\/1\.\d 200/.test(head)) throw new Error('relay: ' + head.split('\r\n')[0].slice(0, 40));
    const cl = Number((head.match(/content-length:\s*(\d+)/i) || [])[1]);
    if (isFinite(cl) && body.length < cl) throw new Error('relay: thiếu dữ liệu');
    return { txt: new TextDecoder().decode(body), age: Number((head.match(/x-age:\s*(\d+)/i) || [])[1]) || 0 };
  } finally { try { await w.close(); } catch (e) {} try { sock.close(); } catch (e) {} }
}
// 13/12: APP QUẢN LÝ (/ql) → trạm chuyển tiếp trên VPS (relay v18, /adm/*). Ký HMAC-SHA256 bằng khoá /pd (khoá không đi trên mạng),
// kèm giờ (±120 giây) + mã dùng 1 lần → bắt được gói tin cũng không gửi lại được. Mỗi yêu cầu 1 kết nối TCP ngắn tới cổng 7790;
// không mở kết nối RCON nào (lệnh RCON chạy trên kết nối cố định của trạm chuyển tiếp).
async function relayAdm(env, method, path, body, ms) {
  if (!env.RCON_PASS) throw new Error('Trạm chưa có RCON');
  if (!pdRelayK) pdRelayK = [...new Uint8Array(await crypto.subtle.digest('SHA-256', new TextEncoder().encode(String(env.RCON_PASS) + '|vnut-pd')))].map((x) => x.toString(16).padStart(2, '0')).join('');
  const enc = new TextEncoder(), bb = enc.encode(body || ''), t = String(Math.floor(Date.now() / 1000));
  const rn = new Uint8Array(12); crypto.getRandomValues(rn); const n = [...rn].map((x) => x.toString(16).padStart(2, '0')).join('');
  const key = await crypto.subtle.importKey('raw', enc.encode(pdRelayK), { name: 'HMAC', hash: 'SHA-256' }, false, ['sign']);
  const sig = [...new Uint8Array(await crypto.subtle.sign('HMAC', key, enc.encode(method + '\n' + path + '\n' + t + '\n' + n + '\n' + (body || ''))))].map((x) => x.toString(16).padStart(2, '0')).join('');
  const head = enc.encode(method + ' ' + path + ' HTTP/1.1\r\nHost: ' + RELAY_HOST + ':' + RELAY_PORT + '\r\nX-T: ' + t + '\r\nX-N: ' + n + '\r\nX-S: ' + sig + '\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Length: ' + bb.length + '\r\nConnection: close\r\n\r\n');
  const sock = connect({ hostname: RELAY_HOST, port: RELAY_PORT });
  const w = sock.writable.getWriter(), r = sock.readable.getReader();
  try {
    const req = new Uint8Array(head.length + bb.length); req.set(head, 0); req.set(bb, head.length);
    await w.write(req);
    const parts = []; let len = 0; const end = Date.now() + (ms || 8000); let pend = null, need = -1, hlen = -1;
    while (Date.now() < end) {
      if (!pend) pend = r.read().then((x) => { pend = null; return x; }, (e) => { pend = null; return { done: true, err: e }; });
      const res = await Promise.race([pend, new Promise((z) => setTimeout(() => z({ timeout: true }), Math.max(1, end - Date.now())))]);
      if (res.timeout || res.done) break;
      parts.push(res.value); len += res.value.length;
      if (hlen < 0) { // có đủ đầu + thân (Content-Length) là thôi, không chờ đóng kết nối
        const a0 = new Uint8Array(len); let o0 = 0; for (const p of parts) { a0.set(p, o0); o0 += p.length; }
        for (let k = 0; k + 3 < a0.length; k++) if (a0[k] === 13 && a0[k + 1] === 10 && a0[k + 2] === 13 && a0[k + 3] === 10) { hlen = k + 4; const m = new TextDecoder().decode(a0.subarray(0, k)).match(/content-length:\s*(\d+)/i); need = m ? Number(m[1]) : -1; break; }
      }
      if (hlen >= 0 && need >= 0 && len >= hlen + need) break;
    }
    const all = new Uint8Array(len); let o = 0; for (const p of parts) { all.set(p, o); o += p.length; }
    let i = -1; for (let k = 0; k + 3 < all.length; k++) if (all[k] === 13 && all[k + 1] === 10 && all[k + 2] === 13 && all[k + 3] === 10) { i = k; break; }
    if (i < 0) throw new Error(len ? 'trả lời không đầy đủ' : 'không trả lời (quá ' + Math.round((ms || 8000) / 1000) + ' giây)');
    const hd = new TextDecoder().decode(all.subarray(0, i)), st = Number((hd.match(/^HTTP\/1\.\d (\d{3})/) || [])[1]) || 0;
    const txt = new TextDecoder().decode(all.subarray(i + 4, need >= 0 ? i + 4 + need : all.length));
    let json = null; try { json = JSON.parse(txt); } catch (e) {}
    return { status: st, json, txt };
  } finally { try { await w.close(); } catch (e) {} try { sock.close(); } catch (e) {} }
}
// lệnh của app quản lý (đã kiểm khoá thiết bị + đăng nhập Steam chủ server ở ktApi)
async function qlApi(env, cmd, a, who) {
  const me = who && !who.own ? who.sid : KT_OWNER;
  const one = (v) => String(v == null ? '' : v).replace(/[\r\n]+/g, ' ').trim().slice(0, 300);
  const R = async (m, p, body, ms) => {
    try {
      const r = await relayAdm(env, m, p, body || '', ms || 8000);
      if (r.json) return [r.json, 200];
      return [{ ok: false, code: 'relay', message: 'Trạm chuyển tiếp trả lời lạ (mã ' + r.status + ')' }, 200];
    } catch (e) { return [{ ok: false, code: 'relay', message: 'Không nối được trạm chuyển tiếp trên VPS: ' + String(e && e.message || e).slice(0, 80) }, 200]; }
  };
  if (cmd === 'perf') return perfList(env, a); // z211: đo giật lag máy người chơi
  if (cmd === 'st') return R('GET', '/adm/st'); // FPS máy chủ (fps) do trạm chuyển tiếp v46 trả kèm
  if (cmd === 'pl') { const x = await R('GET', '/adm/pl?dt=1'); /* 25/12: kèm người trong đấu trường */ if (who && !who.own && !who.p.map && x[0] && Array.isArray(x[0].p)) x[0].p = x[0].p.map((q) => Object.assign({}, q, { x: null, y: null })); return x; } // 23/12: admin chưa có quyền bản đồ → không thấy vị trí
  if (cmd === 'lm') return R('GET', '/adm/lm' + (a.id ? '?id=' + encodeURIComponent(one(a.id).slice(0, 40)) : ''));
  if (cmd === 'dg') return R('GET', '/adm/dg' + (a.id ? '?id=' + encodeURIComponent(one(a.id).slice(0, 40)) : '')); // z159: nhật ký nhóm đông (trạm chuyển tiếp v26)
  if (cmd === 'rcon') {
    const L = ['op=' + one(a.op)];
    if (a.sid) L.push('sid=' + one(a.sid)); if (a.msg) L.push('msg=' + one(a.msg)); if (a.name) L.push('name=' + one(a.name)); if (a.min != null) L.push('min=' + one(a.min));
    return R('POST', '/adm/rcon', L.join('\n'), 25000);
  }
  if (cmd === 'rs') {
    if (!a.set) return R('GET', '/adm/rs');
    const s = a.set, L = [];
    if (s.on != null) L.push('on=' + (s.on ? 1 : 0)); if (s.times != null) L.push('times=' + one(s.times)); if (s.warn != null) L.push('warn=' + one(s.warn));
    return R('POST', '/adm/rs', L.join('\n'));
  }
  if (cmd === 'zx') {
    if (!a.set) return R('GET', '/adm/zx');
    const s = a.set, L = ['on=' + (s.on ? 1 : 0)];
    if (s.k) L.push('nhan=' + one(s.k)); if (s.attr) L.push('attr=' + one(s.attr));
    (Array.isArray(s.slots) ? s.slots : []).slice(0, 24).forEach((z) => L.push('slot=' + one(z.from) + '-' + one(z.to) + '|' + Math.round(+z.x || 0) + '|' + Math.round(+z.y || 0) + '|' + Math.round(+z.r || 0) + '|' + one(z.n).replace(/\|/g, '/').slice(0, 40)));
    return R('POST', '/adm/zx', L.join('\n'));
  }
  // 15/12: nhóm lệnh "xr" của trạm chuyển tiếp v31 (chỉ chủ server — đã kiểm ở ktApi). Trạm chỉ chuyển tiếp khoá=giá trị; trạm chuyển tiếp tự kiểm từng khoá.
  if (cmd === 'xr') { const q = []; if (a.id) q.push('id=' + encodeURIComponent(one(a.id).slice(0, 40))); if (a.tx) q.push('tx=1'); return R('GET', '/adm/xr' + (q.length ? '?' + q.join('&') : '')); }
  if (cmd === 'xrp') {
    const to = { c: 'xrcfg', t: 'xrtest', m: 'xrcmd' }[one(a.to)]; if (!to) return [{ ok: false, message: 'Không có lệnh này.' }, 400];
    const kv = a.kv && typeof a.kv === 'object' ? a.kv : {}, L = [];
    if (one(kv.op) === 'h3' && who && !who.own) return [{ ok: false, message: 'Chỉ chủ server xoá được bằng chứng.' }, 403]; // 25/12
    Object.keys(kv).slice(0, 24).forEach((k) => { if (/^[a-z0-9_]{1,12}$/.test(k)) L.push(k + '=' + one(kv[k]).slice(0, 60)); });
    return R('POST', '/adm/' + to, L.join('\n'), 9000);
  }
  // 21/12: trồng cây tuỳ ý (chủ server) — trạm chuyển tiếp v38 /adm/pa → plantadm.lua
  if (cmd === 'pa') {
    if (!a.op) return R('GET', '/adm/pa');
    const op = one(a.op); if (!/^(here|at|scale|del|cut)$/.test(op)) return [{ ok: false, message: 'Không có lệnh này.' }, 400];
    const L = ['op=' + op];
    if (op === 'here') L.push('sid=' + me);
    ['k', 's', 'x', 'y', 'n', 'r'].forEach((k) => { if (a[k] != null && a[k] !== '') L.push(k + '=' + one(a[k]).slice(0, 20)); });
    return R('POST', '/adm/pa', L.join('\n'), 9000);
  }
  // 21/12 (v40): TAB ADMIN chủ server — tượng khủng long (statueadm.lua) · đèn đi theo (admlite.lua) · mồi ảo tự kêu (baitvoc.lua) qua trạm chuyển tiếp v40
  if (cmd === 'sa') {
    if (!a.op) return R('GET', '/adm/sa');
    const op = one(a.op); if (!/^(here|at|scale|rot|move|light|mat|del|mats)$/.test(op)) return [{ ok: false, message: 'Không có lệnh này.' }, 400];
    const L = ['op=' + op];
    if (op === 'here') L.push('sid=' + me);
    ['k', 's', 'x', 'y', 'n', 'yw', 'v'].forEach((k) => { if (a[k] != null && a[k] !== '') L.push(k + '=' + one(a[k]).slice(0, 20)); });
    if (a.m != null && a.m !== '') L.push('m=' + one(a.m).slice(0, 220));
    return R('POST', '/adm/sa', L.join('\n'), 10000);
  }
  if (cmd === 'alcfg') {
    const L = ['sid=' + KT_OWNER]; if (a.on != null) L.push('on=' + (a.on ? 1 : 0)); if (a.z != null) L.push('z=' + one(a.z).slice(0, 8));
    return R('POST', '/adm/alcfg', L.join('\n'));
  }
  if (cmd === 'bvcfg') {
    const L = []; if (a.on != null) L.push('on=' + (a.on ? 1 : 0)); ['every', 'range'].forEach((k) => { if (a[k] != null) L.push(k + '=' + one(a[k]).slice(0, 8)); });
    if (a.off != null) L.push('off=' + (Array.isArray(a.off) ? a.off : []).map(String).filter((x) => /^7656119\d{10}$/.test(x)).slice(0, 300).join(','));
    return R('POST', '/adm/bvcfg', L.join('\n'));
  }
  if (cmd === 'dt') { // 23/12 (chủ server): công tắc đấu trường. on: 0 tắt (ai đang ở trong được đưa ra) · 1 mở cho mọi người · 2 chỉ mình chủ server
    if (a.on != null) {
      const v = Number(a.on), x = await R('POST', '/adm/dt', v === 1 ? 'on=1\nsid=\nduoi=1' : v === 2 ? 'on=1\nsid=' + KT_OWNER + '\nduoi=0' : 'on=0');
      DTM.at = 0; if (!x[0] || !x[0].ok) return x;
    }
    return R('GET', '/adm/dt?ngan=1');
  }
  if (cmd === 'dacfg') return R('POST', '/adm/dacfg', 'on=' + ([0, 1, 2].includes(+a.on) ? +a.on : 0)); // 26/12: bảng màu ngoại hình: 0 tắt · 1 chỉ chủ server · 2 mọi người
  if (cmd === 'gapcfg') return R('POST', '/adm/gapcfg', 'on=' + (a.on ? 1 : 0)); // 22/12 21:09 (chủ server): công tắc gắp khủng long (phím G) cho cả server — relay v45 → gapdino.cfg
  if (cmd === 'bvis') { // 21/12: chọn mồi ảo nào được hiện (relay v41 + baitmgr bản 10)
    const L = [], sids = (v) => (Array.isArray(v) ? v : []).map(String).filter((x) => /^7656119\d{10}$/.test(x)).slice(0, 300).join(',');
    if (a.vismode != null && [0, 1, 2, 3].includes(+a.vismode)) L.push('vismode=' + (+a.vismode));
    if (a.showsp != null) L.push('showsp=' + (Array.isArray(a.showsp) ? a.showsp : []).map(String).filter((x) => /^[A-Za-z]{2,40}$/.test(x)).slice(0, 40).join(','));
    if (a.showsid != null) L.push('showsid=' + sids(a.showsid));
    if (a.hidesid != null) L.push('hidesid=' + sids(a.hidesid));
    return R('POST', '/adm/bvis', L.join('\n'));
  }
  if (cmd === 'lmcfg') {
    const L = []; ['on', 'diem', 'phut', 'gan', 'danh', 'dong_on', 'dong', 'dong_bao'].forEach((k) => { if (a[k] != null) L.push(k + '=' + (k === 'on' || k === 'dong_on' ? (a[k] ? 1 : 0) : one(a[k]))); }); // z159: + nhóm đông
    return R('POST', '/adm/lmcfg', L.join('\n'));
  }
  return [{ ok: false, message: 'Không có lệnh này.' }, 400];
}
let pdS = { at: 0, txt: '', p: null };
let pdBusy = 0; // 11/12: đang có 1 lần hỏi getplayerdata trong isolate này (lúc bắt đầu)
async function pdShared(env) {
  if (pdS.txt && pdS.src === 'relay' && Date.now() - pdS.at < PD_TTL_RELAY) return pdS.txt;
  if (Date.now() - relayDownAt > 30000) { // 11/12 (v10): lấy từ trạm chuyển tiếp trên VPS (1 kết nối RCON cố định)
    try { const q = await relayPd(env); pdS.at = Date.now() - Math.min(q.age, 10000); pdS.txt = q.txt; pdS.src = 'relay'; pdS.rd = { src: 'relay', age: q.age }; return q.txt; }
    catch (e) { relayDownAt = Date.now(); pdS.rd = { src: 'relay-err', err: String(e && e.message || e).slice(0, 80) }; }
  }
  if (pdS.txt && Date.now() - pdS.at < PD_TTL) return pdS.txt;
  if (pdBusy && Date.now() - pdBusy < 6000) { // 11/12: chờ kết quả lần hỏi đang chạy thay vì mở thêm kết nối RCON (đọc lâu hơn mà không tăng tải)
    const a0 = pdS.at;
    while (pdBusy && Date.now() - pdBusy < 6000) { await sleep(80); if (pdS.at !== a0) return pdS.txt; }
    if (pdS.at !== a0) return pdS.txt;
  }
  // 10/12: KHÔNG dùng chung promise giữa các yêu cầu nữa (Cloudflare báo lỗi "promise was created by a request that has since ended"
  // → app mất dữ liệu / bản đồ tròn không hiện). Mỗi yêu cầu tự đọc cache Cloudflare (2 giây) rồi mới hỏi máy chủ.
  return (async () => {
    const ck = new Request('https://tram-cache.vnut/rcon/pd'), lk = new Request('https://tram-cache.vnut/rcon/lock'), c = caches.default;
    let stale = '', staleAt = 0;
    try { const hit = await c.match(ck); if (hit) { const at = Number(hit.headers.get('x-at') || 0), t = await hit.text(); if (Date.now() - at < PD_TTL) { pdS.at = at; pdS.txt = t; return t; } if (at > staleAt) { stale = t; staleAt = at; } } } catch (e) {}
    if (pdS.txt && pdS.at > staleAt) { stale = pdS.txt; staleAt = pdS.at; }
    // 11/12: khoá chung — yêu cầu khác (isolate khác) vừa bắt đầu hỏi máy chủ trong 8 giây qua → dùng bản cũ (≤ 40 giây), không mở thêm kết nối RCON
    try { const lh = await c.match(lk); if (lh && Date.now() - Number(lh.headers.get('x-at') || 0) < 8000 && stale && Date.now() - staleAt < 40000) return stale; } catch (e) {}
    try { await c.put(lk, new Response('1', { headers: { 'Cache-Control': 'max-age=30', 'x-at': String(Date.now()) } })); } catch (e) {}
    pdBusy = Date.now();
    let want = 0;
    if (env.ISLEPILOT_API_KEY) ipPlayers(env).then((a) => { if (Array.isArray(a)) want = new Set(a.filter((p) => p && p.online !== false).map((p) => String(p.steamId || p.steam_id || p.id))).size; }).catch(() => {});
    let t; try { t = await rconQuery(env, 0x77, '', false, true, () => want); } finally { pdBusy = 0; }
    pdS.at = Date.now(); pdS.txt = t; pdS.src = 'rcon'; pdS.rd = rconLastRead;
    try { await c.put(ck, new Response(t, { headers: { 'Cache-Control': 'max-age=60', 'x-at': String(pdS.at) } })); } catch (e) {}
    return t;
  })();
}
function pdRow(txt, sid) {
  const line = String(txt || '').split(/\r?\n/).find((l) => l.indexOf(sid) >= 0);
  return line ? rcFields(line) : null;
}
async function rconLive(env, sid) {
  if (RCON_LIVE) {
    const line = String(await pdShared(env) || '').split(/\r?\n/).find((l) => l.indexOf(sid) >= 0) || '';
    const f = line ? rcFields(line) : null; if (!f) return null;
    const cls = f.Class || f.Dino || f.Species || ''; if (!cls) return null;
    const n = (v) => { const x = parseFloat(v); return isFinite(x) ? Math.round((x <= 1.0001 ? x * 100 : x) * 10) / 10 : null; };
    const ex = {}; Object.keys(f).forEach((k) => { if (!/^(PlayerID|Location|Class|Growth|Health|Stamina|Hunger|Thirst|Name|PlayerDataName)$/i.test(k)) ex[k] = String(f[k]).slice(0, 80); });
    // 10/12: đọc thêm từ cùng dòng getplayerdata (không hỏi máy chủ thêm): giới tính, Prime, danh sách đột biến (danh sách có dấu phẩy → tách riêng)
    const raw = (k) => { const m = line.match(new RegExp(k + ':\\s*(.*?)(?=,\\s*[A-Z][A-Za-z]+:|$)')); return m ? m[1].trim() : ''; };
    // z62: RCON ghi đột biến kèm số ô ("1=None, 2=Hematophagy") → bỏ số ô; "None" = ô trống (trước: "1=None" bị coi là tên đột biến → cộng đột biến báo "Tên đột biến không hợp lệ")
    const list = (k) => raw(k).replace(/[\[\]()"{}]/g, '').split(/\s*[,;|]\s*|\s+(?=(?:slot\s*)?\d+\s*[=:])/i).map((x) => x.trim().replace(/^(slot\s*)?\d+\s*[=:]\s*/i, '').trim()).filter((x) => x && !/^(none|null|empty|-)$/i.test(x)).slice(0, 12).map((x) => x.slice(0, 40));
    const loc = (raw('Location').match(/-?\d+(\.\d+)?/g) || []).slice(0, 3).map(Number);
    const ext = { gender: /^f/i.test(f.Gender || '') ? 'female' : /^m/i.test(f.Gender || '') ? 'male' : '', prime: /^(true|1|yes)$/i.test(f.PrimeElder || '') ? true : /^(false|0|no)$/i.test(f.PrimeElder || '') ? false : null,
      mut: list('MutationSlots'), pmut: list('ParentMutationSlots'), emA: list('ElderMutationSlotsA'), emB: list('ElderMutationSlotsB'), loc: loc.length === 3 ? loc : null };
    return { species: kfClean(cls), growth: n(f.Growth), health: n(f.Health), stamina: n(f.Stamina), hunger: n(f.Hunger), thirst: n(f.Thirst), src: 'rcon', ex, ext, age: Math.round((Date.now() - pdS.at) / 1000) };
  }
  if (SYN_RCON_OFF) return null;
  const c = rcCache.get(sid); if (c && Date.now() - c.at < 30e3) return c.v;
  if (RCON_AUTO_OFF) {
    let v = null;
    if (env.SQM_KEY) {
      const r = await api(env, 'GET', '/rcon/players/' + sid), f = r.data && (r.data.fields || (r.data.data && r.data.data.fields));
      const n = (x) => { const y = Number(x); return isFinite(y) ? Math.round((y <= 1.0001 ? y * 100 : y) * 10) / 10 : null; };
      if (r.status < 300 && f && f.Class) v = { species: kfClean(f.Class), growth: n(f.Growth), health: n(f.Health), stamina: n(f.Stamina), hunger: n(f.Hunger), thirst: n(f.Thirst), src: 'synstack' };
    }
    rcCache.set(sid, { at: Date.now(), v }); if (rcCache.size > 500) rcCache.clear();
    return v;
  }
  const txt = await rconQuery(env, 0x77, sid);
  // nhiều người → tách theo PlayerID / tên; lấy đoạn chứa đúng SteamID
  const parts = txt.split(/(?=PlayerDataName:|Name:\s)/), seg = parts.find((x) => x.indexOf(sid) >= 0) || (parts.length === 1 ? parts[0] : '');
  const f = rcFields(seg);
  const cls = f.Class || f.Dino || f.Species || '';
  const n = (v) => { const x = parseFloat(v); return isFinite(x) ? Math.round((x <= 1.0001 ? x * 100 : x) * 10) / 10 : null; };
  const v = cls ? { species: kfClean(cls), growth: n(f.Growth), health: n(f.Health), stamina: n(f.Stamina), hunger: n(f.Hunger), thirst: n(f.Thirst), src: 'rcon' } : null;
  rcCache.set(sid, { at: Date.now(), v }); if (rcCache.size > 500) rcCache.clear();
  return v;
}

// ---------- Khoá combat PvP nhanh: ai đang đứng sát người chơi (RCON getplayerdata, tất cả người chơi, ~0,8 giây) ----------
let pdAll = { at: 0, v: null, p: null };
const pdHist = new Map(); // sid → [{ at, hp }] (3 lần gần nhất) để biết máu có tụt không
let onMem = null, onBusy = null;
// 12/12 tối: ảnh đại diện Steam của người đang chơi — cho popup hạ gục kiểu Neon (ảnh 2 bên). Chỉ trả khi app hỏi /v1/online?av=1
// (app vẫn hỏi 1 lần/phút như cũ → không thêm lượt hỏi Trạm). Danh sách tính lại tối đa 1 lần/phút mỗi vùng (bộ nhớ đệm);
// ảnh mỗi người lấy từ hồ sơ Steam công khai 1 lần rồi giữ 7 ngày; mỗi lần tính chỉ hỏi Steam thêm tối đa 6 người còn thiếu.
const AV_MEM = new Map();
async function steamAvatar(sid, env) {
  try {
    const r = await steamFetch(env, 'https://steamcommunity.com/profiles/' + sid + '/?xml=1', { headers: { 'user-agent': 'VNUT-Tram' } }); if (r.status !== 200) return null;
    const t = await r.text(), g = (tag) => { const m = t.match(new RegExp('<' + tag + '>(?:<!\\[CDATA\\[)?([\\s\\S]*?)(?:\\]\\]>)?</' + tag + '>')); return m ? m[1].trim() : ''; };
    const a = g('avatarFull') || g('avatarMedium'); return /^https:\/\/[a-z0-9.-]+\.(steamstatic\.com|akamaihd\.net)\//i.test(a) ? a : '';
  } catch (e) { return null; }
}
async function onlineAv(env, kieu) {
  const ck = new Request('https://tram-cache.vnut/online-av' + (kieu === 2 ? '-2' : '')), c = caches.default;
  try { const hit = await c.match(ck); if (hit) return await hit.json(); } catch (e) {}
  const L = (await ipPlayers(env)) || [], out = [], san = {}; let miss = 0;
  try { const r = await relayAdm(env, 'GET', '/adm/avx', '', 3000), j = r && r.json; if (j && j.ok && Array.isArray(j.l)) for (const x of j.l.slice(0, 400)) { const u = String(x[kieu === 2 ? 3 : 2] || ''); san[String(x[0])] = 1; if (u) out.push([String(x[1]).slice(0, 64), u]); } } catch (e) {} // 25/12: hình trạm chuyển tiếp chỉ định sẵn
  for (const p of (Array.isArray(L) ? L : []).slice(0, 250)) {
    const sid = String(p && (p.steamId || p.steam_id || p.id) || ''), nm = String(p && (p.name || p.persona_name || p.steam_name || p.display_name || p.player_name || p.playerName) || '').trim();
    if (!/^7656119\d{10}$/.test(sid) || !nm || san[sid]) continue;
    let a = AV_MEM.get(sid);
    if (a === undefined && env.KV) { try { const v = await env.KV.get('stav:' + sid); if (v !== null) { a = v === '-' ? '' : v; AV_MEM.set(sid, a); } } catch (e) {} }
    if (a === undefined && miss < 6) { miss++; const r = await steamAvatar(sid, env); if (r !== null) { a = r; AV_MEM.set(sid, a); try { if (env.KV) await env.KV.put('stav:' + sid, a || '-', { expirationTtl: a ? 7 * 86400 : 6 * 3600 }); } catch (e) {} } }
    if (a) out.push([nm.slice(0, 64), a]);
  }
  if (AV_MEM.size > 5000) AV_MEM.clear();
  try { await c.put(ck, new Response(JSON.stringify(out), { headers: { 'Cache-Control': 'max-age=60', 'content-type': 'application/json' } })); } catch (e) {}
  return out;
}
// 16/12 23:05 (chủ server): số người đang chơi ở launcher / app tính cả người chơi ảo — trạm chuyển tiếp v36b báo số người chơi ảo (/adm/st "bait"), nhớ 30 giây
let baitMem = { at: 0, n: 0, d: 0, p: null }; // d (25/12): người trong đấu trường mà RCON không trả
async function baitOnline(env) {
  if (!env.RCON_PASS) return 0;
  if (Date.now() - baitMem.at < 30e3) return baitMem.n;
  if (!baitMem.p) baitMem.p = (async () => { try { const r = await relayAdm(env, 'GET', '/adm/st', '', 3000), j = r && r.json; const n = j && Number(j.bait); baitMem.n = isFinite(n) && n >= 0 && n < 2000 ? n : 0; const d = j && Number(j.dtn); baitMem.d = isFinite(d) && d > 0 && d < 500 ? d : 0; } catch (e) {} baitMem.at = Date.now(); baitMem.p = null; return baitMem.n; })();
  return baitMem.p;
}
async function onlineNow(env) {
  if (onMem && Date.now() - onMem.at < 8000) return onMem.v;
  if (!onBusy) onBusy = (async () => {
    // 9/12: đã cắt Synstack → đếm người online từ kết quả getplayerdata dùng chung (pdShared, 4 giây/lần, không hỏi thêm máy chủ)
    if (RCON_LIVE && env.RCON_PASS) { const t = await pdShared(env); const n = new Set(String(t || '').match(/7656119\d{10}/g) || []).size; const v = { ok: true, n, max: null, src: 'rcon', at: Math.floor(Date.now() / 1000) }; onMem = { at: Date.now(), v, maxAt: 0 }; return v; }
    // 7/12 23:30: đếm người online qua Synstack (/rcon/players của Synstack), không hỏi thẳng RCON
    const r = await api(env, 'GET', '/rcon/players'), d = r.data || {}, L = d.players || d.data || d;
    if (r.status >= 300 || !Array.isArray(L)) throw new Error('syn ' + r.status);
    const n = L.length;
    let max = onMem ? onMem.v.max : null, maxAt = onMem ? onMem.maxAt : 0;
    if (!max || Date.now() - maxAt > 600e3) { maxAt = Date.now(); try { const S = await api(env, 'GET', '/server/status'), sd = S.data && (S.data.data || S.data) || {}; const mx = Number(sd.max_players ?? sd.maxPlayers ?? sd.max_player_count ?? sd.slots); if (isFinite(mx) && mx > 0) { max = mx; maxAt = Date.now(); } } catch (e) {} }
    if (false) { try { const d = await rconQuery(env, 0x12, ''); const m = d.match(/max\s*players?\D{0,6}(\d{1,4})/i); if (m) { max = Number(m[1]); maxAt = Date.now(); } } catch (e) {} }
    const v = { ok: true, n, max, at: Math.floor(Date.now() / 1000) };
    onMem = { at: Date.now(), v, maxAt };
    return v;
  })().finally(() => { onBusy = null; });
  return onBusy;
}
function rconAll(env) {
  if (pdAll.v && Date.now() - pdAll.at < 1200) return Promise.resolve(pdAll.v);
  if (pdAll.p) { // 14/12: KHÔNG chờ chung promise của yêu cầu khác (yêu cầu kia xong / huỷ trước → yêu cầu này treo → lỗi 500) — dùng bản vừa có, hoặc tự đợi bằng đồng hồ của mình
    if (pdAll.v && Date.now() - pdAll.at < 15000) return Promise.resolve(pdAll.v);
    return (async () => { const t0 = Date.now(), a0 = pdAll.at; while (pdAll.p && Date.now() - t0 < 6000) { await sleep(80); if (pdAll.at !== a0 && pdAll.v) return pdAll.v; } if (pdAll.v && pdAll.at !== a0) return pdAll.v; throw new Error('RCON bận'); })();
  }
  pdAll.p = rconQuery(env, 0x77, '').then((txt) => {
    const L = [], now = Date.now();
    for (const line of txt.split(/\r?\n/)) {
      const id = line.match(/PlayerID:\s*(7656119\d{10})/), loc = line.match(/Location:\s*X=(-?[\d.]+)\s+Y=(-?[\d.]+)\s+Z=(-?[\d.]+)/);
      if (!id || !loc) continue;
      const h = line.match(/Health:\s*([\d.]+)/), c = line.match(/Class:\s*([^,]+)/);
      const p = { sid: id[1], x: +loc[1], y: +loc[2], z: +loc[3], hp: h ? +h[1] : null, cls: c ? kfClean(c[1].trim()) : '' };
      const hs = pdHist.get(p.sid) || []; p.prev = hs.length ? hs[hs.length - 1] : null; hs.push({ at: now, hp: p.hp }); if (hs.length > 3) hs.shift(); pdHist.set(p.sid, hs);
      L.push(p);
    }
    if (pdHist.size > 400) pdHist.clear();
    pdAll = { at: now, v: L, p: null }; return L;
  }, (e) => { pdAll.p = null; throw e; });
  return pdAll.p;
}
async function pvpNear(env, pl, b) {
  if (RCON_AUTO_OFF) return [{ ok: false, code: 'off', message: 'Tạm tắt (không hỏi thẳng máy chủ) — khoá PvP dùng nhật ký sát thương của web.' }, 200];
  if (!env.RCON_PASS) return [{ ok: false, code: 'no_rcon', message: 'Trạm chưa có RCON.' }, 503];
  const sid = String(pl.s), R = 35; // mét
  let L; try { L = await rconAll(env); } catch (e) { return [{ ok: false, code: 'rcon', message: 'RCON: ' + String(e && e.message || e).slice(0, 80) }, 502]; }
  const me = L.find((p) => p.sid === sid);
  if (!me) return [{ ok: true, me: false, near: [], n: L.length }, 200];
  const near = [];
  for (const p of L) {
    if (p.sid === sid) continue;
    const d = Math.sqrt((p.x - me.x) ** 2 + (p.y - me.y) ** 2 + (p.z - me.z) ** 2) / 100;
    if (d > R) continue;
    const drop = p.prev && p.prev.hp != null && p.hp != null && Date.now() - p.prev.at < 20e3 ? Math.round((p.prev.hp - p.hp) * 1000) / 10 : null;
    near.push({ d: Math.round(d * 10) / 10, cls: p.cls, drop });
  }
  near.sort((x, y) => x.d - y.d);
  return [{ ok: true, me: true, near: near.slice(0, 5), n: L.length, at: pdAll.at }, 200];
}

// ================= THANH TOÁN TỰ ĐỘNG (chuyển khoản QR + SePay) — 5/12/2026 =================
// Người chơi bấm MUA trong app → Trạm tạo đơn (mã VNUTxxxxxxxx) → app hiện QR (số tiền + nội dung = mã đơn)
// → người chơi chuyển khoản → SePay báo về /v1/pay/sepay (kèm khoá API) → Trạm cấp mã kích hoạt (ký bằng khoá bán hàng riêng
// của Trạm, cộng dồn vào hạn đang có) → app hỏi /v1/pay/status thấy "paid" → tự kích hoạt.
// Cấu hình (Cloudflare, dự án Trạm): secret SEPAY_KEY (khoá API webhook của SePay) · biến PAY_BANK (mã ngân hàng, vd MBBank)
// · PAY_ACC (số tài khoản) · PAY_NAME (tên chủ tài khoản) · PAY_PKGS (tuỳ chọn, JSON [{"days":30,"vnd":399000}])
// (mặc định: 7 ngày 149.000đ · 30 ngày 399.000đ) · PAY_TEST_VND (tuỳ chọn, chỉ lúc thử: thêm gói 1 ngày giá nhỏ — xoá đi sau khi thử xong).
const PAY_DEF = [{ days: 1, vnd: 49000 }, { days: 7, vnd: 149000 }, { days: 30, vnd: 399000 }]; // 5/12: gói 1 ngày 49k + 7 ngày 149k + 30 ngày 399k
const TRIAL_MS = 3600e3; // dùng thử miễn phí 1 giờ — mỗi Steam ID 1 lần, mỗi IP 1 lần / 30 ngày (TRIAL_OFF=1 để tắt)
function payCfg(env) {
  let pkgs = PAY_DEF;
  try { if (env.PAY_PKGS) { const a = JSON.parse(env.PAY_PKGS); if (Array.isArray(a)) { const L = a.filter((p) => p && Number(p.days) > 0 && Number(p.vnd) >= 1000).map((p) => ({ days: Math.floor(Number(p.days)), vnd: Math.floor(Number(p.vnd)) })); if (L.length) pkgs = L; } } } catch (e) {}
  pkgs = pkgs.slice(0, 6);
  const tv = Math.floor(Number(env.PAY_TEST_VND) || 0);
  if (tv >= 1000) pkgs = pkgs.concat([{ days: 1, vnd: tv, test: true }]);
  return { bank: String(env.PAY_BANK || '').trim(), acc: String(env.PAY_ACC || '').replace(/\s+/g, ''), name: String(env.PAY_NAME || '').trim(), pkgs, ready: !!(env.KV && env.SEPAY_KEY && env.PAY_BANK && env.PAY_ACC) };
}
const b64uOf = (buf) => { const b = new Uint8Array(buf); let x = ''; for (let i = 0; i < b.length; i++) x += String.fromCharCode(b[i]); return btoa(x).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, ''); };
let shopMem = null;
// khoá bán hàng của Trạm: tự tạo 1 lần, lưu trong KV (không rời Cloudflare); app nhúng khoá công khai (x, y) để kiểm mã
async function shopKey(env, create) {
  if (shopMem) return shopMem;
  if (!env.KV) return null;
  let j = null, kvErr = false; try { j = await env.KV.get('shopkey', 'json'); } catch (e) { kvErr = true; }
  const CK = 'https://vnut-tram.internal/shopkey-pub'; // 6/12: KV hết lượt đọc → vẫn kiểm được mã do Trạm cấp nhờ khoá công khai lưu ở bộ nhớ đệm của Cloudflare
  if (j && j.x) { try { await caches.default.put(CK, new Response(JSON.stringify({ x: j.x, y: j.y }), { headers: { 'cache-control': 'max-age=2592000' } })); } catch (e) {} }
  else if (!create) { try { const m = await caches.default.match(CK); const pj = m && (await m.json()); if (pj && pj.x) { const pubk = await crypto.subtle.importKey('jwk', { kty: 'EC', crv: 'P-256', x: pj.x, y: pj.y, ext: true }, { name: 'ECDSA', namedCurve: 'P-256' }, false, ['verify']); return { pub: pubk, x: pj.x, y: pj.y, priv: null }; } } catch (e) {} }
  if (!j && create && !kvErr) {
    const kp = await crypto.subtle.generateKey({ name: 'ECDSA', namedCurve: 'P-256' }, true, ['sign', 'verify']);
    const k = await crypto.subtle.exportKey('jwk', kp.privateKey);
    j = { x: k.x, y: k.y, d: k.d, at: Date.now() };
    await env.KV.put('shopkey', JSON.stringify(j));
  }
  if (!j || !j.d) return null;
  const P = { name: 'ECDSA', namedCurve: 'P-256' };
  const priv = await crypto.subtle.importKey('jwk', { kty: 'EC', crv: 'P-256', x: j.x, y: j.y, d: j.d, ext: true }, P, false, ['sign']);
  const pubk = await crypto.subtle.importKey('jwk', { kty: 'EC', crv: 'P-256', x: j.x, y: j.y, ext: true }, P, false, ['verify']);
  shopMem = { priv, pub: pubk, x: j.x, y: j.y }; return shopMem;
}
/* 11/12 (z35): DÙNG THỬ TỰ ĐỘNG NUÔI 5 NGÀY ĐẦU — tính từ lần đầu tài khoản Steam dùng app (KV fs:<sid>).
   Mã miễn phí (t:'free') vẫn là "chứng minh thư" cho mọi mục khác, nhưng chỉ mở Tự động nuôi tới ae (= lần đầu + 5 ngày).
   Hết 5 ngày → các lệnh của Tự động nuôi cần mã đã mua (t:'shop'), mã dùng thử 1 giờ (t:'trial') hoặc mã do chủ server cấp. */
const AUTO_FREE_DAYS = 5;
async function firstSeen(env, sid, hint) {
  const now = Math.floor(Date.now() / 1000); let fs = 0;
  if (env.KV) { try { fs = Number(await env.KV.get('fs:' + sid)) || 0; } catch (e) {} }
  if (!fs) { fs = Math.min(now, Number(hint) > 1.7e9 ? Number(hint) : now); if (env.KV) { try { await env.KV.put('fs:' + sid, String(fs)); } catch (e) {} } }
  return fs;
}
async function autoEnd(env, pl) { return Number(pl.ae) > 0 ? Number(pl.ae) : (await firstSeen(env, String(pl.s), pl.i)) + AUTO_FREE_DAYS * 86400; }
const AUTO_PATHS = new Set(['/v1/svc', '/v1/care', '/v1/feed', '/v1/grow', '/v1/sex', '/v1/tp', '/v1/tppt']); // 16/12 20:39: bỏ /v1/autofreeze, /v1/refund, /v1/rfsnap — đó là quyền lợi Gói Cao Cấp 999 (tự kiểm tra gói), không phải gói Tự động nuôi
async function autoGate(env, pl, S, path) {
  if (!AUTO_PATHS.has(path) || pl.t !== 'free' || (S && S.owners && S.owners.includes(String(pl.s)))) return null;
  const ae = await autoEnd(env, pl);
  if (Date.now() / 1000 < ae) return null;
  return [{ ok: false, code: 'need_member', message: 'Đã hết 5 ngày dùng thử Tự động nuôi — mua gói Tự động nuôi để dùng tiếp.' }, 402];
}
async function shopIssue(env, sid, name, e, kind, extra) {
  const k = await shopKey(env, false); if (!k || !k.priv) throw new Error('Trạm chưa có khoá bán hàng.');
  const pl = Object.assign({ s: sid, e, i: Math.floor(Date.now() / 1000), t: kind || 'shop' }, extra || {}); if (name) pl.n = String(name).slice(0, 32);
  const body = new TextEncoder().encode(JSON.stringify(pl));
  const sig = await crypto.subtle.sign(ECDSA, k.priv, body);
  return 'VNUT1.' + b64uOf(body) + '.' + b64uOf(sig);
}
const payQr = (C, vnd, des) => 'https://qr.sepay.vn/img?acc=' + encodeURIComponent(C.acc) + '&bank=' + encodeURIComponent(C.bank) + '&amount=' + vnd + '&des=' + encodeURIComponent(des);
async function payLog(env, row) {
  try { const L = (await env.KV.get('paylog', 'json')) || []; L.unshift(Object.assign({ at: Date.now() }, row)); await env.KV.put('paylog', JSON.stringify(L.slice(0, 300))); } catch (e) {}
  // 6/12: sổ thanh toán riêng (chỉ tiền vào + giao quyền lợi) cho tab NHẬT KÝ THANH TOÁN của chủ — giữ 2.000 dòng
  if (PAYHIST_K.has(row.k)) { try { let H = await env.KV.get('payhist', 'json'); if (H) H.unshift(Object.assign({ at: Date.now() }, row)); else H = await payHistGet(env); /* lần đầu: nhật ký cũ đã có dòng này */ await env.KV.put('payhist', JSON.stringify(H.slice(0, 2000))); } catch (e) {} }
}
const PAYHIST_K = new Set(['alt_undo', 'alt_claim', 'pp_fail', 'alt_on', 'alt_off', 'paid', 'mem_paid', 'ultra_paid', 'short', 'extra', 'no_code', 'no_order', 'other_acc', 'trial', 'ultra_owner_give', 'ultra_regive', 'ultra_hold_amb', 'ultra_owner_fail', 'ultra_regive_fail', 'ultra_api_down', 'ultra_api_back', 'ultra_auto_on']);
async function payHistGet(env) {
  let H = await env.KV.get('payhist', 'json');
  if (!H) { H = ((await env.KV.get('paylog', 'json')) || []).filter((r) => r && PAYHIST_K.has(r.k)); } // lần đầu: lấy từ nhật ký cũ (300 dòng gần nhất)
  return H;
}
// 6/12: sổ tay cũ của chủ (chép từ ảnh vở ghi tay, đơn vị nghìn đồng, không ghi ngày) — 3 cột, bỏ 2 dòng bị gạch ở cột 1
const PAY_BOOK1 = [[249, 500, 299, 49, 500, 249, 100, 249, 299, 1000, 500, 99, 299, 99, 249, 170, 2200, 50, 99],
  [99, 249, 299, 100, 250, 250, 250, 500, 100, 100, 249, 170, 100, 500, 50, 100, 99, 99, 400, 400, 399],
  [600, 100, 850, 50, 500, 250, 300, 50, 249, 200, 249, 249, 299, 600, 500, 1000, 1000, 200, 450, 100]];
function payBookRows() { const out = []; PAY_BOOK1.forEach((col, ci) => col.forEach((v, ri) => out.push({ at: 0, kind: 'manual', sid: '', name: '', amt: v * 1000, code: '', tx: '', pkg: 'Sổ tay · cột ' + (ci + 1) + ' dòng ' + (ri + 1), st: 'Ghi tay (không rõ ngày)', ok: 1 }))); return out; }
// lệnh 'payhist' của app chủ: trả các dòng đã dịch sẵn tên gói / trạng thái
async function payHistView(env) {
  const H = await payHistGet(env), M = memCfg(env), pn = {}; M.pkgs.forEach((p) => { pn[p.k] = p.name; }); MEM_DEF.forEach((p) => { if (!pn[p.k]) pn[p.k] = p.name; });
  const giv = {}; for (const r of H) if (r.code && (r.k === 'ultra_owner_give' || r.k === 'ultra_regive')) giv[r.code] = giv[r.code] || r.k;
  const rows = [];
  for (const r of H) {
    const b = { at: r.at, sid: r.sid || '', name: r.name || '', amt: Number(r.amt) || 0, code: r.code || '', tx: r.tx || '' };
    if (r.k === 'paid') rows.push(Object.assign(b, { kind: 'auto', pkg: r.test ? 'Tự Động Nuôi · gói thử' : 'Tự Động Nuôi · ' + (r.days === 1 ? '24 giờ' : r.days + ' ngày'), st: 'Đã kích hoạt', ok: 1 }));
    else if (r.k === 'mem_paid') rows.push(Object.assign(b, { kind: 'mem', pkg: pn[r.pk] || r.pk || 'Gói thành viên', st: r.err ? 'Đã nhận tiền · lỗi cấp quyền: ' + String(r.err).slice(0, 60) : 'Đã kích hoạt', ok: r.err ? 0 : 1 }));
    else if (r.k === 'ultra_paid') { const g = !r.err || giv[r.code]; rows.push(Object.assign(b, { kind: 'ultra', pkg: 'Nạp ' + (r.pts || '?') + ' ULTRA', st: !r.err ? 'Đã cộng ULTRA · qua API Synstack' : giv[r.code] === 'ultra_owner_give' ? 'Đã cộng ULTRA · qua app (web quản trị) · API lỗi lúc tiền về' : giv[r.code] ? 'Đã cộng ULTRA · qua API Synstack (cộng bù)' : 'Chờ cộng ULTRA · ' + String(r.err).replace(/^Chưa cộng được ULTRA\s*/, 'API Synstack lỗi ').slice(0, 70), ok: g ? 1 : 0 })); }
    else if (r.k === 'short') rows.push(Object.assign(b, { kind: 'bad', pkg: 'Chuyển thiếu', st: 'Thiếu tiền · cần ' + (Number(r.need) || 0).toLocaleString('vi-VN') + 'đ', ok: 0 }));
    else if (r.k === 'extra') rows.push(Object.assign(b, { kind: 'bad', pkg: 'Chuyển thêm', st: 'Đơn đã trả rồi · tiền dư', ok: 0 }));
    else if (r.k === 'no_code') rows.push(Object.assign(b, { kind: 'bad', pkg: 'Không có mã đơn', st: 'Nội dung: ' + String(r.content || '').slice(0, 60), ok: 0 }));
    else if (r.k === 'no_order') rows.push(Object.assign(b, { kind: 'bad', pkg: 'Mã đơn không tồn tại', st: 'Đơn hết hạn / sai mã', ok: 0 }));
    else if (r.k === 'other_acc') rows.push(Object.assign(b, { kind: 'bad', pkg: 'Sai tài khoản nhận', st: 'Tiền vào tài khoản khác', ok: 0 }));
    else if (r.k === 'trial') rows.push(Object.assign(b, { kind: 'trial', pkg: 'Dùng thử Tự Động Nuôi 1 giờ', st: 'Miễn phí', ok: 1 }));
    else if (r.k === 'ultra_owner_fail') rows.push(Object.assign(b, { kind: 'err', pkg: 'Nạp ' + (r.pts || '?') + ' ULTRA', st: 'Cộng qua app (web quản trị) lỗi: ' + String(r.err || '').slice(0, 70) + (r.hold ? ' · đã giữ lại, cộng tay' : ' · sẽ thử lại'), ok: 0 }));
    else if (r.k === 'ultra_regive_fail') rows.push(Object.assign(b, { kind: 'err', pkg: 'Nạp ' + (r.pts || '?') + ' ULTRA', st: 'Cộng qua API Synstack lỗi: ' + String(r.err || '').replace(/^Chưa cộng được ULTRA\s*/, '').slice(0, 70), ok: 0 }));
    else if (r.k === 'ultra_api_down') rows.push(Object.assign(b, { kind: 'err', pkg: 'API Synstack lỗi / bảo trì', st: 'Chuyển sang cộng qua app (web quản trị) · ' + String(r.why || '').slice(0, 50), ok: 0 }));
    else if (r.k === 'ultra_api_back' || r.k === 'ultra_auto_on') rows.push(Object.assign(b, { kind: 'sys', pkg: 'API Synstack hoạt động lại', st: 'Cộng ULTRA lại qua API Synstack', ok: 1 }));
    else if (r.k === 'pp_fail') rows.push(Object.assign(b, { kind: 'err', pkg: 'PayPal / thẻ quốc tế', st: 'Chưa thu được tiền · ' + String(r.why || r.st || '').slice(0, 60), ok: 0 }));
    else if (r.k === 'alt_on' || r.k === 'alt_off') rows.push(Object.assign(b, { kind: 'sys', pkg: r.k === 'alt_on' ? 'Ngân hàng 1 bảo trì' : 'Ngân hàng 1 hoạt động lại', st: r.k === 'alt_on' ? 'Đơn mới mặc định ngân hàng 2 · admin duyệt' : 'Người chơi chọn được cả 2 ngân hàng', ok: 1 }));
    else if (r.k === 'ultra_hold_amb') rows.push(Object.assign(b, { kind: 'bad', pkg: 'Nạp ' + (r.pts || '?') + ' ULTRA', st: 'Giữ lại — kiểm tra ví rồi cộng tay', ok: 0 }));
  }
  for (const x of rows) if (String(x.tx || '').startsWith('alt-manual')) { x.st += ' · ngân hàng 2 (admin duyệt)'; x.tx = ''; } else if (String(x.tx || '').startsWith('pp-')) { x.st += ' · PayPal / thẻ quốc tế'; }
  return [{ ok: true, now: Date.now(), rows: rows.slice(0, 1500).concat(payBookRows()) }, 200];
}
// tạo đơn: { sid, name, pkg, cur } — không cần mã kích hoạt (người chưa có mã vẫn mua được); mã cấp ra gắn đúng Steam ID trong đơn
async function payNew(env, b) {
  // 13/12 tối: mở lại gói Tự Động Nuôi (11/12 khoá cùng các gói khác khi cắt Synstack; cấp mã kích hoạt do Trạm tự ký, không cần Synstack)
  const C = payCfg(env);
  if (!C.ready) return [{ ok: false, code: 'off', message: 'Chủ server chưa mở thanh toán tự động.' }, 503];
  const sid = String(b.sid || '');
  if (!/^7656119\d{10}$/.test(sid)) return [{ ok: false, message: 'Steam ID không hợp lệ.' }, 400];
  const S = await getSec(env);
  if (S.ban.includes(sid)) return [{ ok: false, code: 'banned', message: 'Steam ID này đã bị chủ server khoá.' }, 403];
  const i = Math.max(0, Math.min(C.pkgs.length - 1, Math.floor(Number(b.pkg) || 0))), pk = C.pkgs[i];
  let curE = 0;
  if (b.cur) { const pl = await verifyCode(b.cur, env); if (pl && String(pl.s) === sid) { if (Number(pl.e) === 0) return [{ ok: false, code: 'forever', message: 'Tài khoản này đang được dùng vĩnh viễn — không cần mua.' }, 409]; curE = Number(pl.e) || 0; } }
  // 5/12: bỏ chờ 8 giây giữa 2 lần tạo đơn (chủ server yêu cầu) — vẫn còn giới hạn 90 yêu cầu/phút mỗi IP
  const rnd = new Uint32Array(1); crypto.getRandomValues(rnd);
  const code = 'VNUT' + String(10000000 + (rnd[0] % 90000000));
  const name = nmStr(b.name).replace(/[\x00-\x1f<>]/g, '').slice(0, 32);
  const ord = { code, sid, name, days: pk.days, vnd: pk.vnd, test: !!pk.test, curE, at: Date.now(), st: 'pending', paid: 0 };
  await env.KV.put('ord:' + code, JSON.stringify(ord), { expirationTtl: 7 * 86400 });
  return await payAlt(env, [{ ok: true, order: code, vnd: pk.vnd, days: pk.days, test: !!pk.test, bank: C.bank, acc: C.acc, holder: C.name, des: code, qr: payQr(C, pk.vnd, code), ttl: 7 * 86400 }, 200], code);
}
async function payInfo(env, b) {
  const C = payCfg(env);
  let trial = !env.TRIAL_OFF && !!env.KV;
  if (trial && b && /^7656119\d{10}$/.test(String(b.sid || ''))) { try { if (await env.KV.get('trial:' + b.sid)) trial = 'used'; } catch (e) {} }
  return [{ ok: true, ready: C.ready, pkgs: C.pkgs.map((p) => ({ days: p.days, vnd: p.vnd, test: !!p.test })), bank: C.ready ? C.bank : undefined, trial, trial_min: TRIAL_MS / 60e3 }, 200];
}
// dùng thử 1 giờ: { sid, name } → mã kích hoạt hết hạn sau 1 giờ (ký bằng khoá bán hàng, t:'trial')
async function payTrial(env, b, ip) {
  if (env.TRIAL_OFF || !env.KV) return [{ ok: false, code: 'off', message: 'Chủ server đang tắt dùng thử.' }, 503];
  const sid = String(b.sid || '');
  if (!/^7656119\d{10}$/.test(sid)) return [{ ok: false, message: 'Steam ID không hợp lệ.' }, 400];
  if (!(await sidOwn(env, b, sid))) return SID_DENY;
  const S = await getSec(env);
  if (S.ban.includes(sid)) return [{ ok: false, code: 'banned', message: 'Steam ID này đã bị chủ server khoá.' }, 403];
  if (await env.KV.get('trial:' + sid)) return [{ ok: false, code: 'used', message: 'Tài khoản này đã dùng thử rồi — mỗi tài khoản chỉ được dùng thử 1 lần.' }, 409];
  if (await env.KV.get('licc:' + sid)) return [{ ok: false, code: 'bought', message: 'Tài khoản này đã từng mua — không cần dùng thử.' }, 409];
  const ipk = 'trialip:' + String(ip || 'x').slice(0, 64);
  if (await env.KV.get(ipk)) return [{ ok: false, code: 'used_ip', message: 'Máy / mạng này đã dùng thử cho tài khoản khác rồi.' }, 409];
  const wait = throttle('trial:' + sid, 8e3);
  if (wait) return [{ ok: false, code: 'too_soon', retry_in: wait, message: 'Thử lại sau ' + wait + ' giây.' }, 429];
  const e = Math.floor((Date.now() + TRIAL_MS) / 1000);
  const name = nmStr(b.name).replace(/[\x00-\x1f<>]/g, '').slice(0, 32);
  let lic; try { lic = await shopIssue(env, sid, name, e, 'trial'); } catch (x) { return [{ ok: false, message: String(x && x.message || x) }, 503]; }
  await env.KV.put('trial:' + sid, JSON.stringify({ at: Date.now(), e, ip: ipk.slice(8) }));
  await env.KV.put(ipk, sid, { expirationTtl: 30 * 86400 });
  await payLog(env, { k: 'trial', sid, name });
  return [{ ok: true, license: lic, e }, 200];
}
// 6/12: app hỏi trạng thái đơn mỗi vài giây — nhớ kết quả 'chưa trả' 15 giây trong bộ nhớ để Trạm không hết lượt đọc KV trong ngày (100k/ngày)
const payStMem = new Map();
async function payStatus(env, b) {
  const code = String(b.order || '').toUpperCase(), c = payStMem.get(code);
  if (c && Date.now() - c.at < 15e3) return c.r;
  const r = await payStatus0(env, b);
  if (r && r[0] && r[0].ok && r[0].st !== 'paid') { if (payStMem.size > 3000) payStMem.clear(); payStMem.set(code, { at: Date.now(), r }); } else payStMem.delete(code);
  return r;
}
async function payStatus0(env, b) {
  const code = String(b.order || '').toUpperCase();
  if (!/^VNUT\d{8}$/.test(code) || !env.KV) return [{ ok: false, message: 'Mã đơn không hợp lệ.' }, 400];
  const o = await env.KV.get('ord:' + code, 'json');
  if (!o) return [{ ok: false, code: 'gone', message: 'Không còn đơn này (quá 7 ngày).' }, 404];
  if (o.kind === 'mem') return memStatusOf(env, o, code);
  if (o.kind === 'ultra') return ultraStatusOf(env, o, code);
  if (o.kind === 'gskin' || o.kind === 'gskinu' || o.kind === 'gauto') return [{ ok: true, kind: o.kind, order: code, st: o.st, vnd: o.vnd, paid: o.paid || 0, days: o.days, perm: !!(o.perm || GSK.perm), pkg: o.k, pname: o.pname, e: o.e || null, err: o.err || undefined }, 200];
  if (o.st === 'paid' && !o.lic) { // đã nhận tiền nhưng lúc đó chưa cấp được mã → cấp lại
    try { o.lic = await shopIssue(env, o.sid, o.name, o.e); delete o.err; await env.KV.put('ord:' + code, JSON.stringify(o), { expirationTtl: 30 * 86400 }); await env.KV.put('licc:' + o.sid, o.lic); } catch (e) { o.err = String(e && e.message || e); }
  }
  return [{ ok: true, order: code, st: o.st, vnd: o.vnd, paid: o.paid || 0, days: o.days, e: o.e || null, license: o.st === 'paid' ? (o.lic || null) : null, err: o.err || undefined }, 200];
}
// mã mua gần nhất của 1 Steam ID (cài lại app / máy khác)
const payMineMem = new Map();
// 21/12: cửa chỉ hỏi Steam ID → bắt kèm mã đăng nhập Steam (hoặc mã kích hoạt) của ĐÚNG Steam ID đó, không thì ai biết Steam ID cũng gọi thay được
async function sidOwn(env, b, sid) { try { const pl = await verifyCode(b && (b.idc || b.code), env); return !!(pl && String(pl.s) === String(sid)); } catch (e) { return false; } }
const SID_STRICT = true; // bật khi app 9.23 (gửi kèm mã) đã phát hành — nhiệm vụ + trợ lý AI
const SID_DENY = [{ ok: false, code: 'need_login', message: 'Cập nhật app lên bản mới nhất rồi đăng nhập Steam lại.' }, 403];
async function payMine(env, b) {
  const sid = String(b.sid || ''); if (!/^7656119\d{10}$/.test(sid) || !env.KV) return [{ ok: false, message: 'Steam ID không hợp lệ.' }, 400];
  if (!(await sidOwn(env, b, sid))) return SID_DENY;
  const c = payMineMem.get(sid); if (c && Date.now() - c.at < 300e3) return [{ ok: true, license: c.lic }, 200]; // 6/12: nhớ 5 phút, đỡ tốn lượt đọc KV
  const lic = await env.KV.get('licc:' + sid);
  if (payMineMem.size > 3000) payMineMem.clear(); payMineMem.set(sid, { at: Date.now(), lic: lic || null });
  return [{ ok: true, license: lic || null }, 200];
}
function payEq(a, b) { a = String(a); b = String(b); if (a.length !== b.length) return false; let r = 0; for (let i = 0; i < a.length; i++) r |= a.charCodeAt(i) ^ b.charCodeAt(i); return r === 0; }
// webhook SePay: header "Authorization: Apikey <SEPAY_KEY>" · body { id, transferType, transferAmount, code, content, accountNumber, referenceCode, ... }
async function paySepay(env, req) {
  const R = (o, s) => new Response(JSON.stringify(o), { status: s || 200, headers: { 'Content-Type': 'application/json' } });
  if (!env.SEPAY_KEY || !env.KV) return R({ success: false, message: 'not configured' }, 503);
  const auth = String(req.headers.get('Authorization') || '').trim();
  const key = auth.replace(/^(Apikey|Bearer)\s+/i, '').replace(/^Apikey\s+/i, '');
  if (!payEq(key, String(env.SEPAY_KEY))) return R({ success: false, message: 'unauthorized' }, 401);
  let d = null; try { d = await req.json(); } catch (e) { return R({ success: false, message: 'bad json' }, 400); }
  if (!d || String(d.transferType || '').toLowerCase() !== 'in') return R({ success: true });
  const C = payCfg(env);
  const txid = String(d.id || d.referenceCode || '');
  if (txid) { if (await env.KV.get('tx:' + txid)) return R({ success: true, dup: true }); await env.KV.put('tx:' + txid, '1', { expirationTtl: 60 * 86400 }); }
  const amt = Math.floor(Number(d.transferAmount) || 0);
  const pick = (s) => { const m = String(s || '').toUpperCase().replace(/[^A-Z0-9]/g, ' ').match(/(?:VNUT|TIENSINHHOAT2027)\s?(\d{8})/); return m ? 'VNUT' + m[1] : ''; }; // 5/12: nội dung CK hiện cho người chơi là TIENSINHHOAT2027 + 8 số của mã đơn
  const code = pick(d.code) || pick(d.content) || pick(d.description);
  const accs = [d.accountNumber, d.subAccount].filter(Boolean).map((x) => String(x).replace(/\s+/g, '').toUpperCase()); // BIDV qua SePay: tiền vào tài khoản ảo (subAccount, vd 96247TUNGLAM)
  if (C.acc && accs.length && !accs.includes(C.acc.toUpperCase())) { await payLog(env, { k: 'other_acc', tx: txid, amt, code }); return R({ success: true }); }
  if (!code) { await payLog(env, { k: 'no_code', tx: txid, amt, content: String(d.content || '').slice(0, 120) }); return R({ success: true }); }
  await payApply(env, code, txid, amt);
  return R({ success: true });
}

// 6/12: xử lý 1 khoản tiền vào cho đơn `code` (dùng chung cho SePay tự báo và chủ bấm "Đã nhận tiền" ở tài khoản dự phòng)
async function payApply(env, code, txid, amt) {
  const o = await env.KV.get('ord:' + code, 'json');
  if (!o) { await payLog(env, { k: 'no_order', tx: txid, amt, code }); return; }
  if (o.st === 'paid') { await payLog(env, { k: 'extra', tx: txid, amt, code, sid: o.sid }); return; }
  o.paid = (o.paid || 0) + amt; o.tx = (o.tx || []).concat(txid).slice(-5);
  if (o.paid < o.vnd) { o.st = 'short'; await env.KV.put('ord:' + code, JSON.stringify(o), { expirationTtl: 30 * 86400 }); await payLog(env, { k: 'short', tx: txid, amt, code, sid: o.sid, name: o.name, need: o.vnd }); await dsNotify(env, o, code); return; }
  if (o.kind === 'mem') { await memPaid(env, o, code, txid, amt); await dsNotify(env, o, code); return; }
  if (o.kind === 'ultra') { await ultraPaid(env, o, code, txid, amt); await dsNotify(env, o, code); return; }
  if (o.kind === 'gskin' || o.kind === 'gskinu' || o.kind === 'gauto') { await gskPaid(env, o, code, txid, amt); return; } // 13/12: skin bang · z176: gauto (tự động)
  const now = Math.floor(Date.now() / 1000);
  const lastE = Number((await env.KV.get('lice:' + o.sid)) || 0) || 0;
  const base = Math.max(now, Number(o.curE) || 0, lastE);
  o.e = base + o.days * 86400; o.st = 'paid'; o.paidAt = Date.now();
  await env.KV.put('lice:' + o.sid, String(o.e));
  try { o.lic = await shopIssue(env, o.sid, o.name, o.e); await env.KV.put('licc:' + o.sid, o.lic); } catch (e) { o.lic = null; o.err = String(e && e.message || e); }
  await env.KV.put('ord:' + code, JSON.stringify(o), { expirationTtl: 30 * 86400 });
  if (Number(o.days) === 30 && !o.test) { try { await garBonus(env, o, code); } catch (e) { o.gbErr = String(e && e.message || e).slice(0, 120); } await env.KV.put('ord:' + code, JSON.stringify(o), { expirationTtl: 30 * 86400 }); }
  await payLog(env, { k: 'paid', tx: txid, amt, code, sid: o.sid, name: o.name, days: o.days, e: o.e, test: o.test || undefined, gb: o.gb || undefined, gbErr: o.gbErr || undefined });
  await dsNotify(env, o, code);
}
// 16/12 16:33 (chủ server): GÓI TỰ ĐỘNG NUÔI 30 NGÀY TẶNG +2 SLOT GARA — cộng dồn trên số slot đang có (3 → 5, 5 → 7, 7 → 9, 9 → 11, 11 → 13),
// trong 30 ngày tính từ lúc thanh toán; hết hạn tự gỡ vai trò như gói gara (về mức cũ). Chỉ đơn mua từ 16/12 16:40 trở đi.
// Cấp bằng đúng vai trò Discord của mức kế tiếp (giống mua thêm Garage 2), ghi vào danh sách gói thành viên để tự gỡ khi hết hạn.
async function garBonus(env, o, code, days, src) {
  days = days || 30;
  const M = memCfg(env); await memRoles(env, M); await garStackLoad(env);
  const uid = String(o.uid || (await ipDiscordOf(env, o.sid)) || '');
  if (!/^\d{15,21}$/.test(uid)) { o.gbErr = 'chưa liên kết Discord'; return; }
  const mem = await dc(env, 'GET', '/guilds/' + M.guild + '/members/' + uid);
  if (!mem.ok) { o.gbErr = 'không đọc được Discord (' + mem.st + ')'; return; }
  const have = mem.j && Array.isArray(mem.j.roles) ? mem.j.roles.map(String) : [], cur = garCapOfRoles(M, have);
  let k = '', rid = '';
  if (cur === GAR_BASE) { const g2 = M.pkgs.find((x) => x.k === 'g2'); if (g2 && g2.role) { k = 'g2'; rid = String(g2.role); } }
  else { const lv = GAR_STACK.find((x) => x.cap === cur + 2); if (lv && lv.rid && lv.on) { k = lv.k; rid = lv.rid; } }
  if (!rid) { o.gbErr = 'đang ' + cur + ' chỗ — không có mức ' + (cur + 2) + ' chỗ để cộng'; return; }
  const now = Math.floor(Date.now() / 1000), L = await memListGet(env);
  let m = L.find((x) => x.sid === o.sid && x.k === k && !x.off);
  const e = Math.max(now, m ? Number(m.e) || 0 : 0) + days * 86400;
  if (m) { m.e = e; m.uid = uid; } else { m = { sid: o.sid, uid, k, rid, e, src: src || ('auto30:' + code) }; L.push(m); }
  await env.KV.put('memlist', JSON.stringify(L));
  const r = await memRole(env, uid, rid, true);
  try { GAR_ROLE.delete(o.sid); } catch (x) {}
  o.gb = { from: cur, to: cur + 2, k, e };
  if (!r.ok) o.gbErr = 'chưa gán được vai trò Discord (' + r.st + ') — Trạm gán lại ở vòng quét';
}

// 19/12 22:24 (chủ server): NGƯỜI ĐĂNG NHẬP APP LẦN ĐẦU được MIỄN PHÍ +2 slot gara 15 ngày (1 lần / tài khoản Steam).
// "Lần đầu" = lần đầu Trạm thấy tài khoản này (KV fs:<sid>) từ lúc bật tính năng trở đi. Cấp bằng vai trò Discord như gói gara
// → cần đã liên kết Discord; chưa liên kết thì 10 phút thử lại 1 lần cho tới khi cấp được. Hết 15 ngày vòng quét gói tự gỡ.
const GFREE_FROM = Math.floor(Date.parse('2026-12-19T22:24:00+07:00') / 1000), GFREE_DAYS = 15, gfreeMem = new Map();
async function garFree(env, sid) {
  if (!env.KV || !env.ISLEPILOT_API_KEY || !/^7656119\d{10}$/.test(sid)) return;
  const now = Date.now(), c = gfreeMem.get(sid);
  if (c && (c.done || now - c.at < 600e3)) return;
  gfreeMem.set(sid, { at: now }); if (gfreeMem.size > 5000) gfreeMem.clear();
  const fs = Number(await env.KV.get('fs:' + sid)) || 0;
  if (!fs || fs < GFREE_FROM) { if (fs) gfreeMem.set(sid, { done: 1 }); return; }
  if (await env.KV.get('gfree:' + sid)) { gfreeMem.set(sid, { done: 1 }); return; }
  const L0 = await memListGet(env), tay = L0.find((x) => x && x.sid === sid && x.k === 'g2' && x.man && !x.off && x.e > now / 1000); // 23/12: chủ server đã cộng tay 2 slot → coi như đã nhận, không cộng chồng
  if (tay) { await env.KV.put('gfree:' + sid, JSON.stringify({ at: Math.floor(now / 1000), man: 1 })); gfreeMem.set(sid, { done: 1 }); return; }
  const o = { sid };
  await garBonus(env, o, '', GFREE_DAYS, 'free15');
  if (!o.gb) return; // chưa liên kết Discord / chưa đọc được → lần sau thử lại
  await env.KV.put('gfree:' + sid, JSON.stringify({ at: Math.floor(now / 1000), gb: o.gb }));
  gfreeMem.set(sid, { done: 1 });
  try { await payLog(env, { k: 'gfree', sid, gb: o.gb }); } catch (e) {}
}

// ===== 5/12: GÓI THÀNH VIÊN — Trạm tự bán (QR SePay như gói Tự động nuôi), trao quyền lợi bằng vai trò Discord (bot VNUT Tram) =====
// web vietnamultra.com đã gắn quyền lợi theo vai trò: Gói Garage 2/7 + Gói Cao Cấp → thêm chỗ gara; Skin Nâng Cao; Battle Pass Premium.
// Hết hạn → Trạm tự gỡ vai trò (quét khi có người gọi /v1/mem/* hoặc /v1/pay/*). Biến: DISCORD_BOT_TOKEN (secret), DISCORD_GUILD, MEM_PKGS (tuỳ chọn).
const MEM_GUILD = '1550346707252936728';
const MEM_DEF = [
  { k: 'g2', name: 'Gói Mở Rộng Garage 2', vnd: 99000, days: 15, role: '1572474229486780546', perks: ['+2 chỗ gara (tổng 5 chỗ)'] },
  { k: 'g7', name: 'Gói Mở Rộng Garage 7', vnd: 299000, days: 30, role: '1572474378359279627', perks: ['+7 chỗ gara (tổng 10 chỗ)'] },
  { k: 'g17', name: 'Gói Mở Rộng Garage 17', vnd: 499000, days: 30, role: '1578818075849916626', rname: /garage\s*17/i, perks: ['+17 chỗ gara (tổng 20 chỗ)'] }, // vai trò tìm theo tên "Gói Garage 17"
  { k: 'skin', name: 'Skin Nâng Cao', vnd: 299000, days: 30, role: '1572474835345481850', off: true, perks: ['Mở khoá đủ tuỳ chỉnh tab NGOẠI HÌNH trong app: biến thể, hoạ tiết, chủ đề, vùng phai màu, nhập mã skin'] }, // 14/12: đặc quyền theo app
  { k: 'bp', name: 'Battle Pass Premium', vnd: 500000, days: 30, role: '1572474748737159270', perks: ['Mở hàng thưởng Premium của Battle Pass'] },
  { k: 'vip', name: 'Gói Cao Cấp + Battle Pass', vnd: 999000, days: 30, role: '1572475523026653304', perks: ['Battle Pass Premium', 'Skin Nâng Cao: mở khoá đủ Skin Studio (biến thể, hoạ tiết, chủ đề, vùng phai màu, nhập mã skin)', 'Gara chứa tổng 12 khủng long', '+20% ULTRA thưởng (nhiệm vụ, rương nhiệm vụ, bang hội, top trò chơi tuần)', 'Đổi đột biến miễn phí: 3 lượt mỗi ngày, mỗi lượt đổi được cả 4 ô đột biến chính của khủng long đang chơi', 'Cảnh báo nguy hiểm: Trợ lý AI nhắc ngay khi có khủng long lạ tới gần trong vòng 500 m (đồng đội đi cùng không bị báo mãi)', 'Khôi phục khủng long khi chết (giao tranh hay môi trường), mọi đời F0 → F3: spawn lại con non cùng loài → lên 88% và nhận lại toàn bộ đột biến cũ, 5 lần/ngày', 'Tự khoá tăng trưởng khi khủng long đạt 88% (tối đa 5 lần/ngày)', 'Mỗi ngày nhận 1 THẺ LỚN 88%: chọn đột biến rồi đưa khủng long đang chơi lên 88%', 'Mỗi ngày nhận 2 khủng long miễn phí bản 88%'] }, // 13/12: viết lại theo đúng những gì chạy trên server mới
];
// ===== 6/12: NẠP ULTRA — 1.000đ = 1 ULTRA (điểm Synstack 'points'), gói lớn có thưởng; tiền về Trạm tự cộng điểm vào ví theo Steam ID (không cần Discord)
const ULTRA_DEF = [
  { k: 'u20', name: 'Gói Nhỏ', vnd: 20000, pts: 20, bonus: 0 },
  { k: 'u50', name: 'Gói Vừa', vnd: 50000, pts: 50, bonus: 0 },
  { k: 'u100', name: 'Gói Lớn', vnd: 100000, pts: 110, bonus: 10 },
  { k: 'u200', name: 'Gói Khủng', vnd: 200000, pts: 230, bonus: 15 },
  { k: 'u500', name: 'Gói Siêu Khủng', vnd: 500000, pts: 600, bonus: 20 }
];
// 6/12: tự kiểm mỗi giờ xem khoá API đã được Synstack cho cộng/trừ điểm chưa (gửi lệnh cộng 0 điểm: không đổi ví).
// 403 = chưa có quyền; còn lại (vd 400 vì số điểm 0, hoặc 2xx) = đã qua bước quyền → tự mở bán nạp ULTRA.
async function ultraOn(env) {
  if (String(env.ULTRA_ON || '') === '0') return false;
  if (await ultraAuto(env)) return true; // Trạm tự cộng qua API
  try { return !!env.KV && Date.now() - (Number(await env.KV.get('ultra_mgr_at')) || 0) < ULTRA_MGR_TTL; } catch (e) { return false; } // hoặc app của chủ đang mở để cộng thay
}
// 6/12: khoá API chưa có quyền → app của chủ cộng thay (cách 2). Chỉ mở bán khi app chủ vừa hỏi Trạm trong 30 phút qua.
const ULTRA_MGR_TTL = 30 * 60e3, ULTRA_DAY_CAP = 2000;
// danh sách đơn đã nhận tiền mà chưa cộng ULTRA (tránh KV.list liên tục)
// ===== 6/12: NHIỆM VỤ — truy nã ngày · điểm danh · hành trình · đấu trường tuần. Quà = rương ULTRA (Trạm quay), cộng qua hàng đợi ULTRA của app chủ.
const QST_USER_DAY = 100, QST_SRV_DAY = 2000; // trần ULTRA / người / ngày · cả server / ngày · rương từ mức này chờ chủ duyệt
const QST_CHEST = { // giá trị rương nằm trong trần 100 ULTRA / người / ngày (tỉ lệ hiện công khai trong app phải đúng thật)
  go: { n: 'Rương Gỗ', v: [2, 3, 5, 8], w: [40, 30, 20, 10] },
  tim: { n: 'Rương Tím', v: [8, 12, 20, 35], w: [40, 30, 20, 10] },
  vang: { n: 'Rương Vàng', v: [25, 40, 60, 100], w: [40, 30, 20, 10] },
  ht: { n: 'Rương Huyền Thoại', v: [100], w: [100] },
};
const QST_UP = { go: 'tim', tim: 'vang', vang: 'ht', ht: 'ht' };
const QST_APEX = /tyranno|giga|spino|carcha|rex|deino|allo|tricera|stego|cama|anky|puerta|kentro|diablo/i;
const QST_POOL = [
  { id: 'apex', ic: '🦖', t: 'Săn đầu đàn', d: 'Hạ 1 khủng long cỡ lớn (Rex, Giga, Spino, Trike…) đang trên 75%', n: 1, c: 'tim' },
  { id: 'david', ic: '🐜', t: 'Kiến cắn voi', d: 'Hạ 1 khủng long đang lớn hơn bạn', n: 1, c: 'vang' },
  { id: 'blood', ic: '🩸', t: 'Mưa máu', d: 'Hạ 5 khủng long người chơi trong ngày', n: 5, c: 'tim' },
  { id: 'wild', ic: '🐗', t: 'Thợ săn hoang dã', d: 'Hạ 10 thú hoang trong ngày', n: 10, c: 'go', x: 2 },
  { id: 'mig', ic: '🧭', t: 'Dân di cư', d: 'Có mặt trong 1 vùng di cư đang mở', n: 1, c: 'go' },
  { id: 'run', ic: '🏃', t: 'Chạy marathon', d: 'Đi được 15 km trong ngày', n: 15, c: 'go' },
  { id: 'live', ic: '💀', t: 'Bất tử', d: 'Một đời sống liền 3 giờ', n: 180, c: 'tim', u: 'phút' },
  { id: 'nest', ic: '🥚', t: 'Làm cha mẹ', d: 'Làm 1 tổ trong ngày', n: 1, c: 'tim' },
  { id: 'ai', ic: '🤖', t: 'Hỏi trợ lý', d: 'Hỏi Trợ lý AI 1 câu trong ngày', n: 1, c: 'go' },
];
const QST_CHAP = [
  { id: 'c1', ic: '🐣', t: 'Chào đời', d: 'Chơi đời khủng long đầu tiên', k: 'lives', n: 1, c: 'go' },
  { id: 'c2', ic: '🍖', t: 'Miếng mồi đầu', d: 'Hạ khủng long đầu tiên', k: 'kills', n: 1, c: 'go' },
  { id: 'c3', ic: '🧬', t: 'Đổi máu', d: 'Chơi 5 loài khác nhau', k: 'species', n: 5, c: 'tim' },
  { id: 'c4', ic: '🔥', t: 'Bất diệt', d: 'Trùng sinh 3 lần', k: 'entombs', n: 3, c: 'tim' },
  { id: 'c5', ic: '⚔️', t: 'Kẻ săn mồi', d: 'Tổng 50 lần hạ khủng long lớn từ 50% trở lên', k: 'grown', n: 50, c: 'vang' },
  { id: 'c6', ic: '👑', t: 'Chúa tể đảo', d: 'Tổng 200 lần hạ và K/D trên 2', k: 'kills', n: 200, c: 'ht', kd: 2 },
];
const qstVn = (t) => new Date((t || Date.now()) + 7 * 3600e3);
const qstDay = (t) => qstVn(t).toISOString().slice(0, 10);
function qstWeek(t) { const d = qstVn(t); const wd = (d.getUTCDay() + 6) % 7; d.setUTCDate(d.getUTCDate() - wd); return d.toISOString().slice(0, 10); } // thứ Hai đầu tuần
function qstHash(s) { let h = 2166136261; for (let i = 0; i < s.length; i++) { h ^= s.charCodeAt(i); h = Math.imul(h, 16777619); } return h >>> 0; }
const QST_OFF = ['nest', 'mig']; // 16/12 20:53: web cũ tắt → server không báo được làm tổ / vùng di cư nên bỏ khỏi nhiệm vụ ngày
function qstPicks(day) { const ids = QST_POOL.filter((q) => q.id !== 'ai' && !QST_OFF.includes(q.id)).map((q) => q.id).sort((a, b) => qstHash(day + a) - qstHash(day + b)); return String(day) >= '2026-12-08' ? ids.slice(0, 2).concat('ai') : ids.slice(0, 3); } // 7/12: từ 8/12 luôn có nhiệm vụ Hỏi trợ lý AI
function qstGolden(t) { const h = qstVn(t).getUTCHours(); return h >= 20 && h < 22; }
function qstNum(v, max) { const x = Number(v); return isFinite(x) && x >= 0 ? Math.min(x, max || 1e9) : 0; }
function qstStats(b) { // số liệu app gửi (đọc từ web của chính người chơi) — chặn số vô lý
  const s = b && b.st || {}, c = b && b.cur || {}, k = b && b.kf || {};
  return {
    kills: qstNum(s.kills, 1e6), wild: qstNum(s.wild, 1e6), km: qstNum(s.km, 1e7), nests: qstNum(s.nests, 1e5), lives: qstNum(s.lives, 1e6),
    entombs: qstNum(s.entombs, 1e5), grown: qstNum(s.grown, 1e6), deaths: qstNum(s.deaths, 1e6), species: qstNum(s.species, 200),
    cur: qstNum(c.sec, 864000) * (c.on ? 1 : 0), apex: qstNum(k.apex, 50), david: qstNum(k.david, 50), mig: b && b.mig ? 1 : 0,
  };
}
function qstProg(q, S, P) { // tiến độ nhiệm vụ ngày = số hiện tại − mốc đầu ngày
  const B = P.b || S, d = (k) => Math.max(0, S[k] - (B[k] || 0));
  switch (q.id) {
    case 'apex': return S.apex; case 'david': return S.david; case 'blood': return S.rd ? S.rd.kills : d('kills'); case 'wild': return S.rd ? S.rd.wild : d('wild');
    case 'mig': return S.mig || (P.mg ? 1 : 0); case 'run': return Math.floor((S.rd ? S.rd.km : d('km')) * 10) / 10; case 'live': return Math.floor((S.rd ? Math.max(S.rd.best, S.cur) : S.cur) / 60); case 'nest': return d('nests'); case 'ai': return S.ai || 0;
  }
  return 0;
}
function qstRoll(tier) {
  const C = QST_CHEST[tier], tot = C.w.reduce((a, b) => a + b, 0), r = new Uint32Array(1); crypto.getRandomValues(r);
  let x = r[0] % tot; for (let i = 0; i < C.v.length; i++) { if (x < C.w[i]) return C.v[i]; x -= C.w[i]; }
  return C.v[0];
}
async function qstLoad(env, sid) { return (await env.KV.get('qp:' + sid, 'json')) || {}; }
async function qstSave(env, sid, P) { await env.KV.put('qp:' + sid, JSON.stringify(P), { expirationTtl: 120 * 86400 }); }
function qstRoll7(P, day) { // reset theo ngày / tuần
  let ch = false;
  if (P.d !== day) { P.d = day; P.c = []; P.b = null; P.mg = 0; P.got = 0; ch = true; }
  const wk = qstWeek(); if (P.w !== wk) { P.w = wk; P.wb = null; P.wk = null; ch = true; }
  return ch;
}
async function qstGrant(env, P, sid, name, tier, src, now) { // quay rương → đưa vào hàng đợi cộng ULTRA
  let pts = qstRoll(tier); const dk = 'qst_srv:' + qstDay(now), srv = Number(await env.KV.get(dk)) || 0;
  const left = Math.max(0, QST_USER_DAY - (P.got || 0)); if (left <= 0) return { err: 'Bạn đã nhận đủ ' + QST_USER_DAY + ' ULTRA hôm nay — mai quay lại nhé.' };
  if (srv + Math.min(pts, left) > QST_SRV_DAY) return { err: 'Quỹ thưởng hôm nay của server đã hết — mai quay lại nhé.' };
  const cut = pts > left; if (cut) pts = left;
  let vb = 0; try { if (await dgIsVip(env, String(sid)) && String(sid) !== KT_OWNER) vb = Math.max(1, Math.round(pts * VIP_BONUS)); } catch (x) {} // 13/12: Gói Cao Cấp +20% (ngoài trần ngày)
  const rn = new Uint32Array(1); crypto.getRandomValues(rn);
  const code = 'Q' + now.toString(36) + rn[0].toString(36).slice(0, 4);
  const g = { code, sid, name: String(name || '').slice(0, 40), pts: pts + vb, tier, src, at: now, kind: 'quest', vb };
  // 15/12 20:15 (chủ server): bỏ chờ duyệt — mọi rương (cả Huyền Thoại) cộng ULTRA thẳng vào ví IslePilot ngay khi mở; lỗi thì vẫn vào hàng đợi cộng như cũ
  let given = false;
  if (env.ISLEPILOT_API_KEY) { try { const r = await ipApi(env, 'POST', '/players/' + sid + '/currency', { amount: g.pts, reason: 'Overlay Vietnam Ultra · nhiệm vụ · ' + String(src || '').slice(0, 60) }, 'vnq-' + code); given = r.status >= 200 && r.status < 300 && !(r.data && (r.data.error || r.data.ok === false)); if (!given) g.err = ipErr(r); } catch (e) { g.err = String(e && e.message || e).slice(0, 120); } }
  if (given) { g.given = now; g.by = 'auto'; delete g.err; }
  await env.KV.put('qg:' + code, JSON.stringify(g), { expirationTtl: 60 * 86400 });
  await env.KV.put(dk, String(srv + pts), { expirationTtl: 3 * 86400 });
  if (given) { try { await payLog(env, { k: 'quest_give', code, sid, pts: g.pts, src }); } catch (e) {} } else await ultraDue(env, code, true);
  P.got = (P.got || 0) + pts; P.log = [{ code, pts, tier, src, at: now }].concat(P.log || []).slice(0, 12);
  return { code, pts: pts + vb, vip: vb, tier, cut, review: false, given };
}
async function qstBoard(env, wk, sid, name, S, P, write) { // bảng xếp hạng tuần (hạ, sống lâu nhất, km)
  const k = 'qb:' + wk; let B = (await env.KV.get(k, 'json')) || {};
  if (write && P.wb) {
    const e = { n: String(name || '').slice(0, 24), k: Math.max(0, S.kills - P.wb.kills), km: Math.max(0, Math.round((S.km - P.wb.km) * 10) / 10), l: Math.max((B[sid] || {}).l || 0, Math.floor(S.cur / 60)) };
    const o = B[sid] || {}; if (o.k !== e.k || o.km !== e.km || o.l !== e.l || o.n !== e.n) { B[sid] = e; await env.KV.put(k, JSON.stringify(B), { expirationTtl: 30 * 86400 }); }
  }
  const top = (f) => Object.keys(B).map((s) => ({ s, n: B[s].n, v: B[s][f] })).filter((x) => x.v > 0).sort((a, b) => b.v - a.v).slice(0, 5);
  return { k: top('k'), l: top('l'), km: top('km'), wk };
}
async function qstFinal(env, now) { // chốt tuần trước (chạy 1 lần): top1 hạ = Huyền thoại, top2-3 = Vàng; sống lâu nhất = Vàng; đi xa nhất = Tím
  const prev = qstWeek(now - 7 * 86400e3), fk = 'qbf:' + prev; if (await env.KV.get(fk)) return; await env.KV.put(fk, '1', { expirationTtl: 60 * 86400 });
  const B = (await env.KV.get('qb:' + prev, 'json')) || {}, rk = (f, min) => Object.keys(B).filter((s) => (B[s][f] || 0) >= min).sort((a, b) => B[b][f] - B[a][f]);
  const award = [];
  rk('k', 5).slice(0, 3).forEach((s, i) => award.push([s, i ? 'vang' : 'ht', 'Đấu trường tuần · Sát thủ hạng ' + (i + 1)]));
  rk('l', 60).slice(0, 1).forEach((s) => award.push([s, 'vang', 'Đấu trường tuần · Sống dai nhất']));
  rk('km', 10).slice(0, 1).forEach((s) => award.push([s, 'tim', 'Đấu trường tuần · Lữ khách']));
  for (const [s, tier, src] of award) { const P = await qstLoad(env, s); const g = await qstGrant(env, { got: 0 }, s, B[s].n, tier, src, now); if (g.code) { P.win = [{ src, pts: g.pts, tier, wk: prev }].concat(P.win || []).slice(0, 6); await qstSave(env, s, P); } }
}
async function questApi(env, w, b) {
  if (!env.KV) return [{ ok: false, message: 'Trạm chưa có KV.' }, 503];
  const sid = String(b.sid || ''); if (!/^7656119\d{10}$/.test(sid)) return [{ ok: false, message: 'Chưa đăng nhập Steam trên trang.' }, 400];
  if (w === 'claim' && SID_STRICT && !(await sidOwn(env, b, sid))) return SID_DENY;
  const now = Date.now(), day = qstDay(now), S = qstStats(b), name = nmStr(b.name);
  const P = await qstLoad(env, sid); let dirty = qstRoll7(P, day);
  // 16/12 20:53 (chủ server): web cũ tắt từ 11/12 → app gửi toàn số 0, không nhiệm vụ nào xong. Lấy số liệu từ trạm chuyển tiếp trên VPS (đếm từ cú hạ + RCON).
  let RQ = null; try { const r = await relayAdm(env, 'GET', '/adm/qs?sid=' + sid, '', 3000); if (r && r.json && r.json.ok) RQ = r.json; } catch (e) {}
  if (RQ) {
    const t = RQ.t || {}, dd = RQ.d || {};
    for (const k of ['kills', 'wild', 'km', 'lives', 'entombs', 'grown', 'deaths', 'species']) S[k] = qstNum(t[k], 1e7);
    S.nests = 0; S.mig = 0; S.cur = qstNum(RQ.cur, 864000); S.apex = qstNum(dd.apex, 50); S.david = qstNum(dd.david, 50);
    S.rd = { kills: qstNum(dd.kills, 1e5), wild: qstNum(dd.wild, 1e5), km: qstNum(dd.km, 1e5), best: qstNum(dd.best, 864000) };
  }
  const okS = RQ ? RQ.has === 1 && S.lives > 0 : !!(b.st && isFinite(Number(b.st.kills)) && isFinite(Number(b.st.lives)) && Number(b.st.lives) > 0); // có số liệu đầy đủ chưa
  if (okS && P.b && !(P.b.lives > 0)) { P.b = null; P.wb = null; } // mốc cũ lấy lúc web lỗi (toàn số 0) → lấy lại
  if (okS && !P.b) { P.b = S; dirty = true; } // mốc đầu ngày = lần báo đầy đủ đầu tiên trong ngày
  if (okS && !P.wb) { P.wb = { kills: S.kills, km: S.km }; dirty = true; }
  if (!okS) { const z = P.b || {}; for (const k of ['kills', 'wild', 'km', 'nests', 'lives', 'entombs', 'grown', 'deaths', 'species']) S[k] = z[k] || 0; } // không có số liệu → không tính tiến độ
  if (S.mig && !P.mg) { P.mg = 1; dirty = true; }
  try { const pw = qstWeek(now - 7 * 86400e3); if (qstFinMem !== pw) { await qstFinal(env, now); qstFinMem = pw; } } catch (e) {}
  if (qstPicks(day).includes('ai')) { try { S.ai = await usedToday(env, 'ai', sid); } catch (e) { S.ai = 0; } }
  const picks = qstPicks(day), golden = qstGolden(now);
  const daily = picks.map((id) => { const q = QST_POOL.find((x) => x.id === id); const p = qstProg(q, S, P); return { id, ic: q.ic, t: q.t, d: q.d, n: q.n, u: q.u || '', p: Math.min(p, q.n), c: q.c, x: q.x || 1, done: p >= q.n, got: (P.c || []).includes(id) }; });
  // 19/12 22:32 (chủ server chọn cách 2): Thưởng thêm chỉ cần nhận đủ rương các nhiệm vụ KHÔNG PHẢI "Hỏi Trợ lý AI" (AI hết lượt cả server thì không ai làm được)
  const bonusOk = () => daily.filter((q) => q.id !== 'ai').every((q) => q.got);
  const allDone = bonusOk();
  const yest = qstDay(now - 86400e3), sk = P.sk || { last: '', n: 0 }, ciGot = sk.last === day;
  const ciN = ciGot ? sk.n : (sk.last === yest ? (sk.n % 7) + 1 : 1);
  const kd = S.deaths ? S.kills / S.deaths : S.kills;
  const chap = QST_CHAP.map((q, i) => { const v = S[q.k] || 0, ok = v >= q.n && (!q.kd || kd >= q.kd); return { id: q.id, ic: q.ic, t: q.t, d: q.d, n: q.n, p: Math.min(v, q.n), c: q.c, done: ok, got: (P.ch || []).includes(q.id), lock: i > 0 && !(P.ch || []).includes(QST_CHAP[i - 1].id) }; });
  let res = null;
  if (w === 'claim') {
    const id = String(b.id || ''); let tier = '', src = '', mark = null;
    if (id === 'ci') { if (ciGot) return [{ ok: false, message: 'Hôm nay bạn đã điểm danh rồi.' }, 409]; tier = ciN === 7 ? 'vang' : 'go'; src = 'Điểm danh ngày ' + ciN; mark = () => { P.sk = { last: day, n: ciN }; }; }
    else if (id === 'bonus') { if (!allDone) return [{ ok: false, message: 'Nhận đủ quà 3 nhiệm vụ trong ngày trước đã.' }, 409]; if ((P.c || []).includes('bonus')) return [{ ok: false, message: 'Đã nhận rồi.' }, 409]; tier = 'vang'; src = 'Xong cả 3 nhiệm vụ trong ngày'; mark = () => { P.c.push('bonus'); }; }
    else if (/^c\d$/.test(id)) { const q = chap.find((x) => x.id === id); if (!q) return [{ ok: false, message: 'Không có chương này.' }, 404]; if (q.got) return [{ ok: false, message: 'Đã nhận rồi.' }, 409]; if (q.lock) return [{ ok: false, message: 'Hoàn thành chương trước đã.' }, 409]; if (!q.done) return [{ ok: false, message: 'Chưa đạt điều kiện.' }, 409]; tier = q.c; src = 'Hành trình · ' + q.t; mark = () => { P.ch = (P.ch || []).concat(id); }; }
    else { const q = daily.find((x) => x.id === id); if (!q) return [{ ok: false, message: 'Nhiệm vụ này không có trong nhiệm vụ hôm nay.' }, 404]; if (q.got) return [{ ok: false, message: 'Đã nhận rồi.' }, 409]; if (!q.done) return [{ ok: false, message: 'Chưa xong nhiệm vụ.' }, 409]; tier = q.c; src = 'Nhiệm vụ ngày · ' + q.t; mark = () => { P.c.push(id); }; }
    if (golden) tier = QST_UP[tier];
    const n = id !== 'ci' && !/^c/.test(id) && id !== 'bonus' ? (QST_POOL.find((x) => x.id === id) || {}).x || 1 : 1, got = [];
    for (let i = 0; i < n; i++) { const g = await qstGrant(env, P, sid, name, tier, src, now); if (g.err) { if (!got.length) { if (dirty) await qstSave(env, sid, P); return [{ ok: false, message: g.err }, 429]; } break; } got.push(g); }
    mark(); dirty = true; res = { tier, name: QST_CHEST[tier].n, golden, items: got.map((g) => ({ pts: g.pts, review: g.review, cut: g.cut, given: !!g.given })), pts: got.reduce((a, g) => a + g.pts, 0) };
    // trả ngay trạng thái mới
    daily.forEach((q) => { q.got = (P.c || []).includes(q.id); }); chap.forEach((q, i) => { q.got = (P.ch || []).includes(q.id); q.lock = i > 0 && !(P.ch || []).includes(QST_CHAP[i - 1].id); });
  }
  const bwrite = !P.bw || now - P.bw > 10 * 60e3; if (bwrite) { P.bw = now; dirty = true; }
  if (dirty) await qstSave(env, sid, P);
  const board = await qstBoard(env, qstWeek(now), sid, name, S, P, bwrite);
  const sk2 = P.sk || sk;
  return [{ ok: true, day, golden, daily, bonus: { ready: bonusOk(), got: (P.c || []).includes('bonus'), c: 'vang' },
    ci: { n: sk2.last === day ? sk2.n : ciN, got: sk2.last === day }, chap, board, me: sid, got: P.got || 0, cap: QST_USER_DAY, log: P.log || [], win: P.win || [],
    chests: Object.keys(QST_CHEST).map((k) => ({ k, n: QST_CHEST[k].n, v: QST_CHEST[k].v, w: QST_CHEST[k].w })), res }, 200];
}
let qstFinMem = '';
async function qgGet(env, code) { return env.KV.get('qg:' + code, 'json'); }
async function ultraDue(env, code, add) {
  const L = (await env.KV.get('ultra_due', 'json')) || [], has = L.includes(code);
  if (add && !has) L.push(code); else if (!add && has) L.splice(L.indexOf(code), 1); else return;
  await env.KV.put('ultra_due', JSON.stringify(L.slice(-200)));
}
// chạy 1 lần: 2 đơn nạp ULTRA trả tiền trước 6/12 01:30 (+07) đã được chủ cộng tay (+70 cho miuu) → đánh dấu đã cộng, không cộng lại
const ULTRA_MANUAL_BEFORE = Date.UTC(2026, 11, 5, 18, 30, 0);
async function ultraDueInit(env) {
  if (await env.KV.get('ultra_due_init')) return;
  let cur, n0 = 0;
  for (let n = 0; n < 5; n++) {
    const L = await env.KV.list({ prefix: 'ord:', cursor: cur });
    for (const k of L.keys) {
      const o = await env.KV.get(k.name, 'json'); if (!o || o.kind !== 'ultra' || o.st !== 'paid' || o.given) continue;
      if ((o.paidAt || 0) < ULTRA_MANUAL_BEFORE) { o.given = Date.now(); o.gv = 2; o.by = 'manual'; delete o.err; await env.KV.put(k.name, JSON.stringify(o), { expirationTtl: 30 * 86400 }); n0++; await payLog(env, { k: 'ultra_manual_mark', code: k.name.slice(4), sid: o.sid, pts: o.pts }); }
      else await ultraDue(env, k.name.slice(4), true);
    }
    if (L.list_complete) break; cur = L.cursor;
  }
  await env.KV.put('ultra_due_init', String(Date.now()));
}
async function ultraAuto(env) { if (String(env.ULTRA_ON || '') === '0') return false; if (env.ISLEPILOT_API_KEY) { try { return !env.KV || Date.now() - (Number(await env.KV.get('ultra_down_at')) || 0) >= ULTRA_DOWN_HOLD; } catch (e) { return true; } } /* 11/12: cộng qua IslePilot */ try { if (!env.KV) return String(env.ULTRA_ON || '') === '1'; if (Date.now() - (Number(await env.KV.get('ultra_down_at')) || 0) < ULTRA_DOWN_HOLD) return false; return String(env.ULTRA_ON || '') === '1' || (await env.KV.get('ultra_ok')) === '1'; } catch (e) { return false; } }
// 6/12: API Synstack lỗi / bảo trì → tạm chuyển sang app của chủ cộng thay (ít nhất 10 phút), Trạm thử lại API mỗi 10 phút; API ổn lại → tự quay về Trạm cộng
const ULTRA_DOWN_HOLD = 10 * 60e3;
async function ultraDown(env, why) {
  if (!env.KV) return;
  const was = Date.now() - (Number(await env.KV.get('ultra_down_at')) || 0) < ULTRA_DOWN_HOLD;
  await env.KV.put('ultra_down_at', String(Date.now())); await env.KV.put('ultra_probe_at', String(Date.now() - 50 * 60e3)); // thử lại sau ~10 phút
  if (!was) await payLog(env, { k: 'ultra_api_down', why: String(why || '').slice(0, 80) });
}
async function ultraProbe(env) {
  if (!env.KV || !env.SQM_KEY || env.ISLEPILOT_API_KEY) return; // 11/12: cộng qua IslePilot, không thử Synstack nữa
  const at = Number(await env.KV.get('ultra_probe_at')) || 0; if (Date.now() - at < 3600e3) return; // (sau khi API lỗi: ultraDown lùi mốc → thử lại sau ~10 phút)
  await env.KV.put('ultra_probe_at', String(Date.now()));
  let r = null; try { r = await api(env, 'POST', '/actions/economy.points_give', { steam_id: OWNER_SID_PROBE, amount: 0, reason: 'VNUT Trạm · kiểm quyền cộng điểm (0 điểm)' }); } catch (e) { return; }
  const ok = !!r && r.status !== 403 && r.status !== 401 && r.status !== 429 && r.status < 500, was = (await env.KV.get('ultra_ok')) === '1', down = Number(await env.KV.get('ultra_down_at')) || 0;
  await env.KV.put('ultra_ok', ok ? '1' : '0');
  if (ok && down) { await env.KV.put('ultra_down_at', '0'); await payLog(env, { k: 'ultra_api_back', st: r.status }); } // API ổn lại → Trạm cộng lại như thường
  if (!ok && was) await ultraDown(env, 'probe ' + (r ? r.status : 0));
  if (ok && !was) { await env.KV.put('ultra_ok_at', String(Date.now())); await payLog(env, { k: 'ultra_auto_on', st: r.status }); }
}
const OWNER_SID_PROBE = '76561198878363504';
async function ultraGive(env, o, code) {
  if (o.given) return true;
  if (o.st === 'paid' && (o.paidAt || 0) < ULTRA_MANUAL_BEFORE) { o.given = Date.now(); o.gv = 2; o.by = 'manual'; return true; } // đơn cũ chủ đã cộng tay
  if (!(await ultraAuto(env))) { o.wait = 'owner'; return false; } // chờ app của chủ cộng
  if (o.claim && Date.now() - o.claim < 120e3) return false; // app chủ đang cộng đơn này
  if (o.oc || o.hold) return false; // đơn đã giao cho app của chủ (hoặc đang giữ cho chủ xem) → Trạm không cộng nữa, tránh cộng 2 đường
  o.lt = Date.now(); o.api = (o.api || 0) + 1;
  try { if (env.KV) await env.KV.put('ord:' + code, JSON.stringify(o), { expirationTtl: 30 * 86400 }); } catch (e) {} // ghi 'Trạm đang cộng' trước để app chủ chờ
  if (env.ISLEPILOT_API_KEY) { // 11/12: Synstack đã bỏ → cộng ULTRA thẳng vào ví IslePilot (tiền chính "Ultra" của server), khoá chống trùng theo mã đơn
    let q = null; try { q = await ipApi(env, 'POST', '/players/' + o.sid + '/currency', { amount: Number(o.pts), reason: 'Overlay Vietnam Ultra · nạp ' + o.pts + ' ULTRA · đơn ' + code }, 'vnut-ultra-' + code); }
    catch (e) { o.err = 'Chưa cộng được ULTRA (' + String(e && e.message || e).slice(0, 60) + ')'; o.amb = 1; return false; }
    if (!q || q.status === 0 || q.status >= 300) {
      const st = q ? q.status : 0;
      o.err = 'Chưa cộng được ULTRA (mã ' + st + (q && q.data && (q.data.error || q.data.message) ? ': ' + String(q.data.error || q.data.message).slice(0, 80) : '') + ')';
      if (st === 0 || st >= 500) o.amb = 1;
      if (st === 401 || st === 403 || st === 429 || (st >= 500 && st !== 599)) await ultraDown(env, 'IslePilot ' + st); // 599 = chỉ mất mạng chốc lát
      return false;
    }
    o.given = Date.now(); o.gv = 3; o.by = 'islepilot'; delete o.err; delete o.amb; return true;
  }
  let r = null; try { r = await api(env, 'POST', '/actions/economy.points_give', { steam_id: o.sid, amount: o.pts, reason: 'VNUT · nạp ' + o.pts + ' ULTRA · đơn ' + code }, 'vnut-ultra-' + code); }
  catch (e) { o.err = 'Chưa cộng được ULTRA (' + String(e && e.message || e).slice(0, 60) + ')'; o.amb = 1; await ultraDown(env, 'mạng: ' + o.err); return false; } // mất kết nối giữa chừng: không chắc Synstack đã cộng chưa
  if (!r || r.status >= 300) {
    o.err = 'Chưa cộng được ULTRA (' + errMsg(r || { status: 0 }) + ')';
    const st = r ? r.status : 0;
    if (st === 504 || st === 524) o.amb = 1; // hết giờ chờ: có thể đã cộng
    if (st === 401 || st === 403 || st === 429 || st >= 500) { if ((st === 401 || st === 403) && env.KV) await env.KV.put('ultra_ok', '0'); await ultraDown(env, 'HTTP ' + st); }
    return false;
  }
  const aid = r.data && (r.data.id || (r.data.data && r.data.data.id)), res = await actionResult(env, aid);
  if (res.startsWith('fail')) { o.err = 'Chưa cộng được ULTRA (' + res.slice(5) + ')'; return false; }
  o.given = Date.now(); o.gv = 2; o.aid = aid || null; o.ares = res; delete o.err; return true;
}
// 6/12: quét đơn nạp ULTRA đã trả tiền mà chưa cộng được điểm (vd lỗi Synstack lúc tiền về) → cộng bù, mỗi đơn 1 lần
let ultraSweptAt = 0;
async function ultraSweep(env) {
  if (!env.KV || !(env.ISLEPILOT_API_KEY || env.SQM_KEY) || Date.now() - ultraSweptAt < 60e3) return;
  if (!(await ultraAuto(env))) return;
  ultraSweptAt = Date.now();
  const okAt = Number(await env.KV.get('ultra_ok_at')) || 0;
  let cur; for (let n = 0; n < 5; n++) {
    const L = await env.KV.list({ prefix: 'ord:', cursor: cur });
    for (const k of L.keys) {
      const o = await env.KV.get(k.name, 'json'); if (!o || o.kind !== 'ultra' || o.st !== 'paid' || o.given || o.hold || o.oc) continue;
      const fresh = okAt && (o.lt || 0) < okAt; // lần thử trước xảy ra trước khi được mở quyền → cho thử lại từ đầu
      if ((o.tries || 0) >= 5 && !fresh) continue;
      if (fresh) o.tries = 0;
      o.tries = (o.tries || 0) + 1; o.lt = Date.now(); const ok = await ultraGive(env, o, k.name.slice(4));
      await env.KV.put(k.name, JSON.stringify(o), { expirationTtl: 30 * 86400 });
      await payLog(env, { k: ok ? 'ultra_regive' : 'ultra_regive_fail', code: k.name.slice(4), sid: o.sid, name: o.name, pts: o.pts, err: o.err });
    }
    if (L.list_complete) break; cur = L.cursor;
  }
}
async function ultraPaid(env, o, code, txid, amt) {
  o.st = 'paid'; o.paidAt = Date.now();
  await env.KV.put('ord:' + code, JSON.stringify(o), { expirationTtl: 30 * 86400 }); // lưu 'đã trả' trước khi cộng điểm
  await ultraGive(env, o, code);
  await env.KV.put('ord:' + code, JSON.stringify(o), { expirationTtl: 30 * 86400 });
  if (!o.given) await ultraDue(env, code, true);
  await payLog(env, { k: 'ultra_paid', tx: txid, amt, code, sid: o.sid, name: o.name, pts: o.pts, err: o.err });
}
async function ultraStatusOf(env, o, code) {
  if (o.st === 'paid' && !o.given && (await ultraAuto(env))) { await ultraGive(env, o, code); await env.KV.put('ord:' + code, JSON.stringify(o), { expirationTtl: 30 * 86400 }); }
  return [{ ok: true, kind: 'ultra', order: code, st: o.st, vnd: o.vnd, paid: o.paid || 0, pkg: o.k, pname: o.pname, pts: o.pts, e: null, given: !!o.given, wait: o.st === 'paid' && !o.given ? (o.hold ? 'hold' : 'owner') : undefined, err: o.given ? undefined : (o.wait === 'owner' ? undefined : o.err || undefined) }, 200];
}
function memCfg(env) {
  let pkgs = MEM_DEF;
  try { if (env.MEM_PKGS) { const a = JSON.parse(env.MEM_PKGS); if (Array.isArray(a) && a.length) pkgs = a.filter((p) => p && p.k && p.role && Number(p.vnd) >= 1000 && Number(p.days) > 0); } } catch (e) {}
  const C = payCfg(env);
  return { pkgs, guild: String(env.DISCORD_GUILD || MEM_GUILD), C, ready: !!(C.ready && env.DISCORD_BOT_TOKEN) };
}
async function dc(env, method, path) {
  const r = await fetch('https://discord.com/api/v10' + path, { method, headers: { Authorization: 'Bot ' + env.DISCORD_BOT_TOKEN, 'X-Audit-Log-Reason': 'VNUT Tram goi thanh vien' } });
  let j = null; if (r.status !== 204) { try { j = await r.json(); } catch (e) {} }
  return { st: r.status, ok: r.status >= 200 && r.status < 300, j };
}
// gói chưa ghi sẵn id vai trò (rname) → tìm vai trò theo tên trong server Discord (tìm lại mỗi 1 phút nếu còn thiếu)
let memRolesAt = 0;
async function memRoles(env, M) {
  // 6/12: còn gói chưa thấy vai trò → tìm lại sau 1 phút (trước là 10 phút: chủ vừa tạo vai trò mà phải chờ lâu mới bán được)
  const need = M.pkgs.filter((p) => !p.role && p.rname); if (!need.length || !env.DISCORD_BOT_TOKEN || Date.now() - memRolesAt < 60e3) return;
  memRolesAt = Date.now();
  const r = await dc(env, 'GET', '/guilds/' + M.guild + '/roles'); if (!r.ok) { memRolesAt = 0; return; }
  for (const p of need) { const x = (Array.isArray(r.j) ? r.j : []).find((y) => p.rname.test(String(y.name || ''))); if (x) p.role = x.id; }
}
async function memRole(env, uid, rid, add) { const M = memCfg(env); return dc(env, add ? 'PUT' : 'DELETE', '/guilds/' + M.guild + '/members/' + uid + '/roles/' + rid); }
async function memListGet(env) { try { return (await env.KV.get('memlist', 'json')) || []; } catch (e) { return []; } }
let memSweptAt = 0;
async function memSweep(env) {
  if (!env.KV || !env.DISCORD_BOT_TOKEN || Date.now() - memSweptAt < 60e3) return;
  memSweptAt = Date.now();
  const L = await memListGet(env), now = Math.floor(Date.now() / 1000); let ch = false;
  try { ch = await memJobs(env, L, now); } catch (e) {}
  for (const m of L) {
    if (m.e > now || m.off) continue;
    if (L.some((x) => x !== m && x.uid === m.uid && x.rid === m.rid && x.e > now)) { m.off = now; ch = true; continue; } // còn gói khác cùng vai trò
    const r = await memRole(env, m.uid, m.rid, false);
    if (r.ok || r.st === 404) { m.off = now; ch = true; await payLog(env, { k: 'mem_off', sid: m.sid, pk: m.k }); }
  }
  if (ch) await env.KV.put('memlist', JSON.stringify(L.filter((m) => !m.off || now - m.off < 30 * 86400)));
}
// 12/12: HẠN CHUNG 30/12 — vai trò gói gắn từ thời Synstack không có ngày hết hạn → tất cả hết vào 30/12 (chủ server quyết định).
// Đơn mua qua app (memlist) giữ đúng hạn riêng của đơn, kể cả mua sau ngày 12/12.
const MEM_END = Math.floor(Date.parse('2026-12-30T23:59:00+07:00') / 1000);
// chủ server cấp thêm gói (vd Song Heo thiếu 8 slot: có Gói Cao Cấp 12 slot → gắn Gói Garage 17 = 20 slot), hết hạn cùng MEM_END
const MEM_GIFT = [{ id: 'g17-songheo-1212', sid: '76561198821430153', uid: '527841517000196125', k: 'g17' },
  { id: 'g17-meomiuu-1212', sid: '76561198655817711', uid: '873790555610574859', k: 'g17' }, // Meo Miuu: Gói Garage 17 đến 30/12
  { id: 'g2-copcon98-1212', sid: '76561198637936258', uid: '1550574468504485919', k: 'g2' }, // COP CON 98 (@copcon98): Gói Garage 2 = tổng 5 slot đến 30/12
  { id: 'g7-khanglo-1312', sid: '76561198695847462', uid: '', k: 'g7' }, // 13/12: khang Lỏ — chủ server cộng Gói Garage 7 = tổng 10 slot đến 30/12 (Discord ID tự tìm theo Steam ID)
  { id: 'g7-s400993-1312', sid: '76561199412400993', uid: '', k: 'g7' }, // 13/12 22:27: chủ server cộng Gói Garage 7 = tổng 10 slot đến 30/12 (Discord ID tự tìm theo Steam ID)
  { id: 'g7-s525033-1412', sid: '76561199439525033', uid: '', k: 'g7' }, // 14/12 12:07: chủ server cộng Gói Garage 7 = tổng 10 slot đến 30/12, hết hạn về lại 3 slot
  { id: 'g7-s184293-1412', sid: '76561199144184293', uid: '', k: 'g7' }, // 14/12 12:18: chủ server cấp Gói Garage 7 = tổng 10 slot đến 30/12, hết hạn về lại 3 slot
  { id: 'g2-s956093-1412', sid: '76561199813956093', uid: '', k: 'g2' }, // 14/12 13:15: chủ server cấp Gói Garage 2 = tổng 5 slot đến 30/12, hết hạn về lại 3 slot
  { id: 'g4-s940160-1612', sid: '76561198646940160', uid: '', k: 'g4', rid: '1582311255618887820' }, // 16/12 01:15: đã có 5 slot (Garage 2 từ trước) rồi mua thêm Garage 2 lúc 00:25 (gói không cộng dồn slot) → chủ server cấp đúng 7 slot = vai trò riêng "Gói Garage 4" đến 30/12 (Discord ID tự tìm theo Steam ID)
  { id: 'g4-copcon98-1512', sid: '76561198637936258', uid: '1550574468504485919', k: 'g4', rid: '1582311255618887820' }]; // 15/12 15:20: COP CON 98 đã có Garage 2 (5 slot) rồi mua thêm Garage 2 → chủ server cấp đúng 7 slot = vai trò riêng "Gói Garage 4" (IslePilot Garage → Limits = 7) đến 30/12
const MEM_THUA = [{ sid: '76561199317550852', k: 'g4', src: 'free15' }]; // 23/12 17:16: Optimussss được cộng tay 2 slot, 12 giây sau máy tự tặng thêm 2 (thành 7) → gỡ phần tự tặng, giữ phần cộng tay (5 slot tới hết 7/1/2027)
const MEM_REVOKE = ['g7-copcon98-1512']; // 15/12 15:20: gỡ Garage 7 (10 slot) cấp nhầm cho COP CON 98 — chủ server muốn đúng 7 slot
const GAR4_ROLE = '1582311255618887820'; // vai trò "Gói Garage 4" = tổng 7 slot (IslePilot Garage → Limits = 7)
// 16/12 02:00 (chủ server: "đang 7 slot mua thêm 2 thì thành 9, sao lại cộng ngày"): MỖI LẦN MUA GARAGE 2 KHI ĐÃ CÓ SLOT MUA THÊM → +2 SLOT (5 → 7 → 9 → 11 → 13).
// Mỗi mức = 1 vai trò Discord riêng (tên "Gói Garage N" = +N chỗ) + 1 dòng cùng số trong trang quản lý gara (IslePilot → Garage → Limits → Max dinos per Discord role).
// Vai trò chưa có thì bot tự tạo (tìm theo đúng tên), id nhớ trong KV 'garstack'. on = dòng Limits đã thêm xong → mới mở cho mua (chưa on: báo "đang cài đặt", không tạo đơn).
const GAR_STACK = [{ k: 'g4', cap: 7, name: 'Gói Garage 4', rid: GAR4_ROLE, on: true }, { k: 'g6', cap: 9, name: 'Gói Garage 6', rid: '', on: true }, { k: 'g8', cap: 11, name: 'Gói Garage 8', rid: '', on: true }, { k: 'g10', cap: 13, name: 'Gói Garage 10', rid: '', on: true }, { k: 'g9', cap: 12, name: 'Gói Garage 9', rid: '', on: true }, { k: 'g11', cap: 14, name: 'Gói Garage 11', rid: '', on: true }, { k: 'g12', cap: 15, name: 'Gói Garage 12', rid: '', on: true }, { k: 'g13', cap: 16, name: 'Gói Garage 13', rid: '', on: true }, { k: 'g14', cap: 17, name: 'Gói Garage 14', rid: '', on: true }, { k: 'g15', cap: 18, name: 'Gói Garage 15', rid: '', on: true }, { k: 'g16', cap: 19, name: 'Gói Garage 16', rid: '', on: true }, { k: 'g18', cap: 21, name: 'Gói Garage 18', rid: '', on: true }, { k: 'g19', cap: 22, name: 'Gói Garage 19', rid: '', on: true }, { k: 'g34', cap: 37, name: 'Gói Garage 34', rid: '', on: true }]; // 20/12 14:43 (chủ server): đang 20 chỗ mua thêm Garage 17 → tổng 37 // 17/12 20:41: thêm mức 12/14/15/16/17/18/19/21/22 cho gói Tự Động Nuôi 30 ngày +2 chỗ (20:55: IslePilot Limits đã thêm đủ 9 dòng → on) // 16/12 02:15: bot đã tạo 3 vai trò mới, đã thêm 9 / 11 / 13 vào Limits → mở bán
const GAR_ROLE_EXTRA = { [GAR4_ROLE]: 7 }; // vai trò cấp riêng (không bán trong shop): ID vai trò Discord → tổng slot (khớp IslePilot Garage → Limits); các mức cộng dồn mới được thêm vào khi biết id
let garStackAt = 0;
async function garStackLoad(env) { // nạp id vai trò các mức cộng dồn đã biết (KV) — còn mức chưa có id thì hỏi lại tối đa 1 lần / phút
  if (!GAR_STACK.some((x) => !x.rid) || !env.KV || Date.now() - garStackAt < 60e3) return;
  garStackAt = Date.now();
  let j = null; try { j = await env.KV.get('garstack', 'json'); } catch (e) {}
  for (const x of GAR_STACK) if (!x.rid && j && /^\d{15,21}$/.test(String(j[x.k] || ''))) { x.rid = String(j[x.k]); GAR_ROLE_EXTRA[x.rid] = x.cap; }
}
async function garStackEnsure(env, M) { // vòng quét: mức nào chưa có vai trò → tìm theo đúng tên trong server Discord; chưa có thì bot tạo (vai trò thường, không quyền gì)
  await garStackLoad(env);
  const need = GAR_STACK.filter((x) => !x.rid); if (!need.length || !env.DISCORD_BOT_TOKEN || !env.KV) return;
  const r = await dc(env, 'GET', '/guilds/' + M.guild + '/roles'); if (!r.ok || !Array.isArray(r.j)) return;
  let ch = false, locked = false;
  for (const x of need) {
    let y = r.j.find((z) => String(z.name || '').trim().toLowerCase() === x.name.toLowerCase());
    if (!y) {
      if (!locked) { if (await env.KV.get('garstack:lock')) return; await env.KV.put('garstack:lock', '1', { expirationTtl: 120 }); locked = true; } // 2 nơi cùng quét không tạo trùng vai trò
      const c = await gdDc(env, 'POST', '/guilds/' + M.guild + '/roles', { name: x.name, color: 0, hoist: false, mentionable: false, permissions: '0' });
      if (c.ok && c.j && c.j.id) { y = c.j; await payLog(env, { k: 'gar_role_new', pk: x.k, rid: String(y.id) }); }
    }
    if (y && /^\d{15,21}$/.test(String(y.id))) { x.rid = String(y.id); GAR_ROLE_EXTRA[x.rid] = x.cap; ch = true; }
  }
  if (ch) { const j = {}; for (const x of GAR_STACK) if (x.rid) j[x.k] = x.rid; await env.KV.put('garstack', JSON.stringify(j)); }
}
function garCapOfRoles(M, have) { // tổng slot gara theo các vai trò Discord đang có — cùng cách máy chủ gara tính (lấy mức cao nhất)
  let rc = GAR_BASE;
  for (const p of M.pkgs) if (p.role && GAR_ROLE_CAP[p.k] && have.includes(String(p.role))) rc = Math.max(rc, GAR_ROLE_CAP[p.k]);
  for (const id in GAR_ROLE_EXTRA) if (have.includes(id)) rc = Math.max(rc, GAR_ROLE_EXTRA[id]);
  return rc;
}
async function memJobs(env, L, now) {
  let ch = false; const M = memCfg(env); await memRoles(env, M);
  try { await garStackEnsure(env, M); } catch (e) {} // 16/12: vai trò của các mức gara cộng dồn (9 / 11 / 13 chỗ)
  for (const m of L) if (m.gift && MEM_REVOKE.includes(m.gift) && !m.off && m.e > now) { m.e = now - 1; ch = true; } // hết hạn ngay → vòng quét gỡ vai trò
  for (const m of L) if (!m.off && m.e > now && MEM_THUA.some((x) => x.sid === m.sid && x.k === m.k && x.src === m.src)) { m.e = now - 1; ch = true; } // phần bị cộng chồng
  for (const G of MEM_GIFT) {
    if (now >= MEM_END) continue;
    const jk = 'memjob:' + G.id, a = Number(await env.KV.get(jk)) || 0; if (a < 0 || a >= 5) continue; // xong rồi / thử 5 lần không được
    const pk = G.rid ? { k: G.k, role: G.rid } : M.pkgs.find((p) => p.k === G.k); if (!pk || !pk.role) continue;
    let uid = String(G.uid || ''); // 13/12: không ghi sẵn Discord ID → tìm theo Steam ID (đã liên kết qua Trạm / IslePilot); chưa liên kết thì lượt sau thử lại, không tính lượt hỏng
    if (!/^\d{15,21}$/.test(uid)) { try { uid = String((await dcOf(env, G.sid)) || ''); } catch (e) { uid = ''; } if (!/^\d{15,21}$/.test(uid)) continue; }
    let m = L.find((x) => x.sid === G.sid && x.k === G.k && !x.off);
    if (m) { if (!(Number(m.e) >= MEM_END)) m.e = MEM_END; m.uid = uid; } else L.push({ sid: G.sid, uid, k: G.k, rid: String(pk.role), e: MEM_END, gift: G.id });
    ch = true;
    const r = await memRole(env, uid, pk.role, true);
    await env.KV.put(jk, r.ok ? '-1' : String(a + 1));
    await payLog(env, { k: 'mem_gift', sid: G.sid, pk: G.k, e: MEM_END, st: r.st });
  }
  try { await memEndSweep(env, L, now, M); } catch (e) {}
  return ch;
}
// đến MEM_END: gỡ mọi vai trò gói của ai KHÔNG có đơn mua qua app còn hạn (mỗi lượt tối đa 8 lần gỡ, lượt sau làm tiếp)
async function memEndSweep(env, L, now, M) {
  const K = 'memjob:end3012';
  if (now < MEM_END) { // trước hạn: chỉ thử 1 lần xem bot có đọc được danh sách thành viên không (ghi kết quả để chủ/dev kiểm tra)
    if (!(await env.KV.get(K + ':probe'))) { const r = await dc(env, 'GET', '/guilds/' + M.guild + '/members?limit=2'); await env.KV.put(K + ':probe', JSON.stringify({ at: Date.now(), st: r.st, n: Array.isArray(r.j) ? r.j.length : -1 })); }
    return;
  }
  const st = (await env.KV.get(K, 'json')) || { after: '0', n: 0, fail: 0, done: false }; if (st.done) return;
  const R = new Set(M.pkgs.filter((p) => p.role).map((p) => String(p.role)));
  const r = await dc(env, 'GET', '/guilds/' + M.guild + '/members?limit=1000&after=' + st.after);
  if (!r.ok || !Array.isArray(r.j)) { st.err = r.st; st.fail++; if (st.fail >= 60) st.done = true; await env.KV.put(K, JSON.stringify(st)); return; }
  let budget = 8;
  for (const mb of r.j) {
    const uid = String(mb && mb.user && mb.user.id || ''); if (!uid) continue;
    for (const rid of (Array.isArray(mb.roles) ? mb.roles : []).map(String)) {
      if (!R.has(rid) || L.some((x) => x.uid === uid && String(x.rid) === rid && x.e > now && !x.off)) continue;
      if (budget-- <= 0) { await env.KV.put(K, JSON.stringify(st)); return; } // hết lượt: lần sau làm tiếp từ người này
      const d = await memRole(env, uid, rid, false); if (d.ok || d.st === 404) st.n++; else { st.fail++; st.err = d.st; }
    }
    st.after = uid;
  }
  if (r.j.length < 1000) { st.done = true; st.at = Date.now(); await payLog(env, { k: 'mem_end_all', n: st.n, fail: st.fail }); }
  await env.KV.put(K, JSON.stringify(st));
}
async function memInfo(env, b) {
  const M = memCfg(env), sid = String(b.sid || ''), now = Math.floor(Date.now() / 1000); await memRoles(env, M);
  const mine = /^7656119\d{10}$/.test(sid) ? (await memListGet(env)).filter((m) => m.sid === sid && m.e > now).map((m) => ({ k: m.k, e: m.e })) : [];
  return [{ ok: true, ready: M.ready, pkgs: M.pkgs.filter((p) => !p.off).map((p) => ({ k: p.k, name: p.name, vnd: p.vnd, days: p.days, perks: p.perks || [], on: !!p.role })), ultra: M.C.ready && (env.ISLEPILOT_API_KEY || env.SQM_KEY) && (await ultraOn(env)) ? ULTRA_DEF : [], ultraMode: (await ultraAuto(env)) ? 'auto' : 'owner', mine }, 200];
}
// 11/12: bảo trì mọi gói trừ Gói Mở Rộng Gara (g2 / g7 / g17)
const PKG_MAINT = true;
// 22/12: đang ở trong server → danh sách online của máy chủ kho có sẵn Discord từng người (≤ 15 giây cũ, cả server dùng chung 1 lần đọc) → khỏi hỏi riêng,
// liên kết / huỷ xong là số slot trong Kho đổi ngay (trước nhớ 10 phút). Vừa hỏi thẳng (fresh) thì tin kết quả đó 20 giây.
const IPD_F = new Map();
async function ipDiscordOf(env, sid, fresh) {
  if (!fresh) try {
    const f = IPD_F.get(sid); if (f && Date.now() - f.at < 20e3) return f.id;
    const L = await ipPlayers(env), P = ipFind(L, sid);
    if (P && Object.prototype.hasOwnProperty.call(P, 'discord')) {
      const d = P.discord, id = String(d && typeof d === 'object' ? d.id || d.discordId || d.userId || '' : d || '');
      if (/^\d{15,21}$/.test(id)) { ipDiscSeen = true; return id; }
      if (!d) { if (L.some((x) => x && x.discord)) ipDiscSeen = true; return ''; }
    }
  } catch (e) {}
  try {
    const r = fresh ? await ipApi(env, 'GET', '/players/' + sid) : await ipGetC(env, '/players/' + sid, 600e3, 3600e3); let id = '';
    if (fresh && r.status !== 200) return null; // không đọc được → null (khác '' = chắc chắn chưa liên kết)
    const walk = (o, dep, dk) => { if (id || !o || typeof o !== 'object' || dep > 4) return; for (const k of Object.keys(o)) { const v = o[k], isd = dk || /discord/i.test(k); if (isd && (typeof v === 'string' || typeof v === 'number') && /^\d{15,21}$/.test(String(v)) && /id$|^id|discord/i.test(k)) { id = String(v); return; } if (v && typeof v === 'object') walk(v, dep + 1, isd); } };
    walk(r.data, 0, false); if (id) ipDiscSeen = true;
    if (fresh) { if (IPD_F.size > 2000) IPD_F.clear(); IPD_F.set(sid, { at: Date.now(), id }); }
    return id;
  } catch (e) { return fresh ? null : ''; }
}
let ipDiscSeen = false; // đã từng đọc được Discord ID từ máy chủ gara → mới tin kết quả "chưa liên kết" (tránh chặn nhầm cả server nếu máy chủ không trả trường này)
/* 13/12 tối: MÃ GIẢM GIÁ — chủ server chốt: VNUT30 giảm 30% Gói Cao Cấp 999.000đ → 699.300đ, dùng tới hết 31/12/2026 (giờ VN),
   mỗi tài khoản Steam 1 lần (tính khi đơn ĐÃ TRẢ TIỀN — đơn chưa trả không tính). Áp cho chuyển khoản (ngân hàng 1, 2) và Visa/PayPal (USD tính theo giá đã giảm). */
const CP_DEF = { VNUT30: { pkg: 'vip', pct: 30, until: Date.parse('2027-01-01T00:00:00+07:00'), het: '31/12', once: true } };
async function cpCheck(env, raw, pkg, sid) {
  const k = String(raw || '').trim().toUpperCase().replace(/\s+/g, ''), c = CP_DEF[k];
  if (!k) return { ok: false, message: 'Chưa nhập mã giảm giá.' };
  if (!c) return { ok: false, message: 'Mã giảm giá không đúng.' };
  if (Date.now() >= c.until) return { ok: false, message: 'Mã ' + k + ' đã hết hạn.' };
  if (c.pkg && c.pkg !== String(pkg || '')) return { ok: false, message: 'Mã ' + k + ' chỉ dùng cho Gói Cao Cấp.' };
  if (c.once && env.KV && /^7656119\d{10}$/.test(String(sid || ''))) { try { if (await env.KV.get('cpu:' + k + ':' + sid)) return { ok: false, message: 'Tài khoản này đã dùng mã ' + k + ' rồi (mỗi tài khoản 1 lần).' }; } catch (e) {} }
  const pk = memCfg(env).pkgs.find((p) => p.k === String(pkg || '')); if (!pk) return { ok: false, message: 'Không có gói này.' };
  const vnd = Math.round(pk.vnd * (100 - c.pct) / 100);
  return { ok: true, code: k, pct: c.pct, vnd, base: pk.vnd, het: c.het, usd: ppUsd({ kind: 'cp', vnd }) };
}
async function memCoupon(env, b) { const r = await cpCheck(env, b.coupon, b.pkg, String(b.sid || '')); return [r, r.ok ? 200 : 400]; }
async function memNew(env, b) {
  const M = memCfg(env);
  if (!M.ready) return [{ ok: false, code: 'off', message: 'Chủ server chưa mở bán gói thành viên.' }, 503];
  const sid = String(b.sid || '');
  let uid = String(b.discord || '');
  if (!/^7656119\d{10}$/.test(sid)) return [{ ok: false, message: 'Steam ID không hợp lệ.' }, 400];
  { const ln = await dcLinked(env, sid); if (ln) uid = ln; } // 12/12: Discord người chơi tự liên kết qua Trạm đi trước Discord app gửi lên
  if (PKG_MAINT && !/^(g(2|7|17)|bp|vip|skin)$/.test(String(b.pkg || '')) && !ULTRA_DEF.some((p) => p.k === String(b.pkg || ''))) return [{ ok: false, code: 'off', message: 'Gói này đang bảo trì — hiện chỉ mở Gói Mở Rộng Gara, Skin Nâng Cao, Battle Pass Premium và Nạp ULTRA.' }, 503]; // 14/12: mở bán lại Skin Nâng Cao // 12/12: mở lại Battle Pass Premium (IslePilot mở hàng Premium theo vai trò) · 11/12: mở lại Nạp ULTRA (cộng qua IslePilot)
  if (!/^\d{15,21}$/.test(uid) && env.ISLEPILOT_API_KEY) uid = (await ipDiscordOf(env, sid)) || uid; // 11/12: web sập → lấy Discord đã liên kết trên IslePilot
  const up = ULTRA_DEF.find((p) => p.k === String(b.pkg || ''));
  if (up) { // nạp ULTRA: không cần Discord
    if (!M.C.ready || !(env.ISLEPILOT_API_KEY || env.SQM_KEY) || !(await ultraOn(env))) return [{ ok: false, code: 'off', message: 'Nạp ULTRA đang tạm đóng.' }, 503]; // 6/12: Synstack từ chối API cộng điểm (403) → đóng nạp cho tới khi bật ULTRA_ON=1
    const S0 = await getSec(env); if (S0.ban.includes(sid)) return [{ ok: false, code: 'banned', message: 'Steam ID này đã bị chủ server khoá.' }, 403];
    const rn = new Uint32Array(1); crypto.getRandomValues(rn);
    const code = 'VNUT' + String(10000000 + (rn[0] % 90000000)), name = nmStr(b.name).replace(/[\x00-\x1f<>]/g, '').slice(0, 32);
    await env.KV.put('ord:' + code, JSON.stringify({ kind: 'ultra', code, sid, name, k: up.k, pname: up.name, pts: up.pts, vnd: up.vnd, at: Date.now(), st: 'pending', paid: 0 }), { expirationTtl: 7 * 86400 });
    const des = 'TIENSINHHOAT2027 ' + code.slice(4);
    return await payAlt(env, [{ ok: true, order: code, vnd: up.vnd, pts: up.pts, pkg: up.k, pname: up.name, bank: M.C.bank, acc: M.C.acc, holder: M.C.name, des, qr: payQr(M.C, up.vnd, des), ttl: 7 * 86400 }, 200], code);
  }
  if (!/^\d{15,21}$/.test(uid)) return [{ ok: false, code: 'no_discord', message: 'Tài khoản chưa liên kết Discord — bấm LIÊN KẾT DISCORD trước rồi mua.' }, 400];
  const S = await getSec(env);
  if (S.ban.includes(sid)) return [{ ok: false, code: 'banned', message: 'Steam ID này đã bị chủ server khoá.' }, 403];
  const pk = M.pkgs.find((p) => p.k === String(b.pkg || '') && !p.off); // 15/12: gói đã ngừng bán riêng (Skin Nâng Cao → nằm trong Gói Cao Cấp)
  if (!pk) return [{ ok: false, message: 'Không có gói này.' }, 400];
  // 19/12 22:55 (chủ server): gói có slot gara mà tài khoản CHƯA liên kết Discord bên trang Kho khủng long thì máy chủ gara không tính vai trò
  // (đã có người trả 299k mà vẫn 3 slot) → chưa cho tạo đơn, hướng dẫn liên kết trước. Liên kết khác tài khoản Discord cũng chặn.
  if (GAR_ROLE_CAP[pk.k] && env.ISLEPILOT_API_KEY) {
    let gd = await ipDiscordOf(env, sid); if (!gd) gd = await ipDiscordOf(env, sid, true);
    if (gd === '' && ipDiscSeen) return [{ ok: false, code: 'no_gar_discord', message: 'Gói này có thêm chỗ trong Kho khủng long, nhưng tài khoản Steam của bạn CHƯA liên kết Discord ở trang Kho khủng long nên mua xong sẽ chưa được cộng chỗ. Đóng bảng này rồi bấm nút LIÊN KẾT DISCORD trong app (chỉ 1 lần), xong quay lại mua.' }, 400];
    if (gd && gd !== uid && (await dcTheoKho(env, sid, gd))) uid = gd; // 23/12: 2 Discord khác nhau → tự theo Discord của Kho
    if (gd && gd !== uid) return [{ ok: false, code: 'gar_discord_diff', message: 'Tài khoản Discord bạn liên kết ở trang Kho khủng long KHÁC với tài khoản Discord liên kết trong app. Dùng cùng 1 tài khoản Discord ở cả 2 nơi rồi mua lại, không thì mua xong sẽ không được cộng chỗ.' }, 400];
  }
  await memRoles(env, M); if (!pk.role) return [{ ok: false, code: 'soon', message: 'Gói này sắp mở bán — chủ server đang cài đặt.' }, 409];
  // 5/12: bỏ chờ 8 giây giữa 2 lần tạo đơn (chủ server yêu cầu) — vẫn còn giới hạn 90 yêu cầu/phút mỗi IP
  const mem = await dc(env, 'GET', '/guilds/' + M.guild + '/members/' + uid);
  if (mem.st === 404) return [{ ok: false, code: 'not_in_guild', message: 'Tài khoản Discord của bạn chưa vào server Discord Viet Nam Ultra — vào server trước rồi mua.' }, 409];
  if (!mem.ok) return [{ ok: false, code: 'bot', message: 'Trạm chưa kết nối được bot Discord (lỗi ' + mem.st + ') — báo chủ server.' }, 503];
  // 16/12 (chủ server: "mua là tự cộng, khỏi phải nhờ" · 02:00: "đang 7 mua thêm 2 thì thành 9"): GÓI GARA CỘNG DỒN.
  // · Đã có slot mua thêm (5 / 7 / 9 / 11) mà mua Garage 2 → +2 slot: lên mức kế (vai trò của mức đó) trong số ngày của gói; mức cũ giữ nguyên hạn. Cao nhất 13.
  // · Đang ở mức không nằm trong chuỗi (10 / 12 / 20) hoặc gói nhỏ hơn mức đang có → không tạo đơn, báo rõ để người chơi khỏi mất tiền oan.
  let stack = null;
  if (/^g\d+$/.test(pk.k) && GAR_ROLE_CAP[pk.k]) {
    await garStackLoad(env);
    const have = mem.j && Array.isArray(mem.j.roles) ? mem.j.roles.map(String) : [], cur = garCapOfRoles(M, have), get = GAR_ROLE_CAP[pk.k];
    // 20/12 14:43 (chủ server): MỌI gói gara đều cộng dồn — đang có chỗ mua thêm thì + đúng số chỗ của gói (20 + Garage 17 → 37, 10 + Garage 7 → 17, 5 + Garage 2 → 7…)
    const add = get - GAR_BASE;
    if (cur > GAR_BASE && add > 0) {
      const lv = GAR_STACK.find((x) => x.cap === cur + add);
      if (lv && lv.rid && lv.on) stack = { k: lv.k, rid: lv.rid, from: cur, to: lv.cap };
      else if (lv) return [{ ok: false, code: 'soon', message: 'Mức ' + lv.cap + ' chỗ gara đang được cài đặt — bạn thử lại sau ít phút nhé.' }, 409];
      else return [{ ok: false, code: 'gar_have', message: 'Bạn đang có ' + cur + ' chỗ gara. Mua thêm ' + pk.name + ' sẽ thành ' + (cur + add) + ' chỗ — mức này chưa được mở, nhắn chủ server để mở rồi mua (chưa tạo đơn, bạn không mất tiền).' }, 409];
    } else if (cur > get) return [{ ok: false, code: 'gar_have', message: 'Bạn đang có ' + cur + ' chỗ gara. ' + pk.name + ' chỉ cho tổng ' + get + ' chỗ nên không cộng thêm được — chọn gói lớn hơn nhé.' }, 409];
  }
  const rnd = new Uint32Array(1); crypto.getRandomValues(rnd);
  const code = 'VNUT' + String(10000000 + (rnd[0] % 90000000));
  const name = nmStr(b.name).replace(/[\x00-\x1f<>]/g, '').slice(0, 32);
  let vnd = pk.vnd, cp = null; // 13/12 tối: mã giảm giá
  if (b.coupon != null && String(b.coupon).trim()) { cp = await cpCheck(env, b.coupon, pk.k, sid); if (!cp.ok) return [{ ok: false, code: 'coupon', message: cp.message }, 400]; vnd = cp.vnd; }
  const ord = { kind: 'mem', code, sid, uid, name, k: pk.k, pname: pk.name, rid: pk.role, days: pk.days, vnd, at: Date.now(), st: 'pending', paid: 0 };
  if (stack) { ord.sk = stack.k; ord.srid = stack.rid; ord.pname = pk.name + ' · cộng dồn: ' + stack.from + ' → tổng ' + stack.to + ' chỗ'; } // sk / srid = quyền lợi thật được cấp (giá, mã giảm giá, PayPal vẫn theo gói đã bấm mua)
  if (cp) { ord.cp = cp.code; ord.base = cp.base; ord.usd = cp.usd; }
  await env.KV.put('ord:' + code, JSON.stringify(ord), { expirationTtl: 7 * 86400 });
  const des = 'TIENSINHHOAT2027 ' + code.slice(4);
  return await payAlt(env, [{ ok: true, order: code, vnd, days: pk.days, pkg: pk.k, pname: ord.pname, cp: cp ? cp.code : undefined, base: cp ? cp.base : undefined, pct: cp ? cp.pct : undefined, bank: M.C.bank, acc: M.C.acc, holder: M.C.name, des, qr: payQr(M.C, vnd, des), ttl: 7 * 86400 }, 200], code);
}
async function memGrant(env, o) {
  const r = await memRole(env, o.uid, o.srid || o.rid, true); // 16/12: đơn cộng dồn gara → vai trò của mức được cấp (srid)
  if (r.ok) { delete o.err; o.granted = Date.now(); return true; }
  o.err = 'Chưa gán được quyền lợi (Discord ' + r.st + ')'; return false;
}
async function memPaid(env, o, code, txid, amt) {
  if (o.cp && env.KV) { // 13/12 tối: mã giảm giá mỗi tài khoản 1 lần — lỡ tạo 2 đơn có mã rồi trả cả 2 thì đơn sau tính như giá thường (số ngày theo số tiền đã trả)
    try { const u = await env.KV.get('cpu:' + o.cp + ':' + o.sid); if (u && u !== String(code)) { o.days = Math.max(1, Math.floor(o.days * o.vnd / (Number(o.base) || o.vnd))); o.cpDup = 1; } else if (!u) await env.KV.put('cpu:' + o.cp + ':' + o.sid, String(code)); } catch (e) {}
  }
  const now = Math.floor(Date.now() / 1000), L = await memListGet(env);
  const ek = o.sk || o.k, erid = o.srid || o.rid; // 16/12: đơn cộng dồn gara ghi vào mức được cấp (g4 = 7 slot, g6 = 9, g8 = 11, g10 = 13), không phải gói đã bấm mua
  let m = L.find((x) => x.sid === o.sid && x.k === ek && !x.off);
  const base = Math.max(now, m ? Number(m.e) || 0 : 0);
  o.e = base + o.days * 86400; o.st = 'paid'; o.paidAt = Date.now();
  if (m) { m.e = o.e; m.uid = o.uid; } else { m = { sid: o.sid, uid: o.uid, k: ek, rid: erid, e: o.e }; L.push(m); }
  await env.KV.put('memlist', JSON.stringify(L));
  if (o.sk) { try { GAR_ROLE.delete(o.sid); } catch (e) {} } // app hỏi lại số slot ngay, không chờ hết 5 phút nhớ tạm
  await memGrant(env, o);
  await env.KV.put('ord:' + code, JSON.stringify(o), { expirationTtl: 30 * 86400 });
  await payLog(env, { k: 'mem_paid', tx: txid, amt, code, sid: o.sid, name: o.name, pk: o.k, sk: o.sk, e: o.e, err: o.err });
}
async function memStatusOf(env, o, code) {
  if (o.st === 'paid' && o.err) { await memGrant(env, o); await env.KV.put('ord:' + code, JSON.stringify(o), { expirationTtl: 30 * 86400 }); }
  return [{ ok: true, kind: 'mem', order: code, st: o.st, vnd: o.vnd, paid: o.paid || 0, days: o.days, pkg: o.k, pname: o.pname, e: o.e || null, err: o.err || undefined }, 200];
}
// chủ server kiểm bot: vào server chưa, vai trò bot có nằm trên các vai trò gói không
async function memCheck(env) {
  const M = memCfg(env); memRolesAt = 0;
  if (!env.DISCORD_BOT_TOKEN) return [{ ok: false, message: 'Chưa có DISCORD_BOT_TOKEN.' }, 200];
  await memRoles(env, M);
  const me = await dc(env, 'GET', '/users/@me'); if (!me.ok) return [{ ok: false, message: 'Token bot sai (' + me.st + ').' }, 200];
  const roles = await dc(env, 'GET', '/guilds/' + M.guild + '/roles'); if (!roles.ok) return [{ ok: false, message: 'Bot chưa vào server (' + roles.st + ').' }, 200];
  const bm = await dc(env, 'GET', '/guilds/' + M.guild + '/members/' + me.j.id);
  const pos = (id) => { const r = (roles.j || []).find((x) => x.id === id); return r ? r.position : -1; };
  const top = Math.max(-1, ...((bm.j && bm.j.roles) || []).map(pos));
  return [{ ok: true, bot: me.j.username, top, pkgs: M.pkgs.map((p) => ({ k: p.k, name: p.name, found: pos(p.role) >= 0, under_bot: pos(p.role) >= 0 && pos(p.role) < top })) }, 200];
}

// ===== 8/12: KẾ TOÁN TRÊN ĐIỆN THOẠI (/kt) — chỉ đọc. Điện thoại tự tạo khoá ECDSA (không xuất ra được), xin mã ghép;
// chủ server nhập mã ghép trong app (lệnh 'ktpair' ký bằng khoá chủ) → Trạm nhớ khoá công khai của điện thoại. Tối đa 5 máy, xoá được.
const KT_MAX = 8, KT_ALL = 80; // 14/12: 5 → 8 (máy tính + điện thoại dùng chung app quản lý) · 23/12: 8 máy MỖI NGƯỜI (chủ server / từng admin), tối đa 80 máy
const ktB64 = (s) => typeof s === 'string' && /^[A-Za-z0-9_-]{43}$/.test(s);
const ktId = (x) => String(x).slice(0, 16);
async function ktDevs(env) { try { return (await env.KV.get('ktdev', 'json')) || []; } catch (e) { return []; } }
async function ktPairNew(env, b, ip) {
  if (!env.KV) return [{ ok: false, message: 'Trạm chưa có KV.' }, 503];
  if (!ktB64(b.x) || !ktB64(b.y)) return [{ ok: false, message: 'Khoá điện thoại không hợp lệ.' }, 400];
  const w = throttle('ktpair:' + String(ip || 'x').slice(0, 64), 15e3); if (w) return [{ ok: false, code: 'rate', message: 'Chờ ' + w + ' giây rồi thử lại.' }, 429];
  try { await crypto.subtle.importKey('jwk', { kty: 'EC', crv: 'P-256', x: b.x, y: b.y, ext: true }, { name: 'ECDSA', namedCurve: 'P-256' }, false, ['verify']); } catch (e) { return [{ ok: false, message: 'Khoá điện thoại không hợp lệ.' }, 400]; }
  const rn = new Uint32Array(1); crypto.getRandomValues(rn);
  const code = String(10000000 + (rn[0] % 90000000));
  const as = QL_SID.test(String(b.sid || '')) && String(b.sid) !== KT_OWNER ? { sid: String(b.sid), nm: qlTxt(b.nm, 32) } : null; // 23/12: máy của admin (tự khai Steam ID, chủ server duyệt mới vào được)
  if (as && !as.nm) { const q = (await qlAdms(env)).find((z) => z.sid === as.sid); if (q) as.nm = q.name; }
  await env.KV.put('ktp:' + code, JSON.stringify({ x: b.x, y: b.y, at: Date.now(), ua: String(b.ua || '').replace(/[\x00-\x1f<>]/g, '').slice(0, 60), sid: as ? as.sid : undefined, nm: as ? as.nm : undefined }), { expirationTtl: 600 });
  let dm = false; try { dm = await ktPairDm(env, code, String(b.ua || '').replace(/[\x00-\x1f<>]/g, '').slice(0, 60), ip, as); } catch (e) {}
  return [{ ok: true, code, id: ktId(b.x), ttl: 600, dm }, 200];
}
// 14/12: máy mới xin vào app quản lý bằng mã ghép → bot nhắn riêng cho chủ server trên Discord, bấm "Cho vào" là xong
// (không cần đăng nhập Steam — nhà mạng VN chặn trang Steam). Chống spam: tối đa 1 tin / 20 giây, 30 tin / ngày.
let ktDmAt = 0;
async function ktOwnerDc(env) { if (env.OWNER_DISCORD_ID && /^\d{15,21}$/.test(env.OWNER_DISCORD_ID)) return String(env.OWNER_DISCORD_ID); let u = ''; try { u = await dcOf(env, KT_OWNER); } catch (e) {} if (!/^\d{15,21}$/.test(u)) { try { u = await ipDiscordOf(env, KT_OWNER); } catch (e) {} } return /^\d{15,21}$/.test(u) ? u : ''; }
async function dcPost(env, path, body, method) {
  const r = await fetch('https://discord.com/api/v10' + path, { method: method || 'POST', headers: { Authorization: 'Bot ' + env.DISCORD_BOT_TOKEN, 'content-type': 'application/json' }, body: JSON.stringify(body) });
  let j = null; try { j = await r.json(); } catch (e) {} return { ok: r.ok, st: r.status, j };
}
async function ktPairDm(env, code, ua, ip, as) {
  if (!env.DISCORD_BOT_TOKEN || !env.KV || Date.now() - ktDmAt < 20e3) return false;
  const dk = 'ktdm:' + new Date(Date.now() + 7 * 3600e3).toISOString().slice(0, 10), n = Number(await env.KV.get(dk)) || 0; if (n >= 30) return false;
  const uid = await ktOwnerDc(env); if (!uid) return false;
  ktDmAt = Date.now(); await env.KV.put(dk, String(n + 1), { expirationTtl: 2 * 86400 });
  const ch = await dcPost(env, '/users/@me/channels', { recipient_id: uid }); if (!ch.ok || !ch.j || !ch.j.id) return false;
  const r = await dcPost(env, '/channels/' + ch.j.id + '/messages', {
    content: (as ? '🔐 **Admin xin vào app Quản lý Viet Nam Ultra**\nTự khai: **' + (as.nm || 'chưa ghi tên') + '** · Steam ID `' + as.sid + '`\nMáy: **' : '🔐 **Có máy xin vào app Quản lý Viet Nam Ultra với TOÀN QUYỀN chủ server**\nMáy: **') + (ua || 'Không rõ') + '**\nMã ghép trên máy đó: **' + code.slice(0, 4) + ' ' + code.slice(4) + '**' + (ip ? '\nIP: ' + String(ip).slice(0, 45) : '') + (as ? '\nHỏi lại người đó xem đúng mã này không. Vào rồi chỉ dùng được các quyền mày bật trong mục Admin.' : '\nKhông phải máy của mày thì bấm **Từ chối**.') + ' Mã hết hạn sau 10 phút.',
    components: [{ type: 1, components: [{ type: 2, style: 3, label: as ? 'Cho vào với quyền admin' : 'Cho vào (toàn quyền)', custom_id: 'kt:ok:' + code }, { type: 2, style: 4, label: 'Từ chối', custom_id: 'kt:no:' + code }] }] });
  return !!r.ok;
}
async function ktPairCmd(env, a) { // lệnh của app chủ (đã kiểm chữ ký khoá chủ)
  if (!env.KV) return [{ ok: false, message: 'Trạm chưa có KV.' }, 503];
  const op = String(a.op || 'list'); let L = await ktDevs(env);
  const AD = await qlAdms(env), whoN = (d) => (!d.sid || d.sid === KT_OWNER ? '' : (AD.find((q) => q.sid === d.sid) || {}).name || d.sid), ofP = (d) => d.sid || KT_OWNER;
  const view = () => L.map((d) => ({ id: d.id, name: d.name, at: d.at, seen: d.seen || 0, exp: d.exp || 0, who: whoN(d) }));
  if (op === 'peek') { // 23/12: xem mã ghép này là của ai trước khi duyệt
    const p = /^\d{8}$/.test(String(a.code || '').replace(/\D/g, '')) ? await env.KV.get('ktp:' + String(a.code).replace(/\D/g, ''), 'json') : null;
    return p ? [{ ok: true, ua: p.ua || '', sid: p.sid || '', nm: p.nm || '' }, 200] : [{ ok: false, message: 'Mã ghép sai hoặc đã hết hạn (10 phút).' }, 200];
  }
  if (op === 'add') {
    const code = String(a.code || '').replace(/\D/g, '');
    if (!/^\d{8}$/.test(code)) return [{ ok: false, message: 'Mã ghép gồm 8 chữ số (hiện trên điện thoại).' }, 400];
    const p = await env.KV.get('ktp:' + code, 'json');
    if (!p) return [{ ok: false, message: 'Mã ghép sai hoặc đã hết hạn (10 phút) — mở lại trang trên điện thoại để lấy mã mới.' }, 404];
    const id = ktId(p.x), name = String(a.name || p.ua || 'Điện thoại').replace(/[\x00-\x1f<>]/g, '').slice(0, 40).trim() || 'Điện thoại';
    L = L.filter((d) => d.id !== id);
    const asid = a.as === 'own' ? '' : QL_SID.test(String(a.as || '')) && String(a.as) !== KT_OWNER ? String(a.as) : (p.sid || ''); // 23/12: máy của chủ server ('') hay của admin nào
    if (L.length >= KT_ALL || L.filter((d) => ofP(d) === (asid || KT_OWNER)).length >= KT_MAX) return [{ ok: false, message: 'Người này đã ghép đủ ' + KT_MAX + ' máy — xoá bớt máy cũ rồi ghép lại.' }, 409];
    let anm = ''; if (asid) { const x = await qlAdmAdd(env, asid, p.sid === asid ? p.nm : ''); anm = x.name; AD.length = 0; AD.push(...(await qlAdms(env))); }
    L.push(Object.assign({ id, x: p.x, y: p.y, name, at: Date.now() }, asid ? { sid: asid } : {}));
    await env.KV.put('ktdev', JSON.stringify(L)); try { await env.KV.delete('ktp:' + code); } catch (e) {}
    ktKeyMem.clear(); ktDevMem = null;
    return [{ ok: true, devs: view(), message: asid ? 'Đã cho admin ' + anm + ' vào app.' : 'Đã ghép ' + name + '.' }, 200];
  }
  if (op === 'del') { L = L.filter((d) => d.id !== String(a.id || '')); await env.KV.put('ktdev', JSON.stringify(L)); ktKeyMem.clear(); ktDevMem = null; }
  return [{ ok: true, devs: view() }, 200];
}
const ktKeyMem = new Map(); let ktDevMem = null;
async function ktVerify(env, b) {
  const t = Number(b.t), n = String(b.n || ''), id = String(b.id || '');
  if (!isFinite(t) || Math.abs(Date.now() / 1000 - t) > 300 || !/^[A-Za-z0-9_-]{8,64}$/.test(n) || !/^[A-Za-z0-9_-]{16}$/.test(id)) return 'Yêu cầu quá hạn hoặc sai định dạng — kiểm tra giờ trên điện thoại.';
  if (usedN.has('kt' + n)) return 'Yêu cầu đã được dùng.';
  if (!ktDevMem || Date.now() - ktDevMem.at > 30e3) ktDevMem = { at: Date.now(), L: await ktDevs(env) };
  let d = ktDevMem.L.find((x) => x.id === id);
  if (!d && Date.now() - ktDevMem.at > 3e3) { ktDevMem = { at: Date.now(), L: await ktDevs(env) }; d = ktDevMem.L.find((x) => x.id === id); } // vừa ghép xong ở máy Cloudflare khác
  if (!d) return 'not_paired';
  if (d.exp && Date.now() > d.exp) return 'not_paired'; // đăng nhập Steam hết 30 ngày → đăng nhập lại
  let k = ktKeyMem.get(id);
  if (!k) { k = await crypto.subtle.importKey('jwk', { kty: 'EC', crv: 'P-256', x: d.x, y: d.y, ext: true }, { name: 'ECDSA', namedCurve: 'P-256' }, false, ['verify']); ktKeyMem.set(id, k); }
  const msg = new TextEncoder().encode('VNUTKT1|' + id + '|' + t + '|' + n + '|' + String(b.cmd || '') + '|' + JSON.stringify(b.a || {}));
  let ok = false; try { ok = await crypto.subtle.verify(ECDSA, k, unb64u(String(b.sig || '')), msg); } catch (e) {}
  if (!ok) return 'Chữ ký điện thoại không hợp lệ.';
  usedN.set('kt' + n, 1); if (usedN.size > 5000) usedN.clear();
  b._dev = d; // 23/12: máy nào gọi (phân quyền admin)
  if (!d.seen || Date.now() - d.seen > 6 * 3600e3) { d.seen = Date.now(); try { const L = await ktDevs(env), x = L.find((y) => y.id === id); if (x) { x.seen = d.seen; await env.KV.put('ktdev', JSON.stringify(L)); } } catch (e) {} }
  return '';
}
// ===================================================================================================================================
// 23/12 (chủ server): APP QUẢN LÝ MỚI (mẫu A) — hồ sơ người chơi (chỉ số, đột biến, kho, con đã chết, ví, gói), quà và cửa hàng, phân quyền admin,
// nhật ký "ai đã làm gì". Mọi quyền kiểm Ở TRẠM (qlNeed), app chỉ ẩn nút cho gọn.
// Quyền: pl xem + nhắn + cảnh cáo · dino sửa khủng long / đột biến / kho / khôi phục · ban kick + cấm · watch liên minh, nhóm đông · xr dò wall + người chơi ảo
//        map bản đồ (vị trí mọi người, vùng x8, cây, tượng, đèn) · srv máy chủ · gift quà và cửa hàng · ult cộng Ultra + gói · money tiền · sys hệ thống
const QL_PERM = ['pl', 'dino', 'ban', 'watch', 'xr', 'map', 'srv', 'gift', 'ult', 'money', 'sys'];
const QL_DEF = { pl: 1, dino: 1, ban: 1, watch: 1 }; // admin mới: chỉ các quyền này, còn lại chủ server bật
const QL_PN = { pl: 'người chơi', dino: 'khủng long', ban: 'kick và cấm', watch: 'giám sát', xr: 'mở rộng', map: 'bản đồ', srv: 'máy chủ', gift: 'quà và cửa hàng', ult: 'Ultra và gói', money: 'xem tiền', sys: 'hệ thống' };
const QL_SID = /^7656119\d{10}$/;
const qlTxt = (v, n) => String(v == null ? '' : v).replace(/[\x00-\x1f<>]+/g, ' ').replace(/\s+/g, ' ').trim().slice(0, n || 80);
let qlAdmMem = null;
async function qlAdms(env, fresh) {
  if (!fresh && qlAdmMem && Date.now() - qlAdmMem.at < 15e3) return qlAdmMem.L;
  let L = []; try { L = (await env.KV.get('qladm', 'json')) || []; } catch (e) {}
  qlAdmMem = { at: Date.now(), L: Array.isArray(L) ? L : [] }; return qlAdmMem.L;
}
async function qlAdmPut(env, L) { await env.KV.put('qladm', JSON.stringify(L)); qlAdmMem = null; }
async function qlAdmAdd(env, sid, name) { // thêm admin (đã có thì giữ quyền cũ, chỉ mở lại)
  const L = (await qlAdms(env, true)).slice(); let x = L.find((q) => q.sid === sid);
  if (x) { if (name && (!x.name || x.name === sid)) x.name = name; delete x.off; } else { x = { sid, name: name || sid, p: Object.assign({}, QL_DEF), at: Date.now() }; L.push(x); }
  await qlAdmPut(env, L); return x;
}
async function qlWho(env, d) { // máy nào là của ai: không ghi sid (máy ghép cũ) hoặc đúng Steam ID chủ → chủ server
  const sid = String((d && d.sid) || '');
  if (!sid || sid === KT_OWNER) return { own: true, sid: KT_OWNER, name: 'Chủ server', p: {} };
  const x = (await qlAdms(env)).find((q) => q.sid === sid && !q.off); if (!x) return null;
  return { own: false, sid, name: x.name || sid, p: x.p || {} };
}
const QL_PP = { find: 'pl', off: 'pl', mems: 'pl', tags: 'pl', get: 'pl', live: 'pl', gen: 'pl', deaths: 'pl', gar: 'pl', warns: 'pl', warn: 'pl', bans: 'pl', tps: 'dino', species: 'dino',
  set: 'dino', fill: 'dino', mut: 'dino', prime: 'dino', freeze: 'dino', pow: 'dino', scale: 'dino', swap: 'dino', setgen: 'dino', tp: 'dino', unstuck: 'dino', bait: 'dino', slay: 'dino',
  restore: 'dino', garadd: 'dino', gardel: 'dino', ban: 'ban', unban: 'ban' };
function qlNeed(cmd, a) { // '' = ai vào được app cũng xem được · 'own' = chỉ chủ server
  if (cmd === 'data') return 'money';
  const g = cmd.slice(0, 2), c = cmd.slice(2), op = String((a && a.op) || '');
  if (g === 'q.') {
    if (c === 'st' || c === 'pl') return '';
    if (c === 'lm' || c === 'dg' || c === 'lmcfg') return 'watch';
    if (c === 'perf') return 'sys';
    if (c === 'rcon') return op === 'dm' ? 'pl' : op === 'kick' || op === 'ban' ? 'ban' : 'srv';
    if (c === 'rs' || c === 'gapcfg' || c === 'dacfg' || c === 'dt') return 'srv';
    if (c === 'zx' || c === 'pa' || c === 'sa' || c === 'alcfg') return 'map';
    if (c === 'xr' || c === 'xrp' || c === 'bvcfg' || c === 'bvis') return 'xr';
    return 'own';
  }
  if (g === 'k.') {
    if (c === 'ult' || c === 'mem' || c === 'auto') return 'ult';
    if (c === 'plog') return 'pl';
    if (c === 'ds') return 'gift';
    if (c === 'cf') return 'sys';
    if (c === 'hist' || c === 'ord' || c === 'exp' || c === 'alt') return 'money';
    return 'own'; // k.dev (duyệt máy) và lệnh lạ
  }
  if (g === 'p.') return QL_PP[c] || 'own';
  if (g === 'g.') return 'gift';
  return 'own'; // a.* (admin, nhật ký)
}
// ---- nhật ký việc đã làm (ai · lúc nào · với ai) — D1, giữ 120 ngày ----
let qlLogReady = false;
async function qlLogDb(env) {
  if (!env.DB) return null;
  if (!qlLogReady) {
    await env.DB.batch(["CREATE TABLE IF NOT EXISTS ql_log (id INTEGER PRIMARY KEY AUTOINCREMENT, at INTEGER NOT NULL, bs TEXT NOT NULL, bn TEXT NOT NULL DEFAULT '', sid TEXT NOT NULL DEFAULT '', pn TEXT NOT NULL DEFAULT '', w TEXT NOT NULL)",
      'CREATE INDEX IF NOT EXISTS ql_log_at ON ql_log (at)', 'CREATE INDEX IF NOT EXISTS ql_log_sid ON ql_log (sid)'].map((q) => env.DB.prepare(q)));
    qlLogReady = true;
  }
  return env.DB;
}
async function qlLog(env, who, w, sid, pn) {
  try {
    const db = await qlLogDb(env); if (!db) return;
    await db.prepare('INSERT INTO ql_log (at, bs, bn, sid, pn, w) VALUES (?, ?, ?, ?, ?, ?)').bind(Date.now(), who.sid, qlTxt(who.name, 40), QL_SID.test(String(sid || '')) ? String(sid) : '', qlTxt(pn, 40), qlTxt(w, 300)).run();
    if (Math.random() < 0.01) await db.prepare('DELETE FROM ql_log WHERE at < ?').bind(Date.now() - 120 * 86400e3).run();
  } catch (e) {}
}
function qlSay(cmd, a) { // lệnh cũ (q.* / k.*) → câu ghi nhật ký; lệnh chỉ xem → ''
  const op = String(a.op || ''), t = (v, n) => qlTxt(v, n || 120), on = (v) => (v ? 'bật' : 'tắt');
  if (cmd === 'q.rcon') return op === 'announce' ? 'thông báo toàn server: ' + t(a.msg) : op === 'dm' ? 'nhắn riêng: ' + t(a.msg) : op === 'kick' ? 'kick' + (a.msg ? ': ' + t(a.msg) : '') : op === 'ban' ? 'cấm ' + (Number(a.min) ? a.min + ' phút' : 'vĩnh viễn') + (a.msg ? ': ' + t(a.msg) : '') : op === 'save' ? 'lưu thế giới' : op === 'wipe' ? 'xoá xác' : 'lệnh máy chủ ' + t(op, 20);
  if (cmd === 'q.rs') return a.set ? 'sửa lịch tự khởi động lại' + (a.set.on != null ? ' (' + on(a.set.on) + ')' : a.set.times != null ? ': ' + (t(a.set.times).replace(/,/g, ', ') || 'bỏ hết mốc giờ') : a.set.warn != null ? ' (báo trước ' + t(a.set.warn, 40) + ' phút)' : '') : '';
  if (cmd === 'q.dacfg') return Number(a.on) === 2 ? 'mở bảng màu ngoại hình cho mọi người' : Number(a.on) === 1 ? 'mở bảng màu ngoại hình cho riêng chủ server' : 'tắt bảng màu ngoại hình';
  if (cmd === 'q.gapcfg') return on(a.on) + ' gắp khủng long (phím G)';
  if (cmd === 'q.dt') return a.on == null ? '' : Number(a.on) === 1 ? 'mở đấu trường cho mọi người' : Number(a.on) === 2 ? 'mở đấu trường cho riêng chủ server' : 'tắt đấu trường';
  if (cmd === 'q.zx') return a.set ? 'sửa vùng tăng trưởng (' + on(a.set.on) + ', x' + (Number(a.set.k) || '?') + ')' : '';
  if (cmd === 'q.pa') return op ? { here: 'trồng cây trước mặt', at: 'trồng cây trên bản đồ', scale: 'đổi cỡ cây', del: 'xoá cây đã trồng', cut: 'chặt cây có sẵn' }[op] || '' : '';
  if (cmd === 'q.sa') return op && op !== 'mats' ? { here: 'đặt tượng trước mặt', at: 'đặt tượng trên bản đồ', scale: 'đổi cỡ tượng', rot: 'xoay tượng', move: 'dời tượng', light: 'đổi đèn tượng', mat: 'đổi màu tượng', del: 'xoá tượng' }[op] || '' : '';
  if (cmd === 'q.alcfg') return a.on != null ? on(a.on) + ' đèn đi theo' : 'đặt đèn F7 cao ' + String(Math.round((Number(a.z) || 0) / 10) / 10).replace('.', ',') + ' m';
  if (cmd === 'q.bvcfg') return 'chỉnh tiếng kêu người chơi ảo'; if (cmd === 'q.bvis') return 'chọn người chơi ảo được hiện';
  if (cmd === 'q.xrp') {
    const k = a.kv && typeof a.kv === 'object' ? a.kv : {}, o2 = String(k.op || ''), so = (v) => String(Math.round(Number(v) || 0));
    if (a.to === 't') return o2 === 'stop' ? 'dừng dò wall' : 'dò wall người chơi';
    if (a.to === 'm') {
      if (o2 === 'v2') return 'đặt ' + so(k.n) + ' người chơi ảo lên bản đồ'; if (o2 === 'v3') return 'đặt ' + so(k.n) + ' người chơi ảo quanh người chơi';
      if (o2 === 'k1') return 'đổi cài đặt bảng K.O'; if (o2 === 'h1') return 'đổi cài đặt chống gian lận'; if (o2 === 'h2') return 'soi ngay người chơi'; if (o2 === 'h3') return 'xoá 1 bản ghi bằng chứng'; // 25/12
      if (o2 === 'v4') return 'gỡ 1 nhóm người chơi ảo'; if (o2 === 'v5') return 'gỡ hết nhóm người chơi ảo đặt tay';
      const P = []; if (k.n != null) P.push('số lượng ' + so(k.n)); if (k.vm != null) P.push({ 0: 'hiện theo số', 1: 'hiện hết', 2: 'ẩn hết' }[k.vm] || 'đổi kiểu hiện'); if (k.v != null) P.push('hiện ' + so(k.v) + ' con'); if (k.mv != null) P.push(on(k.mv) + ' đi lại'); if (k.cx != null) P.push('đổi vùng thả'); else if (k.r != null) P.push('vùng thả rộng ' + so(k.r) + ' m');
      return 'người chơi ảo' + (P.length ? ': ' + P.join(', ') : '');
    }
    return k.on != null ? on(k.on) + ' máy dò wall' : k.h1 != null ? on(k.h1) + ' mồi tàng hình' : k.m_add != null ? 'thêm nick mồi' : k.m_del != null ? 'bỏ nick mồi' : 'chỉnh dò wall';
  }
  if (cmd === 'q.lmcfg') return 'chỉnh máy dò liên minh / nhóm đông';
  if (cmd === 'k.ult') return op === 'give' ? (Number(a.amt) > 0 ? 'cộng ' : 'trừ ') + Math.abs(Number(a.amt) || 0).toLocaleString('vi-VN') + ' Ultra' + (a.note ? ' (' + t(a.note, 80) + ')' : '') : '';
  if (cmd === 'k.mem') return op === 'list' ? '' : 'cộng ' + ({ vip: 'Gói Cao Cấp', bp: 'Battle Pass', g17: 'gói Garage 17', g7: 'gói Garage 7', g2: 'gói Garage 2', skin: 'Skin Nâng Cao' }[a.k] || 'gói ' + t(a.k, 12)) + ' tới hết ngày ' + t(a.until, 12).split('-').reverse().join('/');
  if (cmd === 'k.auto') return op === 'add' ? 'cộng ' + (Number(a.days) || 0) + ' ngày Tự Động Nuôi' : '';
  if (cmd === 'k.exp') return op === 'add' ? 'ghi khoản chi ' + (Number(a.amt) || 0).toLocaleString('vi-VN') + ' đ: ' + t(a.note, 80) : op === 'del' ? 'xoá 1 khoản chi' : '';
  if (cmd === 'k.alt') return op === 'get' || !op ? '' : 'ngân hàng 2: ' + (op === 'ok' ? 'duyệt đơn ' : op === 'no' ? 'từ chối đơn ' : op === 'set' ? on(a.on) + ' chế độ ngân hàng 1 bảo trì' : t(op, 20)) + t(a.code, 16);
  if (cmd === 'k.ds') return 'đăng cửa hàng lên Discord';
  if (cmd === 'k.dev') return op === 'add' ? 'cho 1 máy vào app' : op === 'del' ? 'xoá 1 máy' : '';
  return '';
}
// ---- đọc bản ghi người chơi của máy chủ kho ----
const qlRec = (r) => { const d = r && r.data; const p = d && (d.data || d.player || d); return p && typeof p === 'object' && !Array.isArray(p) ? p : null; };
const qlOk = (r) => !!(r && r.status >= 200 && r.status < 300 && !(r.data && (r.data.error || r.data.ok === false)));
const qlT = (v) => { if (v == null || v === '') return 0; if (typeof v === 'number') return v > 1e12 ? v : v > 1e9 ? v * 1000 : 0; const t = Date.parse(String(v)); return isFinite(t) ? t : 0; };
const qlYes = (v) => v === true || v === 1 || v === 'true';
const qlArr = (d, ks) => { if (Array.isArray(d)) return d; for (const k of ks) if (d && Array.isArray(d[k])) return d[k]; for (const k of Object.keys(d || {})) if (Array.isArray(d[k])) return d[k]; return []; };
const qlSex = (v) => { v = String(v == null ? '' : v).toLowerCase(); return /^f|cái|cai/.test(v) ? 'f' : /^m|đực|duc/.test(v) ? 'm' : ''; };
function qlDino(P) {
  const D = P && P.dino && typeof P.dino === 'object' ? Object.assign({}, P, P.dino) : P; if (!D) return null;
  const sp = ipSp(ipPick(D, ['species', 'class', 'dino'])), g = ipGr(ipPick(D, ['growth', 'growthPercent'])); if (!sp || g == null) return null;
  const S = ipStatsOf(P), o = { sp, g: Math.round(g * 10) / 10, st: {} };
  for (const k of ['carb', 'protein', 'lipid']) if (S[k].v != null && !S[k].max && S.hunger.max) S[k].max = S.hunger.max;
  for (const k of ['health', 'stamina', 'hunger', 'thirst', 'carb', 'protein', 'lipid', 'oxygen', 'blood']) { const p = ipPct(S[k]); if (p != null) o.st[k] = Math.round(p); }
  o.sex = qlSex(ipPick(D, ['gender', 'sex'])); if (!o.sex) { const f = ipPick(D, ['isFemale', 'female']); if (f != null) o.sex = qlYes(f) ? 'f' : 'm'; }
  const pr = ipPick(D, ['isPrimeElder', 'primeElder', 'isPrime']); o.prime = pr == null ? null : qlYes(pr);
  for (const k of Object.keys(D)) if (/frozen|growth_?paused|growthPaused|growth_?stopped/i.test(k) && typeof D[k] !== 'object') { o.frozen = qlYes(D[k]); break; }
  const wt = Number(ipPick(D, ['weight', 'mass', 'bodyWeight'])); if (isFinite(wt) && wt > 0) o.wt = Math.round(wt);
  const ms = (P.dino && P.dino.mutationSlots) || P.mutationSlots; if (ms && typeof ms === 'object') o.m = mgSlots(ms);
  return o;
}
function qlDisc(P) { // Discord đã liên kết: tìm ở mọi chỗ có chữ "discord" trong bản ghi (như ipDiscordOf)
  let id = '', name = ''; const nm = (o) => qlTxt(o.username || o.globalName || o.global_name || o.displayName || o.name || o.tag, 40);
  const walk = (o, dep, dk) => { if (id || !o || typeof o !== 'object' || dep > 4) return; for (const k of Object.keys(o)) { const v = o[k], isd = dk || /discord/i.test(k); if (isd && (typeof v === 'string' || typeof v === 'number') && /^\d{15,21}$/.test(String(v)) && /id$|^id|discord/i.test(k)) { id = String(v); if (dk) name = nm(o); return; } if (v && typeof v === 'object') walk(v, dep + 1, isd); } };
  walk(P, 0, false); if (!id) return null; return { id, name: name || qlTxt(P.discordName || P.discordUsername || P.discordTag, 40) };
}
function qlBan(P) { const b = P && (P.ban || P.activeBan || (P.banned && typeof P.banned === 'object' ? P.banned : null)); if (b && typeof b === 'object') { if (b.active === false || b.banned === false) return null; return { why: qlTxt(b.reason || b.message, 120), until: qlT(b.expiresAt || b.until || b.expires || b.endsAt), at: qlT(b.createdAt || b.at || b.bannedAt) }; } return P && qlYes(P.banned || P.isBanned) ? { why: qlTxt(P.banReason, 120), until: qlT(P.banExpiresAt || P.bannedUntil), at: 0 } : null; }
function qlPRow(P) { // 1 dòng trong danh sách tìm / vừa thoát
  const sid = String((P && (P.steamId || P.steam_id || P.steamID || P.id)) || ''); if (!QL_SID.test(sid)) return null;
  const D = qlDino(P); return { s: sid, n: qlTxt(ipPick(P, ['name', 'persona', 'displayName', 'playerName', 'lastName']), 40) || sid, on: qlYes(P.online), at: qlT(ipPick(P, ['lastSeen', 'lastSeenAt', 'last_seen', 'lastOnline', 'lastOnlineAt', 'lastJoin', 'updatedAt'])), sp: D ? D.sp : '', g: D ? D.g : null };
}
let qlPowMem = null;
async function qlPow(env, sid) { // công tắc đang bật của người này (bất tử, thể lực vô hạn, da cầu vồng, khoá tăng trưởng) — cả server đọc chung, nhớ 12 giây
  if (!qlPowMem || Date.now() - qlPowMem.at > 12e3) {
    const [a, b] = await Promise.all([ipApi(env, 'GET', '/player-powers'), ipApi(env, 'GET', '/growth-overrides')]), M = {};
    const id = (x) => String((x && (x.steamId || x.steam_id || x.playerSteamId || (x.player && x.player.steamId))) || '');
    for (const x of qlOk(a) ? qlArr(a.data, ['powers', 'players', 'items', 'data']) : []) { const s = id(x); if (!QL_SID.test(s)) continue; M[s] = Object.assign(M[s] || {}, { god: qlYes(ipPick(x, ['godmode', 'god', 'godMode'])), stam: qlYes(ipPick(x, ['infiniteStamina', 'stamina', 'infinite_stamina'])), rb: qlYes(ipPick(x, ['rainbowSkin', 'rainbow', 'rainbow_skin'])) }); }
    for (const x of qlOk(b) ? qlArr(b.data, ['overrides', 'players', 'items', 'data']) : []) { const s = id(x); if (!QL_SID.test(s)) continue; const f = ipPick(x, ['frozen', 'stopped', 'growthStopped', 'isFrozen', 'paused']); M[s] = Object.assign(M[s] || {}, { frozen: f == null ? /stop|frozen|freeze/i.test(String(ipPick(x, ['mode', 'state', 'status', 'action']) || 'stop')) : qlYes(f) }); }
    qlPowMem = { at: Date.now(), M, ok: qlOk(a), ok2: qlOk(b), st: [a && a.status, qlTxt(JSON.stringify((a && a.data) || '').slice(0, 160), 160), b && b.status, qlTxt(JSON.stringify((b && b.data) || '').slice(0, 160), 160)] };
  }
  return Object.assign({ god: false, stam: false, rb: false, frozen: false, ok: qlPowMem.ok }, qlPowMem.M[sid] || {});
}
let qlTagMem = null; // thẻ bang hội [ABC] theo Steam ID — nhớ 60 giây
async function qlTags(env) {
  if (qlTagMem && Date.now() - qlTagMem.at < 60e3) return qlTagMem.T; const T = {};
  try { const db = await gdDb(env); if (db) for (const r of (await db.prepare('SELECT m.sid AS sid, g.tag AS tag FROM gd_m m JOIN gd_g g ON g.id = m.gid WHERE g.dead = 0 LIMIT 5000').all()).results || []) T[r.sid] = r.tag; } catch (e) { if (qlTagMem) return qlTagMem.T; }
  qlTagMem = { at: Date.now(), T }; return T;
}
function qlPkg(k) { const m = /^g(\d+)$/.exec(String(k)); return m ? 'Gói Mở Rộng Garage ' + m[1] : k === 'vip' ? 'Gói Cao Cấp' : String(k); }
const qlSleep = (ms) => new Promise((z) => setTimeout(z, ms));
const qlMutOk = (x) => !x || /^[A-Za-z][A-Za-z '\-]{1,39}$/.test(x);
function qlMut16(m) { // 16 ô gửi từ app → { active, parent, elderA, elderB } (mỗi nhóm không trùng) hoặc null
  const S = mgSlots(m); for (const k of MG_GRP) { if (S[k].some((x) => !qlMutOk(x))) return null; const L = S[k].filter(Boolean).map((x) => x.toLowerCase()); if (new Set(L).size !== L.length) return null; }
  return S;
}
async function qlMutPut(env, sid, S) { return ipApi(env, 'POST', '/commands', { action: 'mutations', steamId: sid, active: rbNone(S.active), parent: rbNone(S.parent), elderA: rbNone(S.elderA), elderB: rbNone(S.elderB) }); }
async function qlEnt(env, sid, n, g) { let r = await relayEnt(env, sid, n, g); if (!r.ok && !/khong thay|chet/i.test(String(r.message || ''))) { await qlSleep(2600); r = await relayEnt(env, sid, n, g); } return r; }
// Tặng 1 con vào kho: mua con mẫu cùng loài ở Shop khủng long (bù đúng giá, ví người chơi không đổi), Trạm NHỚ đột biến + số đời + % (rbpend) —
// người chơi lấy ra khỏi kho là app tự cộng lại (cùng cách con F3 của Tự động trùng sinh).
async function qlGive(env, sid, q, why) {
  const sh = await ipShopDinos(env), it = rbTpl(sh.list, q.sp) || vsdTpl(sh.list, q.sp);
  if (!it) return { ok: false, message: 'Shop khủng long chưa có con mẫu ' + q.sp + ' nên chưa đưa vào kho được. Thêm loài này vào Shop rồi làm lại.' };
  const G0 = await rbGarIds(env, sid); if (!G0) return { ok: false, message: 'Chưa đọc được kho của người này — thử lại sau vài giây.' };
  const oid = 'vnqg:' + sid + ':' + Date.now().toString(36) + Math.random().toString(36).slice(2, 6); let paid = false;
  if (it.price > 0) { const c = await ipApi(env, 'POST', '/players/' + sid + '/currency', { amount: it.price, reason: 'Viet Nam Ultra · admin tặng khủng long (bù giá)' }, oid + ':c'); if (!qlOk(c)) return { ok: false, message: 'Chưa đưa vào kho được — ' + ipErr(c) }; paid = true; }
  const br = await ipApi(env, 'POST', '/shop/dinos/' + encodeURIComponent(it.ipid) + '/buy', { steamId: sid }, oid + ':b'); await garDrop(sid);
  if (!qlOk(br)) {
    if (paid) { try { await ipApi(env, 'POST', '/players/' + sid + '/currency', { amount: -it.price, reason: 'Viet Nam Ultra · thu lại (chưa đưa được vào kho)' }, oid + ':r'); } catch (e) {} }
    const e = ipErr(br); return { ok: false, message: /garage is full/i.test(e) ? 'Kho của người này đã đầy' + (((e.match(/max (\d+)/) || [])[1]) ? ' (' + e.match(/max (\d+)/)[1] + ' chỗ)' : '') + '.' : 'Chưa đưa vào kho được — ' + e };
  }
  let nid = ''; for (let i = 0; i < 4 && !nid; i++) { if (i) await qlSleep(900); const G1 = await rbGarIds(env, sid); if (G1) { const n = G1.filter((o) => !G0.some((y) => y.id === o.id) && spKeyT(o.sp) === spKeyT(q.sp)); if (n.length) nid = n[n.length - 1].id; } }
  if (!nid) return { ok: false, message: 'Đã đưa con mẫu vào kho nhưng chưa nhận ra nó nên chưa ghi được đột biến. Vào mục Kho kiểm tra lại.' };
  const pk = 'rbpend:' + sid; let P = []; try { P = (await env.KV.get(pk, 'json')) || []; } catch (e) {}
  const g = Math.max(RB_AT, Math.min(100, Math.round(q.g)));
  P.push({ id: nid, sp: q.sp, m: q.m, st: q.gen, g: it.growth, want: g, at: Date.now(), adm: 1, pr: q.prime ? 1 : 0 }); await env.KV.put(pk, JSON.stringify(P.slice(-60)), { expirationTtl: 120 * 86400 });
  await paidAdd(env, sid, { k: 'qlgive', w: why + ': ' + q.sp + ' F' + q.gen + ' ' + g + '% · ' + mgCount(q.m) + ' đột biến vào kho', f: 0 });
  return { ok: true, id: nid, g };
}
// ---- p.*: HỒ SƠ NGƯỜI CHƠI ---- trả [kết quả, mã, câu nhật ký]
async function plyApi(env, cmd, a, who) {
  const bad = (m, code) => [{ ok: false, message: m, code: code || undefined }, 200], own = who.own;
  if (!env.ISLEPILOT_API_KEY) return bad('Trạm chưa nối được máy chủ quản lý.');
  const dbg = (r) => (own && a.dbg ? JSON.stringify(r && r.data).slice(0, 6000) : undefined);
  if (cmd === 'find') {
    const q = qlTxt(a.q, 40); if (q.length < 2) return [{ ok: true, L: [] }, 200];
    const [r, all] = await Promise.all([ipGetC(env, '/players?online=false&search=' + encodeURIComponent(q), 15e3, 60e3), Promise.race([ipGetC(env, '/players?online=false', 60e3, 300e3), qlSleep(2500)])]); if (!qlOk(r) && !qlOk(all)) return bad('Chưa tìm được — ' + ipErr(r));
    const rows = (x) => (qlOk(x) ? qlArr(x.data, ['players', 'data', 'items']).map(qlPRow).filter(Boolean) : []), L = rows(r), nf = (s) => String(s).toLowerCase().normalize('NFD').replace(/[\u0300-\u036f]/g, '').replace(/đ/g, 'd'), k = nf(q);
    for (const x of rows(all)) if (nf(x.n).includes(k) && !L.some((y) => y.s === x.s)) L.push(x); // gõ không dấu vẫn ra tên có dấu
    return [{ ok: true, L: L.sort((x, y) => (y.on - x.on) || y.at - x.at).slice(0, 25), raw: dbg(r) }, 200];
  }
  if (cmd === 'off') {
    const r = await ipGetC(env, '/players?online=false', 60e3, 300e3); if (!qlOk(r)) return bad('Chưa đọc được — ' + ipErr(r));
    const L = qlArr(r.data, ['players', 'data', 'items']).map(qlPRow).filter((x) => x && !x.on).sort((x, y) => y.at - x.at);
    return [{ ok: true, L: L.slice(0, 120), n: L.length, raw: dbg(r) }, 200];
  }
  if (cmd === 'bans') {
    const r = await ipGetC(env, '/bans', a.fresh ? 1 : 20e3, 120e3); if (!qlOk(r)) return bad('Chưa đọc được danh sách cấm — ' + ipErr(r));
    const L = qlArr(r.data, ['bans', 'data', 'items']).map((b) => { const s = String((b && (b.steamId || b.steam_id || (b.player && b.player.steamId))) || ''); if (!QL_SID.test(s) || b.active === false) return null; const u = qlT(b.expiresAt || b.until || b.expires || b.endsAt); if (u && u < Date.now()) return null;
      return { s, n: qlTxt(b.playerName || b.name || (b.player && b.player.name), 40) || s, why: qlTxt(b.reason || b.message, 160), by: qlTxt(b.bannedBy || b.by || b.admin || b.source, 40), at: qlT(b.createdAt || b.at || b.bannedAt), until: u }; }).filter(Boolean).sort((x, y) => y.at - x.at);
    return [{ ok: true, L: L.slice(0, 500), raw: dbg(r) }, 200];
  }
  if (cmd === 'mems') { // người đang có gói thành viên còn hạn (sắp hết hạn xếp trước)
    const t = Math.floor(Date.now() / 1000), M = memCfg(env), G = new Map();
    for (const x of (await memListGet(env)) || []) { if (!x || x.off || !(x.e > t) || !QL_SID.test(String(x.sid))) continue; const g = G.get(x.sid) || { s: x.sid, n: '', k: [] }; g.k.push({ k: x.k, name: (M.pkgs.find((p) => p.k === x.k) || {}).name || qlPkg(x.k), e: x.e }); G.set(x.sid, g); }
    if (G.size) { const r = await ipGetC(env, '/players?online=false', 60e3, 300e3); for (const P of qlOk(r) ? qlArr(r.data, ['players', 'data', 'items']) : []) { const z = qlPRow(P), g = z && G.get(z.s); if (g) g.n = z.n; } }
    const L = [...G.values()]; for (const g of L) { if (!g.n) g.n = g.s; g.k.sort((x, y) => x.e - y.e); } return [{ ok: true, L: L.sort((x, y) => x.k[0].e - y.k[0].e) }, 200];
  }
  if (cmd === 'tags') return [{ ok: true, tags: await qlTags(env) }, 200];
  if (cmd === 'tps') { const L = await ipTpLocs(env); return L ? [{ ok: true, L: L.map((x) => ({ id: x.id, n: x.name })) }, 200] : bad('Chưa đọc được các điểm dịch chuyển.'); }
  if (cmd === 'species') { let L = []; try { const [r] = await spList(env); L = (r && r.species) || []; } catch (e) {} const sh = await ipShopDinos(env); return [{ ok: true, L, tpl: [...new Set((sh.list || []).map((x) => x.sp))], muts: SHOP_MUTS }, 200]; }
  const sid = String(a.sid || '').trim(); if (!QL_SID.test(sid)) return bad('Steam ID không đúng (17 số, bắt đầu 7656119).');
  const C = (body) => ipApi(env, 'POST', '/commands', Object.assign({ steamId: sid }, body));
  const say = (r, okText, log) => (qlOk(r) ? [{ ok: true, message: okText }, 200, log] : bad('Chưa làm được — ' + ipErr(r)));
  if (cmd === 'get') {
    const r = await ipApi(env, 'GET', '/players/' + sid), P = qlRec(r);
    if (r.status === 404 || (r.status === 200 && !P)) return [{ ok: false, code: 'unknown', message: 'Server chưa thấy người chơi này bao giờ.' }, 200];
    if (r.status !== 200) return bad('Chưa đọc được hồ sơ — ' + ipErr(r));
    const M = memCfg(env), t = Math.floor(Date.now() / 1000), dino = qlDino(P), dc0 = qlDisc(P);
    const [bal, mem, auto, dl, pow] = await Promise.all([ipBal(env, sid), memListGet(env), env.KV.get('lice:' + sid).catch(() => 0), dc0 ? Promise.resolve('') : dcLinked(env, sid), dino ? qlPow(env, sid) : Promise.resolve(null)]);
    const pt = Number(ipPick(P, ['totalPlaySec', 'playtimeSeconds', 'playtimeSec', 'playtime', 'playTime', 'totalPlaytime'])), pm = Number(ipPick(P, ['playtimeMinutes', 'playtimeMin', 'minutesPlayed']));
    return [{ ok: true, sid, name: qlTxt(ipPick(P, ['name', 'persona', 'displayName', 'playerName', 'lastName']), 40) || sid, on: qlYes(P.online) || (P.online == null && !!dino), at: qlT(ipPick(P, ['lastSeen', 'lastSeenAt', 'last_seen', 'lastOnline', 'lastOnlineAt', 'updatedAt'])),
      play: isFinite(pm) && pm > 0 ? Math.round(pm) : isFinite(pt) && pt > 0 ? Math.round(pt / 60) : 0, disc: dc0 || (dl ? { id: dl, name: '', app: 1 } : null), bal, ban: qlBan(P), dino, pow,
      mem: (mem || []).filter((x) => x && !x.off && x.sid === sid && x.e > t).map((x) => ({ k: x.k, name: (M.pkgs.find((p) => p.k === x.k) || {}).name || qlPkg(x.k), e: x.e, man: x.man ? 1 : 0 })), auto: Number(auto) > t ? Number(auto) : 0, raw: dbg(r), powSt: own && a.dbg && qlPowMem ? qlPowMem.st : undefined }, 200];
  }
  if (cmd === 'live') { const L = await ipPlayers(env), P = ipFind(L, sid); return [{ ok: true, on: !!P, dino: P ? qlDino(P) : null }, 200]; } // danh sách online chung (≤ 15 giây cũ) → không tốn lượt hỏi
  if (cmd === 'gen') { const r = await relayEnt(env, sid, -1); return r.ok ? [{ ok: true, gen: r.before }, 200] : bad(r.message); }
  if (cmd === 'warns') { const r = await ipApi(env, 'GET', '/players/' + sid + '/warnings'); if (!qlOk(r)) return bad('Chưa đọc được — ' + ipErr(r)); return [{ ok: true, L: qlArr(r.data, ['warnings', 'data', 'items']).map((x) => ({ w: qlTxt(x.message || x.reason || x.text, 200), at: qlT(x.createdAt || x.at), by: qlTxt(x.by || x.admin || x.issuedBy, 40), on: x.active !== false })).slice(0, 60), raw: dbg(r) }, 200]; }
  if (cmd === 'deaths') {
    const r = await ipApi(env, 'GET', '/players/' + sid + '/deaths'); if (!qlOk(r)) return bad('Chưa đọc được các con đã chết — ' + ipErr(r));
    let done = {}; try { done = (await env.KV.get('qlrs:' + sid, 'json')) || {}; } catch (e) {}
    const sn = await rfGet(env, sid);
    const L = qlArr(r.data, ['deaths', 'data', 'items']).map((x, i) => {
      if (!x || typeof x !== 'object') return null; const sp = ipSp(ipPick(x, ['species', 'victimSpecies', 'dino.species', 'class', 'dino'])), g = ipGr(ipPick(x, ['growth', 'victimGrowth', 'dino.growth', 'growthPercent'])); if (!sp) return null;
      const at = qlT(ipPick(x, ['diedAt', 'at', 'createdAt', 'time', 'timestamp', 'date'])), k = x.killer && typeof x.killer === 'object' ? x.killer : null, id = String(x.id || x.deathId || (at + ':' + i));
      const ms = x.mutationSlots || (x.dino && x.dino.mutationSlots), am = ipPick(x, ['activeMutations', 'mutations', 'dino.mutations', 'mutationSlots.active']);
      const m = mgSlots(ms && typeof ms === 'object' ? ms : { active: Array.isArray(am) ? am : [] }); let full = !!ms;
      // bản lưu của Trạm (Gói Cao Cấp, app gửi lúc con còn sống) có đủ 16 ô → dùng nếu đúng con này
      if (!full && sn && sn.muts && spKeyT(sn.species) === spKeyT(sp) && Math.abs(Number(sn.growth) - (g || 0)) < 6 && at && Math.abs(at - Number(sn.at)) < 40 * 60e3) { const el = Array.isArray(sn.muts.elder) ? sn.muts.elder : []; const z = mgSlots({ active: sn.muts.own, parent: sn.muts.parent, elderA: el.slice(0, 4), elderB: el.slice(4, 8) }); if (mgCount(z) >= mgCount(m)) { MG_GRP.forEach((q) => { m[q] = z[q]; }); full = true; } }
      return { id, sp, g: g == null ? null : Math.round(g), sex: qlSex(ipPick(x, ['gender', 'sex', 'dino.gender'])) || (typeof x.isFemale === 'boolean' ? (x.isFemale ? 'f' : 'm') : ''), at, cause: qlTxt(ipPick(x, ['cause', 'reason', 'damageType']), 60), kn: qlTxt(k ? k.name || k.playerName : ipPick(x, ['killerName', 'killer']), 40), ks: k ? ipSp(k.species || '') : ipSp(ipPick(x, ['killerSpecies']) || ''), prime: (() => { const v = ipPick(x, ['isPrimeElder', 'prime', 'dino.isPrimeElder']); return v == null ? (sn && full ? sn.prime !== false : null) : qlYes(v); })(),
        m, full, back: done[id] || qlT(x.restoredAt) || 0 };
    }).filter(Boolean).sort((x, y) => y.at - x.at);
    return [{ ok: true, L: L.slice(0, 30), raw: dbg(r) }, 200];
  }
  if (cmd === 'gar') {
    const r = await ipApi(env, 'GET', '/players/' + sid + '/garage'); if (r.status !== 200 || !r.data) return bad('Chưa đọc được kho — ' + ipErr(r));
    let P = []; try { P = (await env.KV.get('rbpend:' + sid, 'json')) || []; } catch (e) {} const cap = await garCap(env, sid);
    const L = qlArr(r.data, ['garage', 'dinos', 'slots', 'data']).map((x) => { const id = String((x && (x.id || x.garageDinoId)) || ''); if (!id) return null; const q = P.find((y) => y && y.id === id), g = ipGr(x.growth);
      return { id, sp: ipSp(x.species || x.class || ''), n: qlTxt(x.name, 40), g: q && q.want ? q.want : g == null ? null : Math.round(g * 10) / 10, sex: qlSex(x.gender), prime: qlYes(x.isPrimeElder) || !!(q && q.pr), at: qlT(x.parkedAt || x.createdAt), m: q ? mgSlots(q.m) : mgSlots(x.mutationSlots || { active: x.mutations }), gen: q ? q.st : null, wait: q ? 1 : 0 }; }).filter(Boolean).sort((x, y) => y.at - x.at);
    return [{ ok: true, L, cap: cap || 0, raw: dbg(r) }, 200];
  }
  if (cmd === 'warn') { const m = qlTxt(a.msg, 200); if (!m) return bad('Chưa có nội dung.'); return say(await C({ action: 'warn', message: m, name: qlTxt(a.nm, 40) || undefined }), 'Đã cảnh cáo.', 'cảnh cáo: ' + m); }
  if (cmd === 'ban') {
    const h = Math.max(0, Math.min(87600, Number(a.hours) || 0)), m = qlTxt(a.msg, 160) || 'Admin', nm = qlTxt(a.nm, 40), lt = h ? (h >= 24 ? Math.round(h / 24) + ' ngày' : h + ' giờ') : 'vĩnh viễn';
    if (sid === KT_OWNER || (!own && (await qlAdms(env)).some((q) => q.sid === sid && !q.off))) return bad('Không cấm được chủ server hoặc admin khác.');
    const r = await C({ action: 'ban', playerName: nm || undefined, reason: m, hours: h });
    if (!qlOk(r)) { const [z] = await qlApi(env, 'rcon', { op: 'ban', sid, name: nm, msg: m, min: h * 60 }); if (!z || !z.ok) return bad('Chưa cấm được — ' + ipErr(r)); }
    return [{ ok: true, message: 'Đã cấm ' + lt + '.' }, 200, 'cấm ' + lt + ': ' + m];
  }
  if (cmd === 'unban') return say(await C({ action: 'unban' }), 'Đã bỏ cấm.', 'bỏ cấm');
  // ---- từ đây là lệnh sửa con đang chơi (người chơi phải đang trong server) ----
  if (cmd === 'set') {
    const k = String(a.k || ''), p = Math.max(0, Math.min(100, Number(a.p))), NM = { health: 'máu', hunger: 'no bụng', thirst: 'nước', stamina: 'thể lực', carb: 'tinh bột', protein: 'đạm', lipid: 'béo', growth: 'lớn' }; if (!NM[k] || !isFinite(p)) return bad('Chỉ số không đúng.');
    const lg = 'đặt ' + NM[k] + ' ' + Math.round(p) + '%';
    if (k === 'growth') { const g = Math.max(1, Math.round(p)), r = await qlEnt(env, sid, -1, g); if (!r.ok) { const z = await C({ action: 'setstats', growth: g / 100 }); if (!qlOk(z)) return bad('Chưa đổi được % lớn — ' + (r.message || ipErr(z))); } try { await qlSleep(500); await relayFill(env, sid, ['diet', 'hunger', 'thirst']); } catch (e) {} return [{ ok: true, message: 'Đã đặt ' + g + '%.' }, 200, lg]; }
    if (k === 'health' && p < 1) return bad('Máu thấp nhất là 1%. Muốn giết thì dùng nút Hạ sát.');
    const X = await ipMaxes(env, sid); if (!X) return bad('Chưa đọc được con đang chơi — người này phải đang ở trong server.');
    if (k === 'stamina') { if (!X.stamina) return bad('Chưa đọc được thể lực tối đa.'); return say(await C({ action: 'setstamina', stamina: X.stamina * p / 100, maxStamina: X.stamina }), 'Đã đặt ' + NM[k] + ' ' + Math.round(p) + '%.', lg); }
    if (k === 'carb' || k === 'protein' || k === 'lipid') { if (!X.hunger) return bad('Chưa đọc được dinh dưỡng.'); return say(await C({ action: 'setnutrition', [k]: X.hunger * p / 100 }), 'Đã đặt ' + NM[k] + ' ' + Math.round(p) + '%.', lg); }
    if (!X[k]) return bad('Chưa đọc được mức tối đa.'); return say(await C({ action: 'setstats', [k]: Math.max(k === 'health' ? 1 : 0, X[k] * p / 100) }), 'Đã đặt ' + NM[k] + ' ' + Math.round(p) + '%.', lg);
  }
  if (cmd === 'fill') {
    const W = { heal: 'máu', stamina: 'thể lực', hunger: 'no bụng', thirst: 'nước', diet: 'dinh dưỡng' }, ws = (Array.isArray(a.w) ? a.w : []).map(String).filter((x) => W[x]).slice(0, 5); if (!ws.length) return bad('Chưa chọn gì để làm đầy.');
    const lg = 'làm đầy ' + ws.map((x) => W[x]).join(', '), r = await relayFill(env, sid, ws); if (r && r.ok) return [{ ok: true, message: 'Đã làm đầy.' }, 200, lg]; if (r && r.hard) return bad('Người này không có khủng long đang sống trong server.');
    let okN = 0, err = ''; for (const x of ws) { const c = await ipCareCmd(env, sid, x === 'heal' ? { a: 'dino.heal' } : x === 'diet' ? { a: 'dino.fill_diet' } : { a: 'dino.vitals', b: { [x]: 1 } }); if (!c.cmd) { err = c.err || c.maint; continue; } const z = await ipApi(env, 'POST', '/commands', c.cmd); if (qlOk(z)) okN++; else err = ipErr(z); }
    return okN ? [{ ok: true, message: okN < ws.length ? 'Đã làm đầy ' + okN + '/' + ws.length + ' (' + err + ').' : 'Đã làm đầy.' }, 200, lg] : bad('Chưa làm đầy được — ' + String(err || 'thử lại sau').replace(/của bạn/g, 'của người này'));
  }
  if (cmd === 'mut') { const S = qlMut16(a.m); if (!S) return bad('Trong mỗi nhóm 4 ô không được chọn trùng.'); return say(await qlMutPut(env, sid, S), 'Đã lưu ' + mgCount(S) + ' đột biến.', 'đặt ' + mgCount(S) + ' đột biến: ' + MG_GRP.map((k) => S[k].filter(Boolean).join(', ')).filter(Boolean).join(' | ')); }
  if (cmd === 'prime') return say(await C({ action: 'setprime', eligible: !!a.on }), a.on ? 'Đã cấp Prime.' : 'Đã bỏ Prime.', a.on ? 'cấp Prime' : 'bỏ Prime');
  if (cmd === 'freeze') { const r = await C({ action: 'setgrowth', frozen: !!a.on }); qlPowMem = null; return say(r, a.on ? 'Đã khoá tăng trưởng.' : 'Đã cho lớn tiếp.', a.on ? 'khoá tăng trưởng' : 'mở khoá tăng trưởng'); }
  if (cmd === 'pow') { const K = { god: ['godmode', 'bất tử'], stam: ['infiniteStamina', 'thể lực vô hạn'], rb: ['rainbowSkin', 'da cầu vồng'] }[String(a.k)]; if (!K) return bad('Không có công tắc này.'); const r = await C({ action: 'setpowers', [K[0]]: !!a.on }); qlPowMem = null; return say(r, (a.on ? 'Đã bật ' : 'Đã tắt ') + K[1] + '.', (a.on ? 'bật ' : 'tắt ') + K[1]); }
  if (cmd === 'scale') { const v = Math.max(0.1, Math.min(100, Number(a.v))); if (!isFinite(v)) return bad('Kích thước không đúng.'); return say(await C({ action: 'scale', scale: v }), 'Đã đổi kích thước x' + String(v).replace('.', ',') + '.', 'đổi kích thước x' + v); }
  if (cmd === 'swap') { const sp = String(a.sp || ''), g = Math.max(1, Math.min(100, Math.round(Number(a.g) || 100))); if (!/^[A-Za-z]{3,30}$/.test(sp)) return bad('Chưa chọn loài.'); return say(await C({ action: 'swap', species: sp, growth: g / 100 }), 'Đã đổi sang ' + sp + ' ' + g + '%.', 'đổi loài sang ' + sp + ' ' + g + '%'); }
  if (cmd === 'setgen') { const n = Math.max(0, Math.min(10, Math.round(Number(a.n)))); if (!isFinite(n)) return bad('Số đời không đúng.'); const r = await qlEnt(env, sid, n); return r.ok ? [{ ok: true, gen: r.after, message: 'Đã đặt đời F' + n + '.' }, 200, 'đặt đời F' + n] : bad('Chưa đặt được số đời — ' + r.message); }
  if (cmd === 'tp') { const L = (await ipTpLocs(env)) || [], z = L.find((x) => x.id === String(a.id || '')); if (!z) return bad('Không còn điểm này.'); return say(await ipApi(env, 'POST', '/players/' + sid + '/teleport', { locationId: z.id }), 'Đã đưa tới ' + z.name + '.', 'dịch chuyển tới ' + z.name); }
  if (cmd === 'unstuck') { let j = null; try { const r = await relayAdm(env, 'POST', '/adm/unstuck', 'sid=' + sid, 9000); j = r && r.json; } catch (e) {} return j && j.ok ? [{ ok: true, message: 'Đã gỡ kẹt.' }, 200, 'gỡ kẹt'] : bad(String((j && j.message) || 'Chưa gỡ kẹt được — thử lại sau.')); }
  if (cmd === 'bait') return say(await C({ action: 'carcass', species: 'Triceratops', growth: 1, aheadM: 4 }), 'Đã thả 1 xác Triceratops trước mặt.', 'thả mồi cho ăn');
  if (cmd === 'slay') return say(await C({ action: 'slay' }), 'Đã hạ sát.', 'hạ sát khủng long');
  if (cmd === 'garadd' || (cmd === 'restore' && a.to === 'gar')) {
    const sp = String(a.sp || ''), S = qlMut16(a.m || {}); if (!/^[A-Za-z]{3,30}$/.test(sp)) return bad('Chưa chọn loài.'); if (!S) return bad('Trong mỗi nhóm 4 ô không được chọn trùng.');
    const w = throttle('qlgive:' + sid, 6e3); if (w) return bad('Vừa đưa 1 con vào kho — chờ ' + w + ' giây.');
    const q = { sp, g: Math.max(1, Math.min(100, Number(a.g) || 88)), gen: Math.max(0, Math.min(10, Math.round(Number(a.gen) || 0))), prime: !!a.prime, m: S }, r = await qlGive(env, sid, q, cmd === 'restore' ? 'khôi phục con đã chết' : 'admin tặng khủng long');
    if (!r.ok) { last.delete('qlgive:' + sid); return bad(r.message); }
    if (cmd === 'restore') await qlBack(env, sid, a.did);
    return [{ ok: true, id: r.id, g: r.g, message: 'Đã đưa ' + sp + ' ' + r.g + '% vào kho. Người chơi lấy ra là có đủ ' + mgCount(S) + ' đột biến.' }, 200, (cmd === 'restore' ? 'khôi phục vào kho: ' : 'tặng vào kho: ') + sp + ' F' + q.gen + ' ' + r.g + '%, ' + mgCount(S) + ' đột biến'];
  }
  if (cmd === 'gardel') {
    const id = String(a.id || ''), [r] = await ipDel(env, sid, id); if (!r || !r.ok) return bad(String((r && r.message) || 'Chưa xoá được.').replace(/Kho của bạn/g, 'kho của người này'));
    try { const pk = 'rbpend:' + sid, P = (await env.KV.get(pk, 'json')) || []; if (P.some((x) => x && x.id === id)) await env.KV.put(pk, JSON.stringify(P.filter((x) => x && x.id !== id)), { expirationTtl: 120 * 86400 }); } catch (e) {}
    return [{ ok: true, message: r.message }, 200, 'xoá khỏi kho: ' + qlTxt(a.sp, 40)];
  }
  if (cmd === 'restore') { // trả con đã chết vào CON ĐANG CHƠI: đúng loài, % lớn, số đời, 16 đột biến, Prime rồi làm đầy chỉ số
    const sp = String(a.sp || ''), g = Math.max(1, Math.min(100, Math.round(Number(a.g) || 88))), gen = Math.max(0, Math.min(10, Math.round(Number(a.gen) || 0))), S = qlMut16(a.m || {});
    if (!/^[A-Za-z]{3,30}$/.test(sp)) return bad('Chưa chọn loài.'); if (!S) return bad('Trong mỗi nhóm 4 ô không được chọn trùng.');
    const w = throttle('qlrs:' + sid, 8e3); if (w) return bad('Vừa khôi phục xong — chờ ' + w + ' giây.');
    const live = await rbLive(env, sid); if (!live) { last.delete('qlrs:' + sid); return bad('Người này phải đang ở trong server với 1 con còn sống. Không thì bấm "Cất vào kho".', 'no_dino'); }
    const miss = []; let changed = false;
    if (spKeyT(live.sp) !== spKeyT(sp)) { const r = await C({ action: 'swap', species: sp, growth: g / 100 }); if (!qlOk(r)) { last.delete('qlrs:' + sid); return bad('Chưa đổi được sang ' + sp + ' — ' + ipErr(r) + '. Con đang chơi còn nguyên.'); } changed = true; await qlSleep(2600); }
    const e = await qlEnt(env, sid, gen, g); if (!e.ok) { const z = await C({ action: 'setstats', growth: g / 100 }); miss.push(qlOk(z) ? 'số đời' : '% lớn và số đời'); }
    const m = await qlMutPut(env, sid, S); if (!qlOk(m)) { await qlSleep(1500); const m2 = await qlMutPut(env, sid, S); if (!qlOk(m2)) miss.push('đột biến (' + ipErr(m2) + ')'); }
    if (a.prime) { const r = await C({ action: 'setprime', eligible: true }); if (!qlOk(r)) miss.push('Prime'); }
    try { await qlSleep(600); await relayFill(env, sid, ['heal', 'stamina', 'diet', 'hunger', 'thirst']); } catch (x) {}
    if (miss.length < 3) { await qlBack(env, sid, a.did); try { await rfPut(env, sid, null, true); } catch (x) {} }
    await paidAdd(env, sid, { k: 'qlback', w: 'admin khôi phục: ' + sp + ' F' + gen + ' ' + g + '% · ' + mgCount(S) + ' đột biến' + (a.prime ? ' + Prime' : '') + (miss.length ? ' · THIẾU: ' + miss.join(', ') : ''), f: 0 });
    const lg = 'khôi phục ' + sp + ' F' + gen + ' ' + g + '%, ' + mgCount(S) + ' đột biến' + (a.prime ? ', Prime' : '') + (miss.length ? ' (thiếu ' + miss.join(', ') + ')' : '');
    return [{ ok: true, part: miss.length ? 1 : 0, swap: changed, message: miss.length ? 'Đã trả ' + sp + ' nhưng chưa được: ' + miss.join(', ') + '. Bấm lại phần đó ở mục Khủng long / Đột biến.' : 'Đã trả ' + sp + ' F' + gen + ' ' + g + '%' + (mgCount(S) ? ' với ' + mgCount(S) + ' đột biến' : '') + '.' }, 200, lg];
  }
  return [{ ok: false, message: 'Không có lệnh này.' }, 400];
}
async function qlBack(env, sid, did) { if (!did) return; try { const k = 'qlrs:' + sid, o = (await env.KV.get(k, 'json')) || {}; o[String(did).slice(0, 80)] = Date.now(); const ks = Object.keys(o); if (ks.length > 60) ks.sort((x, y) => o[x] - o[y]).slice(0, ks.length - 60).forEach((x) => delete o[x]); await env.KV.put(k, JSON.stringify(o), { expirationTtl: 60 * 86400 }); } catch (e) {} }
// ---- g.*: QUÀ VÀ CỬA HÀNG ----
async function qlGift(env, cmd, a) {
  if (!env.KV) return [{ ok: false, message: 'Trạm chưa có KV.' }, 503];
  if (cmd === 'codes') return rcAdmin(env, 'rcode_list', a);
  if (cmd === 'codeadd') { const x = await rcAdmin(env, 'rcode_add', a); return [x[0], x[1] >= 500 ? x[1] : 200, x[0].ok ? 'tạo code ' + x[0].code + (a.t === 'dino' ? ' (khủng long ' + a.nm + ' đột biến)' : ' (' + a.pts + ' Ultra)') : '']; }
  if (cmd === 'codedel') { const x = await rcAdmin(env, 'rcode_del', a); return [x[0], 200, x[0].ok ? 'xoá code ' + qlTxt(a.code, 24) : '']; }
  if (cmd === 'day' || cmd === 'dayset') {
    let lg = '';
    if (cmd === 'dayset') {
      const C = await giftCfg(env), n = (v, d) => { v = Math.floor(Number(v)); return v >= 0 && v <= 100 ? v : d; };
      const o = { wd: n(a.wd, C.wd), we: n(a.we, C.we), vip: n(a.vip, C.vip), on: a.on == null ? C.on : !!a.on, off: Array.isArray(a.off) ? [...new Set(a.off.map(giftK))].filter(Boolean).slice(0, 60) : C.off };
      await env.KV.put('giftcfg', JSON.stringify(o)); lg = 'sửa khủng long miễn phí mỗi ngày: ' + (o.on ? 'ngày thường ' + o.wd + ', cuối tuần ' + o.we + ', Gói Cao Cấp ' + o.vip + (o.off.length ? ', tắt ' + o.off.length + ' loài' : '') : 'TẮT');
    }
    const C = await giftCfg(env), sh = await ipShopDinos(env), day = gDay(), got = []; let cur, n = 0;
    for (let i = 0; i < 4; i++) { const l = await env.KV.list({ prefix: 'gift:' + day + ':', cursor: cur }); for (const k of l.keys) { if (got.length >= 300) break; let v = null; try { v = await env.KV.get(k.name, 'json'); } catch (e) {} const c = v && typeof v === 'object' ? Number(v.n) || 0 : Number(v) || 0; if (c) { n += c; got.push({ s: k.name.slice(16), n: c }); } } if (l.list_complete) break; cur = l.cursor; }
    let log = []; try { log = ((await env.KV.get('giftlog', 'json')) || []).filter((x) => x && x.step === 'buy').slice(-40).reverse().map((x) => ({ at: x.at, s: x.s, sp: x.sp, ok: x.st < 300 && !/"ok":false|"error"/.test(String(x.d || '')) })); } catch (e) {}
    return [{ ok: true, cfg: C, we: giftWeekend(), sp: giftPick(sh.list, true).map((x) => ({ sp: x.sp, g: x.growth, price: x.price, on: !C.off.includes(giftK(x.sp)) })), today: { n, p: got.length, L: got.sort((x, y) => y.n - x.n).slice(0, 60) }, log }, 200, lg];
  }
  if (cmd === 'dayback') { // trả lại lượt nhận hôm nay (cả server hoặc 1 người)
    const pre = 'gift:' + gDay() + ':', s = String(a.sid || ''); if (QL_SID.test(s)) { await env.KV.delete(pre + s); return [{ ok: true, n: 1, message: 'Đã trả lại lượt nhận hôm nay.' }, 200, 'trả lại lượt nhận khủng long miễn phí hôm nay']; }
    let n = 0, cur; do { const l = await env.KV.list({ prefix: pre, cursor: cur }); for (const k of l.keys) { await env.KV.delete(k.name); n++; } cur = l.list_complete ? null : l.cursor; } while (cur);
    return [{ ok: true, n, message: 'Đã trả lại lượt hôm nay cho ' + n + ' người.' }, 200, 'trả lại lượt nhận khủng long miễn phí hôm nay cho ' + n + ' người'];
  }
  if (cmd === 'chest') return qlChest(env, a);
  if (cmd === 'shop') { const sh = await ipShopDinos(env); return [{ ok: true, items: await vsdGet(env), sp: [...new Set((sh.list || []).map((x) => x.sp))].sort(), base: (sh.list || []).map((x) => ({ sp: x.sp, n: x.name, g: x.growth, price: x.price })) }, 200]; }
  if (cmd === 'shopset') {
    if (!Array.isArray(a.items)) return [{ ok: false, message: 'Thiếu danh sách.' }, 400];
    const seen = new Set(), clean = []; for (const it of a.items.slice(0, 80)) { const c = vsdClean(it); if (c && !seen.has(c.id)) { seen.add(c.id); clean.push(c); } }
    await env.KV.put('vsd', JSON.stringify(clean)); return [{ ok: true, items: clean }, 200, qlTxt(a.say, 120) || 'sửa cửa hàng khủng long'];
  }
  return [{ ok: false, message: 'Không có lệnh này.' }, 400];
}
async function qlChest(env, a) { // rương lớn của nhiệm vụ chờ duyệt (như questrv của app chủ)
  const op = String(a.op || 'list'), R = (await env.KV.get('qst_review', 'json')) || [];
  if (op === 'list') { const rows = []; for (const c of R.slice(-50)) { const g = await qgGet(env, c); if (g && g.review) rows.push({ code: c, sid: g.sid, name: g.name, pts: g.pts, src: g.src, at: g.at }); } return [{ ok: true, rows: rows.reverse() }, 200]; }
  const code = String(a.code || ''), g = await qgGet(env, code); if (!g || !g.review) return [{ ok: false, message: 'Rương này đã được xử lý rồi.' }, 200];
  delete g.review; if (op === 'no') g.hold = 'tuchoi';
  await env.KV.put('qg:' + code, JSON.stringify(g), { expirationTtl: 60 * 86400 }); await env.KV.put('qst_review', JSON.stringify(R.filter((x) => x !== code)));
  if (op === 'ok') await ultraDue(env, code, true);
  await payLog(env, { k: op === 'ok' ? 'quest_review_ok' : 'quest_review_no', code, sid: g.sid, pts: g.pts, src: g.src });
  return [{ ok: true, message: op === 'ok' ? 'Đã duyệt.' : 'Đã từ chối.' }, 200, (op === 'ok' ? 'duyệt' : 'từ chối') + ' rương ' + Number(g.pts || 0).toLocaleString('vi-VN') + ' Ultra của ' + qlTxt(g.name || g.sid, 40)];
}
// ---- a.*: ADMIN + NHẬT KÝ (chỉ chủ server) ----
async function qlAdmApi(env, cmd, a) {
  const view = async () => { const D = await ktDevs(env); return (await qlAdms(env, true)).filter((x) => !x.off).map((x) => { const d = D.filter((y) => y.sid === x.sid); return { sid: x.sid, name: x.name, p: x.p || {}, at: x.at || 0, dev: d.length, seen: Math.max(0, ...d.map((y) => y.seen || y.at || 0)) }; }); };
  if (cmd === 'list') return [{ ok: true, L: await view() }, 200];
  if (cmd === 'log') {
    const db = await qlLogDb(env); if (!db) return [{ ok: true, L: [] }, 200];
    const w = [], v = []; if (Number(a.before) > 0) { w.push('id < ?'); v.push(Number(a.before)); } if (QL_SID.test(String(a.by || ''))) { w.push('bs = ?'); v.push(String(a.by)); } if (QL_SID.test(String(a.sid || ''))) { w.push('sid = ?'); v.push(String(a.sid)); }
    const r = await db.prepare('SELECT id, at, bs, bn, sid, pn, w FROM ql_log' + (w.length ? ' WHERE ' + w.join(' AND ') : '') + ' ORDER BY id DESC LIMIT 100').bind(...v).all();
    return [{ ok: true, L: r.results || [] }, 200];
  }
  const sid = String(a.sid || '').trim(); if (!QL_SID.test(sid)) return [{ ok: false, message: 'Steam ID không đúng (17 số, bắt đầu 7656119).' }, 200];
  if (sid === KT_OWNER) return [{ ok: false, message: 'Đây là Steam ID của chủ server.' }, 200];
  if (cmd === 'add') {
    let nm = qlTxt(a.name, 32); if (!nm) { try { const P = qlRec(await ipApi(env, 'GET', '/players/' + sid)); nm = qlTxt(P && ipPick(P, ['name', 'persona', 'displayName', 'playerName']), 32); } catch (e) {} }
    const x = await qlAdmAdd(env, sid, nm); return [{ ok: true, L: await view(), message: 'Đã thêm admin ' + x.name + '.' }, 200, 'thêm admin ' + x.name];
  }
  const L = (await qlAdms(env, true)).slice(), x = L.find((q) => q.sid === sid); if (!x) return [{ ok: false, message: 'Không có admin này.' }, 200];
  if (cmd === 'set') { const k = String(a.k || ''); if (k === 'name') { x.name = qlTxt(a.v, 32) || x.name; } else { if (!QL_PERM.includes(k)) return [{ ok: false, message: 'Không có quyền này.' }, 400]; x.p = Object.assign({}, x.p); if (a.on) x.p[k] = 1; else delete x.p[k]; } await qlAdmPut(env, L); return [{ ok: true, L: await view() }, 200, k === 'name' ? 'đổi tên admin thành ' + x.name : (a.on ? 'mở' : 'tắt') + ' quyền ' + QL_PN[k] + ' của admin ' + x.name]; }
  if (cmd === 'del') { await qlAdmPut(env, L.filter((q) => q.sid !== sid)); const D = await ktDevs(env); await env.KV.put('ktdev', JSON.stringify(D.filter((d) => d.sid !== sid))); ktKeyMem.clear(); ktDevMem = null; return [{ ok: true, L: await view(), message: 'Đã xoá admin ' + x.name + '.' }, 200, 'xoá admin ' + x.name]; }
  return [{ ok: false, message: 'Không có lệnh này.' }, 400];
}
async function ktApi(env, b) {
  if (!env.KV) return [{ ok: false, message: 'Trạm chưa có KV.' }, 503];
  const bad = await ktVerify(env, b);
  if (bad === 'not_paired') return [{ ok: false, code: 'not_paired', message: 'Điện thoại này chưa được ghép (hoặc đã bị xoá).' }, 403];
  if (bad) return [{ ok: false, code: 'bad_sig', message: bad }, 403];
  const cmd = String(b.cmd || ''), a = b.a || {};
  const who = await qlWho(env, b._dev); // 23/12: chủ server hay admin nào
  if (!who) return [{ ok: false, code: 'not_paired', message: 'Tài khoản này không còn là admin.' }, 403];
  if (cmd === 'ping') return [{ ok: true, now: Date.now(), me: who }, 200];
  const need = qlNeed(cmd, a);
  if (!who.own && need && !who.p[need]) return [{ ok: false, code: 'no_perm', message: 'Bạn chưa được chủ server mở quyền này.' }, 200];
  if (/^[qkpga]\./.test(cmd)) {
    const g = cmd[0], c = cmd.slice(2);
    const x = g === 'q' ? await qlApi(env, c, a, who) : g === 'k' ? await ktOwnerCmd(env, c, a, who) : g === 'p' ? await plyApi(env, c, a, who) : g === 'g' ? await qlGift(env, c, a) : await qlAdmApi(env, c, a);
    if (x[0] && x[0].ok) { const w = x[2] !== undefined ? x[2] : qlSay(cmd, a); if (w) await qlLog(env, who, w, g === 'a' ? '' : a.sid, g === 'a' ? '' : a.nm || a.name || x[0].name); }
    return [x[0], x[1]];
  }
  if (cmd !== 'data') return [{ ok: false, message: 'Không có lệnh này.' }, 400];
  const [h] = await payHistView(env), exp = (await env.KV.get('payexp', 'json')) || [];
  let ord = []; try { const [o] = await payOrdList(env, { days: 30, force: !!a.force }); ord = o.rows || []; } catch (e) {}
  const M = memCfg(env), pn = {}; MEM_DEF.forEach((p) => { pn[p.k] = p.name; }); M.pkgs.forEach((p) => { pn[p.k] = p.name; });
  const now = Math.floor(Date.now() / 1000), mem = (await memListGet(env)).filter((m) => !m.off).map((m) => ({ sid: m.sid, k: m.k, pkg: pn[m.k] || m.k, e: m.e, live: m.e > now }));
  return [{ ok: true, now: Date.now(), rows: h.rows || [], exp, ord, mem, pkgs: M.pkgs.map((p) => ({ k: p.k, name: p.name, vnd: p.vnd, days: p.days })) }, 200];
}
// 6/12: khoản ĐÃ CHI do chủ tự ghi — 14/12: dùng chung cho app chủ cũ và APP QUẢN LÝ (/ql)
async function payExpCmd(env, a) {
  if (!env.KV) return [{ ok: false, message: 'Trạm chưa có KV.' }, 503];
  const L = (await env.KV.get('payexp', 'json')) || [], op = String(a.op || 'list');
  if (op === 'add') {
    const amt = Math.round(Number(a.amt) || 0), at = Number(a.at) || Date.now(), note = String(a.note || '').replace(/[\x00-\x1f<>]/g, '').slice(0, 120).trim(), cat = String(a.cat || '').replace(/[\x00-\x1f<>]/g, '').slice(0, 40).trim();
    if (!(amt > 0 && amt <= 1e10)) return [{ ok: false, message: 'Số tiền không hợp lệ.' }, 400];
    if (!(at > Date.UTC(2020, 0, 1) && at < Date.now() + 366 * 86400e3)) return [{ ok: false, message: 'Ngày không hợp lệ.' }, 400];
    if (!note) return [{ ok: false, message: 'Nhập nội dung khoản chi.' }, 400];
    const rn = new Uint32Array(1); crypto.getRandomValues(rn);
    L.unshift({ id: 'x' + Date.now().toString(36) + rn[0].toString(36), at, amt, note, cat, by: Date.now() }); L.sort((x, y) => y.at - x.at);
    await env.KV.put('payexp', JSON.stringify(L.slice(0, 3000)));
  } else if (op === 'del') {
    const i = L.findIndex((x) => x.id === String(a.id || '')); if (i < 0) return [{ ok: false, message: 'Không tìm thấy khoản chi.' }, 404];
    L.splice(i, 1); await env.KV.put('payexp', JSON.stringify(L));
  }
  return [{ ok: true, rows: L }, 200];
}
// 14/12: KẾ TOÁN đầy đủ trong APP QUẢN LÝ (máy tính + điện thoại) — trước nằm trong tab KẾ TOÁN của Overlay (ký khoá chủ).
// Máy gọi đã được ghép (đăng nhập Steam chủ server hoặc được duyệt mã ghép) và đã kiểm chữ ký thiết bị ở ktVerify.
async function ktOwnerCmd(env, cmd, a, who) {
  a = a && typeof a === 'object' ? a : {};
  if (cmd === 'hist') return payHistView(env);
  if (cmd === 'ord') return payOrdList(env, a);
  if (cmd === 'exp') return payExpCmd(env, a);
  if (cmd === 'alt') return payAltCmd(env, a);
  if (cmd === 'cf') return cfUse(env, a);
  if (cmd === 'ds') return dsPost(env, a);
  if (cmd === 'dev') return ktPairCmd(env, a);
  if (cmd === 'ult') return ktUltCmd(env, a, who);
  if (cmd === 'mem') return ktMemCmd(env, a); // 14/12: cộng gói thành viên tay
  if (cmd === 'plog') { // 20/12 (chủ server): nhật ký Trạm của 1 người chơi (trùng sinh, dịch vụ…) — chỉ đọc
    const sid = String(a.sid || '').trim(); if (!/^7656119\d{10}$/.test(sid)) return [{ ok: false, message: 'ID Steam không đúng.' }, 400];
    const L = (await env.KV.get('log', 'json')) || [];
    return [{ ok: true, sid, total: L.length, oldest: L.length ? L[L.length - 1].t : 0, rows: L.filter((x) => x && x.s === sid).slice(0, 80) }, 200];
  }
  if (cmd === 'auto') return ktAutoCmd(env, a); // 20/12: cộng tay gói Tự Động Nuôi
  return [{ ok: false, message: 'Không có lệnh này.' }, 400];
}
// 20/12 14:54 (chủ server: "thêm cộng tay tự động nuôi trong app kế toán"): CỘNG TAY GÓI TỰ ĐỘNG NUÔI từ app Quản lý.
// op 'get' → hạn hiện tại · op 'add' + days (1–365) → cấp mã mới nối tiếp hạn cũ (còn hạn thì cộng từ hạn cũ, hết hạn thì cộng từ bây giờ).
// App của người chơi tự lấy mã mới khi mở lại (chậm nhất ~5 phút) — như mã mua.
async function ktAutoCmd(env, a) {
  if (!env.KV) return [{ ok: false, message: 'Trạm chưa có KV.' }, 503];
  const sid = String(a.sid || '').trim(); if (!/^7656119\d{10}$/.test(sid)) return [{ ok: false, message: 'Steam ID không đúng (17 số, bắt đầu 7656119).' }, 200];
  const now = Math.floor(Date.now() / 1000), old = Number(await env.KV.get('lice:' + sid)) || 0;
  if (a.op === 'get') return [{ ok: true, sid, e: old || null, live: old > now }, 200];
  const days = Math.floor(Number(a.days)); if (!(days >= 1 && days <= 365)) return [{ ok: false, message: 'Số ngày phải từ 1 đến 365.' }, 200];
  const e = Math.max(now, old) + days * 86400;
  let lic; try { lic = await shopIssue(env, sid, String(a.name || '').slice(0, 32), e); } catch (x) { return [{ ok: false, message: String(x && x.message || x).slice(0, 120) }, 200]; }
  await env.KV.put('lice:' + sid, String(e)); await env.KV.put('licc:' + sid, lic);
  try { payMineMem.delete(sid); } catch (x) {}
  await payLog(env, { k: 'auto_manual', sid, days, e, old: old || undefined });
  return [{ ok: true, sid, days, e, old: old || null }, 200];
}
// 14/12 (chủ server: "cộng gói 999 cho ID … đến 30 hết hạn"): CỘNG GÓI THÀNH VIÊN TAY từ app Quản lý — ghi vào danh sách gói của Trạm
// (app nhận quyền lợi: Gói Cao Cấp…) + gán vai trò Discord bằng bot của Trạm (bot của IslePilot không đủ quyền gán vai trò gói).
// Hết hạn = cuối ngày (giờ VN) chủ chọn; vòng quét gói tự gỡ vai trò khi hết hạn như gói mua.
async function ktMemCmd(env, a) {
  if (!env.KV) return [{ ok: false, message: 'Trạm chưa có KV.' }, 503];
  const M = memCfg(env), sid = String(a.sid || '').trim(), P = M.pkgs.find((p) => p.k === String(a.k || ''));
  if (a.op === 'list') { // gói còn hạn (của 1 người, hoặc tất cả)
    const L = await memListGet(env), now = Math.floor(Date.now() / 1000);
    return [{ ok: true, list: L.filter((x) => !x.off && x.e > now && (!sid || x.sid === sid)).map((x) => ({ sid: x.sid, k: x.k, name: (M.pkgs.find((p) => p.k === x.k) || {}).name || qlPkg(x.k), e: x.e, man: x.man ? 1 : 0 })).sort((x, y) => y.e - x.e) }, 200];
  }
  if (!/^7656119\d{10}$/.test(sid)) return [{ ok: false, message: 'Steam ID không đúng (17 số, bắt đầu 7656119).' }, 200];
  if (!P) return [{ ok: false, message: 'Chưa chọn gói.' }, 200];
  const day = String(a.until || ''), e = /^\d{4}-\d{2}-\d{2}$/.test(day) ? Math.floor(Date.parse(day + 'T23:59:59+07:00') / 1000) : NaN, now = Math.floor(Date.now() / 1000);
  if (!(e > now)) return [{ ok: false, message: 'Ngày hết hạn phải sau hôm nay.' }, 200];
  let uid = String(a.uid || '').trim();
  if (!/^\d{16,21}$/.test(uid)) { const ln = await dcLinked(env, sid); if (ln) uid = ln; } // 22/12: người chơi liên kết qua Trạm (web / app) — trước chỉ hỏi máy chủ nên báo nhầm "chưa liên kết"
  if (!/^\d{16,21}$/.test(uid) && env.ISLEPILOT_API_KEY) { // lấy Discord đã liên kết trên máy chủ
    try { const r = await ipApi(env, 'GET', '/players/' + sid), d = r.data && (r.data.player || r.data.data || r.data); const x = d && (d.discordId || d.discord_id || (d.discord && (d.discord.id || d.discord.userId)) || d.discordUserId); if (x) uid = String(x); } catch (x) {}
  }
  if (!/^\d{16,21}$/.test(uid)) return [{ ok: false, message: 'Người chơi chưa liên kết Discord — nhập Discord ID của họ.' }, 200];
  const L = await memListGet(env); let m = L.find((x) => x.sid === sid && x.k === P.k && !x.off);
  if (m) { m.e = e; m.uid = uid; m.rid = P.role; } else { m = { sid, uid, k: P.k, rid: P.role, e, man: 1 }; L.push(m); }
  await env.KV.put('memlist', JSON.stringify(L)); dgVip.at = 0;
  const r = P.role ? await memRole(env, uid, P.role, true) : { ok: false, st: 0 };
  // 22/12: gói có slot kho mà tài khoản chưa liên kết Discord bên Kho → máy chủ kho chưa tính slot (vẫn 3) → báo chủ server
  let garNo = ''; if (GAR_ROLE_CAP[P.k] && env.ISLEPILOT_API_KEY) { const gd = await ipDiscordOf(env, sid, true); if (gd === '') garNo = 'Người này CHƯA liên kết Discord ở Kho nên slot vẫn là 3 — bảo họ mở Kho trong app, bấm LIÊN KẾT DISCORD 1 lần.'; else if (gd && gd !== uid) garNo = 'Discord liên kết ở Kho KHÁC Discord nhận gói nên chưa cộng slot.'; }
  await payLog(env, { k: 'mem_manual', sid, pk: P.k, e, uid, err: r.ok ? undefined : 'Discord ' + r.st });
  return [{ ok: true, sid, k: P.k, name: P.name, e, uid, role: !!r.ok, garErr: garNo, roleErr: (r.ok ? '' : 'Chưa gán được vai trò Discord (mã ' + r.st + ') — quyền lợi trong app vẫn có.') + (garNo ? (r.ok ? '' : ' · ') + garNo : '') }, 200];
}
// 14/12 (chủ server): CỘNG / TRỪ ULTRA cho người chơi từ app Quản lý — ví IslePilot (tiền chính "Ultra"), khoá chống trùng theo mã lệnh của app.
async function ktUltCmd(env, a, who) {
  const op = String(a.op || '');
  const logGet = async () => { try { return JSON.parse((env.KV && await env.KV.get('ult_log')) || '[]'); } catch (e) { return []; } };
  if (op === 'log') return [{ ok: true, log: (await logGet()).slice(0, 200) }, 200];
  const sid = String(a.sid || '').trim(); if (!/^7656119\d{10}$/.test(sid)) return [{ ok: false, message: 'Steam ID không đúng (17 số, bắt đầu 7656119).' }, 200];
  if (!env.ISLEPILOT_API_KEY) return [{ ok: false, message: 'Trạm chưa có khoá IslePilot.' }, 503];
  if (op === 'look') {
    const [p, bal] = await Promise.all([ipApi(env, 'GET', '/players/' + sid), ipBal(env, sid)]);
    const d = p.status === 200 && p.data ? (p.data.player || p.data.data || p.data) : null;
    if (!d && bal == null) return [{ ok: false, sid, message: p.status === 404 ? 'Máy chủ chưa thấy người chơi này bao giờ.' : 'Chưa tra được — ' + ipErr(p) }, 200];
    return [{ ok: true, sid, name: String((d && (d.name || d.persona || d.displayName)) || '').slice(0, 40), online: !!(d && d.online), bal }, 200];
  }
  if (op === 'give') {
    const amt = Math.trunc(Number(a.amt)); if (!amt || Math.abs(amt) > 10000000) return [{ ok: false, message: 'Số Ultra không hợp lệ (1 – 10.000.000).' }, 200];
    const oid = String(a.oid || '').replace(/[^A-Za-z0-9_-]/g, '').slice(0, 40); if (oid.length < 8) return [{ ok: false, message: 'Thiếu mã lệnh — tải lại app.' }, 400];
    const note = String(a.note || '').replace(/[\r\n]+/g, ' ').trim().slice(0, 80), name = String(a.name || '').replace(/[\r\n]+/g, ' ').slice(0, 40);
    if (amt < 0) { const b0 = await ipBal(env, sid); if (b0 != null && b0 + amt < 0) return [{ ok: false, message: 'Ví chỉ còn ' + b0.toLocaleString('vi-VN') + ' Ultra — không trừ được ' + (-amt).toLocaleString('vi-VN') + '.' }, 200]; }
    const r = await ipApi(env, 'POST', '/players/' + sid + '/currency', { amount: amt, reason: (who && !who.own ? 'Admin ' : 'Chủ server ') + (amt > 0 ? 'cộng' : 'trừ') + (note ? ' · ' + note : '') }, 'vnql-ult-' + oid);
    const ok = r.status >= 200 && r.status < 300 && !(r.data && (r.data.ok === false || r.data.error));
    if (!ok) return [{ ok: false, message: 'Chưa ' + (amt > 0 ? 'cộng' : 'trừ') + ' được — ' + ipErr(r) }, 200];
    const bal = await ipBal(env, sid);
    try { if (env.KV) { const L = await logGet(); if (!L.some((x) => x.oid === oid)) { L.unshift(Object.assign({ at: Date.now(), sid, name, amt, note, bal, oid }, who && !who.own ? { by: who.name } : {})); await env.KV.put('ult_log', JSON.stringify(L.slice(0, 300))); } } } catch (e) {}
    return [{ ok: true, sid, amt, bal, message: 'Đã ' + (amt > 0 ? 'cộng ' : 'trừ ') + Math.abs(amt).toLocaleString('vi-VN') + ' Ultra' + (name ? (amt > 0 ? ' cho ' : ' của ') + name : '') + '.' }, 200];
  }
  return [{ ok: false, message: 'Không có lệnh này.' }, 400];
}
// 8/12: đăng nhập bằng Steam (OpenID 2.0 chính thức của Steam) — chỉ đúng Steam ID chủ server; giữ 30 ngày
const KT_OWNER = '76561198878363504', KT_STEAM = 'https://steamcommunity.com/openid/login', KT_DAYS = 30;
async function ktSteamStart(env, b, ip, origin) {
  if (!env.KV) return [{ ok: false, message: 'Trạm chưa có KV.' }, 503];
  if (!ktB64(b.x) || !ktB64(b.y)) return [{ ok: false, message: 'Khoá điện thoại không hợp lệ.' }, 400];
  const w = throttle('ktst:' + String(ip || 'x').slice(0, 64), 5e3); if (w) return [{ ok: false, code: 'rate', message: 'Chờ ' + w + ' giây rồi thử lại.' }, 429];
  try { await crypto.subtle.importKey('jwk', { kty: 'EC', crv: 'P-256', x: b.x, y: b.y, ext: true }, { name: 'ECDSA', namedCurve: 'P-256' }, false, ['verify']); } catch (e) { return [{ ok: false, message: 'Khoá điện thoại không hợp lệ.' }, 400]; }
  const r = new Uint8Array(18); crypto.getRandomValues(r); let st = ''; for (const c of r) st += c.toString(16).padStart(2, '0');
  await env.KV.put('kts:' + st, JSON.stringify({ x: b.x, y: b.y, ua: String(b.ua || '').replace(/[\x00-\x1f<>]/g, '').slice(0, 40), at: Date.now() }), { expirationTtl: 900 });
  const ret = origin + '/kt/steam?st=' + st + (b.b === 'ql' ? '&b=ql' : ''); // 13/12: đăng nhập từ app quản lý → quay về /ql
  const q = new URLSearchParams({ 'openid.ns': 'http://specs.openid.net/auth/2.0', 'openid.mode': 'checkid_setup', 'openid.return_to': ret, 'openid.realm': origin + '/', 'openid.identity': 'http://specs.openid.net/auth/2.0/identifier_select', 'openid.claimed_id': 'http://specs.openid.net/auth/2.0/identifier_select' });
  return [{ ok: true, url: KT_STEAM + '?' + q.toString() }, 200];
}
async function ktSteamBack(env, url) {
  const P = url.searchParams, st = String(P.get('st') || ''), ql = P.get('b') === 'ql';
  const back = (m) => Response.redirect(url.origin + (ql ? '/ql/?' : '/kt/?') + (m ? 'err=' + encodeURIComponent(m) : 'ok=1'), 302);
  if (!env.KV || !/^[0-9a-f]{36}$/.test(st)) return back('Phiên đăng nhập không hợp lệ — thử lại.');
  if (P.get('openid.mode') !== 'id_res') return back('Đã huỷ đăng nhập Steam.');
  const pend = await env.KV.get('kts:' + st, 'json'); if (!pend) return back('Phiên đăng nhập đã hết hạn (15 phút) — thử lại.');
  try { await env.KV.delete('kts:' + st); } catch (e) {}
  if (P.get('openid.op_endpoint') !== KT_STEAM || P.get('openid.return_to') !== url.origin + '/kt/steam?st=' + st + (ql ? '&b=ql' : '')) return back('Phản hồi đăng nhập không khớp — thử lại.');
  const m = String(P.get('openid.claimed_id') || '').match(/^https:\/\/steamcommunity\.com\/openid\/id\/(7656119\d{10})$/);
  if (!m || P.get('openid.identity') !== P.get('openid.claimed_id')) return back('Steam không trả về tài khoản hợp lệ.');
  // hỏi lại Steam xem phản hồi này có đúng do Steam ký không
  const chk = new URLSearchParams(); for (const [k, v] of P) if (k.startsWith('openid.')) chk.set(k, v); chk.set('openid.mode', 'check_authentication');
  let txt = '', vst = 0; try { const r = await steamFetch(env, KT_STEAM, { method: 'POST', headers: { 'content-type': 'application/x-www-form-urlencoded' }, body: chk.toString() }); vst = r.status; txt = await r.text(); } catch (e) { return back('Không kết nối được Steam để xác minh — thử lại. (Lý do: ' + String(e && e.message || e).slice(0, 160) + ')'); }
  if (!/(^|\n)is_valid\s*:\s*true(\n|$)/.test(txt)) return back('Steam không xác nhận lần đăng nhập này — thử lại. (Steam trả ' + vst + ': ' + txt.replace(/\s+/g, ' ').slice(0, 60) + ')');
  const adm = m[1] !== KT_OWNER && ql ? (await qlAdms(env, true)).find((q) => q.sid === m[1] && !q.off) : null; // 23/12: admin đăng nhập bằng Steam của chính họ
  if (m[1] !== KT_OWNER && !adm) { try { await payLog(env, { k: 'kt_deny', sid: m[1] }); } catch (e) {} return back(ql ? 'Tài khoản Steam này chưa được chủ server thêm làm admin.' : 'Tài khoản Steam này không phải chủ server — không được xem kế toán.'); }
  const id = ktId(pend.x); let L = (await ktDevs(env)).filter((d) => d.id !== id && !(d.exp && Date.now() > d.exp));
  const mine = () => L.filter((d) => (d.sid || KT_OWNER) === m[1]).length;
  while (mine() >= KT_MAX) { const i = L.findIndex((d) => d.exp && (d.sid || KT_OWNER) === m[1]); if (i < 0) break; L.splice(i, 1); } // đầy → bỏ lần đăng nhập Steam cũ nhất của chính người này
  if (mine() >= KT_MAX || L.length >= KT_ALL) return back('Đã ghép đủ ' + KT_MAX + ' máy — xoá bớt trong app máy tính (KẾ TOÁN → Điện thoại).');
  L.push({ id, x: pend.x, y: pend.y, name: 'Steam · ' + (pend.ua || 'Điện thoại'), at: Date.now(), exp: Date.now() + KT_DAYS * 86400e3, via: 'steam', ...(adm ? { sid: m[1] } : {}) });
  await env.KV.put('ktdev', JSON.stringify(L)); ktKeyMem.clear(); ktDevMem = null;
  return back('');
}
const KT_FILES = { '/kt': ['app.htm', 'text/html; charset=utf-8', 'no-cache'], '/kt/': ['app.htm', 'text/html; charset=utf-8', 'no-cache'], '/kt/manifest.webmanifest': ['manifest.webmanifest', 'application/manifest+json', 'no-cache'], '/kt/sw.js': ['sw.js', 'text/javascript; charset=utf-8', 'no-cache'], '/kt/i192.png': ['i192.png', 'image/png', 'public, max-age=86400'], '/kt/i512.png': ['i512.png', 'image/png', 'public, max-age=86400'] };
// 13/12: APP QUẢN LÝ (/ql) — giao diện kiểu iPhone; dùng chung khoá thiết bị + đăng nhập Steam chủ server với Kế toán (/kt)
const QL_FILES = { '/ql': ['app.htm', 'text/html; charset=utf-8', 'no-cache'], '/ql/': ['app.htm', 'text/html; charset=utf-8', 'no-cache'], '/ql/manifest.webmanifest': ['manifest.webmanifest', 'application/manifest+json', 'no-cache'], '/ql/sw.js': ['sw.js', 'text/javascript; charset=utf-8', 'no-cache'], '/ql/i180.png': ['i180.png', 'image/png', 'public, max-age=86400'], '/ql/i192.png': ['i192.png', 'image/png', 'public, max-age=86400'], '/ql/i512.png': ['i512.png', 'image/png', 'public, max-age=86400'] };
async function qlFile(env, url) {
  const dm = /^\/ql\/d\/([A-Za-z]{3,30})\.webp$/.exec(url.pathname); // 23/12: hình khủng long
  const f = url.pathname === '/ql/cu' ? ['cu.htm', 'text/html; charset=utf-8', 'no-cache'] : QL_FILES[url.pathname] || (dm ? ['d/' + dm[1] + '.webp', 'image/webp', 'public, max-age=604800'] : null); if (!f || !env.ASSETS) return null;
  let r = await env.ASSETS.fetch(new Request(new URL('/ql/' + f[0], url.origin)));
  if (r.status >= 300 && r.status < 400 && r.headers.get('location')) r = await env.ASSETS.fetch(new Request(new URL(r.headers.get('location'), url.origin)));
  return new Response(r.body, { status: r.status, headers: { 'content-type': f[1], 'cache-control': f[2], 'x-content-type-options': 'nosniff', 'referrer-policy': 'no-referrer', 'x-frame-options': 'DENY' } });
}
async function ktFile(env, url) {
  const f = KT_FILES[url.pathname]; if (!f || !env.ASSETS) return null;
  let r = await env.ASSETS.fetch(new Request(new URL('/kt/' + f[0], url.origin)));
  if (r.status >= 300 && r.status < 400 && r.headers.get('location')) r = await env.ASSETS.fetch(new Request(new URL(r.headers.get('location'), url.origin)));
  return new Response(r.body, { status: r.status, headers: { 'content-type': f[1], 'cache-control': f[2], 'x-content-type-options': 'nosniff', 'referrer-policy': 'no-referrer', 'x-frame-options': 'DENY' } });
}

// ===== 8/12: TRÒ CHƠI MỚI trong tab trò chơi — cược / thưởng bằng điểm thật (points = ULTRA) của Synstack.
// Trạm quyết định kết quả (số ngẫu nhiên của Trạm), trừ cược rồi mới cộng thưởng; mỗi lần cộng có mã chống trùng (Idempotency-Key).
// Hạn chế ghi KV: ván cược không ghi KV; điểm trò kỹ năng chỉ ghi khi lọt top 10 tuần; nhiệm vụ dùng biên nhận ký HMAC.
const G_DEF = { min: 10, max: 5000, gap: 1200, top: [50, 30, 20], mis: 5, free: 1 }; // cược 10–5.000 như các trò sẵn có của web; thưởng để thấp, chủ server chỉnh bằng biến GAME_JSON
function gCfg(env) { let o = {}; try { o = env.GAME_JSON ? JSON.parse(env.GAME_JSON) : {}; } catch (e) {} return Object.assign({}, G_DEF, o); }
const G_SKILL = { run: { n: 'Khủng long chạy', rate: 14, cap: 999999, minT: 10 }, memo: { n: 'Lật hình', rate: 400, cap: 5000, minT: 15 } }; // 8/12: chủ server bỏ Rắn, Xếp gạch, Ptera bay
const G_LUCK = ['baucua', 'taixiu', 'coin', 'slot', 'number']; // 8/12: bỏ Plinko, Vòng quay; thêm đồng xu, slot, đoán số
const G_LUCK_ALL = G_LUCK.concat(['mines', 'crash']);
const G_BC = ['bau', 'cua', 'tom', 'ca', 'ga', 'nai'];
const G_PLK = [22, 8, 3, 1.6, 1.2, 0.6, 0.4, 0.6, 1.2, 1.6, 3, 8, 22]; // 12 hàng — kỳ vọng trả lại ≈ 0,94
const G_WHEEL = [[0, 34], [0.5, 22], [1, 20], [1.5, 12], [2, 8], [3, 4], [5, 2], [10, 1]]; // [nhân, trọng số] — kỳ vọng trả lại ≈ 0,94
const G_FREE = [[1, 40], [2, 25], [3, 15], [5, 12], [10, 6], [20, 2]]; // quay miễn phí: điểm thưởng (trung bình ≈ 3), nhân với GAME_JSON.free
let gKeyC = null;
async function gKey(env) { if (!gKeyC) gKeyC = await crypto.subtle.importKey('raw', new TextEncoder().encode('vnut-game-v1|' + String(env.SQM_KEY || '')), { name: 'HMAC', hash: 'SHA-256' }, false, ['sign']); return gKeyC; }
async function gSign(env, s) { const sg = await crypto.subtle.sign('HMAC', await gKey(env), new TextEncoder().encode(s)); let b = ''; for (const c of new Uint8Array(sg).slice(0, 18)) b += String.fromCharCode(c); return btoa(b).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, ''); }
const gRnd = () => { const a = new Uint32Array(1); crypto.getRandomValues(a); return a[0] / 4294967296; };
const gPick = (T) => { let s = 0; for (const x of T) s += x[1]; let r = gRnd() * s; for (let i = 0; i < T.length; i++) { r -= T[i][1]; if (r < 0) return i; } return T.length - 1; };
const gDay = () => new Date(Date.now() + 7 * 3600e3).toISOString().slice(0, 10);
function gWeek(off) { const d = new Date(Date.now() + 7 * 3600e3 - (off || 0) * 7 * 86400e3); const wd = (d.getUTCDay() + 6) % 7; d.setUTCDate(d.getUTCDate() - wd); return d.toISOString().slice(0, 10); } // thứ Hai đầu tuần (giờ VN)
async function gBal(env, sid) { return ipBal(env, sid); } // 11/12 (z29): ULTRA trò chơi = ví IslePilot (Synstack đã bỏ → HTTP 525)
async function gGive(env, sid, amt, why, idem) {
  if (!(amt > 0)) return true;
  for (let i = 0; i < 3; i++) { const r = await ipApi(env, 'POST', '/players/' + sid + '/currency', { amount: Math.floor(amt), reason: 'Overlay Vietnam Ultra · trò chơi · ' + why }, idem); if (r.status < 300) return true; if (r.status < 500 && r.status !== 429 && r.status !== 0) return false; await new Promise((res) => setTimeout(res, 600)); }
  return false;
}
// 13/12: GÓI CAO CẤP +20% ULTRA THƯỞNG — nhiệm vụ hằng ngày, rương nhiệm vụ, thưởng bang hội, top trò chơi kỹ năng tuần (không áp cho cược / xổ số / hoàn tiền).
// Trả thêm thành 1 khoản riêng, cùng mã chống trùng + ':vip' (trả 2 lần không bị cộng 2 lần).
const VIP_BONUS = 0.2;
async function vipBonus(env, sid, amt, why, idem) {
  try {
    if (!(amt > 0) || !(await dgIsVip(env, String(sid))) || String(sid) === KT_OWNER) return 0;
    const x = Math.max(1, Math.round(amt * VIP_BONUS));
    const r = await ipApi(env, 'POST', '/players/' + sid + '/currency', { amount: x, reason: 'Overlay Vietnam Ultra · Gói Cao Cấp +20% · ' + String(why || '').slice(0, 60) }, idem ? idem + ':vip' : undefined);
    return r.status < 300 ? x : 0;
  } catch (e) { return 0; }
}
const gStat = { day: '', bet: 0, win: 0, n: 0, fl: 0 };
async function gStatAdd(env, bet, win, sid) {
  if (sid) { try { await gNetAdd(env, String(sid), win - bet, bet > 0 ? 1 : 0); } catch (e) {} } // 8/12: bảng thắng / thua nhiều nhất
  const d = gDay(); if (gStat.day !== d) Object.assign(gStat, { day: d, bet: 0, win: 0, n: 0, fl: 0 });
  gStat.bet += bet; gStat.win += win; gStat.n++;
  if (env.KV && gStat.n - gStat.fl >= 50) { gStat.fl = gStat.n; try { const k = 'gstat:' + d, o = (await env.KV.get(k, 'json')) || { bet: 0, win: 0, n: 0 }; o.bet += gStat.bet; o.win += gStat.win; o.n += gStat.n; gStat.bet = gStat.win = 0; gStat.n = gStat.fl = 0; await env.KV.put(k, JSON.stringify(o), { expirationTtl: 120 * 86400 }); } catch (e) {} }
}
// Ván cược: {g, bet, pick}
async function gBet(env, pl, b) {
  const C = gCfg(env), sid = String(pl.s), g = String(b.g || '');
  if (!G_LUCK.includes(g)) return [{ ok: false, message: 'Không có trò này.' }, 400];
  let bets = {}, tot = 0;
  if (g === 'baucua') { const p = b.pick && typeof b.pick === 'object' ? b.pick : {}; for (const k of G_BC) { const v = Math.floor(Number(p[k]) || 0); if (v > 0) { bets[k] = v; tot += v; } } if (!tot) return [{ ok: false, message: 'Đặt cược vào ít nhất 1 ô.' }, 400]; }
  else { tot = Math.floor(Number(b.bet) || 0); if (g === 'wheel' && b.free) tot = 0; }
  if (!(b.free && g === 'wheel')) { if (tot < C.min) return [{ ok: false, message: 'Cược tối thiểu ' + C.min + ' điểm.' }, 400]; if (tot > C.max) return [{ ok: false, message: 'Cược tối đa ' + C.max + ' điểm mỗi ván.' }, 400]; }
  if (g === 'taixiu' && !/^(tai|xiu)$/.test(String(b.pick))) return [{ ok: false, message: 'Chọn Tài hoặc Xỉu.' }, 400];
  if (g === 'coin' && !/^(ngua|sap)$/.test(String(b.pick))) return [{ ok: false, message: 'Chọn Ngửa hoặc Sấp.' }, 400];
  if (g === 'number' && !(Number(b.pick) >= 1 && Number(b.pick) <= 99 && Number.isInteger(Number(b.pick)))) return [{ ok: false, message: 'Chọn 1 số từ 1 đến 99.' }, 400];
  const w = throttle('gb:' + sid, C.gap); if (w) return [{ ok: false, code: 'too_soon', retry_in: w, message: 'Chậm lại chút — ' + w + ' giây nữa.' }, 429];
  const rid = Date.now().toString(36) + Math.floor(gRnd() * 1e9).toString(36), day = gDay();
  if (g === 'wheel' && b.free) { // quay miễn phí 1 lần / ngày
    if (!env.KV) return [{ ok: false, message: 'Trạm chưa có KV.' }, 503];
    const fk = 'gfree:' + day + ':' + sid; if (await env.KV.get(fk)) return [{ ok: false, code: 'used', message: 'Hôm nay bạn đã quay miễn phí — mai quay tiếp nhé.' }, 200];
    await env.KV.put(fk, '1', { expirationTtl: 2 * 86400 });
    const i = gPick(G_FREE), win = Math.floor(G_FREE[i][0] * (Number(C.free) || 1));
    const paid = await gGive(env, sid, win, 'quay miễn phí ' + day, 'vnut-gfree-' + day + '-' + sid);
    return [{ ok: true, free: true, seg: i, win, paid, bal: await gBal(env, sid), rc: await gRc(env, sid, 'wheel', 0, day, rid) }, 200];
  }
  { const bad = await gTake(env, sid, tot, 'cược ' + g + ' ' + rid, 'vnut-gbet-' + sid + '-' + rid); if (bad) return [{ ok: false, code: 'pay_failed', message: bad }, 402]; }
  let win = 0, res = {};
  if (g === 'baucua') { const d = [0, 0, 0].map(() => G_BC[Math.floor(gRnd() * 6)]); res.dice = d; for (const k in bets) { const m = d.filter((x) => x === k).length; if (m) win += bets[k] * (1 + m); } }
  else if (g === 'taixiu') { // 8/12: luật khó hơn (ghi rõ ở app): bộ ba, hoặc tổng 10 / 11 có đôi → nhà cái ăn. Xúc xắc công bằng, người chơi thắng ≈44,4%
    const d = [0, 0, 0].map(() => 1 + Math.floor(gRnd() * 6)), s2 = d[0] + d[1] + d[2], tri = d[0] === d[1] && d[1] === d[2], pair = !tri && (d[0] === d[1] || d[1] === d[2] || d[0] === d[2]);
    res.dice = d; res.sum = s2; res.side = tri ? 'bao' : (pair && (s2 === 10 || s2 === 11)) ? 'cai' : s2 >= 11 ? 'tai' : 'xiu'; if (res.side === b.pick) win = tot * 2; }
  else if (g === 'plinko') { let x = 0; const path = []; for (let i = 0; i < 12; i++) { const r = gRnd() < 0.5 ? 0 : 1; path.push(r); x += r; } res.path = path; res.slot = x; res.mul = G_PLK[x]; win = Math.floor(tot * G_PLK[x]); }
  else if (g === 'coin') { const r = gRnd(); res.side = r < 0.1 ? 'dung' : r < 0.55 ? 'ngua' : 'sap'; if (res.side === b.pick) win = tot * 2; } // 8/12: luật khó hơn (ghi rõ ở app): 10% đồng xu ĐỨNG → nhà cái ăn
  else if (g === 'number') { res.n = 1 + Math.floor(gRnd() * 99); if (res.n === Number(b.pick)) win = tot * G_NUM_PAY; }
  else if (g === 'slot') { const W = G_SLOT.w.map((x, i) => [i, x]); const R = [0, 0, 0].map(() => gPick(W)); res.reels = R; let m = 0; if (R[0] === R[1] && R[1] === R[2]) m = G_SLOT.p3[R[0]]; else if (R[0] === R[1]) m = G_SLOT.p2[R[0]]; if (!m && R.includes(6)) m = G_SLOT.rex; res.mul = m; win = Math.floor(tot * m); }
  else { const i = gPick(G_WHEEL); res.seg = i; res.mul = G_WHEEL[i][0]; win = Math.floor(tot * G_WHEEL[i][0]); }
  const paid = await gGive(env, sid, win, 'thắng ' + g + ' ' + rid, 'vnut-gwin-' + sid + '-' + rid);
  if (!paid) { try { await payLog(env, { k: 'game_owe', sid, amt: win, g, rid }); } catch (e) {} }
  await gStatAdd(env, tot, win, sid);
  return [Object.assign({ ok: true, g, rid, bet: tot, win, net: win - tot, paid, bal: await gBal(env, sid), rc: await gRc(env, sid, g, 0, day, rid) }, res, paid ? {} : { message: 'Thắng ' + win + ' điểm nhưng cộng chưa được — Trạm đã ghi lại để chủ server cộng bù.' }), 200];
}
async function gRc(env, sid, g, s, day, n) { const p = [sid, g, s, day, n].join('|'); return p + '|' + (await gSign(env, p)); }
async function gRcOk(env, sid, rc) { const a = String(rc || '').split('|'); if (a.length !== 6 || a[0] !== sid) return null; if ((await gSign(env, a.slice(0, 5).join('|'))) !== a[5]) return null; return { g: a[1], s: Number(a[2]) || 0, day: a[3], n: a[4] }; }
// Trò kỹ năng: lấy vé bắt đầu, xong ván gửi điểm
async function gStart(env, pl, b) {
  const g = String(b.g || ''); if (!G_SKILL[g]) return [{ ok: false, message: 'Không có trò này.' }, 400];
  const w = throttle('gs:' + pl.s, 1500); if (w) return [{ ok: false, code: 'too_soon', retry_in: w }, 429];
  const t = Date.now(), n = Math.floor(gRnd() * 1e9).toString(36), p = [pl.s, g, t, n].join('|');
  return [{ ok: true, tk: p + '|' + (await gSign(env, 'st|' + p)) }, 200];
}
let gTopMem = { wk: '', at: 0, d: null };
async function gTopGet(env, wk, fresh) {
  if (!fresh && gTopMem.wk === wk && Date.now() - gTopMem.at < 30e3 && gTopMem.d) return gTopMem.d;
  let d = null; try { d = env.KV ? await env.KV.get('gtop:' + wk, 'json') : null; } catch (e) {} d = d || {};
  for (const g in G_SKILL) if (!Array.isArray(d[g])) d[g] = [];
  if (wk === gWeek(0)) gTopMem = { wk, at: Date.now(), d }; return d;
}
async function gScore(env, pl, b) {
  const sid = String(pl.s), a = String(b.tk || '').split('|');
  if (a.length !== 5 || a[0] !== sid || !G_SKILL[a[1]] || (await gSign(env, 'st|' + a.slice(0, 4).join('|'))) !== a[4]) return [{ ok: false, message: 'Vé chơi không hợp lệ.' }, 400];
  const g = a[1], G = G_SKILL[g], t0 = Number(a[2]), dt = (Date.now() - t0) / 1000;
  if (!(dt > 0) || dt > 3 * 3600) return [{ ok: false, message: 'Vé chơi đã hết hạn.' }, 400];
  if (usedN.has('gs' + a[3])) return [{ ok: false, message: 'Ván này đã gửi điểm.' }, 409];
  let s = Math.max(0, Math.floor(Number(b.s) || 0));
  if (s > G.cap || s > 20 + G.rate * dt) return [{ ok: false, code: 'cheat', message: 'Điểm không hợp lệ so với thời gian chơi.' }, 400];
  usedN.set('gs' + a[3], 1);
  const day = gDay(), wk = gWeek(0);
  let name = String(b.name || '').replace(/[\x00-\x1f<>]/g, '').slice(0, 32).trim();
  const rc = dt >= G.minT ? await gRc(env, sid, g, s, day, a[3]) : '';
  let rank = 0;
  const T = await gTopGet(env, wk), L = T[g], me = L.find((x) => x.sid === sid);
  if (s > 0 && (me ? s > me.s : (L.length < 10 || s > L[L.length - 1].s))) {
    const T2 = await gTopGet(env, wk, true), L2 = T2[g].filter((x) => x.sid !== sid), old = T2[g].find((x) => x.sid === sid);
    if (!name) name = await gName(env, sid);
    if (!old || s > old.s) { L2.push({ sid, name, s, at: Date.now() }); L2.sort((x, y) => y.s - x.s || x.at - y.at); T2[g] = L2.slice(0, 10); if (env.KV) { try { await env.KV.put('gtop:' + wk, JSON.stringify(T2), { expirationTtl: 60 * 86400 }); } catch (e) {} } gTopMem = { wk, at: Date.now(), d: T2 }; }
    rank = T2[g].findIndex((x) => x.sid === sid) + 1;
  } else rank = L.findIndex((x) => x.sid === sid) + 1;
  return [{ ok: true, s, rank, best: Math.max(s, me ? me.s : 0), rc }, 200];
}
const gNames = new Map();
async function gName(env, sid) { // tên Steam của người chơi (Synstack), nhớ tạm trong máy
  if (gNames.has(sid)) return gNames.get(sid); let n = '';
  try { const r = await api(env, 'GET', '/players/' + sid); const d = r.data && (r.data.data || r.data); n = String(d && (d.name || d.persona_name || d.display_name || d.username || (d.player && d.player.name)) || '').replace(/[\x00-\x1f<>]/g, '').slice(0, 32).trim(); } catch (e) {}
  n = n || 'Người chơi ' + sid.slice(-4); gNames.set(sid, n); if (gNames.size > 2000) gNames.clear(); return n;
}
async function gTopPay(env) { // trả thưởng top 3 tuần trước (chạy 1 lần; mã chống trùng nên chạy lại cũng không cộng 2 lần)
  if (!env.KV || String(env.SKILL_PRIZE || 'off') === 'off') return; // 8/12: trò kỹ năng chơi miễn phí, không thưởng ULTRA const pw = gWeek(1), fk = 'gtoppaid:' + pw;
  try { if (await env.KV.get(fk)) return; await env.KV.put(fk, '1', { expirationTtl: 60 * 86400 }); } catch (e) { return; }
  const C = gCfg(env), T = await gTopGet(env, pw);
  for (const g in G_SKILL) (T[g] || []).slice(0, C.top.length).forEach((x, i) => { gGive(env, x.sid, C.top[i], 'thưởng top ' + (i + 1) + ' ' + G_SKILL[g].n + ' tuần ' + pw, 'vnut-gtop-' + pw + '-' + g + '-' + (i + 1)).catch(() => {}).then((ok) => ok && vipBonus(env, x.sid, C.top[i], 'thưởng top tuần ' + pw, 'vnut-gtop-' + pw + '-' + g + '-' + x.sid)); });
}
let gRichMem = { at: 0, L: null };
async function gRich(env, me) { // 8/12: bảng ĐẠI GIA (nhiều ULTRA nhất) cho cột xếp hạng của trang trò chơi
  if (!gRichMem.L || Date.now() - gRichMem.at > 120e3) {
    let L = [];
    try {
      const r = await api(env, 'GET', '/economy/richest');
      const d = r.data && (r.data.data != null ? r.data.data : r.data);
      const rows = Array.isArray(d) ? d : (d && (Array.isArray(d.players) ? d.players : Array.isArray(d.rows) ? d.rows : Array.isArray(d.richest) ? d.richest : Array.isArray(d.items) ? d.items : [])) || [];
      L = rows.slice(0, 10).map((x) => ({ sid: String(x.steam_id || x.sid || (x.player && x.player.steam_id) || ''), name: String(x.name || x.persona_name || x.display_name || x.username || (x.player && x.player.name) || '').replace(/[\x00-\x1f<>]/g, '').slice(0, 32), s: Math.round(Number(x.points != null ? x.points : x.balance != null ? x.balance : x.amount != null ? x.amount : x.total) || 0) }));
      for (const x of L) if (!x.name && /^7656119\d{10}$/.test(x.sid)) x.name = await gName(env, x.sid);
    } catch (e) {}
    gRichMem = { at: Date.now(), L };
  }
  return gRichMem.L.map((x) => ({ name: x.name || 'Người chơi', s: x.s, me: x.sid === me }));
}
let gNetReady = false;
async function gNetDb(env) {
  if (!env.DB) return null;
  if (!gNetReady) { await env.DB.prepare('CREATE TABLE IF NOT EXISTS g_net (wk TEXT, sid TEXT, net INTEGER, n INTEGER, PRIMARY KEY (wk, sid))').run(); gNetReady = true; }
  return env.DB;
}
async function gNetAdd(env, sid, d, n) { // cộng dồn thắng/thua của người chơi: theo tuần + từ trước tới nay
  const db = await gNetDb(env); if (!db || (!d && !n)) return;
  const q = 'INSERT INTO g_net (wk, sid, net, n) VALUES (?, ?, ?, ?) ON CONFLICT(wk, sid) DO UPDATE SET net = net + excluded.net, n = n + excluded.n';
  await db.batch([db.prepare(q).bind(gWeek(0), sid, d, n), db.prepare(q).bind('all', sid, d, n)]);
}
let gNetMem = {};
async function gNetTop(env, me, wk) {
  const db = await gNetDb(env).catch(() => null); if (!db) return { win: [], lose: [] };
  const c = gNetMem[wk];
  let R = c && Date.now() - c.at < 30e3 ? c.R : null;
  if (!R) {
    const [a, b] = await Promise.all([
      db.prepare('SELECT sid, net, n FROM g_net WHERE wk = ? AND net > 0 ORDER BY net DESC LIMIT 10').bind(wk).all(),
      db.prepare('SELECT sid, net, n FROM g_net WHERE wk = ? AND net < 0 ORDER BY net ASC LIMIT 10').bind(wk).all()]);
    const fix = async (L) => { const out = []; for (const x of (L && L.results) || []) out.push({ sid: String(x.sid), name: await gName(env, String(x.sid)), s: Number(x.net) || 0, n: Number(x.n) || 0 }); return out; };
    R = { win: await fix(a), lose: await fix(b) }; gNetMem[wk] = { at: Date.now(), R };
  }
  const cut = (L) => L.map((x) => ({ name: x.name, s: x.s, n: x.n, me: x.sid === me }));
  return { win: cut(R.win), lose: cut(R.lose) };
}
async function gTop(env, pl, b, ctx) {
  try { const p = gTopPay(env); if (ctx && ctx.waitUntil) ctx.waitUntil(p); else await p; } catch (e) {}
  const C = gCfg(env), wk = gWeek(0), T = await gTopGet(env, wk), P = await gTopGet(env, gWeek(1)), cut = (L) => (L || []).map((x) => ({ name: x.name, s: x.s, me: x.sid === String(pl.s) }));
  const o = { ok: true, wk, end: Date.parse(wk + 'T00:00:00+07:00') + 7 * 86400e3, prize: C.top, games: {}, last: {} };
  for (const g in G_SKILL) { o.games[g] = cut(T[g]); o.last[g] = cut((P[g] || []).slice(0, 3)); }
  try { o.net = await gNetTop(env, String(pl.s), gWeek(0)); o.netAll = await gNetTop(env, String(pl.s), 'all'); } catch (e) { o.net = o.netAll = { win: [], lose: [] }; }
  if (b && b.bal) o.bal = await gBal(env, String(pl.s));
  o.cfg = { min: C.min, max: C.max, mis: C.mis, free: C.free };
  return [o, 200];
}
// Nhiệm vụ ngày: 3 nhiệm vụ đổi theo ngày, xác nhận bằng biên nhận ký của Trạm
function gMisList(day) { // 8/12: trò kỹ năng thành trò giải trí miễn phí → nhiệm vụ chỉ còn trò may rủi
  const L = G_LUCK.filter((g) => g !== 'wheel' && g !== 'plinko'), h = [...day].reduce((x, c) => (x * 31 + c.charCodeAt(0)) >>> 0, 7), A = L[h % L.length], B = L[(L.indexOf(A) + 2) % L.length];
  const N = { baucua: 'Bầu cua', taixiu: 'Tài xỉu', coin: 'Tung đồng xu', slot: 'Slot', number: 'Đoán số' };
  return [{ id: 'p3', t: 'Chơi 3 ván ' + (N[A] || A), g: A, need: 3 },
    { id: 'sc', t: 'Chơi 3 ván ' + (N[B] || B), g: B, need: 3 },
    { id: 'lk', t: 'Chơi 5 ván trò may rủi bất kỳ', luck: 1, need: 5 }];
}
async function gMis(env, pl, b) {
  const C = gCfg(env), sid = String(pl.s), day = gDay(), M = gMisList(day);
  if (String(b.op) !== 'claim') return [{ ok: true, day, reward: C.mis, list: M }, 200];
  const m = M.find((x) => x.id === String(b.id)); if (!m) return [{ ok: false, message: 'Không có nhiệm vụ này.' }, 400];
  const seen = new Set(); let n = 0;
  for (const rc of (Array.isArray(b.rc) ? b.rc.slice(0, 40) : [])) {
    const r = await gRcOk(env, sid, rc); if (!r || r.day !== day || seen.has(r.n)) continue;
    if (m.luck ? G_LUCK_ALL.includes(r.g) : (r.g === m.g && (!m.score || r.s >= m.score))) { seen.add(r.n); n++; }
  }
  if (n < m.need) return [{ ok: false, code: 'not_done', have: n, need: m.need, message: 'Chưa xong: ' + n + '/' + m.need + '.' }, 200];
  const paid = await gGive(env, sid, C.mis, 'nhiệm vụ ' + day + ' · ' + m.t, 'vnut-gmis-' + day + '-' + sid + '-' + m.id);
  if (paid) await vipBonus(env, sid, C.mis, 'nhiệm vụ ' + day + ' · ' + m.t, 'vnut-gmis-' + day + '-' + sid + '-' + m.id);
  return [{ ok: paid, reward: C.mis, bal: await gBal(env, sid), message: paid ? 'Đã nhận ' + C.mis + ' điểm.' : 'Chưa cộng được điểm — thử lại sau.' }, 200];
}
async function gWal(env, pl, b) {
  let free = false; try { free = env.KV ? !(await env.KV.get('gfree:' + gDay() + ':' + pl.s)) : false; } catch (e) {}
  const C = gCfg(env); return [{ ok: true, bal: await ipBal(env, String(pl.s), b && b.live ? 0 : 30000), free, cfg: { min: C.min, max: C.max, mis: C.mis, free: C.free } }, 200];
}

// ===== 8/12: TRANG TRÒ CHƠI RIÊNG CỦA APP — thêm Tung đồng xu, Slot, Đoán số (gBet) + Dò mìn, Crash (nhiều bước).
// Dò mìn / Crash: trạng thái ván nằm trong VÉ MÃ HOÁ (AES-GCM, chỉ Trạm đọc được) → không cần ghi KV.
// Chống ăn gian "thua rồi dùng vé cũ để rút": khi thua, Trạm gửi lệnh cộng 0 điểm với CHÍNH mã chống trùng của lần rút → mọi lần rút sau bị Synstack bỏ qua.
const G_SLOT = { w: [30, 25, 20, 12, 7, 4, 2], p3: [8, 12, 20, 40, 100, 250, 1000], p2: [1, 1, 1.5, 2, 3, 5, 10], rex: 1 }; // kỳ vọng trả lại ≈ 0,95
const G_NUM_PAY = 95; // đoán đúng 1 số trong 1–99: ăn 95 lần (≈ 0,96)
let gAesC = null;
async function gAes(env) { if (!gAesC) { const h = await crypto.subtle.digest('SHA-256', new TextEncoder().encode('vnut-gtok-v1|' + String(env.SQM_KEY || ''))); gAesC = await crypto.subtle.importKey('raw', h, { name: 'AES-GCM' }, false, ['encrypt', 'decrypt']); } return gAesC; }
const gB64 = (u8) => { let s = ''; for (const c of u8) s += String.fromCharCode(c); return btoa(s).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, ''); };
const gUnB64 = (s) => { s = String(s).replace(/-/g, '+').replace(/_/g, '/'); while (s.length % 4) s += '='; const b = atob(s), u = new Uint8Array(b.length); for (let i = 0; i < b.length; i++) u[i] = b.charCodeAt(i); return u; };
async function gTokEnc(env, o) { const iv = crypto.getRandomValues(new Uint8Array(12)), ct = new Uint8Array(await crypto.subtle.encrypt({ name: 'AES-GCM', iv }, await gAes(env), new TextEncoder().encode(JSON.stringify(o)))), out = new Uint8Array(12 + ct.length); out.set(iv); out.set(ct, 12); return gB64(out); }
async function gTokDec(env, t) { try { const u = gUnB64(t); if (u.length < 30 || u.length > 2000) return null; const pt = await crypto.subtle.decrypt({ name: 'AES-GCM', iv: u.slice(0, 12) }, await gAes(env), u.slice(12)); return JSON.parse(new TextDecoder().decode(pt)); } catch (e) { return null; } }
async function gTake(env, sid, amt, why, idem) { // z29: trừ ULTRA trên ví IslePilot (kiểm số dư trước — IslePilot cho trừ âm)
  const bal = await ipBal(env, sid);
  if (bal == null) return 'Chưa đọc được ví ULTRA — thử lại sau.';
  if (bal < amt) return 'Không đủ điểm để cược ' + amt + ' (còn ' + bal + ').';
  const r = await ipApi(env, 'POST', '/players/' + sid + '/currency', { amount: -Math.floor(amt), reason: 'Overlay Vietnam Ultra · trò chơi · ' + why }, idem);
  if (r.status >= 300 || r.status === 0) return /insufficient|not enough|balance/i.test(ipErr(r)) ? 'Không đủ điểm để cược ' + amt + '.' : 'Không trừ được điểm: ' + ipErr(r);
  return '';
}
// z29: ván đã đóng (thua / đã rút) ghi vào KV → vé cũ không rút được lần 2 (thay cho mẹo "cộng 0 điểm" của Synstack)
const gClosed = new Map();
async function gIsClosed(env, key) { if (gClosed.has(key)) return true; if (env.KV) { try { if (await env.KV.get('gcl:' + key)) { gClosed.set(key, 1); return true; } } catch (e) {} } return false; }
async function gClose(env, sid, key, why) { gClosed.set(key, 1); if (gClosed.size > 5000) gClosed.clear(); if (env.KV) { try { await env.KV.put('gcl:' + key, '1', { expirationTtl: 3 * 86400 }); } catch (e) {} } }
async function gPayOnce(env, sid, amt, why, key) { // trả tiền 1 lần cho ván (mã chống trùng = key)
  if (await gIsClosed(env, key)) return { ok: true, bal: await ipBal(env, sid), fresh: false };
  await gClose(env, sid, key, why);
  const ok = await gGive(env, sid, amt, why, key);
  if (!ok) { gClosed.delete(key); if (env.KV) { try { await env.KV.delete('gcl:' + key); } catch (e) {} } } // chưa trả được → cho rút lại (cùng khoá chống trùng IslePilot nên không trả 2 lần)
  return { ok, bal: await ipBal(env, sid), fresh: ok };
}
const gPop = (x) => { let n = 0; while (x) { n += x & 1; x >>>= 1; } return n; };
function gMineMul(n, k) { let m = 0.97; for (let i = 0; i < k; i++) m *= (25 - i) / (25 - n - i); return Math.floor(m * 100) / 100; }
async function gMine(env, pl, b) {
  const C = gCfg(env), sid = String(pl.s), op = String(b.op || '');
  if (op === 'start') {
    const bet = Math.floor(Number(b.bet) || 0), n = Math.floor(Number(b.n) || 3);
    if (bet < C.min || bet > C.max) return [{ ok: false, message: 'Tiền cược phải từ ' + C.min + ' đến ' + C.max + '.' }, 400];
    if (n < 1 || n > 24) return [{ ok: false, message: 'Số mìn từ 1 đến 24.' }, 400];
    const w = throttle('gm:' + sid, C.gap); if (w) return [{ ok: false, code: 'too_soon', retry_in: w, message: 'Chậm lại chút.' }, 429];
    const rid = Date.now().toString(36) + Math.floor(gRnd() * 1e9).toString(36);
    const bad = await gTake(env, sid, bet, 'cược dò mìn ' + rid, 'vnut-gmt-' + sid + '-' + rid); if (bad) return [{ ok: false, code: 'pay_failed', message: bad }, 402];
    const cells = [...Array(25).keys()]; for (let i = 24; i > 0; i--) { const j = Math.floor(gRnd() * (i + 1)); [cells[i], cells[j]] = [cells[j], cells[i]]; }
    let m = 0; cells.slice(0, n).forEach((c) => { m |= 1 << c; });
    await gStatAdd(env, bet, 0, sid);
    return [{ ok: true, rid, bet, n, tk: await gTokEnc(env, { s: sid, r: rid, b: bet, n, m, o: 0 }), mul: 0, next: gMineMul(n, 1), bal: await gBal(env, sid) }, 200];
  }
  const T = await gTokDec(env, b.tk); if (!T || T.s !== sid) return [{ ok: false, message: 'Ván không hợp lệ — bắt đầu ván mới.' }, 400];
  const key = 'vnut-gmw-' + sid + '-' + T.r, k = gPop(T.o);
  if (op === 'pick') {
    const i = Math.floor(Number(b.i)); if (!(i >= 0 && i < 25)) return [{ ok: false, message: 'Ô không hợp lệ.' }, 400];
    const w = throttle('gmp:' + sid, 120); if (w) return [{ ok: false, code: 'too_soon', retry_in: 1 }, 429];
    if (T.o & (1 << i)) return [{ ok: true, tk: b.tk, k, mul: gMineMul(T.n, k), next: gMineMul(T.n, k + 1) }, 200];
    const all = []; for (let c = 0; c < 25; c++) if (T.m & (1 << c)) all.push(c);
    if (T.m & (1 << i)) { await gClose(env, sid, key, 'thua dò mìn ' + T.r); return [{ ok: true, boom: true, i, mines: all, rc: await gRc(env, sid, 'mines', 0, gDay(), T.r), bal: await gBal(env, sid) }, 200]; }
    T.o |= 1 << i; const k2 = k + 1, mul = gMineMul(T.n, k2);
    if (k2 >= 25 - T.n) { const win = Math.floor(T.b * mul), P = await gPayOnce(env, sid, win, 'thắng dò mìn ' + T.r, key); if (P.fresh) await gStatAdd(env, 0, win, sid); return [{ ok: true, i, done: true, k: k2, mul, win: P.fresh ? win : 0, mines: all, bal: P.bal, rc: await gRc(env, sid, 'mines', 0, gDay(), T.r), message: P.fresh ? '' : 'Ván này đã kết thúc trước đó.' }, 200]; }
    return [{ ok: true, i, tk: await gTokEnc(env, T), k: k2, mul, next: gMineMul(T.n, k2 + 1) }, 200];
  }
  if (op === 'cash') {
    if (!k) return [{ ok: false, message: 'Lật ít nhất 1 ô rồi mới rút được.' }, 400];
    const mul = gMineMul(T.n, k), win = Math.floor(T.b * mul), P = await gPayOnce(env, sid, win, 'rút dò mìn ' + T.r + ' ×' + mul, key);
    const all = []; for (let c = 0; c < 25; c++) if (T.m & (1 << c)) all.push(c);
    if (P.fresh) await gStatAdd(env, 0, win, sid);
    return [{ ok: P.ok, done: true, k, mul, win: P.fresh ? win : 0, mines: all, bal: P.bal, rc: await gRc(env, sid, 'mines', 0, gDay(), T.r), message: P.fresh ? '' : 'Ván này đã kết thúc trước đó (đã thua hoặc đã rút).' }, 200];
  }
  return [{ ok: false, message: 'Lệnh sai.' }, 400];
}
const G_CR_K = 0.00006, G_CR_WAIT = 1500;
const gCrMul = (ms) => ms <= 0 ? 1 : Math.floor(Math.exp(G_CR_K * ms) * 100) / 100;
async function gCrash(env, pl, b) {
  const C = gCfg(env), sid = String(pl.s), op = String(b.op || '');
  if (op === 'start') {
    const bet = Math.floor(Number(b.bet) || 0), auto = Math.round((Number(b.auto) || 0) * 100) / 100;
    if (bet < C.min || bet > C.max) return [{ ok: false, message: 'Tiền cược phải từ ' + C.min + ' đến ' + C.max + '.' }, 400];
    if (auto && (auto < 1.01 || auto > 100)) return [{ ok: false, message: 'Tự rút từ ×1,01 đến ×100.' }, 400];
    const w = throttle('gc:' + sid, 2500); if (w) return [{ ok: false, code: 'too_soon', retry_in: w, message: 'Chậm lại chút.' }, 429];
    const rid = Date.now().toString(36) + Math.floor(gRnd() * 1e9).toString(36);
    const bad = await gTake(env, sid, bet, 'cược crash ' + rid, 'vnut-gct-' + sid + '-' + rid); if (bad) return [{ ok: false, code: 'pay_failed', message: bad }, 402];
    const r = gRnd(), cp = Math.min(100, Math.max(1, Math.floor(0.97 / (1 - r) * 100) / 100));
    await gStatAdd(env, bet, 0, sid);
    return [{ ok: true, rid, bet, wait: G_CR_WAIT, k: G_CR_K, tk: await gTokEnc(env, { s: sid, r: rid, b: bet, t: Date.now() + G_CR_WAIT, c: cp, a: auto }), bal: await gBal(env, sid) }, 200];
  }
  const T = await gTokDec(env, b.tk); if (!T || T.s !== sid) return [{ ok: false, message: 'Ván không hợp lệ — bắt đầu ván mới.' }, 400];
  const key = 'vnut-gcw-' + sid + '-' + T.r, now = Date.now(), mNow = gCrMul(now - T.t);
  const tCrash = Math.log(T.c) / G_CR_K; // ms sau khi bay
  const autoHit = T.a && T.c >= T.a;
  const payAuto = async () => { const win = Math.floor(T.b * T.a), P = await gPayOnce(env, sid, win, 'crash tự rút ×' + T.a + ' ' + T.r, key); if (P.fresh) await gStatAdd(env, 0, win, sid); return [{ ok: true, done: true, auto: true, mul: T.a, cp: T.c, win: P.fresh ? win : 0, bal: P.bal, rc: await gRc(env, sid, 'crash', 0, gDay(), T.r) }, 200]; };
  if (T.a && autoHit && mNow >= T.a) return payAuto();
  if (now - T.t >= tCrash) { // đã vỡ
    if (autoHit) return payAuto();
    await gClose(env, sid, key, 'thua crash ' + T.r);
    return [{ ok: true, done: true, crashed: true, cp: T.c, win: 0, bal: await gBal(env, sid), rc: await gRc(env, sid, 'crash', 0, gDay(), T.r) }, 200];
  }
  if (op === 'peek') { const w = throttle('gcp:' + sid, 250); if (w) return [{ ok: true, mul: mNow }, 200]; return [{ ok: true, mul: mNow, fly: now >= T.t }, 200]; }
  if (op === 'cash') {
    if (now < T.t) return [{ ok: false, message: 'Chưa cất cánh.' }, 400];
    const win = Math.floor(T.b * mNow), P = await gPayOnce(env, sid, win, 'rút crash ×' + mNow + ' ' + T.r, key);
    if (P.fresh) await gStatAdd(env, 0, win, sid);
    return [{ ok: P.ok, done: true, mul: mNow, cp: T.c, win: P.fresh ? win : 0, bal: P.bal, rc: await gRc(env, sid, 'crash', 0, gDay(), T.r), message: P.fresh ? '' : 'Ván này đã kết thúc trước đó.' }, 200];
  }
  return [{ ok: false, message: 'Lệnh sai.' }, 400];
}

  var TL_R = ['3', '4', '5', '6', '7', '8', '9', '10', 'J', 'Q', 'K', 'A', '2'], TL_S = ['♠', '♣', '♦', '♥'];
  function tlRank(v) { return v >> 2; } function tlSuit(v) { return v & 3; }
  function tlKind(c) { // c: mảng giá trị đã sắp tăng → {t, n, hi} hoặc null
    var n = c.length; if (!n) return null; var r = c.map(tlRank), same = r.every(function (x) { return x === r[0]; }), hi = c[n - 1];
    if (n === 1) return { t: 'single', n: 1, hi: hi };
    if (same) return n === 2 ? { t: 'pair', n: 2, hi: hi } : n === 3 ? { t: 'triple', n: 3, hi: hi } : n === 4 ? { t: 'quad', n: 4, hi: hi } : null;
    if (n >= 3 && r[n - 1] < 12) { var ok = true; for (var i = 1; i < n; i++) if (r[i] !== r[i - 1] + 1) ok = false; if (ok) return { t: 'straight', n: n, hi: hi }; }
    if (n >= 6 && n % 2 === 0 && r[n - 1] < 12) { var ok2 = true; for (var j = 0; j < n; j += 2) { if (r[j] !== r[j + 1]) ok2 = false; if (j && r[j] !== r[j - 2] + 1) ok2 = false; } if (ok2) return { t: 'dstraight', n: n / 2, hi: hi }; }
    return null;
  }
  function tlBeats(a, b) { // a có chặn được b không
    if (!a) return false; if (!b) return true;
    if (a.t === b.t && a.n === b.n) return a.hi > b.hi;
    var two = tlRank(b.hi) === 12;
    if (b.t === 'single' && two) return a.t === 'quad' || (a.t === 'dstraight' && a.n >= 3);
    if (b.t === 'pair' && two) return a.t === 'quad' || (a.t === 'dstraight' && a.n >= 4);
    if (b.t === 'quad') return a.t === 'dstraight' && a.n >= 4;
    if (b.t === 'dstraight' && b.n === 3) return a.t === 'quad' || (a.t === 'dstraight' && a.n >= 4);
    if (b.t === 'dstraight') return a.t === 'dstraight' && a.n > b.n;
    return false;
  }
  function tlCombos(h) { // mọi bộ có thể đánh từ bài h (đã sắp)
    var out = [], by = {}; h.forEach(function (v) { (by[tlRank(v)] = by[tlRank(v)] || []).push(v); });
    h.forEach(function (v) { out.push([v]); });
    Object.keys(by).forEach(function (k) { var g = by[k]; for (var i = 0; i < g.length; i++) for (var j = i + 1; j < g.length; j++) out.push([g[i], g[j]]); if (g.length >= 3) { for (var a = 0; a < g.length; a++) out.push(g.filter(function (_, z) { return z !== a; }).slice(0, 3)); } if (g.length === 4) out.push(g.slice()); });
    for (var s = 0; s < 12; s++) for (var e = s + 2; e < 12; e++) { var ok = true; for (var q = s; q <= e; q++) if (!by[q]) { ok = false; break; } if (!ok) break; by[e].forEach(function (top) { var c = []; for (var q2 = s; q2 < e; q2++) c.push(by[q2][0]); c.push(top); out.push(c); }); }
    for (var s2 = 0; s2 < 12; s2++) for (var e2 = s2 + 2; e2 < 12; e2++) { var ok3 = true; for (var q3 = s2; q3 <= e2; q3++) if (!by[q3] || by[q3].length < 2) { ok3 = false; break; } if (!ok3) break; var c2 = []; for (var q4 = s2; q4 < e2; q4++) c2.push(by[q4][0], by[q4][1]); var tp = by[e2]; for (var u = 0; u < tp.length; u++) for (var w = u + 1; w < tp.length; w++) out.push(c2.concat([tp[u], tp[w]])); }
    return out.map(function (c) { c = c.slice().sort(function (x, y) { return x - y; }); return { c: c, k: tlKind(c) }; }).filter(function (o) { return o.k; });
  }
  function tlWhite(h) { // tới trắng
    var r = h.map(tlRank), cnt = {}; r.forEach(function (x) { cnt[x] = (cnt[x] || 0) + 1; });
    if (cnt[12] === 4) return 'Tứ quý heo';
    var dr = 0; for (var i = 0; i < 12; i++) if (cnt[i]) dr++; if (dr === 12) return 'Sảnh rồng';
    var pairs = 0; Object.keys(cnt).forEach(function (k) { pairs += Math.floor(cnt[k] / 2); }); if (pairs >= 6) return '6 đôi';
    return '';
  }
  function tlBot(h, cur, mustHave, danger) { // máy chọn bộ đánh
    var all = tlCombos(h), val = function (o) { var big = o.k.t === 'quad' || o.k.t === 'dstraight' || tlRank(o.k.hi) === 12; return (big ? 1000 : 0) + o.k.hi - (o.k.t === 'straight' ? o.k.n * 3 : o.k.t === 'pair' || o.k.t === 'triple' ? 4 : 0); };
    if (mustHave != null) all = all.filter(function (o) { return o.c.indexOf(mustHave) >= 0; });
    if (!cur) { // dẫn vòng: đánh bộ có lá nhỏ nhất, ưu tiên sảnh dài / đôi; giữ heo và bom
      var low = h[0]; if (mustHave != null) low = mustHave;
      var c0 = all.filter(function (o) { return o.c.indexOf(low) >= 0 && o.k.t !== 'quad' && o.k.t !== 'dstraight'; });
      if (!c0.length) c0 = all; c0.sort(function (a, b) { var sa = (a.k.t === 'straight' ? 30 + a.k.n : a.k.t === 'triple' ? 20 : a.k.t === 'pair' ? 10 : 0), sb = (b.k.t === 'straight' ? 30 + b.k.n : b.k.t === 'triple' ? 20 : b.k.t === 'pair' ? 10 : 0); return sb - sa || a.k.hi - b.k.hi; });
      if (h.length <= 4 && all.some(function (o) { return o.c.length === h.length; })) return all.filter(function (o) { return o.c.length === h.length; })[0].c;
      return c0[0].c;
    }
    var can = all.filter(function (o) { return tlBeats(o.k, cur); }); if (!can.length) return null;
    can.sort(function (a, b) { return val(a) - val(b); });
    var best = can[0], big = best.k.t === 'quad' || best.k.t === 'dstraight' || tlRank(best.k.hi) === 12;
    if (big && !danger && h.length > 5 && tlRank(cur.hi) < 10) return null; // chưa cần ra heo / bom
    return best.c;
  }

// ===== 8/12: TIẾN LÊN 4 NGƯỜI (online) — chơi vui, KHÔNG cược, KHÔNG thưởng điểm → không có đường chuyển Ultra.
// Bàn lưu ở D1 (env.DB). Trạm chia bài + kiểm từng nước; người chơi chỉ thấy bài của mình. Ghế trống / rớt mạng / quá giờ → máy đánh thay.
const TL_TURN = 30e3, TL_BOT = 900, TL_IDLE = 45e3;
let tlReady = false;
async function tlDb(env) {
  if (!env.DB) throw new Error('Trạm chưa gắn cơ sở dữ liệu D1 (DB).');
  if (!tlReady) { await env.DB.batch([
    env.DB.prepare('CREATE TABLE IF NOT EXISTS tl_room (id TEXT PRIMARY KEY, code TEXT, pub INTEGER, st TEXT, data TEXT, ver INTEGER, upd INTEGER)'),
    env.DB.prepare('CREATE INDEX IF NOT EXISTS tl_room_code ON tl_room(code)'),
    env.DB.prepare('CREATE TABLE IF NOT EXISTS tl_on (sid TEXT PRIMARY KEY, name TEXT, at INTEGER, room TEXT)'),
    env.DB.prepare('CREATE TABLE IF NOT EXISTS tl_inv (id INTEGER PRIMARY KEY AUTOINCREMENT, to_sid TEXT, from_name TEXT, code TEXT, at INTEGER)')]); tlReady = true; }
  return env.DB;
}
async function tlGet(db, id) { const r = await db.prepare('SELECT data, ver FROM tl_room WHERE id = ?').bind(id).first(); if (!r) return null; const R = JSON.parse(r.data); R.__v = r.ver; return R; }
async function tlPut(db, R, isNew) {
  const v = R.__v; delete R.__v; const data = JSON.stringify(R), now = Date.now();
  if (isNew) { await db.prepare('INSERT INTO tl_room (id, code, pub, st, data, ver, upd) VALUES (?, ?, ?, ?, ?, 1, ?)').bind(R.id, R.code, R.pub ? 1 : 0, R.st, data, now).run(); R.__v = 1; return true; }
  const res = await db.prepare('UPDATE tl_room SET data = ?, st = ?, ver = ver + 1, upd = ? WHERE id = ? AND ver = ?').bind(data, R.st, now, R.id, v).run();
  R.__v = v + 1; return !!(res.meta && res.meta.changes === 1);
}
function tlNewRoom(pub, me, name) { const rn = () => Math.floor(gRnd() * 36 ** 6).toString(36).toUpperCase().padStart(6, '0'); return { id: Date.now().toString(36) + rn(), code: rn().replace(/[O0]/g, '8').slice(0, 6), pub: !!pub, host: me, st: 'wait', seats: [{ sid: me, name, at: Date.now() }, null, null, null], first: true, starter: -1, created: Date.now(), log: [] }; }
function tlDeal(R) {
  const D = [...Array(52).keys()]; for (let i = 51; i > 0; i--) { const j = Math.floor(gRnd() * (i + 1)); [D[i], D[j]] = [D[j], D[i]]; }
  for (let k = 0; k < 4; k++) if (!R.seats[k]) R.seats[k] = { sid: null, name: 'Máy ' + (k + 1), bot: true };
  R.hands = [0, 1, 2, 3].map((k) => D.slice(k * 13, k * 13 + 13).sort((a, b) => a - b));
  Object.assign(R, { st: 'play', cur: null, last: -1, passed: {}, fin: [], log: [], round: (R.round || 0) + 1, white: '' });
  for (let w = 0; w < 4; w++) { const t = tlWhite(R.hands[w]); if (t) { R.fin = [w]; R.white = R.seats[w].name + ' tới trắng (' + t + ')'; return tlEnd(R); } }
  if (R.first || R.starter < 0) { R.turn = R.hands.findIndex((h) => h.includes(0)); R.must = 0; } else { R.turn = R.starter; R.must = null; }
  R.first = false; tlArm(R);
}
function tlCtl(R, i) { const s = R.seats[i]; return !s || s.bot || s.auto || (s.sid && Date.now() - (s.at || 0) > TL_IDLE) ? 'bot' : 'human'; }
function tlArm(R) { R.deadline = Date.now() + (tlCtl(R, R.turn) === 'bot' ? TL_BOT : TL_TURN); }
const tlActive = (R) => [0, 1, 2, 3].filter((i) => !R.fin.includes(i));
function tlNext(R, i) { for (let k = 1; k <= 4; k++) { const j = (i + k) % 4; if (!R.fin.includes(j)) return j; } return -1; }
function tlEnd(R) { R.st = 'end'; for (const i of tlActive(R).sort((a, b) => R.hands[a].length - R.hands[b].length)) R.fin.push(i); R.starter = R.fin[0]; R.endAt = Date.now(); R.deadline = 0; R.stats = R.stats || {}; R.fin.forEach((i, r) => { const s = R.seats[i]; if (s && s.sid) { const o = R.stats[s.sid] = R.stats[s.sid] || [0, 0, 0, 0]; o[r]++; } }); }
function tlAfter(R) { // chuyển lượt
  let t = tlNext(R, R.turn);
  while (true) {
    if (t === R.last || (R.cur && tlActive(R).filter((x) => x !== R.last && !R.passed[x]).length === 0)) { const lead = R.fin.includes(R.last) ? tlNext(R, R.last) : R.last; R.cur = null; R.passed = {}; R.turn = lead; break; }
    if (!R.passed[t]) { R.turn = t; break; }
    t = tlNext(R, t);
  }
  tlArm(R);
}
function tlDo(R, i, c) { // c = null → bỏ lượt
  if (c) { c = c.slice().sort((a, b) => a - b); R.hands[i] = R.hands[i].filter((v) => !c.includes(v)); R.cur = { c, k: tlKind(c) }; R.last = i; R.must = null; R.log.push({ i, c }); if (!R.hands[i].length) { R.fin.push(i); if (R.fin.length >= 3) return tlEnd(R); } }
  else { R.passed[i] = true; R.log.push({ i, c: null }); }
  if (R.log.length > 12) R.log = R.log.slice(-12);
  tlAfter(R);
}
function tlTick(R) { // máy / quá giờ đánh thay (gọi mỗi lần có người hỏi trạng thái)
  let n = 0, ch = false;
  while (R.st === 'play' && Date.now() >= R.deadline && n++ < 12) {
    const i = R.turn, danger = tlActive(R).some((x) => x !== i && R.hands[x].length <= 3);
    if (tlCtl(R, i) === 'human') { const s = R.seats[i]; s.miss = (s.miss || 0) + 1; if (s.miss >= 2) s.auto = true; }
    const c = tlBot(R.hands[i], R.cur ? R.cur.k : null, R.must, danger);
    if (!c && !R.cur) { tlDo(R, i, [R.hands[i][0]]); } else tlDo(R, i, c);
    ch = true; if (R.st === 'play' && tlCtl(R, R.turn) === 'bot') R.deadline = Math.max(R.deadline, Date.now() + TL_BOT); if (R.st === 'play' && tlCtl(R, R.turn) === 'human') break;
  }
  return ch;
}
function tlView(R, me) {
  const my = R.seats.findIndex((s) => s && s.sid === me);
  return { id: R.id, code: R.code, pub: R.pub, st: R.st, host: R.host === me, me: my, round: R.round || 0,
    seats: R.seats.map((s, i) => s ? { name: s.name, bot: !!s.bot, auto: !!s.auto && !s.bot, off: !!(s.sid && Date.now() - (s.at || 0) > TL_IDLE), n: R.hands ? R.hands[i].length : 0, fin: R.fin ? R.fin.indexOf(i) : -1, passed: !!(R.passed && R.passed[i]) } : null),
    hand: my >= 0 && R.hands ? R.hands[my] : [], cur: R.cur || null, last: R.last, turn: R.turn, must: R.must, left: R.deadline ? Math.max(0, R.deadline - Date.now()) : 0,
    log: (R.log || []).slice(-6), white: R.white || '', stats: R.stats && R.stats[me] || [0, 0, 0, 0], now: Date.now() };
}
async function tlLoadMod(db, id, fn) { // đọc → sửa → ghi (thử lại khi đụng nhau)
  for (let k = 0; k < 4; k++) { const R = await tlGet(db, id); if (!R) return null; const res = fn(R); if (res === false) return R; if (await tlPut(db, R)) return R; }
  throw new Error('Bàn đang bận, thử lại.');
}
async function tlOn(db, sid, name, room) { await db.prepare('INSERT INTO tl_on (sid, name, at, room) VALUES (?, ?, ?, ?) ON CONFLICT(sid) DO UPDATE SET name = excluded.name, at = excluded.at, room = excluded.room').bind(sid, name, Date.now(), room || '').run(); }
async function tlApi(env, pl, b) {
  const db = await tlDb(env), sid = String(pl.s), op = String(b.op || 'state'), name = await gName(env, sid);
  const seatOf = (R) => R.seats.findIndex((s) => s && s.sid === sid);
  if (op === 'lobby') { // ai đang mở Tiến lên + lời mời gửi tới mình
    const w = throttle('tlo:' + sid, 15e3); if (!w) await tlOn(db, sid, name, String(b.room || ''));
    const on = await db.prepare('SELECT sid, name, room FROM tl_on WHERE at > ? ORDER BY at DESC LIMIT 40').bind(Date.now() - 90e3).all();
    const inv = await db.prepare('SELECT id, from_name, code, at FROM tl_inv WHERE to_sid = ? AND at > ? ORDER BY id DESC LIMIT 5').bind(sid, Date.now() - 120e3).all();
    return [{ ok: true, online: (on.results || []).filter((x) => x.sid !== sid).map((x) => ({ sid: x.sid, name: x.name, busy: !!x.room })), inv: inv.results || [] }, 200];
  }
  if (op === 'invite') {
    const to = String(b.to || ''), id = String(b.id || ''); if (!/^7656119\d{10}$/.test(to)) return [{ ok: false, message: 'Người chơi không hợp lệ.' }, 400];
    const w = throttle('tli:' + sid + to, 10e3); if (w) return [{ ok: false, message: 'Vừa mời rồi — chờ chút.' }, 429];
    const R = await tlGet(db, id); if (!R || seatOf(R) < 0) return [{ ok: false, message: 'Bạn chưa ở trong bàn nào.' }, 400];
    if (R.st !== 'wait') return [{ ok: false, message: 'Bàn đang chơi — mời ở ván sau.' }, 400];
    await db.prepare('INSERT INTO tl_inv (to_sid, from_name, code, at) VALUES (?, ?, ?, ?)').bind(to, name, R.code, Date.now()).run();
    return [{ ok: true, message: 'Đã gửi lời mời.' }, 200];
  }
  if (op === 'create' || op === 'quick') {
    if (op === 'quick') { const rows = await db.prepare("SELECT id FROM tl_room WHERE pub = 1 AND st = 'wait' AND upd > ? ORDER BY upd DESC LIMIT 5").bind(Date.now() - 60e3).all();
      for (const r of rows.results || []) { const R = await tlLoadMod(db, r.id, (R) => { if (R.st !== 'wait' || seatOf(R) >= 0) return false; const k = R.seats.findIndex((s) => !s); if (k < 0) return false; R.seats[k] = { sid, name, at: Date.now() }; }); if (R && seatOf(R) >= 0) { await tlOn(db, sid, name, R.id); return [{ ok: true, room: tlView(R, sid) }, 200]; } } }
    const R = tlNewRoom(op === 'quick', sid, name); await tlPut(db, R, true); await tlOn(db, sid, name, R.id);
    if (Math.random() < 0.05) { try { await db.prepare('DELETE FROM tl_room WHERE upd < ?').bind(Date.now() - 3 * 3600e3).run(); await db.prepare('DELETE FROM tl_inv WHERE at < ?').bind(Date.now() - 3600e3).run(); } catch (e) {} }
    return [{ ok: true, room: tlView(R, sid) }, 200];
  }
  if (op === 'join') {
    const code = String(b.code || '').toUpperCase().replace(/[^A-Z0-9]/g, '').slice(0, 6); const r = await db.prepare('SELECT id FROM tl_room WHERE code = ? ORDER BY upd DESC LIMIT 1').bind(code).first();
    if (!r) return [{ ok: false, message: 'Không thấy bàn có mã ' + code + '.' }, 404];
    let full = false; const R = await tlLoadMod(db, r.id, (R) => { if (seatOf(R) >= 0) return false; const k = R.seats.findIndex((s) => !s || (R.st !== 'play' && s.bot)); if (k < 0 || R.st === 'play') { full = true; return false; } R.seats[k] = { sid, name, at: Date.now() }; });
    if (!R || (full && seatOf(R) < 0)) return [{ ok: false, message: R && R.st === 'play' ? 'Bàn đang chơi — chờ hết ván rồi vào.' : 'Bàn đã đủ 4 người.' }, 409];
    await tlOn(db, sid, name, R.id); return [{ ok: true, room: tlView(R, sid) }, 200];
  }
  const id = String(b.id || ''); if (!id) return [{ ok: false, message: 'Thiếu mã bàn.' }, 400];
  if (op === 'leave') { await tlLoadMod(db, id, (R) => { const k = seatOf(R); if (k < 0) return false; if (R.st === 'play') { R.seats[k] = Object.assign({}, R.seats[k], { sid: null, bot: true, name: R.seats[k].name + ' (máy)' }); } else R.seats[k] = null; if (R.host === sid) { const h = R.seats.find((s) => s && s.sid); R.host = h ? h.sid : ''; } }); await tlOn(db, sid, name, ''); return [{ ok: true }, 200]; }
  let err = '';
  const R = await tlLoadMod(db, id, (R) => {
    const k = seatOf(R); if (k < 0) { err = 'Bạn không ở bàn này.'; return false; }
    const s = R.seats[k]; const seen = Date.now() - (s.at || 0) > 5e3; s.at = Date.now();
    if (op === 'start') { if (R.host !== sid) { err = 'Chỉ chủ bàn được bắt đầu.'; return false; } if (R.st === 'play') return false; tlDeal(R); return; }
    if (op === 'play' || op === 'pass') {
      if (R.st !== 'play' || R.turn !== k) { err = 'Chưa tới lượt bạn.'; return false; }
      s.miss = 0; s.auto = false;
      if (op === 'pass') { if (!R.cur) { err = 'Bạn đang được đánh tự do — phải đánh.'; return false; } tlDo(R, k, null); return; }
      const c = (Array.isArray(b.cards) ? b.cards : []).map(Number).filter((v) => Number.isInteger(v) && v >= 0 && v < 52); const set = new Set(c);
      if (!c.length || set.size !== c.length || !c.every((v) => R.hands[k].includes(v))) { err = 'Lá bài không hợp lệ.'; return false; }
      const kd = tlKind(c.slice().sort((a, b) => a - b)); if (!kd) { err = 'Các lá đã chọn không thành bộ hợp lệ.'; return false; }
      if (R.must === 0 && !c.includes(0)) { err = 'Ván đầu phải đánh kèm 3♠.'; return false; }
      if (R.cur && !tlBeats(kd, R.cur.k)) { err = 'Bộ này không chặn được bài trên bàn.'; return false; }
      tlDo(R, k, c); return;
    }
    if (op === 'auto') { s.auto = !!b.on; return; }
    // state: cập nhật "còn online" ít nhất 5 giây/lần + cho máy / quá giờ đánh
    const t = tlTick(R); if (!t && !seen) return false;
  });
  if (!R) return [{ ok: false, code: 'gone', message: 'Bàn không còn.' }, 404];
  if (err) return [{ ok: false, message: err, room: tlView(R, sid) }, 200];
  return [{ ok: true, room: tlView(R, sid) }, 200];
}

let appDl = { u: '', at: 0 };
const APP_LAUNCHER = 'https://vietnamultra.com/downloads/VietNamUltraLauncher-Setup-0.5.37-145.exe';
const HOME_PAGE = "<!DOCTYPE html><html lang=\"vi\"><head><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width,initial-scale=1\"><title>Viet Nam Ultra · Server The Isle Evrima Việt Nam</title><link rel=\"icon\" href=\"/favicon.ico\" sizes=\"16x16 32x32 48x48\"><link rel=\"apple-touch-icon\" href=\"/apple-touch-icon.png\"><meta name=\"description\" content=\"Viet Nam Ultra - server The Isle Evrima cho người Việt. Free Dino, X5 Growth, tự động nuôi, đột biến, skin.\"><link href=\"https://fonts.googleapis.com/css2?family=Oswald:wght@500;700&family=Montserrat:wght@400;600;700&display=swap\" rel=\"stylesheet\"><style>:root{--bg:radial-gradient(ellipse at 80% 0%,#3a1a6a 0%,#0d0716 60%);--tx:#e8dcfb;--mu:#c3b2e0;--h:#fff;--ac:#ffd45e;--ln:rgba(155,92,255,.55);--card:linear-gradient(180deg,rgba(40,18,72,.85),rgba(16,8,28,.92));--btn:linear-gradient(90deg,#6d28d9,#8b5cf6);--btx:#fff;--hb:rgba(0,0,0,.35)}*,*::before,*::after{box-sizing:border-box;border-radius:0!important}html,body{margin:0;height:100%;overflow:hidden}\nbody{font:15px/1.45 Montserrat,Segoe UI,sans-serif;background:var(--bg);color:var(--tx)}a{text-decoration:none;cursor:pointer}\n.logo{font:700 28px Oswald,sans-serif;letter-spacing:.12em;color:var(--h)}.logo em{font-style:normal;color:var(--ac)}\nnav{display:flex;gap:4px}nav a{padding:9px 16px;color:var(--mu);font:600 14px Montserrat;border:1px solid transparent}nav a.on{color:var(--h);border-color:var(--ac)}\n.b{display:inline-flex;align-items:center;justify-content:center;gap:8px;padding:16px 26px;font:700 17px Oswald,sans-serif;letter-spacing:.1em;border:1px solid var(--ac)}\n.b1{background:var(--btn);color:var(--btx)}.b2{color:var(--ac);background:rgba(0,0,0,.25)}.b3{background:#5865f2;border-color:#5865f2;color:#fff}\n.k{font:700 13px Montserrat;letter-spacing:.3em;color:var(--ac);text-transform:uppercase}\nh2{font:700 84px/1 Oswald,sans-serif;letter-spacing:.05em;text-transform:uppercase;color:var(--h);margin:10px 0 14px}\np.sub{font-size:18px;color:var(--mu);margin:0 0 24px;max-width:720px}\n.st{display:flex;gap:36px}.st b{display:block;font:700 32px Oswald,sans-serif;color:var(--h)}.st span{font-size:12.5px;color:var(--mu)}\n.f{display:flex;gap:12px;padding:16px;border:1px solid var(--ln);background:var(--card)}.f i{font-style:normal;font-size:26px}.f b{display:block;color:var(--h)}.f span{color:var(--mu);font-size:13px}\n.live{display:inline-flex;align-items:center;gap:10px;padding:8px 14px;border:1px solid var(--ln);background:rgba(0,0,0,.35);font:600 13px Montserrat;letter-spacing:.12em;color:var(--mu)}.live b{color:var(--h);font-size:16px}\n.dot{width:10px;height:10px;background:#3ddc84;box-shadow:0 0 10px #3ddc84}\n.img{background:center/cover;position:relative}\n#app{height:100vh;display:flex;flex-direction:column}\n\n.hd{display:flex;align-items:center;justify-content:space-between;padding:14px 36px;border-bottom:1px solid var(--ln);background:var(--hb)}.w{height:100%;display:grid;grid-template-rows:auto auto 1fr auto}.intro{text-align:center;padding:26px 0 18px}h2{font-size:76px;margin:6px 0}.intro p.sub{margin:0 auto}.doors{display:grid;grid-template-columns:repeat(3,1fr);gap:18px;padding:0 36px}.d{position:relative;border:1px solid var(--ln);display:flex;flex-direction:column;justify-content:flex-end;padding:30px;overflow:hidden}.d .img{position:absolute;inset:-20px;filter:blur(7px) brightness(.55)}.d::after{content:\"\";position:absolute;inset:0;background:linear-gradient(0deg,rgba(13,7,22,.97) 30%,transparent)}.d>*:not(.img){position:relative;z-index:1}.d h3{font:700 40px Oswald;letter-spacing:.08em;color:var(--h);margin:0 0 6px}.d p{color:var(--mu);margin:0 0 18px;font-size:16px}.d .n{font:700 70px Oswald;color:var(--ac);opacity:.9}.foot{display:flex;flex-direction:column;align-items:center;gap:10px;padding:14px 0 6px}.lg{margin:0;padding:0 36px 14px;text-align:center;font-size:12.5px;color:#a993c9}.lg b{color:#fff}.w{height:100vh;grid-template-rows:auto 1fr auto auto!important}.intro{padding-top:40px!important}.intro p.sub{white-space:nowrap;max-width:none!important;display:block;width:fit-content;margin:4px auto 0!important}.intro h2{display:block;width:fit-content;margin:6px auto 0!important}.d{background:#0d0916}.d .img{inset:0 0 24% 0!important;background-size:cover!important;background-position:center top!important;filter:none!important}.d::after{background:linear-gradient(0deg,#0d0916 26%,rgba(13,9,22,.75) 40%,rgba(13,9,22,.2) 56%,transparent 66%)!important}.d{transition:border-color .2s}.d:hover{border-color:var(--ac)}.doors .d{transition:border-color .2s,box-shadow .25s}.doors .d:hover{z-index:3;box-shadow:0 18px 50px rgba(0,0,0,.6)}.d>ul.more{list-style:none;margin:0;padding:0;max-height:0;opacity:0;overflow:hidden;transition:max-height .4s ease,opacity .3s ease,margin .3s}.d:hover>ul.more{max-height:220px;opacity:1;margin:0 0 16px}.more li{position:relative;padding:3px 0 3px 18px;color:#e8dcfb;font-size:15px}.more li::before{content:attr(data-x);position:absolute;left:0;top:11px;width:8px;height:8px;background:var(--ac)}.d:nth-child(1) .more li::before{background:#c58bff}.d:nth-child(3) .more li::before{background:#8c96ff}@media(max-width:900px){.d>ul.more{max-height:none;opacity:1;margin:0 0 14px}.doors:hover .d{filter:none;transform:none}}.d>.tg{position:absolute!important;inset:0;z-index:0;background:radial-gradient(ellipse at 15% 12%,rgba(155,92,255,.35),transparent 50%);mix-blend-mode:screen;pointer-events:none}.d>.dlp{position:absolute!important;top:6%;left:6%;z-index:1;width:46%;min-width:210px;padding:14px 16px;background:rgba(10,8,18,.78);border:1px solid rgba(197,139,255,.6);box-shadow:0 8px 28px rgba(0,0,0,.5);backdrop-filter:blur(3px)}.hp{color:#c58bff}.rp{background:#c58bff;box-shadow:0 0 8px #c58bff}.fi{display:flex;justify-content:space-between;font:600 13px Montserrat;color:#e8dcfb;margin:8px 0 5px}.pb{display:block;height:9px;background:rgba(255,255,255,.1)}.pb u{display:block;height:100%;width:0;background:linear-gradient(90deg,#9b5cff,#c58bff);animation:dl 4s var(--d) ease-in-out infinite}@keyframes dl{0%{width:0}60%,90%{width:100%}100%{width:100%;opacity:.4}}.ok{margin-top:10px;font:700 12px Montserrat;color:#3ddc84;letter-spacing:.06em;animation:bd 2s infinite}.abd.tb span{background:#7c3aed;border-color:#b794ff;color:#fff}.d:nth-child(1){border-color:rgba(155,92,255,.75)}.d>.ag{position:absolute!important;inset:0;z-index:0;background:radial-gradient(ellipse at 85% 12%,rgba(255,212,94,.28),transparent 50%);mix-blend-mode:screen;pointer-events:none}.d>.hud{position:absolute!important;top:6%;right:6%;z-index:1;width:46%;min-width:210px;padding:14px 16px;background:rgba(10,8,18,.78);border:1px solid rgba(255,212,94,.55);box-shadow:0 8px 28px rgba(0,0,0,.5);backdrop-filter:blur(3px)}.ht2{display:flex;align-items:center;gap:8px;font:700 13px Montserrat;letter-spacing:.14em;color:#ffd45e;margin-bottom:10px}.rec{width:9px;height:9px;background:#3ddc84;box-shadow:0 0 8px #3ddc84;animation:bd 1.4s infinite}.br{display:grid;grid-template-columns:78px 1fr;align-items:center;gap:8px;margin:7px 0;font:600 13px Montserrat;color:#e8dcfb}.br em{display:block;height:9px;background:rgba(255,255,255,.1)}.br u{display:block;height:100%;width:0;background:linear-gradient(90deg,#3ddc84,#ffd45e);animation:fl 3.6s var(--d) ease-in-out infinite}@keyframes fl{0%{width:15%}55%,85%{width:var(--w)}100%{width:15%}}.abd{position:relative;z-index:1;display:flex;gap:8px;margin-bottom:10px;flex-wrap:wrap}.abd span{padding:7px 12px;background:#ffd45e;color:#1a0f00;font:700 14px Montserrat;border:1px solid #ffe9a6;box-shadow:0 2px 10px rgba(0,0,0,.5)}.d:nth-child(2){border-color:rgba(255,212,94,.6)}.d:nth-child(3){border-color:rgba(88,101,242,.8)}.d:nth-child(3):hover{border-color:#8c96ff}.d>.dcg{position:absolute!important;inset:0;z-index:0;background:radial-gradient(ellipse at 80% 15%,rgba(88,101,242,.4),transparent 50%),linear-gradient(180deg,rgba(88,101,242,.12),transparent 55%);mix-blend-mode:screen;pointer-events:none}.d:nth-child(3) .img{filter:saturate(.75) brightness(.85)!important}.d>.bl{position:absolute!important;inset:0 0 24% 0;z-index:0;background:#5865f2;mix-blend-mode:color;opacity:.28;pointer-events:none}.d>.bn{position:absolute!important;top:8%;left:8%;z-index:1;display:flex;gap:34px}.bn b{display:block;font:800 64px/1 Montserrat;color:#fff;text-shadow:0 2px 14px rgba(0,0,0,.7)}.bn span{text-shadow:0 1px 8px rgba(0,0,0,.9)}.bn span{display:block;margin-top:4px;color:#e0e3ff;font:700 14px Montserrat;letter-spacing:.08em;text-transform:uppercase}.d:nth-child(3)::after{background:linear-gradient(0deg,#0d0916 26%,rgba(88,101,242,.35) 50%,transparent 70%)!important}.d p{min-height:2.9em}.dot{display:inline-block;width:9px;height:9px;background:#3ddc84;box-shadow:0 0 8px #3ddc84;margin-right:6px}@media(max-width:900px){html,body{overflow:auto;height:auto}.w{height:auto!important}.doors{grid-template-columns:1fr!important;padding:0 14px!important}.d{min-height:300px}.hd{flex-direction:column;gap:10px;padding:12px}h2{font-size:46px!important}nav a{padding:6px 8px;font-size:13px}.st{flex-wrap:wrap;gap:18px!important;justify-content:center}}.b.off{cursor:default;opacity:.55;pointer-events:none}.lng{position:fixed;top:14px;right:16px;z-index:50;display:flex;border:1px solid var(--ln,rgba(155,92,255,.55));background:rgba(0,0,0,.45)}.lng a{padding:6px 11px;font:700 12px Montserrat,Segoe UI,sans-serif;letter-spacing:.12em;color:#c3b2e0;text-decoration:none}.lng a.on{background:#ffd45e;color:#1a0f00}</style></head><body><div class=\"lng\"><a href=\"/?lang=vi\" class=\"on\">VI</a><a href=\"/?lang=en\">EN</a></div><div class=\"w\"><div class=\"intro\"><div class=\"k\">The Isle Evrima · Server Việt Nam</div><h2>Viet Nam Ultra</h2><p class=\"sub\">Server The Isle Evrima của người Việt — Free Dino, X5 Growth, tự động nuôi, đột biến, skin và cộng đồng sôi động.</p></div><div class=\"doors\"><div class=\"d\"><div class=\"img\" style=\"background-image:url(/ds/h1-tai.jpg)\"></div><div class=\"tg\"></div><div class=\"abd tb\"><span>🪟 Windows 10/11</span><span>🆓 Miễn phí</span><span>🔄 Tự cập nhật</span><span>🛡 Không hỏi mật khẩu</span></div><div class=\"n\">01</div><h3>TẢI APP</h3><p>Overlay Vietnam Ultra: xem thông tin khủng long ngay trong game.</p><ul class=\"more\"><li>Vào server: tìm “Viet Nam Ultra” trong danh sách server của game</li><li>Overlay: thông tin khủng long, kho, đột biến, skin</li><li>Chạy trên Windows 10/11 · miễn phí · tự cập nhật</li><li>Trong game nhấn TAB để mở app</li></ul><a class=\"b b1\" href=\"https://github.com/cokhigialai-pixel/vnut-auto-nuoi/raw/main/release/VNUT-AutoNuoi.exe\" rel=\"noopener\" download>TẢI LAUNCHER ➜</a></div><div class=\"d\"><div class=\"img\" style=\"background-image:url(/ds/h1-auto.jpg)\"></div><div class=\"ag\"></div><div class=\"hud\"><div class=\"ht2\"><i class=\"rec\"></i>ĐANG TỰ NUÔI</div><div class=\"br\"><span>🍖 Đói</span><em><u style=\"--w:92%;--d:0s\"></u></em></div><div class=\"br\"><span>💧 Khát</span><em><u style=\"--w:88%;--d:.6s\"></u></em></div><div class=\"br\"><span>❤️ Máu</span><em><u style=\"--w:100%;--d:1.2s\"></u></em></div><div class=\"br\"><span>📈 Lớn</span><em><u style=\"--w:74%;--d:1.8s\"></u></em></div></div><div class=\"abd\"><span>⚡ Tự ăn</span><span>💧 Tự uống</span><span>❤️ Tự hồi máu</span></div><div class=\"n\">02</div><h3>TỰ ĐỘNG NUÔI</h3><p>Treo máy, khủng long tự ăn uống và hồi máu khi bạn AFK.</p><ul class=\"more\"><li>Tự ăn, tự uống, tự hồi máu khi bạn treo máy</li><li>Theo dõi đói, khát, máu ngay trong game</li><li>Gara cất và lấy khủng long bất cứ lúc nào</li><li>Mở khóa đầy đủ bằng gói thành viên</li></ul><div class=\"b b2 off\">CÓ SẴN TRONG LAUNCHER</div></div><div class=\"d\"><div class=\"img\" style=\"background-image:url(/ds/h1-dc.jpg)\"></div><div class=\"bl\"></div><div class=\"bn\"><div><b id=\"dco\">—</b><span>đang online</span></div><div><b id=\"dcm\">—</b><span>thành viên</span></div></div><div class=\"n\">03</div><h3>DISCORD</h3><p>Tham gia cộng đồng, nhận hỗ trợ và tin tức mới nhất.</p><ul class=\"more\"><li>Được hỗ trợ nhanh khi gặp lỗi</li><li>Tin tức, cập nhật và sự kiện của server</li><li>Nhận quà và mã thưởng</li><li>Giao lưu với người chơi Việt Nam</li></ul><a class=\"b b3\" href=\"https://discord.gg/auMvsVyMjf\" target=\"_blank\" rel=\"noopener\">💬 THAM GIA</a></div></div><div class=\"foot\"><div class=\"st\"><div><b id=\"on\">—</b><span>đang online</span></div><div><b id=\"mx\">999</b><span>người tối đa</span></div><div><b>X5</b><span>tốc độ lớn</span></div><div><b>24/7</b><span>máy chủ Việt Nam</span></div></div><p class=\"lg\">Viet Nam Ultra là cộng đồng người chơi The Isle Evrima tại Việt Nam, không liên kết với nhà phát hành Afterthought. Chúng tôi <b>không bao giờ</b> hỏi mật khẩu Steam hay thông tin thanh toán trên trang này. Liên hệ: Discord Viet Nam Ultra.</p></div><script>function subfit(){var h=document.querySelector(\".intro h2\"),p=document.querySelector(\".intro p.sub\");if(!h||!p)return;p.style.fontSize=\"18px\";var r=h.getBoundingClientRect().width/p.getBoundingClientRect().width;p.style.fontSize=(18*r)+\"px\";if(innerWidth<900){p.style.whiteSpace=\"normal\";p.style.fontSize=\"\"}else p.style.whiteSpace=\"nowrap\"}function fit(){subfit();var W=document.querySelector(\".w\");if(innerWidth<900){W.style.zoom=\"\";W.style.width=\"\";W.style.height=\"\";return}var z=1;for(var i=0;i<4;i++){W.style.zoom=z;W.style.width=(innerWidth/z)+\"px\";W.style.height=(innerHeight/z)+\"px\";var D=document.querySelector(\".doors\");var need=D.scrollHeight;if(D.clientHeight>=250/z*z)break;z=Math.max(.5,z*.9)}}addEventListener(\"load\",fit);if(document.fonts)document.fonts.ready.then(fit);addEventListener(\"resize\",fit);function ol(){fetch(\"/v1/online\",{cache:\"no-store\"}).then(function(r){return r.json()}).then(function(j){if(j&&j.ok){document.getElementById(\"on\").innerHTML='<i class=\"dot\"></i>'+j.n;}}).catch(function(){})}ol();setInterval(ol,60000);fetch(\"/v1/dcinfo\").then(function(r){return r.json()}).then(function(j){if(j&&j.ok){document.getElementById(\"dcm\").textContent=j.m.toLocaleString(\"vi-VN\");document.getElementById(\"dco\").textContent=j.o.toLocaleString(\"vi-VN\")}if(j&&j.ok){var e=function(t){return String(t).replace(/[&<>]/g,function(c){return {\"&\":\"&amp;\",\"<\":\"&lt;\",\">\":\"&gt;\"}[c]})};}}).catch(function(){});</script></body></html>"; // 9/12: trang chủ vietnamultra.cloud (ô Discord nhạt bớt cho đều 3 ô) · 13/12: icon tab (chữ V lục giác như icon app); bỏ phóng to / làm tối ô khi rê chuột (chữ, nút bị nhoè); nhãn + nút TẢI LAUNCHER đặc, rõ chữ hơn
const HOME_PAGE_EN = "<!DOCTYPE html><html lang=\"en\"><head><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width,initial-scale=1\"><title>Viet Nam Ultra · Vietnamese The Isle Evrima server</title><link rel=\"icon\" href=\"/favicon.ico\" sizes=\"16x16 32x32 48x48\"><link rel=\"apple-touch-icon\" href=\"/apple-touch-icon.png\"><meta name=\"description\" content=\"Viet Nam Ultra - The Isle Evrima server from Vietnam. Free Dino, X5 Growth, Auto-Grow, mutations, skins.\"><link href=\"https://fonts.googleapis.com/css2?family=Oswald:wght@500;700&family=Montserrat:wght@400;600;700&display=swap\" rel=\"stylesheet\"><style>:root{--bg:radial-gradient(ellipse at 80% 0%,#3a1a6a 0%,#0d0716 60%);--tx:#e8dcfb;--mu:#c3b2e0;--h:#fff;--ac:#ffd45e;--ln:rgba(155,92,255,.55);--card:linear-gradient(180deg,rgba(40,18,72,.85),rgba(16,8,28,.92));--btn:linear-gradient(90deg,#6d28d9,#8b5cf6);--btx:#fff;--hb:rgba(0,0,0,.35)}*,*::before,*::after{box-sizing:border-box;border-radius:0!important}html,body{margin:0;height:100%;overflow:hidden}\nbody{font:15px/1.45 Montserrat,Segoe UI,sans-serif;background:var(--bg);color:var(--tx)}a{text-decoration:none;cursor:pointer}\n.logo{font:700 28px Oswald,sans-serif;letter-spacing:.12em;color:var(--h)}.logo em{font-style:normal;color:var(--ac)}\nnav{display:flex;gap:4px}nav a{padding:9px 16px;color:var(--mu);font:600 14px Montserrat;border:1px solid transparent}nav a.on{color:var(--h);border-color:var(--ac)}\n.b{display:inline-flex;align-items:center;justify-content:center;gap:8px;padding:16px 26px;font:700 17px Oswald,sans-serif;letter-spacing:.1em;border:1px solid var(--ac)}\n.b1{background:var(--btn);color:var(--btx)}.b2{color:var(--ac);background:rgba(0,0,0,.25)}.b3{background:#5865f2;border-color:#5865f2;color:#fff}\n.k{font:700 13px Montserrat;letter-spacing:.3em;color:var(--ac);text-transform:uppercase}\nh2{font:700 84px/1 Oswald,sans-serif;letter-spacing:.05em;text-transform:uppercase;color:var(--h);margin:10px 0 14px}\np.sub{font-size:18px;color:var(--mu);margin:0 0 24px;max-width:720px}\n.st{display:flex;gap:36px}.st b{display:block;font:700 32px Oswald,sans-serif;color:var(--h)}.st span{font-size:12.5px;color:var(--mu)}\n.f{display:flex;gap:12px;padding:16px;border:1px solid var(--ln);background:var(--card)}.f i{font-style:normal;font-size:26px}.f b{display:block;color:var(--h)}.f span{color:var(--mu);font-size:13px}\n.live{display:inline-flex;align-items:center;gap:10px;padding:8px 14px;border:1px solid var(--ln);background:rgba(0,0,0,.35);font:600 13px Montserrat;letter-spacing:.12em;color:var(--mu)}.live b{color:var(--h);font-size:16px}\n.dot{width:10px;height:10px;background:#3ddc84;box-shadow:0 0 10px #3ddc84}\n.img{background:center/cover;position:relative}\n#app{height:100vh;display:flex;flex-direction:column}\n\n.hd{display:flex;align-items:center;justify-content:space-between;padding:14px 36px;border-bottom:1px solid var(--ln);background:var(--hb)}.w{height:100%;display:grid;grid-template-rows:auto auto 1fr auto}.intro{text-align:center;padding:26px 0 18px}h2{font-size:76px;margin:6px 0}.intro p.sub{margin:0 auto}.doors{display:grid;grid-template-columns:repeat(3,1fr);gap:18px;padding:0 36px}.d{position:relative;border:1px solid var(--ln);display:flex;flex-direction:column;justify-content:flex-end;padding:30px;overflow:hidden}.d .img{position:absolute;inset:-20px;filter:blur(7px) brightness(.55)}.d::after{content:\"\";position:absolute;inset:0;background:linear-gradient(0deg,rgba(13,7,22,.97) 30%,transparent)}.d>*:not(.img){position:relative;z-index:1}.d h3{font:700 40px Oswald;letter-spacing:.08em;color:var(--h);margin:0 0 6px}.d p{color:var(--mu);margin:0 0 18px;font-size:16px}.d .n{font:700 70px Oswald;color:var(--ac);opacity:.9}.foot{display:flex;flex-direction:column;align-items:center;gap:10px;padding:14px 0 6px}.lg{margin:0;padding:0 36px 14px;text-align:center;font-size:12.5px;color:#a993c9}.lg b{color:#fff}.w{height:100vh;grid-template-rows:auto 1fr auto auto!important}.intro{padding-top:40px!important}.intro p.sub{white-space:nowrap;max-width:none!important;display:block;width:fit-content;margin:4px auto 0!important}.intro h2{display:block;width:fit-content;margin:6px auto 0!important}.d{background:#0d0916}.d .img{inset:0 0 24% 0!important;background-size:cover!important;background-position:center top!important;filter:none!important}.d::after{background:linear-gradient(0deg,#0d0916 26%,rgba(13,9,22,.75) 40%,rgba(13,9,22,.2) 56%,transparent 66%)!important}.d{transition:border-color .2s}.d:hover{border-color:var(--ac)}.doors .d{transition:border-color .2s,box-shadow .25s}.doors .d:hover{z-index:3;box-shadow:0 18px 50px rgba(0,0,0,.6)}.d>ul.more{list-style:none;margin:0;padding:0;max-height:0;opacity:0;overflow:hidden;transition:max-height .4s ease,opacity .3s ease,margin .3s}.d:hover>ul.more{max-height:220px;opacity:1;margin:0 0 16px}.more li{position:relative;padding:3px 0 3px 18px;color:#e8dcfb;font-size:15px}.more li::before{content:attr(data-x);position:absolute;left:0;top:11px;width:8px;height:8px;background:var(--ac)}.d:nth-child(1) .more li::before{background:#c58bff}.d:nth-child(3) .more li::before{background:#8c96ff}@media(max-width:900px){.d>ul.more{max-height:none;opacity:1;margin:0 0 14px}.doors:hover .d{filter:none;transform:none}}.d>.tg{position:absolute!important;inset:0;z-index:0;background:radial-gradient(ellipse at 15% 12%,rgba(155,92,255,.35),transparent 50%);mix-blend-mode:screen;pointer-events:none}.d>.dlp{position:absolute!important;top:6%;left:6%;z-index:1;width:46%;min-width:210px;padding:14px 16px;background:rgba(10,8,18,.78);border:1px solid rgba(197,139,255,.6);box-shadow:0 8px 28px rgba(0,0,0,.5);backdrop-filter:blur(3px)}.hp{color:#c58bff}.rp{background:#c58bff;box-shadow:0 0 8px #c58bff}.fi{display:flex;justify-content:space-between;font:600 13px Montserrat;color:#e8dcfb;margin:8px 0 5px}.pb{display:block;height:9px;background:rgba(255,255,255,.1)}.pb u{display:block;height:100%;width:0;background:linear-gradient(90deg,#9b5cff,#c58bff);animation:dl 4s var(--d) ease-in-out infinite}@keyframes dl{0%{width:0}60%,90%{width:100%}100%{width:100%;opacity:.4}}.ok{margin-top:10px;font:700 12px Montserrat;color:#3ddc84;letter-spacing:.06em;animation:bd 2s infinite}.abd.tb span{background:#7c3aed;border-color:#b794ff;color:#fff}.d:nth-child(1){border-color:rgba(155,92,255,.75)}.d>.ag{position:absolute!important;inset:0;z-index:0;background:radial-gradient(ellipse at 85% 12%,rgba(255,212,94,.28),transparent 50%);mix-blend-mode:screen;pointer-events:none}.d>.hud{position:absolute!important;top:6%;right:6%;z-index:1;width:46%;min-width:210px;padding:14px 16px;background:rgba(10,8,18,.78);border:1px solid rgba(255,212,94,.55);box-shadow:0 8px 28px rgba(0,0,0,.5);backdrop-filter:blur(3px)}.ht2{display:flex;align-items:center;gap:8px;font:700 13px Montserrat;letter-spacing:.14em;color:#ffd45e;margin-bottom:10px}.rec{width:9px;height:9px;background:#3ddc84;box-shadow:0 0 8px #3ddc84;animation:bd 1.4s infinite}.br{display:grid;grid-template-columns:78px 1fr;align-items:center;gap:8px;margin:7px 0;font:600 13px Montserrat;color:#e8dcfb}.br em{display:block;height:9px;background:rgba(255,255,255,.1)}.br u{display:block;height:100%;width:0;background:linear-gradient(90deg,#3ddc84,#ffd45e);animation:fl 3.6s var(--d) ease-in-out infinite}@keyframes fl{0%{width:15%}55%,85%{width:var(--w)}100%{width:15%}}.abd{position:relative;z-index:1;display:flex;gap:8px;margin-bottom:10px;flex-wrap:wrap}.abd span{padding:7px 12px;background:#ffd45e;color:#1a0f00;font:700 14px Montserrat;border:1px solid #ffe9a6;box-shadow:0 2px 10px rgba(0,0,0,.5)}.d:nth-child(2){border-color:rgba(255,212,94,.6)}.d:nth-child(3){border-color:rgba(88,101,242,.8)}.d:nth-child(3):hover{border-color:#8c96ff}.d>.dcg{position:absolute!important;inset:0;z-index:0;background:radial-gradient(ellipse at 80% 15%,rgba(88,101,242,.4),transparent 50%),linear-gradient(180deg,rgba(88,101,242,.12),transparent 55%);mix-blend-mode:screen;pointer-events:none}.d:nth-child(3) .img{filter:saturate(.75) brightness(.85)!important}.d>.bl{position:absolute!important;inset:0 0 24% 0;z-index:0;background:#5865f2;mix-blend-mode:color;opacity:.28;pointer-events:none}.d>.bn{position:absolute!important;top:8%;left:8%;z-index:1;display:flex;gap:34px}.bn b{display:block;font:800 64px/1 Montserrat;color:#fff;text-shadow:0 2px 14px rgba(0,0,0,.7)}.bn span{text-shadow:0 1px 8px rgba(0,0,0,.9)}.bn span{display:block;margin-top:4px;color:#e0e3ff;font:700 14px Montserrat;letter-spacing:.08em;text-transform:uppercase}.d:nth-child(3)::after{background:linear-gradient(0deg,#0d0916 26%,rgba(88,101,242,.35) 50%,transparent 70%)!important}.d p{min-height:2.9em}.dot{display:inline-block;width:9px;height:9px;background:#3ddc84;box-shadow:0 0 8px #3ddc84;margin-right:6px}@media(max-width:900px){html,body{overflow:auto;height:auto}.w{height:auto!important}.doors{grid-template-columns:1fr!important;padding:0 14px!important}.d{min-height:300px}.hd{flex-direction:column;gap:10px;padding:12px}h2{font-size:46px!important}nav a{padding:6px 8px;font-size:13px}.st{flex-wrap:wrap;gap:18px!important;justify-content:center}}.b.off{cursor:default;opacity:.55;pointer-events:none}.lng{position:fixed;top:14px;right:16px;z-index:50;display:flex;border:1px solid var(--ln,rgba(155,92,255,.55));background:rgba(0,0,0,.45)}.lng a{padding:6px 11px;font:700 12px Montserrat,Segoe UI,sans-serif;letter-spacing:.12em;color:#c3b2e0;text-decoration:none}.lng a.on{background:#ffd45e;color:#1a0f00}</style></head><body><div class=\"lng\"><a href=\"/?lang=vi\">VI</a><a href=\"/?lang=en\" class=\"on\">EN</a></div><div class=\"w\"><div class=\"intro\"><div class=\"k\">The Isle Evrima · Vietnam server</div><h2>Viet Nam Ultra</h2><p class=\"sub\">The Isle Evrima server from Vietnam — Free Dino, X5 Growth, Auto-Grow, mutations, skins and a lively community.</p></div><div class=\"doors\"><div class=\"d\"><div class=\"img\" style=\"background-image:url(/ds/h1-tai.jpg)\"></div><div class=\"tg\"></div><div class=\"abd tb\"><span>🪟 Windows 10/11</span><span>🆓 Free</span><span>🔄 Auto-updates</span><span>🛡 Never asks for passwords</span></div><div class=\"n\">01</div><h3>GET THE APP</h3><p>Overlay Vietnam Ultra: see your dino info right inside the game.</p><ul class=\"more\"><li>Join: find “Viet Nam Ultra” in the game's server list</li><li>Overlay: dino info, Vault, mutations, skins</li><li>Runs on Windows 10/11 · free · auto-updates</li><li>Press TAB in game to open the app</li></ul><a class=\"b b1\" href=\"https://github.com/cokhigialai-pixel/vnut-auto-nuoi/raw/main/release/VNUT-AutoNuoi.exe\" rel=\"noopener\" download>DOWNLOAD LAUNCHER ➜</a></div><div class=\"d\"><div class=\"img\" style=\"background-image:url(/ds/h1-auto.jpg)\"></div><div class=\"ag\"></div><div class=\"hud\"><div class=\"ht2\"><i class=\"rec\"></i>AUTO-GROWING</div><div class=\"br\"><span>🍖 Hunger</span><em><u style=\"--w:92%;--d:0s\"></u></em></div><div class=\"br\"><span>💧 Thirst</span><em><u style=\"--w:88%;--d:.6s\"></u></em></div><div class=\"br\"><span>❤️ Health</span><em><u style=\"--w:100%;--d:1.2s\"></u></em></div><div class=\"br\"><span>📈 Growth</span><em><u style=\"--w:74%;--d:1.8s\"></u></em></div></div><div class=\"abd\"><span>⚡ Auto eat</span><span>💧 Auto drink</span><span>❤️ Auto heal</span></div><div class=\"n\">02</div><h3>AUTO-GROW</h3><p>Stay AFK while your dino eats, drinks and heals by itself.</p><ul class=\"more\"><li>Auto eat, drink and heal while you're AFK</li><li>Track hunger, thirst and health right in the game</li><li>Store and take out dinos from the garage anytime</li><li>Fully unlocked with a membership package</li></ul><div class=\"b b2 off\">INCLUDED IN THE LAUNCHER</div></div><div class=\"d\"><div class=\"img\" style=\"background-image:url(/ds/h1-dc.jpg)\"></div><div class=\"bl\"></div><div class=\"bn\"><div><b id=\"dco\">—</b><span>online</span></div><div><b id=\"dcm\">—</b><span>members</span></div></div><div class=\"n\">03</div><h3>DISCORD</h3><p>Join the community, get support and the latest news.</p><ul class=\"more\"><li>Fast help when something goes wrong</li><li>Server news, updates and events</li><li>Get gifts and reward codes</li><li>Hang out with players from Vietnam</li></ul><a class=\"b b3\" href=\"https://discord.gg/auMvsVyMjf\" target=\"_blank\" rel=\"noopener\">💬 JOIN</a></div></div><div class=\"foot\"><div class=\"st\"><div><b id=\"on\">—</b><span>online</span></div><div><b id=\"mx\">999</b><span>max players</span></div><div><b>X5</b><span>growth speed</span></div><div><b>24/7</b><span>server in Vietnam</span></div></div><p class=\"lg\">Viet Nam Ultra is a community of The Isle Evrima players in Vietnam, not affiliated with the publisher Afterthought. We <b>never</b> ask for your Steam password or payment details on this page. Contact: Viet Nam Ultra Discord.</p></div><script>function subfit(){var h=document.querySelector(\".intro h2\"),p=document.querySelector(\".intro p.sub\");if(!h||!p)return;p.style.fontSize=\"18px\";var r=h.getBoundingClientRect().width/p.getBoundingClientRect().width;p.style.fontSize=(18*r)+\"px\";if(innerWidth<900){p.style.whiteSpace=\"normal\";p.style.fontSize=\"\"}else p.style.whiteSpace=\"nowrap\"}function fit(){subfit();var W=document.querySelector(\".w\");if(innerWidth<900){W.style.zoom=\"\";W.style.width=\"\";W.style.height=\"\";return}var z=1;for(var i=0;i<4;i++){W.style.zoom=z;W.style.width=(innerWidth/z)+\"px\";W.style.height=(innerHeight/z)+\"px\";var D=document.querySelector(\".doors\");var need=D.scrollHeight;if(D.clientHeight>=250/z*z)break;z=Math.max(.5,z*.9)}}addEventListener(\"load\",fit);if(document.fonts)document.fonts.ready.then(fit);addEventListener(\"resize\",fit);function ol(){fetch(\"/v1/online\",{cache:\"no-store\"}).then(function(r){return r.json()}).then(function(j){if(j&&j.ok){document.getElementById(\"on\").innerHTML='<i class=\"dot\"></i>'+j.n;}}).catch(function(){})}ol();setInterval(ol,60000);fetch(\"/v1/dcinfo\").then(function(r){return r.json()}).then(function(j){if(j&&j.ok){document.getElementById(\"dcm\").textContent=j.m.toLocaleString(\"en-US\");document.getElementById(\"dco\").textContent=j.o.toLocaleString(\"en-US\")}if(j&&j.ok){var e=function(t){return String(t).replace(/[&<>]/g,function(c){return {\"&\":\"&amp;\",\"<\":\"&lt;\",\">\":\"&gt;\"}[c]})};}}).catch(function(){});</script></body></html>"; // 20/12: bản tiếng Anh (sinh bằng re/i18n/web_en.py)
const APP_PAGE = "<!DOCTYPE html><html lang=\"vi\"><head><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width,initial-scale=1\"><title>Tải Viet Nam Ultra</title><link href=\"https://fonts.googleapis.com/css2?family=Oswald:wght@500;700&family=Montserrat:wght@400;600;700&family=Inter:wght@400;700;800&display=swap\" rel=\"stylesheet\"><style>:root{--bg:radial-gradient(ellipse at 80% 0%,#3a1a6a 0%,#0d0716 60%);--hb:rgba(0,0,0,.3);--tx:#e8dcfb;--mu:#b8a3d8;--h:#fff;--ac:#ffd45e;--acx:#1a0f00;--ln:rgba(155,92,255,.5);--ln2:rgba(155,92,255,.2);--card:linear-gradient(180deg,rgba(40,18,72,.8),rgba(16,8,28,.92));--btn:linear-gradient(90deg,#9b5cff,#c58bff);--btx:#fff;--em:#ffd45e}*,*::before,*::after{box-sizing:border-box;border-radius:0!important}\nhtml,body{margin:0;height:100%;overflow:hidden}\nbody{font:15px/1.5 Montserrat,Segoe UI,sans-serif;background:var(--bg);color:var(--tx)}\na{text-decoration:none}\nheader{display:flex;align-items:center;gap:16px;padding:16px 32px;border-bottom:1px solid var(--ln);background:var(--hb)}\n.lg{width:52px;height:52px;display:grid;place-items:center;background:var(--ac);color:var(--acx);font:700 22px Oswald,sans-serif}\nheader h1{margin:0;font:700 30px/1 Oswald,sans-serif;letter-spacing:.08em;text-transform:uppercase;color:var(--h)}\nheader p{margin:4px 0 0;color:var(--mu);font-size:13px}.sp{flex:1}\n.hd-dc{padding:10px 16px;border:1px solid var(--ac);color:var(--ac);font:700 13px Oswald,sans-serif;letter-spacing:.1em}\nmain{padding:22px 32px;transform-origin:0 0}\n.c{position:relative;border:1px solid var(--ln);background:var(--card);padding:22px;display:flex;flex-direction:column;overflow:hidden}\n.c .im{display:none}\n.k{font:600 12px Montserrat;letter-spacing:.22em;color:var(--ac);text-transform:uppercase;margin-bottom:6px}\n.c h2{margin:0 0 8px;font:700 30px/1.1 Oswald,sans-serif;letter-spacing:.04em;text-transform:uppercase;color:var(--h)}\n.c p{margin:0 0 12px;color:var(--mu)}.c ol{margin:0 0 18px;padding-left:20px}.c li{margin:3px 0}\n.b{margin-top:auto;display:flex;align-items:center;justify-content:center;height:58px;background:var(--btn);color:var(--btx);font:700 20px Oswald,sans-serif;letter-spacing:.14em;border:1px solid var(--ac)}\nh3{margin:0 0 14px;font:700 24px Oswald,sans-serif;letter-spacing:.06em;text-transform:uppercase;color:var(--h)}\n.st,.fq{border:1px solid var(--ln);background:var(--card);padding:22px}\n.s{display:flex;gap:14px;padding:11px 0;border-top:1px solid var(--ln2)}.s:first-child{border-top:0}\n.s i{flex:none;width:42px;height:42px;display:grid;place-items:center;border:1px solid var(--ac);color:var(--ac);font:700 19px Oswald,sans-serif;font-style:normal}\n.s b{display:block;color:var(--h)}.s span{color:var(--mu);font-size:14px}.s em,.q b{font-style:normal;color:var(--em)}\n.q{padding:10px 0;border-top:1px solid var(--ln2)}.q:first-child{border-top:0}.q>b{display:block;color:var(--h)}.q span{color:var(--mu);font-size:14px}\n.n{margin:14px 0 0;color:var(--mu);font-size:13px}.n b{color:var(--h)}\nmain{display:grid;grid-template-columns:1.25fr 1fr 1fr;gap:20px}.dl{display:flex;flex-direction:column;gap:20px}.c{min-height:0;flex:1;padding:26px;background:linear-gradient(0deg,var(--card) 35%,transparent),var(--card)}.c .im{display:block;position:absolute;inset:0;background:center/cover;opacity:.32}.c>*{position:relative}@media(max-width:900px){html,body{overflow:auto;height:auto}main{display:flex!important;flex-direction:column;zoom:1!important;width:100%!important;padding:14px}header{padding:12px 14px}header h1{font-size:22px}.hd-dc{display:none}}.hd-vo{margin-right:10px;padding:10px 16px;border:1px solid var(--ac);background:var(--ac);color:var(--acx);font:700 13px Oswald,sans-serif;letter-spacing:.1em;cursor:pointer;animation:voP 1.6s ease-in-out infinite}.hd-vo.on{animation:none;background:transparent;color:var(--ac)}@keyframes voP{0%,100%{box-shadow:0 0 0 0 rgba(255,212,94,.6)}50%{box-shadow:0 0 0 8px rgba(255,212,94,0)}}#gw{position:fixed;inset:0;z-index:99;display:flex;flex-direction:column;align-items:center;justify-content:center;gap:26px;background:radial-gradient(ellipse at 50% 30%,rgba(155,92,255,.35),rgba(13,7,22,.97) 65%),#0d0716;cursor:pointer;text-align:center;padding:20px}#gw>*{position:relative}#gw .gl{width:96px;height:96px;display:grid;place-items:center;background:var(--ac);color:var(--acx);font:700 40px Oswald,sans-serif}#gw h1{margin:0;font:700 clamp(36px,6vw,84px)/1 Oswald,sans-serif;letter-spacing:.1em;color:#fff;text-transform:uppercase;text-shadow:0 4px 30px rgba(155,92,255,.8)}#gw p{margin:0;color:#d9c8f5;font-size:clamp(14px,1.4vw,20px)}#gw button{padding:22px 70px;border:2px solid var(--ac);background:linear-gradient(90deg,#9b5cff,#c58bff);color:#fff;font:700 clamp(20px,2vw,30px) Oswald,sans-serif;letter-spacing:.16em;cursor:pointer;animation:gwP 1.6s ease-in-out infinite}@keyframes gwP{0%,100%{box-shadow:0 0 0 0 rgba(197,139,255,.7)}50%{box-shadow:0 0 0 18px rgba(197,139,255,0)}}#gw small{color:#a993c9;font-size:13px}#gw.out{opacity:0;pointer-events:none;transition:opacity .35s}.dl .c1{flex:0 0 auto}.dl .c2{flex:1 1 auto}.lng{position:fixed;top:14px;right:16px;z-index:50;display:flex;border:1px solid var(--ln,rgba(155,92,255,.55));background:rgba(0,0,0,.45)}.lng a{padding:6px 11px;font:700 12px Montserrat,Segoe UI,sans-serif;letter-spacing:.12em;color:#c3b2e0;text-decoration:none}.lng a.on{background:#ffd45e;color:#1a0f00}</style></head><body><div class=\"lng\"><a href=\"/tai?lang=vi\" class=\"on\">VI</a><a href=\"/tai?lang=en\">EN</a></div><header><div class=\"tt\"><h1>Viet Nam Ultra</h1><p>The Isle Evrima · hướng dẫn vào server và tải Overlay</p></div><div class=\"sp\"></div><a class=\"hd-dc\" href=\"https://discord.gg/auMvsVyMjf\" target=\"_blank\" rel=\"noopener\">DISCORD VIET NAM ULTRA</a></header>\n<main>\n<section class=\"dl\">\n <div class=\"c c1\"><div class=\"im\" style=\"background-image:url(/ds/c-skin.jpg)\"></div><div class=\"k\">Bước 1</div><h2>Vào server</h2><ol><li>Mở The Isle trên Steam, chọn <b>Evrima</b></li><li>Vào danh sách server, tìm <b>Viet Nam Ultra</b></li><li>Bấm vào server để chơi</li></ol></div>\n <div class=\"c c2\"><div class=\"im\" style=\"background-image:url(/ds/c-auto.jpg)\"></div><div class=\"k\">Bước 2</div><h2>Overlay Vietnam Ultra</h2><p>Kho khủng long, tự động nuôi, đột biến, trợ lý AI, trò chơi…</p><ol><li>Tải file từ trang GitHub chính thức</li><li>Mở file vừa tải (app tự cập nhật)</li><li>Vào game, nhấn TAB để mở app</li></ol><a class=\"b\" href=\"https://github.com/cokhigialai-pixel/vnut-auto-nuoi/blob/main/release/VNUT-AutoNuoi.exe\" target=\"_blank\" rel=\"noopener\">TẢI OVERLAY TỪ GITHUB ➜</a></div>\n</section>\n<section class=\"st\"><h3>Hướng dẫn chi tiết</h3><div class=\"sl\"><div class=\"s\"><i>1</i><div><b>Vào server</b><span>Mở The Isle (Evrima) trên Steam, tìm <em>Viet Nam Ultra</em> trong danh sách server.</span></div></div><div class=\"s\"><i>2</i><div><b>Tải Overlay</b><span>Bấm <em>TẢI OVERLAY TỪ GITHUB</em>, trên trang GitHub bấm nút tải xuống để lấy <em>VNUT-AutoNuoi.exe</em>.</span></div></div><div class=\"s\"><i>3</i><div><b>Chạy Overlay</b><span>Mở file vừa tải. Nếu Windows hoặc phần mềm diệt virus cảnh báo, hãy <em>hỏi trong Discord</em> trước khi chạy.</span></div></div><div class=\"s\"><i>4</i><div><b>Đăng nhập Steam</b><span>App mở trang đăng nhập <em>chính thức của Steam</em> (steamcommunity.com). Không ai trong Viet Nam Ultra hỏi mật khẩu của bạn.</span></div></div><div class=\"s\"><i>5</i><div><b>Mở app trong game</b><span>Trong game nhấn <em>TAB</em> mở app, <em>ESC</em> quay lại game.</span></div></div></div></section>\n<section class=\"fq\"><h3>Câu hỏi thường gặp</h3><div class=\"ql\"><div class=\"q\"><b>App có tự cập nhật không?</b><span>Có. Mỗi lần mở, app tự tải và cài bản mới.</span></div><div class=\"q\"><b>Nhấn TAB không thấy app?</b><span>App chỉ mở khi bạn ở trong server Viet Nam Ultra. Kiểm tra app đã chạy (biểu tượng góc phải thanh tác vụ) rồi vào lại server.</span></div><div class=\"q\"><b>Có ai hỏi mật khẩu Steam?</b><span>Không bao giờ. Ai hỏi mật khẩu, mã Steam Guard hay chuyển tiền ngoài app đều là lừa đảo — báo ngay trong Discord.</span></div><div class=\"q\"><b>Cất / lấy khủng long ở đâu?</b><span>Chỉ dùng tab <b>KHO KHỦNG LONG</b> trong app (nhấn TAB), không dùng trên website.</span></div></div><p class=\"n\">Gặp lỗi khi cài đặt? Nhắn trong Discord <b>Viet Nam Ultra</b> để được hỗ trợ.</p><p class=\"n\">Viet Nam Ultra là cộng đồng người chơi, không liên kết với nhà phát hành Afterthought.</p></section>\n</main><script>function fit(){if(innerWidth<900){var M0=document.querySelector(\"main\");M0.style.zoom=\"\";M0.style.width=\"\";return;}var M=document.querySelector(\"main\"),h=document.querySelector(\"header\");var have=innerHeight-h.offsetHeight,z=1;for(var i=0;i<4;i++){M.style.zoom=z;M.style.width=(innerWidth/z)+\"px\";var need=M.getBoundingClientRect().height;if(Math.abs(need-have)<=2)break;z=Math.min(1.6,Math.max(.4,z*have/need))}}addEventListener(\"load\",fit);addEventListener(\"resize\",fit);</script></body></html>";
const APP_PAGE_EN = "<!DOCTYPE html><html lang=\"en\"><head><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width,initial-scale=1\"><title>Download Viet Nam Ultra</title><link href=\"https://fonts.googleapis.com/css2?family=Oswald:wght@500;700&family=Montserrat:wght@400;600;700&family=Inter:wght@400;700;800&display=swap\" rel=\"stylesheet\"><style>:root{--bg:radial-gradient(ellipse at 80% 0%,#3a1a6a 0%,#0d0716 60%);--hb:rgba(0,0,0,.3);--tx:#e8dcfb;--mu:#b8a3d8;--h:#fff;--ac:#ffd45e;--acx:#1a0f00;--ln:rgba(155,92,255,.5);--ln2:rgba(155,92,255,.2);--card:linear-gradient(180deg,rgba(40,18,72,.8),rgba(16,8,28,.92));--btn:linear-gradient(90deg,#9b5cff,#c58bff);--btx:#fff;--em:#ffd45e}*,*::before,*::after{box-sizing:border-box;border-radius:0!important}\nhtml,body{margin:0;height:100%;overflow:hidden}\nbody{font:15px/1.5 Montserrat,Segoe UI,sans-serif;background:var(--bg);color:var(--tx)}\na{text-decoration:none}\nheader{display:flex;align-items:center;gap:16px;padding:16px 32px;border-bottom:1px solid var(--ln);background:var(--hb)}\n.lg{width:52px;height:52px;display:grid;place-items:center;background:var(--ac);color:var(--acx);font:700 22px Oswald,sans-serif}\nheader h1{margin:0;font:700 30px/1 Oswald,sans-serif;letter-spacing:.08em;text-transform:uppercase;color:var(--h)}\nheader p{margin:4px 0 0;color:var(--mu);font-size:13px}.sp{flex:1}\n.hd-dc{padding:10px 16px;border:1px solid var(--ac);color:var(--ac);font:700 13px Oswald,sans-serif;letter-spacing:.1em}\nmain{padding:22px 32px;transform-origin:0 0}\n.c{position:relative;border:1px solid var(--ln);background:var(--card);padding:22px;display:flex;flex-direction:column;overflow:hidden}\n.c .im{display:none}\n.k{font:600 12px Montserrat;letter-spacing:.22em;color:var(--ac);text-transform:uppercase;margin-bottom:6px}\n.c h2{margin:0 0 8px;font:700 30px/1.1 Oswald,sans-serif;letter-spacing:.04em;text-transform:uppercase;color:var(--h)}\n.c p{margin:0 0 12px;color:var(--mu)}.c ol{margin:0 0 18px;padding-left:20px}.c li{margin:3px 0}\n.b{margin-top:auto;display:flex;align-items:center;justify-content:center;height:58px;background:var(--btn);color:var(--btx);font:700 20px Oswald,sans-serif;letter-spacing:.14em;border:1px solid var(--ac)}\nh3{margin:0 0 14px;font:700 24px Oswald,sans-serif;letter-spacing:.06em;text-transform:uppercase;color:var(--h)}\n.st,.fq{border:1px solid var(--ln);background:var(--card);padding:22px}\n.s{display:flex;gap:14px;padding:11px 0;border-top:1px solid var(--ln2)}.s:first-child{border-top:0}\n.s i{flex:none;width:42px;height:42px;display:grid;place-items:center;border:1px solid var(--ac);color:var(--ac);font:700 19px Oswald,sans-serif;font-style:normal}\n.s b{display:block;color:var(--h)}.s span{color:var(--mu);font-size:14px}.s em,.q b{font-style:normal;color:var(--em)}\n.q{padding:10px 0;border-top:1px solid var(--ln2)}.q:first-child{border-top:0}.q>b{display:block;color:var(--h)}.q span{color:var(--mu);font-size:14px}\n.n{margin:14px 0 0;color:var(--mu);font-size:13px}.n b{color:var(--h)}\nmain{display:grid;grid-template-columns:1.25fr 1fr 1fr;gap:20px}.dl{display:flex;flex-direction:column;gap:20px}.c{min-height:0;flex:1;padding:26px;background:linear-gradient(0deg,var(--card) 35%,transparent),var(--card)}.c .im{display:block;position:absolute;inset:0;background:center/cover;opacity:.32}.c>*{position:relative}@media(max-width:900px){html,body{overflow:auto;height:auto}main{display:flex!important;flex-direction:column;zoom:1!important;width:100%!important;padding:14px}header{padding:12px 14px}header h1{font-size:22px}.hd-dc{display:none}}.hd-vo{margin-right:10px;padding:10px 16px;border:1px solid var(--ac);background:var(--ac);color:var(--acx);font:700 13px Oswald,sans-serif;letter-spacing:.1em;cursor:pointer;animation:voP 1.6s ease-in-out infinite}.hd-vo.on{animation:none;background:transparent;color:var(--ac)}@keyframes voP{0%,100%{box-shadow:0 0 0 0 rgba(255,212,94,.6)}50%{box-shadow:0 0 0 8px rgba(255,212,94,0)}}#gw{position:fixed;inset:0;z-index:99;display:flex;flex-direction:column;align-items:center;justify-content:center;gap:26px;background:radial-gradient(ellipse at 50% 30%,rgba(155,92,255,.35),rgba(13,7,22,.97) 65%),#0d0716;cursor:pointer;text-align:center;padding:20px}#gw>*{position:relative}#gw .gl{width:96px;height:96px;display:grid;place-items:center;background:var(--ac);color:var(--acx);font:700 40px Oswald,sans-serif}#gw h1{margin:0;font:700 clamp(36px,6vw,84px)/1 Oswald,sans-serif;letter-spacing:.1em;color:#fff;text-transform:uppercase;text-shadow:0 4px 30px rgba(155,92,255,.8)}#gw p{margin:0;color:#d9c8f5;font-size:clamp(14px,1.4vw,20px)}#gw button{padding:22px 70px;border:2px solid var(--ac);background:linear-gradient(90deg,#9b5cff,#c58bff);color:#fff;font:700 clamp(20px,2vw,30px) Oswald,sans-serif;letter-spacing:.16em;cursor:pointer;animation:gwP 1.6s ease-in-out infinite}@keyframes gwP{0%,100%{box-shadow:0 0 0 0 rgba(197,139,255,.7)}50%{box-shadow:0 0 0 18px rgba(197,139,255,0)}}#gw small{color:#a993c9;font-size:13px}#gw.out{opacity:0;pointer-events:none;transition:opacity .35s}.dl .c1{flex:0 0 auto}.dl .c2{flex:1 1 auto}.lng{position:fixed;top:14px;right:16px;z-index:50;display:flex;border:1px solid var(--ln,rgba(155,92,255,.55));background:rgba(0,0,0,.45)}.lng a{padding:6px 11px;font:700 12px Montserrat,Segoe UI,sans-serif;letter-spacing:.12em;color:#c3b2e0;text-decoration:none}.lng a.on{background:#ffd45e;color:#1a0f00}</style></head><body><div class=\"lng\"><a href=\"/tai?lang=vi\">VI</a><a href=\"/tai?lang=en\" class=\"on\">EN</a></div><header><div class=\"tt\"><h1>Viet Nam Ultra</h1><p>The Isle Evrima · how to join the server and get the Overlay</p></div><div class=\"sp\"></div><a class=\"hd-dc\" href=\"https://discord.gg/auMvsVyMjf\" target=\"_blank\" rel=\"noopener\">DISCORD VIET NAM ULTRA</a></header>\n<main>\n<section class=\"dl\">\n <div class=\"c c1\"><div class=\"im\" style=\"background-image:url(/ds/c-skin.jpg)\"></div><div class=\"k\">Step 1</div><h2>Join the server</h2><ol><li>Open The Isle on Steam, choose <b>Evrima</b></li><li>Go to the server list, find <b>Viet Nam Ultra</b></li><li>Click the server to play</li></ol></div>\n <div class=\"c c2\"><div class=\"im\" style=\"background-image:url(/ds/c-auto.jpg)\"></div><div class=\"k\">Step 2</div><h2>Overlay Vietnam Ultra</h2><p>Dino Vault, Auto-Grow, mutations, AI assistant, games…</p><ol><li>Download the file from the official GitHub page</li><li>Open the downloaded file (the app auto-updates)</li><li>Enter the game, press TAB to open the app</li></ol><a class=\"b\" href=\"https://github.com/cokhigialai-pixel/vnut-auto-nuoi/blob/main/release/VNUT-AutoNuoi.exe\" target=\"_blank\" rel=\"noopener\">DOWNLOAD OVERLAY FROM GITHUB ➜</a></div>\n</section>\n<section class=\"st\"><h3>Detailed guide</h3><div class=\"sl\"><div class=\"s\"><i>1</i><div><b>Join the server</b><span>Open The Isle (Evrima) on Steam, find <em>Viet Nam Ultra</em> in the server list.</span></div></div><div class=\"s\"><i>2</i><div><b>Get the Overlay</b><span>Press <em>DOWNLOAD OVERLAY FROM GITHUB</em>, then on the GitHub page press the download button to get <em>VNUT-AutoNuoi.exe</em>.</span></div></div><div class=\"s\"><i>3</i><div><b>Run the Overlay</b><span>Open the downloaded file. If Windows or your antivirus warns you, <em>ask in Discord</em> before running it.</span></div></div><div class=\"s\"><i>4</i><div><b>Steam sign-in</b><span>The app opens the <em>official Steam sign-in page</em> (steamcommunity.com). Nobody at Viet Nam Ultra will ever ask for your password.</span></div></div><div class=\"s\"><i>5</i><div><b>Open the app in game</b><span>In game press <em>TAB</em> to open the app, <em>ESC</em> back to the game.</span></div></div></div></section>\n<section class=\"fq\"><h3>FAQ</h3><div class=\"ql\"><div class=\"q\"><b>Does the app update itself?</b><span>Yes. Each time it opens, the app downloads and installs the new version.</span></div><div class=\"q\"><b>Pressing TAB doesn't show the app?</b><span>The app only opens while you're on the Viet Nam Ultra server. Check the app is running (icon at the right of the taskbar) then rejoin the server.</span></div><div class=\"q\"><b>Will anyone ask for my Steam password?</b><span>Never. Anyone asking for your password, Steam Guard code or payments outside the app is a scammer — report it in Discord right away.</span></div><div class=\"q\"><b>Where do I store / take out dinos?</b><span>Only use the <b>DINO VAULT</b> tab in the app (press TAB), not on the website.</span></div></div><p class=\"n\">Trouble installing? Message us in Discord <b>Viet Nam Ultra</b> for help.</p><p class=\"n\">Viet Nam Ultra is a player community, not affiliated with the publisher Afterthought.</p></section>\n</main><script>function fit(){if(innerWidth<900){var M0=document.querySelector(\"main\");M0.style.zoom=\"\";M0.style.width=\"\";return;}var M=document.querySelector(\"main\"),h=document.querySelector(\"header\");var have=innerHeight-h.offsetHeight,z=1;for(var i=0;i<4;i++){M.style.zoom=z;M.style.width=(innerWidth/z)+\"px\";var need=M.getBoundingClientRect().height;if(Math.abs(need-have)<=2)break;z=Math.min(1.6,Math.max(.4,z*have/need))}}addEventListener(\"load\",fit);addEventListener(\"resize\",fit);</script></body></html>"; // 20/12: bản tiếng Anh (sinh bằng re/i18n/web_en.py)
/* ================= 8/12: GÓI THÀNH VIÊN TRÊN WEB — shop.vietnamultra.com =================
 * Giống tab GÓI THÀNH VIÊN trong app: Tự động nuôi (payNew) · gói thành viên Discord (memNew) · nạp ULTRA (memNew u*).
 * Đăng nhập Steam (OpenID) → phiên KV 'wss:<tok>' 30 ngày, cookie HttpOnly. Steam ID luôn lấy từ phiên, không tin dữ liệu gửi lên.
 * Đơn chỉ xem / đổi được bởi đúng Steam ID đã tạo. Thanh toán: QR ngân hàng 1 (tự kích hoạt) · ngân hàng 2 (admin duyệt) · PayPal. */
async function webMem(env, v, b) {
  const sid = String(v.s), op = String(b.op || ''), name = String(v.n || '').slice(0, 32);
  const mineOrd = async () => { const code = String(b.order || '').toUpperCase(); if (!/^VNUT\d{8}$/.test(code)) return null; const o = await env.KV.get('ord:' + code, 'json'); return o && String(o.sid) === sid ? code : null; };
  if (op === 'info') {
    const [m] = await memInfo(env, { sid }), [a] = await payInfo(env, { sid });
    let dc = false; try { dc = !!(await steamProfile(env, sid)).discord_id; } catch (e) {}
    let lic = null; try { const [pm] = await payMine(env, { sid }); const pl = pm && pm.license ? await verifyCode(pm.license, env) : null; if (pl && String(pl.s) === sid) lic = { e: Number(pl.e) || 0 }; } catch (e) {}
    return [{ ok: true, mem: m, auto: a, discord: dc, link: DC_SHOP, lic }, 200];
  }
  if (op === 'new') {
    const kind = String(b.kind || ''), k = String(b.pkg || '');
    let r, st;
    if (kind === 'auto') { const [m0] = await payMine(env, { sid }); [r, st] = await payNew(env, { sid, name, pkg: Number(k) || 0, cur: m0 && m0.license || '' }); }
    else if (kind === 'ultra' && /^u\d+$/.test(k)) [r, st] = await memNew(env, { sid, name, pkg: k });
    else if (kind === 'mem') {
      let uid = ''; try { uid = String((await steamProfile(env, sid)).discord_id || ''); } catch (e) {}
      if (!uid) return [{ ok: false, code: 'no_discord', link: DC_SHOP, message: 'Tài khoản Steam này chưa liên kết Discord. Gói thành viên gắn quyền lợi vào Discord — bấm LIÊN KẾT DISCORD (khoảng 10 giây) rồi mua.' }, 400];
      [r, st] = await memNew(env, { sid, name, discord: uid, pkg: k, coupon: b.coupon });
    } else return [{ ok: false, message: 'Không có gói này.' }, 400];
    if (r && r.ok && r.order) { try { const o = await env.KV.get('ord:' + r.order, 'json'); if (o) { o.via = 'web'; await env.KV.put('ord:' + r.order, JSON.stringify(o), { expirationTtl: 7 * 86400 }); } } catch (e) {} }
    if (r) delete r.license;
    return [r, st];
  }
  if (op === 'status' || op === 'alt' || op === 'pp') {
    const code = await mineOrd(); if (!code) return [{ ok: false, code: 'gone', message: 'Không thấy đơn này.' }, 404];
    if (op === 'alt') return await payAltPick(env, { order: code, paid: b.paid, pick: b.pick });
    if (op === 'pp') return await ppCreate(env, { order: code });
    const [r, st] = await payStatus(env, { order: code }); if (r) { r.license = r.license ? 1 : null; } return [r, st];
  }
  return [{ ok: false, message: 'Không có.' }, 400];
}
const WS_DAYS = 30;
const wsCookie = (req) => { const m = String(req.headers.get('Cookie') || '').match(/(?:^|;\s*)vnss=([A-Za-z0-9_-]{20,80})/); return m ? m[1] : ''; };
const wsJson = (o, st, extra) => new Response(JSON.stringify(o), { status: st || 200, headers: Object.assign({ 'Content-Type': 'application/json; charset=utf-8', 'Cache-Control': 'no-store' }, extra || {}) });
const wsRand = () => { const b = new Uint8Array(24); crypto.getRandomValues(b); return btoa(String.fromCharCode(...b)).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, ''); };
async function wsSess(env, req) { const t = wsCookie(req); if (!t || !env.KV) return null; try { return await env.KV.get('wss:' + t, 'json'); } catch (e) { return null; } }
async function webShop(env, req, url, ctx) {
  const pth = url.pathname.replace(/\/+$/, '') || '/', ip = req.headers.get('CF-Connecting-IP') || 'x';
  if (req.method === 'GET' && (pth === '/' || pth === '/s.js')) {
    const r = await env.ASSETS.fetch(new Request(new URL(pth === '/' ? '/shop/s.htm' : '/shop/s.js', url.origin)));
    if (!r.ok) return new Response('Không tải được cửa hàng.', { status: 502 });
    return new Response(r.body, { headers: { 'Content-Type': pth === '/' ? 'text/html; charset=utf-8' : 'text/javascript; charset=utf-8', 'Cache-Control': 'no-cache', 'X-Frame-Options': 'DENY' } });
  }
  if (req.method === 'GET' && /^\/ds\/c-[a-z]+\.jpg$/.test(pth)) { const r = await env.ASSETS.fetch(new Request(new URL(pth, url.origin))); return new Response(r.body, { status: r.status, headers: { 'content-type': 'image/jpeg', 'cache-control': 'public, max-age=86400' } }); }
  if (!env.KV) return wsJson({ ok: false, message: 'Trạm chưa có KV.' }, 503);
  if (req.method === 'GET' && pth === '/login') {
    if (ipLimited(ip)) return new Response('Thử lại sau 1 phút.', { status: 429 });
    const st = wsRand(); await env.KV.put('wst:' + st, url.searchParams.get('next') === '/dc' ? '/dc' : '1', { expirationTtl: 600 });
    const q = new URLSearchParams({ 'openid.ns': 'http://specs.openid.net/auth/2.0', 'openid.mode': 'checkid_setup', 'openid.return_to': url.origin + '/cb?st=' + st, 'openid.realm': url.origin + '/', 'openid.identity': 'http://specs.openid.net/auth/2.0/identifier_select', 'openid.claimed_id': 'http://specs.openid.net/auth/2.0/identifier_select' });
    return Response.redirect(KT_STEAM + '?' + q.toString(), 302);
  }
  if (req.method === 'GET' && pth === '/cb') {
    const back = (m) => Response.redirect(url.origin + '/' + (m ? '?err=' + encodeURIComponent(m) : ''), 302);
    const P = url.searchParams, st = String(P.get('st') || '');
    if (P.get('openid.mode') !== 'id_res') return back('Đã huỷ đăng nhập Steam.');
    const wv = /^[A-Za-z0-9_-]{20,80}$/.test(st) ? await env.KV.get('wst:' + st) : null;
    if (!wv) return back('Phiên đăng nhập hết hạn — bấm đăng nhập lại.');
    if (P.get('openid.op_endpoint') !== KT_STEAM || P.get('openid.return_to') !== url.origin + '/cb?st=' + st) return back('Phản hồi đăng nhập không khớp — thử lại.');
    const m = String(P.get('openid.claimed_id') || '').match(/^https:\/\/steamcommunity\.com\/openid\/id\/(7656119\d{10})$/);
    if (!m || P.get('openid.identity') !== P.get('openid.claimed_id')) return back('Steam không trả về tài khoản hợp lệ.');
    const chk = new URLSearchParams(); for (const [k, v] of P) if (k.startsWith('openid.')) chk.set(k, v); chk.set('openid.mode', 'check_authentication');
    const vr = await steamFetch(env, KT_STEAM, { method: 'POST', headers: { 'content-type': 'application/x-www-form-urlencoded' }, body: chk.toString() });
    if (!/is_valid\s*:\s*true/.test(await vr.text())) return back('Steam không xác nhận lần đăng nhập này — thử lại.');
    try { await env.KV.delete('wst:' + st); } catch (e) {}
    const S = await getSec(env); if (S.ban.includes(m[1])) return back('Tài khoản Steam này đã bị khoá.');
    let me = { steam_id: m[1], persona: '', avatar: '' }; try { const p = await steamProfile(env, m[1]); me = { steam_id: m[1], persona: p.persona || '', avatar: p.avatar || '' }; } catch (e) {}
    const tok = wsRand(); await env.KV.put('wss:' + tok, JSON.stringify({ s: m[1], n: me.persona, a: me.avatar, t: Date.now() }), { expirationTtl: WS_DAYS * 86400 });
    return new Response(null, { status: 302, headers: { Location: url.origin + (wv === '/dc' ? '/dc' : '/'), 'Set-Cookie': 'vnss=' + tok + '; Path=/; Max-Age=' + WS_DAYS * 86400 + '; HttpOnly; Secure; SameSite=Lax' } });
  }
  if (req.method === 'GET' && (pth === '/dc' || pth === '/auth/discord/login')) { // 12/12: liên kết Discord từ cửa hàng web (và nút trong kênh cửa hàng Discord)
    const v = await wsSess(env, req); if (!v) return Response.redirect(url.origin + '/login?next=/dc', 302);
    const db = await dcDb(env).catch(() => null), A = db ? await dcApp(env) : null;
    if (!db || !A || !A.id) return Response.redirect(url.origin + '/?err=' + encodeURIComponent('Liên kết Discord đang bảo trì — thử lại sau.'), 302);
    const t = await dcNew(db, String(v.s), url.origin + '/');
    return Response.redirect('https://vietnamultra.com/v1/dc/go?t=' + t, 302);
  }
  if (req.method === 'GET' && pth === '/me') { const v = await wsSess(env, req); let d = ''; if (v) { try { d = await dcOf(env, String(v.s)); } catch (e) {} } return wsJson(v ? { ok: true, s: v.s, n: v.n || ('Steam ' + v.s.slice(-5)), a: v.a || '', d } : { ok: false }); }
  // 8/12: trang web chạy CHÍNH code tab GÓI THÀNH VIÊN của app (shop.js + mem.js) → nhận đúng các lệnh /v1/mem/* /v1/pay/* của app, Steam ID luôn lấy từ phiên đăng nhập
  if (req.method === 'POST' && /^\/v1\/(mem\/(info|new|coupon)|pay\/(info|new|status|mine|alt|paypal|trial))$/.test(pth)) {
    if ((req.headers.get('Origin') || '') !== url.origin) return wsJson({ ok: false, message: 'Sai nguồn yêu cầu.' }, 403);
    if (ipLimited(ip)) return wsJson({ ok: false, code: 'rate', message: 'Gửi quá nhanh — thử lại sau 1 phút.' }, 429);
    const v = await wsSess(env, req); if (!v) return wsJson({ ok: false, code: 'login', message: 'Phiên đăng nhập hết hạn — đăng nhập Steam lại.' }, 401);
    const sid = String(v.s), S = await getSec(env);
    if (S.ban.includes(sid)) return wsJson({ ok: false, code: 'banned', message: 'Tài khoản Steam này đã bị khoá.' }, 403);
    let b = {}; try { b = await req.json(); } catch (e) {} if (!b || typeof b !== 'object' || Array.isArray(b)) b = {};
    try { if (ctx && ctx.waitUntil) ctx.waitUntil(memSweep(env).then(() => ultraProbe(env)).then(() => ultraSweep(env)).catch(() => {})); } catch (e) {}
    const w = pth.slice(4); let r, st;
    try {
      if (w === 'pay/trial') return wsJson({ ok: false, code: 'off', message: 'Dùng thử chỉ có trong app Overlay Vietnam Ultra.' }, 409);
      if (w === 'pay/status' || w === 'pay/alt' || w === 'pay/paypal') {
        const code = String(b.order || '').toUpperCase(), o = /^VNUT\d{8}$/.test(code) ? await env.KV.get('ord:' + code, 'json') : null;
        if (!o || String(o.sid) !== sid) return wsJson({ ok: false, code: 'gone', message: 'Không thấy đơn này.' }, 404);
        [r, st] = w === 'pay/status' ? await payStatus(env, { order: code }) : w === 'pay/alt' ? await payAltPick(env, { order: code, paid: b.paid, pick: b.pick }) : await ppCreate(env, { order: code });
      } else {
        const nb = Object.assign({}, b, { sid, name: v.n || '' });
        if (w === 'mem/new' && !/^u\d+$/.test(String(b.pkg || ''))) { let uid = ''; try { uid = await dcOf(env, sid); } catch (e) {} nb.discord = uid; }
        [r, st] = w === 'mem/info' ? await memInfo(env, nb) : w === 'mem/new' ? await memNew(env, nb) : w === 'mem/coupon' ? await memCoupon(env, nb) : w === 'pay/info' ? await payInfo(env, nb) : w === 'pay/new' ? await payNew(env, Object.assign(nb, { cur: (await payMine(env, { sid }))[0].license || '' })) : await payMine(env, nb);
        if (w === 'pay/info' && r) r.trial = false;
        if ((w === 'mem/new' || w === 'pay/new') && r && r.ok && r.order) { try { const o = await env.KV.get('ord:' + r.order, 'json'); if (o) { o.via = 'web'; await env.KV.put('ord:' + r.order, JSON.stringify(o), { expirationTtl: 7 * 86400 }); } } catch (e) {} }
      }
    } catch (e) { return wsJson({ ok: false, message: 'Lỗi trạm: ' + String(e && e.message || e).slice(0, 120) }, 500); }
    return wsJson(r, st);
  }
  if (req.method === 'POST' && (pth === '/logout' || pth === '/api')) {
    if ((req.headers.get('Origin') || '') !== url.origin) return wsJson({ ok: false, message: 'Sai nguồn yêu cầu.' }, 403);
    if (ipLimited(ip)) return wsJson({ ok: false, code: 'rate', message: 'Gửi quá nhanh — thử lại sau 1 phút.' }, 429);
    const t = wsCookie(req);
    if (pth === '/logout') { if (t) { try { await env.KV.delete('wss:' + t); } catch (e) {} } return wsJson({ ok: true }, 200, { 'Set-Cookie': 'vnss=; Path=/; Max-Age=0; HttpOnly; Secure; SameSite=Lax' }); }
    const v = await wsSess(env, req); if (!v) return wsJson({ ok: false, code: 'login', message: 'Phiên đăng nhập hết hạn — đăng nhập Steam lại.' }, 401);
    const S = await getSec(env);
    if (S.ban.includes(String(v.s))) return wsJson({ ok: false, code: 'banned', message: 'Tài khoản Steam này đã bị khoá.' }, 403);
    if (S.paused) return wsJson({ ok: false, code: 'paused', message: 'Cửa hàng đang tạm dừng (bảo trì).' }, 503);
    if (!env.SQM_KEY) return wsJson({ ok: false, message: 'Trạm chưa sẵn sàng.' }, 503);
    let b; try { b = await req.json(); } catch (e) { return wsJson({ ok: false, message: 'Sai dữ liệu.' }, 400); }
    if (!b || typeof b !== 'object' || Array.isArray(b)) return wsJson({ ok: false, message: 'Sai dữ liệu.' }, 400);
    try { if (ctx && ctx.waitUntil) ctx.waitUntil(memSweep(env).then(() => ultraProbe(env)).then(() => ultraSweep(env)).catch(() => {})); } catch (e) {}
    try { const [r, st] = await webMem(env, v, b); return wsJson(r, st); } catch (e) { return wsJson({ ok: false, message: 'Lỗi trạm: ' + String(e && e.message || e).slice(0, 120) }, 500); }
  }
  return new Response('Không tìm thấy.', { status: 404 });
}
// ===== 24/12 06:07 (chủ server): KHUNG CHAT TRONG GAME ↔ KÊNH DISCORD "bàn luận chiến sự" — hai bên đồng bộ =====
// App mở 1 đường POST /v1/chat {op:'live', after, ep}: Trạm trả dần, mỗi dòng 1 JSON (dòng trống = còn sống), ~110 giây thì đóng cho app nối lại.
// Gửi tin: POST /v1/chat {op:'send', t} → hiện ngay cho mọi app + đăng lên Discord bằng webhook của kênh (tên trong game, ảnh Steam).
// Tin trên Discord: hỏi kênh 2 giây / lần, CHỈ lúc có người mở app. Không ghi gì vào kho dữ liệu, Trạm khởi động lại thì đọc lại 30 tin gần nhất.
// Chỉ Trạm trên VPS chạy (biến TRAM_LOCAL_HOST); bản Cloudflare cũ trả 'off' → app dùng chat của game như cũ, không tốn lượt Cloudflare.
const CT = { ep: Date.now().toString(36), boot: Date.now(), n: 0, L: [], ids: new Set(), ch: '', ten: '', chAt: 0, wh: null, whAt: 0, whErr: '', last: '', pollAt: 0, busyAt: 0, live: new Map(), lk: 0, err: '', rong: 0, dc: 0, gui: 0, nick: new Map(), av: new Map() };
const CT_WH = 'Viet Nam Ultra chat', CT_DUOI = ' (trong game)', CT_API = 'https://discord.com/api/v10'; // 24/12 18:55 (chủ server): tên đăng lên Discord bỏ chữ "(trong game)" → CT_DUOI chỉ còn để cắt khỏi tin cũ
const ctH = (env) => ({ Authorization: 'Bot ' + env.DISCORD_BOT_TOKEN, 'content-type': 'application/json' });
const ctNgu = (ms) => new Promise((r) => setTimeout(r, ms));
const ctLon = (a, b) => { a = String(a || ''); b = String(b || ''); return a.length !== b.length ? a.length - b.length : a < b ? -1 : a > b ? 1 : 0; }; // so mã tin Discord
function ctOn(env) { return !!(env.TRAM_LOCAL_HOST && env.DISCORD_BOT_TOKEN); }
function ctDc(env, method, path, body) { return fetch(CT_API + path, { method, headers: ctH(env), body: body === undefined ? undefined : JSON.stringify(body), signal: AbortSignal.timeout(6000) }); }
function ctPush(x) { x.n = ++CT.n; CT.L.push(x); if (x.id) CT.ids.add(x.id); while (CT.L.length > 120) { const y = CT.L.shift(); if (y.id) CT.ids.delete(y.id); } return x; }
// kênh: tìm theo tên trong Discord của server (có / không có chữ "bàn luận", không lấy kênh thoại), nhớ 10 phút
async function ctKenh(env) {
  if (CT.ch && Date.now() - CT.chAt < 600e3) return CT.ch;
  if (!CT.ch && Date.now() - CT.chAt < 15e3) return '';
  CT.chAt = Date.now();
  const r = await ctDc(env, 'GET', '/guilds/' + String(env.DISCORD_GUILD || MEM_GUILD) + '/channels'); if (!r.ok) { CT.err = 'ds kenh ' + r.status; return CT.ch; }
  const L = await r.json(), ten = (c) => String(c.name || '').normalize('NFC').toLowerCase();
  const c = (Array.isArray(L) ? L : []).filter((c) => (c.type === 0 || c.type === 5) && /chiến[-\s_]*sự/.test(ten(c))).sort((a, b) => (/bàn[-\s_]*luận/.test(ten(b)) ? 1 : 0) - (/bàn[-\s_]*luận/.test(ten(a)) ? 1 : 0) || a.name.length - b.name.length)[0];
  if (!c) { CT.err = 'khong thay kenh'; return CT.ch; }
  if (CT.ch && CT.ch !== c.id) { CT.last = ''; CT.wh = null; CT.whAt = 0; }
  CT.ch = c.id; CT.ten = c.name; return CT.ch;
}
async function ctTen(env, m) { // tên hiện: biệt danh trong server > tên hiển thị > tên đăng nhập (nhớ 15 phút)
  const a = m.author || {}, k = CT.nick.get(a.id); if (k && Date.now() - k.at < 900e3) return k.v;
  let v = a.global_name || a.username || 'Discord';
  if (m.member && m.member.nick) v = m.member.nick;
  else { try { const r = await ctDc(env, 'GET', '/guilds/' + String(env.DISCORD_GUILD || MEM_GUILD) + '/members/' + a.id); if (r.ok) { const j = await r.json(); if (j && j.nick) v = j.nick; } } catch (e) {} }
  if (CT.nick.size > 500) CT.nick.clear();
  CT.nick.set(a.id, { at: Date.now(), v }); return v;
}
const ctSach = (s, n) => String(s || '').normalize('NFC').replace(/[\u0000-\u001f\u007f\u00ad\u200b-\u200f\u2028-\u202e\u2060-\u2064\ufeff]/g, ' ').replace(/\s+/g, ' ').trim().slice(0, n);
function ctChu(m) { // nội dung tin Discord → 1 dòng chữ
  let t = String(m.content || '');
  for (const u of m.mentions || []) t = t.replaceAll('<@' + u.id + '>', '@' + (u.global_name || u.username)).replaceAll('<@!' + u.id + '>', '@' + (u.global_name || u.username));
  t = t.replace(/<@&\d+>/g, '@vai trò').replace(/<#\d+>/g, '#kênh').replace(/<a?:(\w+):\d+>/g, ':$1:').replace(/<t:\d+(:\w)?>/g, '').replace(/\|\|([^|]+)\|\|/g, '$1').replace(/(\*\*|__|~~|`{1,3})/g, '');
  const n = (m.attachments || []).length; if (n) t += n > 1 ? ' [' + n + ' hình]' : ' [hình]'; if ((m.sticker_items || []).length) t += ' [nhãn dán]';
  return ctSach(t, 300);
}
async function ctNhan(env, m) {
  if (!m || !m.id || CT.ids.has(m.id)) return;
  const at = Date.parse(m.timestamp) || Date.now(), ours = m.webhook_id && CT.wh && m.webhook_id === CT.wh.id;
  if (ours) { if (at > CT.boot) return; const ten = String(m.author && m.author.username || ''); const t = ctChu(m); if (t) ctPush({ id: m.id, at, k: 'g', nm: ctSach(ten.endsWith(CT_DUOI) ? ten.slice(0, -CT_DUOI.length) : ten, 48), t }); return; } // tin trong game trước lúc Trạm khởi động lại
  if (m.webhook_id || (m.author && m.author.bot) || (m.type !== 0 && m.type !== 19)) return;
  const t = ctChu(m); if (!t) { if (!(m.embeds || []).length) CT.rong++; return; } // rỗng = bot chưa được bật quyền đọc nội dung tin
  CT.dc++; ctPush({ id: m.id, at, k: 'd', nm: ctSach(await ctTen(env, m), 48), t });
}
async function ctPoll(env) {
  const now = Date.now(); if (now < CT.pollAt || now - CT.busyAt < 9000) return;
  CT.pollAt = now + 2000; CT.busyAt = now;
  try {
    const ch = await ctKenh(env); if (!ch) return;
    if (!CT.wh) await ctWh(env); // biết trước webhook của mình để khỏi hiện lại tin vừa gửi
    const r = await ctDc(env, 'GET', '/channels/' + ch + '/messages?limit=' + (CT.last ? '50&after=' + CT.last : '30'));
    if (r.status === 429) { let s = 5; try { s = Number((await r.json()).retry_after) || 5; } catch (e) {} CT.pollAt = Date.now() + Math.min(60, s + 1) * 1000; CT.err = 'doc 429'; return; }
    if (!r.ok) { CT.err = 'doc ' + r.status; CT.pollAt = Date.now() + 15e3; if (r.status === 404) { CT.ch = ''; CT.chAt = 0; } return; }
    const M = (await r.json()).sort((a, b) => ctLon(a.id, b.id)); CT.err = '';
    for (const m of M) { await ctNhan(env, m); if (ctLon(m.id, CT.last) > 0) CT.last = m.id; }
  } catch (e) { CT.err = 'doc: ' + String(e && e.message || e).slice(0, 60); CT.pollAt = Date.now() + 5000; } finally { CT.busyAt = 0; }
}
async function ctWh(env) { // webhook của kênh: có sẵn thì dùng, chưa có thì bot tạo (cần quyền Quản lý webhook)
  if (CT.wh || !CT.ch || Date.now() - CT.whAt < 60e3) return CT.wh;
  CT.whAt = Date.now();
  try {
    const r = await ctDc(env, 'GET', '/channels/' + CT.ch + '/webhooks'); if (!r.ok) { CT.whErr = 'webhook ' + r.status; return null; }
    let w = (await r.json()).find((x) => x && x.name === CT_WH && x.token);
    if (!w) { const c = await ctDc(env, 'POST', '/channels/' + CT.ch + '/webhooks', { name: CT_WH }); if (!c.ok) { CT.whErr = 'tao webhook ' + c.status; return null; } w = await c.json(); }
    CT.whErr = ''; return CT.wh = { id: w.id, token: w.token };
  } catch (e) { CT.whErr = 'webhook: ' + String(e && e.message || e).slice(0, 50); return null; }
}
const ctThoat = (t) => t.replace(/([\\*_~`|>#\[\]])/g, '\\$1').replace(/@/g, '@\u200b'); // chữ nguyên văn, không in đậm / không gọi @everyone
async function ctNguoi(env, pl) { // tên trong game + ảnh Steam
  const sid = String(pl.s); let nm = '';
  try { const p = ipFind(await ipPlayers(env), sid); nm = ctSach(p && (p.name || p.persona_name || p.playerName), 40); } catch (e) {}
  if (!nm) nm = ctSach(pl.n, 40) || 'Người chơi ' + sid.slice(-4);
  let av = CT.av.get(sid); if (av === undefined) { av = ''; try { const v = env.KV && await env.KV.get('stav:' + sid); if (v && v !== '-') av = v; else { const s = await steamAvatar(sid, env); if (s) av = s; } } catch (e) {} if (CT.av.size > 500) CT.av.clear(); CT.av.set(sid, av); }
  return { nm, av };
}
async function ctGui(env, pl, b) {
  const sid = String(pl.s), t = ctSach(b.t, 200); if (!t) return [{ ok: false, code: 'rong', message: 'Chưa gõ gì.' }, 200];
  if (throttle('ct1:' + sid, 900)) return [{ ok: false, code: 'nhanh', message: 'Nhắn chậm lại chút.' }, 200];
  const now = Date.now(), G = (CT.nh = CT.nh || new Map()), l = (G.get(sid) || []).filter((x) => now - x < 15e3); if (l.length >= 7) return [{ ok: false, code: 'nhanh', message: 'Nhắn nhanh quá, đợi vài giây nhé.' }, 200];
  l.push(now); if (G.size > 1000) G.clear(); G.set(sid, l);
  const p = await ctNguoi(env, pl), x = ctPush({ at: now, k: 'g', nm: p.nm, t, sid }); CT.gui++;
  let dc = false;
  try {
    if (!CT.ch) await ctKenh(env);
    const w = await ctWh(env); let ten = p.nm.replace(/discord|clyde/gi, (s) => s[0] + '.' + s.slice(1)).slice(0, 80);
    for (let i = 0; i < 2 && !dc && CT.ch; i++) {
      const r = w ? await fetch(CT_API + '/webhooks/' + w.id + '/' + w.token + '?wait=true', { method: 'POST', headers: { 'content-type': 'application/json' }, body: JSON.stringify({ username: ten, avatar_url: p.av || undefined, content: ctThoat(t), allowed_mentions: { parse: [] }, flags: 4 }), signal: AbortSignal.timeout(6000) })
        : await ctDc(env, 'POST', '/channels/' + CT.ch + '/messages', { content: '**' + ctThoat(ten) + ':** ' + ctThoat(t), allowed_mentions: { parse: [] }, flags: 4 });
      if (r.ok) { const j = await r.json().catch(() => null); if (j && j.id) { x.id = j.id; CT.ids.add(j.id); } dc = true; break; }
      if (r.status === 404 && w) { CT.wh = null; CT.whAt = 0; break; }
      if (r.status === 400 && w && i === 0) { ten = 'Người chơi ' + sid.slice(-4); continue; } // Discord không nhận tên này (tên bị cấm) → đăng lại bằng tên thay
      if (r.status !== 429) { CT.whErr = 'gui ' + r.status; break; }
      let s = 1; try { s = Number((await r.json()).retry_after) || 1; } catch (e) {} if (s > 5) break; await ctNgu(s * 1000 + 100);
    }
  } catch (e) { CT.whErr = 'gui: ' + String(e && e.message || e).slice(0, 50); }
  return [{ ok: true, n: x.n, dc }, 200];
}
const ctRow = (x, sid) => JSON.stringify({ n: x.n, at: x.at, k: x.k, nm: x.nm, t: x.t, me: x.sid === sid || undefined });
function ctLive(env, pl, b, ctx, origin) {
  const { readable, writable } = new TransformStream(), w = writable.getWriter(), E = new TextEncoder(), sid = String(pl.s), ma = ++CT.lk, ghi = (s) => w.write(E.encode(s + '\n'));
  const chay = (async () => {
    let from = b.ep === CT.ep ? Math.max(0, Math.floor(Number(b.after)) || 0) : 0, den = Date.now() + 110e3, nhip = Date.now(), dut = false; w.closed.then(() => { dut = true; }, () => { dut = true; }); // app đóng đường → thôi ngay
    try {
      CT.live.set(ma, Date.now()); await ctPoll(env); for (let i = 0; i < 40 && !CT.ch && CT.busyAt; i++) await ctNgu(100);
      await ghi(JSON.stringify({ ok: true, ep: CT.ep, now: Date.now(), ten: CT.ten, kenh: !!CT.ch }));
      while (Date.now() < den && !dut) {
        CT.live.set(ma, Date.now()); ctPoll(env).catch(() => {});
        const R = CT.L.filter((x) => x.n > from);
        if (R.length) { from = R[R.length - 1].n; nhip = Date.now(); await ghi(R.map((x) => ctRow(x, sid)).join('\n')); }
        else if (Date.now() - nhip > 6e3) { nhip = Date.now(); await ghi(''); }
        await ctNgu(300);
      }
    } catch (e) {} finally { CT.live.delete(ma); try { await w.close(); } catch (e) {} }
  })();
  try { ctx.waitUntil(chay); } catch (e) {}
  return new Response(readable, { headers: { 'Content-Type': 'application/x-ndjson; charset=utf-8', 'Cache-Control': 'no-store', 'X-Accel-Buffering': 'no', 'Access-Control-Allow-Origin': origin, Vary: 'Origin' } });
}
function ctTinhTrang(env) { let live = 0; const now = Date.now(); for (const [k, v] of CT.live) { if (now - v < 4000) live++; else CT.live.delete(k); } return { bat: ctOn(env), kenh: CT.ten || null, webhook: !!CT.wh, app_dang_nghe: live, tin: CT.n, tu_discord: CT.dc, tu_game: CT.gui, tin_rong: CT.rong, loi: CT.err || undefined, loi_gui: CT.whErr || undefined }; }

export default {
  async fetch(req, env, ctx) {
    const url = new URL(req.url), origin = req.headers.get('Origin') || '';
    if (env.TRAM_LOCAL_HOST && RCON_HOST !== env.TRAM_LOCAL_HOST) { RCON_HOST = env.TRAM_LOCAL_HOST; RELAY_HOST = env.TRAM_LOCAL_HOST; } // 14/12: chỉ Trạm VPS
    try { if (ctx && ctx.waitUntil && Date.now() - rbgAt >= 5e3) ctx.waitUntil(rbGuardTick(env).catch(() => {})); } catch (e) {} // 21/12: giữ đúng % con Tự động trùng sinh vừa lấy khỏi kho
    if (url.pathname === '/v1/_mig' && req.method === 'POST') return migApi(env, req); // 14/12: chuyển nhà sang Trạm VPS
    if (url.pathname === '/v1/_airun' && req.method === 'POST') return aiRelayApi(env, req); // 14/12: Trạm VPS nhờ chạy AI
    if (url.pathname === '/v1/_steam' && req.method === 'POST') return steamRelayApi(env, req); // 14/12: Trạm VPS nhờ hỏi Steam
    { const mm = await migMode(env); if (mm) { const r = await migGate(env, req, url, mm); if (r) return r; } }
    if (!garRetroChk && ctx && ctx.waitUntil) { try { ctx.waitUntil(garRetroOnce(env).catch(() => {})); } catch (e) {} } // 17/12 20:55: cộng bù +2 chỗ gara cho đơn Tự Động Nuôi 30 ngày bị trượt (1 lần)
    if (!fix2012Chk && ctx && ctx.waitUntil) { try { ctx.waitUntil(fix2012Once(env).catch(() => {})); } catch (e) {} } // 20/12 14:43: cấp tay 37 chỗ gara + 30 ngày Tự Động Nuôi (1 lần)
    if (!fix1712Chk && ctx && ctx.waitUntil) { try { ctx.waitUntil(fix1712Once(env).catch(() => {})); } catch (e) {} } // 17/12 00:25: gỡ Tự Động Nuôi NH2 duyệt nhầm (1 lần)
    if (!altUndoChk && ctx && ctx.waitUntil) { try { ctx.waitUntil(altUndoOnce(env).catch(() => {})); } catch (e) {} } // 13/12 20:10: huỷ đơn NH2 duyệt nhầm (1 lần)
    HOT_PEER.env = env; HOT_PEER.ctx = ctx; HOT_PEER.host = url.hostname; // 13/12 tối: báo "máy chủ đang chặn" sang tên miền còn lại
    if (req.method === 'POST' && url.pathname === '/v1/iphot') return await hotRecv(env, req);
    if (req.method === 'GET' && (url.pathname === '/favicon.ico' || url.pathname === '/apple-touch-icon.png') && env.ASSETS) { const r = await env.ASSETS.fetch(new Request(new URL(url.pathname, url.origin))); return new Response(r.body, { status: r.status, headers: { 'content-type': url.pathname.endsWith('.ico') ? 'image/x-icon' : 'image/png', 'cache-control': 'public, max-age=86400' } }); } // 13/12: icon tab trình duyệt cho mọi tên miền của Trạm (chữ V lục giác giống icon app)
    if (/^shop\./i.test(url.hostname)) { try { return await webShop(env, req, url, ctx); } catch (e) { return new Response('Lỗi trạm.', { status: 500 }); } } // 8/12: shop.vietnamultra.com
    if (req.method === 'OPTIONS') return new Response(null, { status: ALLOW_ORIGINS.includes(origin) ? 204 : 403, headers: cors(origin) });
    // 12/12: TÊN MIỀN CHÍNH vietnamultra.com — trang chủ chuyển từ vietnamultra.cloud về đây (web cũ của Synstack đã bỏ hẳn).
    //  · /api/* → 503: bản app rất cũ còn dò https://vietnamultra.com/api/me, thấy 200 hay 4xx là tưởng web cũ sống lại rồi tải trang thật
    //    (hỏng app); thấy 5xx thì nó ở yên chế độ không có web.
    //  · /live, /auth/… (đường dẫn của web cũ) → trả luôn trang chủ, KHÔNG chuyển hướng: cửa sổ đăng nhập Steam của app chờ địa chỉ
    //    https://vietnamultra.com/live#vnsl=<mã> đứng yên ở đúng tên miền này (steamRoute trả người chơi về địa chỉ đó).
    const isCom = /^(www\.)?vietnamultra\.com$/i.test(url.hostname);
    if (isCom && /^\/api(\/|$)/i.test(url.pathname)) return new Response('{"ok":false,"offline":true,"error":"website_offline"}', { status: 503, headers: { 'content-type': 'application/json; charset=utf-8', 'cache-control': 'no-store' } });
    // 8/12: trang tải đẹp: app.vietnamultra.com (hoặc /tai) → trang 2 nút TẢI LAUNCHER + TẢI OVERLAY; /tai/overlay → bản app mới nhất trên GitHub
    if (req.method === 'GET') {
      const isApp = /^app\./i.test(url.hostname), pth = url.pathname.replace(/\/+$/, '').toLowerCase();
      if (/^(www\.)?vietnamultra\.(cloud|com)$/i.test(url.hostname) && pth === '') return await langPage(env, req, url, HOME_PAGE, HOME_PAGE_EN); // 20/12: tiếng Việt / tiếng Anh theo quốc gia (hoặc nút VI · EN) // 8/12: trang chủ (.cloud tạm) · 12/12: vietnamultra.com
      if (isCom && /^\/(live|auth|games|garage|profile|map|leaderboard|downloads)(\/|$)/.test(pth)) return await langPage(env, req, url, HOME_PAGE, HOME_PAGE_EN); // 12/12: đường dẫn web cũ → trang chủ, không chuyển hướng
      if ((isApp && (pth === '' || pth === '/tai')) || pth === '/tai') return await langPage(env, req, url, APP_PAGE, APP_PAGE_EN);
      if ((isApp && pth === '/overlay') || pth === '/tai/overlay') {
        return Response.redirect('https://github.com/cokhigialai-pixel/vnut-auto-nuoi/blob/main/release/VNUT-AutoNuoi.exe', 302); // 9/12: Spamhaus — không phát .exe thẳng từ tên miền, dẫn qua trang GitHub
      }
      if ((isApp && pth === '/launcher') || pth === '/tai/launcher') return Response.redirect(url.origin + '/tai', 302); // 9/12: bỏ Launcher Synstack (Spamhaus), về trang hướng dẫn
    }
    if (url.pathname === '/v1/ping') return out({ ok: true, v: V, ready: !!env.SQM_KEY }, 200, origin);
    if (Date.now() - fixNmAt > 10 * 60e3) { try { ctx.waitUntil(fixBadNames(env).catch(() => {})); } catch (e) {} } // 7/12: sửa tên [object Object]
    if (!annDone) { try { ctx.waitUntil(annTick(env).catch(() => {})); } catch (e) {} } // 7/12: thông báo hẹn giờ
    if (req.method === 'GET' && url.pathname === '/v1/ann') { let r = {}; try { r = await annTick(env); } catch (e) { r = { err: String(e && e.message || e).slice(0, 80) }; } return out(Object.assign({ ok: true, id: ANN.id, at: new Date(ANN.at).toISOString() }, r), 200, origin); }
    // Thanh toán tự động: SePay gọi thẳng (không có Origin, xác thực bằng khoá API trong header)
    if (req.method === 'POST' && url.pathname === '/v1/pay/sepay') { try { return await paySepay(env, req); } catch (e) { return new Response(JSON.stringify({ success: false, message: String(e && e.message || e) }), { status: 500, headers: { 'Content-Type': 'application/json' } }); } }
    // khoá công khai bán hàng của Trạm (app nhúng để kiểm mã mua) — lần đầu gọi thì Trạm tự tạo khoá
    if (req.method === 'POST' && url.pathname === '/v1/discord/interactions') { try { return await dsInteract(env, req, ctx); } catch (e) { return new Response(JSON.stringify({ type: 4, data: { flags: 64, content: 'Trạm lỗi: ' + String(e && e.message || e).slice(0, 120) } }), { headers: { 'content-type': 'application/json' } }); } }
    if (req.method === 'GET' && url.pathname === '/v1/shop/pub') { try { const k = await shopKey(env, true); return out(k ? { ok: true, x: k.x, y: k.y } : { ok: false, message: 'Trạm chưa có KV.' }, 200, origin); } catch (e) { return out({ ok: false, message: String(e && e.message || e) }, 500, origin); } }
    // 6/12: đăng nhập Steam KHÔNG cần website (dùng khi vietnamultra.com sập) — Steam OpenID trả về Trạm, Trạm kiểm với Steam
    if (req.method === 'POST' && url.pathname === '/v1/steam/renew') { try { return await steamRenew(env, req, origin); } catch (e) { return out({ ok: false, message: String(e && e.message || e) }, 500, origin); } }
    if (req.method === 'GET' && /^\/v1\/steam\/(login|cb|who)$/.test(url.pathname)) { try { return await steamRoute(env, req, url, origin); } catch (e) { return out({ ok: false, message: String(e && e.message || e) }, 500, origin); } }
    // 12/12 khuya: liên kết Discord (trang Ủy quyền chính thức của Discord, PKCE) — thay trang của web cũ
    if (req.method === 'GET' && /^\/v1\/dc\/(app|go|cb)$/.test(url.pathname)) { try { return await dcRoute(env, req, url); } catch (e) { try { await dcLog(env, 'route: ' + String(e && e.message || e)); } catch (x) {} return dcPage('err', 'Có lỗi', 'Thử lại sau ít phút.'); } }
    if (req.method === 'POST' && url.pathname === '/v1/pay/paypal') {
      if (!ALLOW_ORIGINS.includes(origin)) return out({ ok: false, code: 'bad_origin', message: 'Nguồn gửi không được phép.' }, 403, origin);
      if (ipLimited(req.headers.get('CF-Connecting-IP') || 'x')) return out({ ok: false, code: 'rate', message: 'Gửi quá nhanh — thử lại sau 1 phút.' }, 429, origin);
      try { const [r, st] = await ppCreate(env, await req.json()); return out(r, st, origin); } catch (e) { return out({ ok: false, message: 'PayPal lỗi: ' + String(e && e.message || e).slice(0, 120) }, 502, origin); }
    }
    if (req.method === 'GET' && /^\/v1\/paypal\/(return|cancel)$/.test(url.pathname)) { try { return await ppReturn(env, url); } catch (e) { return ppHtml('Có lỗi khi xác nhận PayPal', 'Tiền chưa bị trừ nếu PayPal chưa báo thành công. Thử lại trong app hoặc báo admin. (' + String(e && e.message || e).slice(0, 80) + ')', false); } }
    if (req.method === 'POST' && url.pathname === '/v1/pay/alt') {
      if (!ALLOW_ORIGINS.includes(origin)) return out({ ok: false, code: 'bad_origin', message: 'Nguồn gửi không được phép.' }, 403, origin);
      if (ipLimited(req.headers.get('CF-Connecting-IP') || 'x')) return out({ ok: false, code: 'rate', message: 'Gửi quá nhanh — thử lại sau 1 phút.' }, 429, origin);
      try { const [r, st] = await payAltPick(env, await req.json()); return out(r, st, origin); } catch (e) { return out({ ok: false, message: String(e && e.message || e) }, 500, origin); }
    }
    if (req.method === 'POST' && /^\/v1\/quest\/(state|claim)$/.test(url.pathname)) {
      if (!ALLOW_ORIGINS.includes(origin)) return out({ ok: false, code: 'bad_origin', message: 'Nguồn gửi không được phép.' }, 403, origin);
      if (ipLimited(req.headers.get('CF-Connecting-IP') || 'x')) return out({ ok: false, code: 'rate', message: 'Gửi quá nhanh — thử lại sau 1 phút.' }, 429, origin);
      let qb = {}; try { qb = await req.json(); } catch (e) { return out({ ok: false, message: 'Sai dữ liệu.' }, 400, origin); }
      if (!qb || typeof qb !== 'object' || Array.isArray(qb)) return out({ ok: false, message: 'Sai dữ liệu.' }, 400, origin);
      try { const [r, st] = await questApi(env, url.pathname.slice(10), qb); return out(r, st, origin); } catch (e) { return out({ ok: false, message: 'Lỗi trạm: ' + (e && e.message || e) }, 500, origin); }
    }
    if (req.method === 'POST' && /^\/v1\/ai\/(ask|info|tts)$/.test(url.pathname)) { // 7/12: trợ lý AI
      if (!ALLOW_ORIGINS.includes(origin)) return out({ ok: false, code: 'bad_origin', message: 'Nguồn gửi không được phép.' }, 403, origin);
      const aip = req.headers.get('CF-Connecting-IP') || 'x';
      if (ipLimited(aip)) return out({ ok: false, code: 'rate', message: 'Gửi quá nhanh — thử lại sau 1 phút.' }, 429, origin);
      let ab = {}; try { ab = await req.json(); } catch (e) { return out({ ok: false, message: 'Sai dữ liệu.' }, 400, origin); }
      if (!ab || typeof ab !== 'object' || Array.isArray(ab)) return out({ ok: false, message: 'Sai dữ liệu.' }, 400, origin);
      try { const [r, st] = url.pathname.endsWith('/ask') ? await aiAsk(env, ab, aip) : url.pathname.endsWith('/tts') ? await aiTts(env, ab) : await aiInfo(env, ab); return out(r, st, origin); } catch (e) { return out({ ok: false, message: 'Lỗi trạm: ' + (e && e.message || e) }, 500, origin); }
    }
    if (req.method === 'POST' && url.pathname === '/v1/rexheal') { // 7/12: T-Rex đánh xong hồi máu (mọi người dùng app)
      if (!ALLOW_ORIGINS.includes(origin)) return out({ ok: false, code: 'bad_origin', message: 'Nguồn gửi không được phép.' }, 403, origin);
      if (ipLimited(req.headers.get('CF-Connecting-IP') || 'x')) return out({ ok: false, code: 'rate', message: 'Gửi quá nhanh — thử lại sau 1 phút.' }, 429, origin);
      let rb = {}; try { rb = await req.json(); } catch (e) { return out({ ok: false, message: 'Sai dữ liệu.' }, 400, origin); }
      try { const [r, st] = await rexHeal(env, rb); return out(r, st, origin); } catch (e) { return out({ ok: false, message: 'Lỗi trạm: ' + (e && e.message || e) }, 500, origin); }
    }
    if (req.method === 'GET' && url.pathname === '/v1/mem/check') { try { const [r, st] = await memCheck(env); return out(r, st, origin); } catch (e) { return out({ ok: false, message: String(e && e.message || e) }, 500, origin); } }
    if (req.method === 'POST' && /^\/v1\/mem\/(new|info|coupon)$/.test(url.pathname)) {
      if (!ALLOW_ORIGINS.includes(origin)) return out({ ok: false, code: 'bad_origin', message: 'Nguồn gửi không được phép.' }, 403, origin);
      if (ipLimited(req.headers.get('CF-Connecting-IP') || 'x')) return out({ ok: false, code: 'rate', message: 'Gửi quá nhanh — thử lại sau 1 phút.' }, 429, origin);
      let mb = {}; try { mb = await req.json(); } catch (e) { return out({ ok: false, message: 'Sai dữ liệu.' }, 400, origin); }
      if (!mb || typeof mb !== 'object' || Array.isArray(mb)) return out({ ok: false, message: 'Sai dữ liệu.' }, 400, origin);
      try { if (ctx && ctx.waitUntil) ctx.waitUntil(memSweep(env).then(() => ultraProbe(env)).then(() => ultraSweep(env))); } catch (e) {}
      try { const [r, st] = url.pathname.endsWith('/new') ? await memNew(env, mb) : url.pathname.endsWith('/coupon') ? await memCoupon(env, mb) : await memInfo(env, mb); return out(r, st, origin); } catch (e) { return out({ ok: false, message: 'Lỗi trạm: ' + (e && e.message || e) }, 500, origin); }
    }
    if (req.method === 'POST' && /^\/v1\/pay\/(new|status|info|mine|trial)$/.test(url.pathname)) {
      if (!ALLOW_ORIGINS.includes(origin)) return out({ ok: false, code: 'bad_origin', message: 'Nguồn gửi không được phép.' }, 403, origin);
      if (ipLimited(req.headers.get('CF-Connecting-IP') || 'x')) return out({ ok: false, code: 'rate', message: 'Gửi quá nhanh — thử lại sau 1 phút.' }, 429, origin);
      try { if (ctx && ctx.waitUntil) ctx.waitUntil(memSweep(env).then(() => ultraProbe(env)).then(() => ultraSweep(env))); } catch (e) {}
      let pb = {}; try { pb = await req.json(); } catch (e) { return out({ ok: false, message: 'Sai dữ liệu.' }, 400, origin); }
      if (!pb || typeof pb !== 'object' || Array.isArray(pb)) return out({ ok: false, message: 'Sai dữ liệu.' }, 400, origin);
      try {
        const w = url.pathname.slice(8), [r, st] = w === 'new' ? await payNew(env, pb) : w === 'status' ? await payStatus(env, pb) : w === 'mine' ? await payMine(env, pb) : w === 'trial' ? await payTrial(env, pb, req.headers.get('CF-Connecting-IP')) : await payInfo(env, pb);
        return out(r, st, origin);
      } catch (e) { return out({ ok: false, message: 'Lỗi trạm: ' + (e && e.message || e) }, 500, origin); }
    }
    // Thông tin bản cập nhật app (tệp tĩnh đẩy cùng mỗi lần phát hành, đã ký bằng khoá chủ) — app đọc ở đây trước GitHub (GitHub hay giới hạn lượt)
    if (req.method === 'GET' && /^\/ds\/[a-z0-9-]+\.jpg$/.test(url.pathname) && env.ASSETS) { const r = await env.ASSETS.fetch(new Request(new URL(url.pathname, url.origin))); return new Response(r.body, { status: r.status, headers: { 'content-type': 'image/jpeg', 'cache-control': 'public, max-age=86400' } }); }
    if (req.method === 'GET' && url.pathname === '/ds/huongdan-tai.mp3' && env.ASSETS) { const r = await env.ASSETS.fetch(new Request(new URL(url.pathname, url.origin))); return new Response(r.body, { status: r.status, headers: { 'content-type': 'audio/mpeg', 'cache-control': 'public, max-age=3600' } }); } // 8/12: giọng nói hướng dẫn tải trên trang app.vietnamultra.com // 6/12: ảnh cho cửa hàng Discord
    if (req.method === 'GET' && url.pathname === '/latest.json' && env.ASSETS) {
      const r = await env.ASSETS.fetch(new Request(new URL('/latest.json', url.origin)));
      return new Response(r.body, { status: r.status, headers: { 'Content-Type': 'application/json', 'Cache-Control': 'no-store' } });
    }
    // chẩn đoán (không trả dữ liệu người chơi): khoá Synstack của Trạm có đọc được RCON không
    // 7/12: số người đang chơi đọc thẳng từ máy chủ (RCON playerlist), giữ 8 giây dùng chung cho mọi người — app hiện "ĐANG CHƠI" nhanh hơn web
    if (req.method === 'GET' && url.pathname === '/v1/dgdbg') { try { return out(await dgDebug(env), 200, origin); } catch (e) { return out({ ok: false, message: String(e && e.message || e).slice(0, 120) }, 200, origin); } }
    if (req.method === 'GET' && url.pathname === '/v1/dcinfo') { // 9/12: số thành viên/online của Discord (cho trang chủ), giữ 10 phút
      try { if (!globalThis.__dci || Date.now() - globalThis.__dci.at > 600e3) { const r = await fetch('https://discord.com/api/v10/invites/auMvsVyMjf?with_counts=true', { headers: Object.assign({ 'User-Agent': 'DiscordBot (https://vietnamultra.cloud, 1.0)' }, env.DISCORD_BOT_TOKEN ? { Authorization: 'Bot ' + env.DISCORD_BOT_TOKEN } : {}) }); const j = await r.json(); if (j && j.approximate_member_count) { let ch = [], vc = []; try { const r2 = await fetch('https://discord.com/api/v10/guilds/' + MEM_GUILD + '/channels', { headers: { Authorization: 'Bot ' + env.DISCORD_BOT_TOKEN } }); const L = await r2.json(); if (Array.isArray(L)) { const hid = x => (x.permission_overwrites || []).some(o => o.id === MEM_GUILD && (Number(o.deny) & 1024)); const byId = {}; L.forEach(x => byId[x.id] = x); const pub = L.filter(x => !hid(x) && !(x.parent_id && byId[x.parent_id] && hid(byId[x.parent_id]))).sort((a, b) => ((byId[a.parent_id] || {}).position || 0) - ((byId[b.parent_id] || {}).position || 0) || a.position - b.position); ch = pub.filter(x => x.type === 0 || x.type === 5).slice(0, 5).map(x => String(x.name).slice(0, 28)); vc = pub.filter(x => x.type === 2).slice(0, 1).map(x => String(x.name).slice(0, 28)); } } catch (e) {} globalThis.__dci = { at: Date.now(), v: { ok: true, m: j.approximate_member_count, o: j.approximate_presence_count || 0, n: String((j.guild && j.guild.name) || 'Viet Nam Ultra').slice(0, 40), ch, vc } }; } }
        return out(globalThis.__dci ? globalThis.__dci.v : { ok: false }, 200, origin); } catch (e) { return out({ ok: false }, 200, origin); }
    }
    if (req.method === 'GET' && url.pathname === '/v1/relaypub') { // 10/12: khoá CÔNG KHAI để trạm chuyển tiếp sát thương trên VPS kiểm vé (không bí mật)
      try { const k = await relayKey(env); return out(k ? { ok: true, x: k.x, y: k.y } : { ok: false }, 200, origin); } catch (e) { return out({ ok: false }, 200, origin); }
    }
    if (req.method === 'GET' && url.pathname === '/v1/health') { try { return out(await healthNow(env), 200, origin); } catch (e) { return out({ ok: false, message: String(e && e.message || e).slice(0, 120) }, 200, origin); } } // 13/12 tối: tình trạng tải
    if (req.method === 'GET' && url.pathname === '/v1/geo') { // 20/12: quốc gia theo IP → app tự chọn tiếng Việt (VN) / tiếng Anh
      let c = ''; try { c = await geoCountry(env, req, url); } catch (e) {}
      return out({ ok: true, c }, 200, origin);
    }
    if (req.method === 'GET' && url.pathname === '/v1/online') {
      try { if (ctx && ctx.waitUntil && !/pages\.dev$/i.test(url.hostname)) ctx.waitUntil(dcFeedBg(env).catch(() => {})); } catch (e) {} // chỉ Trạm trên VPS chạy bot (bản Cloudflare cũ không chạy → không đăng trùng) // 20/12: bot Discord — tin hạ gục vào #killfeed
      try { const v0 = await onlineNow(env), bn = await baitOnline(env), dn = baitMem.d || 0, v = bn + dn > 0 && v0 && v0.n != null ? Object.assign({}, v0, { n: v0.n + bn + dn, real: v0.n + dn }) : v0; if (/^[12]$/.test(url.searchParams.get('av') || '')) { let av = [], gx = null, xs = null; try { av = await onlineAv(env, url.searchParams.get('av') === '2' ? 2 : 1); } catch (e) {} try { gdBg(env, ctx); gx = await gdOnlineTags(env); } catch (e) {} try { xs = await xsOnline(env); } catch (e) {} let rs = null; try { rs = await rsOnline(env); } catch (e) {} return out(Object.assign({}, v, { av, gt: gx ? gx.gt : [], gw: gx ? gx.gw : [], xs, rs }), 200, origin); } return out(v, 200, origin); } catch (e) { return out({ ok: false, message: String(e && e.message || e).slice(0, 80) }, 200, origin); }
    }
    if (req.method === 'GET' && url.pathname === '/v1/rconok') {
      if (env.RCON_PASS) { try { const t = await rconQuery(env, 0x40, ''); return out({ ok: true, direct: true, bytes: t.length, n: (t.match(/7656119\d{10}/g) || []).length }, 200, origin); } catch (e) { return out({ ok: false, direct: true, message: String(e && e.message || e).slice(0, 120) }, 200, origin); } }
      if (SYN_RCON_OFF) return out({ ok: false, off: true, message: 'Tạm tắt hỏi máy chủ qua RCON (thử nghiệm giảm lag).' }, 200, origin);
      try { const r = await api(env, 'GET', '/rcon/players'), d = r.data || {}, L = d.players || d.data || d; return out({ ok: r.status < 300, status: r.status, n: Array.isArray(L) ? L.length : null, err: r.status >= 300 ? errMsg(r) : undefined }, 200, origin); } catch (e) { return out({ ok: false, message: String(e && e.message || e) }, 200, origin); }
    }
    // Cột mốc dịch chuyển đang mở (tên khu vực + mã dịch chuyển trên web, hết hạn sau vài phút) — GET, không cần mã
    if (req.method === 'GET' && url.pathname === '/v1/beacons') {
      let L = []; try { L = ((env.KV && (await env.KV.get('beacons', 'json'))) || []).filter((x) => x && x.exp > Date.now()); } catch (e) {}
      return out({ ok: true, beacons: L.map((x) => ({ name: x.name, code: x.code, left: Math.floor((x.exp - Date.now()) / 1000) })) }, 200, origin);
    }
    // Chế độ ăn + món ăn được của 1 loài (thông tin công khai của Synstack, nhớ 6 giờ) — GET, không cần mã
    if (req.method === 'GET' && url.pathname === '/v1/foods') {
      try { const [r, st] = await speciesFoods(env, String(url.searchParams.get('sp') || '')); return out(r, st, origin); } catch (e) { return out({ ok: false, message: 'Lỗi trạm: ' + (e && e.message || e) }, 500, origin); }
    }
    // Giờ trong game (ước tính) — GET, không cần mã, nhớ 60 giây
    if (req.method === 'GET' && url.pathname === '/v1/giftlog') { // z44: chẩn đoán nhận quà (Steam ID chỉ còn 5 số cuối)
      let L = []; try { L = (await env.KV.get('giftlog', 'json')) || []; } catch (e) {}
      return out({ ok: true, log: L.map((x) => Object.assign({}, x, { s: String(x.s || '').slice(-5), t: new Date(x.at + 7 * 3600e3).toISOString().slice(11, 19) })) }, 200, origin);
    }
    if (req.method === 'GET' && url.pathname === '/v1/clock') {
      try { const [r, st] = await gameClock(env); return out(r, st, origin); } catch (e) { return out({ ok: false, message: 'Lỗi trạm: ' + (e && e.message || e) }, 500, origin); }
    }
    // Bảng tin hạ gục trực tiếp (thông tin công khai như bảng hạ gục trên web) — GET, không cần mã
    if (req.method === 'GET' && (url.pathname === '/v1/kills' || url.pathname === '/v1/kfraw')) {
      try { const [r, st] = await killsConsole(env, url.pathname === '/v1/kfraw'); return out(r, st, origin); } catch (e) { return out({ ok: false, message: 'Lỗi trạm: ' + (e && e.message || e) }, 500, origin); }
    }
    // 8/12: KẾ TOÁN trên điện thoại — trang tĩnh /kt + lệnh /v1/kt (chỉ nhận từ chính trang Trạm)
    if (req.method === 'GET' && url.pathname === '/kt/steam') { try { return await ktSteamBack(env, url); } catch (e) { return Response.redirect(url.origin + '/kt/?err=' + encodeURIComponent('Lỗi trạm khi đăng nhập Steam.'), 302); } }
    if (req.method === 'GET' && (url.pathname === '/kt' || url.pathname.startsWith('/kt/'))) { const r = await ktFile(env, url); if (r) return r; }
    if (req.method === 'GET' && (url.pathname === '/ql' || url.pathname.startsWith('/ql/'))) { const r = await qlFile(env, url); if (r) return r; } // 13/12: app quản lý
    if (req.method === 'POST' && (url.pathname === '/v1/kt' || url.pathname === '/v1/kt/pair' || url.pathname === '/v1/kt/steam')) {
      if (origin !== url.origin) return out({ ok: false, code: 'bad_origin', message: 'Nguồn gửi không được phép.' }, 403, origin);
      if (ipLimited(req.headers.get('CF-Connecting-IP') || 'x')) return out({ ok: false, code: 'rate', message: 'Gửi quá nhanh — thử lại sau 1 phút.' }, 429, origin);
      if (Number(req.headers.get('Content-Length') || 0) > 12000) return out({ ok: false, message: 'Dữ liệu quá lớn.' }, 413, origin); // 13/12: 4096 → 12000 (lịch vùng x8 của app quản lý)
      let kb = null; try { kb = await req.json(); } catch (e) {} if (!kb || typeof kb !== 'object' || Array.isArray(kb)) return out({ ok: false, message: 'Sai dữ liệu.' }, 400, origin);
      try { const [r, st] = url.pathname === '/v1/kt/pair' ? await ktPairNew(env, kb, req.headers.get('CF-Connecting-IP')) : url.pathname === '/v1/kt/steam' ? await ktSteamStart(env, kb, req.headers.get('CF-Connecting-IP'), url.origin) : await ktApi(env, kb); return new Response(JSON.stringify(r), { status: st, headers: { 'Content-Type': 'application/json; charset=utf-8', 'Cache-Control': 'no-store' } }); }
      catch (e) { return out({ ok: false, message: 'Lỗi trạm: ' + (e && e.message || e) }, 500, origin); }
    }
    if (req.method !== 'POST' || !/^\/v1\/(feed|mut|mutlive|garage|care|grow|sex|svc|notify|tp|tppt|pos|del|zones|info|me|snap|restore|psnap|pfix|guard|admin|pvp|entomb|danger|near|winheal|rfsnap|refund|autofreeze|gbet|gstart|gscore|gtop|gmis|gwal|gmine|gcrash|tl|shop|da|gift|giftprime|species|guild|xs|dc|perf|chat|ip[a-z0-9]+)$/.test(url.pathname)) return out({ ok: false, message: 'Không có.' }, 404, origin);
    // 1) Chỉ nhận yêu cầu gửi từ trang vietnamultra.com (app chạy trên trang này)
    if (!ALLOW_ORIGINS.includes(origin)) return out({ ok: false, code: 'bad_origin', message: 'Nguồn gửi không được phép.' }, 403, origin);
    // 2) Giới hạn tần suất theo IP
    if (url.pathname === '/v1/da' ? daLimited(req.headers.get('CF-Connecting-IP') || 'x') : ipLimited(req.headers.get('CF-Connecting-IP') || 'x')) return out({ ok: false, code: 'rate', message: 'Gửi quá nhanh — thử lại sau 1 phút.' }, 429, origin);
    if (Number(req.headers.get('Content-Length') || 0) > 8192) return out({ ok: false, message: 'Dữ liệu quá lớn.' }, 413, origin);
    let b = {};
    try { b = await req.json(); } catch (e) { return out({ ok: false, message: 'Sai dữ liệu.' }, 400, origin); }
    if (!b || typeof b !== 'object' || Array.isArray(b)) return out({ ok: false, message: 'Sai dữ liệu.' }, 400, origin);
    // 3) Lệnh của chủ server (ký bằng khoá chủ)
    if (url.pathname === '/v1/admin') { try { const [r, st] = await admin(env, b); return out(r, st, origin); } catch (e) { return out({ ok: false, message: 'Lỗi trạm: ' + (e && e.message || e) }, 500, origin); } }
    if (!env.SQM_KEY && url.pathname !== '/v1/me' && url.pathname !== '/v1/da' && url.pathname !== '/v1/dc' && !(env.ISLEPILOT_API_KEY && /^\/v1\/(shop|svc|care|feed|mutlive|notify|info|zones|tp|tppt|grow|sex|guild|xs)$/.test(url.pathname)) && url.pathname !== '/v1/chat' && !/^\/v1\/ip/.test(url.pathname)) return out({ ok: false, code: 'no_key', message: 'Trạm chưa được cài khoá API.' }, 503, origin); // 9/12: /v1/me đọc RCON, không cần Synstack
    // 4) Mã kích hoạt: chữ ký khoá chủ + còn hạn + chưa bị thu hồi / cấm
    const pl = await verifyCode(b.code, env);
    if (!pl) return out({ ok: false, code: 'bad_code', message: 'Mã kích hoạt không hợp lệ hoặc đã hết hạn.' }, 403, origin);
    const S = await getSec(env);
    if (S.ban.includes(String(pl.s))) return out({ ok: false, code: 'banned', message: 'Steam ID này đã bị chủ server khoá khỏi trạm.' }, 403, origin);
    if (S.rev.includes(String(pl.s) + ':' + Number(pl.i))) return out({ ok: false, code: 'bad_code', message: 'Mã kích hoạt này đã bị thu hồi.' }, 403, origin);
    if (S.paused) return out({ ok: false, code: 'paused', message: 'Trạm đang tạm dừng (chủ server bảo trì).' }, 503, origin);
    { const g = await autoGate(env, pl, S, url.pathname); if (g) return out(g[0], g[1], origin); } // z35: hết 5 ngày dùng thử
    try { const g = await dtGate(env, String(pl.s), url.pathname, b); if (g) return out(g[0], g[1], origin); } catch (e) {} // 23/12: đang ở trong đấu trường
    if (url.pathname === '/v1/chat') { // 24/12: khung chat trong game ↔ Discord
      if (!ctOn(env)) return out({ ok: false, code: 'off', message: 'Chat đang tắt.' }, 200, origin);
      if (b.op === 'live') return ctLive(env, pl, b, ctx, origin);
      try { const [r, st] = b.op === 'send' ? await ctGui(env, pl, b) : [{ ok: false, message: 'Sai lệnh.' }, 400]; return out(r, st, origin); } catch (e) { return out({ ok: false, message: 'Lỗi trạm: ' + (e && e.message || e) }, 500, origin); }
    }
    gskWatchBg(env, ctx); // z185: Trạm tự áp lại skin bang khi người có gói TỰ ĐỘNG chết / đổi con
    try {
      try { if (ctx && ctx.waitUntil) ctx.waitUntil(garFree(env, String(pl.s)).catch(() => {})); } catch (e) {} // 19/12: +2 slot gara miễn phí 15 ngày cho người mới
      const [res, st] = url.pathname === '/v1/dc' ? await dcApi(env, pl, b) : url.pathname === '/v1/xs' ? await xsApi(env, pl, b, ctx) : url.pathname === '/v1/guild' ? await gdApi(env, pl, b, ctx) : url.pathname === '/v1/shop' ? await shopApi(env, pl, b) : url.pathname === '/v1/tl' ? await tlApi(env, pl, b) : url.pathname === '/v1/gbet' ? await gBet(env, pl, b) : url.pathname === '/v1/gmine' ? await gMine(env, pl, b) : url.pathname === '/v1/gcrash' ? await gCrash(env, pl, b) : url.pathname === '/v1/gstart' ? await gStart(env, pl, b) : url.pathname === '/v1/gscore' ? await gScore(env, pl, b) : url.pathname === '/v1/gtop' ? await gTop(env, pl, b, ctx) : url.pathname === '/v1/gmis' ? await gMis(env, pl, b) : url.pathname === '/v1/gwal' ? await gWal(env, pl, b) : url.pathname === '/v1/near' ? await nearCheck(env, pl, b) : url.pathname === '/v1/danger' ? await dangerNear(env, pl) : url.pathname === '/v1/winheal' ? await winHeal(env, pl, b) : url.pathname === '/v1/rfsnap' ? await rfSnap(env, pl) : url.pathname === '/v1/refund' ? await rfLogged(env, pl, b) : url.pathname === '/v1/autofreeze' ? await autoFreeze(env, pl) : url.pathname === '/v1/pvp' ? await pvpNear(env, pl, b) : url.pathname === '/v1/entomb' ? await entomb(env, pl, b) : url.pathname === '/v1/feed' ? await feed(env, pl, b) : url.pathname === '/v1/garage' ? await garage(env, pl) : url.pathname === '/v1/mutlive' ? await mutLive(env, pl, b) : url.pathname === '/v1/care' ? await care(env, pl, b) : url.pathname === '/v1/grow' ? await grow(env, pl, b) : url.pathname === '/v1/sex' ? await sex(env, pl, b) : url.pathname === '/v1/svc' ? await svc(env, pl, b) : url.pathname === '/v1/notify' ? await notify(env, pl, b) : url.pathname === '/v1/tp' ? await teleport(env, pl, b) /* 20/12 (chủ server): mở lại dịch chuyển tới các điểm chủ server đặt sẵn */ : url.pathname === '/v1/tppt' ? [{ ok: false, off: true, message: 'Chỉ dịch chuyển được tới các điểm chủ server đã đặt sẵn.' }, 200] : url.pathname === '/v1/pos' ? await position(env, pl) : url.pathname === '/v1/snap' ? await snap(env, pl, b) : url.pathname === '/v1/psnap' ? await psnap(env, pl) : url.pathname === '/v1/guard' ? await guard(env, pl) : url.pathname === '/v1/pfix' ? await pfix(env, pl) : url.pathname === '/v1/restore' ? await restore(env, pl) : url.pathname === '/v1/del' ? await delDino(env, pl, b) : url.pathname === '/v1/ipskin' ? await ipSkin(env, pl, b) : url.pathname === '/v1/da' ? await daApi(env, pl, b) : url.pathname === '/v1/ipsvc' ? await ipSvc(env, pl, b) : url.pathname === '/v1/ipprime' ? await ipPrime(env, pl) : url.pathname === '/v1/ipcombat' ? await ipCombat(env, pl, b, ctx) : url.pathname === '/v1/ipgar' ? await ipGar(env, pl) : url.pathname === '/v1/iprcode' ? await rcRedeem(env, pl, b) : url.pathname === '/v1/ipbp' ? await bpApi(env, pl, b) : url.pathname === '/v1/ippark' ? await ipPark(env, pl) : url.pathname === '/v1/ipcbt' ? await ipCbt(env, pl) : url.pathname === '/v1/ipvipmut' ? await ipVipMut(env, pl, b) : url.pathname === '/v1/ipmerge' ? await ipMerge(env, pl, b) : url.pathname === '/v1/iprb' ? await ipRb(env, pl, b) : url.pathname === '/v1/ipg88' ? await ipG88(env, pl, b) : url.pathname === '/v1/iprestore' ? await ipRestore(env, pl, b, ctx) : url.pathname === '/v1/perf' ? await perfPost(env, pl, b) : url.pathname === '/v1/ipstat' ? await ipStat(env, pl): url.pathname === '/v1/ipdiag' ? await ipDiag(env, pl) : url.pathname === '/v1/iphits' ? await ipHitsApi(env, pl, b) : url.pathname === '/v1/iprelay' ? await ipRelay(env, pl) : url.pathname === '/v1/species' ? await spList(env) : url.pathname === '/v1/gift' ? await giftApi(env, pl, b) : url.pathname === '/v1/giftprime' ? await giftPrime(env, pl) : url.pathname === '/v1/me' ? await meInfo(env, pl) : url.pathname === '/v1/info' ? await info(env, pl) : url.pathname === '/v1/zones' && env.ISLEPILOT_API_KEY ? await ipZones(env) : url.pathname === '/v1/zones' ? [{ ok: true, fee: (await getSec(env)).free ? 0 : TP_FEE, gap_s: TP_GAP / 1000, zones: zones(env).map((x) => ({ name: x.name, ready: !!x.pos, x: x.pos ? x.pos[0] : null, y: x.pos ? x.pos[1] : null })) }, 200] : await mut(env, pl, b);
      return out(res, st, origin);
    } catch (e) {
      return out({ ok: false, message: 'Lỗi trạm: ' + (e && e.message || e) }, 500, origin);
    }
  },
};



// 7/12: website đổi persona thành {name, avatar_url} → app cũ gửi tên dạng đối tượng → lấy đúng chuỗi tên
function nmStr(v) { if (v && typeof v === 'object') v = v.name || v.persona_name || v.display_name || ''; v = String(v || ''); return v === '[object Object]' ? '' : v; }
// 7/12: sửa tên "[object Object]" đã ghi vào đơn / sổ thanh toán (app 7.9.211 gửi sai tên) → lấy tên thật từ Synstack theo mã Steam.
// Chạy lại tối đa 1 lần / 10 phút trên mỗi máy Cloudflare cho tới khi không còn đơn nào sai tên.
const BADNM = (v) => (v && typeof v === 'object') || String(v) === '[object Object]';
let fixNmAt = 0;
async function nameOfSid(env, sid, cache) {
  if (cache.has(sid)) return cache.get(sid);
  let n = '';
  try { const r = await api(env, 'GET', '/players/' + sid); const d = r.status < 300 && r.data ? (r.data.data || r.data) : null; const p = d && (d.player || d);
    n = p ? String(p.name || p.persona_name || p.steam_name || p.display_name || p.player_name || '') : ''; } catch (e) {}
  n = n.replace(/[\x00-\x1f<>]/g, '').slice(0, 32); cache.set(sid, n); return n;
}
async function fixBadNames(env) {
  if (!env.KV || !env.SQM_KEY || Date.now() - fixNmAt < 10 * 60e3) return; fixNmAt = Date.now();
  if ((await env.KV.get('fixnm_done')) === '2') return;
  const cache = new Map(); let left = 0;
  let cur; for (let n = 0; n < 5; n++) {
    const L = await env.KV.list({ prefix: 'ord:', cursor: cur });
    for (const k of L.keys) { const o = await env.KV.get(k.name, 'json'); if (!o || !('name' in o) || !BADNM(o.name) || !o.sid) continue;
      const nm = await nameOfSid(env, String(o.sid), cache); if (!nm) { left++; continue; } o.name = nm; await env.KV.put(k.name, JSON.stringify(o), { expirationTtl: 30 * 86400 }); }
    if (L.list_complete) break; cur = L.cursor;
  }
  for (const key of ['paylog', 'payhist', 'memlist']) {
    const L = await env.KV.get(key, 'json'); if (!Array.isArray(L)) continue; let ch = false;
    for (const r of L) { if (r && 'name' in r && BADNM(r.name) && r.sid && String(r.name) !== '') { const nm = await nameOfSid(env, String(r.sid), cache); if (nm) { r.name = nm; ch = true; } else left++; } }
    if (ch) await env.KV.put(key, JSON.stringify(L));
  }
  const tries = (Number(await env.KV.get('fixnm_try')) || 0) + 1; await env.KV.put('fixnm_try', String(tries), { expirationTtl: 3 * 86400 });
  if (!left || tries >= 6) await env.KV.put('fixnm_done', '2', { expirationTtl: 3 * 86400 }); // không lấy được tên sau 6 lần → thôi, đỡ tốn lượt đọc KV
}

// ===== 7/12: T-REX ĐÁNH XONG VỚI TRICERATOPS → HỒI MÁU — mọi người dùng app (không cần gói). Đánh nhau xong (app thấy hết trao đổi đòn,
// còn sống) → +30% máu + 30% thể lực. Chỉ Tyrannosaurus (Trạm tự đọc loài + mức máu từ Synstack, không tin app). 1 lần / 2 phút.
const RX_GAP = 120e3, RX_ADD = 30;
async function rexHeal(env, b) {
  const sid = String(b && b.sid || '');
  if (!/^7656119\d{10}$/.test(sid)) return [{ ok: false, message: 'Sai mã Steam.' }, 400];
  if (await dtIn(env, sid, true)) return [{ ok: true, code: 'dautruong' }, 200]; // 23/12: trong đấu trường không tự hồi máu
  const w = await kvWait(env, 'rx:' + sid, RX_GAP) || throttle('rx:' + sid, RX_GAP);
  if (w) return [{ ok: false, code: 'too_soon', retry_in: w }, 429];
  const raw = await dinoRaw(env, sid).catch(() => null);
  let sp = String((raw && (raw.species || raw.asset_species || raw.species_class || raw.class || raw.dino_class)) || '');
  if (!sp) { const L = await liveDino(env, sid).catch(() => null); sp = String(L && L.species || ''); }
  if (!/tyranno|t-?rex/i.test(sp)) { last.delete('rx:' + sid); return [{ ok: true, code: 'not_rex', species: sp }, 200]; }
  // chỉ khi T-Rex vừa đánh với TRICERATOPS: Trạm xem vị trí cả server (dùng chung bản lưu 15 giây của Cảnh báo nguy hiểm) — có Triceratops trong 120 m mới hồi
  let PL; try { PL = await dgList(env); } catch (e) { last.delete('rx:' + sid); return [{ ok: false, code: 'syn', message: 'Không đọc được vị trí.' }, 502]; }
  const me = PL.find((q) => q.sid === sid);
  if (!PL.some((q) => q.sp)) { last.delete('rx:' + sid); return [{ ok: true, code: 'no_species_info' }, 200]; }
  if (!me || !PL.some((q) => q.sid !== sid && /tricera/i.test(q.sp) && Math.hypot(q.x - me.x, q.y - me.y) <= 120)) { last.delete('rx:' + sid); return [{ ok: true, code: 'no_trice' }, 200]; }
  let hp = whPct(raw, 'health'), sta = whPct(raw, 'stamina');
  if (hp == null || sta == null) { last.delete('rx:' + sid); return [{ ok: false, code: 'no_dino', message: 'Không đọc được máu / thể lực.' }, 502]; }
  if (hp >= 99.5 && sta >= 99.5) { last.delete('rx:' + sid); return [{ ok: true, code: 'full' }, 200]; }
  // 7/12: vừa được gói 999 hồi khi thắng (trong 5 phút) → T-Rex chỉ cộng thêm 10% (tổng 20% + 10% = 30%), không thì 30%
  const winAt = env.KV ? Number(await env.KV.get('cd:wh:' + sid)) || 0 : 0, add = Date.now() - winAt < 300e3 ? 10 : RX_ADD;
  const body = { steam_id: sid, health: Math.min(100, Math.round(hp + add)), stamina: Math.min(100, Math.round(sta + add)), reason: 'Overlay Vietnam Ultra · T-Rex đánh Triceratops xong hồi +' + add + '%' };
  const r = await api(env, 'POST', '/actions/dino.vitals', body);
  if (r.status >= 300) { last.delete('rx:' + sid); return [{ ok: false, message: errMsg(r) }, 502]; }
  await kvMark(env, 'rx:' + sid, 300e3); // giữ 5 phút để gói 999 biết T-Rex vừa được hồi
  if (env.KV) { try { await env.KV.put('rxa:' + sid, String(add), { expirationTtl: 300 }); } catch (e) {} }
  return [{ ok: true, code: 'done', add, hp: body.health, sta: body.stamina, from: { hp: Math.round(hp), sta: Math.round(sta) } }, 200];
}

// ===== 7/12: CẢNH BÁO NGUY HIỂM — có khủng long khác trong 500 m (chỉ người có gói Tự động nuôi).
// Chỉ trả "có / không" — KHÔNG trả toạ độ, tên, loài của ai. Vị trí cả server lấy từ Synstack /map/positions,
// giữ lại 15 giây (Synstack bị hỏi tối đa ~4 lần/phút mỗi máy Cloudflare). Mỗi người hỏi tối đa 1 lần / 20 giây.
// Tự TẮT khi cả server đã hỏi quá DG_DAY lượt trong ngày (giữ suất miễn phí Cloudflare cho các tính năng khác) → mai bật lại.
const DG_OFF = false; // 13/12: bật lại — vị trí từ trạm chuyển tiếp VPS (mét). 8/12: tạm tắt cảnh báo khủng long ở gần (báo sai) — kiểm tra toạ độ bằng /v1/dgdbg rồi sửa
const DG_R = 500, DG_CACHE = 15e3, DG_GAP = 18e3, DG_DAY = 250000, DG_NEW = 150e3; // 16/12 20:43 (chủ server): nâng giới hạn cảnh báo 30.000 → 250.000 lượt/ngày (Workers trả phí)
const dgSeen = new Map(); // sid → (sid con ở gần → lần đầu / lần cuối thấy trong 500 m)
let dgPos = { at: 0, L: null, busy: null }, dgCnt = { day: '', n: 0, flushed: 0, off: false };
// 19/12 22:03 (chủ server): Tự động hồi thể lực chỉ hồi khi khủng long ĐỨNG YÊN liên tục trên 30 giây (đang chạy thì không hồi).
//   Mỗi lần Trạm đọc vị trí (relay /adm/pl) → nhớ điểm neo từng người; lệch > 3 m hoặc lâu > 20 giây không có vị trí → neo lại từ đầu.
const stillMem = new Map(), STILL_S = 30, STILL_M = 3, STILL_GAP = 20e3;
function stillFeed(L) {
  const now = Date.now();
  for (const q of L || []) {
    const a = stillMem.get(q.sid);
    if (!a || now - a.seen > STILL_GAP || Math.hypot(q.x - a.x, q.y - a.y) > STILL_M) stillMem.set(q.sid, { x: q.x, y: q.y, at: now, seen: now });
    else a.seen = now;
  }
  if (stillMem.size > 3000) for (const [k, a] of stillMem) if (now - a.seen > 600e3) stillMem.delete(k);
}
async function dgList(env, maxAge) {
  if (dgPos.L && Date.now() - dgPos.at < (maxAge || DG_CACHE)) return dgPos.L;
  if (dgPos.busy) { // 14/12: không chờ chung promise của yêu cầu khác (xem rconAll)
    if (dgPos.L && Date.now() - dgPos.at < 60000) return dgPos.L;
    const t0 = Date.now(), a0 = dgPos.at; while (dgPos.busy && Date.now() - t0 < 6000) { await sleep(80); if (dgPos.at !== a0 && dgPos.L) return dgPos.L; }
    if (dgPos.L) return dgPos.L;
  }
  dgPos.busy = (async () => {
    // 13/12: web cũ đã tắt → vị trí từ trạm chuyển tiếp trên VPS (/adm/pl: mét, kèm nhóm trong game); lỗi thì đọc RCON getplayerdata chung (cm → m)
    if (env.ISLEPILOT_API_KEY) {
      let L = null;
      try { const r = await relayAdm(env, 'GET', '/adm/pl', '', 3000); const a = r && r.json && r.json.ok && Array.isArray(r.json.p) ? r.json.p : null; if (a) L = a.filter((q) => q && /^7656119\d{10}$/.test(String(q.s)) && isFinite(q.x) && isFinite(q.y)).map((q) => ({ sid: String(q.s), x: Number(q.x), y: Number(q.y), g: /^g:/.test(String(q.g || '')) ? String(q.g).slice(2) : '', sp: String(q.c || '') })); } catch (e) {}
      if (!L) {
        L = []; const txt = String(await pdShared(env) || '');
        for (const line of txt.split(/\r?\n/)) { const id = line.match(/PlayerID:\s*(7656119\d{10})/), loc = line.match(/Location:\s*X=(-?[\d.]+)\s+Y=(-?[\d.]+)/); if (id && loc) L.push({ sid: id[1], x: +loc[1] / 100, y: +loc[2] / 100, g: '', sp: '' }); }
      }
      dgPos = { at: Date.now(), L, busy: null };
      try { stillFeed(L); } catch (e) {}
      return L;
    }
    const r = await api(env, 'GET', '/map/positions');
    if (r.status >= 300) throw new Error(errMsg(r));
    const d = r.data, arr = Array.isArray(d) ? d : (d && (Array.isArray(d.data) ? d.data : Array.isArray(d.positions) ? d.positions : Array.isArray(d.players) ? d.players : Array.isArray(d.items) ? d.items : null));
    if (!arr) throw new Error('Synstack không trả danh sách vị trí');
    const L = []; dgRaw = arr.slice(0, 40);
    for (const x of arr) {
      if (!x || typeof x !== 'object') continue;
      const sid = String(x.steam_id || x.steamId || x.sid || x.player_id || (x.player && (x.player.steam_id || x.player.sid)) || '');
      const ux = Number(x.ue_x != null ? x.ue_x : x.world_x), uy = Number(x.ue_y != null ? x.ue_y : x.world_y);
      const p = isFinite(ux) && isFinite(uy) && (x.ue_x != null || x.world_x != null) ? { x: ux, y: uy, ue: 1 } : findPos(x);
      const grp = x.group_id || x.groupId || x.pack_id || x.party_id || (x.group && (x.group.id || x.group)) || '';
      const spc = x.species || x.dino_species || x.dino_class || x.class || x.character || (x.dino && (x.dino.species || x.dino.class)) || '';
      if (/^7656119\d{10}$/.test(sid) && p) L.push({ sid, x: p.x, y: p.y, ue: p.ue, g: typeof grp === 'object' ? '' : String(grp), sp: typeof spc === 'string' ? spc : '' });
    }
    // 8/12: đổi mọi kiểu toạ độ ra MÉT. ue_x/ue_y = cm trong game. Không có thì đoán: số rất lớn = cm; số ≤ 1100 = toạ độ ẢNH BẢN ĐỒ
    // 1024 px (1 px ≈ 11,4 m — trước đây coi nhầm là mét nên 300 m thật chỉ còn ~29 m, báo sai "có người trong 50 m").
    const raw = L.filter((q) => !q.ue), mx = raw.reduce((m, q) => Math.max(m, Math.abs(q.x), Math.abs(q.y)), 0);
    for (const q of L) {
      if (q.ue || mx > 30000) { q.x *= 0.01; q.y *= 0.01; }
      else if (mx > 0 && mx <= 1100) { q.x = (q.x * 8 - 3738.266) / 0.0070144 / 100; q.y = (q.y * 8 - 4438.72) / 0.0070045 / 100; }
      delete q.ue;
    }
    dgPos = { at: Date.now(), L, busy: null };
    return L;
  })().finally(() => { dgPos.busy = null; });
  return dgPos.busy;
}
let dgVip = { at: 0, L: null }, dgRaw = null;
async function dgDebug(env) { // 8/12: chỉ để chủ server kiểm tra đơn vị toạ độ (tự tắt sau 9/12) — không lộ Steam ID người khác
  if (Date.now() > Date.parse('2026-12-10T00:00:00+07:00')) return { ok: false, off: true };
  const L = await dgList(env, 3e3), raw = dgRaw || [];
  const pick = (x) => { const o = {}; for (const k of Object.keys(x || {})) { const v = x[k]; if (typeof v === 'number' || (typeof v === 'string' && v.length < 40 && !/7656119/.test(v))) o[k] = v; else if (v && typeof v === 'object') o[k] = '{' + Object.keys(v).slice(0, 12).join(',') + '}'; } return o; };
  const meRaw = raw.find((x) => JSON.stringify(x).includes(KT_OWNER)), me = L.find((q) => q.sid === KT_OWNER);
  const others = L.filter((q) => q.sid !== KT_OWNER).map((q) => ({ d_m: me ? Math.round(Math.hypot(q.x - me.x, q.y - me.y)) : null, same_group: !!(me && me.g && q.g && me.g === q.g) })).sort((a, b) => (a.d_m || 0) - (b.d_m || 0));
  const otherRaw = raw.filter((x) => !JSON.stringify(x).includes(KT_OWNER)).slice(0, 3).map((x) => { const o = pick(x); for (const k of Object.keys(o)) if (/steam|sid|name|id$/i.test(k)) delete o[k]; return o; });
  return { ok: true, n: L.length, keys: raw[0] ? Object.keys(raw[0]) : [], me_raw: meRaw ? pick(meRaw) : null, me_m: me ? { x: Math.round(me.x), y: Math.round(me.y) } : null, others, other_raw: otherRaw };
}
async function dgIsVip(env, sid) { // 7/12: chỉ gói Cao Cấp 999.000đ (k 'vip') còn hạn, hoặc chủ server
  if ((await getSec(env)).owners.includes(sid)) return true;
  if (!dgVip.L || Date.now() - dgVip.at > 60e3) dgVip = { at: Date.now(), L: env.KV ? await memListGet(env) : [] };
  const now = Math.floor(Date.now() / 1000);
  if (dgVip.L.some((m) => m.sid === sid && m.k === 'vip' && Number(m.e) > now && !m.off)) return true;
  // 17/12 20:34 (chủ server: "có người dùng được, có người không"): người có Gói Cao Cấp nhưng KHÔNG mua qua app (vai trò Discord
  // gắn tay / thời web cũ / quà) không có trong memlist → bị coi là không có gói. Nay hỏi thêm vai trò Discord "Gói Cao Cấp" (nhớ 10 phút).
  const c = vipRoleMem.get(sid); if (c && Date.now() - c.at < 600e3) return c.v;
  let v = false;
  try {
    // 21/12 (chủ server: có Gói Cao Cấp mà bấm Đổi đột biến vẫn báo "chỉ dành cho Gói Cao Cấp"): Discord có thể liên kết trong app (dc_l)
    // khác / thiếu bên IslePilot → hỏi vai trò cho CẢ HAI tài khoản Discord, có 1 cái mang vai trò Gói Cao Cấp là được
    const M = memCfg(env), P = M.pkgs.find((x) => x.k === 'vip'), uids = [];
    try { const a = String((await dcLinked(env, sid)) || ''); if (/^\d{15,21}$/.test(a)) uids.push(a); } catch (e) {}
    try { const b2 = String((await ipDiscordOf(env, sid)) || ''); if (/^\d{15,21}$/.test(b2) && !uids.includes(b2)) uids.push(b2); } catch (e) {}
    let asked = false;
    for (const uid of uids) { if (!(P && P.role && env.DISCORD_BOT_TOKEN) || v) break; const r = await dc(env, 'GET', '/guilds/' + M.guild + '/members/' + uid); if (r.ok && r.j && Array.isArray(r.j.roles)) { asked = true; v = r.j.roles.map(String).includes(String(P.role)); } }
    if (!asked && c) v = c.v;
  } catch (e) { if (c) v = c.v; }
  vipRoleMem.set(sid, { at: v ? Date.now() : Date.now() - 540e3, v }); if (vipRoleMem.size > 3000) vipRoleMem.clear(); // không có gói: chỉ nhớ 1 phút (vừa mua / vừa gắn vai trò là dùng được ngay)
  return v;
}
const vipRoleMem = new Map();
// ===== 8/12: KIỂM TRA NGƯỜI CHƠI Ở GẦN trước khi LẤY KHỦNG LONG RA (server không cho lấy ra khi có người chơi khác trong 50 m).
// Mọi người chơi dùng app (không cần gói). Vị trí lấy từ Synstack (/map/positions, dùng chung bộ nhớ đệm), tối đa 1 lần / 3 giây / người.
async function nearCheck(env, pl, b) {
  const w = throttle('nr:' + pl.s, 3e3);
  if (w) return [{ ok: false, code: 'too_soon', retry_in: w }, 429];
  const R = Math.max(10, Math.min(300, Number(b && b.r) || 50));
  let L; try { L = await dgList(env, 4e3); } catch (e) { return [{ ok: false, code: 'syn', message: String(e && e.message || e).slice(0, 80) }, 502]; }
  const me = L.find((q) => q.sid === String(pl.s));
  if (!me) return [{ ok: true, me: false, near: 0 }, 200];
  let n = 0, dmin = null;
  for (const q of L) { if (q.sid === me.sid) continue; const d = Math.hypot(q.x - me.x, q.y - me.y); if (d <= R) n++; if (dmin === null || d < dmin) dmin = d; }
  return [{ ok: true, me: true, near: n, r: R, d: dmin === null ? null : Math.round(dmin) }, 200];
}
async function dangerNear(env, pl) {
  if (DG_OFF) return [{ ok: true, me: false, danger: false, off: true }, 200];
  if (!(await dgIsVip(env, String(pl.s)))) return [{ ok: false, code: 'not_vip', message: 'Cảnh báo nguy hiểm chỉ dành cho Gói Cao Cấp 999.000đ.' }, 200];
  const day = dayKey();
  if (dgCnt.day !== day) { dgCnt = { day, n: 0, flushed: 0, off: false }; try { if (env.KV) dgCnt.n = dgCnt.flushed = Number(await env.KV.get('dg:' + day)) || 0; } catch (e) {} }
  // 16/12 20:39: hết lượt cảnh báo trong ngày → vẫn trả ok (app dựa vào câu trả lời này để biết người chơi có Gói Cao Cấp: khôi phục khi chết, khoá 88%, đổi đột biến); chỉ không dò khủng long ở gần nữa
  if (dgCnt.off || dgCnt.n >= DG_DAY) { dgCnt.off = true; return [{ ok: true, me: false, danger: false, capped: true }, 200]; }
  const w = throttle('dg:' + pl.s, DG_GAP);
  if (w) return [{ ok: false, code: 'too_soon', retry_in: w }, 429];
  dgCnt.n++;
  if (env.KV && dgCnt.n - dgCnt.flushed >= 100) { // gom 100 lượt mới ghi KV 1 lần (KV miễn phí giới hạn số lần ghi)
    try { const cur = Number(await env.KV.get('dg:' + day)) || 0; const n = cur + (dgCnt.n - dgCnt.flushed); await env.KV.put('dg:' + day, String(n), { expirationTtl: 2 * 86400 }); dgCnt.n = dgCnt.flushed = n; } catch (e) {}
  }
  let L; try { L = await dgList(env); } catch (e) { return [{ ok: true, me: false, danger: false, err: String(e && e.message || e).slice(0, 80) }, 200]; } // 16/12 20:39: lỗi đọc vị trí cũng không được làm mất cờ Gói Cao Cấp của app
  const me = L.find((q) => q.sid === String(pl.s));
  if (!me) return [{ ok: true, me: false, danger: false }, 200];
  // 7/12: không báo đồng đội: cùng nhóm trong game → bỏ qua; con nào đã đi cùng bạn trong 500 m quá 2,5 phút (đồng đội
  // không vào nhóm, bạn đi chung) → coi là đi cùng, thôi báo. Chỉ báo con MỚI tới gần (hoặc rời xa > 1 phút rồi quay lại).
  const now = Date.now(), seen = dgSeen.get(me.sid) || new Map();
  let danger = false;
  for (const q of L) {
    if (q.sid === me.sid || (me.g && q.g && me.g === q.g)) continue;
    if (Math.hypot(q.x - me.x, q.y - me.y) > DG_R) continue;
    const o = seen.get(q.sid);
    if (!o || now - o.last > 60e3) { seen.set(q.sid, { first: now, last: now }); danger = true; }
    else { o.last = now; if (now - o.first < DG_NEW) danger = true; }
  }
  for (const [k, o] of seen) if (now - o.last > 10 * 60e3) seen.delete(k);
  dgSeen.set(me.sid, seen); if (dgSeen.size > 3000) dgSeen.clear();
  return [{ ok: true, me: true, danger }, 200];
}

// ===== 7/12: HỒI MÁU KHI THẮNG (Gói Cao Cấp 999.000đ) — hạ gục được người chơi khác → +20% máu + 20% thể lực.
// Tối đa 1 lần / phút, 30 lần / ngày mỗi người. Mức hiện tại đọc từ Synstack (không tin số app gửi; đọc không được mới dùng số app).
const WH_GAP = 60e3, WH_DAY = 30, WH_ADD = 20;
function whPct(d, k) { // % máu / thể lực trong dữ liệu khủng long của Synstack (nhiều kiểu trả về)
  if (!d || typeof d !== 'object') return null;
  const num = (v) => (typeof v === 'number' && isFinite(v)) ? v : (typeof v === 'string' && v.trim() !== '' && isFinite(Number(v)) ? Number(v) : null);
  const vs = Array.isArray(d.vitals) ? d.vitals : null;
  if (vs) { const r = vs.find((v) => v && v.key === k); if (r) { const p = num(r.percent); if (p != null) return p; const c = num(r.current), m = num(r.max); if (c != null && m) return c / m * 100; } }
  const src = (d.vitals && !vs && typeof d.vitals === 'object') ? d.vitals : d;
  const v = num(src[k]), mx = num(src[k + '_max'] != null ? src[k + '_max'] : src['max_' + k]);
  if (v == null) return null;
  if (mx) return v / mx * 100;
  return v <= 1 ? v * 100 : v;
}
async function winHeal(env, pl, b) {
  return [{ ok: false, code: 'off', message: 'Hồi máu khi thắng đã ngừng.' }, 200]; // 7/12: bỏ khỏi Gói Cao Cấp (app cũ vẫn gọi → từ chối)
  const sid = String(pl.s);
  if (!(await dgIsVip(env, sid))) return [{ ok: false, code: 'not_vip', message: 'Hồi máu khi thắng chỉ dành cho Gói Cao Cấp 999.000đ.' }, 200];
  const kw = await kvWait(env, 'wh:' + sid, WH_GAP) || throttle('wh:' + sid, WH_GAP);
  if (kw) return [{ ok: false, code: 'too_soon', retry_in: kw, message: 'Mỗi phút hồi tối đa 1 lần.' }, 429];
  if ((await usedToday(env, 'winheal', sid)) >= WH_DAY) return [{ ok: false, code: 'day_limit', message: 'Hôm nay đã hồi đủ ' + WH_DAY + ' lần — mai tiếp nhé.' }, 429];
  const raw = await dinoRaw(env, sid).catch(() => null);
  const cl = (v) => { const n = Number(v); return isFinite(n) ? Math.max(0, Math.min(100, n)) : null; };
  let hp = whPct(raw, 'health'), sta = whPct(raw, 'stamina');
  if (hp == null) hp = cl(b.hp); if (sta == null) sta = cl(b.sta);
  if (hp == null || sta == null) { last.delete('wh:' + sid); return [{ ok: false, code: 'no_dino', message: 'Không đọc được máu / thể lực.' }, 502]; }
  // 7/12: T-Rex vừa được hồi vì đấu Triceratops (trong 5 phút) → tổng 2 lần hồi tối đa 30%
  const rxa = env.KV ? Number(await env.KV.get('rxa:' + sid)) || 0 : 0, wadd = rxa ? Math.max(0, Math.min(WH_ADD, 30 - rxa)) : WH_ADD;
  if (wadd <= 0) { await kvMark(env, 'wh:' + sid, 300e3); return [{ ok: true, code: 'rex_done', message: 'T-Rex vừa được hồi khi đấu Triceratops.' }, 200]; }
  const body = { steam_id: sid, health: Math.min(100, Math.round(hp + wadd)), stamina: Math.min(100, Math.round(sta + wadd)), reason: 'Overlay Vietnam Ultra · thắng combat +' + wadd + '% (Gói Cao Cấp)' };
  const r = await api(env, 'POST', '/actions/dino.vitals', body);
  if (r.status >= 300) { last.delete('wh:' + sid); return [{ ok: false, message: errMsg(r) }, 502]; }
  await kvMark(env, 'wh:' + sid, 300e3); await useAdd(env, 'winheal', sid); // giữ 5 phút để T-Rex biết vừa được gói 999 hồi
  return [{ ok: true, hp: body.health, sta: body.stamina, left: Math.max(0, WH_DAY - (await usedToday(env, 'winheal', sid))) }, 200];
}

// ===== 7/12: HOÀN KHỦNG LONG KHI CHẾT (Gói Cao Cấp 999.000đ) — chết vì giao tranh hay môi trường đều được, 5 lần / ngày.
// Trong lúc chơi app gửi /v1/rfsnap mỗi 3 phút → Trạm TỰ ĐỌC con đang chơi từ Synstack (loài, %, đột biến) và lưu lại.
// Chết → spawn con non CÙNG LOÀI → app gửi /v1/refund → Trạm kéo % trưởng thành về đúng mức đã lưu + cài lại đột biến.
// Chống nhân bản: con đã lưu mà đang nằm trong Kho (cất kho rồi spawn con mới) → không hoàn.
const RF_DAY = 5, RF_TTL = 3 * 3600e3, RF_SNAP_GAP = 60e3;
const RF_MUTS = 8; // 7/12: chỉ khôi phục con có từ 8 đột biến trở lên (tính cả ô chính, cha mẹ, tổ tiên)
const rfMutN = (m) => !m ? 0 : [].concat(m.own || [], m.parent || [], m.elder || []).filter((x) => x && String(x).trim()).length;
// 13/12: máy chủ mới chỉ cho đọc / ghi 4 ô đột biến chính → đủ 4 ô chính cũng được khôi phục (hoặc tổng ≥ 8 nếu máy chủ trả cả ô cha mẹ / tổ tiên)
const rfOk = (m) => true; // 19/12 22:43 (chủ server): bỏ luật phải có ít nhất 1 đột biến — con nào chết cũng được hỏi khôi phục · trước: // 15/12 01:23 (chủ server): mọi đời F0 → F3 (4 ô chính + 4 ô cha mẹ + 8 ô tổ tiên), chỉ cần có ít nhất 1 đột biến
const RF_PCT = 88; // 15/12: con non mới luôn lên 88% (chủ server chọn cách b)
const rfMem = new Map();
async function rfGet(env, sid) { const m = rfMem.get(sid); if (m) return m; if (!env.KV) return null; try { return await env.KV.get('rf:' + sid, 'json'); } catch (e) { return null; } }
async function rfPut(env, sid, v, kv) {
  if (v) rfMem.set(sid, v); else rfMem.delete(sid);
  if (rfMem.size > 2000) rfMem.clear();
  if (!env.KV || !kv) return;
  try { if (v) await env.KV.put('rf:' + sid, JSON.stringify(v), { expirationTtl: Math.ceil(RF_TTL / 1000) }); else await env.KV.delete('rf:' + sid); } catch (e) {}
}
async function rfSnap(env, pl) {
  const sid = String(pl.s);
  if (!(await dgIsVip(env, sid))) return [{ ok: false, code: 'not_vip' }, 200];
  const w = throttle('rfs:' + sid, RF_SNAP_GAP);
  if (w) return [{ ok: false, code: 'too_soon', retry_in: w }, 429];
  const L = await liveDino(env, sid);
  if (!L || !isFinite(L.growth)) return [{ ok: true, code: 'no_dino' }, 200];
  const old = await rfGet(env, sid), now = Date.now();
  if (!rfOk(L.muts) && !(old && spKeyT(old.species) === spKeyT(L.species) && L.growth < old.growth - 1)) return [{ ok: true, code: 'few_muts', n: rfMutN(L.muts) }, 200]; // dưới 8 đột biến → không lưu (đỡ ghi KV)
  const v = { species: L.species, growth: Math.round(L.growth * 10) / 10, muts: L.muts, at: now, prime: L.prime === true ? true : L.prime === false ? false : (old && spKeyT(old.species) === spKeyT(L.species) ? old.prime : null) };
  if (old && spKeyT(old.species) === spKeyT(v.species) && v.growth < old.growth - 1 && now - old.at < RF_TTL) return [{ ok: true, code: 'keep', saved: old.growth }, 200]; // vừa chết / con mới nhỏ hơn → giữ bản lưu cũ để hoàn
  // ghi KV ít thôi (gói miễn phí giới hạn số lần ghi): đổi loài, lớn thêm ≥ 3%, hoặc bản cũ đã quá 30 phút
  const kv = !old || spKeyT(old.species) !== spKeyT(v.species) || v.growth >= old.growth + 3 || now - (old.kvAt || 0) > 30 * 60e3 || (v.prime === true && old.prime !== true);
  if (kv) v.kvAt = now; else v.kvAt = old.kvAt;
  await rfPut(env, sid, v, kv);
  return [{ ok: true, code: 'saved', species: v.species, growth: v.growth }, 200];
}
// 19/12 22:38 (chủ server: nhiều người không thấy hỏi khôi phục): ghi lại LÝ DO mỗi lần app hỏi khôi phục (bộ nhớ, 400 dòng gần nhất) → chủ server xem qua lệnh quản trị 'rflog'
const rfLogMem = [];
async function rfLogged(env, pl, b) {
  const out = await refund(env, pl, b);
  try { const o = out[0] || {}; if (o.code !== 'wait') { rfLogMem.push({ at: Date.now(), s: String(pl.s), peek: !!(b && b.peek), code: String(o.code || (o.ok ? 'ok' : 'fail')), n: o.n, want: o.want, sp: o.species }); if (rfLogMem.length > 400) rfLogMem.splice(0, rfLogMem.length - 400); } } catch (e) {}
  return out;
}
async function refund(env, pl, b) {
  const sid = String(pl.s);
  if (!(await dgIsVip(env, sid))) return [{ ok: false, code: 'not_vip', message: 'Khôi phục khủng long khi chết chỉ dành cho Gói Cao Cấp 999.000đ.' }, 200];
  const w = throttle('rf:' + sid, 10e3);
  if (w) return [{ ok: true, code: 'wait', retry_in: w }, 200];
  const used = await usedToday(env, 'refund', sid);
  if (used >= RF_DAY) return [{ ok: false, code: 'day_limit', message: 'Hôm nay đã khôi phục đủ ' + RF_DAY + ' lần — mai tiếp nhé.' }, 200];
  const s = await rfGet(env, sid);
  if (!s || Date.now() - s.at > RF_TTL) return [{ ok: true, code: 'none' }, 200];
  if (!rfOk(s.muts)) return [{ ok: true, code: 'few_muts', n: rfMutN(s.muts), message: 'Chỉ khôi phục con có ít nhất 1 đột biến.' }, 200];
  const L = await liveDino(env, sid);
  if (!L || !isFinite(L.growth)) return [{ ok: true, code: 'wait', why: 'no_dino' }, 200];
  if (spKeyT(L.species) !== spKeyT(s.species)) return [{ ok: true, code: 'other_species', want: s.species, species: L.species }, 200];
  if (L.growth >= s.growth - 1) return [{ ok: true, code: 'nothing' }, 200];
  if (env.ISLEPILOT_API_KEY && L.growth >= RF_PCT - 0.5) return [{ ok: true, code: 'nothing' }, 200];
  if (b && b.peek && env.ISLEPILOT_API_KEY && (await rfInVault(env, sid, s))) { await rfPut(env, sid, null, true); last.delete('rf:' + sid); return [{ ok: true, code: 'none', why: 'in_vault' }, 200]; } // 19/12: con cũ đã cất kho → không hỏi
  if (b && b.peek) { last.delete('rf:' + sid); return [{ ok: true, code: 'ask', species: s.species, left: Math.max(0, RF_DAY - used) }, 200]; } // 15/12 00:56 (chủ server): app hỏi người chơi Y / N trước, đồng ý mới khôi phục
  if (env.ISLEPILOT_API_KEY) return rfIp(env, sid, s, L, used); // 13/12: web cũ đã tắt → khôi phục bằng lệnh IslePilot
  const rows = await garageAll(env, sid);
  if (rows && rows.some((x) => x && spKeyT(x.species) === spKeyT(s.species) && Math.abs(pctOf(x.growth_percent) - s.growth) < 1.5)) { await rfPut(env, sid, null, true); return [{ ok: true, code: 'in_vault', message: 'Con cũ đang nằm trong Kho — không khôi phục.' }, 200]; }
  const fixed = {};
  const g = Math.min(100, Math.max(5, Math.round(s.growth)));
  const a = await api(env, 'POST', '/actions/dino.growth', { steam_id: sid, growth: g, reason: 'Overlay Vietnam Ultra · khôi phục khủng long khi chết (Gói Cao Cấp)' });
  if (a.status >= 300) { last.delete('rf:' + sid); return [{ ok: false, message: errMsg(a) }, 502]; }
  fixed.growth = { from: Math.round(L.growth * 10) / 10, to: g };
  const want = s.muts && s.muts.own.filter(Boolean);
  if (want && want.length) {
    const have = L.muts ? L.muts.own.map((x) => x.toLowerCase()) : null;
    const lost = have ? want.filter((x) => !have.includes(x.toLowerCase())) : want;
    if (lost.length) {
      const pad = (x, n) => { x = (x || []).slice(0, n); while (x.length < n) x.push(null); return x.map((y) => y || null); };
      const body = { steam_id: sid, own: pad(s.muts.own, 4), reason: 'Overlay Vietnam Ultra · khôi phục đột biến khi chết (Gói Cao Cấp)' };
      if (s.muts.full) { body.parent = pad(s.muts.parent, 4); body.elder = pad(s.muts.elder, 8); }
      const m = await api(env, 'POST', '/actions/dino.mutations', body);
      fixed.muts = m.status < 300 ? { lost } : { lost, error: errMsg(m) };
    }
  }
  await rfPut(env, sid, null, true); await useAdd(env, 'refund', sid);
  await paidAdd(env, sid, { k: 'refund', w: 'khôi phục khi chết: ' + s.species + ' ' + g + '%', f: 0, r: JSON.stringify(fixed).slice(0, 180) });
  return [{ ok: true, code: 'done', species: s.species, growth: g, left: Math.max(0, RF_DAY - used - 1), fixed }, 200];
}

// 13/12: GÓI CAO CẤP — ĐỔI ĐỘT BIẾN MIỄN PHÍ. 17/12 20:34 (chủ server): đổi được CẢ 16 Ô trong 1 lần (4 ô chính + 4 cha mẹ + 8 tổ tiên).
// Trước đây chỉ gửi 4 ô chính → máy chủ XOÁ 12 ô còn lại (con 16 đột biến đổi xong còn 4). Nay luôn gửi đủ 4 nhóm, ô không đổi giữ nguyên.
// b.peek → trả 16 ô hiện có (cur16) + 4 ô chính (cur, cho app cũ) + còn lượt không.
const VM_DAY = 3; // 14/12 (chủ server): 3 lượt / ngày
async function ipVipMut(env, pl, b) {
  const sid = String(pl.s), own = sid === KT_OWNER;
  if (!(await dgIsVip(env, sid))) return [{ ok: false, code: 'not_vip', message: 'Đổi đột biến miễn phí chỉ dành cho Gói Cao Cấp.' }, 200];
  const used = await usedToday(env, 'vipmut', sid), left = own ? VM_DAY : Math.max(0, VM_DAY - used);
  const r0 = await ipApi(env, 'GET', '/players/' + sid), P0 = r0.data && (r0.data.data || r0.data.player || r0.data);
  const ms = P0 && ((P0.dino && P0.dino.mutationSlots) || P0.mutationSlots);
  const L = await ipLiveDino(env, sid, true);
  if (!ms || !L) return [{ ok: false, code: 'no_dino', message: 'Chưa đọc được khủng long đang chơi — vào game với khủng long còn sống rồi thử lại.' }, 200];
  const C = mgSlots(ms), cur16 = [].concat(C.active, C.parent, C.elderA, C.elderB), cur = C.active.slice();
  if (b && b.peek) return [{ ok: true, cur, cur16, left, max: VM_DAY, species: L.species }, 200];
  if (!left) return [{ ok: false, code: 'day_limit', message: 'Hôm nay đã dùng hết ' + VM_DAY + ' lượt đổi đột biến miễn phí — mai đổi tiếp nhé.' }, 200];
  const k = (x) => String(x || '').toLowerCase().replace(/[^a-z]/g, ''), okName = (x) => /^[A-Za-z][A-Za-z '\-]{1,39}$/.test(x);
  let out = cur16.slice();
  if (b && Array.isArray(b.muts16)) out = cur16.map((c, i) => String(b.muts16[i] || '').trim() || c); // app mới: 16 ô (ô bỏ trống = giữ nguyên)
  else if (b && Array.isArray(b.muts)) [0, 1, 2, 3].forEach((i) => { const t = String(b.muts[i] || '').trim(); if (t) out[i] = t; }); // app cũ: 4 ô chính, 12 ô kia GIỮ NGUYÊN
  else { // app rất cũ: đổi 1 ô
    const slot = Number(b && b.slot), name = String((b && b.name) || '').trim();
    if (!(slot >= 0 && slot <= 3 && Math.floor(slot) === slot)) return [{ ok: false, message: 'Chưa chọn ô.' }, 400];
    out[slot] = name;
  }
  if (out.some((x, i) => x && x !== cur16[i] && !okName(x))) return [{ ok: false, message: 'Tên đột biến không hợp lệ.' }, 400];
  for (let g = 0; g < 4; g++) { const grp = out.slice(g * 4, g * 4 + 4); if (grp.some((x, i) => x && grp.some((y, j) => j !== i && y && k(y) === k(x)))) return [{ ok: false, message: 'Có 2 ô trùng cùng một đột biến trong cùng một hàng.' }, 200]; }
  const chg = out.map((x, i) => i).filter((i) => k(out[i]) !== k(cur16[i]));
  if (!chg.length) return [{ ok: false, message: 'Chưa đổi ô nào — chọn đột biến mới cho ít nhất 1 ô.' }, 200];
  const w = throttle('vipmut:' + sid, 8e3); if (w) return [{ ok: false, code: 'too_soon', retry_in: w, message: 'Thử lại sau ' + w + ' giây.' }, 429];
  const r = await ipApi(env, 'POST', '/commands', { action: 'mutations', steamId: sid, active: rbNone(out.slice(0, 4)), parent: rbNone(out.slice(4, 8)), elderA: rbNone(out.slice(8, 12)), elderB: rbNone(out.slice(12, 16)) });
  if (!(r.status >= 200 && r.status < 300 && !(r.data && r.data.error))) { last.delete('vipmut:' + sid); return [{ ok: false, message: 'Máy chủ chưa đổi được: ' + ipErr(r) }, 200]; }
  if (!own) await useAdd(env, 'vipmut', sid);
  await paidAdd(env, sid, { k: 'vipmut', w: 'đổi đột biến miễn phí (Gói Cao Cấp): ' + chg.map((i) => 'ô ' + (i + 1) + ' ' + (cur16[i] || 'trống') + ' → ' + out[i]).join(' · '), f: 0 });
  const left2 = own ? VM_DAY : Math.max(0, VM_DAY - used - 1);
  return [{ ok: true, cur: out.slice(0, 4), cur16: out, left: left2, max: VM_DAY, message: 'Đã đổi ' + chg.length + ' ô. Hôm nay còn ' + left2 + ' lượt.' }, 200];
}

// 13/12: KHÔI PHỤC KHI CHẾT qua IslePilot — con cũ đang nằm trong kho thì thôi; trả % trưởng thành (lệnh setgrowth, kiểm lại sau vài giây)
// và 4 ô đột biến chính (chỉ điền ô trống). Có trả được ít nhất 1 thứ mới tính 1 lượt.
async function rfInVault(env, sid, s) {
  try {
    const g = await ipApi(env, 'GET', '/players/' + sid + '/garage'), d = g.data || {}, G = Array.isArray(d) ? d : (d.garage || d.dinos || d.slots || []);
    // Chỉ coi là con cũ khi nó được cất VÀO KHO SAU lúc lưu ảnh chụp con đang chơi (parkedAt), hoặc không có giờ cất thì phải trùng cả đột biến.
    const snapAt = Number(s.at) || 0, mset = (a) => (Array.isArray(a) ? a : []).map((m) => String(m || '').toLowerCase()).filter((m) => m && m !== 'none').sort().join('|');
    const sameMut = (x) => { const own = mset(Array.isArray(x.mutations) ? x.mutations : (x.mutationSlots && x.mutationSlots.active) || []); return own !== '' && own === mset(s.muts && (s.muts.own || s.muts)); };
    return (Array.isArray(G) ? G : []).some((x) => { if (!x || spKeyT(String(x.species || '')) !== spKeyT(s.species) || Math.abs((ipGr(x.growth) || 0) - s.growth) >= 1.5) return false; const pa = Date.parse(x.parkedAt || x.parked_at || ''); return isFinite(pa) ? (snapAt > 0 && pa >= snapAt - 60e3) : sameMut(x); });
  } catch (e) { return false; }
}
async function rfIp(env, sid, s, L, used) {
  if (await rfInVault(env, sid, s)) { await rfPut(env, sid, null, true); return [{ ok: true, code: 'in_vault', message: 'Con cũ đang nằm trong kho — không cần khôi phục.' }, 200]; }
  // 15/12 (chủ server): con non mới lên RF_PCT % + nhận lại đúng đột biến lúc chưa chết (4 ô chính + 4 ô cha mẹ)
  const g = RF_PCT, fixed = {}; let gOk = false, mOk = false;
  const rg = await relayGrow(env, sid, g); gOk = !!rg.ok;
  fixed.growth = gOk ? { to: g } : { error: String(rg.message || '').slice(0, 60) };
  const slot = (a, n) => { const o = (Array.isArray(a) ? a : []).slice(0, n).map((x) => (x && String(x).trim()) || 'None'); while (o.length < n) o.push('None'); return o; };
  const own4 = slot(s.muts && s.muts.own, 4), par4 = slot(s.muts && s.muts.parent, 4), el = (s.muts && Array.isArray(s.muts.elder) ? s.muts.elder : []), elA = slot(el.slice(0, 4), 4), elB = slot(el.slice(4, 8), 4);
  if (own4.concat(par4, elA, elB).some((x) => x !== 'None')) {
    const rm = await ipApi(env, 'POST', '/commands', { action: 'mutations', steamId: sid, active: own4, parent: par4, elderA: elA, elderB: elB });
    mOk = rm.status >= 200 && rm.status < 300 && !(rm.data && rm.data.error); fixed.muts = mOk ? { own: own4, parent: par4, elder: elA.concat(elB) } : { error: ipErr(rm) };
  }
  if (!gOk && !mOk) { last.delete('rf:' + sid); return [{ ok: false, code: 'fail', message: 'Chưa khôi phục được — thử lại sau ít phút.', fixed }, 502]; }
  // 16/12 (chủ server): khôi phục xong mà con mới không có Prime → cấp lại Prime (con cũ có Prime, hoặc bản lưu cũ chưa ghi cờ Prime)
  let pOk = false;
  if (s.prime !== false) {
    try { const rp = await ipApi(env, 'POST', '/commands', { action: 'setprime', steamId: sid, eligible: true }); pOk = rp.status >= 200 && rp.status < 300 && !(rp.data && rp.data.error); fixed.prime = pOk ? true : { error: ipErr(rp) }; } catch (e) { fixed.prime = { error: String(e && e.message || e).slice(0, 60) }; }
  }
  await rfPut(env, sid, null, true); await useAdd(env, 'refund', sid);
  await paidAdd(env, sid, { k: 'refund', w: 'khôi phục khi chết: ' + s.species + (gOk ? ' ' + g + '%' : '') + (mOk ? ' + đột biến' : '') + (pOk ? ' + Prime' : ''), f: 0, r: JSON.stringify(fixed).slice(0, 180) });
  return [{ ok: true, code: 'done', species: s.species, growth: gOk ? g : null, muts_only: !gOk, left: Math.max(0, RF_DAY - used - 1), fixed }, 200];
}
// ===== 7/12: TỰ KHOÁ TĂNG TRƯỞNG Ở 88% (Gói Cao Cấp 999.000đ) — 5 lần / ngày. Trạm tự đọc % từ Synstack (không tin số app gửi).
const AF_PCT = 88, AF_DAY = 5;
async function autoFreeze(env, pl) {
  const sid = String(pl.s);
  if (!(await dgIsVip(env, sid))) return [{ ok: false, code: 'not_vip', message: 'Tự khoá tăng trưởng ở 88% chỉ dành cho Gói Cao Cấp 999.000đ.' }, 200];
  const w = throttle('af:' + sid, 60e3);
  if (w) return [{ ok: false, code: 'too_soon', retry_in: w }, 429];
  const used = await usedToday(env, 'afreeze', sid);
  if (used >= AF_DAY) return [{ ok: false, code: 'day_limit', message: 'Hôm nay đã tự khoá đủ ' + AF_DAY + ' lần — mai tiếp nhé.' }, 200];
  const L = await liveDino(env, sid);
  if (!L || !isFinite(L.growth)) { last.delete('af:' + sid); return [{ ok: true, code: 'no_dino' }, 200]; }
  if (L.growth < AF_PCT - 0.5) { last.delete('af:' + sid); return [{ ok: true, code: 'not_yet', growth: L.growth }, 200]; }
  if (L.frozen === true) { last.delete('af:' + sid); return [{ ok: true, code: 'already', message: 'Con này đã tạm dừng tăng trưởng sẵn — không khoá thêm.' }, 200]; } // 8/12: kiểm tra trước khi khoá
  if (L.growth > AF_PCT + 2) { last.delete('af:' + sid); return [{ ok: true, code: 'over', growth: L.growth, message: 'Con đang chơi đã lớn quá 88% (có thể lấy từ kho / đã khoá trước) — không tự khoá.' }, 200]; } // 8/12: không khoá con 100%
  let r = { data: null }, res;
  if (env.ISLEPILOT_API_KEY) res = await ipAct(env, sid, 'dino.growth_freeze', { freeze: true }); // 13/12: lệnh dừng tăng trưởng của IslePilot
  else {
    r = await api(env, 'POST', '/actions/dino.growth_freeze', { steam_id: sid, freeze: true, reason: 'Overlay Vietnam Ultra · tự khoá tăng trưởng ở ' + AF_PCT + '% (Gói Cao Cấp)' });
    if (r.status >= 300) { last.delete('af:' + sid); return [{ ok: false, message: errMsg(r) }, 502]; }
    res = await actionResult(env, r.data && r.data.id);
  }
  if (res.startsWith('fail')) { last.delete('af:' + sid); return [{ ok: false, message: res.slice(5) }, 502]; }
  await useAdd(env, 'afreeze', sid);
  await paidAdd(env, sid, { k: 'afreeze', w: 'tự khoá tăng trưởng ở ' + AF_PCT + '%: ' + L.species, f: 0, r: res, a: r.data && r.data.id });
  return [{ ok: true, code: 'done', species: L.species, growth: Math.round(L.growth * 10) / 10, left: Math.max(0, AF_DAY - used - 1) }, 200];
}

// ===== 7/12: THÔNG BÁO HẸN GIỜ — bot VNUT Tram đăng vào kênh thông báo của server Discord đúng giờ hẹn (1 lần).
// Cloudflare Pages không có hẹn giờ → kiểm khi có yêu cầu tới Trạm (app người chơi gọi liên tục) + GET /v1/ann (lịch của chủ gọi lúc 6:00).
// Đánh dấu "đã đăng" trong KV TRƯỚC khi đăng để không đăng trùng.
const ANN = { id: 'ann-7.9.211', at: Date.parse('2026-12-07T11:30:00+07:00'), ch: '1562366257712467989', msgs: ["@everyone\n\n# 🦖 VIET NAM ULTRA × TRỢ LÝ AI — KỶ NGUYÊN MỚI CỦA THE ISLE 🤖\n\nViet Nam Ultra **tiên phong đưa Trợ lý AI vào The Isle Evrima**. Chơi game giờ có thêm một người bạn đồng hành: luôn sẵn sàng giải đáp, nhắc nhở và quan tâm tới bạn, 24/7.\n\nApp **VNUT Auto Nuôi 7.9.211** đã ra mắt. App tự cập nhật, hoặc tải bản mới tại kênh tải app.\n\n━━━━━━━━━━━━━━━━━━━━\n## 🤖 TRỢ LÝ AI NGAY TRONG GAME\n> 🎮 **Bấm F4** khi đang chơi là khung chat Trợ lý AI hiện ngay bên phải màn hình, không cần thoát game.\n> 💬 Hỏi gì cũng được: cách nuôi, thức ăn từng loài, đột biến, nhiệm vụ, gói thành viên, cách dùng app…\n> ⌨️ Gõ **tiếng Việt có dấu** ngay trong khung chat (bộ gõ Telex có sẵn).\n> 💭 Trợ lý **chủ động hỏi thăm** bạn trên màn hình game: khủng long đang đói, khát, gãy chân, chảy máu… là được nhắc ngay.\n> 💪 Thua trận được **động viên**, spawn con non mới được **chào đón**, 5 phút trước giờ reset được **nhắc nhấn H ngủ hoặc cất vào kho**.\n\n━━━━━━━━━━━━━━━━━━━━\n## ⚙️ TỰ ĐỘNG NUÔI — TREO MÁY VẪN LỚN\n> 💧 Tự cho uống, cho ăn, làm đầy dinh dưỡng, gọi tiếp tế thịt\n> ❤️ Tự hồi máu, hồi thể lực, chữa gãy xương, tự Set Prime\n> 📦 Lớn tới % bạn đặt là **tự cất kho**, tự cộng đột biến khi cất\n> 🐣 **Tự spawn con non**, tự ngủ khi đầy kho\n> 🛟 **Thoát hiểm khi treo máy**: treo máy mà bị cắn là app tự cất kho cứu con\n> 📱 **Báo về điện thoại** qua bot Discord khi bị tấn công, sắp chết, lớn xong…\n> 🎁 Có gói Tự động nuôi là dùng **miễn phí** các dịch vụ: tối đa 40 lần/ngày\n> 👥 Khung dưới màn hình game giờ hiện luôn **số người đang chơi trong máy chủ**", "━━━━━━━━━━━━━━━━━━━━\n## 👑 GÓI CAO CẤP 999.000đ — QUYỀN LỢI MỚI\n> ⚠️ **Cảnh báo nguy hiểm**: Trợ lý AI nhắc khi có khủng long lạ tới gần trong vòng 500 m\n> ⚔️ **Thắng combat hồi máu**: hạ gục người chơi khác là hồi ngay +20% máu và thể lực\n> ♻️ **Khôi phục khủng long khi chết**: con từ 8 đột biến trở lên chết vì giao tranh hay môi trường, spawn lại cùng loài là được trả lại % trưởng thành + đột biến (5 lần/ngày)\n> 🔒 **Tự khoá tăng trưởng ở 88%** (5 lần/ngày)\n> ➕ Kèm Battle Pass Premium, gara 12 chỗ, skin nâng cao, +20% điểm, chỉnh đột biến miễn phí\n\n━━━━━━━━━━━━━━━━━━━━\n🚀 **Bấm TAB trong game để mở app, bấm F4 để gặp Trợ lý AI.**\nCó thắc mắc gì, hỏi Trợ lý AI trước nhé, trợ lý trả lời ngay!\n\n**Viet Nam Ultra — Chơi thông minh hơn cùng AI.** 🦖🤖"] };
const ANN2 = { id: 'ann-rex-7.9.212-bt', at: Date.parse('2026-12-07T12:20:00+07:00'), ch: '1562366257712467989', msgs: ["@everyone\n\n# 🦖 T-REX ĐẤU TRICERATOPS — HỒI MÁU NGAY KHI ĐÁNH XONG!\n\nTừ **VNUT Auto Nuôi 7.9.212** (app tự cập nhật), **T-Rex** đấu với **Triceratops** xong mà còn sống sẽ được **tự động hồi máu và thể lực**, Trợ lý AI báo ngay trên màn hình game.\n\n> 🩸 **+30% máu** và **+30% thể lực** sau mỗi trận T-Rex đấu Triceratops\n> ⏱️ Tối đa **1 lần / 2 phút**, áp dụng cho **mọi người dùng app**, không cần mua gói\n> 🤖 Hồi xong là **Trợ lý AI báo ngay** trong game\n\n⚠️ Chỉ áp dụng khi **T-Rex** đấu với **Triceratops**.\n\n**Bấm TAB trong game để mở app · F4 để hỏi Trợ lý AI.** 🦖⚔️"] }; // 7/12: thông báo T-Rex đấu Triceratops → #🛠️・cập-nhật-bảo-trì
const ANN3 = { id: 'ann-x8-0812', at: Date.parse('2026-12-08T14:45:00+07:00'), chName: 'thông-báo', msgs: ["@everyone\n\n📢 **THÔNG BÁO: MỞ VÙNG TĂNG TRƯỞNG X8 TỐI NAY** 📢\n\nChào toàn thể anh em **Viet Nam Ultra**!\n\nMấy hôm nay hệ thống máy chủ liên tục bị tấn công DDoS, khiến anh em gặp không ít khó khăn trong quá trình nuôi dưỡng khủng long: máy chủ phải khởi động lại nhiều lần, bị văng, mất thời gian chăm DINO.\n\nĐể bù đắp và **tri ân tất cả mọi người đã luôn đồng hành, ủng hộ server**, BQT quyết định:\n\n🦖 **MỞ VÙNG TĂNG TRƯỞNG X8** cho mọi người cùng nuôi!\n\n⏰ Thời gian: **từ 18:00 đến 00:00 tối nay (08/12)**\n📍 Áp dụng: tất cả người chơi trên máy chủ\n\nBQT xin lỗi vì những bất tiện vừa qua và vẫn đang tiếp tục làm việc với nhà cung cấp để xử lý triệt để. Cảm ơn anh em đã kiên nhẫn và luôn ủng hộ Viet Nam Ultra! ❤️"] }; // 8/12: kênh #thông-báo — tìm theo tên
const ANN4 = { id: 'ann-gara-0812', at: Date.parse('2026-12-08T18:00:00+07:00'), ch: '1562366257712467989', msgs: ["@everyone\n\n🚨 **THÔNG BÁO GẤP VỀ KHO KHỦNG LONG (GARA)** 🚨\n\nTừ thời điểm này, anh em **KHÔNG sử dụng website** để cất kho hoặc lấy khủng long ra khỏi kho (gara).\n\n✅ **Chỉ sử dụng chức năng KHO trong ứng dụng Overlay Vietnam Ultra (Auto Nuôi)** — nhấn **TAB** trong game → vào tab **KHO KHỦNG LONG**.\n\nỨng dụng đã được cập nhật để xử lý cất kho / lấy ra an toàn hơn: tự chờ, tự thử lại và báo rõ từng bước.\n\n⚠️ **Lưu ý:** Mọi trường hợp cất kho / lấy khủng long **trên website** xảy ra lỗi (mất khủng long, kẹt kho, mất đột biến, sai % trưởng thành...), **BQT sẽ KHÔNG chịu trách nhiệm và KHÔNG hỗ trợ đền bù.**\n\nAnh em nhớ **tắt và mở lại ứng dụng** để cập nhật bản mới nhất nhé. Cảm ơn mọi người! ❤️"] }; // 8/12: kênh #cập-nhật-bảo-trì
const ANN5 = { id: 'ann-gara-fix-0912', at: Date.parse('2026-12-09T04:30:00+07:00'), chName: 'bảo-trì', msgs: ["@everyone\n\n✅ **HỆ THỐNG GARA ĐÃ ĐƯỢC SỬA XONG** ✅\n\nHệ thống Gara (kho khủng long) đã hoạt động lại bình thường. Anh em có thể **cất khủng long** và **lấy khủng long ra** như cũ.\n\n📌 **Cách dùng đúng:**\n> Vào game → nhấn **TAB** → mục **THÔNG TIN KHỦNG LONG**\n> • Bấm **GỬI KHO** để cất khủng long đang chơi\n> • Bấm ô **KHO KHỦNG LONG** để xem kho và **LẤY RA** khủng long đã cất\n\n⚠️ **LƯU Ý QUAN TRỌNG:**\nAnh em **chỉ sử dụng Gara trong app khi nhấn TAB trong game**.\n**KHÔNG** cất / lấy khủng long trên **website** hoặc qua menu **F5**.\nNếu dùng ở website hoặc F5 mà xảy ra lỗi (mất khủng long, mất đột biến, mất % trưởng thành…), **admin sẽ không chịu trách nhiệm và không hỗ trợ khôi phục**.\n\nCảm ơn anh em đã kiên nhẫn chờ đợi! Chúc mọi người chơi vui vẻ 🦖"] }; // 9/12: báo Gara đã sửa xong — kênh cập nhật / bảo trì
// 12/12: tặng code VNUT (100 ULTRA) — Trạm tự tạo code ngay trước khi đăng bài (không giới hạn lượt, mỗi tài khoản 1 lần, không hết hạn)
const ANN6 = { id: 'ann-code-vnut-1212', at: Date.parse('2026-12-12T19:30:00+07:00'), chName: 'thông-báo', code: { code: 'VNUT', pts: 100 }, msgs: ["@everyone\n\n🎁 **CODE THƯỞNG 100 ULTRA CHO TẤT CẢ ANH EM** 🎁\n\nBQT Viet Nam Ultra gửi tặng mọi người code **VNUT** — nhập là nhận ngay **100 ULTRA** vào ví!\n\n**Cách nhận:**\n1️⃣ Mở app **Overlay Vietnam Ultra** (app tự cập nhật lên bản mới nhất)\n2️⃣ Vào game, nhấn **TAB** để mở app → chọn tab **NHIỆM VỤ**\n3️⃣ Bấm nút **🎟 NHẬP CODE**, gõ **VNUT** rồi bấm **NHẬN**\n\nMỗi tài khoản nhận được **1 lần**. Chúc anh em chơi vui! 🦖"] };
// 15/12 04:11 (chủ server duyệt): 6:00 sáng 15/12 đăng bài Tự động trùng sinh vào kênh cập nhật · bảo trì, kèm hình bảng cài đặt
const ANN7 = { id: 'ann-trungsinh-1512', at: Date.parse('2026-12-15T06:00:00+07:00'), chName: 'bảo-trì', img: 'https://raw.githubusercontent.com/cokhigialai-pixel/vnut-auto-nuoi/main/tram/img/tu-dong-trung-sinh-8.8.png', msgs: ["@everyone\n# 🧬 TỰ ĐỘNG TRÙNG SINH — ĐÃ CÓ TRONG APP 8.8\n**Không cần ngồi nuôi. Tối về là có khủng long đi combat.**\n\n**App tự làm hết:**\n• Lên **100%** → tự trùng sinh lên đời mới, về 25%, đột biến cũ dồn xuống ô nhỏ.\n• Lặp từ **F0 → F3**, mỗi đời tự cộng **4 đột biến bạn chọn sẵn**.\n• **F3 đạt 88%** → con đó vào kho đủ **16 đột biến**, app đổi ngay sang con non kế tiếp.\n• **Thứ tự nuôi:** chọn trước từng con theo số slot kho (ví dụ con 1–5 T-Rex, con 6–10 Trice).\n• **Kho đầy** hoặc nuôi hết danh sách → khủng long tự ngủ, app **báo về điện thoại**.\n\n**Cách dùng:** mở app → **Tự động nuôi** → ô **Tự động trùng sinh** → **CÀI ĐẶT** → chọn thứ tự nuôi và đột biến → bật công tắc.\n\n**Lưu ý:** hiện hỗ trợ **T-Rex** và **Trice** · cần **gói Tự Động Nuôi** · app tự cập nhật lên 8.8 khi mở."] };
const ANNS = [ANN, ANN2, ANN3, ANN4, ANN5, ANN6, ANN7];
let annChk = 0, annDone = false;
async function annOne(env, A) {
  if (Date.now() < A.at || Date.now() - A.at > 6 * 3600e3) return { id: A.id, due: Date.now() >= A.at };
  const k = 'ann:' + A.id;
  if (!A.ch && A.chName) { // tìm kênh theo tên trong máy chủ (kênh chữ / kênh thông báo, bỏ 'phụ')
    try { const r = await fetch('https://discord.com/api/v10/guilds/' + MEM_GUILD + '/channels', { headers: { Authorization: 'Bot ' + env.DISCORD_BOT_TOKEN } }); const L = await r.json();
      const c = (Array.isArray(L) ? L : []).filter(x => (x.type === 0 || x.type === 5) && String(x.name || '').includes(A.chName) && !/phụ/.test(x.name)).sort((a, b) => a.name.length - b.name.length)[0];
      if (c) A.ch = c.id; } catch (e) {}
    if (!A.ch) return { id: A.id, err: 'no_channel' };
  }
  if (await env.KV.get(k)) return { id: A.id, done: true };
  if (A.code) { // bài tặng code: tạo code trước, tạo không được thì chưa đăng
    try { const ck = 'rc:' + A.code.code; if (!(await env.KV.get(ck))) await env.KV.put(ck, JSON.stringify({ pts: A.code.pts, max: 0, used: 0, exp: 0, at: Date.now(), note: 'thông báo ' + A.id })); if (!(await env.KV.get(ck))) return { id: A.id, err: 'code' }; } catch (e) { return { id: A.id, err: 'code' }; }
  }
  // 8/12: KV không khoá được khi 2 máy của Cloudflare cùng chạy một lúc → bài X8 bị đăng 2 lần. Giờ giữ chỗ bằng D1 (chỉ 1 máy giành được)
  if (env.DB) { try { await env.DB.prepare('CREATE TABLE IF NOT EXISTS ann_lock (id TEXT PRIMARY KEY, at INTEGER)').run(); const w = await env.DB.prepare('INSERT OR IGNORE INTO ann_lock (id, at) VALUES (?, ?)').bind(A.id, Date.now()).run(); if (!w || !w.meta || w.meta.changes !== 1) return { id: A.id, done: true }; } catch (e) { return { id: A.id, err: 'lock' }; } }
  await env.KV.put(k, String(Date.now()), { expirationTtl: 30 * 86400 });
  const res = [];
  for (let i = 0; i < A.msgs.length; i++) {
    const r = await fetch('https://discord.com/api/v10/channels/' + A.ch + '/messages', { method: 'POST', headers: { Authorization: 'Bot ' + env.DISCORD_BOT_TOKEN, 'content-type': 'application/json' }, body: JSON.stringify(Object.assign({ content: A.msgs[i], allowed_mentions: { parse: i === 0 ? ['everyone'] : [] } }, A.img && i === A.msgs.length - 1 ? { embeds: [{ image: { url: A.img } }] } : {})) });
    res.push(r.status);
  }
  try { await env.KV.put(k, JSON.stringify({ at: Date.now(), st: res }), { expirationTtl: 30 * 86400 }); } catch (e) {}
  return { id: A.id, posted: res };
}
async function annDedupe(env, A) { // 8/12: bài X8 bị đăng trùng 2 lần → bot tự xoá bài thừa (giữ bài đăng sớm nhất), chạy 1 lần
  if (!env.DB || Date.now() > Date.parse('2026-12-09T00:00:00+07:00')) return;
  try { await env.DB.prepare('CREATE TABLE IF NOT EXISTS ann_lock (id TEXT PRIMARY KEY, at INTEGER)').run(); const w = await env.DB.prepare('INSERT OR IGNORE INTO ann_lock (id, at) VALUES (?, ?)').bind('dedupe:' + A.id, Date.now()).run(); if (!w || !w.meta || w.meta.changes !== 1) return; } catch (e) { return; }
  const H = { Authorization: 'Bot ' + env.DISCORD_BOT_TOKEN };
  try {
    let ch = A.ch;
    if (!ch) { const L = await (await fetch('https://discord.com/api/v10/guilds/' + MEM_GUILD + '/channels', { headers: H })).json(); const c = (Array.isArray(L) ? L : []).filter(x => (x.type === 0 || x.type === 5) && String(x.name || '').includes(A.chName) && !/phụ/.test(x.name)).sort((a, b) => a.name.length - b.name.length)[0]; if (c) ch = c.id; }
    if (!ch) return;
    const me = await (await fetch('https://discord.com/api/v10/users/@me', { headers: H })).json();
    const M = await (await fetch('https://discord.com/api/v10/channels/' + ch + '/messages?limit=50', { headers: H })).json();
    const mine = (Array.isArray(M) ? M : []).filter(m => m.author && m.author.id === me.id && String(m.content || '').includes('MỞ VÙNG TĂNG TRƯỞNG X8 TỐI NAY')).sort((a, b) => (BigInt(a.id) < BigInt(b.id) ? -1 : 1));
    for (const m of mine.slice(1)) { await fetch('https://discord.com/api/v10/channels/' + ch + '/messages/' + m.id, { method: 'DELETE', headers: H }); }
  } catch (e) {}
}
async function annTick(env) { // đăng các thông báo hẹn giờ (mỗi cái 1 lần)
  if (annDone || !env.KV || !env.DISCORD_BOT_TOKEN) return { done: annDone };
  if (Date.now() - annChk < 20e3) return { wait: true }; annChk = Date.now();
  try { await annDedupe(env, ANN3); } catch (e) {}
  const out = []; let open = false;
  for (const A of ANNS) { const r = await annOne(env, A); out.push(r); if (!r.done && !r.posted && Date.now() - A.at <= 6 * 3600e3) open = true; }
  if (!open) annDone = true;
  return { list: out };
}

// ===== 7/12: TRỢ LÝ AI (Cloudflare Workers AI — gói miễn phí 10.000 Neurons/ngày). Ai dùng app cũng hỏi được.
// Cần binding Workers AI tên "AI" trong Cloudflare Pages (vnut-tram → Settings → Bindings). Không có → báo "chưa bật".
// Chỉ trả lời, không làm gì trong game / ví. Trạm tự đếm Neuron ước tính để không vượt suất miễn phí (không tốn tiền).
const AI_MODEL = '@cf/google/gemma-4-26b-a4b-it', AI_MODEL2 = '@cf/meta/llama-3.1-8b-instruct-fp8-fast';
const AI_COST = { [AI_MODEL]: [9091, 27273], [AI_MODEL2]: [4119, 34868] }; // Neuron / 1 triệu token (vào, ra)
const AI_USER_DAY = 20, AI_SRV_NEURON = 8500, AI_MAXQ = 400;
const AI_KB = `Bạn là "Trợ lý VNUT", trợ lý của app Overlay Vietnam Ultra cho server The Isle Evrima "Viet Nam Ultra" (website vietnamultra.com).
Luôn trả lời bằng tiếng Việt, xưng "mình", gọi người chơi là "bạn". RẤT NGẮN GỌN: 1–3 câu, tối đa khoảng 50 chữ. Vào thẳng câu trả lời, không chào hỏi, không xin lỗi dài dòng, không nhắc lại câu hỏi, không câu kết kiểu "Mình luôn ở đây hỗ trợ bạn". Chỉ liệt kê khi thật cần, tối đa 3 gạch đầu dòng ngắn.
Chỉ trả lời về The Isle Evrima, server Viet Nam Ultra và app Overlay Vietnam Ultra. Câu hỏi ngoài lề: lịch sự từ chối và gợi ý hỏi về game/app.
Không biết chắc thì nói không chắc và gợi ý hỏi admin trên Discord Viet Nam Ultra. Không bịa luật, giá, tỉ lệ.
Bạn KHÔNG làm được việc gì trong game, ví ULTRA hay tài khoản — chỉ hướng dẫn. Không bao giờ hỏi mật khẩu, mã kích hoạt, số tài khoản.

KIẾN THỨC VỀ APP:
- Mở/ẩn app: bấm TAB trong game. App chỉ chạy khi bạn đang ở trong server Viet Nam Ultra.
- Tab TỰ ĐỘNG NUÔI (cần mã kích hoạt; mua trong app bằng chuyển khoản QR: 49.000đ/1 ngày, 149.000đ/7 ngày, 399.000đ/30 ngày, có dùng thử 1 giờ miễn phí 1 lần):
  bấm vào từng ô để BẬT/TẮT, sửa số trong ô để đặt mức, rồi bấm "▶ BẬT TỰ ĐỘNG" ở góc dưới phải. Các ô: làm đầy khát, cho ăn no, làm đầy dinh dưỡng, gọi tiếp tế thịt, cảnh báo ngạt nước (ô-xy thấp thì kêu), hồi máu (tối đa 50%), hồi thể lực, chữa gãy xương, tự Set Prime, thoát hiểm khi treo máy (treo máy mà bị cắn thì tự cất kho cứu con), tự gửi kho khi lớn tới % đặt, tự cộng đột biến khi cất kho (bộ 4 ô chọn bằng nút CHỌN), tự ngủ khi đầy kho, tự spawn con non (chọn loài ở bảng bên phải, bấm GHI THAO TÁC 1 lần), báo về điện thoại (bot Discord nhắn riêng; bấm GỬI THỬ; cần liên kết Discord trên vietnamultra.com).
  Dịch vụ cho người có gói là MIỄN PHÍ, không trừ ULTRA: tối đa 40 lần/ngày tính chung, mỗi lệnh cách nhau 10 phút; làm đầy dinh dưỡng không giới hạn lượt, cách nhau 1 phút; sửa % trưởng thành 1 lần/ngày.
  Dính đánh nhau với người chơi khác thì Tự động nuôi tạm khoá 15 phút (các tab khác vẫn dùng được). Đứng yên trong game khi app cất kho hoặc sửa %.
  Dịch chuyển tới khu vực trên bản đồ hiện đang BẢO TRÌ.
- Tab NHIỆM VỤ: 3 nhiệm vụ trong ngày (đổi đề lúc 0h) + thưởng thêm khi xong 3 cái; Hành trình huyền thoại 6 chương làm 1 lần; điểm danh 7 ngày (bỏ 1 ngày là tính lại); đấu trường tuần (chốt 0h thứ Hai). Phần thưởng là rương Gỗ/Tím/Vàng/Huyền Thoại mở ra ULTRA vào ví; giờ vàng 20h–22h rương lên 1 bậc; mỗi người tối đa 100 ULTRA/ngày từ nhiệm vụ. Bấm nút "?" trên mỗi nhiệm vụ để xem cách làm.
- Tab BANG HỘI: lập bang miễn phí (tên, tag 2–4 ký tự, huy hiệu, màu) hoặc xin vào bang ở mục Tuyển quân; trưởng bang + tối đa 3 phó bang duyệt đơn. Rời bang xong vào bang khác được ngay. Điểm bang mỗi tuần: hạ người chơi từ 50% trưởng thành +10 (con nhỏ +2, cùng 1 người chỉ tính 2 lần/ngày), mỗi 10 phút chơi +1, hạ người cùng bang −20. Hết tuần (0h thứ Hai) 3 bang đứng đầu: thành viên ở bang từ 3 ngày và có ≥30 điểm tuần nhận 50/30/20 ULTRA. Nhiệm vụ bang tuần xong → XP bang + 100 ULTRA vào quỹ, người góp sức nhận thêm 10 ULTRA. Cấp bang 1–10 theo XP, mỗi cấp thêm 2 chỗ thành viên. Chiến tranh bang: trưởng/phó tuyên chiến (quỹ trả 100 ULTRA), bên kia chấp nhận trong 24 giờ, đánh 7 ngày, hạ người bên kia ×2 điểm, bên thắng +500 XP và 200 ULTRA vào quỹ. Quỹ bang chỉ góp vào và dùng cho việc chung của bang (mở thêm chỗ, đổi tên/huy hiệu, tuyên chiến), không rút về ví ai. Bang từ 3 người có vai trò riêng trên Discord. Tag bang hiện trên popup hạ gục.
- Ô BUFF FULL ABY ở THÔNG TIN KHỦNG LONG: làm đầy cả 3 chỉ số dinh dưỡng (tinh bột, đạm, béo) ngay, 5 ULTRA mỗi lần.
- XỔ SỐ (nhấn F3 khi đang chơi, không nằm trong app TAB): vé 10 ULTRA là 1 số có 3 chữ số 000–999, tự chọn hoặc chọn ngẫu nhiên, mỗi người tối đa 20 vé mỗi kỳ. 20:00 mỗi tối quay 3 số: giải nhất 1.000, giải nhì 500, giải ba 300 ULTRA; vé trùng số giải nào nhận đủ giải đó, tiền tự vào ví ULTRA; không ai trúng thì giải bỏ trống. Khoá sổ 19:59, vé mua sau đó tính cho kỳ hôm sau. Kết quả hiện popup trên màn hình game lúc 20:00; nhãn quảng cáo xổ số luôn hiện trên màn hình game.
- LIÊN KẾT DISCORD: vào GÓI THÀNH VIÊN bấm LIÊN KẾT DISCORD → trang Discord chính thức mở trên trình duyệt của máy → bấm Ủy quyền là xong, app tự cập nhật (chưa đăng nhập Discord trên trình duyệt thì quét mã QR bằng app Discord trên điện thoại, khỏi gõ mật khẩu). Mỗi Discord chỉ gắn 1 tài khoản Steam, liên kết lại thì thay cái cũ. Cần liên kết để mua gói thành viên và nhận Báo về điện thoại.
- Tab GÓI THÀNH VIÊN ULTRA: mua ô kho (garage), skin nâng cao, Battle Pass Premium, nạp ULTRA (1.000đ = 1 ULTRA) bằng chuyển khoản QR, tiền về tự kích hoạt.
- Các tab khác: Thông tin khủng long, Kho khủng long, Ngoại hình (skin), Nhật ký chiến đấu, Đột biến (chọn bộ 4 đột biến yêu thích theo loài và đời F0–F3), Bản đồ, Trò chơi, Bảng TAB trong game.
- Tab THÔNG TIN KHỦNG LONG: chỉ số sinh tồn (máu, thể lực, ô-xy, đói, khát) và dinh dưỡng (tinh bột, chất đạm, chất béo) của con đang chơi; bảng THỨC ĂN của loài (món, chất, tìm ở đâu); thanh giờ trong game. Các nút: Gửi kho, Lấy ra, Hạ sát (tự huỷ con đang chơi), Gỡ kẹt (bị kẹt địa hình), Gỡ thức ăn kẹt, Dịch chuyển (tới chỗ người chơi khác hoặc dùng mã dịch chuyển), Prime, Hồi máu, Tạm dừng/Tiếp tục tăng trưởng (các nút này dùng điểm của web theo giá web).
- Tab KHO KHỦNG LONG: danh sách khủng long đã cất trong kho (garage) của bạn; bấm để lấy ra chơi hoặc cất con đang chơi vào. Trước khi lấy ra, app lưu đột biến + % trưởng thành và tự khôi phục nếu bị mất trong 10 phút. Hết ô kho thì mua thêm ở tab GÓI THÀNH VIÊN.
- Tab NGOẠI HÌNH KHỦNG LONG (Skin Studio): chỉnh màu/hoa văn khủng long. Gói Skin Nâng Cao mở khoá 3 tab trong Skin Studio, skin cầu vồng (đổi màu liên tục), glitch, hình xăm, viết tên, mặt nạ.
- Tab NHẬT KÝ CHIẾN ĐẤU: lịch sử đánh nhau của bạn (gây/nhận sát thương, hạ gục, bị hạ) lấy từ website.
- Tab ĐỘT BIẾN: bên trái là danh sách đột biến hợp với loài đang chơi, bên phải là bảng 4 ô. Bấm CỘNG ở đột biến rồi xác nhận để đặt vào ô. Có thể lưu bộ 4 đột biến yêu thích riêng cho từng loài và từng đời F0, F1, F2, F3 (bấm chip F0–F3 để lưu/sửa/xoá) — con sau cùng loài sẽ tự dùng bộ đó. Ô 4 là ô 75% · PRIME. Một số đột biến chỉ đặt được ở ô nhất định hoặc chỉ cho con cái.
- Tab BẢN ĐỒ: bản đồ server, xem vị trí của bạn và các vùng di cư đang mở (vòng tròn) — đứng trong vùng di cư để làm nhiệm vụ "Dân di cư".
- Tab TRÒ CHƠI: các trò chơi giải trí của website vietnamultra.com, chơi bằng xu.
- Nút BẢNG TAB TRONG GAME: ẩn app và mở bảng TAB (Status Report) của game. Bấm TAB lần nữa đóng hết.
- Phím F5 trong game mở bảng "Evrima Live" của website; mở app bằng TAB thì bảng F5 tự ẩn.
- Khủng long ăn thịt: ăn thịt/xác con mồi, cá (sông, hồ, bờ biển), trứng (tổ khủng long); không ăn được cây cỏ. Khủng long ăn cỏ không ăn được thịt.
- Lỗi thường gặp: app không mở → kiểm tra đang trong server Viet Nam Ultra; Báo về điện thoại không có tin → liên kết Discord (GÓI THÀNH VIÊN → LIÊN KẾT DISCORD) và cho phép tin nhắn riêng từ thành viên server; hết lượt miễn phí → chờ hôm sau.`;
const AI_SPF = {"triceratops": "Tinh bột: Cam vằn, Cúc vạn thọ, Chuối, Mít (tìm ở Đường ray phía Tây, Rừng rậm, Đồng cỏ); Đạm: Cây thùa, Hoa cúc vu, Ngọn dương xỉ, Hoa ba cánh, Cỏ ba lá đỏ (tìm ở Đồng cỏ, Rừng rậm, Đường ray phía Tây); Béo: Hạt điều, Bí ngô, Đu đủ, Hạt Brazil (tìm ở Đồng bằng Đông Bắc, Đồng cỏ, Rừng rậm)", "stegosaurus": "Tinh bột: Cúc vạn thọ, Chuối, Mít (tìm ở Đường ray phía Tây, Rừng rậm, Đồng cỏ); Đạm: Ngọn dương xỉ, Hoa ba cánh, Cỏ ba lá đỏ (tìm ở Rừng rậm, Đường ray phía Tây, Rừng thưa, đồng bằng); Béo: Đu đủ, Hạt Brazil (tìm ở Rừng rậm)", "tenontosaurus": "Tinh bột: Cỏ ba lá xanh, Xoài, Cúc vạn thọ, Chuối, Mít, Lý chua đỏ (tìm ở Đường ray phía Tây, Rừng rậm, Rừng thưa, đồng bằng); Đạm: Liễu lan, Ngọn dương xỉ, Hoa ba cánh, Cỏ ba lá đỏ, Củ khoai dại (tìm ở Rừng rậm, Đường ray phía Tây, Bãi bùn); Béo: Nấm Russula, Dừa, Đu đủ, Hạt Brazil, Dây khoai dại (tìm ở Ven biển, Rừng rậm, Đầm lầy)", "maiasaura": "Tinh bột: Cam vằn, Cúc vạn thọ, Thanh lương trà, Lý chua đỏ, Cỏ ba lá xanh (tìm ở Đồng cỏ, Ven biển, Đường ray phía Tây); Đạm: Cây thùa, Hoa cúc vu, Hoa củ cải, Liễu lan, Củ khoai dại, Cỏ ba lá đỏ (tìm ở Đồng cỏ, Đồng bằng Đông Bắc, Đồng bằng phía Nam); Béo: Hạt điều, Bí ngô, Củ cải (đào lên), Cỏ ba lá tím, Dây khoai dại (tìm ở Đồng bằng Đông Bắc, Đồng cỏ, Đồng bằng phía Nam)", "diabloceratops": "Tinh bột: Dưa sừng, Cỏ ba lá xanh, Xoài, Thanh lương trà (tìm ở Đầm lầy, Rừng thưa, đồng bằng, Bãi bùn); Đạm: Cây sơn, Nấm mỡ gà, Cỏ ba lá đỏ, Liễu lan, Hoa củ cải (tìm ở Đầm lầy, Rừng thưa, đồng bằng, Bãi bùn); Béo: Nấm Russula, Dừa, Củ cải (đào lên), Cỏ ba lá tím (tìm ở Ven biển, Đầm lầy, Cao nguyên)", "dryosaurus": "Tinh bột: Dưa sừng, Cam vằn, Cúc vạn thọ, Lý chua đỏ, Cỏ ba lá xanh (tìm ở Đồng cỏ, Đầm lầy, Ven biển); Đạm: Cây sơn, Nấm mỡ gà, Cỏ ba lá đỏ, Cây thùa, Hoa cúc vu, Củ khoai dại (tìm ở Đầm lầy, Đồng cỏ, Rừng thưa, đồng bằng); Béo: Nấm Russula, Hạt điều, Bí ngô, Dây khoai dại (tìm ở Đồng bằng Đông Bắc, Đồng cỏ, Đầm lầy)", "hypsilophodon": "Tinh bột: Dưa sừng, Cỏ ba lá xanh, Xoài, Chuối, Mít (tìm ở Rừng rậm, Đường ray phía Tây, Đầm lầy); Đạm: Cây sơn, Nấm mỡ gà, Cỏ ba lá đỏ, Liễu lan, Ngọn dương xỉ, Hoa ba cánh (tìm ở Đầm lầy, Rừng rậm, Đường ray phía Tây); Béo: Nấm Russula, Dừa, Đu đủ, Hạt Brazil (tìm ở Ven biển, Rừng rậm, Đầm lầy)", "kentrosaurus": "Tinh bột: Cỏ ba lá xanh, Xoài, Thanh lương trà, Cúc vạn thọ, Cam vằn (tìm ở Ven biển, Đồng cỏ, Rừng thưa, đồng bằng); Đạm: Liễu lan, Hoa củ cải, Hoa cúc vu, Cây thùa (tìm ở Đồng cỏ, Bãi bùn, Bờ biển cao nguyên); Béo: Dừa, Nấm Russula, Củ cải (đào lên), Cỏ ba lá tím (tìm ở Ven biển, Đầm lầy, Cao nguyên)", "pachycephalosaurus": "Tinh bột: Cỏ ba lá xanh, Xoài, Cam vằn, Cúc vạn thọ, Chuối, Mít (tìm ở Đường ray phía Tây, Rừng rậm, Ven biển); Đạm: Liễu lan, Cây thùa, Hoa cúc vu, Ngọn dương xỉ, Hoa ba cánh, Cỏ ba lá đỏ (tìm ở Đồng cỏ, Rừng rậm, Đường ray phía Tây); Béo: Nấm Russula, Dừa, Hạt điều, Bí ngô, Đu đủ, Hạt Brazil (tìm ở Ven biển, Đồng bằng Đông Bắc, Đồng cỏ)", "gallimimus": "Tinh bột: Cam vằn, Cua, Cúc vạn thọ, Thanh lương trà, Chuối, Mít (tìm ở Đường ray phía Tây, Rừng rậm, Đồng cỏ); Đạm: Cây thùa, Ếch, Hoa cúc vu, Hoa củ cải, Liễu lan, Ngọn dương xỉ, Hoa ba cánh, Cỏ ba lá đỏ (tìm ở Đồng cỏ, Rừng rậm, Đường ray phía Tây); Béo: Bí ngô, Củ cải (đào lên), Cỏ ba lá tím, Đu đủ, Hạt Brazil (tìm ở Rừng rậm, Đồng bằng Đông Bắc, Đồng bằng phía Nam)", "beipiaosaurus": "Tinh bột: Dưa sừng, Cua, Cá đàn, Thanh lương trà, Cúc vạn thọ, Chuối, Mít, Lý chua đỏ, Cỏ ba lá xanh (tìm ở Đường ray phía Tây, Rừng rậm, Đầm lầy); Đạm: Cây sơn, Ếch, Nấm mỡ gà, Cỏ ba lá đỏ, Hoa củ cải, Liễu lan, Ngọn dương xỉ, Hoa ba cánh, Củ khoai dại (tìm ở Đầm lầy, Rừng rậm, Đường ray phía Tây); Béo: Nấm Russula, Củ cải (đào lên), Cỏ ba lá tím, Đu đủ, Hạt Brazil, Dây khoai dại (tìm ở Rừng rậm, Đầm lầy, Ven biển)", "_herb": "Tinh bột: Cam vằn, Cúc vạn thọ, Chuối, Xoài (tìm ở Đồng cỏ, Ven biển, Đường ray phía Tây); Đạm: Cây thùa, Ngọn dương xỉ, Liễu lan, Cỏ ba lá đỏ (tìm ở Đồng bằng Đông Bắc, Đồng bằng phía Nam, Đồng cỏ); Béo: Hạt điều, Dừa, Bí ngô, Hạt Brazil (tìm ở Đồng bằng Đông Bắc, Đồng cỏ, Ven biển)", "oviraptor": "Tinh bột: Cỏ ba lá xanh, Chuối, Mít, Xoài, Cúc vạn thọ, Cam vằn, Cua, Trứng, Lợn rừng, Xương, Ceratosaurus, Herrerasaurus, Pachycephalosaurus (tìm ở Rừng rậm, Đường ray phía Tây, Ven biển); Đạm: Cây thùa, Ếch, Cỏ ba lá đỏ, Trứng, Ngọn dương xỉ, Liễu lan, Hoa cúc vu, Hoa ba cánh, Compy, Hươu, Thỏ (tìm ở Đồng bằng Đông Bắc, Đồng cỏ, Rừng rậm); Béo: Hạt Brazil, Hạt điều, Dừa, Trứng, Đu đủ, Bí ngô, Nấm Russula, Gallimimus, Maiasaura, Psittacosaurus (tìm ở Đồng bằng Đông Bắc, Rừng rậm, Đồng cỏ)"}; // thức ăn theo loài (từ dữ liệu app)
const AI_SPA = { trike: 'triceratops', stego: 'stegosaurus', tenonto: 'tenontosaurus', maia: 'maiasaura', diablo: 'diabloceratops', dryo: 'dryosaurus', hypsi: 'hypsilophodon', kentro: 'kentrosaurus', pachy: 'pachycephalosaurus', galli: 'gallimimus', beipi: 'beipiaosaurus', ovi: 'oviraptor' };
const AI_MUT = "- Tái tạo tế bào: Hồi máu nhanh hơn mọi lúc, mọi loài, mọi thời tiết (15/20/25% theo đời F0/F1/F2+)\n- Hồi máu khi mưa: Hồi máu nhanh hơn khi trời mưa (25/50/75% theo đời F0/F1/F2+)\n- Sống về đêm: Ban đêm hồi máu và cả phần máu bị khoá nhanh hơn (5/7/10% theo đời F0/F1/F2+)\n- Mô quang hợp: Ban ngày hồi máu và cả phần máu bị khoá nhanh hơn (5/7/10% theo đời F0/F1/F2+)\n- Quang hợp hồi sức: Chỉ loài ăn cỏ / ăn tạp (10/10/10% theo đời F0/F1/F2+)\n- Ăn hồi máu: Mỗi lần ăn hồi lại một ít máu (5/10/15% theo đời F0/F1/F2+) · chỉ ô 2/4\n- Xương chắc: Giảm sát thương do gãy xương gây ra (20/25/30% theo đời F0/F1/F2+)\n- Ăn xương: Chỉ loài ăn thịt\n- Da dày: Kháng chảy máu: máu chảy ít và cạn chậm hơn (15/20/25% theo đời F0/F1/F2+)\n- Đông máu nhanh: Nằm nghỉ thì không chết vì chảy hết máu — nằm xuống là cầm được máu\n- Cuồng máu: Chỉ loài ăn thịt (5/7/10% theo đời F0/F1/F2+)\n- Bản năng săn mồi: Chỉ loài ăn thịt (10/15/20% theo đời F0/F1/F2+)\n- Liều mạng: Chỉ loài ăn thịt (15/20/25% theo đời F0/F1/F2+) · chỉ ô 2/4\n- Chịu đau: Nhận ít sát thương hơn khi bị loài TO hơn mình đánh (15/20/25% theo đời F0/F1/F2+)\n- Hung hăng: Chỉ loài ăn cỏ / ăn tạp (5/10/15% theo đời F0/F1/F2+)\n- Hất mạnh: Chỉ loài ăn cỏ / ăn tạp (25/35/50% theo đời F0/F1/F2+) · chỉ ô 2/4\n- Ăn đồng loại: Chỉ loài ăn thịt (không có cho Deinosuchus, Ceratosaurus) · chỉ ô 2/4\n- Tiêu hoá tốt: Thanh đói giảm chậm hơn — đi xa, đánh lâu mà ít phải tìm đồ ăn (20/25/30% theo đời F0/F1/F2+)\n- Tiêu hoá nâng cao: Ba chỉ số dinh dưỡng giảm chậm hơn, dễ giữ dinh dưỡng tốt để lên Prime (10/15/25% theo đời F0/F1/F2+) · chỉ ô 2/3\n- Giữ nước lâu: Thanh khát giảm chậm hơn — hợp vùng khô, ít nước (20/25/30% theo đời F0/F1/F2+)\n- Ăn khoẻ: Ăn quá no được nhiều hơn mỗi lần, no lâu hơn trước khi đi xa (25/50/75% theo đời F0/F1/F2+) · chỉ ô 2\n- Hút máu: Chỉ loài ăn thịt (15/25/35% theo đời F0/F1/F2+)\n- Thích nghi khô hạn: Chỉ loài ăn cỏ / ăn tạp (15/20/25% theo đời F0/F1/F2+)\n- Tái hấp thu nước: Hồi nước từ từ khi trời mưa hoặc khi bơi trong nước ngọt (1/2/3 mức theo đời F0/F1/F2+)\n- Thận lọc muối: Uống được nước mặn (nước biển) · chỉ ô 2/3\n- Nhẹ bước: Dấu chân biến mất nhanh hơn — kẻ săn khó lần theo (50/50/50% theo đời F0/F1/F2+)\n- Lội nước: Ít bị chậm khi đi trong nước nông — qua sông, đầm lầy nhanh hơn (25/50/75% theo đời F0/F1/F2+)\n- Bơi giỏi: Bơi nhanh hơn (15/20/25% theo đời F0/F1/F2+)\n- Phổi lớn: Tăng lượng ô-xy — lặn được lâu hơn trước khi ngạt (15/20/25% theo đời F0/F1/F2+)\n- Phổi nhiều ngăn: Thể lực hồi nhanh hơn sau khi chạy / bơi nhanh liên tục (5/10/15% theo đời F0/F1/F2+) · chỉ ô 2/3\n- Gân chắc: Nhảy (và Pteranodon cất cánh) tốn ít thể lực hơn (25/35/50% theo đời F0/F1/F2+)\n- Sụn gối lớn: Ngã từ trên cao thì trừ thể lực trước, hết thể lực mới trừ máu — ít bị gãy chân vì ngã\n- Mắt dưới nước: Nhìn xa hơn khi ở dưới nước (5/10/20% theo đời F0/F1/F2+)\n- Mắt nhìn đêm: Chỉ loài ăn thịt (1/2/3 mức theo đời F0/F1/F2+) · chỉ ô 2\n- Cảnh giác cao: Chỉ loài ăn cỏ / ăn tạp (50/60/70% theo đời F0/F1/F2+)\n- Gọi hạ âm: Gõ chat gây ít tiếng ồn hơn — nói chuyện mà con khác khó nghe thấy (50/60/70% theo đời F0/F1/F2+)\n- Cảm nhận thời tiết: Chỉ loài ăn cỏ / ăn tạp\n- Sinh sản nhanh: Chỉ con cái (50/75/75% theo đời F0/F1/F2+) · chỉ con cái\n- Sinh sản khoẻ: Chỉ con cái · chỉ ô 2 · chỉ con cái\n- Sinh sản đơn tính: Chỉ con cái · chỉ ô 2 · chỉ con cái\n- Đổi giới tính: Đổi giới tính (đực ↔ cái) một lần\n- Sống bầy đàn: Chỉ loài ăn cỏ / ăn tạp, khi là trưởng nhóm (1.5/2/3× theo đời F0/F1/F2+)";
// 14/12: Trạm VPS không có Workers AI riêng → nhờ Trạm Cloudflare chạy hộ (vẫn là phần AI miễn phí 10.000 neuron/ngày của tài khoản).
// Hai bên dùng chung biến bí mật (chuyển nhà chép y nguyên) → cùng mã kiểm hotTok, không cần tạo thêm mã API nào.
const AI_RELAY = 'https://vnut-tram.pages.dev/v1/_airun';
// 14/12: nhà mạng Việt Nam chặn steamcommunity.com → Trạm VPS (máy ở VN) không tự xác minh đăng nhập Steam được.
// Nhờ Trạm Cloudflare hỏi Steam hộ — chỉ 2 loại: xác minh đăng nhập (OpenID) và hồ sơ công khai (ảnh đại diện / tên).
async function steamFetch(env, u, init) {
  if (!env || !env.TRAM_LOCAL_HOST) return fetch(u, init);
  const why = [], t = await hotTok(env), post = !!(init && init.method === 'POST');
  if (t) {
    const h = {}; for (const [k, v] of Object.entries((init && init.headers) || {})) h[k] = String(v);
    const body = JSON.stringify({ u, m: (init && init.method) || 'GET', h, b: init && init.body != null ? String(init.body) : null });
    for (let i = 0; i < (post ? 2 : 1); i++) { // 14/12: xác minh đăng nhập thử lại 1 lần nếu Trạm Cloudflare chưa trả lời được
      try {
        const r = await fetch(STEAM_RELAY, { method: 'POST', headers: { 'content-type': 'application/json', 'x-k': t }, body, signal: AbortSignal.timeout(12000) });
        const j = await r.json().catch(() => null);
        if (r.ok && j && j.ok) return new Response(j.body, { status: j.status, headers: { 'content-type': j.ct || 'text/plain; charset=utf-8' } });
        why.push('CF ' + r.status + (j && j.message ? ' ' + String(j.message).slice(0, 80) : ''));
        if (r.status === 400 || r.status === 403) break;
      } catch (e) { why.push('CF ' + String(e && e.message || e).slice(0, 80)); }
    }
  } else why.push('thiếu khoá');
  if (post) { try { const r = await fetch(u, Object.assign({}, init, { signal: AbortSignal.timeout(8000) })); if (r.ok) return r; why.push('trực tiếp ' + r.status); } catch (e) { why.push('trực tiếp ' + String(e && e.message || e).slice(0, 60)); } }
  throw new Error(why.join(' · '));
}
const STEAM_RELAY = 'https://vnut-tram.pages.dev/v1/_steam';
async function steamRelayApi(env, req) {
  const J = (o, st) => new Response(JSON.stringify(o), { status: st || 200, headers: { 'content-type': 'application/json; charset=utf-8', 'cache-control': 'no-store' } });
  const t = await hotTok(env); if (!t || req.headers.get('x-k') !== t) return J({ ok: false, message: 'forbidden' }, 403);
  let b; try { b = await req.json(); } catch (e) { return J({ ok: false }, 400); }
  const u = String(b && b.u || ''), post = b && b.m === 'POST';
  if (!(post ? u === 'https://steamcommunity.com/openid/login' : /^https:\/\/steamcommunity\.com\/profiles\/7656119\d{10}\/\?xml=1$/.test(u))) return J({ ok: false, message: 'url' }, 400);
  const h = {}; for (const k of ['content-type', 'user-agent']) { const v = b.h && (b.h[k] || b.h[k.replace(/(^|-)./g, (x) => x.toUpperCase())]); if (v) h[k] = String(v); }
  try { const r = await fetch(u, { method: post ? 'POST' : 'GET', headers: h, body: post ? String(b.b || '') : undefined }); return J({ ok: true, status: r.status, ct: r.headers.get('content-type') || '', body: await r.text() }); }
  catch (e) { return J({ ok: false, message: String(e && e.message || e).slice(0, 200) }, 502); }
}
function aiOn(env) { return !!(env.AI && typeof env.AI.run === 'function') || !!(env.TRAM_LOCAL_HOST && (env.ISLEPILOT_API_KEY || env.RCON_PASS)); }
async function aiRun(env, model, input) {
  if (env.AI && typeof env.AI.run === 'function') return env.AI.run(model, input);
  const t = await hotTok(env); if (!t) throw new Error('AI relay: chưa có khoá');
  const r = await fetch(AI_RELAY, { method: 'POST', headers: { 'content-type': 'application/json', 'x-k': t }, body: JSON.stringify({ model, input }) });
  const j = await r.json().catch(() => null);
  if (!r.ok || !j || !j.ok) throw new Error('AI relay ' + r.status + ': ' + String(j && j.message || '').slice(0, 200));
  return j.out;
}
async function aiRelayApi(env, req) {
  const J = (o, st) => new Response(JSON.stringify(o), { status: st || 200, headers: { 'content-type': 'application/json; charset=utf-8', 'cache-control': 'no-store' } });
  if (!env.AI || typeof env.AI.run !== 'function') return J({ ok: false, message: 'no AI' }, 503);
  const t = await hotTok(env); if (!t || req.headers.get('x-k') !== t) return J({ ok: false, message: 'forbidden' }, 403);
  let b; try { b = await req.json(); } catch (e) { return J({ ok: false }, 400); }
  const model = String(b && b.model || ''); if (!/^@cf\/[a-z0-9._\/-]+$/i.test(model)) return J({ ok: false, message: 'model' }, 400);
  try { return J({ ok: true, out: await env.AI.run(model, b.input || {}) }); } catch (e) { return J({ ok: false, message: String(e && e.message || e).slice(0, 300) }, 502); }
}
// 20/12: người chơi dùng app bản tiếng Anh → trợ lý trả lời bằng tiếng Anh, gọi tên mục theo đúng chữ trong app tiếng Anh
const AI_EN = '\n\nIMPORTANT: This player uses the ENGLISH version of the app. Always answer in clear, simple English, never in Vietnamese. Use the English names shown in the app: Kho = Vault, Tự động nuôi = Auto-Grow, Trùng sinh = Rebirth, Đột biến = Mutations, Gói thành viên = Membership packages, Nhiệm vụ = Quests, Bang hội = Clans, Cửa hàng = Shop, Trò chơi = Games, Bản đồ = Map, Cài đặt = Settings, Dịch chuyển = Teleport, Thẻ lớn 88% = Big card 88%, Gói Cao Cấp = Premium Package, Trạm = Station.';
/* 20/12: quốc gia của người truy cập. Trạm Cloudflare: req.cf.country. Trạm VPS (không có Cloudflare): hỏi ipwho.is theo IP thật
   (cửa trước ghi vào CF-Connecting-IP), nhớ 7 ngày trong KV. Không biết → ''. */
async function geoCountry(env, req, url) {
  if (/pages\.dev$/i.test(url.hostname)) { const c = String((req.cf && req.cf.country) || req.headers.get('cf-ipcountry') || '').toUpperCase(); return /^[A-Z]{2}$/.test(c) && c !== 'XX' && c !== 'T1' ? c : ''; }
  const ip = String(req.headers.get('cf-connecting-ip') || '').trim();
  if (!ip || /^(127\.|10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.|::1|fc|fd)/i.test(ip)) return '';
  const k = 'geo:' + ip;
  try { const v = await env.KV.get(k); if (v) return v === '-' ? '' : v; } catch (e) {}
  let c = '';
  try {
    const r = await fetch('https://ipwho.is/' + encodeURIComponent(ip) + '?fields=success,country_code', { signal: AbortSignal.timeout(4000) });
    const j = await r.json(); if (j && j.success !== false && /^[A-Z]{2}$/.test(String(j.country_code || ''))) c = String(j.country_code);
  } catch (e) {}
  try { await env.KV.put(k, c || '-', { expirationTtl: c ? 7 * 86400 : 3600 }); } catch (e) {}
  return c;
}
/* 20/12: trang web theo ngôn ngữ — ?lang=vi|en (nút VI · EN, nhớ bằng cookie 1 năm) > cookie > quốc gia (VN → tiếng Việt, nơi khác → tiếng Anh) */
async function langPage(env, req, url, vi, en) {
  const q = url.searchParams.get('lang'), hd = { 'content-type': 'text/html; charset=utf-8', 'cache-control': 'private, no-store', 'vary': 'cookie' };
  let l = '';
  if (q === 'vi' || q === 'en') { l = q; hd['set-cookie'] = 'vnlang=' + q + '; Path=/; Max-Age=31536000; SameSite=Lax; Secure'; }
  if (!l) { const m = String(req.headers.get('cookie') || '').match(/(?:^|;\s*)vnlang=(vi|en)\b/); if (m) l = m[1]; }
  if (!l) { let c = ''; try { c = await geoCountry(env, req, url); } catch (e) {} if (c) l = c === 'VN' ? 'vi' : 'en'; }
  if (!l) l = /\bvi\b/i.test(String(req.headers.get('accept-language') || '')) ? 'vi' : 'en';
  return new Response(l === 'en' ? en : vi, { headers: hd });
}
async function aiAsk(env, b, ip) {
  if (!aiOn(env)) return [{ ok: false, code: 'off', message: 'Trợ lý AI chưa được bật — chờ chủ server bật nhé.' }, 503];
  const sid = String(b.sid || ''), q = String(b.q || '').replace(/\s+/g, ' ').trim().slice(0, AI_MAXQ);
  if (!/^7656119\d{10}$/.test(sid)) return [{ ok: false, message: 'Đăng nhập Steam trên app trước nhé.' }, 400];
  if (SID_STRICT && !(await sidOwn(env, b, sid))) return SID_DENY;
  if (q.length < 2) return [{ ok: false, message: 'Bạn hỏi gì nào?' }, 400];
  const w = throttle('ai:' + sid, 4e3); if (w) return [{ ok: false, code: 'too_soon', message: 'Chờ ' + w + ' giây rồi hỏi tiếp nhé.' }, 429];
  const used = await usedToday(env, 'ai', sid), ipk = 'aiip:' + String(ip || 'x').slice(0, 64), ipUsed = await usedToday(env, ipk, '');
  if (used >= AI_USER_DAY || ipUsed >= AI_USER_DAY * 2) return [{ ok: false, code: 'day_limit', left: 0, message: 'Hôm nay bạn đã hỏi đủ ' + AI_USER_DAY + ' câu — mai hỏi tiếp nhé.' }, 429];
  const nk = 'aineu:' + dayKey(); let neu = 0; try { neu = Number(await env.KV.get(nk)) || 0; } catch (e) {}
  if (neu >= AI_SRV_NEURON) return [{ ok: false, code: 'srv_limit', message: 'Trợ lý đã hết lượt miễn phí hôm nay của cả server — 7 giờ sáng mai hỏi tiếp nhé.' }, 429];
  // 7/12: chỉ nạp thêm kiến thức đúng câu hỏi (thức ăn của loài được nhắc / loài đang chơi; danh sách đột biến khi hỏi đột biến) → đỡ tốn Neuron
  const ql = q.toLowerCase(), spCur = String(b.ctx && b.ctx.sp || '').toLowerCase().replace(/[^a-z]/g, '');
  let extraKb = '';
  const spHit = Object.keys(AI_SPF).filter((k) => k[0] !== '_' && (ql.includes(k) || Object.keys(AI_SPA).some((a) => AI_SPA[a] === k && ql.includes(a))));
  if (!spHit.length && spCur && AI_SPF[spCur] && /ăn|thức ăn|món|dinh dưỡng|đói|tinh bột|đạm|béo/.test(ql)) spHit.push(spCur);
  if (!spHit.length && /ăn cỏ|thức ăn|món ăn/.test(ql) && !spCur) spHit.push('_herb');
  spHit.slice(0, 2).forEach((k) => { extraKb += '\nTHỨC ĂN ' + (k === '_herb' ? 'chung cho loài ăn cỏ' : k) + ': ' + AI_SPF[k]; });
  if (/đột biến|mutation|đb\b/.test(ql)) extraKb += '\nDANH SÁCH ĐỘT BIẾN (tên · tác dụng · độ mạnh theo đời):\n' + AI_MUT;
  const ctxLine = b.ctx && typeof b.ctx === 'object' ? 'Thông tin người hỏi (chỉ để tham khảo): tên ' + nmStr(b.name).slice(0, 32) + '; khủng long đang chơi: ' + String(b.ctx.sp || 'chưa rõ').slice(0, 40) + (b.ctx.g != null ? ' ' + Math.round(Number(b.ctx.g) || 0) + '%' : '') + '; có gói Tự động nuôi: ' + (b.ctx.lic ? 'có' : 'không') + '.' : '';
  const msgs = [{ role: 'system', content: AI_KB + (extraKb ? '\n\nKIẾN THỨC THÊM CHO CÂU NÀY:' + extraKb : '') + (env.AI_RULES ? '\n\nLUẬT SERVER:\n' + String(env.AI_RULES).slice(0, 3000) : '') + (ctxLine ? '\n\n' + ctxLine : '') + (b.lang === 'en' ? AI_EN : '') }];
  (Array.isArray(b.h) ? b.h.slice(-4) : []).forEach((m) => { if (m && (m.r === 'u' || m.r === 'a')) msgs.push({ role: m.r === 'u' ? 'user' : 'assistant', content: String(m.t || '').slice(0, 500) }); });
  msgs.push({ role: 'user', content: q });
  let out = null, model = AI_MODEL, why = [], text = '';
  // chỉ lấy câu trả lời thật (không lấy phần "suy nghĩ" tiếng Anh của model); Gemma 4 thử tắt suy nghĩ trước, không được thì cho nhiều token hơn
  const pick = (o) => { if (!o) return ''; if (typeof o === 'string') return o; const c = o.choices && o.choices[0]; return String(o.response || (c && c.message && c.message.content) || (c && c.text) || '').replace(/<think>[\s\S]*?<\/think>/g, '').trim(); };
  const tries = [[AI_MODEL, { chat_template_kwargs: { enable_thinking: false }, max_tokens: 220 }], [AI_MODEL, { max_tokens: 1600 }], [AI_MODEL2, { max_tokens: 220 }]] /* 8/12: trả lời ngắn → 220 token (trước 450) */;
  for (const [m, extra] of tries) {
    try { out = await aiRun(env, m, Object.assign({ messages: msgs, temperature: 0.4 }, extra)); model = m; text = pick(out); if (text && !/^\s*\*\s+User question|Constraint Checklist/i.test(text)) break; why.push(m.split('/').pop() + ': trống/suy nghĩ ' + JSON.stringify(out).slice(0, 120)); text = ''; } catch (e) { why.push(m.split('/').pop() + ': ' + String(e && e.message || e).slice(0, 160)); }
  }
  if (!text) { try { await env.KV.put('ai_err', JSON.stringify({ t: Date.now(), why }), { expirationTtl: 86400 }); } catch (e) {} return [{ ok: false, message: 'Trợ lý đang bận, bạn thử lại sau ít phút nhé.', why: why.join(' | ').slice(0, 400) }, 502]; }
  const u = (out && out.usage) || {}, inT = Number(u.prompt_tokens) || Math.ceil(JSON.stringify(msgs).length / 3), outT = Number(u.completion_tokens) || Math.ceil(text.length / 3), C = AI_COST[model] || AI_COST[AI_MODEL];
  const cost = Math.ceil((inT * C[0] + outT * C[1]) / 1e6) + 1;
  try { await env.KV.put(nk, String(neu + cost), { expirationTtl: 2 * 86400 }); } catch (e) {}
  await useAdd(env, 'ai', sid); await useAdd(env, ipk, '');
  return [{ ok: true, a: text.slice(0, 2000), left: Math.max(0, AI_USER_DAY - used - 1) }, 200];
}
// 7/12: ĐỌC CÂU TRẢ LỜI bằng giọng của chủ server (EverAI TTS). Cần biến EVERAI_KEY (bí mật) + EVERAI_VOICE (mã giọng) trong Cloudflare.
// Chỉ đọc khi người chơi bấm 🔊; câu giống hệt dùng lại file đã lưu (không tốn credit lần 2). Mỗi người 3 lần nghe/ngày.
const TTS_USER_DAY = 20, TTS_MAXC = 600; // 8/12: câu trả lời ngắn lại → đọc tối đa 600 ký tự (trước 1500)
async function aiTts(env, b) {
  if (!env.EVERAI_KEY || !env.EVERAI_VOICE) return [{ ok: false, code: 'off', message: 'Giọng đọc chưa được bật.' }, 503];
  const sid = String(b.sid || ''), text = String(b.text || '').replace(/[*_#`>]/g, '').replace(/\s+/g, ' ').trim().slice(0, TTS_MAXC);
  if (!/^7656119\d{10}$/.test(sid)) return [{ ok: false, message: 'Đăng nhập Steam trước nhé.' }, 400];
  if (text.length < 2) return [{ ok: false, message: 'Không có gì để đọc.' }, 400];
  const hb = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(env.EVERAI_VOICE + '|' + text)), hk = 'tts:' + [...new Uint8Array(hb)].slice(0, 12).map((x) => x.toString(16).padStart(2, '0')).join('');
  try { const c = await env.KV.get(hk); if (c) return [{ ok: true, audio: c, cached: true }, 200]; } catch (e) {}
  if ((await usedToday(env, 'tts', sid)) >= TTS_USER_DAY) return [{ ok: false, code: 'day_limit', message: 'Hôm nay bạn đã nghe đủ ' + TTS_USER_DAY + ' lần.' }, 429];
  const w = throttle('tts:' + sid, 5e3); if (w) return [{ ok: false, code: 'too_soon', message: 'Chờ ' + w + ' giây nhé.' }, 429];
  const H = { Authorization: 'Bearer ' + env.EVERAI_KEY, 'Content-Type': 'application/json' };
  const r = await fetch('https://www.everai.vn/api/v1/tts', { method: 'POST', headers: H, body: JSON.stringify({ input_text: text, voice_code: env.EVERAI_VOICE, audio_type: 'mp3', bitrate: 64, response_type: 'indirect' }) });
  const j = await r.json().catch(() => ({}));
  const rid = j && j.result && j.result.request_id;
  if (!rid) return [{ ok: false, message: 'Không tạo được giọng đọc' + (j && j.error_message ? ': ' + String(j.error_message).slice(0, 80) : '') + '.' }, 502];
  let link = '';
  for (let i = 0; i < 12 && !link; i++) {
    await sleep(1500);
    const q = await fetch('https://www.everai.vn/api/v1/tts/' + encodeURIComponent(rid), { headers: H }).then((x) => x.json()).catch(() => null);
    const res = q && q.result; if (!res) continue;
    if (res.audio_link && !res.audio_expired) link = res.audio_link;
    else if (/fail|error/i.test(String(res.status || ''))) break;
  }
  if (!link) return [{ ok: false, message: 'Giọng đọc đang bận, thử lại sau nhé.' }, 504];
  const ab = await fetch(link).then((x) => x.arrayBuffer()).catch(() => null);
  if (!ab || ab.byteLength < 500 || ab.byteLength > 3e6) return [{ ok: false, message: 'Không tải được file giọng.' }, 502];
  let bin = ''; const u8 = new Uint8Array(ab); for (let i = 0; i < u8.length; i += 0x8000) bin += String.fromCharCode.apply(null, u8.subarray(i, i + 0x8000));
  const audio = 'data:audio/mpeg;base64,' + btoa(bin);
  try { await env.KV.put(hk, audio, { expirationTtl: 30 * 86400 }); } catch (e) {}
  await useAdd(env, 'tts', sid);
  return [{ ok: true, audio }, 200];
}
async function aiInfo(env, b) {
  const sid = String(b.sid || ''), on = aiOn(env);
  const used = /^7656119\d{10}$/.test(sid) ? await usedToday(env, 'ai', sid) : 0;
  let neu = 0; try { neu = Number(await env.KV.get('aineu:' + dayKey())) || 0; } catch (e) {}
  return [{ ok: true, on, tts: !!(env.EVERAI_KEY && env.EVERAI_VOICE), left: Math.max(0, AI_USER_DAY - used), max: AI_USER_DAY, srv_out: neu >= AI_SRV_NEURON, day: dayKey() }, 200];
}

// ===== 6/12: CỬA HÀNG TRÊN DISCORD — kênh #cửa-hàng có nút MUA; bấm → tin nhắn chỉ người bấm thấy kèm QR; tiền về → tự kích hoạt + báo =====
// Cần: DISCORD_PUBLIC_KEY (Developer Portal → General Information → Public Key) và Interactions Endpoint URL = https://vnut-tram.pages.dev/v1/discord/interactions
const DS_SITE = 'https://vietnamultra.com';
const DS_AUTO = [{ i: 0, k: 'a1', label: '1 ngày' }, { i: 1, k: 'a7', label: '7 ngày' }, { i: 2, k: 'a30', label: '30 ngày' }];
const dsHex = (h) => new Uint8Array(String(h || '').match(/.{1,2}/g).map((x) => parseInt(x, 16)));
async function dsVerify(env, req, body) {
  const sig = req.headers.get('X-Signature-Ed25519') || '', ts = req.headers.get('X-Signature-Timestamp') || '';
  if (!env.DISCORD_PUBLIC_KEY || !/^[0-9a-f]{128}$/i.test(sig) || !ts) return false;
  const data = new TextEncoder().encode(ts + body);
  for (const alg of [{ name: 'Ed25519' }, { name: 'NODE-ED25519', namedCurve: 'NODE-ED25519' }]) {
    try { const key = await crypto.subtle.importKey('raw', dsHex(env.DISCORD_PUBLIC_KEY), alg, false, ['verify']); return await crypto.subtle.verify(alg.name === 'Ed25519' ? 'Ed25519' : alg, key, dsHex(sig), data); } catch (e) {}
  }
  return false;
}
const dsJson = (o) => new Response(JSON.stringify(o), { headers: { 'content-type': 'application/json' } });
async function dsEdit(appId, token, data) {
  try { await fetch('https://discord.com/api/v10/webhooks/' + appId + '/' + token + '/messages/@original', { method: 'PATCH', headers: { 'content-type': 'application/json' }, body: JSON.stringify(Object.assign({ allowed_mentions: { parse: [] } }, data)) }); } catch (e) {}
}
const DS_GSLOT = { g2: 'Gara 5 slot', g7: 'Gara 10 slot', g17: 'Gara 20 slot' };
const dsVnd = (n) => (Number(n) || 0).toLocaleString('vi-VN') + 'đ';
function dsFindSid(o, d) { if (!o || d > 5) return ''; if (typeof o === 'string') return /^7656119\d{10}$/.test(o) ? o : ''; if (typeof o !== 'object') return ''; for (const k of ['steam_id', 'steamId', 'steam', 'sid']) if (o[k] && /^7656119\d{10}$/.test(String(o[k]))) return String(o[k]); for (const k in o) { const v = dsFindSid(o[k], d + 1); if (v) return v; } return ''; }
async function dsSid(env, uid) {
  { const ln = await dcSidOf(env, uid); if (ln) return ln; } // 12/12: liên kết Discord qua Trạm
  const ck = 'dsid:' + uid; try { const c = await env.KV.get(ck); if (c) return c; } catch (e) {}
  let r = null; try { r = await api(env, 'GET', '/players/by-discord/' + uid); } catch (e) { return ''; }
  const sid = r && r.status < 300 ? dsFindSid(r.data, 0) : '';
  if (sid) try { await env.KV.put(ck, sid, { expirationTtl: 3600 }); } catch (e) {}
  return sid;
}
function dsPayMsg(r, title, code, extra) {
  return { flags: 64, embeds: [{ color: 0xf5b82e, title: '🧾 ' + title, description: 'Mở app ngân hàng → **quét mã QR** (số tiền và nội dung đã điền sẵn).\nChuyển tay thì ghi **đúng nội dung** bên dưới.' + (extra ? '\n' + extra : ''),
    fields: [{ name: 'Số tiền', value: '**' + dsVnd(r.vnd) + '**', inline: true }, { name: 'Ngân hàng', value: String(r.bank || '—'), inline: true }, { name: 'Số tài khoản', value: '`' + String(r.acc || '—') + '`', inline: true }, { name: 'Chủ tài khoản', value: String(r.holder || '—'), inline: true }, { name: 'Nội dung CK', value: '`' + String(r.des || code) + '`', inline: true }, { name: 'Mã đơn', value: '`' + code + '`', inline: true }],
    image: { url: r.qr }, footer: { text: r.alt ? 'Tài khoản dự phòng: gói kích hoạt khi chủ server xác nhận đã nhận tiền — tin nhắn này sẽ tự báo. Chỉ bạn thấy tin nhắn này.' : 'Tiền về là tự kích hoạt — tin nhắn này sẽ tự báo. Chỉ bạn thấy tin nhắn này.' } }],
    components: [{ type: 1, components: [{ type: 2, style: 2, label: 'Kiểm tra thanh toán', custom_id: 'c:' + code, emoji: { name: '🔄' } }] }] };
}
async function dsBuy(env, it, k) {
  const appId = it.application_id, tok = it.token, u = (it.member && it.member.user) || it.user || {}, uid = String(u.id || ''), name = String((it.member && it.member.nick) || u.global_name || u.username || '').slice(0, 32);
  const fail = (msg, link) => dsEdit(appId, tok, { content: '⚠️ ' + msg, components: link ? [{ type: 1, components: [{ type: 2, style: 5, label: 'Liên kết Discord', url: DC_SHOP }] }] : [] });
  const sid = await dsSid(env, uid);
  if (!sid) return fail('Bạn chưa liên kết **Discord** với tài khoản game nên mình chưa biết giao gói cho ai. Bấm nút dưới (đăng nhập Steam rồi bấm **Ủy quyền**) — hoặc trong app vào **GÓI THÀNH VIÊN** bấm **LIÊN KẾT DISCORD** — xong bấm **MUA** lại.', true);
  let res, title;
  const au = DS_AUTO.find((x) => x.k === k);
  if (au) { [res] = await payNew(env, { sid, pkg: au.i, name }); title = 'Tự Động Nuôi · ' + (res && res.days === 1 ? '24 giờ' : (res && res.days) + ' ngày'); }
  else if (/^u\d+$/.test(k)) { [res] = await memNew(env, { sid, pkg: k, name }); title = 'Nạp ' + (res && res.pts) + ' ULTRA'; }
  else { [res] = await memNew(env, { sid, discord: uid, pkg: k, name }); title = res && res.pname || 'Gói thành viên'; }
  if (!res || !res.ok) return fail((res && res.message) || 'Chưa tạo được đơn — thử lại sau.');
  const code = res.order;
  try { const o = await env.KV.get('ord:' + code, 'json'); if (o) { o.dapp = appId; o.dtok = tok; o.dts = Date.now(); o.via = 'discord'; await env.KV.put('ord:' + code, JSON.stringify(o), { expirationTtl: 7 * 86400 }); } } catch (e) {}
  const extra = au ? 'Tài khoản game: `' + sid + '` — mở app **Overlay Vietnam Ultra** bằng tài khoản Steam này là tự nhận quyền (vài phút).' : /^u\d+$/.test(k) ? 'ULTRA cộng vào ví của Steam `' + sid + '`.' : 'Quyền lợi gắn vào Discord của bạn + Steam `' + sid + '`.';
  await dsEdit(appId, tok, dsPayMsg(res, title, code, extra));
}
function dsDoneText(o, code) {
  if (o.st === 'short') return '⚠️ Đơn `' + code + '`: mới nhận **' + dsVnd(o.paid) + '** / ' + dsVnd(o.vnd) + ' — chuyển thêm phần còn thiếu với cùng nội dung, hoặc báo admin ở Room Hỗ Trợ.';
  if (o.st !== 'paid') return '⏳ Đơn `' + code + '` chưa nhận được tiền. Chuyển khoản xong chờ vài giây rồi bấm kiểm tra lại.';
  if (o.kind === 'ultra') return o.given ? '✅ Đã nhận ' + dsVnd(o.vnd) + ' — **+' + o.pts + ' ULTRA** đã vào ví. Cảm ơn bạn đã ủng hộ server!' : '✅ Đã nhận ' + dsVnd(o.vnd) + ' — **+' + o.pts + ' ULTRA** sẽ vào ví trong ít phút.';
  if (o.kind === 'mem') return o.err ? '✅ Đã nhận tiền — đang gắn quyền lợi, nếu sau 10 phút chưa có hãy báo admin ở Room Hỗ Trợ (mã đơn `' + code + '`).' : '✅ Đã nhận tiền — **' + (o.pname || 'gói') + '** đã kích hoạt. Cảm ơn bạn đã ủng hộ server!';
  if (/^(gskin|gauto)/.test(String(o.kind || ''))) return '✅ Đã nhận tiền — ' + (o.pname || 'Skin bang') + ' đã kích hoạt. Mở app → BANG HỘI → SKIN BANG.';
  return '✅ Đã nhận tiền — **Tự Động Nuôi** đã kích hoạt cho Steam `' + o.sid + '`. Mở app Overlay Vietnam Ultra là dùng được (app tự nhận trong vài phút).';
}
async function dsNotify(env, o, code) {
  try { if (!o || !o.dtok || !o.dapp || Date.now() - (o.dts || 0) > 14 * 60e3) return; await dsEdit(o.dapp, o.dtok, { content: dsDoneText(o, code), embeds: [], components: [] }); } catch (e) {}
}
async function dsInteract(env, req, ctx) {
  const body = await req.text();
  if (!(await dsVerify(env, req, body))) return new Response('bad signature', { status: 401 });
  let it; try { it = JSON.parse(body); } catch (e) { return new Response('bad json', { status: 400 }); }
  if (it.type === 1) return dsJson({ type: 1 });
  if (it.type === 3) {
    const id = String((it.data && it.data.custom_id) || '');
    if (id.startsWith('kt:')) { // 14/12: chủ server duyệt máy xin vào app quản lý
      const [, op, code] = id.split(':'), who = String((it.member && it.member.user && it.member.user.id) || (it.user && it.user.id) || ''), own = await ktOwnerDc(env);
      if (!own || who !== own) return dsJson({ type: 4, data: { flags: 64, content: 'Chỉ chủ server được duyệt.' } });
      if (!/^\d{8}$/.test(code || '')) return dsJson({ type: 7, data: { content: 'Mã không hợp lệ.', components: [] } });
      if (op === 'no') { try { await env.KV.delete('ktp:' + code); } catch (e) {} return dsJson({ type: 7, data: { content: '⛔ Đã từ chối máy có mã ' + code + '.', components: [] } }); }
      const p = await env.KV.get('ktp:' + code, 'json');
      const [r] = await ktPairCmd(env, { op: 'add', code, name: (p && p.ua) || 'Máy quản lý' });
      return dsJson({ type: 7, data: { content: r && r.ok ? '✅ ' + (r.message || 'Đã cho vào.') + ' Máy đó tự vào app trong vài giây.' : '⚠️ ' + ((r && r.message) || 'Không duyệt được.'), components: [] } });
    }
    if (id.startsWith('tk:') || id === 'tkclose') { // 20/12: TICKET — mở luồng riêng / đóng ticket
      const job = (id === 'tkclose' ? tkClose(env, it) : tkOpen(env, it, id.slice(3))).catch((e) => dsEdit(it.application_id, it.token, { content: '⚠️ Lỗi: ' + String(e && e.message || e).slice(0, 120) }));
      if (ctx && ctx.waitUntil) ctx.waitUntil(job);
      return dsJson({ type: 5, data: { flags: 64 } });
    }
    if (id.startsWith('b:')) { const k = id.slice(2); const job = dsBuy(env, it, k).catch((e) => dsEdit(it.application_id, it.token, { content: '⚠️ Lỗi: ' + String(e && e.message || e).slice(0, 120) })); if (ctx && ctx.waitUntil) ctx.waitUntil(job); return dsJson({ type: 5, data: { flags: 64 } }); }
    if (id.startsWith('c:')) {
      const code = id.slice(2); const o = /^VNUT\d{8}$/.test(code) ? await env.KV.get('ord:' + code, 'json') : null;
      if (!o) return dsJson({ type: 4, data: { flags: 64, content: 'Không còn đơn này.' } });
      if (o.kind === 'ultra' && o.st === 'paid' && !o.given) { try { await ultraGive(env, o, code); await env.KV.put('ord:' + code, JSON.stringify(o), { expirationTtl: 30 * 86400 }); } catch (e) {} }
      return dsJson({ type: 4, data: { flags: 64, content: dsDoneText(o, code) } });
    }
  }
  return dsJson({ type: 4, data: { flags: 64, content: 'Lệnh này chưa hỗ trợ.' } });
}
// 20/12 (chủ server): TICKET trên Discord bằng bot VNUT Tram — bấm nút ở #tạo-ticket → mở LUỒNG RIÊNG (chỉ người mở + ban quản lý thấy),
// nhắc tên vai trò admin + support (riêng "Báo cáo quản trị viên" chỉ nhắc admin). Đóng ticket: người mở hoặc admin/support bấm "Đóng ticket".
const TK_TOPICS = [
  // 22/12 (chủ server): ticket chỉ dùng tiếng Anh (người Việt không dùng ticket)
  ['hoi', 'Question', '❓', 'Ask the staff team anything.'],
  ['luat', 'Rule violation', '⚖️', 'Report a player breaking the rules.'],
  ['loi', 'Bug', '🐞', 'Something is not working.'],
  ['hack', 'Report a cheater', '🚨', 'Cheating or exploiting.'],
  ['khang', 'Ban appeal', '📝', 'Appeal your ban.'],
  ['qtv', 'Report a staff member', '🛡️', 'Only the admins can see this.'],
];
let TK_ROLES = { at: 0, admin: [], support: [] };
async function tkRoles(env) {
  if (Date.now() - TK_ROLES.at < 600e3 && (TK_ROLES.admin.length || TK_ROLES.support.length)) return TK_ROLES;
  const r = await dc(env, 'GET', '/guilds/' + MEM_GUILD + '/roles'); if (!r.ok || !Array.isArray(r.j)) return TK_ROLES;
  const norm = (x) => String(x || '').toLowerCase().normalize('NFD').replace(/[^a-z0-9]/g, '');
  const pick = (w) => { const ex = r.j.filter((x) => norm(x.name) === w); return (ex.length ? ex : r.j.filter((x) => norm(x.name).includes(w))).map((x) => String(x.id)); };
  TK_ROLES = { at: Date.now(), admin: pick('admin'), support: pick('support') };
  return TK_ROLES;
}
async function tkOpen(env, it, k) {
  const T = TK_TOPICS.find((x) => x[0] === k); if (!T) return dsEdit(it.application_id, it.token, { content: 'This topic is no longer available.' });
  const u = (it.member && it.member.user) || it.user || {}, uid = String(u.id || ''), ch = String(it.channel_id || it.channel && it.channel.id || '');
  if (!/^\d{15,21}$/.test(uid) || !/^\d{15,21}$/.test(ch)) return dsEdit(it.application_id, it.token, { content: 'Could not open a ticket. Please try again.' });
  const okey = 'tk:open:' + uid + ':' + k, old = await env.KV.get(okey);
  if (old) { const t = await dc(env, 'GET', '/channels/' + old); if (t.ok && t.j && !(t.j.thread_metadata && t.j.thread_metadata.archived)) return dsEdit(it.application_id, it.token, { content: 'You already have an open "' + T[1] + '" ticket: <#' + old + '>' }); }
  const nick = String((it.member && it.member.nick) || u.global_name || u.username || 'player').replace(/[^\p{L}\p{N} _.-]/gu, '').trim().slice(0, 40) || 'player';
  const th = await dcPost(env, '/channels/' + ch + '/threads', { name: T[2] + ' ' + T[1] + ' · ' + nick, type: 12, invitable: false, auto_archive_duration: 10080 });
  if (!th.ok || !th.j || !th.j.id) { console.log('ticket thread', th.st, JSON.stringify(th.j || '').slice(0, 200)); return dsEdit(it.application_id, it.token, { content: '⚠️ The bot could not open your ticket. Please message an admin.' }); }
  const tid = th.j.id;
  await dc(env, 'PUT', '/channels/' + tid + '/thread-members/' + uid);
  const R = await tkRoles(env), roles = k === 'qtv' ? R.admin : R.admin.concat(R.support);
  await dcPost(env, '/channels/' + tid + '/messages', {
    content: '<@' + uid + '> ' + roles.map((x) => '<@&' + x + '>').join(' '),
    allowed_mentions: { users: [uid], roles },
    embeds: [{ color: 0x5865f2, title: T[2] + ' Ticket: ' + T[1], description: 'Hi <@' + uid + '>, the staff team will reply soon.\nPlease describe your issue here: your Steam ID or in-game name, when it happened, and screenshots or a video if you have them.\n\nWhen you are done, press **Close ticket**.', footer: { text: 'Viet Nam Ultra · only you and the staff can see this thread' } }],
    components: [{ type: 1, components: [{ type: 2, style: 4, label: 'Close ticket', emoji: { name: '🔒' }, custom_id: 'tkclose' }] }],
  });
  await env.KV.put(okey, tid, { expirationTtl: 30 * 86400 });
  await env.KV.put('tk:by:' + tid, JSON.stringify({ uid, k }), { expirationTtl: 30 * 86400 });
  return dsEdit(it.application_id, it.token, { content: '✅ Your "' + T[1] + '" ticket is open: <#' + tid + '>' });
}
async function tkClose(env, it) {
  const u = (it.member && it.member.user) || it.user || {}, uid = String(u.id || ''), tid = String(it.channel_id || '');
  const by = await env.KV.get('tk:by:' + tid, 'json'), R = await tkRoles(env), my = (it.member && it.member.roles) || [];
  const staff = my.some((x) => R.admin.includes(String(x)) || R.support.includes(String(x))) || (BigInt((it.member && it.member.permissions) || '0') & 0x8n) === 0x8n;
  if (!(staff || (by && by.uid === uid))) return dsEdit(it.application_id, it.token, { content: 'Only the ticket owner or staff can close this ticket.' });
  await dcPost(env, '/channels/' + tid + '/messages', { content: '🔒 Ticket closed by <@' + uid + '>.', allowed_mentions: { parse: [] } });
  await dcPost(env, '/channels/' + tid, { archived: true, locked: true }, 'PATCH');
  if (by) { try { await env.KV.delete('tk:open:' + by.uid + ':' + by.k); } catch (e) {} }
  return dsEdit(it.application_id, it.token, { content: 'Ticket closed.' });
}
// 20/12 (chủ server chọn kiểu 1): bài giới thiệu trong #link-web-server — ảnh bìa + 3 nút (Website · Tải launcher · Mời bạn vào Discord), đăng 1 lần
const LW_V = 'en1'; let lwAt = 0; // 22/12 (chủ server): bài link web chuyển sang tiếng Anh
// 22/12 (chủ server duyệt): lời chào kênh english-chat — đăng 1 lần, không tag ai
let ecAt = 0;
async function ecPost(env) {
  if (Date.now() - ecAt < 300e3) return; ecAt = Date.now();
  if (await env.KV.get('ec:post')) return;
  const r = await dc(env, 'GET', '/guilds/' + MEM_GUILD + '/channels'); if (!r.ok || !Array.isArray(r.j)) return;
  const c = r.j.find((x) => x.type === 0 && /english-chat/i.test(String(x.name || ''))); if (!c) return;
  const p = await dcPost(env, '/channels/' + c.id + '/messages', { content: "👋 **Welcome to Viet Nam Ultra!**\n\nThis is the English chat for all international players. Ask questions, find a group, share your clips or just say hi.\n\n• Server news in English: check the **announcements** channel\n• Need staff? Open a ticket in the ticket channel\n• Download our launcher and overlay: https://app.vietnamultra.com\n\nHave fun and good hunting! 🦖", allowed_mentions: { parse: [] }, flags: 4 });
  if (p.ok && p.j && p.j.id) await env.KV.put('ec:post', JSON.stringify({ ch: c.id, id: p.j.id }));
  else console.log('english chat', p.st, JSON.stringify(p.j || '').slice(0, 200));
}
async function lwPost(env) {
  if (Date.now() - lwAt < 300e3) return; lwAt = Date.now(); // 5 phút xét 1 lần
  const old = await env.KV.get('lw:post', 'json'); if (old && old.v === LW_V) return;
  const btn = (label, emoji, url) => ({ type: 2, style: 5, label, url, emoji: { name: emoji } });
  const body = {
    embeds: [{ color: 0xf1c40f, image: { url: 'https://vnut-tram.pages.dev/ds/link-web.jpg?v=1' }, title: '🌐 VIET NAM ULTRA · THE ISLE EVRIMA', url: 'https://vietnamultra.com/',
      description: 'The official server website: dino storage, live map, proximity voice chat and your player dashboard.' }],
    components: [{ type: 1, components: [
      btn('Website', '🌐', 'https://vietnamultra.com/'),
      btn('Download launcher', '⬇️', 'https://raw.githubusercontent.com/cokhigialai-pixel/vnut-auto-nuoi/main/release/VietNamUltra-Setup.exe'),
      btn('Join our Discord', '💬', 'https://discord.gg/auMvsVyMjf'),
    ] }],
  };
  if (old && old.ch && old.id) { // đã có bài → sửa tại chỗ
    const e = await dcPost(env, '/channels/' + old.ch + '/messages/' + old.id, body, 'PATCH');
    if (e.ok) { await env.KV.put('lw:post', JSON.stringify({ ch: old.ch, id: old.id, v: LW_V })); return; }
    if (e.st !== 404) { console.log('link web sua', e.st, JSON.stringify(e.j || '').slice(0, 200)); return; }
  }
  const r = await dc(env, 'GET', '/guilds/' + MEM_GUILD + '/channels'); if (!r.ok || !Array.isArray(r.j)) return;
  const c = r.j.filter((x) => x.type === 0 && /link[-\s]?web/i.test(String(x.name || ''))).sort((a, b) => a.position - b.position)[0]; if (!c) return;
  const p = await dcPost(env, '/channels/' + c.id + '/messages', body);
  if (p.ok && p.j && p.j.id) await env.KV.put('lw:post', JSON.stringify({ ch: c.id, id: p.j.id, v: LW_V }));
  else console.log('link web', p.st, JSON.stringify(p.j || '').slice(0, 200));
}
// đăng bảng "Mở ticket" vào kênh tạo-ticket 1 lần (chạy nền trên Trạm VPS)
const TK_PANEL_V = 'en1'; // đổi nội dung bảng → đổi số này, bot tự sửa bài cũ (không đăng bài mới)
let tkPanelAt = 0;
async function tkPanel(env) {
  if (Date.now() - tkPanelAt < 300e3) return; tkPanelAt = Date.now(); // 5 phút xét 1 lần
  const old = await env.KV.get('tk:panel', 'json');
  if (old && old.v === TK_PANEL_V) return;
  const btns = TK_TOPICS.map((t, i) => ({ type: 2, style: i ? 2 : 1, label: t[1], emoji: { name: t[2] }, custom_id: 'tk:' + t[0] }));
  const body = {
    embeds: [{ color: 0x5865f2, title: '🎫 Open a ticket', description: 'Choose a topic below.\n\n' + TK_TOPICS.map((t) => t[2] + ' **' + t[1] + '** — ' + t[3]).join('\n') + '\n\nThe bot will open a private thread that only you and the staff can see.', footer: { text: 'Viet Nam Ultra' } }],
    components: [{ type: 1, components: btns.slice(0, 3) }, { type: 1, components: btns.slice(3) }],
  };
  if (old && old.ch && old.id) { // đã có bảng → sửa tại chỗ
    const e = await dcPost(env, '/channels/' + old.ch + '/messages/' + old.id, body, 'PATCH');
    if (e.ok) { await env.KV.put('tk:panel', JSON.stringify({ ch: old.ch, id: old.id, v: TK_PANEL_V })); return; }
    if (e.st !== 404) { console.log('ticket panel sua', e.st, JSON.stringify(e.j || '').slice(0, 200)); return; }
  }
  const r = await dc(env, 'GET', '/guilds/' + MEM_GUILD + '/channels'); if (!r.ok || !Array.isArray(r.j)) return;
  const c = r.j.filter((x) => x.type === 0 && /ticket/i.test(String(x.name || ''))).sort((a, b) => a.position - b.position)[0]; if (!c) return;
  const p = await dcPost(env, '/channels/' + c.id + '/messages', body);
  if (p.ok && p.j && p.j.id) await env.KV.put('tk:panel', JSON.stringify({ ch: c.id, id: p.j.id, v: TK_PANEL_V }));
  else console.log('ticket panel', p.st, JSON.stringify(p.j || '').slice(0, 200));
}
// chủ server (app, ký khoá chủ): đăng / cập nhật bài cửa hàng vào kênh { ch }
async function dsPost(env, a) {
  if (!env.DISCORD_BOT_TOKEN) return [{ ok: false, message: 'Trạm chưa có DISCORD_BOT_TOKEN.' }, 503];
  const ch = String(a.ch || ''); if (!/^\d{15,21}$/.test(ch)) return [{ ok: false, message: 'ID kênh không hợp lệ.' }, 400];
  const M = memCfg(env), C = payCfg(env); await memRoles(env, M);
  const pk = {}; M.pkgs.forEach((p) => { pk[p.k] = p; });
  // 6/12 (2): thiết kế chốt đơn — mỗi gói 1 ảnh lớn, lợi ích ngắn, giá + mức tiết kiệm TÍNH TỪ GIÁ THẬT, nút MUA nổi bật. Không bịa "phổ biến nhất"/giảm giá ảo.
  const IMG = (n) => 'https://vnut-tram.pages.dev/ds/' + n + '.jpg?v=3';
  const perks = (p) => (p && p.perks || []).map((x) => '✅ ' + String(Array.isArray(x) ? x[0] : x).replace(/chỗ/g, 'slot')).join('\n');
  const btn = (k, label, style, emoji, on) => ({ type: 2, style: style || 2, label, custom_id: 'b:' + k, emoji: emoji ? { name: emoji } : undefined, disabled: on === false });
  const link = (label, url, emoji) => ({ type: 2, style: 5, label, url, emoji: emoji ? { name: emoji } : undefined });
  const day = (v, d) => dsVnd(Math.round(v / d / 100) * 100) + '/ngày';
  const TRUST = '🔒 Thanh toán bằng QR ngân hàng · tiền về là tự kích hoạt · mua thêm thì cộng dồn hạn';
  const msgs = [];
  msgs.push({ embeds: [{ color: 0xf5b82e, image: { url: IMG('c-hero') }, title: '🛒 CỬA HÀNG VIET NAM ULTRA',
    description: '✅ Không cần nhắn admin, không cần gửi ảnh chuyển khoản\n✅ Mã QR hiện riêng cho bạn, người khác không thấy\n✅ Tiền về là tự kích hoạt, bot báo ngay\n\n-# Lần đầu mua: liên kết Steam + Discord trên vietnamultra.com (1 lần là xong).' }],
    components: [{ type: 1, components: [link('Liên kết Discord', DC_SHOP, '🔗')] }] });
  if (C.ready) {
    const P = C.pkgs.slice(0, 3), d1 = P.find((p) => p.days === 1), last = P[P.length - 1];
    const save = d1 && last.days > 1 ? Math.round((1 - last.vnd / (d1.vnd * last.days)) * 100) : 0;
    msgs.push({ embeds: [{ color: 0x3ee86a, image: { url: IMG('c-auto') }, title: '🦖 TỰ ĐỘNG NUÔI KHỦNG LONG',
      description: 'Bạn ngủ, đi học, đi làm — **khủng long vẫn ăn, uống, hồi máu và lớn lên.**\n✅ Tự ăn uống, đủ dinh dưỡng\n✅ Tự hồi máu, chữa gãy xương\n✅ Tự cất kho, cộng đột biến\n✅ Chết thì tự spawn lại\n\n🎁 **Chưa chắc? Dùng thử 1 giờ miễn phí trong app.**',
      fields: P.map((p, i) => ({ name: p === last && P.length > 1 ? '💚 ' + p.days + ' NGÀY · RẺ NHẤT' : (p.days === 1 ? '24 GIỜ' : p.days + ' NGÀY'), value: '## ' + dsVnd(p.vnd) + '\n' + (p.days > 1 ? 'chỉ ' + day(p.vnd, p.days) : 'mua theo ngày') + (p === last && save > 0 ? '\n**rẻ hơn ' + save + '%** so với mua lẻ từng ngày' : ''), inline: true })),
      footer: { text: TRUST } }],
      components: [{ type: 1, components: P.slice().reverse().map((p) => btn(DS_AUTO[P.indexOf(p)].k, 'MUA ' + (p.days === 1 ? '24 GIỜ' : p.days + ' NGÀY') + ' · ' + dsVnd(p.vnd), p === last ? 3 : 2, p === last ? '🛒' : null)) }] });
  }
  if (pk.vip) {
    const lone = pk.bp && pk.bp.days === pk.vip.days ? pk.bp.vnd : 0; // 13/12: gói Cao Cấp bỏ skin nâng cao
    msgs.push({ embeds: [{ color: 0xb45cff, image: { url: IMG('c-vip') }, title: '👑 GÓI CAO CẤP + BATTLE PASS — ĐẦY ĐỦ NHẤT',
      description: perks(pk.vip) + '\n\n# ' + dsVnd(pk.vip.vnd) + '\n**' + pk.vip.days + ' ngày** · chỉ ' + day(pk.vip.vnd, pk.vip.days) + (lone ? '\n\n💡 Mua lẻ Battle Pass đã **' + dsVnd(lone) + '**. Thêm ' + dsVnd(pk.vip.vnd - lone) + ' là có thêm **gara 12 ô**, **+20% ULTRA thưởng**, **đổi đột biến miễn phí**, **cảnh báo nguy hiểm**, **khôi phục khi chết** và **tự khoá 88%**.' : ''),
      footer: { text: TRUST } }],
      components: [{ type: 1, components: [btn('vip', 'MUA GÓI CAO CẤP · ' + dsVnd(pk.vip.vnd), 1, '👑', !!pk.vip.role)] }] });
  }
  const S = ['skin', 'bp'].filter((k) => pk[k]);
  if (S.length) msgs.push({ embeds: [{ color: 0xe8453c, image: { url: IMG('c-skin') }, title: '🎨 SKIN NÂNG CAO  ·  🏆 BATTLE PASS PREMIUM', description: 'Mua riêng từng gói, mỗi gói ' + pk[S[0]].days + ' ngày.',
      fields: S.map((k) => ({ name: (k === 'bp' ? '🏆 BATTLE PASS PREMIUM' : '🎨 SKIN NÂNG CAO'), value: perks(pk[k]) + '\n## ' + dsVnd(pk[k].vnd) + '\nchỉ ' + day(pk[k].vnd, pk[k].days), inline: true })), footer: { text: TRUST } }],
    components: [{ type: 1, components: S.map((k) => btn(k, 'MUA ' + (k === 'bp' ? 'BATTLE PASS' : 'SKIN') + ' · ' + dsVnd(pk[k].vnd), 2, k === 'bp' ? '🏆' : '🎨', !!pk[k].role)) }] });
  const G = ['g2', 'g7', 'g17'].filter((k) => pk[k]);
  if (G.length) msgs.push({ embeds: [{ color: 0xf5b82e, image: { url: IMG('c-gara') }, title: '🏠 MỞ RỘNG GARA', description: 'Gara mặc định chỉ **3 slot**. Thêm slot để giữ nhiều khủng long, nuôi nhiều loài cùng lúc.',
      fields: G.map((g) => ({ name: DS_GSLOT[g].toUpperCase(), value: '## ' + dsVnd(pk[g].vnd) + '\n+' + g.slice(1) + ' slot · ' + pk[g].days + ' ngày' + (pk[g].role ? '' : '\n🔒 *sắp mở bán*'), inline: true })), footer: { text: TRUST } }],
    components: [{ type: 1, components: G.map((g) => btn(g, 'MUA ' + DS_GSLOT[g].toUpperCase() + ' · ' + dsVnd(pk[g].vnd), 2, '🏠', !!pk[g].role)) }] });
  if (M.C.ready && env.SQM_KEY) {
    const top = ULTRA_DEF[ULTRA_DEF.length - 1];
    msgs.push({ embeds: [{ color: 0xf5b82e, image: { url: IMG('c-ultra') }, title: '🪙 NẠP ULTRA — NẠP NHIỀU, THƯỞNG NHIỀU', description: 'ULTRA tự vào ví khi tiền về. Gói càng lớn, thưởng thêm càng nhiều.',
      fields: ULTRA_DEF.map((p) => ({ name: (p === top ? '💎 ' : '') + dsVnd(p.vnd), value: '## ' + p.pts + ' ULTRA' + (p.bonus ? '\n🎁 **+' + p.bonus + '% thưởng**' : '\n​'), inline: true })).concat(ULTRA_DEF.length % 3 ? [{ name: '​', value: '​', inline: true }] : []), footer: { text: TRUST } }],
      components: [{ type: 1, components: ULTRA_DEF.slice(0, 5).map((p) => btn(p.k, p.pts + ' ULTRA · ' + dsVnd(p.vnd), p === top ? 3 : 2, p === top ? '💎' : '🪙')) }] });
  }
  // ảnh lớn của Discord luôn nằm dưới đáy embed → tách ra 1 embed riêng đặt TRÊN cùng cho bắt mắt
  for (const m of msgs) { const e = m.embeds[0]; if (e && e.image) { m.embeds.unshift({ color: e.color, image: e.image }); delete e.image; } }
  if (!msgs.length) return [{ ok: false, message: 'Chưa có gói nào đang bán.' }, 400];
  let prev = (await env.KV.get('dshop:' + ch, 'json')) || [], ids = [];
  // 7/12: Discord giới hạn số lần SỬA tin nhắn cũ hơn 1 giờ (lỗi 429 "Maximum number of edits to messages older than 1 hour")
  // → thử sửa 1 tin đầu; bị chặn thì XOÁ hết bài cũ rồi ĐĂNG LẠI bài mới (xoá + đăng không bị giới hạn này).
  let first = null;
  if (prev[0]) {
    const t = first = await fetch('https://discord.com/api/v10/channels/' + ch + '/messages/' + prev[0], { method: 'PATCH', headers: { Authorization: 'Bot ' + env.DISCORD_BOT_TOKEN, 'content-type': 'application/json' }, body: JSON.stringify(Object.assign({ allowed_mentions: { parse: [] }, components: [] }, msgs[0])) });
    if (t.status === 429) {
      for (const old of prev) { try { await fetch('https://discord.com/api/v10/channels/' + ch + '/messages/' + old, { method: 'DELETE', headers: { Authorization: 'Bot ' + env.DISCORD_BOT_TOKEN } }); } catch (e) {} }
      prev = []; first = null;
    }
  }
  for (let i = 0; i < msgs.length; i++) {
    const body = JSON.stringify(Object.assign({ allowed_mentions: { parse: [] }, components: [] }, msgs[i]));
    let r = null;
    if (i === 0 && first) r = first; // tin đầu đã sửa ở bước thử
    else if (prev[i]) r = await fetch('https://discord.com/api/v10/channels/' + ch + '/messages/' + prev[i], { method: 'PATCH', headers: { Authorization: 'Bot ' + env.DISCORD_BOT_TOKEN, 'content-type': 'application/json' }, body });
    if (r && r.status === 429 && i > 0) { try { await fetch('https://discord.com/api/v10/channels/' + ch + '/messages/' + prev[i], { method: 'DELETE', headers: { Authorization: 'Bot ' + env.DISCORD_BOT_TOKEN } }); } catch (e) {} r = null; } // tin sau bị chặn sửa → xoá, đăng mới
    if (!r || r.status === 404) r = await fetch('https://discord.com/api/v10/channels/' + ch + '/messages', { method: 'POST', headers: { Authorization: 'Bot ' + env.DISCORD_BOT_TOKEN, 'content-type': 'application/json' }, body });
    let j = null; try { j = await r.json(); } catch (e) {}
    if (r.status >= 300) return [{ ok: false, message: 'Discord từ chối (' + r.status + '): ' + String(j && j.message || '').slice(0, 100) + (r.status === 403 ? ' — cho bot quyền Xem kênh + Gửi tin nhắn + Nhúng liên kết trong kênh này.' : '') }, 502];
    ids.push(j.id);
  }
  for (const old of prev.slice(msgs.length)) { try { await fetch('https://discord.com/api/v10/channels/' + ch + '/messages/' + old, { method: 'DELETE', headers: { Authorization: 'Bot ' + env.DISCORD_BOT_TOKEN } }); } catch (e) {} } // bài thừa của bản cũ
  await env.KV.put('dshop:' + ch, JSON.stringify(ids));
  return [{ ok: true, posted: ids.length, ch, ready: !!env.DISCORD_PUBLIC_KEY }, 200];
}

/* ================= 6/12: ĐĂNG NHẬP STEAM QUA TRẠM (khi website sập) =================
 * App (chế độ không có web) mở /v1/steam/login?r=<mã ngẫu nhiên> → trang đăng nhập Steam chính thức → Steam trả về /v1/steam/cb
 * → Trạm hỏi lại Steam (check_authentication) cho chắc → nhớ Steam ID 10 phút theo mã → về vietnamultra.com/live#vnsl=<mã>
 * → app hỏi /v1/steam/who?r=<mã> (1 lần) lấy Steam ID, tên, ảnh, Discord đã liên kết (nếu tra được). */
const TRAM_URL = 'https://vnut-tram.pages.dev';
function steamHtml(title, msg, ok) {
  return new Response('<!doctype html><html lang="vi"><head><meta charset="utf-8"><title>' + title + '</title><style>html,body{margin:0;height:100%;background:#07090b;color:#e9eef0;font-family:Inter,"Segoe UI",Arial,sans-serif;display:grid;place-items:center;text-align:center}b{color:' + (ok ? '#7be3a2' : '#ff8a7a') + ';font-size:22px}p{color:#9fb3ba}</style></head><body><div><b>' + title + '</b><p>' + msg + '</p></div></body></html>', { status: ok ? 200 : 400, headers: { 'content-type': 'text/html; charset=utf-8', 'cache-control': 'no-store' } });
}
function steamFindDiscord(o, d) {
  if (!o || typeof o !== 'object' || d > 5) return '';
  for (const k of ['discord_id', 'discordId', 'discord_user_id']) if (o[k] && /^\d{15,21}$/.test(String(o[k]))) return String(o[k]);
  if (o.discord && typeof o.discord === 'object' && /^\d{15,21}$/.test(String(o.discord.id || ''))) return String(o.discord.id);
  for (const k of Object.keys(o)) { const v = o[k]; if (v && typeof v === 'object') { const x = steamFindDiscord(v, d + 1); if (x) return x; } }
  return '';
}
async function steamProfile(env, sid) {
  const me = { steam_id: sid, persona: '', avatar: '', discord_id: '' };
  try { // tên + ảnh: hồ sơ Steam công khai
    const r = await steamFetch(env, 'https://steamcommunity.com/profiles/' + sid + '/?xml=1', { headers: { 'user-agent': 'VNUT-Tram' } });
    const t = await r.text();
    const g = (tag) => { const m = t.match(new RegExp('<' + tag + '>(?:<!\\[CDATA\\[)?([\\s\\S]*?)(?:\\]\\]>)?</' + tag + '>')); return m ? m[1].trim() : ''; };
    me.persona = g('steamID').slice(0, 64); me.avatar = /^https:\/\//.test(g('avatarMedium')) ? g('avatarMedium') : '';
  } catch (e) {}
  me.discord_id = await dcLinked(env, sid); // 12/12: liên kết Discord qua Trạm
  if (!me.discord_id && env.SQM_KEY) { try { const r = await api(env, 'GET', '/players/' + sid); if (r.status < 300) me.discord_id = steamFindDiscord(r.data, 0); } catch (e) {} }
  if (!me.discord_id && env.KV) { // người đã từng mua gói: Trạm có ghi Discord của họ
    try { const L = (await env.KV.get('memlist', 'json')) || []; const m = L.slice().reverse().find((x) => x.sid === sid && /^\d{15,21}$/.test(String(x.uid || ''))); if (m) me.discord_id = String(m.uid); } catch (e) {}
  }
  if (!me.persona) me.persona = 'Steam ' + sid.slice(-5);
  return me;
}
// 11/12 (z38): tự gia hạn mã miễn phí (t:'free') — app gửi mã cũ (còn ≤10 ngày, hoặc hết hạn chưa quá 60 ngày) → cấp mã mới 30 ngày, cùng Steam ID.
async function steamRenew(env, req, origin) {
  let b = {}; try { b = await req.json(); } catch (e) {}
  const m = String(b.code || '').match(/^VNUT1\.([A-Za-z0-9_-]+)\.([A-Za-z0-9_-]+)$/);
  if (!m) return out({ ok: false, message: 'Mã sai.' }, 400, origin);
  const sk = await shopKey(env, false).catch(() => null); if (!sk) return out({ ok: false, message: 'Trạm chưa có khoá.' }, 503, origin);
  const body = unb64u(m[1]); if (!(await crypto.subtle.verify(ECDSA, sk.pub, unb64u(m[2]), body))) return out({ ok: false, message: 'Mã không hợp lệ.' }, 403, origin);
  let pl; try { pl = JSON.parse(new TextDecoder().decode(body)); } catch (e) { return out({ ok: false, message: 'Mã sai.' }, 400, origin); }
  const now = Math.floor(Date.now() / 1000), e = Number(pl.e);
  if (pl.t !== 'free' || !/^7656119\d{10}$/.test(String(pl.s)) || !isFinite(e) || e === 0) return out({ ok: false, message: 'Mã này không tự gia hạn.' }, 400, origin);
  if (e < now - 60 * 86400) return out({ ok: false, message: 'Mã đã hết hạn quá lâu — đăng nhập Steam lại.' }, 410, origin);
  if (e > now + 10 * 86400) return out({ ok: true, code: String(b.code), same: true }, 200, origin);
  const code = await shopIssue(env, String(pl.s), String(pl.n || ''), now + 30 * 86400, 'free', { ae: await autoEnd(env, pl) });
  return out({ ok: true, code }, 200, origin);
}
async function steamRoute(env, req, url, origin) {
  const r = String(url.searchParams.get('r') || '');
  if (!/^[A-Za-z0-9]{16,48}$/.test(r)) return url.pathname.endsWith('/who') ? out({ ok: false, message: 'Mã đăng nhập sai.' }, 400, origin) : steamHtml('Mã đăng nhập sai', 'Mở lại app và bấm đăng nhập Steam lần nữa.', false);
  if (!env.KV) return steamHtml('Trạm chưa sẵn sàng', 'Thiếu KV.', false);
  if (url.pathname.endsWith('/login')) {
    if (url.searchParams.get('b') === '1') { try { await env.KV.put('slb:' + r, '1', { expirationTtl: 900 }); } catch (e) {} } // z40: mở bằng trình duyệt của máy → xong thì báo "quay lại app"
    const ret = TRAM_URL + '/v1/steam/cb?r=' + r;
    const q = new URLSearchParams({ 'openid.ns': 'http://specs.openid.net/auth/2.0', 'openid.mode': 'checkid_setup', 'openid.return_to': ret, 'openid.realm': TRAM_URL,
      'openid.identity': 'http://specs.openid.net/auth/2.0/identifier_select', 'openid.claimed_id': 'http://specs.openid.net/auth/2.0/identifier_select' });
    return Response.redirect('https://steamcommunity.com/openid/login?' + q.toString(), 302);
  }
  if (url.pathname.endsWith('/cb')) {
    const P = url.searchParams;
    const cid = String(P.get('openid.claimed_id') || ''), m = cid.match(/^https:\/\/steamcommunity\.com\/openid\/id\/(7656119\d{10})$/);
    if (P.get('openid.mode') !== 'id_res' || !m || String(P.get('openid.return_to') || '') !== TRAM_URL + '/v1/steam/cb?r=' + r || String(P.get('openid.op_endpoint') || '') !== 'https://steamcommunity.com/openid/login')
      return steamHtml('Đăng nhập không thành công', 'Steam không trả về đúng thông tin. Thử lại trong app.', false);
    const body = new URLSearchParams(); for (const [k, v] of P) if (k.startsWith('openid.')) body.set(k, v); body.set('openid.mode', 'check_authentication');
    let vr; try { vr = await steamFetch(env, 'https://steamcommunity.com/openid/login', { method: 'POST', headers: { 'content-type': 'application/x-www-form-urlencoded' }, body: body.toString() }); }
    catch (e) { return steamHtml('Đăng nhập không thành công', 'Không kết nối được Steam để xác minh. Thử lại trong app. (Lý do: ' + String(e && e.message || e).replace(/[<>&"]/g, '').slice(0, 160) + ')', false); }
    if (!/is_valid\s*:\s*true/.test(await vr.text())) return steamHtml('Đăng nhập không thành công', 'Steam không xác nhận lần đăng nhập này. Thử lại trong app.', false);
    const me = await steamProfile(env, m[1]);
    await env.KV.put('sl:' + r, JSON.stringify(me), { expirationTtl: 600 });
    let br = null; try { br = await env.KV.get('slb:' + r); } catch (e) {}
    if (br) return steamHtml('Đăng nhập Steam thành công', 'Xin chào ' + String(me.persona || '').replace(/[<>&"]/g, '') + ' — quay lại app Overlay Vietnam Ultra, app tự vào trong vài giây. Có thể đóng trang này.', true);
    return Response.redirect('https://vietnamultra.com/live#vnsl=' + r, 302);
  }
  // who: trả 1 lần rồi xoá
  const v = await env.KV.get('sl:' + r, 'json');
  if (url.searchParams.get('peek') === '1') return out({ ok: true, ready: !!v }, 200, origin); // z40: app hỏi đã đăng nhập xong chưa (không lấy mất)
  if (!v) return out({ ok: false, message: 'Chưa đăng nhập xong hoặc mã đã hết hạn.' }, 404, origin);
  try { await env.KV.delete('sl:' + r); } catch (e) {}
  // 10/12 (z34): Steam đã xác minh → cấp luôn mã miễn phí 30 ngày (t:'free') làm danh tính cho các lệnh Trạm (dữ liệu khủng long, kho, skin...)
  let code = ''; try { if (/^7656119\d{10}$/.test(String(v.steam_id || ''))) { const fs = await firstSeen(env, String(v.steam_id)); code = await shopIssue(env, String(v.steam_id), String(v.persona || ''), Math.floor(Date.now() / 1000) + 30 * 86400, 'free', { ae: fs + AUTO_FREE_DAYS * 86400 }); } } catch (e) {}
  return out({ ok: true, me: v, code }, 200, origin);
}

/* ================= 6/12: TÀI KHOẢN NGÂN HÀNG DỰ PHÒNG (không qua trung gian) =================
 * Biến Cloudflare: PAY2_BANK (mã ngân hàng VietQR, vd VCB) · PAY2_ACC (số tài khoản) · PAY2_NAME (tên chủ tài khoản).
 * Chủ bật "dùng tài khoản dự phòng" ở tab KẾ TOÁN (lúc tài khoản chính bảo trì) → đơn mới hiện QR tài khoản dự phòng.
 * Không có SePay báo tiền về → chủ thấy tiền trong app ngân hàng thì bấm "ĐÃ NHẬN TIỀN" → Trạm kích hoạt như thường. */
function payCfg2(env) {
  const bank = String(env.PAY2_BANK || '').trim(), acc = String(env.PAY2_ACC || '').replace(/\s+/g, ''), name = String(env.PAY2_NAME || '').trim();
  return { bank, acc, name, ready: !!(bank && /^\d{6,20}$/.test(acc)) };
}
const payQr2 = (C, vnd, des) => 'https://img.vietqr.io/image/' + encodeURIComponent(C.bank) + '-' + encodeURIComponent(C.acc) + '-qr_only.png?amount=' + vnd + '&addInfo=' + encodeURIComponent(des) + '&accountName=' + encodeURIComponent(C.name);
async function payAltOn(env) { try { return !!env.KV && payCfg2(env).ready && (await env.KV.get('pay_alt')) === '1'; } catch (e) { return false; } }
async function payAltMark(env, code, mode) {
  // 13/12 20:10: CHỌN ngân hàng 2 không có nghĩa là đã trả (chủ server từng duyệt nhầm đơn chưa chuyển tiền).
  // App mới: chọn NH2 gửi pick → KHÔNG vào danh sách duyệt; bấm "TÔI ĐÃ CHUYỂN KHOẢN" gửi paid (claim) → vào danh sách duyệt.
  // App cũ (chưa có nút báo): vẫn vào danh sách nhưng ghi rõ "chưa báo đã chuyển" và duyệt phải xác nhận thêm 1 lần.
  const o = await env.KV.get('ord:' + code, 'json'); if (!o) return null;
  let ch = false, list = false;
  if (!o.alt) { o.alt = 1; ch = true; }
  if (mode === 'claim') { if (!o.altClaim && o.st !== 'paid') { o.altClaim = Date.now(); ch = true; } list = true; }
  else if (mode === 'pick') { if (!o.altNew) { o.altNew = 1; ch = true; } }
  else list = true;
  if (ch) await env.KV.put('ord:' + code, JSON.stringify(o), { expirationTtl: 7 * 86400 });
  if (list) { const L = (await env.KV.get('pay_alt_list', 'json')) || []; if (!L.includes(code)) { L.push(code); await env.KV.put('pay_alt_list', JSON.stringify(L.slice(-150))); } }
  return o;
}
// đơn hiện trong danh sách "chờ duyệt ngân hàng 2": chưa trả, chưa huỷ, và (người chơi đã báo đã chuyển, hoặc đơn từ app cũ)
const altPend = (o) => !!o && o.alt && o.st !== 'paid' && o.st !== 'void' && (!!o.altClaim || !o.altNew);
const vndTxt = (n) => String(Math.round(Number(n) || 0)).replace(/\B(?=(\d{3})+(?!\d))/g, '.') + 'đ';
const ALT_CONF = new Map();
const PAY_ALT_NOTE = 'Ngân hàng 2: admin duyệt ngay khi nhận được tiền vào tài khoản.';
// mọi đơn: gửi kèm thông tin ngân hàng 2 để người chơi tự chọn. Chủ bật "ngân hàng 1 bảo trì" → mặc định ngân hàng 2.
async function payAlt(env, res, code) {
  const r = res && res[0];
  if (!r || !r.ok || !env.KV) return res;
  if (ppReady(env)) { const o0 = await env.KV.get('ord:' + code, 'json'); const usd = o0 && ppUsd(o0); if (usd) r.pp = { usd }; }
  const C2 = payCfg2(env); if (!C2.ready) return res;
  if (r.des === code) r.des = 'TIENSINHHOAT2027 ' + code.slice(4); // cùng kiểu nội dung app hiện cho người chơi
  r.alt2 = { bank: C2.bank, acc: C2.acc, holder: C2.name, qr: payQr2(C2, r.vnd, r.des), note: PAY_ALT_NOTE };
  if (await payAltOn(env)) { // ngân hàng 1 đang bảo trì
    r.b1off = 1; r.alt = 1; r.note = PAY_ALT_NOTE;
    r.bank = C2.bank; r.acc = C2.acc; r.holder = C2.name; r.qr = r.alt2.qr;
    try { await payAltMark(env, code); } catch (e) {}
  }
  return res;
}
// người chơi chọn ngân hàng 2 trong bảng thanh toán → đơn vào danh sách chờ admin duyệt
async function payAltPick(env, b) {
  const code = String(b.order || '').toUpperCase(); if (!/^VNUT\d{8}$/.test(code)) return [{ ok: false, message: 'Mã đơn sai.' }, 400];
  if (!payCfg2(env).ready) return [{ ok: false, message: 'Chưa có ngân hàng 2.' }, 409];
  const mode = b && (b.paid === true || b.paid === 1 || b.paid === '1') ? 'claim' : b && b.pick ? 'pick' : 'old';
  const o = await payAltMark(env, code, mode); if (!o) return [{ ok: false, code: 'gone', message: 'Đơn đã hết hạn — tạo đơn mới.' }, 404];
  if (mode === 'claim' && o.st !== 'paid' && o.altClaim > Date.now() - 5000) await payLog(env, { k: 'alt_claim', code, sid: o.sid, name: o.name, amt: o.vnd });
  return [{ ok: true, claimed: !!o.altClaim, st: o.st }, 200];
}
/* 13/12 20:10: HUỶ ĐƠN ĐÃ KÍCH HOẠT NHƯNG CHỦ SERVER CHƯA NHẬN ĐƯỢC TIỀN (ngân hàng 2 duyệt nhầm).
   Gói thành viên: trừ lại số ngày của đơn — hết hạn thì gỡ vai trò Discord ngay (không gỡ được thì vòng quét gói tự gỡ) · trả lại lượt dùng mã giảm giá.
   Tự Động Nuôi: thu hồi mã kích hoạt cấp cho đơn · ULTRA: chỉ ghi chú (điểm đã cộng phải trừ tay). Đơn chuyển sang "void" (sổ đơn hiện ĐÃ HUỶ). */
async function payUndo(env, code, why) {
  const o = await env.KV.get('ord:' + code, 'json');
  if (!o) return { ok: false, message: 'Không thấy đơn ' + code + '.' };
  if (o.st !== 'paid') return { ok: false, message: 'Đơn ' + code + ' chưa kích hoạt (' + o.st + ') — không cần huỷ.' };
  const now = Math.floor(Date.now() / 1000); let note = '';
  if (o.kind === 'mem') {
    const L = await memListGet(env), m = L.find((x) => x.sid === o.sid && x.k === (o.sk || o.k) && !x.off); // 16/12: đơn cộng dồn gara nằm ở mức được cấp
    if (m && !(m.und || []).includes(code)) {
      m.und = (m.und || []).concat(code).slice(-5);
      m.e = Math.max(now - 1, (Number(m.e) || 0) - Number(o.days || 0) * 86400);
      if (m.e <= now) {
        const other = L.some((x) => x !== m && String(x.uid) === String(m.uid) && String(x.rid) === String(m.rid) && x.e > now && !x.off);
        if (other) { m.off = now; note = 'hết gói (vai trò Discord còn từ gói khác)'; }
        else { const r = await memRole(env, m.uid, m.rid, false); if (r.ok || r.st === 404) { m.off = now; note = 'hết gói, đã gỡ vai trò Discord'; } else note = 'hết gói, chưa gỡ được vai trò Discord (' + r.st + ') — Trạm tự gỡ lại'; }
      } else note = 'đã trừ ' + o.days + ' ngày (vẫn còn hạn từ đơn khác)';
      await env.KV.put('memlist', JSON.stringify(L));
    } else note = m ? 'đã trừ trước đó' : 'không thấy gói đang chạy';
    if (o.cp) { try { const ck = 'cpu:' + o.cp + ':' + o.sid; if ((await env.KV.get(ck)) === String(code)) await env.KV.delete(ck); } catch (e) {} }
  } else if (o.kind === 'gskin' || o.kind === 'gskinu' || o.kind === 'gauto') { // 13/12: skin bang · 14/12: + tự động áp skin
    try {
      const db = await gdDb(env), ns = gdNow(), sec = (o.perm || GSK.perm || !(Number(o.days) > 0)) ? 9e9 : Number(o.days) * 86400; // 14/12: đơn vĩnh viễn → trừ là gỡ hẳn
      if (o.kind === 'gskin') { await db.prepare('UPDATE gd_skin SET until = MAX(?, until - ?) WHERE gid = ?').bind(ns - 1, sec, o.gid).run(); gskMem.at = 0; note = sec > 1e9 ? 'đã gỡ skin bang' : 'đã trừ ' + o.days + ' ngày skin bang'; }
      else { const tb = o.kind === 'gauto' ? 'gd_skauto' : 'gd_skinu'; await db.prepare('UPDATE ' + tb + ' SET until = MAX(?, until - ?) WHERE sid = ? AND gid = ?').bind(ns - 1, sec, o.sid, o.gid).run(); note = (sec > 1e9 ? 'đã gỡ ' : 'đã trừ ' + o.days + ' ngày ') + (o.kind === 'gauto' ? 'tự động áp skin' : 'vé skin bang'); }
    } catch (e) { note = 'chưa trừ được: ' + String(e && e.message || e).slice(0, 60); }
  } else if (o.kind === 'ultra') {
    note = 'ULTRA đã cộng vào ví — cần trừ tay';
  } else {
    const mm = /VNUT1\.([A-Za-z0-9_-]+)\./.exec(String(o.lic || ''));
    if (mm) {
      try {
        const pl = JSON.parse(new TextDecoder().decode(unb64u(mm[1]))), key = String(pl.s) + ':' + Number(pl.i);
        const k = (await env.KV.get('sec', 'json')) || {}; k.rev = [...new Set([...(k.rev || []), key])]; await env.KV.put('sec', JSON.stringify(k)); secCache = null;
        note = 'đã thu hồi mã Tự Động Nuôi';
      } catch (e) { note = 'chưa thu hồi được mã: ' + String(e && e.message || e).slice(0, 60); }
    } else note = 'đơn chưa có mã';
  }
  o.st = 'void'; o.voidAt = Date.now(); o.voidWhy = why; o.voidNote = note; o.paidVoid = o.paid; o.paid = 0;
  await env.KV.put('ord:' + code, JSON.stringify(o), { expirationTtl: 30 * 86400 });
  await payLog(env, { k: 'alt_undo', code, sid: o.sid, name: o.name, amt: o.vnd, pk: o.k, note });
  payOrdMem = null;
  return { ok: true, note, name: o.name || '', sid: o.sid };
}
// 13/12 20:05 chủ server báo: chiều nay duyệt ngân hàng 2 cho 2 người nhưng tiền không về → huỷ NGAY mọi đơn duyệt tay qua NH2 từ 12:00 tới 20:15 hôm nay
// (bỏ qua đơn thử của chính chủ server, đơn có giao dịch thật khác). Chạy 1 lần duy nhất; kết quả ghi ở KV altundo:1312.
const ALT_UNDO_FROM = Date.parse('2026-12-13T12:00:00+07:00'), ALT_UNDO_TO = Date.parse('2026-12-13T20:15:00+07:00');
let altUndoChk = 0;
// 17/12 00:25 chủ server: người chơi 76561199262501851 được duyệt NGÂN HÀNG 2 gói Tự Động Nuôi nhưng CHƯA trả tiền → gỡ đơn đó;
// đơn 1 ngày 49k (VNUT60657274) trả thật lúc 17/12 00:13 nhưng bị cộng nối vào hạn của đơn nhầm → cấp lại mã chỉ 1 ngày tính từ lúc trả. Chạy 1 lần; kết quả ở KV fix1712.
const FIX1712_SID = '76561199262501851', FIX1712_KEEP = 'VNUT60657274';
let fix1712Chk = 0;
let garRetroChk = 0;
async function garRetroOnce(env) {
  if (garRetroChk || !env.KV) return; garRetroChk = 1;
  const K = 'garretro1712'; if (await env.KV.get(K)) return;
  const me = Math.random().toString(36).slice(2);
  await env.KV.put(K, JSON.stringify({ at: Date.now(), st: 'run', me })); await new Promise((r) => setTimeout(r, 1500));
  const chk = await env.KV.get(K, 'json'); if (chk && chk.me !== me) return;
  const done = [], from = Date.parse('2026-12-16T16:45:00+07:00'); let cur;
  for (let n = 0; n < 80; n++) {
    const l = await env.KV.list({ prefix: 'ord:VNUT', cursor: cur });
    for (const k of l.keys) {
      const o = await env.KV.get(k.name, 'json');
      if (!o || o.kind || o.test || o.st !== 'paid' || Number(o.days) !== 30 || o.gb || !(Number(o.paidAt) >= from)) continue;
      const code = k.name.slice(4), before = o.gbErr || '';
      try { delete o.gbErr; await garBonus(env, o, code); } catch (e) { o.gbErr = String(e && e.message || e).slice(0, 120); }
      await env.KV.put(k.name, JSON.stringify(o), { expirationTtl: 30 * 86400 });
      done.push({ code, sid: o.sid, name: o.name, before, gb: o.gb || null, err: o.gbErr || '' });
      await payLog(env, { k: 'gar_retro', code, sid: o.sid, name: o.name, gb: o.gb || null, err: o.gbErr || '' });
    }
    if (l.list_complete || !l.cursor) break; cur = l.cursor;
  }
  await env.KV.put(K, JSON.stringify({ at: Date.now(), st: 'done', me, done }));
}
// 20/12 14:43 (chủ server: "cấp ngay 37 chỗ cho ID 76561198821430153 · cộng 30 ngày gói Tự Động Nuôi cho ID 76561198246087572").
// · 76561198821430153 đã có Gói Garage 17 (20 chỗ), trả PayPal mua thêm Garage 17 nhưng Trạm cũ chỉ gia hạn ngày → cấp vai trò "Gói Garage 34" (tổng 37 chỗ) 30 ngày.
// · 76561198246087572: mã Tự Động Nuôi +30 ngày (nối tiếp hạn cũ nếu còn). Chạy 1 lần; kết quả ở KV fix2012 (lỗi thì lượt sau thử lại, tối đa 10 lần).
const FIX2012_GAR = { sid: '76561198821430153', uid: '527841517000196125', k: 'g34', days: 30 }, FIX2012_AUTO = { sid: '76561198246087572', days: 30 };
let fix2012Chk = 0;
async function fix2012Once(env) {
  if (fix2012Chk || !env.KV) return; fix2012Chk = 1;
  const K = 'fix2012', st = (await env.KV.get(K, 'json')) || { n: 0 };
  if ((st.gar && st.auto) || st.n >= 10) return;
  st.n++; const now = Math.floor(Date.now() / 1000);
  if (!st.auto) {
    try {
      const A = FIX2012_AUTO, old = Number(await env.KV.get('lice:' + A.sid)) || 0, e = Math.max(now, old) + A.days * 86400;
      const lic = await shopIssue(env, A.sid, '', e);
      await env.KV.put('lice:' + A.sid, String(e)); await env.KV.put('licc:' + A.sid, lic);
      try { payMineMem.delete(A.sid); } catch (x) {}
      st.auto = { e, old };
      await payLog(env, { k: 'fix', sid: A.sid, days: A.days, e, note: 'chủ server cộng tay 30 ngày Tự Động Nuôi (20/12)' });
    } catch (x) { st.autoErr = String(x && x.message || x).slice(0, 120); }
  }
  if (!st.gar) {
    try {
      const G = FIX2012_GAR, M = memCfg(env); await memRoles(env, M); await garStackEnsure(env, M);
      const lv = GAR_STACK.find((x) => x.k === G.k); if (!lv || !lv.rid) throw new Error('chưa có vai trò Gói Garage 34');
      let uid = ''; try { uid = String((await ipDiscordOf(env, G.sid)) || ''); } catch (x) {}
      if (!/^\d{15,21}$/.test(uid)) uid = G.uid;
      const L = await memListGet(env); const e = now + G.days * 86400;
      let m = L.find((x) => x.sid === G.sid && x.k === G.k && !x.off);
      if (m) { m.e = Math.max(Number(m.e) || 0, e); m.uid = uid; m.rid = lv.rid; } else L.push({ sid: G.sid, uid, k: G.k, rid: lv.rid, e, man: 1 });
      await env.KV.put('memlist', JSON.stringify(L)); try { dgVip.at = 0; } catch (x) {}
      const r = await memRole(env, uid, lv.rid, true);
      try { GAR_ROLE.delete(G.sid); } catch (x) {}
      if (!r.ok) throw new Error('gán vai trò Discord lỗi ' + r.st);
      st.gar = { uid, rid: lv.rid, e, cap: lv.cap };
      await payLog(env, { k: 'mem_manual', sid: G.sid, pk: G.k, e, uid, note: 'cộng dồn Garage 17: 20 → 37 chỗ (20/12)' });
    } catch (x) { st.garErr = String(x && x.message || x).slice(0, 120); }
  }
  st.at = Date.now(); await env.KV.put(K, JSON.stringify(st));
  if (!(st.gar && st.auto)) fix2012Chk = 0; // còn phần lỗi → lượt sau (yêu cầu kế) thử lại
}
async function fix1712Once(env) {
  if (fix1712Chk || !env.KV) return; fix1712Chk = 1;
  const K = 'fix1712'; if (await env.KV.get(K)) return;
  const me = Math.random().toString(36).slice(2);
  await env.KV.put(K, JSON.stringify({ at: Date.now(), st: 'run', me }));
  await new Promise((r) => setTimeout(r, 1500));
  const chk = await env.KV.get(K, 'json'); if (chk && chk.me !== me) return;
  const done = [];
  let cur;
  for (let n = 0; n < 60; n++) {
    const l = await env.KV.list({ prefix: 'ord:VNUT', cursor: cur });
    for (const k of l.keys) {
      const code = k.name.slice(4); if (code === FIX1712_KEEP) continue;
      const o = await env.KV.get(k.name, 'json');
      if (!o || String(o.sid) !== FIX1712_SID || o.st !== 'paid' || o.kind) continue; // chỉ đơn Tự Động Nuôi đã kích hoạt
      const tx = (o.tx || []).map(String);
      if (!tx.length || tx.some((x) => !/^alt-manual-/.test(x))) { done.push({ code, skip: 'có giao dịch tiền thật', tx }); continue; }
      let x; try { x = await payUndo(env, code, 'Ngân hàng 2 duyệt nhầm — chưa nhận được tiền (17/12)'); } catch (e) { x = { ok: false, message: String(e && e.message || e) }; }
      done.push({ code, days: o.days, e: o.e, ok: x.ok, note: x.note || x.message });
    }
    if (l.list_complete || !l.cursor) break; cur = l.cursor;
  }
  // cấp lại mã cho đơn 1 ngày trả thật: hạn = lúc trả + 1 ngày; thu hồi mã cũ (hạn bị cộng nối)
  try {
    const o = await env.KV.get('ord:' + FIX1712_KEEP, 'json');
    if (o && o.st === 'paid' && String(o.sid) === FIX1712_SID) {
      const mm = /VNUT1\.([A-Za-z0-9_-]+)\./.exec(String(o.lic || ''));
      if (mm) { const pl = JSON.parse(new TextDecoder().decode(unb64u(mm[1]))), key = String(pl.s) + ':' + Number(pl.i); const k = (await env.KV.get('sec', 'json')) || {}; k.rev = [...new Set([...(k.rev || []), key])]; await env.KV.put('sec', JSON.stringify(k)); secCache = null; }
      const e = Math.floor((Number(o.paidAt) || Date.now()) / 1000) + 86400;
      o.eOld = o.e; o.e = e; o.curE = 0; o.fix = 'fix1712';
      o.lic = await shopIssue(env, o.sid, o.name, e);
      await env.KV.put('lice:' + o.sid, String(e)); await env.KV.put('licc:' + o.sid, o.lic);
      try { payMineMem.delete(o.sid); } catch (e2) {}
      await env.KV.put('ord:' + FIX1712_KEEP, JSON.stringify(o), { expirationTtl: 30 * 86400 });
      done.push({ code: FIX1712_KEEP, reissue: true, e });
      await payLog(env, { k: 'fix', code: FIX1712_KEEP, sid: o.sid, name: o.name, days: 1, e, note: 'cấp lại 1 ngày (bỏ hạn đơn NH2 duyệt nhầm)' });
    }
  } catch (e) { done.push({ code: FIX1712_KEEP, err: String(e && e.message || e).slice(0, 120) }); }
  await env.KV.put(K, JSON.stringify({ at: Date.now(), st: 'done', me, done }));
}
async function altUndoOnce(env) {
  if (altUndoChk || !env.KV || Date.now() > ALT_UNDO_TO + 3 * 86400e3) return; altUndoChk = 1;
  const K = 'altundo:1312'; if (await env.KV.get(K)) return;
  const me = Math.random().toString(36).slice(2);
  await env.KV.put(K, JSON.stringify({ at: Date.now(), st: 'run', me }));
  await new Promise((r) => setTimeout(r, 1500));
  const chk = await env.KV.get(K, 'json'); if (chk && chk.me !== me) return; // isolate khác cùng nơi đang làm
  const codes = new Set();
  try { for (const c of (await env.KV.get('pay_alt_list', 'json')) || []) codes.add(String(c)); } catch (e) {}
  for (const lk of ['paylog', 'payhist']) { try { for (const r of (await env.KV.get(lk, 'json')) || []) if (r && r.code && (r.k === 'alt_ok' || /^alt-manual-/.test(String(r.tx || '')))) codes.add(String(r.code)); } catch (e) {} }
  const done = [];
  for (const code of codes) {
    if (!/^VNUT\d{8}$/.test(code)) continue;
    const o = await env.KV.get('ord:' + code, 'json'); if (!o || o.st !== 'paid' || String(o.sid) === KT_OWNER) continue;
    const tx = (o.tx || []).map(String), hit = tx.some((x) => /^alt-manual-\d{13}$/.test(x) && Number(x.slice(11)) >= ALT_UNDO_FROM && Number(x.slice(11)) <= ALT_UNDO_TO);
    if (!hit) continue;
    if (tx.some((x) => !/^alt-manual-/.test(x))) { done.push({ code, name: o.name || '', skip: 'có giao dịch tiền thật khác' }); continue; }
    let x; try { x = await payUndo(env, code, 'Ngân hàng 2 duyệt nhầm — chủ server chưa nhận được tiền (13/12)'); } catch (e) { x = { ok: false, message: String(e && e.message || e) }; }
    done.push({ code, name: o.name || '', amt: o.vnd, pkg: o.pname || o.k || (o.days ? 'auto ' + o.days + 'd' : ''), ok: x.ok, note: x.note || x.message });
  }
  await env.KV.put(K, JSON.stringify({ at: Date.now(), st: 'done', me, done }));
}
async function payAltCmd(env, a) {
  if (!env.KV) return [{ ok: false, message: 'Trạm chưa có KV.' }, 503];
  const op = String(a.op || 'get'), C2 = payCfg2(env);
  if (op === 'set') {
    if (a.on && !C2.ready) return [{ ok: false, message: 'Chưa có ngân hàng 2: thêm biến PAY2_BANK, PAY2_ACC, PAY2_NAME trong Cloudflare rồi Retry deployment.' }, 400];
    await env.KV.put('pay_alt', a.on ? '1' : '0'); await payLog(env, { k: a.on ? 'alt_on' : 'alt_off' });
  }
  if (op === 'ok') { // chủ xác nhận đã nhận tiền cho đơn dùng tài khoản dự phòng
    const code = String(a.code || '').toUpperCase(); if (!/^VNUT\d{8}$/.test(code)) return [{ ok: false, message: 'Mã đơn sai.' }, 400];
    const o = await env.KV.get('ord:' + code, 'json'); if (!o) return [{ ok: false, message: 'Không thấy đơn ' + code + ' (đơn quá 7 ngày đã tự xoá).' }, 404];
    if (o.st === 'paid') return [{ ok: false, message: 'Đơn này đã kích hoạt rồi.' }, 409];
    if (!o.altClaim) { // 13/12: người chơi chưa báo đã chuyển → nhắc chủ server mở app ngân hàng kiểm tra, bấm duyệt thêm 1 lần nữa mới kích hoạt
      let t = ALT_CONF.get(code) || 0; try { t = Math.max(t, Number(await env.KV.get('altconf:' + code)) || 0); } catch (e) {}
      if (!(Date.now() - t < 180e3)) {
        ALT_CONF.set(code, Date.now()); try { await env.KV.put('altconf:' + code, String(Date.now()), { expirationTtl: 600 }); } catch (e) {}
        const due = o.st === 'void' ? o.vnd : Math.max(0, o.vnd - (o.paid || 0));
        return [{ ok: false, message: '⚠️ ' + code + ': người chơi CHƯA báo đã chuyển khoản. Mở app ngân hàng 2 — chỉ duyệt khi thấy đúng ' + vndTxt(due) + ' với nội dung TIENSINHHOAT2027 ' + code.slice(4) + '. Đã thấy tiền thì bấm ĐÃ NHẬN TIỀN thêm 2 lần nữa (trong 3 phút).' }, 409];
      }
      ALT_CONF.delete(code);
    }
    if (o.st === 'void') { o.st = 'pending'; o.paid = 0; await env.KV.put('ord:' + code, JSON.stringify(o), { expirationTtl: 30 * 86400 }); } // 13/12: đơn đã huỷ vì chưa có tiền, sau đó chủ thấy tiền → duyệt lại
    await payApply(env, code, 'alt-manual-' + Date.now(), Math.max(0, o.vnd - (o.paid || 0)));
    const o2 = await env.KV.get('ord:' + code, 'json');
    await payLog(env, { k: 'alt_ok', code, sid: o.sid, name: o.name, amt: o.vnd });
    return [{ ok: true, message: o2 && o2.st === 'paid' ? '✓ Đã kích hoạt đơn ' + code + ' (' + (o.pname || (o.days ? 'Tự động nuôi ' + o.days + ' ngày' : '')) + ').' : 'Đã ghi nhận, nhưng đơn chưa kích hoạt — xem Nhật ký.', st: o2 && o2.st }, 200];
  }
  if (op === 'undo') { const code = String(a.code || '').toUpperCase(); if (!/^VNUT\d{8}$/.test(code)) return [{ ok: false, message: 'Mã đơn sai.' }, 400]; const x = await payUndo(env, code, 'chủ server huỷ (chưa nhận được tiền)'); return [Object.assign({}, x, { message: x.ok ? '✓ Đã huỷ đơn ' + code + ' — ' + x.note : x.message }), x.ok ? 200 : 409]; }
  if (op === 'undoinfo') return [{ ok: true, r: (await env.KV.get('altundo:1312', 'json')) || null }, 200];
  if (op === 'drop') { const code = String(a.code || '').toUpperCase(); const L = ((await env.KV.get('pay_alt_list', 'json')) || []).filter((c) => c !== code); await env.KV.put('pay_alt_list', JSON.stringify(L)); }
  const L = (await env.KV.get('pay_alt_list', 'json')) || [], pend = [];
  for (const c of L.slice().reverse()) {
    const o = await env.KV.get('ord:' + c, 'json'); if (!altPend(o)) continue; // 13/12: bỏ đơn chỉ chọn NH2 (app mới) / đơn đã huỷ
    pend.push({ code: c, sid: o.sid, name: o.name || '', what: (o.altClaim ? '✅ Người chơi báo ĐÃ CHUYỂN · ' : '⚠️ CHƯA BÁO ĐÃ CHUYỂN — xem tài khoản NH2 trước · ') + (o.kind === 'ultra' ? 'Nạp ' + o.pts + ' ULTRA' : o.pname || (o.days === 1 ? 'Tự động nuôi 24 giờ' : 'Tự động nuôi ' + o.days + ' ngày')), vnd: o.vnd, paid: o.paid || 0, at: o.at, des: 'TIENSINHHOAT2027 ' + c.slice(4) });
    if (pend.length >= 40) break;
  }
  return [{ ok: true, on: (await env.KV.get('pay_alt')) === '1', ready: C2.ready, bank: C2.bank, acc: C2.acc ? C2.acc.slice(0, 3) + '…' + C2.acc.slice(-3) : '', name: C2.name, pend }, 200];
}

/* ================= 6/12: THANH TOÁN THẺ QUỐC TẾ QUA PAYPAL (Visa / Mastercard / tài khoản PayPal) =================
 * Biến Cloudflare: PAYPAL_CLIENT_ID (Text) · PAYPAL_SECRET (Secret) — app REST "Live" ở developer.paypal.com.
 * Người chơi chọn "Visa / PayPal" → Trạm tạo đơn PayPal (USD) → trình duyệt mở trang PayPal → trả xong PayPal đưa về
 * /v1/paypal/return → Trạm "capture" (thu tiền) → kiểm đúng số tiền → kích hoạt gói như tiền về ngân hàng 1. */
const PP_API = 'https://api-m.paypal.com';
// Giá USD đã cộng phí PayPal (~4,4% + phí cố định, chênh tỷ giá ~4%) để tiền về ngân hàng không thấp hơn giá VND
const PP_USD = { auto: { 1: '2.99', 7: '6.99', 30: '17.49' }, mem: { g2: '4.99', g7: '12.99', g17: '21.49', skin: '12.99', bp: '21.49', vip: '41.99' }, ultra: { u20: '1.49', u50: '2.99', u100: '4.99', u200: '8.99', u500: '21.49' } };
const ppReady = (env) => !!(env.PAYPAL_CLIENT_ID && env.PAYPAL_SECRET && env.KV);
function ppUsd(o) {
  if (o.usd) return String(o.usd); // 13/12 tối: đơn dùng mã giảm giá
  let v = o.kind === 'mem' ? PP_USD.mem[o.k] : o.kind === 'ultra' ? PP_USD.ultra[o.k] : o.test || /^(gskin|gauto)/.test(String(o.kind || '')) ? '' : PP_USD.auto[o.days]; // 13/12: skin bang 300.000đ tính giá USD tự động · vé 10.000đ không có PayPal
  if (!v && o.vnd >= 20000) v = (Math.ceil(((o.vnd / 25250 + 0.49) / 0.956 + 0.01) * 2) / 2 - 0.01).toFixed(2); // gói chưa có giá USD: tự cộng phí PayPal
  return v || '';
}
let ppTok = null;
async function ppToken(env) {
  if (ppTok && ppTok.exp > Date.now() + 60e3) return ppTok.t;
  const r = await fetch(PP_API + '/v1/oauth2/token', { method: 'POST', headers: { Authorization: 'Basic ' + btoa(env.PAYPAL_CLIENT_ID + ':' + env.PAYPAL_SECRET), 'content-type': 'application/x-www-form-urlencoded' }, body: 'grant_type=client_credentials' });
  const j = await r.json().catch(() => ({}));
  if (!r.ok || !j.access_token) throw new Error('không lấy được khoá PayPal (' + r.status + (j.error ? ' ' + j.error : '') + ')');
  ppTok = { t: j.access_token, exp: Date.now() + (Number(j.expires_in) || 3000) * 1000 };
  return ppTok.t;
}
async function ppCall(env, method, path, body, idem) {
  const h = { Authorization: 'Bearer ' + (await ppToken(env)), 'content-type': 'application/json' }; if (idem) h['PayPal-Request-Id'] = idem;
  const r = await fetch(PP_API + path, { method, headers: h, body: body ? JSON.stringify(body) : undefined });
  const j = await r.json().catch(() => ({}));
  return { st: r.status, ok: r.status >= 200 && r.status < 300, j };
}
async function ppCreate(env, b) {
  if (!ppReady(env)) return [{ ok: false, code: 'off', message: 'Chưa mở thanh toán thẻ quốc tế.' }, 503];
  const code = String(b.order || '').toUpperCase(); if (!/^VNUT\d{8}$/.test(code)) return [{ ok: false, message: 'Mã đơn sai.' }, 400];
  const o = await env.KV.get('ord:' + code, 'json'); if (!o) return [{ ok: false, code: 'gone', message: 'Đơn đã hết hạn — tạo đơn mới.' }, 404];
  if (o.st === 'paid') return [{ ok: false, code: 'paid', message: 'Đơn này đã thanh toán.' }, 409];
  const usd = ppUsd(o); if (!usd) return [{ ok: false, message: 'Gói này chưa bán qua PayPal.' }, 400];
  if (o.pp && o.pp.id && o.pp.usd === usd && o.pp.url && Date.now() - o.pp.at < 2.5 * 3600e3) return [{ ok: true, url: o.pp.url, usd }, 200]; // đơn PayPal cũ còn dùng được
  const what = o.kind === 'ultra' ? 'Nạp ' + o.pts + ' ULTRA' : o.pname || ('Tự động nuôi ' + (o.days === 1 ? '24 giờ' : o.days + ' ngày'));
  const r = await ppCall(env, 'POST', '/v2/checkout/orders', {
    intent: 'CAPTURE',
    purchase_units: [{ reference_id: code, custom_id: code, invoice_id: code + '-' + Date.now().toString(36), description: ('Viet Nam Ultra · ' + what).slice(0, 120), amount: { currency_code: 'USD', value: usd } }],
    payment_source: { paypal: { experience_context: { brand_name: 'Viet Nam Ultra', user_action: 'PAY_NOW', shipping_preference: 'NO_SHIPPING', landing_page: 'GUEST_CHECKOUT', return_url: TRAM_URL + '/v1/paypal/return?o=' + code, cancel_url: TRAM_URL + '/v1/paypal/cancel?o=' + code } } }
  }, 'vnut-pp-' + code + '-' + usd + '-' + Math.floor(Date.now() / 3600e3));
  const link = r.ok && (r.j.links || []).find((x) => x.rel === 'payer-action' || x.rel === 'approve');
  if (!link) return [{ ok: false, message: 'PayPal không tạo được đơn (' + r.st + (r.j && r.j.name ? ' ' + r.j.name : '') + ').' }, 502];
  o.pp = { id: r.j.id, usd, url: link.href, at: Date.now() };
  await env.KV.put('ord:' + code, JSON.stringify(o), { expirationTtl: 7 * 86400 });
  return [{ ok: true, url: link.href, usd }, 200];
}
function ppHtml(title, msg, ok) {
  return new Response('<!doctype html><html lang="vi"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>' + title + '</title><style>html,body{margin:0;height:100%;background:#07090b;color:#e9eef0;font-family:Inter,"Segoe UI",Arial,sans-serif;display:grid;place-items:center;text-align:center}.b{max-width:520px;padding:34px;border:1px solid ' + (ok ? 'rgba(95,211,138,.5)' : 'rgba(255,138,122,.5)') + ';border-radius:16px;background:#0d1114}.i{font-size:52px}h1{margin:10px 0;font-size:24px;color:' + (ok ? '#7be3a2' : '#ffb19f') + '}p{color:#9fb3ba;line-height:1.6}</style></head><body><div class="b"><div class="i">' + (ok ? '✅' : '⚠️') + '</div><h1>' + title + '</h1><p>' + msg + '</p></div></body></html>', { status: 200, headers: { 'content-type': 'text/html; charset=utf-8', 'cache-control': 'no-store' } });
}
async function ppReturn(env, url) {
  const code = String(url.searchParams.get('o') || '').toUpperCase(), tok = String(url.searchParams.get('token') || '');
  if (!/^VNUT\d{8}$/.test(code)) return ppHtml('Đơn không hợp lệ', 'Quay lại app và thử lại.', false);
  if (url.pathname.endsWith('/cancel')) return ppHtml('Đã huỷ thanh toán', 'Bạn chưa bị trừ tiền. Quay lại app để chọn cách thanh toán khác.', false);
  const o = await env.KV.get('ord:' + code, 'json'); if (!o) return ppHtml('Đơn đã hết hạn', 'Quay lại app tạo đơn mới. Nếu PayPal đã trừ tiền, báo admin kèm mã ' + code + '.', false);
  if (o.st === 'paid') return ppHtml('Thanh toán thành công', 'Gói đã được kích hoạt. Bạn có thể đóng trang này và quay lại game / app.', true);
  if (!o.pp || !o.pp.id || (tok && tok !== o.pp.id)) return ppHtml('Không khớp đơn PayPal', 'Quay lại app và bấm thanh toán lại.', false);
  const c = await ppCall(env, 'POST', '/v2/checkout/orders/' + o.pp.id + '/capture', {}, 'vnut-cap-' + o.pp.id);
  let j = c.j;
  if (!c.ok && c.j && c.j.details && c.j.details.some((d) => d.issue === 'ORDER_ALREADY_CAPTURED')) j = (await ppCall(env, 'GET', '/v2/checkout/orders/' + o.pp.id)).j;
  const cap = j && j.purchase_units && j.purchase_units[0] && j.purchase_units[0].payments && (j.purchase_units[0].payments.captures || [])[0];
  if (!cap || j.status !== 'COMPLETED' || !['COMPLETED', 'PENDING'].includes(cap.status)) { await payLog(env, { k: 'pp_fail', code, sid: o.sid, st: c.st, why: String((j && (j.name || j.status)) || '').slice(0, 40) }); return ppHtml('Chưa thu được tiền', 'PayPal chưa xác nhận thanh toán (' + String((j && (j.name || j.status)) || c.st) + '). Bạn chưa bị trừ tiền nếu PayPal không báo thành công.', false); }
  const usdPaid = Number(cap.amount && cap.amount.value) || 0;
  if (cap.amount.currency_code !== 'USD' || usdPaid + 0.001 < Number(o.pp.usd)) { await payLog(env, { k: 'pp_fail', code, sid: o.sid, why: 'sai số tiền ' + usdPaid }); return ppHtml('Số tiền không khớp', 'Báo admin kèm mã ' + code + '.', false); }
  if (cap.status === 'PENDING') { await payLog(env, { k: 'pp_fail', code, sid: o.sid, why: 'PayPal đang xét duyệt' }); return ppHtml('PayPal đang xét duyệt', 'Thanh toán đang được PayPal kiểm tra. Gói sẽ được kích hoạt khi admin thấy tiền về — báo admin kèm mã ' + code + '.', false); }
  await payApply(env, code, 'pp-' + cap.id, Math.max(0, o.vnd - (o.paid || 0)));
  const o2 = await env.KV.get('ord:' + code, 'json');
  return ppHtml(o2 && o2.st === 'paid' ? 'Thanh toán thành công' : 'Đã thu tiền', o2 && o2.st === 'paid' ? 'Đã nhận $' + usdPaid.toFixed(2) + '. Gói đã được kích hoạt — quay lại game / app là thấy.' : 'Đã nhận $' + usdPaid.toFixed(2) + ' nhưng kích hoạt gặp lỗi — báo admin kèm mã ' + code + '.', true);
}


// ===== 6/12: MỨC DÙNG CLOUDFLARE (gói Workers Paid 5 USD/tháng) — cho tab KẾ TOÁN =====
// Cần biến CF_API_TOKEN (Secret): token có quyền "Account Analytics: Read". Kỳ tính tiền bắt đầu ngày CF_BILL_DAY (mặc định 6) mỗi tháng.
const CF_ACC = '10c42844b1a7c7a9c676a6085af46d62';
const CF_INC = { req: [10e6, 0.30 / 1e6], cpu: [30e6, 0.02 / 1e6], read: [10e6, 0.50 / 1e6], write: [1e6, 5 / 1e6], list: [1e6, 5 / 1e6], delete: [1e6, 5 / 1e6] }; // [phần có sẵn mỗi tháng, giá mỗi đơn vị vượt]
let cfMem = null;
async function cfUse(env, a) {
  if (!env.CF_API_TOKEN) return [{ ok: false, code: 'no_token', message: 'Chưa có CF_API_TOKEN trong Cloudflare (token quyền Account Analytics: Read).' }, 200];
  if (cfMem && !(a && a.force) && Date.now() - cfMem.at < 10 * 60e3) return [cfMem.r, 200];
  const day = Math.min(28, Math.max(1, Number(env.CF_BILL_DAY) || 6));
  const vn = new Date(Date.now() + 7 * 3600e3); let y = vn.getUTCFullYear(), m = vn.getUTCMonth();
  if (vn.getUTCDate() < day) { m--; if (m < 0) { m = 11; y--; } }
  const s = new Date(Date.UTC(y, m, day)), e = new Date(Date.UTC(y, m + 1, day)), iso = (d) => d.toISOString().slice(0, 10);
  const q = 'query($a:String!,$s:Date!,$e:Date!){viewer{accounts(filter:{accountTag:$a}){kv:kvOperationsAdaptiveGroups(limit:50,filter:{date_geq:$s,date_leq:$e}){sum{requests} dimensions{actionType}} pf:pagesFunctionsInvocationsAdaptiveGroups(limit:50,filter:{date_geq:$s,date_leq:$e}){sum{requests} quantiles{cpuTimeP50}}}}}';
  const r = await fetch('https://api.cloudflare.com/client/v4/graphql', { method: 'POST', headers: { Authorization: 'Bearer ' + env.CF_API_TOKEN, 'content-type': 'application/json' }, body: JSON.stringify({ query: q, variables: { a: env.CF_ACCOUNT_ID || CF_ACC, s: iso(s), e: iso(new Date(Math.min(Date.now(), e.getTime() - 86400e3))) } }) });
  const j = await r.json().catch(() => null);
  const A = j && j.data && j.data.viewer && j.data.viewer.accounts && j.data.viewer.accounts[0];
  if (!A) return [{ ok: false, code: 'api', message: 'Cloudflare chưa trả số liệu (' + r.status + (j && j.errors && j.errors[0] ? ' · ' + String(j.errors[0].message).slice(0, 80) : '') + ').' }, 200];
  const u = { req: 0, cpu: 0, read: 0, write: 0, list: 0, delete: 0 };
  for (const g of A.kv || []) { const k = g.dimensions && g.dimensions.actionType; if (k in u) u[k] += Number(g.sum && g.sum.requests) || 0; }
  for (const g of A.pf || []) { const n = Number(g.sum && g.sum.requests) || 0; u.req += n; u.cpu += n * ((Number(g.quantiles && g.quantiles.cpuTimeP50) || 0) / 1000) * 1.5; } // CPU: ước tính từ trung vị × 1,5
  const items = Object.keys(CF_INC).map((k) => { const [inc, price] = CF_INC[k]; const used = Math.round(u[k]); return { k, used, inc, pct: Math.round(used / inc * 1000) / 10, extra: Math.max(0, used - inc) * price }; });
  const elapsed = Math.max(1, (Date.now() - s.getTime()) / 86400e3), total = (e.getTime() - s.getTime()) / 86400e3;
  for (const it of items) it.proj = Math.round(it.used / elapsed * total); // dự đoán cuối kỳ theo tốc độ hiện tại
  const extra = Math.round(items.reduce((t, x) => t + x.extra, 0) * 100) / 100;
  const projExtra = Math.round(items.reduce((t, x) => t + Math.max(0, x.proj - x.inc) * CF_INC[x.k][1], 0) * 100) / 100;
  const maxPct = Math.max(...items.map((x) => x.pct)), maxProj = Math.max(...items.map((x) => x.proj / x.inc * 100));
  const level = extra > 0 || maxPct >= 90 ? 'red' : 'ok'; // chỉ báo đỏ khi đã dùng từ 90% phần có sẵn hoặc đã vượt gói
  const res = { ok: true, from: iso(s), to: iso(e), items, extra, projExtra, maxPct, maxProj: Math.round(maxProj), level, base: 5, at: Date.now() };
  cfMem = { at: Date.now(), r: res };
  return [res, 200];
}


// ===== 6/12: ĐƠN BẤM MUA — mỗi lần người chơi bấm mua, Trạm có 1 đơn ord:VNUTxxxxxxxx (tự xoá sau 7 ngày nếu chưa trả) =====
let payOrdMem = null;
async function payOrdList(env, a) {
  if (!env.KV) return [{ ok: false, message: 'Trạm chưa có KV.' }, 503];
  if (payOrdMem && !(a && a.force) && Date.now() - payOrdMem.at < 60e3) return [payOrdMem.r, 200];
  const keys = []; let cur;
  for (let i = 0; i < 10; i++) { const L = await env.KV.list({ prefix: 'ord:', cursor: cur, limit: 1000 }); for (const k of L.keys) keys.push(k.name); if (L.list_complete || !L.cursor) break; cur = L.cursor; }
  const vals = new Map();
  for (let i = 0; i < keys.length; i += 100) {
    const part = keys.slice(i, i + 100);
    let m = null; try { m = await env.KV.get(part, 'json'); } catch (e) { m = null; } // đọc gộp 100 khoá / lần
    if (m && typeof m.get === 'function') { for (const k of part) vals.set(k, m.get(k)); continue; }
    for (let j = 0; j < part.length; j += 20) await Promise.all(part.slice(j, j + 20).map(async (k) => { try { vals.set(k, await env.KV.get(k, 'json')); } catch (e) {} }));
  }
  const since = Date.now() - Math.min(30, Math.max(1, Number(a && a.days) || 8)) * 86400e3, rows = [];
  for (const [k, o] of vals) {
    if (!o || o.test || !(o.at >= since)) continue;
    const tx = (o.tx || []).join(' ');
    const via = /pp-/.test(tx) ? 'pp' : /alt-manual/.test(tx) ? 'nh2' : o.st === 'paid' || o.st === 'short' ? 'nh1' : o.alt ? 'nh2' : o.pp ? 'pp' : '';
    const kind = o.kind === 'mem' || /^(gskin|gauto)/.test(String(o.kind || '')) ? 'mem' : o.kind === 'ultra' ? 'ultra' : 'auto'; // 13/12: skin bang tính như gói thành viên
    const pkg = (kind === 'auto' ? 'Tự Động Nuôi · ' + (o.days === 1 ? '24 giờ' : o.days + ' ngày') : kind === 'ultra' ? 'Nạp ' + (o.pts || '') + ' ULTRA' : (o.pname || o.k || 'Gói thành viên')) + (o.st === 'void' ? ' · ĐÃ HUỶ (chưa nhận được tiền)' : o.alt && !o.altClaim && o.st !== 'paid' ? ' · chọn NH2, chưa báo đã chuyển' : '');
    const st = o.st === 'paid' ? 'paid' : o.st === 'short' ? 'short' : o.alt && o.altClaim && o.st !== 'void' ? 'alt' : 'wait'; // 13/12: chỉ chọn NH2 (chưa báo đã chuyển) = Chưa trả
    rows.push({ code: k.slice(4), at: o.at, sid: String(o.sid || ''), name: String(o.name || ''), kind, pkg, vnd: o.vnd || 0, paid: o.paid || 0, st, via, paidAt: o.paidAt || 0, src: o.via === 'discord' ? 'discord' : 'app' });
  }
  rows.sort((x, y) => y.at - x.at);
  const res = { ok: true, rows, n: rows.length, at: Date.now() };
  payOrdMem = { at: Date.now(), r: res };
  return [res, 200];
}

// ---------- 10/12: IslePilot Public API (https://islepilot.eu/api/v1) ----------
// Khoá nằm trong biến bí mật ISLEPILOT_API_KEY của Cloudflare (chủ server tự cất) — Trạm không bao giờ trả khoá ra ngoài.
// Giới hạn 120 lệnh / phút / khoá → mọi thứ đọc chung phải gom + lưu tạm ở Trạm.
const IP_BASE = 'https://islepilot.eu/api/v1';
async function ipApi(env, method, path, body, idem) {
  if (!env.ISLEPILOT_API_KEY) return { status: 0, data: { error: 'no_key' } };
  const h = { Authorization: 'Bearer ' + env.ISLEPILOT_API_KEY, Accept: 'application/json' };
  if (body !== undefined) h['Content-Type'] = 'application/json';
  if (method !== 'GET') h['Idempotency-Key'] = idem ? String(idem).slice(0, 120) : crypto.randomUUID(); // IslePilot đòi khoá chống gửi trùng cho lệnh ghi
  if (method !== 'GET') { try { const ws = (/^\/players\/(\d{17})\//.exec(path) || [])[1] || (body && /^\d{17}$/.test(String(body.steamId || '')) ? String(body.steamId) : ''); if (ws) { ipGetDrop('/players/' + ws + '/wallet'); RB_ST.delete(ws); if (/\/garage\//.test(path) || (body && /^(mutations|setprime|swap)$/.test(String(body.action || '')))) ipGetDrop('/players/' + ws); } } catch (e) {} }
  // 11/12 (z60): IslePilot giới hạn 120 lần gọi/phút/khoá → gặp 429: lệnh ghi (hồi máu, ăn uống...) chờ rồi gửi lại tối đa 3 lần
  // (cùng khoá chống gửi trùng nên không bị làm 2 lần); đồng thời báo "đang quá tải" để các vòng hỏi đọc (danh sách người chơi,
  // nhật ký sát thương) nghỉ vài giây, nhường lượt cho lệnh.
  for (let i = 0; ; i++) {
    IPSTAT.calls++; if (!IPSTAT.since) IPSTAT.since = Date.now(); // 13/12 tối: Date.now() ở phạm vi ngoài cùng của Worker = 0 → đặt khi gọi lần đầu
    const pk = method + ' ' + String(path).replace(/\?.*$/, '').replace(/\d{5,}/g, '#'); IPSTAT.paths[pk] = (IPSTAT.paths[pk] || 0) + 1; ipSrc(pk); if (Object.keys(IPSTAT.paths).length > 200) IPSTAT.paths = {};
    let r; try { r = await fetch(IP_BASE + path, { method, headers: h, body: body !== undefined ? JSON.stringify(body) : undefined }); } catch (e) {
      // 25/12: mất mạng giữa chừng → gửi lại CÙNG khoá chống gửi trùng (không bị làm 2 lần). Hết lượt thì trả 599 = HỎNG;
      // trước đây trả 0 nên nhiều nơi (chỉ hỏi "status >= 300") tưởng là xong: người mua mất ULTRA mà không có món.
      if (i < (method === 'GET' ? 1 : 3)) { await new Promise((res) => setTimeout(res, 300 * (i + 1))); continue; }
      return { status: 599, data: { error: 'Mất kết nối tới máy chủ, thử lại sau ít giây.' } };
    }
    if (r.status >= 500 && i < 3 && method === 'POST' && /\/currency$/.test(path) && body && body.amount > 0) { try { await r.body?.cancel(); } catch (e) {} await new Promise((res) => setTimeout(res, 500 * (i + 1))); continue; } // 25/12: trả lại / tặng ULTRA mà ví đang lỗi → thử lại, không để người chơi mất tiền
    if (r.status === 429) {
      IPSTAT.r429++; ipC429(); { const pk2 = method + ' ' + String(path).replace(/\?.*$/, '').replace(/\d{5,}/g, '#'); IPSTAT.p429[pk2] = (IPSTAT.p429[pk2] || 0) + 1; }
      const ra = Number(r.headers.get('retry-after')), wait = Math.min(2500, Math.max(700, isFinite(ra) && ra > 0 ? ra * 1000 : 900 * (i + 1)));
      await ipHot(wait + 4000);
      if (method !== 'GET' && i < 3) { try { await r.body?.cancel(); } catch (e) {} await new Promise((res) => setTimeout(res, wait)); continue; }
    }
    let d = null; try { d = await r.json(); } catch (e) {}
    return { status: r.status, data: d };
  }
}
let IP_HOT = 0;
// 13/12 tối: ĐẾM TẢI IslePilot cho /v1/health — số lần gọi / bị chặn (429) của tiến trình này + số lần bị chặn theo từng 10 phút (chung cả vùng)
const IPSTAT = { calls: 0, r429: 0, since: 0, paths: {}, p429: {}, src: {} };
function ipSrc(pk) { try { const F = [...String(new Error().stack || '').matchAll(/at (?:async )?(?:Object\.)?([A-Za-z_$][\w$]*)/g)].map((m) => m[1]).filter((n) => !/^(ipSrc|ipApi|ipGetC|ipFly|flyShare|Object|Promise|async|Map|Array|fetch)$/.test(n)), k = pk + ' < ' + (F.slice(0, 2).join(' < ') || '?'); IPSTAT.src[k] = (IPSTAT.src[k] || 0) + 1; if (Object.keys(IPSTAT.src).length > 200) IPSTAT.src = {}; } catch (e) {} } // 22/12: đếm theo hàm gọi // 13/12 tối: + đếm theo đường dẫn (tìm chỗ gọi IslePilot nhiều nhất)
async function ipC429() {
  try { const k = new Request('https://tram-cache.vnut/ip/c429/' + Math.floor(Date.now() / 600e3)), h = await caches.default.match(k), n = h ? Number(await h.text()) || 0 : 0; await caches.default.put(k, new Response(String(n + 1), { headers: { 'Cache-Control': 'max-age=7200' } })); } catch (e) {}
}
// 13/12 tối: /v1/health — TÌNH TRẠNG TẢI (không có dữ liệu riêng của người chơi). Chủ server nhờ kiểm tra 30 phút/lần. Nhớ 20 giây.
let HL = null;
async function healthNow(env) {
  if (HL && Date.now() - HL.at < 20000) return HL.v;
  const v = { ok: true, at: new Date(Date.now() + 7 * 3600e3).toISOString().slice(11, 19) };
  try {
    const m = await caches.default.match(new Request('https://tram-cache.vnut/ip/hot')), u = m ? Number(m.headers.get('x-until') || 0) : 0, b = Math.floor(Date.now() / 600e3), c = [];
    for (let i = 0; i < 6; i++) { let n = 0; try { const h = await caches.default.match(new Request('https://tram-cache.vnut/ip/c429/' + (b - i))); if (h) n = Number(await h.text()) || 0; } catch (e) {} c.push(n); }
    v.islepilot = { dang_chan: Date.now() < u, chan_moi_10_phut: c, tien_trinh: { goi: IPSTAT.calls, bi_chan: IPSTAT.r429, phut: IPSTAT.since ? Math.round((Date.now() - IPSTAT.since) / 60000) : 0, nhieu_nhat: Object.entries(IPSTAT.paths).sort((a, b) => b[1] - a[1]).slice(0, 12).map((e) => e[0] + ' = ' + e[1] + (IPSTAT.p429[e[0]] ? ' (chặn ' + IPSTAT.p429[e[0]] + ')' : '')), tu_ham: Object.entries(IPSTAT.src).sort((a, b) => b[1] - a[1]).slice(0, 14).map((e) => e[0] + ' = ' + e[1]) } };
  } catch (e) { v.islepilot = { err: String(e && e.message || e).slice(0, 80) }; }
  try { const r = await relayAdm(env, 'GET', '/adm/st', '', 3000), j = r && r.json; v.relay = j && j.ok ? { v: j.v, chay_giay: j.up, app_noi: j.apps, rcon: j.rcon, rcon_tuoi_ms: j.pd_age, nguoi_rcon: j.np, game_chay: j.proc } : { err: r ? r.status : 0 }; } catch (e) { v.relay = { err: String(e && e.message || e).slice(0, 80) }; }
  try { const o = await onlineNow(env); v.online = o && o.n; } catch (e) {}
  try { const f = await relayFeed(env); v.cu_danh_ha_guc = f ? 'tram chuyen tiep VPS' : 'IslePilot'; } catch (e) {} // 13/12 tối: nguồn cú đánh / hạ gục
  try { const u = await env.KV.get('altundo:1312', 'json'); if (u) v.huy_nh2 = { st: u.st, n: (u.done || []).filter((x) => x.ok).length, bo_qua: (u.done || []).filter((x) => !x.ok).length, ma: (u.done || []).map((x) => String(x.code).slice(-4) + (x.ok ? '' : '?')) }; } catch (e) {}
  try { v.chat = ctTinhTrang(env); } catch (e) {}
  HL = { at: Date.now(), v };
  return v;
}
async function ipHot(ms, peer) {
  const u = Date.now() + ms; if (u <= IP_HOT) return; IP_HOT = u;
  try { await caches.default.put(new Request('https://tram-cache.vnut/ip/hot'), new Response('1', { headers: { 'Cache-Control': 'max-age=60', 'x-until': String(u) } })); } catch (e) {}
  if (!peer) hotSend(u);
}
/* 13/12 tối: vnut-tram.pages.dev và vietnamultra.com có bộ nhớ đệm RIÊNG (mỗi tên miền một vùng) → bên này bị IslePilot chặn thì
   báo sang bên kia cùng nghỉ, khỏi hỏi tiếp rồi bị chặn thêm. Gửi tối đa 1 lần / 5 giây, có mã kiểm (chỉ Trạm biết). */
const HOT_PEER = { env: null, ctx: null, host: '', tok: '', sent: 0 };
async function hotTok(env) {
  if (HOT_PEER.tok) return HOT_PEER.tok;
  const k = String((env && (env.ISLEPILOT_API_KEY || env.RCON_PASS)) || ''); if (!k) return '';
  const h = await crypto.subtle.digest('SHA-256', new TextEncoder().encode('vnut-hot|' + k));
  HOT_PEER.tok = [...new Uint8Array(h)].slice(0, 16).map((b) => b.toString(16).padStart(2, '0')).join(''); return HOT_PEER.tok;
}
function hotSend(u) {
  try {
    const env = HOT_PEER.env; if (!env || Date.now() - HOT_PEER.sent < 5000) return; HOT_PEER.sent = Date.now();
    const peer = /pages\.dev$/i.test(HOT_PEER.host) ? 'https://vietnamultra.com' : 'https://vnut-tram.pages.dev';
    const p = hotTok(env).then((t) => t && fetch(peer + '/v1/iphot', { method: 'POST', headers: { 'x-k': t }, body: String(u) })).catch(() => {});
    try { if (HOT_PEER.ctx && HOT_PEER.ctx.waitUntil) HOT_PEER.ctx.waitUntil(p); } catch (e) {}
  } catch (e) {}
}
async function hotRecv(env, req) {
  const t = await hotTok(env); if (!t || req.headers.get('x-k') !== t) return new Response('', { status: 403 });
  const u = Number(await req.text()) || 0, ms = Math.min(120e3, u - Date.now());
  if (ms > 0) await ipHot(ms, true);
  return new Response('', { status: 204 });
}
async function ipIsHot() {
  if (Date.now() < IP_HOT) return true;
  try { const m = await caches.default.match(new Request('https://tram-cache.vnut/ip/hot')); const u = m ? Number(m.headers.get('x-until') || 0) : 0; if (u > IP_HOT) IP_HOT = u; return Date.now() < u; } catch (e) { return false; }
}
// z46: GOM LỆNH HỎI MÁY CHỦ — mỗi câu hỏi riêng của 1 người (Prime, nhật ký, ví, Discord...) được nhớ chung giữa mọi yêu cầu
// (bộ nhớ + cache Cloudflare), nhiều app hỏi cùng lúc chỉ gửi 1 lệnh; máy chủ đang quá tải (429) → trả bản cũ thay vì hỏi tiếp.
const IPC_MEM = new Map(), IPC_FLY = new Map();
// 14/12: GOM LỆNH AN TOÀN giữa các yêu cầu — người đến sau KHÔNG chờ chung promise của người đến trước (workerd: yêu cầu đầu xong / bị huỷ
// trước → người chờ bị treo → lỗi 500, đo được ~0,6% yêu cầu lúc 100 người). Người đến sau tự đợi bằng đồng hồ của mình (60 ms/lần,
// tối đa 8 giây) rồi lấy KẾT QUẢ (dữ liệu thường, không phải promise) người đầu đã lưu; người đầu chết giữa chừng (>15 giây) thì tự hỏi.
const IPC_DONE = new Map();
async function flyShare(key, fn, waitMs) {
  const f = IPC_FLY.get(key);
  if (f && Date.now() - f.t < 15000) {
    const t0 = Date.now(), lim = waitMs || 8000;
    while (IPC_FLY.get(key) === f && Date.now() - t0 < lim) await sleep(30);
    const d = IPC_DONE.get(key);
    if (d && d.at >= f.t) { if (d.err) throw d.err; return d.v; }
  }
  const tok = { t: Date.now() };
  IPC_FLY.set(key, tok);
  try { const v = await fn(); IPC_DONE.set(key, { at: Date.now(), v }); if (IPC_DONE.size > 800) IPC_DONE.delete(IPC_DONE.keys().next().value); return v; }
  catch (e) { IPC_DONE.set(key, { at: Date.now(), err: e }); throw e; }
  finally { if (IPC_FLY.get(key) === tok) IPC_FLY.delete(key); }
}
async function ipGetC(env, path, ttl, stale) {
  const now = Date.now(), ck = new Request('https://tram-cache.vnut/g' + path);
  let old = IPC_MEM.get(path) || null;
  if (old && now - old.at < ttl) return { status: 200, data: old.data, cached: true };
  if (!old) { try { const h = await caches.default.match(ck); if (h) { old = { at: Number(h.headers.get('x-at') || 0), data: await h.json() }; IPC_MEM.set(path, old); if (now - old.at < ttl) return { status: 200, data: old.data, cached: true }; } } catch (e) {} }
  if (old && now - old.at < stale && (await ipIsHot())) return { status: 200, data: old.data, cached: true };
  if (!old && (await ipIsHot())) return { status: 429, data: null }; // 13/12 tối: đang quá tải → không hỏi thêm
  return flyShare(path, async () => {
    {
      const r = await ipApi(env, 'GET', path);
      if (r.status === 200 && r.data) {
        const v = { at: Date.now(), data: r.data }; IPC_MEM.set(path, v); if (IPC_MEM.size > 800) IPC_MEM.delete(IPC_MEM.keys().next().value);
        try { await caches.default.put(ck, new Response(JSON.stringify(r.data), { headers: { 'Cache-Control': 'max-age=' + Math.ceil(stale / 1000), 'x-at': String(v.at), 'content-type': 'application/json' } })); } catch (e) {}
        return r;
      }
      return old && Date.now() - old.at < stale ? { status: 200, data: old.data, cached: true } : r;
    }
  });
}
function ipGetDrop(path) { IPC_MEM.delete(path); try { caches.default.delete(new Request('https://tram-cache.vnut/g' + path)); } catch (e) {} }
async function ipFly(key, fn) { return flyShare(key, fn); } // 14/12: không chờ chung promise giữa các yêu cầu (xem flyShare)
// khoá làm mới chung (chống nhiều yêu cầu cùng hết hạn cùng lúc → mỗi cái gửi 1 lệnh)
async function ipLock(name, ms) {
  const k = new Request('https://tram-cache.vnut/lock/' + name);
  try { const h = await caches.default.match(k); if (h && Date.now() - Number(h.headers.get('x-at') || 0) < ms) return false; await caches.default.put(k, new Response('1', { headers: { 'Cache-Control': 'max-age=60', 'x-at': String(Date.now()) } })); } catch (e) {}
  return true;
}
// 10/12 (z29): KHO KHỦNG LONG qua IslePilot (thay Synstack). Người chơi chỉ đọc / cất / lấy kho CỦA CHÍNH MÌNH (Steam ID trong vé Trạm).
// GET /players/{sid}/garage → { garage: [{ id, name, species, gender, growth(0–1), health, hunger, thirst, stamina, isPrimeElder, mutations, mutationSlots, parkedAt }] }
// 11/12 (z43): TIẾN ĐỘ PRIME của con đang chơi — GET /players/{sid} ("prime quests"). Tự dò cấu trúc, trả 10 điều kiện theo khoá của app.
const IPPR_MAP = [['sanctuary', /sanctuar/i], ['nest_parent', /nest|born|hatch/i], ['nutrients', /diet|nutri/i], ['mass_migration', /mass/i], ['migration', /migrat/i], ['patrol', /patrol/i], ['fertility', /steril|fertil/i], ['no_spasms', /spasm|twitch/i], ['raise_young', /raise|young|offspring|subadult|juvenile.*child|child/i], ['species_bonus', /species|hypsi|troodon|beipi|dryo|deino/i]];
// 11/12 (z43): NHẬT KÝ CHIẾN ĐẤU qua IslePilot — b.m='kf' bảng tin hạ gục (/killfeed, cả server) · b.m='cl' nhật ký sát thương (/combat-log?steamId=, của chính mình)
function ipPick(o, ks) { for (const k of ks) { let v = o; for (const p of k.split('.')) { v = v && typeof v === 'object' ? v[p] : undefined; } if (v !== undefined && v !== null && v !== '') return v; } return null; }
const ipSp = (x) => x == null ? '' : String(typeof x === 'object' ? (x.species || x.name || x.className || '') : x).replace(/^BP_/, '').replace(/_C$/, '');
const ipGr = (x) => { const n = Number(x); return isFinite(n) ? (n <= 1.0001 ? n * 100 : n) : null; };
// 13/12 tối: bảng tin hạ gục dựng từ sổ hạ gục của trạm chuyển tiếp VPS (cùng dạng dòng như bảng tin IslePilot).
// Điểm BANG HỘI vẫn tính từ bảng tin IslePilot nhưng chỉ hỏi 1 lần / phút (chạy nền).
function kfFromRelay(env, rf, ctx) {
  const nm = rf.nm || {}, who = (s) => nm[s] || ['', '', ''];
  const rows = rf.kills.slice(0, 30).map((k) => {
    const a = String(k.a || ''), v = String(k.v || ''), A = who(a), V = who(v), pvp = /^7656119\d{10}$/.test(a);
    return { id: 'r' + String(k.id), at: Math.floor((Number(k.t) || Date.now()) / 1000), cause: pvp ? 'pvp' : 'env', killer_known: pvp,
      victim_name: String(k.vn || V[0] || ''), victim_species: ipSp(k.vs || V[1] || ''), victim_growth: V[2] ? ipGr(V[2]) : null,
      killer_name: pvp ? String(k.kn || A[0] || '') : '', killer_species: pvp ? ipSp(k.ks || A[1] || '') : '', killer_growth: pvp && A[2] ? ipGr(A[2]) : null, reason: '' };
  });
  try { const gp = kfGuildSlow(env); if (gp && ctx && ctx.waitUntil) ctx.waitUntil(gp); } catch (e) {}
  return { ok: true, available: true, now: Math.floor(Date.now() / 1000), poll_seconds: 10, rows, src: 'vps' };
}
// 20/12 (chủ server): BOT DISCORD của Trạm (VNUT Tram) — đăng tin hạ gục vào kênh #killfeed (mỗi vụ 1 tin, kiểu gọn một dòng).
// Chạy nền khi có người gọi /v1/online (app gọi đều đặn) · tối đa 1 lần / 10 giây. Lần chạy đầu chỉ ghi nhận các vụ đang có, không đăng dồn tin cũ.
const DCF = { at: 0, busy: false, ch: null, chAt: 0 };
const dcfEsc = (x) => String(x == null ? '' : x).replace(/([\\*_~`|>#\[\]()])/g, '\\$1').slice(0, 64) || '?';
async function dcfChans(env) {
  if (DCF.ch && Date.now() - DCF.chAt < 600e3) return DCF.ch;
  const r = await dc(env, 'GET', '/guilds/' + MEM_GUILD + '/channels'); if (!r.ok || !Array.isArray(r.j)) return DCF.ch;
  const kf = r.j.filter((x) => (x.type === 0 || x.type === 5) && /killfeed/i.test(String(x.name || ''))).sort((a, b) => a.position - b.position)[0];
  DCF.ch = { kf: kf ? kf.id : '' }; DCF.chAt = Date.now();
  return DCF.ch;
}
async function dcfKill(env, ch) {
  const rf = await relayFeed(env).catch(() => null); if (!rf || !Array.isArray(rf.kills)) return;
  const nm = rf.nm || {};
  let st = null; try { st = await env.KV.get('dcf:kf', 'json'); } catch (e) {}
  const ids = new Set((st && st.ids) || []);
  const all = rf.kills.filter((k) => k && k.id != null).map((k) => Object.assign({}, k, { id: String(k.id) }));
  const fresh = st ? all.filter((k) => !ids.has(k.id) && (Number(k.t) || 0) > (Number(st.t) || 0) - 120e3).sort((a, b) => (Number(a.t) || 0) - (Number(b.t) || 0)) : [];
  if (st && !fresh.length) return;
  if (!st) { await env.KV.put('dcf:kf', JSON.stringify({ ids: all.map((k) => k.id).slice(-400), t: Math.max(0, ...all.map((k) => Number(k.t) || 0)) })); return; } // lần đầu: chỉ ghi nhận
  // 20/12 (chủ server chọn kiểu 2 — gọn một dòng): "⚔️ **A** (Tyrannosaurus 88%) đã hạ **B** (Triceratops 64%)"
  const who = (n, sp, g0) => { const g = ipGr(g0); return '**' + n + '** (' + sp + (g == null ? '' : ' ' + Math.round(g) + '%') + ')'; };
  const emb = (k) => {
    const a = String(k.a || ''), v = String(k.v || ''), A = nm[a] || [], V = nm[v] || [], pvp = /^7656119\d{10}$/.test(a);
    const vn = dcfEsc(k.vn || V[0]), vs = ipSp(k.vs || V[1] || '') || 'Khủng long', kn = dcfEsc(k.kn || A[0]), ks = ipSp(k.ks || A[1] || '') || 'Khủng long';
    return { color: pvp ? 0xe74c3c : 0x7f8c8d, description: pvp ? '⚔️ ' + who(kn, ks, A[2]) + ' đã hạ ' + who(vn, vs, V[2]) : '💀 ' + who(vn, vs, V[2]) + ' đã chết' };
  };
  // 20/12 (chủ server): MỖI VỤ HẠ GỤC LÀ 1 TIN RIÊNG — đăng lần lượt, cách nhau ~1,2 giây (Discord cho 5 tin / 5 giây mỗi kênh); tối đa 6 tin / lượt, còn lại lượt sau đăng tiếp
  const ids2 = (st.ids || []).slice(); let t2 = Number(st.t) || 0, n = 0;
  for (const k of fresh) {
    if (n >= 6) break;
    if (n) await new Promise((res) => setTimeout(res, 1200));
    const r = await dcPost(env, '/channels/' + ch + '/messages', { embeds: [emb(k)], allowed_mentions: { parse: [] } });
    if (r.st === 429) break; // bị giới hạn → lượt sau đăng tiếp từ vụ này
    ids2.push(k.id); t2 = Math.max(t2, Number(k.t) || 0); n++;
    if (!r.ok) { DCF.chAt = 0; console.log('dcf killfeed', r.st, JSON.stringify(r.j || '').slice(0, 200)); if (r.st === 403 || r.st === 404) break; }
  }
  if (n) await env.KV.put('dcf:kf', JSON.stringify({ ids: ids2.slice(-400), t: t2 }));
}
async function dcFeedBg(env) {
  if (!env.DISCORD_BOT_TOKEN || !env.KV || DCF.busy || Date.now() - DCF.at < 10e3) return;
  DCF.at = Date.now(); DCF.busy = true;
  try {
    if (!(await ipLock('dcfeed', 9000))) return;
    try { await tkPanel(env); } catch (e) { console.log('ticket panel err', String(e).slice(0, 120)); }
    try { await ecPost(env); } catch (e) { console.log('english chat err', String(e).slice(0, 120)); }
    try { await lwPost(env); } catch (e) { console.log('link web err', String(e).slice(0, 120)); }
    const ch = await dcfChans(env); if (!ch) return;
    if (ch.kf) { try { await dcfKill(env, ch.kf); } catch (e) { console.log('dcf kill err', String(e).slice(0, 120)); } }
  } finally { DCF.busy = false; }
}
let KFG_AT = 0;
async function kfGuildSlow(env) {
  if (!env.DB || Date.now() - KFG_AT < 60000) return;
  KFG_AT = Date.now();
  if ((await ipIsHot()) || !(await ipLock('kfguild', 55000))) return;
  const r = await ipApi(env, 'GET', '/killfeed'); if (r.status !== 200 || !r.data) return;
  const a = Array.isArray(r.data) ? r.data : (r.data.kills || r.data.killfeed || r.data.items || r.data.data || r.data.rows || []);
  await gdKills(env, a);
}
// 13/12 tối: nhật ký sát thương của 1 người từ sổ cú đánh của trạm chuyển tiếp VPS (nhớ 10 giây mỗi người)
async function clFromRelay(env, sid) {
  if (!env.RCON_PASS || Date.now() - RFEED_DOWN < 30000) return null;
  const ck = new Request('https://tram-cache.vnut/relay/cl/' + sid), c = caches.default;
  try { const h = await c.match(ck); if (h) { const j = await h.json(); if (Date.now() - j.at < 10000) return j.v; } } catch (e) {}
  let r; try { r = await relayAdm(env, 'GET', '/adm/feed?sid=' + sid, '', 3000); } catch (e) { RFEED_DOWN = Date.now(); return null; }
  const j = r && r.json; if (!j || !j.ok || !Array.isArray(j.mine)) { RFEED_DOWN = Date.now(); return null; }
  const now = Date.now(), sk = now - (Number(j.now) || now), nm = j.nm || {};
  const events = j.mine.slice(0, 30).map((h) => {
    const dealt = String(h.a || '') === sid, o = dealt ? String(h.v || '') : String(h.a || ''), O = nm[o] || ['', '', ''];
    return { dir: dealt ? 'dealt' : 'taken', amount: Number(h.d) || 0, fatal: !!h.k, ts: Math.floor(((Number(h.t) || now - sk) + sk) / 1000), hp_after: null, hp_max: null, kind: null,
      other: { name: String(O[0] || ''), species: ipSp(O[1] || ''), growth: O[2] ? ipGr(O[2]) : null } };
  });
  const v = { ok: true, server_now: Math.floor(now / 1000), events, src: 'vps' };
  try { await c.put(ck, new Response(JSON.stringify({ at: now, v }), { headers: { 'Cache-Control': 'max-age=60', 'content-type': 'application/json' } })); } catch (e) {}
  return v;
}
async function ipCombat(env, pl, b, ctx) {
  const sid = String(pl.s), m = String((b && b.m) || 'kf');
  const wait = throttle('ipcb:' + m + ':' + sid, m === 'kf' ? 8e3 : 5e3); if (wait) return [{ ok: false, code: 'too_soon', retry_in: wait }, 429];
  if (m === 'kf') {
    { const rf = await relayFeed(env).catch(() => null); if (rf && Array.isArray(rf.kills)) return [kfFromRelay(env, rf, ctx), 200]; } // 13/12 tối: bảng tin hạ gục từ VPS
    const ck = new Request('https://tram-cache.vnut/ip/kf'), c = caches.default;
    let kold = null; try { const hit = await c.match(ck); if (hit) { const j = await hit.json(); if (Date.now() - j.at < 10000) return [j.v, 200]; if (Date.now() - j.at < 120000) kold = j.v; } } catch (e) {} // 13/12 tối: 10 giây (trước 8)
    if (kold && ((await ipIsHot()) || !(await ipLock('kf', 3000)))) return [kold, 200]; // z46
    const r = await ipFly('kf', () => ipApi(env, 'GET', '/killfeed'));
    if ((r.status !== 200 || !r.data) && kold) return [kold, 200];
    if (r.status !== 200 || !r.data) return [{ ok: false, message: 'Máy chủ ' + r.status }, 502];
    const a = Array.isArray(r.data) ? r.data : (r.data.kills || r.data.killfeed || r.data.items || r.data.data || r.data.rows || []);
    const rows = (Array.isArray(a) ? a : []).slice(0, 30).map((k) => {
      const kid = ipPick(k, ['killerSteamId', 'killer.steamId', 'attackerSteamId', 'killer_steam_id']);
      const kn = ipPick(k, ['killerName', 'killer.name', 'killer.displayName', 'attackerName']);
      const env_ = !kid && !kn;
      // 11/12: IslePilot ghi giờ ở "emittedAt" — trước đây không đọc được → lấy giờ hiện tại → lượt hạ gục cũ (vd tối qua) bị coi là MỚI, hiện lại popup.
      // Không rõ giờ → 0 (app không bao giờ hiện popup cho lượt đó).
      const tRaw = ipPick(k, ['emittedAt', 'at', 'createdAt', 'killedAt', 'time', 'timestamp']), tNum = Number(tRaw);
      const tMs = typeof tRaw === 'number' || (tRaw && /^\d{9,13}$/.test(String(tRaw))) ? (tNum < 1e12 ? tNum * 1000 : tNum) : Date.parse(String(tRaw || ''));
      return { id: k.id != null ? String(k.id).slice(0, 40) : '', at: isFinite(tMs) && tMs > 0 ? Math.floor(tMs / 1000) : 0, cause: env_ ? 'env' : 'pvp', killer_known: !env_,
        victim_name: String(ipPick(k, ['victimName', 'victim.name', 'victim.displayName']) || ''), victim_species: ipSp(ipPick(k, ['victimSpecies', 'victim.species', 'victimClass', 'victim.dino', 'victimDino'])), victim_growth: ipGr(ipPick(k, ['victimGrowth', 'victim.growth'])),
        killer_name: String(kn || ''), killer_species: ipSp(ipPick(k, ['killerSpecies', 'killer.species', 'killerClass', 'killer.dino', 'killerDino'])), killer_growth: ipGr(ipPick(k, ['killerGrowth', 'killer.growth'])),
        reason: String(ipPick(k, ['cause', 'reason', 'type', 'deathType']) || '') };
    });
    const v = { ok: true, available: true, now: Math.floor(Date.now() / 1000), poll_seconds: 10, rows, raw: a && a[0] ? JSON.stringify(a[0]).slice(0, 500) : '' };
    try { if (env.DB) { const gp = gdKills(env, a); if (ctx && ctx.waitUntil && gp) ctx.waitUntil(gp); } } catch (e) {} // 12/12: điểm BANG HỘI từ chính bảng tin này (không hỏi thêm máy chủ)
    try { await c.put(ck, new Response(JSON.stringify({ at: Date.now(), v }), { headers: { 'Cache-Control': 'max-age=60', 'content-type': 'application/json' } })); } catch (e) {}
    return [v, 200];
  }
  { const v = await clFromRelay(env, sid).catch(() => null); if (v) return [v, 200]; } // 13/12 tối: nhật ký sát thương từ VPS
  const r = await ipGetC(env, '/combat-log?steamId=' + sid, 30e3, 300e3); // z46: nhớ 30 giây
  if (r.status !== 200 || !r.data) return [{ ok: false, message: 'Máy chủ ' + r.status }, 502];
  const hs = Array.isArray(r.data.hits) ? r.data.hits : (Array.isArray(r.data) ? r.data : []);
  const day = Date.now() - 86400e3;
  const events = hs.filter((h) => (Date.parse(h.at) || 0) > day).slice(0, 30).map((h) => {
    const dealt = String(h.attackerSteamId || '') === sid, w = dealt ? 'victim' : 'attacker';
    return { dir: dealt ? 'dealt' : 'taken', amount: Number(h.damage) || 0, fatal: !!h.killed, ts: Math.floor((Date.parse(h.at) || Date.now()) / 1000),
      hp_after: ipPick(h, ['victimHealthAfter', 'victimHealth', 'healthAfter', 'victim.health']), hp_max: ipPick(h, ['victimMaxHealth', 'victimHealthMax', 'maxHealth', 'victim.maxHealth']),
      kind: ipPick(h, ['attack', 'attackType', 'damageType', 'type', 'kind']),
      other: { name: ipPick(h, [w + 'Name', w + '.name']) || '', species: ipSp(ipPick(h, [w + 'Species', w + '.species', w + 'Class', w + 'Dino'])), growth: ipGr(ipPick(h, [w + 'Growth', w + '.growth'])) } };
  });
  return [{ ok: true, server_now: Math.floor(Date.now() / 1000), events, raw: hs[0] ? JSON.stringify(hs[0]).slice(0, 500) : '' }, 200];
}
async function ipPrime(env, pl) {
  const sid = String(pl.s);
  const wait = throttle('ippr:' + sid, 20e3); if (wait) return [{ ok: false, code: 'too_soon', retry_in: wait }, 429];
  const r = await ipGetC(env, '/players/' + sid, 120e3, 3600e3); // z46: tiến độ Prime đổi chậm → nhớ · 14/12: 2 phút (đổi con thì app thấy dữ liệu con mới sớm)
  if (r.status !== 200 || !r.data) return [{ ok: false, message: 'Máy chủ ' + r.status }, 502];
  let found = null, path = '';
  const walk = (o, pth, dep) => { if (found || !o || typeof o !== 'object' || dep > 5) return; for (const k of Object.keys(o)) { if (/prime|quest/i.test(k) && o[k] && typeof o[k] === 'object') { found = o[k]; path = pth + '.' + k; return; } walk(o[k], pth + '.' + k, dep + 1); } };
  walk(r.data, '', 0);
  const raw = found ? JSON.stringify(found).slice(0, 1500) : JSON.stringify(Object.keys(r.data.data || r.data)).slice(0, 400);
  let list = [];
  if (found) { const a = Array.isArray(found) ? found : (found.quests || found.conditions || found.items || found.tasks || found); list = Array.isArray(a) ? a : Object.keys(a).map((k) => (a[k] && typeof a[k] === 'object') ? Object.assign({ _k: k }, a[k]) : { _k: k, done: a[k] }); }
  const conds = []; let score = 0, blocked = null;
  for (const it of list) {
    if (!it || typeof it !== 'object') continue;
    const nm = String(it.key || it.id || it.name || it.title || it.type || it.quest || it._k || '');
    const m = IPPR_MAP.find((x) => x[1].test(nm)); if (!m || conds.find((c) => c.key === m[0])) continue;
    const st = it.state || it.status;
    const done = it.done === true || it.completed === true || it.met === true || it.complete === true || /^(met|done|complete|completed)$/i.test(String(st || ''));
    // 14/12 (chủ server): "Never be Infertile / Never get spasms" CHƯA ĐẠT ≠ đang vô sinh. Chỉ coi là HỎNG khi IslePilot báo
    // blockedInfertile / blockedSpasms (hoặc mục đó bị khoá / thất bại) → state 'failed'; còn lại 'unmet' như các mục khác.
    const bad = it.blocked === true || it.failed === true || /block|fail/i.test(String(st || '')) || (m[0] === 'fertility' && found.blockedInfertile === true) || (m[0] === 'no_spasms' && found.blockedSpasms === true);
    if (bad && !blocked) blocked = m[0];
    if (done) score++;
    conds.push({ key: m[0], state: done ? 'met' : bad ? 'failed' : 'unmet', count: it.progress ?? it.count ?? null, cap: it.goal ?? it.target ?? it.cap ?? null });
  }
  const D = r.data && typeof r.data === 'object' ? (r.data.player && typeof r.data.player === 'object' ? r.data.player : r.data) : {}; // con đang chơi lúc đọc (app so với con hiện tại — đổi con thì bỏ dữ liệu cũ)
  return [{ ok: true, path, conds, score, blocked, sp: String(D.species || ''), g: Number(D.growth), at: Date.now(), raw }, 200];
}
// z41: kho đọc nhiều (mọi app hỏi liên tục) → nhớ 8 giây; máy chủ báo quá tải (429) / lỗi → trả bản đọc được gần nhất thay vì "KHO ĐANG TẮT"
const GAR_MEM = new Map();
const garKey = (sid) => new Request('https://tram-cache.vnut/gar/' + sid);
async function garGet(sid) {
  const m = GAR_MEM.get(sid); if (m) return m;
  try { const c = await caches.default.match(garKey(sid)); if (c) { const v = { at: Number(c.headers.get('x-at') || 0), res: await c.json() }; GAR_MEM.set(sid, v); return v; } } catch (e) {}
  return null;
}
async function garPut(sid, res) {
  const v = { at: Date.now(), res }; GAR_MEM.set(sid, v); if (GAR_MEM.size > 500) GAR_MEM.delete(GAR_MEM.keys().next().value);
  try { await caches.default.put(garKey(sid), new Response(JSON.stringify(res), { headers: { 'Cache-Control': 'max-age=86400', 'x-at': String(v.at) } })); } catch (e) {}
}
async function garDrop(sid) { // z46: vừa cất / lấy / nhận quà → 2 phút tới đọc kho mới liên tục (app đang chờ thấy thay đổi)
  let base = ''; try { const o = await garGet(sid); base = o ? garIds(o.res) : ''; } catch (e) {} // 13/12 tối: nhớ kho TRƯỚC khi cất/lấy để biết lúc nào đã đổi
  GAR_MEM.delete(sid); GAR_FAST.set(sid, Date.now() + GAR_FAST_MS); GAR_PRE.set(sid, base); RB_ST.delete(sid);
  try { await caches.default.delete(garKey(sid)); await caches.default.put(new Request('https://tram-cache.vnut/garfast/' + sid), new Response('1', { headers: { 'Cache-Control': 'max-age=120', 'x-at': String(Date.now() + GAR_FAST_MS), 'x-b': base.slice(0, 3000) } })); } catch (e) {}
}
const GAR_FAST = new Map(), GAR_PRE = new Map(), GAR_FAST_MS = 40e3; // 22/12: 40 giây (trước 2 phút)
async function garTtl(sid) {
  let u = GAR_FAST.get(sid) || 0;
  if (!u) { try { const h = await caches.default.match(new Request('https://tram-cache.vnut/garfast/' + sid)); u = h ? Number(h.headers.get('x-at') || 0) : 0; GAR_FAST.set(sid, u || 1); if (h && h.headers.has('x-b')) GAR_PRE.set(sid, h.headers.get('x-b') || ''); } catch (e) {} }
  return Date.now() < u ? 5e3 : 45e3; // 13/12 tối: sau cất/lấy giữ 5 giây (trước 2 giây) — đỡ quá 120 lần/phút
}
async function garFastEnd(sid) { // 13/12 tối: kho đã thay đổi → thôi đọc dày, về 45 giây
  GAR_FAST.set(sid, 1);
  try { await caches.default.delete(new Request('https://tram-cache.vnut/garfast/' + sid)); } catch (e) {}
}
const garIds = (r) => (r && Array.isArray(r.slots) ? r.slots.map((x) => String((x && (x.dino_id || x.id)) || '') + ':' + String((x && (x.growth_percent || x.growth)) || '')).sort().join(',') : '');
// 12/12: số chỗ gara do IslePilot TỰ giới hạn theo vai trò Discord (cài trong IslePilot → Garage → Limits):
// mặc định 3 · Gói Garage 2 → 5 · Gói Garage 7 → 10 · Gói Garage 17 → 20 · Gói Cao Cấp → 12 (app ghi "Gara chứa tổng 12 khủng long").
// Trạm KHÔNG chặn cất kho — chỉ tính lại đúng con số đó để app hiện "số slot của bạn", cùng cách IslePilot tính:
// lấy vai trò của tài khoản Discord ĐÃ LIÊN KẾT trên IslePilot (chưa liên kết → 3). Không tính được → không gửi số (app chỉ hiện số con).
const GAR_BASE = 3, GAR_ROLE_CAP = { g2: 5, g7: 10, g17: 20, vip: 12 };
// 22/12 (chủ server): clan CRK được 15 slot miễn phí 30 ngày đầu (vai trò clan đã đặt 15 trong IslePilot → Garage → Limits)
const GAR_CLAN = [{ tag: 'CRK', cap: 15, until: Date.parse('2027-01-22T00:00:00+07:00') }];
const GAR_ROLE = new Map();
async function garCap(env, sid) {
  try {
    if (!env.ISLEPILOT_API_KEY || !env.DISCORD_BOT_TOKEN) return 0;
    const uid = await ipDiscordOf(env, sid);
    let c = GAR_ROLE.get(sid);
    if (!c || c.uid !== uid || Date.now() - c.at > 300e3) { // nhớ 5 phút mỗi người (đổi Discord thì tính lại ngay)
      let rc = 0;
      if (/^\d{15,21}$/.test(uid)) {
        const M = memCfg(env); await memRoles(env, M); await garStackLoad(env);
        const r = await dc(env, 'GET', '/guilds/' + M.guild + '/members/' + uid);
        if (!r.ok && r.st !== 404) return 0; // Discord lỗi tạm thời → không đoán
        const have = r.ok && r.j && Array.isArray(r.j.roles) ? r.j.roles : [];
        for (const pk of M.pkgs) if (pk.role && GAR_ROLE_CAP[pk.k] && have.includes(String(pk.role))) rc = Math.max(rc, GAR_ROLE_CAP[pk.k]);
        for (const id in GAR_ROLE_EXTRA) if (have.includes(id)) rc = Math.max(rc, GAR_ROLE_EXTRA[id]);
        for (const x of GAR_CLAN) if (Date.now() < x.until) { try { const db = await gdDb(env), g = await db.prepare("SELECT role FROM gd_g WHERE dead = 0 AND tag = ? AND role <> ''").bind(x.tag).first(); if (g && have.includes(String(g.role))) rc = Math.max(rc, x.cap); } catch (e) {} }
      }
      c = { at: Date.now(), uid, cap: Math.max(GAR_BASE, rc) }; if (GAR_ROLE.size > 5000) GAR_ROLE.clear(); GAR_ROLE.set(sid, c);
    }
    return c.cap;
  } catch (e) { return 0; }
}
// 12/12: BATTLE PASS trong app (tab NHIỆM VỤ → BATTLE PASS) — đọc mùa đang chạy + tiến độ người chơi từ IslePilot, nhận thưởng từng cấp.
// Mùa giải giữ trong bộ nhớ 10 phút (giống nhau cho mọi người); tiến độ chỉ hỏi khi người chơi mở mục / bấm NHẬN.
let BP_SEASON = { at: 0, v: null };
const bpArr = (...xs) => { for (const x of xs) if (Array.isArray(x)) return x; return null; };
function bpLbl(r) {
  if (r == null || r === false) return '';
  if (Array.isArray(r)) return r.map(bpLbl).filter(Boolean).join(' + ');
  if (typeof r !== 'object') return String(r).slice(0, 40);
  { const inner = bpArr(r.cells, r.items, r.rewards, r.list); if (inner) return bpLbl(inner); }
  if (r.label || r.name || r.title) { const t = String(r.label || r.name || r.title); return (r.amount && !/\d/.test(t) ? r.amount + ' ' : '') + t.slice(0, 40); }
  const typ = String(r.type || r.kind || '').toLowerCase(), amt = Number(r.amount ?? r.qty ?? r.count ?? r.value);
  if (/dino|species/.test(typ) || r.species) return String(r.species || 'Khủng long') + (r.growth ? ' ' + Math.round(r.growth <= 1 ? r.growth * 100 : r.growth) + '%' : '');
  if (isFinite(amt)) return amt + ' ' + String(r.currencyName || r.currency || (/token/.test(typ) ? 'token' : /case/.test(typ) ? 'rương' : 'Ultra'));
  return typ || '';
}
function bpRew(it, k) { if (!it) return ''; const x = it[k] ?? it[k + 'Reward'] ?? it[k + 'Rewards'] ?? (it.rewards && it.rewards[k]); return bpLbl(x); }
async function bpSeason(env) {
  if (BP_SEASON.v && Date.now() - BP_SEASON.at < 600e3) return BP_SEASON.v;
  const r = await ipApi(env, 'GET', '/battlepass');
  if (r.status === 200 && r.data) {
    const d = r.data.season || r.data.data || r.data; BP_SEASON = { at: Date.now(), v: { raw: r.data, d } };
    // chẩn đoán: giữ 1 bản dữ liệu gốc (cắt ngắn) để chỉnh cách đọc nếu IslePilot trả kiểu khác — ghi tối đa 1 lần / giờ
    try { if (env.KV && !(await env.KV.get('bp_raw_at'))) { await env.KV.put('bp_raw', JSON.stringify(r.data).slice(0, 6000), { expirationTtl: 7 * 86400 }); await env.KV.put('bp_raw_at', '1', { expirationTtl: 3600 }); } } catch (e) {}
  }
  return BP_SEASON.v;
}
async function bpApi(env, pl, b) {
  if (!env.ISLEPILOT_API_KEY) return [{ ok: false, message: 'Battle Pass đang tạm đóng.' }, 503];
  const sid = String(pl.s), op = String((b && b.op) || 'state');
  if (op === 'claim') {
    const lv = Math.round(Number(b.level)), tr = b.track === 'premium' ? 'premium' : 'free';
    if (!(lv >= 1 && lv <= 1000)) return [{ ok: false, message: 'Cấp không hợp lệ.' }, 400];
    const w = throttle('bpc:' + sid, 1500); if (w) return [{ ok: false, message: 'Chờ ' + w + ' giây rồi bấm lại.' }, 429];
    const r = await ipApi(env, 'POST', '/players/' + sid + '/battlepass/claim', { level: lv, track: tr }, 'vnbp:' + sid + ':' + lv + ':' + tr);
    const ok = r.status >= 200 && r.status < 300 && !(r.data && (r.data.ok === false || r.data.error));
    if (!ok) return [{ ok: false, message: 'Chưa nhận được — ' + ipErr(r) }, 200];
    if (tr === 'premium' && G88_LVS.includes(lv)) { try { const S0 = await bpSeason(env), sk = String((S0 && S0.d && (S0.d.id || S0.d.name)) || ''); b.g88 = await g88Grant(env, sid, 'bp:' + sk + ':' + lv); } catch (e) {} } // 13/12: tặng THẺ LỚN 88%
  }
  const S = await bpSeason(env); if (!S) return [{ ok: false, message: 'Chưa đọc được Battle Pass — thử lại sau ít phút.' }, 502];
  const raw = S.raw || {}, d = S.d || {}, L = bpArr(raw.levels, d.levels, d.rewards, d.track, d.tiers, d.levelRewards, raw.rewards) || [];
  if (raw.enabled === false) return [{ ok: false, message: 'Battle Pass đang tắt.' }, 200];
  const rows = L.slice(0, 200).map((it, i) => ({ l: Number(it && (it.level ?? it.lvl ?? it.index)) || i + 1, f: bpRew(it, 'free'), p: bpRew(it, 'premium'), x: Number(it && it.xpRequired) || 0 }));
  const nLv = (typeof d.levels === 'number' ? d.levels : 0) || Number(d.levelCount ?? d.levels_count ?? d.maxLevel ?? (Array.isArray(d.levels) ? d.levels.length : 0)) || rows.length;
  const m = await ipApi(env, 'GET', '/players/' + sid + '/battlepass');
  if (sid === KT_OWNER && env.KV && m.data) { try { await env.KV.put('bp_raw_me', JSON.stringify(m.data).slice(0, 4000), { expirationTtl: 7 * 86400 }); } catch (e) {} } // chủ server: giữ tiến độ gốc để chỉnh cách đọc
  const P = (m.status === 200 && m.data) ? (m.data.pass || m.data.progress || m.data.data || m.data) : {};
  const cl = bpArr(P.claimed, P.claims, P.claimedLevels) || [], cf = [], cp = [];
  for (const c of cl) { if (c && typeof c === 'object') { const lv = Number(c.level ?? c.lvl); if (String(c.track || c.type || '').toLowerCase().startsWith('prem')) cp.push(lv); else cf.push(lv); } else if (typeof c === 'string' && c.includes(':')) { const [a, t] = c.split(':'); (t.startsWith('prem') ? cp : cf).push(Number(a)); } else if (isFinite(Number(c))) cf.push(Number(c)); }
  for (const x of bpArr(P.claimedFreeLevels, P.claimedFree, P.freeClaimed) || []) cf.push(Number(x)); for (const x of bpArr(P.claimedPremiumLevels, P.claimedPremium, P.premiumClaimed) || []) cp.push(Number(x));
  const lvl = Number(P.level ?? P.lvl ?? 0) || 0, per = Number(d.xpPerLevel ?? d.xp_per_level ?? 1000) || 1000;
  const tot = Number(P.bpXp ?? P.totalXp ?? P.xp ?? 0) || 0, base = lvl > 0 ? ((rows[lvl - 1] && rows[lvl - 1].x) || lvl * per) : 0, next = (rows[lvl] && rows[lvl].x) || base + per;
  const xp = Math.max(0, tot - base), need = Math.max(1, next - base);
  const prem = !!(P.premium === true || P.hasPremium || (P.premium && typeof P.premium === 'object' && P.premium.active !== false) || P.premiumSource);
  const out = { ok: true, season: { name: String(d.name || d.title || 'Battle Pass'), ends: d.endsAt || d.ends || d.endDate || null, n: nLv, xh: Number(d.xpPerHourPlaytime) || 0, xk: Number(d.xpPerPlayerKill) || 0, xa: Number(d.xpPerAiKill) || 0 }, rows: rows.map((r) => ({ l: r.l, f: r.f, p: r.p })), me: { lvl, xp, need, prem, cf, cp } };
  out.g88lv = G88_LVS; try { out.g88 = await g88Count(env, sid); } catch (e) {}
  if (op === 'claim') out.message = 'Đã nhận thưởng cấp ' + Math.round(Number(b.level)) + '.' + (b.g88 ? ' Tặng thêm 1 THẺ LỚN 88% — dùng ở tab THÔNG TIN KHỦNG LONG.' : '');
  if (sid === KT_OWNER && b && b.raw) out.raw = { s: JSON.stringify(S.raw).slice(0, 2500), m: JSON.stringify(m.data).slice(0, 1500) }; // chủ server xem dữ liệu gốc để chỉnh
  return [out, 200];
}
// ===== 13/12: THẺ LỚN 88% — nhận hàng Premium ở cấp 15, 25, 35, 45 (chủ server chọn) trong Battle Pass → Trạm tặng 1 thẻ (mỗi cấp mỗi mùa 1 lần).
// Dùng ở tab Thông tin: chọn 4 đột biến trước → Trạm đưa con đang chơi lên 88% (kiểm lại), được mới ghi đột biến và trừ thẻ.
const G88_LVS = [15, 25, 35, 45], G88_PCT = 88;
// 13/12: Gói Cao Cấp — mỗi ngày tự có 1 THẺ LỚN 88% (không cộng dồn qua ngày); dùng thẻ ngày trước, hết mới trừ thẻ Battle Pass
async function g88Daily(env, sid) { try { if (!(await dgIsVip(env, sid))) return 0; return (await env.KV.get('g88d:' + sid + ':' + dayKey())) ? 0 : 1; } catch (e) { return 0; } }
async function g88Count(env, sid) { if (sid === KT_OWNER) return 99; let n = 0; try { n = Number(await env.KV.get('g88:' + sid)) || 0; } catch (e) {} return n + (await g88Daily(env, sid)); }
async function g88Grant(env, sid, key) {
  if (!env.KV) return false;
  const dk = 'g88c:' + sid + ':' + key; if (await env.KV.get(dk)) return false;
  await env.KV.put(dk, '1', { expirationTtl: 400 * 86400 });
  await env.KV.put('g88:' + sid, String((Number(await env.KV.get('g88:' + sid)) || 0) + 1));
  return true;
}
async function ipG88(env, pl, b) {
  const sid = String(pl.s), own = sid === KT_OWNER;
  const n = await g88Count(env, sid);
  const vip = own || (await dgIsVip(env, sid)), P = G88_PCT;
  if (b && b.n) return [{ ok: true, n }, 200]; // app hỏi số thẻ (chỉ đọc KV)
  const L = await ipLiveDino(env, sid, true);
  if (b && b.peek) {
    let cur = null;
    try { const r0 = await ipGetC(env, '/players/' + sid, 30e3, 300e3), P0 = r0.data && (r0.data.data || r0.data.player || r0.data), ms = P0 && ((P0.dino && P0.dino.mutationSlots) || P0.mutationSlots); if (ms && Array.isArray(ms.active)) cur = ms.active.slice(0, 4).map((x) => { const t = String(x || '').trim(); return t && !/^none$/i.test(t) ? t : ''; }); } catch (e) {}
    return [{ ok: true, n, vip: !!vip, species: L ? L.species : '', growth: L ? L.growth : null, cur: cur || ['', '', '', ''] }, 200];
  }
  if (!n) return [{ ok: false, code: 'none', message: 'Bạn chưa có THẺ LỚN 88% — nhận ở hàng Premium cấp ' + G88_LVS.join(', ') + ' của Battle Pass.' }, 200];
  if (!L || !isFinite(L.growth)) return [{ ok: false, code: 'no_dino', message: 'Chưa thấy khủng long đang chơi — vào game với khủng long còn sống rồi thử lại.' }, 200];
  if (!(L.growth > 50)) return [{ ok: false, code: 'under50', message: 'THẺ LỚN 88% chỉ dùng được khi khủng long trên 50% (con đang chơi ' + Math.round(L.growth) + '%).' }, 200]; // 19/12 22:21 (chủ server)
  if (L.growth >= P - 0.5) return [{ ok: false, code: 'over', message: 'Khủng long đang chơi đã ' + Math.round(L.growth) + '% — thẻ chỉ dùng cho con dưới ' + P + '%.' }, 200];
  const raw = Array.isArray(b && b.muts) ? b.muts.slice(0, 4).map((x) => String(x || '').trim()) : [];
  while (raw.length < 4) raw.push('');
  if (raw.some((x) => x && !/^[A-Za-z][A-Za-z '\-]{1,39}$/.test(x))) return [{ ok: false, message: 'Tên đột biến không hợp lệ.' }, 400];
  const k = (x) => String(x || '').toLowerCase().replace(/[^a-z]/g, ''), seen = {};
  for (const x of raw) { if (!x) continue; if (seen[k(x)]) return [{ ok: false, message: 'Một đột biến bị chọn 2 lần.' }, 400]; seen[k(x)] = 1; }
  const w = throttle('g88:' + sid, 20e3); if (w) return [{ ok: false, code: 'too_soon', retry_in: w, message: 'Thử lại sau ' + w + ' giây.' }, 429];
  const r = await relayGrow(env, sid, P), gOk = !!r.ok;
  if (!gOk) { last.delete('g88:' + sid); return [{ ok: false, code: 'grow_fail', message: 'Máy chủ chưa đưa được lên ' + P + '% — thẻ vẫn còn, thử lại sau.' + (own ? ' [chủ server: ' + String(r.message || '').slice(0, 120) + ']' : '') }, 200]; }
  if (!own) { if (await g88Daily(env, sid)) await env.KV.put('g88d:' + sid + ':' + dayKey(), '1', { expirationTtl: 2 * 86400 }); else await env.KV.put('g88:' + sid, String(Math.max(0, (Number(await env.KV.get('g88:' + sid)) || 0) - 1))); }
  let mOk = true, mMsg = '';
  if (raw.some(Boolean)) {
    let cur = null;
    try { const r0 = await ipApi(env, 'GET', '/players/' + sid), P0 = r0.data && (r0.data.data || r0.data.player || r0.data), ms = P0 && ((P0.dino && P0.dino.mutationSlots) || P0.mutationSlots); if (ms && Array.isArray(ms.active)) cur = ms.active.slice(0, 4).map((x) => { const t = String(x || '').trim(); return t && !/^none$/i.test(t) ? t : ''; }); } catch (e) {}
    while (cur && cur.length < 4) cur.push('');
    const out = (cur || ['', '', '', '']).map((x, i) => raw[i] || x);
    const rm = await ipApi(env, 'POST', '/commands', { action: 'mutations', steamId: sid, active: out.map((x) => x || 'None') });
    mOk = rm.status >= 200 && rm.status < 300 && !(rm.data && rm.data.error); if (!mOk) mMsg = ipErr(rm);
  }
  await paidAdd(env, sid, { k: 'g88', w: 'dùng THẺ LỚN 88%: ' + L.species + ' ' + Math.round(L.growth) + '% → ' + P + '%' + (raw.some(Boolean) ? ' + đột biến ' + raw.filter(Boolean).join(', ') : ''), f: 0 });
  return [{ ok: true, n: own ? 99 : Math.max(0, n - 1), message: 'Đã đưa ' + L.species + ' lên ' + P + '%' + (raw.some(Boolean) ? (mOk ? ' và ghi đột biến đã chọn.' : ' — chưa ghi được đột biến (' + mMsg + ').') : '.') }, 200];
}
// ===== 15/12 01:31 (chủ server): NHẬP KHỦNG LONG TRONG KHO VÀO CON ĐANG CHƠI =====
// Chọn 1 con CÙNG LOÀI trong kho → đột biến của con kho điền vào các ô CÒN TRỐNG của con đang chơi (cùng nhóm ô: chính / cha mẹ / tổ tiên),
// % trưởng thành lấy mức CAO HƠN trong 2 con, con trong kho MẤT khỏi kho. 16/12 16:10 (chủ server): miễn phí, không giới hạn cho cả server.
// Không dùng được khi đang giao tranh (như lấy kho ra). Xoá con kho TRƯỚC rồi mới nhập (không nhân bản được).
const MG_DAY = 5, MG_CAP = 100 /* 22/12 (chủ server): con trong kho 99% thì nhập vào phải ra 99%, không cắt về 88% nữa */, MG_GRP = ['active', 'parent', 'elderA', 'elderB'];
const mgSlots = (ms) => { const o = {}; const nm = (a) => { const L = (Array.isArray(a) ? a : []).slice(0, 4).map((x) => { const t = String(x && typeof x === 'object' ? (x.name || x.key || '') : x || '').trim(); return t && !/^none$/i.test(t) ? t : ''; }); while (L.length < 4) L.push(''); return L; };
  ms = ms && typeof ms === 'object' ? ms : {}; o.active = nm(ms.active); o.parent = nm(ms.parent || ms.inherited || ms.parents); o.elderA = nm(ms.elderA); o.elderB = nm(ms.elderB); return o; };
const mgCount = (S) => MG_GRP.reduce((n, k) => n + S[k].filter(Boolean).length, 0);
async function ipMerge(env, pl, b) {
  const sid = String(pl.s), vip = true /* miễn phí cả server — app cũ đọc vip để hiện "không giới hạn" */, used = 0, left = -1;
  const r0 = await ipApi(env, 'GET', '/players/' + sid), P0 = r0.data && (r0.data.data || r0.data.player || r0.data), D0 = P0 && (P0.dino && typeof P0.dino === 'object' ? Object.assign({}, P0, P0.dino) : P0);
  const sp = D0 ? ipSp(ipPick(D0, ['species', 'class', 'dino'])) : '', g0 = D0 ? ipGr(ipPick(D0, ['growth', 'growthPercent'])) : null;
  if (!sp || g0 == null) return [{ ok: false, code: 'no_dino', message: 'Chưa thấy khủng long đang chơi — vào game với khủng long còn sống rồi thử lại.' }, 200];
  const g = await ipApi(env, 'GET', '/players/' + sid + '/garage'), gd = g.data || {}, GL = Array.isArray(gd) ? gd : (gd.garage || gd.dinos || gd.slots || []);
  if (g.status !== 200) return [{ ok: false, message: 'Chưa đọc được kho — thử lại sau vài giây.' }, 502];
  const same = (Array.isArray(GL) ? GL : []).filter((x) => x && spKeyT(ipSp(x.species || x.class || '')) === spKeyT(sp));
  const view = (x) => { const S = mgSlots(x.mutationSlots || { active: x.mutations }); return { id: String(x.id || x.garageDinoId || ''), name: String(x.name || ''), growth: Math.round((ipGr(x.growth) || 0) * 10) / 10, muts: mgCount(S), prime: x.isPrimeElder === true || x.isPrimeElder === 1 || x.isPrimeElder === 'true' }; };
  const idOf = (o) => String((o && (o.id || o.garageDinoId)) || '');
  if (!b || (!b.id && !b.hint)) return [{ ok: true, species: sp, growth: Math.round(g0 * 10) / 10, vip: !!vip, free: true, left, max: MG_DAY, list: same.map(view).filter((x) => x.id) }, 200];
  // con nào trong kho: theo mã (bước xác nhận) hoặc theo thẻ người chơi bấm trên trang kho (tên + % + thứ tự thẻ)
  const ALL = (Array.isArray(GL) ? GL : []).filter((o) => o && idOf(o)); let x = null;
  if (b.id) { if (!/^[A-Za-z0-9_.:-]{1,80}$/.test(String(b.id))) return [{ ok: false, message: 'Thiếu mã khủng long.' }, 400]; x = ALL.find((o) => idOf(o) === String(b.id)); }
  else {
    const H = b.hint && typeof b.hint === 'object' ? b.hint : {}, nm = (Array.isArray(H.names) ? H.names : []).slice(0, 6).map((t) => String(t || '').trim().toLowerCase()).filter(Boolean), hg = H.growth == null ? NaN : Number(H.growth), ix = Math.max(0, Number(H.idx) | 0);
    if (H.attr) x = ALL.find((o) => idOf(o) === String(H.attr));
    if (!x && nm.length) {
      const near = ALL.filter((o) => !isFinite(hg) || Math.abs((ipGr(o.growth) || 0) - hg) < 0.6);
      let c = near.filter((o) => o.name && nm.includes(String(o.name).trim().toLowerCase()));
      if (!c.length) c = near.filter((o) => nm.some((t) => spKeyT(t) === spKeyT(ipSp(o.species || o.class || ''))));
      x = c[Math.min(ix, c.length - 1)] || null;
    }
  }
  if (!x) return [{ ok: false, code: 'not_found', message: 'Chưa xác định được con này trong kho — đóng mở lại kho rồi thử lại.' }, 200];
  if (spKeyT(ipSp(x.species || x.class || '')) !== spKeyT(sp)) return [{ ok: false, code: 'species', message: 'Chỉ nhập được con CÙNG LOÀI: con đang chơi là ' + sp + ', con này là ' + ipSp(x.species || x.class || '') + '.' }, 200];
  // 17/12 18:11 (chủ server): con trong kho CHƯA có Prime thì không được nhập vào con đang chơi
  if (!(x.isPrimeElder === true || x.isPrimeElder === 1 || x.isPrimeElder === 'true' || x.prime === true)) return [{ ok: false, code: 'no_prime', message: 'Chỉ nhập được con trong kho ĐÃ CÓ PRIME. Con này chưa có Prime.' }, 200];
  const id = idOf(x);
  if (!vip && left <= 0) return [{ ok: false, code: 'day_limit', message: 'Hôm nay đã nhập đủ ' + MG_DAY + ' lần — mai nhập tiếp, hoặc dùng Gói Cao Cấp để không giới hạn.' }, 200];
  { const L = await cbtLock(env, sid); if (L.s > 0) return [{ ok: false, code: 'COMBAT', lock: L.s, message: cbtMsg(L) }, 200]; }
  let rbP = null; try { rbP = ((await env.KV.get('rbpend:' + sid, 'json')) || []).find((q) => q && q.id === id) || null; } catch (e) {} // con F3 tự động trùng sinh: đột biến thật do Trạm nhớ
  const cur = mgSlots((D0 && D0.mutationSlots) || (P0 && P0.mutationSlots)), src = mgSlots(rbP ? rbP.m : (x.mutationSlots || { active: x.mutations })), out = {}, add = [], dup = [], full = [];
  for (const k of MG_GRP) {
    out[k] = cur[k].slice(); const have = out[k].map((y) => y.toLowerCase());
    src[k].forEach((m, i) => { if (!m) return; if (have.includes(m.toLowerCase())) { dup.push(m); return; } let j = !out[k][i] ? i : out[k].findIndex((y) => !y); if (j < 0) { full.push(m); return; } out[k][j] = m; have.push(m.toLowerCase()); add.push(m); });
  }
  const gx = ipGr(x.growth) || 0, tgt = Math.min(MG_CAP, Math.round(gx)), up = tgt > g0 + 0.5 ? tgt : 0, lost = mgCount(src) - add.length;
  if (!add.length && !up) return [{ ok: false, code: 'nothing', message: 'Con này không có gì để nhập: % không cao hơn con đang chơi và không có đột biến nào điền được vào ô trống.' }, 200];
  if (b.peek || !b.id) return [{ ok: true, code: 'ask', id, species: sp, name: String(x.name || ''), from: Math.round(g0), to: up || Math.round(g0), src: Math.round(gx), cap: gx > MG_CAP + 0.5 ? MG_CAP : 0, muts: add, dup, full, lost, left, vip: !!vip, free: true, max: MG_DAY }, 200];
  const w = throttle('mg:' + sid, 15e3); if (w) return [{ ok: false, code: 'too_soon', retry_in: w, message: 'Thử lại sau ' + w + ' giây.' }, 429];
  const [dr] = await ipDel(env, sid, id); // xoá con kho trước → không nhân bản được
  if (!dr || !dr.ok) { last.delete('mg:' + sid); return [{ ok: false, code: 'del_fail', message: 'Chưa nhập được vì chưa lấy được con này khỏi kho: ' + String((dr && dr.message) || 'thử lại sau') }, 200]; }
  const res = { muts: add, growth: null }; let bad = '';
  if (add.length) {
    const none = (a) => a.map((y) => y || 'None');
    const rm = await ipApi(env, 'POST', '/commands', { action: 'mutations', steamId: sid, active: none(out.active), parent: none(out.parent), elderA: none(out.elderA), elderB: none(out.elderB) });
    if (!(rm.status >= 200 && rm.status < 300 && !(rm.data && rm.data.error))) bad = 'chưa ghi được đột biến (' + ipErr(rm) + ')';
  }
  if (up) {
    let rg = null;
    if (up > RF_PCT) { // trên 88%: dùng lệnh của Tự động trùng sinh (/adm/ent, tới 100%), rồi làm đầy đói / khát / dinh dưỡng như relayGrow
      rg = await relayEnt(env, sid, -1, up); if (!rg.ok) { await new Promise((z) => setTimeout(z, 2500)); rg = await relayEnt(env, sid, -1, up); }
      if (rg.ok) { res.growth = up; try { await new Promise((z) => setTimeout(z, 600)); await relayFill(env, sid, ['diet', 'hunger', 'thirst']); } catch (e) {} }
      else { const r8 = await relayGrow(env, sid, RF_PCT); if (r8.ok) res.growth = RF_PCT; } // lệnh trên 88% trục trặc → ít nhất vẫn được 88%, Trạm canh 10 phút tự nâng tiếp
      try { await rbGuardAdd(env, sid, sp, up); } catch (e) {}
    } else { rg = await relayGrow(env, sid, up); if (rg.ok) res.growth = up; }
    if (!rg.ok) bad += (bad ? ' · ' : '') + 'chưa đưa được lên ' + up + '%';
  }
  if (!vip) await useAdd(env, 'merge', sid);
  await garDrop(sid);
  await paidAdd(env, sid, { k: 'merge', w: 'nhập kho vào con đang chơi: ' + sp + ' ' + Math.round(g0) + '%' + (res.growth ? ' → ' + res.growth + '%' : '') + (add.length ? ' + ' + add.join(', ') : '') + (bad ? ' · LỖI: ' + bad : ''), f: 0 });
  return [{ ok: !bad, code: bad ? 'partial' : 'done', species: sp, growth: res.growth, muts: add, left: vip ? -1 : Math.max(0, left - 1),
    message: bad ? 'Con trong kho đã nhập nhưng ' + bad + ' — báo admin kèm giờ này để được xử lý.' : 'Đã nhập vào ' + sp + (res.growth ? ': lên ' + res.growth + '%' : '') + (add.length ? (res.growth ? ' và ' : ': ') + 'thêm ' + add.length + ' đột biến' : '') + '.' }, 200];
}
// ===== 15/12 (chủ server): TỰ ĐỘNG TRÙNG SINH =====
// • F0 → F1 → F2 → F3: con đang chơi lên 100% → đột biến ô chính dồn xuống ô cha mẹ, cha mẹ → tổ tiên A, tổ tiên A → tổ tiên B,
//   4 ô chính nhận bộ đột biến người chơi chọn cho đời mới, số đời (Entombment stacks) +1, về 25%. Số đời + % đặt bằng plugin trên VPS (/adm/ent).
// • F3 lên 88%: KHÔNG cất con đang chơi. Trạm mua 1 con mẫu cùng loài trong Shop khủng long vào kho (bù đúng giá, người chơi không mất điểm),
//   NHỚ 16 đột biến + số đời của con đang chơi cho con mẫu đó (rbpend), rồi đổi loài TẠI CHỖ sang loài người chơi chọn, 25%, đời 0.
//   Lấy con mẫu ra khỏi kho → Trạm cộng lại 16 đột biến + số đời (rbApply). Trong kho con mẫu hiện chưa có đột biến.
const RB_MAX = 3, RB_GROW = 25, RB_AT = 88;
async function relayEnt(env, sid, n, g) { // n = -1: chỉ đọc số đời · g: % muốn đặt (tuỳ chọn)
  if (!env.RCON_PASS) return { ok: false, message: 'chưa nối trạm chuyển tiếp' };
  try { const r = await relayAdm(env, 'POST', '/adm/ent', 'sid=' + sid + '\nn=' + n + (g ? '\ng=' + (g / 100).toFixed(2) : ''), 9000), j = r && r.json; if (j && j.ok) return { ok: true, before: Number(j.before), after: Number(j.after) };
    return { ok: false, message: String((j && (j.message || j.code)) || 'trạm chuyển tiếp không trả lời') }; }
  catch (e) { return { ok: false, message: String(e && e.message || e) }; }
}
const rbNames = (a) => { const o = []; for (const x of (Array.isArray(a) ? a : []).slice(0, 4)) { const t = String(x == null ? '' : x).trim(); if (t && /^[A-Za-z][A-Za-z '\-]{1,39}$/.test(t) && !/^none$/i.test(t) && !o.some((y) => y.toLowerCase() === t.toLowerCase())) o.push(t); } return o; };
const rbNone = (a) => { const o = (a || []).slice(0, 4).map((y) => y || 'None'); while (o.length < 4) o.push('None'); return o; };
const rbOkR = (r) => r && r.status >= 200 && r.status < 300 && !(r.data && (r.data.error || r.data.ok === false));
async function rbLive(env, sid) {
  const r0 = await ipApi(env, 'GET', '/players/' + sid), P0 = r0.data && (r0.data.data || r0.data.player || r0.data), D0 = P0 && (P0.dino && typeof P0.dino === 'object' ? Object.assign({}, P0, P0.dino) : P0);
  const sp = D0 ? ipSp(ipPick(D0, ['species', 'class', 'dino'])) : '', g = D0 ? ipGr(ipPick(D0, ['growth', 'growthPercent'])) : null;
  if (!sp || g == null) return null;
  return { sp, g, S: mgSlots((D0 && D0.mutationSlots) || (P0 && P0.mutationSlots)) };
}
const rbGenSlots = (S) => (S.elderB.some(Boolean) ? 3 : S.elderA.some(Boolean) ? 2 : S.parent.some(Boolean) ? 1 : 0);
const rbTpl = (list, sp) => (list || []).filter((x) => spKeyT(x.sp) === spKeyT(sp) && x.growth >= 76).sort((a, b) => Math.abs(a.growth - RB_AT) - Math.abs(b.growth - RB_AT))[0] || null;
async function rbGarIds(env, sid) { const g = await ipApi(env, 'GET', '/players/' + sid + '/garage'), d = g.data || {}, L = Array.isArray(d) ? d : (d.garage || d.dinos || d.slots || []); return g.status === 200 ? (Array.isArray(L) ? L : []).map((o) => ({ id: String((o && (o.id || o.garageDinoId)) || ''), sp: ipSp((o && (o.species || o.class)) || '') })).filter((o) => o.id) : null; }
// 21/12 (chủ server): lấy con Tự động trùng sinh ra khỏi kho mà chọn mức > 88% → hệ thống kho đặt lại % của con mẫu (88%) sau khi Trạm đã đặt đúng mức.
// Canh 10 phút: 20 giây / lần đặt lại đúng mức đã chọn (plugin chỉ đổi khi lệch). Thôi canh khi con chết / đổi loài / tụt xa (con khác).
const RBG_MS = 10 * 60e3, RBG_GAP = 20e3; let rbgAt = 0, rbgBusy = false;
async function rbGuardAdd(env, sid, sp, want) {
  let L = []; try { L = (await env.KV.get('rbguard', 'json')) || []; } catch (e) {}
  L = L.filter((q) => q && q.s !== sid && Date.now() < q.until);
  L.push({ s: sid, sp, want, until: Date.now() + RBG_MS, next: Date.now() + 8e3, fix: 0 });
  await env.KV.put('rbguard', JSON.stringify(L.slice(-200)), { expirationTtl: 86400 });
}
async function rbLiveL(env, sid) { // loài + % từ RCON qua trạm chuyển tiếp (mới ≤ vài giây, không tốn lượt hỏi IslePilot)
  try { const L = await rconLive(env, sid), g = L ? Number(L.growth) : NaN; return L && L.species && isFinite(g) ? { sp: L.species, g } : null; } catch (e) { return null; }
}
async function rbGuardTick(env) {
  if (rbgBusy || Date.now() - rbgAt < 5e3) return; rbgAt = Date.now(); rbgBusy = true;
  try {
    let L = []; try { L = (await env.KV.get('rbguard', 'json')) || []; } catch (e) {}
    if (!L.length) return;
    const now = Date.now(), keep = []; let ch = false;
    for (const q of L) {
      if (!q || now > q.until) { ch = true; if (q && q.fix) await paidAdd(env, q.s, { k: 'rbguard', w: 'giữ ' + q.sp + ' đúng ' + q.want + '% sau khi lấy khỏi kho (đặt lại ' + q.fix + ' lần)', f: 0 }); continue; }
      if (now < q.next) { keep.push(q); continue; }
      ch = true; q.next = now + RBG_GAP;
      const live = await rbLiveL(env, q.s); if (!live) { keep.push(q); continue; } // chưa thấy con đang chơi → không đặt gì, chờ lượt sau
      if (live && (spKeyT(live.sp) !== spKeyT(q.sp) || live.g < q.want - 15)) { if (q.fix) await paidAdd(env, q.s, { k: 'rbguard', w: 'thôi giữ % (đã đổi con) · đặt lại ' + q.fix + ' lần', f: 0 }); continue; }
      if (live && live.g >= q.want - 0.6) { q.okn = (q.okn | 0) + 1; } else { q.okn = 0; }
      const re = await relayEnt(env, q.s, -1, q.want);
      if (!re.ok && /chet|khong thay/i.test(String(re.message || ''))) continue;
      if (live && live.g < q.want - 0.6 && re.ok) q.fix = (q.fix | 0) + 1;
      keep.push(q);
    }
    if (ch) await env.KV.put('rbguard', JSON.stringify(keep), { expirationTtl: 86400 });
  } catch (e) {} finally { rbgBusy = false; }
}
async function rbApply(env, sid) { // vừa lấy 1 con ra khỏi kho → nếu là con F3 Trạm đang nhớ thì cộng lại đột biến + số đời
  const pk = 'rbpend:' + sid; let P = []; try { P = (await env.KV.get(pk, 'json')) || []; } catch (e) {} if (!P.length) return null;
  const G = await rbGarIds(env, sid); if (!G) return null;
  const now = Date.now(); let ch = false, done = null;
  for (const q of P) { if (!G.some((o) => o.id === q.id)) { if (!q.gone) { q.gone = now; ch = true; } } else if (q.gone) { delete q.gone; ch = true; } }
  const live = await rbLive(env, sid);
  const c = live ? P.filter((q) => q.gone && now - q.gone < 15 * 60e3 && spKeyT(q.sp) === spKeyT(live.sp) && Math.abs(live.g - (q.g || RB_AT)) < 6).sort((a, b) => b.gone - a.gone)[0] : null;
  if (c) {
    const M = mgSlots(c.m), rm = await ipApi(env, 'POST', '/commands', { action: 'mutations', steamId: sid, active: rbNone(M.active), parent: rbNone(M.parent), elderA: rbNone(M.elderA), elderB: rbNone(M.elderB) });
    if (rbOkR(rm)) { const wg = Number(c.want) >= RB_AT && Number(c.want) <= 100 && Math.abs(Number(c.want) - live.g) > 0.6 ? Number(c.want) : 0; // 20/12: con mẫu trong kho khác mức người chơi đã chọn → đặt lại đúng mức đó
      let re = c.shop ? { ok: true } : await relayEnt(env, sid, Math.max(0, Math.min(10, Number(c.st) | 0)), wg); if (!re.ok && wg) re = await relayEnt(env, sid, Math.max(0, Math.min(10, Number(c.st) | 0))); done = { sp: c.sp, muts: mgCount(M), st: c.st, ent: re.ok, growth: wg || live.g }; P = P.filter((q) => q !== c); ch = true; if (c.pr) { try { await ipApi(env, 'POST', '/commands', { action: 'setprime', steamId: sid, eligible: true }); } catch (e) {} } if (Number(c.want) >= RB_AT && !c.shop) { try { await rbGuardAdd(env, sid, c.sp, Number(c.want)); } catch (e) {} };
      await paidAdd(env, sid, { k: 'rbapply', w: (c.shop ? 'lấy khủng long mua ở Cửa hàng ra khỏi kho: ' : c.adm ? 'lấy khủng long admin đưa vào kho: ' + 'F' + c.st + ' · ' : 'lấy con F' + c.st + ' tự động trùng sinh ra khỏi kho: ') + c.sp + ' · cộng lại ' + mgCount(M) + ' đột biến' + (wg ? ' · đặt ' + wg + '%' : '') + (re.ok ? '' : ' · CHƯA đặt được số đời' + (wg ? ' / mức %' : '')), f: 0 }); }
  }
  const P2 = P.filter((q) => !(q.gone && now - q.gone > 15 * 60e3)); if (P2.length !== P.length) ch = true; // đã rời kho quá 15 phút (bán / trao đổi / lấy ra mà không khớp) → thôi nhớ
  if (ch) { try { await env.KV.put(pk, JSON.stringify(P2.slice(-60)), { expirationTtl: 120 * 86400 }); } catch (e) {} }
  return done;
}
// 22/12 tối: app hỏi 'state' 20 giây / lần suốt lúc khủng long từ 87,5% trở lên (Tự động trùng sinh), kho đầy thì hỏi mãi. Mỗi lần tốn 2 lượt hỏi IslePilot
// (con đang chơi + kho) → ~20 người là vượt trần 120 lượt / phút của cả server (19:30–20:00 bị chặn hơn 600 lượt). Giờ nhớ kết quả ≤ 3 phút, % trưởng thành
// lấy từ danh sách online dùng chung (không tốn lượt). (22/12 21:00: gần 100% cũng nhớ — % lấy từ danh sách online, lệnh trùng sinh tự đọc lại con thật.) Đổi con, tụt %, vừa cất / lấy kho, vừa trùng sinh → đọc lại ngay.
// Lệnh trùng sinh / đưa vào kho vẫn tự đọc lại con thật trước khi làm, y như cũ.
const RB_ST = new Map(), RB_ST_MS = 180e3;
const rbPendV = (P) => (P || []).filter((q) => !q.gone).map((q) => ({ id: q.id, sp: q.sp, st: q.st, muts: mgCount(mgSlots(q.m)), m: mgSlots(q.m) }));
async function rbStCached(env, sid) {
  const c = RB_ST.get(sid), age = c ? Date.now() - c.at : 0; if (!c || age > RB_ST_MS) return null;
  let L = null; try { L = await ipPlayers(env); } catch (e) {}
  let g = c.g;
  if (Array.isArray(L)) {
    const P = ipFind(L, sid); if (!P) return null; // không còn trong danh sách → chết / thoát
    const D = P.dino && typeof P.dino === 'object' ? Object.assign({}, P, P.dino) : P, sp = ipSp(ipPick(D, ['species', 'class', 'dino'])); g = ipGr(ipPick(D, ['growth', 'growthPercent']));
    if (!sp || g == null || spKeyT(sp) !== spKeyT(c.sp) || g < c.g - 1.5) return null;
  }
  c.g = g; let P2 = []; try { P2 = (await env.KV.get('rbpend:' + sid, 'json')) || []; } catch (e) {}
  return Object.assign({}, c.res, { live: Object.assign({}, c.res.live, { growth: Math.round(g * 10) / 10 }), pend: rbPendV(P2) });
}
async function ipRb(env, pl, b) {
  const sid = String(pl.s), op = String((b && b.op) || 'state');
  if (op === 'state') { const c = await rbStCached(env, sid); if (c) return [c, 200]; } else RB_ST.delete(sid);
  if (op === 'apply') { const d = await rbApply(env, sid); return [{ ok: true, done: d }, 200]; }
  if (op === 'state') { // không có trong danh sách online (thoát / chưa vào) → chắc chắn không có con đang chơi, khỏi hỏi riêng
    let L = null; try { L = await ipPlayers(env); } catch (e) {}
    if (Array.isArray(L) && !ipFind(L, sid)) {
      const sh = await ipShopDinos(env), tpl = {}; for (const x of sh.list || []) if (x.growth >= 76) tpl[spKeyT(x.sp)] = x.sp;
      let P = []; try { P = (await env.KV.get('rbpend:' + sid, 'json')) || []; } catch (e) {}
      const o = GAR_MEM.get(sid), n = o && o.res && Array.isArray(o.res.slots) ? o.res.slots.length : null;
      return [{ ok: true, live: null, tpl: Object.values(tpl), max: RB_MAX, at: RB_AT, grow: RB_GROW, gar: { n, cap: null }, pend: rbPendV(P) }, 200];
    }
  }
  const live = await rbLive(env, sid);
  if (op === 'state') {
    const sh = await ipShopDinos(env), ent = live ? await relayEnt(env, sid, -1) : { ok: false };
    let P = []; try { P = (await env.KV.get('rbpend:' + sid, 'json')) || []; } catch (e) {}
    const tpl = {}; for (const x of sh.list || []) if (x.growth >= 76) tpl[spKeyT(x.sp)] = x.sp;
    const gm = GAR_MEM.get(sid), G = gm && Date.now() - gm.at < 60e3 && gm.res && Array.isArray(gm.res.slots) ? gm.res.slots : await rbGarIds(env, sid); let cap = 0; try { cap = await garCap(env, sid); } catch (e) {}
    const res = { ok: true, live: live ? { species: live.sp, growth: Math.round(live.g * 10) / 10, gen: ent.ok ? ent.after : rbGenSlots(live.S), genSure: !!ent.ok, tpl: !!rbTpl(sh.list, live.sp), m: live.S } : null, tpl: Object.values(tpl), max: RB_MAX, at: RB_AT, grow: RB_GROW, gar: { n: G ? G.length : null, cap: cap > 0 ? cap : null },
      pend: rbPendV(P) };
    if (live && G && ent.ok) { if (RB_ST.size > 2000) RB_ST.clear(); RB_ST.set(sid, { at: Date.now(), sp: live.sp, g: live.g, res }); }
    return [res, 200];
  }
  if (!live) return [{ ok: false, code: 'no_dino', message: 'Chưa thấy khủng long đang chơi — vào game với khủng long còn sống rồi thử lại.' }, 200];
  const plan = rbNames(b && b.plan);
  { const L = await cbtLock(env, sid); if (L.s > 0) return [{ ok: false, code: 'COMBAT', lock: L.s, message: cbtMsg(L) }, 200]; }
  const ent = await relayEnt(env, sid, -1); if (!ent.ok) return [{ ok: false, code: 'no_ent', message: 'Chưa đọc được số đời của khủng long — thử lại sau ít giây.' + (sid === KT_OWNER ? ' (' + ent.message + ')' : '') }, 200];
  const gen = Math.max(0, ent.after | 0);
  if (op === 'rebirth') {
    if (gen >= RB_MAX) return [{ ok: false, code: 'max', gen, message: 'Khủng long đã ở đời F' + RB_MAX + ' — không trùng sinh thêm.' }, 200];
    if (live.g < 99.5) return [{ ok: false, code: 'not_grown', gen, growth: live.g, message: 'Cần lớn đủ 100% mới trùng sinh — đang ' + Math.floor(live.g) + '%.' }, 200];
    const w = throttle('rb:' + sid, 30e3); if (w) return [{ ok: false, code: 'too_soon', retry_in: w, message: 'Thử lại sau ' + w + ' giây.' }, 429];
    const S = live.S, low = S.active.concat(S.parent, S.elderA).filter(Boolean).map((y) => y.toLowerCase()), act = plan.filter((y) => !low.includes(y.toLowerCase())); // game không cho 1 đột biến nằm ở 2 ô
    const rm = await ipApi(env, 'POST', '/commands', { action: 'mutations', steamId: sid, active: rbNone(act), parent: rbNone(S.active), elderA: rbNone(S.parent), elderB: rbNone(S.elderA) });
    if (!rbOkR(rm)) { last.delete('rb:' + sid); return [{ ok: false, code: 'mut_fail', message: 'Chưa trùng sinh được: máy chủ chưa dồn được đột biến (' + ipErr(rm) + ').' }, 200]; }
    const re = await relayEnt(env, sid, gen + 1, RB_GROW);
    if (!re.ok) { // chưa đặt được đời / % → trả đột biến về như cũ, coi như chưa trùng sinh
      await ipApi(env, 'POST', '/commands', { action: 'mutations', steamId: sid, active: rbNone(S.active), parent: rbNone(S.parent), elderA: rbNone(S.elderA), elderB: rbNone(S.elderB) }); last.delete('rb:' + sid);
      return [{ ok: false, code: 'ent_fail', message: 'Chưa trùng sinh được: chưa đặt được số đời — đột biến đã trả về như cũ.' + (sid === KT_OWNER ? ' (' + re.message + ')' : '') }, 200]; }
    try { await new Promise((z) => setTimeout(z, 600)); await relayFill(env, sid, ['diet', 'hunger', 'thirst']); } catch (e) {}
    await paidAdd(env, sid, { k: 'rebirth', w: 'tự động trùng sinh: ' + live.sp + ' F' + gen + ' → F' + (gen + 1) + ' · về ' + RB_GROW + '%' + (act.length ? ' · đột biến mới: ' + act.join(', ') : ''), f: 0 });
    // 20/12 (chủ server): cộng xong ĐỌC LẠI con khủng long — cái nào game không nhận thì báo rõ tên, không báo chung chung
    const skipped = plan.filter((y) => !act.includes(y)); let miss = [];
    if (act.length) { try { for (let i = 0; i < 3; i++) { await new Promise((z) => setTimeout(z, i ? 2000 : 1500)); const L2 = await rbLive(env, sid); if (!L2 || spKeyT(L2.sp) !== spKeyT(live.sp)) { miss = []; break; } const have = L2.S.active.filter(Boolean).map((y) => y.toLowerCase()); miss = act.filter((y) => !have.includes(y.toLowerCase())); if (miss.length < act.length) break; } if (miss.length === act.length) miss = []; /* đọc lại không thấy cái nào → số liệu chưa kịp cập nhật, không báo nhầm */ } catch (e) { miss = []; } }
    const got = act.filter((y) => !miss.includes(y));
    if (skipped.length || miss.length) { try { await paidAdd(env, sid, { k: 'rbmiss', w: 'tự động trùng sinh · THIẾU ở đời F' + (gen + 1) + (skipped.length ? ' · bỏ vì con đang mang sẵn: ' + skipped.join(', ') : '') + (miss.length ? ' · game không nhận: ' + miss.join(', ') : ''), f: 0 }); } catch (e) {} }
    return [{ ok: true, code: 'done', species: live.sp, from: gen, to: gen + 1, growth: RB_GROW, muts: got, skipped, miss,
      message: 'Đã trùng sinh ' + live.sp + ' lên đời F' + (gen + 1) + ' — về ' + RB_GROW + '%' + (got.length ? ', cộng ' + got.length + ' đột biến đời mới.' : '.')
        + (skipped.length ? ' Bỏ qua vì con này đang mang sẵn: ' + skipped.join(', ') + '.' : '') + (miss.length ? ' Game không nhận: ' + miss.join(', ') + '.' : '') }, 200];
  }
  if (op === 'cycle') {
    const X = String((b && b.species) || '').trim(); if (!/^[A-Za-z]{3,30}$/.test(X)) return [{ ok: false, code: 'no_sp', message: 'Chưa chọn loài cho con mới.' }, 200];
    const stop = [0, 1, 2].includes(Number(b && b.stop)) ? Number(b.stop) : RB_MAX; // 15/12: người chơi chọn cất kho ở đời F0 / F1 / F2 / F3 (mặc định F3)
    if (gen < stop) return [{ ok: false, code: 'not_max', gen, message: 'Khủng long mới ở đời F' + gen + ' — lên F' + stop + ' mới xoay vòng.' }, 200];
    const at = Math.max(RB_AT, Math.min(100, Math.round(Number(b && b.at)) || RB_AT)); // 20/12: người chơi chọn mức cất kho 88–100% (mặc định 88), lấy ra đúng mức đó
    if (live.g < at - 0.5) return [{ ok: false, code: 'not_grown', gen, growth: live.g, message: 'Đời F' + stop + ' cần lên ' + at + '% — đang ' + Math.floor(live.g) + '%.' }, 200];
    const sh = await ipShopDinos(env), it = rbTpl(sh.list, live.sp);
    if (!it) return [{ ok: false, code: 'no_tpl', species: live.sp, message: 'Shop khủng long chưa có con mẫu ' + live.sp + ' nên chưa đưa được con này vào kho — báo admin thêm loài này.' }, 200];
    const w = throttle('rb:' + sid, 30e3); if (w) return [{ ok: false, code: 'too_soon', retry_in: w, message: 'Thử lại sau ' + w + ' giây.' }, 429];
    const G0 = await rbGarIds(env, sid); if (!G0) { last.delete('rb:' + sid); return [{ ok: false, message: 'Chưa đọc được kho — thử lại sau vài giây.' }, 502]; }
    const oid = 'vnrb:' + sid + ':' + Date.now().toString(36) + Math.random().toString(36).slice(2, 6); let paid = false;
    if (it.price > 0) { const c = await ipApi(env, 'POST', '/players/' + sid + '/currency', { amount: it.price, reason: 'Overlay Vietnam Ultra · tự động trùng sinh (bù giá con mẫu)' }, oid + ':c'); if (!rbOkR(c)) { last.delete('rb:' + sid); return [{ ok: false, message: 'Chưa đưa được vào kho — ' + ipErr(c) }, 502]; } paid = true; }
    const back = async () => { if (paid) { try { await ipApi(env, 'POST', '/players/' + sid + '/currency', { amount: -it.price, reason: 'Overlay Vietnam Ultra · thu lại (tự động trùng sinh chưa xong)' }, oid + ':r'); } catch (e) {} paid = false; } };
    const br = await ipApi(env, 'POST', '/shop/dinos/' + encodeURIComponent(it.ipid) + '/buy', { steamId: sid }, oid + ':b'); await garDrop(sid);
    if (!rbOkR(br)) { await back(); last.delete('rb:' + sid); const e = ipErr(br), full = /garage is full/i.test(e);
      return [{ ok: false, code: full ? 'gar_full' : 'buy_fail', message: full ? 'Kho của bạn không đủ chỗ chứa.' : 'Chưa đưa được vào kho — ' + e }, 200]; }
    let nid = ''; for (let i = 0; i < 4 && !nid; i++) { if (i) await new Promise((z) => setTimeout(z, 900)); const G1 = await rbGarIds(env, sid); if (G1) { const n = G1.filter((o) => !G0.some((q) => q.id === o.id) && spKeyT(o.sp) === spKeyT(live.sp)); if (n.length) nid = n[n.length - 1].id; } }
    if (!nid) { last.delete('rb:' + sid); await paidAdd(env, sid, { k: 'rbcycle', w: 'tự động trùng sinh · LỖI: đã mua con mẫu ' + live.sp + ' nhưng không thấy trong kho', f: 0 }); return [{ ok: false, code: 'no_new', message: 'Đã đưa con mẫu vào kho nhưng chưa xác định được nó — dừng lại để không mất khủng long. Báo admin kèm giờ này.' }, 200]; }
    const pk = 'rbpend:' + sid; let P = []; try { P = (await env.KV.get(pk, 'json')) || []; } catch (e) {}
    P.push({ id: nid, sp: live.sp, m: live.S, st: gen, g: it.growth, want: at, at: Date.now() }); await env.KV.put(pk, JSON.stringify(P.slice(-60)), { expirationTtl: 120 * 86400 });
    const sw = await ipApi(env, 'POST', '/commands', { action: 'swap', steamId: sid, species: X, growth: RB_GROW / 100 });
    if (!rbOkR(sw)) { // chưa đổi được loài → gỡ con mẫu khỏi kho (không nhân bản), con đang chơi còn nguyên
      try { await ipDel(env, sid, nid); } catch (e) {} await back(); try { await env.KV.put(pk, JSON.stringify(P.filter((q) => q.id !== nid)), { expirationTtl: 120 * 86400 }); } catch (e) {} last.delete('rb:' + sid);
      return [{ ok: false, code: 'swap_fail', message: 'Chưa đổi được sang ' + X + ' (' + ipErr(sw) + ') — khủng long đang chơi còn nguyên.' }, 200]; }
    await new Promise((z) => setTimeout(z, 2500));
    const re = await relayEnt(env, sid, 0);
    if (plan.length) { try { await ipApi(env, 'POST', '/commands', { action: 'mutations', steamId: sid, active: rbNone(plan), parent: rbNone([]), elderA: rbNone([]), elderB: rbNone([]) }); } catch (e) {} }
    try { await relayFill(env, sid, ['diet', 'hunger', 'thirst']); } catch (e) {}
    await paidAdd(env, sid, { k: 'rbcycle', w: 'tự động trùng sinh · xoay vòng: ' + live.sp + ' F' + gen + ' ' + Math.round(live.g) + '% (' + mgCount(live.S) + ' đột biến) vào kho → chơi ' + X + ' ' + RB_GROW + '%' + (re.ok ? '' : ' · CHƯA đặt lại đời 0'), f: 0 });
    return [{ ok: true, code: 'done', kept: { species: live.sp, gen, growth: at, muts: mgCount(live.S), id: nid }, now: { species: X, growth: RB_GROW, gen: 0, muts: plan },
      message: 'Đã đưa ' + live.sp + ' F' + gen + ' vào kho và bắt đầu ' + X + ' ' + RB_GROW + '% đời F0.' }, 200];
  }
  return [{ ok: false, message: 'Lệnh không đúng.' }, 400];
}
// 22/12 21:00: máy chủ kho không báo "đã giao" → sau khi LẤY RA, app cũ hỏi kho 2,5 giây / lần suốt 15 phút. Trạm tự báo đã giao (3 phút sau lần lấy ra thành công) → app thôi hỏi.
const RD_OK = new Map();
async function ipGar(env, pl) {
  const x = await ipGar0(env, pl), o = RD_OK.get(String(pl.s));
  if (!o || !x[0] || x[0].ok !== true) return x;
  if (Date.now() - o.at > 180e3) { RD_OK.delete(String(pl.s)); return x; }
  return [Object.assign({}, x[0], { redeem_outcome: { status: 'delivered', at: Math.floor(Date.now() / 1000), species: o.sp || '' } }), x[1]];
}
async function ipGar0(env, pl) {
  const sid = String(pl.s), old = await garGet(sid);
  if (old && Date.now() - old.at < (await garTtl(sid))) return [old.res, 200]; // z46: thường 45 giây, ngay sau cất / lấy 2 giây
  if (old && Date.now() - old.at < 60e3 && (await ipIsHot())) return [Object.assign({}, old.res, { stale: true }), 200]; // z42: chỉ dùng bản cũ ≤ 1 phút khi máy chủ đang bận
  const r = await ipFly('gar:' + sid, () => ipApi(env, 'GET', '/players/' + sid + '/garage'));
  if (r.status === 0 && r.data && r.data.error === 'no_key') return [{ ok: false, garage: false, message: 'Kho chưa sẵn sàng — thử lại sau.' }, 503];
  if ((r.status !== 200 || !r.data) && old) return [Object.assign({}, old.res, { stale: true }), 200];
  if (r.status === 429) return [{ ok: false, busy: true, message: 'Máy chủ đang bận — kho tự tải lại sau vài giây.' }, 503];
  if (r.status !== 200 || !r.data) return [{ ok: false, message: 'Không đọc được kho (mã ' + r.status + ').' }, 502];
  const d = r.data, L = Array.isArray(d) ? d : (d.garage || d.dinos || d.slots || []);
  const mut = (a) => (Array.isArray(a) ? a : []).map((x) => (x && x !== 'None' ? String(x) : null));
  const slots = (Array.isArray(L) ? L : []).map((x) => {
    const g = Number(x.growth), gp = isFinite(g) ? Math.round((g <= 1.0001 ? g * 100 : g) * 10) / 10 : null;
    const ms = mut(x.mutationSlots && x.mutationSlots.active ? x.mutationSlots.active : x.mutations);
    // 16/12: ngoài 4 ô chính còn ô cha mẹ / trùng sinh — gửi kèm để thẻ kho đếm và hiện đủ đột biến
    const sl = x.mutationSlots && typeof x.mutationSlots === 'object' ? x.mutationSlots : {}, par = [], eld = [];
    Object.keys(sl).forEach((k) => { if (k === 'active' || !Array.isArray(sl[k])) return; const v = mut(sl[k]).filter(Boolean); if (/elder|entomb|rebirth/i.test(k)) eld.push(...v); else par.push(...v); });
    return {
      dino_id: String(x.id || x.garageDinoId || ''), species: String(x.species || ''), asset_species: String(x.species || ''),
      nickname: x.name || '', gender: String(x.gender || '').toLowerCase(), sex: String(x.gender || '').toLowerCase(),
      growth: gp, growth_percent: gp, is_prime: !!x.isPrimeElder, state: 'stored', parked_at: x.parkedAt || null, stored_at: x.parkedAt || null,
      mutations: ms, mutations_parent: par, mutations_elder: eld, mutation_count: ms.filter(Boolean).length + par.length + eld.length,
      vitals: { health: x.health, hunger: x.hunger, thirst: x.thirst, stamina: x.stamina }
    };
  }).filter((x) => x.dino_id);
  const res = { ok: true, signed_in: true, garage: true, storage_on: true, source: 'islepilot', slots, slot_count: slots.length, unlimited: true };
  const cap = await garCap(env, sid); if (cap > 0) { res.unlimited = false; res.slots_cap = cap; res.max_slots = cap; }
  if (Date.now() < (GAR_FAST.get(sid) || 0) && GAR_PRE.get(sid) && GAR_PRE.get(sid) !== garIds(res).slice(0, 3000)) { GAR_PRE.delete(sid); await garFastEnd(sid); }
  await garPut(sid, res);
  return [res, 200];
}
async function ipPark(env, pl) {
  await garDrop(String(pl.s));
  const r = await ipApi(env, 'POST', '/players/' + String(pl.s) + '/garage/park', {});
  const ok = r.status >= 200 && r.status < 300 && !(r.data && r.data.error);
  // 19/12 22:41 (chủ server: bấm Y khôi phục thì báo "con cũ đang trong kho"): con vừa CẤT KHO không phải con chết → xoá bản lưu khôi phục ngay,
  // không thì bản lưu của nó nằm lại tới 3 giờ, con non cùng loài spawn sau đó bị hỏi khôi phục rồi từ chối.
  if (ok) { try { await rfPut(env, String(pl.s), null, true); } catch (e) {} }
  return [{ ok, message: ok ? 'Đã cất con đang chơi vào kho.' : ((r.data && (r.data.message || r.data.error)) || ('Máy chủ từ chối (' + r.status + ').')) }, 200];
}
// z47: XOÁ khủng long trong kho — máy chủ mới chỉ có lệnh BÁN LẠI cho server → bán lại rồi thu lại đúng số tiền vừa nhận
// (xoá thật, không hoàn tiền; chặn nhận quà miễn phí rồi bán lấy tiền)
async function ipDel(env, sid, id) {
  if (!/^[A-Za-z0-9_.:-]{1,80}$/.test(id)) return [{ ok: false, message: 'Thiếu mã khủng long.' }, 400];
  const g = await ipApi(env, 'GET', '/players/' + sid + '/garage'), d = g.data || {}, L = Array.isArray(d) ? d : (d.garage || d.dinos || d.slots || []);
  if (g.status !== 200) return [{ ok: false, message: 'Chưa đọc được kho — thử lại sau vài giây.' }, 502];
  const x = (Array.isArray(L) ? L : []).find((o) => String(o.id || o.garageDinoId || '') === id);
  if (!x) return [{ ok: false, code: 'not_found', message: 'Không thấy con này trong Kho của bạn.' }, 404];
  const b0 = await ipBal(env, sid);
  if (b0 == null) return [{ ok: false, message: 'Chưa đọc được ví — thử lại sau vài giây. Chưa xoá gì cả.' }, 502];
  const key = 'vndel:' + sid + ':' + id + ':' + Date.now().toString(36);
  const r = await ipApi(env, 'POST', '/players/' + sid + '/garage/' + encodeURIComponent(id) + '/sell', {}, key + ':s');
  await garDrop(sid);
  if (r.status >= 300 || r.status === 0 || (r.data && (r.data.ok === false || r.data.error))) {
    const e = ipErr(r);
    return [{ ok: false, message: /set a price|quick sell|selling is disabled|can.t be sold/i.test(e) ? 'Máy chủ chưa cho bán lại loài này — chưa xoá được, thử lại sau.' : 'Chưa xoá được — ' + e }, 502];
  }
  const num = (v) => { const n = Number(v); return isFinite(n) && n > 0 ? Math.round(n) : 0; };
  const dd = r.data || {};
  let paid = num(dd.amount) || num(dd.payout) || num(dd.price) || num(dd.sellPrice) || num(dd.credited) || num(dd.data && (dd.data.amount || dd.data.payout || dd.data.price));
  if (!paid) { await new Promise((res) => setTimeout(res, 1200)); const b1 = await ipBal(env, sid); if (b1 != null && b1 > b0) paid = b1 - b0; }
  let back = true;
  if (paid > 0) {
    const t = await ipApi(env, 'POST', '/players/' + sid + '/currency', { amount: -paid, reason: 'Overlay Vietnam Ultra · xoá khủng long khỏi kho (không hoàn tiền)' }, key + ':t');
    back = t.status >= 200 && t.status < 300 && !(t.data && (t.data.ok === false || t.data.error));
  }
  try { const Lg = (await env.KV.get('dellog', 'json')) || []; Lg.push({ at: Date.now(), s: sid, sp: String(x.species || ''), paid, back, d: JSON.stringify(dd).slice(0, 200) }); await env.KV.put('dellog', JSON.stringify(Lg.slice(-60)), { expirationTtl: 14 * 86400 }); } catch (e) {}
  return [{ ok: true, dino_id: id, state: 'deleted', message: 'Đã xoá ' + String(x.species || 'khủng long') + ' khỏi Kho.' }, 200];
}
// 13/12 (z129): KHOÁ LẤY RA KHI ĐANG GIAO TRANH — vừa đánh / bị đánh bởi người chơi khác trong CBT_S giây → không lấy con trong kho ra
// (chặn kiểu gãy chân / chảy máu giữa trận rồi lấy con cùng loài ra thay). Đang bị thương (chảy máu / gãy xương, nếu máy chủ báo) → khoá tới CBT_HURT_S.
// Không hỏi thêm máy chủ: dùng bảng cú đánh chung cả server (đã có) + nhật ký đánh riêng người đó (nhớ 30 giây) + danh sách online chung.
const CBT_S = 120, CBT_HURT_S = 600;
function cbtHurt(P) {
  let hurt = false;
  const walk = (o, d) => { if (hurt || !o || typeof o !== 'object' || d > 3) return; for (const k of Object.keys(o)) { const v = o[k]; if (/bleed|fractur|broken|legbr/i.test(k) && (v === true || (typeof v === 'number' && v > 0))) { hurt = true; return; } if (v && typeof v === 'object') walk(v, d + 1); } };
  walk(P, 0); return hurt;
}
async function cbtLock(env, sid) {
  const now = Date.now(), ev = [];
  const add = (a, v, t, k) => { if (a && v && a !== v && (a === sid || v === sid) && t > 0) ev.push({ t, k: !!k && v === sid }); };
  const rl0 = await relayAdm(env, 'POST', '/adm/cbt', 'sid=' + sid, 2500).catch(() => null), relOk = !!(rl0 && rl0.json && rl0.json.ok); // 13/12 tối: VPS trả lời → khỏi hỏi IslePilot
  const [rows, cl, rl, pls] = await Promise.all([
    ipHitsShared(env).catch(() => []),
    relOk ? null : ipGetC(env, '/combat-log?steamId=' + sid, 30e3, 300e3).catch(() => null),
    rl0, // 13/12: trạm chuyển tiếp trên VPS (v20) — biết cú đánh ngay, gãy xương / chảy máu
    relOk ? null : ipPlayers(env).catch(() => null),
  ]);
  for (const h of rows || []) add(h.a, h.v, h.t, h.k);
  const hs = cl && cl.data ? (Array.isArray(cl.data.hits) ? cl.data.hits : (Array.isArray(cl.data) ? cl.data : [])) : [];
  for (const h of hs) add(String(h.attackerSteamId || ''), String(h.victimSteamId || ''), Date.parse(h.at) || 0, h.killed);
  let dead = 0; for (const e of ev) if (e.k && e.t > dead) dead = e.t; // chết rồi thì không còn dính giao tranh
  let last = 0; for (const e of ev) if (!e.k && e.t > dead && e.t > last) last = e.t;
  let hurt = false; try { hurt = cbtHurt(ipFind(pls, sid)); } catch (e) {}
  const rj = rl && rl.json;
  if (rj && rj.ok) {
    if (rj.pvp >= 0) { const t = now - rj.pvp * 1000; if (t > dead && t > last) last = t; }
    const fr = Number(rj.fr); if ((fr >= 0 && fr < 100) || fr === 999 || Number(rj.bleed) > 0) hurt = true;
  }
  const ago = (now - last) / 1000;
  if (last && ago < CBT_S) return { s: Math.ceil(CBT_S - ago), hurt };
  if (last && hurt && ago < CBT_HURT_S) return { s: Math.ceil(CBT_HURT_S - ago), hurt };
  return { s: 0, hurt };
}
function cbtMsg(L) {
  const m = Math.floor(L.s / 60), x = L.s % 60, t = (m ? m + ' phút ' : '') + (x || !m ? x + ' giây' : '');
  return 'Đang giao tranh' + (L.hurt ? ', khủng long đang bị thương' : '') + ' — chờ ' + t.trim() + ' nữa mới lấy khủng long trong kho ra được.';
}
async function ipCbt(env, pl) { // app hỏi trước khi bấm LẤY RA trên trang kho nhúng
  const sid = String(pl.s);
  const wait = throttle('ipcbt:' + sid, 1500); if (wait) return [{ ok: false, code: 'too_soon', retry_in: wait }, 429];
  const L = await cbtLock(env, sid);
  return [{ ok: true, lock: L.s, hurt: L.hurt, message: L.s ? cbtMsg(L) : '' }, 200];
}
// 22/12 20:36 (chủ server): lấy khủng long từ kho ra → làm ĐẦY MÁU bằng plugin (chạy nền, không tốn lượt IslePilot). Chờ con đó lên sân rồi mới làm; vài giây sau
// làm lại 1 lần (% trưởng thành / Prime đặt sau làm mức máu tối đa đổi). Đã đánh nhau với người chơi từ lúc lấy ra → thôi, không hồi giữa trận.
async function restHeal(env, sid, waits) {
  const t0 = Date.now(); let n = 0;
  for (const w of waits || [3000, 3000, 4000, 4000, 5000]) {
    await new Promise((z) => setTimeout(z, w));
    try { const c = await relayAdm(env, 'POST', '/adm/cbt', 'sid=' + sid, 2500), j = c && c.json; if (j && j.ok && j.pvp >= 0 && j.pvp * 1000 <= Date.now() - t0 + 1000) return n; } catch (e) {}
    const h = await relayFill(env, sid, ['heal']); if (h && h.ok && ++n >= 2) return n;
  }
  return n;
}
async function ipRestore(env, pl, b, ctx) {
  const id = String((b && b.dino_id) || ''), sid = String(pl.s);
  if (!/^[A-Za-z0-9_.:-]{1,80}$/.test(id)) return [{ ok: false, message: 'Thiếu mã khủng long.' }, 400];
  { const L = await cbtLock(env, sid); if (L.s > 0) return [{ ok: false, code: 'COMBAT', lock: L.s, message: cbtMsg(L) }, 200]; }
  // z39: con QUÀ (mua từ Shop dino) → lấy ra kèm 4 đột biến người chơi đã chọn (IslePilot nhận "mutations" khi lấy ra)
  const pk = 'gpend:' + sid; let P = [], gi = -1;
  try { P = (await env.KV.get(pk, 'json')) || []; } catch (e) {}
  if (P.length) {
    try {
      const g = await ipApi(env, 'GET', '/players/' + sid + '/garage'), d = g.data || {}, L = Array.isArray(d) ? d : (d.garage || d.dinos || d.slots || []);
      const x = (Array.isArray(L) ? L : []).find((o) => String(o.id || o.garageDinoId || '') === id);
      if (x) { const sp = giftK(x.species); gi = P.findIndex((q) => { const a = giftK(q.sp); return a && sp && (a === sp || a.includes(sp) || sp.includes(a)); }); }
    } catch (e) {}
  }
  await garDrop(sid);
  const path = '/players/' + sid + '/garage/' + encodeURIComponent(id) + '/restore';
  const okR = (r) => r.status >= 200 && r.status < 300 && !(r.data && (r.data.error || r.data.ok === false));
  let r, withMut = false;
  if (gi >= 0 && Array.isArray(P[gi].m) && P[gi].m.length === 4) { r = await ipApi(env, 'POST', path, { mutations: P[gi].m }); withMut = okR(r); if (!withMut) { try { await env.KV.put('iprerr:' + sid, JSON.stringify({ at: Date.now(), mut: true, st: r.status, d: r.data }), { expirationTtl: 7 * 86400 }); } catch (e) {} } }
  if (!withMut) r = await ipApi(env, 'POST', path, {});
  const ok = okR(r);
  if (ok) { if (RD_OK.size > 2000) RD_OK.clear(); RD_OK.set(sid, { at: Date.now(), sp: '' }); }
  if (ok) { try { const p = restHeal(env, sid).catch(() => {}); if (ctx && ctx.waitUntil) ctx.waitUntil(p); } catch (e) {} }
  if (ok && gi >= 0) { P.splice(gi, 1); try { await env.KV.put(pk, JSON.stringify(P), { expirationTtl: 60 * 86400 }); } catch (e) {} }
  let primed = false;
  if (ok && gi >= 0) { // z43: con QUÀ là Prime Elder → lấy ra xong cấp Prime (lấy ra từ kho bị mất Prime, chỉ còn ~9,5 tấn)
    for (let i = 0; i < 2 && !primed; i++) {
      await new Promise((res) => setTimeout(res, 6000));
      const pr = await ipApi(env, 'POST', '/commands', { action: 'setprime', steamId: sid, eligible: true });
      primed = pr.status >= 200 && pr.status < 300 && !(pr.data && (pr.data.error || pr.data.ok === false));
      try { const L = (await env.KV.get('giftlog', 'json')) || []; L.push({ at: Date.now(), s: sid, step: 'prime', st: pr.status, d: JSON.stringify(pr.data || null).slice(0, 200) }); await env.KV.put('giftlog', JSON.stringify(L.slice(-60)), { expirationTtl: 14 * 86400 }); } catch (e) {}
    }
  }
  if (!ok) { try { await env.KV.put('iprerr:' + sid, JSON.stringify({ at: Date.now(), st: r.status, d: r.data }), { expirationTtl: 7 * 86400 }); } catch (e) {} }
  const code = String((r.data && r.data.code) || '');
  const vi = { PLAYER_OFFLINE: 'Vào game (đang ở trong server) rồi mới lấy ra được.', ACTION_PENDING: 'Đang lấy ra — chờ vài giây.', COOLDOWN: 'Vừa lấy ra / cất kho — chờ chút rồi thử lại.', CONFLICT: 'Đang có khủng long sống — cất kho hoặc chết con hiện tại rồi lấy ra.', NOT_FOUND: 'Không còn con này trong kho.' }[code];
  return [{ ok, code, message: ok ? (gi >= 0 ? 'Đã lấy khủng long quà ra' + (withMut ? ' kèm 4 đột biến đã chọn' : '') + (primed ? ' · đã cấp Prime.' : ' · chưa cấp được Prime — bấm PRIME ở Thông tin khủng long.') : 'Đã lấy khủng long ra khỏi kho.') : (vi || ipErr(r)) }, 200];
}
// 12/12 (z58): KHO NHÚNG TRANG ISLEPILOT — người chơi bấm Lấy ra ngay trên trang IslePilot (không qua Trạm) → app báo về đây
// để con QUÀ (Prime Elder) vẫn được cấp Prime như khi lấy ra qua Trạm. Chỉ làm khi có quà chờ và con đang chơi đúng loài quà.
const GPRIME_CD = new Map();
async function giftPrime(env, pl) {
  const sid = String(pl.s), pk = 'gpend:' + sid;
  try { await rbApply(env, sid); } catch (e) {} // con F3 do Tự động trùng sinh đưa vào kho → vừa lấy ra thì cộng lại 16 đột biến + số đời
  const last = GPRIME_CD.get(sid) || 0; if (Date.now() - last < 20e3) return [{ ok: true, wait: true }, 200];
  GPRIME_CD.set(sid, Date.now());
  let P = []; try { P = (await env.KV.get(pk, 'json')) || []; } catch (e) {}
  const ck = 'rcdp:' + sid; let Q = []; try { Q = (await env.KV.get(ck, 'json')) || []; } catch (e) {} // 15/12: khủng long nhận từ CODE (có Prime) cũng cấp Prime ngay khi lấy ra
  if (!P.length && !Q.some((q) => q.pr !== 0 && !q.primed)) return [{ ok: true, none: true }, 200];
  const me = await ipPlayerNow(env, sid); const sp = giftK(me && (me.species || me.dino || me.class));
  if (!sp) return [{ ok: false, message: 'Chưa thấy khủng long trong game.' }, 200];
  const mt = (q) => { const a = giftK(q.sp); return a && (a === sp || a.includes(sp) || sp.includes(a)); };
  const gi = P.findIndex(mt), qi = gi < 0 ? Q.findIndex((q) => q.pr !== 0 && !q.primed && mt(q)) : -1;
  if (gi < 0 && qi < 0) return [{ ok: true, none: true }, 200];
  if (gi >= 0) { P.splice(gi, 1); try { await env.KV.put(pk, JSON.stringify(P), { expirationTtl: 60 * 86400 }); } catch (e) {} }
  else { Q[qi].primed = Date.now(); try { await env.KV.put(ck, JSON.stringify(Q), { expirationTtl: 90 * 86400 }); } catch (e) {} }
  let primed = false;
  for (let i = 0; i < 2 && !primed; i++) {
    if (i) await new Promise((res) => setTimeout(res, 6000));
    const pr = await ipApi(env, 'POST', '/commands', { action: 'setprime', steamId: sid, eligible: true });
    primed = pr.status >= 200 && pr.status < 300 && !(pr.data && (pr.data.error || pr.data.ok === false));
    try { const L = (await env.KV.get('giftlog', 'json')) || []; L.push({ at: Date.now(), s: sid, step: 'prime-ip', st: pr.status, d: JSON.stringify(pr.data || null).slice(0, 200) }); await env.KV.put('giftlog', JSON.stringify(L.slice(-60)), { expirationTtl: 14 * 86400 }); } catch (e) {}
  }
  return [{ ok: primed, message: primed ? 'Khủng long quà đã được cấp Prime.' : 'Chưa cấp được Prime — bấm PRIME ở Thông tin khủng long.' }, 200];
}
// 10/12 (z30): DỊCH VỤ nút Thông tin khủng long qua IslePilot (thay Synstack): hạ sát · gỡ kẹt · prime (chủ server) · gỡ thức ăn kẹt (chưa có lệnh)
const IPSVC_CD = new Map();
const ABY_CD = 15 * 60e3, PRIME_FREE = 5; // 19/12: BUFF FULL ABY miễn phí 15 phút / lần · PRIME miễn phí 5 lần / ngày
const ABY_PRICE = 5; // 12/12: giá ô BUFF FULL ABY (ULTRA / lần)
const PRIME_PRICE = 10; // 13/12: nút PRIME (Thông tin khủng long) thu 10 ULTRA / lần · chủ server miễn phí · lệnh lỗi → hoàn tiền
const PRIME_ASK = new Map(); // 13/12: app cũ (nút còn ghi "miễn phí"): bấm lần 1 chỉ báo giá, bấm lại trong 1 phút mới trừ tiền
async function primeAsked(sid, mark) { // nhớ lần báo giá: trong bộ nhớ + bộ đệm của trạm Cloudflare (không tốn lượt ghi KV)
  const ck = new Request('https://tram-cache.vnut/primeask/' + sid), c = caches.default;
  if (mark) { PRIME_ASK.set(sid, Date.now()); try { await c.put(ck, new Response(String(Date.now()), { headers: { 'Cache-Control': 'max-age=120' } })); } catch (e) {} return 0; }
  let at = PRIME_ASK.get(sid) || 0;
  if (!(Date.now() - at < 60e3)) { try { const h = await c.match(ck); if (h) at = Number(await h.text()) || 0; } catch (e) {} }
  if (Date.now() - at < 60e3) { PRIME_ASK.delete(sid); try { await c.delete(ck); } catch (e) {} return 1; }
  return 0;
}
async function ipSvc(env, pl, b) {
  const sid = String(pl.s), k = String((b && b.k) || '');
  const key = sid + ':' + k, gap = k === 'unstuck' ? 180e3 : k === 'freeze' ? 5e3 : k === 'aby' ? 30e3 : 20e3, last = IPSVC_CD.get(key) || 0;
  if (Date.now() - last < gap) return [{ ok: false, message: 'Dùng lại sau ' + Math.ceil((gap - (Date.now() - last)) / 1000) + ' giây.' }, 200];
  const say = (r, okMsg) => { const ok = r.status >= 200 && r.status < 300 && !(r.data && r.data.error); if (ok) IPSVC_CD.set(key, Date.now()); return [{ ok, message: ok ? okMsg : ((r.data && (r.data.message || r.data.error)) || ('Máy chủ từ chối (' + r.status + ').')) }, 200]; };
  // 19/12 22:35 (chủ server): BUFF FULL ABY miễn phí cho mọi người, 15 phút / lần · PRIME miễn phí 5 lần / ngày, quá 5 lần thì 10 ULTRA / lần
  const abyWait = async () => { let at = 0; try { at = Number(await env.KV.get('abycd:' + sid)) || 0; } catch (e) {} return Math.max(0, Math.ceil((at + ABY_CD - Date.now()) / 1000)); };
  if (k === 'free') return [{ ok: true, aby_wait: await abyWait(), aby_cd: ABY_CD / 1000, prime_used: await usedToday(env, 'primefree', sid), prime_free: PRIME_FREE, prime_price: PRIME_PRICE }, 200];
  if (k === 'slay') return say(await ipApi(env, 'POST', '/commands', { action: 'slay', steamId: sid }), 'Đã hạ sát khủng long.');
  // 11/12 (z58): PRIME + DỪNG/TIẾP TỤC TĂNG TRƯỞNG miễn phí cho mọi người
  if (k === 'prime') { // 13/12: thu PRIME_PRICE ULTRA / lần (chủ server miễn phí); app bản mới gửi p = giá (nút đã ghi giá) → trừ luôn
    const setp = () => ipApi(env, 'POST', '/commands', { action: 'setprime', steamId: sid, eligible: true });
    if (sid === KT_OWNER) return say(await setp(), 'Đã cấp Prime.');
    const pUsed = await usedToday(env, 'primefree', sid);
    if (pUsed < PRIME_FREE) { // còn lượt miễn phí hôm nay
      const r = await setp(), ok = r.status >= 200 && r.status < 300 && !(r.data && r.data.error);
      if (!ok) return [{ ok: false, message: 'Chưa cấp được Prime — ' + ipErr(r) }, 200];
      await useAdd(env, 'primefree', sid); IPSVC_CD.set(key, Date.now());
      return [{ ok: true, price: 0, free_left: PRIME_FREE - pUsed - 1, message: 'Đã cấp Prime miễn phí · hôm nay còn ' + (PRIME_FREE - pUsed - 1) + '/' + PRIME_FREE + ' lần miễn phí.' }, 200];
    }
    if (Number(b && b.p) !== PRIME_PRICE && !(await primeAsked(sid, false))) {
      await primeAsked(sid, true);
      return [{ ok: false, ask: true, price: PRIME_PRICE, message: 'Hôm nay bạn đã dùng hết ' + PRIME_FREE + ' lần PRIME miễn phí — từ lần này thu ' + PRIME_PRICE + ' ULTRA mỗi lần. Bấm PRIME lần nữa trong 1 phút để trả ' + PRIME_PRICE + ' ULTRA và cấp Prime.' }, 200];
    }
    const rid = Date.now().toString(36) + Math.random().toString(36).slice(2, 7);
    const bad = await gdTake(env, sid, PRIME_PRICE, 'set Prime', 'vnut-prime-' + sid + '-' + rid);
    if (bad) return [{ ok: false, code: 'pay', message: bad }, 200];
    const r = await setp(), ok = r.status >= 200 && r.status < 300 && !(r.data && r.data.error);
    if (!ok) { const back = await gdGive(env, sid, PRIME_PRICE, 'hoàn tiền set Prime', 'vnut-primeback-' + sid + '-' + rid); return [{ ok: false, message: 'Chưa cấp được Prime — ' + ipErr(r) + (back ? ' · đã hoàn ' + PRIME_PRICE + ' ULTRA.' : ' · Trạm đã ghi lại để hoàn tiền.') }, 200]; }
    IPSVC_CD.set(key, Date.now());
    return [{ ok: true, price: PRIME_PRICE, message: 'Đã cấp Prime · trừ ' + PRIME_PRICE + ' ULTRA.' }, 200];
  }
  if (k === 'freeze') { const fz = !!(b && b.frozen); return say(await ipApi(env, 'POST', '/commands', { action: 'setgrowth', steamId: sid, frozen: fz }), fz ? 'Đã dừng tăng trưởng.' : 'Đã cho tăng trưởng tiếp.'); }
  if (k === 'unstuck') { // 13/12: GỠ KẸT KIỂU CŨ — trạm chuyển tiếp (v19) nhớ vị trí mọi người 2 giây/lần → đưa khủng long lùi về chỗ chính nó đứng
    // trước khi kẹt (cách chỗ kẹt >= 6 m, game tự tìm chỗ trống); đứng yên suốt 5 phút thì nâng lên 4 m tại chỗ. Không cần điểm dịch chuyển IslePilot.
    let r;
    try { r = await relayAdm(env, 'POST', '/adm/unstuck', 'sid=' + sid, 9000); } catch (e) { return [{ ok: false, message: 'Chưa nối được máy chủ để gỡ kẹt — thử lại sau ít phút.' }, 200]; }
    const j = r && r.json;
    if (!j) return [{ ok: false, message: 'Máy chủ chưa gỡ kẹt được (mã ' + (r ? r.status : 0) + ') — thử lại sau ít phút.' }, 200];
    if (!j.ok) return [{ ok: false, message: String(j.message || 'Máy chủ chưa gỡ kẹt được — thử lại sau vài giây.') }, 200];
    IPSVC_CD.set(key, Date.now());
    return [{ ok: true, how: j.how, message: j.how === 'back' ? 'Đã đưa khủng long lùi về chỗ cũ (' + Math.max(1, Number(j.back_s) || 0) + ' giây trước).' : 'Đã nâng khủng long lên khỏi chỗ kẹt.' }, 200];
  }
  if (k === 'food') return [{ ok: false, message: 'Server mới chưa có lệnh gỡ thức ăn kẹt.' }, 200];
  if (k === 'aby') { // 12/12: ô BUFF FULL ABY (thay GỠ THỨC ĂN KẸT) — làm đầy tinh bột / đạm / béo, trừ ABY_PRICE ULTRA; lệnh lỗi → hoàn tiền
    // 14/12: làm đầy bằng plugin trên VPS (trạm chuyển tiếp v28) — IslePilot chỉ còn dự phòng khi trạm chuyển tiếp / plugin chưa sẵn sàng
    { const w = await abyWait(); if (w > 0) return [{ ok: false, code: 'cooldown', retry_in: w, message: 'BUFF FULL ABY miễn phí, 15 phút dùng 1 lần — dùng lại sau ' + (w >= 60 ? Math.ceil(w / 60) + ' phút.' : w + ' giây.') }, 200]; }
    const rf = await relayFill(env, sid, ['diet']);
    let ok = !!(rf && rf.ok), why = rf && rf.hard ? rf.message : '';
    if (!ok && !why) {
      const c = await ipCareCmd(env, sid, { a: 'dino.fill_diet', b: {} });
      if (!c || c.err || c.maint || !c.cmd) why = (c && (c.err || c.maint)) || 'Chưa đọc được khủng long của bạn.';
      else { const r = await ipApi(env, 'POST', '/commands', c.cmd); ok = r.status >= 200 && r.status < 300 && !(r.data && r.data.error); if (!ok) why = ipErr(r); }
    }
    if (!ok) return [{ ok: false, message: 'Chưa làm đầy được — ' + why }, 200];
    IPSVC_CD.set(key, Date.now()); try { await env.KV.put('abycd:' + sid, String(Date.now()), { expirationTtl: 3600 }); } catch (e) {}
    return [{ ok: true, price: 0, message: 'Đã làm đầy dinh dưỡng (tinh bột, đạm, béo) · miễn phí · dùng lại sau 15 phút.' }, 200];
  }
  // 11/12 (z27): DỊCH CHUYỂN GIỮA NGƯỜI CHƠI bằng mã (friend teleport của IslePilot): A tạo mã, gửi cho B; B nhập mã → B bay tới chỗ A
  if (k === 'tpcode') {
    const r = await ipApi(env, 'POST', '/players/' + sid + '/teleport/friend-code', {});
    const d = r.data || {}, dd = d.data && typeof d.data === 'object' ? d.data : d;
    if (!(r.status >= 200 && r.status < 300) || d.error) return [{ ok: false, message: ipTpVi(ipErr(r)) }, 200];
    const c = String(dd.code || dd.friendCode || dd.friend_code || '').toUpperCase();
    if (!c) return [{ ok: false, message: 'Máy chủ chưa trả mã — thử lại.', raw: JSON.stringify(d).slice(0, 200) }, 200];
    const ex = Date.parse(dd.expiresAt || dd.expires_at || dd.validUntil || '');
    const ttl = Number(dd.ttlSeconds || dd.ttl_seconds || dd.expiresIn || dd.expires_in) || (isFinite(ex) ? Math.max(0, Math.round((ex - Date.now()) / 1000)) : 0);
    return [{ ok: true, code: c, expires_in: ttl || null }, 200];
  }
  if (k === 'tpredeem') {
    const code = String((b && b.code) || '').toUpperCase().replace(/[^A-Z0-9]/g, '').slice(0, 12);
    if (!code) return [{ ok: false, message: 'Nhập mã dịch chuyển trước.' }, 400];
    const r = await ipApi(env, 'POST', '/players/' + sid + '/teleport/redeem', { code });
    const ok = r.status >= 200 && r.status < 300 && !(r.data && r.data.error);
    if (ok) IPSVC_CD.set(key, Date.now());
    return [{ ok, message: ok ? 'Đã dịch chuyển tới chỗ người tạo mã.' : ipTpVi(ipErr(r)) }, 200];
  }
  return [{ ok: false, message: 'Không có dịch vụ này.' }, 400];
}
// z27: câu lỗi dịch chuyển của IslePilot → tiếng Việt (giữ nguyên câu lạ)
function ipTpVi(m) {
  const s = String(m || '');
  const L = [[/not\s*found|invalid|unknown code|no such/i, 'Mã không đúng hoặc đã hết hạn.'], [/expired/i, 'Mã đã hết hạn — nhờ người kia tạo mã mới.'], [/own code|yourself|same player/i, 'Không dùng được mã của chính mình.'],
    [/cooldown|too soon|wait/i, 'Đang trong thời gian chờ — thử lại sau.'], [/not (online|in[- ]game|ingame|connected)|offline/i, 'Người tạo mã hoặc bạn đang không ở trong game.'], [/combat/i, 'Đang dính combat — chưa dịch chuyển được.'],
    [/insufficient|not enough|balance|afford/i, 'Không đủ tiền (Ultra) để dịch chuyển.'], [/growth|juvenile|adult/i, 'Khủng long không đủ điều kiện trưởng thành để dịch chuyển.'], [/PLAN_NO_FEATURE|plan/i, 'Server chưa có dịch chuyển bằng mã.']];
  for (const [re, vi] of L) if (re.test(s)) return vi;
  return s;
}
// ===== 26/12 (chủ server 00:13 chốt "mẫu 1"): NGOẠI HÌNH CỦA MÌNH =====
// Bảng màu trong app → /v1/da → trạm chuyển tiếp v61 (/adm/da) → da.lua trên server: đổi da con đang sống bằng lệnh của chính game, thấy liền trên con vật.
//   mo   đọc da đang mang (nhớ lại làm "da cũ"), gói, các bộ đã lưu        dat  đổi da, app gửi liên tục lúc kéo màu (chỉ vùng nào đổi, vùng khác null)
//   giu  như dat, chốt lại                                                goc  trả da cũ        phai  1 vùng đổi qua lại giữa 2 màu        bo  lưu các bộ màu
// Plugin chưa mở cho người này / chưa chạy → code 'cu': app dùng trang ngoại hình cũ.
const DA_KEY = ['body', 'markings', 'flank', 'underbelly', 'detail1', 'eyes', 'teeth', 'mouth', 'claws', 'male_display']; // đúng thứ tự plugin
const DA_VUNG = ['than', 'hoavan', 'hong', 'bung', 'chitiet', 'mat', 'rang', 'mieng', 'mong', 'phodien'];
const DA_BO = 5;
const DAS = new Map(); // sid → { goc (chuỗi da cũ), nay (da đang mang), con, cls, at }
const daHit = new Map();
function daLimited(ip) { const m = Math.floor(Date.now() / 60e3), k = ip + ':' + m, n = (daHit.get(k) || 0) + 1; daHit.set(k, n); if (daHit.size > 5000) daHit.clear(); return n > 1500; } // kéo màu ~6 lần / giây, riêng với giới hạn chung của app
function daDoc(s) { // chuỗi plugin: bIsFemale;biến thể;hoạ tiết;chủ đề;10 màu;mã da;loài;tên con
  const a = String(s || '').split(';'); if (a.length < 17) return null;
  const c = a.slice(4, 14).map((x) => x.split(',').map(Number)); if (c.some((x) => x.length !== 3 || x.some((y) => !isFinite(y)))) return null;
  return { f: a[0] === '1' ? 1 : 0, v: Number(a[1]) || 0, p: Number(a[2]) || 0, t: Number(a[3]) || 0, c, ma: a[14], cls: a[15], con: a[16] };
}
async function daGoi(env, sid, v, d) {
  if (!env.RCON_PASS) return { ok: false, code: 'relay' };
  try { const r = await relayAdm(env, 'POST', '/adm/da', 'sid=' + sid + '\nv=' + v + '\nd=' + (d || ''), 4000), j = r && r.json; return j && typeof j === 'object' ? j : { ok: false, code: 'relay' }; } catch (e) { return { ok: false, code: 'relay' }; }
}
const daCu = (c) => /^(chua_mo|no_plugin|not_found|relay|tat|bad_sig)$/.test(String(c || '')); // chưa dùng được đường mới
const DA_LOI = { khong_con: 'Chưa thấy khủng long đang sống của bạn trên đảo.', khac_con: 'Bạn đã đổi sang con khác. Mở lại bảng màu.', timeout: 'Máy chủ chưa trả lời. Thử lại.', day: 'Đang có quá nhiều người dùng phai màu. Thử lại sau.', dautruong: DT_MSG };
function daHong(j) { const c = String((j && j.code) || 'loi'); return daCu(c) ? { ok: false, code: 'cu', message: 'Bảng màu đang bảo trì.' } : { ok: false, code: c, message: DA_LOI[c] || 'Chưa đổi được da. Thử lại.' }; }
const daPlusMem = new Map();
async function daPlus(env, sid) { // có gói Skin Nâng Cao / Gói Cao Cấp (hoặc chủ server) → biến thể, hoạ tiết, chủ đề, phai màu, kiểu màu, nhập mã
  const c = daPlusMem.get(sid); if (c && Date.now() - c.at < 60e3) return c.v;
  const S = await getSec(env), now = Date.now() / 1000; let v = (S.owners || []).includes(sid) || sid === KT_OWNER;
  if (!v) v = (await memListGet(env)).some((m) => m && m.sid === sid && m.e > now && (m.k === 'skin' || m.k === 'vip'));
  if (daPlusMem.size > 3000) daPlusMem.clear(); daPlusMem.set(sid, { at: Date.now(), v }); return v;
}
function daMau(x, plus, i) { // [r,g,b] tuyến tính, i = vùng thứ mấy. Gói nâng cao được số vượt mức: 6 vùng da tới ±20000 (số càng lớn mảng màu càng liền, mép càng sắc), mắt / răng / miệng / móng ±8 (khớp da.lua bản 5)
  if (!Array.isArray(x) || x.length < 3) return null;
  const m = i >= 5 && i <= 8 ? 8 : 20000, lo = plus ? -m : 0, hi = plus ? m : 1, y = [0, 1, 2].map((i) => Number(x[i])); return y.some((z) => !isFinite(z)) ? null : y.map((z) => Math.max(lo, Math.min(hi, z)));
}
function daLenh(b, plus, nay) { // → { d: chuỗi cho plugin, out: 10 màu sau khi đổi (soi skin bang) }
  const C = Array.isArray(b.c) ? b.c : []; if (C.length !== 10) return null;
  const a = [], out = {};
  for (let i = 0; i < 10; i++) { if (C[i] == null) { a.push('-'); if (nay) out[DA_KEY[i]] = nay.c[i]; continue; } const m = daMau(C[i], plus, i); if (!m) return null; a.push(m.map((z) => z.toFixed(4)).join(',')); out[DA_KEY[i]] = m; }
  const so = (v, hi) => (plus && v != null && isFinite(Number(v)) ? String(Math.max(0, Math.min(hi, Math.round(Number(v))))) : '-');
  return { d: ['-', so(b.v, 20), so(b.p, 5), so(b.t, 20)].concat(a, ['', '', String((b.con || (nay && nay.con)) || '').replace(/[^A-Za-z0-9_]/g, '').slice(0, 80)]).join(';'), out };
}
let daDbOk = null;
async function daDb(env) { const db = await gdDb(env); if (!db) return null; if (!daDbOk) daDbOk = db.prepare('CREATE TABLE IF NOT EXISTS da_bo (sid TEXT PRIMARY KEY, j TEXT NOT NULL, at INTEGER NOT NULL)').run().catch((e) => { daDbOk = null; throw e; }); await daDbOk; return db; }
function daBoSach(L) { // các bộ đã lưu: chỉ giữ số, tối đa DA_BO bộ
  const r = []; for (const x of Array.isArray(L) ? L : []) { if (r.length >= DA_BO) break; if (!x || !Array.isArray(x.c) || x.c.length !== 10) continue; const c = x.c.map((y, i) => daMau(y, true, i)); if (c.some((y) => !y)) continue; const n = (v, hi) => Math.max(0, Math.min(hi, Math.round(Number(v) || 0))); r.push({ c: c.map((y) => y.map((z) => Math.round(z * 1e4) / 1e4)), v: n(x.v, 20), p: n(x.p, 5), t: n(x.t, 20) }); }
  return r;
}
async function daGhi(env, sid, own, cls, fem) { // sổ "đang mang skin bang": rời bang thì con đó về skin mặc định
  try { const db = await gdDb(env); if (!db) return; if (own) await db.prepare('INSERT INTO gd_skinx (sid, gid, cls, fem, at, pend) VALUES (?, ?, ?, ?, ?, 0) ON CONFLICT(sid) DO UPDATE SET gid = excluded.gid, cls = excluded.cls, fem = excluded.fem, at = excluded.at, pend = 0').bind(sid, own, cls, fem ? 1 : 0, gdNow()).run(); else await db.prepare('DELETE FROM gd_skinx WHERE sid = ?').bind(sid).run(); } catch (e) {}
}
const daBangMem = new Map();
async function daBang(env, sid) { // 26/12: trưởng / phó bang mở bảng màu để chỉnh skin bang → mã bang (0 = không phải). Nhớ 60 giây, lúc kéo màu không hỏi lại
  const c = daBangMem.get(sid); if (c && Date.now() - c.at < 60e3) return c.v;
  let v = 0; try { const db = await gdDb(env), m = db && (await db.prepare('SELECT m.gid AS gid, m.rk AS rk FROM gd_m m JOIN gd_g g ON g.id = m.gid AND g.dead = 0 WHERE m.sid = ?').bind(sid).first()); if (m && m.rk >= 1) v = m.gid; } catch (e) {}
  if (daBangMem.size > 3000) daBangMem.clear(); daBangMem.set(sid, { at: Date.now(), v }); return v;
}
async function daApi(env, pl, b) {
  const sid = String(pl.s), op = String((b && b.op) || ''), plus0 = await daPlus(env, sid), bang = b && b.bang && (op === 'mo' || op === 'dat') ? await daBang(env, sid) : 0, plus = plus0 || !!bang; let M = DAS.get(sid); // bang: chỉ lúc xem thử trên con đang chơi (mở, đổi màu); giữ da / phai màu vẫn theo gói của chính người đó
  if (op === 'mo') {
    const j = await daGoi(env, sid, 'xem', ''); if (!j.ok) return [daHong(j), 200];
    const x = daDoc(j.da); if (!x) return [daHong({ code: 'loi' }), 200];
    if (DAS.size > 2000) DAS.clear(); DAS.set(sid, { goc: j.da, nay: x, con: x.con, cls: x.cls, at: Date.now() });
    { const w = GSKW.st.get(sid); if (w) { w.pend = 0; w.conf = 0; } } // đang tự tô → Trạm thôi tự áp skin bang cho con này
    let bo = []; try { const db = await daDb(env), r = db && (await db.prepare('SELECT j FROM da_bo WHERE sid = ?').bind(sid).first()); if (r) bo = daBoSach(JSON.parse(r.j)); } catch (e) {}
    return [{ ok: true, sk: { f: x.f, v: x.v, p: x.p, t: x.t, c: x.c }, cls: x.cls, con: x.con, plus: !!plus, bang: bang || undefined, bo }, 200];
  }
  if (op === 'bo') {
    const L = daBoSach(b.L); try { const db = await daDb(env); if (!db) throw 0; await db.prepare('INSERT INTO da_bo (sid, j, at) VALUES (?, ?, ?) ON CONFLICT(sid) DO UPDATE SET j = excluded.j, at = excluded.at').bind(sid, JSON.stringify(L), Date.now()).run(); } catch (e) { return [{ ok: false, message: 'Chưa lưu được bộ màu. Thử lại.' }, 200]; }
    return [{ ok: true, n: L.length }, 200];
  }
  if (!M) { // Trạm vừa khởi động lại giữa chừng → đọc lại da đang mang
    const j = await daGoi(env, sid, 'xem', ''); if (!j.ok) return [daHong(j), 200]; const x = daDoc(j.da); if (!x) return [daHong({ code: 'loi' }), 200];
    M = { goc: null, nay: x, con: x.con, cls: x.cls, at: Date.now() }; DAS.set(sid, M);
  }
  if (b.con && M.con && String(b.con) !== M.con) return [daHong({ code: 'khac_con' }), 200];
  if (op === 'dat' || op === 'giu') {
    const L = daLenh(b, plus, M.nay); if (!L) return [{ ok: false, code: 'sai', message: 'Sai dữ liệu màu.' }, 200];
    const gk = await gskCheck(env, sid, L.out, bang); if (gk.m) return [{ ok: false, code: 'gskin', message: gk.m }, 200]; // màu độc quyền của bang khác
    const j = await daGoi(env, sid, 'dat', L.d); if (!j.ok) return [daHong(j), 200];
    const x = j.code === 'bo' ? null : daDoc(j.da); if (x) M.nay = x; M.at = Date.now();
    if (op === 'giu') { M.goc = j.da || M.goc; gskMark(sid, M.cls, !!M.nay.f, false); await daGhi(env, sid, gk.own || 0, M.cls, M.nay.f); }
    return [{ ok: true, code: j.code || 'ok' }, 200];
  }
  if (op === 'goc') {
    let d = M.goc; if (!d) { const L = daLenh(Object.assign({}, b, { con: M.con }), true, M.nay); if (!L) return [{ ok: false, code: 'sai', message: 'Không còn nhớ da cũ.' }, 200]; const gk = await gskCheck(env, sid, L.out); if (gk.m) return [{ ok: false, code: 'gskin', message: gk.m }, 200]; d = L.d; }
    const j = await daGoi(env, sid, 'goc', d); if (!j.ok) return [daHong(j), 200];
    const x = daDoc(j.da); if (x) M.nay = x; return [{ ok: true, sk: x ? { f: x.f, v: x.v, p: x.p, t: x.t, c: x.c } : null }, 200];
  }
  if (op === 'phai') {
    if (!plus0) return [{ ok: false, code: 'goi', message: 'Phai màu có trong Gói Cao Cấp.' }, 200];
    if (b.tat) { const j = await daGoi(env, sid, 'phai', 'tat'); return [j.ok ? { ok: true } : daHong(j), 200]; }
    const o = DA_VUNG[Number(b.o)], x = daMau(b.a, true, Number(b.o)), y = daMau(b.b, true, Number(b.o)), ms = Math.max(400, Math.min(20000, Math.round(Number(b.ms) || 2000))); if (!o || !x || !y) return [{ ok: false, code: 'sai', message: 'Sai dữ liệu màu.' }, 200];
    const j = await daGoi(env, sid, 'phai', [o, x.map((z) => z.toFixed(4)).join(','), y.map((z) => z.toFixed(4)).join(','), ms].join(';')); return [j.ok ? { ok: true } : daHong(j), 200];
  }
  return [{ ok: false, message: 'Sai lệnh.' }, 400];
}
// mọi chỗ đổi da khác của Trạm (skin bang, tự áp skin bang, về skin mặc định, trang ngoại hình cũ): plugin của mình trước, chưa dùng được thì nhờ IslePilot như cũ
async function daAp(env, sid, p) {
  if (!p.anim) {
    const so = (v, hi) => String(Math.max(0, Math.min(hi, Math.round(Number(v) || 0))));
    const d = [typeof p.female === 'boolean' ? (p.female ? '1' : '0') : '-', so(p.variation, 20), so(p.pattern, 5), so(p.theme, 20)].concat(DA_KEY.map((k, i) => { const m = daMau((p.x && p.x[k]) || p[k], true, i); return m ? m.map((z) => z.toFixed(4)).join(',') : '-'; })).join(';');
    const j = await daGoi(env, sid, 'dat', d);
    if (j.ok) return { status: 200, data: { ok: true, nguon: 'vnut' } };
    if (j.code === 'khong_con') return { status: 409, data: { error: 'PLAYER_OFFLINE', message: DA_LOI.khong_con } };
  }
  if (p.x) { p = Object.assign({}, p); delete p.x; }
  return ipApi(env, 'POST', '/players/' + sid + '/skin/apply', { payload: p });
}

// 10/12 (z32): NGOẠI HÌNH trong app → áp skin qua IslePilot (miễn phí, chủ server quyết). Chỉ áp cho con của chính người chơi.
const IPSKIN_KEYS = ['body', 'markings', 'flank', 'underbelly', 'detail1', 'eyes', 'male_display', 'teeth', 'mouth', 'claws'];
async function ipSkin(env, pl, b) {
  const sid = String(pl.s), key = sid + ':skin', last = IPSVC_CD.get(key) || 0;
  if (Date.now() - last < 10e3) return [{ ok: false, message: 'Đợi vài giây rồi áp lại.' }, 200];
  const p = (b && b.payload) || {}, cls = String(p.class || '');
  if (!/^BP_[A-Za-z0-9]{2,40}_C$/.test(cls)) return [{ ok: false, message: 'Chưa biết loài khủng long.' }, 400];
  const int = (v, hi) => Math.max(0, Math.min(hi, Math.round(Number(v) || 0)));
  const out = { class: cls, female: !!p.female, variation: int(p.variation, 20), pattern: int(p.pattern, 5), theme: int(p.theme, 20) };
  for (const k of IPSKIN_KEYS) {
    const a = Array.isArray(p[k]) ? p[k] : null;
    if (!a) continue;
    out[k] = [0, 1, 2].map((i) => Math.max(0, Math.min(1, Number(a[i]) || 0))).concat([1]);
  }
  // 14/12 (z163): VÙNG PHAI MÀU của trình chỉnh skin (anim) — màu vùng đó đổi qua lại giữa a ↔ b theo chu kỳ periodMs
  const an = p.anim;
  if (an && typeof an === 'object' && /^(body|markings|flank|underbelly|detail|display|eyes|teeth|mouth|claws)$/.test(String(an.channel || ''))) {
    const col = (x) => (Array.isArray(x) ? [0, 1, 2].map((i) => Math.max(0, Math.min(1, Number(x[i]) || 0))).concat([1]) : null);
    const A = col(an.a), B = col(an.b);
    if (A && B) out.anim = { channel: String(an.channel), a: A, b: B, periodMs: Math.max(200, Math.min(20000, Math.round(Number(an.periodMs) || 2000))) };
  }
  const gk = await gskCheck(env, sid, out); if (gk.m) return [{ ok: false, code: 'gskin', message: gk.m }, 200]; // 13/12: bộ màu skin bang độc quyền
  const r = await daAp(env, sid, out);
  const ok = r.status >= 200 && r.status < 300 && !(r.data && r.data.error);
  if (ok) IPSVC_CD.set(key, Date.now());
  if (ok) { try { const db = await gdDb(env); if (db) { if (gk.own) await db.prepare('INSERT INTO gd_skinx (sid, gid, cls, fem, at, pend) VALUES (?, ?, ?, ?, ?, 0) ON CONFLICT(sid) DO UPDATE SET gid = excluded.gid, cls = excluded.cls, fem = excluded.fem, at = excluded.at, pend = 0').bind(sid, gk.own, cls, out.female ? 1 : 0, gdNow()).run(); else await db.prepare('DELETE FROM gd_skinx WHERE sid = ?').bind(sid).run(); } } catch (e) {} } // 13/12: tự đổi skin khác → khỏi đổi về mặc định khi rời bang
  return [{ ok, message: ok ? 'Đã áp skin lên khủng long.' : gskScopeErr(r) ? 'Chưa áp được skin lúc này — máy chủ chưa mở quyền áp skin. Thử lại sau ít phút.' : ((r.data && (r.data.message || r.data.error)) || ('Máy chủ từ chối (' + r.status + ').')) }, 200];
}
// chẩn đoán (chỉ chủ server): xem dạng dữ liệu IslePilot trả về để làm pop-up sát thương / kho xe
async function ipDiag(env, pl) {
  if (String(pl.s) !== KT_OWNER) return [{ ok: false, message: 'Chỉ chủ server.' }, 403];
  const sid = String(pl.s), cut = (x, n) => { const t = JSON.stringify(x); return t.length > n ? t.slice(0, n) + '…' : t; };
  const out = { ok: true, key: !!env.ISLEPILOT_API_KEY };
  const L = [['server', '/server', 1500], ['player', '/players/' + sid, 4000], ['garage', '/players/' + sid + '/garage', 2500], ['combat', '/combat-log', 3500], ['kill', '/killfeed', 1500], ['wallet', '/players/' + sid + '/wallet', 1200], ['list', '/players', 2500]];
  for (const [k, p, n] of L) { const r = await ipApi(env, 'GET', p); out[k] = r.status + ' ' + cut(r.data, n); }
  // đo độ tươi: 6 lần, cách 1 giây — IslePilot (lastSeenAt, vị trí, yaw) so với RCON
  const ser = [];
  for (let i = 0; i < 6; i++) {
    const [r, t] = await Promise.all([ipApi(env, 'GET', '/players'), pdShared(env).catch(() => '')]);
    const a = r.data && (r.data.players || r.data), P = ipFind(Array.isArray(a) ? a : [], sid), q = P && P.position;
    const line = String(t || '').split(/\r?\n/).find((l) => l.indexOf(sid) >= 0) || '', m = line.match(/Location:\s*X=(-?[\d.]+)\s+Y=(-?[\d.]+)/);
    ser.push({ now: Date.now(), ipSeen: P && P.lastSeenAt, ipx: q && Math.round(q.x), ipy: q && Math.round(q.y), yaw: q && q.yaw, rcAt: pdS.at, rcx: m && Math.round(+m[1]), rcy: m && Math.round(+m[2]) });
    await new Promise((res) => setTimeout(res, 1000));
  }
  out.series = ser;
  return [out, 200];
}

// danh sách người chơi online của IslePilot (có vị trí + hướng mặt yaw) — 1 lệnh chung / 2 giây cho cả server (cache Cloudflare)
async function ipPlayers(env) { return ipFly('players', () => ipPlayers0(env)); }
async function ipPlayers0(env) {
  const ck = new Request('https://tram-cache.vnut/ip/players'), c = caches.default;
  let old = null; // 11/12 (z60): 3 giây / lần (trước 2 giây); IslePilot đang báo quá tải → dùng tạm bản cũ (tối đa 30 giây)
  try { const hit = await c.match(ck); if (hit) { const at = Number(hit.headers.get('x-at') || 0), j = await hit.json(); if (Date.now() - at < (env.RCON_PASS ? 15000 : 5000)) return j; if (Date.now() - at < 120000) old = j; } } catch (e) {} // 13/12 tối: 15 giây khi có RCON qua VPS (trước 5)
  if (await ipIsHot()) return old; // 13/12 tối: IslePilot báo quá tải (429) → không hỏi thêm, dùng bản cũ (≤ 2 phút) hoặc chịu thiếu — trước: hết bản cũ là hỏi tiếp → quá tải kéo dài
  if (old && !(await ipLock('players', 2500))) return old; // z46: yêu cầu khác đang làm mới
  const r = await ipApi(env, 'GET', '/players');
  if (r.status !== 200 || !r.data) return old;
  const d = r.data, arr = Array.isArray(d) ? d : (d.players || d.data || d.online || []);
  try { await c.put(ck, new Response(JSON.stringify(arr), { headers: { 'Cache-Control': 'max-age=300', 'x-at': String(Date.now()), 'content-type': 'application/json' } })); } catch (e) {}
  return arr;
}
function ipFind(arr, sid) { return (arr || []).find((p) => p && String(p.steamId || p.steam_id || p.id) === String(sid)) || null; }

// ---------- 10/12: POP-UP SÁT THƯƠNG từ combat-log của IslePilot ----------
// Trạm hỏi IslePilot 1 lần / 1,5 giây cho cả server (lấy các cú mới hơn cú cuối đã có), lưu 300 cú gần nhất trong cache Cloudflare;
// mỗi app chỉ nhận cú đánh có CHÍNH người chơi đó (đánh hoặc bị đánh).
async function ipHitsShared(env) { return ipFly('hits', () => ipHitsShared0(env)); }
/* 13/12 tối: SỔ CÚ ĐÁNH + HẠ GỤC lấy từ trạm chuyển tiếp trên VPS (relay v22, GET /adm/feed) thay cho nhật ký combat / bảng tin
   của IslePilot (IslePilot chỉ cho 120 lần/phút cả server). Trạm chuyển tiếp chưa có (bản cũ trả 404) hoặc lỗi → 30 giây sau mới thử lại,
   trong lúc đó dùng IslePilot như cũ. Giờ cú đánh đổi sang giờ Trạm (bù lệch đồng hồ VPS). */
let RFEED_DOWN = 0;
async function relayFeed(env) {
  if (!env.RCON_PASS || Date.now() - RFEED_DOWN < 30000) return null;
  const ck = new Request('https://tram-cache.vnut/relay/feed'), c = caches.default;
  let st = null; try { const h = await c.match(ck); if (h) st = await h.json(); } catch (e) {}
  if (st && Date.now() - st.at < 2000) return st;
  if (st && Date.now() - st.at < 15000 && !(await ipLock('rfeed', 1500))) return st;
  try {
    const r = await relayAdm(env, 'GET', '/adm/feed?after=' + encodeURIComponent(String((st && st.last) || 0)), '', 3000), j = r && r.json;
    if (!j || !j.ok) throw new Error('relay ' + (r ? r.status : 0));
    const now = Date.now(), sk = now - (Number(j.now) || now);
    const old = (st && st.rows) || [], seen = new Set(old.map((x) => x.id));
    const add = (Array.isArray(j.hits) ? j.hits : []).filter((h) => h && h.id != null && !seen.has(String(h.id)))
      .map((h) => ({ id: String(h.id), t: (Number(h.t) || now - sk) + sk, a: String(h.a || ''), v: String(h.v || ''), d: Math.round(Number(h.d) || 0), k: !!h.k, s: now }));
    let nm = Object.assign({}, (st && st.nm) || {}, j.nm || {}); if (Object.keys(nm).length > 600) nm = j.nm || {};
    const st2 = { at: now, last: String(j.last || (st && st.last) || 0), rows: old.concat(add).slice(-300), kills: (Array.isArray(j.kills) ? j.kills : []).map((k) => Object.assign({}, k, { t: (Number(k.t) || now - sk) + sk })), nm };
    try { await c.put(ck, new Response(JSON.stringify(st2), { headers: { 'Cache-Control': 'max-age=600', 'content-type': 'application/json' } })); } catch (e) {}
    return st2;
  } catch (e) { RFEED_DOWN = Date.now(); return null; }
}
async function ipHitsShared0(env) {
  { const rf = await relayFeed(env).catch(() => null); if (rf) return rf.rows; } // 13/12 tối: trạm chuyển tiếp VPS trước, IslePilot chỉ khi VPS lỗi
  const ck = new Request('https://tram-cache.vnut/ip/hits'), c = caches.default;
  let st = null; try { const hit = await c.match(ck); if (hit) st = await hit.json(); } catch (e) {}
  if (st && Date.now() - st.at < 8000) return st.rows; // 13/12 tối: 8 giây (trước 5) // z46: 5 giây (số tức thì đi qua trạm VPS) — 11/12 (z60): 3 giây (trước 1 giây — ăn gần nửa hạn mức IslePilot 120 lần/phút); số tức thì đã có trạm VPS
  if (st && (await ipIsHot())) return st.rows;
  if (st && Date.now() - st.at < 60000 && !(await ipLock('hits', 2500))) return st.rows; // z46 · 13/12: 1 phút
  const rows = (st && st.rows) || [], last = rows.length ? rows[rows.length - 1].id : '';
  const r = await ipApi(env, 'GET', '/combat-log' + (last ? '?after=' + encodeURIComponent(last) : ''));
  if (r.status === 200 && r.data && Array.isArray(r.data.hits)) {
    const seen = new Set(rows.map((x) => x.id));
    const add = r.data.hits.filter((h) => h && h.id != null && !seen.has(String(h.id))).map((h) => ({ id: String(h.id), t: Date.parse(h.at) || Date.now(), a: h.attackerSteamId ? String(h.attackerSteamId) : '', v: h.victimSteamId ? String(h.victimSteamId) : '', d: Math.round(Number(h.damage) || 0), k: !!h.killed, s: Date.now() })); // s = lúc Trạm thấy cú đánh (đo độ trễ IslePilot)
    add.sort((x, y) => (BigInt(x.id) < BigInt(y.id) ? -1 : 1));
    const all = rows.concat(add).slice(-300);
    try { await c.put(ck, new Response(JSON.stringify({ at: Date.now(), rows: all }), { headers: { 'Cache-Control': 'max-age=600', 'content-type': 'application/json' } })); } catch (e) {}
    return all;
  }
  return rows;
}
async function ipHitsApi(env, pl, b) {
  if (!env.ISLEPILOT_API_KEY) return [{ ok: false, code: 'no_key' }, 503];
  const sid = String(pl.s), after = String((b && b.after) || '');
  const rows = await ipHitsShared(env);
  const big = (x) => { try { return BigInt(x); } catch (e) { return 0n; } };
  const mine = rows.filter((h) => (h.a === sid || h.v === sid) && (after ? big(h.id) > big(after) && Date.now() - h.t < 120000 : Date.now() - h.t < 8000)); // 13/12 tối: đổi nguồn (VPS ↔ IslePilot) không hiện lại cú cũ
  const cur = rows.length ? rows[rows.length - 1].id : after;
  return [{ ok: true, now: Date.now(), cursor: cur, hits: mine.map((h) => ({ id: h.id, t: h.t, s: h.s || null, d: h.d, o: h.a === sid, k: h.k, p: !!(h.a && h.v && h.a !== h.v) })) }, 200]; // z60: p = đánh nhau giữa 2 người chơi
}

// ---------- 10/12: VÉ VÀO trạm chuyển tiếp sát thương trên VPS (plugin UE4SS bắt cú đánh ngay trên server) ----------
// App xin vé ở đây (kèm mã kích hoạt như mọi lệnh khác) → nối thẳng tới VPS, VPS kiểm chữ ký vé bằng khoá công khai /v1/relaypub.
// Vé chỉ chứa Steam ID + hạn 10 phút → lộ vé cũng chỉ xem được số sát thương của người đó trong 10 phút. Khoá riêng, không dùng chung khoá bán hàng.
const RELAY_URL = 'http://103.110.32.184:7790/hits';
let relayMem = null;
async function relayKey(env) {
  if (relayMem) return relayMem;
  if (!env.KV) return null;
  let j = null; try { j = await env.KV.get('relaykey', 'json'); } catch (e) { return null; }
  if (!j) {
    const kp = await crypto.subtle.generateKey({ name: 'ECDSA', namedCurve: 'P-256' }, true, ['sign', 'verify']);
    const k = await crypto.subtle.exportKey('jwk', kp.privateKey);
    try { await env.KV.put('relaykey', JSON.stringify({ x: k.x, y: k.y, d: k.d, at: Date.now() })); } catch (e) { return null; }
    try { j = await env.KV.get('relaykey', 'json'); } catch (e) {} // đọc lại: 2 nơi cùng tạo thì dùng chung bản đã lưu
    if (!j) j = { x: k.x, y: k.y, d: k.d };
  }
  const priv = await crypto.subtle.importKey('jwk', { kty: 'EC', crv: 'P-256', x: j.x, y: j.y, d: j.d, ext: true }, { name: 'ECDSA', namedCurve: 'P-256' }, false, ['sign']);
  relayMem = { priv, x: j.x, y: j.y };
  return relayMem;
}
// 11/12 (z29): DANH SÁCH LOÀI ĐANG CHƠI ĐƯỢC TRÊN SERVER (RCON playables) cho bảng "Chọn loài để spawn tự động" — nhớ 6 giờ (cả server dùng chung → gần như không tốn RCON)
let spMem = null;
// 11/12 (z36): QUÀ KHỦNG LONG MIỄN PHÍ — ai cũng nhận được, mãi mãi. Khủng long lấy từ Shop dino IslePilot (chủ server thêm loài + 88% ở mục Shop).
// Mỗi ngày nhận tối đa L con (thường 2, thứ Bảy / Chủ nhật do chủ server đặt, vd 20 — KV 'giftcfg'), mỗi loài tối đa ceil(L / số loài) con
// (L = 2 với 2 loài → mỗi loài 1 con). Người nhận tự chọn 4 đột biến → Trạm nhớ (KV gpend:<sid>), lấy con đó ra khỏi kho
// là app tự cộng 4 đột biến (op 'mut'). Con có giá → Trạm bù đúng giá vào ví rồi mua giúp (người chơi không mất ULTRA).
const GIFT_VIP_N = 4;
async function giftCfg(env) { let c = null; try { c = await env.KV.get('giftcfg', 'json'); } catch (e) {} return { wd: c && c.wd >= 0 ? Math.floor(c.wd) : 2, we: c && c.we >= 0 ? Math.floor(c.we) : 2, vip: c && c.vip >= 0 ? Math.floor(c.vip) : GIFT_VIP_N, on: !(c && c.on === false), off: c && Array.isArray(c.off) ? c.off.map(String) : [] }; } // 23/12: on / off / vip đặt trong app quản lý
const giftWeekend = () => { const d = new Date(Date.now() + 7 * 3600e3).getUTCDay(); return d === 0 || d === 6; };
const giftK = (x) => String(x || '').toLowerCase().replace(/[^a-z]/g, '');
async function giftApi(env, pl, b) {
  if (!env.KV) return [{ ok: false, message: 'Trạm chưa sẵn sàng.' }, 503];
  const sid = String(pl.s), day = gDay(), k = 'gift:' + day + ':' + sid, op = String((b && b.op) || '');
  let S0 = null; try { S0 = await env.KV.get(k, 'json'); } catch (e) {} const S = S0 && typeof S0 === 'object' ? S0 : { n: Number(S0) || 0, by: {} }; S.by = S.by || {};
  const C = await giftCfg(env), we = giftWeekend(), L0 = we ? C.we : C.wd;
  // 17/12 (chủ server): người có Gói Cao Cấp 999 (còn hạn) nhận 4 con/ngày, người khác giữ như cài đặt (2 con)
  let gVip = false; try { gVip = await dgIsVip(env, sid); } catch (e) {}
  const L = !C.on ? 0 : gVip ? Math.max(L0, C.vip) : L0;
  const pk = 'gpend:' + sid; let P = []; try { P = (await env.KV.get(pk, 'json')) || []; } catch (e) {}
  if (op === 'mut') { // lấy con quà ra khỏi kho → cộng 4 đột biến đã chọn
    const sp = giftK(b && b.sp), i = P.findIndex((x) => { const a = giftK(x.sp); return Array.isArray(x.m) && x.m.length && a && sp && (a === sp || a.includes(sp) || sp.includes(a)); }); // z48: quà mới không có đột biến tự chọn
    if (i < 0) return [{ ok: false, code: 'none', message: 'Không có đột biến quà nào chờ cho loài này.' }, 200];
    const w = throttle('giftm:' + sid, 15000); if (w) return [{ ok: false, code: 'too_soon', retry_in: w, message: 'Chờ ' + w + ' giây.' }, 429];
    // 19/12 22:25 (chủ server): quà cho TỰ CHỌN đột biến lại. Con quà trong Shop có sẵn bộ đột biến mặc định (f) → chỉ đổi khi con đang chơi
    // còn đúng bộ mặc định đó (hoặc 4 ô chính trống) — không đụng vào con cùng loài khác của người chơi. Gửi đủ 16 ô (giữ nguyên cha mẹ / tổ tiên).
    const r0 = await ipApi(env, 'GET', '/players/' + sid), P0 = r0.data && (r0.data.data || r0.data.player || r0.data), ms0 = P0 && ((P0.dino && P0.dino.mutationSlots) || P0.mutationSlots);
    if (!ms0) return [{ ok: false, code: 'wait', message: 'Chưa đọc được đột biến con đang chơi.' }, 200];
    const C0 = mgSlots(ms0), setK = (a) => a.filter(Boolean).map(giftK).sort().join(','), f0 = Array.isArray(P[i].f) ? P[i].f : [];
    if (setK(C0.active) !== '' && setK(C0.active) !== setK(f0)) return [{ ok: false, code: 'not_gift', message: 'Con đang chơi không phải con quà (đột biến đã khác bộ mặc định).' }, 200];
    const rm = await ipApi(env, 'POST', '/commands', { action: 'mutations', steamId: sid, active: rbNone(P[i].m.slice(0, 4)), parent: rbNone(C0.parent), elderA: rbNone(C0.elderA), elderB: rbNone(C0.elderB) });
    if (!(rm.status >= 200 && rm.status < 300 && !(rm.data && rm.data.error))) return [{ ok: false, message: 'Chưa ghi được đột biến (' + ipErr(rm) + ').' }, 502];
    const done = P.splice(i, 1)[0]; await env.KV.put(pk, JSON.stringify(P), { expirationTtl: 60 * 86400 });
    return [{ ok: true, sp: done.sp, m: done.m, message: 'Đã cộng 4 đột biến quà cho ' + done.sp + '.' }, 200];
  }
  // 15/12: chủ server đổi — MỌI NGƯỜI đều nhận bản 88% như Gói Cao Cấp (trước đó người không có gói chỉ nhận bản 75%)
  const sh0 = await ipShopDinos(env), sh = { list: C.on ? giftPick(sh0.list, true).filter((x) => !C.off.includes(giftK(x.sp))) : [], err: sh0.err };
  const cap = Math.max(1, Math.ceil(L / Math.max(1, sh.list.length)));
  const items = sh.list.map((x) => ({ id: x.id, name: x.name, sp: x.sp, growth: x.growth, got: S.by[x.id] || 0, muts: x.muts || [], prime: !!x.prime, pick: true }));
  const base = { max: L, left: Math.max(0, L - S.n), cap, weekend: we, cfg: C, pend: P.filter((x) => Array.isArray(x.m) && x.m.length).map((x) => ({ sp: x.sp, m: x.m, f: x.f || [] })), items };
  if (op !== 'claim') return [Object.assign({ ok: true, err: items.length ? '' : !C.on ? 'Khủng long miễn phí mỗi ngày đang tạm dừng — quay lại sau nhé.' : (sh.err ? 'Máy chủ đang bận — đóng rồi mở lại sau vài giây.' : 'Chưa có khủng long nào để nhận — quay lại sau nhé.') }, base), 200];
  if (S.n >= L) return [Object.assign({ ok: false, code: 'used', message: 'Hôm nay bạn đã nhận đủ ' + L + ' con — 0h mai nhận tiếp nhé.' }, base), 200];
  const it = sh.list.find((x) => x.id === String((b && b.id) || ''));
  if (!it) return [{ ok: false, message: 'Khủng long này không còn trong danh sách quà.' }, 404];
  if ((S.by[it.id] || 0) >= cap) return [Object.assign({ ok: false, code: 'used_sp', message: 'Hôm nay bạn đã nhận đủ ' + it.sp + ' — chọn loài khác nhé.' }, base), 200];
  // 19/12 22:25 (chủ server): người chơi TỰ CHỌN 4 đột biến khi nhận (app cũ không gửi → giữ bộ mặc định của Shop)
  let m = null;
  if (b && Array.isArray(b.muts) && b.muts.some(Boolean)) {
    m = b.muts.slice(0, 4).map((x) => String(x || '').trim()); while (m.length < 4) m.push('');
    if (m.some((x) => x && !/^[A-Za-z][A-Za-z '\-]{1,39}$/.test(x))) return [{ ok: false, message: 'Tên đột biến không hợp lệ.' }, 400];
    if (m.some((x, i) => x && m.findIndex((y) => giftK(y) === giftK(x)) !== i)) return [{ ok: false, message: 'Mỗi đột biến chỉ chọn 1 lần.' }, 400];
  }
  const w = throttle('gift:' + sid, 1500); if (w) return [{ ok: false, code: 'too_soon', retry_in: w, message: 'Chờ ' + w + ' giây rồi nhận tiếp.' }, 429];
  const n = S.n + 1, oid = 'vngift:' + sid + ':' + day + ':' + n + ':' + Date.now().toString(36) + Math.random().toString(36).slice(2, 6), S1 = { n, by: Object.assign({}, S.by, { [it.id]: (S.by[it.id] || 0) + 1 }) };
  await env.KV.put(k, JSON.stringify(S1), { expirationTtl: 3 * 86400 }); // giữ lượt trước (chống bấm 2 lần cùng lúc), lỗi thì trả lại
  const undo = async () => { try { await env.KV.put(k, JSON.stringify(S), { expirationTtl: 3 * 86400 }); } catch (e) {} };
  let paid = false;
  if (it.price > 0) {
    const c = await ipApi(env, 'POST', '/players/' + sid + '/currency', { amount: it.price, reason: 'Overlay Vietnam Ultra · quà khủng long miễn phí ' + day }, oid + ':c');
    if (c.status >= 300 || c.status === 0 || (c.data && (c.data.ok === false || c.data.error))) { await undo(); await giftLog(env, sid, it, 'currency', c); return [{ ok: false, message: 'Chưa nhận được — ' + ipErr(c) }, 502]; }
    paid = true;
  }
  const r = await ipApi(env, 'POST', '/shop/dinos/' + encodeURIComponent(it.ipid) + '/buy', { steamId: sid }, oid + ':b');
  await garDrop(sid);
  await giftLog(env, sid, it, 'buy', r);
  // z42: IslePilot trả 200 nhưng { ok:false } khi mua không được (lệnh hành động) → trước đây vẫn báo "đã vào Kho"
  if (r.status >= 300 || r.status === 0 || (r.data && (r.data.ok === false || r.data.error))) {
    if (paid) { try { await ipApi(env, 'POST', '/players/' + sid + '/currency', { amount: -it.price, reason: 'Overlay Vietnam Ultra · thu lại quà chưa giao ' + day }, oid + ':r'); } catch (e) {} }
    const e = ipErr(r), vi = /garage is full/i.test(e) ? 'Kho khủng long đã đầy (tối đa ' + ((e.match(/max (\d+)/) || [])[1] || 3) + ' con) — lấy bớt 1 con ra khỏi kho rồi nhận lại.' : /not enough|insufficient/i.test(e) ? 'Máy chủ chưa cộng kịp điểm — bấm nhận lại sau vài giây.' : 'Chưa nhận được — ' + e;
    await undo(); return [{ ok: false, message: vi }, 502];
  }
  P.push({ sp: it.sp, m, f: (it.muts || []).slice(0, 4), at: Date.now() }); if (P.length > 40) P = P.slice(-40);
  await env.KV.put(pk, JSON.stringify(P), { expirationTtl: 60 * 86400 });
  try { await shopLog(env, { s: sid, i: it.id, n: '🎁 ' + it.name, f: 0, r: 'gift' }); } catch (e) {}
  return [Object.assign({ ok: true, name: it.name, message: 'Đã nhận ' + it.name + ' — khủng long đã vào Kho khủng long.' }, base, { left: Math.max(0, L - n), pend: P.filter((x) => Array.isArray(x.m) && x.m.length).map((x) => ({ sp: x.sp, m: x.m, f: x.f || [] })) }), 200];
}
// 13/12: KHỦNG LONG MIỄN PHÍ — mỗi loài lấy đúng 1 món trong Shop dino.
// 15/12: chủ server đổi — mọi người đều nhận bản % cao nhất (≥ 76%, tức bản 88%); nhánh ≤ 75% (vip = false) không còn dùng cho quà mỗi ngày.
function giftPick(list, vip) {
  const by = {};
  for (const x of list || []) { const k = giftK(x.sp); if (!k) continue; (by[k] = by[k] || []).push(x); }
  const out = [];
  for (const k of Object.keys(by)) {
    const L = by[k].slice().sort((a, b) => (b.growth || 0) - (a.growth || 0));
    const it = vip ? L.find((x) => (x.growth || 0) >= 76) || L[0] : L.find((x) => (x.growth || 0) > 0 && x.growth <= 75);
    if (it) out.push(it);
  }
  return out;
}
async function giftLog(env, sid, it, step, r) { // z42: nhật ký nhận quà (chẩn đoán) — admin 'giftlog'
  try { const L = (await env.KV.get('giftlog', 'json')) || []; L.push({ at: Date.now(), s: sid, sp: it.sp, id: it.ipid, step, st: r.status, d: JSON.stringify(r.data || null).slice(0, 300) }); await env.KV.put('giftlog', JSON.stringify(L.slice(-60)), { expirationTtl: 14 * 86400 }); } catch (e) {}
}
async function spList(env) {
  if (spMem && Date.now() - spMem.at < 6 * 3600e3) return [{ ok: true, species: spMem.L, cached: true }, 200];
  if (env.KV) { try { const v = await env.KV.get('species', 'json'); if (v && Array.isArray(v.L) && v.L.length && Date.now() - v.at < 6 * 3600e3) { spMem = v; return [{ ok: true, species: v.L, cached: true }, 200]; } } catch (e) {} }
  let t = '';
  try { t = await rconQuery(env, 0x14, '', false, true); } catch (e) { return [{ ok: false, species: spMem ? spMem.L : [], message: 'RCON: ' + String(e && e.message || e).slice(0, 80) }, 200]; }
  const skip = /^(playables?|playable|classes?|current|list|none|ok|the|and|are|is)$/i;
  const L = [...new Set((String(t).match(/[A-Z][A-Za-z]{3,}/g) || []).filter((w) => !skip.test(w) && !/^BP|^Default/.test(w)))];
  if (!L.length) return [{ ok: false, species: [], raw: String(t).slice(0, 200), message: 'RCON không trả danh sách loài.' }, 200];
  spMem = { L, at: Date.now() };
  if (env.KV) { try { await env.KV.put('species', JSON.stringify(spMem), { expirationTtl: 86400 }); } catch (e) {} }
  return [{ ok: true, species: L }, 200];
}
async function ipRelay(env, pl) {
  const k = await relayKey(env);
  if (!k) return [{ ok: false, code: 'no_key', message: 'Trạm chưa có khoá vé.' }, 503];
  const exp = Math.floor(Date.now() / 1000) + 600;
  const body = new TextEncoder().encode(JSON.stringify({ s: String(pl.s), x: exp }));
  const sig = await crypto.subtle.sign(ECDSA, k.priv, body);
  return [{ ok: true, url: RELAY_URL, t: 'VR1.' + b64uOf(body) + '.' + b64uOf(sig), exp }, 200];
}

// ---------- 10/12 (z14): CHỈ SỐ khủng long cho bảng trong game (phương án A) ----------
// Máu, thể lực, đói (dạ dày), khát (nước): dòng getplayerdata của RCON (2 giây, dùng chung cả server).
// α tinh bột, β đạm, γ mỡ: danh sách người chơi của IslePilot (đã lấy cho mũi tên bản đồ). Tên khoá của IslePilot chưa chắc → dò nhiều tên.
function dinoStats(line, P) {
  const pc = (v) => { if (v === null || v === undefined || v === '') return null; const x = parseFloat(v); return isFinite(x) ? Math.round((x <= 1.0001 ? x * 100 : x) * 10) / 10 : null; };
  const f = line ? rcFields(line) : {};
  const st = { h: pc(f.Health), s: pc(f.Stamina), f: pc(f.Hunger), w: pc(f.Thirst), a: null, b: null, g: null };
  const num = (x) => { if (x === null || x === undefined || x === '') return null; const v = Number(x); return isFinite(v) ? v : null; };
  // lấy số từ nhiều kiểu: 4646 | "4646" | {value|current|cur: 4646}
  const pickN = (o, ks) => {
    if (!o || typeof o !== 'object') return null;
    for (const k of ks) {
      const v = o[k];
      if (v === undefined || v === null) continue;
      const m = typeof v === 'object' ? num(v.value !== undefined ? v.value : v.current !== undefined ? v.current : v.cur) : num(v);
      if (m !== null) return m;
    }
    return null;
  };
  if (P && typeof P === 'object') {
    const d = (P.dino && typeof P.dino === 'object') ? P.dino : P;
    const sv = d.stats || d.vitals || d;
    const nu = d.nutrition || d.nutrients || d.diet || P.nutrition || null;
    // 10/12 (z14b): dinh dưỡng của IslePilot là số tuyệt đối (vd 4646), đầy = mức đói tối đa của con đó (vd 4750, như trang IslePilot "Hunger 4612 / 4750")
    // → % = số / mức đói tối đa. Mức tối đa: lấy thẳng nếu IslePilot có, không thì suy từ đói tuyệt đối (IslePilot) ÷ tỉ lệ đói (RCON).
    let maxH = pickN(sv, ['maxHunger', 'hungerMax', 'max_hunger', 'MaxHunger']);
    if (maxH === null && sv && sv.hunger && typeof sv.hunger === 'object') maxH = num(sv.hunger.max);
    const hAbs = pickN(sv, ['hunger', 'food']), hFr = parseFloat(f.Hunger);
    if (maxH === null && hAbs !== null && hAbs > 1.0001 && isFinite(hFr) && hFr > 0.05 && hFr <= 1.0001) maxH = hAbs / hFr;
    const pn = (v) => {
      const x = num(v); if (x === null) return null;
      if (maxH && maxH > 1) return Math.round(Math.min(100, x / maxH * 100) * 10) / 10; // tuyệt đối → % (z60: xét trước — 0,97/18 là 5%, không phải 97%)
      if (x <= 1.0001) return Math.round(x * 1000) / 10;      // 0–1
      return x <= 100 ? Math.round(x * 10) / 10 : null;        // đã là % ; không rõ thì bỏ (không hiện số sai)
    };
    if (nu && typeof nu === 'object') {
      st.a = pn(pickN(nu, ['carb', 'carbs', 'carbohydrate', 'carbohydrates', 'alpha']));
      st.b = pn(pickN(nu, ['protein', 'proteins', 'beta']));
      st.g = pn(pickN(nu, ['lipid', 'lipids', 'fat', 'fats', 'gamma']));
      st.nk = Object.keys(nu).slice(0, 8).join(','); // tên khoá IslePilot (để kiểm tra, gỡ sau)
      st.mh = maxH ? Math.round(maxH) : null;
    }
    // 10/12 (z15): IslePilot cho số tuyệt đối (vd máu 1744/9500) → chia cho mức tối đa; không có mức tối đa thì bỏ (không hiện 999%)
    const ab = (ks, mks) => {
      const x = pickN(sv, ks); if (x === null) return null;
      if (x <= 1.0001) return Math.round(x * 1000) / 10;
      let mx = pickN(sv, mks);
      if (mx === null) for (const k of ks) if (sv && sv[k] && typeof sv[k] === 'object') { mx = num(sv[k].max); if (mx !== null) break; }
      if (mx !== null && mx > 1) return Math.round(Math.min(100, x / mx * 100) * 10) / 10;
      return null;
    };
    if (st.h === null || st.h > 100) st.h = ab(['health', 'hp'], ['maxHealth', 'healthMax', 'max_health', 'MaxHealth']);
    if (st.s === null || st.s > 100) st.s = ab(['stamina'], ['maxStamina', 'staminaMax', 'max_stamina', 'MaxStamina']);
    if (st.f === null || st.f > 100) st.f = maxH ? Math.round(Math.min(100, (hAbs || 0) / maxH * 100) * 10) / 10 : ab(['hunger', 'food'], ['maxHunger', 'hungerMax']);
    if (st.w === null || st.w > 100) st.w = ab(['thirst', 'water'], ['maxThirst', 'thirstMax', 'max_thirst', 'MaxThirst']);
    st.sk = sv && typeof sv === 'object' ? Object.keys(sv).slice(0, 30).join(',') : ''; // tên khoá (kiểm tra, gỡ sau)
  }
  for (const k of ['h', 's', 'f', 'w', 'a', 'b', 'g']) if (st[k] !== null && st[k] > 100) st[k] = null;
  return st;
}

// ===================== 12/12: BANG HỘI (tab BANG HỘI trong app) =====================
// Dữ liệu ở D1 (env.DB, các bảng gd_*). KHÔNG hỏi thêm máy chủ game:
//  · điểm hạ gục lấy từ bảng tin hạ gục mà Trạm vẫn làm mới cho popup hạ gục (ipCombat, ~8 giây / lần chung cả server)
//  · giờ chơi lấy từ danh sách người đang chơi dùng chung (ipPlayers), 10 phút / lượt cho cả server
// Việc nền (giờ chơi, chốt tuần, chiến tranh, cấp bang, trả thưởng, vai trò Discord) chạy SAU khi trả lời, tối đa 1 lần / 20 giây
// mỗi máy Cloudflare; phần nặng có khoá trong D1 → nhiều máy cùng chạy cũng chỉ 1 máy làm. ULTRA không bao giờ chuyển giữa
// người chơi: góp quỹ là bỏ vào quỹ chung, quỹ chỉ tiêu cho việc chung của bang, không rút về ví ai.
const GD_DEF = {
  fee: 0, cd: 0, base: 10, perLv: 2, lv: [0, 500, 1500, 3500, 7000, 12000, 20000, 32000, 50000, 75000], // 12/12 22:19: lập bang miễn phí, rời bang vào bang khác ngay (chủ server yêu cầu)
  slotAdd: 5, slotCost: 500, slotMax: 3, rename: 300, restyle: 100, vices: 3, reqMax: 3, reqTtl: 3 * 86400,
  kill: 10, killSmall: 2, minG: 0.5, war: 2, tk: -20, pairMax: 2, minsPt: 10, minsCap: 2520,
  prize: [50, 30, 20], prizeMin: 30, prizeDays: 3, topXp: [1000, 600, 300], qXp: 300, qFund: 100, qEach: 10, qMin: 10,
  warDur: 7 * 86400, warAsk: 86400, warFee: 100, warWinXp: 500, warWinFund: 200, warMinK: 3, warCd: 86400, warMinN: 3,
  roleMin: 3, giveMin: 10, giveMax: 5000,
};
function gdCfg(env) { let o = {}; try { o = env.GUILD_JSON ? JSON.parse(env.GUILD_JSON) : {}; } catch (e) {} return Object.assign({}, GD_DEF, o); }
const GD_COL = [['Đỏ son', '#e0503f'], ['Cam lửa', '#f08c3c'], ['Vàng kim', '#e8b54e'], ['Lục bảo', '#3fbf8c'], ['Ngọc lam', '#43bcc8'], ['Xanh trời', '#4f97e8'], ['Chàm', '#7377ea'], ['Tím', '#a865e6'], ['Hồng', '#e866a6'], ['Bạc', '#c3ccd3'],
  ['Đỏ máu', '#b3202f'], ['Nâu đồng', '#a8693a'], ['Vàng chanh', '#c9d64a'], ['Xanh rêu', '#6e8b3d'], ['Xanh lục', '#2e9e55'], ['Xanh thẫm', '#2f55b8'], ['Xanh băng', '#8fd8ea'], ['Tím than', '#5a3c9c'], ['Hồng đào', '#f2967c'], ['Đen tuyền', '#33383d']]; // 13/12: 20 màu (app z128)
const GD_EMB = 32; // 13/12: 32 huy hiệu (app z128)
const GD_Q = [ // nhiệm vụ bang tuần: mỗi tuần 3 trong 4 loại; mục tiêu theo số thành viên lúc bắt đầu tuần (ít nhất tính như 3 người)
  // 14/12: mục tiêu ×3 (per / min / max), phần thưởng giữ nguyên (qXp / qFund / qEach)
  { id: 'k', t: 'Săn mồi', d: 'Cả bang hạ {n} người chơi', f: 'k', per: 12, min: 30, max: 240 },
  { id: 'h', t: 'Chuyên cần', d: 'Cả bang chơi tổng {n} giờ', f: 'mins', per: 18, min: 45, max: 450, div: 60 },
  { id: 'b', t: 'Săn đầu đàn', d: 'Hạ {n} khủng long cỡ lớn từ 75% (Rex, Giga, Spino, Trike…)', f: 'big', per: 3, min: 9, max: 75 },
  { id: 'o', t: 'Đối đầu', d: 'Hạ {n} người của bang khác', f: 'ok', per: 6, min: 15, max: 120 },
];
const GD_RES = ['VNUT', 'ADM', 'ADMN', 'MOD', 'GM', 'VIP', 'BOT', 'OWNR', 'SV'];
const GD_BADW = new Set(['vcl', 'vkl', 'clm', 'dcm', 'dkm', 'đcm', 'đkm', 'đmm', 'dmm', 'ditme', 'đitme', 'fuck', 'shit', 'nigga', 'nigger']);
const gdNow = () => Math.floor(Date.now() / 1000);
const gdWkEnd = (wk) => Math.floor(Date.parse(wk + 'T00:00:00+07:00') / 1000) + 7 * 86400;
const gdWkTxt = (wk) => String(wk).slice(8, 10) + '/' + String(wk).slice(5, 7);
const gdDayOf = (t) => new Date(t * 1000 + 7 * 3600e3).toISOString().slice(0, 10);
function gdLv(C, xp) { let l = 1; for (let i = 0; i < C.lv.length; i++) if (Number(xp) >= C.lv[i]) l = i + 1; return l; }
function gdCap(C, g) { return C.base + C.perLv * (gdLv(C, g.xp) - 1) + C.slotAdd * (Number(g.slots) || 0); }
function gdKey(s) { return String(s || '').normalize('NFD').replace(/[̀-ͯ]/g, '').replace(/[đĐ]/g, 'd').toLowerCase().replace(/[^a-z0-9]/g, ''); }
function gdBad(s) { const l = String(s || '').toLowerCase(); if (/(lồn|cặc|buồi|địt|đéo|fuck|nigg|hitler|porn)/.test(l)) return true; return l.split(/[^\p{L}\p{N}]+/u).some((w) => GD_BADW.has(w)); }
function gdNameIn(v) { return String(v == null ? '' : v).normalize('NFC').replace(/\s+/g, ' ').trim(); }
function gdNameErr(s) {
  if (s.length < 3 || s.length > 24) return 'Tên bang dài 3–24 ký tự.';
  if (!/^[\p{L}\p{N} .'_&!-]+$/u.test(s)) return "Tên bang chỉ gồm chữ, số, khoảng trắng và các dấu . ' _ - & !";
  if (!/\p{L}/u.test(s)) return 'Tên bang cần có chữ.';
  if (gdBad(s)) return 'Tên bang có từ không phù hợp.';
  return '';
}
function gdTagIn(v) { return String(v == null ? '' : v).normalize('NFD').replace(/[̀-ͯ]/g, '').replace(/[đĐ]/g, 'D').toUpperCase().replace(/[^A-Z0-9]/g, ''); }
function gdTagErr(t) { if (t.length < 2 || t.length > 4) return 'Tag bang 2–4 ký tự (chữ không dấu hoặc số).'; if (GD_RES.includes(t)) return 'Tag này server giữ lại, chọn tag khác.'; if (gdBad(t)) return 'Tag có từ không phù hợp.'; return ''; }
const gdTxt = (v, n) => String(v == null ? '' : v).replace(/[\u0000-\u001f<>]/g, ' ').replace(/\s+/g, ' ').trim().slice(0, n);
const gdPname = (v) => gdTxt(nmStr(v), 32);
const gdLogQ = (db, gid, t, k) => db.prepare('INSERT INTO gd_log (gid, at, t, k) VALUES (?, ?, ?, ?)').bind(gid, gdNow(), String(t).slice(0, 220), k || '');
function gdWq(db, wk, gid, o) {
  return db.prepare('INSERT INTO gd_w (wk, gid, n0, pts, k, big, ok, mins, tk, d) VALUES (?, ?, COALESCE((SELECT n FROM gd_g WHERE id = ?), 1), ?, ?, ?, ?, ?, ?, ?) ON CONFLICT(wk, gid) DO UPDATE SET pts = pts + excluded.pts, k = k + excluded.k, big = big + excluded.big, ok = ok + excluded.ok, mins = mins + excluded.mins, tk = tk + excluded.tk, d = d + excluded.d')
    .bind(wk, gid, gid, o.pts || 0, o.k || 0, o.big || 0, o.ok || 0, o.mins || 0, o.tk || 0, o.d || 0);
}
function gdWmq(db, wk, sid, gid, o) {
  return db.prepare('INSERT INTO gd_wm (wk, sid, gid, pts, k, mins) VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT(wk, sid) DO UPDATE SET gid = excluded.gid, pts = pts + excluded.pts, k = k + excluded.k, mins = mins + excluded.mins')
    .bind(wk, sid, gid, o.pts || 0, o.k || 0, o.mins || 0);
}
let gdReady = false;
async function gdDb(env) {
  if (!env.DB) return null;
  if (!gdReady) {
    const S = [
      "CREATE TABLE IF NOT EXISTS gd_g (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL, nkey TEXT NOT NULL UNIQUE, tag TEXT NOT NULL, tkey TEXT NOT NULL UNIQUE, emb INTEGER NOT NULL DEFAULT 0, col INTEGER NOT NULL DEFAULT 0, lead TEXT NOT NULL, at INTEGER NOT NULL, xp INTEGER NOT NULL DEFAULT 0, lv INTEGER NOT NULL DEFAULT 1, fund INTEGER NOT NULL DEFAULT 0, slots INTEGER NOT NULL DEFAULT 0, open INTEGER NOT NULL DEFAULT 1, rmsg TEXT NOT NULL DEFAULT '', n INTEGER NOT NULL DEFAULT 1, role TEXT NOT NULL DEFAULT '', rsig TEXT NOT NULL DEFAULT '', won INTEGER NOT NULL DEFAULT 0, best TEXT NOT NULL DEFAULT '', dead INTEGER NOT NULL DEFAULT 0)",
      "CREATE TABLE IF NOT EXISTS gd_m (sid TEXT PRIMARY KEY, gid INTEGER NOT NULL, rk INTEGER NOT NULL DEFAULT 0, name TEXT NOT NULL DEFAULT '', at INTEGER NOT NULL, give INTEGER NOT NULL DEFAULT 0, pts INTEGER NOT NULL DEFAULT 0, uid TEXT NOT NULL DEFAULT '', rs INTEGER NOT NULL DEFAULT 0)",
      'CREATE INDEX IF NOT EXISTS gd_m_g ON gd_m (gid)',
      "CREATE TABLE IF NOT EXISTS gd_r (sid TEXT NOT NULL, gid INTEGER NOT NULL, at INTEGER NOT NULL, name TEXT NOT NULL DEFAULT '', msg TEXT NOT NULL DEFAULT '', PRIMARY KEY (sid, gid))",
      'CREATE INDEX IF NOT EXISTS gd_r_g ON gd_r (gid)',
      'CREATE TABLE IF NOT EXISTS gd_cd (sid TEXT PRIMARY KEY, until INTEGER NOT NULL)',
      "CREATE TABLE IF NOT EXISTS gd_w (wk TEXT NOT NULL, gid INTEGER NOT NULL, n0 INTEGER NOT NULL DEFAULT 1, pts INTEGER NOT NULL DEFAULT 0, k INTEGER NOT NULL DEFAULT 0, big INTEGER NOT NULL DEFAULT 0, ok INTEGER NOT NULL DEFAULT 0, mins INTEGER NOT NULL DEFAULT 0, tk INTEGER NOT NULL DEFAULT 0, d INTEGER NOT NULL DEFAULT 0, q TEXT NOT NULL DEFAULT '', PRIMARY KEY (wk, gid))",
      'CREATE TABLE IF NOT EXISTS gd_wm (wk TEXT NOT NULL, sid TEXT NOT NULL, gid INTEGER NOT NULL, pts INTEGER NOT NULL DEFAULT 0, k INTEGER NOT NULL DEFAULT 0, mins INTEGER NOT NULL DEFAULT 0, PRIMARY KEY (wk, sid))',
      'CREATE TABLE IF NOT EXISTS gd_war (id INTEGER PRIMARY KEY AUTOINCREMENT, a INTEGER NOT NULL, b INTEGER NOT NULL, st INTEGER NOT NULL DEFAULT 0, at INTEGER NOT NULL, t0 INTEGER NOT NULL DEFAULT 0, t1 INTEGER NOT NULL DEFAULT 0, ka INTEGER NOT NULL DEFAULT 0, kb INTEGER NOT NULL DEFAULT 0, win INTEGER NOT NULL DEFAULT 0, fee INTEGER NOT NULL DEFAULT 0)',
      "CREATE TABLE IF NOT EXISTS gd_log (id INTEGER PRIMARY KEY AUTOINCREMENT, gid INTEGER NOT NULL, at INTEGER NOT NULL, t TEXT NOT NULL, k TEXT NOT NULL DEFAULT '')",
      'CREATE INDEX IF NOT EXISTS gd_log_g ON gd_log (gid, id)',
      'CREATE TABLE IF NOT EXISTS gd_kf (id TEXT PRIMARY KEY, at INTEGER NOT NULL)',
      'CREATE TABLE IF NOT EXISTS gd_pair (d TEXT NOT NULL, k TEXT NOT NULL, v TEXT NOT NULL, n INTEGER NOT NULL DEFAULT 0, PRIMARY KEY (d, k, v))',
      'CREATE TABLE IF NOT EXISTS gd_pay (id INTEGER PRIMARY KEY AUTOINCREMENT, sid TEXT NOT NULL, amt INTEGER NOT NULL, why TEXT NOT NULL, idem TEXT NOT NULL UNIQUE, st INTEGER NOT NULL DEFAULT 0, tries INTEGER NOT NULL DEFAULT 0, lk INTEGER NOT NULL DEFAULT 0, at INTEGER NOT NULL)',
      'CREATE INDEX IF NOT EXISTS gd_pay_s ON gd_pay (st, id)',
      "CREATE TABLE IF NOT EXISTS gd_rq (id INTEGER PRIMARY KEY AUTOINCREMENT, op TEXT NOT NULL, uid TEXT NOT NULL DEFAULT '', role TEXT NOT NULL, at INTEGER NOT NULL)",
      'CREATE TABLE IF NOT EXISTS gd_kv (k TEXT PRIMARY KEY, v TEXT NOT NULL)',
      "CREATE TABLE IF NOT EXISTS gd_skin (gid INTEGER PRIMARY KEY, code TEXT NOT NULL UNIQUE, sk TEXT NOT NULL, by TEXT NOT NULL DEFAULT '', byn TEXT NOT NULL DEFAULT '', at INTEGER NOT NULL, until INTEGER NOT NULL DEFAULT 0, upd INTEGER NOT NULL DEFAULT 0)", // 13/12: skin bang
      'CREATE TABLE IF NOT EXISTS gd_skinu (sid TEXT PRIMARY KEY, gid INTEGER NOT NULL, until INTEGER NOT NULL, at INTEGER NOT NULL)',
      'CREATE INDEX IF NOT EXISTS gd_skinu_g ON gd_skinu (gid, until)',
      'CREATE TABLE IF NOT EXISTS gd_skauto (sid TEXT PRIMARY KEY, gid INTEGER NOT NULL, until INTEGER NOT NULL, at INTEGER NOT NULL)',
      'CREATE INDEX IF NOT EXISTS gd_skauto_g ON gd_skauto (gid, until)',
      // 14/12 22:57 (chủ server): skin bang / vé dùng / tự động áp skin → vĩnh viễn — ai đang còn hạn thì thành vĩnh viễn luôn
      "UPDATE gd_skin SET until = 4102444800 WHERE until > CAST(strftime('%s', 'now') AS INTEGER) AND until < 4102444800",
      "UPDATE gd_skinu SET until = 4102444800 WHERE until > CAST(strftime('%s', 'now') AS INTEGER) AND until < 4102444800",
      "UPDATE gd_skauto SET until = 4102444800 WHERE until > CAST(strftime('%s', 'now') AS INTEGER) AND until < 4102444800",
      'CREATE TABLE IF NOT EXISTS gd_skinx (sid TEXT PRIMARY KEY, gid INTEGER NOT NULL, cls TEXT NOT NULL, fem INTEGER NOT NULL DEFAULT 0, at INTEGER NOT NULL, pend INTEGER NOT NULL DEFAULT 0)',
    ];
    await env.DB.batch(S.map((q) => env.DB.prepare(q)));
    gdReady = true;
  }
  return env.DB;
}
// ---- bộ nhớ tạm trong máy Cloudflare ----
let GDM = { at: 0, m: null }, GDW = { at: 0, m: null }, GDT = { at: 0, v: null }, GDL = { at: 0, k: '', v: null };
async function gdMap(db, force) { // Steam ID → thành viên (+ tag / màu / cấp bang)
  if (!force && GDM.m && Date.now() - GDM.at < 30e3) return GDM.m;
  const r = await db.prepare('SELECT m.sid, m.gid, m.at, m.name, m.rk, g.tag, g.col, g.lv FROM gd_m m JOIN gd_g g ON g.id = m.gid WHERE g.dead = 0').all();
  const m = new Map(); for (const x of r.results || []) m.set(String(x.sid), x);
  GDM = { at: Date.now(), m }; return m;
}
async function gdWarMap(db, force) { // chiến tranh đang diễn ra: 'gid nhỏ|gid lớn' → trận
  if (!force && GDW.m && Date.now() - GDW.at < 20e3) return GDW.m;
  const r = await db.prepare('SELECT * FROM gd_war WHERE st = 1').all(), m = new Map();
  for (const w of r.results || []) m.set(Math.min(w.a, w.b) + '|' + Math.max(w.a, w.b), w);
  GDW = { at: Date.now(), m }; return m;
}
function gdDrop() { GDM.at = 0; GDW.at = 0; GDT.at = 0; GDL.at = 0; }
// ---- ULTRA: trừ / cộng ví người chơi (ví IslePilot) ----
async function gdTake(env, sid, amt, why, idem) {
  amt = Math.floor(amt); if (!(amt > 0)) return '';
  const bal = await ipBal(env, sid);
  if (bal == null) return 'Chưa đọc được ví ULTRA — thử lại sau ít giây.';
  if (bal < amt) return 'Không đủ ULTRA: cần ' + amt.toLocaleString('vi-VN') + ', ví còn ' + bal.toLocaleString('vi-VN') + '.';
  const r = await ipApi(env, 'POST', '/players/' + sid + '/currency', { amount: -amt, reason: 'Overlay Vietnam Ultra · ' + why }, idem);
  if (r.status >= 300 || r.status === 0) return /insufficient|not enough|balance/i.test(ipErr(r)) ? 'Không đủ ULTRA (cần ' + amt + ').' : 'Chưa trừ được ULTRA: ' + ipErr(r);
  return '';
}
async function gdGive(env, sid, amt, why, idem) {
  amt = Math.floor(amt); if (!(amt > 0)) return true;
  for (let i = 0; i < 3; i++) {
    const r = await ipApi(env, 'POST', '/players/' + sid + '/currency', { amount: amt, reason: 'Overlay Vietnam Ultra · ' + why }, idem);
    if (r.status >= 200 && r.status < 300) return true;
    if (r.status < 500 && r.status !== 429 && r.status !== 0) return false;
    await new Promise((res) => setTimeout(res, 700));
  }
  return false;
}
// ---- nhiệm vụ bang tuần ----
function gdQuests(wk) { return GD_Q.slice().sort((a, b) => qstHash(wk + a.id) - qstHash(wk + b.id)).slice(0, 3); }
const gdQn = (q, n0) => Math.max(q.min, Math.min(q.max, q.per * Math.max(3, Number(n0) || 1)));
const gdQp = (q, w) => { const v = Number(w && w[q.f]) || 0; return q.div ? Math.floor(v / q.div) : v; };
async function gdQuestCheck(env, db, C, wk, gid) {
  const w = await db.prepare('SELECT * FROM gd_w WHERE wk = ? AND gid = ?').bind(wk, gid).first(); if (!w) return;
  const done = new Set(String(w.q || '').split(',').filter(Boolean));
  for (const q of gdQuests(wk)) {
    if (done.has(q.id) || gdQp(q, w) < gdQn(q, w.n0)) continue;
    const r = await db.prepare("UPDATE gd_w SET q = CASE WHEN q = '' THEN ? ELSE q || ',' || ? END WHERE wk = ? AND gid = ? AND instr(',' || q || ',', ',' || ? || ',') = 0").bind(q.id, q.id, wk, gid, q.id).run();
    if (r && r.meta && r.meta.changes === 1) await db.batch([db.prepare('UPDATE gd_g SET xp = xp + ?, fund = fund + ? WHERE id = ?').bind(C.qXp, C.qFund, gid),
      gdLogQ(db, gid, '✔ Xong nhiệm vụ tuần "' + q.t + '": +' + C.qXp + ' XP bang, +' + C.qFund + ' ULTRA vào quỹ. Cuối tuần ai góp sức nhận thêm ' + C.qEach + ' ULTRA.', 'quest')]);
  }
}
// ---- 13/12: LỊCH KHỞI ĐỘNG LẠI MÁY CHỦ cho popup đếm ngược trong app — KV "restart" = {on, t: [phút kể từ 00:00 giờ VN], w: giây hiện trước}.
// Chưa đặt / on=false → app không hiện gì. Nhớ 60 giây (1 lần đọc KV / phút / máy Cloudflare). "now" để app chỉnh lệch đồng hồ.
let RSC = { at: 0, v: null };
async function rsOnline(env) {
  if (!RSC.v || Date.now() - RSC.at > 60e3) {
    let c = null; try { c = env.KV ? await env.KV.get('restart', 'json') : null; } catch (e) {}
    const t = Array.isArray(c && c.t) ? c.t.filter((x) => Number.isInteger(x) && x >= 0 && x < 1440).slice(0, 12) : [0, 360, 720];
    RSC = { at: Date.now(), v: { on: !!(c && c.on), t, w: c && Number(c.w) > 0 && Number(c.w) <= 3600 ? Number(c.w) : 900 } };
  }
  return Object.assign({}, RSC.v, { now: Math.floor(Date.now() / 1000) });
}
// ---- 1) ĐIỂM HẠ GỤC: gọi lúc Trạm vừa đọc bảng tin hạ gục mới (cho popup hạ gục) ----
let GDK = { last: null, busy: null };
async function gdKills(env, a) {
  if (!env.DB || !Array.isArray(a) || !a.length) return;
  if (GDK.busy) return; // 14/12: không chờ chung promise của yêu cầu khác (lượt đang chạy tính luôn; cú mới hơn tính ở lần sau)
  GDK.busy = (async () => {
    const db = await gdDb(env), C = gdCfg(env), big = (x) => { try { return BigInt(String(x)); } catch (e) { return 0n; } };
    const ids = a.map((k) => String(k && k.id != null ? k.id : '')).filter((x) => /^\d{1,19}$/.test(x)); if (!ids.length) return;
    const top = ids.reduce((m, x) => (big(x) > big(m) ? x : m), ids[0]);
    if (GDK.last == null) { const r = await db.prepare("SELECT v FROM gd_kv WHERE k = 'kfid'").first(); GDK.last = r ? String(r.v) : ''; }
    if (!GDK.last) { await db.prepare("INSERT INTO gd_kv (k, v) VALUES ('kfid', ?) ON CONFLICT(k) DO NOTHING").bind(top).run(); GDK.last = top; return; } // lần đầu: chỉ ghi mốc, không tính lượt cũ
    const L0 = big(GDK.last), fresh = a.filter((k) => k && /^\d{1,19}$/.test(String(k.id)) && big(k.id) > L0);
    if (!fresh.length) return;
    GDK.last = top;
    await db.prepare("UPDATE gd_kv SET v = ? WHERE k = 'kfid' AND CAST(v AS INTEGER) < CAST(? AS INTEGER)").bind(top, top).run();
    const M = await gdMap(db), rel = [], dtv = await dtNow(env).catch(() => null);
    for (const k of fresh) {
      const ks = String(k.killerSteamId || ''), vs = String(k.victimSteamId || '');
      if (!/^7656119\d{10}$/.test(ks) || !/^7656119\d{10}$/.test(vs) || ks === vs) continue;
      if (dtLuc(dtv, ks, vs, Date.parse(k.emittedAt || k.at || '') || Date.now())) continue; // 23/12 (chủ server): hạ trong đấu trường chỉ hiện popup, không tính điểm bang
      if (k.cause != null && String(k.cause).toLowerCase() !== 'player') continue;
      if (M.has(ks) || M.has(vs)) rel.push(k);
    }
    if (!rel.length) return;
    // chống tính 2 lần khi 2 máy Cloudflare cùng đọc được 1 lượt hạ: máy nào ghi được mã lượt hạ trước thì máy đó tính
    const cl = await db.batch(rel.map((k) => db.prepare('INSERT INTO gd_kf (id, at) VALUES (?, ?) ON CONFLICT(id) DO NOTHING RETURNING id').bind(String(k.id), gdNow())));
    const mine = rel.filter((k, i) => cl[i] && cl[i].results && cl[i].results.length);
    if (!mine.length) return;
    const W = await gdWarMap(db), wk = gWeek(0), Q = [], touched = new Set();
    for (const k of mine) {
      const t = Math.floor((Date.parse(k.emittedAt || k.at || '') || Date.now()) / 1000), day = gdDayOf(t);
      const ks = String(k.killerSteamId), vs = String(k.victimSteamId), mk = M.get(ks), mv = M.get(vs);
      const gk = mk && mk.at <= t ? mk.gid : 0, gv = mv && mv.at <= t ? mv.gid : 0;
      const kn = gdTxt(k.killerName || (mk && mk.name) || 'Người chơi', 32), vn = gdTxt(k.victimName || (mv && mv.name) || 'Người chơi', 32);
      if (gv && gv !== gk) Q.push(gdWq(db, wk, gv, { d: 1 }));
      if (!gk) continue;
      if (gk === gv) { // hạ người cùng bang
        Q.push(gdWq(db, wk, gk, { tk: 1, pts: C.tk, d: 1 }), gdWmq(db, wk, ks, gk, { pts: C.tk }), gdLogQ(db, gk, '⚠ ' + kn + ' hạ người cùng bang ' + vn + ' · ' + C.tk + ' điểm', 'tk'));
        touched.add(gk); continue;
      }
      const pr = await db.prepare('INSERT INTO gd_pair (d, k, v, n) VALUES (?, ?, ?, 1) ON CONFLICT(d, k, v) DO UPDATE SET n = n + 1 RETURNING n').bind(day, ks, vs).first();
      if (pr && Number(pr.n) > C.pairMax) continue; // cùng 1 người bị hạ quá 2 lần / ngày: không tính thêm
      const g0 = Number(k.victimGrowth), gr = isFinite(g0) ? (g0 <= 1.0001 ? g0 : g0 / 100) : 0;
      const isBig = QST_APEX.test(String(k.victimSpecies || '')) && gr >= 0.75;
      const war = gv ? W.get(Math.min(gk, gv) + '|' + Math.max(gk, gv)) : null, inWar = !!(war && t >= war.t0 && t <= war.t1);
      const p = (gr >= C.minG ? C.kill : C.killSmall) * (inWar ? C.war : 1);
      Q.push(gdWq(db, wk, gk, { pts: p, k: 1, big: isBig ? 1 : 0, ok: gv ? 1 : 0 }), gdWmq(db, wk, ks, gk, { pts: p, k: 1 }),
        db.prepare('UPDATE gd_m SET pts = pts + ? WHERE sid = ?').bind(p, ks), db.prepare('UPDATE gd_g SET xp = xp + ? WHERE id = ?').bind(p, gk));
      if (inWar) {
        Q.push(db.prepare('UPDATE gd_war SET ka = ka + ?, kb = kb + ? WHERE id = ? AND st = 1').bind(war.a === gk ? 1 : 0, war.b === gk ? 1 : 0, war.id),
          gdLogQ(db, gk, '⚔ ' + kn + ' hạ ' + vn + ' [' + mv.tag + '] · chiến tranh · +' + p + ' điểm', 'war'), gdLogQ(db, gv, '⚔ ' + vn + ' bị ' + kn + ' [' + mk.tag + '] hạ · chiến tranh', 'warl'));
      } else if (gv) Q.push(gdLogQ(db, gk, kn + ' hạ ' + vn + ' [' + mv.tag + '] · +' + p + ' điểm', 'kill'));
      else if (isBig) Q.push(gdLogQ(db, gk, kn + ' hạ ' + gdTxt(k.victimSpecies, 24) + ' ' + Math.round(gr * 100) + '% · +' + p + ' điểm', 'big'));
      touched.add(gk);
    }
    if (Q.length) await db.batch(Q);
    if (W.size) GDW.at = 0;
    for (const gid of touched) await gdQuestCheck(env, db, C, wk, gid);
  })().catch((e) => { GDJ.err = 'kf ' + String(e && e.message || e).slice(0, 160); }).finally(() => { GDK.busy = null; });
  return GDK.busy;
}
// ---- 2) VIỆC NỀN ----
let GDJ = { at: 0, busy: null, err: '' }, GDF = '';
function gdBg(env, ctx) {
  if (!env.DB || GDJ.busy || Date.now() - GDJ.at < 20e3) return;
  GDJ.at = Date.now();
  GDJ.busy = gdJobs(env).catch((e) => { GDJ.err = String(e && e.message || e).slice(0, 200); }).finally(() => { GDJ.busy = null; });
  try { if (ctx && ctx.waitUntil) ctx.waitUntil(GDJ.busy); } catch (e) {}
}
async function gdJobs(env) {
  const db = await gdDb(env), C = gdCfg(env), now = gdNow();
  const run = async (n, f) => { try { await f(); } catch (e) { GDJ.err = n + ': ' + String(e && e.message || e).slice(0, 160); } };
  await run('tick', () => gdTick(env, db, C));
  await run('fin', () => gdWeekFin(env, db, C));
  await run('war', () => gdWarJobs(db, C, now));
  await run('lv', () => gdLvJobs(db, C));
  await run('xs', () => xsJobs(env)); // 12/12 tối: quay xổ số 20:00 (trả thưởng qua hàng đợi ngay dưới)
  await run('pay', () => gdPayJobs(env, db));
  await run('dc', () => gdDcSync(env, db, C));
  await run('prn', () => prnRole(env, db)); // 13/12: tạo 1 lần vai trò 🌸 Ultra Princess (chủ tự gắn người trong Discord)
  await run('clan', () => gdClanSync(env, db)); // 13/12: danh sách thành viên bang → trạm chuyển tiếp VPS (thành viên clan trên bản đồ)
  await run('gsk', () => gskJobs(env, db)); // 13/12: người rời bang chờ về skin mặc định
}
// 13/12: THÀNH VIÊN CLAN TRÊN BẢN ĐỒ — 5 phút / lần gửi danh sách "SteamID|mã bang|tag|#màu" sang trạm chuyển tiếp (POST /adm/clan).
// Vị trí thời gian thực đi thẳng trạm chuyển tiếp → app (không qua Trạm). Danh sách đổi thì gửi ngay ở lượt kế (so chữ ký), không đổi thì 30 phút / lần.
const CLS = { sig: '', at: 0 };
async function gdClanSync(env, db) {
  if (!env.RCON_PASS) return;
  const now = gdNow(); if (!(await gdCas(db, 'clsync', Math.floor(now / 300)))) return;
  const rows = (await db.prepare('SELECT m.sid AS sid, g.id AS gid, g.tag AS tag, g.col AS col FROM gd_m m JOIN gd_g g ON g.id = m.gid WHERE g.dead = 0 LIMIT 5000').all()).results || [];
  const body = rows.filter((r) => /^7656119\d{10}$/.test(String(r.sid))).map((r) => String(r.sid) + '|' + r.gid + '|' + String(r.tag || '').replace(/[|\r\n]/g, '').slice(0, 12) + '|' + String((GD_COL[r.col] || GD_COL[2])[1])).join('\n');
  let h = 2166136261; for (let i = 0; i < body.length; i++) { h ^= body.charCodeAt(i); h = Math.imul(h, 16777619) >>> 0; } const sig = rows.length + ':' + h;
  if (sig === CLS.sig && Date.now() - CLS.at < 1800e3) return;
  try { const r = await relayAdm(env, 'POST', '/adm/clan', body, 5000); if (r && r.json && r.json.ok) { CLS.sig = sig; CLS.at = Date.now(); } } catch (e) {}
}
// 13/12: vai trò Discord "🌸 Ultra Princess" — bot tạo đúng 1 lần (đã có vai trò tên Ultra Princess thì chỉ ghi nhớ id), sau đó không làm gì nữa
const PRN = { at: 0, done: false };
async function prnRole(env, db) {
  if (PRN.done || !env.DISCORD_BOT_TOKEN || Date.now() - PRN.at < 600e3) return;
  PRN.at = Date.now();
  const d = await db.prepare("SELECT v FROM gd_kv WHERE k = 'prn'").first(); if (d && d.v) { PRN.done = true; return; }
  if (!(await gdCas(db, 'prnlk', Math.floor(Date.now() / 600e3)))) return; // 10 phút chỉ 1 máy thử
  const L = await gdDc(env, 'GET', '/guilds/' + MEM_GUILD + '/roles'); if (!L.ok) return;
  let x = (Array.isArray(L.j) ? L.j : []).find((r) => /ultra\s*princess/i.test(String(r.name || '')));
  if (!x) { const r = await gdDc(env, 'POST', '/guilds/' + MEM_GUILD + '/roles', { name: '🌸 Ultra Princess', color: 0xF48FB1, hoist: false, mentionable: false, permissions: '0' }); if (!r.ok || !r.j || !r.j.id) return; x = r.j; }
  await db.prepare("INSERT INTO gd_kv (k, v) VALUES ('prn', ?) ON CONFLICT(k) DO UPDATE SET v = excluded.v").bind(String(x.id)).run();
  PRN.done = true;
}
async function gdCas(db, k, v) { // khoá chung trong D1: ghi được giá trị mới lớn hơn thì máy này làm
  const r = await db.prepare('INSERT INTO gd_kv (k, v) VALUES (?, ?) ON CONFLICT(k) DO UPDATE SET v = excluded.v WHERE CAST(gd_kv.v AS INTEGER) < CAST(excluded.v AS INTEGER) RETURNING v').bind(k, String(v)).first();
  return !!r;
}
async function gdTick(env, db, C) { // giờ chơi: 10 phút / lượt cho cả server
  const now = gdNow(); if (!(await gdCas(db, 'tick', Math.floor(now / 600)))) return;
  const L = await ipPlayers(env).catch(() => null); if (!Array.isArray(L) || !L.length) return;
  const M = await gdMap(db), wk = gWeek(0), on = [];
  for (const p of L) {
    const sid = String(p && (p.steamId || p.steam_id || p.id) || ''), m = M.get(sid); if (!m || m.at > now - 60) continue;
    on.push([sid, m, gdTxt(p.name || p.persona_name || p.steam_name || p.display_name || p.playerName || '', 32)]);
  }
  if (!on.length) return;
  const mins = new Map();
  for (let i = 0; i < on.length; i += 90) {
    const part = on.slice(i, i + 90), r = await db.prepare('SELECT sid, mins FROM gd_wm WHERE wk = ? AND sid IN (' + part.map(() => '?').join(',') + ')').bind(wk, ...part.map((x) => x[0])).all();
    for (const x of r.results || []) mins.set(String(x.sid), Number(x.mins) || 0);
  }
  const Q = [], perG = new Map();
  for (const [sid, m, nm] of on) {
    const was = mins.get(sid) || 0, pt = was < C.minsCap ? Math.floor((was + 10) / C.minsPt) - Math.floor(was / C.minsPt) : 0;
    Q.push(gdWmq(db, wk, sid, m.gid, { mins: 10, pts: pt }));
    if (pt) Q.push(db.prepare('UPDATE gd_m SET pts = pts + ? WHERE sid = ?').bind(pt, sid));
    if (nm && nm !== m.name) Q.push(db.prepare('UPDATE gd_m SET name = ? WHERE sid = ?').bind(nm, sid));
    const a = perG.get(m.gid) || { mins: 0, pts: 0 }; a.mins += 10; a.pts += pt; perG.set(m.gid, a);
  }
  for (const [gid, a] of perG) { Q.push(gdWq(db, wk, gid, { mins: a.mins, pts: a.pts })); if (a.pts) Q.push(db.prepare('UPDATE gd_g SET xp = xp + ? WHERE id = ?').bind(a.pts, gid)); }
  Q.push(db.prepare('DELETE FROM gd_kf WHERE at < ?').bind(now - 3 * 86400), db.prepare('DELETE FROM gd_pair WHERE d < ?').bind(gdDayOf(now - 2 * 86400)));
  for (let i = 0; i < Q.length; i += 100) await db.batch(Q.slice(i, i + 100)); // gói 100 lệnh / lần (đông người online)
  for (const gid of perG.keys()) await gdQuestCheck(env, db, C, wk, gid);
  GDM.at = 0;
}
async function gdWeekFin(env, db, C) { // chốt tuần trước (0h thứ Hai): thưởng top 3 + thưởng nhiệm vụ cho người góp sức
  const pw = gWeek(1); if (GDF === pw) return;
  const own = await db.prepare("INSERT INTO gd_kv (k, v) VALUES (?, '1') ON CONFLICT(k) DO NOTHING RETURNING k").bind('fin:' + pw).first();
  GDF = pw; if (!own) return;
  const now = gdNow(), end = gdWkEnd(pw), Q = [];
  const top = (await db.prepare('SELECT w.gid, w.pts, g.name, g.tag FROM gd_w w JOIN gd_g g ON g.id = w.gid WHERE w.wk = ? AND g.dead = 0 AND w.pts > 0 ORDER BY w.pts DESC, w.k DESC, w.gid ASC LIMIT 3').bind(pw).all()).results || [];
  top.forEach((w, i) => {
    Q.push(db.prepare('UPDATE gd_g SET best = ?, xp = xp + ? WHERE id = ?').bind(pw + ':' + (i + 1), C.topXp[i] || 0, w.gid));
    Q.push(db.prepare("INSERT INTO gd_pay (sid, amt, why, idem, at) SELECT m.sid, ?, ?, 'vngd:' || ? || ':' || m.sid || ':top', ? FROM gd_m m JOIN gd_wm x ON x.sid = m.sid AND x.wk = ? WHERE m.gid = ? AND m.at <= ? AND x.pts >= ? ON CONFLICT(idem) DO NOTHING")
      .bind(C.prize[i] || 0, 'bang hội · thưởng hạng ' + (i + 1) + ' tuần ' + gdWkTxt(pw), pw, now, pw, w.gid, end - C.prizeDays * 86400, C.prizeMin));
    Q.push(gdLogQ(db, w.gid, '🏆 Bang đứng hạng ' + (i + 1) + ' tuần ' + gdWkTxt(pw) + ' · +' + (C.topXp[i] || 0) + ' XP · thành viên đủ điều kiện nhận ' + (C.prize[i] || 0) + ' ULTRA', 'top'));
  });
  const qs = (await db.prepare("SELECT gid, q FROM gd_w WHERE wk = ? AND q <> ''").bind(pw).all()).results || [];
  for (const r of qs) {
    const nq = String(r.q).split(',').filter(Boolean).length; if (!nq) continue;
    Q.push(db.prepare("INSERT INTO gd_pay (sid, amt, why, idem, at) SELECT m.sid, ?, ?, 'vngd:' || ? || ':' || m.sid || ':q', ? FROM gd_m m JOIN gd_wm x ON x.sid = m.sid AND x.wk = ? WHERE m.gid = ? AND x.pts >= ? ON CONFLICT(idem) DO NOTHING")
      .bind(nq * C.qEach, 'bang hội · ' + nq + ' nhiệm vụ tuần ' + gdWkTxt(pw), pw, now, pw, r.gid, C.qMin));
  }
  const old = gWeek(9); // giữ số liệu 8 tuần
  Q.push(db.prepare('DELETE FROM gd_w WHERE wk < ?').bind(old), db.prepare('DELETE FROM gd_wm WHERE wk < ?').bind(old), db.prepare('DELETE FROM gd_log WHERE at < ?').bind(now - 21 * 86400),
    db.prepare('DELETE FROM gd_pay WHERE st IN (1, 2) AND at < ?').bind(now - 60 * 86400), db.prepare('DELETE FROM gd_cd WHERE until < ?').bind(now), db.prepare('DELETE FROM gd_r WHERE at < ?').bind(now - C.reqTtl));
  await db.batch(Q);
}
async function gdWarJobs(db, C, now) {
  const ex = (await db.prepare('UPDATE gd_war SET st = 3 WHERE st = 0 AND at < ? RETURNING id, a, b, fee').bind(now - C.warAsk).all()).results || [];
  const fin = (await db.prepare('UPDATE gd_war SET st = 2, win = CASE WHEN ka > kb AND ka >= ? THEN a WHEN kb > ka AND kb >= ? THEN b ELSE 0 END WHERE st = 1 AND t1 <= ? RETURNING *').bind(C.warMinK, C.warMinK, now).all()).results || [];
  if (!ex.length && !fin.length) return;
  const ids = [...new Set([].concat(...ex.map((w) => [w.a, w.b]), ...fin.map((w) => [w.a, w.b])))];
  const G = new Map(((await db.prepare('SELECT id, name, tag FROM gd_g WHERE id IN (' + ids.map(() => '?').join(',') + ')').bind(...ids).all()).results || []).map((g) => [g.id, g]));
  const tg = (id) => '[' + ((G.get(id) || {}).tag || '?') + ']', Q = [];
  for (const w of ex) Q.push(db.prepare('UPDATE gd_g SET fund = fund + ? WHERE id = ? AND dead = 0').bind(w.fee, w.a), gdLogQ(db, w.a, '📜 ' + tg(w.b) + ' không trả lời lời tuyên chiến trong 24 giờ · hoàn ' + w.fee + ' ULTRA vào quỹ', 'war'), gdLogQ(db, w.b, '📜 Lời tuyên chiến của ' + tg(w.a) + ' đã hết hạn', 'war'));
  for (const w of fin) {
    const sc = tg(w.a) + ' ' + w.ka + ' – ' + w.kb + ' ' + tg(w.b);
    if (w.win) {
      const lo = w.win === w.a ? w.b : w.a;
      Q.push(db.prepare('UPDATE gd_g SET xp = xp + ?, fund = fund + ?, won = ? WHERE id = ? AND dead = 0').bind(C.warWinXp, C.warWinFund, now + 7 * 86400, w.win),
        gdLogQ(db, w.win, '🏆 THẮNG chiến tranh ' + sc + ' · +' + C.warWinXp + ' XP, +' + C.warWinFund + ' ULTRA vào quỹ, mang danh hiệu Thắng trận 7 ngày', 'warwin'), gdLogQ(db, lo, '⚔ Thua chiến tranh ' + sc, 'warlose'));
    } else for (const id of [w.a, w.b]) Q.push(gdLogQ(db, id, '⚔ Chiến tranh kết thúc hoà ' + sc + (Math.max(w.ka, w.kb) < C.warMinK ? ' (cần ít nhất ' + C.warMinK + ' lượt hạ để thắng)' : ''), 'war'));
  }
  await db.batch(Q); GDW.at = 0; GDT.at = 0;
}
async function gdLvJobs(db, C) {
  const r = (await db.prepare('SELECT id, xp, lv FROM gd_g WHERE dead = 0').all()).results || [], Q = [];
  for (const g of r) { const l = gdLv(C, g.xp); if (l > g.lv) Q.push(db.prepare('UPDATE gd_g SET lv = ? WHERE id = ? AND lv < ?').bind(l, g.id, l), gdLogQ(db, g.id, '⬆ Bang lên cấp ' + l + ' · thêm ' + (C.perLv * (l - g.lv)) + ' chỗ thành viên', 'lv')); }
  if (Q.length) { await db.batch(Q); GDM.at = 0; GDT.at = 0; }
}
async function gdPayJobs(env, db) { // hàng đợi trả thưởng ULTRA: 6 lượt / lần (IslePilot giới hạn 120 lệnh / phút)
  const now = gdNow();
  await db.prepare('UPDATE gd_pay SET st = 0 WHERE st = 3 AND lk < ?').bind(now - 600).run();
  const r = (await db.prepare('UPDATE gd_pay SET st = 3, lk = ? WHERE id IN (SELECT id FROM gd_pay WHERE st = 0 ORDER BY id LIMIT 6) RETURNING id, sid, amt, why, idem, tries').bind(now).all()).results || [];
  for (const p of r) {
    const ok = await gdGive(env, p.sid, p.amt, p.why, p.idem);
    if (ok && !/xổ số|hoàn/i.test(String(p.why || ''))) await vipBonus(env, p.sid, p.amt, p.why, p.idem); // 13/12: +20% Gói Cao Cấp (không áp xổ số / hoàn tiền)
    if (ok) await db.prepare('UPDATE gd_pay SET st = 1, at = ? WHERE id = ?').bind(gdNow(), p.id).run();
    else { await db.prepare('UPDATE gd_pay SET st = CASE WHEN tries >= 7 THEN 2 ELSE 0 END, tries = tries + 1 WHERE id = ?').bind(p.id).run(); if (p.tries >= 7) { try { await payLog(env, { k: 'gd_owe', sid: p.sid, amt: p.amt, why: p.why }); } catch (e) {} } }
  }
}
async function gdDc(env, method, path, body) { // Discord bằng bot VNUT Tram
  const h = { Authorization: 'Bot ' + env.DISCORD_BOT_TOKEN, 'X-Audit-Log-Reason': 'VNUT Tram - bang hoi' };
  if (body !== undefined) h['Content-Type'] = 'application/json';
  try { const r = await fetch('https://discord.com/api/v10' + path, { method, headers: h, body: body !== undefined ? JSON.stringify(body) : undefined }); let j = null; if (r.status !== 204) { try { j = await r.json(); } catch (e) {} } return { st: r.status, ok: r.status >= 200 && r.status < 300, j }; } catch (e) { return { st: 0, ok: false, j: null }; }
}
const gdRoleName = (g) => ('[' + g.tag + '] ' + g.name).slice(0, 100);
const gdRoleCol = (c) => parseInt(String((GD_COL[c] || GD_COL[2])[1]).slice(1), 16);
async function gdDcSync(env, db, C) { // vai trò Discord theo bang: 1 lượt / phút, tối đa 5 lệnh Discord + 2 lần tra liên kết Discord
  if (!env.DISCORD_BOT_TOKEN) return;
  const now = gdNow(); if (!(await gdCas(db, 'dc', Math.floor(now / 60)))) return;
  const G = MEM_GUILD; let budget = 5, look = 2;
  const rq = (await db.prepare('SELECT * FROM gd_rq ORDER BY id LIMIT 5').all()).results || [];
  for (const x of rq) {
    if (budget-- <= 0) return;
    const r = x.op === 'del' ? await gdDc(env, 'DELETE', '/guilds/' + G + '/roles/' + x.role) : await gdDc(env, 'DELETE', '/guilds/' + G + '/members/' + x.uid + '/roles/' + x.role);
    if (r.ok || r.st === 404 || x.at < now - 86400) await db.prepare('DELETE FROM gd_rq WHERE id = ?').bind(x.id).run();
  }
  const gs = (await db.prepare("SELECT id, name, tag, col, n, role, rsig FROM gd_g WHERE dead = 0 AND (n >= ? OR role <> '')").bind(C.roleMin).all()).results || [];
  for (const g of gs) {
    if (budget <= 0) return;
    const sig = gdRoleName(g) + '|' + g.col + '|h'; // 15/12 (chủ server): vai trò bang hiện thành nhóm riêng trong danh sách thành viên — thêm '|h' để các vai trò đã tạo cũng được sửa lại
    if (!g.role && g.n >= C.roleMin) {
      budget--; const r = await gdDc(env, 'POST', '/guilds/' + G + '/roles', { name: gdRoleName(g), color: gdRoleCol(g.col), hoist: true, mentionable: false, permissions: '0' });
      if (r.ok && r.j && r.j.id) await db.batch([db.prepare("UPDATE gd_g SET role = ?, rsig = ? WHERE id = ? AND role = ''").bind(String(r.j.id), sig, g.id), db.prepare('UPDATE gd_m SET rs = 0 WHERE gid = ?').bind(g.id), gdLogQ(db, g.id, '🎖 Đã tạo vai trò ' + gdRoleName(g) + ' trên Discord cho cả bang', 'role')]);
    } else if (g.role && g.rsig !== sig) {
      budget--; const r = await gdDc(env, 'PATCH', '/guilds/' + G + '/roles/' + g.role, { name: gdRoleName(g), color: gdRoleCol(g.col), hoist: true });
      if (r.ok) await db.prepare('UPDATE gd_g SET rsig = ? WHERE id = ?').bind(sig, g.id).run();
      else if (r.st === 404) await db.batch([db.prepare("UPDATE gd_g SET role = '', rsig = '' WHERE id = ?").bind(g.id), db.prepare('UPDATE gd_m SET rs = 0 WHERE gid = ?').bind(g.id)]); // ai đó xoá tay vai trò → tạo lại
    }
  }
  const ms = (await db.prepare("SELECT m.sid, m.uid, g.role FROM gd_m m JOIN gd_g g ON g.id = m.gid WHERE g.dead = 0 AND g.role <> '' AND (m.rs = 0 OR (m.rs > 1 AND m.rs < ?)) LIMIT 6").bind(now - 6 * 3600).all()).results || [];
  for (const m of ms) {
    if (budget <= 0) return;
    let uid = String(m.uid || '');
    if (!/^\d{15,21}$/.test(uid)) {
      if (look-- <= 0) return;
      uid = (await dcLinked(env, m.sid)) || (await ipDiscordOf(env, m.sid)); // 12/12: liên kết qua Trạm đi trước
      if (!/^\d{15,21}$/.test(uid)) { await db.prepare('UPDATE gd_m SET rs = ? WHERE sid = ?').bind(now, m.sid).run(); continue; } // chưa liên kết Discord → thử lại sau 6 giờ
      await db.prepare('UPDATE gd_m SET uid = ? WHERE sid = ?').bind(uid, m.sid).run();
    }
    budget--; const r = await gdDc(env, 'PUT', '/guilds/' + G + '/members/' + uid + '/roles/' + m.role);
    await db.prepare('UPDATE gd_m SET rs = ? WHERE sid = ?').bind(r.ok ? 1 : now, m.sid).run();
  }
}
// ---- 3) DỮ LIỆU TRẢ VỀ APP ----
function gdPub(C) { return { fee: C.fee, cd: C.cd, base: C.base, perLv: C.perLv, lv: C.lv, slotAdd: C.slotAdd, slotCost: C.slotCost, slotMax: C.slotMax, rename: C.rename, restyle: C.restyle, vices: C.vices, reqMax: C.reqMax, kill: C.kill, killSmall: C.killSmall, war: C.war, tk: C.tk, pairMax: C.pairMax, minsPt: C.minsPt, minsCap: C.minsCap, prize: C.prize, prizeMin: C.prizeMin, prizeDays: C.prizeDays, qXp: C.qXp, qFund: C.qFund, qEach: C.qEach, qMin: C.qMin, warDur: C.warDur, warFee: C.warFee, warWinXp: C.warWinXp, warWinFund: C.warWinFund, warMinK: C.warMinK, warMinN: C.warMinN, roleMin: C.roleMin, giveMin: C.giveMin, giveMax: C.giveMax }; }
function gdBase(C, g, now) {
  const lv = gdLv(C, g.xp);
  return { id: g.id, name: g.name, tag: g.tag, emb: g.emb, col: g.col, lv, xp: g.xp, xpL: C.lv[lv - 1] || 0, xpN: lv < C.lv.length ? C.lv[lv] : null, n: g.n, cap: gdCap(C, g), slots: g.slots, open: g.open, rmsg: g.rmsg, won: g.won > now ? g.won : 0, best: g.best || '' };
}
async function gdOnline(env) { const s = new Set(); try { const L = await ipPlayers(env); for (const p of L || []) { const sid = String(p && (p.steamId || p.steam_id || p.id) || ''); if (sid) s.add(sid); } } catch (e) {} return s; }
async function gdGuilds(db, ids) {
  ids = [...new Set(ids.filter((x) => x > 0))]; if (!ids.length) return new Map();
  const r = (await db.prepare('SELECT id, name, tag, emb, col, lv, n, dead FROM gd_g WHERE id IN (' + ids.map(() => '?').join(',') + ')').bind(...ids).all()).results || [];
  return new Map(r.map((g) => [g.id, g]));
}
function gdWarOut(w, G, mine) {
  const s = (id) => { const g = G.get(id) || {}; return { id, name: g.name || '?', tag: g.tag || '?', emb: g.emb || 0, col: g.col || 0, lv: g.lv || 1, n: g.n || 0 }; };
  return { id: w.id, st: w.st, at: w.at, t0: w.t0, t1: w.t1, ka: w.ka, kb: w.kb, win: w.win, fee: w.fee, a: s(w.a), b: s(w.b), side: mine === w.a ? 'a' : mine === w.b ? 'b' : '' };
}
async function gdState(env, db, C, sid, owner, extra) {
  const now = gdNow(), wk = gWeek(0);
  const [m0, pays] = await db.batch([db.prepare('SELECT * FROM gd_m WHERE sid = ?').bind(sid), db.prepare('SELECT amt, why, at FROM gd_pay WHERE sid = ? AND st = 1 AND at > ? ORDER BY id DESC LIMIT 4').bind(sid, now - 14 * 86400)]);
  const me = m0.results && m0.results[0];
  const base = Object.assign({ ok: true, now, wk, end: gdWkEnd(wk), cfg: gdPub(C), owner: !!owner, pays: pays.results || [], quests: gdQuests(wk).map((q) => ({ id: q.id, t: q.t, d: q.d, per: q.per, min: q.min, max: q.max, div: q.div || 0 })) }, extra || {});
  if (!me) {
    const [cd, rq] = await db.batch([db.prepare('SELECT until FROM gd_cd WHERE sid = ?').bind(sid),
      db.prepare('SELECT g.id, r.at, g.name, g.tag, g.emb, g.col, g.lv, g.n, g.xp, g.slots, g.open, g.rmsg, g.won, g.best FROM gd_r r JOIN gd_g g ON g.id = r.gid WHERE r.sid = ? AND g.dead = 0 AND r.at > ? ORDER BY r.at DESC').bind(sid, now - C.reqTtl)]);
    const c = cd.results && cd.results[0];
    return Object.assign(base, { me: null, g: null, cd: C.cd > 0 && c && c.until > now ? c.until : 0, reqs: (rq.results || []).map((r) => Object.assign(gdBase(C, r, now), { at: r.at })) });
  }
  const [gr, mem, wm, wr, logs, req, wars, rk] = await db.batch([
    db.prepare('SELECT * FROM gd_g WHERE id = ?').bind(me.gid),
    db.prepare('SELECT sid, rk, name, at, give, pts FROM gd_m WHERE gid = ?').bind(me.gid),
    db.prepare('SELECT sid, pts, k, mins FROM gd_wm WHERE wk = ? AND gid = ?').bind(wk, me.gid),
    db.prepare('SELECT * FROM gd_w WHERE wk = ? AND gid = ?').bind(wk, me.gid),
    db.prepare('SELECT at, t, k FROM gd_log WHERE gid = ? ORDER BY id DESC LIMIT 30').bind(me.gid),
    db.prepare('SELECT sid, name, msg, at FROM gd_r WHERE gid = ? AND at > ? ORDER BY at ASC LIMIT 12').bind(me.gid, now - C.reqTtl),
    db.prepare('SELECT * FROM gd_war WHERE (a = ? OR b = ?) AND (st IN (0, 1) OR (st = 2 AND t1 > ?) OR (st = 3 AND at > ?)) ORDER BY id DESC LIMIT 6').bind(me.gid, me.gid, now - 3 * 86400, now - C.warCd),
    db.prepare('SELECT (SELECT COUNT(*) FROM gd_w w JOIN gd_g g ON g.id = w.gid WHERE w.wk = ? AND g.dead = 0 AND w.pts > COALESCE((SELECT pts FROM gd_w WHERE wk = ? AND gid = ?), 0)) AS above, (SELECT COUNT(*) FROM gd_w w JOIN gd_g g ON g.id = w.gid WHERE w.wk = ? AND g.dead = 0 AND w.pts > 0) AS tot').bind(wk, wk, me.gid, wk),
  ]);
  const g = gr.results && gr.results[0];
  if (!g || g.dead) { await db.prepare('DELETE FROM gd_m WHERE sid = ?').bind(sid).run(); gdDrop(); return Object.assign(base, { me: null, g: null, cd: 0, reqs: [] }); }
  const on = await gdOnline(env), W = new Map((wm.results || []).map((x) => [String(x.sid), x])), w = (wr.results && wr.results[0]) || { pts: 0, k: 0, big: 0, ok: 0, mins: 0, tk: 0, d: 0, q: '', n0: g.n };
  const members = (mem.results || []).map((m) => { const x = W.get(String(m.sid)) || {}; return { sid: String(m.sid), name: m.name || ('Người chơi ' + String(m.sid).slice(-4)), rk: m.rk, at: m.at, give: m.give, pts: m.pts, wp: x.pts || 0, wk: x.k || 0, wm: x.mins || 0, on: on.has(String(m.sid)) }; })
    .sort((a, b) => b.rk - a.rk || b.wp - a.wp || a.at - b.at);
  const done = new Set(String(w.q || '').split(',').filter(Boolean));
  const quests = gdQuests(wk).map((q) => { const n = gdQn(q, w.n0); return { id: q.id, t: q.t, d: q.d.replace('{n}', n), n, p: Math.min(n, gdQp(q, w)), done: done.has(q.id) }; });
  const wl = wars.results || [], G = await gdGuilds(db, [].concat(...wl.map((x) => [x.a, x.b])));
  let warCd = 0; for (const x of wl) { if (x.a === g.id && x.st === 3) warCd = Math.max(warCd, x.at + C.warCd); if (x.st === 2) warCd = Math.max(warCd, x.t1 + C.warCd); }
  const r0 = rk.results && rk.results[0], my = members.find((x) => x.sid === sid) || {};
  return Object.assign(base, {
    me: { sid, rk: me.rk, at: me.at, give: me.give, pts: me.pts, wp: my.wp || 0, wk: my.wk || 0, wm: my.wm || 0 },
    g: Object.assign(gdBase(C, g, now), { lead: g.lead, fund: g.fund, role: !!g.role, w: { pts: w.pts, k: w.k, big: w.big, ok: w.ok, mins: w.mins, tk: w.tk, d: w.d, rank: w.pts > 0 && r0 ? r0.above + 1 : 0, of: r0 ? r0.tot : 0 },
      quests, mem: members, log: logs.results || [], req: me.rk >= 1 ? (req.results || []) : [], reqN: (req.results || []).length,
      wars: wl.map((x) => gdWarOut(x, G, g.id)), warCd: warCd > now ? warCd : 0 }),
  });
}
async function gdList(db, C) { // bảng tuyển quân (giữ 10 giây, giống nhau cho mọi người)
  const wk = gWeek(0); if (GDL.v && GDL.k === 'l' + wk && Date.now() - GDL.at < 10e3) return GDL.v;
  const now = gdNow(), r = (await db.prepare('SELECT g.*, COALESCE(w.pts, 0) AS wp FROM gd_g g LEFT JOIN gd_w w ON w.gid = g.id AND w.wk = ? WHERE g.dead = 0 ORDER BY (g.open > 0) DESC, wp DESC, g.xp DESC LIMIT 80').bind(wk).all()).results || [];
  const v = r.map((g) => Object.assign(gdBase(C, g, now), { wp: g.wp }));
  GDL = { at: Date.now(), k: 'l' + wk, v }; return v;
}
async function gdRank(db, C) {
  const wk = gWeek(0), pw = gWeek(1), now = gdNow();
  const [a, b] = await db.batch([
    db.prepare('SELECT w.gid, w.pts, w.k, w.tk, w.mins, w.ok, w.d, g.* FROM gd_w w JOIN gd_g g ON g.id = w.gid WHERE w.wk = ? AND g.dead = 0 ORDER BY w.pts DESC, w.k DESC, w.gid ASC LIMIT 20').bind(wk),
    db.prepare('SELECT w.gid, w.pts, w.k, g.* FROM gd_w w JOIN gd_g g ON g.id = w.gid WHERE w.wk = ? AND w.pts > 0 ORDER BY w.pts DESC, w.k DESC, w.gid ASC LIMIT 3').bind(pw)]);
  const row = (x) => Object.assign(gdBase(C, x, now), { id: x.gid, pts: x.pts, k: x.k, tk: x.tk || 0, mins: x.mins || 0, ok: x.ok || 0, d: x.d || 0 });
  return { wk, end: gdWkEnd(wk), pw, rows: (a.results || []).map(row), last: (b.results || []).map(row) };
}
async function gdWarsAll(db) {
  const now = gdNow(), r = (await db.prepare('SELECT * FROM gd_war WHERE st IN (0, 1) OR (st = 2 AND t1 > ?) ORDER BY (st = 1) DESC, (st = 0) DESC, id DESC LIMIT 30').bind(now - 3 * 86400).all()).results || [];
  const G = await gdGuilds(db, [].concat(...r.map((x) => [x.a, x.b])));
  return r.map((x) => gdWarOut(x, G, 0));
}
// ---- 4) /v1/online?av=1: tag bang của người đang chơi (popup hạ gục) + các cặp bang đang chiến tranh ----
async function gdOnlineTags(env) {
  if (!env.DB) return null;
  if (GDT.v && Date.now() - GDT.at < 30e3) return GDT.v;
  const db = await gdDb(env), M = await gdMap(db), L = (await ipPlayers(env).catch(() => null)) || [], gt = [];
  for (const p of Array.isArray(L) ? L : []) {
    const sid = String(p && (p.steamId || p.steam_id || p.id) || ''), m = M.get(sid); if (!m) continue;
    const nm = String(p.name || p.persona_name || p.steam_name || p.display_name || p.playerName || m.name || '').trim(); if (!nm) continue;
    gt.push([nm.slice(0, 64), m.tag, (GD_COL[m.col] || GD_COL[2])[1], String(m.lv || 1)]);
  }
  const W = await gdWarMap(db), gw = [];
  if (W.size) { const G = await gdGuilds(db, [].concat(...[...W.values()].map((w) => [w.a, w.b]))); for (const w of W.values()) { const a = G.get(w.a), b = G.get(w.b); if (a && b) gw.push([a.tag, b.tag]); } }
  GDT = { at: Date.now(), v: { gt, gw } }; return GDT.v;
}
// ===================== 13/12 21:46 (chủ server): SKIN BANG =====================
// Trưởng / phó bang chỉnh bộ màu ngay trong tab BANG HỘI (mục SKIN BANG) → trả 300.000đ → Trạm cấp MÃ SKIN BANG và KHOÁ bộ màu đó
// cho riêng bang 30 ngày (hết hạn thì gia hạn 300.000đ). Người ngoài bang không áp được bộ màu này (kể cả tự chỉnh giống ở tab Ngoại hình).
// 14/12 22:57 chủ server: cả 3 (skin bang 300.000đ, vé dùng 10.000đ, tự động áp 10.000đ) thành VĨNH VIỄN, trả 1 lần.
// Thành viên muốn dùng: 10.000đ / người / 30 ngày → bấm ÁP SKIN BANG là lên con đang chơi (mọi loài).
// Rời bang / bị mời ra / bang giải tán → mất quyền ngay + con đang mang skin bang về skin mặc định (đang trong game thì đổi liền,
// chưa vào game / đang chơi loài khác thì đổi khi người đó chơi lại đúng loài đó). Thanh toán tự động như gói thành viên.
const GSK = { fee: 300000, use: 10000, days: 30, perm: true }; // days = 30 chỉ còn để app cũ (≤ 8.4) hiện chữ như trước, app mới đọc perm // 14/12 22:57 (chủ server): skin bang, vé dùng, tự động áp skin → VĨNH VIỄN, trả 1 lần
const GSK_FOREVER = 4102444800; // 1/1/2100 — app coi > 4e9 là vĩnh viễn
const gskName = () => GSK.perm ? 'vĩnh viễn' : GSK.days + ' ngày';
const GSK_REG = ['body', 'markings', 'flank', 'underbelly', 'detail1', 'eyes', 'male_display', 'teeth', 'mouth', 'claws'];
const GSK_MAIN = ['body', 'markings', 'flank', 'underbelly', 'detail1'];
const GSK_DEF = { body: '#ab8053', markings: '#423e38', flank: '#69584c', underbelly: '#c0a97d', detail1: '#141414', eyes: '#ffffff', male_display: '#d86b34', teeth: '#e8e1d0', mouth: '#7a3a3a', claws: '#3a3a3a' };
function gskNorm(x) {
  if (!x || typeof x !== 'object') return null;
  const src = x.c && typeof x.c === 'object' ? x.c : {}, c = {};
  for (const k of GSK_REG) { const v = String(src[k] || '').toLowerCase(); if (!/^#[0-9a-f]{6}$/.test(v)) return null; c[k] = v; }
  const int = (v, hi) => Math.max(0, Math.min(hi, Math.round(Number(v) || 0)));
  const out = { c, variation: int(x.variation, 20), pattern: int(x.pattern, 5), theme: int(x.theme, 20) };
  if (typeof x.female === 'boolean') out.female = x.female; // 15/12: giới tính do trưởng bang chọn cho cả bang (không có → theo từng con)
  // 26/12 (chủ server 12:14 "skin studio của mình áp dụng cho cả skin bang"): x = số thô từng vùng lấy từ bảng màu của mình (Rực, Đen viền, mẫu sẵn). c vẫn là màu để hiện ô màu, app cũ chỉ đọc c.
  if (x.x != null) { if (typeof x.x !== 'object') return null; const X = {}; for (const k of GSK_REG) { const m = daMau(x.x[k], true, DA_KEY.indexOf(k)); if (!m) return null; X[k] = m.map((z) => Math.round(z * 1e4) / 1e4); } out.x = X; }
  return out;
}
// 15/12 (chủ server): MÀU THEO TỪNG LOÀI — cùng một bộ màu lên loài khác trông khác hẳn, nên ngoài màu chung bang lưu thêm bộ màu riêng cho từng loài.
// Bản lưu (cột sk): { c, variation, pattern, theme, female?, sp: { <khoá loài>: { n: 'Tyrannosaurus', c, variation, pattern, theme, female? } } }
const GSK_SPMAX = 40;
const gskSpName = (s) => String(s || '').replace(/^BP_/, '').replace(/_C$/, '').replace(/[^A-Za-z ]/g, '').replace(/\s+/g, ' ').trim().slice(0, 40);
function gskNormAll(x) { // đọc cả bản lưu: màu chung + màu riêng từng loài (dòng hỏng thì bỏ dòng đó)
  const d = gskNorm(x); if (!d) return null;
  const src = x.sp && typeof x.sp === 'object' ? x.sp : null, sp = {}; let n = 0;
  if (src) for (const k of Object.keys(src)) {
    if (n >= GSK_SPMAX) break;
    const kk = gskSp(k), e = kk ? gskNorm(src[k]) : null; if (!e || sp[kk]) continue;
    sp[kk] = Object.assign({ n: gskSpName(src[k] && src[k].n) || kk }, e); n++;
  }
  if (n) d.sp = sp;
  return d;
}
const gskPick = (d, cls) => (d && d.sp && d.sp[gskSp(cls)]) || d; // bộ màu dùng cho 1 loài: có màu riêng thì lấy, không thì màu chung
const gskRgb = (h) => [1, 3, 5].map((i) => parseInt(String(h).slice(i, i + 2), 16) || 0);
const gskCmp = (d, k) => gskRgb(d.x && d.x[k] ? gskHex(d.x[k]) : d.c[k]); // có số thô thì so theo số thô (cắt về 0 – 1): màu Rực / Đen viền cùng số thì cũng là trùng
function gskSame(a, b) { // 5 vùng màu chính lệch không quá 14/255 mỗi kênh → coi là cùng một skin
  for (const k of GSK_MAIN) { const p = gskCmp(a, k), q = gskCmp(b, k); for (let i = 0; i < 3; i++) if (Math.abs(p[i] - q[i]) > 14) return false; }
  return true;
}
const gskLin = (h) => gskRgb(h).map((v) => { const c = v / 255; return Math.round((c <= 0.04045 ? c / 12.92 : Math.pow((c + 0.055) / 1.055, 2.4)) * 1e6) / 1e6; }).concat([1]);
const gskHex = (a) => '#' + [0, 1, 2].map((i) => { const l = Math.max(0, Math.min(1, Number(a && a[i]) || 0)), c = l <= 0.0031308 ? l * 12.92 : 1.055 * Math.pow(l, 1 / 2.4) - 0.055; return ('0' + Math.round(c * 255).toString(16)).slice(-2); }).join('');
function gskPayload(d, cls, fem) {
  const out = { class: cls, female: typeof d.female === 'boolean' ? d.female : !!fem, variation: Number(d.variation) || 0, pattern: Number(d.pattern) || 0, theme: Number(d.theme) || 0 }; // 15/12 (chủ server): skin bang có đủ Biến thể · Hoạ tiết · Chủ đề, không giới hạn
  for (const k of GSK_REG) out[k] = gskLin(d.c[k]);
  if (d.x) out.x = d.x; // số thô: chỉ plugin của mình dùng (daAp), không gửi cho IslePilot
  return out;
}
const gskSp = (s) => String(s || '').replace(/^BP_/, '').replace(/_C$/, '').toLowerCase().replace(/[^a-z]/g, '');
const gskDate = (t) => { const d = new Date((Number(t) + 7 * 3600) * 1000); return d.getUTCDate() + '/' + (d.getUTCMonth() + 1); };
function gskCode() { const A = 'ABCDEFGHJKLMNPQRSTUVWXYZ23456789', r = new Uint8Array(6); crypto.getRandomValues(r); return 'SKB-' + Array.from(r, (x) => A[x % A.length]).join(''); }
const gskOk = (r) => r && r.status >= 200 && r.status < 300 && !(r.data && (r.data.error || r.data.ok === false));
let gskMem = { at: 0, L: null };
async function gskActive(env, db) { // skin bang còn độc quyền (nhớ 60 giây)
  if (gskMem.L && Date.now() - gskMem.at < 60e3) return gskMem.L;
  db = db || (await gdDb(env).catch(() => null)); if (!db) return [];
  const r = await db.prepare('SELECT s.gid, s.sk, s.code, s.until, g.tag FROM gd_skin s JOIN gd_g g ON g.id = s.gid WHERE s.until > ? AND g.dead = 0').bind(gdNow()).all();
  const L = [];
  for (const x of r.results || []) {
    let d = null; try { d = gskNormAll(JSON.parse(x.sk)); } catch (e) {} if (!d) continue;
    L.push({ gid: x.gid, tag: x.tag, code: x.code, until: x.until, d });
    if (d.sp) for (const k of Object.keys(d.sp)) L.push({ gid: x.gid, tag: x.tag, code: x.code, until: x.until, d: d.sp[k] }); // màu riêng từng loài cũng là màu độc quyền của bang
  }
  gskMem = { at: Date.now(), L }; return L;
}
async function gskTaken(env, db, gid, d) { const L = await gskActive(env, db); return L.find((x) => x.gid !== gid && gskSame(d, x.d)) || null; }
// tab Ngoại hình: bộ màu trùng skin bang đang độc quyền → chỉ người của bang đó còn vé mới áp được. Trả { m: lời chặn, own: gid nếu là skin bang của chính người này }
async function gskCheck(env, sid, out, bang) { // bang = mã bang khi trưởng / phó bang đang chỉnh skin bang (xem thử màu của chính bang mình thì không cần vé)
  try {
    const L = await gskActive(env); if (!L.length) return { m: '' };
    const c = {}; for (const k of GSK_MAIN) { if (!Array.isArray(out[k])) return { m: '' }; c[k] = gskHex(out[k]); }
    const hit = L.find((x) => gskSame({ c }, x.d)); if (!hit) return { m: '' };
    const db = await gdDb(env), now = gdNow();
    const [m, u] = await db.batch([db.prepare('SELECT gid FROM gd_m WHERE sid = ?').bind(sid), db.prepare('SELECT gid, until FROM gd_skinu WHERE sid = ?').bind(sid)]);
    const mg = m.results && m.results[0], uu = u.results && u.results[0];
    if (mg && mg.gid === hit.gid) return (uu && uu.gid === hit.gid && uu.until > now) || bang === hit.gid ? { m: '', own: hit.gid } : { m: 'Đây là skin độc quyền của bang bạn — mua vé dùng skin bang (' + GSK.use.toLocaleString('vi-VN') + 'đ · ' + gskName() + ') ở tab BANG HỘI → SKIN BANG.' };
    return { m: 'Bộ màu này là skin độc quyền của bang [' + hit.tag + '] — chọn màu khác nhé.' };
  } catch (e) { return { m: '' }; }
}
async function gskState(env, db, sid, me, g) {
  const now = gdNow(), o = { ok: true, fee: GSK.fee, use: GSK.use, days: GSK.days, perm: !!GSK.perm, now, g: null, rk: -1, sk: null, pass: null, users: 0, def: GSK_DEF, spmax: GSK_SPMAX }; // spmax: Trạm này nhận màu riêng từng loài (app chỉ hiện mục đó khi có)
  if (!me || !g) return o;
  o.g = { id: g.id, tag: g.tag, name: g.name, col: g.col }; o.rk = me.rk;
  const [s, u, n] = await db.batch([db.prepare('SELECT * FROM gd_skin WHERE gid = ?').bind(g.id), db.prepare('SELECT gid, until FROM gd_skinu WHERE sid = ?').bind(sid),
    db.prepare('SELECT COUNT(*) AS c FROM gd_skinu WHERE gid = ? AND until > ?').bind(g.id, now)]);
  const row = s.results && s.results[0];
  if (row) { let d = null; try { d = gskNormAll(JSON.parse(row.sk)); } catch (e) {} o.sk = { code: row.code, d, until: row.until, on: row.until > now, at: row.at, upd: row.upd, by: row.byn || '' }; }
  const uu = u.results && u.results[0]; if (uu && uu.gid === g.id) o.pass = { until: uu.until, on: uu.until > now };
  const au = await db.prepare('SELECT gid, until FROM gd_skauto WHERE sid = ?').bind(sid).first(); if (au && au.gid === g.id) o.apass = { until: au.until, on: au.until > now }; // z176: gói tự động áp skin
  o.users = (n.results && n.results[0] && n.results[0].c) || 0;
  return o;
}
async function gskOrder(env, kind, sid, name, g, vnd, extra) {
  const C = payCfg(env); if (!C.ready || !env.KV) return [{ ok: false, message: 'Thanh toán đang bảo trì — thử lại sau.' }, 200];
  const S = await getSec(env); if (S.ban.includes(sid)) return [{ ok: false, code: 'banned', message: 'Steam ID này đã bị chủ server khoá.' }, 200];
  const rnd = new Uint32Array(1); crypto.getRandomValues(rnd);
  const code = 'VNUT' + String(10000000 + (rnd[0] % 90000000));
  const pname = (kind === 'gskin' ? 'Skin bang [' : kind === 'gauto' ? 'Tự động áp skin [' : 'Vé skin bang [') + g.tag + '] · ' + gskName();
  const ord = Object.assign({ kind, code, sid, name: String(name || '').replace(/[\x00-\x1f<>]/g, '').slice(0, 32), gid: g.id, tag: g.tag, k: kind, pname, days: GSK.days, perm: !!GSK.perm, vnd, at: Date.now(), st: 'pending', paid: 0 }, extra || {});
  await env.KV.put('ord:' + code, JSON.stringify(ord), { expirationTtl: 7 * 86400 });
  const des = 'TIENSINHHOAT2027 ' + code.slice(4);
  return await payAlt(env, [{ ok: true, order: code, kind, vnd, days: GSK.days, perm: !!GSK.perm, pkg: kind, pname, bank: C.bank, acc: C.acc, holder: C.name, des, qr: payQr(C, vnd, des), ttl: 7 * 86400 }, 200], code);
}
// tiền về (SePay / ngân hàng 2 admin duyệt / PayPal) → mở / gia hạn skin bang hoặc vé thành viên
async function gskPaid(env, o, code, txid, amt) {
  const now = gdNow(); o.st = 'paid'; o.paidAt = Date.now(); delete o.err;
  try {
    const db = await gdDb(env); if (!db) throw new Error('Bang hội đang bảo trì');
    if (o.kind === 'gskin') {
      const g = await db.prepare('SELECT id, tag FROM gd_g WHERE id = ? AND dead = 0').bind(o.gid).first();
      if (!g) throw new Error('Bang đã giải tán trước khi tiền về — báo chủ server để hoàn tiền');
      const row = await db.prepare('SELECT * FROM gd_skin WHERE gid = ?').bind(o.gid).first();
      const until = (o.perm || GSK.perm) ? GSK_FOREVER : Math.max(now, row ? Number(row.until) || 0 : 0) + o.days * 86400;
      let sk = o.sk || (row && row.sk) || null;
      if (!sk) throw new Error('Đơn thiếu bộ màu skin');
      if (o.sk && row && row.sk) { try { const old = gskNormAll(JSON.parse(row.sk)), nw = gskNorm(JSON.parse(o.sk)); if (old && old.sp && nw) { nw.sp = old.sp; sk = JSON.stringify(nw); } } catch (e) {} } // 15/12: giữ màu riêng từng loài
      if (row) {
        await db.batch([db.prepare('UPDATE gd_skin SET sk = ?, until = ?, upd = ?, by = ?, byn = ? WHERE gid = ?').bind(sk, until, now, o.sid, o.name || '', o.gid),
          gdLogQ(db, o.gid, '🎨 ' + (o.name || 'Trưởng bang') + (row.until > now ? ' gia hạn' : ' mở lại') + ' skin bang · ' + (until >= GSK_FOREVER ? 'độc quyền vĩnh viễn' : 'độc quyền tới ' + gskDate(until)), 'skin')]);
      } else {
        let ok = false;
        for (let i = 0; i < 5 && !ok; i++) ok = !!(await db.prepare('INSERT INTO gd_skin (gid, code, sk, by, byn, at, until, upd) VALUES (?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT DO NOTHING RETURNING gid').bind(o.gid, gskCode(), sk, o.sid, o.name || '', now, until, now).first());
        if (!ok) throw new Error('Chưa tạo được mã skin bang');
        await gdLogQ(db, o.gid, '🎨 ' + (o.name || 'Trưởng bang') + ' mở skin bang · ' + (until >= GSK_FOREVER ? 'độc quyền vĩnh viễn' : 'độc quyền tới ' + gskDate(until)), 'skin').run();
      }
      o.e = until; gskMem.at = 0;
    } else {
      const m = await db.prepare('SELECT gid FROM gd_m WHERE sid = ?').bind(o.sid).first();
      if (!m || m.gid !== o.gid) throw new Error('Đã rời bang trước khi tiền về — báo chủ server để hoàn tiền');
      const tbl = o.kind === 'gauto' ? 'gd_skauto' : 'gd_skinu'; // z176: gauto = tự động áp skin (gói riêng)
      const u = await db.prepare('SELECT gid, until FROM ' + tbl + ' WHERE sid = ?').bind(o.sid).first();
      const until = (o.perm || GSK.perm) ? GSK_FOREVER : Math.max(now, u && u.gid === o.gid ? Number(u.until) || 0 : 0) + o.days * 86400;
      await db.prepare('INSERT INTO ' + tbl + ' (sid, gid, until, at) VALUES (?, ?, ?, ?) ON CONFLICT(sid) DO UPDATE SET gid = excluded.gid, until = excluded.until, at = excluded.at').bind(o.sid, o.gid, until, now).run();
      o.e = until; GSKW.actAt = 0; // z185: danh sách tự áp skin đọc lại ngay
    }
  } catch (e) { o.err = String(e && e.message || e).slice(0, 140); }
  await env.KV.put('ord:' + code, JSON.stringify(o), { expirationTtl: 30 * 86400 });
  await payLog(env, { k: o.kind + '_paid', tx: txid, amt, code, sid: o.sid, name: o.name, pk: o.k, e: o.e, err: o.err });
}
// rời bang: mất vé + con đang mang skin bang về skin mặc định (chưa vào game / đang chơi loài khác → đánh dấu chờ)
// 13/12 23:35: khoá IslePilot của Trạm thiếu quyền skinshop:admin (POST /players/{sid}/skin/apply) → báo người chơi bằng tiếng Việt,
// việc nền (đưa về skin mặc định) nghỉ 15 phút rồi thử lại — khoá mới có quyền (đã đẩy lại Trạm) là tự chạy lại.
let GSK_SCOPE_AT = 0;
function gskScopeErr(r) { return !!r && (r.status === 403 || /missing required scope|skinshop:admin|forbidden/i.test(JSON.stringify(r.data || ''))); }
const GSK_SCOPE_MSG = 'Chưa áp được skin bang lúc này — máy chủ chưa mở quyền áp skin. Thử lại sau ít phút.';
async function gskResetNow(env, sid, x) { // 'ok' đã về skin mặc định · 'other' đang chơi loài khác · 'off' chưa thấy trong game
  let P = null; try { P = await ipPlayerNow(env, sid); } catch (e) {}
  const d = P ? (P.dino && typeof P.dino === 'object' ? P.dino : P) : null;
  const live = d ? gskSp(d.species || d.dino_species || d.class || d.dino_class || d.className || '') : '';
  if (!live) return 'off';
  if (live !== gskSp(x.cls)) return 'other';
  if (Date.now() - GSK_SCOPE_AT < 15 * 60e3) return 'off'; // khoá thiếu quyền áp skin → chờ (không gọi IslePilot vô ích)
  const r = await daAp(env, sid, gskPayload(gskNorm({ c: GSK_DEF }), x.cls, !!x.fem));
  if (gskScopeErr(r)) GSK_SCOPE_AT = Date.now();
  return gskOk(r) ? 'ok' : 'off';
}
async function gskOut(env, db, sid, gid) {
  try {
    await db.prepare('DELETE FROM gd_skinu WHERE sid = ? AND gid = ?').bind(sid, gid).run();
    const x = await db.prepare('SELECT * FROM gd_skinx WHERE sid = ? AND gid = ?').bind(sid, gid).first(); if (!x) return;
    if ((await gskResetNow(env, sid, x)) === 'ok') await db.prepare('DELETE FROM gd_skinx WHERE sid = ?').bind(sid).run();
    else await db.prepare('UPDATE gd_skinx SET pend = 1 WHERE sid = ?').bind(sid).run();
  } catch (e) {}
}
async function gskRetry(env, db, sid) {
  try {
    const x = await db.prepare('SELECT * FROM gd_skinx WHERE sid = ? AND pend = 1').bind(sid).first(); if (!x) return;
    if (gdNow() - x.at > 60 * 86400) { await db.prepare('DELETE FROM gd_skinx WHERE sid = ?').bind(sid).run(); return; }
    if ((await gskResetNow(env, sid, x)) === 'ok') await db.prepare('DELETE FROM gd_skinx WHERE sid = ?').bind(sid).run();
  } catch (e) {}
}
let GSKJ = 0;
async function gskJobs(env, db) { // 2 phút / lần: người đang chờ về skin mặc định mà đang online → đổi (tối đa 5 người / lần, không hỏi thêm IslePilot khi không có ai)
  if (Date.now() - GSKJ < 120e3) return; GSKJ = Date.now();
  const R = (await db.prepare('SELECT sid FROM gd_skinx WHERE pend = 1 LIMIT 50').all()).results || []; if (!R.length) return;
  let on = null; try { const L = await ipPlayers(env); if (Array.isArray(L)) on = new Set(L.map((p) => String(p.steamId || p.steam_id || p.id))); } catch (e) {}
  if (!on) return;
  let n = 0; for (const x of R) { if (!on.has(String(x.sid))) continue; await gskRetry(env, db, String(x.sid)); if (++n >= 5) break; }
}


// 14/12 (z185): TỰ ĐỘNG ÁP LẠI SKIN BANG chạy thẳng trên Trạm (VPS) — không cần app đang mở, không phụ thuộc công tắc trong app.
// Mỗi ~4 giây đọc getplayerdata (trạm chuyển tiếp, 2 giây/lần) cho người còn: gói TỰ ĐỘNG + vé dùng skin bang + skin bang còn hạn + còn ở trong bang.
// Con mới = biến khỏi danh sách (chết / thoát) rồi có lại · đổi loài / giới tính · độ lớn tụt hoặc nhảy vọt (lấy con khác từ kho).
// Chờ con đứng yên 7 giây rồi áp; áp lại thêm 1 lần sau ~30 giây (kho IslePilot có thể đè skin cũ của con vừa lấy ra).
const GSKW = { at: 0, busy: null, err: '', act: null, actAt: 0, st: new Map(), n: 0, last: '' };
function gskWatchBg(env, ctx) {
  if (!env.DB || !env.ISLEPILOT_API_KEY || GSKW.busy || Date.now() - GSKW.at < 4000) return;
  GSKW.at = Date.now();
  GSKW.busy = gskWatch(env).catch((e) => { GSKW.err = String(e && e.message || e).slice(0, 200); }).finally(() => { GSKW.busy = null; });
  try { if (ctx && ctx.waitUntil) ctx.waitUntil(GSKW.busy); } catch (e) {}
}
function gskMark(sid, cls, fem, auto) { // vừa áp xong (bấm tay hoặc app tự áp) → Trạm không áp trùng cho cùng con
  const s = GSKW.st.get(sid) || {}; Object.assign(s, { gone: false, cls, fem: !!fem, pend: 0, tries: 0, okAt: Date.now(), conf: auto ? Date.now() + 30e3 : 0 }); GSKW.st.set(sid, s);
}
async function gskWatch(env) {
  const db = await gdDb(env); if (!db) return;
  const now = gdNow();
  if (!GSKW.act || Date.now() - GSKW.actAt > 60e3) {
    const R = (await db.prepare('SELECT a.sid AS sid, a.gid AS gid FROM gd_skauto a JOIN gd_skinu u ON u.sid = a.sid AND u.gid = a.gid AND u.until > ? JOIN gd_skin k ON k.gid = a.gid AND k.until > ? JOIN gd_m m ON m.sid = a.sid AND m.gid = a.gid WHERE a.until > ?').bind(now, now, now).all()).results || [];
    GSKW.act = new Map(R.map((r) => [String(r.sid), Number(r.gid)])); GSKW.actAt = Date.now();
    for (const k of [...GSKW.st.keys()]) if (!GSKW.act.has(k)) GSKW.st.delete(k);
  }
  if (!GSKW.act.size) return;
  const txt = String(await pdShared(env) || ''); if (!txt.trim()) return; // không đọc được / máy chủ trống → giữ nguyên trạng thái
  const lines = txt.split(/\r?\n/), T = Date.now();
  for (const [sid, gid] of GSKW.act) {
    const line = lines.find((l) => l.indexOf(sid) >= 0) || '', f = line ? rcFields(line) : null;
    const raw = f ? kfClean(f.Class || f.Dino || f.Species || '') : '';
    let s = GSKW.st.get(sid);
    if (!raw) { if (s) { s.gone = true; s.pend = 0; s.conf = 0; } else GSKW.st.set(sid, { gone: true }); continue; }
    const cls = 'BP_' + raw.replace(/\s+/g, '') + '_C', fem = /^f/i.test(f.Gender || ''), gx = parseFloat(f.Growth), g = isFinite(gx) ? (gx <= 1.0001 ? gx * 100 : gx) : null;
    if (!s || (!s.cls && !s.gone)) { GSKW.st.set(sid, { cls, fem, g, okAt: 0 }); continue; } // lần đầu thấy (Trạm vừa khởi động) → coi con đang chơi đã có skin
    const fresh = s.gone || s.cls !== cls || s.fem !== fem || (g != null && s.g != null && (g < s.g - 0.5 || g > s.g + 4));
    s.g = g;
    if (fresh) { Object.assign(s, { gone: false, cls, fem, pend: T, tries: 0, conf: 0, next: 0 }); continue; }
    if (s.pend && T - s.pend >= 7000 && T >= (s.next || 0)) await gskAutoApply(env, db, sid, gid, s, cls, fem, false);
    else if (!s.pend && s.conf && T >= s.conf) await gskAutoApply(env, db, sid, gid, s, cls, fem, true);
  }
}
async function gskAutoApply(env, db, sid, gid, s, cls, fem, conf) {
  if (!conf && s.okAt && s.okAt >= s.pend) { s.pend = 0; return; } // app / người chơi vừa áp cho con này rồi
  const key = sid + ':skin', last = IPSVC_CD.get(key) || 0; if (Date.now() - last < 10e3) { s.next = last + 10e3; return; }
  const row = await db.prepare('SELECT sk, until FROM gd_skin WHERE gid = ?').bind(gid).first();
  let d = null; try { d = row && row.until > gdNow() ? gskNormAll(JSON.parse(row.sk)) : null; } catch (e) {}
  if (!d) { s.pend = 0; s.conf = 0; return; }
  // 17/12 (chủ server): tự áp chỉ đổi MÀU, giữ giới tính của con đang chơi (trước đây áp cả giới tính bang → con cái lấy ra thành con đực)
  const r = await daAp(env, sid, gskPayload(Object.assign({}, gskPick(d, cls), { female: undefined }), cls, fem)); // 15/12: loài có màu riêng → màu riêng
  IPSVC_CD.set(key, Date.now()); GSKW.n++;
  if (gskOk(r)) {
    Object.assign(s, { pend: 0, tries: 0, okAt: Date.now(), conf: conf ? 0 : Date.now() + 30e3 });
    GSKW.last = new Date(Date.now() + 7 * 3600e3).toISOString().slice(11, 19) + ' …' + sid.slice(-4) + ' ' + kfClean(cls) + (conf ? ' (lần 2)' : '') + ' ✓';
    try { await db.prepare('INSERT INTO gd_skinx (sid, gid, cls, fem, at, pend) VALUES (?, ?, ?, ?, ?, 0) ON CONFLICT(sid) DO UPDATE SET gid = excluded.gid, cls = excluded.cls, fem = excluded.fem, at = excluded.at, pend = 0').bind(sid, gid, cls, fem ? 1 : 0, gdNow()).run(); } catch (e) {}
  } else {
    if (gskScopeErr(r)) GSK_SCOPE_AT = Date.now();
    GSKW.last = new Date(Date.now() + 7 * 3600e3).toISOString().slice(11, 19) + ' …' + sid.slice(-4) + ' ' + kfClean(cls) + ' ✗ ' + String(ipErr(r)).slice(0, 80);
    if (conf) { s.conf = 0; return; }
    s.tries = (s.tries || 0) + 1; s.next = Date.now() + 15e3; if (s.tries >= 4) s.pend = 0;
  }
}

// ---- 5) LỆNH CỦA NGƯỜI CHƠI: /v1/guild {op, ...} ----
async function gdApi(env, pl, b, ctx) {
  const db = await gdDb(env).catch(() => null);
  if (!db) return [{ ok: false, message: 'Bang hội đang bảo trì — thử lại sau.' }, 503];
  gdBg(env, ctx);
  const C = gdCfg(env), sid = String(pl.s), op = String((b && b.op) || 'state'), now = gdNow();
  const S = await getSec(env), owner = (S.owners || []).includes(sid) || sid === OWNER_SID_PROBE;
  const RD = { state: 1200, list: 1500, rank: 1500, wars: 1500, view: 1200, bal: 3000, skin: 1500 };
  const tw = throttle('gd:' + (RD[op] ? op : 'w') + ':' + sid, RD[op] || 1000); if (tw) return [{ ok: false, code: 'too_soon', retry_in: tw, message: 'Chậm lại chút — thử lại sau ' + tw + ' giây.' }, 429];
  const myName = gdPname(b && b.name) || gdTxt(pl.n, 32) || ('Người chơi ' + sid.slice(-4));
  const fail = (m, code) => [{ ok: false, code: code || 'bad', message: m }, 200];
  const done = async (msg) => { gdDrop(); return [await gdState(env, db, C, sid, owner, { message: msg }), 200]; };
  if (op === 'state') return [await gdState(env, db, C, sid, owner), 200];
  if (op === 'list') return [{ ok: true, rows: await gdList(db, C) }, 200];
  if (op === 'rank') return [Object.assign({ ok: true, prize: C.prize, prizeMin: C.prizeMin, prizeDays: C.prizeDays }, await gdRank(db, C)), 200];
  if (op === 'wars') return [{ ok: true, rows: await gdWarsAll(db) }, 200];
  if (op === 'bal') return [{ ok: true, bal: await ipBal(env, sid, 15e3) }, 200];
  if (op === 'skin') { // 13/12: mục SKIN BANG
    const me0 = await db.prepare('SELECT * FROM gd_m WHERE sid = ?').bind(sid).first();
    const g0 = me0 ? await db.prepare('SELECT * FROM gd_g WHERE id = ? AND dead = 0').bind(me0.gid).first() : null;
    try { const p = gskRetry(env, db, sid); if (ctx && ctx.waitUntil) ctx.waitUntil(p); } catch (e) {}
    return [await gskState(env, db, sid, me0, g0), 200];
  }
  if (op === 'view') {
    const gid = Math.floor(Number(b.gid)), g = gid > 0 ? await db.prepare('SELECT * FROM gd_g WHERE id = ? AND dead = 0').bind(gid).first() : null;
    if (!g) return fail('Bang này không còn.');
    const wk = gWeek(0), [mem, wm, wr, wars] = await db.batch([db.prepare('SELECT sid, rk, name FROM gd_m WHERE gid = ?').bind(gid), db.prepare('SELECT sid, pts FROM gd_wm WHERE wk = ? AND gid = ?').bind(wk, gid),
      db.prepare('SELECT pts, k FROM gd_w WHERE wk = ? AND gid = ?').bind(wk, gid), db.prepare('SELECT * FROM gd_war WHERE (a = ? OR b = ?) AND st IN (0, 1) ORDER BY id DESC LIMIT 2').bind(gid, gid)]);
    const on = await gdOnline(env), P = new Map((wm.results || []).map((x) => [String(x.sid), x.pts])), w = (wr.results && wr.results[0]) || { pts: 0, k: 0 };
    const wl = wars.results || [], G = await gdGuilds(db, [].concat(...wl.map((x) => [x.a, x.b])));
    return [{ ok: true, g: Object.assign(gdBase(C, g, now), { w: { pts: w.pts, k: w.k }, wars: wl.map((x) => gdWarOut(x, G, gid)),
      mem: (mem.results || []).map((m) => ({ name: m.name, rk: m.rk, wp: P.get(String(m.sid)) || 0, on: on.has(String(m.sid)) })).sort((x, y) => y.rk - x.rk || y.wp - x.wp) }) }, 200];
  }
  if (!/^(create|apply|cancel|accept|reject|leave|kick|promote|demote|transfer|disband|set|give|buy|war|waryes|warno|warcancel|del|skpay|sksave|skdel|skuse|skapply|skautobuy)$/.test(op)) return fail('Lệnh không hợp lệ.');
  const me = await db.prepare('SELECT * FROM gd_m WHERE sid = ?').bind(sid).first();
  const g = me ? await db.prepare('SELECT * FROM gd_g WHERE id = ? AND dead = 0').bind(me.gid).first() : null;
  const cdOf = async (s) => { if (!(C.cd > 0)) return 0; const r = await db.prepare('SELECT until FROM gd_cd WHERE sid = ?').bind(s).first(); return r && r.until > now ? r.until : 0; };
  const cdTxt = (u) => { const tm = Math.max(1, Math.ceil((u - now) / 60)), h = Math.floor(tm / 60), m = tm % 60; return ((h ? h + ' giờ ' : '') + (m ? m + ' phút' : '')).trim(); };
  const rmRole = (m) => (g && g.role && m && m.rs === 1 && /^\d{15,21}$/.test(String(m.uid || '')) ? [db.prepare("INSERT INTO gd_rq (op, uid, role, at) VALUES ('rm', ?, ?, ?)").bind(String(m.uid), g.role, now)] : []);
  if (op === 'create') {
    if (me) return fail('Bạn đang ở trong một bang — rời bang trước khi lập bang mới.');
    const cu = await cdOf(sid); if (cu) return fail('Vừa rời bang · lập hoặc vào bang khác được sau ' + cdTxt(cu) + '.');
    const name = gdNameIn(b.gname), tag = gdTagIn(b.tag), emb = Math.floor(Number(b.emb)), col = Math.floor(Number(b.col));
    const e = gdNameErr(name) || gdTagErr(tag) || (!(emb >= 0 && emb < GD_EMB) ? 'Chọn huy hiệu.' : '') || (!(col >= 0 && col < GD_COL.length) ? 'Chọn màu bang.' : ''); if (e) return fail(e);
    const dup = await db.prepare('SELECT nkey, tkey FROM gd_g WHERE nkey = ? OR tkey = ?').bind(gdKey(name), tag).first();
    if (dup) return fail(dup.tkey === tag ? 'Tag [' + tag + '] đã có bang dùng.' : 'Tên bang này đã có bang dùng.');
    const ins = await db.prepare('INSERT INTO gd_g (name, nkey, tag, tkey, emb, col, lead, at, n, open) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1, 1) ON CONFLICT DO NOTHING RETURNING id').bind(name, gdKey(name), tag, tag, emb, col, sid, now).first();
    if (!ins) return fail('Tên hoặc tag vừa có bang khác dùng.');
    const mm = await db.prepare('INSERT INTO gd_m (sid, gid, rk, name, at) VALUES (?, ?, 2, ?, ?) ON CONFLICT(sid) DO NOTHING RETURNING sid').bind(sid, ins.id, myName, now).first();
    const kill = () => db.batch([db.prepare('DELETE FROM gd_m WHERE gid = ?').bind(ins.id), db.prepare("UPDATE gd_g SET dead = 1, n = 0, nkey = '#' || id, tkey = '#' || id WHERE id = ?").bind(ins.id)]);
    if (!mm) { await kill(); return fail('Bạn vừa vào một bang khác.'); }
    const bad = await gdTake(env, sid, C.fee, 'bang hội · lập bang [' + tag + '] ' + name, 'vngd-new-' + ins.id);
    if (bad) { await kill(); gdDrop(); return fail(bad, 'pay'); }
    await db.batch([db.prepare('DELETE FROM gd_r WHERE sid = ?').bind(sid), gdLogQ(db, ins.id, '🏳 ' + myName + ' lập bang [' + tag + '] ' + name, 'new')]);
    return done('Đã lập bang [' + tag + '] ' + name + (C.fee > 0 ? ' · trừ ' + C.fee + ' ULTRA' : '') + '.');
  }
  if (op === 'apply' || op === 'cancel') {
    const gid = Math.floor(Number(b.gid));
    if (op === 'cancel') { await db.prepare('DELETE FROM gd_r WHERE sid = ? AND gid = ?').bind(sid, gid).run(); return done('Đã huỷ đơn xin vào bang.'); }
    if (me) return fail('Bạn đang ở trong một bang rồi.');
    const cu = await cdOf(sid); if (cu) return fail('Vừa rời bang · vào bang khác được sau ' + cdTxt(cu) + '.');
    const t = gid > 0 ? await db.prepare('SELECT * FROM gd_g WHERE id = ? AND dead = 0').bind(gid).first() : null;
    if (!t) return fail('Bang này không còn.');
    if (!(t.open > 0)) return fail('Bang [' + t.tag + '] đang đóng tuyển người.');
    if (t.n >= gdCap(C, t)) return fail('Bang [' + t.tag + '] đã đủ ' + gdCap(C, t) + ' người.');
    if (t.open === 2) { // vào tự do
      const mm = await db.prepare('INSERT INTO gd_m (sid, gid, rk, name, at) VALUES (?, ?, 0, ?, ?) ON CONFLICT(sid) DO NOTHING RETURNING sid').bind(sid, gid, myName, now).first();
      if (!mm) return fail('Bạn vừa vào một bang khác.');
      const up = await db.prepare('UPDATE gd_g SET n = n + 1 WHERE id = ? AND dead = 0 AND n < ?').bind(gid, gdCap(C, t)).run();
      if (!(up.meta && up.meta.changes === 1)) { await db.prepare('DELETE FROM gd_m WHERE sid = ? AND gid = ?').bind(sid, gid).run(); return fail('Bang vừa đủ người.'); }
      await db.batch([db.prepare('DELETE FROM gd_r WHERE sid = ?').bind(sid), gdLogQ(db, gid, '➕ ' + myName + ' gia nhập bang', 'join')]);
      return done('Đã vào bang [' + t.tag + '] ' + t.name + '.');
    }
    const nr = await db.prepare('SELECT COUNT(*) AS c FROM gd_r WHERE sid = ? AND gid <> ? AND at > ?').bind(sid, gid, now - C.reqTtl).first();
    if (nr && nr.c >= C.reqMax) return fail('Bạn đang chờ trả lời ở ' + C.reqMax + ' bang — huỷ bớt đơn hoặc chờ thêm.');
    const msg = gdTxt(b.msg, 100);
    await db.batch([db.prepare('INSERT INTO gd_r (sid, gid, at, name, msg) VALUES (?, ?, ?, ?, ?) ON CONFLICT(sid, gid) DO UPDATE SET at = excluded.at, name = excluded.name, msg = excluded.msg').bind(sid, gid, now, myName, msg),
      gdLogQ(db, gid, '📩 ' + myName + ' xin vào bang' + (msg ? ': "' + msg + '"' : ''), 'req')]);
    return done('Đã gửi đơn xin vào [' + t.tag + '] — chờ trưởng / phó bang duyệt.');
  }
  if (op === 'del') { // chủ server xoá bang (tên / tag không phù hợp...)
    if (!owner) return fail('Chỉ chủ server được xoá bang.');
    const t = await db.prepare('SELECT * FROM gd_g WHERE id = ? AND dead = 0').bind(Math.floor(Number(b.gid))).first(); if (!t) return fail('Bang này không còn.');
    const L = (await db.prepare('SELECT sid, gid FROM gd_m WHERE gid = ?').bind(t.id).all()).results || [];
    await db.batch([db.prepare('DELETE FROM gd_m WHERE gid = ?').bind(t.id), db.prepare('DELETE FROM gd_r WHERE gid = ?').bind(t.id), db.prepare("UPDATE gd_g SET dead = 1, n = 0, nkey = '#' || id, tkey = '#' || id WHERE id = ?").bind(t.id),
      db.prepare('UPDATE gd_war SET st = 3 WHERE (a = ? OR b = ?) AND st IN (0, 1)').bind(t.id, t.id)].concat(t.role ? [db.prepare("INSERT INTO gd_rq (op, role, at) VALUES ('del', ?, ?)").bind(t.role, now)] : []));
    gskMem.at = 0; for (const m of L.slice(0, 80)) await gskOut(env, db, String(m.sid), t.id); // 13/12: skin bang
    return done('Đã xoá bang [' + t.tag + '] ' + t.name + ' (' + L.length + ' thành viên).');
  }
  if (!me || !g) return fail('Bạn chưa ở trong bang nào.');
  const lead = me.rk === 2, off = me.rk >= 1, cap = gdCap(C, g);
  if (op === 'skpay' || op === 'sksave') { // 13/12: trưởng / phó bang mở · gia hạn · đổi màu skin bang
    if (!off) return fail('Chỉ trưởng / phó bang được tạo hoặc sửa skin bang.');
    const row = await db.prepare('SELECT * FROM gd_skin WHERE gid = ?').bind(g.id).first(), on = !!(row && row.until > now);
    const d = b.d != null ? gskNorm(b.d) : null;
    if (b.d != null && !d) return fail('Bộ màu skin chưa hợp lệ — chọn lại màu.');
    if (d) { const t = await gskTaken(env, db, g.id, d); if (t) return fail('Bộ màu này trùng skin độc quyền của bang [' + t.tag + '] — đổi màu khác.'); }
    if (op === 'sksave') {
      if (!on) return fail('Skin bang chưa mở hoặc đã hết hạn — thanh toán ' + GSK.fee.toLocaleString('vi-VN') + 'đ trước.');
      if (!d) return fail('Chưa có bộ màu.');
      // 15/12: b.sp = tên loài → lưu màu RIÊNG cho loài đó (tên = tên loài) · không có → lưu màu CHUNG, giữ nguyên các màu riêng đã lưu
      let cur = null; try { cur = gskNormAll(JSON.parse(row.sk)); } catch (e) {}
      const spName = gskSpName(b.sp), spKey = gskSp(spName);
      let next, msg, log;
      if (b.sp != null && b.sp !== '') {
        if (!spKey) return fail('Tên loài chưa hợp lệ.');
        if (!cur) return fail('Skin bang bị lỗi dữ liệu — lưu lại màu chung trước.');
        const sp = Object.assign({}, cur.sp || {});
        if (!sp[spKey] && Object.keys(sp).length >= GSK_SPMAX) return fail('Bang đã lưu màu riêng cho ' + GSK_SPMAX + ' loài — xoá bớt một loài rồi lưu lại.');
        sp[spKey] = Object.assign({ n: spName }, d);
        next = Object.assign({}, cur, { sp });
        msg = 'Đã lưu màu riêng cho ' + spName + ' — thành viên chơi ' + spName + ' bấm ÁP là lên màu này.'; log = '🎨 ' + myName + ' lưu màu skin bang riêng cho ' + spName;
      } else {
        next = Object.assign({}, d); if (cur && cur.sp) next.sp = cur.sp;
        msg = 'Đã lưu màu skin bang — thành viên bấm ÁP SKIN BANG để lên màu mới.'; log = '🎨 ' + myName + ' đổi màu skin bang';
      }
      await db.batch([db.prepare('UPDATE gd_skin SET sk = ?, upd = ? WHERE gid = ?').bind(JSON.stringify(next), now, g.id), gdLogQ(db, g.id, log, 'skin')]);
      gskMem.at = 0;
      return [Object.assign(await gskState(env, db, sid, me, g), { message: msg }), 200];
    }
    if (!on && !d) return fail('Chọn bộ màu cho skin bang trước.');
    if (on && row.until >= GSK_FOREVER) return fail('Skin bang của bang đã là vĩnh viễn — không cần gia hạn.'); // 14/12
    return gskOrder(env, 'gskin', sid, myName, g, GSK.fee, { sk: !on && d ? JSON.stringify(d) : null, renew: on ? 1 : 0 });
  }
  if (op === 'skdel') { // 15/12: trưởng / phó bang xoá màu riêng của 1 loài (loài đó dùng lại màu chung)
    if (!off) return fail('Chỉ trưởng / phó bang được tạo hoặc sửa skin bang.');
    const row = await db.prepare('SELECT * FROM gd_skin WHERE gid = ?').bind(g.id).first();
    let cur = null; try { cur = row ? gskNormAll(JSON.parse(row.sk)) : null; } catch (e) {}
    const k = gskSp(b.sp), e = cur && cur.sp && k ? cur.sp[k] : null;
    if (!e) return fail('Loài này chưa có màu riêng.');
    const sp = Object.assign({}, cur.sp); delete sp[k];
    const next = Object.assign({}, cur); if (Object.keys(sp).length) next.sp = sp; else delete next.sp;
    await db.batch([db.prepare('UPDATE gd_skin SET sk = ?, upd = ? WHERE gid = ?').bind(JSON.stringify(next), now, g.id), gdLogQ(db, g.id, '🎨 ' + myName + ' xoá màu skin bang riêng của ' + e.n, 'skin')]);
    gskMem.at = 0;
    return [Object.assign(await gskState(env, db, sid, me, g), { message: 'Đã xoá màu riêng của ' + e.n + ' — loài này dùng lại màu chung.' }), 200];
  }
  if (op === 'skuse') { // 13/12: thành viên mua vé dùng skin bang
    const row = await db.prepare('SELECT until FROM gd_skin WHERE gid = ?').bind(g.id).first();
    if (!row || row.until <= now) return fail('Bang chưa có skin bang (hoặc đã hết hạn) — nhờ trưởng / phó bang mở trước.');
    { const u = await db.prepare('SELECT gid, until FROM gd_skinu WHERE sid = ?').bind(sid).first(); if (u && u.gid === g.id && u.until >= GSK_FOREVER) return fail('Bạn đã có vé dùng skin bang vĩnh viễn.'); } // 14/12
    return gskOrder(env, 'gskinu', sid, myName, g, GSK.use);
  }
  if (op === 'skautobuy') { // z176: mua gói TỰ ĐỘNG áp skin (10k/30 ngày, riêng với vé skin bang)
    const row = await db.prepare('SELECT until FROM gd_skin WHERE gid = ?').bind(g.id).first();
    if (!row || row.until <= now) return fail('Bang chưa có skin bang (hoặc đã hết hạn) — nhờ trưởng / phó bang mở trước.');
    { const u = await db.prepare('SELECT gid, until FROM gd_skinu WHERE sid = ?').bind(sid).first(); if (!u || u.gid !== g.id || u.until <= now) return fail('Mua vé dùng skin bang (' + GSK.use.toLocaleString('vi-VN') + 'đ · ' + gskName() + ') trước — gói Tự động chỉ áp lại skin khi còn vé dùng.', 'pass'); } // z185
    { const a = await db.prepare('SELECT gid, until FROM gd_skauto WHERE sid = ?').bind(sid).first(); if (a && a.gid === g.id && a.until >= GSK_FOREVER) return fail('Bạn đã có gói tự động áp skin vĩnh viễn.'); } // 14/12
    return gskOrder(env, 'gauto', sid, myName, g, GSK.use);
  }
  if (op === 'skapply') { // 13/12: áp skin bang lên con đang chơi
    const cls = String(b.cls || ''); if (!/^BP_[A-Za-z0-9]{2,40}_C$/.test(cls)) return fail('Chưa biết loài khủng long đang chơi — vào game rồi bấm lại.');
    const [s0, u0] = await db.batch([db.prepare('SELECT * FROM gd_skin WHERE gid = ?').bind(g.id), db.prepare('SELECT gid, until FROM gd_skinu WHERE sid = ?').bind(sid)]);
    const row = s0.results && s0.results[0], uu = u0.results && u0.results[0];
    if (!row || row.until <= now) return fail('Skin bang chưa mở hoặc đã hết hạn.');
    if (!uu || uu.gid !== g.id || uu.until <= now) return fail('Bạn chưa có vé dùng skin bang — mua vé ' + GSK.use.toLocaleString('vi-VN') + 'đ · ' + gskName() + '.', 'pass');
    let d = null; try { d = gskNormAll(JSON.parse(row.sk)); } catch (e) {} if (!d) return fail('Skin bang bị lỗi dữ liệu — nhờ trưởng bang lưu lại màu.');
    // 15/12: b.sp = '*' → màu chung · khoá loài → đúng màu riêng của dòng người chơi bấm · không gửi → tự lấy màu riêng của loài đang chơi (chưa có thì màu chung)
    let use = d, nm = '';
    if (b.sp != null && b.sp !== '' && b.sp !== '*') { const e = d.sp && d.sp[gskSp(b.sp)]; if (!e) return fail('Loài này chưa có màu riêng — mở lại mục Skin bang rồi chọn lại.'); use = e; nm = e.n; }
    else if (b.sp !== '*') { const e = gskPick(d, cls); if (e !== d) { use = e; nm = e.n; } }
    { const w = GSKW.st.get(sid); if (b.auto && w && w.cls === cls && w.okAt && Date.now() - w.okAt < 120e3) return [Object.assign(await gskState(env, db, sid, me, g), { message: 'Máy chủ đã tự áp skin bang [' + g.tag + '] cho khủng long này.' }), 200]; } // z185: Trạm đã tự áp → app khỏi áp trùng
    const key = sid + ':skin', last = IPSVC_CD.get(key) || 0; if (Date.now() - last < 10e3) return fail('Đợi vài giây rồi áp lại.');
    const fem = b.fem === true || b.fem === 1, r = await daAp(env, sid, gskPayload(use, cls, fem));
    if (!gskOk(r) && gskScopeErr(r)) { GSK_SCOPE_AT = Date.now(); return fail(GSK_SCOPE_MSG); }
    if (!gskOk(r)) return fail(/offline|not online|no dino|PLAYER_OFFLINE/i.test(JSON.stringify(r.data || '')) ? 'Vào game với khủng long đang sống rồi bấm lại.' : 'Máy chủ chưa áp được skin — ' + ipErr(r));
    IPSVC_CD.set(key, Date.now()); gskMark(sid, cls, fem, !!b.auto); // z185
    await db.prepare('INSERT INTO gd_skinx (sid, gid, cls, fem, at, pend) VALUES (?, ?, ?, ?, ?, 0) ON CONFLICT(sid) DO UPDATE SET gid = excluded.gid, cls = excluded.cls, fem = excluded.fem, at = excluded.at, pend = 0').bind(sid, g.id, cls, fem ? 1 : 0, now).run();
    return [Object.assign(await gskState(env, db, sid, me, g), { message: 'Đã áp skin bang [' + g.tag + ']' + (nm ? ' · màu riêng ' + nm : d.sp ? ' · màu chung' : '') + ' lên khủng long của bạn.' }), 200];
  }
  const tgt = async () => { const s = String(b.sid || ''); return /^7656119\d{10}$/.test(s) ? db.prepare('SELECT * FROM gd_m WHERE sid = ? AND gid = ?').bind(s, g.id).first() : null; };
  if (op === 'accept' || op === 'reject') {
    if (!off) return fail('Chỉ trưởng / phó bang được duyệt đơn.');
    const ts = String(b.sid || ''), rq = await db.prepare('SELECT * FROM gd_r WHERE sid = ? AND gid = ?').bind(ts, g.id).first();
    if (!rq) return fail('Đơn này không còn.');
    if (op === 'reject') { await db.prepare('DELETE FROM gd_r WHERE sid = ? AND gid = ?').bind(ts, g.id).run(); return done('Đã từ chối đơn của ' + rq.name + '.'); }
    if (g.n >= cap) return fail('Bang đã đủ ' + cap + ' người — lên cấp hoặc mua thêm chỗ bằng quỹ.');
    const mm = await db.prepare('INSERT INTO gd_m (sid, gid, rk, name, at) VALUES (?, ?, 0, ?, ?) ON CONFLICT(sid) DO NOTHING RETURNING sid').bind(ts, g.id, rq.name || ('Người chơi ' + ts.slice(-4)), now).first();
    if (!mm) { await db.prepare('DELETE FROM gd_r WHERE sid = ?').bind(ts).run(); return done(rq.name + ' đã vào bang khác.'); }
    const up = await db.prepare('UPDATE gd_g SET n = n + 1 WHERE id = ? AND n < ?').bind(g.id, cap).run();
    if (!(up.meta && up.meta.changes === 1)) { await db.prepare('DELETE FROM gd_m WHERE sid = ? AND gid = ?').bind(ts, g.id).run(); return fail('Bang vừa đủ người.'); }
    await db.batch([db.prepare('DELETE FROM gd_r WHERE sid = ?').bind(ts), gdLogQ(db, g.id, '➕ ' + rq.name + ' gia nhập bang (duyệt bởi ' + myName + ')', 'join')]);
    return done('Đã nhận ' + rq.name + ' vào bang.');
  }
  if (op === 'leave') {
    if (lead && g.n > 1) return fail('Bạn là trưởng bang — chuyển chức trưởng bang cho người khác trước khi rời, hoặc giải tán bang.');
    if (lead) return gdDisband(env, db, C, g, me, myName, now, done);
    await db.batch([db.prepare('DELETE FROM gd_m WHERE sid = ? AND gid = ?').bind(sid, g.id), db.prepare('UPDATE gd_g SET n = MAX(0, n - 1) WHERE id = ?').bind(g.id),
      db.prepare('INSERT INTO gd_cd (sid, until) VALUES (?, ?) ON CONFLICT(sid) DO UPDATE SET until = excluded.until').bind(sid, now + C.cd), gdLogQ(db, g.id, '➖ ' + myName + ' rời bang', 'leave')].concat(rmRole(me)));
    await gskOut(env, db, sid, g.id); // 13/12: mất vé skin bang + về skin mặc định
    return done('Đã rời bang [' + g.tag + '].' + (C.cd > 0 ? ' Vào hoặc lập bang khác được sau ' + Math.round(C.cd / 3600) + ' giờ.' : ''));
  }
  if (op === 'disband') { if (!lead) return fail('Chỉ trưởng bang được giải tán bang.'); if (b.sure !== true) return fail('Cần xác nhận giải tán.'); return gdDisband(env, db, C, g, me, myName, now, done); }
  if (op === 'kick' || op === 'promote' || op === 'demote' || op === 'transfer') {
    const t = await tgt(); if (!t) return fail('Người này không còn trong bang.');
    if (t.sid === sid) return fail('Không làm được với chính bạn.');
    if (op === 'kick') {
      if (!off) return fail('Chỉ trưởng / phó bang được mời người ra.');
      if (t.rk >= me.rk) return fail('Không mời được người cùng chức hoặc cao hơn.');
      await db.batch([db.prepare('DELETE FROM gd_m WHERE sid = ? AND gid = ?').bind(t.sid, g.id), db.prepare('UPDATE gd_g SET n = MAX(0, n - 1) WHERE id = ?').bind(g.id), gdLogQ(db, g.id, '🚪 ' + t.name + ' bị mời ra khỏi bang (bởi ' + myName + ')', 'kick')].concat(rmRole(t)));
      await gskOut(env, db, String(t.sid), g.id); // 13/12: mất vé skin bang + về skin mặc định
      return done('Đã mời ' + t.name + ' ra khỏi bang.');
    }
    if (!lead) return fail('Chỉ trưởng bang làm được việc này.');
    if (op === 'promote') {
      if (t.rk !== 0) return fail(t.name + ' đã là phó bang.');
      const nv = await db.prepare('SELECT COUNT(*) AS c FROM gd_m WHERE gid = ? AND rk = 1').bind(g.id).first(); if (nv && nv.c >= C.vices) return fail('Bang đã có đủ ' + C.vices + ' phó bang.');
      await db.batch([db.prepare('UPDATE gd_m SET rk = 1 WHERE sid = ? AND gid = ? AND rk = 0').bind(t.sid, g.id), gdLogQ(db, g.id, '◆ ' + t.name + ' được phong phó bang', 'rank')]);
      return done('Đã phong ' + t.name + ' làm phó bang.');
    }
    if (op === 'demote') {
      if (t.rk !== 1) return fail(t.name + ' không phải phó bang.');
      await db.batch([db.prepare('UPDATE gd_m SET rk = 0 WHERE sid = ? AND gid = ? AND rk = 1').bind(t.sid, g.id), gdLogQ(db, g.id, '◇ ' + t.name + ' thôi làm phó bang', 'rank')]);
      return done(t.name + ' thôi làm phó bang.');
    }
    await db.batch([db.prepare('UPDATE gd_m SET rk = 2 WHERE sid = ? AND gid = ?').bind(t.sid, g.id), db.prepare('UPDATE gd_m SET rk = 1 WHERE sid = ? AND gid = ?').bind(sid, g.id),
      db.prepare('UPDATE gd_g SET lead = ? WHERE id = ?').bind(t.sid, g.id), gdLogQ(db, g.id, '👑 ' + myName + ' chuyển chức trưởng bang cho ' + t.name, 'rank')]);
    return done('Đã chuyển chức trưởng bang cho ' + t.name + '. Bạn giờ là phó bang.');
  }
  if (op === 'set') {
    if (!lead) return fail('Chỉ trưởng bang được đổi cài đặt bang.');
    const name = b.gname != null ? gdNameIn(b.gname) : g.name, tag = b.tag != null ? gdTagIn(b.tag) : g.tag;
    const emb = b.emb != null ? Math.floor(Number(b.emb)) : g.emb, col = b.col != null ? Math.floor(Number(b.col)) : g.col;
    const rmsg = b.rmsg != null ? gdTxt(b.rmsg, 140) : g.rmsg, open = b.open != null ? Math.max(0, Math.min(2, Math.floor(Number(b.open)) || 0)) : g.open;
    const e = (name !== g.name ? gdNameErr(name) : '') || (tag !== g.tag ? gdTagErr(tag) : '') || (!(emb >= 0 && emb < GD_EMB) ? 'Huy hiệu không hợp lệ.' : '') || (!(col >= 0 && col < GD_COL.length) ? 'Màu không hợp lệ.' : '') || (rmsg && gdBad(rmsg) ? 'Lời tuyển quân có từ không phù hợp.' : '');
    if (e) return fail(e);
    const cost = (name !== g.name || tag !== g.tag ? C.rename : 0) + (emb !== g.emb || col !== g.col ? C.restyle : 0);
    if (name !== g.name || tag !== g.tag) { const dup = await db.prepare('SELECT id, tkey FROM gd_g WHERE (nkey = ? OR tkey = ?) AND id <> ?').bind(gdKey(name), tag, g.id).first(); if (dup) return fail(dup.tkey === tag ? 'Tag [' + tag + '] đã có bang dùng.' : 'Tên bang này đã có bang dùng.'); }
    let r; try { r = await db.prepare('UPDATE gd_g SET name = ?, nkey = ?, tag = ?, tkey = ?, emb = ?, col = ?, rmsg = ?, open = ?, fund = fund - ? WHERE id = ? AND fund >= ?').bind(name, gdKey(name), tag, tag, emb, col, rmsg, open, cost, g.id, cost).run(); } catch (x) { return fail('Tên hoặc tag vừa có bang khác dùng.'); }
    if (!(r.meta && r.meta.changes === 1)) return fail('Quỹ bang không đủ: cần ' + cost + ' ULTRA (quỹ còn ' + g.fund + ').');
    const ch = []; if (name !== g.name || tag !== g.tag) ch.push('đổi tên thành [' + tag + '] ' + name); if (emb !== g.emb || col !== g.col) ch.push('đổi huy hiệu / màu'); if (rmsg !== g.rmsg) ch.push('sửa lời tuyển quân'); if (open !== g.open) ch.push(open === 0 ? 'đóng tuyển người' : open === 1 ? 'mở tuyển (phải duyệt)' : 'cho vào tự do');
    if (ch.length) await gdLogQ(db, g.id, '✎ ' + myName + ' ' + ch.join(', ') + (cost ? ' · quỹ trả ' + cost + ' ULTRA' : ''), 'set').run();
    return done(ch.length ? 'Đã lưu cài đặt bang' + (cost ? ' · quỹ trả ' + cost + ' ULTRA' : '') + '.' : 'Không có gì thay đổi.');
  }
  if (op === 'give') {
    const amt = Math.floor(Number(b.amt));
    if (!(amt >= C.giveMin && amt <= C.giveMax)) return fail('Mỗi lần góp từ ' + C.giveMin + ' đến ' + C.giveMax.toLocaleString('vi-VN') + ' ULTRA.');
    const rid = now.toString(36) + Math.random().toString(36).slice(2, 8);
    const bad = await gdTake(env, sid, amt, 'bang hội · góp quỹ [' + g.tag + ']', 'vngd-give-' + sid + '-' + rid); if (bad) return fail(bad, 'pay');
    const r = await db.batch([db.prepare('UPDATE gd_g SET fund = fund + ? WHERE id = ? AND dead = 0').bind(amt, g.id), db.prepare('UPDATE gd_m SET give = give + ? WHERE sid = ?').bind(amt, sid), gdLogQ(db, g.id, '💰 ' + myName + ' góp ' + amt.toLocaleString('vi-VN') + ' ULTRA vào quỹ bang', 'give')]).catch(() => null);
    if (!r || !(r[0].meta && r[0].meta.changes === 1)) { await gdGive(env, sid, amt, 'bang hội · hoàn tiền góp quỹ', 'vngd-giveback-' + sid + '-' + rid); return fail('Chưa góp được — đã hoàn lại ' + amt + ' ULTRA.'); }
    return done('Đã góp ' + amt.toLocaleString('vi-VN') + ' ULTRA vào quỹ bang [' + g.tag + '].');
  }
  if (op === 'buy') {
    if (!lead) return fail('Chỉ trưởng bang được dùng quỹ.');
    if (String(b.item) !== 'slot') return fail('Không có món này.');
    if (g.slots >= C.slotMax) return fail('Đã mua tối đa ' + C.slotMax + ' lần thêm chỗ.');
    const r = await db.prepare('UPDATE gd_g SET slots = slots + 1, fund = fund - ? WHERE id = ? AND slots < ? AND fund >= ?').bind(C.slotCost, g.id, C.slotMax, C.slotCost).run();
    if (!(r.meta && r.meta.changes === 1)) return fail('Quỹ bang cần ' + C.slotCost + ' ULTRA (quỹ còn ' + g.fund + ').');
    await gdLogQ(db, g.id, '🏠 ' + myName + ' dùng ' + C.slotCost + ' ULTRA quỹ mở thêm ' + C.slotAdd + ' chỗ thành viên', 'buy').run();
    return done('Đã mở thêm ' + C.slotAdd + ' chỗ thành viên.');
  }
  if (op === 'war') {
    if (!off) return fail('Chỉ trưởng / phó bang được tuyên chiến.');
    const t = await db.prepare('SELECT * FROM gd_g WHERE id = ? AND dead = 0').bind(Math.floor(Number(b.gid))).first();
    if (!t || t.id === g.id) return fail('Chọn một bang khác để tuyên chiến.');
    if (g.n < C.warMinN || t.n < C.warMinN) return fail('Cả hai bang cần ít nhất ' + C.warMinN + ' thành viên.');
    const busy = await db.prepare('SELECT a, b FROM gd_war WHERE st IN (0, 1) AND (a IN (?, ?) OR b IN (?, ?)) LIMIT 1').bind(g.id, t.id, g.id, t.id).first();
    if (busy) return fail(busy.a === g.id || busy.b === g.id ? 'Bang đang có chiến tranh hoặc lời tuyên chiến chờ trả lời.' : '[' + t.tag + '] đang có chiến tranh khác.');
    const last = await db.prepare("SELECT MAX(CASE WHEN st = 2 THEN t1 ELSE at END) AS t FROM gd_war WHERE (st = 2 AND (a = ? OR b = ?)) OR (st = 3 AND a = ?)").bind(g.id, g.id, g.id).first();
    if (last && last.t && last.t + C.warCd > now) return fail('Bang vừa xong một trận · tuyên chiến lại được sau ' + cdTxt(last.t + C.warCd) + '.');
    const pay = await db.prepare('UPDATE gd_g SET fund = fund - ? WHERE id = ? AND fund >= ?').bind(C.warFee, g.id, C.warFee).run();
    if (!(pay.meta && pay.meta.changes === 1)) return fail('Quỹ bang cần ' + C.warFee + ' ULTRA để tuyên chiến (quỹ còn ' + g.fund + ').');
    const w = await db.prepare('INSERT INTO gd_war (a, b, st, at, fee) VALUES (?, ?, 0, ?, ?) RETURNING id').bind(g.id, t.id, now, C.warFee).first();
    const dup = await db.prepare('SELECT COUNT(*) AS c FROM gd_war WHERE st IN (0, 1) AND (a IN (?, ?) OR b IN (?, ?))').bind(g.id, t.id, g.id, t.id).first();
    if (dup && dup.c > 1) { await db.batch([db.prepare('DELETE FROM gd_war WHERE id = ?').bind(w.id), db.prepare('UPDATE gd_g SET fund = fund + ? WHERE id = ?').bind(C.warFee, g.id)]); return fail('Vừa có lời tuyên chiến khác — thử lại sau.'); }
    await db.batch([gdLogQ(db, g.id, '📜 ' + myName + ' tuyên chiến với [' + t.tag + '] ' + t.name + ' · quỹ trả ' + C.warFee + ' ULTRA · chờ họ trả lời trong 24 giờ', 'war'), gdLogQ(db, t.id, '📜 [' + g.tag + '] ' + g.name + ' tuyên chiến với bang ta · trưởng / phó bang trả lời trong 24 giờ', 'war')]);
    return done('Đã gửi lời tuyên chiến tới [' + t.tag + '].');
  }
  if (op === 'waryes' || op === 'warno' || op === 'warcancel') {
    if (!off) return fail('Chỉ trưởng / phó bang trả lời được.');
    const wid = Math.floor(Number(b.wid));
    if (op === 'warcancel') {
      const w = await db.prepare('UPDATE gd_war SET st = 3 WHERE id = ? AND a = ? AND st = 0 RETURNING b, fee').bind(wid, g.id).first(); if (!w) return fail('Lời tuyên chiến này không còn chờ.');
      await db.batch([db.prepare('UPDATE gd_g SET fund = fund + ? WHERE id = ?').bind(w.fee, g.id), gdLogQ(db, g.id, '📜 ' + myName + ' rút lời tuyên chiến · hoàn ' + w.fee + ' ULTRA vào quỹ', 'war'), gdLogQ(db, w.b, '📜 Đối phương đã rút lời tuyên chiến', 'war')]);
      return done('Đã rút lời tuyên chiến.');
    }
    if (op === 'warno') {
      const w = await db.prepare('UPDATE gd_war SET st = 3 WHERE id = ? AND b = ? AND st = 0 RETURNING a, fee').bind(wid, g.id).first(); if (!w) return fail('Lời tuyên chiến này không còn chờ.');
      await db.batch([db.prepare('UPDATE gd_g SET fund = fund + ? WHERE id = ? AND dead = 0').bind(w.fee, w.a), gdLogQ(db, w.a, '📜 [' + g.tag + '] từ chối lời tuyên chiến · hoàn ' + w.fee + ' ULTRA vào quỹ', 'war'), gdLogQ(db, g.id, '📜 ' + myName + ' từ chối lời tuyên chiến', 'war')]);
      return done('Đã từ chối lời tuyên chiến.');
    }
    const w = await db.prepare('UPDATE gd_war SET st = 1, t0 = ?, t1 = ? WHERE id = ? AND b = ? AND st = 0 AND at > ? RETURNING a').bind(now, now + C.warDur, wid, g.id, now - C.warAsk).first();
    if (!w) return fail('Lời tuyên chiến này không còn chờ.');
    const en = new Date((now + C.warDur) * 1000 + 7 * 3600e3), et = String(en.getUTCHours()).padStart(2, '0') + ':' + String(en.getUTCMinutes()).padStart(2, '0') + ' ngày ' + en.getUTCDate() + '/' + (en.getUTCMonth() + 1);
    await db.batch([gdLogQ(db, w.a, '⚔ [' + g.tag + '] chấp nhận · CHIẾN TRANH bắt đầu, kết thúc ' + et + ' · hạ người bên kia được ×' + C.war + ' điểm', 'war'), gdLogQ(db, g.id, '⚔ ' + myName + ' chấp nhận · CHIẾN TRANH bắt đầu, kết thúc ' + et + ' · hạ người bên kia được ×' + C.war + ' điểm', 'war')]);
    GDW.at = 0; GDT.at = 0;
    return done('Chiến tranh bắt đầu! Kết thúc ' + et + '.');
  }
  return fail('Lệnh không hợp lệ.');
}
async function gdDisband(env, db, C, g, me, myName, now, done) {
  const gsm = (await db.prepare('SELECT sid FROM gd_m WHERE gid = ?').bind(g.id).all()).results || []; // 13/12: skin bang của mọi thành viên
  const pend = (await db.prepare('SELECT id, a, fee FROM gd_war WHERE b = ? AND st = 0').bind(g.id).all()).results || [];
  const Q = [db.prepare('DELETE FROM gd_m WHERE gid = ?').bind(g.id), db.prepare('DELETE FROM gd_r WHERE gid = ?').bind(g.id), db.prepare("UPDATE gd_g SET dead = 1, n = 0, nkey = '#' || id, tkey = '#' || id WHERE id = ?").bind(g.id),
    db.prepare('UPDATE gd_war SET st = 3 WHERE (a = ? OR b = ?) AND st IN (0, 1)').bind(g.id, g.id), db.prepare('INSERT INTO gd_cd (sid, until) VALUES (?, ?) ON CONFLICT(sid) DO UPDATE SET until = excluded.until').bind(me.sid, now + C.cd)];
  for (const w of pend) Q.push(db.prepare('UPDATE gd_g SET fund = fund + ? WHERE id = ? AND dead = 0').bind(w.fee, w.a), gdLogQ(db, w.a, '📜 [' + g.tag + '] đã giải tán · hoàn ' + w.fee + ' ULTRA phí tuyên chiến', 'war'));
  const act = (await db.prepare('SELECT a, b FROM gd_war WHERE (a = ? OR b = ?) AND st = 1').bind(g.id, g.id).all()).results || [];
  for (const w of act) Q.push(gdLogQ(db, w.a === g.id ? w.b : w.a, '⚔ [' + g.tag + '] đã giải tán · chiến tranh kết thúc', 'war'));
  if (g.role) Q.push(db.prepare("INSERT INTO gd_rq (op, role, at) VALUES ('del', ?, ?)").bind(g.role, now));
  await db.batch(Q);
  gskMem.at = 0; for (const m of gsm.slice(0, 80)) await gskOut(env, db, String(m.sid), g.id);
  return done('Đã giải tán bang [' + g.tag + '] ' + g.name + '.');
}

// ===================== XỔ SỐ VIỆT NAM ULTRA (12/12 tối) =====================
// Vé 10 ULTRA = 1 số 000–999 (người chơi tự chọn hoặc chọn ngẫu nhiên). 20:00 giờ Việt Nam mỗi ngày quay 3 số khác nhau
// cho giải nhất / nhì / ba (1.000 / 500 / 300 ULTRA). Vé trùng số giải nào nhận đủ giải đó, tiền vào ví qua hàng đợi trả thưởng
// của bang hội (gd_pay, 6 lượt / lần). Không ai trúng thì giải bỏ trống. Khoá sổ 19:59 — vé mua từ 19:59 tính cho kỳ hôm sau.
// Mỗi người tối đa 20 vé / kỳ, không mua trùng số của chính mình. Quay số bằng crypto (không đoán trước được), mỗi kỳ chỉ quay 1 lần
// (D1 ghi có điều kiện). Việc quay chạy kèm việc nền của bang hội (gdBg: ≤ 1 lần / 20 giây / máy Cloudflare) khi app hỏi /v1/online.
// Đổi số qua biến môi trường XS_JSON, ví dụ {"price":10,"max":20,"prize":[1000,500,300],"hh":20}.
const XS_DEF = { price: 10, max: 20, prize: [1000, 500, 300], hh: 20 };
const XS_PN = ['Giải nhất', 'Giải nhì', 'Giải ba'];
function xsCfg(env) { let o = {}; try { o = env.XS_JSON ? JSON.parse(env.XS_JSON) : {}; } catch (e) {} return Object.assign({}, XS_DEF, o); }
const xsNum = (n) => String(Math.max(0, Math.floor(Number(n) || 0))).padStart(3, '0');
const xsVnDay = (t) => new Date((t + 7 * 3600) * 1000).toISOString().slice(0, 10); // ngày theo giờ Việt Nam
const xsDue = (d, C) => Date.parse(d + 'T00:00:00Z') / 1000 + (C.hh - 7) * 3600; // giờ quay của kỳ d (unix giây)
const xsDd = (d) => d.slice(8, 10) + '/' + d.slice(5, 7);
function xsOpen(now, C) { const d = xsVnDay(now); return now >= xsDue(d, C) - 60 ? xsVnDay(now + 86400) : d; } // kỳ đang bán vé
let xsReady = false;
async function xsDb(env) {
  const db = await gdDb(env);
  if (!db) return null;
  if (!xsReady) {
    await db.batch([
      "CREATE TABLE IF NOT EXISTS xs_t (d TEXT NOT NULL, sid TEXT NOT NULL, n INTEGER NOT NULL, name TEXT NOT NULL DEFAULT '', at INTEGER NOT NULL, PRIMARY KEY (d, sid, n))",
      'CREATE INDEX IF NOT EXISTS xs_t_n ON xs_t (d, n)',
      "CREATE TABLE IF NOT EXISTS xs_d (d TEXT PRIMARY KEY, due INTEGER NOT NULL, n1 INTEGER, n2 INTEGER, n3 INTEGER, at INTEGER NOT NULL DEFAULT 0, sold INTEGER NOT NULL DEFAULT 0, ppl INTEGER NOT NULL DEFAULT 0, w TEXT NOT NULL DEFAULT '')",
    ].map((q) => db.prepare(q)));
    xsReady = true;
  }
  return db;
}
function xsRand3() { // 3 số khác nhau 000–999, bỏ phần dư để không lệch
  const out = [];
  while (out.length < 3) {
    const a = new Uint32Array(6); crypto.getRandomValues(a);
    for (const v of a) { if (v >= 4294967000) continue; const n = v % 1000; if (out.length < 3 && !out.includes(n)) out.push(n); }
  }
  return out;
}
// ---- quay số: kỳ tới giờ mà chưa quay (cả kỳ cũ bị lỡ khi Trạm không có ai hỏi) ----
let XSJ = { next: 0 }, XSO = { at: 0, v: undefined };
async function xsJobs(env) {
  const db = await xsDb(env); if (!db) return;
  const C = xsCfg(env), now = gdNow();
  if (now < XSJ.next) return;
  const today = xsVnDay(now), due = xsDue(today, C);
  if (now >= due && now < due + 2 * 3600) await db.prepare('INSERT OR IGNORE INTO xs_d (d, due) VALUES (?, ?)').bind(today, due).run(); // ngày nào cũng quay (cả khi chưa ai mua) — trễ quá 2 giờ (Trạm vắng / vừa cập nhật lúc khuya) thì chỉ quay kỳ có vé
  const L = (await db.prepare('SELECT d FROM xs_d WHERE n1 IS NULL AND due <= ? ORDER BY d LIMIT 3').bind(now).all()).results || [];
  for (const x of L) await xsDraw(env, db, C, x.d);
  if (!L.length) XSJ.next = now >= due ? xsDue(xsVnDay(now + 86400), C) : due;
}
async function xsDraw(env, db, C, d) {
  const N = xsRand3(), now = gdNow();
  const r = await db.prepare('UPDATE xs_d SET n1 = ?, n2 = ?, n3 = ?, at = ? WHERE d = ? AND n1 IS NULL').bind(N[0], N[1], N[2], now, d).run();
  if (!(r && r.meta && r.meta.changes === 1)) return; // máy khác vừa quay kỳ này
  const W = (await db.prepare('SELECT sid, n, name FROM xs_t WHERE d = ? AND n IN (?, ?, ?) ORDER BY at').bind(d, N[0], N[1], N[2]).all()).results || [];
  const st = await db.prepare('SELECT COUNT(*) AS c, COUNT(DISTINCT sid) AS p FROM xs_t WHERE d = ?').bind(d).first();
  const nm = [[], [], []], cnt = [0, 0, 0], Q = [];
  for (const t of W) {
    const p = N.indexOf(Number(t.n)); if (p < 0) continue;
    cnt[p]++; if (nm[p].length < 6) nm[p].push(gdTxt(t.name, 24) || 'Người chơi');
    Q.push(db.prepare('INSERT INTO gd_pay (sid, amt, why, idem, at) VALUES (?, ?, ?, ?, ?) ON CONFLICT(idem) DO NOTHING')
      .bind(String(t.sid), C.prize[p], 'Xổ số kỳ ' + xsDd(d) + ' · ' + XS_PN[p] + ' (số ' + xsNum(t.n) + ')', 'vnut-xs-' + d + '-' + (p + 1) + '-' + t.sid, now));
  }
  Q.push(db.prepare('UPDATE xs_d SET sold = ?, ppl = ?, w = ? WHERE d = ?').bind(Number(st && st.c) || 0, Number(st && st.p) || 0, JSON.stringify({ c: cnt, nm }), d));
  for (let i = 0; i < Q.length; i += 100) await db.batch(Q.slice(i, i + 100));
  XSO.at = 0;
  try { await payLog(env, { k: 'xs_draw', d, n: N.map(xsNum).join('-'), sold: Number(st && st.c) || 0, win: cnt.join('/') }); } catch (e) {}
}
// ---- mua vé ----
const XSB = new Map(); // đang mua (khoá theo người trong máy này)
async function xsBuy(env, db, C, sid, name, nums, rid) {
  const now = gdNow(), d = xsOpen(now, C), due = xsDue(d, C);
  if (!Array.isArray(nums) || !nums.length) return { e: 'Chưa chọn số nào.' };
  const L = nums.map((x) => Math.floor(Number(x)));
  if (L.some((n) => !(n >= 0 && n <= 999)) || new Set(L).size !== L.length) return { e: 'Số vé không hợp lệ (000–999, không trùng nhau).' };
  if (L.length > C.max) return { e: 'Mỗi kỳ tối đa ' + C.max + ' vé.' };
  if ((XSB.get(sid) || 0) > Date.now() - 8000) return { e: 'Đang mua vé — chờ chút.' };
  XSB.set(sid, Date.now());
  try {
    const hs = new Set(((await db.prepare('SELECT n FROM xs_t WHERE d = ? AND sid = ?').bind(d, sid).all()).results || []).map((x) => Number(x.n)));
    const dup = L.filter((n) => hs.has(n));
    if (dup.length) return { e: 'Bạn đã có vé số ' + dup.map(xsNum).join(', ') + ' ở kỳ ' + xsDd(d) + '.' };
    if (hs.size + L.length > C.max) return { e: 'Mỗi kỳ tối đa ' + C.max + ' vé — bạn còn mua được ' + Math.max(0, C.max - hs.size) + ' vé.' };
    const cost = L.length * C.price, key = sid + '-' + (rid || now);
    const e = await gdTake(env, sid, cost, 'Xổ số kỳ ' + xsDd(d) + ' · ' + L.length + ' vé', 'vnut-xs-buy-' + key);
    if (e) return { e };
    const Q = [db.prepare('INSERT OR IGNORE INTO xs_d (d, due) VALUES (?, ?)').bind(d, due)];
    for (const n of L) Q.push(db.prepare('INSERT OR IGNORE INTO xs_t (d, sid, n, name, at) SELECT ?, ?, ?, ?, ? WHERE (SELECT COUNT(*) FROM xs_t WHERE d = ? AND sid = ?) < ? AND NOT EXISTS (SELECT 1 FROM xs_d WHERE d = ? AND n1 IS NOT NULL) RETURNING n')
      .bind(d, sid, n, name, now, d, sid, C.max, d));
    let got = 0;
    try { const R = await db.batch(Q); for (let i = 1; i < R.length; i++) got += (R[i].results || []).length; } catch (x) { got = 0; }
    if (got < L.length) { // không ghi được vé (trùng / quá số / kỳ vừa quay) → hoàn phần chưa ghi
      const back = (L.length - got) * C.price;
      if (!(await gdGive(env, sid, back, 'Hoàn vé xổ số kỳ ' + xsDd(d), 'vnut-xs-back-' + key)))
        await db.prepare('INSERT INTO gd_pay (sid, amt, why, idem, at) VALUES (?, ?, ?, ?, ?) ON CONFLICT(idem) DO NOTHING').bind(sid, back, 'Hoàn vé xổ số kỳ ' + xsDd(d), 'vnut-xs-back-' + key, now).run();
      if (!got) return { e: 'Chưa mua được vé — đã hoàn ' + back + ' ULTRA.' };
      return { n: got, d, m: 'Mua được ' + got + '/' + L.length + ' vé kỳ ' + xsDd(d) + ' · hoàn ' + back + ' ULTRA vé còn lại.' };
    }
    XSO.at = 0;
    return { n: got, d, m: 'Đã mua ' + got + ' vé kỳ ' + xsDd(d) + ' · trừ ' + cost + ' ULTRA. Chúc may mắn!' };
  } finally { XSB.delete(sid); }
}
// ---- trạng thái cho bảng F3 ----
const xsW = (s) => { let w = {}; try { w = JSON.parse(s || '{}') || {}; } catch (e) {} return { c: Array.isArray(w.c) ? w.c : [0, 0, 0], nm: Array.isArray(w.nm) ? w.nm : [[], [], []] }; };
async function xsState(env, db, C, sid, wantBal) {
  const now = gdNow(), d = xsOpen(now, C), due = xsDue(d, C);
  const mine = ((await db.prepare('SELECT n FROM xs_t WHERE d = ? AND sid = ? ORDER BY at, n').bind(d, sid).all()).results || []).map((x) => Number(x.n));
  const pot = await db.prepare('SELECT COUNT(*) AS c, COUNT(DISTINCT sid) AS p FROM xs_t WHERE d = ?').bind(d).first();
  const H = (await db.prepare('SELECT d, n1, n2, n3, at, sold, ppl, w FROM xs_d WHERE n1 IS NOT NULL ORDER BY d DESC LIMIT 6').all()).results || [];
  let last = null;
  if (H[0]) {
    const x = H[0], w = xsW(x.w);
    const my = ((await db.prepare('SELECT n FROM xs_t WHERE d = ? AND sid = ? ORDER BY n').bind(x.d, sid).all()).results || []).map((t) => Number(t.n));
    last = { d: x.d, at: x.at, n: [x.n1, x.n2, x.n3], c: w.c, nm: w.nm, sold: x.sold, ppl: x.ppl, my };
  }
  const o = { ok: true, d, due, close: due - 60, now, price: C.price, max: C.max, prize: C.prize, mine, sold: Number(pot && pot.c) || 0, ppl: Number(pot && pot.p) || 0, last, hist: H.map((x) => ({ d: x.d, n: [x.n1, x.n2, x.n3] })) };
  if (wantBal) { const b = await ipBal(env, sid, 15); if (b != null) o.bal = b; }
  return o;
}
async function xsApi(env, pl, b, ctx) {
  const db = await xsDb(env).catch(() => null);
  if (!db) return [{ ok: false, message: 'Xổ số đang bảo trì — thử lại sau.' }, 503];
  gdBg(env, ctx);
  const C = xsCfg(env), sid = String(pl.s), op = String((b && b.op) || 'state');
  const tw = throttle('xs:' + (op === 'buy' ? 'b' : 's') + ':' + sid, op === 'buy' ? 2500 : 1200);
  if (tw) return [{ ok: false, code: 'too_soon', retry_in: tw, message: 'Chậm lại chút — thử lại sau ' + tw + ' giây.' }, 429];
  const name = gdPname(b && b.name) || gdTxt(pl.n, 32) || ('Người chơi ' + sid.slice(-4));
  if (op === 'state') return [await xsState(env, db, C, sid, !!(b && b.bal)), 200];
  if (op === 'buy') {
    const r = await xsBuy(env, db, C, sid, name, b && b.nums, gdTxt(b && b.rid, 40));
    const s = await xsState(env, db, C, sid, true);
    if (r.e) Object.assign(s, { ok: false, code: 'bad', message: r.e }); else Object.assign(s, { bought: r.n, message: r.m });
    return [s, 200];
  }
  return [{ ok: false, message: 'Không có.' }, 404];
}
// ---- kèm /v1/online?av=1: giá vé, giải, giờ quay + kết quả kỳ vừa quay (6 giờ) cho nhãn quảng cáo + popup kết quả trên app ----
async function xsOnline(env) {
  if (XSO.v !== undefined && Date.now() - XSO.at < 30e3) return XSO.v;
  const C = xsCfg(env), v = { p: C.price, z: C.prize, h: C.hh };
  try {
    const db = await xsDb(env);
    if (db) {
      const x = await db.prepare('SELECT d, n1, n2, n3, at, sold, w FROM xs_d WHERE n1 IS NOT NULL ORDER BY d DESC LIMIT 1').first();
      if (x && gdNow() - x.at < 6 * 3600) { const w = xsW(x.w); v.r = { d: x.d, at: x.at, n: [x.n1, x.n2, x.n3], c: w.c, nm: w.nm, s: x.sold }; }
    }
  } catch (e) {}
  XSO = { at: Date.now(), v };
  return v;
}
const DC_SHOP = 'https://shop.vietnamultra.com/dc'; // trang liên kết Discord của cửa hàng web (đăng nhập Steam → Ủy quyền Discord)

// ===================== LIÊN KẾT DISCORD (12/12 khuya) — thay trang liên kết của web cũ (web cũ tắt từ 11/12) =====================
// Người chơi bấm LIÊN KẾT DISCORD (app / cửa hàng web) → Trạm ghi phiếu dc_t (Steam ID đã xác minh + khoá PKCE) →
// trình duyệt mở https://vietnamultra.com/v1/dc/go?t=… → sang trang Ủy quyền CHÍNH THỨC của Discord (quyền "identify": chỉ đọc tên + ID) →
// Discord trả về https://vietnamultra.com/v1/dc/cb?code&state → Trạm đổi mã bằng PKCE (không cần mật khẩu ứng dụng) → hỏi Discord ID →
// ghi dc_l: 1 Discord ↔ 1 Steam (liên kết lại thì thay cái cũ) → app hỏi trạng thái phiếu 3 giây/lần, thấy "ok" là xong.
// Cài 1 lần: Discord Developer Portal → ứng dụng của bot → OAuth2 → Redirects → thêm https://vietnamultra.com/v1/dc/cb
// Tải: mỗi người liên kết 1 lần · phiếu sống 15 phút · app chỉ hỏi phiếu khi đang mở bảng liên kết → không đáng kể, không đụng máy chủ game.
const DC_REDIR = 'https://vietnamultra.com/v1/dc/cb', DC_TTL = 900;
const DCAPP = { id: '', name: '', at: 0 }, DCERR = { m: '', at: 0 };
let dcReady = false;
async function dcDb(env) {
  if (!env.DB) return null;
  if (!dcReady) {
    await env.DB.batch([
      "CREATE TABLE IF NOT EXISTS dc_l (sid TEXT PRIMARY KEY, uid TEXT NOT NULL UNIQUE, name TEXT NOT NULL DEFAULT '', av TEXT NOT NULL DEFAULT '', at INTEGER NOT NULL)",
      "CREATE TABLE IF NOT EXISTS dc_t (t TEXT PRIMARY KEY, sid TEXT NOT NULL, v TEXT NOT NULL, st TEXT NOT NULL DEFAULT 'wait', uid TEXT NOT NULL DEFAULT '', name TEXT NOT NULL DEFAULT '', ret TEXT NOT NULL DEFAULT '', at INTEGER NOT NULL)",
      'CREATE INDEX IF NOT EXISTS dc_t_at ON dc_t (at)',
    ].map((q) => env.DB.prepare(q)));
    dcReady = true;
  }
  return env.DB;
}
// Discord đã liên kết qua Trạm (nguồn đáng tin nhất — chính người chơi bấm Ủy quyền)
async function dcLinked(env, sid) {
  try { const db = await dcDb(env); if (!db || !/^7656119\d{10}$/.test(String(sid))) return ''; const r = await db.prepare('SELECT uid FROM dc_l WHERE sid = ?').bind(String(sid)).first(); return r ? String(r.uid) : ''; } catch (e) { return ''; }
}
async function dcSidOf(env, uid) {
  try { const db = await dcDb(env); if (!db || !/^\d{15,21}$/.test(String(uid))) return ''; const r = await db.prepare('SELECT sid FROM dc_l WHERE uid = ?').bind(String(uid)).first(); return r ? String(r.sid) : ''; } catch (e) { return ''; }
}
// mã ứng dụng (client_id) của bot — hỏi Discord bằng khoá bot, nhớ 1 ngày
async function dcApp(env) {
  if (DCAPP.id && Date.now() - DCAPP.at < 6 * 3600e3) return DCAPP;
  if (/^\d{15,21}$/.test(String(env.DISCORD_CLIENT_ID || ''))) { DCAPP.id = String(env.DISCORD_CLIENT_ID); DCAPP.at = Date.now(); }
  try { const c = env.KV && (await env.KV.get('dcapp', 'json')); if (c && /^\d{15,21}$/.test(String(c.id || '')) && Date.now() - Number(c.at || 0) < 86400e3) { DCAPP.id = DCAPP.id || String(c.id); DCAPP.name = String(c.name || ''); DCAPP.at = Date.now(); return DCAPP; } } catch (e) {}
  if (!env.DISCORD_BOT_TOKEN) return DCAPP;
  try {
    const r = await dc(env, 'GET', '/oauth2/applications/@me');
    if (r.ok && r.j && /^\d{15,21}$/.test(String(r.j.id || ''))) {
      if (!DCAPP.id) DCAPP.id = String(r.j.id);
      DCAPP.name = String(r.j.name || '').slice(0, 64); DCAPP.at = Date.now();
      try { if (env.KV) await env.KV.put('dcapp', JSON.stringify({ id: DCAPP.id, name: DCAPP.name, at: Date.now() }), { expirationTtl: 86400 }); } catch (e) {}
    }
  } catch (e) {}
  return DCAPP;
}
const dcB64 = (u8) => { let s = ''; for (const b of u8) s += String.fromCharCode(b); return btoa(s).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, ''); };
const dcRnd = (n) => { const b = new Uint8Array(n); crypto.getRandomValues(b); return dcB64(b); };
async function dcChal(v) { return dcB64(new Uint8Array(await crypto.subtle.digest('SHA-256', new TextEncoder().encode(v)))); }
const dcT = (t) => /^[A-Za-z0-9_-]{24}$/.test(String(t || ''));
async function dcNew(db, sid, ret) {
  const now = gdNow();
  try { await db.prepare('DELETE FROM dc_t WHERE at < ?').bind(now - 3600).run(); } catch (e) {}
  const t = dcRnd(18), v = dcRnd(32);
  await db.prepare('INSERT INTO dc_t (t, sid, v, ret, at) VALUES (?, ?, ?, ?, ?)').bind(t, String(sid), v, String(ret || ''), now).run();
  return t;
}
// app (mã kích hoạt đã kiểm): op me = đã liên kết chưa · start = tạo phiếu + link mở trình duyệt · st = trạng thái phiếu
async function dcApi(env, pl, b) {
  const db = await dcDb(env).catch(() => null);
  if (!db) return [{ ok: false, message: 'Liên kết Discord đang bảo trì — thử lại sau.' }, 503];
  const sid = String(pl.s), op = String((b && b.op) || 'me');
  if (op === 'start') {
    const w = throttle('dc:s:' + sid, 4000);
    if (w) return [{ ok: false, code: 'too_soon', retry_in: w, message: 'Chờ ' + w + ' giây rồi bấm lại.' }, 429];
    const A = await dcApp(env);
    if (!A.id) return [{ ok: false, code: 'off', message: 'Liên kết Discord đang bảo trì — thử lại sau.' }, 503];
    const t = await dcNew(db, sid, '');
    return [{ ok: true, t, go: 'https://vietnamultra.com/v1/dc/go?t=' + t, exp: DC_TTL }, 200];
  }
  if (op === 'st') {
    const t = String((b && b.t) || '');
    if (!dcT(t)) return [{ ok: false, message: 'Sai phiếu.' }, 400];
    if (throttle('dc:p:' + sid, 1500)) return [{ ok: true, st: 'wait' }, 200];
    const T = await db.prepare('SELECT st, at FROM dc_t WHERE t = ? AND sid = ?').bind(t, sid).first();
    if (!T) return [{ ok: true, st: 'gone' }, 200];
    const o = { ok: true, st: T.st === 'wait' && gdNow() - T.at > DC_TTL ? 'exp' : String(T.st) };
    if (o.st === 'ok') { const L = await db.prepare('SELECT uid, name, av FROM dc_l WHERE sid = ?').bind(sid).first(); if (L) Object.assign(o, { uid: String(L.uid), name: String(L.name), av: String(L.av) }); }
    return [o, 200];
  }
  if (op === 'gar') return garLinkSt(env, db, sid, !!(b && b.fresh)); // 22/12: đã liên kết Discord ở trang Kho chưa
  if (op === 'me') {
    const L = await db.prepare('SELECT uid, name, av FROM dc_l WHERE sid = ?').bind(sid).first();
    if (L) return [{ ok: true, linked: true, uid: String(L.uid), name: String(L.name), av: String(L.av) }, 200];
    let id = ''; if (!throttle('dc:m:' + sid, 3000)) { try { id = await dcOf(env, sid); } catch (e) {} } // đã liên kết từ trước (người từng mua gói / liên kết ở hệ thống kho)
    return [{ ok: true, linked: !!id, uid: id, name: '', av: '' }, 200];
  }
  return [{ ok: false, message: 'Không có.' }, 404];
}
// 22/12 (chủ server: "đăng nhập đơn giản nhất"): app 9.28 mở trang Ủy quyền Discord của Kho trong cửa sổ app → liên kết 1 lần là đủ:
// máy chủ kho có Discord rồi mà Trạm chưa có → Trạm ghi luôn (khỏi liên kết lần 2). st: 1 đã liên kết · 0 chưa · -1 chưa biết (không đọc được).
async function garLinkSt(env, db, sid, fresh) {
  if (!env.ISLEPILOT_API_KEY) return [{ ok: true, st: -1 }, 200];
  // fresh = vừa bấm xong → hỏi thẳng máy chủ kho. Không fresh = đọc danh sách online (không tốn lượt hỏi); người ngoài server thì hỏi thẳng 20 giây / lần.
  if (fresh && throttle('dc:g:' + sid, 1500)) fresh = false;
  if (!fresh) { let L = null; try { L = await ipPlayers(env); } catch (e) {} if (Array.isArray(L) && !ipFind(L, sid) && !throttle('dc:g2:' + sid, 20000)) fresh = true; } // không đọc được danh sách (máy chủ kho quá tải) → dùng bản nhớ, không hỏi thêm
  const id = await ipDiscordOf(env, sid, fresh);
  if (id === null || (!id && !ipDiscSeen)) return [{ ok: true, st: -1 }, 200];
  if (!id) return [{ ok: true, st: 0 }, 200];
  const o = { ok: true, st: 1, uid: id, name: '', av: '' };
  const L = await db.prepare('SELECT uid, name, av FROM dc_l WHERE sid = ?').bind(sid).first();
  if (L) {
    if (String(L.uid) !== id && !(await dcTheoKho(env, sid, id))) { o.diff = true; o.old = String(L.name); }
    else { const N = await db.prepare('SELECT name, av FROM dc_l WHERE sid = ?').bind(sid).first(); if (N) { o.name = String(N.name); o.av = String(N.av); } }
  }
  else if (!(await dcSidOf(env, id))) {
    try { const r = await dc(env, 'GET', '/users/' + id); if (r.ok && r.j) { o.name = String(r.j.global_name || r.j.username || '').replace(/[\u0000-\u001f\u007f]/g, '').slice(0, 40); if (/^(a_)?[a-f0-9]{32}$/i.test(String(r.j.avatar || ''))) o.av = 'https://cdn.discordapp.com/avatars/' + id + '/' + r.j.avatar + '.png?size=128'; } } catch (e) {}
    try {
      await db.prepare('INSERT OR IGNORE INTO dc_l (sid, uid, name, av, at) VALUES (?, ?, ?, ?, ?)').bind(sid, id, o.name, o.av, gdNow()).run();
      if (env.KV) await env.KV.put('dcid:' + sid, id, { expirationTtl: 86400 });
      await db.prepare('UPDATE gd_m SET uid = ?, rs = 0 WHERE sid = ?').bind(id, sid).run();
    } catch (e) {}
  }
  if (fresh) { GAR_ROLE.delete(sid); try { const g = gfreeMem.get(sid); if (!g || !g.done) { gfreeMem.delete(sid); await garFree(env, sid); GAR_ROLE.delete(sid); } } catch (e) {} } // tính lại số slot ngay · 23/12: vừa liên kết xong thì tặng 2 slot 15 ngày liền, khỏi chờ 10 phút
  return [o, 200];
}
// 23/12 17:10 (chủ server: "cộng tự động cho người ta đi"): người chơi liên kết 2 Discord khác nhau (app 1 cái, Kho 1 cái) → máy chủ kho chỉ tính slot theo Discord của Kho
// → Trạm tự đổi Discord trong app theo Kho (cả 2 nơi người chơi đều tự bấm Ủy quyền), khỏi bắt liên kết lại. Discord đó đang gắn với tài khoản Steam KHÁC thì không tự đổi.
async function dcTheoKho(env, sid, gd) {
  gd = String(gd || ''); if (!/^\d{15,21}$/.test(gd)) return false;
  try {
    const db = await dcDb(env); if (!db) return false;
    const L = await db.prepare('SELECT uid FROM dc_l WHERE sid = ?').bind(String(sid)).first(); if (L && String(L.uid) === gd) return true;
    const who = await dcSidOf(env, gd); if (who && who !== String(sid)) return false;
    let nm = '', av = '';
    try { const r = await dc(env, 'GET', '/users/' + gd); if (r.ok && r.j) { nm = String(r.j.global_name || r.j.username || '').replace(/[\u0000-\u001f\u007f]/g, '').slice(0, 40); if (/^(a_)?[a-f0-9]{32}$/i.test(String(r.j.avatar || ''))) av = 'https://cdn.discordapp.com/avatars/' + gd + '/' + r.j.avatar + '.png?size=128'; } } catch (e) {}
    await db.prepare('INSERT INTO dc_l (sid, uid, name, av, at) VALUES (?, ?, ?, ?, ?) ON CONFLICT(sid) DO UPDATE SET uid = excluded.uid, name = excluded.name, av = excluded.av, at = excluded.at').bind(String(sid), gd, nm, av, gdNow()).run();
    try { if (env.KV) { await env.KV.put('dcid:' + sid, gd, { expirationTtl: 86400 }); await env.KV.put('dsid:' + gd, String(sid), { expirationTtl: 3600 }); if (L && L.uid) await env.KV.delete('dsid:' + L.uid); } } catch (e) {}
    try { await db.prepare('UPDATE gd_m SET uid = ?, rs = 0 WHERE sid = ?').bind(gd, String(sid)).run(); } catch (e) {} // vai trò bang đi theo Discord mới
    return true;
  } catch (e) { return false; }
}
const dcEsc = (s) => String(s == null ? '' : s).replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
// trang kết quả (mở trên trình duyệt của người chơi) — màu app, góc vuông, chữ to
function dcPage(kind, title, msg, o) {
  o = o || {};
  const ok = kind === 'ok', col = ok ? '#7fe6a4' : kind === 'cancel' ? '#ffd45e' : '#ff9d8a';
  const ic = ok ? '✓' : kind === 'cancel' ? '↩' : '!';
  const who = ok && (o.dn || o.pn) ? '<div class="who">' + (o.av ? '<img src="' + dcEsc(o.av) + '" alt="">' : '<i class="ph">' + dcEsc(String(o.dn || '?').slice(0, 1).toUpperCase()) + '</i>') +
    '<div><span>Discord</span><b>' + dcEsc(o.dn || '—') + '</b></div><em>⇄</em><div><span>Tài khoản game (Steam)</span><b>' + dcEsc(o.pn || '—') + '</b></div></div>' : '';
  const btn = o.ret ? '<a class="bt" href="' + dcEsc(o.ret) + '">QUAY LẠI CỬA HÀNG</a>' : '';
  const html = '<!DOCTYPE html><html lang="vi"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="robots" content="noindex"><title>' + dcEsc(title) + ' · Viet Nam Ultra</title><style>' +
    '*{box-sizing:border-box;border-radius:0!important}html,body{margin:0;min-height:100%;background:#000}body{display:flex;align-items:center;justify-content:center;min-height:100vh;padding:24px;font-family:"Segoe UI",Inter,Arial,sans-serif;color:#c9f7fb;background:radial-gradient(circle at 50% 30%,#082027,#020a0c 60%,#000)}' +
    '.bx{width:min(720px,100%);border:1px solid #4e8287;background:#041317;padding:34px 36px 30px;box-shadow:0 0 60px rgba(142,236,245,.08)}' +
    '.hd{display:flex;align-items:center;gap:18px}.ic{flex:none;width:64px;height:64px;display:grid;place-items:center;border:2px solid ' + col + ';color:' + col + ';font:900 36px/1 "Segoe UI",Arial,sans-serif}' +
    'h1{margin:0;font:800 30px/1.2 "Segoe UI",Inter,Arial,sans-serif;letter-spacing:.04em;color:' + col + '}.sv{margin:4px 0 0;font:600 15px "Segoe UI",Arial,sans-serif;color:#5fa6ae;letter-spacing:.12em}' +
    'p{margin:22px 0 0;font:500 20px/1.55 "Segoe UI",Inter,Arial,sans-serif;color:#c9f7fb}p b{color:#8eecf5}' +
    '.who{margin-top:24px;display:flex;align-items:center;gap:16px;padding:16px 18px;border:1px solid #5865f2;background:rgba(88,101,242,.12)}.who img,.who .ph{flex:none;width:64px;height:64px;border:1px solid #5865f2;object-fit:cover}.who .ph{display:grid;place-items:center;background:#5865f2;color:#fff;font:800 30px "Segoe UI",Arial,sans-serif;font-style:normal}' +
    '.who div{display:flex;flex-direction:column;gap:3px;min-width:0}.who span{font:700 13px "Segoe UI",Arial,sans-serif;letter-spacing:.1em;color:#8fd6de}.who b{font:800 21px "Segoe UI",Arial,sans-serif;color:#fff;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}.who em{font-style:normal;color:#8eecf5;font-size:26px;flex:none}' +
    '.bt{display:inline-block;margin-top:26px;padding:15px 28px;background:#8eecf5;color:#001014;font:800 17px "Segoe UI",Arial,sans-serif;letter-spacing:.08em;text-decoration:none}.ft{margin-top:26px;padding-top:16px;border-top:1px solid #0e3a40;font:500 15px "Segoe UI",Arial,sans-serif;color:#5fa6ae}' +
    '@media(max-width:560px){.bx{padding:24px 20px}h1{font-size:24px}p{font-size:18px}.who{flex-wrap:wrap}.who em{display:none}}' +
    '</style></head><body><div class="bx"><div class="hd"><div class="ic">' + ic + '</div><div><h1>' + dcEsc(title) + '</h1><div class="sv">VIET NAM ULTRA · LIÊN KẾT DISCORD</div></div></div>' +
    '<p>' + msg + '</p>' + who + btn + '<div class="ft">' + (o.ret ? 'Bạn có thể đóng trang này.' : 'Bạn có thể đóng trang này và quay lại game.') + '</div></div></body></html>';
  return new Response(html, { status: 200, headers: { 'content-type': 'text/html; charset=utf-8', 'cache-control': 'no-store', 'x-frame-options': 'DENY', 'referrer-policy': 'no-referrer' } });
}
async function dcLog(env, m) { DCERR.m = String(m || '').slice(0, 200); DCERR.at = Date.now(); try { if (env.KV) await env.KV.put('dcerr', JSON.stringify(DCERR), { expirationTtl: 7 * 86400 }); } catch (e) {} }
// GET /v1/dc/app (kiểm tra cài đặt, công khai) · /v1/dc/go?t= (mở trang Ủy quyền) · /v1/dc/cb (Discord trả về)
async function dcRoute(env, req, url) {
  const p = url.pathname;
  if (p === '/v1/dc/app') {
    const A = await dcApp(env); let e = DCERR; try { if (!e.m && env.KV) e = (await env.KV.get('dcerr', 'json')) || e; } catch (x) {}
    return new Response(JSON.stringify({ ok: !!A.id, id: A.id, name: A.name, redirect: DC_REDIR, err: e.m || '', err_at: e.at ? new Date(e.at).toISOString() : '' }), { headers: { 'content-type': 'application/json; charset=utf-8', 'cache-control': 'no-store' } });
  }
  const db = await dcDb(env).catch(() => null);
  if (!db) return dcPage('err', 'Đang bảo trì', 'Liên kết Discord đang bảo trì — thử lại sau ít phút.');
  const EXP = () => dcPage('err', 'Liên kết đã hết hạn', 'Quay lại app, vào <b>GÓI THÀNH VIÊN</b> bấm <b>LIÊN KẾT DISCORD</b> để lấy liên kết mới.');
  if (p === '/v1/dc/go') {
    const t = String(url.searchParams.get('t') || '');
    const T = dcT(t) ? await db.prepare('SELECT v, st, at, ret FROM dc_t WHERE t = ?').bind(t).first() : null;
    if (!T || gdNow() - T.at > DC_TTL) return EXP();
    if (T.st === 'ok') return dcPage('ok', 'Đã liên kết Discord', 'Tài khoản này đã liên kết xong.', { ret: T.ret });
    if (T.st === 'cancel') await db.prepare("UPDATE dc_t SET st = 'wait' WHERE t = ?").bind(t).run(); // bấm huỷ rồi mở lại → cho làm tiếp
    const A = await dcApp(env);
    if (!A.id) return dcPage('err', 'Đang bảo trì', 'Liên kết Discord đang bảo trì — thử lại sau ít phút.', { ret: T.ret });
    const q = new URLSearchParams({ response_type: 'code', client_id: A.id, scope: 'identify', redirect_uri: DC_REDIR, state: t, code_challenge: await dcChal(T.v), code_challenge_method: 'S256' });
    return new Response(null, { status: 302, headers: { Location: 'https://discord.com/oauth2/authorize?' + q.toString(), 'Cache-Control': 'no-store', 'Referrer-Policy': 'no-referrer' } });
  }
  if (p !== '/v1/dc/cb') return new Response('Không có.', { status: 404 });
  const P = url.searchParams, t = String(P.get('state') || '');
  const T = dcT(t) ? await db.prepare('SELECT sid, v, st, at, ret FROM dc_t WHERE t = ?').bind(t).first() : null;
  if (!T) return EXP();
  const ret = String(T.ret || '');
  if (T.st === 'ok') return dcPage('ok', 'Đã liên kết Discord', 'Tài khoản này đã liên kết xong.', { ret });
  if (P.get('error')) {
    await db.prepare("UPDATE dc_t SET st = 'cancel' WHERE t = ? AND st = 'wait'").bind(t).run();
    return dcPage('cancel', 'Bạn đã huỷ liên kết', 'Chưa liên kết gì cả. Muốn liên kết thì bấm <b>LIÊN KẾT DISCORD</b> lần nữa rồi bấm <b>Ủy quyền</b>.', { ret });
  }
  if (gdNow() - T.at > DC_TTL) return EXP();
  const code = String(P.get('code') || '');
  if (!/^[A-Za-z0-9._~-]{10,120}$/.test(code)) return dcPage('err', 'Liên kết không hợp lệ', 'Bấm <b>LIÊN KẾT DISCORD</b> để làm lại.', { ret });
  const A = await dcApp(env);
  const form = new URLSearchParams({ grant_type: 'authorization_code', code, redirect_uri: DC_REDIR, client_id: A.id, code_verifier: String(T.v) });
  if (env.DISCORD_CLIENT_SECRET) form.set('client_secret', String(env.DISCORD_CLIENT_SECRET)); // có thì dùng thêm (không bắt buộc — PKCE đủ)
  let tok = '', terr = '';
  try {
    const r = await fetch('https://discord.com/api/v10/oauth2/token', { method: 'POST', headers: { 'content-type': 'application/x-www-form-urlencoded' }, body: form.toString() });
    const j = await r.json().catch(() => null);
    if (r.ok && j && j.access_token) tok = String(j.access_token); else terr = 'token ' + r.status + ': ' + String((j && (j.error_description || j.error)) || '').slice(0, 120);
  } catch (e) { terr = 'token: ' + String(e && e.message || e); }
  if (!tok) { await dcLog(env, terr); return dcPage('err', 'Discord chưa xác nhận được', 'Thử lại sau ít phút. Nếu vẫn lỗi, báo admin ở Room Hỗ Trợ.', { ret }); }
  let u = null;
  try { const r = await fetch('https://discord.com/api/v10/users/@me', { headers: { Authorization: 'Bearer ' + tok } }); if (r.ok) u = await r.json(); else await dcLog(env, 'users/@me ' + r.status); } catch (e) { await dcLog(env, 'users/@me: ' + String(e && e.message || e)); }
  const uid = String((u && u.id) || '');
  if (!/^\d{15,21}$/.test(uid)) return dcPage('err', 'Discord chưa xác nhận được', 'Thử lại sau ít phút. Nếu vẫn lỗi, báo admin ở Room Hỗ Trợ.', { ret });
  const name = String(u.global_name || u.username || '').replace(/[\u0000-\u001f\u007f]/g, '').slice(0, 40);
  const av = /^(a_)?[a-f0-9]{32}$/i.test(String(u.avatar || '')) ? 'https://cdn.discordapp.com/avatars/' + uid + '/' + u.avatar + '.png?size=128' : '';
  const sid = String(T.sid), now = gdNow();
  const old = ((await db.prepare('SELECT sid FROM dc_l WHERE uid = ? AND sid <> ?').bind(uid, sid).all()).results) || [];
  const prev = await db.prepare('SELECT uid FROM dc_l WHERE sid = ?').bind(sid).first();
  await db.batch([
    db.prepare('DELETE FROM dc_l WHERE uid = ? AND sid <> ?').bind(uid, sid), // 1 Discord chỉ gắn 1 Steam
    db.prepare('INSERT INTO dc_l (sid, uid, name, av, at) VALUES (?, ?, ?, ?, ?) ON CONFLICT(sid) DO UPDATE SET uid = excluded.uid, name = excluded.name, av = excluded.av, at = excluded.at').bind(sid, uid, name, av, now),
    db.prepare("UPDATE dc_t SET st = 'ok', uid = ?, name = ? WHERE t = ?").bind(uid, name, t),
  ]);
  if (env.KV) {
    try {
      await env.KV.put('dcid:' + sid, uid, { expirationTtl: 86400 }); await env.KV.put('dsid:' + uid, sid, { expirationTtl: 3600 });
      for (const x of old) await env.KV.delete('dcid:' + x.sid);
      if (prev && prev.uid && String(prev.uid) !== uid) await env.KV.delete('dsid:' + prev.uid);
    } catch (e) {}
  }
  try { await db.prepare('UPDATE gd_m SET uid = ?, rs = 0 WHERE sid = ?').bind(uid, sid).run(); } catch (e) {} // vai trò bang trên Discord gắn theo Discord mới
  let pn = ''; try { pn = (await steamProfile(env, sid)).persona || ''; } catch (e) {}
  return dcPage('ok', 'ĐÃ LIÊN KẾT DISCORD', ret ? 'Xong! Giờ bạn mua được gói thành viên — quyền lợi tự gắn vào Discord này.' : 'Xong! Quay lại game — app tự cập nhật trong vài giây. Giờ bạn mua được gói thành viên và nhận Báo về điện thoại qua Discord này.', { ret, av, dn: name, pn: pn || ('Steam ' + sid.slice(-5)) });
}


// ===================== 14/12: CHUYỂN NHÀ SANG TRẠM VPS =====================
// Trạm VPS (TramVPS.exe migrate) gọi /v1/_mig kèm MÃ CHUYỂN. Code này công khai trên GitHub nên chỉ ghi MÃ BĂM SHA-256; mã thật chỉ nằm
// ở máy chủ VPS. Lệnh xuất dữ liệu tự tắt sau MIG_UNTIL. Các bước (do Trạm VPS điều khiển):
//   mode 'freeze'          → Trạm đây trả 503 "đang chuyển máy chủ" cho mọi yêu cầu (SePay tự gửi lại tối đa 8 lần / 33 phút → không mất tiền)
//   env / kv / d1meta / d1 → gửi biến + mã bí mật, toàn bộ KV (kèm hạn), toàn bộ D1
//   mode 'fwd:<url>|<khoá>' → Trạm đây CHUYỂN TIẾP mọi yêu cầu sang Trạm VPS (app cũ, SePay, Discord, trang KẾ TOÁN... vẫn chạy, chưa phải đổi địa chỉ)
//   mode ''                → quay lại như cũ (Trạm đây tự xử lý)
const MIG_HASH = 'd7d8e21885883d08115225824767249f7c194556d11c3de7b73eaba552fc5046';
const MIG_UNTIL = Date.parse('2026-12-28T00:00:00+07:00');
let migMem = { at: 0, mode: '', ok: false, p: null };
async function migRead(env) { // null = không đọc được
  for (let i = 0; i < 2; i++) {
    try {
      if (env.DB) { const r = await env.DB.prepare("SELECT v FROM vnut_mig WHERE k = 'mode'").first(); return r ? String(r.v || '') : ''; }
      if (env.KV) return (await env.KV.get('mig_mode', { cacheTtl: 30 })) || '';
      return '';
    } catch (e) { if (/no such table/i.test(String(e && e.message || e))) return ''; }
  }
  return null;
}
async function migMode(env) {
  if (migMem.ok && Date.now() - migMem.at < 8000) return migMem.mode;
  if (!migMem.p) {
    migMem.at = Date.now(); // trong lúc đọc, các yêu cầu khác dùng tạm giá trị cũ (nếu đã có)
    migMem.p = migRead(env).then((m) => { if (m !== null) { migMem.mode = m; migMem.ok = true; } else if (!migMem.ok) migMem.at = 0; return migMem.ok ? migMem.mode : '?'; }).finally(() => { migMem.p = null; });
  }
  return migMem.ok ? migMem.mode : migMem.p; // 14/12: máy vừa khởi động chưa biết chế độ → chờ đọc xong (trước đây tự xử lý bằng dữ liệu cũ)
}
async function migGate(env, req, url, mm) {
  if (mm === '?') return new Response(JSON.stringify({ ok: false, code: 'busy', message: 'Trạm đang bận — thử lại sau vài giây.' }), { status: 503, headers: Object.assign({ 'content-type': 'application/json; charset=utf-8', 'Retry-After': '3' }, cors(req.headers.get('Origin') || '')) });
  if (mm === 'freeze') return new Response(JSON.stringify({ ok: false, code: 'moving', message: 'Đang nâng cấp máy chủ. Xin chờ khoảng 3 phút.' }), { status: 503, headers: Object.assign({ 'content-type': 'application/json; charset=utf-8', 'Retry-After': '60' }, cors(req.headers.get('Origin') || '')) });
  if (!mm.startsWith('fwd:')) return null;
  const [base, key] = mm.slice(4).split('|');
  if (!/^https:\/\/[a-z0-9.-]+$/i.test(base || '')) return null;
  const h = new Headers(req.headers);
  for (const k of ['host', 'cf-connecting-ip', 'cf-ipcountry', 'cf-ray', 'cf-visitor', 'x-forwarded-for', 'x-forwarded-proto', 'x-real-ip']) h.delete(k);
  h.set('X-Vnut-Fwd', key || ''); h.set('X-Vnut-Ip', req.headers.get('CF-Connecting-IP') || ''); h.set('X-Vnut-Host', url.host);
  h.set('Accept-Encoding', 'identity'); // Trạm VPS trả bản thường; Cloudflare tự nén cho bên nào nhận nén — y như bây giờ (SePay / Discord đọc được)
  try {
    const r = await fetch(base + url.pathname + url.search, { method: req.method, headers: h, body: req.method === 'GET' || req.method === 'HEAD' ? undefined : req.body, redirect: 'manual' });
    const ce = String(r.headers.get('Content-Encoding') || '').toLowerCase();
    if (!ce || String(req.headers.get('Accept-Encoding') || '').toLowerCase().includes(ce)) return r;
    const hh = new Headers(r.headers); hh.delete('Content-Encoding'); hh.delete('Content-Length'); // bên gọi không đọc được kiểu nén này → trả bản thường
    return new Response(r.body, { status: r.status, statusText: r.statusText, headers: hh });
  } catch (e) {
    return new Response(JSON.stringify({ ok: false, code: 'fwd', message: 'Trạm mới chưa trả lời — thử lại sau ít giây.' }), { status: 502, headers: Object.assign({ 'content-type': 'application/json; charset=utf-8' }, cors(req.headers.get('Origin') || '')) });
  }
}
async function migKvOne(env, name, exp) {
  const r = await env.KV.getWithMetadata(name, { type: 'arrayBuffer' });
  if (!r || r.value == null) return null;
  const u8 = new Uint8Array(r.value); let bin = ''; for (let j = 0; j < u8.length; j += 0x8000) bin += String.fromCharCode.apply(null, u8.subarray(j, j + 0x8000));
  if (!exp) { try { const L = await env.KV.list({ prefix: name, limit: 10 }); const k = L.keys.find((x) => x.name === name); exp = k && k.expiration || 0; } catch (e) { exp = 0; } }
  return { k: name, v: btoa(bin), e: exp || 0, m: r.metadata == null ? undefined : r.metadata };
}
async function migApi(env, req) {
  const J = (o, st) => new Response(JSON.stringify(o), { status: st || 200, headers: { 'content-type': 'application/json; charset=utf-8', 'cache-control': 'no-store' } });
  if (Date.now() > MIG_UNTIL) return J({ ok: false, message: 'Hết hạn.' }, 404);
  let b; try { b = await req.json(); } catch (e) { return J({ ok: false }, 400); }
  const h = [...new Uint8Array(await crypto.subtle.digest('SHA-256', new TextEncoder().encode(String(b && b.t || ''))))].map((x) => x.toString(16).padStart(2, '0')).join('');
  let d = 0; for (let i = 0; i < 64; i++) d |= h.charCodeAt(i) ^ MIG_HASH.charCodeAt(i); // so sánh không lộ thời gian
  if (d) { await new Promise((r) => setTimeout(r, 800)); return J({ ok: false, message: 'Sai mã.' }, 403); }
  const part = String(b.part || '');
  if (part === 'ping') return J({ ok: true, now: Date.now(), mode: await migMode(env), kv: !!env.KV, d1: !!env.DB });
  if (part === 'mode') {
    const m = String(b.mode || '');
    if (m && m !== 'freeze' && !/^fwd:https:\/\/[a-z0-9.-]+\|[A-Za-z0-9_-]{16,}$/i.test(m)) return J({ ok: false, message: 'Chế độ lạ.' }, 400);
    if (env.DB) {
      await env.DB.prepare('CREATE TABLE IF NOT EXISTS vnut_mig (k TEXT PRIMARY KEY, v TEXT)').run();
      if (m) await env.DB.prepare("INSERT INTO vnut_mig (k, v) VALUES ('mode', ?) ON CONFLICT(k) DO UPDATE SET v = excluded.v").bind(m).run();
      else await env.DB.prepare("DELETE FROM vnut_mig WHERE k = 'mode'").run();
    } else if (env.KV) { if (m) await env.KV.put('mig_mode', m); else await env.KV.delete('mig_mode'); }
    migMem = { at: Date.now(), mode: m, ok: true, p: null };
    return J({ ok: true, mode: m });
  }
  if (part === 'env') { const v = {}; for (const k of Object.keys(env)) if (typeof env[k] === 'string') v[k] = env[k]; return J({ ok: true, vars: v, ai: !!env.AI }); }
  if (part === 'kv') {
    const L = await env.KV.list({ cursor: b.cursor || undefined, limit: Math.min(250, Number(b.limit) || 250) });
    const out = [], rest = [], ks = L.keys.filter((k) => k.name !== 'mig_mode'); let size = 0;
    for (let i = 0; i < ks.length; i += 6) {
      if (size > 24e6) { for (const k of ks.slice(i)) rest.push(k.name); break; }
      const R = await Promise.all(ks.slice(i, i + 6).map((k) => migKvOne(env, k.name, k.expiration)));
      for (const x of R) if (x) { out.push(x); size += x.v.length; }
    }
    return J({ ok: true, items: out, rest, cursor: L.list_complete ? '' : L.cursor, done: !!L.list_complete });
  }
  if (part === 'kvget') { // giá trị lớn: kéo từng nhóm nhỏ theo tên
    const names = (Array.isArray(b.keys) ? b.keys : []).slice(0, 50).map(String), out = [];
    for (let i = 0; i < names.length; i += 6) { const R = await Promise.all(names.slice(i, i + 6).map((n) => migKvOne(env, n, 0))); for (const x of R) if (x) out.push(x); }
    return J({ ok: true, items: out });
  }
  if (part === 'kvkeys') {
    const L = await env.KV.list({ cursor: b.cursor || undefined, limit: 1000 });
    return J({ ok: true, keys: L.keys.filter((k) => k.name !== 'mig_mode').map((k) => [k.name, k.expiration || 0]), cursor: L.list_complete ? '' : L.cursor, done: !!L.list_complete });
  }
  if (part === 'd1meta') {
    if (!env.DB) return J({ ok: true, tables: [] });
    const r = await env.DB.prepare("SELECT type, name, tbl_name, sql FROM sqlite_master WHERE sql IS NOT NULL AND name NOT LIKE 'sqlite\\_%' ESCAPE '\\' AND name NOT LIKE '\\_cf\\_%' ESCAPE '\\' AND tbl_name <> 'vnut_mig' ORDER BY type DESC, name").all();
    const out = [];
    for (const x of r.results || []) { if (x.type === 'table') { const c = await env.DB.prepare('SELECT COUNT(*) AS n FROM "' + String(x.name).replace(/"/g, '""') + '"').first(); x.n = c ? c.n : 0; } out.push(x); }
    let seq = []; try { seq = (await env.DB.prepare('SELECT name, seq FROM sqlite_sequence').all()).results || []; } catch (e) {}
    return J({ ok: true, objs: out, seq });
  }
  if (part === 'd1') {
    const t = String(b.table || ''); if (!/^[A-Za-z0-9_]+$/.test(t) || t === 'vnut_mig') return J({ ok: false, message: 'Bảng lạ.' }, 400);
    const lim = Math.min(1000, Number(b.limit) || 500), off = Math.max(0, Number(b.offset) || 0);
    let r; try { r = await env.DB.prepare('SELECT * FROM "' + t + '" ORDER BY rowid LIMIT ? OFFSET ?').bind(lim, off).all(); } catch (e) { r = await env.DB.prepare('SELECT * FROM "' + t + '" LIMIT ? OFFSET ?').bind(lim, off).all(); }
    return J({ ok: true, rows: r.results || [], done: (r.results || []).length < lim });
  }
  return J({ ok: false, message: 'Lệnh lạ.' }, 400);
}
