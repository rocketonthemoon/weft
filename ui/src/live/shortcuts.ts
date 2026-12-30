// The keys that weft listens to, for the list in the settings. test/live-shortcuts.test.ts holds them against the menus.

/** Each way to press it, as its keys. "Mod" is Ctrl, and Command on a Mac. One key after the other is a way with "then". */
export interface Shortcut { name: string; keys: string[] }

export const shortcuts: { name: string; list: Shortcut[] }[] = [
  { name: "Files", list: [
    { name: "Open a folder", keys: ["Mod O"] },
    { name: "Go to a file", keys: ["Mod P"] },
    { name: "Search in files and pages", keys: ["Mod Shift F"] },
    { name: "Save", keys: ["Mod S"] },
    { name: "Save all", keys: ["Mod Shift S"] },
    { name: "Close the file", keys: ["Mod W"] },
    { name: "Rename a file", keys: ["F2"] },
    { name: "What can be done with a file", keys: ["Shift F10"] },
    { name: "Next change in the review", keys: ["F7"] },
    { name: "Change before it", keys: ["Shift F7"] },
  ] },
  { name: "Code editor", list: [
    { name: "Add next occurrence to selection", keys: ["Mod D"] },
    { name: "Select all occurrences", keys: ["Mod Shift L"] },
    { name: "Add cursor at click", keys: ["Alt Click"] },
    { name: "Add cursor above or below", keys: ["Mod Alt Up", "Mod Alt Down"] },
    { name: "Jump to line", keys: ["Ctrl G"] },
    { name: "Toggle line comment", keys: ["Mod /"] },
    { name: "Move line up or down", keys: ["Alt Up", "Alt Down"] },
    { name: "Copy line up or down", keys: ["Shift Alt Up", "Shift Alt Down"] },
    { name: "Toggle word wrap", keys: ["Alt Z"] },
    { name: "Find in file", keys: ["Mod F"] },
    { name: "Trim trailing whitespace", keys: ["Mod K then Mod X"] },
    { name: "Editor command palette", keys: ["F1"] },
  ] },
  { name: "Window", list: [
    { name: "All commands", keys: ["Mod K", "Mod Shift P"] },
    { name: "Left pane", keys: ["Mod B"] },
    { name: "Bottom pane", keys: ["Mod J"] },
    { name: "Right pane", keys: ["Mod Alt B"] },
    { name: "Next part of the window", keys: ["F6"] },
    { name: "Part before it", keys: ["Shift F6"] },
    { name: "Larger text", keys: ["Mod =", "Mod +"] },
    { name: "Smaller text", keys: ["Mod -"] },
    { name: "Usual text size", keys: ["Mod 0"] },
    { name: "New terminal", keys: ["Ctrl Shift `"] },
    { name: "Settings", keys: ["Mod ,"] },
    { name: "Keyboard shortcuts", keys: ["Mod K then Mod S"] },
    { name: "Close the window", keys: ["Mod Shift W"] },
  ] },
  { name: "Agent", list: [
    { name: "Write to the agent", keys: ["Mod Shift J"] },
    { name: "Send", keys: ["Enter"] },
    { name: "New line", keys: ["Shift Enter"] },
    { name: "Stop", keys: ["Esc"] },
    { name: "Details of the agent's work", keys: ["Mod Shift O"] },
    { name: "Allow, or stop the agent and send now", keys: ["Mod Enter"] },
    { name: "Reject", keys: ["Mod Backspace"] },
  ] },
  { name: "Pages on the canvas", list: [
    { name: "Use the app", keys: ["V"] },
    { name: "Choose an element", keys: ["S"] },
    { name: "Move the canvas", keys: ["H"] },
    { name: "Comment on a page", keys: ["C", "Mod Shift M"] },
    { name: "Show your agent an area: hold, and drag", keys: ["Alt"] },
    { name: "Change the words of an element", keys: ["F2"] },
    { name: "Show this page", keys: ["Shift 2"] },
    { name: "Show all pages", keys: ["Shift 1"] },
    { name: "Undo", keys: ["Mod Z"] },
    { name: "Redo", keys: ["Mod Shift Z"] },
    { name: "Export", keys: ["Mod Shift E"] },
  ] },
  { name: "Designs", list: [
    { name: "Choose", keys: ["V"] },
    { name: "Move the canvas", keys: ["H"] },
    { name: "Artboard, or a frame inside one", keys: ["F"] },
    { name: "Rectangle", keys: ["R"] },
    { name: "Ellipse", keys: ["O"] },
    { name: "Text", keys: ["T"] },
    { name: "Make a copy", keys: ["Mod D"] },
    { name: "Choose all", keys: ["Mod A"] },
    { name: "One forward", keys: ["]"] },
    { name: "One back", keys: ["["] },
    { name: "To the front", keys: ["Shift ]"] },
    { name: "To the back", keys: ["Shift ["] },
    { name: "Show what is chosen", keys: ["Shift 2"] },
    { name: "Show all artboards", keys: ["Shift 1"] },
    { name: "Delete", keys: ["Delete"] },
  ] },
];

const onMac: Record<string, string> = { Mod: "⌘", Ctrl: "⌃", Shift: "⇧", Alt: "⌥", Backspace: "⌫", Enter: "↩" };
/** A key as it stands on the keyboard of this system. */
export const key = (k: string, mac: boolean) => (mac ? onMac[k] : k === "Mod" ? "Ctrl" : undefined) ?? k;

/** All that a person may look for: "Ctrl+P", "ctrl p", "go to". */
export const sought = (s: Shortcut, mac: boolean) => [s.name, ...s.keys.flatMap((way) => {
  const all = way.split(" ").map((k) => key(k, mac));
  return [all.join("+").replaceAll("+then+", " "), way.replaceAll("Mod", mac ? "Command Cmd" : "Ctrl")];
})].join(" ");

/** Hears Ctrl+K and then Ctrl+S. It takes nothing from the first: that opens the list of commands, and in the code editor other keys can follow it. */
export function twoKeys() {
  let since = -Infinity;
  return (e: { key: string; ctrlKey: boolean; metaKey: boolean; altKey: boolean; shiftKey: boolean }, now: number): boolean => {
    if (["Control", "Meta", "Shift", "Alt"].includes(e.key)) return false; // let go and pressed again in between
    const held = (e.ctrlKey || e.metaKey) && !e.altKey && !e.shiftKey;
    const done = held && e.key.toLowerCase() === "s" && now - since < 5000;
    since = held && e.key.toLowerCase() === "k" ? now : -Infinity;
    return done;
  };
}
