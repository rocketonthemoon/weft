<script lang="ts">
  // Persistent Artifact tab: renders plans, reports, and structured markdown emitted or referenced by the agent,
  // with an interactive Proceed / Revise feedback gate when the artifact asks for confirmation.
  import { getContext, onDestroy, untrack, type ComponentProps, type Snippet } from "svelte";
  import type { Artifact } from "./artifacts.ts";
  import type { Process } from "./api.ts";
  import Says from "./Says.svelte";
  import State from "./State.svelte";

  let {
    artifacts,
    decisions,
    thread = "",
    busy,
    onproceed,
    onrevise,
    onplan,
    onpropose,
    onnote,
    onerror,
    design,
  }: {
    artifacts: Artifact[];
    decisions: Record<string, "proceed" | "revise">;
    thread?: string;
    busy: boolean;
    onproceed: (artifact: Artifact) => void;
    onrevise: (artifact: Artifact, feedback: string, sendNow: boolean) => boolean | Promise<boolean> | void;
    onplan?: (list: Process[]) => void;
    onpropose?: ComponentProps<typeof Says>["onpropose"];
    onnote: (s: string, brief?: boolean) => void;
    onerror: (e: unknown) => void;
    design: Snippet<[string]>; // what a design looks like, from its file
  } = $props();

  const openFile = getContext<((path: string, line?: number) => void) | undefined>("file");
  let pickedId = $state("");
  let revising = $state(false);
  let feedback = $state("");
  let sendingRevise = $state(false);
  let copied = $state(false);
  let copyTimer = 0;
  let lastPendingId = "";
  let lastThread = "";
  onDestroy(() => clearTimeout(copyTimer));

  const active = $derived(artifacts.find((a) => a.id === pickedId) ?? artifacts.at(-1) ?? null);
  const decision = $derived(active ? decisions[active.id] : undefined);
  const showGate = $derived(!!active && active.requestFeedback);
  const kindLabel: Record<Artifact["kind"], string> = { plan: "Plan", report: "Report", markdown: "Artifact", design: "Design" };

  $effect(() => {
    const curThread = thread;
    if (curThread !== lastThread) {
      lastThread = curThread;
      pickedId = "";
      lastPendingId = "";
      revising = false;
      feedback = "";
      copied = false;
    }
  });

  $effect(() => {
    const newestPending = artifacts.findLast((a) => a.requestFeedback && !a.superseded);
    if (pickedId && !artifacts.some((a) => a.id === pickedId)) {
      pickedId = "";
    }
    if (newestPending && newestPending.id !== lastPendingId) {
      lastPendingId = newestPending.id;
      const drafting = untrack(() => revising && !!feedback.trim());
      if (!drafting) pickedId = "";
    } else if (!newestPending) {
      lastPendingId = "";
    }
  });

  $effect(() => {
    void active?.id;
    revising = false;
    feedback = "";
    copied = false;
  });

  async function submitRevise(target: Artifact, sendNow: boolean) {
    if (sendingRevise) return;
    if (sendNow && (busy || !feedback.trim())) return;
    sendingRevise = true;
    const notes = feedback.trim();
    try {
      const ok = await onrevise(target, notes, sendNow);
      if (ok && active?.id === target.id) {
        revising = false;
        feedback = "";
      }
    } finally {
      sendingRevise = false;
    }
  }

  const copy = () => {
    if (!active) return;
    navigator.clipboard.writeText(active.body).then(() => {
      copied = true;
      clearTimeout(copyTimer);
      copyTimer = window.setTimeout(() => (copied = false), 1600);
      onnote("Copied", true);
    }, onerror);
  };
</script>

