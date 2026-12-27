import assert from "node:assert/strict";
import { test } from "node:test";
import { left, many, resets, took } from "../ui/src/live/usage.ts";

test("numbers as they are said", () => {
  assert.deepEqual([0, 340, 9_990, 59_900, 60_000, 72_400, 3_600_000, 7_500_000].map(took), ["0 s", "0.3 s", "10 s", "59 s", "1 min", "1 min 12 s", "1 h", "2 h 5 min"]);
  assert.deepEqual([12, 1234, 5_600_000].map(many), ["12", "1.2K", "5.6M"]);
});

test("only what the provider told is said", () => {
  const m = { meterId: "a" };
  assert.deepEqual([left(m), left({ ...m, usedPercent: 0 }), left({ ...m, usedPercent: 24.8, used: 12.4, limit: 50, unit: "USD" }), left({ ...m, remaining: 250, unit: "credits" }), left({ ...m, status: "exceeded" })],
    ["", "0% used", "$12.40 of $50.00", "250 credits left", "Reached"]);
});

test("when a limit starts anew", () => {
  const now = new Date(2026, 11, 27, 14, 0);
  const at = (...d: [number, number, number, number, number]) => resets(new Date(...d).toISOString(), now, "en-GB");
  assert.deepEqual([at(2026, 11, 27, 18, 0), at(2026, 11, 29, 9, 30), at(2027, 0, 20, 0, 0), at(2026, 11, 27, 13, 0), resets(undefined, now), resets("soon", now)],
    ["Resets at 18:00", "Resets Tuesday, 9:30", "Resets 20 January, 0:00", "", "", ""]);
});
