import { $, $$, esc, base, urlOf, rawURL, thumbURL, icon, store, ago, toast, api, post, native, why, away, t } from "./util.js";
import { badge } from "./shapes.js";
import { spring, reduced, tick } from "./motion.js";
import { PICTURED, placeName, flash, row } from "./views.js";

// AIからの質問と、できたもの。PCから届いたものを1つだけ持ち、トップ画面とAIの画面が同じものを描く
export const isAI = (k) => /^:ai\b/.test(k);
const NAMES = { claude: "Claude", codex: "Codex", gemini: "Gemini", antigravity: "Antigravity", grok: "Grok", pi: "Pi", cursor: "Cursor", ai: "AI" };
const who = (a) => esc(NAMES[a] || a || "AI");
const place = (d) => esc(placeName(d) || base(d));
let now = store.get("desk", { cards: [] }), es = null, rest = 0;
const eyes = new Set();
const got = ({ data }) => { now = JSON.parse(data); store.set("desk", now); for (const f of eyes) f(); };
// 見ている画面がある間だけ、PCとつなぐ。変わったときだけ届くので、待っている間は何も通らない
function sync() {
  clearTimeout(rest);
  if (eyes.size && document.visibilityState === "visible") { if (!es || es.readyState === 2) { es = new EventSource("/api/desk"); es.onmessage = got; es.onerror = () => es?.readyState === 2 && (rest = setTimeout(sync, 4000)); } } else rest = setTimeout(() => { es?.close(); es = null; }, 400);
}
document.addEventListener("visibilitychange", sync);
export const desk = {
  get cards() { return now.cards; },
  watch(f) { eyes.add(f); sync(); const t = setInterval(() => document.visibilityState === "visible" && f(), 30000); return () => { clearInterval(t); eyes.delete(f); sync(); }; },
  again() { es?.close(); es = null; sync(); },
  ask: (id) => now.cards.find((c) => c.id === id),
};

// 答えの書きかけ。送るまで、質問ごとにこのスマホに残す
const drafts = () => store.get("draft", {});
const draft = (id, v) => { const all = drafts(); delete all[id]; if (v && (v.text || v.pick.length)) all[id] = v; store.set("draft", Object.fromEntries(Object.entries(all).slice(-20))); };
const keep = (s) => draft(ai.key(s), { text: $("textarea", s.el)?.value ?? "", pick: [...(s.picked || [])] });
const open1 = (c) => c.ask && !c.answer;
const cardRow = (c) => `<a class="row b ai${open1(c) ? " is-wait" : ""}" data-key="ai:${c.id}" href="/ai/${c.id}" data-p=":ai:${c.id}" data-k="ai">${badge(c.answer ? "done" : c.ask ? "ask" : "show")}<span><b>${esc(c.text)}</b><small>${who(c.agent)} · ${place(c.dir)} · ${ago(c.at)}</small></span></a>`;
const call = (c) => `<a class="big b call" data-key="ai:${c.id}" href="/ai/${c.id}" data-p=":ai:${c.id}" data-k="ai"><span><em>${t("{agent}が答えを待っています", { agent: who(c.agent) })}</em><b>${esc(c.text)}</b><small>${drafts()[c.id] ? t("書きかけあり") + " · " : ""}${c.items?.length ? t("{n}つの案", { n: c.items.length }) + " · " : ""}${place(c.dir)}</small></span>${badge("ask")}</a>`;

// トップ画面に出す分。まだ答えていない質問と、前に見てから届いたものだけを並べる
export function brief(since) {
  const asks = now.cards.filter(open1).slice(0, 3), shows = now.cards.filter((c) => !c.ask && c.at > since).slice(0, 3), n = asks.length + shows.length;
  if (!now.cards.length) return "";
  if (!n) return `<div class="list"><a class="row b" data-key="ai" href="/ai" data-p=":ai" data-k="ai">${badge("show")}<span><b>${t("AIから届いたもの")}</b><small>${t("新しいものはありません")}</small></span></a></div>`;
  const rest = now.cards.length > n ? `<a class="more b" data-key="ai" href="/ai" data-p=":ai" data-k="ai">${t("すべて見る")}</a>` : "";
  return `<h2 class="top b">${t("AIから")}</h2>${asks.map(call).join(`<div class="gap b"></div>`)}${asks.length && (shows.length || rest) ? `<div class="gap b"></div>` : ""}` + (shows.length || rest ? `<div class="list">${shows.map(cardRow).join("")}${rest}</div>` : "");
}

