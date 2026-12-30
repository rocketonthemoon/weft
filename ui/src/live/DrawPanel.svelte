<script lang="ts">
  import { untrack } from "svelte";
  // What is chosen in a design, as numbers and colours.
  import ColourField from "./ColourField.svelte";
  import { FONTS, hex, px, type Draw } from "./draw.svelte.ts";

  let { draw, onask, onbuild }: { draw: Draw; onask: () => void; onbuild: () => void } = $props();

  const one = $derived(draw.one);
  const read = <T,>(fn: () => T) => { void draw.edits; return fn(); };
  const whole = (n: number) => Math.round(n * 100) / 100;
  const plain = (f: string) => f.split(",")[0].trim().replace(/^["']|["']$/g, "");
  const shadows: [string, string][] = [["None", ""], ["Small", "0 1px 3px rgb(0 0 0 / 0.16)"], ["Medium", "0 6px 20px rgb(0 0 0 / 0.16)"], ["Large", "0 18px 48px rgb(0 0 0 / 0.24)"]];
  const pen = document.createElement("i").style;
  const shadowOf = (e: HTMLElement, now: string) => (now === "none" ? "None" : (shadows.find(([, v]) => { pen.boxShadow = v; return v && pen.boxShadow === e.style.boxShadow; })?.[0] ?? "Custom"));
  function facts(e: HTMLElement) {
    const s = draw.css(e);
    const on = untrack(() => draw.carried); // it is not written yet
    const p = draw.isFree(e) ? draw.spot(e) : null;
    return {
      board: draw.isBoard(e), text: draw.isText(e), frame: draw.isFrame(e), svg: e.localName === "svg", picture: e.localName === "img",
      x: p && whole(p.x + (on?.x ?? 0)), y: p && whole(p.y + (on?.y ?? 0)), w: Math.round(e.offsetWidth ?? draw.box(e).width / draw.cam.z), h: Math.round(e.offsetHeight ?? draw.box(e).height / draw.cam.z),
      fill: s.backgroundImage !== "none" ? "mixed" : hex(s.backgroundColor), colour: hex(s.color), radius: parseFloat(s.borderTopLeftRadius) || 0, border: parseFloat(s.borderTopWidth) || 0, line: hex(s.borderTopColor), opacity: Math.round(+s.opacity * 100), shadow: shadowOf(e, s.boxShadow),
      font: plain(s.fontFamily), size: whole(parseFloat(s.fontSize)), weight: s.fontWeight, high: s.lineHeight === "normal" || !parseFloat(s.fontSize) ? null : whole(parseFloat(s.lineHeight) / parseFloat(s.fontSize)), space: whole(parseFloat(s.letterSpacing) || 0), align: s.textAlign === "start" ? "left" : s.textAlign === "end" ? "right" : s.textAlign,
      gap: parseFloat(s.rowGap) || parseFloat(s.columnGap) || 0, pad: new Set([s.paddingTop, s.paddingRight, s.paddingBottom, s.paddingLeft]).size > 1 ? "mixed" as const : parseFloat(s.paddingTop) || 0, cross: s.alignItems === "normal" ? "stretch" : s.alignItems, main: s.justifyContent === "normal" ? "flex-start" : s.justifyContent, sized: !!(e.style.width || e.style.height),
    };
  }
  // With many layers chosen, reading them all takes longer than a picture on the screen. So the numbers follow once a drag pauses.
  const many = $derived(draw.chosen.length > 100);
  let settled = $state(0);
  $effect(() => {
    void draw.edits;
    if (!many) return;
    void draw.carried;
    const t = setTimeout(() => settled++, 100);
    return () => clearTimeout(t);
  });
  const all = $derived.by(() => { void (many ? settled : draw.edits); return draw.chosen.filter((e) => e.isConnected).map(facts); });
  const c = $derived(all[0] ?? null);
  type Facts = ReturnType<typeof facts>;
  const every = (k: "text" | "svg" | "picture") => all.every((f) => f[k]);
  const some = (k: "svg" | "picture" | "border") => all.some((f) => f[k]);
  /** What all that is chosen has. mixed: they differ. */
  const of = <K extends keyof Facts>(k: K): Facts[K] | "mixed" => (all.every((f) => f[k] === c[k]) ? c[k] : "mixed");
  const layout = $derived(read(() => (one ? draw.layout : "free")));
  const colours = $derived(read(() => draw.colours()));
  const inside = $derived(read(() => (one?.isConnected && !draw.isBoard(one) && !draw.isFree(one) ? draw.css(one.parentElement!) : null)));
  const across = $derived(!!inside && /flex/.test(inside.display) && /row/.test(inside.flexDirection));

  const save = (p: string) => (v: string, variable?: string) => draw.style(p, variable ? `var(${variable})` : v);
  const show = (p: string) => (v: string) => draw.style(p, v, false);
  function measure(side: "width" | "height", n: number) { draw.sizes(draw.chosen.map((e) => ({ e, n })), side); draw.commit(); }
  function move(side: "x" | "y", n: number) { for (const s of draw.spots(draw.chosen)) draw.place(s.e, side === "x" ? n : s.x, side === "y" ? n : s.y); draw.commit(); }
  function fill(v: string, name?: string) { for (const x of draw.chosen.filter((e) => draw.css(e).backgroundImage !== "none")) draw.set(x, "background-image", "none"); save("background-color")(v, name); }

  // A field takes a value with Enter, and Esc puts the old one back. Then the keys are for the canvas again, so the next tool is one key away.
  let fresh: HTMLInputElement | null = null;
  let was = "";
  const field = (e: Event) => { const t = e.target; return t instanceof HTMLInputElement && t.type !== "color" ? t : null; };
  const into = (e: Event) => { fresh = field(e); was = fresh?.value ?? ""; };
  const up = (e: Event) => { if (fresh && e.target === fresh) fresh.select(); fresh = null; }; // the first click takes all of it, to type over
  function keys(e: KeyboardEvent) {
    const t = field(e);
    if (!t || (e.key !== "Enter" && e.key !== "Escape")) return;
    e.preventDefault();
    if (e.key === "Escape") { e.stopPropagation(); t.value = was; }
    t.blur();
  }
  let byMouse = false; // a choice made with the mouse is done; with the keys the person may still go on
  const pick = (set: (v: string) => void) => (e: Event & { currentTarget: HTMLSelectElement }) => { set(e.currentTarget.value); if (byMouse) e.currentTarget.blur(); byMouse = false; };
  const mac = /Mac/.test(navigator.platform);
</script>

{#snippet number(name: string, value: number | null | "mixed", set: (n: number) => void, min = -100000, step = 1, max = 100000)}
  <label class="num"><span>{name}</span><input type="number" aria-label={name} {min} {max} {step} placeholder={value === "mixed" ? "Mixed" : "Auto"} value={typeof value === "number" ? value : ""} onchange={(ev) => { const n = ev.currentTarget.valueAsNumber; if (Number.isFinite(n)) { const clamped = Math.min(max, Math.max(min, n)); if (clamped !== n) ev.currentTarget.value = String(clamped); set(clamped); } else ev.currentTarget.value = typeof value === "number" ? String(value) : ""; }} /></label>
{/snippet}
{#snippet choice(name: string, value: string, list: [string, string][], set: (v: string) => void, small = false)}
  <label class={small ? "num" : "line"}><span>{name}</span><span class="sel"><select aria-label={name} title={list.find(([v]) => v === value)?.[1] ?? (value === "mixed" ? "Mixed" : value)} {value} onpointerdown={() => (byMouse = true)} onkeydown={() => (byMouse = false)} onchange={pick(set)}>{#each list as [v, n] (v)}<option value={v}>{n}</option>{/each}{#if !list.some(([v]) => v === value)}<option {value} disabled>{value === "mixed" ? "Mixed" : value}</option>{/if}</select><i aria-hidden="true" class="codicon codicon-chevron-down"></i></span></label>
{/snippet}
{#snippet several(name: string, value: string, list: [string, string][], set: (v: string) => void)}
  <div class="several" role="group" aria-label={name}>{#each list as [id, n] (id)}<button aria-pressed={value === id} onclick={() => set(id)}>{n}</button>{/each}</div>
{/snippet}

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div class="panel" onfocusin={into} onpointerup={up} onkeydown={keys}>
  {#if !c}
    <section>
      <p>{draw.boards.length ? "Choose something on the canvas, or draw with the tools below it." : "Start with an artboard. All that you draw stands on one."}</p>
      <dl>
        <dt><kbd>F</kbd></dt><dd>Artboard, or a frame inside one</dd>
        <dt><kbd>R</kbd> <kbd>O</kbd> <kbd>T</kbd></dt><dd>Rectangle, ellipse, text</dd>
        <dt>Double-click</dt><dd>Change words, or go one layer in</dd>
        <dt>{mac ? "Option" : "Alt"} and drag</dt><dd>Make a copy</dd>
        <dt>Space and drag</dt><dd>Move the canvas</dd>
        <dt>{mac ? "Command" : "Ctrl"} and wheel</dt><dd>Zoom</dd>
      </dl>
    </section>
  {:else}
    <fieldset disabled={draw.locked}>
      <section>
        {#if one}{#key one}<input class="title" aria-label="Name" title={read(() => draw.label(one))} value={read(() => draw.label(one))} onchange={(ev) => { if (!ev.currentTarget.value.trim()) ev.currentTarget.value = draw.label(one); else draw.rename(one, ev.currentTarget.value); }} />{/key}{:else}<h2>{draw.chosen.length} {all.every((f) => f.board) ? "artboards" : "layers"}</h2>{/if}
        <div class="grid">
          {#if all.every((f) => f.x !== null)}{@render number("X", of("x"), (n) => move("x", n))}{@render number("Y", of("y"), (n) => move("y", n))}{/if}
          {#if !some("svg")}{@render number("W", of("w"), (n) => measure("width", n), 1)}{@render number("H", of("h"), (n) => measure("height", n), 1)}{/if}
        </div>
        {#if inside}<p class="small">It stands in a {across ? "row" : "column"}. Drag it, or use the arrow keys, to change its place.</p>{/if}
        {#if one && c.text && c.sized}<button class="link" onclick={() => { draw.set(one, "width", ""); draw.set(one, "height", ""); draw.commit(); }}>Fit to the text</button>{/if}
        {#if one && !c.board}<div class="row">
          {#if inside}<button title="Before all others (Shift+[)" onclick={() => draw.order(-1, true)}>To the start</button><button title="After all others (Shift+])" onclick={() => draw.order(1, true)}>To the end</button>
          {:else}<button title="In front of all others (Shift+])" onclick={() => draw.order(1, true)}>To the front</button><button title="Behind all others (Shift+[)" onclick={() => draw.order(-1, true)}>To the back</button>{/if}</div>{/if}
      </section>

      {#if c.frame && one}
        <section>
          <h3>Layout</h3>
          {@render several("Layout", layout, [["free", "Free"], ["row", "Row"], ["column", "Column"]], (id) => draw.arrange(id as "free" | "row" | "column"))}
          {#if layout === "row" || layout === "column"}
            {@const high: [string, string][] = [["flex-start", "Top"], ["center", "Centre"], ["flex-end", "Bottom"]]}
            {@const wide: [string, string][] = [["flex-start", "Left"], ["center", "Centre"], ["flex-end", "Right"]]}
            <div class="grid">{@render number("Gap", c.gap, (n) => draw.style("gap", px(n)), 0)}{@render number("Padding", c.pad, (n) => draw.style("padding", px(n)), 0)}</div>
            {#if layout === "row"}
              {@render choice("Horizontal", c.main, [...wide, ["space-between", "Space between"]], (v) => draw.style("justify-content", v))}
              {@render choice("Vertical", c.cross, [...high, ["stretch", "Stretch"]], (v) => draw.style("align-items", v))}
            {:else}
              {@render choice("Horizontal", c.cross, [...wide, ["stretch", "Stretch"]], (v) => draw.style("align-items", v))}
              {@render choice("Vertical", c.main, [...high, ["space-between", "Space between"]], (v) => draw.style("justify-content", v))}
            {/if}
          {/if}
        </section>
      {/if}

      {#if every("text")}
        {@const font = of("font")}
        <section>
          <h3>Text</h3>
          <!-- Emptied while it is chosen, as the list only offers what fits the words in the field. -->
          <label class="line"><span>Font</span><input list="fonts" aria-label="Font" value={font === "mixed" ? "" : font} placeholder={font === "mixed" ? "Mixed" : font} spellcheck="false" onfocus={(ev) => (ev.currentTarget.value = "")} onblur={(ev) => { if (!ev.currentTarget.value && font !== "mixed") ev.currentTarget.value = font; }}
            onchange={(ev) => { const v = ev.currentTarget.value.trim().replace(/["';{}]/g, ""); if (v) draw.style("font-family", /^(system-ui|serif|sans-serif|monospace)$/.test(v) ? v : `"${v}", system-ui, sans-serif`); }} /></label>
          <datalist id="fonts">{#each FONTS as f (f)}<option value={f}></option>{/each}</datalist>
          <div class="grid">
            {@render number("Size", of("size"), (n) => draw.style("font-size", px(n)), 1)}
            {@render choice("Weight", of("weight"), [["300", "Light"], ["400", "Regular"], ["500", "Medium"], ["600", "Semibold"], ["700", "Bold"], ["800", "Extra bold"]], (v) => draw.style("font-weight", v), true)}
            {@render number("Line height", of("high"), (n) => draw.style("line-height", String(n)), 0, 0.05)}
            {@render number("Spacing", of("space"), (n) => draw.style("letter-spacing", px(n)), -100, 0.1)}
          </div>
          {@render several("Align", of("align"), [["left", "Left"], ["center", "Centre"], ["right", "Right"], ["justify", "Both"]], (v) => draw.style("text-align", v))}
          <ColourField name="Colour" value={of("colour")} {colours} ontry={show("color")} onsave={save("color")} />
        </section>
      {/if}

      {#if !some("svg")}
        <section>
          <h3>Look</h3>
          {#if !some("picture")}<ColourField name="Fill" none value={of("fill")} colours={every("text") ? [] : colours} ontry={show("background-color")} onsave={fill} />{/if}
          <div class="grid">
            {@render number("Corners", of("radius"), (n) => draw.style("border-radius", px(n)), 0)}
            {@render number("Opacity", of("opacity"), (n) => draw.style("opacity", n >= 100 ? "" : String(n / 100)), 0, 1, 100)}
            {@render choice("Shadow", of("shadow"), shadows.map(([n]) => [n, n]), (v) => draw.style("box-shadow", shadows.find(([n]) => n === v)?.[1] || "none"), true)}
          </div>
        </section>
        <section>
          <h3>Outline</h3>
          <div class="grid">{@render number("Thickness", of("border"), (n) => draw.style("border-width", px(n)), 0)}</div>
          {#if some("border")}<ColourField name="Colour" value={of("line")} colours={[]} ontry={show("border-color")} onsave={save("border-color")} />{/if}
        </section>
      {/if}
    </fieldset>
    <section>
      <h3>Agent</h3>
      <div class="row"><button class="go" disabled={draw.locked} onclick={onask}>Ask agent</button><button disabled={draw.locked} title="Your agent makes the whole artboard as a page of this project" onclick={onbuild}>Build it in the app</button></div>
    </section>
  {/if}
</div>

<style>
  .panel { flex: 1; min-height: 0; overflow: auto; }
  fieldset { min-width: 0; margin: 0; padding: 0; border: 0; }
  fieldset:disabled { opacity: 0.6; }
  section { padding: 10px 12px; border-bottom: 1px solid var(--line); }
  .panel > section:last-child { border-bottom: 0; }
  p { margin: 0 0 10px; color: var(--ink-3); }
  p.small { margin: 6px 0 0; font-size: 12px; }
  dl { display: grid; grid-template-columns: auto 1fr; gap: 6px 12px; margin: 0; }
  dt { color: var(--ink-hi); }
  dd { margin: 0; color: var(--ink-3); }
  kbd { display: inline-block; min-width: 18px; padding: 0 4px; border: 1px solid var(--edge); border-radius: 2px; font: 11px/16px var(--mono); text-align: center; }
  h3 { margin: 0 0 6px; font-size: 11px; font-weight: 700; color: var(--ink-hi); }
  h2 { margin: 0 0 6px; font-size: 13px; line-height: 26px; font-weight: 600; color: var(--ink-hi); }
  input, select { width: 100%; min-width: 0; height: 26px; padding: 0 6px; border: 1px solid var(--edge); border-radius: 2px; background: var(--field); color: var(--ink-hi); font: inherit; user-select: text; }
  input { outline: 0; }
  select { display: block; appearance: none; padding: 0 24px 0 6px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; line-height: 24px; cursor: pointer; }
  select:hover { border-color: var(--ink-hi); }
  option { background: var(--over); }
  .sel { position: relative; display: flex; align-items: center; flex: 1; min-width: 0; }
  .sel > .codicon-chevron-down { position: absolute; right: 7px; font-size: 13px; color: var(--ink-2); pointer-events: none; }
  input:focus, select:focus { border-color: var(--blue); }
  .title { width: calc(100% + 14px); margin: 0 -7px 6px; border-color: transparent; background: none; font-weight: 600; text-overflow: ellipsis; }
  .title:hover { border-color: var(--line-2); }
  .title:focus { background: var(--over); }
  .grid { display: grid; grid-template-columns: 1fr 1fr; gap: 6px 8px; margin: 2px 0; }
  .grid > :last-child:nth-child(odd) { grid-column: 1 / -1; }
  .num { display: flex; align-items: center; min-width: 0; height: 26px; padding-left: 7px; overflow: hidden; border: 1px solid var(--edge); border-radius: 2px; }
  .num:has(select:hover) { border-color: var(--ink-hi); }
  .num:focus-within { border-color: var(--blue); }
  .num > span:first-child { flex: none; color: var(--ink-3); }
  .num input { height: 24px; border: 0; background: none; text-align: right; appearance: textfield; }
  .num input::-webkit-inner-spin-button { display: none; }
  .num select { height: 24px; padding: 0 20px 0 6px; border: 0; background: none; text-align: right; text-align-last: right; }
  .num .sel > .codicon-chevron-down { right: 5px; }
  .line { display: flex; align-items: center; gap: 8px; min-height: 30px; }
  .line > span:first-child { flex: none; width: 76px; }
  .several { display: flex; margin: 6px 0; border: 1px solid var(--line-2); border-radius: 2px; overflow: hidden; }
  .several button { flex: 1; min-width: 0; height: 24px; overflow: hidden; text-overflow: ellipsis; background: var(--field); color: var(--ink-3); }
  .several button:hover { color: var(--ink-hi); }
  .several button[aria-pressed="true"] { background: var(--sel); color: var(--ink-hi); }
  .row { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 8px; }
  .row button { height: 28px; padding: 0 12px; border: 1px solid var(--edge); border-radius: 2px; }
  .row button:hover:enabled { background: var(--hover-2); border-color: var(--ink-hi); }
  .row button:disabled { opacity: 0.5; cursor: default; }
  .row .go { border-color: var(--blue); background: var(--blue); color: var(--on); font-weight: 600; }
  .row .go:hover:enabled { background: var(--blue-hover); }
  .link { min-height: 24px; margin-top: 4px; color: var(--ink-hi); text-decoration: underline var(--edge); text-underline-offset: 3px; }
  .link:hover { text-decoration: underline; }
</style>
