<script lang="ts">
  import { fileIcon, layerIcon } from "./icons.ts";
  import { names, type Design } from "./design.svelte.ts";
  import ColourField from "./ColourField.svelte";
  import PictureField from "./PictureField.svelte";
  import SizeField from "./SizeField.svelte";
  import WordsField from "./WordsField.svelte";

  let { design, page, project, fresh, onask, onwords, onfind, onpicture, onwrote, onopen, onnote, onerror, onchoose, choosing }: {
    design: Design; page: string; project: number; fresh: unknown; onask: () => void; onwords: () => void; onfind: (text: string) => void; onpicture: (path: string) => void; onwrote: () => void;
    onopen: (file: string, line: number) => void; onnote: (s: string) => void; onerror: (e: unknown) => void; onchoose?: () => void; choosing: boolean;
  } = $props();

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
  /** The style sheet rule that decides what the element looks like, as the page says it. */
  const rule = $derived(Object.values(design.look?.rules ?? {}).find((r) => r && !r.inline && r.selector));
  const w = $derived(design.waiting);
  const last = $derived(design.done.at(-1));
  const said = $derived(design.look?.words);
  /** What an element says: weft can change it, or only the code can, or it is in several parts. */
  const words = $derived(!said?.parts || !l ? "" : said.parts > 1 || l.from.sure === "exact" && l.from.words === "parts" ? "parts" : l.from.sure === "exact" && l.from.words !== "fixed" ? "code" : "own");
  /** Nothing sets it, so the page works it out. */
  const auto = (p: string) => { const r = design.look?.rules[p]; return !design.look?.tried.includes(p) && (!r || r.declared.trim() === "auto"); };
  const list = (all: string[]) => (all.length < 2 ? all.join() : `${all.slice(0, -1).join(", ")} and ${all.at(-1)}`);
  const why = $derived([...new Set(w.map((x) => x.why))]);

  // The last change is taken back with the keys too, also in a field where nothing is typed.
  function keys(e: KeyboardEvent) {
    if (!(e.ctrlKey || e.metaKey) || e.altKey || !/^[zy]$/i.test(e.key)) return;
    const t = e.target as HTMLInputElement;
    if (t.matches("textarea, input:not([type=range], [type=radio], [type=color])") && (t.dataset.typing || t.ariaInvalid === "true")) return;
    e.preventDefault();
    e.stopPropagation();
    turn(e.shiftKey || /^y$/i.test(e.key));
  }
  const turn = (again: boolean) => { (again ? design.redo() : design.undo()).then((s) => { if (s) onnote(s); }, onerror); };
  const typing = (e: Event, on: boolean) => { const d = (e.target as HTMLElement).dataset; if (on) d.typing = "1"; else delete d.typing; };
  const weights: [string, string][] = [["300", "Light"], ["400", "Regular"], ["500", "Medium"], ["600", "Semibold"], ["700", "Bold"], ["800", "Extra bold"]];
  const aligns = [["left", "Left"], ["center", "Centre"], ["right", "Right"]];
  const mac = /Mac/.test(navigator.platform);
  const side = (a: string) => (a === "start" ? "left" : a === "end" ? "right" : a);
</script>

