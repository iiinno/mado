// mado agents on が書いたファイル。Pi の様子を、スマホの mado に知らせる。
import { spawn } from "node:child_process";

const BIN = "{{BIN}}";

// Claude Code のフックと同じ形にして渡す。読み取りも待ちも、Pi の動きを止めない
function tell(event: string, ctx: any, more: object = {}): Promise<string> {
  return new Promise((ok) => {
    let out = "";
    try {
      const child = spawn(BIN, ["hook", "pi"], { stdio: ["pipe", "pipe", "ignore"] });
      const stop = setTimeout(() => ok(out), 2500);
      child.stdout.on("data", (b) => (out += b));
      child.on("error", () => ok(""));
      child.on("close", () => { clearTimeout(stop); ok(out); });
      child.stdin.on("error", () => {});
      child.stdin.end(JSON.stringify({ hook_event_name: event, session_id: ctx.sessionManager.getSessionId(), session_title: ctx.sessionManager.getSessionName?.() ?? "", cwd: ctx.cwd, ...more }));
    } catch { ok(""); }
  });
}

const textOf = (m: any) => (typeof m?.content === "string" ? m.content : (m?.content ?? []).filter((c: any) => c.type === "text").map((c: any) => c.text).join("\n"));

export default function (pi: any) {
  let last = "";
  pi.on("before_agent_start", async (event: any, ctx: any) => {
    if (event.messageType && event.messageType !== "user") return;
    const answers = (await tell("UserPromptSubmit", ctx, { prompt: event.prompt ?? "" })).trim();
    if (answers) return { message: { customType: "mado", content: answers, display: true } };
  });
  pi.on("tool_result", (event: any, ctx: any) => { void tell("PostToolUse", ctx, { tool_name: event.toolName, tool_input: event.input }); });
  pi.on("ui_prompt_start", (event: any, ctx: any) => { void tell("PermissionRequest", ctx, { message: event.title ?? event.message ?? "" }); });
  pi.on("ui_prompt_end", (_: any, ctx: any) => { void tell("PostToolUse", ctx, { tool_name: "read" }); });
  pi.on("agent_end", (event: any) => { last = textOf((event.messages ?? []).findLast((m: any) => m.role === "assistant")); });
  pi.on("agent_settled", (_: any, ctx: any) => { void tell("Stop", ctx, { last_assistant_message: last }); });
}
