<script lang="ts">
  // A four-valued box property as Figma shows it: padding as horizontal / vertical, corner radius as one value, or
  // each side / corner after the toggle (it opens on its own when they differ). It reads the shorthand with any
  // longhands (paddingTop, borderTopLeftRadius, …) on top and writes one shorthand back, dropping the longhands, as a
  // single change. A value the fields can't show (var(), calc(), elliptical radii) keeps the raw field.
  import { weft } from "../../lib/bridge.svelte.ts";
  import Fld from "./Fld.svelte";
  import { lengthCss } from "../../lib/cssfx.ts";
  import { formatPadding, paddingField, parsePadding, type Padding } from "../../lib/layoutfx.ts";

  type Styles = Record<string, unknown>;
  type Side = keyof Padding; // in shorthand order: top, right, bottom, left (for radius: TL, TR, BR, BL)
  type Kind = "padding" | "borderRadius";
  let { kind, styles, inherited, commit }: { kind: Kind, styles: Styles, inherited: Styles, commit: (s: Styles) => void } = $props();
  const SPEC = {
    padding: {
      title: "Padding", noun: "padding", toggle: "Individual sides",
      long: { top: "paddingTop", right: "paddingRight", bottom: "paddingBottom", left: "paddingLeft" },
      // Shown in this order, with these labels.
      sides: [["top", "T", "Padding top"], ["right", "R", "Padding right"], ["bottom", "B", "Padding bottom"], ["left", "L", "Padding left"]],
    },
    borderRadius: {
      title: "Corner radius", noun: "radius", toggle: "Individual corners",
      long: { top: "borderTopLeftRadius", right: "borderTopRightRadius", bottom: "borderBottomRightRadius", left: "borderBottomLeftRadius" },
      sides: [["top", "↖", "Top-left radius"], ["right", "↗", "Top-right radius"], ["left", "↙", "Bottom-left radius"], ["bottom", "↘", "Bottom-right radius"]],
    },
  } as const;
  const spec = $derived(SPEC[kind]);
  const SIDES: readonly Side[] = ["top", "right", "bottom", "left"];
  const longs = $derived(SIDES.map((s) => spec.long[s]));
  const set1 = (v: unknown) => v != null && String(v).trim() !== "";
  const own = $derived([kind, ...longs].some((k) => set1(styles[k])));
  const ownLong = $derived(longs.some((k) => set1(styles[k] ?? inherited[k])));
  // The four values in effect: the shorthand, then any longhands over it (the layer's own over its classes').
  const vals = $derived.by((): Padding | null => {
    const base = parsePadding(styles[kind] ?? inherited[kind]);
    if (!base) return null;
    for (const s of SIDES) {
      const v = styles[spec.long[s]] ?? inherited[spec.long[s]];
      if (!set1(v)) continue;
      const one = parsePadding(v);
      if (!one || one.top !== one.right) return null; // an elliptical corner ("4px 8px") can't be one field
      base[s] = one.top;
    }
    return base;
  });
  const uneven = $derived(!!vals && (kind === "padding"
    ? vals.left !== vals.right || vals.top !== vals.bottom
    : new Set(SIDES.map((s) => vals[s])).size > 1));
  let toggled = $state(false);
  const sides = $derived(toggled || uneven || (kind === "borderRadius" && ownLong));
  const shown = (v: string) => (own ? paddingField(v) : "");

  function set(next: Padding) {
    const out: Styles = { [kind]: formatPadding(next) || null };
    for (const k of longs) if (styles[k] != null) out[k] = null;
    // Nothing left on a layer whose class sets some: 0 keeps it off (clearing would bring the class's back).
    if (out[kind] === null && [kind, ...longs].some((k) => set1(inherited[k]))) out[kind] = "0";
    commit(out);
  }
  function apply(which: readonly Side[], v: string) {
    if (!vals) return;
    const next = { ...vals };
    for (const s of which) next[s] = v;
    set(next);
  }
  const onChange = (which: readonly Side[]) => (e: Event) => {
    const el = e.currentTarget as HTMLInputElement;
    if (weft.h.isCancelling(el) || !vals) return;
    const v = lengthCss(el.value);
    if (v == null || v.startsWith("-")) {
      weft.toast(v == null ? `“${el.value.trim()}” isn't a valid ${spec.noun}` : `${spec.title} can't be negative`, { ms: 3000 });
      el.value = shown(vals[which[0]]);
      return;
    }
    apply(which, v);
  };
  // Arrow keys step a plain number by 1 (Shift: 10), down to 0.
  const onKey = (which: readonly Side[]) => (e: KeyboardEvent) => {
    if ((e.key !== "ArrowUp" && e.key !== "ArrowDown") || !vals) return;
    const el = e.currentTarget as HTMLInputElement;
    const raw = el.value.trim() || paddingField(vals[which[0]]);
    if (!/^-?\d*\.?\d+$/.test(raw)) return;
    e.preventDefault();
    e.stopPropagation();
    const n = Math.max(0, Number(raw) + (e.key === "ArrowUp" ? 1 : -1) * (e.shiftKey ? 10 : 1));
    el.value = String(n);
    apply(which, lengthCss(String(n)) ?? "0");
  };
  type Group = { label: string, title: string, which: readonly Side[] };
  const groups = $derived.by((): Group[] => {
    if (sides) return spec.sides.map(([s, label, title]) => ({ label, title, which: [s] }));
    return kind === "padding"
      ? [{ label: "H", title: "Horizontal padding (left and right)", which: ["left", "right"] }, { label: "V", title: "Vertical padding (top and bottom)", which: ["top", "bottom"] }]
      : [];
  });
  const raw = $derived(styles[kind]);
  const rawPh = $derived(String(inherited[kind] != null ? paddingField(String(inherited[kind])) : "0"));
  const uniformRadiusNum = $derived(vals ? Math.max(0, Math.min(64, Math.round(Number.parseFloat(vals.top) || 0))) : 0);
  let radiusDraft = $state<number | null>(null);
  $effect(() => {
    void raw;
    radiusDraft = null;
  });
  const radiusDisplay = $derived(radiusDraft !== null ? String(radiusDraft) : weft.h.px(raw));
