// What can be set, and settings.json: the person's own file, with comments and all. It holds only what differs from weft's own way.
import { applyEdits, findNodeAtLocation, getNodeValue, modify, parseTree, printParseErrorCode, type ParseError } from "jsonc-parser";

export const sections = [["look", "Look"], ["canvas", "Canvas"], ["editor", "Code editor"], ["terminal", "Terminal"], ["web", "Web"], ["files", "Files"], ["notifications", "Notifications"], ["updates", "Updates"]] as const;
type Kind = { kind: "switch"; is: boolean } | { kind: "number"; is: number; min: number; max: number; unit: string } | { kind: "words"; is: string; hint: string } | { kind: "choice"; is: string; of: readonly (readonly [string, string])[] } | { kind: "colour"; is: string; of: readonly (readonly [string, string])[]; least: number };
export type Setting = Kind & { id: string; section: (typeof sections)[number][0]; name: string; about: string };

const all = [
  { id: "look.accentColor", section: "look", name: "Accent colour", about: "For buttons, what is chosen, and where the keys are.", kind: "colour", is: "#f1f0ed", least: 0, of: [["#f1f0ed", "Linen"], ["#0078d4", "Blue"], ["#7c5cd6", "Violet"], ["#b8428c", "Pink"], ["#c2470c", "Orange"], ["#1f7a45", "Green"], ["#5f6b7a", "Grey"]] },
  { id: "look.textSize", section: "look", name: "Text size in all of weft", about: "Of everything in weft, with your pages. Ctrl or ⌘ with + and - does the same.", kind: "number", is: 100, min: 80, max: 200, unit: "%" },
  { id: "canvas.background", section: "canvas", name: "Background", about: "What is around your pages and designs.", kind: "colour", is: "#131313", least: 10, of: [["#131313", "Like the panes"], ["#383838", "Grey"], ["#1f1f1f", "Dark"], ["#0d0d0d", "Black"], ["#1a2230", "Night blue"]] },
  { id: "canvas.wheel", section: "canvas", name: "The mouse wheel", about: "With Ctrl or ⌘ it always zooms.", kind: "choice", is: "move", of: [["move", "Moves the canvas"], ["zoom", "Zooms"]] },
  { id: "editor.fontSize", section: "editor", name: "Text size", about: "", kind: "number", is: 13, min: 8, max: 32, unit: "px" },
  { id: "editor.fontFamily", section: "editor", name: "Font", about: "One that is installed on this computer. Empty is weft's own choice.", kind: "words", is: "", hint: "JetBrains Mono" },
  { id: "editor.wordWrap", section: "editor", name: "Wrap long lines", about: "Otherwise they go on to the right.", kind: "switch", is: false },
  { id: "editor.lineNumbers", section: "editor", name: "Line numbers", about: "", kind: "switch", is: true },
  { id: "editor.minimap", section: "editor", name: "Small map of the file", about: "At the right edge of the code.", kind: "switch", is: false },
  { id: "editor.showSpaces", section: "editor", name: "Show spaces and tabs", about: "", kind: "switch", is: false },
  { id: "editor.stickyScroll", section: "editor", name: "Sticky scroll", about: "Pins the enclosing function or block at the top while scrolling.", kind: "switch", is: false },
  { id: "editor.folding", section: "editor", name: "Code folding", about: "Shows controls in the gutter to collapse blocks.", kind: "switch", is: false },
  { id: "editor.fontLigatures", section: "editor", name: "Font ligatures", about: "For fonts that join symbols such as => or !==.", kind: "switch", is: false },
  { id: "editor.tabSize", section: "editor", name: "Tab size", about: "Spaces per tab (2–8). 0 detects it from the file.", kind: "number", is: 0, min: 0, max: 8, unit: "spaces" },
  { id: "terminal.fontSize", section: "terminal", name: "Text size", about: "", kind: "number", is: 12, min: 8, max: 32, unit: "px" },
  { id: "terminal.fontFamily", section: "terminal", name: "Font", about: "One that is installed on this computer. Empty is weft's own choice.", kind: "words", is: "", hint: "JetBrains Mono" },
  { id: "terminal.cursorBlink", section: "terminal", name: "Blinking cursor", about: "", kind: "switch", is: false },
  { id: "terminal.scrollback", section: "terminal", name: "Lines to keep", about: "How far you can scroll back.", kind: "number", is: 5000, min: 200, max: 50000, unit: "lines" },
  { id: "web.searchWith", section: "web", name: "Search with", about: "The browser searches with DuckDuckGo in a tab, where you can watch. Some sites then ask if you are a person, and the agent waits for your answer.", kind: "choice", is: "exa", of: [["exa", "Exa"], ["browser", "The browser in weft"]] },
  { id: "files.autoSave", section: "files", name: "Save by itself", about: "Until a file is saved, its text is kept in weft, also when you close it or the computer stops. Your app gets it only once it is saved.", kind: "choice", is: "off", of: [["off", "Never"], ["afterDelay", "A moment after you stop typing"], ["onFocusChange", "When you leave the file"], ["onWindowChange", "When you leave weft"]] },
  { id: "files.autoSaveDelay", section: "files", name: "Wait before saving", about: "", kind: "number", is: 1000, min: 100, max: 60000, unit: "ms" },
  { id: "files.confirmDelete", section: "files", name: "Before deleting", about: "Ask before a file or folder is deleted in Files. It can be brought back either way.", kind: "switch", is: true },
  { id: "files.versions", section: "files", name: "Earlier versions of each file", about: "When a project opens, older ones than these are deleted for good. What you save within 10 seconds is one version.", kind: "number", is: 50, min: 1, max: 100000, unit: "versions" },
  { id: "files.includeEnvFiles", section: "files", name: "Include .env files in undo history", about: "Off by default so secrets are not copied into weft's local undo history. Turn on only if you want weft to undo changes to .env files (stored unencrypted on this computer).", kind: "switch", is: false },
  { id: "notifications.enabled", section: "notifications", name: "Notifications of the system", about: "When an agent asks something or is done, or when the app stops. Only while weft is not in front.", kind: "switch", is: true },
  { id: "updates.checkAtStart", section: "updates", name: "Look for a newer version at the start", about: "weft asks GitHub, and says nothing about you or your projects.", kind: "switch", is: true },
] as const satisfies readonly Setting[];
export const settings: readonly Setting[] = all;

