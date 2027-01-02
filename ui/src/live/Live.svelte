<script lang="ts">
  import { nameOfTask } from "./behind.ts";
  import { fade } from "svelte/transition";
  import { place as keepPlace } from "./places";
  import { glideAll, glideFrom, slide, still, strips, TIME } from "./motion";
  import { onMount, setContext, tick, untrack } from "svelte";
  import * as core from "./api.ts";
  import { pull } from "./pull.ts";
  import * as model from "./canvas.ts";
  import { Agents, type Entry, type Request } from "./agents.svelte.ts";
  import { checkBlock, markdown } from "./markdown.ts";
  import AgentPanel from "./AgentPanel.svelte";
  import { Code } from "./code.svelte.ts";
  import CodePanel from "./CodePanel.svelte";
  import Bars, { type Bar } from "./Bars.svelte";
  import Toast from "./Toast.svelte";
  import Sheet from "./Sheet.svelte";
  import { cutOff, type Cut } from "./history.ts";
  import { Drafts } from "./drafts.svelte.ts";
  import Files from "./Files.svelte";
  import DesignPanel from "./DesignPanel.svelte";
  import { artboards, Draw, isDesign, listArtboards, newDesign as startDesign } from "./draw.svelte.ts";
  import Drawing from "./Drawing.svelte";
  import DrawLayers from "./DrawLayers.svelte";
  import DrawPanel from "./DrawPanel.svelte";
  import { Design, type Shown as OnlyShown } from "./design.svelte.ts";
  import { measureSpacing, referenceRect } from "./measure.ts";
  import SpacingGuides from "./SpacingGuides.svelte";
  import Layers from "./Layers.svelte";
  import Review from "./Review.svelte";
  import RunCard from "./RunCard.svelte";
  import Starting from "./Starting.svelte";
  import Designs from "./Designs.svelte";
  import Home from "./Home.svelte";
  import Sash from "./Sash.svelte";
  import ThreadList from "./ThreadList.svelte";
  import TerminalPanel from "./TerminalPanel.svelte";
  import { Terminals } from "./terminals.ts";
  import { Git, type Shown } from "./git.svelte.ts";
  import BranchPicker from "./BranchPicker.svelte";
  import DiffPanel from "./DiffPanel.svelte";
  import ExportForm from "./ExportForm.svelte";
  import GoToFile from "./GoToFile.svelte";
  import Commands, { type Command } from "./Commands.svelte";
  import WebPage from "./WebPage.svelte";
  import ViewTab from "./ViewTab.svelte";
  import type { View } from "./given.ts";
  import { nameOf, Webs } from "./webs.svelte.ts";
  import RequestForm from "./RequestForm.svelte";
  import SourceControl from "./SourceControl.svelte";
  import TrashView from "./TrashView.svelte";
  import Images from "./Images.svelte";
  import RunView from "./RunView.svelte";
  import type { Chosen } from "./ChecksList.svelte";
  import SettingsTab, { type Part } from "./SettingsTab.svelte";
  import RemoteQuickSheet from "./RemoteQuickSheet.svelte";
  import Schedules from "./Schedules.svelte";
  import { begun as newSchedule, moment } from "./schedule.ts";
  import type { Mark, Schedule, Spot } from "./agentTypes.ts";
  import BehindTab from "./BehindTab.svelte";
  import ThreadText from "./ThreadText.svelte";
  import NotePopover from "./NotePopover.svelte";
  import { placeTitle, setNote } from "./markNotes.ts";
  import ArtifactView from "./ArtifactView.svelte";
  import Ideas from "./Ideas.svelte";
  import { extractArtifacts, type Artifact } from "./artifacts.ts";
  import OpenTabs, { type Front } from "./OpenTabs.svelte";
  import { settings as chosenSettings } from "./settings.svelte.ts";
  import { twoKeys } from "./shortcuts.ts";
  import { keepFocus } from "./icons.ts";
  import { onColour, usual as usualSettings } from "./settings.ts";
  import SearchView from "./SearchView.svelte";
  import HandsOnPage from "./Hands.svelte";
  import Light from "./Shine.svelte";
  import ToolBar, { type Way } from "./ToolBar.svelte";
  import { Shine } from "./shine.svelte.ts";
  import { Stills } from "./stills.svelte.ts";
  import { Hands, No, type Errand } from "./hands.svelte.ts";
  import State from "./State.svelte";
  import Thumb from "./Thumb.svelte";
  import TitleMenu from "./TitleMenu.svelte";
  import { Threads } from "./threads.svelte.ts";
  import { Search, type OnPage } from "./search.svelte.ts";
  import TurnOverlay from "./TurnOverlay.svelte";
  import { modes as turnModes, TurnShots } from "./turnshots.svelte.ts";
  import SketchOverlay from "./SketchOverlay.svelte";
  import { compositeSketchOnPng, type SketchStroke } from "./sketch.ts";

  let canvas = $state(model.emptyCanvas());
  let cam = $state<model.Camera>({ x: 48, y: 48, z: 0.5 });
  let projects = $state<core.Project[]>([]);
  let project = $state.raw<core.Project | null>(null);
  let plan = $state.raw<core.Process[]>([]);
  let changedScripts = $state.raw<string[]>([]);
  let checks = $state.raw<core.Checks | null>(null);
  let approved = $state(false);
  let processes = $state.raw<core.Running[]>([]);
  let hintHeight = $state(0);
  let chosen = $state("");
  let panel = $state(true);
  let untouched = true; // nobody used the terminal since weft showed it
  let busy = $state(false);
  let proposed = $state.raw<core.Process[] | null>(null); // by an agent; the person still has to approve it
  let editing = $state(false); // the person changes what runs
  let rev = 0;
  let launch = $state(""); // of the core; another one means that it stopped and was started again
  let listed = 0; // the rev of the list of projects
  let byHand = false; // the person moved the canvas: new pages must not move it again
  let active = $state(0);
  let address = $state("");
  let adding = $state<string | null>(null); // the path of a page, while the person types it
  let problem = $state("");
  let gliding = $state(false);
  let panning = $state(false);
  let viewWide = $state(0);
  let viewHigh = $state(0);
  let spaceHeld = $state(false);
  let view: HTMLElement;
  const agents = new Agents();
  const webs = new Webs(core.shell, () => chosenSettings.now["web.searchWith"] === "browser");
  let touched = 0; // when the person last moved the canvas
  const hands = new Hands(core.shell, {
    canvas: () => canvas,
    front: () => front,
    open(address, match = "path") {
      const key = model.pageKey(address, canvas.routes, match);
      const was = canvas.artboards.find((a) => a.path === key);
      if (!was) {
        const a = model.addPage(canvas, address, true, match);
        overview();
        return a;
      }
      was.address = address;
      model.reload(canvas, was);
      return was;
    },
    reloaded() {
      changesReady = false;
    },
    async picture(name) {
      // The canvas moves for a picture, so it waits until the person's hands are off it.
      for (let i = 0; i < 100 && (Date.now() - touched < 1000 || panning || gliding || altHeld || commenting || choosing || taking); i++) await new Promise((ok) => setTimeout(ok, 100));
      const a = place(name);
      return a ? picture({ x: 0, y: 0, width: model.WIDTH, height: model.HEIGHT }, a) : null;
    },
    async captureWindow() {
      if (!core.shell?.captureWindow) return null;
      return core.shell.captureWindow();
    },
    async capturePage(name, opts) {
      if (!core.shell?.capturePage) return null;
      const frame = canvas.frames.find((f) => f.name === name);
      const r = await core.shell.capturePage({ name, ...(frame?.address ? { url: frame.address } : {}), ...opts });
      if (r?.no) throw new No(r.no);
      return r?.is ?? null;
    },
    async captureDesign(spec, scale) {
      const p = project;
      if (!p) throw new No("No project is open.");
      const hash = spec.indexOf("#");
      const rawFile = (hash >= 0 ? spec.slice(0, hash) : spec).trim();
      const boardName = hash >= 0 ? spec.slice(hash + 1).trim() : "";
      const file = inProject(rawFile);
      if (!file || !isDesign(file)) throw new No("That is not a design of this project. A design is a file that ends in .weft.");
      const f = await core.call<{ text: string; no?: string }>("POST", `/live/file?project=${p.id}`, { path: file }).catch((e) => { throw new No(e.message); });
      if (f.no) throw new No(/does not exist/i.test(f.no) ? `File not found: ${file}` : f.no);
      const all = await artboards(f.text, file, p.id);
      if (!all.length) throw new No('It has no artboard. Each one is a <section data-board="Name"> right in the body.');
      const chosen = boardName ? all.find((x) => x.path === boardName) : all[0];
      if (!chosen) throw new No(`Artboard not found: ${boardName}. Available artboards: ${all.map((x) => x.path).join(", ")}.`);
      const png = await core.shell?.draw(chosen.html, chosen.path, scale === 2 ? 2 : 1);
      if (!png) throw new No(`No picture could be taken for artboard ${chosen.path}.`);
      return { png, label: `${file}#${chosen.path}` };
    },
    web: (m, left) => webs.run(m, left),
    async other(m, spot, left) {
      const i = m.in;
      const board = (page: string) => {
        if (!page.trim()) return { path: "", match: "path" as model.PageMatch, a: undefined };
        const u = URL.parse(page, canvas.origin || "http://none");
        if (!u || u.origin !== canvas.origin) return { path: "", match: "path" as model.PageMatch, a: undefined };
        const match: model.PageMatch = u.search ? "exact" : "path";
        const path = model.pageKey(u.href, canvas.routes, match);
        return { path, match, a: canvas.artboards.find((x) => x.path === path) };
      };
      if (m.what === "design_list") {
        const p = project;
        if (!p) throw new No("No project is open.");
        if (i.file) {
          const file = inProject(i.file);
          if (!file || !isDesign(file)) throw new No("That is not a design of this project. A design is a file that ends in .weft.");
          const f = await core.call<{ text: string; no?: string }>("POST", `/live/file?project=${p.id}`, { path: file }).catch((e) => { throw new No(e.message); });
          if (f.no) throw new No(/does not exist/i.test(f.no) ? `File not found: ${file}` : f.no);
          const meta = listArtboards(f.text);
          return { text: JSON.stringify({ file, count: meta.length, artboards: meta }) };
        }
        const found = await core.call<string[]>("GET", `/live/files?project=${p.id}&q=.weft`).catch((e) => { throw new No(e.message); });
        const designFiles = found.filter(isDesign).slice(0, 20);
        const files = await Promise.all(designFiles.map(async (file) => {
          const f = await core.call<{ text: string; no?: string }>("POST", `/live/file?project=${p.id}`, { path: file }).catch(() => null);
          const meta = f && !f.no ? listArtboards(f.text) : [];
          return { file, count: meta.length, artboards: meta };
        }));
        return { text: JSON.stringify({ count: files.length, files }) };
      }
      if (m.what === "design") {
        const p = project;
        if (!p) throw new No("No project is open.");
        const file = inProject(i.file ?? "");
        if (!file || !isDesign(file)) throw new No("That is not a design of this project. A design is a file that ends in .weft.");
        const f = await core.call<{ text: string; no?: string }>("POST", `/live/file?project=${p.id}`, { path: file }).catch((e) => { throw new No(e.message); });
        if (f.no) throw new No(/does not exist/i.test(f.no) ? `File not found: ${file}` : f.no);
        const all = await artboards(f.text, file, p.id);
        if (!all.length) throw new No('It has no artboard. Each one is a <section data-board="Name"> right in the body.');
        const requested = i.artboards?.length
          ? i.artboards.map((name) => String(name).trim()).filter(Boolean)
          : i.artboard
            ? [i.artboard]
            : [all[0].path];
        if (!requested.length) requested.push(all[0].path);
        const missing = requested.filter((name) => !all.some((x) => x.path === name));
        if (missing.length) throw new No(`Artboard not found: ${missing.join(", ")}. Available artboards: ${all.map((x) => x.path).join(", ")}.`);
        const chosen = requested.map((name) => all.find((x) => x.path === name)!);
        const scale = i.scale === 2 ? 2 : 1;
        const pngs: string[] = [];
        for (const b of chosen) {
          const png = await core.shell?.draw(b.html, b.path, scale);
          if (!png) throw new No(`No picture could be taken for artboard ${b.path}.`);
          pngs.push(png);
        }
        const scaleNote = scale > 1 ? ` (scale ${scale}x)` : "";
        const available = `All artboards: ${all.map((x) => x.path).join(", ")}.`;
        if (chosen.length === 1) {
          return { png: pngs[0], text: `The artboard ${chosen[0].path} of ${file} as it is saved${scaleNote}. ${available}` };
        }
        return { png: pngs[0], pngs, text: `Artboards ${chosen.map((b) => b.path).join(", ")} of ${file} as saved${scaleNote}. ${available}` };
      }
      if (m.what === "unsaved") return { text: "", files: code.dirty.map((t) => t.path) };
      if (m.what === "canvas") {
        if (!canvas.origin) throw new No("The app does not run, so it has no pages.");
        const add = (i.add ?? []).map((p) => ({ p, ...board(p) }));
        const remove = (i.remove ?? []).map((p) => ({ p, ...board(p) }));
        const wrong = [...add.filter((x) => !x.path), ...remove.filter((x) => !x.a)].map((x) => x.p || '""');
        if (wrong.length) throw new No(`Not ${wrong.length === 1 ? "a page" : "pages"} of the app that can be used here: ${wrong.join(", ")}`);
        for (const x of remove) {
          const use = hands.pages[canvas.frames.find((f) => f.artboard === x.a!.id)?.name ?? ""];
          if (use?.taken) throw new No(`The person is using ${x.a!.path}.`);
          if (use && use.thread !== m.thread) throw new No(`${use.by} is using ${x.a!.path}.`);
        }
        for (const x of add) if (!x.a) model.addPage(canvas, new URL(x.p, canvas.origin).href, true, x.match);
        for (const x of remove) {
          const at = canvas.artboards.indexOf(x.a!);
          const wasActive = x.a!.id === active;
          model.removeArtboard(canvas, x.a!.id);
          if (wasActive) active = canvas.artboards[Math.max(0, at - 1)]?.id ?? 0;
        }
        const go = () => look(canvas.artboards);
        return { text: `On the canvas: ${canvas.artboards.map((a) => a.path).join(", ")}. ${offer(m.by, "all pages", go)}` };
      }
      if (m.what === "export") {
        const list = (i.pages ?? []).map((p) => ({ p, ...board(p) }));
        const wrong = list.filter((x) => !x.a).map((x) => x.p);
        if (wrong.length) throw new No(`Not on the canvas: ${wrong.join(", ")}. Open them with page_open.`);
        const pages = list.map((x) => showing(x.a!));
        const exportNotice = `${m.by} exports ${pages.map((p) => p.path).join(", ")}. Choose where it goes.`;
        notice = exportNotice;
        noticeSeq = ++barSeq;
        told = null;
        const watch = setInterval(() => { if (left()) core.shell?.stopExport(); }, 300);
        const r = await core.shell!.export({ kind: i.as!, name: pages.length > 1 ? project!.name : pages[0].path.replace(/[[\]]/g, "").split("/").filter(Boolean).join("-") || "home", pages, width: model.WIDTH, height: model.HEIGHT, scale: 2, whole: true, seconds: i.seconds || 5, fps: 30 }).finally(() => { clearInterval(watch); clearNotice(exportNotice); });
        if (r.problem) throw new No(r.problem);
        return { text: r.saved ? `Saved as ${r.saved}.` : "The person did not choose a place, so nothing was exported." };
      }
      if (i.file) {
        const p = inProject(i.file);
        if (!p) throw new No("That file is not in this project.");
        const f = await core.call<{ text?: string; no?: string }>("POST", `/live/file?project=${project!.id}`, { path: p }).catch((e) => { throw new No(e.message); });
        if (isDesign(p)) {
          if (f.no) throw new No(/does not exist/i.test(f.no) ? `File not found: ${p}` : f.no);
          const names = listArtboards(f.text ?? "").map((b) => b.name);
          if (!names.length) throw new No('It has no artboard. Each one is a <section data-board="Name"> right in the body.');
          return { text: `${offer(m.by, p, () => showIdea(p))} They have it as an artifact too: ${names.join(", ")}. They can choose one to build, or say what to change.` };
        }
        return { text: offer(m.by, p, () => openFile(p, i.line ?? 0)) };
      }
      if (i.page) {
        const { a } = board(i.page);
        if (!a) throw new No(`${i.page} is not on the canvas. Open it with page_open.`);
        return { text: offer(m.by, a.path, () => { byHand = true; toCanvas(); show(a); }) };
      }
      const view = i.view!;
      return { text: offer(m.by, view === "changes" ? "its changes" : view, () => {
        if (view === "terminal" && processes.length) { panel = true; openedFor = ""; }
        else if (view === "changes") { openSide("agent"); if (agents.open !== m.thread) agents.read(m.thread).catch(fail); openReview(); }
        else { if (view === "pages") toCanvas(); openLeft(view === "pages" ? "canvas" : view as Left); }
      }) };
    },
    show: (a) => turnTo(a),
  });
  /** The page that an agent works on is in front, unless the person is busy with something else. */
  function turnTo(a: model.Artboard) {
    const busy = Date.now() - touched < 3000 || writes() || panning || choosing || moving || taking || commenting || (side === "design" && !!design.id);
    if (active !== a.id && !busy) show(a);
  }
  const shine = new Shine({
    canvas: () => canvas,
    since: async (frame) => {
      const c = (await core.shell?.ask(frame, "calm")) as { since: number; restless: boolean } | null;
      return !c || c.restless ? Infinity : c.since;
    },
    path: (f) => place(f.name)?.path ?? "",
    one(f) { const a = place(f.name); if (a) turnTo(a); },
  });
  // What an agent was asked about a page, it does there.
  const threads = new Threads();
  let list: HTMLElement | undefined = $state(); // the pane on the left, which scrolls
  let sources = $state.raw<Record<string, string>>({}); // page -> the file that it is written in
  let given = $state.raw<Record<string, string>>({}); // thread -> page
  const lit = $derived(new Set([
    ...Object.keys(shine.pages),
    ...Object.entries(hands.pages).filter(([, u]) => !u.taken).map(([name]) => name),
    ...canvas.frames.filter((f) => agents.threads.some((t) => t.status === "working" && given[t.id] === place(f.name)?.path)).map((f) => f.name),
  ]));
  // Whoever writes is not taken somewhere else: they get a button for it.
  let typedAt = 0;
  let wish = $state.raw<{ by: string; what: string; go: () => void } | null>(null);
  const writes = () => Date.now() - typedAt < 4000 && !!document.activeElement?.closest("input, textarea, [contenteditable], .term, .monaco-editor");
  function offer(by: string, what: string, go: () => void) {
    if (writes()) {
      wish = { by, what, go };
      return `The person is writing right now, so weft offers them ${what} with a button.`;
    }
    wish = null;
    go();
    return `The person sees ${what} now.`;
  }
  $effect(() => {
    const working = new Set(agents.threads.filter((t) => t.status === "working" || t.status === "asking").map((t) => t.id));
    void canvas.frames;
    untrack(() => hands.only(working));
  });
  // The settings are a tab beside the canvas. It stays when the person goes back to the canvas, until it is closed.
  let settings = $state(false); // it is in front
  let settingsTab = $state(false);
  let part = $state<Part>("look");
  let settingsFile = $state(false); // it shows settings.json
  function openSettings(p?: Part) {
    if (p) { part = p; settingsFile = false; }
    settings = settingsTab = true;
    chosenSettings.load().catch(fail);
  }
  function shutSettings() { settings = settingsTab = false; }
  // So are the review of what an agent changed, and the changes that git sees.
  let reviewing = $state(false);
  let reviewTab = $state(false);
  // And the thread as Markdown.
  let reading = $state(false);
  let readingTab = $state(false);
  // And the persistent Artifact tab.
  let artifactOpen = $state(false);
  let artifactDecisions = $state<Record<string, "proceed" | "revise">>({});
  const artifacts = $derived(extractArtifacts(agents.entries));
  const activeArtifactDecisions = $derived(
    Object.fromEntries(
      Object.entries(artifactDecisions)
        .filter(([k]) => k.startsWith(`${agents.open}:`))
        .map(([k, v]) => [k.slice(agents.open.length + 1), v]),
    ) as Record<string, "proceed" | "revise">,
  );
  const artifactNeedsFeedback = $derived(artifacts.some((a) => a.requestFeedback && !a.superseded && !activeArtifactDecisions[a.id]));
  let sendingArtifact = $state(false);
  async function proceedArtifact(a: Artifact) {
    if (sendingArtifact || agents.busy) return;
    if (!agents.agent) { openSettings("agents"); return; }
    const projId = project?.id;
    let threadId = agents.open;
    let gotThread = false;
    sendingArtifact = true;
    try {
      await agents.send({ text: `Proceed with "${a.title}".`, images: [], about: null, marks: [], files: [] }, false, false, (id) => {
        threadId = id;
        gotThread = true;
      });
      if (!gotThread || project?.id !== projId || !threadId) return;
      artifactDecisions = { ...artifactDecisions, [`${threadId}:${a.id}`]: "proceed" };
      say("Sent Proceed to the thread.", true);
    } catch (e) {
      fail(e);
    } finally {
      sendingArtifact = false;
    }
  }
  async function reviseArtifact(a: Artifact, feedback: string, sendNow: boolean): Promise<boolean> {
    const prompt = feedback ? `Revise "${a.title}":\n${feedback}` : `Revise "${a.title}": `;
    if (!sendNow) {
      draft = { ...draft, text: draft.text.trim() ? `${draft.text.trimEnd()}\n\n${prompt}` : prompt };
      openSide("agent");
      tick().then(() => agentPanel?.focus());
      return true;
    }
    if (sendingArtifact || agents.busy) return false;
    if (!agents.agent) { openSettings("agents"); return false; }
    const projId = project?.id;
    let threadId = agents.open;
    let gotThread = false;
    sendingArtifact = true;
    try {
      await agents.send({ text: prompt, images: [], about: null, marks: [], files: [] }, false, false, (id) => {
        threadId = id;
        gotThread = true;
      });
      if (!gotThread || project?.id !== projId || !threadId) return false;
      artifactDecisions = { ...artifactDecisions, [`${threadId}:${a.id}`]: "revise" };
      say("Sent revision notes to the thread.", true);
      return true;
    } catch (e) {
      fail(e);
      return false;
    } finally {
      sendingArtifact = false;
    }
  }
  // And what agents do at set times.
  let schedules = $state.raw<Schedule[]>([]);
  let scheduling = $state(false);
  let scheduleTab = $state(false);
  let scheduleDraft = $state<Schedule | null>(null);
  function openSchedules(text = "") {
    if (text) scheduleDraft = newSchedule(text, agents.agent?.id ?? agents.first);
    bring("schedules");
  }
  /** One that was due while weft was closed runs now. The person hears of that, as they did not expect it any more. */
  function tellLate(now: Schedule[]) {
    for (const x of now) {
      const [r, was] = [x.runs[0], schedules.find((y) => y.id === x.id)];
      if (!r?.late || !r.thread || !was || was.runs[0]?.due === r.due && was.runs[0].thread) continue;
      const what = x.text.trim().split("\n")[0];
      say(`“${what}” was due ${moment(r.due)}, when weft was not open with this project. It runs now.`, false, [{ name: "Open its thread", go: () => showThread(r.thread!) }]);
      tell("A scheduled task runs now", `${what} was due ${moment(r.due)}`, r.thread);
    }
  }
  let draft = $state<Request>({ text: "", images: [], about: null, marks: [], files: [] });
  // Each thread has its own. "" is for a thread that is still to come.
  const blank = (): Request => ({ text: "", images: [], about: null, marks: [], files: [] });
  const typed = (r: Request) => !!r.text.trim() || !!r.more || !!r.images.length || !!r.about || !!r.marks.length || !!r.files.length;
  let others = $state.raw<Record<string, Request>>({}); // of the threads that are not open
  const unsent = $derived(new Set(Object.keys(others)));
  agents.opens = (from, to, carry) => {
    const now = $state.snapshot(draft) as Request;
    const rest = { ...others };
    const there = rest[to] ?? blank();
    delete rest[to];
    delete rest[from];
    if (carry) {
      // What was typed for the other one is not lost either.
      draft = typed(there) ? joined(there, now) : now;
    } else {
      if (typed(now)) rest[from] = now;
      draft = there;
    }
    others = rest;
  };
  agents.arrived = (id) => {
    const { "": left, ...rest } = others;
    if (left) others = { ...rest, [id]: rest[id] ? joined(rest[id], left) : left };
  };
  const joined = (a: Request, b: Request): Request => ({ text: [a.text, b.text].filter(Boolean).join("\n"), images: [...a.images, ...b.images], about: a.about ?? b.about, marks: [...a.marks, ...b.marks], files: [...new Set([...a.files, ...b.files])], more: [a.more, b.more].filter(Boolean).join("\n") || undefined });
  agents.back = (thread, r) => {
    if (thread === agents.open) draft = joined(r, $state.snapshot(draft) as Request);
    else others = { ...others, [thread]: joined(r, others[thread] ?? blank()) };
  };
  let agentPanel: AgentPanel | undefined = $state();
  let notice = $state("");
  let barSeq = 0;
  let noticeSeq = $state(0);
  let problemSeq = $state(0);
  const setProblem = (text: string) => { problem = text; if (text) problemSeq = ++barSeq; };
  let mended = $state(""); // what became of weft's own data
  let toast = $state.raw({ text: "" }); // a new one each time, so that its time starts again
  /** Says something. What only confirms goes by itself; the rest waits for the person. */
  const clearNotice = (match?: string) => {
    if (match === undefined || notice === match) {
      notice = "";
      told = null;
    }
  };
  const clearProjectState = () => {
    notice = "";
    told = null;
    problem = "";
    noticeSeq = 0;
    problemSeq = 0;
    waits = [];
    unanswered = "";
    toast = { text: "" };
    seekSays = "";
    health = "fine";
    changesReady = false;
    asked = null;
    for (const timer of turnShotTimers.values()) clearTimeout(timer);
    turnShotTimers.clear();
    turnShotSeqByThread.clear();
    turnShotSeq++;
    wasWorking = {};
    turnShots.clear();
  };
  const say = (text: string, brief = false, acts?: Bar["acts"]) => {
    if (brief) {
      toast = { text };
    } else {
      notice = text;
      noticeSeq = ++barSeq;
      told = acts
        ? {
            text,
            acts: acts.map((a) => ({
              ...a,
              go: async () => {
                try {
                  await a.go();
                } catch {
                  return;
                }
                clearNotice(text);
              },
            })),
          }
        : null;
    }
  };
  let told = $state.raw<{ text: string; acts: Bar["acts"] } | null>(null); // what can be done about the notice
  let altHeld = $state(false);
  let sketchingKey = $state<number | null>(null);
  const sketchSeq = new Map<number, number>();
  $effect(() => {
    if (sketchingKey === null) return;
    if (covered || !draft.marks.some((m) => m.key === sketchingKey && m.at)) sketchingKey = null;
  });
  function setMarkCapture(key: number, here: number | undefined, data: string) {
    const m = project?.id === here ? markOf(key) : undefined;
    if (!m) return;
    const base = { data, mime: "image/png" };
    m.baseImage = base;
    const strokes = m.sketch;
    if (!strokes?.length) {
      m.image = { ...base };
      if (!draft.marks.includes(m)) others = { ...others };
      return;
    }
    const seq = (sketchSeq.get(key) ?? 0) + 1;
    sketchSeq.set(key, seq);
    compositeSketchOnPng(base.data, strokes, base.mime).then((composited) => {
      const cur = project?.id === here ? markOf(key) : undefined;
      if (!cur || sketchSeq.get(key) !== seq || cur.baseImage !== base) return;
      cur.image = { ...base, mime: "image/png", data: composited };
      if (!draft.marks.includes(cur)) others = { ...others };
    }, () => {
      const cur = project?.id === here ? markOf(key) : undefined;
      if (!cur || sketchSeq.get(key) !== seq || cur.baseImage !== base) return;
      cur.image = { ...base };
      if (!draft.marks.includes(cur)) others = { ...others };
    });
  }
  function updateMarkSketch(key: number, strokes: SketchStroke[]) {
    const m = markOf(key);
    if (!m) return;
    m.sketch = strokes.length ? strokes : undefined;
    if (!draft.marks.includes(m)) others = { ...others };
    const seq = (sketchSeq.get(key) ?? 0) + 1;
    sketchSeq.set(key, seq);
    const base = m.baseImage;
    if (!base) return;
    if (!strokes.length) {
      m.image = { ...base };
      if (!draft.marks.includes(m)) others = { ...others };
      return;
    }
    compositeSketchOnPng(base.data, strokes, base.mime).then((composited) => {
      const cur = markOf(key);
      if (!cur || sketchSeq.get(key) !== seq || cur.baseImage !== base) return;
      cur.image = { ...base, mime: "image/png", data: composited };
      if (!draft.marks.includes(cur)) others = { ...others };
    }, () => {});
  }
  function toggleSketch(m: { key?: number; at?: { path: string } }) {
    if (!m.key || !m.at) return;
    if (sketchingKey === m.key) { sketchingKey = null; return; }
    toCanvas();
    setWay("use");
    const frame = canvas.frames.find((f) => f.path === m.at?.path);
    const a = frame && place(frame.name);
    if (a && active !== a.id) void show(a);
    sketchingKey = m.key;
  }
  let mark = $state<{ frame: string; x: number; y: number; width: number; height: number } | null>(null); // being drawn, on its page

  let side = $state<"agent" | "design">("agent"); // what the right column shows
  const shown = (name: string) => canvas.frames.find((f) => f.name === name)?.path ?? "";
  const design = new Design({ project: () => project?.id ?? 0, page: shown, frames: () => canvas.frames.map((f) => f.name), refresh });

  let left = $state<"canvas" | "files" | "search" | "images" | "run" | "git" | "trash">("canvas"); // the view beside the canvas
  const leftOf = new Map<number, typeof left>(); // and the one of each project, for when it is opened again
  $effect(() => { const now = left; untrack(() => { if (project) leftOf.set(project.id, now); }); });
  type Left = typeof left;
  let trashCount = $state(0);
  let trashTurn = 0;

  let saves = $state(0);
  let follow = $state(false);
  const code = new Code({ project: () => project?.id ?? 0, saved: (path, syncError) => { saves++; if (!isDesign(path)) refresh(false, [path]); git.look().catch(() => {}); if (syncError) say(`Saved ${path}, but static asset sync failed: ${syncError}`); }, failed: (e) => fail(e), auto: () => ({ how: chosenSettings.now["files.autoSave"], delay: chosenSettings.now["files.autoSaveDelay"] }) });
  $effect(() => { void chosenSettings.now["files.autoSave"]; untrack(() => code.chose()); });

  // Designs are drawn freely, on a canvas of their own. The app stays below, as it is.
  const draw = new Draw({ code, project: () => project?.id ?? 0 });
  let designs = $state.raw<string[]>([]);
  const unsaved = $derived(code.dirty.filter((t) => t.path !== draw.path || t.state || t.no).length); // a design saves itself, and says so above the canvas
  const inOrder = (l: string[]) => l.map((p) => p.replace(/\.weft$/i, "")).map((p, i) => ({ p, was: l[i] })).sort((a, b) => a.p.localeCompare(b.p, undefined, { numeric: true })).map((x) => x.was);
  $effect(() => {
    void [saves, agents.look, agents.busy];
    const id = project?.id;
    if (!id) return void (designs = []);
    core.call<string[]>("POST", `/live/designs?project=${id}`, {}).then((l) => { if (id === project?.id) designs = inOrder(l); }, () => {});
  });
  $effect(() => { if (draw.path && !code.tabs.some((t) => t.path === draw.path)) untrack(() => draw.close()); }); // the file was closed
  function openDesign(path: string) {
    toCanvas();
    return draw.open(path).then(() => { if (draw.path === path) side = "design"; }, fail);
  }
  /** A design from an agent is on the canvas, and what the agent says of it stays beside it. */
  function showIdea(path: string, board?: string) {
    toCanvas();
    return draw.open(path).then(() => {
      const b = board !== undefined && draw.path === path && draw.boards.find((x) => x.dataset.board === board);
      if (b) draw.fit([b]);
    }, fail);
  }
  /** The person chose an idea: their agent builds it. */
  async function buildIdea(path: string, board: string) {
    if (sendingArtifact || agents.busy) return;
    const id = project?.id;
    sendingArtifact = true;
    try {
      if (code.dirty.some((t) => t.path === path)) await code.save(path); // the agent reads the file
      if (id !== project?.id) return;
      await agents.send({ text: `Build the artboard “${board}” of ${path} into this app, with the app's own framework, components and styles.`, images: [], about: null, marks: [], files: [path] });
      if (id !== project?.id) return;
      openSide("agent");
      if (canvas.artboards.length) { toCanvas(); draw.close(); } // now it is the app that changes
      await tick();
      agentPanel?.toEnd();
    } catch (e) {
      fail(e);
    } finally {
      sendingArtifact = false;
    }
  }
  let beginning = false; // a new design is on its way
  /** A folder with designs and no app that weft can start opens with a design, not with a question about commands. */
  async function backToDesign(id: number) {
    const none = () => id === project?.id && !approved && !plan.length && !proposed && !draw.path && !settings && !beginning;
    if (!none()) return;
    const l = await core.call<string[]>("POST", `/live/designs?project=${id}`, {}).then(inOrder, () => [] as string[]);
    if (!l.length || !none()) return;
    const file = code.shown; // it was in front the last time
    await openDesign(l.includes(code.path) ? code.path : l[0]);
    if (file && code.tabs.length) code.shown = true;
  }
  async function renameDesign(from: string, to: string) {
    const open = draw.path === from;
    try {
      await code.move(from, to);
      saves++;
      if (open) await openDesign(to);
    } catch (e) {
      fail(e);
    }
  }
  /** Starts a design in the open project. Without one, the person chooses its folder first. */
  async function makeDesign() {
    beginning = true;
    try {
      if (!project) await chooseFolder();
      const id = project?.id;
      if (!id) return;
      const all = await core.call<string[]>("POST", `/live/designs?project=${id}`, {});
      let path = "design.weft";
      for (let n = 2; all.some((p) => p.toLowerCase() === path); n++) path = `design-${n}.weft`;
      const r = await core.call<{ changed?: boolean; syncError?: string }>("POST", `/live/file/save?project=${id}`, { path, text: startDesign(path), rev: "" });
      if (r.changed) throw new Error(`${path} is there already.`);
      if (r.syncError) say(`Saved ${path}, but static asset sync failed: ${r.syncError}`);
      saves++;
      left = "canvas";
      await openDesign(path);
      (document.activeElement as HTMLElement | null)?.blur(); // Enter would make one more
      focusFront();
    } catch (e) {
      fail(e);
    } finally {
      beginning = false;
    }
  }
  /** What the message says of the chosen part of a design. */
  function partOf(whole = false) {
    const board = draw.chosen[0]?.closest<HTMLElement>("[data-board]");
    const what = whole ? "" : draw.chosen.filter((x) => x !== board).map((x) => `“${draw.label(x)}” (<${x.localName}>)`).join(", ");
    return `${what ? `${what} on ` : ""}the artboard “${board?.dataset.board ?? ""}” of the design ${draw.path}`;
  }
  let askedPart = { text: "", data: "" }; // what the last question about a design put into the message
  let askingDesign = $state(false);
  async function askOfDesign(text: string, whole = false, more?: string) {
    if (askingDesign || !draw.path) return;
    const path = draw.path;
    const projId = project?.id;
    askingDesign = true;
    try {
      if (code.dirty.some((t) => t.path === path)) await code.save(path); // the agent reads the file
      if (project?.id !== projId || draw.path !== path) return;
      const chosen = [...draw.chosen];
      if (!chosen.length) return;
      const boardEl = chosen[0]?.closest<HTMLElement>("[data-board]") ?? null;
      const list = whole ? (boardEl ? [boardEl] : []) : chosen;
      if (!list.length) return;
      const data = await designPicture(list);
      if (project?.id !== projId || draw.path !== path) return;
      if (chosen.every((el) => el.isConnected)) draw.choose(chosen);
      // Nothing was written about the part that was asked about before, so the new one takes its place.
      if (/: $/.test(askedPart.text) && draft.text.trimEnd().endsWith(askedPart.text.trimEnd())) {
        draft.text = draft.text.trimEnd().slice(0, -askedPart.text.trimEnd().length);
        draft.images = draft.images.filter((p) => p.data !== askedPart.data);
      }
      askedPart = { text, data: data ?? "" };
      const boardName = boardEl?.dataset.board;
      if (data) draft.images.push({ data, mime: "image/png", name: path.split("/").at(-1), page: boardName || undefined });
      if (!draft.files.includes(path)) draft.files.push(path);
      if (more && !draft.more?.includes(more)) {
        draft.more = draft.more ? `${draft.more.trimEnd()}\n\n${more}` : more;
      }
      draft.text = `${draft.text.trim() ? `${draft.text.trimEnd()}\n` : ""}${text}`;
      openSide("agent");
      await tick();
      agentPanel?.focus();
    } finally {
      askingDesign = false;
    }
  }
  async function buildFromDesign() {
    if (askingDesign || !draw.path || !draw.chosen.length) return;
    const spec = draw.spec();
    await askOfDesign(
      `Build ${partOf(true)} as a page of this app, with the app's own framework, components and styles. Use the attached design packet for colours, fonts, sizes, spacing and layout dimensions.`,
      true,
      spec || undefined,
    );
  }
  const askOfPart = () => {
    if (askingDesign || !draw.path || !draw.chosen.length) return;
    return askOfDesign(`In ${partOf()}: `).catch(fail);
  };
  /** A picture of a part of the design, as it is on the canvas. */
  async function designPicture(list: HTMLElement[]) {
    if (!list.length) return null;
    const cam = draw.cam;
    draw.choose([]);
    draw.fit(list);
    bare = true;
    try {
      await frames(3);
      const [b, v] = [draw.around(list), view?.getBoundingClientRect()];
      if (!b || !v) return null;
      const [x, y] = [Math.max(0, b.x), Math.max(0, b.y)];
      return (await core.shell?.capture({ x: v.x + x, y: v.y + y, width: Math.min(v.width, b.x + b.width) - x, height: Math.min(v.height, b.y + b.height) - y })) ?? null;
    } finally {
      bare = false;
      draw.look(cam);
      const alive = list.filter((el) => el.isConnected);
      if (alive.length) draw.choose(alive);
    }
  }
  const drawn = $derived(code.tabs.find((t) => t.path === draw.path));
  let bare = $state(false); // only the design shows, for a picture

  // What is not saved is kept a moment after it was typed, and is there again when the folder is opened.
  const drafts = new Drafts(() => ({ tabs: code.kept, path: code.path, shown: code.shown, draft: $state.snapshot(draft) as Request, thread: agents.open, others }));
  $effect(() => {
    void [code.typed, code.path, code.shown, code.tabs.length, code.dirty.length, JSON.stringify([draft.text, draft.more, draft.about, draft.files]), draft.images.length, draft.marks.map((m) => [m.at, m.source, !!m.image, m.note, m.sketch?.length ?? 0]), others, agents.open];
    untrack(() => drafts.touch());
  });
  let threadsRead: Promise<unknown> = Promise.resolve(); // the threads of the project are being read
  let restored = Promise.resolve();
  async function restore(folder: string, id: number) {
    try {
      const k = await drafts.read(folder);
      if (id !== project?.id) return;
      // One from before weft had marks.
      if (k?.others) others = Object.fromEntries(Object.entries(k.others).map(([id, r]) => [id, { ...blank(), ...r }]));
      if (k?.draft && !typed(draft)) {
        draft = { ...blank(), ...k.draft };
        // It belongs to a thread, so that one is open again.
        const at = k.thread;
        if (at) {
          await threadsRead.catch(() => {});
          if (id !== project?.id) return;
          if (!agents.open && agents.threads.some((t) => t.id === at)) await agents.read(at, true).catch(fail);
        }
      }
      if (k) await code.restore(k.tabs, k.path, k.shown);
    } catch (e) {
      fail(e); // what could not come back stays kept
    }
    if (id === project?.id) drafts.begin(folder);
  }

  let committing = $state(0); // grows when the person goes on to commit
  let picking = $state(false); // a branch
  let asking = $state(false); // for a pull request
  let remoteQuick = $state(false);
  let shownDiff = $state<Shown | null>(null);
  let diffTab = $state<Shown | null>(null); // it stays when something else is in front
  $effect(() => { if (shownDiff) diffTab = shownDiff; });
  // Pages of the web that agents opened. This one is in front.
  let webShown = $state("");
  const webTab = $derived(webs.of(webShown));
  // What an agent does behind the talk, each in a tab while its thread is open.
  let tasks = $state.raw<{ thread: string; id: number }[]>([]);
  let taskShown = $state(0);
  const taskTabs = $derived(tasks.length ? tasks.filter((x) => x.thread === agents.open).flatMap((x) => agents.every.find((e) => e.id === x.id) ?? []) : []);
  const task = $derived(taskTabs.find((e) => e.id === taskShown));
  const taskNames = $derived(Object.fromEntries(taskTabs.map((e) => { const name = nameOfTask(e); return [`task ${e.id}`, [name, e.sub ? "hubot" : "terminal", `Close ${name}`] as [string, string, string]]; })));
  function openTask(e: Entry) {
    if (!tasks.some((x) => x.thread === agents.open && x.id === e.id)) tasks = [...tasks, { thread: agents.open, id: e.id }];
    bring(`task ${e.id}`);
  }
  // Pictures and films from the thread. Those that are no file share one tab.
  let views = $state.raw<{ id: string; view: View }[]>([]);
  let viewShown = $state("");
  const viewing = $derived(views.find((v) => v.id === viewShown));
  const viewNames = $derived(Object.fromEntries(views.map(({ id, view: v }) => [`view ${id}`, [v.name, v.type.startsWith("video/") ? "play" : "file-media", `Close ${v.name}`] as [string, string, string]])));
  const inThis = $derived(project?.id);
  $effect(() => { void inThis; views = []; viewShown = ""; });
  function openView(v: View) {
    const id = v.path ? inProject(v.path) || v.path : "picture";
    views = views.some((x) => x.id === id) ? views.map((x) => (x.id === id ? { id, view: v } : x)) : [...views, { id, view: v }];
    bring(`view ${id}`);
    tick().then(() => document.querySelector<HTMLElement>(".over [data-first]")?.focus());
  }
  const inWeb = $derived(!!webTab && !settings); // the page lies over a toast, so its bottom line says it
  $effect(() => { if (inWeb && toast.text) { const t = setTimeout(() => (toast = { text: "" }), 6000); return () => clearTimeout(t); } });
  $effect(() => { if (shownDiff || reviewing || reading || scheduling || artifactOpen || code.shown) { webShown = viewShown = ""; taskShown = 0; } });
  const facing = $derived<Front>(settings ? "settings" : webTab ? `web ${webTab.id}` : task ? `task ${task.id}` : viewing ? `view ${viewing.id}` : reviewing ? "review" : reading ? "thread" : scheduling ? "schedules" : shownDiff ? "changes" : artifactOpen ? "artifact" : code.shown && code.tabs.length ? "code" : "canvas");
  // A design is on the canvas already. Its text has a tab only while the person looks at that, or has to decide something about it.
  const fileTabs = $derived(code.tabs.filter((t) => t.path !== draw.path || facing === "code" && t.path === code.path || t.asks)); // not for a change from outside: the canvas says that, and must not move under a drag
  const covered = $derived(facing !== "canvas"); // the canvas goes on below, as it is
  const appHidden = $derived(covered || !!draw.path); // behind another tab or an open design
  const otherTabs = $derived<Front[]>([...(diffTab ? ["changes"] as const : []), ...(reviewTab ? ["review"] as const : []), ...(readingTab ? ["thread"] as const : []), ...(scheduleTab ? ["schedules"] as const : []), ...taskTabs.map((e): Front => `task ${e.id}`), ...views.map((v): Front => `view ${v.id}`), ...webs.tabs.map((t): Front => `web ${t.id}`), ...(settingsTab ? ["settings"] as const : [])]);
  function bring(to: Front) {
    if (to !== "canvas") collecting = false;
    if (to === "settings") return openSettings();
    settings = false;
    webShown = to.startsWith("web ") ? to.slice(4) : "";
    taskShown = to.startsWith("task ") ? Number(to.slice(5)) : 0;
    viewShown = to.startsWith("view ") ? to.slice(5) : "";
    if (taskShown || viewShown) return void (artifactOpen = reviewing = reading = scheduling = false, shownDiff = null, code.shown = false);
    artifactOpen = to === "artifact";
    if (artifactOpen) return void (reviewing = reading = scheduling = false, shownDiff = null, code.shown = false);
    reviewing = to === "review";
    if (reviewing) return void (reviewTab = true, reading = scheduling = false, shownDiff = null);
    reading = to === "thread";
    if (reading) return void (readingTab = true, scheduling = false, shownDiff = null);
    scheduling = to === "schedules";
    if (scheduling) return void (scheduleTab = true, shownDiff = null);
    shownDiff = to === "changes" ? diffTab : null;
    if (to !== "changes") code.shown = to === "code";
  }
  const toCanvas = () => bring("canvas");
  function shut(what: Front) {
    if (what === "settings") shutSettings();
    else if (what === "artifact") artifactOpen = false;
    else if (what === "review") reviewing = reviewTab = false;
    else if (what === "thread") reading = readingTab = false;
    else if (what === "schedules") scheduling = scheduleTab = false;
    else if (what === "changes") shownDiff = diffTab = null;
    else if (what.startsWith("task ")) { const id = Number(what.slice(5)); tasks = tasks.filter((x) => x.thread !== agents.open || x.id !== id); if (taskShown === id) taskShown = 0; }
    else if (what.startsWith("view ")) { const id = what.slice(5); views = views.filter((x) => x.id !== id); if (viewShown === id) viewShown = ""; }
    else if (what.startsWith("web ")) webs.close(what.slice(4));
  }
  const git = new Git({
    project: () => project?.id ?? 0,
    // Looking runs what the repository's own settings name, so weft waits until the person trusts the project.
    watch: () => approved || left === "git",
    // Another branch is checked out, here or in a terminal.
    moved: () => { saves++; design.none(); code.check().catch(() => {}); refresh(true); },
    // By another editor, a tool or git. While an agent works, the page waits until it is done.
    changed: (when, files) => { saves++; if (!agents.busy && when > refreshed) refresh(false, files); },
  });
  $effect(() => {
    const shown = left === "git"; // opening it shows how it is now, not how it was some seconds ago
    if (project && (approved || shown)) untrack(() => git.look().catch(shown ? fail : () => {}));
  });
  $effect(() => {
    if (git.thrown === 0 && untrack(() => notice.startsWith("Changes to ") && notice.endsWith(" are discarded."))) clearNotice();
  });
  let notesHigh = $state(0);
  // A message above the canvas pushes it down, and lets it up again.
  let notesWere = 0;
  $effect(() => {
    const by = notesWere - notesHigh;
    notesWere = notesHigh;
    untrack(() => { if (by && settled && !still() && !covered) view?.animate([{ translate: `0 ${by}px` }, { translate: "0 0" }], { duration: TIME, easing: "cubic-bezier(0.2, 0, 0, 1)" }); });
  });
  // The panes around the canvas. The person decides how large they are; the canvas always keeps some room.
  let sizes = $state<core.Layout>({ left: 0, right: 0, bottom: 0, leftShut: false, rightShut: false, rightSet: false, bottomShut: false, threads: false });
  let laid = $state(0); // counts the times that a size was settled
  let wide = $state(innerWidth);
  let high = $state(innerHeight);
  let ready = $state(false);
  const home = $derived(ready && !project && !canvas.artboards.length);
  const usual = $derived({ left: 244, right: 336, bottom: 210 });
  const least = { left: 183, right: 260, bottom: 100 };
  const between = (n: number, a: number, b: number) => Math.max(a, Math.min(Math.max(a, b), n));
  let homeLeft = $state(false); // Home has the whole window, until the person opens a view there
  // With very large text there is no room for both side panes: the one that the person wanted last stays.
  const tight = $derived(wide < 53 + least.left + least.right + 200);
  let wanted = $state<"left" | "right">("right");
  // Who types in a pane keeps it.
  $effect.pre(() => { if (tight) untrack(() => { const at = document.activeElement; if (at?.closest(".right")) wanted = "right"; else if (at?.closest(".weft > aside")) wanted = "left"; }); });
  const leftOut = $derived(project || canvas.artboards.length ? !sizes.leftShut : homeLeft);
  const agentOut = $derived(!sizes.rightShut && (sizes.rightSet || wide * chosenSettings.now["look.textSize"] >= 109_500) && !home);
  const leftShown = $derived(leftOut && !(tight && agentOut && wanted === "right"));
  $effect(() => { if (!home) homeLeft = false; });
  // In a narrow window the pages come first, until the person wants the agent there. Larger text makes no window narrow: it would take the pane away from who types in it.
  const agentShown = $derived(agentOut && !(tight && leftOut && wanted === "left"));
  const terminalShown = $derived(panel && processes.length > 0);
  // The threads stand beside the one that is open, and the right pane grows by them. Without room for that they are a menu.
  const LIST = 236;
  const roomToList = $derived.by(() => {
    const across = wide - 53 - 300 - least.right;
    return across - (leftShown ? between(sizes.left || usual.left, least.left, across) : 0) >= LIST;
  });
  const threadsOut = $derived(sizes.threads && agentShown && roomToList && !!project && !!(agents.list.length || agents.threads.length));
  function showThreads(shown: boolean) {
    if (shown && !(agentShown && roomToList)) return false;
    sizes.threads = shown;
    keepLayout();
    // To what is chosen in it, or back to the button that brings it.
    tick().then(() => cloth?.querySelector<HTMLElement>(shown ? ".column .on .pick, .column .pick" : ".agent > .top > [data-stays]")?.focus({ preventScroll: true }));
    return true;
  }
  const most = $derived.by(() => {
    const across = wide - 53 - 300;
    const down = high - 142 - notesHigh - 120;
    const left = across - (agentShown ? least.right + (threadsOut ? LIST : 0) : 0);
    return { left, bottom: down, right: across - (leftShown ? between(sizes.left || usual.left, least.left, left) : 0) - (threadsOut ? LIST : 0) };
  });
  type Pane = keyof typeof least;
  const size = (p: Pane) => between(sizes[p] || usual[p], least[p], most[p]);
  const rightWide = $derived(size("right") + (threadsOut ? LIST : 0));
  function keepLayout() {
    laid++;
    core.setLayout($state.snapshot(sizes)).catch(fail);
  }
  // The left pane comes out from behind the views, and everything beside it glides along. The threads between the
  // panes are drawn where things come to stand, once they stand there.
  let cloth = $state<HTMLElement>();
  let paneMoves = $state(false);
  // svelte-ignore non_reactive_update: read as a pane comes, not followed
  let settled = false; // nothing glides while weft starts
  $effect(() => { if (ready) setTimeout(() => (settled = true)); });
  let paneTimer = 0;
  $effect.pre(() => {
    void [leftShown, agentShown, terminalShown, threadsOut];
    untrack(() => {
      const main = settled && cloth?.querySelector(":scope > main");
      if (!main) return;
      if (!still()) {
        paneMoves = true;
        clearTimeout(paneTimer);
        paneTimer = window.setTimeout(() => { paneMoves = false; threads.look(); }, TIME + 20);
      }
      const was = main.getBoundingClientRect().left;
      // What the right pane and the terminal push aside glides with them.
      const pushed = new Map([...cloth!.querySelectorAll(":scope > .edge:not(.up), .bar:not(.behind) > .space ~ *, .with > .tools")].map((e) => [e, e.getBoundingClientRect()]));
      const pane = cloth!.querySelector(":scope > .right");
      const edge = pane?.getBoundingClientRect().left ?? 0;
      tick().then(() => {
        // The thread moves over for the list. What stands at the edge of the window stays there.
        if (pane?.isConnected && agentShown && !still()) {
          const now = pane.getBoundingClientRect().left;
          glideFrom(pane, edge);
          for (const el of pane.querySelectorAll(":scope > .tabs > .icon, [data-stays]")) glideFrom(el, el.getBoundingClientRect().left - edge + now);
        }
        const by = was - main.getBoundingClientRect().left;
        if (!by) glideAll(pushed);
        if (!by || !cloth) return;
        glideFrom(cloth.querySelector(":scope > aside"), was - size("left"), { visibility: "visible" });
        glideFrom(cloth.querySelector(":scope > .edge.up"), was - 13);
        glideFrom(main, was);
      });
    });
  });
  function showPane(p: "left" | "right" | "bottom", shown: boolean) {
    if (p === "bottom") { useTerminal(shown); return keepLayout(); }
    if (p === "left" && home) return void (homeLeft = shown);
    if (shown) wanted = p;
    if ((p === "right" ? agentShown : leftShown) === shown) return;
    sizes[`${p}Shut`] = !shown;
    if (p === "right") sizes.rightSet = true;
    keepLayout();
  }
  let openedFor = ""; // the command that opened the pane, until the person uses the pane
  function useTerminal(shown: boolean) {
    panel = shown;
    sizes.bottomShut = !shown;
    openedFor = "";
    untouched = false;
  }
  /** The app runs and its page is there: what the terminal said on the way matters less than the page. */
  function started() {
    if (untouched && !processes.some((p) => !p.own && failed(p)) && wide < 1100) panel = false;
    untouched = false;
  }
  /** Opens a terminal with the person's own shell. */
  async function newTerminal() {
    if (!project || busy) return;
    if (!(await act(core.openShell(project.id)))) return;
    useTerminal(true);
    keepLayout();
    await tick();
    terminals.focus(chosen);
  }
  /** Without anything in it, the pane opens with a new terminal. */
  function toggleTerminal() {
    if (!project) return;
    if (processes.length) {
      showPane("bottom", !panel);
      if (panel) tick().then(() => terminals.focus((processes.find((p) => p.id === chosen) ?? processes[0]).id)); else focusFront();
    }
    else newTerminal();
  }
  // Who has signed in, in the browser, comes back here.
  let signing = "";
  $effect(() => {
    const t = agents.thread;
    if (signing && signing === t?.id && !t.signing && t.status !== "signin" && !t.problem) core.shell?.front();
    signing = t?.signing ? t.id : "";
  });

  // The editor of code loads lazily on opening a file, Code/Review/Settings, or hovering a file row.
  function openLeft(what: Left) {
    left = what;
    showPane("left", true);
  }
  const names = $derived<Record<Left, string>>({ files: "Files", search: "Search", images: "Images", run: "Run", git: "Source Control", trash: "Trash", canvas: home ? "No folder open" : "Pages" });
  /** What each view says while no project is open. */
  const nothing: Record<Left, string> = {
    canvas: "Open a project folder. weft reads how it starts, and your agent helps where it can't tell.",
    files: "Open a project folder to see and edit its files.",
    search: "Open a project folder to search its files and its pages at the same time.",
    images: "Open a project folder to see its images and where they are used.",
    run: "Open a project folder to see what it runs, and to start or stop it.",
    git: "Open a project folder to see its branch and what changed.",
    trash: "Open a project folder to see and restore deleted files.",
  };
  $effect(() => {
    void [project?.id, saves, git.thrown, agents.busy];
    untrack(() => {
      const id = project?.id;
      if (!id) { trashCount = 0; return; }
      const n = ++trashTurn;
      code.past<{ path: string; sum: string }[]>("history/gone", {}).then(
        (l) => { if (project?.id === id && n === trashTurn) trashCount = l.length; },
        () => {},
      );
    });
  });
  /** Like in other editors: the view that is open already shuts. */
  const writing = $derived(!!draft.text.trim());
  $effect(() => { if (writing && checks?.set && project?.id) core.readyChecks(project.id).catch(() => {}); });
  // The project's scripts can be others since it was opened.
  $effect(() => { if (leftShown && left === "run" && project?.id) { const id = project.id; core.findChecks(id).then((c) => { if (project?.id === id) checks = c; }, () => {}); } });
  const rail = (what: Left) => (leftShown && left === what ? showPane("left", false) : openLeft(what));

  /** Asks every page on the canvas the same thing. */
  async function everyPage<T>(what: string, ...args: unknown[]) {
    const all = await Promise.all(canvas.frames.map(async (f) => ({ frame: f.name, path: f.path, value: (await core.shell?.ask(f.name, what, ...args)) as T | null })));
    return all.filter((x) => x.value) as { frame: string; path: string; value: T }[];
  }
  /** weft wrote into files that may be open, or on a page. */
  // Changes that a crash cut off.
  let cuts = $state.raw<Cut[]>([]);
  $effect(() => {
    const id = project?.id;
    void launch;
    cuts = [];
    if (id) core.call<Cut[]>("POST", `/live/history/cut?project=${id}`, {}).then((l) => { if (id === project?.id) cuts = l; }, fail);
  });
  // Old versions go only when a project opens, never while someone types a number into the settings, and never if those can't be read.
  $effect(() => {
    const id = project?.id;
    if (id) untrack(() => chosenSettings.load().then(() => {
      if (id === project?.id && chosenSettings.path && !chosenSettings.broken && !chosenSettings.troubles.length) return core.call("POST", `/live/history/trim?project=${id}`, { most: chosenSettings.now["files.versions"] });
    })).catch(() => {}); // the next time
  });
  async function settle(c: Cut, finish: boolean) {
    try {
      await core.call("POST", `/live/history/settle?project=${project!.id}`, { id: c.id, finish });
      cuts = cuts.filter((x) => x !== c);
      say(finish ? "The change is finished." : "The change is taken back.", true);
      wrote();
    } catch (e) {
      fail(e);
    }
  }
  const wrote = () => { saves++; code.check().catch(() => {}); refresh(true); git.look().catch(() => {}); };
  const search = new Search({
    project: () => project?.id ?? 0,
    pages: async (q) => (await everyPage<Pick<OnPage, "count" | "hits">>("find", q.text, { case: q.case, word: q.word })).filter((x) => x.value.count).map(({ frame, path, value }) => ({ frame, path, ...value })),
    unsaved: () => code.dirty.map((t) => t.path),
    wrote,
  });
  let searches = $state(0);
  // What is found on the pages is old once one of them loads again, and until it has built itself.
  let built = $state(0);
  const since: Record<string, number> = {};
  function openSearch() {
    if (!project && !home) return;
    openLeft("search");
    searches++;
  }
  async function showOnPage(frame: string, id: number) {
    const a = place(frame);
    if (!a) return;
    draw.close();
    toCanvas();
    await show(a);
    await core.shell?.ask(frame, "show", id);
    await pick(frame, id);
  }
  async function askAboutFile(path: string) {
    if (!draft.files.includes(path)) draft.files.push(path);
    openSide("agent");
    await tick();
    agentPanel?.focus();
  }
  function openReview() {
    bring("review");
  }
  function openChanged(path: string, line = 0) {
    const p = git.inside(path);
    if (p) openFile(p, line);
    else say(`${path} is in the same repository, but outside of this project, so weft does not open it.`);
  }
  /** Asks the agent about files with conflicts. The person sends it. */
  async function askToSolve(files: string[]) {
    draft.text = `${draft.text.trim() ? `${draft.text.trimEnd()}\n` : ""}Solve the conflicts that git marked in ${files.join(", ")}. Keep what both sides wanted. Don't commit; I look at it first.`;
    openSide("agent");
    await tick();
    agentPanel?.focus();
  }
  /** Opens a file of the project. Agents name files with their whole path. */
  function openFile(path: string, line = 0) {
    const p = inProject(path);
    if (!p) return void say(`${path} is not in this project, so weft does not open it.`);
    // A conflict is solved in the text. The canvas can't show it.
    if (!isDesign(p) || git.kinds.get(p) === "conflict") return void code.open(p, line).then(() => bring("code"), fail);
    openDesign(p).then(() => (line ? code.open(p, line).then(() => bring("code")) : undefined)).catch(fail);
  }
  const canReveal = $derived(!!(project?.folder && (core.shell as (core.WeftShell & { revealPath?: (root: string, rel: string) => Promise<boolean> }) | undefined)?.revealPath));
  function revealPath(path: string) {
    const root = project?.folder;
    const sh = core.shell as (core.WeftShell & { revealPath?: (root: string, rel: string) => Promise<boolean> }) | undefined;
    if (root && sh?.revealPath) void sh.revealPath(root, path).catch(fail);
  }
  function inProject(path: string) {
    const [p, folder] = [path, project?.folder ?? ""].map((x) => x.replaceAll("\\", "/"));
    if (p.startsWith(`${folder}/`)) {
      const rel = p.slice(folder.length + 1);
      return rel.split("/").includes("..") ? "" : rel;
    }
    return /^(\/|[a-z]:)/i.test(p) || p.split("/").includes("..") ? "" : p.replace(/^\.\//, "");
  }
  setContext("file", openFile);
  setContext("view", openView);
  /** Where the agent's file is on this computer. */
  function reveal(v: View) {
    const p = (/^(\/|[a-z]:)/i.test(v.path!) ? v.path! : `${project!.folder}/${v.path}`).replaceAll("\\", "/");
    const cut = p.lastIndexOf("/");
    return (core.shell as core.WeftShell & { revealPath: (root: string, rel: string) => Promise<boolean> }).revealPath(p.slice(0, cut) || "/", p.slice(cut + 1)).then((ok) => { if (!ok) say(`${v.file} is not there anymore.`); }, fail);
  }
  const canShow = $derived(canReveal ? { icon: "folder", label: "Show in folder", run: reveal } : undefined);
  setContext("reveal", () => canShow);
  setContext("artifact", () => bring("artifact"));
  // While the person follows the agent, the file it works on is in front.
  // It goes by the news and not by whether the agent is busy: a quick turn can be over before the page draws.
  let agentWrote = 0;
  let wroteLast = $state.raw<string[]>([]); // the files that it wrote, as far as the last word tells
  $effect(() => { const t = agents.news?.entry.tool; if (t?.diffs?.length && t.status !== "rejected") untrack(() => { agentWrote = Date.now(); wroteLast = t.diffs!.map((d) => d.path); shine.wrote(given[agents.news!.thread]); }); });
  let followed = { thread: "", id: 0, key: "" };
  $effect(() => {
    const news = agents.news;
    if (!untrack(() => follow) || !news || news.entry.tool!.status === "rejected") return;
    const { thread, entry: e } = news;
    if (thread === followed.thread && e.id < followed.id) return; // an old one that changed, such as by an undo
    const d = e.tool!.diffs?.at(-1);
    const f = d ? { path: d.path, line: d.hunks[0] ? d.hunks[0].newLine + Math.max(0, d.hunks[0].lines.findIndex((l) => l.op.trim())) : 0 } : e.tool!.files?.at(-1);
    if (!f) return;
    const key = `${f.path} ${f.line} ${e.tool!.status}`;
    if (thread === followed.thread && e.id === followed.id && key === followed.key) return;
    followed = { thread, id: e.id, key };
    const p = inProject(f.path);
    // A design shows on the canvas, not as code, and the agent's pane stays beside it.
    if (p) code.check().catch(() => {}).then(() => (isDesign(p) ? draw.open(p).then(toCanvas, fail) : openFile(f.path, f.line)));
  });
  // Closing the project ends what runs in it. Where that is more than its app, the person is asked.
  let leaving = $state.raw<((go: boolean) => void) | null>(null);
  let askingSure = $state.raw<{ label: string; body: string; cancel: string; ok: string; answer: (go: boolean) => void } | null>(null);
  function askSure(label: string, body: string, cancel: string, ok: string) {
    askingSure?.answer(false);
    return new Promise<boolean>((resolve) => {
      askingSure = {
        label,
        body,
        cancel,
        ok,
        answer: (go) => { askingSure = null; resolve(go); },
      };
    });
  }
  async function mayStop() {
    keepCanvas();
    const works = agents.threads.some((t) => ["working", "asking", "starting", "signin"].includes(t.status) || !!t.signing) || processes.some((p) => p.own && p.status !== "ended");
    if (!project || !works) return true;
    leaving?.(false);
    const go = await new Promise<boolean>((ok) => (leaving = ok));
    leaving = null;
    return go;
  }
  /** Unsaved text stays kept when the project closes. Only if that did not work, weft asks. */
  async function mayLeave(to = "Open the other project") {
    if (drafts.now() || !code.dirty.length) return true;
    const files = code.dirty.map((t) => t.path).join(", ");
    const many = code.dirty.length !== 1;
    return askSure(
      "Unsaved changes",
      `${files} ${many ? "have" : "has"} changes that are not saved and could not be kept. ${to} without saving them?`,
      "Stay",
      to,
    );
  }
  const openProject = async (folder: string) => {
    if (leaving || askingSure) return false;
    if (!(folder === project?.folder || await mayStop()) || !(await mayLeave())) return false;
    const open = (sure = false): Promise<core.State | null> => core.openProject(folder, sure).catch(async (e) => {
      if (sure || !(e as { sure?: boolean }).sure) throw e;
      const go = await askSure(
        "Open this folder?",
        `${(e as Error).message}\n\nOpen ${folder} all the same?`,
        "Cancel",
        "Open anyway",
      );
      if (!go) return null;
      return open(true);
    });
    problem = "";
    busy = true;
    try {
      const next = await open();
      if (!next) return false;
      take(next);
      return moved(true);
    } catch (e) {
      fail(e);
      return false;
    } finally {
      busy = false;
    }
  };
  /** What was typed or said in the other place is not about this one. */
  function moved<T>(ok: T) { if (ok) { address = ""; adding = null; } return ok; }

  const goHome = async () => {
    if (!home && !leaving && !askingSure && await mayStop() && await mayLeave("Close the project")) {
      if (moved(await act(core.closeProject()))) {
        clearProjectState();
        bring("canvas");
      }
    }
  };
  /** From the home screen: opens the project, and gives the agent what the person wrote. */
  async function startWith(folder: string, text: string) {
    folder ||= (await core.shell?.chooseFolder()) ?? "";
    if (!folder || !(await openProject(folder)) || !text.trim()) return;
    await restored;
    const other = draft.text; // from the last time, not sent
    if (!other) draft = { text, images: [], about: null, marks: [], files: [] };
    openSide("agent");
    await tick();
    if (!agents.agent) {
      if (other) draft.text = `${other}\n${text}`;
      say(agents.list.length ? "Choose an agent. What you wrote waits for it." : "Add an agent. What you wrote waits for it.");
      if (!agents.list.length) openSettings("agents");
      return;
    }
    let id = agents.open;
    if (!id) {
      id = await agents.start(agents.agent.id).catch((e) => { fail(e); return ""; });
      if (!id) return;
    }
    for (let i = 0; i < 200 && agents.open === id && agents.thread?.status === "starting"; i++) {
      await new Promise((r) => setTimeout(r, 50));
    }
    await tick();
    if (agents.open !== id) return;
    if (agents.thread?.status === "starting" || agentPanel?.needsModel()) {
      if (other) draft.text = `${other}\n${text}`;
      agentPanel?.promptModel();
      return;
    }
    try {
      await agents.send({ text, images: [], about: null, marks: [], files: [] }, false);
      if (draft.text === text) draft.text = "";
    } catch (e) {
      fail(e);
    }
  }
  let about = $state.raw<core.About[]>([]);
  $effect(() => { if (home) core.home().then((a) => (about = a), fail); });

  /** What the project runs, without a sign-in or git. */
  const failed = (p: core.Running) => p.status === "ended" && (p.code > 0 || !!p.problem);
  let newer = $state(""); // a version of weft
  const tell = (title: string, body: string, thread = "") => { if (chosenSettings.now["notifications.enabled"]) core.shell?.notify({ title, body, thread }); };
  // While weft is not in front, the person hears when something needs them.
  const turnShots = new TurnShots();
  let turnShotSeq = 0;
  const turnShotTimers = new Map<string, number>();
  const turnShotSeqByThread = new Map<string, number>();
  let sendingDiff = $state(false);
  let wasWorking: Record<string, boolean> = {};
  const began: Record<string, number> = {}; // when each thread's turn did

  $effect(() => {
    const p = turnShots.pair;
    if (p && !canvas.artboards.some((a) => a.id === p.artboard)) {
      untrack(() => turnShots.clearPair());
    }
  });

  /** Captures a live frame headlessly so turn snapshots never disturb the canvas zoom or scroll. */
  async function turnPic(name: string): Promise<string | null> {
    if (!name || !core.shell?.capturePage) return null;
    const f = canvas.frames.find((x) => x.name === name);
    const r = await core.shell.capturePage({ name, ...(f?.address ? { url: f.address } : {}) }).catch(() => null);
    return r?.is ?? null;
  }

  async function sendRegression() {
    if (sendingDiff) return;
    const pair = turnShots.pair;
    if (!pair || turnShots.diffChanged === 0) return;
    sendingDiff = true;
    try {
      const d = await turnShots.diffPicture();
      if (!d || turnShots.pair !== pair) return;
      if (d.changed === 0) {
        say("No visual change detected.", true);
        return;
      }
      const box = d.box ? ` around (${d.box.x},${d.box.y} ${d.box.width}x${d.box.height}px)` : "";
      const msg = `On ${pair.path}, the last turn changed ${d.changed.toLocaleString()} pixels${box} (highlighted in red in the attached diff image). Please inspect and fix the visual regression while keeping the requested change.`;
      draft.images.push({ data: d.data, mime: "image/png", name: `diff-${pair.path.replace(/[^a-z0-9]+/gi, "-").replace(/^-|-$/g, "") || "page"}.png`, page: pair.path });
      draft.text = `${draft.text.trim() ? `${draft.text.trimEnd()}\n` : ""}${msg}`;
      openSide("agent");
      await tick();
      agentPanel?.focus();
    } finally {
      sendingDiff = false;
    }
  }

  let before: Record<string, string> = {};
  let turns: Record<string, number> = {};
  const heard: Record<string, number> = {}; // of each thread, the turns that the person knows are done
  $effect(() => {
    const ended = agents.threads.filter((t) => t.turns > (turns[t.id] ?? Infinity));
    // It is done once weft has looked at it too, and the agent has repaired what it could.
    const done = agents.threads.filter((t) => t.status === "idle" && t.turns > (heard[t.id] ?? Infinity));
    for (const t of agents.threads) if (t.status === "idle" || !(t.id in heard)) heard[t.id] = t.turns;
    turns = Object.fromEntries(agents.threads.map((t) => [t.id, t.turns]));
    const nextWorking: Record<string, boolean> = {};
    const projId = project?.id ?? 0;
    for (const t of agents.threads) {
      const activeWork = t.status === "working";
      nextWorking[t.id] = activeWork;
      if (activeWork && !wasWorking[t.id]) {
        began[t.id] = Date.now();
        const oldTimer = turnShotTimers.get(t.id);
        if (oldTimer !== undefined) {
          clearTimeout(oldTimer);
          turnShotTimers.delete(t.id);
        }
        const snapFrame = untrack(() => front);
        const snapPath = untrack(() => shown(snapFrame));
        const artboard = untrack(() => canvas.frames.find((f) => f.name === snapFrame)?.artboard); // it stays when the page loads again
        if (projId && artboard !== undefined && !untrack(() => draw.path)) {
          const seq = ++turnShotSeq;
          turnShotSeqByThread.set(t.id, seq);
          turnShots.discard(t.id);
          turnPic(snapFrame).then((data) => {
            if (!data || project?.id !== projId || turnShotSeqByThread.get(t.id) !== seq) return;
            const frameNow = canvas.frames.find((f) => f.artboard === artboard);
            if (!frameNow || frameNow.path !== snapPath) return;
            turnShots.begin(t.id, projId, artboard, snapPath, seq, data);
          });
        }
      }
    }
    wasWorking = nextWorking;
    if (ended.length) {
      for (const t of ended) {
        const oldTimer = turnShotTimers.get(t.id);
        if (oldTimer !== undefined) {
          clearTimeout(oldTimer);
          turnShotTimers.delete(t.id);
        }
        const pending = turnShots.pending(t.id);
        if (!pending || pending.projectId !== projId) {
          turnShots.discard(t.id);
          continue;
        }
        const timer = window.setTimeout(() => {
          turnShotTimers.delete(t.id);
          if (project?.id !== projId || turnShotSeqByThread.get(t.id) !== pending.seq) {
            turnShots.discard(t.id, pending.seq);
            return;
          }
          const frameNow = canvas.frames.find((f) => f.artboard === pending.artboard);
          if (!frameNow || frameNow.path !== pending.path || draw.path) {
            turnShots.discard(t.id, pending.seq);
            return;
          }
          turnPic(frameNow.name).then((data) => {
            if (project?.id !== projId || turnShotSeqByThread.get(t.id) !== pending.seq) return;
            const stillFrame = canvas.frames.find((f) => f.artboard === pending.artboard);
            if (!stillFrame || stillFrame.path !== pending.path || !data) {
              turnShots.discard(t.id, pending.seq);
              return;
            }
            turnShots.finish(t.id, projId, pending.seq, data);
          });
        }, 350);
        turnShotTimers.set(t.id, timer);
      }
    }
    if (ended.some((t) => t.files.length)) untrack(() => { agentWrote = Date.now(); wroteLast = ended.flatMap((t) => t.files.map((f) => f.path)); refresh(false, wroteLast, Math.min(...ended.map((t) => began[t.id] ?? Infinity))); for (const t of ended) if (t.files.length) shine.wrote(given[t.id]); });
    for (const t of done) tell(`${agents.list.find((a) => a.id === t.agent)?.name ?? "Your agent"} ${t.goal ? "stopped before the goal was reached" : "is done"}${t.failing?.length && !t.goal ? `, but ${t.failing.join(" and ")} failed` : ""}`, t.title || "New thread", t.id);
    const now: Record<string, string> = {};
    for (const t of agents.threads) {
      const uses = `uses ${t.id}`;
      now[uses] = `${t.uses ?? 0}`;
      if (t.uses && uses in before && before[uses] !== now[uses]) tell(`${agents.list.find((a) => a.id === t.agent)?.name ?? "Your agent"} used weft ${t.uses} times`, "Look whether it goes round in circles.", t.id);
      const was = before[t.id];
      now[t.id] = t.status;
      if (!was || was === t.status) continue;
      const name = agents.list.find((a) => a.id === t.agent)?.name ?? "Your agent";
      const about = t.title || "New thread";
      if (t.status === "asking") tell(`${name} asks you something`, about, t.id);
      else if (t.status === "signin") tell(`${name} needs you to sign in`, about, t.id);
      else if (t.status === "broken") tell(`${name} stopped`, t.problem || about, t.id);
    }
    for (const p of processes) {
      const key = `process ${p.id}`;
      now[key] = failed(p) ? "failed" : p.status;
      if (now[key] === "failed" && before[key] && before[key] !== "failed") tell(`${p.name} stopped with an error`, project?.name ?? "");
    }
    before = now;
  });
  const own = $derived(processes.filter((p) => !p.own && !p.id.startsWith("x")));
  const app = $derived(canvas.origin.replace(/^https?:\/\//, ""));
  const recent = $derived(projects.filter((p) => p.id !== project?.id).slice(0, 8));

  let link: ReturnType<typeof core.listen> | undefined;
  const terminals = new Terminals((id, text) => link?.input(id, text), (id, cols, rows) => link?.size(id, cols, rows));
  $effect(() => terminals.set(chosenSettings.now));
  $effect(() => {
    const accent = chosenSettings.now["look.accentColor"];
    const look = document.documentElement.style;
    const own = accent !== usualSettings["look.accentColor"];
    look.setProperty("--blue", own ? accent : "");
    look.setProperty("--blue-hover", own ? `color-mix(in srgb, ${accent} 88%, black)` : "");
    look.setProperty("--sel", own ? `color-mix(in srgb, ${accent} 30%, var(--bg))` : "");
    look.setProperty("--on", own ? onColour(accent) : "");
    look.setProperty("--focus", own ? `color-mix(in srgb, ${accent} 60%, white)` : "");
    look.setProperty("--canvas", chosenSettings.now["canvas.background"]);
  });
  /** The wheel alone moves the canvas or zooms, as the person likes it. */
  const wheelZooms = (e: { ctrlKey: boolean; metaKey: boolean; shiftKey: boolean; deltaX: number }) => e.ctrlKey || e.metaKey || chosenSettings.now["canvas.wheel"] === "zoom" && !e.shiftKey && !e.deltaX;

  onMount(() => {
    core.shell?.web("end").catch(() => {}); // from before the window was loaded again
    core.shell?.onPage(fromPage);
    addEventListener("keydown", (e) => { // Sending is the end of writing.
      if (e.isTrusted) typedAt = e.key === "Enter" && !e.shiftKey && (e.target as Element).closest?.(".composer") ? 0 : Date.now();
    }, { capture: true });
    link = core.listen({ state: take, clear: (id) => terminals.clear(id), output: (id, data, read) => terminals.write(id, data, read), told: (type, value) => agents.told(type, value), errand: (id, value, asks) => hands.run(id, { ...(value as Errand), asks }), leave: (id) => hands.leave(id), again: () => { comeBack().catch(fail); } });
    agents.onvariation = (set, variant) => {
      for (const f of canvas.frames) void core.shell?.hands("variation", f.name, { set, variant }).catch(() => {});
      stills.all(); // no old picture in place of a page
    };
    const again = () => chosenSettings.load().catch(fail); // another editor can have changed them
    addEventListener("focus", again);
    core.shell?.onComment(() => { if (draw.path) say("Comment is for the pages of the app. In a design, choose a part and press Ask agent."); else setWay("comment"); });
    chosenSettings.load().then(async () => { if (chosenSettings.broken) say("settings.json has a mistake, so weft starts with its own settings. The Settings tab shows where."); if (!chosenSettings.broken && chosenSettings.now["updates.checkAtStart"]) newer = (await core.shell?.newer()) ?? ""; }).catch(fail);
    core.shell?.onCalled((thread) => {
      if (!thread) return void openLeft("run");
      openSide("agent");
      if (agents.threads.some((t) => t.id === thread)) agents.read(thread).catch(fail);
    });
    core.shell?.onSearch(openSearch);
    core.shell?.onExport(() => { openExport().catch(fail); });
    core.shell?.onMenu((what) => {
      if (what === "commands") calling = !calling;
      else if (what === "part-next" || what === "part-before") toPart(what === "part-next" ? 1 : -1);
      else if (what === "larger" || what === "smaller" || what === "usual") textSize({ larger: 1, smaller: -1, usual: 0 }[what]);
      else if (what === "write") writeToAgent();
      else if (what === "details") details();
      else if (what === "open") chooseFolder().catch(fail);
      else if (what === "goto") goTo();
      else if (what === "settings") settingsByKeys();
      else if (what === "keys") openSettings("keys");
      else if (what === "home") goHome().catch(fail);
      else if (what === "ending") { keepCanvas(); drafts.now(); }
      else if (what === "save" || what === "save-all") save(what === "save-all");
      else if (what === "close-file") closeFile();
      else if (what === "woke") {
        code.check().catch(() => {});
        git.look().catch(() => {});
        agents.show(project?.id ?? 0).catch(fail);
      }
      else if (draw.path && /^(zoom|pages?)$/.test(what)) { if (what === "zoom") draw.zoom(1 / draw.cam.z, view.clientWidth / 2, view.clientHeight / 2); else draw.fit(what === "page" && draw.chosen.length ? draw.chosen : undefined); }
      else if (what === "zoom") zooms[0][2]();
      else if (what === "page") zooms[1][2]();
      else if (what === "pages") zooms[2][2]();
      else if (what === "left") showPane("left", !leftShown);
      else if (what === "right") { if (!home) showPane("right", !agentShown); }
      else if (what === "terminal") newTerminal();
      else toggleTerminal();
    });
    core.shell?.onOpenFolder?.((folder) => { if (folder) openProject(folder).catch(fail); });
    core.getLayout().then((l) => { sizes = l; laid++; if (l.bottomShut) panel = false; }, fail);
    agents.load().catch(fail);
    core.getState().then((s) => {
      take(s);
      core.shell?.takeLaunchFolder?.().then((folder) => { if (folder) openProject(folder).catch(fail); }).catch(fail);
    }, fail);
  });

  let waits: string[] = []; // files that have to be saved before the thing that failed
  // What went wrong because the core stopped, or the new one did not have the project yet. weft says that it started again
  // instead, as this is not true any more and would hide it.
  let unanswered = "";
  let newCore = 0; // since when the new one has the project
  function fail(e: unknown) {
    const asked = (e as { asked?: number })?.asked;
    if (asked !== undefined && asked < newCore) return; // on Windows it can take seconds until a question fails
    if (asked !== undefined) unanswered = (e as Error).message;
    waits = (e as { unsaved?: string[] })?.unsaved ?? [];
    setProblem(e instanceof Error ? e.message : String(e));
  }

  $effect(() => {
    const dirty = code.dirty.map((t) => t.path);
    untrack(() => {
      if (!waits.length || waits.some((p) => dirty.includes(p))) return;
      waits = [];
      problem = "";
    });
  });

  function save(all = false) {
    if (room.gone) return; // the bar says it
    for (const t of all ? [...code.dirty] : code.tab ? [code.tab] : []) code.save(t.path).catch(fail);
  }
  const closeFile = () => { if (facing === "code") code.close(code.path); else shut(facing); focusFront(); };
  /** The keyboard goes to the tab in front, if what had it is gone. */
  async function focusFront(anyway = false) {
    await tick();
    if (anyway || document.activeElement === document.body) document.querySelector<HTMLElement>('main .files [aria-selected="true"]')?.focus();
  }
  function settingsByKeys() {
    openSettings();
    tick().then(() => document.querySelector<HTMLElement>(".settings input[type=search]")?.focus());
  }
  function writeToAgent() {
    if (!project || home) return;
    openSide("agent");
    tick().then(() => agentPanel?.focus());
  }
  const textSizes = [80, 90, 100, 110, 125, 150, 175, 200];
  let sizeSoon = 0; // while it is being saved: the keys can be pressed quickly
  function textSize(by: number) {
    const now = sizeSoon || chosenSettings.now["look.textSize"];
    const to = by > 0 ? textSizes.find((n) => n > now) : by < 0 ? textSizes.findLast((n) => n < now) : 100;
    if (!to || to === now) return;
    sizeSoon = to;
    chosenSettings.set("look.textSize", to === 100 ? undefined : to).then(() => say(`Text size: ${to}%`, true), fail).finally(() => { if (sizeSoon === to) sizeSoon = 0; });
  }
  $effect(() => { core.shell?.textSize(chosenSettings.now["look.textSize"]); });
  /** The parts of the window, for who goes through it with the keys, and what has the keyboard first in each. */
  function toPart(by: number) {
    const parts: [string, string][] = [
      [".weft > nav, .weft > aside", '[aria-current], [aria-selected="true"], input, button, [tabindex="0"]'],
      ["main", covered ? '.web input, .settings input[type=search], .monaco-editor textarea, .monaco-editor [role=textbox], .over button, .over a, .over [tabindex="0"], .tab.on .name' : draw.path ? '.design button:not([tabindex="-1"]), .tab.on .name, [role=tab]' : '.start textarea, .empty button, .tab.on .name, .tab .name, [role=tab]'],
      ['section[aria-label="Terminal"]', ".term textarea, button"],
      [".right", ".part:not(.away) textarea, .part:not(.away) :is(input, button)"],
    ];
    const boxes = parts.map(([where]) => [...document.querySelectorAll<HTMLElement>(where)]);
    const at = Math.max(boxes[2].some((b) => b.contains(document.activeElement)) ? 2 : boxes.findIndex((b) => b.some((x) => x.contains(document.activeElement))), by > 0 ? -1 : 0);
    for (let i = 1; i <= parts.length; i++) {
      const n = (at + by * i + parts.length * 2) % parts.length;
      // In the order of the list, not of the page.
      for (const what of parts[n][1].split(/, (?![^(]*\))/)) for (const box of [...boxes[n]].reverse()) {
        const to = [...box.querySelectorAll<HTMLElement>(what)].find((e) => !e.matches(":disabled") && !e.closest("[inert]") && (n !== 1 || !e.closest('section[aria-label="Terminal"]')) && e.checkVisibility());
        if (to) return to.focus();
      }
    }
  }
  /** From the name of a page, left and right go to its buttons. */
  function beside(e: KeyboardEvent & { currentTarget: HTMLElement }) {
    const step = { ArrowRight: 1, ArrowLeft: -1 }[e.key];
    if (!step || e.altKey || e.ctrlKey || e.metaKey) return;
    const all = [...e.currentTarget.querySelectorAll<HTMLElement>("button")].filter((b) => b.checkVisibility());
    if (!all.length) return;
    all[(all.indexOf(document.activeElement as HTMLElement) + step + all.length) % all.length]?.focus();
    e.preventDefault();
  }

  /** Shows what the core says. */
  /** The connection to the core is there again. If that is a new one, it gets the project; the window kept the rest. */
  async function comeBack() {
    const s = await core.getState();
    const other = s.launch !== launch;
    take(other && project && !s.project ? await core.openProject(project.folder) : s);
    if (other) {
      newCore = performance.now();
      if (problem === unanswered) problem = "";
    }
    if (other && !s.mended) say("A part of weft stopped, so weft started it again. Your files are whole, and what you did not save is still here.");
    await agents.show(project?.id ?? 0);
    code.check().catch(() => {});
    git.look().catch(() => {});
  }

  function take(s: core.State) {
    if (s.launch !== launch) {
      if (launch && project && !s.project) return; // comeBack opens the project there first
      rev = listed = 0;
      launch = s.launch;
      mended = s.mended;
    }
    // Only answers have the list, and the socket can be faster than the first one.
    if (s.projects && s.rev > listed) {
      listed = s.rev;
      projects = s.projects;
    }
    if (s.rev < rev) return;
    rev = s.rev;
    ready = true;
    const wasUp = processes.some((p) => p.address === canvas.origin);
    const other = s.project?.id !== project?.id;
    if (!other && s.app !== canvas.origin) keepCanvas();
    if (project?.id !== s.project?.id) search.done = "";
    project = s.project;
    if (other) {
      leaving?.(false);
      askingSure?.answer(false);
      clearProjectState();
      kept = s.canvas ?? null;
      keptText = "";
      fixing = null;
      seeking = null;
      proposedChecks = [];
      chosenChecks = null;
      wish = null;
      untouched = true;
      chosen = "";
      proposed = null;
      shut("review");
      shut("changes");
      shut("thread");
      shut("schedules");
      shut("artifact");
      artifactDecisions = {};
      scheduleDraft = null;
      exporting = null;
      choosing = moving = commenting = collecting = false;
      mark = null;
      design.forget();
      side = "agent";
      left = (project && leftOf.get(project.id)) || "canvas";
      follow = false;
      git.clear();
      picking = asking = editing = going = calling = false;
      webs.end();
      drafts.end();
      draw.close();
      code.clear();
      draft = blank();
      others = {};
      threadsRead = agents.show(project?.id ?? 0).catch(fail);
      if (project) { const id = project.id; restored = restore(project.folder, id).then(() => backToDesign(id)); }
    }
    // An agent that signs in through a terminal shows it by itself.
    s.processes = s.processes.filter((p) => !p.quiet);
    const extra = s.processes.find((p) => (p.own || p.id.startsWith("x")) && !processes.some((x) => x.id === p.id));
    // What opened the pane by itself is gone, and weft says elsewhere how it went.
    if (openedFor && !s.processes.some((p) => p.id === openedFor)) { panel = false; openedFor = ""; }
    if (extra && !extra.own && !terminalShown) openedFor = extra.id;
    if (extra?.by && writes()) panel = true; // the person writes, maybe in another terminal
    else if (extra) {
      chosen = extra.id;
      panel = true;
      if (extra.name.startsWith("Sign in to ")) tick().then(() => terminals.focus(extra.id)); // a code can be pasted at once
    }
    if (s.approved && !approved) { proposed = null; editing = false; }
    plan = s.plan;
    changedScripts = s.changedScripts ?? [];
    checks = s.checks;
    if (s.project?.id === project?.id) tellLate(s.schedules ?? []);
    schedules = s.schedules ?? [];
    approved = s.approved;
    sources = s.sources ?? {};
    // The terminal in front was closed: the one next to it comes, and not the first of the list.
    const place = processes.findIndex((p) => p.id === chosen);
    if (place > 0 && !s.processes.some((p) => p.id === chosen)) chosen = s.processes[Math.min(place, s.processes.length) - 1]?.id ?? "";
    processes = s.processes;
    // With a project its pages go at once, also if the app is still on its way to a stop.
    if (s.app === canvas.origin && !(other && !project)) {
      // The app started again at the same address: its pages are of before.
      if (s.app && !wasUp && processes.some((p) => p.address === s.app)) for (const a of [...canvas.artboards]) loadAgain(a);
      // Another branch can have other pages.
      if (s.app && s.project && !isOther(s) && JSON.stringify(s.routes) !== JSON.stringify(canvas.routes)) {
        canvas.routes = s.routes;
        if (model.addRoutes(canvas)) overview();
      }
      return;
    }
    design.none();
    design.frame = "";
    design.layers = [];
    asked = null;
    byHand = false;
    if (!s.app || !s.project || isOther(s)) {
      canvas = model.emptyCanvas(s.app);
      active = 0;
      return;
    }
    papers = { ...kept?.papers };
    onShow = new Set();
    canvas = model.canvasOf(s.app, s.routes, kept);
    active = (canvas.artboards.find((a) => a.path === kept?.active) ?? canvas.artboards[0])?.id ?? 0;
    const was = kept?.cam;
    // Only if a page is in sight there.
    const seen = (c: model.Camera) => canvas.artboards.some((a) => a.x * c.z + c.x < viewWide - 40 && (a.x + model.WIDTH) * c.z + c.x > 40 && a.y * c.z + c.y < viewHigh - 40 && (a.y + model.HEIGHT) * c.z + c.y > 40);
    if (was && [was.x, was.y, was.z].every(Number.isFinite) && was.z > 0 && seen(was)) {
      cam = { x: was.x, y: was.y, z: was.z };
      byHand = true;
    } else overview();
  }
  /** Another app than the one that weft started for the project. */
  const isOther = (s: core.State) => { const own = s.processes.find((p) => p.pages && p.address)?.address; return !!own && s.app !== own; };

  // Until the person moves the canvas, it fits the room that the panels leave.
  $effect(() => {
    void [viewWide, viewHigh, laid];
    if (untrack(() => canvas.artboards.length && !taking)) untrack(roomChanged);
  });
  // A page that weft put in the middle stays there, whole, until the person moves the canvas or aims at something on it.
  let middle: { id: number; z: number; cam: model.Camera } | null = null;
  function roomChanged() {
    if (covered) return; // without its bar the canvas has more room, and nobody sees it. It gets its bar back when it comes
    const a = middle && canvas.artboards.find((x) => x.id === middle!.id);
    if (!a || commenting || choosing || altHeld || middle!.cam.x !== cam.x || middle!.cam.y !== cam.y || middle!.cam.z !== cam.z) return overview();
    if (view.clientWidth && view.clientHeight) inMiddle(a, middle!.z);
  }

  // Who aims at a place needs a canvas that holds still, also when a page arrives late.
  $effect(() => { if (commenting || choosing || altHeld) byHand = true; });

  async function overview() {
    await tick();
    if (byHand) return;
    const next = model.start(canvas.artboards, view.clientWidth, view.clientHeight - toolRoom);
    if (next.x === cam.x && next.y === cam.y && next.z === cam.z) return;
    glide();
    cam = next;
  }

  /** Does something in the core, and shows the result or what went wrong. */
  async function act(what: Promise<core.State>) {
    problem = "";
    busy = true;
    try {
      take(await what);
      return true;
    } catch (e) {
      fail(e);
      return false;
    } finally {
      busy = false;
    }
  }

  async function chooseFolder() {
    const folder = await core.shell?.chooseFolder();
    if (folder) await openProject(folder);
  }

  /** Takes a page off. If the person looked at it, they look at the one before it, not at an empty place. */
  function takeOff(a: model.Artboard) {
    const use = hands.pages[canvas.frames.find((f) => f.artboard === a.id)?.name ?? ""];
    if (use && !use.taken) {
      say(`${use.by} is using ${a.path}. Stop it first to take the page off.`, false, [{ name: "Stop", go: () => agents.stop(use.thread).catch(fail) }]);
      return;
    }
    const at = canvas.artboards.indexOf(a);
    model.removeArtboard(canvas, a.id);
    const next = canvas.artboards[Math.max(0, at - 1)];
    if (a.id === active) {
      if (next) show(next);
      else active = 0;
    }
    keepCanvas();
  }

  /** Puts a page of the running app on the canvas, by its path. */
  function addPath(path: string) {
    const u = URL.parse(path, canvas.origin);
    if (!u || u.origin !== canvas.origin) return void setProblem("That is not a page of your app. A page looks like /about.");
    byHand = true;
    show(putPage(u.href));
  }
  /** A page can be there with another address, such as another trip: then it goes to this one. */
  function putPage(to: string) {
    const was = canvas.artboards.find((a) => a.path === model.pagePath(to, canvas.routes));
    if (!was) return model.addPage(canvas, to);
    if (showing(was).address !== to) {
      was.address = to;
      if (was.kept) was.kept = model.short(to);
      model.reload(canvas, was);
    }
    return was;
  }

  let asked = $state.raw<{ origin: string; address: string } | null>(null); // another app, which would take the place of this one
  const hostOf = (origin: string) => origin.replace(/^https?:\/\//, "");
  /** What was typed is a page of the app, or the address of an app. */
  async function openAddress(e: SubmitEvent) {
    e.preventDefault();
    problem = "";
    asked = null;
    const typed = address.trim();
    const path = canvas.origin ? model.asPath(typed) : "";
    try {
      if (path) addPath(path);
      else {
        const { app: origin } = await core.lookAt(typed);
        if (origin !== canvas.origin && project && canvas.artboards.length) return void (asked = { origin, address: typed });
        await openApp(typed, origin);
      }
      address = "";
    } catch (e) {
      fail(e);
    }
  }
  async function openApp(typed: string, origin: string) {
    if (origin !== canvas.origin) take(await core.openApp(typed));
    const u = URL.parse(typed.includes("://") ? typed : `http://${typed}`);
    byHand = true;
    show(putPage(origin + (u ? u.pathname + u.search : "/")));
  }
  /** The address at which the project itself runs, if weft started it. */
  const ownApp = $derived(processes.find((p) => p.pages && p.address && (p.ready || p.static))?.address ?? "");

  // The canvas is there again the next time as the person left it. What belongs to another app is not kept.
  let kept: Partial<model.Kept> | null = null;
  let keptText = "";
  // While weft takes a picture, the canvas stands somewhere else for a moment.
  const canvasNow = () => (canvas.origin && (canvas.artboards.length || canvas.removed.length) && (!ownApp || canvas.origin === ownApp) ? { ...model.keep(canvas, active, byHand && !gliding ? $state.snapshot(taking && seenAs ? seenAs.cam : cam) : null), papers: $state.snapshot(papers) } : null);
  function keepCanvas() {
    clearTimeout(keepTimer);
    const now = untrack(canvasNow);
    if (!now || !project) return;
    if (byHand && gliding) now.cam = kept?.cam ?? null;
    kept = now;
    const text = JSON.stringify(now);
    if (text === keptText) return;
    keptText = text;
    core.keepCanvas(project.id, now).catch(() => (keptText = "")); // the next change tries it again
  }
  let keepTimer = 0;
  $effect(() => {
    void [canvasNow(), gliding];
    clearTimeout(keepTimer);
    keepTimer = window.setTimeout(keepCanvas, 600);
    return () => { clearTimeout(keepTimer); keepTimer = 0; };
  });

  // Export of the page that was used last, of all pages, or of the chosen element.
  let exporting = $state.raw<{ page: { address: string; path: string }; all: { address: string; path: string }[]; element?: { label: string; place: number[]; tag: string }; drawn?: () => Promise<{ path: string; html: string }[]> } | null>(null);
  let progress = $state.raw<{ done: number; total: number } | null>(null);
  const showing = (a: model.Artboard) => {
    const f = canvas.frames.find((x) => x.artboard === a.id);
    return { address: f?.address || a.address, path: f?.path || a.path };
  };
  async function openExport() {
    if (draw.path) {
      if (!draw.boards.length || exporting) return;
      const all = draw.boards.map((b, i) => ({ address: String(i), path: b.dataset.board! }));
      const at = draw.boards.findIndex((b) => b.contains(draw.chosen[0] ?? null));
      const [text, path, id] = [draw.text(), draw.path, project!.id];
      progress = null;
      exporting = { page: all[Math.max(0, at)], all, drawn: () => artboards(text, path, id) };
      return;
    }
    if (!canvas.artboards.length || exporting) return;
    const chosen = design.layer && canvas.frames.find((f) => f.name === design.frame);
    const a = canvas.artboards.find((x) => x.id === (chosen ? chosen.artboard : active)) ?? canvas.artboards[0];
    let element;
    if (chosen && design.layer) {
      const kind = (await core.shell?.ask(design.frame, "kind", design.id)) as { tag: string; label: string; place: number[] } | null;
      if (kind) element = { label: design.layer.from.name || kind.label, place: kind.place, tag: kind.tag };
    }
    progress = null;
    exporting = { page: showing(a), all: canvas.artboards.map(showing), element };
  }
  /** For a picture of what is on the canvas now. The window for export goes away for that moment. */
  async function pictureNow(element: boolean) {
    const a = canvas.artboards.find((x) => showing(x).address === exporting?.page.address);
    if (!a) return null;
    if (!element) return picture({ x: 0, y: 0, width: model.WIDTH, height: model.HEIGHT }, a);
    const r = design.boxes.find((b) => b.id === design.id);
    return r ? picture(r, a) : null;
  }

  let room = $state.raw({ free: "", low: false, none: false, gone: "" }); // on the disk, and whether the project is there
  $effect(() => {
    void project?.id;
    const look = () => core.call<typeof room>("GET", "/live/room").then((r) => {
      const back = room.gone && !r.gone;
      if (r.free !== room.free || r.low !== room.low || r.none !== room.none || r.gone !== room.gone) room = r;
      if (back) wrote();
    }, () => {});
    let timer = 0;
    const sync = () => {
      if (document.hidden) { clearInterval(timer); timer = 0; }
      else if (!timer) { timer = window.setInterval(look, 4000); look(); }
    };
    document.addEventListener("visibilitychange", sync);
    sync();
    return () => { clearInterval(timer); document.removeEventListener("visibilitychange", sync); };
  });

  let health = $state("fine"); // of the app's pages
  let nativeFull = $state(false); // macOS native window fullscreen hides traffic lights
  let changesReady = $state(false); // files changed on disk and canvas may need a hard reload
  const activeBoard = $derived(canvas.artboards.find((a) => a.id === active) ?? canvas.artboards[0]);

  /** What the person should know, the most serious first. What just went wrong is an answer to the person, so it is near the top. */
  const bars = $derived.by(() => {
    const list: Bar[] = [];
    const live = canvas.artboards.length > 0;
    if (room.gone && project) list.push({ key: "gone", kind: "bad", icon: "warning",
      text: room.gone === "gone" ? `The folder of ${project.name} is gone. Was it moved, or its drive unplugged? weft writes nothing and keeps what you did not save, until it is back.` : `Another folder is in the place of ${project.name} now, so weft writes nothing into it. What you did not save is kept.`,
      acts: [...(room.gone === "other" ? [{ name: "Open it again", go: () => openProject(project!.folder) }] : []), { name: "Open another folder", go: chooseFolder }] });
    // An answer to what the person just did comes before what went wrong earlier.
    if (asked) list.push({ key: "asked", kind: "calm", text: `${hostOf(asked.origin)} is another app. Show it instead of ${project?.name}?`, acts: [{ name: "Show it", first: true, go: () => { const a = asked!; asked = null; address = ""; return openApp(a.address, a.origin).catch(fail); } }], shut: () => (asked = null) });
    const waiting = notice.endsWith("waits for it.");
    const actionable = !!notice && !waiting && told?.text === notice && !!told.acts?.length;
    if (waiting) list.push({ key: "notice", kind: "calm", text: notice, shut: () => clearNotice() });
    const noticeBar: Bar | null = actionable ? { key: "notice", kind: "calm", text: notice, acts: told!.acts, shut: () => clearNotice() } : null;
    const problemBar: Bar | null = problem ? { key: "problem", kind: "bad", text: problem, shut: () => (problem = "") } : null;
    if (noticeBar && problemBar) list.push(...(noticeSeq > problemSeq ? [noticeBar, problemBar] : [problemBar, noticeBar]));
    else if (noticeBar) list.push(noticeBar);
    else if (problemBar) list.push(problemBar);
    if (drafts.problem && code.dirty.length) list.push({ key: "drafts", kind: "bad", text: drafts.problem });
    for (const c of cuts) list.push({ key: `cut ${c.id}`, kind: "warn", ...cutOff(c), acts: [{ name: "Take it back", go: () => settle(c, false) }, { name: "Finish it", go: () => settle(c, true), first: true }] });
    if (mended) list.push({ key: "mended", kind: "warn", text: mended, shut: () => (mended = "") });
    if (room.low) list.push({ key: "low", kind: room.none ? "bad" : "warn", icon: "warning", text: `Only ${room.free} is free on this disk. ${room.none ? "Agents can't start, because weft could not undo what they change." : "Make some room, so that weft can go on keeping earlier versions."}` });
    if (health !== "fine" && live) list.push({ key: "health", kind: "bad", icon: "warning", text: health === "gone" ? "The app's pages broke and are gone." : "A page of your app is stuck, maybe in an endless loop.", acts: [{ name: "Load again", go: () => pagesAgain().catch(fail) }, { name: "Let the agent look", go: () => ask(`Find out why a page of the app gets stuck\n\n---\nweft showed ${canvas.artboards.map((a) => a.path).join(", ")} and one of them stopped answering, maybe because of an endless loop or a very long task. Look at what changed last and at the code of these pages, find the cause and fix it.`) }] });
    const bad = approved && live && own.find(failed);
    if (bad) list.push({ key: "bad", kind: "bad", text: helping ? `${bad.name} stopped with an error. ${fixer} is looking at why.` : fixing ? `${bad.name} stopped with an error. ${fixer} is done.` : `${bad.name} stopped with an error. The pages show what they had.`, acts: helping ? [{ name: "Show", go: showFix }, { name: "Stop", go: () => agents.stop(fixing!.thread).catch(fail) }] : [{ name: "Start again", first: !!fixing, go: () => startAgain(bad.id) }, ...(fixing ? [] : [{ name: "Let the agent fix it", go: () => askToRun(bad) }])] });
    if (project && ownApp && canvas.origin && canvas.origin !== ownApp) list.push({ key: "other", kind: "calm", text: `This is ${hostOf(canvas.origin)}, not ${project.name}.`, acts: [{ name: `Back to ${project.name}`, go: () => act(core.openApp(ownApp)) }] });
    if (wish) list.push({ key: "wish", kind: "calm", icon: "hubot", text: `${wish.by} wants to show you ${wish.what}.`, acts: [{ name: "Show", go: () => { wish!.go(); wish = null; } }], shut: () => (wish = null) });
    if (notice && !waiting && !actionable) list.push({ key: "notice", kind: "calm", text: notice, shut: () => clearNotice() });
    if (changesReady && live && !covered && !draw.path) list.push({ key: "changes-ready", kind: "calm", icon: "refresh", text: "Files changed on disk.", acts: [{ name: "Hard reload", first: true, go: () => hardReloadCanvas() }], shut: () => (changesReady = false) });
    if (!bad && approved && live && own.length && own.every((p) => p.status === "ended")) list.push({ key: "stopped", kind: "calm", icon: "debug-stop", text: `${project?.name} is stopped, so its pages don't answer.`, acts: [{ name: "Start", go: () => act(core.restart()) }] });
    return list;
  });
  async function pagesAgain() {
    canvas.frames = canvas.before = []; // first, so that nothing is loaded into a process that ends
    await tick();
    await core.shell?.endPages();
    health = "fine";
    for (const a of [...canvas.artboards]) loadAgain(a);
  }

  function fromPage(m: core.PageMessage) {
    if (m.kind === "export") return void (progress = { done: m.done, total: m.total });
    if (m.kind === "health") return void (health = m.now);
    if (m.kind === "fullscreen") return void (nativeFull = m.on);
    if (m.kind === "web" || m.kind === "web-press" || m.kind === "web-gone") return webs.heard(m);
    if (m.kind === "back") return void hands.back(m.name).catch(fail);
    if (m.kind === "took") return hands.took(m.key);
    const frame = canvas.frames.find((f) => f.name === m.name);
    if (!frame) return;
    if (m.kind === "moved") {
      changesReady = false;
      tookUp = Date.now();
      started();
      if (design.over?.frame === m.name) design.over = null; // it was on the page before
      loads[m.name] = (loads[m.name] ?? 0) + 1;
      since[m.name] = Date.now();
      delete fell[m.name];
      paperOf(frame, m.paper);
      shows(frame);
      built++;
      stills.changed(m.name, true);
      const to = model.moved(canvas, m.name, m.address, m.title, m.used);
      if (to) {
        byHand = true;
        show(to);
      }
      if (m.name === front) survey(m.name);
    } else if (m.kind === "changed") {
      paperOf(frame, m.paper);
      changesReady = false;
      tookUp = Date.now();
      if (Date.now() - (since[m.name] ?? 0) < 4000) built++;
      if (m.name === front) survey(m.name, false);
      stills.changed(m.name);
    } else if (m.kind === "hover") hover(m);
    else if (m.kind === "boxes") {
      if (m.name === design.frame && design.id) design.boxes = m.boxes;
    } else if (m.kind === "file") {
      model.forget(canvas, m.name);
    } else if (m.kind === "links") {
      if (model.addLinks(canvas, m.links)) overview();
    } else if (m.kind === "alt") altHeld = m.on && !hands.pages[m.name];
    else if (m.kind === "chord") {
      if (!home && !covered && canvas.artboards.length) {
        const to: Record<typeof m.key, Way> = { v: "use", s: "choose", h: "move", c: "comment" };
        setWay(to[m.key]);
      }
    }
    else if (m.kind === "pins") markAt[m.name] = m.pins;
    else if (m.kind === "press") {
      if (m.agent) return;
      active = frame.artboard;
      hands.press(m.name);
    }
    else if (m.kind === "wheel") {
      const a = canvas.artboards.find((x) => x.id === frame.artboard);
      if (!a) return;
      stopGlide();
      byHand = true;
      touched = Date.now();
      if (m.zoom || chosenSettings.now["canvas.wheel"] === "zoom" && !m.dx) cam = model.zoomAt(cam, model.wheelZoom(m.dy), cam.x + (a.x + m.x) * cam.z, cam.y + (a.y + m.y) * cam.z);
      else cam = { ...cam, x: cam.x - m.dx, y: cam.y - m.dy };
    }
  }

  // A page that takes long, and one that never came: its frame has loaded, but nothing in it answers.
  let fell = $state<Record<string, "slow" | "failed">>({});
  const lastLoad: Record<string, number> = {};
  // The page in front loads first, then the others, two at a time: a server that builds each page when it is asked for would else build all of them at once, and none would show.
  let begun = $state.raw(new Set<string>());
  // The colour behind each page. It stands where a page is not drawn yet, so that none flashes white.
  let papers = $state<Record<string, string>>({});
  let onShow = $state.raw<ReadonlySet<string>>(new Set()); // the frames that show their page
  function paperOf(f: model.Frame, colour?: string) {
    const path = canvas.artboards.find((a) => a.id === f.artboard)?.path;
    if (path && colour && papers[path] !== colour) papers[path] = colour;
  }
  /** Loads a page afresh. What it showed stays until then, unless that was nothing. If the person asks for it the page may be stuck, and then it holds up
   *  the new one, which shares its process: so it goes first. */
  function loadAgain(a: model.Artboard, asked = false) {
    model.reload(canvas, a);
    canvas.before = canvas.before.filter((f) => (asked ? f.artboard !== a.id : fell[f.name] !== "failed"));
  }
  /** The page has arrived: once it is drawn, what stood in its place goes. */
  function shows(f: model.Frame) {
    if (onShow.has(f.name)) return;
    setTimeout(() => {
      onShow = new Set([...onShow, f.name].filter((n) => canvas.frames.some((x) => x.name === n)));
      if (canvas.before.some((b) => b.artboard === f.artboard)) canvas.before = canvas.before.filter((b) => b.artboard !== f.artboard);
    }, 120);
  }
  let late = $state.raw(new Set<string>()); // nobody waits for these any longer
  $effect(() => {
    void built;
    const list = [...canvas.frames].sort((a, b) => Number(b.artboard === active) - Number(a.artboard === active));
    const first = list[0];
    const done = (f: model.Frame) => !!since[f.name] || late.has(f.name);
    let room = (first && !done(first) ? 1 : 2) - list.filter((f) => begun.has(f.name) && !done(f)).length;
    const next = list.filter((f) => !begun.has(f.name)).filter(() => room-- > 0);
    if (!next.length) return;
    begun = new Set([...begun, ...next.map((f) => f.name)]);
    for (const f of next) setTimeout(() => { if (!since[f.name]) late = new Set([...late, f.name]); }, 4000);
  });
  function awaited(f: HTMLIFrameElement) {
    const name = f.name;
    let timer = 0;
    const stop = $effect.root(() => {
      $effect(() => {
        if (!begun.has(name) || since[name]) {
          clearTimeout(timer);
          timer = 0;
          return;
        }
        if (!timer) timer = window.setTimeout(() => { if (!since[name] && !fell[name]) fell[name] = "slow"; }, 2000);
        return () => { clearTimeout(timer); timer = 0; };
      });
    });
    return () => { stop(); clearTimeout(timer); delete fell[name]; };
  }
  function frameLoaded(name: string) {
    const before = lastLoad[name] ?? 0;
    lastLoad[name] = Date.now();
    setTimeout(() => { if (canvas.frames.some((f) => f.name === name) && !((since[name] ?? 0) > before)) { fell[name] = "failed"; const at = canvas.frames.find((f) => f.name === name)!.artboard; canvas.before = canvas.before.filter((b) => b.artboard !== at); } }, 2500);
  }
  const fate = (a: model.Artboard) => fell[canvas.frames.find((f) => f.artboard === a.id)?.name ?? ""];
  const says = { slow: "still loading", failed: "did not load" };

  const surveying: Record<string, { timer: number; again: boolean }> = {};
  /** Reads the layers of a page soon: several reasons at once are one. */
  let surveyed = 0;
  function survey(name: string, again = true) {
    const s = surveying[name];
    if (s) return void (s.again ||= again);
    const mine = (surveying[name] = { again, timer: window.setTimeout(() => {
      delete surveying[name];
      surveyed = Date.now();
      if (name === front) design.survey(name, mine.again).catch(fail);
    }, Date.now() - surveyed > 1000 ? 0 : 250) }); // at once, unless there are many
  }
  const front = $derived((canvas.frames.find((f) => f.artboard === active) ?? canvas.frames[0])?.name ?? "");
  $effect(() => {
    if (front) survey(front);
  });

  // The name of what is under the pointer. It stays for a moment, so that the pointer can reach it.
  let hoverTimer = 0;
  let tag: HTMLElement | undefined = $state();
  /** Whether the pointer is on the name. Asked of the name itself: one that goes away under the pointer never says that it was left. */
  const onTag = () => !!tag?.matches(":hover");
  let entered = 0;
  function hover(m: Extract<core.PageMessage, { kind: "hover" }>) {
    clearTimeout(hoverTimer);
    if (measuring) return; // weft lies over the page then, and looks itself what is under the pointer
    const told = performance.now();
    const next = m.id && m.box ? { frame: m.name, id: m.id, label: m.label, box: m.box, parentBox: m.parentBox, place: m.place } : null;
    if (!design.over && next) design.over = next;
    // After a page loads again, a name can still count as pointed at. What the page itself felt since then is right.
    else hoverTimer = window.setTimeout(() => { if (!onTag() || (next && entered < told)) design.over = next; }, next ? 90 : 300);
  }
  // The name goes with its page.
  $effect(() => {
    if (design.over && !canvas.frames.some((f) => f.name === design.over!.frame)) design.over = null;
  });
  let named = "";
  $effect(() => {
    if (design.over) named = design.over.frame;
    else if (named) {
      core.shell?.ask(named, "forget");
      named = "";
    }
  });
  // A page can fail to say that the pointer left it. Where weft itself feels the pointer, it is on no page.
  $effect(() => {
    if (!design.over || choosing || commenting || measuring) return;
    const off = (e: PointerEvent) => {
      if ((e.target as Element).closest?.(".tag, iframe")) return;
      removeEventListener("pointermove", off, true);
      hover({ kind: "hover", name: "", id: 0, label: "" });
    };
    addEventListener("pointermove", off, true);
    return () => removeEventListener("pointermove", off, true);
  });

  let picture0 = $state(""); // to show in Images
  let choosing = $state(false); // the next click on a page chooses the element there
  let moving = $state(false); // dragging moves the canvas, also over a page
  let hoverDue = 0;
  let hoverBusy = false;
  let hoverLast: PointerEvent | null = null;
  /** What is under the pointer, while the next click chooses it. */
  async function under(e: PointerEvent, take = false) {
    if (!take) {
      hoverLast = e;
      if (hoverBusy || hoverDue) return;
      hoverDue = requestAnimationFrame(async () => {
        hoverDue = 0;
        const m = hoverLast;
        hoverLast = null;
        if (!m || (!choosing && !commenting && !measuring) || taking || mark) return;
        hoverBusy = true;
        try { await underHover(m); } finally { hoverBusy = false; if (hoverLast) void under(hoverLast, false); }
      });
      return;
    }
    const r = view.getBoundingClientRect();
    const [x, y] = [(e.clientX - r.left - cam.x) / cam.z, (e.clientY - r.top - cam.y) / cam.z];
    const a = canvas.artboards.find((b) => x >= b.x && x < b.x + model.WIDTH && y >= b.y && y < b.y + model.HEIGHT);
    const frame = a && canvas.frames.find((f) => f.artboard === a.id);
    if (!a || !frame) return void (design.over = null);
    const o = (await core.shell?.ask(frame.name, "under", x - a.x, y - a.y)) as { id: number; label: string; box: core.Rect; place: number[] } | null;
    if (!o || !choosing && !commenting || taking || mark) return;
    design.over = null;
    byHand = true;
    await pick(frame.name, o.id, o);
    if (choosing && !e.shiftKey) choosing = false;
  }
  async function underHover(e: PointerEvent) {
    const r = view.getBoundingClientRect();
    const [x, y] = [(e.clientX - r.left - cam.x) / cam.z, (e.clientY - r.top - cam.y) / cam.z];
    const a = canvas.artboards.find((b) => x >= b.x && x < b.x + model.WIDTH && y >= b.y && y < b.y + model.HEIGHT);
    const frame = a && canvas.frames.find((f) => f.artboard === a.id);
    if (!a || !frame) return void (design.over = null);
    const o = (await core.shell?.ask(frame.name, "under", x - a.x, y - a.y)) as { id: number; label: string; box: core.Rect; parentBox?: core.Rect; place: number[] } | null;
    if (!o || !choosing && !commenting && !measuring || taking || mark) return;
    clearTimeout(hoverTimer);
    design.over = { frame: frame.name, ...o };
  }
  $effect(() => () => cancelAnimationFrame(hoverDue));

  /** What an element is called wherever weft shows it: by its component if it has one. */
  const calledOf = (o: { id: number; label: string }) => design.layers.find((l) => l.id === o.id)?.from.name || o.label;

  let picks = 0;
  /** was: how to find it again if its page loads again at this moment. */
  async function pick(frame: string, id: number, was?: { label: string; place?: number[] }) {
    const mine = ++picks;
    const a = place(frame);
    if (a) active = a.id;
    openSide("design");
    if (await design.choose(frame, id) || !a || !was?.place?.length) return;
    for (let i = 0; i < 20 && mine === picks; i++) {
      const now = canvas.frames.find((f) => f.artboard === a.id)?.name;
      if (!now || now === frame) return;
      const found = (await core.shell?.ask(now, "at", was.place)) as number | null;
      if (mine === picks && found && await design.choose(now, found, was.label)) return;
      await new Promise((ok) => setTimeout(ok, 250));
    }
  }

  function openSide(what: typeof side) {
    side = what;
    showPane("right", true);
  }

  /** Puts changes that weft does not make by itself into the message to the agent. The person sends it. */
  async function askForChange() {
    const l = design.layer;
    if (!design.waiting.length || !l) return;
    const frame = design.frame;
    const id = design.id;
    const n = design.same.length;
    const what = l.from.name || l.label.toLowerCase();
    const which = n < 2 ? `the ${what}` : design.scope === "all" ? `all ${n} of the ${what}` : `only one ${what}, number ${design.same.indexOf(id) + 1} of ${n}. The others must stay as they are`;
    const says = design.look?.words.was || l.text;
    const one = (w: OnlyShown) => (w.want.property === "words" ? `the words from “${w.was}” to “${w.want.value}”` : `\`${w.want.property}\`${w.was && w.was !== "mixed" ? ` from ${w.was}` : ""} to ${w.want.variable ? `the project's variable ${w.want.variable} (${w.want.value})` : w.want.value}`);
    const all = design.waiting.map(one);
    const its = says && !design.waiting.some((w) => w.want.property === "words") ? ` Its text: "${says.slice(0, 200)}".` : "";
    const text = all.length < 2 ? `On ${shown(frame)}, change ${all[0]} for ${which}.${its}` : `On ${shown(frame)}, change this for ${which}.${its}\n${all.map((x) => `- ${x}`).join("\n")}`;
    await design.drop();
    await askOfElement(text, { frame, id, label: worded(l.from.name || l.label, says), source: l.from.file ? `${l.from.file}:${l.from.line}` : undefined });
  }
  /** Words that come from data or code. */
  const askForWords = () => {
    const l = design.layer;
    const frame = design.frame;
    const id = design.id;
    const words = design.look?.words.now ?? "";
    return askOfElement(`On ${shown(frame)}, the ${l?.from.name || l?.label.toLowerCase()} says “${words}”. Change its words to: `, { frame, id, label: worded(l?.from.name || l?.label || "Element", words), source: l?.from.file ? `${l.from.file}:${l.from.line}` : undefined });
  };
  async function askOfElement(text: string, picked?: { frame: string; id: number; label: string; source?: string }) {
    const frame = picked?.frame ?? design.frame;
    const id = picked?.id ?? design.id;
    const l = design.layer;
    const a = place(frame);
    const path = shown(frame);
    const source = picked?.source ?? (l?.from.file ? `${l.from.file}:${l.from.line}` : undefined);
    const detail = id ? (await core.shell?.ask(frame, "describeElement", id)) as { element: string; box: core.Rect; spot: Spot } | null : null;
    if (a && detail && draft.marks.length < mostMarks) {
      const area = onPage(detail.box);
      const key = lastKey = Math.max(lastKey + 1, Date.now());
      const entry: Mark = {
        key,
        page: a.path,
        address: path && path !== a.path ? path : undefined,
        label: picked?.label || l?.from.name || l?.label || "Element",
        element: detail.element,
        source,
        at: { path, width: area.width, height: area.height, spot: detail.spot },
      };
      draft.marks.push(entry);
      const here = project?.id;
      const before = agents.marking;
      const looks = inTurn(async () => {
        const m = project?.id === here ? markOf(key) : undefined;
        if (!m) return;
        const data = await picture(onPage(detail.box, 24), a);
        if (data) setMarkCapture(key, here, data);
      });
      const mine: Promise<void> = Promise.all([before, looks]).then(() => {}).catch(fail).finally(() => { if (agents.marking === mine) agents.marking = null; });
      agents.marking = mine;
    } else {
      draft.about = { page: a?.path ?? path, element: detail?.element, source };
    }
    draft.text = draft.text.trim() ? `${draft.text.trimEnd()}\n${text}` : text;
    openSide("agent");
    keptFor("What you want to change");
    await tick();
    agentPanel?.focus();
  }

  // The camera glides to a place that was chosen, and follows the hand at once.
  let glideTimer = 0;
  function stopGlide() {
    clearTimeout(glideTimer);
    glideTimer = 0;
    gliding = false;
  }
  function glide() {
    gliding = true;
    clearTimeout(glideTimer);
    glideTimer = window.setTimeout(() => { glideTimer = 0; gliding = false; }, 320);
  }

  const toolRoom = 44; // the tools lie at the bottom
  function look(list: model.Artboard[]) {
    glide();
    cam = model.fit(list, view.clientWidth, view.clientHeight - toolRoom);
  }

  async function show(a: model.Artboard) {
    byHand = true;
    active = a.id;
    await tick();
    inMiddle(a, cam.z);
  }
  function inMiddle(a: model.Artboard, z: number) {
    // Keep the zoom if the page fits at that size, so that following a link does not jump back and forth.
    const w = model.WIDTH * z;
    const h = model.HEIGHT * z;
    if (canvas.artboards.length < 2 || w > view.clientWidth || h > view.clientHeight - toolRoom || z < 0.25) look([a]);
    else {
      glide();
      cam = { z, x: (view.clientWidth - w) / 2 - a.x * z, y: (view.clientHeight - toolRoom - h) / 2 - a.y * z };
    }
    middle = { id: a.id, z, cam: { ...cam } };
  }

  // An area of a page, marked by dragging over it, goes to the agent: its picture, its page and what is there.
  const place = (name: string) => canvas.artboards.find((a) => a.id === canvas.frames.find((f) => f.name === name)?.artboard);

  /** click: what a press without a drag does. */
  /** The place under the pointer, as the person sees the canvas. */
  function onCanvas(e: PointerEvent) {
    const s = seenAs ?? { cam, left: view.getBoundingClientRect().left, top: view.getBoundingClientRect().top };
    return { x: (e.clientX - s.left - s.cam.x) / s.cam.z, y: (e.clientY - s.top - s.cam.y) / s.cam.z };
  }
  function drawMark(e: PointerEvent, click?: (more: boolean) => void) {
    if (e.button !== 0) return;
    let more = false;
    design.over = null;
    const from = onCanvas(e);
    const a = canvas.artboards.find((b) => from.x >= b.x && from.x < b.x + model.WIDTH && from.y >= b.y && from.y < b.y + model.HEIGHT);
    const frame = a && canvas.frames.find((f) => f.artboard === a.id);
    if (!a || !frame) return;
    e.preventDefault();
    byHand = true;
    active = a.id;
    const clamp = (v: number, most: number) => Math.min(most, Math.max(0, v));
    pull(e.currentTarget as HTMLElement, e, (m) => {
      more = m.shiftKey && commenting;
      const to = onCanvas(m);
      const [x1, x2] = [clamp(from.x - a.x, model.WIDTH), clamp(to.x - a.x, model.WIDTH)];
      const [y1, y2] = [clamp(from.y - a.y, model.HEIGHT), clamp(to.y - a.y, model.HEIGHT)];
      mark = { frame: frame.name, x: Math.min(x1, x2), y: Math.min(y1, y2), width: Math.abs(x2 - x1), height: Math.abs(y2 - y1) };
    }, () => {
      altHeld = false;
      collecting = more; // now, as the person can let go of Shift before the page has answered
      if (mark && mark.width * cam.z > 5 && mark.height * cam.z > 5) {
        const { frame: name, ...area } = mark;
        mark = null;
        markArea(name, area, a, "Area", more).catch(fail);
      } else {
        mark = null;
        click?.(more);
      }
    });
  }

  let commenting = $state(false); // the next click or drag on a page marks a place for the agent
  let collecting = $state(false); // Shift is held: more places follow
  let markAt = $state<Record<string, { id: number; x: number; y: number }[]>>({}); // where the marked places are now, by frame
  const way = $derived<Way>(commenting ? "comment" : choosing ? "choose" : moving ? "move" : "use");
  function setWay(to: Way) {
    if (home || !canvas.artboards.length || !project && to !== "use" && to !== "move") return;
    if (to === way) to = "use";
    draw.close();
    choosing = to === "choose";
    moving = to === "move";
    commenting = to === "comment";
    collecting = false;
    if (!choosing && !commenting) design.over = null;
    if (to !== "use") sketchingKey = null;
  }
  const mostMarks = 10; // places in one message
  const hint = $derived({
    use: "", move: "Drag to move the canvas. Esc to stop.", choose: "Click what you want to change. Esc to stop.",
    comment: draft.marks.length >= mostMarks ? `${mostMarks} places fit into one message. Take one out to mark another.` : "Click an element or drag over an area to ask your agent about it. Hold Shift to mark several.",
  }[way]);
  // Each page says where its marked places are. A page that loaded again has to be told again.
  let loads = $state<Record<string, number>>({});
  $effect(() => {
    void loads;
    for (const f of canvas.frames) {
      void loads[f.name];
      const list = draft.marks.flatMap((m) => (m.key && m.at?.path === f.path ? [{ id: m.key, spot: $state.snapshot(m.at.spot) }] : [])).map(({ id, spot }) => ({ id, place: spot.place, tag: spot.tag, text: spot.text, fx: spot.fx, fy: spot.fy, x: spot.x, y: spot.y }));
      core.shell?.ask(f.name, "pins", list);
    }
  });
  /** The marked places on a page, where they are now. */
  const marksOn = (name: string, path: string) => (markAt[name] ?? []).flatMap((p) => {
    const i = draft.marks.findIndex((m) => m.key === p.id && m.at?.path === path);
    return i < 0 ? [] : [{ ...p, n: i + 1, width: draft.marks[i].at!.width, height: draft.marks[i].at!.height, label: draft.marks[i].label, note: draft.marks[i].note, sketch: draft.marks[i].sketch ?? [], mark: draft.marks[i] }];
  });
  // The note of a place, written beside its number on the page. The number is a button; with the marking layer over it, a click there finds it too.
  let noting = $state.raw<{ id: number; key: number; label: string; n: number; anchor: { left: number; top: number; right: number; bottom: number }; back: HTMLElement } | null>(null);
  let notes = 0;
  function noteOf(b: HTMLElement) {
    const key = Number(b.dataset.mark);
    const i = draft.marks.findIndex((m) => m.key === key);
    if (i < 0) return;
    const r = b.getBoundingClientRect();
    noting = { id: ++notes, key, label: draft.marks[i].label, n: i + 1, anchor: { left: r.left, top: r.top, right: r.right, bottom: r.bottom }, back: b };
  }
  const numberAt = (e: PointerEvent) => document.elementsFromPoint(e.clientX, e.clientY).find((x): x is HTMLElement => x instanceof HTMLElement && !!x.dataset.mark);
  function noted() {
    const back = noting?.back;
    noting = null;
    if (back?.isConnected) back.focus();
  }
  $effect(() => { if (noting && !draft.marks.some((m) => m.key === noting!.key)) noting = null; }); // it was taken out, sent, or the thread changed

  function markClick(e: PointerEvent, more: boolean) {
    const { x, y } = onCanvas(e);
    const a = canvas.artboards.find((b) => x >= b.x && x < b.x + model.WIDTH && y >= b.y && y < b.y + model.HEIGHT);
    const frame = a && canvas.frames.find((f) => f.artboard === a.id);
    if (a && frame) markElement(frame.name, x - a.x, y - a.y, a, more).catch(fail);
  }
  /** With the keys: what is chosen in the page, or else what is in the middle of the page in front. */
  function markHere(more: boolean) {
    const b = design.id && design.boxes.find((x) => x.id === design.id);
    const a = b ? place(design.frame) : canvas.artboards.find((x) => x.id === active);
    const frame = a && canvas.frames.find((f) => f.artboard === a.id);
    if (!a || !frame) return;
    if (b) markArea(frame.name, onPage(b), a, design.layer ? worded(calledOf(design.layer), design.layer.text) : "Element", more).catch(fail);
    else markElement(frame.name, model.WIDTH / 2, model.HEIGHT / 2, a, more).catch(fail);
  }
  /** The part of a box that shows on its page. */
  const onPage = (b: core.Rect, around = 0): core.Rect => {
    const [x, y] = [Math.max(0, b.x - around), Math.max(0, b.y - around)];
    return { x, y, width: Math.max(1, Math.min(model.WIDTH, b.x + b.width + around) - x), height: Math.max(1, Math.min(model.HEIGHT, b.y + b.height + around) - y) };
  };
  /** With its words, so that of several titles each says which it is. */
  const worded = (label: string, words = "") => (words && !label.includes(words) ? `${label} “${words.length > 40 ? words.slice(0, 39).trimEnd() + "…" : words}”` : label);
  async function markElement(name: string, x: number, y: number, a: model.Artboard, more: boolean) {
    if (!more) { // at once: what is typed now belongs to the message
      openSide("agent");
      await tick();
      agentPanel?.focus();
    }
    const o = (await core.shell?.ask(name, "under", x, y)) as { id: number; label: string; text: string; box: core.Rect; place?: number[] } | null | undefined;
    await markArea(name, o ? onPage(o.box) : { x: 0, y: 0, width: model.WIDTH, height: model.HEIGHT }, a, o ? worded(calledOf(o), o.text) : "The whole page", more, o?.place);
  }
  const showThread = (id: string) => { openSide("agent"); agents.read(id).catch(fail); };

  let closeUp = $state(false);
  let taking = $state(false); // a picture: only the page belongs in it
  const frames = (n: number) => new Promise<void>((ok) => { const next = () => (n-- ? requestAnimationFrame(next) : ok()); next(); });

  /** A picture of a part of a page, as it is now on the canvas. */
  let seenAs: { cam: typeof cam; left: number; top: number } | null = null; // what the person sees while the canvas moves for a picture
  function picture(r: core.Rect, a: model.Artboard): Promise<string | null> {
    // An agent can ask for several at once. Each moves the canvas, so one comes after the other.
    const mine = lastPicture.then(() => pictureOf(r, a));
    lastPicture = mine.catch(() => {});
    return mine;
  }
  let lastPicture: Promise<unknown> = Promise.resolve();
  async function pictureOf(r: core.Rect, a: model.Artboard) {
    // A page that is shown small has no sharp text to take a picture of, however it is scaled. So for the moment of the
    // picture the area is really shown larger, with the whole window as its room. The same for one that is not all in view.
    // The person does not see that: the window looks as before until it is over.
    const z = Math.min(1, innerWidth / r.width, innerHeight / r.height);
    const page = canvas.frames.find((f) => f.artboard === a.id)?.name ?? "";
    if (stills.resting.has(page)) {
      stills.wake(page);
      await new Promise((ok) => setTimeout(ok, 250)); // it is drawn again
    }
    const seen = view.getBoundingClientRect();
    const [left, top] = [cam.x + (a.x + r.x) * cam.z, cam.y + (a.y + r.y) * cam.z];
    const all = left > -1 && top > -1 && left + r.width * cam.z < seen.width + 1 && top + r.height * cam.z < seen.height + 1;
    const larger = !all || (cam.z * devicePixelRatio < 1 && z > cam.z * 1.2);
    if (larger) await core.shell?.still(true).catch(() => {});
    const was = cam;
    seenAs = { cam: was, left: seen.left, top: seen.top };
    taking = true;
    if (larger) {
      stopGlide();
      closeUp = true;
      cam = { z, x: -(a.x + r.x) * z, y: -(a.y + r.y) * z };
    }
    await tick();
    const v = view.getBoundingClientRect();
    const [x, y] = [v.left + cam.x + (a.x + r.x) * cam.z, v.top + cam.y + (a.y + r.y) * cam.z];
    const box = { x: Math.max(x, v.left), y: Math.max(y, v.top), width: 0, height: 0 };
    box.width = Math.min(x + r.width * cam.z, v.right) - box.x;
    box.height = Math.min(y + r.height * cam.z, v.bottom) - box.y;
    await frames(3); // until the window shows it, without the outline
    if (closeUp) await new Promise((ok) => setTimeout(ok, 120)); // the page draws its text again
    try {
      if (!core.shell) return null;
      return (await core.shell.capture(box)) ?? null;
    } finally {
      [cam, closeUp, taking] = [was, false, false];
      seenAs = null;
      if (larger) {
        await tick();
        await frames(3);
        await new Promise((ok) => setTimeout(ok, 120)); // the page is drawn in its place again
        await core.shell?.still(false).catch(() => {}); // before the next picture, or that would lose its cover
      }
    }
  }

  /** Without an agent, the message can't be seen. So weft says that it is kept. */
  const keptFor = (what: string) => { if (!agents.list.length) say(`Add an agent. ${what} waits for it.`); };

  let lastKey = 0;
  const pendingMarks = new Map<number, { name: string; path: string; area: core.Rect }>();
  /** The mark with this key, also if the person went to another thread. Undefined if it was taken out or sent. */
  const markOf = (key: number) => [draft, ...Object.values(others)].flatMap((r) => r.marks).find((m) => m.key === key);
  const sameBox = (a: core.Rect, b: core.Rect) => (["x", "y", "width", "height"] as const).every((k) => Math.abs(a[k] - b[k]) < 2);
  /**
   * Puts a place on a page into the message. The person can write at once; its picture and its place in the code follow.
   * more: the person marks others before they write.
   */
  async function markArea(name: string, area: core.Rect, a: model.Artboard, label: string, more: boolean, knownPlace?: number[]) {
    byHand = true;
    active = a.id;
    const path = shown(name);
    const there = marksOn(name, path).find((m) => sameBox(m, area));
    const pending = [...pendingMarks.entries()].some(([k, p]) => p.name === name && p.path === path && markOf(k) && sameBox(p.area, area));
    if (!more && commenting) setWay("use");
    openSide("agent");
    if (there) {
      if (more) draft.marks.splice(there.n - 1, 1); // a second click with Shift takes it out again, as everywhere
    } else if (pending) {
      if (!more) { await tick(); agentPanel?.focus(); }
      return;
    } else if (draft.marks.length >= mostMarks) say(`${mostMarks} places fit into one message.`, true);
    else {
      const key = lastKey = Math.max(lastKey + 1, Date.now()); // one from before a restart can still be there
      draft.marks.push({ key, page: a.path, address: path && path !== a.path ? path : undefined, label, element: `an area of ${Math.round(area.width)} by ${Math.round(area.height)} pixels at ${Math.round(area.x)}, ${Math.round(area.y)}` });
      pendingMarks.set(key, { name, path, area });
      keptFor("The place you marked");
      const mine: Promise<void> = fill(key, name, path, area, a, label, agents.marking, knownPlace).catch(fail).finally(() => { pendingMarks.delete(key); if (agents.marking === mine) agents.marking = null; });
      agents.marking = mine;
    }
    if (more) return;
    await tick();
    agentPanel?.focus();
  }
  /** For a picture the canvas moves, so it is one after the other. None waits for what weft still looks up about an earlier place. */
  let pictures: Promise<unknown> = Promise.resolve();
  function inTurn(take: () => Promise<void>) {
    const mine = pictures.then(take);
    pictures = mine.catch(() => {});
    return mine;
  }
  /** before: the places that were marked earlier; the message waits for all. No picture is taken while the person marks more. */
  async function fill(key: number, name: string, path: string, area: core.Rect, a: model.Artboard, label: string, before: Promise<void> | null, knownPlace?: number[]) {
    const here = project?.id;
    const add = (is: Partial<Mark>) => {
      const m = project?.id === here && markOf(key);
      if (!m) return false;
      Object.assign(m, is);
      if (!draft.marks.includes(m)) others = { ...others }; // so that it is kept
      return true;
    };
    const where = async () => {
      const [spot, has] = await Promise.all([
        core.shell?.ask(name, "spot", area.x + area.width / 2, area.y + area.height / 2, area.x, area.y) as Promise<Spot | null> | undefined,
        core.shell?.describe(name, area),
      ]);
      if (!add({ ...(spot && { at: { path, width: area.width, height: area.height, spot } }), ...(has?.element && { element: has.element }) })) return;
      const late = new Promise<string>((ok) => setTimeout(() => ok(""), 2500)); // the message waits for this
      const tracePlace = knownPlace?.length ? knownPlace : has?.place ?? [];
      let source = (tracePlace.length && await Promise.race([design.codeAt(name, tracePlace).catch(() => ""), late])) || has?.file || "";
      if (!source && has?.component) {
        const files = await Promise.race([agents.files(has.component).catch(() => []), late.then(() => [])]);
        source = files.find((f) => f.split("/").at(-1)!.replace(/\.\w+$/, "") === has.component) ?? has.component;
      }
      if (source) add({ source });
    };
    const looks = () => inTurn(async () => {
      const until = Date.now() + 10000;
      while ((collecting || mark) && Date.now() < until) await new Promise((ok) => setTimeout(ok, 50));
      if (Date.now() >= until) collecting = false;
      if (!add({})) return; // taken out, sent, or another project
      const data = await picture(onPage(area, label === "Area" ? 0 : 24), a); // an element with a little of what is around it
      if (data) setMarkCapture(key, here, data);
    });
    await Promise.all([before, where(), looks()]);
  }
  /** The person let go of Shift: now they write. */
  async function collected() {
    if (!collecting || mark) return; // in the middle of a drag its end decides
    setWay("use");
    openSide("agent");
    await tick();
    agentPanel?.focus();
  }
  function pageToo(path: string) { draft.about = { page: path }; }

  /** What the agent is asked about a start that failed. Its thread, so that the person sees when it is done and never starts a second one. */
  let fixing = $state.raw<{ thread: string } | null>(null);
  let wants = ""; // the text of such a question, while it waits in the message for an agent
  const fixer = $derived(agents.list.find((a) => a.id === agents.threads.find((t) => t.id === fixing?.thread)?.agent)?.name ?? "The agent");
  const helping = $derived(!!fixing && ["starting", "working", "asking", "signin"].includes(agents.threads.find((t) => t.id === fixing!.thread)?.status ?? ""));
  function showFix() {
    openSide("agent");
    if (fixing) agents.read(fixing.thread).catch(fail);
  }
  const startAgain = (id?: string) => { fixing = null; return act(core.restart(id)); };
  agents.sent = (thread, r) => {
    given = { ...given, [thread]: r.marks[0]?.page ?? r.about?.page ?? "" };
    if (notice.endsWith("waits for it.")) clearNotice();
    if (wants && r.text.includes(wants)) { fixing = { thread }; wants = ""; }
    if (r.text.startsWith(seekWords) && project) seeking = { thread, project: project.id };
  };

  // What waited for an agent can be sent now.
  $effect(() => { if (agents.list.length && untrack(() => notice.startsWith("Add an agent."))) clearNotice(); });

  /** Asks the agent in the currently selected thread (or holds in the draft until a model is chosen on a fresh thread). */
  async function ask(text: string, about = "") {
    openSide("agent");
    await tick();
    const putInDraft = () => {
      const [says, more] = text.split("\n\n---\n"); // the second part is only for the agent
      draft.text = draft.text.trim() && !draft.text.includes(says) ? `${says}\n\n${draft.text}` : says;
      draft.more = more;
    };
    if (!agents.agent && !agents.first) {
      if (agents.list.length) agents.read("").catch(fail);
      else openSettings("agents");
      putInDraft();
      say(agents.list.length ? `Choose an agent. ${about || "The question"} waits for it.` : `Add an agent. ${about || "The question"} waits for it.`);
      return;
    }
    if (agentPanel?.needsModel()) {
      putInDraft();
      agentPanel.promptModel();
      return;
    }
    try {
      await agents.send({ text, images: [], about: null, marks: [], files: [] }, false);
    } catch (e) {
      putInDraft();
      fail(e);
    }
  }
  // An agent that asks stands still, so it shows wherever the person is.
  const callers = $derived(new Set(agents.calls.map(agents.nameOf)).size > 1 || agents.calls.length > 1 ? `${agents.calls.length} agents ask you` : agents.calls[0] ? `${agents.nameOf(agents.calls[0])} ${agents.calls[0].status === "signin" ? "wants you to sign in" : "asks you"}` : "");
  /** A site asks the person something, while an agent wants to read it. */
  const webCheck = $derived(webs.tabs.find((t) => t.check && t.id === agents.open) ?? webs.tabs.find((t) => t.check));
  let webAsked = "";
  $effect(() => {
    const now = webCheck?.id ?? "";
    if (now && now !== webAsked) untrack(() => tell(`${webCheck!.by} asks you something`, "A site wants to know that you are a person.", now));
    webAsked = now;
  });
  async function answer() {
    const t = agents.calls.find((x) => x.id === agents.open) ?? agents.calls[0];
    if (!t) return;
    openSide("agent");
    await tick();
    await agentPanel?.show(t.id);
  }

  /** The agent looks for the project's checks. What it proposes waits in the Run view until the person takes it. */
  let proposedChecks = $state.raw<core.Check[]>([]);
  let chosenChecks = $state.raw<Chosen | null>(null);
  let seekSays = ""; // what weft said about the last search, until there is something newer
  const sought = (text = "") => { if (seekSays && notice === seekSays) clearNotice(seekSays); seekSays = text; if (text) say(text); };
  let seeking = $state.raw<{ thread: string; project: number } | null>(null);
  const seekWords = "Find out how this project is checked";
  const seekThread = $derived(agents.threads.find((t) => t.id === seeking?.thread));
  const seeker = $derived(seekThread && ["starting", "working", "asking", "signin"].includes(seekThread.status) ? agents.nameOf(seekThread) : "");
  async function setChecks(list: core.Check[], gone: core.Check[], repair: boolean) {
    const id = project!.id;
    try {
      const now = await core.setChecks(id, { list, gone, repair });
      sought();
      return now;
    } catch (e) { // a script behind one is another one now, so the person has to see that before the next try
      if (proposedChecks.length) {
        const fresh = await core.lookAtChecks(id, proposedChecks).catch(() => null);
        if (fresh && project?.id === id) proposedChecks = fresh.list.map((c) => ({ ...c, on: proposedChecks.find((p) => p.command === c.command && p.dir === c.dir)?.on ?? c.on }));
      }
      throw e;
    }
  }
  function askForChecks() {
    if (seeker) { openSide("agent"); agents.read(seeking!.thread).catch(fail); return; }
    sought();
    const lines = (list: core.Check[]) => list.map((c) => `- \`${c.command}\`${c.dir ? ` in ${c.dir}` : ""}`).join("\n");
    const has = lines(checks?.list ?? []), gone = lines(checks?.gone ?? []);
    ask(`${seekWords}\n\n---\nI want the commands that say whether the code is still right: types, lint, build and tests, in whatever language it is. Read what the project says about it, such as AGENTS.md, CLAUDE.md, the readme, the Makefile and the setup of its CI. Only take commands that end by themselves, change no files, and use tools that the project has. Change nothing, install nothing, and don't run them.${has ? `\n\nThese are known already, leave them out:\n${has}` : ""}${gone ? `\n\nI removed these, so don't propose them:\n${gone}` : ""}\n\nAnswer with a code block in the language "weft-checks" that holds a JSON list with one entry for each: {"name": "Tests", "command": "cargo test", "dir": "folder inside the project, or empty", "slow": true if it takes more than about 20 seconds}. If there is nothing, say so. I look at the commands before weft runs them.`, "The question about the checks");
  }
  async function proposeRun(list: core.Process[]) {
    const id = project!.id;
    try {
      const { processes } = await core.lookAtRun(id, list); // the scripts behind the commands show too
      if (project?.id !== id) return;
      toCanvas();
      proposed = processes;
    } catch (e) { fail(e); }
  }
  async function propose(list: NonNullable<ReturnType<typeof checkBlock>>, show = true) {
    if (!project) return;
    const id = project.id;
    try {
      const { list: fresh, left: useless } = await core.lookAtChecks(id, list);
      if (project?.id !== id) return;
      if (!fresh.length) {
        if (useless) return sought("weft can't use the checks that your agent proposes: there are too many, or their commands hold characters that can't be seen.");
        return say("These checks are in the Run view already.", true);
      }
      proposedChecks = fresh;
      sought();
      if (show) openLeft("run");
      else if (!leftShown || left !== "run") sought(`Your agent proposes ${fresh.length === 1 ? "a check" : `${fresh.length} checks`}. Look at ${fresh.length === 1 ? "it" : "them"} in the Run view.`);
    } catch (e) {
      fail(e);
    }
  }
  $effect(() => { // it is done
    if (!seeking || !seekThread || seeker) return;
    const { thread } = seeking, by = agents.nameOf(seekThread), here = seeking.project;
    untrack(async () => {
      try {
        const { entries } = await agents.ask<{ entries: Entry[] }>("GET", `/live/thread?id=${thread}`);
        const asked = entries.findLastIndex((e) => e.type === "user" && !!e.text?.startsWith(seekWords));
        if (project?.id !== here || seeking?.thread !== thread || !entries[asked]?.ended) return; // it has not begun yet
        seeking = null;
        const answer = entries.slice(asked + 1);
        const blocks = answer.filter((e) => e.type === "text").flatMap((e) => markdown(e.text ?? "")).filter((b) => b.kind === "code" && b.lang === "weft-checks");
        const list = blocks.flatMap((b) => (b.kind === "code" && checkBlock(b.text)) || []);
        if (list.length) await propose(list, false);
        else if (blocks.length) sought(`weft could not read what ${by} proposes. Its thread shows it.`);
        else if (!answer.some((e) => e.type === "note" && e.text?.startsWith("Stopped."))) sought(`${by} proposes no checks. Its thread says why.`);
      } catch (e) {
        fail(e);
      }
    });
  });

  /** Lets the agent find out how the project starts, or why it does not. What follows the line is for the agent; the thread shows it on demand. */
  async function askToRun(p?: core.Running) {
    if (p && helping) return showFix();
    const how = `nswer with a code block in the language "weft-run" that holds a JSON list with one entry for each command that has to keep running: {"name": "Web app", "command": "npm run dev", "dir": "folder inside the project, or empty", "pages": true if it serves the pages}. If it runs in containers, take a command that stays, such as "docker compose up" without -d, open the port of the pages to this computer, and mount the code, so that a change shows without a new build. I look at the commands before weft runs them.`;
    let text = `Find out how this project starts for development\n\n---\nDon't start it yourself. A${how}`;
    if (p) {
      try {
        const { text: last } = await agents.output(p.id);
        text = `Find out why ${p.name} does not start, and fix it\n\n---\nThe command \`${p.command}\`${p.dir ? ` in ${p.dir}` : ""} ended with code ${p.code}. The end of its output:\n\n\`\`\`\n${last.trim().slice(-4000)}\n\`\`\`\n\nIf the command itself is wrong, a${how}`;
      } catch (e) {
        return fail(e);
      }
      wants = text.split("\n")[0];
    }
    await ask(text, p && "The question about the error");
  }

  // Tools that reload the page by themselves keep what the person did there. For the others weft loads it again.
  const reloads = /\b(npm|pnpm|yarn|bun|bunx|npx|node|vite|next|nuxt|astro|deno|ng)\b/;
  let refreshed = 0;
  let tookUp = 0; // when a page last changed or loaded by itself
  async function hardReloadCanvas() {
    changesReady = false;
    await core.shell?.clearCache?.();
    for (const a of [...canvas.artboards]) loadAgain(a, true);
  }
  async function refreshCss(files: string[]) {
    const active = canvas.frames;
    if (!core.shell || !active.length) return false;
    const results = await Promise.all(active.map((f) =>
      core.shell!.ask(f.name, "swapStyle", files).catch(() => null) as Promise<{ swapped?: number } | null>
    ));
    return results.some((r) => (r?.swapped ?? 0) > 0) && results.every((r) => r !== null);
  }
  /** from: when the work on the files began. A page that changed since then has them already. */
  function refresh(anyway = false, files?: string[], from = Infinity) {
    if (!anyway && files?.length && files.every(isDesign)) return; // the app has nothing of them, and the canvas shows them by itself
    refreshed = Date.now();
    stills.all();
    const projId = project?.id;
    const p = processes.find((x) => x.pages && x.address === canvas.origin);
    const reloadAll = () => {
      const boards = [...canvas.artboards];
      void (core.shell?.clearCache?.() ?? Promise.resolve()).finally(() => {
        if (project?.id !== projId) return;
        if (!anyway && agents.busy) {
          changesReady = true;
          return;
        }
        for (const a of boards) if (canvas.artboards.includes(a)) loadAgain(a);
      });
    };
    const cssOnly = !anyway && !!files?.length && files.every((f) => /\.css$/i.test(f));
    if (cssOnly) {
      changesReady = false;
      void refreshCss(files!).then((swapped) => {
        if (swapped || project?.id !== projId) return;
        if (p && !reloads.test(`${p.command} ${p.means ?? ""}`)) {
          reloadAll();
        } else if (canvas.artboards.length && tookUp < from) {
          changesReady = true;
        }
      });
      return;
    }
    if (anyway || p && !reloads.test(`${p.command} ${p.means ?? ""}`)) {
      changesReady = false;
      reloadAll();
    } else if (canvas.artboards.length && tookUp < from) {
      changesReady = true;
    }
  }
  agents.restored = () => refresh(true);

  function wheel(e: WheelEvent) {
    if ((e.target as HTMLElement).closest("form, .over")) return;
    touched = Date.now();
    e.preventDefault();
    stopGlide();
    byHand = true;
    const r = view.getBoundingClientRect();
    const unit = e.deltaMode === 1 ? 16 : 1;
    if (wheelZooms(e)) cam = model.zoomAt(cam, model.wheelZoom(e.deltaY * unit), e.clientX - r.left, e.clientY - r.top);
    else if (e.shiftKey && !e.deltaX) cam = { ...cam, x: cam.x - e.deltaY * unit };
    else cam = { ...cam, x: cam.x - e.deltaX * unit, y: cam.y - e.deltaY * unit };
  }

  function pan(e: PointerEvent) {
    if (e.button !== 0 && e.button !== 1) return;
    if ((e.target as HTMLElement).closest("button, form")) return;
    stopGlide();
    panning = true;
    byHand = true;
    const from = { px: e.clientX, py: e.clientY, x: cam.x, y: cam.y };
    let due = 0;
    let last: PointerEvent | null = null;
    const apply = () => {
      due = 0;
      if (last) cam = { ...cam, x: from.x + last.clientX - from.px, y: from.y + last.clientY - from.py };
    };
    pull(view!, e, (m) => { last = m; due ||= requestAnimationFrame(apply); }, () => { if (due) { cancelAnimationFrame(due); apply(); } panning = false; touched = Date.now(); });
  }

  let going = $state(false); // to a file
  /** The person chose a file by its name, so they can write in it at once. */
  async function writeIn(path: string) {
    for (let i = 0; i < 40; i++) {
      await new Promise((ok) => setTimeout(ok, 50));
      if (document.querySelector("dialog[open]")) continue;
      const field = facing === "code" && code.path === path && document.querySelector<HTMLElement>(".monaco-editor textarea, .monaco-editor [role=textbox]");
      if (field) return field.focus();
    }
  }
  const goTo = () => { if (project && !home) { picking = calling = false; going = true; } };
  /** Each step of the agent, or the short way again. */
  function details() {
    if (!project || home) return;
    const shown = agentShown && side === "agent" && !settings;
    if (!shown) openSide("agent");
    agents.details = !shown || !agents.details;
  }
  let calling = $state(false); // the list of all commands
  /** What can be done now. The names are those of the list of keys, so each shows its keys. */
  function commands(): Command[] {
    const list: Command[] = [];
    const can = (when: unknown, name: string, icon: string, run: () => void, more = false) => { if (when) list.push({ name, icon, run, more }); };
    const pages = canvas.artboards.length > 0 && !draw.path && !home;
    const inFiles = project && !home;
    can(home, "Open a folder", "folder-opened", () => { chooseFolder().catch(fail); });
    can(inFiles, "Go to a file", "go-to-file", goTo);
    can(inFiles, "Search in files and pages", "search", openSearch);
    can(facing === "code" && code.tab, "Save", "save", () => save());
    can(code.dirty.length, "Save all", "save-all", () => save(true));
    can(inFiles && agents.list.length, "New thread", "sparkle", () => { openSide("agent"); if (agents.agent) tick().then(() => agentPanel?.begin(agents.agent!.id)); });
    can(true, "Add an agent", "hubot", () => openSettings("agents"), agents.list.length > 0);
    can(inFiles, "Write to the agent", "comment", writeToAgent);
    can(inFiles && agents.entries.length, "Details of the agent's work", "list-tree", details);
    can(covered && !home, "Back to the canvas", "browser", toCanvas);
    can(pages, "Choose an element", "inspect", () => { toCanvas(); if (!choosing) setWay("choose"); });
    can(pages && project, "Comment on a page", "comment-discussion", () => { toCanvas(); if (!commenting) setWay("comment"); });
    can(pages, "Show this page", "screen-normal", () => { toCanvas(); zooms[1][2](); });
    can(pages, "Show all pages", "screen-full", () => { toCanvas(); zooms[2][2](); });
    can(draw.path, "Show all artboards", "screen-full", () => { toCanvas(); zooms[2][2](); });
    can(pages || draw.path, "Zoom to 100%", "zoom-in", () => { toCanvas(); zooms[0][2](); });
    can(pages && project, "Undo", "discard", () => { design.undo().then((s) => { if (s) say(s, true); }, fail); });
    can(pages && project, "Redo", "redo", () => { design.redo().then((s) => { if (s) say(s, true); }, fail); });
    can(pages || draw.path && draw.boards.length, "Export", "export", () => { toCanvas(); openExport().catch(fail); });
    can(project, "New terminal", "terminal", () => { newTerminal().catch(fail); });
    can(agents.thread?.files.length, "Review what the agent changed", "check", openReview);
    const chosen = checks?.set && !checks.asks && checks.list.some((c) => c.on);
    const run = Object.values(checks?.last ?? {}).some((r) => r.status === "running");
    can(inFiles && run, "Stop the checks", "debug-stop", () => { core.runChecks(project!.id, false).catch(fail); });
    can(inFiles && chosen && !run, "Run the checks", "checklist", () => { openLeft("run"); core.runChecks(project!.id, true).catch(fail); });
    can(inFiles && !seeker, "Find checks with your agent", "search", askForChecks);
    can(project, "Scheduled tasks", "calendar", () => openSchedules());
    can(agents.entries.length, "Open the thread as Markdown", "file-text", () => bring("thread"));
    can(git.now?.has === "yes", "Change the branch", "git-branch", () => (picking = true));
    can(git.now?.canAsk && git.now.upstream, "Create a pull request", "git-pull-request-create", () => (asking = true));
    can(true, "Left pane", "layout-sidebar-left", () => showPane("left", !leftShown));
    can(project, "Bottom pane", "layout-panel", toggleTerminal);
    can(!home, "Right pane", "layout-sidebar-right", () => showPane("right", !agentShown));
    can(project && !home && roomToList && (agents.list.length || agents.threads.length), "Threads beside the agent", "list-unordered", () => { const shown = !threadsOut; showPane("right", true); showThreads(shown); });
    for (const [to, icon] of [["canvas", "browser"], ["files", "files"], ["images", "file-media"], ["run", "run-all"], ["git", "source-control"]] as [Left, string][]) can(inFiles, `Show ${names[to]}`, icon, () => openLeft(to), true);
    can(inFiles, "Open Trash", "trash", () => openLeft("trash"));
    for (const a of pages ? canvas.artboards : []) can(true, `Show the page ${a.path}`, "browser", () => { byHand = true; toCanvas(); show(a); }, true);
    for (const p of recent) can(true, `Open ${p.name}`, "folder", () => openProject(p.folder), true);
    for (const t of webs.tabs) can(true, `Show the web page ${nameOf(t)}`, "globe", () => bring(`web ${t.id}`), true);
    can(true, "Open a folder", "folder-opened", () => { chooseFolder().catch(fail); });
    can(inFiles, "Close the project", "home", () => { goHome().catch(fail); });
    can(true, "Settings", "settings-gear", settingsByKeys);
    can(true, "Remote control…", "qrcode", () => (remoteQuick = true));
    can(true, "Larger text", "zoom-in", () => textSize(1));
    can(true, "Smaller text", "zoom-out", () => textSize(-1));
    can(chosenSettings.now["look.textSize"] !== 100, "Usual text size", "text-size", () => textSize(0));
    for (const [p, name] of [["look", "Look"], ["canvas", "Canvas"], ["editor", "Code editor"], ["terminal", "Terminal"], ["agents", "Agents"], ["access", "What agents can do"], ["web", "Web"], ["files", "Files"], ["notifications", "Notifications"], ["remote", "Remote"], ["updates", "Updates"]] as [Part, string][]) can(p !== "access" || project, `Settings: ${name}`, "settings-gear", () => openSettings(p), true);
    can(true, "Keyboard shortcuts", "keyboard", () => openSettings("keys"));
    return [...new Map(list.map((c) => [c.name, c])).values()];
  }

  const second = twoKeys();
  /** Save and close, wherever the focus is. In a terminal the keys belong to what runs there. */
  function fileKeys(e: KeyboardEvent) {
    if (!(e.target as HTMLElement).closest("dialog") && e.key === "F6" && !e.ctrlKey && !e.metaKey && !e.altKey) { e.preventDefault(); return toPart(e.shiftKey ? -1 : 1); }
    if ((e.target as HTMLElement).closest(".term, dialog")) return;
    if (second(e, e.timeStamp) || (calling && (e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "s")) { // the editor hears it too, or it would go on waiting for a second key
      e.preventDefault();
      calling = false;
      return openSettings("keys");
    }
    // In the code editor and in fields for code, more keys can follow this one.
    if (e.key.toLowerCase() === "k" && (mac ? e.metaKey && !e.ctrlKey : e.ctrlKey && !e.metaKey) && !e.altKey && !e.shiftKey && !(e.target as HTMLElement).closest(".monaco-editor")) {
      e.preventDefault();
      if (!e.repeat) { calling = !calling; going = picking = false; }
      return;
    }
    if (!(e.ctrlKey || e.metaKey) || e.altKey) return;
    const k = e.key.toLowerCase();
    if (k === "s") save(e.shiftKey);
    else if (k === "w" && !e.shiftKey) closeFile();
    else if (k === "t" && e.shiftKey && project && !home) { code.reopenClosed().then((p) => { if (p) bring("code"); }, fail); }
    else if (k === "p" && !e.shiftKey) goTo();
    else if (k === "," && !e.shiftKey) settingsByKeys();
    else if (k === "j" && e.shiftKey) writeToAgent();
    else if (k === "=" || k === "+") textSize(1);
    else if (k === "-") textSize(-1);
    else if (k === "0") textSize(0);
    else return;
    e.preventDefault(); // so that the menu does not do it once more
    e.stopPropagation();
  }
  function key(e: KeyboardEvent) {
    const target = e.target as HTMLElement;
    if (target.closest("textarea, select, .term, .monaco-editor")) return;
    const input = target.closest("input");
    if (input && !(e.key === "Escape" && input.type === "range")) return;
    if (document.querySelector("dialog[open]")) return; // it lies over all of this
    if (covered) { // what can't be seen does not change
      if (e.key === "Escape" && (facing === "review" || facing === "changes") && (document.activeElement === document.body || view.closest("main")?.contains(document.activeElement))) shut(facing);
      return;
    }
    if (draw.path) return drawKey(e);
    if (e.key === "Enter" && commenting) { e.preventDefault(); collecting = e.shiftKey; return markHere(e.shiftKey); }
    if (e.key === "Escape") {
      if (approved && (editing || proposed)) { proposed = null; editing = false; }
      else if (sketchingKey !== null) sketchingKey = null;
      else if (turnShots.on) turnShots.on = false;
      else if (choosing || moving || commenting) setWay("use");
      else design.none();
      return;
    }
    if ((e.ctrlKey || e.metaKey) && !e.altKey && (/^z$/i.test(e.key) || /^y$/i.test(e.key) && !mac) && project && !home) {
      e.preventDefault();
      (e.shiftKey || /^y$/i.test(e.key) ? design.redo() : design.undo()).then((s) => { if (s) say(s, true); }, fail);
      return;
    }
    if (e.key === "F2" && design.id && agentShown) {
      side = "design";
      tick().then(() => { const f = document.querySelector<HTMLTextAreaElement>("#words"); f?.focus(); f?.select(); });
      return;
    }
    // What the person types into a page is never a tool. weft can see such keys when it hands them on.
    const letter = document.activeElement?.tagName !== "IFRAME" && !e.ctrlKey && !e.metaKey && !e.altKey && !e.shiftKey && ({ v: "use", s: "choose", h: "move", c: "comment" } as Record<string, Way>)[e.key.toLowerCase()];
    if (letter) {
      if (letter !== way) setWay(letter);
      return;
    }
    if (e.code === "Space" && !(e.target as HTMLElement).closest("button")) {
      spaceHeld = true;
      e.preventDefault();
    } else if (e.shiftKey && e.code === "Digit1") zooms[2][2]();
    else if (e.shiftKey && e.code === "Digit2") zooms[1][2]();
  }

  function drawKey(e: KeyboardEvent) {
    const cmd = e.ctrlKey || e.metaKey;
    const k = e.key.toLowerCase();
    const step = e.shiftKey ? 10 : 1;
    const inTree = !!(e.target as HTMLElement).closest("[role=tree]");
    const tool = !cmd && !e.altKey && !e.shiftKey && ({ v: "select", h: "hand", f: "frame", r: "box", o: "round", t: "text" } as const)[k];
    const arrow = !cmd && !inTree && ({ ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] } as Record<string, [number, number]>)[e.key];
    if (tool) { if (!draw.locked || tool === "select" || tool === "hand") draw.tool = tool; }
    else if (cmd && !e.altKey && (k === "z" || (k === "y" && !mac))) { if (e.shiftKey || k === "y") draw.redo(); else draw.undo(); }
    else if (cmd && k === "d") draw.double();
    else if (cmd && k === "a") draw.choose(draw.one && !draw.isBoard(draw.one) ? draw.inside(draw.one.parentElement!) : draw.one ? draw.inside(draw.one) : draw.boards);
    else if (cmd) return;
    else if (e.key === "Escape") { if (draw.tool !== "select") draw.tool = "select"; else draw.choose(draw.one && !draw.isBoard(draw.one) ? [draw.one.parentElement!] : []); }
    else if (e.key === "Delete" || e.key === "Backspace") draw.remove();
    else if (arrow && draw.chosen.length && !draw.locked) draw.nudge(arrow[0] * step, arrow[1] * step);
    else if (e.key === "Enter" && !(e.target as HTMLElement).closest("button") && draw.one) { if (draw.isText(draw.one)) draw.write(draw.one); else if (draw.inside(draw.one)[0]) draw.choose([draw.inside(draw.one)[0]]); }
    else if (e.code === "BracketRight") draw.order(1, e.shiftKey);
    else if (e.code === "BracketLeft") draw.order(-1, e.shiftKey);
    else if (e.shiftKey && e.code === "Digit1") draw.fit();
    else if (e.shiftKey && e.code === "Digit2") draw.fit(draw.chosen.length ? draw.chosen : undefined);
    else if (e.code === "Space" && !(e.target as HTMLElement).closest("button")) spaceHeld = true;
    else return;
    e.preventDefault();
  }

  const mac = /Mac/.test(navigator.platform);
  let full = $state<HTMLElement>(); // says that a page fills the screen
  let fullFor = 0;
  let zooming = $state(false); // the menu
  const zooms = $derived<[string, string, () => void][]>(draw.path ? [
    ["Zoom to 100%", "", () => draw.zoom(1 / draw.cam.z, view.clientWidth / 2, view.clientHeight / 2)],
    ["What is chosen", "Shift+2", () => draw.fit(draw.chosen.length ? draw.chosen : undefined)],
    ["All artboards", "Shift+1", () => draw.fit()],
  ] : [
    ["Zoom to 100%", "", () => {
      const a = canvas.artboards.find((b) => b.id === active) ?? canvas.artboards[0];
      if (a) byItself(() => { cam = { z: 1, x: Math.round(Math.max(24 - a.x, (view.clientWidth - model.WIDTH) / 2 - a.x)), y: Math.round(24 - a.y) }; });
      else zoomBy(1 / cam.z);
    }],
    ["This page", "Shift+2", () => byItself(() => look(canvas.artboards.filter((a) => a.id === active)))],
    ["All pages", "Shift+1", () => byItself(() => look(canvas.artboards))],
  ]);
  const byItself = (go: () => void) => { byHand = true; go(); };
  const focused = (node: HTMLElement) => node.focus();
  const first = (node: HTMLElement) => node.querySelector<HTMLElement>("button")?.focus();
  /** The menu shuts when the person goes on somewhere else, a page of the app included. */
  const goesOn = (menu: HTMLElement) => {
    const parent = menu.parentElement;
    const shut = (e: Event) => { if (e.target === window || !parent?.contains(e.target as Node)) zooming = false; };
    const left = (e: FocusEvent) => { if (e.relatedTarget && !parent?.contains(e.relatedTarget as Node | null)) zooming = false; };
    addEventListener("pointerdown", shut, true);
    addEventListener("blur", shut);
    parent?.addEventListener("focusout", left);
    return { destroy: () => { removeEventListener("pointerdown", shut, true); removeEventListener("blur", shut); parent?.removeEventListener("focusout", left); } };
  };
  function menuKeys(e: KeyboardEvent) {
    const all = [...(e.currentTarget as HTMLElement).querySelectorAll<HTMLElement>("button")];
    const at = all.indexOf(document.activeElement as HTMLElement);
    if (e.key === "Escape") { zooming = false; view.closest("main")?.querySelector<HTMLElement>(".percent")?.focus(); }
    else if (e.key === "ArrowDown" || e.key === "ArrowUp") all[(at + (e.key === "ArrowDown" ? 1 : all.length - 1)) % all.length]?.focus();
    else return;
    e.preventDefault();
    e.stopPropagation();
  }

  function zoomBy(f: number) {
    byHand = true;
    glide();
    cam = model.zoomAt(cam, f, view.clientWidth / 2, view.clientHeight / 2);
  }

  const FEW = 8;
  let allMore = $state(false); // of the pages that are not on the canvas
  /** The name of a page's file. Frameworks call many files page.tsx, so their folder comes along. */
  const fileOf = (path: string) => { const f = sources[path] ?? ""; return f.split("/").slice(/(^|\/)(\+?page|index)\.\w+$/.test(f) && f.includes("/") ? -2 : -1).join("/"); };
  // Where an agent works now, and which pages show what waits for a review.
  const doing = $derived.by(() => { const t = agents.busy ? agents.entries.findLast((e) => e.tool)?.tool : undefined; return t && ["pending", "in_progress"].includes(t.status) ? inProject(t.diffs?.[0]?.path ?? t.files?.[0]?.path ?? "") : ""; });
  const artboardsById = $derived(new Map(canvas.artboards.map((a) => [a.id, a])));
  const worked = $derived.by(() => {
    const busyPaths = new Set<string>();
    for (const t of agents.threads) {
      if ((t.status === "working" || t.status === "asking") && given[t.id]) busyPaths.add(given[t.id]);
    }
    const out: number[] = [];
    for (const f of canvas.frames) {
      const p = artboardsById.get(f.artboard)?.path;
      if ((hands.pages[f.name] && !hands.pages[f.name].taken) || (p && busyPaths.has(p)) || (doing && p && sources[p] === doing)) out.push(f.artboard);
    }
    return out;
  });
  // With many pages, the small ones rest: a picture is in their place.
  let pointed = $state(""); // the page that the pointer went to
  const everyone = $derived(taking || closeUp || choosing || altHeld || commenting); // any page may be needed
  const canMeasure = $derived(choosing || commenting || (side === "design" && agentShown));
  const measuring = $derived(altHeld && !taking && !mark && canMeasure);
  const spacing = $derived.by(() => {
    if (!measuring || !design.over) return null;
    const o = design.over;
    const selected = design.id && design.frame === o.frame ? design.boxes.find((b) => b.id === design.id) ?? null : null;
    const target = referenceRect(o.box, selected, o.parentBox);
    return target ? measureSpacing(o.box, target, 1) : null;
  });
  const seen = () => {
    const v = view?.getBoundingClientRect();
    const workedSet = new Set(worked);
    return { view: v, calm: !!v && !gliding && !panning && !home && Date.now() - touched > 700, pages: canvas.frames.flatMap((f) => {
      const a = artboardsById.get(f.artboard);
      return a ? [{ name: f.name, needed: everyone || a.id === active || f.name === pointed || f.name === design.frame && !!design.id || lit.has(f.name) || workedSet.has(a.id) || !!hands.pages[f.name] || !!fell[f.name] || !since[f.name] || !!marksOn(f.name, f.path).length,
        x: (v?.left ?? 0) + cam.x + a.x * cam.z, y: (v?.top ?? 0) + cam.y + a.y * cam.z, width: model.WIDTH * cam.z, height: model.HEIGHT * cam.z }] : [];
    }) };
  };
  const stills = new Stills({ look: seen, capture: async (r) => (await core.shell?.capture(r)) ?? null });
  $effect(() => stills.start());
  let settleDue = 0;
  $effect(() => {
    void [canvas.frames, artboardsById, everyone, active, pointed, design.frame, design.id, lit, worked, hands.pages, fell, since, draft.marks, cam, viewWide, viewHigh];
    settleDue ||= requestAnimationFrame(() => {
      settleDue = 0;
      const { pages } = seen();
      untrack(() => stills.settle(pages));
    });
    return () => { if (settleDue) { cancelAnimationFrame(settleDue); settleDue = 0; } };
  });

  const waiting = $derived(new Set((agents.thread?.files ?? []).map((f) => inProject(f.path))));
  // The height of a page's name in the window, if it is in sight.
  const nameAt = (a: model.Artboard | undefined) => {
    if (!a) return null;
    const { x, y } = threads.at.view;
    const [left, high] = [cam.x + a.x * cam.z, cam.y + a.y * cam.z - (model.GAP_Y * cam.z < 26 ? 2 + (model.GAP_Y * cam.z - 2) / 2 : 16)];
    return left > viewWide - 40 || left + model.WIDTH * cam.z < 0 || high < 8 || high > viewHigh - 4 ? null : { x: x + left, y: Math.round(y + high) };
  };
  const light = $derived.by(() => {
    if (home || taking || closeUp) return null;
    if (facing === "canvas" && left === "canvas" && !draw.path) { const n = nameAt(artboardsById.get(active)); return n && n.x > threads.at.view.x + 16 ? threads.toPage(n.y, n.x - 8) : null; }
    if ((facing === "code" || facing === "changes") && ["files", "git", "search"].includes(left)) return threads.toPage(threads.at.view.y + 20, threads.at.view.x + 9);
    return null;
  });
  const pink = $derived.by(() => {
    if (home || taking || closeUp || !agentShown || side !== "agent") return [];
    if (facing === "review" && threads.at.edits !== null && agents.thread?.files.length) return [threads.toAgent(threads.at.edits, threads.at.view.y + 64, threads.at.view.x + threads.at.view.width - 8)];
    if (facing !== "canvas" || draw.path || threads.at.end === null || !agents.busy) return [];
    // One thread for a row of pages, from the first of them.
    const rows = new Map<number, number>();
    for (const id of worked) { const n = nameAt(artboardsById.get(id)); if (n) rows.set(n.y, Math.min(n.x, rows.get(n.y) ?? Infinity)); }
    return [...rows].map(([y, x]) => threads.toAgent(threads.at.end!, y, Math.max(x, threads.at.view.x), threads.at.asks ? undefined : 20.5)); // what it asks has no thread of its own to go on in
  });

  const checkPill = $derived.by(() => {
    if (!checks?.set || checks.asks) return null;
    const active = checks.list.filter((c) => c.on);
    if (!active.length) return null;
    const states = active.map((c) => ({ name: c.name, status: checks!.last[c.id]?.status ?? "" }));
    if (states.some((s) => s.status === "running")) return { kind: "working" as const, name: `Checking ${states.find((s) => s.status === "running")!.name}`, status: "" };
    const failedList = states.filter((s) => s.status === "failed");
    if (failedList.length) return { kind: "failed" as const, name: failedList.length === 1 ? failedList[0].name : `${failedList.length} checks`, status: "failed" };
    if (states.every((s) => s.status === "passed")) return { kind: "done" as const, name: active.length === 1 ? active[0].name : `${active.length} checks`, status: "passed" };
    return null;
  });

  function reloadArtboard(a: model.Artboard) {
    const projId = project?.id;
    void (core.shell?.clearCache?.() ?? Promise.resolve()).finally(() => {
      if (project?.id === projId && canvas.artboards.includes(a)) loadAgain(a, true);
    });
  }
  const both = (a: model.Artboard) => `${a.title ? `${a.path}\n${a.title}` : a.path}\nLeft/Right arrows for page actions`;
  const elsewhere = (a: model.Artboard) => {
    const f = canvas.frames.find((x) => x.artboard === a.id);
    if (!f) return "";
    const cur = model.pageKey(f.address, canvas.routes, a.path.includes("?") ? "exact" : "path");
    if (cur === a.path) return "";
    const u = URL.parse(f.address);
    return u ? u.pathname + u.search : f.path;
  };
</script>

<svelte:document onkeydowncapture={(e) => { if (["Enter", " ", "Escape"].includes(e.key)) keepFocus(); }} onfullscreenchange={() => { const el = document.fullscreenElement; if (el?.tagName === "IFRAME") { full?.showPopover(); clearTimeout(fullFor); fullFor = window.setTimeout(() => full?.hidePopover(), 6000); } else full?.hidePopover(); }} />
<!-- A page can look like anything when it has the whole screen. -->
<p class="full" popover="manual" role="status" bind:this={full}>{canvas.origin.replace(/^https?:\/\//, "")} is in full screen. Press Esc to leave.</p>
{#snippet ideas(path: string)}<Ideas {path} project={project!.id} fresh={[saves, agents.look, agents.busy]} busy={agents.busy || sendingArtifact} onopen={showIdea} onbuild={buildIdea} />{/snippet}
{#snippet largeIdeas(path: string)}<Ideas {path} project={project!.id} fresh={[saves, agents.look, agents.busy]} busy={agents.busy || sendingArtifact} large onopen={showIdea} onbuild={buildIdea} />{/snippet}
<svelte:window bind:innerWidth={wide} bind:innerHeight={high} onkeydowncapture={(e) => { if (!e.shiftKey) collecting = false; fileKeys(e); }} onbeforeunload={(e) => { if (!drafts.now()) e.preventDefault(); }} onkeydown={(e) => { altHeld = e.key === "Alt" && !e.ctrlKey && !e.metaKey; key(e); }} onkeyup={(e) => { if (e.code === "Space") spaceHeld = false; if (e.key === "Shift") collected(); if (e.key === "Alt") { altHeld = false; e.preventDefault(); } }} onblur={() => { collecting = false; code.left("window"); spaceHeld = false; if (!document.hasFocus()) altHeld = false; }} />

{#snippet where()}
  <form onsubmit={openAddress}>
    <label class="sr" for="address">Address of your running app</label>
    <input id="address" bind:value={address} placeholder={app ? "Add a page, such as /about" : (home ? "Address of a running app" : "Such as localhost:3000")} spellcheck="false" autocomplete="off" />
    <button class="go" class:gone={!address.trim() && (home || canvas.artboards.length > 0)} disabled={!address.trim()}>{canvas.artboards.length ? "Add page" : "Open"}</button>
  </form>
{/snippet}
{#snippet zoomMenu(z: number)}
  <div class="zoom"><button class="percent" aria-label="Zoom, {Math.round(z * 100)}%" title="Zoom and move" aria-haspopup="menu" aria-expanded={zooming} onclick={() => (zooming = !zooming)}>{Math.round(z * 100)}%</button>
    {#if zooming}<div class="drop" role="menu" tabindex="-1" use:first use:goesOn onkeydown={menuKeys}>
      {#each zooms as [name, keys, go] (name)}<button role="menuitem" onclick={() => { zooming = false; go(); }}><span>{name}</span><small>{keys}</small></button>{/each}
      <p>Hold Space and drag to move.<br />{mac ? "⌘" : "Ctrl"} and the wheel to zoom.</p></div>{/if}</div>
{/snippet}

{#snippet lines(behind: boolean)}
  {@const v = threads.at.view}
  <svg class="threads" class:paneMoves class:gliding class:outside={!behind && facing === "canvas"} style:--hole={behind ? undefined : `path(evenodd, "M0 0H9999V9999H0ZM${v.x} ${v.y}h${v.width}v${v.height}h${-v.width}Z")`} aria-hidden="true" width="100%" height="100%" viewBox={behind ? `${v.x} ${v.y} ${v.width} ${v.height}` : undefined} preserveAspectRatio="none">
    {#each [light, ...pink] as t, i (i)}{#if t}{#if !behind && t.seam}<path class="cut" d={t.seam} /><path class="cut" d={"out" in t ? `M${t.out} ${t.y}h6` : `M${threads.at.right - 6.5} ${t.y}h6`} style:stroke-width="10" />{/if}<path class:agent={i > 0} class:waits={i > 0 && facing === "review"} d={t.d} />{/if}{/each}
  </svg>
{/snippet}

<div class="weft" use:threads.weave use:strips bind:this={cloth} class:win={core.shell?.platform === "win32"} class:mac={core.shell?.platform === "darwin" && !nativeFull} style:grid-template-columns="53px {leftShown ? size("left") : 0}px minmax(0, 1fr) {agentShown ? rightWide : 0}px">
  <header class:mac-title={core.shell?.platform === "darwin" && !nativeFull}>{#if ready && !home}<button class="icon at" aria-label="Home" title="Home. What runs here stops." disabled={busy} onclick={goHome}><i aria-hidden="true" class="codicon codicon-home"></i></button>{/if}{#if core.shell?.platform === "win32"}<div class="menu-of" class:beside={ready && !home}><TitleMenu /></div>{/if}<h1 title={project?.name ?? undefined}>{project?.name ?? "weft"}</h1><div class="panes">
    <button class="icon" aria-label="Left pane" title="Left pane (Ctrl+B)" aria-pressed={leftShown} onclick={() => showPane("left", !leftShown)}><i aria-hidden="true" class="codicon codicon-layout-sidebar-left{leftShown ? '' : '-off'}"></i></button>
    <button class="icon" aria-label="Bottom pane" title="Bottom pane (Ctrl+J)" aria-pressed={terminalShown} disabled={!project} onclick={toggleTerminal}><i aria-hidden="true" class="codicon codicon-layout-panel{terminalShown ? '' : '-off'}"></i></button>
    <button class="icon" aria-label="Right pane" title="Right pane (Ctrl+Alt+B)" aria-pressed={agentShown} disabled={home} onclick={() => showPane("right", !agentShown)}><i aria-hidden="true" class="codicon codicon-layout-sidebar-right{agentShown ? '' : '-off'}"></i></button>
  </div></header>

  <nav aria-label="Views">
    <button aria-label="Pages and layers" title="Pages and layers" aria-pressed={leftShown && left === "canvas"} onclick={() => rail("canvas")}><i aria-hidden="true" class="codicon codicon-browser"></i></button>
    <button aria-label="Files" title="Files" aria-pressed={leftShown && left === "files"} disabled={!project && !home} onclick={() => rail("files")}><i aria-hidden="true" class="codicon codicon-files"></i></button>
    <button aria-label="Search" title="Search (Ctrl+Shift+F)" aria-pressed={leftShown && left === "search"} disabled={!project && !home} onclick={() => (leftShown && left === "search" ? showPane("left", false) : openSearch())}><i aria-hidden="true" class="codicon codicon-search"></i></button>
    <button aria-label="Images" title="Images" aria-pressed={leftShown && left === "images"} disabled={!project && !home} onclick={() => rail("images")}><i aria-hidden="true" class="codicon codicon-file-media"></i></button>
    <button aria-label="Run{own.some(failed) ? ', something failed' : ''}" title="Run" aria-pressed={leftShown && left === "run"} disabled={!project && !home} onclick={() => rail("run")}><i aria-hidden="true" class="codicon codicon-run-all"></i>{#if own.some(failed)}<span class="badge bad"></span>{/if}</button>
    <button aria-label="Source Control{git.count ? `, ${git.count} changed` : ''}" title="Source Control{git.count ? `, ${git.count} changed` : ''}" aria-pressed={leftShown && left === "git"} disabled={!project && !home} onclick={() => rail("git")}><i aria-hidden="true" class="codicon codicon-source-control"></i></button>
    <button aria-label="Trash{trashCount ? `, ${trashCount} ${trashCount === 1 ? 'item' : 'items'}` : ''}" title="Trash{trashCount ? ` (${trashCount})` : ''}" aria-pressed={leftShown && left === "trash"} disabled={!project && !home} onclick={() => rail("trash")}><i aria-hidden="true" class="codicon codicon-trash"></i></button>
    <span class="space"></span>
    <button aria-label="Settings{newer ? `, version ${newer} of weft is there` : ''}" title={newer ? `Settings. Version ${newer} of weft is there` : "Settings"} aria-pressed={settings} onclick={() => (settings ? shutSettings() : openSettings(newer ? "updates" : undefined))}><i aria-hidden="true" class="codicon codicon-settings-gear"></i>{#if newer}<span class="badge"></span>{/if}</button>
  </nav>
  <aside class:shut={!leftShown} inert={!leftShown} aria-hidden={!leftShown} style:width="{size("left")}px" aria-label={names[left]} bind:this={list} use:keepPlace={project ? `${project.id} ${left}` : ""}>
    {#if left === "files" && project}
      {#key project.id}<Files {code} kinds={git.kinds} drawn={draw.path} project={project.name} folder={project.folder} fresh={[saves, agents.look, agents.busy]} onopen={openFile} ongoto={goTo} onwrote={wrote} onerror={fail} onnote={say} onreveal={canReveal ? revealPath : undefined} ongone={(n) => (trashCount = n)} />{/key}
    {:else if left === "search" && project}
      {#key project.id}<SearchView {search} focus={searches} fresh={[built, saves, agents.look, agents.busy]} onopen={openFile} onpage={(f, id) => showOnPage(f, id).catch(fail)} onerror={fail} onnote={say} />{/key}
    {:else if left === "images" && project}
      {#key project.id}<Images project={project.id} first={picture0} fresh={[built, saves, agents.look, agents.busy]} pages={async (name) => (await everyPage<number[]>("pictures", name)).flatMap(({ frame, path, value }) => value.slice(0, 1).map((id) => ({ frame, path, id })))}
        onopen={openFile} onpage={(f, id) => showOnPage(f, id).catch(fail)} onask={askAboutFile} onwrote={wrote} onerror={fail} onnote={say} />{/key}
    {:else if left === "run" && project}
      <RunView helper={helping ? fixer : ""} processes={own} {busy} onrestart={(id) => act(core.restart(id))} onstop={(id) => act(core.stop(id))} onshow={(id) => { chosen = id; useTerminal(true); }} onfix={(p) => askToRun(p)} onedit={() => (editing = true)}
        {checks} bind:proposed={proposedChecks} bind:chosen={chosenChecks} {seeker} onseek={askForChecks} onchecks={setChecks} oncheck={(on) => core.runChecks(project!.id, on).catch(fail)} onerror={fail} />
    {:else if left === "git" && project}
      {#key project.id}<SourceControl {git} agent={agents.agent?.id ?? ""} unsaved={code.dirty.map((t) => t.path)} shown={shownDiff} onshow={(d) => { diffTab = d; bring("changes"); }} onopen={openChanged}
        onrequest={() => (asking = true)} onsolve={askToSolve} typing={committing} onagent={() => openSettings("agents")} onerror={fail} onnote={say} />{/key}
    {:else if left === "trash" && project}
      {#key project.id}<TrashView {code} project={project.name} fresh={[saves, git.thrown, agents.look, agents.busy]} onwrote={wrote} onerror={fail} onnote={say} oncount={(n) => (trashCount = n)} />{/key}
    {:else}
    {#if home}
    <h2>{names[left]}</h2>
    <p>{nothing[left]}</p>
    <button class="go wide" disabled={busy} onclick={chooseFolder}>Open a folder</button>
    {#if projects.length}<h2 class="next">Recent folders</h2>{/if}
    {#each recent as p (p.id)}
      <button class="row" title={p.folder} disabled={busy} onclick={() => openProject(p.folder)}><i aria-hidden="true" class="codicon codicon-folder"></i><span>{p.name}</span></button>
    {/each}
    {:else}
    <div class="title"><h2>Pages</h2>{#if canvas.origin}<button class="icon" aria-label="Add a page" title="Add a page" aria-expanded={adding !== null} onclick={() => (adding = adding === null ? "" : null)}><i aria-hidden="true" class="codicon codicon-add"></i></button>{/if}</div>
    {#if adding !== null && canvas.origin}<form class="add" onsubmit={(e) => { e.preventDefault(); if (!adding?.trim()) return; const path = model.asPath(adding); if (!path) return void setProblem("That is the address of an app. Type it above the canvas. A page looks like /about."); problem = ""; adding = null; addPath(path); }}>
      <input use:focused aria-label="Path of the page" placeholder="/path" spellcheck="false" autocomplete="off" bind:value={adding} onkeydown={(e) => { if (e.key === "Escape") { e.stopPropagation(); adding = null; } }} /></form>{/if}
    {#each canvas.artboards as a (a.id)}
      <button class="row page" class:on={a.id === active && !draw.path} aria-current={a.id === active && !draw.path ? "page" : undefined} class:knot={!draw.path} title={both(a)} onclick={() => { draw.close(); toCanvas(); show(a); }}>
        <span class="m">{a.path}</span>{#if fate(a)}<small>{says[fate(a)]}</small>{:else if worked.includes(a.id)}<State is="working" />{:else if waiting.has(sources[a.path])}<State is="review" />{:else if sources[a.path]}<span class="from">{fileOf(a.path)}</span>{/if}
      </button>
    {:else}
      <p>The pages of your app appear here.</p>
    {/each}
    {#if canvas.more.length}<h3>Not on the canvas</h3>{/if}
    {#each allMore || canvas.more.length <= FEW + 2 ? canvas.more : canvas.more.slice(0, FEW) as p (p.path)}
      <button class="row more" title="Put {p.path} on the canvas" onclick={() => { byHand = true; draw.close(); toCanvas(); show(model.addPage(canvas, p.address)); }}><span class="m">{p.path}</span><i aria-hidden="true" class="codicon codicon-add"></i></button>
    {/each}
    {#if canvas.more.length > FEW + 2}<button class="row link" aria-expanded={allMore} onclick={() => (allMore = !allMore)}><span>{allMore ? "Show fewer" : `Show all ${canvas.more.length}`}</span></button>{/if}
    {#if project}
      <Designs {designs} path={draw.path} onopen={openDesign} onnew={makeDesign} onrename={renameDesign} />
    {/if}
    {#if draw.path}
      <h2 class="next">Layers of {draw.path.slice(draw.path.lastIndexOf("/") + 1).replace(/\.weft$/i, "")}</h2>
      <DrawLayers {draw} />
    {:else if design.layers.length}
      <!-- The list of the page before stays until the new one is read. -->
      {@const on = artboardsById.get(canvas.frames.find((f) => f.name === design.frame)?.artboard ?? 0)?.path ?? "/"}
      <h2 class="next cut" title={on}>Layers of <span class="m">{on}</span></h2>
      <div inert={design.frame !== front}><Layers {design} onchoose={(id) => { toCanvas(); pick(design.frame, id).catch(fail); }} /></div>
    {/if}
    {/if}
    {/if}
  </aside>
  <div class="bar-of" style:left="{31 + (leftShown ? size("left") : 0)}px">{#if leftShown}<Thumb of={list} fresh={left} />{/if}</div>

  <main>
    <OpenTabs {home} {code} files={fileTabs} front={facing} canvas={home ? { name: "Welcome", icon: "home" } : { name: "Canvas", icon: draw.path ? "symbol-color" : "browser" }} artifact={home ? undefined : { count: artifacts.length, needsFeedback: artifactNeedsFeedback }} others={otherTabs} webs={webs.tabs} tasks={{ ...taskNames, ...viewNames }} onfront={bring} onclose={shut} onfile={(p) => { if (isDesign(p) && p !== draw.path && git.kinds.get(p) !== "conflict") openDesign(p); else { code.path = p; bring("code"); } }} folder={project?.folder ?? ""} onreveal={canReveal ? revealPath : undefined} onnote={say} onerror={fail} />
    {#if draw.path}<div class="bar" class:behind={covered}>
      {#if canvas.artboards.length}<button class="back" title="Back to the app" onclick={() => draw.close()}><i aria-hidden="true" class="codicon codicon-arrow-left"></i>App</button>{:else}<button class="back" title="Close the design. It stays in the project." onclick={() => draw.close()}><i aria-hidden="true" class="codicon codicon-close"></i>Close</button>{/if}
      <span class="file" title={draw.path}>{draw.path}</span><span class="says" role="status">{drawn?.state ? "" : drawn?.dirty ? "Saving" : "Saved"}</span>
      <span class="space"></span>
      <button class="icon" aria-label="Show the code of the design" title="Show the code" onclick={() => { code.path = draw.path; bring("code"); }}><i aria-hidden="true" class="codicon codicon-code"></i></button>
      <button class="icon slim" aria-label="Zoom out" title="Zoom out" onclick={() => draw.zoom(1 / 1.25, view.clientWidth / 2, view.clientHeight / 2)}><i aria-hidden="true" class="codicon codicon-zoom-out"></i></button>
      {@render zoomMenu(draw.cam.z)}
      <button class="icon slim" aria-label="Zoom in" title="Zoom in" onclick={() => draw.zoom(1.25, view.clientWidth / 2, view.clientHeight / 2)}><i aria-hidden="true" class="codicon codicon-zoom-in"></i></button>
      <button class="icon" aria-label="Show all artboards" title="Show all artboards (Shift+1)" onclick={() => draw.fit()}><i aria-hidden="true" class="codicon codicon-screen-full"></i></button>
      <button class="icon" aria-label="Export" title="Export (Ctrl+Shift+E)" disabled={!draw.boards.length} onclick={() => openExport().catch(fail)}><i aria-hidden="true" class="codicon codicon-export"></i></button>
    </div>{:else if !home}<div class="bar" class:behind={covered}>
      {@render where()}
      {#if checkPill}<button class="check-pill" class:bad={checkPill.kind === "failed"} title="Open Run and checks" onclick={() => openLeft("run")}><State is={checkPill.kind} /><span class="cname">{checkPill.name}</span>{#if checkPill.status}<span class="cstate">{checkPill.status}</span>{/if}</button>{/if}
      <span class="space"></span>
      {#if turnShots.pair}<button class="overlay-btn" aria-pressed={turnShots.on} title="Compare before and after the last turn" onclick={() => { if (!turnShots.on) turnShots.mode = "split"; turnShots.on = !turnShots.on; }}><i aria-hidden="true" class="codicon codicon-diff"></i><span>Compare</span></button>{/if}
      <button class="icon slim" aria-label="Zoom out" title="Zoom out" onclick={() => zoomBy(1 / 1.25)}><i aria-hidden="true" class="codicon codicon-zoom-out"></i></button>
      {@render zoomMenu(cam.z)}
      <button class="icon slim" aria-label="Zoom in" title="Zoom in" onclick={() => zoomBy(1.25)}><i aria-hidden="true" class="codicon codicon-zoom-in"></i></button>
      <button class="icon" aria-label="Show all pages" title="Show all pages (Shift+1)" onclick={() => byItself(() => look(canvas.artboards))}><i aria-hidden="true" class="codicon codicon-screen-full"></i></button>
      <button class="icon" aria-label="Export" title="Export (Ctrl+Shift+E)" disabled={!canvas.artboards.length} onclick={() => openExport().catch(fail)}><i aria-hidden="true" class="codicon codicon-export"></i></button>
    </div>{/if}
    <div class="notes" bind:clientHeight={notesHigh}><Bars {bars} {busy} /></div>
    {#if !home && !draw.path && !covered && turnShots.on && turnShots.pair}
      <div class="overlay-strip" inert={appHidden} role="region" aria-label="Before and after the last turn">
          <span class="overlay-path" title="Comparing {turnShots.pair.path}">{turnShots.pair.path}</span>
          <div class="seg" role="group" aria-label="Turn comparison mode">
            {#each turnModes as [m, label] (m)}<button aria-pressed={turnShots.mode === m} onclick={() => (turnShots.mode = m)}>{label}</button>{/each}
          </div>
          {#if turnShots.mode === "split"}<input class="slider" type="range" min="0" max="100" aria-label="Split position" style:--at="{turnShots.split}%" bind:value={turnShots.split} />{/if}
          {#if turnShots.mode === "diff" && turnShots.changed !== null}<span class="px-count">{turnShots.changed === 0 ? "No visual change" : `${turnShots.changed.toLocaleString()} px`}</span>{/if}
          <button class="send-back" disabled={sendingDiff || turnShots.diffChanged === 0} title={turnShots.diffChanged === 0 ? "No visual change detected" : "Attach diff image to the composer"} onclick={() => sendRegression().catch(fail)}>Send diff to agent</button>
          <button class="icon" aria-label="Close comparison" title="Close comparison" onclick={() => (turnShots.on = false)}><i aria-hidden="true" class="codicon codicon-close"></i></button>
      </div>
    {/if}

    <!-- svelte-ignore a11y_no_static_element_interactions -->
    <div class="view" class:closeUp class:grab={spaceHeld || moving} class:panning bind:this={view} bind:clientWidth={viewWide} bind:clientHeight={viewHigh} onwheel={wheel} onpointerdown={pan}>
      {#if project && (!approved || proposed || editing)}
        <div class="empty" inert={appHidden}>{#key project.id + JSON.stringify(proposed ?? plan)}<RunCard name={project.name} plan={proposed ?? plan} from={proposed ? "agent" : editing ? "you" : "weft"} {changedScripts} {busy} onagent={() => askToRun()} oncancel={approved ? () => { proposed = null; editing = false; } : undefined} onrun={async (list) => { [panel, untouched] = [true, true]; if (await act(core.run(project!.id, list))) { proposed = null; editing = false; } else if (proposed) proposeRun(list.map((p) => ({ ...p, typed: undefined }))); }} />{/key}</div>
      {:else if !canvas.artboards.length && project}
        <div class="empty" inert={appHidden}>
          {#if own.some(failed)}{@const bad = own.find(failed)!}
            {#if helping}
            <h2>{fixer} is looking at why {project.name} did not start</h2>
            <p>What it finds and changes is in the agent's pane.</p>
            <div class="two"><button class="second" onclick={() => agents.stop(fixing!.thread).catch(fail)}>Stop</button></div>
            {:else}
            <h2>{fixing ? `${fixer} is done` : `${project.name} did not start`}</h2>
            <p>{fixing ? `Read what it says, then start ${project.name} again.` : bad.problem || `${bad.name} ended with code ${bad.code}. ${terminalShown ? "The terminal below" : "Its terminal"} says why.`}</p>
            <div class="two"><button class="go" disabled={busy} onclick={() => startAgain()}>Start again</button>{#if !fixing}<button class="second" onclick={() => askToRun(bad)}>Let the agent fix it</button>{/if}</div>
            {/if}
            {#if !terminalShown}<button class="plain" onclick={() => { chosen = bad.id; useTerminal(true); }}>Show the terminal</button>{/if}
            <button class="plain" onclick={() => (editing = true)}>Change the commands</button>
          {:else if own.every((p) => p.status === "ended")}
            <h2>{project.name} is stopped</h2>
            <p>Its pages come back when it runs.</p>
            <button class="go" disabled={busy} onclick={() => act(core.restart())}>Start</button>
          {:else}
            {#key project.id}<Starting name={project.name} installing={own.some((p) => p.status === "setup")} stage={own.find((p) => p.pages && p.stage)?.stage ?? own.find((p) => p.stage)?.stage ?? ""} problem={own.find((p) => p.problem)?.problem ?? ""} {busy} onstop={() => act(core.stop())} onagain={() => act(core.restart())} onedit={() => (editing = true)} onterminal={() => { const p = own.find((x) => x.status !== "ended") ?? own[0]; if (p) chosen = p.id; useTerminal(true); }} />{/key}
          {/if}
        </div>
      {:else if home}
        <!-- svelte-ignore a11y_no_static_element_interactions -->
        <div class="start" inert={appHidden} onwheel={(e) => e.stopPropagation()} onpointerdown={(e) => e.stopPropagation()}>
          <Home {projects} {about} agent={agents.agent?.name ?? ""} agents={agents.list.length} {busy} onopen={openProject} onstart={startWith} onchoose={chooseFolder} ondesign={makeDesign} onagents={() => openSettings("agents")} running={where} />
        </div>
      {/if}
      {#if canvas.artboards.length && !home && !taking && !closeUp && !draw.path && !(project && (!approved || proposed || editing))}<div class="with" inert={appHidden}>{#if hint}<p class="hint" role="status" bind:offsetHeight={hintHeight}>{hint}</p>{/if}<ToolBar {way} onway={setWay} project={!!project} /></div>{/if}
      {@render lines(true)}
      <div class="world" inert={appHidden} class:gliding style:transform="translate({cam.x}px, {cam.y}px) scale({cam.z})" style:--z={cam.z}>
        <span class="sr" id="page-tab-hint">Use Left and Right arrow keys to reach page actions</span>
        {#each canvas.artboards as a (a.id)}
          <!-- svelte-ignore a11y_no_static_element_interactions -->
          <div class="tab" inert={appHidden} onkeydown={beside} class:on={a.id === active} class:tiny={model.GAP_Y * cam.z < 26} style:left="{a.x}px" style:top="{a.y}px" style:width="calc({model.WIDTH}px * var(--z))" style:--high="min(26px, {model.GAP_Y}px * var(--z))">
            <button class="name" title={both(a)} aria-keyshortcuts="ArrowLeft ArrowRight" aria-describedby="page-tab-hint" onclick={() => show(a)} onfocus={(e) => { if (e.currentTarget.matches(":focus-visible") && !nameAt(a)) byItself(() => look([a])); }}><span>{a.path}</span>{#if fate(a) && model.WIDTH * cam.z > 160}{" "}<em>{says[fate(a)]}</em>{:else if !fate(a) && elsewhere(a)}{" "}<em>shows {elsewhere(a)}</em>{/if}</button>{#if sources[a.path] && model.WIDTH * cam.z > 220}<span class="from">{fileOf(a.path)}</span>{/if}
            <div class="acts" class:none={model.WIDTH * cam.z < 120} role="toolbar" aria-label="Actions for {a.path}">
              <button class="icon" tabindex="-1" aria-label="Load {a.path} again" title="Hard reload" onclick={() => reloadArtboard(a)}><i aria-hidden="true" class="codicon codicon-refresh"></i></button>
              <button class="icon" tabindex="-1" aria-label="Open {a.path} in its own window" title="Open in its own window, for a page that doesn't work here" onclick={() => core.shell?.openPage(a.address || canvas.origin + a.path).catch(fail)}><i aria-hidden="true" class="codicon codicon-link-external"></i></button>
              <button class="icon" tabindex="-1" aria-label="Take {a.path} off the canvas" title="Take off the canvas" onclick={() => takeOff(a)}><i aria-hidden="true" class="codicon codicon-close"></i></button>
            </div>
          </div>
        {/each}
        {#each model.standing(canvas) as f (f.name)}
          {@const a = artboardsById.get(f.artboard)}
          {@const old = canvas.before.includes(f)}
          {#if a}
            <!-- svelte-ignore a11y_missing_attribute, a11y_no_noninteractive_tabindex (a title would lie over the page as a tooltip) -->
            <iframe name={f.name} src={begun.has(f.name) ? f.src : undefined} aria-label={a.title || a.path} tabindex={appHidden || a.id !== active ? -1 : 0} class:on={a.id === active} class:old inert={old} style:background={papers[a.path]} class:near={model.GAP_Y * cam.z < 26} class:failed={fell[f.name] === "failed"} style:translate={stills.resting.has(f.name) ? "0 -200000px" : undefined} {@attach awaited} onload={() => { if (begun.has(f.name)) frameLoaded(f.name); }} style:left="{a.x}px" style:top="{a.y}px" width={model.WIDTH} height={model.HEIGHT} allow="fullscreen; clipboard-read; clipboard-write; camera; microphone; geolocation; focus-without-user-activation 'none'"></iframe>
            {#if !old && !onShow.has(f.name) && !fell[f.name]?.startsWith("f") && !taking && !canvas.before.some((b) => b.artboard === a.id)}<div class="paper" out:fade={{ duration: still() ? 0 : 140 }} style:left="{a.x}px" style:top="{a.y}px" style:width="{model.WIDTH}px" style:height="{model.HEIGHT}px" style:background={papers[a.path]}></div>{/if}
            {#if stills.pics.has(f.name) && !taking}
              <!-- svelte-ignore a11y_no_static_element_interactions (the page itself is there for the keys and for screen readers) -->
              <img class="still" class:gone={!stills.resting.has(f.name)} src={stills.pics.get(f.name)!.url} alt="" draggable="false" onpointermove={(e) => { if (e.movementX || e.movementY) pointed = f.name; }} onpointerdown={() => (pointed = f.name)} style:left="{a.x}px" style:top="{a.y}px" style:width="{model.WIDTH}px" style:height="{model.HEIGHT}px" />
            {/if}
            {#if fell[f.name] === "failed"}
              <div class="fell" inert={appHidden} style:left="{a.x}px" style:top="{a.y}px" style:width="{model.WIDTH * cam.z}px" style:height="{model.HEIGHT * cam.z}px">
                <i aria-hidden="true" class="codicon codicon-warning"></i>
                {#if model.WIDTH * cam.z > 300}<h2>{f.path} did not load</h2><p>Your app gave no answer for this page. The terminal may say why.</p><button class="second" onclick={() => reloadArtboard(a)}>Load again</button>{/if}
              </div>
            {/if}
          {/if}
        {/each}
        {#if design.id && design.boxes.length && (!altHeld || measuring) && !taking}
          {@const a = place(design.frame)}
          {#if a}
            <div class="clip" style:left="{a.x}px" style:top="{a.y}px" style:width="{model.WIDTH}px" style:height="{model.HEIGHT}px">
              {#each design.boxes as b (b.id)}<div class="same" class:one={b.id === design.id} class:off={design.scope === "one" && b.id !== design.id} class:others={design.touched.includes(b.id)} style:left="{b.x}px" style:top="{b.y}px" style:width="{b.width}px" style:height="{b.height}px" style:border-radius={b.round}></div>{/each}
            </div>
            {@const b = design.boxes.find((x) => x.id === design.id)}
            {#if b && !measuring && b.y + b.height > 0 && b.y < model.HEIGHT}<span class="tag fixed" style:left="{a.x + Math.max(0, b.x)}px" style:top="{a.y + Math.max(0, b.y)}px">{design.layer?.from.name || design.layer?.label}</span>{/if}
          {/if}
        {/if}
        {#if design.over && design.over.id !== design.id && (!altHeld || measuring) && !taking && !mark && canMeasure}
          {@const o = design.over}
          {@const a = place(o.frame)}
          {#if a}
            <div class="clip" style:left="{a.x}px" style:top="{a.y}px" style:width="{model.WIDTH}px" style:height="{model.HEIGHT}px"><div class="same" style:left="{o.box.x}px" style:top="{o.box.y}px" style:width="{o.box.width}px" style:height="{o.box.height}px"></div></div>
            <!-- Shown small while using the app, neither the box nor the tag should get in the way. -->
            {#if !measuring}
              {#if !choosing && !commenting}
                <!-- Each name is its own button: one that jumps to another place would say that the pointer left it. -->
                {#key `${o.frame} ${o.id}`}
                  <button class="tag" bind:this={tag} title="Look at its design" style:left="{a.x + Math.max(0, o.box.x)}px" style:top="{a.y + Math.max(0, o.box.y)}px" onpointerenter={() => (entered = performance.now())} onpointerleave={() => (design.over = null)} onclick={() => pick(o.frame, o.id, o).catch(fail)}>{calledOf(o)}<i aria-hidden="true" class="codicon codicon-edit"></i></button>
                {/key}
              {:else}
                <span class="tag fixed" style:left="{a.x + Math.max(0, o.box.x)}px" style:top="{a.y + Math.max(0, o.box.y)}px">{calledOf(o)}</span>
              {/if}
            {/if}
          {/if}
        {/if}
        {#if spacing && design.over}
          {@const a = place(design.over.frame)}
          {#if a}
            <div class="clip" style:left="{a.x}px" style:top="{a.y}px" style:width="{model.WIDTH}px" style:height="{model.HEIGHT}px"><SpacingGuides measurement={spacing} /></div>
          {/if}
        {/if}
        {#if !taking && turnShots.on && turnShots.pair}
          {@const a = canvas.artboards.find((x) => x.id === turnShots.pair?.artboard)}
          {#if a}
            <div class="clip" style:left="{a.x}px" style:top="{a.y}px" style:width="{model.WIDTH}px" style:height="{model.HEIGHT}px">
              <TurnOverlay pair={turnShots.pair} mode={turnShots.mode} split={turnShots.split} onchanged={(n) => { turnShots.changed = n; if (n !== null) turnShots.diffChanged = n; }} />
            </div>
          {/if}
        {/if}
        {#if !taking}{#each canvas.frames as f (f.name)}
          {@const a = artboardsById.get(f.artboard)}
          {@const list = a ? marksOn(f.name, f.path) : []}
          {#if a && list.length}
            {@const badges = model.markBadges(list, cam.z)}
            <div class="clip" style:left="{a.x}px" style:top="{a.y}px" style:width="{model.WIDTH}px" style:height="{model.HEIGHT}px">
              {#each list as m (m.id)}<div class="mark" style:left="{m.x}px" style:top="{m.y}px" style:width="{m.width}px" style:height="{m.height}px"></div>{/each}
              {#each list as m (m.id)}{#if m.sketch.length && sketchingKey !== m.id}<div class="mark-sketch" style:left="{m.x}px" style:top="{m.y}px" style:width="{m.width}px" style:height="{m.height}px"><SketchOverlay width={m.width} height={m.height} zoom={cam.z} number={m.n} strokes={m.sketch} active={false} onchange={() => {}} ondone={() => {}} /></div>{/if}{/each}
              {#each list as m, i (m.id)}{#if draft.marks.length > 1 || m.note}<div class="mark-badge" class:under={badges[i].under} class:right={badges[i].right} class:inside={badges[i].inside} style:left="{m.x}px" style:top="{m.y}px" style:width="{m.width}px" style:height="{m.height}px"><button type="button" class="num" class:has={!!m.note} data-mark={m.id} aria-haspopup="dialog" aria-label={m.note ? `Edit the note of place ${m.n}` : `Add a note to place ${m.n}`} title={placeTitle(m.n, m.label, m.note)} onpointerdown={(e) => e.stopPropagation()} onclick={(e) => noteOf(e.currentTarget)}>{m.n}</button></div>{/if}{/each}
            </div>
            {#each list as m (m.id)}
              {#if sketchingKey === m.id}
                <div class="mark-sketch-edit" style:left="{a.x + m.x}px" style:top="{a.y + m.y}px" style:width="{m.width}px" style:height="{m.height}px">
                  <SketchOverlay width={m.width} height={m.height} zoom={cam.z} number={m.n} strokes={m.sketch} active={true} onchange={(next) => updateMarkSketch(m.id, next)} ondone={() => (sketchingKey = null)} />
                </div>
              {:else if !choosing && !commenting && !altHeld && sketchingKey === null}
                <button
                  type="button"
                  class="mark-pencil"
                  class:has={m.sketch.length > 0}
                  aria-label={m.sketch.length ? `Edit sketch on ${m.label || "area"}` : `Sketch on ${m.label || "area"}`}
                  title={m.sketch.length ? "Edit sketch" : "Sketch on area"}
                  style:left="{a.x + m.x + m.width}px"
                  style:top="{a.y + m.y}px"
                  onpointerdown={(e) => e.stopPropagation()}
                  onclick={(e) => { e.stopPropagation(); toggleSketch(m.mark); }}
                ><i aria-hidden="true" class="codicon codicon-edit"></i></button>
              {/if}
            {/each}
          {/if}
        {/each}{/if}
        {#if !taking}{#each canvas.frames.filter((f) => lit.has(f.name)) as f (f.name)}
          {@const a = place(f.name)}
          {#if a}<div class="hands" style:left="{a.x}px" style:top="{a.y}px"><Light width={model.WIDTH} height={model.HEIGHT} /></div>{/if}
        {/each}{/if}
        {#if !taking}{#each Object.entries(hands.pages) as [name, use] (name)}
          {@const a = place(name)}
          {#if a}<div class="hands" style:left="{a.x}px" style:top="{a.y}px"><HandsOnPage {use} stopping={!!agents.threads.find((t) => t.id === use.thread)?.stopping} width={model.WIDTH} height={model.HEIGHT} zoom={cam.z} room={{ left: -cam.x / cam.z - a.x, top: -cam.y / cam.z - a.y, right: (viewWide - cam.x) / cam.z - a.x, bottom: (viewHigh - 50 - cam.y) / cam.z - a.y }} onstop={() => agents.stop(use.thread).catch(fail)} ongoon={() => hands.goOn(name)} /></div>{/if}
        {/each}{/if}
        {#if mark && !taking}
          {@const a = place(mark.frame)}
          {#if a}<div class="mark" style:left="{a.x + mark.x}px" style:top="{a.y + mark.y}px" style:width="{mark.width}px" style:height="{mark.height}px"></div>{/if}
        {/if}
      </div>
      {#if altHeld && !choosing && !commenting && canvas.artboards.length}<div class="layer" onpointermove={measuring ? (e) => under(e).catch(fail) : undefined} onpointerleave={measuring ? () => (design.over = null) : undefined} onpointerdown={(e) => { e.stopPropagation(); drawMark(e); }}></div>{/if}
      {#if choosing && canvas.artboards.length}<div class="layer" onpointermove={(e) => under(e).catch(fail)} onpointerleave={() => (design.over = null)} onpointerdown={(e) => { if (e.button) return; e.stopPropagation(); under(e, true).catch(fail); }}></div>{/if}
      {#if commenting && canvas.artboards.length}<div class="layer" onpointermove={(e) => { if (collecting && !e.shiftKey) collected(); else if (!e.buttons) under(e).catch(fail); }} onpointerleave={() => (design.over = null)} onpointerdown={(e) => { e.stopPropagation(); const b = e.button === 0 && !e.shiftKey ? numberAt(e) : undefined; if (b) { e.preventDefault(); return noteOf(b); } drawMark(e, (more) => markClick(e, more)); }}></div>{/if}
      {#if draw.path}<div class="design" inert={covered} class:away={taking || closeUp} class:bare>{#key project?.id}<Drawing {draw} {code} gone={!!room.gone} space={spaceHeld} worked={() => agents.busy || Date.now() - agentWrote < 10000} wrote={wroteLast} oncode={(line) => { code.open(draw.path, line).then(() => bring("code"), fail); }} onerror={fail} onnote={(s) => say(s, true)} />{/key}</div>{/if}
      {#if facing === "code" || facing === "artifact" || facing === "changes" || facing === "review" || facing === "thread" || facing === "schedules" || (task || viewing) && !webTab && !settings}<div class="over" class:away={taking} role="presentation" onwheel={(e) => e.stopPropagation()} onpointerdown={(e) => e.stopPropagation()}>
        {#if task && facing === `task ${task.id}`}{#key task.id}<BehindTab {agents} entry={task} onopen={openTask} onerror={fail} onnote={say} />{/key}
        {:else if viewing && facing === `view ${viewing.id}`}{#key viewing.id}<ViewTab view={viewing.view} act={canShow} />{/key}
        {:else if facing === "review"}<Review {agents} onerror={fail} onnote={say} ondone={() => { shut("review"); say("Nothing is left to review.", true); focusFront(); }} />
        {:else if facing === "artifact"}<ArtifactView {artifacts} decisions={activeArtifactDecisions} thread={agents.open} busy={agents.busy || sendingArtifact} onproceed={proceedArtifact} onrevise={reviseArtifact} onplan={proposeRun} onpropose={propose} onnote={say} onerror={fail} design={largeIdeas} />
        {:else if facing === "thread"}<ThreadText {agents} onerror={fail} onnote={say} />
        {:else if facing === "schedules"}<Schedules {agents} list={schedules} bind:draft={scheduleDraft} onthread={showThread} onsettings={() => openSettings("agents")} onerror={fail} onnote={say} />
        {:else if facing === "changes" && shownDiff}<DiffPanel {git} bind:shown={shownDiff} onopen={openChanged} onerror={fail} />
        {:else}<CodePanel page={Object.keys(sources).find((p) => sources[p] === code.path) ?? ""} onpage={(p) => { const a = canvas.artboards.find((x) => x.path === p); toCanvas(); if (a) show(a); else addPath(p); }} {code} {git} gone={!!room.gone} note={design.layer?.from.file ? { path: design.layer.from.file, line: design.layer.from.line!, text: `${design.layer.from.name || design.layer.label}${design.same.length > 1 ? `, used ${design.same.length} times` : ""} on ${shown(design.frame)}` } : null} onwrote={wrote} onerror={fail} onnote={say} />{/if}</div>{/if}
      {#if webTab && !settings && core.shell}<div class="over" class:away={taking} role="presentation" onwheel={(e) => e.stopPropagation()} onpointerdown={(e) => e.stopPropagation()}><WebPage {webs} tab={webTab} shell={core.shell} hidden={calling || going || picking || asking || remoteQuick || !!leaving || !!askingSure || !!exporting || taking} note={toast.text} onerror={fail} /></div>{/if}
      {#if settings}<div class="over" class:away={taking} role="presentation" onwheel={(e) => e.stopPropagation()} onpointerdown={(e) => e.stopPropagation()}><SettingsTab bind:part bind:file={settingsFile} {agents} project={project?.name ?? ""} id={project?.id ?? 0} version={core.shell?.version ?? ""} {newer} onstart={(id) => { shutSettings(); openSide("agent"); tick().then(() => agentPanel?.begin(id)); }} onrun={() => { settings = false; openLeft("run"); }} onclose={shutSettings} onerror={fail} /></div>{/if}
      {#if toast.text && !taking && !inWeb}{#key toast}<Toast text={toast.text} above={facing !== "canvas" || home ? 30 : hint && !draw.path ? 63 + hintHeight : 60} onclose={() => (toast = { text: "" })} />{/key}{/if}
    </div>
    {#if leaving}<Sheet label="Close {project?.name}?" wide={380} onclose={() => leaving?.(false)}><p class="close">Its app, terminals and agent stop. Your files, threads and what you did not save stay.</p>
      <div class="closing"><button class="second" data-first onclick={() => leaving?.(false)}>Stay</button><button class="go" onclick={() => leaving?.(true)}>Close</button></div></Sheet>{/if}
    {#if askingSure}<Sheet label={askingSure.label} wide={420} onclose={() => askingSure?.answer(false)}><p class="close ask-body">{askingSure.body}</p>
      <div class="closing"><button class="second" data-first onclick={() => askingSure?.answer(false)}>{askingSure.cancel}</button><button class="go" onclick={() => askingSure?.answer(true)}>{askingSure.ok}</button></div></Sheet>{/if}
    {#if exporting && !settings}<ExportForm project={exporting.drawn ? draw.path.replace(/^.*\/|\.weft$/gi, "") : (project?.name ?? URL.parse(canvas.origin)?.hostname ?? "")} drawn={exporting.drawn} part={!!exporting.drawn && draw.chosen.some((e) => !draw.isBoard(e))} page={exporting.page} all={exporting.all} element={exporting.element} {progress} width={model.WIDTH} height={model.HEIGHT} picture={pictureNow} away={taking} onclose={() => (exporting = null)} />{/if}
    {#if asking && !settings}<RequestForm {git} agent={agents.agent?.id ?? ""} onclose={() => (asking = false)} onagent={() => openSettings("agents")} onerror={fail} onconflict={() => { openLeft("git"); say("Both sides changed the same lines. Solve the conflicts, then commit. What you wrote for the pull request is kept."); }} />{/if}
    {#if remoteQuick}<RemoteQuickSheet onsettings={() => { remoteQuick = false; openSettings("remote"); }} onclose={() => (remoteQuick = false)} onerror={fail} />{/if}
    {#if processes.length && panel}
      <TerminalPanel {processes} {terminals} {busy} bind:chosen onrestart={(id) => act(core.restart(id))} onstop={(id) => act(core.stop(id))} onnew={project ? newTerminal : undefined} onend={(id) => act(core.closeShell(id))} onuse={() => { untouched = false; openedFor = ""; }} onclose={() => useTerminal(false)} height={size("bottom")}>
        {#snippet edge()}<Sash side="bottom" name="the terminal" size={size("bottom")} min={least.bottom} max={most.bottom} usual={usual.bottom} onsize={(n) => (sizes.bottom = n)} onshut={(shut) => useTerminal(!shut)} ondone={keepLayout} />{/snippet}
      </TerminalPanel>
    {/if}
  </main>
  {#if agentShown}
    <div class="right" style:width="{rightWide}px" transition:slide={{ from: "right", now: !settled }}>
      <div class="tabs" role="tablist">
        {#each [["agent", "Agent"], ["design", "Design"]] as const as [id, name] (id)}<button role="tab" aria-selected={side === id} title={id === "agent" && agents.calls.length ? callers : ""} onclick={() => openSide(id)}>{name}{#if id === "agent" && side !== "agent" && agents.calls.length}<span class="dot"><State is="asks" /></span>{/if}</button>{/each}
        <span class="space"></span><button class="icon" aria-label="Close the right pane" title="Close the right pane (Ctrl+Alt+B)" onclick={() => showPane("right", false)}><i aria-hidden="true" class="codicon codicon-close"></i></button>
      </div>
      <!-- Both stay as they are while the other one is shown. -->
      <div class="part" class:away={side !== "agent"}>
        {#if project}
          {#key project.id}<AgentPanel listed={threadsOut} onlist={() => showThreads(true)} {ideas} bind:this={agentPanel} behindShown={task && facing === `task ${task.id}` ? `entry ${task.id}` : ""} onbehind={openTask} {git} ongit={() => openLeft("git")} onrequest={() => (asking = true)} {agents} web={webs.of(agents.open)} onweb={(what) => webs.answer(agents.open, what)} onsee={() => bring(`web ${agents.open}`)} {checks}
            onchecks={(use) => { if (use) { openLeft("run"); } else if (checks) core.setChecks(project!.id, { list: checks.list.map((c) => ({ ...c, on: false })), gone: checks.gone ?? [], repair: checks.repair }).then(() => say("weft runs no checks. You can choose them in the Run view.", true), fail); }} bind:draft {unsent} bind:follow pages={canvas.artboards.map((a) => a.path)} activePage={activeBoard?.path ?? ""} design={!!draw.path} sketching={sketchingKey} onsketch={toggleSketch} onpage={pageToo}
            onplan={proposeRun} onpropose={propose} reviewing={facing === "review"} onreview={openReview} onsettings={() => openSettings("agents")} onpowers={() => openSettings("access")} ondetails={details} {schedules} onschedule={openSchedules} onterminal={() => {
              const name = agents.agent ? `Sign in to ${agents.agent.name}` : "";
              const signIn = processes.find((p) => p.status !== "ended" && (name ? p.name === name : p.name.startsWith("Sign in to "))) ?? processes.find((p) => p.status !== "ended" && p.name.startsWith("Sign in to "));
              if (signIn) { chosen = signIn.id; useTerminal(true); tick().then(() => terminals.focus(signIn.id)); }
              else newTerminal().catch(fail);
            }} reading={facing === "thread"} onread={() => (facing === "thread" ? shut("thread") : bring("thread"))} onerror={fail} onnote={say} />{/key}
        {:else}<div class="rest"><p>Open a project to work on it with your agent.</p><button class="plain" onclick={() => openSettings("agents")}>Agent settings</button></div>{/if}
      </div>
      {#if side === "design" && draw.path}<div class="part"><DrawPanel {draw} onask={askOfPart} onbuild={() => buildFromDesign().catch(fail)} /></div>
      {:else if side === "design"}<div class="part"><DesignPanel {design} onchoose={canvas.artboards.length ? () => { toCanvas(); setWay("choose"); } : undefined} {choosing} page={shown(design.frame)} project={project?.id ?? 0} fresh={[saves, agents.look, agents.busy]} onwords={askForWords} onfind={(t) => { search.query.text = t; openSearch(); }}
        onpicture={(p) => { left = "images"; showPane("left", true); picture0 = ""; tick().then(() => (picture0 = p)); }} onwrote={wrote} onnote={(s) => say(s, true)} onask={() => askForChange().catch(fail)} onopen={openFile} onerror={fail} /></div>{/if}
      {#if threadsOut && project}{#key project.id}<ThreadList {agents} {unsent} onerror={fail} onpick={(id) => { if (id) showThread(id); else { openSide("agent"); agents.toNew(); } }} onshut={() => showThreads(false)} onleave={() => { openSide("agent"); tick().then(() => agentPanel?.focus()); }} />{/key}{/if}
    </div>
  {/if}

  {@render lines(false)}
  <div class="edge up" class:bare={!leftShown} class:joint={terminalShown} style:--down="{size("bottom")}px" style:left="{40 + (leftShown ? size("left") : 0)}px"><Sash side="left" name="the left pane" size={size("left")} min={least.left} max={most.left} usual={usual.left} shut={!leftShown} onsize={(n) => (sizes.left = n)} onshut={(shut) => { if (home) homeLeft = !shut; else sizes.leftShut = shut; }} ondone={keepLayout} /></div>
  {#if !home}<div class="edge" class:joint={terminalShown && agentShown} style:--down="{size("bottom")}px" style:right="{agentShown ? rightWide - 13 : 0}px"><Sash side="right" name="the right pane" size={rightWide} min={least.right + rightWide - size("right")} max={most.right + rightWide - size("right")} usual={usual.right + rightWide - size("right")} shut={!agentShown} onsize={(n) => (sizes.right = n - (threadsOut ? LIST : 0))} onshut={(shut) => { sizes.rightShut = shut; sizes.rightSet = true; }} ondone={keepLayout} /></div>{/if}

  {#if going && project}<GoToFile project={project.id} open={code.tabs.map((t) => t.path)} onopen={(p, line) => { openFile(p, line); writeIn(p); }} onclose={() => (going = false)} onerror={fail} />{/if}
  {#if noting}{#key noting.id}{@const m = draft.marks.find((x) => x.key === noting!.key)}{#if m}<NotePopover n={noting.n} label={noting.label} note={m.note ?? ""} anchor={noting.anchor} onsave={(t) => setNote(m, t)} onclose={noted} />{/if}{/key}{/if}
  {#if calling}<Commands commands={commands()} onclose={() => (calling = false)} />{/if}
  {#if picking}<BranchPicker {git} onclose={() => (picking = false)} oncommit={() => { openLeft("git"); committing++; }} onerror={fail} onnote={say} />{/if}
  <footer>
    {#if git.now?.has === "yes"}<button class="toggle first" title="Change the branch" onclick={() => (picking = true)}><i aria-hidden="true" class="codicon codicon-git-branch"></i><b title={git.now.branch}>{git.now.branch || git.now.commit.slice(0, 7)}{git.count ? "*" : ""}</b></button>
      {#if !git.count && git.now.canAsk && git.now.upstream && !git.now.ahead}<button class="toggle blue" onclick={() => (asking = true)}><i aria-hidden="true" class="codicon codicon-git-pull-request-create"></i>Create pull request</button>{/if}{/if}
    <span class="app" title={app || (home ? "No folder open" : draw.path ? undefined : "No app on the canvas")}>{#if app}<i aria-hidden="true" class="codicon codicon-globe"></i><span class="trunc">{app}</span>{:else}{#if home}<i aria-hidden="true" class="codicon codicon-folder"></i>{/if}<span class="trunc">{home ? "No folder open" : draw.path ? "" : "No app on the canvas"}</span>{/if}</span>
    {#if code.tabs.length}<button class="toggle" aria-pressed={facing === "code"} onclick={() => bring(facing === "code" ? "canvas" : "code")}><i aria-hidden="true" class="codicon codicon-file-code"></i>Code{unsaved ? `, ${unsaved} not saved` : ""}</button>{/if}
    {#if project}<button class="toggle" aria-pressed={terminalShown} onclick={toggleTerminal}><i aria-hidden="true" class="codicon codicon-terminal"></i>Terminal</button>{/if}
    <button class="toggle" aria-pressed={remoteQuick} title="Remote control…" onclick={() => (remoteQuick = true)}><i aria-hidden="true" class="codicon codicon-qrcode"></i>Remote</button>
    <span class="space"></span>
    {#if webCheck}<button class="toggle calls" title="{webCheck.by} asks you" onclick={() => { bring(`web ${webCheck.id}`); openSide("agent"); agentPanel?.show(webCheck.id); }}><State is="asks" /><span class="trunc">{webCheck.by} asks you</span></button>
    {:else if agents.calls.length}<button class="toggle calls" title={callers} onclick={answer}><State is="asks" /><span class="trunc">{callers}</span></button>
    {:else if webs.of(agents.open)?.taken}<button class="toggle calls" title="{webs.of(agents.open)?.by} waits for you" onclick={() => bring(`web ${agents.open}`)}><State is="loose" /><span class="trunc">{webs.of(agents.open)?.by} waits for you</span></button>
    {:else if agents.busy && agents.thread}<button class="toggle calls" title="{agents.nameOf(agents.thread)} works{doing ? ` on ${doing.split('/').at(-1)}` : ''}" onclick={() => openSide("agent")}><State is="working" /><span class="trunc">{agents.nameOf(agents.thread)} works{#if doing}{" on "}<span class="m">{doing.split("/").at(-1)}</span>{/if}</span></button>
    {:else if agents.thread?.files.length}<button class="toggle calls" title="{agents.thread.files.length === 1 ? '1 file waits' : `${agents.thread.files.length} files wait`} for your review" onclick={openReview}><State is="review" /><span class="trunc">{agents.thread.files.length === 1 ? "1 file waits" : `${agents.thread.files.length} files wait`} for your review</span></button>
    {:else if agents.agent}<button class="toggle calls" title={agents.agent.name} onclick={() => (settings && part === "agents" ? shutSettings() : openSettings("agents"))}><i aria-hidden="true" class="codicon codicon-sparkle"></i><span class="trunc">{agents.agent.name}</span></button>{/if}
  </footer>
</div>

<style>
  .weft { position: relative; display: grid; height: 100%; grid-template-rows: 36px minmax(0, 1fr) 26px; overflow: hidden; }
  .at { position: absolute; left: 10px; color: var(--ink-3); }
  .panes { position: absolute; right: 11px; display: flex; gap: 8px; }
  .panes .icon { color: var(--ink-3); background: none !important; }
  .panes .icon[aria-pressed="true"], .panes .icon:hover:enabled { color: var(--ink-hi); }
  .panes .icon:disabled { opacity: 1; }
  .panes i { font-size: 18px !important; }
  header .icon { width: 24px; height: 24px; }
  .edge { position: absolute; z-index: 3; top: 0; bottom: 0; width: 13px; pointer-events: none; }
  /* The lines go on through the title, and the one over the terminal meets them. */
  .edge.up::before, .right::before, nav::before { content: ""; position: absolute; top: 0; left: 0; width: 13px; height: 36px; background: var(--seam-down); pointer-events: none; }
  .right::before { top: -36px; }
  nav::before { top: -36px; left: 42px; }
  .edge.bare::before { display: none; } /* with the left pane shut, the line of nav is already there, 2 px beside it */
  .mac nav::before { display: none; } /* there the window has its own buttons */
  .win :is(nav, .edge.up, .right)::before { display: none; } /* there the title has the menus and the buttons of the window */
  .edge.joint::after { content: ""; position: absolute; left: 3px; right: 0; bottom: calc(13px + var(--down)); height: 13px; background: var(--seam-across); animation: joins 0.1s 0.14s backwards; }
  @keyframes joins { from { opacity: 0; } }
  .edge:not(.up).joint::after { left: 0; right: 3px; }
  .edge > :global(*) { pointer-events: auto; }
  aside.shut { visibility: hidden; }
  .go.wide { display: block; width: calc(100% - 24px); margin: 10px 12px 14px; }
  .right { position: absolute; z-index: 3; top: 36px; bottom: 26px; right: 0; display: grid; grid-template: auto minmax(0, 1fr) / minmax(0, 1fr) 236px; min-width: 0; min-height: 0; padding-left: 13px; background: var(--seam-across) 0 29px / 100% 13px no-repeat, var(--seam-down) 0 0 / 13px 100% no-repeat var(--panel); }
  .tabs { grid-column: 1 / -1; display: flex; align-items: flex-start; gap: 3px; height: 40px; flex: none; padding: 0 10px 0 0; isolation: isolate; }
  .tabs .icon { margin-top: 4px; color: var(--ink-3); }
  .tabs .dot { display: inline-block; margin-left: 8px; vertical-align: -1px; }
  .toggle.calls { gap: 8px; min-width: 0; flex: 0 1 auto; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .tabs [role="tab"] { position: relative; height: 31px; padding: 0 14px; color: var(--ink-3); }
  .tabs [role="tab"]:hover { color: var(--ink-hi); }
  .tabs [aria-selected="true"] { height: 43px; padding-bottom: 12px; color: var(--ink-hi); }
  .tabs [aria-selected="true"]::before { content: ""; position: absolute; inset: 0; z-index: -1; background: var(--panel); box-shadow: 0 0 0 3px var(--panel); clip-path: inset(0 -3px); }
  .right:not(:has(> :global(.column))) { grid-template-columns: minmax(0, 1fr) 0; }
  .part { grid-area: 2 / 1; display: flex; flex-direction: column; min-width: 0; min-height: 0; }
  .part.away { display: none; }
  .rest { padding: 16px 12px; }
  .rest p { margin: 0; color: var(--ink-3); }
  header { position: relative; z-index: 3; grid-column: 1 / -1; display: flex; align-items: center; justify-content: center; min-width: 0; -webkit-app-region: drag; }
  header button { -webkit-app-region: no-drag; }
  /* On Windows the title is the bar of the window, and the system keeps its right end for the buttons of the window. */
  .menu-of { position: absolute; left: 6px; top: 0; bottom: 0; }
  .menu-of.beside { left: 40px; }
  .win .panes { right: calc(100vw - env(titlebar-area-x, 0px) - env(titlebar-area-width, 100vw) + 11px); }
  .win h1 { padding: 0 350px; }
  @media (max-width: 780px) { .win h1 { position: absolute; width: 1px; height: 1px; padding: 0; clip-path: inset(50%); } } /* large text in a small window: the menus and the buttons need it all */
  header.mac-title .at { left: 80px; }
  header.mac-title h1 { padding: 0 116px; }
  h1 { margin: 0; max-width: 100%; padding: 0 108px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 13px; font-weight: 600; color: var(--ink-hi); }
  nav { position: relative; z-index: 2; display: flex; flex-direction: column; gap: 6px; padding: 2px 0 4px 4px; background: var(--seam-down) 42px 0 / 13px 100% no-repeat var(--panel); isolation: isolate; }
  nav button { position: relative; display: grid; place-items: center; width: 36px; height: 36px; color: var(--ink-3); }
  nav button i { font-size: 18px !important; }
  .badge { position: absolute; top: 5px; right: 4px; width: 8px; height: 8px; border-radius: 50%; background: var(--ink-hi); box-shadow: 0 0 0 2px var(--panel); } /* what it is about is in the button's name */
  nav button:hover:enabled, nav button[aria-pressed="true"] { color: var(--ink-hi); }
  /* It lies over the seam and is one with its pane. */
  nav button[aria-pressed="true"] { width: 49px; padding-right: 13px; }
  nav button[aria-pressed="true"]::before { content: ""; position: absolute; inset: 0; z-index: -1; background: var(--over); box-shadow: 0 0 0 3px var(--panel); }
  nav button[aria-pressed="true"] .badge { right: 17px; box-shadow: 0 0 0 2px var(--over); }
  nav button:disabled { opacity: 0.4; cursor: default; }
  /* The name of the pane and its button stay while the list goes under them. */
  aside:has(> .title) { scroll-padding-top: 42px; background: var(--seam-across) 0 29px / 100% 13px no-repeat, var(--seam-down) 100% 0 / 13px 100% no-repeat; }
  aside > .title { position: sticky; top: 0; z-index: 2; flex: none; height: 42px; margin-bottom: -2px; padding-bottom: 2px; background: var(--seam-across) 0 29px / 100% 13px no-repeat var(--panel); }
  aside { justify-self: end; padding-right: 13px; background: var(--seam-across) 0 29px / 100% 13px no-repeat local, var(--seam-down) 100% 0 / 13px 100% no-repeat; overflow: hidden auto; scrollbar-width: none; }
  .bar-of { position: absolute; top: 36px; bottom: 26px; z-index: 6; width: 9px; pointer-events: none; }
  .bar-of > :global(*) { pointer-events: auto; }
  .threads { position: absolute; inset: 0; pointer-events: none; fill: none; stroke: var(--ink-hi); stroke-width: 2; }
  .weft > .threads { z-index: 4; }
  .threads.outside { clip-path: var(--hole); }
  .threads { transition: opacity 0.12s ease-out; }
  .threads.paneMoves { opacity: 0; transition: none; }
  .threads .agent { stroke: var(--orchil); }
  .threads .waits { stroke-dasharray: 6 5; }
  .threads .cut { stroke: var(--panel); stroke-width: 5; }
  .threads.gliding path { transition: d 0.25s cubic-bezier(0.2, 0, 0, 1); }
  .m { font: 12px/19px var(--mono); }
  h2 .m { font-weight: 600; }
  h2 { display: flex; align-items: center; height: 34px; margin: 0; padding: 0 12px; font-size: 13px; font-weight: 600; color: var(--ink-hi); }
  h2.next { margin-top: 12px; }
  h2.cut { display: block; line-height: 34px; }
  aside p { margin: 0; padding: 2px 12px; color: var(--ink-3); }
  .row { display: flex; align-items: center; gap: 8px; width: 100%; height: 26px; padding: 0 12px; text-align: left; }
  .row span, .name span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  button.row:not(.on):hover { background: var(--hover); }
  /* What is chosen lies over the seam, and joins what it opens. */
  .row.on { position: relative; width: calc(100% + 13px); padding-right: 25px; color: var(--ink-hi); }
  .row.on .m { font-weight: 700; }
  .page .m { flex: 1 1 auto; min-width: 0; }
  .from { flex: 0 1 auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; max-width: 60%; font: 11px/19px var(--mono); color: var(--ink-3); }
  main { position: relative; display: flex; flex-direction: column; min-width: 0; min-height: 0; overflow: clip; } /* hidden would still let the focus scroll it while the terminal comes up */
  .bar { display: flex; align-items: center; gap: 6px; height: 40px; min-width: 0; flex: none; padding: 0 12px 0 22px; background: var(--canvas, var(--table)); color: var(--ink); }
  form { display: flex; flex: 0 1 var(--address, 250px); gap: 6px; min-width: 0; }
  input { flex: 1; min-width: 0; height: 28px; padding: 0 10px; border: 1px solid var(--edge); border-radius: 2px; background: var(--field); color: var(--ink); font: inherit; user-select: text; }
  .bar input { border-color: var(--edge-3); background: var(--field); }
  .bar input:focus { border-color: var(--ink-hi); }
  .bar input::placeholder { color: var(--ink-2); }
  input:placeholder-shown { text-overflow: ellipsis; }
  input::placeholder { color: var(--ink-3); }
  .go { height: 28px; padding: 0 13px; border-radius: 2px; background: var(--blue); color: var(--on); font-weight: 600; }
  .go:hover { background: var(--blue-hover); }
  .go:disabled { opacity: 1; background: var(--over); color: var(--off); cursor: default; }
  .bar.behind { display: none; }
  .check-pill { display: inline-flex; flex: 0 1 auto; min-width: 0; overflow: hidden; align-items: center; gap: 6px; height: 24px; max-width: 200px; padding: 0 8px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--panel); color: var(--ink); font-size: 12px; }
  .check-pill:hover { border-color: var(--ink-hi); color: var(--ink-hi); }
  .check-pill.bad { border-color: var(--madder); color: var(--madder); }
  .check-pill .cname { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .check-pill .cstate { flex: none; font-weight: 600; white-space: nowrap; }
  @container (max-width: 560px) { .check-pill:not(.bad) { display: none; } .check-pill.bad .cname { display: none; } }
  .overlay-btn { display: inline-flex; flex: none; align-items: center; gap: 4px; height: 24px; padding: 0 7px; border-radius: 2px; font-size: 12px; color: var(--ink); }
  .overlay-btn:hover { background: var(--hover-2); color: var(--ink-hi); }
  .overlay-btn[aria-pressed="true"] { background: var(--sel); color: var(--ink-hi); }
  @container (max-width: 480px) { .overlay-btn span { display: none; } }
  .overlay-strip { position: relative; z-index: 4; display: flex; flex: none; flex-wrap: wrap; align-items: center; gap: 6px; padding: 5px 12px 5px 22px; border: 0; border-radius: 0; background: var(--over); box-shadow: 0 0 0 3px var(--canvas, var(--table)); font-size: 12px; }
  .overlay-strip .overlay-path { max-width: 180px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ink-hi); font: 11.5px/18px var(--mono); }
  .overlay-strip .seg { display: inline-flex; border: 1px solid var(--edge); border-radius: 2px; overflow: hidden; }
  .overlay-strip .seg button { height: 22px; padding: 0 8px; color: var(--ink); }
  .overlay-strip .seg button:hover { background: var(--hover-2); }
  .overlay-strip .seg button[aria-pressed="true"] { background: var(--blue); color: var(--on); font-weight: 600; }
  .overlay-strip .slider { width: 76px; height: 18px; margin: 0; appearance: none; background: none; cursor: pointer; }
  .overlay-strip .slider::-webkit-slider-runnable-track { height: 2px; background: linear-gradient(to right, var(--blue) var(--at, 100%), var(--rib) var(--at, 100%)); }
  .overlay-strip .slider::-webkit-slider-thumb { appearance: none; width: 4px; height: 14px; margin-top: -6px; border-radius: 0; background: var(--ink-hi); }
  .overlay-strip .slider:hover:enabled::-webkit-slider-thumb { background: var(--blue); }
  .overlay-strip .slider:focus-visible { outline: 1.5px solid var(--ink-hi); outline-offset: 2px; border-radius: 2px; }
  .overlay-strip .slider:disabled { opacity: 0.45; cursor: default; }
  .overlay-strip .px-count { color: var(--ink-3); font-variant-numeric: tabular-nums; white-space: nowrap; }
  .overlay-strip .send-back { height: 22px; padding: 0 8px; border: 1px solid var(--edge); border-radius: 2px; color: var(--ink-hi); white-space: nowrap; }
  .overlay-strip .send-back:hover:enabled { background: var(--hover-2); border-color: var(--ink-hi); }
  .overlay-strip .send-back:disabled { border-color: var(--line-2); color: var(--off); cursor: default; }
  .space { flex: 1; }
  .zoom { position: relative; }
  .percent { width: 40px; height: 24px; padding: 0 4px; border-radius: 2px; text-align: right; font-variant-numeric: tabular-nums; }
  .percent:hover, .percent[aria-expanded="true"] { background: var(--hover-2); }
  .drop { position: absolute; top: 26px; right: 0; z-index: 60; width: 220px; max-width: calc(100cqi - 72px); padding: 4px; background: var(--over); box-shadow: 0 0 0 3px var(--canvas, var(--table)); }
  .drop button { display: flex; width: 100%; height: 26px; align-items: center; padding: 0 8px; border-radius: 2px; text-align: left; }
  .drop button:hover, .drop button:focus-visible { background: var(--hover-2); color: var(--ink-hi); }
  .drop span { flex: 1; }
  .drop small { font-size: 12px; color: var(--ink-3); }
  .drop p { margin: 4px 0 0; padding: 6px 8px 4px; border-top: 1px solid var(--line-2); color: var(--ink-3); }
  .title { display: flex; align-items: center; height: 40px; padding-right: 8px; }
  .design { position: absolute; inset: 0; z-index: 4; }
  .design.away { display: none; }
  .view:has(> .design:not(.away)) > .empty { visibility: hidden; }
  .design.bare :global(.drawing > :not(iframe)) { visibility: hidden; }
  .back { display: flex; align-items: center; gap: 4px; height: 24px; padding: 0 8px 0 4px; border-radius: 2px; }
  .back:hover, .icon[aria-pressed="true"] { background: var(--hover-2); }
  .file { flex: 0 1 auto; min-width: 48px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ink-hi); }
  .says { flex: 0 1 auto; min-width: 0; margin-left: 4px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ink-3); }
  .bar { position: relative; z-index: 5; container-type: inline-size; } /* its menu lies over the canvas */
  @container (max-width: 380px) { .bar { padding: 0 8px 0 12px; gap: 4px; } .bar .slim { display: none; } } /* the wheel and the keys zoom as well */
  @container (max-width: 310px) { .bar .says { display: none; } .drop { right: -56px; max-width: calc(100cqi - 16px); } }
  .title h2 { flex: 1; }
  .add { padding: 0 8px 4px 12px; }
  .icon { display: grid; place-items: center; width: 24px; height: 24px; flex: none; border-radius: 2px; }
  .icon:hover { background: var(--hover-2); }
  .notes { flex: none; }
  .view { position: relative; flex: 1; min-height: 120px; overflow: clip; background: var(--canvas, var(--table)); }
  .view.closeUp { position: fixed; inset: 0; z-index: 50; }
  .view.closeUp > :global(:not(.world)) { visibility: hidden; }
  .view.closeUp, .view.closeUp :global(*) { pointer-events: none !important; } /* it lies over the panes, and a click is for them */
  .view.grab { cursor: grab; }
  .layer { position: absolute; inset: 0; z-index: 2; cursor: crosshair; }
  .hint { position: absolute; left: 50%; bottom: 57px; width: max-content; max-width: calc(100% - 24px); box-sizing: border-box; z-index: 2; margin: 0; padding: 5px 12px; transform: translateX(-50%); background: var(--over); pointer-events: none; box-shadow: 0 0 0 3px var(--canvas, var(--table)); }
  .mark { position: absolute; border: calc(2px * var(--u)) solid var(--blue); box-shadow: var(--around); pointer-events: none; }
  .mark-sketch { position: absolute; pointer-events: none; }
  .mark-sketch-edit { position: absolute; z-index: 5; pointer-events: auto; }
  .mark-pencil { position: absolute; z-index: 4; display: grid; place-items: center; width: 22px; height: 22px; border: 1px solid var(--edge-2); border-radius: 2px; background: var(--over); color: var(--ink-hi); box-shadow: 0 2px 6px rgb(0 0 0 / 35%); transform: translate(-100%, calc(-100% - 4px)) scale(var(--u)); transform-origin: 100% 100%; pointer-events: auto; }
  .mark-pencil:hover { background: var(--raised); border-color: var(--ink-hi); }
  .mark-pencil.has { color: #ef4444; }
  .mark-pencil i { font-size: 12px !important; }
  /* Render badges in a second sibling pass above all .mark outlines so later boxes never occlude earlier numbers. */
  .mark-badge { position: absolute; z-index: 2; pointer-events: none; }
  .mark-badge .num { position: absolute; pointer-events: auto; cursor: pointer; padding: 0; border-radius: 0; line-height: 1; font-family: inherit; left: calc(-2px * var(--u)); bottom: 100%; display: grid; place-items: center; width: 20px; height: 20px; background: var(--blue); color: var(--on); font-size: 11px; font-weight: 600; transform: scale(var(--u)); transform-origin: 0 100%; }
  .mark-badge.under .num { top: 100%; bottom: auto; transform-origin: 0 0; }
  .mark-badge.right .num { left: auto; right: calc(-2px * var(--u)); transform-origin: 100% 100%; }
  .mark-badge.under.right .num { transform-origin: 100% 0; }
  .mark-badge.inside .num { left: 0; top: 0; bottom: auto; transform-origin: 0 0; }
  .mark-badge.inside.right .num { left: auto; right: 0; transform-origin: 100% 0; }
  .mark-badge .num:focus-visible { outline: 2px solid var(--ink-hi); outline-offset: 1px; }
  .mark-badge .num.has::after { content: ""; position: absolute; top: -3px; right: -3px; width: 7px; height: 7px; border-radius: 50%; background: var(--on); box-shadow: 0 0 0 1.5px var(--blue); } /* it has a note */
  .clip { position: absolute; overflow: hidden; pointer-events: none; }
  /* On a page of any colour: a light line with a dark one on both sides. */
  .same { position: absolute; border: calc(1px * var(--u)) solid var(--blue); box-shadow: var(--around); }
  .same.one { border: calc(2px * var(--u)) solid var(--blue); }
  .same.off { border-color: transparent; box-shadow: none; }
  .same.others { border: calc(1px * var(--u)) dashed var(--weld); }
  .tag { position: absolute; display: flex; align-items: center; gap: 4px; height: 18px; margin-top: -18px; padding: 0 6px; background: var(--blue); color: var(--on); font-size: 12px; font-weight: 600; white-space: nowrap; box-shadow: 0 0 0 1px var(--panel); transform: scale(var(--u)); transform-origin: 0 100%; }
  .tag i { font-size: 12px !important; }
  .tag.fixed { pointer-events: none; }
  .over { position: absolute; inset: 0; z-index: 4; cursor: auto; }
  .over.away { visibility: hidden; }
  .close { margin: 0 0 16px; color: var(--ink-3); }
  .ask-body { white-space: pre-line; overflow-wrap: anywhere; }
  .closing { display: flex; justify-content: flex-end; gap: 8px; }
  .two { display: flex; gap: 8px; margin-top: 16px; }
  .second { height: 28px; padding: 0 13px; border: 1px solid var(--edge); border-radius: 2px; }
  .second:hover { background: var(--hover-2); border-color: var(--ink-hi); }
  .view.panning { cursor: grabbing; }
  .grab iframe, .panning iframe { pointer-events: none; }
  .empty { position: absolute; inset: 0; z-index: 1; display: flex; flex-direction: column; align-items: center; justify-content: safe center; padding: 24px; overflow: auto; text-align: center; }
  .empty > h2 { padding: 0; font-size: 18px; line-height: 24px; font-weight: 400; color: var(--ink-hi); }
  .empty > p { max-width: 380px; margin: 8px 0 0; color: var(--ink-3); }
  .empty > .go { margin-top: 16px; }
  .icon:disabled { opacity: 0.4; cursor: default; }
  .plain { min-height: 24px; margin-top: 8px; color: var(--ink-hi); text-decoration: underline var(--edge); text-underline-offset: 3px; }
  .plain + .plain { margin-top: 0; }
  .plain:hover { text-decoration: underline; }
  .go.gone { display: none; }
  nav .space { flex: 1; }
  .badge.bad { background: var(--madder); }
  .row.more { color: var(--ink-3); }
  .row.more .m { flex: 1; }
  .row small { flex: none; margin-left: auto; font-size: 12px; color: var(--weld); }
  .row.link { color: var(--ink-hi); text-decoration: underline var(--edge); text-underline-offset: 3px; }
  h3 { height: 26px; margin: 6px 0 0; padding: 0 12px; font-size: 12px; font-weight: 400; line-height: 26px; color: var(--ink-3); }
  .cut { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .row:disabled { opacity: 0.5; cursor: default; }
  .toggle { display: inline-flex; align-items: center; gap: 6px; height: 24px; }
  .toggle:hover { color: var(--ink-hi); }

  .toggle b { max-width: min(240px, 22vw); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-weight: 400; }

  .toggle.blue { color: var(--ink-hi); font-weight: 600; }
  .hands { position: absolute; }
  .full { inset: 16px auto auto 50%; translate: -50%; margin: 0; padding: 8px 16px; background: var(--over); color: var(--ink-hi); font-size: 13px; box-shadow: 0 0 0 3px var(--panel); }
  /* Names and lines keep their size on the screen at any zoom. As --z glides along with the canvas, they do so on the way too. */
  @property --z { syntax: "<number>"; inherits: true; initial-value: 1; }
  .world { --u: calc(1 / var(--z)); --around: 0 0 0 calc(1px * var(--u)) color-mix(in srgb, var(--panel) 85%, transparent), inset 0 0 0 calc(1px * var(--u)) color-mix(in srgb, var(--panel) 85%, transparent); position: absolute; left: 0; top: 0; transform-origin: 0 0; }
  .world.gliding { transition: transform 0.25s cubic-bezier(0.2, 0, 0, 1), --z 0.25s cubic-bezier(0.2, 0, 0, 1); }
  iframe { position: absolute; border: 0; background: #fff; }
  /* A quiet edge, so that a dark page does not run into the canvas. */
  iframe:not(.on), .still { outline: calc(1px * var(--u)) solid var(--line-2); }
  iframe.failed { visibility: hidden; }
  .still { position: absolute; background: #fff; }
  .still.gone { pointer-events: none; }
  .paper { position: absolute; background: var(--panel); outline: calc(1px * var(--u)) solid var(--line-2); pointer-events: none; }
  iframe.old { z-index: 1; pointer-events: none; }
  /* Instead of a page that is not there, at the size of the interface. */
  .fell { position: absolute; display: flex; flex-direction: column; align-items: center; justify-content: center; padding: 0 16px; background: var(--panel); outline: 1px solid var(--line-2); text-align: center; transform: scale(var(--u)); transform-origin: 0 0; }
  .fell i { font-size: 16px; color: var(--weld); }
  .fell h2 { max-width: 100%; margin-top: 8px; padding: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 13px; font-weight: 600; color: var(--ink-hi); }
  .fell p { margin: 4px 0 12px; color: var(--ink-3); }
  iframe.on { outline: calc(2px * var(--u)) solid var(--blue); outline-offset: calc(3px * var(--u)); }
  iframe.near { outline-offset: 0; } /* its name is right above */
  /* Only its name stands above a page; what can be done with it comes with the mouse or the keyboard.
     Drawn at the size of the interface at every zoom. */
  .tab { position: absolute; display: flex; align-items: center; justify-content: space-between; height: var(--high); margin-top: calc(-1 * var(--high)); padding-bottom: 6px; color: var(--ink); font: 12px/20px var(--mono); transform: scale(var(--u)); transform-origin: 0 100%; }
  .tab.tiny { padding-bottom: 3px; font-size: min(12px, var(--high) - 4px); line-height: calc(var(--high) - 3px); } /* many pages at once: the names fit between them */
  .tab .from { margin-right: -9px; padding: 0 9px; background: var(--canvas, var(--table)); color: var(--ink-2); }
  .tab.on, .tab:hover { color: var(--ink-hi); }
  .tab.on .name { font-weight: 700; }
  .name { display: flex; align-items: center; gap: 6px; min-width: 0; height: 20px; margin-left: -9px; padding: 0 9px; background: var(--canvas, var(--table)); }
  .tab .name span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  em { font-style: normal; color: var(--weld); white-space: nowrap; }
  /* Over the name, which needs the room more. */
  .acts { position: absolute; right: -9px; top: 0; bottom: 6px; display: flex; align-items: center; padding-left: 6px; background: var(--canvas, var(--table)); opacity: 0; }
  .acts.none { display: none; } /* they would hide the whole name */
  .tab:hover .acts, .tab:focus-within .acts { opacity: 1; }
  .tab:hover .from, .tab:focus-within .from { opacity: 0; }
  footer { grid-column: 1 / -1; display: flex; align-items: center; gap: 20px; min-width: 0; overflow: hidden; padding: 0 14px; font-size: 12px; white-space: nowrap; }
  footer .app { display: inline-flex; flex: 0 1 auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; align-items: center; gap: 6px; }
  footer .toggle { flex: none; }
  footer .toggle.first, footer .toggle.calls { flex: 0 1 auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; }
  footer .toggle.first b { min-width: 0; }
  footer .trunc { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  footer i { font-size: 14px !important; }
  @media (prefers-reduced-motion: reduce) { .world.gliding, .threads.gliding path, .threads { transition: none; } }
</style>
