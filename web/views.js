import { $, $$, asset, esc, base, dirname, urlOf, rawURL, thumbURL, icon, byName, store, ago, bytes, toast, api, getDoc, native, localOf, why, Fail, AWAY, ja, lang, t } from "./util.js";
import { flip, spring, reduced, still, settleTap } from "./motion.js";
import { badge } from "./shapes.js";
import { brief, desk } from "./desk.js";

export const HOME = document.body.dataset.home;
let NAMES = store.get("home", {}).names || {};
export const placeName = (p) => NAMES[p];
export const short = (p) => NAMES[p] ? NAMES[p] : p === HOME ? t("ホーム") : p.startsWith(HOME + "/") ? p.slice(HOME.length + 1) : p;

export const pref = Object.assign({ theme: "", sort: "name", fold: true, zoom: 1, dots: false, grid: {} }, store.get("pref", {}));
export function setPref(k, v) { pref[k] = v; store.set("pref", pref); applyPref(); }
export const applyPref = () => { const st = document.documentElement.style; st.setProperty("--zoom", pref.zoom); st.colorScheme = pref.theme; };
export const night = matchMedia("(prefers-color-scheme: dark)");
export const isDark = () => (pref.theme ? pref.theme === "dark" : night.matches);

export const PICTURED = new Set(["image", "html", "video"]); // 小さな絵を出せる種類
// 区切りのない長い名前は途中で折れる。拡張子だけが次の行に落ちたり、割れたりしないように、末尾を1つにしておく
const whole = (n) => { const m = n.length > 24 && n.match(/^(.+?)(.{0,4}\.\w{1,5})$/s); return m ? `${esc(m[1])}<span class="nb">${esc(m[2])}</span>` : esc(n); };
// class="b" は、一覧が割れるときに1枚ずつ動く帯。すき間なく並び、背景を持つ
export function row(e, { where = false, within = "", terms = [], title = "" } = {}) {
  const n = title || base(e.p), at = terms.map((t) => [n.toLowerCase().indexOf(t), t.length]).find(([i]) => i >= 0);
  const name = at ? esc(n.slice(0, at[0])) + "<mark>" + esc(n.slice(at[0], at[0] + at[1])) + "</mark>" + esc(n.slice(at[0] + at[1])) : whole(n);
  const pic = e.k === "image" || e.k === "video" ? `<img class="th" src="${esc(thumbURL(e))}" alt="" loading="lazy" decoding="async">` : badge(e.k);
  const sub = within ? `${ago(e.t)} · ${esc(inside(within, dirname(e.p)))}` : where ? `${ago(e.t)} · ${n !== base(e.p) ? esc(base(e.p)) + " · " : ""}${esc(spot(dirname(e.p)))}` : e.k === "dir" ? ago(e.t) : `${ago(e.t)} · ${bytes(e.s)}`;
  return `<a class="row b${n[0] === "." ? " dot" : ""}" href="${esc(urlOf(e.p))}" data-p="${esc(e.p)}" data-k="${e.k}">${pic}<span><b>${name}</b><small>${e.k === "dir" ? `<i class="sr">${t("フォルダ")} </i>` : ""}${sub}</small></span></a>`;
}
// プロジェクトの中での場所。長いときは、見分けの付く末尾を残して途中を省く
function inside(root, dir) {
  return dir.length <= root.length ? (dir === root ? t("直下") : short(dir)) : tail(dir.slice(root.length + 1));
}
// トップ画面のフォルダからの場所。置き場の名前は、どの行でも同じなので省く
const PROJECTS = document.body.dataset.projects;
function spot(dir) {
  const at = Object.keys(NAMES).filter((p) => p !== HOME && dir.startsWith(p + "/")).sort((a, b) => b.length - a.length)[0];
  return tail(at ? (at === PROJECTS ? "" : NAMES[at] + "/") + dir.slice(at.length + 1) : short(dir));
}
const wide = (s) => [...s].reduce((n, c) => n + (c > "\u2fff" ? 2 : 1), 0); // 全角は2と数える
function tail(path) {
  const [first, ...rest] = path.split("/"), max = innerWidth < 400 ? 26 : 32; let n = rest.length;
  while (n > 1 && wide([first, ...rest.slice(-n)].join("/")) > max) n--;
  return [first, ...(n < rest.length ? ["…"] : []), ...(n ? rest.slice(-n) : [])].join("/");
}
export function crumbs(p, self = true) {
  const root = p === HOME || p.startsWith(HOME + "/") ? HOME : "";
  let at = root;
  const links = root ? [`<a href="${esc(urlOf(root))}" data-p="${esc(root)}">${t("ホーム")}</a>`] : [];
  for (const part of p.slice(root.length).split("/").filter(Boolean)) { at += (at || p[0] === "/" ? "/" : "") + part; const to = /^[A-Za-z]:$/.test(at) ? at + "/" : at; links.push(`<a href="${esc(urlOf(to))}" data-p="${esc(to)}">${esc(part)}</a>`); }
  if (!self) links.pop();
  return links.length ? `<nav class="crumbs${self ? "" : " in"}" aria-label="${t("入っているフォルダ")}">${links.join("")}</nav>` : "";
}
// 画面の先頭。名前を大きく出し、フォルダの道筋はその下の押しやすい高さに置く。title が空なら、文書自身の見出しに譲る
export const hero = (p, meta = "&nbsp;", title = placeName(p) || base(p)) => `<header class="hero b">${title ? `<h1>${esc(title)}</h1>` : ""}<p class="meta">${meta}</p>${crumbs(p, !title)}</header>`;
const facts = (d, more = "") => `${ago(d.t)} · ${bytes(d.s)}${d.lines ? ` · ${t("{n}行", { n: d.lines })}` : ""}${more}`;
const head = (d) => hero(d.p, facts(d)) + (d.note ? `<p class="note">${esc(d.note)}</p>` : "");
const FILL = `<div class="fill b"></div>`;
const chunk = (list, n) => Array.from({ length: Math.ceil(list.length / n) }, (_, i) => list.slice(i * n, i * n + n));
const lines = (cls, list, n) => chunk(list, n).map((l) => `<div class="${cls} b" style="--n:${n}">${l.join("")}</div>`).join("");
export const endCrumbs = (s) => { const c = $(".crumbs", s.el); if (c) c.scrollLeft = c.scrollWidth; };

