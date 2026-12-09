<script lang="ts">
  // Left Sidebar -> Theme tab: always-accessible visual Design Token Manager promoted out of PagePanel.
  // Organizes :root variables into Colors, Typography, Radii, and Spacing, lists shared Classes, and supports
  // inline editing, SV ColorPopover editing, + add token creation, W3C tokens.json import/export, and raw CSS.
  import { weft } from "../lib/bridge.svelte.ts";
  import { isColorValue } from "../lib/cssfx.ts";
  import { isFontFamilyToken, isFontWeightToken } from "../lib/typography.ts";
  import { WeftRootCss } from "../lib/root-css.ts";
  import ColorPopover from "./inspector/ColorPopover.svelte";
  import type { RootCss } from "../lib/types.ts";

  type TokenGroup = "colors" | "typography" | "radii" | "spacing";

  let rootCss = $state<RootCss>({ vars: {}, rules: [] });
  let definedClasses = $state<string[]>([]);
  let rawCssOpen = $state(false);
  let addingGroup = $state<TokenGroup | null>(null);
  let newName = $state("");
  let newVal = $state("");
  let activeColor = $state<{ key: string; val: string; el: HTMLElement } | null>(null);

  function refresh() {
    const m = weft.inspectorModel();
    if (m && "rootCss" in m && m.rootCss) {
      rootCss = m.rootCss;
      definedClasses = m.definedClasses || [];
    } else {
      const ctx = weft.projectColors();
      rootCss = { vars: ctx.rootVars || {}, rules: [] };
      definedClasses = [];
    }
  }

  refresh();
  weft.events.addEventListener("root-vars", refresh);
  weft.events.addEventListener("inspector", refresh);
  weft.events.addEventListener("projects", refresh);

  const classifyToken = (k: string, v: string): TokenGroup => {
    if (isColorValue(v, weft.h.resolveVars)) return "colors";
    const kl = k.toLowerCase();
    if (/^--(font|type|text|weight|leading|tracking|line-height|letter)/.test(kl) || isFontFamilyToken(k, v, weft.h.resolveVars) || isFontWeightToken(k, v, weft.h.resolveVars)) {
      return "typography";
    }
    if (/^--(radius|radii|round)/.test(kl)) return "radii";
    return "spacing";
  };

  const grouped = $derived.by(() => {
    const groups: Record<TokenGroup, [string, string][]> = {
      colors: [],
      typography: [],
      radii: [],
      spacing: [],
    };
    for (const [k, v] of Object.entries(rootCss.vars || {})) {
      groups[classifyToken(k, v)].push([k, v]);
    }
    return groups;
  });

  const GROUP_META: { id: TokenGroup; title: string; placeholderName: string; defaultVal: string }[] = [
    { id: "colors", title: "Colors", placeholderName: "--accent", defaultVal: "#3b82f6" },
    { id: "typography", title: "Typography", placeholderName: "--font-display", defaultVal: "'Inter', sans-serif" },
    { id: "radii", title: "Radii", placeholderName: "--radius-md", defaultVal: "12px" },
    { id: "spacing", title: "Spacing", placeholderName: "--space-4", defaultVal: "16px" },
  ];

  async function saveVar(name: string, val: string | null) {
    await weft.api("PATCH", "/api/root-css", { vars: { [name]: val } });
  }

  async function deleteClass(cls: string) {
    await weft.api("PATCH", "/api/root-css", { classes: { [cls]: null } });
  }

  function startAdd(g: TokenGroup) {
    if (addingGroup === g) { addingGroup = null; return; }
    const meta = GROUP_META.find((m) => m.id === g)!;
    addingGroup = g;
    newName = meta.placeholderName;
    newVal = meta.defaultVal;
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
    const res = await weft.api("PATCH", "/api/root-css", { css: textarea.value });
    if (res) weft.toast("Updated Theme CSS");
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
  {#each GROUP_META as grp (grp.id)}
    {@const items = grouped[grp.id]}
    <section class="theme-sec" data-theme-group={grp.id}>
      <header class="theme-sec-h">
        <span class="theme-sec-title">{grp.title}</span>
        {#if items.length}<span class="theme-sec-n">{items.length}</span>{/if}
        <button
          type="button"
          class="icon-btn"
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
        <div class="theme-empty">None yet</div>
      {/if}
    </section>
  {/each}

  <section class="theme-sec" data-theme-group="classes">
    <header class="theme-sec-h">
      <span class="theme-sec-title">Classes</span>
      {#if definedClasses.length}<span class="theme-sec-n">{definedClasses.length}</span>{/if}
    </header>
    {#if definedClasses.length}
      <div class="theme-classes">
        {#each definedClasses as c (c)}
          <span class="class-chip">
            .{c}
            <button type="button" title={`Remove .${c}`} aria-label={`Remove .${c}`} onclick={() => void deleteClass(c)}>×</button>
          </span>
        {/each}
      </div>
    {:else}
      <div class="theme-empty">Select a layer and use Shared classes + to extract one.</div>
    {/if}
  </section>

  <section class="theme-sec theme-io">
    <div class="btnrow ds-row">
      <label class="btn subtle" title="Import W3C design tokens JSON">
        Import tokens…
        <input type="file" accept=".json,application/json" hidden onchange={pickTokensFile}>
      </label>
      <button type="button" class="btn subtle" onclick={() => weft.exportTokens()}>Export tokens</button>
      <button type="button" class="btn subtle" data-ds="import-project" onclick={importFromProject}>Import from project…</button>
    </div>
    <button type="button" class="link-toggle" onclick={() => { rawCssOpen = !rawCssOpen; }}>
      {rawCssOpen ? "Hide raw CSS" : "Edit raw CSS"}
      <svg width="10" height="10" viewBox="0 0 12 12" fill="none" style="transform:rotate({rawCssOpen ? 180 : 0}deg)"><path d="M3.5 4.75L6 7.25l2.5-2.5" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" /></svg>
    </button>
    {#if rawCssOpen}
      {@const txt = WeftRootCss.toText(rootCss)}
      <textarea id="theme-root-css" class="code root-css" spellcheck="false" wrap="off" aria-label="Theme raw CSS" value={txt}></textarea>
      <button type="button" class="btn subtle" style="width:100%" onclick={() => void applyRawCss(document.getElementById("theme-root-css") as HTMLTextAreaElement | null)}>Apply theme CSS</button>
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
