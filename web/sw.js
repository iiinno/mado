// 画面の枠だけを手元に置き、起動を通信待ちにしない。ファイルの中身は保存しない。
const BUILD = "__BUILD__", CACHE = "mado-" + BUILD;
const VENDOR = "mado-vendor-__VENDOR__"; // 数式や図の部品は大きいので、アプリの更新とは別に残す
const SHELL = ["/", ...["app.css", "app.js", "util.js", "motion.js", "views.js", "sheet.js", "gallery.js", "pdfview.js"].map((f) => `/a/${BUILD}/${f}`)];

addEventListener("install", (e) => e.waitUntil(caches.open(CACHE).then((c) => c.addAll(SHELL)).then(() => skipWaiting())));
addEventListener("activate", (e) => e.waitUntil((async () => {
  for (const k of await caches.keys()) if (k !== CACHE && k !== VENDOR) await caches.delete(k);
  await clients.claim();
})()));
addEventListener("fetch", (e) => {
  const u = new URL(e.request.url);
  if (u.origin !== location.origin) return;
  if (e.request.mode === "navigate" && (u.pathname === "/" || u.pathname === "/share" || u.pathname.startsWith("/f/"))) {
    e.respondWith(caches.match("/", { cacheName: CACHE }).then((r) => r || fetch(e.request)));
  } else if (u.pathname.startsWith(`/a/${BUILD}/`) || u.pathname.startsWith("/v/__VENDOR__/")) {
    e.respondWith(caches.open(u.pathname[1] === "v" ? VENDOR : CACHE).then(async (c) => {
      const hit = await c.match(e.request);
      if (hit) return hit;
      const res = await fetch(e.request);
      if (res.status === 200) c.put(e.request, res.clone());
      return res;
    }));
  }
});
