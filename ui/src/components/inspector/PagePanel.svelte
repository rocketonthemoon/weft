<script lang="ts">
  // Inspector when nothing is selected, kept short like Figma's page panel: the page background and the project's
  // styles up front; the CSS editor, fonts, agent connection, export and shortcuts in sections that open on demand.
  // Fields and buttons keep their ids / data-* attributes and are passed by Inspector.svelte to the editor engine.
  import type { FontEntry } from "../../editor/state.ts";
  import type { SingleModel } from "../../editor/inspector.ts";
  import { WeftRootCss } from "../../lib/root-css.ts";
  import { weft } from "../../lib/bridge.svelte.ts";
  import ColorFld from "./ColorFld.svelte";
  import Section from "./Section.svelte";


  let { m }: { m: SingleModel } = $props();
  const h = weft.h;
  const root = $derived(m.page);
  const bg = $derived((root.styles.backgroundColor || "#eef2f6").toLowerCase());
  const vars = $derived(Object.entries(m.rootCss.vars));
  const nClasses = $derived(m.definedClasses.length);
  const nRules = $derived(m.rootCss.rules.length);
  const counts = $derived(`${vars.length} variable${vars.length === 1 ? "" : "s"} · ${nClasses} class${nClasses === 1 ? "" : "es"} · ${nRules} rule${nRules === 1 ? "" : "s"}`);
  const surfaces = [["#eef2f6", "Light"], ["#ffffff", "White"], ["#282828", "Dark"]];
  const cssOpen = $derived(m.rootCssOpen);
  const stylesInfo = "Shared by every screen: layers use var(--name) and these classes, so an edit here restyles them everywhere. Nesting (&:hover, & .title), states and @media work; on the canvas, width queries follow each artboard's width. Ctrl+Enter applies.";
  const isColor = (v: string) => /^(#[0-9a-f]{3,8}|rgba?\(|hsla?\()/i.test(h.resolveVars(v).trim());
  const rootCssPlaceholder = ":root {\n  --color-primary: #0000ff;\n  --space-4: 16px;\n}\n\n.card {\n  padding: var(--space-4);\n}";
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
  function importFrom(e: MouseEvent) {
    const others = weft.otherProjects();
    const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
    weft.showMenu({ x: r.left, y: r.bottom + 4,
      items: others.length ? others.map((p) => ({ act: p.id, label: p.name })) : [{ act: "none", label: "No other projects", disabled: true }],
      run: async (id) => {
        if (await weft.confirm("Copy its variables and classes into this project? Ones with the same name are replaced; the rest stay.", { title: "Import styles", okText: "Import" })) weft.importStylesFrom(id);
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
    <div class="surface-fld"><ColorFld key="backgroundColor" value={root.styles.backgroundColor} placeholder="#eef2f6" attr="data-page" fallback="#eef2f6" /></div>
    {#each surfaces as [c, label] (c)}
      <button type="button" class="surface-sw" class:on={bg === c || (c === "#eef2f6" && !root.styles.backgroundColor)} style="background:{c}" data-action="page-bg" data-bg={c} title="{label} canvas" aria-label="{label} canvas"></button>
    {/each}
  </div>
</Section>

<Section key="page-styles" id="root-css-sec" title="Styles" meta={counts} info={stylesInfo}>
  {#if vars.length}
    <div class="var-list">{#each vars.slice(0, 16) as [k, v] (k)}<div class="var-row">{#if isColor(v)}<span class="sw" style="background:{h.resolveVars(v)}"></span>{/if}<span>{k}</span><span class="vv" title={v}>{v}</span></div>{/each}{#if vars.length > 16}<div class="hint">+{vars.length - 16} more in the CSS</div>{/if}</div>
  {/if}
  {#if nClasses}
    <div class="class-list">{#each m.definedClasses as c (c)}<span class="class-chip plain">.{c}</span>{/each}</div>
  {/if}
  {#if !vars.length && !nClasses}<div class="hint">No variables or classes yet.</div>{/if}
  <button type="button" class="link-toggle" data-action="toggle-root-css" aria-expanded={cssOpen}>{cssOpen ? "Hide CSS" : "Edit CSS"}<svg width="10" height="10" viewBox="0 0 12 12" fill="none" style="transform:rotate({cssOpen ? 180 : 0}deg)"><path d="M3.5 4.75L6 7.25l2.5-2.5" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" /></svg></button>
  <div class="css-edit" hidden={!cssOpen}>
    <textarea class="code root-css" id="root-css" spellcheck="false" wrap="off" aria-label="Root CSS" placeholder={rootCssPlaceholder} value={WeftRootCss.toText(m.rootCss)}></textarea>
    <button class="btn subtle" data-action="apply-root-css" style="width:100%">Apply root CSS <kbd>Ctrl+Enter</kbd></button>
  </div>
  <div class="sub-h">Import / export</div>
  <div class="btnrow ds-row">
    <label class="btn subtle" title="Add the variables in a W3C design tokens .json file"><svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M8 10.5v-8M4.5 5.5L8 2l3.5 3.5M3 13.5h10" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" /></svg>Tokens…<input type="file" id="tokens-file" accept=".json,application/json" hidden onchange={(e) => pick(e, (f) => weft.importTokensFile(f[0]))}></label>
    <button type="button" class="btn subtle" data-ds="export-tokens" title="Download the variables as W3C design tokens" onclick={() => weft.exportTokens()}><svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M8 2.5v8M4.5 7.5L8 11l3.5-3.5M3 13.5h10" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" /></svg>Tokens</button>
    <button type="button" class="btn subtle" data-ds="import-project" aria-haspopup="menu" title="Copy another project's variables and classes" onclick={importFrom}>From project…</button>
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

<Section key="page-agent" title="Connect an agent" open={false}>
  <div class="mono">{m.mcpUrl}</div>
  <div class="mono" id="mcp-cmd" hidden>claude mcp add --transport http weft {m.mcpUrl}</div>
  <button class="btn" data-action="copy-mcp" style="width:100%"><svg width="12" height="12" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4"><rect x="5" y="5" width="8.5" height="8.5" rx="1.5" /><path d="M11 5V3.5A1 1 0 0010 2.5H3.5a1 1 0 00-1 1V10a1 1 0 001 1H5" /></svg>Copy Claude Code command</button>
</Section>

<Section key="page-export" title="Export" open={false}>
  <div class="sub-h">Project · .zip</div>
  <div class="btnrow">
    <button class="btn primary" data-action="export-zip" data-format="html">HTML</button>
    <button class="btn" data-action="export-zip" data-format="jsx">JSX</button>
    <button class="btn" data-action="export-zip" data-format="both">Both</button>
  </div>
  <div class="sub-h">This page</div>
  <div class="btnrow"><button class="btn" data-action="copy" data-format="html">Copy HTML + CSS</button><button class="btn" data-action="copy" data-format="jsx">Copy JSX</button></div>
</Section>

<Section key="page-shortcuts" title="Keyboard shortcuts" open={false}>
  {#each shortcuts as [a, b] (a)}<div class="kv"><span>{a}</span><b>{b}</b></div>{/each}
</Section>
