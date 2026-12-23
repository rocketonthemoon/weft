<script lang="ts">
  import type { Design } from "./design.svelte.ts";
  import ColourField from "./ColourField.svelte";
  import SizeField from "./SizeField.svelte";

  let { design, page, onask, onopen, onerror }: { design: Design; page: string; onask: () => void; onopen?: (file: string, line: number) => void; onerror: (e: unknown) => void } = $props();

  const l = $derived(design.layer);
  const v = $derived(design.look?.values ?? {});
  const s = $derived(design.saving);
  const short = (p: string) => p.slice(p.lastIndexOf("/") + 1);
  const folder = (p: string) => (p.includes("/") ? p.slice(0, p.lastIndexOf("/")) : "");
  const what = $derived(l ? l.from.name || l.label : "");
  const nth = $derived(design.same.indexOf(design.id) + 1);
  const flows = $derived(/flex|grid/.test(design.look?.layout.display ?? ""));
  const inline = $derived(design.look?.layout.display === "inline");
  const outlined = $derived(v["border-style"] && v["border-style"] !== "none");
  const words: Record<string, string> = { "border-radius": "corners", width: "width", height: "height", gap: "gap", padding: "padding", "font-size": "text size", "font-weight": "weight", color: "text colour", "text-align": "alignment", "background-color": "fill", "border-width": "outline", "border-color": "outline colour" };
  const weights: [string, string][] = [["300", "Light"], ["400", "Regular"], ["500", "Medium"], ["600", "Semibold"], ["700", "Bold"], ["800", "Extra bold"]];
  const aligns = [["left", "Left"], ["center", "Centre"], ["right", "Right"]];
  const side = (a: string) => (a === "start" ? "left" : a === "end" ? "right" : a);
</script>

