<script lang="ts">
  // Browser-style tabs across the top of the window (#tabbar): Home (all projects), one tab per open project
  // (each shows its own project in this window), + for a new project, and Settings while it's open.
  // Middle-click or × closes a tab, drag to reorder, double-click to rename. The model is ../editor/tabs.ts.
  import { flushSync, tick } from "svelte";
  import { weft } from "../lib/bridge.svelte.ts";

  let m = $state(weft.tabs());
  const refresh = () => { m = weft.tabs(); flushSync(); };
  for (const ev of ["tabs", "projects", "dashboard", "desktop-state", "settings"]) weft.events.addEventListener(ev, refresh);

  // Rename in place.
  let renaming = $state<string | null>(null);
  let draft = $state("");
  let input = $state<HTMLInputElement | null>(null);
  async function startRename(id: string, name: string) {
    renaming = id;
    draft = name;
    await tick();
    input?.select();
  }
  function finishRename(save: boolean) {
    const id = renaming;
    renaming = null;
    if (save && id && draft.trim()) void weft.renameProject(id, draft);
  }

  // Drag to reorder.
  let dragging = $state<string | null>(null);
  let dropAt = $state<number | null>(null);
  function dragStart(e: DragEvent, id: string) {
    dragging = id;
    e.dataTransfer?.setData("text/plain", id);
    if (e.dataTransfer) e.dataTransfer.effectAllowed = "move";
  }
  function dragOver(e: DragEvent, i: number) {
    if (!dragging) return;
    e.preventDefault();
    const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
    dropAt = e.clientX < r.left + r.width / 2 ? i : i + 1;
  }
  function drop(e: DragEvent) {
    e.preventDefault();
    if (dragging && dropAt !== null) {
      const from = m.tabs.findIndex((t) => t.id === dragging);
      weft.moveTab(dragging, from >= 0 && from < dropAt ? dropAt - 1 : dropAt);
    }
    dragging = null;
    dropAt = null;
  }

  function onTabClick(id: string) {
    if (renaming === id) return;
    void weft.activateTab(id);
  }
  function onAux(e: MouseEvent, id: string) {
    if (e.button !== 1) return; // middle-click closes, as in browsers
    e.preventDefault();
    void weft.closeTab(id);
  }
  function onKey(e: KeyboardEvent, id: string) {
    if (e.key === "Delete") { e.preventDefault(); void weft.closeTab(id); }
    if (e.key === "F2") { e.preventDefault(); const t = m.tabs.find((x) => x.id === id); if (t) void startRename(id, t.name); }
  }
</script>

