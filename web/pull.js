import { $, esc, base, t } from "./util.js";
import { spring, reduced, tick, Speed } from "./motion.js";
import { badge } from "./shapes.js";

// 読み終わりからさらに引くと、次のファイルへ移る。先頭から下へ引けば、前のファイルへ戻る。
// 引いた分だけ、行き先の札が形を変えて手応えを返す
const NEED = 110, FAR = 190; // 画面の端で触り始めたときと、読み進めた勢いのまま端に着いたときに、要る長さ
const peek = $("#peek");
export const card = ([p, k], n, count, where) => `${badge(k)}<span><small>${n > 0 ? t("次のファイル") : t("前のファイル")}${count ? " · " + count : ""}</small><b>${esc(base(p))}</b>${where ? `<small>${esc(where)}</small>` : ""}</span><em aria-hidden="true">${t("はなすと開く")}</em>`;

// near(s, dir) は行き先の札を、go(dir, shift, v) は移る動きを受け持つ
export function puller({ near, go }) {
  let g = null;
  const mark = () => (g.dir > 0 && $(".next", g.s.el)) || peek;
  const shiftOf = (d) => 150 * (1 - Math.exp(-d / 240));
  function show(d) {
    const m = mark(), p = Math.min(1, d / g.need), armed = p === 1, now = performance.now();
    // 読み進めた指のまま引くと、端末は指の位置を0.2秒おきにしか伝えない。その間は、動きでつなぐ
    const slow = now - g.t > 60; g.t = now;
    g.s.el.style.transition = slow ? "transform .2s linear" : ""; m.classList.toggle("slow", slow);
    m.style.setProperty("--p", p.toFixed(3));
    if (armed !== g.armed) { g.armed = armed; g.since = now; m.classList.toggle("armed", armed); tick(armed ? "firm" : "tick"); }
    g.shift = shiftOf(d);
    if (!reduced()) g.s.el.style.transform = `translateY(${-g.dir * g.shift}px)`;
  }
  function hide(ease = true, keep = false) {
    const m = mark(), el = g.s.el; peek.classList.remove("on");
    if (!keep) { m.classList.remove("armed"); m.style.setProperty("--p", 0); }
    const now = getComputedStyle(el).transform; el.style.transition = ""; m.classList.remove("slow");
    if (ease && g.shift && !reduced()) el.animate([{ transform: now }, { transform: "none" }], spring(420, 1)).finished.then((a) => a.cancel(), () => {});
    if (ease) el.style.transform = "";
    g.dir = 0; g.armed = false; g.shift = 0;
  }
  return {
    start(s, x, y, edge) { if (g?.dir) hide(); g = { s, x, y, last: y, from: edge, dir: 0, armed: false, shift: 0, speed: new Speed() }; },
    move(x, y, edge) {
      if (!g) return;
      g.speed.add(y);
      if (!g.dir) {
        g.t = performance.now();
        if (!g.ok) { const dx = Math.abs(x - g.x), dy = Math.abs(y - g.y); if (Math.max(dx, dy) < 8) return; if (dx > dy) { g = null; return; } g.ok = true; }
        const dir = Math.sign(g.last - y); g.last = y;
        // 上へは、先頭で触り始めたときだけ。勢いよく先頭へ戻しただけで、前のファイルへ移らないようにする
        if (!dir || !(edge === dir || edge === 2) || (dir < 0 && g.from !== -1 && g.from !== 2)) return;
        const c = near(g.s, dir); if (!c) return;
        Object.assign(g, { dir, at: y, need: g.from === dir || g.from === 2 ? NEED : FAR });
        if (mark() === peek) { peek.innerHTML = c; peek.className = dir > 0 ? "on low" : "on"; }
        return;
      }
      const d = (g.at - y) * g.dir;
      if (d <= 0) { hide(false); g.s.el.style.transform = ""; g.last = y; } else show(d);
    },
    end(ok = true) {
      if (!g) return;
      const { dir } = g, armed = g.armed && performance.now() - g.since > 120, shift = dir && Math.abs(new DOMMatrix(getComputedStyle(g.s.el).transform).f), v = -g.speed.get() * dir;
      if (dir && armed && ok && v > -300) { hide(false, true); go(dir, shift, Math.max(0, v)); } else if (dir) hide();
      g = null;
    },
  };
}
