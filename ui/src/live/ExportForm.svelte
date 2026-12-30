<script lang="ts">
  // Export: what, as what, and how large. The shell makes the files.
  import { tick, untrack } from "svelte";
  import { shell, type ExportJob } from "./api.ts";
  import Sheet from "./Sheet.svelte";

  export interface What { pages: { address: string; path: string }[]; element?: { label: string; place: number[]; tag: string } }

  let { project, page, all, element, progress, width, height, picture, away, drawn, part = false, onclose }: {
    project: string; page: { address: string; path: string }; all: { address: string; path: string }[]; element?: { label: string; place: number[]; tag: string };
    progress: { done: number; total: number } | null; width: number; height: number; picture: (element: boolean) => Promise<string | null>; away: boolean; drawn?: () => Promise<{ path: string; html: string }[]>; part?: boolean; onclose: () => void;
  } = $props();

  let what = $state<"element" | "page" | "all">(untrack(() => (element ? "element" : "page")));
  let as = $state<"png" | "pdf" | "video">("png");
  let scale = $state(2);
  let whole = $state(true);
  let now = $state(false); // as it is on the canvas
  let seconds = $state(5);
  let fps = $state(30);
  let busy = $state(false);
  let form: HTMLFormElement;
  let problem = $state("");
  let saved = $state<{ name: string; count: number } | null>(null);

  const kinds = [["png", "Picture", "file-media"], ["pdf", "PDF", "file-pdf"], ["video", "Film", "device-camera-video"]] as const;
  const many = $derived(what === "all" && all.length > 1);
  const canNow = $derived(!drawn && as === "png" && what !== "all");
  const file = $derived(what === "element" ? element!.label.toLowerCase() : what === "all" ? project : page.path.replace(/[[\]]/g, "").split("/").filter(Boolean).join("-") || "home");
  $effect(() => {
    if (what === "all" && as === "video") what = "page";
  });

  $effect(() => { void [what, as, scale, whole, seconds, fps]; saved = null; }); // it was about something else

  async function send(e: SubmitEvent) {
    e.preventDefault();
    if (busy) return;
    busy = true;
    problem = "";
    saved = null;
    try {
      const job: ExportJob = {
        kind: as, name: file, pages: what === "all" ? all : [page], element: what === "element" ? { place: [...element!.place], tag: element!.tag } : undefined,
        width, height, scale, whole, seconds, fps,
      };
      if (drawn) {
        // The artboards of a design are named by their number.
        const list = await drawn();
        job.pages = what === "all" ? list : [list[Number(page.address)]];
        if (!job.pages[0]) throw new Error("This artboard is not in the design any more.");
      }
      if (canNow && now) {
        const data = await picture(what === "element");
        if (!data) throw new Error("The canvas gave no picture. Show the page on the canvas and try again.");
        Object.assign(job, { kind: "canvas", data });
      }
      const r = await shell!.export($state.snapshot(job) as ExportJob);
      if (r.problem) problem = r.problem;
      else if (r.saved) saved = { name: r.saved.split(/[\\/]/).at(-1)!, count: r.count ?? 1 };
    } catch (err) {
      problem = err instanceof Error ? err.message : String(err);
    } finally {
      busy = false;
      await tick();
      if (!document.activeElement?.closest("dialog")) form.querySelector<HTMLElement>(".end .go")?.focus(); // the button was off meanwhile, and lost the keys
    }
  }
  function close() {
    if (busy) shell!.stopExport();
    onclose();
  }
  const share = $derived(progress && progress.total ? progress.done / progress.total : 0);
</script>

