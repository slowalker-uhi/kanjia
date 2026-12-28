// Service worker for kanjia.
//
// The app is a single HTML shell plus ES modules and split CSS under /assets.
// Everything that carries live data (API, media, HLS, WebSocket) must never be
// cached: a stale event list or a frozen preview is worse than a network error.
//
// Registration passes ?v=<asset tag>, which becomes the cache name along with
// a schema revision so structural asset splits always start clean and drop
// previous caches on activate.

// Round 72 (v0.37.2): cache revision bumped so the v0.37.1 shell (overview
// row layout, contrast tokens, touch targets) is dropped on activate.
// Round 74 (KJ-R74-007): cache revision bumped so the shell drops the old
// events.js (card/detail jump to start_ms) and loads the shared eventnav.js
// default replay target.
// Round 75 (v0.37.7): cache revision bumped so the shell drops the old
// events.js (minute-only clip range, 「跳转回放」 hint, two-option #evQual)
// and loads the clip tail note, the full-event guidance and the complete
// motion-quality filter.
const CACHE_REV = "r75-v1";
const BUILD = new URL(self.location.href).searchParams.get("v") || "dev";
const VERSION = CACHE_REV + "-" + BUILD;
const SHELL = "kanjia-shell-" + VERSION;
const RUNTIME = "kanjia-assets-" + VERSION;
const SHELL_ASSETS = [
  "/",
  "/manifest.webmanifest",
  "/icon-192.png",
  "/icon-512.png",
  "/offline.html",
  "/assets/css/tokens.css",
  "/assets/css/base.css",
  "/assets/css/layout.css",
  "/assets/css/components.css",
  "/assets/css/v-monitor.css",
  "/assets/css/v-events.css",
  "/assets/css/v-playback.css",
  "/assets/css/v-admin.css",
  // share.html is never served from the SW cache (/share is in NEVER_CACHE),
  // but its stylesheet is a same-origin subresource of a controlled client:
  // precaching it keeps the share board styled on a cold offline open.
  "/assets/css/share.css",
];

const NEVER_CACHE = ["/api/", "/media/", "/live/", "/hls/", "/ws", "/metrics", "/share", "/rtsp", "/preview"];

function isLive(path) {
  return NEVER_CACHE.some((p) => path === p || path.startsWith(p));
}

self.addEventListener("install", (event) => {
  event.waitUntil((async () => {
    const cache = await caches.open(SHELL);
    await Promise.allSettled(SHELL_ASSETS.map((u) => cache.add(new Request(u, { cache: "reload" }))));
    await self.skipWaiting();
  })());
});

self.addEventListener("activate", (event) => {
  event.waitUntil((async () => {
    const keep = new Set([SHELL, RUNTIME]);
    for (const name of await caches.keys()) {
      if (!keep.has(name) && name.startsWith("kanjia-")) await caches.delete(name);
    }
    await self.clients.claim();
  })());
});

self.addEventListener("fetch", (event) => {
  const req = event.request;
  if (req.method !== "GET") return;
  const url = new URL(req.url);
  if (url.origin !== self.location.origin) return;
  if (isLive(url.pathname)) return;

  if (req.mode === "navigate") {
    event.respondWith((async () => {
      try {
        const fresh = await fetch(req);
        const cache = await caches.open(SHELL);
        cache.put("/", fresh.clone());
        return fresh;
      } catch (_) {
        const cache = await caches.open(SHELL);
        return (await cache.match("/")) || (await cache.match("/offline.html")) ||
          new Response("离线", { status: 503, headers: { "Content-Type": "text/plain; charset=utf-8" } });
      }
    })());
    return;
  }

  event.respondWith((async () => {
    const cache = await caches.open(RUNTIME);
    const hit = await cache.match(req);
    const network = fetch(req).then((res) => {
      if (res && res.ok) cache.put(req, res.clone());
      return res;
    }).catch(() => null);
    return hit || (await network) || new Response("", { status: 504 });
  })());
});
