// 画面の枠だけを手元に置き、起動を通信待ちにしない。ファイルの中身は保存しない。
const BUILD = "__BUILD__", CACHE = "mado-" + BUILD;
const VENDOR = "mado-vendor-__VENDOR__"; // 数式や図の部品は大きいので、アプリの更新とは別に残す
const SHELL = ["/", ...["theme.js", "app.css", "app.js", "en.js", "util.js", "motion.js", "shapes.js", "zoom.js", "views.js", "pull.js", "hold.js","sheet.js", "desk.js", "pinch.js", "player.js", "settings.js", "gallery.js", "pdfview.js"].map((f) => `/a/${BUILD}/${f}`)];

addEventListener("install", (e) => e.waitUntil(caches.open(CACHE).then((c) => c.addAll(SHELL)).then(() => skipWaiting())));
addEventListener("activate", (e) => e.waitUntil((async () => {
  for (const k of await caches.keys()) if (k !== CACHE && k !== VENDOR) await caches.delete(k);
  await clients.claim();
})()));
const SERVED = new Set("__SERVED__".split(" ")); // サーバーが自分で答えるパス。ほかはすべて画面が開く
// 残したものが壊れていて読めないときは、PCから読み直す
const kept = (req, name) => caches.open(name).then((c) => c.match(req)).catch(() => null);
addEventListener("fetch", (e) => {
  const u = new URL(e.request.url);
  if (u.origin !== location.origin) return;
  if (e.request.mode === "navigate" && !SERVED.has(u.pathname.split("/")[1])) {
    e.respondWith(kept("/", CACHE).then((r) => r || fetch(e.request)));
  } else if (u.pathname.startsWith(`/a/${BUILD}/`) || u.pathname.startsWith("/v/__VENDOR__/")) {
    const name = u.pathname[1] === "v" ? VENDOR : CACHE;
    e.respondWith(kept(e.request, name).then(async (hit) => {
      if (hit) return hit;
      const res = await fetch(e.request);
      if (res.status === 200) { const copy = res.clone(); e.waitUntil(caches.open(name).then((c) => c.put(e.request, copy)).catch(() => {})); }
      return res;
    }));
  }
});
