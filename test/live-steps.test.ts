import assert from "node:assert/strict";
import { test } from "node:test";
import type { Entry } from "../ui/src/live/agentTypes.ts";
import { has, part, rows, ruleWords, together } from "../ui/src/live/steps.ts";

let id = 0;
const tool = (kind: string, more: object = {}) => ({ id: ++id, v: 0, type: "tool", tool: { id: `${id}`, kind, title: kind, status: "completed", ...more } }) as Entry;
const said = (type: "user" | "text" | "thought") => ({ id: ++id, v: 0, type, text: type }) as Entry;
const shown = (list: Entry[], busy: boolean) => rows(list, busy).map((r) => ("fold" in r ? together(r.fold) : "end" in r ? "end" : r.type === "tool" ? r.tool!.kind : r.type));

test("quiet steps in a row are one line once the turn is over", () => {
  const list = [said("user"), said("thought"), tool("read", { files: [{ path: "a" }, { path: "b" }] }), tool("search"), said("thought"), tool("edit"), said("thought"), said("text"),
    said("user"), tool("read"), tool("fetch")];
  assert.deepEqual(shown(list, false), ["user", "Read 2 files, searched once, thought 2 times", "edit", "thought", "text", "user", "Read 1 file, read 1 web page"]);
  assert.deepEqual(shown(list, true), ["user", "Read 2 files, searched once, thought 2 times", "edit", "thought", "text", "user", "read", "fetch"]);
});

test("a message that was read during the work ends no turn", () => {
  const first = { ...said("user"), ended: 5 }, second = { ...said("user"), midway: true };
  assert.deepEqual(shown([first, tool("read"), second, tool("edit"), said("text")], false), ["user", "read", "user", "edit", "text", "end"]);
  assert.deepEqual(shown([said("user"), tool("read"), tool("search"), second, tool("read")], true), ["user", "read", "search", "user", "read"]);
});

test("what went wrong and what asks stays in view", () => {
  assert.deepEqual(shown([said("thought"), tool("read", { status: "failed" }), said("thought"), tool("read", { choices: [{}] }), said("thought")], false), ["thought", "read", "thought", "read", "thought"]);
  assert.deepEqual(shown([], true), []);
});

test("a long thread shows its end, or from where the person reads", () => {
  const one = (n: number, kind = "text") => ({ id: n, v: 0, type: kind, text: "" }) as Entry;
  const list = rows([one(1), one(2, "thought"), one(3, "thought"), one(4), one(5), one(6)], false);
  const ids = (...a: [number | null, number?]) => part(list, a[0], a[1], 2).map((r) => r.id);
  assert.deepEqual(ids(null), [5, 6]);
  assert.deepEqual(ids(4), [4, 5, 6]);
  assert.deepEqual(ids(3), [2, 4, 5, 6], "steps that became one line since then stay");
  assert.deepEqual(ids(null, 4), [4, 5, 6], "what asks is there");
  assert.deepEqual(ids(null, 6), [5, 6]);
  assert.deepEqual(part([], null), []);
});

test("rules in words", () => {
  const say = (kind: string, command?: string) => ruleWords(JSON.stringify({ kind, command }));
  assert.equal(say("weft:git_change", "push origin/main"), "Push to origin/main");
  assert.equal(say("weft:terminal", "npm test"), "Run in a terminal: npm test");
  assert.equal(say("weft:web", "example.com"), "Read pages of example.com");
  assert.equal(say("execute", '["npm","test"]'), "npm test");
});

test("a turn ends before its checks, and each step can be seen", () => {
  const asked = { ...said("user"), began: 1000, ended: 5000 } as Entry;
  const list = [asked, said("thought"), tool("read"), { ...said("text"), type: "checks" } as Entry, { ...said("user"), began: 6000, ended: 7000 } as Entry, said("text")];
  assert.deepEqual(shown(list, false), ["user", "Read 1 file, thought once", "end", "checks", "user", "text", "end"]);
  assert.deepEqual(rows(list, false, true).length, 8);
  assert.equal(new Set(rows(list, false).map((r) => r.id)).size, 7);
  assert.ok(has(tool("execute", { output: "No such File" }), "such file"));
});
