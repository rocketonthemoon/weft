<script lang="ts">
  // Shadows or Inner shadows, as a list like Sketch's and Figma's: + adds one, − removes it, and each has its colour,
  // opacity, X, Y, blur and spread. Both sections edit the same box-shadow (inner ones are the `inset` entries), so
  // each writes the whole list back through a hidden data-style="boxShadow" field: the editor engine commits that like
  // any other field (undo, validation, the agent's view). A value these can't show as fields keeps the raw CSS field.
  import { weft } from "../../lib/bridge.svelte.ts";
  import Section from "./Section.svelte";
  import Fld from "./Fld.svelte";
  import FxColor from "./FxColor.svelte";
  import { NEW_INNER_SHADOW, NEW_SHADOW, formatShadows, lengthCss, lengthField, parseShadows, type Shadow } from "../../lib/cssfx.ts";

  let { value, inherited = "", inner = false }: { value: unknown, inherited?: unknown, inner?: boolean } = $props();
  const own = $derived(value != null && String(value).trim() !== "");
  const raw = $derived(String((own ? value : inherited) ?? ""));
  const all = $derived(parseShadows(raw));
  const rows = $derived((all || []).map((s, i) => ({ s, i })).filter(({ s }) => s.inset === inner));
  const title = $derived(inner ? "Inner shadows" : "Shadows");
  const fields = [["X", "x"], ["Y", "y"], ["Blur", "blur"], ["Spread", "spread"]] as const;
  const NON_NEGATIVE = new Set(["blur"]);
  let hidden = $state<HTMLInputElement | null>(null);

  function commit(list: Shadow[]) {
    // No shadows left on a layer whose class has some: "none" keeps them off (clearing would bring the class's back).
    const next = formatShadows(list) || (String(inherited ?? "").trim() ? "none" : "");
    if (!hidden || (own && next === String(value).trim())) return;
    hidden.value = next;
    hidden.dispatchEvent(new Event("change", { bubbles: true }));
  }
  const set = (i: number, patch: Partial<Shadow>) => commit((all || []).map((s, j) => (j === i ? { ...s, ...patch } : s)));
  const add = () => commit([...(all || []), { ...(inner ? NEW_INNER_SHADOW : NEW_SHADOW) }]);
  const remove = (i: number) => commit((all || []).filter((_, j) => j !== i));

  function setLength(i: number, k: "x" | "y" | "blur" | "spread", el: HTMLInputElement) {
    const v = lengthCss(el.value);
    if (v == null || (NON_NEGATIVE.has(k) && v.startsWith("-"))) {
      weft.toast(`“${el.value.trim()}” isn't a valid ${k === "x" || k === "y" ? k.toUpperCase() : k}`, { ms: 3000 });
      el.value = lengthField((all || [])[i][k]);
      return;
    }
    set(i, { [k]: v });
  }
  // Arrow keys step a plain number by 1 (Shift: 10), as in the other fields.
  function step(e: KeyboardEvent, i: number, k: "x" | "y" | "blur" | "spread") {
    if (e.key !== "ArrowUp" && e.key !== "ArrowDown") return;
    const el = e.currentTarget as HTMLInputElement;
    if (!/^-?\d*\.?\d+$/.test(el.value.trim())) return;
    e.preventDefault();
    e.stopPropagation();
    let n = Number(el.value) + (e.key === "ArrowUp" ? 1 : -1) * (e.shiftKey ? 10 : 1);
    if (NON_NEGATIVE.has(k)) n = Math.max(0, n);
    el.value = String(n);
    set(i, { [k]: lengthCss(String(n)) ?? "0" });
  }
</script>

{#if all === null}
  {#if !inner}
    <Section key="node-shadows" title="Shadows" collapsible={false} info="This shadow uses CSS the fields can't show (var() or calc() lengths), so it is edited as text">
      <div class="grid2"><Fld label="CSS" key="boxShadow" value={value} placeholder={String(inherited || "none")} mono wide /></div>
    </Section>
  {/if}
{:else}
  <Section key={inner ? "node-inner-shadows" : "node-shadows"} {title} collapsible={false} meta={!own && rows.length ? "from class" : ""}>
    {#snippet actions()}
      <button type="button" class="icon-btn" data-fx-add={inner ? "inner-shadow" : "shadow"} title={`Add ${inner ? "an inner shadow" : "a shadow"}`} aria-label={`Add ${inner ? "inner shadow" : "shadow"}`} onclick={add}><svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M8 3v10M3 8h10" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" /></svg></button>
    {/snippet}
    <input type="hidden" data-style="boxShadow" bind:this={hidden}>
    {#each rows as { s, i } (i)}
      <div class="fx-item" class:inherited={!own} data-fx-shadow={i}>
        <div class="fx-line">
          <FxColor color={s.color} label={inner ? "Inner shadow color" : "Shadow color"} onchange={(c) => set(i, { color: c })} />
          <button type="button" class="icon-btn" data-fx-remove title="Remove" aria-label={`Remove ${inner ? "inner shadow" : "shadow"}`} onclick={() => remove(i)}><svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M3.5 8h9" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" /></svg></button>
        </div>
        <div class="grid2">
          {#each fields as [label, k] (k)}
            <label class="fld"><span>{label}</span><input data-fx={k} value={lengthField(s[k])} onchange={(e) => setLength(i, k, e.currentTarget as HTMLInputElement)} onkeydown={(e) => step(e, i, k)}></label>
          {/each}
        </div>
      </div>
    {/each}
  </Section>
{/if}
