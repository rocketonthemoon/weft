<script lang="ts">
  // Compact geometric status indicator matching weft's Over-and-Under status palette.
  let { status, label = "" }: { status: string; label?: string } = $props();

  const kind = $derived(
    status === "working" || status === "starting" || status === "checking"
      ? "working"
      : status === "asking" || status === "signin"
        ? "asking"
        : status === "broken" || status === "failed"
          ? "broken"
          : status === "done"
            ? "done"
            : "idle",
  );
  const text = $derived(
    label ||
      {
        working: "Working",
        asking: "Asking",
        broken: "Broken",
        done: "Done",
        idle: "Idle",
      }[kind],
  );
</script>

<span class="sdot {kind}" role="img" aria-label={text} title={text}></span>

<style>
  .sdot {
    display: inline-block;
    flex: none;
    width: 8px;
    height: 8px;
    border-radius: 1px;
    border: 1px solid currentColor;
    background: transparent;
  }

  .working {
    color: var(--orchil);
    background: var(--orchil);
    animation: pulse-work 1.4s ease-in-out infinite;
  }

  .asking {
    color: var(--weld);
    background: var(--weld);
    animation: pulse-work 1.1s ease-in-out infinite;
  }

  .broken {
    color: var(--madder);
    background: var(--madder);
  }

  .done {
    color: var(--lichen);
    background: var(--lichen);
  }

  .idle {
    color: var(--off);
    background: transparent;
  }

  @keyframes pulse-work {
    0%,
    100% {
      opacity: 1;
    }
    50% {
      opacity: 0.4;
    }
  }

  @media (prefers-reduced-motion: reduce) {
    .working,
    .asking {
      animation: none;
    }
  }
</style>
