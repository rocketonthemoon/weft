<script lang="ts">
  import { tick, untrack } from "svelte";
  import type { Agents, Mark, Option, Request, Picture } from "./agents.svelte.ts";
  import { fitting, mention, mentions } from "./mention.ts";
  import { isDesign } from "./draw.svelte.ts";
  import { key as onKey } from "./shortcuts.ts";
  import Pick from "./Pick.svelte";
  import ModelPick from "./ModelPick.svelte";
  import Marks from "./Marks.svelte";
  import { setNote } from "./markNotes.ts";

  import { many } from "./usage.ts";
  import { AIM_GUARD_MS, LateStop, toAimRect, type AimRect } from "./aim.ts";

  let { agents, draft = $bindable(), pages, activePage = "", sketching = null, onsketch, onpage, onpowers, onusage, onschedule, onnone, onsent, onanswer, onerror }: {
    agents: Agents; draft: Request; pages: string[]; activePage?: string; sketching?: number | null; onsketch?: (m: Mark) => void;
    onpage: (page: string) => void; onpowers: () => void; onusage: (again?: boolean) => void; onschedule: (text?: string) => void; onnone: () => void; onsent: () => void; onanswer: (choice: string, instead?: Request) => Promise<void>; onerror: (e: unknown) => void;
  } = $props();

  let box: HTMLTextAreaElement;
  let picker: HTMLInputElement;
  let found = $state.raw<{ icon: string; name: string; note?: string; take: () => void }[]>([]);
  let at = $state(0);
  let word = { from: 0, to: 0 };
  let asked = 0;

  const mac = /Mac/.test(navigator.platform);
  const t = $derived(agents.thread);
  const empty = $derived(!draft.text.trim() && !draft.images.length && !draft.files.length);
  const begun = $derived(!empty || draft.marks.length > 0);
  const name = $derived(agents.agent?.name ?? "the agent");
  const short = (p: string) => p.slice(p.lastIndexOf("/") + 1);
  const full = $derived(t?.size && t.used ? Math.min(100, Math.round((t.used / t.size) * 100)) : 0);

  // While the agent asks, words can go with a no. Who began to write before it asked meant something else, so with Enter that waits, as always while it works.
  const asks = $derived(agents.question?.tool?.choices ?? []);
  let came = 0; // the question that shows now
  const which = $derived(agents.question && `${t?.id} ${agents.question.id}`);
  $effect(() => { if (which !== undefined) came = Date.now(); });
  const only = (kind: string) => { const l = asks.filter((c) => c.kind === kind); return l.length === 1 ? l[0] : undefined; };
  const no = $derived(only("reject_once"));
  let older = $state(false);
  $effect(() => { void [agents.question?.id, agents.open]; older = untrack(() => begun); });
  $effect(() => { if (!begun) older = false; });
  // A question with nothing to say no to, such as which of two ways: other words are an answer too.
  const free = $derived(asks.length > 0 && !asks.some((c) => c.kind.startsWith("reject")));
  const instead = $derived((!!no || free) && !older);

  let sending = $state(false);
  let sendSeq = 0;
  const isQuestion = $derived(!!agents.question?.tool?.question);
  const hasReply = $derived(!empty || (isQuestion && !older && (draft.marks.length > 0 || draft.files.length > 0 || !!draft.about)));
  async function reject() {
    if (sending || !(no || free) || !hasReply) return;
    if (command.test(draft.text)) return send(); // the question stays
    if (isQuestion) {
      const q = agents.question;
      const seq = ++sendSeq;
      sending = true;
      try {
        if (!q || !(await pictured()) || agents.question?.id !== q.id) return;
        const { more, ...r } = $state.snapshot(draft) as Request;
        if (more) r.text = `${r.text}\n\n---\n${more}`;
        const project = agents.project;
        const from = agents.open;
        draft = { text: "", images: [], about: null, marks: [], files: [] };
        was = "";
        found = [];
        await onanswer("custom", r).catch((e) => { if (agents.project !== project) return; back(from, r); if (agents.open === from) fail(e); else onerror(e); });
      } finally {
        if (seq === sendSeq) sending = false;
      }
      return;
    }
    if (!no) {
      const from = agents.open;
      try { await agents.act("stop"); }
      catch (e) { if (agents.open === from) fail(e); else onerror(e); return; }
      if (agents.open !== from) return;
      return send();
    }
    const q = agents.question;
    const choice = no.id;
    const seq = ++sendSeq;
    sending = true;
    try {
      if (!q || !(await pictured()) || agents.question?.id !== q.id) return;
      const { more, ...r } = $state.snapshot(draft) as Request;
      if (more) r.text = `${r.text}\n\n---\n${more}`;
      const project = agents.project;
      const from = agents.open;
      draft = { text: "", images: [], about: null, marks: [], files: [] };
      was = "";
      found = [];
      await onanswer(choice, r).catch((e) => { if (agents.project !== project) return; back(from, r); if (agents.open === from) fail(e); else onerror(e); });
    } finally {
      if (seq === sendSeq) sending = false;
    }
  }
  function back(from: string, r: Request) {
    agents.back(from, r);
  }

  export async function focus() {
    await tick();
    box?.focus();
  }
  export function openModel() {
    if (models.length) opened = primaryModel?.id ?? models[0].id;
    else if (!agents.open) first();
  }
  export function needsModelSelection() {
    return needsModel;
  }
  export function promptModel() {
    if (primaryModel) {
      setHint("Choose a model before sending.", false, "choose-model");
      opened = primaryModel.id;
    } else {
      setHint("Loading models. Choose one before sending.", false, "loading-models");
      if (t) { wants = true; wantId = t.id; }
      else first();
    }
  }

  /** What weft does itself with a message. */
  const command = /^\s*\/(usage|cost|goal|schedule)(\s|$)/;
  type HintKind = "" | "choose-model" | "loading-models";
  let hint = $state(""); // why nothing was sent
  let hintKind = $state<HintKind>("");
  let bad = $state(false); // it went wrong
  function setHint(text: string, isBad = false, kind: HintKind = "") { hint = text; bad = isBad; hintKind = kind; }
  function clearHint() { hint = ""; bad = false; hintKind = ""; }
  /** What goes wrong here is said here, where the person looks. */
  function fail(e: unknown) { setHint(e instanceof Error ? e.message : String(e), true); }
  /** True if there is nothing to send. */
  function goalAlone(): boolean {
    const m = draft.text.trim().match(/^\/goal(?:\s+(\w+))?$/);
    const word = m?.[1]?.toLowerCase();
    const act = word && ({ clear: "clear", stop: "clear", off: "clear", reset: "clear", cancel: "clear", none: "clear", pause: "pause", resume: "resume" } as Record<string, string>)[word];
    if (!m || (word && !act)) return false;
    if (t?.goal) {
      draft.text = "";
      found = [];
      clearHint();
      if (act) agents.act("goal", { do: act }).catch(fail);
      return true;
    }
    setHint(word ? "There is no goal in this thread." : "Write what should be true when it is done, such as: /goal all tests pass");
    return true;
  }

  function usage() {
    draft.text = "";
    found = [];
    onusage();
  }

  /** The picture of what was marked a moment ago goes with it. False if the person went to another thread meanwhile. */
  async function pictured() {
    const at = agents.open;
    while (agents.marking) await agents.marking;
    return agents.open === at;
  }

  /** Whether a message starts a turn of its own instead of going midway. */
  const waitsDone = (text: string, commands: { name: string }[] = []) => {
    const s = text.trim();
    if (/^\/goal(?:\s|$)/.test(s)) return true;
    const first = s.split(/[\s\n]/, 1)[0];
    return first.startsWith("/") && commands.some((c) => c.name === first.slice(1));
  };

  // A first message waits until the agent has started. Only then weft knows whether a model must be chosen for it.
  let held = $state<{ agent: string; project: unknown; go: () => void } | null>(null);
  /** Whether the message waits. */
  function hold(go: () => void) {
    if (!agents.agent || primaryModel || agents.entries.length || (t && t.status !== "starting")) return false;
    if (!t && !agents.coming) preload();
    if (!t && !agents.coming) return false;
    held = { agent: agents.agent.id, project: agents.project, go };
    setHint("Loading models. It is sent as soon as they are there.", false, "loading-models");
    return true;
  }
  $effect(() => {
    if (!held) return;
    const same = agents.agent?.id === held.agent && agents.project === held.project;
    if (same && (t ? t.status === "starting" : agents.coming)) return;
    const { go } = held;
    held = null;
    if (hintKind === "loading-models") clearHint();
    if (same && t) untrack(go);
  });

  /** Steers the active turn mid-flight via ACP _session/steering without stopping it. */
  export async function steer() {
    if (sending) return;
    if (empty) return;
    const seq = ++sendSeq;
    sending = true;
    try {
      if (!(await pictured()) || empty) return;
      if (!agents.agent) return onnone();
      if (needsModel) {
        promptModel();
        return;
      }
      const { more, ...r } = $state.snapshot(draft) as Request;
      if (more) r.text = `${r.text}\n\n---\n${more}`;
      const project = agents.project;
      let from = agents.open;
      draft = { text: "", images: [], about: null, marks: [], files: [] };
      was = "";
      found = [];
      clearHint();
      onsent();
      if (seq === sendSeq) sending = false;
      try {
        await agents.steer(r, (id) => { from = id; });
      } catch (e) {
        if (agents.project !== project) return;
        back(from, r);
        if (agents.open === from) fail(e);
        else onerror(e);
      }
    } finally {
      if (seq === sendSeq) sending = false;
    }
  }

  /** now: the agent stops for it. */
  export async function send(now = false) {
    if (sending) return;
    if (empty) {
      if (draft.marks.length) setHint(draft.marks.length > 1 ? "Write what should change there. A number names its place." : "Write what should change there.");
      return;
    }
    const seq = ++sendSeq;
    sending = true;
    try {
      if (!(await pictured()) || empty) return;
      if (/^\s*\/(usage|cost)\s*$/.test(draft.text)) return usage();
      if (goalAlone()) return;
      const plan = draft.text.match(/^\s*\/schedule(?:\s+([^]*))?$/);
      if (plan) { draft.text = ""; found = []; return onschedule(plan[1]?.trim()); }
      if (!agents.agent) return onnone();
      if (needsModel) {
        promptModel();
        return;
      }
      if (hold(() => send(now))) return;
      const { more, ...r } = $state.snapshot(draft) as Request;
      if (more) r.text = `${r.text}\n\n---\n${more}`;
      const project = agents.project;
      let from = agents.open;
      // At once: what is typed while it is being sent is the next message.
      draft = { text: "", images: [], about: null, marks: [], files: [] };
      was = "";
      found = [];
      clearHint();
      onsent();
      if (seq === sendSeq) sending = false;
      try {
        await agents.send(r, false, now, (id) => { from = id; });
      } catch (e) {
        if (agents.project !== project) return;
        back(from, r);
        if (agents.open === from) fail(e);
        else onerror(e);
      }
    } finally {
      if (seq === sendSeq) sending = false;
    }
  }

  /** The page that goes along, if nothing on it was marked. */
  const pageOnly = $derived(draft.about && !draft.about.element && !draft.about.source ? draft.about.page : "");
  const chip = $derived(draft.about && !(pageOnly && mentions(draft.text, pageOnly)) ? draft.about : null);
  const loose = $derived(draft.files.filter((f) => !mentions(draft.text, f)));
  let was = ""; // the text before what is typed now
  $effect(() => { void agents.open; void draft; was = untrack(() => draft.text); });

  let seeking = false; // files for the word after @
  let searchTimer = 0;
  const cancelSearch = () => { clearTimeout(searchTimer); searchTimer = 0; asked++; seeking = false; };
  $effect(() => () => clearTimeout(searchTimer));

  /** What is typed right now after @ or /. */
  function look(edited = false) {
    clearHint();
    // What the words name goes with them, and no more once its name is taken out.
    if (edited) {
      draft.files = draft.files.filter((f) => !mentions(was, f) || mentions(draft.text, f));
      if (pageOnly && mentions(was, pageOnly) && !mentions(draft.text, pageOnly)) draft.about = null;
    }
    was = draft.text;
    const upTo = draft.text.slice(0, box.selectionStart);
    const m = upTo.match(/(?:^|\s)@([^\s@]*)$/) ?? upTo.match(/^\/(\S*)$/);
    clearTimeout(searchTimer);
    searchTimer = 0;
    const turn = ++asked;
    seeking = false;
    at = 0;
    if (!m) return void (found = []);
    const q = m[1].toLowerCase();
    word = { from: upTo.length - m[1].length - 1, to: upTo.length };
    if (upTo[word.from] === "/") {
      const own = [{ name: "goal", about: "Work until what you write is true" }, ...(t?.goal ? [t.goal.paused ? { name: "goal resume", about: "Go on with the goal" } : { name: "goal pause", about: "Wait after this turn" }, { name: "goal clear", about: "Work no more towards the goal" }] : [])];
      const all = [...own, ...(t?.commands ?? []).filter((c) => !["goal", "usage", "cost", "schedule"].includes(c.name)), { name: "usage", about: "What is left of your plan" }, { name: "schedule", about: "Work later, or at set times" }];
      found = fitting(all, q).map((c) => ({ icon: "symbol-event", name: `/${c.name}`, note: c.about, take: () => {
        if (c.name === "usage") return usage();
        const what = c.name.match(/^goal (\w+)$/)?.[1];
        if (!what) return void put(`/${c.name} `);
        draft.text = "";
        found = [];
        agents.act("goal", { do: what }).catch(fail);
      } }));
      return;
    }
    const places = pages.filter((p) => p.toLowerCase().includes(q)).slice(0, 6).map((p) => ({ icon: "browser", name: p, note: "Page", take: () => { put(`${mention(p)} `); onpage(p); } }));
    const picture = "picture".startsWith(q) ? [{ icon: "file-media", name: "Picture", note: "From this computer", take: () => { put(""); picker.click(); } }] : [];
    found = [...picture, ...places];
    seeking = true;
    const run = async () => {
      searchTimer = 0;
      const files = await agents.files(q).catch(() => []);
      if (turn !== asked) return;
      seeking = false;
      found = [...picture, ...places, ...files.map((f) => ({ icon: "file", name: short(f), note: f.includes("/") ? f.slice(0, f.lastIndexOf("/")) : "", take: () => { put(`${mention(f)} `); if (!draft.files.includes(f)) draft.files.push(f); } }))];
    };
    if (edited) searchTimer = window.setTimeout(run, 120);
    else void run();
  }

  async function put(s: string) {
    cancelSearch();
    draft.text = draft.text.slice(0, word.from) + s + draft.text.slice(word.to);
    was = draft.text;
    found = [];
    await tick();
    box?.focus();
    if (box) box.selectionStart = box.selectionEnd = word.from + s.length;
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
        // A command that is written out needs no choosing.
        if (e.key === "Enter" && draft.text.trim() === found[at].name && /^\/\S+$/.test(found[at].name) && !asks.length) return void send();
        return found[at].take();
      }
    }
    // Also while the files are still being looked for: a list that opens after Esc would take the next Enter.
    if (e.key === "Escape" && (found.length || seeking)) {
      e.preventDefault();
      cancelSearch();
      return void (found = []);
    }
    const yes = e.key === "Enter" ? only("allow_once") : e.key === "Backspace" ? no : undefined;
    if ((e.ctrlKey || e.metaKey) && asks.length && empty) {
      if (!yes) return;
      e.preventDefault();
      if (e.repeat || Date.now() - came < AIM_GUARD_MS) return; // it was meant for the question before, or for none
      onanswer(yes.id).catch(onerror);
    } else if (e.key === "Enter" && !e.shiftKey) {
      e.preventDefault();
      if (instead && !empty) reject();
      else send((e.ctrlKey || e.metaKey) && agents.busy && !asks.length);
    } else if (e.key === "Escape" && (agents.busy || agents.checking || starts) && !t?.stopping) agents.act("stop").catch(onerror);
  }

  async function add(files: Iterable<File>) {
    const target = draft;
    const from = agents.open;
    for (const f of files) {
      if (!/^image\/(png|jpeg|gif|webp)$/.test(f.type)) continue;
      if (f.size > 8 << 20) {
        if (agents.open === from && draft === target) fail(new Error("That picture is larger than 8 MB."));
        continue;
      }
      const url = await new Promise<string>((ok, no) => {
        const r = new FileReader();
        r.onload = () => ok(String(r.result));
        r.onerror = () => no(r.error ?? new Error("Could not read that picture."));
        r.readAsDataURL(f);
      }).catch((e) => {
        if (agents.open === from && draft === target) fail(e);
        return "";
      });
      if (!url) continue;
      if (agents.open !== from || draft !== target) return;
      const page = draft.about?.page || activePage || undefined;
      target.images.push({ data: url.slice(url.indexOf(",") + 1), mime: f.type, ...(f.name ? { name: f.name } : {}), ...(page ? { page } : {}) });
    }
  }

  const WEFT_FILES_MIME = "application/x-weft-files";

  function dropFiles(e: DragEvent) {
    const dt = e.dataTransfer;
    if (!dt) return;
    if (dt.types.includes(WEFT_FILES_MIME)) {
      const raw = dt.getData(WEFT_FILES_MIME);
      if (raw) {
        try {
          const parsed = JSON.parse(raw);
          if (Array.isArray(parsed)) {
            const paths = parsed.filter((x): x is string => typeof x === "string" && x.length > 0);
            if (paths.length) {
              e.preventDefault();
              let added = false;
              for (const p of paths) {
                if (!draft.files.includes(p)) {
                  draft.files.push(p);
                  added = true;
                }
              }
              if (added) box?.focus();
              return;
            }
          }
        } catch {
          // ignore malformed drag payload
        }
      }
    }
    if (!dt.files?.length) return;
    const imgs = [...dt.files].filter((f) => /^image\/(png|jpeg|gif|webp)$/.test(f.type));
    if (!imgs.length) return;
    e.preventDefault();
    add(imgs);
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
    was = draft.text;
    tick().then(() => { box?.focus(); if (box) box.selectionStart = box.selectionEnd = draft.text.length; look(); });
  }

  const starts = $derived(t?.status === "starting" && !!t.queue.length);
  const stopShown = $derived(
    (no || free) && hasReply
      ? isQuestion && (agents.busy || agents.checking || starts)
      : (agents.busy || agents.checking || starts) && empty,
  );
  const lateStop = new LateStop();
  let stopBtn = $state<HTMLButtonElement | undefined>();
  let lastStopRect: AimRect | null = null;
  let wasStopShown = false;
  $effect.pre(() => {
    const shown = stopShown;
    if (wasStopShown && !shown) {
      const r = stopBtn?.isConnected ? stopBtn.getBoundingClientRect() : lastStopRect;
      lateStop.noteStopGone(r ? toAimRect(r) : null, Date.now());
      lastStopRect = null;
    } else if (!wasStopShown && shown) {
      lateStop.clear();
    }
    wasStopShown = shown;
  });
  $effect(() => {
    const el = stopBtn;
    if (!el) return;
    const record = () => {
      const r = el.getBoundingClientRect();
      if (r.width > 0 && r.height > 0) lastStopRect = toAimRect(r);
    };
    record();
    const ro = typeof ResizeObserver === "function" ? new ResizeObserver(record) : null;
    ro?.observe(el);
    window.addEventListener("resize", record, { passive: true });
    return () => {
      ro?.disconnect();
      window.removeEventListener("resize", record);
    };
  });
  function sendClick(e: MouseEvent, now = false) {
    if (lateStop.shouldIgnoreEvent(e, Date.now())) {
      e.preventDefault();
      return;
    }
    void send(now);
  }
  // The agent's own settings: how it asks goes with when weft asks, the rest is for the model.
  const offered = $derived((t?.options ?? []).filter((o) => o.values?.length > 1));
  const mode = $derived(offered.find((o) => o.category === "mode"));
  // Weft can only promise for the agent's own tools what a mode of the agent does.
  const ways = $derived([
    { id: "ask", icon: "lock", name: "Ask always", about: mode && !mode.asks ? `Before everything except looking that goes through weft. ${name} has no way to always ask for the rest` : "Before everything except looking, also files and commands" },
    { id: "risky", icon: "shield", name: "Ask for risky", about: `Before weft pushes, uses a terminal, or changes settings.${mode ? ` For its own commands, ${name} goes by its choice below` : ""}` },
    { id: "full", icon: "shield-alert", name: "Full access", about: `Never. Also says yes when ${name} itself asks` },
  ]);
  const wayItem = $derived(ways.find((w) => w.id === t?.access) ?? ways[1]);
  const way = $derived(wayItem.name);
  const order = (o: Option) => ["model", "thought_level"].indexOf(o.category || o.id) + 1 || 3;
  const models = $derived(offered.filter((o) => o !== mode).sort((a, b) => order(a) - order(b)));
  const primaryModel = $derived(models.find((o) => (o.category || o.id) === "model") ?? models[0]);
  const effort = $derived(models.find((o) => o !== primaryModel && (o.category || o.id) === "thought_level"));
  const extraModels = $derived(models.filter((o) => o !== primaryModel && o !== effort));
  const said = (o: Option) => o.values.find((v) => v.value === o.value)?.name ?? o.value;
  // Require an explicit model choice on every fresh thread (when multiple models exist) so a new thread never silently spends credits on an expensive default.
  let chosenModel = $state<Record<string, boolean>>({});
  const freshThread = $derived(agents.entries.length === 0 && (!t || (t.status !== "working" && t.status !== "asking" && !t.queue.length)));
  const modelUnpicked = $derived(freshThread && !!t && !!primaryModel && primaryModel.values.length > 1 && !chosenModel[t.id]);
  const needsModel = $derived(freshThread && modelUnpicked);
  // Without a thread nobody knows yet what the agent offers. Preload lazily when the user interacts with the composer so opening a project to browse code/canvas never spawns an agent process.
  let wants = $state(false);
  let wantId = $state("");
  let wantSeq = 0;
  let opened = $state(""); // the setting whose menu is open
  let preloadKey = "";
  let preloadState = $state<"idle" | "loading" | "failed">("idle");
  let preloadSeq = 0;
  $effect(() => { void agents.open; void agents.project; clearHint(); opened = ""; lateStop.clear(); lastStopRect = null; });
  $effect(() => {
    const key = agents.project && agents.agent ? `${agents.project}:${agents.agent.id}` : "";
    if (key !== preloadKey) {
      preloadKey = key;
      preloadState = "idle";
      preloadSeq++;
    }
  });
  function preload() {
    if (agents.open || !agents.project || !agents.agent) return;
    if (preloadState === "loading") return;
    const key = `${agents.project}:${agents.agent.id}`;
    preloadKey = key;
    preloadState = "loading";
    const seq = ++preloadSeq;
    agents.soon(agents.agent.id).then((id) => {
      if (seq !== preloadSeq) return;
      preloadState = "idle";
      if (bad) clearHint();
      if (wants && agents.open === id) wantId = id;
    }, (e) => {
      if (seq !== preloadSeq) return;
      preloadState = "failed";
      if (agents.open) return;
      if (wants) {
        wants = false;
        wantId = "";
        fail(e);
      } else {
        setHint(e instanceof Error ? e.message : "Could not load models.", true);
      }
    });
  }
  $effect(() => {
    if (wantId && agents.open !== wantId) {
      wants = false;
      wantId = "";
      return;
    }
    if (wants && wantId && agents.open === wantId && t && t.status !== "starting") {
      wants = false;
      wantId = "";
      if (primaryModel && primaryModel.values.length > 1) {
        if (hintKind === "loading-models") setHint("Choose a model before sending.", false, "choose-model");
        opened = primaryModel.id;
      } else {
        if (hintKind === "loading-models") clearHint();
        opened = models[0]?.id ?? "";
      }
    }
  });
  function first() {
    if (!agents.agent) return onnone();
    wants = true;
    wantId = "";
    if (preloadState === "loading") return; // reuse in-flight preload instead of spawning a second agent process
    const seq = ++wantSeq;
    preloadKey = `${agents.project}:${agents.agent.id}`;
    preloadState = "loading";
    const pSeq = ++preloadSeq;
    agents.soon(agents.agent.id).then((id) => {
      if (pSeq === preloadSeq) { preloadState = "idle"; if (bad) clearHint(); }
      if (seq !== wantSeq) return;
      if (agents.open === id) wantId = id;
      else { wants = false; wantId = ""; }
    }, (e) => {
      if (pSeq === preloadSeq) preloadState = "failed";
      if (seq === wantSeq) { wants = false; wantId = ""; }
      if (pSeq !== preloadSeq || agents.open) return;
      fail(e);
    });
  }
  const src = (p: Picture) => `data:${p.mime};base64,${p.data}`;
  const set = async (option: string, value: string): Promise<boolean> => {
    const tid = t?.id;
    const isPrimary = !!tid && !!primaryModel && option === primaryModel.id;
    try {
      await agents.act("option", { option, value });
      if (isPrimary && tid) {
        chosenModel = { ...chosenModel, [tid]: true };
        if (hintKind === "choose-model" || hintKind === "loading-models") clearHint();
      }
      return true;
    } catch (e) {
      onerror(e);
      return false;
    }
  };
