import { $, $$, esc, base, dirname, urlOf, rawURL, thumbURL, icon, store, ago, toast, api, post, native } from "./util.js";
import { badge } from "./shapes.js";
import { spring, reduced, tick } from "./motion.js";
import { PICTURED, row, short, placeName, flash } from "./views.js";

// AIの様子と、AIからの質問。PCから届いた今の様子を1つだけ持ち、トップ画面とAIの画面が同じものを描く
export const isAI = (k) => /^:ai\b/.test(k);
const NAMES = { claude: "Claude", codex: "Codex", gemini: "Gemini", antigravity: "Antigravity", grok: "Grok", pi: "Pi", cursor: "Cursor", ai: "AI" };
const who = (a) => esc(NAMES[a] || a || "AI");
const place = (d) => esc(placeName(d) || base(d));
export const span = (ms) => { const m = Math.floor(ms / 60000); return m < 1 ? "1分未満" : m < 60 ? m + "分" : `${Math.floor(m / 60)}時間${m % 60 ? (m % 60) + "分" : ""}`; };

let now = store.get("desk", { jobs: [], cards: [] }), es = null, rest = 0;
const eyes = new Set();
const got = ({ data }) => { now = JSON.parse(data); store.set("desk", now); for (const f of eyes) f(); };
// 見ている画面がある間だけ、PCとつなぐ。変わったときだけ届くので、待っている間は何も通らない
function sync() {
  clearTimeout(rest);
  if (eyes.size && document.visibilityState === "visible") { if (!es || es.readyState === 2) { es = new EventSource("/api/desk"); es.onmessage = got; } } else rest = setTimeout(() => { es?.close(); es = null; }, 400);
}
document.addEventListener("visibilitychange", sync);
export const desk = {
  get jobs() { return now.jobs; }, get cards() { return now.cards; },
  watch(f) { eyes.add(f); sync(); const t = setInterval(() => document.visibilityState === "visible" && f(), 30000); return () => { clearInterval(t); eyes.delete(f); sync(); }; },
  again() { es?.close(); es = null; sync(); },
  ask: (id) => now.cards.find((c) => c.id === id),
};

const open1 = (c) => c.ask && !c.answer;
const line = (id, k, cls, title, sub, key = id) => `<a class="row b ai${cls && " is-" + cls}" data-key="ai:${key}" href="/ai/${id}" data-p=":ai:${id}" data-k="ai">${badge(k)}<span><b>${esc(title)}</b><small>${sub}</small></span></a>`;
const jobRow = (j) => line(j.id, j.state === "wait" ? "wait" : j.state === "done" ? "done" : "run", j.state, j.title || place(j.dir), `${who(j.agent)} · ${j.title ? place(j.dir) + " · " : ""}` + (j.state === "done" ? `${ago(j.at)}に終了` : j.state === "wait" ? "許可を待っています" : span(Date.now() - j.since) + (j.doing ? " · " + esc(j.doing) : "")));
const cardRow = (c) => line(c.id, c.ask ? "ask" : "show", c.ask && !c.answer ? "wait" : "", c.text, `${who(c.agent)} · ${place(c.dir)} · ${c.answer ? "回答済み" : ago(c.at)}`);
const call = (c) => `<a class="big b call" data-key="ai:${c.id}" href="/ai/${c.id}" data-p=":ai:${c.id}" data-k="ai"><span><em>${who(c.agent)}が答えを待っています</em><b>${esc(c.text)}</b><small>${c.items?.length ? c.items.length + "つの案 · " : ""}${place(c.dir)}</small></span>${badge("ask")}</a>`;

// トップ画面に出す分。質問、許可待ち、動いているもの、前に見てから終わったものの順
export function brief(since) {
  const asks = now.cards.filter(open1).slice(0, 3), wait = now.jobs.filter((j) => j.state === "wait"), run = now.jobs.filter((j) => j.state === "work").sort((a, b) => a.since - b.since);
  const fresh = now.jobs.filter((j) => j.state === "done" && j.at > since), shows = now.cards.filter((c) => !c.ask && c.at > since);
  const rows = [...wait.map(jobRow).slice(0, 3), ...shows.map(cardRow).slice(0, 3), ...run.map(jobRow).slice(0, 3), ...fresh.map(jobRow).slice(0, 3)];
  const all = now.jobs.length + now.cards.length;
  if (!asks.length && !rows.length) return all ? `<h2 class="top b">AIの様子</h2><div class="list"><a class="more b" href="/ai" data-p=":ai" data-k="ai">いま動いているものはありません</a></div>` : "";
  const count = [run.length && `${run.length}件が動いています`, wait.length && `${wait.length}件が返事待ち`].filter(Boolean).join("、");
  return `<h2 class="top b">AIの様子${count ? `<small>${count}</small>` : ""}</h2>${asks.map(call).join(`<div class="gap b"></div>`)}${asks.length && rows.length ? `<div class="gap b"></div>` : ""}` +
    (rows.length ? `<div class="list">${rows.join("")}${all > rows.length + asks.length ? `<a class="more b" href="/ai" data-p=":ai" data-k="ai">すべて見る</a>` : ""}</div>` : "");
}