<Sheet label="Export" wide={480} {away} onclose={close}>
  <form bind:this={form} onsubmit={send}>
    <fieldset disabled={busy}>
      <legend>What</legend>
      <div class="pick">
        {#if element}<label><input type="radio" bind:group={what} value="element" /><span>{element.label}, the chosen element</span></label>{/if}
        <label><input type="radio" bind:group={what} value="page" /><span title={page.path}>{drawn ? page.path : `This page, ${page.path}`}{part ? ", the artboard of what you chose" : ""}</span></label>
        {#if all.length > 1}<label class:off={as === "video"}><input type="radio" bind:group={what} value="all" disabled={as === "video"} /><span>All {all.length} {drawn ? "artboards" : "pages on the canvas"}</span></label>{/if}
      </div>
    </fieldset>
    <fieldset disabled={busy}>
      <legend>As</legend>
      <div class="kinds">
        {#each kinds.filter(([id]) => !drawn || id !== "video") as [id, name, icon] (id)}<label><input class="sr" type="radio" bind:group={as} value={id} /><i aria-hidden="true" class="codicon codicon-{icon}"></i>{name}</label>{/each}
      </div>
    </fieldset>
    <fieldset disabled={busy} class="options">
      <legend class="sr">Options</legend>
      {#if as === "png"}
        <div class="line"><span id="x-size">Size</span><div class="parts" role="radiogroup" aria-labelledby="x-size">{#each [1, 2, 3] as n (n)}<label class:off={canNow && now}><input class="sr" type="radio" bind:group={scale} value={n} disabled={canNow && now} />{n}x</label>{/each}</div></div>
        {#if what !== "element" && !drawn}<label class="check"><input type="checkbox" bind:checked={whole} disabled={canNow && now} />The whole page, also what is further down</label>{/if}
        {#if canNow}<label class="check"><input type="checkbox" bind:checked={now} />As it is on the canvas now, with open menus and typed text</label>{/if}
        {#if many}<p>One picture for each {drawn ? "artboard" : "page"}, in a folder that you choose.</p>{/if}
      {:else if as === "pdf"}<p>{many ? `One sheet for each ${drawn ? "artboard" : "page"}` : "One sheet"}, as large as {what === "element" ? "the element" : drawn ? "the artboard" : "the page"}. The text can be selected.</p>
      {:else}
        <div class="line"><span id="x-long">Length</span><div class="parts" role="radiogroup" aria-labelledby="x-long">{#each [3, 5, 10, 20] as n (n)}<label><input class="sr" type="radio" bind:group={seconds} value={n} />{n} s</label>{/each}</div></div>
        <div class="line"><span id="x-size">Size</span><div class="parts" role="radiogroup" aria-labelledby="x-size">{#each [1, 2] as n (n)}<label><input class="sr" type="radio" bind:group={scale} value={n} />{n}x</label>{/each}</div></div>
        <div class="line"><span id="x-fps">Pictures a second</span><div class="parts" role="radiogroup" aria-labelledby="x-fps">{#each [30, 60] as n (n)}<label><input class="sr" type="radio" bind:group={fps} value={n} />{n}</label>{/each}</div></div>
        <p>From the moment the page appears, with its animations (WebM).</p>
      {/if}
      {#if !drawn && !(canNow && now)}<p>The page opens again in the background, signed in as you are.</p>{/if}
    </fieldset>
    {#if problem}<p class="bad" role="alert">{problem}</p>{/if}
    {#if saved}<p class="good" role="status"><i aria-hidden="true" class="codicon codicon-check"></i><span>{saved.count > 1 ? `${saved.count} pictures are saved` : `${saved.name} is saved`}</span><button type="button" onclick={() => shell!.showExport()}>Show {saved.count > 1 ? "them" : "it"}</button></p>{/if}
    <div class="end">
      {#if busy}
        <div class="bar" role="progressbar" aria-label="Export" aria-valuemin="0" aria-valuemax="100" aria-valuenow={Math.round(share * 100)}><i style:width="{share * 100}%"></i></div>
        <button type="button" onclick={() => shell!.stopExport()}>Cancel</button>
      {:else}<button class="go">Export</button>{/if}
    </div>
  </form>
</Sheet>

<style>
  fieldset { min-width: 0; margin: 0 0 16px; padding: 0; border: 0; }
  legend { padding: 0; margin-bottom: 6px; color: var(--ink-3); }
  p { margin: 0; color: var(--ink-3); }
  .pick { display: flex; flex-direction: column; }
  .pick label, .check { display: flex; align-items: center; gap: 8px; min-height: 26px; }
  .pick span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  input { flex: none; margin: 0; accent-color: var(--blue); }
  .kinds { display: grid; grid-auto-flow: column; grid-auto-columns: 1fr; gap: 6px; }
  .kinds label { display: flex; flex-direction: column; align-items: center; gap: 6px; padding: 10px 4px 8px; border: 1px solid var(--edge); border-radius: 2px; }
  .kinds i { font-size: 20px; }
  .kinds label:has(:checked), .parts label:has(:checked) { border-color: var(--blue); background: var(--sel); color: var(--ink-hi); }
  label:has(.sr:focus-visible) { outline: 1px solid var(--ink-hi); outline-offset: 1px; }
  .options { display: flex; flex-direction: column; gap: 8px; }
  .line { display: flex; align-items: center; justify-content: space-between; }
  .parts { display: flex; }
  .parts label { min-width: 48px; padding: 4px 10px; margin-left: -1px; border: 1px solid var(--edge); text-align: center; }
  .parts label:first-child { border-radius: 2px 0 0 2px; }
  .parts label:last-child { border-radius: 0 2px 2px 0; }
  .parts label:has(:checked) { position: relative; }
  .off, fieldset:disabled { opacity: 0.5; }
  .bad { margin-bottom: 12px; padding: 8px 12px; background: var(--bad); color: var(--ink-hi); user-select: text; overflow-wrap: anywhere; }
  .good { display: flex; align-items: center; gap: 8px; margin-bottom: 12px; padding: 8px 12px; background: var(--over); color: var(--ink-hi); }
  .good i { flex: none; }
  .good span { flex: 1; min-width: 0; overflow-wrap: anywhere; }
  .good button { flex: none; margin-left: auto; color: var(--ink-hi); text-decoration: underline var(--edge); text-underline-offset: 3px; }
  .good button:hover { text-decoration: underline; }
  .end { display: flex; align-items: center; justify-content: flex-end; gap: 12px; min-height: 28px; }
  .end button { min-height: 28px; padding: 0 13px; border: 1px solid var(--edge); border-radius: 2px; }
  .end button:hover { background: var(--hover-2); border-color: var(--ink-hi); }
  .end .go { background: var(--blue); border-color: var(--blue); color: var(--on); font-weight: 600; }
  .end .go:hover { background: var(--blue-hover); }
  .bar { flex: 1; height: 3px; overflow: hidden; border-radius: 2px; background: var(--over); }
  .bar i { display: block; height: 100%; min-width: 4%; background: var(--blue); transition: width 0.15s; }
  .icon { display: grid; place-items: center; width: 24px; height: 24px; border-radius: 2px; }
  .icon:hover { background: var(--hover-2); }
  @media (prefers-reduced-motion: reduce) { .bar i { transition: none; } }
</style>