const sec = (name, rows) => (rows.length ? `<h2 class="top b">${name}</h2><div class="list">${rows.join("")}</div>` : "");
function drawAll(s) {
  const c = now.cards;
  s.body.innerHTML = `<header class="hero b"><h1>${t("AIから")}</h1></header>` + (c.length ? sec(t("答えを待っています"), c.filter(open1).map(cardRow)) + sec(t("できたもの"), c.filter((x) => !x.ask).map(cardRow)) + sec(t("回答済み"), c.filter((x) => x.answer).map(cardRow)) : empty()) + `<div class="fill b"></div>`;
}
const empty = () => `<div class="empty b"><h1>${t("まだ届いていません")}</h1>` + (now.agents ? `<p>${t("AIに「madoで見せて」「madoで選ばせて」と頼むと、ここに届きます。")}</p></div>`
  : `<p>${t("PCで次の命令を実行すると、AIがここに質問やできたものを出せるようになります。")}</p><button class="btn" data-copytext="mado agents on">${icon("copy")} mado agents on</button></div>`);
const toAI = (text) => (native ? `<button class="btn wide" data-act="aiapp">${icon("out")}${text}</button>` : "");

// ---- 質問。案の中身を見比べて選び、ことばを添えて送る ----
function choice(c, it, i, picked) {
  const on = picked.has(it.name), pic = PICTURED.has(it.k) ? `<img src="${esc(it.k === "image" ? rawURL(it.p, it.t) : thumbURL(it))}" alt="" loading="lazy">` : "";
  const see = it.p ? `<a class="see${pic ? "" : " flat"}" href="${esc(urlOf(it.p))}" data-p="${esc(it.p)}" data-k="${it.k}">${pic}${badge(it.k)}<span>${t("開いて見る")}</span></a>` : "";
  return `<div class="choice b" data-n="${i}">${see}${c.ask ? `<button class="pickb" role="${c.many ? "checkbox" : "radio"}" aria-checked="${on}" data-pick="${esc(it.name)}"><i>${icon("check")}</i><b>${esc(it.name)}</b></button>` : `<p class="pickb">${badge("done")}<b>${esc(it.name)}</b></p>`}</div>`;
}
// できたもの。見た目のあるものは絵ごと、ほかは行で並べ、どこを押しても開く
const given = (items) => { const pics = items.filter((x) => PICTURED.has(x.k)), rest = items.filter((x) => !pics.includes(x)); return pics.map((e) => `<a class="work b pic" href="${esc(urlOf(e.p))}" data-p="${esc(e.p)}" data-k="${e.k}"><img src="${esc(thumbURL(e))}" alt="" loading="lazy"><span>${badge(e.k)}<span><b>${esc(e.name)}</b></span></span></a>`).join("") + (rest.length ? `<div class="list">${rest.map((e) => row(e, { where: true, title: e.name })).join("")}</div>` : ""); };
function drawCard(s, c) {
  const left = drafts()[c.id]; s.picked ??= new Set(left?.pick || c.answer?.pick || []);
  const key = JSON.stringify([c, s.redo]); if (key === s.shown) return; s.shown = key;
  const words = $("textarea", s.el)?.value ?? left?.text ?? ((s.redo && c.answer?.text) || ""), done = c.answer && !s.redo, items = c.items || [], kept = done ? items.filter((x) => c.answer.pick?.includes(x.name)) : items, more = done ? answerText({ ...c.answer, pick: kept.length ? [] : c.answer.pick }) : "";
  const reply = done ? `<div class="set b"><div class="state">${badge(c.answer.told ? "done" : "out")}<p>${c.answer.told ? t("答えはAIに伝わりました") : t("AIはいま待っていません。答えをAIアプリに貼ると、続きを頼めます")}</p></div>${more ? `<p class="say">${esc(more)}</p>` : ""}
      ${c.answer.told || !native ? "" : `<button class="btn wide" data-act="carry">${icon("out")}${t("コピーしてAIアプリを開く")}</button>`}<div class="duo">${!c.answer.told && native ? "" : `<button class="btn soft" data-act="copyanswer">${icon("copy")}${t("答えをコピー")}</button>`}<button class="btn soft" data-act="redo">${t("答え直す")}</button></div></div>`
    : c.ask ? `<div class="set b"><p class="told" data-told></p><textarea rows="3" placeholder="${esc(items.length ? t("直してほしい所(書かなくても送れます)") : t("ここに答えを書く"))}" aria-label="${t("ことばで答える")}" enterkeyhint="enter">${esc(words)}</textarea><button class="btn wide" data-act="send" disabled>${icon("send")}<span>${t("AIに送る")}</span></button><p class="sent" role="alert"></p></div>` : `<div class="set b">${toAI(t("AIアプリを開く"))}</div>`;
  const y = s.el.scrollTop;
  s.body.innerHTML = `<header class="hero b"><p class="meta">${who(c.agent)} · ${place(c.dir)} · ${ago(c.at)}</p><h1 class="ask${c.text.length > 60 ? " long" : ""}">${esc(c.text)}</h1></header><div class="choices"${!done && c.ask && !c.many ? ` role="radiogroup" aria-label="${t("案")}"` : ""}>${c.ask ? kept.map((it) => choice(done ? { ...c, ask: false } : c, it, items.indexOf(it), s.picked)).join("") : given(items)}</div>${reply}<div class="fill b"></div>`;
  s.el.scrollTop = y; $("textarea", s.el)?.addEventListener("input", () => { ready(s); keep(s); }); ready(s);
}
const answerText = (a) => [a.pick?.length && a.pick.join(t("、")), a.text, a.sent !== undefined && JSON.stringify(a.sent, null, 1)].filter(Boolean).join("\n");
// ボタンと欄は、送っているかどうかに合わせる。途中で描き直されても、同じ姿になる
const ready = (s) => { const t0 = $("[data-told]", s.el), c = desk.ask(ai.key(s)); if (t0) t0.textContent = s.picked.size ? t("選んだ案: {list}", { list: [...s.picked].join(t("、")) }) : c?.items?.length ? (c.many ? t("案をいくつでも選ぶか、ことばで答えてください") : t("案を1つ選ぶか、ことばで答えてください")) : ""; const b = $('[data-act="send"]', s.el); if (!b) return;
  const box = $("textarea", s.el), busy = !!s.sending; box.readOnly = busy; b.disabled = busy || !s.picked.size && !box.value.trim();
  $("span", b).textContent = busy ? t("送っています") : s.lost ? t("もう一度送る") : t("AIに送る"); $(".sent", s.el).textContent = busy ? "" : s.lost || "";
};

