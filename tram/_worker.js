// VNUT Trạm 24/7 — chạy trên Cloudflare Workers.
// App người chơi gửi yêu cầu kèm MÃ KÍCH HOẠT của chính họ; trạm kiểm chữ ký mã (khoá công khai của app),
// rồi dùng API chính thức của Synstack (khoá API lưu ở secret SQM_KEY) để làm thay cho đúng Steam ID trong mã.
//   GET  /v1/ping                                   → { ok, v }
//   POST /v1/feed { code, hunger, thirst }           → làm đầy Đói / Khát của khủng long đang chơi
//   POST /v1/grow { code, growth }                  → sửa % trưởng thành, thu 15 Ultra (game từ chối → hoàn)
//   POST /v1/sex { code, sex: male|female }         → đổi giới tính, thu 15 Ultra (game từ chối → hoàn)
//   POST /v1/zones { code }                         → danh sách khu vực được dịch chuyển
//   POST /v1/tp { code, zone }                      → dịch chuyển tới khu vực, thu 30 Ultra, chờ 5 phút/lần
//   POST /v1/care { code, what: stamina|heal }       → hồi thể lực / chữa lành (gãy xương)
//   POST /v1/mutlive { code, own[4] }               → điền đột biến vào ô trống của con đang chơi (null = giữ)
//   POST /v1/mut  { code, dino_id, species, growth, plan[] } → điền đột biến vào ô trống của con trong Kho
// Không lưu gì ngoài bộ nhớ tạm (chống gửi dồn).

const V = 1;
const SITE = 'https://vietnamultra.com/api/v1';
const PUB = { kty: 'EC', crv: 'P-256', x: 'EMeaypMRlsKBLG9mMoG3qf8ueuov_cKhg89lvzb4Ygw', y: 'EaAhhh7Szuh61luEW7rySV7epE-NoZeLsjv9l-aRZ9M' };
const ECDSA = { name: 'ECDSA', hash: 'SHA-256' };
const last = new Map(); // "kind:sid" → thời điểm (chống gửi dồn)

let pubP = null;
const pub = () => pubP || (pubP = crypto.subtle.importKey('jwk', PUB, { name: 'ECDSA', namedCurve: 'P-256' }, false, ['verify']));
const unb64u = (t) => { t = t.replace(/-/g, '+').replace(/_/g, '/'); while (t.length % 4) t += '='; const x = atob(t); const b = new Uint8Array(x.length); for (let i = 0; i < x.length; i++) b[i] = x.charCodeAt(i); return b; };

async function verifyCode(text) {
  const m = String(text || '').match(/VNUT1\.([A-Za-z0-9_-]+)\.([A-Za-z0-9_-]+)/);
  if (!m) return null;
  try {
    const body = unb64u(m[1]), sig = unb64u(m[2]);
    if (!(await crypto.subtle.verify(ECDSA, await pub(), sig, body))) return null;
    const pl = JSON.parse(new TextDecoder().decode(body));
    if (!/^7656119\d{10}$/.test(String(pl.s))) return null;
    const e = Number(pl.e);
    if (!isFinite(e) || (e !== 0 && e * 1000 < Date.now())) return null; // hết hạn
    return pl;
  } catch (e) { return null; }
}

async function api(env, method, path, body) {
  const r = await fetch(SITE + path, {
    method,
    headers: { Authorization: 'Bearer ' + env.SQM_KEY, 'Content-Type': 'application/json', Accept: 'application/json', 'Idempotency-Key': crypto.randomUUID() },
    body: body ? JSON.stringify(body) : undefined,
  });
  let data = null;
  try { data = await r.json(); } catch (e) {}
  return { status: r.status, data };
}
const errMsg = (x) => (x && x.data && (x.data.error && (x.data.error.message || x.data.error.code) || x.data.message)) || ('HTTP ' + x.status);

