import { $, $$, esc, icon, store, toast, native, ver, t } from "./util.js";
import { tick } from "./motion.js";
import { pref, setPref, setPhone, isDark } from "./views.js";

// 設定画面。値はすべて pref が持ち、ここは並べて見せるだけにする
export const SETTINGS = ":settings";
const mini = (...modes) => `<span class="mini" aria-hidden="true">${modes.map((m) => `<i style="color-scheme:${m}"><u></u><u></u><u></u><u></u><u></u></i>`).join("")}</span>`;
const THEMES = [["light", t("ライト"), mini("light")], ["dark", t("ダーク"), mini("dark")], ["", t("端末に合わせる"), mini("light", "dark")]];
const text = (name, sub) => `<span><b>${name}</b>${sub ? `<small>${sub}</small>` : ""}</span>`;
const flip = (k, ic, name, sub, on) => `<button class="opt" role="switch" aria-checked="${on}" data-set="${k}">${icon(ic)}${text(name, sub)}<i class="sw">${icon("check")}</i></button>`;
const sec = (name, rows) => (rows ? `<h2 class="sec b">${name}</h2><div class="set b"><div class="group">${rows}</div></div>` : "");

function app() {
  const p = setPhone(), latest = store.get("home", {}).app || 0;
  if (!native) return latest && /Android/.test(navigator.userAgent) ? `<a class="opt" href="/mado.apk" download>${icon("save")}${text(t("アプリを入れる"), t("Tailscaleがオフのときも、そのまま開けるようになります。"))}<em class="go">${t("入れる")}</em></a>` : "";
  if (!p) return "";
  const state = p.own === undefined ? "" : p.own ? t("アプリの中のTailscaleで接続中") : t("スマホのTailscaleで接続中");
  return `<button class="opt" data-act="settings">${icon("wide")}${text(t("PCとのつなぎ方"), state)}</button>
    <button class="opt" data-act="links">${icon("link")}${text(t("リンクをこのアプリで開く"), p.links ? "" : t("次の画面で「リンクを追加」を押し、*.ts.net にチェックを入れます。"))}<em>${p.links ? t("設定済み") : t("未設定")}</em></button>` +
    (latest > p.v ? `<a class="opt" href="/mado.apk" download>${icon("save")}${text(t("新しいバージョンがあります"), t("{from} から {to} へ。設定は残ります。", { from: ver(p.v), to: ver(latest) }))}<em class="go">${t("更新する")}</em></a>` : `<div class="opt">${icon("info")}${text(t("バージョン"), p.v ? ver(p.v) : "")}<em>${t("最新です")}</em></div>`);
}

const WAYS = { auto: t("AIを使っている間だけつなぎます。それ以外は、15分おきに確かめます。"), always: t("つないだままにします。すぐ届きますが、電池を多めに使います。"), off: t("知らせを受け取りません。") };
function news() {
  const p = setPhone(); if (!native || !p?.news) return "";
  const seg = (k, now, list) => `<div class="seg" role="group">${list.map(([v, n]) => `<button data-set="${k}" data-v="${v}" aria-pressed="${String(now) === String(v)}">${n}</button>`).join("")}</div>`;
  return `<div class="opt col">${icon("bell")}${text(t("知らせの受け取り方"), WAYS[p.news])}${seg("news", p.news, [["auto", t("おまかせ")], ["always", t("いつも")], ["off", t("オフ")]])}</div>` +
    (p.mute ? `<button class="opt" data-set="news" data-v="${p.news}">${icon("warn")}${text(t("通知が止められています"), t("スマホの設定で、madoの通知を許可してください。"))}<em class="go">${t("開く")}</em></button>` : "") +
    `<button class="opt" data-act="chooseai">${icon("out")}${text(t("使っているAIアプリ"), t("知らせと「AIから」の画面で開けるようにします。"))}<em>${esc(p.ai || t("選ぶ"))}</em></button>`;
}

