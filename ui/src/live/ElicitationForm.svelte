<script lang="ts">
  // What an agent asks with fields to fill in. The phone app shows the same form in a card of its own (`inside`).
  import { untrack } from "svelte";
  import type { Elicitation, ElicitationField } from "./agentTypes.ts";
  import Linked from "./Linked.svelte";
  import State from "./State.svelte";

  let { elicitation, by, pending, inside = false, readonly = false, onanswer }: {
    elicitation: Elicitation;
    by: string;
    pending: boolean;
    inside?: boolean; // the card around it says who asks
    readonly?: boolean;
    onanswer: (choice: string, values?: Record<string, unknown>) => Promise<void> | void;
  } = $props();

  function initialValues(el: Elicitation): Record<string, unknown> {
    const out: Record<string, unknown> = {};
    for (const f of el.fields) {
      if (f.default !== undefined) {
        out[f.name] = Array.isArray(f.default) ? [...f.default] : f.default;
      } else if (f.type === "boolean") {
        out[f.name] = false;
      } else if (f.type === "multiselect") {
        out[f.name] = [];
      } else if (f.type === "string" || f.type === "enum") {
        out[f.name] = "";
      } else {
        out[f.name] = "";
      }
    }
    return out;
  }

  let draft = $state<Record<string, unknown>>(untrack(() => initialValues(elicitation)));
  let error = $state("");
  let busy = $state(false);
  let lastId = untrack(() => elicitation.id ?? "");

  $effect(() => {
    const id = elicitation.id ?? "";
    if (id !== lastId) {
      lastId = id;
      draft = initialValues(elicitation);
      error = "";
      busy = false;
    }
  });

  function labelOf(f: ElicitationField): string {
    return f.title || f.name;
  }

  const few = 12; // as many choices stand open, each with what it means; more are a list
  /** Something is filled in, or the form needs nothing. */
  const ready = $derived(elicitation.fields.some((f) => f.type === "boolean" || (Array.isArray(draft[f.name]) ? (draft[f.name] as unknown[]).length : String(draft[f.name] ?? "") !== "")) || !elicitation.fields.length);

  function toggleMulti(name: string, value: string) {
    const cur = Array.isArray(draft[name]) ? (draft[name] as string[]) : [];
    draft[name] = cur.includes(value) ? cur.filter((v) => v !== value) : [...cur, value];
  }

  function buildValues(): { values?: Record<string, unknown>; err?: string } {
    const out: Record<string, unknown> = {};
    for (const f of elicitation.fields) {
      const label = labelOf(f);
      const raw = draft[f.name];
      if (f.type === "boolean") {
        out[f.name] = !!raw;
        continue;
      }
      if (f.type === "multiselect") {
        const list = Array.isArray(raw) ? (raw as string[]) : [];
        if (f.required && list.length === 0) return { err: `${label} is required.` };
        if (f.minItems !== undefined && list.length < f.minItems) return { err: `${label} requires at least ${f.minItems} selection(s).` };
        if (f.maxItems !== undefined && list.length > f.maxItems) return { err: `${label} allows at most ${f.maxItems} selection(s).` };
        if (list.length > 0 || f.required) out[f.name] = list;
        continue;
      }
      if (f.type === "number" || f.type === "integer") {
        const str = String(raw ?? "").trim();
        if (str === "") {
          if (f.required) return { err: `${label} is required.` };
          continue;
        }
        const n = Number(str);
        if (!Number.isFinite(n)) return { err: `${label} must be a valid number.` };
        if (f.type === "integer" && !Number.isInteger(n)) return { err: `${label} must be a whole number.` };
        if (f.minimum !== undefined && n < f.minimum) return { err: `${label} must be at least ${f.minimum}.` };
        if (f.maximum !== undefined && n > f.maximum) return { err: `${label} must be at most ${f.maximum}.` };
        out[f.name] = n;
        continue;
      }
      const str = String(raw ?? "");
      if (str === "") {
        if (f.required) return { err: `${label} is required.` };
        continue;
      }
      if (f.type === "string") {
        if (f.minLength !== undefined && [...str].length < f.minLength) return { err: `${label} must be at least ${f.minLength} characters.` };
        if (f.maxLength !== undefined && [...str].length > f.maxLength) return { err: `${label} must be at most ${f.maxLength} characters.` };
        if (f.pattern) {
          try {
            if (!new RegExp(f.pattern).test(str)) return { err: `${label} does not match the required format.` };
          } catch {
            // server validates pattern authoritatively
          }
        }
      }
      out[f.name] = str;
    }
    return { values: out };
  }

  async function submit(e: SubmitEvent) {
    e.preventDefault();
    if (busy || readonly) return;
    const { values, err } = buildValues();
    if (err) { error = err; return; }
    error = "";
    busy = true;
    try {
      await onanswer("elicit:accept", values);
    } catch (ex) {
      error = ex instanceof Error ? ex.message : String(ex);
    } finally {
      busy = false;
    }
  }

  async function respond(choice: "elicit:decline") {
    if (busy) return;
    error = "";
    busy = true;
    try {
      await onanswer(choice);
    } catch (ex) {
      error = ex instanceof Error ? ex.message : String(ex);
    } finally {
      busy = false;
    }
  }

  function displayValue(f: ElicitationField, val: unknown): string {
    if (Array.isArray(val)) return val.map((v) => displayValue(f, v)).join(", ");
    if (typeof val === "boolean") return val ? "Yes" : "No";
    if (f.options) {
      const opt = f.options.find((o) => o.value === val);
      if (opt) return opt.title;
    }
    return String(val ?? "");
  }
