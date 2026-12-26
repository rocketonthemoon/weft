import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import { shortcuts, sought, twoKeys } from "../ui/src/live/shortcuts.ts";

const all = shortcuts.flatMap((g) => g.list);

test("every shortcut of the menus is in the list", () => {
  const main = readFileSync(new URL("../shell/src/main.mjs", import.meta.url), "utf8");
  const menus = main.slice(main.indexOf("Menu.setApplicationMenu"), main.indexOf("protocol.registerSchemesAsPrivileged"));
  const there = [...menus.matchAll(/accelerator: "([^"]+)"/g), ...menus.matchAll(/, "(Shift\+\d)"\]/g)].map((m) => m[1]!.replace("CommandOrControl", "Mod").replace("Control", "Ctrl").replaceAll("+", " ").replace(/Plus$/, "+"));
  assert.ok(there.length > 15, `found only ${there.length}`);
  const listed = new Set(all.flatMap((s) => s.keys));
  assert.deepEqual(there.filter((k) => !listed.has(k)), []);
});

test("no shortcut stands twice in one group", () => {
  for (const g of shortcuts) {
    const keys = g.list.flatMap((s) => s.keys);
    assert.equal(new Set(keys).size, keys.length, g.name);
    assert.equal(new Set(g.list.map((s) => s.name)).size, g.list.length, g.name);
  }
});

test("a shortcut is found by its name and by its keys", () => {
  const find = (words: string, mac = false) => all.filter((s) => sought(s, mac).toLowerCase().includes(words)).map((s) => s.name);
  assert.deepEqual(find("ctrl+p"), ["Go to a file"]);
  assert.deepEqual(find("ctrl p"), ["Go to a file"]);
  assert.deepEqual(find("go to"), ["Go to a file"]);
  assert.deepEqual(find("cmd p", true), ["Go to a file"]);
  assert.deepEqual(find("⌘+p", true), ["Go to a file"]);
});

test("Ctrl+K and then Ctrl+S, and nothing else", () => {
  const press = (hear: ReturnType<typeof twoKeys>, key: string, at: number, held: "ctrlKey" | "metaKey" | "" = "ctrlKey", more = {}) => hear({ key, ctrlKey: false, metaKey: false, altKey: false, shiftKey: false, ...(held ? { [held]: true } : {}), ...more }, at);
  const after = (...keys: [string, number, ("ctrlKey" | "metaKey" | "")?, object?][]) => { const hear = twoKeys(); return keys.map((k) => press(hear, ...k)).at(-1); };
  assert.equal(after(["k", 0], ["s", 300]), true);
  assert.equal(after(["k", 0, "metaKey"], ["s", 300, "metaKey"]), true);
  assert.equal(after(["k", 0], ["Control", 200], ["s", 300]), true, "Ctrl let go in between");
  assert.equal(after(["s", 0]), false, "saves");
  assert.equal(after(["k", 0], ["x", 100, ""], ["s", 300]), false, "wrote something in between");
  assert.equal(after(["k", 0], ["s", 100, ""], ["s", 300]), false, "wrote an s in between");
  assert.equal(after(["k", 0], ["s", 6000]), false, "much later");
  assert.equal(after(["k", 0], ["s", 300, "ctrlKey", { shiftKey: true }]), false, "saves all");
  assert.equal(after(["k", 0], ["s", 300], ["s", 600]), false, "only once");
});
