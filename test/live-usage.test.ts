import assert from "node:assert/strict";
import { test } from "node:test";
import { costs, groups, many, money, slots, sum, took, type Usage } from "../ui/src/live/usage.ts";

const use = (more: Partial<Usage>): Usage => ({ day: "2026-12-26", project: 1, name: "ferry", agent: "a", model: "Small", turns: 1, ms: 1000, waited: 0, told: 0, total: 0, input: 0, output: 0, read: 0, written: 0, cost: 0, currency: "", ...more });

test("sums keep currencies apart, and the most work is first", () => {
  const list = [use({ cost: 1, currency: "USD" }), use({ cost: 2, currency: "EUR", agent: "b", ms: 9000 }), use({ cost: 0.5, currency: "USD" })];
  assert.equal(costs(sum(list).costs), "$1.50 and €2.00");
  assert.deepEqual(groups(list, (u) => u.agent).map(([k, s]) => [k, s.turns]), [["b", 1], ["a", 2]]);
});

test("the days and months until today", () => {
  const today = new Date(2026, 2, 1, 23, 59);
  assert.deepEqual(slots(7, today).map((s) => s.key), ["2026-02-23", "2026-02-24", "2026-02-25", "2026-02-26", "2026-02-27", "2026-02-28", "2026-03-01"]);
  assert.equal(slots(30, today).length, 30);
  const year = slots(365, new Date(2026, 11, 31));
  assert.deepEqual([year.length, year[0]!.key, year[11]!.key], [12, "2026-01", "2026-12"]);
});

test("numbers as they are said", () => {
  assert.deepEqual([0, 340, 9_990, 59_900, 60_000, 72_400, 3_600_000, 7_500_000].map(took), ["0 s", "0.3 s", "10 s", "59 s", "1 min", "1 min 12 s", "1 h", "2 h 5 min"]);
  assert.deepEqual([12, 1234, 5_600_000].map(many), ["12", "1.2K", "5.6M"]);
  assert.deepEqual([money(0.0312, "USD"), money(12.5, "USD"), money(3, "credits")], ["$0.0312", "$12.50", "3.00 credits"]);
});
