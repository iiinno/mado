import { $ } from "./util.js";
import { pref, setPref } from "./views.js";
import { tick } from "./motion.js";

// 2本の指で、文字の大きさを変える。紙ごと拡大しないので、大きくしても横に動かさずに読める
const FITS = ["md", "code", "text", "table"];
export function pinch(deck, now) {
  let g = null, tip;
  const far = (t) => Math.hypot(t[0].clientX - t[1].clientX, t[0].clientY - t[1].clientY);
  deck.addEventListener("touchstart", (e) => {
    const s = now(); if (e.touches.length !== 2 || !FITS.includes(s.kind) || e.target.closest(".chart, .tbl, iframe")) return void (g = null);
    // 指の間にある段落を、動かさない目印にする
    const y = (e.touches[0].clientY + e.touches[1].clientY) / 2, el = document.elementFromPoint(innerWidth / 2, y)?.closest(".md > *, .l, tr"), r = el?.getBoundingClientRect();
    g = { s, d: far(e.touches), z: pref.zoom, el, y, f: r ? (y - r.top) / r.height : 0 };
  }, { passive: true });
  deck.addEventListener("touchmove", (e) => {
    if (!g || e.touches.length !== 2) return;
    if (e.cancelable) e.preventDefault();
    const z = Math.min(2, Math.max(0.7, Math.round(g.z * (far(e.touches) / g.d) ** 0.8 * 20) / 20)); if (z === pref.zoom) return;
    setPref("zoom", z); tick();
    if (g.el) { const r = g.el.getBoundingClientRect(); g.s.el.scrollTop += r.top + r.height * g.f - g.y; }
    tip ??= document.body.appendChild(Object.assign(document.createElement("output"), { id: "size" })); tip.textContent = Math.round(z * 100) + "%"; tip.classList.add("on");
  }, { passive: false });
  for (const n of ["touchend", "touchcancel"]) deck.addEventListener(n, () => { g = null; if (tip) setTimeout(() => tip.classList.remove("on"), 500); }, { passive: true });
}
