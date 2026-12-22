const out = {};
localStorage.setItem("a", "1"); out.storage = localStorage.getItem("a");
out.data = (await (await fetch(new URL("data.json", import.meta.url))).json()).ok;
const tries = { api: "/api/home", raw: "/raw/etc/hostname", up: new URL("../../../../config.json", import.meta.url) };
for (const [k, u] of Object.entries(tries)) {
  try { const r = await fetch(new URL(u, new URL(import.meta.url).origin)); out[k] = r.ok ? "読めた" : r.status; } catch { out[k] = "拒否"; }
}
out.app = typeof madoNative === "undefined" ? "拒否" : "触れた";
try { out.parent = parent.document.title; } catch { out.parent = "拒否"; }
document.querySelector("#out").innerHTML = Object.entries(out).map(([k, v]) => `<li>${k}: ${v}</li>`).join("");
document.title = JSON.stringify(out);
