<script lang="ts">
  // Browser-style tabs across the top of the window (#tabbar): Home (all projects), one tab per open project
  // (each shows its own project in this window), + for a new project, and Settings while it's open.
  // On Windows desktop (frameless), also hosts the left application menu (≡) and right window controls (— □ ×).
  // Middle-click or × closes a tab, drag to reorder, double-click to rename. The model is ../editor/tabs.ts.
  import { flushSync, onMount, tick } from "svelte";
  import { weft } from "../lib/bridge.svelte.ts";
  import { desktopAppBindings, isDesktop, isWindowsDesktop, publicOrigin } from "../lib/desktop.ts";

  let m = $state(weft.tabs());
  let ds = $state.raw(weft.desktopState());
  const refresh = () => {
    m = weft.tabs();
    ds = weft.desktopState();
    flushSync();
  };
  for (const ev of ["tabs", "projects", "dashboard", "desktop-state", "settings"]) weft.events.addEventListener(ev, refresh);

  const desktop = isDesktop();
  const winDesktop = isWindowsDesktop();
  let isMaximised = $state(false);
  let winMenuOpen = $state(false);
  let winMenuEl: HTMLDivElement | undefined = $state();
  let winMenuBtn: HTMLButtonElement | undefined = $state();

  async function syncMaximised() {
    if (!winDesktop) return;
    try {
      const max = Boolean(await window.runtime?.WindowIsMaximised?.());
      isMaximised = max;
      document.documentElement.classList.toggle("is-win-maximised", max);
      if (window.wails?.flags) {
        window.wails.flags.enableResize = !max;
      }
    } catch {
      // Ignore when desktop runtime is unavailable.
    }
  }

  onMount(() => {
    void syncMaximised();
  });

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
  function onEmptyStripDblClick(e: MouseEvent) {
    if (!desktop) return;
    if ((e.target as HTMLElement | null)?.closest("button, .tb-tab, input, .tb-win-menu")) return;
    window.runtime?.WindowToggleMaximise?.();
    if (winDesktop) setTimeout(() => void syncMaximised(), 60);
  }

  function toggleMaximise() {
    window.runtime?.WindowToggleMaximise?.();
    setTimeout(() => void syncMaximised(), 60);
  }

  async function toggleWinMenu(e: MouseEvent) {
    winMenuOpen = !winMenuOpen;
    if (!winMenuOpen) return;
    await tick();
    if (e.detail === 0) winMenuEl?.querySelector<HTMLButtonElement>("button:not(:disabled)")?.focus();
    else winMenuEl?.focus();
  }

  function closeWinMenu(refocus = false) {
    if (!winMenuOpen) return;
    winMenuOpen = false;
    if (refocus) winMenuBtn?.focus();
  }

  function winMenuKeys(e: KeyboardEvent) {
    if (!winMenuEl) return;
    e.stopPropagation();
    const items = [...winMenuEl.querySelectorAll<HTMLButtonElement>("button:not(:disabled)")];
    const at = items.indexOf(document.activeElement as HTMLButtonElement);
    if (e.key === "Escape") { e.preventDefault(); closeWinMenu(true); }
    else if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      const next = at < 0 ? (e.key === "ArrowDown" ? 0 : items.length - 1) : (at + (e.key === "ArrowDown" ? 1 : -1) + items.length) % items.length;
      items[next]?.focus();
    } else if (e.key === "Tab") { e.preventDefault(); closeWinMenu(true); }
  }

  async function runDesktopExport(format: "html" | "jsx") {
    closeWinMenu();
    const activeTab = m.tabs.find((t) => t.active);
    try {
      const saved = await desktopAppBindings()?.SaveZipExport?.(activeTab?.id || "", format);
      if (saved) {
        const base = saved.split(/[\\/]/).pop() || saved;
        weft.toast(`Saved ${base}`);
      }
    } catch (err) {
      weft.toast(`Export failed: ${err instanceof Error ? err.message : String(err)}`, { ms: 5000 });
    }
  }

  async function openWorkspaceFolder() {
    closeWinMenu();
    try {
      await desktopAppBindings()?.OpenDataFolder?.();
    } catch (err) {
      weft.toast(`Could not open workspace folder: ${err instanceof Error ? err.message : String(err)}`, { ms: 5000 });
    }
  }

  async function copyMcpCommand() {
    closeWinMenu();
    try {
      await desktopAppBindings()?.CopyMCPCommand?.();
      weft.toast("Copied MCP command");
    } catch (err) {
      weft.toast(`Could not copy MCP command: ${err instanceof Error ? err.message : String(err)}`, { ms: 5000 });
    }
  }

  async function checkRenderer() {
    closeWinMenu();
    try {
      const msg = await desktopAppBindings()?.RendererStatus?.();
      if (msg) weft.toast(msg, { ms: 5000 });
    } catch (err) {
      weft.toast(`Could not check renderer: ${err instanceof Error ? err.message : String(err)}`, { ms: 5000 });
    }
  }

  const needsWorkspace = $derived(Boolean(ds?.info?.needsWorkspace));
  const hasActiveProject = $derived(!needsWorkspace && m.tabs.some((t) => t.active));
