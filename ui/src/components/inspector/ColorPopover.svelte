<script lang="ts">
  // Custom anchored SV color & token popover replacing native OS <input type="color"> dialogs.
  // Supports 2D Saturation/Value square, Hue & Alpha sliders, Hex / RGB / HSL format switcher with
  // numeric validation, EyeDropper (when supported), project palette swatches, and CSS variable tokens.
  import { tick } from "svelte";
  import { weft } from "../../lib/bridge.svelte.ts";
  import {
    colorParts,
    cssVarRef,
    hslToRgb,
    hsvToRgb,
    isColorValue,
    parseColorRgba,
    rgbToHex,
    rgbToHsl,
    rgbToHsv,
    withAlpha,
  } from "../../lib/cssfx.ts";

  type ColorFormat = "hex" | "rgb" | "hsl";

  let {
    anchorEl,
    color,
    label = "Color",
    rootVars,
    initialTab = "solid",
    fillMode,
    onSwitchFillMode,
    onchange,
    onclose,
  }: {
    anchorEl: HTMLElement | null;
    color: string;
    label?: string;
    rootVars?: Record<string, string>;
    initialTab?: "solid" | "tokens";
    fillMode?: "solid" | "gradient" | "image";
    onSwitchFillMode?: (mode: "solid" | "linear" | "image") => void;
    onchange: (next: string) => void;
    onclose: () => void;
  } = $props();

  const ctx = $derived.by(() => {
    const p = weft.projectColors();
    return {
      vars: rootVars ?? p.rootVars ?? {},
      pageColors: p.pageColors ?? [],
    };
  });

  const hasEyeDropper = typeof window !== "undefined" && "EyeDropper" in window;

  let tab = $state<"solid" | "tokens">("solid");
  $effect(() => { tab = initialTab; });
  let format = $state<ColorFormat>("hex");
  let popEl = $state<HTMLDivElement | null>(null);
  let pos = $state<{ top: number; left: number }>({ top: 120, left: 820 });

  // Active HSVA state synchronized cleanly from the incoming color string (except while dragging sliders).
  let hue = $state(220);
  let sat = $state(80);
  let val = $state(80);
  let alpha = $state(1);
  let dragging = $state<"sv" | "hue" | "alpha" | null>(null);

  let hexDraft = $state("#000000");
  let newTokenName = $state("");
  let savingToken = $state(false);
  let pickingEye = $state(false);

  const resolvedColor = $derived(weft.h.resolveVars(color || "") || color);
  const currentRgb = $derived(hsvToRgb(hue, sat, val));
  const currentHex = $derived(rgbToHex(currentRgb.r, currentRgb.g, currentRgb.b));
  const currentHsl = $derived(rgbToHsl(currentRgb.r, currentRgb.g, currentRgb.b));
  const currentCss = $derived(withAlpha(currentHex, alpha));
  const currentTokenRef = $derived(cssVarRef(color));

  $effect(() => {
    if (dragging) return;
    const rgba = parseColorRgba(resolvedColor || "#000000");
    if (!rgba) return;
    const nextHsv = rgbToHsv(rgba.r, rgba.g, rgba.b);
    // Preserve current hue when picking neutral gray/white/black so SV thumb doesn't snap to red (0deg).
    if (nextHsv.s > 0.5) hue = nextHsv.h;
    sat = nextHsv.s;
    val = nextHsv.v;
    alpha = rgba.a;
    hexDraft = rgbToHex(rgba.r, rgba.g, rgba.b);
  });

  const colorTokens = $derived.by(() => {
    const out: { name: string; short: string; resolved: string }[] = [];
    for (const [name, raw] of Object.entries(ctx.vars)) {
      if (!isColorValue(raw, weft.h.resolveVars)) continue;
      out.push({ name, short: name.replace(/^--/, ""), resolved: weft.h.resolveVars(raw) });
    }
    return out;
  });

  const paletteSwatches = $derived.by(() => {
    const seen = new Set<string>();
    const out: { label: string; value: string; css: string }[] = [];
    for (const tok of colorTokens) {
      const k = tok.resolved.toLowerCase();
      if (!seen.has(k)) {
        seen.add(k);
        out.push({ label: tok.name, value: rootVars !== undefined ? `var(${tok.name})` : tok.resolved, css: tok.resolved });
      }
    }
    for (const c of ctx.pageColors) {
      const parts = colorParts(c);
      const norm = parts ? withAlpha(parts.hex, parts.alpha) : c;
      if (!seen.has(norm.toLowerCase())) {
        seen.add(norm.toLowerCase());
        out.push({ label: norm, value: norm, css: norm });
      }
      if (out.length >= 16) break;
    }
    return out;
  });

  function updatePosition() {
    if (!anchorEl || typeof window === "undefined") return;
    const r = anchorEl.getBoundingClientRect();
    const w = popEl?.offsetWidth || 264;
    const h = popEl?.offsetHeight || 360;
    const gap = 8;
    // Open rightward from left sidebar triggers (Theme tab), or leftward from right inspector triggers.
    let left = r.left < window.innerWidth / 2
      ? Math.min(window.innerWidth - w - 12, Math.max(12, r.right + gap))
      : r.left - w - gap;
    if (left < 12) left = Math.min(window.innerWidth - w - 12, Math.max(12, r.right + gap));
    let top = r.top - 12;
    if (top + h > window.innerHeight - 12) top = Math.max(12, window.innerHeight - h - 12);
    if (top < 12) top = 12;
    pos = { top: Math.round(top), left: Math.round(left) };
  }

  $effect(() => {
    void anchorEl;
    void tab;
    void tick().then(updatePosition);
    const onWinResize = () => updatePosition();
    const onDocDown = (e: PointerEvent) => {
      const target = e.target as Node | null;
      if (!target) return;
      if (popEl?.contains(target) || anchorEl?.contains(target)) return;
      onclose();
    };
    const onDocKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.stopPropagation();
        onclose();
      }
    };
    window.addEventListener("resize", onWinResize);
    window.addEventListener("pointerdown", onDocDown, true);
    window.addEventListener("keydown", onDocKey, true);
    return () => {
      window.removeEventListener("resize", onWinResize);
      window.removeEventListener("pointerdown", onDocDown, true);
      window.removeEventListener("keydown", onDocKey, true);
    };
  });

  function emitHsv(nh = hue, ns = sat, nv = val, na = alpha) {
    hue = ((nh % 360) + 360) % 360;
    sat = Math.max(0, Math.min(100, Math.round(ns * 10) / 10));
    val = Math.max(0, Math.min(100, Math.round(nv * 10) / 10));
    alpha = Math.round(Math.max(0, Math.min(1, na)) * 100) / 100;
    const rgb = hsvToRgb(hue, sat, val);
    const hex = rgbToHex(rgb.r, rgb.g, rgb.b);
    hexDraft = hex;
    onchange(withAlpha(hex, alpha));
  }

  function applyRgba(r: number, g: number, b: number, a = alpha) {
    const cr = Math.max(0, Math.min(255, Math.round(r)));
    const cg = Math.max(0, Math.min(255, Math.round(g)));
    const cb = Math.max(0, Math.min(255, Math.round(b)));
    const nextHsv = rgbToHsv(cr, cg, cb);
    if (nextHsv.s > 0.5) hue = nextHsv.h;
    sat = nextHsv.s;
    val = nextHsv.v;
    alpha = Math.round(Math.max(0, Math.min(1, a)) * 100) / 100;
    const hex = rgbToHex(cr, cg, cb);
    hexDraft = hex;
    onchange(withAlpha(hex, alpha));
  }

  function bindTrackDrag(
    kind: "sv" | "hue" | "alpha",
    e: PointerEvent,
    onMove: (rx: number, ry: number) => void,
  ) {
    e.preventDefault();
    const el = e.currentTarget as HTMLElement;
    const rect = el.getBoundingClientRect();
    const step = (ev: PointerEvent) => {
      const rx = Math.max(0, Math.min(1, (ev.clientX - rect.left) / Math.max(1, rect.width)));
      const ry = Math.max(0, Math.min(1, (ev.clientY - rect.top) / Math.max(1, rect.height)));
      onMove(rx, ry);
    };
    dragging = kind;
    step(e);
    try { el.setPointerCapture(e.pointerId); } catch {}
    const up = (ev: PointerEvent) => {
      dragging = null;
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
      window.removeEventListener("pointercancel", up);
      try { if (el.hasPointerCapture(ev.pointerId)) el.releasePointerCapture(ev.pointerId); } catch {}
    };
    const move = (ev: PointerEvent) => step(ev);
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", up);
    window.addEventListener("pointercancel", up);
  }

  function commitHexInput(el: HTMLInputElement) {
    const t = el.value.trim();
    const normalized = /^[0-9a-f]{3,8}$/i.test(t) ? `#${t}` : t;
    const rgba = parseColorRgba(normalized);
    if (!rgba) {
      weft.toast(`"${t || "empty"}" isn't a valid hex color`, { ms: 2600 });
      hexDraft = currentHex;
      el.value = currentHex;
      return;
    }
    const nextAlpha = /^#[0-9a-f]{4}$/i.test(normalized) || /^#[0-9a-f]{8}$/i.test(normalized) ? rgba.a : alpha;
    applyRgba(rgba.r, rgba.g, rgba.b, nextAlpha);
  }

  function commitRgbChannel(ch: "r" | "g" | "b", el: HTMLInputElement) {
    const n = Number(el.value.trim());
    if (!Number.isFinite(n) || n < 0 || n > 255) {
      weft.toast("RGB channels must be between 0 and 255", { ms: 2600 });
      el.value = String(currentRgb[ch]);
      return;
    }
    const next = { ...currentRgb, [ch]: Math.round(n) };
    applyRgba(next.r, next.g, next.b, alpha);
  }

  function commitHslChannel(ch: "h" | "s" | "l", el: HTMLInputElement) {
    const raw = el.value.trim().replace(/[%°]$/, "");
    const n = Number(raw);
    const max = ch === "h" ? 360 : 100;
    if (!raw || !Number.isFinite(n) || n < 0 || n > max) {
      weft.toast(`${ch.toUpperCase()} must be between 0 and ${max}`, { ms: 2600 });
      el.value = String(currentHsl[ch]);
      return;
    }
    const next = { ...currentHsl, [ch]: ch === "h" ? ((n % 360) + 360) % 360 : Math.round(n) };
    const rgb = hslToRgb(next.h, next.s, next.l);
    hue = next.h;
    applyRgba(rgb.r, rgb.g, rgb.b, alpha);
  }

  function commitAlphaPercent(el: HTMLInputElement) {
    const raw = el.value.trim().replace(/%$/, "");
    const n = Number(raw);
    if (!raw || !Number.isFinite(n) || n < 0 || n > 100) {
      weft.toast("Opacity must be between 0% and 100%", { ms: 2600 });
      el.value = String(Math.round(alpha * 100));
      return;
    }
    emitHsv(hue, sat, val, n / 100);
  }

  async function pickFromScreen() {
    if (!hasEyeDropper || pickingEye) return;
    pickingEye = true;
    try {
      const EyeDropperCtor = (window as unknown as { EyeDropper: new () => { open(): Promise<{ sRGBHex: string }> } }).EyeDropper;
      const res = await new EyeDropperCtor().open();
      const rgba = parseColorRgba(res.sRGBHex);
      if (rgba) applyRgba(rgba.r, rgba.g, rgba.b, alpha);
    } catch {
      // Cancelled by user (Escape) — ignore quietly.
    } finally {
      pickingEye = false;
    }
  }

  async function createToken() {
    const raw = newTokenName.trim().replace(/^--+/, "");
    if (!raw) return weft.toast("Type a token name (e.g. void or accent)", { ms: 2600 });
    if (!/^[a-zA-Z][\w-]{0,63}$/.test(raw)) {
      return weft.toast("Token names start with a letter and use letters, digits, - or _", { ms: 3200 });
    }
    const cssName = `--${raw}`;
    const value = currentCss || "#ffffff";
    savingToken = true;
    try {
      const res = await weft.api("PATCH", "/api/root-css", { vars: { [cssName]: value } });
      if (res) {
        newTokenName = "";
        onchange(`var(${cssName})`);
        onclose();
        weft.toast(`Saved token ${cssName}`);
      }
    } finally {
      savingToken = false;
    }
  }
