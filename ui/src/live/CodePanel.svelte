<script lang="ts">
  import type { Snippet } from "svelte";
  import { untrack } from "svelte";
  import type { Code } from "./code.svelte.ts";
  import type { Change, Git } from "./git.svelte.ts";
  import History from "./History.svelte";
  import type { Editor } from "./editor.ts";

  let { height, edge, code, git, note, onwrote, onerror, onnote }: {
    height: number; edge: Snippet; code: Code; git: Git; note: { path: string; line: number; text: string } | null; onwrote: () => void; onerror: (e: unknown) => void; onnote: (s: string) => void } = $props();
  let past = $state(false); // the versions of the file, instead of its text

  let box: HTMLElement;
  let editor = $state.raw<Editor | null>(null);
  const t = $derived(code.tab);
  const short = (p: string) => p.slice(p.lastIndexOf("/") + 1);
  // Two files of the same name are told apart by their folder.
  const where = (p: string) => (code.tabs.filter((x) => short(x.path) === short(p)).length > 1 ? p.split("/").at(-2) ?? "" : "");

  $effect(() => {
    let gone = false;
    let made: Editor | undefined;
    import("./editor.ts").then((m) => {
      if (gone) return;
      made = m.makeEditor(box);
      editor = made;
    }, onerror);
    return () => {
      gone = true;
      keep(shows);
      made?.dispose();
    };
  });

  let shows = "";
  function keep(path: string) {
    const h = code.held(path);
    if (h && editor) h.view = editor.saveViewState();
  }
  $effect(() => {
    const path = code.path;
    const e = editor;
    if (!e) return;
    untrack(() => {
      if (path === shows && e.getModel()) return;
      if (shows) keep(shows);
      const h = code.held(path);
      e.setModel(h?.model ?? null);
      if (h?.view) e.restoreViewState(h.view);
      shows = path;
    });
  });
  $effect(() => {
    editor?.updateOptions({ readOnly: !!t?.no });
  });
  $effect(() => {
    const to = code.line;
    if (!editor || !to || to.path !== code.path) return;
    untrack(() => {
      const line = Math.min(to.line, editor!.getModel()?.getLineCount() ?? 1);
      editor!.setPosition({ lineNumber: line, column: editor!.getModel()?.getLineFirstNonWhitespaceColumn(line) || 1 });
      editor!.revealLineInCenter(line);
      code.line = null;
    });
  });
  // What the element on the canvas has to do with this line.
  $effect(() => {
    if (!editor || !note || note.path !== code.path || !t) return;
    const m = editor.getModel();
    if (!m || note.line > m.getLineCount()) return;
    const marks = editor.createDecorationsCollection([{ range: { startLineNumber: note.line, startColumn: 1, endLineNumber: note.line, endColumn: m.getLineMaxColumn(note.line) }, options: { after: { content: `    ${note.text}`, inlineClassName: "weft-note" }, showIfCollapsed: true } }]);
    return () => marks.clear();
  });

  // Lines that differ from the last commit have a mark beside them. While something is typed, the marks move along.
  const kind = $derived(git.kinds.get(code.path));
  $effect(() => {
    void git.tick;
    const e = editor;
    const path = code.path;
    const clean = !!t && !t.dirty && !t.no;
    const of = kind;
    if (!e) return;
    untrack(() => {
      if (!of || of === "conflict") return void marks?.clear();
      if (!clean) return;
      const m = e.getModel();
      const version = m?.getVersionId();
      git.ask<Change>("/diff", { path: (git.now?.prefix ?? "") + path, kind: of, head: true }).then((d) => {
        if (e.getModel() !== m || !m || m.getVersionId() !== version) return;
        const list = lineMarks(d, m.getLineCount()).map(([line, what]) => ({ range: { startLineNumber: line, startColumn: 1, endLineNumber: line, endColumn: 1 }, options: { linesDecorationsClassName: `weft-${what}` } }));
        marks ??= e.createDecorationsCollection();
        marks.set(list);
      }, () => {});
    });
  });
  let marks: ReturnType<Editor["createDecorationsCollection"]> | undefined;
  function lineMarks(d: Change, most: number) {
    const out: [number, string][] = [];
    for (const h of d.hunks) {
      let at = h.newLine;
      let gone = 0;
      for (const l of h.lines) {
        if (l.op === "-") gone++;
        else {
          if (l.op === "+") out.push([at, gone-- > 0 ? "changed" : "added"]);
          else {
            if (gone > 0) out.push([at, "gone"]);
            gone = 0;
          }
          at++;
        }
      }
      if (gone > 0) out.push([at, "gone"]);
    }
    return out.map(([n, w]): [number, string] => [Math.max(1, Math.min(n, most)), w]);
  }

  const act = (what: Promise<unknown> | void) => { Promise.resolve(what).catch(onerror); };

  function key(e: KeyboardEvent) {
    if (!(e.ctrlKey || e.metaKey) || e.altKey || e.shiftKey) return;
    if (e.key.toLowerCase() === "s") act(code.save());
    else if (e.key.toLowerCase() === "w") code.close(code.path);
    else return;
    e.preventDefault();
    e.stopPropagation();
  }
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<section aria-label="Code" style:height="{height}px" onkeydowncapture={key}>
  {@render edge()}
  <div class="tabs">
    <div class="files">
      {#each code.tabs as f (f.path)}
        <!-- svelte-ignore a11y_no_static_element_interactions -->
        <div class="tab" class:on={f.path === code.path} title={f.path} onauxclick={(e) => e.button === 1 && code.close(f.path)}>
          <button class="name" aria-current={f.path === code.path} class:gone={f.state === "gone"} onclick={() => (code.path = f.path)}><i aria-hidden="true" class="codicon codicon-file-code"></i>{short(f.path)}{#if where(f.path)}<small>{where(f.path)}</small>{/if}</button>
          <button class="icon" class:dirty={f.dirty} aria-label="Close {short(f.path)}{f.dirty ? ', not saved' : ''}" title={f.dirty ? "Not saved" : "Close"} onclick={() => code.close(f.path)}><i aria-hidden="true" class="codicon codicon-close"></i></button>
        </div>
      {/each}
    </div>
    <button class="icon" aria-label="Hide the code" title="Hide. Files stay open." onclick={() => (code.shown = false)}><i aria-hidden="true" class="codicon codicon-chevron-down"></i></button>
  </div>
  {#if t}
    <div class="bar"><span class="path">{t.path.split("/").join(" › ")}</span><span class="says">{t.no ? "" : t.dirty ? "Not saved" : "Saved"}</span>{#if t.dirty}<button onclick={() => act(code.save())}>Save</button>{/if}<button class="past" aria-pressed={past} title="Earlier versions of this file" onclick={() => (past = !past)}><i aria-hidden="true" class="codicon codicon-history"></i>History</button></div>
    {#if t.asks}
      <div class="ask" role="alert"><span>Save your changes to {short(t.path)}?</span>
        <button class="go" onclick={() => act(code.save(t.path).then((ok) => { if (ok) code.close(t.path); }))}>Save</button><button onclick={() => act(code.drop(t.path))}>Don't save</button><button onclick={() => (t.asks = false)}>Cancel</button></div>
    {:else if t.state === "changed"}
      <div class="ask" role="alert"><span>This file changed outside of this tab, and you changed it here too.</span>
        <button onclick={() => act(code.save(t.path, true))}>Keep mine</button><button onclick={() => act(code.load(t.path))}>Take the other one</button></div>
    {:else if t.state === "gone"}
      <div class="ask" role="alert"><span>This file was deleted or moved. Its text is still here.</span>
        <button onclick={() => act(code.save(t.path, true))}>Save it again</button><button onclick={() => (t.dirty ? act(code.drop(t.path)) : code.close(t.path, true))}>Close</button></div>
    {:else if t.mixed && t.dirty}
      <div class="ask" role="note"><span>This file has different kinds of line endings. Saving gives every line {t.mixed}, so git will show more lines as changed than you typed.</span></div>
    {/if}
    {#if past}{#key t.path}<History path={t.path} rev={t.rev} post={code.past} onchanged={onwrote} {onerror} {onnote} />{/key}
    {:else if t.no}<p>{t.no}</p>{/if}
  {/if}
  <div class="editor" class:away={!!t?.no} class:out={past && !!t} bind:this={box}></div>
</section>

<style>
  section { position: relative; display: flex; flex-direction: column; flex: 0 1 auto; min-height: 90px; background: var(--bg); border-top: 1px solid var(--line); }
  .tabs { display: flex; align-items: center; height: 35px; flex: none; background: var(--panel); border-bottom: 1px solid var(--line); padding-right: 8px; }
  .files { display: flex; flex: 1; min-width: 0; height: 100%; overflow-x: auto; }
  .tab { display: flex; align-items: center; flex: none; padding: 0 6px 0 0; border-right: 1px solid var(--line); color: var(--ink-3); }
  .tab.on { background: var(--bg); color: var(--ink-hi); box-shadow: inset 0 1px var(--blue); }
  .name { display: flex; align-items: center; gap: 6px; height: 100%; padding: 0 4px 0 12px; }
  .name i { font-size: 14px; color: #519aba; }
  .name.gone { text-decoration: line-through; }
  small { font-size: 12px; color: var(--ink-3); }
  .icon { display: grid; place-items: center; width: 22px; height: 22px; flex: none; border-radius: 5px; }
  .icon:hover { background: rgb(90 93 94 / 31%); }
  .tab .icon { opacity: 0; }
  .tab.on .icon, .tab:hover .icon, .tab .icon:focus-visible, .icon.dirty { opacity: 1; }
  .icon.dirty:not(:hover) i::before { content: "\ea71"; }
  .bar { display: flex; align-items: center; gap: 8px; flex: none; height: 24px; padding: 0 12px 0 16px; color: var(--ink-3); }
  .path { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .bar button { height: 20px; padding: 0 8px; border-radius: 2px; color: var(--ink); }
  .bar button:hover { background: rgb(90 93 94 / 31%); }
  .ask { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; flex: none; padding: 5px 12px 5px 16px; background: #1d2b3a; color: var(--ink-hi); }
  .ask span { flex: 1; min-width: 200px; }
  .ask button { min-height: 24px; padding: 0 10px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--field); }
  .ask button:hover { background: var(--line-2); }
  .ask .go { background: var(--blue); border-color: var(--blue); color: #fff; }
  .ask .go:hover { background: var(--blue-hover); }
  p { margin: 0; padding: 16px; color: var(--ink-3); }
  .editor { flex: 1; min-height: 0; }
  .away { visibility: hidden; }
  .out { display: none; }
  .past { display: flex; align-items: center; gap: 4px; }
  .past i { font-size: 14px; }
  .past[aria-pressed="true"] { background: rgb(90 93 94 / 45%); color: var(--ink-hi); }
  .editor :global(:is(.weft-added, .weft-changed)) { width: 3px !important; margin-left: 3px; background: #2ea043; }
  .editor :global(.weft-changed) { background: #0078d4; }
  .editor :global(.weft-gone) { width: 0 !important; height: 0 !important; margin: -4px 0 0 3px; border: 4px solid transparent; border-left-color: #f85149; }
  .editor :global(.weft-note) { color: #6e7681; font-style: italic; }
</style>
