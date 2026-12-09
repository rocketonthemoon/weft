<script lang="ts">
  // Extensible Filters + section replacing the static 2-field BlurSection:
  // Supports Blur, Backdrop blur, Brightness, Contrast, Saturate, Hue rotate, and Grayscale with a type selector,
  // slider + numeric intensity input, non-destructive eye visibility toggle (data-weft-hidden-filters), and remove.
  // Compiles deterministically to CSS `filter` and `backdropFilter` while preserving unrecognized filter functions.
  import { weft } from "../../lib/bridge.svelte.ts";
  import Section from "./Section.svelte";
  import Fld from "./Fld.svelte";
  import EyeBtn from "./EyeBtn.svelte";
  import {
    FILTER_KINDS,
    FILTER_SPECS,
    formatFilterProp,
    formatHiddenAttr,
    mergeVisibleAndHidden,
    parseFilterProp,
    parseHiddenAttr,
    splitVisibleAndHidden,
    type FilterEntry,
    type FilterKind,
  } from "../../lib/cssfx.ts";

  type Styles = Record<string, unknown>;
  let {
    styles,
    inherited = {},
    attrs = {},
  }: {
    styles: Styles;
    inherited?: Styles;
    attrs?: Record<string, string>;
  } = $props();

  const own = (k: string) => styles[k] != null && String(styles[k]).trim() !== "";
  const hasVal = (v: unknown) => v != null && String(v).trim() !== "" && String(v).trim() !== "none";
  const parsedFilter = $derived(parseFilterProp(own("filter") ? styles.filter : inherited.filter, "filter"));
  const parsedBackdrop = $derived(parseFilterProp(own("backdropFilter") ? styles.backdropFilter : inherited.backdropFilter, "backdropFilter"));
  const hiddenEntries = $derived(parseHiddenAttr<FilterEntry>(attrs["data-weft-hidden-filters"]));
  const visibleEntries = $derived<FilterEntry[]>([
    ...(parsedFilter?.entries ?? []),
    ...(parsedBackdrop?.entries ?? []),
  ]);
  const merged = $derived(mergeVisibleAndHidden(visibleEntries, hiddenEntries));
  const anyOwn = $derived(own("filter") || own("backdropFilter"));
  const anyInh = $derived(hasVal(inherited.filter) || hasVal(inherited.backdropFilter));
  const isEmpty = $derived(merged.length === 0 && parsedFilter !== null && parsedBackdrop !== null);

  let patchEl = $state<HTMLInputElement | null>(null);
  let sliderDraft = $state<{ idx: number; val: number } | null>(null);

  $effect(() => {
    void styles;
    sliderDraft = null;
  });

  function commitMerged(nextMerged: { item: FilterEntry; hidden: boolean }[]) {
    if (!patchEl) return;
    const { visible, hidden } = splitVisibleAndHidden(nextMerged);
    const stylesPatch: Styles = {};
    if (parsedFilter !== null) {
      const nextF = formatFilterProp(visible, parsedFilter.extras, "filter");
      const targetF = nextF ?? (hasVal(inherited.filter) ? "none" : null);
      if ((own("filter") && (targetF ?? "") !== String(styles.filter ?? "")) || (!own("filter") && targetF !== null)) {
        stylesPatch.filter = targetF;
      }
    }
    if (parsedBackdrop !== null) {
      const nextB = formatFilterProp(visible, parsedBackdrop.extras, "backdropFilter");
      const targetB = nextB ?? (hasVal(inherited.backdropFilter) ? "none" : null);
      if ((own("backdropFilter") && (targetB ?? "") !== String(styles.backdropFilter ?? "")) || (!own("backdropFilter") && targetB !== null)) {
        stylesPatch.backdropFilter = targetB;
      }
    }
    const nextHiddenAttr = formatHiddenAttr(hidden);
    const attrsPatch: Record<string, unknown> = {};
    if ((nextHiddenAttr ?? null) !== (attrs["data-weft-hidden-filters"] ?? null)) {
      attrsPatch["data-weft-hidden-filters"] = nextHiddenAttr;
    }
    if (!Object.keys(stylesPatch).length && !Object.keys(attrsPatch).length) return;
    patchEl.value = JSON.stringify({
      ...(Object.keys(stylesPatch).length ? { styles: stylesPatch } : {}),
      ...(Object.keys(attrsPatch).length ? { attrs: attrsPatch } : {}),
    });
    patchEl.dispatchEvent(new Event("change", { bubbles: true }));
  }

  function addFilter() {
    const used = new Set(merged.map((m) => m.item.kind));
    const availableKinds = FILTER_KINDS.filter((k) => {
      const t = FILTER_SPECS[k].target;
      return (t === "filter" ? parsedFilter !== null : parsedBackdrop !== null);
    });
    const nextKind = availableKinds.find((k) => !used.has(k)) || availableKinds[0] || "blur";
    commitMerged([
      ...merged.map(({ item, hidden }) => ({ item, hidden })),
      { item: { kind: nextKind, value: FILTER_SPECS[nextKind].def }, hidden: false },
    ]);
  }

  function changeKind(idx: number, kind: FilterKind) {
    commitMerged(merged.map((m, j) => (j === idx ? { item: { kind, value: FILTER_SPECS[kind].def }, hidden: m.hidden } : { item: m.item, hidden: m.hidden })));
  }

  function setValue(idx: number, val: number) {
    commitMerged(merged.map((m, j) => (j === idx ? { item: { ...m.item, value: val }, hidden: m.hidden } : { item: m.item, hidden: m.hidden })));
  }

  function toggleVisibility(idx: number) {
    commitMerged(merged.map((m, j) => (j === idx ? { item: m.item, hidden: !m.hidden } : { item: m.item, hidden: m.hidden })));
  }

  function removeFilter(idx: number) {
    commitMerged(merged.filter((_, j) => j !== idx).map(({ item, hidden }) => ({ item, hidden })));
  }

  function onNumChange(idx: number, e: Event) {
    const el = e.currentTarget as HTMLInputElement;
    const item = merged[idx]?.item;
    if (!item) return;
    const spec = FILTER_SPECS[item.kind];
    const clean = el.value.trim().replace(/(px|%|deg)$/i, "").trim();
    const n = Number(clean);
    if (!clean || !Number.isFinite(n)) {
      weft.toast(`“${el.value.trim()}” isn't a valid ${spec.label.toLowerCase()}`, { ms: 3000 });
      el.value = String(item.value);
      return;
    }
    if (spec.min >= 0 && n < 0) {
      weft.toast(`${spec.label} can't be negative`, { ms: 3000 });
      el.value = String(item.value);
      return;
    }
    setValue(idx, Math.round(n * 100) / 100);
  }

  function onNumKey(idx: number, e: KeyboardEvent) {
    if (e.key !== "ArrowUp" && e.key !== "ArrowDown") return;
    const el = e.currentTarget as HTMLInputElement;
    const item = merged[idx]?.item;
    if (!item) return;
    const spec = FILTER_SPECS[item.kind];
    const raw = el.value.trim().replace(/(px|%|deg)$/i, "").trim();
    if (!/^-?\d*\.?\d+$/.test(raw)) return;
    e.preventDefault();
    e.stopPropagation();
    const delta = (e.key === "ArrowUp" ? 1 : -1) * (e.shiftKey ? 10 : 1);
    const next = Math.max(spec.min, Math.round((Number(raw) + delta) * 100) / 100);
    el.value = String(next);
    setValue(idx, next);
  }
