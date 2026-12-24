<script lang="ts">
  import { ruleWords, setWebKey, webKey, type Agents, type HandGroup } from "./agents.svelte.ts";
  import * as core from "./api.ts";
  import { size } from "./history.ts";

  let { agents, project, version, newer, prefs, id, onprefs, onagents, onrun, onerror }: { agents: Agents; project: string; version: string; newer: string; prefs: core.Prefs; id: number; onprefs: (p: core.Prefs) => void; onagents: () => void; onrun: () => void; onerror: (e: unknown) => void } = $props();
  let rules = $state.raw<string[]>([]);
  $effect(() => { if (project) { void agents.thread?.status; agents.allowed().then((r) => (rules = r), onerror); } });
  let can = $state.raw<HandGroup[]>([]);
  $effect(() => { if (project) agents.hands().then((g) => (can = g), onerror); });
  const turn = async (id: string, on: boolean) => { try { can = await agents.setHands(id, on); } catch (e) { can = [...can]; onerror(e); } };
  let hasKey = $state(false);
  let key = $state("");
  $effect(() => { webKey().then((r) => (hasKey = r.key), onerror); });
  const saveKey = async (value: string) => { hasKey = (await setWebKey(value)).key; key = ""; };
  let kept = $state(-1);
  let sure = $state(false);
  const past = <T>(what: string) => core.call<T>("POST", `/live/history/${what}?project=${id}`, {});
  const measure = () => past<{ size: number }>("size").then((r) => (kept = r.size));
  $effect(() => { if (id) measure().catch(onerror); });
  const clear = async () => { sure = false; await past("clear"); await measure(); };
  const forget = async (r: string) => { await agents.disallow(r); rules = await agents.allowed(); };
</script>

<h2>Settings</h2>
<h3>Agents</h3>
{#each agents.list as a (a.id)}<div class="row"><i aria-hidden="true" class="codicon codicon-sparkle"></i><span>{a.name}</span>{#if agents.list.length > 1 && a.id === agents.first}<small>For new threads</small>{/if}</div>
{:else}<p>No agent is added yet.</p>{/each}
<button class="plain" onclick={onagents}>{agents.list.length ? "Add or edit agents" : "Add an agent"}</button>

<h3>Notifications</h3>
<label><input type="checkbox" checked={prefs.tell} onchange={(e) => onprefs({ ...prefs, tell: e.currentTarget.checked })} /><span>Tell me when an agent asks something or is done, or when the app stops<small>Only while weft is not in front.</small></span></label>

<h3>Web search for agents</h3>
<p>What an agent searches or reads on the web with weft goes to Exa (exa.ai), a search service, and nothing else about you or your project. It is free up to a limit. An agent's own web search does not go through weft.</p>
{#if hasKey}<p>Your own key is saved in the key store of this computer.</p><button class="plain" onclick={() => saveKey("").catch(onerror)}>Remove the key</button>
{:else}<form onsubmit={(e) => { e.preventDefault(); saveKey(key).catch(onerror); }}><input type="password" autocomplete="off" aria-label="Your own Exa key" placeholder="Your own Exa key, if you have one" bind:value={key} /><button class="plain" disabled={!key.trim()}>Save</button></form>{/if}

{#if project}
  <h3>{project}</h3>
  <button class="plain" onclick={onrun}>What weft runs</button>
  <p>What agents can do in weft, in this project:</p>
  {#each can as g (g.id)}<label><input type="checkbox" checked={g.on} onchange={(e) => turn(g.id, e.currentTarget.checked)} /><span>{g.name}<small>{g.about}</small></span></label>{/each}
  <p>They still have their own ways to work with files and commands. How much they may do without asking you is a choice in each thread.</p>
  {#if rules.length}
    <p>Agents may always do this here:</p>
    {#each rules as r (r)}<div class="row"><code title={ruleWords(r)}>{ruleWords(r)}</code><button class="icon" aria-label="Ask again before: {ruleWords(r)}" title="Ask again" onclick={() => forget(r).catch(onerror)}><i aria-hidden="true" class="codicon codicon-close"></i></button></div>{/each}
  {/if}
  <p>Earlier versions of files that you or agents changed in weft are kept on this computer: {kept < 0 ? "…" : size(kept)}. weft never deletes them by itself.</p>
  {#if sure}<p class="warn">Delete all earlier versions of {project}? The files themselves stay as they are. This can't be taken back.</p>
    <button class="plain" onclick={() => clear().catch(onerror)}>Delete them</button><button class="plain next" onclick={() => (sure = false)}>Keep them</button>
  {:else if kept > 0}<button class="plain" onclick={() => (sure = true)}>Delete earlier versions</button>{/if}
{/if}
<h3>This version</h3>
<p>weft {version}</p>
{#if newer}<p>Version {newer} is there. Your settings and projects stay when you install it.</p><button class="plain" onclick={() => core.shell?.getNewer()}>Get weft {newer}</button>{/if}
<label><input type="checkbox" checked={prefs.look} onchange={(e) => onprefs({ ...prefs, look: e.currentTarget.checked })} /><span>Look for a newer version at the start<small>weft asks GitHub, and says nothing about you or your projects.</small></span></label>

<style>
  h2 { margin: 0; padding: 0 20px; font-size: 11px; font-weight: 700; line-height: 35px; }
  h3 { margin: 10px 0 0; padding: 8px 20px 4px; border-top: 1px solid var(--line); overflow: hidden; text-overflow: ellipsis; font-size: 11px; font-weight: 700; }
  h2 + h3 { margin-top: 0; border-top: 0; padding-top: 0; }
  p { margin: 0; padding: 4px 20px; color: var(--ink-3); }
  .row { display: flex; align-items: center; gap: 6px; min-height: 24px; padding: 0 12px 0 20px; }
  .row i { font-size: 14px; }
  .row > span, code { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  code { font: 12px/18px var(--mono); }
  small { font-size: 12px; color: var(--ink-3); }
  .plain { height: 26px; margin: 6px 20px; padding: 0 10px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--field); }
  .next { margin-left: 0; }
  form { display: flex; align-items: center; padding: 6px 12px 0 20px; gap: 6px; }
  form input { flex: 1; min-width: 0; height: 26px; padding: 0 8px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--field); color: var(--ink); font: inherit; }
  form .plain { margin: 0; }
  .plain:disabled { opacity: 0.5; }
  .warn { color: var(--ink-hi); }
  .plain:hover { background: var(--line-2); }
  label { display: flex; align-items: flex-start; gap: 8px; padding: 4px 12px 4px 20px; }
  label input { flex: none; margin: 3px 0 0; accent-color: var(--blue); }
  label small { display: block; }
  .icon { display: grid; place-items: center; width: 22px; height: 22px; flex: none; border-radius: 5px; }
  .icon:hover { background: rgb(90 93 94 / 31%); }
</style>
