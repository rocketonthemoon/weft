// Keeps what the person typed and did not save, so that it is there again after a crash, a shutdown or just the next day.
// The shell does this and not the core: it also works when the core has stopped.
import { createHash } from "node:crypto";
import { closeSync, fsyncSync, mkdirSync, openSync, readFileSync, renameSync, rmSync, writeFileSync } from "node:fs";
import { mkdir, open, rm } from "node:fs/promises";
import path from "node:path";

export class Drafts {
  #dir;
  #turn = 0;
  #newest = new Map(); // file -> the turn that wrote it last
  constructor(dir) { this.#dir = dir; }

  /** On Windows a virus scanner or a backup holds a file for a moment, and then nobody can change or delete it. */
  static #held = (e) => ["EPERM", "EACCES", "EBUSY"].includes(e.code);
  static #tries = process.platform === "win32" ? 60 : 1; // of 50 ms

  /** By the folder, not by the project's number: that comes from a database that can break. */
  #file = (folder) => path.join(this.#dir, `${createHash("sha256").update(folder).digest("hex").slice(0, 32)}.json`);

  /** Keeps text for a folder; "" forgets it. A file is always whole: the last text or the one before. */
  async keep(folder, text) {
    const file = this.#file(folder);
    const turn = ++this.#turn;
    if (!text) return this.#later(file, turn, null);
    const temp = `${file}.${process.pid}-${turn}`;
    try {
      await mkdir(this.#dir, { recursive: true, mode: 0o700 });
      const f = await open(temp, "wx", 0o600);
      try {
        await f.writeFile(text);
        await f.sync();
      } finally {
        await f.close();
      }
      await this.#later(file, turn, temp);
    } catch (e) {
      await rm(temp, { force: true }).catch(() => {});
      throw e;
    }
  }

  /** The same at once, for a window that is closing. */
  keepNow(folder, text) {
    const file = this.#file(folder);
    const turn = ++this.#turn;
    if (!text) return this.#now(file, turn, null);
    const temp = `${file}.${process.pid}-${turn}`;
    try {
      mkdirSync(this.#dir, { recursive: true, mode: 0o700 });
      const f = openSync(temp, "wx", 0o600);
      try {
        writeFileSync(f, text);
        fsyncSync(f);
      } finally {
        closeSync(f);
      }
      this.#now(file, turn, temp);
    } catch (e) {
      rmSync(temp, { force: true });
      throw e;
    }
  }

  async #later(...a) {
    for (let i = 1; ; i++) {
      try {
        return this.#take(...a);
      } catch (e) {
        if (i >= Drafts.#tries || !Drafts.#held(e)) throw e;
        await new Promise((ok) => setTimeout(ok, 50));
      }
    }
  }
  #now(...a) {
    for (let i = 1; ; i++) {
      try {
        return this.#take(...a);
      } catch (e) {
        if (i >= Drafts.#tries || !Drafts.#held(e)) throw e;
        Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, 50);
      }
    }
  }

  /** Puts a new text in its place, unless a later one is already there. */
  #take(file, turn, temp) {
    if (turn < (this.#newest.get(file) ?? 0)) {
      if (temp) rmSync(temp, { force: true });
      return;
    }
    if (temp) renameSync(temp, file);
    else rmSync(file, { force: true });
    this.#newest.set(file, turn);
  }

  /** What was kept, or null. A file that can't be read is put aside, not deleted. */
  read(folder) {
    const file = this.#file(folder);
    let text;
    try {
      text = readFileSync(file, "utf8");
    } catch (e) {
      if (e.code === "ENOENT") return null;
      throw e;
    }
    try {
      return JSON.parse(text);
    } catch {
      renameSync(file, `${file}.damaged-${Date.now()}`);
      throw new Error("What you typed last time and did not save can't be read: its file is damaged. weft put it aside in its own folder.");
    }
  }
}
