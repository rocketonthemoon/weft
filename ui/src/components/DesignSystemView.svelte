<script lang="ts">
  // Workspace Design System (Design.md library) tab view (#design-system-view).
  // Opened from Home left pane ("Design System") or command palette; runs as its own closable tab in #tabbar.
  import { onMount, tick } from "svelte";
  import { api, toast, weft } from "../lib/bridge.svelte.ts";

  type DesignDocMeta = {
    id: string;
    name: string;
    slug: string;
    summary?: string;
    bytes: number;
    lines: number;
    createdAt: string;
    updatedAt: string;
  };

  type DesignDoc = DesignDocMeta & { content: string };

  const STARTER_TEMPLATE = `# Design System — Brand Name

> Visual identity, layout rules, and component patterns for websites built from this spec.

## Color Palette
- Background Primary: \`#0d0d0f\`
- Surface Elevated: \`#16161a\`
- Surface Muted: \`#1e1e23\`
- Hairline Border: \`rgba(255, 255, 255, 0.08)\`
- Text Primary: \`#f4f4f5\`
- Text Secondary: \`#a1a1aa\`
- Accent Interactive: \`#e4e4e7\`

## Typography
- Display / UI Font: \`Geist\`, sans-serif
- Monospace / Technical: \`Geist Mono\`, monospace
- Hero Headline: 56px, weight 600, tracking -0.03em, line-height 1.05
- Body Copy: 15px, weight 400, line-height 1.6

## Layout & Spacing
- Max Container Width: 1200px, generous vertical rhythm (96px section spacing)
- Border Radius: 12px cards, 8px buttons/inputs, 999px status pills
- Cards: 1px hairline border, flat matte fill (avoid heavy drop shadows or neon glows)

## Components & Taste Rules
- Top Nav: single-row sticky header (60px height), crisp wordmark + 3–4 links + 1 primary CTA
- Buttons: solid monochrome pill/rounded CTA with high contrast; secondary outline ghost
- Avoid generic gradient blobs, stacked borders-inside-borders, and cluttered badge walls
`;

  let docs = $state<DesignDocMeta[]>([]);
  let activeId = $state<string | null>(null);
  let savedDoc = $state<DesignDoc | null>(null);
  let draftName = $state("");
  let draftContent = $state("");
  let query = $state("");
  let viewMode = $state<"split" | "edit" | "preview">("split");
  let loadingList = $state(false);
  let saving = $state(false);
  let inFlightSave: Promise<boolean> | null = null;
  let openSeq = 0;
  let draggingFile = $state(false);
  let fileInput: HTMLInputElement | undefined = $state();
  let nameInput: HTMLInputElement | undefined = $state();

  const dirty = $derived(
    savedDoc !== null && (draftName.trim() !== savedDoc.name || draftContent !== savedDoc.content),
  );

  const filteredDocs = $derived.by(() => {
    const q = query.trim().toLowerCase();
    if (!q) return docs;
    return docs.filter(
      (d) =>
        d.name.toLowerCase().includes(q) ||
        d.slug.toLowerCase().includes(q) ||
        (d.summary || "").toLowerCase().includes(q),
    );
  });

  function updateSidebarCount(list: DesignDocMeta[]) {
    const el = document.getElementById("dash-dd-count");
    if (el) el.textContent = String(list.length);
  }

  async function refreshList(selectKey?: string) {
    loadingList = true;
    try {
      const list = (await api("GET", "/api/design-docs")) as DesignDocMeta[] | null;
      if (!Array.isArray(list)) return;
      docs = list;
      updateSidebarCount(list);

      if (selectKey) {
        const hit =
          list.find((d) => d.id === selectKey) ||
          list.find((d) => d.name.toLowerCase() === selectKey.toLowerCase());
        if (hit) {
          await openDoc(hit.id, true);
          return;
        }
      }
      if (activeId && list.some((d) => d.id === activeId)) {
        const meta = list.find((d) => d.id === activeId);
        if (!dirty && savedDoc && meta && meta.updatedAt !== savedDoc.updatedAt) {
          await openDoc(activeId, true);
        }
        return;
      }
      if (list.length > 0) {
        await openDoc(list[0].id, true);
      } else {
        activeId = null;
        savedDoc = null;
        draftName = "";
        draftContent = "";
      }
    } finally {
      loadingList = false;
    }
  }

  async function openDoc(id: string, force = false) {
    if (!force && activeId === id && savedDoc) return;
    if (!force && (dirty || inFlightSave) && savedDoc) {
      const saved = await saveCurrent(true);
      if (!saved) return;
    }
    const seq = ++openSeq;
    const doc = (await api("GET", `/api/design-docs/${encodeURIComponent(id)}`)) as DesignDoc | null;
    if (!doc || seq !== openSeq) return;
    activeId = doc.id;
    savedDoc = doc;
    draftName = doc.name;
    draftContent = doc.content;
  }

  async function createNew(presetName?: string, presetContent?: string) {
    if ((dirty || inFlightSave) && savedDoc) {
      const saved = await saveCurrent(true);
      if (!saved) return;
    }
    const created = (await api("POST", "/api/design-docs", {
      name: presetName || undefined,
      content: presetContent ?? STARTER_TEMPLATE,
    })) as DesignDoc | null;
    if (!created) return;
    openSeq++;
    activeId = created.id;
    savedDoc = created;
    draftName = created.name;
    draftContent = created.content;
    const { content: _c, ...metaOnly } = created;
    void _c;
    docs = [metaOnly, ...docs.filter((d) => d.id !== created.id)];
    updateSidebarCount(docs);
    toast(`Created "${created.name}" Design.md`);
    await tick();
    nameInput?.select();
  }

  async function saveCurrent(quiet = false): Promise<boolean> {
    if (inFlightSave) return inFlightSave;
    if (!activeId) return true;
    const cleanName = draftName.trim();
    if (!cleanName) {
      toast("Design.md name cannot be empty");
      return false;
    }
    const targetId = activeId;
    const sentName = cleanName;
    const sentContent = draftContent;
    saving = true;
    const run = (async () => {
      try {
        const updated = (await api("PUT", `/api/design-docs/${encodeURIComponent(targetId)}`, {
          name: sentName,
          content: sentContent,
        })) as DesignDoc | null;
        if (!updated) return false;
        const { content: _c, ...meta } = updated;
        void _c;
        const next = docs.map((d) => (d.id === updated.id ? meta : d));
        docs = next;
        updateSidebarCount(next);
        if (activeId === targetId) {
          savedDoc = updated;
          if (draftName.trim() === sentName) draftName = updated.name;
          if (draftContent === sentContent) draftContent = updated.content;
        }
        if (!quiet) toast(`Saved "${updated.name}"`);
        return true;
      } finally {
        saving = false;
        inFlightSave = null;
      }
    })();
    inFlightSave = run;
    return run;
  }

  async function deleteCurrent() {
    if (!savedDoc) return;
    const target = savedDoc;
    const ok = await weft.confirm(`Delete "${target.name}" Design.md?`, {
      title: "Delete Design.md?",
      okText: "Delete",
      danger: true,
    });
    if (!ok) return;
    const res = await api("DELETE", `/api/design-docs/${encodeURIComponent(target.id)}`);
    if (!res) return;
    toast(`Deleted "${target.name}"`);
    activeId = null;
    savedDoc = null;
    draftName = "";
    draftContent = "";
    await refreshList();
  }

  function applyStarterTemplate() {
    if (!activeId) {
      void createNew("Brand Guidelines", STARTER_TEMPLATE);
      return;
    }
    if (draftContent.trim() && !dirty) {
      draftContent = `${draftContent.trimEnd()}\n\n${STARTER_TEMPLATE}`;
    } else if (!draftContent.trim()) {
      draftContent = STARTER_TEMPLATE;
    } else {
      draftContent = STARTER_TEMPLATE;
    }
  }

  async function copyAgentPrompt() {
    if (!savedDoc) return;
    const name = draftName.trim() || savedDoc.name;
    const prompt = `Read our "${name}" Design.md using design_docs({ action: "get", name: ${JSON.stringify(name)} }) and design a website strictly following its palette, typography, spacing, and component rules.`;
    try {
      await navigator.clipboard?.writeText(prompt);
      toast(`Copied agent prompt for "${name}"`);
    } catch {
      toast("Clipboard unavailable");
    }
  }

  function downloadCurrent() {
    if (!savedDoc) return;
    const slug = (savedDoc.slug || "design").replace(/[^a-z0-9-]+/gi, "-");
    const blob = new Blob([draftContent], { type: "text/markdown;charset=utf-8" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = `${slug}.Design.md`;
    a.click();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  }

  async function importMarkdownFiles(files: FileList | File[] | null | undefined) {
    if (!files || !files.length) return;
    for (const f of [...files]) {
      if (f.size > 512 * 1024) {
        toast(`"${f.name}" exceeds 512 KB limit`);
        continue;
      }
      const text = await f.text();
      const baseName = f.name
        .replace(/\.(design\.md|markdown|md|txt)$/i, "")
        .replace(/[_-]+/g, " ")
        .trim() || "Imported Design";
      const created = (await api("POST", "/api/design-docs", {
        name: baseName,
        content: text,
      })) as DesignDoc | null;
      if (created) {
        activeId = created.id;
        savedDoc = created;
        draftName = created.name;
        draftContent = created.content;
        toast(`Imported "${created.name}"`);
      }
    }
    await refreshList(activeId || undefined);
  }

  function onTextareaKeydown(e: KeyboardEvent) {
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "s") {
      e.preventDefault();
      void saveCurrent();
      return;
    }
    if (e.key === "Tab") {
      e.preventDefault();
      const ta = e.currentTarget as HTMLTextAreaElement;
      const start = ta.selectionStart;
      const end = ta.selectionEnd;
      draftContent = `${draftContent.slice(0, start)}  ${draftContent.slice(end)}`;
      void tick().then(() => {
        ta.selectionStart = ta.selectionEnd = start + 2;
      });
    }
  }

  function onViewKeydown(e: KeyboardEvent) {
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "s") {
      e.preventDefault();
      void saveCurrent();
    }
  }

  type InlinePart =
    | { kind: "text"; value: string }
    | { kind: "bold"; value: string }
    | { kind: "italic"; value: string }
    | { kind: "code"; value: string; hex?: string };

  type MdBlock =
    | { kind: "h"; level: 1 | 2 | 3 | 4; inlines: InlinePart[] }
    | { kind: "p"; inlines: InlinePart[] }
    | { kind: "blockquote"; inlines: InlinePart[] }
    | { kind: "ul"; items: InlinePart[][] }
    | { kind: "pre"; value: string }
    | { kind: "hr" };

  function parseInlines(raw: string): InlinePart[] {
    const parts: InlinePart[] = [];
    const re = /(`[^`]+`|\*\*[^*]+\*\*|\*[^*]+\*)/g;
    let last = 0;
    for (const m of raw.matchAll(re)) {
      const idx = m.index ?? 0;
      if (idx > last) parts.push({ kind: "text", value: raw.slice(last, idx) });
      const tok = m[0];
      if (tok.startsWith("`")) {
        const inner = tok.slice(1, -1);
        const hex = /^#(?:[0-9a-f]{3}|[0-9a-f]{6}|[0-9a-f]{8})$/i.test(inner.trim()) ? inner.trim() : undefined;
        parts.push({ kind: "code", value: inner, hex });
      } else if (tok.startsWith("**")) {
        parts.push({ kind: "bold", value: tok.slice(2, -2) });
      } else {
        parts.push({ kind: "italic", value: tok.slice(1, -1) });
      }
      last = idx + tok.length;
    }
    if (last < raw.length) parts.push({ kind: "text", value: raw.slice(last) });
    return parts;
  }

  function parseMarkdown(md: string): MdBlock[] {
    const lines = md.replace(/\r\n?/g, "\n").split("\n");
    const blocks: MdBlock[] = [];
    let listItems: InlinePart[][] | null = null;
    let inCode = false;
    let codeBuf: string[] = [];

    const flushList = () => {
      if (listItems) {
        blocks.push({ kind: "ul", items: listItems });
        listItems = null;
      }
    };

    for (const line of lines) {
      if (line.trimStart().startsWith("```")) {
        flushList();
        if (!inCode) {
          inCode = true;
          codeBuf = [];
        } else {
          blocks.push({ kind: "pre", value: codeBuf.join("\n") });
          inCode = false;
          codeBuf = [];
        }
        continue;
      }
      if (inCode) {
        codeBuf.push(line);
        continue;
      }
      const trimmed = line.trim();
      if (!trimmed) {
        flushList();
        continue;
      }
      if (/^---+$/.test(trimmed)) {
        flushList();
        blocks.push({ kind: "hr" });
        continue;
      }
      const h = trimmed.match(/^(#{1,4})\s+(.*)$/);
      if (h) {
        flushList();
        blocks.push({ kind: "h", level: h[1].length as 1 | 2 | 3 | 4, inlines: parseInlines(h[2]) });
        continue;
      }
      if (trimmed.startsWith("> ")) {
        flushList();
        blocks.push({ kind: "blockquote", inlines: parseInlines(trimmed.slice(2)) });
        continue;
      }
      const li = trimmed.match(/^[-*]\s+(.*)$/);
      if (li) {
        if (!listItems) listItems = [];
        listItems.push(parseInlines(li[1]));
        continue;
      }
      flushList();
      blocks.push({ kind: "p", inlines: parseInlines(trimmed) });
    }
    if (inCode) blocks.push({ kind: "pre", value: codeBuf.join("\n") });
    flushList();
    return blocks;
  }

  const previewBlocks = $derived(parseMarkdown(draftContent));

  onMount(() => {
    void refreshList();
    const onOpen = (ev: Event) => {
      const detail = (ev as CustomEvent<{ docKey?: string }>).detail;
      void refreshList(detail?.docKey || undefined);
    };
    const onSSE = () => {
      void refreshList();
    };
    window.weft?.events?.addEventListener("design-system-open", onOpen);
    window.weft?.events?.addEventListener("design-docs", onSSE);
    return () => {
      window.weft?.events?.removeEventListener("design-system-open", onOpen);
      window.weft?.events?.removeEventListener("design-docs", onSSE);
    };
  });
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<section
  class="dd-shell"
  aria-label="Design System Library"
  onkeydown={onViewKeydown}
  ondragover={(e) => { e.preventDefault(); draggingFile = true; }}
  ondragleave={() => { draggingFile = false; }}
  ondrop={(e) => {
    e.preventDefault();
    draggingFile = false;
    void importMarkdownFiles(e.dataTransfer?.files);
  }}
>
  <aside class="dd-side">
    <div class="dd-side-top">
      <div class="dd-side-title">
        <strong>Design.md</strong>
        <span class="dd-pill">{docs.length}</span>
      </div>
      <div class="dd-side-btns">
        <button
          type="button"
          class="dd-ic-btn"
          id="dd-import-btn"
          title="Import .md file"
          aria-label="Import Design.md file"
          onclick={() => fileInput?.click()}
        >
          <svg width="14" height="14" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M8 10V3M5 5.5L8 2.5l3 3M3 11.5v1.25A1.25 1.25 0 004.25 14h7.5A1.25 1.25 0 0013 12.75V11.5" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" stroke-linejoin="round"/></svg>
        </button>
        <button
          type="button"
          class="btn primary dd-new-btn"
          id="dd-new-btn"
          onclick={() => void createNew()}
        >
          <svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M8 3v10M3 8h10" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"/></svg>
          <span>New</span>
        </button>
      </div>
      <input
        bind:this={fileInput}
        type="file"
        accept=".md,.markdown,.txt,text/markdown,text/plain"
        multiple
        hidden
        onchange={(e) => {
          const inp = e.currentTarget as HTMLInputElement;
          void importMarkdownFiles(inp.files);
          inp.value = "";
        }}
      />
    </div>

    <label class="fld dd-search">
      <svg width="13" height="13" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" aria-hidden="true"><circle cx="7" cy="7" r="4.5"/><path d="M10.5 10.5L14 14" stroke-linecap="round"/></svg>
      <input bind:value={query} placeholder="Filter Design.md files…" autocomplete="off" />
    </label>

    <div class="dd-list" role="listbox" aria-label="Stored Design.md files">
      {#if loadingList && docs.length === 0}
        <div class="dd-list-empty">Loading…</div>
      {:else if filteredDocs.length === 0}
        <div class="dd-list-empty">
          {docs.length === 0 ? "No Design.md files yet" : "No matching files"}
        </div>
      {:else}
        {#each filteredDocs as doc (doc.id)}
          <button
            type="button"
            class="dd-item"
            class:on={doc.id === activeId}
            role="option"
            aria-selected={doc.id === activeId}
            onclick={() => void openDoc(doc.id)}
          >
            <div class="dd-item-row">
              <span class="dd-item-name">{doc.name}</span>
              <span class="dd-item-ext">Design.md</span>
            </div>
            {#if doc.summary}
              <p class="dd-item-sum">{doc.summary}</p>
            {/if}
            <div class="dd-item-meta">
              <span>{doc.lines} lines</span>
              <span>·</span>
              <span>{weft.ago(doc.updatedAt)}</span>
            </div>
          </button>
        {/each}
      {/if}
    </div>

    <div class="dd-agent-tip">
      <strong>Agent-ready specs</strong>
      <p>Ask any connected agent: <code>"Design a website using &lt;name&gt; Design.md"</code> — it reads it directly via MCP (<code>design_docs</code>).</p>
    </div>
  </aside>

  <main class="dd-main" class:drag={draggingFile}>
    {#if savedDoc}
      <header class="dd-head">
        <div class="dd-title-wrap">
          <input
            bind:this={nameInput}
            bind:value={draftName}
            class="dd-name-input"
            id="dd-name-input"
            aria-label="Design.md name"
            placeholder="Design system name"
            onkeydown={(e) => { if (e.key === "Enter") { e.preventDefault(); void saveCurrent(); } }}
            onblur={() => { if (draftName.trim() && draftName.trim() !== savedDoc?.name) void saveCurrent(true); }}
          />
          <span class="dd-filename-pill">{savedDoc.slug}.Design.md</span>
          {#if dirty}
            <span class="dd-dirty-pill">Unsaved</span>
          {/if}
        </div>

        <div class="dd-head-actions">
          <div class="seg dd-mode-seg" role="group" aria-label="Editor view">
            {#each [["edit", "Edit"], ["split", "Split"], ["preview", "Preview"]] as const as [mode, label] (mode)}
              <button type="button" class:on={viewMode === mode} onclick={() => { viewMode = mode; }}>{label}</button>
            {/each}
          </div>

          <button type="button" class="btn dd-btn" id="dd-template-btn" title="Insert structured Design.md sections" onclick={applyStarterTemplate}>Template</button>
          <button type="button" class="btn dd-btn" id="dd-copy-prompt-btn" title="Copy prompt for agents" onclick={() => void copyAgentPrompt()}>Copy prompt</button>
          <button type="button" class="btn dd-btn" id="dd-download-btn" title="Download .Design.md" onclick={downloadCurrent}>Download</button>
          <button type="button" class="btn primary dd-save-btn" id="dd-save-btn" disabled={!dirty || saving} onclick={() => void saveCurrent()}>
            {saving ? "Saving…" : dirty ? "Save" : "Saved"}
          </button>
          <button type="button" class="dd-ic-btn dd-del-btn" id="dd-delete-btn" title="Delete Design.md" aria-label="Delete Design.md" onclick={() => void deleteCurrent()}>
            <svg width="14" height="14" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M3 4.5h10M6 4.5V3h4v1.5M5 4.5v8.25a.75.75 0 00.75.75h4.5a.75.75 0 00.75-.75V4.5" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" stroke-linejoin="round"/></svg>
          </button>
        </div>
      </header>

      <div class="dd-workspace" class:split={viewMode === "split"} class:single={viewMode !== "split"}>
        {#if viewMode === "edit" || viewMode === "split"}
          <div class="dd-editor-pane">
            <textarea
              class="dd-textarea"
              id="dd-content-input"
              aria-label="Design.md markdown content"
              placeholder="# Brand Design.md&#10;&#10;Describe colors, typography, spacing, components, and rules agents should follow..."
              bind:value={draftContent}
              onkeydown={onTextareaKeydown}
            ></textarea>
          </div>
        {/if}
        {#if viewMode === "preview" || viewMode === "split"}
          <div class="dd-preview-pane">
            {#snippet inlineRun(parts: InlinePart[])}
              {#each parts as p, pi (pi)}
                {#if p.kind === "code"}
                  <code>{#if p.hex}<span class="dd-swatch" style:background={p.hex}></span>{/if}{p.value}</code>
                {:else if p.kind === "bold"}
                  <strong>{p.value}</strong>
                {:else if p.kind === "italic"}
                  <em>{p.value}</em>
                {:else}
                  {p.value}
                {/if}
              {/each}
            {/snippet}
            <article class="dd-md-preview">
              {#each previewBlocks as blk, bi (bi)}
                {#if blk.kind === "h"}
                  {#if blk.level === 1}
                    <h1>{@render inlineRun(blk.inlines)}</h1>
                  {:else if blk.level === 2}
                    <h2>{@render inlineRun(blk.inlines)}</h2>
                  {:else if blk.level === 3}
                    <h3>{@render inlineRun(blk.inlines)}</h3>
                  {:else}
                    <h4>{@render inlineRun(blk.inlines)}</h4>
                  {/if}
                {:else if blk.kind === "blockquote"}
                  <blockquote>{@render inlineRun(blk.inlines)}</blockquote>
                {:else if blk.kind === "ul"}
                  <ul>
                    {#each blk.items as item, ii (ii)}
                      <li>{@render inlineRun(item)}</li>
                    {/each}
                  </ul>
                {:else if blk.kind === "pre"}
                  <pre><code>{blk.value}</code></pre>
                {:else if blk.kind === "hr"}
                  <hr />
                {:else}
                  <p>{@render inlineRun(blk.inlines)}</p>
                {/if}
              {/each}
            </article>
          </div>
        {/if}
      </div>
    {:else}
      <div class="dd-empty-state">
        <div class="dd-empty-card">
          <div class="dd-empty-icon">
            <svg width="20" height="20" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M3.25 2.75h6.25l3.25 3.25v7.25a1 1 0 01-1 1h-8.5a1 1 0 01-1-1v-9.5a1 1 0 011-1z" stroke="currentColor" stroke-width="1.25" stroke-linejoin="round"/><path d="M9.25 2.75V6h3.25M5.25 8.5h5.5M5.25 11h3.75" stroke="currentColor" stroke-width="1.2" stroke-linecap="round"/></svg>
          </div>
          <h2>Store your Design.md specifications</h2>
          <p>Create named Markdown design systems for your brands or projects. Any agent connected to Weft can read them automatically and build websites matching your exact tokens and rules.</p>
          <div class="dd-empty-actions">
            <button type="button" class="btn primary" id="dd-empty-new-btn" onclick={() => void createNew("Brand Guidelines", STARTER_TEMPLATE)}>Create Design.md</button>
            <button type="button" class="btn" onclick={() => fileInput?.click()}>Import .md file</button>
          </div>
        </div>
      </div>
    {/if}
  </main>
</section>

<style>
  .dd-shell {
    display: flex;
    width: 100%;
    height: 100%;
    background: var(--panel);
    color: var(--text);
  }
  .dd-side {
    width: 268px;
    flex-shrink: 0;
    height: 100%;
    background: var(--surface-2);
    border-right: 1px solid var(--line);
    display: flex;
    flex-direction: column;
    padding: 12px 10px;
    gap: 10px;
  }
  .dd-side-top {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    padding: 0 2px;
  }
  .dd-side-title {
    display: flex;
    align-items: center;
    gap: 7px;
    font-size: 13px;
    color: var(--ink);
  }
  .dd-pill {
    font-size: 11px;
    font-weight: 500;
    color: var(--text-3);
    background: var(--fill);
    border: 1px solid var(--line);
    border-radius: 999px;
    padding: 1px 7px;
  }
  .dd-side-btns {
    display: flex;
    align-items: center;
    gap: 5px;
  }
  .dd-new-btn {
    height: 28px;
    padding: 0 10px;
    font-size: 12px;
    border-radius: 7px;
  }
  .dd-ic-btn {
    width: 28px;
    height: 28px;
    display: grid;
    place-items: center;
    border-radius: 7px;
    border: 1px solid var(--line);
    background: transparent;
    color: var(--text-2);
    cursor: pointer;
  }
  .dd-ic-btn:hover {
    background: var(--fill-2);
    color: var(--ink);
  }
  .dd-del-btn:hover {
    color: var(--danger);
    border-color: rgba(248, 113, 113, 0.35);
  }
  .dd-search {
    height: 30px;
    background: var(--panel);
    border: 1px solid var(--line);
    border-radius: 8px;
    padding: 0 8px;
    color: var(--muted);
  }
  .dd-search input {
    font-size: 12px;
  }
  .dd-list {
    flex: 1;
    min-height: 0;
    overflow: auto;
    display: flex;
    flex-direction: column;
    gap: 4px;
  }
  .dd-list-empty {
    padding: 20px 10px;
    font-size: 12px;
    color: var(--muted);
    text-align: center;
  }
  .dd-item {
    display: flex;
    flex-direction: column;
    gap: 4px;
    padding: 9px 10px;
    border-radius: 8px;
    border: 1px solid transparent;
    background: transparent;
    color: var(--text-2);
    text-align: left;
    cursor: pointer;
    width: 100%;
  }
  .dd-item:hover {
    background: var(--fill);
    color: var(--ink);
  }
  .dd-item.on {
    background: var(--panel);
    border-color: var(--line-2);
    color: var(--ink);
  }
  .dd-item-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
  }
  .dd-item-name {
    font-size: 13px;
    font-weight: 500;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .dd-item-ext {
    font-family: var(--font-mono);
    font-size: 10px;
    color: var(--muted);
    flex-shrink: 0;
  }
  .dd-item-sum {
    margin: 0;
    font-size: 11px;
    line-height: 1.4;
    color: var(--text-3);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .dd-item-meta {
    display: flex;
    align-items: center;
    gap: 5px;
    font-size: 11px;
    color: var(--muted);
  }
  .dd-agent-tip {
    padding: 10px 11px;
    border-radius: 9px;
    background: var(--fill);
    border: 1px solid var(--line);
    font-size: 11px;
    line-height: 1.45;
    color: var(--text-3);
  }
  .dd-agent-tip strong {
    display: block;
    font-size: 11px;
    font-weight: 600;
    color: var(--text-2);
    margin-bottom: 3px;
  }
  .dd-agent-tip p {
    margin: 0;
  }
  .dd-agent-tip code {
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--text-2);
  }

  .dd-main {
    flex: 1;
    min-width: 0;
    height: 100%;
    display: flex;
    flex-direction: column;
    background: var(--panel);
  }
  .dd-main.drag {
    outline: 1.5px dashed var(--line-3);
    outline-offset: -8px;
  }
  .dd-head {
    height: 52px;
    padding: 0 18px;
    border-bottom: 1px solid var(--line);
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    flex-shrink: 0;
  }
  .dd-title-wrap {
    display: flex;
    align-items: center;
    gap: 8px;
    min-width: 0;
    flex: 1;
  }
  .dd-name-input {
    height: 30px;
    min-width: 140px;
    max-width: 280px;
    padding: 0 8px;
    border-radius: 7px;
    border: 1px solid transparent;
    background: transparent;
    color: var(--ink);
    font-family: var(--font-sans);
    font-size: 14px;
    font-weight: 600;
  }
  .dd-name-input:hover {
    border-color: var(--line);
    background: var(--fill);
  }
  .dd-name-input:focus {
    outline: none;
    border-color: var(--line-3);
    background: var(--surface-2);
  }
  .dd-filename-pill {
    font-family: var(--font-mono);
    font-size: 11px;
    color: var(--muted);
    padding: 2px 7px;
    border-radius: 6px;
    background: var(--fill);
    border: 1px solid var(--line);
    white-space: nowrap;
  }
  .dd-dirty-pill {
    font-size: 11px;
    font-weight: 500;
    color: var(--ink);
    background: var(--fill-2);
    border: 1px solid var(--line-2);
    border-radius: 999px;
    padding: 2px 8px;
  }
  .dd-head-actions {
    display: flex;
    align-items: center;
    gap: 6px;
    flex-shrink: 0;
  }
  .dd-mode-seg {
    height: 28px;
    width: auto;
    padding: 2px;
  }
  .dd-mode-seg button {
    height: 24px;
    padding: 0 10px;
    font-size: 12px;
  }
  .dd-btn,
  .dd-save-btn {
    height: 28px;
    padding: 0 11px;
    border-radius: 7px;
    font-size: 12px;
  }
  .dd-save-btn:disabled {
    opacity: 0.45;
    cursor: default;
  }

  .dd-workspace {
    flex: 1;
    min-height: 0;
    display: grid;
  }
  .dd-workspace.split {
    grid-template-columns: 1fr 1fr;
  }
  .dd-workspace.single {
    grid-template-columns: 1fr;
  }
  .dd-editor-pane {
    height: 100%;
    min-height: 0;
    border-right: 1px solid var(--line);
    background: var(--stage);
  }
  .dd-workspace.single .dd-editor-pane {
    border-right: 0;
  }
  .dd-textarea {
    width: 100%;
    height: 100%;
    resize: none;
    border: 0;
    background: transparent;
    color: var(--text);
    padding: 22px 26px;
    font-family: var(--font-mono);
    font-size: 13px;
    line-height: 1.65;
    tab-size: 2;
  }
  .dd-textarea:focus {
    outline: none;
  }
  .dd-textarea::placeholder {
    color: var(--faint);
  }

  .dd-preview-pane {
    height: 100%;
    min-height: 0;
    overflow: auto;
    background: var(--panel);
    padding: 24px 30px 48px;
  }
  .dd-md-preview {
    max-width: 720px;
    margin: 0 auto;
    font-size: 13.5px;
    line-height: 1.65;
    color: var(--text-2);
  }
  .dd-md-preview :global(h1) {
    font-size: 21px;
    font-weight: 600;
    color: var(--ink);
    margin: 0 0 12px;
    letter-spacing: -0.02em;
  }
  .dd-md-preview :global(h2) {
    font-size: 14px;
    font-weight: 600;
    color: var(--ink);
    margin: 22px 0 8px;
    padding-bottom: 5px;
    border-bottom: 1px solid var(--line);
  }
  .dd-md-preview :global(h3),
  .dd-md-preview :global(h4) {
    font-size: 13px;
    font-weight: 600;
    color: var(--ink);
    margin: 16px 0 6px;
  }
  .dd-md-preview :global(p) {
    margin: 0 0 10px;
  }
  .dd-md-preview :global(ul) {
    margin: 0 0 12px;
    padding-left: 18px;
  }
  .dd-md-preview :global(li) {
    margin: 4px 0;
  }
  .dd-md-preview :global(blockquote) {
    margin: 10px 0 14px;
    padding: 6px 12px;
    border-left: 2px solid var(--line-3);
    color: var(--text-3);
  }
  .dd-md-preview :global(code) {
    font-family: var(--font-mono);
    font-size: 12px;
    padding: 1px 5px;
    border-radius: 5px;
    background: var(--fill);
    border: 1px solid var(--line);
    color: var(--ink);
    display: inline-flex;
    align-items: center;
    gap: 5px;
  }
  .dd-md-preview :global(pre) {
    margin: 12px 0;
    padding: 12px 14px;
    border-radius: 8px;
    background: var(--surface-2);
    border: 1px solid var(--line);
    overflow: auto;
  }
  .dd-md-preview :global(pre code) {
    border: 0;
    background: transparent;
    padding: 0;
    display: block;
  }
  .dd-md-preview :global(.dd-swatch) {
    display: inline-block;
    width: 9px;
    height: 9px;
    border-radius: 2px;
    border: 1px solid rgba(255, 255, 255, 0.25);
    flex-shrink: 0;
  }
  .dd-md-preview :global(hr) {
    border: 0;
    border-top: 1px solid var(--line);
    margin: 18px 0;
  }

  .dd-empty-state {
    flex: 1;
    display: grid;
    place-items: center;
    padding: 32px;
    background: var(--surface-2);
  }
  .dd-empty-card {
    max-width: 420px;
    padding: 28px;
    border-radius: 12px;
    background: var(--panel);
    border: 1px solid var(--line);
    display: flex;
    flex-direction: column;
    align-items: center;
    text-align: center;
    gap: 10px;
  }
  .dd-empty-icon {
    width: 38px;
    height: 38px;
    border-radius: 9px;
    background: var(--fill);
    border: 1px solid var(--line);
    display: grid;
    place-items: center;
    color: var(--ink);
    margin-bottom: 2px;
  }
  .dd-empty-card h2 {
    margin: 0;
    font-size: 15px;
    font-weight: 600;
    color: var(--ink);
  }
  .dd-empty-card p {
    margin: 0;
    font-size: 12.5px;
    line-height: 1.55;
    color: var(--text-3);
  }
  .dd-empty-actions {
    display: flex;
    align-items: center;
    gap: 8px;
    margin-top: 6px;
  }
  .dd-empty-actions .btn {
    height: 32px;
    padding: 0 13px;
    border-radius: 8px;
    font-size: 12.5px;
  }
</style>
