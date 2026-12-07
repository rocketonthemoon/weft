<script lang="ts">
  // Fills, as Sketch and Figma list them: top fill first, + adds one, − removes it, and each is Solid, Linear or
  // Radial (with its colour stops and opacities), or an image an agent placed. They are the layer's background layers:
  // the bottom solid fill stays background-color, the rest go to background-image (see fillStyles in lib/cssfx.ts),
  // committed together through a hidden data-styles field so the editor engine saves them as one change.
  // A background the fields can't show (sizes, positions, repeats) keeps the raw CSS field.
  import { weft } from "../../lib/bridge.svelte.ts";
  import Section from "./Section.svelte";
  import Fld from "./Fld.svelte";
  import FxColor from "./FxColor.svelte";
  import { NEW_FILL, convertFill, fillLayerCss, fillStyles, parseFills, type Fill, type Stop } from "../../lib/cssfx.ts";

  type Styles = { background?: unknown, backgroundImage?: unknown, backgroundColor?: unknown };
  let { styles, inherited }: { styles: Styles, inherited: Styles } = $props();
  const has = (s: Styles) => [s.background, s.backgroundImage, s.backgroundColor].some((v) => v != null && String(v).trim() !== "");
  const own = $derived(has(styles));
  const classHas = $derived(has(inherited));
  const fills = $derived(parseFills(own ? styles : inherited));
  const kinds = [["solid", "Solid"], ["linear", "Linear"], ["radial", "Radial"]] as const;
  let hidden = $state<HTMLInputElement | null>(null);

  function commit(list: Fill[]) {
    if (!hidden) return;
    hidden.value = JSON.stringify(fillStyles(list, classHas));
    hidden.dispatchEvent(new Event("change", { bubbles: true }));
  }
  const all = () => fills || [];
  const set = (i: number, f: Fill) => commit(all().map((x, j) => (j === i ? f : x)));
  const add = () => commit([{ ...NEW_FILL }, ...all()]);
  const remove = (i: number) => commit(all().filter((_, j) => j !== i));
  const move = (i: number, by: number) => {
    const list = [...all()];
    const j = i + by;
    if (j < 0 || j >= list.length) return;
    [list[i], list[j]] = [list[j], list[i]];
    commit(list);
  };
  const setStops = (i: number, f: Fill, stops: Stop[]) => { if (f.kind === "linear" || f.kind === "radial") set(i, { ...f, stops }); };
  function addStop(i: number, f: Fill) {
    if (f.kind !== "linear" && f.kind !== "radial") return;
    const s = [...f.stops].sort((a, b) => a.pos - b.pos);
    // The new stop goes in the widest gap, with the colour of the stop before it.
    let at = 0;
    for (let k = 1; k < s.length; k++) if (s[k].pos - s[k - 1].pos > s[at + 1].pos - s[at].pos) at = k - 1;
    const stop = { color: s[at].color, pos: Math.round((s[at].pos + s[at + 1].pos) / 2) };
    setStops(i, f, [...s.slice(0, at + 1), stop, ...s.slice(at + 1)]);
  }
  function number(el: HTMLInputElement, min: number, max: number, fallback: number): number | null {
    const n = Number(el.value.replace(/[%°]|deg/g, "").trim());
    if (!Number.isFinite(n)) {
      weft.toast(`“${el.value.trim()}” isn't a number`, { ms: 3000 });
      el.value = String(fallback);
      return null;
    }
    return Math.max(min, Math.min(max, n));
  }
  function step(e: KeyboardEvent, apply: (n: number) => void) {
    if (e.key !== "ArrowUp" && e.key !== "ArrowDown") return;
    const el = e.currentTarget as HTMLInputElement;
    const n = Number(el.value.replace(/[%°]/g, ""));
    if (!Number.isFinite(n)) return;
    e.preventDefault();
    e.stopPropagation();
    apply(n + (e.key === "ArrowUp" ? 1 : -1) * (e.shiftKey ? 10 : 1));
  }
  // The preview bar always runs left to right so the stops sit where their positions say.
  const preview = (f: Fill) => (f.kind === "linear" || f.kind === "radial" ? fillLayerCss({ kind: "linear", angle: 90, stops: f.stops }) : "");
</script>

