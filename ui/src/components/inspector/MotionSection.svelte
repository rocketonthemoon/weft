<script lang="ts">
  // Collapsible Motion section in the Inspector for CSS animations (@keyframes references + timing)
  // and CSS transitions (property, duration, easing, delay), respecting shared-class inheritance.
  import { weft } from "../../lib/bridge.svelte.ts";
  import Section from "./Section.svelte";
  import Fld from "./Fld.svelte";

  type Styles = Record<string, unknown>;
  let {
    styles,
    inherited = {},
    definedKeyframes = [],
  }: {
    styles: Styles;
    inherited?: Styles;
    definedKeyframes?: string[];
  } = $props();

  const h = weft.h;
  const eff = $derived({ ...inherited, ...styles });
  const hasMotion = $derived(Boolean(
    eff.animation || eff.animationName || eff.animationDuration ||
    eff.transition || eff.transitionProperty || eff.transitionDuration,
  ));

  const animNameOwn = $derived(String(styles.animationName ?? ""));
  const animNameInh = $derived(String(inherited.animationName ?? ""));
  const animNameChoices = $derived.by(() => {
    const set = new Set(definedKeyframes);
    if (animNameOwn && animNameOwn !== "none") set.add(animNameOwn);
    if (animNameInh && animNameInh !== "none") set.add(animNameInh);
    return [...set];
  });

  const EASINGS = ["ease", "ease-in", "ease-out", "ease-in-out", "linear"];
  const DIRECTIONS = ["normal", "reverse", "alternate", "alternate-reverse"];
  const FILL_MODES = ["none", "forwards", "backwards", "both"];
  const TRANSITION_PROPS = ["all", "transform", "opacity", "background-color", "color", "border-color", "box-shadow", "none"];

  const ph = (key: string, fallback: string) => (inherited[key] != null ? h.px(inherited[key]) : fallback);
  const selectLabel = (v: string, inhKey: string, fallback: string) =>
    (v === "" && inherited[inhKey] != null ? `${fallback} (${String(inherited[inhKey])})` : fallback);
</script>

<Section
  key="node-motion"
  title="Motion"
  meta={hasMotion ? "active" : ""}
  open={false}
  info="CSS animations (@keyframes) and transitions. Use Root CSS for hover states, @keyframes, and @media (prefers-reduced-motion: reduce)."
>
  {#snippet actions()}
    {#if hasMotion}
      <button type="button" class="icon-btn" title="Replay canvas animations" aria-label="Replay animations" onclick={() => weft.replayAnimations?.()}>
        <svg width="11" height="11" viewBox="0 0 12 12" fill="currentColor" aria-hidden="true"><path d="M3 2.2l6.5 3.8L3 9.8z" /></svg>
      </button>
    {/if}
  {/snippet}

  <div class="sub-h">Animation</div>
  <div class="grid2">
    <label class="fld wide" title="Reference a @keyframes rule defined in Theme → Raw CSS or root_css">
      <span>Keyframe</span>
      <select data-style="animationName" aria-label="Animation keyframe">
        <option value={animNameInh && animNameInh !== "none" ? "none" : ""} selected={animNameOwn === "" || (animNameOwn === "none" && !animNameInh)}>
          {selectLabel("", "animationName", "none")}
        </option>
        {#each animNameChoices as kf (kf)}
          <option value={kf} selected={animNameOwn === kf}>@{kf}</option>
        {/each}
      </select>
    </label>
  </div>
  <div class="grid2">
    <Fld label="Dur" key="animationDuration" value={styles.animationDuration} placeholder={ph("animationDuration", "300ms")} kind="ms" mono />
    <Fld label="Delay" key="animationDelay" value={styles.animationDelay} placeholder={ph("animationDelay", "0ms")} kind="ms" mono />
  </div>
  <div class="grid2">
    <label class="fld">
      <span>Ease</span>
      <select data-style="animationTimingFunction" aria-label="Animation timing function">
        <option value="" selected={!styles.animationTimingFunction}>{selectLabel("", "animationTimingFunction", "default")}</option>
        {#each EASINGS as e (e)}
          <option value={e} selected={styles.animationTimingFunction === e}>{e}</option>
        {/each}
        {#if styles.animationTimingFunction && !EASINGS.includes(String(styles.animationTimingFunction))}
          <option value={String(styles.animationTimingFunction)} selected>{String(styles.animationTimingFunction)}</option>
        {/if}
      </select>
    </label>
    <Fld label="Count" key="animationIterationCount" value={styles.animationIterationCount} placeholder={ph("animationIterationCount", "1")} title="Number (e.g. 1, 2) or infinite" mono />
  </div>
  <div class="grid2">
    <label class="fld">
      <span>Dir</span>
      <select data-style="animationDirection" aria-label="Animation direction">
        <option value="" selected={!styles.animationDirection}>{selectLabel("", "animationDirection", "default")}</option>
        {#each DIRECTIONS as d (d)}
          <option value={d} selected={styles.animationDirection === d}>{d}</option>
        {/each}
      </select>
    </label>
    <label class="fld">
      <span>Fill</span>
      <select data-style="animationFillMode" aria-label="Animation fill mode">
        <option value="" selected={!styles.animationFillMode}>{selectLabel("", "animationFillMode", "default")}</option>
        {#each FILL_MODES as f (f)}
          <option value={f} selected={styles.animationFillMode === f}>{f}</option>
        {/each}
      </select>
    </label>
  </div>
  {#if styles.animation}
    <div class="grid2">
      <Fld label="Shorthand" key="animation" value={styles.animation} placeholder={ph("animation", "none")} wide mono />
    </div>
  {/if}

  <div class="sub-h">Transition</div>
  <div class="grid2">
    <label class="fld wide">
      <span>Prop</span>
      <select data-style="transitionProperty" aria-label="Transition property">
        <option value="" selected={!styles.transitionProperty}>{selectLabel("", "transitionProperty", "default")}</option>
        {#each TRANSITION_PROPS as p (p)}
          <option value={p} selected={styles.transitionProperty === p}>{p}</option>
        {/each}
        {#if styles.transitionProperty && !TRANSITION_PROPS.includes(String(styles.transitionProperty))}
          <option value={String(styles.transitionProperty)} selected>{String(styles.transitionProperty)}</option>
        {/if}
      </select>
    </label>
  </div>
  <div class="grid2">
    <Fld label="Dur" key="transitionDuration" value={styles.transitionDuration} placeholder={ph("transitionDuration", "200ms")} kind="ms" mono />
    <Fld label="Delay" key="transitionDelay" value={styles.transitionDelay} placeholder={ph("transitionDelay", "0ms")} kind="ms" mono />
  </div>
  <div class="grid2">
    <label class="fld wide">
      <span>Ease</span>
      <select data-style="transitionTimingFunction" aria-label="Transition timing function">
        <option value="" selected={!styles.transitionTimingFunction}>{selectLabel("", "transitionTimingFunction", "default")}</option>
        {#each EASINGS as e (e)}
          <option value={e} selected={styles.transitionTimingFunction === e}>{e}</option>
        {/each}
        {#if styles.transitionTimingFunction && !EASINGS.includes(String(styles.transitionTimingFunction))}
          <option value={String(styles.transitionTimingFunction)} selected>{String(styles.transitionTimingFunction)}</option>
        {/if}
      </select>
    </label>
  </div>
  {#if styles.transition}
    <div class="grid2">
      <Fld label="Shorthand" key="transition" value={styles.transition} placeholder={ph("transition", "none")} wide mono />
    </div>
  {/if}
</Section>