</script>

<div
  bind:this={popEl}
  class="weft-pop cp-pop"
  role="dialog"
  aria-label={`${label} color picker`}
  style={`top:${pos.top}px;left:${pos.left}px`}
>
  <div class="typo-pop-head">
    <div class="typo-tabs" role="tablist">
      <button
        type="button"
        role="tab"
        data-cp-tab="solid"
        aria-selected={tab === "solid"}
        class:on={tab === "solid" && (!fillMode || fillMode === "solid")}
        onclick={() => { tab = "solid"; }}
      >Solid</button>
      {#if onSwitchFillMode}
        <button
          type="button"
          role="tab"
          data-cp-tab="gradient"
          aria-selected={false}
          class:on={fillMode === "gradient"}
          onclick={() => { onSwitchFillMode("linear"); onclose(); }}
        >Gradient</button>
        <button
          type="button"
          role="tab"
          data-cp-tab="image"
          aria-selected={false}
          class:on={fillMode === "image"}
          onclick={() => { onSwitchFillMode("image"); onclose(); }}
        >Image</button>
      {/if}
      <button
        type="button"
        role="tab"
        data-cp-tab="tokens"
        aria-selected={tab === "tokens"}
        class:on={tab === "tokens"}
        onclick={() => { tab = "tokens"; }}
      >
        Tokens
        {#if colorTokens.length}<span class="typo-tab-n">{colorTokens.length}</span>{/if}
      </button>
    </div>
    <button type="button" class="icon-btn" aria-label="Close color picker" title="Close" onclick={onclose}>×</button>
  </div>

  {#if tab === "solid"}
    <div class="cp-body">
      <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
      <div
        class="cp-sv"
        role="slider"
        tabindex="0"
        aria-label="Color saturation and brightness"
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={Math.round(val)}
        aria-valuetext={`${Math.round(sat)}% saturation, ${Math.round(val)}% brightness`}
        style={`background-color:hsl(${hue}, 100%, 50%)`}
        onpointerdown={(e) => bindTrackDrag("sv", e, (rx, ry) => emitHsv(hue, rx * 100, (1 - ry) * 100, alpha))}
        onkeydown={(e) => {
          const step = e.shiftKey ? 10 : 2;
          if (e.key === "ArrowLeft") { e.preventDefault(); emitHsv(hue, sat - step, val, alpha); }
          else if (e.key === "ArrowRight") { e.preventDefault(); emitHsv(hue, sat + step, val, alpha); }
          else if (e.key === "ArrowUp") { e.preventDefault(); emitHsv(hue, sat, val + step, alpha); }
          else if (e.key === "ArrowDown") { e.preventDefault(); emitHsv(hue, sat, val - step, alpha); }
        }}
      >
        <div class="cp-sv-white"></div>
        <div class="cp-sv-black"></div>
        <span class="cp-sv-thumb" style={`left:${sat}%;top:${100 - val}%;background:${currentHex}`}></span>
      </div>

      <div class="cp-sliders-row">
        {#if hasEyeDropper}
          <button
            type="button"
            class="icon-btn cp-eyedropper"
            data-cp-eyedropper
            title="Pick color from screen"
            aria-label="Pick color from screen"
            onclick={() => void pickFromScreen()}
          >
            <svg width="14" height="14" viewBox="0 0 16 16" fill="none" aria-hidden="true">
              <path d="M9.6 3.4l3 3-6.4 6.4L3 13l.2-3.2 6.4-6.4z" stroke="currentColor" stroke-width="1.3" stroke-linejoin="round" />
              <path d="M8.3 4.7l3 3M11 2l3 3" stroke="currentColor" stroke-width="1.3" stroke-linecap="round" />
            </svg>
          </button>
        {/if}
        <span class="cp-preview-sw" title={currentCss}>
          <span style={`background:${currentCss}`}></span>
        </span>
        <div class="cp-tracks">
          <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
          <div
            class="cp-track cp-hue"
            role="slider"
            tabindex="0"
            aria-label="Hue"
            aria-valuemin={0}
            aria-valuemax={360}
            aria-valuenow={Math.round(hue)}
            onpointerdown={(e) => bindTrackDrag("hue", e, (rx) => emitHsv(rx * 360, sat, val, alpha))}
            onkeydown={(e) => {
              const step = e.shiftKey ? 15 : 3;
              if (e.key === "ArrowLeft" || e.key === "ArrowDown") { e.preventDefault(); emitHsv(hue - step, sat, val, alpha); }
              else if (e.key === "ArrowRight" || e.key === "ArrowUp") { e.preventDefault(); emitHsv(hue + step, sat, val, alpha); }
            }}
          >
            <span class="cp-track-thumb" style={`left:${(hue / 360) * 100}%;background:hsl(${hue}, 100%, 50%)`}></span>
          </div>
          <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
          <div
            class="cp-track cp-alpha"
            role="slider"
            tabindex="0"
            aria-label="Alpha"
            aria-valuemin={0}
            aria-valuemax={100}
            aria-valuenow={Math.round(alpha * 100)}
            onpointerdown={(e) => bindTrackDrag("alpha", e, (rx) => emitHsv(hue, sat, val, rx))}
            onkeydown={(e) => {
              const step = e.shiftKey ? 0.1 : 0.02;
              if (e.key === "ArrowLeft" || e.key === "ArrowDown") { e.preventDefault(); emitHsv(hue, sat, val, alpha - step); }
              else if (e.key === "ArrowRight" || e.key === "ArrowUp") { e.preventDefault(); emitHsv(hue, sat, val, alpha + step); }
            }}
          >
            <div class="cp-alpha-fill" style={`background:linear-gradient(to right, transparent, rgb(${currentRgb.r}, ${currentRgb.g}, ${currentRgb.b}))`}></div>
            <span class="cp-track-thumb" style={`left:${alpha * 100}%`}></span>
          </div>
        </div>
      </div>

      <div class="cp-inputs-row">
        <label class="fld cp-fmt-fld" title="Color format">
          <select aria-label="Color format" data-cp-format bind:value={format}>
            <option value="hex">Hex</option>
            <option value="rgb">RGB</option>
            <option value="hsl">HSL</option>
          </select>
        </label>

        {#if format === "hex"}
          <label class="fld cp-hex-fld">
            <input
              aria-label="Hex value"
              data-cp-hex
              data-mono=""
              value={hexDraft}
              onchange={(e) => commitHexInput(e.currentTarget as HTMLInputElement)}
              onkeydown={(e) => { if (e.key === "Enter") { e.preventDefault(); commitHexInput(e.currentTarget as HTMLInputElement); } }}
            >
          </label>
        {:else if format === "rgb"}
          <div class="cp-ch3">
            <label class="fld" title="Red"><input aria-label="Red" data-cp-rgb="r" value={String(currentRgb.r)} onchange={(e) => commitRgbChannel("r", e.currentTarget as HTMLInputElement)}></label>
            <label class="fld" title="Green"><input aria-label="Green" data-cp-rgb="g" value={String(currentRgb.g)} onchange={(e) => commitRgbChannel("g", e.currentTarget as HTMLInputElement)}></label>
            <label class="fld" title="Blue"><input aria-label="Blue" data-cp-rgb="b" value={String(currentRgb.b)} onchange={(e) => commitRgbChannel("b", e.currentTarget as HTMLInputElement)}></label>
          </div>
        {:else}
          <div class="cp-ch3">
            <label class="fld" title="Hue"><input aria-label="Hue degrees" data-cp-hsl="h" value={String(currentHsl.h)} onchange={(e) => commitHslChannel("h", e.currentTarget as HTMLInputElement)}></label>
            <label class="fld" title="Saturation"><input aria-label="Saturation percent" data-cp-hsl="s" value={String(currentHsl.s)} onchange={(e) => commitHslChannel("s", e.currentTarget as HTMLInputElement)}></label>
            <label class="fld" title="Lightness"><input aria-label="Lightness percent" data-cp-hsl="l" value={String(currentHsl.l)} onchange={(e) => commitHslChannel("l", e.currentTarget as HTMLInputElement)}></label>
          </div>
        {/if}

        <label class="fld cp-alpha-num" title="Opacity %">
          <input
            aria-label="Opacity percent"
            data-cp-alpha
            value={String(Math.round(alpha * 100))}
            onchange={(e) => commitAlphaPercent(e.currentTarget as HTMLInputElement)}
            onkeydown={(e) => { if (e.key === "Enter") { e.preventDefault(); commitAlphaPercent(e.currentTarget as HTMLInputElement); } }}
          ><span>%</span>
        </label>
      </div>

      {#if paletteSwatches.length}
        <div class="cp-pal-section">
          <div class="fx-pop-h">Project palette</div>
          <div class="cp-pal-grid">
            {#each paletteSwatches as sw (sw.label + sw.value)}
              <button
                type="button"
                class="cp-pal-sw"
                class:on={color.toLowerCase() === sw.value.toLowerCase()}
                title={sw.label}
                aria-label={`Apply color ${sw.label}`}
                style={`background:${sw.css}`}
                onclick={() => { onchange(sw.value); }}
              ></button>
            {/each}
          </div>
        </div>
      {/if}
    </div>
  {:else}
    <div class="cp-body cp-tokens-body">
      {#if currentTokenRef}
        <div class="cp-tok-current">
          <span>Bound: <code>{currentTokenRef.name}</code></span>
          <button type="button" class="btn subtle" onclick={() => { onchange(resolvedColor || currentCss); }}>Unlink</button>
        </div>
      {/if}
      {#if colorTokens.length}
        <div class="fx-tok-list">
          {#each colorTokens as tok (tok.name)}
            <button
              type="button"
              class="fx-tok-row"
              class:on={currentTokenRef?.name === tok.name}
              onclick={() => { onchange(rootVars !== undefined ? `var(${tok.name})` : tok.resolved); onclose(); }}
            >
              <span class="fx-tok-sw" style={`background:${tok.resolved}`}></span>
              <span class="fx-tok-name">{tok.short}</span>
              <span class="fx-tok-val">{tok.resolved}</span>
            </button>
          {/each}
        </div>
      {:else}
        <div class="fx-pop-empty">No color variables in Page Styles yet.</div>
      {/if}
      <div class="fx-tok-new">
        <input
          aria-label="New token name"
          placeholder="New token (e.g. void)"
          bind:value={newTokenName}
          onkeydown={(e) => { if (e.key === "Enter") { e.preventDefault(); void createToken(); } }}
        >
        <button type="button" class="btn subtle" disabled={savingToken} onclick={() => void createToken()}>Save</button>
      </div>
    </div>
  {/if}
</div>
