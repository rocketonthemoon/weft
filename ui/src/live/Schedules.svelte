<script lang="ts">
  // What the agents do by themselves at set times, in a tab beside the canvas.
  import { tick } from "svelte";
  import type { Agents } from "./agents.svelte.ts";
  import type { Run, Schedule } from "./agentTypes.ts";
  import { begun, dateOf, days, moment, often } from "./schedule.ts";
  import State from "./State.svelte";

  let { agents, list, draft = $bindable(), onthread, onsettings, onerror, onnote }: {
    agents: Agents; list: Schedule[]; draft: Schedule | null; // what is being written; it stays while another tab is in front
    onthread: (id: string) => void; onsettings: () => void; onerror: (e: unknown) => void; onnote: (s: string, brief?: boolean) => void;
  } = $props();

  let wrong = $state("");
  let busy = $state(false);
  let busyIds = $state<Record<number, boolean>>({});
  let sure = $state(0); // the one whose bin was pressed
  let past = $state(0); // the one whose runs show
  let form: HTMLFormElement | undefined = $state();
  const everyLabels: Record<Schedule["every"], string> = { once: "Once", hour: "Every hour", day: "Every day", weekdays: "Monday to Friday", week: "Every week", cron: "Custom cron" };
  const by = (id: string) => agents.list.find((a) => a.id === id)?.name ?? "Removed agent";
  const first = (text: string) => text.trim().split("\n")[0];

  async function write(x: Schedule) {
    wrong = "";
    draft = $state.snapshot(x) as Schedule;
    await tick();
    form?.querySelector("textarea")?.focus();
  }
  async function save(e: Event) {
    e.preventDefault();
    if (!draft || busy || !draft.text.trim() || (draft.every === "cron" && !draft.cron?.trim())) return;
    busy = true;
    wrong = "";
    const project = agents.project;
    try {
      const { id, text, agent, every, at, day, date, cron, maxRuns, target, by: creator, access } = $state.snapshot(draft) as Schedule;
      await agents.ask("POST", "/live/schedules", {
        id,
        text,
        agent: agents.list.some((a) => a.id === agent) ? agent : agents.first,
        every,
        at,
        day: Number(day),
        date,
        ...(every === "cron" ? { cron: (cron ?? "").trim() } : {}),
        ...(maxRuns !== undefined ? { maxRuns } : {}),
        ...(target ? { target } : {}),
        ...(creator ? { by: creator } : {}),
        ...(access ? { access } : {}),
      });
      if (agents.project === project) draft = null;
    } catch (err) {
      if (agents.project === project) wrong = err instanceof Error ? err.message : String(err);
    } finally {
      busy = false;
    }
  }
  async function act(x: Schedule, what: "run" | "pause" | "resume" | "delete") {
    if (busyIds[x.id]) return;
    sure = 0;
    busyIds = { ...busyIds, [x.id]: true };
    const project = agents.project;
    try {
      const { thread } = await agents.ask<{ thread: string }>("POST", "/live/schedules/do", { id: x.id, do: what });
      if (agents.project !== project) return;
      if (what === "delete" && draft?.id === x.id) draft = null;
      if (thread) onthread(thread);
      else if (what === "run") onnote("It could not start. Its runs say why.");
    } catch (e) {
      if (agents.project === project) onerror(e);
    } finally {
      const { [x.id]: _, ...rest } = busyIds;
      busyIds = rest;
    }
  }
  function esc(e: KeyboardEvent) {
    if (e.key !== "Escape" || e.defaultPrevented) return;
    if (sure) { e.stopPropagation(); sure = 0; }
    else if (draft) { e.stopPropagation(); draft = null; }
  }

  const thread = (r: Run) => agents.threads.find((t) => t.id === r.thread);
  const status = (r: Run) => thread(r)?.status;
  // An agent that rests is not always one that is done.
  const ended = (r: Run) => {
    const t = thread(r);
    return !t ? "Its thread was deleted" : t.goal ? "Stopped before the goal was reached" : t.failing?.length ? `Done, but ${t.failing.join(" and ")} failed` : t.halted ? "You stopped it" : "Done";
  };
  const how = (r: Run) => ({ starting: "Working", working: "Working", checking: "Working", asking: "Asks you", signin: "Wants you to sign in", broken: "Stopped with a problem", idle: ended(r) })[status(r) ?? "idle"];
  const ran = (r: Run) => (r.skipped ? `Skipped${r.times ? ` ${r.times} ${r.times === 1 ? "time" : "times"}` : ""}: ${r.skipped}` : `${how(r)}${r.late ? ", started late" : ""}`);
  const sign = (r?: Run) => (!r || r.skipped ? "loose" : ["asking", "signin"].includes(status(r) ?? "") ? "asks" : ["starting", "working", "checking"].includes(status(r) ?? "") ? "working" : status(r) === "broken" || thread(r)?.failing?.length ? "failed" : ended(r) === "Done" ? "done" : "loose");
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<section aria-label="Scheduled tasks" onkeydown={esc}>
  <div class="page">
    <div class="head"><h1>Scheduled tasks</h1>{#if agents.list.length && !draft && list.length}<button class="go" onclick={() => write(begun("", agents.first))}>New task</button>{/if}</div>
    <p>Your agent does these by itself, each time in a new thread, while weft is open with this project. It asks before anything risky. If weft was closed at the time, the task runs once when you are back.</p>

    {#if !agents.list.length}<button class="go" onclick={onsettings}>Add an agent</button>
    {:else if draft}
      <form bind:this={form} aria-label={draft.id ? "Change the task" : "New task"} onsubmit={save}>
        <label class="wide"><span>What should it do?</span><textarea spellcheck="false" rows="4" bind:value={draft.text} placeholder="Such as: look for packages with security warnings, and update them if the tests still pass" onkeydown={(e) => { if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) save(e); }}></textarea></label>
        <div class="fields">
          <label><span>How often</span><span class="sel-wrap"><select aria-label="How often" title={everyLabels[draft.every]} bind:value={draft.every}><option value="once">Once</option><option value="hour">Every hour</option><option value="day">Every day</option><option value="weekdays">Monday to Friday</option><option value="week">Every week</option><option value="cron">Custom cron</option></select><i aria-hidden="true" class="codicon codicon-chevron-down"></i></span></label>
          {#if draft.every === "cron"}<label><span>Cron expression</span><input type="text" aria-label="Cron expression" spellcheck="false" placeholder="0 9 * * 1-5" bind:value={draft.cron} /></label>{/if}
          {#if draft.every === "week"}<label><span>Day</span><span class="sel-wrap"><select aria-label="Day" title={days[draft.day]} bind:value={draft.day}>{#each [1, 2, 3, 4, 5, 6, 0] as d (d)}<option value={d}>{days[d]}</option>{/each}</select><i aria-hidden="true" class="codicon codicon-chevron-down"></i></span></label>{/if}
          {#if draft.every === "once"}<label><span>Date</span><input type="date" min={draft.id && draft.date && draft.date < dateOf(new Date()) ? undefined : dateOf(new Date())} bind:value={draft.date} /></label>{/if}
          {#if draft.every === "hour"}<label><span>Minutes past</span><span class="sel-wrap"><select aria-label="Minutes past" title={draft.at.slice(3)} value={draft.at.slice(3)} onchange={(e) => (draft!.at = `00:${e.currentTarget.value}`)}>{#each [...new Set([...Array.from({ length: 12 }, (_, i) => String(i * 5).padStart(2, "0")), draft.at.slice(3)])].sort() as m (m)}<option>{m}</option>{/each}</select><i aria-hidden="true" class="codicon codicon-chevron-down"></i></span></label>
          {:else if draft.every !== "cron"}<label><span>Time</span><input type="time" bind:value={draft.at} /></label>{/if}
          {#if agents.list.length > 1}<label><span>Agent</span><span class="sel-wrap"><select aria-label="Agent" title={agents.list.find((a) => a.id === draft!.agent)?.name ?? ""} bind:value={draft.agent}>{#each agents.list as a (a.id)}<option value={a.id}>{a.name}</option>{/each}</select><i aria-hidden="true" class="codicon codicon-chevron-down"></i></span></label>{/if}
        </div>
        {#if wrong}<p class="no" role="alert">{wrong}</p>{/if}
        <div class="acts"><button class="go" disabled={busy || !draft.text.trim() || (draft.every === "cron" && !draft.cron?.trim())}>{draft.id ? "Save" : "Schedule"}</button><button type="button" class="plain" onclick={() => (draft = null)}>Cancel</button></div>
      </form>
    {:else if !list.length}<button class="go" onclick={() => write(begun("", agents.first))}>New task</button>{/if}

    {#each list as x (x.id)}{@const r = x.runs[0]}{@const acting = !!busyIds[x.id]}
      <article aria-label={first(x.text)} class:off={!x.on}>
        <div class="line"><State is={sign(r)} /><h2 title={x.text}>{first(x.text)}</h2></div>
        <p>{often(x)}{agents.list.length > 1 || !agents.list.some((a) => a.id === x.agent) ? `, with ${by(x.agent)}` : ""}. {x.waits ? `Waits until this is done: ${first(x.waits)}.` : x.on && x.next ? `Next ${moment(x.next)}.` : x.why ? `Off: ${x.why}` : x.every === "once" && r ? "It is over." : "Paused."}</p>
        {#if r}<p>Last run {moment(r.due)}: {#if r.thread && status(r)}<button class="link" onclick={() => onthread(r.thread!)}>{ran(r)}</button>{:else}{ran(r)}{/if}{#if x.runs.length > 1}{" "}<button class="link" aria-expanded={past === x.id} onclick={() => (past = past === x.id ? 0 : x.id)}>{past === x.id ? "Hide the runs before" : "Show the runs before"}</button>{/if}</p>{/if}
        {#if past === x.id}<ul>{#each x.runs.slice(1) as o, i (i)}<li>{moment(o.due)}: {#if o.thread && status(o)}<button class="link" onclick={() => onthread(o.thread!)}>{ran(o)}</button>{:else}{ran(o)}{/if}</li>{/each}</ul>{/if}
        {#if sure === x.id}
          <!-- svelte-ignore a11y_autofocus -->
          <div class="acts" role="group" aria-label="Delete this task?"><span>Delete this task? Its threads stay.</span><button class="plain" disabled={acting} onclick={() => act(x, "delete")}>Delete</button><button class="plain" autofocus onclick={() => (sure = 0)}>Cancel</button></div>
        {:else}
          <div class="acts"><button class="plain" disabled={acting} onclick={() => act(x, "run")}>Run now</button>
            {#if x.on}<button class="plain" disabled={acting} onclick={() => act(x, "pause")}>Pause</button>{:else if x.next || x.every !== "once"}<button class="plain" disabled={acting} onclick={() => act(x, "resume")}>Resume</button>{/if}
            <button class="plain" disabled={acting} onclick={() => write(x)}>Edit</button><button class="plain" disabled={acting} onclick={() => (sure = x.id)}>Delete</button></div>
        {/if}
      </article>
    {/each}
  </div>
</section>

<style>
  section { position: absolute; inset: 0; overflow: auto; background: var(--bg); }
  .page { max-width: 760px; padding: 20px 32px 48px; }
  .head { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 12px; min-height: 28px; margin-bottom: 8px; }
  h1 { margin: 0; font-size: 22px; line-height: 28px; font-weight: 500; color: var(--ink-hi); overflow-wrap: anywhere; }
  h2 { margin: 0; overflow: hidden; font-size: inherit; font-weight: 600; color: var(--ink-hi); text-overflow: ellipsis; white-space: nowrap; }
  p { max-width: 70ch; margin: 0; color: var(--ink-3); overflow-wrap: anywhere; }
  .head + p { margin-bottom: 16px; }
  form, article { display: flex; flex-direction: column; gap: 6px; margin-top: 12px; padding: 14px 16px; background: var(--raised); }
  form { gap: 12px; }
  .line { display: flex; align-items: center; gap: 8px; min-width: 0; }
  .off h2 { color: var(--ink-3); }
  label { display: flex; flex-direction: column; gap: 4px; min-width: 0; max-width: 100%; }
  label span { color: var(--ink-3); }
  .sel-wrap { position: relative; display: flex; align-items: center; max-width: 100%; min-width: 0; }
  .sel-wrap > .codicon-chevron-down { position: absolute; right: 7px; font-size: 13px; color: var(--ink-2); pointer-events: none; }
  .fields { display: flex; flex-wrap: wrap; gap: 12px; }
  textarea, input, select { min-height: 28px; padding: 0 8px; border: 1px solid var(--edge); border-radius: 2px; background: var(--field); color: var(--ink-hi); font: inherit; user-select: text; }
  select { display: block; appearance: none; width: 100%; max-width: 100%; min-width: 0; height: 28px; line-height: 26px; padding: 0 24px 0 8px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; cursor: pointer; }
  select:hover { border-color: var(--ink-hi); }
  option { background: var(--over); }
  textarea { padding: 6px 8px; resize: vertical; }
  .acts { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; margin-top: 4px; }
  .acts span { flex: 1 0 100%; color: var(--ink-hi); }
  .plain, .go { height: 28px; padding: 0 12px; border: 1px solid var(--edge); border-radius: 2px; }
  .plain:hover:enabled { background: var(--hover-2); border-color: var(--ink-hi); }
  .plain:disabled { border-color: var(--edge-off); color: var(--off); cursor: default; }
  .go { border-color: var(--blue); background: var(--blue); color: var(--on); font-weight: 600; }
  .go:hover:enabled { background: var(--blue-hover); border-color: var(--blue-hover); }
  .go:disabled { opacity: 1; border-color: var(--over); background: var(--over); color: var(--off); cursor: default; }
  .link { color: var(--ink); text-decoration: underline var(--edge); text-underline-offset: 3px; }
  .link:hover { color: var(--ink-hi); }
  ul { margin: 0; padding: 0; color: var(--ink-3); list-style: none; }
  li { padding: 2px 0; }
  .no { color: var(--madder); }
</style>