// ---- ホーム ----
// よく使うフォルダは、名前を読む前に印で見分けられるようにする
const LOOK = [[/^(ダウンロード|downloads?)$/i, "save"], [/^(画像|写真|pictures|photos)$/i, "image"], [/^(ドキュメント|書類|documents)$/i, "md"], [/^(ビデオ|動画|videos)$/i, "video"]];
const iconOf = (p) => (p === HOME ? "home" : p === PROJECTS ? "code" : LOOK.find(([re]) => re.test(base(p)))?.[1] || "dir");
let group = "";
const GROUPS = [["", t("すべて")], ["doc", t("文書")], ["web", "HTML"], ["media", t("画像・動画")], ["code", t("コード")]];
const keyed = (s) => () => $$(".list > .b, .works > .b[data-p]", s.el).map((el) => [el.dataset.key || el.dataset.p, el]);

// 導入と更新の案内。いま役に立つものを1つだけ、トップの先頭に出す
let phone = null; // アプリの版、リンクをアプリで開く設定が済んでいるか、通知の設定
export const setPhone = (v, links, own, more) => { if (v === undefined) return phone; setPhone.last = [v, links, own]; return (phone = { ...phone, v, links, own, ...more }); };
setPhone.last = [];
function tip(d) {
  const card = (id, ic, head, text, go) => (store.get("shut", []).includes(id) ? "" : `<div class="tip b" data-tip="${id}">${icon(ic)}<span><b>${head}</b><small>${text}</small></span><div>${go}<button data-shut>${t("閉じる")}</button></div></div>`);
  if (!native) return d.app && /Android/.test(navigator.userAgent) ? card("app", "save", t("アプリを入れる"), t("Tailscaleがオフのときも、そのまま開けるようになります。"), `<a class="btn" href="/mado.apk" download>${t("入れる")}</a>`) : "";
  if (!phone) return "";
  if (d.app > phone.v) return card("v" + d.app, "save", t("新しいバージョンがあります"), t("設定と読みかけの場所は残ります。"), `<a class="btn" href="/mado.apk" download>${t("更新する")}</a>`);
  if (phone.links && phone.news === "off" && d.agents) return card("news", "bell", t("AIからの知らせを受け取る"), t("AIが答えを待っているときと、見てほしいものができたときに届きます。"), `<button class="btn" data-act="news">${t("受け取る")}</button>`);
  return phone.links ? "" : card("links", "link", t("リンクをこのアプリで開く"), t("次の画面で「リンクを追加」を押し、*.ts.net にチェックを入れます。"), `<button class="btn" data-act="links">${t("設定を開く")}</button>`);
}

// package.json の命令。押すとPCで動き、画面が立ち上がったらそのまま開く
export const scriptRows = (dir, list) => list.map((x) => `<button class="row b" data-key="run:${esc(x.name)}" data-run="${esc(x.name)}" data-dir="${esc(dir)}" data-on="${x.on}">${badge(x.on ? "stop" : "start")}<span><b>${esc(x.on ? t("{name} を止める", { name: x.name }) : x.name)}</b><small>${esc(x.cmd)}</small></span></button>`).join("");
// 動いている開発サーバー。押すと、その画面がそのまま開く
// サーバーが1つなら大きな札、いくつも動いていれば行にまとめ、最近のファイルを画面の下へ追いやらない
const live = (list = []) => (list.length ? `<div class="lives">` + list.map((e) => {
  const name = esc(base(e.dir)), at = `localhost:${e.port}${e.title && e.title !== base(e.dir) ? " · " + esc(e.title) : ""}`, a = (cls, text) => `<a class="${cls} live b" href="/localhost:${e.port}" data-p=":${e.port}" data-k="server">${text}</a>`;
  return list.length > 1 ? a("row", `${badge("server")}<span><b>${name}</b><small>${at}</small></span>`) : a("big", `<span><em>${t("動いているサーバー")}</em><b>${name}</b><small>${at}</small></span>${badge("server")}`);
}).join("") + `</div><div class="gap b"></div>` : "");

// 前にこの画面を見た時刻。これより新しいものに印を付ける
let since = store.get("looked", Date.now() - 864e5), seenAt = Date.now();
const look = (on) => { if (!on) { store.set("looked", (seenAt = Date.now())); return; } if (Date.now() - seenAt > 3e5) since = store.get("looked", since); };

