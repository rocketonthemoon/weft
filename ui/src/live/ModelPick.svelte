<script lang="ts">
  // Combined model picker with an optional side submenu for thinking effort (opening to the left so right-docked panes stay in view).
  import { tick } from "svelte";
  import type { Option } from "./agents.svelte.ts";

  let {
    model,
    effort,
    unpicked = false,
    disabled = false,
    open = $bindable(false),
    onpick,
    onclosed,
  }: {
    model: Option;
    effort?: Option;
    unpicked?: boolean;
    disabled?: boolean;
    open?: boolean;
    onpick: (option: string, value: string) => boolean | void | Promise<boolean | void | unknown>;
    onclosed: () => void;
  } = $props();

  let root: HTMLElement;
  let popEl: HTMLElement | undefined = $state();
  let mainMenu: HTMLElement | undefined = $state();
  let subWrap: HTMLElement | undefined = $state();
  let subMenu: HTMLElement | undefined = $state();
  let q = $state("");
  let hoveredModel = $state("");
  let subOpen = $state(false);
  let inlineSub = $state(false);
  let subTop = $state(0);
  let moreBelow = $state(false);
  let hoverTimer = 0;
  let pendingHover: { val: string; rowEl: HTMLElement } | null = null;
  let trail: { x: number; y: number; t: number }[] = [];
  let lastPointer: { x: number; y: number } | null = null;
  let activeRow: HTMLElement | null = null;

  const clean = (s: string) => s.replace(/ \(recommended\)$/i, "");
  const nameOf = (o: Option, val: string) => clean(o.values.find((v) => v.value === val)?.name ?? val);
  const modelLabel = $derived(unpicked ? "Choose model" : nameOf(model, model.value));
  const effortLabel = $derived(effort ? nameOf(effort, effort.value) : "");
  const many = $derived(model.values.length > 10);
  const shown = $derived(
    model.values.filter((v) => `${v.name} ${v.about ?? ""}`.toLowerCase().includes(q.trim().toLowerCase()))
  );
  const ariaLabel = $derived(
    unpicked
      ? `${model.name}: Choose model`
      : effort
        ? `${model.name}: ${modelLabel} · ${effortLabel}`
        : `${model.name}: ${modelLabel}`
  );
  const tooltip = $derived(
    unpicked
      ? `Choose a ${model.name.toLowerCase()} before sending (default: ${nameOf(model, model.value)})`
      : effort
        ? `${model.name}: ${modelLabel} (${effort.name}: ${effortLabel})`
        : `${model.name}: ${modelLabel}`
  );

  function checkRoom() {
    if (popEl) {
      inlineSub = popEl.getBoundingClientRect().left < 198;
      return;
    }
    const anchor = root?.offsetParent ?? root;
    if (!anchor) return;
    inlineSub = anchor.getBoundingClientRect().left + 8 < 198;
  }

  const targetModel = $derived(hoveredModel || model.value);
  const targetModelLabel = $derived(nameOf(model, targetModel));

  function clearPending() {
    if (hoverTimer) {
      window.clearTimeout(hoverTimer);
      hoverTimer = 0;
    }
    pendingHover = null;
  }

  function updateScrollCue() {
    if (!mainMenu) { moreBelow = false; return; }
    moreBelow = mainMenu.scrollHeight - mainMenu.scrollTop - mainMenu.clientHeight > 4;
  }

  // Only when open actually changes: updates from the agent must not pull keyboard focus back while choosing.
  const isOpen = $derived(open);
  $effect(() => {
    if (!isOpen) {
      clearPending();
      trail = [];
      lastPointer = null;
      activeRow = null;
      q = "";
      hoveredModel = "";
      subOpen = false;
      subTop = 0;
      moreBelow = false;
      return;
    }
    checkRoom();
    tick().then(() => {
      checkRoom();
      const on = mainMenu?.querySelector<HTMLElement>("[aria-checked=true]");
      on?.scrollIntoView({ block: "nearest" });
      updateScrollCue();
      (mainMenu?.querySelector("input") ?? on ?? mainMenu?.querySelector("button"))?.focus({ preventScroll: true });
    });
  });

  $effect(() => {
    void isOpen;
    void q;
    void shown.length;
    if (!isOpen) return;
    tick().then(updateScrollCue);
  });

  $effect(() => () => clearPending());

  function close(restore = true) {
    clearPending();
    open = false;
    subOpen = false;
    if (restore) onclosed();
  }

  function pickModel(val: string) {
    close();
    void onpick(model.id, val);
  }

  async function pickEffort(val: string) {
    const modelId = model.id;
    const chosenModel = hoveredModel || model.value;
    const shouldPickModel = unpicked || chosenModel !== model.value;
    const fallbackEffortId = effort?.id;
    close();
    if (shouldPickModel) {
      const ok = await onpick(modelId, chosenModel);
      if (ok === false) return;
      // Re-read the effort option after switching models so stale IDs/values from the previous model are not sent.
      const nextEffort = effort;
      if (!nextEffort || !nextEffort.values.some((v) => v.value === val)) return;
      await onpick(nextEffort.id, val);
      return;
    }
    if (fallbackEffortId) {
      await onpick(fallbackEffortId, val);
    }
  }

  function positionSub(rowEl?: HTMLElement | null) {
    if (!popEl || !rowEl || inlineSub) return;
    const popRect = popEl.getBoundingClientRect();
    const rowRect = rowEl.getBoundingClientRect();
    const estH = subWrap?.offsetHeight || Math.min(420, (effort?.values.length ?? 0) * 30 + 36);
    let top = rowRect.top - popRect.top - 4;
    const maxTop = popRect.height - estH;
    if (top > maxTop) top = maxTop;
    const minTop = -(popRect.top - 8);
    if (top < minTop) top = minTop;
    subTop = Math.round(top);
  }

  function recordPointer(x: number, y: number) {
    const now = performance.now();
    trail.push({ x, y, t: now });
    // Keep roughly the last 180ms of samples so the triangle apex isn't just 1px away or stale.
    while (trail.length > 1 && now - trail[0].t > 180) trail.shift();
    lastPointer = { x, y };
  }

  function commitHover(val: string, rowEl?: HTMLElement | null, pt?: { x: number; y: number }) {
    if (!effort) return;
    clearPending();
    checkRoom();
    hoveredModel = val;
    activeRow = rowEl ?? null;
    if (pt) {
      trail = [{ x: pt.x, y: pt.y, t: performance.now() }];
      lastPointer = pt;
    }
    subOpen = true;
    positionSub(rowEl);
    tick().then(() => {
      if (subOpen && hoveredModel === val) positionSub(activeRow);
    });
  }

  function sameSide(px: number, py: number, ax: number, ay: number, bx: number, by: number) {
    return (px - bx) * (ay - by) - (ax - bx) * (py - by) >= 0;
  }

  // Safe triangle toward the left submenu so diagonal sweeps across other rows never hijack hoveredModel.
  function movingTowardSub(x: number, y: number): boolean {
    if (!subOpen || inlineSub || !subWrap || !trail.length) return false;
    const apex = trail[0];
    if (performance.now() - apex.t > 250 || apex.x - x <= 4) return false; // only hold on active leftward movement
    const sr = subWrap.getBoundingClientRect();
    const ar = activeRow?.getBoundingClientRect();
    const rx = sr.right + 8;
    const topY = Math.min(sr.top, ar?.top ?? sr.top) - 24;
    const botY = Math.max(sr.bottom, ar?.bottom ?? sr.bottom) + 24;
    const d1 = sameSide(x, y, apex.x, apex.y, rx, topY);
    const d2 = sameSide(x, y, rx, topY, rx, botY);
    const d3 = sameSide(x, y, rx, botY, apex.x, apex.y);
    return d1 === d2 && d2 === d3;
  }

  function onRowEnter(e: PointerEvent, val: string) {
    if (!effort) return;
    const rowEl = e.currentTarget as HTMLElement;
    const pt = { x: e.clientX, y: e.clientY };
    if (subOpen && hoveredModel === val) {
      clearPending();
      activeRow = rowEl;
      recordPointer(pt.x, pt.y);
      return;
    }
    if (!subOpen || inlineSub || !movingTowardSub(pt.x, pt.y)) {
      commitHover(val, rowEl, pt);
      return;
    }
    clearPending();
    pendingHover = { val, rowEl };
    hoverTimer = window.setTimeout(() => {
      hoverTimer = 0;
      pendingHover = null;
      commitHover(val, rowEl, lastPointer ?? pt);
    }, 300);
  }

  function onMainMove(e: PointerEvent) {
    const pt = { x: e.clientX, y: e.clientY };
    // Moving back right cancels any pending safe-triangle hold and commits the row under the pointer.
    if (lastPointer && pt.x > lastPointer.x + 6 && hoverTimer) {
      const next = pendingHover;
      clearPending();
      if (next) commitHover(next.val, next.rowEl, pt);
      return;
    }
    if (!hoverTimer && subOpen) {
      recordPointer(pt.x, pt.y);
    } else {
      lastPointer = pt;
    }
  }

  function showEffortFor(val: string, rowEl?: HTMLElement | null) {
    commitHover(val, rowEl);
  }

  function focusSub() {
    if (!effort) return;
    subOpen = true;
    tick().then(() => {
      const target =
        subMenu?.querySelector<HTMLElement>("[aria-checked=true]") ??
        subMenu?.querySelector<HTMLElement>("button");
      target?.focus({ preventScroll: true });
    });
  }

  function steerMain(e: KeyboardEvent) {
    const all = [...(mainMenu?.querySelectorAll<HTMLElement>("button[role='menuitemradio']") ?? [])];
    const at = all.indexOf(document.activeElement as HTMLElement);
    if (e.key === "ArrowDown") {
      clearPending();
      subOpen = false;
      hoveredModel = "";
      all[(at + 1) % all.length]?.focus();
    } else if (e.key === "ArrowUp") {
      clearPending();
      subOpen = false;
      hoveredModel = "";
      all[(at <= 0 ? all.length : at) - 1]?.focus();
    } else if (e.key === "ArrowRight" && effort && at >= 0) {
      const val = shown[at]?.value ?? model.value;
      showEffortFor(val, all[at]);
      focusSub();
    } else if (e.key === "Enter" && at < 0 && all.length) {
      all[0]?.click();
    } else if (e.key === "Escape") {
      open = false;
      subOpen = false;
      root.querySelector<HTMLElement>("button")?.focus();
    } else return;
    e.preventDefault();
    e.stopPropagation();
  }

  function steerSub(e: KeyboardEvent) {
    const all = [...(subMenu?.querySelectorAll<HTMLElement>("button[role='menuitemradio']") ?? [])];
    const at = all.indexOf(document.activeElement as HTMLElement);
    if (e.key === "ArrowDown") all[(at + 1) % all.length]?.focus();
    else if (e.key === "ArrowUp") all[(at <= 0 ? all.length : at) - 1]?.focus();
    else if (e.key === "ArrowLeft") {
      subOpen = false;
      const idx = shown.findIndex((v) => v.value === (hoveredModel || model.value));
      const btns = [...(mainMenu?.querySelectorAll<HTMLElement>("button[role='menuitemradio']") ?? [])];
      btns[Math.max(0, idx)]?.focus({ preventScroll: true });
    } else if (e.key === "Escape") {
      open = false;
      subOpen = false;
      root.querySelector<HTMLElement>("button")?.focus();
    } else return;
    e.preventDefault();
    e.stopPropagation();
  }
