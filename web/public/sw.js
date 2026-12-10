/*
 * Service worker: makes the panel installable and keeps the app shell
 * available offline. API responses are never cached: they carry customer data
 * and must always be fresh.
 */
const VERSION = "v1";
const SHELL = `shell-${VERSION}`;
const PRECACHE = ["/", "/manifest.webmanifest", "/icons/android-chrome-192x192.png"];

self.addEventListener("install", (event) => {
  event.waitUntil(caches.open(SHELL).then((c) => c.addAll(PRECACHE)).then(() => self.skipWaiting()));
});

self.addEventListener("activate", (event) => {
  event.waitUntil(
    caches.keys()
      .then((keys) => Promise.all(keys.filter((k) => k !== SHELL).map((k) => caches.delete(k))))
      .then(() => self.clients.claim())
  );
});

self.addEventListener("fetch", (event) => {
  const { request } = event;
  const url = new URL(request.url);
  if (request.method !== "GET" || url.origin !== self.location.origin || url.pathname.startsWith("/api/") || url.pathname.startsWith("/dbadmin/")) return;

  // hashed build assets never change: cache first
  if (url.pathname.startsWith("/_next/static/") || url.pathname.startsWith("/icons/")) {
    event.respondWith(
      caches.match(request).then(
        (hit) =>
          hit ||
          fetch(request).then((resp) => {
            if (resp.ok) {
              const copy = resp.clone();
              caches.open(SHELL).then((c) => c.put(request, copy));
            }
            return resp;
          })
      )
    );
    return;
  }

  // pages: network first, the cached shell when offline
  if (request.mode === "navigate") {
    event.respondWith(fetch(request).catch(() => caches.match("/").then((hit) => hit || Response.error())));
  }
});