// できたもの。文書は書き出しを、画面と画像は見た目を、そのまま並べる
function works(made, code) {
  const more = (e) => (e.more ? `<a class="more b" data-key="more:${esc(dirname(e.p))}" href="${esc(urlOf(dirname(e.p)))}" data-p="${esc(dirname(e.p))}" data-k="dir">${t("同じフォルダにほか{n}件", { n: e.more })}</a>` : "");
  const from = (e) => `<small><i data-ago="${e.t}">${ago(e.t)}</i> · ${e.title && e.title !== base(e.p) ? esc(base(e.p)) + " · " : ""}${esc(e.in ? NAMES[e.in] || base(e.in) : spot(dirname(e.p)))}</small>`;
  const big = (e) => { const pic = PICTURED.has(e.k); return `<a class="work b${pic ? " pic" : ""}" href="${esc(urlOf(e.p))}" data-p="${esc(e.p)}" data-k="${e.k}">${pic ? `<img src="${esc(thumbURL(e))}" alt="" loading="lazy" decoding="async">` : ""}<span>${badge(e.k)}<span><b>${esc(e.title || base(e.p))}</b>${from(e)}</span></span>${e.text && !pic ? `<p>${esc(e.text)}</p>` : ""}</a>`; };
  const small = (e) => row(e, { where: true, title: e.title }) + more(e);
  const fresh = made.filter((e) => e.t > since), lead = (fresh.length ? fresh : made).slice(0, 4), rest = made.filter((e) => !lead.includes(e));
  const codes = code.map((c) => `<a class="row b" data-key="code:${esc(c.p)}" href="${esc(urlOf(c.p))}" data-p="${esc(c.p)}" data-k="dir">${badge("code")}<span><b>${esc(NAMES[c.p] || base(c.p))}</b><small>${ago(c.t)} · ${t("{files}件", { files: c.n })} · ${esc(c.names.join(t("、")))}</small></span></a>`);
  if (!made.length && !code.length) return `<div class="empty b" data-key="empty"><h1>${t("新しいファイルはありません")}</h1><p>${t("この14日間に作られた文書、画面、画像をここに並べます。")}</p></div>`;
  return (lead.length ? `<h2 class="top b">${t("新しいファイル")}${fresh.length ? `<small>${t("前に見てから{n}件", { n: fresh.length })}</small>` : ""}</h2>` + lead.map(big).join("") : "") +
    (rest.length ? `<div class="gap b"></div><div class="list">${rest.map(small).join("")}</div>` : "") + (codes.length ? `<h2 class="top b">${t("コードの変更")}</h2><div class="list">${codes.join("")}</div>` : "");
}
function recent(list) {
  const more = (e) => (e.more ? `<a class="more b" data-key="more:${esc(dirname(e.p))}" href="${esc(urlOf(dirname(e.p)))}" data-p="${esc(dirname(e.p))}" data-k="dir">${t("同じフォルダにほか{n}件", { n: e.more })}</a>` : "");
  return `<h2 class="top b">${t("最近の変更")}</h2>` + (list.length ? `<div class="list">${list.map((e) => row(e, { where: true }) + more(e)).join("")}</div>` : `<div class="empty b" data-key="empty"><h1>${t("該当するファイルはありません")}</h1><p>${t("この60日間に変わったファイルを表示します。")}</p></div>`);
}

export const home = {
  sketch(s) { const d = store.get("home"); if (d && !group) this.draw(s, d); },
  draw(s, d) {
    NAMES = d.names;
    const place = (p, k) => `<a href="${esc(urlOf(p))}" data-p="${esc(p)}" data-k="${k}">${badge(k, k === "dir" ? iconOf(p) : k)}<span>${esc(NAMES[p] || base(p))}</span></a>`;
    const pins = store.get("pins", []).map((p) => (p.endsWith("/") ? place(p.slice(0, -1), "dir") : place(p, "pin")));
    const top = lines("places", [...d.places.map((e) => place(e.p, "dir")), ...pins], innerWidth >= 700 ? 6 : 3), note = group ? "" : tip(d) + live(d.servers); // 種類で絞っている間は、絞った結果だけを見せる
    if (!s.shown) settleTap(s.body);
    if (!s.shown) s.body.innerHTML = `<div class="sky b"></div><div class="seg b" role="group" aria-label="${t("種類")}">${GROUPS.map(([k, n]) => `<button data-g="${k}" aria-pressed="${k === group}">${n}</button>`).join("")}</div>
      <div class="tops"></div><div class="old" role="status"></div><div class="ais"></div><div class="tips"></div><div class="works"></div>${FILL}`;
    const list = group ? recent(d.recent || []) : works(d.made || [], d.code || []), text = JSON.stringify([group, group ? d.recent : [d.made, d.code], since]);
    this.ais(s, d);
    if (s.drawnTop !== top) { s.drawnTop = top; $(".tops", s.el).innerHTML = top; }
    const tips = $(".tips", s.el); if (s.drawnNote !== note) { s.drawnNote = note; tips.innerHTML = note; }
    if (text === s.shown) { // 中身は同じ。「3分前」などの文字だけを進める
      for (const m of $$("[data-ago]", s.el)) m.textContent = ago(+m.dataset.ago);
      return;
    }
    $(".tops", s.el).classList.toggle("slim", !!group);
    const known = s.shown; s.shown = text;
    if (!known) { $(".works", s.el).innerHTML = list; return; }
    const fresh = flip(keyed(s), () => { $(".works", s.el).innerHTML = list; });
    if (!s.switched) for (const el of fresh) if (el.dataset.k) flash(el);
    s.switched = false;
  },
  // AIから届いたものだけは、届くたびに描き直す
  ais(s, d = store.get("home", {})) {
    const box = $(".ais", s.el); if (!box) return;
    const html = group ? "" : brief(since) || (d.agents === false && !store.get("shut", []).includes("agents") ? `<div class="tip b" data-tip="agents">${badge("show")}<span><b>${t("AIとつなぐ")}</b><small>${t("AIからの質問に答えたり、案を見比べて選んだりできます。PCで次の命令を実行します。")}</small></span><div><button class="btn" data-copytext="mado agents on">${t("命令をコピー")}</button><button data-shut>${t("閉じる")}</button></div></div>` : "");
    if (html === s.drawnAI) return;
    const had = s.drawnAI !== undefined; s.drawnAI = html;
    if (!had) return void (box.innerHTML = html);
    flip(() => $$(".b[data-key], .works > .b, .works .list > .b", s.el).map((el) => [el.dataset.key || el.dataset.p || el.textContent, el]), () => { box.innerHTML = html; });
  },
  async load(s, q = "&fresh") {
    const g = group, d = await api(`/api/home?g=${g}${q}`);
    if (!s.switched) await still(); // 種類を選んだときは、すぐ変える
    if (s.dead || g !== group) return;
    if (!g) store.set("home", { ...d, got: Date.now() });
    this.stale(s, false); this.draw(s, d);
  },
  // つながらない間は、いつの内容かを出したままにする。種類とフォルダの下に置き、並びは動かさない
  stale(s, on) {
    const el = $(".old", s.el); if (!el || s.old === on) return; s.old = on;
    const got = store.get("home", {}).got, at = got && new Date(got).toLocaleTimeString(lang, { hour: "numeric", minute: "2-digit" }), today = got && new Date(got).toDateString() === new Date().toDateString();
    el.innerHTML = on ? `<p class="note"><b>${t("PCに接続できません")}</b><br>${got ? t("{at}の内容を表示しています。つながると、自動で新しくなります。", { at: today ? at : ago(got) }) : t("つながると、自動で新しくなります。")}</p>` : "";
  },
  resume(s) {
    const again = () => document.visibilityState === "visible" && this.load(s).catch(() => this.stale(s, true));
    if (s.loaded) again();
    look(true);
    // できたものは、見ている間だけ読み直す。AIから届くものは、変わったときにPCから来る
    let last = Date.now(); const due = () => Date.now() - last > (s.old ? 9000 : 30000), beat = () => due() && ((last = Date.now()), again());
    const timer = setInterval(beat, 5000), vis = () => { look(document.visibilityState === "visible"); last = Date.now(); again(); };
    document.addEventListener("visibilitychange", vis);
    s.whileLive(desk.watch(() => still().then(() => s.dead || this.ais(s))));
    s.whileLive(() => { look(false); clearInterval(timer); document.removeEventListener("visibilitychange", vis); });
  },
  pick(s, g) {
    if (g === group) return;
    const mark = () => { for (const x of $$("[data-g]", s.el)) x.setAttribute("aria-pressed", x.dataset.g === group); }, box = $(".works", s.el);
    group = g; s.switched = true; mark(); $(".tops", s.el).classList.toggle("slim", !!g); box.setAttribute("aria-busy", "true");
    $('.seg [aria-pressed="true"]', s.el).scrollIntoView({ inline: "nearest", block: "nearest", behavior: "smooth" });
    this.load(s, "").then(() => { if (g === group) box.removeAttribute("aria-busy"); return this.load(s); }).catch((e) => { toast(why(e)); if (g !== group) return; box.removeAttribute("aria-busy"); const real = s.shown ? JSON.parse(s.shown)[0] : ""; if (real !== g) { group = real; mark(); $(".tops", s.el).classList.toggle("slim", !!real); } // 印は、いま出ている中身に合わせる
      });
  },
};
export function flash(el, cls = "flash") {
  el.classList.remove(cls); void el.offsetWidth; el.classList.add(cls);
  el.addEventListener("animationend", (e) => e.target === el && el.classList.remove(cls), { once: true });
}