</script>

<svelte:window onpointerdown={(e) => { if (open && !root.contains(e.target as Node)) close(false); }} />

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div
  class="mpick"
  bind:this={root}
  onfocusout={(e) => {
    const to = e.relatedTarget as Node | null;
    if (open && to && !root.contains(to)) close(false);
  }}
>
  <button
    class="option"
    class:warn={unpicked}
    aria-haspopup="menu"
    aria-expanded={open}
    aria-label={ariaLabel}
    title={tooltip}
    {disabled}
    onclick={() => (open = !open)}
  >
    <span class="label">{modelLabel}</span>
    {#if !unpicked && effortLabel}<span class="eff">{effortLabel}</span>{/if}
    <i aria-hidden="true" class="codicon codicon-chevron-down"></i>
  </button>

  {#if open}
    <div class="pop" class:inline={inlineSub} bind:this={popEl}>
      <div class="ways main" class:has-search={many} class:more-below={moreBelow} role="menu" tabindex="-1" aria-label={model.name} bind:this={mainMenu} onkeydown={steerMain} onpointermove={onMainMove} onscroll={() => { updateScrollCue(); if (subOpen && activeRow && !inlineSub) positionSub(activeRow); }}>
        {#if many}
          <div class="search-wrap">
            <p class="hdr">{model.name}</p>
            <input type="text" aria-label="Find" placeholder="Find" bind:value={q} oninput={() => { clearPending(); subOpen = false; hoveredModel = ""; }} />
          </div>
        {:else}
          <p class="hdr">{model.name}</p>
        {/if}
        {#each shown as i (i.value)}
          {@const active = !unpicked && i.value === model.value}
          {@const focusedSub = subOpen && hoveredModel === i.value}
          <button
            role="menuitemradio"
            aria-checked={active}
            class:sub-on={focusedSub}
            onpointerenter={(e) => onRowEnter(e, i.value)}
            onclick={() => pickModel(i.value)}
          >
            <span class="row-text">
              <span class="mname"><span class="mname-text">{clean(i.name)}</span>{#if effort && active}<span class="meff">{effortLabel}</span>{/if}</span>
              {#if i.about}<small>{i.about}</small>{/if}
            </span>
            <i aria-hidden="true" class="codicon codicon-check check" class:off={!active}></i>
            {#if effort}<i aria-hidden="true" class="codicon codicon-chevron-right side-arrow"></i>{/if}
          </button>
        {:else}
          <p class="empty">Nothing found</p>
        {/each}
      </div>

      {#if effort && (subOpen || inlineSub)}
        <div
          class="sub-wrap"
          class:inline-sub={inlineSub}
          style:top={inlineSub ? undefined : `${subTop}px`}
          bind:this={subWrap}
          onpointerenter={clearPending}
        >
          <div
            class="ways sub"
            role="menu"
            tabindex="-1"
            aria-label={effort.name}
            bind:this={subMenu}
            onkeydown={steerSub}
          >
            <p class="hdr sub-hdr"><span class="hdr-name">{effort.name}</span><span class="hdr-model">{targetModelLabel}</span></p>
            {#each effort.values as ev (ev.value)}
              {@const evActive = !unpicked && (!hoveredModel || hoveredModel === model.value) && ev.value === effort.value}
              <button role="menuitemradio" aria-checked={evActive} onclick={() => pickEffort(ev.value)}>
                <span class="row-text">
                  {clean(ev.name)}
                  {#if ev.about}<small>{ev.about}</small>{/if}
                </span>
                <i aria-hidden="true" class="codicon codicon-check check"></i>
              </button>
            {/each}
          </div>
        </div>
      {/if}
    </div>
  {/if}
</div>

<style>
  .mpick { display: flex; flex: 0 1 auto; min-width: 0; }
  .option { display: flex; align-items: center; gap: 5px; min-width: 0; max-width: 100%; height: 26px; padding: 0 5px 0 8px; overflow: hidden; border: 1px solid var(--edge); border-radius: 2px; background: var(--field); color: var(--ink); white-space: nowrap; }
  .option:hover:enabled { background: var(--raised); border-color: var(--ink-hi); color: var(--ink-hi); }
  .option[aria-expanded="true"] { background: var(--over); border-color: var(--ink-hi); color: var(--ink-hi); }
  .option:disabled { cursor: default; border-color: var(--edge-off); color: var(--off); }
  .option.warn, .option.warn:hover:enabled { border-color: var(--weld); color: var(--weld); }
  .label { flex: 0 1 auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .eff { flex: none; color: var(--ink-3); white-space: nowrap; }
  .option i { flex: none; font-size: 14px; }

  .pop { position: absolute; left: 8px; bottom: calc(100% - 19px); z-index: 8; width: 280px; max-width: calc(100% - 16px); }
  .pop.inline { display: flex; flex-direction: column; gap: 3px; padding: 3px; max-height: min(60vh, calc(100vh - 180px)); overflow-y: auto; }
  .ways { max-height: min(420px, 55vh); overflow: auto; padding: 4px; background: var(--over); box-shadow: 0 6px 18px rgba(0, 0, 0, 0.35), 0 0 0 3px var(--panel); }
  .ways.more-below { box-shadow: inset 0 -10px 10px -8px rgba(0, 0, 0, 0.55), 0 6px 18px rgba(0, 0, 0, 0.35), 0 0 0 3px var(--panel); }
  .ways.has-search { padding-top: 0; }
  .search-wrap { position: sticky; top: 0; z-index: 1; margin: 0 -4px 2px; padding: 4px 4px 2px; background: var(--over); }
  .sub-wrap { position: absolute; right: calc(100% + 6px); width: 184px; }
  .sub-wrap::after { content: ""; position: absolute; top: 0; bottom: 0; right: -8px; width: 8px; }
  .sub-wrap.inline-sub { position: static; width: auto; }
  .sub-wrap.inline-sub::after { display: none; }
  .hdr { margin: 0; padding: 5px 8px 3px; font-size: 12px; color: var(--ink-3); }
  .sub-hdr { display: flex; flex-direction: column; gap: 1px; margin-bottom: 2px; padding-bottom: 5px; border-bottom: 1px solid var(--line-2); }
  .hdr-name { flex: none; font-weight: 600; color: var(--ink-2); }
  .hdr-model { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ink-3); font-weight: 400; }
  .empty { margin: 0; padding: 6px 8px; font-size: 12px; color: var(--ink-3); }
  .ways button { display: flex; align-items: center; gap: 6px; width: 100%; padding: 5px 8px; border-radius: 2px; text-align: left; white-space: normal; }
  .ways button:hover, .ways button:focus-visible, .ways button.sub-on { background: var(--hover-2); color: var(--ink-hi); --ink-3: var(--ink-2); }
  .ways button[aria-checked="true"] { color: var(--ink-hi); }
  .row-text { flex: 1; min-width: 0; overflow-wrap: anywhere; }
  .mname { display: flex; align-items: baseline; gap: 5px; min-width: 0; }
  .mname-text { flex: 0 1 auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .meff { flex: none; color: var(--ink-3); font-size: 12px; white-space: nowrap; }
  .ways small { display: block; font-size: 12px; line-height: 16px; color: var(--ink-3); }
  .ways i { flex: none; width: 16px; font-size: 14px; line-height: 18px; }
  .ways i.side-arrow { color: var(--ink-3); }
  .ways i.check.off, .sub button[aria-checked="false"] i.check { visibility: hidden; }
  .ways input { width: 100%; height: 28px; padding: 0 8px; border: 1px solid var(--edge-2); border-radius: 2px; background: var(--field); color: var(--ink); font: inherit; }
  .ways input:focus { border-color: var(--ink-hi); }
</style>
