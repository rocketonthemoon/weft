import assert from "node:assert/strict";
import { test } from "node:test";
import type { Entry } from "../ui/src/live/agentTypes.ts";
import { rows, ruleWords, together } from "../ui/src/live/steps.ts";

let id = 0;
const tool = (kind: string, more: object = {}) => ({ id: ++id, v: 0, type: "tool", tool: { id: `${id}`, kind, title: kind, status: "completed", ...more } }) as Entry;
const said = (type: "user" | "text" | "thought") => ({ id: ++id, v: 0, type, text: type }) as Entry;
const shown = (list: Entry[], busy: boolean) => rows(list, busy).map((r) => ("fold" in r ? together(r.fold) : r.type === "tool" ? r.tool!.kind : r.type));

test("quiet steps in a row are one line once the turn is over", () => {
  const list = [said("user"), said("thought"), tool("read", { files: [{ path: "a" }, { path: "b" }] }), tool("search"), said("thought"), tool("edit"), said("thought"), said("text"),
    said("user"), tool("read"), tool("fetch")];
  assert.deepEqual(shown(list, false), ["user", "Read 2 files, searched once, thought 2 times", "edit", "thought", "text", "user", "Read 1 file, read 1 web page"]);
  assert.deepEqual(shown(list, true), ["user", "Read 2 files, searched once, thought 2 times", "edit", "thought", "text", "user", "read", "fetch"]);
});

test("what went wrong and what asks stays in view", () => {
  assert.deepEqual(shown([said("thought"), tool("read", { status: "failed" }), said("thought"), tool("read", { choices: [{}] }), said("thought")], false), ["thought", "read", "thought", "read", "thought"]);
  assert.deepEqual(shown([], true), []);
});

test("rules in words", () => {
  const say = (kind: string, command?: string) => ruleWords(JSON.stringify({ kind, command }));
  assert.equal(say("weft:git_change", "push origin/main"), "Push to origin/main");
  assert.equal(say("weft:terminal", "npm test"), "Run in a terminal: npm test");
  assert.equal(say("weft:web", "example.com"), "Read pages of example.com");
  assert.equal(say("execute", '["npm","test"]'), "npm test");
});
