import { $, t } from "./util.js";
import { Track, Speed, spring, reduced, tick, BASE } from "./motion.js";

// 長押しでのぞき見る。押している間だけ、行き先の画面が札になって浮く。
// 離すと戻り、上へ払うと開き、下へ引くと残る。残した札は中を動かせ、押すと開く
const dlg = $("#hold"), scrim = $(".scrim", dlg), frame = $(".frame", dlg), under = $(".under", dlg), hint = $(".hint", dlg);
const K = 0.9, UP = 72, DOWN = 36, SAY = { "": t("上へ払うと開く・下へ引くと残る"), up: t("はなすと開く"), down: t("はなすと残る"), stay: t("押すと開く") };

// 札は、画面と同じ大きさの面を縮めて、下を切り落としたもの。x を 1 にすると、そのまま画面いっぱいになる
export const lift = ({ x: left, y: top, cut }) => (x) => ({
  transform: `translate(${left * (1 - x)}px, ${top * (1 - x)}px) scale(${K + (1 - K) * x})`, clipPath: `inset(0 0 ${cut * (1 - x)}px 0 round ${28 * (1 - x)}px)`,
});

// show(el, box) は中身を描き、片付ける関数を返す。menu(el) は札の下の操作を、go(el, from, y) は開く動きを受け持つ
export function holder({ show, menu, go, changed }) {
  let h = null;
  const say = (k) => { if (h.say === k) return; if (h.say !== undefined && k !== "stay") tick(k ? "firm" : "tick"); h.say = k; hint.textContent = SAY[k]; hint.classList.toggle("on", k === "up" || k === "down"); };
  function open(el, { x, y, held }) {
    if (h) drop();
    under.innerHTML = menu(el); under.append(hint); frame.replaceChildren(); dlg.className = "";
    dlg.showModal(); dlg.focus();
    // 前に開いたときの縮みが残っていても、元の大きさで測る
    const H = frame.offsetHeight, up = frame.offsetTop, low = () => under.offsetTop - 48 - up;
    if (low() < 220) dlg.classList.add("slim");
    const tall = Math.min(low() - 24, 640), from = { x: (frame.offsetWidth * (1 - K)) / 2, y: low() - tall, cut: H - tall / K };
    h = { el, from, held, x0: x, y0: y, d: 0, speed: new Speed(), clean: show(el, frame) };
    say("");
    const at = lift(from)(0), px = x - from.x, py = Math.min(Math.max(y - up - from.y, 0), tall);
    h.track = new Track([[scrim, (v) => ({ opacity: v })], [under, (v) => ({ opacity: v, transform: `translateY(${(1 - v) * 48}px)` })],
      [frame, (v) => { const s = 0.7 + 0.3 * v; return { opacity: Math.min(1, v * 3), transform: `translate(${from.x + px * (1 - s)}px, ${from.y + py * (1 - s)}px) scale(${K * s})`, clipPath: at.clipPath }; }]], 0);
    h.track.to(1, BASE);
    if (held) { // 下の一覧が指に付いて動かないようにする
      h.lock = el.closest(".screen, #results"); if (h.lock) h.lock.style.overflowY = "hidden";
      for (const n of ["touchmove", "touchend", "touchcancel"]) document.addEventListener(n, touch, { passive: true });
    } else stay();
    changed();
  }
  function touch(e) {
    if (!h?.held) return;
    if (e.type === "touchmove") {
      const y = e.touches[0].clientY; h.speed.add(y); h.d = y - h.y0;
      // 上へは指に付いて動き、下へは重く沈む
      frame.style.translate = `0 ${h.d < 0 ? h.d * 0.6 : 18 * (1 - Math.exp(-h.d / 60))}px`;
      say(h.d < -UP ? "up" : h.d > DOWN ? "down" : "");
      return;
    }
    const v = h.speed.get(), ok = e.type === "touchend";
    loose();
    if (ok && (h.d < -UP || (h.d < -16 && v < -700)) && v < 300) commit();
    else if (ok && h.d > DOWN) { settle(); stay(); }
    else shut();
  }
  function loose() {
    h.held = false; if (h.lock) h.lock.style.overflowY = "";
    for (const n of ["touchmove", "touchend", "touchcancel"]) document.removeEventListener(n, touch);
  }
  function settle() {
    const was = frame.style.translate; frame.style.translate = "";
    if (was && !reduced()) frame.animate([{ translate: was }, { translate: "0 0" }], spring(420, 0.8)).finished.then((a) => a.cancel(), () => {});
  }
  const stay = () => { dlg.classList.add("stay"); say("stay"); };
  function drop() { if (h.held) loose(); h.clean(); h.track.stop(); frame.style.translate = ""; frame.replaceChildren(); h = null; dlg.close(); changed(); }
  async function shut() {
    if (!h || h.leaving) return;
    if (h.held) loose();
    const me = h; h.leaving = true; dlg.classList.add("off");
    if (await h.track.to(0, { stiff: 700, damp: 1 })) if (h === me) drop();
  }
  // 画面いっぱいの動きは app.js が続ける。用意ができるまで、札は残しておく
  function commit() {
    if (!h || h.leaving) return;
    h.leaving = true; tick("firm");
    const me = h, dy = parseFloat(frame.style.translate.split(" ")[1]) || 0, y = $(".screen", frame)?.scrollTop || 0;
    go(h.el, { ...h.from, y: h.from.y + dy, done: () => h === me && drop() }, y);
  }
  dlg.addEventListener("cancel", (e) => { e.preventDefault(); shut(); });
  scrim.addEventListener("click", shut);
  frame.addEventListener("click", (e) => { e.preventDefault(); e.stopPropagation(); commit(); }, true);
  under.addEventListener("click", (e) => { if (e.target.closest("[data-held]")) { e.stopPropagation(); commit(); } });
  return { open, shut, drop: () => h && drop(), get on() { return !!h; } };
}
