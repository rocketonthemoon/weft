<script lang="ts">
  // Shadows or Inner shadows: + adds one, eye hides non-destructively (data-weft-hidden-shadows), − removes it.
  // When empty, collapses to a strict 32px header (+). Unparseable CSS falls back to the raw boxShadow field.
  import { weft } from "../../lib/bridge.svelte.ts";
  import Section from "./Section.svelte";
  import Fld from "./Fld.svelte";
  import FxColor from "./FxColor.svelte";
  import EyeBtn from "./EyeBtn.svelte";
  import {
    NEW_INNER_SHADOW,
    NEW_SHADOW,
    formatHiddenAttr,
    formatShadows,
    lengthCss,
    lengthField,
    mergeVisibleAndHidden,
    parseHiddenAttr,
    parseShadows,
    splitVisibleAndHidden,
    type Shadow,
  } from "../../lib/cssfx.ts";

  let {
    value,
    inherited = "",
    attrs = {},
    rootVars = {},
    inner = false,
  }: {
    value: unknown;
    inherited?: unknown;
    attrs?: Record<string, string>;
    rootVars?: Record<string, string>;
    inner?: boolean;
  } = $props();

  const own = $derived(value != null && String(value).trim() !== "");
  const raw = $derived(String((own ? value : inherited) ?? ""));
  const all = $derived(parseShadows(raw));
  const hiddenEntries = $derived(parseHiddenAttr<Shadow>(attrs["data-weft-hidden-shadows"]));
  const merged = $derived(all !== null ? mergeVisibleAndHidden(all, hiddenEntries) : []);
  const rows = $derived(merged.map((m, mergedIdx) => ({ ...m, mergedIdx })).filter(({ item }) => item.inset === inner));
  const title = $derived(inner ? "Inner shadows" : "Shadows");
  const fields = [["X", "x"], ["Y", "y"], ["Blur", "blur"], ["Spread", "spread"]] as const;
  const NON_NEGATIVE = new Set(["blur"]);
  let patchEl = $state<HTMLInputElement | null>(null);

  function commitMerged(nextMerged: { item: Shadow; hidden: boolean }[]) {
    if (!patchEl) return;
    const { visible, hidden } = splitVisibleAndHidden(nextMerged);
    const nextBoxShadow: string | null = formatShadows(visible) || (String(inherited ?? "").trim() ? "none" : null);
    const nextHiddenAttr = formatHiddenAttr(hidden);
    const stylesPatch: Record<string, unknown> = {};
    if (!(own && (nextBoxShadow ?? "") === String(value ?? "").trim()) && !(!own && nextBoxShadow === null)) {
      stylesPatch.boxShadow = nextBoxShadow;
    }
    const attrsPatch: Record<string, unknown> = {};
    const curHidden = attrs["data-weft-hidden-shadows"] ?? null;
    if ((nextHiddenAttr ?? null) !== curHidden) {
      attrsPatch["data-weft-hidden-shadows"] = nextHiddenAttr;
    }
    if (!Object.keys(stylesPatch).length && !Object.keys(attrsPatch).length) return;
    patchEl.value = JSON.stringify({
      ...(Object.keys(stylesPatch).length ? { styles: stylesPatch } : {}),
      ...(Object.keys(attrsPatch).length ? { attrs: attrsPatch } : {}),
    });
    patchEl.dispatchEvent(new Event("change", { bubbles: true }));
  }

  const set = (mergedIdx: number, patch: Partial<Shadow>) =>
    commitMerged(merged.map((m, j) => (j === mergedIdx ? { item: { ...m.item, ...patch }, hidden: m.hidden } : m)));
  const add = () =>
    commitMerged([...merged.map(({ item, hidden }) => ({ item, hidden })), { item: { ...(inner ? NEW_INNER_SHADOW : NEW_SHADOW) }, hidden: false }]);
  const remove = (mergedIdx: number) =>
    commitMerged(merged.filter((_, j) => j !== mergedIdx).map(({ item, hidden }) => ({ item, hidden })));
  const toggleVisibility = (mergedIdx: number) =>
    commitMerged(merged.map((m, j) => (j === mergedIdx ? { item: m.item, hidden: !m.hidden } : { item: m.item, hidden: m.hidden })));

  function setLength(mergedIdx: number, k: "x" | "y" | "blur" | "spread", el: HTMLInputElement) {
    if (weft.h.isCancelling(el)) return;
    const v = lengthCss(el.value);
    if (v == null || (NON_NEGATIVE.has(k) && v.startsWith("-"))) {
      weft.toast(`“${el.value.trim()}” isn't a valid ${k === "x" || k === "y" ? k.toUpperCase() : k}`, { ms: 3000 });
      el.value = lengthField(merged[mergedIdx].item[k]);
      return;
    }
    set(mergedIdx, { [k]: v });
  }

  function step(e: KeyboardEvent, mergedIdx: number, k: "x" | "y" | "blur" | "spread") {
    if (e.key !== "ArrowUp" && e.key !== "ArrowDown") return;
    const el = e.currentTarget as HTMLInputElement;
    if (!/^-?\d*\.?\d+$/.test(el.value.trim())) return;
    e.preventDefault();
    e.stopPropagation();
    let n = Number(el.value) + (e.key === "ArrowUp" ? 1 : -1) * (e.shiftKey ? 10 : 1);
    if (NON_NEGATIVE.has(k)) n = Math.max(0, n);
    el.value = String(n);
    set(mergedIdx, { [k]: lengthCss(String(n)) ?? "0" });
  }
