<script lang="ts">
  // What an agent wrote, with rich Markdown typography, alerts, Mermaid diagrams, carousels, syntax-highlighted code blocks, copy buttons, and clickable file chips.
  import { getContext, onDestroy } from "svelte";
  import { checkBlock, fileLink, growing, highlightCode, parseMermaid, runBlock, type AlertKind, type Block, type Inline, type MermaidDiagram, type MermaidNode } from "./markdown.ts";
  import { parseExplicitBlock } from "./artifacts.ts";
  import Linked from "./Linked.svelte";
  import { reaches } from "./away.ts";
  import { fileIcon } from "./icons.ts";
  import type { Process } from "./api.ts";

  let { text, onplan, onpropose }: { text: string; onplan?: (list: Process[]) => void; onpropose?: (list: NonNullable<ReturnType<typeof checkBlock>>) => void } = $props();
  const uid = $props.id();
  const openFile = getContext<((path: string, line?: number) => void) | undefined>("file");
  const openArtifact = getContext<(() => void) | undefined>("artifact");
  const read = growing();
  const blocks = $derived(read(text));
  let copied = $state<string | null>(null);
  let copyTimer = 0;
  let showSource = $state<Record<string, boolean>>({});
  let slideAt = $state<Record<string, number>>({});
  onDestroy(() => clearTimeout(copyTimer));

  const alertMeta: Record<AlertKind, { label: string; icon: string }> = {
    note: { label: "Note", icon: "info" },
    tip: { label: "Tip", icon: "lightbulb" },
    important: { label: "Important", icon: "bell" },
    warning: { label: "Warning", icon: "warning" },
    caution: { label: "Caution", icon: "error" },
  };

  async function copyCode(key: string, body: string) {
    try {
      await navigator.clipboard.writeText(body);
      copied = key;
      clearTimeout(copyTimer);
      copyTimer = window.setTimeout(() => { if (copied === key) copied = null; }, 1600);
    } catch { /* clipboard denied */ }
  }

  function stepSlide(key: string, delta: number, count: number, fromBtn?: HTMLButtonElement) {
    if (count <= 1) return;
    const cur = Math.min(count - 1, Math.max(0, slideAt[key] ?? 0));
    const next = Math.min(count - 1, Math.max(0, cur + delta));
    slideAt[key] = next;
    if (fromBtn && ((delta < 0 && next === 0) || (delta > 0 && next === count - 1))) {
      const nav = fromBtn.closest(".car-nav");
      const fallback = nav?.querySelector<HTMLButtonElement>(delta < 0 ? '[aria-label="Next slide"]' : '[aria-label="Previous slide"]');
      fallback?.focus();
    }
  }

  function carouselKey(e: KeyboardEvent, key: string, count: number) {
    if (e.key === "ArrowLeft") { e.preventDefault(); stepSlide(key, -1, count); }
    else if (e.key === "ArrowRight") { e.preventDefault(); stepSlide(key, 1, count); }
  }

  function edgeGeom(diagram: Extract<MermaidDiagram, { kind: "flowchart" }>, nodes: Map<string, MermaidNode>, fromId: string, toId: string) {
    const a = nodes.get(fromId);
    const b = nodes.get(toId);
    if (!a || !b) return null;
    if (fromId === toId) {
      const rx = a.x + a.w;
      const ry = a.y + a.h / 2;
      const loop = 28;
      return {
        d: `M ${rx} ${ry - 8} C ${rx + loop} ${ry - 32}, ${rx + loop} ${ry + 32}, ${rx + 2} ${ry + 8}`,
        mx: rx + loop + 8,
        my: ry,
      };
    }
    const ax = a.x + a.w / 2;
    const ay = a.y + a.h / 2;
    const bx = b.x + b.w / 2;
    const by = b.y + b.h / 2;
    const dx = bx - ax;
    const dy = by - ay;
    const horizontal = diagram.direction === "LR" || diagram.direction === "RL";
    let x1 = ax;
    let y1 = ay;
    let x2 = bx;
    let y2 = by;
    if (horizontal && Math.abs(dx) >= Math.abs(dy) * 0.4) {
      x1 = ax + (dx >= 0 ? a.w / 2 : -a.w / 2);
      x2 = bx + (dx >= 0 ? -b.w / 2 - 2 : b.w / 2 + 2);
    } else {
      y1 = ay + (dy >= 0 ? a.h / 2 : -a.h / 2);
      y2 = by + (dy >= 0 ? -b.h / 2 - 2 : b.h / 2 + 2);
    }
    return { d: `M ${x1} ${y1} L ${x2} ${y2}`, mx: (x1 + x2) / 2, my: (y1 + y2) / 2 };
  }
