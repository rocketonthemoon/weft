<script lang="ts">
  // Settings (#settings-modal): your name, MCP integrations (agent access, client setup, connected agents) and,
  // in the desktop app, the workspace folder. Opened from the dashboard's profile row, the project menu, Ctrl+,
  // and the app menu.
  import { flushSync } from "svelte";
  import { weft, api } from "../../lib/bridge.svelte.ts";
  import { MAX_NAME, setUserName, userInitials, userName } from "../../lib/profile.ts";

  type Section = "profile" | "mcp" | "workspace";
  type Agent = { id: string; name: string; color: string; seenAt?: number };
  type McpStatus = { enabled: boolean; url: string; agents: Agent[] };

  let ds = $state.raw(weft.desktopState());
  let section = $state<Section>("profile");
  let wasOpen = false;

  // Profile
  let name = $state(userName());
  let initials = $state(userInitials());

  // MCP
  let mcp = $state<McpStatus | null>(null);
  let mcpBusy = $state(false);
  let client = $state("claude");
  let poll: ReturnType<typeof setInterval> | undefined;

  // Workspace (desktop)
  let defaultDir = $state("");
  let autoOpenDefault = $state(false);
  let savingWs = $state(false);

  const open = $derived(ds.settingsOpen);
  const active = $derived(Boolean(ds.settingsOpen && ds.settingsActive));
  const desktop = $derived(ds.desktop);

  const sync = () => {
    ds = weft.desktopState();
    origin = weft.publicOrigin();
    const isShowing = Boolean(ds.settingsOpen && ds.settingsActive);
    if (isShowing && !wasOpen) {
      name = userName();
      defaultDir = ds.settings?.defaultWorkspaceDir || "";
      autoOpenDefault = Boolean(ds.settings?.autoOpenDefault);
      void loadMcp();
      clearInterval(poll);
      poll = setInterval(loadMcp, 5000);
    } else if (!isShowing && wasOpen) {
      clearInterval(poll);
    } else if (isShowing && !savingWs) {
      defaultDir = ds.settings?.defaultWorkspaceDir || defaultDir;
      autoOpenDefault = Boolean(ds.settings?.autoOpenDefault);
    }
    section = ds.settingsSection;
    wasOpen = isShowing;
    flushSync();
  };
  weft.events.addEventListener("desktop-state", sync);
  weft.events.addEventListener("profile", () => { initials = userInitials(); });
  weft.events.addEventListener("runtime-url", () => { origin = weft.publicOrigin(); });

  const close = () => weft.openSettings(false);
  const go = (s: Section) => weft.openSettings(true, s);

  // ---- Profile ----
  function saveName() {
    if (name.replace(/\s+/g, " ").trim() === userName()) return;
    setUserName(name);
    name = userName();
    weft.toast(name ? `Name saved · ${name}` : "Name cleared");
  }

  // ---- MCP ----
  let origin = $state(weft.publicOrigin());
  const mcpUrl = $derived(`${origin}/mcp`);

  async function loadMcp() {
    try {
      const res = await fetch("/api/mcp", { headers: { accept: "application/json" } });
      if (res.ok) mcp = await res.json();
    } catch {
      // Offline: keep what we had.
    }
  }

  async function setEnabled(enabled: boolean) {
    if (mcpBusy) return;
    mcpBusy = true;
    try {
      const res = await api("PATCH", "/api/mcp", { enabled });
      if (res) {
        mcp = res;
        weft.toast(enabled ? "Agent access turned on" : "Agent access turned off · agents can't read or edit designs");
        weft.events.dispatchEvent(new Event("mcp-access"));
      }
    } finally {
      mcpBusy = false;
    }
  }

  async function forget(agent: Agent) {
    const res = await api("DELETE", `/api/mcp/agents/${encodeURIComponent(agent.id)}`);
    if (res) { mcp = res; weft.toast(`Disconnected ${agent.name}`); }
  }

  const clients = $derived([
    { id: "claude", label: "Claude Code", kind: "Run this in a terminal.", text: `claude mcp add --transport http weft ${mcpUrl}` },
    { id: "cursor", label: "Cursor", kind: "Add this to ~/.cursor/mcp.json.", text: JSON.stringify({ mcpServers: { weft: { url: mcpUrl } } }, null, 2) },
    { id: "vscode", label: "VS Code", kind: "Add this to .vscode/mcp.json in your project.", text: JSON.stringify({ servers: { weft: { type: "http", url: mcpUrl } } }, null, 2) },
    { id: "other", label: "Other", kind: "For any client that connects to MCP servers over HTTP.", text: JSON.stringify({ mcpServers: { weft: { type: "http", url: mcpUrl } } }, null, 2) },
  ]);
  const current = $derived(clients.find((c) => c.id === client) ?? clients[0]);

  const seen = (at?: number) => {
    if (!at) return "";
    if (Date.now() - at < 45_000) return "Active now";
    return `Last seen ${weft.ago(new Date(at).toISOString())}`;
  };

  // ---- Workspace ----
  async function saveWorkspace(next: { dir?: string; auto?: boolean }) {
    if (savingWs) return;
    savingWs = true;
    try {
      await weft.saveDesktopSettings({
        defaultWorkspaceDir: (next.dir ?? defaultDir).trim(),
        lastWorkspaceDir: ds.settings?.lastWorkspaceDir,
        recentWorkspaces: ds.settings?.recentWorkspaces ?? [],
        autoOpenDefault: next.auto ?? autoOpenDefault,
      });
    } finally {
      savingWs = false;
      const s = weft.desktopState().settings;
      defaultDir = s?.defaultWorkspaceDir || defaultDir;
      autoOpenDefault = Boolean(s?.autoOpenDefault);
    }
  }

  async function browseDefault() {
    const chosen = await weft.browseFolder("Choose Default Folder", defaultDir);
    if (chosen) { defaultDir = chosen; await saveWorkspace({ dir: chosen }); }
  }

  const dirChanged = $derived(defaultDir.trim() !== (ds.settings?.defaultWorkspaceDir || ""));

  function keys(e: KeyboardEvent) {
    const mod = e.ctrlKey || e.metaKey;
    const k = e.key.toLowerCase();
    // Let app-level tab & settings shortcuts reach keyboard.ts instead of trapping them inside Settings.
    if (mod && !e.altKey && (k === "w" || k === "," || e.key === "Tab" || e.key === "PageUp" || e.key === "PageDown" || /^[1-9]$/.test(e.key))) {
      return;
    }
    e.stopPropagation();
    if (e.key === "Escape") { e.preventDefault(); close(); }
  }

  const titles: Record<Section, string> = { profile: "Profile", mcp: "MCP integrations", workspace: "Workspace" };