// フォルダの中身を、画面に出す順に並べる
export const listed = (d) => (d.ls || []).filter((e) => pref.dots || base(e.p)[0] !== ".").sort((a, b) => (pref.sort === "new" ? b.t - a.t : (b.k === "dir") - (a.k === "dir") || byName.compare(base(a.p), base(b.p))));

// 中身が0バイトのファイルは、どの種類でも同じ画面にする
export async function paintDoc(s, d) {
  if (d.s || !["md", "code", "text", "table", "html"].includes(d.k)) return (views[d.k] || views.other)(s, d);
  s.drawn = false; s.body.innerHTML = hero(d.p, facts(d)) + `<div class="empty"><h1>${t("中身は空です")}</h1><p>${t("PCで書き込まれると、ここに表示します。")}</p></div>`; endCrumbs(s);
}
// ---- ファイルとフォルダ。種類ごとの描き方をここに並べる ----
// 枠の中が読めなかったときは、白いままになる。中から便りがなければ、PCに届くかを確かめる
const lost = (s, f) => setTimeout(() => { if (!f.heard && !s.dead && f.isConnected) api(`/api/doc?p=${encodeURIComponent(s.key)}`).catch((e) => { if (!s.dead) { s.body.innerHTML = ""; s.fail(e); } }); }, 1200);
export const views = {
  dir(s, d) {
    const files = listed(d);
    const pics = files.filter((e) => e.k === "image"), rest = files.filter((e) => e.k !== "image");
    s.grid = pref.grid[d.p] ?? (pics.length >= 4 && pics.length > rest.filter((e) => e.k !== "dir").length);
    s.files = files;
    const unseen = (d.ls || []).length - files.length;
    const shown = s.grid ? rest : files, two = pref.sort !== "new" && shown.some((e) => e.k === "dir") && shown.some((e) => e.k !== "dir");
    const pack = (l) => (l.length ? `<div class="list">${l.map((e) => row(e)).join("")}</div>` : "");
    const list = two ? pack(shown.filter((e) => e.k === "dir")) + `<div class="gap b"></div>` + pack(shown.filter((e) => e.k !== "dir")) : pack(shown);
    const tiles = s.grid ? lines("tiles", pics.map((e) => `<a href="${esc(urlOf(e.p))}" data-p="${esc(e.p)}" data-k="image" aria-label="${esc(base(e.p))}"><img class="th" src="${esc(thumbURL(e))}" alt="" loading="lazy" decoding="async"></a>`), Math.max(3, Math.floor(innerWidth / 124))) : "";
    const page = d.page ? `<a class="big page b" href="${esc(urlOf(d.page))}" data-p="${esc(d.page)}" data-k="html"><span><em>${t("このフォルダはサイトです")}</em><b>${t("ページを開く")}</b><small>${esc(d.page.slice(d.p.length + 1))}</small></span>${badge("html")}</a><div class="gap b"></div>` : "";
    const put = () => {
      s.body.innerHTML = hero(d.p, `${t("{n}件", { n: files.length })}${unseen ? ` · ${t("隠しファイル{n}件", { n: unseen })}` : ""}${d.hidden ? ` · ${t("保護のため非表示{n}件", { n: d.hidden })}` : ""}`) +
        live(d.servers) + (d.scripts?.length ? `<h2 class="top b">${t("動かせる命令")}</h2><div class="list">${scriptRows(d.p, d.scripts.length > 4 ? d.scripts.slice(0, 3) : d.scripts)}${d.scripts.length > 4 ? `<button class="more b" data-act="scripts">${t("ほか{n}件の命令", { n: d.scripts.length - 3 })}</button>` : ""}</div><div class="gap b"></div>` : "") + page + list + (list && tiles ? `<div class="gap b"></div>` : "") + `${tiles}${files.length ? "" : (unseen ? `<div class="empty b"><h1>${t("隠しファイルだけがあります")}</h1><p>${t("名前が . で始まるもの{n}件を隠しています。", { n: unseen })}</p><button class="btn" data-act="dots">${t("表示する")}</button></div>` : d.hidden ? `<div class="empty b"><h1>${t("表示できるファイルはありません")}</h1><p>${t("鍵や認証情報の可能性があるもの{n}件は、保護のため表示しません。", { n: d.hidden })}</p></div>` : `<div class="empty b"><h1>${t("このフォルダは空です")}</h1><p>${t("PCでファイルが作られると、ここに並びます。")}</p></div>`)}${FILL}`;
      endCrumbs(s);
    };
    if (!s.drawn) { put(); s.drawn = true; } else { const y = s.el.scrollTop, fresh = flip(keyed(s), () => { put(); s.el.scrollTop = y; }); if (s.updated) for (const el of fresh) flash(el); }
  },
  async md(s, d) {
    if (s.drawn) return patch(s, d);
    const nodes = parse(d.html), own = nodes.find((n) => !n.matches(".front"))?.matches("h1");
    s.body.innerHTML = hero(d.p, facts(d, readTime(nodes)), own ? "" : undefined) + `<article class="md"></article>`; endCrumbs(s);
    $(".md", s.el).replaceChildren(...nodes); s.drawn = true;
    enrich(nodes);
  },
  html(s, d) {
    let f = $("iframe", s.el);
    if (!d.view) { s.body.innerHTML = head({ ...d, note: "" }) + `<div class="empty"><h1>${t("ビルドが必要なページです")}</h1><p>${esc(d.note)}</p><button class="btn" data-act="source">${t("整形せずに表示")}</button></div>`; s.body.classList.add("in"); endCrumbs(s); return; }
    // 更新されたとき。枠の中で別のページへ進んでいても、そのページを読み直し、読んでいた位置に戻す
    if (f) { s.errs = []; s.showErrs(); s.again = s.y || 0; f.contentWindow.postMessage({ mado: "reload" }, "*"); return; }
    s.body.innerHTML = strip(base(d.p)) + `<div class="pane"><iframe class="web" sandbox="allow-scripts allow-forms allow-modals allow-popups allow-popups-to-escape-sandbox allow-pointer-lock" src="${esc(d.view)}" title="${esc(base(d.p))}"></iframe></div>`;
    f = $("iframe", s.el); pane(s, f, d.p);
    f.onload = () => { lost(s, f); f.classList.add("on"); if (s.again) f.contentWindow.postMessage({ mado: "go", y: s.again }, "*"); s.y = s.again || 0; s.again = 0; };
    const hear = ({ source, data }) => {
      if (source !== f.contentWindow || !data) return; f.heard = true;
      if (data.mado === "at") { s.y = +data.y || 0; if (data.title) $(".strip span", s.el).textContent = data.title; s.heard(data.end); }
      else if (data.mado === "touch") s.touch(data);
      else if (data.mado === "err") s.wrong(data);
      else if (data.mado === "sent") toast(data.text ? t("AIに送りました") : t("送りました。AIは次に話しかけたときに読めます"));
      else if (data.mado === "full") toast(data.text);
      else if (data.mado === "open" && d.site && /^\/(?!\/)/.test(data.to)) source.location.replace(d.site + data.to); // 「/about」へ移ろうとした。サイトのフォルダの中で開く
    };
    addEventListener("message", hear); s.off.push(() => removeEventListener("message", hear));
    s.deep = history.length; if (d.note) toast(d.note);
  },
  // 動いている開発サーバーの画面。中での移動と題名を受け取り、こちらのURLと名前にも映す
  server(s, d) {
    s.body.innerHTML = strip("localhost:" + d.port) + `<div class="pane"><iframe class="web" sandbox="allow-scripts allow-same-origin allow-forms allow-modals allow-popups allow-popups-to-escape-sandbox allow-pointer-lock allow-downloads" allow="clipboard-write; fullscreen; autoplay" src="${esc(d.at + s.route.rest)}" title="localhost:${d.port}"></iframe></div>`;
    const f = $("iframe", s.el); pane(s, f, ":" + d.port); f.onload = () => f.classList.add("on");
    s.frame = f; s.where = s.route.rest;
    const hear = ({ source, origin, data }) => {
      if (source !== f.contentWindow) return; if (data?.mado === "err") return s.wrong(data); if (data?.mado !== "at") return;
      if (+data.port && data.port != d.port) { d.port = +data.port; d.at = origin; s.key = s.route.path = ":" + d.port; } // 別のサーバーへのリンクをたどった
      f.classList.add("on"); s.where = String(data.to); s.title = String(data.title || ""); $(".strip span", s.el).textContent = `localhost:${d.port}${s.where === "/" ? "" : s.where}`; s.heard(); s.renamed();
    };
    addEventListener("message", hear); s.off.push(() => removeEventListener("message", hear));
    s.deep = history.length;
    native?.send("own", d.at); // 別の窓で開くときも、アプリの中で開く
  },
  table(s, d) {
    if (d.chunk) return views.code(s, d);
    s.body.innerHTML = head(d) + `<div class="sheetbox">${d.html}</div>`; endCrumbs(s);
    const box = $(".sheetbox", s.el), rows = $$("tr", box);
    if (rows[1]) [...rows[1].cells].forEach((c, i) => c.classList.contains("num") && rows[0].cells[i]?.classList.add("num")); // 数字の列は見出しも右にそろえる
    box.classList.toggle("wide", rows.length > 200 || box.scrollWidth > box.clientWidth + 2); // 行が多い表は測らない。幅の計算が2回になるため
    box.addEventListener("scroll", () => box.classList.toggle("moved", box.scrollLeft > 4), { passive: true });
  },
  code(s, d) {
    const old = s.drawn && !d.chunk ? new Set($$(".l", s.el).map((l) => l.innerHTML)) : null, x = $(".src", s.el)?.scrollLeft || 0;
    s.body.innerHTML = head(d) + (d.chunk ? `<div class="src wrap"><button class="load" data-prev hidden>${t("前の部分を読む")}</button><div data-body></div><button class="load" data-next>${t("続きを読む")}</button></div>`
      : `<div class="src${pref.fold || d.k === "text" ? " wrap" : ""}" style="--d:${Math.max(2, String(d.lines || "").length)}">${d.html}</div>`);
    endCrumbs(s); s.drawn = true;
    if (d.chunk) return stream(s, d);
    if (x) $(".src", s.el).scrollLeft = x;
    if (old) mark(s, $$(".l", s.el).filter((l) => l.textContent.trim() && !old.has(l.innerHTML)));
  },
  async image(s, d) { const m = await import(asset("gallery.js")); if (!s.dead) m.mount(s, d); },
  async video(s, d) { if (s.drawn) return; s.drawn = true; const m = await import(asset("player.js")); if (!s.dead) sound(s, d, m.mount(s, d)); },
  audio(s, d) { player(s, d, `<audio controls preload="metadata" src="${esc(rawURL(d.p, d.v))}"></audio>`); },
  async pdf(s, d) { const m = await import(asset("pdfview.js")); if (!s.dead) await m.mount(s, d); },
  other(s, d) {
    s.body.innerHTML = hero(d.p, facts(d)) + `<div class="empty"><h1>${t("この形式は表示できません")}</h1><p>${t("大きさは{size}です。端末に保存すれば、対応するアプリで開けます。", { size: bytes(d.s) })}</p><a class="btn" href="${esc(rawURL(d.p))}?save" download>${t("端末に保存")}</a></div>`; endCrumbs(s);
  },
};
views.text = views.code;

