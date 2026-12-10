<script lang="ts">
  // Per-side Border inspector: All / Top / Right / Bottom / Left, line style settings popover, non-destructive eye
  // visibility toggle (stored in data-weft-hidden-border), and + additive 32px collapsed header when unset.
  import { weft } from "../../lib/bridge.svelte.ts";
  import Section from "./Section.svelte";
  import Fld from "./Fld.svelte";
  import FxColor from "./FxColor.svelte";
  import EyeBtn from "./EyeBtn.svelte";
  import {
    BORDER_SIDES,
    BORDER_SIDE_KEYS,
    BORDER_STYLES,
    NEW_BORDER,
    formatBorder,
    lengthCss,
    lengthField,
    parseBorder,
    type Border,
    type BorderSide,
  } from "../../lib/cssfx.ts";

  type Styles = Record<string, unknown>;
  type HiddenBorderState = { side: BorderSide, borders: Record<string, string> };

  let {
    styles,
    inherited = {},
    attrs = {},
    rootVars = {},
  }: {
    styles: Styles;
    inherited?: Styles;
    attrs?: Record<string, string>;
    rootVars?: Record<string, string>;
  } = $props();

  const SIDE_LABELS: Record<BorderSide, [string, string]> = {
    all: ["All", "All sides"],
    top: ["T", "Top border"],
    right: ["R", "Right border"],
    bottom: ["B", "Bottom border"],
    left: ["L", "Left border"],
  };

  let patchEl = $state<HTMLInputElement | null>(null);
  let settingsOpen = $state(false);
  let settingsPopEl = $state<HTMLDivElement | null>(null);

  function parseHiddenBorder(raw: unknown): HiddenBorderState | null {
    if (typeof raw !== "string" || !raw.trim()) return null;
    try {
      const obj = JSON.parse(raw);
      if (obj && typeof obj === "object" && obj.borders && typeof obj.borders === "object") {
        const side: BorderSide = BORDER_SIDES.includes(obj.side) ? obj.side : "all";
        return { side, borders: obj.borders as Record<string, string> };
      }
    } catch {}
    return null;
  }

  const hiddenBorder = $derived(parseHiddenBorder(attrs["data-weft-hidden-border"]));

  const hasVal = (v: unknown) => v != null && String(v).trim() !== "" && String(v).trim() !== "none";
  const anyOwn = $derived(BORDER_SIDES.some((s) => hasVal(styles[BORDER_SIDE_KEYS[s]])));
  const anyInh = $derived(BORDER_SIDES.some((s) => hasVal(inherited[BORDER_SIDE_KEYS[s]])));

  function readSide(s: BorderSide, src: Styles): Border | "none" | null {
    const key = BORDER_SIDE_KEYS[s];
    const own = styles[key] != null && String(styles[key]).trim() !== "";
    return parseBorder(own ? src[key] : inherited[key]);
  }

  const detectedSide = $derived.by((): BorderSide => {
    if (hasVal(styles.border)) return "all";
    const ownSide = (["top", "right", "bottom", "left"] as const).find((s) => hasVal(styles[BORDER_SIDE_KEYS[s]]));
    if (ownSide) return ownSide;
    if (hiddenBorder) return hiddenBorder.side;
    if (hasVal(inherited.border)) return "all";
    const inhSide = (["top", "right", "bottom", "left"] as const).find((s) => hasVal(inherited[BORDER_SIDE_KEYS[s]]));
    return inhSide || "all";
  });

  let selectedSide = $state<BorderSide>("all");
  $effect(() => {
    selectedSide = detectedSide;
  });

  $effect(() => {
    void styles;
    settingsOpen = false;
  });

  $effect(() => {
    if (!settingsOpen) return;
    const onDown = (e: PointerEvent) => {
      if (settingsPopEl && !settingsPopEl.contains(e.target as Node)) settingsOpen = false;
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") settingsOpen = false;
    };
    window.addEventListener("pointerdown", onDown, true);
    window.addEventListener("keydown", onKey);
    return () => {
      window.removeEventListener("pointerdown", onDown, true);
      window.removeEventListener("keydown", onKey);
    };
  });

  const isHidden = $derived(!anyOwn && Boolean(hiddenBorder));
  const activeSource = $derived<Styles>(isHidden && hiddenBorder ? hiddenBorder.borders : styles);
  const activeKey = $derived(BORDER_SIDE_KEYS[selectedSide]);
  const activeOwn = $derived(activeSource[activeKey] != null && String(activeSource[activeKey]).trim() !== "");
  const b = $derived(isHidden ? parseBorder(activeSource[activeKey]) : readSide(selectedSide, styles));
  const anyVisible = $derived(BORDER_SIDES.some((s) => {
    const res = readSide(s, styles);
    return res !== "none";
  }));
  const isEmpty = $derived(!anyVisible && !hiddenBorder);
  const rawUnparseable = $derived(b === null);
  const styleOpts = $derived(b && b !== "none" && !BORDER_STYLES.includes(b.style) ? [...BORDER_STYLES, b.style] : BORDER_STYLES);

  function commitPatch(nextStyles: Styles, nextAttrs?: Record<string, unknown>) {
    if (!patchEl) return;
    const payload: { styles?: Styles; attrs?: Record<string, unknown> } = {};
    if (Object.keys(nextStyles).length) payload.styles = nextStyles;
    if (nextAttrs && Object.keys(nextAttrs).length) payload.attrs = nextAttrs;
    if (!payload.styles && !payload.attrs) return;
    patchEl.value = JSON.stringify(payload);
    patchEl.dispatchEvent(new Event("change", { bubbles: true }));
  }

  function clearValFor(key: string) {
    return hasVal(inherited[key]) ? "none" : null;
  }

  function add() {
    const key = BORDER_SIDE_KEYS[selectedSide];
    const nextStyles: Styles = { [key]: formatBorder(NEW_BORDER) };
    if (selectedSide === "all") {
      for (const s of ["top", "right", "bottom", "left"] as const) {
        const k = BORDER_SIDE_KEYS[s];
        if (styles[k] != null || hasVal(inherited[k])) nextStyles[k] = clearValFor(k);
      }
    }
    commitPatch(nextStyles, hiddenBorder ? { "data-weft-hidden-border": null } : undefined);
  }

  function commitSide(patch: Partial<Border>, targetSide: BorderSide = selectedSide) {
    const cur = b && b !== "none" ? b : NEW_BORDER;
    const nextVal = formatBorder({ ...cur, ...patch });
    const key = BORDER_SIDE_KEYS[targetSide];
    if (isHidden && hiddenBorder) {
      const nextBorders = { ...hiddenBorder.borders, [key]: nextVal };
      commitPatch({}, { "data-weft-hidden-border": JSON.stringify({ side: targetSide, borders: nextBorders }) });
      return;
    }
    const nextStyles: Styles = { [key]: nextVal };
    if (targetSide === "all") {
      for (const s of ["top", "right", "bottom", "left"] as const) {
        const k = BORDER_SIDE_KEYS[s];
        if (styles[k] != null) nextStyles[k] = null;
      }
    }
    commitPatch(nextStyles);
  }

  function switchSide(nextSide: BorderSide) {
    if (nextSide === selectedSide) return;
    const prevKey = BORDER_SIDE_KEYS[selectedSide];
    // Switching from "All" to a specific side promotes the shorthand border onto that side if no per-side borders exist yet.
    if (selectedSide === "all" && nextSide !== "all" && b && b !== "none" && !(["top", "right", "bottom", "left"] as const).some((s) => hasVal(activeSource[BORDER_SIDE_KEYS[s]]))) {
      const val = formatBorder(b);
      if (isHidden && hiddenBorder) {
        selectedSide = nextSide;
        commitPatch({}, { "data-weft-hidden-border": JSON.stringify({ side: nextSide, borders: { [BORDER_SIDE_KEYS[nextSide]]: val } }) });
        return;
      }
      selectedSide = nextSide;
      commitPatch({ [prevKey]: clearValFor(prevKey), [BORDER_SIDE_KEYS[nextSide]]: val });
      return;
    }
    // Switching back to "All" folds the active side into shorthand `border`.
    if (nextSide === "all" && selectedSide !== "all" && b && b !== "none") {
      const val = formatBorder(b);
      const nextStyles: Styles = { border: val };
      for (const s of ["top", "right", "bottom", "left"] as const) {
        const k = BORDER_SIDE_KEYS[s];
        if (styles[k] != null) nextStyles[k] = null;
      }
      if (isHidden) {
        selectedSide = "all";
        commitPatch({}, { "data-weft-hidden-border": JSON.stringify({ side: "all", borders: { border: val } }) });
        return;
      }
      selectedSide = "all";
      commitPatch(nextStyles);
      return;
    }
    selectedSide = nextSide;
  }

  function toggleVisibility() {
    if (isHidden && hiddenBorder) {
      commitPatch(hiddenBorder.borders, { "data-weft-hidden-border": null });
      return;
    }
    const saved: Record<string, string> = {};
    const cleared: Styles = {};
    for (const s of BORDER_SIDES) {
      const k = BORDER_SIDE_KEYS[s];
      if (hasVal(styles[k])) {
        saved[k] = String(styles[k]).trim();
        cleared[k] = clearValFor(k);
      } else if (!anyOwn && hasVal(inherited[k])) {
        saved[k] = String(inherited[k]).trim();
        cleared[k] = "none";
      }
    }
    if (!Object.keys(saved).length) return;
    commitPatch(cleared, { "data-weft-hidden-border": JSON.stringify({ side: selectedSide, borders: saved }) });
  }

  function remove() {
    if (isHidden && hiddenBorder) {
      commitPatch({}, { "data-weft-hidden-border": null });
      return;
    }
    const cleared: Styles = {};
    if (selectedSide === "all") {
      for (const s of BORDER_SIDES) {
        const k = BORDER_SIDE_KEYS[s];
        if (styles[k] != null || hasVal(inherited[k])) cleared[k] = clearValFor(k);
      }
    } else {
      cleared[activeKey] = clearValFor(activeKey);
    }
    commitPatch(cleared, hiddenBorder ? { "data-weft-hidden-border": null } : undefined);
  }

  function setWidth(el: HTMLInputElement) {
    if (weft.h.isCancelling(el)) return;
    const v = lengthCss(el.value);
    if (v == null || v.startsWith("-")) {
      weft.toast(`“${el.value.trim()}” isn't a valid border width`, { ms: 3000 });
      el.value = b && b !== "none" ? lengthField(b.width) : "";
      return;
    }
    commitSide({ width: v });
  }

  function step(e: KeyboardEvent) {
    if (e.key !== "ArrowUp" && e.key !== "ArrowDown") return;
    const el = e.currentTarget as HTMLInputElement;
    if (!/^\d*\.?\d+$/.test(el.value.trim())) return;
    e.preventDefault();
    e.stopPropagation();
    const n = Math.max(0, Number(el.value) + (e.key === "ArrowUp" ? 1 : -1) * (e.shiftKey ? 10 : 1));
    el.value = String(n);
    commitSide({ width: lengthCss(String(n)) ?? "0" });
  }
