<script lang="ts">
  // The tab with a page of the web that an agent opened. The shell lays the page itself over the free place in the middle.
  import type { WeftShell } from "./api.ts";
  import State from "./State.svelte";
  import type { WebTab, Webs } from "./webs.svelte.ts";

  // hidden: something of weft lies over the page. The page would cover it, so a picture of the page takes its place.
  let { webs, tab, shell, hidden, onnote, onerror }: { webs: Webs; tab: WebTab; shell: WeftShell; hidden: boolean; onnote: (text: string) => void; onerror: (e: unknown) => void } = $props();
  let place: HTMLElement;
  let picture = $state("");
  let writing = $state<string | null>(null);
  const at = $derived(URL.parse(tab.address));
  const rest = $derived(at ? tab.address.slice(tab.address.indexOf(at.host) + at.host.length).replace(/^\/$/, "") : "");

  $effect(() => {
    const id = tab.id;
    if (hidden) {
      let on = true;
      shell.web("picture", id).then(async (p) => {
        if (!on) return;
        if (typeof p === "string") { const i = new Image(); i.src = p; await i.decode().catch(() => {}); }
        if (!on) return;
        picture = typeof p === "string" ? p : "";
        requestAnimationFrame(() => { if (on) shell.web("show", id, null).catch(onerror); });
      }).catch(onerror);
      return () => { on = false; };
    }
    const lay = () => {
      const { x, y, width, height } = place.getBoundingClientRect();
      shell.web("show", id, { x, y, width, height }).then(() => (picture = ""), onerror);
    };
    const room = new ResizeObserver(lay);
    for (const e of [place, place.closest("main")!, document.body]) room.observe(e);
    return () => room.disconnect();
  });
  // It goes away only with the tab, not while a picture stands for it.
  $effect(() => { const id = tab.id; return () => { shell.web("show", id, null).catch(() => {}); }; });

  const use = (what: "back" | "forward" | "again" | "go", address = "") => {
    webs.take(tab.id); // now the person has it
    shell.web(what, tab.id, address).then((r) => { const no = (r as { no?: string } | null)?.no; if (no) onnote(no); else writing = null; }, onerror);
  };
  const all = (e: FocusEvent) => { writing = tab.address; const f = e.currentTarget as HTMLInputElement; requestAnimationFrame(() => f.select()); };
</script>

<section class="web" aria-label="Page of the web">
  <div class="bar">
    <button class="icon" aria-label="Back" title="Back" disabled={!tab.back} onclick={() => use("back")}><i aria-hidden="true" class="codicon codicon-arrow-left"></i></button>
    <button class="icon" aria-label="Forward" title="Forward" disabled={!tab.forward} onclick={() => use("forward")}><i aria-hidden="true" class="codicon codicon-arrow-right"></i></button>
    <button class="icon" aria-label="Load again" title="Load again" onclick={() => use("again")}><i aria-hidden="true" class="codicon codicon-refresh" class:turns={tab.loading}></i></button>
    <form onsubmit={(e) => { e.preventDefault(); use("go", writing ?? ""); }}>
      <input aria-label="Address on the web" spellcheck="false" autocomplete="off" value={writing ?? ""} oninput={(e) => (writing = e.currentTarget.value)} onfocus={all} onblur={() => (writing = null)} onkeydown={(e) => { if (e.key === "Escape") e.currentTarget.blur(); }} />
      {#if writing === null}<span class="where" aria-hidden="true" title={tab.address}>{#if at?.protocol === "http:"}<em>Not secure</em>{/if}<b>{at?.host ?? ""}</b>{rest}</span>{/if}
    </form>
    <button class="icon" aria-label="Open in your browser" title={at?.protocol === "https:" ? "Open in your browser" : "Only a page with https opens in your browser"} disabled={at?.protocol !== "https:"} onclick={() => shell.openWeb(tab.address).catch(onerror)}><i aria-hidden="true" class="codicon codicon-link-external"></i></button>
  </div>
  <div class="page" bind:this={place}>{#if picture}<img src={picture} alt="" />{/if}</div>
  <div class="who" role="status">
    {#if tab.check}<State is="asks" /><span>Only you can answer this.</span><small>weft never does it for you.</small>
    {:else if tab.taken}<State is="loose" /><span>You have this page.</span><small>{tab.by} waits.</small><button class="strong" onclick={() => webs.goOn(tab.id)}>Let {tab.by} go on</button>
    {:else if tab.busy}<State is="working" /><span>{tab.by} {tab.busy === "search" ? "searches here" : "reads this page"}.</span><button onclick={() => webs.take(tab.id)}>Take over</button>
    {:else}<State is="done" /><span>{tab.by} opened this page.</span>{/if}
  </div>
</section>

<style>
  .web { position: absolute; inset: 0; display: flex; flex-direction: column; background: var(--bg); }
  .bar { display: flex; align-items: center; gap: 4px; flex: none; height: 48px; padding: 0 16px 0 10px; }
  .icon { display: grid; place-items: center; flex: none; width: 28px; height: 28px; border-radius: 2px; }
  .icon:hover:enabled { background: var(--hover-2); }
  .icon:disabled { color: var(--off); cursor: default; }
  .icon i { font-size: 16px; }
  .turns { animation: turn 1s linear infinite; }
  @keyframes turn { to { transform: rotate(1turn); } }
  @media (prefers-reduced-motion: reduce) { .turns { animation: none; } }
  form { position: relative; flex: 1; min-width: 0; height: 28px; margin: 0 6px; }
  input, .where { position: absolute; inset: 0; padding: 0 10px; line-height: 26px; }
  input { width: 100%; border: 1px solid var(--edge); border-radius: 2px; background: var(--field); color: var(--ink-hi); font: inherit; user-select: text; }
  .where { border: 1px solid transparent; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ink-3); pointer-events: none; }
  .where b { font-weight: inherit; color: var(--ink-hi); }
  .where em { margin-right: 8px; font-style: normal; color: var(--weld); }
  .page { flex: 1; min-height: 0; overflow: hidden; background: #fff; }
  img { display: block; width: 100%; height: 100%; object-fit: fill; }
  .who { display: flex; align-items: center; gap: 10px; flex: none; height: 44px; padding: 0 16px; white-space: nowrap; overflow: hidden; }
  .who span { color: var(--ink-hi); }
  .who small { overflow: hidden; text-overflow: ellipsis; font-size: inherit; color: var(--ink-3); }
  .who button { flex: none; height: 28px; margin-left: auto; padding: 0 12px; border: 1px solid var(--edge); border-radius: 2px; color: var(--ink-hi); }
  .who button.strong { border-color: var(--ink-hi); }
  .who button:hover { background: var(--hover-2); }
</style>