</script>

{#snippet choice(f: ElicitationField, opt: { value: string; title: string; description?: string }, many: boolean)}
  {@const on = many ? Array.isArray(draft[f.name]) && (draft[f.name] as string[]).includes(opt.value) : draft[f.name] === opt.value}
  <label class="qopt" class:on>
    <!-- A choice that is not needed can be taken back by a second click. -->
    <input
      type={many ? "checkbox" : "radio"}
      name="{elicitation.id}-{f.name}"
      value={opt.value}
      checked={on}
      disabled={readonly || busy}
      onclick={() => { if (many) toggleMulti(f.name, opt.value); else draft[f.name] = on && !f.required ? "" : opt.value; }}
    />
    <span class="qlabel">{opt.title}{#if opt.description}<small>{opt.description}</small>{/if}</span>
  </label>
{/snippet}

{#if pending}
  <form class="ecard" class:cards={!inside} class:asks={!inside} class:inside aria-label={elicitation.title || `${by} asks you`} onsubmit={submit} novalidate>
    {#if !inside}
      <div class="who"><State is="asks" /><h3>{elicitation.title || `${by} asks you`}</h3></div>
    {:else if elicitation.title}<h3>{elicitation.title}</h3>{/if}
    <p class="emsg"><Linked text={elicitation.message} /></p>
    {#if elicitation.description}<p class="edesc">{elicitation.description}</p>{/if}

    <div class="efields">
      {#each elicitation.fields as f (f.name)}
        {@const id = `el-${elicitation.id ?? "x"}-${f.name}`}
        {@const open = f.type === "multiselect" || (f.type === "enum" && (f.options?.length ?? 0) <= few)}
        {#if open}
          <fieldset class="efield" aria-describedby={f.description ? `${id}-about` : undefined}>
            <legend class="elabel">{labelOf(f)}{#if f.required}<span class="req" aria-label="needed">*</span>{/if}{#if f.type === "multiselect"}<span class="any">Choose one or more</span>{/if}</legend>
            {#if f.description}<p class="eask" id="{id}-about">{f.description}</p>{/if}
            {#each f.options ?? [] as opt (opt.value)}{@render choice(f, opt, f.type === "multiselect")}{/each}
          </fieldset>
        {:else}
          <div class="efield">
            {#if f.type === "boolean"}
              <label class="echeck" for={id}>
                <input {id} type="checkbox" disabled={readonly || busy} checked={!!draft[f.name]} onchange={(e) => { draft[f.name] = e.currentTarget.checked; }} />
                <span>{labelOf(f)}{#if f.required}<span class="req">*</span>{/if}</span>
              </label>
            {:else}
              <label class="elabel" for={id}>{labelOf(f)}{#if f.required}<span class="req" aria-label="needed">*</span>{/if}</label>
              {#if f.type === "enum"}
                <select {id} disabled={readonly || busy} value={String(draft[f.name] ?? "")} required={f.required} onchange={(e) => { draft[f.name] = e.currentTarget.value; }}>
                  <option value="">Choose…</option>
                  {#each f.options ?? [] as opt (opt.value)}
                    <option value={opt.value}>{opt.title}</option>
                  {/each}
                </select>
              {:else if f.type === "number" || f.type === "integer"}
                <input {id} type="number" disabled={readonly || busy} step={f.type === "integer" ? "1" : "any"} min={f.minimum} max={f.maximum} required={f.required} value={String(draft[f.name] ?? "")} oninput={(e) => { draft[f.name] = e.currentTarget.value; }} />
              {:else}
                <input {id} type="text" disabled={readonly || busy} minlength={f.minLength} maxlength={f.maxLength} required={f.required} spellcheck="false" value={String(draft[f.name] ?? "")} oninput={(e) => { draft[f.name] = e.currentTarget.value; }} />
              {/if}
            {/if}
            {#if f.description}<small class="efdesc">{f.description}</small>{/if}
          </div>
        {/if}
      {/each}
    </div>

    {#if error}<p class="eerr" role="alert">{error}</p>{/if}

    <div class="eacts">
      <button type="button" disabled={busy || readonly} onclick={() => respond("elicit:decline")}>Decline</button>
      <button type="submit" class="go" disabled={busy || readonly || !ready}>{busy ? "Sending…" : "Send"}</button>
    </div>
  </form>
{:else}
  <div class="edone">
    <div class="edone-head">
      <i aria-hidden="true" class="codicon codicon-checklist"></i>
      <span>{elicitation.title || elicitation.message}</span>
      <small class="eaction">{elicitation.action === "accept" ? "Answered" : elicitation.action === "decline" ? "Declined" : "Cancelled"}</small>
    </div>
    {#if elicitation.action === "accept" && elicitation.values && Object.keys(elicitation.values).length}
      <dl class="evalues">
        {#each elicitation.fields.filter((f) => elicitation.values && f.name in elicitation.values) as f (f.name)}
          <div><dt>{labelOf(f)}</dt><dd>{displayValue(f, elicitation.values![f.name])}</dd></div>
        {/each}
      </dl>
    {/if}
  </div>
{/if}

<style>
  .ecard { gap: 8px; margin: 16px -16px 16px -44px; padding: 20px 16px 14px 21px; background: linear-gradient(var(--weld), var(--weld)) 0 1px / 100% 1px no-repeat, linear-gradient(var(--weld), var(--weld)) 0 4px / 100% 1px no-repeat, linear-gradient(var(--weld), var(--weld)) 0 7px / 100% 1px no-repeat, var(--over); box-shadow: 0 0 0 3px var(--panel); overflow-y: auto; scrollbar-width: thin; max-height: max(180px, calc(var(--high, 100vh) - 44px)); }
  .who { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 10px; }
  h3 { margin: 0; font-size: 15px; font-weight: 600; line-height: 19px; color: var(--ink-hi); }
  .emsg { margin: 2px 0 0; color: var(--ink-hi); font-size: 13px; line-height: 19px; overflow-wrap: anywhere; }
  .edesc { margin: 0; color: var(--ink-3); font-size: 12px; line-height: 17px; overflow-wrap: anywhere; }
  .efields { display: flex; flex-direction: column; gap: 9px; margin-top: 2px; }
  .efield { display: flex; flex-direction: column; gap: 4px; }
  .elabel { font-size: 12px; font-weight: 600; color: var(--ink-2); }
  .req { margin-left: 3px; color: var(--weld); }
  .echeck { display: flex; align-items: center; gap: 8px; font-size: 13px; color: var(--ink-hi); cursor: pointer; }
  .efield input:not([type="checkbox"]):not([type="radio"]), .efield select { width: 100%; min-height: 29px; padding: 4px 8px; border: 1px solid var(--edge-2); border-radius: 2px; background: var(--field); color: var(--ink-hi); font: inherit; user-select: text; }
  .efield input:not([type="checkbox"]):not([type="radio"]):focus, .efield select:focus { outline: 0; border-color: var(--ink-hi); }
  fieldset { min-width: 0; margin: 0; padding: 0; border: 0; }
  legend { padding: 0; }
  .any { margin-left: 8px; color: var(--ink-3); font-weight: 400; }
  .eask { margin: 0 0 2px; color: var(--ink-hi); font-size: 13px; line-height: 19px; overflow-wrap: anywhere; }
  .qopt { display: flex; align-items: flex-start; gap: 9px; padding: 7px 10px; border: 1px solid var(--edge-2); border-radius: 2px; background: var(--well); color: var(--ink-hi); font-size: 13px; line-height: 18px; cursor: pointer; }
  .qopt:hover { border-color: var(--ink-hi); background: var(--hover-2); }
  .qopt:focus-within:has(:focus-visible) { outline: 2px solid var(--blue); outline-offset: 1px; }
  .qopt.on { border-color: var(--ink-hi); background: var(--hover-2); }
  .qopt:has(:disabled) { cursor: default; opacity: .6; }
  .qopt input { flex: none; width: 15px; height: 15px; margin: 1px 0 0; accent-color: var(--blue); outline: 0; }
  .qlabel { flex: 1; min-width: 0; overflow-wrap: anywhere; }
  .qlabel small { display: block; color: var(--ink-2); font-size: 12px; line-height: 17px; }
  .efdesc { font-size: 11.5px; color: var(--ink-3); }
  .eerr { margin: 2px 0 0; color: var(--madder); font-size: 12px; }
  .eacts { display: flex; justify-content: flex-end; gap: 6px; margin-top: 4px; }
  .eacts button { min-height: 28px; padding: 0 12px; border: 1px solid var(--edge); border-radius: 2px; color: var(--ink-hi); }
  .eacts button:hover:enabled { background: var(--hover-2); border-color: var(--ink-hi); }
  .eacts .go { background: var(--blue); border-color: var(--blue); color: var(--on); font-weight: 600; }
  .eacts .go:hover:enabled { background: var(--blue-hover); }
  .eacts button:disabled { opacity: 0.5; cursor: default; }
  .inside { display: flex; flex-direction: column; gap: 10px; margin: 0; padding: 0; background: none; box-shadow: none; max-height: none; }
  .inside .emsg, .inside .eask, .inside .qopt { font-size: 14px; line-height: 20px; }
  .inside .edesc, .inside .elabel, .inside .efdesc, .inside .eerr, .inside .qlabel small { font-size: 13px; line-height: 18px; }
  .inside .efields { gap: 14px; }
  .inside .efield { gap: 6px; }
  .inside .qopt, .inside .echeck { min-height: 46px; padding: 12px; }
  .inside .echeck { padding-inline: 0; font-size: 14px; }
  .inside .qopt input, .inside .echeck input { width: 20px; height: 20px; margin: 0; }
  .inside .efield input:not([type="checkbox"]):not([type="radio"]), .inside .efield select { min-height: 46px; padding: 8px 12px; font-size: 16px; }
  .inside .eacts button { flex: 1; min-height: 46px; font-size: 14px; font-weight: 600; }
  .edone { display: flex; flex-direction: column; gap: 4px; padding: 7px 10px; background: var(--raised); }
  .edone-head { display: flex; align-items: baseline; gap: 6px; color: var(--ink-2); font-size: 12px; }
  .edone-head i { flex: none; font-size: 13px; color: var(--ink-3); }
  .edone-head span { flex: 1; min-width: 0; overflow-wrap: anywhere; }
  .eaction { flex: none; font-size: 11.5px; color: var(--ink-3); }
  .evalues { display: flex; flex-direction: column; gap: 2px; margin: 2px 0 0; padding: 0; font-size: 12px; }
  .evalues > div { display: flex; gap: 8px; }
  .evalues dt { color: var(--ink-3); }
  .evalues dd { margin: 0; color: var(--ink-hi); overflow-wrap: anywhere; }
</style>
