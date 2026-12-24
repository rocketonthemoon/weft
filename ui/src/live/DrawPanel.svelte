<script lang="ts">
  // What is chosen in a design, as numbers and colours.
  import ColourField from "./ColourField.svelte";
  import { FONTS, hex, px, type Draw } from "./draw.svelte.ts";

  let { draw, onask, onbuild }: { draw: Draw; onask: () => void; onbuild: () => void } = $props();

  const e = $derived(draw.chosen[0] ?? null);
  const one = $derived(draw.one);
  const read = <T,>(fn: () => T) => { void draw.at; return fn(); };
  const c = $derived(read(() => {
    if (!e?.isConnected) return null;
    const s = draw.css(e);
    const p = draw.isFree(e) ? draw.spot(e) : null;
    const text = draw.isText(e);
    return {
      board: draw.isBoard(e), text, frame: draw.isFrame(e), svg: e.localName === "svg", picture: e.localName === "img", label: draw.label(e), x: p?.x ?? null, y: p?.y ?? null, w: e.offsetWidth ?? draw.box(e).width / draw.cam.z, h: e.offsetHeight ?? draw.box(e).height / draw.cam.z,
      fill: s.backgroundImage !== "none" ? "gradient" : hex(s.backgroundColor), colour: hex(s.color), radius: s.borderTopLeftRadius, border: parseFloat(s.borderTopWidth), line: hex(s.borderTopColor), opacity: Math.round(+s.opacity * 100), shadow: s.boxShadow,
      font: s.fontFamily, size: parseFloat(s.fontSize), weight: s.fontWeight, high: s.lineHeight === "normal" ? "" : String(Math.round((parseFloat(s.lineHeight) / parseFloat(s.fontSize)) * 100) / 100), space: parseFloat(s.letterSpacing) || 0, align: s.textAlign,
      gap: parseFloat(s.rowGap) || parseFloat(s.columnGap) || 0, pad: parseFloat(s.paddingTop), cross: s.alignItems, main: s.justifyContent, wide: e.style.width, tall: e.style.height,
    };
  }));
  const layout = $derived(read(() => (one ? draw.layout : "free")));
  const colours = $derived(read(() => draw.colours()));
  const inAuto = $derived(read(() => !!one?.isConnected && !draw.isFree(one)));

  const across = $derived(read(() => !!one?.parentElement && /row/.test(draw.css(one.parentElement).flexDirection)));

  const shadows: [string, string][] = [["None", ""], ["Small", "0 1px 3px rgb(0 0 0 / 0.16)"], ["Medium", "0 6px 20px rgb(0 0 0 / 0.16)"], ["Large", "0 18px 48px rgb(0 0 0 / 0.24)"]];
  const shadow = $derived(read(() => { const s = e?.style.boxShadow ?? ""; if (!s && c?.shadow === "none") return "None"; const pen = document.createElement("i").style; return shadows.find(([, v]) => { pen.boxShadow = v; return v && pen.boxShadow === s; })?.[0] ?? "Own"; }));
  const save = (p: string) => (v: string, variable?: string) => draw.style(p, variable ? `var(${variable})` : v);
  const show = (p: string) => (v: string) => draw.style(p, v, false);
  function measure(side: "width" | "height", n: number) { for (const x of draw.chosen) draw.size(x, side, n); draw.commit(); }
  function move(side: "x" | "y", n: number) { for (const x of draw.chosen) if (draw.isFree(x)) { const s = draw.spot(x); draw.place(x, side === "x" ? n : s.x, side === "y" ? n : s.y); } draw.commit(); }
  const plain = (f: string) => f.split(",")[0].trim().replace(/^["']|["']$/g, "");
</script>

{#snippet number(name: string, value: number | null, set: (n: number) => void, min = -100000, step = 1, max = 100000)}
  <label class="num"><span>{name}</span><input type="number" aria-label={name} {min} {max} {step} value={value === null ? "" : Math.round(value * 100) / 100} onchange={(ev) => { const n = ev.currentTarget.valueAsNumber; if (Number.isFinite(n)) set(Math.min(max, Math.max(min, n))); else ev.currentTarget.value = String(value ?? ""); }} onkeydown={(ev) => { if (ev.key === "Enter") ev.currentTarget.blur(); }} /></label>
{/snippet}
{#snippet choice(name: string, value: string, list: [string, string][], set: (v: string) => void)}
  <label class="line"><span>{name}</span><select aria-label={name} {value} onchange={(ev) => set(ev.currentTarget.value)}>{#each list as [v, n] (v)}<option value={v}>{n}</option>{/each}{#if !list.some(([v]) => v === value)}<option {value}>{value}</option>{/if}</select></label>
{/snippet}

<div class="panel">
  {#if !c || !e}
    <p>Choose something on the canvas, or draw with the tools below it.</p>
    <dl><dt>F</dt><dd>Artboard, or a frame on one</dd><dt>R O T</dt><dd>Rectangle, ellipse, text</dd><dt>Double-click</dt><dd>Write, or go one layer deeper</dd><dt>Alt and drag</dt><dd>Make a copy</dd><dt>Space and drag</dt><dd>Move the canvas</dd></dl>
  {:else}
    <fieldset disabled={draw.locked}>
      {#if one}{#key one}<input class="title" aria-label="Name" value={c.label} onchange={(ev) => draw.rename(one, ev.currentTarget.value)} onkeydown={(ev) => { if (ev.key === "Enter") ev.currentTarget.blur(); }} />{/key}{:else}<h3>{draw.chosen.length} layers</h3>{/if}
      <div class="grid">
        {#if c.x !== null}{@render number("X", c.x, (n) => move("x", n))}{@render number("Y", c.y, (n) => move("y", n))}{/if}
        {#if !c.svg}{@render number("W", c.w, (n) => measure("width", n), 1)}{@render number("H", c.h, (n) => measure("height", n), 1)}{/if}
      </div>
      {#if one && inAuto}<p class="small">It stands in a {across ? "row" : "column"}. Drag it, or use the arrow keys, to change its place.</p>{/if}
      {#if one && c.text && (c.wide || c.tall)}<button class="link" onclick={() => { draw.set(one, "width", ""); draw.set(one, "height", ""); draw.commit(); }}>Fit to the text</button>{/if}

      {#if c.frame && one}
        <h3>Layout</h3>
        <div class="three" role="group" aria-label="Layout">{#each [["free", "Free"], ["row", "Row"], ["column", "Column"]] as const as [id, name] (id)}<button aria-pressed={layout === id} onclick={() => draw.arrange(id)}>{name}</button>{/each}</div>
        {#if layout === "row" || layout === "column"}
          <div class="grid">{@render number("Gap", c.gap, (n) => draw.style("gap", px(n)), 0)}{@render number("Padding", c.pad, (n) => draw.style("padding", px(n)), 0)}</div>
          {@render choice("Align", c.cross === "normal" ? "stretch" : c.cross, [["flex-start", "Start"], ["center", "Middle"], ["flex-end", "End"], ["stretch", "Stretch"]], (v) => draw.style("align-items", v))}
          {@render choice("Spread", c.main === "normal" ? "flex-start" : c.main, [["flex-start", "Start"], ["center", "Middle"], ["flex-end", "End"], ["space-between", "Space between"]], (v) => draw.style("justify-content", v))}
        {/if}
      {/if}

      {#if c.text}
        <h3>Text</h3>
        <label class="line"><span>Font</span><input list="fonts" aria-label="Font" value={plain(c.font)} spellcheck="false" onchange={(ev) => { const v = ev.currentTarget.value.trim().replace(/["';{}]/g, ""); if (v) draw.style("font-family", /^(system-ui|serif|sans-serif|monospace)$/.test(v) ? v : `"${v}", system-ui, sans-serif`); }} /></label>
        <datalist id="fonts">{#each FONTS as f (f)}<option value={f}></option>{/each}</datalist>
        <div class="grid">{@render number("Size", c.size, (n) => draw.style("font-size", px(n)), 1)}{@render number("Line", c.high ? +c.high : null, (n) => draw.style("line-height", String(n)), 0, 0.05)}</div>
        {@render choice("Weight", c.weight, [["300", "Light"], ["400", "Regular"], ["500", "Medium"], ["600", "Semibold"], ["700", "Bold"], ["800", "Heavy"]], (v) => draw.style("font-weight", v))}
        {@render choice("Align", c.align, [["start", "Start"], ["left", "Left"], ["center", "Middle"], ["right", "Right"], ["justify", "Both sides"]], (v) => draw.style("text-align", v))}
        {@render number("Spacing", c.space, (n) => draw.style("letter-spacing", px(n)), -100, 0.1)}
        <ColourField name="Colour" value={c.colour} {colours} ontry={show("color")} onsave={save("color")} />
      {/if}

      {#if !c.svg}
        <h3>Look</h3>
        {#if !c.picture}<ColourField name="Fill" none value={c.fill === "gradient" ? "mixed" : c.fill} colours={c.text ? [] : colours} ontry={show("background-color")} onsave={(v, n) => { for (const x of draw.chosen) if (draw.css(x).backgroundImage !== "none") draw.set(x, "background-image", "none"); save("background-color")(v, n); }} />{/if}
        <div class="grid">{@render number("Corners", parseFloat(c.radius) || 0, (n) => draw.style("border-radius", px(n)), 0)}{@render number("Opacity", c.opacity, (n) => draw.style("opacity", n >= 100 ? "" : String(n / 100)), 0, 1, 100)}
          {@render number("Outline", c.border, (n) => draw.style("border-width", px(n)), 0)}</div>
        {#if c.border}<ColourField name="Outline" value={c.line} colours={[]} ontry={show("border-color")} onsave={save("border-color")} />{/if}
        {@render choice("Shadow", shadow, shadows.map(([n]) => [n, n]), (v) => draw.style("box-shadow", shadows.find(([n]) => n === v)?.[1] || (v === "None" ? "none" : "")))}
      {/if}
      {#if one && !c.board}<div class="row"><button title="In front of all others (Shift+])" onclick={() => draw.order(1, true)}>To the front</button><button title="Behind all others (Shift+[)" onclick={() => draw.order(-1, true)}>To the back</button></div>{/if}
    </fieldset>
    <h3>Agent</h3>
    <div class="row"><button class="go" onclick={onask}>Ask about it</button><button title="Your agent turns this artboard into code of the project" onclick={onbuild}>Build it in the app</button></div>
  {/if}
</div>

<style>
  .panel { flex: 1; min-height: 0; overflow: auto; padding: 10px 12px 24px; }
  fieldset { min-width: 0; margin: 0; padding: 0; border: 0; }
  fieldset:disabled { opacity: 0.6; }
  p { margin: 4px 0 12px; color: var(--ink-3); }
  p.small { margin: 6px 0 0; font-size: 12px; }
  dl { display: grid; grid-template-columns: auto 1fr; gap: 6px 12px; margin: 0; }
  dt { color: var(--ink-hi); }
  dd { margin: 0; color: var(--ink-3); }
  h3 { margin: 16px 0 6px; font-size: 12px; font-weight: 600; color: var(--ink-hi); }
  h3:first-child { margin-top: 4px; }
  input, select { width: 100%; min-width: 0; height: 26px; padding: 0 6px; border: 1px solid var(--line-2); border-radius: 2px; outline: 0; background: var(--field); color: var(--ink-hi); font: inherit; user-select: text; }
  input:focus, select:focus { border-color: var(--blue); }
  .title { margin-bottom: 8px; border-color: transparent; background: none; font-weight: 600; }
  .title:hover { border-color: var(--line-2); }
  .grid { display: grid; grid-template-columns: 1fr 1fr; gap: 6px 8px; margin: 2px 0; }
  .num { display: flex; align-items: center; height: 26px; padding-left: 7px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--field); }
  .num:focus-within { border-color: var(--blue); }
  .num span { flex: none; color: var(--ink-3); }
  .num input { height: 24px; border: 0; background: none; text-align: right; appearance: textfield; }
  .num input::-webkit-inner-spin-button { display: none; }
  .line { display: flex; align-items: center; gap: 8px; min-height: 30px; }
  .line > span { flex: none; width: 76px; }
  .three { display: flex; margin-bottom: 6px; border: 1px solid var(--line-2); border-radius: 2px; }
  .three button { flex: 1; height: 24px; color: var(--ink-3); }
  .three button[aria-pressed="true"] { background: var(--line-2); color: var(--ink-hi); }
  .row { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 10px; }
  .row button { height: 26px; padding: 0 10px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--field); }
  .row button:hover { background: var(--line-2); }
  .row .go { border-color: var(--blue); background: var(--blue); color: #fff; }
  .row .go:hover { background: var(--blue-hover); }
  .link { margin-top: 6px; color: #4daafc; }
  .link:hover { text-decoration: underline; }
</style>