</script>

{#if rawUnparseable}
  <Section key="node-border" title="Border" collapsible={false} info="This border uses CSS the fields can't show, so it is edited as text">
    <div class="grid2"><Fld label="CSS" key={activeKey} value={styles[activeKey]} placeholder={String(inherited[activeKey] || "none")} mono wide /></div>
  </Section>
{:else}
  <Section key="node-border" title="Border" collapsible={false} empty={isEmpty} meta={!anyOwn && anyInh && !isHidden ? "from class" : ""}>
    {#snippet actions()}
      {#if isEmpty}
        <button type="button" class="icon-btn" data-fx-add="border" title="Add a border" aria-label="Add border" onclick={add}>
          <svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M8 3v10M3 8h10" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" /></svg>
        </button>
      {/if}
    {/snippet}
    <input type="hidden" data-patch bind:this={patchEl}>
    {#if !isEmpty}
      <div class="fx-item" class:inherited={!activeOwn && !isHidden} class:is-hidden={isHidden} data-fx-border>
        <div class="fx-line">
          <FxColor color={b && b !== "none" ? b.color : NEW_BORDER.color} label="Border color" {rootVars} onchange={(c) => commitSide({ color: c })} />
          <button
            type="button"
            class="icon-btn fx-grad-gear"
            class:on={settingsOpen}
            data-fx-border-settings
            title="Border settings & style"
            aria-label="Border settings"
            aria-expanded={settingsOpen}
            onclick={() => { settingsOpen = !settingsOpen; }}
          >
            <svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true">
              <circle cx="8" cy="8" r="2.2" stroke="currentColor" stroke-width="1.35" />
              <path d="M8 1.8v1.6M8 12.6v1.6M1.8 8h1.6M12.6 8h1.6M3.6 3.6l1.1 1.1M11.3 11.3l1.1 1.1M12.4 3.6l-1.1 1.1M4.7 11.3l-1.1 1.1" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" />
            </svg>
          </button>
          <EyeBtn hidden={isHidden} label="border" onclick={toggleVisibility} />
          <button type="button" class="icon-btn" data-fx-remove title="Remove" aria-label="Remove border" onclick={remove}>
            <svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M3.5 8h9" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" /></svg>
          </button>
        </div>
        <div class="seg fx-side-seg" role="group" aria-label="Border side">
          {#each BORDER_SIDES as s (s)}
            {@const [lbl, ttl] = SIDE_LABELS[s]}
            {@const hasSideVal = hasVal(activeSource[BORDER_SIDE_KEYS[s]])}
            <button
              type="button"
              class:on={selectedSide === s}
              class:has-val={hasSideVal && selectedSide !== s}
              data-border-side={s}
              title={ttl}
              aria-label={ttl}
              onclick={() => switchSide(s)}
            >{lbl}</button>
          {/each}
        </div>
        <div class="grid2">
          <label class="fld"><span>Width</span><input data-fx="width" value={b && b !== "none" ? lengthField(b.width) : "0"} onchange={(e) => setWidth(e.currentTarget as HTMLInputElement)} onkeydown={step}></label>
          <label class="fld"><span>Style</span><select data-fx="style" value={b && b !== "none" ? b.style : "solid"} onchange={(e) => commitSide({ style: (e.currentTarget as HTMLSelectElement).value })}>
            {#each styleOpts as s (s)}<option value={s}>{s}</option>{/each}
          </select></label>
        </div>
        {#if settingsOpen}
          <div class="fx-pop fx-border-pop" bind:this={settingsPopEl} role="dialog" aria-label="Border line style">
            <div class="fx-pop-h">Stroke style</div>
            <div class="fx-ang-grid">
              {#each BORDER_STYLES as stName (stName)}
                <button
                  type="button"
                  class:on={(b && b !== "none" ? b.style : "solid") === stName}
                  onclick={() => { commitSide({ style: stName }); settingsOpen = false; }}
                >{stName}</button>
              {/each}
            </div>
          </div>
        {/if}
      </div>
    {/if}
  </Section>
{/if}
