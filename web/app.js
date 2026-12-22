const BUILD = document.body.dataset.build;
export const asset = (p) => `/a/${BUILD}/${p}`;
export const $ = (s, el = document) => el.querySelector(s);
const main = $("#main"), bar = $("#bar"), search = $("#search"), sheet = $("#sheet"), find = $("#find");

// ---- 小さな道具 ----
const ESC = { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" };
export const esc = (s) => String(s).replace(/[&<>"']/g, (c) => ESC[c]);
export const encPath = (p) => p.split("/").map(encodeURIComponent).join("/");
export const base = (p) => p.slice(p.lastIndexOf("/") + 1) || "/";
export const dirname = (p) => p.slice(0, p.lastIndexOf("/")) || "/";
export const rawURL = (p, v) => "/raw" + encPath(p) + (v ? "?v=" + v : "");
const thumbURL = (e) => `/thumb?p=${encodeURIComponent(e.p)}&v=${e.t.toString(36)}`;
const icon = (n) => `<svg aria-hidden="true"><use href="#i-${n}"/></svg>`;
const store = {
  get(k, d) { try { return JSON.parse(localStorage.getItem(k)) ?? d; } catch { return d; } },
  set(k, v) { try { localStorage.setItem(k, JSON.stringify(v)); } catch { /* 容量切れなら覚えないだけ */ } },
};
const pref = Object.assign({ sort: "name", wrap: false, zoom: 1, dots: false, grid: {} }, store.get("pref", {}));
const setPref = (k, v) => { pref[k] = v; store.set("pref", pref); applyPref(); };
const applyPref = () => document.documentElement.style.setProperty("--zoom", pref.zoom);
const HOME = document.body.dataset.home;
let NAMES = store.get("home", {}).names || {};

function ago(t) {
  const s = (Date.now() - t) / 1000, d = new Date(t), now = new Date();
  if (s < 60) return "たった今";
  if (s < 3600) return Math.floor(s / 60) + "分前";
  if (s < 86400 && d.getDate() === now.getDate()) return Math.floor(s / 3600) + "時間前";
  const y = new Date(now); y.setDate(y.getDate() - 1);
  if (d.toDateString() === y.toDateString()) return "昨日 " + d.toLocaleTimeString("ja", { hour: "2-digit", minute: "2-digit" });
  return (d.getFullYear() === now.getFullYear() ? "" : d.getFullYear() + "年") + `${d.getMonth() + 1}月${d.getDate()}日`;
}
function bytes(n) {
  for (const u of ["B", "KB", "MB", "GB"]) { if (n < 1000 || u === "GB") return (u === "B" ? n : n.toFixed(n < 10 ? 1 : 0)) + " " + u; n /= 1024; }
}
const short = (p) => NAMES[p] ? NAMES[p] : p === HOME ? "ホーム" : p.startsWith(HOME + "/") ? p.slice(HOME.length + 1) : p;

let toastTimer;
export function toast(msg) {
  const t = $("#toast"); t.textContent = msg; t.classList.add("on");
  clearTimeout(toastTimer); toastTimer = setTimeout(() => t.classList.remove("on"), 1800);
}

// ---- 通信。読んだものは覚えておき、戻る操作を待たせない ----
class Fail extends Error { constructor(msg, status) { super(msg); this.status = status; } }
export async function api(path) {
  let res;
  try { res = await fetch(path); } catch { throw new Fail("PCに接続できません。スマホのTailscaleがオンか、PCがスリープしていないか確かめてください。", 0); }
  if (!res.ok) throw new Fail((await res.text()).trim(), res.status);
  return res.json();
}
const docs = new Map(); // キー → Promise。新しい順に40件まで
const docKey = (p, source) => (source ? "s:" : "") + p;
export function getDoc(p, { source = false, fresh = false } = {}) {
  const k = docKey(p, source);
  let hit = fresh ? null : docs.get(k);
  docs.delete(k);
  if (!hit) {
    hit = api(`/api/doc?p=${encodeURIComponent(p)}${source ? "&source" : ""}`);
    hit.catch(() => docs.get(k) === hit && docs.delete(k));
  }
  docs.set(k, hit);
  if (docs.size > 40) docs.delete(docs.keys().next().value);
  return hit;
}

// ---- 画面遷移 ----
let cur = { key: "", close() {} }; // 表示中の画面。close で監視や部品を片付ける
const scrolls = new Map();
let seq = 0;
history.scrollRestoration = "manual";

const routeOf = () => {
  if (!location.pathname.startsWith("/f/")) return { home: true };
  const m = location.hash.match(/^#L(\d+)/);
  let path = decodeURIComponent(location.pathname.slice(2));
  if (path.length > 1) path = path.replace(/\/+$/, "");
  return { path, line: m ? +m[1] : 0, anchor: !m && location.hash.length > 1 ? decodeURIComponent(location.hash.slice(1)) : "", source: !!history.state?.source };
};
const urlOf = (p, line) => "/f" + encPath(p) + (line ? "#L" + line : "");
const saveScroll = () => history.state?.id && scrolls.set(history.state.id, scrollY);

export function go(url, { replace = false, source = false } = {}) {
  saveScroll();
  const state = { id: ++seq + "-" + Date.now(), source };
  history[replace ? "replaceState" : "pushState"](state, "", url);
  return show();
}
addEventListener("popstate", () => { closeDialogs(); show(true); });
const closeDialogs = () => { for (const d of [search, sheet]) if (d.open) d.close(); };

async function show(back = false) {
  const r = routeOf(), id = history.state?.id;
  const y = back ? scrolls.get(id) || 0 : 0;
  closeFind();
  if (r.home) { swap({ key: "home" }); renderHome(y); return; }
  const slow = setTimeout(() => ($("#progress").hidden = false), 120);
  let doc, err;
  try { doc = await getDoc(r.path, r); } catch (e) { err = e; }
  clearTimeout(slow); $("#progress").hidden = true;
  if (history.state?.id !== id) return; // 待つ間に別の画面へ移った
  swap({ key: r.path });
  setBar(r.path, doc);
  if (err) { renderError(err, r.path); return; }
  await paint(doc, r);
  if (back) scrollTo(0, y);
  else if (r.line) gotoLine(r.line);
  else if (r.anchor) document.getElementById(r.anchor)?.scrollIntoView();
  else scrollTo(0, 0);
  if (doc.k !== "dir") remember(doc);
  watch(doc, r);
}

function swap(next) {
  cur.close?.();
  const off = [];
  cur = { ...next, off, close() { for (const f of off) f(); off.length = 0; } };
  bar.classList.remove("away");
  $("#b-toc").hidden = true;
  main.className = "";
}

function setBar(path) {
  const home = !path;
  $("#b-up").hidden = home;
  $("#b-paste").hidden = !home;
  const name = home ? "" : base(path), dot = name.lastIndexOf(".");
  $("#pill").innerHTML = home ? `<span class="hint">検索、パスを開く</span>`
    : dot > 0 ? `<span class="stem">${esc(name.slice(0, dot))}</span><span>${esc(name.slice(dot))}</span>` : `<span class="stem">${esc(name)}</span>`;
  document.title = home ? "mado" : name;
}

// ---- 一覧の部品 ----
function row(e, { where = false, terms } = {}) {
  let name = esc(base(e.p));
  for (const t of terms || []) {
    const at = base(e.p).toLowerCase().indexOf(t);
    if (at >= 0) { const b = base(e.p); name = esc(b.slice(0, at)) + "<mark>" + esc(b.slice(at, at + t.length)) + "</mark>" + esc(b.slice(at + t.length)); break; }
  }
  const pic = e.k === "image" ? `<img src="${esc(thumbURL(e))}" alt="" loading="lazy" decoding="async">` : `<span class="ic k-${e.k}">${icon(e.k)}</span>`;
  const sub = where ? `${ago(e.t)} · ${esc(short(dirname(e.p)))}` : e.k === "dir" ? ago(e.t) : `${ago(e.t)} · ${bytes(e.s)}`;
  return `<a class="row${base(e.p)[0] === "." ? " dot" : ""}" href="${esc(urlOf(e.p))}" data-p="${esc(e.p)}">${pic}<span><b>${name}</b><small>${sub}</small></span></a>`;
}

// ---- ホーム ----
let group = "";
const GROUPS = [["", "すべて"], ["doc", "文書"], ["web", "HTML"], ["media", "画像・動画"], ["code", "コード"]];
async function renderHome(y) {
  setBar("");
  const mine = cur;
  const draw = (d) => {
    NAMES = d.names;
    const pins = store.get("pins", []).map((p) => ({ p, k: p.endsWith("/") ? "dir" : "pin" }));
    const place = (p, k) => `<a href="${esc(urlOf(p))}" data-p="${esc(p)}">${icon(k)}<span>${esc(NAMES[p] || base(p))}</span></a>`;
    main.innerHTML = `<nav class="places" aria-label="場所">${d.places.map((e) => place(e.p, "dir")).join("")}${pins.map((e) => place(e.p.replace(/\/$/, ""), e.k)).join("")}</nav>
      <h1 class="head">最近の変更</h1>
      <div class="chips" role="group" aria-label="種類">${GROUPS.map(([k, n]) => `<button data-g="${k}" aria-pressed="${k === group}">${n}</button>`).join("")}</div>
      <div class="list">${d.recent.map((e) => row(e, { where: true }) + (e.more ? `<a class="more" href="${esc(urlOf(dirname(e.p)))}" data-p="${esc(dirname(e.p))}">同じフォルダにほか${e.more}件</a>` : "")).join("") ||
        `<div class="empty"><h1>該当するファイルはありません</h1><p>この60日間に変わったファイルを表示します。</p></div>`}</div>`;
  };
  let last = "";
  const load = async (q) => {
    const g = group, d = await api(`/api/home?g=${g}${q}`);
    if (cur !== mine || g !== group) return;
    const text = JSON.stringify(d.recent) + g;
    if (text !== last) { const keep = scrollY; draw(d); scrollTo(0, keep); last = text; }
    if (!g) store.set("home", d);
  };
  const fresh = () => load("&fresh").catch((e) => { if (cur === mine && !last && !store.get("home")) renderError(e); else if (cur === mine) toast("PCに接続できません"); });
  const cached = store.get("home");
  if (cached && !group) { draw(cached); scrollTo(0, y); }
  main.onclick = (e) => {
    const b = e.target.closest("[data-g]");
    if (b) { group = b.dataset.g; for (const x of main.querySelectorAll("[data-g]")) x.setAttribute("aria-pressed", x === b); load("").then(fresh, fresh); }
  };
  cur.off.push(() => (main.onclick = null));
  if (!cached || group) await load("").catch(() => {});
  if (cur !== mine) return;
  if (y) scrollTo(0, y);
  fresh();
  const timer = setInterval(() => document.visibilityState === "visible" && !search.open && fresh(), 15000);
  const wake = () => document.visibilityState === "visible" && fresh();
  document.addEventListener("visibilitychange", wake);
  cur.off.push(() => { clearInterval(timer); document.removeEventListener("visibilitychange", wake); });
}

function renderError(e, path) {
  main.innerHTML = `<div class="empty"><h1>${e.status === 404 ? "見つかりません" : e.status === 403 ? "開けません" : "読み込めません"}</h1><p>${esc(e.message)}</p>
    <button class="btn">${e.status === 404 ? "上のフォルダを開く" : "もう一度読み込む"}</button></div>`;
  $(".btn").onclick = () => (e.status === 404 && path ? go(urlOf(dirname(path)), { replace: true }) : show());
}

// ---- ファイルの表示。種類ごとの描き方をここに並べる ----
const crumbs = (d) => {
  const root = d.p === HOME || d.p.startsWith(HOME + "/") ? HOME : "";
  const parts = d.p.slice(root.length).split("/").filter(Boolean);
  let at = root;
  const links = root ? [`<a href="${esc(urlOf(root))}" data-p="${esc(root)}">ホーム</a>`] : [];
  for (const part of parts) { at += "/" + part; links.push(`<a href="${esc(urlOf(at))}" data-p="${esc(at)}">${esc(part)}</a>`); }
  return `<nav class="crumbs" aria-label="現在の場所">${links.join("")}</nav>`;
};
const metaLine = (d, extra = "") => `<p class="meta">${ago(d.t)} · ${bytes(d.s)}${d.lines ? ` · ${d.lines.toLocaleString()}行` : ""}${extra}</p>${d.note ? `<p class="note">${esc(d.note)}</p>` : ""}`;
const head = (d) => crumbs(d) + metaLine(d);

const views = {
  dir(d) {
    const files = d.ls.filter((e) => pref.dots || base(e.p)[0] !== ".");
    const names = new Intl.Collator("ja", { numeric: true, sensitivity: "base" });
    files.sort((a, b) => (pref.sort === "new" ? b.t - a.t : (b.k === "dir") - (a.k === "dir") || names.compare(base(a.p), base(b.p))));
    const pics = files.filter((e) => e.k === "image"), others = files.filter((e) => e.k !== "image");
    const grid = pref.grid[d.p] ?? (pics.length >= 4 && pics.length > others.filter((e) => e.k !== "dir").length);
    cur.grid = grid;
    const unseen = d.ls.length - files.length;
    main.innerHTML = crumbs(d) + `<p class="meta">${files.length}件${unseen ? ` · 隠しファイル${unseen}件` : ""}${d.hidden ? ` · 保護のため非表示${d.hidden}件` : ""}</p>
      <div class="list">${(grid ? others : files).map((e) => row(e)).join("")}</div>
      ${grid ? `<div class="tiles">${pics.map((e) => `<a href="${esc(urlOf(e.p))}" data-p="${esc(e.p)}" aria-label="${esc(base(e.p))}"><img src="${esc(thumbURL(e))}" alt="" loading="lazy" decoding="async"></a>`).join("")}</div>` : ""}
      ${files.length ? "" : `<div class="empty"><h1>表示できるファイルはありません</h1></div>`}`;
  },
  async md(d) {
    main.innerHTML = head(d) + `<article class="md">${d.html}</article>`;
    $("#b-toc").hidden = !(d.toc?.length > 1);
    await enrich($(".md"));
  },
  html(d) {
    main.innerHTML = `<iframe class="web" sandbox="allow-scripts allow-forms allow-modals allow-popups allow-popups-to-escape-sandbox allow-pointer-lock" src="${esc(d.view)}" title="${esc(base(d.p))}"></iframe>`;
  },
  table(d) { main.innerHTML = head(d) + (d.chunk ? textBody() : `<div class="sheetbox">${d.html}</div>`); if (d.chunk) stream(d); },
  code(d) { main.innerHTML = head(d) + (d.chunk ? textBody() : `<div class="src${wrapOn(d) ? " wrap" : ""}">${d.html}</div>`); if (d.chunk) stream(d); },
  async image(d) { const m = await import(asset("gallery.js")); m.mount(main, d, cur); },
  video(d) { player(d, `<video controls playsinline preload="metadata" src="${esc(rawURL(d.p, d.v))}"></video>`); },
  audio(d) { player(d, `<audio controls preload="metadata" src="${esc(rawURL(d.p, d.v))}"></audio>`); },
  async pdf(d) { const m = await import(asset("pdfview.js")); await m.mount(main, d, cur); },
  other(d) {
    main.innerHTML = crumbs(d) + `<div class="empty"><h1>この形式は表示できません</h1><p>大きさは${bytes(d.s)}です。端末に保存すれば、対応するアプリで開けます。</p><a class="btn" href="${esc(rawURL(d.p))}?save" download>端末に保存</a></div>`;
  },
};
views.text = views.code;
const wrapOn = (d) => pref.wrap || d.k === "text";
const paint = (d, r) => { cur.doc = d; cur.route = r; return (views[d.k] || views.other)(d); };

function player(d, html) {
  main.innerHTML = `<div class="player">${html}<p class="meta">${esc(base(d.p))} · ${bytes(d.s)}</p></div>`;
  const m = $("video, audio");
  m.addEventListener("error", () => { $(".player .meta").innerHTML = `このスマホのブラウザは、このファイルの圧縮形式を再生できません。<br><a href="${esc(rawURL(d.p))}?save" download>端末に保存して別のアプリで開く</a>`; }, { once: true });
  cur.off.push(() => { m.pause(); m.removeAttribute("src"); m.load(); });
}

// 大きなテキストは、下へ進んだ分だけ読み足す
const textBody = () => `<div class="src wrap"><button class="load" data-prev hidden>前の部分を読む</button><div data-body></div><button class="load" data-next>続きを読む</button></div>`;
function stream(d) {
  const body = $("[data-body]"), prev = $("[data-prev]"), next = $("[data-next]");
  const s = { from: 0, to: 0, size: 0, busy: false };
  cur.stream = s;
  const load = (q) => api(`/api/chunk?p=${encodeURIComponent(d.p)}${q}`);
  const guard = async (f) => { if (s.busy) return; s.busy = true; try { await f(); } catch (e) { toast(e.message); } finally { s.busy = false; } };
  const reset = (c) => { body.innerHTML = c.html; Object.assign(s, { from: c.from, to: c.to, size: c.size }); sync(); };
  const sync = () => { prev.hidden = s.from <= 0; next.hidden = s.to >= s.size; };
  reset(d.chunk);
  s.next = () => guard(async () => {
    const c = await load("&from=" + s.to);
    if (c.size < s.to) return reset(await load("&from=0")); // 書き直されて短くなった
    if (c.to > s.to) body.insertAdjacentHTML("beforeend", c.html);
    s.to = c.to; s.size = c.size; sync();
  });
  s.tail = () => guard(async () => { reset(await load("")); scrollTo(0, document.body.scrollHeight); });
  prev.onclick = () => guard(async () => {
    const c = await load("&before=" + s.from), h = document.body.scrollHeight, y = scrollY;
    body.insertAdjacentHTML("afterbegin", c.html); s.from = c.from; sync();
    scrollTo(0, y + document.body.scrollHeight - h);
  });
  // ファイルが伸びたとき。最後まで読んでいれば続きを足し、途中なら「続きを読む」を残す
  s.grown = () => (s.to >= s.size ? s.next() : (s.size += 1));
  next.onclick = s.next;
  const io = new IntersectionObserver((es) => es.some((e) => e.isIntersecting) && !next.hidden && s.next(), { rootMargin: "1500px" });
  io.observe(next); cur.off.push(() => io.disconnect());
}

function gotoLine(n) {
  const l = $(`.l[data-n="${n}"]`);
  if (!l) return;
  l.classList.add("hit"); l.scrollIntoView({ block: "center" });
  requestAnimationFrame(() => l.scrollIntoView({ block: "center" })); // 画面外を省いた分の高さのずれを直す
}

// Markdown の数式と図は、使っている文書でだけ読み込む
const loaded = {};
const script = (p) => (loaded[p] ??= new Promise((ok, ng) => { const s = document.createElement("script"); s.src = asset(p); s.onload = ok; s.onerror = ng; document.head.append(s); }));
async function enrich(root) {
  for (const pre of root.querySelectorAll("pre.code")) pre.insertAdjacentHTML("afterbegin", `<button class="cp" data-copy aria-label="コードをコピー">${icon("copy")}</button>`);
  const math = root.querySelectorAll(".math"), charts = [...root.querySelectorAll(".chart")];
  if (math.length) {
    if (!loaded.css) { loaded.css = true; document.head.insertAdjacentHTML("beforeend", `<link rel="stylesheet" href="${asset("vendor/katex/katex.min.css")}">`); }
    await script("vendor/katex/katex.min.js");
    for (const el of math) katex.render(el.textContent, el, { displayMode: el.classList.contains("display"), throwOnError: false });
  }
  if (charts.length) (async () => {
    await script("vendor/mermaid/mermaid.min.js");
    mermaid.initialize({ startOnLoad: false, securityLevel: "strict", theme: matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "neutral", fontFamily: "inherit" });
    for (const el of charts) {
      const src = el.textContent;
      try { el.innerHTML = (await mermaid.render("mm" + ++seq, src)).svg; } catch (e) { el.classList.remove("chart"); el.textContent = src; el.insertAdjacentHTML("beforebegin", `<p class="note">図の書き方に誤りがあるため、元の文字を表示しています。</p>`); }
      const svg = $("svg", el), w = svg?.viewBox.baseVal.width; // 横長の図は、文字が読める大きさのまま横に動かして見る
      if (w) svg.style.width = Math.max(Math.min(w, el.clientWidth), w * 0.8) + "px";
      el.dataset.done = 1;
    }
  })();
}

// ---- 開いているファイルの更新を受け取る ----
function watch(doc, r) {
  const mine = cur;
  let es, v = doc.v;
  const open = () => {
    es?.close();
    es = new EventSource(`/api/watch?p=${encodeURIComponent(doc.p)}`);
    es.onmessage = async ({ data }) => {
      if (data === v || cur !== mine) return;
      if (data === "gone") { v = data; toast("このファイルは削除されました"); return; }
      v = data;
      const atEnd = innerHeight + scrollY > document.body.scrollHeight - 120;
      if (cur.stream) { await cur.stream.grown(); if (atEnd) scrollTo(0, document.body.scrollHeight); return; }
      let d;
      try { d = await getDoc(r.path, { source: r.source, fresh: true }); } catch { return; }
      if (cur !== mine) return;
      const y = scrollY, x = $(".src, .sheetbox")?.scrollLeft || 0;
      for (const f of cur.off.splice(0)) f();
      cur.off.push(stop);
      await paint(d, r);
      scrollTo(0, atEnd && d.k === "text" ? document.body.scrollHeight : y);
      if (x) $(".src, .sheetbox").scrollLeft = x;
      if (d.k !== "dir") toast("更新を反映しました");
    };
  };
  const vis = () => (document.visibilityState === "visible" ? open() : es?.close());
  const stop = () => { es?.close(); document.removeEventListener("visibilitychange", vis); };
  document.addEventListener("visibilitychange", vis);
  cur.off.push(stop);
  cur.onmove = (p) => { stop(); setBar(p); cur.doc = { ...cur.doc, p }; }; // 画像を払って隣へ移ったとき
  open();
}

// ---- 検索 ----
const history_ = () => store.get("seen", []);
function remember(d) {
  store.set("seen", [{ p: d.p, k: kindFor(d), t: d.t, s: d.s }, ...history_().filter((e) => e.p !== d.p)].slice(0, 30));
}
const kindFor = (d) => (d.k === "code" && /\.(md|markdown)$/i.test(d.p) ? "md" : d.k === "code" && /\.html?$/i.test(d.p) ? "html" : d.k);

function openSearch(text = "") {
  if (!search.open) search.showModal();
  const q = $("#q"); q.value = text; q.focus();
  return runSearch();
}
let searchSeq = 0, exact = null;
// 何も入力していないときは、次に開きそうなものを並べる
async function suggest(n) {
  const here = cur.key !== "home" ? cur.doc : null, box = $("#results");
  const seen = history_().filter((e) => e.p !== here?.p).slice(0, 12);
  box.innerHTML = seen.length ? `<h2>最近開いたファイル</h2>` + seen.map((e) => row(e, { where: true })).join("") : "";
  if (!here || here.k === "dir") return;
  const d = await getDoc(dirname(here.p)).catch(() => null);
  if (!d || n !== searchSeq) return;
  const near = d.ls.filter((e) => e.k !== "dir" && e.p !== here.p && base(e.p)[0] !== ".").sort((a, b) => b.t - a.t).slice(0, 8);
  if (near.length) box.insertAdjacentHTML("afterbegin", `<h2>同じフォルダ</h2>` + near.map((e) => row(e)).join(""));
}
async function runSearch() {
  const text = $("#q").value.trim(), n = ++searchSeq;
  exact = null;
  if (!text) return suggest(n);
  let r;
  try { r = await api(`/api/search?q=${encodeURIComponent(text)}`); } catch (e) { if (n === searchSeq) $("#results").innerHTML = `<div class="empty"><p>${esc(e.message)}</p></div>`; return; }
  if (n !== searchSeq) return;
  exact = r.exact ? urlOf(r.exact.p, r.line) : null;
  const terms = text.toLowerCase().split(/[\s/]+/).filter(Boolean);
  $("#results").innerHTML = (r.exact ? `<h2>このパスのファイル</h2>` + row(r.exact, { where: true }).replace(/href="[^"]*"/, `href="${esc(exact)}"`) : "") +
    (r.hits.length ? `<h2>${r.hits.length === 60 ? "上位60件" : r.hits.length + "件"}</h2>` + r.hits.map((e) => row(e, { where: true, terms })).join("") :
      r.exact ? "" : `<div class="empty"><h1>見つかりません</h1><p>語を減らすか、フォルダ名を空白で区切って足してください。例: mado readme</p></div>`);
  $("#results").scrollTop = 0;
}
async function openPasted() {
  let text = "";
  try { text = (await navigator.clipboard.readText()).trim(); } catch { toast("クリップボードを読めません。検索欄に貼り付けてください"); openSearch(); return; }
  if (!text) { toast("クリップボードは空です"); return; }
  openText(text.slice(0, 1000));
}
// openText は、パスならそのまま開き、違えば検索結果を出す
async function openText(text) {
  const r = await api(`/api/search?q=${encodeURIComponent(text)}`).catch((e) => (toast(e.message), null));
  if (!r) return;
  if (r.exact) { closeDialogs(); go(urlOf(r.exact.p, r.line)); } else openSearch(text);
}
let typing;
$("#q").addEventListener("input", () => { clearTimeout(typing); typing = setTimeout(runSearch, 60); });
$("#search form").addEventListener("submit", async (e) => {
  e.preventDefault(); clearTimeout(typing); await runSearch();
  const url = exact || $("#results .row")?.getAttribute("href");
  if (url && $("#q").value.trim()) { search.close(); go(url); }
});

// ---- メニュー ----
function openSheet(title, html) { $("#sheet > div").innerHTML = `<h2>${esc(title)}</h2>${html}`; sheet.showModal(); sheet.scrollTop = 0; }
const act = (id, ic, name, state = "") => `<button class="act" data-act="${id}">${icon(ic)}<span>${name}</span>${state ? `<em>${state}</em>` : ""}</button>`;
function openMenu() {
  const d = cur.doc, p = cur.key === "home" ? "" : cur.key;
  const zoom = `<div class="zoom">${icon("size")}<span>文字の大きさ</span><button data-act="zoom-" aria-label="小さく">−</button><em id="zv">${Math.round(pref.zoom * 100)}%</em><button data-act="zoom+" aria-label="大きく">+</button></div>`;
  if (!p) return openSheet("mado", act("search", "search", "検索、パスを開く") + act("paste", "paste", "コピーしたパスを開く") + zoom);
  const isDir = d?.k === "dir", text = ["md", "code", "text", "table"].includes(d?.k), r = cur.route || {};
  const pinned = store.get("pins", []).includes(p + (isDir ? "/" : ""));
  let h = "";
  if (isDir) h += act("sort", "sort", "並び順", pref.sort === "new" ? "新しい順" : "名前順") + act("grid", "grid", "画像の並べ方", cur.grid ? "タイル" : "リスト") + act("dots", "eye", "隠しファイル", pref.dots ? "表示" : "非表示");
  else {
    if (text) h += act("find", "search", "この中を検索");
    if (/\.(md|markdown|html?|csv|tsv)$/i.test(p)) h += act("source", "code", r.source ? "整形して表示" : "元の文字を表示");
    if (cur.stream) h += act("tail", "end", "末尾へ移動");
    if (["code"].includes(d?.k) && !cur.stream) h += act("wrap", "wrap", "長い行の折り返し", pref.wrap ? "あり" : "なし");
    if (d?.k === "html") h += act("full", "open", "全画面で開く");
  }
  h += act("copy", "copy", "パスをコピー") + act("share", "share", "リンクを共有") + act("pin", "pin", pinned ? "ホームから外す" : "ホームに固定");
  if (!isDir) h += `<a class="act" href="${esc(rawURL(p))}?save" download>${icon("end")}<span>端末に保存</span></a>`;
  if (text) h += zoom;
  openSheet(short(p), h);
}
const actions = {
  search: () => openSearch(), paste: openPasted, find: openFind,
  sort: () => { setPref("sort", pref.sort === "new" ? "name" : "new"); show(); },
  grid: () => { setPref("grid", { ...pref.grid, [cur.key]: !cur.grid }); show(); },
  dots: () => { setPref("dots", !pref.dots); show(); },
  wrap: () => { setPref("wrap", !pref.wrap); $(".src")?.classList.toggle("wrap", pref.wrap); },
  source: () => go(location.pathname, { replace: true, source: !cur.route.source }),
  tail: () => cur.stream.tail(),
  full: () => open(cur.doc.view, "_blank", "noopener"),
  copy: () => copy(cur.key),
  share: () => { const url = location.origin + urlOf(cur.key); navigator.share ? navigator.share({ title: base(cur.key), url }).catch(() => {}) : copy(url); },
  pin: () => {
    const id = cur.key + (cur.doc?.k === "dir" ? "/" : ""), pins = store.get("pins", []);
    const on = !pins.includes(id); store.set("pins", on ? [...pins, id] : pins.filter((x) => x !== id)); toast(on ? "ホームに固定しました" : "ホームから外しました");
  },
  "zoom+": () => zoomBy(0.1), "zoom-": () => zoomBy(-0.1),
};
const zoomBy = (n) => { setPref("zoom", Math.min(2, Math.max(0.7, Math.round((pref.zoom + n) * 10) / 10))); $("#zv").textContent = Math.round(pref.zoom * 100) + "%"; };
async function copy(text) { try { await navigator.clipboard.writeText(text); toast("コピーしました"); } catch { toast("コピーできませんでした"); } }

// ---- ファイルの中の検索 ----
let hits = [], hitAt = -1;
function openFind() { find.hidden = false; const i = $("input", find); i.value = ""; i.focus(); $("output", find).textContent = ""; }
function closeFind() { if (find.hidden) return; find.hidden = true; hits = []; CSS.highlights?.clear(); }
function runFind() {
  const q = $("input", find).value.toLowerCase(); hits = []; hitAt = -1; CSS.highlights?.clear();
  if (q) {
    const w = document.createTreeWalker($(".md, .src, .sheetbox") || main, NodeFilter.SHOW_TEXT);
    // 色分けで語が分かれるので、行や段落ごとに文字をつないでから探す
    let block = null, nodes = [], text = "";
    const flush = () => {
      const low = text.toLowerCase();
      if (low.length === text.length) for (let at = low.indexOf(q); at >= 0 && hits.length < 2000; at = low.indexOf(q, at + q.length)) {
        const r = new Range(), pos = (o, end) => { for (const [n, s] of nodes) if (o < s + n.length || (end && o === s + n.length)) return [n, o - s]; };
        r.setStart(...pos(at)); r.setEnd(...pos(at + q.length, true)); hits.push(r);
      }
      nodes = []; text = "";
    };
    for (let n; (n = w.nextNode()); ) {
      const b = n.parentElement.closest(".l, p, li, td, th, h1, h2, h3, h4, h5, h6, pre, summary, div");
      if (b !== block) { flush(); block = b; }
      nodes.push([n, text.length]); text += n.data;
    }
    flush();
    CSS.highlights?.set("find", new Highlight(...hits));
  }
  stepFind(1);
}
function stepFind(d) {
  $("output", find).textContent = !$("input", find).value ? "" : hits.length ? "" : "0件";
  if (!hits.length) return;
  hitAt = (hitAt + d + hits.length) % hits.length;
  const r = hits[hitAt];
  CSS.highlights?.set("now", new Highlight(r));
  r.startContainer.parentElement.scrollIntoView({ block: "center", inline: "nearest" });
  $("output", find).textContent = `${hitAt + 1}/${hits.length}`;
}
$("input", find).addEventListener("input", () => { clearTimeout(typing); typing = setTimeout(runFind, 120); });
find.addEventListener("submit", (e) => { e.preventDefault(); hits.length ? stepFind(1) : runFind(); });
$("[data-d]", find).onclick = () => stepFind(-1);

// ---- 操作の受け口 ----
document.addEventListener("click", (e) => {
  const el = e.target.closest("a, button"); if (!el) return;
  if (el.matches("a[data-p]") && !e.ctrlKey && !e.metaKey && !e.shiftKey) {
    e.preventDefault();
    const url = el.getAttribute("href");
    closeDialogs();
    if (el.closest(".stage")) return;
    go(url);
  } else if (el.matches('a[href^="#"]')) {
    e.preventDefault(); document.getElementById(decodeURIComponent(el.getAttribute("href").slice(1)))?.scrollIntoView();
  } else if (el.dataset.act) {
    const a = el.dataset.act; if (!a.startsWith("zoom")) sheet.close(); actions[a]();
  } else if (el.dataset.toc) {
    sheet.close(); document.getElementById(el.dataset.toc)?.scrollIntoView();
  } else if ("copy" in el.dataset) copy($("code", el.parentElement).textContent);
  else if ("paste" in el.dataset) openPasted();
  else if ("close" in el.dataset) { el.closest("dialog")?.close(); if (el.closest("#find")) closeFind(); }
  else if (el.closest(".act")) sheet.close();
});
for (const d of [sheet, search]) d.addEventListener("click", (e) => e.target === d && d.close());
$("#b-up").onclick = () => { const p = cur.key; p === HOME || Object.keys(NAMES).includes(p) || p === "/tmp" ? go("/") : go(urlOf(dirname(p))); };
$("#b-pill").onclick = () => openSearch();
$("#b-more").onclick = openMenu;
$("#b-paste").onclick = openPasted;
$("#b-toc").onclick = () => openSheet("目次", cur.doc.toc.map((h) => `<button class="act toc" data-l="${h.l}" data-toc="${esc(h.id)}">${esc(h.t)}</button>`).join(""));
addEventListener("keydown", (e) => { if (e.key === "/" && !e.target.matches("input") && !search.open) { e.preventDefault(); openSearch(); } });

// 指が触れた時点で読み始め、離したときには届いているようにする
document.addEventListener("pointerdown", (e) => {
  const a = e.target.closest?.("a[data-p]");
  if (a) getDoc(a.dataset.p).catch(() => {});
}, { passive: true });

// 読み進めている間はバーを隠し、戻す方向に動かすと出す
let lastY = 0;
addEventListener("scroll", () => {
  const y = scrollY, d = y - lastY;
  if (Math.abs(d) < 8) return;
  lastY = y;
  if (visualViewport?.scale > 1.05) return;
  bar.classList.toggle("away", d > 0 && y > 80 && cur.key !== "home" && innerHeight + y < document.body.scrollHeight - 40);
}, { passive: true });

// ---- 起動 ----
applyPref();
navigator.serviceWorker?.register("/sw.js").catch(() => {});
if (location.pathname === "/share") {
  const q = new URLSearchParams(location.search);
  const text = (q.get("url") || q.get("text") || q.get("title") || "").trim().slice(0, 1000);
  await go("/", { replace: true });
  if (text) openText(text);
} else {
  history.replaceState({ id: "0-" + Date.now(), source: false, ...history.state }, "");
  show();
}