function player(s, d, html) {
  if (s.drawn) return;
  s.drawn = true;
  s.body.innerHTML = `<div class="player">${html}<p class="meta">${esc(base(d.p))} · ${bytes(d.s)}</p></div>`;
  sound(s, d, { media: $("audio", s.el) });
}
function sound(s, d, { media: m, keep = () => {} }) {
  m.addEventListener("error", async () => {
    if (s.dead) return; // 届かなかったのか、読めない形式なのかは、同じ番号で来る
    if (!(await fetch(rawURL(d.p), { method: "HEAD" }).then((r) => r.ok, () => false))) { if (!s.dead) s.fail(new Fail(AWAY, 0)); return; }
    $(".meta", s.el).innerHTML = !d.s ? t("中身は空です(0 B)。") : `${esc(t("このスマホのブラウザは、このファイルの圧縮形式を再生できません。"))}<br><a href="${esc(rawURL(d.p))}?save" download>${esc(t("端末に保存して別のアプリで開く"))}</a>`; }, { once: true });
  s.onPause = () => { keep(); m.pause(); };
  s.off.push(() => { m.pause(); m.removeAttribute("src"); m.load(); });
}

// ページの上の帯。題名と、PCの幅・誤り・全画面を置く
const strip = (name) => `<div class="strip"><span>${esc(name)}</span><button class="ib err" data-act="errs" aria-label="${t("ページのエラー")}" hidden>${icon("warn")}<b></b></button><button class="ib" data-act="wide" aria-pressed="false" aria-label="${t("PCの幅で表示")}">${icon("wide")}</button><button class="ib" data-act="full" aria-label="${t("全画面")}">${icon("full")}</button></div>`;
const PCW = 1280;
function pane(s, f, key) {
  s.errs = [];
  s.showErrs = () => { const b = $(".err", s.el); if (!b) return; b.hidden = !s.errs.length; $("b", b).textContent = s.errs.length; };
  s.wrong = (m) => {
    const e = { kind: String(m.kind), text: m.tag ? t("<{tag}> を読み込めません: {url}", { tag: String(m.tag), url: String(m.text) }) : String(m.text), at: String(m.at || ""), n: 1 }, same = s.errs.find((x) => x.text === e.text && x.kind === e.kind);
    if (same) same.n++; else if (s.errs.length < 50) s.errs.push(e); s.showErrs();
  };
  // PCの画面の幅で描いてから、縮めて収める。細かい所は2本の指で広げて見る
  s.fit = () => { const box = f.parentElement, k = box.clientWidth / PCW; f.style.cssText = s.wide && k < 1 ? `width:${PCW}px;height:${box.clientHeight / k}px;transform:scale(${k})` : ""; };
  s.setWide = (on) => { s.wide = on; setPref("wide", { ...pref.wide, [key]: on || undefined }); $('[data-act="wide"]', s.el).setAttribute("aria-pressed", on); s.fit(); };
  if (pref.wide?.[key]) s.setWide(true);
  const again = new ResizeObserver(() => s.fit()); again.observe(f.parentElement); s.off.push(() => again.disconnect());
}

