/** The codicon of a file, by its name. It is the same one wherever the file is named. */
export const fileIcon = (path: string) =>
  /\.weft$/i.test(path) ? "symbol-color" : /\.(mp4|m4v|webm|mov)$/i.test(path) ? "play" : /\.(png|jpe?g|gif|svg|webp|ico|avif)$/i.test(path) ? "file-media" : /\.(md|txt)$/i.test(path) ? "file" : "file-code";

const layers: Record<string, string> = { Text: "symbol-key", Heading: "symbol-key", Link: "link", Image: "file-media", Icon: "star-empty", Button: "inspect", List: "list-unordered", Field: "symbol-field", Form: "checklist" };
/** The codicon of an element of a page, the same in Layers and in the Design pane. */
export const layerIcon = (l: { label: string; from: { name?: string } }) => (l.from.name ? "symbol-class" : (layers[l.label] ?? "symbol-namespace"));

/** Esc in a field puts back what was there, and nothing is saved. */
export const orBack = (was: string) => (e: KeyboardEvent & { currentTarget: HTMLInputElement }) => {
  if (e.key !== "Escape" || e.isComposing) return;
  e.stopPropagation(); // not for what lies around the field
  e.currentTarget.value = was;
  e.currentTarget.blur();
};

const stops = ["button:not(:disabled)", "input:not(:disabled)", "select:not(:disabled)", "textarea:not(:disabled)", "a[href]", "[tabindex='0']"].map((s) => `${s}:not([tabindex='-1'])`).join();
let latest = 0; // key
/** What a key does can take away what has the keyboard. Then what stood before it gets it, and not nothing. */
export function keepFocus() {
  const me = ++latest;
  const was = document.activeElement;
  if (!was || was === document.body || was.closest("dialog, .monaco-editor, .term, [role=tree]")) return; // these do it themselves
  const inWorld = !!was.closest(".world"); // else not to a page on the canvas: the canvas would glide there
  // Not a small button: that often closes or removes, and the same key again would do it to the next one.
  const others = (n: Element) => [...n.querySelectorAll<HTMLElement>(stops)].filter((e) => e !== was && !e.matches(".icon") && !e.closest("[inert]") && (inWorld || !e.closest(".world")));
  const around: { node: Element; before: number }[] = [];
  for (let n = was.parentElement; n && n !== document.body; n = n.parentElement) around.push({ node: n, before: others(n).filter((e) => e.compareDocumentPosition(was) & Node.DOCUMENT_POSITION_FOLLOWING).length });
  /** Whether it can still happen. */
  const look = () => {
    if (document.activeElement !== document.body) return document.activeElement === was;
    if (was.isConnected) return was.matches(":disabled"); // else it gave the keyboard away itself
    if (document.querySelector("dialog[open]")) return false;
    for (const { node, before } of around) {
      const list = node.isConnected ? others(node).filter((e) => e.checkVisibility()) : [];
      if (list.length) return void list[Math.min(Math.max(before - 1, 0), list.length - 1)].focus();
    }
  };
  // It can take a moment: the core answers first.
  let going = true;
  for (const ms of [30, 120, 400, 1200]) setTimeout(() => { going &&= me === latest && !!look(); }, ms);
}

/** Puts the keyboard into a field that a click brought. autofocus leaves it on the button that was clicked. */
export const focused = (node: HTMLElement) => node.focus();