export const ai = {
  key: (s) => s.key.slice(4),
  // 知らせの上で書いた答えを、書きかけに足す。アプリで先に書いてあった分は消さない
  carry(id, text, pick) {
    const old = drafts()[id], had = old?.text || "";
    draft(id, { text: !text || had.includes(text) ? had : had ? had + "\n" + text : text, pick: pick.length ? pick : old?.pick || [] });
  },
  // 開いたままの質問の画面に、足した書きかけを出す
  refill(s) {
    const left = drafts()[this.key(s)], box = $("textarea", s.el); if (!left || !box) return;
    s.picked = new Set(left.pick); box.value = left.text; for (const b of $$("[data-pick]", s.el)) b.setAttribute("aria-checked", s.picked.has(b.dataset.pick)); ready(s);
  },
  name(s) { const id = this.key(s); return desk.ask(id)?.text || t("AIから"); },
  async load(s) {
    const id = this.key(s); if (!now.now || id && !desk.ask(id)) { now = await api("/api/desk"); store.set("desk", now); } // 手元の写しにないだけなら、PCに確かめる
    await this.draw(s);
  },
  async draw(s) {
    const id = this.key(s); if (!id) return drawAll(s);
    const c = desk.ask(id);
    if (c) return drawCard(s, c);
    const mine = drafts()[id], say = mine && [mine.pick.join(t("、")), mine.text].filter(Boolean).join("\n"); if (s.shown === "none") return; s.shown = "none";
    s.body.innerHTML = `<header class="hero b"><h1>${t("AIから")}</h1></header><div class="empty b"><h1>${t("この質問は、もうありません")}</h1><p>${t("質問とできたものは、7日たつか40件を超えると、古い順に消えます。")}</p></div>${say ? `<div class="set b"><h2 class="top">${t("書きかけの答え")}</h2><p class="say">${esc(say)}</p><button class="btn wide" data-copytext="${esc(say)}">${icon("copy")}${t("コピーする")}</button></div>` : ""}<div class="fill b"></div>`;
  },
  // 案を選ぶ。もう一度押すと外れる
  pick(s, el, name = el.dataset.pick) {
    const c = desk.ask(this.key(s)); if (!c || !s.picked) return;
    const had = s.picked.has(name); if (!c.many) s.picked.clear();
    had ? s.picked.delete(name) : s.picked.add(name); tick();
    for (const b of $$("[data-pick]", s.el)) b.setAttribute("aria-checked", s.picked.has(b.dataset.pick));
    ready(s); keep(s);
  },
  // 開いて見た案に決めたとき。選んだ状態で、質問の画面へ戻ってくる
  choose(s, path) { const it = desk.ask(this.key(s))?.items.find((x) => x.p === path); if (it && !s.picked.has(it.name)) this.pick(s, null, it.name); const el = $('[data-act="send"]', s.el); s.el.scrollTop = s.el.scrollHeight; if (el) flash(el, "ping"); },
  async send(s) {
    if (s.sending) return;
    const id = this.key(s), c = desk.ask(id), text = $("textarea", s.el).value.trim(), pick = [...s.picked];
    s.sending = true; s.lost = ""; ready(s);
    try {
      const { heard } = await post("/api/answer", { id, pick, text }); tick("firm"); s.redo = s.sending = false; draft(id);
      c.answer = { pick, text, told: heard };
      if (!s.live) toast(heard ? t("答えはAIに伝わりました") : t("答えを送りました。AIはいま待っていません")); // ほかの画面へ進んだ後
      if (s.dead) return;
      $("textarea", s.el)?.remove(); drawCard(s, c);
      if (!reduced()) $(".state", s.el)?.animate([{ scale: 0.9, opacity: 0 }, { scale: 1, opacity: 1 }], spring(380, 0.7));
      s.el.scrollTo({ top: 0, behavior: "smooth" });
    } catch (e) {
      tick("firm"); s.sending = false; s.lost = t("送れませんでした。{reason}書いた答えは、このスマホに残っています。", { reason: away(e) ? t("PCに接続できません。") : why(e) });
      if (!s.live) toast(t("答えを送れませんでした。質問の画面に残してあります"));
      if (s.dead) return;
      ready(s); $(".sent", s.el)?.scrollIntoView({ block: "center", behavior: "smooth" });
    }
  },
  redo(s) { s.redo = true; drawCard(s, desk.ask(this.key(s))); $("textarea", s.el)?.scrollIntoView({ block: "center", behavior: "smooth" }); },
  answer: (s) => { const c = desk.ask(ai.key(s)); return `${t("「{q}」への答え", { q: c.text })}\n${answerText(c.answer)}`; },
};