</script>

<Section key="node-filters" title="Filters" collapsible={false} empty={isEmpty} meta={!anyOwn && anyInh && merged.some((m) => !m.hidden) ? "from class" : ""}>
  {#snippet actions()}
    <button
      type="button"
      class="icon-btn"
      data-fx-add="filter"
      disabled={parsedFilter === null && parsedBackdrop === null}
      title="Add a filter"
      aria-label="Add filter"
      onclick={addFilter}
    >
      <svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M8 3v10M3 8h10" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" /></svg>
    </button>
  {/snippet}
  <input type="hidden" data-patch bind:this={patchEl}>

  {#if parsedFilter === null}
    <div class="grid2"><Fld label="Filter" key="filter" value={styles.filter} placeholder={String(inherited.filter ?? "none")} mono wide /></div>
  {/if}
  {#if parsedBackdrop === null}
    <div class="grid2"><Fld label="Backdrop" key="backdropFilter" value={styles.backdropFilter} placeholder={String(inherited.backdropFilter ?? "none")} mono wide /></div>
  {/if}

  {#each merged as { item, hidden }, idx (idx)}
    {@const spec = FILTER_SPECS[item.kind]}
    {@const shownVal = sliderDraft && sliderDraft.idx === idx ? sliderDraft.val : item.value}
    <div class="fx-item fx-filter-item" class:inherited={!anyOwn && !hidden} class:is-hidden={hidden} data-fx-filter={idx}>
      <div class="fx-line">
        <label class="fld fx-filter-kind">
          <select data-fx="filter-kind" aria-label="Filter type" value={item.kind} onchange={(e) => changeKind(idx, (e.currentTarget as HTMLSelectElement).value as FilterKind)}>
            {#each FILTER_KINDS as k (k)}
              <option value={k} disabled={FILTER_SPECS[k].target === "filter" ? parsedFilter === null : parsedBackdrop === null}>{FILTER_SPECS[k].label}</option>
            {/each}
          </select>
        </label>
        <EyeBtn {hidden} label={spec.label.toLowerCase()} onclick={() => toggleVisibility(idx)} />
        <button type="button" class="icon-btn" data-fx-remove title="Remove filter" aria-label="Remove filter" onclick={() => removeFilter(idx)}>
          <svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M3.5 8h9" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" /></svg>
        </button>
      </div>
      <div class="fx-filter-ctrl">
        <input
          type="range"
          class="fx-filter-slider"
          min={spec.min}
          max={spec.max}
          step={spec.step}
          aria-label={`${spec.label} slider`}
          value={Math.max(spec.min, Math.min(spec.max, shownVal))}
          oninput={(e) => { sliderDraft = { idx, val: Number((e.currentTarget as HTMLInputElement).value) }; }}
          onchange={(e) => {
            const v = Number((e.currentTarget as HTMLInputElement).value);
            sliderDraft = null;
            setValue(idx, v);
          }}
        />
        <label class="fld fx-filter-num">
          <input data-fx="filter-value" aria-label={spec.label} value={String(shownVal)} onchange={(e) => onNumChange(idx, e)} onkeydown={(e) => onNumKey(idx, e)} />
          <span class="unit">{spec.unit}</span>
        </label>
      </div>
    </div>
  {/each}
</Section>
