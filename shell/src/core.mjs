// Starts weft-core, the Go program that does the work, and makes sure it never outlives this window.
import { spawn } from "node:child_process";
import { randomBytes } from "node:crypto";
import { createInterface } from "node:readline";

/**
 * @param {{ bin: string, args?: string[], secret?: string, onApp?: (origin: string) => void, onExit?: (code: number | null, signal: string | null) => void, onSay?: (text: string) => void }} options
 * @returns {Promise<{ url: string, origin: string, secret: string, pid: number, stop: (most?: number) => Promise<void>, kill: () => void }>}
 */
export function startCore({ bin, args = [], secret = randomBytes(32).toString("hex"), onApp = () => {}, onExit = () => {}, onSay = (text) => process.stderr.write(text) }) {
  const child = spawn(bin, args, { stdio: ["pipe", "pipe", "pipe"], windowsHide: true });
  let stopping = false;
  const gone = new Promise((done) => child.once("exit", (code, signal) => done({ code, signal })));
  createInterface({ input: child.stderr }).on("line", (line) => onSay(`${line}\n`)); // what it logs, also when it crashes
  child.stdin.on("error", () => {}); // it stopped before it read everything: "exit" tells
  // Through the input, not the command line or the environment, where other programs could read it.
  child.stdin.write(`${JSON.stringify({ secret })}\n`);

  const stop = async (most = 12_000) => { // it first lets the app of the project end
    stopping = true;
    child.stdin.end(); // the core stops when its input closes, also when this process crashes
    const timer = setTimeout(() => child.kill("SIGKILL"), most);
    await gone;
    clearTimeout(timer);
  };

  return new Promise((ok, fail) => {
    let started = false;
    let why = ""; // in words for the person
    child.once("error", fail);
    // Not at once on "exit": what it said last may still be on its way. But "close" may never come, as another program
    // that it started can hold its output open.
    let ended = false;
    let exitTimer;
    const end = (code, signal) => {
      if (ended) return;
      ended = true;
      clearTimeout(exitTimer);
      if (!started) fail(Object.assign(new Error(`weft's core stopped before it was ready (code ${code})`), { why }));
      else if (!stopping) onExit(code, signal);
    };
    child.once("close", end);
    child.once("exit", (code, signal) => {
      exitTimer = setTimeout(end, 1000, code, signal);
      exitTimer.unref?.();
    });
    createInterface({ input: child.stdout }).on("line", (line) => {
      let m;
      try {
        m = JSON.parse(line);
      } catch {
        return;
      }
      if (m.url && !started) {
        started = true;
        ok({ url: m.url, origin: new URL(m.url).origin, secret, pid: child.pid, stop, kill: () => child.kill("SIGKILL") });
      } else if (typeof m.app === "string") {
        onApp(m.app);
        if (!stopping) child.stdin.write(`${JSON.stringify({ app: m.app })}\n`); // the core waits for it before weft's page shows the app
      } else if (typeof m.problem === "string") why = m.problem;
    });
  });
}
