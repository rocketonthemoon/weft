<script lang="ts">
  // The places on the pages that go with a message, each with its picture. Their numbers are also on the pages.
  import type { Mark, Picture } from "./agentTypes.ts";
  import NotePopover from "./NotePopover.svelte";
  import { noteLine } from "./markNotes.ts";

  // onnote: the person can write a note beside each place, which goes to the agent with it.
  let { list, onremove, onnote, onsketch, sketching = null }: { list: Mark[]; onremove?: (m: Mark) => void; onnote?: (m: Mark, note: string) => void; onsketch?: (m: Mark) => void; sketching?: number | null } = $props();
  let noting = $state.raw<{ id: number; m: Mark; n: number; anchor: { left: number; top: number; right: number; bottom: number }; back: HTMLElement } | null>(null);
  let notes = 0;
  function note(e: MouseEvent, m: Mark, n: number) {
    const back = e.currentTarget as HTMLElement;
    const r = back.getBoundingClientRect();
    noting = { id: ++notes, m, n, anchor: { left: r.left, top: r.top, right: r.right, bottom: r.bottom }, back };
  }
  function closed() { const back = noting?.back; noting = null; if (back?.isConnected) back.focus(); }
  $effect(() => { if (noting && !list.includes(noting.m)) noting = null; }); // the place was taken out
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
    <li title={[m.page, m.element, m.source, m.note && `Note: ${noteLine(m.note, 300)}`].filter(Boolean).join("\n")}>
      <span class="picture" aria-busy={onremove && !m.image ? true : undefined}>{#if m.image}<img src={src(m.image)} alt="" />{:else if onremove}<i aria-hidden="true" class="codicon codicon-loading codicon-modifier-spin"></i>{/if}</span>
      <span class="what"><strong>{#if list.length > 1}<b>{i + 1}</b>{/if}<span>{m.label || "Area"}</span></strong><small>{m.source ? `${file(m.source)} · ${m.page}` : m.page}</small>{#if m.note}<small class="said"><i aria-hidden="true" class="codicon codicon-note"></i><span>{noteLine(m.note)}</span></small>{/if}</span>
      {#if onnote}<button class="write" class:has={!!m.note} aria-label={m.note ? `Edit the note of ${m.label || 'the area'}` : `Add a note to ${m.label || 'the area'}`} aria-haspopup="dialog" title={m.note ? "Edit the note" : "Add a note"} onclick={(e) => note(e, m, i + 1)}><i aria-hidden="true" class="codicon codicon-note"></i></button>{/if}
      {#if onsketch && m.key && m.at}<button class:on={sketching === m.key} class:has={!!m.sketch?.length} aria-pressed={sketching === m.key} aria-label={sketching === m.key ? `Finish sketching on ${m.label || "the area"}` : m.sketch?.length ? `Edit sketch on ${m.label || "the area"}` : `Sketch on ${m.label || "the area"}`} title={sketching === m.key ? "Done sketching (Esc)" : m.sketch?.length ? "Edit sketch" : "Sketch on area"} onclick={() => onsketch(m)}><i aria-hidden="true" class="codicon codicon-edit"></i></button>{/if}
      {#if onremove}<button aria-label="Remove {m.label || 'the area'}" title="Remove" onclick={() => onremove(m)}><i aria-hidden="true" class="codicon codicon-close"></i></button>{/if}
    </li>
  {/each}
</ul>
{#if noting && onnote}{#key noting.id}<NotePopover n={noting.n} label={noting.m.label} note={noting.m.note ?? ""} anchor={noting.anchor} onsave={(t) => onnote(noting!.m, t)} onclose={closed} />{/key}{/if}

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
  .said { display: flex; align-items: center; gap: 4px; font-family: inherit; color: var(--ink-2); }
  .said i { flex: none; font-size: 12px; }
  .write { position: relative; }
  .write.has { color: var(--blue); }
  .write.has::after { content: ""; position: absolute; top: 3px; right: 3px; width: 6px; height: 6px; border-radius: 50%; background: var(--blue); }
  button { display: grid; place-items: center; flex: none; width: 24px; height: 24px; border-radius: 2px; }
  button:hover { background: var(--hover-2); }
  button.has { color: #ef4444; }
  button.on { background: var(--blue); color: var(--on); }
  button.on:hover { background: var(--blue-hover); color: var(--on); }
</style>