// 日本語は1分に500字、それ以外は1分に220語として、読む時間の目安を出す
function readTime(nodes) {
  const text = nodes.map((n) => n.textContent).join(" "), cjk = (text.match(/[\u3040-\u30ff\u3400-\u9fff]/g) || []).length, en = (text.match(/[A-Za-z0-9]+/g) || []).length;
  return ` · ${t("約{n}分", { n: Math.max(1, Math.round(cjk / 500 + en / 220)) })}`;
}

// ---- Markdown。更新されたら、変わった段落だけを差し替えて光らせる ----
function parse(html) {
  const t = document.createElement("template"); t.innerHTML = html;
  const nodes = [];
  for (const n of [...t.content.childNodes]) {
    let el = n;
    if (n.nodeType !== 1) { if (!n.textContent.trim()) continue; el = document.createElement("p"); el.textContent = n.textContent; }
    el.srcHTML = el.outerHTML; nodes.push(el);
  }
  return nodes;
}
function patch(s, d) {
  const art = $(".md", s.el), old = [...art.children], pool = new Map();
  for (const el of old) pool.has(el.srcHTML) ? pool.get(el.srcHTML).push(el) : pool.set(el.srcHTML, [el]);
  const fresh = [];
  const nodes = parse(d.html).map((n) => pool.get(n.srcHTML)?.shift() ?? (fresh.push(n), n));
  if (nodes.length === old.length && nodes.every((n, i) => n === old[i])) return;
  // 読んでいる段落の位置を動かさない
  const kept = new Set(nodes), eye = old.find((n) => kept.has(n) && n.getBoundingClientRect().bottom > 0), y = eye?.getBoundingClientRect().top;
  art.replaceChildren(...nodes);
  if (eye) s.el.scrollTop += eye.getBoundingClientRect().top - y;
  $(".meta", s.el).textContent = facts(d, readTime(nodes));
  enrich(fresh); mark(s, fresh);
}
// mark は、変わった所を光らせる。画面の外なら、そこへ移るボタンを出す
function mark(s, els) {
  if (!els.length) return;
  if (els.length < 400) for (const el of els) flash(el);
  const seen = els.some((el) => { const r = el.getBoundingClientRect(); return r.bottom > 0 && r.top < innerHeight - 64; });
  if (seen) toast(t("更新を反映しました"));
  else s.offer(t("変わった所へ"), () => { els[0].scrollIntoView({ block: "center", behavior: "smooth" }); flash(els[0]); }, 6000);
}

