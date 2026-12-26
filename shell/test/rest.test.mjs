// A page of the web that nobody sees costs nothing. Without Playwright: it keeps every page that it knows awake.
import assert from "node:assert/strict";
import { execFile } from "node:child_process";
import path from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";
import { promisify } from "node:util";
import electron from "electron";

test("a page that nobody sees draws nothing, also after it was shown", async () => {
  const main = path.join(path.dirname(fileURLToPath(import.meta.url)), "rest-main.mjs");
  const { stdout } = await promisify(execFile)(electron, [...(process.getuid?.() === 0 ? ["--no-sandbox"] : []), main], { timeout: 60_000 });
  const got = JSON.parse(/RESULT (.*)/.exec(stdout)?.[1] ?? assert.fail(stdout));
  for (const [name, { drawn, ticks }] of Object.entries(got)) {
    if (name.endsWith("shown") && !name.includes("never")) assert.ok(drawn > 5 && ticks > 20, `${name}: ${JSON.stringify(got)}`);
    else assert.ok(drawn <= 1 && ticks <= 5, `${name}: ${JSON.stringify(got)}`);
  }
});
