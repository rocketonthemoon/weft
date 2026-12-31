<script lang="ts">
  // The places on the pages that go with a message, each with its picture. Their numbers are also on the pages.
  import type { Mark, Picture } from "./agentTypes.ts";

  let { list, onremove, onsketch, sketching = null }: { list: Mark[]; onremove?: (m: Mark) => void; onsketch?: (m: Mark) => void; sketching?: number | null } = $props();
  let all = $state<HTMLElement>();
  let had = 0;
  $effect(() => { // the new one is in sight
    if (onremove && list.length > had && all) all.scrollTop = all.scrollHeight;
    had = list.length;
  });
  const src = (p: Picture) => `data:${p.mime};base64,${p.data}`;
  const file = (s: string) => s.slice(s.lastIndexOf("/") + 1);
</script>

<ul class="marks" class:open={!!onremove} bind:this={all} aria-label="Marked places">
  {#each list as m, i (m)}
    <li title={[m.page, m.element, m.source].filter(Boolean).join("\n")}>
      <span class="picture" aria-busy={onremove && !m.image ? true : undefined}>{#if m.image}<img src={src(m.image)} alt="" />{:else if onremove}<i aria-hidden="true" class="codicon codicon-loading codicon-modifier-spin"></i>{/if}</span>
      <span class="what"><strong>{#if list.length > 1}<b>{i + 1}</b>{/if}<span>{m.label || "Area"}</span></strong><small>{m.source ? `${file(m.source)} · ${m.page}` : m.page}</small></span>
      {#if onsketch && m.key && m.at}<button class:on={sketching === m.key} class:has={!!m.sketch?.length} aria-pressed={sketching === m.key} aria-label={sketching === m.key ? `Finish sketching on ${m.label || "the area"}` : m.sketch?.length ? `Edit sketch on ${m.label || "the area"}` : `Sketch on ${m.label || "the area"}`} title={sketching === m.key ? "Done sketching (Esc)" : m.sketch?.length ? "Edit sketch" : "Sketch on area"} onclick={() => onsketch(m)}><i aria-hidden="true" class="codicon codicon-edit"></i></button>{/if}
      {#if onremove}<button aria-label="Remove {m.label || 'the area'}" title="Remove" onclick={() => onremove(m)}><i aria-hidden="true" class="codicon codicon-close"></i></button>{/if}
    </li>
  {/each}
</ul>

<style>
  .marks { display: flex; flex-direction: column; gap: 3px; margin: 0; padding: 0; list-style: none; }
  .open { max-height: min(160px, 22vh); overflow-y: auto; } /* room for the words, however many there are */
  li { display: flex; flex: none; align-items: center; gap: 10px; min-height: 48px; padding: 4px; background: var(--over); }
  .picture { display: grid; place-items: center; flex: none; width: 64px; height: 40px; overflow: hidden; background: var(--canvas, var(--table)); }
  .picture i { color: var(--ink-3); font-size: 14px; }
  img { display: block; width: 100%; height: 100%; object-fit: cover; object-position: 0 50%; } /* of a long line, how it begins */
  .what { display: flex; flex: 1; flex-direction: column; min-width: 0; }
  strong { display: flex; align-items: center; gap: 6px; font-weight: 600; color: var(--ink-hi); }
  strong span, small { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  small { font: 12px/18px var(--mono); color: var(--ink-3); }
  b { display: grid; place-items: center; flex: none; width: 16px; height: 16px; background: var(--blue); color: var(--on); font-size: 11px; font-weight: 600; }
  button { display: grid; place-items: center; flex: none; width: 24px; height: 24px; border-radius: 2px; }
  button:hover { background: var(--hover-2); }
  button.has { color: #ef4444; }
  button.on { background: var(--blue); color: var(--on); }
  button.on:hover { background: var(--blue-hover); color: var(--on); }
</style>
