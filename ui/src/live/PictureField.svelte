<script lang="ts">
  // The picture that an element shows, if it is a file of the project.
  import { untrack } from "svelte";
  import { call } from "./api.ts";
  import { pictureOf } from "./pictureOf.ts";
  import { pictureAddress, putPicture, readPictures, type Picture } from "./pictures.ts";

  let { project, shows, fresh, onshow, onwrote, onerror }: { project: number; shows: string; fresh: unknown; onshow: (path: string) => void; onwrote: () => void; onerror: (e: unknown) => void } = $props();
  let list = $state.raw<Picture[]>([]);
  let done = $state("");
  let other: HTMLInputElement;
  const p = $derived(pictureOf(shows, list));
  const read = async () => { list = await readPictures(project); };
  $effect(() => { void fresh; untrack(() => read().catch(onerror)); });
  async function replace(file: File) {
    const path = p!.path;
    await putPicture(project, path, file, true);
    done = path;
    await read();
    onwrote();
  }
  async function undo() {
    done = "";
    const left = await call<string[]>("POST", `/live/unwrite?project=${project}`, {});
    if (left.length) throw new Error(`${left.join(", ")} changed since then, so weft left it alone.`);
    await read();
    onwrote();
  }
  const name = (path: string) => path.slice(path.lastIndexOf("/") + 1);
</script>

<section>
  <h3>Picture</h3>
  {#if p}
    <div class="line"><img src={pictureAddress(project, p)} alt="" /><span title={p.path}>{name(p.path)}</span></div>
    <div class="do"><button onclick={() => other.click()}>Replace</button><button onclick={() => onshow(p.path)}>Show in Images</button>{#if done === p.path}<button class="link" onclick={() => undo().catch(onerror)}>Undo</button>{/if}</div>
  {:else if shows}<p>{shows.startsWith("data:") ? "It is written into the code, not a file." : "weft can't tell which file of the project this is."}</p>{:else}<p>None yet.</p>{/if}
  <input type="file" accept="image/*" hidden aria-label="The new picture" bind:this={other} onchange={(e) => { const f = e.currentTarget.files?.[0]; e.currentTarget.value = ""; if (f) replace(f).catch(onerror); }} />
</section>

<style>
  section { padding: 10px 12px; border-bottom: 1px solid var(--line); }
  h3 { margin: 0 0 6px; font-size: 11px; font-weight: 700; }
  p { margin: 0; color: var(--ink-3); }
  .line { display: flex; align-items: center; gap: 10px; }
  .line span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  img { flex: none; width: 40px; height: 40px; border: 1px solid var(--line-2); border-radius: 2px; background: repeating-conic-gradient(var(--over) 0 25%, var(--well) 0 50%) 0 0 / 10px 10px; object-fit: contain; }
  .do { display: flex; flex-wrap: wrap; gap: 6px; margin-top: 8px; }
  .do button { min-height: 24px; padding: 0 10px; border: 1px solid var(--edge); border-radius: 2px; }
  .do button:hover { background: var(--hover-2); border-color: var(--ink-hi); }
  .do .link { border-color: transparent; background: none; color: var(--ink-hi); text-decoration: underline var(--edge); text-underline-offset: 3px; }
</style>
