// Quản lý VNU — giữ sẵn giao diện để mở nhanh / mở được khi mất mạng. Dữ liệu luôn lấy mới từ Trạm.
var C = 'ql-v2', SHELL = ['/ql/', '/ql/manifest.webmanifest', '/ql/i180.png', '/ql/i192.png', '/ql/i512.png'];
self.addEventListener('install', function (e) { e.waitUntil(caches.open(C).then(function (c) { return c.addAll(SHELL); }).then(function () { return self.skipWaiting(); })); });
self.addEventListener('activate', function (e) { e.waitUntil(caches.keys().then(function (ks) { return Promise.all(ks.filter(function (k) { return k.indexOf('ql-') === 0 && k !== C; }).map(function (k) { return caches.delete(k); })); }).then(function () { return self.clients.claim(); })); });
self.addEventListener('fetch', function (e) {
  var u = new URL(e.request.url);
  if (e.request.method !== 'GET' || u.origin !== location.origin || u.pathname.indexOf('/ql') !== 0) return;
  var key = u.pathname === '/ql' ? '/ql/' : u.pathname;
  e.respondWith(fetch(e.request).then(function (r) { if (r.ok && SHELL.indexOf(key) >= 0) { var cp = r.clone(); caches.open(C).then(function (c) { c.put(key, cp); }); } return r; })
    .catch(function () { return caches.match(key); }));
});
