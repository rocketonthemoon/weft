<script lang="ts">
  // Paper-inspired Fills editor: segmented mode switcher (Solid / Gradient / Image), interactive gradient bar
  // with draggable stop pins and midpoint stop insertion, gradient direction presets & stop actions, CSS variable
  // token binding/unlinking, and image fill upload/URL controls. Every change still compiles cleanly to standard
  // CSS `background-image` and `background-color` through the hidden `data-styles` input so exports and agents stay pure.
  import { weft } from "../../lib/bridge.svelte.ts";
  import Section from "./Section.svelte";
  import Fld from "./Fld.svelte";
  import FxColor from "./FxColor.svelte";
  import EyeBtn from "./EyeBtn.svelte";
  import ImageCard from "./ImageCard.svelte";
  import {
    NEW_FILL,
    convertFill,
    distributeStops,
    extractImageUrl,
    fillLayerCss,
    fillStyles,
    formatHiddenAttr,
    formatImageCss,
    interpolateStopColor,
    isTextClipped,
    mergeVisibleAndHidden,
    parseFills,
    parseHiddenAttr,
    parseTextFills,
    reverseStops,
    splitVisibleAndHidden,
    textFillStyles,
    type Fill,
    type Stop,
  } from "../../lib/cssfx.ts";

  type Styles = {
    background?: unknown,
    backgroundImage?: unknown,
    backgroundColor?: unknown,
    backgroundSize?: unknown,
    backgroundRepeat?: unknown,
    backgroundPosition?: unknown,
    aspectRatio?: unknown,
    backgroundClip?: unknown,
    WebkitBackgroundClip?: unknown,
    color?: unknown,
  };
  let {
    styles,
    inherited,
    attrs = {},
    rootVars = {},
    mode = "box",
    title = "Fill",
  }: {
    styles: Styles,
    inherited: Styles,
    attrs?: Record<string, string>,
    rootVars?: Record<string, string>,
    mode?: "box" | "text",
    title?: string,
  } = $props();

  const hasBox = (s: Styles) => [s.background, s.backgroundImage, s.backgroundColor].some((v) => v != null && String(v).trim() !== "");
  const hasText = (s: Styles) =>
    (s.color != null && String(s.color).trim() !== "") ||
    (isTextClipped(s) && s.backgroundImage != null && String(s.backgroundImage).trim() !== "");
  const own = $derived(mode === "text" ? hasText(styles) : hasBox(styles));
  const classHas = $derived(mode === "text" ? hasText(inherited) : hasBox(inherited));
  const fills = $derived(
    mode === "text"
      ? parseTextFills(own ? styles : inherited)
      : parseFills(own ? styles : inherited),
  );
  const hiddenAttrKey = $derived(mode === "text" ? "data-weft-hidden-textfx" : "data-weft-hidden-fills");
  const rawTextFxAttr = $derived.by(() => {
    if (mode !== "text") return null;
    try {
      const obj = JSON.parse(attrs["data-weft-hidden-textfx"] || "{}");
      return obj && typeof obj === "object" ? (obj as Record<string, unknown>) : {};
    } catch {
      return {};
    }
  });
  const hiddenFills = $derived.by(() => {
    if (mode === "text") {
      const arr = rawTextFxAttr?.fills;
      return Array.isArray(arr) ? parseHiddenAttr<Fill>(JSON.stringify(arr)) : [];
    }
    return parseHiddenAttr<Fill>(attrs["data-weft-hidden-fills"]);
  });
  const merged = $derived(fills !== null ? mergeVisibleAndHidden(fills, hiddenFills) : []);
  const kinds = [["linear", "Linear"], ["radial", "Radial"], ["solid", "Solid"]] as const;
  const quickAngles = [
    [0, "↑"],
    [45, "↗"],
    [90, "→"],
    [135, "↘"],
    [180, "↓"],
    [225, "↙"],
    [270, "←"],
    [315, "↖"],
  ] as const;

  let hiddenEl = $state<HTMLInputElement | null>(null);
  let imageDraftIdx = $state<number | null>(null);
  let imageUrlDraft = $state("");
  let uploadingIdx = $state<number | null>(null);
  let selectedStops = $state<Record<number, number>>({});
  let openSettingsIdx = $state<number | null>(null);
  let drag = $state<{ fillIdx: number, stopIdx: number, pos: number, moved: boolean } | null>(null);
  let suppressBarClick = false;
  let settingsPopEl = $state<HTMLDivElement | null>(null);

  // Clamp popovers only when fill rows are removed; Inspector.svelte remounts across selection changes via {#key}.
  $effect(() => {
    const n = merged.length;
    if (openSettingsIdx !== null && openSettingsIdx >= n) openSettingsIdx = null;
    if (imageDraftIdx !== null && imageDraftIdx >= n) imageDraftIdx = null;
  });

  $effect(() => {
    if (openSettingsIdx === null) return;
    const onDown = (e: PointerEvent) => {
      if (settingsPopEl && !settingsPopEl.contains(e.target as Node)) openSettingsIdx = null;
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") openSettingsIdx = null;
    };
    window.addEventListener("pointerdown", onDown, true);
    window.addEventListener("keydown", onKey);
    return () => {
      window.removeEventListener("pointerdown", onDown, true);
      window.removeEventListener("keydown", onKey);
    };
  });

  function commitMerged(nextMerged: { item: Fill, hidden: boolean }[]) {
    if (!hiddenEl) return;
    const { visible, hidden } = splitVisibleAndHidden(nextMerged);
    const nextStyles = mode === "text"
      ? textFillStyles(visible, inherited, isTextClipped(styles))
      : fillStyles(visible, classHas);
    const attrsPatch: Record<string, unknown> = {};
    if (mode === "text") {
      const nextObj: Record<string, unknown> = { ...(rawTextFxAttr || {}) };
      if (hidden.length) nextObj.fills = hidden;
      else delete nextObj.fills;
      const nextStr = Object.keys(nextObj).length ? JSON.stringify(nextObj) : null;
      if ((nextStr ?? null) !== (attrs[hiddenAttrKey] ?? null)) {
        attrsPatch[hiddenAttrKey] = nextStr;
      }
    } else {
      const nextStr = formatHiddenAttr(hidden);
      if ((nextStr ?? null) !== (attrs[hiddenAttrKey] ?? null)) {
        attrsPatch[hiddenAttrKey] = nextStr;
      }
    }
    hiddenEl.value = JSON.stringify({
      styles: nextStyles,
      ...(Object.keys(attrsPatch).length ? { attrs: attrsPatch } : {}),
    });
    hiddenEl.dispatchEvent(new Event("change", { bubbles: true }));
  }

  const set = (i: number, f: Fill) => commitMerged(merged.map((m, j) => (j === i ? { item: f, hidden: m.hidden } : { item: m.item, hidden: m.hidden })));
  const add = () => {
    imageDraftIdx = null;
    const baseFill: Fill = mode === "text" ? { kind: "solid", color: "#111111" } : { ...NEW_FILL };
    commitMerged([{ item: baseFill, hidden: false }, ...merged.map(({ item, hidden }) => ({ item, hidden }))]);
  };
  const remove = (i: number) => {
    if (imageDraftIdx === i) imageDraftIdx = null;
    commitMerged(merged.filter((_, j) => j !== i).map(({ item, hidden }) => ({ item, hidden })));
  };
  const toggleVisibility = (i: number) => {
    commitMerged(merged.map((m, j) => (j === i ? { item: m.item, hidden: !m.hidden } : { item: m.item, hidden: m.hidden })));
  };
  const move = (i: number, by: number) => {
    const list = merged.map(({ item, hidden }) => ({ item, hidden }));
    const j = i + by;
    if (j < 0 || j >= list.length) return;
    [list[i], list[j]] = [list[j], list[i]];
    commitMerged(list);
  };
  const setStops = (i: number, f: Fill, stops: Stop[], followIdx?: number) => {
    if (f.kind !== "linear" && f.kind !== "radial") return;
    const tagged = stops.map((s, idx) => ({ s, idx }));
    tagged.sort((a, b) => a.s.pos - b.s.pos);
    const sorted = tagged.map((t) => t.s);
    if (followIdx != null) {
      const nextIdx = tagged.findIndex((t) => t.idx === followIdx);
      if (nextIdx >= 0) selectedStops = { ...selectedStops, [i]: nextIdx };
    }
    set(i, { ...f, stops: sorted });
  };

  function addStop(i: number, f: Fill) {
    if (f.kind !== "linear" && f.kind !== "radial") return;
    const s = [...f.stops].sort((a, b) => a.pos - b.pos);
    // The new stop goes in the widest gap, with the colour of the stop before it.
    let at = 0;
    for (let k = 1; k < s.length; k++) if (s[k].pos - s[k - 1].pos > s[at + 1].pos - s[at].pos) at = k - 1;
    const stop = { color: s[at].color, pos: Math.round((s[at].pos + s[at + 1].pos) / 2) };
    setStops(i, f, [...s.slice(0, at + 1), stop, ...s.slice(at + 1)]);
    selectedStops = { ...selectedStops, [i]: at + 1 };
  }

  function insertStopAt(i: number, f: Fill, pos: number) {
    if (f.kind !== "linear" && f.kind !== "radial") return;
    const p = Math.max(0, Math.min(100, Math.round(pos * 10) / 10));
    const color = interpolateStopColor(f.stops, p, weft.h.resolveVars);
    const next = [...f.stops, { color, pos: p }].sort((a, b) => a.pos - b.pos);
    const newIdx = next.findIndex((s) => s.pos === p && s.color === color);
    selectedStops = { ...selectedStops, [i]: newIdx >= 0 ? newIdx : f.stops.length };
    setStops(i, f, next);
  }

  function removeStop(i: number, f: Fill, k: number) {
    if ((f.kind !== "linear" && f.kind !== "radial") || f.stops.length <= 2) return;
    const next = f.stops.filter((_, j) => j !== k);
    const curSel = selectedStops[i] ?? 0;
    selectedStops = { ...selectedStops, [i]: Math.min(curSel, next.length - 1) };
    setStops(i, f, next);
  }

  function switchMode(i: number, f: Fill, mode: "solid" | "gradient" | "image") {
    if (mode === "image") {
      if (f.kind !== "image") {
        imageDraftIdx = i;
        imageUrlDraft = "";
      }
      return;
    }
    imageDraftIdx = null;
    if (mode === "solid") {
      if (f.kind !== "solid") set(i, convertFill(f, "solid"));
      return;
    }
    if (f.kind !== "linear" && f.kind !== "radial") {
      set(i, convertFill(f, "linear"));
    }
  }

  function applyImageUrl(i: number, raw: string) {
    const css = formatImageCss(raw);
    if (!css) return;
    imageDraftIdx = null;
    set(i, { kind: "image", css });
  }

  function commitStylePatch(stylesPatch: Record<string, string | null>) {
    if (!hiddenEl) return;
    hiddenEl.value = JSON.stringify({ styles: stylesPatch });
    hiddenEl.dispatchEvent(new Event("change", { bubbles: true }));
  }

  async function pickImageFile(i: number, file: File | undefined) {
    if (!file) return;
    uploadingIdx = i;
    try {
      const uploaded = await weft.uploadAsset(file, file.name);
      if (uploaded?.url) {
        imageDraftIdx = null;
        set(i, { kind: "image", css: formatImageCss(uploaded.url) });
      }
    } finally {
      uploadingIdx = null;
    }
  }

  function number(el: HTMLInputElement, min: number, max: number, fallback: number): number | null {
    const n = Number(el.value.replace(/[%°]|deg/g, "").trim());
    if (!Number.isFinite(n)) {
      weft.toast(`“${el.value.trim()}” isn't a number`, { ms: 3000 });
      el.value = String(fallback);
      return null;
    }
    return Math.max(min, Math.min(max, n));
  }

  function step(e: KeyboardEvent, apply: (n: number) => void) {
    if (e.key !== "ArrowUp" && e.key !== "ArrowDown") return;
    const el = e.currentTarget as HTMLInputElement;
    const n = Number(el.value.replace(/[%°]/g, ""));
    if (!Number.isFinite(n)) return;
    e.preventDefault();
    e.stopPropagation();
    apply(n + (e.key === "ArrowUp" ? 1 : -1) * (e.shiftKey ? 10 : 1));
  }

  function displayedStops(i: number, f: Extract<Fill, { kind: "linear" | "radial" }>): Stop[] {
    if (drag && drag.fillIdx === i) {
      return f.stops.map((s, k) => (k === drag!.stopIdx ? { ...s, pos: drag!.pos } : s));
    }
    return f.stops;
  }

  function midpoints(stops: Stop[]): number[] {
    const sorted = [...stops].sort((a, b) => a.pos - b.pos);
    const mids: number[] = [];
    for (let k = 0; k < sorted.length - 1; k++) {
      if (sorted[k + 1].pos - sorted[k].pos >= 6) {
        mids.push(Math.round(((sorted[k].pos + sorted[k + 1].pos) / 2) * 10) / 10);
      }
    }
    return mids;
  }

  // The preview bar always runs left to right with resolved token colours so var(--...) stops stay visible.
  const preview = (stops: Stop[]) => {
    const resolved = [...stops]
      .sort((a, b) => a.pos - b.pos)
      .map((s) => ({ ...s, color: weft.h.resolveVars(s.color) }));
    return fillLayerCss({ kind: "linear", angle: 90, stops: resolved });
  };

  function barPct(barEl: HTMLElement, clientX: number): number {
    const r = barEl.getBoundingClientRect();
    if (!r.width) return 0;
    return Math.max(0, Math.min(100, Math.round(((clientX - r.left) / r.width) * 100)));
  }

  function startStopDrag(e: PointerEvent, i: number, k: number, f: Extract<Fill, { kind: "linear" | "radial" }>) {
    e.stopPropagation();
    e.preventDefault();
    selectedStops = { ...selectedStops, [i]: k };
    const barEl = (e.currentTarget as HTMLElement).closest(".fx-grad-bar") as HTMLElement | null;
    if (!barEl) return;
    const startX = e.clientX;
    const origPos = f.stops[k]?.pos ?? 0;
    drag = { fillIdx: i, stopIdx: k, pos: origPos, moved: false };
    const onMove = (ev: PointerEvent) => {
      const moved = drag?.moved || Math.abs(ev.clientX - startX) > 2;
      drag = { fillIdx: i, stopIdx: k, pos: barPct(barEl, ev.clientX), moved };
    };
    const onUp = () => {
      window.removeEventListener("pointermove", onMove);
      window.removeEventListener("pointerup", onUp);
      window.removeEventListener("pointercancel", onUp);
      const cur = drag;
      drag = null;
      if (cur && cur.moved && cur.pos !== origPos) {
        suppressBarClick = true;
        requestAnimationFrame(() => { suppressBarClick = false; });
        setStops(i, f, f.stops.map((s, idx) => (idx === k ? { ...s, pos: cur.pos } : s)), k);
      }
    };
    window.addEventListener("pointermove", onMove);
    window.addEventListener("pointerup", onUp);
    window.addEventListener("pointercancel", onUp);
  }

  function stopPinKey(e: KeyboardEvent, i: number, k: number, f: Extract<Fill, { kind: "linear" | "radial" }>) {
    if (e.key === "ArrowLeft" || e.key === "ArrowRight") {
      e.preventDefault();
      e.stopPropagation();
      const delta = (e.key === "ArrowRight" ? 1 : -1) * (e.shiftKey ? 10 : 1);
      const nextPos = Math.max(0, Math.min(100, (f.stops[k]?.pos ?? 0) + delta));
      setStops(i, f, f.stops.map((s, idx) => (idx === k ? { ...s, pos: nextPos } : s)), k);
    } else if ((e.key === "Delete" || e.key === "Backspace") && f.stops.length > 2) {
      e.preventDefault();
      e.stopPropagation();
      removeStop(i, f, k);
    }
  }

  function barClick(e: MouseEvent, i: number, f: Extract<Fill, { kind: "linear" | "radial" }>) {
    if (suppressBarClick) return;
    if ((e.target as Element).closest("i, .fx-grad-mid")) return;
    const pct = barPct(e.currentTarget as HTMLElement, e.clientX);
    insertStopAt(i, f, pct);
  }
