<script lang="ts">
  import { orBack } from "./icons.ts";
  // auto: nothing sets it, so the page works it out. onauto: it can be that again.
  let { name, value, max, auto = false, ontry, onsave, onauto }: { name: string; value: string; max: number; auto?: boolean; ontry: (v: string) => void; onsave: (v: string) => void; onauto?: () => void } = $props();
  const px = $derived(/^-?[\d.]+px$/.test(value) ? Math.round(parseFloat(value) * 10) / 10 : value === "normal" ? 0 : null);
  const most = $derived(Math.max(max, Math.ceil((px ?? 0) * 1.25)));
  const open = $derived(auto || value === "mixed"); // a field without a number of its own
  const save = (e: Event & { currentTarget: HTMLInputElement }) => { const n = e.currentTarget.valueAsNumber; if (Number.isFinite(n) && n >= 0) onsave(`${n}px`); else if (!open) e.currentTarget.value = String(px); };
</script>

<div class="line">
  <span id="size-{name}">{name}</span>
  {#if open}
    <span class="said" title={auto ? "Auto" : undefined}>{auto ? "Auto" : ""}</span>
    <label class="box" title={auto ? "As large as it comes out. A number makes it fixed." : "The sides differ. A number sets all of them."}><input type="number" aria-label="{name} in pixels" min="0" value="" placeholder={auto ? String(px ?? "") : "Mixed"} onchange={save} onkeydown={orBack("")} /><small>px</small></label>
  {:else if px === null}<span class="said" title={value || "None"}>{value || "None"}</span>
  {:else}
    <input type="range" aria-labelledby="size-{name}" min="0" max={most} value={px} style:--at="{(px / most) * 100}%" oninput={(e) => { e.currentTarget.style.setProperty("--at", `${(+e.currentTarget.value / most) * 100}%`); ontry(`${e.currentTarget.value}px`); }} onchange={(e) => onsave(`${e.currentTarget.value}px`)} />
    <label class="box"><input type="number" aria-label="{name} in pixels" min="0" value={px} onchange={save} onkeydown={orBack(String(px))} /><small>px</small></label>
    {#if onauto}<button aria-label="{name}: Auto" title="Let the page work it out again" onclick={onauto}>Auto</button>{/if}
  {/if}
</div>

<style>
  .line { display: flex; align-items: center; gap: 8px; min-height: 30px; }
  .line > span:first-child { flex: none; width: 76px; }
  .said { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ink-3); }
  .box input::placeholder { color: var(--ink-3); }
  button { flex: none; color: var(--ink-hi); text-decoration: underline var(--edge); text-underline-offset: 3px; }
  button:hover { text-decoration: underline; }
  input[type="range"] { flex: 1; min-width: 0; height: 16px; margin: 0; appearance: none; background: none; cursor: pointer; }
  input[type="range"]::-webkit-slider-runnable-track { height: 2px; background: linear-gradient(to right, var(--blue) var(--at), var(--rib) var(--at)); }
  input[type="range"]::-webkit-slider-thumb { appearance: none; width: 4px; height: 14px; margin-top: -6px; border-radius: 0; background: var(--ink-hi); }
  .box { display: flex; align-items: center; flex: none; width: 74px; height: 26px; padding: 0 8px; border: 1px solid var(--edge); border-radius: 2px; background: var(--field); }
  .box:focus-within { border-color: var(--blue); }
  .box input { flex: 1; width: 0; min-width: 0; padding: 0; border: 0; outline: 0; background: none; color: var(--ink-hi); font: inherit; appearance: textfield; user-select: text; }
  .box input::-webkit-inner-spin-button { display: none; }
  small { color: var(--ink-3); }
</style>