</script>

<div class="composer">
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div class="field" ondragover={(e) => { if (e.dataTransfer?.types.includes("Files") || e.dataTransfer?.types.includes(WEFT_FILES_MIME)) { e.preventDefault(); if (e.dataTransfer.types.includes(WEFT_FILES_MIME)) e.dataTransfer.dropEffect = "copy"; } }} ondrop={dropFiles}>
  {#if found.length}
    <div class="found" id="found" role="listbox" aria-label="Add">
      {#each found as f, i (i)}
        <!-- svelte-ignore a11y_click_events_have_key_events -->
        <div class="row" class:on={i === at} id="found-{i}" role="option" aria-selected={i === at} title={f.note} tabindex="-1" onpointerdown={(e) => e.preventDefault()} onclick={f.take}><i aria-hidden="true" class="codicon codicon-{f.icon}"></i><span>{f.name}</span><small>{f.note ?? ""}</small></div>
      {/each}
    </div>
  {/if}
  {#if draft.marks.length}<Marks list={draft.marks} {onsketch} {sketching} onremove={(m) => { draft.marks = draft.marks.filter((x) => x !== m); clearHint(); box.focus(); }} onnote={(m, note) => setNote(m, note)} />{/if}
  {#if draft.images.length}
    <ul class="pictures" aria-label="Attached pictures">
      {#each draft.images as p, i (i)}
        <li title={[p.name || `Image ${i + 1}`, p.page].filter(Boolean).join("\n")}>
          <span class="picture"><img src={src(p)} alt={p.name || `Image ${i + 1}`} /></span>
          <span class="pic-what">
            <strong>{#if draft.images.length > 1}<b>{i + 1}</b>{/if}<span>{p.name || `Image ${i + 1}`}</span></strong>
            {#if p.page}<small>{p.page}</small>{/if}
          </span>
          <button class="icon" aria-label={draft.images.length > 1 ? `Remove ${p.name || `picture ${i + 1}`}` : "Remove the picture"} title="Remove" onclick={() => draft.images.splice(i, 1)}><i aria-hidden="true" class="codicon codicon-close"></i></button>
        </li>
      {/each}
    </ul>
  {/if}
  {#if (draft.images.length || draft.marks.length) && t?.met && !t.images}<p class="warn" role="status">{name} can't see pictures. It gets the text about them.</p>{/if}
  {#if chip || loose.length || draft.more}
    <div class="chips">
      {#if draft.more}<span class="chip" title={draft.more}><i aria-hidden="true" class="codicon codicon-note"></i><span>Details for the agent</span><button aria-label="Remove the details for the agent" onclick={() => (draft.more = undefined)}><i aria-hidden="true" class="codicon codicon-close"></i></button></span>{/if}
      {#if chip}
        <span class="chip page" title={chip.element}><i aria-hidden="true" class="codicon codicon-browser"></i><span>{chip.page}</span><button aria-label="Remove {chip.page}" title="Remove" onclick={() => (draft.about = null)}><i aria-hidden="true" class="codicon codicon-close"></i></button></span>
        {#if chip.source}<span class="chip" title={chip.source}><i aria-hidden="true" class="codicon codicon-file-code"></i><span>{short(chip.source)}</span></span>{/if}
      {/if}
      {#each loose as f (f)}<span class="chip" title={f}><i aria-hidden="true" class="codicon codicon-{isDesign(f) ? 'symbol-color' : 'file'}"></i><span>{short(f)}</span><button aria-label="Remove {f}" title="Remove" onclick={() => (draft.files = draft.files.filter((x) => x !== f))}><i aria-hidden="true" class="codicon codicon-close"></i></button></span>{/each}
    </div>
  {/if}
  <!-- No spell checker: a request is full of names of files and functions, and each would have a red line. -->
  <textarea spellcheck="false" readonly={sending} bind:this={box} bind:value={draft.text} onbeforeinput={() => (was = draft.text)} oninput={() => look(true)} onclick={() => { preload(); look(); }} onfocus={preload} onkeydown={key} onpaste={paste} onblur={() => { cancelSearch(); found = []; }}
    aria-label="Message {name}" aria-controls={found.length ? "found" : undefined} aria-expanded={found.length > 0} aria-activedescendant={found.length ? `found-${at}` : undefined} role="combobox" aria-autocomplete="list"
    placeholder={(no || free) ? (isQuestion ? "Answer above, or write your own answer" : "Answer above, or say what to do instead") : t?.commands.length === 0 && t.status !== "starting" ? "Ask for a change. @ adds context" : "Ask for a change. @ adds context, / shows commands"}></textarea>
  {#if hint}<p class="hint" class:bad role={bad ? "alert" : "status"}>{hint}</p>
  {:else if /^\s*\/goal\s*$/.test(draft.text) && !t?.goal}<p class="hint">Write what should be true when it is done, such as: all tests pass</p>{/if}
  <div class="foot">
    <button class="icon" aria-label="Add a file, page or picture" title="Add a file, page or picture" onclick={more}><i aria-hidden="true" class="codicon codicon-add"></i></button>
    {#if t?.size}<button class="icon full" class:near={full >= 90} aria-label="Context {full}% full" title="Context: {full}% full. {many(t.used ?? 0)} of {many(t.size)} tokens" onclick={() => onusage(true)}>
      <svg viewBox="0 0 16 16" width="16" height="16" aria-hidden="true"><circle cx="8" cy="8" r="6" /><circle class="in" cx="8" cy="8" r="6" pathLength="100" stroke-dasharray="{full} 100" /></svg></button>{/if}
    <span class="space"></span>
    {#if (no || free) && hasReply}
      {#if isQuestion && (agents.busy || agents.checking || starts)}
        <button bind:this={stopBtn} class="icon round" aria-label="Stop" title={t?.stopping ? "Stopping" : "Stop (Esc)"} disabled={t?.stopping} onclick={() => agents.act("stop").catch(onerror)}><i aria-hidden="true" class="codicon codicon-debug-stop"></i></button>
      {/if}
      <button class="words" class:first={instead} disabled={sending} aria-busy={sending || undefined} title={instead ? "Enter" : ""} onclick={reject}>{no ? "Reject and say this" : "Answer this"}</button>
    {:else if (agents.busy || agents.checking || starts) && empty}
      <button bind:this={stopBtn} class="icon round" aria-label="Stop" title={t?.stopping ? "Stopping" : agents.checking ? "Stop the checks (Esc)" : "Stop (Esc)"} disabled={t?.stopping} onclick={() => agents.act("stop").catch(onerror)}><i aria-hidden="true" class="codicon codicon-debug-stop"></i></button>
    {:else if agents.busy && !empty && !asks.length}
      <button class="words" disabled={sending} title={`Wait for ${name} to finish (Enter)`} onclick={() => send(false)}>Queue</button>
      {#if t?.midway && !waitsDone(draft.text, t.commands)}
        <button class="words first" disabled={sending || t?.stopping} aria-busy={sending || undefined} title={`Send mid-turn to ${name} without stopping`} onclick={() => steer()}>Steer</button>
        <button class="words" disabled={sending || t?.stopping} title={`Stop ${name} and send this now (${onKey("Mod", mac)}${mac ? "" : "+"}${onKey("Enter", mac)})`} onclick={(e) => sendClick(e, true)}>Interrupt &amp; send</button>
      {:else}
        <button class="words first" disabled={sending || t?.stopping} aria-busy={sending || undefined} title={`Stop ${name} and send this now (${onKey("Mod", mac)}${mac ? "" : "+"}${onKey("Enter", mac)})`} onclick={(e) => sendClick(e, true)}>Interrupt &amp; send</button>
      {/if}
    {:else}
      <button class="icon round" aria-label="Send" aria-busy={sending || undefined} title={!agents.agent ? "Choose an agent first" : sending ? "Preparing message" : agents.busy ? `Send (Enter). ${name} reads it ${t?.midway && !waitsDone(draft.text, t.commands) ? "between two steps" : "when it is done"}. ${onKey("Mod", mac)}${mac ? "" : "+"}${onKey("Enter", mac)} stops it and sends now` : "Send (Enter)"} disabled={sending || (empty && !draft.marks.length)} onclick={(e) => sendClick(e)}><i aria-hidden="true" class="codicon {sending ? 'codicon-loading codicon-modifier-spin' : 'codicon-arrow-up'}"></i></button>
    {/if}
  </div>
  </div>
  {#if t || agents.agent}
    <div class="set">
      <div class="models">
      {#if !t || (t.status === "starting" && !models.length)}
        {@const loading = !!t || preloadState === "loading" || (wants && !agents.open)}
        <button class="option" class:warn={needsModel} disabled={loading} title={loading ? `Loading available models from ${name}` : "Choose the model and how hard it thinks"} onclick={first}><span>{loading ? "Loading models…" : "Choose model"}</span><i aria-hidden="true" class="codicon codicon-chevron-down"></i></button>
      {/if}
      {#if primaryModel}
        <ModelPick
          bind:open={() => opened === primaryModel.id, (v) => { if (v) opened = primaryModel.id; else if (opened === primaryModel.id) opened = ""; }}
          model={primaryModel}
          {effort}
          unpicked={modelUnpicked}
          disabled={t?.status === "starting"}
          onpick={set}
          onclosed={() => box.focus()}
        />
      {/if}
      {#each extraModels as o (o.id)}
        <Pick bind:open={() => opened === o.id, (v) => { if (v) opened = o.id; else if (opened === o.id) opened = ""; }} label="{o.name}: {said(o)}" title={o.name} menu={o.name} disabled={t?.status === "starting"} onclosed={() => box.focus()}
          groups={[{ value: o.value, items: o.values, take: (v) => set(o.id, v) }]}><span><span class="d">{o.name}</span>{" "}{said(o).replace(/ \(recommended\)$/i, "")}</span><i aria-hidden="true" class="codicon codicon-chevron-down"></i></Pick>
      {/each}
      </div>
      {#if t}
        <Pick end iconOnly label="What the agent may do in weft: {way}{mode ? `. ${name} itself: ${said(mode)}` : ''}" title="You are asked first: {way}{mode ? `. ${name} itself: ${said(mode)}` : ''}" menu="When you are asked first" warn={t.access === "full"} onclosed={() => box.focus()}
          groups={[{ name: "In weft", value: t.access, items: ways.map((w) => ({ value: w.id, icon: w.icon, warn: w.id === "full", name: w.name, about: w.about })), take: (access) => agents.act("access", { access }).catch(onerror) },
            ...(mode ? [{ name: t.access === "full" ? `${name} itself. weft says yes for you now` : `${name} itself, for its own files and commands`, warn: t.access === "full", value: mode.value, items: mode.values, take: (v: string) => set(mode.id, v) }] : [])]}
          last={{ name: "Choose what agents can do", take: onpowers }}><i aria-hidden="true" class="codicon codicon-{wayItem.icon}"></i></Pick>
      {/if}
    </div>
  {/if}
  <input class="sr" type="file" tabindex="-1" aria-hidden="true" accept="image/png,image/jpeg,image/gif,image/webp" multiple bind:this={picker} onchange={() => { add([...(picker.files ?? [])]); picker.value = ""; }} />
</div>

<style>
  .composer { position: relative; flex: none; padding: 23px 8px 12px; }
  .field { display: flex; flex-direction: column; gap: 6px; min-height: 92px; padding: 9px 8px 7px 10px; border: 1px solid var(--edge); border-radius: 2px; background: var(--well); }
  .field:focus-within { border-color: var(--ink-hi); }
  .d { color: var(--ink-3); }
  textarea { flex: 1; width: 100%; min-height: 40px; max-height: min(180px, 22vh); field-sizing: content; padding: 0; border: 0; outline: 0; resize: none; background: none; color: var(--ink); font: inherit; user-select: text; }
  textarea::placeholder { color: var(--ink-3); }
  .words { flex: none; min-height: 28px; padding: 2px 13px; border: 1px solid var(--edge); border-radius: 2px; }
  .words:hover { background: var(--hover-2); border-color: var(--ink-hi); }
  .words.first { background: var(--blue); border-color: var(--blue); color: var(--on); font-weight: 600; }
  .words.first:hover { background: var(--blue-hover); }
  .foot { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; min-width: 0; margin-left: -4px; }
  .space { flex: 1; }
  .set { display: flex; align-items: center; flex-wrap: nowrap; gap: 6px; min-width: 0; padding: 6px 0 0; }
  .models { display: flex; flex: 1 1 auto; flex-wrap: nowrap; gap: 6px; min-width: 0; }
  .option { display: flex; align-items: center; gap: 5px; min-width: 0; height: 26px; padding: 0 5px 0 8px; overflow: hidden; border: 1px solid var(--edge); border-radius: 2px; background: var(--field); color: var(--ink); white-space: nowrap; }
  .option span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .option:hover:enabled { background: var(--raised); border-color: var(--ink-hi); color: var(--ink-hi); }
  .option.warn, .option.warn:hover:enabled { border-color: var(--weld); color: var(--weld); }
  .option:disabled { cursor: default; border-color: var(--edge-off); color: var(--off); }
  .option i { flex: none; font-size: 14px; }
  .icon { display: grid; place-items: center; flex: none; width: 24px; height: 24px; border-radius: 2px; }
  .icon:hover:enabled { background: var(--hover-2); }
  .icon.on { background: var(--blue); color: var(--on); }
  .icon.on:hover:enabled { background: var(--blue-hover); }
  .icon:disabled { color: var(--off); cursor: default; }
  .icon.round { width: 28px; height: 28px; background: var(--blue); color: var(--on); }
  .icon.round[aria-label="Stop"] { border: 1px solid var(--edge); background: none; color: var(--ink); }
  .icon.round:hover:enabled { background: var(--blue-hover); }
  .icon.round[aria-label="Stop"]:hover:enabled { background: var(--hover-2); }
  .icon.round:disabled { background: var(--over); color: var(--off); }
  .hint { margin: 0; padding: 0 10px 6px; color: var(--ink-3); overflow-wrap: anywhere; }
  .hint.bad { color: var(--madder); }
  .full circle { fill: none; stroke: var(--edge); stroke-width: 2; }
  .full .in { stroke: var(--ink-hi); transform: rotate(-90deg); transform-origin: center; transition: stroke-dasharray 300ms; }
  .full.near .in { stroke: var(--weld); }
  @media (prefers-reduced-motion: reduce) { .full .in { transition: none; } }
  .pictures { display: flex; flex-direction: column; gap: 3px; margin: 0; padding: 0; list-style: none; max-height: min(160px, 22vh); overflow-y: auto; }
  .pictures li { display: flex; flex: none; align-items: center; gap: 10px; min-height: 48px; padding: 4px; background: var(--over); }
  .picture { display: grid; place-items: center; flex: none; width: 64px; height: 40px; overflow: hidden; background: var(--canvas, var(--table)); }
  .picture img { display: block; width: 100%; height: 100%; object-fit: cover; object-position: 0 50%; }
  .pic-what { display: flex; flex: 1; flex-direction: column; min-width: 0; }
  .pic-what strong { display: flex; align-items: center; gap: 6px; font-weight: 600; color: var(--ink-hi); }
  .pic-what strong span, .pic-what small { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .pic-what small { font: 12px/18px var(--mono); color: var(--ink-3); }
  .pic-what b { display: grid; place-items: center; flex: none; width: 16px; height: 16px; background: var(--blue); color: var(--on); font-size: 11px; font-weight: 600; }
  .chips { display: flex; flex-wrap: wrap; gap: 6px; }
  .chip { display: inline-flex; align-items: center; gap: 6px; max-width: 100%; height: 24px; padding: 0 8px; border-radius: 2px; background: var(--over); font: 12px/24px var(--mono); }
  .chip.page { color: var(--ink-hi); }
  .chip.page i { color: inherit; }
  .chip i { font-size: 14px; color: var(--ink-3); }
  .chip span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .chip button { display: grid; place-items: center; flex: none; width: 24px; height: 24px; margin-right: -6px; border-radius: 2px; }
  .chip button:hover { background: var(--hover-2); }
  .warn { margin: 0; color: var(--weld); font-size: 12px; }
  .found { position: absolute; left: 8px; right: 8px; bottom: calc(100% - 19px); z-index: 8; max-height: min(264px, calc(100vh - 220px)); overflow: auto; padding: 4px 0; background: var(--over); box-shadow: 0 0 0 3px var(--panel); }
  .row { display: flex; align-items: center; gap: 8px; width: 100%; height: 26px; padding: 0 10px; text-align: left; cursor: pointer; }
  .row span { flex: none; max-width: 60%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .row small { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ink-3); font-size: 12px; }
  .row:hover { background: var(--hover); }
  .row.on { --ink-3: var(--ink-2); background: var(--hover-2); color: var(--ink-hi); }
</style>
