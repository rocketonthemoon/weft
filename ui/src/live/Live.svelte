<script lang="ts">
  import { onMount, setContext, tick, untrack } from "svelte";
  import * as core from "./api.ts";
  import * as model from "./canvas.ts";
  import { Agents, type Request } from "./agents.svelte.ts";
  import AgentPanel from "./AgentPanel.svelte";
  import AgentSettings from "./AgentSettings.svelte";
  import { Code } from "./code.svelte.ts";
  import CodePanel from "./CodePanel.svelte";
  import Files from "./Files.svelte";
  import DesignPanel from "./DesignPanel.svelte";
  import { Design } from "./design.svelte.ts";
  import Layers from "./Layers.svelte";
  import Review from "./Review.svelte";
  import RunCard from "./RunCard.svelte";
  import TerminalPanel from "./TerminalPanel.svelte";
  import { Terminals } from "./terminals.ts";
  import { Git, type Shown } from "./git.svelte.ts";
  import BranchPicker from "./BranchPicker.svelte";
  import DiffPanel from "./DiffPanel.svelte";
  import ExportForm from "./ExportForm.svelte";
  import RequestForm from "./RequestForm.svelte";
  import SourceControl from "./SourceControl.svelte";
  import Images from "./Images.svelte";
  import RunView from "./RunView.svelte";
  import SettingsView from "./SettingsView.svelte";
  import SearchView from "./SearchView.svelte";
  import { Comments, type Comment, type Spot } from "./comments.svelte.ts";
  import CommentsView from "./CommentsView.svelte";
  import CommentCard from "./CommentCard.svelte";
  import Pins from "./Pins.svelte";
  import { Search, type OnPage } from "./search.svelte.ts";

  let canvas = $state(model.emptyCanvas());
  let cam = $state<model.Camera>({ x: 48, y: 48, z: 0.5 });
  let projects = $state<core.Project[]>([]);
  let project = $state.raw<core.Project | null>(null);
  let plan = $state.raw<core.Process[]>([]);
  let approved = $state(false);
  let processes = $state.raw<core.Running[]>([]);
  let chosen = $state("");
  let panel = $state(true);
  let busy = $state(false);
  let proposed = $state.raw<core.Process[] | null>(null); // by an agent; the person still has to approve it
  let editing = $state(false); // the person changes what runs
  let rev = 0;
  let byHand = false; // the person moved the canvas: new pages must not move it again
  let active = $state(0);
  let address = $state("");
  let problem = $state("");
  let gliding = $state(false);
  let panning = $state(false);
  let spaceHeld = $state(false);
  let view: HTMLElement;
  const agents = new Agents();
  let agentShown = $state(true);
  let settings = $state(false);
  let reviewing = $state(false);
  let draft = $state<Request>({ text: "", images: [], about: null, files: [] });
  let agentPanel: AgentPanel | undefined = $state();
  let notice = $state("");
  let marking = $state(false); // the next drag marks an area
  let altHeld = $state(false);
  let mark = $state<{ frame: string; x: number; y: number; width: number; height: number } | null>(null); // on its page

  let side = $state<"agent" | "design">("agent"); // what the right column shows
  const shown = (name: string) => canvas.frames.find((f) => f.name === name)?.path ?? "";
  const design = new Design({ project: () => project?.id ?? 0, page: shown, frames: () => canvas.frames.map((f) => f.name), refresh });

  let left = $state<"canvas" | "files" | "search" | "images" | "run" | "git" | "comments" | "settings">("canvas"); // the view beside the canvas
  let saves = $state(0);
  let follow = $state(false);
  const code = new Code({ project: () => project?.id ?? 0, saved: () => { saves++; refresh(); git.look().catch(() => {}); } });

  let picking = $state(false); // a branch
  let asking = $state(false); // for a pull request
  let shownDiff = $state<Shown | null>(null);
  const git = new Git({
    project: () => project?.id ?? 0,
    // Looking runs what the repository's own settings name, so weft waits until the person trusts the project.
    watch: () => approved || left === "git",
    // Another branch is checked out, here or in a terminal.
    moved: () => { saves++; design.none(); code.check().catch(() => {}); refresh(true); },
    // By another editor, a tool or git. While an agent works, the page waits until it is done.
    changed: (when) => { saves++; if (!agents.busy && when > refreshed) refresh(); },
  });
  $effect(() => {
    if (project && (approved || left === "git")) untrack(() => git.look().catch(left === "git" ? fail : () => {}));
  });
  /** Asks every page on the canvas the same thing. */
  async function everyPage<T>(what: string, ...args: unknown[]) {
    const all = await Promise.all(canvas.frames.map(async (f) => ({ frame: f.name, path: f.path, value: (await core.shell?.ask(f.name, what, ...args)) as T | null })));
    return all.filter((x) => x.value) as { frame: string; path: string; value: T }[];
  }
  /** weft wrote into files that may be open, or on a page. */
  const wrote = () => { saves++; code.check().catch(() => {}); refresh(true); git.look().catch(() => {}); };
  const search = new Search({
    project: () => project?.id ?? 0,
    pages: async (q) => (await everyPage<Pick<OnPage, "count" | "hits">>("find", q.text, { case: q.case, word: q.word })).filter((x) => x.value.count).map(({ frame, path, value }) => ({ frame, path, ...value })),
    unsaved: () => code.dirty.map((t) => t.path),
    wrote,
  });
  let searches = $state(0);
  function openSearch() {
    if (!project) return;
    left = "search";
    searches++;
  }
  async function showOnPage(frame: string, id: number) {
    const a = place(frame);
    if (!a) return;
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
  function makeRoom() {
    if (!code.shown && !shownDiff && processes.every((x) => x.status === "running")) panel = false;
  }
  function openChanged(path: string, line = 0) {
    const p = git.inside(path);
    if (p) openFile(p, line);
    else notice = `${path} is in the same repository, but outside of this project, so weft does not open it.`;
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
    if (!p) return void (notice = `${path} is not in this project, so weft does not open it.`);
    makeRoom();
    reviewing = false;
    shownDiff = null;
    code.open(p, line).catch(fail);
  }
  function inProject(path: string) {
    const [p, folder] = [path, project?.folder ?? ""].map((x) => x.replaceAll("\\", "/"));
    if (p.startsWith(`${folder}/`)) return p.slice(folder.length + 1);
    return /^(\/|[a-z]:)/i.test(p) || p.split("/").includes("..") ? "" : p.replace(/^\.\//, "");
  }
  setContext("file", openFile);
  // While the person follows the agent, the file it works on is in front.
  // It goes by the news and not by whether the agent is busy: a quick turn can be over before the page draws.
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
    if (inProject(f.path)) code.check().catch(() => {}).then(() => openFile(f.path, f.line));
  });
  /** Asks before unsaved text goes away with the project. */
  const mayLeave = () => !code.dirty.length || confirm(`${code.dirty.map((t) => t.path).join(", ")} ${code.dirty.length === 1 ? "has" : "have"} changes that are not saved. Open the other project without saving them?`);
  const openProject = (folder: string) => mayLeave() ? act(core.openProject(folder)) : Promise.resolve(false);

  /** What the project runs, without a sign-in or git. */
  const failed = (p: core.Running) => p.status === "ended" && (p.code > 0 || !!p.problem);
  let prefs = $state.raw<core.Prefs>({ tell: true, look: true });
  let newer = $state(""); // a version of weft
  const tell = (title: string, body: string, thread = "") => { if (prefs.tell) core.shell?.notify({ title, body, thread }); };
  // While weft is not in front, the person hears when something needs them.
  let before: Record<string, string> = {};
  let turns: Record<string, number> = {};
  $effect(() => {
    const ended = agents.threads.filter((t) => t.turns > (turns[t.id] ?? Infinity));
    turns = Object.fromEntries(agents.threads.map((t) => [t.id, t.turns]));
    if (ended.some((t) => t.files.length)) untrack(() => refresh());
    for (const t of ended) if (t.status === "idle") tell(`${agents.list.find((a) => a.id === t.agent)?.name ?? "Your agent"} is done`, t.title || "New thread", t.id);
    const now: Record<string, string> = {};
    for (const t of agents.threads) {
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
  const own = $derived(processes.filter((p) => !p.id.startsWith("x")));
  const app = $derived(canvas.origin.replace(/^https?:\/\//, ""));
  const recent = $derived(projects.filter((p) => p.id !== project?.id).slice(0, 8));

  let link: ReturnType<typeof core.listen> | undefined;
  const terminals = new Terminals((id, text) => link?.input(id, text), (id, cols, rows) => link?.size(id, cols, rows));

  onMount(() => {
    core.shell?.onPage(fromPage);
    link = core.listen({ state: take, clear: (id) => terminals.clear(id), output: (id, data) => terminals.write(id, data), told: (type, value) => agents.told(type, value), again: () => { agents.show(project?.id ?? 0).catch(fail); } });
    core.shell?.onComment(() => { if (canvas.artboards.length && project) startComment(); });
    core.getPrefs().then(async (p) => { prefs = p; if (p.look) newer = (await core.shell?.newer()) ?? ""; }).catch(fail);
    core.shell?.onCalled((thread) => {
      if (!thread) return void (left = "run");
      openSide("agent");
      if (agents.threads.some((t) => t.id === thread)) agents.read(thread).catch(fail);
    });
    core.shell?.onSearch(openSearch);
    core.shell?.onExport(() => { openExport().catch(fail); });
    core.shell?.onMark(() => { openSide("agent"); marking = !marking; });
    agents.load().catch(fail);
    core.getState().then(take, fail);
  });

  function fail(e: unknown) {
    problem = e instanceof Error ? e.message : String(e);
  }

  /** Shows what the core says. */
  function take(s: core.State) {
    if (s.rev < rev) return;
    rev = s.rev;
    const wasUp = processes.some((p) => p.address === canvas.origin);
    if (s.projects) projects = s.projects;
    const other = s.project?.id !== project?.id;
    if (project?.id !== s.project?.id) search.done = "";
    project = s.project;
    if (other) {
      chosen = "";
      proposed = null;
      reviewing = false;
      mark = null;
      design.none();
      design.frame = "";
      design.layers = [];
      side = "agent";
      left = "canvas";
      follow = false;
      git.clear();
      shownDiff = null;
      picking = asking = editing = false;
      code.clear();
      draft = { text: "", images: [], about: null, files: [] };
      agents.show(project?.id ?? 0).catch(fail);
    }
    // An agent that signs in through a terminal shows it by itself.
    s.processes = s.processes.filter((p) => !p.quiet);
    const extra = s.processes.find((p) => p.id.startsWith("x") && !processes.some((x) => x.id === p.id));
    if (extra) {
      chosen = extra.id;
      panel = true;
    }
    if (s.approved && !approved) { proposed = null; editing = false; }
    plan = s.plan;
    approved = s.approved;
    processes = s.processes;
    if (s.app === canvas.origin) {
      // The app started again at the same address: its pages are of before.
      if (s.app && !wasUp && processes.some((p) => p.address === s.app)) for (const a of [...canvas.artboards]) model.reload(canvas, a);
      // Another branch can have other pages.
      if (s.app && s.project && JSON.stringify(s.routes) !== JSON.stringify(canvas.routes)) {
        canvas.routes = s.routes;
        if (model.addRoutes(canvas)) overview();
      }
      return;
    }
    canvas = model.emptyCanvas(s.app, s.routes);
    active = 0;
    byHand = false;
    if (s.app && s.project) {
      model.addRoutes(canvas);
      overview();
    }
  }

  // Until the person moves the canvas, it fits the room that the panels leave.
  $effect(() => {
    void [code.shown, !!shownDiff, reviewing, panel, agentShown];
    if (untrack(() => canvas.artboards.length)) untrack(overview);
  });

  // Who aims at a place needs a canvas that holds still, also when a page arrives late.
  $effect(() => { if (marking || comments.placing || altHeld) byHand = true; });

  async function overview() {
    await tick();
    if (!byHand) look(canvas.artboards);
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

  async function openAddress(e: SubmitEvent) {
    e.preventDefault();
    problem = "";
    try {
      const s = await core.openApp(address);
      const origin = s.app;
      let path = "/";
      try {
        const u = new URL(address.includes("://") ? address : `http://${address}`);
        path = u.pathname + u.search;
      } catch {
        // the core understood it; start at the first page
      }
      if (origin !== canvas.origin) canvas = model.emptyCanvas(origin, s.routes);
      byHand = true;
      show(model.addPage(canvas, origin + path));
      address = "";
    } catch (e) {
      fail(e);
    }
  }

  // Export of the page that was used last, of all pages, or of the chosen element.
  let exporting = $state.raw<{ page: { address: string; path: string }; all: { address: string; path: string }[]; element?: { label: string; place: number[]; tag: string } } | null>(null);
  let progress = $state.raw<{ done: number; total: number } | null>(null);
  const showing = (a: model.Artboard) => {
    const f = canvas.frames.find((x) => x.artboard === a.id);
    return { address: f?.address || a.address, path: f?.path || a.path };
  };
  async function openExport() {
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

  function fromPage(m: core.PageMessage) {
    if (m.kind === "export") return void (progress = { done: m.done, total: m.total });
    const frame = canvas.frames.find((f) => f.name === m.name);
    if (!frame) return;
    if (m.kind === "moved") {
      loads[m.name] = (loads[m.name] ?? 0) + 1;
      const to = model.moved(canvas, m.name, m.address, m.title, m.used);
      if (to) {
        byHand = true;
        show(to);
      }
      if (m.name === front) survey(m.name);
    } else if (m.kind === "changed") {
      if (m.name === front) survey(m.name, false);
    } else if (m.kind === "hover") hover(m);
    else if (m.kind === "boxes") {
      if (m.name === design.frame && design.id) design.boxes = m.boxes;
    } else if (m.kind === "file") {
      model.forget(canvas, m.name);
    } else if (m.kind === "links") {
      if (model.addLinks(canvas, m.links)) overview();
    } else if (m.kind === "alt") altHeld = m.on;
    else if (m.kind === "pins") comments.at[m.name] = m.pins;
    else if (m.kind === "press") active = frame.artboard;
    else if (m.kind === "wheel") {
      const a = canvas.artboards.find((x) => x.id === frame.artboard)!;
      gliding = false;
      byHand = true;
      if (m.zoom) cam = model.zoomAt(cam, Math.exp(-m.dy * 0.01), cam.x + (a.x + m.x) * cam.z, cam.y + (a.y + m.y) * cam.z);
      else cam = { ...cam, x: cam.x - m.dx, y: cam.y - m.dy };
    }
  }

  const surveying: Record<string, { timer: number; again: boolean }> = {};
  /** Reads the layers of a page soon: several reasons at once are one. */
  function survey(name: string, again = true) {
    const s = surveying[name];
    if (s) return void (s.again ||= again);
    const mine = (surveying[name] = { again, timer: window.setTimeout(() => {
      delete surveying[name];
      if (name === front) design.survey(name, mine.again).catch(fail);
    }, 250) });
  }
  const front = $derived((canvas.frames.find((f) => f.artboard === active) ?? canvas.frames[0])?.name ?? "");
  $effect(() => {
    if (front) survey(front);
  });

  // The name of what is under the pointer. It stays for a moment, so that the pointer can reach it.
  let hoverTimer = 0;
  let onTag = false;
  function hover(m: Extract<core.PageMessage, { kind: "hover" }>) {
    clearTimeout(hoverTimer);
    const next = m.id && m.box ? { frame: m.name, id: m.id, label: m.label, box: m.box } : null;
    if (!design.over && next) design.over = next;
    else hoverTimer = window.setTimeout(() => { if (!onTag) design.over = next; }, next ? 90 : 300);
  }

  async function pick(frame: string, id: number) {
    onTag = false;
    const a = place(frame);
    if (a) active = a.id;
    openSide("design");
    await design.choose(frame, id);
  }

  function openSide(what: typeof side) {
    side = what;
    agentShown = true;
  }

  /** Puts a change that weft does not make by itself into the message to the agent. The person sends it. */
  async function askForChange() {
    const s = design.saving;
    const l = design.layer;
    if (s?.state !== "asks" || !l) return;
    const n = design.same.length;
    const what = l.from.name || l.label.toLowerCase();
    const which = n < 2 ? `the ${what}` : design.scope === "all" ? `all ${n} of the ${what}` : `only one ${what}, number ${design.same.indexOf(design.id) + 1} of ${n}. The others must stay as they are`;
    const text = `On ${shown(design.frame)}, change \`${s.want.property}\`${s.was ? ` from ${s.was}` : ""} to ${s.want.variable ? `the project's variable ${s.want.variable} (${s.want.value})` : s.want.value} for ${which}.${l.text ? ` Its text: "${l.text}".` : ""}`;
    const a = place(design.frame);
    if (draft.about?.element) draft.images.splice(0, 1);
    mark = null;
    draft.about = { page: a?.path ?? shown(design.frame), source: l.from.file ? `${l.from.file}:${l.from.line}` : undefined };
    draft.text = draft.text.trim() ? `${draft.text.trimEnd()}\n${text}` : text;
    design.drop();
    openSide("agent");
    await tick();
    agentPanel?.focus();
  }

  // The camera glides to a place that was chosen, and follows the hand at once.
  let glideTimer = 0;
  function glide() {
    gliding = true;
    clearTimeout(glideTimer);
    glideTimer = window.setTimeout(() => (gliding = false), 260);
  }

  function look(list: model.Artboard[]) {
    glide();
    cam = model.fit(list, view.clientWidth, view.clientHeight);
  }

  async function show(a: model.Artboard) {
    active = a.id;
    await tick();
    // Keep the zoom if the page fits at that size, so that following a link does not jump back and forth.
    const w = model.WIDTH * cam.z;
    const h = model.HEIGHT * cam.z;
    if (canvas.artboards.length < 2 || w > view.clientWidth || h > view.clientHeight || cam.z < 0.25) return look([a]);
    glide();
    cam = { z: cam.z, x: (view.clientWidth - w) / 2 - a.x * cam.z, y: (view.clientHeight - h) / 2 - a.y * cam.z };
  }

  // An area of a page, marked by dragging over it, goes to the agent: its picture, its page and what is there.
  const place = (name: string) => canvas.artboards.find((a) => a.id === canvas.frames.find((f) => f.name === name)?.artboard);

  function drawMark(e: PointerEvent) {
    if (e.button !== 0) return;
    const r = view.getBoundingClientRect();
    const at = (p: PointerEvent) => ({ x: (p.clientX - r.left - cam.x) / cam.z, y: (p.clientY - r.top - cam.y) / cam.z });
    const from = at(e);
    const a = canvas.artboards.find((b) => from.x >= b.x && from.x < b.x + model.WIDTH && from.y >= b.y && from.y < b.y + model.HEIGHT);
    const frame = a && canvas.frames.find((f) => f.artboard === a.id);
    if (!a || !frame) return;
    e.preventDefault();
    const layer = e.currentTarget as HTMLElement;
    layer.setPointerCapture(e.pointerId);
    byHand = true;
    active = a.id;
    const clamp = (v: number, most: number) => Math.min(most, Math.max(0, v));
    const move = (m: PointerEvent) => {
      const to = at(m);
      const [x1, x2] = [clamp(from.x - a.x, model.WIDTH), clamp(to.x - a.x, model.WIDTH)];
      const [y1, y2] = [clamp(from.y - a.y, model.HEIGHT), clamp(to.y - a.y, model.HEIGHT)];
      mark = { frame: frame.name, x: Math.min(x1, x2), y: Math.min(y1, y2), width: Math.abs(x2 - x1), height: Math.abs(y2 - y1) };
    };
    layer.addEventListener("pointermove", move);
    layer.addEventListener("pointerup", move, { once: true }); // a quick drag can end where no move was reported
    layer.addEventListener("lostpointercapture", () => {
      layer.removeEventListener("pointermove", move);
      layer.removeEventListener("pointerup", move);
      marking = false;
      altHeld = false;
      if (mark && mark.width * cam.z > 5 && mark.height * cam.z > 5) describe(mark, a).catch(fail);
      else mark = null;
    }, { once: true });
  }

  const comments = new Comments(() => project?.id ?? 0);
  $effect(() => { void project?.id; untrack(() => comments.read().catch(fail)); });
  // Each page says where the pins are. A page that loaded again has to be told again.
  let loads = $state<Record<string, number>>({});
  $effect(() => {
    void loads;
    for (const f of canvas.frames) {
      void loads[f.name];
      const list = comments.todo.filter((c) => c.page === f.path).map(({ id, spot }) => ({ id, place: spot.place, tag: spot.tag, text: spot.text, fx: spot.fx, fy: spot.fy, x: spot.x, y: spot.y }));
      core.shell?.ask(f.name, "pins", list);
    }
  });
  /** Where the open comment, or the new one, is in the view. */
  const cardAt = $derived.by(() => {
    const p = comments.fresh ?? canvas.frames.map((f) => ({ frame: f.name, ...comments.at[f.name]?.find((q) => q.id === comments.open && comments.todo.some((c) => c.id === q.id && c.page === f.path)) })).find((q) => q.x !== undefined);
    const a = p && place(p.frame);
    return a && p.y! >= 0 && p.y! <= model.HEIGHT ? { x: cam.x + (a.x + p.x!) * cam.z, y: cam.y + (a.y + p.y!) * cam.z } : null;
  });
  function startComment() {
    marking = false;
    comments.open = 0;
    comments.fresh = null;
    comments.placing = !comments.placing;
  }
  async function placeComment(e: PointerEvent) {
    if (e.button !== 0) return;
    e.preventDefault();
    const r = view.getBoundingClientRect();
    const [x, y] = [(e.clientX - r.left - cam.x) / cam.z, (e.clientY - r.top - cam.y) / cam.z];
    const a = canvas.artboards.find((b) => x >= b.x && x < b.x + model.WIDTH && y >= b.y && y < b.y + model.HEIGHT);
    const frame = a && canvas.frames.find((f) => f.artboard === a.id);
    if (!a || !frame) return;
    byHand = true;
    active = a.id;
    const spot = (await core.shell?.ask(frame.name, "spot", x - a.x, y - a.y)) as Spot | null;
    if (!spot) return void (problem = "That page does not answer. Load it again.");
    comments.placing = false;
    comments.fresh = { frame: frame.name, page: frame.path, spot, x: x - a.x, y: y - a.y, text: "" };
  }
  /** Brings the place of a comment into view, on the canvas and on its page. */
  async function showComment(c: Comment) {
    let f = canvas.frames.find((x) => x.path === c.page);
    let a = f && place(f.name);
    if (!a) {
      byHand = true;
      a = model.addPage(canvas, app + c.page);
    }
    await show(a);
    comments.open = c.id;
    for (let i = 0; i < 40; i++) { // a page that was not there has to load
      f = canvas.frames.find((x) => x.artboard === a.id && x.path === c.page);
      const id = f && ((await core.shell?.ask(f.name, "spotted", c.id)) as number | null);
      if (f && id) {
        await core.shell?.ask(f.name, "show", id);
        await frames(3);
        return { frame: f.name, id };
      }
      await new Promise((ok) => setTimeout(ok, 100));
    }
    return null;
  }
  /** Puts a comment into the message to the agent, with its place and its picture. The person sends it. */
  async function askAbout(c: Comment) {
    const at = await showComment(c);
    const box = at && ((await core.shell?.ask(at.frame, "box", at.id)) as core.Rect | null);
    comments.open = 0;
    const a = at && place(at.frame);
    draft.text = `${draft.text.trim() ? `${draft.text.trimEnd()}\n` : ""}${c.text}`;
    if (!at || !a || !box) return void pageToo(c.page), openSide("agent");
    const [x, y] = [Math.max(0, box.x - 24), Math.max(0, box.y - 24)]; // with a little of what is around it
    await describe({ frame: at.frame, x, y, width: Math.max(1, Math.min(model.WIDTH, box.x + box.width + 24) - x), height: Math.max(1, Math.min(model.HEIGHT, box.y + box.height + 24) - y) }, a);
  }

  let closeUp = $state(false);
  let taking = $state(false); // a picture: only the page belongs in it
  const frames = (n: number) => new Promise<void>((ok) => { const next = () => (n-- ? requestAnimationFrame(next) : ok()); next(); });

  /** A picture of a part of a page, as it is now on the canvas. */
  async function picture(r: core.Rect, a: model.Artboard) {
    // A page that is shown small has no sharp text to take a picture of, however it is scaled. So for the moment of the
    // picture the area is really shown larger, with the whole window as its room.
    const was = cam;
    taking = true;
    const z = Math.min(1, innerWidth / r.width, innerHeight / r.height);
    if (cam.z * devicePixelRatio < 1 && z > cam.z * 1.2) {
      gliding = false;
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
    return (await core.shell?.capture(box).finally(() => ([cam, closeUp, taking] = [was, false, false]))) ?? null;
  }

  async function describe(m: NonNullable<typeof mark>, a: model.Artboard) {
    const area = { x: m.x, y: m.y, width: m.width, height: m.height };
    const has = await core.shell?.describe(m.frame, area);
    mark = null;
    const data = await picture(area, a);
    mark = m;
    const shows = canvas.frames.find((f) => f.name === m.frame)?.path;
    let source = has?.file ?? "";
    if (!source && has?.component) {
      const files = await agents.files(has.component).catch(() => []);
      source = files.find((f) => f.split("/").at(-1)!.replace(/\.\w+$/, "") === has.component) ?? has.component;
    }
    // A mark replaces the one before; other pictures stay.
    if (draft.about?.element) draft.images.splice(0, 1);
    if (data) draft.images.unshift({ data, mime: "image/png" });
    draft.about = { page: a.path, address: shows && shows !== a.path ? shows : undefined, element: has?.element || `an area of ${Math.round(m.width)} by ${Math.round(m.height)} pixels at ${Math.round(m.x)}, ${Math.round(m.y)}`, source: source || undefined };
    openSide("agent");
    await tick();
    agentPanel?.focus();
  }

  function pageToo(path: string) {
    if (draft.about?.element) draft.images.splice(0, 1);
    mark = null;
    draft.about = { page: path };
  }

  /** Lets the agent find out how the project starts, or why it does not. */
  async function askToRun(p?: core.Running) {
    if (!agents.agent) return void (settings = true);
    const how = `nswer with a code block in the language "weft-run" that holds a JSON list with one entry for each command that has to keep running: {"name": "Web app", "command": "npm run dev", "dir": "folder inside the project, or empty", "pages": true if it serves the pages}. I look at the commands before weft runs them.`;
    let text = `Find out how this project starts for development. Don't start it yourself. A${how}`;
    try {
      if (p) {
        const { text: last } = await agents.output(p.id);
        text = `"${p.name}" does not start. The command \`${p.command}\`${p.dir ? ` in ${p.dir}` : ""} ended with code ${p.code}. The end of its output:\n\n\`\`\`\n${last.trim().slice(-4000)}\n\`\`\`\n\nFind out why and fix it. If the command itself is wrong, a${how}`;
      }
      openSide("agent");
      await agents.send({ text, images: [], about: null, files: [] }, true);
    } catch (e) {
      fail(e);
    }
  }

  // Tools that reload the page by themselves keep what the person did there. For the others weft loads it again.
  const reloads = /\b(npm|pnpm|yarn|bun|bunx|npx|node|vite|next|nuxt|astro|deno|ng)\b/;
  let refreshed = 0;
  function refresh(anyway = false) {
    refreshed = Date.now();
    const p = processes.find((x) => x.pages && x.address === canvas.origin);
    if (anyway || p && !reloads.test(`${p.command} ${p.means ?? ""}`)) for (const a of [...canvas.artboards]) model.reload(canvas, a);
  }
  agents.restored = () => refresh();

  function wheel(e: WheelEvent) {
    if ((e.target as HTMLElement).closest("form, .over")) return;
    e.preventDefault();
    gliding = false;
    byHand = true;
    const r = view.getBoundingClientRect();
    const unit = e.deltaMode === 1 ? 16 : 1;
    if (e.ctrlKey || e.metaKey) cam = model.zoomAt(cam, Math.exp(-e.deltaY * unit * 0.01), e.clientX - r.left, e.clientY - r.top);
    else cam = { ...cam, x: cam.x - e.deltaX * unit, y: cam.y - e.deltaY * unit };
  }

  function pan(e: PointerEvent) {
    if (e.button !== 0 && e.button !== 1) return;
    if ((e.target as HTMLElement).closest("button, form, .pins")) return;
    view.setPointerCapture(e.pointerId);
    gliding = false;
    panning = true;
    byHand = true;
    const from = { px: e.clientX, py: e.clientY, x: cam.x, y: cam.y };
    const move = (m: PointerEvent) => (cam = { ...cam, x: from.x + m.clientX - from.px, y: from.y + m.clientY - from.py });
    const stop = () => {
      panning = false;
      view.removeEventListener("pointermove", move);
    };
    view.addEventListener("pointermove", move);
    view.addEventListener("lostpointercapture", stop, { once: true });
  }

  function key(e: KeyboardEvent) {
    if ((e.target as HTMLElement).closest("input, textarea, select, .term, .monaco-editor")) return;
    if (e.key === "Escape") {
      if (marking) marking = false;
      else if (comments.placing) comments.placing = false;
      else if (comments.open || comments.fresh) { comments.open = 0; comments.fresh = null; }
      else design.none();
      return;
    }
    if (e.code === "Space" && !(e.target as HTMLElement).closest("button")) {
      spaceHeld = true;
      e.preventDefault();
    } else if (e.shiftKey && e.code === "Digit1") look(canvas.artboards);
    else if (e.shiftKey && e.code === "Digit2") look(canvas.artboards.filter((a) => a.id === active));
  }

  function zoomBy(f: number) {
    byHand = true;
    glide();
    cam = model.zoomAt(cam, f, view.clientWidth / 2, view.clientHeight / 2);
  }

  const elsewhere = (a: model.Artboard) => {
    const f = canvas.frames.find((x) => x.artboard === a.id);
    return f && f.path !== a.path ? f.path : "";
  };
</script>

<svelte:window onbeforeunload={(e) => { if (code.dirty.length) e.preventDefault(); }} onkeydown={(e) => { altHeld = e.key === "Alt" && !e.ctrlKey && !e.metaKey; key(e); }} onkeyup={(e) => { if (e.code === "Space") spaceHeld = false; if (e.key === "Alt") { altHeld = false; e.preventDefault(); } }} onblur={() => { spaceHeld = false; if (!document.hasFocus()) altHeld = false; }} />

<div class="weft" class:alone={!agentShown}>
  <header><h1>{project?.name ?? "weft"}</h1><button class="icon side" aria-label="Agent" title="Agent and design" aria-pressed={agentShown} onclick={() => (agentShown = !agentShown)}><i aria-hidden="true" class="codicon codicon-layout-sidebar-right{agentShown ? '' : '-off'}"></i></button></header>

  <nav aria-label="Views">
    <button aria-label="Canvas" title="Pages and layers" aria-pressed={left === "canvas"} onclick={() => (left = "canvas")}><i aria-hidden="true" class="codicon codicon-browser"></i></button>
    <button aria-label="Files" title="Files" aria-pressed={left === "files"} disabled={!project} onclick={() => (left = "files")}><i aria-hidden="true" class="codicon codicon-files"></i></button>
    <button aria-label="Search" title="Search (Ctrl+Shift+F)" aria-pressed={left === "search"} disabled={!project} onclick={openSearch}><i aria-hidden="true" class="codicon codicon-search"></i></button>
    <button aria-label="Images" title="Images" aria-pressed={left === "images"} disabled={!project} onclick={() => (left = "images")}><i aria-hidden="true" class="codicon codicon-file-media"></i></button>
    <button aria-label="Run{own.some(failed) ? ', something failed' : ''}" title="Run" aria-pressed={left === "run"} disabled={!project} onclick={() => (left = "run")}><i aria-hidden="true" class="codicon codicon-run-all"></i>{#if own.some(failed)}<span class="badge bad">!</span>{/if}</button>
    <button aria-label="Comments{comments.todo.length ? `, ${comments.todo.length} open` : ''}" title="Comments" aria-pressed={left === "comments"} disabled={!project} onclick={() => (left = "comments")}><i aria-hidden="true" class="codicon codicon-comment"></i>{#if comments.todo.length}<span class="badge">{comments.todo.length}</span>{/if}</button>
    <button aria-label="Source Control{git.count ? `, ${git.count} changed` : ''}" title="Source Control" aria-pressed={left === "git"} disabled={!project} onclick={() => (left = "git")}><i aria-hidden="true" class="codicon codicon-source-control"></i>{#if git.count}<span class="badge">{git.count > 99 ? "99+" : git.count}</span>{/if}</button>
    <span class="space"></span>
    <button aria-label="Settings{newer ? `, version ${newer} of weft is there` : ''}" title={newer ? `Settings. Version ${newer} of weft is there` : "Settings"} aria-pressed={left === "settings"} onclick={() => (left = "settings")}><i aria-hidden="true" class="codicon codicon-settings-gear"></i>{#if newer}<span class="badge">1</span>{/if}</button>
  </nav>
  <aside aria-label={{ files: "Files", search: "Search", images: "Images", comments: "Comments", run: "Run", settings: "Settings", git: "Source Control", canvas: "Pages" }[left]}>
    {#if left === "files" && project}
      {#key project.id}<Files {code} kinds={git.kinds} project={project.name} fresh={[saves, agents.thread?.files, agents.busy]} onopen={openFile} onerror={fail} />{/key}
    {:else if left === "search" && project}
      {#key project.id}<SearchView {search} focus={searches} fresh={[saves, agents.thread?.files, agents.busy]} onopen={openFile} onpage={(f, id) => showOnPage(f, id).catch(fail)} onerror={fail} onnote={(s) => (notice = s)} />{/key}
    {:else if left === "images" && project}
      {#key project.id}<Images project={project.id} fresh={[saves, agents.thread?.files, agents.busy]} pages={async (name) => (await everyPage<number[]>("pictures", name)).flatMap(({ frame, path, value }) => value.slice(0, 1).map((id) => ({ frame, path, id })))}
        onopen={openFile} onpage={(f, id) => showOnPage(f, id).catch(fail)} onask={askAboutFile} onwrote={wrote} onerror={fail} onnote={(s) => (notice = s)} />{/key}
    {:else if left === "comments" && project}
      <CommentsView {comments} ready={!!canvas.artboards.length} onshow={(c) => showComment(c).catch(fail)} onask={(c) => askAbout(c).catch(fail)} onerror={fail} />
    {:else if left === "run" && project}
      <RunView processes={own} {busy} onrestart={(id) => act(core.restart(id))} onstop={(id) => act(core.stop(id))} onshow={(id) => { chosen = id; panel = true; }} onfix={(p) => askToRun(p)} onedit={() => (editing = true)} />
    {:else if left === "settings"}
      <SettingsView {agents} project={project?.name ?? ""} version={core.shell?.version ?? ""} {newer} {prefs} onprefs={(p) => core.setPrefs(p).then((r) => (prefs = r), fail)} onagents={() => (settings = true)} onrun={() => (left = "run")} onerror={fail} />
    {:else if left === "git" && project}
      {#key project.id}<SourceControl {git} agent={agents.agent?.id ?? ""} unsaved={code.dirty.map((t) => t.path)} shown={shownDiff} onshow={(d) => { makeRoom(); reviewing = false; shownDiff = d; }} onopen={openChanged}
        onrequest={() => (asking = true)} onsolve={askToSolve} onagent={() => (settings = true)} onerror={fail} onnote={(s) => (notice = s)} />{/key}
    {:else}
    <h2>Pages</h2>
    {#each canvas.artboards as a (a.id)}
      <button class="row" class:on={a.id === active} title={a.title || a.path} onclick={() => show(a)}>
        <i aria-hidden="true" class="codicon codicon-{a.path === '/' ? 'home' : 'browser'}"></i><span>{a.path}</span>
      </button>
    {:else}
      <p>The pages of your app appear here.</p>
    {/each}
    {#each canvas.more as p (p.path)}
      <button class="row more" title="Put {p.path} on the canvas" onclick={() => { byHand = true; show(model.addPage(canvas, p.address)); }}><i aria-hidden="true" class="codicon codicon-add"></i><span>{p.path}</span></button>
    {/each}
    {#if design.layers.length && design.frame === front}
      <h2 class="next">Layers</h2>
      <Layers {design} onchoose={(id) => pick(design.frame, id).catch(fail)} />
    {/if}
    <h2 class="next">Projects</h2>
    {#if project}<div class="row on" title={project.folder}><i aria-hidden="true" class="codicon codicon-folder-opened"></i><span>{project.name}</span></div>{/if}
    {#each recent as p (p.id)}
      <button class="row" title={p.folder} disabled={busy} onclick={() => openProject(p.folder)}><i aria-hidden="true" class="codicon codicon-folder"></i><span>{p.name}</span></button>
    {/each}
    <button class="row" disabled={busy} onclick={chooseFolder}><i aria-hidden="true" class="codicon codicon-add"></i><span>Open a folder</span></button>
    {/if}
  </aside>

  <main>
    <div class="bar">
      <form onsubmit={openAddress}>
        <label class="sr" for="address">Address of your running app</label>
        <input id="address" bind:value={address} placeholder={app || "localhost:3000"} spellcheck="false" autocomplete="off" />
        <button class="go" class:gone={!address.trim() && canvas.artboards.length > 0} disabled={!address.trim()}>{canvas.artboards.length ? "Add page" : "Open"}</button>
      </form>
      <span class="space"></span>
      <button class="icon" aria-label="Zoom out" title="Zoom out" onclick={() => zoomBy(1 / 1.25)}><i aria-hidden="true" class="codicon codicon-zoom-out"></i></button>
      <output>{Math.round(cam.z * 100)}%</output>
      <button class="icon" aria-label="Zoom in" title="Zoom in" onclick={() => zoomBy(1.25)}><i aria-hidden="true" class="codicon codicon-zoom-in"></i></button>
      <button class="icon" aria-label="Show all pages" title="Show all pages (Shift+1)" onclick={() => look(canvas.artboards)}><i aria-hidden="true" class="codicon codicon-screen-full"></i></button>
      <button class="icon" aria-label="Comment" title="Comment (Ctrl+Shift+M)" aria-pressed={comments.placing} disabled={!canvas.artboards.length || !project} onclick={startComment}><i aria-hidden="true" class="codicon codicon-comment"></i></button>
      <button class="icon" aria-label="Export" title="Export (Ctrl+Shift+E)" disabled={!canvas.artboards.length} onclick={() => openExport().catch(fail)}><i aria-hidden="true" class="codicon codicon-export"></i></button>
    </div>
    {#if problem}
      <p class="problem" role="alert"><i aria-hidden="true" class="codicon codicon-error"></i>{problem}<button class="icon" aria-label="Dismiss" onclick={() => (problem = "")}><i aria-hidden="true" class="codicon codicon-close"></i></button></p>
    {/if}

    {#if approved && canvas.artboards.length && own.length}
      {@const bad = own.find(failed)}
      {#if bad}<p class="problem wraps" role="alert"><i aria-hidden="true" class="codicon codicon-error"></i><span>{bad.name} stopped with an error. The pages show what they had.</span><button class="link" disabled={busy} onclick={() => act(core.restart(bad.id))}>Start again</button><button class="link" onclick={() => askToRun(bad)}>Let the agent fix it</button></p>
      {:else if own.every((p) => p.status === "ended")}<p class="problem calm" role="status"><i aria-hidden="true" class="codicon codicon-debug-stop"></i><span>{project?.name} is stopped, so its pages don't answer.</span><button class="link" disabled={busy} onclick={() => act(core.restart())}>Start</button></p>{/if}
    {/if}
    {#if notice}<p class="problem calm" role="status"><i aria-hidden="true" class="codicon codicon-info"></i>{notice}<button class="icon" aria-label="Dismiss" onclick={() => (notice = "")}><i aria-hidden="true" class="codicon codicon-close"></i></button></p>{/if}

    <!-- svelte-ignore a11y_no_static_element_interactions -->
    <div class="view" class:closeUp class:grab={spaceHeld} class:panning bind:this={view} onwheel={wheel} onpointerdown={pan}>
      {#if project && (!approved || proposed || editing)}
        <div class="empty">{#key project.id + JSON.stringify(proposed ?? plan)}<RunCard name={project.name} plan={proposed ?? plan} from={proposed ? "agent" : editing ? "you" : "weft"} {busy} onagent={() => askToRun()} oncancel={approved ? () => { proposed = null; editing = false; } : undefined} onrun={async (list) => { panel = true; if (await act(core.run(project!.id, list))) { proposed = null; editing = false; } }} />{/key}</div>
      {:else if !canvas.artboards.length && project}
        <div class="empty">
          {#if own.some((p) => p.status === "ended" && (p.code > 0 || p.problem))}
            <h2>{project.name} did not start</h2>
            <p>The terminal below says why. Fix it there or in your editor, then start again.</p>
            <div class="two"><button class="go" disabled={busy} onclick={() => act(core.restart())}>Start again</button><button class="second" onclick={() => askToRun(own.find((p) => p.status === "ended" && (p.code > 0 || p.problem)))}>Let the agent fix it</button></div>
            <button class="plain" onclick={() => (approved = false)}>Change the commands</button>
          {:else if own.every((p) => p.status === "ended")}
            <h2>{project.name} is stopped</h2>
            <p>Its pages come back when it runs.</p>
            <button class="go" disabled={busy} onclick={() => act(core.restart())}>Start</button>
          {:else}
            <h2>{own.some((p) => p.status === "setup") ? `Installing what ${project.name} needs` : `Starting ${project.name}`}</h2>
            <p>Its pages appear as soon as it gives an address. If it never says one, type it above.</p>
          {/if}
        </div>
      {:else if !canvas.artboards.length}
        <div class="empty">
          <h2>Open a project</h2>
          <p>weft reads how it starts and asks you before it runs anything. Then its real pages are here, and you can use them.</p>
          <button class="go" disabled={busy} onclick={chooseFolder}>Open a folder</button>
          <p>Or start your app yourself and type its address above.</p>
        </div>
      {/if}
      <div class="world" class:gliding style:transform="translate({cam.x}px, {cam.y}px) scale({cam.z})" style:--u={1 / cam.z}>
        {#each canvas.artboards as a (a.id)}
          <div class="tab" class:on={a.id === active} style:left="{a.x}px" style:top="{a.y}px" style:max-width="{model.WIDTH * cam.z}px">
            <button class="name" title={a.title || a.path} onclick={() => show(a)}><i aria-hidden="true" class="codicon codicon-browser"></i><span>{a.path}</span>{#if elsewhere(a)}{" "}<em>shows {elsewhere(a)}</em>{/if}</button>
            <button class="icon" aria-label="Load {a.path} again" title="Load again" onclick={() => model.reload(canvas, a)}><i aria-hidden="true" class="codicon codicon-refresh"></i></button>
            <button class="icon" aria-label="Open {a.path} in its own window" title="Open in its own window, for a page that doesn't work here" onclick={() => core.shell?.openPage(canvas.origin + a.path).catch(fail)}><i aria-hidden="true" class="codicon codicon-link-external"></i></button>
            <button class="icon" aria-label="Take {a.path} off the canvas" title="Take off the canvas" onclick={() => model.removeArtboard(canvas, a.id)}><i aria-hidden="true" class="codicon codicon-close"></i></button>
          </div>
        {/each}
        {#each canvas.frames as f (f.name)}
          {@const a = canvas.artboards.find((x) => x.id === f.artboard)}
          {#if a}
            <iframe name={f.name} src={f.src} title={a.title || a.path} class:on={a.id === active} style:left="{a.x}px" style:top="{a.y}px" width={model.WIDTH} height={model.HEIGHT} allow="fullscreen; clipboard-read; clipboard-write; camera; microphone; geolocation"></iframe>
          {/if}
        {/each}
        {#if design.id && design.boxes.length && !marking && !altHeld && !taking}
          {@const a = place(design.frame)}
          {#if a}
            <div class="clip" style:left="{a.x}px" style:top="{a.y}px" style:width="{model.WIDTH}px" style:height="{model.HEIGHT}px">
              {#each design.boxes as b (b.id)}<div class="same" class:one={b.id === design.id} class:off={design.scope === "one" && b.id !== design.id} style:left="{b.x}px" style:top="{b.y}px" style:width="{b.width}px" style:height="{b.height}px" style:border-radius={b.round}></div>{/each}
            </div>
            {@const b = design.boxes.find((x) => x.id === design.id)}
            {#if b && b.y + b.height > 0 && b.y < model.HEIGHT}<span class="tag fixed" style:left="{a.x + Math.max(0, b.x)}px" style:top="{a.y + Math.max(0, b.y)}px">{design.layer?.from.name || design.layer?.label}</span>{/if}
          {/if}
        {/if}
        {#if design.over && design.over.id !== design.id && !marking && !altHeld && !taking}
          {@const o = design.over}
          {@const a = place(o.frame)}
          {#if a}
            <div class="clip" style:left="{a.x}px" style:top="{a.y}px" style:width="{model.WIDTH}px" style:height="{model.HEIGHT}px"><div class="same" style:left="{o.box.x}px" style:top="{o.box.y}px" style:width="{o.box.width}px" style:height="{o.box.height}px"></div></div>
            <!-- Shown small, the tag lies over other parts of the page. It only takes their clicks from who is designing. -->
            {#if cam.z >= 0.5 || (side === "design" && agentShown)}
              <button class="tag" title="Look at its design" style:left="{a.x + Math.max(0, o.box.x)}px" style:top="{a.y + Math.max(0, o.box.y)}px" onpointerenter={() => (onTag = true)} onpointerleave={() => { onTag = false; design.over = null; }} onclick={() => pick(o.frame, o.id).catch(fail)}>{design.layers.find((l) => l.id === o.id)?.from.name || o.label}<i aria-hidden="true" class="codicon codicon-edit"></i></button>
            {:else}
              <span class="tag fixed" style:left="{a.x + Math.max(0, o.box.x)}px" style:top="{a.y + Math.max(0, o.box.y)}px">{design.layers.find((l) => l.id === o.id)?.from.name || o.label}</span>
            {/if}
          {/if}
        {/if}
        {#if !taking}{#each canvas.frames as f (f.name)}
          {@const a = canvas.artboards.find((x) => x.id === f.artboard)}
          {#if a}<div class="pins" style:left="{a.x}px" style:top="{a.y}px"><Pins {comments} frame={f.name} page={f.path} width={model.WIDTH} height={model.HEIGHT} /></div>{/if}
        {/each}{/if}
        {#if mark}
          {@const a = place(mark.frame)}
          {#if a}<div class="mark" style:left="{a.x + mark.x}px" style:top="{a.y + mark.y}px" style:width="{mark.width}px" style:height="{mark.height}px"></div>{/if}
        {/if}
      </div>
      {#if (marking || altHeld) && canvas.artboards.length}<div class="layer" onpointerdown={(e) => { e.stopPropagation(); drawMark(e); }}></div>{#if marking}<p class="hint">Drag over what you want to talk about. Esc to stop.</p>{/if}{/if}
      {#if cardAt && !taking && !gliding}<CommentCard {comments} x={cardAt.x} y={cardAt.y} onask={(c) => askAbout(c).catch(fail)} onerror={fail} />{/if}
      {#if comments.placing && canvas.artboards.length}<div class="layer" onpointerdown={(e) => { e.stopPropagation(); placeComment(e).catch(fail); }}></div><p class="hint">Click on the place that the comment is about. Esc to stop.</p>{/if}
      {#if settings}<div class="over" onwheel={(e) => e.stopPropagation()} onpointerdown={(e) => e.stopPropagation()}><AgentSettings {agents} project={!!project} onclose={() => (settings = false)} /></div>{/if}
      {#if exporting && !settings && project}<div class="over sheet" class:away={taking} onwheel={(e) => e.stopPropagation()} onpointerdown={(e) => e.stopPropagation()}>
        <ExportForm project={project.name} page={exporting.page} all={exporting.all} element={exporting.element} {progress} width={model.WIDTH} height={model.HEIGHT} picture={pictureNow} onclose={() => (exporting = null)} onerror={fail} /></div>{/if}
      {#if asking && !settings}<div class="over sheet" onwheel={(e) => e.stopPropagation()} onpointerdown={(e) => e.stopPropagation()}><RequestForm {git} agent={agents.agent?.id ?? ""} onclose={() => (asking = false)} onagent={() => (settings = true)} onerror={fail} /></div>{/if}
    </div>
    {#if shownDiff && !reviewing}<DiffPanel {git} bind:shown={shownDiff} onopen={openChanged} onclose={() => (shownDiff = null)} onerror={fail} />
    {:else if code.shown && !reviewing}<CodePanel {code} {git} note={design.layer?.from.file ? { path: design.layer.from.file, line: design.layer.from.line!, text: `${design.layer.from.name || design.layer.label}${design.same.length > 1 ? `, used ${design.same.length} times` : ""} on ${shown(design.frame)}` } : null} onerror={fail} />{/if}
    {#if reviewing}<Review {agents} onclose={() => (reviewing = false)} onerror={fail} onnote={(s) => (notice = s)} />{/if}
    {#if processes.length && panel}
      <TerminalPanel {processes} {terminals} bind:chosen onrestart={(id) => act(core.restart(id))} onstop={(id) => act(core.stop(id))} onclose={() => (panel = false)} />
    {/if}
  </main>
  {#if agentShown}
    <div class="right">
      <div class="tabs" role="tablist">
        {#each [["agent", "Agent"], ["design", "Design"]] as const as [id, name] (id)}<button role="tab" aria-selected={side === id} onclick={() => openSide(id)}>{name}</button>{/each}
        <span class="space"></span><button class="icon" aria-label="Hide this column" title="Hide" onclick={() => (agentShown = false)}><i aria-hidden="true" class="codicon codicon-close"></i></button>
      </div>
      <!-- Both stay as they are while the other one is shown. -->
      <div class="part" class:away={side !== "agent"}>
        {#if project}
          <AgentPanel bind:this={agentPanel} {agents} bind:draft bind:follow pages={canvas.artboards.map((a) => a.path)} {marking} onmark={() => (marking = !marking)} onpage={pageToo} onclearmark={() => (mark = null)}
            onplan={(list) => (proposed = list)} onreview={() => (reviewing = true)} onsettings={() => (settings = true)} onerror={fail} onnote={(s) => (notice = s)} />
        {:else}<div class="rest"><p>Open a project to work on it with your agent.</p><button class="plain" onclick={() => (settings = true)}>Agent settings</button></div>{/if}
      </div>
      {#if side === "design"}<div class="part"><DesignPanel {design} page={shown(design.frame)} onask={askForChange} onopen={openFile} onerror={fail} /></div>{/if}
    </div>
  {/if}

  {#if picking}<BranchPicker {git} onclose={() => (picking = false)} oncommit={() => (left = "git")} onerror={fail} onnote={(s) => (notice = s)} />{/if}
  <footer>
    {#if git.now?.has === "yes"}<button class="toggle first" title="Change the branch" onclick={() => { notice = ""; picking = true; }}><i aria-hidden="true" class="codicon codicon-git-branch"></i>{git.now.branch || git.now.commit.slice(0, 7)}{git.count ? "*" : ""}</button>
      {#if git.count}<button class="toggle" onclick={() => (left = "git")}><i aria-hidden="true" class="codicon codicon-edit"></i>{git.count === 1 ? "1 file" : `${git.count} files`} changed</button>
      {:else if git.now.canAsk && git.now.upstream && !git.now.ahead}<button class="toggle blue" onclick={() => (asking = true)}><i aria-hidden="true" class="codicon codicon-git-pull-request-create"></i>Create pull request</button>{/if}{/if}
    <span>{#if app}<i aria-hidden="true" class="codicon codicon-globe"></i>{app}{:else}No app on the canvas{/if}</span>
    {#if code.tabs.length}<button class="toggle" aria-pressed={code.shown && !reviewing && !shownDiff} onclick={() => { code.shown = reviewing || !!shownDiff || !code.shown; reviewing = false; shownDiff = null; }}><i aria-hidden="true" class="codicon codicon-file-code"></i>Code{code.dirty.length ? `, ${code.dirty.length} not saved` : ""}</button>{/if}
    {#if processes.length}<button class="toggle" aria-pressed={panel} onclick={() => (panel = !panel)}><i aria-hidden="true" class="codicon codicon-terminal"></i>Terminal</button>{/if}
    <span class="space"></span>
    {#if agents.agent}<button class="toggle" onclick={() => (settings = !settings)}><i aria-hidden="true" class="codicon codicon-sparkle"></i>{agents.agent.name}</button>{/if}
  </footer>
</div>

<style>
  .weft { display: grid; height: 100%; grid: 35px minmax(0, 1fr) 22px / 48px 216px minmax(0, 1fr) 304px; }
  .weft.alone { grid-template-columns: 48px 216px minmax(0, 1fr) 0; }
  .side { position: absolute; right: 8px; }
  .right { display: flex; flex-direction: column; min-width: 0; min-height: 0; background: var(--panel); border-left: 1px solid var(--line); }
  .tabs { display: flex; align-items: center; gap: 16px; height: 35px; flex: none; padding: 0 8px 0 12px; border-bottom: 1px solid var(--line); }
  .tabs [role="tab"] { height: 35px; border-bottom: 1px solid transparent; margin-bottom: -1px; font-size: 12px; color: var(--ink-3); }
  .tabs [aria-selected="true"] { color: var(--ink-hi); border-color: var(--blue); }
  .part { display: flex; flex: 1; flex-direction: column; min-height: 0; }
  .part.away { display: none; }
  .rest { padding: 16px 12px; }
  .rest p { margin: 0; color: var(--ink-3); }
  header { position: relative; grid-column: 1 / -1; display: flex; align-items: center; justify-content: center; background: var(--panel); border-bottom: 1px solid var(--line); }
  h1 { margin: 0; font-size: 12px; font-weight: 400; }
  nav { display: flex; flex-direction: column; background: var(--panel); border-right: 1px solid var(--line); }
  nav button { display: grid; place-items: center; height: 48px; border-left: 2px solid transparent; color: var(--ink-3); }
  nav button { position: relative; }
  nav button i { font-size: 24px; }
  .badge { position: absolute; right: 6px; bottom: 7px; min-width: 16px; padding: 0 4px; border-radius: 8px; background: var(--blue); color: #fff; font-size: 9px; font-weight: 600; line-height: 16px; }
  nav button:hover:enabled, nav button[aria-pressed="true"] { color: var(--ink-hi); }
  nav button[aria-pressed="true"] { border-color: var(--blue); }
  nav button:disabled { opacity: 0.4; cursor: default; }
  aside { background: var(--panel); border-right: 1px solid var(--line); overflow: auto; }
  h2 { margin: 0; padding: 9px 20px 5px; font-size: 11px; font-weight: 700; }
  h2.next { margin-top: 12px; border-top: 1px solid var(--line); }
  aside p { margin: 0; padding: 2px 20px; color: var(--ink-3); }
  .row { display: flex; align-items: center; gap: 6px; width: 100%; height: 22px; padding: 0 8px 0 20px; text-align: left; }
  .row span, .name span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  button.row:hover { background: var(--hover); }
  .row.on { background: var(--sel); color: var(--ink-hi); }
  main { display: flex; flex-direction: column; min-width: 0; min-height: 0; }
  .bar { display: flex; align-items: center; gap: 4px; height: 35px; flex: none; padding: 0 8px; background: var(--panel); border-bottom: 1px solid var(--line); }
  form { display: flex; flex: 0 1 340px; gap: 6px; min-width: 120px; }
  input { flex: 1; min-width: 0; height: 24px; padding: 0 6px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--field); color: var(--ink); font: inherit; user-select: text; }
  input::placeholder { color: var(--ink-3); }
  .go { height: 24px; padding: 0 11px; border-radius: 2px; background: var(--blue); color: #fff; }
  .go:hover { background: var(--blue-hover); }
  .go:disabled { background: var(--field); color: var(--ink-3); cursor: default; }
  .space { flex: 1; }
  output { min-width: 40px; text-align: center; font-variant-numeric: tabular-nums; }
  .icon { display: grid; place-items: center; width: 22px; height: 22px; flex: none; border-radius: 5px; }
  .icon:hover { background: rgb(90 93 94 / 31%); }
  .problem { display: flex; align-items: center; gap: 8px; margin: 0; padding: 6px 12px; flex: none; background: #3a1d1d; color: var(--ink-hi); user-select: text; }
  .problem > i { color: var(--red); }
  .problem .icon { margin-left: auto; }
  .view { position: relative; flex: 1; min-height: 0; overflow: hidden; background: var(--bg); }
  .view.closeUp { position: fixed; inset: 0; z-index: 50; }
  .view.closeUp > :global(:not(.world)) { visibility: hidden; }
  .view.grab { cursor: grab; }
  .layer { position: absolute; inset: 0; z-index: 2; cursor: crosshair; }
  .hint { position: absolute; left: 50%; bottom: 16px; z-index: 2; margin: 0; padding: 5px 12px; transform: translateX(-50%); background: #202020; border: 1px solid #454545; border-radius: 4px; pointer-events: none; }
  .mark { position: absolute; border: calc(2px * var(--u)) solid var(--blue); pointer-events: none; }
  .pins { position: absolute; }
  .clip { position: absolute; overflow: hidden; pointer-events: none; }
  .same { position: absolute; border: calc(1px * var(--u)) solid color-mix(in srgb, var(--blue) 60%, transparent); }
  .same.one { border: calc(2px * var(--u)) solid var(--blue); }
  .same.off { border-color: transparent; }
  .tag { position: absolute; display: flex; align-items: center; gap: 4px; height: 18px; margin-top: -18px; padding: 0 6px; background: var(--blue); color: #fff; font-size: 12px; white-space: nowrap; transform: scale(var(--u)); transform-origin: 0 100%; }
  .tag i { font-size: 12px !important; }
  .tag.fixed { pointer-events: none; }
  .over { position: absolute; inset: 0; z-index: 4; cursor: auto; }
  .calm { background: #1d2b3a; }
  .calm > i { color: #4daafc; }
  .two { display: flex; gap: 8px; margin-top: 16px; }
  .second { height: 24px; padding: 0 11px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--field); }
  .second:hover { background: var(--line-2); }
  .view.panning { cursor: grabbing; }
  .grab iframe, .panning iframe { pointer-events: none; }
  .empty { position: absolute; inset: 0; z-index: 1; display: flex; flex-direction: column; align-items: center; justify-content: safe center; padding: 24px; overflow: auto; text-align: center; }
  .empty > h2 { padding: 0; font-size: 18px; line-height: 24px; font-weight: 400; color: var(--ink-hi); }
  .empty > p { max-width: 380px; margin: 8px 0 0; color: var(--ink-3); }
  .empty > .go { margin-top: 16px; }
  .icon:disabled { opacity: 0.4; cursor: default; }
  .plain { margin-top: 8px; color: #4daafc; }
  .plain:hover { text-decoration: underline; }
  .problem.wraps { flex-wrap: wrap; }
  .wraps span { flex: 1 1 200px; }
  .go.gone { display: none; }
  .problem .link { flex: none; color: #4daafc; }
  .problem .link:hover { text-decoration: underline; }
  nav .space { flex: 1; }
  .badge.bad { background: #c72e0f; }
  .row.more { color: var(--ink-3); }
  .row:disabled { opacity: 0.5; cursor: default; }
  .toggle { display: inline-flex; align-items: center; gap: 4px; height: 21px; padding: 0 6px; margin-left: 8px; }
  .toggle.first { margin-left: 0; margin-right: 8px; }
  .toggle.first + .toggle { margin: 0 8px 0 0; }
  .toggle.blue { background: var(--blue); color: #fff; }
  .toggle.blue:hover { background: var(--blue-hover); }
  .over.sheet { position: fixed; z-index: 55; padding: 64px 24px; overflow: auto; background: rgb(0 0 0 / 55%); }
  .over.away { visibility: hidden; }
  .toggle:hover { background: rgb(255 255 255 / 12%); }
  .world { position: absolute; left: 0; top: 0; transform-origin: 0 0; }
  .world.gliding { transition: transform 0.25s cubic-bezier(0.2, 0, 0, 1); }
  iframe { position: absolute; border: 0; background: #fff; }
  iframe.on { outline: calc(1px * var(--u)) solid var(--blue); }
  /* Drawn at the size of the interface at every zoom. */
  .tab { position: absolute; display: flex; align-items: center; height: 26px; margin-top: -26px; padding: 0 2px 0 8px; background: var(--panel); border: 1px solid var(--line); border-bottom: 0; color: var(--ink-3); transform: scale(var(--u)); transform-origin: 0 100%; }
  .tab.on { color: var(--ink-hi); }
  .name { display: flex; align-items: center; gap: 6px; min-width: 0; padding-right: 6px; }
  em { font-style: normal; color: #e2c08d; white-space: nowrap; }
  .tab .icon { opacity: 0; }
  .tab:hover .icon, .tab:focus-within .icon { opacity: 1; }
  footer { grid-column: 1 / -1; display: flex; align-items: center; padding: 0 8px; background: var(--panel); border-top: 1px solid var(--line); font-size: 12px; }
  footer span { display: inline-flex; align-items: center; gap: 4px; }
  footer i { font-size: 14px !important; }
  @media (prefers-reduced-motion: reduce) { .world.gliding { transition: none; } }
</style>