</script>

<div class="sub-h sides-head"><span>{spec.title}</span>
  {#if vals}
    <button type="button" class="icon-btn" class:on={sides} data-sides-toggle={kind} aria-pressed={sides} disabled={uneven || (kind === "borderRadius" && ownLong)} title={uneven ? "They differ, so each is shown" : sides ? "Back to one field" : spec.toggle} aria-label={spec.toggle} onclick={() => (toggled = !toggled)}>
      <svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M2.5 5V2.5H5M11 2.5h2.5V5M13.5 11v2.5H11M5 13.5H2.5V11" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" /></svg>
    </button>
  {/if}
</div>
{#if vals === null}
  <!-- CSS the fields can't split: the plain field (typed sums, var(), validation as everywhere). -->
  <div class="grid2"><Fld label="CSS" key={kind} value={raw} placeholder={rawPh} wide /></div>
{:else if !sides && kind === "borderRadius"}
  <div class="radius-row" class:inherited={!own && set1(inherited[kind])}>
    <input
      type="range"
      class="radius-slider"
      data-radius-slider
      min="0"
      max="64"
      step="1"
      aria-label="Corner radius slider"
      value={radiusDraft ?? uniformRadiusNum}
      oninput={(e) => { radiusDraft = Number((e.currentTarget as HTMLInputElement).value); }}
      onchange={(e) => {
        const n = Math.max(0, Math.round(Number((e.currentTarget as HTMLInputElement).value) || 0));
        radiusDraft = null;
        const css = n === 0 ? "" : `${n}px`;
        apply(SIDES, css || "0");
      }}
    />
    <Fld label="All" key={kind} value={radiusDisplay} placeholder={rawPh} />
  </div>
{:else}
  <div class="grid2" class:inherited={!own}>
    {#each groups as g (g.label)}
      <label class="fld" title={g.title}><span>{g.label}</span><input data-side={`${kind}:${g.which.join(" ")}`} aria-label={g.title} value={shown(vals[g.which[0]])} placeholder={paddingField(vals[g.which[0]])} onchange={onChange(g.which)} onkeydown={onKey(g.which)}></label>
    {/each}
  </div>
{/if}
