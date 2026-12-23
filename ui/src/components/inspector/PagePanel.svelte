<script lang="ts">
  // Inspector when nothing is selected, kept short like Figma's page panel: the page background and the project's
  // styles up front; the CSS editor, fonts and shortcuts in sections that open on demand.
  // Export lives in the Export menu (top right) and agent setup in Settings → MCP (the MCP chip at the bottom left).
  // Fields and buttons keep their ids / data-* attributes and are passed by Inspector.svelte to the editor engine.
  import type { FontEntry } from "../../editor/state.ts";
  import type { SingleModel } from "../../editor/inspector.ts";
  import { weft } from "../../lib/bridge.svelte.ts";
  import ColorFld from "./ColorFld.svelte";
  import Section from "./Section.svelte";


  let { m }: { m: SingleModel } = $props();
  const h = weft.h;
  const root = $derived(m.page);
  // "#eef2f6" is the stored marker for the default canvas, which is drawn as --stage (#141417), not as that colour.
  const bg = $derived((root.styles.backgroundColor || "#eef2f6").toLowerCase());
  const surfaces = [["#eef2f6", "Default"], ["#ffffff", "White"], ["#282828", "Dark"]];
  const fontMeta = (f: FontEntry) => (f.source === "upload"
    ? `${f.weightRange ? f.weightRange.join("–") : f.weight}${f.style === "italic" ? " italic" : ""} · ${f.format}`
    : f.builtin ? "built-in" : "Google");
  const fontStyle = (f: FontEntry) => `font-family:${h.fontStack(f.family)}${f.source === "upload" ? `;font-weight:${f.weight};font-style:${f.style}` : ""}`;
  // Icons, tokens and styles from another project (../../editor/designsystem.ts). Recomputed with each inspector render.
  const ic = $derived.by(() => { void m; return weft.iconsModel(); });
  function pick(e: Event, run: (files: FileList) => unknown) {
    e.stopPropagation(); // not a style field: the inspector's change handler must not see it
    const input = e.target as HTMLInputElement;
    if (input.files?.length) run(input.files);
    input.value = "";
  }
  function iconMenu(e: MouseEvent, name: string) {
    e.preventDefault();
    weft.showMenu({ x: e.clientX, y: e.clientY, items: [
      { act: "insert", label: "Insert", disabled: !ic.canInsert },
      { act: "copy", label: "Copy tag for write_html" },
      "sep",
      { act: "delete", label: "Delete icon", danger: true },
    ], run: (act) => {
      if (act === "insert") weft.insertIcon(name);
      else if (act === "copy") weft.copyText(`<icon name="${name}" />`, "Copied icon tag");
      else if (act === "delete") weft.deleteIcon(name);
    } });
  }
  const shortcuts = [["Command palette", "Ctrl K"], ["Select / Hand", "V / H"], ["Frame / Rect / Ellipse", "F / R / O"], ["Line / Pen / Pencil", "L / P / B"],
    ["Text / Comment", "T / C"], ["Pan", "Space + drag"],
    ["Fit / Selection / 100%", "Shift 1 / 2 / 0"], ["Parent / child", "Esc / Enter"], ["Duplicate / Delete", "Ctrl D / Del"], ["Preview screen", "Shift P"],
    ["Undo / Redo", "Ctrl Z / Ctrl Shift Z"], ["Add flex / Snap", "Shift A / Shift G"], ["Smart guides", "Alt Shift G"],
    ["Forward / Backward", "Ctrl ] / Ctrl ["], ["Front / Back", "Ctrl Alt ] / Ctrl Alt ["], ["Flip H / V", "Shift H / Shift V"], ["Swap fill / stroke", "Shift X"],
    ["Copy HTML / Hide UI", "Ctrl C / Ctrl \\"],
    ["Next / previous tab", weft.isDesktop() ? "Ctrl Tab / Ctrl Shift Tab" : "Ctrl PgDn / Ctrl PgUp"],
    ...(weft.isDesktop() ? [["Tab 1–9 / New / Close", "Ctrl 1–9 / Ctrl T / Ctrl W"]] : [])];
</script>

<Section key="page" title="Page" collapsible={false}>
  <div class="surface-row">
    <div class="surface-fld"><ColorFld key="backgroundColor" value={bg === "#eef2f6" ? "" : root.styles.backgroundColor} placeholder="#141417" attr="data-page" fallback="#141417" /></div>
    {#each surfaces as [c, label] (c)}
      <button type="button" class="surface-sw" class:on={bg === c || (c === "#eef2f6" && !root.styles.backgroundColor)} style="background:{c === '#eef2f6' ? 'var(--stage)' : c}" data-action="page-bg" data-bg={c} title="{label} canvas" aria-label="{label} canvas"></button>
    {/each}
  </div>
</Section>

<Section key="page-icons" title="Icons" meta={ic.icons.length ? `${ic.icons.length}` : ""} info="SVG icons for this project. Click one to place it in the selected artboard; agents use them as <icon name=…/>." open={false}>
  {#if ic.icons.length}
    <div class="icon-grid">
      {#each ic.icons as i (i.name)}
        <button type="button" class="icon-tile" data-icon={i.name} title="{i.name} · click to insert" disabled={!ic.canInsert} onclick={() => weft.insertIcon(i.name)} oncontextmenu={(e) => iconMenu(e, i.name)}>
          <span class="icon-art" aria-hidden="true">{@html i.svg}</span><span class="icon-nm">{i.name}</span>
        </button>
      {/each}
    </div>
  {:else}
    <div class="hint">No icons yet. Add .svg files; each one is named after its file.</div>
  {/if}
  <label class="btn subtle" style="width:100%"><svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M8 3v10M3 8h10" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" /></svg>Add SVG…<input type="file" id="icon-file" accept=".svg,image/svg+xml" multiple hidden onchange={(e) => pick(e, (f) => weft.addIconFiles(f))}></label>
</Section>

<Section key="page-fonts" title="Fonts" meta="{m.fontLib.length} in library" open={false}>
  <div class="font-list">{#each m.fontLib as f (f.id || f.family)}<div class="font-row"><span class="fam" style={fontStyle(f)}>{f.family}</span>
    <span class="meta">{fontMeta(f)}</span>
    {#if !f.builtin}<button class="icon-btn" data-action="remove-font" data-id={f.id} title="Remove {f.family}" aria-label="Remove {f.family}"><svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M4.5 4.5l7 7M11.5 4.5l-7 7" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" /></svg></button>{/if}</div>{/each}</div>
  <label class="fld"><span>Google</span><input id="google-family" placeholder="Family, e.g. Plus Jakarta"></label>
  <div class="btnrow">
    <button class="btn" data-action="add-google"><svg width="12" height="12" viewBox="0 0 16 16" fill="none"><path d="M8 3v10M3 8h10" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" /></svg>Google Font</button>
    <label class="btn subtle"><svg width="12" height="12" viewBox="0 0 16 16" fill="none"><path d="M8 10.5v-8M4.5 5.5L8 2l3.5 3.5M3 13.5h10" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" /></svg>Upload…<input type="file" id="font-file" accept=".woff2,.woff,.ttf,.otf" multiple hidden></label>
  </div>
</Section>

<Section key="page-shortcuts" title="Keyboard shortcuts" open={false}>
  {#each shortcuts as [a, b] (a)}<div class="kv"><span>{a}</span><b>{b}</b></div>{/each}
</Section>
