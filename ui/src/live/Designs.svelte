<script lang="ts">
  // The designs of the project. Each is a file, so its name here is the name of the file.
  let { designs, path, onopen, onnew, onrename }: { designs: string[]; path: string; onopen: (path: string) => void; onnew: () => void; onrename: (from: string, to: string) => Promise<unknown> } = $props();
  let naming = $state("");
  let name = $state("");
  const short = (p: string) => p.replace(/\.weft$/i, "");
  const folder = (p: string) => p.slice(0, p.lastIndexOf("/") + 1);
  function rename(p: string) {
    naming = p;
    name = short(p.slice(folder(p).length));
  }
  function named() {
    const [from, to] = [naming, short(name.trim())];
    naming = "";
    if (from && to && folder(from) + to !== short(from)) onrename(from, `${folder(from)}${to}.weft`);
  }
</script>

<div class="title"><h2>Designs</h2><button class="icon" aria-label="New design" title="New design: draw without an app" onclick={onnew}><i aria-hidden="true" class="codicon codicon-add"></i></button></div>
{#each designs as p (p)}
  {#if p === naming}
    <input {@attach (e) => { e.focus(); e.select(); }} aria-label="Name of the design" spellcheck="false" autocomplete="off" bind:value={name} onblur={named} onkeydown={(e) => { e.stopPropagation(); if (e.key === "Enter") named(); else if (e.key === "Escape") naming = ""; }} />
  {:else}
    <div class="row" class:on={p === path} aria-current={p === path || undefined}>
      <button class="open" title="{p}. F2 renames it." onclick={() => onopen(p)} ondblclick={() => rename(p)} onkeydown={(e) => { if (e.key === "F2") { e.preventDefault(); e.stopPropagation(); rename(p); } }}><i aria-hidden="true" class="codicon codicon-symbol-color"></i><span>{short(p)}</span></button>
      <button class="icon edit" aria-label="Rename {short(p)}" title="Rename (F2)" onclick={() => rename(p)}><i aria-hidden="true" class="codicon codicon-edit"></i></button>
    </div>
  {/if}
{:else}<p>Draw screens freely, without an app.</p>{/each}

<style>
  .title { display: flex; align-items: center; height: 34px; margin-top: 12px; padding-right: 8px; }
  h2 { flex: 1; margin: 0; padding: 0 12px; font-size: 13px; font-weight: 600; color: var(--ink-hi); }
  p { margin: 0; padding: 2px 12px; color: var(--ink-3); }
  .row { display: flex; align-items: center; height: 26px; padding-right: 8px; }
  .row:hover { background: var(--hover); }
  .row.on { position: relative; margin-right: -13px; padding-right: 25px; background: var(--sel); color: var(--ink-hi); box-shadow: 0 -3px var(--panel), 0 3px var(--panel); }
  .open { display: flex; flex: 1; align-items: center; gap: 8px; min-width: 0; height: 100%; padding-left: 12px; text-align: left; }
  .open span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .icon { display: grid; place-items: center; width: 22px; height: 22px; flex: none; border-radius: 2px; }
  .icon:hover { background: var(--hover-2); }
  .edit { opacity: 0; }
  .row:hover .edit, .row:focus-within .edit { opacity: 1; }
  input { display: block; width: calc(100% - 24px); height: 26px; margin: 0 12px; padding: 0 10px; border: 1px solid var(--ink-hi); border-radius: 2px; outline: 0; background: var(--field); color: var(--ink-hi); font: inherit; user-select: text; }
</style>
