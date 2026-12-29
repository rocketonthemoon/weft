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
    onpick: (option: string, value: string) => void | Promise<unknown>;
    onclosed: () => void;
  } = $props();

  let root: HTMLElement;
  let mainMenu: HTMLElement | undefined = $state();
  let subMenu: HTMLElement | undefined = $state();
  let q = $state("");
  let hoveredModel = $state("");
  let subOpen = $state(false);
  let inlineSub = $state(false);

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
    if (!root) return;
    const rect = root.getBoundingClientRect();
    inlineSub = rect.left < 200;
  }

  // Only when open actually changes: updates from the agent must not pull keyboard focus back while choosing.
  const isOpen = $derived(open);
  $effect(() => {
    if (!isOpen) {
      q = "";
      hoveredModel = "";
      subOpen = false;
      return;
    }
    checkRoom();
    tick().then(() => {
      const on = mainMenu?.querySelector<HTMLElement>("[aria-checked=true]");
      on?.scrollIntoView({ block: "nearest" });
      (mainMenu?.querySelector("input") ?? on ?? mainMenu?.querySelector("button"))?.focus({ preventScroll: true });
    });
  });

  function close(restore = true) {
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
    const effortId = effort?.id;
    const targetModel = hoveredModel || model.value;
    const shouldPickModel = unpicked || targetModel !== model.value;
    close();
    if (shouldPickModel) {
      await onpick(modelId, targetModel);
    }
    if (effortId) {
      await onpick(effortId, val);
    }
  }

  function showEffortFor(val: string) {
    if (!effort) return;
    checkRoom();
    hoveredModel = val;
    subOpen = true;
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
    if (e.key === "ArrowDown") all[(at + 1) % all.length]?.focus();
    else if (e.key === "ArrowUp") all[(at <= 0 ? all.length : at) - 1]?.focus();
    else if (e.key === "ArrowRight" && effort && at >= 0) {
      const val = shown[at]?.value ?? model.value;
      showEffortFor(val);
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
    <div class="pop" class:inline={inlineSub}>
      <div class="ways main" role="menu" tabindex="-1" aria-label={model.name} bind:this={mainMenu} onkeydown={steerMain}>
        <p class="hdr">{model.name}</p>
        {#if many}<input type="text" aria-label="Find" placeholder="Find" bind:value={q} />{/if}
        {#each shown as i (i.value)}
          {@const active = !unpicked && i.value === model.value}
          {@const focusedSub = subOpen && hoveredModel === i.value}
          <button
            role="menuitemradio"
            aria-checked={active}
            class:sub-on={focusedSub}
            onpointerenter={() => { if (effort) showEffortFor(i.value); }}
            onclick={() => pickModel(i.value)}
          >
            <span class="row-text">
              <span class="mname"><span class="mname-text">{clean(i.name)}</span>{#if effort && active}<span class="meff">{effortLabel}</span>{/if}</span>
              {#if i.about}<small>{i.about}</small>{/if}
            </span>
            {#if active}<i aria-hidden="true" class="codicon codicon-check check"></i>{/if}
            {#if effort}<i aria-hidden="true" class="codicon codicon-chevron-right side-arrow"></i>{/if}
          </button>
        {:else}
          <p class="empty">Nothing found</p>
        {/each}
      </div>

      {#if effort && (subOpen || inlineSub)}
        <div
          class="ways sub"
          class:inline-sub={inlineSub}
          role="menu"
          tabindex="-1"
          aria-label={effort.name}
          bind:this={subMenu}
          onkeydown={steerSub}
        >
          <p class="hdr">{effort.name}</p>
          {#each effort.values as ev (ev.value)}
            {@const evActive = (!hoveredModel || hoveredModel === model.value) && ev.value === effort.value}
            <button role="menuitemradio" aria-checked={evActive} onclick={() => pickEffort(ev.value)}>
              <span class="row-text">
                {clean(ev.name)}
                {#if ev.about}<small>{ev.about}</small>{/if}
              </span>
              <i aria-hidden="true" class="codicon codicon-check check"></i>
            </button>
          {/each}
        </div>
      {/if}
    </div>
  {/if}
</div>

<style>
  .mpick { display: flex; flex: 0 1 auto; min-width: 0; }
  .option { display: flex; align-items: center; gap: 5px; min-width: 0; max-width: 100%; height: 26px; padding: 0 5px 0 8px; border: 1px solid var(--edge); border-radius: 2px; background: var(--field); color: var(--ink); white-space: nowrap; }
  .option:hover:enabled, .option[aria-expanded="true"] { background: var(--over); border-color: var(--ink-hi); color: var(--ink-hi); }
  .option:disabled { cursor: default; opacity: 0.6; }
  .option.warn, .option.warn:hover:enabled { border-color: var(--weld); color: var(--weld); }
  .label { flex: 0 1 auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .eff { flex: none; color: var(--ink-3); white-space: nowrap; }
  .option i { flex: none; font-size: 14px; }

  .pop { position: absolute; left: 8px; bottom: calc(100% - 19px); z-index: 8; width: 280px; max-width: calc(100% - 16px); }
  .pop.inline { display: flex; flex-direction: column; gap: 4px; }
  .ways { max-height: min(420px, 55vh); overflow: auto; padding: 4px; background: var(--over); box-shadow: 0 0 0 3px var(--panel); }
  .sub { position: absolute; right: calc(100% + 6px); bottom: 0; width: 176px; }
  .sub.inline-sub { position: static; width: auto; }
  .hdr { margin: 0; padding: 5px 8px 3px; font-size: 12px; color: var(--ink-3); }
  .empty { margin: 0; padding: 6px 8px; font-size: 12px; color: var(--ink-3); }
  .ways button { display: flex; align-items: center; gap: 6px; width: 100%; padding: 5px 8px; border-radius: 2px; text-align: left; white-space: normal; }
  .ways button:hover, .ways button:focus-visible, .ways button.sub-on { background: var(--hover-2); }
  .row-text { flex: 1; min-width: 0; overflow-wrap: anywhere; }
  .mname { display: flex; align-items: baseline; gap: 5px; min-width: 0; }
  .mname-text { flex: 0 1 auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .meff { flex: none; color: var(--ink-3); font-size: 12px; white-space: nowrap; }
  .ways small { display: block; font-size: 12px; line-height: 16px; color: var(--ink-3); }
  .ways i { flex: none; width: 14px; font-size: 14px; line-height: 16px; }
  .ways i.side-arrow { color: var(--ink-3); }
  .sub button[aria-checked="false"] i.check { visibility: hidden; }
  .ways input { position: sticky; top: 0; z-index: 1; width: 100%; height: 26px; margin-bottom: 2px; padding: 0 8px; border: 1px solid var(--edge); border-radius: 2px; background: var(--field); color: var(--ink); font: inherit; }
</style>