{#if fills === null}
  <Section key="node-fill" title="Fill" collapsible={false} info="This background uses CSS the fields can't show (sizes, positions or repeats), so it is edited as text">
    <div class="grid2"><Fld label="CSS" key="background" value={styles.background ?? styles.backgroundImage} placeholder={String(inherited.background ?? inherited.backgroundImage ?? "none")} mono wide /></div>
  </Section>
{:else}
  <Section key="node-fill" title="Fill" collapsible={false} meta={!own && fills.length ? "from class" : ""}>
    {#snippet actions()}
      <button type="button" class="icon-btn" data-fx-add="fill" title="Add a fill" aria-label="Add fill" onclick={add}><svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M8 3v10M3 8h10" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" /></svg></button>
    {/snippet}
    <input type="hidden" data-styles bind:this={hidden}>
    {#each fills as f, i (i)}
      <div class="fx-item" class:inherited={!own} data-fx-fill={i} data-kind={f.kind}>
        {#if f.kind === "image"}
          <div class="fx-line">
            <label class="fld fx-color-fld" title={f.css}><span class="swatch fx-img-swatch" style={`background:${f.css} center/cover`}></span><input aria-label="Image" value={f.css} readonly data-mono=""></label>
            <button type="button" class="icon-btn" data-fx-remove title="Remove" aria-label="Remove fill" onclick={() => remove(i)}><svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M3.5 8h9" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" /></svg></button>
          </div>
        {:else}
          <div class="fx-line">
            <label class="fld fx-kind"><select aria-label="Fill type" data-fx="kind" value={f.kind} onchange={(e) => set(i, convertFill(f, (e.currentTarget as HTMLSelectElement).value as Fill["kind"]))}>
              {#each kinds as [k, label] (k)}<option value={k}>{label}</option>{/each}
            </select></label>
            {#if f.kind === "solid"}
              <span class="fx-spacer"></span>
            {:else if f.kind === "linear"}
              <label class="fld fx-angle" title="Angle"><span>∠</span><input data-fx="angle" value={String(Math.round(f.angle))} onchange={(e) => { const n = number(e.currentTarget as HTMLInputElement, -3600, 3600, f.angle); if (n != null) set(i, { ...f, angle: ((n % 360) + 360) % 360 }); }} onkeydown={(e) => step(e, (n) => set(i, { ...f, angle: ((n % 360) + 360) % 360 }))}><span>°</span></label>
            {:else}
              <label class="fld fx-angle"><select aria-label="Radial shape" data-fx="shape" value={f.shape} onchange={(e) => set(i, { ...f, shape: (e.currentTarget as HTMLSelectElement).value as "circle" | "ellipse" })}><option value="ellipse">Ellipse</option><option value="circle">Circle</option></select></label>
            {/if}
            {#if fills.length > 1}
              <span class="fx-order">
                <button type="button" class="icon-btn" title="Move up" aria-label="Move fill up" disabled={i === 0} onclick={() => move(i, -1)}><svg width="10" height="10" viewBox="0 0 12 12" fill="none" aria-hidden="true"><path d="M3.5 7.25L6 4.75l2.5 2.5" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" /></svg></button>
                <button type="button" class="icon-btn" title="Move down" aria-label="Move fill down" disabled={i === fills.length - 1} onclick={() => move(i, 1)}><svg width="10" height="10" viewBox="0 0 12 12" fill="none" aria-hidden="true"><path d="M3.5 4.75L6 7.25l2.5-2.5" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" /></svg></button>
              </span>
            {/if}
            <button type="button" class="icon-btn" data-fx-remove title="Remove" aria-label="Remove fill" onclick={() => remove(i)}><svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M3.5 8h9" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" /></svg></button>
          </div>
          {#if f.kind === "solid"}
            <div class="fx-line"><FxColor color={f.color} label="Fill color" onchange={(c) => set(i, { kind: "solid", color: c })} /></div>
          {:else}
            <div class="fx-grad-bar" style={`background:${preview(f)}, repeating-conic-gradient(#e6e8ee 0 25%, #fff 0 50%) 0 0 / 8px 8px`} aria-hidden="true">
              {#each f.stops as s, k (k)}<i style={`left:${s.pos}%`}></i>{/each}
            </div>
            {#each f.stops as s, k (k)}
              <div class="fx-line fx-stop" data-fx-stop={k}>
                <label class="fld fx-pos" title="Position"><input data-fx="pos" value={String(Math.round(s.pos * 10) / 10)} onchange={(e) => { const n = number(e.currentTarget as HTMLInputElement, 0, 100, s.pos); if (n != null) setStops(i, f, f.stops.map((x, j) => (j === k ? { ...x, pos: n } : x))); }} onkeydown={(e) => step(e, (n) => setStops(i, f, f.stops.map((x, j) => (j === k ? { ...x, pos: Math.max(0, Math.min(100, n)) } : x))))}><span>%</span></label>
                <FxColor color={s.color} label="Stop color" onchange={(c) => setStops(i, f, f.stops.map((x, j) => (j === k ? { ...x, color: c } : x)))} />
                <button type="button" class="icon-btn" title="Remove stop" aria-label="Remove stop" disabled={f.stops.length <= 2} onclick={() => setStops(i, f, f.stops.filter((_, j) => j !== k))}><svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M3.5 8h9" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" /></svg></button>
              </div>
            {/each}
            <button type="button" class="link-toggle fx-add-stop" data-fx-add="stop" onclick={() => addStop(i, f)}>+ Add stop</button>
          {/if}
        {/if}
      </div>
    {/each}
  </Section>
{/if}
