<script lang="ts">
  // Layer blur and background blur, as Figma's effects: the blur() in `filter` blurs the layer itself, the one in
  // `backdrop-filter` blurs what is behind it (frosted glass, with a translucent fill). Empty or 0 is off. Other filter
  // functions an agent wrote (brightness(), saturate(), …) are kept as they are; a value that isn't a list of filter
  // functions keeps the raw field.
  import { weft } from "../../lib/bridge.svelte.ts";
  import Section from "./Section.svelte";
  import Fld from "./Fld.svelte";
  import { lengthCss } from "../../lib/cssfx.ts";
  import { blurCss, paddingField, parseBlur } from "../../lib/layoutfx.ts";

  type Styles = Record<string, unknown>;
  let { styles, inherited, commit }: { styles: Styles, inherited: Styles, commit: (s: Styles) => void } = $props();
  const rows = [
    { key: "filter", label: "Layer", title: "Layer blur: blurs this layer and its contents" },
    { key: "backdropFilter", label: "Backdrop", title: "Background blur: blurs what is behind this layer (give it a translucent fill)" },
  ] as const;
  const own = (k: string) => styles[k] != null && String(styles[k]).trim() !== "";
  const parsed = (k: string) => parseBlur(own(k) ? styles[k] : inherited[k]);

  function set(k: string, v: string) {
    const p = parsed(k);
    if (!p) return;
    const next = blurCss(p, v);
    // Off on a layer whose class blurs it: "none" keeps it off (clearing would bring the class's back).
    commit({ [k]: next ?? (String(inherited[k] ?? "").trim() ? "none" : null) });
  }
  function onChange(k: string, e: Event) {
    const el = e.currentTarget as HTMLInputElement;
    const t = el.value.trim();
    const v = t === "" ? "" : lengthCss(t);
    if (v == null || v.startsWith("-")) {
      weft.toast(v == null ? `“${t}” isn't a valid blur` : "Blur can't be negative", { ms: 3000 });
      el.value = paddingField(parsed(k)?.blur ?? "");
      return;
    }
    set(k, v);
  }
  function onKey(k: string, e: KeyboardEvent) {
    if (e.key !== "ArrowUp" && e.key !== "ArrowDown") return;
    const el = e.currentTarget as HTMLInputElement;
    const raw = el.value.trim() || "0";
    if (!/^-?\d*\.?\d+$/.test(raw)) return;
    e.preventDefault();
    e.stopPropagation();
    const n = Math.max(0, Number(raw) + (e.key === "ArrowUp" ? 1 : -1) * (e.shiftKey ? 10 : 1));
    el.value = String(n);
    set(k, lengthCss(String(n)) ?? "0");
  }
</script>

<Section key="node-blur" title="Blur" collapsible={false}>
  <div class="grid2">
    {#each rows as r (r.key)}
      {@const p = parsed(r.key)}
      {#if p === null}
        <Fld label={r.label} key={r.key} value={styles[r.key]} placeholder={String(inherited[r.key] ?? "none")} title={`${r.title}. This value uses CSS the field can't show, so it is edited as text`} />
      {:else}
        <label class="fld" class:inherited={!own(r.key) && !!p.blur} title={r.title}><span>{r.label}</span><input data-blur={r.key} aria-label={r.title} value={own(r.key) ? paddingField(p.blur) : ""} placeholder={p.blur ? paddingField(p.blur) : "0"} onchange={(e) => onChange(r.key, e)} onkeydown={(e) => onKey(r.key, e)}></label>
      {/if}
    {/each}
  </div>
</Section>
