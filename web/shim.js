(() => {
  // 隔離して開くHTMLの中で、最初に動く。公開したサイトと同じように動くよう、足りないものを補う
  const me = document.currentScript, { root, at } = me.dataset, own = location.origin, real = location.href.split("#")[0]; me.remove();
  // 一番上から始まる指定を、このサイトのフォルダへ向ける
  const to = (u) => {
    if (u === null || u === undefined || typeof u === "object" && !(u instanceof URL)) return u;
    let s = String(u); if (s.startsWith(own + "/")) s = s.slice(own.length);
    return s[0] === "/" && s[1] !== "/" && !s.startsWith("/view/") ? root + s : u;
  };
  const each = (v) => String(v).replace(/(^|,\s*)(\/[^\s,]*)/g, (_, a, u) => a + to(u));
  const def = (o, k, d) => { try { Object.defineProperty(o, k, { configurable: true, ...d }); } catch { /* 変えられない環境では、そのまま */ } };

  // 隔離中は、触れただけで例外になる
  const mk = () => { const m = new Map(); return { getItem: (k) => m.get(k + "") ?? null, setItem: (k, v) => void m.set(k + "", v + ""), removeItem: (k) => void m.delete(k + ""), clear: () => m.clear(), key: (i) => [...m.keys()][i] ?? null, get length() { return m.size; } }; };
  for (const n of ["localStorage", "sessionStorage"]) def(window, n, { value: mk() });
  const jar = new Map();
  def(document, "cookie", { get: () => [...jar].map(([k, v]) => k + "=" + v).join("; "), set(c) { const [kv, ...o] = String(c).split(";"), i = kv.indexOf("="), k = kv.slice(0, i).trim(); /max-age=(0|-)|expires=.*19[67]\d/i.test(o.join(";")) ? jar.delete(k) : jar.set(k, kv.slice(i + 1).trim()); } });
  const never = new Promise(() => {}), quiet = { addEventListener() {}, removeEventListener() {} };
  def(navigator, "serviceWorker", { value: { ...quiet, controller: null, ready: never, register: () => never, getRegistration: async () => undefined, getRegistrations: async () => [] } });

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
  const Worker0 = window.Worker; window.Worker = class extends Worker0 {
    constructor(u, o) { const a = new URL(to(u), document.baseURI).href; super(/^(blob|data):/.test(a) ? a : URL.createObjectURL(new Blob([o?.type === "module" ? `import ${JSON.stringify(a)}` : `importScripts(${JSON.stringify(a)})`], { type: "text/javascript" })), o); }
  };
  // innerHTML で足された部品は、足された後に直す
  const SEL = '[src^="/"], link[href^="/"], [srcset], [poster^="/"], object[data^="/"], image[href^="/"], use[href^="/"]';
  new MutationObserver((ms) => { for (const m of ms) for (const n of m.addedNodes) if (n.nodeType === 1) for (const el of [...(n.matches(SEL) ? [n] : []), ...n.querySelectorAll(SEL)]) for (const k in NAMES) { const v = el.getAttribute(k); if (v !== null && NAMES[k](v) !== v) set0.call(el, k, NAMES[k](v)); } }).observe(document, { childList: true, subtree: true });

  // 今のURLを見て中身を切り替えるサイトには、公開したときのURLを見せる
  if (at) try { history.replaceState(history.state, "", at + location.search + location.hash); } catch { /* 見せられなければ、そのまま */ }
  addEventListener("click", (e) => {
    if (e.defaultPrevented || e.button || e.ctrlKey || e.metaKey || e.shiftKey) return;
    const a = e.composedPath().find((x) => x.localName === "a" && x.hasAttribute("href")); if (!a) return;
    const raw = a.getAttribute("href"), u = to(raw);
    if (raw[0] === "#" && document.querySelector("base")) { e.preventDefault(); location.hash = raw; }
    else if (u !== raw) { e.preventDefault(); a.target === "_blank" ? open(u) : (location.href = u); }
  });

  // 読んでいる位置を親の画面へ伝え、更新で読み直しても同じ位置に戻す
  if (parent !== window) {
    let t; const say = () => { t = 0; parent.postMessage({ mado: "at", y: scrollY }, "*"); };
    addEventListener("scroll", () => (t ||= setTimeout(say, 200)), { passive: true });
    const push0 = history.pushState; history.pushState = function (...a) { push0.apply(this, a); say(); };
    addEventListener("popstate", say); addEventListener("pageshow", say); // 枠の中で進んだら、「戻る」を受け持つように伝える
    addEventListener("message", (e) => { if (e.source !== parent || !/^(go|reload)$/.test(e.data?.mado)) return; e.stopImmediatePropagation(); if (e.data.mado === "reload") return location.replace(real); const y = e.data.y, end = performance.now() + 1500; let held = false;
      addEventListener("pointerdown", () => (held = true), { once: true, capture: true });
      const go = () => { if (held || performance.now() > end) return; if (Math.abs(scrollY - y) > 1) scrollTo({ top: y, behavior: "instant" }); requestAnimationFrame(go); }; go(); // 画像が届くたびに高さが変わる
    });
  }
})();
