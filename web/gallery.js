import { $, rawURL, thumbURL, getDoc, dirname, base, byName, t } from "./util.js";
import { Track, Speed, reduced, tick } from "./motion.js";
import { moved, goBack, behind } from "./app.js";

// 画像の全画面表示。一覧の小さな絵がそのまま大きくなり、下へ払うと元の位置へ戻る。
const GAP = 16, SNAP = { stiff: 420, damp: 1 };
const mix = (a, b, x) => a + (b - a) * x;

export function mount(s, d, thumb) {
  if (s.photo) return s.photo.refresh(d.v);
  s.kind = s.el.dataset.kind = "image";
  s.body.innerHTML = `<div class="veil"></div><div class="stage"><div class="rail"></div></div><div class="count" hidden></div>`;
  const stage = $(".stage", s.el), rail = $(".rail", s.el), veil = $(".veil", s.el), count = $(".count", s.el), bar = $("#bar");
  const v0 = thumb?.currentSrc && new URL(thumb.currentSrc).searchParams.get("v");
  let list = [{ p: d.p, v: d.v || v0 || "" }], at = 0;
  const deck = $("#deck"); // 状態バーの分だけ、画面の上端は下がる
  let W = innerWidth, H = deck.clientHeight, T = deck.getBoundingClientRect().top;
  const room = () => (bar.classList.contains("away") ? H : bar.offsetTop - T - 8);

  // ---- 1枚分の枠。小さな絵をすぐ出し、本物が読めたら差し替える ----
  const boxes = new Map();
  function make(i, from) {
    const e = list[i], fig = document.createElement("figure"), box = document.createElement("div");
    box.className = "box"; fig.append(box); rail.append(fig);
    const b = { fig, box, w: 0, h: 0, exact: false };
    const lo = new Image(); lo.className = "lo"; lo.alt = ""; lo.draggable = false; box.append(lo);
    lo.onload = () => { if (!b.exact) size(b, lo.naturalWidth, lo.naturalHeight, false); };
    lo.onerror = () => { lo.remove(); if (b.bad) b.bad(); };
    if (from?.naturalWidth) size(b, from.naturalWidth, from.naturalHeight, false);
    lo.src = from?.currentSrc || thumbURL({ p: e.p, t: parseInt(e.v || "0", 36) || 0 });
    boxes.set(e.p, b);
    return b;
  }
  function full(b, e) {
    if (b.hi) return b.done;
    const hi = (b.hi = new Image()); hi.className = "hi"; hi.alt = base(e.p); hi.draggable = false; hi.decoding = "async"; hi.src = rawURL(e.p, e.v);
    const early = setInterval(() => hi.naturalWidth && (clearInterval(early), b.exact || size(b, hi.naturalWidth, hi.naturalHeight, true)), 30);
    return (b.done = hi.decode().then(() => {
      size(b, hi.naturalWidth || W, hi.naturalHeight || W, true);
      b.box.append(hi);
      if (!reduced() && b.box.firstChild !== hi) hi.animate([{ opacity: 0 }, { opacity: 1 }], 120);
    }, () => {
      // 小さな絵と本物のどちらが先に失敗しても、白いままにしない
      b.bad = async () => { b.bad = null; const up = await fetch(rawURL(e.p), { method: "HEAD" }).then((r) => r.ok, () => false); b.fig.innerHTML = `<p class="note" role="alert">${up ? t("この画像は壊れているか、対応していない形式です。メニューの「保存」から、別のアプリで開けます。") : t("PCに接続できないため、画像を読み込めません。")}</p>`; };
      const lo = $(".lo", b.box); if (!lo || (lo.complete && !lo.naturalWidth)) b.bad();
    }).finally(() => clearInterval(early)));
  }
  // 小さな絵は短い辺が360pxで止まる。それより小さければ元の画像も小さいので、引き伸ばさない
  function size(b, w, h, exact) {
    b.w = w; b.h = h; b.exact = exact; b.big = !exact && (Math.min(w, h) >= 355 || Math.max(w, h) >= 1190); fit(b);
  }
  function fit(b) {
    if (!b.w) return;
    const A = room(), k = Math.min(W / b.w, A / b.h, b.big ? Infinity : 1);
    b.bw = b.w * k; b.bh = b.h * k;
    b.box.style.cssText += `;width:${b.bw}px;height:${b.bh}px;left:${(W - b.bw) / 2}px;top:${(A - b.bh) / 2}px`;
  }
  const cur = () => boxes.get(list[at].p);

  // ---- 横の並び。値は「何枚目か」で、指でも慣性でも同じ値を動かす ----
  const lane = new Track([[rail, (x) => ({ transform: `translateX(${-x * (W + GAP)}px)` })]], 0);
  function place() {
    const want = [at, at + 1, at - 1].filter((i) => list[i]);
    for (const [p, b] of boxes) if (!want.some((i) => list[i].p === p)) { b.fig.remove(); boxes.delete(p); }
    for (const i of want) { const b = boxes.get(list[i].p) || make(i); b.fig.style.transform = `translateX(${i * (W + GAP)}px)`; }
    count.hidden = list.length < 2; count.textContent = `${at + 1} / ${list.length}`;
    const here = at;
    full(cur(), list[at]).then(() => { if (here === at && !s.dead) for (const i of want.slice(1)) full(boxes.get(list[i].p), list[i]); });
  }
  function step(n, v = 0) {
    const to = Math.min(list.length - 1, Math.max(0, at + n));
    if (to !== at) { shape({ x: 0, y: 0, z: 1, o: 1 }); at = to; moved(s, list[at].p); place(); tick(); }
    lane.to(at, { ...SNAP, v });
  }

  // ---- 表示中の1枚の位置と倍率。o は背景の濃さ ----
  let st = { x: 0, y: 0, z: 1, o: 1 }, run = null;
  const css = (q) => `translate(${q.x}px, ${q.y}px) scale(${q.z})`;
  function shape(q) { run?.track.stop(); run = null; st = { ...st, ...q }; const b = cur()?.box; if (b) b.style.transform = css(st); veil.style.opacity = st.o; }
  const at01 = (r, x) => ({ x: mix(r.a.x, r.b.x, x), y: mix(r.a.y, r.b.y, x), z: mix(r.a.z, r.b.z, x), o: mix(r.a.o, r.b.o, x) });
  function hold() { if (run) shape(at01(run, run.track.value)); }
  async function ease(q, opt = SNAP) {
    hold();
    const r = { a: { ...st }, b: { ...st, ...q } };
    r.track = new Track([[cur().box, (x) => ({ transform: css(at01(r, x)) })], [veil, (x) => ({ opacity: at01(r, x).o })]], 0);
    run = r;
    if (await r.track.to(1, opt) && run === r) { shape(r.b); return true; }
  }
  const clamp = (q) => {
    const b = cur(), mx = Math.max(0, (b.bw * q.z - W) / 2), my = Math.max(0, (b.bh * q.z - room()) / 2);
    return { ...q, x: Math.min(mx, Math.max(-mx, q.x)), y: Math.min(my, Math.max(-my, q.y)) };
  };
  // 指の下にある点を動かさずに拡大する
  const zoomed = (z, cx, cy) => { const px = cx - W / 2, py = cy - room() / 2; return { x: px - ((px - st.x) * z) / st.z, y: py - ((py - st.y) * z) / st.z, z }; };

  // ---- 開く・閉じる動き。一覧の絵の四角と、画面いっぱいの四角の間を結ぶ ----
  let hole = null; // 一覧側の元の絵。大きく見せている間は隠す
  const lift = (tile) => { if (hole) hole.style.visibility = ""; hole = (tile && $("img", tile)) || null; if (hole) hole.style.visibility = "hidden"; };
  s.photo = {
    near: (d) => list[at + d]?.p, step,
    // 下のバーを横に払ったとき
    hold() { lane.set(lane.value); },
    slide(dx) { let x = at - dx / (W * 0.7); const last = list.length - 1; if (x < 0) x *= 0.3; if (x > last) x = last + (x - last) * 0.3; lane.set(x); },
    drop(vx) { const off = lane.value - at; step(Math.abs(vx) > 350 ? (vx < 0 ? 1 : -1) : Math.round(off * 1.6), -vx / W); },
    parts(tile) {
      hold();
      const b = cur(), end = { ...st }, img = tile && $("img", tile), t = img?.getBoundingClientRect();
      if (!t?.width || !b.bw) return [[veil, (x) => ({ opacity: end.o * x })], [b.box, (x) => ({ transform: `translate(${end.x}px, ${mix(48, end.y, x)}px) scale(${end.z * mix(0.92, 1, x)})`, opacity: x })]];
      lift(tile);
      const k = Math.max(t.width / b.bw, t.height / b.bh), r = parseFloat(getComputedStyle(img).borderRadius) || 0;
      const from = { x: t.left + t.width / 2 - W / 2, y: t.top - T + t.height / 2 - room() / 2 }, cx = (b.bw - t.width / k) / 2, cy = (b.bh - t.height / k) / 2;
      return [[b.box, (x) => ({
        transform: `translate(${mix(from.x, end.x, x)}px, ${mix(from.y, end.y, x)}px) scale(${mix(k, end.z, x)})`,
        clipPath: `inset(${Math.max(0, cy * (1 - x))}px ${Math.max(0, cx * (1 - x))}px round ${Math.max(0, (r / k) * (1 - x))}px)`,
      })], [veil, (x) => ({ opacity: Math.max(0, end.o * x) })]];
    },
    landed() { lift(null); st = { x: 0, y: 0, z: 1, o: 1 }; },
    refresh(v) { // PC側で描き直されたとき
      const e = list[at], old = cur(); if (!v || v === e.v) return;
      e.v = v; old.hi?.remove(); old.hi = null; full(old, e);
    },
  };

  // ---- 指の操作 ----
  const pts = new Map();
  let g = null, lastTap = 0, tapTimer;
  const mid = () => { const [a, b] = [...pts.values()]; return b ? { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2, d: Math.hypot(a.x - b.x, a.y - b.y) } : { ...a, d: 0 }; };
  const begin = () => { hold(); const m = mid(); g = { mode: pts.size > 1 ? "pinch" : g ? "pan" : "", m, st: { ...st }, lane: lane.value, sx: new Speed(), sy: new Speed(), far: false }; };
  stage.addEventListener("pointerdown", (e) => {
    stage.setPointerCapture(e.pointerId); pts.set(e.pointerId, { x: e.clientX, y: e.clientY - T });
    if (pts.size === 1) { g = null; lane.set(lane.value); }
    if (pts.size < 3) begin();
  });
  stage.addEventListener("pointermove", (e) => {
    if (!pts.has(e.pointerId) || !g || !cur().bw) return;
    pts.set(e.pointerId, { x: e.clientX, y: e.clientY - T });
    const m = mid(), dx = m.x - g.m.x, dy = m.y - g.m.y;
    g.sx.add(m.x); g.sy.add(m.y);
    if (!g.mode) {
      if (Math.hypot(dx, dy) < 8) return;
      g.mode = st.z > 1.01 ? "pan" : dy > 0 && dy > Math.abs(dx) * 1.2 ? "drop" : Math.abs(dx) > Math.abs(dy) ? "swipe" : "none";
      g.m = m;
      if (g.mode === "drop") lift(behind(true));
      return;
    }
    if (g.mode === "pinch") {
      let z = (g.st.z * m.d) / g.m.d; // 限界の先は手応えを重くする
      if (z < 1) z = 1 - (1 - z) * 0.45; if (z > 8) z = 8 + (z - 8) * 0.2;
      const px = g.m.x - W / 2, py = g.m.y - room() / 2;
      shape({ z, x: px - ((px - g.st.x) * z) / g.st.z + dx, y: py - ((py - g.st.y) * z) / g.st.z + dy });
    } else if (g.mode === "pan") {
      const q = { ...st, x: g.st.x + dx, y: g.st.y + dy }, c = clamp(q);
      shape({ x: c.x + (q.x - c.x) * 0.35, y: c.y + (q.y - c.y) * 0.35 });
    } else if (g.mode === "swipe") {
      let x = g.lane - dx / (W + GAP); const last = list.length - 1;
      if (x < 0) x *= 0.3; if (x > last) x = last + (x - last) * 0.3;
      lane.set(x);
    } else if (g.mode === "drop") {
      const p = Math.min(1, Math.max(0, dy) / (H * 0.5));
      shape({ x: g.st.x + dx, y: g.st.y + (dy > 0 ? dy : dy * 0.3), z: 1 - 0.3 * p, o: 1 - 0.85 * p });
      if (g.far !== dy > H * 0.16) { g.far = !g.far; tick(); }
    }
  });
  const end = (e) => {
    if (!pts.delete(e.pointerId) || !g) return;
    if (pts.size === 1) return begin();
    if (pts.size) return;
    const { mode } = g, vx = g.sx.get(), vy = g.sy.get(), far = g.far; g = null;
    if (mode === "swipe") {
      const off = lane.value - at, n = Math.abs(vx) > 350 ? (vx < 0 ? (off > -0.1 ? 1 : 0) : off < 0.1 ? -1 : 0) : Math.round(off);
      step(n, -vx / (W + GAP));
    } else if (mode === "drop") {
      if (e.type === "pointerup" && (vy > 700 || (far && vy > -150))) goBack(); else ease({ x: 0, y: 0, z: 1, o: 1 }).then((ok) => ok && (lift(null), behind(false)));
    } else if (mode === "pan" || mode === "pinch") {
      if (st.z <= 1) ease({ x: 0, y: 0, z: 1, o: 1 });
      else if (st.z > 8) ease(clamp(zoomed(8, W / 2, room() / 2)));
      else ease(clamp({ ...st, x: st.x + vx * 0.18, y: st.y + vy * 0.18 }), { stiff: 160, damp: 1 }); // 払った勢いで少し流れる
    } else if (!mode && e.type === "pointerup") {
      const now = performance.now();
      if (now - lastTap < 280) {
        clearTimeout(tapTimer); lastTap = 0;
        ease(st.z > 1.01 ? { x: 0, y: 0, z: 1 } : clamp(zoomed(2.5, e.clientX, e.clientY - T)));
      } else { lastTap = now; tapTimer = setTimeout(chrome, 280); lane.to(at, SNAP); }
    } else lane.to(at, SNAP);
  };
  stage.addEventListener("pointerup", end); stage.addEventListener("pointercancel", end);
  stage.addEventListener("wheel", (e) => { e.preventDefault(); hold(); const z = Math.min(8, Math.max(1, st.z * (e.deltaY < 0 ? 1.2 : 1 / 1.2))); shape(clamp(zoomed(z, e.clientX, e.clientY - T))); }, { passive: false });

  // 1回たたくとバーが退き、空いた分だけ画像が広がる
  function chrome() {
    const b = cur(), was = b.box.getBoundingClientRect();
    bar.classList.toggle("away"); count.classList.toggle("away", bar.classList.contains("away"));
    for (const x of boxes.values()) fit(x);
    if (st.z > 1.01 || !b.bw || reduced()) return;
    shape({ x: 0, y: was.top - T + was.height / 2 - room() / 2, z: was.width / b.bw }); ease({ x: 0, y: 0, z: 1 });
  }
  const key = (e) => { if (!s.live || $("dialog[open]")) return; if (e.key === "ArrowRight") step(1); if (e.key === "ArrowLeft") step(-1); };
  const resize = () => { W = innerWidth; H = deck.clientHeight; T = deck.getBoundingClientRect().top; shape({ x: 0, y: 0, z: 1, o: 1 }); for (const b of boxes.values()) fit(b); place(); lane.set(at); };
  addEventListener("keydown", key); addEventListener("resize", resize);
  s.off.push(() => { removeEventListener("keydown", key); removeEventListener("resize", resize); clearTimeout(tapTimer); lift(null); });

  make(0, thumb); place();
  getDoc(dirname(d.p)).then((f) => {
    const all = f.ls.filter((e) => e.k === "image").sort((a, b) => byName.compare(base(a.p), base(b.p)));
    const i = all.findIndex((e) => e.p === list[at].p);
    if (i < 0 || s.dead) return;
    const v = list[at].v;
    list = all.map((e) => ({ p: e.p, v: e.t.toString(36) })); if (v) list[i].v = v;
    const drag = g && g.mode === "swipe"; if (g) g.lane += i - at;
    at = i; lane.set(drag ? lane.value + i : i); place();
  }).catch(() => {});
}
