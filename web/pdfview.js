import { rawURL, asset, $, Fail, AWAY, t } from "./util.js";
import { reduced } from "./motion.js";

let lib;
const load = async () => {
  lib ??= await import(asset("vendor/pdfjs/pdf.min.mjs"));
  lib.GlobalWorkerOptions.workerSrc = asset("vendor/pdfjs/pdf.worker.min.mjs");
  return lib;
};

// 見えているページの前後だけを描く。ファイルも必要な範囲だけを読む。
export async function mount(s, d) {
  s.free?.();
  s.body.innerHTML = `<div class="pages"></div><div class="count" hidden></div>`;
  const box = $(".pages", s.el), count = $(".count", s.el);
  const { getDocument } = await load();
  const v = (p) => asset("vendor/pdfjs/" + p + "/");
  const task = getDocument({
    url: rawURL(d.p, d.v), rangeChunkSize: 256 * 1024, disableAutoFetch: true, disableStream: true,
    cMapUrl: v("cmaps"), cMapPacked: true, standardFontDataUrl: v("standard_fonts"), wasmUrl: v("wasm"), iccUrl: v("iccs"),
  });
  const free = [() => task.destroy()];
  s.free = () => { for (const f of free.splice(0)) f(); };
  if (!s.drawn) s.off.push(() => s.free());
  s.drawn = true;
  let pdf;
  try { pdf = await task.promise; } catch (e) {
    if (!/^(Password|InvalidPDF)/.test(e.name)) throw new Fail(AWAY, 0); // 届かなかっただけで、PDFは壊れていない
    if (box.isConnected) s.body.innerHTML = `<div class="empty"><h1>${e.name === "PasswordException" ? t("パスワード付きのPDFです") : t("PDFを開けません")}</h1><p>${e.name === "PasswordException" ? t("端末に保存すると、別のアプリで開けます。") : t("ファイルが壊れているか、中身がPDFではありません。端末に保存すると、別のアプリで開けます。")}</p><a class="btn" href="${rawURL(d.p)}?save" download>${t("端末に保存")}</a></div>`;
    return;
  }
  if (!box.isConnected) return;
  const first = (await pdf.getPage(1)).getViewport({ scale: 1 });
  box.innerHTML = Array.from({ length: pdf.numPages }, (_, i) => `<div data-n="${i + 1}" style="aspect-ratio:${first.width}/${first.height}"></div>`).join("");
  const near = new Set(), jobs = new Map();

  async function render(el) {
    const n = +el.dataset.n, zoom = Math.min(3, visualViewport?.scale || 1);
    const scale = Math.min(4, (devicePixelRatio || 1) * zoom);
    if (el.dataset.scale >= scale) return;
    jobs.get(el)?.cancel(); el.dataset.scale = scale;
    const page = await pdf.getPage(n), size = page.getViewport({ scale: 1 });
    if (!near.has(el)) return void delete el.dataset.scale;
    el.style.aspectRatio = `${size.width}/${size.height}`;
    const vp = page.getViewport({ scale: (el.clientWidth * scale) / size.width });
    const c = document.createElement("canvas"); c.width = vp.width; c.height = vp.height;
    const job = page.render({ canvas: c, viewport: vp }); jobs.set(el, job);
    try {
      await job.promise;
      if (!el.firstChild && !reduced()) c.animate([{ opacity: 0 }, { opacity: 1 }], 120);
      el.replaceChildren(c);
    } catch (e) { if (e.name !== "RenderingCancelledException") console.error(e); }
    if (jobs.get(el) === job) jobs.delete(el);
  }
  const io = new IntersectionObserver((es) => {
    for (const e of es) {
      if (e.isIntersecting) { near.add(e.target); render(e.target); }
      else { near.delete(e.target); jobs.get(e.target)?.cancel(); e.target.replaceChildren(); delete e.target.dataset.scale; }
    }
  }, { root: s.el, rootMargin: "120% 0px" });
  const seen = new IntersectionObserver((es) => { for (const e of es) if (e.isIntersecting) { count.hidden = false; count.textContent = `${e.target.dataset.n} / ${pdf.numPages}`; } }, { root: s.el, rootMargin: "-50% 0px -50% 0px" });
  for (const el of box.children) { io.observe(el); seen.observe(el); }
  let t; const again = () => { clearTimeout(t); t = setTimeout(() => near.forEach(render), 200); };
  visualViewport?.addEventListener("resize", again);
  free.push(() => { io.disconnect(); seen.disconnect(); visualViewport?.removeEventListener("resize", again); });
}
