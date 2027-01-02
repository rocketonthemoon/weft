import assert from "node:assert/strict";
import { test } from "node:test";
import type { Entry, Thread } from "../ui/src/live/agentTypes.ts";
import { behind, summary } from "../ui/src/live/behind.ts";

const user = (id: number, more: object = {}) => ({ id, v: 0, type: "user", text: "do it", ...more }) as Entry;
const sub = (id: number, status: string, more: object = {}) => ({ id, v: 0, type: "tool", began: 1, tool: { id: `${id}`, kind: "subagent", title: `sub ${id}`, status }, sub: { id: `s${id}`, canStop: true }, ...more }) as Entry;
const command = (id: number, back: string, text = "npm test\nmore") => ({ id, v: 0, type: "tool", began: 1, tool: { id: `${id}`, kind: "execute", title: "Run", command: text, status: "completed", back } }) as Entry;
const list = (every: Entry[], helpers: Thread[] = []) => behind(every, helpers, () => "Agent");
const shown = (every: Entry[]) => list(every).map((w) => [w.name, w.is, w.stops]);

test("subagents and commands in the background are listed with how they are", () => {
  const plain = { id: 9, v: 0, type: "tool", tool: { id: "9", kind: "execute", title: "ls", status: "in_progress" } } as Entry;
  assert.deepEqual(shown([user(1), sub(2, "in_progress"), command(3, "running"), command(4, "failed"), plain]), [["sub 2", "working", true], ["npm test", "working", false], ["npm test", "failed", false]]);
});

test("what ended goes with the person's next message, and what runs stays", () => {
  assert.deepEqual(shown([user(1), sub(2, "completed", { ended: 2 }), sub(3, "in_progress"), command(4, "done"), user(5)]).map((w) => w[0]), ["sub 3"]);
  assert.equal(shown([user(1), sub(2, "completed", { ended: 2 }), user(3, { auto: "goal" })]).length, 1, "a message that weft sent is not the person's");
});

test("a subagent that asks says so, and the sum counts what runs", () => {
  const every = [user(1), sub(2, "in_progress"), { ...command(3, ""), of: "s2", tool: { id: "3", kind: "execute", title: "x", status: "pending", choices: [{}] } } as unknown as Entry, sub(4, "stopped", { ended: 3 })];
  assert.deepEqual(shown(every), [["sub 2", "asks", true], ["sub 4", "stopped", false]]);
  assert.equal(summary(list(every)), "1 running");
  assert.equal(summary(list([user(1), command(2, "done")])), "1 done");
  assert.equal(summary(list([user(1), command(2, "done"), sub(4, "stopped", { ended: 3 })])), "1 done, 1 stopped");
});
