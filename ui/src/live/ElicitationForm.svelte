<script lang="ts">
  // Structured ACP elicitation.create form card rendered in a thread.
  import { untrack } from "svelte";
  import type { Elicitation, ElicitationField } from "./agentTypes.ts";
  import State from "./State.svelte";

  let { elicitation, by, pending, onanswer }: {
    elicitation: Elicitation;
    by: string;
    pending: boolean;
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
    if (busy) return;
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

  async function respond(choice: "elicit:decline" | "elicit:cancel") {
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
    if (Array.isArray(val)) return val.join(", ");
    if (typeof val === "boolean") return val ? "Yes" : "No";
    if (f.options) {
      const opt = f.options.find((o) => o.value === val);
      if (opt) return opt.title;
    }
    return String(val ?? "");
  }
</script>

{#if pending}
  <form class="cards asks ecard" aria-label={elicitation.title || `Input requested by ${by}`} onsubmit={submit}>
    <div class="who">
      <State is="asks" />
      <h3>{elicitation.title || `${by} asks for details`}</h3>
    </div>
    <p class="emsg">{elicitation.message}</p>
    {#if elicitation.description}<p class="edesc">{elicitation.description}</p>{/if}

    <div class="efields">
      {#each elicitation.fields as f (f.name)}
        {@const id = `el-${elicitation.id ?? "x"}-${f.name}`}
        <div class="efield">
          {#if f.type === "boolean"}
            <label class="echeck" for={id}>
              <input {id} type="checkbox" checked={!!draft[f.name]} onchange={(e) => { draft[f.name] = e.currentTarget.checked; }} />
              <span>{labelOf(f)}{#if f.required}<span class="req">*</span>{/if}</span>
            </label>
          {:else}
            <label class="elabel" for={id}>{labelOf(f)}{#if f.required}<span class="req">*</span>{/if}</label>
            {#if f.type === "enum"}
              <select {id} value={String(draft[f.name] ?? "")} required={f.required} onchange={(e) => { draft[f.name] = e.currentTarget.value; }}>
                <option value="">Choose…</option>
                {#each f.options ?? [] as opt (opt.value)}
                  <option value={opt.value}>{opt.title}</option>
                {/each}
              </select>
            {:else if f.type === "multiselect"}
              <div class="emulti" role="group" aria-label={labelOf(f)}>
                {#each f.options ?? [] as opt (opt.value)}
                  {@const checked = Array.isArray(draft[f.name]) && (draft[f.name] as string[]).includes(opt.value)}
                  <button type="button" class="qopt" class:on={checked} aria-pressed={checked} onclick={() => toggleMulti(f.name, opt.value)}>
                    <span class="qnum">{checked ? "✓" : ""}</span>
                    <span class="qlabel">{opt.title}</span>
                  </button>
                {/each}
              </div>
            {:else if f.type === "number" || f.type === "integer"}
              <input {id} type="number" step={f.type === "integer" ? "1" : "any"} min={f.minimum} max={f.maximum} required={f.required} value={String(draft[f.name] ?? "")} oninput={(e) => { draft[f.name] = e.currentTarget.value; }} />
            {:else}
              <input {id} type="text" minlength={f.minLength} maxlength={f.maxLength} required={f.required} spellcheck="false" value={String(draft[f.name] ?? "")} oninput={(e) => { draft[f.name] = e.currentTarget.value; }} />
            {/if}
          {/if}
          {#if f.description}<small class="efdesc">{f.description}</small>{/if}
        </div>
      {/each}
    </div>

    {#if error}<p class="eerr" role="alert">{error}</p>{/if}

    <div class="eacts">
      <button type="button" disabled={busy} onclick={() => respond("elicit:cancel")}>Cancel</button>
      <button type="button" disabled={busy} onclick={() => respond("elicit:decline")}>Decline</button>
      <button type="submit" class="go" disabled={busy}>{busy ? "Sending…" : "Submit"}</button>
    </div>
  </form>
{:else}
  <div class="edone">
    <div class="edone-head">
      <i aria-hidden="true" class="codicon codicon-checklist"></i>
      <span>{elicitation.title || elicitation.message}</span>
      <small class="eaction">{elicitation.action === "accept" ? "Submitted" : elicitation.action === "decline" ? "Declined" : "Cancelled"}</small>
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
  .efield input:not([type="checkbox"]), .efield select { width: 100%; min-height: 29px; padding: 4px 8px; border: 1px solid var(--edge-2); border-radius: 2px; background: var(--field); color: var(--ink-hi); font: inherit; user-select: text; }
  .efield input:not([type="checkbox"]):focus, .efield select:focus { outline: 0; border-color: var(--ink-hi); }
  .emulti { display: flex; flex-direction: column; gap: 4px; }
  .qopt { display: flex; align-items: center; gap: 8px; width: 100%; padding: 5px 8px; border: 1px solid var(--edge-2); border-radius: 2px; background: var(--well); color: var(--ink); text-align: left; }
  .qopt:hover, .qopt:focus-visible { border-color: var(--ink-hi); background: var(--hover-2); color: var(--ink-hi); }
  .qopt.on { border-color: var(--blue); background: var(--hover-2); color: var(--ink-hi); }
  .qnum { display: grid; place-items: center; flex: none; width: 18px; height: 18px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--panel); color: var(--ink-2); font: 600 11px/16px var(--mono); }
  .qopt.on .qnum { background: var(--blue); border-color: var(--blue); color: var(--on); }
  .qlabel { flex: 1; min-width: 0; overflow-wrap: anywhere; }
  .efdesc { font-size: 11.5px; color: var(--ink-3); }
  .eerr { margin: 2px 0 0; color: var(--madder); font-size: 12px; }
  .eacts { display: flex; justify-content: flex-end; gap: 6px; margin-top: 4px; }
  .eacts button { min-height: 28px; padding: 0 12px; border: 1px solid var(--edge); border-radius: 2px; color: var(--ink-hi); }
  .eacts button:hover:enabled { background: var(--hover-2); border-color: var(--ink-hi); }
  .eacts .go { background: var(--blue); border-color: var(--blue); color: var(--on); font-weight: 600; }
  .eacts .go:hover:enabled { background: var(--blue-hover); }
  .eacts button:disabled { opacity: 0.5; cursor: default; }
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