</script>

{#if fills === null}
  {#if mode === "text"}
    <div class="typo-sub" data-typo-sub="fill">
      <div class="sub-h"><span>Fill</span></div>
      <div class="grid2"><Fld label="CSS" key="backgroundImage" value={styles.backgroundImage} placeholder={String(inherited.backgroundImage ?? "none")} mono wide /></div>
    </div>
  {:else}
    <Section key="node-fill" {title} collapsible={false} info="This background uses CSS the fields can't show (sizes, positions or repeats), so it is edited as text">
      <div class="grid2"><Fld label="CSS" key="background" value={styles.background ?? styles.backgroundImage} placeholder={String(inherited.background ?? inherited.backgroundImage ?? "none")} mono wide /></div>
    </Section>
  {/if}
{:else if mode === "text"}
  <div class="typo-sub" data-typo-sub="fill" data-fx-text-fill>
    <div class="sub-h">
      <span>Fill</span>
      {#if merged.length === 0}
        <button type="button" class="icon-btn" data-fx-add="text-fill" title="Add text fill" aria-label="Add text fill" onclick={add}>
          <svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M8 3v10M3 8h10" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" /></svg>
        </button>
      {/if}
    </div>
    {@render fillRows()}
  </div>
{:else}
  <Section key="node-fill" {title} collapsible={false} empty={merged.length === 0} meta={!own && merged.some((m) => !m.hidden) ? "from class" : ""}>
    {#snippet actions()}
      <button type="button" class="icon-btn" data-fx-add="fill" title="Add a fill" aria-label="Add fill" onclick={add}>
        <svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M8 3v10M3 8h10" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" /></svg>
      </button>
    {/snippet}
    {@render fillRows()}
  </Section>
{/if}
{#snippet fillRows()}
    <input type="hidden" data-patch bind:this={hiddenEl}>
    {#each merged as { item: f, hidden }, i (i)}
      {@const isImage = f.kind === "image" || imageDraftIdx === i}
      {@const fillMode = isImage ? "image" : f.kind === "solid" ? "solid" : "gradient"}
      <div class="fx-item" class:inherited={!own && !hidden} class:is-hidden={hidden} data-fx-fill={i} data-kind={isImage ? "image" : f.kind}>
        <div class="fx-line fx-fill-head">
          <div class="fx-mode-seg" role="group" aria-label="Fill mode">
            <button
              type="button"
              class:on={fillMode === "solid"}
              data-fx-mode="solid"
              title="Solid fill"
              aria-label="Solid fill"
              aria-pressed={fillMode === "solid"}
              onclick={() => switchMode(i, f, "solid")}
            >
              <svg width="13" height="13" viewBox="0 0 16 16" fill="none" aria-hidden="true">
                <rect x="2.5" y="2.5" width="11" height="11" rx="2.5" fill="currentColor" fill-opacity="0.22" stroke="currentColor" stroke-width="1.35" />
              </svg>
            </button>
            <button
              type="button"
              class:on={fillMode === "gradient"}
              data-fx-mode="gradient"
              title="Gradient fill"
              aria-label="Gradient fill"
              aria-pressed={fillMode === "gradient"}
              onclick={() => switchMode(i, f, "gradient")}
            >
              <svg width="13" height="13" viewBox="0 0 16 16" fill="none" aria-hidden="true">
                <defs>
                  <linearGradient id={`fx-ico-grad-${mode}-${i}`} x1="2.5" y1="2.5" x2="13.5" y2="13.5" gradientUnits="userSpaceOnUse">
                    <stop offset="0%" stop-color="currentColor" stop-opacity="0.72" />
                    <stop offset="100%" stop-color="currentColor" stop-opacity="0.06" />
                  </linearGradient>
                </defs>
                <rect x="2.5" y="2.5" width="11" height="11" rx="2.5" fill={`url(#fx-ico-grad-${mode}-${i})`} stroke="currentColor" stroke-width="1.35" />
              </svg>
            </button>
            <button
              type="button"
              class:on={fillMode === "image"}
              data-fx-mode="image"
              title="Image fill"
              aria-label="Image fill"
              aria-pressed={fillMode === "image"}
              onclick={() => switchMode(i, f, "image")}
            >
              <svg width="13" height="13" viewBox="0 0 16 16" fill="none" aria-hidden="true">
                <rect x="2.5" y="2.5" width="11" height="11" rx="2.5" stroke="currentColor" stroke-width="1.35" />
                <circle cx="5.8" cy="6" r="1" fill="currentColor" />
                <path d="M3 11.8 6.4 8.6l2.2 2.1 1.8-1.6 2.6 2.7" stroke="currentColor" stroke-width="1.25" stroke-linecap="round" stroke-linejoin="round" />
              </svg>
            </button>
          </div>

          <span class="fx-fill-acts">
            {#if !isImage && (f.kind === "linear" || f.kind === "radial")}
              <button
                type="button"
                class="icon-btn"
                data-fx-reverse
                title="Reverse gradient"
                aria-label="Reverse gradient"
                onclick={() => setStops(i, f, reverseStops(f.stops))}
              >
                <svg width="13" height="13" viewBox="0 0 16 16" fill="none" aria-hidden="true">
                  <path d="M4.5 10.5V4.8c0-.7.6-1.3 1.3-1.3h5.4M9.2 1.8 11.5 3.5 9.2 5.2" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round" />
                  <rect x="2.5" y="8" width="5.2" height="5.2" rx="1.2" stroke="currentColor" stroke-width="1.25" fill="var(--panel)" />
                </svg>
              </button>
            {/if}
            {#if merged.length > 1}
              <span class="fx-order">
                <button type="button" class="icon-btn" title="Move up" aria-label="Move fill up" disabled={i === 0} onclick={() => move(i, -1)}><svg width="10" height="10" viewBox="0 0 12 12" fill="none" aria-hidden="true"><path d="M3.5 7.25L6 4.75l2.5 2.5" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" /></svg></button>
                <button type="button" class="icon-btn" title="Move down" aria-label="Move fill down" disabled={i === merged.length - 1} onclick={() => move(i, 1)}><svg width="10" height="10" viewBox="0 0 12 12" fill="none" aria-hidden="true"><path d="M3.5 4.75L6 7.25l2.5-2.5" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" /></svg></button>
              </span>
            {/if}
            <EyeBtn {hidden} label="fill" onclick={() => toggleVisibility(i)} />
            <button type="button" class="icon-btn" data-fx-remove title="Remove" aria-label="Remove fill" onclick={() => remove(i)}>
              <svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M3.5 8h9" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" /></svg>
            </button>
          </span>
        </div>

        {#if isImage}
          {@const imgCss = f.kind === "image" ? f.css : ""}
          {@const imgUrl = f.kind === "image" ? extractImageUrl(f.css) : imageUrlDraft}
          {@const fitVal = String(styles.backgroundRepeat || "") === "repeat" ? "repeat" : String(styles.backgroundSize || "cover")}
          <div class="fx-line fx-img-row">
            <ImageCard
              mode="bg"
              url={imgUrl}
              fit={fitVal}
              position={String(styles.backgroundPosition || "center center")}
              aspectRatio={String(styles.aspectRatio || "")}
              uploading={uploadingIdx === i}
              onUrlChange={(val) => {
                if (f.kind !== "image") imageUrlDraft = val;
                applyImageUrl(i, val);
              }}
              onUploadFile={(file) => void pickImageFile(i, file)}
              onChangeStyle={commitStylePatch}
            />
            <input
              class="fx-sr-input"
              aria-label="Image URL"
              value={imgUrl}
              data-mono=""
              onchange={(e) => {
                e.stopPropagation();
                const val = (e.currentTarget as HTMLInputElement).value;
                if (f.kind !== "image") imageUrlDraft = val;
                applyImageUrl(i, val);
              }}
            >
          </div>
        {:else if f.kind === "solid"}
          <select
            class="fx-sr-select"
            aria-label="Fill type"
            data-fx="kind"
            value={f.kind}
            onchange={(e) => set(i, convertFill(f, (e.currentTarget as HTMLSelectElement).value as Fill["kind"]))}
          >
            {#each kinds as [k, label] (k)}<option value={k}>{label}</option>{/each}
          </select>
          <div class="fx-line">
            <FxColor
              color={f.color}
              label="Fill color"
              {rootVars}
              fillMode="solid"
              onSwitchFillMode={(m) => switchMode(i, f, m === "image" ? "image" : "gradient")}
              onchange={(c) => set(i, { kind: "solid", color: c })}
            />
          </div>
        {:else}
          {@const stops = displayedStops(i, f)}
          {@const barBg = preview(stops)}
          {@const activeStop = selectedStops[i] ?? 0}
          <div class="fx-grad-wrap">
            <!-- svelte-ignore a11y_click_events_have_key_events -->
            <!-- svelte-ignore a11y_no_static_element_interactions -->
            <div
              class="fx-grad-bar"
              title="Click to add stop · Drag pins to move"
              style={`background:${barBg}, repeating-conic-gradient(#26262c 0 25%, #1b1b1f 0 50%) 0 0 / 8px 8px`}
              onclick={(e) => barClick(e, i, f)}
            >
              {#each midpoints(stops) as mid (mid)}
                <span
                  class="fx-grad-mid"
                  style={`left:${mid}%`}
                  title={`Add stop at ${mid}%`}
                  role="button"
                  tabindex="-1"
                  aria-label={`Add stop at ${mid}%`}
                  onclick={(e) => { e.stopPropagation(); insertStopAt(i, f, mid); }}
                ></span>
              {/each}
              {#each stops as s, k (k)}
                {@const resolved = weft.h.resolveVars(s.color)}
                <i
                  class:active={activeStop === k}
                  style={`left:${Math.max(0, Math.min(100, s.pos))}%;--stop-color:${resolved || "transparent"}`}
                  role="slider"
                  tabindex="0"
                  aria-label={`Gradient stop ${k + 1}`}
                  aria-valuemin={0}
                  aria-valuemax={100}
                  aria-valuenow={Math.round(s.pos)}
                  title={`${s.color} (${Math.round(s.pos)}%)`}
                  onpointerdown={(e) => startStopDrag(e, i, k, f)}
                  onkeydown={(e) => stopPinKey(e, i, k, f)}
                ></i>
              {/each}
            </div>
          </div>

          <div class="fx-line fx-grad-ctrl">
            <label class="fld fx-grad-kind">
              <span class="swatch fx-grad-swatch" style={`background:${barBg}`}></span>
              <select
                aria-label="Fill type"
                data-fx="kind"
                value={f.kind}
                onchange={(e) => set(i, convertFill(f, (e.currentTarget as HTMLSelectElement).value as Fill["kind"]))}
              >
                {#each kinds as [k, label] (k)}<option value={k}>{label}</option>{/each}
              </select>
            </label>
            {#if f.kind === "linear"}
              <label class="fld fx-angle" title="Angle">
                <span>∠</span>
                <input
                  data-fx="angle"
                  value={String(Math.round(f.angle))}
                  onchange={(e) => {
                    const el = e.currentTarget as HTMLInputElement;
                    if (weft.h.isCancelling(el)) return;
                    const n = number(el, -3600, 3600, f.angle);
                    if (n != null) set(i, { ...f, angle: ((n % 360) + 360) % 360 });
                  }}
                  onkeydown={(e) => step(e, (n) => set(i, { ...f, angle: ((n % 360) + 360) % 360 }))}
                ><span>°</span>
              </label>
            {:else}
              <label class="fld fx-shape">
                <select
                  aria-label="Radial shape"
                  data-fx="shape"
                  value={f.shape}
                  onchange={(e) => set(i, { ...f, shape: (e.currentTarget as HTMLSelectElement).value as "circle" | "ellipse" })}
                >
                  <option value="ellipse">Ellipse</option>
                  <option value="circle">Circle</option>
                </select>
              </label>
            {/if}
            <button
              type="button"
              class="icon-btn fx-grad-gear"
              class:on={openSettingsIdx === i}
              title="Gradient options"
              aria-label="Gradient options"
              aria-expanded={openSettingsIdx === i}
              onclick={() => { openSettingsIdx = openSettingsIdx === i ? null : i; }}
            >
              <svg width="13" height="13" viewBox="0 0 16 16" fill="none" aria-hidden="true">
                <path d="M5 2.5v11M11 2.5v11" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" />
                <circle cx="5" cy="5.5" r="1.7" fill="var(--panel)" stroke="currentColor" stroke-width="1.3" />
                <circle cx="11" cy="10.5" r="1.7" fill="var(--panel)" stroke="currentColor" stroke-width="1.3" />
              </svg>
            </button>
            <button type="button" class="icon-btn" data-fx-add="stop" title="Add stop" aria-label="Add stop" onclick={() => addStop(i, f)}>
              <svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M8 3v10M3 8h10" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" /></svg>
            </button>

            {#if openSettingsIdx === i}
              <div class="fx-pop fx-grad-pop" bind:this={settingsPopEl} role="dialog" aria-label="Gradient settings">
                {#if f.kind === "linear"}
                  <div class="fx-pop-h">Angle presets</div>
                  <div class="fx-ang-grid">
                    {#each quickAngles as [deg, arrow] (deg)}
                      <button
                        type="button"
                        class:on={Math.round(f.angle) === deg}
                        onclick={() => set(i, { ...f, angle: deg })}
                      >{arrow} {deg}°</button>
                    {/each}
                  </div>
                {/if}
                <div class="fx-pop-acts">
                  <button type="button" class="btn subtle" onclick={() => { setStops(i, f, reverseStops(f.stops)); openSettingsIdx = null; }}>Reverse stops</button>
                  <button type="button" class="btn subtle" onclick={() => { setStops(i, f, distributeStops(f.stops)); openSettingsIdx = null; }}>Distribute</button>
                </div>
              </div>
            {/if}
          </div>

          {#each stops as s, k (k)}
            <div class="fx-line fx-stop" class:is-active={activeStop === k} data-fx-stop={k} onfocusin={() => { selectedStops = { ...selectedStops, [i]: k }; }}>
              <label class="fld fx-pos" title="Stop position">
                <input
                  data-fx="pos"
                  value={String(Math.round(s.pos * 10) / 10)}
                  onchange={(e) => {
                    const el = e.currentTarget as HTMLInputElement;
                    if (weft.h.isCancelling(el)) return;
                    const n = number(el, 0, 100, s.pos);
                    if (n != null) setStops(i, f, f.stops.map((x, j) => (j === k ? { ...x, pos: n } : x)), k);
                  }}
                  onkeydown={(e) => step(e, (n) => setStops(i, f, f.stops.map((x, j) => (j === k ? { ...x, pos: Math.max(0, Math.min(100, n)) } : x))))}
                ><span>%</span>
              </label>
              <FxColor
                color={s.color}
                label="Stop color"
                {rootVars}
                onchange={(c) => setStops(i, f, f.stops.map((x, j) => (j === k ? { ...x, color: c } : x)))}
              />
              <button
                type="button"
                class="icon-btn"
                title="Remove stop"
                aria-label="Remove stop"
                disabled={f.stops.length <= 2}
                onclick={() => removeStop(i, f, k)}
              >
                <svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M3.5 8h9" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" /></svg>
              </button>
            </div>
          {/each}
        {/if}
      </div>
    {/each}
{/snippet}