<div class="tb-strip" role="tablist" tabindex="-1" aria-label="Open projects" ondragover={(e) => { if (dragging) e.preventDefault(); }} ondrop={drop}>
  <button type="button" class="tb-home" class:on={m.homeActive} role="tab" aria-selected={m.homeActive} id="tab-home" title="All projects" onclick={() => weft.goHome()}>
    <svg width="18" height="18" viewBox="4.5 4.5 23 23" fill="none" aria-hidden="true"><rect x="5.5" y="5.5" width="13.5" height="13.5" rx="3.2" fill="#2f5fe0"/><rect x="9.25" y="9.25" width="13.5" height="13.5" rx="3.2" fill="#4c7dff"/><rect x="13" y="13" width="13.5" height="13.5" rx="3.2" fill="#dbe5ff"/></svg>
    <span>Home</span>
  </button>
  <div class="tb-tabs">
    {#each m.tabs as t, i (t.id)}
      <div
        class="tb-tab"
        class:on={t.active}
        class:dragging={dragging === t.id}
        class:drop-before={dropAt === i && dragging !== t.id}
        class:drop-after={dropAt === i + 1 && i === m.tabs.length - 1}
        role="tab"
        tabindex="0"
        aria-selected={t.active}
        data-tab-id={t.id}
        title={t.agent ? `${t.name} · an agent is working here` : t.temp ? `${t.name} (temporary — edit to save)` : t.name}
        draggable={renaming !== t.id}
        ondragstart={(e) => dragStart(e, t.id)}
        ondragover={(e) => dragOver(e, i)}
        ondragend={() => { dragging = null; dropAt = null; }}
        onclick={() => onTabClick(t.id)}
        onauxclick={(e) => onAux(e, t.id)}
        onmousedown={(e) => { if (e.button === 1) e.preventDefault(); }}
        ondblclick={() => startRename(t.id, t.name)}
        onkeydown={(e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); onTabClick(t.id); } else onKey(e, t.id); }}
      >
        {#if t.agent}
          <span class="tb-agent" aria-label="Agent working"><i></i></span>
        {:else}
          <span class="tb-dot" style:background={t.color || "#9ad6a4"} aria-hidden="true"></span>
        {/if}
        {#if renaming === t.id}
          <input
            class="tb-rename"
            bind:this={input}
            bind:value={draft}
            aria-label="Project name"
            onclick={(e) => e.stopPropagation()}
            onkeydown={(e) => { e.stopPropagation(); if (e.key === "Enter") finishRename(true); if (e.key === "Escape") finishRename(false); }}
            onblur={() => finishRename(true)}
          />
        {:else}
          <span class="tb-name">{t.name}</span>
        {/if}
        <button type="button" class="tb-x" tabindex="-1" title="Close tab" aria-label={`Close ${t.name}`} onclick={(e) => { e.stopPropagation(); void weft.closeTab(t.id); }}>
          <svg width="10" height="10" viewBox="0 0 12 12" fill="none" aria-hidden="true"><path d="M3 3l6 6M9 3l-6 6" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"/></svg>
        </button>
      </div>
    {/each}
    {#if m.settingsOpen}
      <div class="tb-tab on tb-settings" role="tab" tabindex="0" aria-selected="true" id="tab-settings">
        <svg width="13" height="13" viewBox="0 0 16 16" fill="none" aria-hidden="true"><circle cx="8" cy="8" r="2.1" stroke="currentColor" stroke-width="1.4"/><path d="M6.9 1.9h2.2l.35 1.6 1.2.7 1.55-.5 1.1 1.9-1.2 1.1v1.4l1.2 1.1-1.1 1.9-1.55-.5-1.2.7-.35 1.6H6.9l-.35-1.6-1.2-.7-1.55.5-1.1-1.9 1.2-1.1V7.3l-1.2-1.1 1.1-1.9 1.55.5 1.2-.7.35-1.6z" stroke="currentColor" stroke-width="1.3" stroke-linejoin="round"/></svg>
        <span class="tb-name">Settings</span>
        <button type="button" class="tb-x" tabindex="-1" title="Close settings" aria-label="Close settings" onclick={() => weft.openSettings(false)}>
          <svg width="10" height="10" viewBox="0 0 12 12" fill="none" aria-hidden="true"><path d="M3 3l6 6M9 3l-6 6" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"/></svg>
        </button>
      </div>
    {/if}
    <button type="button" class="tb-new" id="tab-new" title="New project" aria-label="New project" onclick={() => weft.newProjectTab()}>
      <svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M8 3v10M3 8h10" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"/></svg>
    </button>
  </div>
  <button type="button" class="tb-gear" id="tab-settings-btn" title="Settings (Ctrl+,)" aria-label="Settings" onclick={() => weft.openSettings(true)}>
    <svg width="15" height="15" viewBox="0 0 16 16" fill="none" aria-hidden="true"><circle cx="8" cy="8" r="2.1" stroke="currentColor" stroke-width="1.4"/><path d="M6.9 1.9h2.2l.35 1.6 1.2.7 1.55-.5 1.1 1.9-1.2 1.1v1.4l1.2 1.1-1.1 1.9-1.55-.5-1.2.7-.35 1.6H6.9l-.35-1.6-1.2-.7-1.55.5-1.1-1.9 1.2-1.1V7.3l-1.2-1.1 1.1-1.9 1.55.5 1.2-.7.35-1.6z" stroke="currentColor" stroke-width="1.3" stroke-linejoin="round"/></svg>
  </button>
</div>
