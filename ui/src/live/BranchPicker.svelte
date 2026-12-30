<script lang="ts">
  import { onMount } from "svelte";
  import { focused } from "./icons.ts";
  import { ago, type Branch, type Git } from "./git.svelte.ts";

  let { git, onclose, oncommit, onerror, onnote }: { git: Git; onclose: () => void; oncommit: () => void; onerror: (e: unknown) => void; onnote: (s: string, brief?: boolean) => void } = $props();

  const from = document.activeElement as HTMLElement | null;
  const leave = () => { onclose(); from?.focus(); };
  let list = $state.raw<Branch[] | null>(null);
  let text = $state("");
  let at = $state(0);
  let way = $state.raw<Branch | null>(null); // changes are in the way of this one
  let busy = $state(false);
  let box: HTMLElement;
  const now = $derived(git.now?.branch || "this commit");
  const found = $derived((list ?? []).filter((b) => b.name.toLowerCase().includes(text.trim().toLowerCase())));
  const fresh = $derived(text.trim().replace(/\s+/g, "-"));
  const canMake = $derived(!!fresh && !!list && !list.some((b) => b.name === fresh));
  const rows = $derived(found.length + (canMake ? 1 : 0));

  let alive = true;
  onMount(() => {
    alive = true;
    git.ask<Branch[]>("/branches").then((l) => { if (alive) list = l; }, (e) => { if (!alive) return; onerror(e); onclose(); });
    return () => { alive = false; };
  });
  $effect(() => {
    void text;
    at = 0;
  });
  $effect(() => {
    void at;
    box?.querySelector(".on")?.scrollIntoView({ block: "nearest" });
  });

  async function to(b: Branch, aside = false) {
    if (busy) return;
    if (b.here) return leave();
    busy = true;
    const had = git.count;
    try {
      const r = await git.act<{ inTheWay: boolean }>("switch", "/switch", { branch: b, aside });
      if (!alive) return;
      if (r.inTheWay) return void (way = b);
      const waits = git.now?.aside.some((a) => a.branch === b.name);
      if (aside) onnote(`Your changes are set aside. They come back in Source Control when you are on the old branch again.`);
      else if (waits) onnote("You set work aside on this branch. Source Control brings it back.");
      else if (had) onnote(`Your ${had === 1 ? "changed file" : `${had} changed files`} came along to ${b.name}.`, true);
      leave();
    } catch (e) {
      if (!alive) return;
      onerror(e);
      leave();
    } finally {
      busy = false;
    }
  }
  async function make() {
    if (busy) return;
    busy = true;
    try {
      await git.act("switch", "/create", { name: fresh });
      if (alive) leave();
    } catch (e) {
      if (!alive) return;
      onerror(e);
      leave();
    } finally {
      busy = false;
    }
  }
  const use = (i: number) => (i < found.length ? to(found[i]) : canMake ? make() : undefined);
  function key(e: KeyboardEvent) {
    if (e.key === "Escape") leave();
    else if (way) {
      if (e.key !== "Tab") return;
      const buttons = [...box.querySelectorAll<HTMLElement>(".way button:enabled")];
      if (buttons.length) {
        const i = buttons.indexOf(document.activeElement as HTMLElement);
        const next = e.shiftKey ? (i <= 0 ? buttons.length - 1 : i - 1) : (i < 0 || i >= buttons.length - 1 ? 0 : i + 1);
        buttons[next].focus();
      }
    }
    else if (e.key === "ArrowDown") { if (rows) at = Math.min(rows - 1, at + 1); }
    else if (e.key === "ArrowUp") at = Math.max(0, at - 1);
    else if (e.key === "Enter") { if (!busy) use(at); }
    else return;
    e.preventDefault();
    e.stopPropagation();
  }
