<script lang="ts">
  // Export menu (#export-menu): pick a format (code, PNG, PDF, video or the whole project), then its options.
  // The editor engine (src/editor) opens and closes it; this reads the scope summary when it opens and runs the actions.
  import { flushSync } from "svelte";
  import { weft } from "../lib/bridge.svelte.ts";

  type PreviewPart = { k: string, val: string[], comma: string, len: number };

  let m = $state.raw(((null) as ReturnType<typeof import("../lib/bridge.svelte.ts").weft["exportMenu"]>));
  // Format first; then only that format's options. The other panels stay mounted, so their settings are kept.
  const FORMATS = [["code", "Code"], ["png", "PNG"], ["pdf", "PDF"], ["video", "Video"], ["project", "Project"]] as const;
  type Format = typeof FORMATS[number][0];
  let format = $state<Format>("code");
  let codeOf = $state<"selection" | "page">("selection");
  function formatKeys(e: KeyboardEvent) {
    const step = e.key === "ArrowRight" ? 1 : e.key === "ArrowLeft" ? -1 : 0;
    if (!step) return;
    e.preventDefault();
    const at = FORMATS.findIndex(([id]) => id === format);
    format = FORMATS[(at + step + FORMATS.length) % FORMATS.length][0];
    document.getElementById(`exp-tab-${format}`)?.focus();
  }
  let zipFmt = $state("html");
  let pngScale = $state(2);
  let scope = $state("page");
  let includeShaders = $state(false);
  let videoFps = $state(30);
  let videoDuration = $state(0);
  let videoScale = $state(1);
  let videoLoop = $state(true);
  let videoMode = $state<"separate" | "combined">("separate");
  const project = $derived(Boolean(m?.frames.scopes) && scope === "project");
  const frameCount = $derived(project ? (m?.frames.projectCount ?? 0) : (m?.frames.count ?? 0));
  weft.events.addEventListener("export-menu", () => { m = weft.exportMenu(); flushSync(); });

  const NUM = /^-?\d+(?:\.\d+)?$/;
  // The selection's first styles as a JSX-ish preview, wrapped at ~44 characters. Each part: [kind, text].
  function preview(node: { tag: string, styles?: Record<string, unknown> }) {
    const entries = Object.entries(node.styles || {}).slice(0, 6);
    const parts = entries.map(([k, v], i) => {
      const s = String(v ?? "").trim();
      const pxv = /^(-?\d+(?:\.\d+)?)px$/.exec(s);
      const val = typeof v === "number" ? ["n", String(v)] : pxv ? ["n", pxv[1]] : NUM.test(s) ? ["n", s] : ["s", JSON.stringify(String(v ?? ""))];
      const comma = i < entries.length - 1 ? "," : "";
      return { k, val, comma, len: `${k}: ${val[1]}${comma}`.length };
    });
    const lines: PreviewPart[][] = [];
    let line: PreviewPart[] = [];
    let len = 0;
    for (const p of parts) {
      if (line.length && len + 1 + p.len > 44) { lines.push(line); line = [p]; len = p.len; }
      else { line.push(p); len += (line.length > 1 ? 1 : 0) + p.len; }
    }
    if (line.length) lines.push(line);
    return lines;
  }
  const VIDEO_DURATIONS: readonly [number, string][] = [[0, "Auto"], [3, "3s"], [5, "5s"], [10, "10s"]];
  const lines = $derived(m?.sel ? preview(m.sel.node) : []);

  function run(act: string) {
    weft.closeExportMenu();
    weft.exportAction(act, zipFmt, pngScale, project ? "project" : "page", includeShaders, {
      fps: videoFps,
      duration: videoDuration,
      scale: videoScale,
      loop: videoLoop,
      mode: videoMode,
    });
  }
</script>