// CSSの色の名前を、計算済みの #rrggbb にする。図の部品は色の計算式を読めない
export function colorOf(name) {
  const cv = document.createElement("canvas"), g = cv.getContext("2d", { willReadFrequently: true }), el = document.body.appendChild(document.createElement("i"));
  cv.width = cv.height = 1; el.style.color = `var(--${name})`; g.fillStyle = getComputedStyle(el).color; el.remove(); g.fillRect(0, 0, 1, 1);
  return "#" + [...g.getImageData(0, 0, 1, 1).data].slice(0, 3).map((v) => v.toString(16).padStart(2, "0")).join("");
}

// dress は、文書の部品に操作と印を付ける
const LANG = { js: "JavaScript", ts: "TypeScript", tsx: "TSX", jsx: "JSX", py: "Python", go: "Go", rs: "Rust", rust: "Rust", sh: t("シェル"), bash: t("シェル"), shell: t("シェル"), console: t("シェル"), zsh: t("シェル"), yml: "YAML", yaml: "YAML", json: "JSON", html: "HTML", css: "CSS", sql: "SQL", md: "Markdown", toml: "TOML", diff: t("差分"), text: t("テキスト"), txt: t("テキスト"), kt: "Kotlin", kotlin: "Kotlin" };
const MARKS = { note: "info", info: "info", tip: "tip", important: "info", warning: "warn", caution: "warn" }, FORM = { tip: "sunny", important: "cookie", warning: "penta", caution: "gem" };
const press = (name, ic, label, on) => `<button class="ib" data-${name}${on == null ? "" : ` aria-pressed="${on}"`} aria-label="${label}">${icon(ic)}</button>`;
function dress(roots) {
  for (const el of pick(roots, ".code")) {
    const lang = el.dataset.lang || "", text = $("code", el).textContent, n = text.trimEnd().split("\n").length;
    // 罫線で描いた図は、折り返すと形が崩れる。横に動かして見る
    const art = /[\u2500-\u257f]|^\s*\+[-=+]{3,}/m.test(text), fold = pref.fold && !art; if (art) el.dataset.art = "";
    el.insertAdjacentHTML("afterbegin", `<div class="tools"><span>${esc(LANG[lang] || lang || t("コード"))}</span>${press("wrap", "wrap", t("折り返し"), fold)}${press("copy", "copy", t("コードをコピー"))}</div>`);
    $("pre", el).classList.toggle("wrap", fold);
    if (n > 28) { el.classList.add("long"); el.insertAdjacentHTML("beforeend", `<button class="all" data-all>${t("すべて表示({n}行)", { n })}</button>`); }
  }
  const tables = pick(roots, ".tbl").map((el) => [el, $(".sc", el)]).filter(([, sc]) => sc.scrollWidth > sc.clientWidth + 2);
  for (const [el, sc] of tables) {
    const names = $$("thead th", el).map((h) => h.textContent), rows = $$("tbody tr", el);
    for (const tr of rows) [...tr.children].forEach((td, i) => (td.dataset.h = names[i] || ""));
    el.classList.add("wide"); el.classList.toggle("cards", !!pref.cards);
    el.insertAdjacentHTML("afterbegin", `<div class="tools"><span>${t("{rows}行", { rows: rows.length })}</span>${press("cards", "cards", t("1行ずつのカードで見る"), !!pref.cards)}</div>`);
    sc.addEventListener("scroll", () => el.classList.toggle("moved", sc.scrollLeft > 4), { passive: true });
  }
  // 長い名前は、区切りの記号の後で折る。文の中では、行に収まらない長さのものだけ。表の幅を測った後でないと、広い表が狭く数えられる
  for (const el of pick(roots, "code, a, td, th")) {
    if (el.closest("pre")) continue;
    const cell = el.closest("td, th"), long = cell ? /\S{14}/ : /\S{24}/, cut = cell ? /(?<=[_/\-?&=])(?=[^\s_/\-])|(?<=[a-z])(?=[A-Z])/ : /(?<=[_/\-?&=])(?=[^\s_/\-])/;
    for (const n of [...el.childNodes]) if (n.nodeType === 3 && long.test(n.data)) n.replaceWith(...n.data.split(cut).flatMap((x, i) => (i ? [document.createElement("wbr"), x] : [x])));
  }
  for (const el of pick(roots, ".alert")) {
    const k = [...el.classList].find((c) => MARKS[c]) || "note";
    el.insertAdjacentHTML("afterbegin", `<svg class="ic" viewBox="0 0 40 40" aria-hidden="true"><use class="sh" href="#s-${FORM[k] || "circle"}"/><use href="#i-${MARKS[k]}" x="9" y="9" width="22" height="22"/></svg>`);
  }
  // PCで動いているサーバーへのリンクも、この中で開く
  for (const a of pick(roots, "a[target]")) { const u = localOf(a.getAttribute("href")); if (u) { a.setAttribute("href", u); a.removeAttribute("target"); a.dataset.p = u.match(/^\/localhost(:\d+)/)[1]; a.dataset.k = "server"; } }
  for (const a of pick(roots, "a[data-p]:not(.pic)")) if (!$("img, svg", a)) a.insertAdjacentHTML("afterbegin", icon(a.dataset.k || "other"));
  // 札の後の読点や閉じ括弧が、行の頭に落ちないようにする
  for (const a of pick(roots, "a[data-p]:not(.pic), a[target]")) {
    const n = a.nextSibling, m = n?.nodeType === 3 && n.data.match(/^[、。，．,.:;!?)\]」』）】]+/); if (!m) continue;
    const s = document.createElement("span"); s.className = "nb"; n.data = n.data.slice(m[0].length); a.replaceWith(s); s.append(a, m[0]);
  }
  for (const a of pick(roots, "a[target]")) {
    if ($("img", a)) continue;
    const t = a.lastChild, s = document.createElement("span"); s.className = "nb"; s.innerHTML = icon("out");
    if (t?.nodeType === 3 && t.data) { const c = t.data.length > 12 ? [...t.data].at(-1) : t.data; t.data = t.data.slice(0, -c.length); s.prepend(c); }
    a.append(s);
  }
  for (const ul of pick(roots, "ul, ol")) {
    const boxes = [...ul.children].map((li) => $(":scope > input, :scope > p > input", li)).filter(Boolean), done = boxes.filter((b) => b.checked).length;
    if (boxes.length > 2) ul.insertAdjacentHTML("afterbegin", `<li class="prog" style="--v:${done / boxes.length}"><i></i>${done} / ${boxes.length}</li>`);
  }
}