const sec = (name, rows) => (rows.length ? `<h2 class="top b">${name}</h2><div class="list">${rows.join("")}</div>` : "");
function drawAll(s) {
  const j = now.jobs, put = `<header class="hero b"><h1>AIの様子</h1></header>` + sec("答えを待っています", [...now.cards.filter(open1).map(cardRow), ...j.filter((x) => x.state === "wait").map(jobRow)]) + sec("動いています", j.filter((x) => x.state === "work").map(jobRow)) +
    sec("できたもの", now.cards.filter((c) => !c.ask).map(cardRow)) + sec("終わりました", j.filter((x) => x.state === "done").map(jobRow)) + sec("答えた質問", now.cards.filter((c) => c.answer).map(cardRow));
  s.body.innerHTML = (now.jobs.length + now.cards.length ? put : `<header class="hero b"><h1>AIの様子</h1></header>` + howto()) + `<div class="fill b"></div>`;
}
export const howto = () => `<div class="empty b"><h1>まだ届いていません</h1><p>PCで次の命令を実行すると、このPCのAIの様子が届きます。</p><button class="btn" data-copytext="mado agents on">${icon("copy")} mado agents on</button></div>`;

// ---- 頼みごと1つ。触ったファイルをそのまま開ける ----
async function drawJob(s, j) {
  const { files } = await api("/api/job?id=" + encodeURIComponent(j.id)); if (s.dead) return;
  const state = j.state === "done" ? `${ago(j.at)}に終了。${span(j.at - j.since)}かかりました` : j.state === "wait" ? j.say || "許可を待っています" : `動き始めて${span(Date.now() - j.since)}${j.doing ? "。いま: " + j.doing : ""}`;
  const html = `<header class="hero b"><p class="meta">${who(j.agent)} · ${place(j.dir)}</p><h1 class="ask">${esc(j.title || place(j.dir))}</h1></header>
    <div class="set b"><div class="state is-${j.state}">${badge(j.state === "wait" ? "wait" : j.state === "done" ? "done" : "run")}<p>${esc(state)}</p></div>${j.state === "done" && j.say ? `<p class="say">${esc(j.say)}</p>` : ""}${toAI(j.state === "done" ? "AIアプリで続ける" : j.state === "wait" ? "AIアプリで答える" : "AIアプリを開く")}</div>
    ${sec("触ったファイル", files.map((e) => row(e, { where: true })))}${sec("この仕事からの質問とできたもの", now.cards.filter((c) => c.job === j.id).map(cardRow))}
    <h2 class="top b">場所</h2><div class="list">${row({ p: j.dir, k: "dir", t: j.at }, { where: true })}</div><div class="fill b"></div>`;
  if (html !== s.shown) { const y = s.el.scrollTop; s.body.innerHTML = s.shown = html; s.el.scrollTop = y; }
}
const toAI = (text) => (native ? `<button class="btn wide" data-act="aiapp">${icon("out")}${text}</button>` : "");

