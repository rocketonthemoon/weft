<script lang="ts">
  // Left panel → Pages: collapsible section with active-page summary when collapsed, search when 6+ pages,
  // clean row density, resizable divider, click to switch, double-click to rename, × to delete (undoable).
  import { flushSync, tick } from "svelte";
  import { weft, api } from "../lib/bridge.svelte.ts";
  import { store } from "../lib/storage.ts";

  type PageRow = ReturnType<typeof weft["pages"]>[number];

  const COLLAPSED_KEY = "weft:pages-collapsed";
  const HEIGHT_KEY = "weft:pages-h";
  const FILTER_THRESHOLD = 6;
  const MIN_HEIGHT = 76;

  function readHeight(): number | null {
    const raw = store.get(HEIGHT_KEY);
    if (!raw) return null;
    const n = Number.parseInt(raw, 10);
    return Number.isFinite(n) && n >= MIN_HEIGHT && n <= 640 ? n : null;
  }

  let pages: PageRow[] = $state.raw([]);
  let collapsed = $state(store.get(COLLAPSED_KEY) === "1");
  let customHeight: number | null = $state(readHeight());
  let filter = $state("");
  let renaming: string | null = $state(null);
  let draft = $state("");
  let dragging = $state(false);
  let pagesEl: HTMLDivElement | undefined = $state();
  let filterEl: HTMLInputElement | undefined = $state();
  let lastCurId: string | null = null;

  weft.events.addEventListener("pages", () => {
    const next = weft.pages();
    const curId = next.find((p) => p.current)?.id ?? null;
    const switched = curId !== lastCurId;
    lastCurId = curId;
    pages = next;
    if (next.length < FILTER_THRESHOLD && filter) filter = "";
    flushSync();
    if (switched && !collapsed) {
      pagesEl?.querySelector(".page-row.cur")?.scrollIntoView({ block: "nearest" });
    }
  });

  const currentPage = $derived(pages.find((p) => p.current) ?? pages[0] ?? null);
  const showFilter = $derived(!collapsed && pages.length >= FILTER_THRESHOLD);
  const query = $derived(filter.trim().toLowerCase());
  const visiblePages = $derived(query ? pages.filter((p) => p.name.toLowerCase().includes(query)) : pages);

  const focusSelect = (el: HTMLInputElement) => { el.focus(); el.select(); };

  function toggleCollapsed() {
    collapsed = !collapsed;
    store.set(COLLAPSED_KEY, collapsed ? "1" : "0");
    if (!collapsed) {
      void tick().then(() => pagesEl?.querySelector(".page-row.cur")?.scrollIntoView({ block: "nearest" }));
    }
  }
  function addPage() {
    filter = "";
    if (collapsed) {
      collapsed = false;
      store.set(COLLAPSED_KEY, "0");
    }
    void api("POST", "/api/pages", {});
  }
  function clearFilter() {
    filter = "";
    filterEl?.focus();
  }
  function filterKeys(e: KeyboardEvent) {
    e.stopPropagation();
    if (e.key === "Escape") {
      e.preventDefault();
      if (filter) filter = "";
      else filterEl?.blur();
    }
  }

  function open(p: PageRow) {
    if (!p.current && renaming !== p.id) api("POST", `/api/pages/${encodeURIComponent(p.id)}/open`);
  }
  function startRename(e: MouseEvent, p: PageRow) {
    if ((e.target as HTMLElement).closest("[data-del-page]")) return;
    draft = p.name;
    renaming = p.id;
  }
  function finishRename(save: boolean) {
    const id = renaming;
    if (id == null) return;
    renaming = null;
    const page = pages.find((p) => p.id === id);
    const name = draft.trim();
    if (!save || !name || !page || name === page.name) return;
    pages = pages.map((p) => (p.id === id ? { ...p, name } : p)); // show it now; the server's update follows
    api("PATCH", `/api/pages/${encodeURIComponent(id)}`, { name });
  }
  function renameKeys(e: KeyboardEvent) {
    e.stopPropagation();
    if (e.key === "Enter") finishRename(true);
    if (e.key === "Escape") finishRename(false);
  }
  // Right-click a page: open, rename or delete it.
  function menu(e: MouseEvent, p: PageRow) {
    e.preventDefault();
    weft.showMenu({ x: e.clientX, y: e.clientY, items: [
      { act: "open", label: "Open", disabled: p.current },
      { act: "rename", label: "Rename" },
      "sep",
      { act: "delete", label: "Delete page", danger: true, disabled: pages.length < 2 },
    ], run: (act) => {
      if (act === "open") open(p);
      if (act === "rename") {
        if (collapsed) { collapsed = false; store.set(COLLAPSED_KEY, "0"); }
        draft = p.name; renaming = p.id;
      }
      if (act === "delete") void remove(null, p);
    } });
  }
  async function remove(e: MouseEvent | null, p: PageRow) {
    e?.stopPropagation();
    if (await weft.confirm(`Delete page "${p.name}" and its ${p.artboards} artboard(s)? You can undo this.`, { title: `Delete ${p.name}?`, okText: "Delete page", danger: true })) {
      await api("DELETE", `/api/pages/${encodeURIComponent(p.id)}`);
    }
  }

  function startResize(e: PointerEvent) {
    if (e.button !== 0 || collapsed || !pagesEl) return;
    e.preventDefault();
    const startY = e.clientY;
    const startH = pagesEl.getBoundingClientRect().height;
    const leftH = document.getElementById("left")?.getBoundingClientRect().height ?? window.innerHeight;
    const maxH = Math.max(MIN_HEIGHT + 40, Math.round(leftH - 250));
    dragging = true;
    const onMove = (ev: PointerEvent) => {
      customHeight = Math.round(Math.min(maxH, Math.max(MIN_HEIGHT, startH + (ev.clientY - startY))));
    };
    const onUp = () => {
      dragging = false;
      window.removeEventListener("pointermove", onMove);
      window.removeEventListener("pointerup", onUp);
      window.removeEventListener("pointercancel", onUp);
      if (customHeight != null) store.set(HEIGHT_KEY, String(customHeight));
    };
    window.addEventListener("pointermove", onMove);
    window.addEventListener("pointerup", onUp);
    window.addEventListener("pointercancel", onUp);
  }
  function resetResize() {
    customHeight = null;
    store.remove(HEIGHT_KEY);
  }
