import assert from "node:assert/strict";
import { test } from "node:test";
import { begun, moment, often } from "../ui/src/live/schedule.ts";

test("how often a task runs", () => {
  const x = { at: "09:05", day: 5, date: "2026-12-31" };
  assert.deepEqual((["hour", "day", "weekdays", "week", "once"] as const).map((every) => often({ ...x, every }, "en-GB")),
    ["Every hour, at 5 minutes past", "Every day at 9:05", "Monday to Friday at 9:05", "Every Friday at 9:05", "Once, on 31 December 2026 at 9:05"]);
  assert.equal(often({ ...x, at: "00:00", every: "hour" }, "en-GB"), "Every hour, on the hour");
  assert.equal(often({ every: "cron", at: "", day: 0, cron: "0 9 * * 1-5" }, "en-GB"), "Cron: 0 9 * * 1-5");
  assert.equal(often({ every: "cron", at: "", day: 0, cron: "  */15 * * * *  " }, "en-GB"), "Cron: */15 * * * *");
  assert.equal(often({ every: "cron", at: "", day: 0 }, "en-GB"), "Cron: (not set)");
});

test("when it runs next, or did", () => {
  const now = new Date(2026, 11, 27, 23, 50); // a Sunday
  assert.deepEqual([new Date(2026, 11, 27, 9, 0), new Date(2026, 11, 28, 0, 5), new Date(2026, 11, 26, 9, 0), new Date(2026, 11, 30, 9, 0), new Date(2027, 0, 9, 9, 0)].map((d) => moment(d.getTime(), now, "en-GB")),
    ["today at 9:00", "tomorrow at 0:05", "yesterday at 9:00", "on Wednesday at 9:00", "on 9 January at 9:00"]);
  assert.equal(begun("a", "b", now).date, "2026-12-28");
});
