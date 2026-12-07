<script lang="ts">
  // Screen, for an artboard: watch, phone, tablet, desktop and TV sizes (Chrome DevTools' devices among them), and
  // social posts, slides and print pages, found by group or by search. Picking one resizes the artboard (the rotate button keeps it in landscape); "Fit height"
  // grows it with its content; "Preview at" renders it at another device's width to check its @media rules without
  // changing its saved size. The buttons use the inspector's preset-size action, so a resize is one undo step.
  import { weft } from "../../lib/bridge.svelte.ts";
  import Section from "./Section.svelte";
  import { DEVICES, matchDevice, previewWidths } from "../../lib/devices.ts";

  let { id, width, height, previewWidth }: { id: string, width: unknown, height: unknown, previewWidth: number | null } = $props();
  const n = (v: unknown) => { const x = Number.parseFloat(String(v ?? "")); return Number.isFinite(x) ? Math.round(x) : null; };
  const w = $derived(n(width));
  const h = $derived(n(height));
  const fitH = $derived(String(height ?? "").trim() === "fit-content");
  const match = $derived(w != null && h != null ? matchDevice(w, h) : null);
  const landscape = $derived(!!match?.landscape);
  // The group shown: the one picked for this artboard, else the one its size belongs to.
  const autoGroup = $derived(DEVICES.find((g) => g.devices.some((d) => d.name === match?.device.name))?.group ?? (w == null ? "Phone" : w >= 1200 ? "Desktop" : w >= 600 ? "Tablet" : w < 260 ? "Watch" : "Phone"));
  let picked = $state<{ id: string, group: string } | null>(null);
  const group = $derived(picked?.id === id ? picked.group : autoGroup);
  let query = $state("");
  const q = $derived(query.trim().toLowerCase());
  const rows = $derived(q
    ? DEVICES.flatMap((g) => g.devices).filter((d) => d.name.toLowerCase().includes(q) || `${d.w}×${d.h}`.includes(q) || `${d.w}x${d.h}`.includes(q))
    : DEVICES.find((g) => g.group === group)!.devices);
  // Width only for the picked size in landscape: the device's long side becomes the width.
  const size = (d: { w: number, h: number }) => (landscape && d.w < d.h ? { w: d.h, h: d.w } : d);
  const widths = previewWidths();
</script>

<Section key="node-screen" title="Screen" collapsible={false} meta={match ? match.device.name : ""} info="Device and format sizes (Chrome DevTools' devices among them). Pick one to resize this artboard, or preview it at a device's width to check its @media rules.">
  <div class="screen-tools">
    <label class="fld screen-search"><svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><circle cx="7" cy="7" r="4.5" stroke="currentColor" stroke-width="1.5" /><path d="M10.5 10.5L14 14" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" /></svg><input type="search" placeholder="Search devices" aria-label="Search devices" bind:value={query} data-screen-search></label>
    <button type="button" class="icon-btn" data-action="preset-size" data-w={h ?? ""} data-h={w ?? ""} disabled={fitH || w == null || h == null} class:on={landscape} title={landscape ? "Portrait" : "Landscape"} aria-label="Rotate screen"><svg width="13" height="13" viewBox="0 0 16 16" fill="none" aria-hidden="true"><rect x="5" y="2" width="6" height="10" rx="1.2" stroke="currentColor" stroke-width="1.4" /><path d="M2.5 9.5a5.5 5.5 0 0 0 5 4.5l-1-1.2M13.5 6.5" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round" /></svg></button>
  </div>
  {#if !q}
    <div class="chips compact screen-groups" role="tablist" aria-label="Device type">
      {#each DEVICES as g (g.group)}<button type="button" role="tab" class="chip" aria-selected={group === g.group} class:on={group === g.group} data-screen-group={g.group} onclick={() => (picked = { id, group: g.group })}>{g.group}</button>{/each}
    </div>
  {/if}
  <div class="screen-list">
    {#each rows as d (d.name)}
      {@const s = size(d)}
      <button type="button" class="screen-row" class:on={match?.device.name === d.name} data-action="preset-size" data-w={s.w} data-h={s.h} data-device={d.name} title={`Resize to ${s.w}×${s.h}`}><span class="screen-name">{d.name}</span><span class="screen-dim">{s.w}×{s.h}</span></button>
    {:else}
      <div class="screen-empty">No device matches “{query.trim()}”</div>
    {/each}
  </div>
  <div class="grid2">
    <button type="button" class="chip screen-fit" class:on={fitH} data-action="preset-size" data-w="" data-h={fitH ? (match ? match.device.h : 900) : "fit-content"} title="Grow the artboard's height with its content">Fit height</button>
    <label class="fld" title="Render the artboard at another width to check its @media rules; its saved size doesn't change"><span>Preview</span><select data-preview-width aria-label="Preview at width" value={previewWidth == null ? "" : String(previewWidth)} onchange={(e) => { const v = (e.currentTarget as HTMLSelectElement).value; weft.setViewportOverride(id, v ? Number(v) : null); }}>
      <option value="">Actual</option>
      {#each widths as pw (pw.w)}<option value={String(pw.w)} title={pw.names.join(", ")}>{pw.w} · {pw.names[0]}{pw.names.length > 1 ? ` +${pw.names.length - 1}` : ""}</option>{/each}
    </select></label>
  </div>
</Section>
