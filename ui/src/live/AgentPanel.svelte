<script lang="ts">
  import { mentions } from "./mention.ts";
  import { getContext, tick, untrack, type ComponentProps, type Snippet } from "svelte";
  import { parts, type Agents, type Entry, type Request, type Thread, type Waiting } from "./agents.svelte.ts";
  import { shell, type Checks, type Process } from "./api.ts";
  import type { Bar } from "./Bars.svelte";
  import ChecksCard from "./ChecksCard.svelte";
  import Composer from "./Composer.svelte";
  import GoalStrip from "./GoalStrip.svelte";
  import VariationBar from "./VariationBar.svelte";
  import { compacted, gives, has, folded, lastOf, now, part, requests, rows, step, wentWrong } from "./steps.ts";
  import Says from "./Says.svelte";
  import { extractQuickChoices } from "./markdown.ts";
  import { menuKeys } from "./menu.ts";
  import State from "./State.svelte";
  import { kinds, many, took } from "./usage.ts";
  import { often } from "./schedule.ts";
  import type { Mark, Schedule } from "./agentTypes.ts";
  import { finalizeMarkForSend } from "./sketch.ts";
  import Marks from "./Marks.svelte";
  import UsageStrip from "./UsageStrip.svelte";
  import Behind from "./Behind.svelte";
  import { behind, how, runs, type Work } from "./behind.ts";
  import Thumb from "./Thumb.svelte";
  import ToolCard from "./ToolCard.svelte";
  import type { View } from "./given.ts";
  import type { Git } from "./git.svelte.ts";
  import type { WebTab } from "./webs.svelte.ts";

  let { agents, ideas, draft = $bindable(), unsent, follow = $bindable(), pages, activePage = "", design, sketching = null, onsketch, onpage, reviewing, onplan, onpropose, onreview, onsettings, onpowers, ondetails, reading, onread, schedules, onschedule, onterminal, onerror, onnote, web, onweb, onsee, checks, onchecks, behindShown, onbehind, git, ongit, onrequest }: {
    git: Git; ongit: () => void; onrequest: () => void;
    ideas: Snippet<[string]>; // what a design looks like, from its file
    behindShown: string; onbehind: (e: Entry) => void;
    checks?: Checks | null; onchecks: (use: boolean) => void;
    web?: WebTab; onweb: (what: "stop" | "exa") => void; onsee: () => void;
    agents: Agents; draft: Request; unsent: Set<string>; follow: boolean; pages: string[]; activePage?: string; design: boolean; sketching?: number | null; onsketch?: (m: Mark) => void;
    onpage: (page: string) => void; onplan: (list: Process[]) => void; onpropose: ComponentProps<typeof Says>["onpropose"];
    reviewing: boolean; onreview: () => void; onsettings: () => void; onpowers: () => void; ondetails: () => void; reading: boolean; onread: () => void; schedules: Schedule[]; onschedule: (text?: string) => void; onterminal?: () => void; onerror: (e: unknown) => void; onnote: (s: string, brief?: boolean, acts?: Bar["acts"]) => void;
  } = $props();

  /** The files that went with a request and are not named in it. */
  const loose = (e: Entry) => (e.files ?? []).filter((f) => !mentions(e.text ?? "", f));

  // What is left of the plan. Only the provider knows it, so the agent is asked each time.
  let plan = $state<{ thread: string; asking: boolean; untold: boolean; wrong: string } | null>(null);
  const activePlan = $derived(plan?.thread === agents.open ? plan : null);
  async function usage(again = false) {
    if (again && plan?.thread === agents.open) return void (plan = null);
    if (!agents.agent) return none();
    try {
      let thread = agents.open;
      if (!agents.thread) {
        plan = { thread: "", asking: true, untold: false, wrong: "" };
        thread = await agents.start(agents.agent.id);
        if (agents.open !== thread) { if (!plan?.thread) plan = null; return; }
      }
      plan = { thread, asking: true, untold: false, wrong: "" };
      const say = (more: object) => { if (plan?.thread === thread) plan = { ...plan, asking: false, ...more }; };
      try {
        const { told } = await agents.act("usage") as { told?: boolean };
        say({ untold: !told });
      } catch (e) { say({ wrong: e instanceof Error ? e.message : String(e) }); }
    } catch (e) { plan = null; onerror(e); }
  }

  const openFile = getContext<(path: string, line?: number) => void>("file");
  const view = getContext<((v: View) => void) | undefined>("view");
  let menu = $state<"" | "new" | "list" | "more">("");
  let openThought = $state<Record<number, boolean>>({});
  let opened = $state<Record<string, boolean>>({}); // the steps whose command and output show
  const copy = (s: string) => void navigator.clipboard.writeText(s).then(() => onnote("Copied", true), onerror);
  const asker = (e: Entry) => { const of = e.of && agents.every.find((x) => x.sub?.id === e.of); return of ? `${of.tool!.title}, a subagent,` : t ? agentName(t.agent) : "The agent"; };
  const thoughtOpen = (id: number) => openThought[id] ?? agents.details;
  let edits = $state(false);
  let workChoice = $state<boolean | null>(null);
  let allowEditsTurn = $state<number | null>(null);
  let dismissedToolHint = $state<Record<string, boolean>>({});
  const autoAnswered = new Set<number>();
  let again = $state<{ id: number; text: string } | null>(null);
  let composer: Composer | undefined = $state();
  let high = $state(0);
  let scroller: HTMLElement | undefined = $state();
  let atEnd = $state(true);
  let top = 0; // where the thread was when that was found
  let hidden = $state(false); // the question of this thread is out of sight
  // Threads that ask while the person looks at another one. Hide cross-thread sign-in banners while the active thread is signing in itself.
  const others = $derived(agents.calls.filter((x) => x.id !== agents.open && !(t && x.parent === t.id) && !(t?.signing && x.status === "signin")));
  const call = $derived(agents.calls.find((x) => x.id === agents.open && hidden) ?? others[0]);
  const detailKeys = /Mac/.test(navigator.platform) ? "⇧⌘O" : "Ctrl+Shift+O";
  // Each step, with its time. One can look for some of them.
  let words = $state("");
  let wrong = $state(false);
  const sought = $derived(agents.details && (wrong || !!words.trim()));
  $effect(() => { if (!agents.details) { words = ""; wrong = false; } });
  $effect(() => { void agents.details; void words; void wrong; since = null; });
  $effect(() => { void agents.open; openThought = {}; edits = false; workChoice = null; stopping = new Set(); allowEditsTurn = null; autoAnswered.clear(); plan = null; menu = ""; words = ""; wrong = false; });
  const clock = (ms: number) => new Date(ms).toLocaleTimeString(undefined, { hour: "numeric", minute: "2-digit", second: "2-digit" });
  let room = $state(0);
  const low = $derived(room > 0 && room < 560); // then what lies between the thread and the message is as small as it can be
  let line = $state(false); // all that waits to be sent shows
  $effect(() => { void agents.question?.id; untrack(() => { if (agents.question) plan = null; }); }); // what it asks is not covered
  /** What weft asked of the agent by itself, in words for the person. */
  function told(e: Entry): string {
    const says = parts(e.text ?? "")[0];
    const by = t ? agentName(t.agent) : "the agent";
    if (e.auto === "repair") return says.replace(/^Repair what failed: (.*)$/s, (_, what) => `weft asked ${by} to repair: ${what}`);
    return says === "You let it go on." ? "You resumed the goal" : says.replace(/^Not reached yet(.*?)\.?$/s, (_, why) => `Goal not reached yet${why}. ${by} goes on`);
  }
  const lasted = (e: Entry) => (e.ended && e.type !== "user" ? e.ended - e.began! : 0);
  // A long thread shows its end. What was before comes as the person scrolls up to it, and goes again when they are back at the end.
  const all = $derived.by(() => {
    if (!agents.details) return rows(agents.entries);
    const list = agents.entries.filter((e) => e.id === agents.question?.id || (!wrong || wentWrong(e)) && (!words.trim() || has(e, words.trim())));
    return sought ? list : rows(list, true);
  });
  // A design that was given several times shows where it was given last.
  const given = $derived(new Map(agents.entries.flatMap((e) => (gives(e.tool) ? [[gives(e.tool), e.id] as const] : []))));
  // Where the person read in each thread. Nothing for one that they left at its end.
  const readAt = new Map<string, { top: number; since: number | null }>();
  let backTo: { top: number; since: number | null } | null = null; // until the thread is there again
  let since = $state<number | null>(null); // the first entry that shows, while the person reads further up
  let older = $state(false); // what comes is not new, so it is not read aloud
  const shown = $derived(part(all, since, agents.question?.id));
  async function earlier() {
    const s = scroller;
    const first = s?.firstElementChild;
    const open = agents.open;
    if (!s || !first) return;
    const y = first.getBoundingClientRect().top;
    older = true;
    since = all[Math.max(0, all.length - shown.length - 200)].id;
    await tick();
    if (agents.open !== open || !scroller) { older = false; return; }
    s.scrollTop += first.getBoundingClientRect().top - y; // what the person reads stays where it is
    see();
    requestAnimationFrame(() => (older = false));
  }
  let seeDue = 0;
  let scrollDue = 0;
  let scrollPending = false;
  let lastScrollHeight = 0;
  let thumbRev = $state(0);
  const scrolledUp = (s: HTMLElement) => s.scrollTop < top - 1 && s.scrollHeight - s.scrollTop - s.clientHeight >= 40;
  function scheduleSee() {
    if (scroller && scrolledUp(scroller)) scrollPending = false;
    seeDue ||= requestAnimationFrame(() => { seeDue = 0; if (scroller) see(); });
  }
  function flushScroll() {
    if (backTo) {
      if (!scroller?.isConnected || !agents.entries.length) return;
      scroller.scrollTop = top = backTo.top;
      backTo = null;
      scrollPending = false;
      return see();
    }
    const go = scrollPending;
    scrollPending = false;
    if (!scroller?.isConnected) return;
    if (go && !scrolledUp(scroller)) scroller.scrollTo(0, scroller.scrollHeight);
    see();
  }
  function queueScroll(down: boolean, now = false) {
    scrollPending = scrollPending || down;
    if (now) {
      if (scrollDue) { cancelAnimationFrame(scrollDue); scrollDue = 0; }
      tick().then(flushScroll);
      return;
    }
    scrollDue ||= requestAnimationFrame(() => { scrollDue = 0; flushScroll(); });
  }
  function see() {
    const s = scroller!;
    if (backTo) return;
    if (s.scrollHeight !== lastScrollHeight) { lastScrollHeight = s.scrollHeight; thumbRev++; }
    atEnd = s.scrollHeight - s.scrollTop - s.clientHeight < 40;
    top = s.scrollTop;
    if (atEnd) readAt.delete(agents.open);
    else readAt.set(agents.open, { top, since });
    if (atEnd) since = null;
    else if (all.length > shown.length && top < s.clientHeight && !older) earlier();
    else if (shown.length) since ??= lastOf(shown[0]);
    const q = s.querySelector(".ask, .qcard, .trouble.calls")?.getBoundingClientRect();
    const v = s.getBoundingClientRect();
    hidden = !!q && (q.top > v.bottom - 20 || q.bottom < v.top + 20);
  }
  $effect(() => () => { cancelAnimationFrame(seeDue); cancelAnimationFrame(scrollDue); });
  $effect(() => { if (web?.check) tick().then(() => scroller?.scrollTo(0, scroller.scrollHeight)); });
  /** Brings the question of a thread into view, and with it what it is about. */
  export async function show(thread: string) {
    if (thread !== agents.open) await agents.read(thread).catch(onerror);
    await tick();
    const q = [...(scroller?.querySelectorAll<HTMLElement>(".ask, .qcard, .trouble.calls") ?? [])][0];
    q?.scrollIntoView({ block: "end" });
    composer?.focus();
  }

  const t = $derived(agents.thread);
  const threadVariations = $derived(t ? agents.variations.filter((v) => v.thread === t.id) : []);
  function keepPrompt(setId: string, variantId: string, variantName: string) {
    const which = variantId === "original" ? "the original" : `"${variantName}" (\`${variantId}\`)`;
    return `Keep ${which} of the "${setId}" variations as the real code. Remove the other variants and the weft:variation scaffolding (localStorage key, weft:variation listener, and data-weft-variation/data-weft-variant attributes).`;
  }
  async function useVariation(setId: string, variantId: string, variantName: string) {
    if (!t) return;
    if (!agents.agent) return none();
    try {
      await agents.send({ text: keepPrompt(setId, variantId, variantName), images: [], about: null, marks: [], files: [] });
      await agents.clearVariation(t.id, setId, true);
      focus();
    } catch (e) {
      onerror(e);
    }
  }
  // Live activity & elapsed timer while working, plus stall detection if silent for >= 30s.
  let turnStart = $state(0);
  let lastPulse = $state(0);
  let nowTick = $state(Date.now());
  const activeRun = $derived(t?.status === "working" || t?.status === "starting");
  $effect(() => {
    void agents.entries;
    if (activeRun) untrack(() => { lastPulse = Date.now(); });
  });
  $effect(() => {
    const id = agents.open;
    void id;
    if (!activeRun) { turnStart = 0; lastPulse = 0; return; }
    const start = untrack(() => agents.entries.findLast((e) => e.type === "user")?.began || Date.now());
    turnStart = start;
    lastPulse = Date.now();
    nowTick = Date.now();
    const timer = setInterval(() => { nowTick = Date.now(); }, 1000);
    return () => clearInterval(timer);
  });
  const elapsedSec = $derived(turnStart ? Math.max(0, Math.floor((nowTick - turnStart) / 1000)) : 0);
  const quietSec = $derived(lastPulse ? Math.max(0, Math.floor((nowTick - lastPulse) / 1000)) : 0);
  const stalled = $derived(t?.status === "working" && !t.stopping && !agents.question && !web?.check && !web?.taken && quietSec >= 30);
  const fmtSec = (s: number) => (s < 60 ? `${s}s` : `${Math.floor(s / 60)}m ${s % 60}s`);
  const activity = $derived.by(() => {
    const tail = agents.entries.at(-1);
    if (tail?.tool && ["pending", "in_progress"].includes(tail.tool.status)) {
      const f = tail.tool.diffs?.[0]?.path ?? tail.tool.files?.[0]?.path;
      if (tail.tool.kind === "edit" && f) return `Editing ${short(f)}`;
      if (tail.tool.kind === "read" && f) return `Reading ${short(f)}`;
      if (tail.tool.words) return tail.tool.words.split("\n")[0].slice(0, 48);
      if (tail.tool.kind === "execute") return "Running command";
      return tail.tool.title.split("\n")[0].slice(0, 48) || "Running tool";
    }
    if (tail?.type === "thought" && quietSec < 6) return "Thinking";
    if (tail?.type === "text" && quietSec < 6) return "Writing response";
    return quietSec >= 8 ? "Waiting on model" : "Working";
  });
  async function retryLast() {
    if (!last) return;
    const from = agents.open;
    const target = last;
    try {
      await agents.act("stop");
    } catch (e) {
      onerror(e);
      return;
    }
    if (agents.open !== from) return;
    await sendAgain(target, false);
  }
  // The last step says by itself that the agent is at work.
  const moves = $derived(agents.entries.at(-1)?.compact?.is === "running" || (["pending", "in_progress"].includes(agents.entries.at(-1)?.tool?.status ?? "") && !agents.entries.at(-1)?.tool?.choices));
  const lastEntry = $derived(agents.entries.at(-1));
  const quickChoices = $derived(!agents.busy && t?.status === "idle" && lastEntry?.type === "text" && lastEntry.text ? extractQuickChoices(lastEntry.text) : null);
  let sendingQuick = $state(false);
  async function sendQuickChoice(option: string) {
    if (sendingQuick) return;
    if (!agents.agent) { none(); return; }
    sendingQuick = true;
    atEnd = true;
    top = 0;
    queueScroll(true, true);
    try {
      await agents.send({ text: option, images: [], about: null, marks: [], files: [] });
    } catch (err) {
      onerror(err);
    } finally {
      sendingQuick = false;
    }
  }
  /** The agent of a thread can give work to others: each thread leads to the other. */
  // The way back to what was talked about last, such as after weft was closed in the middle of it.
  const lately = $derived((!t || agents.empty) && !agents.making ? agents.threads.filter((x) => x.id !== agents.open && x.title && !x.parent).reduce<Thread | undefined>((a, b) => (a && a.updated >= b.updated ? a : b), undefined) : undefined);
  const parent = $derived(t?.parent ? agents.threads.find((x) => x.id === t.parent) : undefined);
  const planned = $derived(t && schedules.find((x) => x.runs.some((r) => r.thread === t.id)));
  const works = (x: Thread) => ["starting", "working", "asking", "signin"].includes(x.status);
  const aside = $derived(room < 720 && !!agents.question); // what it asks needs the room
  // Other agents that work for this one stay in the list. What ended otherwise goes when nothing runs any more: the talk has it.
  const work = $derived.by(() => {
    const list = t ? behind(agents.every, agents.threads.filter((x) => x.parent === t.id), (x) => agentName(x.agent)) : [];
    return list.some((w) => w.thread || runs(w)) ? list : [];
  });
  const workOpen = $derived(workChoice ?? work.some(runs));
  let stopping = $state.raw(new Set<string>());
  async function stopWork(w: Work) {
    stopping = new Set(stopping).add(w.key);
    try { await (w.thread ? agents.stop(w.thread.id) : agents.act("stop-sub", { sub: w.entry!.sub!.id })); } catch (e) { onerror(e); stopping = new Set([...stopping].filter((k) => k !== w.key)); }
  }
  const currentTurnId = $derived(agents.entries.findLast((e) => e.type === "user")?.id ?? 0);
  const threadLoom = (s: Thread["status"]) => (s === "asking" || s === "signin" ? "asks" : s === "working" || s === "starting" || s === "checking" ? "working" : s === "broken" ? "failed" : "done");
  function safeEditAllowChoice(e: Entry) {
    const tool = e.tool;
    if (!tool?.choices?.length || tool.outside || tool.command) return null;
    const isEdit = tool.kind === "edit" || (!!tool.diffs?.length && tool.kind !== "execute" && tool.kind !== "delete");
    if (!isEdit) return null;
    return tool.choices.find((c) => c.kind === "allow_once") ?? null;
  }
  $effect(() => {
    const status = t?.status;
    if (allowEditsTurn !== null && (currentTurnId !== allowEditsTurn || status === "idle" || status === "broken")) {
      allowEditsTurn = null;
    }
  });
  $effect(() => {
    if (allowEditsTurn === null || allowEditsTurn !== currentTurnId || !t || t.stopping || (t.status !== "asking" && t.status !== "working")) return;
    const pending = agents.entries.find((e) => e.id > allowEditsTurn! && !autoAnswered.has(e.id) && !!safeEditAllowChoice(e));
    if (!pending) return;
    const choice = safeEditAllowChoice(pending);
    if (!choice) return;
    autoAnswered.add(pending.id);
    untrack(() => { act("answer", { entry: pending.id, choice: choice.id }); });
  });
  // Offered once there is something to check, until the person has chosen.
  const offer = $derived.by(() => {
    if (!checks || checks.set || t?.files.length || agents.busy || !agents.entries.some((e) => e.tool?.kind === "edit" || e.tool?.diffs?.length)) return "";
    const on = [...new Set(checks.list.filter((c) => c.on).map((c) => c.command))];
    return on.length > 2 ? `${on.length} checks` : on.join(" and ");
  });
  // What comes after the work: into the history, to the others, and a request for it. One at a time, as each needs the one before.
  const pulls = $derived(t ? requests(agents.entries) : []);
  const wrote = $derived(!!t && (t.files.length > 0 || agents.entries.some((e) => e.undo))); // in this thread, also what was kept since
  const onward = $derived.by(() => {
    const s = git.now;
    if (!wrote || agents.busy || s?.has !== "yes" || s.doing) return null;
    if (git.count) return { icon: "check", name: `Commit ${git.count} ${git.count === 1 ? "file" : "files"}`, go: ongit };
    if (!s.branch || !s.commit || !s.remote) return null;
    if (!s.upstream || s.gone || s.ahead) return { icon: "arrow-up", name: s.upstream && !s.gone ? `Push ${s.ahead} ${s.ahead === 1 ? "commit" : "commits"}` : "Push this branch", go: ongit };
    return s.canAsk && !pulls.length ? { icon: "git-pull-request-create", name: "Create pull request", go: onrequest } : null;
  });
  const plus = $derived(t?.files.reduce((n, f) => n + f.plus, 0) ?? 0);
  const minus = $derived(t?.files.reduce((n, f) => n + f.minus, 0) ?? 0);
  const src = (p: { data: string; mime: string }) => `data:${p.mime};base64,${p.data}`;
  const short = (p: string) => p.slice(p.lastIndexOf("/") + 1);
  const agentName = (id: string) => agents.list.find((a) => a.id === id)?.name ?? "Removed agent";
  const waits: Record<Thread["status"], string> = { starting: "Starting", idle: "", working: "Working", checking: "Checking", asking: "Asks you", signin: "Sign in", broken: "Problem" };

  /** A new thread with this agent. */
  export const begin = (agent: string) => fresh(agent);
  export const focus = () => composer?.focus();
  /** Something was sent for the person: the end of the thread shows. */
  export function toEnd() { backTo = null; atEnd = true; top = 0; words = ""; wrong = false; queueScroll(true, true); }
  export const needsModel = () => composer?.needsModelSelection() ?? false;
  export const promptModel = () => composer?.promptModel();

  // Follow the answer, unless the person scrolled up to read. This looks before the thread changes: rows that go would look like scrolling.
  let lastStatus = "";
  let lastOpen = "";
  $effect.pre(() => {
    void agents.entries;
    const open = agents.open;
    const switched = open !== lastOpen;
    lastOpen = open;
    const status = t?.status ?? "";
    const statusChanged = status !== lastStatus;
    lastStatus = status;
    if (switched) {
      // Back to where they read, unless the thread asks something: that is at its end.
      backTo = untrack(() => (agents.calls.some((x) => x.id === open) ? null : readAt.get(open) ?? null));
      since = backTo?.since ?? null;
      atEnd = !backTo;
      top = backTo?.top ?? 0;
      queueScroll(atEnd, true);
      return;
    }
    // Who has just scrolled up stays there, also if the window did not hear of it yet.
    const down = untrack(() => atEnd && !(scroller && scrolledUp(scroller)));
    queueScroll(down, statusChanged);
  });
  // The list below grew, or the pane is another size: the end stays in view.
  $effect(() => {
    if (!scroller) return;
    const s = scroller;
    const o = new ResizeObserver(() => queueScroll(atEnd && !scrolledUp(s)));
    o.observe(s);
    return () => o.disconnect();
  });
  let busyQueue = $state<Record<number, boolean>>({});
  let busyQueueAll = $state(false);
  let busyReview = $state(false);
  const isCommand = (q: Waiting) => !q.from && q.text.trim().startsWith("/");
  $effect(() => {
    void agents.open;
    again = null;
    line = false;
    busyQueue = {};
    busyQueueAll = false;
  });
  $effect(() => {
    if ((t?.queue?.length ?? 0) <= 1) line = false;
  });

  const alone = (left: string[]) => (left.length ? `${left.join(", ")} changed after the agent was done, so weft left ${left.length === 1 ? "it" : "them"} alone. Review the changes one by one.` : "");
  const look: Bar["acts"] = [{ name: "Review", go: () => onreview() }];
  let cancelingSignIn = $state(false);
  const act = (what: string, body?: object) => agents.act(what, body).then((r) => { if (r.left?.length) onnote(alone(r.left), false, look); return true; }, (e) => { onerror(e); return false; });

  async function rejectAll() {
    if (busyReview) return;
    busyReview = true;
    try {
      const { n, left, again } = await agents.rejectAll();
      if (!n) return onnote(alone(left), false, look);
      onnote(`Took back the changes to ${n} ${n === 1 ? "file" : "files"}. ${alone(left)}`.trim(), false, [{ name: "Undo", go: () => again().then(() => onnote("The changes are back, and wait for your review.", true), onerror) }]);
    } finally {
      busyReview = false;
    }
  }
  async function keepAll() {
    if (busyReview) return;
    busyReview = true;
    try {
      await agents.act("keep", { path: "" });
      focus();
    } catch (e) {
      onerror(e);
    } finally {
      busyReview = false;
    }
  }

  const safeSignInUrl = (s?: string) => {
    const u = s ? URL.parse(s) : null;
    return u && (u.protocol === "https:" || u.protocol === "http:") ? u.href : "";
  };
  const signIn = (way: string) => (/^(sign|log)[ -]?in\b/i.test(way) ? way : `Sign in: ${way}`);
  let sure = $state(""); // the thread whose bin was pressed
  const open = (x: Thread) => (x.files.length === 1 ? "1 file" : `${x.files.length} files`);
  $effect(() => { if (menu !== "list") sure = ""; });
  const remove = (id: string) => { sure = ""; agents.ask("POST", "/live/threads/remove", { thread: id }).catch(onerror); };

  function fresh(agent: string) {
    menu = "";
    if (!(t && agents.empty && t.agent === agent)) agents.start(agent).catch(onerror); // an empty one is new already
    focus(); // at once: when the thread is there, the person can be somewhere else
  }

  /** The agent for what the person wrote. It goes there at once. Of a marked area alone it would not know what to do. */
  async function choose(agent: string) {
    const id = await agents.start(agent).catch(onerror);
    if (!id || agents.open !== id) return; // the person went on to another thread
    await focus(); // before it is sent, as the choice of a model shuts when the focus leaves it
    if (draft.text.trim()) composer?.send();
  }
  function none() {
    if (!agents.list.length) return onsettings();
    tick().then(() => document.querySelector<HTMLElement>(".which-agent .choose")?.focus());
  }

  function plusClicked() {
    if (agents.list.length === 1) fresh(agents.list[0].id);
    else if (!agents.list.length) onsettings();
    else menu = menu === "new" ? "" : "new";
  }

  async function sendAgain(e: Entry, edited = true) {
    if (!agents.agent) { none(); return; }
    if (needsModel()) { promptModel(); return; }
    const saved = edited ? again : null;
    if (edited && !saved) return;
    const text = saved ? saved.text : (e.text ?? "");
    if (edited) again = null;
    atEnd = true;
    top = 0;
    queueScroll(true, true);
    const from = agents.open;
    try {
      await agents.send({ text, images: e.images ?? [], about: e.about ?? null, marks: e.marks ?? [], files: e.files ?? [] });
    } catch (err) {
      if (saved && agents.open === from) again = saved;
      onerror(err);
    }
  }

  const hasModelSwitch = $derived(!!t?.options?.some((o) => (o.category || o.id) === "model" && o.values?.length > 1));

  /** What the person asked last, for an agent that broke off. */
  const last = $derived(agents.entries.findLast((e) => e.type === "user" && !e.from));

  /** A message that waits goes back into the message box. The others go on waiting. */
  async function take(id: number) {
    if (busyQueue[id] || busyQueueAll) return;
    const from = agents.open;
    busyQueue = { ...busyQueue, [id]: true };
    try { await agents.edit(id); } catch (e) { onerror(e); }
    finally {
      if (agents.open === from) {
        const { [id]: _, ...rest } = busyQueue;
        busyQueue = rest;
      }
    }
    if (agents.open === from) focus();
  }
  let waitMenu = $state(0); // the message that waits whose menu is open
  $effect(() => { if (waitMenu && !t?.queue?.some((q) => q.id === waitMenu)) waitMenu = 0; }); // it was sent meanwhile
  /** The three dots get the keyboard back when the menu shuts, however it was opened. */
  function openWait(e: MouseEvent, id: number) {
    (e.currentTarget as HTMLElement).closest(".queued")!.querySelector<HTMLElement>(".dots")!.focus();
    waitMenu = id;
  }
  /** The menu stands over its row, and over everything that would cut it. */
  function above(node: HTMLElement) {
    const row = node.parentElement!.getBoundingClientRect();
    node.style.right = `${Math.round(innerWidth - row.right)}px`;
    node.style.bottom = `${Math.round(innerHeight - row.top + 6)}px`;
    node.style.maxWidth = `${Math.round(row.width)}px`;
    node.showPopover();
  }
  /** The keyboard goes on in the message box: the row may be gone. */
  function chose(what: () => unknown) {
    waitMenu = 0;
    void what();
    focus();
  }
  async function queueAct(body: { waiting?: number; send?: boolean; steer?: boolean }) {
    const from = agents.open;
    const id = body.waiting;
    if (id !== undefined) {
      if (busyQueue[id] || busyQueueAll) return;
      busyQueue = { ...busyQueue, [id]: true };
    } else {
      if (busyQueueAll) return;
      busyQueueAll = true;
    }
    try { await act("queue", body); }
    finally {
      if (agents.open === from) {
        if (id !== undefined) { const { [id]: _, ...rest } = busyQueue; busyQueue = rest; }
        else busyQueueAll = false;
      }
    }
  }

  function away(e: PointerEvent) {
    if (menu && !(e.target as HTMLElement).closest(".menu, .top")) menu = "";
    if (waitMenu && !(e.target as HTMLElement).closest(".queued.open")) waitMenu = 0;
  }

  function when(ms: number) {
    const min = Math.round((Date.now() - ms) / 60000);
    return min < 1 ? "now" : min < 60 ? `${min} min` : min < 1440 ? `${Math.round(min / 60)} h` : new Date(ms).toLocaleDateString(undefined, { day: "numeric", month: "short" });
  }
