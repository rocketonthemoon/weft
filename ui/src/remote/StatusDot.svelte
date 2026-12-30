<script lang="ts">
  // Canonical weft loom-state indicator reusing ui/src/live/State.svelte.
  import State, { type How } from "../live/State.svelte";

  let { status, label = "" }: { status: string; label?: string } = $props();

  const how = $derived<How>(
    status === "working" || status === "starting" || status === "checking"
      ? "working"
      : status === "asking" || status === "signin"
        ? "asks"
        : status === "broken" || status === "failed"
          ? "failed"
          : status === "review"
            ? "review"
            : status === "runs"
              ? "runs"
              : status === "loose"
                ? "loose"
                : "done",
  );

  const text = $derived(
    label ||
      {
        working: "Working",
        asks: "Asking",
        failed: "Broken",
        review: "Review",
        runs: "Running",
        loose: "Idle",
        done: "Idle",
      }[how],
  );
</script>

<span class="loom-state" role="img" aria-label={text} title={text}>
  <State is={how} />
</span>

<style>
  .loom-state {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    flex: none;
    width: 25px;
    height: 12px;
  }
</style>