</script>

<svelte:window
  onpointerdown={(e) => {
    if (!winMenuOpen) return;
    const t = e.target as HTMLElement | null;
    if (!t?.closest?.(".tb-win-menu, #tab-win-menu")) winMenuOpen = false;
  }}
  onkeydown={(e) => {
    if (winMenuOpen && e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      closeWinMenu(true);
    }
  }}
  onblur={() => { winMenuOpen = false; }}
  onresize={() => { winMenuOpen = false; void syncMaximised(); }}
/>

{#snippet gear(size: number, strokeWidth = 1.9)}
  <svg width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width={strokeWidth} stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
    <path d="M12.22 2h-.44a2 2 0 0 0-2 2v.18a2 2 0 0 1-1 1.73l-.43.25a2 2 0 0 1-2 0l-.15-.08a2 2 0 0 0-2.73.73l-.22.38a2 2 0 0 0 .73 2.73l.15.1a2 2 0 0 1 1 1.72v.51a2 2 0 0 1-1 1.74l-.15.09a2 2 0 0 0-.73 2.73l.22.38a2 2 0 0 0 2.73.73l.15-.08a2 2 0 0 1 2 0l.43.25a2 2 0 0 1 1 1.73V20a2 2 0 0 0 2 2h.44a2 2 0 0 0 2-2v-.18a2 2 0 0 1 1-1.73l.43-.25a2 2 0 0 1 2 0l.15.08a2 2 0 0 0 2.73-.73l.22-.39a2 2 0 0 0-.73-2.73l-.15-.08a2 2 0 0 1-1-1.74v-.5a2 2 0 0 1 1-1.74l.15-.09a2 2 0 0 0 .73-2.73l-.22-.38a2 2 0 0 0-2.73-.73l-.15.08a2 2 0 0 1-2 0l-.43-.25a2 2 0 0 1-1-1.73V4a2 2 0 0 0-2-2z"/>
    <circle cx="12" cy="12" r="3"/>
  </svg>
{/snippet}

<div class="tb-strip" role="tablist" tabindex="-1" aria-label="Open projects" ondblclick={onEmptyStripDblClick} ondragover={(e) => { if (dragging) e.preventDefault(); }} ondrop={drop}>
  {#if winDesktop}
    <button
      type="button"
      class="tb-menu"
      class:on={winMenuOpen}
      id="tab-win-menu"
      title="Menu"
      aria-label="Application menu"
      aria-haspopup="menu"
      aria-expanded={winMenuOpen}
      bind:this={winMenuBtn}
      onclick={toggleWinMenu}
    >
      <svg width="15" height="15" viewBox="0 0 16 16" fill="none" aria-hidden="true">
        <path d="M2.5 4.25h11M2.5 8h11M2.5 11.75h11" stroke="currentColor" stroke-width="1.35" stroke-linecap="round"/>
      </svg>
    </button>
  {/if}
  <button type="button" class="tb-home" class:on={m.homeActive} role="tab" aria-selected={m.homeActive} id="tab-home" title="All projects" onclick={() => weft.goHome()}>
    <svg class="tb-ic" width="14" height="14" viewBox="0 0 16 16" fill="none" aria-hidden="true"><rect x="2.25" y="2.25" width="4.75" height="4.75" rx="1.2" stroke="currentColor" stroke-width="1.35"/><rect x="9" y="2.25" width="4.75" height="4.75" rx="1.2" stroke="currentColor" stroke-width="1.35"/><rect x="2.25" y="9" width="4.75" height="4.75" rx="1.2" stroke="currentColor" stroke-width="1.35"/><rect x="9" y="9" width="4.75" height="4.75" rx="1.2" stroke="currentColor" stroke-width="1.35"/></svg>
    <span>Home</span>
  </button>
  {#if m.tabs.length > 0 || m.designSystemOpen || m.settingsOpen}
    <span class="tb-sep" aria-hidden="true"></span>
  {/if}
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
          <svg class="tb-ic" width="14" height="14" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M4.25 2.25h4.8L12.75 6v7.75a1 1 0 01-1 1h-7.5a1 1 0 01-1-1V3.25a1 1 0 011-1z" stroke="currentColor" stroke-width="1.3" stroke-linejoin="round"/><path d="M9 2.25V6h3.75" stroke="currentColor" stroke-width="1.25" stroke-linejoin="round"/></svg>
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
    {#if m.designSystemOpen}
      <div
        class="tb-tab tb-design-system"
        class:on={m.designSystemActive}
        role="tab"
        tabindex="0"
        aria-selected={m.designSystemActive}
        id="tab-design-system"
        title="Workspace Design.md library"
        onclick={() => weft.openDesignSystemTab()}
        onauxclick={(e) => { if (e.button === 1) { e.preventDefault(); weft.closeDesignSystemTab(); } }}
        onmousedown={(e) => { if (e.button === 1) e.preventDefault(); }}
        onkeydown={(e) => {
          if (e.key === "Enter" || e.key === " ") { e.preventDefault(); weft.openDesignSystemTab(); }
          else if (e.key === "Delete") { e.preventDefault(); weft.closeDesignSystemTab(); }
        }}
      >
        <svg class="tb-ic" width="14" height="14" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M3.25 2.75h6.25l3.25 3.25v7.25a1 1 0 01-1 1h-8.5a1 1 0 01-1-1v-9.5a1 1 0 011-1z" stroke="currentColor" stroke-width="1.3" stroke-linejoin="round"/><path d="M9.25 2.75V6h3.25M5.25 8.5h5.5M5.25 11h3.75" stroke="currentColor" stroke-width="1.2" stroke-linecap="round"/></svg>
        <span class="tb-name">Design System</span>
        <button type="button" class="tb-x" tabindex="-1" title="Close Design System tab" aria-label="Close Design System tab" onclick={(e) => { e.stopPropagation(); weft.closeDesignSystemTab(); }}>
          <svg width="10" height="10" viewBox="0 0 12 12" fill="none" aria-hidden="true"><path d="M3 3l6 6M9 3l-6 6" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"/></svg>
        </button>
      </div>
    {/if}
    {#if m.settingsOpen}
      <div
        class="tb-tab tb-settings"
        class:on={m.settingsActive}
        role="tab"
        tabindex="0"
        aria-selected={m.settingsActive}
        id="tab-settings"
        onclick={() => weft.openSettings(true)}
        onauxclick={(e) => { if (e.button === 1) { e.preventDefault(); weft.openSettings(false); } }}
        onmousedown={(e) => { if (e.button === 1) e.preventDefault(); }}
        onkeydown={(e) => {
          if (e.key === "Enter" || e.key === " ") { e.preventDefault(); weft.openSettings(true); }
          else if (e.key === "Delete") { e.preventDefault(); weft.openSettings(false); }
        }}
      >
        {@render gear(14, 1.9)}
        <span class="tb-name">Settings</span>
        <button type="button" class="tb-x" tabindex="-1" title="Close settings" aria-label="Close settings" onclick={(e) => { e.stopPropagation(); weft.openSettings(false); }}>
          <svg width="10" height="10" viewBox="0 0 12 12" fill="none" aria-hidden="true"><path d="M3 3l6 6M9 3l-6 6" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"/></svg>
        </button>
      </div>
    {/if}
    <button type="button" class="tb-new" id="tab-new" title="New project" aria-label="New project" onclick={() => weft.newProjectTab()}>
      <svg width="13" height="13" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M8 3v10M3 8h10" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"/></svg>
    </button>
  </div>
  {#if !m.settingsActive && !m.homeActive}
    <button type="button" class="tb-gear" id="tab-settings-btn" title="Settings (Ctrl+,)" aria-label="Settings" onclick={() => weft.openSettings(true)}>
      {@render gear(15, 1.85)}
    </button>
  {/if}
  {#if winDesktop}
    <div class="tb-win-ctrls" role="group" aria-label="Window controls">
      <button type="button" class="tb-win-btn" id="win-minimize" title="Minimize" aria-label="Minimize window" onclick={() => window.runtime?.WindowMinimise?.()}>
        <svg width="10" height="10" viewBox="0 0 10 10" fill="none" aria-hidden="true">
          <path d="M1 5h8" stroke="currentColor" stroke-width="1"/>
        </svg>
      </button>
      <button type="button" class="tb-win-btn" id="win-maximize" title={isMaximised ? "Restore" : "Maximize"} aria-label={isMaximised ? "Restore window" : "Maximize window"} onclick={toggleMaximise}>
        {#if isMaximised}
          <svg width="10" height="10" viewBox="0 0 10 10" fill="none" aria-hidden="true">
            <rect x="1.5" y="3" width="5.5" height="5.5" stroke="currentColor" stroke-width="1"/>
            <path d="M3.2 3V1.5h5.3v5.3H7" stroke="currentColor" stroke-width="1"/>
          </svg>
        {:else}
          <svg width="10" height="10" viewBox="0 0 10 10" fill="none" aria-hidden="true">
            <rect x="1.5" y="1.5" width="7" height="7" stroke="currentColor" stroke-width="1"/>
          </svg>
        {/if}
      </button>
      <button type="button" class="tb-win-btn tb-win-close" id="win-close" title="Close" aria-label="Close window" onclick={() => window.runtime?.Quit?.()}>
        <svg width="10" height="10" viewBox="0 0 10 10" fill="none" aria-hidden="true">
          <path d="M1.5 1.5l7 7M8.5 1.5l-7 7" stroke="currentColor" stroke-width="1.1" stroke-linecap="round"/>
        </svg>
      </button>
    </div>
  {/if}
</div>

{#if winDesktop && winMenuOpen}
  <div class="menu tb-win-menu" role="menu" tabindex="-1" aria-label="Application menu" bind:this={winMenuEl} onkeydown={winMenuKeys}>
    <button type="button" role="menuitem" disabled={needsWorkspace} onclick={() => { closeWinMenu(); weft.newProjectTab(); }}><span>New project…</span><kbd>Ctrl N</kbd></button>
    <button type="button" role="menuitem" disabled={needsWorkspace} onclick={() => { closeWinMenu(); weft.goHome(); }}><span>Projects dashboard</span><kbd>Ctrl O</kbd></button>
    <div class="sep"></div>
    <button type="button" role="menuitem" onclick={() => { closeWinMenu(); weft.openWorkspacePicker(true); }}><span>Choose workspace folder…</span><kbd>Ctrl Shift O</kbd></button>
    <button type="button" role="menuitem" disabled={needsWorkspace} onclick={() => void openWorkspaceFolder()}><span>Open workspace folder</span></button>
    <div class="sep"></div>
    <button type="button" role="menuitem" disabled={!hasActiveProject} onclick={() => void runDesktopExport("html")}><span>Export project ZIP (HTML)…</span></button>
    <button type="button" role="menuitem" disabled={!hasActiveProject} onclick={() => void runDesktopExport("jsx")}><span>Export project ZIP (JSX)…</span></button>
    <div class="sep"></div>
    <button type="button" role="menuitem" disabled={needsWorkspace} onclick={() => void copyMcpCommand()}><span>Copy MCP add command</span></button>
    <button type="button" role="menuitem" onclick={() => { closeWinMenu(); window.runtime?.BrowserOpenURL?.(publicOrigin()); }}><span>Open Studio in browser</span></button>
    <button type="button" role="menuitem" onclick={() => void checkRenderer()}><span>Check screenshot renderer</span></button>
    <div class="sep"></div>
    <button type="button" role="menuitem" onclick={() => { closeWinMenu(); weft.openSettings(true); }}><span>Settings…</span><kbd>Ctrl ,</kbd></button>
    <button type="button" role="menuitem" onclick={() => { closeWinMenu(); window.runtime?.Quit?.(); }}><span>Quit</span><kbd>Alt F4</kbd></button>
  </div>
{/if}