type Id = (typeof all)[number]["id"];
type Of<K extends string> = K extends "switch" ? boolean : K extends "number" ? number : string;
export type Values = { [I in Id]: Of<Extract<(typeof all)[number], { id: I }>["kind"]> };
export type Value = boolean | number | string;
export const usual = Object.fromEntries(all.map((s) => [s.id, s.is])) as unknown as Values;

/** How light a colour is, as in the contrast rules for the web. */
function light(hex: string) {
  const [r, g, b] = [1, 3, 5].map((i) => { const c = parseInt(hex.slice(i, i + 2), 16) / 255; return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4; });
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

/** The colour of words on another colour: the one that can be read better. */
export const onColour = (hex: string) => (light(hex) > 0.21 ? "#131313" : "#ffffff");

/** Why a value can't be, or "". */
export function wrong(s: Setting, v: unknown): string {
  switch (s.kind) {
    case "switch": return typeof v === "boolean" ? "" : "is true or false";
    case "number": return typeof v === "number" && Number.isInteger(v) && v >= s.min && v <= s.max ? "" : `is a whole number from ${s.min} to ${s.max}`;
    case "words": return typeof v === "string" && v.length <= 200 && !/[;{}<>\\\n]/.test(v) ? "" : "is the name of a font";
    case "choice": return s.of.some(([id]) => id === v) ? "" : `is ${s.of.map(([id]) => `"${id}"`).join(" or ")}`;
    case "colour":
      if (typeof v !== "string" || !/^#[0-9a-f]{6}$/i.test(v)) return 'is a colour such as "#f1f0ed"';
      return 1.05 / (light(v) + 0.05) >= s.least ? "" : "is too light: the text on it could not be read";
  }
}

export interface Trouble { from: number; to: number; says: string }
const mistakes: Record<string, string> = { CommaExpected: "A comma is missing", ColonExpected: "A colon is missing", CloseBraceExpected: "The closing } is missing", ValueExpected: "A value is missing", PropertyNameExpected: "A name in quotes is missing", EndOfFileExpected: "There is more after the closing }", UnexpectedEndOfString: "A closing quote is missing", InvalidSymbol: "Text has to be in quotes" };

/** Reads the file. values is null if it can't be read as a whole; a single wrong value is weft's own instead. */
export function read(text: string): { values: Values | null; own: Set<string>; troubles: Trouble[] } {
  const errors: ParseError[] = [];
  const own = new Set<string>();
  const from = text.startsWith("\ufeff") ? 1 : 0; // some editors put it at the start
  const body = text.slice(from);
  if (!body.trim()) return { values: { ...usual }, own, troubles: [] };
  const tree = parseTree(body, errors, { allowTrailingComma: true });
  if (errors.length || tree?.type !== "object") {
    const e = errors[0];
    const says = e ? (mistakes[printParseErrorCode(e.error)] ?? "This is not right for JSON") : "The settings have to stand in { }";
    return { values: null, own, troubles: [{ from: (e?.offset ?? 0) + from, to: (e ? e.offset + Math.max(1, e.length) : 1) + from, says }] };
  }
  const values: Record<string, Value> = { ...usual };
  const troubles: Trouble[] = [];
  for (const p of tree.children ?? []) {
    const [key, node] = p.children!;
    const s = settings.find((x) => x.id === key.value);
    if (!s) { troubles.push({ from: key.offset + from, to: key.offset + key.length + from, says: `weft has no setting “${key.value}”` }); continue; }
    const value = getNodeValue(node);
    const no = wrong(s, value);
    if (no) { troubles.push({ from: node.offset + from, to: node.offset + node.length + from, says: `${s.id} ${no}` }); delete values[s.id]; values[s.id] = s.is; own.add(s.id); }
    else { values[s.id] = value; own.add(s.id); }
  }
  return { values: values as Values, own, troubles };
}

/** The file with one setting changed. Everything else in it stays as it is. undefined takes it out: weft's own way. */
export function change(text: string, id: string, value: Value | undefined): string {
  const from = text.startsWith("\ufeff") ? "\ufeff" : "";
  let body = text.slice(from.length);
  if (!body.trim()) body = "{\n}\n";
  const tree = parseTree(body, [], { allowTrailingComma: true });
  const node = tree && findNodeAtLocation(tree, [id])?.parent;
  if (value === undefined) {
    if (!node) return text;
    // On a line of its own, only that line goes. Otherwise the comments between it and the one before would go as well.
    const start = body.lastIndexOf("\n", node.offset - 1) + 1;
    const rest = /^[ \t]*,?[ \t]*(\/\/[^\n]*)?\r?(\n|$)/.exec(body.slice(node.offset + node.length));
    if (rest && !body.slice(start, node.offset).trim()) return from + body.slice(0, start) + body.slice(node.offset + node.length + rest[0].length);
  }
  return from + applyEdits(body, modify(body, [id], value, { formattingOptions: { insertSpaces: true, tabSize: 2, eol: body.includes("\r\n") ? "\r\n" : "\n" } }));
}

export const lineOf = (text: string, at: number) => text.slice(0, at).split("\n").length;

function hintOf(s: Setting): string {
  switch (s.kind) {
    case "switch": return "true | false";
    case "number": return `${s.min}–${s.max}${s.unit ? ` (${s.unit})` : ""}`;
    case "words": return s.about || `e.g. "${s.hint}"`;
    case "choice": return s.of.map(([v]) => `"${v}"`).join(" | ");
    case "colour": return s.of.map(([v]) => `"${v}"`).join(" | ");
  }
}

/** Adds commented-out examples for every setting not already present (active or commented) in settings.json. */
export function withTemplate(text: string): string {
  const from = text.startsWith("\ufeff") ? "\ufeff" : "";
  const body = text.slice(from.length);
  const eol = body.includes("\r\n") ? "\r\n" : "\n";
  const present = (id: string) => body.includes(`"${id}"`);
  const lines: string[] = [];
  for (const [sec, label] of sections) {
    const missing = settings.filter((s) => s.section === sec && !present(s.id));
    if (!missing.length) continue;
    if (lines.length) lines.push("");
    lines.push(`  // ${label}`);
    for (const s of missing) {
      lines.push(`  // "${s.id}": ${JSON.stringify(s.is)}, // ${hintOf(s)}`);
    }
  }
  if (!lines.length) return text;
  const block = lines.join(eol);
  if (!body.trim()) {
    return `${from}// Your settings for weft. Uncomment a line to change it.${eol}{${eol}${block}${eol}}${eol}`;
  }
  const close = body.lastIndexOf("}");
  if (close < 0) return text;
  const before = body.slice(0, close);
  const sep = before.endsWith("\n") || before.endsWith("\r\n") ? "" : eol;
  const lead = before.trim().endsWith("{") ? "" : eol;
  return `${from}${before}${sep}${lead}${block}${eol}${body.slice(close)}`;
}

/** The person's font, to stand before weft's own ones. */
export const fontName = (name: string) => (name.trim() ? name.split(",").map((n) => n.trim().replace(/^["']|["']$/g, "")).filter(Boolean).map((n) => `"${n.replaceAll('"', "")}", `).join("") : "");