</script>

{#if all === null}
  {#if !inner}
    <Section key="node-shadows" title="Shadows" collapsible={false} info="This shadow uses CSS the fields can't show (var() or calc() lengths), so it is edited as text">
      <div class="grid2"><Fld label="CSS" key="boxShadow" value={value} placeholder={String(inherited || "none")} mono wide /></div>
    </Section>
  {/if}
{:else}
  <Section key={inner ? "node-inner-shadows" : "node-shadows"} {title} collapsible={false} empty={rows.length === 0} meta={!own && rows.some((r) => !r.hidden) ? "from class" : ""}>
    {#snippet actions()}
      <button type="button" class="icon-btn" data-fx-add={inner ? "inner-shadow" : "shadow"} title={`Add ${inner ? "an inner shadow" : "a shadow"}`} aria-label={`Add ${inner ? "inner shadow" : "shadow"}`} onclick={add}><svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M8 3v10M3 8h10" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" /></svg></button>
    {/snippet}
    <input type="hidden" data-patch bind:this={patchEl}>
    {#each rows as { item: s, hidden, mergedIdx } (mergedIdx)}
      <div class="fx-item" class:inherited={!own && !hidden} class:is-hidden={hidden} data-fx-shadow={mergedIdx}>
        <div class="fx-line">
          <FxColor color={s.color} label={inner ? "Inner shadow color" : "Shadow color"} {rootVars} onchange={(c) => set(mergedIdx, { color: c })} />
          <EyeBtn {hidden} label={inner ? "inner shadow" : "shadow"} onclick={() => toggleVisibility(mergedIdx)} />
          <button type="button" class="icon-btn" data-fx-remove title="Remove" aria-label={`Remove ${inner ? "inner shadow" : "shadow"}`} onclick={() => remove(mergedIdx)}><svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M3.5 8h9" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" /></svg></button>
        </div>
        <div class="grid2">
          {#each fields as [label, k] (k)}
            <label class="fld"><span>{label}</span><input data-fx={k} value={lengthField(s[k])} onchange={(e) => setLength(mergedIdx, k, e.currentTarget as HTMLInputElement)} onkeydown={(e) => step(e, mergedIdx, k)}></label>
          {/each}
        </div>
      </div>
    {/each}
  </Section>
{/if}
