<script lang="ts">
  // Inspector for the selected layer or artboard, ordered like Figma's properties panel: layout, auto layout, fill,
  // appearance, border, shadows, inner shadows, text (or Vector controls for SVG layers); shared classes; then the rarely
  // needed details (name, tag, raw CSS) in a "Layer" section that starts collapsed. Fields and buttons carry data-*
  // attributes and are passed by Inspector.svelte to the editor engine (input, change, keydown, click).
  import { weft } from "../../lib/bridge.svelte.ts";
  import Fld from "./Fld.svelte";
  import ColorFld from "./ColorFld.svelte";
  import Section from "./Section.svelte";
  import BorderSection from "./BorderSection.svelte";
  import FillsSection from "./FillsSection.svelte";
  import ShadowsSection from "./ShadowsSection.svelte";
  import SidesFields from "./SidesFields.svelte";
  import FilterSection from "./FilterSection.svelte";
  import SelectionColors from "./SelectionColors.svelte";
  import TextSection from "./TextSection.svelte";
  import ImageCard from "./ImageCard.svelte";
  import MotionSection from "./MotionSection.svelte";
  import { isTextClipped } from "../../lib/cssfx.ts";
  import { DEVICES, matchDevice, previewWidths } from "../../lib/devices.ts";
  import { flipScale, parseRotate, parseScale, sizeMode, sizeStyles, type Axis, type SizeMode } from "../../lib/layoutfx.ts";

  import type { SingleModel } from "../../editor/inspector.ts";
  let { m }: { m: SingleModel } = $props();
  const h = weft.h;
  const n = $derived(m.node!); // Inspector.svelte shows this panel only when a layer is selected
  const st = $derived(n.styles);
  const ab = $derived(m.artboard);
  const isSvg = $derived(h.SVG_TAGS.has(n.tag));
  const vec = $derived(m.vector);
  const hasFill = $derived(Boolean(vec && vec.fill && vec.fill !== "none" && vec.fill !== "transparent"));
  const hasStroke = $derived(Boolean(vec && vec.stroke && vec.stroke !== "none" && vec.stroke !== "transparent"));
  const mine = $derived(n.classes || []);
  // What the layer's shared classes set (later classes win), so a field the layer doesn't set itself shows the class
  // value greyed out, as Figma does for values coming from a style, instead of a misleading "auto" or "none".
  const fromClasses = $derived(Object.assign({}, ...mine.map((c: string) => h.baseStylesOf(c))));
  const effDisplay = $derived(st.display ?? fromClasses.display);
  const abs = $derived((st.position ?? fromClasses.position) === "absolute");
  const flex = $derived(effDisplay === "flex" || effDisplay === "inline-flex");
  const texty = $derived(!isSvg && !h.VOID_TAGS.has(n.tag) && (n.text !== "" || h.TEXT_TAGS.has(n.tag)));
  const displays = [["", "default"], ["block", "block"], ["flex", "flex"], ["inline-flex", "inline-flex"], ["grid", "grid"], ["inline-block", "inline-block"], ["none", "none"]];
  const displayLabel = (v: string, l: string) => (v === "" && fromClasses.display ? `default (${fromClasses.display})` : l);
  const opacity = $derived(st.opacity == null ? "100" : String(Math.round(h.num(st.opacity, 1) * 100)));
  const ph = (key: string, fallback: string) => (fromClasses[key] != null ? h.px(fromClasses[key]) : fallback);
  const avail = $derived(m.definedClasses.filter((c: string) => !mine.includes(c)));
  const classable = $derived(Object.keys(h.classableStyles(n)).length > 0);
  const summary = (c: string) => {
    const base = Object.entries(h.baseStylesOf(c)).map(([k, v]) => `${h.kebabCss(k)}: ${v}`).join("; ");
    const more = h.rulesUsing(c).length;
    return `${base || "(no base styles)"}${more ? ` + ${more} state / media / nested rule${more === 1 ? "" : "s"}` : ""}`;
  };
  // Composite fields (sizing, flips, padding) commit several properties as one change through this hidden field.
  let multi = $state<HTMLInputElement | null>(null);
  function commitStyles(styles: Record<string, unknown>) {
    if (!multi) return;
    multi.value = JSON.stringify(styles);
    multi.dispatchEvent(new Event("change", { bubbles: true }));
  }
  const eff = $derived({ ...fromClasses, ...st }); // what the layer gets: its own styles over its classes'
  const sizeModes = $derived(([["auto", "Auto"], ["fixed", "Fixed"], ["hug", "Hug"], ["fill", "Fill"]] as const).filter(([v]) => !(ab && v === "fill")));
  const modeOf = (axis: Axis) => sizeMode(axis, eff, m.parentLayout);
  const setMode = (axis: Axis, mode: SizeMode) => commitStyles(sizeStyles(axis, mode, eff, m.parentLayout, m.size ? m.size[axis] : null, fromClasses));
  const sizeTitle = (axis: Axis) => `${axis === "width" ? "Width" : "Height"}: Fixed keeps the size, Hug fits the contents, Fill ${m.parentLayout === "other" ? "takes the parent's full size" : "grows to fill the auto layout"}`;
  const BLENDS = ["normal", "multiply", "screen", "overlay", "darken", "lighten", "color-dodge", "color-burn", "hard-light", "soft-light", "difference", "exclusion", "hue", "saturation", "color", "luminosity"];
  const blends = $derived(st.mixBlendMode && !BLENDS.includes(String(st.mixBlendMode)) ? [...BLENDS, String(st.mixBlendMode)] : BLENDS);
  const rot = $derived(parseRotate(st.rotate));
  const scale = $derived(parseScale(st.scale));
  const justify = (v: string | undefined) => (v === "start" ? "flex-start" : v === "end" ? "flex-end" : v || "flex-start");
  const alignCells = $derived.by(() => {
    const col = (st.flexDirection ?? fromClasses.flexDirection) === "column";
    const vals = ["flex-start", "center", "flex-end"];
    const j = justify(st.justifyContent ?? fromClasses.justifyContent), a = justify(st.alignItems ?? fromClasses.alignItems);
    const cells = [];
    for (let r = 0; r < 3; r++) for (let c = 0; c < 3; c++) {
      const jj = col ? vals[r] : vals[c], aa = col ? vals[c] : vals[r];
      cells.push({ j: jj, a: aa, on: jj === j && aa === a });
    }
    return cells;
  });
  const alignOps = [
    ["left", "Align left to parent", "M2.5 2.5v11", [4.5, 4, 8, 3], [4.5, 9, 5, 3]],
    ["center", "Center horizontally in parent", "M8 2.5v11", [3.5, 4, 9, 3], [5, 9, 6, 3]],
    ["right", "Align right to parent", "M13.5 2.5v11", [3.5, 4, 8, 3], [6.5, 9, 5, 3]],
    ["top", "Align top to parent", "M2.5 2.5h11", [4, 4.5, 3, 8], [9, 4.5, 3, 5]],
    ["middle", "Center vertically in parent", "M2.5 8h11", [4, 3.5, 3, 9], [9, 5, 3, 6]],
    ["bottom", "Align bottom to parent", "M2.5 13.5h11", [4, 3.5, 3, 8], [9, 6.5, 3, 5]],
  ] as const;
  const pointModes = [
    ["straight", "Straight point (1)", "M3 12L8 4l5 8"],
    ["mirrored", "Mirror handles (2)", "M3 11c0-3.5 2.2-5.5 5-5.5s5 2 5 5.5M2.5 5.5h11"],
    ["independent", "Independent handles (3)", "M3 12C4 6 6 5.5 8 5.5c2 0 4 3.5 5 6.5M2.5 3.5L8 5.5l5.5-2.5"],
    ["asymmetric", "Mirror angle (4)", "M3 11c1-4 2.8-5.5 5-5.5s4 1.5 5 5.5M2 5.5h10"],
  ] as const;
  const lineCaps = [["butt", "Butt"], ["round", "Round"], ["square", "Square"]] as const;
  const lineJoins = [["miter", "Miter"], ["round", "Round"], ["bevel", "Bevel"]] as const;
  const fillRules = [["nonzero", "Nonzero"], ["evenodd", "Even-odd"]] as const;
  // Paper-style Layout ▾ cascading device preset menu for artboards.
  let presetOpen = $state(false);
  let presetPos = $state<{ right: number; top: number }>({ right: 16, top: 88 });
  let presetGroup = $state<string>("Phone");
  let presetBtn = $state<HTMLButtonElement | null>(null);
  let presetPop = $state<HTMLDivElement | null>(null);
  const abW = $derived(ab ? Math.round(Number.parseFloat(String(st.width ?? "")) || 0) : 0);
  const abH = $derived(ab ? Math.round(Number.parseFloat(String(st.height ?? "")) || 0) : 0);
  const abFitH = $derived(String(st.height ?? "").trim() === "fit-content");
  const matchedDev = $derived(abW > 0 && abH > 0 ? matchDevice(abW, abH) : null);
  const activePresetDevices = $derived(DEVICES.find((g) => g.group === presetGroup)?.devices ?? []);
  const widths = previewWidths();

  function togglePresetMenu() {
    if (presetOpen) { presetOpen = false; return; }
    const r = presetBtn?.getBoundingClientRect();
    presetPos = {
      right: Math.max(12, Math.round(window.innerWidth - (r?.right ?? window.innerWidth - 16))),
      top: Math.round((r?.bottom ?? 84) + 6),
    };
    const autoGrp = DEVICES.find((g) => g.devices.some((d) => d.name === matchedDev?.device.name))?.group ?? "Phone";
    presetGroup = autoGrp;
    presetOpen = true;
  }
  function applyPreset(w: number | null, hVal: number | string) {
    presetOpen = false;
    const patch: Record<string, unknown> = { height: typeof hVal === "number" ? `${hVal}px` : hVal };
    if (w != null) patch.width = `${w}px`;
    commitStyles(patch);
  }
  function outsidePreset(e: PointerEvent) {
    if (!presetOpen) return;
    const t = e.target as Node | null;
    if (t && !presetPop?.contains(t) && !presetBtn?.contains(t)) presetOpen = false;
  }
  function presetKey(e: KeyboardEvent) {
    if (presetOpen && e.key === "Escape") { e.stopPropagation(); presetOpen = false; }
  }