<section class="artifact" aria-label="Artifact">
  {#if active}
    <div class="bar">
      <div class="bar-left">
        <span class="kind">{kindLabel[active.kind]}</span>
        <b title={active.title}>{active.title}</b>
        {#if active.path && openFile && active.kind !== "design"}
          <button class="file-btn" title="Open {active.path}" onclick={() => openFile(active.path!)}>
            <i aria-hidden="true" class="codicon codicon-go-to-file"></i><span>{active.path.split(/[\\/]/).at(-1)}</span>
          </button>
        {/if}
      </div>
      <div class="bar-right">
        {#if artifacts.length > 1}
          <div class="picker">
            <select aria-label="Choose artifact" title="{kindLabel[active.kind]}: {active.title}" value={active.id} onchange={(e) => (pickedId = e.currentTarget.value)}>
              {#each artifacts as a (a.id)}
                <option value={a.id}>{kindLabel[a.kind]}: {a.title}</option>
              {/each}
            </select>
            <i aria-hidden="true" class="codicon codicon-chevron-down"></i>
          </div>
        {/if}
        {#if active.kind !== "design"}<button class="act" class:ok={copied} onclick={copy}>{copied ? "Copied" : "Copy"}</button>{/if}
      </div>
    </div>

    {#if showGate}
      <div class="gate" class:resolved={!!decision || active.superseded} role="region" aria-label="Plan feedback">
        {#if decision}
          <div class="gate-row">
            <State is="done" />
            <span>{decision === "proceed" ? "Proceeded with this plan." : "Revision requested."}</span>
          </div>
        {:else if active.superseded}
          <div class="gate-row">
            <State is="done" />
            <span>Already answered in the thread.</span>
          </div>
        {:else}
          <div class="gate-row">
            <State is="asks" />
            <span class="gate-msg">Proceed with this {active.kind === "plan" ? "plan" : active.kind}?</span>
            <div class="gate-acts">
              <button class="choose" aria-expanded={revising} onclick={() => { if (!revising) { pickedId = active.id; revising = true; } else { revising = false; } }}>{revising ? "Cancel" : "Revise"}</button>
              <button class="go" disabled={busy || sendingRevise} title={busy ? "Wait until the agent finishes" : "Send Proceed to the thread"} onclick={() => onproceed(active)}>Proceed</button>
            </div>
          </div>
          {#if revising}
            <form class="revise-form" onsubmit={(e) => { e.preventDefault(); void submitRevise(active, true); }}>
              <textarea aria-label="Revision notes" placeholder="Describe what should be changed…" rows="3" bind:value={feedback} onkeydown={(e) => { if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); revising = false; } }}></textarea>
              <div class="revise-acts">
                <button type="button" class="choose" disabled={sendingRevise} onclick={() => void submitRevise(active, false)}>Edit in composer</button>
                <button type="submit" class="go" disabled={busy || sendingRevise || !feedback.trim()} title={busy ? "Wait until the agent finishes" : !feedback.trim() ? "Describe what should be changed first" : "Send revision to the thread"}>Send revision</button>
              </div>
            </form>
          {/if}
        {/if}
      </div>
    {/if}

    <div class="doc">
      {#if active.kind === "design"}{@render design(active.path!)}
      {:else}<div class="doc-inner">
        <Says text={active.body} {onplan} {onpropose} />
      </div>{/if}
    </div>
  {:else}
    <div class="empty">
      <i aria-hidden="true" class="codicon codicon-book"></i>
      <h3>No artifact yet</h3>
      <p>Plans, reports and mockups from your agent appear here. To get one, ask for it, such as “Show me two ideas for the menu”.</p>
    </div>
  {/if}
</section>

<style>
  .artifact { position: absolute; inset: 0; display: flex; flex-direction: column; background: var(--bg); }
  .bar { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 6px 12px; flex: none; min-height: 40px; padding: 6px 16px; border-bottom: 1px solid var(--line); }
  .bar-left { display: flex; align-items: center; gap: 10px; min-width: 0; flex: 1 1 200px; overflow: hidden; }
  .bar-right { display: flex; align-items: center; gap: 8px; flex: 0 1 auto; min-width: 0; max-width: 100%; }
  .kind { flex: none; padding: 1px 6px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--raised); color: var(--ink-2); font: 600 11px/16px var(--mono); }
  b { flex: 0 1 auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ink-hi); font-weight: 600; }
  .file-btn { display: inline-flex; align-items: center; gap: 4px; flex: 0 1 auto; min-width: 0; max-width: 100%; height: 22px; padding: 0 7px; overflow: hidden; border: 1px solid var(--line-2); border-radius: 2px; background: var(--raised); color: var(--ink-2); font: 11.5px/18px var(--mono); }
  .file-btn i { flex: none; }
  .file-btn span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .file-btn:hover { color: var(--ink-hi); border-color: var(--ink-hi); }
  .picker { position: relative; display: flex; align-items: center; flex: 0 1 200px; min-width: 110px; max-width: 100%; }
  .picker > .codicon-chevron-down { position: absolute; right: 7px; font-size: 13px; color: var(--ink-2); pointer-events: none; }
  select { display: block; appearance: none; width: 100%; min-width: 0; height: 26px; padding: 0 24px 0 8px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; border: 1px solid var(--edge); border-radius: 2px; background: var(--field); color: var(--ink-hi); font: inherit; font-size: 12px; line-height: 24px; cursor: pointer; }
  select:hover { border-color: var(--ink-hi); color: var(--ink-hi); }
  option { background: var(--over); }
  .act { flex: none; height: 26px; padding: 0 8px; border-radius: 2px; color: var(--ink-2); white-space: nowrap; }
  .act:hover { background: var(--hover-2); color: var(--ink-hi); }
  .act.ok { color: var(--lichen); }
  .gate { display: flex; flex-direction: column; gap: 8px; flex: none; padding: 16px 16px 10px; border-bottom: 1px solid var(--line-2); background: linear-gradient(var(--weld), var(--weld)) 0 1px / 100% 1px no-repeat, linear-gradient(var(--weld), var(--weld)) 0 4px / 100% 1px no-repeat, linear-gradient(var(--weld), var(--weld)) 0 7px / 100% 1px no-repeat, var(--over); }
  .gate.resolved { padding: 7px 16px; background: var(--raised); border-bottom-color: var(--line); color: var(--ink-2); font-size: 12px; }
  .gate-row { display: flex; flex-wrap: wrap; align-items: center; gap: 10px; }
  .gate-msg { flex: 1 1 200px; color: var(--ink-hi); }
  .gate-acts, .revise-acts { display: flex; align-items: center; gap: 6px; margin-left: auto; }
  .revise-form { display: flex; flex-direction: column; gap: 6px; }
  .revise-form textarea { width: 100%; min-height: 60px; padding: 7px 9px; border: 1px solid var(--edge-2); border-radius: 2px; background: var(--field); color: var(--ink-hi); font: inherit; resize: vertical; user-select: text; }
  .revise-form textarea:focus { border-color: var(--ink-hi); }
  .choose { height: 28px; padding: 0 12px; border: 1px solid var(--edge); border-radius: 2px; color: var(--ink); }
  .choose:hover:enabled { background: var(--hover-2); border-color: var(--ink-hi); color: var(--ink-hi); }
  .choose:disabled { border-color: var(--edge-off); color: var(--off); cursor: default; }
  .go { height: 28px; padding: 0 14px; border-radius: 2px; background: var(--blue); color: var(--on); font-weight: 600; }
  .go:hover:enabled { background: var(--blue-hover); }
  .go:disabled { opacity: 1; background: var(--over); color: var(--off); cursor: default; }
  .doc { flex: 1; min-height: 0; overflow: auto; padding: 20px 24px 36px; }
  .doc-inner { max-width: 72ch; margin: 0 auto; }
  .empty { flex: 1; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 8px; padding: 24px; text-align: center; color: var(--ink-3); }
  .empty i { font-size: 28px; color: var(--off); }
  .empty h3 { margin: 4px 0 0; font-size: 15px; font-weight: 600; color: var(--ink-hi); }
  .empty p { margin: 0; max-width: 40ch; }
</style>
