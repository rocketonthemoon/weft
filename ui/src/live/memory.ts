// What agents remember from one thread to the next. They keep it in files of their own, so it is told by where they read and write.
import type { Tool } from "./agentTypes.ts";

const kept = /\.claude\/projects\/[^\n]*?\/memory(?![\w-])|\.codex\/memories(?![\w-])/;
/** Programs that only look, or write where the command says. With any other one in it, a command stays a command. */
const plain = /^(cd|pwd|ls|cat|head|tail|grep|rg|wc|sort|echo|printf|sed|mkdir|tee|\[|true)$/;
/** The names of the files in there, without the ones that only list or instruct. */
const names = (s: string) => [...new Set([...s.matchAll(/([\w-]+)\.md\b/g)].map((m) => m[1]))].filter((n) => !/^(MEMORY|CLAUDE|AGENTS|README)$/.test(n));

/** What the agent did with its memory, and with which parts of it. Nothing if the step is about anything else too. */
export function memory(t: Tool): { saved: boolean; names: string[] } | undefined {
  if (t.weft || t.choices?.length) return;
  const own = /(?:^|__)memory_(\w+)$/.exec(t.title)?.[1];
  if (own) return { saved: !/^(read|list|view|search|get|find)/.test(own), names: names(JSON.stringify(t.input?.path ?? "")) };
  if (t.command) return t.back || !kept.test(t.command) ? undefined : ran(t.command);
  const paths = [...(t.diffs ?? []), ...(t.files ?? [])].map((f) => f.path.replaceAll("\\", "/"));
  if (paths.length && paths.every((p) => kept.test(p))) return { saved: !!t.diffs?.length || t.kind === "edit", names: names(paths.join(" ")) };
}

function ran(command: string) {
  // The texts in it are no programs.
  const c = command.replace(/<<-?\s*(['"])(\w+)\1([^\n]*)\n[\s\S]*?\n\2(?=\n|$)/g, "$3");
  const bare = c.replace(/'[^'\n]*'/g, "''");
  let inside = false, fed = false;
  for (const part of bare.split(/(\|\|?|&&|(?<!>)&|;|\n|\$?\(|`)/)) {
    const run = part.trim().replace(/^(\w+=("[^"]*"|\S*)\s*)+/, "").replace(/^\).*/, "");
    if (!run || /^(\|\|?|&&?|;|\$?\(|`)$/.test(run)) { fed = run === "|" || (!run && fed); continue; }
    const program = run.split(/\s/)[0], there = kept.test(run) || /"?\$\w/.test(run);
    if (program === "cd") inside = there;
    // What looks at other files too is more than that.
    if (!plain.test(program) || /^(ls|cat|head|tail|grep|rg|wc|sort|sed)$/.test(program) && !inside && !fed && !there && !/^cat\s*>/.test(run)) return;
  }
  const into = [...bare.matchAll(/>>?\s*(?!&|\/dev\/null)("[^"]+"|[^\s;&|]+)/g)].map((m) => m[1]);
  // It writes somewhere else.
  if (!/(^|[\s;])cd\s/.test(bare) && into.some((f) => !kept.test(f) && !f.includes("$"))) return;
  return { saved: into.length > 0 || /(^|\s)(tee|sed -i)\b/.test(bare), names: names(c) };
}