const loaded = {};
const script = (p) => (loaded[p] ??= new Promise((ok, ng) => { const s = document.createElement("script"); s.src = asset(p); s.onload = ok; s.onerror = () => { delete loaded[p]; s.remove(); ng(new Fail(AWAY, 0)); }; document.head.append(s); }));
const pick = (roots, sel) => roots.flatMap((r) => [...(r.matches(sel) ? [r] : []), ...$$(sel, r)]);
// 数式と図の部品は、使っている文書でだけ読み込む
async function enrich(roots) {
  dress(roots);
  const math = pick(roots, ".math"), charts = pick(roots, ".chart");
  if (math.length) {
    if (!loaded.css) { loaded.css = true; document.head.insertAdjacentHTML("beforeend", `<link rel="stylesheet" href="${asset("vendor/katex/katex.min.css")}">`); }
    if (await script("vendor/katex/katex.min.js").then(() => true, () => false)) for (const el of math) katex.render(el.textContent, el, { displayMode: el.classList.contains("display"), throwOnError: false });
  }
  await chart(charts);
}
// 描いた図は、その時点の色を持っている。配色が変わったら、元の文字から描き直す
export const dye = (root) => chart($$(".chart[data-done]", root));
export const redrawCharts = () => chart($$(".chart[data-raw]"));
async function chart(charts) {
  if (!charts.length) return;
  // 部品が届かなければ、元の文字を見せる。つながったときに描き直す
  if (!(await script("vendor/mermaid/mermaid.min.js").then(() => true, () => false))) { for (const el of charts) if (!el.dataset.done) el.dataset.raw = ""; return; }
  // 図の色も画面の配色に合わせる
  const c = colorOf, dark = isDark();
  mermaid.initialize({ startOnLoad: false, securityLevel: "strict", theme: "base", fontFamily: "inherit", themeVariables: {
    darkMode: dark, background: c("page"), primaryColor: c("action-soft"), primaryTextColor: c("text"), primaryBorderColor: c("action"), secondaryColor: c("surface"), tertiaryColor: c("surface"),
    lineColor: c("text-2"), textColor: c("text"), noteBkgColor: c("surface"), noteTextColor: c("text"), noteBorderColor: c("line"), edgeLabelBackground: c("page"),
  } });
  for (const el of charts) {
    const src = (el.src ??= el.textContent); delete el.dataset.raw;
    try { el.innerHTML = (await mermaid.render("mm" + (loaded.n = (loaded.n || 0) + 1), src)).svg; } catch { el.classList.remove("chart"); el.textContent = src; el.insertAdjacentHTML("beforebegin", `<p class="note">${t("図の書き方に誤りがあるため、元の文字を表示しています。")}</p>`); continue; }
    const svg = $("svg", el);
    if (svg) {
      // 横に長い図は、文字が読める大きさで止めて横に動かす
      const w = svg.viewBox.baseVal.width; Object.assign(svg.style, { maxWidth: w * 1.2 + "px", minWidth: w * 0.7 + "px" });
      el.innerHTML = `<div class="tools"><span>${t("図")}</span><button class="ib" data-grow aria-label="${t("図を拡大")}">${icon("open")}</button></div><div class="sc" data-grow></div>`; el.lastChild.append(svg);
    }
    el.dataset.done = 1;
  }
}

// ---- 大きなテキスト。下へ進んだ分だけ読み足す ----
function stream(s, d) {
  const body = $("[data-body]", s.el), prev = $("[data-prev]", s.el), next = $("[data-next]", s.el), el = s.el;
  const st = { from: 0, to: 0, size: 0, busy: false };
  s.stream = st;
  const load = (q) => api(`/api/chunk?p=${encodeURIComponent(d.p)}${q}`);
  const guard = async (f) => { if (st.busy) return; st.busy = true; try { await f(); } catch (e) { toast(why(e)); } finally { st.busy = false; } };
  const sync = () => { prev.hidden = st.from <= 0; next.hidden = st.to >= st.size; };
  const reset = (c) => { body.innerHTML = c.html; Object.assign(st, { from: c.from, to: c.to, size: c.size }); sync(); };
  reset(d.chunk);
  st.next = () => guard(async () => {
    const c = await load("&from=" + st.to);
    if (c.size < st.to) return reset(await load("&from=0")); // 書き直されて短くなった
    if (c.to > st.to) body.insertAdjacentHTML("beforeend", c.html);
    st.to = c.to; st.size = c.size; sync();
  });
  st.tail = () => guard(async () => { reset(await load("")); el.scrollTop = el.scrollHeight; });
  prev.onclick = () => guard(async () => {
    const c = await load("&before=" + st.from), h = el.scrollHeight, y = el.scrollTop;
    body.insertAdjacentHTML("afterbegin", c.html); st.from = c.from; sync();
    el.scrollTop = y + el.scrollHeight - h;
  });
  // ファイルが伸びたとき。最後まで読んでいれば続きを足し、途中なら「続きを読む」を残す
  st.grown = () => (st.to >= st.size ? st.next() : (st.size += 1));
  next.onclick = st.next;
  const io = new IntersectionObserver((es) => es.some((e) => e.isIntersecting) && !next.hidden && st.next(), { root: el, rootMargin: "1500px" });
  io.observe(next); s.off.push(() => io.disconnect());
}