</script>

<svelte:window onpointerdown={away} onresize={() => (waitMenu = 0)} onblur={() => (waitMenu = 0)} onkeydown={(e) => { if (e.key !== "Escape" || e.defaultPrevented || document.querySelector('dialog[open], [role="dialog"]')) return; if (menu) menu = ""; else if (work.length && workOpen) workChoice = false; }} />

{#snippet entry(e: Entry, at = "")}
        {#if agents.details && e.began}<div class="time"><time datetime={new Date(e.began).toISOString()}>{clock(e.began)}</time>{#if lasted(e) >= 100}<span>{took(lasted(e))}</span>{/if}{#if e.waited && e.type !== "user"}<span class="waited">waited {took(e.waited)} for you</span>{/if}</div>{/if}
        {#if e.auto === "woke"}<p class="note woke"><State is={/^Failed/.test(e.text ?? "") ? "failed" : /^Stopped/.test(e.text ?? "") ? "loose" : "done"} />{#if agents.every.some((x) => x.id === e.ends)}<button class="ends" title="Show what it did" onclick={() => onbehind(agents.every.find((x) => x.id === e.ends)!)}>{e.text}</button>{:else}<span title={e.text}>{e.text}</span>{/if}</p>
        {:else if e.type === "user" && e.auto}
          {@const more = parts(e.text ?? "")[1]}
          <div><button class="thought" aria-expanded={!!openThought[e.id]} onclick={() => (openThought[e.id] = !openThought[e.id])}>{told(e)}<i aria-hidden="true" class="codicon codicon-chevron-{openThought[e.id] ? 'down' : 'right'}"></i></button>
            {#if openThought[e.id]}<div class="thinking"><span class="words more">{more}</span></div>{/if}</div>
        {:else if e.type === "user"}
          <div class="request" class:changing={again?.id === e.id}>
            {#if e.marks?.length}<Marks list={e.marks} />{/if}
            {#if e.images?.length}
              <ul class="sent-pics" aria-label="Attached pictures">
                {#each e.images as p, i (i)}
                  <li title={[p.name || `Image ${i + 1}`, p.page].filter(Boolean).join("\n")}>
                    <button class="sent-thumb" aria-label="Open {p.name || `image ${i + 1}`}" onclick={(k) => view?.({ url: src(p), name: p.name || `Image ${i + 1}`, type: p.mime, from: k.currentTarget.getBoundingClientRect() })}><img src={src(p)} alt={p.name || "Went with this message"} /></button>
                    <span class="sent-meta">
                      <strong>{#if e.images.length > 1}<b>{i + 1}</b>{/if}<span>{p.name || `Image ${i + 1}`}</span></strong>
                      {#if p.page}<small>{p.page}</small>{/if}
                    </span>
                  </li>
                {/each}
              </ul>
            {/if}
            {#if e.about}<div class="chips"><span class="chip" title={e.about.element}><i aria-hidden="true" class="codicon codicon-{e.images?.length ? 'device-camera' : 'browser'}"></i><span>{e.about.page}</span></span>{#if e.about.source}<span class="chip" title={e.about.source}><i aria-hidden="true" class="codicon codicon-file-code"></i><span>{short(e.about.source)}</span></span>{/if}</div>{/if}
            {#if loose(e).length}<div class="chips">{#each loose(e) as f (f)}<span class="chip" title={f}><i aria-hidden="true" class="codicon codicon-file"></i><span>{short(f)}</span></span>{/each}</div>{/if}
            {#if again?.id === e.id}
              <!-- svelte-ignore a11y_autofocus -->
              <textarea spellcheck="false" aria-label="Change the request" autofocus bind:value={again.text} onkeydown={(k) => { if (k.key === "Enter" && !k.shiftKey && !k.isComposing) { k.preventDefault(); sendAgain(e); } else if (k.key === "Escape") again = null; }}></textarea>
              <div class="tools"><button onclick={() => (again = null)}>Cancel</button><button class="go" disabled={!again.text.trim()} onclick={() => sendAgain(e)}>Send again</button></div>
            {:else}
              {#if e.from}<small class="sender"><i aria-hidden="true" class="codicon codicon-hubot"></i>From {e.from}, not from you</small>{/if}
              {@const [says, more] = parts(e.text ?? "")}<span class="words">{says}</span>
              {#if more}<button class="thought" aria-expanded={!!openThought[e.id]} onclick={() => (openThought[e.id] = !openThought[e.id])}>Details<i aria-hidden="true" class="codicon codicon-chevron-{openThought[e.id] ? 'down' : 'right'}"></i></button>{#if openThought[e.id]}<span class="words more">{more}</span>{/if}{/if}
              <div class="over">
                {#if e.undo && !agents.busy}<button class="icon" aria-label="Undo the changes from here" title="Undo the changes from here on" onclick={() => act("undo", { entry: e.id })}><i aria-hidden="true" class="codicon codicon-discard"></i></button>{/if}
                <button class="icon" aria-label="Change and send again" title="Change and send again" onclick={() => (again = { id: e.id, text: e.text ?? "" })}><i aria-hidden="true" class="codicon codicon-edit"></i></button>
              </div>
            {/if}
          </div>
        {:else if e.type === "text"}
          <Says text={e.text ?? ""} {onplan} {onpropose} />
          {#each e.images ?? [] as p, i (i)}<button class="shown" aria-label="Open the picture" title="Open the picture" onclick={(k) => view?.({ url: src(p), name: "From the agent", type: p.mime, from: k.currentTarget.getBoundingClientRect() })}><img src={src(p)} alt="From the agent" /></button>{/each}
        {:else if e.type === "thought"}
          <div><button class="thought" aria-expanded={thoughtOpen(e.id)} onclick={() => (openThought[e.id] = !thoughtOpen(e.id))}>Thought<i aria-hidden="true" class="codicon codicon-chevron-{thoughtOpen(e.id) ? 'down' : 'right'}"></i></button>
            {#if thoughtOpen(e.id)}<div class="thinking"><Says text={e.text ?? ""} /></div>{/if}</div>
        {:else if e.type === "plan"}
          <ul class="steps">{#each e.plan ?? [] as p, i (i)}<li class={p.status}><span class="how">{#if p.status === "completed"}<State is="done" />{:else if p.status === "in_progress"}<State is="working" />{/if}</span><span>{p.text}</span></li>{/each}</ul>
        {:else if e.type === "checks"}
          <ChecksCard entry={e} busy={agents.busy || agents.checking} latest={e.id === agents.entries.at(-1)?.id} by={t ? agentName(t.agent) : "the agent"} onrepair={() => act("repair", { entry: e.id })} oncheck={() => act("check")} onrun={() => onchecks(true)} />
        {:else if e.type === "goal"}<div class="reached"><State is={e.unsure ? "loose" : "done"} /><span>{e.text}{#if e.unsure && !checks?.list.some((c) => c.on)}{" "}<button class="link" onclick={() => onchecks(true)}>Choose checks</button>{/if}</span></div>
        {:else if e.type === "compact"}
          <div class="compact"><button disabled={!e.text || e.compact?.is !== "done"} aria-expanded={thoughtOpen(e.id)} title={e.text ? "What the agent keeps of it" : undefined} onclick={() => (openThought[e.id] = !thoughtOpen(e.id))}>{compacted(e, agents.busy)}{#if e.compact?.is === "running" && agents.busy}<State is="working" />{/if}</button></div>
          {#if e.text && e.compact?.is === "done" && thoughtOpen(e.id)}<div class="thinking"><Says text={e.text} /></div>{/if}
        {:else if e.tool?.weft === "goal" && !agents.details}<!-- what it said of the goal stands there already -->
        {:else if e.tool}
          <ToolCard tool={e.tool} handed={(i) => `/live/handed?project=${agents.project}&thread=${encodeURIComponent(agents.open)}&entry=${e.id}&idx=${i}`} full={agents.details} bind:open={opened} {at} began={e.began} oncopy={copy} by={asker(e)} onopen={e.sub || e.tool.back ? () => onbehind(e) : undefined} onanswer={async (choice, custom, values) => { if (values !== undefined) { await agents.act("answer", { entry: e.id, choice, values }); focus(); return; } act("answer", { entry: e.id, choice, ...(custom ? { instead: { text: custom, images: [], about: null, marks: [], files: [] } } : {}) }); focus(); }} onallowturn={(choice) => { allowEditsTurn = currentTurnId; autoAnswered.add(e.id); act("answer", { entry: e.id, choice }); focus(); }} />
          {@const idea = gives(e.tool)}
          {#if idea && !at && given.get(idea) === e.id}{@render ideas(idea)}{/if}
        {:else}<p class="note">{e.text}</p>{/if}
{/snippet}

{#snippet ended(e: Entry, did: Entry[])}
  {@const ms = e.ended! - e.began! - (e.waited ?? 0)}
  {#if agents.details}<p class="note end">Worked for {took(ms)}{e.waited ? `, waited ${took(e.waited)} for you` : ""}.{#if e.used?.total}{" "}{many(e.used.total)} tokens: {kinds(e.used)}.{/if}</p>
  {:else if ms >= 10_000}
    {@const shows = !!openThought[-e.id - 0.5]}
    <div class="fold end">{#if did.length}<button class="thought" aria-expanded={shows} title="Every step of this turn" onclick={(k) => { const line = k.currentTarget.parentElement!; openThought[-e.id - 0.5] = !shows; tick().then(() => line.scrollIntoView({ block: "nearest" })); }}>Worked for {took(ms)}<i aria-hidden="true" class="codicon codicon-chevron-{shows ? 'down' : 'right'}"></i></button>{#if shows}<div class="thinking">{#each did as x (x.id)}{@render entry(x, "all ")}{/each}</div>{/if}{:else}<span class="note">Worked for {took(ms)}</span>{/if}</div>{/if}
{/snippet}

{#snippet which()}
  <div class="trouble which-agent"><strong>Which agent should work on this?</strong>
    <div class="chips">{#each agents.list as a (a.id)}<button class="choose" onclick={() => choose(a.id)}>{a.name}</button>{/each}</div>
    <span>To always start with the same one, choose it in the <button class="link" onclick={onsettings}>agent settings</button>.</span></div>
{/snippet}

<aside class="agent" class:low aria-label="Agent" bind:clientHeight={room}>
    {#if !agents.list.length && !agents.threads.length}
    <div class="none">
      <h3>Add your agent</h3>
      <p>Connect or install a coding agent. Choose it from the list, or give its command. It works right in your project's files.</p>
      <button class="go" onclick={onsettings}>Add an agent</button>
    </div>
  {:else}
    <div class="top">
      <span class="title" title={t?.title}>{t?.title || "New thread"}</span>
      <span class="who" title={t ? agentName(t.agent) : agents.agent?.name}>{t ? agentName(t.agent) : (agents.agent?.name ?? "")}</span>
      <button class="icon" class:lit={follow} aria-label="Follow the agent" title="Follow the agent: open what it reads and changes" aria-pressed={follow} onclick={() => (follow = !follow)}><i aria-hidden="true" class="codicon codicon-target"></i></button>
      {#if agents.entries.length}<button class="icon" aria-label="Open the thread as Markdown" title="Open the thread as Markdown" aria-pressed={reading} onclick={onread}><i aria-hidden="true" class="codicon codicon-file-text"></i></button>{/if}
      <button class="icon" aria-label="New thread" title="New thread" aria-expanded={menu === "new"} onclick={plusClicked}><i aria-hidden="true" class="codicon codicon-add"></i></button>
      <button class="icon dotted" aria-label={others.length ? `Threads, ${others.length} ${others.length === 1 ? "asks" : "ask"} you` : "Threads"} title={others.length ? `Threads, ${others.length} ${others.length === 1 ? "asks" : "ask"} you` : "Threads"} aria-expanded={menu === "list"} onclick={() => (menu = menu === "list" ? "" : "list")}><i aria-hidden="true" class="codicon codicon-list-unordered"></i>{#if others.length}<span class="dot"></span>{:else if agents.threads.some((x) => x.id !== agents.open && works(x))}<span class="dot works"></span>{/if}</button>
      <button class="icon" aria-label="More" title="More" aria-expanded={menu === "more"} onclick={() => (menu = menu === "more" ? "" : "more")}><i aria-hidden="true" class="codicon codicon-ellipsis"></i></button>
      {#if menu}{#key menu}
        <div class="menu" role="group" aria-label={{ new: "Agents", list: "Threads", more: "More" }[menu]} use:menuKeys={() => (menu = "")}>
          {#if menu === "new"}
            {#each agents.list as a (a.id)}<button class="item" onclick={() => fresh(a.id)}><span>{a.name}</span>{#if a.id === agents.first}<small>Default</small>{/if}</button>{/each}
          {:else if menu === "list"}
            {@const coming = agents.making && (!agents.open || unsent.has("")) ? agents.making : null}
            <!-- From the first moment, so that the others do not move when it is there. -->
            {#if coming}<div class="item two" class:on={!agents.open}><button class="pick" onclick={() => { menu = ""; agents.toNew(); }}><span>New thread<small>{agentName(coming.agent)}</small></span><small>{unsent.has("") ? "Not sent" : "Starting"}</small></button></div>{/if}
            {#each agents.threads.filter((x) => x.title || x.id === agents.open || unsent.has(x.id)) as x (x.id)}
              {#if sure === x.id}
              <!-- svelte-ignore a11y_autofocus -->
              <div class="item sure" role="group" aria-label="Delete this thread?"><span>Delete this thread?{#if x.files.length}<small>{open(x)} {x.files.length === 1 ? "is" : "are"} not reviewed. {x.files.length === 1 ? "It stays as it is." : "They stay as they are."}</small>{/if}</span><button class="choose" onclick={() => remove(x.id)}>Delete</button><button class="choose" autofocus onclick={() => (sure = "")}>Cancel</button></div>
              {:else}
              <div class="item two" class:on={x.id === agents.open}>
                <button class="pick" title={[x.title || "New thread", agentName(x.agent), x.files.length ? `${open(x)} to review` : ""].filter(Boolean).join(" · ")} onclick={() => { menu = ""; agents.read(x.id).catch(onerror); }}><span>{x.title || "New thread"}<small>{agentName(x.agent)}{x.files.length ? `, ${open(x)} to review` : ""}</small></span><small class:calls={x.status === "asking" || x.status === "signin"} class:bad={x.status === "broken"}>{waits[x.status] || (x.goal?.paused ? "Goal paused" : unsent.has(x.id) ? "Not sent" : x.turns ? `Done · ${when(x.updated)}` : when(x.updated))}</small></button>
                <button class="icon" aria-label="Delete {x.title || 'thread'}" disabled={["working", "asking"].includes(x.status)} title={["working", "asking"].includes(x.status) ? "Stop the agent first" : "Delete. Your files stay as they are."} onclick={() => (sure = x.id)}><i aria-hidden="true" class="codicon codicon-trash"></i></button>
              </div>
              {/if}
            {:else}{#if !coming}<p>No threads in this project yet.</p>{/if}{/each}
          {:else}
            {#if agents.entries.length}<button class="item" onclick={() => { menu = ""; ondetails(); }}><span>{agents.details ? "Hide the details" : "Show the details"}</span><small>{detailKeys}</small></button>{/if}
            <button class="item" onclick={() => { menu = ""; draft.text = "/goal "; focus(); }}><span>Set a goal</span><small>/goal</small></button>
            <button class="item" onclick={() => { menu = ""; usage(); }}><span>Usage</span><small>/usage</small></button>
            <button class="item" onclick={() => { menu = ""; onschedule(); }}><span>Scheduled tasks</span><small>/schedule</small></button>
            <button class="item" onclick={() => { menu = ""; onsettings(); }}><span>Agent settings</span></button>
            {#if t && !agents.busy && !t.signing && t.status !== "starting"}{#each t.ways ?? [] as w (w.id)}<button class="item" title={w.about} onclick={() => { menu = ""; act("signin", { way: w.id }); }}><span>{signIn(w.name)}</span></button>{/each}{/if}
            {#if t?.canLogout && t.status !== "signin"}
              {@const busyAuth = agents.busy || !!t.signing || t.status === "starting"}
              <button class="item" disabled={busyAuth} title={busyAuth ? "Wait until the agent is done or stop it first" : "Sign out of this agent"} onclick={() => { menu = ""; act("logout"); }}><span>Sign out</span></button>
            {/if}
          {/if}
        </div>
      {/key}{/if}
    </div>

    {#if parent}<button class="from" onclick={() => agents.read(parent.id).catch(onerror)}><i aria-hidden="true" class="codicon codicon-arrow-left"></i><span>Started by {agentName(parent.agent)} in “{parent.title}”</span></button>{/if}
    {#if planned}<button class="from" onclick={() => onschedule()}><i aria-hidden="true" class="codicon codicon-calendar"></i><span>Scheduled. {often(planned)}</span></button>{/if}
    {#if t?.focus?.trim()}
      <div class="focus-line" role="status" aria-live="polite" title={t.focus.trim()}>
        <State is={threadLoom(t.status)} />
        <span class="focus-text">{t.focus.trim()}</span>
      </div>
    {/if}
    {#if agents.details}
      <div class="look"><input type="search" aria-label="Find a step" placeholder="Find a step" spellcheck="false" bind:value={words} /><button class="choose" aria-pressed={wrong} onclick={() => (wrong = !wrong)}>Failed</button><button class="icon" aria-label="Hide the details" title="Hide the details" onclick={ondetails}><i aria-hidden="true" class="codicon codicon-close"></i></button></div>
    {/if}
    <div class="body">
    <div class="thread" style:--high="{high}px" class:woven={agents.busy} class:waits={!agents.busy && !!t?.files.length} bind:this={scroller} bind:clientHeight={high} onscroll={scheduleSee} aria-live={older ? "off" : "polite"}>
      {#each shown as e (e.id)}
        {#if "fold" in e}
          {@const live = agents.busy ? now(e.fold) : undefined}
          <!-- A step that the person opened stays in sight when the next one makes it one of several. -->
          {@const shows = openThought[-e.id] ?? e.fold.some((x) => x.tool && opened[`${x.tool.id} out`])}
          <div class="fold"><button class="thought" class:live aria-expanded={shows} onclick={(k) => { const line = k.currentTarget.parentElement!; openThought[-e.id] = !shows; tick().then(() => line.scrollIntoView({ block: "nearest" })); }}>{#if live?.tool && !live.sub && !shows}{@const it = step(live.tool)}<span class="now">{it.did} <span class:code={it.code}>{it.what.split("\n")[0]}</span></span><State is="working" />{#if live.began && nowTick - live.began >= 1000}<small class="elapsed">{took(Math.floor((nowTick - live.began) / 1000) * 1000)}</small>{/if}{:else}{folded(e.fold, false)}{#if !shows && e.fold.some((x) => x.sub && how(x) === "working")}<State is="working" />{/if}{/if}<i aria-hidden="true" class="codicon codicon-chevron-{shows ? 'down' : 'right'}"></i></button>
            {#if shows}<div class="thinking">{#each e.fold as x (x.id)}{@render entry(x)}{/each}</div>
            {:else}{@const saw = e.fold.flatMap((x) => (x.tool?.images ?? []).map((p, i) => ({ p, i, x })))}
              {#if saw.length}<div class="saw" role="group" aria-label="What the agent saw">{#each saw as s (`${s.x.id} ${s.i}`)}<button title={step(s.x.tool!).did + " " + step(s.x.tool!).what} aria-label="Show the step of this picture" onclick={() => { opened[`${s.x.tool!.id} out`] = true; openThought[-e.id] = true; }}><img src={src(s.p)} alt="" /></button>{/each}</div>{/if}
            {/if}</div>
        {:else if "end" in e}{@render ended(e.end, e.did)}
        {:else}{@render entry(e)}{/if}
      {:else}{#if sought}<p class="note">{wrong && !words.trim() ? "No step failed." : "No step has that in it."}</p>{/if}
      {/each}
      {#if t?.signing}
        {@const authUrl = safeSignInUrl(t.signInUrl)}
        <div class="trouble"><strong>Sign in to {agentName(t.agent)}{#if authUrl}<small class="auth-badge" title="Sign-in URL was detected automatically">Auto-detected</small>{/if}</strong>
          {#if t.signing === "browser"}<span>{authUrl ? "A sign-in page was detected. Open it in your browser; when you are done there, weft goes on by itself." : "No sign-in link was returned yet. Finish sign-in in the browser window if one opened, or sign in in the terminal below."}</span>
            <div class="chips">
              {#if authUrl}<button class="go" onclick={() => shell?.openWeb?.(authUrl).catch(onerror)}>Open sign-in page</button>{/if}
              <button class="choose" onclick={() => act("signin", { way: "retry" })}>I've signed in, retry</button>
              {#if onterminal}<button class="choose" disabled={cancelingSignIn} onclick={async () => { cancelingSignIn = true; try { const ok = await act("signin", { way: "" }); if (ok) onterminal?.(); } finally { cancelingSignIn = false; } }}>Sign in in terminal</button>{/if}
              <button class="choose" onclick={() => act("signin", { way: "" })}>Cancel</button>
            </div>
          {:else}<span>Finish it on the page that opens in your browser. Did none open, or do you get a code? Then use the terminal below: click its link, or paste the code there. To give up, stop it in the terminal.</span>
            {#if onterminal}<div class="chips">
              <button class="choose" onclick={onterminal}>Open terminal</button>
            </div>{/if}
          {/if}
        </div>
      {:else if t?.status === "starting" && (elapsedSec >= 1 || agents.entries.length)}<p class="note busy">Starting {agentName(t.agent)}{elapsedSec >= 2 ? ` · ${fmtSec(elapsedSec)}` : ""}. The first time can take a minute.</p>
      {:else if t?.stopping}<p class="note busy">Stopping</p>
      {:else if t?.status === "working" && web?.check}<ToolCard tool={{ id: "web", title: "", kind: "", status: "pending", weft: "web", words: `${web.busy === "search" ? "Search the web" : "Read"}: ${web.words}`, choices: [{ id: "stop", name: web.busy === "search" ? "Stop the search" : "Skip this page", kind: "reject" }, { id: "exa", name: "Use Exa", kind: "allow" }] }} by={web.by} may="This site wants to know that you are a person." onanswer={(c) => onweb(c as "stop" | "exa")}>
          {#snippet note()}Answer it <button class="link" onclick={onsee}>in the page</button>. Then {web!.by} goes on by itself.{/snippet}</ToolCard>
      {:else if t?.status === "working" && web?.taken}<p class="note busy">Waits for you<State is="loose" /></p>
      {:else if t?.status === "working"}
        <p class="note busy" class:sr={moves}><State is="working" /><span>{activity}</span>{#if elapsedSec >= 2}<small class="elapsed">{fmtSec(elapsedSec)}</small>{/if}</p>
        {#if stalled}
          <div class="trouble stall" role="status">
            <strong>Still quiet ({fmtSec(quietSec)} without updates)</strong>
            <span>{agentName(t.agent)} may be thinking, waiting on a tool, or stuck.</span>
            <div class="chips">
              <button class="choose" onclick={() => agents.act("stop").catch(onerror)}>Stop</button>
              {#if last}<button class="choose" title="Stops the stalled turn and sends your message again. Edits already on disk stay." onclick={() => retryLast().catch(onerror)}>Stop &amp; re-send</button>{/if}
              {#if hasModelSwitch}<button class="choose" title="Applies to the next turn unless stopped" onclick={() => composer?.openModel()}>Switch model</button>{/if}
            </div>
          </div>
        {/if}
      {:else if t?.status === "broken"}<div class="trouble" role="alert"><strong>{agentName(t.agent)} has a problem</strong><span>{t.problem}</span>
          <div class="chips">
            {#if last}<button class="choose" onclick={() => sendAgain(last, false)}>Send again</button>{/if}
            {#if /\b(rate[- ]?limit|quota|429|too many requests)\b/i.test(t.problem ?? "")}<button class="choose" onclick={() => usage()}>Check usage</button>{/if}
            {#if hasModelSwitch}<button class="choose" onclick={() => composer?.openModel()}>Switch model</button>{/if}
            <button class="choose" onclick={onsettings}>Agent settings</button>
          </div></div>
      {:else if t?.status === "signin"}
        {@const authUrl = safeSignInUrl(t.signInUrl)}
        <div class="trouble calls" role="status"><strong>{agentName(t.agent)} wants you to sign in{#if authUrl}<small class="auth-badge" title="Sign-in URL was detected automatically">Auto-detected</small>{/if}</strong>{#if t.problem}<span>{t.problem}</span>{/if}
          {#if authUrl}<button class="go" onclick={() => shell?.openWeb?.(authUrl).catch(onerror)}>Open sign-in page</button>{/if}
          {#each t.ways ?? [] as w (w.id)}<button class="go" title={w.about} onclick={() => act("signin", { way: w.id })}>{signIn(w.name)}</button>{#if w.about}<span>{w.about}</span>{/if}{/each}
          {#if !t.ways?.length && !authUrl}<span>No sign-in link was provided. Sign in using the terminal below, then retry.</span>{/if}
          <div class="chips">
            <button class="choose" onclick={() => act("signin", { way: "retry" })}>I've signed in, retry</button>
            {#if onterminal}<button class="choose" onclick={onterminal}>Open terminal to sign in</button>{/if}
          </div>
          {#if agents.entries.at(-1)?.type === "user"}<span>Your message is sent after that.</span>{/if}
        </div>
      {:else if t?.problem}<p class="note" role="alert">{t.problem}</p>
      {:else if !agents.agent}
        {@render which()}
      {:else if agents.reading}{:else if !agents.entries.length}<p class="note">{design ? "Say what you want drawn or changed. To show a part of the design, choose it and press Ask agent." : pages.length ? "Say what you want changed. To show it, press Comment below the pages and click it, or drag over an area." : "Say what you want changed or made. Type @ to attach files, / for commands."}{#if lately}<span class="last">Last time: <button class="lately" title="Open this thread" onclick={() => show(lately.id)}>{lately.title}</button></span>{/if}</p>
      {/if}
      {#if t?.problem && !t.signing && (t.status === "starting" || t.status === "working" || t.stopping)}<p class="note" role="alert">{t.problem}</p>{/if}
      {#if quickChoices}
        <div class="quick-q" role="group" aria-label="Quick replies">
          <div class="quick-head"><State is="asks" /><span>Choose an option to reply</span></div>
          <div class="quick-opts">
            {#each quickChoices.options as opt, i (i)}
              <button class="quick-opt" onclick={() => sendQuickChoice(opt)}>
                <span class="qnum">{i + 1}</span><span>{opt}</span>
              </button>
            {/each}
            <button class="quick-opt other" onclick={() => focus()}>
              <span class="qnum">…</span><span>Other, write your own reply below</span>
            </button>
          </div>
        </div>
      {/if}
    </div>
    <div class="bar-of" style:--high="{high}px"><Thumb of={scroller} fresh={`${agents.open}:${thumbRev}`} /></div>

    <div class="dock">
    {#if call && menu !== "list"}<button class="jump asks" onclick={() => show(call.id)}><i aria-hidden="true" class="codicon codicon-bell-dot"></i><span>{agents.nameOf(call)} {call.status === "signin" ? "wants you to sign in" : "asks you something"}</span></button>
    {:else if !atEnd}<button class="jump" onclick={() => scroller?.scrollTo(0, scroller.scrollHeight)}><i aria-hidden="true" class="codicon codicon-arrow-down"></i><span>Go to the end</span></button>{/if}
    {#if allowEditsTurn !== null && allowEditsTurn === currentTurnId && agents.busy}
      <div class="turn-allow" role="status">
        <i aria-hidden="true" class="codicon codicon-check-all"></i>
        <span>Allowing similar edits this turn</span>
        <button class="link" aria-label="Stop allowing edits automatically" onclick={() => (allowEditsTurn = null)}>Stop</button>
      </div>
    {/if}
    {#if work.length}<Behind list={work} open={workOpen} shown={behindShown} {stopping} onopen={(w) => (w.thread ? agents.read(w.thread.id).catch(onerror) : onbehind(w.entry!))} onstop={stopWork} ontoggle={() => (workChoice = !workOpen)} />{/if}
    {#if t || activePlan}<UsageStrip quota={t?.quota} context={t?.used && t.size ? { used: t.used, size: t.size, compact: !agents.busy && t.commands.some((c) => c.name === "compact") ? () => { plan = null; agents.send({ text: "/compact", images: [], about: null, marks: [], files: [] }).catch(onerror); } : undefined } : undefined} by={agents.agent?.name ?? "The agent"} open={!!activePlan} asking={!!activePlan?.asking} untold={!!activePlan?.untold} wrong={activePlan?.wrong ?? ""} own={t?.commands.some((c) => c.name === "usage") ? () => { plan = null; agents.send({ text: "/usage", images: [], about: null, marks: [], files: [] }).catch(onerror); } : undefined} onopen={() => usage()} onclose={(restoreFocus = true) => { plan = null; if (restoreFocus) void composer?.focus(); }} onweb={(address) => { shell?.openWeb?.(address).catch(onerror); }} />{/if}
    {#if t?.goal && !aside}<GoalStrip goal={t.goal} thread={agents.open} by={agentName(t.agent)} busy={agents.busy} checking={agents.checking} ondo={(what) => act("goal", { do: what })} oncheck={() => act("check")} />{/if}
    {#if t?.toolReach?.hint && !agents.busy && !dismissedToolHint[t.id] && !aside}
      <div class="tool-hint" role="status">
        <span>{agentName(t.agent)} didn't reach weft's MCP tools this turn. Check its MCP config or permissions in <button class="link" onclick={onpowers}>Tools</button> or <button class="link" onclick={onsettings}>Agent settings</button>.</span>
        <button class="icon" aria-label="Dismiss MCP notice" title="Dismiss" onclick={() => { dismissedToolHint = { ...dismissedToolHint, [t.id]: true }; }}><i aria-hidden="true" class="codicon codicon-close"></i></button>
      </div>
    {/if}
    {#if offer && !aside}
      <div class="offer"><span>Run {offer} after each change? {agentName(t!.agent)} then repairs what it broke.</span><div class="tools"><button onclick={() => onchecks(true)}>Choose checks</button><button title="Not in this project. You find them in the Run view." onclick={() => onchecks(false)}>Don't run checks</button></div></div>
    {/if}
    {#if t?.files.length && !aside}
      <div class="edits">
        <button class="sum" aria-expanded={edits} onclick={() => (edits = !edits)}><i aria-hidden="true" class="codicon codicon-chevron-{edits ? 'down' : 'right'}"></i><strong>Edits</strong><span class="which" title={t.files.length === 1 ? t.files[0].path : `${t.files.length} files`}>{t.files.length === 1 ? short(t.files[0].path) : `${t.files.length} files`}</span><span class="space"></span>{#if plus}<span class="plus">+{plus}</span>{/if}{#if minus}<span class="minus">−{minus}</span>{/if}</button>
        {#if edits}<ul>{#each t.files as f (f.path)}<li title={f.path}><button class="path" disabled={f.kind === "deleted"} onclick={() => openFile(f.path)}>{short(f.path)}</button><small>{f.path.includes("/") ? f.path.slice(0, f.path.lastIndexOf("/")) : ""}</small><span class="space"></span>{#if f.kind !== "changed"}<small class="kind">{f.kind === "added" ? "New" : "Deleted"}</small>{/if}{#if f.plus}<span class="plus">+{f.plus}</span>{/if}{#if f.minus}<span class="minus">−{f.minus}</span>{/if}</li>{/each}</ul>{/if}
        <div class="tools">
          <button class="see" aria-pressed={reviewing} aria-label="Review changes" title="Review the changes" onclick={onreview}>Review</button><span class="space"></span>
          <button disabled={agents.busy || busyReview} title={agents.busy ? "You can when the agent is done" : "Undo everything it changed"} aria-label="Reject all" onclick={() => rejectAll().catch(onerror)}>{low ? "Reject" : "Reject all"}</button>
          <button class="keep" disabled={busyReview} title={agents.busy ? "Keep edits written so far while the agent continues" : "Everything stays as it is now"} aria-label="Keep all" onclick={keepAll}>{low ? "Keep" : "Keep all"}</button>
        </div>
      </div>
    {/if}
    {#if t && !aside && (onward || pulls.length)}
      <div class="onward" role="group" aria-label="What comes next in git">
        {#if onward}<button onclick={onward.go}><i aria-hidden="true" class="codicon codicon-{onward.icon}"></i><span>{onward.name}</span></button>{/if}
        {#if pulls.length}<span class="of"><i aria-hidden="true" class="codicon codicon-git-pull-request-create"></i>{pulls.length === 1 ? "Pull request" : "Pull requests"}{#each pulls as r (r.url)}<button title={r.url} aria-label="Pull request {r.name}, in your browser" onclick={() => shell?.openWeb?.(r.url).catch(onerror)}><span>{r.name}</span></button>{/each}</span>{/if}
      </div>
    {/if}
    {#if t?.queue?.length}
      {@const n = t.queue.length}
      {@const waitsSignIn = t.status === "signin" || !!t.signing}
      {@const kept = t.queue.filter((q) => q.kept).length}
      {@const ready = t.status !== "starting" && !waitsSignIn}
      {@const state = (q: Waiting) => (q.kept ? "Not sent, as the agent stopped" : waitsSignIn ? "Sent once you sign in" : q.given ? "Read at the next step" : t.midway && agents.busy && !q.from && !isCommand(q) ? "Waiting" : "Sent when done")}
      <div class="queue" role="group" aria-label="Messages that wait">
        {#if n > 1}
          {@const top = t.queue[n - 1]}
          {@const over = kept === n}
          {@const pileText = waitsSignIn && !over ? `${n - kept} sent once you sign in${kept ? `, ${kept} not sent` : ""}` : `${over ? n : n - kept} ${over ? "not sent" : "waiting"}${kept && !over ? `, ${kept} not sent` : ""}`}
          <div class="queued pile" class:three={n > 2} class:line>
            <button class="what" aria-expanded={line} aria-label={over ? `${n} messages not sent` : waitsSignIn ? pileText : `${n} messages wait`} title={line ? "Show them as one" : "Show each"} onclick={() => (line = !line)}>{#if !line}<span>{parts(top.text)[0]}</span>{/if}<small><span class="say">{pileText}</span><i aria-hidden="true" class="codicon codicon-chevron-{line ? 'down' : 'up'}"></i></small></button>
            {#if ready}<button class="choose" aria-label={agents.busy && !over && !line ? "Send all now" : "Send all"} title={agents.busy && !over ? "Stops the agent, and sends all" : "Sends all"} disabled={t.stopping || busyQueueAll} onclick={() => queueAct({ send: true })}>{line ? "Send all" : agents.busy && !over ? "Send now" : "Send"}</button>{/if}
            {#if !line && !top.given && !top.from}<button class="icon" aria-label="Edit" title="Edit this one" disabled={!!busyQueue[top.id] || busyQueueAll} onclick={() => take(top.id)}><i aria-hidden="true" class="codicon codicon-edit"></i></button>{/if}
          </div>
        {:else if kept}<div class="of"><span>Not sent, as the agent stopped</span></div>{/if}
        {#if n === 1 || line}{#each t.queue as q (q.id)}
          {@const words = parts(q.text)[0]}
          {@const rowBusy = !!busyQueue[q.id] || busyQueueAll}
          {@const works = agents.busy && !q.kept}
          <!-- svelte-ignore a11y_no_static_element_interactions -->
          <div class="queued" class:open={waitMenu === q.id} oncontextmenu={(e) => { e.preventDefault(); openWait(e, q.id); }}><i aria-hidden="true" class="codicon codicon-clock" class:off={q.kept}></i>
            <button class="what more" tabindex="-1" aria-haspopup="menu" aria-expanded={waitMenu === q.id} title={words} disabled={rowBusy} onmousedown={(e) => e.preventDefault()} onclick={(e) => (waitMenu === q.id ? (waitMenu = 0) : openWait(e, q.id))}><span>{words}</span>{#if !q.kept || n > 1}<small>{q.kept ? "Not sent" : state(q)}</small>{/if}</button>
            {#if ready && !works}<button class="choose" disabled={t.stopping || rowBusy} onclick={() => queueAct({ waiting: q.id, send: true })}>Send</button>{/if}
            {#if !q.given && !q.from}<button class="icon" aria-label="Edit" title="Edit" disabled={rowBusy} onclick={() => take(q.id)}><i aria-hidden="true" class="codicon codicon-edit"></i></button>{/if}
            <button class="icon dots" aria-label="More" title="More" aria-haspopup="menu" aria-expanded={waitMenu === q.id} disabled={rowBusy} onclick={() => (waitMenu = waitMenu === q.id ? 0 : q.id)}><i aria-hidden="true" class="codicon codicon-ellipsis"></i></button>
            {#if waitMenu === q.id}
              <div class="wait-menu" role="menu" tabindex="-1" aria-label="This message" popover="manual" use:above use:menuKeys={() => (waitMenu = 0)}>
                {#if ready && works}<button class="item" role="menuitem" disabled={t.stopping} onclick={() => chose(() => queueAct({ waiting: q.id, send: true }))}><span>Send immediately</span><small>Stops the agent</small></button>{/if}
                {#if ready && t.midway && works && !q.given && !q.from && !isCommand(q)}<button class="item" role="menuitem" disabled={t.stopping} onclick={() => chose(() => queueAct({ waiting: q.id, steer: true }))}><span>Steer</span><small>The agent goes on</small></button>{/if}
                {#if !q.given && !q.from}<button class="item" role="menuitem" onclick={() => { waitMenu = 0; void take(q.id); }}><span>Edit</span></button>{/if}
                {#if words}<button class="item" role="menuitem" onclick={() => chose(() => copy(words))}><span>Copy</span></button>{/if}
                {#if !q.given}<button class="item" role="menuitem" onclick={() => chose(() => queueAct({ waiting: q.id }))}><span>Don't send</span></button>{/if}
              </div>
            {/if}</div>
        {/each}{/if}
      </div>
    {/if}
    </div>
    </div>
    {#each threadVariations as vs (vs.id)}
      <VariationBar
        set={vs}
        busy={agents.busy}
        onselect={(variantId) => agents.selectVariation(t!.id, vs.id, variantId).catch(onerror)}
        onuse={(variantId, variantName) => useVariation(vs.id, variantId, variantName)}
        ondiscard={() => agents.clearVariation(t!.id, vs.id).then(() => focus(), onerror)}
        onescape={() => focus()}
      />
    {/each}
    <Composer bind:this={composer} {agents} bind:draft {pages} {activePage} {sketching} {onsketch} {onpage} {onpowers} onusage={usage} {onschedule} onnone={none} {onerror}
      onsent={toEnd} onanswer={async (choice, instead) => { const entry = agents.question?.id; if (!entry) return; backTo = null; atEnd = true; top = 0; queueScroll(true, true); const id = agents.open; const clean = instead && { ...instead, images: instead.images.map(({ data, mime, name, page }) => ({ data, mime, ...(name ? { name } : {}), ...(page ? { page } : {}) })), marks: await Promise.all(instead.marks.map((m) => finalizeMarkForSend(m))) }; await agents.act("answer", { entry, choice, instead: clean }); if (instead) agents.sent(id, instead); }} />
  {/if}
</aside>

<style>
  .agent { display: flex; flex: 1; flex-direction: column; min-height: 0; min-width: 0; container-type: inline-size; }
  .top { position: relative; display: flex; align-items: center; gap: 4px; height: 40px; flex: none; padding: 0 10px 0 12px; }
  .title { flex: 1 0 64px; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-weight: 600; color: var(--ink-hi); }
  .who { min-width: 0; max-width: 40%; margin: 0 4px 0 8px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ink-3); }
  @container (max-width: 310px) { .who { max-width: 30%; font-size: 12px; margin: 0 2px 0 4px; } }
  .top > .icon { color: var(--ink-3); }
  .icon { display: grid; place-items: center; flex: none; width: 24px; height: 24px; border-radius: 2px; }
  .icon:disabled { opacity: 0.4; cursor: default; }
  .icon:hover:enabled { background: var(--hover-2); }
  .icon.lit { color: var(--ink-hi); }
  .path:hover:enabled { color: var(--ink-hi); }
  .menu { position: absolute; right: 8px; top: 36px; z-index: 8; width: 280px; max-width: calc(100% - 16px); max-height: 60vh; overflow: auto; padding: 5px 0; background: var(--over); box-shadow: 0 0 0 3px var(--panel); }
  .menu p { margin: 0; padding: 4px 8px; color: var(--ink-3); }
  .item { display: flex; align-items: center; gap: 6px; width: 100%; min-height: 26px; }
  button.item { padding: 0 8px; justify-content: space-between; }
  button.item > span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  button.item > small { flex: none; white-space: nowrap; }
  .two { position: relative; }
  .two .pick { height: 40px; }
  .two .pick span { line-height: 18px; }
  .two span small, .sure small { display: block; overflow: hidden; text-overflow: ellipsis; line-height: 16px; }
  .two .icon { position: absolute; right: 4px; top: 8px; opacity: 0; pointer-events: none; background: var(--over); }
  .two.on .icon { background: var(--raised); }
  .two:hover .icon, .two .icon:focus-visible { opacity: 1; pointer-events: auto; z-index: 1; background: var(--raised); }
  .two:hover .pick, .two:has(.icon:focus-visible) .pick { padding-right: 34px; }
  .two:hover .icon:disabled, .two .icon:focus-visible:disabled { opacity: 0.4; }
  .sure { flex-wrap: wrap; padding: 6px 8px; background: var(--over); }
  .sure > span { flex: 1 0 100%; }
  .sure small { white-space: normal; }
  .item:hover { background: var(--hover-2); }
  .item.on { background: var(--raised); color: var(--ink-hi); }
  .pick { display: flex; flex: 1; min-width: 0; align-items: center; gap: 8px; height: 26px; padding: 0 8px; text-align: left; }
  .pick > span { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .pick > small { flex: none; white-space: nowrap; }
  small { font-size: 12px; color: var(--ink-3); }
  .item.on small { color: inherit; }
  small.calls, .item.on small.calls { color: var(--weld); }
  small.bad, .item.on small.bad { color: var(--madder); }
  .from { display: flex; align-items: center; gap: 6px; flex: none; height: 26px; padding: 0 12px; color: var(--ink-3); text-align: left; }
  .from:hover { color: var(--ink); }
  .from span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .focus-line { display: flex; align-items: center; gap: 8px; flex: none; min-height: 26px; padding: 3px 12px; border-bottom: 1px solid var(--line); background: var(--raised); color: var(--ink-2); font-size: 12px; }
  .focus-text { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .turn-allow { display: flex; align-items: center; gap: 6px; flex: none; margin: 6px 8px 0; padding: 5px 10px; background: var(--raised); color: var(--ink-2); font-size: 12px; }
  .turn-allow i { color: var(--lichen); font-size: 14px; }
  .turn-allow span { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .sender { display: flex; align-items: center; gap: 5px; }
  .sender i { font-size: 14px; }
  .body { position: relative; display: flex; flex: 1; flex-direction: column; min-height: 0; }
  /* The thread always keeps room: what lies below it scrolls if it is too much. */
  .dock { display: flex; flex: 0 1 auto; flex-direction: column; min-height: 0; overflow: hidden auto; }
  .thread { display: flex; flex: 1 0 45%; flex-direction: column; gap: 7px; min-height: 0; margin-left: -13px; padding: 6px 16px 12px 44px; overflow: hidden auto; overflow-anchor: none; scrollbar-width: none; } /* earlier() anchors manually; auto anchoring shifts scrollTop when old rows trim */
  /* What it did ends in what waits for a review. */
  .thread.waits { padding-bottom: 0; }
  .thread.waits::after { flex: 1 0 12px; width: 2px; margin: -8px 0 0 -18px; background: var(--orchil); content: ""; }
  .waits + .bar-of + .dock > :global(:first-child) { margin-top: 0; }
  .bar-of { position: relative; flex: none; height: 0; z-index: 2; }
  .bar-of > :global(*) { position: absolute; right: 0; top: calc(-1 * var(--high)); }
  /* The answer hangs on the agent's own thread. */
  .thread > :global(:not(.request, .trouble, .sr, .cards.asks))::before { position: absolute; left: -18px; top: -8px; bottom: 0; width: 2px; background: var(--orchil); content: ""; }
  .thread > .note:only-child::before { display: none; }
  .thread > :global(.request + *)::before { top: -7px; }
  .thread > :global(.says) { padding: 4px 0; }
  .thread.woven > :global(:last-child)::before, .thread.woven > :global(:has(+ .sr))::before { bottom: 17px; }
  .thread > :global(*) { position: relative; flex: none; }
  .thread img { max-width: 100%; max-height: 160px; border-radius: 2px; background: #fff; align-self: flex-start; }
  .request { position: relative; display: flex; flex-direction: column; gap: 7px; margin: 0 -8px 4px -23px; padding: 10px 12px; background: var(--over); color: var(--ink-hi); box-shadow: 0 0 0 3px var(--panel); }
  .request:not(:first-child) { margin-top: 14px; }
  .look { display: flex; align-items: center; gap: 6px; flex: none; padding: 0 8px 6px 12px; }
  .look input { flex: 1; min-width: 0; height: 28px; padding: 0 8px; border: 1px solid var(--edge); border-radius: 2px; background: var(--field); color: var(--ink-hi); font: inherit; user-select: text; }
  .look .choose[aria-pressed="true"] { background: var(--sel); border-color: var(--ink-hi); color: var(--ink-hi); }
  .time { display: flex; gap: 10px; margin-bottom: -5px; color: var(--ink-3); font: 11px/16px var(--mono); }
  .time + :global(.request) { margin-top: 0; }
  .waited { color: var(--weld); }
  .end { font-variant-numeric: tabular-nums; }
  .dotted { position: relative; }
  .dot { position: absolute; top: 4px; right: 1px; width: 2px; height: 10px; background: var(--weld); }
  .dot.works { background: var(--orchil); }
  .jump { display: flex; align-items: center; justify-content: center; gap: 7px; flex: none; height: 28px; margin: 6px 8px 0; padding: 0 13px; border: 1px solid var(--edge); border-radius: 2px; }
  .jump span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .jump:hover { background: var(--hover-2); border-color: var(--ink-hi); }
  .last { display: block; margin-top: 10px; }
  .lately { display: inline; text-align: left; color: var(--ink-hi); text-decoration: underline var(--edge); text-underline-offset: 3px; white-space: normal; overflow-wrap: anywhere; }
  .lately:hover { text-decoration-color: currentColor; }
  .jump.asks { background: var(--blue); border-color: var(--blue); color: var(--on); }
  .jump.asks:hover { background: var(--blue-hover); }
  .words.more { display: block; color: var(--ink-3); }
  .words { white-space: pre-wrap; overflow-wrap: anywhere; user-select: text; }
  .over { position: absolute; right: 4px; top: 4px; display: flex; background: var(--over); opacity: 0; }
  .request:hover .over, .request:focus-within .over { opacity: 1; }
  .request textarea { width: 100%; min-height: 54px; field-sizing: content; padding: 6px 8px; border: 1px solid var(--edge-2); border-radius: 2px; resize: none; background: var(--field); color: var(--ink); font: inherit; user-select: text; }
  .chips { display: flex; flex-wrap: wrap; gap: 6px; }
  .sent-pics { display: flex; flex-direction: column; gap: 3px; margin: 0; padding: 0; list-style: none; }
  .sent-pics li { display: flex; align-items: center; gap: 10px; min-height: 44px; padding: 4px; background: var(--raised); }
  .shown { display: block; align-self: flex-start; max-width: 100%; padding: 0; cursor: zoom-in; }
  .shown img { display: block; }
  .sent-thumb { display: grid; place-items: center; padding: 0; cursor: zoom-in; flex: none; width: 64px; height: 40px; overflow: hidden; background: var(--canvas, var(--table)); }
  .sent-thumb img { display: block; width: 100%; height: 100%; max-height: none; border-radius: 0; object-fit: cover; object-position: 0 50%; }
  .sent-meta { display: flex; flex: 1; flex-direction: column; min-width: 0; }
  .sent-meta strong { display: flex; align-items: center; gap: 6px; font-weight: 600; color: var(--ink-hi); }
  .sent-meta strong span, .sent-meta small { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .sent-meta small { font: 12px/18px var(--mono); color: var(--ink-3); }
  .sent-meta b { display: grid; place-items: center; flex: none; width: 16px; height: 16px; background: var(--blue); color: var(--on); font-size: 11px; font-weight: 600; }
  .chip span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .chip { display: inline-flex; align-items: center; gap: 6px; max-width: 100%; height: 22px; padding: 0 8px; background: var(--well); border-radius: 2px; font: 12px/22px var(--mono); }
  .chip i { font-size: 14px; }
  .ends { min-width: 0; overflow: hidden; color: inherit; text-align: left; text-overflow: ellipsis; text-decoration: underline; text-decoration-color: var(--edge-2); text-underline-offset: 3px; white-space: nowrap; } .ends:hover { color: var(--ink-hi); text-decoration-color: currentColor; }
  .woke { display: flex; align-items: center; gap: 9px; } .woke span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .thought { display: inline-flex; align-items: center; gap: 7px; max-width: 100%; color: var(--ink-3); text-align: left; white-space: normal; }
  .thought i { flex: none; font-size: 14px; }
  .thought:hover { color: var(--ink); }
  .thought.live { color: var(--ink); }
  .now { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .now .code { font: 12px/19px var(--mono); }
  .fold .thinking { display: flex; flex-direction: column; gap: 6px; }
  .thinking { margin: 6px 0 0; color: var(--ink-3); }
  .steps { display: flex; flex-direction: column; gap: 5px; margin: 0; padding: 8px 0 18px; list-style: none; }
  .steps li { display: flex; align-items: flex-start; gap: 10px; color: var(--ink-3); }
  .steps li > span:not(.how) { flex: 1; min-width: 0; overflow-wrap: anywhere; }
  .how { flex: none; width: 25px; padding-top: 3.5px; }
  .steps .in_progress { color: var(--ink-hi); }
  .compact { display: flex; align-items: center; gap: 12px; color: var(--ink-3); }
  .compact::after { flex: 1; height: 1px; background: var(--line-2); content: ""; }
  .compact button { display: flex; align-items: center; gap: 8px; min-width: 0; color: inherit; font-size: 12px; }
  .compact button:not(:disabled):hover { color: var(--ink-hi); text-decoration: underline; text-underline-offset: 4px; }
  .compact button:disabled { opacity: 1; cursor: default; }
  .saw { display: flex; gap: 6px; margin-top: 6px; overflow-x: auto; }
  .saw button { flex: none; width: 72px; height: 52px; padding: 0; border: 1px solid var(--line-2); overflow: hidden; }
  .saw button:hover { border-color: var(--ink-hi); }
  .saw img { width: 100%; height: 100%; margin: 0; border: 0; object-fit: cover; object-position: top; }
  .note { margin: 0; color: var(--ink-3); user-select: text; overflow-wrap: anywhere; }
  .busy { display: flex; align-items: center; gap: 7px; }
  .busy .elapsed { font: 11px/16px var(--mono); color: var(--ink-3); font-variant-numeric: tabular-nums; }
  .stall { position: relative; padding-top: 21px; }
  .stall::before { content: ""; position: absolute; left: 0; right: 0; top: 0; height: 13px; background: var(--seam-across); --rib: var(--weld); }
  .quick-q { position: relative; display: flex; flex-direction: column; gap: 8px; margin: 8px -8px 4px -23px; padding: 20px 12px 12px; background: var(--over); box-shadow: 0 0 0 3px var(--panel); }
  .quick-q::before { content: ""; position: absolute; left: 0; right: 0; top: 0; height: 13px; background: var(--seam-across); --rib: var(--weld); }
  .quick-head { display: flex; align-items: center; gap: 8px; font-size: 15px; font-weight: 600; color: var(--ink-hi); }
  .quick-opts { display: flex; flex-direction: column; gap: 5px; }
  .quick-opt { display: flex; align-items: flex-start; gap: 9px; width: 100%; padding: 7px 10px; border: 1px solid var(--edge-2); border-radius: 2px; background: var(--well); color: var(--ink); text-align: left; white-space: normal; }
  .quick-opt:hover, .quick-opt:focus-visible { border-color: var(--ink-hi); background: var(--hover-2); color: var(--ink-hi); }
  .quick-opt.other { color: var(--ink-3); }
  .quick-opt .qnum { display: grid; place-items: center; flex: none; width: 20px; height: 20px; margin-top: -1px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--panel); color: var(--ink-2); font: 600 11px/18px var(--mono); }
  .quick-opt span:last-child { flex: 1; min-width: 0; line-height: 18px; overflow-wrap: anywhere; }
  .trouble { display: flex; flex-direction: column; align-items: flex-start; gap: 8px; margin: 6px -8px 6px -23px; padding: 12px; background: var(--over); box-shadow: 0 0 0 3px var(--panel); user-select: text; overflow-wrap: anywhere; white-space: pre-wrap; }
  .trouble strong { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; color: var(--ink-hi); font-weight: 600; }
  .auth-badge { padding: 1px 6px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--panel); color: var(--ink-2); font-size: 11px; font-weight: 500; line-height: 16px; }
  .choose { min-height: 28px; padding: 0 13px; border: 1px solid var(--edge); border-radius: 2px; }
  .choose:hover { background: var(--hover-2); border-color: var(--ink-hi); }
  .link { color: var(--ink-hi); text-decoration: underline var(--edge); text-underline-offset: 3px; }
  .link:hover { text-decoration: underline; }
  .go { min-height: 28px; padding: 0 13px; border-radius: 2px; background: var(--blue); color: var(--on); font-weight: 600; }
  .trouble .go { max-width: 100%; overflow: hidden; text-overflow: ellipsis; }
  .go:hover { background: var(--blue-hover); }
  .queue { display: flex; flex-direction: column; gap: 4px; flex: none; margin: 6px 8px 0; color: var(--ink-3); }
  .of { display: flex; align-items: center; gap: 8px; padding: 0 4px 0 10px; }
  .of span { flex: 1; min-width: 0; }
  .queued .off { visibility: hidden; width: 0; margin-right: -6px; }
  .queued { display: flex; align-items: center; gap: 6px; padding: 2px 4px 2px 10px; border: 1px dashed var(--edge); border-radius: 2px; color: var(--ink-3); }
  .queued > i { flex: none; }
  .queued:has(.more) { position: relative; }
  .queued .more { min-height: 34px; justify-content: center; text-align: left; }
  .queued:has(.more:hover:enabled), .queued.open { border-color: var(--ink-hi); background: var(--hover-2); }
  .wait-menu { position: fixed; inset: auto; width: max-content; min-width: 196px; margin: 0; padding: 4px; border: 0; border-radius: 2px; background: var(--over); color: var(--ink); box-shadow: 0 0 0 3px var(--panel); }
  .wait-menu .item { gap: 16px; border-radius: 2px; }
  .wait-menu .item:disabled { color: var(--off); }
  .queued .choose { flex: none; max-width: 100%; overflow: hidden; text-overflow: ellipsis; }
  /* Several are one pile. Opened, its row is the head of the list. */
  .pile { position: relative; }
  .pile .what { gap: 1px; min-height: 38px; justify-content: center; text-align: left; }
  .pile small { display: flex; align-items: center; gap: 4px; min-width: 0; }
  .pile small .say { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .pile small i { flex: none; }
  .pile .what:hover :is(small, span) { color: var(--ink-hi); }
  .pile:not(.line) { margin-top: 6px; }
  .pile.three:not(.line) { margin-top: 11px; }
  .pile:not(.line)::before, .pile.three:not(.line)::after { content: ""; position: absolute; right: 6px; bottom: calc(100% + 1px); left: 6px; height: 4px; border: 1px dashed var(--edge); border-bottom: 0; border-radius: 2px 2px 0 0; }
  .pile.three:not(.line)::after { right: 12px; bottom: calc(100% + 6px); left: 12px; }
  .pile.line { border-color: transparent; }
  .pile.line .what { min-height: 28px; }
  .low .pile:not(.line) { margin-top: 0; }
  .low .pile.queued::before, .low .pile.queued::after { display: none; }
  .queued .what { display: flex; flex: 1; flex-direction: column; min-width: 0; }
  .queued .what > * { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .queued .what > span { color: var(--ink); }
  .low .pile .what { flex-direction: row-reverse; align-items: center; justify-content: flex-end; gap: 10px; min-height: 28px; }
  .low .pile .what > small { flex: 0 1 auto; min-width: 0; }
  .low .pile .what > span { flex: 1 1 0; min-width: 0; }
  .reached { display: flex; gap: 10px; color: var(--ink-hi); white-space: pre-wrap; overflow-wrap: anywhere; user-select: text; }
  .reached > :global(svg) { margin-top: 3.5px; }
  .tool-hint { display: flex; align-items: flex-start; gap: 6px; flex: none; margin: 6px 8px 0; padding: 6px 6px 6px 10px; background: var(--raised); color: var(--ink-3); font-size: 12px; line-height: 17px; }
  .tool-hint span { flex: 1; min-width: 0; overflow-wrap: anywhere; }
  .offer { display: flex; flex-direction: column; gap: 6px; flex: none; margin: 6px 8px 0; padding: 8px 10px; background: var(--raised); overflow-wrap: anywhere; }
  .edits { display: flex; flex-direction: column; gap: 6px; flex: none; margin: 6px 8px 0; padding: 8px 6px 8px 10px; background: var(--raised); }
  .onward { display: flex; flex-wrap: wrap; align-items: center; gap: 2px 18px; flex: none; margin: 6px 8px 0; padding: 0 10px; }
  .onward button { display: inline-flex; align-items: center; gap: 7px; height: 28px; color: var(--ink-hi); }
  .onward button span { text-decoration: underline var(--edge); text-underline-offset: 3px; }
  .onward button:hover span { text-decoration-color: currentcolor; }
  .onward i { flex: none; color: var(--ink-3); font-size: 14px; }
  .onward .of { display: inline-flex; flex-wrap: wrap; align-items: center; gap: 0 7px; color: var(--ink-3); }
  /* In a low window it is one line. */
  .low .edits { flex-flow: row wrap; align-items: center; padding: 4px 4px 4px 10px; }
  .low .edits .sum { flex: 1 1 120px; min-width: 0; overflow: hidden; padding-right: 0; }
  .low .edits .sum strong, .low .edits .tools .space { display: none; }
  .low .edits .tools button:not(.see) { padding: 0 8px; }
  .low .edits .tools .see { margin-right: 4px; }
  .low .edits ul { order: 3; flex: 1 0 100%; max-height: 72px; }
  .sum { display: flex; align-items: center; gap: 8px; width: 100%; height: 23px; margin: -2px 0; padding-right: 6px; }
  .sum strong { color: var(--ink-hi); font-weight: 600; }
  .which { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .space { flex: 1; }
  .plus, .minus { flex: none; font: 12px/19px var(--mono); }
  .plus { color: var(--lichen); }
  .minus { color: var(--madder); }
  .edits ul { margin: 0; padding: 0 6px 0 24px; list-style: none; max-height: 132px; overflow: auto; }
  .edits li { display: flex; align-items: center; gap: 6px; height: 26px; }
  .path { flex: none; max-width: 60%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font: 12px/19px var(--mono); }
  .edits li small { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .edits li .kind { flex: none; }
  .tools { display: flex; align-items: center; gap: 6px; }
  .offer .tools { flex-wrap: wrap; }
  .request .tools { justify-content: flex-end; }
  .tools .see[aria-pressed="true"] { text-decoration-color: var(--ink-hi); text-decoration-thickness: 2px; }
  /* What goes somewhere is underlined, what does something has a frame. */
  .tools button { height: 28px; padding: 0 13px; border: 1px solid var(--edge); border-radius: 2px; }
  .tools .see { padding: 0; border: 0; color: var(--ink-hi); text-decoration: underline var(--edge); text-underline-offset: 3px; }
  .tools .go { border-color: var(--blue); }
  .tools button:hover:enabled:not(.go, .see) { background: var(--hover-2); border-color: var(--ink-hi); }
  .tools .see:hover { text-decoration-color: currentcolor; }
  .tools button:disabled { border-color: var(--edge-off); color: var(--off); cursor: default; }
  .none { padding: 24px 12px; }
  h3 { margin: 0; font-size: 15px; font-weight: 600; color: var(--ink-hi); }
  .none p { margin: 8px 0 16px; color: var(--ink-3); }
</style>
