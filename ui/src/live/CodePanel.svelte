<script lang="ts">
  import type { Snippet } from "svelte";
  import { untrack } from "svelte";
  import type { Code } from "./code.svelte.ts";
  import type { Change, Git } from "./git.svelte.ts";
  import { fileIcon } from "./icons.ts";
  import { tabRow } from "./tabs.ts";
  import History from "./History.svelte";
  import DiffLines from "./DiffLines.svelte";
  import { conflicts, kept } from "./conflicts.ts";
  import type { Change as Compared } from "./history.ts";
  import type { Editor } from "./editor.ts";
  import { settings } from "./settings.svelte.ts";

  let { height, edge, code, git, gone, note, onwrote, onerror, onnote }: {
    height: number; edge: Snippet; code: Code; git: Git; gone: boolean; note: { path: string; line: number; text: string } | null; onwrote: () => void; onerror: (e: unknown) => void; onnote: (s: string, brief?: boolean) => void } = $props();

  let box: HTMLElement;
  let editor = $state.raw<Editor | null>(null);
  let looks: typeof import("./editor.ts").looks | undefined;
  const t = $derived(code.tab);
  const short = (p: string) => p.slice(p.lastIndexOf("/") + 1);
  // Two files of the same name are told apart by their folder.
  const where = (p: string) => (code.tabs.filter((x) => short(x.path) === short(p)).length > 1 ? p.split("/").at(-2) ?? "" : "");

  $effect(() => {
    let gone = false;
    let made: Editor | undefined;
    import("./editor.ts").then((m) => {
      if (gone) return;
      made = m.makeEditor(box, untrack(() => settings.now));
      looks = m.looks;
      made.onDidBlurEditorWidget(() => { if (!gone) code.left("file", shows); });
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
      if (shows) { keep(shows); code.left("file", shows); }
      const h = code.held(path);
      e.setModel(h?.model ?? null);
      if (h?.view) e.restoreViewState(h.view);
      shows = path;
    });
  });
  $effect(() => {
    editor?.updateOptions({ readOnly: !!t?.no });
  });
  $effect(() => { const now = settings.now; if (looks) editor?.updateOptions(looks(now)); });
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

  // Where git could not merge, the person chooses a side right there.
  let left = $state(-1); // conflicts in the open file; -1 if it is none of those files
  let stood = ""; // the file that was brought to its first conflict
  $effect(() => {
    void code.typed;
    const e = editor;
    const path = code.path;
    const m = e?.getModel();
    if (!e || !m || !t || t.no || kind !== "conflict") { left = -1; stood = ""; return; }
    const doing = git.now?.doing;
    const list = conflicts(m.getValue(), doing);
    left = list.length;
    let undo: (() => void)[] = [];
    let over = false;
    import("./editor.ts").then(({ above, replaceLines }) => {
      if (over || e.getModel() !== m) return;
      undo = list.map((c, i) => {
        const row = document.createElement("div");
        row.className = "weft-sides";
        for (const [what, name] of [["mine", "Keep mine"], ["theirs", "Keep theirs"], ["both", "Keep both"]] as const) {
          const b = document.createElement("button");
          b.textContent = name;
          b.setAttribute("aria-label", `${name}, line ${c.from}`);
          b.onmousedown = (x) => x.stopPropagation(); // not a click into the text
          b.onclick = () => { replaceLines(m, c.from, c.to, kept(c, what)); e.focus(); };
          row.append(b);
        }
        return above(e, c.from, row, `weft-sides-${i}`);
      });
      const whole = (from: number, to: number, className: string) => ({ range: { startLineNumber: from, startColumn: 1, endLineNumber: to, endColumn: 1 }, options: { isWholeLine: true, className } });
      const colours = e.createDecorationsCollection(list.flatMap((c) => (["first", "second"] as const).filter((s) => c.parts[s][1] >= c.parts[s][0]).map((s) => whole(...c.parts[s], s === c.mine ? "weft-mine" : "weft-theirs"))));
      undo.push(() => colours.clear());
      if (list.length && stood !== path && !untrack(() => code.line)) e.revealLineInCenter(list[0].from);
      stood = path;
    }, onerror);
    return () => { over = true; undo.forEach((f) => f()); };
  });
  async function solved() {
    const f = git.now?.conflicts.find((c) => git.inside(c.path) === code.path);
    if (f && (await code.save())) await git.stage([f]);
  }

  // The other text, before the person decides between the two.
  let compared = $state.raw<{ path: string; is: Compared } | null>(null);
  const differs = $derived(t?.state === "changed" && compared?.path === t.path ? compared.is : null);
  async function compare() {
    if (differs) return void (compared = null);
    const path = code.path;
    compared = { path, is: await code.compare(path) };
  }

  const act = (what: Promise<unknown> | void) => { Promise.resolve(what).catch(onerror); };

