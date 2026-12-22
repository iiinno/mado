import { $ } from "./util.js";
import { spring, reduced, BASE } from "./motion.js";

// 図の全画面表示。1本の指で動かし、2本で拡大し、2回たたくと全体と拡大を切り替える
const dlg = $("#zoom"), paper = $(".paper", dlg), pts = new Map();
let svg, w, h, fit, st, last, tap = 0;
const put = () => { svg.style.transform = `translate(${st.x}px, ${st.y}px) scale(${st.z})`; };
const whole = () => { const W = innerWidth, H = innerHeight, z = Math.min((W - 32) / w, (H - 220) / h); return { x: (W - w * z) / 2, y: (H - h * z) / 2 - 24, z }; };
// (cx, cy) にある点を動かさずに倍率を変える
const at = (z, cx, cy) => { z = Math.min(12, Math.max(fit.z * 0.7, z)); return { x: cx - ((cx - st.x) * z) / st.z, y: cy - ((cy - st.y) * z) / st.z, z }; };
function go(q) {
  const from = svg.style.transform; st = q; put();
  if (!reduced()) svg.animate([{ transform: from }, { transform: svg.style.transform }], spring(BASE.stiff, BASE.damp));
}
export function show(src) {
  svg = src.cloneNode(true); ({ width: w, height: h } = src.viewBox.baseVal);
  Object.assign(svg.style, { width: w + "px", height: h + "px" }); paper.replaceChildren(svg);
  dlg.showModal(); st = fit = whole();
  // 長い図は、文字が読める大きさで先頭から見せる。2回たたけば全体に戻る
  if (fit.z < 0.9) { const z = 1.1; st = { x: Math.max(16, (innerWidth - w * z) / 2), y: Math.max(56, fit.y + (h * (fit.z - z)) / 2), z }; }
  put();
  if (reduced()) return;
  const r = src.getBoundingClientRect();
  svg.animate([{ transform: `translate(${r.left}px, ${r.top}px) scale(${r.width / w})` }, { transform: svg.style.transform }], spring(BASE.stiff, BASE.damp));
  dlg.animate([{ backgroundColor: "transparent" }, {}], 160);
}
const mid = () => { const [a, b] = [...pts.values()]; return b ? { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2, d: Math.hypot(a.x - b.x, a.y - b.y) } : { ...a, d: 0 }; };
paper.addEventListener("pointerdown", (e) => { paper.setPointerCapture(e.pointerId); pts.set(e.pointerId, { x: e.clientX, y: e.clientY }); last = { ...mid(), moved: false }; });
paper.addEventListener("pointermove", (e) => {
  if (!pts.has(e.pointerId)) return;
  pts.set(e.pointerId, { x: e.clientX, y: e.clientY });
  const m = mid(); if (!last.moved && Math.hypot(m.x - last.x, m.y - last.y) < 6 && !m.d) return;
  if (m.d && last.d) st = at((st.z * m.d) / last.d, m.x, m.y);
  st = { ...st, x: st.x + m.x - last.x, y: st.y + m.y - last.y }; last = { ...m, moved: true }; put();
});
const up = (e) => {
  if (!pts.delete(e.pointerId)) return;
  if (pts.size) { last = { ...mid(), moved: true }; return; }
  if (st.z < fit.z) return go(whole());
  if (last.moved || e.type !== "pointerup") return;
  const now = performance.now();
  if (now - tap < 300) { tap = 0; go(st.z > fit.z * 1.05 ? whole() : at(fit.z * 2.6, e.clientX, e.clientY)); } else tap = now;
};
paper.addEventListener("pointerup", up); paper.addEventListener("pointercancel", up);
paper.addEventListener("wheel", (e) => { e.preventDefault(); st = at(st.z * (e.deltaY < 0 ? 1.15 : 1 / 1.15), e.clientX, e.clientY); put(); }, { passive: false });
addEventListener("resize", () => { if (dlg.open) { st = fit = whole(); put(); } });
dlg.addEventListener("close", () => { pts.clear(); paper.replaceChildren(); });
