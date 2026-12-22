(() => {
  // 開くHTMLの中で、最初に動く。root があれば隔離して開いた手元のHTML、port があれば開発サーバーの画面。
  // 公開したサイトやPCのブラウザで見たときと同じように動くよう、足りないものを補う
  const me = document.currentScript, { root, at, port, gates } = me.dataset, own = location.origin, real = location.href.split("#")[0]; me.remove();
  // 開発サーバーの画面が localhost の別のポートと話すときは、同じ窓口を通す
  const LOCAL = /^(https?|wss?):\/\/([\w.-]+|\[::1\]):(\d+)(?=[/?#]|$)/i, near = (h) => /^(localhost|127\.0\.0\.1|0\.0\.0\.0|\[::1\])$/i.test(h);
  const side = (u) => {
    const s = u instanceof URL ? u.href : u, m = typeof s === "string" && s.match(LOCAL);
    const mine = m && m[2] === location.hostname;
    if (!m || (mine && gates.split(" ").includes(m[3])) || !(near(m[2]) || (mine && m[1][0] === "w"))) return u;
    return (m[1][0] === "w" ? own.replace(/^http/, "ws") : own) + (m[3] === port ? "" : "/__mado/" + m[3]) + s.slice(m[0].length);
  };
  // 一番上から始まる指定を、このサイトのフォルダへ向ける
  const to = port ? side : (u) => {
    if (u === null || u === undefined || typeof u === "object" && !(u instanceof URL)) return u;
    let s = String(u); if (s.startsWith(own + "/")) s = s.slice(own.length);
    return s[0] === "/" && s[1] !== "/" && !s.startsWith("/view/") ? root + s : u;
  };
  const each = (v) => String(v).replace(/(^|,\s*)([^\s,]+)/g, (_, a, u) => a + to(u));
  const def = (o, k, d) => { try { Object.defineProperty(o, k, { configurable: true, ...d }); } catch { /* 変えられない環境では、そのまま */ } };

  if (port) {
    // クッキーはポートで分かれないので、このサーバーの印が付いたものだけを見せる
    const pre = `m${port}.`, d = Object.getOwnPropertyDescriptor(Document.prototype, "cookie");
    def(document, "cookie", { get: () => d.get.call(document).split("; ").filter((c) => c.startsWith(pre)).map((c) => c.slice(pre.length)).join("; "), set(c) { d.set.call(document, pre + String(c).trimStart().replace(/;\s*(path|domain)=[^;]*/gi, "") + "; path=/"); } });
    // 窓口を前に使っていた別のサーバーの保存データを、持ち越さない
    try { if (localStorage.getItem("mado:port") !== port) { localStorage.clear(); indexedDB.databases?.().then((l) => l.forEach((x) => indexedDB.deleteDatabase(x.name))); localStorage.setItem("mado:port", port); } } catch { /* 保存を使えない設定 */ }
    for (const n of ["WebSocket", "EventSource"]) { const C = window[n]; window[n] = class extends C { constructor(u, ...a) { super(side(u), ...a); } }; def(window[n], "name", { value: n }); }
    const beacon0 = navigator.sendBeacon; def(navigator, "sendBeacon", { value: (u, b) => beacon0.call(navigator, side(u), b) });
    const win0 = window.open; window.open = (u, ...a) => win0.call(window, side(u), ...a);
  } else {
  // 隔離中は、触れただけで例外になる
  const mk = () => { const m = new Map(); return { getItem: (k) => m.get(k + "") ?? null, setItem: (k, v) => void m.set(k + "", v + ""), removeItem: (k) => void m.delete(k + ""), clear: () => m.clear(), key: (i) => [...m.keys()][i] ?? null, get length() { return m.size; } }; };
  for (const n of ["localStorage", "sessionStorage"]) def(window, n, { value: mk() });
  const jar = new Map();
  def(document, "cookie", { get: () => [...jar].map(([k, v]) => k + "=" + v).join("; "), set(c) { const [kv, ...o] = String(c).split(";"), i = kv.indexOf("="), k = kv.slice(0, i).trim(); /max-age=(0|-)|expires=.*19[67]\d/i.test(o.join(";")) ? jar.delete(k) : jar.set(k, kv.slice(i + 1).trim()); } });
  const never = new Promise(() => {}), quiet = { addEventListener() {}, removeEventListener() {} };
  def(navigator, "serviceWorker", { value: { ...quiet, controller: null, ready: never, register: () => never, getRegistration: async () => undefined, getRegistrations: async () => [] } });
  }

  // スクリプトからの読み込み
  const fetch0 = window.fetch; window.fetch = (r, o) => (r instanceof Request ? fetch0(to(r.url) === r.url ? r : new Request(to(r.url), r), o) : fetch0(to(r), o));
  const open0 = XMLHttpRequest.prototype.open; XMLHttpRequest.prototype.open = function (m, u, ...a) { return open0.call(this, m, to(u), ...a); };
  const NAMES = { src: to, href: to, poster: to, data: to, srcset: each, "xlink:href": to };
  const wrap = (C, k) => { const d = C && Object.getOwnPropertyDescriptor(C.prototype, k); if (d?.set) def(C.prototype, k, { get: d.get, enumerable: d.enumerable, set(v) { d.set.call(this, NAMES[k](v)); } }); };
  for (const [C, ...ks] of [[HTMLImageElement, "src", "srcset"], [HTMLScriptElement, "src"], [HTMLLinkElement, "href"], [HTMLMediaElement, "src"], [HTMLVideoElement, "poster"], [HTMLSourceElement, "src", "srcset"], [HTMLTrackElement, "src"], [HTMLIFrameElement, "src"], [HTMLEmbedElement, "src"], [HTMLObjectElement, "data"]]) for (const k of ks) wrap(C, k);
  const set0 = Element.prototype.setAttribute; Element.prototype.setAttribute = function (k, v) { return set0.call(this, k, this.localName !== "a" && Object.hasOwn(NAMES, k) ? NAMES[k](v) : v); };
  const Audio0 = window.Audio; window.Audio = function (u) { return u === undefined ? new Audio0() : new Audio0(to(u)); }; window.Audio.prototype = Audio0.prototype;
  const Font0 = window.FontFace; if (Font0) window.FontFace = class extends Font0 { constructor(n, s, d) { super(n, typeof s === "string" ? s.replace(/(url\(\s*["']?)(\/[^"')]*)/g, (_, a, u) => a + to(u)) : s, d); } };
  // 隔離中のページは、別ファイルのWorkerを直接は作れない
  const Worker0 = window.Worker; if (!port) window.Worker = class extends Worker0 {
    constructor(u, o) { const a = new URL(to(u), document.baseURI).href; super(/^(blob|data):/.test(a) ? a : URL.createObjectURL(new Blob([o?.type === "module" ? `import ${JSON.stringify(a)}` : `importScripts(${JSON.stringify(a)})`], { type: "text/javascript" })), o); }
  };
  // innerHTML で足された部品は、足された後に直す
  const SEL = port ? ["src", "href", "poster", "data"].map((k) => `:not(a)[${k}*="://localhost:"], :not(a)[${k}*="://127.0.0.1:"]`).join() : '[src^="/"], link[href^="/"], [srcset], [poster^="/"], object[data^="/"], image[href^="/"], use[href^="/"]';
  new MutationObserver((ms) => { for (const m of ms) for (const n of m.addedNodes) if (n.nodeType === 1) for (const el of [...(n.matches(SEL) ? [n] : []), ...n.querySelectorAll(SEL)]) for (const k in NAMES) { const v = el.getAttribute(k); if (v !== null && NAMES[k](v) !== v) set0.call(el, k, NAMES[k](v)); } }).observe(document, { childList: true, subtree: true });

  // 今のURLを見て中身を切り替えるサイトには、公開したときのURLを見せる
  if (at) try { history.replaceState(history.state, "", at + location.search + location.hash); } catch { /* 見せられなければ、そのまま */ }
  addEventListener("click", (e) => {
    if (e.defaultPrevented || e.button || e.ctrlKey || e.metaKey || e.shiftKey) return;
    const a = e.composedPath().find((x) => x.localName === "a" && x.hasAttribute("href")); if (!a) return;
    const raw = a.getAttribute("href"), u = to(raw);
    if (!port && raw[0] === "#" && document.querySelector("base")) { e.preventDefault(); location.hash = raw; }
    else if (u !== raw) { e.preventDefault(); a.target === "_blank" ? open(u) : (location.href = u); }
  });

  // 読んでいる位置を親の画面へ伝え、更新で読み直しても同じ位置に戻す
  if (parent === window) return;
  const post = (m) => parent.postMessage(m, "*"), box = () => document.scrollingElement || document.documentElement, room = () => box().scrollHeight - innerHeight;
  let t; const say = () => { t = 0; post({ mado: "at", y: scrollY, end: room() > 80 && scrollY > room() - 8, ...(port && { port, to: location.pathname + location.search + location.hash, title: document.title }) }); }, soon = () => (t ||= setTimeout(say, 200));
  addEventListener("scroll", soon, { passive: true });
  for (const n of port ? ["pushState", "replaceState"] : ["pushState"]) { const f = history[n]; history[n] = function (...a) { f.apply(this, a); port ? soon() : say(); }; }
  for (const n of ["popstate", "pageshow", ...(port ? ["load", "hashchange"] : [])]) addEventListener(n, say); // 枠の中で進んだら、「戻る」を受け持つように伝える
  addEventListener("message", (e) => { if (e.source !== parent || !/^(go|reload)$/.test(e.data?.mado)) return; e.stopImmediatePropagation(); if (e.data.mado === "reload") return port ? location.reload() : location.replace(real); const y = e.data.y, end = performance.now() + 1500; let held = false;
    addEventListener("pointerdown", () => (held = true), { once: true, capture: true });
    const go = () => { if (held || performance.now() > end) return; if (Math.abs(scrollY - y) > 1) scrollTo({ top: y, behavior: "instant" }); requestAnimationFrame(go); }; go(); // 画像が届くたびに高さが変わる
  });
  if (port) return new MutationObserver(soon).observe(document.head || document, { childList: true, subtree: true, characterData: true }); // 題名の変化
  // 端まで読んだ後も指が進んだら、親の画面が前後のファイルへ移る。ページが自分で指を使っているときは伝えない
  const inner = (n) => { for (; n && n !== document.body && n.nodeType === 1; n = n.parentElement) if (n.localName === "canvas" || (n.scrollHeight > n.clientHeight + 1 && /auto|scroll/.test(getComputedStyle(n).overflowY))) return true; };
  let on = false; const send = (k, e) => { const p = e.touches[0] || {}; post({ mado: "touch", k, x: p.screenX, y: p.screenY, edge: scrollY > room() - 2 ? 1 : scrollY < 2 ? -1 : 0 }); };
  addEventListener("touchstart", (e) => { if (on) send("end", e); on = e.touches.length === 1 && room() > 80 && (visualViewport?.scale ?? 1) < 1.05 && !inner(e.target); if (on) send("start", e); }, { passive: true });
  addEventListener("touchmove", (e) => { if (!on) return; if (e.defaultPrevented) { on = false; return send("cancel", e); } send("move", e); }, { passive: true });
  for (const n of ["touchend", "touchcancel"]) addEventListener(n, (e) => { if (on) send(n === "touchend" ? "end" : "cancel", e); on = false; }, { passive: true });
})();