</script>

<div class="pages-wrap" class:collapsed>
  <div class="section-title pages-head">
    <button
      type="button"
      class="pages-toggle"
      id="pages-toggle"
      aria-expanded={!collapsed}
      aria-controls="pages"
      title={collapsed ? "Expand pages" : "Collapse pages"}
      onclick={toggleCollapsed}
    >
      <svg class="pages-chev" width="10" height="10" viewBox="0 0 12 12" fill="none" aria-hidden="true">
        <path d="M3.5 4.75L6 7.25l2.5-2.5" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" />
      </svg>
      <span>Pages</span>
      {#if pages.length > 1}<span class="pages-count" title={`${pages.length} pages`}>{pages.length}</span>{/if}
    </button>
    <button class="icon-btn" id="add-page" title="New page" aria-label="New page" onclick={addPage}>
      <svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true">
        <path d="M8 3v10M3 8h10" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" />
      </svg>
    </button>
  </div>

  {#if collapsed && currentPage}
    <button
      type="button"
      class="page-active-bar"
      title="Expand pages"
      onclick={toggleCollapsed}
      oncontextmenu={(e) => menu(e, currentPage)}
    >
      <span class="dot" aria-hidden="true"></span>
      <span class="nm">{currentPage.name}</span>
      <span class="pg-cnt">{currentPage.artboards}</span>
    </button>
  {/if}

  {#if showFilter}
    <div class="page-search">
      <label class="fld">
        <svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true">
          <circle cx="7" cy="7" r="4.5" stroke="#848a96" stroke-width="1.5" />
          <path d="M10.5 10.5L14 14" stroke="#848a96" stroke-width="1.5" stroke-linecap="round" />
        </svg>
        <input
          id="page-filter"
          bind:this={filterEl}
          bind:value={filter}
          placeholder="Filter pages…"
          autocomplete="off"
          onkeydown={filterKeys}
        >
        {#if filter}
          <button type="button" class="clear-btn" title="Clear page filter" aria-label="Clear page filter" onclick={clearFilter}>
            <svg width="10" height="10" viewBox="0 0 12 12" fill="none" aria-hidden="true">
              <path d="M3 3l6 6M9 3l-6 6" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" />
            </svg>
          </button>
        {/if}
      </label>
    </div>
  {/if}

  <div id="pages" bind:this={pagesEl} hidden={collapsed} style:max-height={customHeight != null ? `${customHeight}px` : undefined}>
    {#each visiblePages as p (p.id)}
      <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
      <div class="page-row" class:cur={p.current} data-page={p.id} onclick={() => open(p)} ondblclick={(e) => startRename(e, p)} oncontextmenu={(e) => menu(e, p)}>
        {#if renaming === p.id}<input bind:value={draft} onkeydown={renameKeys} onblur={() => finishRename(true)} use:focusSelect>{:else}<span class="nm">{p.name}</span>{/if}
        <span class="pg-cnt">{p.artboards}</span>
        {#if pages.length > 1}<button class="icon-btn del" data-del-page={p.id} title="Delete page" aria-label="Delete page" onclick={(e) => remove(e, p)}><svg width="10" height="10" viewBox="0 0 12 12" fill="none" aria-hidden="true"><path d="M3 3l6 6M9 3l-6 6" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" /></svg></button>{/if}
      </div>
    {:else}
      {#if query}<div class="pages-empty">No matching pages.</div>{/if}
    {/each}
  </div>

  {#if !collapsed}
    <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
    <div
      class="pages-splitter"
      class:dragging
      role="separator"
      aria-orientation="horizontal"
      aria-label="Resize pages panel"
      title="Drag to resize · Double-click to reset"
      onpointerdown={startResize}
      ondblclick={resetResize}
    ></div>
  {:else}
    <div class="pages-splitter static" aria-hidden="true"></div>
  {/if}
</div>
