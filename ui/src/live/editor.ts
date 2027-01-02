/// <reference types="vite/client" />
// The code editor. It is large, so this file is loaded only when a file is opened.
import * as monaco from "monaco-editor/editor/editor.api";
import "monaco-editor/features/codicon/register";
import "monaco-editor/features/codeEditor/register";
import "monaco-editor/features/bracketMatching/register";
import "monaco-editor/features/clipboard/register";
import "monaco-editor/features/comment/register";
import "monaco-editor/features/contextmenu/register";
import "monaco-editor/features/cursorUndo/register";
import "monaco-editor/features/dnd/register";
import "monaco-editor/features/dropOrPasteInto/register";
import "monaco-editor/features/find/register";
import "monaco-editor/features/folding/register";
import "monaco-editor/features/fontZoom/register";
import "monaco-editor/features/format/register";
import "monaco-editor/features/gotoLine/register";
import "monaco-editor/features/hover/register";
import "monaco-editor/features/indentation/register";
import "monaco-editor/features/lineSelection/register";
import "monaco-editor/features/linesOperations/register";
import "monaco-editor/features/links/register";
import "monaco-editor/features/longLinesHelper/register";
import "monaco-editor/features/middleScroll/register";
import "monaco-editor/features/multicursor/register";
import "monaco-editor/features/quickCommand/register";
import "monaco-editor/features/readOnlyMessage/register";
import "monaco-editor/features/smartSelect/register";
import "monaco-editor/features/snippet/register";
import "monaco-editor/features/stickyScroll/register";
import "monaco-editor/features/suggest/register";
import "monaco-editor/editor/contrib/suggest/browser/suggestController";
import "monaco-editor/features/toggleTabFocusMode/register";
import "monaco-editor/features/tokenization/register";
import "monaco-editor/features/unicodeHighlighter/register";
import "monaco-editor/features/unusualLineTerminators/register";
import "monaco-editor/features/wordHighlighter/register";
import "monaco-editor/features/wordOperations/register";
import "monaco-editor/features/wordPartOperations/register";
import "monaco-editor/languages/definitions/register.all";
import { fontName, settings, type Trouble, type Values } from "./settings.ts";
import EditorWorker from "monaco-editor/editor/editor.worker?worker";

(self as unknown as { MonacoEnvironment: object }).MonacoEnvironment = { getWorker: () => new EditorWorker() };