export const settings = {
  changed() {}, // 値を変えた後に呼ぶ。app.js が画面への反映を受け持つ
  was: false,
  draw(s) {
    const tones = store.get("tones", null);
    s.body.innerHTML = `<header class="hero b"><h1>${t("設定")}</h1></header>
      <h2 class="sec b" id="st">${t("テーマ")}</h2><div class="themes b" role="radiogroup" aria-labelledby="st">${THEMES.map(([v, name, pic]) => `<button role="radio" aria-checked="${pref.theme === v}" data-set="theme" data-v="${v}">${pic}${name}</button>`).join("")}</div>
      <div class="set b"><div class="group">${tones ? flip("dyn", "color", t("壁紙の色を使う"), t("オフにすると、madoの色になります。"), pref.dyn !== false) : ""}
        <div class="opt col">${icon("size")}${text(t("文字の大きさ"))}<div class="step"><button data-set="zoom" data-v="-0.1" aria-label="${t("小さく")}">−</button><em>${Math.round(pref.zoom * 100)}%</em><button data-set="zoom" data-v="0.1" aria-label="${t("大きく")}">+</button></div>
          <p class="sample">${t("文書とコードは、この大きさで表示します。")}</p></div></div></div>` +
      sec(t("ファイルの表示"), `<div class="opt col">${icon("sort")}${text(t("フォルダの並び順"))}<div class="seg" role="group" aria-label="${t("フォルダの並び順")}">${[["name", t("名前順")], ["new", t("新しい順")]].map(([v, n]) => `<button data-set="sort" data-v="${v}" aria-pressed="${pref.sort === v}">${n}</button>`).join("")}</div></div>` +
        flip("dots", "eye", t("隠しファイルを表示"), t("名前が . で始まるファイルとフォルダ"), pref.dots) + flip("fold", "wrap", t("コードの長い行を折り返す"), t("続きは字下げの位置にそろえます。"), pref.fold) + flip("cards", "cards", t("幅の広い表をカードで表示"), t("Markdownの表を、1行ずつ縦に並べます。"), !!pref.cards)) +
      sec(t("AIからの知らせ"), news()) +
      sec(t("アプリと接続"), app() + `<div class="opt">${icon("server")}${text(t("接続先"), esc(location.host))}</div>`) +
      sec(t("このスマホに残した記録"), `<button class="opt" data-set="forget">${icon("trash")}${text(t("閲覧の記録を消す"), t("最近開いたファイルと、読みかけの位置。PCのファイルは消えません。"))}</button>`) + `<div class="fill b"></div>`;
  },
  press(s, el) {
    const k = el.dataset.set, v = el.dataset.v;
    if (k === "forget") {
      if (!el.dataset.sure) { el.dataset.sure = 1; $("b", el).textContent = t("もう一度押すと消えます"); tick("firm"); setTimeout(() => { delete el.dataset.sure; $("b", el).textContent = t("閲覧の記録を消す"); }, 4000); return; }
      store.set("seen", []); store.set("place", {}); tick(); toast(t("記録を消しました")); return;
    }
    this.was = isDark(); tick();
    if (k === "news") return native.send("news", JSON.stringify({ mode: v })); // 値はアプリが持つ。変えた結果は mado.phone で届く
    if (k === "zoom") { setPref("zoom", Math.min(2, Math.max(0.7, Math.round((pref.zoom + +v) * 10) / 10))); $(".step em", s.el).textContent = Math.round(pref.zoom * 100) + "%"; return; }
    if (v !== undefined) {
      if (pref[k] === v) return;
      const mark = el.role === "radio" ? "aria-checked" : "aria-pressed";
      for (const x of $$(`[data-set="${k}"]`, s.el)) x.setAttribute(mark, x === el);
      pref[k] = v;
    } else { const on = el.getAttribute("aria-checked") !== "true"; el.setAttribute("aria-checked", on); pref[k] = on; }
    store.set("pref", pref); this.changed(k, el);
  },
};
