<script lang="ts">
  // Export: what, as what, and how large. The shell makes the files.
  import { untrack } from "svelte";
  import { shell, type Code, type ExportJob } from "./api.ts";

  export interface What { pages: { address: string; path: string }[]; element?: { label: string; place: number[]; tag: string } }

  let { project, page, all, element, progress, width, height, picture, onclose, onerror }: {
    project: string; page: { address: string; path: string }; all: { address: string; path: string }[]; element?: { label: string; place: number[]; tag: string };
    progress: { done: number; total: number } | null; width: number; height: number; picture: (element: boolean) => Promise<string | null>; onclose: () => void; onerror: (e: unknown) => void;
  } = $props();

  let what = $state<"element" | "page" | "all">(untrack(() => (element ? "element" : "page")));
  let as = $state<"png" | "pdf" | "video" | "code">("png");
  let scale = $state(2);
  let whole = $state(true);
  let now = $state(false); // as it is on the canvas
  let seconds = $state(5);
  let fps = $state(30);
  let busy = $state(false);
  let problem = $state("");
  let saved = $state<{ name: string; count: number } | null>(null);
  let code = $state.raw<Code | null>(null);
  let part = $state<"html" | "jsx" | "css">("html");
  let copied = $state(false);

  const kinds = [["png", "Picture", "file-media"], ["pdf", "PDF", "file-pdf"], ["video", "Film", "device-camera-video"], ["code", "Code", "code"]] as const;
  const many = $derived(what === "all" && all.length > 1);
  const canNow = $derived(as === "png" && what !== "all");
  const file = $derived(what === "element" ? element!.label.toLowerCase() : what === "all" ? project : page.path.replace(/[[\]]/g, "").split("/").filter(Boolean).join("-") || "home");
  $effect(() => {
    if (what === "all" && as === "video") what = "page";
  });

  async function send(e: SubmitEvent) {
    e.preventDefault();
    busy = true;
    problem = "";
    saved = null;
    code = null;
    try {
      const job: ExportJob = {
        kind: as === "code" ? (what === "element" ? "code" : "zip") : as, name: file, pages: what === "all" ? all : [page], element: what === "element" ? { place: [...element!.place], tag: element!.tag } : undefined,
        width, height, scale, whole, seconds, fps,
      };
      if (canNow && now) {
        const data = await picture(what === "element");
        if (!data) throw new Error("The canvas gave no picture. Show the page on the canvas and try again.");
        Object.assign(job, { kind: "canvas", data });
      }
      const r = await shell!.export($state.snapshot(job) as ExportJob);
      if (r.problem) problem = r.problem;
      else if (r.code) code = r.code;
      else if (r.saved) saved = { name: r.saved.split(/[\\/]/).at(-1)!, count: r.count ?? 1 };
    } catch (err) {
      onerror(err);
    } finally {
      busy = false;
    }
  }
  function close() {
    if (busy) shell!.stopExport();
    onclose();
  }
  async function copy() {
    try {
      await navigator.clipboard.writeText(code![part]);
      copied = true;
      setTimeout(() => (copied = false), 1500);
    } catch (e) {
      onerror(e);
    }
  }
  const share = $derived(progress && progress.total ? progress.done / progress.total : 0);
</script>

