import { spring, reduced } from "./motion.js";

// M3 Expressive の形。中心からの距離を角度の関数で表すので、点の数がそろい、形から形へ滑らかに変わる
const TAU = Math.PI * 2, N = 36;
const wave = (n, d) => (t) => 1 - d + d * Math.cos(n * t);
const poly = (n, soft) => (t) => { const a = TAU / n, r = Math.cos(a / 2) / Math.cos((((t % a) + a) % a) - a / 2); return r + (0.93 - r) * soft; };
const FORMS = {
  circle: () => 0.96,
  square: (t) => 0.86 / (Math.abs(Math.cos(t)) ** 5 + Math.abs(Math.sin(t)) ** 5) ** 0.2,
  cookie: wave(9, 0.055), clover: wave(4, 0.13), sunny: wave(8, 0.085), penta: poly(5, 0.42), gem: poly(6, 0.3),
};
// path は、半径1の形を size の箱に描く
export function path(name, size = 40, c = size / 2) {
  const f = FORMS[name], at = (i) => { const t = (i / N) * TAU, r = f(t) * (size / 2); return [c + r * Math.sin(t), c - r * Math.cos(t)]; };
  const n = (v) => +v.toFixed(2);
  let d = "";
  for (let i = 0; i < N; i++) {
    const [a, b, p, q] = [at(i - 1), at(i), at(i + 1), at(i + 2)];
    if (!i) d = `M${n(b[0])} ${n(b[1])}`;
    d += `C${n(b[0] + (p[0] - a[0]) / 6)} ${n(b[1] + (p[1] - a[1]) / 6)} ${n(p[0] - (q[0] - b[0]) / 6)} ${n(p[1] - (q[1] - b[1]) / 6)} ${n(p[0])} ${n(p[1])}`;
  }
  return d + "Z";
}
document.body.insertAdjacentHTML("beforeend", `<svg width="0" height="0" hidden aria-hidden="true">${Object.keys(FORMS).map((k) => `<symbol id="s-${k}" viewBox="0 0 40 40"><path d="${path(k)}"/></symbol>`).join("")}</svg>`);

const SHAPE = { dir: "square", md: "cookie", html: "sunny", code: "clover", table: "square", pdf: "penta", image: "gem", video: "gem", audio: "circle", text: "circle", pin: "sunny", server: "sunny", done: "circle", ask: "cookie", show: "gem", start: "sunny", stop: "square", warn: "penta" };
// badge は、種類ごとの形と色を持つ印
export const badge = (k, ic = k) => `<svg class="ic k-${k}" viewBox="0 0 40 40" aria-hidden="true"><use class="sh" href="#s-${SHAPE[k] || "circle"}"/><use href="#i-${ic}" x="10" y="10" width="20" height="20"/></svg>`;

// 待っている間の印。形が次々に変わりながら回る
const ORDER = ["cookie", "penta", "clover", "sunny", "square", "circle"];
let anims = [];
export function busy(on, text = "") {
  const el = document.getElementById("busy"), p = el.querySelector("path");
  el.querySelector("p").textContent = text; if (!el.hidden === !!on) return;
  el.hidden = !on;
  for (const a of anims) a.cancel(); anims = [];
  p.setAttribute("d", path("cookie", 38, 24));
  if (!on || reduced()) return;
  const time = spring(200, 0.6), step = 650, total = step * ORDER.length;
  const frames = ORDER.concat(ORDER[0]).map((k, i) => ({ d: `path("${path(k, 38, 24)}")`, transform: `rotate(${i * 90}deg)`, easing: time.easing }));
  anims = [p.animate(frames, { duration: total, iterations: Infinity }), el.animate([{ opacity: 0, scale: 0.6 }, { opacity: 1, scale: 1 }], spring(800, 0.6))];
}
