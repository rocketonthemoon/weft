// weft's log, for when something went wrong. It never has what is in files, what was typed, or secrets: only messages
// of weft's own parts, and addresses without what comes after "?" or "#", where sign-ins put their codes.
import { appendFileSync, mkdirSync, renameSync, statSync } from "node:fs";
import path from "node:path";

const longest = 2000;

export class Log {
  file;
  #dir;
  #size = -1;
  #most;
  #keep;
  #secrets = new Set();
  constructor(dir, { most = 5 << 20, keep = 5 } = {}) {
    this.#dir = dir;
    this.#most = most;
    this.#keep = keep;
    this.file = path.join(dir, "weft.log");
  }

  /** From now on this text is left out. */
  hide(secret) { if (secret) this.#secrets.add(secret); }

  /** Writes at once, so that the last lines before a crash are there. It never throws. */
  write(who, text) {
    try {
      if (this.#size < 0) {
        mkdirSync(this.#dir, { recursive: true, mode: 0o700 });
        try { this.#size = statSync(this.file).size; } catch { this.#size = 0; }
      }
      const now = new Date().toISOString();
      const lines = String(text).split(/\r?\n/).filter(Boolean).map((l) => `${now} ${who}: ${this.#clean(l)}\n`).join("");
      if (this.#size > 0 && this.#size + lines.length > this.#most) this.#turn();
      appendFileSync(this.file, lines, { mode: 0o600 });
      this.#size += Buffer.byteLength(lines);
    } catch {
      this.#size = -1; // a full disk must not stop weft
    }
  }

  #clean(line) {
    for (const s of this.#secrets) line = line.replaceAll(s, "…");
    line = line.replace(/([a-z][a-z0-9+.-]*:\/\/)[^\s/@"']*@/gi, "$1…@").replace(/([a-z][a-z0-9+.-]*:\/\/[^\s?#"']*)[?#][^\s"')]*/gi, "$1?…");
    return line.length > longest ? `${line.slice(0, longest)}…` : line;
  }

  #turn() {
    const name = (n) => path.join(this.#dir, n ? `weft.${n}.log` : "weft.log");
    for (let n = this.#keep - 1; n > 0; n--) {
      try { renameSync(name(n - 1), name(n)); } catch { /* not there yet, or in use: then it grows */ }
    }
    try { this.#size = statSync(this.file).size; } catch { this.#size = 0; }
  }
}
