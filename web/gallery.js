import { rawURL, getDoc, dirname, base, encPath, $ } from "./app.js";

// 画像の全画面表示。左右に払うと隣の画像、つまむか2回たたくと拡大する。
export function mount(main, doc, view) {
  main.innerHTML = `<div class="stage"><div></div></div><div class="count" hidden></div>`;
  const stage = $(".stage", main), track = $(".stage > div", main), count = $(".count", main);
  let list = [{ p: doc.p, v: doc.v }], at = 0;
  let z = 1, x = 0, y = 0; // 表示中の画像の倍率と位置
  let W = innerWidth, H = innerHeight;

  const img = () => $("figure[data-cur] img", track);
  const apply = (ease) => { const el = img(); el.style.transition = ease ? "transform .2s cubic-bezier(.2,.8,.2,1)" : ""; el.style.transform = `translate(${x}px, ${y}px) scale(${z})`; };
  const slide = (dx, ease) => { track.style.transition = ease ? "transform .22s cubic-bezier(.2,.8,.2,1)" : ""; track.style.transform = `translateX(${dx}px)`; };
  function draw() {
    z = 1; x = y = 0; slide(0);
    const want = [at - 1, at, at + 1].filter((i) => list[i]);
    for (const f of [...track.children]) if (!want.some((i) => list[i].p === f.dataset.p)) f.remove();
    for (const i of want) {
      let f = [...track.children].find((c) => c.dataset.p === list[i].p);
      if (!f) {
        f = document.createElement("figure"); f.dataset.p = list[i].p;
        const el = new Image(); el.alt = base(list[i].p); el.decoding = "async"; el.draggable = false; el.src = rawURL(list[i].p, list[i].v);
        el.onerror = () => { f.textContent = "この画像は読み込めません"; };
        f.append(el); track.append(f);
      }
      f.toggleAttribute("data-cur", i === at);
      f.style.transform = `translateX(${(i - at) * (W + 16)}px)`;
      const el = $("img", f); if (el) { el.style.transition = ""; el.style.transform = ""; }
    }
    count.hidden = list.length < 2; count.textContent = `${at + 1} / ${list.length}`;
  }
  function clamp() {
    const el = img(); if (!el) return;
    const mx = Math.max(0, (el.offsetWidth * z - W) / 2), my = Math.max(0, (el.offsetHeight * z - H) / 2);
    x = Math.min(mx, Math.max(-mx, x)); y = Math.min(my, Math.max(-my, y));
  }
  function zoomAt(next, cx, cy) { // 指の下にある点を動かさずに拡大する
    next = Math.min(8, Math.max(1, next));
    const px = cx - W / 2, py = cy - H / 2;
    x = px - ((px - x) * next) / z; y = py - ((py - y) * next) / z; z = next;
  }
  function step(d) {
    if (!list[at + d]) return slide(0, true);
    slide(-d * (W + 16), true);
    setTimeout(() => {
      at += d; draw();
      view.key = list[at].p;
      history.replaceState(history.state, "", "/f" + encPath(list[at].p));
      view.onmove?.(list[at].p);
    }, 200);
  }

  const pts = new Map();
  let start = null, lastTap = 0, tapTimer, moved = false;
  stage.addEventListener("pointerdown", (e) => {
    stage.setPointerCapture(e.pointerId); pts.set(e.pointerId, e);
    if (pts.size === 1) moved = false;
    begin();
  });
  function begin() {
    const p = [...pts.values()];
    if (p.length === 1) start = { x: p[0].clientX, y: p[0].clientY, ox: x, oy: y, t: performance.now() };
    if (p.length === 2) start = { d: Math.hypot(p[0].clientX - p[1].clientX, p[0].clientY - p[1].clientY), mx: (p[0].clientX + p[1].clientX) / 2, my: (p[0].clientY + p[1].clientY) / 2, z };
  }
  stage.addEventListener("pointermove", (e) => {
    if (!pts.has(e.pointerId) || !start || !img()) return;
    pts.set(e.pointerId, e);
    const p = [...pts.values()];
    if (p.length === 2 && start.d) {
      moved = true; slide(0);
      const mx = (p[0].clientX + p[1].clientX) / 2, my = (p[0].clientY + p[1].clientY) / 2;
      zoomAt((start.z * Math.hypot(p[0].clientX - p[1].clientX, p[0].clientY - p[1].clientY)) / start.d, mx, my);
      x += mx - start.mx; y += my - start.my; start.mx = mx; start.my = my;
      clamp(); apply();
    } else if (p.length === 1 && start.t) {
      const dx = e.clientX - start.x, dy = e.clientY - start.y;
      if (!moved && Math.hypot(dx, dy) < 8) return;
      moved = true;
      if (z > 1.01) { x = start.ox + dx; y = start.oy + dy; clamp(); apply(); } else slide(list[at + (dx < 0 ? 1 : -1)] ? dx : dx / 4);
    }
  });
  const end = (e) => {
    if (!pts.delete(e.pointerId) || !start) return;
    if (pts.size) return begin();
    const dx = e.clientX - start.x, fast = start.t && Math.abs(dx) / (performance.now() - start.t) > 0.4;
    if (moved && start.t && z <= 1.01) { if (Math.abs(dx) > W / 4 || (fast && Math.abs(dx) > 24)) step(dx < 0 ? 1 : -1); else slide(0, true); }
    if (!moved && e.type === "pointerup") {
      const now = performance.now();
      if (now - lastTap < 280) { clearTimeout(tapTimer); lastTap = 0; if (z > 1.01) { z = 1; x = y = 0; } else { zoomAt(2.5, e.clientX, e.clientY); clamp(); } apply(true); }
      else { lastTap = now; tapTimer = setTimeout(() => $("#bar").classList.toggle("away"), 280); }
    }
    start = null;
  };
  stage.addEventListener("pointerup", end); stage.addEventListener("pointercancel", end);
  stage.addEventListener("wheel", (e) => { e.preventDefault(); zoomAt(z * (e.deltaY < 0 ? 1.2 : 1 / 1.2), e.clientX, e.clientY); clamp(); apply(); }, { passive: false });
  const key = (e) => { if (!document.querySelector("dialog[open]")) { if (e.key === "ArrowRight") step(1); if (e.key === "ArrowLeft") step(-1); } };
  const resize = () => { W = innerWidth; H = innerHeight; draw(); };
  addEventListener("keydown", key); addEventListener("resize", resize);
  view.off.push(() => { removeEventListener("keydown", key); removeEventListener("resize", resize); clearTimeout(tapTimer); });

  draw();
  getDoc(dirname(doc.p)).then((d) => {
    const c = new Intl.Collator("ja", { numeric: true, sensitivity: "base" });
    const all = d.ls.filter((e) => e.k === "image").sort((a, b) => c.compare(base(a.p), base(b.p)));
    const i = all.findIndex((e) => e.p === doc.p);
    if (i < 0 || !stage.isConnected) return;
    list = all.map((e) => ({ p: e.p, v: e.p === doc.p ? doc.v : e.t.toString(36) })); at = i; draw();
  }).catch(() => {});
}
