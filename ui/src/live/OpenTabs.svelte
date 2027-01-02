<script lang="ts" module>
  export type Front = "canvas" | "artifact" | "code" | "changes" | "review" | "thread" | "schedules" | "settings" | `task ${number}` | `view ${string}` | `web ${string}`; // the last with the thread that opened it
</script>

<script lang="ts">
  // What is open, above the canvas: the canvas itself, files, changes and the settings. One of them is in front.
  import { tick } from "svelte";
  import type { Code } from "./code.svelte.ts";
  import { fileIcon } from "./icons.ts";
  import { tabRow } from "./tabs.ts";
  import State from "./State.svelte";
  import { nameOf, type WebTab } from "./webs.svelte.ts";
  let { home, code, files, front, canvas, artifact, others, webs, tasks = {}, folder = "", onfront, onfile, onclose, onreveal, onnote, onerror }: {
    home: boolean; code: Code; files: Code["tabs"]; front: Front; canvas: { name: string; icon: string };
    artifact?: { count: number; needsFeedback: boolean }; others: Front[]; webs: WebTab[]; tasks?: Record<string, [name: string, icon: string, close: string]>; folder?: string;
    onfront: (to: Front) => void; onfile: (path: string) => void; onclose: (what: Front) => void;
    onreveal?: (path: string) => void; onnote?: (s: string, brief?: boolean) => void; onerror?: (e: unknown) => void;
  } = $props();

  const TAB_MIME = "application/x-weft-tab";
  const revealLabel = /Mac/.test(navigator.platform) ? "Reveal in Finder" : "Reveal in File Explorer";
  const webOf = (o: Front) => webs.find((x) => `web ${x.id}` === o);
  const how = (t: WebTab) => (t.check ? "asks" : t.taken ? "loose" : t.busy ? "working" : null);
  const web = (o: Front): [string, string, string] => { const t = webOf(o); const name = nameOf(t); return [name, "globe", `Close ${name}`]; };
  const about = { changes: ["Changes", "diff", "Close the changes"], review: ["Review changes", "check", "Close the review"], schedules: ["Scheduled tasks", "calendar", "Close the scheduled tasks"], thread: ["Thread", "file-text", "Close the thread's text"], settings: ["Settings", "settings-gear", "Close the settings"] } as Record<Front, [string, string, string]>;
  const short = (p: string) => p.slice(p.lastIndexOf("/") + 1);
  // Two files of the same name are told apart by their folder.
  const where = (p: string) => (code.tabs.filter((x) => short(x.path) === short(p)).length > 1 ? p.split("/").at(-2) ?? "" : "");
  const absPath = (rel: string) => {
    if (!folder) return rel;
    const win = folder.includes("\\") && !folder.includes("/");
    const root = folder.replace(/[\\/]+$/, "");
    return win ? `${root}\\${rel.replaceAll("/", "\\")}` : `${root}/${rel}`;
  };

  function shut(path: string) {
    code.close(path);
    if (code.tab?.asks) onfront("code"); // it asks whether to save
  }
  function focusTab(path: string) {
    tick().then(() => {
      if (document.activeElement === document.body) {
        document.querySelector<HTMLElement>(`.files [data-tab="${CSS.escape(path)}"]`)?.focus();
      }
    });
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

  // Drag-to-reorder file tabs
  let draggingTab = $state("");
  let dropTarget = $state<{ path: string; side: "left" | "right" } | null>(null);
  function clearDrag() {
    draggingTab = "";
    dropTarget = null;
  }
  function tabDragStart(e: DragEvent, path: string) {
    if (!e.dataTransfer) return;
    draggingTab = path;
    e.dataTransfer.effectAllowed = "move";
    e.dataTransfer.setData(TAB_MIME, path);
    e.dataTransfer.setData("text/plain", path);
  }
  function tabDragOver(e: DragEvent, path: string) {
    if (!e.dataTransfer?.types.includes(TAB_MIME)) return;
    if (draggingTab === path) return;
    e.preventDefault();
    e.dataTransfer.dropEffect = "move";
    const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
    const side: "left" | "right" = e.clientX < r.left + r.width / 2 ? "left" : "right";
    if (dropTarget?.path !== path || dropTarget.side !== side) dropTarget = { path, side };
  }
  function tabDragLeave(e: DragEvent, path: string) {
    if (dropTarget?.path === path && !(e.currentTarget as HTMLElement).contains(e.relatedTarget as Node | null)) {
      dropTarget = null;
    }
  }
  function tabDrop(e: DragEvent, path: string) {
    if (!e.dataTransfer?.types.includes(TAB_MIME)) return;
    e.preventDefault();
    const from = e.dataTransfer.getData(TAB_MIME) || draggingTab;
    const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
    const after = e.clientX >= r.left + r.width / 2;
    clearDrag();
    if (from && from !== path) code.reorderTab(from, path, after);
  }

  // Context menu on file tabs
  let menu = $state<{ path: string; x: number; y: number } | null>(null);
  function openMenu(path: string, x: number, y: number) {
    menu = { path, x, y };
  }
  function setupMenu(node: HTMLElement) {
    const place = () => {
      if (!menu) return;
      const r = node.getBoundingClientRect();
      const pad = 8;
      const x = Math.max(pad, Math.min(menu.x, innerWidth - r.width - pad));
      const y = Math.max(pad, Math.min(menu.y, innerHeight - r.height - pad));
      if (x !== menu.x || y !== menu.y) menu = { ...menu, x, y };
    };
    tick().then(() => {
      place();
      node.querySelector<HTMLElement>("button:not(:disabled)")?.focus();
    });
  }
  function menuKey(e: KeyboardEvent) {
    const all = [...(e.currentTarget as HTMLElement).querySelectorAll<HTMLElement>("button:not(:disabled)")];
    if (!all.length) return;
    const at = all.indexOf(document.activeElement as HTMLElement);
    if (e.key === "Escape" || e.key === "Tab") { const p = menu?.path ?? ""; menu = null; if (p) focusTab(p); }
    else if (e.key === "ArrowDown") all[(at + 1) % all.length].focus();
    else if (e.key === "ArrowUp") all[(at - 1 + all.length) % all.length].focus();
    else if (e.key === "Home") all[0].focus();
    else if (e.key === "End") all[all.length - 1].focus();
    else return;
    e.preventDefault();
    e.stopPropagation();
  }
  function pick(fn: () => void) {
    menu = null;
    fn();
  }
  const menuItems = $derived.by(() => {
    if (!menu) return [];
    const p = menu.path;
    const idx = files.findIndex((f) => f.path === p);
    const items: { label: string; disabled?: boolean; fn: () => void }[] = [
      { label: "Close", fn: () => shut(p) },
      { label: "Close Others", disabled: files.length <= 1, fn: () => { code.closeOthers(p); if (code.tab?.asks) onfront("code"); } },
      { label: "Close to the Right", disabled: idx < 0 || idx >= files.length - 1, fn: () => { code.closeRight(p); if (code.tab?.asks) onfront("code"); } },
      { label: "Close All", fn: () => { code.closeAll(); if (code.tab?.asks) onfront("code"); } },
      { label: "Copy Relative Path", fn: () => { navigator.clipboard.writeText(p).then(() => onnote?.("The relative path is copied.", true), (e) => onerror?.(e)); focusTab(p); } },
      { label: "Copy Path", fn: () => { navigator.clipboard.writeText(absPath(p)).then(() => onnote?.("The path is copied.", true), (e) => onerror?.(e)); focusTab(p); } },
    ];
    if (onreveal && folder) items.push({ label: revealLabel, fn: () => onreveal(p) });
    return items;
  });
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
    <div class="tab" role="presentation" class:on class:dragging={draggingTab === f.path} class:drop-left={dropTarget?.path === f.path && dropTarget.side === "left"} class:drop-right={dropTarget?.path === f.path && dropTarget.side === "right"} title={f.path} draggable="true"
      ondragstart={(e) => tabDragStart(e, f.path)} ondragover={(e) => tabDragOver(e, f.path)} ondragleave={(e) => tabDragLeave(e, f.path)} ondrop={(e) => tabDrop(e, f.path)} ondragend={clearDrag}
      onauxclick={(e) => e.button === 1 && shut(f.path)} oncontextmenu={(e) => { e.preventDefault(); e.stopPropagation(); openMenu(f.path, e.clientX, e.clientY); }}>
      <button class="name file" role="tab" data-tab={f.path} aria-selected={on} tabindex={on ? 0 : -1} class:gone={f.state === "gone"} onclick={() => onfile(f.path)} onkeydown={(e) => { if (e.key === "ContextMenu" || (e.key === "F10" && e.shiftKey)) { e.preventDefault(); e.stopPropagation(); const b = (e.currentTarget as HTMLElement).getBoundingClientRect(); openMenu(f.path, b.left + 8, b.bottom); } }}><i aria-hidden="true" class="codicon codicon-{fileIcon(f.path)}"></i><span>{short(f.path)}</span>{#if where(f.path)}<small>{where(f.path)}</small>{/if}</button>
      <button class="icon" class:dirty={f.dirty} aria-label="Close {short(f.path)}{f.dirty ? ', not saved' : ''}" title={f.dirty ? "Not saved" : "Close"} onclick={() => shut(f.path)}><i aria-hidden="true" class="codicon codicon-close"></i></button>
    </div>
  {/each}
  {#each others as o (o)}{@const [name, icon, close] = about[o] ?? tasks[o] ?? web(o)}{@const t = webOf(o)}{@const is = t && how(t)}
    <div class="tab" role="presentation" class:on={front === o} title={t ? `${name}\nOpened by ${t.by}${t.check ? ". The site wants to know that you are a person" : t.taken ? ", who waits for you" : ""}` : undefined} onauxclick={(e) => e.button === 1 && onclose(o)}><button class="name" role="tab" aria-selected={front === o} tabindex={front === o ? 0 : -1} onclick={() => onfront(o)}>{#if is}<State {is} />{:else}<i aria-hidden="true" class="codicon codicon-{icon}"></i>{/if}<span>{name}</span>{#if t && webs.some((x) => x !== t && nameOf(x) === name)}<small>{t.by}</small>{/if}</button>
      <button class="icon" aria-label={close} title="Close" onclick={() => onclose(o)}><i aria-hidden="true" class="codicon codicon-close"></i></button></div>
  {/each}
</div>

{#if menu}
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
  <div class="behind" onclick={() => (menu = null)} oncontextmenu={(e) => { e.preventDefault(); menu = null; }}></div>
  <div class="menu" role="menu" tabindex="-1" aria-label={short(menu.path)} style:left="{menu.x}px" style:top="{menu.y}px" use:setupMenu onkeydown={menuKey}>
    {#each menuItems as item (item.label)}<button role="menuitem" disabled={item.disabled} onclick={() => pick(item.fn)}><span>{item.label}</span></button>{/each}
  </div>
{/if}

<style>
  .files { container-type: inline-size; display: flex; flex: none; gap: 3px; height: 40px; min-width: 0; overflow-x: auto; scrollbar-width: none; background: var(--seam-across) 0 29px / 100% 13px no-repeat; isolation: isolate; }
  .tab { position: relative; display: flex; align-items: center; flex: none; height: 31px; color: var(--ink-3); }
  .first { position: sticky; left: 0; z-index: 3; }
  .first:not(.on)::before { position: absolute; inset: 0; z-index: 0; background: var(--panel); content: ""; } /* the way back is always there */
  .first .name { position: relative; z-index: 1; }
  /* It cuts the three lines and is one with what it opens. */
  .tab.on { height: 40px; padding-bottom: 9px; color: var(--ink-hi); }
  .tab.on::before { content: ""; position: absolute; inset: 0; z-index: -1; background: var(--front, var(--bg)); box-shadow: 0 0 0 3px var(--panel); clip-path: inset(0 -3px); }
  .first.on { --front: var(--canvas, var(--table)); }
  .tab.dragging { opacity: 0.45; }
  .tab.drop-left::after, .tab.drop-right::after { content: ""; position: absolute; top: 4px; bottom: 4px; z-index: 5; width: 2px; background: var(--focus); pointer-events: none; }
  .tab.on.drop-left::after, .tab.on.drop-right::after { bottom: 13px; }
  .tab.drop-left::after { left: -2px; }
  .tab.drop-right::after { right: -2px; }
  .name { display: flex; align-items: center; gap: 8px; height: 100%; padding: 0 14px; white-space: nowrap; }

  .tab:not(.first) .name span { max-width: clamp(56px, calc(100cqw - 190px), 220px); } /* beside the way back to the canvas, a name and its × always fit */
  .name span { overflow: hidden; text-overflow: ellipsis; }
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

  .behind { position: fixed; inset: 0; z-index: 60; }
  .menu { position: fixed; z-index: 61; min-width: 196px; width: max-content; max-width: 280px; padding: 4px; border-radius: 2px; background: var(--over); box-shadow: 0 0 0 3px var(--panel); }
  .menu button { display: flex; align-items: center; width: 100%; height: 26px; padding: 0 10px; border-radius: 2px; text-align: left; }
  .menu button:is(:hover, :focus):enabled { background: var(--hover-2); color: var(--ink-hi); outline: 0; }
  .menu button:disabled { opacity: 0.45; cursor: default; }
  .menu:hover button:focus:not(:hover) { background: none; }
  .menu span { flex: 1; white-space: nowrap; }
</style>
