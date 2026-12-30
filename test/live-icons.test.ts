import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";
import { join } from "node:path";
import { test } from "node:test";

const ROOT = join(import.meta.dirname, "..");
const UI_SRC = join(ROOT, "ui", "src");
const ICONS_CSS = join(UI_SRC, "live", "icons.css");
const SKIP = new Set(["modifier-spin", "spin"]);

function parseIconsCss() {
  const css = readFileSync(ICONS_CSS, "utf8");
  const before = new Set<string>();
  const masked = new Set<string>();
  for (const m of css.matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
    const selectors = m[1];
    const body = m[2];
    if (body.includes("mask: var(--icon)")) {
      for (const s of selectors.matchAll(/\.codicon-([a-z0-9-]+)::before\b/g)) before.add(s[1]);
    }
    if (body.includes("--icon:")) {
      for (const s of selectors.matchAll(/\.codicon-([a-z0-9-]+)\b/g)) masked.add(s[1]);
    }
  }
  return { before, masked };
}

function walkSourceFiles(dir: string, out: string[] = []): string[] {
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    const full = join(dir, entry.name);
    if (entry.isDirectory()) walkSourceFiles(full, out);
    else if (/\.(svelte|ts|js)$/.test(entry.name)) out.push(full);
  }
  return out;
}

