import { $, $$, esc, icon, store, toast, native } from "./util.js";
import { tick } from "./motion.js";
import { pref, setPref, setPhone, isDark } from "./views.js";

// 設定画面。値はすべて pref が持ち、ここは並べて見せるだけにする
export const SETTINGS = ":settings";
const mini = (...modes) => `<span class="mini" aria-hidden="true">${modes.map((m) => `<i style="color-scheme:${m}"><u></u><u></u><u></u><u></u><u></u></i>`).join("")}</span>`;
const THEMES = [["light", "ライト", mini("light")], ["dark", "ダーク", mini("dark")], ["", "端末に合わせる", mini("light", "dark")]];
const text = (name, sub) => `<span><b>${name}</b>${sub ? `<small>${sub}</small>` : ""}</span>`;
const flip = (k, ic, name, sub, on) => `<button class="opt" role="switch" aria-checked="${on}" data-set="${k}">${icon(ic)}${text(name, sub)}<i class="sw">${icon("check")}</i></button>`;
const sec = (name, rows) => (rows ? `<h2 class="sec b">${name}</h2><div class="set b"><div class="group">${rows}</div></div>` : "");

function app() {
  const p = setPhone(), latest = store.get("home", {}).app || 0;
  if (!native) return latest && /Android/.test(navigator.userAgent) ? `<a class="opt" href="/mado.apk" download>${icon("save")}${text("アプリを入れる", "Tailscaleがオフのときも、そのまま開けるようになります。")}<em class="go">入れる</em></a>` : "";
  if (!p) return "";
  const state = p.own === undefined ? "" : p.own ? "アプリの中のTailscaleで接続中" : "スマホのTailscaleで接続中";
  return `<button class="opt" data-act="settings">${icon("html")}${text("PCとのつなぎ方", state)}</button>
    <button class="opt" data-act="links">${icon("link")}${text("リンクをこのアプリで開く", p.links ? "" : "次の画面で「リンクを追加」を押し、PCの名前にチェックを入れます。")}<em>${p.links ? "設定済み" : "未設定"}</em></button>` +
    (latest > p.v ? `<a class="opt" href="/mado.apk" download>${icon("save")}${text("新しいバージョンがあります", `1.0.${p.v} から 1.0.${latest} へ。設定は残ります。`)}<em class="go">更新する</em></a>` : `<div class="opt">${icon("info")}${text("バージョン", p.v ? "1.0." + p.v : "")}<em>最新です</em></div>`);
}

const WAYS = { auto: "AIが動いている間だけつなぎます。madoを開いていないときは、15分おきに確かめます。", always: "つないだままにします。すぐ届きますが、電池を多めに使います。", off: "知らせを受け取りません。" };
function news() {
  const p = setPhone(); if (!native || !p?.news) return "";
  const seg = (k, now, list) => `<div class="seg" role="group">${list.map(([v, n]) => `<button data-set="${k}" data-v="${v}" aria-pressed="${String(now) === String(v)}">${n}</button>`).join("")}</div>`;
  return `<div class="opt col">${icon("bell")}${text("知らせの受け取り方", WAYS[p.news])}${seg("news", p.news, [["auto", "おまかせ"], ["always", "いつも"], ["off", "オフ"]])}</div>` +
    (p.mute ? `<button class="opt" data-set="news" data-v="${p.news}">${icon("warn")}${text("通知が止められています", "スマホの設定で、madoの通知を許可してください。")}<em class="go">開く</em></button>` : "") +
    (p.news === "off" ? "" : `<div class="opt col">${icon("run")}${text("終わりを知らせる作業", "これより短い作業は知らせません。質問と許可待ちは、長さに関係なく知らせます。")}${seg("mins", p.mins, [[3, "3分から"], [10, "10分から"], [30, "30分から"]])}</div>`) +
    `<button class="opt" data-act="chooseai">${icon("out")}${text("使っているAIアプリ", "知らせと「AIの様子」から開けるようにします。")}<em>${esc(p.ai || "選ぶ")}</em></button>`;
}

export const settings = {
  changed() {}, // 値を変えた後に呼ぶ。app.js が画面への反映を受け持つ
  was: false,
  draw(s) {
    const tones = store.get("tones", null);
    s.body.innerHTML = `<header class="hero b"><h1>設定</h1></header>
      <h2 class="sec b" id="st">テーマ</h2><div class="themes b" role="radiogroup" aria-labelledby="st">${THEMES.map(([v, name, pic]) => `<button role="radio" aria-checked="${pref.theme === v}" data-set="theme" data-v="${v}">${pic}${name}</button>`).join("")}</div>
      <div class="set b"><div class="group">${tones ? flip("dyn", "color", "壁紙の色を使う", "オフにすると、madoの色になります。", pref.dyn !== false) : ""}
        <div class="opt col">${icon("size")}${text("文字の大きさ")}<div class="step"><button data-set="zoom" data-v="-0.1" aria-label="小さく">−</button><em>${Math.round(pref.zoom * 100)}%</em><button data-set="zoom" data-v="0.1" aria-label="大きく">+</button></div>
          <p class="sample">文書とコードは、この大きさで表示します。</p></div></div></div>` +
      sec("ファイルの表示", `<div class="opt col">${icon("sort")}${text("フォルダの並び順")}<div class="seg" role="group" aria-label="フォルダの並び順">${[["name", "名前順"], ["new", "新しい順"]].map(([v, n]) => `<button data-set="sort" data-v="${v}" aria-pressed="${pref.sort === v}">${n}</button>`).join("")}</div></div>` +
        flip("dots", "eye", "隠しファイルを表示", "名前が . で始まるファイルとフォルダ", pref.dots) + flip("fold", "wrap", "コードの長い行を折り返す", "続きは字下げの位置にそろえます。", pref.fold) + flip("cards", "cards", "幅の広い表をカードで表示", "Markdownの表を、1行ずつ縦に並べます。", !!pref.cards)) +
      sec("AIからの知らせ", news()) +
      sec("アプリと接続", app() + `<div class="opt">${icon("open")}${text("接続先", esc(location.host))}</div>`) +
      sec("このスマホに残した記録", `<button class="opt" data-set="forget">${icon("trash")}${text("閲覧の記録を消す", "最近開いたファイルと、読みかけの位置。PCのファイルは消えません。")}</button>`) + `<div class="fill b"></div>`;
  },
  press(s, el) {
    const k = el.dataset.set, v = el.dataset.v;
    if (k === "forget") {
      if (!el.dataset.sure) { el.dataset.sure = 1; $("b", el).textContent = "もう一度押すと消えます"; tick("firm"); setTimeout(() => { delete el.dataset.sure; $("b", el).textContent = "閲覧の記録を消す"; }, 4000); return; }
      store.set("seen", []); store.set("place", {}); tick(); toast("記録を消しました"); return;
    }
    this.was = isDark(); tick();
    if (k === "news" || k === "mins") return native.send("news", JSON.stringify(k === "news" ? { mode: v } : { mins: +v })); // 値はアプリが持つ。変えた結果は mado.phone で届く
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
