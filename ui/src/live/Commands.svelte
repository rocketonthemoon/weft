<script lang="ts" module>
  /** Something that weft can do now. One that is "more" only shows when somebody looks for it. */
  export interface Command { name: string; icon: string; more?: boolean; run: () => void }
</script>

<script lang="ts">
  // All that weft can do now, with the keys for it.
  import Picker from "./Picker.svelte";
  import { key, shortcuts, sought } from "./shortcuts.ts";

  let { commands, onclose }: { commands: Command[]; onclose: () => void } = $props();
  const mac = /Mac/.test(navigator.platform);
  let text = $state("");
  // What people call it elsewhere. It is searched and not shown.
  const also: Record<string, string> = {
    "Go to a file": "open file find quick", "Search in files and pages": "find grep replace text", "Save": "write", "New thread": "chat agent ask ai conversation",
    "Write to the agent": "chat ask ai message prompt", "Add an agent": "ai model connect", "Back to the canvas": "design pages", "Choose an element": "select inspect pick pointer design",
    "Comment on a page": "ask agent area element screenshot region select mark picture", "Show this page": "fit zoom", "Show all pages": "fit zoom out overview", "Zoom to 100%": "actual size reset",
    "Undo": "take back revert", "Redo": "again", "Export": "png pdf video image download share", "New terminal": "shell console command line", "Review what the agent changed": "diff changes accept reject",
    "Change the branch": "git checkout switch", "Create a pull request": "git github pr merge", "Left pane": "sidebar toggle hide panel", "Bottom pane": "terminal toggle hide panel", "Right pane": "sidebar agent toggle hide panel",
    "Show all artboards": "fit zoom out", "Show Source Control": "git commit push pull changes diff", "Show Run": "start stop restart server app logs", "Show Images": "pictures assets", "Show Files": "explorer tree folder",
    "Open a folder": "project new", "Close the project": "home welcome quit leave", "Settings": "preferences options configure", "Settings: Look": "theme dark light colours colors font size text", "Settings: Code editor": "font tab wrap",
    "Settings: Terminal": "shell font", "Settings: Agents": "model add login sign in", "Settings: What agents can do": "permissions access allow", "Settings: Web": "search exa api key browser cookies duckduckgo internet", "Settings: Files": "history backup version save", "Settings: Updates": "version upgrade about",
    "Settings: Notifications": "sound alerts", "Settings: Remote": "remote phone tailscale pwa pairing devices", "Remote control…": "rc remote phone qr mobile tailscale pair link", "Keyboard shortcuts": "keys keybindings hotkeys help",
  };
  const keys = new Map(shortcuts.flatMap((g) => g.list).map((s) => [s.name, s] as const).reverse()); // the first group wins
  const list = $derived.by(() => {
    const words = text.trim().toLowerCase().split(/\s+/).filter(Boolean);
    if (!words.length) return commands.filter((c) => !c.more);
    const fits = commands.filter((c) => { const s = keys.get(c.name); const all = `${s ? sought(s, mac) : c.name} ${also[c.name] ?? ""}`.toLowerCase(); return words.every((w) => all.includes(w)); });
    // Its own name counts more than what else it is called.
    const far = (c: Command) => { const n = c.name.toLowerCase(); return n.startsWith(words[0]) ? 0 : words.every((w) => n.includes(w)) ? 1 : 2; };
    return fits.toSorted((a, b) => far(a) - far(b));
  });
</script>

<Picker name="All commands" field="What do you want to do?" hint="What do you want to do?" none="weft has no command like this." {list} bind:text id={(c) => c.name} onchoose={(c) => c.run()} {onclose}>
  {#snippet row(c)}<i aria-hidden="true" class="codicon codicon-{c.icon}"></i><span>{c.name}</span>{#if keys.has(c.name)}<em>{#each keys.get(c.name)!.keys[0].split(" ") as k, i (i)}{#if k === "then"}<small>then</small>{:else}<kbd>{key(k, mac)}</kbd>{/if}{/each}</em>{/if}{/snippet}
</Picker>

<style>
  i { flex: none; font-size: 14px; color: var(--ink-3); }
  span { flex: 1; min-width: 0; padding: 5px 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  em { display: flex; align-items: center; flex: none; gap: 4px; font-style: normal; }
  kbd { min-width: 22px; padding: 0 6px; border: 1px solid var(--line-2, var(--line)); border-radius: 2px; background: var(--field); color: var(--ink); font: 12px/18px var(--mono); font-feature-settings: "liga" 0, "calt" 0; text-align: center; white-space: nowrap; }
  small { margin: 0 3px; font-size: 12px; color: var(--ink-3); }
</style>