</script>

<svelte:window onpointerdown={outsidePreset} onkeydowncapture={presetKey} />

{#if n.componentId}
  <Section key="node-component" collapsible={false} title={n.componentRootId ? "Part of instance" : "Instance"} info="Follows edits to its component. Detach it to edit it freely; the component and its other instances stay.">
    <div class="comp-inst">
      <span class="ic" aria-hidden="true"><svg width="12" height="12" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linejoin="round"><path d="M8 1.5 10.5 4 8 6.5 5.5 4zM8 9.5l2.5 2.5L8 14.5 5.5 12zM4 5.5 6.5 8 4 10.5 1.5 8zM12 5.5 14.5 8 12 10.5 9.5 8z" /></svg></span>
      <span class="nm">{n.componentId}</span>
      <button type="button" class="btn" data-comp-detach onclick={() => weft.detachInstance(n.id)}>Detach</button>
    </div>
  </Section>
{/if}

<Section key="node-layout" title={ab ? "Layout" : "Layout"} collapsible={false}>
  {#snippet heading()}
    {#if ab}
      <button
        type="button"
        class="layout-menu-btn"
        data-layout-presets
        aria-haspopup="menu"
        aria-expanded={presetOpen}
        bind:this={presetBtn}
        onclick={togglePresetMenu}
        title={matchedDev ? `${matchedDev.device.name} — click for frame presets` : "Frame & device presets"}
      >
        <span class="sec-title">Layout</span>
        <svg width="10" height="10" viewBox="0 0 12 12" fill="none" aria-hidden="true"><path d="M3.5 4.75L6 7.25l2.5-2.5" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" /></svg>
      </button>
    {:else}
      <span class="sec-title">Layout</span>
    {/if}
  {/snippet}
  {#if abs || ab}
    <div class="grid2">
      <Fld label="X" key="left" value={st.left} disabled={!abs} placeholder={abs ? undefined : "—"} title={abs ? undefined : "Set Position to absolute to move freely"} />
      <Fld label="Y" key="top" value={st.top} disabled={!abs} placeholder={abs ? undefined : "—"} title={abs ? undefined : "Set Position to absolute to move freely"} />
    </div>
  {/if}
  <input type="hidden" data-styles bind:this={multi}>
  <div class="grid2 size-split">
    {#each [["width", "W"], ["height", "H"]] as const as [axis, lbl] (axis)}
      {@const mode = modeOf(axis)}
      <div class="fld split-fld" class:inherited={st[axis] == null && fromClasses[axis] != null} title={sizeTitle(axis)}>
        <span>{lbl}</span>
        <input data-style={axis} aria-label={axis === "width" ? "Width" : "Height"} value={h.px(st[axis])} placeholder={ph(axis, "auto")}>
        <span class="split-sep" aria-hidden="true"></span>
        <select data-size={axis} aria-label={`${axis === "width" ? "Width" : "Height"} sizing`} value={mode} onchange={(e) => setMode(axis, (e.currentTarget as HTMLSelectElement).value as SizeMode)}>
          {#if mode === "custom"}<option value="custom" disabled>Custom</option>{/if}
          {#each sizeModes as [v, l] (v)}<option value={v}>{l}</option>{/each}
        </select>
      </div>
    {/each}
  </div>
  {#if ab}
    <div class="grid2">
      <label class="fld wide" title="Render the artboard at another width to check its @media rules; its saved size doesn't change">
        <span>Preview</span>
        <select
          data-preview-width
          aria-label="Preview at width"
          value={m.viewportOverride == null ? "" : String(m.viewportOverride)}
          onchange={(e) => { const v = (e.currentTarget as HTMLSelectElement).value; weft.setViewportOverride(n.id, v ? Number(v) : null); }}
        >
          <option value="">Actual</option>
          {#each widths as pw (pw.w)}<option value={String(pw.w)} title={pw.names.join(", ")}>{pw.w} · {pw.names[0]}{pw.names.length > 1 ? ` +${pw.names.length - 1}` : ""}</option>{/each}
        </select>
      </label>
    </div>
  {:else}
    <div class="grid2 rotate-row">
      <label class="fld" title="Rotation (degrees)"><span>∠</span><input data-style="rotate" data-kind="deg" aria-label="Rotation" value={rot === null ? String(st.rotate) : rot ? String(Math.round(rot * 100) / 100) : ""} placeholder="0"><span class="unit">°</span></label>
      <div class="seg flips" role="group" aria-label="Flip">
        <button type="button" data-flip="x" class:on={!!scale && scale.x < 0} aria-pressed={!!scale && scale.x < 0} disabled={!scale} title="Flip horizontal · Shift+H" aria-label="Flip horizontal" onclick={() => scale && commitStyles({ scale: flipScale(scale, "x") })}><svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M8 2v12" stroke="currentColor" stroke-width="1.2" stroke-dasharray="1.5 1.5" /><path d="M6 4L2 12h4zM10 4l4 8h-4z" stroke="currentColor" stroke-width="1.3" stroke-linejoin="round" /></svg></button>
        <button type="button" data-flip="y" class:on={!!scale && scale.y < 0} aria-pressed={!!scale && scale.y < 0} disabled={!scale} title="Flip vertical · Shift+V" aria-label="Flip vertical" onclick={() => scale && commitStyles({ scale: flipScale(scale, "y") })}><svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M2 8h12" stroke="currentColor" stroke-width="1.2" stroke-dasharray="1.5 1.5" /><path d="M4 6l8-4v4zM4 10l8 4v-4z" stroke="currentColor" stroke-width="1.3" stroke-linejoin="round" /></svg></button>
      </div>
    </div>
    <div class="grid2 pos-disp-row">
      <div class="fld split-fld pos-split" title="Positioning mode (Alt+P toggles absolute)">
        <span>Pos</span>
        <select data-style="position" aria-label="Position">{#each ["static", "relative", "absolute"] as p (p)}<option selected={(st.position || fromClasses.position || "static") === p}>{p}</option>{/each}</select>
        <button type="button" class="pos-abs-btn" class:on={abs} data-action="toggle-absolute" title="Toggle absolute position (Alt+P)" aria-label="Toggle absolute position">⌥P</button>
      </div>
      {#if !isSvg}
        <label class="fld" title="CSS display mode"><span>Disp</span><select data-style="display" aria-label="Display">{#each displays as [v, l] (v)}<option value={v} selected={(st.display || "") === v}>{displayLabel(v, l)}</option>{/each}</select></label>
      {/if}
    </div>
    {#if m.canAlign || abs || m.parentLayout !== "other"}
      <div class="sub-h"><span>Align to parent</span></div>
      <div class="align-bar" role="group" aria-label="Align to parent">
        {#each alignOps as [op, title, bar, r1, r2] (op)}
          <button type="button" class="align-btn" data-action="align-op" data-op={op} disabled={!m.canAlign} title={m.canAlign ? title : "Set Position to absolute to align"} aria-label={title}>
            <svg width="13" height="13" viewBox="0 0 16 16" fill="none" aria-hidden="true">
              <path d={bar} stroke="currentColor" stroke-width="1.4" stroke-linecap="round" />
              <rect x={r1[0]} y={r1[1]} width={r1[2]} height={r1[3]} rx="0.8" fill="currentColor" />
              <rect x={r2[0]} y={r2[1]} width={r2[2]} height={r2[3]} rx="0.8" fill="currentColor" opacity="0.65" />
            </svg>
          </button>
        {/each}
      </div>
    {/if}
  {/if}
</Section>

{#if presetOpen && ab}
  <div class="layout-pop" bind:this={presetPop} role="menu" aria-label="Frame presets" style="right:{presetPos.right}px;top:{presetPos.top}px">
      <button type="button" class="layout-item" data-layout-fit onclick={() => applyPreset(null, abFitH ? (matchedDev?.device.h ?? 900) : "fit-content")}>
      <span>{abFitH ? "Fixed height" : "Fit height"}</span>
      <span class="layout-dim">{abFitH ? "Fixed" : "Hug"}</span>
    </button>
    {#if abW > 0 && abH > 0 && !abFitH}
      <button type="button" class="layout-item" data-layout-rotate onclick={() => applyPreset(abH, abW)}>
        <span>Rotate orientation</span>
        <span class="layout-dim">{abH} × {abW}</span>
      </button>
    {/if}
    <div class="zoom-sep"></div>
    {#each DEVICES as g (g.group)}
      <button
        type="button"
        class="layout-item"
        class:on={presetGroup === g.group}
        data-layout-group={g.group}
        onmouseenter={() => { presetGroup = g.group; }}
        onclick={() => { presetGroup = g.group; }}
      >
        <span>{g.group}</span>
        <svg width="10" height="10" viewBox="0 0 12 12" fill="none" aria-hidden="true"><path d="M4.5 2.75L7.75 6 4.5 9.25" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" /></svg>
      </button>
    {/each}
    <div class="layout-subpop" role="menu" aria-label={presetGroup}>
      {#each activePresetDevices as d (d.name)}
        {@const landscape = Boolean(matchedDev?.landscape && d.w < d.h)}
        {@const w = landscape ? d.h : d.w}
        {@const hVal = landscape ? d.w : d.h}
        <button type="button" class="layout-item" class:on={matchedDev?.device.name === d.name} data-layout-device={d.name} onclick={() => applyPreset(w, hVal)}>
          <span>{d.name}</span>
          <span class="layout-dim">{w} × {hVal}</span>
        </button>
      {/each}
    </div>
  </div>
{/if}

{#if texty}
  <TextSection node={n} inherited={fromClasses} rootVars={m.rootCss.vars} {commitStyles} />
{/if}
{#if n.tag === "img" || n.tag === "a"}
  <Section key="node-attrs" collapsible={false} title={n.tag === "img" ? "Image" : "Link"}>
    {#if n.tag === "img"}
      <input type="file" id="img-file" accept="image/*" hidden>
      <input
        class="fx-sr-input"
        data-attr="src"
        aria-label="Image src"
        value={n.attrs?.src || ""}
      >
      <button type="button" class="fx-sr-input" data-action="fetch-image-url" tabindex="-1" aria-hidden="true">Fetch URL</button>
      <ImageCard
        mode="img"
        url={String(n.attrs?.src || "")}
        fit={String(st.objectFit || "")}
        position={String(st.objectPosition || "center center")}
        aspectRatio={String(st.aspectRatio || "")}
        opacityLabel={`${opacity}%`}
        onUrlChange={(nextUrl) => {
          const inp = document.querySelector('#inspector [data-attr="src"]') as HTMLInputElement | null;
          if (inp) {
            inp.value = nextUrl;
            inp.dispatchEvent(new Event("change", { bubbles: true }));
          }
        }}
        onUploadFile={(file) => {
          const fileEl = document.getElementById("img-file") as HTMLInputElement | null;
          if (fileEl && file) {
            const dt = new DataTransfer();
            dt.items.add(file);
            fileEl.files = dt.files;
            fileEl.dispatchEvent(new Event("change", { bubbles: true }));
          } else {
            fileEl?.click();
          }
        }}
        onFetchUrl={() => {
          const btn = document.querySelector('#inspector [data-action="fetch-image-url"]') as HTMLElement | null;
          btn?.click();
        }}
        onChangeStyle={commitStyles}
      />
      <div class="grid2"><label class="fld wide"><span>alt</span><input data-attr="alt" value={n.attrs?.alt || ""} placeholder="Describe image…"></label></div>
    {:else}
      <div class="grid2"><label class="fld wide"><span>href</span><input data-attr="href" value={n.attrs?.href || ""} placeholder="https://…"></label></div>
    {/if}
  </Section>
{/if}


{#if vec}
  <Section key="node-vector" title="Vector" collapsible={false}>
    {#if vec.vectorEdit}
      <div class="sub-h">
        <span>Point mode</span>
        <span>{vec.vectorEdit.selectedCount ? `${vec.vectorEdit.selectedCount} selected` : "Select a point"}</span>
      </div>
      <div class="seg" role="group" aria-label="Point mode">
        {#each pointModes as [mode, title, d] (mode)}
          <button type="button" data-action="vec-mode" data-mode={mode} class={vec.vectorEdit.pointMode === mode ? "on" : ""} disabled={vec.vectorEdit.selectedCount === 0} {title} aria-label={title}>
            <svg width="13" height="13" viewBox="0 0 16 16" fill="none" aria-hidden="true">
              <path {d} stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" />
              <circle cx="8" cy="5.5" r="1.4" fill="currentColor" />
            </svg>
          </button>
        {/each}
      </div>
    {/if}

    <div class="sub-h">
      <span>Fill</span>
      <span class="sub-acts">
        <button type="button" class="btn subtle" style="height:22px;padding:0 7px;font-size:11px" onclick={() => void weft.saveSelectionAsIllustration()} title="Save this vector SVG to Vector Store">Save SVG</button>
        <button type="button" class="icon-btn" data-action="vec-swap" data-target={vec.shapeId} title="Swap fill & stroke (Shift+X)" aria-label="Swap fill and stroke">
          <svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M3 5.5h8.5L9.5 3.5M13 10.5H4.5l2 2" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" /></svg>
        </button>
        {#if hasFill}
          <button type="button" class="icon-btn" data-action="vec-clear-fill" data-target={vec.shapeId} title="Remove fill" aria-label="Remove fill">
            <svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M3.5 8h9" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" /></svg>
          </button>
        {/if}
      </span>
    </div>
    <div class="seg" role="group" aria-label="Vector fill type" style="margin-bottom:6px">
      {#each [["solid", "Solid"], ["linear", "Linear"], ["radial", "Radial"]] as const as [fk, fl] (fk)}
        <button type="button" data-vec-fill-kind={fk} class={vec.paint.fillKind === fk ? "on" : ""} onclick={() => void weft.setVectorGradient(vec.shapeId, fk, fk === "solid" ? { color: vec.paint.stops[0]?.color || (vec.fill && !vec.fill.startsWith("url(") && vec.fill !== "none" ? vec.fill : "#dde3e9") } : undefined)}>{fl}</button>
      {/each}
    </div>
    {#if vec.paint.fillKind === "solid"}
      <ColorFld attr="data-attr" key="fill" target={vec.shapeId} value={vec.fill === "none" ? "" : vec.fill} placeholder="none" />
    {:else}
      {#if vec.paint.fillKind === "linear"}
        <div class="grid2" style="margin-bottom:4px">
          <label class="fld wide"><span>Angle</span><input type="number" min="0" max="360" value={vec.paint.angle} onchange={(e) => void weft.setVectorGradient(vec.shapeId, "linear", { angle: Number((e.currentTarget as HTMLInputElement).value), stops: vec.paint.stops })}><span class="unit">°</span></label>
        </div>
      {/if}
      {#each vec.paint.stops as stp, si (si)}
        <div class="grid2" style="margin-bottom:4px">
          <label class="fld"><span>{si === 0 ? "From" : si === vec.paint.stops.length - 1 ? "To" : `Stop ${si + 1}`}</span><input type="color" value={h.hex6(stp.color)} onchange={(e) => {
            const next = vec.paint.stops.map((x, idx) => (idx === si ? { ...x, color: (e.currentTarget as HTMLInputElement).value } : x));
            void weft.setVectorGradient(vec.shapeId, vec.paint.fillKind, { angle: vec.paint.angle, stops: next });
          }}></label>
          <label class="fld"><span>%</span><input type="number" min="0" max="100" value={stp.offset} onchange={(e) => {
            const next = vec.paint.stops.map((x, idx) => (idx === si ? { ...x, offset: Number((e.currentTarget as HTMLInputElement).value) } : x));
            void weft.setVectorGradient(vec.shapeId, vec.paint.fillKind, { angle: vec.paint.angle, stops: next });
          }}></label>
        </div>
      {/each}
    {/if}

    <div class="sub-h">
      <span>Stroke</span>
      {#if hasStroke}
        <button type="button" class="icon-btn" data-action="vec-clear-stroke" data-target={vec.shapeId} title="Remove stroke" aria-label="Remove stroke">
          <svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M3.5 8h9" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" /></svg>
        </button>
      {/if}
    </div>
    <ColorFld attr="data-attr" key="stroke" target={vec.shapeId} value={vec.stroke === "none" ? "" : vec.stroke} placeholder="none" />

    <div class="grid2">
      <label class="fld"><span>Width</span><input data-attr="stroke-width" data-attr-target={vec.shapeId} value={vec.strokeWidth} placeholder="0"></label>
      <label class="fld"><span>Opacity</span><input data-style="opacity" data-kind="percent" value={st.opacity == null && fromClasses.opacity != null ? "" : opacity} placeholder={fromClasses.opacity != null ? String(Math.round(h.num(fromClasses.opacity, 1) * 100)) : "100"}></label>
    </div>
    <div class="grid2">
      <label class="fld" title="Blend mode: how this vector layer mixes with layers behind it"><span>Blend</span><select data-style="mixBlendMode" aria-label="Blend mode">{#each blends as b (b)}<option value={b === "normal" ? "" : b} selected={(st.mixBlendMode || "") === (b === "normal" ? "" : b)}>{b === "normal" && fromClasses.mixBlendMode ? `normal (${fromClasses.mixBlendMode})` : b}</option>{/each}</select></label>
      <label class="fld" title="Soft-edge SVG Gaussian blur (sfumato feathering)"><span>Feather</span><input type="number" min="0" max="80" step="0.5" data-vec-feather value={vec.paint.feather} onchange={(e) => void weft.setVectorFeather(vec.shapeId, Number((e.currentTarget as HTMLInputElement).value))}><span class="unit">px</span></label>
    </div>
    <div class="grid2">
      <label class="fld wide"><span>Dash</span><input data-attr="stroke-dasharray" data-attr-target={vec.shapeId} value={vec.strokeDasharray} placeholder="none"></label>
    </div>

    <div class="vec-row">
      <span class="vec-lbl">Cap</span>
      <div class="seg" role="group" aria-label="Stroke cap">
        {#each lineCaps as [cap, label] (cap)}
          <button type="button" data-action="vec-linecap" data-v={cap} data-target={vec.shapeId} class={vec.strokeLinecap === cap ? "on" : ""}>{label}</button>
        {/each}
      </div>
    </div>
    <div class="vec-row">
      <span class="vec-lbl">Join</span>
      <div class="seg" role="group" aria-label="Stroke join">
        {#each lineJoins as [join, label] (join)}
          <button type="button" data-action="vec-linejoin" data-v={join} data-target={vec.shapeId} class={vec.strokeLinejoin === join ? "on" : ""}>{label}</button>
        {/each}
      </div>
    </div>
    {#if vec.tag === "path"}
      <div class="vec-row">
        <span class="vec-lbl">Fill rule</span>
        <div class="seg" role="group" aria-label="Fill rule">
          {#each fillRules as [rule, label] (rule)}
            <button type="button" data-action="vec-fillrule" data-v={rule} data-target={vec.shapeId} class={vec.fillRule === rule ? "on" : ""}>{label}</button>
          {/each}
        </div>
      </div>
    {/if}

    {#if (!vec.vectorEdit && vec.canEditPath) || vec.canFlatten || vec.canSplit}
      <div class="btnrow">
        {#if !vec.vectorEdit && vec.canEditPath}
          <button type="button" class="btn subtle" data-action="vec-edit" title="Edit vector anchor points and Bezier handles (Enter)">Edit path</button>
        {/if}
        {#if vec.canFlatten}
          <button type="button" class="btn subtle" data-action="vec-flatten" title="Flatten boolean group or primitive into a single vector path">Flatten</button>
        {/if}
        {#if vec.canSplit}
          <button type="button" class="btn subtle" data-action="vec-split" title="Split disconnected subpaths into separate layers">Split</button>
        {/if}
      </div>
    {/if}
  </Section>
{:else if !isSvg}
  {@const boxStyles = texty && isTextClipped(eff) ? { ...st, background: undefined, backgroundImage: undefined } : st}
  {@const boxInherited = texty && isTextClipped(eff) ? { ...fromClasses, background: undefined, backgroundImage: undefined } : fromClasses}
  <Section key="node-flex" title="Auto layout" collapsible={false} empty={!flex}>
    {#snippet actions()}
      {#if flex}<button class="icon-btn" data-action="unflex" title="Remove auto layout (flex)" aria-label="Remove flex"><svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M3.5 8h9" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" /></svg></button>{:else}<button class="icon-btn" data-action="flex" title="Add auto layout (flex) · Shift+A" aria-label="Add flex"><svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M8 3v10M3 8h10" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" /></svg></button>{/if}
    {/snippet}
    {#if flex}
      <div class="flex-row">
        <div class="align-grid" role="group" aria-label="Alignment">{#each alignCells as c (c.j + c.a)}<button data-action="align" data-j={c.j} data-a={c.a} class={c.on ? "on" : ""} title="{c.j} / {c.a}" aria-label="Align {c.j} / {c.a}"></button>{/each}</div>
        <div class="stack">
          <div class="seg"><button data-action="dir" data-dir="row" class={(st.flexDirection ?? fromClasses.flexDirection) !== "column" ? "on" : ""} title="Row"><svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M3 8h10M9.5 4.5L13 8l-3.5 3.5" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" /></svg><span>Row</span></button><button data-action="dir" data-dir="column" class={(st.flexDirection ?? fromClasses.flexDirection) === "column" ? "on" : ""} title="Column"><svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M8 3v10M4.5 9.5L8 13l3.5-3.5" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" /></svg><span>Column</span></button></div>
          <Fld label="Gap" key="gap" value={st.gap} placeholder={ph("gap", "0")} />
        </div>
      </div>
      <SidesFields kind="padding" styles={st} inherited={fromClasses} commit={commitStyles} />
      <div class="grid2"><label class="fld wide"><span>Wrap</span><select data-style="flexWrap"><option value={fromClasses.flexWrap === "wrap" ? "nowrap" : ""} selected={(st.flexWrap ?? fromClasses.flexWrap ?? "nowrap") !== "wrap"}>nowrap</option><option value="wrap" selected={(st.flexWrap ?? fromClasses.flexWrap) === "wrap"}>wrap</option></select></label></div>
    {/if}
  </Section>

  <FillsSection styles={boxStyles} inherited={boxInherited} attrs={n.attrs || {}} rootVars={m.rootCss.vars} title={texty ? "Background" : "Fill"} />

  <Section key="node-appearance" collapsible={false} title="Appearance">
    <div class="grid2"><label class="fld"><span>Opacity</span><input data-style="opacity" data-kind="percent" value={st.opacity == null && fromClasses.opacity != null ? "" : opacity} placeholder={fromClasses.opacity != null ? String(Math.round(h.num(fromClasses.opacity, 1) * 100)) : "100"}></label><label class="fld" title="Blend mode: how the layer mixes with what is behind it"><span>Blend</span><select data-style="mixBlendMode" aria-label="Blend mode">{#each blends as b (b)}<option value={b === "normal" ? "" : b} selected={(st.mixBlendMode || "") === (b === "normal" ? "" : b)}>{b === "normal" && fromClasses.mixBlendMode ? `normal (${fromClasses.mixBlendMode})` : b}</option>{/each}</select></label></div>
    <SidesFields kind="borderRadius" styles={st} inherited={fromClasses} commit={commitStyles} />
    <label class="check"><input type="checkbox" data-style="overflow" value="hidden" checked={(st.overflow ?? fromClasses.overflow) === "hidden" || (st.overflow ?? fromClasses.overflow) === "clip"} onchange={(e) => {
      e.stopPropagation();
      const on = (e.currentTarget as HTMLInputElement).checked;
      const clsClip = fromClasses.overflow === "hidden" || fromClasses.overflow === "clip";
      commitStyles({ overflow: on ? "hidden" : (clsClip ? "visible" : null) });
    }}> Clip content</label>
  </Section>

  <BorderSection styles={st} inherited={fromClasses} attrs={n.attrs || {}} rootVars={m.rootCss.vars} />
  <ShadowsSection value={st.boxShadow} inherited={fromClasses.boxShadow} attrs={n.attrs || {}} rootVars={m.rootCss.vars} />
  <ShadowsSection value={st.boxShadow} inherited={fromClasses.boxShadow} attrs={n.attrs || {}} rootVars={m.rootCss.vars} inner />
  <FilterSection styles={st} inherited={fromClasses} attrs={n.attrs || {}} />
  <MotionSection styles={st} inherited={fromClasses} definedKeyframes={m.definedKeyframes || []} />

  <Section key="node-other-styles" title="Other styles" open={false} info="Flex-shrink and min-size helpers (min-width: 0px lets flex items shrink below content width)">
    <div class="grid2">
      <Fld label="Min W" key="minWidth" value={st.minWidth} placeholder={ph("minWidth", "auto")} />
      <Fld label="Min H" key="minHeight" value={st.minHeight} placeholder={ph("minHeight", "auto")} />
    </div>
    <div class="grid2">
      <label class="check"><input type="checkbox" checked={st.minWidth === "0" || st.minWidth === "0px"} onchange={(e) => commitStyles({ minWidth: (e.currentTarget as HTMLInputElement).checked ? "0px" : null })}> min-w: 0px</label>
      <label class="check"><input type="checkbox" checked={st.minHeight === "0" || st.minHeight === "0px"} onchange={(e) => commitStyles({ minHeight: (e.currentTarget as HTMLInputElement).checked ? "0px" : null })}> min-h: 0px</label>
    </div>
  </Section>
{/if}

<SelectionColors layers={m.subtree} />

<Section key="node-classes" collapsible={false} id="layer-classes" title="Shared classes" meta={mine.length ? String(mine.length) : ""} info="Classes from the project's Styles. A layer with a class shares its look with every other layer using it; the fields above show this layer's own overrides.">
  {#snippet actions()}
    <button class="icon-btn" data-action="make-class" disabled={!classable} title={classable ? "Make a class from this layer's styles" : "This layer has no styles of its own to share"} aria-label="Make class from this layer's styles"><svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M8 3v10M3 8h10" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" /></svg></button>
  {/snippet}
  {#if mine.length}
    <div class="chips">{#each mine as c (c)}<span class="class-chip" title={summary(c)}>.{c}<button type="button" data-action="remove-class" data-class={c} title="Remove .{c}" aria-label="Remove .{c}"><svg width="10" height="10" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M4.5 4.5l7 7M11.5 4.5l-7 7" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" /></svg></button></span>{/each}</div>
  {/if}
  {#if avail.length}
    <div class="grid2"><label class="fld wide"><span>Add</span><select data-class-add value=""><option value="">Choose a class…</option>{#each avail as c (c)}<option value={c}>.{c}</option>{/each}</select></label></div>
  {:else if !mine.length}
    <div class="hint">None yet. Use + to make one from this layer's styles.</div>
  {/if}
</Section>

<Section key="node-layer" title="Layer" open={false}>
  <div class="grid2"><label class="fld wide"><span>Name</span><input data-field="name" value={n.name}></label></div>
  <div class="grid2">
    <label class="fld"><span>Tag</span><select data-field="tag">{#each h.TAGS as t (t)}<option selected={t === n.tag}>{t}</option>{/each}</select></label>
    {#if ab}<label class="fld off"><span>Pos</span><select data-style="position" disabled>{#each ["static", "relative", "absolute"] as p (p)}<option selected={(st.position || "static") === p}>{p}</option>{/each}</select></label>{/if}
  </div>
  {#if ab}
    <div class="grid2"><label class="fld wide"><span>Display</span><select data-style="display">{#each displays as [v, l] (v)}<option value={v} selected={(st.display || "") === v}>{displayLabel(v, l)}</option>{/each}</select></label></div>
  {/if}
  <div class="sub-h">Raw CSS
    <button type="button" class="link-toggle" data-action="toggle-css-json">{m.cssJsonOpen ? "Collapse" : "Expand"}<svg width="10" height="10" viewBox="0 0 12 12" fill="none" style="transform:rotate({m.cssJsonOpen ? 180 : 0}deg)"><path d="M3.5 4.75L6 7.25l2.5-2.5" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" /></svg></button>
  </div>
  {#if m.cssJsonOpen}
    <div class="hint">Empty <code>""</code> or <code>null</code> removes a property · <kbd>Ctrl+Enter</kbd> applies</div>
    <textarea class="code" id="css-json" spellcheck="false" value={JSON.stringify(st, null, 2)}></textarea>
    <button class="btn subtle" data-action="apply-css" style="width:100%">Apply CSS</button>
  {/if}
</Section>
