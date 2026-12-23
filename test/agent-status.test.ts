import test from "node:test";
import assert from "node:assert/strict";
import { agentStatusText } from "../ui/src/lib/agent-status.ts";

test("agent status says what agents are really doing", () => {
  assert.equal(agentStatusText([]), "Ready for agents");
  assert.equal(agentStatusText([], 0, false), "Agent access off");
  assert.equal(agentStatusText([], 2), "Agent is editing");
  assert.equal(agentStatusText([{ name: "Claude", mode: "edit" }]), "Claude is editing");
  assert.equal(agentStatusText([{ name: "Claude", mode: "look" }]), "Claude is looking");
  assert.equal(agentStatusText([{ name: "Claude" }]), "Claude is active");
  assert.equal(agentStatusText([{ name: "A" }, { name: "B" }]), "2 agents working");
});
