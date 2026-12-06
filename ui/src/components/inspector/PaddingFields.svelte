<script lang="ts">
  // Padding as Figma shows it: horizontal and vertical, or each side after the "Individual sides" toggle (it opens on
  // its own when the sides differ). It reads the padding shorthand with any paddingTop / … longhands on top and writes
  // one shorthand back, dropping the longhands, as a single change. A value the fields can't show keeps the raw field.
  import { weft } from "../../lib/bridge.svelte.ts";
  import Fld from "./Fld.svelte";
  import { lengthCss } from "../../lib/cssfx.ts";
  import { formatPadding, paddingField, parsePadding, type Padding } from "../../lib/layoutfx.ts";

  type Styles = Record<string, unknown>;
  let { styles, inherited, commit }: { styles: Styles, inherited: Styles, commit: (s: Styles) => void } = $props();
  const SIDES = ["top", "right", "bottom", "left"] as const;
  const LONG = { top: "paddingTop", right: "paddingRight", bottom: "paddingBottom", left: "paddingLeft" } as const;
  const ownKeys = $derived(["padding", ...Object.values(LONG)].filter((k) => styles[k] != null && String(styles[k]).trim() !== ""));
  const own = $derived(ownKeys.length > 0);
  // The four sides in effect: the shorthand, then any longhands over it (the layer's own over its classes').
  const pad = $derived.by((): Padding | null => {
    const base = parsePadding(styles.padding ?? inherited.padding);
    if (!base) return null;
    for (const s of SIDES) {
      const v = styles[LONG[s]] ?? inherited[LONG[s]];
      if (v == null || String(v).trim() === "") continue;
      const one = parsePadding(v);
      if (!one) return null;
      base[s] = one.top;
    }
    return base;
  });
  const uneven = $derived(!!pad && (pad.left !== pad.right || pad.top !== pad.bottom));
  let sidesToggled = $state(false);
  const sides = $derived(sidesToggled || uneven);
  const shown = (v: string) => (own ? paddingField(v) : "");
  const hint = (v: string) => paddingField(v);

  function set(next: Padding) {
    const out: Styles = { padding: formatPadding(next) || null };
    for (const k of Object.values(LONG)) if (styles[k] != null) out[k] = null;
    // No padding left on a layer whose class has some: 0 keeps it off (clearing would bring the class's back).
    if (out.padding === null && [inherited.padding, ...Object.values(LONG).map((k) => inherited[k])].some((v) => v != null && String(v).trim() !== "")) out.padding = "0";
    commit(out);
  }
  function parse(el: HTMLInputElement, fallback: string): string | null {
    const v = lengthCss(el.value);
    if (v == null || v.startsWith("-")) {
      weft.toast(v == null ? `“${el.value.trim()}” isn't a valid padding` : "Padding can't be negative", { ms: 3000 });
      el.value = shown(fallback);
      return null;
    }
    return v;
  }
  function apply(which: readonly (typeof SIDES[number])[], v: string) {
    if (!pad) return;
    const next = { ...pad };
    for (const s of which) next[s] = v;
    set(next);
  }
  const onChange = (which: readonly (typeof SIDES[number])[]) => (e: Event) => {
    const el = e.currentTarget as HTMLInputElement;
    if (!pad) return;
    const v = parse(el, pad[which[0]]);
    if (v != null) apply(which, v);
  };
  // Arrow keys step a plain number by 1 (Shift: 10), down to 0.
  const onKey = (which: readonly (typeof SIDES[number])[]) => (e: KeyboardEvent) => {
    if ((e.key !== "ArrowUp" && e.key !== "ArrowDown") || !pad) return;
    const el = e.currentTarget as HTMLInputElement;
    const raw = el.value.trim() || paddingField(pad[which[0]]);
    if (!/^-?\d*\.?\d+$/.test(raw)) return;
    e.preventDefault();
    e.stopPropagation();
    const n = Math.max(0, Number(raw) + (e.key === "ArrowUp" ? 1 : -1) * (e.shiftKey ? 10 : 1));
    el.value = String(n);
    apply(which, lengthCss(String(n)) ?? "0");
  };
  const groups = $derived(sides
    ? SIDES.map((s) => ({ label: s[0].toUpperCase(), title: `Padding ${s}`, which: [s] as const, v: pad ? pad[s] : "0" }))
    : [{ label: "H", title: "Horizontal padding (left and right)", which: ["left", "right"] as const, v: pad ? pad.left : "0" },
       { label: "V", title: "Vertical padding (top and bottom)", which: ["top", "bottom"] as const, v: pad ? pad.top : "0" }]);
</script>

{#if pad === null}
  <div class="grid2"><Fld label="Padding" key="padding" value={styles.padding} placeholder={String(inherited.padding ?? "0")} wide /></div>
{:else}
  <div class="sub-h pad-head"><span>Padding</span>
    <button type="button" class="icon-btn" class:on={sides} data-pad-toggle aria-pressed={sides} disabled={uneven} title={uneven ? "The sides differ, so each is shown" : sides ? "Horizontal and vertical" : "Individual sides"} aria-label="Individual sides" onclick={() => (sidesToggled = !sidesToggled)}>
      <svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M2.5 5V2.5H5M11 2.5h2.5V5M13.5 11v2.5H11M5 13.5H2.5V11" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" /></svg>
    </button>
  </div>
  <div class="grid2" class:inherited={!own}>
    {#each groups as g (g.label)}
      <label class="fld" title={g.title}><span>{g.label}</span><input data-pad={g.which.join(" ")} aria-label={g.title} value={shown(g.v)} placeholder={hint(g.v)} onchange={onChange(g.which)} onkeydown={onKey(g.which)}></label>
    {/each}
  </div>
{/if}
