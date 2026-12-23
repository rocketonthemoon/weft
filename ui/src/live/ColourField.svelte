<script lang="ts">
  import type { Colour } from "./design.svelte.ts";

  let { name, value, colours, ontry, onsave }: { name: string; value: string; colours: Colour[]; ontry: (v: string) => void; onsave: (v: string, variable?: string) => void } = $props();
  let all = $state(false);
  const clear = $derived(value === "transparent");
  const shown = $derived(all ? colours : [...colours].sort((a, b) => Number(b.value === value) - Number(a.value === value)).slice(0, 4));
  const said = (n: string) => n.replace(/^--(?:color-|colour-)?/, "");

  function typed(e: Event & { currentTarget: HTMLInputElement }) {
    let v = e.currentTarget.value.trim().replace(/^#?/, "#").toLowerCase();
    if (/^#[0-9a-f]{3}$/.test(v)) v = `#${[...v.slice(1)].map((c) => c + c).join("")}`;
    if (/^#(?:[0-9a-f]{6}|[0-9a-f]{8})$/.test(v)) onsave(v);
    else e.currentTarget.value = clear ? "" : value;
  }
</script>

<div class="line">
  <span>{name}</span>
  <div class="box">
    <input type="color" aria-label="{name}, choose" value={/^#.{6}/.test(value) ? value.slice(0, 7) : "#ffffff"} class:clear oninput={(e) => ontry(e.currentTarget.value)} onchange={(e) => onsave(e.currentTarget.value)} />
    <input class="hex" aria-label="{name}, as #RRGGBB" value={clear || value === "mixed" ? "" : value.toUpperCase()} placeholder={value === "mixed" ? "Mixed" : "None"} spellcheck="false" onchange={typed} />
  </div>
</div>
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
  .line > span, .of { flex: none; width: 64px; }
  .box { display: flex; flex: 1; align-items: center; gap: 6px; min-width: 0; height: 26px; padding: 0 6px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--field); }
  .box:focus-within { border-color: var(--blue); }
  input[type="color"] { flex: none; width: 14px; height: 14px; padding: 0; border: 1px solid #6e6e6e; background: none; cursor: pointer; }
  input[type="color"]::-webkit-color-swatch-wrapper { padding: 0; }
  input[type="color"]::-webkit-color-swatch { border: 0; }
  .clear::-webkit-color-swatch { background: linear-gradient(to top right, #fff 46%, #f85149 46% 54%, #fff 54%) !important; }
  .hex { flex: 1; min-width: 0; padding: 0; border: 0; outline: 0; background: none; color: var(--ink-hi); font: 12px var(--mono); user-select: text; }
  .hex::placeholder { color: var(--ink-3); }
  .own { display: flex; gap: 8px; margin: 2px -12px 0 0; }
  .of { padding-top: 2px; color: var(--ink-3); }
  .list { flex: 1; min-width: 0; }
  .list button { display: flex; align-items: center; gap: 8px; width: 100%; height: 22px; padding: 0 12px 0 6px; }
  .list button:hover { background: var(--hover); }
  .list .on { background: #37373d; color: var(--ink-hi); }
  .list i { flex: none; width: 12px; height: 12px; border: 1px solid #6e6e6e; }
  .list span { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; text-align: left; }
  small { font: 11px var(--mono); color: var(--ink-3); }
  .list .more { color: #4daafc; }
</style>
