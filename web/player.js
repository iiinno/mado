import { $, esc, ago, base, bytes, rawURL, thumbURL, icon, store, toast, t } from "./util.js";
import { spring, reduced, tick, FAST } from "./motion.js";

// 動画と音声の再生。操作は映像に重ねず、親指の届く下側に並べる。音声は波形そのものが再生位置のつまみになる。
// 動画の映像は、左右を2回たたくと10秒ずつ動き、長押しの間だけ2倍になる。全画面のときだけ操作を映像に重ね、横長なら画面も横にする
const time = (t) => { t = Math.max(0, t | 0); const h = (t / 3600) | 0, m = ((t / 60) | 0) % 60, s = String(t % 60).padStart(2, "0"); return h ? `${h}:${String(m).padStart(2, "0")}:${s}` : `${m}:${s}`; };
const SPEEDS = [1, 1.25, 1.5, 2, 0.5];
let speed = 1, loop = false, carry = false; // 聞き比べの途中で隣のファイルへ移っても、速さと繰り返しと再生を引き継ぐ

export function mount(s, d) {
  const film = d.k === "video", src = esc(rawURL(d.p, d.v)), ib = (cls, attr, name, ic) => `<button class="${cls}" ${attr} aria-label="${name}">${icon(ic)}</button>`;
  const name = `<header><h1>${esc(base(d.p))}</h1><p class="meta">${ago(d.t)} · ${bytes(d.s)}</p></header>`;
  const seek = `<div class="seek"><canvas></canvas><input type="range" min="0" max="1" step="any" value="0" aria-label="${t("再生位置")}"></div>`;
  s.body.innerHTML = `<div class="player ${film ? "film" : "tune"} on">${film
    ? `<div class="pic"><video playsinline preload="metadata" src="${src}" poster="${esc(thumbURL({ p: d.p, t: parseInt(d.v || "0", 36) || 0 }))}"></video><div class="tap"></div><output class="jump" aria-hidden="true"></output></div>${name}`
    : `<div class="card">${name}${seek}<audio preload="metadata" src="${src}"></audio></div>`}
    <div class="ctl">${film ? seek : ""}<span class="now">0:00</span><span class="all">–:––</span>
      <div class="keys">${ib("ib", 'data-act="prev" disabled', t("前のファイル"), "before")}${ib("key", 'data-j="-10"', t("10秒戻る"), "back10")}${ib("key play", "", t("再生"), "play")}${ib("key", 'data-j="10"', t("10秒進む"), "fwd10")}${ib("ib", 'data-act="next" disabled', t("次のファイル"), "after")}</div>
      <div class="tools"><button class="rate"><span>${t("速さ")}</span><b></b></button><button class="loop" aria-pressed="${loop}">${icon("loop")}<span>${t("繰り返す")}</span></button>${film ? ib("full", 'data-act="full"', t("全画面"), "full") : ""}</div></div></div>`;
  const el = $(".player", s.el), v = $("video, audio", el), bar = $("input", el), jump = $(".jump", el), play = $(".play", el), rate = $(".rate", el), again = $(".loop", el), tap = $(".tap", el), wave = drawn($("canvas", el), film);
  let hide = 0, drag = false, last = 0, side = 0, sum = 0, hold = 0, held = false, one = 0, run = 0;
  const show = (on = true) => { el.classList.toggle("on", on); clearTimeout(hide); if (on && !v.paused && !drag) hide = setTimeout(() => show(false), 2600); }; // 隠れるのは全画面のときだけ
  const put = () => { if (!drag && v.duration) bar.value = v.currentTime / v.duration; $(".now", el).textContent = time(drag ? bar.value * v.duration : v.currentTime); };
  const paint = (now) => { cancelAnimationFrame(run); if (s.dead) return; put(); if (wave.draw(+bar.value, !v.paused && !v.ended, now) || !v.paused) run = requestAnimationFrame(paint); };
  const wake = () => { cancelAnimationFrame(run); run = requestAnimationFrame(paint); };
  const flip = () => { v.paused ? v.play().catch(() => {}) : v.pause(); tick(); };
  const skip = (n) => {
    v.currentTime = Math.min(v.duration || 0, Math.max(0, v.currentTime + n)); wake(); tick();
    if (!jump) return;
    const same = Math.sign(n) === side && performance.now() - last < 900; sum = same ? sum + Math.abs(n) : Math.abs(n); side = Math.sign(n); last = performance.now();
    jump.textContent = `${n < 0 ? "−" : "+"}${t("{n}秒", { n: sum })}`; jump.className = "jump " + (n < 0 ? "l" : "r");
    if (!reduced()) jump.animate([{ opacity: 0, scale: 0.8 }, { opacity: 1, scale: 1, offset: 0.2 }, { opacity: 1, scale: 1, offset: 0.7 }, { opacity: 0, scale: 1 }], 800); else jump.animate([{ opacity: 1 }, { opacity: 0 }], 800);
  };
  const pace = () => { v.playbackRate = v.defaultPlaybackRate = speed; $("b", rate).textContent = speed + "×"; rate.setAttribute("aria-label", `${t("再生の速さ")} ${speed}×`); rate.classList.toggle("set", speed !== 1); };
  play.onclick = () => { flip(); show(); };
  for (const b of el.querySelectorAll("[data-j]")) b.onclick = () => { skip(+b.dataset.j); show(); };
  for (const b of el.querySelectorAll('[data-act="prev"], [data-act="next"]')) b.addEventListener("click", () => { carry = !v.paused; });
  rate.onclick = () => { speed = SPEEDS[(SPEEDS.indexOf(speed) + 1) % SPEEDS.length]; pace(); tick(); show(); };
  again.onclick = () => { v.loop = loop = !loop; again.setAttribute("aria-pressed", loop); tick(); show(); };
  pace(); v.loop = loop;
  bar.oninput = () => { if (!drag) tick(); drag = true; clearTimeout(hide); wake(); };
  bar.onchange = () => { v.currentTime = bar.value * (v.duration || 0); drag = false; show(); wake(); };
  if (tap) {
    tap.addEventListener("pointerdown", () => { held = false; hold = setTimeout(() => { if (v.paused) return; held = true; v.playbackRate = 2; jump.className = "jump c"; jump.textContent = t("2倍で再生中"); jump.style.opacity = 1; tick("firm"); }, 420); });
    const off = () => { clearTimeout(hold); if (held) { v.playbackRate = speed; jump.style.opacity = ""; } };
    for (const n of ["pointerup", "pointercancel", "pointerleave"]) tap.addEventListener(n, off);
    tap.addEventListener("click", (e) => {
      if (held) { held = false; return; }
      const r = tap.getBoundingClientRect(), x = (e.clientX - r.left) / r.width, where = x < 0.36 ? -1 : x > 0.64 ? 1 : 0, t = performance.now();
      if (where && t - one < 320) { clearTimeout(tap.wait); one = t; return skip(where * 10); }
      one = t; clearTimeout(tap.wait); tap.wait = setTimeout(() => (el.closest(".full") ? show(!el.classList.contains("on")) : flip()), where ? 260 : 0); // 2回目が来るかを少し待つ
    });
    tap.addEventListener("contextmenu", (e) => e.preventDefault());
  }
  v.addEventListener("loadedmetadata", () => {
    $(".all", el).textContent = time(v.duration); if (film) el.style.setProperty("--ratio", v.videoWidth / v.videoHeight || 1.78);
    const at = store.get("play", {})[d.p]; if (at > 5 && at < v.duration * 0.95) { v.currentTime = at; toast(t("{time}から再生します", { time: time(at) })); }
    if (!film && d.s < 16e6 && v.duration < 1800) peaks(rawURL(d.p, d.v)).then((p) => { wave.set(p); wake(); }, () => {}); // 波形がなくても、線のつまみで動かせる
    wake();
  });
  for (const n of ["timeupdate", "seeked"]) v.addEventListener(n, () => v.paused && wake());
  const state = () => { play.innerHTML = icon(v.paused ? "play" : "pause"); play.setAttribute("aria-label", v.paused ? t("再生") : t("一時停止")); play.classList.toggle("go", !v.paused); if (!reduced()) play.firstChild.animate([{ scale: 0.5 }, { scale: 1 }], spring(FAST.stiff, FAST.damp)); show(); wake(); };
  v.addEventListener("play", state); v.addEventListener("pause", state); v.addEventListener("ended", () => show());
  v.addEventListener("waiting", () => el.classList.add("slow")); for (const n of ["playing", "seeked", "canplay"]) v.addEventListener(n, () => el.classList.remove("slow"));
  s.turnWide = () => v.videoWidth > v.videoHeight;
  s.sides = (prev, next) => { $('[data-act="prev"]', el).disabled = !prev; $('[data-act="next"]', el).disabled = !next; };
  // 隣から移ってきたときは、画面が表に出てから鳴らす
  s.onResume = () => { if (carry) { carry = false; v.play().catch(() => {}); } }; if (!s.peek && s.live) s.onResume();
  const keep = () => { if (!v.duration) return; const all = store.get("play", {}); delete all[d.p]; if (v.currentTime > 5 && v.currentTime < v.duration * 0.95) all[d.p] = Math.floor(v.currentTime); store.set("play", Object.fromEntries(Object.entries(all).slice(-40))); };
  const size = new ResizeObserver(wake); size.observe($(".seek", el));
  document.addEventListener("visibilitychange", keep); s.off.push(() => { document.removeEventListener("visibilitychange", keep); clearTimeout(hide); cancelAnimationFrame(run); size.disconnect(); });
  return { media: v, keep };
}

