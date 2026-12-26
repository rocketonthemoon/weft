<script lang="ts">
  import type { Colour } from "./design.svelte.ts";
  import { orBack } from "./icons.ts";

  let { name, value, colours, none = false, ontry, onsave }: { none?: boolean; name: string; value: string; colours: Colour[]; ontry: (v: string) => void; onsave: (v: string, variable?: string) => void } = $props();
  let all = $state(false);
  let wrong = $state(false);
  const clear = $derived(value === "transparent");
  const hex = $derived(clear || value === "mixed" ? "" : value.toUpperCase());
  const shown = $derived(all ? colours : [...colours].sort((a, b) => Number(b.value === value) - Number(a.value === value)).slice(0, 4));
  const said = (n: string) => n.replace(/^--(?:color-|colour-)?/, "");

  function typed(e: Event & { currentTarget: HTMLInputElement }) {
    const said = e.currentTarget.value.trim().toLowerCase();
    wrong = false;
    if (!said || said === "none" || said === "transparent") {
      if (none && !clear) onsave("transparent");
      else e.currentTarget.value = clear ? "" : value.toUpperCase();
      return;
    }
    let v = said.replace(/^#?/, "#");
    // A name that every browser knows, such as teal.
    if (!/^#?[0-9a-f]{3,8}$/.test(said) && /^[a-z]+$/.test(said) && !/^(inherit|initial|unset|revert|currentcolor)$/.test(said) && CSS.supports("color", said)) {
      const pen = document.createElement("canvas").getContext("2d")!;
      pen.fillStyle = said;
      v = String(pen.fillStyle);
    }
    if (/^#[0-9a-f]{3}$/.test(v)) v = `#${[...v.slice(1)].map((c) => c + c).join("")}`;
    if (/^#(?:[0-9a-f]{6}|[0-9a-f]{8})$/.test(v)) onsave(v);
    else wrong = true;
  }
</script>

<div class="line">
  <span>{name}</span>
  <div class="box">
    <input type="color" aria-label="{name}, choose" value={/^#.{6}/.test(value) ? value.slice(0, 7) : "#ffffff"} class:clear oninput={(e) => ontry(e.currentTarget.value)} onchange={(e) => onsave(e.currentTarget.value)} />
    <input class="hex" aria-label="{name}, as #RRGGBB" value={hex} placeholder={value === "mixed" ? "Mixed" : "None"} spellcheck="false" aria-invalid={wrong} onchange={typed} oninput={() => (wrong = false)} onkeydown={(e) => { if (e.key === "Escape") wrong = false; orBack(hex)(e); }} />
    {#if none && !clear}<button class="none" aria-label="No fill" title="No fill" onclick={() => { wrong = false; onsave("transparent"); }}><i aria-hidden="true" class="codicon codicon-close"></i></button>{/if}
  </div>
</div>
{#if wrong}<p role="alert">Use a colour such as #0B655E.</p>{/if}
{#if colours.length}
  <div class="own">
    <span class="of">Project</span>
    <div class="list">
      {#each shown as c (c.name)}<button class:on={c.value === value} title={c.name} onclick={() => onsave(c.value, c.name)}><i style:background={c.value}></i><span>{said(c.name)}</span><small>{c.value.toUpperCase()}</small></button>{/each}
      {#if colours.length > shown.length || all}{#if colours.length > 4}<button class="more" onclick={() => (all = !all)}>{all ? "Fewer" : `All ${colours.length}`}</button>{/if}{/if}
    </div>
  </div>
{/if}

<style>
  .line { display: flex; align-items: center; gap: 8px; min-height: 30px; }
  .line > span, .of { flex: none; width: 76px; }
  .box { display: flex; flex: 1; align-items: center; gap: 6px; min-width: 0; height: 26px; padding: 0 6px; border: 1px solid var(--edge); border-radius: 2px; background: var(--field); }
  .box:focus-within { border-color: var(--blue); }
  input[type="color"] { flex: none; width: 14px; height: 14px; padding: 0; border: 1px solid var(--off); background: none; cursor: pointer; }
  input[type="color"]::-webkit-color-swatch-wrapper { padding: 0; }
  input[type="color"]::-webkit-color-swatch { border: 0; }
  .clear::-webkit-color-swatch { background: linear-gradient(to top right, #fff 46%, var(--madder) 46% 54%, #fff 54%) !important; }
  .hex { flex: 1; min-width: 0; padding: 0; border: 0; outline: 0; background: none; color: var(--ink-hi); font: 12px var(--mono); user-select: text; }
  .hex::placeholder { color: var(--ink-3); }
  p { margin: 0 0 4px 72px; font-size: 12px; color: var(--madder); }
  .none { display: grid; place-items: center; flex: none; width: 22px; height: 22px; margin-right: -4px; border-radius: 2px; }
  .none:hover { background: var(--hover-2); border-color: var(--ink-hi); }
  .own { display: flex; gap: 8px; margin: 2px -12px 0 0; }
  .of { padding-top: 2px; color: var(--ink-3); }
  .list { flex: 1; min-width: 0; }
  .list button { display: flex; align-items: center; gap: 8px; width: 100%; height: 22px; padding: 0 12px 0 6px; }
  .list button:hover { background: var(--hover); }
  .list .on { background: var(--well); color: var(--ink-hi); }
  .list i { flex: none; width: 12px; height: 12px; border: 1px solid var(--off); }
  .list span { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; text-align: left; }
  small { font: 11px var(--mono); color: var(--ink-3); }
  .list .more { color: var(--ink-hi); text-decoration: underline var(--edge); text-underline-offset: 3px; }
</style>
