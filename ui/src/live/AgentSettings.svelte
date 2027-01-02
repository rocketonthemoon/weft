<script lang="ts" module>
  let lastList: Offer[] | null = null; // shown at once the next time, while it is read again
</script>

<script lang="ts">
  import { onMount, tick } from "svelte";
  import { offers, tryAgent, type Agent, type Agents, type Offer } from "./agents.svelte.ts";
  import { ruleWords } from "./steps.ts";

  let { agents, project, onstart, onclose }: { agents: Agents; project: boolean; onstart: (agent: string) => void; onclose: () => void } = $props();

  let list = $state.raw<Offer[] | null>(lastList);
  let listProblem = $state("");
  let search = $state("");
  let chosen = $state("");
  let busy = $state("");
  let problem = $state("");
  /** What went wrong is never below the edge of a long form. */
  const seen = (p: HTMLElement) => p.scrollIntoView({ block: "nearest" });
  let wrong = $state(""); // what went wrong: the message stands next to it
  let removing = $state("");
  let said = $state<Record<string, string>>({});
  let rules = $state.raw<string[]>([]);
  // The agent that is being written or changed. Variables are lines, because that is how people have them.
  let form = $state<{ id: string; name: string; command: string; args: string; env: string; secrets: { name: string; value: string; old: boolean }[]; source?: string; version?: string } | null>(null);

  const shown = $derived((list ?? []).filter((o) => `${o.name} ${o.about}`.toLowerCase().includes(search.trim().toLowerCase())));
  const newer = (a: Agent) => list?.find((o) => o.id === a.source && a.version && o.version !== a.version && !o.missing);

  const errMsg = (e: unknown) => (e instanceof Error ? e.message : String(e));
  const safeWebUrl = (s?: string) => {
    const u = s ? URL.parse(s) : null;
    return u && (u.protocol === "https:" || u.protocol === "http:") ? u.href : "";
  };
  const readList = () => { listProblem = ""; offers().then((l) => (list = lastList = l), (e) => { if (list?.length) return; listProblem = errMsg(e); list = []; }); };
  onMount(() => {
    readList();
  });
  $effect(() => {
    const p = project;
    rules = [];
    if (p) agents.allowed().then((r) => { if (project === p) rules = r; }, () => {});
  });

  async function act(what: string, fn: () => Promise<unknown>, at = what) {
    busy = what;
    wrong = at;
    problem = "";
    try {
      await fn();
      return true;
    } catch (e) {
      problem = errMsg(e);
      return false;
    } finally {
      busy = "";
    }
  }

  const line = (a: Agent) => [a.command, ...(a.args ?? []).map((x) => (/[\s"']/.test(x) || !x ? JSON.stringify(x) : x))].join(" ");
  /** Splits like a shell: spaces separate, quotes hold together. */
  function words(s: string): string[] {
    return [...s.matchAll(/(?:"((?:[^"\\]|\\.)*)"|'([^']*)'|[^\s"']+)+/g)].map((m) => m[0].replace(/"((?:[^"\\]|\\.)*)"|'([^']*)'/g, (_, a, b) => (a !== undefined ? a.replace(/\\(["\\])/g, "$1") : b)));
  }

  function edit(a?: Agent) {
    problem = "";
    wrong = "";
    removing = "";
    form = a
      ? { id: a.id, name: a.name, command: a.command, args: line({ ...a, command: "" }).trim(), env: Object.entries(a.env ?? {}).map(([k, v]) => `${k}=${v}`).join("\n"), secrets: (a.secrets ?? []).map((name) => ({ name, value: "", old: true })), source: a.source, version: a.version }
      : { id: "", name: "", command: "", args: "", env: "", secrets: [] };
    begun = JSON.stringify(form);
  }
  let begun = "";

  async function save(e: SubmitEvent) {
    e.preventDefault();
    const f = form!;
    const env: Record<string, string> = {};
    for (const l of f.env.split("\n")) if (l.trim()) env[l.split("=")[0].trim()] = l.includes("=") ? l.slice(l.indexOf("=") + 1) : "";
    const secretMap = new Map<string, string>();
    for (const s of f.secrets) {
      const k = s.name.trim();
      if (k) secretMap.set(k, s.value);
    }
    const ok = await adding("save", () => agents.save({ id: f.id, name: f.name.trim(), command: f.command.trim(), args: words(f.args), env, secrets: [...secretMap.keys()], source: f.source, version: f.version }, Object.fromEntries(secretMap)));
    if (ok) {
      if (f.id) delete said[f.id];
      form = null;
    }
  }

  let added = $state(""); // the newest one: it is shown, and leads on
  let page: HTMLElement;
  /** Does what adds an agent, and then goes to it. */
  async function adding(what: string, fn: () => Promise<unknown>) {
    const before = agents.list.map((a) => a.id);
    if (!(await act(what, fn))) return false;
    const id = agents.list.find((a) => !before.includes(a.id))?.id;
    if (id) {
      added = id;
      form = null;
      await tick();
      const row = page?.querySelector<HTMLElement>(".mine.new"); // the settings can be closed by now
      if (!row) return true;
      row.scrollIntoView({ block: "center" });
      (row.querySelector<HTMLElement>(".start") ?? row.querySelector<HTMLElement>("button"))?.focus();
    }
    return true;
  }
  const install = (o: Offer) => adding(o.id, () => agents.install(o.id)).then((ok) => ok && (chosen = ""));
  const test = async (a: Agent) => {
    delete said[a.id];
    const ok = await act(`try${a.id}`, async () => { said[a.id] = `Works. It calls itself ${(await tryAgent(a.id)).name}.`; }, a.id);
    if (!ok && added === a.id) added = "";
  };
  /** Asks first if what was typed for it would be lost for good. */
  function remove(a: Agent) {
    if (removing !== a.id) return void (removing = a.id);
    removing = "";
    act("remove", () => agents.remove(a.id), a.id).then((ok) => { if (ok && form?.id === a.id) form = null; });
  }
  function escape(e: KeyboardEvent) {
    if (e.key === "Escape" && form) { // what is typed is not thrown away by one key
      if (JSON.stringify(form) === begun) { e.stopPropagation(); form = null; }
      return;
    }
    if (e.key !== "Escape" || (search && (e.target as HTMLInputElement).type === "search")) return;
    if (removing) { e.stopPropagation(); if (wrong === removing) { problem = ""; wrong = ""; } removing = ""; }
    else if (chosen) { e.stopPropagation(); if (wrong === chosen) { problem = ""; wrong = ""; } chosen = ""; }
    else onclose();
  }
</script>

<svelte:window onkeydown={escape} />

{#snippet oops(at: string)}{#if problem && wrong === at}<p class="problem" role="alert" use:seen>{problem}</p>{/if}{/snippet}

<section aria-label="Agent settings">
  <div class="page" bind:this={page}>
    <h1>Agents</h1>
    <p>An agent reads and changes the files of your project when you ask for it. weft works with any that speaks the Agent Client Protocol. It adds none by itself, and a project can't add one either.</p>

    {#each agents.list as a (a.id)}
      {@const up = newer(a)}
      {@const authThread = agents.threads.find((t) => t.agent === a.id && (t.signInUrl || t.status === "signin" || t.signing))}
      {@const authUrl = safeWebUrl(authThread?.signInUrl)}
      <div class="mine" class:new={a.id === added}>
        <div class="names"><strong>{a.name}</strong>{#if a.version}<small>{a.version}</small>{/if}{#if authUrl}<small class="auth-badge" title="Sign-in URL was detected automatically">Sign-in detected</small>{:else if authThread}<small class="auth-badge" title="Sign-in prompt was detected automatically">Needs sign-in</small>{/if}<code title={line(a)}>{line(a)}</code>{#if said[a.id]}<span class="ok">{said[a.id]}</span>{:else if a.id === added}<span class="ok" role="status">Added. {project ? "When you write to it, weft handles sign-in prompts or opens the terminal." : "Open a project to start a thread with it."}</span>{/if}</div>
        <div class="does">
          {#if a.id === added && project}<button class="start" onclick={() => onstart(a.id)}>Start a thread</button>{/if}
          {#if agents.list.length > 1}<label><input type="radio" name="first" disabled={!!busy} checked={a.id === agents.first} onchange={(e) => { const el = e.currentTarget; act("first", () => agents.setFirst(a.id), a.id).then((ok) => { if (!ok) el.checked = a.id === agents.first; }); }} /> For new threads</label>{/if}
          {#if up}<button disabled={!!busy} onclick={() => act(a.id, () => agents.install(a.source!, a.id))}>{busy === a.id ? "Updating" : `Update to ${up.version}`}</button>{/if}
          <button disabled={!!busy} onclick={() => test(a)}>{busy === `try${a.id}` ? "Testing" : "Test"}</button>
          <button disabled={!!busy} onclick={() => edit(a)}>Edit</button>
          <button disabled={!!busy} onclick={() => remove(a)}>Remove</button>
        </div>
        <!-- svelte-ignore a11y_autofocus -->
        {#if removing === a.id}<div class="sure" role="alert"><span>Remove {a.name}? {a.secrets?.length ? "Its settings and secrets are deleted" : "Its settings are deleted"}.</span><button disabled={!!busy} onclick={() => remove(a)}>Remove it</button><button autofocus onclick={() => { if (wrong === removing) { problem = ""; wrong = ""; } removing = ""; }}>Keep it</button></div>{/if}
        {@render oops(a.id)}
      </div>
    {/each}

    {#if form}
      <form onsubmit={save}>
        <h2>{form.id ? `Edit ${form.name}` : "Your own agent"}</h2>
        <!-- svelte-ignore a11y_autofocus -->
        <label>Name<input bind:value={form.name} autofocus autocomplete="off" /></label>
        <label>Command<input class="mono" bind:value={form.command} placeholder="my-agent" spellcheck="false" autocomplete="off" /></label>
        <label>Arguments<input class="mono" bind:value={form.args} placeholder="--acp" spellcheck="false" autocomplete="off" /></label>
        <label>Variables, one per line<textarea class="mono" bind:value={form.env} placeholder="NAME=value" rows="2" spellcheck="false"></textarea></label>
        <div class="field">Secrets, kept in your system's key store
          {#each form.secrets as s, i (i)}
            <div class="secret"><input class="mono" aria-label="Name of the secret" bind:value={s.name} readonly={s.old} placeholder="API_KEY" spellcheck="false" autocomplete="off" /><input class="mono" type="password" aria-label="Value of {s.name || 'the secret'}" bind:value={s.value} placeholder={s.old ? "Unchanged" : "Value"} autocomplete="off" /><button type="button" class="icon" aria-label="Remove the secret {s.name}" onclick={() => form!.secrets.splice(i, 1)}><i aria-hidden="true" class="codicon codicon-close"></i></button></div>
          {/each}
          <button type="button" class="link" onclick={() => form!.secrets.push({ name: "", value: "", old: false })}>Add a secret</button>
        </div>
        {@render oops("save")}
        <div class="end"><button type="button" onclick={() => (form = null)}>Cancel</button><button class="go" disabled={!form.name.trim() || !form.command.trim() || !!busy} title={!form.name.trim() || !form.command.trim() ? "Name and Command are required" : ""}>Save</button></div>
      </form>
    {:else}
      <button class="own" onclick={() => edit()}><i aria-hidden="true" class="codicon codicon-add"></i>Add your own by its command</button>
      <h2>From the public list</h2>
      <input class="search" type="search" aria-label="Search agents" placeholder="Search agents" bind:value={search} />
      {#if !list}<p role="status"><i aria-hidden="true" class="codicon codicon-loading codicon-modifier-spin"></i> Reading the list</p>{:else if listProblem}<p role="alert">{listProblem}</p><button class="again" onclick={readList}>Try again</button>{:else if !shown.length}<p>No agent has “{search.trim()}” in its name or description. You can add your own by its command.</p>{/if}
      <ul>
        {#each shown as o (o.id)}
          <li class:open={chosen === o.id}>
            <button class="offer" aria-expanded={chosen === o.id} disabled={!!o.missing} onclick={() => { const next = chosen === o.id ? "" : o.id; if (!next && wrong === o.id) { problem = ""; wrong = ""; } chosen = next; }}><i aria-hidden="true" class="codicon codicon-chevron-{chosen === o.id ? 'down' : 'right'}" class:none={o.missing}></i><strong title={o.name}>{o.name}{#if agents.list.some((a) => a.source === o.id)}<small class="has">Added</small>{/if}</strong><span title={o.missing ?? o.about}>{o.missing ?? o.about}</span></button>
            {#if chosen === o.id}
              {@const website = safeWebUrl(o.website)}
              <div class="detail">
                <span>{o.version}{o.license ? `, ${o.license}` : ""}{#if website}, <a href={website} target="_blank" rel="noreferrer">{website.replace(/^https?:\/\/(www\.)?/, "")}</a>{/if}</span>
                {#if o.download}<span>Downloads <code>{o.download}</code>{o.checked ? ", and checks that it is what the list promises" : ""}</span>{/if}
                {#if !o.checked}<span class="warn">Its maker gives no checksum, so weft can't check the download.</span>{/if}
                <span>Runs <code>{o.runs}</code> on your computer, with your rights</span>
                <button class="go" disabled={!!busy} onclick={() => install(o)}>{busy === o.id ? "Adding" : `Add ${o.name}`}</button>
                {@render oops(o.id)}
              </div>
            {/if}
          </li>
        {/each}
      </ul>
      {#if rules.length}
        <h2>Agents may always do this here</h2>
        <ul class="rules">{#each rules as r (r)}<li><code>{ruleWords(r)}</code><button disabled={!!busy} onclick={() => act("rule", async () => { await agents.disallow(r); rules = await agents.allowed(); })}>Ask again</button></li>{/each}</ul>
        {@render oops("rule")}
      {/if}
    {/if}
  </div>
</section>

<style>
  .page { container-type: inline-size; }
  h1 { margin: 0; font-size: 22px; line-height: 28px; font-weight: 500; color: var(--ink-hi); }
  h2 { margin: 24px 0 8px; font-size: 13px; font-weight: 600; color: var(--ink-hi); }
  p { margin: 6px 0 16px; color: var(--ink-3); overflow-wrap: anywhere; }
  .problem { max-height: 160px; overflow: auto; padding: 8px 12px; background: var(--bad); color: var(--ink-hi); user-select: text; white-space: pre-wrap; overflow-wrap: anywhere; }
  .icon { display: grid; place-items: center; width: 26px; height: 26px; flex: none; border-radius: 2px; }
  .icon:hover { background: var(--hover-2); }
  .mine { display: flex; flex-wrap: wrap; align-items: center; gap: 8px 12px; padding: 10px 0; border-bottom: 1px solid var(--line); }
  .names { display: flex; flex: 1 1 240px; flex-wrap: wrap; align-items: baseline; gap: 2px 8px; min-width: 0; }
  .names code { flex-basis: 100%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; direction: rtl; text-align: left; }
  strong { font-weight: 600; color: var(--ink-hi); }
  small { font-size: 12px; color: var(--ink-3); }
  code { font: 12px/18px var(--mono); color: var(--ink); overflow-wrap: anywhere; user-select: text; }
  .mine code { color: var(--ink-3); }
  .ok { color: var(--lichen); }
  .auth-badge { padding: 1px 6px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--raised); color: var(--ink-2); font-size: 11px; font-weight: 500; line-height: 16px; }
  .does { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; }
  .mine > .problem { flex-basis: 100%; margin: 0; }
  .sure { display: flex; flex: 1 0 100%; flex-wrap: wrap; align-items: center; gap: 6px; padding: 6px 12px; background: var(--warn); color: var(--ink-hi); }
  .sure span { flex: 1 1 200px; }
  .does label { display: flex; align-items: center; gap: 5px; margin-right: 6px; }
  .does input { margin: 0; accent-color: var(--blue); }
  .does button, .rules button, .end button, .sure button, .again { min-height: 28px; padding: 0 12px; border: 1px solid var(--edge); border-radius: 2px; }
  .does button:hover:enabled, .rules button:hover:enabled, .end button:hover:enabled, .sure button:hover:enabled, .again:hover:enabled { background: var(--hover-2); border-color: var(--ink-hi); }
  button:disabled { opacity: 0.6; cursor: default; }
  .own { display: flex; align-items: center; min-height: 24px; gap: 6px; margin-top: 16px; color: var(--ink-hi); text-decoration: underline var(--edge); text-underline-offset: 3px; }
  .own:hover, .link:hover { text-decoration: underline; }
  .link { align-self: flex-start; min-height: 24px; color: var(--ink-hi); text-decoration: underline var(--edge); text-underline-offset: 3px; }
  form { display: flex; flex-direction: column; gap: 12px; margin-top: 16px; }
  form h2 { margin: 8px 0 0; }
  form label, .field { display: flex; flex-direction: column; gap: 4px; }
  input:not([type="radio"]), textarea { width: 100%; min-height: 28px; padding: 4px 8px; border: 1px solid var(--edge); border-radius: 2px; background: var(--field); color: var(--ink-hi); font: inherit; user-select: text; resize: vertical; }
  input::placeholder, textarea::placeholder { color: var(--ink-3); }
  .mono, input.mono:not([type="radio"]) { font: 12px/18px var(--mono); }
  input[readonly] { color: var(--ink-3) !important; }
  .secret { display: flex; gap: 6px; }
  .secret input { flex: 1; min-width: 0; }
  .end { display: flex; justify-content: flex-end; gap: 8px; }
  .end .go, .go { min-height: 28px; padding: 0 13px; border: 0; border-radius: 2px; background: var(--blue); color: var(--on); font-weight: 600; }
  .end .go:disabled, .go:disabled { opacity: 1; background: var(--over); color: var(--off); cursor: default; }
  .end .go:hover:enabled, .go:hover:enabled { background: var(--blue-hover); }
  ul { margin: 8px 0 0; padding: 0; list-style: none; }
  ul li { border-bottom: 1px solid var(--line); }
  .offer { display: flex; align-items: baseline; gap: 8px; width: 100%; min-height: 32px; padding: 6px 4px; text-align: left; }
  .offer:disabled { opacity: 1; }
  .offer:disabled strong { color: var(--ink-3); }
  .offer i { flex: none; align-self: flex-start; line-height: 18px; font-size: 14px; }
  .offer i.none { visibility: hidden; }
  .offer:hover:enabled { background: var(--hover); }
  .offer strong { flex: none; width: 160px; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-weight: 400; }
  .has { margin-left: 8px; color: var(--lichen); }
  .offer span { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ink-3); }
  .open .offer span { white-space: normal; }
  .detail { display: flex; flex-direction: column; align-items: flex-start; gap: 6px; padding: 2px 4px 14px 194px; color: var(--ink-3); }
  .detail .go { margin-top: 4px; }
  .detail a { overflow-wrap: anywhere; }
  a { color: var(--ink-hi); text-decoration: underline var(--edge); text-underline-offset: 3px; }
  .warn { color: var(--weld); }
  @container (max-width: 520px) { .offer { flex-wrap: wrap; row-gap: 0; } .offer strong { flex: 1; } .offer span { flex-basis: 100%; padding-left: 22px; } .detail { padding-left: 26px; } }
  .rules li { display: flex; align-items: center; justify-content: space-between; gap: 12px; padding: 6px 4px; }
  .rules li code { flex: 1; min-width: 0; }
  .rules li button { flex: none; }
</style>
