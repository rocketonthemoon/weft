<script lang="ts">
  // Left Sidebar -> Theme tab: Paper-inspired minimal flat token manager promoted out of PagePanel.
  // Supports searchable flat collapsible accordions (Colors, Typography, Radii, Spacing, Classes),
  // inline editing, SV ColorPopover editing, + token creation, W3C tokens import/export, and raw CSS.
  import { onMount } from "svelte";
  import { api, weft } from "../lib/bridge.svelte.ts";
  import { isColorValue } from "../lib/cssfx.ts";
  import { isFontFamilyToken, isFontWeightToken } from "../lib/typography.ts";
  import { WeftRootCss } from "../lib/root-css.ts";
  import ColorPopover from "./inspector/ColorPopover.svelte";
  import type { RootCss } from "../lib/types.ts";

  type TokenGroup = "colors" | "typography" | "radii" | "spacing" | "motion";
  type DesignDocRef = { id: string; name: string };

  let rootCss = $state<RootCss>({ vars: {}, rules: [] });
  let definedClasses = $state<string[]>([]);
  let definedKeyframes = $state<string[]>([]);
  let designDocs = $state<DesignDocRef[]>([]);
  let linkedDocId = $state(weft.linkedDesignDocId?.() || "");
  let linkingBusy = $state(false);
  let search = $state("");
  let toolsOpen = $state(false);
  let rawCssOpen = $state(false);
  let openGroups = $state<Record<string, boolean>>({
    colors: true,
    typography: true,
    radii: true,
    spacing: true,
    motion: true,
    classes: true,
    keyframes: true,
  });
  let addingGroup = $state<TokenGroup | null>(null);
  let newName = $state("");
  let newVal = $state("");
  let projectId = "";
  let activeColor = $state<{ key: string; val: string; el: HTMLElement } | null>(null);

  function refresh() {
    const theme = weft.rootTheme?.();
    if (theme) {
      if (projectId && projectId !== theme.projectId) activeColor = null;
      projectId = theme.projectId || "";
      rootCss = theme.rootCss || { vars: {}, rules: [] };
      definedClasses = theme.definedClasses || [];
      definedKeyframes = theme.definedKeyframes || WeftRootCss.definedKeyframes(rootCss);
    } else {
      const m = weft.inspectorModel();
      if (m && "rootCss" in m && m.rootCss) {
        rootCss = m.rootCss;
        definedClasses = m.definedClasses || [];
        definedKeyframes = m.definedKeyframes || WeftRootCss.definedKeyframes(rootCss);
      } else {
        const ctx = weft.projectColors();
        rootCss = { vars: ctx.rootVars || {}, rules: [] };
        definedClasses = [];
        definedKeyframes = [];
      }
    }
    linkedDocId = weft.linkedDesignDocId?.() || "";
  }

  $effect(() => {
    if (activeColor && !grouped.colors.some(([k]) => k === activeColor!.key)) {
      activeColor = null;
    }
  });

  async function refreshDesignDocs() {
    const list = (await api("GET", "/api/design-docs")) as DesignDocRef[] | null;
    if (Array.isArray(list)) designDocs = list;
  }

  async function onLinkDesignDocChange(e: Event) {
    const nextId = (e.currentTarget as HTMLSelectElement).value;
    if (linkingBusy) return;
    linkingBusy = true;
    try {
      await weft.linkProjectDesignDoc(nextId);
      linkedDocId = weft.linkedDesignDocId?.() || "";
    } finally {
      linkingBusy = false;
    }
  }

  refresh();
  weft.events.addEventListener("root-vars", refresh);
  weft.events.addEventListener("inspector", refresh);
  weft.events.addEventListener("projects", refresh);
  weft.events.addEventListener("linked-design-doc", refresh);

  onMount(() => {
    void refreshDesignDocs();
    const onDocs = () => void refreshDesignDocs();
    weft.events.addEventListener("design-docs", onDocs);
    return () => weft.events.removeEventListener("design-docs", onDocs);
  });

  const classifyToken = (k: string, v: string): TokenGroup => {
    if (isColorValue(v, weft.h.resolveVars)) return "colors";
    const kl = k.toLowerCase();
    const vl = v.trim().toLowerCase();
    if (/^--(duration|dur|ease|easing|timing|transition|delay|anim)/.test(kl) || /^-?\d+(?:\.\d+)?(ms|s)$/.test(vl) || /^(cubic-bezier|steps)\(/.test(vl)) {
      return "motion";
    }
    if (/^--(font|type|text|weight|leading|tracking|line-height|letter)/.test(kl) || isFontFamilyToken(k, v, weft.h.resolveVars) || isFontWeightToken(k, v, weft.h.resolveVars)) {
      return "typography";
    }
    if (/^--(radius|radii|round)/.test(kl)) return "radii";
    return "spacing";
  };

  const q = $derived(search.trim().toLowerCase());
  const allVars = $derived(Object.entries(rootCss.vars || {}));
  const totalCount = $derived(allVars.length + definedClasses.length + definedKeyframes.length);

  const grouped = $derived.by(() => {
    const groups: Record<TokenGroup, [string, string][]> = {
      colors: [],
      typography: [],
      radii: [],
      spacing: [],
      motion: [],
    };
    for (const [k, v] of allVars) {
      if (q && !k.toLowerCase().includes(q) && !v.toLowerCase().includes(q)) continue;
      groups[classifyToken(k, v)].push([k, v]);
    }
    return groups;
  });

  const filteredClasses = $derived(
    q ? definedClasses.filter((c) => c.toLowerCase().includes(q)) : definedClasses,
  );
  const filteredKeyframes = $derived(
    q ? definedKeyframes.filter((k) => k.toLowerCase().includes(q)) : definedKeyframes,
  );
  const clsOpen = $derived(Boolean(q) || Boolean(openGroups.classes));
  const kfOpen = $derived(Boolean(q) || Boolean(openGroups.keyframes));

  const GROUP_META: { id: TokenGroup; title: string; placeholderName: string; defaultVal: string }[] = [
    { id: "colors", title: "Color", placeholderName: "--accent", defaultVal: "#3b82f6" },
    { id: "radii", title: "Radius", placeholderName: "--radius-md", defaultVal: "12px" },
    { id: "spacing", title: "Spacing", placeholderName: "--space-4", defaultVal: "16px" },
    { id: "typography", title: "Typography", placeholderName: "--font-display", defaultVal: "'Inter', sans-serif" },
    { id: "motion", title: "Motion", placeholderName: "--duration-base", defaultVal: "240ms" },
  ];

  async function saveVar(name: string, val: string | null) {
    await weft.api("PATCH", "/api/root-css", { vars: { [name]: val } });
  }

  async function deleteClass(cls: string) {
    await weft.api("PATCH", "/api/root-css", { classes: { [cls]: null } });
  }

  async function deleteKeyframe(name: string) {
    await weft.api("PATCH", "/api/root-css", { keyframes: { [name]: null } });
  }

  const keyframeSummary = (name: string) => {
    const kfs = (rootCss.keyframes || []).filter((k) => k.name === name);
    if (!kfs.length) return name;
    const steps = kfs.flatMap((k) => k.steps.map((s) => s.offset));
    return `@keyframes ${name} (${steps.join(" → ")})`;
  };

  function startAdd(g: TokenGroup) {
    openGroups = { ...openGroups, [g]: true };
    if (addingGroup === g) { addingGroup = null; return; }
    const meta = GROUP_META.find((m) => m.id === g)!;
    addingGroup = g;
    newName = meta.placeholderName;
    newVal = meta.defaultVal;
  }

  function toggleGroup(id: string) {
    openGroups = { ...openGroups, [id]: !openGroups[id] };
  }

  async function submitNewToken(g: TokenGroup) {
    const clean = newName.trim().replace(/^--+/, "");
    if (!/^[a-zA-Z][\w-]{0,63}$/.test(clean)) {
      weft.toast("Token name must start with a letter (letters, digits, - or _)");
      return;
    }
    const cssName = `--${clean}`;
    const val = newVal.trim();
    if (!val) {
      weft.toast("Enter a CSS value for the token");
      return;
    }
    const res = await weft.api("PATCH", "/api/root-css", { vars: { [cssName]: val } });
    if (res) {
      addingGroup = null;
      weft.toast(`Added token ${cssName}`);
    }
  }

  async function applyRawCss(textarea: HTMLTextAreaElement | null) {
    if (!textarea) return;
    await weft.applyRootCss(textarea.value);
  }

  function pickTokensFile(e: Event) {
    e.stopPropagation();
    const input = e.currentTarget as HTMLInputElement;
    if (input.files?.length) weft.importTokensFile(input.files[0]);
    input.value = "";
  }

  function importFromProject(e: MouseEvent) {
    const others = weft.otherProjects();
    const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
    weft.showMenu({
      x: r.left,
      y: r.bottom + 4,
      items: others.length ? others.map((p) => ({ act: p.id, label: p.name })) : [{ act: "none", label: "No other projects", disabled: true }],
      run: async (id) => {
        if (await weft.confirm("Copy its variables and classes into this project?", { title: "Import styles", okText: "Import" })) {
          weft.importStylesFrom(id);
        }
      },
    });
  }
</script>

<div class="theme-panel">
  <div class="theme-dd-box" id="theme-design-doc">
    <div class="theme-dd-top">
      <span class="theme-dd-label">Design.md</span>
      {#if linkedDocId}
        <button type="button" class="theme-dd-link" title="Open linked Design.md" onclick={() => weft.openDesignSystemTab(linkedDocId)}>Open</button>
      {:else}
        <button type="button" class="theme-dd-link" title="Open Design System tab" onclick={() => weft.openDesignSystemTab()}>Manage</button>
      {/if}
    </div>
    <label class="fld theme-dd-select">
      <select id="theme-linked-dd" aria-label="Linked Design.md" value={linkedDocId} disabled={linkingBusy} onchange={(e) => void onLinkDesignDocChange(e)}>
        <option value="">None (unlinked)</option>
        {#each designDocs as dd (dd.id)}
          <option value={dd.id}>{dd.name}</option>
        {/each}
      </select>
    </label>
  </div>
  <div class="theme-top">
    <span class="theme-total">{totalCount} token{totalCount === 1 ? "" : "s"}</span>
    <label class="fld theme-search">
      <svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><circle cx="7" cy="7" r="4.5" stroke="currentColor" stroke-width="1.4" /><path d="M10.5 10.5L14 14" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" /></svg>
      <input data-theme-search placeholder="Filter tokens…" autocomplete="off" bind:value={search}>
      {#if search}
        <button type="button" class="clear-btn" aria-label="Clear token filter" onclick={() => { search = ""; }}>
          <svg width="10" height="10" viewBox="0 0 12 12" fill="none" aria-hidden="true"><path d="M3 3l6 6M9 3l-6 6" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" /></svg>
        </button>
      {/if}
    </label>
  </div>

  {#each GROUP_META as grp (grp.id)}
    {@const items = grouped[grp.id]}
    {@const isOpen = Boolean(q) || addingGroup === grp.id || Boolean(openGroups[grp.id])}
    <section class="theme-sec" data-theme-group={grp.id}>
      <header class="theme-sec-h">
        <button type="button" class="theme-acc-btn" aria-expanded={isOpen} onclick={() => toggleGroup(grp.id)}>
          <svg class="theme-chev" class:open={isOpen} width="10" height="10" viewBox="0 0 12 12" fill="none" aria-hidden="true"><path d="M4.5 2.75L7.75 6 4.5 9.25" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" /></svg>
          <span class="theme-sec-title">{grp.title}</span>
          {#if items.length}<span class="theme-sec-n">{items.length}</span>{/if}
        </button>
        <button
          type="button"
          class="icon-btn theme-add-btn"
          data-theme-add={grp.id}
          title={`Add ${grp.title.toLowerCase()} token`}
          aria-label={`Add ${grp.title.toLowerCase()} token`}
          onclick={() => startAdd(grp.id)}
        >
          <svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M8 3v10M3 8h10" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" /></svg>
        </button>
      </header>

      {#if addingGroup === grp.id}
        <div class="theme-add-box">
          <input aria-label="Token name" data-theme-new-name placeholder="--token" data-mono="" bind:value={newName}>
          <input aria-label="Token value" data-theme-new-val placeholder={grp.defaultVal} data-mono="" bind:value={newVal} onkeydown={(e) => { if (e.key === "Enter") { e.preventDefault(); void submitNewToken(grp.id); } }}>
          <button type="button" class="btn primary" data-theme-save onclick={() => void submitNewToken(grp.id)}>Save</button>
        </div>
      {/if}

      {#if isOpen}
        {#if items.length}
          <div class="theme-rows">
            {#each items as [k, v] (k)}
              {@const resolved = weft.h.resolveVars(v)}
              <div class="theme-row" data-theme-var={k}>
                {#if grp.id === "colors"}
                  <button
                    type="button"
                    class="theme-sw"
                    style={`background:${resolved || v}`}
                    title={`Edit ${k} color`}
                    aria-label={`Edit ${k} color`}
                    onclick={(e) => {
                      const el = e.currentTarget as HTMLElement;
                      activeColor = activeColor?.key === k ? null : { key: k, val: v, el };
                    }}
                  ></button>
                {:else if grp.id === "typography"}
                  <span class="theme-glyph" aria-hidden="true">Aa</span>
                {:else if grp.id === "radii"}
                  <svg class="theme-glyph-ic" width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M4 12V7a3 3 0 013-3h5" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" /></svg>
                {:else if grp.id === "motion"}
                  <svg class="theme-glyph-ic" width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><circle cx="8" cy="8" r="5.2" stroke="currentColor" stroke-width="1.3" /><path d="M8 5v3.2l2.2 1.3" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" /></svg>
                {:else}
                  <svg class="theme-glyph-ic" width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M3 3v10M13 3v10M5.5 8h5" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" /></svg>
                {/if}
                <span class="theme-var-k" title={k}>{k.replace(/^--/, "")}</span>
                <input
                  class="theme-var-v"
                  aria-label={`${k} value`}
                  value={v}
                  data-mono=""
                  onchange={(e) => {
                    const next = (e.currentTarget as HTMLInputElement).value.trim();
                    if (next && next !== v) void saveVar(k, next);
                  }}
                >
                <button type="button" class="icon-btn theme-del" title={`Remove ${k}`} aria-label={`Remove ${k}`} onclick={() => void saveVar(k, null)}>×</button>
              </div>
            {/each}
          </div>
        {:else if addingGroup !== grp.id}
          <div class="theme-empty">No {grp.title.toLowerCase()} tokens</div>
        {/if}
      {/if}
    </section>
  {/each}

  <section class="theme-sec" data-theme-group="classes">
    <header class="theme-sec-h">
      <button type="button" class="theme-acc-btn" aria-expanded={clsOpen} onclick={() => toggleGroup("classes")}>
        <svg class="theme-chev" class:open={clsOpen} width="10" height="10" viewBox="0 0 12 12" fill="none" aria-hidden="true"><path d="M4.5 2.75L7.75 6 4.5 9.25" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" /></svg>
        <span class="theme-sec-title">Classes</span>
        {#if filteredClasses.length}<span class="theme-sec-n">{filteredClasses.length}</span>{/if}
      </button>
    </header>
    {#if clsOpen}
      {#if filteredClasses.length}
        <div class="theme-classes">
          {#each filteredClasses as c (c)}
            <span class="class-chip">
              .{c}
              <button type="button" title={`Remove .${c}`} aria-label={`Remove .${c}`} onclick={() => void deleteClass(c)}>×</button>
            </span>
          {/each}
        </div>
      {:else}
        <div class="theme-empty">No shared classes yet.</div>
      {/if}
    {/if}
  </section>

  <section class="theme-sec" data-theme-group="keyframes">
    <header class="theme-sec-h">
      <button type="button" class="theme-acc-btn" aria-expanded={kfOpen} onclick={() => toggleGroup("keyframes")}>
        <svg class="theme-chev" class:open={kfOpen} width="10" height="10" viewBox="0 0 12 12" fill="none" aria-hidden="true"><path d="M4.5 2.75L7.75 6 4.5 9.25" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" /></svg>
        <span class="theme-sec-title">Keyframes</span>
        {#if filteredKeyframes.length}<span class="theme-sec-n">{filteredKeyframes.length}</span>{/if}
      </button>
      {#if filteredKeyframes.length}
        <button type="button" class="icon-btn theme-add-btn" title="Replay canvas animations" aria-label="Replay canvas animations" onclick={() => weft.replayAnimations?.()}>
          <svg width="11" height="11" viewBox="0 0 12 12" fill="currentColor" aria-hidden="true"><path d="M3 2.2l6.5 3.8L3 9.8z" /></svg>
        </button>
      {/if}
    </header>
    {#if kfOpen}
      {#if filteredKeyframes.length}
        <div class="theme-classes">
          {#each filteredKeyframes as kf (kf)}
            <span class="class-chip" title={keyframeSummary(kf)}>
              @{kf}
              <button type="button" title={`Remove @keyframes ${kf}`} aria-label={`Remove @keyframes ${kf}`} onclick={() => void deleteKeyframe(kf)}>×</button>
            </span>
          {/each}
        </div>
      {:else}
        <div class="theme-empty">No @keyframes yet.</div>
      {/if}
    {/if}
  </section>

  <section class="theme-sec theme-io">
    <button type="button" class="theme-acc-btn theme-io-toggle" aria-expanded={toolsOpen} onclick={() => { toolsOpen = !toolsOpen; }}>
      <svg class="theme-chev" class:open={toolsOpen} width="10" height="10" viewBox="0 0 12 12" fill="none" aria-hidden="true"><path d="M4.5 2.75L7.75 6 4.5 9.25" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" /></svg>
      <span class="theme-sec-title">Import / Export & CSS</span>
    </button>
    {#if toolsOpen}
      <div class="btnrow ds-row">
        <label class="btn subtle" title="Import W3C design tokens JSON">
          Import tokens…
          <input type="file" id="tokens-file" accept=".json,application/json" hidden onchange={pickTokensFile}>
        </label>
        <button type="button" class="btn subtle" data-ds="export-tokens" onclick={() => weft.exportTokens()}>Export tokens</button>
        <button type="button" class="btn subtle" data-ds="import-project" onclick={importFromProject}>Import from project…</button>
      </div>
      <button type="button" class="link-toggle" onclick={() => { rawCssOpen = !rawCssOpen; }}>
        {rawCssOpen ? "Hide raw CSS" : "Edit raw CSS"}
      </button>
      {#if rawCssOpen}
        {@const txt = WeftRootCss.toText(rootCss)}
        <textarea
          id="theme-root-css"
          class="code root-css"
          spellcheck="false"
          wrap="off"
          aria-label="Theme raw CSS"
          value={txt}
          onkeydown={(e) => {
            if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) {
              e.preventDefault();
              void applyRawCss(e.currentTarget as HTMLTextAreaElement);
            }
          }}
        ></textarea>
        <button type="button" class="btn subtle" data-action="apply-theme-css" style="width:100%" onclick={() => void applyRawCss(document.getElementById("theme-root-css") as HTMLTextAreaElement | null)}>Apply theme CSS <kbd>Ctrl+Enter</kbd></button>
      {/if}
    {/if}
  </section>
</div>

  {#if activeColor}
    <ColorPopover
      anchorEl={activeColor.el}
      color={activeColor.val}
      label={activeColor.key}
      onchange={(next) => {
        if (activeColor) {
          const key = activeColor.key;
          activeColor = { ...activeColor, val: next };
          void saveVar(key, next);
        }
      }}
      onclose={() => { activeColor = null; }}
    />
  {/if}

<style>
  .theme-dd-box {
    display: flex;
    flex-direction: column;
    gap: 5px;
    padding: 8px;
    margin-bottom: 6px;
    border-radius: 8px;
    background: var(--fill);
    border: 1px solid var(--line);
  }
  .theme-dd-top {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
  }
  .theme-dd-label {
    font-size: 11px;
    font-weight: 600;
    color: var(--text-2);
  }
  .theme-dd-link {
    border: 0;
    background: transparent;
    padding: 0 2px;
    font: inherit;
    font-size: 11px;
    color: var(--muted);
    cursor: pointer;
  }
  .theme-dd-link:hover {
    color: var(--ink);
  }
  .theme-dd-select {
    height: 26px;
    border-radius: 6px;
    background: var(--panel);
    border: 1px solid var(--line);
    padding: 0 6px;
  }
  .theme-dd-select select {
    width: 100%;
    font-size: 11.5px;
    color: var(--text);
  }
</style>
