<script lang="ts" module>
  export type Part = "look" | "canvas" | "editor" | "terminal" | "keys" | "agents" | "access" | "web" | "files" | "notifications" | "remote" | "updates";
</script>

<script lang="ts">
  import { onMount, tick } from "svelte";
  import { orBack } from "./icons.ts";
  import { setWebKey, webKey, type Agents, type HandGroup } from "./agents.svelte.ts";
  import AgentSettings from "./AgentSettings.svelte";
  import RemoteSettings from "./RemoteSettings.svelte";
  import { remote } from "./remote.svelte.ts";
  import * as core from "./api.ts";
  import Shortcuts from "./Shortcuts.svelte";
  import { shortcuts, sought } from "./shortcuts.ts";
  import { size } from "./history.ts";
  import { settings } from "./settings.svelte.ts";
  import { onColour, sections, settings as all, withTemplate, wrong, type Setting, type Value } from "./settings.ts";
  import { ruleWords } from "./steps.ts";

  let { part = $bindable(), file = $bindable(), agents, project, id, version, newer, onstart, onrun, onclose, onerror }: {
    part: Part; file: boolean; agents: Agents; project: string; id: number; version: string; newer: string;
    onstart: (agent: string) => void; onrun: () => void; onclose: () => void; onerror: (e: unknown) => void } = $props();

  const names: Record<string, string> = Object.fromEntries(sections);
  const parts = $derived<[Part, string, string][]>([
    ["look", names.look, "symbol-color"], ["canvas", names.canvas, "browser"], ["editor", names.editor, "code"], ["terminal", names.terminal, "terminal"],
    ["keys", "Keyboard shortcuts", "keyboard"], ["agents", "Agents", "sparkle"], ...(project ? [["access", "What agents can do", "shield"] as [Part, string, string]] : []), ["web", names.web, "globe"],
    ["files", names.files, "history"], ["notifications", names.notifications, "bell"], ["remote", "Remote", "device-mobile"], ["updates", names.updates, "cloud-download"]]);
  let parted: HTMLElement | undefined = $state(); // in a narrow window its parts are in a row, which scrolls
  $effect(() => { void at; tick().then(() => parted?.querySelector("[aria-current]")?.scrollIntoView({ block: "nearest", inline: "nearest" })); });
  const at = $derived<Part>(parts.some(([p]) => p === part) ? part : "look");

  // Finding one
  let query = $state("");
  const asked = $derived(query.trim().toLowerCase().split(/\s+/).filter(Boolean));
  const fits = (text: string) => asked.every((w) => text.toLowerCase().includes(w));
  const words = $derived<Partial<Record<Part, string>>>({ keys: "keys keybindings hotkeys", agents: "agents add edit secrets command", access: "permission allow rules", web: "web search exa key browser pages sites forget cookies", remote: "remote mobile phone tailscale pwa pairing devices external mcp claude codex cursor token", ...(project ? { files: "files history versions commands run" } : {}) });
  // The wait means nothing while weft saves at another moment, or never.
  const useful = $derived(all.filter((s) => s.id !== "files.autoSaveDelay" || settings.now["files.autoSave"] === "afterDelay"));
  const found = $derived(asked.length ? useful.filter((s) => fits(`${names[s.section]} ${s.name} ${s.about} ${s.id}`)) : []);
  const mac = /Mac/.test(navigator.platform);
  const foundKeys = $derived(!!asked.length && shortcuts.some((g) => g.list.some((s) => fits(sought(s, mac)))));
  const foundParts = $derived(asked.length ? parts.filter(([p, name]) => words[p] && fits(`${name} ${words[p]}`)) : []);

  // The file itself
  let to = 0; // the line to show in it
  const trouble = $derived(settings.troubles[0] ? `Line ${settings.troubles[0].line} of settings.json: ${settings.troubles[0].says}. ${settings.broken ? "Until it is right, weft goes on with what it had." : "weft leaves that out."}` : "");
  function code(node: HTMLElement) {
    let gone = false;
    let end = () => {};
    import("./editor.ts").then((m) => {
      if (gone) return;
      const e = m.settingsEditor(node, settings.text, settings.now, (text) => settings.write(text).catch(onerror));
      if (to) e.go(to);
      to = 0;
      const stop = $effect.root(() => {
        $effect(() => e.text(settings.text));
        $effect(() => e.looks(settings.now));
        $effect(() => e.marks(settings.troubles));
      });
      end = () => { stop(); e.close(); };
    }, onerror);
    return () => { gone = true; end(); };
  }

  let no = $state<{ id: string; says: string } | null>(null);
  function set(s: Setting, value: Value | undefined, from?: HTMLInputElement | HTMLSelectElement) {
    const back = () => {
      if (from instanceof HTMLInputElement && from.type === "checkbox") from.checked = now(s) as boolean;
      else if (from) from.value = String(now(s));
    };
    const says = settings.broken ? "settings.json has a mistake. Mend that first, so that nothing in it is lost." : value === undefined ? "" : wrong(s, value) && `${s.name} ${wrong(s, value)}.`;
    no = says ? { id: s.id, says } : null;
    if (says) return back();
    // Back at weft's own way, it does not have to stand in the file.
    settings.set(s.id, value === s.is ? undefined : value).catch((e) => { onerror(e); back(); });
  }
  function insertTemplate() {
    if (settings.broken) return;
    const next = withTemplate(settings.text);
    if (next !== settings.text) settings.write(next).catch(onerror);
  }
  const missingTemplate = $derived(!settings.broken && withTemplate(settings.text) !== settings.text);
  function toggleFile() {
    file = !file;
    query = "";
    if (file && !settings.broken && settings.own.size === 0 && !all.some((s) => settings.text.includes(`"${s.id}"`))) {
      insertTemplate();
    }
  }
  const now = (s: Setting) => settings.now[s.id as keyof typeof settings.now] as Value;
  const said = (s: Setting) => (s.kind === "switch" ? (s.is ? "on" : "off") : "of" in s ? s.of.find(([v]) => v === s.is)![1] : s.kind === "number" ? `${s.is} ${s.unit}` : "weft's own font");

  // What does not stand in the file: agents could change it there, or it is a secret, or it belongs to one project.
  let rules = $state.raw<string[]>([]);
  let can = $state.raw<HandGroup[]>([]);
  let kept = $state(-1);
  let sure = $state(false);
  const same = (nowId: number, nowProject: string) => id === nowId && project === nowProject;
  $effect(() => {
    void [at, file];
    no = null;
    sure = false;
  });
  $effect(() => {
    void [query, settings.text];
    no = null;
  });
  $effect(() => {
    void [id, project];
    rules = [];
    can = [];
    kept = -1;
    sure = false;
  });
  $effect(() => {
    const [nowId, nowProject] = [id, project];
    if (!nowProject) return;
    void agents.thread?.status;
    let alive = true;
    agents.allowed().then((r) => { if (alive && same(nowId, nowProject)) rules = r; }, (e) => { if (alive && same(nowId, nowProject)) onerror(e); });
    return () => { alive = false; };
  });
  $effect(() => {
    const [nowId, nowProject] = [id, project];
    if (!nowProject) return;
    let alive = true;
    agents.hands().then((g) => { if (alive && same(nowId, nowProject)) can = g; }, (e) => { if (alive && same(nowId, nowProject)) onerror(e); });
    return () => { alive = false; };
  });
  const turn = async (handId: string, on: boolean, el: HTMLInputElement) => {
    const [nowId, nowProject] = [id, project];
    try {
      const next = await agents.setHands(handId, on);
      if (same(nowId, nowProject)) can = next;
    } catch (e) {
      if (same(nowId, nowProject)) { el.checked = !on; can = [...can]; onerror(e); }
    }
  };
  const forget = async (r: string) => {
    const [nowId, nowProject] = [id, project];
    await agents.disallow(r);
    if (!same(nowId, nowProject)) return;
    const next = await agents.allowed();
    if (same(nowId, nowProject)) rules = next;
  };
  let hasKey = $state(false);
  let key = $state("");
  let savingKey = $state(false);
  type ExtMcpStatus = { enabled: boolean; running: boolean; addr: string; defaultAddr: string; url: string; tailscaleHost: string; error?: string; token?: string; tools: string[]; waiting: number };
  let extMcp = $state<ExtMcpStatus | null>(null);
  let extPort = $state("29417");
  let extBusy = $state(false);
  let extErr = $state("");
  let extCopied = $state("");
  let extClient = $state<"claude" | "codex" | "cursor">("claude");
  const loadExtMcp = async () => {
    try {
      const st = await core.call<ExtMcpStatus>("GET", "/live/external-mcp");
      extMcp = st;
      const p = st.addr.split(":").pop();
      if (p) extPort = p;
      extErr = st.error ?? "";
    } catch (e) { onerror(e); }
  };
  const toggleExtMcp = async (enabled: boolean) => {
    if (extBusy) return;
    extBusy = true;
    extErr = "";
    try {
      const parsedPort = Number(extPort.trim());
      if (!Number.isInteger(parsedPort) || parsedPort < 1024 || parsedPort > 65535) {
        extErr = "Port must be between 1024 and 65535.";
        return;
      }
      extMcp = await core.call<ExtMcpStatus>("POST", "/live/external-mcp/toggle", { enabled, addr: `127.0.0.1:${parsedPort}` });
    } catch (e) {
      extErr = e instanceof Error ? e.message : String(e);
    } finally { extBusy = false; }
  };
  const rotateExtMcp = async () => {
    if (extBusy) return;
    extBusy = true;
    extErr = "";
    try {
      extMcp = await core.call<ExtMcpStatus>("POST", "/live/external-mcp/rotate", {});
    } catch (e) {
      extErr = e instanceof Error ? e.message : String(e);
    } finally { extBusy = false; }
  };
  const extSnippet = $derived.by(() => {
    const url = extMcp?.url ?? `http://127.0.0.1:${extPort || "29417"}/mcp`;
    const tok = extMcp?.token ?? "<token>";
    if (extClient === "claude") return `claude mcp add --transport http weft ${url} --header "Authorization: Bearer ${tok}"`;
    if (extClient === "codex") return `[mcp_servers.weft]\nurl = "${url}"\nhttp_headers = { Authorization = "Bearer ${tok}" }`;
    return JSON.stringify({ mcpServers: { weft: { url, headers: { Authorization: `Bearer ${tok}` } } } }, null, 2);
  });
  const copyExtSnippet = async () => {
    try {
      await navigator.clipboard.writeText(extSnippet);
      extCopied = extClient;
      setTimeout(() => { if (extCopied === extClient) extCopied = ""; }, 1800);
    } catch (e) { onerror(e); }
  };
  onMount(() => { remote.load(true); loadExtMcp(); });
  $effect(() => { webKey().then((r) => (hasKey = r.key), onerror); });
  const saveKey = async (value: string) => {
    if (savingKey) return;
    savingKey = true;
    try { hasKey = (await setWebKey(value)).key; key = ""; }
    finally { savingKey = false; }
  };
  const hasExa = $derived(settings.now["web.searchWith"] === "exa");
  let forgot = $state("");
  const forgetSites = async () => { forgot = "now"; try { await core.shell?.web("forget"); forgot = "done"; } catch (e) { forgot = ""; onerror(e); } };
  const past = <T>(what: string, forId = id) => core.call<T>("POST", `/live/history/${what}?project=${forId}`, {});
  const measure = async (forId = id) => {
    const r = await past<{ size: number }>("size", forId);
    if (id === forId) kept = r.size;
  };
  $effect(() => {
    const nowId = id;
    if (!nowId) return;
    let alive = true;
    past<{ size: number }>("size", nowId).then((r) => { if (alive && id === nowId) kept = r.size; }, (e) => { if (alive && id === nowId) onerror(e); });
    return () => { alive = false; };
  });
  const clear = async () => {
    const nowId = id;
    sure = false;
    await past("clear", nowId);
    if (id === nowId) await measure(nowId);
  };
