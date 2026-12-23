<script lang="ts">
  // Rich Paper-inspired Text inspector section with floating popovers:
  //   1. Fonts | Favorites | Tokens (searchable Google + OS System + Project fonts, live previews, CSS var tokens)
  //   2. Styles | Variable | Tokens (weight/italic instances, variable axis sliders & R R R preview, weight tokens)
  //   3. Formatting (live Lorem ipsum hover preview, 4-way align, case, wrap, keep words, line-clamp truncation)
  //   4. Features (live hover preview, OpenType GSUB/GPOS feature toggles)
  import { onMount, tick, untrack } from "svelte";
  import { weft } from "../../lib/bridge.svelte.ts";
  import Section from "./Section.svelte";
  import Fld from "./Fld.svelte";
  import FxColor from "./FxColor.svelte";
  import EyeBtn from "./EyeBtn.svelte";
  import FillsSection from "./FillsSection.svelte";
  import {
    NEW_TEXT_SHADOW,
    cssVarRef,
    formatTextShadows,
    lengthCss,
    lengthField,
    mergeVisibleAndHidden,
    parseHiddenAttr,
    parseTextShadows,
    splitVisibleAndHidden,
    type TextShadow,
  } from "../../lib/cssfx.ts";
  import {
    DEFAULT_ON_FEATURES,
    FEATURE_GROUPS,
    axisLabel,
    axisPreviewSpec,
    clampLinesOf,
    featureSampleText,
    formatFeatureSettings,
    formatVariationSettings,
    isFontFamilyToken,
    isFontWeightToken,
    parseFeatureSettings,
    parseVariationSettings,
    parseWeightNumber,
    primaryFamily,
    resolveFontInfo,
    truncationStyles,
    weightLabel,
    wrapModeOf,
    wrapStyles,
    type WrapMode,
  } from "../../lib/typography.ts";
  import type { Font, FontAxis, FontCatalog, FontFeature, Layer } from "../../lib/types.ts";

  let {
    node,
    inherited,
    rootVars = {},
    commitStyles,
  }: {
    node: Layer;
    inherited: Record<string, string>;
    rootVars?: Record<string, string>;
    commitStyles: (styles: Record<string, unknown>) => void;
  } = $props();

  const h = weft.h;
  const st = $derived(node.styles || {});
  const eff = $derived({ ...inherited, ...st });
  const ph = (key: string, fallback: string) => (inherited[key] != null ? h.px(inherited[key]) : fallback);

  // Reactive catalog/library/favorites synced via window.weft.events "fonts".
  let fontsState = $state<{ lib: Font[]; catalog: FontCatalog | null; loading: boolean; favs: string[] }>(weft.fontsModel());
  onMount(() => {
    const syncFonts = () => {
      fontsState = weft.fontsModel();
    };
    weft.events.addEventListener("fonts", syncFonts);
    void weft.ensureFontCatalog();
    return () => weft.events.removeEventListener("fonts", syncFonts);
  });

  const weights = ["", "100", "200", "300", "400", "500", "600", "700", "800", "900"];
  const textAligns = [
    ["left", "M2.5 4h11M2.5 8h7M2.5 12h9.5"],
    ["center", "M2.5 4h11M4.5 8h7M3.5 12h9"],
    ["right", "M2.5 4h11M6.5 8h7M4 12h9.5"],
  ] as const;

  const ownFontVarRef = $derived(cssVarRef(String(st.fontFamily || "")));
  const effFontVarRef = $derived(cssVarRef(String(eff.fontFamily || "")));
  const resolvedFontFamily = $derived.by(() => {
    const raw = String(eff.fontFamily || "");
    if (!effFontVarRef) return raw;
    const resolved = h.resolveVars(raw).trim();
    if (resolved && !/^var\(/i.test(resolved)) return resolved;
    return effFontVarRef.fallback || "";
  });
  const currentFamily = $derived(primaryFamily(resolvedFontFamily) || "Geist");
  const isCustomFamily = $derived(Boolean(st.fontFamily && String(st.fontFamily).trim() !== ""));
  const fontInfo = $derived(
    resolveFontInfo(
      currentFamily,
      fontsState.lib,
      fontsState.catalog?.google || [],
      fontsState.catalog?.system || [],
    ),
  );
  const currentItalic = $derived((eff.fontStyle || "normal") === "italic");
  const varCoords = $derived(parseVariationSettings(eff.fontVariationSettings));
  const ownWeightVarRef = $derived(cssVarRef(String(st.fontWeight || "")));
  const effWeightVarRef = $derived(cssVarRef(String(eff.fontWeight || "")));
  const resolvedFontWeight = $derived.by(() => {
    const raw = String(eff.fontWeight || "");
    if (!effWeightVarRef) return raw;
    const resolved = h.resolveVars(raw).trim();
    if (resolved && !/^var\(/i.test(resolved)) return resolved;
    return effWeightVarRef.fallback || "400";
  });
  const currentWeightNum = $derived(
    varCoords.wght != null ? Math.round(varCoords.wght) : parseWeightNumber(resolvedFontWeight, 400),
  );
  const currentStyleLabel = $derived(weightLabel(currentWeightNum, currentItalic));

  const formatLetterDisplay = (v: unknown): string => {
    if (v == null || v === "") return "";
    const s = String(v).trim();
    const emMatch = /^(-?\d+(?:\.\d+)?)em$/i.exec(s);
    if (emMatch) return `${Math.round(Number(emMatch[1]) * 10000) / 100}%`;
    if (s === "0" || s === "0px" || s === "normal") return "0%";
    return s;
  };

  // Vertical align (alignContent) & horizontal align (textAlign).
  const hAlign = $derived(eff.textAlign || "left");
  const vAlign = $derived.by(() => {
    const a = String(eff.alignContent || "normal");
    if (a === "center") return "center";
    if (a === "end" || a === "flex-end") return "end";
    return "normal";
  });

  // Popover state & positioning anchored to the left of the right inspector.
  type PopKind = "fonts" | "styles" | "formatting" | "features";
  let openPop = $state<PopKind | null>(null);
  let popTop = $state(120);
  let popRight = $state(288);
  let popEl = $state<HTMLDivElement | null>(null);
  let triggerWrapEl = $state<HTMLDivElement | null>(null);
  let searchInputEl = $state<HTMLInputElement | null>(null);

  // Fonts popover state
  let fontTab = $state<"fonts" | "favorites" | "tokens">("fonts");
  let fontSourceFilter = $state<"all" | "library" | "system" | "google">("all");
  let fontQuery = $state("");
  let fontScrollTop = $state(0);
  let fontScrollEl = $state<HTMLDivElement | null>(null);
  const FONT_ROW_H = 36;
  const FONT_VIEW_H = 324;

  // Styles / Variable / Tokens popover state
  let styleTab = $state<"styles" | "variable" | "tokens">("styles");
  let styleQuery = $state("");
  let previewAxisTag = $state<string | null>(null);

  // Token creation & inline Content textarea state
  let newFontTokenName = $state("");
  let savingFontToken = $state(false);
  let newWeightTokenName = $state("");
  let savingWeightToken = $state(false);
  let contentOpen = $state(false);

  // Formatting popover state
  let fmtPreview = $state<[string, string] | null>(null);

  // Features popover state
  let featPreview = $state<{ tag: string; feature: FontFeature; on: boolean } | null>(null);

  // Close popovers and reset transient text edit state when the selected layer ID changes.
  let lastNodeId = untrack(() => node.id);
  $effect(() => {
    if (node.id !== lastNodeId) {
      lastNodeId = node.id;
      openPop = null;
      fmtPreview = null;
      featPreview = null;
      contentOpen = false;
    }
  });

  function updatePopPosition() {
    if (typeof window === "undefined") return;
    const rightPanel = document.getElementById("right");
    const r = rightPanel?.getBoundingClientRect();
    popRight = r ? Math.max(8, Math.round(window.innerWidth - r.left + 8)) : 288;
    const trigR = triggerWrapEl?.getBoundingClientRect();
    const maxH = 440;
    const desiredTop = trigR ? Math.round(trigR.top - 32) : 110;
    popTop = Math.max(52, Math.min(window.innerHeight - maxH - 12, desiredTop));
  }

  async function togglePop(kind: PopKind) {
    if (openPop === kind) {
      openPop = null;
      return;
    }
    updatePopPosition();
    openPop = kind;
    fmtPreview = null;
    featPreview = null;
    if (kind === "fonts") {
      fontQuery = "";
      fontScrollTop = 0;
      void weft.ensureFontCatalog();
      await tick();
      searchInputEl?.focus();
    } else if (kind === "styles") {
      styleQuery = "";
      previewAxisTag = fontInfo.axes[0]?.tag ?? null;
      void weft.ensureFontCatalog();
      await tick();
      searchInputEl?.focus();
    }
  }

  $effect(() => {
    if (!openPop) return;
    const onDown = (e: PointerEvent) => {
      const target = e.target as Node | null;
      if (popEl && target && popEl.contains(target)) return;
      if (triggerWrapEl && target && triggerWrapEl.contains(target)) return;
      const btn = (target as HTMLElement | null)?.closest?.("[data-typo-pop]");
      if (btn) return;
      openPop = null;
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.stopPropagation();
        openPop = null;
      }
    };
    const onResize = () => updatePopPosition();
    window.addEventListener("pointerdown", onDown, true);
    window.addEventListener("keydown", onKey, true);
    window.addEventListener("resize", onResize);
    return () => {
      window.removeEventListener("pointerdown", onDown, true);
      window.removeEventListener("keydown", onKey, true);
      window.removeEventListener("resize", onResize);
    };
  });

  // Combined deduplicated catalog list for Fonts popover.
  type FontRowItem = {
    family: string;
    source: "library" | "system" | "google";
    badge: string;
    varAxesCount: number;
  };

  const allFontRows = $derived.by(() => {
    const map = new Map<string, FontRowItem>();
    for (const f of fontsState.lib) {
      const k = f.family.toLowerCase();
      if (!map.has(k)) {
        map.set(k, {
          family: f.family,
          source: "library",
          badge: f.builtin ? "Built-in" : f.source === "upload" ? "Upload" : "Project",
          varAxesCount: f.varAxes?.length || 0,
        });
      }
    }
    for (const s of fontsState.catalog?.system || []) {
      const k = s.family.toLowerCase();
      const prev = map.get(k);
      if (!prev) {
        map.set(k, {
          family: s.family,
          source: "system",
          badge: "System",
          varAxesCount: s.axes?.length || 0,
        });
      }
    }
    for (const g of fontsState.catalog?.google || []) {
      const k = g.family.toLowerCase();
      if (!map.has(k)) {
        map.set(k, {
          family: g.family,
          source: "google",
          badge: g.axes ? "Var" : "",
          varAxesCount: g.axes ? Object.keys(g.axes).length : 0,
        });
      }
    }
    const list = [...map.values()];
    list.sort((a, b) => a.family.localeCompare(b.family));
    return list;
  });

  const favSet = $derived(new Set(fontsState.favs.map((f) => f.toLowerCase())));

  const fontTokens = $derived.by(() => {
    const out: { name: string; short: string; raw: string; resolved: string; family: string }[] = [];
    for (const [name, raw] of Object.entries(rootVars || {})) {
      if (!isFontFamilyToken(name, raw, h.resolveVars)) continue;
      const resolved = h.resolveVars(raw).trim();
      out.push({
        name,
        short: name.replace(/^--/, ""),
        raw,
        resolved,
        family: primaryFamily(resolved) || resolved,
      });
    }
    return out.sort((a, b) => a.short.localeCompare(b.short));
  });

  const filteredFontTokens = $derived.by(() => {
    const q = fontQuery.trim().toLowerCase();
    if (!q) return fontTokens;
    return fontTokens.filter((t) => t.short.toLowerCase().includes(q) || t.resolved.toLowerCase().includes(q));
  });

  const weightTokens = $derived.by(() => {
    const out: { name: string; short: string; raw: string; resolved: string; weightNum: number }[] = [];
    for (const [name, raw] of Object.entries(rootVars || {})) {
      if (!isFontWeightToken(name, raw, h.resolveVars)) continue;
      const resolved = h.resolveVars(raw).trim();
      out.push({
        name,
        short: name.replace(/^--/, ""),
        raw,
        resolved,
        weightNum: parseWeightNumber(resolved, 400),
      });
    }
    return out.sort((a, b) => a.weightNum - b.weightNum || a.short.localeCompare(b.short));
  });

  const filteredWeightTokens = $derived.by(() => {
    const q = styleQuery.trim().toLowerCase();
    if (!q) return weightTokens;
    return weightTokens.filter((t) => t.short.toLowerCase().includes(q) || t.resolved.toLowerCase().includes(q));
  });

  const filteredFontRows = $derived.by(() => {
    const q = fontQuery.trim().toLowerCase();
    return allFontRows.filter((item) => {
      if (fontTab === "favorites" && !favSet.has(item.family.toLowerCase())) return false;
      if (fontTab === "fonts" && fontSourceFilter !== "all" && item.source !== fontSourceFilter) return false;
      if (q && !item.family.toLowerCase().includes(q)) return false;
      return true;
    });
  });

  const virtualWindow = $derived.by(() => {
    const total = filteredFontRows.length;
    const start = Math.max(0, Math.floor(fontScrollTop / FONT_ROW_H) - 4);
    const end = Math.min(total, start + Math.ceil(FONT_VIEW_H / FONT_ROW_H) + 8);
    return {
      totalH: total * FONT_ROW_H,
      start,
      items: filteredFontRows.slice(start, end),
    };
  });

  // Load Google Fonts tiny preview subsets whenever visible rows change in the Fonts popover.
  $effect(() => {
    if (openPop !== "fonts") return;
    for (const item of virtualWindow.items) {
      if (item.source === "google") {
        weft.queueFontPreview(item.family);
      }
    }
  });

  async function pickFontFamily(item: FontRowItem) {
    const stack = h.fontStack(item.family);
    commitStyles({
      fontFamily: stack,
      fontVariationSettings: st.fontVariationSettings ? null : undefined,
      fontOpticalSizing: st.fontOpticalSizing ? null : undefined,
    });
    if (item.source === "google") {
      await weft.selectGoogleFont(item.family);
    }
  }

  function pickFontToken(tok: { name: string; family: string }) {
    commitStyles({
      fontFamily: `var(${tok.name})`,
      fontVariationSettings: st.fontVariationSettings ? null : undefined,
      fontOpticalSizing: st.fontOpticalSizing ? null : undefined,
    });
    if (tok.family) weft.queueFontPreview(tok.family);
  }

  function unlinkFontFamily() {
    if (!ownFontVarRef) return;
    const resolved = resolvedFontFamily.trim() || ownFontVarRef.fallback || h.fontStack(currentFamily);
    commitStyles({ fontFamily: resolved });
  }

  async function createFontToken() {
    const clean = newFontTokenName.trim().replace(/^--+/, "").replace(/[^a-zA-Z0-9_-]+/g, "-").replace(/^-+|-+$/g, "");
    if (!clean) {
      weft.toast("Enter a token name (e.g. font-display)", { ms: 2500 });
      return;
    }
    const cssName = `--${clean}`;
    const value = (!ownFontVarRef && st.fontFamily?.trim())
      ? st.fontFamily.trim()
      : (resolvedFontFamily.trim() || h.fontStack(currentFamily));
    savingFontToken = true;
    try {
      const res = await weft.api("PATCH", "/api/root-css", { vars: { [cssName]: value } });
      if (res) {
        newFontTokenName = "";
        commitStyles({ fontFamily: `var(${cssName})` });
      }
    } finally {
      savingFontToken = false;
    }
  }

  // Style list for Styles tab.
  type StyleItem = {
    code: string;
    weight: number;
    italic: boolean;
    label: string;
  };

  const styleItems = $derived.by(() => {
    const q = styleQuery.trim().toLowerCase();
    const list: StyleItem[] = fontInfo.styles.map((code) => {
      const italic = code.endsWith("i");
      const weight = parseInt(code, 10) || 400;
      return { code, weight, italic, label: weightLabel(weight, italic) };
    });
    const regulars = list.filter((x) => !x.italic);
    const italics = list.filter((x) => x.italic);
    const ordered = [...regulars, ...italics];
    return q ? ordered.filter((x) => x.label.toLowerCase().includes(q) || String(x.weight).includes(q)) : ordered;
  });

  const firstItalicIndex = $derived(styleItems.findIndex((x) => x.italic));

  function pickStyle(item: StyleItem) {
    const nextCoords = { ...varCoords };
    const hasVarWght = fontInfo.axes.some((a) => a.tag === "wght");
    const hasExtraCoords = Object.keys(nextCoords).some((k) => k !== "wght");
    const patchObj: Record<string, unknown> = {
      fontWeight: String(item.weight),
      fontStyle: item.italic ? "italic" : inherited.fontStyle === "italic" ? "normal" : null,
    };
    if (hasVarWght && hasExtraCoords) {
      nextCoords.wght = item.weight;
      patchObj.fontVariationSettings = formatVariationSettings(nextCoords);
    } else if (st.fontVariationSettings && !hasExtraCoords) {
      patchObj.fontVariationSettings = null;
    }
    commitStyles(patchObj);
    openPop = null;
  }

  function pickWeightToken(tok: { name: string; weightNum: number }) {
    const nextCoords = { ...varCoords };
    const hasVarWght = fontInfo.axes.some((a) => a.tag === "wght");
    const hasExtraCoords = Object.keys(nextCoords).some((k) => k !== "wght");
    const patchObj: Record<string, unknown> = {
      fontWeight: `var(${tok.name})`,
    };
    if (hasVarWght && hasExtraCoords) {
      nextCoords.wght = tok.weightNum;
      patchObj.fontVariationSettings = formatVariationSettings(nextCoords);
    } else if (st.fontVariationSettings && !hasExtraCoords) {
      patchObj.fontVariationSettings = null;
    }
    commitStyles(patchObj);
    openPop = null;
  }

  function unlinkFontWeight() {
    if (!ownWeightVarRef) return;
    commitStyles({ fontWeight: String(parseWeightNumber(resolvedFontWeight, 400)) });
  }

  async function createWeightToken() {
    const clean = newWeightTokenName.trim().replace(/^--+/, "").replace(/[^a-zA-Z0-9_-]+/g, "-").replace(/^-+|-+$/g, "");
    if (!clean) {
      weft.toast("Enter a token name (e.g. weight-bold)", { ms: 2500 });
      return;
    }
    const cssName = `--${clean}`;
    const value = String(currentWeightNum);
    savingWeightToken = true;
    try {
      const res = await weft.api("PATCH", "/api/root-css", { vars: { [cssName]: value } });
      if (res) {
        newWeightTokenName = "";
        commitStyles({ fontWeight: `var(${cssName})` });
      }
    } finally {
      savingWeightToken = false;
    }
  }

  // Variable axes helpers.
  const activeAxis = $derived<FontAxis | null>(
    fontInfo.axes.find((a) => a.tag === previewAxisTag) || fontInfo.axes[0] || null,
  );
  const autoOpsz = $derived(String(eff.fontOpticalSizing || "auto") !== "none" && varCoords.opsz == null);
  const effectiveFontSizeNum = $derived(Math.max(8, Math.round(h.num(eff.fontSize, 16))));

  function axisValue(ax: FontAxis): number {
    if (ax.tag === "wght") return currentWeightNum;
    if (ax.tag === "opsz" && autoOpsz) {
      return Math.max(ax.min, Math.min(ax.max, effectiveFontSizeNum));
    }
    return varCoords[ax.tag] ?? ax.default;
  }

  function axisStep(ax: FontAxis): number {
    if (ax.tag === "wght") return 1;
    const span = ax.max - ax.min;
    if (span <= 1) return 0.01;
    if (span <= 10) return 0.1;
    return 1;
  }

  function axisSnap(ax: FontAxis, raw: number): number {
    if (ax.tag === "wght") {
      const span = ax.max - ax.min;
      const thresh = span * 0.025;
      for (let w = 100; w <= 900; w += 100) {
        if (w >= ax.min && w <= ax.max && Math.abs(raw - w) <= thresh) return w;
      }
    }
    return raw;
  }

  function setAxisCoord(ax: FontAxis, val: number) {
    const clamped = Math.max(ax.min, Math.min(ax.max, axisSnap(ax, val)));
    const next = { ...varCoords, [ax.tag]: clamped };
    const patchObj: Record<string, unknown> = {
      fontVariationSettings: formatVariationSettings(next),
    };
    if (ax.tag === "wght") {
      patchObj.fontWeight = String(Math.round(clamped));
    }
    if (ax.tag === "opsz") {
      patchObj.fontOpticalSizing = "none";
    }
    commitStyles(patchObj);
  }

  function setAutoOpsz(on: boolean) {
    const next = { ...varCoords };
    if (on) {
      delete next.opsz;
      commitStyles({
        fontOpticalSizing: inherited.fontOpticalSizing === "none" ? "auto" : null,
        fontVariationSettings: formatVariationSettings(next),
      });
    } else {
      const opszAx = fontInfo.axes.find((a) => a.tag === "opsz");
      const val = opszAx ? Math.max(opszAx.min, Math.min(opszAx.max, effectiveFontSizeNum)) : effectiveFontSizeNum;
      next.opsz = val;
      commitStyles({
        fontOpticalSizing: "none",
        fontVariationSettings: formatVariationSettings(next),
      });
    }
  }

  // Formatting controls state.
  const caseMode = $derived(String(eff.textTransform || "none"));
  const wrapMode = $derived(wrapModeOf(eff));
  const keepWordsOn = $derived(eff.wordBreak === "keep-all");
  const clampLines = $derived(clampLinesOf(eff));
  const fmtCaption = $derived.by(() => {
    if (!fmtPreview) return "";
    const [prop, val] = fmtPreview;
    if (prop === "textAlign") return `Align ${val}`;
    if (prop === "textTransform") return val === "none" ? "Normal case" : val[0].toUpperCase() + val.slice(1);
    if (prop === "textWrap") return val === "nowrap" ? "No wrapping" : val === "wrap" ? "Normal wrap" : val[0].toUpperCase() + val.slice(1);
    if (prop === "wordBreak") return val === "keep-all" ? "Keep CJK words" : "Split CJK words";
    if (prop === "WebkitLineClamp") return val === "0" ? "No truncation" : "Truncate overflow";
    return "";
  });

  // Features controls state.
  const customFeatures = $derived(parseFeatureSettings(eff.fontFeatureSettings));
  const groupedFeatures = $derived.by(() => {
    const byTag = new Map(fontInfo.features.map((f) => [f.tag, f]));
    const groups: { name: string; items: FontFeature[] }[] = [];
    for (const [groupName, tags] of FEATURE_GROUPS) {
      const items: FontFeature[] = [];
      for (const t of tags) {
        const f = byTag.get(t);
        if (f) items.push(f);
      }
      if (items.length) groups.push({ name: groupName, items });
    }
    return groups;
  });

  function isFeatureOn(tag: string): boolean {
    if (tag in customFeatures) return customFeatures[tag];
    return DEFAULT_ON_FEATURES.has(tag);
  }

  function setFeatureToggle(tag: string, on: boolean) {
    const next = { ...customFeatures };
    if (on === DEFAULT_ON_FEATURES.has(tag) && !inherited.fontFeatureSettings) {
      delete next[tag];
    } else {
      next[tag] = on;
    }
    commitStyles({ fontFeatureSettings: formatFeatureSettings(next) });
  }

  function handleFontUpload(e: Event) {
    e.stopPropagation();
    const input = e.currentTarget as HTMLInputElement;
    if (input.files?.length) void weft.uploadFonts(input.files);
    input.value = "";
  }

  // ---- Rich Text Decorations: Underline, Stroke, Text Shadow (collapsible + subsections + eye toggles) ----
  let textFxPatchEl = $state<HTMLInputElement | null>(null);
  type HiddenUnderline = { line: string; thickness?: string; offset?: string; style?: string; color?: string };
  type HiddenStroke = { width: string; color?: string; paintOrder?: string };
  type HiddenTextFx = {
    fills?: unknown[];
    underline?: HiddenUnderline;
    stroke?: HiddenStroke;
    shadows?: unknown[];
  };
  const hiddenTextFx = $derived.by((): HiddenTextFx => {
    const raw = node.attrs?.["data-weft-hidden-textfx"];
    if (!raw) return {};
    try {
      const obj = JSON.parse(raw);
      return obj && typeof obj === "object" ? (obj as HiddenTextFx) : {};
    } catch {
      return {};
    }
  });

  function commitTextFx(nextStyles: Record<string, unknown>, patchHidden?: Partial<HiddenTextFx>) {
    if (!textFxPatchEl) return;
    const attrsPatch: Record<string, unknown> = {};
    if (patchHidden) {
      const nextObj: Record<string, unknown> = { ...hiddenTextFx };
      for (const [k, v] of Object.entries(patchHidden)) {
        if (v === undefined || (Array.isArray(v) && v.length === 0)) delete nextObj[k];
        else nextObj[k] = v;
      }
      const nextStr = Object.keys(nextObj).length ? JSON.stringify(nextObj) : null;
      if ((nextStr ?? null) !== (node.attrs?.["data-weft-hidden-textfx"] ?? null)) {
        attrsPatch["data-weft-hidden-textfx"] = nextStr;
      }
    }
    if (!Object.keys(nextStyles).length && !Object.keys(attrsPatch).length) return;
    textFxPatchEl.value = JSON.stringify({
      ...(Object.keys(nextStyles).length ? { styles: nextStyles } : {}),
      ...(Object.keys(attrsPatch).length ? { attrs: attrsPatch } : {}),
    });
    textFxPatchEl.dispatchEvent(new Event("change", { bubbles: true }));
  }

  // Underline
  const UNDERLINE_STYLES = ["solid", "wavy", "dotted", "dashed", "double"] as const;
  const ownUnderlineOn = $derived(String(st.textDecorationLine || "").split(/\s+/).includes("underline"));
  const inhUnderlineOn = $derived(String(inherited.textDecorationLine || "").split(/\s+/).includes("underline"));
  const hiddenUnderline = $derived(hiddenTextFx.underline || null);
  const underlineHidden = $derived(!ownUnderlineOn && Boolean(hiddenUnderline));
  const underlinePresent = $derived(ownUnderlineOn || inhUnderlineOn || Boolean(hiddenUnderline));
  const uLine = $derived(underlineHidden && hiddenUnderline ? hiddenUnderline.line : String(eff.textDecorationLine || "underline"));
  const uThick = $derived(underlineHidden && hiddenUnderline ? (hiddenUnderline.thickness || "1px") : String(eff.textDecorationThickness || "1px"));
  const uOffset = $derived(underlineHidden && hiddenUnderline ? (hiddenUnderline.offset || "auto") : String(eff.textUnderlineOffset || "auto"));
  const uStyle = $derived(underlineHidden && hiddenUnderline ? (hiddenUnderline.style || "solid") : String(eff.textDecorationStyle || "solid"));
  const uColor = $derived(underlineHidden && hiddenUnderline ? (hiddenUnderline.color || "") : String(st.textDecorationColor ?? inherited.textDecorationColor ?? ""));

  function addUnderline() {
    commitTextFx(
      {
        textDecorationLine: "underline",
        textDecorationStyle: "solid",
        textDecorationThickness: "1px",
        textUnderlineOffset: "auto",
      },
      { underline: undefined },
    );
  }
  function setUnderline(patch: Partial<HiddenUnderline>) {
    if (underlineHidden && hiddenUnderline) {
      commitTextFx({}, { underline: { ...hiddenUnderline, ...patch } });
      return;
    }
    const stylesPatch: Record<string, unknown> = {};
    if (patch.line !== undefined) stylesPatch.textDecorationLine = patch.line;
    if (patch.thickness !== undefined) stylesPatch.textDecorationThickness = patch.thickness;
    if (patch.offset !== undefined) stylesPatch.textUnderlineOffset = patch.offset;
    if (patch.style !== undefined) stylesPatch.textDecorationStyle = patch.style;
    if (patch.color !== undefined) stylesPatch.textDecorationColor = patch.color || null;
    commitTextFx(stylesPatch);
  }
  function toggleUnderline() {
    if (underlineHidden && hiddenUnderline) {
      commitTextFx(
        {
          textDecorationLine: hiddenUnderline.line || "underline",
          textDecorationThickness: hiddenUnderline.thickness ?? null,
          textUnderlineOffset: hiddenUnderline.offset ?? null,
          textDecorationStyle: hiddenUnderline.style ?? null,
          textDecorationColor: hiddenUnderline.color || null,
        },
        { underline: undefined },
      );
      return;
    }
    commitTextFx(
      {
        textDecorationLine: inhUnderlineOn ? "none" : null,
        textDecorationThickness: inherited.textDecorationThickness ? "auto" : null,
        textUnderlineOffset: inherited.textUnderlineOffset ? "auto" : null,
        textDecorationStyle: inherited.textDecorationStyle ? "solid" : null,
        textDecorationColor: inherited.textDecorationColor ? "currentcolor" : null,
      },
      {
        underline: {
          line: uLine,
          thickness: uThick,
          offset: uOffset,
          style: uStyle,
          color: uColor || undefined,
        },
      },
    );
  }
  function removeUnderline() {
    commitTextFx(
      {
        textDecorationLine: inhUnderlineOn ? "none" : null,
        textDecorationThickness: inherited.textDecorationThickness ? "auto" : null,
        textUnderlineOffset: inherited.textUnderlineOffset ? "auto" : null,
        textDecorationStyle: inherited.textDecorationStyle ? "solid" : null,
        textDecorationColor: inherited.textDecorationColor ? "currentcolor" : null,
      },
      { underline: undefined },
    );
  }

  // Stroke
  const hasStrokeWidth = (v: unknown) => {
    const s = String(v ?? "").trim();
    return s !== "" && s !== "0" && s !== "0px";
  };
  const ownStrokeOn = $derived(hasStrokeWidth(st.WebkitTextStrokeWidth));
  const inhStrokeOn = $derived(hasStrokeWidth(inherited.WebkitTextStrokeWidth));
  const hiddenStroke = $derived(hiddenTextFx.stroke || null);
  const strokeHidden = $derived(!ownStrokeOn && Boolean(hiddenStroke));
  const strokePresent = $derived(ownStrokeOn || inhStrokeOn || Boolean(hiddenStroke));
  const strokeWidth = $derived(strokeHidden && hiddenStroke ? hiddenStroke.width : String(eff.WebkitTextStrokeWidth || "1px"));
  const strokeColor = $derived(strokeHidden && hiddenStroke ? (hiddenStroke.color || "#000000") : String(eff.WebkitTextStrokeColor || "#000000"));
  const strokePaintOrder = $derived(strokeHidden && hiddenStroke ? (hiddenStroke.paintOrder || "") : String(eff.paintOrder || ""));

  function addStroke() {
    commitTextFx(
      {
        WebkitTextStrokeWidth: "1px",
        WebkitTextStrokeColor: "#000000",
        paintOrder: "stroke fill",
      },
      { stroke: undefined },
    );
  }
  function setStroke(patch: Partial<HiddenStroke>) {
    if (strokeHidden && hiddenStroke) {
      commitTextFx({}, { stroke: { ...hiddenStroke, ...patch } });
      return;
    }
    const stylesPatch: Record<string, unknown> = {};
    if (patch.width !== undefined) stylesPatch.WebkitTextStrokeWidth = patch.width;
    if (patch.color !== undefined) stylesPatch.WebkitTextStrokeColor = patch.color;
    if (patch.paintOrder !== undefined) stylesPatch.paintOrder = patch.paintOrder || null;
    commitTextFx(stylesPatch);
  }
  function toggleStroke() {
    if (strokeHidden && hiddenStroke) {
      commitTextFx(
        {
          WebkitTextStrokeWidth: hiddenStroke.width || "1px",
          WebkitTextStrokeColor: hiddenStroke.color || "#000000",
          paintOrder: hiddenStroke.paintOrder || null,
        },
        { stroke: undefined },
      );
      return;
    }
    commitTextFx(
      {
        WebkitTextStrokeWidth: inhStrokeOn ? "0px" : null,
        WebkitTextStrokeColor: inherited.WebkitTextStrokeColor ? "transparent" : null,
        paintOrder: inherited.paintOrder ? "normal" : null,
      },
      {
        stroke: {
          width: strokeWidth,
          color: strokeColor,
          paintOrder: strokePaintOrder || undefined,
        },
      },
    );
  }
  function removeStroke() {
    commitTextFx(
      {
        WebkitTextStrokeWidth: inhStrokeOn ? "0px" : null,
        WebkitTextStrokeColor: inherited.WebkitTextStrokeColor ? "transparent" : null,
        paintOrder: inherited.paintOrder ? "normal" : null,
      },
      { stroke: undefined },
    );
  }

  // Text Shadow
  const ownTextShadow = $derived(st.textShadow != null && String(st.textShadow).trim() !== "");
  const rawTextShadow = $derived(String((ownTextShadow ? st.textShadow : inherited.textShadow) ?? ""));
  const parsedTextShadows = $derived(parseTextShadows(rawTextShadow));
  const hiddenTextShadows = $derived(
    Array.isArray(hiddenTextFx.shadows) ? parseHiddenAttr<TextShadow>(JSON.stringify(hiddenTextFx.shadows)) : [],
  );
  const mergedTextShadows = $derived(
    parsedTextShadows !== null ? mergeVisibleAndHidden(parsedTextShadows, hiddenTextShadows) : [],
  );

  function commitTextShadows(nextMerged: { item: TextShadow; hidden: boolean }[]) {
    const { visible, hidden } = splitVisibleAndHidden(nextMerged);
    const nextCss = formatTextShadows(visible) || (String(inherited.textShadow ?? "").trim() ? "none" : "");
    const stylesPatch: Record<string, unknown> = {};
    if (!(ownTextShadow && nextCss === String(st.textShadow ?? "").trim()) && !(!ownTextShadow && nextCss === "")) {
      stylesPatch.textShadow = nextCss || null;
    }
    commitTextFx(stylesPatch, { shadows: hidden.length ? hidden : undefined });
  }
  const addTextShadow = () =>
    commitTextShadows([...mergedTextShadows.map(({ item, hidden }) => ({ item, hidden })), { item: { ...NEW_TEXT_SHADOW }, hidden: false }]);
  const setTextShadow = (idx: number, patch: Partial<TextShadow>) =>
    commitTextShadows(mergedTextShadows.map((m, j) => (j === idx ? { item: { ...m.item, ...patch }, hidden: m.hidden } : { item: m.item, hidden: m.hidden })));
  const toggleTextShadow = (idx: number) =>
    commitTextShadows(mergedTextShadows.map((m, j) => (j === idx ? { item: m.item, hidden: !m.hidden } : { item: m.item, hidden: m.hidden })));
  const removeTextShadow = (idx: number) =>
    commitTextShadows(mergedTextShadows.filter((_, j) => j !== idx).map(({ item, hidden }) => ({ item, hidden })));

  function stepTextShadowLen(e: KeyboardEvent, idx: number, k: "x" | "y" | "blur") {
    if (e.key !== "ArrowUp" && e.key !== "ArrowDown") return;
    const el = e.currentTarget as HTMLInputElement;
    if (!/^-?\d*\.?\d+$/.test(el.value.trim())) return;
    e.preventDefault();
    e.stopPropagation();
    let n = Number(el.value) + (e.key === "ArrowUp" ? 1 : -1) * (e.shiftKey ? 10 : 1);
    if (k === "blur") n = Math.max(0, n);
    el.value = String(n);
    setTextShadow(idx, { [k]: lengthCss(String(n)) ?? "0" });
  }

  // Effects the text doesn't have are offered by one "Add effect" button instead of an empty row each.
  let pickEffect = $state(false);
  const textShadowPresent = $derived(parsedTextShadows === null || mergedTextShadows.length > 0);
  const missingEffects = $derived(([
    ["underline", "Underline", addUnderline, underlinePresent],
    ["stroke", "Stroke", addStroke, strokePresent],
    ["text-shadow", "Shadow", addTextShadow, textShadowPresent],
  ] as [string, string, () => void, boolean][]).filter(([, , , present]) => !present));
</script>

<Section key="node-type" collapsible={false} title="Text">
  {#snippet actions()}
    {#if !node.children.length}
      <button
        type="button"
        class="icon-btn"
        class:on={contentOpen}
        data-typo-content-toggle
        aria-expanded={contentOpen}
        title="Edit text content (or double-click on canvas)"
        aria-label="Edit text content"
        onclick={() => { contentOpen = !contentOpen; }}
      >
        <svg width="13" height="13" viewBox="0 0 16 16" fill="none" aria-hidden="true">
          <path d="M3 4h10M3 8h7M3 12h5" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" />
          <path d="M11.5 10.5 14 8l-1-1-2.5 2.5-.4 1.4z" stroke="currentColor" stroke-width="1.2" stroke-linejoin="round" />
        </svg>
      </button>
    {/if}
    <button
      type="button"
      class="icon-btn"
      class:on={openPop === "features" || Object.keys(customFeatures).length > 0}
      data-typo-pop="features"
      title="Font features"
      aria-label="Font features"
      onclick={() => void togglePop("features")}
    >
      <svg width="13" height="13" viewBox="0 0 12 12" fill="currentColor" aria-hidden="true">
        <path d="M4.16 10.6c-.49 0-.9-.13-1.22-.38-.32-.26-.56-.63-.72-1.11-.14-.48-.21-1.05-.21-1.71 0-.56.07-1.15.21-1.78.15-.62.37-1.23.66-1.82.29-.6.64-1.14 1.05-1.62.42-.48.9-.86 1.44-1.15.54-.29 1.14-.43 1.8-.43.26 0 .51.03.75.09.25.05.48.13.68.23.22.1.4.22.54.36l.61-.48h.4L8.84 6.68c-.04.18-.08.4-.13.65-.05.25-.09.5-.12.75-.02.25-.04.47-.04.65 0 .32.05.58.15.77.11.18.27.27.5.27.2 0 .41-.04.61-.13.21-.09.43-.23.69-.41l.27.43c-.16.16-.36.31-.6.45-.23.14-.48.26-.74.34-.25.1-.51.14-.76.14-.42 0-.74-.13-.97-.39-.22-.28-.32-.67-.32-1.19 0-.23.02-.45.05-.67.04-.21.09-.46.15-.74h-.09c-.32.68-.66 1.25-1.02 1.69-.36.44-.73.77-1.12.99-.37.2-.77.3-1.19.3Zm.38-.83c.32 0 .67-.13 1.03-.4.36-.26.7-.62 1.03-1.08.32-.46.61-.97.86-1.53.25-.58.44-1.16.57-1.76l.65-2.99a2.1 2.1 0 0 0-.69-.46 2.2 2.2 0 0 0-.86-.16c-.52 0-1 .16-1.45.49-.44.31-.84.74-1.18 1.28-.34.53-.6 1.13-.79 1.8-.19.67-.28 1.36-.28 2.08 0 .88.14 1.56.41 2.03.28.47.71.7 1.28.7Z" />
      </svg>
    </button>
    <button
      type="button"
      class="icon-btn"
      class:on={openPop === "formatting" || hAlign === "justify" || caseMode !== "none" || wrapMode !== "normal" || keepWordsOn || clampLines !== null}
      data-typo-pop="formatting"
      title="Formatting"
      aria-label="Formatting"
      onclick={() => void togglePop("formatting")}
    >
      <svg width="13" height="13" viewBox="0 0 16 16" fill="none" aria-hidden="true">
        <path d="M4.5 2.5v11M11.5 2.5v11" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" />
        <circle cx="4.5" cy="6" r="1.8" fill="var(--panel)" stroke="currentColor" stroke-width="1.35" />
        <circle cx="11.5" cy="10" r="1.8" fill="var(--panel)" stroke="currentColor" stroke-width="1.35" />
      </svg>
    </button>
  {/snippet}

  <div class="typo-triggers" bind:this={triggerWrapEl}>
    <!-- Font family picker button + linked token pill + synced hidden input for inspector / test compatibility -->
    <div class="typo-trig-row">
      <button
        type="button"
        class="typo-pick"
        class:on={openPop === "fonts"}
        class:inherited={!isCustomFamily && Boolean(inherited.fontFamily)}
        class:has-token={Boolean(effFontVarRef)}
        data-typo-pop="fonts"
        title={effFontVarRef ? `${effFontVarRef.name} (${currentFamily})` : "Choose font family"}
        onclick={() => void togglePop("fonts")}
      >
        <span class="typo-ico serif" aria-hidden="true">F</span>
        {#if effFontVarRef}
          <span class="fx-token-pill typo-tok-pill">{effFontVarRef.name.replace(/^--/, "")}</span>
          <span class="typo-val typo-val-sub">{currentFamily}</span>
        {:else}
          <span class="typo-val">{currentFamily}</span>
        {/if}
        <svg class="typo-caret" width="10" height="10" viewBox="0 0 12 12" fill="none" aria-hidden="true"><path d="M3 4.5 6 7.5l3-3" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" /></svg>
      </button>
      {#if ownFontVarRef}
        <button
          type="button"
          class="icon-btn fx-token-btn is-linked"
          data-typo-unlink="fontFamily"
          title={`Unlink ${ownFontVarRef.name}`}
          aria-label="Unlink font token"
          onclick={unlinkFontFamily}
        >
          <svg width="13" height="13" viewBox="0 0 16 16" fill="none" aria-hidden="true">
            <path d="M6.6 9.4 5.2 10.8a2.3 2.3 0 1 1-3.25-3.25l1.8-1.8a2.3 2.3 0 0 1 3.25 0M9.4 6.6l1.4-1.4a2.3 2.3 0 1 1 3.25 3.25l-1.8 1.8a2.3 2.3 0 0 1-3.25 0" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" />
            <path d="m3 3 10 10" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" />
          </svg>
        </button>
      {/if}
    </div>
    <input type="hidden" data-style="fontFamily" data-kind="font" value={st.fontFamily ?? ""} />

    <!-- Font style & variable axes picker button + synced hidden select for inspector / test compatibility -->
    <div class="typo-trig-row">
      <button
        type="button"
        class="typo-pick"
        class:on={openPop === "styles"}
        class:inherited={!st.fontWeight && Boolean(inherited.fontWeight)}
        class:has-token={Boolean(effWeightVarRef)}
        data-typo-pop="styles"
        title={effWeightVarRef ? `${effWeightVarRef.name} (${currentStyleLabel})` : "Choose font weight, italic, or variable axes"}
        onclick={() => void togglePop("styles")}
      >
        <span class="typo-ico axis" aria-hidden="true">A</span>
        {#if effWeightVarRef}
          <span class="fx-token-pill typo-tok-pill">{effWeightVarRef.name.replace(/^--/, "")}</span>
          <span class="typo-val typo-val-sub">{currentStyleLabel}</span>
        {:else}
          <span class="typo-val">{currentStyleLabel}</span>
        {/if}
        {#if fontInfo.axes.length > 0}<span class="typo-badge">Var</span>{/if}
        <svg class="typo-caret" width="10" height="10" viewBox="0 0 12 12" fill="none" aria-hidden="true"><path d="M3 4.5 6 7.5l3-3" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" /></svg>
      </button>
      {#if ownWeightVarRef}
        <button
          type="button"
          class="icon-btn fx-token-btn is-linked"
          data-typo-unlink="fontWeight"
          title={`Unlink ${ownWeightVarRef.name}`}
          aria-label="Unlink font weight token"
          onclick={unlinkFontWeight}
        >
          <svg width="13" height="13" viewBox="0 0 16 16" fill="none" aria-hidden="true">
            <path d="M6.6 9.4 5.2 10.8a2.3 2.3 0 1 1-3.25-3.25l1.8-1.8a2.3 2.3 0 0 1 3.25 0M9.4 6.6l1.4-1.4a2.3 2.3 0 1 1 3.25 3.25l-1.8 1.8a2.3 2.3 0 0 1-3.25 0" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" />
            <path d="m3 3 10 10" stroke="currentColor" stroke-width="1.35" stroke-linecap="round" />
          </svg>
        </button>
      {/if}
    </div>
    <select data-style="fontWeight" hidden tabindex="-1" aria-hidden="true" value={String(st.fontWeight || "")}>
      {#each weights as w (w)}<option value={w}>{w || "—"}</option>{/each}
      {#if st.fontWeight && !weights.includes(String(st.fontWeight))}<option value={String(st.fontWeight)}>{st.fontWeight}</option>{/if}
    </select>
  </div>

  <!-- Size / Line height / Letter spacing -->
  <div class="typo-metrics">
    <label class="fld" title="Font size">
      <span class="typo-m-ico" aria-hidden="true">↕A</span>
      <input data-style="fontSize" aria-label="Font size" value={h.px(st.fontSize)} placeholder={ph("fontSize", "16")} />
    </label>
    <label class="fld" title="Line height">
      <span class="typo-m-ico" aria-hidden="true">Ā</span>
      <input data-style="lineHeight" aria-label="Line height" value={h.px(st.lineHeight)} placeholder={ph("lineHeight", "normal")} />
    </label>
    <label class="fld" title="Letter spacing (em, px, or %)">
      <span class="typo-m-ico" aria-hidden="true">|A|</span>
      <input data-style="letterSpacing" aria-label="Letter spacing" value={formatLetterDisplay(st.letterSpacing)} placeholder={formatLetterDisplay(inherited.letterSpacing) || "0%"} />
    </label>
  </div>

  <!-- Horizontal + Vertical alignment bars -->
  <div class="typo-align-row">
    <div class="seg typo-seg-3" role="group" aria-label="Horizontal text alignment">
      {#each textAligns as [a, d] (a)}
        <button type="button" data-action="textAlign" data-v={a} class={hAlign === a ? "on" : ""} title="Align {a}" aria-label="Align {a}">
          <svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path {d} stroke="currentColor" stroke-width="1.4" stroke-linecap="round" /></svg>
        </button>
      {/each}
    </div>
    <div class="seg typo-seg-3" role="group" aria-label="Vertical text alignment">
      <button type="button" class={vAlign === "normal" ? "on" : ""} title="Align top" aria-label="Align top" onclick={() => commitStyles({ alignContent: inherited.alignContent ? "normal" : null })}>
        <svg width="12" height="12" viewBox="0 0 12 12" fill="none" aria-hidden="true">
          <rect width="12" height="1.2" fill="currentColor" rx="0.5" />
          <path d="M6 10.5V3.5M3.5 5.5 6 3l2.5 2.5" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" />
        </svg>
      </button>
      <button type="button" class={vAlign === "center" ? "on" : ""} title="Align middle" aria-label="Align middle" onclick={() => commitStyles({ alignContent: "center" })}>
        <svg width="12" height="12" viewBox="0 0 12 12" fill="none" aria-hidden="true">
          <rect y="5.4" width="12" height="1.2" fill="currentColor" rx="0.5" />
          <path d="M6 1v3.2M4.2 2.8 6 4.5l1.8-1.7M6 11V7.8M4.2 9.2 6 7.5l1.8 1.7" stroke="currentColor" stroke-width="1.15" stroke-linecap="round" stroke-linejoin="round" />
        </svg>
      </button>
      <button type="button" class={vAlign === "end" ? "on" : ""} title="Align bottom" aria-label="Align bottom" onclick={() => commitStyles({ alignContent: "end" })}>
        <svg width="12" height="12" viewBox="0 0 12 12" fill="none" aria-hidden="true">
          <rect y="10.8" width="12" height="1.2" fill="currentColor" rx="0.5" />
          <path d="M6 1.5v7M3.5 6.5 6 9l2.5-2.5" stroke="currentColor" stroke-width="1.2" stroke-linecap="round" stroke-linejoin="round" />
        </svg>
      </button>
    </div>
  </div>

  <!-- Unified Text Fill (Solid -> color; Gradient/Image -> background-clip: text) + synced hidden color input -->
  <input type="hidden" data-style="color" value={st.color ?? ""} />
  <input type="hidden" data-patch bind:this={textFxPatchEl} />
  <FillsSection mode="text" styles={st} inherited={inherited} attrs={node.attrs || {}} {rootVars} />

  <!-- Text decorations in use: Underline, Stroke, Text shadow -->
  {#if underlinePresent}
  <div class="typo-sub" data-typo-sub="underline">
    <div class="sub-h">
      <span>Underline</span>
      <span class="sub-acts">
          <EyeBtn hidden={underlineHidden} label="underline" onclick={toggleUnderline} />
          <button type="button" class="icon-btn" data-typo-remove="underline" title="Remove underline" aria-label="Remove underline" onclick={removeUnderline}>
            <svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M3.5 8h9" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" /></svg>
          </button>
      </span>
    </div>
    {#if underlinePresent}
      <div class="fx-item" class:is-hidden={underlineHidden} class:inherited={!ownUnderlineOn && !underlineHidden}>
        <FxColor color={uColor || String(eff.color || "#111111")} label="Underline color" {rootVars} onchange={(c) => setUnderline({ color: c })} />
        <div class="typo-metrics">
          <label class="fld" title="Thickness">
            <span>Thk</span>
            <input data-typo-u="thickness" value={uThick === "auto" || uThick === "from-font" ? uThick : lengthField(uThick)} onchange={(e) => {
              const el = e.currentTarget as HTMLInputElement;
              if (weft.h.isCancelling(el)) return;
              const raw = el.value.trim();
              if (!raw || raw === "auto" || raw === "from-font") { setUnderline({ thickness: raw || "auto" }); return; }
              const v = lengthCss(raw);
              if (v == null || v.startsWith("-")) {
                weft.toast(`“${raw}” isn't a valid thickness`, { ms: 2500 });
                el.value = uThick === "auto" || uThick === "from-font" ? uThick : lengthField(uThick);
                return;
              }
              setUnderline({ thickness: v });
            }} />
          </label>
          <label class="fld" title="Offset (Auto or px)">
            <span>Off</span>
            <input data-typo-u="offset" value={uOffset === "auto" ? "auto" : lengthField(uOffset)} onchange={(e) => {
              const el = e.currentTarget as HTMLInputElement;
              if (weft.h.isCancelling(el)) return;
              const raw = el.value.trim();
              if (!raw || raw === "auto") { setUnderline({ offset: "auto" }); return; }
              const v = lengthCss(raw);
              if (v == null) {
                weft.toast(`“${raw}” isn't a valid offset`, { ms: 2500 });
                el.value = uOffset === "auto" ? "auto" : lengthField(uOffset);
                return;
              }
              setUnderline({ offset: v });
            }} />
          </label>
          <label class="fld" title="Underline style">
            <select data-typo-u="style" aria-label="Underline style" value={uStyle} onchange={(e) => setUnderline({ style: (e.currentTarget as HTMLSelectElement).value })}>
              {#each UNDERLINE_STYLES as us (us)}<option value={us}>{us}</option>{/each}
            </select>
          </label>
        </div>
      </div>
    {/if}
  </div>
  {/if}

  {#if strokePresent}
  <div class="typo-sub" data-typo-sub="stroke">
    <div class="sub-h">
      <span>Stroke</span>
      <span class="sub-acts">
          <EyeBtn hidden={strokeHidden} label="text stroke" onclick={toggleStroke} />
          <button type="button" class="icon-btn" data-typo-remove="stroke" title="Remove text stroke" aria-label="Remove text stroke" onclick={removeStroke}>
            <svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M3.5 8h9" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" /></svg>
          </button>
      </span>
    </div>
    {#if strokePresent}
      <div class="fx-item" class:is-hidden={strokeHidden} class:inherited={!ownStrokeOn && !strokeHidden}>
        <FxColor color={strokeColor} label="Stroke color" {rootVars} onchange={(c) => setStroke({ color: c })} />
        <div class="grid2 typo-stroke-grid">
          <label class="fld" title="Stroke width">
            <span>Width</span>
            <input data-typo-s="width" value={lengthField(strokeWidth)} onchange={(e) => {
              const el = e.currentTarget as HTMLInputElement;
              if (weft.h.isCancelling(el)) return;
              const raw = el.value.trim();
              const v = lengthCss(raw);
              if (v == null || v.startsWith("-")) {
                weft.toast(`“${raw}” isn't a valid stroke width`, { ms: 2500 });
                el.value = lengthField(strokeWidth);
                return;
              }
              setStroke({ width: v });
            }} />
          </label>
          <label class="fld" title="Stroke paint position">
            <span>Pos</span>
            <select data-typo-s="position" aria-label="Stroke position" value={strokePaintOrder === "stroke fill" ? "outside" : "center"} onchange={(e) => setStroke({ paintOrder: (e.currentTarget as HTMLSelectElement).value === "outside" ? "stroke fill" : "" })}>
              <option value="outside">Below fill</option>
              <option value="center">Center</option>
            </select>
          </label>
        </div>
      </div>
    {/if}
  </div>
  {/if}

  {#if textShadowPresent}
  <div class="typo-sub" data-typo-sub="text-shadow">
    <div class="sub-h">
      <span>Text shadow</span>
      <span class="sub-acts">
        {#if parsedTextShadows !== null}
          <button type="button" class="icon-btn" data-typo-add="text-shadow" title="Add text shadow" aria-label="Add text shadow" onclick={addTextShadow}>
            <svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M8 3v10M3 8h10" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" /></svg>
          </button>
        {/if}
      </span>
    </div>
    {#if parsedTextShadows === null}
      <div class="grid2"><Fld label="CSS" key="textShadow" value={st.textShadow} placeholder={String(inherited.textShadow || "none")} mono wide /></div>
    {:else}
      {#each mergedTextShadows as { item: ts, hidden }, ti (ti)}
        <div class="fx-item" class:is-hidden={hidden} class:inherited={!ownTextShadow && !hidden} data-typo-shadow={ti}>
          <div class="fx-line">
            <FxColor color={ts.color} label="Text shadow color" {rootVars} onchange={(c) => setTextShadow(ti, { color: c })} />
            <EyeBtn {hidden} label="text shadow" onclick={() => toggleTextShadow(ti)} />
            <button type="button" class="icon-btn" data-typo-remove="text-shadow" title="Remove text shadow" aria-label="Remove text shadow" onclick={() => removeTextShadow(ti)}>
              <svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M3.5 8h9" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" /></svg>
            </button>
          </div>
          <div class="typo-metrics">
            {#each [["X", "x"], ["Y", "y"], ["Blur", "blur"]] as const as [lbl, k] (k)}
              <label class="fld">
                <span>{lbl}</span>
                <input data-typo-ts={k} value={lengthField(ts[k])} onchange={(e) => {
                  const el = e.currentTarget as HTMLInputElement;
                  if (weft.h.isCancelling(el)) return;
                  const raw = el.value.trim();
                  const v = lengthCss(raw);
                  if (v == null || (k === "blur" && v.startsWith("-"))) {
                    weft.toast(`“${raw}” isn't a valid ${lbl.toLowerCase()}`, { ms: 2500 });
                    el.value = lengthField(ts[k]);
                    return;
                  }
                  setTextShadow(ti, { [k]: v });
                }} onkeydown={(e) => stepTextShadowLen(e, ti, k)} />
              </label>
            {/each}
          </div>
        </div>
      {/each}
    {/if}
  </div>
  {/if}

  <!-- Effects this text doesn't have yet, behind one button -->
  {#if missingEffects.length}
    <div class="typo-sub">
      <button type="button" class="fx-more" aria-expanded={pickEffect} aria-controls="text-effects" onclick={() => (pickEffect = !pickEffect)}>
        <svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M8 3v10M3 8h10" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" /></svg>Add effect
      </button>
      <div class="fx-pick" id="text-effects" hidden={!pickEffect}>
        {#each missingEffects as [key, label, add] (key)}
          <button type="button" class="btn" data-typo-add={key} onclick={() => { pickEffect = false; add(); }}>{label}</button>
        {/each}
      </div>
    </div>
  {/if}

  <!-- Expandable text content editor (kept focusable in DOM without duplicating a second Text card) -->
  {#if !node.children.length}
    <div class="typo-content-wrap" class:is-open={contentOpen}>
      {#if contentOpen}
        <div class="sub-h"><span>Content</span><span class="muted">Double-click on canvas</span></div>
      {/if}
      <textarea
        class="code text"
        class:typo-sr-textarea={!contentOpen}
        data-field="text"
        aria-label="Text content"
        tabindex={contentOpen ? undefined : -1}
        value={node.text}
      ></textarea>
    </div>
  {/if}
</Section>

{#if openPop}
  <div
    class="typo-pop"
    bind:this={popEl}
    style="top:{popTop}px;right:{popRight}px"
    role="dialog"
    aria-label={openPop === "fonts" ? "Fonts" : openPop === "styles" ? "Styles and Variable" : openPop === "formatting" ? "Formatting" : "Font features"}
  >
    <!-- Header tabs + close button -->
    <div class="typo-pop-head">
      {#if openPop === "fonts"}
        <div class="typo-tabs">
          <button type="button" class:on={fontTab === "fonts"} onclick={() => { fontTab = "fonts"; fontScrollTop = 0; if (fontScrollEl) fontScrollEl.scrollTop = 0; }}>Fonts</button>
          <button type="button" class:on={fontTab === "favorites"} onclick={() => { fontTab = "favorites"; fontScrollTop = 0; if (fontScrollEl) fontScrollEl.scrollTop = 0; }}>
            Favorites{#if fontsState.favs.length} <span class="typo-tab-n">{fontsState.favs.length}</span>{/if}
          </button>
          <button type="button" class:on={fontTab === "tokens"} onclick={() => { fontTab = "tokens"; fontScrollTop = 0; }}>
            Tokens{#if fontTokens.length} <span class="typo-tab-n">{fontTokens.length}</span>{/if}
          </button>
        </div>
        <label class="icon-btn typo-up-btn" title="Upload font file (.woff2, .woff, .ttf, .otf)">
          <svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M8 10.5v-8M4.5 5.5 8 2l3.5 3.5M3 13.5h10" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" /></svg>
          <input type="file" accept=".woff2,.woff,.ttf,.otf" multiple hidden onchange={handleFontUpload} />
        </label>
      {:else if openPop === "styles"}
        <div class="typo-tabs">
          <button type="button" class:on={styleTab === "styles"} onclick={() => { styleTab = "styles"; }}>Styles</button>
          <button type="button" class:on={styleTab === "variable"} onclick={() => { styleTab = "variable"; previewAxisTag = fontInfo.axes[0]?.tag ?? null; }}>Variable</button>
          <button type="button" class:on={styleTab === "tokens"} onclick={() => { styleTab = "tokens"; }}>
            Tokens{#if weightTokens.length} <span class="typo-tab-n">{weightTokens.length}</span>{/if}
          </button>
        </div>
      {:else if openPop === "formatting"}
        <div class="typo-tabs"><span class="typo-tab-title">Formatting</span></div>
      {:else}
        <div class="typo-tabs"><span class="typo-tab-title">Features</span></div>
      {/if}
      <button type="button" class="icon-btn" title="Close" aria-label="Close" onclick={() => { openPop = null; }}>
        <svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d="M4.5 4.5l7 7M11.5 4.5l-7 7" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" /></svg>
      </button>
    </div>

    <!-- POPOVER 1: FONTS -->
    {#if openPop === "fonts"}
      <div class="typo-search-box">
        <div class="typo-search-fld">
          <svg width="13" height="13" viewBox="0 0 16 16" fill="none" aria-hidden="true"><circle cx="7" cy="7" r="4.5" stroke="currentColor" stroke-width="1.4" /><path d="m10.5 10.5 3 3" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" /></svg>
          <input
            bind:this={searchInputEl}
            value={fontQuery}
            placeholder={fontTab === "favorites" ? "Search favorites" : fontTab === "tokens" ? "Search font tokens" : "Search fonts"}
            oninput={(e) => { fontQuery = (e.currentTarget as HTMLInputElement).value; fontScrollTop = 0; if (fontScrollEl) fontScrollEl.scrollTop = 0; }}
            onkeydown={(e) => {
              if (e.key === "Escape" && fontQuery) {
                e.stopPropagation();
                fontQuery = "";
              }
            }}
          />
          {#if fontQuery}
            <button type="button" class="icon-btn" aria-label="Clear search" onclick={() => { fontQuery = ""; searchInputEl?.focus(); }}>×</button>
          {/if}
        </div>
        {#if fontTab === "fonts"}
          <div class="typo-filter-pills">
            {#each [["all", "All"], ["library", "Project"], ["system", "System"], ["google", "Google"]] as const as [k, lbl] (k)}
              <button type="button" class:on={fontSourceFilter === k} onclick={() => { fontSourceFilter = k; fontScrollTop = 0; if (fontScrollEl) fontScrollEl.scrollTop = 0; }}>{lbl}</button>
            {/each}
          </div>
        {/if}
      </div>

      {#if fontTab === "tokens"}
        {#if filteredFontTokens.length === 0}
          <div class="typo-empty">
            <strong>{fontTokens.length ? "No matching tokens" : "No font tokens yet"}</strong>
            <span>Save the current font ({currentFamily}) as a CSS variable below.</span>
          </div>
        {:else}
          <div class="typo-tok-list">
            {#each filteredFontTokens as tok (tok.name)}
              {@const active = ownFontVarRef?.name === tok.name || effFontVarRef?.name === tok.name}
              <button type="button" class="typo-tok-row" class:on={active} onclick={() => pickFontToken(tok)}>
                <span class="typo-tok-name">{tok.short}</span>
                <span class="typo-tok-preview" style="font-family:{tok.resolved}">{tok.family}</span>
                {#if active}<span class="typo-check" aria-hidden="true">✓</span>{/if}
              </button>
            {/each}
          </div>
        {/if}
        <div class="typo-tok-new">
          <input
            aria-label="New font token name"
            placeholder="New token (e.g. font-display)"
            bind:value={newFontTokenName}
            onkeydown={(e) => { if (e.key === "Enter") { e.preventDefault(); void createFontToken(); } }}
          />
          <button type="button" class="btn subtle" data-typo-new-font-token disabled={savingFontToken} onclick={() => void createFontToken()}>Save</button>
        </div>
      {:else if fontsState.loading && !fontsState.catalog}
        <div class="typo-empty">Loading font catalog…</div>
      {:else if filteredFontRows.length === 0}
        <div class="typo-empty">
          <strong>{fontTab === "favorites" ? "No favorite fonts yet" : "No matches found"}</strong>
          <span>{fontTab === "favorites" ? "Hover any font and click the star to save it here." : "Try another name or upload a font file above."}</span>
        </div>
      {:else}
        <div
          class="typo-font-list"
          bind:this={fontScrollEl}
          style="height:{FONT_VIEW_H}px"
          onscroll={(e) => { fontScrollTop = (e.currentTarget as HTMLDivElement).scrollTop; }}
        >
          <div style="position:relative;height:{virtualWindow.totalH}px">
            {#each virtualWindow.items as item, idx (item.family)}
              {@const top = (virtualWindow.start + idx) * FONT_ROW_H}
              {@const active = item.family.toLowerCase() === currentFamily.toLowerCase() && !effFontVarRef}
              {@const fav = favSet.has(item.family.toLowerCase())}
              <div class="typo-font-row" class:on={active} style="top:{top}px;height:{FONT_ROW_H}px">
                <button type="button" class="typo-font-pick" onclick={() => void pickFontFamily(item)}>
                  <span class="typo-font-sample" style="font-family:'{item.family}', var(--font-sans)">{item.family}</span>
                  {#if active}<span class="typo-check" aria-hidden="true">✓</span>{/if}
                </button>
                <button
                  type="button"
                  class="typo-star"
                  class:on={fav}
                  title={fav ? "Remove favorite" : "Favorite"}
                  aria-label={fav ? `Unfavorite ${item.family}` : `Favorite ${item.family}`}
                  onclick={(e) => { e.stopPropagation(); weft.toggleFavoriteFont(item.family); }}
                >
                  {fav ? "★" : "☆"}
                </button>
              </div>
            {/each}
          </div>
        </div>
      {/if}

    <!-- POPOVER 2: STYLES | VARIABLE | TOKENS -->
    {:else if openPop === "styles"}
      {#if styleTab === "styles"}
        <div class="typo-search-box">
          <div class="typo-search-fld">
            <svg width="13" height="13" viewBox="0 0 16 16" fill="none" aria-hidden="true"><circle cx="7" cy="7" r="4.5" stroke="currentColor" stroke-width="1.4" /><path d="m10.5 10.5 3 3" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" /></svg>
            <input
              bind:this={searchInputEl}
              value={styleQuery}
              placeholder="Search font styles"
              oninput={(e) => { styleQuery = (e.currentTarget as HTMLInputElement).value; }}
            />
          </div>
        </div>
        <div class="typo-style-list">
          {#each styleItems as item, idx (item.code)}
            {#if idx === firstItalicIndex && idx > 0}
              <div class="typo-sep"></div>
            {/if}
            {@const active = item.weight === currentWeightNum && item.italic === currentItalic && !effWeightVarRef}
            <button
              type="button"
              class="typo-style-row"
              class:on={active}
              style="font-family:'{currentFamily}', var(--font-sans);font-weight:{item.weight};font-style:{item.italic ? 'italic' : 'normal'}"
              onclick={() => pickStyle(item)}
            >
              <span>{item.label}</span>
              {#if active}<span class="typo-check">✓</span>{/if}
            </button>
          {/each}
        </div>
      {:else if styleTab === "tokens"}
        <div class="typo-search-box">
          <div class="typo-search-fld">
            <svg width="13" height="13" viewBox="0 0 16 16" fill="none" aria-hidden="true"><circle cx="7" cy="7" r="4.5" stroke="currentColor" stroke-width="1.4" /><path d="m10.5 10.5 3 3" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" /></svg>
            <input
              bind:this={searchInputEl}
              value={styleQuery}
              placeholder="Search weight tokens"
              oninput={(e) => { styleQuery = (e.currentTarget as HTMLInputElement).value; }}
            />
          </div>
        </div>
        {#if filteredWeightTokens.length === 0}
          <div class="typo-empty">
            <strong>{weightTokens.length ? "No matching tokens" : "No weight tokens yet"}</strong>
            <span>Save the current weight ({currentWeightNum}) as a CSS variable below.</span>
          </div>
        {:else}
          <div class="typo-tok-list">
            {#each filteredWeightTokens as tok (tok.name)}
              {@const active = ownWeightVarRef?.name === tok.name || effWeightVarRef?.name === tok.name}
              <button type="button" class="typo-tok-row" class:on={active} onclick={() => pickWeightToken(tok)}>
                <span class="typo-tok-name">{tok.short}</span>
                <span class="typo-tok-preview" style="font-family:'{currentFamily}', var(--font-sans);font-weight:{tok.weightNum}">{weightLabel(tok.weightNum, false)} · {tok.resolved}</span>
                {#if active}<span class="typo-check" aria-hidden="true">✓</span>{/if}
              </button>
            {/each}
          </div>
        {/if}
        <div class="typo-tok-new">
          <input
            aria-label="New weight token name"
            placeholder="New token (e.g. weight-bold)"
            bind:value={newWeightTokenName}
            onkeydown={(e) => { if (e.key === "Enter") { e.preventDefault(); void createWeightToken(); } }}
          />
          <button type="button" class="btn subtle" data-typo-new-weight-token disabled={savingWeightToken} onclick={() => void createWeightToken()}>Save</button>
        </div>
      {:else if fontInfo.axes.length === 0}
        <div class="typo-empty">
          <strong>Not a variable font</strong>
          <span>{currentFamily} has static weights only. Choose another font or switch back to Styles.</span>
        </div>
      {:else}
        {@const axPrev = activeAxis}
        {@const spec = axPrev ? axisPreviewSpec(currentFamily, axPrev.tag) : { text: "R", samples: 3, fontSize: 64 }}
        <div class="typo-preview-card">
          {#if axPrev}
            {@const mid = (axPrev.min + axPrev.max) / 2}
            {@const vals = spec.samples === 2 ? [axPrev.min, axPrev.max] : [axPrev.min, mid, axPrev.max]}
            <div class="typo-var-samples">
              {#each vals as v, vi (vi)}
                <span
                  style="font-family:'{currentFamily}', sans-serif;font-size:{spec.fontSize}px;font-weight:{axPrev.tag === 'wght' ? Math.round(v) : currentWeightNum};font-style:{axPrev.tag === 'ital' && v >= 0.5 ? 'italic' : 'normal'};font-variation-settings:'{axPrev.tag}' {Math.round(v * 100) / 100}"
                >{spec.text}</span>
              {/each}
            </div>
            <span class="typo-preview-cap">{axisLabel(axPrev)}</span>
          {:else}
            <span class="typo-preview-idle">Hover axes to preview</span>
          {/if}
        </div>
        <div class="typo-axes-list">
          {#each fontInfo.axes as ax (ax.tag)}
            {@const val = axisValue(ax)}
            {@const stp = axisStep(ax)}
            <div class="typo-axis-row" role="group" aria-label={axisLabel(ax)} onmouseenter={() => { previewAxisTag = ax.tag; }}>
              <div class="typo-axis-top">
                <label for="typo-ax-{ax.tag}">{axisLabel(ax)}</label>
              </div>
              <div class="typo-axis-ctrl">
                <div class="typo-slider">
                  {#if ax.tag === "wght" && ax.max > ax.min}
                    <div class="typo-slider-ticks" aria-hidden="true">
                      {#each [100, 200, 300, 400, 500, 600, 700, 800, 900] as tick (tick)}
                        {#if tick >= ax.min && tick <= ax.max}
                          <span style="left:{((tick - ax.min) / (ax.max - ax.min)) * 100}%"></span>
                        {/if}
                      {/each}
                    </div>
                  {/if}
                  <input
                    type="range"
                    min={ax.min}
                    max={ax.max}
                    step={stp}
                    value={val}
                    aria-label="{axisLabel(ax)} slider"
                    oninput={(e) => setAxisCoord(ax, Number((e.currentTarget as HTMLInputElement).value))}
                    onfocus={() => { previewAxisTag = ax.tag; }}
                  />
                </div>
                <input
                  id="typo-ax-{ax.tag}"
                  type="number"
                  class="typo-axis-num"
                  min={ax.min}
                  max={ax.max}
                  step={stp}
                  value={ax.tag === "opsz" && autoOpsz ? "" : Math.round(val * 100) / 100}
                  placeholder={ax.tag === "opsz" && autoOpsz ? String(Math.round(val)) : String(ax.default)}
                  onfocus={() => { previewAxisTag = ax.tag; }}
                  onchange={(e) => {
                    const raw = (e.currentTarget as HTMLInputElement).value.trim();
                    if (ax.tag === "opsz" && raw === "") {
                      setAutoOpsz(true);
                      return;
                    }
                    const n = Number(raw);
                    if (Number.isFinite(n)) setAxisCoord(ax, n);
                  }}
                />
              </div>
              {#if ax.tag === "opsz"}
                <label class="check typo-opsz-check">
                  <input type="checkbox" checked={autoOpsz} onchange={(e) => setAutoOpsz((e.currentTarget as HTMLInputElement).checked)} />
                  Automatic optical sizing
                </label>
              {/if}
            </div>
          {/each}
        </div>
      {/if}

    <!-- POPOVER 3: FORMATTING -->
    {:else if openPop === "formatting"}
      <div class="typo-preview-card fmt">
        {#if !fmtPreview}
          <p class="typo-preview-idle">Lorem ipsum</p>
        {:else if fmtPreview[0] === "WebkitLineClamp"}
          <p
            class="typo-fmt-sample"
            style={fmtPreview[1] !== "0" ? "display:-webkit-box;-webkit-box-orient:vertical;-webkit-line-clamp:1;overflow:hidden;text-overflow:ellipsis;width:190px" : ""}
          >Perfect typography<br />is certainly the most<br />elusive of all arts.</p>
        {:else if fmtPreview[0] === "textWrap"}
          <p class="typo-fmt-sample" style="width:185px;text-wrap:{fmtPreview[1]};white-space:{fmtPreview[1] === 'nowrap' ? 'nowrap' : 'normal'};overflow:hidden">The quick brown fox jumps over the lazy dog.</p>
        {:else if fmtPreview[0] === "wordBreak"}
          <p class="typo-fmt-sample" lang="ko" style="width:96px;word-break:{fmtPreview[1]}">완벽한 타이포그래피</p>
        {:else if fmtPreview[0] === "textAlign" && fmtPreview[1] === "justify"}
          <p class="typo-fmt-sample" style="width:170px;text-align:justify">
            <span style="display:flex;justify-content:space-between"><span>Perfect</span><span>typography</span></span>
            is certainly the most<br />elusive of all arts.
          </p>
        {:else}
          <p class="typo-fmt-sample" style="{fmtPreview[0] === 'textAlign' ? 'text-align' : 'text-transform'}:{fmtPreview[1]};width:185px">
            Perfect typography<br />is certainly the most<br />elusive of all arts.
          </p>
        {/if}
        {#if fmtCaption}<span class="typo-preview-cap">{fmtCaption}</span>{/if}
      </div>

      <div class="typo-fmt-rows">
        <div class="typo-fmt-row">
          <span>Alignment</span>
          <div class="seg" role="group" aria-label="Alignment" onmouseleave={() => { fmtPreview = null; }}>
            {#each [
              ["left", "M2.5 4h11M2.5 8h7M2.5 12h9.5", "Align left"],
              ["center", "M2.5 4h11M4.5 8h7M3.5 12h9", "Align center"],
              ["right", "M2.5 4h11M6.5 8h7M4 12h9.5", "Align right"],
              ["justify", "M2.5 4h11M2.5 8h11M2.5 12h11", "Align justify"],
            ] as const as [val, path, lbl] (val)}
              <button
                type="button"
                class:on={hAlign === val}
                title={lbl}
                aria-label={lbl}
                onmouseenter={() => { fmtPreview = ["textAlign", val]; }}
                onclick={() => commitStyles({ textAlign: val === "left" && (!inherited.textAlign || inherited.textAlign === "left") ? null : val })}
              >
                <svg width="12" height="12" viewBox="0 0 16 16" fill="none" aria-hidden="true"><path d={path} stroke="currentColor" stroke-width="1.4" stroke-linecap="round" /></svg>
              </button>
            {/each}
          </div>
        </div>

        <div class="typo-fmt-row">
          <span>Case</span>
          <div class="seg" role="group" aria-label="Case" onmouseleave={() => { fmtPreview = null; }}>
            {#each [
              ["none", "／", "Normal case"],
              ["uppercase", "AA", "Uppercase"],
              ["lowercase", "aa", "Lowercase"],
              ["capitalize", "Aa", "Capitalize"],
            ] as const as [val, lbl, ttl] (val)}
              <button
                type="button"
                class:on={caseMode === val}
                title={ttl}
                aria-label={ttl}
                onmouseenter={() => { fmtPreview = ["textTransform", val]; }}
                onclick={() => commitStyles({ textTransform: val === "none" && (!inherited.textTransform || inherited.textTransform === "none") ? null : val })}
              >{lbl}</button>
            {/each}
          </div>
        </div>

        <div class="typo-fmt-row">
          <span>Wrap</span>
          <select
            aria-label="Text wrap"
            class="typo-fmt-sel"
            value={wrapMode}
            onmouseenter={() => { fmtPreview = ["textWrap", wrapMode === "normal" ? "wrap" : wrapMode]; }}
            onmouseleave={() => { fmtPreview = null; }}
            onchange={(e) => {
              const mode = (e.currentTarget as HTMLSelectElement).value as WrapMode;
              fmtPreview = ["textWrap", mode === "normal" ? "wrap" : mode];
              commitStyles(wrapStyles(mode, inherited));
            }}
          >
            <option value="normal">Normal</option>
            <option value="nowrap">None</option>
            <option value="pretty">Pretty</option>
            <option value="balance">Balance</option>
          </select>
        </div>

        <div class="typo-fmt-row">
          <span>Keep words</span>
          <div class="seg typo-seg-2" role="group" aria-label="Keep words" onmouseleave={() => { fmtPreview = null; }}>
            <button
              type="button"
              class:on={!keepWordsOn}
              onmouseenter={() => { fmtPreview = ["wordBreak", "normal"]; }}
              onclick={() => commitStyles({ wordBreak: inherited.wordBreak === "keep-all" ? "normal" : null })}
            >Off</button>
            <button
              type="button"
              class:on={keepWordsOn}
              onmouseenter={() => { fmtPreview = ["wordBreak", "keep-all"]; }}
              onclick={() => commitStyles({ wordBreak: "keep-all" })}
            >On</button>
          </div>
        </div>

        <div class="typo-fmt-row">
          <span>Truncation</span>
          <div class="seg typo-seg-2" role="group" aria-label="Truncation" onmouseleave={() => { fmtPreview = null; }}>
            <button
              type="button"
              class:on={clampLines === null}
              onmouseenter={() => { fmtPreview = ["WebkitLineClamp", "0"]; }}
              onclick={() => commitStyles(truncationStyles(null, inherited))}
            >Off</button>
            <button
              type="button"
              class:on={clampLines !== null}
              onmouseenter={() => { fmtPreview = ["WebkitLineClamp", "1"]; }}
              onclick={() => commitStyles(truncationStyles(clampLines ?? 1, inherited))}
            >On</button>
          </div>
        </div>

        {#if clampLines !== null}
          <div class="typo-fmt-row">
            <label for="typo-max-lines">Max lines</label>
            <input
              id="typo-max-lines"
              type="number"
              min="1"
              step="1"
              class="typo-axis-num"
              value={clampLines}
              onmouseenter={() => { fmtPreview = ["WebkitLineClamp", "1"]; }}
              onmouseleave={() => { fmtPreview = null; }}
              onchange={(e) => {
                const n = Math.max(1, Math.round(Number((e.currentTarget as HTMLInputElement).value) || 1));
                commitStyles(truncationStyles(n, inherited));
              }}
            />
          </div>
        {/if}
      </div>

    <!-- POPOVER 4: OPENTYPE FEATURES -->
    {:else if openPop === "features"}
      {#if fontInfo.hasGoogleFeaturesNote}
        <div class="typo-empty">
          <strong>Install {currentFamily} locally</strong>
          <span>Google Fonts strips OpenType feature tables from CSS2 subsets. Upload the font file (.ttf/.otf/.woff2) or install it locally on your OS to access OpenType features.</span>
        </div>
      {:else if groupedFeatures.length === 0}
        <div class="typo-empty">
          <strong>No font features available</strong>
          <span>{currentFamily} does not expose optional OpenType GSUB/GPOS features.</span>
        </div>
      {:else}
        <div class="typo-preview-card">
          {#if featPreview}
            <p
              class="typo-feat-sample"
              style="font-family:'{currentFamily}', var(--font-sans);font-feature-settings:'{featPreview.tag}' {featPreview.on ? 1 : 0}"
            >{featureSampleText(featPreview.tag)}</p>
            <span class="typo-preview-cap">{featPreview.feature.name || featPreview.tag} ({featPreview.tag}) · {featPreview.on ? "On" : "Off"}</span>
          {:else}
            <p class="typo-preview-idle">Lorem ipsum</p>
          {/if}
        </div>

        <div class="typo-feat-list">
          {#each groupedFeatures as grp (grp.name)}
            <div class="typo-feat-grp">
              <div class="typo-feat-hdr">{grp.name}</div>
              {#each grp.items as feat (feat.tag)}
                {@const enabled = isFeatureOn(feat.tag)}
                <div class="typo-feat-row">
                  <span class="typo-feat-nm" title="{feat.name || feat.tag} ({feat.tag})">{feat.name || feat.tag}</span>
                  <div class="seg typo-seg-2" role="group" aria-label={feat.name || feat.tag} onmouseleave={() => { featPreview = null; }}>
                    <button
                      type="button"
                      class:on={!enabled}
                      onmouseenter={() => { featPreview = { tag: feat.tag, feature: feat, on: false }; }}
                      onfocus={() => { featPreview = { tag: feat.tag, feature: feat, on: false }; }}
                      onclick={() => setFeatureToggle(feat.tag, false)}
                    >Off</button>
                    <button
                      type="button"
                      class:on={enabled}
                      onmouseenter={() => { featPreview = { tag: feat.tag, feature: feat, on: true }; }}
                      onfocus={() => { featPreview = { tag: feat.tag, feature: feat, on: true }; }}
                      onclick={() => setFeatureToggle(feat.tag, true)}
                    >On</button>
                  </div>
                </div>
              {/each}
            </div>
          {/each}
        </div>
      {/if}
    {/if}
  </div>
{/if}
