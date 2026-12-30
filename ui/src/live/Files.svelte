<script lang="ts">
  import { SvelteMap, SvelteSet } from "svelte/reactivity";
  import { tick, untrack } from "svelte";
  import type { Code } from "./code.svelte.ts";
  import { fileIcon, focused } from "./icons.ts";
  import { letter, meaning } from "./git.svelte.ts";
  import { Rows } from "./rows.svelte.ts";
  import { settings } from "./settings.svelte.ts";
  import Sheet from "./Sheet.svelte";

  let { code, kinds, project, folder = "", drawn, fresh, onopen, ongoto, onwrote, onerror, onnote, onreveal }: {
    code: Code; kinds: Map<string, string>; onopen: (path: string) => void; ongoto: () => void;
    onnote: (s: string, brief?: boolean) => void; onwrote: () => void; project: string; folder?: string;
    drawn: string /* the design on the canvas */; fresh: unknown; onerror: (e: unknown) => void;
    onreveal?: (path: string) => void;
  } = $props();

  interface Item { name: string; dir?: boolean; ignored?: boolean }
  const DRAG_MIME = "application/x-weft-files";
  const revealLabel = /Mac/.test(navigator.platform) ? "Reveal in Finder" : "Reveal in File Explorer";
  const known = new SvelteMap<string, Item[]>();
  const open = new SvelteMap<string, boolean>([["", true]]);
  const selected = new SvelteSet<string>();
  let anchor = $state("");
  let making = $state<string | null>(null);
  let makingKind = $state<"file" | "folder">("file");

  async function read(dir: string) {
    try {
      const list = await code.tree(dir);
      if (JSON.stringify(list) !== JSON.stringify(known.get(dir))) known.set(dir, list);
    } catch (e) {
      known.delete(dir); // the folder is gone
      open.delete(dir);
      if (!dir) onerror(e);
    }
  }
  // What was deleted here and can come back.
  let gone = $state.raw<{ path: string; sum: string }[]>([]);
  let all = $state(false);
  let goneTurn = 0;
  const again = async () => {
    const n = ++goneTurn;
    code.past<{ path: string; sum: string }[]>("history/gone", {}).then((l) => { if (n === goneTurn) gone = l; }, (e) => { if (n === goneTurn) onerror(e); });
    await Promise.all([...open].filter(([, is]) => is).map(([d]) => read(d)));
  };
  async function bring(f: { path: string; sum: string }) {
    try {
      await code.past("history/bring", f);
      onwrote();
      again();
    } catch (e) {
      onerror(e);
    }
  }
  $effect(() => {
    void fresh;
    untrack(() => { again(); });
  });

  // The file in front is shown in its folder.
  $effect(() => {
    const parts = front.split("/").slice(0, -1);
    untrack(() => {
      parts.forEach((_, i) => {
        const d = parts.slice(0, i + 1).join("/");
        if (!open.get(d)) {
          open.set(d, true);
          read(d);
        }
      });
    });
  });

  const front = $derived(drawn && !code.shown ? drawn : code.path);
  const rows = $derived.by(() => {
    const out: { path: string; depth: number; item: Item; at: number; of: number }[] = [];
    const add = (dir: string, depth: number) => {
      const list = known.get(dir) ?? [];
      for (const [at, item] of list.entries()) {
        const path = dir ? `${dir}/${item.name}` : item.name;
        out.push({ path, depth, item, at: at + 1, of: list.length });
        if (item.dir && open.get(path)) add(path, depth + 1);
      }
    };
    add("", 0);
    return out;
  });

  let naming = $state(""); // the one that gets another name
  // Of many files, only the rows in sight are there, and the one that the keys are at.
  const sight = new Rows();
  let held = $state("");
  const places = $derived(new Map(rows.map((r, i) => [r.path, i])));
  const shown = $derived(sight.shown(rows.length, [places.get(front) ?? 0, places.get(held) ?? -1, places.get(naming) ?? -1]));
  async function focus(path: string) {
    if (!row(path) && places.has(path)) {
      held = path;
      await tick();
    }
    row(path)?.focus();
  }

  /** The focus goes on to another row only if the person has not gone anywhere meanwhile: the next key would be for the wrong file. */
  function goOn(was: string, to: string) {
    const at = document.activeElement as HTMLElement | null;
    if (!at || at === document.body || at.dataset.file === was) return focus(to);
  }

  /** Changed files are coloured, and the folders they are in. */
  const folders = $derived(new Set([...kinds.keys()].flatMap((p) => p.split("/").slice(0, -1).map((_, i, all) => all.slice(0, i + 1).join("/")))));
  const mood = (path: string, item: Item) => (item.dir ? (folders.has(path) ? "changed" : "") : kinds.get(path) ?? "");

  function use(path: string, item: Item) {
    if (!item.dir) return onopen(path);
    open.set(path, !open.get(path));
    if (open.get(path)) read(path);
  }

  // Multi-select helpers
  const base = (p: string) => p.slice(p.lastIndexOf("/") + 1);
  const dirOf = (p: string) => p.slice(0, p.lastIndexOf("/") + 1);
  const parentOf = (p: string) => { const s = p.lastIndexOf("/"); return s >= 0 ? p.slice(0, s) : ""; };
  const absPath = (rel: string) => {
    if (!folder) return rel;
    const win = folder.includes("\\") && !folder.includes("/");
    const root = folder.replace(/[\\/]+$/, "");
    return win ? `${root}\\${rel.replaceAll("/", "\\")}` : `${root}/${rel}`;
  };
  function prunedPaths(list: string[]) {
    const sorted = [...new Set(list)].sort((a, b) => a.length - b.length);
    const out: string[] = [];
    for (const p of sorted) {
      if (!out.some((anc) => p.startsWith(`${anc}/`))) out.push(p);
    }
    return out;
  }
  function setSingleSelection(path: string) {
    selected.clear();
    selected.add(path);
    anchor = path;
  }
  function selectRange(toPath: string) {
    const startPath = anchor || front || toPath;
    const a = rows.findIndex((r) => r.path === startPath);
    const b = rows.findIndex((r) => r.path === toPath);
    if (a < 0 || b < 0) return setSingleSelection(toPath);
    const [lo, hi] = a <= b ? [a, b] : [b, a];
    selected.clear();
    for (let k = lo; k <= hi; k++) selected.add(rows[k].path);
    if (!anchor) anchor = startPath;
  }
  function targetsFor(path: string) {
    if (!path) return [];
    if (selected.has(path) && selected.size > 0) {
      const order = new Map(rows.map((r, i) => [r.path, i]));
      return [...selected].sort((a, b) => (order.get(a) ?? Number.MAX_SAFE_INTEGER) - (order.get(b) ?? Number.MAX_SAFE_INTEGER));
    }
    return [path];
  }
  function rowClick(e: MouseEvent, path: string, item: Item) {
    if (e.shiftKey) {
      e.preventDefault();
      selectRange(path);
      focus(path);
      return;
    }
    if (e.metaKey || e.ctrlKey) {
      e.preventDefault();
      if (selected.has(path)) selected.delete(path);
      else selected.add(path);
      anchor = path;
      focus(path);
      return;
    }
    setSingleSelection(path);
    use(path, item);
  }
  function collapseAll() {
    for (const k of [...open.keys()]) {
      if (k !== "") open.delete(k);
    }
    selected.clear();
    anchor = "";
  }
  function startMaking(kind: "file" | "folder", dir: string) {
    makingKind = kind;
    making = dir;
  }
  function headerDir() {
    const pick = selected.size === 1 ? [...selected][0] : code.path;
    if (!pick) return "";
    const rowItem = rows.find((r) => r.path === pick)?.item;
    return rowItem?.dir ? `${pick}/` : dirOf(pick);
  }

  let [sought, soughtAt] = ["", 0];
  function key(e: KeyboardEvent, i: number) {
    const { path, item } = rows[i];
    const go = (n: number) => {
      if (!rows[n]) return;
      setSingleSelection(rows[n].path);
      focus(rows[n].path);
    };
    const extend = (n: number) => {
      if (!rows[n]) return;
      selectRange(rows[n].path);
      focus(rows[n].path);
    };
    if ((e.metaKey || e.ctrlKey) && !e.altKey && e.key.toLowerCase() === "a") {
      selected.clear();
      for (const r of rows) selected.add(r.path);
      if (!anchor && rows[0]) anchor = rows[0].path;
    } else if (e.key === "ArrowDown") { if (e.shiftKey) extend(i + 1); else go(i + 1); }
    else if (e.key === "ArrowUp") { if (e.shiftKey) extend(i - 1); else go(i - 1); }
    else if (e.key === "ArrowRight" && item.dir) { if (open.get(path)) go(i + 1); else use(path, item); }
    else if (e.key === "ArrowLeft") {
      if (item.dir && open.get(path)) use(path, item);
      else {
        const slash = path.lastIndexOf("/");
        if (slash >= 0) go(rows.findIndex((r) => r.path === path.slice(0, slash)));
      }
    }
    else if (e.key === "Enter" || e.key === " ") { setSingleSelection(path); use(path, item); }
    else if (e.key === "Home") { if (e.shiftKey) extend(0); else go(0); }
    else if (e.key === "End") { if (e.shiftKey) extend(rows.length - 1); else go(rows.length - 1); }
    else if (e.key === "Escape" && selected.size > 1) { setSingleSelection(path); }
    else if (e.key.length === 1 && !e.ctrlKey && !e.metaKey && !e.altKey) { // the first letters of a name
      sought = (e.timeStamp - soughtAt < 800 ? sought : "") + e.key.toLowerCase();
      soughtAt = e.timeStamp;
      const from = sought.length > 1 ? i : i + 1;
      const found = [...rows.slice(from), ...rows.slice(0, from)].find((r) => r.item.name.toLowerCase().startsWith(sought));
      if (found) { setSingleSelection(found.path); focus(found.path); }
    } else if (e.key === "F2") rename(path);
    else if (e.key === "Delete" || (e.key === "Backspace" && e.metaKey)) askMany(targetsFor(path));
    else if (e.key === "ContextMenu" || (e.key === "F10" && e.shiftKey)) {
      const b = (e.currentTarget as HTMLElement).getBoundingClientRect();
      choices(path, b.left + 24, b.bottom);
    }
    else return;
    e.preventDefault();
  }

  // Internal drag & drop (and compatible with Composer.svelte via application/x-weft-files)
  let draggingPaths = $state.raw<string[]>([]);
  let dragTarget = $state<string | null>(null);
  let expandTimer = 0;
  let expandFor = "";
  $effect(() => () => clearTimeout(expandTimer));

  function clearExpand() {
    clearTimeout(expandTimer);
    expandTimer = 0;
    expandFor = "";
  }
  function clearDrag() {
    clearExpand();
    draggingPaths = [];
    dragTarget = null;
  }
  function scheduleExpand(dir: string) {
    if (expandFor === dir) return;
    clearExpand();
    expandFor = dir;
    expandTimer = window.setTimeout(() => {
      expandTimer = 0;
      expandFor = "";
      if (dragTarget === dir && !open.get(dir)) {
        open.set(dir, true);
        read(dir);
      }
    }, 500);
  }
  function canDropInto(sources: string[], targetDir: string) {
    if (!sources.length) return false;
    for (const src of sources) {
      if (targetDir === src || targetDir.startsWith(`${src}/`)) return false;
    }
    return sources.some((src) => parentOf(src) !== targetDir);
  }
  function onDragStart(e: DragEvent, path: string) {
    if (!e.dataTransfer || naming === path) return;
    const raw = selected.has(path) && selected.size > 0 ? [...selected] : [path];
    const paths = prunedPaths(raw);
    if (!selected.has(path)) setSingleSelection(path);
    draggingPaths = paths;
    e.dataTransfer.effectAllowed = "copyMove";
    e.dataTransfer.setData(DRAG_MIME, JSON.stringify(paths));
    e.dataTransfer.setData("text/plain", paths.join("\n"));
  }
  function onRowDragOver(e: DragEvent, r: { path: string; item: Item }) {
    if (!e.dataTransfer?.types.includes(DRAG_MIME)) return;
    const targetDir = r.item.dir ? r.path : parentOf(r.path);
    const sources = draggingPaths.length ? draggingPaths : [r.path];
    if (!canDropInto(sources, targetDir)) {
      if (dragTarget !== null) dragTarget = null;
      clearExpand();
      return;
    }
    e.preventDefault();
    e.stopPropagation();
    e.dataTransfer.dropEffect = "move";
    dragTarget = targetDir;
    if (r.item.dir && !open.get(r.path)) scheduleExpand(r.path);
    else clearExpand();
  }
  function onRowDragLeave(e: DragEvent, r: { path: string; item: Item }) {
    const targetDir = r.item.dir ? r.path : parentOf(r.path);
    if (expandFor === r.path) clearExpand();
    if (dragTarget === targetDir && !(e.currentTarget as HTMLElement).contains(e.relatedTarget as Node | null)) {
      dragTarget = null;
    }
  }
  function onRowDrop(e: DragEvent, r: { path: string; item: Item }) {
    if (!e.dataTransfer?.types.includes(DRAG_MIME)) return;
    e.preventDefault();
    e.stopPropagation();
    const targetDir = r.item.dir ? r.path : parentOf(r.path);
    const sources = parseDragged(e.dataTransfer);
    clearDrag();
    void moveItems(sources, targetDir);
  }
  function onTreeDragOver(e: DragEvent) {
    if (!e.dataTransfer?.types.includes(DRAG_MIME)) return;
    if (!canDropInto(draggingPaths, "")) return;
    e.preventDefault();
    e.dataTransfer.dropEffect = "move";
    clearExpand();
    dragTarget = "";
  }
  function onTreeDragLeave(e: DragEvent) {
    if (dragTarget === "" && !(e.currentTarget as HTMLElement).contains(e.relatedTarget as Node | null)) {
      dragTarget = null;
    }
  }
  function onTreeDrop(e: DragEvent) {
    if (!e.dataTransfer?.types.includes(DRAG_MIME)) return;
    e.preventDefault();
    const sources = parseDragged(e.dataTransfer);
    clearDrag();
    void moveItems(sources, "");
  }
  function parseDragged(dt: DataTransfer): string[] {
    const raw = dt.getData(DRAG_MIME);
    if (raw) {
      try {
        const parsed = JSON.parse(raw);
        if (Array.isArray(parsed)) return parsed.filter((x): x is string => typeof x === "string" && x.length > 0);
      } catch {
        // fallback to in-memory draggingPaths
      }
    }
    return draggingPaths;
  }

  async function moveItems(raw: string[], targetDir: string) {
    const sources = prunedPaths(raw);
    if (!canDropInto(sources, targetDir)) return;
    const was = drawn;
    try {
      const r = await code.moveMany(sources, targetDir);
      if (!r.moved.length) return;
      for (const { from, to } of r.moved) {
        follow(was, from, to);
        for (const [k, is] of [...open]) {
          if (k === from || k.startsWith(`${from}/`)) {
            open.delete(k);
            known.delete(k);
            if (is) open.set(to + k.slice(from.length), true);
          }
        }
      }
      selected.clear();
      for (const { to } of r.moved) selected.add(to);
      if (r.moved.length === 1) anchor = r.moved[0].to;
      const whereLabel = targetDir ? ` to ${targetDir}` : " to root";
      last = r.id
        ? {
            says: r.moved.length === 1 ? `Moved ${base(r.moved[0].from)}${whereLabel}.` : `Moved ${r.moved.length} items${whereLabel}.`,
            op: r.id,
            backMany: r.moved.map(({ from, to }) => [to, from] as [string, string]),
          }
        : null;
      onwrote();
      const dirs = new Set([targetDir, ...r.moved.map((m) => parentOf(m.from))]);
      if (targetDir) open.set(targetDir, true);
      await Promise.all([again(), ...[...dirs].map((d) => read(d))]);
    } catch (e) {
      onerror(e);
    }
  }

  // What can be done with a file, by its menu or the keys.
  let menu = $state<{ path: string; x: number; y: number } | null>(null);
  let name = $state("");
  let last = $state<{ says: string; op: number; back?: [string, string]; backMany?: [string, string][]; drawn?: string; drawnMany?: string[] } | null>(null); // it can be taken back
  let undoing = $state(false);
  const row = (path: string) => document.querySelector<HTMLElement>(`[data-file="${CSS.escape(path)}"]`);
  const indent = (depth: number) => Math.min(depth, 8) * 14;
  let monacoWarmed = false;
  const warmMonaco = () => { if (!monacoWarmed) { monacoWarmed = true; void import("./editor.ts").catch(() => {}); } };
  const dirtyPaths = $derived(new Set(code.tabs.filter((t) => t.dirty).map((t) => t.path)));
  const statusOf = (item: Item, dirty: boolean, m: string) => {
    const parts: string[] = [];
    if (dirty) parts.push("Unsaved");
    if (m) parts.push(item.dir ? "Contains changes" : meaning[m as keyof typeof meaning] ?? m);
    return parts.length ? parts.join(", ") : undefined;
  };
  const choices = (path: string, x: number, y: number) => {
    if (path && !selected.has(path)) setSingleSelection(path);
    menu = { path, x, y };
  };
  const itemByPath = (p: string) => rows.find((r) => r.path === p)?.item;
  const copyPaths = (list: string[], abs: boolean, focusBack: string) => {
    const text = list.map((p) => (abs ? absPath(p) : p)).join("\n");
    const says = list.length > 1 ? `${list.length} paths are copied.` : abs ? "The path is copied." : "The relative path is copied.";
    navigator.clipboard.writeText(text).then(() => onnote(says, true), onerror);
    tick().then(() => { if (focusBack && document.activeElement === document.body) focus(focusBack); });
  };
  const what = $derived.by(() => {
    if (!menu) return [] as [string, string, () => unknown][];
    const p = menu.path;
    const targets = p ? targetsFor(p) : [];
    const targetDir = p ? (itemByPath(p)?.dir ? `${p}/` : dirOf(p)) : "";
    if (!p) {
      return [
        ["New file", "", () => startMaking("file", targetDir)],
        ["New folder", "", () => startMaking("folder", targetDir)],
      ] as [string, string, () => unknown][];
    }
    if (targets.length > 1) {
      const filesOnly = targets.filter((t) => !itemByPath(t)?.dir);
      const out: [string, string, () => unknown][] = [];
      if (filesOnly.length) {
        const cap = Math.min(filesOnly.length, 15);
        out.push([`Open (${cap})`, "", () => { for (const f of filesOnly.slice(0, 15)) onopen(f); }]);
      }
      out.push(
        [`Copy Relative Paths (${targets.length})`, "", () => copyPaths(targets, false, p)],
        [`Copy Paths (${targets.length})`, "", () => copyPaths(targets, true, p)],
        [`Delete (${targets.length})`, "Del", () => askMany(targets)],
      );
      return out;
    }
    const single = targets[0];
    const isDir = !!itemByPath(single)?.dir;
    const out: [string, string, () => unknown][] = [
      ["New file", "", () => startMaking("file", targetDir)],
      ["New folder", "", () => startMaking("folder", targetDir)],
      ["Rename", "F2", () => rename(single)],
      ["Duplicate", "", () => duplicateItem(single, isDir)],
      ["Delete", "Del", () => askMany([single])],
      ["Copy Relative Path", "", () => copyPaths([single], false, single)],
      ["Copy Path", "", () => copyPaths([single], true, single)],
    ];
    if (onreveal && folder) out.push([revealLabel, "", () => onreveal(single)]);
    return out;
  });
  function pick(fn: () => unknown) {
    menu = null;
    fn();
  }
  function setupMenu(node: HTMLElement) {
    const place = () => {
      if (!menu) return;
      const r = node.getBoundingClientRect();
      const pad = 8;
      const x = Math.max(pad, Math.min(menu.x, innerWidth - r.width - pad));
      const y = Math.max(pad, Math.min(menu.y, innerHeight - r.height - pad));
      if (x !== menu.x || y !== menu.y) menu = { ...menu, x, y };
    };
    tick().then(() => {
      place();
      node.querySelector<HTMLElement>("button:not(:disabled)")?.focus();
    });
  }
  function menuKey(e: KeyboardEvent) {
    const all = [...(e.currentTarget as HTMLElement).querySelectorAll<HTMLElement>("button:not(:disabled)")];
    if (!all.length) return;
    const at = all.indexOf(document.activeElement as HTMLElement);
    if (e.key === "Escape" || e.key === "Tab") { const p = menu?.path ?? ""; menu = null; if (p) focus(p); }
    else if (e.key === "ArrowDown") all[(at + 1) % all.length].focus();
    else if (e.key === "ArrowUp") all[(at - 1 + all.length) % all.length].focus();
    else if (e.key === "Home") all[0].focus();
    else if (e.key === "End") all[all.length - 1].focus();
    else return;
    e.preventDefault();
    e.stopPropagation();
  }
  function rename(path: string) {
    naming = path;
    name = base(path);
  }
  /** Chooses the name without its ending. */
  function chosen(node: HTMLInputElement) {
    node.focus();
    const dot = name.lastIndexOf(".");
    tick().then(() => node.setSelectionRange(0, dot > 0 ? dot : name.length)); // once the name is in it
  }
  /** A design that is on the canvas stays there under its other name. */
  const follow = (was: string, from: string, to: string) => { if (was === from || was.startsWith(`${from}/`)) onopen(to + was.slice(from.length)); };
  async function named() {
    const from = naming;
    const to = dirOf(from) + name.trim();
    naming = "";
    if (!from || !name.trim() || to === from) return;
    const was = drawn;
    try {
      const r = await code.move(from, to);
      follow(was, from, to);
      for (const [k, is] of [...open]) {
        if (k === from || k.startsWith(`${from}/`)) {
          open.delete(k);
          known.delete(k);
          if (is) open.set(to + k.slice(from.length), true);
        }
      }
      if (selected.has(from)) { selected.delete(from); selected.add(to); }
      if (anchor === from) anchor = to;
      last = r.op ? { says: `${base(from)} is now ${name.trim()}.`, op: r.op, back: [to, from] } : null;
      onwrote();
      await Promise.all([again(), read(parentOf(to))]);
      await tick();
      await goOn(from, to);
    } catch (e) {
      onerror(e);
    }
  }
  async function duplicateItem(path: string, isDir: boolean) {
    try {
      const created = await code.duplicate(path, isDir);
      if (!created) return;
      onwrote();
      await Promise.all([again(), read(parentOf(created))]);
      await tick();
      setSingleSelection(created);
      focus(created);
    } catch (e) {
      onerror(e);
    }
  }
  let sure = $state<{ paths: string[]; dirCount: number; singleDir: boolean } | null>(null); // whether it should be deleted
  let asks = $state(true);
  function cancelSure() {
    const p = sure?.paths[0] ?? "";
    sure = null;
    if (p) tick().then(() => { if (document.activeElement === document.body) focus(p); });
  }
  function askMany(rawPaths: string[]) {
    const paths = prunedPaths(rawPaths);
    if (!paths.length) return;
    if (!settings.now["files.confirmDelete"]) return void removeMany(paths);
    asks = true;
    const dirCount = paths.filter((p) => !!itemByPath(p)?.dir).length;
    sure = { paths, dirCount, singleDir: paths.length === 1 && dirCount === 1 };
  }
  async function yes() {
    const paths = sure!.paths;
    sure = null;
    if (!asks) settings.set("files.confirmDelete", false).catch(onerror);
    await tick();
    await removeMany(paths);
  }
  async function removeMany(paths: string[]) {
    if (paths.length === 1) return removeSingle(paths[0]);
    const pathSet = new Set(paths);
    const wasDrawn = paths.some((p) => drawn === p || drawn.startsWith(`${p}/`)) ? drawn : "";
    const firstIdx = rows.findIndex((r) => pathSet.has(r.path));
    const next = rows.slice(firstIdx + 1).find((r) => !paths.some((p) => r.path === p || r.path.startsWith(`${p}/`))) ?? rows[firstIdx - 1];
    try {
      const r = await code.removeMany(paths);
      const removed = r.removed.length ? r.removed : paths;
      for (const path of removed) {
        for (const k of [...open.keys()]) {
          if (k === path || k.startsWith(`${path}/`)) { open.delete(k); known.delete(k); }
        }
        selected.delete(path);
      }
      last = r.id ? { says: `Deleted ${removed.length} items.`, op: r.id, drawn: wasDrawn } : null;
      onwrote();
      const activeEl = document.activeElement as HTMLElement | null;
      const here = !activeEl || activeEl === document.body || (activeEl.dataset.file ? pathSet.has(activeEl.dataset.file) : false);
      await again();
      await tick();
      if (here && next) await goOn(paths[0], next.path);
    } catch (e) {
      onerror(e);
    }
  }
  async function removeSingle(path: string) {
    const was = drawn === path || drawn.startsWith(`${path}/`) ? drawn : "";
    const at = rows.findIndex((r) => r.path === path);
    const next = rows.slice(at + 1).find((r) => !r.path.startsWith(`${path}/`)) ?? rows[at - 1];
    try {
      const r = await code.remove(path);
      for (const k of [...open.keys()]) {
        if (k === path || k.startsWith(`${path}/`)) { open.delete(k); known.delete(k); }
      }
      selected.delete(path);
      last = r.op ? { says: `${base(path)} is deleted${r.files > 1 ? `, with ${r.files} files` : ""}.`, op: r.op, drawn: was } : null;
      onwrote();
      const activeEl = document.activeElement as HTMLElement | null; // it goes with the file
      const here = !activeEl || activeEl === document.body || activeEl.dataset.file === path;
      await again();
      await tick();
      if (here && next) await goOn(path, next.path);
    } catch (e) {
      onerror(e);
    }
  }
  async function undo() {
    const l = last;
    if (!l || undoing) return;
    undoing = true;
    try {
      const { left } = await code.past<{ left: string[] }>("history/undo", { id: l.op });
      if (last === l) last = null;
      const was = drawn;
      if (l.backMany?.length && !left.length) {
        const pairs = l.backMany.map(([from, to]) => ({ from, to }));
        await code.movedMany(pairs);
        for (const { from, to } of pairs) {
          follow(was, from, to);
          for (const [k, is] of [...open]) {
            if (k === from || k.startsWith(`${from}/`)) {
              open.delete(k);
              known.delete(k);
              if (is) open.set(to + k.slice(from.length), true);
            }
          }
        }
      }
      if (l.back && !left.length) { await code.moved(...l.back); follow(was, ...l.back); }
      if (l.drawn && !left.length) onopen(l.drawn);
      if (left.length) onnote(`${left.join(", ")} changed since then, so weft left it alone.`);
      onwrote();
      again();
    } catch (e) {
      onerror(e);
    } finally {
      undoing = false;
    }
  }

  async function make() {
    const path = making?.trim().replace(/^\/+/, "");
    const kind = makingKind;
    making = null;
    if (!path) return;
    try {
      if (kind === "folder") {
        const ok = await code.mkdir(path);
        if (!ok) {
          onnote(`${path} could not be created.`, true);
          return;
        }
        const parts = path.split("/");
        for (let i = 1; i < parts.length; i++) open.set(parts.slice(0, i).join("/"), true);
        onwrote();
        await again();
        await tick();
        setSingleSelection(path);
        focus(path);
      } else {
        const ok = await code.create(path);
        if (!ok) onnote(`${path} already exists.`, true);
        again();
      }
    } catch (e) {
      onerror(e);
    }
  }