</script>

{#snippet inl(parts: Inline[])}
  {#each parts as p, i (i)}
    {#if p.kind === "code"}<code>{#if /^https?:\/\/\S+$/i.test(p.text)}<Linked text={p.text} />{:else}{p.text}{/if}</code>
    {:else if p.kind === "bold"}<strong>{@render inl(p.parts)}</strong>
    {:else if p.kind === "italic"}<em><Linked text={p.text} /></em>
    {:else if p.kind === "strike"}<del><Linked text={p.text} /></del>
    {:else if p.kind === "blockedImage"}
      {@const label = p.text ? `Image blocked: ${p.text} (${p.host})` : `Image blocked (${p.host})`}
      {#if p.to}
        <a class="img-blocked" href={p.to} title="Remote image blocked to prevent automatic loading: {p.to}" target="_blank" rel="noreferrer noopener">
          <i aria-hidden="true" class="codicon codicon-shield"></i><span>{label}</span><i aria-hidden="true" class="codicon codicon-link-external"></i>
        </a>
      {:else}
        <span class="img-blocked" title="Remote image blocked to prevent automatic loading">
          <i aria-hidden="true" class="codicon codicon-shield"></i><span>{label}</span>
        </span>
      {/if}
    {:else if p.kind === "link"}
      {@const fl = fileLink(p.to, p.text)}
      {#if fl && openFile}
        <button class="file-chip" title="Open {fl.path}{fl.line ? ` at line ${fl.line}` : ''}" onclick={() => openFile(fl.path, fl.line)}>
          <i aria-hidden="true" class="codicon codicon-{fileIcon(fl.path)}"></i><span>{fl.label}</span>
        </button>
      {:else if /^https?:/i.test(p.to) && reaches(p.to)}
        <a href={p.to} title={p.to} target="_blank" rel="noreferrer">{p.text}</a>
      {:else}{p.text}{/if}
    {:else}{p.text}{/if}
  {/each}
{/snippet}

{#snippet mermaidSvg(diagram: MermaidDiagram, markerId: string)}
  {#if diagram.kind === "flowchart"}
    {@const nodeIndex = new Map(diagram.nodes.map((n) => [n.id, n]))}
    <svg class="mm-svg" viewBox="0 0 {diagram.width} {diagram.height}" width={diagram.width} height={diagram.height} role="img" aria-label="Mermaid flowchart diagram">
      <defs>
        <marker id={markerId} markerWidth="8" markerHeight="8" refX="7" refY="4" orient="auto">
          <path d="M0 1 L7 4 L0 7 z" fill="var(--ink-3)" />
        </marker>
      </defs>
      {#each diagram.edges as edge, ei (ei)}
        {@const g = edgeGeom(diagram, nodeIndex, edge.from, edge.to)}
        {#if g}
          <path d={g.d} class="mm-edge {edge.style}" marker-end="url(#{markerId})" />
          {#if edge.label}
            {@const lw = Math.max(24, edge.label.length * 7.2 + 12)}
            <rect x={g.mx - lw / 2} y={g.my - 9} width={lw} height="18" rx="2" class="mm-elabel-bg" />
            <text x={g.mx} y={g.my + 4} text-anchor="middle" class="mm-elabel">{edge.label}</text>
          {/if}
        {/if}
      {/each}
      {#each diagram.nodes as n (n.id)}
        {@const cx = n.x + n.w / 2}
        {@const cy = n.y + n.h / 2}
        {#if n.shape === "diamond"}
          <polygon points="{cx},{n.y} {n.x + n.w},{cy} {cx},{n.y + n.h} {n.x},{cy}" class="mm-node diamond" />
        {:else if n.shape === "circle"}
          <circle {cx} {cy} r={Math.min(n.w, n.h) / 2} class="mm-node circle" class:dot={!n.label} />
        {:else}
          <rect x={n.x} y={n.y} width={n.w} height={n.h} rx={n.shape === "round" ? 18 : 2} class="mm-node" />
        {/if}
        {#if n.label}
          <text x={cx} y={cy + 4} text-anchor="middle" class="mm-label">{n.label}</text>
        {/if}
      {/each}
    </svg>
  {:else}
    {@const pIndex = new Map(diagram.participants.map((p) => [p.id, p]))}
    <svg class="mm-svg" viewBox="0 0 {diagram.width} {diagram.height}" width={diagram.width} height={diagram.height} role="img" aria-label="Mermaid sequence diagram">
      <defs>
        <marker id={markerId} markerWidth="8" markerHeight="8" refX="7" refY="4" orient="auto">
          <path d="M0 1 L7 4 L0 7 z" fill="var(--ink-3)" />
        </marker>
      </defs>
      {#each diagram.participants as p (p.id)}
        <line x1={p.x} y1="48" x2={p.x} y2={diagram.height - 14} class="mm-lifeline" />
        <rect x={p.x - p.w / 2} y="14" width={p.w} height="32" rx="2" class="mm-node" />
        <text x={p.x} y="34" text-anchor="middle" class="mm-label">{p.label}</text>
      {/each}
      {#each diagram.messages as m, mi (mi)}
        {@const a = pIndex.get(m.from)}
        {@const b = pIndex.get(m.to)}
        {#if a && b}
          {@const isSelf = a.id === b.id}
          {#if isSelf}
            <path d="M {a.x} {m.y - 6} C {a.x + 36} {m.y - 6}, {a.x + 36} {m.y + 14}, {a.x + 2} {m.y + 14}" class="mm-edge {m.dashed ? 'dashed' : 'solid'}" marker-end="url(#{markerId})" />
          {:else}
            {@const dir = b.x >= a.x ? 1 : -1}
            <line x1={a.x} y1={m.y} x2={b.x - dir * 2} y2={m.y} class="mm-edge {m.dashed ? 'dashed' : 'solid'}" marker-end="url(#{markerId})" />
          {/if}
          {#if m.label}
            {@const lw = Math.max(24, m.label.length * 6.8 + 12)}
            {@const mx = isSelf ? a.x + 34 + lw / 2 : (a.x + b.x) / 2}
            {@const ly = isSelf ? m.y + 4 : m.y - 12}
            <rect x={mx - lw / 2} y={ly - 9} width={lw} height="17" rx="2" class="mm-elabel-bg" />
            <text x={mx} y={ly + 3} text-anchor="middle" class="mm-elabel">{m.label}</text>
          {/if}
        {/if}
      {/each}
    </svg>
  {/if}
{/snippet}

{#snippet blockList(list: Block[], prefix: string, nested: boolean)}
  {#each list as b, i (i)}
    {@const key = `${prefix}-${i}`}
    {#if b.kind === "text"}<p>{@render inl(b.parts)}</p>
    {:else if b.kind === "heading"}
      {@const lvl = Math.min(4, Math.max(1, b.level ?? 3))}
      <div class="hd h{lvl}" role="heading" aria-level={lvl}>{@render inl(b.parts)}</div>
    {:else if b.kind === "hr"}<hr />
    {:else if b.kind === "quote"}<blockquote>{@render inl(b.parts)}</blockquote>
    {:else if b.kind === "alert"}
      {@const meta = alertMeta[b.alert]}
      <aside class="alert alert-{b.alert}" aria-label={meta.label}>
        <div class="alert-head"><i aria-hidden="true" class="codicon codicon-{meta.icon}"></i><span>{meta.label}</span></div>
        {#if b.parts.length}<div class="alert-body">{@render inl(b.parts)}</div>{/if}
      </aside>
    {:else if b.kind === "carousel" && !nested && b.slides.length}
      {@const cur = Math.min(b.slides.length - 1, Math.max(0, slideAt[key] ?? 0))}
      <div class="carousel" role="region" aria-roledescription="carousel" aria-label="Slides">
        <div class="car-body">{@render blockList(b.slides[cur], `${key}-s${cur}`, true)}</div>
        {#if b.slides.length > 1}
          <div class="car-nav" role="toolbar" tabindex="-1" aria-label="Slide controls" onkeydown={(e) => carouselKey(e, key, b.slides.length)}>
            <button class="car-btn" aria-label="Previous slide" disabled={cur === 0} onclick={(e) => stepSlide(key, -1, b.slides.length, e.currentTarget)}>
              <i aria-hidden="true" class="codicon codicon-chevron-left"></i><span>Prev</span>
            </button>
            <div class="car-dots" role="group" aria-label="Slide selector">
              {#each b.slides as _, si (si)}
                <button class="car-dot" class:on={si === cur} aria-current={si === cur ? "true" : undefined} aria-label="Slide {si + 1}" onclick={() => (slideAt[key] = si)}></button>
              {/each}
            </div>
            <span class="car-count">{cur + 1} / {b.slides.length}</span>
            <button class="car-btn" aria-label="Next slide" disabled={cur === b.slides.length - 1} onclick={(e) => stepSlide(key, 1, b.slides.length, e.currentTarget)}>
              <span>Next</span><i aria-hidden="true" class="codicon codicon-chevron-right"></i>
            </button>
          </div>
        {/if}
      </div>
    {:else if b.kind === "carousel"}
      <pre><code>{b.slides.length} slide{b.slides.length === 1 ? "" : "s"}</code></pre>
    {:else if b.kind === "list"}
      <ul>{#each b.items as it, j (j)}<li class:task={it.checked !== undefined} class:done={it.checked === true} style:margin-left="{it.depth * 16}px">{#if it.checked !== undefined}<span class="task-box" class:checked={it.checked} role="img" aria-label={it.checked ? "Done" : "To do"}>{#if it.checked}<i aria-hidden="true" class="codicon codicon-check"></i>{/if}</span>{:else}<span class="mark">{it.mark}</span>{/if}<span>{@render inl(it.parts)}</span></li>{/each}</ul>
    {:else if b.kind === "table"}
      <div class="wide"><table><tbody>{#each b.rows as r, j (j)}<tr>{#each r as c, k (k)}{#if j}<td>{@render inl(c)}</td>{:else}<th>{@render inl(c)}</th>{/if}{/each}</tr>{/each}</tbody></table></div>
    {:else}
      {@const plan = b.lang === "weft-run" && onplan ? runBlock(b.text) : null}
      {@const wish = b.lang === "weft-checks" && onpropose ? checkBlock(b.text) : null}
      {@const art = /^(?:weft-artifact|weft-plan|artifact)$/i.test(b.lang) ? parseExplicitBlock(b.lang.toLowerCase(), b.text) : null}
      {@const diagram = b.lang.toLowerCase() === "mermaid" ? parseMermaid(b.text) : null}
      {#if art}
        {@const kindName = art.kind === "plan" ? "Plan" : art.kind === "report" ? "Report" : "Artifact"}
        {#if openArtifact}
          <button class="art-card" onclick={openArtifact}>
            <span class="art-top"><i aria-hidden="true" class="codicon codicon-book"></i><span class="art-kind">{kindName}</span>{#if art.requestFeedback}<span class="art-ask">Awaiting feedback</span>{/if}</span>
            <strong class="art-title">{art.title}</strong>
            <span class="art-go">Open in Artifact tab <i aria-hidden="true" class="codicon codicon-arrow-right"></i></span>
          </button>
        {:else}
          <div class="art-card static">
            <span class="art-top"><i aria-hidden="true" class="codicon codicon-book"></i><span class="art-kind">{kindName}</span>{#if art.requestFeedback}<span class="art-ask">Awaiting feedback</span>{/if}</span>
            <strong class="art-title">{art.title}</strong>
          </div>
        {/if}
      {:else if wish}
        <div class="plan">
          {#each wish as c, j (j)}<div><span>{c.name}</span><code>{c.command}</code>{#if c.dir}<small>in {c.dir}</small>{/if}</div>{/each}
          <button onclick={() => onpropose?.(wish)}>Look at these checks</button>
        </div>
      {:else if plan}
        <div class="plan">
          {#each plan as p, j (j)}<div><span>{p.name}</span><code>{p.command}</code>{#if p.dir}<small>in {p.dir}</small>{/if}</div>{/each}
          <button onclick={() => onplan?.(plan.map((p) => ({ id: "", ...p })))}>Look at these commands</button>
        </div>
      {:else if diagram}
        <div class="code-box mermaid-box">
          <div class="code-head">
            <span class="lang" title="mermaid">mermaid</span>
            <div class="head-acts">
              <button class="copy" onclick={() => (showSource[key] = !showSource[key])}>
                <span>{showSource[key] ? "Diagram" : "Source"}</span>
              </button>
              <button class="copy" class:ok={copied === key} aria-label="Copy diagram source" onclick={() => copyCode(key, b.text)}>
                <i aria-hidden="true" class="codicon codicon-{copied === key ? 'check' : 'copy'}"></i><span>{copied === key ? "Copied" : "Copy"}</span>
              </button>
            </div>
          </div>
          {#if showSource[key]}
            <pre><code>{b.text}</code></pre>
          {:else}
            <div class="mm-wrap">{@render mermaidSvg(diagram, `mm-${uid}-${key}`)}</div>
          {/if}
        </div>
      {:else}
        <div class="code-box">
          <div class="code-head">
            <span class="lang" title={b.lang || "code"}>{b.lang || "code"}</span>
            <button class="copy" class:ok={copied === key} aria-label="Copy code" onclick={() => copyCode(key, b.text)}>
              <i aria-hidden="true" class="codicon codicon-{copied === key ? 'check' : 'copy'}"></i><span>{copied === key ? "Copied" : "Copy"}</span>
            </button>
          </div>
          <pre><code>{#each highlightCode(b.text, b.lang) as tok, k (k)}{#if tok.kind === "plain"}{tok.text}{:else}<span class="tok-{tok.kind}">{tok.text}</span>{/if}{/each}</code></pre>
        </div>
      {/if}
    {/if}
  {/each}
{/snippet}

<div class="says">
  {@render blockList(blocks, "b", false)}
</div>

<style>
  .says { display: flex; flex-direction: column; gap: 10px; max-width: 72ch; line-height: 1.6; overflow-wrap: anywhere; user-select: text; }
  p, ul, blockquote { margin: 0; }
  p { white-space: pre-wrap; color: var(--ink); }
  .hd { color: var(--ink-hi); font-weight: 600; letter-spacing: -0.01em; margin-top: 6px; }
  .h1 { font-size: 16px; line-height: 22px; padding-bottom: 4px; border-bottom: 1px solid var(--line); }
  .h2 { font-size: 14.5px; line-height: 20px; }
  .h3 { font-size: 13.5px; line-height: 19px; }
  .h4 { font-size: 13px; line-height: 18px; color: var(--ink-2); }
  hr { margin: 4px 0; border: 0; border-top: 1px solid var(--line-2); }
  blockquote { padding: 4px 0 4px 12px; border-left: 2px solid var(--orchil); color: var(--ink-2); white-space: pre-wrap; }
  .alert { display: flex; flex-direction: column; gap: 4px; padding: 8px 12px; border: 1px solid var(--line); border-left: 2px solid var(--alert-tone, var(--ink-3)); border-radius: 2px; background: var(--raised); }
  .alert-note { --alert-tone: var(--ink-hi); }
  .alert-tip { --alert-tone: var(--lichen); }
  .alert-important { --alert-tone: var(--orchil); }
  .alert-warning { --alert-tone: var(--weld); }
  .alert-caution { --alert-tone: var(--madder); }
  .alert-head { display: flex; align-items: center; gap: 6px; font-size: 11.5px; font-weight: 600; color: var(--alert-tone); }
  .alert-head i { font-size: 14px; }
  .alert-body { color: var(--ink); white-space: pre-wrap; }
  .carousel { display: flex; flex-direction: column; border: 1px solid var(--line-2); border-radius: 2px; background: var(--well); overflow: hidden; }
  .car-body { display: flex; flex-direction: column; gap: 8px; padding: 12px; }
  .car-nav { display: flex; flex-wrap: wrap; align-items: center; gap: 6px 8px; padding: 6px 8px; border-top: 1px solid var(--line); background: var(--panel); user-select: none; }
  .car-btn { display: inline-flex; flex: none; align-items: center; gap: 3px; height: 24px; padding: 0 8px; border: 1px solid var(--edge); border-radius: 2px; color: var(--ink-2); font-size: 11.5px; }
  .car-btn:hover:enabled { background: var(--hover-2); border-color: var(--ink-hi); color: var(--ink-hi); }
  .car-btn:disabled { color: var(--off); border-color: var(--line); cursor: default; }
  .car-btn i { font-size: 13px; }
  .car-dots { display: flex; align-items: center; gap: 0; min-width: 0; max-width: 100%; margin: 0 auto; padding-inline: 6px; overflow-x: auto; scrollbar-width: none; mask-image: linear-gradient(to right, transparent, #000 8px, #000 calc(100% - 8px), transparent); }
  .car-dot { display: grid; flex: none; place-items: center; width: 20px; height: 20px; border-radius: 2px; background: none; }
  .car-dot::before { content: ""; width: 7px; height: 7px; border-radius: 2px; background: var(--edge); transition: background-color 120ms ease; }
  .car-dot:hover::before { background: var(--ink-2); }
  .car-dot.on::before { background: var(--ink-hi); }
  .car-count { flex: none; font: 11px/16px var(--mono); color: var(--ink-3); }
  ul { padding: 0; list-style: none; display: flex; flex-direction: column; gap: 5px; }
  li { display: flex; align-items: flex-start; gap: 8px; }
  li > span:last-child { flex: 1; min-width: 0; }
  li.task.done > span:last-child { color: var(--ink-3); }
  .task-box { display: grid; place-items: center; flex: none; width: 14px; height: 14px; margin-top: 3px; border: 1px solid var(--edge); border-radius: 2px; background: var(--field); color: var(--lichen); }
  .task-box.checked { border-color: var(--lichen); background: var(--added); }
  .task-box i { font-size: 11px; }
  .mark { flex: none; min-width: 12px; color: var(--ink-3); }
  strong { color: var(--ink-hi); font-weight: 600; }
  del { color: var(--ink-3); }
  code { font: 12px/18px var(--mono); background: var(--well); border: 1px solid var(--line); border-radius: 2px; padding: 1px 5px; color: var(--ink-hi); }
  .file-chip { display: inline-flex; align-items: center; gap: 4px; vertical-align: -2px; max-width: 100%; height: 20px; padding: 0 6px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--raised); color: var(--ink-hi); font: 11.5px/18px var(--mono); user-select: none; }
  .file-chip:hover { background: var(--over); border-color: var(--ink-hi); }
  .file-chip i { flex: none; font-size: 12px; color: var(--ink-3); }
  .file-chip span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .img-blocked { display: inline-flex; align-items: center; gap: 5px; vertical-align: -2px; max-width: 100%; min-height: 20px; padding: 1px 7px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--raised); color: var(--ink-2); font: 11.5px/18px var(--mono); text-decoration: none; user-select: text; }
  a.img-blocked:hover { background: var(--over); border-color: var(--edge); color: var(--ink-hi); text-decoration: none; }
  .img-blocked i { flex: none; font-size: 12px; color: var(--ink-3); }
  .img-blocked span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .code-box { border: 1px solid var(--line-2); border-radius: 2px; background: var(--well); overflow: hidden; }
  .art-card { display: flex; flex-direction: column; align-items: flex-start; gap: 4px; width: 100%; padding: 10px 12px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--raised); color: var(--ink); text-align: left; white-space: normal; }
  button.art-card:hover { background: var(--over); border-color: var(--edge); }
  .art-top { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; width: 100%; color: var(--ink-3); font-size: 11.5px; }
  .art-top i { font-size: 14px; color: var(--ink-2); }
  .art-kind { padding: 0 5px; border: 1px solid var(--line-2); border-radius: 2px; background: var(--panel); color: var(--ink-2); font: 600 11px/16px var(--mono); }
  .art-ask { color: var(--weld); font-size: 11px; }
  .art-title { color: var(--ink-hi); font-size: 13.5px; line-height: 19px; font-weight: 600; }
  .art-go { display: inline-flex; align-items: center; gap: 4px; color: var(--ink-2); font-size: 12px; }
  .art-go i { font-size: 12px; }
  .code-head { display: flex; align-items: center; justify-content: space-between; gap: 8px; height: 28px; padding: 0 8px 0 10px; border-bottom: 1px solid var(--line); background: var(--panel); }
  .head-acts { display: flex; flex: none; align-items: center; gap: 2px; }
  .lang { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font: 11px/16px var(--mono); color: var(--ink-3); text-transform: lowercase; }
  .copy { display: inline-flex; flex: none; align-items: center; gap: 4px; height: 24px; padding: 0 7px; border-radius: 2px; color: var(--ink-3); font-size: 11.5px; }
  .copy:hover { background: var(--hover-2); color: var(--ink-hi); }
  .copy.ok { color: var(--lichen); }
  .copy i { font-size: 12px; }
  @media (pointer: coarse) { .copy { position: relative; height: 32px; padding: 0 12px; font-size: 13px; } .copy::after { content: ""; position: absolute; inset: -6px 0; } }
  .mm-wrap { padding: 12px; overflow-x: auto; scrollbar-width: thin; }
  .mm-svg { display: block; height: auto; margin: 0 auto; }
  .mm-node { fill: var(--raised); stroke: var(--edge-2); stroke-width: 1.25; }
  .mm-node.diamond { fill: var(--over); stroke: var(--orchil); }
  .mm-node.circle.dot { fill: var(--ink-hi); stroke: var(--ink-hi); }
  .mm-edge { stroke: var(--ink-3); stroke-width: 1.35; fill: none; }
  .mm-edge.dashed { stroke-dasharray: 4 3; }
  .mm-edge.thick { stroke-width: 2.25; stroke: var(--ink-2); }
  .mm-lifeline { stroke: var(--line-2); stroke-width: 1; stroke-dasharray: 4 4; }
  .mm-label { fill: var(--ink-hi); font: 12px/16px var(--mono); }
  .mm-elabel-bg { fill: var(--well); stroke: var(--line); stroke-width: 1; }
  .mm-elabel { fill: var(--ink-2); font: 11px/14px var(--mono); }
  pre { margin: 0; padding: 10px 12px; overflow-x: auto; font: 12px/18px var(--mono); }
  pre code { padding: 0; border: 0; background: none; color: var(--ink); }
  .tok-kw { color: var(--ink-hi); font-weight: 700; } /* as in the editor */
  .tok-str { color: #b7cca0; }
  .tok-num { color: #e0be9a; }
  .tok-com { color: #969693; }
  .tok-type { color: #a5c6d4; }
  a { color: var(--ink-hi); text-decoration: underline var(--edge); text-underline-offset: 3px; }
  a:hover { text-decoration-color: var(--ink-hi); }
  .wide { overflow-x: auto; border: 1px solid var(--line-2); border-radius: 2px; scrollbar-width: thin; }
  table { width: 100%; border-collapse: collapse; font-size: 12.5px; }
  th, td { padding: 5px 10px; border-bottom: 1px solid var(--line); text-align: left; overflow-wrap: normal; }
  th { background: var(--raised); color: var(--ink-hi); font-weight: 600; border-bottom-color: var(--line-2); }
  tr:last-child td { border-bottom: 0; }
  tbody tr:nth-child(even) td { background: color-mix(in srgb, var(--ink-hi) 3%, transparent); }
  td a { overflow-wrap: anywhere; }
  td:has(a) { min-width: 9em; }
  .plan { display: flex; flex-direction: column; gap: 6px; padding: 10px; border: 1px solid var(--line-2); border-radius: 2px; }
  .plan div { display: flex; flex-wrap: wrap; align-items: baseline; gap: 6px; }
  small { font-size: 12px; color: var(--ink-3); }
  .plan button { align-self: flex-start; height: 28px; padding: 0 13px; border-radius: 2px; background: var(--blue); color: var(--on); font-weight: 600; }
  .plan button:hover { background: var(--blue-hover); }
</style>
