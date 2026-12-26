// Temporary: how long PowerShell really holds a file, asked both ways while the computer is busy.
import test from "node:test";
import { spawn } from "node:child_process";
import { mkdtempSync, writeFileSync, openSync, closeSync } from "node:fs";
import { once } from "node:events";
import os from "node:os";
import path from "node:path";
test("hold", { skip: process.platform !== "win32" }, async () => {
  const dir = mkdtempSync(path.join(os.tmpdir(), "hold-")); const out = {};
  const busy = Array.from({ length: os.cpus().length * 2 }, () => spawn(process.execPath, ["-e", "for(;;);"]));
  for (let i = 0; i < 6; i++) for (const [n, how] of [["old", "Start-Sleep -Milliseconds 1200"], ["new", "[Threading.Thread]::Sleep(1200)"]]) {
    const file = path.join(dir, `${n}${i}`); writeFileSync(file, "x");
    const o = spawn("powershell.exe", ["-NoProfile", "-Command", `$f = [IO.File]::Open('${file}', 'Open', 'Read', 'None'); 'held'; ${how}; $f.Close()`]);
    await once(o.stdout, "data"); const t = Date.now();
    for (;;) { try { closeSync(openSync(file, "r")); break; } catch { await new Promise((r) => setTimeout(r, 20)); } }
    (out[n] ??= []).push(Date.now() - t);
  }
  busy.forEach((b) => b.kill());
  console.log("HOLD", JSON.stringify(out));
});
