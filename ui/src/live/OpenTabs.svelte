<script lang="ts" module>
  export type Front = "canvas" | "artifact" | "code" | "changes" | "review" | "thread" | "schedules" | "settings" | `web ${string}`; // the last with the thread that opened it
</script>

<script lang="ts">
  // What is open, above the canvas: the canvas itself, files, changes and the settings. One of them is in front.
  import type { Code } from "./code.svelte.ts";
  import { fileIcon } from "./icons.ts";
  import { tabRow } from "./tabs.ts";
  import State from "./State.svelte";
  import { nameOf, type WebTab } from "./webs.svelte.ts";
  let { home, code, files, front, canvas, artifact, others, webs, onfront, onfile, onclose }: { home: boolean; code: Code; files: Code["tabs"]; front: Front; canvas: { name: string; icon: string }; artifact?: { count: number; needsFeedback: boolean }; others: Front[]; webs: WebTab[]; onfront: (to: Front) => void; onfile: (path: string) => void; onclose: (what: Front) => void } = $props();

  const webOf = (o: Front) => webs.find((x) => `web ${x.id}` === o);
  const how = (t: WebTab) => (t.check ? "asks" : t.taken ? "loose" : t.busy ? "working" : null);
  const web = (o: Front): [string, string, string] => { const t = webOf(o); const name = nameOf(t); return [name, "globe", `Close ${name}`]; };
  const about = { changes: ["Changes", "diff", "Close the changes"], review: ["Review changes", "check", "Close the review"], schedules: ["Scheduled tasks", "calendar", "Close the scheduled tasks"], thread: ["Thread", "file-text", "Close the thread's text"], settings: ["Settings", "settings-gear", "Close the settings"] } as Record<Front, [string, string, string]>;
  const short = (p: string) => p.slice(p.lastIndexOf("/") + 1);
  // Two files of the same name are told apart by their folder.
  const where = (p: string) => (code.tabs.filter((x) => short(x.path) === short(p)).length > 1 ? p.split("/").at(-2) ?? "" : "");
  function shut(path: string) {
    code.close(path);
    if (code.tab?.asks) onfront("code"); // it asks whether to save
  }
  function nav(e: KeyboardEvent) {
    const step = ({ ArrowRight: 1, ArrowLeft: -1, Home: -100, End: 100 } as Record<string, number>)[e.key];
    if (!step || e.altKey || e.ctrlKey || e.metaKey || !(e.target as HTMLElement).matches('[role="tab"]')) return;
    const all = [...(e.currentTarget as HTMLElement).querySelectorAll<HTMLButtonElement>('[role="tab"]')];
    if (!all.length) return;
    const i = all.indexOf(e.target as HTMLButtonElement);
    const next = step === -100 ? 0 : step === 100 ? all.length - 1 : (Math.max(i, 0) + step + all.length) % all.length;
    all[next].focus();
    e.preventDefault();
    e.stopPropagation();
  }
</script>