for (const [id, extensions] of [["html", [".weft", ".vue", ".svelte", ".astro", ".njk", ".hbs", ".ejs", ".erb", ".tmpl", ".gohtml"]], ["css", [".pcss", ".postcss"]], ["javascript", [".mjs", ".cjs"]], ["typescript", [".mts", ".cts"]], ["ini", [".env", ".toml", ".conf"]]] as const) {
  monaco.languages.register({ id, extensions: [...extensions] });
}
// The languages that come with the editor leave JSON to a service of its own, which weft does not need: this colours it.
monaco.languages.register({ id: "json", extensions: [".json", ".jsonc", ".json5", ".webmanifest", ".map"], filenames: [".babelrc", ".eslintrc", ".prettierrc", "bun.lock"] });
monaco.languages.setLanguageConfiguration("json", { comments: { lineComment: "//", blockComment: ["/*", "*/"] }, brackets: [["{", "}"], ["[", "]"]], autoClosingPairs: [{ open: "{", close: "}" }, { open: "[", close: "]" }, { open: '"', close: '"', notIn: ["string"] }] });
monaco.languages.setMonarchTokensProvider("json", { tokenizer: {
  root: [[/"(?:[^"\\]|\\.)*"(?=\s*:)/, "type"], [/"(?:[^"\\]|\\.)*"/, "string"], [/-?\d+(?:\.\d+)?(?:[eE][-+]?\d+)?/, "number"], [/\b(?:true|false|null)\b/, "constant"], [/\/\/.*$/, "comment"], [/\/\*/, "comment", "@comment"], [/[{}[\]]/, "@brackets"], [/[,:]/, "delimiter"]],
  comment: [[/[^*]+/, "comment"], [/\*\//, "comment", "@pop"], [/\*/, "comment"]],
} });
monaco.editor.defineTheme("weft", {
  base: "vs-dark", inherit: true,
  rules: [
    { token: "", foreground: "dadad8" }, { token: "keyword", foreground: "f1f0ed", fontStyle: "bold" }, { token: "string", foreground: "b7cca0" }, { token: "attribute.value", foreground: "b7cca0" }, { token: "attribute.value.number.css", foreground: "e0be9a" }, { token: "attribute.value.unit.css", foreground: "e0be9a" }, { token: "attribute.value.hex.css", foreground: "e0be9a" },
    { token: "tag", foreground: "a5c6d4" }, { token: "metatag", foreground: "a5c6d4" }, { token: "metatag.html", foreground: "a5c6d4" }, { token: "metatag.content.html", foreground: "a5c6d4" }, { token: "delimiter.html", foreground: "dadad8" }, { token: "delimiter.xml", foreground: "dadad8" }, { token: "type", foreground: "a5c6d4" }, { token: "attribute.name", foreground: "dadad8" }, { token: "delimiter", foreground: "dadad8" },
    { token: "number", foreground: "e0be9a" }, { token: "constant", foreground: "e0be9a" }, { token: "regexp", foreground: "b7cca0" }, { token: "comment", foreground: "969693" }, { token: "variable", foreground: "dadad8" },
  ],
  colors: {
    "editor.background": "#191919", "editorGutter.background": "#191919", "editor.foreground": "#dadad8", "editor.lineHighlightBackground": "#242424", "editor.lineHighlightBorder": "#00000000",
    "editorLineNumber.foreground": "#8f8f8c", "editorLineNumber.activeForeground": "#f1f0ed", "editorCursor.foreground": "#f1f0ed", "editor.selectionBackground": "#505050", "editor.inactiveSelectionBackground": "#3a3a3a",
    "editorBracketMatch.background": "#383838", "editorBracketMatch.border": "#7a7a7a", "editorIndentGuide.background1": "#00000000", "editorIndentGuide.activeBackground1": "#383838",
    "editorBracketHighlight.unexpectedBracket.foreground": "#dadad8", "editorBracketHighlight.foreground1": "#dadad8", "editorBracketHighlight.foreground2": "#dadad8", "editorBracketHighlight.foreground3": "#dadad8", "editorOverviewRuler.border": "#00000000",
    "editorWidget.background": "#2e2e2e", "editorWidget.border": "#131313", "editorSuggestWidget.selectedBackground": "#434343", "input.background": "#0b0b0b", "input.border": "#7a7a7a", "focusBorder": "#f1f0ed", "widget.shadow": "#00000000",
    "list.focusBackground": "#434343", "list.activeSelectionBackground": "#434343", "list.hoverBackground": "#383838", "list.activeSelectionForeground": "#f1f0ed", "list.focusForeground": "#f1f0ed", "list.highlightForeground": "#f1f0ed", "list.focusHighlightForeground": "#f1f0ed", "list.focusOutline": "#00000000",
    "quickInput.background": "#2e2e2e", "quickInputList.focusBackground": "#434343", "quickInputList.focusForeground": "#f1f0ed", "pickerGroup.foreground": "#a6a6a3", "pickerGroup.border": "#505050", "editorSuggestWidget.highlightForeground": "#f1f0ed", "editorSuggestWidget.focusHighlightForeground": "#f1f0ed",
    "editor.findMatchBackground": "#7a7a7a", "editor.findMatchHighlightBackground": "#505050", "editor.findRangeHighlightBackground": "#24242480", "inputOption.activeBackground": "#505050", "inputOption.activeBorder": "#7a7a7a", "inputOption.activeForeground": "#f1f0ed", "menu.background": "#2e2e2e",
    "editorStickyScroll.background": "#191919", "editorStickyScroll.shadow": "#00000000", "scrollbar.shadow": "#00000000", "scrollbarSlider.background": "#50505080", "scrollbarSlider.hoverBackground": "#7a7a7a80", "scrollbarSlider.activeBackground": "#7a7a7a",
  },
});

export type Model = monaco.editor.ITextModel;
export type Editor = monaco.editor.IStandaloneCodeEditor;
export type ViewState = monaco.editor.ICodeEditorViewState | null;

export const makeModel = (path: string, text: string) => monaco.editor.createModel(text, undefined, monaco.Uri.from({ scheme: "weft", path: `/${path}` }));

/** What the person set for the code. */
export const looks = (v: Values) => ({
  fontSize: v["editor.fontSize"], lineHeight: Math.round(v["editor.fontSize"] * 1.6), fontLigatures: v["editor.fontLigatures"], fontFamily: `${fontName(v["editor.fontFamily"])}'JetBrains Mono Variable', Menlo, Monaco, Consolas, 'Courier New', monospace`,
  wordWrap: v["editor.wordWrap"] ? "on" as const : "off" as const, lineNumbers: v["editor.lineNumbers"] ? "on" as const : "off" as const,
  minimap: { enabled: v["editor.minimap"] }, renderWhitespace: v["editor.showSpaces"] ? "all" as const : "selection" as const,
  stickyScroll: { enabled: v["editor.stickyScroll"] }, folding: v["editor.folding"],
  ...(v["editor.tabSize"] > 0 ? { detectIndentation: false, tabSize: v["editor.tabSize"] } : {}),
});

export interface EditorOptions { onWrapToggle?: (wrapped: boolean) => void }

export const makeEditor = (el: HTMLElement, v: Values, opts?: EditorOptions) => {
  const e = monaco.editor.create(el, {
    theme: "weft", model: null, automaticLayout: true, fixedOverflowWidgets: true, scrollBeyondLastLine: false, editContext: false,
    detectIndentation: v["editor.tabSize"] === 0,
    ...looks(v), padding: { top: 8 }, glyphMargin: false, lineNumbersMinChars: 5, lineDecorationsWidth: 34, overviewRulerLanes: 0, hideCursorInOverviewRuler: true, renderLineHighlight: "all", smoothScrolling: !matchMedia("(prefers-reduced-motion: reduce)").matches,
    wordBasedSuggestions: "currentDocument", accessibilitySupport: "auto",
  });
  e.addAction({
    id: "weft.toggleWordWrap",
    label: "Toggle Word Wrap",
    keybindings: [monaco.KeyMod.Alt | monaco.KeyCode.KeyZ],
    run(ed) {
      const next = ed.getOption(monaco.editor.EditorOption.wordWrap) === "off";
      ed.updateOptions({ wordWrap: next ? "on" : "off" });
      opts?.onWrapToggle?.(next);
    },
  });
  return e;
};

export interface CursorInfo { line: number; column: number; selected: number; selections: number }

export function cursorInfo(e: Editor): CursorInfo {
  const pos = e.getPosition();
  const model = e.getModel();
  const sels = e.getSelections() ?? [];
  let selected = 0;
  if (model) {
    for (const s of sels) {
      if (!s.isEmpty()) selected += model.getValueLengthInRange(s);
    }
  }
  return { line: pos?.lineNumber ?? 1, column: pos?.column ?? 1, selected, selections: sels.length };
}

const languageNames: Record<string, string> = {
  plaintext: "Plain Text", javascript: "JavaScript", typescript: "TypeScript", html: "HTML", css: "CSS",
  scss: "SCSS", less: "LESS", json: "JSON", markdown: "Markdown", xml: "XML", yaml: "YAML", sql: "SQL",
  shell: "Shell", python: "Python", rust: "Rust", go: "Go", java: "Java", c: "C", cpp: "C++",
  csharp: "C#", php: "PHP", ruby: "Ruby", swift: "Swift", kotlin: "Kotlin", ini: "INI", dockerfile: "Dockerfile", graphql: "GraphQL",
};

export function languageLabel(m: Model): string {
  const id = m.getLanguageId();
  return languageNames[id] ?? monaco.languages.getLanguages().find((l) => l.id === id)?.aliases?.[0] ?? id;
}

export const eolLabel = (m: Model): "LF" | "CRLF" => (m.getEOL() === "\r\n" ? "CRLF" : "LF");

export function toggleEol(m: Model): "LF" | "CRLF" {
  const next = m.getEOL() === "\r\n" ? monaco.editor.EndOfLineSequence.LF : monaco.editor.EndOfLineSequence.CRLF;
  m.pushEOL(next);
  return eolLabel(m);
}

export function indentLabel(m: Model): string {
  const opts = m.getOptions();
  return opts.insertSpaces ? `Spaces: ${opts.tabSize}` : `Tab Size: ${opts.tabSize}`;
}

export function applyTabSize(m: Model, tabSize: number) {
  if (tabSize > 0) m.updateOptions({ tabSize });
  else m.detectIndentation(true, 4);
}

export function gotoLine(e: Editor) {
  e.focus();
  e.trigger("weft", "editor.action.gotoLine", null);
}

export function toggleWordWrap(e: Editor) {
  e.trigger("weft", "weft.toggleWordWrap", null);
}

/** Puts other lines in the place of some, as one step that can be undone. */
export function replaceLines(m: Model, from: number, to: number, lines: string[]) {
  const last = to >= m.getLineCount();
  const range = last ? new monaco.Range(from, 1, to, m.getLineMaxColumn(to)) : new monaco.Range(from, 1, to + 1, 1);
  m.pushStackElement();
  m.pushEditOperations([], [{ range, text: lines.map((l) => l + m.getEOL()).join("").slice(0, last ? -m.getEOL().length || undefined : undefined) }], () => null);
  m.pushStackElement();
}

/** Puts a row of buttons above a line, in a place of its own. Returns how to take it away. */
export function above(e: Editor, line: number, node: HTMLElement, id: string) {
  let zone = "";
  e.changeViewZones((z) => { zone = z.addZone({ afterLineNumber: line - 1, heightInPx: 26, domNode: document.createElement("div") }); });
  const widget = { getId: () => id, getDomNode: () => node, getPosition: () => ({ position: { lineNumber: line, column: 1 }, preference: [monaco.editor.ContentWidgetPositionPreference.ABOVE] }) };
  e.addContentWidget(widget);
  return () => {
    e.changeViewZones((z) => z.removeZone(zone));
    e.removeContentWidget(widget);
  };
}

/** Takes over the line endings of a text, if another program gave the whole file the other kind. */
monaco.editor.setTheme("weft");

/** Lines of a file as HTML, with the colours of the editor. */
export async function ink(path: string, lines: string[]): Promise<string[] | null> {
  const ext = path.slice(path.lastIndexOf(".")).toLowerCase();
  const language = monaco.languages.getLanguages().find((l) => l.extensions?.includes(ext))?.id;
  if (!language || lines.length > 2000 || lines.some((l) => l.length > 2000)) return null;
  const html = (await monaco.editor.colorize(lines.join("\n"), language, { tabSize: 4 })).split("<br/>");
  return html.length >= lines.length ? html : null;
}

export function endings(m: Model, text: string) {
  const all = text.match(/\r\n?|\n/g);
  if (all?.every((e) => e === all[0]) && all[0] !== "\r" && all[0] !== m.getEOL()) m.pushEOL(all[0] === "\n" ? monaco.editor.EndOfLineSequence.LF : monaco.editor.EndOfLineSequence.CRLF);
}

/** Puts another text into a model as one step that can be undone. Only what differs changes, so the cursor stays. more: the step goes on, until the next pushStackElement. */
export function replace(m: Model, text: string, more = false) {
  const old = m.getValue();
  const now = text.replace(/\r\n?|\n/g, m.getEOL());
  let from = 0;
  while (from < old.length && from < now.length && old[from] === now[from]) from++;
  let end = 0;
  while (end < old.length - from && end < now.length - from && old[old.length - 1 - end] === now[now.length - 1 - end]) end++;
  const a = m.getPositionAt(from);
  const b = m.getPositionAt(old.length - end);
  if (!more) m.pushStackElement();
  m.pushEditOperations([], [{ range: monaco.Range.fromPositions(a, b), text: now.slice(from, now.length - end) }], () => null);
  if (!more) m.pushStackElement();
}

let helping = false;
/** What can stand in settings.json, offered while typing. */
function help() {
  if (helping) return;
  helping = true;
  monaco.languages.registerCompletionItemProvider({ pattern: "**/settings.json", scheme: "weft-settings" }, {
    triggerCharacters: ['"', ":", " "],
    provideCompletionItems(m, at) {
      const before = m.getLineContent(at.lineNumber).slice(0, at.column - 1);
      const after = m.getLineContent(at.lineNumber).slice(at.column - 1);
      const value = /^\s*"([^"]+)"\s*:\s*([^,]*)$/.exec(before);
      const one = settings.find((s) => s.id === value?.[1]);
      if (value) {
        const start = at.column - value[2].length;
        const range = new monaco.Range(at.lineNumber, start, at.lineNumber, at.column + (/^[^,}\s]*/.exec(after)?.[0].length ?? 0));
        const of: [string, string][] = !one ? [] : one.kind === "switch" ? [["true", ""], ["false", ""]] : "of" in one ? one.of.map(([v, name]) => [JSON.stringify(v), name]) : [[JSON.stringify(one.is), "weft's own"]];
        return { suggestions: of.map(([v, name]) => ({ label: name ? { label: v, description: name } : v, insertText: v, filterText: v, range, kind: monaco.languages.CompletionItemKind.Value })) };
      }
      const name = /(^|[{,]\s*|^\s*)("?[\w.]*)$/.exec(before);
      if (!name || before.includes("//")) return { suggestions: [] };
      const range = new monaco.Range(at.lineNumber, at.column - name[2].length, at.lineNumber, at.column + (/^[\w.]*"?/.exec(after)?.[0].length ?? 0));
      const has = m.getValue();
      // The setting before it may have no comma, and needs one now.
      let line = at.lineNumber - 1;
      while (line > 0 && !m.getLineContent(line).replace(/^\s*\/\/.*/, "").trim()) line--;
      const last = line ? /^((?:"(?:[^"\\]|\\.)*"|[^"/])*?)\s*(\/\/.*)?$/.exec(m.getLineContent(line))?.[1] ?? "" : "";
      const comma = /["\w\]}]$/.test(last) && !name[1].includes(",") ? [{ range: new monaco.Range(line, last.length + 1, line, last.length + 1), text: "," }] : [];
      return { suggestions: settings.filter((s) => !has.includes(`"${s.id}"`)).map((s) => ({ label: { label: s.id, description: s.name }, detail: s.about, filterText: `"${s.id}"`, insertText: `"${s.id}": ${JSON.stringify(s.is)},`, range, additionalTextEdits: comma, kind: monaco.languages.CompletionItemKind.Property })) };
    },
  });
}

/** The editor for settings.json, which belongs to no project. */
export function settingsEditor(el: HTMLElement, text: string, v: Values, typed: (text: string) => void) {
  help();
  const uri = monaco.Uri.from({ scheme: "weft-settings", path: "/settings.json" });
  monaco.editor.getModel(uri)?.dispose();
  const m = monaco.editor.createModel(text, "javascript", uri); // its colours fit, with comments too
  const e = makeEditor(el, v);
  e.updateOptions({ ariaLabel: "settings.json" });
  e.setModel(m);
  let own = false;
  m.onDidChangeContent(() => { if (!own) typed(m.getValue()); });
  return {
    /** Another program, or a control, changed the file. */
    text(now: string) { if (now !== m.getValue()) { own = true; replace(m, now); own = false; } },
    looks: (now: Values) => e.updateOptions(looks(now)),
    marks: (l: readonly Trouble[]) => monaco.editor.setModelMarkers(m, "weft", l.map((t) => {
      const a = m.getPositionAt(t.from);
      const b = m.getPositionAt(Math.max(t.to, t.from + 1));
      return { startLineNumber: a.lineNumber, startColumn: a.column, endLineNumber: b.lineNumber, endColumn: b.column, message: t.says, severity: monaco.MarkerSeverity.Error };
    })),
    go(line: number) { e.setPosition({ lineNumber: line, column: 1 }); e.revealLineInCenter(line); e.focus(); },
    close() { e.dispose(); m.dispose(); },
  };
}

/** Puts now in the place of was, which stands at a place of the text. Only what differs changes. */
export function splice(m: Model, at: number, was: string, now: string, more = false) {
  let from = 0;
  while (from < was.length && from < now.length && was[from] === now[from]) from++;
  let end = 0;
  while (end < was.length - from && end < now.length - from && was[was.length - 1 - end] === now[now.length - 1 - end]) end++;
  if (!more) m.pushStackElement();
  m.pushEditOperations([], [{ range: monaco.Range.fromPositions(m.getPositionAt(at + from), m.getPositionAt(at + was.length - end)), text: now.slice(from, now.length - end) }], () => null);
  if (!more) m.pushStackElement();
}

/** Shows a text that nobody can change here. */
export function reader(el: HTMLElement, text: string, v: Values, name: string) {
  const m = monaco.editor.createModel(text, "markdown");
  const e = makeEditor(el, v);
  e.updateOptions({ readOnly: true, readOnlyMessage: { value: "This is only for reading" }, ariaLabel: name, wordWrap: "on" });
  e.setModel(m);
  return {
    /** Who reads the end sees what comes. */
    text(now: string) {
      if (now === m.getValue()) return;
      const atEnd = e.getScrollTop() > 0 && e.getScrollTop() + e.getLayoutInfo().height >= e.getScrollHeight() - 20;
      replace(m, now);
      if (atEnd) e.setScrollTop(e.getScrollHeight());
    },
    looks: (now: Values) => e.updateOptions({ ...looks(now), wordWrap: "on" }),
    close() { e.dispose(); m.dispose(); },
  };
}
