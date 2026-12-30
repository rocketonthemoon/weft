<script lang="ts">
  import { SvelteMap } from "svelte/reactivity";
  import { tick, untrack } from "svelte";
  import type { Code } from "./code.svelte.ts";
  import { fileIcon, focused } from "./icons.ts";
  import { letter, meaning } from "./git.svelte.ts";
  import { Rows } from "./rows.svelte.ts";
  import { settings } from "./settings.svelte.ts";
  import Sheet from "./Sheet.svelte";

  let { code, kinds, project, drawn, fresh, onopen, ongoto, onwrote, onerror, onnote }: { code: Code; kinds: Map<string, string>; onopen: (path: string) => void; ongoto: () => void; onnote: (s: string, brief?: boolean) => void; onwrote: () => void; project: string; drawn: string /* the design on the canvas */; fresh: unknown; onerror: (e: unknown) => void } = $props();
  interface Item { name: string; dir?: boolean; ignored?: boolean }
  const known = new SvelteMap<string, Item[]>();
  const open = new SvelteMap<string, boolean>([["", true]]);
  let making = $state<string | null>(null);

  async function read(dir: string) {
    try {
      const list = await code.tree(dir);
      if (JSON.stringify(list) !== JSON.stringify(known.get(dir))) known.set(dir, list);
    } catch (e) {
      known.delete(dir); // the folder is gone
      open.delete(dir);
      if (!dir) onerror(e);
    }
  }
  // What was deleted here and can come back.
  let gone = $state.raw<{ path: string; sum: string }[]>([]);
  let all = $state(false);
  let goneTurn = 0;
  const again = async () => {
    const n = ++goneTurn;
    code.past<{ path: string; sum: string }[]>("history/gone", {}).then((l) => { if (n === goneTurn) gone = l; }, (e) => { if (n === goneTurn) onerror(e); });
    await Promise.all([...open].filter(([, is]) => is).map(([d]) => read(d)));
  };
  async function bring(f: { path: string; sum: string }) {
    try {
      await code.past("history/bring", f);
      onwrote();
      again();
    } catch (e) {
      onerror(e);
    }
  }
  $effect(() => {
    void fresh;
    untrack(() => { again(); });
  });

  // The file in front is shown in its folder.
  $effect(() => {
    const parts = front.split("/").slice(0, -1);
    untrack(() => {
      parts.forEach((_, i) => {
        const d = parts.slice(0, i + 1).join("/");
        if (!open.get(d)) {
          open.set(d, true);
          read(d);
        }
      });
    });
  });

  const front = $derived(drawn && !code.shown ? drawn : code.path);
  const rows = $derived.by(() => {
    const out: { path: string; depth: number; item: Item; at: number; of: number }[] = [];
    const add = (dir: string, depth: number) => {
      const list = known.get(dir) ?? [];
      for (const [at, item] of list.entries()) {
        const path = dir ? `${dir}/${item.name}` : item.name;
        out.push({ path, depth, item, at: at + 1, of: list.length });
        if (item.dir && open.get(path)) add(path, depth + 1);
      }
    };
    add("", 0);
    return out;
  });

  let naming = $state(""); // the one that gets another name
  // Of many files, only the rows in sight are there, and the one that the keys are at.
  const sight = new Rows();
  let held = $state("");
  const places = $derived(new Map(rows.map((r, i) => [r.path, i])));
  const shown = $derived(sight.shown(rows.length, [places.get(front) ?? 0, places.get(held) ?? -1, places.get(naming) ?? -1]));
  async function focus(path: string) {
    if (!row(path) && places.has(path)) {
      held = path;
      await tick();
    }
    row(path)?.focus();
  }

  /** The focus goes on to another row only if the person has not gone anywhere meanwhile: the next key would be for the wrong file. */
  function goOn(was: string, to: string) {
    const at = document.activeElement as HTMLElement | null;
    if (!at || at === document.body || at.dataset.file === was) return focus(to);
  }

  /** Changed files are coloured, and the folders they are in. */
  const folders = $derived(new Set([...kinds.keys()].flatMap((p) => p.split("/").slice(0, -1).map((_, i, all) => all.slice(0, i + 1).join("/")))));
  const mood = (path: string, item: Item) => (item.dir ? (folders.has(path) ? "changed" : "") : kinds.get(path) ?? "");

  function use(path: string, item: Item) {
    if (!item.dir) return onopen(path);
    open.set(path, !open.get(path));
    if (open.get(path)) read(path);
  }

  let [sought, soughtAt] = ["", 0];
  function key(e: KeyboardEvent, i: number) {
    const { path, item } = rows[i];
    const go = (n: number) => { if (rows[n]) focus(rows[n].path); };
    if (e.key === "ArrowDown") go(i + 1);
    else if (e.key === "ArrowUp") go(i - 1);
    else if (e.key === "ArrowRight" && item.dir) { if (open.get(path)) go(i + 1); else use(path, item); }
    else if (e.key === "ArrowLeft") {
      if (item.dir && open.get(path)) use(path, item);
      else {
        const slash = path.lastIndexOf("/");
        if (slash >= 0) go(rows.findIndex((r) => r.path === path.slice(0, slash)));
      }
    }
    else if (e.key === "Enter" || e.key === " ") use(path, item);
    else if (e.key === "Home") go(0);
    else if (e.key === "End") go(rows.length - 1);
    else if (e.key.length === 1 && !e.ctrlKey && !e.metaKey && !e.altKey) { // the first letters of a name
      sought = (e.timeStamp - soughtAt < 800 ? sought : "") + e.key.toLowerCase();
      soughtAt = e.timeStamp;
      const from = sought.length > 1 ? i : i + 1;
      const found = [...rows.slice(from), ...rows.slice(0, from)].find((r) => r.item.name.toLowerCase().startsWith(sought));
      if (found) focus(found.path);
    } else if (e.key === "F2") rename(path);
    else if (e.key === "Delete" || (e.key === "Backspace" && e.metaKey)) ask(path);
    else if (e.key === "ContextMenu" || (e.key === "F10" && e.shiftKey)) { const b = (e.currentTarget as HTMLElement).getBoundingClientRect(); choices(path, b.left + 24, b.bottom); }
    else return;
    e.preventDefault();
  }

  // What can be done with a file, by its menu or the keys.
  let menu = $state<{ path: string; x: number; y: number } | null>(null);
  let name = $state("");
  let last = $state<{ says: string; op: number; back?: [string, string]; drawn?: string } | null>(null); // it can be taken back
  let undoing = $state(false);
  const base = (p: string) => p.slice(p.lastIndexOf("/") + 1);
  const folder = (p: string) => p.slice(0, p.lastIndexOf("/") + 1);
  const row = (path: string) => document.querySelector<HTMLElement>(`[data-file="${CSS.escape(path)}"]`);
  const indent = (depth: number) => Math.min(depth, 8) * 14;
  let monacoWarmed = false;
  const warmMonaco = () => { if (!monacoWarmed) { monacoWarmed = true; void import("./editor.ts").catch(() => {}); } };
  const dirtyPaths = $derived(new Set(code.tabs.filter((t) => t.dirty).map((t) => t.path)));
  const statusOf = (item: Item, dirty: boolean, m: string) => {
    const parts: string[] = [];
    if (dirty) parts.push("Unsaved");
    if (m) parts.push(item.dir ? "Contains changes" : meaning[m as keyof typeof meaning] ?? m);
    return parts.length ? parts.join(", ") : undefined;
  };
  const choices = (path: string, x: number, y: number) => { menu = { path, x: Math.max(0, Math.min(x, innerWidth - 182)), y: Math.max(0, Math.min(y, innerHeight - 130)) }; };
  const what = $derived([
    ["New file", "", () => (making = rows.find((r) => r.path === menu!.path)?.item.dir ? `${menu!.path}/` : folder(menu!.path))],
    ...(menu?.path ? [
      ["Rename", "F2", () => rename(menu!.path)],
      ["Delete", "Del", () => ask(menu!.path)],
      ["Copy path", "", () => { const p = menu!.path; navigator.clipboard.writeText(p).then(() => onnote("The path is copied.", true), onerror); tick().then(() => { if (document.activeElement === document.body) focus(p); }); }],
    ] : []),
  ] as [string, string, () => unknown][]);
  function pick(fn: () => unknown) {
    fn();
    menu = null;
  }
  function menuKey(e: KeyboardEvent) {
    const all = [...(e.currentTarget as HTMLElement).querySelectorAll<HTMLElement>("button")];
    const at = all.indexOf(document.activeElement as HTMLElement);
    if (e.key === "Escape" || e.key === "Tab") { const p = menu!.path; menu = null; focus(p); }
    else if (e.key === "ArrowDown") all[(at + 1) % all.length].focus();
    else if (e.key === "ArrowUp") all[(at - 1 + all.length) % all.length].focus();
    else return;
    e.preventDefault();
    e.stopPropagation();
  }
  const firstOf = (node: HTMLElement) => node.querySelector<HTMLElement>("button")?.focus();
  function rename(path: string) {
    naming = path;
    name = base(path);
  }
  /** Chooses the name without its ending. */
  function chosen(node: HTMLInputElement) {
    node.focus();
    const dot = name.lastIndexOf(".");
    tick().then(() => node.setSelectionRange(0, dot > 0 ? dot : name.length)); // once the name is in it
  }
  /** A design that is on the canvas stays there under its other name. */
  const follow = (was: string, from: string, to: string) => { if (was === from || was.startsWith(`${from}/`)) onopen(to + was.slice(from.length)); };
  async function named() {
    const from = naming;
    const to = folder(from) + name.trim();
    naming = "";
    if (!from || !name.trim() || to === from) return;
    const was = drawn;
    try {
      const r = await code.move(from, to);
      follow(was, from, to);
      for (const [k, is] of [...open]) {
        if (k === from || k.startsWith(`${from}/`)) {
          open.delete(k);
          known.delete(k);
          if (is) open.set(to + k.slice(from.length), true);
        }
      }
      last = r.op ? { says: `${base(from)} is now ${name.trim()}.`, op: r.op, back: [to, from] } : null;
      onwrote();
      await Promise.all([again(), read(folder(to).slice(0, -1))]);
      await tick();
      await goOn(from, to);
    } catch (e) {
      onerror(e);
    }
  }
  let sure = $state<{ path: string; dir: boolean } | null>(null); // whether it should be deleted
  let asks = $state(true);
  function cancelSure() {
    const p = sure?.path ?? "";
    sure = null;
    if (p) tick().then(() => { if (document.activeElement === document.body) focus(p); });
  }
  function ask(path: string) {
    if (!settings.now["files.confirmDelete"]) return remove(path);
    asks = true;
    sure = { path, dir: !!rows.find((r) => r.path === path)?.item.dir };
  }
  async function yes() {
    const { path } = sure!;
    sure = null;
    if (!asks) settings.set("files.confirmDelete", false).catch(onerror);
    await tick();
    await remove(path);
  }
  async function remove(path: string) {
    const was = drawn === path || drawn.startsWith(`${path}/`) ? drawn : "";
    const at = rows.findIndex((r) => r.path === path);
    const next = rows.slice(at + 1).find((r) => !r.path.startsWith(`${path}/`)) ?? rows[at - 1];
    try {
      const r = await code.remove(path);
      for (const k of [...open.keys()]) {
        if (k === path || k.startsWith(`${path}/`)) { open.delete(k); known.delete(k); }
      }
      last = r.op ? { says: `${base(path)} is deleted${r.files > 1 ? `, with ${r.files} files` : ""}.`, op: r.op, drawn: was } : null;
      onwrote();
      const row = document.activeElement as HTMLElement | null; // it goes with the file
      const here = !row || row === document.body || row.dataset.file === path;
      await again();
      await tick();
      if (here && next) await goOn(path, next.path);
    } catch (e) {
      onerror(e);
    }
  }
  async function undo() {
    const l = last;
    if (!l || undoing) return;
    undoing = true;
    try {
      const { left } = await code.past<{ left: string[] }>("history/undo", { id: l.op });
      if (last === l) last = null;
      const was = drawn;
      if (l.back && !left.length) { await code.moved(...l.back); follow(was, ...l.back); }
      if (l.drawn && !left.length) onopen(l.drawn);
      if (left.length) onnote(`${left.join(", ")} changed since then, so weft left it alone.`);
      onwrote();
      again();
    } catch (e) {
      onerror(e);
    } finally {
      undoing = false;
    }
  }

  async function make() {
    const path = making?.trim().replace(/^\/+/, "");
    making = null;
    if (!path) return;
    try {
      await code.create(path);
      again();
    } catch (e) {
      onerror(e);
    }
  }
