<script lang="ts">
  import { tick, untrack } from "svelte";
  import type { Agents, Request, Picture } from "./agents.svelte.ts";

  let { agents, draft = $bindable(), pages, marking, onmark, onpage, onclearmark, onpowers, onnone, onsent, onanswer, onerror }: {
    agents: Agents; draft: Request; pages: string[]; marking: boolean;
    onmark: () => void; onpage: (page: string) => void; onclearmark: () => void; onpowers: () => void; onnone: () => void; onsent: () => void; onanswer: (choice: string, instead?: Request) => Promise<void>; onerror: (e: unknown) => void;
  } = $props();

  let box: HTMLTextAreaElement;
  let picker: HTMLInputElement;
  let found = $state.raw<{ icon: string; name: string; note?: string; take: () => void }[]>([]);
  let at = $state(0);
  let word = { from: 0, to: 0 };
  let asked = 0;

  const t = $derived(agents.thread);
  const empty = $derived(!draft.text.trim() && !draft.images.length);
  const name = $derived(agents.agent?.name ?? "the agent");
  const short = (p: string) => p.slice(p.lastIndexOf("/") + 1);
  const full = $derived(t?.size && t.used ? Math.round((t.used / t.size) * 100) : 0);

  // While the agent asks, words can go with a no. Who began to write before it asked meant something else, so Enter keeps that for later.
  const asks = $derived(agents.question?.tool?.choices ?? []);
  const only = (kind: string) => { const l = asks.filter((c) => c.kind === kind); return l.length === 1 ? l[0] : undefined; };
  const no = $derived(only("reject_once"));
  let older = $state(false);
  $effect(() => { void [agents.question?.id, agents.open]; older = untrack(() => !empty); });
  $effect(() => { if (empty) older = false; });
  const instead = $derived(!!no && !older);

  async function reject() {
    if (!no || empty) return;
    const r = $state.snapshot(draft) as Request;
    draft = { text: "", images: [], about: null, files: [] };
    onclearmark();
    found = [];
    await onanswer(no.id, r).catch((e) => { back(r); onerror(e); });
  }
  function back(r: Request) {
    draft = { text: [r.text, draft.text].filter(Boolean).join("\n"), images: [...r.images, ...draft.images], about: r.about ?? draft.about, files: [...new Set([...r.files, ...draft.files])] };
  }

  export async function focus() {
    await tick();
    box?.focus();
  }

  export async function send() {
    if (empty) return;
    if (!agents.agent) return onnone();
    const r = $state.snapshot(draft) as Request;
    // At once: what is typed while it is being sent is the next message.
    draft = { text: "", images: [], about: null, files: [] };
    onclearmark();
    found = [];
    onerror(""); // what went wrong before is over
    onsent();
    try {
      await agents.send(r);
    } catch (e) {
      back(r);
      onerror(e);
    }
  }

  /** What is typed right now after @ or /. */
  async function look() {
    const upTo = draft.text.slice(0, box.selectionStart);
    const m = upTo.match(/(?:^|\s)@([^\s@]*)$/) ?? upTo.match(/^\/(\S*)$/);
    const turn = ++asked;
    at = 0;
    if (!m) return void (found = []);
    const q = m[1].toLowerCase();
    word = { from: upTo.length - m[1].length - 1, to: upTo.length };
    if (upTo[word.from] === "/") {
      found = (t?.commands ?? []).filter((c) => c.name.toLowerCase().includes(q)).map((c) => ({ icon: "symbol-event", name: `/${c.name}`, note: c.about, take: () => put(`/${c.name} `) }));
      return;
    }
    const places = pages.filter((p) => p.toLowerCase().includes(q)).slice(0, 6).map((p) => ({ icon: "browser", name: p, note: "Page", take: () => { put(""); onpage(p); } }));
    const picture = "picture".startsWith(q) ? [{ icon: "file-media", name: "Picture", note: "From this computer", take: () => { put(""); picker.click(); } }] : [];
    found = [...picture, ...places];
    const files = await agents.files(q).catch(() => []);
    if (turn !== asked) return;
    found = [...picture, ...places, ...files.map((f) => ({ icon: "file", name: short(f), note: f.includes("/") ? f.slice(0, f.lastIndexOf("/")) : "", take: () => { put(""); if (!draft.files.includes(f)) draft.files.push(f); } }))];
  }

  async function put(s: string) {
    draft.text = draft.text.slice(0, word.from) + s + draft.text.slice(word.to);
    found = [];
    await tick();
    box.focus();
    box.selectionStart = box.selectionEnd = word.from + s.length;
  }

  function key(e: KeyboardEvent) {
    if (e.isComposing) return;
    if (found.length) {
      if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        e.preventDefault();
        at = (at + (e.key === "ArrowDown" ? 1 : found.length - 1)) % found.length;
        tick().then(() => document.getElementById(`found-${at}`)?.scrollIntoView({ block: "nearest" }));
        return;
      }
      if (e.key === "Enter" || e.key === "Tab") {
        e.preventDefault();
        return found[at].take();
      }
      if (e.key === "Escape") {
        e.preventDefault();
        asked++;
        return void (found = []);
      }
    }
    const yes = e.key === "Enter" ? only("allow_once") : e.key === "Backspace" ? no : undefined;
    if ((e.ctrlKey || e.metaKey) && asks.length && empty) {
      if (!yes) return;
      e.preventDefault();
      onanswer(yes.id).catch(onerror);
    } else if (e.key === "Enter" && !e.shiftKey) {
      e.preventDefault();
      if (instead) reject();
      else send();
    } else if (e.key === "Escape" && agents.busy && !t?.stopping) agents.act("stop").catch(onerror);
  }

  async function add(files: Iterable<File>) {
    for (const f of files) {
      if (!/^image\/(png|jpeg|gif|webp)$/.test(f.type)) continue;
      if (f.size > 8 << 20) return onerror(new Error("That picture is larger than 8 MB."));
      const url = await new Promise<string>((ok) => { const r = new FileReader(); r.onload = () => ok(String(r.result)); r.readAsDataURL(f); });
      draft.images.push({ data: url.slice(url.indexOf(",") + 1), mime: f.type });
    }
  }

  function paste(e: ClipboardEvent) {
    if (e.clipboardData?.files.length) {
      e.preventDefault();
      add(e.clipboardData.files);
    }
  }

  function more() {
    const gap = draft.text && !/\s$/.test(draft.text) ? " " : "";
    draft.text += `${gap}@`;
    tick().then(() => { box.focus(); box.selectionStart = box.selectionEnd = draft.text.length; look(); });
  }

  // When weft asks before the agent uses it. The agent's own choices are its own.
  const ways = $derived([
    { id: "ask", name: "Ask always", about: "Before everything except looking" },
    { id: "risky", name: "Ask for risky", about: "Before a push, another branch, a terminal command" },
    { id: "full", name: "Full access", about: `Never. Also says yes when ${name} itself asks` },
  ]);
  let choosing = $state(false);
  let list: HTMLElement | undefined = $state();
  async function choose() {
    choosing = !choosing;
    await tick();
    list?.querySelector<HTMLElement>("[aria-checked=true]")?.focus();
  }
  function steer(e: KeyboardEvent) {
    const all = [...list!.querySelectorAll<HTMLElement>("button")];
    const step = { ArrowDown: 1, ArrowUp: all.length - 1 }[e.key];
    if (step) all[(all.indexOf(document.activeElement as HTMLElement) + step) % all.length].focus();
    else if (e.key === "Escape") { choosing = false; list!.parentElement!.querySelector("button")!.focus(); }
    else return;
    e.preventDefault();
    e.stopPropagation();
  }
  const src = (p: Picture) => `data:${p.mime};base64,${p.data}`;
  const set = (option: string, value: string) => agents.act("option", { option, value }).catch(onerror);
