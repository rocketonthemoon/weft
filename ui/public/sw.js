// Minimal app-shell service worker for weft remote.
// NEVER caches /remote/api/*, /remote/ws, /live/*, /agent/*, /sw.js, or parameterized navigations (?code=...).
// weft fills in which build it is, so each new one replaces the one before.
const CACHE_NAME = "weft-remote-shell-__BUILD__";
const SHELL_URLS = [
  "/",
  "/remote.html",
  "/manifest.webmanifest",
  "/remote-icon.svg",
  "/apple-touch-icon.png",
  "/icon-192.png",
  "/icon-512.png",
  "/icon-512-maskable.png",
];

function isNeverCached(url) {
  return (
    url.origin !== self.location.origin ||
    url.pathname.startsWith("/remote/api/") ||
    url.pathname.startsWith("/remote/ws") ||
    url.pathname.startsWith("/live/") ||
    url.pathname.startsWith("/agent/") ||
    url.pathname === "/sw.js"
  );
}

function isShellAsset(url) {
  return (
    url.pathname === "/" ||
    url.pathname === "/remote.html" ||
    url.pathname === "/manifest.webmanifest" ||
    url.pathname === "/remote-icon.svg" ||
    url.pathname === "/apple-touch-icon.png" ||
    url.pathname === "/icon-192.png" ||
    url.pathname === "/icon-512.png" ||
    url.pathname === "/icon-512-maskable.png" ||
    url.pathname.startsWith("/assets/")
  );
}

self.addEventListener("install", (event) => {
  event.waitUntil(
    caches
      .open(CACHE_NAME)
      .then((cache) => cache.addAll(SHELL_URLS))
      .then(() => self.skipWaiting()),
    // If addAll fails, do NOT skipWaiting() or replace the previously working cache.
  );
});

self.addEventListener("activate", (event) => {
  event.waitUntil(
    caches
      .keys()
      .then((keys) => Promise.all(keys.filter((k) => k !== CACHE_NAME).map((k) => caches.delete(k))))
      .then(async () => {
        // Evict stale hashed /assets/* entries not referenced by the fresh HTML document.
        const cache = await caches.open(CACHE_NAME);
        const reqs = await cache.keys();
        const assetReqs = reqs.filter((r) => new URL(r.url).pathname.startsWith("/assets/"));
        if (assetReqs.length > 40) {
          await Promise.all(assetReqs.slice(0, assetReqs.length - 40).map((r) => cache.delete(r)));
        }
      })
      .then(() => self.clients.claim()),
  );
});

self.addEventListener("fetch", (event) => {
  const req = event.request;
  if (req.method !== "GET") return;
  const url = new URL(req.url);
  if (isNeverCached(url) || !isShellAsset(url)) return;

  const isDoc = url.pathname === "/" || url.pathname === "/remote.html" || req.mode === "navigate";

  // Never cache navigation requests carrying query strings (e.g. ?code=...).
  if (isDoc && url.search) {
    event.respondWith(
      fetch(req)
        .then(async (res) => {
          if (res.status >= 500) {
            const cached = (await caches.match("/remote.html")) ?? (await caches.match("/"));
            return cached ?? res;
          }
          return res;
        })
        .catch(async () => {
          const cached = (await caches.match("/remote.html")) ?? (await caches.match("/"));
          return cached ?? Response.error();
        }),
    );
    return;
  }

  // Network-first for HTML documents so updates arrive immediately; fall back on offline or 5xx.
  if (isDoc) {
    event.respondWith(
      fetch(req)
        .then(async (res) => {
          if (res.ok && res.type === "basic") {
            const copy = res.clone();
            void caches.open(CACHE_NAME).then((cache) => cache.put(req, copy));
            return res;
          }
          if (res.status >= 500) {
            const cached =
              (await caches.match(req)) ??
              (await caches.match("/remote.html")) ??
              (await caches.match("/"));
            return cached ?? res;
          }
          return res;
        })
        .catch(async () => {
          const cached =
            (await caches.match(req)) ??
            (await caches.match("/remote.html")) ??
            (await caches.match("/"));
          return cached ?? Response.error();
        }),
    );
    return;
  }

  event.respondWith(
    caches.match(req).then((cached) => {
      if (cached) return cached;
      return fetch(req)
        .then((res) => {
          if (res.ok && res.type === "basic") {
            const copy = res.clone();
            void caches.open(CACHE_NAME).then((cache) => cache.put(req, copy));
          }
          return res;
        })
        .catch(() => Response.error());
    }),
  );
});
