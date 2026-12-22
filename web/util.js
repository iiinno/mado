import EN from "./en.js";

const BUILD = document.body.dataset.build;
export const ja = /^ja\b/i.test(navigator.language || "");
export const lang = ja ? "ja" : "en";
export function t(s, v) {
  let out = ja ? s : (EN[s] ?? s);
  if (Array.isArray(out)) {
    const n = v && ("n" in v ? v.n : Object.values(v).find((x) => typeof x === "number"));
    out = n === 1 ? out[0] : out[1];
  }
  return v ? out.replace(/\{(\w+)\}/g, (_, k) => (typeof v[k] === "number" ? v[k].toLocaleString(lang) : v[k] ?? "")) : out;
}
document.documentElement.lang = lang;
if (!ja) {
  const st = document.documentElement.style;
  st.setProperty("--chart-wait", JSON.stringify(t("図を用意しています")));
  st.setProperty("--chart-raw", JSON.stringify(t("図の部品がまだ届いていません。元の文字を表示しています")));
}
export const asset = (p) => (p.startsWith("vendor/") ? "/v/" + document.body.dataset.vendor + p.slice(6) : `/a/${BUILD}/${p}`);
export const $ = (s, el = document) => el.querySelector(s);
export const $$ = (s, el = document) => [...el.querySelectorAll(s)];
// Androidアプリの中で動いているときだけ使える、端末側への頼みごと。アプリはこの画面だけに渡し、開いたHTMLには渡さない
const line = window.madoNative, asks = new Map();
export const native = line && {
  send(type, data = "") { line.postMessage(JSON.stringify({ type, data })); },
  ask(type) { return new Promise((ok) => { asks.set(type, ok); this.send(type); }); },
};
if (line) line.onmessage = (e) => { const m = JSON.parse(e.data); asks.get(m.type)?.(m.data); asks.delete(m.type); };
const ESC = { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" };
export const esc = (s) => String(s).replace(/[&<>"']/g, (c) => ESC[c]);
export const encPath = (p) => p.split("/").map(encodeURIComponent).join("/");
export const base = (p) => p.slice(p.lastIndexOf("/") + 1) || "/";
export const dirname = (p) => { const d = p.slice(0, p.lastIndexOf("/")); return /^([A-Za-z]:)?$/.test(d) ? d + "/" : d; };
// Windowsの C:/Users/me は、URLの中では /C:/Users/me と書く
const slash = (p) => (p[0] === "/" ? "" : "/") + encPath(p);
// ファイルの場所と短いURLの対応。決まりは link.go と同じで、/mado/web/app.js:300、/~/ホームの中、/f/絶対パス の3つの形がある
const { home: HOME, projects: PROJECTS } = document.body.dataset, TAKEN = document.body.dataset.taken.split(" ");
// アプリの版。0.1.0 は 100000、そこから3つ先のコミットは 100003 (Makefile)
export const ver = (code) => { const n = Math.floor(code / 1000); return `${Math.floor(n / 1e4)}.${Math.floor(n / 100) % 100}.${n % 100}` + (code % 1000 ? `+${code % 1000}` : ""); };
const under = (dir, p) => (!dir ? null : p === dir ? "" : p.startsWith(dir + "/") ? p.slice(dir.length + 1) : null);
export function urlOf(p, line) {
  const own = under(PROJECTS, p), rest = under(HOME, p);
  const u = own && !TAKEN.includes(own.split("/")[0]) ? "/" + encPath(own) : rest === null ? "/f" + slash(p) : rest ? "/~/" + encPath(rest) : "/~";
  return u + (line ? ":" + line : "");
}
// 開発サーバーの画面は、ファイルの場所の代わりに「:5173」という鍵で表す。設定画面の「:settings」と同じく、: で始まるものはファイルではない
export const isFile = (p) => !!p && p[0] !== ":";
export const localOf = (s) => { const m = s.match(/^https?:\/\/(?:localhost|127\.0\.0\.1|0\.0\.0\.0|\[::1\]):(\d+)(.*)$/); return m && `/localhost:${m[1]}${m[2]}`; };
export function pathOf(pathname) {
  const [, raw, line] = pathname.match(/^(.*?)(?::(\d+))?$/s), all = decodeURIComponent(raw).replace(/\/+$/, "").slice(1), at = all.indexOf("/");
  const first = at < 0 ? all : all.slice(0, at), rest = at < 0 ? "" : all.slice(at);
  const path = first === "f" ? (HOME[0] === "/" ? rest || "/" : rest.slice(1).replace(/^[A-Za-z]:$/, "$&/")) : first === "~" ? HOME + rest : !first || !PROJECTS || TAKEN.includes(first) ? "" : PROJECTS + "/" + all;
  return { path, line: path && line ? +line : 0 };
}
export const rawURL = (p, v) => "/raw" + slash(p) + (v ? "?v=" + v : "");
export const thumbURL = (e) => `/thumb?p=${encodeURIComponent(e.p)}&v=${e.t.toString(36)}`;
export const icon = (n) => `<svg aria-hidden="true"><use href="#i-${n}"/></svg>`;
export const byName = new Intl.Collator(lang, { numeric: true, sensitivity: "base" });
export const store = {
  get(k, d) { try { return JSON.parse(localStorage.getItem(k)) ?? d; } catch { return d; } },
  set(k, v) { try { localStorage.setItem(k, JSON.stringify(v)); } catch { /* 容量切れなら覚えないだけ */ } },
};
export function ago(t0) {
  const s = (Date.now() - t0) / 1000, d = new Date(t0), now = new Date();
  if (s < 60) return t("たった今");
  if (s < 3600) return t("{n}分前", { n: Math.floor(s / 60) });
  if (s < 86400 && d.getDate() === now.getDate()) return t("{n}時間前", { n: Math.floor(s / 3600) });
  const y = new Date(now); y.setDate(y.getDate() - 1);
  if (d.toDateString() === y.toDateString()) return t("昨日 {time}", { time: d.toLocaleTimeString(lang, ja ? { hour: "2-digit", minute: "2-digit" } : { hour: "numeric", minute: "2-digit" }) });
  if (!ja) return d.toLocaleDateString("en", d.getFullYear() === now.getFullYear() ? { month: "short", day: "numeric" } : { year: "numeric", month: "short", day: "numeric" });
  return (d.getFullYear() === now.getFullYear() ? "" : d.getFullYear() + "年") + `${d.getMonth() + 1}月${d.getDate()}日`;
}
export function bytes(n) {
  for (const u of ["B", "KB", "MB", "GB"]) { if (n < 1000 || u === "GB") return (u === "B" ? n : n.toFixed(n < 10 ? 1 : 0)) + " " + u; n /= 1024; }
}
let toastTimer;
// 出す長さは、読む速さ(1分に500字)に合わせる。現れてから文字を入れると、読み上げにも伝わる
export function toast(msg) {
  const t = $("#toast"); t.textContent = "";
  if (t.matches(":popover-open")) t.hidePopover(); t.showPopover(); // 検索やのぞき見の上にも出す
  t.textContent = msg; t.classList.add("on");
  clearTimeout(toastTimer); toastTimer = setTimeout(() => t.classList.remove("on"), Math.min(10000, Math.max(3000, 1200 + msg.length * 120)));
}

export class Fail extends Error { constructor(msg, status) { super(msg); this.status = status; } }
// PCに何かを頼むときの印。ほかのサイトのページからは付けられない
export const post = (path, body) => api(path, { method: "POST", headers: { "X-Mado": "1", "Content-Type": "application/json" }, body: JSON.stringify(body) });
export const AWAY = native ? t("PCの電源が入っていて、スリープしていないか確かめてください。") : t("スマホのTailscaleがオンか、PCがスリープしていないか確かめてください。");
export const away = (e) => [0, 502, 503, 504].includes(e.status); // PCか、PCのmadoに届いていない
const endDot = (s) => (ja ? s.replace(/([^。、!?)])$/, "$1。") : s.replace(/([^.!?)])$/, "$1."));
// 人に見せる文。madoが書いた文だけを出し、部品や中継が出した英語は見せない
export const why = (e) => (e instanceof Fail ? (e.status === 0 ? t("PCに接続できません。{msg}", { msg: endDot(e.message) }) : endDot(e.message)) : /import|fetch/i.test(e.message) ? t("PCに接続できません。{msg}", { msg: AWAY }) : t("madoの中で誤りが起きました。開き直しても続くときは、不具合です。"));
export async function api(path, how) {
  let res; const stop = new AbortController(), timer = setTimeout(() => stop.abort(), 30000); // 眠っているPCは、断りもせず黙ったままになる
  try { res = await fetch(path, { ...how, signal: stop.signal }); } catch { throw new Fail(AWAY, 0); } finally { clearTimeout(timer); }
  if (!res.ok) { const s = (await res.text().catch(() => "")).trim(); throw new Fail(!s || s[0] === "<" ? t("PCのmadoが応答していません。再起動の途中かもしれません。") : s, res.status); }
  return res.json().catch(() => { throw new Fail(t("PCのmadoとは違う返事が届きました。"), 502); });
}
// 読んだものは覚えておく。鍵 → Promise を新しい順に40件まで
const docs = new Map();
export function getDoc(p, { source = false, fresh = false } = {}) {
  const k = (source ? "s:" : "") + p;
  let hit = fresh ? null : docs.get(k);
  docs.delete(k);
  if (!hit) {
    hit = api(`/api/doc?p=${encodeURIComponent(p)}${source ? "&source" : ""}`);
    hit.catch(() => docs.get(k) === hit && docs.delete(k));
  }
  docs.set(k, hit);
  if (docs.size > 40) docs.delete(docs.keys().next().value);
  return hit;
}