// 音の大きさを、時間の順に並べる。8kHzに落として読むので、長い録音でもメモリを使いすぎない
async function peaks(url, n = 600) {
  const res = await fetch(url); if (!res.ok) throw new Error(res.status);
  const sound = await new OfflineAudioContext(1, 1, 8000).decodeAudioData(await res.arrayBuffer()), x = sound.getChannelData(0), out = new Float32Array(n);
  for (let i = 0; i < x.length; i++) { const k = ((i / x.length) * n) | 0, a = Math.abs(x[i]); if (a > out[k]) out[k] = a; }
  const top = Math.max(...out);
  return top > 0.001 ? out.map((a) => a / top) : null; // 無音は線のままにする
}

// 再生位置の絵。波形があれば棒、なければ M3 Expressive の波打つ線で、再生した分を濃く塗る。draw は、まだ動きの途中なら true を返す
const REST = 0.3; // まだ再生していない分の濃さ
function drawn(cv, thin) {
  const c = cv.getContext("2d"); let amp = 0, grow = 0, shift = 0, was = 0, bars = null;
  const line = (x0, x1, y, high, long) => { c.beginPath(); for (let x = x0; x <= x1; x += 2) { const q = y + Math.sin(((x + shift) / long) * Math.PI * 2) * high; x === x0 ? c.moveTo(x, q) : c.lineTo(x, q); } c.stroke(); };
  return {
    set(p) { bars = p; },
    draw(at, on, now = performance.now()) {
      const W = cv.clientWidth, H = cv.clientHeight, k = devicePixelRatio || 1, dt = Math.min(50, now - was), calm = reduced(); was = now; if (!W || !H) return false;
      if (cv.width !== Math.round(W * k) || cv.height !== Math.round(H * k)) { cv.width = Math.round(W * k); cv.height = Math.round(H * k); }
      const ease = (a, b) => (calm || Math.abs(b - a) < 0.01 ? b : a + (b - a) * (1 - Math.exp(-dt / 110)));
      amp = ease(amp, on ? 1 : 0); if (bars) grow = ease(grow, 1); if (on && !calm) shift -= dt * 0.03;
      const x = 3 + at * (W - 6), y = H / 2;
      c.setTransform(k, 0, 0, k, 0, 0); c.clearRect(0, 0, W, H); c.lineCap = "round"; c.fillStyle = c.strokeStyle = getComputedStyle(cv).color;
      if (bars) {
        const n = Math.floor(W / 7), room = (H - 8) * grow;
        for (let i = 0; i < n; i++) {
          let a = 0; for (let j = Math.floor((i / n) * bars.length); j < ((i + 1) / n) * bars.length; j++) a = Math.max(a, bars[j]);
          const q = (i + 0.5) * (W / n), h = Math.max(4, a * room); if (Math.abs(q - x) < 5) continue; // つまみの周りは空ける
          c.globalAlpha = q < x ? 1 : REST; c.beginPath(); c.roundRect(q - 2, y - h / 2, 4, h, 2); c.fill();
        }
      } else {
        c.lineWidth = thin ? 5 : 8; c.globalAlpha = REST; if (x + 10 < W - 4) { c.beginPath(); c.moveTo(x + 10, y); c.lineTo(W - 4, y); c.stroke(); }
        c.globalAlpha = 1; if (x > 14) line(4, x - 10, y, amp * (thin ? 4 : 14), thin ? 36 : 56);
      }
      c.globalAlpha = 1;
      const h = bars ? H : thin ? 28 : 56; c.beginPath(); c.roundRect(x - 2, y - h / 2, 4, h, 2); c.fill();
      return (amp !== (on ? 1 : 0)) || (!!bars && grow !== 1);
    },
  };
}
