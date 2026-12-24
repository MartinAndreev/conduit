// Minimal network-first Service Worker for Conduit Tailscale Mobile PWA.
// Never caches /api/v1/* responses so live daemon state & auth stay authoritative.
self.addEventListener('install', () => {
  self.skipWaiting();
});

self.addEventListener('activate', (event) => {
  event.waitUntil(self.clients.claim());
});

self.addEventListener('fetch', (event) => {
  const url = new URL(event.request.url);
  if (url.pathname.startsWith('/api/v1/')) {
    return;
  }
  event.respondWith(fetch(event.request));
});
