import assert from "node:assert/strict";
import { test } from "node:test";
import { begun, moment, often } from "../ui/src/live/schedule.ts";

test("how often a task runs", () => {
  const x = { at: "09:05", day: 5, date: "2026-12-31" };
  assert.deepEqual((["hour", "day", "weekdays", "week", "once"] as const).map((every) => often({ ...x, every })),
    ["Every hour, at 5 minutes past", "Every day at 09:05", "Monday to Friday at 09:05", "Every Friday at 09:05", "Once, on 31 December 2026 at 09:05"]);
  assert.equal(often({ ...x, at: "00:00", every: "hour" }), "Every hour, on the hour");
});

test("when it runs next, or did", () => {
  const now = new Date(2026, 11, 27, 23, 50); // a Sunday
  assert.deepEqual([new Date(2026, 11, 27, 9, 0), new Date(2026, 11, 28, 0, 5), new Date(2026, 11, 26, 9, 0), new Date(2026, 11, 30, 9, 0), new Date(2027, 0, 9, 9, 0)].map((d) => moment(d.getTime(), now)),
    ["today at 09:00", "tomorrow at 00:05", "yesterday at 09:00", "on Wednesday at 09:00", "on 9 January at 09:00"]);
  assert.equal(begun("a", "b", now).date, "2026-12-28");
});
