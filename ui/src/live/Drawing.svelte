<script lang="ts">
  // The canvas of a design. The frame shows it; everything of weft lies above, so the mouse never touches the frame.
  import { onMount, untrack } from "svelte";
  import { settings } from "./settings.svelte.ts";
  import { pull } from "./pull.ts";
  import { wheelZoom, type Canvas } from "./canvas.ts";
  import type { Code } from "./code.svelte.ts";
  import Light from "./Shine.svelte";
  import { Shine } from "./shine.svelte.ts";
  import { hex, type Draw, type Edge, type Guide, type Rect, type Tool } from "./draw.svelte.ts";

  let { draw, code, gone, space, worked, wrote, oncode, onerror, onnote }: { draw: Draw; code: Code; gone: boolean; space: boolean; worked: () => boolean; wrote: string[]; oncode: (line: number) => void; onerror: (e: unknown) => void; onnote: (s: string) => void } = $props();

  let root: HTMLElement;
  let frame: HTMLIFrameElement;
  let guides = $state.raw<Guide[]>([]);
  let drawn = $state.raw<Rect | null>(null); // what is being drawn, or the box that chooses
  let busy = $state(false); // something is dragged
  let held = $state(false); // the canvas is moved
  let picker = $state<HTMLInputElement>();
  let toolsEl = $state<HTMLElement>();
  let toolsMoreLeft = $state(false);
  let toolsMoreRight = $state(false);
  function updateToolsFade() {
    if (!toolsEl) { toolsMoreLeft = false; toolsMoreRight = false; return; }
    toolsMoreLeft = toolsEl.scrollLeft > 1;
    toolsMoreRight = toolsEl.scrollWidth - toolsEl.scrollLeft - toolsEl.clientWidth > 1;
  }
  const t = $derived(code.tabs.find((x) => x.path === draw.path));
  const read = <T,>(fn: () => T) => { void draw.at; return fn(); };
  const boxes = $derived(read(() => { const [x, y] = untrack(away); return draw.chosen.filter((e) => e.isConnected).map((e) => { const b = draw.box(e); return { ...b, x: b.x - x, y: b.y - y }; }); }));
  // What is carried moves with one rule, and so do its lines.
  const away = () => [(draw.carried?.x ?? 0) * draw.cam.z, (draw.carried?.y ?? 0) * draw.cam.z];
  const joined = $derived(draw.join(boxes));
  const around = $derived.by(() => { const [x, y] = away(); return joined && { ...joined, x: joined.x + x, y: joined.y + y }; });
  const MANY = 200; // more lines than that are drawn in one go
  const dot = (n: number) => Math.round(n * devicePixelRatio) / devicePixelRatio; // so that the lines are sharp
  const ring = (o: number) => boxes.map((b) => { const [l, t, r, u] = [dot(b.x) - o, dot(b.y) - o, dot(b.x + b.width) + o, dot(b.y + b.height) + o]; return `M${l} ${t}H${r}V${u}H${l}z`; }).join("");
  const hover = $derived(read(() => (draw.over?.isConnected && !draw.chosen.includes(draw.over) && !busy ? draw.box(draw.over) : null)));
  const labels = $derived(read(() => draw.boards.map((e) => ({ e, name: draw.label(e), b: draw.box(e) }))));
  const one = $derived(draw.one);
  const bare = $derived.by(() => { void draw.made; return draw.boards.length > 0 && draw.boards.every((b) => !b.childElementCount && !b.textContent?.trim()); }); // nothing is drawn yet
  const size = (r: Rect) => `${Math.round(r.width / draw.cam.z)} × ${Math.round(r.height / draw.cam.z)}`;
  const sizes = $derived(read(() => (one?.isConnected ? `${Math.round(one.offsetWidth ?? 0)} × ${Math.round(one.offsetHeight ?? 0)}` : around ? size(around) : "")));
  // The size stands below, or as low as it can still be seen above the tools.
  const low = $derived(read(() => (around && root ? Math.min(around.y + around.height + 6, Math.max(around.y + 6, root.clientHeight - 76)) : 0)));
  const canSize = $derived(!!one && draw.tool === "select" && !space && !draw.typing && !draw.locked && one.offsetWidth !== undefined);

  const tools: [Tool, string, string, string][] = [["select", "Choose and move", "V", ""], ["hand", "Move the canvas", "H", "move"], ["frame", "Artboard or frame", "F", "browser"], ["box", "Rectangle", "R", "chrome-maximize"], ["round", "Ellipse", "O", "circle-large"], ["text", "Text", "T", "case-sensitive"]];

  // The same light as over the pages of the app, over the artboards that an agent changed.
  let changed: Record<string, number> = {};
  const shine = new Shine({
    canvas: () => ({ frames: draw.boards.map((_, i) => ({ name: String(i) })) }) as unknown as Canvas,
    since: async (i) => (changed[i] ? Math.max(0, Date.now() - changed[i]) : Infinity),
    path: () => "", one: () => {},
  });
  const lights = (l: number[]) => {
    void shine.wrote();
    for (const i of l) changed[i] = Date.now() + 1;
  };
  let early: { at: number; path: string; boards: number[] } | null = null; // the file can be here before the word that an agent wrote it
  $effect(() => {
    if (!wrote.includes(draw.path) || early?.path !== draw.path || Date.now() - early.at > 3000) return;
    lights(early.boards);
    early = null;
  });
  $effect(() => {
    const d = draw;
    const handler = (l: number[]) => {
      if (document.activeElement?.closest(".monaco-editor")) return;
      early = worked() ? null : { at: Date.now(), path: d.path, boards: l };
      if (!early) lights(l);
    };
    d.onchanged = handler;
    return () => { if (d.onchanged === handler) d.onchanged = null; };
  });

  onMount(() => {
    const start = () => draw.attach(frame);
    frame.addEventListener("load", start);
    if (frame.contentDocument?.readyState === "complete" && frame.contentDocument.URL === "about:srcdoc") start();
    const sized = new ResizeObserver(() => { draw.resized(root.clientWidth, root.clientHeight); updateToolsFade(); });
    sized.observe(root);
    updateToolsFade();
    return () => { sized.disconnect(); draw.detach(); };
  });

  // It is saved by itself, a moment after the last change. If the file changed elsewhere, the person decides first.
  $effect(() => {
    void code.typed;
    if (!t?.dirty || t.state || t.no || gone || busy || draw.typing) return;
    const path = t.path;
    const timer = setTimeout(() => { draw.prove(); code.save(path).catch(onerror); }, 1000);
    return () => clearTimeout(timer);
  });

  const at = (e: MouseEvent) => { const r = root.getBoundingClientRect(); return { x: e.clientX - r.left, y: e.clientY - r.top }; };

  /** Follows the mouse until the button is let go, or another window comes. Esc breaks off, and all is as before. edits: it changes the design. */
  function drag(e: PointerEvent, move: (p: { x: number; y: number }, m: PointerEvent) => void, end: (moved: boolean) => void, edits = false) {
    const from = at(e);
    let moved = false;
    let off: "" | "esc" | "gone" = "";
    const back = edits ? draw.hold() : () => {};
    const leave = (why: "esc" | "gone") => { off = why; stop(); };
    if (edits) draw.stop = () => leave("gone"); // what is dragged is not there any more
    const keys = (k: KeyboardEvent) => {
      if (/^(Shift|Control|Alt|Meta)$/.test(k.key)) return;
      k.preventDefault();
      k.stopImmediatePropagation();
      if (k.key === "Escape") leave("esc");
    };
    addEventListener("keydown", keys, true);
    let moveDue = 0;
    let lastMove: PointerEvent | null = null;
    const applyMove = (m: PointerEvent) => {
      const p = at(m);
      if (!moved && Math.hypot(p.x - from.x, p.y - from.y) < 3) return;
      if (off) return;
      const first = !moved;
      moved = busy = true;
      if (first && edits) draw.begin();
      move(p, m);
      if (first && edits) draw.commit();
    };
    const stop = pull(root, e, (m) => {
      lastMove = m;
      moveDue ||= requestAnimationFrame(() => {
        moveDue = 0;
        if (lastMove && !off) applyMove(lastMove);
      });
    }, () => {
      if (moveDue) { cancelAnimationFrame(moveDue); moveDue = 0; if (lastMove && !off) applyMove(lastMove); }
      removeEventListener("keydown", keys, true);
      if (edits) draw.stop = null;
      if (off) draw.land();
      busy = false;
      guides = [];
      drawn = null;
      if (!off) end(moved);
      else if (off === "esc" && moved) back();
    });
  }
  const between = (a: { x: number; y: number }, b: { x: number; y: number }): Rect => ({ x: Math.min(a.x, b.x), y: Math.min(a.y, b.y), width: Math.abs(a.x - b.x), height: Math.abs(a.y - b.y) });

  function down(e: PointerEvent) {
    if ((e.target as HTMLElement).closest(".free:not(.name)")) return;
    if (draw.typing) draw.written();
    (document.activeElement as HTMLElement | null)?.blur?.(); // the keys are for the canvas now
    e.preventDefault();
    const from = at(e);
    if (e.button === 1 || (e.button === 0 && (space || draw.tool === "hand"))) {
      const cam = draw.cam;
      held = true;
      return drag(e, (p) => draw.look({ ...cam, x: cam.x + p.x - from.x, y: cam.y + p.y - from.y }), () => (held = false));
    }
    if (e.button) return;
    if (draw.tool !== "select") {
      const tool = draw.tool;
      const others = draw.beside([], draw.holder(from.x, from.y) ?? draw.doc?.body);
      let r: Rect = { ...from, width: 0, height: 0 };
      return drag(e, (p, m) => {
        const [x, y] = [p.x < from.x ? -1 : 1, p.y < from.y ? -1 : 1];
        if (m.shiftKey) { const s = Math.max(Math.abs(p.x - from.x), Math.abs(p.y - from.y)); p = { x: from.x + x * s, y: from.y + y * s }; }
        else if (!m.ctrlKey && !m.metaKey) {
          const s = draw.snap(between(from, p), [], `${y < 0 ? "n" : "s"}${x < 0 ? "w" : "e"}`, others);
          p = { x: p.x + s.dx, y: p.y + s.dy };
          guides = s.guides;
        }
        drawn = r = between(from, p);
      }, () => { if (!draw.make(tool, r) && !draw.locked) onnote("Start on an artboard. With F you draw a new one."); });
    }
    const e0 = draw.hit(from.x, from.y, e.ctrlKey || e.metaKey);
    const had = !!e0 && draw.chosen.some((c) => c.contains(e0) && (c === e0 || !draw.isBoard(c)));
    const board = e0 && draw.isBoard(e0);
    if (e0 && !board && !had) draw.choose(e.shiftKey ? [...draw.chosen, e0] : [e0]);
    if (!e0 || (board && (!had || draw.inside(e0).length))) {
      // From an empty place: a box that chooses what it touches. An artboard with something on it is moved by its name.
      const kept = e.shiftKey ? draw.chosen : [];
      return drag(e, (p) => {
        const r = (drawn = between(from, p));
        if (board && !e0!.isConnected) return;
        const all = board ? draw.inside(e0!) : draw.boards;
        draw.choose([...kept, ...all.filter((x) => { const b = draw.box(x); return b.x < r.x + r.width && b.x + b.width > r.x && b.y < r.y + r.height && b.y + b.height > r.y; })]);
      }, (moved) => { if (!moved) draw.choose(e0 ? [...kept, e0] : kept); });
    }
    let start: { e: HTMLElement; x: number; y: number }[] = [];
    let begin: Rect | null = null;
    let last = from;
    let [light, placed] = [false, false];
    let first = { x: 0, y: 0 }; // where they were written at the first step
    let near: { cam: unknown; r: Rect[] } | null = null;
    let land = () => {};
    drag(e, (p, m) => {
      if (draw.locked) return;
      if (!begin) {
        if (m.altKey) draw.double(false);
        start = draw.spots(draw.chosen);
        begin = draw.around(start.map((s) => s.e));
      }
      last = p;
      const list = () => start.map((x) => x.e);
      const beside = () => { if (!light) return draw.beside(list()); if (near?.cam !== draw.cam) near = { cam: draw.cam, r: draw.beside(list()) }; return near.r; };
      if (!start.length || !begin) { if (draw.one) draw.shift(draw.one, p.x, p.y); return; }
      let [dx, dy] = [p.x - from.x, p.y - from.y];
      if (m.shiftKey) { if (Math.abs(dx) > Math.abs(dy)) dy = 0; else dx = 0; }
      const s = m.ctrlKey || m.metaKey ? { dx: 0, dy: 0, guides: [] } : draw.snap({ ...begin, x: begin.x + dx, y: begin.y + dy }, [], "all", beside());
      if (m.shiftKey) { if (dx) s.dy = 0; else s.dx = 0; s.guides = s.guides.filter((g) => (dx ? g.x : g.y) !== undefined); } // it stays on its line
      guides = s.guides;
      const z = draw.cam.z;
      const [x, y] = [(dx + s.dx) / z, (dy + s.dy) / z];
      const put = () => { for (const o of start) draw.place(o.e, Math.round(o.x + x), Math.round(o.y + y)); };
      if (light) { draw.carry(list(), Math.round(x) - first.x, Math.round(y) - first.y); land = () => { draw.land(); put(); }; return; }
      put();
      if (placed) return;
      placed = true; // it is in the text now, and from here on many move together
      first = { x: Math.round(x), y: Math.round(y) };
      light = draw.light(list());
    }, (moved) => {
      if (moved) land();
      if (moved && begin !== null) {
        draw.settle(start.map((s) => s.e), last.x, last.y);
        draw.end();
      } else if (moved && !start.length) draw.end();
      else if (had && e0) draw.choose(e.shiftKey ? draw.chosen.filter((x) => x !== e0) : [e0]);
    }, !draw.locked);
  }

  function resize(e: PointerEvent, edge: Edge) {
    const el = draw.one;
    if (!el || e.button) return;
    e.preventDefault();
    e.stopPropagation();
    const from = at(e);
    const [b, free, spot, z] = [draw.box(el), draw.isFree(el), draw.spot(el), draw.cam.z];
    const others = draw.beside([el]);
    drag(e, (p, m) => {
      let [dx, dy] = [p.x - from.x, p.y - from.y];
      const edges = () => ({ l: b.x + (edge.includes("w") ? dx : 0), r: b.x + b.width + (edge.includes("e") ? dx : 0), t: b.y + (edge.includes("n") ? dy : 0), b: b.y + b.height + (edge.includes("s") ? dy : 0) });
      let g = edges();
      if (!m.ctrlKey && !m.metaKey && !m.shiftKey) {
        const s = draw.snap({ x: g.l, y: g.t, width: g.r - g.l, height: g.b - g.t }, [el], edge, others);
        dx += s.dx;
        dy += s.dy;
        guides = s.guides;
        g = edges();
      }
      let [w, h] = [Math.max(1, (g.r - g.l) / z), Math.max(1, (g.b - g.t) / z)];
      if (m.shiftKey && edge.length === 2 && b.width > 0 && b.height > 0) { const k = Math.max(w / (b.width / z), h / (b.height / z)); w = (b.width / z) * k; h = (b.height / z) * k; }
      [w, h] = [Math.round(w), Math.round(h)];
      if (/[ew]/.test(edge)) draw.size(el, "width", w);
      if (/[ns]/.test(edge)) draw.size(el, "height", h);
      if (free) draw.place(el, edge.includes("w") ? spot.x + b.width / z - w : spot.x, edge.includes("n") ? spot.y + b.height / z - h : spot.y);
    }, (moved) => { if (moved) draw.end(); }, true);
  }

  // If little of it is seen, only the grips that leave room to move it.
  const grips = $derived((["n", "s", "e", "w", "nw", "ne", "sw", "se"] as const).filter((g) => !!around && (g.length === 2 ? g === "se" || Math.min(around.width, around.height) >= 18 : (g === "n" || g === "s" ? around.height : around.width) >= 28)));

  function twice(e: MouseEvent) {
    if ((e.target as HTMLElement).closest(".free:not(.name)") || draw.tool !== "select") return;
    const p = at(e);
    const l = labels.find(({ b }) => p.x >= b.x && p.x <= b.x + Math.max(40, b.width) && p.y >= b.y - 24 && p.y < b.y);
    if (l) return draw.fit([l.e]);
    const el = draw.deeper(p.x, p.y);
    if (!el || draw.isBoard(el)) return;
    draw.choose([el]);
    if (draw.isText(el)) draw.write(el);
  }

  function wheel(e: WheelEvent) {
    e.preventDefault();
    e.stopPropagation();
    if (draw.typing) draw.written();
    const unit = e.deltaMode === 1 ? 16 : 1;
    const p = at(e);
    if (e.ctrlKey || e.metaKey || settings.now["canvas.wheel"] === "zoom" && !e.shiftKey && !e.deltaX) draw.zoom(wheelZoom(e.deltaY * unit), p.x, p.y);
    else draw.look({ ...draw.cam, x: draw.cam.x - (e.shiftKey && !e.deltaX ? e.deltaY : e.deltaX) * unit, y: draw.cam.y - (e.shiftKey && !e.deltaX ? 0 : e.deltaY) * unit });
  }
  const passive = (node: HTMLElement) => { node.addEventListener("wheel", wheel, { passive: false }); return { destroy: () => node.removeEventListener("wheel", wheel) }; };

  // Words are written in a field that lies exactly above the text. The text itself stays visible; the field shows only the cursor.
  const words = $derived(read(() => {
    const e = draw.typing;
    if (!e?.isConnected) return null;
    const [b, c, z] = [draw.box(e), draw.css(e), draw.cam.z];
    const n = (v: string) => `${(parseFloat(v) || 0) * z}px`;
    return {
      left: `${b.x}px`,
      top: `${b.y}px`,
      width: `${Math.max(b.width, 8) + 2}px`,
      height: `${Math.max(b.height, parseFloat(c.fontSize) * z * 1.2)}px`,
      padding: `${n(c.paddingTop)} ${n(c.paddingRight)} ${n(c.paddingBottom)} ${n(c.paddingLeft)}`,
      borderWidth: n(c.borderTopWidth),
      fontFamily: c.fontFamily,
      fontSize: n(c.fontSize),
      fontWeight: c.fontWeight,
      fontStyle: c.fontStyle,
      lineHeight: c.lineHeight === "normal" ? "normal" : n(c.lineHeight),
      letterSpacing: c.letterSpacing === "normal" ? "normal" : n(c.letterSpacing),
      textAlign: c.textAlign,
      textTransform: c.textTransform,
      whiteSpace: /pre|wrap/.test(c.whiteSpace) || c.whiteSpace === "normal" ? "pre-wrap" : c.whiteSpace,
      caretColor: hex(c.color),
    };
  }));
  const begin = (node: HTMLTextAreaElement) => { node.value = draw.typing?.innerText || draw.typing?.textContent || ""; node.focus(); node.select(); const e = draw.typing; node.addEventListener("blur", () => { if (draw.typing === e) draw.written(); }); };

  const add = (files: Iterable<File>, x: number, y: number) => { for (const f of files) if (f.type.startsWith("image/")) draw.picture(f, x, y).catch(onerror); };
  const middle = () => ({ x: root.clientWidth / 2, y: root.clientHeight / 2 });
  const elsewhere = (e: Event) => {
    if (!root || root.closest("[inert]") || document.querySelector("dialog[open]")) return true;
    const t = e.target as HTMLElement | null;
    if (t && t !== document.body && t !== document.documentElement && !root.contains(t)) return true;
    return !!t?.closest?.("input, textarea, select, .term, .monaco-editor, [contenteditable]") || !!getSelection()?.toString();
  };
  function copy(e: ClipboardEvent, cut = false) {
    if (elsewhere(e) || !draw.chosen.length) return;
    e.preventDefault();
    e.clipboardData?.setData("text/plain", draw.copy());
    if (cut) draw.remove();
  }
  function paste(e: ClipboardEvent) {
    if (elsewhere(e)) return;
    const files = [...(e.clipboardData?.files ?? [])].filter((f) => f.type.startsWith("image/"));
    if (files.length) { e.preventDefault(); const m = middle(); add(files, m.x, m.y); }
    else if (draw.paste(e.clipboardData?.getData("text/plain") ?? "")) e.preventDefault();
  }
  let over = $state(false);
  let acting = $state(false);
  const act = (p: Promise<unknown>) => { acting = true; p.catch(onerror).finally(() => (acting = false)); };
  function toolNav(e: KeyboardEvent) {
    const step = ({ ArrowRight: 1, ArrowLeft: -1, Home: -100, End: 100 } as Record<string, number>)[e.key];
    if (!step || e.altKey || e.ctrlKey || e.metaKey) return;
    const all = [...(e.currentTarget as HTMLElement).querySelectorAll<HTMLButtonElement>("button:enabled")];
    if (!all.length) return;
    const i = all.indexOf(document.activeElement as HTMLButtonElement);
    const next = step === -100 ? 0 : step === 100 ? all.length - 1 : (Math.max(i, 0) + step + all.length) % all.length;
    all[next].focus();
    e.preventDefault();
    e.stopPropagation();
  }
  let hoverDue = 0;
  let hoverLast: PointerEvent | null = null;
  const hoverMove = (e: PointerEvent) => {
    if (busy) return;
    hoverLast = e;
    hoverDue ||= requestAnimationFrame(() => {
      hoverDue = 0;
      const m = hoverLast;
      hoverLast = null;
      if (!m || busy) return;
      const p = at(m);
      draw.over = draw.tool === "select" && !(m.target as HTMLElement).closest(".free") ? draw.hit(p.x, p.y, m.ctrlKey || m.metaKey) : null;
    });
  };
  $effect(() => () => cancelAnimationFrame(hoverDue));