function cors(origin) {
  return { 'Access-Control-Allow-Origin': origin || '*', 'Access-Control-Allow-Methods': 'GET,POST,OPTIONS', 'Access-Control-Allow-Headers': 'Content-Type', 'Access-Control-Max-Age': '86400', Vary: 'Origin' };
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
  const body = { steam_id: sid, reason: 'VNUT Auto Nuôi · tự ' + [wantH ? 'cho ăn' : '', wantT ? 'cho uống' : ''].filter(Boolean).join(', ') };
  if (wantH) body.hunger = 100;
  if (wantT) body.thirst = 100;
  const r = await api(env, 'POST', '/actions/dino.vitals', body);
  if (r.status >= 300) { last.delete('feed:' + sid); return [{ ok: false, message: errMsg(r) }, 502]; }
  return [{ ok: true, state: r.data && r.data.state, action: r.data && r.data.id }, 200];
}

// Sửa % trưởng thành, thu phí GROW_FEE điểm (Ultra) của chính người chơi. Game từ chối → tự hoàn điểm.
const GROW_FEE = 15;
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
async function actionResult(env, id) { // chờ game xử lý lệnh (tối đa ~12 giây)
  if (!id) return 'unknown';
  for (let i = 0; i < 6; i++) {
    await sleep(2000);
    const r = await api(env, 'GET', '/actions/' + encodeURIComponent(id));
    const d = r.data && (r.data.data || r.data), st = String(d && (d.state || d.status) || '').toLowerCase();
    if (/^(done|succeeded|success|completed|complete|ok|applied|delivered)$/.test(st)) return 'ok';
    if (/^(failed|failure|error|rejected|refused|expired|cancel+ed|timeout|timed_out)$/.test(st)) return 'fail:' + (d.error && (d.error.message || d.error.code) || d.message || d.reason || st);
  }
  return 'pending';
}
// Lệnh trả phí: trừ GROW_FEE điểm → gửi lệnh → chờ game → game từ chối thì hoàn
async function paid(env, sid, key, what, action, body, gap, fee) {
  fee = fee || GROW_FEE;
  const wait = throttle(key + ':' + sid, gap || 30e3);
  if (wait) return [{ ok: false, code: 'too_soon', retry_in: wait, message: 'Thử lại sau ' + wait + ' giây.' }, 429];
  const take = await api(env, 'POST', '/actions/economy.points_take', { steam_id: sid, amount: fee, reason: 'VNUT Auto Nuôi · ' + what });
  if (take.status >= 300) { last.delete(key + ':' + sid); return [{ ok: false, code: 'pay_failed', message: 'Không trừ được ' + fee + ' Ultra: ' + errMsg(take) }, 402]; }
  const refund = (why) => api(env, 'POST', '/actions/economy.points_give', { steam_id: sid, amount: fee, reason: 'VNUT Auto Nuôi · hoàn phí ' + what + ' (' + why + ')' });
  const r = await api(env, 'POST', '/actions/' + action, Object.assign({ steam_id: sid, reason: 'VNUT Auto Nuôi · ' + what + ' (phí ' + fee + ' Ultra)' }, body));
  if (r.status >= 300) { await refund('lệnh bị từ chối'); last.delete(key + ':' + sid); return [{ ok: false, refunded: true, message: errMsg(r) + ' (đã hoàn ' + fee + ' Ultra)' }, 502]; }
  const res = await actionResult(env, r.data && r.data.id);
  if (res.startsWith('fail')) { await refund('game từ chối'); last.delete(key + ':' + sid); return [{ ok: false, refunded: true, message: res.slice(5) + ' (đã hoàn ' + fee + ' Ultra)' }, 502]; }
  return [{ ok: true, fee: fee, state: res, action: r.data && r.data.id }, 200];
}
async function grow(env, pl, b) {
  const g = Math.round(Number(b.growth));
  if (!isFinite(g) || g < 5 || g > 100) return [{ ok: false, message: '% trưởng thành phải từ 5 đến 100.' }, 400];
  const [o, st] = await paid(env, String(pl.s), 'grow', 'sửa % trưởng thành → ' + g + '%', 'dino.growth', { growth: g });
  if (o.ok) o.growth = g;
  return [o, st];
}
// Dịch chuyển: chỉ tới các khu vực chủ server cho phép (toạ độ nằm ở trạm, người chơi chỉ gửi TÊN khu vực)
const ZONE_NAMES = ["South Plains", "West Rail Access", "Highlands", "Cầu Delta", "Đầm Lầy Phía Nam", "Hồ Con Vịt", "Eastern Jungle", "North Plains", "Water Access", "Forks Plains"];
// Toạ độ [x, y, z] chủ server lấy trong game (Copy Location). Có thể ghi đè bằng biến ZONES_JSON trong Cloudflare.
const ZONE_POS = {"South Plains": [379177.324, -215374.905, 20750.213], "West Rail Access": [32366.831, -297641.258, 25990.359], "Highlands": [-146829.265, -83712.315, 42236.607], "Cầu Delta": [-47101.978, 189734.036, 22561.624], "Đầm Lầy Phía Nam": [360969.636, 128855.225, 20516.137], "Hồ Con Vịt": [-169021.43, 235310.452, 23260.009], "Eastern Jungle": [-149152.901, 436389.618, 26569.717], "North Plains": [-344696.828, 331319.993, 42132.02], "Water Access": [-244820.859, 82191.713, 28394.303], "Forks Plains": [-93469.717, 226590.845, 20536.29]};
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
async function teleport(env, pl, b) {
  const z = zones(env).find((x) => x.name === String(b.zone || ''));
  if (!z) return [{ ok: false, message: 'Khu vực này không được phép dịch chuyển.' }, 400];
  if (!z.pos) return [{ ok: false, code: 'no_pos', message: 'Khu vực ' + z.name + ' chưa có toạ độ (chủ server chưa cài).' }, 409];
  const [o, st] = await paid(env, String(pl.s), 'tp', 'dịch chuyển → ' + z.name, 'players.teleport', { x: z.pos[0], y: z.pos[1], z: z.pos[2] + 250 }, TP_GAP, TP_FEE);
  if (o.ok) o.zone = z.name;
  return [o, st];
}

