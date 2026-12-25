/// <reference types="vite/client" />
// The code editor. It is large, so this file is loaded only when a file is opened.
import * as monaco from "monaco-editor/editor/editor.api";
import "monaco-editor/features/register.all";
import "monaco-editor/languages/definitions/register.all";
import EditorWorker from "monaco-editor/editor/editor.worker?worker";

(self as unknown as { MonacoEnvironment: object }).MonacoEnvironment = { getWorker: () => new EditorWorker() };

for (const [id, extensions] of [["html", [".weft", ".vue", ".svelte", ".astro", ".njk", ".hbs", ".ejs", ".erb", ".tmpl", ".gohtml"]], ["css", [".pcss", ".postcss"]], ["javascript", [".mjs", ".cjs"]], ["typescript", [".mts", ".cts"]], ["ini", [".env", ".toml", ".conf"]]] as const) {
  monaco.languages.register({ id, extensions: [...extensions] });
}
monaco.editor.defineTheme("weft", {
  base: "vs-dark", inherit: true, rules: [],
  colors: {
    "editor.background": "#1f1f1f", "editorGutter.background": "#1f1f1f", "editor.lineHighlightBorder": "#282828", "editorLineNumber.foreground": "#6e7681", "editorLineNumber.activeForeground": "#cccccc",
    "editorWidget.background": "#202020", "editorWidget.border": "#454545", "input.background": "#313131", "focusBorder": "#0078d4", "editorStickyScroll.background": "#1f1f1f",
  },
});

export type Model = monaco.editor.ITextModel;
export type Editor = monaco.editor.IStandaloneCodeEditor;
export type ViewState = monaco.editor.ICodeEditorViewState | null;

export const makeModel = (path: string, text: string) => monaco.editor.createModel(text, undefined, monaco.Uri.from({ scheme: "weft", path: `/${path}` }));

export const makeEditor = (el: HTMLElement) => monaco.editor.create(el, {
  theme: "weft", model: null, automaticLayout: true, fixedOverflowWidgets: true, minimap: { enabled: false }, scrollBeyondLastLine: false, editContext: false,
  fontFamily: "Menlo, Monaco, Consolas, 'Courier New', monospace", fontSize: 12, lineHeight: 18, padding: { top: 4 }, renderLineHighlight: "all", smoothScrolling: !matchMedia("(prefers-reduced-motion: reduce)").matches,
  wordBasedSuggestions: "currentDocument", accessibilitySupport: "auto",
});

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
