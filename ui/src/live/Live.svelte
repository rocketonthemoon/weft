<script lang="ts">
  import { onMount, tick } from "svelte";
  import * as core from "./api.ts";
  import * as model from "./canvas.ts";
  import RunCard from "./RunCard.svelte";
  import TerminalPanel from "./TerminalPanel.svelte";
  import { Terminals } from "./terminals.ts";

  let canvas = $state(model.emptyCanvas());
  let cam = $state<model.Camera>({ x: 48, y: 48, z: 0.5 });
  let projects = $state<core.Project[]>([]);
  let project = $state.raw<core.Project | null>(null);
  let plan = $state.raw<core.Process[]>([]);
  let approved = $state(false);
  let processes = $state.raw<core.Running[]>([]);
  let chosen = $state("");
  let panel = $state(true);
  let busy = $state(false);
  let rev = 0;
  let byHand = false; // the person moved the canvas: new pages must not move it again
  let active = $state(0);
  let address = $state("");
  let problem = $state("");
  let gliding = $state(false);
  let panning = $state(false);
  let spaceHeld = $state(false);
  let view: HTMLElement;

  const app = $derived(canvas.origin.replace(/^https?:\/\//, ""));
  const recent = $derived(projects.filter((p) => p.id !== project?.id).slice(0, 8));

  let link: ReturnType<typeof core.listen> | undefined;
  const terminals = new Terminals((id, text) => link?.input(id, text), (id, cols, rows) => link?.size(id, cols, rows));

  onMount(() => {
    core.shell?.onPage(fromPage);
    link = core.listen({ state: take, clear: (id) => terminals.clear(id), output: (id, data) => terminals.write(id, data) });
    core.getState().then(take, fail);
  });

  function fail(e: unknown) {
    problem = e instanceof Error ? e.message : String(e);
  }

  /** Shows what the core says. */
  function take(s: core.State) {
    if (s.rev < rev) return;
    rev = s.rev;
    const wasUp = processes.some((p) => p.address === canvas.origin);
    if (s.projects) projects = s.projects;
    if (s.project?.id !== project?.id) chosen = "";
    project = s.project;
    plan = s.plan;
    approved = s.approved;
    processes = s.processes;
    if (s.app === canvas.origin) {
      // The app started again at the same address: its pages are of before.
      if (s.app && !wasUp && processes.some((p) => p.address === s.app)) for (const a of [...canvas.artboards]) model.reload(canvas, a);
      return;
    }
    canvas = model.emptyCanvas(s.app, s.routes);
    active = 0;
    byHand = false;
    if (s.app && s.project) {
      model.addRoutes(canvas);
      overview();
    }
  }

  async function overview() {
    await tick();
    if (!byHand) look(canvas.artboards);
  }

  /** Does something in the core, and shows the result or what went wrong. */
  async function act(what: Promise<core.State>) {
    problem = "";
    busy = true;
    try {
      take(await what);
    } catch (e) {
      fail(e);
    } finally {
      busy = false;
    }
  }

  async function chooseFolder() {
    const folder = await core.shell?.chooseFolder();
    if (folder) await act(core.openProject(folder));
  }

  async function openAddress(e: SubmitEvent) {
    e.preventDefault();
    problem = "";
    try {
      const s = await core.openApp(address);
      const origin = s.app;
      let path = "/";
      try {
        const u = new URL(address.includes("://") ? address : `http://${address}`);
        path = u.pathname + u.search;
      } catch {
        // the core understood it; start at the first page
      }
      if (origin !== canvas.origin) canvas = model.emptyCanvas(origin, s.routes);
      byHand = true;
      show(model.addPage(canvas, origin + path));
      address = "";
    } catch (e) {
      fail(e);
    }
  }

  function fromPage(m: core.PageMessage) {
    const frame = canvas.frames.find((f) => f.name === m.name);
    if (!frame) return;
    if (m.kind === "moved") {
      const to = model.moved(canvas, m.name, m.address, m.title, m.used);
      if (to) {
        byHand = true;
        show(to);
      }
    } else if (m.kind === "file") {
      model.forget(canvas, m.name);
    } else if (m.kind === "links") {
      if (model.addLinks(canvas, m.links)) overview();
    } else if (m.kind === "press") active = frame.artboard;
    else if (m.kind === "wheel") {
      const a = canvas.artboards.find((x) => x.id === frame.artboard)!;
      gliding = false;
      byHand = true;
      if (m.zoom) cam = model.zoomAt(cam, Math.exp(-m.dy * 0.01), cam.x + (a.x + m.x) * cam.z, cam.y + (a.y + m.y) * cam.z);
      else cam = { ...cam, x: cam.x - m.dx, y: cam.y - m.dy };
    }
  }

  // The camera glides to a place that was chosen, and follows the hand at once.
  let glideTimer = 0;
  function glide() {
    gliding = true;
    clearTimeout(glideTimer);
    glideTimer = window.setTimeout(() => (gliding = false), 260);
  }

  function look(list: model.Artboard[]) {
    glide();
    cam = model.fit(list, view.clientWidth, view.clientHeight);
  }

  async function show(a: model.Artboard) {
    active = a.id;
    await tick();
    // Keep the zoom if the page fits at that size, so that following a link does not jump back and forth.
    const w = model.WIDTH * cam.z;
    const h = model.HEIGHT * cam.z;
    if (canvas.artboards.length < 2 || w > view.clientWidth || h > view.clientHeight || cam.z < 0.25) return look([a]);
    glide();
    cam = { z: cam.z, x: (view.clientWidth - w) / 2 - a.x * cam.z, y: (view.clientHeight - h) / 2 - a.y * cam.z };
  }

  function wheel(e: WheelEvent) {
    if ((e.target as HTMLElement).closest("form")) return;
    e.preventDefault();
    gliding = false;
    byHand = true;
    const r = view.getBoundingClientRect();
    const unit = e.deltaMode === 1 ? 16 : 1;
    if (e.ctrlKey || e.metaKey) cam = model.zoomAt(cam, Math.exp(-e.deltaY * unit * 0.01), e.clientX - r.left, e.clientY - r.top);
    else cam = { ...cam, x: cam.x - e.deltaX * unit, y: cam.y - e.deltaY * unit };
  }

  function pan(e: PointerEvent) {
    if (e.button !== 0 && e.button !== 1) return;
    if ((e.target as HTMLElement).closest("button, form")) return;
    view.setPointerCapture(e.pointerId);
    gliding = false;
    panning = true;
    byHand = true;
    const from = { px: e.clientX, py: e.clientY, x: cam.x, y: cam.y };
    const move = (m: PointerEvent) => (cam = { ...cam, x: from.x + m.clientX - from.px, y: from.y + m.clientY - from.py });
    const stop = () => {
      panning = false;
      view.removeEventListener("pointermove", move);
    };
    view.addEventListener("pointermove", move);
    view.addEventListener("lostpointercapture", stop, { once: true });
  }

  function key(e: KeyboardEvent) {
    if ((e.target as HTMLElement).closest("input, .term")) return;
    if (e.code === "Space" && !(e.target as HTMLElement).closest("button")) {
      spaceHeld = true;
      e.preventDefault();
    } else if (e.shiftKey && e.code === "Digit1") look(canvas.artboards);
    else if (e.shiftKey && e.code === "Digit2") look(canvas.artboards.filter((a) => a.id === active));
  }

  function zoomBy(f: number) {
    byHand = true;
    glide();
    cam = model.zoomAt(cam, f, view.clientWidth / 2, view.clientHeight / 2);
  }

  const elsewhere = (a: model.Artboard) => {
    const f = canvas.frames.find((x) => x.artboard === a.id);
    return f && f.path !== a.path ? f.path : "";
  };
</script>

<svelte:window onkeydown={key} onkeyup={(e) => e.code === "Space" && (spaceHeld = false)} onblur={() => (spaceHeld = false)} />

<div class="weft">
  <header><h1>{project?.name ?? "weft"}</h1></header>

  <aside aria-label="Pages">
    <h2>Pages</h2>
    {#each canvas.artboards as a (a.id)}
      <button class="row" class:on={a.id === active} title={a.title || a.path} onclick={() => show(a)}>
        <i class="codicon codicon-{a.path === '/' ? 'home' : 'browser'}"></i><span>{a.path}</span>
      </button>
    {:else}
      <p>The pages of your app appear here.</p>
    {/each}
    {#each canvas.more as p (p.path)}
      <button class="row more" title="Put {p.path} on the canvas" onclick={() => { byHand = true; show(model.addPage(canvas, p.address)); }}><i class="codicon codicon-add"></i><span>{p.path}</span></button>
    {/each}
    <h2 class="next">Projects</h2>
    {#if project}<div class="row on" title={project.folder}><i class="codicon codicon-folder-opened"></i><span>{project.name}</span></div>{/if}
    {#each recent as p (p.id)}
      <button class="row" title={p.folder} disabled={busy} onclick={() => act(core.openProject(p.folder))}><i class="codicon codicon-folder"></i><span>{p.name}</span></button>
    {/each}
    <button class="row" disabled={busy} onclick={chooseFolder}><i class="codicon codicon-add"></i><span>Open a folder</span></button>
  </aside>

  <main>
    <div class="bar">
      <form onsubmit={openAddress}>
        <label class="sr" for="address">Address of your running app</label>
        <input id="address" bind:value={address} placeholder={app || "localhost:3000"} spellcheck="false" autocomplete="off" />
        <button class="go" disabled={!address.trim()}>{canvas.artboards.length ? "Add page" : "Open"}</button>
      </form>
      <span class="space"></span>
      <button class="icon" aria-label="Zoom out" title="Zoom out" onclick={() => zoomBy(1 / 1.25)}><i class="codicon codicon-zoom-out"></i></button>
      <output>{Math.round(cam.z * 100)}%</output>
      <button class="icon" aria-label="Zoom in" title="Zoom in" onclick={() => zoomBy(1.25)}><i class="codicon codicon-zoom-in"></i></button>
      <button class="icon" aria-label="Show all pages" title="Show all pages (Shift+1)" onclick={() => look(canvas.artboards)}><i class="codicon codicon-screen-full"></i></button>
    </div>
    {#if problem}
      <p class="problem" role="alert"><i class="codicon codicon-error"></i>{problem}<button class="icon" aria-label="Dismiss" onclick={() => (problem = "")}><i class="codicon codicon-close"></i></button></p>
    {/if}

    <!-- svelte-ignore a11y_no_static_element_interactions -->
    <div class="view" class:grab={spaceHeld} class:panning bind:this={view} onwheel={wheel} onpointerdown={pan}>
      {#if project && !approved}
        <div class="empty">{#key project.id + JSON.stringify(plan)}<RunCard name={project.name} {plan} {busy} onrun={(list) => { panel = true; act(core.run(project!.id, list)); }} />{/key}</div>
      {:else if !canvas.artboards.length && project}
        <div class="empty">
          {#if processes.some((p) => p.status === "ended" && (p.code > 0 || p.problem))}
            <h2>{project.name} did not start</h2>
            <p>The terminal below says why. Fix it there or in your editor, then start again.</p>
            <button class="go" disabled={busy} onclick={() => act(core.restart())}>Start again</button>
            <button class="plain" onclick={() => (approved = false)}>Change the commands</button>
          {:else if processes.every((p) => p.status === "ended")}
            <h2>{project.name} is stopped</h2>
            <p>Its pages come back when it runs.</p>
            <button class="go" disabled={busy} onclick={() => act(core.restart())}>Start</button>
          {:else}
            <h2>{processes.some((p) => p.status === "setup") ? `Installing what ${project.name} needs` : `Starting ${project.name}`}</h2>
            <p>Its pages appear as soon as it gives an address. If it never says one, type it above.</p>
          {/if}
        </div>
      {:else if !canvas.artboards.length}
        <div class="empty">
          <h2>Open a project</h2>
          <p>weft reads how it starts and asks you before it runs anything. Then its real pages are here, and you can use them.</p>
          <button class="go" disabled={busy} onclick={chooseFolder}>Open a folder</button>
          <p>Or start your app yourself and type its address above.</p>
        </div>
      {/if}
      <div class="world" class:gliding style:transform="translate({cam.x}px, {cam.y}px) scale({cam.z})" style:--u={1 / cam.z}>
        {#each canvas.artboards as a (a.id)}
          <div class="tab" class:on={a.id === active} style:left="{a.x}px" style:top="{a.y}px" style:max-width="{model.WIDTH * cam.z}px">
            <button class="name" title={a.title || a.path} onclick={() => show(a)}><i class="codicon codicon-browser"></i><span>{a.path}</span>{#if elsewhere(a)}{" "}<em>shows {elsewhere(a)}</em>{/if}</button>
            <button class="icon" aria-label="Load {a.path} again" title="Load again" onclick={() => model.reload(canvas, a)}><i class="codicon codicon-refresh"></i></button>
            <button class="icon" aria-label="Take {a.path} off the canvas" title="Take off the canvas" onclick={() => model.removeArtboard(canvas, a.id)}><i class="codicon codicon-close"></i></button>
          </div>
        {/each}
        {#each canvas.frames as f (f.name)}
          {@const a = canvas.artboards.find((x) => x.id === f.artboard)}
          {#if a}
            <iframe name={f.name} src={f.src} title={a.title || a.path} class:on={a.id === active} style:left="{a.x}px" style:top="{a.y}px" width={model.WIDTH} height={model.HEIGHT} allow="fullscreen; clipboard-read; clipboard-write; camera; microphone; geolocation"></iframe>
          {/if}
        {/each}
      </div>
    </div>
    {#if processes.length && panel}
      <TerminalPanel {processes} {terminals} bind:chosen onrestart={(id) => act(core.restart(id))} onstop={(id) => act(core.stop(id))} onclose={() => (panel = false)} />
    {/if}
  </main>

  <footer>
    <span>{#if app}<i class="codicon codicon-globe"></i>{app}{:else}No app on the canvas{/if}</span>
    {#if processes.length}<button class="toggle" aria-pressed={panel} onclick={() => (panel = !panel)}><i class="codicon codicon-terminal"></i>Terminal</button>{/if}
  </footer>
</div>

<style>
  .weft { display: grid; height: 100%; grid: 35px minmax(0, 1fr) 22px / 216px minmax(0, 1fr); }
  header { grid-column: 1 / -1; display: flex; align-items: center; justify-content: center; background: var(--panel); border-bottom: 1px solid var(--line); }
  h1 { margin: 0; font-size: 12px; font-weight: 400; }
  aside { background: var(--panel); border-right: 1px solid var(--line); overflow: auto; }
  h2 { margin: 0; padding: 9px 20px 5px; font-size: 11px; font-weight: 700; }
  h2.next { margin-top: 12px; border-top: 1px solid var(--line); }
  aside p { margin: 0; padding: 2px 20px; color: var(--ink-3); }
  .row { display: flex; align-items: center; gap: 6px; width: 100%; height: 22px; padding: 0 8px 0 20px; text-align: left; }
  .row span, .name span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  button.row:hover { background: var(--hover); }
  .row.on { background: var(--sel); color: var(--ink-hi); }
  main { display: flex; flex-direction: column; min-width: 0; min-height: 0; }
  .bar { display: flex; align-items: center; gap: 4px; height: 35px; flex: none; padding: 0 8px; background: var(--panel); border-bottom: 1px solid var(--line); }
  form { display: flex; gap: 6px; }
  input { width: 260px; height: 24px; padding: 0 6px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--field); color: var(--ink); font: inherit; user-select: text; }
  input::placeholder { color: var(--ink-3); }
  .go { height: 24px; padding: 0 11px; border-radius: 2px; background: var(--blue); color: #fff; }
  .go:hover { background: var(--blue-hover); }
  .go:disabled { background: var(--field); color: var(--ink-3); cursor: default; }
  .space { flex: 1; }
  output { min-width: 40px; text-align: center; font-variant-numeric: tabular-nums; }
  .icon { display: grid; place-items: center; width: 22px; height: 22px; flex: none; border-radius: 5px; }
  .icon:hover { background: rgb(90 93 94 / 31%); }
  .problem { display: flex; align-items: center; gap: 8px; margin: 0; padding: 6px 12px; flex: none; background: #3a1d1d; color: var(--ink-hi); user-select: text; }
  .problem > i { color: var(--red); }
  .problem .icon { margin-left: auto; }
  .view { position: relative; flex: 1; min-height: 0; overflow: hidden; background: var(--bg); }
  .view.grab { cursor: grab; }
  .view.panning { cursor: grabbing; }
  .grab iframe, .panning iframe { pointer-events: none; }
  .empty { position: absolute; inset: 0; z-index: 1; display: flex; flex-direction: column; align-items: center; justify-content: safe center; padding: 24px; overflow: auto; text-align: center; }
  .empty > h2 { padding: 0; font-size: 18px; line-height: 24px; font-weight: 400; color: var(--ink-hi); }
  .empty > p { max-width: 380px; margin: 8px 0 0; color: var(--ink-3); }
  .empty > .go { margin-top: 16px; }
  .plain { margin-top: 8px; color: #4daafc; }
  .plain:hover { text-decoration: underline; }
  .row.more { color: var(--ink-3); }
  .row:disabled { opacity: 0.5; cursor: default; }
  .toggle { display: inline-flex; align-items: center; gap: 4px; height: 21px; padding: 0 6px; margin-left: 8px; }
  .toggle:hover { background: rgb(255 255 255 / 12%); }
  .world { position: absolute; left: 0; top: 0; transform-origin: 0 0; }
  .world.gliding { transition: transform 0.25s cubic-bezier(0.2, 0, 0, 1); }
  iframe { position: absolute; border: 0; background: #fff; }
  iframe.on { outline: calc(1px * var(--u)) solid var(--blue); }
  /* Drawn at the size of the interface at every zoom. */
  .tab { position: absolute; display: flex; align-items: center; height: 26px; margin-top: -26px; padding: 0 2px 0 8px; background: var(--panel); border: 1px solid var(--line); border-bottom: 0; color: var(--ink-3); transform: scale(var(--u)); transform-origin: 0 100%; }
  .tab.on { color: var(--ink-hi); }
  .name { display: flex; align-items: center; gap: 6px; min-width: 0; padding-right: 6px; }
  em { font-style: normal; color: #e2c08d; white-space: nowrap; }
  .tab .icon { opacity: 0; }
  .tab:hover .icon, .tab:focus-within .icon { opacity: 1; }
  footer { grid-column: 1 / -1; display: flex; align-items: center; padding: 0 8px; background: var(--panel); border-top: 1px solid var(--line); font-size: 12px; }
  footer span { display: inline-flex; align-items: center; gap: 4px; }
  footer i { font-size: 14px !important; }
  @media (prefers-reduced-motion: reduce) { .world.gliding { transition: none; } }
</style>
