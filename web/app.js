import { $, $$, asset, esc, base, dirname, urlOf, pathOf, rawURL, icon, store, toast, api, post, getDoc, native, isFile, localOf, why, away, AWAY, ja, lang, t } from "./util.js";
import { Track, Speed, spring, reduced, tick, FAST, BASE } from "./motion.js";
import { badge, busy } from "./shapes.js";
import { HOME, pref, setPref, applyPref, placeName, short, row, crumbs, endCrumbs, hero, home, setPhone, views, paintDoc, redrawCharts, listed, scriptRows, flash, colorOf, dye, night, isDark } from "./views.js";
import { SETTINGS, settings } from "./settings.js";
import { puller, card } from "./pull.js";
import { holder, lift } from "./hold.js";
import { act, openSheet, closeSheet, sheetOpen } from "./sheet.js";
import { ai, desk, isAI } from "./desk.js";
import { pinch } from "./pinch.js";

const deck = $("#deck"), shade = $("#shade"), bar = $("#bar"), search = $("#search"), find = $("#find"), results = $("#results");
const wait = (ms) => new Promise((r) => setTimeout(r, ms));

// ---- 画面の重なり。添字は履歴の深さで、前の画面は描いたまま下に残す ----
const stack = [];
let at = 0;
const top = () => stack[at];
const KEEP = 8;
// 深さごとの読んでいた位置。再読み込みや、Androidが裏の画面を片付けた後にも使う
let places = {}; try { places = JSON.parse(sessionStorage.places || "{}"); } catch { /* 壊れていれば先頭から */ }
const savePlaces = () => { const s = top(); if (!s) return; places[at] = s.el.scrollTop | 0; try { sessionStorage.places = JSON.stringify(places); } catch { /* 覚えないだけ */ } if (s.live) keepPlace(s); };

