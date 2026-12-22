import { native } from "./util.js";

// 動きの土台。すべて 0〜1 の値1つで表し、指で動かす・放す・途中で切り返すを同じ形で扱う。
const calm = matchMedia("(prefers-reduced-motion: reduce)");
export const reduced = () => calm.matches;

const memo = new Map();
// ばねの動きを linear() に変換する。計算はブラウザの描画側で進むので、画面の処理が重くても滑らかに動く。
// v は放した瞬間の速さ(進む距離を1としたときの毎秒)
export function spring(stiff = 380, damp = 1, v = 0) {
  const key = `${stiff}|${damp}|${v.toFixed(1)}`;
  let hit = memo.get(key);
  if (hit) return hit;
  const c = 2 * Math.sqrt(stiff) * damp, dt = 1 / 240, out = [0];
  let x = 0, s = v, t = 0;
  for (let i = 1; i < 240 * 1.2; i++) {
    s += (stiff * (1 - x) - c * s) * dt; x += s * dt; t += dt;
    if (i % 4 === 0) out.push(+x.toFixed(4));
    if (Math.abs(1 - x) < 0.0025 && Math.abs(s) < 0.06) break;
  }
  out.push(1);
  hit = { duration: t * 1000, easing: `linear(${out.join(",")})`, fill: "both" };
  if (memo.size > 60) memo.clear();
  memo.set(key, hit);
  return hit;
}

// M3 Expressive のばね。値は androidx の ExpressiveMotionTokens と同じ。
// fast は小さな部品、base は画面の一部、slow は画面全体。fade は色と濃さに使い、はずませない
export const FAST = { stiff: 800, damp: 0.6 }, BASE = { stiff: 380, damp: 0.8 }, SLOW = { stiff: 200, damp: 0.8 };
for (const [k, o] of Object.entries({ fast: FAST, base: BASE, slow: SLOW, fade: { stiff: 1600, damp: 1 } })) {
  const s = spring(o.stiff, o.damp);
  document.documentElement.style.setProperty("--" + k, `${s.duration | 0}ms ${s.easing}`);
}

// Track は、1つの値で動く部品の集まり。parts は [要素, x => スタイル] の並び。
export class Track {
  constructor(parts, x = 0) { this.parts = parts; this.x = x; this.run = null; this.set(x); }
  get value() {
    const p = this.run?.list[0]?.effect.getComputedTiming().progress;
    return p == null ? this.x : this.run.from + (this.run.to - this.run.from) * p;
  }
  set(x) {
    this.stop(); this.x = x;
    for (const [el, f] of this.parts) Object.assign(el.style, f(x));
  }
  stop() {
    if (!this.run) return;
    const { list, end } = this.run; this.run = null;
    for (const a of list) a.cancel();
    end(false);
  }
  // to は x まで動かす。途中で別の指示が来たら false、着いたら true を返す
  to(x, { stiff, damp, v = 0 } = {}) {
    const from = this.value; this.set(from);
    if (Math.abs(x - from) < 0.001) { this.set(x); return Promise.resolve(true); }
    const time = reduced() ? { duration: 120, easing: "linear", fill: "both" } : spring(stiff, damp, Math.max(-30, Math.min(30, v / (x - from))));
    // 途中の形が直線でない部品もあるので、間を6つに刻んで渡す
    const list = this.parts.map(([el, f]) => el.animate(Array.from({ length: 7 }, (_, i) => f(from + ((x - from) * i) / 6)), time));
    return new Promise((end) => {
      const run = (this.run = { list, end, from, to: x });
      (list[0]?.finished ?? Promise.resolve()).then(() => { if (this.run === run) { end(true); this.set(x); } }, () => {});
    });
  }
  clear(...props) { this.stop(); for (const [el] of this.parts) for (const p of props) el.style[p] = ""; }
}

// 指の速さ(px/秒)。直近の動きだけを見る
export class Speed {
  constructor() { this.pts = []; }
  add(v) { const t = performance.now(); this.pts.push([t, v]); while (this.pts.length > 2 && t - this.pts[0][0] > 90) this.pts.shift(); }
  get() { const a = this.pts[0], b = this.pts.at(-1); return !a || performance.now() - b[0] > 60 || b[0] === a[0] ? 0 : ((b[1] - a[1]) / (b[0] - a[0])) * 1000; }
}

// 指が画面にある間と、離した直後の「押した」が済むまでを待つ。その間に並びを変えると、狙ったものと違うものが開く
let down = false, up = -1e9;
addEventListener("pointerdown", () => { down = true; }, { capture: true, passive: true });
for (const n of ["pointerup", "pointercancel"]) addEventListener(n, () => { down = false; up = performance.now(); }, { capture: true, passive: true });
export async function still() { while (down || performance.now() - up < 60) await new Promise((r) => setTimeout(r, 40)); }
// 並びが動いた直後に押した分は受けない。動いたと気づいてから指を止めるには、間に合わない
let shifted = -1e9;
export const settleTap = (box) => box.addEventListener("click", (e) => { if (performance.now() - shifted < 500 && e.target.closest(".row, .work, .big, .more")) { e.stopPropagation(); e.preventDefault(); } }, true);

// flip は、並びが変わる前後の位置の差を動きでつなぐ。items は [鍵, 要素] を返す関数
export function flip(items, change, { view = innerHeight } = {}) {
  if (reduced()) { change(); shifted = performance.now(); return new Set(); }
  const seen = (r) => r.bottom > -80 && r.top < view + 80;
  const before = new Map(items().map(([k, el]) => [k, el.getBoundingClientRect()]).filter(([, r]) => seen(r)));
  change();
  const moves = [], fresh = new Set();
  for (const [k, el] of items()) {
    const r = el.getBoundingClientRect();
    if (!seen(r)) continue;
    const b = before.get(k);
    if (!b) fresh.add(el);
    else if (Math.abs(b.top - r.top) > 1 || Math.abs(b.left - r.left) > 1) moves.push([el, b.left - r.left, b.top - r.top]);
  }
  if (moves.length) shifted = performance.now();
  for (const [el, x, y] of moves) el.animate([{ transform: `translate(${x}px,${y}px)` }, { transform: "none" }], spring(420, 1));
  let i = 0;
  for (const el of fresh) el.animate([{ opacity: 0, transform: "translateY(10px)" }, { opacity: 1, transform: "none" }], { ...spring(420, 1), delay: Math.min(i++, 8) * 18, fill: "backwards" });
  return fresh;
}

// 手応え。APKでは端末の触感を、ブラウザでは短い振動を使う
export function tick(kind = "tick") {
  if (native) native.send("haptic", kind);
  else navigator.vibrate?.(kind === "firm" ? 12 : 6);
}
