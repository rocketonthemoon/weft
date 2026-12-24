<script lang="ts">
  import { onMount, tick } from "svelte";
  import { offers, tryAgent, type Agent, type Agents, type Offer } from "./agents.svelte.ts";
  import { ruleWords } from "./steps.ts";

  let { agents, project, onstart, onclose }: { agents: Agents; project: boolean; onstart: (agent: string) => void; onclose: () => void } = $props();

  let list = $state.raw<Offer[] | null>(null);
  let listProblem = $state("");
  let search = $state("");
  let chosen = $state("");
  let busy = $state("");
  let problem = $state("");
  let said = $state<Record<string, string>>({});
  let rules = $state.raw<string[]>([]);
  // The agent that is being written or changed. Variables are lines, because that is how people have them.
  let form = $state<{ id: string; name: string; command: string; args: string; env: string; secrets: { name: string; value: string; old: boolean }[]; source?: string; version?: string } | null>(null);

  const shown = $derived((list ?? []).filter((o) => `${o.name} ${o.about}`.toLowerCase().includes(search.trim().toLowerCase())));
  const newer = (a: Agent) => list?.find((o) => o.id === a.source && a.version && o.version !== a.version && !o.missing);

  onMount(() => {
    offers().then((l) => (list = l), (e) => { listProblem = e.message; list = []; });
    if (project) agents.allowed().then((r) => (rules = r), () => {});
  });

  async function act(what: string, fn: () => Promise<unknown>) {
    busy = what;
    problem = "";
    try {
      await fn();
      return true;
    } catch (e) {
      problem = e instanceof Error ? e.message : String(e);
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
    form = a
      ? { id: a.id, name: a.name, command: a.command, args: line({ ...a, command: "" }).trim(), env: Object.entries(a.env ?? {}).map(([k, v]) => `${k}=${v}`).join("\n"), secrets: (a.secrets ?? []).map((name) => ({ name, value: "", old: true })), source: a.source, version: a.version }
      : { id: "", name: "", command: "", args: "", env: "", secrets: [] };
  }

  async function save(e: SubmitEvent) {
    e.preventDefault();
    const f = form!;
    const env: Record<string, string> = {};
    for (const l of f.env.split("\n")) if (l.trim()) env[l.split("=")[0].trim()] = l.includes("=") ? l.slice(l.indexOf("=") + 1) : "";
    const secrets = f.secrets.filter((s) => s.name.trim());
    const ok = await adding("save", () => agents.save({ id: f.id, name: f.name, command: f.command, args: words(f.args), env, secrets: secrets.map((s) => s.name.trim()), source: f.source, version: f.version }, Object.fromEntries(secrets.map((s) => [s.name.trim(), s.value]))));
    if (ok) form = null;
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
  const test = (a: Agent) => act(`try${a.id}`, async () => { said[a.id] = ""; said[a.id] = `Works. It calls itself ${(await tryAgent(a.id)).name}.`; });
</script>

<svelte:window onkeydown={(e) => e.key === "Escape" && !form && !chosen && onclose()} />

<section class="settings" aria-label="Agent settings">
  <div class="page" bind:this={page}>
    <header><h1>Agents</h1><button class="icon" aria-label="Close the settings" title="Close" onclick={onclose}><i aria-hidden="true" class="codicon codicon-close"></i></button></header>
    <p>weft works with any agent that speaks the Agent Client Protocol. It adds none by itself, and a project can't add one either.</p>
    {#if problem}<p class="problem" role="alert">{problem}</p>{/if}

    {#each agents.list as a (a.id)}
      {@const up = newer(a)}
      <div class="mine" class:new={a.id === added}>
        <div class="names"><strong>{a.name}</strong>{#if a.version}<small>{a.version}</small>{/if}<code title={line(a)}>{line(a)}</code>{#if said[a.id]}<span class="ok">{said[a.id]}</span>{:else if a.id === added}<span class="ok" role="status">Added.</span>{/if}</div>
        <div class="does">
          {#if a.id === added && project}<button class="start" onclick={() => onstart(a.id)}>Start a thread</button>{/if}
          {#if agents.list.length > 1}<label><input type="radio" name="first" checked={a.id === agents.first} onchange={() => act("first", () => agents.setFirst(a.id))} /> For new threads</label>{/if}
          {#if up}<button disabled={!!busy} onclick={() => act(a.id, () => agents.install(a.source!, a.id))}>{busy === a.id ? "Updating" : `Update to ${up.version}`}</button>{/if}
          <button disabled={!!busy} onclick={() => test(a)}>{busy === `try${a.id}` ? "Testing" : "Test"}</button>
          <button onclick={() => edit(a)}>Edit</button>
          <button disabled={!!busy} onclick={() => act("remove", () => agents.remove(a.id))}>Remove</button>
        </div>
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
        <div class="end"><button type="button" onclick={() => (form = null)}>Cancel</button><button class="go" disabled={!form.name.trim() || !form.command.trim() || !!busy}>Save</button></div>
      </form>
    {:else}
      <button class="own" onclick={() => edit()}><i aria-hidden="true" class="codicon codicon-add"></i>Add your own by its command</button>
      <h2>From the public list</h2>
      <input class="search" type="search" aria-label="Search agents" placeholder="Search agents" bind:value={search} />
      {#if !list}<p>Reading the list</p>{:else if listProblem}<p role="alert">{listProblem}</p>{:else if !shown.length}<p>No agent is called that.</p>{/if}
      <ul>
        {#each shown as o (o.id)}
          <li class:open={chosen === o.id}>
            <button class="offer" aria-expanded={chosen === o.id} disabled={!!o.missing} onclick={() => (chosen = chosen === o.id ? "" : o.id)}><strong>{o.name}{#if agents.list.some((a) => a.source === o.id)}<small class="has">Added</small>{/if}</strong><span>{o.missing ?? o.about}</span></button>
            {#if chosen === o.id}
              <div class="detail">
                <span>{o.version}{o.license ? `, ${o.license}` : ""}{#if o.website}, <a href={o.website} target="_blank" rel="noreferrer">{o.website.replace(/^https?:\/\/(www\.)?/, "")}</a>{/if}</span>
                {#if o.download}<span>Downloads <code>{o.download}</code>{o.checked ? ", and checks that it is what the list promises" : ""}</span>{/if}
                {#if !o.checked}<span class="warn">Its maker gives no checksum, so weft can't check the download.</span>{/if}
                <span>Runs <code>{o.runs}</code> on your computer, with your rights</span>
                <button class="go" disabled={!!busy} onclick={() => install(o)}>{busy === o.id ? "Adding" : `Add ${o.name}`}</button>
              </div>
            {/if}
          </li>
        {/each}
      </ul>
      {#if rules.length}
        <h2>Always allowed in this project</h2>
        <ul class="rules">{#each rules as r (r)}<li><code>{ruleWords(r)}</code><button onclick={() => act("rule", async () => { await agents.disallow(r); rules = await agents.allowed(); })}>Ask again</button></li>{/each}</ul>
      {/if}
    {/if}
  </div>
</section>

<style>
  .settings { position: absolute; inset: 0; z-index: 4; overflow: auto; background: var(--bg); }
  .page { max-width: 720px; margin: 0 auto; padding: 24px 24px 48px; }
  header { display: flex; align-items: center; justify-content: space-between; }
  h1 { margin: 0; font-size: 20px; line-height: 28px; font-weight: 400; color: var(--ink-hi); }
  h2 { margin: 24px 0 8px; font-size: 13px; font-weight: 600; color: var(--ink-hi); }
  p { margin: 6px 0 16px; color: var(--ink-3); }
  .problem { padding: 8px 12px; background: #3a1d1d; color: var(--ink-hi); user-select: text; white-space: pre-wrap; overflow-wrap: anywhere; }
  .icon { display: grid; place-items: center; width: 26px; height: 26px; flex: none; border-radius: 5px; }
  .icon:hover { background: rgb(90 93 94 / 31%); }
  .mine { display: flex; align-items: center; gap: 12px; padding: 10px 0; border-bottom: 1px solid var(--line); }
  .names { display: flex; flex: 1; flex-wrap: wrap; align-items: baseline; gap: 2px 8px; min-width: 0; }
  .names code { flex-basis: 100%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  strong { font-weight: 600; color: var(--ink-hi); }
  small { font-size: 12px; color: var(--ink-3); }
  code { font: 12px/18px var(--mono); color: var(--ink); overflow-wrap: anywhere; user-select: text; }
  .mine code { color: var(--ink-3); }
  .ok { color: #73c991; }
  .does { display: flex; align-items: center; gap: 6px; flex: none; }
  .does label { display: flex; align-items: center; gap: 5px; margin-right: 6px; }
  .does input { margin: 0; accent-color: var(--blue); }
  .does button, .rules button, .end button { min-height: 24px; padding: 0 10px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--field); }
  .does button:hover:enabled, .rules button:hover, .end button:hover:enabled { background: var(--line-2); }
  button:disabled { opacity: 0.6; cursor: default; }
  .own { display: flex; align-items: center; gap: 6px; margin-top: 16px; color: #4daafc; }
  .own:hover, .link:hover { text-decoration: underline; }
  .link { align-self: flex-start; color: #4daafc; }
  form { display: flex; flex-direction: column; gap: 12px; margin-top: 16px; }
  form h2 { margin: 8px 0 0; }
  form label, .field { display: flex; flex-direction: column; gap: 4px; }
  input:not([type="radio"]), textarea { width: 100%; min-height: 28px; padding: 4px 8px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--field); color: var(--ink-hi); font: inherit; user-select: text; resize: vertical; }
  input::placeholder, textarea::placeholder { color: var(--ink-3); }
  .mono, input.mono:not([type="radio"]) { font: 12px/18px var(--mono); }
  input[readonly] { color: var(--ink-3) !important; }
  .secret { display: flex; gap: 6px; }
  .end { display: flex; justify-content: flex-end; gap: 8px; }
  .end .go, .go { min-height: 26px; padding: 0 12px; border: 0; border-radius: 2px; background: var(--blue); color: #fff; }
  .end .go:hover:enabled, .go:hover:enabled { background: var(--blue-hover); }
  ul { margin: 8px 0 0; padding: 0; list-style: none; }
  ul li { border-bottom: 1px solid var(--line); }
  .offer { display: flex; align-items: baseline; gap: 12px; width: 100%; min-height: 32px; padding: 6px 4px; text-align: left; }
  .offer:hover:enabled { background: var(--hover); }
  .offer strong { flex: none; width: 160px; font-weight: 400; }
  .has { margin-left: 8px; color: #73c991; }
  .start { color: #4daafc; }
  .offer span { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ink-3); }
  .open .offer span { white-space: normal; }
  .detail { display: flex; flex-direction: column; align-items: flex-start; gap: 6px; padding: 2px 4px 14px 176px; color: var(--ink-3); }
  .detail .go { margin-top: 4px; }
  a { color: #4daafc; }
  .warn { color: #e2c08d; }
  .rules li { display: flex; align-items: center; justify-content: space-between; gap: 12px; padding: 6px 4px; }
</style>
