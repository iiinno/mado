import { $, esc, base, bytes, rawURL, thumbURL, icon, store, toast, t } from "./util.js";
import { spring, reduced, tick, FAST } from "./motion.js";

// 動画の再生。左右を2回たたくと10秒ずつ動き、長押しの間だけ2倍になる。全画面にすると、横長の動画は画面も横になる
const time = (t) => { t = Math.max(0, t | 0); const h = (t / 3600) | 0, m = ((t / 60) | 0) % 60, s = String(t % 60).padStart(2, "0"); return h ? `${h}:${String(m).padStart(2, "0")}:${s}` : `${m}:${s}`; };
const SPEEDS = [1, 1.25, 1.5, 2, 0.5];

export function mount(s, d, full) {
  s.body.innerHTML = `<div class="film on"><video playsinline preload="metadata" src="${esc(rawURL(d.p, d.v))}" poster="${esc(thumbURL({ p: d.p, t: parseInt(d.v || "0", 36) || 0 }))}"></video><div class="tap" role="button" aria-label="${t("操作を出す")}"></div><output class="jump" aria-hidden="true"></output>
    <div class="ctl"><button class="ib full" data-act="full" aria-label="${t("全画面")}">${icon("full")}</button>
      <div class="mid"><button class="ib" data-j="-10" aria-label="${t("10秒戻る")}">${icon("back10")}</button><button class="play" aria-label="${t("再生")}">${icon("play")}</button><button class="ib" data-j="10" aria-label="${t("10秒進む")}">${icon("fwd10")}</button></div>
      <div class="low"><span class="now">0:00</span><input type="range" min="0" max="1" step="any" value="0" aria-label="${t("再生位置")}"><span class="all">–:––</span><button class="rate" aria-label="${t("再生の速さ")}">1×</button></div></div></div>
    <p class="meta film-note">${esc(base(d.p))} · ${bytes(d.s)}</p>`;
  const el = $(".film", s.el), v = $("video", el), bar = $("input", el), jump = $(".jump", el), play = $(".play", el), rate = $(".rate", el), tap = $(".tap", el);
  let hide = 0, drag = false, last = 0, side = 0, sum = 0, hold = 0, held = false, one = 0;
  const show = (on = true) => { el.classList.toggle("on", on); clearTimeout(hide); if (on && !v.paused && !drag) hide = setTimeout(() => show(false), 2600); };
  const put = () => { if (drag || !v.duration) return; bar.value = v.currentTime / v.duration; paint(); };
  const paint = () => { const at = +bar.value; bar.style.setProperty("--at", at); const b = v.buffered; bar.style.setProperty("--got", b.length ? b.end(b.length - 1) / v.duration : 0); $(".now", el).textContent = time(at * v.duration); };
  const flip = () => { v.paused ? v.play().catch(() => {}) : v.pause(); tick(); };
  const skip = (n) => {
    v.currentTime = Math.min(v.duration || 0, Math.max(0, v.currentTime + n)); put(); tick();
    const same = Math.sign(n) === side && performance.now() - last < 900; sum = same ? sum + Math.abs(n) : Math.abs(n); side = Math.sign(n); last = performance.now();
    jump.textContent = `${n < 0 ? "−" : "+"}${t("{n}秒", { n: sum })}`; jump.className = "jump " + (n < 0 ? "l" : "r");
    if (!reduced()) jump.animate([{ opacity: 0, scale: 0.8 }, { opacity: 1, scale: 1, offset: 0.2 }, { opacity: 1, scale: 1, offset: 0.7 }, { opacity: 0, scale: 1 }], 800); else jump.animate([{ opacity: 1 }, { opacity: 0 }], 800);
  };
  play.onclick = () => { flip(); show(); };
  for (const b of el.querySelectorAll("[data-j]")) b.onclick = () => { skip(+b.dataset.j); show(); };
  rate.onclick = () => { v.playbackRate = SPEEDS[(SPEEDS.indexOf(v.playbackRate) + 1) % SPEEDS.length] || 1; rate.textContent = v.playbackRate + "×"; tick(); show(); };
  bar.oninput = () => { drag = true; clearTimeout(hide); paint(); };
  bar.onchange = () => { v.currentTime = bar.value * v.duration; drag = false; show(); };
  tap.addEventListener("pointerdown", () => { held = false; hold = setTimeout(() => { if (v.paused) return; held = true; el.dataset.was = v.playbackRate; v.playbackRate = 2; jump.className = "jump c"; jump.textContent = t("2倍で再生中"); jump.style.opacity = 1; tick("firm"); }, 420); });
  const off = () => { clearTimeout(hold); if (held) { v.playbackRate = +el.dataset.was; jump.style.opacity = ""; } };
  for (const n of ["pointerup", "pointercancel", "pointerleave"]) tap.addEventListener(n, off);
  tap.addEventListener("click", (e) => {
    if (held) { held = false; return; }
    const r = tap.getBoundingClientRect(), x = (e.clientX - r.left) / r.width, where = x < 0.36 ? -1 : x > 0.64 ? 1 : 0, t = performance.now();
    if (where && t - one < 320) { clearTimeout(tap.wait); one = t; return skip(where * 10); }
    one = t; clearTimeout(tap.wait); tap.wait = setTimeout(() => show(!el.classList.contains("on")), where ? 260 : 0); // 2回目が来るかを少し待つ
  });
  tap.addEventListener("contextmenu", (e) => e.preventDefault());
  v.addEventListener("loadedmetadata", () => {
    $(".all", el).textContent = time(v.duration); el.style.setProperty("--ratio", v.videoWidth / v.videoHeight || 1.78);
    const at = store.get("play", {})[d.p]; if (at > 5 && at < v.duration * 0.95) { v.currentTime = at; toast(t("{time}から再生します", { time: time(at) })); }
    put();
  });
  v.addEventListener("timeupdate", put); v.addEventListener("progress", put);
  const state = () => { play.innerHTML = icon(v.paused ? "play" : "pause"); play.setAttribute("aria-label", v.paused ? t("再生") : t("一時停止")); play.classList.toggle("go", !v.paused); if (!reduced()) play.firstChild.animate([{ scale: 0.5 }, { scale: 1 }], spring(FAST.stiff, FAST.damp)); show(); };
  v.addEventListener("play", state); v.addEventListener("pause", state); v.addEventListener("ended", () => show());
  v.addEventListener("waiting", () => el.classList.add("slow")); for (const n of ["playing", "seeked", "canplay"]) v.addEventListener(n, () => el.classList.remove("slow"));
  s.turnWide = () => v.videoWidth > v.videoHeight;
  const keep = () => { if (!v.duration) return; const all = store.get("play", {}); delete all[d.p]; if (v.currentTime > 5 && v.currentTime < v.duration * 0.95) all[d.p] = Math.floor(v.currentTime); store.set("play", Object.fromEntries(Object.entries(all).slice(-40))); };
  document.addEventListener("visibilitychange", keep); s.off.push(() => { document.removeEventListener("visibilitychange", keep); clearTimeout(hide); });
  return { media: v, keep };
}