function routeOf(url, source = false) {
  const u = new URL(url, location.origin);
  if (u.pathname === "/settings") return { path: SETTINGS, line: 0, anchor: "", source: false };
  const talk = u.pathname.match(/^\/ai(?:\/([\w.:-]+))?$/); if (talk) return { path: ":ai" + (talk[1] ? ":" + talk[1] : ""), line: 0, anchor: "", source: false };
  const local = u.pathname.match(/^\/localhost(:\d+)(\/.*)?$/);
  if (local) return { path: local[1], rest: (local[2] || "/") + u.search + u.hash, line: 0, anchor: "", source: false };
  const { path, line } = pathOf(u.pathname), m = u.hash.match(/^#L(\d+)/);
  if (!path) return { path, line: 0, anchor: "", source: false };
  return { path, line: m ? +m[1] : line, anchor: !m && u.hash.length > 1 ? decodeURIComponent(u.hash.slice(1)) : "", source };
}

// 知らせの上で書いて送れなかった答えは、URLの # の後に付いて届く。書きかけとして残し、URLからは外す
function carried(url) {
  const u = new URL(url, location.origin), id = u.pathname.match(/^\/ai\/([\w.:-]+)$/)?.[1], q = new URLSearchParams(u.hash.slice(1));
  if (!id || !(q.has("say") || q.has("pick"))) return url;
  ai.carry(id, q.get("say") || "", q.getAll("pick")); return u.pathname;
}

class Screen {
  constructor(route, { kind = "", before = null, line = null, peek = false, into = null, ask = "" } = {}) {
    if (route.path && !isFile(route.path)) kind = route.path === SETTINGS ? "settings" : isAI(route.path) ? "ai" : "server";
    this.ask = ask; // 質問の案として開いたとき、その質問の番号
    this.line = line; this.peek = peek; // 前後のファイルの並びと、まだ隣から覗かせているだけか
    this.route = route; this.key = route.path; this.kind = kind; this.off = []; this.live = null; this.dead = false;
    this.el = document.createElement("section");
    this.el.className = "screen off"; this.el.tabIndex = -1; this.el.setAttribute("aria-label", nameOf(this) || t("トップ画面")); this.el.dataset.kind = kind;
    this.el.innerHTML = `<div class="body"></div><div class="foot"></div>`;
    this.body = this.el.firstChild;
    this.el.addEventListener("scroll", () => onScroll(this), { passive: true });
    this.el.classList.toggle("asked", !!ask); this.held = !!into; // 長押しの札の中に描いているか
    before ? deck.insertBefore(this.el, before) : (into || deck).append(this.el);
    if (!this.key) home.sketch(this);
    else if (kind === "settings") settings.draw(this);
    else if (kind === "server" || kind === "ai") this.body.innerHTML = "";
    else if (kind !== "image") { this.body.innerHTML = hero(this.key, undefined, /\.(md|markdown)$/i.test(this.key) && !route.source ? "" : undefined) + `<div class="fill b"></div>`; endCrumbs(this); }
  }
  async load(y = 0) {
    const quiet = this.failed || (!this.key && this.shown), slow = quiet || this.held || this.peek ? [] : [setTimeout(() => this.waits(1), 300), setTimeout(() => this.waits(2), 8000)];
    this.failed = false; clearTimeout(this.retry);
    try {
      if (this.kind === "settings") { this.loaded = true; this.lastY = this.el.scrollTop = y; return; }
      if (this.kind === "ai") { await ai.load(this); if (this.dead) return; this.loaded = true; this.lastY = this.el.scrollTop = y; if (this === top()) setBar(this, 0); return; }
      if (!this.key) { await home.load(this, ""); this.loaded = true; if (y) this.lastY = this.el.scrollTop = y; if (this === top() && this.live) home.resume(this); return; }
      const d = await (this.kind === "server" ? api("/api/server?port=" + this.key.slice(1)) : getDoc(this.key, this.route));
      if (this.dead) return;
      const late = !this.el.classList.contains("off");
      this.doc = d; this.kind = d.k;
      this.el.dataset.kind = d.k;
      await paintDoc(this, d);
      if (this.dead) return;
      this.loaded = true; this.told = ""; this.tries = 0;
      if (late && !reduced() && d.k !== "image") for (const el of this.body.children) if (!el.matches(".hero, .fill")) el.animate([{ opacity: 0 }, { opacity: 1 }], 140);
      if (this === top()) syncBar(this);
      if (d.k === "server") return;
      if (!this.held) lineUp(this);
      const { line, anchor } = this.route;
      if (y && y !== END) this.el.scrollTop = y;
      else if (line) gotoLine(this, line);
      else if (anchor) $("#" + CSS.escape(anchor), this.el)?.scrollIntoView();
      else if (y) { this.el.scrollTop = y; if (y === END) stay(this); }
      else if (!this.peek && !this.ask) this.resumeOffer();
      this.lastY = this.el.scrollTop; // 位置を戻しただけでバーを隠さない
      if (!this.peek) this.arrive();
      if (this.live) this.watch();
    } catch (e) {
      if (this.dead) return;
      console.error(e); this.fail(e);
    } finally { slow.forEach(clearTimeout); if (slow.length) this.waits(0); }
  }
  waits(n) { this.slow = n; syncBusy(); }
  fail(e) {
    if (!this.key && this.shown) return home.stale(this, true);
    const lost = away(e) || !("status" in e) && /import|fetch/i.test(e.message), gone = e.status === 404 && this.kind !== "server", off = e.status === 404 && !gone, out = gone || (e.status === 403 && !!this.key), far = e.status === 403 && (/設定になっていない/.test(e.message) || e.message.includes(t("madoで見せる設定になっていない場所です"))); // 見せる範囲の外では、上のフォルダも開けない
    this.failed = !gone;
    // つながらないだけなら、間を少しずつあけて自分で読み直す
    if (off || lost) this.later(off ? 2000 : Math.min(30000, 3000 * 2 ** (this.tries = (this.tries || 0) + 1) / 2));
    const say = why(e); if (this.told === say) return; this.told = say; this.drawn = false;
    // 見出しで起きたことを、本文で原因か次の手を言う
    const [head, text] = off ? [t("サーバーが止まっています"), t("PCで動かすと、自動で開きます。")] : gone ? [t("見つかりません"), t("移動したか、名前が変わったか、削除された可能性があります。")] : e.status === 403 ? [t("表示できません"), say] : lost ? [t("PCに接続できません"), t("{reason}つながると、自動で開きます。", { reason: e.status ? say : AWAY })] : [t("うまく表示できません"), say];
    this.body.innerHTML = (this.key ? (isFile(this.key) ? hero(this.key) : hero("", "", this.kind === "ai" ? t("AIから") : "localhost" + this.key)) : "") + `<div class="empty" role="alert"><h1>${head}</h1><p>${esc(text)}</p>
      <button class="btn">${far ? t("トップ画面へ") : out ? t("入っているフォルダを開く") : t("もう一度読み込む")}</button><div class="starts"></div></div>`;
    if (off) restart(this);
    this.body.classList.add("in");
    $(".btn", this.el).onclick = () => { if (far) return up(""); if (out && this.key) return up(); this.failed = false; this.told = ""; this.load(places[at]); };
  }
  // 予約は画面ごとに1つ。先に開けたら取り消し、画面が隠れている間は、次に見えたときまで待つ
  later(ms) {
    const go = () => { if (!this.live || !this.failed) return; document.visibilityState === "visible" ? this.load(places[at]) : document.addEventListener("visibilitychange", go, { once: true }); };
    clearTimeout(this.retry); this.retry = setTimeout(go, ms); this.whileLive(() => clearTimeout(this.retry));
  }
  // 開いた後にすること。隣から覗かせているうちは、履歴に残さない
  arrive() { if (this.doc && this.doc.k !== "dir") remember(this.doc); if (this.ask && this === top()) chip(this, t("この案にする"), () => decide(this), 0); }
  // 枠の中のHTMLが動いた。最後まで読んだら、次のファイルを出す
  heard(end = false) {
    this.stir = true; tell();
    if (end === !!this.ended) return;
    this.ended = end; const e = end && !this.ask && near(this, 1);
    if (e) this.offer(t("次は {name}", { name: base(e[0]) }), () => turn(1, "Y"), 6000);
  }
  touch({ k, x, y, edge }) { if (this !== top() || moving) return; k === "start" ? pull.start(this, x, y, edge) : k === "move" ? pull.move(x, y, edge) : pull.end(k === "end"); }
  renamed() { if (this !== top()) return; history.replaceState(history.state, "", "/localhost" + this.key + this.where); if (!moving) setBar(this, 0); }
  // 枠の中のHTMLが、自分の中で先へ進んでいるか
  get inner() { return this.deep > 0 && history.length > this.deep; }
  whileLive(f) { this.live ? this.live.push(f) : f(); }
  resume() {
    if (this.live) return;
    this.live = []; this.onResume?.();
    if (this.failed) this.later(0); // 離れている間は読み直さない。戻ってきたときに確かめる
    if (this.kind === "ai") { ai.refill(this); this.whileLive(desk.watch(() => this.loaded && ai.draw(this).then(() => this === top() && setBar(this, 0), () => {}))); return; }
    if (!this.key) home.resume(this); else if (this.doc) this.watch();
    if (this.ask) this.arrive();
  }
  pause() {
    if (!this.live) return;
    for (const f of this.live) f();
    this.live = null; this.onPause?.();
    keepPlace(this);
  }
  kill() { if (this.dead) return; this.pause(); this.dead = true; for (const f of this.off) f(); $("iframe", this.el) ? (this.el.classList.add("off"), setTimeout(() => this.el.remove(), 2500)) : this.el.remove(); } // ページが少し待ってから行う自動保存を、途中で切らない
  // 画像は中身の一覧を待たずに開くので、更新の見張りだけを後から始める
  async follow() {
    const p = this.key, d = await getDoc(p).catch((e) => (toast(why(e)), null));
    if (!d || this.dead || this.key !== p) return;
    this.doc = d; this.loaded = true; this.arrive();
    if (this.live) this.watch();
  }
  // 開いているファイルの更新を受け取る
  watch() {
    if (!isFile(this.key)) return;
    this.unwatch?.();
    let es, v = this.doc.v;
    const got = async ({ data }) => {
      if (data === v || !this.live) return;
      v = data;
      if (data === "gone") { const m = $(".meta", this.el); if (m) m.textContent = t("PCから削除されました。前に読んだ内容を表示しています"); return toast(t("このファイルは、PCから削除されました")); }
      const el = this.el, end = el.clientHeight + el.scrollTop > el.scrollHeight - 120;
      if (this.stream) { await this.stream.grown(); if (end) el.scrollTo({ top: el.scrollHeight, behavior: "smooth" }); return; }
      let d; try { d = await getDoc(this.key, { source: this.route.source, fresh: true }); } catch { return; }
      if (this.dead) return;
      const y = el.scrollTop, follow = end && d.k === "text" && y > 0;
      this.doc = d; this.updated = true;
      await paintDoc(this, d);
      this.updated = false;
      if (d.k !== "md") el.scrollTop = y;
      if (follow) el.scrollTo({ top: el.scrollHeight, behavior: "smooth" });
      if (this === top()) syncBar(this);
      pulse();
    };
    const open = () => { es?.close(); es = new EventSource(`/api/watch?p=${encodeURIComponent(this.key)}`); es.onmessage = got; const me = es; es.onerror = () => me.readyState === 2 && setTimeout(() => me === es && this.live && vis(), 4000); };
    const vis = () => (document.visibilityState === "visible" ? open() : es?.close());
    document.addEventListener("visibilitychange", vis);
    this.unwatch = () => { es?.close(); document.removeEventListener("visibilitychange", vis); };
    this.whileLive(() => this.unwatch());
    open();
  }
  // 途中まで読んだ文書を開き直したとき、続きへ移るボタンを出す
  resumeOffer() {
    const p = store.get("place", {})[this.key];
    if (p > 0.02 && this.el.scrollHeight > this.el.clientHeight * 2) { this.lead = true; this.offer(t("続きから読む"), () => glide(this, p * (this.el.scrollHeight - this.el.clientHeight)), 5000); }
  }
  offer(text, run, ms) { if (this === top() || this.live) chip(this, text, run, ms); }
}
function keepPlace(s) {
  if (!s.loaded || !["md", "code", "text", "pdf"].includes(s.kind) || s.stream) return;
  const all = store.get("place", {}), room = s.el.scrollHeight - s.el.clientHeight, p = room > s.el.clientHeight ? s.el.scrollTop / room : 0;
  delete all[s.key];
  if (p > 0.02 && p < 0.97) all[s.key] = +p.toFixed(4);
  store.set("place", Object.fromEntries(Object.entries(all).slice(-80)));
}
const END = 1e9; // いちばん下まで
// 文字や図が届くと文書は伸びる。落ち着くまでの間、触れられない限り、いちばん下に居続ける
function stay(s) {
  const until = performance.now() + 700; let held = false;
  s.el.addEventListener("pointerdown", () => (held = true), { once: true, passive: true });
  (function go() { if (held || s.dead || performance.now() > until) return; s.el.scrollTop = END; s.lastY = s.el.scrollTop; requestAnimationFrame(go); })();
}
function gotoLine(s, n) {
  const l = $(`.l[data-n="${n}"]`, s.el); if (!l) return;
  l.classList.add("hit"); l.scrollIntoView({ block: "center" });
  requestAnimationFrame(() => l.scrollIntoView({ block: "center" })); // 画面外を省いた分の高さのずれを直す
}

// ---- 画面の移り変わり ----
// under(一覧)と over(開いたもの)の間を 0〜1 で表す。開く途中で戻れば、その位置から閉じる
let moving = null;
// キーボードが出ている間は画面が低い。閉じた後の高さで動かす
let full = innerHeight, wide = innerWidth;
addEventListener("resize", () => { full = innerWidth === wide ? Math.max(full, innerHeight) : innerHeight; wide = innerWidth; writing(); });
// 画面の中の欄に書いている間は、移動のバーを引っ込め、欄と送るボタンをキーボードのすぐ上に並べる
function writing() {
  const a = document.activeElement, on = full - innerHeight > 150 && !!a?.matches("#deck textarea"); document.body.classList.toggle("typing", on);
  if (on) requestAnimationFrame(() => $('[data-act="send"]', top().el)?.scrollIntoView({ block: "nearest" }));
}
for (const n of ["focusin", "input"]) document.addEventListener(n, writing);
const seen = (r) => r.bottom > -40 && r.top < full + 40 && r.height > 0;
function blocksOf(el) { return $$(".b", el).map((b) => [b, b.getBoundingClientRect()]).filter(([, r]) => seen(r)); }

// 一覧の中から、path へ進む入り口(その項目か、それを含むフォルダ)を探す
function doorOf(el, path) {
  let best = null, len = -1;
  for (const a of $$(".b[data-p], .places a, .tiles a, .md .pic, .see", el)) {
    const p = a.dataset.p;
    if ((p === path || path.startsWith(p + "/")) && p.length > len) { best = a; len = p.length; }
  }
  return best;
}
// 窓が開く動き。押した行を境に、一覧の上側と下側が離れ、間から中身が出てくる
function splitParts(list, door, over) {
  const H = full, r = door?.getBoundingClientRect(), ok = r && seen(r);
  const a = ok ? Math.max(deck.getBoundingClientRect().top, r.top) : H * 0.42, b = ok ? Math.min(H, r.bottom) : H * 0.42;
  const down = a - (ok ? deck.getBoundingClientRect().top : 0); // 開くほうは、状態バーの下から数える
  const parts = blocksOf(list).map(([el, q]) =>
    q.bottom <= a + 1 ? [el, (x) => ({ transform: `translateY(${-a * x}px)` })]
      : q.top >= b - 1 ? [el, (x) => ({ transform: `translateY(${(H - b) * x}px)` })]
        : [el, (x) => ({ transform: `translateY(${-a * x}px)`, opacity: Math.max(0, 1 - x * 2.4) })]);
  parts.push([over, (x) => ({ transform: `translateY(${down * (1 - x)}px)` })], [shade, (x) => ({ opacity: 1 - x })]);
  return parts;
}
const slideParts = (under, over) => [
  [under, (x) => ({ transform: `translateX(${-24 * x}%)`, opacity: 1 - 0.45 * x })],
  [over, (x) => ({ transform: `translateX(${(1 - x) * 100}%)` })],
];
// 隣のファイルへ移る動き。引いたときは縦、下のバーを払ったときは横に、紙を送るように続けて動く
const turnParts = (under, over, axis, dir) => {
  const size = (axis === "Y" ? deck.clientHeight : innerWidth) + 16;
  return [[under, (x) => ({ transform: `translate${axis}(${-dir * x * size}px)` })], [over, (x) => ({ transform: `translate${axis}(${dir * (1 - x) * size}px)` })]];
};
function settle() { if (moving) { const m = moving; m.track.set(m.goal); m.finish(m.goal); } }
function pair(under, over, { door, list = under.el, x = 0, side, from, done } = {}) {
  settle(); scrub.hide();
  if (x === 1 && door === undefined && list === under.el && under.kind !== "image" && over.kind !== "image" && (!under.key || under.kind === "dir")) { // 続けて何枚か読んだ後は、戻る先の行が画面の外にある
    door = doorOf(list, over.key) || undefined;
    if (door) { under.el.classList.remove("off"); if (!seen(door.getBoundingClientRect())) door.scrollIntoView({ block: "center" }); }
  }
  under.el.classList.remove("off"); over.el.classList.remove("off");
  let type, parts, tile;
  if (over.kind === "image" && list === under.el) {
    tile = doorOf(under.el, over.key);
    if (tile && over.key !== tile.dataset.p) tile = null;
    if (tile && x && !seen(tile.getBoundingClientRect())) tile.scrollIntoView({ block: "center" });
  }
  if (side && !reduced()) { type = "turn"; parts = turnParts(under.el, over.el, ...side); }
  else if (reduced() || (over.kind === "image" && !over.photo)) { type = "fade"; parts = [[over.el, (v) => ({ opacity: v })]]; if (list !== under.el) { search.close(); list = under.el; } }
  else if (from) { type = "lift"; parts = [[over.el, lift(from)], [shade, (v) => ({ opacity: 0.5 * (1 - v) })]]; if (list !== under.el) { search.close(); list = under.el; } }
  else if (over.kind === "image") { type = "photo"; parts = over.photo.parts(tile); }
  else if (under.kind === "image" || over.kind === "settings") { type = "slide"; parts = slideParts(under.el, over.el); }
  else if (list !== under.el || !under.key || under.kind === "dir" || under.kind === "ai") { type = "split"; door ??= doorOf(list, over.key); parts = splitParts(list, door, over.el); }
  else { type = "slide"; parts = slideParts(under.el, over.el); }
  under.el.dataset.role = type + "-under"; over.el.dataset.role = type + "-over";
  if (type === "split") list.classList.add("apart");
  if (list !== under.el) under.el.classList.add("off");
  const track = new Track(parts, x);
  moving = {
    under, over, track, goal: x,
    async go(goal, opt) {
      this.goal = goal; delete (goal ? under : over).el.dataset.goal; (goal ? over : under).el.dataset.goal = ""; // 動いている間も、行き先の画面は触れる 
      if (await track.to(goal, opt)) this.finish(goal);
    },
    finish(goal) {
      if (moving !== this) return;
      moving = null;
      list.classList.remove("apart"); over.photo?.landed();
      delete under.el.dataset.role; delete over.el.dataset.role;
      track.clear("transform", "opacity", "clipPath");
      const shown = goal ? over : under; delete shown.el.dataset.goal;
      for (const s of new Set([...stack, under, over])) s?.el.classList.toggle("off", s !== shown);
      if (!goal && type === "split" && door?.isConnected) { flash(door, "back"); door.focus({ preventScroll: true }); } // どこから開いたかを示し、読み上げもそこから続ける
      done?.(goal);
    },
  };
  return moving;
}

const DOOR = { stiff: 300, damp: 0.86 };
export async function open(url, { door, list, kind = "", source = false, from, y = 0 } = {}) {
  const route = routeOf(url, source), prev = top();
  if (prev && route.path === prev.key && !source && !prev.route.source && isFile(route.path)) { // 同じ文書の中の移動
    history.replaceState(history.state, "", url);
    if (route.line) gotoLine(prev, route.line); else if (route.anchor) document.getElementById(route.anchor)?.scrollIntoView({ behavior: "smooth" });
    return;
  }
  settle(); closeFind();
  const line = door && (prev.kind === "ai" || door.matches(".row, .big:not(.page), .work")) ? lineOf(door.closest("#results") || prev.el) : null;
  prev.pause(); savePlaces();
  for (const s of stack.splice(at + 1)) s?.kill();
  const s = new Screen(route, { kind, line, ask: prev.kind === "ai" && door?.matches(".see") && desk.ask(ai.key(prev))?.ask ? ai.key(prev) : "" });
  stack[++at] = s; delete places[at];
  if (stack[at - KEEP]) { stack[at - KEEP].kill(); stack[at - KEEP] = null; }
  history.pushState({ i: at, source, line, ask: s.ask }, "", url);
  s.resume(); setBar(s, 1);
  const pic = kind === "image" && (await import(asset("gallery.js")).catch(() => null)); if (s.dead) return; if (pic) { pic.mount(s, { p: route.path }, door && $("img", door)); s.follow(); }
  const ready = pic ? Promise.resolve() : s.load(y);
  await Promise.race([ready, wait(from ? 250 : 60)]); // 届いていれば中身ごと開く。まだなら枠だけで開き始める
  from?.done();
  if (top() !== s) return;
  await pair(prev, s, { door, list, from, done: () => list && search.close() }).go(1, DOOR);
  if (top() !== s) return;
  if (s.kind === "server") setBar(s, 0); // 開く間に届いた題名を出す
  s.el.focus({ preventScroll: true });
}

// 深い画面から i 番目へ戻る
async function backTo(i) {
  const leaving = top();
  if (moving && moving.over === leaving && moving.under === stack[i]) {
    const m = moving; at = i; leave(leaving, i); m.go(0, { stiff: 380 }); return;
  }
  settle(); at = i;
  let s = stack[i], ready;
  if (!s) { s = stack[i] = new Screen(routeOf(location.href, history.state?.source), { before: leaving.el, line: history.state?.line, ask: history.state?.ask }); ready = s.load(places[i]); }
  leave(leaving, i);
  if (ready) await Promise.race([ready, wait(120)]);
  if (top() !== s) return leaving.kill();
  if (leaving.el.classList.contains("off")) { leaving.kill(); s.el.classList.remove("off"); return; } // 開く前に戻った
  pair(s, leaving, { x: 1, done: (g) => { if (!g) leaving.kill(); } }).go(0, { stiff: 380 });
}
function leave(s, i) {
  s.pause(); closeFind(); closeChip();
  const m = moving;
  if (m && m.over === s) { const f = m.finish; m.finish = function (g) { f.call(this, g); if (!g) s.kill(); }; }
  for (const x of stack.splice(i + 1)) if (x && x !== s) x.kill();
  setBar(stack[i], -1); stack[i].resume();
}

addEventListener("popstate", (e) => {
  hold.drop();
  if (search.open) search.close();
  if (sheetOpen()) closeSheet();
  if (!e.state) { // 同じ文書の中で、URLの # だけが変わった
    history.replaceState({ i: at }, ""); const r = routeOf(location.href);
    if (r.line) gotoLine(top(), r.line); else document.getElementById(r.anchor)?.scrollIntoView();
    return;
  }
  const i = e.state.i;
  if (i < at) backTo(i);
  else if (i > at) { // 進む
    settle(); savePlaces(); const prev = top(); prev.pause(); at = i;
    const s = (stack[i] = new Screen(routeOf(location.href, e.state.source), { line: e.state.line, ask: e.state.ask })); s.resume(); setBar(s, 1);
    Promise.race([s.load(places[i]), wait(120)]).then(() => top() === s && pair(prev, s).go(1, DOOR));
  }
});

// 履歴をたどって i 番目の画面へ。枠の中のHTMLが自分で進んだ分は数えない
function jump(i) {
  const nav = window.navigation, to = nav?.entries()[nav.currentEntry.index + i - at];
  to ? nav.traverseTo(to.key) : history.go(i - at);
}
// 上のフォルダへ。直前の画面がそれなら戻り、なければ外側から閉じるように現れる
async function up(to) {
  const s = top(); if (!s.key) return;
  if ((s.kind === "settings" || s.kind === "ai") && at > 0 && typeof to !== "string") return history.back();
  const parent = typeof to === "string" ? to : !isFile(s.key) || s.key === HOME || placeName(s.key) || s.key === "/tmp" || dirname(s.key) === s.key ? "" : dirname(s.key);
  for (let i = at - 1; i >= 0; i--) if (stack[i]?.key === parent) return jump(i);
  settle(); closeFind();
  const p = new Screen(routeOf(parent ? urlOf(parent) : "/"), { before: s.el });
  history.replaceState({ i: at }, "", parent ? urlOf(parent) : "/");
  s.pause(); stack[at] = p; p.resume(); setBar(p, -1);
  await Promise.race([p.load(), wait(p.shown ? 0 : 150)]);
  if (top() !== p) return s.kill();
  const d = doorOf(p.el, s.key); if (d && !seen(d.getBoundingClientRect())) d.scrollIntoView({ block: "center" });
  pair(p, s, { x: 1, done: () => s.kill() }).go(0, { stiff: 380 });
}
export function moved(s, p) { // 画像を払って隣へ移ったとき
  s.key = s.route.path = p; s.doc = null; s.unwatch?.();
  history.replaceState(history.state, "", urlOf(p)); setBar(s, 0); s.follow();
}
// 画像を下へ引いている間、後ろの一覧を見せる。返すのは、その画像の元の場所
export function behind(on) {
  const u = stack[at - 1]; if (!u || moving) return;
  u.el.classList.toggle("off", !on);
  const a = on && doorOf(u.el, top().key); if (!a || a.dataset.p !== top().key) return;
  if (!seen(a.getBoundingClientRect())) a.scrollIntoView({ block: "center" });
  return a;
}
export const goBack = () => (at > 0 ? history.back() : up());

// ---- 前後のファイル。開いた一覧に並んでいた順に移る。リンクから直接開いたときは、同じフォルダの順 ----
const READ = new Set(["md", "html", "code", "text", "table", "pdf", "video", "audio"]);
const lineOf = (el) => { const m = new Map(); for (const a of $$(".big:not(.page), .row, .work, .see", el)) if (READ.has(a.dataset.k)) m.set(a.dataset.p, a.dataset.k); return [...m]; };
function near(s, dir) {
  if (!s.line || s.inner) return; // 枠の中で先へ進んでいるときは、「戻る」の行き先がずれるので移らない
  const i = s.line.findIndex(([p]) => p === s.key);
  return i < 0 ? undefined : s.line[i + dir];
}
const cardOf = (s, dir) => { const e = near(s, dir); return e && card(e, dir, `${s.line.findIndex(([p]) => p === e[0]) + 1} / ${s.line.length}`, dirname(e[0]) === dirname(s.key) ? "" : short(dirname(e[0]))); };
// 文書の終わりに、次のファイルの札を置く。中身も先に取り寄せる
async function lineUp(s) {
  if (!READ.has(s.kind)) return;
  if (!s.line) {
    const d = await getDoc(dirname(s.key)).catch(() => null); if (!d || s.dead) return;
    s.line = listed(d).filter((e) => READ.has(e.k)).map((e) => [e.p, e.k]);
  }
  const e = near(s, 1), foot = $(".foot", s.el), on = !!e && !["html", "video", "audio"].includes(s.kind);
  s.sides?.(near(s, -1), e); // 再生の画面では、札の代わりに前後のボタンを使う
  s.el.classList.toggle("led", on);
  foot.innerHTML = on ? `<a class="next" href="${esc(urlOf(e[0]))}" data-p="${esc(e[0])}" data-k="${e[1]}">${cardOf(s, 1)}</a>` : "";
  if (e) setTimeout(() => s.dead || getDoc(e[0]).catch(() => {}), 400);
}
const beside = (s, e) => new Screen({ path: e[0], line: 0, anchor: "", source: false }, { line: s.line, peek: true, ask: s.ask });
// 履歴は増やさない。何枚読み進めても、「戻る」1回で一覧へ帰る
function take(s, n, dir) {
  s.pause(); closeFind(); closeChip();
  stack[at] = n; delete places[at]; n.peek = false;
  history.replaceState({ i: at, line: n.line, ask: n.ask }, "", urlOf(n.key));
  n.resume(); setBar(n, dir); n.arrive();
}
let turning = false;
async function turn(dir, axis = "X", shift = 0, v = 0) {
  const s = top(), e = near(s, dir); if (!e || turning) return;
  settle(); turning = true;
  const n = beside(s, e);
  await Promise.race([n.load(axis === "Y" && dir < 0 ? END : 0), wait(60)]);
  turning = false;
  if (top() !== s) return n.kill();
  const size = deck.clientHeight + 16, m = pair(s, n, { side: [axis, dir], x: shift / size, done: () => { s.kill(); if (n.loaded && !n.el.scrollTop) n.resumeOffer(); } });
  take(s, n, dir); tick();
  await m.go(1, { stiff: 260, damp: 1, v: v / size });
  if (top() === n) n.el.focus({ preventScroll: true });
}
const pull = puller({ near: cardOf, go: (dir, shift, v) => turn(dir, "Y", shift, v) });
{
  const edge = (s) => { const room = s.el.scrollHeight - s.el.clientHeight, y = s.el.scrollTop; return room < 2 ? 2 : y > room - 2 ? 1 : y < 1 ? -1 : 0; };
  let s = null;
  deck.addEventListener("touchstart", (e) => {
    if (s) { pull.end(false); s = null; }
    const t = e.touches[0], now = top();
    if (e.touches.length > 1 || moving || turning || !READ.has(now.kind) || now.kind === "html" || visualViewport?.scale > 1.05 || e.target.closest("video, audio, input")) return;
    s = now; pull.start(s, t.screenX, t.screenY, edge(s));
  }, { passive: true });
  deck.addEventListener("touchmove", (e) => { if (s) pull.move(e.touches[0].screenX, e.touches[0].screenY, edge(s)); }, { passive: true });
  for (const n of ["touchend", "touchcancel"]) deck.addEventListener(n, () => { if (s) pull.end(n === "touchend"); s = null; });
}
// 下のバーを横に払うと、読んでいる途中でも隣のファイルへ移る。画像では隣の画像へ移る
{
  const pod = $(".pod"); let g = null, used = false;
  pod.addEventListener("pointerdown", (e) => { used = false; const s = top(); g = e.isPrimary && !moving && !turning ? { s, x: e.clientX, y: e.clientY, on: false, dir: 0, speed: new Speed() } : null; });
  pod.addEventListener("pointermove", (e) => {
    if (!g) return;
    const dx = e.clientX - g.x; g.speed.add(e.clientX);
    if (!g.on) {
      if (Math.abs(dx) < 10) return;
      if (Math.abs(e.clientY - g.y) > Math.abs(dx) || !(g.s.kind === "image" || near(g.s, 1) || near(g.s, -1))) { g = null; return; }
      g.on = used = true; pod.setPointerCapture(e.pointerId); if (g.s.photo) g.s.photo.hold();
    }
    if (g.s.photo) return g.s.photo.slide(dx);
    const dir = dx < 0 ? 1 : -1;
    if (dir !== g.dir) {
      if (g.m) { moving = null; g.m.track.stop(); g.m.end(); g.m = null; }
      g.dir = dir; const next = near(g.s, dir);
      if (next) {
        const s = g.s, n = beside(s, next); n.load();
        g.n = n; g.m = pair(s, n, { side: ["X", dir], done: (goal) => (goal ? s : n).kill() });
        g.m.end = () => { g.m.track.clear("transform"); delete s.el.dataset.role; s.el.classList.remove("off"); n.kill(); };
      }
    }
    // 端では、少しだけ動いて行き止まりを伝える
    if (g.m) g.m.track.set(Math.min(1, Math.abs(dx) / innerWidth)); else pod.style.transform = `translateX(${dx * 0.12}px)`;
  });
  const up = (e) => {
    if (!g?.on) { g = null; return; }
    const { s, n, m, dir } = g, vx = g.speed.get(), ok = e.type === "pointerup"; g = null;
    if (s.photo) return s.photo.drop(vx);
    if (pod.style.transform) { pod.animate([{ transform: pod.style.transform }, { transform: "none" }], spring(FAST.stiff, FAST.damp)).finished.then((a) => a.cancel(), () => {}); pod.style.transform = ""; }
    if (!m) return;
    const x = m.track.value, v = (-dir * vx) / innerWidth;
    if (ok && (v > 0.8 || (x > 0.3 && v > -0.3))) { take(s, n, dir); tick(); m.go(1, { stiff: 300, damp: 1, v }).then(() => top() === n && n.loaded && n.resumeOffer()); } else m.go(0, { stiff: 420, damp: 1, v });
  };
  pod.addEventListener("pointerup", up); pod.addEventListener("pointercancel", up);
  pod.addEventListener("click", (e) => { if (used) { e.stopPropagation(); e.preventDefault(); used = false; } }, true);
}

// ---- 下のバー ----
const nameOf = (s) => (s.kind === "settings" ? t("設定") : s.kind === "ai" ? ai.name(s) : s.kind === "server" ? s.title || "localhost" + s.key : s.key ? base(s.key) : "");
let shownName = null;
// 待ち印は、いま見ている画面のもの。ほかの画面へ移れば消える
function syncBusy() { const n = top()?.slow; busy(!!n, n === 2 ? t("時間がかかっています。PCがスリープしているかもしれません") : ""); }
function setBar(s, dir) {
  syncBusy();
  if (fullOn && fullOn !== s) goFull(false);
  tell(); native?.send("here", location.pathname); bar.classList.toggle("home", !s.key);
  const path = s.key, name = nameOf(s), dot = isFile(path) ? name.lastIndexOf(".") : -1;
  bar.classList.remove("away", "read");
  $("#b-up").classList.toggle("none", !path);
  const more = $("#b-more"), ic = path && s.kind !== "ai" ? "dots" : "gear"; more.classList.toggle("none", s.kind === "settings");
  if (more.dataset.ic !== ic) {
    const first = !more.dataset.ic; more.dataset.ic = ic; more.innerHTML = icon(ic); more.setAttribute("aria-label", ic === "dots" ? t("メニュー") : t("設定"));
    if (!first && !reduced()) more.firstChild.animate([{ scale: 0.4, rotate: "-90deg" }, { scale: 1, rotate: "0deg" }], spring(FAST.stiff, FAST.damp));
  }
  $("#b-pill").setAttribute("aria-label", path ? t("{name}。押すと検索します", { name }) : t("検索"));
  const html = !path ? `<span class="hint">${t("ファイルを検索")}</span>` : dot > 0 ? `<span class="stem">${esc(name.slice(0, dot))}</span><span>${esc(name.slice(dot))}</span>` : `<span class="stem">${esc(name)}</span>`;
  document.title = path ? name : "mado";
  if (html !== shownName) {
    const old = $("#pill"), neu = old.cloneNode(); neu.innerHTML = html; shownName = html;
    old.removeAttribute("id"); old.after(neu);
    if (!dir || reduced()) old.remove();
    else {
      old.classList.add("ghost");
      old.animate([{ transform: "none", opacity: 1 }, { transform: `translateY(${-14 * dir}px)`, opacity: 0 }], { duration: 130, easing: "ease-out", fill: "both" }).finished.finally(() => old.remove());
      neu.animate([{ transform: `translateY(${16 * dir}px)`, opacity: 0 }, { transform: "none", opacity: 1 }], spring(420, 1));
    }
  }
  syncBar(s);
}
// 右下はいつもホーム。ホームでは、コピーしたパスを開くボタンになる。
// その画面でいちばん使う操作は、台の中に置く
const TOOLS = { toc: ["toc", t("目次")], find: ["search", t("この中を検索")], tail: ["end", t("末尾へ移動")] };
const toolOf = (s) => (s.stream ? "tail" : s.doc?.toc?.length > 1 ? "toc" : ["md", "code", "text", "table"].includes(s.kind) ? "find" : "");
const fab = $("#b-fab"), tool = $("#b-tool"), reading = $("#b-read");
function syncBar(s) {
  const actName = toolOf(s); if (actName !== (tool.dataset.act || "")) { tool.dataset.act = actName; tool.classList.toggle("none", !actName); if (actName) { tool.innerHTML = icon(TOOLS[actName][0]); tool.setAttribute("aria-label", TOOLS[actName][1]); } }
  const k = s.key ? "home" : "paste"; if (k === fab.dataset.act) return; if (fab.dataset.act && !s.key) swapped = performance.now(); // 戻り切ったときだけ。開いた直後の「戻る」は、間違いに気づいた操作
  const had = !!fab.dataset.act; fab.dataset.act = k; fab.innerHTML = icon(k); fab.setAttribute("aria-label", s.key ? t("トップ画面へ") : t("コピーしたパスを開く"));
  if (reduced()) return;
  had ? fab.firstChild.animate([{ scale: 0.4, rotate: "-90deg" }, { scale: 1, rotate: "0deg" }], spring(FAST.stiff, FAST.damp)) : fab.animate([{ scale: 0, opacity: 0 }, { scale: 1, opacity: 1 }], spring(FAST.stiff, FAST.damp));
}
// 入れ替わった直後の同じ場所は、前のボタンのつもりで押されている。続けて押した分は受けない
let swapped = -1e9;
bar.addEventListener("click", (e) => { if (performance.now() - swapped < 600 && (e.target.closest("#b-fab") || e.clientX < bar.getBoundingClientRect().left + 64)) { e.stopPropagation(); e.preventDefault(); } }, true);
const pulse = () => { bar.classList.remove("pulse"); void bar.offsetWidth; bar.classList.add("pulse"); };

// 読み進めている間はバーを隠し、戻す方向に動かすと出す
function onScroll(s) {
  if (s !== top() || moving || scrub.drag) return;
  if (s.kind === "ai" && !$("#chip").hidden) toSend(s);
  const y = s.el.scrollTop, d = y - (s.lastY ?? 0);
  if (s.lead && y > s.el.clientHeight / 2) { s.lead = false; if ($("#chip").textContent === t("続きから読む")) closeChip(); } // 自分で読み進めたら、誘いは引っ込める
  if (Math.abs(d) < 8) return;
  s.lastY = y; scrub.show(s);
  if (visualViewport?.scale > 1.05 || !find.hidden) return;
  const room = s.el.scrollHeight - s.el.clientHeight; reading.style.setProperty("--read", Math.min(1, y / room).toFixed(3));
  bar.classList.toggle("read", s.kind === "md" && s.doc?.toc?.length > 1); // 文書では目次のボタンだけを残す
  bar.classList.toggle("away", d > 0 && y > 80 && !!s.key && s.el.clientHeight + y < s.el.scrollHeight - 40);
  section(s);
}

// 読んでいる章が変わったら、目次のボタンから見出しを伸ばして知らせる
const sec = $("#sec"); let secT;
function section(s) {
  if (s.kind !== "md" || !(s.doc?.toc?.length > 1)) return;
  if (s.tocOf !== s.doc) { s.tocOf = s.doc; s.heads = s.doc.toc.map((h) => [h.t, $("#" + CSS.escape(h.id), s.el)]).filter(([, el]) => el); }
  const line = deck.getBoundingClientRect().top + deck.clientHeight * 0.3; let a = 0, b = s.heads.length;
  while (a < b) { const m = (a + b) >> 1; s.heads[m][1].getBoundingClientRect().top <= line ? (a = m + 1) : (b = m); }
  const was = s.sec; s.sec = a - 1;
  if (was === undefined || was === s.sec || a < 1 || !bar.classList.contains("away")) return;
  const t = $("span", sec), on = sec.classList.contains("on"); t.textContent = s.heads[a - 1][0];
  if (on && !reduced()) t.animate([{ opacity: 0, transform: `translateY(${s.sec > was ? 12 : -12}px)` }, { opacity: 1, transform: "none" }], spring(420, 1));
  sec.classList.add("on"); clearTimeout(secT); secT = setTimeout(() => sec.classList.remove("on"), 1500);
}

// 画面1枚分より遠くへ移ったとき、元の場所へ戻る札を出す
function wayBack(s, y, to = s.el.scrollTop) {
  const c = $("#chip"), again = s.back !== undefined && !c.hidden && c.textContent === t("元の場所へ"); // 続けて動かしたときは、最初の場所を覚えておく
  if (!again) s.back = y;
  if (Math.abs(to - s.back) > s.el.clientHeight) s.offer(t("元の場所へ"), () => glide(s, s.back), 6000);
}
// 遠いときは、手前まで一気に移ってから最後だけ動かす。どちらへ動いたかは分かり、待たせない
function glide(s, y) {
  const e = s.el, d = y - e.scrollTop, near = e.clientHeight * 0.6;
  if (Math.abs(d) > e.clientHeight * 1.5) e.scrollTop = y - Math.sign(d) * near;
  e.scrollTo({ top: y, behavior: reduced() ? "auto" : "smooth" });
}

// ---- 長い文書を一気に動かすつまみ ----
const track = () => deck.clientHeight - 280; // つまみが動ける長さ。画面の上下の端は空ける
const scrub = {
  el: $("#scrub"), tip: $("#scrub output"), s: null, drag: false,
  show(s) {
    if (this.drag) return;
    const room = s.el.scrollHeight - s.el.clientHeight;
    if (room < s.el.clientHeight * 3 || s.kind === "html" || s.kind === "image") return this.hide();
    this.s = s; this.room = room;
    this.place(s.el.scrollTop / room);
    this.el.classList.add("on"); clearTimeout(this.t); this.t = setTimeout(() => this.hide(), 1100);
  },
  hide() { if (!this.drag) this.el.classList.remove("on"); },
  place(f) { this.el.style.transform = `translateY(${Math.min(1, Math.max(0, f)) * track() + 80}px)`; },
  label(f) {
    const { s } = this, y = f * this.room;
    if (s.kind === "md" && s.doc.toc) return this.heads.findLast((h) => h.y <= y + 80)?.t || base(s.key);
    if (s.kind === "dir") { const e = s.files[Math.round(f * (s.files.length - 1))]; return e ? (pref.sort === "new" ? new Date(e.t).toLocaleDateString(lang, { month: ja ? "long" : "short", day: "numeric" }) : base(e.p).slice(0, 18)) : ""; }
    if (s.kind === "pdf") return $(".count", s.el)?.textContent || "";
    if (s.doc?.lines) return t("{line}行", { line: Math.max(1, Math.round(f * s.doc.lines)) });
    return Math.round(f * 100) + "%";
  },
};
scrub.el.addEventListener("pointerdown", (e) => {
  e.preventDefault(); scrub.el.setPointerCapture(e.pointerId); scrub.drag = true; clearTimeout(scrub.t);
  const s = scrub.s; scrub.from = s.el.scrollTop; const r = scrub.el.getBoundingClientRect(); scrub.grip = e.clientY - r.top; scrub.room = s.el.scrollHeight - s.el.clientHeight; scrub.last = "";
  if (s.kind === "md") { const y0 = s.el.scrollTop; scrub.heads = (s.doc.toc || []).map((h) => ({ t: h.t, y: (document.getElementById(h.id)?.getBoundingClientRect().top ?? 0) + y0 })); }
  scrub.el.classList.add("drag"); bar.classList.remove("away"); tick();
});
scrub.el.addEventListener("pointermove", (e) => {
  if (!scrub.drag) return;
  const f = Math.min(1, Math.max(0, (e.clientY - deck.getBoundingClientRect().top - scrub.grip - 80) / track()));
  scrub.place(f); scrub.s.el.scrollTop = f * scrub.room;
  const t = scrub.label(f);
  if (t !== scrub.last) { if (scrub.last && (scrub.s.kind === "md" || scrub.s.kind === "pdf")) tick(); scrub.tip.textContent = scrub.last = t; }
});
for (const n of ["pointerup", "pointercancel"]) scrub.el.addEventListener(n, () => { if (scrub.drag) wayBack(scrub.s, scrub.from); scrub.drag = false; scrub.el.classList.remove("drag"); scrub.t = setTimeout(() => scrub.hide(), 900); });

// ---- 画面の下に短い間だけ出る、次の一手のボタン ----
let chipT;
function chip(s, text, run, ms) {
  const c = $("#chip"); c.textContent = text; c.hidden = false; c.classList.remove("out");
  if (!reduced()) c.animate([{ transform: "translate(-50%, 24px) scale(.94)", opacity: 0 }, { transform: "translate(-50%, 0)", opacity: 1 }], spring(FAST.stiff, FAST.damp));
  c.onclick = () => { tick(); closeChip(); if (!s.dead) run(); };
  clearTimeout(chipT); if (ms) chipT = setTimeout(closeChip, ms); c.classList.toggle("pin", !ms);
}
function closeChip() { clearTimeout(chipT); const c = $("#chip"); if (!c.hidden) { c.classList.add("out"); chipT = setTimeout(() => (c.hidden = true), 160); } }

// 案を選んだ後、「AIに送る」がまだ見えていなければ、そこへ移るボタンを出す
function toSend(s) {
  const b = $('[data-act="send"]', s.el); if (!b || b.disabled || b.getBoundingClientRect().bottom < innerHeight - 88) return closeChip();
  if ($("#chip").hidden || $("#chip").matches(".out")) chip(s, t("確かめて送る"), () => b.scrollIntoView({ block: "center", behavior: "smooth" }), 0);
}

// ---- 検索 ----
const seenFiles = () => store.get("seen", []);
const kindFor = (d) => (d.k === "code" && /\.(md|markdown)$/i.test(d.p) ? "md" : d.k === "code" && /\.html?$/i.test(d.p) ? "html" : d.k);
export function remember(d) { store.set("seen", [{ p: d.p, k: kindFor(d), t: d.t, s: d.s }, ...seenFiles().filter((e) => e.p !== d.p)].slice(0, 30)); }

function openSearch(text = "") {
  if (!search.open) { search.showModal(); results.innerHTML = ""; if (!reduced()) search.animate([{ opacity: 0 }, { opacity: 1 }], { duration: 120 }); }
  const q = $("#q"); q.value = text; q.focus();
  return runSearch();
}
async function closeSearch() {
  if (!search.open) return;
  if (!reduced()) await search.animate([{ opacity: 1 }, { opacity: 0 }], { duration: 110, fill: "forwards" }).finished;
  search.close(); for (const a of search.getAnimations()) a.cancel();
}
search.addEventListener("cancel", (e) => { if (e.cancelable) { e.preventDefault(); closeSearch(); } });
search.addEventListener("close", () => top().el.focus({ preventScroll: true })); // 閉じた後のボタンに枠線を残さない
let searchSeq = 0, exact = null;
const group = (name, rows) => `<h2 class="b">${name}</h2><div class="list">${rows.join("")}</div>`;
function putResults(html, enter) {
  results.innerHTML = html + `<div class="fill b"></div>`; results.scrollTop = 0;
  if (enter && !reduced()) $$(".row", results).slice(0, 10).forEach((el, i) => el.animate([{ opacity: 0, transform: "translateY(14px)" }, { opacity: 1, transform: "none" }], { ...spring(420, 1), delay: i * 16, fill: "backwards" }));
}
// 何も入力していないときは、次に開きそうなものを並べる
const recentRows = (here) => { const seen = seenFiles().filter((e) => e.p !== here).slice(0, 12); return seen.length ? group(t("最近開いたファイル"), seen.map((e) => row(e, { where: true }))) : ""; };
async function suggest(n) {
  const s = top(), here = isFile(s.key) && s.kind !== "dir" ? s.key : "";
  const past = recentRows(here);
  const d = here ? await Promise.race([getDoc(dirname(here)).catch(() => null), wait(400)]) : null;
  if (n !== searchSeq) return;
  const near = d ? d.ls.filter((e) => e.k !== "dir" && e.p !== here && base(e.p)[0] !== ".").sort((a, b) => b.t - a.t).slice(0, 8) : [];
  const fresh = near.length || past ? [] : (store.get("home", {}).made || []).slice(0, 8); // まだ何も開いていないとき
  putResults((near.length ? group(t("同じフォルダ"), near.map((e) => row(e))) : "") + past + (fresh.length ? group(t("新しいファイル"), fresh.map((e) => row(e, { where: true }))) : "") + (near.length || past ? "" : `<p class="lead-in b">${t("ファイル名とフォルダ名で探せます。空白で区切ると絞り込めます。例: mado readme")}</p>`), true);
}
async function runSearch() {
  const text = $("#q").value.trim(), n = ++searchSeq;
  exact = null;
  if (!text) return suggest(n);
  let r; const find = (q) => api(`/api/search?q=${encodeURIComponent(q)}${isFile(top().key) ? "&at=" + encodeURIComponent(top().key) : ""}`), half = text.normalize("NFKC"); // 全角で打たれた英数字は、見つからなければ半角で引き直す
  const slow = setTimeout(() => n === searchSeq && putResults(`<div class="empty b" role="status"><p>${t("探しています")}</p></div>`), 500);
  try { r = await find(text); if (half !== text && !r.exact && !r.server && !r.groups.length) r = await find(half); } catch (e) { if (n === searchSeq) putResults(`<div class="empty b" role="alert"><h1>${away(e) ? t("PCに接続できません") : t("検索できません")}</h1><p>${esc(e.status === 0 ? AWAY : why(e))}</p></div>`); return; } finally { clearTimeout(slow); }
  if (n !== searchSeq) return;
  exact = r.exact ? urlOf(r.exact.p, r.line) : r.server || null;
  if (r.server) return putResults(group(t("PCで動いているサーバー"), [`<a class="row b" href="${esc(r.server)}" data-p="${r.server.match(/:\d+/)[0]}" data-k="server">${badge("server")}<span><b>${esc(r.server.slice(1))}</b><small>${t("この画面で開く")}</small></span></a>`]));
  const terms = half.toLowerCase().split(/[\s/]+/).filter(Boolean);
  putResults((r.exact ? group(t("このパスのファイル"), [row(r.exact, { where: true }).replace(/href="[^"]*"/, `href="${esc(exact)}"`)]) : "") +
    (r.groups.map((g, i) => bundle(g, terms, i ? 3 : 5)).join("") ||
      (r.exact ? "" : `<div class="empty b"><h1>${t("見つかりません")}</h1><p>${t("ファイル名とフォルダ名から探しています。名前の一部だけでも見つかります。")}</p></div>${recentRows()}`)));
}
// プロジェクト1つ分の結果。名前を押すとそのフォルダを開く。多いときは先頭だけを出し、残りは押したときに足す
const folded = {};
function bundle(g, terms, n) {
  const { p } = g, under = dirname(p), rows = g.ls.map((e) => row(e, { within: p, terms })), good = Math.max(1, g.ls.filter((e) => e.k !== "other").length);
  const rest = rows.length > Math.min(n, good) + 1 ? rows.splice(Math.min(n, good)) : [];
  folded[p] = rest;
  return `<h2 class="b proj"><a href="${esc(urlOf(p))}" data-p="${esc(p)}" data-k="dir"><b>${esc(placeName(p) || base(p))}</b>${placeName(under) || under === HOME ? "" : `<small>${esc(short(under))}</small>`}</a></h2>
    <div class="list">${rows.join("")}${rest.length ? `<button class="more b" data-more="${esc(p)}">${g.n > g.ls.length ? t("ほか{n}件 (全部で{all}件)", { n: rest.length, all: g.n }) : t("ほか{n}件", { n: rest.length })}</button>` : ""}</div>`;
}
function unfoldRows(el) {
  const list = el.parentNode, rest = folded[el.dataset.more]; tick();
  el.outerHTML = rest.join("");
  if (!reduced()) [...list.children].slice(-rest.length).slice(0, 10).forEach((r, i) => r.animate([{ opacity: 0, transform: "translateY(-10px)" }, { opacity: 1, transform: "none" }], { ...spring(420, 1), delay: i * 16, fill: "backwards" }));
}
async function openPasted() {
  let text = "";
  try { text = (await (native ? native.ask("clipboard") : navigator.clipboard.readText())).trim(); } catch { toast(t("クリップボードを読めません。検索欄に貼り付けてください")); openSearch(); return; }
  if (!text) return toast(t("クリップボードは空です"));
  openText(text.slice(0, 1000));
}
// openText は、パスならそのまま開き、違えば検索結果を出す
async function openText(text) {
  const r = await api(`/api/search?q=${encodeURIComponent(text)}`).catch((e) => (toast(why(e)), null));
  if (!r) return;
  if (r.server || r.exact) { await closeSearch(); open(r.server || urlOf(r.exact.p, r.line)); } else openSearch(text);
}
let typing;
$("#q").addEventListener("input", () => { clearTimeout(typing); typing = setTimeout(runSearch, 60); });
$("#search form").addEventListener("submit", async (e) => {
  e.preventDefault(); clearTimeout(typing); await runSearch();
  const el = $(".row", results), url = exact || el?.getAttribute("href");
  if (url && el && $("#q").value.trim()) enterFrom(el, url);
});
// 検索結果も一覧と同じように割れて開く
function enterFrom(el, url) {
  $("#q").blur();
  const same = routeOf(url).path === top().key;
  if (same || el.dataset.k === "image") { closeSearch(); open(url, { kind: el.dataset.k === "image" ? "image" : "" }); return; }
  open(url, { door: el, list: search });
}

// ---- メニュー ----
// どのファイルにも使う操作
function quick(p, k) {
  const dir = k === "dir", pinned = store.get("pins", []).includes(p + (dir ? "/" : ""));
  return `<div class="quick">${act("copy", "copy", t("パスを<wbr>コピー")) + act("share", "share", t("共有")) + act("pin", "pin", pinned ? t("固定中") : t("固定")).replace('class="act"', `class="act${pinned ? " on" : ""}"`)}${dir ? "" : `<a class="act" href="${esc(rawURL(p))}?save" download>${icon("save")}<span>${t("保存")}</span></a>`}</div>`;
}
const errRow = (s) => (s.errs?.length ? act("errs", "warn", t("ページのエラー"), t("{errs}件", { errs: s.errs.length })) : "");
function openMenu() {
  if (top().kind === "server") return serverMenu(top()); if (top().kind === "ai") return open("/settings");
  const s = top(), p = s.key, d = s.doc || { k: s.kind };
  const zoom = `<div class="zoom">${icon("size")}<span>${t("文字の大きさ")}</span><button data-act="zoom-" aria-label="${t("小さく")}">−</button><em id="zv">${Math.round(pref.zoom * 100)}%</em><button data-act="zoom+" aria-label="${t("大きく")}">+</button></div>`;
  const rows = (h) => (h ? `<div class="group">${h}</div>` : "");
  target = { p, k: d.k };
  const isDir = d.k === "dir", text = ["md", "code", "text", "table"].includes(d.k);
  let h = "";
  const twin = [[-1, "prev", t("前の画像"), t("前のファイル")], [1, "next", t("次の画像"), t("次のファイル")]].map(([dir, id, img, file]) => { const e = s.photo ? s.photo.near(dir) : near(s, dir)?.[0]; return e ? `<button class="act" data-act="${id}">${icon(id)}<span><small>${s.photo ? img : file}</small>${esc(base(e))}</span></button>` : ""; }).join("");
  if (isDir) h += act("sort", "sort", t("並び順"), pref.sort === "new" ? t("新しい順") : t("名前順")) + (s.files?.some((e) => e.k === "image") ? act("grid", "grid", t("画像の並べ方"), s.grid ? t("タイル") : t("リスト")) : "") + act("dots", "eye", t("隠しファイル"), pref.dots ? t("表示") : t("非表示"));
  else {
    if (text && toolOf(s) !== "find") h += act("find", "search", t("この中を検索"));
    if (/\.(md|markdown|html?|csv|tsv)$/i.test(p)) h += act("source", "code", s.route.source ? t("整形して表示") : t("整形せずに表示"));
    if (d.k === "code" && !s.stream) h += act("wrap", "wrap", t("長い行の折り返し"), pref.fold ? t("あり") : t("なし"));
    if (d.view) h += act("wide", "wide", t("PCの幅で表示"), s.wide ? t("オン") : t("オフ")) + errRow(s) + act("reload", "reload", t("再読み込み"));
  }
  // フォルダの道筋もここに置き、画面の上まで指を伸ばさなくても移れるようにする
  openSheet(placeName(p) || base(p), crumbs(p, false) + quick(p, d.k) + rows(h + (text ? zoom : "")) + (twin ? `<div class="twin">${twin}</div>` : ""), badge(d.k), true); const c = $("#sheet .crumbs"); if (c) c.scrollLeft = c.scrollWidth;
}
function serverMenu(s) {
  target = { p: "", k: "server" };
  const d = s.doc, quick = act("copylocal", "copy", t("URLを<wbr>コピー")) + act("sharelocal", "share", t("共有")) + act("reload", "reload", t("再読み込み"));
  openSheet(nameOf(s), `<div class="quick">${quick}</div><div class="group"><div class="act plain">${icon("server")}<span>localhost${s.key}${esc(s.where || "")}</span></div>` +
    (d ? act("wide", "wide", t("PCの幅で表示"), s.wide ? t("オン") : t("オフ")) + errRow(s) + (d.own ? act("stop", "stop", t("サーバーを止める"), esc(d.own)) : "") + `<a class="act" href="${esc(urlOf(d.dir))}" data-p="${esc(d.dir)}" data-k="dir">${icon("dir")}<span>${t("入っているフォルダを開く")}</span><em>${esc(base(d.dir))}</em></a>` : "") + "</div>", badge("server"), true);
}
let target = { p: "", k: "" };
const beyond = (d) => (top().photo ? top().photo.step(d) : turn(d));
const redraw = () => { const s = top(); views.dir(s, s.doc); };
const actions = {
  search: () => openSearch(), paste: openPasted, find: openFind, settings: () => native.send("settings"), links: () => native.send("links"), prefs: () => open("/settings"),
  sort: () => { setPref("sort", pref.sort === "new" ? "name" : "new"); redraw(); },
  grid: () => { setPref("grid", { ...pref.grid, [top().key]: !top().grid }); redraw(); },
  dots: () => { setPref("dots", !pref.dots); redraw(); },
  wrap: () => { // 読んでいた行を動かさない
    const s = top(), y = deck.getBoundingClientRect().top + 8, l = $$(".l", s.el).find((l) => l.getBoundingClientRect().bottom > y), was = l?.getBoundingClientRect().top;
    setPref("fold", !pref.fold); $(".src", s.el)?.classList.toggle("wrap", pref.fold);
    if (l && s.el.scrollTop > 8) s.el.scrollTop += l.getBoundingClientRect().top - was;
  },
  toc: openToc,
  source: () => (top().route.source ? history.back() : open(urlOf(top().key), { source: true })),
  tail: () => top().stream.tail(),
  scripts: () => { const d = top().doc; target = { p: d.p, k: "dir" }; openSheet(t("動かせる命令"), `<div class="list">${scriptRows(d.p, d.scripts)}</div>`, badge("start")); },
  full: () => goFull(!fullOn), home: () => up(""),
  wide: () => { const s = top(); s.setWide(!s.wide); tick(); }, errs: () => errSheet(top()),
  copyerrs: () => { const s = top(); copy(errText(s)); }, clearerrs: () => { const s = top(); s.errs = []; s.showErrs(); },
  stop: async () => { const s = top(), d = s.doc; try { await post("/api/run", { dir: d.dir, name: d.own, stop: true }); toast(t("止めました")); s.load(); } catch (e) { toast(why(e)); } },
  send: () => ai.send(top()), redo: () => ai.redo(top()), copyanswer: () => copy(ai.answer(top()), null, t("答えをコピーしました")), carry: () => (copy(ai.answer(top())), native.send("aiapp")), aiapp: () => native.send("aiapp"), chooseai: () => native.send("aiapp", "choose"), news: () => native.send("news", "ask"),
  next: () => beyond(1), prev: () => beyond(-1),
  reload: () => { const s = top(); s.errs = []; s.showErrs?.(); s.frame ? (s.frame.src = s.doc.at + s.where) : s.load(); },
  copylocal: () => copy("http://localhost" + top().key + (top().where || ""), null, t("URLをコピーしました")), sharelocal: () => shareURL(location.href, nameOf(top())),
  folder: () => { if (search.open) search.close(); open(urlOf(dirname(target.p))); },
  copy: () => copy(target.p, null, t("パスをコピーしました")),
  share: () => shareURL(location.origin + urlOf(target.p), base(target.p)),
  pin: () => {
    const id = target.p + (target.k === "dir" ? "/" : ""), pins = store.get("pins", []), on = !pins.includes(id);
    store.set("pins", on ? [...pins, id] : pins.filter((x) => x !== id)); tick("firm"); toast(on ? t("トップ画面に固定しました") : t("トップ画面から外しました"));
    if (!top().key) home.load(top(), "").catch(() => {});
  },
  "zoom+": () => zoomBy(0.1), "zoom-": () => zoomBy(-0.1),
};
const shareURL = (url, title) => { if (native) native.send("share", url); else navigator.share ? navigator.share({ title, url }).catch(() => {}) : copy(url); };
const zoomBy = (n) => { setPref("zoom", Math.min(2, Math.max(0.7, Math.round((pref.zoom + n) * 10) / 10))); $("#zv").textContent = Math.round(pref.zoom * 100) + "%"; tick(); };
async function copy(text, el, msg = t("コピーしました")) {
  try { native ? native.send("copy", text) : await navigator.clipboard.writeText(text); } catch { return toast(t("コピーできませんでした")); }
  tick();
  if (!el) return toast(msg);
  el.innerHTML = icon("check"); el.classList.add("ok"); // 押したボタン自身が印に変わる
  setTimeout(() => { el.innerHTML = icon("copy"); el.classList.remove("ok"); }, 1400);
}

// ---- ファイルの中の検索 ----
let hits = [], hitAt = -1;
function openFind() { closeChip(); find.hidden = false; tell(); bar.classList.remove("away"); const i = $("input", find); i.value = ""; i.focus(); $("output", find).textContent = ""; }
function closeFind() { if (find.hidden) return; find.hidden = true; tell(); hits = []; CSS.highlights?.clear(); }
function runFind() {
  const q = $("input", find).value.toLowerCase(), rootEl = top().el; hits = []; hitAt = -1; CSS.highlights?.clear();
  if (q) {
    const w = document.createTreeWalker($(".md, .src, .sheetbox", rootEl) || rootEl, NodeFilter.SHOW_TEXT);
    // 色分けで語が分かれるので、行や段落ごとに文字をつないでから探す
    let block = null, nodes = [], text = "";
    const flush = () => {
      const low = text.toLowerCase();
      if (low.length === text.length) for (let i = low.indexOf(q); i >= 0 && hits.length < 2000; i = low.indexOf(q, i + q.length)) {
        const r = new Range(), pos = (o, end) => { for (const [n, s] of nodes) if (o < s + n.length || (end && o === s + n.length)) return [n, o - s]; };
        r.setStart(...pos(i)); r.setEnd(...pos(i + q.length, true)); hits.push(r);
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
  $("output", find).textContent = !$("input", find).value ? "" : hits.length ? "" : t("0件");
  if (!hits.length) return;
  hitAt = (hitAt + d + hits.length) % hits.length;
  const r = hits[hitAt], host = r.startContainer.parentElement;
  host.closest(".code.long")?.classList.remove("long"); const fold = host.closest("details"); if (fold) fold.open = true;
  CSS.highlights?.set("now", new Highlight(r));
  r.startContainer.parentElement.scrollIntoView({ block: "center", inline: "nearest" });
  $("output", find).textContent = `${hitAt + 1}/${hits.length}`;
}
$("input", find).addEventListener("input", () => { clearTimeout(typing); typing = setTimeout(runFind, 120); });
find.addEventListener("submit", (e) => { e.preventDefault(); hits.length ? stepFind(1) : runFind(); });
$("[data-d]", find).onclick = () => stepFind(-1);

// ---- 全画面。開き直さずに広げるので、ページの状態も再生も途切れない ----
let fullOn = null;
function goFull(on) {
  const s = top(); if (!!fullOn === on) return;
  const wide = on && s.turnWide?.(); fullOn = on ? s : null; document.body.classList.toggle("full", on);
  if (native) native.send("full", on ? (wide ? "wide" : "on") : "");
  else if (on) document.documentElement.requestFullscreen?.().then(() => wide && screen.orientation.lock?.("landscape")).catch(() => {});
  else if (document.fullscreenElement) document.exitFullscreen().catch(() => {});
  for (const b of $$('[data-act="full"]')) { b.innerHTML = icon(on ? "unfull" : "full"); b.setAttribute("aria-label", on ? t("全画面を終える") : t("全画面")); }
  const x = $("#b-exit"); x.hidden = !on || s.kind === "video"; x.classList.remove("dim"); if (on) setTimeout(() => x.classList.add("dim"), 1800);
  s.fit?.(); tell(); tick();
}
document.addEventListener("fullscreenchange", () => !document.fullscreenElement && !native && fullOn && goFull(false));

// ---- ページのエラー ----
const KIND = { error: t("エラー"), log: "console.error", net: t("通信"), load: t("読み込み") };
const errText = (s) => `${t("{url} をスマホ(幅{w}px)で開いたときのエラー", { url: s.kind === "server" ? "http://localhost" + s.key + (s.where || "") : s.key, w: String(s.wide ? 1280 : innerWidth) })}\n\n` + s.errs.map((e) => `- [${KIND[e.kind] || e.kind}] ${e.text}${e.at ? `\n  ${e.at}` : ""}${e.n > 1 ? `\n  ${t("({n}回)", { n: e.n })}` : ""}`).join("\n");
function errSheet(s) {
  target = { p: "", k: "" };
  openSheet(t("ページのエラー"), s.errs?.length ? `<div class="errs">${s.errs.map((e) => `<div><small>${KIND[e.kind] || ""}${e.n > 1 ? ` · ${t("{n}回", { n: e.n })}` : ""}</small><pre>${esc(e.text)}${e.at ? "\n" + esc(e.at) : ""}</pre></div>`).join("")}</div><div class="duo"><button class="btn" data-act="copyerrs">${icon("copy")}${t("まとめてコピー")}</button><button class="btn soft" data-act="clearerrs">${t("消す")}</button></div>` : `<div class="empty"><p>${t("開いてから今まで、エラーは出ていません。")}</p></div>`, badge("warn"));
}

// ---- 開発サーバーを動かす・止める ----
async function run(dir, name, on) {
  closeSheet();
  if (on) { try { await post("/api/run", { dir, name, stop: true }); toast(t("{name} を止めました", { name })); } catch (e) { toast(why(e)); } const s = top(); s.doc = await getDoc(dir, { fresh: true }).catch(() => s.doc); if (s.kind === "dir") views.dir(s, s.doc); return; }
  busy(true); const here = top();
  try {
    let r = await post("/api/run", { dir, name });
    for (let i = 0; i < 40 && r.on && !r.port && here === top(); i++) { await wait(700); r = await api(`/api/run?dir=${encodeURIComponent(dir)}&name=${encodeURIComponent(name)}`); }
    if (here !== top()) return;
    if (r.port) { here.failed = false; here.kind === "server" && here.key === ":" + r.port ? await here.load() : await open("/localhost:" + r.port); }
    else openSheet(r.on ? t("{name} は動いています", { name }) : t("{name} は終わりました", { name }), `<div class="errs plain"><div><small>${r.on ? t("画面はまだありません") : t("最後の出力")}</small><pre>${esc(r.log || t("出力はありません"))}</pre></div></div>`, badge("server"));
  } catch (e) { toast(why(e)); } finally { busy(false); }
}
async function restart(s) {
  const r = await api("/api/run?port=" + s.key.slice(1)).catch(() => null), box = $(".starts", s.el); if (!r?.scripts?.length || !box || s.dead) return;
  box.innerHTML = `<p>${esc(t("{name} で動かす命令", { name: base(r.dir) }))}</p>` + scriptRows(r.dir, r.scripts.slice(0, 4));
}
// 案を開いて見て、これに決めたとき。質問の画面へ戻り、選んだ状態にする
function decide(s) {
  const p = s.key, i = stack.findLastIndex((x) => x && x.kind === "ai" && ai.key(x) === s.ask);
  if (i >= 0 && i < at) { ai.choose(stack[i], p); jump(i); } else open("/ai/" + s.ask).then(() => ai.choose(top(), p));
}

// ---- 操作の受け口 ----
const IN = ".list, .places, .tiles, .lead, .pic, .tips, .ais, .choices, .works";
const putAway = () => (hold.on ? hold.shut() : closeSheet());
document.addEventListener("click", (e) => {
  const el = e.target.closest("a, button, [data-grow]"); if (!el) return;
  if (el.matches("a[data-p]") && !e.ctrlKey && !e.metaKey && !e.shiftKey) {
    e.preventDefault();
    const url = el.getAttribute("href"), p = el.dataset.p;
    if (el.matches(".next")) return turn(1, "Y");
    if (el.closest("#sheet")) { closeSheet(); if (p !== top().key) target.p === top().key ? up(p) : open(url); return; }
    if (search.contains(el)) return enterFrom(el, url);
    if (el.closest(".crumbs")) { // 通ってきたフォルダなら、そこまで閉じる
      if (p === top().key) return;
      return up(p);
    }
    const inList = el.closest(IN);
    open(url, { door: inList ? el : null, kind: el.dataset.k === "image" ? "image" : "" });
  } else if (el.matches(".footnote-ref")) { // 脚注は、読んでいる場所を離れずに下から見せる
    e.preventDefault(); const li = document.getElementById(decodeURIComponent(el.getAttribute("href").slice(1))); if (!li) return;
    const c = li.cloneNode(true); for (const x of $$(".footnote-backref", c)) x.remove(); openSheet(t("脚注 {n}", { n: el.textContent }), `<div class="md foot">${c.innerHTML}</div>`);
  } else if (el.matches('a[href^="#"]')) {
    e.preventDefault(); document.getElementById(decodeURIComponent(el.getAttribute("href").slice(1)))?.scrollIntoView({ behavior: "smooth" });
  } else if (el.target === "_blank" && el.origin === location.origin && pathOf(el.pathname).path && !e.ctrlKey && !e.metaKey) { // 文書に貼られたmadoのリンク
    e.preventDefault(); open(el.pathname + el.hash);
  } else if (el.dataset.run) run(el.dataset.dir, el.dataset.run, el.dataset.on === "true");
  else if (el.dataset.pick != null) { ai.pick(top(), el); toSend(top()); }
  else if (el.dataset.copytext) copy(el.dataset.copytext);
  else if (el.dataset.g != null) { tick(); home.pick(top(), el.dataset.g); }
  else if (el.dataset.set) settings.press(top(), el);
  else if (el.dataset.act) { const a = el.dataset.act; const shut = a.startsWith("zoom") || putAway(); ["search", "find", "paste"].includes(a) ? shut.then(actions[a]) : actions[a](); }
  else if (el.dataset.toc) { closeSheet(); const h = document.getElementById(el.dataset.toc), s = top(); if (!h) return;
    const y = s.el.scrollTop, to = y + h.getBoundingClientRect().top - deck.getBoundingClientRect().top - 24; glide(s, to); flash(h); wayBack(s, y, to);
  }
  else if ("copy" in el.dataset) copy($("code", el.closest(".code")).textContent, el);
  else if ("wrap" in el.dataset) { // 罫線の図だけは、その図の中で切り替える
    const own = el.closest(".code"), art = "art" in own.dataset, on = el.getAttribute("aria-pressed") !== "true", y = el.getBoundingClientRect().top; tick();
    if (!art) setPref("fold", on);
    for (const x of art ? [own] : $$(".code:not([data-art])", top().el)) { $("pre", x).classList.toggle("wrap", on); $("[data-wrap]", x).setAttribute("aria-pressed", on); }
    top().el.scrollTop += el.getBoundingClientRect().top - y;
  }
  else if ("all" in el.dataset) unfold(el.closest(".code"));
  else if (el.dataset.more) unfoldRows(el);
  else if ("cards" in el.dataset) { setPref("cards", !pref.cards); tick(); const y = el.getBoundingClientRect().top; for (const x of $$(".tbl.wide", top().el)) { x.classList.toggle("cards", pref.cards); $("[data-cards]", x).setAttribute("aria-pressed", pref.cards); } top().el.scrollTop += el.getBoundingClientRect().top - y; }
  else if ("grow" in el.dataset) { const src = $(".sc > svg", el.closest(".chart")); import(asset("zoom.js")).then((m) => m.show(src)); }
  else if ("shut" in el.dataset) { const t = el.closest("[data-tip]"); store.set("shut", [...store.get("shut", []), t.dataset.tip]); tick(); t.remove(); }
  else if ("paste" in el.dataset) openPasted();
  else if ("close" in el.dataset) el.closest("#find") ? closeFind() : el.closest("#zoom") ? $("#zoom").close() : closeSearch();
  else if (el.closest(".act")) putAway();
});
// 見た目の画像を作れなかったときは、画像なしの札にする
document.addEventListener("error", (e) => { const el = e.target; if (el.matches?.(".work img, .see img")) el.remove(); else if (el.matches?.('.row[data-k="video"] img')) el.outerHTML = badge("video"); }, true); // 絵を作れなかったもの
// 長押しで、行き先をのぞき見る。右クリックでは、最初から残して出す
const hold = holder({
  show(el, box) {
    const url = el.getAttribute("href"), p = el.dataset.p;
    if (el.dataset.k === "image") { box.innerHTML = `<img src="${esc(rawURL(p))}" alt="">`; return () => {}; }
    const s = new Screen(routeOf(url), { peek: true, into: box }); s.el.classList.remove("off"); s.load();
    return () => s.kill();
  },
  menu(el) {
    const { p, k = "" } = el.dataset; target = { p, k };
    return quick(p, k) + `<div class="group"><button class="act" data-held>${icon("open")}<span>${t("開く")}</span></button>${k === "dir" ? "" : act("folder", "dir", t("入っているフォルダを開く"), esc(placeName(dirname(p)) || base(dirname(p))))}</div>`;
  },
  go(el, from, y) {
    const url = el.getAttribute("href"), door = el.closest(IN) ? el : null, list = search.open ? search : undefined;
    if (el.dataset.k === "image" || routeOf(url).path === top().key) { from.done(); if (list) search.close(); return open(url, { door: list ? null : door, kind: el.dataset.k === "image" ? "image" : "" }); }
    open(url, { door, list, from, y });
  },
  changed: () => tell(),
});
let finger = false;
document.addEventListener("touchstart", (e) => { finger = e.touches.length === 1; }, { passive: true });
for (const n of ["touchend", "touchcancel"]) document.addEventListener(n, () => { finger = false; }, { passive: true });
document.addEventListener("contextmenu", (e) => {
  const el = e.target.closest?.("a[data-p]"); if (!el || !isFile(el.dataset.p) || el.closest(".crumbs, #sheet, #hold") || e.shiftKey) return;
  e.preventDefault(); if (moving || turning) return;
  tick("firm"); hold.open(el, { x: e.clientX, y: e.clientY, held: finger });
});
$("#b-up").onclick = () => up();
$("#b-pill").onclick = () => openSearch();
$("#b-more").onclick = () => (top().key ? openMenu() : open("/settings"));
// 畳んだコードを、続きが伸びるように開く
function unfold(el) {
  const pre = $("pre", el), h = pre.offsetHeight; el.classList.remove("long"); tick();
  if (!reduced()) pre.animate([{ height: h + "px" }, { height: Math.min(pre.offsetHeight, h + innerHeight) + "px" }], spring(BASE.stiff, 1)).finished.then((a) => a.cancel());
}
function openToc() {
  const s = top(), heads = s.doc.toc, y = [...heads].reverse().find((h) => (document.getElementById(h.id)?.getBoundingClientRect().top ?? 1e9) < 120)?.id;
  openSheet(t("目次"), `<div class="group">` + heads.map((h) => `<button class="act toc${h.id === y ? " now" : ""}" data-l="${h.l}" data-toc="${esc(h.id)}">${esc(h.t)}</button>`).join("") + "</div>");
  $(".now", $("#sheet"))?.scrollIntoView({ block: "center" });
}
addEventListener("keydown", (e) => {
  if (e.target.matches("input, textarea") || hold.on || search.open || sheetOpen()) return;
  if (e.key === "/") { e.preventDefault(); openSearch(); }
  if (e.key === "Escape" || e.key === "Backspace") goBack();
});
// 指が触れた時点で読み始め、離したときには届いているようにする
document.addEventListener("pointerdown", (e) => {
  const a = e.target.closest?.("a[data-p]");
  if (a && a.dataset.k !== "image" && isFile(a.dataset.p)) getDoc(a.dataset.p).catch(() => {});
}, { passive: true });
addEventListener("pagehide", savePlaces);
document.addEventListener("visibilitychange", () => document.visibilityState === "hidden" && savePlaces());

// ---- Androidアプリとの受け渡し。「戻る」のスワイプ量に合わせて、画面を指に付いて閉じる ----
const zoom = $("#zoom");
let entry = -1, told;
// 端末の壁紙から作られた色。受け取った階調を、CSSの同じ名前に流し込む
let tones = store.get("tones", null);
function paint() {
  const st = document.documentElement.style;
  for (const k in tones || {}) pref.dyn === false ? st.removeProperty("--" + k) : st.setProperty("--" + k, tones[k]);
  for (const m of $$("meta[name=theme-color]")) { m.removeAttribute("media"); m.content = colorOf("page"); }
}
// 明暗や配色が変わったとき。図は描いた時点の色を持っているので、描き直す
function restyle() {
  applyPref(); paint();
  for (const s of stack) if (s) dye(s.el);
}
night.addEventListener("change", () => pref.theme || restyle());
settings.changed = (k, el) => {
  if (k === "theme" && native) native.send("theme", pref.theme);
  if (k !== "theme" && k !== "dyn") { applyPref(); stack.forEach((s) => s?.kind === "dir" && s.doc && views.dir(s, s.doc)); for (const x of $$(".src")) if (!x.querySelector("[data-body]")) x.classList.toggle("wrap", pref.fold); return; }
  if (reduced() || !document.startViewTransition || (k === "theme" && settings.was === isDark())) return restyle();
  // 押した場所から、新しい色が円く広がる
  const r = el.getBoundingClientRect(), x = r.left + r.width / 2, y = r.top + r.height / 2, far = Math.hypot(Math.max(x, innerWidth - x), Math.max(y, innerHeight - y));
  document.startViewTransition(restyle).ready.then(() => document.documentElement.animate({ clipPath: [`circle(0 at ${x}px ${y}px)`, `circle(${far}px at ${x}px ${y}px)`] }, { ...spring(120, 1), pseudoElement: "::view-transition-new(root)" })).catch(() => {});
};
const edges = (t, b) => { const st = document.documentElement.style; st.setProperty("--st", t + "px"); st.setProperty("--sb", b + "px"); };
// 「戻る」をこの画面で受けるかを伝える。受けないときは、端末の標準の動きに任せる
function tell() {
  if (!native) return;
  const mine = hold.on || sheetOpen() || search.open || zoom.open || !find.hidden || !!fullOn || (at > 0 && at !== entry) || top().inner;
  if (mine !== told) native.send("back", String((told = mine)));
}
for (const d of [search, $("#sheet"), zoom]) d.addEventListener("toggle", tell);
document.addEventListener("visibilitychange", () => { if (document.visibilityState === "hidden") { entry = -1; tell(); } });
addEventListener("online", () => mado.online());
window.mado = {
  text: (t) => openText(t),
  back() { if (fullOn) goFull(false); else if (hold.on) hold.shut(); else if (zoom.open) zoom.close(); else if (sheetOpen()) closeSheet(); else if (search.open) closeSearch(); else if (!find.hidden) closeFind(); else if (at > 0) history.back(); else if (top().inner) this.backInside(top()); },
  // 最初の画面では、枠の中がもう戻れないことを、動きがないことで知る。次の「戻る」はアプリを閉じる
  backInside(s) { s.stir = false; history.back(); setTimeout(() => { if (!s.stir && !s.dead) { s.deep = history.length; tell(); } }, 500); },
  // ほかのアプリのリンクから開いた画面では、「戻る」で元のアプリへ帰る
  link(url) { hold.drop(); if (search.open) search.close(); if (sheetOpen()) closeSheet(); const u = carried(url), s = top(); if (u !== url && s.key === routeOf(u).path) return ai.refill(s); open(u); entry = at; tell(); },
  // つながり直したとき。失敗していた画面を読み直し、見張りを始め直す
  online() { redrawCharts(); const s = top(); if (s.failed) s.load(places[at]); else if (!s.key) home.load(s).catch(() => {}); else if (s.doc && s.live) s.watch(); desk.again(); },
  tones(t) { if (JSON.stringify(t) === JSON.stringify(tones)) return; store.set("tones", (tones = t)); paint(); },
  app(v, links, own) { setPhone(v, links, own); for (const s of stack) if (s && !s.key) home.sketch(s); else if (s?.kind === "settings") settings.draw(s); },
  phone(p) { setPhone(...setPhone.last, p); for (const s of stack) if (s?.kind === "settings") settings.draw(s); else if (s && !s.key) home.sketch(s); }, // 通知とAIアプリの設定
  insets(t, b) { store.set("insets", [t, b]); edges(t, b); },
  canPeel: () => !fullOn && !hold.on && !zoom.open && !sheetOpen() && !search.open && find.hidden && at > 0 && !!stack[at - 1] && !top().inner, // 枠の中のHTMLが進んだ分は、先に枠の中で戻る
  peelStart() { if (!this.canPeel() || moving) return; const o = top(), u = stack[at - 1]; pair(u, o, { x: 1, done: (g) => { if (!g && o !== top()) o.kill(); } }); this.peel = moving; },
  peelMove(p) { if (this.peel && this.peel === moving) moving.track.set(1 - 0.32 * p); },
  peelCancel() { if (this.peel === moving) moving?.go(1); this.peel = null; },
  peelCommit() {
    const m = this.peel, i = at; this.peel = null; this.back();
    if (m) setTimeout(() => m === moving && at === i && m.go(1), 500); // 枠の中だけが戻ったときは、画面を元の位置へ直す
  },
};

// ---- 起動 ----
if (!ja) {
  for (const el of $$("[aria-label]")) el.setAttribute("aria-label", t(el.getAttribute("aria-label")));
  for (const el of $$("[placeholder]")) el.setAttribute("placeholder", t(el.getAttribute("placeholder")));
}
applyPref(); paint(); pinch(deck, () => top());
if (native) { edges(...store.get("insets", [0, 0])); native.send("ready"); native.send("theme", pref.theme); setTimeout(() => setPhone() || mado.app(0, true), 3000); } // 1.0.5 までのアプリは版を知らせてこない
navigator.serviceWorker?.register("/sw.js").catch(() => {});
{
  let shared = "";
  if (location.pathname === "/share") {
    const q = new URLSearchParams(location.search);
    shared = (q.get("url") || q.get("text") || q.get("title") || "").trim().slice(0, 1000);
    history.replaceState({ i: 0 }, "", "/");
  }
  if (carried(location.href) !== location.href) history.replaceState(history.state, "", location.pathname);
  if (!history.state) places = {}; // 同じタブで新しく開いた
  at = history.state?.i ?? 0;
  history.replaceState({ ...history.state, i: at }, "");
  history.scrollRestoration = "manual";
  const s = (stack[at] = new Screen(routeOf(location.href, history.state.source), { line: history.state.line, ask: history.state.ask }));
  s.el.classList.remove("off"); s.resume(); setBar(s, 0);
  s.load(places[at]);
  if (shared) openText(shared);
}
