<script lang="ts">
  // Persistent Artifact tab: renders plans, reports, and structured markdown emitted or referenced by the agent,
  // with an interactive Proceed / Revise feedback gate when the artifact asks for confirmation.
  import { getContext, type ComponentProps } from "svelte";
  import type { Artifact } from "./artifacts.ts";
  import type { Process } from "./api.ts";
  import Says from "./Says.svelte";
  import State from "./State.svelte";

  let {
    artifacts,
    decisions,
    busy,
    onproceed,
    onrevise,
    onplan,
    onpropose,
    onnote,
    onerror,
  }: {
    artifacts: Artifact[];
    decisions: Record<string, "proceed" | "revise">;
    busy: boolean;
    onproceed: (artifact: Artifact) => void;
    onrevise: (artifact: Artifact, feedback: string, sendNow: boolean) => void;
    onplan?: (list: Process[]) => void;
    onpropose?: ComponentProps<typeof Says>["onpropose"];
    onnote: (s: string, brief?: boolean) => void;
    onerror: (e: unknown) => void;
  } = $props();

  const openFile = getContext<((path: string, line?: number) => void) | undefined>("file");
  let pickedId = $state("");
  let revising = $state(false);
  let feedback = $state("");

  const active = $derived(artifacts.find((a) => a.id === pickedId) ?? artifacts.at(-1) ?? null);
  const decision = $derived(active ? decisions[active.id] : undefined);
  const showGate = $derived(!!active && active.requestFeedback);
  const kindLabel: Record<Artifact["kind"], string> = { plan: "Plan", report: "Report", markdown: "Artifact" };

  $effect(() => {
    void active?.id;
    revising = false;
    feedback = "";
  });

  const copy = () => {
    if (!active) return;
    navigator.clipboard.writeText(active.body).then(() => onnote("Copied", true), onerror);
  };
</script>

<section class="artifact" aria-label="Artifact">
  {#if active}
    <div class="bar">
      <div class="bar-left">
        <span class="kind">{kindLabel[active.kind]}</span>
        <b title={active.title}>{active.title}</b>
        {#if active.path && openFile}
          <button class="file-btn" title="Open {active.path}" onclick={() => openFile(active.path!)}>
            <i aria-hidden="true" class="codicon codicon-go-to-file"></i><span>{active.path.split(/[\\/]/).at(-1)}</span>
          </button>
        {/if}
      </div>
      <div class="bar-right">
        {#if artifacts.length > 1}
          <select aria-label="Choose artifact" value={active.id} onchange={(e) => (pickedId = e.currentTarget.value)}>
            {#each artifacts as a (a.id)}
              <option value={a.id}>{kindLabel[a.kind]}: {a.title}</option>
            {/each}
          </select>
        {/if}
        <button class="act" onclick={copy}>Copy</button>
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
            <span class="gate-msg">Review this {active.kind} and choose whether to proceed or request revisions.</span>
            <div class="gate-acts">
              <button class="choose" onclick={() => (revising = !revising)}>{revising ? "Cancel" : "Revise"}</button>
              <button class="go" disabled={busy} title={busy ? "Wait until the agent finishes" : "Send Proceed to the thread"} onclick={() => onproceed(active)}>Proceed</button>
            </div>
          </div>
          {#if revising}
            <form class="revise-form" onsubmit={(e) => { e.preventDefault(); onrevise(active, feedback.trim(), true); revising = false; feedback = ""; }}>
              <textarea aria-label="Revision notes" placeholder="Describe what should be changed…" rows="3" bind:value={feedback}></textarea>
              <div class="revise-acts">
                <button type="button" class="choose" onclick={() => { onrevise(active, feedback.trim(), false); revising = false; feedback = ""; }}>Edit in composer</button>
                <button type="submit" class="go" disabled={busy || !feedback.trim()}>Send revision</button>
              </div>
            </form>
          {/if}
        {/if}
      </div>
    {/if}

    <div class="doc">
      <div class="doc-inner">
        <Says text={active.body} {onplan} {onpropose} />
      </div>
    </div>
  {:else}
    <div class="empty">
      <i aria-hidden="true" class="codicon codicon-book"></i>
      <h3>No artifact yet</h3>
      <p>Plans, reports, and structured markdown emitted or referenced by the agent appear here.</p>
    </div>
  {/if}
</section>

<style>
  .artifact { position: absolute; inset: 0; display: flex; flex-direction: column; background: var(--bg); }
  .bar { display: flex; align-items: center; justify-content: space-between; gap: 12px; flex: none; height: 40px; padding: 0 16px; border-bottom: 1px solid var(--line); }
  .bar-left { display: flex; align-items: center; gap: 10px; min-width: 0; }
  .bar-right { display: flex; align-items: center; gap: 10px; flex: none; }
  .kind { flex: none; padding: 1px 6px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--raised); color: var(--ink-2); font: 600 10.5px/16px var(--mono); text-transform: uppercase; letter-spacing: 0.03em; }
  b { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ink-hi); font-weight: 600; }
  .file-btn { display: inline-flex; align-items: center; gap: 4px; height: 22px; padding: 0 7px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--raised); color: var(--ink-2); font: 11.5px/18px var(--mono); }
  .file-btn:hover { color: var(--ink-hi); border-color: var(--ink-hi); }
  select { max-width: 220px; height: 26px; padding: 0 8px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--raised); color: var(--ink); font: 12px/24px Inter, system-ui, sans-serif; }
  .act { height: 26px; padding: 0 8px; border-radius: 2px; color: var(--ink-2); }
  .act:hover { background: var(--hover-2); color: var(--ink-hi); }
  .gate { display: flex; flex-direction: column; gap: 8px; flex: none; padding: 10px 16px; border-bottom: 1px solid var(--line-2); background: var(--over); }
  .gate.resolved { padding: 7px 16px; background: var(--raised); border-bottom-color: var(--line); color: var(--ink-2); font-size: 12px; }
  .gate-row { display: flex; flex-wrap: wrap; align-items: center; gap: 10px; }
  .gate-msg { flex: 1 1 200px; color: var(--ink-hi); }
  .gate-acts, .revise-acts { display: flex; align-items: center; gap: 6px; margin-left: auto; }
  .revise-form { display: flex; flex-direction: column; gap: 6px; }
  .revise-form textarea { width: 100%; min-height: 60px; padding: 7px 9px; border: 1px solid var(--edge-2); border-radius: 2px; background: var(--field); color: var(--ink-hi); font: inherit; resize: vertical; user-select: text; }
  .revise-form textarea:focus { border-color: var(--ink-hi); }
  .choose { height: 28px; padding: 0 12px; border: 1px solid var(--edge); border-radius: 2px; color: var(--ink); }
  .choose:hover { background: var(--hover-2); border-color: var(--ink-hi); color: var(--ink-hi); }
  .go { height: 28px; padding: 0 14px; border-radius: 2px; background: var(--blue); color: var(--on); font-weight: 600; }
  .go:hover:enabled { background: var(--blue-hover); }
  .go:disabled { opacity: 0.45; cursor: default; }
  .doc { flex: 1; min-height: 0; overflow: auto; padding: 20px 24px 36px; }
  .doc-inner { max-width: 76ch; margin: 0 auto; }
  .empty { flex: 1; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 8px; padding: 24px; text-align: center; color: var(--ink-3); }
  .empty i { font-size: 28px; color: var(--off); }
  .empty h3 { margin: 4px 0 0; font-size: 15px; font-weight: 600; color: var(--ink-hi); }
  .empty p { margin: 0; max-width: 40ch; }
</style>