{#snippet size(name: string, property: string, max: number)}
  {@const free = property === "width" || property === "height"}
  <SizeField {name} value={v[property] ?? ""} {max} auto={free && auto(property)} onauto={free ? () => design.save(property, "auto") : undefined} ontry={(x) => design.try(property, x)} onsave={(x) => design.save(property, x)} />
{/snippet}
{#snippet colour(name: string, property: string, none = false)}
  <ColourField {name} {none} value={v[property] ?? ""} colours={design.colours} ontry={(x) => design.try(property, x)} onsave={(x, variable) => design.save(property, x, variable)} />
{/snippet}

{#if !l || !design.look}
  <div class="none">{#if design.id}<p>Reading the element</p>{:else}<h2>Nothing chosen</h2><p>Choose an element on a page to change its size, colours and text here.</p>{#if onchoose}<button class="go choose" disabled={choosing} onclick={onchoose}>{choosing ? "Click it on the page" : "Choose an element"}</button>{/if}{/if}</div>
{:else}
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div class="body" onkeydown={keys} oninput={(e) => typing(e, true)} onchange={(e) => typing(e, false)} onfocusout={(e) => typing(e, false)}>
    <div class="head">
      <div class="first"><i aria-hidden="true" class="codicon codicon-{layerIcon(l)}" class:part={!!l.from.name}></i><strong title={what}>{what}</strong>{#if design.same.length > 1}<span title="{nth} of {design.same.length} on {page}">{nth} of {design.same.length} on {page}</span>{/if}</div>
      {#if l.from.file}
        <button class="file" title="{l.from.file}, line {l.from.line}" onclick={() => onopen(l.from.file!, l.from.line!)}><i aria-hidden="true" class="codicon codicon-{fileIcon(l.from.file)}"></i><span class="name">{short(l.from.file)}:{l.from.line}</span><span class="dir">{folder(l.from.file)}</span></button>
        {#if l.from.sure === "likely"}<p>Probably here. weft changes a style sheet rule by itself; the rest is left to the agent.</p>{/if}
      {:else}<p>weft can't tell where this is in the code. The agent can look for it.</p>{/if}
      {#if rule}<span class="rule" aria-label="Style sheet rule {rule.selector}" title="Style sheet rule{rule.media.length ? ` in ${rule.media.join(', ')}` : ''}{rule.declared ? `: ${rule.declared}` : ''}"><i aria-hidden="true" class="codicon codicon-code"></i><code>{rule.selector}</code></span>{/if}
    </div>
    {#if design.same.length > 1}
      <fieldset>
        <legend>Applies to</legend>
        <label><input type="radio" value="all" checked={design.scope === "all"} onchange={(e) => design.rescope("all").catch((err) => { e.currentTarget.checked = design.scope === "all"; onerror(err); })} /><span>All {design.same.length}<small>One line of code makes all {design.same.length}, so they change together.</small></span></label>
        <label><input type="radio" value="one" checked={design.scope === "one"} onchange={(e) => design.rescope("one").catch((err) => { e.currentTarget.checked = design.scope === "one"; onerror(err); })} /><span>Only this<small>The agent adds an exception for number {nth}.</small></span></label>
      </fieldset>
    {/if}
    {#if design.look.picture || l.label === "Image" && !design.look.layout.text}<PictureField {project} {fresh} shows={design.look.picture} onshow={onpicture} {onwrote} {onerror} />{/if}
    <section>
      <h3>Layout</h3>
      {#if !inline}
        {@render size("Width", "width", 1200)}
        {@render size("Height", "height", 800)}
      {/if}
      {@render size("Corners", "border-radius", 48)}
      {#if flows}{@render size("Gap", "gap", 96)}{/if}
      <h4>Padding</h4>
      {@render size("Left, right", "padding-inline", 96)}
      {@render size("Top, bottom", "padding-block", 96)}
    </section>
    {#if design.look.layout.text}
      <section>
        <h3>Text</h3>
        {#if words === "own"}{#key design.id}<WordsField value={said!.now} ontry={(x) => design.try("words", x)} onsave={(x) => design.save("words", x)} onback={() => design.putWords()} />{/key}
        {:else if words}
          <div class="line words"><span>Words</span><q title={said!.now}>{said!.now}</q></div>
          <p>{words === "parts" ? "These words stand in several parts, so weft can't change them here." : "These words come from data or code, so weft can't change them here."}</p>
          <div class="does"><button onclick={onwords}>Ask agent</button><button onclick={() => onfind(said!.now)}>Search in files</button></div>
        {/if}
        {@render size("Size", "font-size", 96)}
        <label class="line"><span>Weight</span><span class="picker"><select title={weights.find(([w]) => w === v["font-weight"])?.[1] ?? v["font-weight"]} value={v["font-weight"]} onchange={(e) => design.save("font-weight", e.currentTarget.value)}>
          {#if !weights.some(([w]) => w === v["font-weight"])}<option value={v["font-weight"]}>{v["font-weight"]}</option>{/if}
          {#each weights as [w, name] (w)}<option value={w}>{name}</option>{/each}</select><i aria-hidden="true" class="codicon codicon-chevron-down"></i></span></label>
        {#if !inline}<div class="line"><span>Align</span><div class="aligns" role="group" aria-label="Align">{#each aligns as [a, name] (a)}<button aria-pressed={side(v["text-align"] ?? "") === a} onclick={() => design.save("text-align", a)}>{name}</button>{/each}</div></div>{/if}
        {@render colour("Colour", "color")}
      </section>
    {/if}
    <section><h3>Fill</h3>{@render colour("Colour", "background-color", true)}</section>
    <section>
      <h3>Outline</h3>
      {#if outlined}{@render size("Thickness", "border-width", 12)}{@render colour("Colour", "border-color")}{:else}<p>None. Ask the agent to add one.</p>{/if}
    </section>
  </div>
  {#if s || w.length || last}
    <div class="state" role="status">
      {#if w.length}
        <div class="asks">
          <span>{w.length > 1 ? `${w.length} changes are only on the page: ${list(w.map((x) => names[x.want.property]))}.` : "Not saved, only shown on the page."}{#if why.length === 1}{" "}{why[0]}{/if}</span>
          <div class="does">
            {#if design.others}<button onclick={() => design.wide()}>Change all</button>{/if}
            <button class="go" onclick={onask}>Ask agent</button>
            <button onclick={() => design.drop().catch(onerror)}>Discard</button>
          </div>
        </div>
      {:else}
        {#if s?.state === "saving"}<span class="says">Saving</span>
        {:else if s}<span class="says"><i aria-hidden="true" class="codicon codicon-check"></i><span class="label">Saved in code</span><button class="link" title="{s.file}, line {s.line}" onclick={() => onopen(s.file, s.line)}>{short(s.file)}:{s.line}</button></span>
        {:else if last}<span class="says last" title="The last change: {names[last.property]} of {last.on}">Last: {names[last.property]} of {last.on}</span>{/if}
        {#if last}<button class="reset" title="Undo {names[last.property]} of {last.on} ({mac ? '⌘Z' : 'Ctrl+Z'})" onclick={() => turn(false)}><i aria-hidden="true" class="codicon codicon-discard"></i>Undo</button>{/if}
        {#if design.mine > 1}<button class="reset" title="Undo all {design.mine} changes of this one: {list([...new Set(design.done.slice(-design.mine).map((e) => names[e.property]))])}" onclick={() => design.reset().catch(onerror)}>Reset</button>{/if}
      {/if}
      {#if s?.state === "saved" && (s.pages || s.was)}<p>{#if s.pages}It also changed {s.pages === 1 ? "another page" : `${s.pages} other pages`} on the canvas.{/if}{#if s.was}{" "}Before, it was {s.was}.{/if}</p>{/if}
      {#if s?.state === "saved" && s.note}<p>{s.note}</p>{/if}
    </div>
  {/if}
{/if}

<style>
  .none { flex: 1; padding: 21px 12px; }
  h2 { margin: 0 0 6px; font-size: 15px; line-height: 22px; font-weight: 600; color: var(--ink-hi); }
  .go.choose { height: 28px; margin-top: 14px; padding: 0 13px; font-weight: 600; border-radius: 2px; background: var(--blue); color: var(--on); }
  .go.choose:hover:enabled { background: var(--blue-hover); }
  .go.choose:disabled { background: var(--over); color: var(--off); cursor: default; }
  p { margin: 0; color: var(--ink-3); overflow-wrap: anywhere; }
  .body { flex: 1; min-height: 0; overflow: auto; }
  .head, section, fieldset { padding: 10px 12px; border-bottom: 1px solid var(--line); }
  .first, .file { display: flex; align-items: center; gap: 6px; width: 100%; min-height: 22px; text-align: left; }
  .first strong { font-weight: 600; color: var(--ink-hi); }
  .first strong { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .first span { min-width: 72px; margin-left: auto; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ink-3); }
  .head i { flex: none; font-size: 14px; color: var(--ink-3); }
  .head .part { color: var(--ink-hi); }
  .file { min-width: 0; overflow: hidden; }
  .file:hover { color: var(--ink-hi); }
  .file .name { flex: 0 1 auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .file .dir { flex: 0 100 auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ink-3); }
  .rule { display: inline-flex; align-items: center; gap: 6px; min-width: 0; max-width: 100%; min-height: 22px; margin-top: 4px; padding: 0 6px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--raised); color: var(--ink-2); }
  .rule code { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font: 11px/16px var(--mono); }
  fieldset { margin: 0; border-width: 0 0 1px; min-width: 0; }
  legend, h3 { float: left; width: 100%; margin: 0 0 6px; padding: 0; font-size: 11px; font-weight: 700; }
  h3 { float: none; }
  fieldset label { display: flex; clear: both; gap: 8px; padding: 3px 0; }
  fieldset input { flex: none; align-self: flex-start; margin: 2px 0 0; accent-color: var(--blue); }
  fieldset small { display: block; font-size: 12px; line-height: 16px; color: var(--ink-3); }
  h4 { margin: 8px 0 0; font-size: 12px; font-weight: 400; color: var(--ink-3); }
  .words q { quotes: none; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ink-3); }
  section .does { margin: 8px 0 4px; }
  .last { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ink-3); }
  .says.last { display: block; }
  .line { display: flex; align-items: center; gap: 8px; min-height: 30px; }
  .line > span:first-child { flex: none; width: 76px; }
  .picker { position: relative; display: flex; align-items: center; flex: 1; min-width: 0; }
  .picker > .codicon-chevron-down { position: absolute; right: 7px; font-size: 13px; color: var(--ink-2); pointer-events: none; }
  select { display: block; appearance: none; width: 100%; min-width: 0; height: 26px; padding: 0 24px 0 6px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; border: 1px solid var(--edge); border-radius: 2px; background: var(--field); color: var(--ink-hi); font: inherit; line-height: 24px; cursor: pointer; }
  select:hover { border-color: var(--ink-hi); }
  option { background: var(--over); }
  .aligns { display: flex; flex: 1; min-width: 0; border: 1px solid var(--line-2); border-radius: 2px; overflow: hidden; }
  .aligns button { flex: 1; min-width: 0; height: 24px; overflow: hidden; text-overflow: ellipsis; background: var(--field); color: var(--ink-3); }
  .aligns button:hover { color: var(--ink-hi); }
  .aligns button[aria-pressed="true"] { background: var(--sel); color: var(--ink-hi); }
  .state { display: flex; flex: none; flex-wrap: wrap; align-items: center; gap: 4px 8px; padding: 8px 12px; border-top: 1px solid var(--line); }
  .says { display: flex; flex: 1; min-width: 0; overflow: hidden; align-items: center; gap: 6px; }
  .says i { flex: none; color: var(--lichen); }
  .says .label { flex: none; white-space: nowrap; }
  .link { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ink-hi); text-decoration: underline var(--edge); text-underline-offset: 3px; }
  .link:hover { text-decoration: underline; }
  .reset { display: flex; align-items: center; gap: 5px; }
  .reset:hover { color: var(--ink-hi); }
  .asks { display: flex; flex-direction: column; gap: 8px; overflow-wrap: anywhere; }
  .does { display: flex; flex-wrap: wrap; gap: 6px; }
  .does button { min-height: 28px; padding: 0 12px; white-space: nowrap; border: 1px solid var(--edge); border-radius: 2px; }
  .does button:hover { background: var(--hover-2); border-color: var(--ink-hi); }
  .does .go { background: var(--blue); border-color: var(--blue); color: var(--on); font-weight: 600; }
  .does .go:hover { background: var(--blue-hover); }
</style>