</script>

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<div class="behind" onclick={leave}></div>
<div class="picker" role="dialog" aria-label="Branches" tabindex="-1" onkeydown={key} bind:this={box}>
  {#if way}
    <div class="way" role="alert">
      <h2>Your changes are in the way</h2>
      <p>{way.name} has other versions of files that you changed here. Nothing was switched, and nothing is lost.</p>
      <button class="go" use:focused disabled={busy} onclick={() => to(way!, true)}>Set my changes aside and switch</button>
      <button disabled={busy} onclick={() => { onclose(); oncommit(); }}>Commit them first</button>
      <button disabled={busy} onclick={leave}>Stay on {now}</button>
    </div>
  {:else}
    <input use:focused role="combobox" aria-expanded="true" aria-controls="branches" aria-activedescendant={rows ? `branch-${at}` : undefined} aria-label="Find or create a branch" placeholder="Find a branch, or name a new one" spellcheck="false" bind:value={text} />
    <div id="branches" role="listbox" aria-label="Branches">
      {#if list === null}<p class="loading" role="status">Loading branches…</p>{/if}
      {#each found as b, i (`${b.remote ?? ""}/${b.name}`)}
        <button id="branch-{i}" role="option" tabindex="-1" aria-selected={i === at} class:on={i === at} disabled={busy} onclick={() => to(b)} onpointermove={() => (at = i)}><i aria-hidden="true" class="codicon codicon-{b.here ? 'check' : b.remote ? 'cloud' : 'git-branch'}"></i><span title={b.name}>{b.name}</span><small>{b.remote ? `on ${b.remote}, ` : ""}{ago(b.when)}</small><em title={b.title}>{b.title}</em></button>
      {/each}
      {#if canMake}<button id="branch-{found.length}" role="option" tabindex="-1" aria-selected={at === found.length} class:on={at === found.length} disabled={busy} onclick={make} onpointermove={() => (at = found.length)}><i aria-hidden="true" class="codicon codicon-add"></i><span>Create {fresh}</span><small>from {now}</small></button>{/if}
      {#if list && !rows}<p>There is no commit yet, so there is only this branch.</p>{/if}
    </div>
  {/if}
</div>

<style>
  .behind { position: fixed; inset: 0; z-index: 60; }
  .picker { position: fixed; top: 6px; left: 50%; z-index: 61; width: min(560px, calc(100vw - 32px)); padding: 10px; transform: translateX(-50%); background: var(--over); box-shadow: 0 0 0 3px var(--panel); }
  input { width: 100%; height: 34px; padding: 0 10px; border: 1px solid var(--edge-2); border-radius: 2px; outline: 0; background: var(--field); color: var(--ink-hi); font: inherit; user-select: text; }
  #branches { max-height: min(420px, 60vh); margin-top: 6px; overflow: auto; }
  [role="option"] { display: flex; align-items: center; gap: 8px; width: 100%; height: 26px; padding: 0 10px; text-align: left; }
  [role="option"].on { --ink-3: var(--ink-2); background: var(--hover-2); color: var(--ink-hi); }
  i { flex: none; }
  span { flex: 0 1 auto; min-width: 0; max-width: 60%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  small { flex: 0 1 auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 12px; color: var(--ink-3); }
  em { flex: 1; min-width: 0; overflow: hidden; text-align: right; text-overflow: ellipsis; white-space: nowrap; font-size: 12px; font-style: normal; color: var(--ink-3); }
  .way { display: flex; flex-direction: column; gap: 8px; padding: 10px; }
  h2 { margin: 0; font-size: 14px; font-weight: 600; color: var(--ink-hi); }
  p { margin: 0; padding: 4px 8px; color: var(--ink-3); }
  .way p { padding: 0 0 4px; color: var(--ink); overflow-wrap: anywhere; }
  .way button { min-height: 28px; padding: 0 12px; overflow: hidden; text-overflow: ellipsis; border: 1px solid var(--edge); border-radius: 2px; }
  .way button:hover:enabled { background: var(--hover-2); border-color: var(--ink-hi); }
  .way .go { background: var(--blue); border-color: var(--blue); color: var(--on); font-weight: 600; }
  .way .go:hover:enabled { background: var(--blue-hover); }
  button:disabled { opacity: 0.6; cursor: default; }
</style>
