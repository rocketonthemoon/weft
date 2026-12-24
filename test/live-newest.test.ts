import assert from "node:assert/strict";
import { test } from "node:test";
import { newest } from "../ui/src/live/newest.ts";

test("an old answer changes nothing that is newer", () => {
  const had = [{ id: "a", v: 5, status: "working" }, { id: "b", v: 1, status: "idle" }];
  assert.deepEqual(newest(had, [{ id: "a", v: 4, status: "idle" }]), [had[0]]);
  assert.deepEqual(newest(had, [{ id: "a", v: 5, status: "asking" }]), [{ id: "a", v: 5, status: "asking" }]);
  // Threads come and go with the list.
  assert.deepEqual(newest(had, [{ id: "c", v: 1, status: "idle" }, { id: "a", v: 6, status: "idle" }]), [{ id: "c", v: 1, status: "idle" }, { id: "a", v: 6, status: "idle" }]);
});
