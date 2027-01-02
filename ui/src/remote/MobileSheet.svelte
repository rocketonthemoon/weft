<script module lang="ts">
  let front = 20;
  /** What had the focus before each sheet opened. */
  const opener = new WeakMap<Element, HTMLElement>();
  /** Where the focus goes back to. Of several sheets that close together, that is what opened the first. */
  function backTo(e: HTMLElement | null | undefined) {
    for (let d = e?.closest("dialog"); d && !d.open; d = e?.closest("dialog")) e = opener.get(d);
    return e?.isConnected ? e : undefined;
  }
</script>

<script lang="ts">
  // What opens over the screen: from below on a phone. On a wide screen, what belongs to the thread stands beside it, and the rest in the middle.
  import { tick, untrack } from "svelte";
  import type { Snippet } from "svelte";
  import { slide, still, TIME } from "../live/motion.ts";
  import { layer } from "./back.ts";
  import { overlay, roomy, wide } from "./move.ts";

  let {
    label,
    subtitle = "",
    headerActions,
    whole = false,
    side = false,
    bare = false,
    at,
    onback,
    onclose,
    children,
  }: {
    label: string;
    subtitle?: string;
    headerActions?: Snippet;
    /** The label may take several lines. */
    whole?: boolean;
    /** It belongs to the thread: on a wide screen it opens from the side. */
    side?: boolean;
    /** What it shows takes all the room, without a margin. */
    bare?: boolean;
    /** What it shows. Where several stand beside the thread, the one that shows something new comes to the front. */
    at?: unknown;
    /** From one thing back to the list that it is in. The keys and the phone's own way back do the same. */
    onback?: () => void;
    onclose: () => void;
    children: Snippet;
  } = $props();

  const beside = $derived(side && roomy.current);
  let sheet: HTMLDialogElement | undefined = $state();
  $effect(() => { void at; if (beside && sheet) untrack(() => (sheet!.style.zIndex = `${++front}`)); });

  // What had the focus can be gone with what it showed before.
  let shows = untrack(() => at);
  $effect(() => {
    if (at === shows) return;
    shows = at;
    void tick().then(() => { if (sheet?.open && document.activeElement === document.body) sheet.querySelector<HTMLElement>(".sheet-head button")?.focus(); });
  });

  // Back leads from one thing to its list, and from there out.
  const nested = $derived(!!onback);
  let offBack: (() => void) | undefined;
  $effect(() => {
    if (!nested) return;
    offBack = layer(() => onback?.(), () => true, sheet);
    return () => offBack?.();
  });

  // The window became narrow or wide: what is open goes on in its new place.
  let stood = untrack(() => beside);
  $effect(() => {
    if (beside === stood) return;
    stood = beside;
    untrack(() => {
      if (!sheet?.open || sheet.inert) return;
      const at = document.activeElement as HTMLElement | null;
      sheet.close();
      if (beside) sheet.show();
      else sheet.showModal();
      if (at && sheet.contains(at)) at.focus();
    });
  });

  // From below it never gets lower while one goes from a list to one thing in it and back, and where it gets higher, it glides up.
  function high(node: HTMLDialogElement) {
    let was = 0;
    const begun = performance.now();
    const size = new ResizeObserver(() => {
      const now = node.offsetHeight;
      const by = now - was;
      was = now;
      if (wide.current) return void (node.style.minHeight = "");
      if (onback !== undefined || at !== first) node.style.minHeight = `min(${Math.max(now, parseFloat(node.style.minHeight.slice(4)) || 0)}px, var(--app-h, 100dvh) * 0.88)`;
      if (by > 24 && by < now && performance.now() - begun > TIME && !still()) node.animate([{ transform: `translateY(${by}px)` }, { transform: "none" }], { duration: TIME, easing: "cubic-bezier(0.2, 0, 0, 1)" });
    });
    size.observe(node);
    return { destroy: () => size.disconnect() };
  }
  const first = untrack(() => at);
  // Before what it shows changes, it keeps the height that it has.
  $effect.pre(() => { void at; void onback; untrack(() => { if (sheet?.open && !wide.current) sheet.style.minHeight = `min(${sheet.offsetHeight}px, var(--app-h, 100dvh) * 0.88)`; }); });

  const setup = (node: HTMLDialogElement) => overlay(node, () => {
    const before = document.activeElement as HTMLElement | null;
    if (before) opener.set(node, before);
    node.classList.toggle("again", !!document.querySelector("dialog.sheet:modal")); // the page is dark already
    if (node.matches(":popover-open")) node.hidePopover();
    node.removeAttribute("popover");
    if (beside) node.show();
    else node.showModal();
    const first =
      node.querySelector<HTMLElement>(":checked, [data-first]") ??
      node.querySelector<HTMLElement>('.sheet-head [aria-label="Close"]') ??
      node.querySelector<HTMLElement>("button:not(:disabled)");
    first?.focus();
    const off = layer(() => (onback ?? onclose)(), () => true, node);
    return () => {
      offBack?.();
      off();
      node.close();
      if (!node.isConnected) { backTo(before)?.focus(); return; }
      // It slides away over the rest, which can be used already.
      node.inert = true;
      node.setAttribute("popover", "manual");
      node.showPopover?.();
      backTo(before)?.focus();
    };
  });

  function onBackdropClick(e: MouseEvent) {
    if (e.target === e.currentTarget && !beside) onclose();
  }