{#snippet scopes()}
  {#if m?.frames.scopes}
    <div class="seg" role="group" aria-label="Export scope">
      {#each [["page", "This page"], ["project", "All pages"]] as [v, label] (v)}<button type="button" data-exp-scope={v} class={scope === v ? "on" : ""} aria-pressed={scope === v} onclick={() => (scope = v)}>{label}</button>{/each}
    </div>
  {/if}
{/snippet}

{#if m}
  <div class="exp-formats" role="tablist" aria-label="Export format">
    {#each FORMATS as [id, label] (id)}
      <button type="button" role="tab" id="exp-tab-{id}" data-exp-format={id} aria-controls="exp-panel-{id}" aria-selected={format === id} tabindex={format === id ? 0 : -1} class:on={format === id} onclick={() => (format = id)} onkeydown={formatKeys}>{label}</button>
    {/each}
  </div>
  <div class="exp-scope" role="tabpanel" id="exp-panel-code" aria-labelledby="exp-tab-code" hidden={format !== "code"}>
    {#if m.sel}
      <div class="seg" role="group" aria-label="What to copy">
        {#each [["selection", "Selection"], ["page", "Whole page"]] as const as [v, label] (v)}<button type="button" data-exp-code-of={v} class={codeOf === v ? "on" : ""} aria-pressed={codeOf === v} onclick={() => (codeOf = v)}>{label}</button>{/each}
      </div>
      <div class="exp-part" hidden={codeOf !== "selection"}>
        <div class="exp-scope-h"><span class="sel-nm">{m.sel.name}</span></div>
      <pre class="exp-code"><span class="t">&lt;{m.sel.node.tag}</span> style={"{{"}{#if !lines.length} <span class="cmdk-dim">/* no styles */</span> {"}}"}<span class="t">&gt;</span>{:else}{"\n"}{#each lines as line, li}{"  "}{#each line as p, pi}{pi ? " " : ""}{p.k}: <span class={p.val[0]}>{p.val[1]}</span>{p.comma}{/each}{#if li < lines.length - 1}{"\n"}{:else} {"}}"}<span class="t">&gt;</span>{/if}{/each}{/if}</pre>
        <div class="btnrow">
          <button type="button" class="btn primary" data-exp="copy-sel-html" onclick={() => run("copy-sel-html")}><span>Copy HTML + CSS</span><span class="exp-kbd">Ctrl C</span></button>
          <button type="button" class="btn" data-exp="copy-sel-jsx" onclick={() => run("copy-sel-jsx")}>Copy JSX</button>
        </div>
      </div>
    {/if}
    <div class="exp-part" hidden={Boolean(m.sel) && codeOf === "selection"}>
      <div class="exp-scope-h"><span class="exp-meta">{m.page}</span></div>
      <div class="btnrow">
        <button type="button" class="btn primary" data-exp="copy-page-html" onclick={() => run("copy-page-html")}>Copy HTML + CSS</button>
        <button type="button" class="btn" data-exp="copy-page-jsx" onclick={() => run("copy-page-jsx")}>Copy JSX</button>
      </div>
    </div>
  </div>
  <div class="exp-scope" role="tabpanel" id="exp-panel-png" aria-labelledby="exp-tab-png" hidden={format !== "png"}>
    <div class="exp-scope-h"><span class="exp-meta">{project ? m.frames.projectLabel : m.frames.label}</span></div>
    {@render scopes()}
    <div class="seg" role="group" aria-label="PNG scale">
      {#each [1, 2, 3] as sc (sc)}<button type="button" data-exp-scale={sc} class={pngScale === sc ? "on" : ""} aria-pressed={pngScale === sc} onclick={() => (pngScale = sc)}>{sc}×</button>{/each}
    </div>
    <button type="button" class="btn primary" data-exp="download-png" disabled={!frameCount} onclick={() => run("download-png")}><svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M8 2.5v8M4.5 7.5L8 11l3.5-3.5M3 13.5h10" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" /></svg>Download PNG{frameCount > 1 ? "s" : ""}</button>
  </div>
  <div class="exp-scope" role="tabpanel" id="exp-panel-pdf" aria-labelledby="exp-tab-pdf" hidden={format !== "pdf"}>
    <div class="exp-scope-h"><span class="exp-meta">{project ? m.frames.projectLabel : m.frames.label}</span></div>
    {@render scopes()}
    <p class="exp-note">One PDF, a page per artboard.</p>
    <button type="button" class="btn primary" data-exp="download-pdf" disabled={!frameCount} onclick={() => run("download-pdf")}><svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M8 2.5v8M4.5 7.5L8 11l3.5-3.5M3 13.5h10" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" /></svg>Download PDF</button>
  </div>
  <div class="exp-scope" role="tabpanel" id="exp-panel-video" aria-labelledby="exp-tab-video" hidden={format !== "video"}>
    <div class="exp-scope-h"><span class="exp-meta">WebM · {project ? m.frames.projectLabel : m.frames.label}</span></div>
    {@render scopes()}
    {#if frameCount > 1}
      <div class="seg" role="group" aria-label="Video export mode">
        <button type="button" data-exp-video-mode="separate" class={videoMode === "separate" ? "on" : ""} aria-pressed={videoMode === "separate"} onclick={() => (videoMode = "separate")}>Separate (.zip)</button>
        <button type="button" data-exp-video-mode="combined" class={videoMode === "combined" ? "on" : ""} aria-pressed={videoMode === "combined"} onclick={() => (videoMode = "combined")}>Combined reel</button>
      </div>
    {/if}
    <div class="exp-video-row">
      <div class="seg" role="group" aria-label="Video duration">
        {#each VIDEO_DURATIONS as [d, lbl] (d)}<button type="button" data-exp-video-dur={d} class={videoDuration === d ? "on" : ""} aria-pressed={videoDuration === d} onclick={() => (videoDuration = d)}>{lbl}</button>{/each}
      </div>
      <div class="seg" role="group" aria-label="Video FPS">
        {#each [24, 30, 60] as f (f)}<button type="button" data-exp-video-fps={f} class={videoFps === f ? "on" : ""} aria-pressed={videoFps === f} onclick={() => (videoFps = f)}>{f}fps</button>{/each}
      </div>
    </div>
    <div class="exp-video-opts">
      <div class="seg" role="group" aria-label="Video scale">
        {#each [1, 2] as sc (sc)}<button type="button" data-exp-video-scale={sc} class={videoScale === sc ? "on" : ""} aria-pressed={videoScale === sc} onclick={() => (videoScale = sc)}>{sc}×</button>{/each}
      </div>
      <label class="exp-check" title="Align auto-detected duration to repeating animation cycles">
        <input type="checkbox" data-exp-video-loop bind:checked={videoLoop}> Loop
      </label>
    </div>
    <button type="button" class="btn primary" data-exp="download-video" disabled={!frameCount} onclick={() => run("download-video")}><svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M8 2.5v8M4.5 7.5L8 11l3.5-3.5M3 13.5h10" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" /></svg>Download video</button>
  </div>
  <div class="exp-scope subtle" role="tabpanel" id="exp-panel-project" aria-labelledby="exp-tab-project" hidden={format !== "project"}>
    <div class="exp-scope-h"><span class="exp-meta">{m.project}</span></div>
    <div class="seg" role="group" aria-label="Code format">
      {#each ["html", "jsx", "both"] as f (f)}<button type="button" data-exp-fmt={f} class={zipFmt === f ? "on" : ""} aria-pressed={zipFmt === f} onclick={() => (zipFmt = f)}>{f === "both" ? "Both" : f.toUpperCase()}</button>{/each}
    </div>
    <label class="check exp-shader-opt" title="Include standalone WebGL shader runtime in HTML exports">
      <input type="checkbox" data-exp-shaders bind:checked={includeShaders}> Include WebGL shaders
    </label>
    <button type="button" class="btn primary" data-exp="download-zip" onclick={() => run("download-zip")}><svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M8 2.5v8M4.5 7.5L8 11l3.5-3.5M3 13.5h10" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" /></svg>Download {m.slug}.zip</button>
  </div>
{/if}
