// Network-first Service Worker with static shell fallback for Conduit Mobile PWA.
// Never caches /api/v1/* responses so live daemon state & auth stay authoritative.
const SHELL_CACHE = 'conduit-shell-v1';

const OFFLINE_HTML = `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width,initial-scale=1" />
  <title>Conduit — Offline</title>
  <style>
    body { margin:0; font-family:-apple-system,BlinkMacSystemFont,sans-serif; background:#0c0e14; color:#e5e7eb; display:flex; align-items:center; justify-content:center; min-height:100vh; padding:24px; }
    .card { max-width:360px; background:#141824; border:1px solid #262c3d; border-radius:14px; padding:24px; text-align:center; }
    h1 { margin:0 0 8px; font-size:18px; }
    p { margin:0 0 18px; font-size:13px; color:#9ca3af; line-height:1.5; }
    button { background:#7c3aed; color:#fff; border:none; border-radius:8px; padding:9px 16px; font-size:13px; font-weight:600; cursor:pointer; }
  </style>
</head>
<body>
  <div class="card">
    <h1>Conduit daemon unreachable</h1>
    <p>Check that your Mac is awake and Remote Access is enabled, then tap Retry.</p>
    <button onclick="location.reload()">Retry connection</button>
  </div>
</body>
</html>`;

self.addEventListener('install', (event) => {
  event.waitUntil(
    caches
      .open(SHELL_CACHE)
      .then((cache) => cache.addAll(['/', '/index.html']).catch(() => {}))
      .then(() => self.skipWaiting()),
  );
});

self.addEventListener('activate', (event) => {
  event.waitUntil(
    caches
      .keys()
      .then((keys) => Promise.all(keys.filter((k) => k !== SHELL_CACHE).map((k) => caches.delete(k))))
      .then(() => self.clients.claim()),
  );
});

self.addEventListener('fetch', (event) => {
  const url = new URL(event.request.url);
  if (url.pathname.startsWith('/api/v1/') || event.request.method !== 'GET') {
    return;
  }
  event.respondWith(
    fetch(event.request)
      .then((resp) => {
        if (resp.ok && (url.pathname.startsWith('/assets/') || url.pathname === '/' || url.pathname === '/index.html')) {
          const clone = resp.clone();
          void caches.open(SHELL_CACHE).then((cache) => cache.put(event.request, clone));
        }
        return resp;
      })
      .catch(async () => {
        const cached = await caches.match(event.request);
        if (cached) return cached;
        if (event.request.mode === 'navigate') {
          return new Response(OFFLINE_HTML, {
            status: 503,
            headers: { 'Content-Type': 'text/html; charset=utf-8' },
          });
        }
        return new Response('Offline', { status: 503 });
      }),
  );
});