</script>

<dialog
  class="sheet"
  class:side={side && wide.current}
  class:mid={!side && wide.current}
  bind:this={sheet}
  aria-label={label}
  use:setup
  use:high
  transition:slide|global={{ from: side && wide.current ? "right" : "below" }}
  onclick={onBackdropClick}
  oncancel={(e) => {
    e.preventDefault();
    (onback ?? onclose)();
  }}
>
  <div class="sheet-body" class:bare>
    <div class="sheet-head" class:whole>
      {#if onback}
        <button class="icon-btn" type="button" aria-label="Back" title="Back" onclick={onback}>
          <i aria-hidden="true" class="codicon codicon-arrow-left"></i>
        </button>
      {/if}
      <div class="sheet-title">
        <h2>{label}</h2>
        {#if subtitle}
          <span class="sheet-sub" title={subtitle}>{subtitle}</span>
        {/if}
      </div>
      {#if headerActions}
        {@render headerActions()}
      {/if}
      <button class="icon-btn" type="button" aria-label="Close" title="Close (Esc)" onclick={onclose}>
        <i aria-hidden="true" class="codicon codicon-close"></i>
      </button>
    </div>
    <div class="sheet-content">
      {@render children()}
    </div>
  </div>
</dialog>

<style>
  .sheet {
    position: fixed;
    inset: auto 0 calc(100dvh - var(--app-h, 100dvh)) 0;
    width: 100%;
    max-width: 640px;
    max-height: calc(var(--app-h, 100dvh) * 0.88);
    margin: auto auto 0;
    padding: 0;
    border: 1px solid var(--line-2);
    border-bottom: 0;
    border-radius: 0;
    background: var(--panel);
    color: var(--ink);
    overflow: hidden;
  }

  .mid { inset: 0 0 calc(100dvh - var(--app-h, 100dvh)) 0; max-width: 480px; max-height: min(var(--app-h, 100dvh) * 0.88, 720px); margin: auto; border-bottom: 1px solid var(--line-2); }
  .side { inset: 0 0 0 auto; width: var(--beside); max-width: none; height: var(--app-h, 100dvh); max-height: none; margin: 0; border-width: 0 0 0 1px; }
  .side .sheet-body { height: 100%; max-height: none; padding-top: var(--safe-t); }
  .side .sheet-head { min-height: 54px; border-bottom: 1px solid var(--line); }

  .sheet::backdrop {
    background: var(--scrim);
  }

  .sheet:global(.again)::backdrop { background: color-mix(in srgb, var(--scrim) 35%, transparent); }
  @media (prefers-reduced-motion: no-preference) {
    .sheet::backdrop { animation: shade 0.22s ease-out; }
    .sheet:global(.going)::backdrop { animation: shade 0.22s ease-in reverse both; }
  }

  .sheet-body {
    display: flex;
    flex-direction: column;
    max-height: calc(var(--app-h, 100dvh) * 0.88);
    padding-right: var(--safe-r);
    padding-bottom: max(16px, var(--safe-b));
    padding-left: var(--safe-l);
  }

  .sheet-head {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 8px 6px 4px 16px;
    background: var(--panel);
    flex: none;
  }

  .sheet-title {
    display: flex;
    align-items: baseline;
    gap: 8px;
    flex: 1;
    min-width: 0;
  }

  h2 {
    flex: 0 1 auto;
    min-width: 0;
    margin: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 15px;
    line-height: 22px;
    font-weight: 600;
    color: var(--ink-hi);
  }

  .whole h2 { display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 3; line-clamp: 3; white-space: normal; overflow-wrap: anywhere; }
  .sheet-head:has([aria-label="Back"]) { padding-left: 2px; }

  .sheet-sub {
    flex: 1 1 0;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 13px;
    color: var(--ink-3);
  }

  .sheet-content {
    flex: 1;
    overflow-y: auto;
    overscroll-behavior: contain;
    padding: 4px 16px 4px;
    -webkit-overflow-scrolling: touch;
  }
  /* From below it is as high as the picture or the film, and always leaves the thread in sight. */
  .bare { --media-h: auto; --media-min: calc(var(--app-h, 100dvh) * 0.45); --media-max: calc(var(--app-h, 100dvh) * 0.88 - 60px - var(--safe-b, 0px)); padding-bottom: var(--safe-b); }
  .side .bare { --media-h: 100%; --media-min: 0; --media-max: 100%; }
  .bare .sheet-content { display: flex; min-height: 0; padding: 0; overflow: hidden; }
</style>
