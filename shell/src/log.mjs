// weft's log, for when something went wrong. It never has what is in files, what was typed, or secrets: only messages
// of weft's own parts, and addresses without what comes after "?" or "#", where sign-ins put their codes.
import { appendFileSync, mkdirSync, renameSync, statSync } from "node:fs";
import { appendFile, mkdir, rename, stat } from "node:fs/promises";
import path from "node:path";

const longest = 2000;

export class Log {
  file;
  #dir;
  #size = -1;
  #most;
  #keep;
  #secrets = new Set();
  #queue = [];
  #flushing = null;
  #scheduled = false;
  constructor(dir, { most = 5 << 20, keep = 5 } = {}) {
    this.#dir = dir;
    this.#most = most;
    this.#keep = keep;
    this.file = path.join(dir, "weft.log");
  }

  /** From now on this text is left out. */
  hide(secret) { if (secret) this.#secrets.add(secret); }

  #format(who, text) {
    const now = new Date().toISOString();
    return String(text).split(/\r?\n/).filter(Boolean).map((l) => `${now} ${who}: ${this.#clean(l)}\n`).join("");
  }

  /** Buffers a log entry and flushes asynchronously so normal logging never blocks the main loop. */
  writeAsync(who, text) {
    const lines = this.#format(who, text);
    if (!lines) return;
    this.#queue.push(lines);
    if (!this.#flushing && !this.#scheduled) {
      this.#scheduled = true;
      queueMicrotask(() => {
        this.#scheduled = false;
        if (!this.#queue.length || this.#flushing) return;
        this.#flushing = this.#flushAsync().finally(() => { this.#flushing = null; });
      });
    }
  }

  /** Flushes any buffered async entries synchronously. */
  flush() {
    if (!this.#queue.length) return;
    const lines = this.#queue.join("");
    this.#queue.length = 0;
    this.#appendSync(lines);
  }

  /** Writes at once, so that the last lines before a crash are there. It never throws. */
  write(who, text) {
    this.flush();
    const lines = this.#format(who, text);
    if (lines) this.#appendSync(lines);
  }

  #appendSync(lines) {
    try {
      if (this.#size < 0) {
        mkdirSync(this.#dir, { recursive: true, mode: 0o700 });
        try { this.#size = statSync(this.file).size; } catch { this.#size = 0; }
      }
      const bytes = Buffer.byteLength(lines);
      if (this.#size > 0 && this.#size + bytes > this.#most) this.#turn();
      appendFileSync(this.file, lines, { mode: 0o600 });
      this.#size += bytes;
    } catch {
      this.#size = -1; // a full disk must not stop weft
    }
  }

  async #flushAsync() {
    while (this.#queue.length) {
      const lines = this.#queue.join("");
      this.#queue.length = 0;
      try {
        if (this.#size < 0) {
          await mkdir(this.#dir, { recursive: true, mode: 0o700 });
          try { this.#size = (await stat(this.file)).size; } catch { this.#size = 0; }
        }
        const bytes = Buffer.byteLength(lines);
        if (this.#size > 0 && this.#size + bytes > this.#most) await this.#turnAsync();
        await appendFile(this.file, lines, { mode: 0o600 });
        this.#size += bytes;
      } catch {
        this.#size = -1; // a full disk must not stop weft
      }
    }
  }

  #clean(line) {
    for (const s of this.#secrets) line = line.replaceAll(s, "…");
    line = line
      .replace(/\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)/g, "")
      .replace(/\x1b\[[0-?]*[ -/]*[@-~]/g, "")
      .replace(/[\x00-\x08\x0b\x0c\x0e-\x1f\x7f]/g, "");
    if (line.includes("://")) {
      line = line.replace(/(?<![a-z0-9+.-])([a-z][a-z0-9+.-]{0,31}:\/\/)([^\s"')]*)/gi, (_, scheme, rest) => {
        const stop = rest.search(/[/?#]/);
        const auth = stop < 0 ? rest : rest.slice(0, stop);
        const at = auth.lastIndexOf("@");
        const clean = at < 0 ? rest : `…@${rest.slice(at + 1)}`;
        const cut = clean.search(/[?#]/);
        return scheme + (cut < 0 ? clean : `${clean.slice(0, cut)}?…`);
      });
    }
    return line.length > longest ? `${line.slice(0, longest)}…` : line;
  }

  #name(n) {
    return path.join(this.#dir, n ? `weft.${n}.log` : "weft.log");
  }

  #turn() {
    for (let n = this.#keep - 1; n > 0; n--) {
      try { renameSync(this.#name(n - 1), this.#name(n)); } catch { /* not there yet, or in use: then it grows */ }
    }
    try { this.#size = statSync(this.file).size; } catch { this.#size = 0; }
  }

  async #turnAsync() {
    for (let n = this.#keep - 1; n > 0; n--) {
      try { await rename(this.#name(n - 1), this.#name(n)); } catch { /* not there yet, or in use: then it grows */ }
    }
    try { this.#size = (await stat(this.file)).size; } catch { this.#size = 0; }
  }
}