</script>

{#snippet row(s: Setting)}
  {@const own = settings.own.has(s.id)}
  {@const desc = s.about ? `${s.id}-about` : undefined}
  <div class="row" class:own>
    <div class="top">{#if s.kind === "colour"}<span class="lbl">{s.name}</span>{:else}<label for={s.id}>{s.name}</label>{/if}{#if own}<button class="icon" aria-label="Set {s.name} back to {said(s)}" title="Back to {said(s)}" onclick={() => set(s, undefined)}><i aria-hidden="true" class="codicon codicon-discard"></i></button>{/if}</div>
    {#if s.about && s.kind !== "switch"}<p id="{s.id}-about">{s.about}</p>{/if}
    {#if s.kind === "switch"}
      <div class="line"><input id={s.id} type="checkbox" aria-describedby={desc} checked={now(s) as boolean} onchange={(e) => set(s, e.currentTarget.checked, e.currentTarget)} /><span class="about" id={desc}>{s.about || (now(s) ? "On" : "Off")}</span></div>
    {:else if s.kind === "number"}
      <div class="line"><input id={s.id} class="number" type="number" min={s.min} max={s.max} aria-describedby={desc} value={now(s)} onchange={(e) => { set(s, e.currentTarget.valueAsNumber, e.currentTarget); }} onkeydown={orBack(String(now(s)))} /><span class="about">{s.unit}</span></div>
    {:else if s.kind === "words"}
      <input id={s.id} class="words" aria-describedby={desc} spellcheck="false" autocomplete="off" placeholder={s.hint} value={now(s)} onchange={(e) => set(s, e.currentTarget.value.trim(), e.currentTarget)} onkeydown={orBack(String(now(s)))} />
    {:else if s.kind === "choice"}
      <div class="picker">
        <select id={s.id} aria-describedby={desc} title={s.of.find(([v]) => v === now(s))?.[1] ?? String(now(s))} value={now(s)} onchange={(e) => set(s, e.currentTarget.value, e.currentTarget)}>{#each s.of as [v, name] (v)}<option value={v}>{name}</option>{/each}</select>
        <i aria-hidden="true" class="codicon codicon-chevron-down"></i>
      </div>
    {:else}
      <div class="line colours">
        {#each s.of as [v, name] (v)}<button class="swatch" class:on={now(s) === v} style:background={v} style:color={onColour(v)} aria-label="{s.name}: {name}" aria-pressed={now(s) === v} title={name} onclick={() => set(s, v)}>{#if now(s) === v}<i aria-hidden="true" class="codicon codicon-check"></i>{/if}</button>{/each}
        <label class="any" class:on={!s.of.some(([v]) => v === now(s))}><input id={s.id} type="color" aria-label="{s.name}: your own" value={now(s)} onchange={(e) => { set(s, e.currentTarget.value, e.currentTarget); }} />Your own</label>
      </div>
    {/if}
    {#if no?.id === s.id}<p class="no" role="alert">{no.says}</p>{/if}
  </div>
{/snippet}

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<section class="settings" aria-label="Settings">
  <div class="head">
    <input type="search" aria-label="Search settings" placeholder="Search settings and shortcuts" title={file ? "Search is available in the controls view" : ""} spellcheck="false" bind:value={query} disabled={file} />
    {#if file && missingTemplate}<button class="plain" title="Add commented-out examples for settings not yet in this file" onclick={insertTemplate}>Insert template</button>{/if}
    <button class="plain" aria-pressed={file} title={settings.path} onclick={toggleFile}><i aria-hidden="true" class="codicon codicon-{file ? 'settings' : 'json'}"></i>{file ? "Show the controls" : "Open settings.json"}</button>
  </div>
  {#if settings.troubles.length && !file}
    <div class="trouble" role="alert"><i aria-hidden="true" class="codicon codicon-warning"></i><span>{trouble}</span>
      <button class="plain" onclick={() => { to = settings.troubles[0].line; file = true; }}>Show it</button></div>
  {/if}
  {#if file}
    <p class="where">{settings.path}<span class:bad={!!trouble} role="status">{trouble || "Saved as you type. Only what differs from weft's own way has to stand here."}</span></p>
    <div class="file" {@attach code}></div>
  {:else}
    <div class="two">
      <nav aria-label="Parts of the settings" bind:this={parted}>
        {#each parts as [p, name, icon] (p)}<button class:on={!asked.length && at === p} aria-current={!asked.length && at === p ? "true" : undefined} onclick={() => { query = ""; part = p; }}><i aria-hidden="true" class="codicon codicon-{icon}"></i><span title={name}>{name}</span>{#if p === "updates" && newer}<b title="Version {newer} is there">1</b>{:else if p === "remote" && remote.badge}<b class="{remote.badge.kind}" class:dot={remote.badge.dot} title={remote.badge.title}>{#if remote.badge.dot}<span class="sr">{remote.badge.title}</span>{:else}{remote.badge.text}{/if}</b>{/if}</button>{/each}
      </nav>
      <div class="scroll">{#key asked.length ? "" : at}<div class="page" class:broad={asked.length || at === "keys"}>
        {#if asked.length}
          <h1 class="sr">Search results</h1>
          {#each found as s, i (s.id)}{#if s.section !== found[i - 1]?.section}<h2 class="sec" class:next={i > 0}>{names[s.section]}</h2>{/if}{@render row(s)}{/each}
          {#each foundParts as [p, name] (p)}<button class="link" onclick={() => { query = ""; part = p; }}>{name}<i aria-hidden="true" class="codicon codicon-chevron-right"></i></button>{/each}
          {#if foundKeys}<h2 class="sec" class:next={found.length || foundParts.length}>Keyboard shortcuts</h2><Shortcuts {fits} />{/if}
          {#if !found.length && !foundParts.length && !foundKeys}<p>No setting has “{query.trim()}” in it.</p>{/if}
        {:else if at === "keys"}
          <h1>Keyboard shortcuts</h1>
          <p>The shortcuts of weft, in one place. While you type in a terminal, most keys go to the program in it.</p>
          <Shortcuts />
        {:else if at === "agents"}
          <AgentSettings {agents} project={!!project} {onstart} {onclose} />
        {:else if at === "remote"}
          <RemoteSettings {onerror} />
          <div class="ext-mcp">
            <h2>External MCP server</h2>
            <p>Let terminal or editor agents (Claude Code, Codex, Cursor) read the live app and design feedback over loopback only. Off by default; exposes no shell, git, or file-write tools.</p>
            {#if extMcp}
              <label class="check"><input type="checkbox" checked={extMcp.enabled} disabled={extBusy} onchange={(e) => toggleExtMcp(e.currentTarget.checked)} /><span>{extMcp.running ? `Listening on ${extMcp.addr}` : "Off"}<small>Bearer-authenticated JSON-RPC at <code>{extMcp.url}</code></small></span></label>
              <div class="line ext-row">
                <label class="lbl" for="ext-mcp-port">Port</label>
                <input id="ext-mcp-port" class="number" type="number" min="1024" max="65535" bind:value={extPort} disabled={extBusy} />
                {#if extMcp.enabled}
                  <button class="plain" disabled={extBusy} onclick={() => toggleExtMcp(true)}>Apply</button>
                  <button class="plain" disabled={extBusy} onclick={rotateExtMcp}>Rotate token</button>
                {/if}
              </div>
              {#if extErr}<p class="no" role="alert">{extErr}</p>{/if}
              {#if extMcp.enabled && extMcp.token}
                <div class="line ext-tabs" role="tablist" aria-label="MCP client config">
                  <button class="plain" class:on={extClient === "claude"} role="tab" aria-selected={extClient === "claude"} onclick={() => (extClient = "claude")}>Claude Code</button>
                  <button class="plain" class:on={extClient === "codex"} role="tab" aria-selected={extClient === "codex"} onclick={() => (extClient = "codex")}>Codex</button>
                  <button class="plain" class:on={extClient === "cursor"} role="tab" aria-selected={extClient === "cursor"} onclick={() => (extClient = "cursor")}>Cursor</button>
                  <button class="plain" onclick={copyExtSnippet}>{extCopied === extClient ? "Copied" : "Copy config"}</button>
                </div>
                <pre class="ext-snip"><code>{extSnippet}</code></pre>
              {/if}
            {/if}
          </div>
        {:else if at === "access"}
          <h1>What agents can do in {project}</h1>
          <p>Agents still have their own ways to work with files and commands. How much they may do without asking you is a choice in each thread.</p>
          {#each can as g (g.id)}<label class="check"><input type="checkbox" checked={g.on} onchange={(e) => turn(g.id, e.currentTarget.checked, e.currentTarget)} /><span>{g.name}<small>{g.about}</small></span></label>{/each}
          {#if rules.length}
            <h2>Agents may always do this here</h2>
            {#each rules as r (r)}<div class="rule"><code title={ruleWords(r)}>{ruleWords(r)}</code><button class="plain" aria-label="Ask again before: {ruleWords(r)}" onclick={() => forget(r).catch(onerror)}>Ask again</button></div>{/each}
          {/if}
        {:else if at === "web"}
          <h1>Web for agents</h1>
          {#each useful.filter((s) => s.section === at) as s (s.id)}{@render row(s)}{/each}
          <h2>Your own Exa key</h2>
          <p>Searches with Exa are free up to a limit. Get a key at <a href="https://exa.ai" target="_blank" rel="noreferrer">exa.ai</a>. Exa gets the words of the search, and nothing else about you or your project.</p>
          {#if hasKey}<p>Your key is saved in the key store of this computer.</p><button class="plain" disabled={savingKey} onclick={() => saveKey("").catch(onerror)}>Remove the key</button>
          {:else}<form onsubmit={(e) => { e.preventDefault(); saveKey(key).catch(onerror); }}><input class="words" type="password" autocomplete="off" aria-label="Your own Exa key" placeholder="Own Exa key" disabled={savingKey} bind:value={key} /><button class="plain" disabled={savingKey || !key.trim()}>Save</button></form>{/if}
          <h2>Pages that agents open</h2>
          <p>They open in a tab of weft, apart from your app and its sign-ins.{#if hasExa}{" "}Files such as PDFs are read through Exa.{/if}</p>
          <button class="plain" disabled={forgot === "now"} onclick={forgetSites}>Forget what sites have stored</button>{#if forgot === "done"}<span class="said" role="status">Forgotten.</span>{/if}
        {:else if at === "files"}
          <h1>Files</h1>
          {#each useful.filter((s) => s.section === at) as s (s.id)}{@render row(s)}{/each}
          {#if project}
          <h2>Commands</h2>
          <p>What weft starts for this project, and where you can change it.</p>
          <button class="plain" onclick={onrun}>Show what weft runs</button>
          <h2>Earlier versions of {project}</h2>
          <p>weft keeps earlier versions of files that you or agents changed here{kept < 0 ? "" : `: ${size(kept)} on this computer`}.</p>
          {#if sure}<p class="warn">Delete all earlier versions of {project}? The files themselves stay as they are. This can't be taken back.</p>
            <div class="line"><button class="plain" onclick={() => clear().catch(onerror)}>Delete them</button><button class="plain" onclick={() => (sure = false)}>Keep them</button></div>
          {:else if kept > 0}<button class="plain" onclick={() => (sure = true)}>Delete earlier versions</button>{/if}{/if}
        {:else}
          <h1>{names[at]}</h1>
          {#if at === "updates"}<p>This is weft {version}.{#if !newer}{" "}You are up to date.{/if}</p>
            {#if newer}<p>Version {newer} is there. Your settings and projects stay when you install it.</p><button class="plain" onclick={() => core.shell?.getNewer().catch(onerror)}>Get weft {newer}</button>{/if}{/if}
          {#each useful.filter((s) => s.section === at) as s (s.id)}{@render row(s)}{/each}
        {/if}
      </div>{/key}</div>
    </div>
  {/if}
</section>

<style>
  .settings { position: absolute; inset: 0; z-index: 4; display: flex; flex-direction: column; background: var(--bg); container-type: inline-size; }
  .head { display: flex; flex-wrap: wrap; gap: 8px; flex: none; padding: 12px 16px; border-bottom: 1px solid var(--line); }
  .head input { flex: 1; min-width: 120px; }
  input:not([type="checkbox"], [type="color"]), select { height: 28px; padding: 0 8px; border: 1px solid var(--edge); border-radius: 2px; background: var(--field); color: var(--ink-hi); font: inherit; user-select: text; }
  input:disabled { opacity: 0.5; }
  .plain { display: inline-flex; align-items: center; flex: none; gap: 6px; height: 28px; padding: 0 10px; border: 1px solid var(--edge); border-radius: 2px; }
  .plain:hover:enabled { background: var(--hover-2); border-color: var(--ink-hi); }
  .plain:disabled { opacity: 0.5; cursor: default; }
  .plain i { font-size: 14px; }
  .trouble { display: flex; align-items: center; gap: 8px; flex: none; padding: 6px 16px; background: var(--warn); color: var(--ink-hi); }
  .trouble span { flex: 1; min-width: 0; overflow-wrap: anywhere; user-select: text; }
  .where { flex: none; margin: 0; padding: 8px 16px; font: 12px/18px var(--mono); overflow-wrap: anywhere; user-select: text; }
  .where span { display: block; font-family: Inter, system-ui, sans-serif; user-select: none; }
  .where .bad { color: var(--weld); }
  .file { flex: 1; min-height: 0; }
  .two { display: flex; flex: 1; min-height: 0; }
  nav { flex: none; width: 200px; padding: 8px 0; overflow: auto; border-right: 1px solid var(--line); }
  nav button { display: flex; align-items: center; gap: 8px; width: 100%; height: 28px; padding: 0 16px; overflow: hidden; color: var(--ink); text-align: left; }
  nav button span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  nav button:hover { background: var(--hover); }
  nav button.on { background: var(--sel); color: var(--ink-hi); }
  nav i { flex: none; font-size: 14px; }
  nav b { flex: none; min-width: 16px; margin-left: auto; padding: 0 4px; border-radius: 2px; background: var(--blue); color: var(--on); font-size: 11px; font-weight: 600; line-height: 16px; text-align: center; }
  nav b.madder { background: var(--madder); color: var(--panel); }
  nav b.lichen { background: var(--lichen); color: var(--panel); }
  nav b.dot { min-width: 8px; width: 8px; height: 8px; padding: 0; border-radius: 0; }
  .scroll { flex: 1; min-width: 0; overflow: auto; }
  .page { max-width: 760px; padding: 20px 32px 48px; }
  .page.broad { max-width: 1064px; }
  h1, h2.sec { margin: 0 0 8px; font-size: 22px; line-height: 28px; font-weight: 500; color: var(--ink-hi); overflow-wrap: anywhere; }
  h2.sec.next { margin-top: 24px; }
  h2 { margin: 24px 0 4px; font-size: 13px; font-weight: 600; color: var(--ink-hi); overflow-wrap: anywhere; }
  p { margin: 0 0 8px; color: var(--ink-3); overflow-wrap: anywhere; }
  .row { position: relative; padding: 12px 0; }
  .row.own::before { content: ""; position: absolute; left: -14px; top: 14px; bottom: 14px; width: 2px; background: var(--blue); }
  .top { display: flex; align-items: center; gap: 4px; min-height: 24px; }
  .top label, .top .lbl { font-weight: 600; color: var(--ink-hi); }
  .row p { margin-bottom: 6px; }
  .line { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
  .line:has(> [type="checkbox"]) { flex-wrap: nowrap; align-items: flex-start; }
  .about { color: var(--ink-3); }
  input[type="checkbox"] { flex: none; width: 16px; height: 16px; margin: 0; accent-color: var(--blue); }
  .number { width: 88px; }
  .words, select { width: 100%; max-width: 320px; }
  .picker { position: relative; display: flex; align-items: center; width: 100%; max-width: 320px; }
  .picker > .codicon-chevron-down { position: absolute; right: 7px; font-size: 13px; color: var(--ink-2); pointer-events: none; }
  select { display: block; appearance: none; min-width: 0; padding: 0 24px 0 8px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; line-height: 26px; cursor: pointer; }
  select:hover { border-color: var(--ink-hi); }
  option { background: var(--over); }
  .page .plain { max-width: 100%; height: auto; min-height: 28px; padding: 3px 10px; white-space: normal; text-align: left; }
  .swatch { display: grid; place-items: center; width: 28px; height: 28px; border: 1px solid color-mix(in srgb, var(--ink-hi) 25%, transparent); border-radius: 2px; color: var(--ink-hi); }
  .swatch.on, .any.on { outline: 1px solid var(--ink-hi); outline-offset: 1px; }
  .swatch.on:focus-visible, .any.on:focus-visible, .any.on:has(input:focus-visible) { outline: 2px solid var(--focus); outline-offset: 2px; }
  .any { display: flex; align-items: center; gap: 6px; height: 28px; padding: 0 8px 0 4px; border: 1px solid var(--edge); border-radius: 2px; cursor: pointer; }
  .any input { width: 24px; height: 20px; padding: 0; border: 0; background: none; cursor: pointer; }
  .icon { display: grid; place-items: center; flex: none; width: 24px; height: 24px; border-radius: 2px; }
  .icon:hover { background: var(--hover-2); }
  .icon i { font-size: 14px; }
  .no { margin: 6px 0 0; color: var(--madder); }
  .said { margin-left: 10px; color: var(--ink-3); }
  .warn { color: var(--ink-hi); }
  .check { display: flex; align-items: flex-start; gap: 10px; padding: 8px 0; color: var(--ink-hi); }
  .check span { min-width: 0; overflow-wrap: anywhere; }
  .check input { margin-top: 1px; }
  small { display: block; font-size: 12px; color: var(--ink-3); }
  .rule { display: flex; align-items: center; gap: 12px; padding: 6px 0; border-bottom: 1px solid var(--line); }
  code { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font: 12px/18px var(--mono); }
  form { display: flex; gap: 8px; }
  form input { flex: 1; min-width: 0; }
  .link { display: flex; align-items: center; gap: 4px; min-height: 28px; color: var(--ink-hi); text-decoration: underline var(--edge); text-underline-offset: 3px; }
  .link:hover { text-decoration: underline; }
  .ext-mcp { margin-top: 28px; padding-top: 16px; border-top: 1px solid var(--line); }
  .ext-mcp h2 { margin-top: 0; }
  .ext-row { margin-top: 6px; }
  .ext-tabs { margin-top: 12px; }
  .ext-tabs button.on { background: var(--sel); border-color: var(--ink-hi); color: var(--ink-hi); }
  .ext-snip { margin: 8px 0 0; padding: 10px 12px; border: 1px solid var(--line); border-radius: 2px; background: var(--field); overflow-x: auto; font: 12px/18px var(--mono); user-select: text; }
  .ext-snip code { white-space: pre; overflow: visible; text-overflow: clip; }
  @container (max-width: 620px) {
    nav { width: 176px; }
    nav button { padding: 0 8px 0 12px; }
    .page { padding: 16px 20px 32px; }
  }
  @container (max-width: 430px) {
    .two { flex-direction: column; }
    nav { display: flex; width: auto; padding: 0 18px 0 8px; overflow-x: auto; scrollbar-width: none; border-right: 0; border-bottom: 1px solid var(--line); mask-image: linear-gradient(to right, #000 calc(100% - 18px), transparent 100%); }
    nav button { flex: none; width: auto; height: 32px; padding: 0 10px; }
  }
</style>