</script>

<svelte:document oncopy={copy} oncut={(e) => copy(e, true)} onpaste={paste} />

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div class="drawing" role="region" aria-label="Design {draw.path}" class:hand={space || draw.tool === "hand"} class:held class:cross={draw.tool !== "select" && draw.tool !== "hand"} class:over bind:this={root} use:passive
  onpointerdown={(e) => { e.stopPropagation(); down(e); }} onpointermove={hoverMove} onpointerleave={() => { cancelAnimationFrame(hoverDue); hoverDue = 0; hoverLast = null; draw.over = null; }} ondblclick={twice}
  ondragover={(e) => { if (e.dataTransfer?.types.includes("Files")) { e.preventDefault(); over = true; } }} ondragleave={(e) => { if (!root.contains(e.relatedTarget as Node | null)) over = false; }} ondrop={(e) => { e.preventDefault(); over = false; const p = at(e); add([...(e.dataTransfer?.files ?? [])], p.x, p.y); }}>
  <iframe title="Design" tabindex="-1" sandbox="allow-same-origin" srcdoc="<!doctype html>" bind:this={frame}></iframe>
  <div class="glass"></div>

  {#each labels as l (l.e)}
    <button class="free name" title="{l.name}. Drag to move it, double-click to show it." class:on={draw.chosen.includes(l.e)} tabindex="-1" style:left="{l.b.x}px" style:top="{l.b.y - 24}px" style:max-width="{Math.max(40, l.b.width)}px" onpointerdown={(e) => {
      if (e.button || space || draw.tool !== "select") return;
      e.stopPropagation(); e.preventDefault();
      if (draw.typing) draw.written();
      (document.activeElement as HTMLElement | null)?.blur?.();
      draw.choose(e.shiftKey ? [...draw.chosen, l.e] : [l.e]);
      const [from, s] = [at(e), draw.spot(l.e)];
      const b = draw.box(l.e);
      if (draw.locked) return;
      drag(e, (p) => { const [dx, dy] = [p.x - from.x, p.y - from.y]; const n = draw.snap({ ...b, x: b.x + dx, y: b.y + dy }, [l.e], "all"); guides = n.guides; draw.place(l.e, Math.round(s.x + (dx + n.dx) / draw.cam.z), Math.round(s.y + (dy + n.dy) / draw.cam.z)); }, (moved) => { if (moved) draw.end(); }, true);
    }}>{l.name}</button>
  {/each}
  {#each labels as l, i (l.e)}{#if shine.pages[i]}<div class="light" style:left="{l.b.x}px" style:top="{l.b.y}px"><Light width={l.b.width} height={l.b.height} /></div>{/if}{/each}
  {#if hover}<div class="line" style:left="{hover.x}px" style:top="{hover.y}px" style:width="{hover.width}px" style:height="{hover.height}px"></div>{/if}
  {#if boxes.length > MANY}<svg class="rings" aria-hidden="true" style:transform="translate({dot(away()[0])}px, {dot(away()[1])}px)"><path class="under" d={ring(0.5)} /><path d={ring(0.5)} /></svg>
  {:else}<div class="rings" style:transform={draw.carried ? `translate(${away()[0]}px, ${away()[1]}px)` : undefined}>{#each boxes as b, i (i)}<div class="line on" style:left="{b.x}px" style:top="{b.y}px" style:width="{b.width}px" style:height="{b.height}px"></div>{/each}</div>{/if}
  {#each guides as g, i (i)}<div class="guide" style={g.x !== undefined ? `left: ${g.x}px; top: ${g.from}px; width: 1px; height: ${g.to - g.from}px` : `left: ${g.from}px; top: ${g.y}px; width: ${g.to - g.from}px; height: 1px`}></div>{/each}
  {#if drawn}<div class="line drawn" style:left="{drawn.x}px" style:top="{drawn.y}px" style:width="{drawn.width}px" style:height="{drawn.height}px"></div>{/if}
  {#if drawn && draw.tool !== "select"}<div class="size" style:left="{drawn.x + drawn.width / 2}px" style:top="{drawn.y + drawn.height + 6}px">{size(drawn)}</div>{/if}
  {#if around && !one && !drawn}<div class="line" style:left="{around.x}px" style:top="{around.y}px" style:width="{around.width}px" style:height="{around.height}px"></div>{/if}
  {#if around && !draw.typing && !drawn}
    <div class="size" style:left="{around.x + around.width / 2}px" style:top="{low}px">{sizes}</div>
    {#if canSize}{#each grips as g (g)}
      <div class="free grip {g}" class:corner={g.length === 2} style:left="{around.x + (g.includes('w') ? 0 : g.includes('e') ? around.width : g.length === 1 ? 0 : around.width / 2)}px" style:top="{around.y + (g.includes('n') ? 0 : g.includes('s') ? around.height : 0)}px" style:width={g === "n" || g === "s" ? `${around.width}px` : undefined} style:height={g === "e" || g === "w" ? `${around.height}px` : undefined} onpointerdown={(e) => resize(e, g)}></div>
    {/each}{/if}
  {/if}
  {#if draw.typing && words}
    {#key draw.typing}<textarea class="free words" aria-label="Text" spellcheck="false"
      style:left={words.left} style:top={words.top} style:width={words.width} style:height={words.height}
      style:padding={words.padding} style:border-width={words.borderWidth} style:font-family={words.fontFamily}
      style:font-size={words.fontSize} style:font-weight={words.fontWeight} style:font-style={words.fontStyle}
      style:line-height={words.lineHeight} style:letter-spacing={words.letterSpacing} style:text-align={words.textAlign}
      style:text-transform={words.textTransform} style:white-space={words.whiteSpace} style:caret-color={words.caretColor}
      use:begin oninput={(e) => draw.words(e.currentTarget.value)} onkeydown={(e) => { e.stopPropagation(); if (e.key === "Escape" || (e.key === "Enter" && (e.ctrlKey || e.metaKey))) { e.preventDefault(); draw.written(); } }}></textarea>{/key}
  {/if}

  <div class="free top">
    {#if t?.state === "changed"}
      <div class="ask" role="alert"><span>This design changed outside of this window, and you changed it here too.</span><button disabled={acting} onclick={() => act(code.save(t.path, true))}>Keep mine</button><button disabled={acting} title="Yours goes into the history of this file" onclick={() => act(code.take(t.path))}>Take the other one</button></div>
    {:else if t?.state === "gone"}
      <div class="ask" role="alert"><span>This design was deleted or moved. What you see is still here.</span><button disabled={acting} onclick={() => act(code.save(t.path, true))}>Save it again</button><button disabled={acting} onclick={() => { const p = t.path; draw.close(); act(code.drop(p)); }}>Close</button></div>
    {:else if t?.no}<div class="ask" role="alert"><span>{t.no}</span></div>
    {:else if draw.why}{@const why = draw.why}<div class="ask" role="alert"><span>{why.text}</span><button onclick={() => oncode(why.line)}>Show the code</button></div>
    {:else if draw.refused}<div class="ask" role="alert"><span>This change would have changed other parts of the file too, so weft did not make it.</span><button onclick={() => (draw.refused = false)}>Close</button></div>
    {:else if draw.left.length}<div class="ask" role="note"><span>weft does not show {draw.left.map((n) => `<${n}>`).join(", ")} in a design. It stays in the file.</span></div>{/if}
  </div>
  {#if t && !t.no && !draw.why && !draw.boards.length}<div class="empty"><h2>No artboard yet</h2><p>An artboard is one screen. All that you draw stands on one.</p>
    <button class="free" onclick={() => { draw.make("frame", { ...middle(), width: 0, height: 0 }); draw.fit(); }}>New artboard</button><p>Or press F and drag.</p></div>{/if}
  {#if bare && !draw.locked && !drawn && !draw.typing}<p class="hint">{draw.tool === "text" ? "Click on the artboard and write." : /box|round|frame/.test(draw.tool) ? "Drag on the artboard." : "Press R for a rectangle, O for an ellipse or T for text, then drag on the artboard."}</p>{/if}

  <!-- svelte-ignore a11y_interactive_supports_focus -->
  <div class="free tools" role="toolbar" aria-label="Design tools" onkeydown={toolNav}>
    <div class="tools-in" class:more-left={toolsMoreLeft} class:more-right={toolsMoreRight} bind:this={toolsEl} onscroll={updateToolsFade}>
    {#each tools as [id, name, key, icon] (id)}
      {#if id === "frame"}<span class="bar"></span>{/if}
      <button aria-label={name} aria-pressed={draw.tool === id} tabindex={draw.tool === id ? 0 : -1} title="{name} ({key})" disabled={draw.locked && id !== "select" && id !== "hand"} onclick={() => { draw.written(); draw.tool = id; }}>
        {#if icon}<i aria-hidden="true" class="codicon codicon-{icon}"></i>{:else}<svg aria-hidden="true" width="16" height="16" viewBox="0 0 16 16"><path d="M3 2.6 13 6.7 8.8 8.4 7 12.8z" fill="none" stroke="currentColor" stroke-linejoin="round" /></svg>{/if}</button>
    {/each}
    <button aria-label="Picture" tabindex="-1" title={draw.boards.length ? "Picture. You can also drop or paste one." : "Draw an artboard first to add a picture."} disabled={draw.locked || !draw.boards.length} onclick={() => picker?.click()}><i aria-hidden="true" class="codicon codicon-file-media"></i></button>
    <input class="sr" type="file" accept="image/*" multiple tabindex="-1" aria-label="Choose pictures" bind:this={picker} onchange={(e) => { const m = middle(); add([...(e.currentTarget.files ?? [])], m.x, m.y); e.currentTarget.value = ""; }} />
    </div>
  </div>
</div>

<style>
  .drawing { position: absolute; inset: 0; z-index: 4; overflow: hidden; background: var(--canvas, var(--bg)); cursor: default; touch-action: none; }
  .drawing.over { box-shadow: inset 0 0 0 2px var(--blue); }
  .hand, .hand * { cursor: grab; }
  .held, .held * { cursor: grabbing; }
  .hand .tools, .hand .tools * { cursor: pointer; }
  .cross, .cross .grip, .cross .name { cursor: crosshair; }
  iframe { position: absolute; inset: 0; width: 100%; height: 100%; border: 0; pointer-events: none; color-scheme: light; }
  .glass { position: absolute; inset: 0; }
  .light, .line, .guide { position: absolute; pointer-events: none; }
  .line { box-shadow: 0 0 0 1px var(--focus), 0 0 0 2px color-mix(in srgb, var(--panel) 85%, transparent); }
  .line.on { box-shadow: 0 0 0 1px var(--blue), 0 0 0 2px color-mix(in srgb, var(--panel) 85%, transparent), inset 0 0 0 1px color-mix(in srgb, var(--panel) 85%, transparent); }
  .rings { position: absolute; left: 0; top: 0; width: 100%; height: 100%; overflow: visible; pointer-events: none; }
  .rings path { fill: none; stroke: var(--blue); }
  .rings path.under { stroke: color-mix(in srgb, var(--panel) 85%, transparent); stroke-width: 3; }
  .line.drawn { background: color-mix(in srgb, var(--blue) 12%, transparent); }
  .guide { background: repeating-linear-gradient(135deg, var(--ink-hi) 0 4px, var(--panel) 4px 8px); } /* can be seen on every colour */
  .name { position: absolute; height: 24px; padding: 0 2px; overflow: hidden; text-overflow: ellipsis; font-size: 12px; color: var(--ink-3); text-align: left; }
  .name:hover, .name.on { color: var(--focus); }
  .size { position: absolute; padding: 0 6px; transform: translateX(-50%); border-radius: 2px; background: var(--blue); color: var(--on); font-size: 11px; line-height: 18px; white-space: nowrap; pointer-events: none; font-variant-numeric: tabular-nums; }
  .grip { position: absolute; }
  /* More of a grip lies outside, so that what is small can still be moved. */
  .grip.n, .grip.s { height: 11px; margin-top: -8px; cursor: ns-resize; }
  .grip.s { margin-top: -3px; }
  .grip.e, .grip.w { width: 11px; margin-left: -8px; cursor: ew-resize; }
  .grip.e { margin-left: -3px; }
  .corner { width: 9px; height: 9px; margin: -4.5px; border: 1px solid var(--panel); background: var(--blue); }
  .corner::after { content: ""; position: absolute; inset: -8px; }
  .nw::after { right: 0; bottom: 0; }
  .ne::after { left: 0; bottom: 0; }
  .sw::after { right: 0; top: 0; }
  .se::after { left: 0; top: 0; }
  .nw, .se { cursor: nwse-resize; }
  .ne, .sw { cursor: nesw-resize; }
  .words { position: absolute; margin: 0; resize: none; overflow: hidden; border: 0 solid transparent; outline: 0; background: none; color: transparent; user-select: text; cursor: text; }
  .words::selection { background: color-mix(in srgb, var(--edge) 45%, transparent); color: transparent; }
  .top { position: absolute; left: 0; right: 0; top: 0; z-index: 1; }
  .ask { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; padding: 5px 12px 5px 16px; background: var(--over); color: var(--ink-hi); }
  .ask span { flex: 1; min-width: min(200px, 100%); overflow-wrap: anywhere; }
  .ask button { min-height: 28px; padding: 0 12px; border: 1px solid var(--edge); border-radius: 2px; background: var(--field); }
  .ask button:hover:enabled { background: var(--hover-2); border-color: var(--ink-hi); }
  .ask button:disabled { opacity: 0.5; cursor: default; }
  .empty { position: absolute; inset: 0; display: grid; place-content: safe center; padding: 16px 16px 64px; overflow: auto; text-align: center; pointer-events: none; }
  h2 { margin: 0; font-size: 18px; font-weight: 400; color: var(--ink-hi); }
  .empty p { margin: 8px 0 0; color: var(--ink-3); }
  .empty button { justify-self: center; height: 28px; margin-top: 16px; padding: 0 13px; border-radius: 2px; background: var(--blue); color: var(--on); font-weight: 600; pointer-events: auto; }
  .empty button:hover { background: var(--blue-hover); }
  .hint { position: absolute; left: 50%; bottom: 57px; width: max-content; max-width: calc(100% - 24px); margin: 0; padding: 5px 12px; transform: translateX(-50%); background: var(--over); text-align: center; pointer-events: none; box-shadow: 0 0 0 3px var(--canvas, var(--table)); }
  .tools { position: absolute; left: calc(50% - 4px); bottom: 11px; z-index: 1; display: flex; max-width: calc(100% - 16px); padding: 4px; transform: translateX(-50%); background: var(--panel); cursor: default; box-shadow: 0 0 0 3px var(--canvas, var(--table)); }
  .tools-in { display: flex; align-items: center; gap: 2px; min-width: 0; overflow-x: auto; scrollbar-width: none; }
  .tools-in.more-right { mask-image: linear-gradient(to right, #000 calc(100% - 18px), transparent 100%); }
  .tools-in.more-left { mask-image: linear-gradient(to right, transparent 0, #000 18px); }
  .tools-in.more-left.more-right { mask-image: linear-gradient(to right, transparent 0, #000 18px, #000 calc(100% - 18px), transparent 100%); }
  .tools button { display: grid; place-items: center; flex: none; width: 34px; height: 32px; color: var(--ink-3); cursor: pointer; }
  .tools button:hover:enabled { background: var(--hover-2); color: var(--ink-hi); }
  .tools button:disabled { opacity: 0.4; cursor: default; }
  .tools button[aria-pressed="true"] { background: var(--blue); color: var(--on); }
  .bar { flex: none; width: 9px; height: 32px; margin: 0 4px; background: var(--seam-down) -2px 0 / 13px 100%; }
</style>
