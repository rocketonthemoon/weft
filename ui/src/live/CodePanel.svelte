<script lang="ts">
  import { untrack } from "svelte";
  import type { Code } from "./code.svelte.ts";
  import type { Change, Git } from "./git.svelte.ts";
  import { fileIcon } from "./icons.ts";
  import History from "./History.svelte";
  import Film from "./Film.svelte";
  import DiffLines from "./DiffLines.svelte";
  import { conflicts, kept } from "./conflicts.ts";
  import type { Change as Compared } from "./history.ts";
  import type { Editor } from "./editor.ts";
  import { settings } from "./settings.svelte.ts";

  let { page, onpage, code, git, gone, note, onwrote, onerror, onnote }: {
    page: string; onpage: (path: string) => void; code: Code; git: Git; gone: boolean; note: { path: string; line: number; text: string } | null; onwrote: () => void; onerror: (e: unknown) => void; onnote: (s: string, brief?: boolean) => void } = $props();

  let box: HTMLElement;
  let editor = $state.raw<Editor | null>(null);
  let mod: typeof import("./editor.ts") | undefined;
  const t = $derived(code.tab);
  const short = (p: string) => p.slice(p.lastIndexOf("/") + 1);

  let cursor = $state({ line: 1, column: 1, selected: 0, selections: 1 });
  let indent = $state("Spaces: 4");
  let eol = $state<"LF" | "CRLF">("LF");
  let lang = $state("");
  let wrapped = $state(untrack(() => settings.now["editor.wordWrap"]));
  let lastSettingWrap = untrack(() => settings.now["editor.wordWrap"]);
  let lastSettingTab = untrack(() => settings.now["editor.tabSize"]);

  function syncCursor(e: Editor) {
    if (mod) cursor = mod.cursorInfo(e);
  }
  function syncMeta(e: Editor) {
    if (!mod) return;
    const m = e.getModel();
    if (!m) return;
    cursor = mod.cursorInfo(e);
    indent = mod.indentLabel(m);
    eol = mod.eolLabel(m);
    lang = mod.languageLabel(m);
  }

  $effect(() => {
    let disposed = false;
    let made: Editor | undefined;
    import("./editor.ts").then((m) => {
      if (disposed) return;
      mod = m;
      made = m.makeEditor(box, untrack(() => settings.now), {
        onWrapToggle: (next) => { wrapped = next; },
      });
      made.onDidBlurEditorWidget(() => { if (!disposed) code.left("file", shows); });
      made.onDidChangeCursorSelection(() => { if (!disposed && made) syncCursor(made); });
      made.onDidChangeModel(() => { if (!disposed && made) syncMeta(made); });
      made.onDidChangeModelOptions(() => { if (!disposed && made) syncMeta(made); });
      made.onDidChangeModelLanguage(() => { if (!disposed && made) syncMeta(made); });
      editor = made;
    }, onerror);
    return () => {
      disposed = true;
      keep(shows);
      code.left("file", shows);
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
      if (h?.model && mod && settings.now["editor.tabSize"] > 0) mod.applyTabSize(h.model, settings.now["editor.tabSize"]);
      if (h?.view) e.restoreViewState(h.view);
      shows = path;
      syncMeta(e);
    });
  });
  $effect(() => {
    editor?.updateOptions({ readOnly: !!t?.no });
  });
  $effect(() => {
    const now = settings.now;
    const e = editor;
    if (!mod || !e) return;
    if (now["editor.wordWrap"] !== lastSettingWrap) {
      lastSettingWrap = now["editor.wordWrap"];
      wrapped = now["editor.wordWrap"];
    }
    e.updateOptions({ ...mod.looks(now), wordWrap: wrapped ? "on" : "off" });
    if (now["editor.tabSize"] !== lastSettingTab) {
      lastSettingTab = now["editor.tabSize"];
      const m = e.getModel();
      if (m) mod.applyTabSize(m, now["editor.tabSize"]);
    }
  });
  $effect(() => {
    void t?.rev;
    if (editor && mod) {
      const m = editor.getModel();
      if (m) eol = mod.eolLabel(m);
    }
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
      let removed = 0;
      for (const l of h.lines) {
        if (l.op === "-") removed++;
        else {
          if (l.op === "+") out.push([at, removed-- > 0 ? "changed" : "added"]);
          else {
            if (removed > 0) out.push([at, "gone"]);
            removed = 0;
          }
          at++;
        }
      }
      if (removed > 0) out.push([at, "gone"]);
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
  let compareTurn = 0;
  const differs = $derived(t?.state === "changed" && compared?.path === t.path ? compared.is : null);
  $effect(() => {
    void code.path;
    if (t?.state !== "changed") { compareTurn++; compared = null; }
  });
  async function compare() {
    const n = ++compareTurn;
    if (differs) return void (compared = null);
    const path = code.path;
    const is = await code.compare(path);
    if (n === compareTurn && code.path === path && code.tab?.state === "changed") compared = { path, is };
  }

  const goOn = () => { if (t) t.asks = false; editor?.focus(); };
  const act = (what: Promise<unknown> | void) => { Promise.resolve(what).catch(onerror); };
  const flipEol = () => {
    const m = editor?.getModel();
    if (!m || !mod || !t || t.no) return;
    eol = mod.toggleEol(m);
    t.mixed = "";
    editor?.focus();
  };
  const openGotoLine = () => { if (editor && mod) mod.gotoLine(editor); };
  const flipWrap = () => { if (editor && mod) mod.toggleWordWrap(editor); };

</script>

<section aria-label="Code">
  {#if t}
    <div class="bar"><span class="path" title={t.path}>{#if t.path.includes("/")}<span class="d">{t.path.split("/").slice(0, -1).join(" / ") + " / "}</span>{/if}<b>{short(t.path)}</b></span><span class="says">{t.no ? "" : t.dirty ? "Not saved" : "Saved"}</span>{#if t.dirty}<button class="save" disabled={gone} title={gone ? "The folder of this project is gone. What you typed is kept." : "Save (Ctrl+S)"} onclick={() => act(code.save())}>Save</button>{/if}<span class="space"></span>{#if page}<span class="shown"><span class="on">Shown on</span><button class="chip" title="Look at it on the canvas" onclick={() => onpage(page)}><i aria-hidden="true" class="codicon codicon-browser"></i><span>{page}</span></button></span>{/if}<button class="past" aria-pressed={!!t.past} title="Earlier versions of this file" onclick={() => (t.past = !t.past)}><i aria-hidden="true" class="codicon codicon-history"></i>History</button></div>
    {#if t.asks}
      <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
      <div class="ask" role="alert" {@attach (n) => n.querySelector<HTMLElement>(".go")?.focus()} onkeydown={(e) => { if (e.key === "Escape") { e.stopPropagation(); goOn(); } }}><span>Save your changes to {short(t.path)}?</span>
        <div class="acts"><button class="go" disabled={gone} onclick={() => act(code.save(t.path).then((ok) => { if (ok) code.close(t.path); }))}>Save</button><button onclick={() => act(code.drop(t.path))}>Don't save</button><button onclick={goOn}>Cancel</button></div></div>
    {:else if t.state === "changed"}
      <div class="ask" role="alert"><span>This file changed outside of this tab, and you changed it here too.</span>
        <div class="acts"><button aria-pressed={!!differs} onclick={() => act(compare())}>{differs ? "Hide the difference" : "Compare"}</button><button disabled={gone} onclick={() => act(code.save(t.path, true))}>Keep mine</button><button title="What you typed goes into the history of this file" onclick={() => act(code.take(t.path).then(() => onnote("The other text is here. What you typed is in the history of this file.", true)))}>Take the other one</button></div></div>
      {#if differs}<div class="differs" role="region" aria-label="What is different"><p>Red is only in the file now, green is only in what you typed.</p>{#each differs.hunks as h, i (i)}<DiffLines hunk={h} numbers />{:else}<p>The text is the same.</p>{/each}</div>{/if}
    {:else if t.state === "gone"}
      <div class="ask" role="alert"><span>This file was deleted or moved. Its text is still here.</span>
        <div class="acts"><button disabled={gone} onclick={() => act(code.save(t.path, true))}>Save it again</button><button onclick={() => (t.dirty ? act(code.drop(t.path)) : code.close(t.path, true))}>Close</button></div></div>
    {:else if left > 0}
      <div class="ask" role="note"><span>{left === 1 ? "1 conflict" : `${left} conflicts`} left. Choose a side above each one, or write what is right.</span></div>
    {:else if left === 0}
      <div class="ask" role="note"><span>No conflict is left in this file.</span><button class="go" disabled={gone || !!git.doing} onclick={() => act(solved())}>{t.dirty ? "Save, it is solved" : "It is solved"}</button></div>
    {:else if t.mixed && t.dirty}
      <div class="ask" role="note"><span>This file has different kinds of line endings. Saving gives every line {t.mixed}, so git will show more lines as changed than you typed.</span></div>
    {/if}
    {#if t.past}{#key t.path}<History path={t.path} rev={t.rev} post={code.past} onchanged={onwrote} {onerror} {onnote} />{/key}
    {:else if t.no && t.rev && fileIcon(t.path) === "file-media"}<div class="picture"><img src={code.address(t.path, t.rev)} alt={short(t.path)} /></div>
    {:else if t.no && t.rev && fileIcon(t.path) === "play"}<div class="film">{#key t.rev}<Film src={code.address(t.path, t.rev)} name={short(t.path)} alone />{/key}</div>
    {:else if t.no}<p>{t.no}</p>{/if}
  {/if}
  <div class="editor" class:away={!!t?.no} class:out={!!t?.past || (!!t?.no && !!t.rev && /media|play/.test(fileIcon(t.path)))} bind:this={box}></div>
  {#if t && !t.no && !t.past}
    <div class="status" role="status" aria-label="Editor status">
      <div class="s-left">
        <button type="button" title="Go to line (Ctrl+G)" onclick={openGotoLine}>Ln {cursor.line}, Col {cursor.column}{#if cursor.selected > 0} ({cursor.selected} selected){/if}</button>
      </div>
      <div class="s-right">
        <span class="indent">{indent}</span>
        <button type="button" title="Change line endings" onclick={flipEol}>{eol}</button>
        <button type="button" aria-pressed={wrapped} title="Toggle word wrap (Alt+Z)" onclick={flipWrap}>Wrap: {wrapped ? "On" : "Off"}</button>
        {#if lang}<span class="lang">{lang}</span>{/if}
      </div>
    </div>
  {/if}
</section>

<style>
  section { position: absolute; inset: 0; display: flex; flex-direction: column; background: var(--bg); container-type: inline-size; }
  .bar { display: flex; align-items: center; gap: 14px; flex: none; height: 40px; padding: 0 18px 0 16px; color: var(--ink-3); }
  .d { color: var(--ink-3); }
  .bar b { font-weight: 400; color: var(--ink-hi); }
  .shown { display: flex; align-items: center; gap: 7px; flex: 0 1 auto; min-width: 0; white-space: nowrap; }
  @container (max-width: 460px) { .bar { gap: 10px; } .bar .on { display: none; } } /* the name of the file needs the room */
  .bar .chip { display: flex; align-items: center; gap: 6px; min-width: 0; max-width: 180px; height: 22px; padding: 0 8px; overflow: hidden; border-radius: 2px; background: var(--well); font: 12px/22px var(--mono); }
  .chip span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .chip i { flex: none; font-size: 14px; }
  .space { flex: 1; }
  .path { display: flex; min-width: 0; white-space: pre; font: 12px/19px var(--mono); }
  .path > * { overflow: hidden; text-overflow: ellipsis; }
  .path .d { flex: 0 1000 auto; } /* the name goes last */
  .says { flex: none; white-space: nowrap; }
  .bar button { height: 28px; border-radius: 2px; color: var(--ink); }
  .bar .save { flex: none; padding: 0 13px; border: 1px solid var(--edge); }
  .bar .save:hover:enabled { background: var(--hover-2); border-color: var(--ink-hi); }
  .bar button:disabled { opacity: 0.5; cursor: default; }
  .bar button:hover:enabled { color: var(--ink-hi); }
  .ask { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; flex: none; padding: 6px 18px 6px 16px; background: var(--over); color: var(--ink-hi); }
  .ask span { flex: 1; min-width: min(200px, 100%); overflow-wrap: anywhere; }
  .acts { display: flex; flex-wrap: wrap; gap: 6px; }
  .ask button { min-height: 28px; padding: 0 13px; border: 1px solid var(--edge); border-radius: 2px; }
  .ask button:hover:enabled { background: var(--hover-2); border-color: var(--ink-hi); }
  .ask button:disabled { opacity: 0.5; cursor: default; }
  .ask .go { background: var(--blue); border-color: var(--blue); color: var(--on); font-weight: 600; }
  .ask .go:hover:enabled { background: var(--blue-hover); }
  p { margin: 0; padding: 16px; color: var(--ink-3); }
  .film { display: flex; flex: 1; min-height: 0; }
  .picture { position: relative; flex: 1; min-height: 0; display: grid; place-items: center; padding: 16px; }
  .picture img { max-width: 100%; max-height: 100%; min-width: 0; min-height: 0; object-fit: contain; background: repeating-conic-gradient(var(--over) 0 25%, var(--well) 0 50%) 0 0 / 12px 12px; }
  .editor { flex: 1; min-height: 0; }
  .away { visibility: hidden; }
  .out { display: none; }
  .differs { max-height: 45%; flex: none; overflow: auto; border-bottom: 1px solid var(--line-2); }
  .differs p { padding: 6px 16px; }
  .editor :global(.weft-sides) { display: flex; gap: 2px; align-items: center; height: 24px; font: 12px var(--sans, inherit); white-space: nowrap; }
  .editor :global(.weft-sides button) { height: 20px; padding: 0 8px; border: 0; border-radius: 2px; background: none; color: var(--ink-hi); text-decoration: underline var(--edge); text-underline-offset: 3px; font: inherit; cursor: pointer; }
  .editor :global(.weft-sides button:hover) { background: var(--hover-2); color: var(--ink-hi); }
  .editor :global(.weft-sides button:focus-visible) { outline: 1px solid var(--focus); }
  .editor :global(.weft-mine) { background: color-mix(in srgb, var(--lichen) 16%, transparent); }
  .editor :global(.weft-theirs) { background: color-mix(in srgb, var(--type) 16%, transparent); }
  .past { display: flex; align-items: center; gap: 6px; flex: none; white-space: nowrap; }
  .past[aria-pressed="true"] { color: var(--ink-hi); font-weight: 600; }
  .editor :global(:is(.weft-added, .weft-changed)) { width: 2px !important; margin-left: 16px; background: var(--orchil); }
  .editor :global(.margin-view-overlays .line-numbers) { transform: translateX(4px); }
  .editor :global(.weft-gone) { width: 0 !important; height: 0 !important; margin: -4px 0 0 14px; border: 4px solid transparent; border-left-color: var(--madder); }
  .editor :global(.weft-note) { color: var(--off); font-style: italic; }
  .status { display: flex; align-items: center; justify-content: space-between; gap: 12px; flex: none; height: 24px; min-width: 0; padding: 0 12px 0 16px; overflow: hidden; border-top: 1px solid var(--line); background: var(--panel); color: var(--ink-3); font-size: 11.5px; font-variant-numeric: tabular-nums; }
  .s-left, .s-right { display: flex; align-items: center; gap: 6px; min-width: 0; overflow: hidden; white-space: nowrap; }
  .s-left { flex: none; }
  .s-right { flex: 0 1 auto; }
  .status button { flex: none; height: 20px; padding: 0 5px; border-radius: 2px; color: inherit; font: inherit; white-space: nowrap; }
  .status button:hover:enabled { background: var(--hover-2); color: var(--ink-hi); }
  .status button:focus-visible { outline: 2px solid var(--focus); outline-offset: -2px; }
  .status button[aria-pressed="true"] { color: var(--ink-2); }
  .indent { flex: none; padding: 0 4px; }
  .lang { min-width: 0; overflow: hidden; text-overflow: ellipsis; padding: 0 4px; }
  @container (max-width: 440px) { .indent { display: none; } }
  @container (max-width: 340px) { .lang { display: none; } }
</style>
