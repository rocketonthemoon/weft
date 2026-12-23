<script lang="ts">
  import { onMount, tick } from "svelte";
  import * as core from "./api.ts";
  import * as model from "./canvas.ts";

  let canvas = $state(model.emptyCanvas());
  let cam = $state<model.Camera>({ x: 48, y: 48, z: 0.5 });
  let projects = $state<core.Project[]>([]);
  let project = $state<core.Project>();
  let active = $state(0);
  let address = $state("");
  let problem = $state("");
  let gliding = $state(false);
  let panning = $state(false);
  let spaceHeld = $state(false);
  let view: HTMLElement;

  const app = $derived(canvas.origin.replace(/^https?:\/\//, ""));
  const recent = $derived(projects.filter((p) => p.id !== project?.id).slice(0, 8));

  onMount(() => {
    core.shell?.onPage(fromPage);
    core.getState().then((s) => (projects = s.projects), fail);
  });

  function fail(e: unknown) {
    problem = e instanceof Error ? e.message : String(e);
  }

  async function chooseFolder() {
    const folder = await core.shell?.chooseFolder();
    if (folder) await openFolder(folder);
  }

  async function openFolder(folder: string) {
    problem = "";
    try {
      project = await core.openProject(folder);
      projects = (await core.getState()).projects;
      canvas = model.emptyCanvas();
      active = 0;
    } catch (e) {
      fail(e);
    }
  }

  async function openAddress(e: SubmitEvent) {
    e.preventDefault();
    problem = "";
    try {
      const { app: origin } = await core.openApp(address);
      let path = "/";
      try {
        const u = new URL(address.includes("://") ? address : `http://${address}`);
        path = u.pathname + u.search;
      } catch {
        // the core understood it; start at the first page
      }
      if (origin !== canvas.origin) canvas = { ...model.emptyCanvas(), origin };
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
      if (to) show(to);
    } else if (m.kind === "press") active = frame.artboard;
    else if (m.kind === "wheel") {
      const a = canvas.artboards.find((x) => x.id === frame.artboard)!;
      gliding = false;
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
    e.preventDefault();
    gliding = false;
    const r = view.getBoundingClientRect();
    const unit = e.deltaMode === 1 ? 16 : 1;
    if (e.ctrlKey || e.metaKey) cam = model.zoomAt(cam, Math.exp(-e.deltaY * unit * 0.01), e.clientX - r.left, e.clientY - r.top);
    else cam = { ...cam, x: cam.x - e.deltaX * unit, y: cam.y - e.deltaY * unit };
  }

  function pan(e: PointerEvent) {
    if (e.button !== 0 && e.button !== 1) return;
    if ((e.target as HTMLElement).closest("button")) return;
    view.setPointerCapture(e.pointerId);
    gliding = false;
    panning = true;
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
    if ((e.target as HTMLElement).closest("input")) return;
    if (e.code === "Space" && !(e.target as HTMLElement).closest("button")) {
      spaceHeld = true;
      e.preventDefault();
    } else if (e.shiftKey && e.code === "Digit1") look(canvas.artboards);
    else if (e.shiftKey && e.code === "Digit2") look(canvas.artboards.filter((a) => a.id === active));
  }

  function zoomBy(f: number) {
    glide();
    cam = model.zoomAt(cam, f, view.clientWidth / 2, view.clientHeight / 2);
  }

  function reload(a: model.Artboard) {
    const f = canvas.frames.find((x) => x.artboard === a.id);
    if (!f) return;
    // Another name makes another frame: the page starts afresh.
    f.name = `weft-${canvas.next++}`;
    f.src = canvas.origin + a.path;
    f.path = a.path;
    f.address = f.src;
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
    <h2 class="next">Projects</h2>
    {#if project}<div class="row on" title={project.folder}><i class="codicon codicon-folder-opened"></i><span>{project.name}</span></div>{/if}
    {#each recent as p (p.id)}
      <button class="row" title={p.folder} onclick={() => openFolder(p.folder)}><i class="codicon codicon-folder"></i><span>{p.name}</span></button>
    {/each}
    <button class="row" onclick={chooseFolder}><i class="codicon codicon-add"></i><span>Open a folder</span></button>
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
      {#if !canvas.artboards.length}
        <div class="empty">
          <h2>Put your app on the canvas</h2>
          <p>Start your app as you always do, then type its address above. Links work: follow one and the canvas takes you to that page.</p>
        </div>
      {/if}
      <div class="world" class:gliding style:transform="translate({cam.x}px, {cam.y}px) scale({cam.z})" style:--u={1 / cam.z}>
        {#each canvas.artboards as a (a.id)}
          <div class="tab" class:on={a.id === active} style:left="{a.x}px" style:top="{a.y}px" style:max-width="{model.WIDTH * cam.z}px">
            <button class="name" title={a.title || a.path} onclick={() => show(a)}><i class="codicon codicon-browser"></i><span>{a.path}</span>{#if elsewhere(a)}{" "}<em>shows {elsewhere(a)}</em>{/if}</button>
            <button class="icon" aria-label="Load {a.path} again" title="Load again" onclick={() => reload(a)}><i class="codicon codicon-refresh"></i></button>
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
  </main>

  <footer>
    <span>{#if app}<i class="codicon codicon-globe"></i>{app}{:else}No app on the canvas{/if}</span>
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
  .empty { position: absolute; inset: 0; display: grid; place-content: center; justify-items: center; text-align: center; }
  .empty h2 { padding: 0; font-size: 18px; line-height: 24px; font-weight: 400; color: var(--ink-hi); }
  .empty p { max-width: 380px; margin: 8px 0 0; color: var(--ink-3); }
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