function objectValues(source: string, constName: string): string[] {
  const m = source.match(new RegExp(`const\\s+${constName}\\s*(?::[^=]+)?=\\s*\\{([^}]*)\\}`));
  if (!m) return [];
  return [...m[1].matchAll(/:\s*["']([a-z0-9-]+)["']/g)].map((x) => x[1]);
}

function assertDefined(icons: Iterable<string>, where: string, before: Set<string>, masked: Set<string>) {
  const missing: string[] = [];
  for (const name of icons) {
    if (SKIP.has(name)) continue;
    if (!before.has(name) || !masked.has(name)) missing.push(name);
  }
  assert.deepEqual(missing, [], `${where} references missing icon(s) in ui/src/live/icons.css: ${missing.join(", ")}`);
}

test("icons.css keeps ::before and --icon mask definitions in sync", () => {
  const { before, masked } = parseIconsCss();
  assert.ok(masked.size > 0, "expected icon definitions in icons.css");
  assert.deepEqual([...before].filter((x) => !masked.has(x)), [], "icons with ::before but no --icon mask");
  assert.deepEqual([...masked].filter((x) => !before.has(x)), [], "icons with --icon mask but no ::before");
});

test("every static codicon-* class in ui/src exists in icons.css", () => {
  const { before, masked } = parseIconsCss();
  const missing: string[] = [];
  for (const file of walkSourceFiles(UI_SRC)) {
    const src = readFileSync(file, "utf8");
    const rel = file.slice(ROOT.length + 1);
    for (const m of src.matchAll(/\bcodicon-([a-z0-9-]+)(?![a-z0-9-]*\{)/g)) {
      const name = m[1];
      if (SKIP.has(name)) continue;
      if (!before.has(name) || !masked.has(name)) missing.push(`${name} (${rel})`);
    }
  }
  assert.deepEqual(missing, [], `static codicon class(es) missing from icons.css: ${missing.join(", ")}`);
});

test("dynamic icon maps in ToolCard, SettingsTab, SearchView, ExportForm, Live, and icons.ts exist in icons.css", () => {
  const { before, masked } = parseIconsCss();

  const toolCard = readFileSync(join(UI_SRC, "live", "ToolCard.svelte"), "utf8");
  assertDefined([...objectValues(toolCard, "icons"), ...objectValues(toolCard, "own"), "layout", "tools"], "ToolCard.svelte", before, masked);

  const ternaryIcons = (src: string) =>
    [...src.matchAll(/codicon-\{[^}]*\?\s*["']([a-z0-9-]+)["']\s*:\s*["']([a-z0-9-]+)["']\s*\}/g)].flatMap((m) => [m[1], m[2]]);

  const settingsTab = readFileSync(join(UI_SRC, "live", "SettingsTab.svelte"), "utf8");
  const partsMatch = settingsTab.match(/const\s+parts\s*=\s*\$derived[\s\S]*?\n\s*[^\n]*\]\);/);
  assert.ok(partsMatch, "could not find parts icon list in SettingsTab.svelte");
  const settingsIcons = [...partsMatch[0].matchAll(/,\s*["']([a-z0-9-]+)["']\s*\]/g)].map((m) => m[1]);
  assert.ok(settingsIcons.length > 0, "expected SettingsTab parts icons");
  assertDefined(settingsIcons, "SettingsTab.svelte parts", before, masked);
  const settingsTernary = ternaryIcons(settingsTab);
  assert.ok(settingsTernary.length > 0, "expected SettingsTab ternary icons");
  assertDefined(settingsTernary, "SettingsTab.svelte ternary icons", before, masked);

  const remoteSettings = readFileSync(join(UI_SRC, "live", "RemoteSettings.svelte"), "utf8");
  const remoteTernary = ternaryIcons(remoteSettings);
  assert.ok(remoteTernary.length > 0, "expected RemoteSettings ternary icons");
  assertDefined(remoteTernary, "RemoteSettings.svelte ternary icons", before, masked);

  const searchView = readFileSync(join(UI_SRC, "live", "SearchView.svelte"), "utf8");
  const waysMatch = searchView.match(/const\s+ways\s*=\s*\[([\s\S]*?)\]\s*as const/);
  assert.ok(waysMatch, "could not find ways icon list in SearchView.svelte");
  const searchIcons = [...waysMatch[1].matchAll(/\[\s*["'][^"']+["']\s*,\s*["']([a-z0-9-]+)["']/g)].map((m) => m[1]);
  assert.ok(searchIcons.length > 0, "expected SearchView ways icons");
  assertDefined(searchIcons, "SearchView.svelte ways", before, masked);

  const exportForm = readFileSync(join(UI_SRC, "live", "ExportForm.svelte"), "utf8");
  const kindsMatch = exportForm.match(/const\s+kinds\s*=\s*\[([\s\S]*?)\]\s*as const/);
  assert.ok(kindsMatch, "could not find kinds icon list in ExportForm.svelte");
  const exportIcons = [...kindsMatch[1].matchAll(/,\s*["']([a-z0-9-]+)["']\s*\]/g)].map((m) => m[1]);
  assert.ok(exportIcons.length > 0, "expected ExportForm kinds icons");
  assertDefined(exportIcons, "ExportForm.svelte kinds", before, masked);

  const live = readFileSync(join(UI_SRC, "live", "Live.svelte"), "utf8");
  const noticeIcons = [...live.matchAll(/list\.push\(\{[^}]*\bicon:\s*["']([a-z0-9-]+)["']/g)].map((m) => m[1]);
  assert.ok(noticeIcons.length > 0, "expected Live.svelte notice icons");
  assertDefined(noticeIcons, "Live.svelte notices", before, masked);

  const paletteIcons = [...live.matchAll(/\bcan\([^,\n]+,\s*(?:`[^`]*`|"[^"]*"),\s*["']([a-z0-9-]+)["']/g)].map((m) => m[1]);
  assert.ok(paletteIcons.length > 0, "expected Live.svelte can() palette icons");
  assertDefined(paletteIcons, "Live.svelte can() palette", before, masked);

  const viewList = live.match(/for \(const \[to, icon\] of (\[[\s\S]*?\]) as/);
  assert.ok(viewList, "could not find view icon list in Live.svelte");
  const viewIcons = [...viewList[1].matchAll(/,\s*["']([a-z0-9-]+)["']\]/g)].map((m) => m[1]);
  assert.ok(viewIcons.length > 0, "expected Live.svelte view icons");
  assertDefined(viewIcons, "Live.svelte views", before, masked);

  const canvasLine = live.match(/<OpenTabs[^>]*canvas=\{([\s\S]*?)\}\s+others=/);
  assert.ok(canvasLine, "could not find canvas tab icons in Live.svelte");
  const canvasIcons = [...canvasLine[1].matchAll(/icon:\s*[^,}]+/g)].flatMap((m) => [...m[0].matchAll(/["']([a-z0-9-]+)["']/g)].map((x) => x[1]));
  assert.ok(canvasIcons.length > 0, "expected Live.svelte canvas tab icons");
  assertDefined(canvasIcons, "Live.svelte canvas tab", before, masked);

  const iconsTs = readFileSync(join(UI_SRC, "live", "icons.ts"), "utf8");
  assertDefined(objectValues(iconsTs, "layers"), "icons.ts layers", before, masked);
  assertDefined(["symbol-color", "file-media", "file", "file-code", "symbol-class", "symbol-namespace"], "icons.ts fileIcon/layerIcon", before, masked);
});