<!-- svelte-ignore a11y_interactive_supports_focus -->
<div class="files" role="tablist" aria-label="Open tabs" use:tabRow={`${front} ${code.path} ${files.length}`} onkeydown={nav}>
  <div class="tab first" role="presentation" class:on={front === "canvas"} style:--front={front !== "canvas" ? undefined : home ? "var(--panel)" : "var(--canvas, var(--table))"}><button class="name" role="tab" aria-selected={front === "canvas"} tabindex={front === "canvas" ? 0 : -1} onclick={() => onfront("canvas")}><i aria-hidden="true" class="codicon codicon-{canvas.icon}"></i>{canvas.name}</button></div>
  {#if artifact && !home}
    <div class="tab" role="presentation" class:on={front === "artifact"} title={artifact.needsFeedback ? "Artifact awaiting feedback" : artifact.count ? `${artifact.count} artifact${artifact.count === 1 ? "" : "s"}` : "Artifact"}>
      <button class="name" role="tab" aria-selected={front === "artifact"} tabindex={front === "artifact" ? 0 : -1} onclick={() => onfront("artifact")}>
        <i aria-hidden="true" class="codicon codicon-book"></i><span>Artifact</span>{#if artifact.needsFeedback}<span class="badge" aria-hidden="true"></span><span class="sr"> (awaiting feedback)</span>{:else if artifact.count}<small>{artifact.count}</small>{/if}
      </button>
    </div>
  {/if}
  {#each files as f (f.path)}{@const on = front === "code" && f.path === code.path}
    <div class="tab" role="presentation" class:on title={f.path} onauxclick={(e) => e.button === 1 && shut(f.path)}>
      <button class="name file" role="tab" aria-selected={on} tabindex={on ? 0 : -1} class:gone={f.state === "gone"} onclick={() => onfile(f.path)}><i aria-hidden="true" class="codicon codicon-{fileIcon(f.path)}"></i><span>{short(f.path)}</span>{#if where(f.path)}<small>{where(f.path)}</small>{/if}</button>
      <button class="icon" class:dirty={f.dirty} aria-label="Close {short(f.path)}{f.dirty ? ', not saved' : ''}" title={f.dirty ? "Not saved" : "Close"} onclick={() => shut(f.path)}><i aria-hidden="true" class="codicon codicon-close"></i></button>
    </div>
  {/each}
  {#each others as o (o)}{@const [name, icon, close] = about[o] ?? web(o)}{@const t = webOf(o)}{@const is = t && how(t)}
    <div class="tab" role="presentation" class:on={front === o} title={t ? `${name}\nOpened by ${t.by}${t.check ? ". The site wants to know that you are a person" : t.taken ? ", who waits for you" : ""}` : undefined} onauxclick={(e) => e.button === 1 && onclose(o)}><button class="name" role="tab" aria-selected={front === o} tabindex={front === o ? 0 : -1} onclick={() => onfront(o)}>{#if is}<State {is} />{:else}<i aria-hidden="true" class="codicon codicon-{icon}"></i>{/if}<span>{name}</span>{#if t && webs.some((x) => x !== t && nameOf(x) === name)}<small>{t.by}</small>{/if}</button>
      <button class="icon" aria-label={close} title="Close" onclick={() => onclose(o)}><i aria-hidden="true" class="codicon codicon-close"></i></button></div>
  {/each}
</div>

<style>
  .files { display: flex; flex: none; gap: 3px; height: 40px; min-width: 0; padding-right: 18px; overflow-x: auto; scrollbar-width: none; background: var(--seam-across) 0 29px / 100% 13px no-repeat; mask-image: linear-gradient(to right, #000 calc(100% - 22px), transparent 100%); }
  .tab { position: relative; display: flex; align-items: center; flex: none; height: 31px; color: var(--ink-3); }
  .first { position: sticky; left: 0; z-index: 3; }
  .first:not(.on)::before { position: absolute; inset: 0; z-index: 0; background: var(--panel); content: ""; } /* the way back is always there */
  .first .name { position: relative; z-index: 1; }
  /* It cuts the three lines and is one with what it opens. */
  .tab.on { height: 40px; padding-bottom: 9px; background: var(--front, var(--bg)); color: var(--ink-hi); box-shadow: 0 0 0 3px var(--panel); clip-path: inset(0 -3px); }
  .first.on { --front: var(--canvas, var(--table)); }
  .name { display: flex; align-items: center; gap: 8px; height: 100%; padding: 0 14px; white-space: nowrap; }

  .name span { max-width: 220px; overflow: hidden; text-overflow: ellipsis; }
  .name i { flex: none; font-size: 16px; }

  .gone { text-decoration: line-through; }
  small { font-size: 12px; color: var(--ink-3); }
  .badge { flex: none; width: 6px; height: 6px; border-radius: 2px; background: var(--weld); }
  .icon { position: absolute; right: 0; top: 4px; display: grid; opacity: 0; place-items: center; width: 24px; height: 24px; border-radius: 2px; background: var(--panel); }
  .tab.on > .icon { position: static; opacity: 1; margin: 0 10px 0 -11px; background: none; }
  .tab:not(.on) .name:has(+ .icon) { padding-right: 26px; }
  .icon i { font-size: 14px; }
  .icon:hover { background: var(--hover-2); }
  .tab:hover .icon, .tab:focus-within .icon, .icon.dirty { opacity: 1; }
  .icon.dirty:not(:hover) i::before { mask: radial-gradient(circle closest-side, #000 48%, transparent 52%); }
</style>
