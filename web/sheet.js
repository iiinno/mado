import { $, esc, icon, t } from "./util.js";
import { Track, Speed, tick, BASE } from "./motion.js";

// 下から出るメニュー。指で下へ払うと閉じる。放す前なら引き戻せる
const dlg = $("#sheet"), scrim = $(".scrim", dlg), panel = $(".panel", dlg), inner = $(".inner", dlg);
let track = null, h = 1;

export const act = (id, ic, name, state = "") => `<button class="act" data-act="${id}">${icon(ic)}<span>${name}</span>${state ? `<em>${state}</em>` : ""}</button>`;
export const sheetOpen = () => dlg.open;
export function openSheet(title, html, mark = "", gear = false) {
  inner.innerHTML = `<h2>${mark}<span id="sheet-t">${esc(title)}</span>${gear ? `<button class="ib" data-act="prefs" aria-label="${t("設定")}">${icon("gear")}</button>` : ""}</h2>${html}`;
  if (!dlg.open) dlg.showModal();
  inner.scrollTop = 0; h = panel.offsetHeight;
  track?.stop();
  track = new Track([[scrim, (x) => ({ opacity: x })], [panel, (x) => ({ transform: `translateY(${(1 - x) * h}px)` })]], 0);
  track.to(1, BASE);
}
export async function closeSheet(v = 0) {
  if (!dlg.open) return;
  if (await track.to(0, { stiff: 900, v: -Math.max(0, v) / h })) dlg.close();
}
dlg.addEventListener("cancel", (e) => { if (e.cancelable) { e.preventDefault(); closeSheet(); } });
scrim.addEventListener("click", () => closeSheet());

let start = null, speed, armed = false;
panel.addEventListener("touchstart", (e) => { if (e.touches.length === 1) { start = { y: e.touches[0].clientY, on: false }; speed = new Speed(); } }, { passive: true });
panel.addEventListener("touchmove", (e) => {
  if (!start) return;
  const y = e.touches[0].clientY, dy = y - start.y;
  if (!start.on) {
    if (dy < 6 || inner.scrollTop > 0) { if (Math.abs(dy) > 6) start = null; return; }
    start.on = true; start.y = y; armed = false;
  }
  if (e.cancelable) e.preventDefault();
  speed.add(y);
  const d = Math.max(0, y - start.y);
  track.set(1 - d / h);
  if (armed !== d > h * 0.35) { armed = !armed; tick(); }
}, { passive: false });
const drop = () => {
  if (start?.on) { const v = speed.get(); v > 600 || (armed && v > -200) ? closeSheet(v) : track.to(1, { stiff: 460, v: -v / h }); }
  start = null;
};
panel.addEventListener("touchend", drop); panel.addEventListener("touchcancel", drop);
