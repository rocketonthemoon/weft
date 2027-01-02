// A thread as Markdown: all that weft keeps of it, as it was said and done.
import type { Entry, Hunk, Tool } from "./agentTypes.ts";
import { compacted } from "./steps.ts";
import { many } from "./usage.ts";

/** A block of text as it is. The fence is longer than any in the text. */
function block(text: string, kind = ""): string {
  const longest = Math.max(2, ...(text.match(/`+/g) ?? []).map((s) => s.length));
  const fence = "`".repeat(longest + 1);
  return `${fence}${kind}\n${text.replace(/\n$/, "")}\n${fence}`;
}
const clean = (s: string) => s.replace(/\s*[\r\n]+\s*/g, " ").trim();
const states: Record<string, string> = { pending: "waiting", in_progress: "running", failed: "failed", rejected: "rejected", stopped: "stopped" };

function lines(h: Hunk): string {
  return h.lines.map((l) => `${l.op}${l.text}`).join("\n");
}

function tool(t: Tool): string {
  const how = t.back ? { running: "running in the background", done: "", failed: `failed${t.code ? ` with code ${t.code}` : ""}`, stopped: "stopped" }[t.back] : states[t.status];
  const out = [`### ${clean(t.words || t.title || "Step")}${how ? ` (${how})` : ""}`];
  const names = (t.files ?? []).map((f) => `- ${f.path}${f.line ? `, line ${f.line}` : ""}`);
  if (names.length && !t.diffs?.length) out.push(names.join("\n"));
  for (const d of t.diffs ?? []) out.push(`${d.path} (+${d.plus} -${d.minus})`, ...(d.hunks?.length ? [block(d.hunks.map(lines).join("\n"), "diff")] : []));
  if (t.output) out.push(block(t.output));
  return out.join("\n\n");
}

function entry(e: Entry): string {
  if (e.auto === "woke") return `*${clean(e.text ?? "")}*`;
  if (e.type === "user") {
    const out = [`## ${e.auto ? "weft" : e.from ? `${e.from}, another agent` : "You"}`];
    if (e.about) out.push([`About the page ${e.about.page}`, e.about.element && `Element: ${clean(e.about.element)}`, e.about.source && `In the code: ${e.about.source}`].filter(Boolean).map((s) => `- ${s}`).join("\n"));
    for (const m of e.marks ?? []) out.push([`Marked on the page ${m.page}: ${clean(m.label || "an area")}`, m.element && `Element: ${clean(m.element)}`, m.source && `In the code: ${m.source}`].filter(Boolean).map((s) => `- ${s}`).join("\n"));
    if (e.images?.length) out.push(e.images.length === 1 ? "*1 picture*" : `*${e.images.length} pictures*`);
    if (e.text) out.push(e.text);
    return out.join("\n\n");
  }
  if (e.type === "thought") return e.text ? `### Thought\n\n${e.text.split("\n").map((l) => `> ${l}`.trimEnd()).join("\n")}` : "";
  if (e.type === "plan") return `### Plan\n\n${(e.plan ?? []).map((p) => `- [${p.status === "completed" ? "x" : " "}] ${clean(p.text)}`).join("\n")}`;
  if (e.type === "checks") return `### Checks\n\n${(e.checks ?? []).map((c) => `- ${c.name}: ${c.status === "before" ? "already failed before this change" : c.status}${c.output && c.status === "failed" ? `\n\n${block(c.output)}` : ""}`).join("\n")}`;
  if (e.type === "goal") return `### Goal reached\n\n${e.text ?? ""}`;
  if (e.type === "compact") return `*${compacted(e, false)}*${e.text ? `\n\n${e.text}` : ""}`;
  if (e.sub) return [tool({ ...e.tool!, title: `Subagent: ${e.tool!.title}` }), e.sub.task && `Its task:\n\n${e.sub.task}`, e.sub.report && `What it reported:\n\n${e.sub.report}`].filter(Boolean).join("\n\n");
  if (e.tool) return tool(e.tool);
  if (e.type === "note") return e.text ? `*${clean(e.text)}*` : "";
  return e.text ?? "";
}

/** entries: of the open thread. context: how full the agent's memory is. */
export function asMarkdown(title: string, by: string, entries: Entry[], context?: { used: number; size: number }): string {
  const out = [`# ${clean(title) || "New thread"}`, `Agent: ${by}${context ? `. Context: ${Math.round((context.used / context.size) * 100)}% full, ${many(context.used)} of ${many(context.size)} tokens` : ""}`];
  let turn = ""; // the agent's heading stands once in a turn
  for (const e of entries) {
    const text = entry(e);
    if (e.type === "user") {
      out.push(text);
      turn = "user";
      continue;
    }
    if (!text) continue;
    if (turn !== "agent") out.push(`## ${by}`);
    turn = "agent";
    out.push(text);
  }
  return `${out.join("\n\n")}\n`;
}