{#snippet size(name: string, property: string, max: number)}
  <SizeField {name} value={v[property] ?? ""} {max} ontry={(x) => design.try(property, x)} onsave={(x) => design.save(property, x)} />
{/snippet}
{#snippet colour(name: string, property: string)}
  <ColourField {name} value={v[property] ?? ""} colours={design.colours} ontry={(x) => design.try(property, x)} onsave={(x, variable) => design.save(property, x, variable)} />
{/snippet}

{#if !l || !design.look}
  <div class="none"><p>{design.id ? "Reading" : "Move over a page and click the name that appears on an element. Then its size, colours and text are here."}</p></div>
{:else}
  <div class="body">
    <div class="head">
      <div class="first"><i class="codicon codicon-{l.from.name ? 'symbol-class' : 'symbol-namespace'}" class:part={!!l.from.name}></i><strong>{what}</strong>{#if design.same.length > 1}<span>{nth} of {design.same.length} on {page}</span>{/if}</div>
      {#if l.from.file}
        <button class="file" disabled={!onopen} title="{l.from.file}, line {l.from.line}" onclick={() => onopen?.(l.from.file!, l.from.line!)}><i class="codicon codicon-file-code"></i>{short(l.from.file)}:{l.from.line}<span>{folder(l.from.file)}</span></button>
        {#if l.from.sure === "likely"}<p>Probably here. weft leaves changes to the agent.</p>{/if}
      {:else}<p>weft can't tell where this is in the code. The agent can look for it.</p>{/if}
    </div>
    {#if design.same.length > 1}
      <fieldset>
        <legend>Applies to</legend>
        <label><input type="radio" value="all" bind:group={design.scope} /><span>All {design.same.length}<small>One line of code makes all {design.same.length}, so they change together.</small></span></label>
        <label><input type="radio" value="one" bind:group={design.scope} /><span>Only this<small>The agent adds an exception for number {nth}.</small></span></label>
      </fieldset>
    {/if}
    <section>
      <h3>Layout</h3>
      {#if !inline}
        {@render size("Width", "width", 1200)}
        {@render size("Height", "height", 800)}
      {/if}
      {@render size("Corners", "border-radius", 48)}
      {#if flows}{@render size("Gap", "gap", 96)}{/if}
      {@render size("Padding", "padding", 96)}
    </section>
    {#if design.look.layout.text}
      <section>
        <h3>Text</h3>
        {@render size("Size", "font-size", 96)}
        <label class="line"><span>Weight</span><select value={v["font-weight"]} onchange={(e) => design.save("font-weight", e.currentTarget.value)}>
          {#if !weights.some(([w]) => w === v["font-weight"])}<option value={v["font-weight"]}>{v["font-weight"]}</option>{/if}
          {#each weights as [w, name] (w)}<option value={w}>{name}</option>{/each}</select></label>
        {#if !inline}<div class="line"><span>Align</span><div class="aligns">{#each aligns as [a, name] (a)}<button aria-pressed={side(v["text-align"] ?? "") === a} onclick={() => design.save("text-align", a)}>{name}</button>{/each}</div></div>{/if}
        {@render colour("Colour", "color")}
      </section>
    {/if}
    <section><h3>Fill</h3>{@render colour("Colour", "background-color")}</section>
    <section>
      <h3>Outline</h3>
      {#if outlined}{@render size("Thickness", "border-width", 12)}{@render colour("Colour", "border-color")}{:else}<p>None. Ask the agent to add one.</p>{/if}
    </section>
  </div>
  {#if s || design.edits.length}
    <div class="state" role="status">
      {#if s?.state === "saving"}<span class="says">Saving</span>
      {:else if s?.state === "asks"}
        <div class="asks">
          <span>Shown on the page, not saved. {s.why}</span>
          <div class="does">
            {#if s.others}<button onclick={() => design.save(s.want.property, s.want.value, s.want.variable, true)}>Change those too</button>{/if}
            <button class="go" onclick={onask}>Ask the agent</button>
            <button onclick={() => design.drop()}>Take back</button>
          </div>
        </div>
      {:else if s}<span class="says"><i class="codicon codicon-check"></i>Saved in code<button class="link" disabled={!onopen} onclick={() => onopen?.(s.file, s.line)}>{short(s.file)}:{s.line}</button></span>{:else}<span class="says"></span>{/if}
      {#if design.edits.length && s?.state !== "asks"}<button class="reset" title="Take back every change since you chose this: {design.edits.map((e) => words[e.property] ?? e.property).join(', ')}" onclick={() => design.reset().catch(onerror)}><i class="codicon codicon-discard"></i>Reset</button>{/if}
      {#if s?.state === "saved" && s.note}<p>{s.note}</p>{/if}
    </div>
  {/if}
{/if}

<style>
  .none { flex: 1; padding: 16px 20px; }
  p { margin: 0; color: var(--ink-3); }
  .body { flex: 1; min-height: 0; overflow: auto; }
  .head, section, fieldset { padding: 10px 12px; border-bottom: 1px solid var(--line); }
  .first, .file { display: flex; align-items: center; gap: 6px; width: 100%; min-height: 22px; text-align: left; }
  .first strong { font-weight: 600; color: var(--ink-hi); }
  .first span { margin-left: auto; color: var(--ink-3); }
  .head i { font-size: 14px; color: var(--ink-3); }
  .head .part { color: #ee9d28; }
  .file:disabled, .link:disabled { color: inherit; cursor: default; }
  .file { min-width: 0; overflow: hidden; }
  .file:hover:enabled { color: #4daafc; }
  .file span { overflow: hidden; text-overflow: ellipsis; color: var(--ink-3); }
  fieldset { margin: 0; border-width: 0 0 1px; min-width: 0; }
  legend, h3 { float: left; width: 100%; margin: 0 0 6px; padding: 0; font-size: 11px; font-weight: 700; }
  h3 { float: none; }
  fieldset label { display: flex; clear: both; gap: 8px; padding: 3px 0; }
  fieldset input { flex: none; align-self: flex-start; margin: 2px 0 0; accent-color: var(--blue); }
  fieldset small { display: block; font-size: 12px; line-height: 16px; color: var(--ink-3); }
  .line { display: flex; align-items: center; gap: 8px; min-height: 30px; }
  .line > span { flex: none; width: 64px; }
  select { flex: 1; min-width: 0; height: 26px; padding: 0 6px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--field); color: var(--ink); font: inherit; }
  .aligns { display: flex; flex: 1; border: 1px solid var(--line-2); border-radius: 2px; overflow: hidden; }
  .aligns button { flex: 1; height: 24px; background: var(--field); }
  .aligns button[aria-pressed="true"] { background: var(--sel); color: #fff; }
  .state { display: flex; flex: none; flex-wrap: wrap; align-items: center; gap: 4px 8px; padding: 8px 12px; border-top: 1px solid var(--line); }
  .says { display: flex; flex: 1; align-items: center; gap: 6px; }
  .says i { color: #73c991; }
  .link:enabled { color: #4daafc; }
  .link:hover:enabled { text-decoration: underline; }
  .reset { display: flex; align-items: center; gap: 5px; }
  .reset:hover { color: var(--ink-hi); }
  .asks { display: flex; flex-direction: column; gap: 8px; overflow-wrap: anywhere; }
  .does { display: flex; flex-wrap: wrap; gap: 6px; }
  .does button { min-height: 24px; padding: 0 10px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--field); }
  .does button:hover { background: var(--line-2); }
  .does .go { background: var(--blue); border-color: var(--blue); color: #fff; }
  .does .go:hover { background: var(--blue-hover); }
</style>
