<script lang="ts">
  // Border: + adds one, − removes it, and it has a colour with opacity, a width and a style. It writes the `border`
  // shorthand back through a hidden data-style="border" field, which the editor engine commits like any other field.
  // A border the fields can't show (calc() width, several colours) keeps the raw CSS field.
  import { weft } from "../../lib/bridge.svelte.ts";
  import Section from "./Section.svelte";
  import Fld from "./Fld.svelte";
  import FxColor from "./FxColor.svelte";
  import { BORDER_STYLES, NEW_BORDER, formatBorder, lengthCss, lengthField, parseBorder, type Border } from "../../lib/cssfx.ts";

  let { value, inherited = "" }: { value: unknown, inherited?: unknown } = $props();
  const own = $derived(value != null && String(value).trim() !== "");
  const b = $derived(parseBorder(own ? value : inherited));
  const styles = $derived(b && b !== "none" && !BORDER_STYLES.includes(b.style) ? [...BORDER_STYLES, b.style] : BORDER_STYLES);
  let hidden = $state<HTMLInputElement | null>(null);

  function commit(next: string) {
    if (!hidden || (own && next === String(value).trim())) return;
    hidden.value = next;
    hidden.dispatchEvent(new Event("change", { bubbles: true }));
  }
  const set = (patch: Partial<Border>) => { if (b && b !== "none") commit(formatBorder({ ...b, ...patch })); };
  // Removing a border the layer gets from a class needs an explicit "none" on the layer; otherwise clearing is enough.
  const remove = () => commit(own && !String(inherited || "").trim() ? "" : "none");

  function setWidth(el: HTMLInputElement) {
    const v = lengthCss(el.value);
    if (v == null || v.startsWith("-")) {
      weft.toast(`“${el.value.trim()}” isn't a valid border width`, { ms: 3000 });
      el.value = b && b !== "none" ? lengthField(b.width) : "";
      return;
    }
    set({ width: v });
  }
  function step(e: KeyboardEvent) {
    if (e.key !== "ArrowUp" && e.key !== "ArrowDown") return;
    const el = e.currentTarget as HTMLInputElement;
    if (!/^\d*\.?\d+$/.test(el.value.trim())) return;
    e.preventDefault();
    e.stopPropagation();
    const n = Math.max(0, Number(el.value) + (e.key === "ArrowUp" ? 1 : -1) * (e.shiftKey ? 10 : 1));
    el.value = String(n);
    set({ width: lengthCss(String(n)) ?? "0" });
  }
</script>

{#if b === null}
  <Section key="node-border" title="Border" collapsible={false} info="This border uses CSS the fields can't show, so it is edited as text">
    <div class="grid2"><Fld label="CSS" key="border" value={value} placeholder={String(inherited || "none")} mono wide /></div>
  </Section>
{:else}
  <Section key="node-border" title="Border" collapsible={false} meta={!own && b !== "none" ? "from class" : ""}>
    {#snippet actions()}
      {#if b === "none"}<button type="button" class="icon-btn" data-fx-add="border" title="Add a border" aria-label="Add border" onclick={() => commit(formatBorder(NEW_BORDER))}><svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M8 3v10M3 8h10" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" /></svg></button>{/if}
    {/snippet}
    <input type="hidden" data-style="border" bind:this={hidden}>
    {#if b !== "none"}
      <div class="fx-item" class:inherited={!own} data-fx-border>
        <div class="fx-line">
          <FxColor color={b.color} label="Border color" onchange={(c) => set({ color: c })} />
          <button type="button" class="icon-btn" data-fx-remove title="Remove" aria-label="Remove border" onclick={remove}><svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M3.5 8h9" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" /></svg></button>
        </div>
        <div class="grid2">
          <label class="fld"><span>Width</span><input data-fx="width" value={lengthField(b.width)} onchange={(e) => setWidth(e.currentTarget as HTMLInputElement)} onkeydown={step}></label>
          <label class="fld"><span>Style</span><select data-fx="style" value={b.style} onchange={(e) => set({ style: (e.currentTarget as HTMLSelectElement).value })}>
            {#each styles as s (s)}<option value={s}>{s}</option>{/each}
          </select></label>
        </div>
      </div>
    {/if}
  </Section>
{/if}