</script>

<section aria-label="Code" style:height="{height}px">
  {@render edge()}
  <div class="tabs">
    <div class="files" use:tabRow={code.path}>
      {#each code.tabs as f (f.path)}
        <!-- svelte-ignore a11y_no_static_element_interactions -->
        <div class="tab" class:on={f.path === code.path} title={f.path} onauxclick={(e) => e.button === 1 && code.close(f.path)}>
          <button class="name" aria-current={f.path === code.path} class:gone={f.state === "gone"} onclick={() => (code.path = f.path)}><i aria-hidden="true" class="codicon codicon-{fileIcon(f.path)}"></i>{short(f.path)}{#if where(f.path)}<small>{where(f.path)}</small>{/if}</button>
          <button class="icon" class:dirty={f.dirty} aria-label="Close {short(f.path)}{f.dirty ? ', not saved' : ''}" title={f.dirty ? "Not saved" : "Close"} onclick={() => code.close(f.path)}><i aria-hidden="true" class="codicon codicon-close"></i></button>
        </div>
      {/each}
    </div>
    <button class="icon" aria-label="Hide the code" title="Hide. Files stay open." onclick={() => (code.shown = false)}><i aria-hidden="true" class="codicon codicon-chevron-down"></i></button>
  </div>
  {#if t}
    <div class="bar"><span class="path">{t.path.split("/").join(" › ")}</span><span class="says">{t.no ? "" : t.dirty ? "Not saved" : "Saved"}</span>{#if t.dirty}<button disabled={gone} title={gone ? "The folder of this project is gone. What you typed is kept." : "Save (Ctrl+S)"} onclick={() => act(code.save())}>Save</button>{/if}<button class="past" aria-pressed={!!t.past} title="Earlier versions of this file" onclick={() => (t.past = !t.past)}><i aria-hidden="true" class="codicon codicon-history"></i>History</button></div>
    {#if t.asks}
      <div class="ask" role="alert"><span>Save your changes to {short(t.path)}?</span>
        <div class="acts"><button class="go" disabled={gone} onclick={() => act(code.save(t.path).then((ok) => { if (ok) code.close(t.path); }))}>Save</button><button onclick={() => act(code.drop(t.path))}>Don't save</button><button onclick={() => (t.asks = false)}>Cancel</button></div></div>
    {:else if t.state === "changed"}
      <div class="ask" role="alert"><span>This file changed outside of this tab, and you changed it here too.</span>
        <div class="acts"><button aria-pressed={!!differs} onclick={() => act(compare())}>{differs ? "Hide the difference" : "Compare"}</button><button onclick={() => act(code.save(t.path, true))}>Keep mine</button><button title="What you typed goes into the history of this file" onclick={() => act(code.take(t.path).then(() => onnote("The other text is here. What you typed is in the history of this file.", true)))}>Take the other one</button></div></div>
      {#if differs}<div class="differs" role="region" aria-label="What is different"><p>Red is only in the file now, green is only in what you typed.</p>{#each differs.hunks as h, i (i)}<DiffLines hunk={h} numbers />{:else}<p>The text is the same.</p>{/each}</div>{/if}
    {:else if t.state === "gone"}
      <div class="ask" role="alert"><span>This file was deleted or moved. Its text is still here.</span>
        <div class="acts"><button onclick={() => act(code.save(t.path, true))}>Save it again</button><button onclick={() => (t.dirty ? act(code.drop(t.path)) : code.close(t.path, true))}>Close</button></div></div>
    {:else if left > 0}
      <div class="ask" role="note"><span>{left === 1 ? "1 conflict" : `${left} conflicts`} left. Choose a side above each one, or write what is right.</span></div>
    {:else if left === 0}
      <div class="ask" role="note"><span>No conflict is left in this file.</span><button class="go" disabled={gone || !!git.doing} onclick={() => act(solved())}>{t.dirty ? "Save, it is solved" : "It is solved"}</button></div>
    {:else if t.mixed && t.dirty}
      <div class="ask" role="note"><span>This file has different kinds of line endings. Saving gives every line {t.mixed}, so git will show more lines as changed than you typed.</span></div>
    {/if}
    {#if t.past}{#key t.path}<History path={t.path} rev={t.rev} post={code.past} onchanged={onwrote} {onerror} {onnote} />{/key}
    {:else if t.no && t.rev && fileIcon(t.path) === "file-media"}<div class="picture"><img src={code.address(t.path, t.rev)} alt={short(t.path)} /></div>
    {:else if t.no}<p>{t.no}</p>{/if}
  {/if}
  <div class="editor" class:away={!!t?.no} class:out={!!t?.past} bind:this={box}></div>
</section>

<style>
  section { position: relative; display: flex; flex-direction: column; flex: 0 1 auto; min-height: 90px; background: var(--bg); border-top: 1px solid var(--line); }
  .tabs { display: flex; align-items: center; height: 35px; flex: none; background: var(--panel); border-bottom: 1px solid var(--line); padding-right: 8px; }
  .files { display: flex; flex: 1; min-width: 0; height: 100%; overflow-x: auto; scrollbar-width: none; }
  .tab { display: flex; align-items: center; flex: none; padding: 0 6px 0 0; border-right: 1px solid var(--line); color: var(--ink-3); }
  .tab.on { background: var(--bg); color: var(--ink-hi); box-shadow: inset 0 1px var(--blue); }
  .name { display: flex; align-items: center; gap: 6px; height: 100%; padding: 0 4px 0 12px; }
  .name i { font-size: 14px; color: #519aba; }
  .name.gone { text-decoration: line-through; }
  small { font-size: 12px; color: var(--ink-3); }
  .icon { display: grid; place-items: center; width: 24px; height: 24px; flex: none; border-radius: 5px; }
  .icon:hover { background: rgb(90 93 94 / 31%); }
  .tab .icon { opacity: 0; }
  .tab.on .icon, .tab:hover .icon, .tab .icon:focus-visible, .icon.dirty { opacity: 1; }
  .icon.dirty:not(:hover) i::before { content: "\ea71"; }
  .bar { display: flex; align-items: center; gap: 8px; flex: none; height: 28px; padding: 0 12px 0 16px; color: var(--ink-3); }
  .path { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .bar button { height: 24px; padding: 0 8px; border-radius: 2px; color: var(--ink); }
  .bar button:disabled { opacity: 0.5; cursor: default; }
  .bar button:hover:enabled { background: rgb(90 93 94 / 31%); }
  .ask { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; flex: none; padding: 5px 12px 5px 16px; background: #1d2b3a; color: var(--ink-hi); }
  .ask span { flex: 1; min-width: 200px; }
  .acts { display: flex; flex-wrap: wrap; gap: 6px; }
  .ask button { min-height: 24px; padding: 0 10px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--field); }
  .ask button:hover { background: var(--line-2); }
  .ask .go { background: var(--blue); border-color: var(--blue); color: #fff; }
  .ask .go:hover { background: var(--blue-hover); }
  p { margin: 0; padding: 16px; color: var(--ink-3); }
  .picture { position: absolute; inset: 64px 0 0; display: grid; place-items: center; padding: 16px; }
  .picture img { max-width: 100%; max-height: 100%; min-width: 0; min-height: 0; object-fit: contain; background: repeating-conic-gradient(#3a3a3a 0 25%, #2c2c2c 0 50%) 0 0 / 12px 12px; }
  .editor { flex: 1; min-height: 0; }
  .away { visibility: hidden; }
  .out { display: none; }
  .differs { max-height: 45%; flex: none; overflow: auto; border-bottom: 1px solid var(--line-2); }
  .differs p { padding: 6px 16px; }
  .editor :global(.weft-sides) { display: flex; gap: 2px; align-items: center; height: 24px; font: 12px var(--sans, inherit); white-space: nowrap; }
  .editor :global(.weft-sides button) { height: 20px; padding: 0 8px; border: 0; border-radius: 2px; background: none; color: #4daafc; font: inherit; cursor: pointer; }
  .editor :global(.weft-sides button:hover) { background: rgb(90 93 94 / 45%); color: var(--ink-hi); }
  .editor :global(.weft-sides button:focus-visible) { outline: 1px solid var(--focus); }
  .editor :global(.weft-mine) { background: rgb(64 200 174 / 18%); }
  .editor :global(.weft-theirs) { background: rgb(64 166 255 / 18%); }
  .past { display: flex; align-items: center; gap: 4px; }
  .past i { font-size: 14px; }
  .past[aria-pressed="true"] { background: rgb(90 93 94 / 45%); color: var(--ink-hi); }
  .editor :global(:is(.weft-added, .weft-changed)) { width: 3px !important; margin-left: 3px; background: #2ea043; }
  .editor :global(.weft-changed) { background: #0078d4; }
  .editor :global(.weft-gone) { width: 0 !important; height: 0 !important; margin: -4px 0 0 3px; border: 4px solid transparent; border-left-color: #f85149; }
  .editor :global(.weft-note) { color: #6e7681; font-style: italic; }
</style>