<div class="card" class:wide={!!code} role="dialog" aria-label="Export" tabindex="-1" onkeydown={(e) => { if (e.key === "Escape") { e.stopPropagation(); close(); } }}>
  <div class="top"><h2>Export</h2><button class="icon" aria-label="Close" onclick={close}><i aria-hidden="true" class="codicon codicon-close"></i></button></div>
  <form onsubmit={send}>
    <fieldset disabled={busy}>
      <legend>What</legend>
      <div class="pick">
        {#if element}<label><input type="radio" bind:group={what} value="element" /><span>{element.label}, the chosen element</span></label>{/if}
        <label><input type="radio" bind:group={what} value="page" /><span>{page.path}</span></label>
        {#if all.length > 1}<label class:off={as === "video"}><input type="radio" bind:group={what} value="all" disabled={as === "video"} /><span>All {all.length} pages</span></label>{/if}
      </div>
    </fieldset>
    <fieldset disabled={busy}>
      <legend>As</legend>
      <div class="kinds">
        {#each kinds as [id, name, icon] (id)}<label><input class="sr" type="radio" bind:group={as} value={id} /><i aria-hidden="true" class="codicon codicon-{icon}"></i>{name}</label>{/each}
      </div>
    </fieldset>
    <fieldset disabled={busy} class="options">
      <legend class="sr">Options</legend>
      {#if as === "png"}
        <div class="line"><span id="x-size">Size</span><div class="parts" role="radiogroup" aria-labelledby="x-size">{#each [1, 2, 3] as n (n)}<label class:off={canNow && now}><input class="sr" type="radio" bind:group={scale} value={n} disabled={canNow && now} />{n}x</label>{/each}</div></div>
        {#if what !== "element"}<label class="check"><input type="checkbox" bind:checked={whole} disabled={canNow && now} />The whole page, also what is further down</label>{/if}
        {#if canNow}<label class="check"><input type="checkbox" bind:checked={now} />As it is on the canvas now, with open menus and typed text</label>{/if}
        {#if many}<p>One picture for each page, in a folder that you choose.</p>{/if}
      {:else if as === "pdf"}<p>{many ? "One sheet for each page" : "One sheet"}, as large as {what === "element" ? "the element" : "the page"}. The text can be selected.</p>
      {:else if as === "video"}
        <div class="line"><span id="x-long">Length</span><div class="parts" role="radiogroup" aria-labelledby="x-long">{#each [3, 5, 10, 20] as n (n)}<label><input class="sr" type="radio" bind:group={seconds} value={n} />{n} s</label>{/each}</div></div>
        <div class="line"><span id="x-size">Size</span><div class="parts" role="radiogroup" aria-labelledby="x-size">{#each [1, 2] as n (n)}<label><input class="sr" type="radio" bind:group={scale} value={n} />{n}x</label>{/each}</div></div>
        <div class="line"><span id="x-fps">Pictures a second</span><div class="parts" role="radiogroup" aria-labelledby="x-fps">{#each [30, 60] as n (n)}<label><input class="sr" type="radio" bind:group={fps} value={n} />{n}</label>{/each}</div></div>
        <p>From the moment the page appears, with its animations (WebM).</p>
      {:else if what === "element"}<p>HTML or JSX with only the styles that it uses.</p>
      {:else}<p>A ZIP of plain HTML with its styles, pictures and fonts, without scripts.</p>{/if}
      {#if !(canNow && now)}<p>The page opens again in the background, signed in as you are.</p>{/if}
    </fieldset>
    {#if problem}<p class="bad" role="alert">{problem}</p>{/if}
    {#if saved}<p class="good" role="status"><i aria-hidden="true" class="codicon codicon-check"></i>{saved.count > 1 ? `${saved.count} pictures are saved` : `${saved.name} is saved`}<button type="button" onclick={() => shell!.showExport()}>Show {saved.count > 1 ? "them" : "it"}</button></p>{/if}
    <div class="end">
      {#if busy}
        <div class="bar" role="progressbar" aria-label="Export" aria-valuemin="0" aria-valuemax="100" aria-valuenow={Math.round(share * 100)}><i style:width="{share * 100}%"></i></div>
        <button type="button" onclick={() => shell!.stopExport()}>Cancel</button>
      {:else}<button class="go">{as === "code" && what === "element" ? "Get the code" : "Export"}</button>{/if}
    </div>
  </form>
  {#if code}
    <div class="code">
      <div class="tabs">{#each [["html", "HTML"], ["jsx", "JSX"], ["css", "CSS"]] as const as [id, name] (id)}<button aria-pressed={part === id} onclick={() => (part = id)}>{name}</button>{/each}<button class="copy" onclick={copy}><i aria-hidden="true" class="codicon codicon-{copied ? 'check' : 'copy'}"></i>{copied ? "Copied" : "Copy"}</button></div>
      <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
      <pre tabindex="0" aria-label="The code">{code[part]}</pre>
      <p>{part === "css" ? "Only what this element uses." : `It was in a space ${code.width} pixels wide.`} Pictures keep the address that they have in the app.</p>
    </div>
  {/if}
</div>

<style>
  .card { width: min(480px, 100%); margin: 0 auto; padding: 16px 20px 20px; background: var(--panel); border: 1px solid var(--line-2); border-radius: 6px; }
  .card.wide { width: min(760px, 100%); }
  .top { display: flex; align-items: center; margin-bottom: 8px; }
  h2 { flex: 1; margin: 0; font-size: 16px; font-weight: 600; color: var(--ink-hi); }
  fieldset { min-width: 0; margin: 0 0 16px; padding: 0; border: 0; }
  legend { padding: 0; margin-bottom: 6px; color: var(--ink-3); }
  p { margin: 0; color: var(--ink-3); }
  .pick { display: flex; flex-direction: column; }
  .pick label, .check { display: flex; align-items: center; gap: 8px; min-height: 26px; }
  .pick span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  input { margin: 0; accent-color: var(--blue); }
  .kinds { display: grid; grid-template-columns: repeat(4, 1fr); gap: 6px; }
  .kinds label { display: flex; flex-direction: column; align-items: center; gap: 6px; padding: 10px 4px 8px; border: 1px solid var(--line-2); border-radius: 3px; background: var(--field); }
  .kinds i { font-size: 20px; }
  .kinds label:has(:checked), .parts label:has(:checked) { border-color: var(--blue); background: var(--sel); color: var(--ink-hi); }
  label:has(.sr:focus-visible) { outline: 1px solid var(--ink-hi); outline-offset: 1px; }
  .options { display: flex; flex-direction: column; gap: 8px; }
  .line { display: flex; align-items: center; justify-content: space-between; }
  .parts { display: flex; }
  .parts label { min-width: 48px; padding: 4px 10px; margin-left: -1px; border: 1px solid var(--line-2); background: var(--field); text-align: center; }
  .parts label:first-child { border-radius: 3px 0 0 3px; }
  .parts label:last-child { border-radius: 0 3px 3px 0; }
  .parts label:has(:checked) { position: relative; }
  .off, fieldset:disabled { opacity: 0.5; }
  .bad { margin-bottom: 12px; padding: 8px 12px; background: #3a1d1d; color: var(--ink-hi); user-select: text; }
  .good { display: flex; align-items: center; gap: 8px; margin-bottom: 12px; padding: 8px 12px; background: #1d2b3a; color: var(--ink-hi); }
  .good button { margin-left: auto; color: #4daafc; }
  .good button:hover { text-decoration: underline; }
  .end { display: flex; align-items: center; justify-content: flex-end; gap: 12px; min-height: 28px; }
  .end button { min-height: 28px; padding: 0 14px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--field); }
  .end button:hover { background: var(--line-2); }
  .end .go { background: var(--blue); border-color: var(--blue); color: #fff; }
  .end .go:hover { background: var(--blue-hover); }
  .bar { flex: 1; height: 3px; overflow: hidden; border-radius: 2px; background: var(--field); }
  .bar i { display: block; height: 100%; min-width: 4%; background: var(--blue); transition: width 0.15s; }
  .code { margin-top: 16px; border-top: 1px solid var(--line); }
  .tabs { display: flex; height: 35px; }
  .tabs button { padding: 0 12px; color: var(--ink-3); }
  .tabs button[aria-pressed="true"] { color: var(--ink-hi); box-shadow: inset 0 -1px var(--blue); }
  .copy { display: flex; align-items: center; gap: 6px; margin-left: auto; }
  .copy:hover { color: var(--ink-hi); }
  pre { max-height: 42vh; margin: 0 0 8px; padding: 10px 12px; overflow: auto; background: var(--bg); border: 1px solid var(--line); font: 12px/18px var(--mono); user-select: text; }
  .icon { display: grid; place-items: center; width: 22px; height: 22px; border-radius: 5px; }
  .icon:hover { background: rgb(90 93 94 / 31%); }
  @media (prefers-reduced-motion: reduce) { .bar i { transition: none; } }
</style>