// ---- 質問。案の中身を見比べて選び、ことばを添えて送る ----
function choice(c, it, i, picked) {
  const on = picked.has(it.name), pic = PICTURED.has(it.k) ? `<img src="${esc(it.k === "image" ? rawURL(it.p, it.t) : thumbURL(it))}" alt="" loading="lazy">` : "";
  const see = it.p ? `<a class="see${pic ? "" : " flat"}" href="${esc(urlOf(it.p))}" data-p="${esc(it.p)}" data-k="${it.k}">${pic}${badge(it.k)}<span>開いて見る</span></a>` : "";
  return `<div class="choice b" data-n="${i}">${see}${c.ask ? `<button class="pickb" role="${c.many ? "checkbox" : "radio"}" aria-checked="${on}" data-pick="${esc(it.name)}"><i>${icon("check")}</i><b>${esc(it.name)}</b></button>` : `<p class="pickb"><b>${esc(it.name)}</b></p>`}</div>`;
}
function drawCard(s, c) {
  s.picked ??= new Set(c.answer?.pick || []);
  const key = JSON.stringify([c, s.redo]); if (key === s.shown) return; s.shown = key;
  const words = $("textarea", s.el)?.value ?? "", done = c.answer && !s.redo, items = c.items || [];
  const reply = done ? `<div class="set b"><div class="state is-done">${badge("done")}<p>${c.answer.told ? "答えはAIに伝わりました" : "AIはいま待っていません。次に話しかけたときに伝わります"}</p></div><p class="say">${esc(answerText(c.answer))}</p>
      <div class="duo"><button class="btn soft" data-act="copyanswer">${icon("copy")}答えをコピー</button><button class="btn soft" data-act="redo">答え直す</button></div>${c.answer.told ? "" : toAI("AIアプリを開く")}</div>`
    : c.ask ? `<div class="set b"><textarea rows="3" placeholder="${items.length ? "直してほしい所があれば、ここに書く" : "ここに答えを書く"}" aria-label="ことばで答える" enterkeyhint="enter">${esc(words)}</textarea><button class="btn wide" data-act="send" disabled>${icon("send")}<span>AIに送る</span></button></div>` : `<div class="set b">${toAI("AIアプリを開く")}</div>`;
  const y = s.el.scrollTop;
  s.body.innerHTML = `<header class="hero b"><p class="meta">${who(c.agent)} · ${place(c.dir)} · ${ago(c.at)}</p><h1 class="ask">${esc(c.text)}</h1></header><div class="choices">${(done ? items.filter((x) => c.answer.pick?.includes(x.name) || !c.answer.pick?.length) : items).map((it) => choice(done ? { ...c, ask: false } : c, it, items.indexOf(it), s.picked)).join("")}</div>${reply}<div class="fill b"></div>`;
  s.el.scrollTop = y; $("textarea", s.el)?.addEventListener("input", () => ready(s)); ready(s);
}
const answerText = (a) => [a.pick?.length && a.pick.join("、"), a.text, a.sent !== undefined && JSON.stringify(a.sent, null, 1)].filter(Boolean).join("\n");
const ready = (s) => { const b = $('[data-act="send"]', s.el); if (b) b.disabled = !s.picked.size && !$("textarea", s.el).value.trim(); };

export const ai = {
  key: (s) => s.key.slice(4),
  name(s) { const id = this.key(s); if (!id) return "AIの様子"; return desk.ask(id)?.text || now.jobs.find((j) => j.id === id)?.title || "AIの様子"; },
  async load(s) {
    if (!now.now) { now = await api("/api/desk"); store.set("desk", now); }
    await this.draw(s);
  },
  async draw(s) {
    const id = this.key(s); if (!id) return drawAll(s);
    const c = desk.ask(id), j = now.jobs.find((x) => x.id === id);
    if (c) return drawCard(s, c);
    if (j) return drawJob(s, j);
    s.body.innerHTML = `<header class="hero b"><h1>AIの様子</h1></header><div class="empty b"><h1>もう残っていません</h1><p>終わった仕事は1日、質問は7日で消えます。</p></div><div class="fill b"></div>`;
  },
  // 案を選ぶ。もう一度押すと外れる
  pick(s, el, name = el.dataset.pick) {
    const c = desk.ask(this.key(s)); if (!c || !s.picked) return;
    const had = s.picked.has(name); if (!c.many) s.picked.clear();
    had ? s.picked.delete(name) : s.picked.add(name); tick();
    for (const b of $$("[data-pick]", s.el)) b.setAttribute("aria-checked", s.picked.has(b.dataset.pick));
    ready(s);
  },
  // 開いて見た案に決めたとき。選んだ状態で、質問の画面へ戻ってくる
  choose(s, path) { const it = desk.ask(this.key(s))?.items.find((x) => x.p === path); if (it && !s.picked.has(it.name)) this.pick(s, null, it.name); const el = $('[data-act="send"]', s.el); s.el.scrollTop = s.el.scrollHeight; if (el) flash(el, "ping"); },
  async send(s) {
    const id = this.key(s), b = $('[data-act="send"]', s.el), text = $("textarea", s.el).value.trim(); b.disabled = true;
    try {
      const { heard } = await post("/api/answer", { id, pick: [...s.picked], text }); tick("firm"); s.redo = false;
      const c = desk.ask(id); c.answer = { pick: [...s.picked], text, told: heard }; $("textarea", s.el).value = ""; drawCard(s, c);
      if (!reduced()) $(".state", s.el)?.animate([{ scale: 0.9, opacity: 0 }, { scale: 1, opacity: 1 }], spring(380, 0.7));
      s.el.scrollTo({ top: 0, behavior: "smooth" });
    } catch (e) { b.disabled = false; toast(e.message); }
  },
  redo(s) { s.redo = true; drawCard(s, desk.ask(this.key(s))); $("textarea", s.el)?.scrollIntoView({ block: "center", behavior: "smooth" }); },
  answer: (s) => { const c = desk.ask(ai.key(s)); return `「${c.text}」への答え\n${answerText(c.answer)}`; },
};