async function sex(env, pl, b) {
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
  const wait = throttle(what + ':' + sid, what === 'heal' ? 60e3 : 30e3);
  if (wait) return [{ ok: false, code: 'too_soon', retry_in: wait, message: 'Thử lại sau ' + wait + ' giây.' }, 429];
  const r = what === 'heal'
    ? await api(env, 'POST', '/actions/dino.heal', { steam_id: sid, reason: 'VNUT Auto Nuôi · chữa lành' })
    : await api(env, 'POST', '/actions/dino.vitals', { steam_id: sid, stamina: 100, reason: 'VNUT Auto Nuôi · hồi thể lực' });
  if (r.status >= 300) { last.delete(what + ':' + sid); return [{ ok: false, message: errMsg(r) }, 502]; }
  return [{ ok: true, state: r.data && r.data.state, action: r.data && r.data.id }, 200];
}

// Đột biến cho con ĐANG CHƠI: own = 4 ô, null = giữ nguyên ô đó (chỉ điền ô trống)
async function mutLive(env, pl, b) {
  const sid = String(pl.s);
  const own = (Array.isArray(b.own) ? b.own : []).slice(0, 4).map((x) => (x == null || x === '' ? null : nameOf(x)));
  while (own.length < 4) own.push(null);
  if (!own.some(Boolean)) return [{ ok: false, message: 'Chưa chọn đột biến.' }, 400];
  if (own.some((x) => x && !/^[A-Za-z][A-Za-z '\-]{1,39}$/.test(x))) return [{ ok: false, message: 'Tên đột biến không hợp lệ.' }, 400];
  const wait = throttle('mutl:' + sid, 20e3);
  if (wait) return [{ ok: false, code: 'too_soon', retry_in: wait, message: 'Thử lại sau ' + wait + ' giây.' }, 429];
  const r = await api(env, 'POST', '/actions/dino.mutations', { steam_id: sid, own, parent: [null, null, null, null], elder: [null, null, null, null, null, null, null, null], reason: 'VNUT Auto Nuôi · tự cộng đột biến' });
  if (r.status >= 300) { last.delete('mutl:' + sid); return [{ ok: false, message: errMsg(r) }, 502]; }
  return [{ ok: true, added: own.filter(Boolean), state: r.data && r.data.state, action: r.data && r.data.id }, 200];
}

async function garage(env, pl) {
  const wait = throttle('gar:' + pl.s, 10e3);
  if (wait) return [{ ok: false, code: 'too_soon', retry_in: wait }, 429];
  const g = await api(env, 'GET', '/garage/' + String(pl.s));
  if (g.status >= 300) return [{ ok: false, message: errMsg(g) }, 502];
  const rows = ((g.data && g.data.data) || []).map((x) => ({ dino_id: x.dino_id, species: x.species, growth_percent: x.growth_percent, mutations: ownOf(x.mutations) }));
  return [{ ok: true, rows }, 200];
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
  const r = await api(env, 'POST', '/actions/garage.edit', { dino_id: String(row.dino_id), changes: { mutations: own.map((x) => x || null) }, reason: 'VNUT Auto Nuôi · tự cộng đột biến' });
  if (r.status >= 300) { last.delete('mut:' + sid); return [{ ok: false, message: errMsg(r) }, 502]; }
  return [{ ok: true, added, dino_id: row.dino_id, state: r.data && r.data.state }, 200];
}

export default {
  async fetch(req, env) {
    const url = new URL(req.url), origin = req.headers.get('Origin') || '*';
    if (req.method === 'OPTIONS') return new Response(null, { status: 204, headers: cors(origin) });
    if (url.pathname === '/v1/ping') return out({ ok: true, v: V, ready: !!env.SQM_KEY }, 200, origin);
    if (req.method !== 'POST' || !/^\/v1\/(feed|mut|mutlive|garage|care|grow|sex|tp|zones)$/.test(url.pathname)) return out({ ok: false, message: 'Không có.' }, 404, origin);
    if (!env.SQM_KEY) return out({ ok: false, code: 'no_key', message: 'Trạm chưa được cài khoá API.' }, 503, origin);
    let b = {};
    try { b = await req.json(); } catch (e) { return out({ ok: false, message: 'Sai dữ liệu.' }, 400, origin); }
    const pl = await verifyCode(b.code);
    if (!pl) return out({ ok: false, code: 'bad_code', message: 'Mã kích hoạt không hợp lệ hoặc đã hết hạn.' }, 403, origin);
    try {
      const [res, st] = url.pathname === '/v1/feed' ? await feed(env, pl, b) : url.pathname === '/v1/garage' ? await garage(env, pl) : url.pathname === '/v1/mutlive' ? await mutLive(env, pl, b) : url.pathname === '/v1/care' ? await care(env, pl, b) : url.pathname === '/v1/grow' ? await grow(env, pl, b) : url.pathname === '/v1/sex' ? await sex(env, pl, b) : url.pathname === '/v1/tp' ? await teleport(env, pl, b) : url.pathname === '/v1/zones' ? [{ ok: true, fee: TP_FEE, gap_s: TP_GAP / 1000, zones: zones(env).map((x) => ({ name: x.name, ready: !!x.pos, x: x.pos ? x.pos[0] : null, y: x.pos ? x.pos[1] : null })) }, 200] : await mut(env, pl, b);
      return out(res, st, origin);
    } catch (e) {
      return out({ ok: false, message: 'Lỗi trạm: ' + (e && e.message || e) }, 500, origin);
    }
  },
};