</script>

<svelte:window onpointerdown={(e) => { if (choosing && !(e.target as HTMLElement).closest(".weft")) choosing = false; }} />

<div class="composer">
  {#if found.length}
    <div class="found" id="found" role="listbox" aria-label="Add">
      {#each found as f, i (i)}
        <!-- svelte-ignore a11y_click_events_have_key_events -->
        <div class="row" class:on={i === at} id="found-{i}" role="option" aria-selected={i === at} tabindex="-1" onpointerdown={(e) => e.preventDefault()} onclick={f.take}><i aria-hidden="true" class="codicon codicon-{f.icon}"></i><span>{f.name}</span><small>{f.note ?? ""}</small></div>
      {/each}
    </div>
  {/if}
  {#each draft.images as p, i (i)}
    <div class="picture"><img src={src(p)} alt="Goes with your message" />{#if !(draft.about && i === 0)}<button class="icon" aria-label="Remove the picture" onclick={() => draft.images.splice(i, 1)}><i aria-hidden="true" class="codicon codicon-close"></i></button>{/if}</div>
  {/each}
  {#if draft.images.length && t && !t.images && t.status !== "starting"}<p class="warn">{name} can't see pictures. It gets the text about them.</p>{/if}
  {#if draft.about || draft.files.length}
    <div class="chips">
      {#if draft.about}
        <span class="chip" title={draft.about.element}><i aria-hidden="true" class="codicon codicon-{draft.images.length ? 'device-camera' : 'browser'}"></i>{draft.about.page}<button aria-label="Remove {draft.about.page}" onclick={() => { if (draft.about?.element) draft.images.splice(0, 1); draft.about = null; onclearmark(); }}><i aria-hidden="true" class="codicon codicon-close"></i></button></span>
        {#if draft.about.source}<span class="chip" title={draft.about.source}><i aria-hidden="true" class="codicon codicon-file-code"></i>{short(draft.about.source)}</span>{/if}
      {/if}
      {#each draft.files as f, i (f)}<span class="chip" title={f}><i aria-hidden="true" class="codicon codicon-file"></i>{short(f)}<button aria-label="Remove {f}" onclick={() => draft.files.splice(i, 1)}><i aria-hidden="true" class="codicon codicon-close"></i></button></span>{/each}
    </div>
  {/if}
  <textarea bind:this={box} bind:value={draft.text} oninput={look} onclick={look} onkeydown={key} onpaste={paste} onblur={() => (found = [])}
    aria-label="Message {name}" aria-controls="found" aria-expanded={found.length > 0} aria-activedescendant={found.length ? `found-${at}` : undefined} role="combobox" aria-autocomplete="list"
    placeholder={no ? "Answer above, or say what to do instead" : t?.commands.length === 0 && t.status !== "starting" ? `Message ${name}, @ to add context` : `Message ${name}, @ to add context, / for commands`}></textarea>
  {#if asks.length && !empty}
    <div class="words"><button class:first={!instead} title={instead ? "" : "Enter"} onclick={send}>Send later</button>{#if no}<button class:first={instead} title={instead ? "Enter" : ""} onclick={reject}>Reject and say this</button>{/if}</div>
  {/if}
  {#if t}
    <div class="weft">
      <button class="option" class:open={t.access === "full"} aria-haspopup="menu" aria-expanded={choosing} aria-label="What the agent may do in weft: {ways.find((w) => w.id === t.access)?.name}" title="When weft asks you before {name} uses your app, terminals, git or other agents" onclick={choose}><i aria-hidden="true" class="codicon codicon-shield"></i>weft: {ways.find((w) => w.id === t.access)?.name}<i aria-hidden="true" class="codicon codicon-chevron-down"></i></button>
      {#if choosing}
        <div class="ways" role="menu" tabindex="-1" aria-label="When weft asks you" bind:this={list} onkeydown={steer}>
          {#each ways as w (w.id)}<button role="menuitemradio" aria-checked={w.id === t.access} onclick={() => { choosing = false; agents.act("access", { access: w.id }).catch(onerror); box.focus(); }}><i aria-hidden="true" class="codicon codicon-check"></i><span>{w.name}<small>{w.about}</small></span></button>{/each}
          <button role="menuitem" class="last" onclick={() => { choosing = false; onpowers(); }}><span>Turn powers off for this project</span></button>
        </div>
      {/if}
    </div>
  {/if}
  <div class="foot">
    <button class="icon" aria-label="Add a file, page or picture" title="Add a file, page or picture" onclick={more}><i aria-hidden="true" class="codicon codicon-add"></i></button>
    <button class="icon" class:on={marking} aria-pressed={marking} aria-label="Mark an area" title="Mark an area of a page ({/Mac/.test(navigator.platform) ? '⇧⌘A, or hold Option' : 'Ctrl+Shift+A, or hold Alt'})" onclick={onmark}><i aria-hidden="true" class="codicon codicon-target"></i></button>
    {#if full}<span class="full" title="{t!.used!.toLocaleString()} of {t!.size!.toLocaleString()} tokens">{full}%</span>{/if}
    <div class="options">
    {#each t?.options ?? [] as o (o.id)}
      {#if o.values?.length > 1}
        <label class="option" title={o.category === "mode" && t?.access === "full" ? "weft answers yes for you now" : o.name}><span class="sr">{o.name}</span>{#if o.category === "mode"}<span class="whose" aria-hidden="true">{name}:</span>{/if}
          <select value={o.value} disabled={t?.status === "starting"} onchange={(e) => set(o.id, e.currentTarget.value)}>
            {#each o.values as v (v.value)}<option value={v.value} title={v.about}>{v.name}</option>{/each}
          </select><i aria-hidden="true" class="codicon codicon-chevron-down"></i>
        </label>
      {/if}
    {/each}
    </div>
    {#if asks.length && !empty}<!-- its two buttons are above -->
    {:else if agents.busy && empty}
      <button class="icon" aria-label="Stop" title={t?.stopping ? "Stopping" : "Stop (Esc)"} disabled={t?.stopping} onclick={() => agents.act("stop").catch(onerror)}><i aria-hidden="true" class="codicon codicon-debug-stop"></i></button>
    {:else}
      <button class="icon" aria-label={agents.busy ? "Send when it is done" : "Send"} title={!agents.agent ? "Choose an agent first" : agents.busy ? "Send when it is done" : "Send (Enter)"} disabled={empty} onclick={send}><i aria-hidden="true" class="codicon codicon-send"></i></button>
    {/if}
  </div>
  <input class="sr" type="file" tabindex="-1" aria-hidden="true" accept="image/png,image/jpeg,image/gif,image/webp" multiple bind:this={picker} onchange={() => { add([...(picker.files ?? [])]); picker.value = ""; }} />
</div>

<style>
  .composer { position: relative; display: flex; flex-direction: column; gap: 6px; flex: none; margin: 0 12px 12px; padding: 8px; background: var(--field); border: 1px solid var(--line-2); border-radius: 4px; }
  .composer:focus-within { border-color: var(--focus); }
  textarea { width: 100%; min-height: 54px; max-height: 40vh; field-sizing: content; padding: 0; border: 0; outline: 0; resize: none; background: none; color: var(--ink); font: inherit; user-select: text; }
  textarea::placeholder { color: var(--ink-3); }
  .words { display: flex; flex-wrap: wrap; justify-content: flex-end; gap: 6px; }
  .words button { min-height: 24px; padding: 2px 10px; border: 1px solid var(--line-2); border-radius: 2px; background: #3c3c3c; }
  .words button:hover { background: var(--line-2); }
  .words .first { background: var(--blue); border-color: var(--blue); color: #fff; }
  .words .first:hover { background: var(--blue-hover); }
  .foot { display: flex; align-items: flex-end; gap: 4px; min-width: 0; }
  .options { display: flex; flex: 1; flex-wrap: wrap; justify-content: flex-end; min-width: 0; }
  .icon { display: grid; place-items: center; flex: none; width: 22px; height: 22px; border-radius: 5px; }
  .icon:hover:enabled { background: rgb(90 93 94 / 31%); }
  .icon.on { background: var(--blue); color: #fff; }
  .icon:disabled { color: #6e6e6e; cursor: default; }
  .option { position: relative; display: flex; align-items: center; flex: none; max-width: 100%; color: var(--ink-3); }
  .option:hover { color: var(--ink); }
  .whose { flex: none; max-width: 110px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .weft { position: relative; display: flex; margin: 0 0 -2px; }
  .weft .option { gap: 5px; height: 22px; padding: 0 4px; border-radius: 3px; }
  .weft .option i { position: static; }
  .weft .option i:first-child { font-size: 14px; }
  .weft .option.open { color: #e2c08d; }
  .ways { position: absolute; left: -1px; bottom: calc(100% + 4px); z-index: 6; width: 310px; max-width: 100%; padding: 4px; background: #202020; border: 1px solid #454545; border-radius: 5px; box-shadow: 0 0 8px 2px rgb(0 0 0 / 36%); }
  .ways button { display: flex; align-items: flex-start; gap: 6px; width: 100%; padding: 4px 8px 4px 6px; border-radius: 3px; text-align: left; white-space: normal; }
  .ways span { min-width: 0; }
  .ways button:hover, .ways button:focus-visible { background: var(--hover); }
  .ways i { flex: none; width: 16px; font-size: 14px; line-height: 18px; }
  .ways button[aria-checked="false"] i { visibility: hidden; }
  .ways small { display: block; font-size: 12px; line-height: 16px; color: var(--ink-3); }
  .ways .last { margin-top: 4px; padding-left: 28px; border-top: 1px solid var(--line-2); border-radius: 0; }
  .option i { position: absolute; right: 2px; font-size: 12px; pointer-events: none; }
  select { appearance: none; min-width: 0; max-width: 170px; height: 22px; padding: 0 18px 0 4px; border: 0; border-radius: 3px; background: none; color: inherit; font: inherit; text-overflow: ellipsis; cursor: pointer; }
  select option { background: #252526; color: var(--ink); }
  .full { color: var(--ink-3); font-size: 12px; line-height: 22px; }
  .picture { position: relative; }
  .picture img { display: block; max-width: 100%; max-height: 120px; border-radius: 2px; background: #fff; }
  .picture .icon { position: absolute; top: 4px; left: 4px; background: #1f1f1f; }
  .chips { display: flex; flex-wrap: wrap; gap: 6px; }
  .chip { display: inline-flex; align-items: center; gap: 5px; max-width: 100%; height: 22px; padding: 0 6px; border-radius: 3px; background: #3c3c3c; }
  .chip i { font-size: 14px; color: var(--ink-3); }
  .chip button { display: grid; }
  .warn { margin: 0; color: #e2c08d; font-size: 12px; }
  .found { position: absolute; left: -1px; right: -1px; bottom: calc(100% + 4px); z-index: 5; max-height: 264px; overflow: auto; padding: 4px 0; background: #202020; border: 1px solid #454545; border-radius: 4px; box-shadow: 0 0 8px 2px rgb(0 0 0 / 36%); }
  .row { display: flex; align-items: center; gap: 6px; width: 100%; height: 22px; padding: 0 8px; text-align: left; cursor: pointer; }
  .row span { flex: none; max-width: 60%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .row small { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ink-3); font-size: 12px; }
  .row:hover { background: var(--hover); }
  .row.on { background: var(--sel); color: #fff; }
</style>