</script>

{#if open}
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div class="set-dialog" onkeydown={keys}>
    <nav class="set-nav" aria-label="Settings sections">
      <div class="set-nav-h">Settings</div>
      <button type="button" class:on={section === "profile"} onclick={() => go("profile")}>
        <svg width="15" height="15" viewBox="0 0 16 16" fill="none" aria-hidden="true"><circle cx="8" cy="5.5" r="2.75" stroke="currentColor" stroke-width="1.4"/><path d="M3 13.5c.6-2.4 2.6-3.75 5-3.75s4.4 1.35 5 3.75" stroke="currentColor" stroke-width="1.4" stroke-linecap="round"/></svg>
        Profile
      </button>
      <button type="button" class:on={section === "mcp"} onclick={() => go("mcp")}>
        <svg width="15" height="15" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M6 2.5v3M10 2.5v3M4.5 5.5h7V8a3.5 3.5 0 01-7 0V5.5zM8 11.5v2" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round"/></svg>
        MCP integrations
      </button>
      {#if desktop}
        <button type="button" class:on={section === "workspace"} onclick={() => go("workspace")}>
          <svg width="15" height="15" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M2.5 4.5A1.5 1.5 0 014 3h2.5l1.5 1.5H12A1.5 1.5 0 0113.5 6v6A1.5 1.5 0 0112 13.5H4A1.5 1.5 0 012.5 12V4.5z" stroke="currentColor" stroke-width="1.4" stroke-linejoin="round"/></svg>
          Workspace
        </button>
      {/if}
    </nav>

    <div class="set-main">
      <header class="set-head">
        <h3>{titles[section]}</h3>
      </header>

      <div class="set-body">
        <div class="set-body-inner">
        {#if section === "profile"}
          <section class="set-card">
            <div class="set-profile">
              <span class="set-avatar" aria-hidden="true">{initials}</span>
              <div class="set-grow">
                <label class="set-title" for="settings-name">Your name</label>
                <label class="fld set-fld">
                  <input
                    id="settings-name"
                    bind:value={name}
                    maxlength={MAX_NAME}
                    placeholder="e.g. Alex Rivera"
                    autocomplete="name"
                    spellcheck="false"
                    onblur={saveName}
                    onkeydown={(e) => { if (e.key === "Enter") { e.preventDefault(); saveName(); } }}
                  >
                </label>
                <p class="set-hint">Shown on your comments and in History instead of “You”. Saved on this computer.</p>
              </div>
            </div>
          </section>
        {:else if section === "mcp"}
          <section class="set-card">
            <div class="set-row">
              <div class="set-grow">
                <div class="set-title">
                  Agent access
                  {#if mcp}<span class="set-pill" class:off={!mcp.enabled}>{mcp.enabled ? "On" : "Off"}</span>{/if}
                </div>
                <p class="set-hint">Lets AI agents connected over MCP read and edit your designs. Turn it off to pause them all.</p>
              </div>
              <button
                type="button"
                class="set-switch"
                role="switch"
                id="settings-mcp-toggle"
                aria-checked={Boolean(mcp?.enabled)}
                aria-label="Agent access"
                disabled={!mcp || mcpBusy}
                onclick={() => mcp && setEnabled(!mcp.enabled)}
              ><span></span></button>
            </div>
            <div class="set-line">
              <span class="mono set-grow" title={mcpUrl}>{mcpUrl}</span>
              <button type="button" class="btn" onclick={() => weft.copyText(mcpUrl, "Copied MCP URL")}>Copy URL</button>
            </div>
          </section>

          <section class="set-card">
            <div class="set-title">Connect a client</div>
            <div class="seg set-seg" role="tablist" aria-label="MCP client">
              {#each clients as c (c.id)}
                <button type="button" role="tab" aria-selected={client === c.id} class:on={client === c.id} onclick={() => (client = c.id)}>{c.label}</button>
              {/each}
            </div>
            <p class="set-hint">{current.kind}</p>
            <div class="set-code">
              <pre>{current.text}</pre>
              <button type="button" class="btn" id="settings-copy-mcp" onclick={() => weft.copyText(current.text, `Copied ${current.label} setup`)}>Copy</button>
            </div>
          </section>

          <section class="set-card">
            <div class="set-title">Connected agents <span class="set-count">{mcp?.agents.length ?? 0}</span></div>
            {#if mcp?.agents.length}
              <ul class="set-agents">
                {#each mcp.agents as a (a.id)}
                  <li>
                    <span class="set-dot" style:background={a.color || "var(--agent)"}></span>
                    <span class="set-grow set-agent-nm"><strong>{a.name}</strong><span class="set-hint">{seen(a.seenAt)}</span></span>
                    <button type="button" class="btn subtle" onclick={() => forget(a)}>Disconnect</button>
                  </li>
                {/each}
              </ul>
            {:else}
              <p class="set-hint">No agents have connected yet. Copy a setup above into your AI tool to get started.</p>
            {/if}
          </section>
        {:else if section === "workspace" && desktop}
          <section class="set-card">
            <div class="set-title">Current folder</div>
            <div class="set-line">
              <span class="mono set-grow" title={ds.info.dataDir}>{ds.info.dataDir || "No folder open"}</span>
              <button type="button" class="btn" onclick={() => weft.openFolderInOS()}>Reveal</button>
              <button type="button" class="btn" onclick={() => { close(); weft.openWorkspacePicker(true); }}>Switch…</button>
            </div>
          </section>

          <section class="set-card">
            <label class="set-title" for="settings-default-dir">Default folder</label>
            <p class="set-hint">Where Weft keeps your designs. It opens here on first launch, and whenever the last folder you used can't be found.</p>
            <div class="set-line">
              <label class="fld set-fld set-grow">
                <input
                  id="settings-default-dir"
                  bind:value={defaultDir}
                  placeholder="~/Documents/Weft"
                  spellcheck="false"
                  onkeydown={(e) => { if (e.key === "Enter" && dirChanged) { e.preventDefault(); void saveWorkspace({}); } }}
                >
              </label>
              <button type="button" class="btn" disabled={savingWs} onclick={browseDefault}>Browse…</button>
              {#if dirChanged}
                <button type="button" class="btn primary" disabled={savingWs} onclick={() => saveWorkspace({})}>{savingWs ? "Saving…" : "Save"}</button>
              {/if}
            </div>
          </section>

          <section class="set-card">
            <div class="set-row">
              <div class="set-grow">
                <div class="set-title">Always start in the default folder</div>
                <p class="set-hint">When off, Weft reopens the last folder you used.</p>
              </div>
              <button
                type="button"
                class="set-switch"
                role="switch"
                aria-checked={autoOpenDefault}
                aria-label="Always start in the default folder"
                disabled={savingWs}
                onclick={() => saveWorkspace({ auto: !autoOpenDefault })}
              ><span></span></button>
            </div>
          </section>
        {/if}
        </div>
      </div>
    </div>
  </div>
{/if}