</script>

<svelte:window onfocus={() => { again(); }} />

<div class="top"><h2 title={project}>{project}</h2>
  <button class="icon" aria-label="Go to a file" title="Go to a file (Ctrl+P)" onclick={ongoto}><i aria-hidden="true" class="codicon codicon-go-to-file"></i></button>
  <button class="icon" aria-label="New file" title="New file" onclick={() => (making = code.path.includes("/") ? code.path.slice(0, code.path.lastIndexOf("/") + 1) : "")}><i aria-hidden="true" class="codicon codicon-new-file"></i></button>
  <button class="icon" aria-label="Read the folders again" title="Read the folders again" onclick={() => { again(); }}><i aria-hidden="true" class="codicon codicon-refresh"></i></button></div>
{#if making !== null}
  <input use:focused aria-label="Name of the new file, with its folder" placeholder="folder/name.txt" spellcheck="false" bind:value={making} onkeydown={(e) => { if (e.key === "Enter") make(); else if (e.key === "Escape") { e.stopPropagation(); making = null; } }} onblur={() => { if (!making?.trim()) making = null; }} />
{/if}
{#if last}<div class="note" role="status"><span>{last.says}</span><button disabled={undoing} onclick={undo}>Undo</button><button class="icon shut" aria-label="Dismiss" title="Dismiss" disabled={undoing} onclick={() => (last = null)}><i aria-hidden="true" class="codicon codicon-close"></i></button></div>{/if}
<!-- svelte-ignore a11y_interactive_supports_focus -->
<div role="tree" class="tree" aria-label="Files" use:sight.watch={rows.length} style:padding-bottom="{sight.below(rows.length, shown)}px" onfocusin={(e) => (held = (e.target as HTMLElement).dataset.file ?? held)} oncontextmenu={(e) => { e.preventDefault(); choices("", e.clientX, e.clientY); }}>
  {#each shown as { i, above } (rows[i].path)}{@const r = rows[i]}
    {#if naming === r.path}
      <input style:margin-top="{above}px" style:margin-left="{12 + indent(r.depth)}px" style:width="calc(100% - {24 + indent(r.depth)}px)" aria-label="New name of {r.item.name}" spellcheck="false" use:chosen bind:value={name} onkeydown={(e) => { if (e.key === "Enter") named(); else if (e.key === "Escape") { naming = ""; tick().then(() => focus(r.path)); } e.stopPropagation(); }} onblur={() => { if (!name.trim() || name.trim() === base(r.path)) naming = ""; }} />
    {:else}
    {@const m = mood(r.path, r.item)}
    {@const dirty = dirtyPaths.has(r.path)}
    {@const status = statusOf(r.item, dirty, m)}
    <div class="row knot" class:on={r.path === front} class:dim={r.item.ignored} role="treeitem" aria-label={r.item.name} aria-describedby={status ? `file-status-${i}` : undefined} aria-selected={r.path === front} aria-expanded={r.item.dir ? !!open.get(r.path) : undefined} aria-level={r.depth + 1} aria-posinset={r.at} aria-setsize={r.of} data-file={r.path} tabindex={r.path === front || (!i && !rows.some((x) => x.path === front)) ? 0 : -1}
      style:margin-top="{above}px" style:padding-left="{12 + indent(r.depth)}px" title={r.path} onpointerenter={r.item.dir ? undefined : warmMonaco} onclick={() => use(r.path, r.item)} onkeydown={(e) => key(e, i)} oncontextmenu={(e) => { e.preventDefault(); e.stopPropagation(); choices(r.path, e.clientX, e.clientY); }}>
      {#if r.item.dir}<i aria-hidden="true" class="codicon codicon-chevron-{open.get(r.path) ? 'down' : 'right'}"></i>{:else}<i aria-hidden="true" class="codicon codicon-{fileIcon(r.path)} leaf"></i>{/if}
      <span class={m}>{r.item.name}</span>{#if dirty}<i aria-hidden="true" class="codicon codicon-circle-filled dot" title="Not saved"></i>{/if}{#if m}<span class="letter" aria-hidden="true">{r.item.dir ? "•" : letter[m as keyof typeof letter]}</span>{/if}{#if status}<span id="file-status-{i}" class="sr">{status}</span>{/if}
    </div>
    {/if}
  {/each}
</div>
{#if known.get("")?.length === 0}<p>This folder is empty. Make a file with the button above, or ask your agent.</p>{/if}
{#if sure}<Sheet label="Delete {base(sure.path)}?" wide={380} onclose={cancelSure}>
  <p class="ask">{sure.dir ? "All that is in this folder is deleted, too. Files" : "It"} can be brought back in Files, under “Deleted in weft”.</p>
  <div class="ask"><label><input type="checkbox" checked={!asks} onchange={(e) => (asks = !e.currentTarget.checked)} />Don't ask again</label>
    <button class="second" onclick={cancelSure}>Cancel</button><button class="go" data-first onclick={yes}>Delete</button></div></Sheet>{/if}
{#if menu}
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
  <div class="behind" onclick={() => (menu = null)} oncontextmenu={(e) => { e.preventDefault(); menu = null; }}></div>
  <div class="menu" role="menu" tabindex="-1" aria-label={menu.path || project} style:left="{menu.x}px" style:top="{menu.y}px" use:firstOf onkeydown={menuKey}>
    {#each what as [label, keys, fn] (label)}<button role="menuitem" onclick={() => pick(fn)}><span>{label}</span><small>{keys}</small></button>{/each}
  </div>
{/if}
{#if gone.length}
  <h3>Deleted in weft</h3>
  {#each gone.slice(0, all ? 200 : 5) as f (f.path)}<div class="row was" title={f.path}><i aria-hidden="true" class="codicon codicon-trash leaf"></i><span>{f.path}</span><button onclick={() => bring(f)} aria-label="Bring {f.path} back">Bring back</button></div>{/each}
  {#if gone.length > 5 && !all}<button class="rest" onclick={() => (all = true)}>Show {Math.min(gone.length, 200) - 5} more{gone.length > 200 ? ` (first 200 of ${gone.length})` : ""}</button>{/if}
{/if}

<style>
  .tree { display: flow-root; }
  .top { display: flex; align-items: center; height: 40px; padding: 0 8px 0 12px; }
  .top .icon { color: var(--ink); }
  h2 { flex: 1; min-width: 0; margin: 0; overflow: hidden; text-overflow: ellipsis; font-size: 13px; font-weight: 600; white-space: nowrap; color: var(--ink-hi); }
  .icon { display: grid; place-items: center; width: 24px; height: 24px; flex: none; border-radius: 2px; }
  .icon:hover { background: var(--hover-2); }
  input { width: calc(100% - 24px); height: 28px; margin: 0 12px 6px; padding: 0 10px; border: 1px solid var(--ink-hi); border-radius: 2px; outline: 0; background: var(--field); color: var(--ink); font: 12px var(--mono); user-select: text; }
  .behind { position: fixed; inset: 0; z-index: 60; }
  .menu { position: fixed; z-index: 61; width: 182px; padding: 4px; background: var(--over); box-shadow: 0 0 0 3px var(--panel); }
  .menu button { display: flex; align-items: center; width: 100%; height: 26px; padding: 0 10px; text-align: left; }
  .menu button:is(:hover, :focus) { background: var(--hover-2); color: var(--ink-hi); outline: 0; }
  .menu:hover button:focus:not(:hover) { background: none; }
  .menu span { flex: 1; }
  .menu small { color: var(--ink-3); }
  .note { display: flex; align-items: center; gap: 8px; margin: 0 12px 6px; padding: 6px 6px 6px 10px; background: var(--over); color: var(--ink-hi); }
  .note span { flex: 1; min-width: 0; overflow-wrap: anywhere; }
  .note button:not(.icon) { flex: none; color: var(--ink-hi); text-decoration: underline var(--edge); text-underline-offset: 3px; }
  .note button:not(.icon):hover:enabled { text-decoration: underline; }
  .note button:disabled { opacity: 0.5; cursor: default; }
  .note .shut { width: 20px; height: 20px; }
  h3 { margin: 12px 0 0; padding: 0 12px; font-size: 13px; font-weight: 600; line-height: 34px; color: var(--ink-hi); }
  .row.was { height: 26px; padding-left: 12px; cursor: default; }
  .was span { flex: 1; color: var(--ink-3); text-decoration: line-through; }
  .was button, .rest { flex: none; height: 22px; padding: 0 8px; color: var(--ink-hi); text-decoration: underline var(--edge); text-underline-offset: 3px; }
  .was button:hover, .rest:hover { text-decoration: underline; }
  .rest { margin-left: 4px; }
  p.ask { margin: 0 0 16px; padding: 0; }
  div.ask { display: flex; align-items: center; gap: 8px; }
  .ask label { display: flex; flex: 1; align-items: center; gap: 6px; }
  .ask input { width: auto; height: auto; margin: 0; accent-color: var(--blue); }
  .ask button { min-height: 28px; padding: 0 13px; border: 1px solid var(--edge); border-radius: 2px; }
  .second:hover { background: var(--hover-2); border-color: var(--ink-hi); }
  .ask .go { border-color: var(--blue); background: var(--blue); color: var(--on); font-weight: 600; }
  p { margin: 0; padding: 2px 12px; color: var(--ink-3); }
  .row { display: flex; align-items: center; gap: 8px; height: 26px; padding-right: 12px; cursor: pointer; font: 12px/19px var(--mono); }
  .row.on span { font-weight: 700; }
  .row:hover { background: var(--hover); }
  .row.on { position: relative; margin-right: -13px; padding-right: 25px; background: var(--sel); color: var(--ink-hi); box-shadow: 0 -3px var(--panel), 0 3px var(--panel); }
  .row span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .letter { flex: none; margin-left: auto; color: var(--ink-3); }
  .new, .added { color: var(--lichen); }
  .conflict { color: var(--madder); }
  .row i { flex: none; font-size: 16px; color: var(--ink-3); }
  .row .leaf { color: var(--ink); }
  .row .dot { margin-left: auto; font-size: 8px; color: var(--ink); }
  .dim { opacity: 0.55; }
</style>