</script>

<svelte:window onfocus={() => { again(); }} />

<div class="top"><h2 title={project}>{project}</h2>
  <button class="icon" aria-label="Go to a file" title="Go to a file (Ctrl+P)" onclick={ongoto}><i aria-hidden="true" class="codicon codicon-go-to-file"></i></button>
  <button class="icon" aria-label="New file" title="New file" onclick={() => startMaking("file", headerDir())}><i aria-hidden="true" class="codicon codicon-new-file"></i></button>
  <button class="icon" aria-label="New folder" title="New folder" onclick={() => startMaking("folder", headerDir())}><i aria-hidden="true" class="codicon codicon-new-folder"></i></button>
  <button class="icon" aria-label="Collapse all folders" title="Collapse all folders" onclick={collapseAll}><i aria-hidden="true" class="codicon codicon-collapse-all"></i></button>
  <button class="icon" aria-label="Read the folders again" title="Read the folders again" onclick={() => { again(); }}><i aria-hidden="true" class="codicon codicon-refresh"></i></button></div>
{#if making !== null}
  <input use:focused aria-label={makingKind === "folder" ? "Name of the new folder, with its parent" : "Name of the new file, with its folder"} placeholder={makingKind === "folder" ? "folder/name" : "folder/name.txt"} spellcheck="false" bind:value={making} onkeydown={(e) => { if (e.key === "Enter") make(); else if (e.key === "Escape") { e.stopPropagation(); making = null; } }} onblur={() => { if (!making?.trim()) making = null; }} />
{/if}
{#if last}<div class="note" role="status"><span>{last.says}</span><button disabled={undoing} onclick={undo}>Undo</button><button class="icon shut" aria-label="Dismiss" title="Dismiss" disabled={undoing} onclick={() => (last = null)}><i aria-hidden="true" class="codicon codicon-close"></i></button></div>{/if}
<!-- svelte-ignore a11y_interactive_supports_focus -->
<div role="tree" aria-multiselectable="true" class="tree" class:drop-root={dragTarget === ""} aria-label="Files" use:sight.watch={rows.length} style:padding-bottom="{sight.below(rows.length, shown)}px" onfocusin={(e) => (held = (e.target as HTMLElement).dataset.file ?? held)} ondragover={onTreeDragOver} ondragleave={onTreeDragLeave} ondrop={onTreeDrop} oncontextmenu={(e) => { e.preventDefault(); choices("", e.clientX, e.clientY); }}>
  {#each shown as { i, above } (rows[i].path)}{@const r = rows[i]}
    {#if naming === r.path}
      <input style:margin-top="{above}px" style:margin-left="{12 + indent(r.depth)}px" style:width="calc(100% - {24 + indent(r.depth)}px)" aria-label="New name of {r.item.name}" spellcheck="false" use:chosen bind:value={name} onkeydown={(e) => { if (e.key === "Enter") named(); else if (e.key === "Escape") { naming = ""; tick().then(() => focus(r.path)); } e.stopPropagation(); }} onblur={() => { if (!name.trim() || name.trim() === base(r.path)) naming = ""; }} />
    {:else}
    {@const m = mood(r.path, r.item)}
    {@const dirty = dirtyPaths.has(r.path)}
    {@const status = statusOf(r.item, dirty, m)}
    {@const isActive = r.path === front}
    {@const isSel = selected.has(r.path)}
    <div class="row knot" class:on={isActive} class:sel={isSel && !isActive} class:drop-target={r.item.dir && dragTarget === r.path} class:dim={r.item.ignored} role="treeitem" aria-label={r.item.name} aria-describedby={status ? `file-status-${i}` : undefined} aria-selected={isActive || isSel} aria-expanded={r.item.dir ? !!open.get(r.path) : undefined} aria-level={r.depth + 1} aria-posinset={r.at} aria-setsize={r.of} data-file={r.path} tabindex={isActive || (!i && !rows.some((x) => x.path === front)) ? 0 : -1} draggable="true"
      style:margin-top="{above}px" style:padding-left="{12 + indent(r.depth)}px" title={r.path} onpointerenter={r.item.dir ? undefined : warmMonaco} onclick={(e) => rowClick(e, r.path, r.item)} onkeydown={(e) => key(e, i)}
      ondragstart={(e) => onDragStart(e, r.path)} ondragover={(e) => onRowDragOver(e, r)} ondragleave={(e) => onRowDragLeave(e, r)} ondrop={(e) => onRowDrop(e, r)} ondragend={clearDrag}
      oncontextmenu={(e) => { e.preventDefault(); e.stopPropagation(); choices(r.path, e.clientX, e.clientY); }}>
      {#if r.item.dir}<i aria-hidden="true" class="codicon codicon-chevron-{open.get(r.path) ? 'down' : 'right'}"></i>{:else}<i aria-hidden="true" class="codicon codicon-{fileIcon(r.path)} leaf"></i>{/if}
      <span class={m}>{r.item.name}</span>{#if dirty}<i aria-hidden="true" class="codicon codicon-circle-filled dot" title="Not saved"></i>{/if}{#if m}<span class="letter" aria-hidden="true">{r.item.dir ? "•" : letter[m as keyof typeof letter]}</span>{/if}{#if status}<span id="file-status-{i}" class="sr">{status}</span>{/if}
    </div>
    {/if}
  {/each}
</div>
{#if known.get("")?.length === 0}<p>This folder is empty. Make a file with the button above, or ask your agent.</p>{/if}
{#if sure}<Sheet label={sure.paths.length > 1 ? `Delete ${sure.paths.length} items?` : `Delete ${base(sure.paths[0])}?`} wide={380} onclose={cancelSure}>
  <p class="ask">{sure.paths.length > 1 ? (sure.dirCount ? "Selected files and folders (including everything inside them)" : "Selected files") : sure.singleDir ? "All that is in this folder is deleted, too. Files" : "It"} can be brought back in Files, under “Deleted in weft”.</p>
  <div class="ask"><label><input type="checkbox" checked={!asks} onchange={(e) => (asks = !e.currentTarget.checked)} />Don't ask again</label>
    <button class="second" onclick={cancelSure}>Cancel</button><button class="go" data-first onclick={yes}>Delete</button></div></Sheet>{/if}
{#if menu}
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
  <div class="behind" onclick={() => (menu = null)} oncontextmenu={(e) => { e.preventDefault(); menu = null; }}></div>
  <div class="menu" role="menu" tabindex="-1" aria-label={menu.path || project} style:left="{menu.x}px" style:top="{menu.y}px" use:setupMenu onkeydown={menuKey}>
    {#each what as [label, keys, fn] (label)}<button role="menuitem" onclick={() => pick(fn)}><span>{label}</span>{#if keys}<small>{keys}</small>{/if}</button>{/each}
  </div>
{/if}
{#if gone.length}
  <h3>Deleted in weft</h3>
  {#each gone.slice(0, all ? 200 : 5) as f (f.path)}<div class="row was" title={f.path}><i aria-hidden="true" class="codicon codicon-trash leaf"></i><span>{f.path}</span><button onclick={() => bring(f)} aria-label="Bring {f.path} back">Bring back</button></div>{/each}
  {#if gone.length > 5 && !all}<button class="rest" onclick={() => (all = true)}>Show {Math.min(gone.length, 200) - 5} more{gone.length > 200 ? ` (first 200 of ${gone.length})` : ""}</button>{/if}
{/if}

<style>
  .tree { display: flow-root; min-height: 24px; }
  .tree.drop-root { outline: 1px solid var(--focus); outline-offset: -1px; }
  .top { display: flex; align-items: center; height: 40px; padding: 0 8px 0 12px; }
  .top .icon { color: var(--ink); }
  h2 { flex: 1; min-width: 0; margin: 0; overflow: hidden; text-overflow: ellipsis; font-size: 13px; font-weight: 600; white-space: nowrap; color: var(--ink-hi); }
  .icon { display: grid; place-items: center; width: 24px; height: 24px; flex: none; border-radius: 2px; }
  .icon:hover { background: var(--hover-2); }
  input { width: calc(100% - 24px); height: 28px; margin: 0 12px 6px; padding: 0 10px; border: 1px solid var(--ink-hi); border-radius: 2px; outline: 0; background: var(--field); color: var(--ink); font: 12px var(--mono); user-select: text; }
  .behind { position: fixed; inset: 0; z-index: 60; }
  .menu { position: fixed; z-index: 61; min-width: 196px; width: max-content; max-width: 280px; padding: 4px; border-radius: 2px; background: var(--over); box-shadow: 0 0 0 3px var(--panel); }
  .menu button { display: flex; align-items: center; gap: 16px; width: 100%; height: 26px; padding: 0 10px; border-radius: 2px; text-align: left; }
  .menu button:is(:hover, :focus) { background: var(--hover-2); color: var(--ink-hi); outline: 0; }
  .menu:hover button:focus:not(:hover) { background: none; }
  .menu span { flex: 1; white-space: nowrap; }
  .menu small { flex: none; color: var(--ink-3); }
  .note { display: flex; align-items: center; gap: 8px; margin: 0 12px 6px; padding: 6px 6px 6px 10px; background: var(--over); color: var(--ink-hi); }
  .note span { flex: 1; min-width: 0; overflow-wrap: anywhere; }
  .note button:not(.icon) { flex: none; color: var(--ink-hi); text-decoration: underline var(--edge); text-underline-offset: 3px; }
  .note button:not(.icon):hover:enabled { text-decoration: underline; }
  .note button:disabled { opacity: 0.5; cursor: default; }
  .note .shut { width: 20px; height: 20px; }
  h3 { margin: 12px 0 0; padding: 0 12px; font-size: 13px; font-weight: 600; line-height: 34px; color: var(--ink-hi); }
  .row.was { height: 26px; padding-left: 12px; cursor: default; }
  .was span { flex: 1; color: var(--ink-3); text-decoration: line-through; }
  .was button, .rest { flex: none; height: 22px; padding: 0 8px; color: var(--ink-hi); text-decoration: underline var(--edge); text-underline-offset: 3px; }
  .was button:hover, .rest:hover { text-decoration: underline; }
  .rest { margin-left: 4px; }
  p.ask { margin: 0 0 16px; padding: 0; }
  div.ask { display: flex; align-items: center; gap: 8px; }
  .ask label { display: flex; flex: 1; align-items: center; gap: 6px; }
  .ask input { width: auto; height: auto; margin: 0; accent-color: var(--blue); }
  .ask button { min-height: 28px; padding: 0 13px; border: 1px solid var(--edge); border-radius: 2px; }
  .second:hover { background: var(--hover-2); border-color: var(--ink-hi); }
  .ask .go { border-color: var(--blue); background: var(--blue); color: var(--on); font-weight: 600; }
  p { margin: 0; padding: 2px 12px; color: var(--ink-3); }
  .row { display: flex; align-items: center; gap: 8px; height: 26px; padding-right: 12px; cursor: pointer; font: 12px/19px var(--mono); }
  .row.on span { font-weight: 700; }
  .row:hover { background: var(--hover); }
  .row.sel { background: var(--hover-2); color: var(--ink-hi); }
  .row.on { position: relative; margin-right: -13px; padding-right: 25px; background: var(--sel); color: var(--ink-hi); box-shadow: 0 -3px var(--panel), 0 3px var(--panel); }
  .row.drop-target { outline: 1px solid var(--focus); outline-offset: -1px; background: var(--hover-2); }
  .row span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .letter { flex: none; margin-left: auto; color: var(--ink-3); }
  .new, .added { color: var(--lichen); }
  .conflict { color: var(--madder); }
  .row i { flex: none; font-size: 16px; color: var(--ink-3); }
  .row .leaf { color: var(--ink); }
  .row .dot { margin-left: auto; font-size: 8px; color: var(--ink); }
  .dim { opacity: 0.55; }
</style>
