// Files that an agent hands over, as the person sees them: a picture or a film at once, anything else as a card.
import type { Tool } from "./agentTypes.ts";

/** What weft knows of a file before anybody opens it. */
export interface About { name: string; size: number; type?: string; temp?: boolean }
/** A picture or a film in front of everything. */
export interface View { url: string; name: string; type: string; /** Where it is on the screen now: it grows out of there. */ from?: DOMRect; /** Where a copy of it comes from, and the name that has. */ save?: string; file?: string; /** Its path on this computer. */ path?: string }

const PICTURE = /\.(png|jpe?g|webp|gif|avif)$/i;
const FILM = /\.(mp4|m4v|webm|mov)$/i;
/** Before weft has looked into the file, its name says what it will be. */
export const seems = (path: string) => (PICTURE.test(path) ? "image/" : FILM.test(path) ? "video/" : "");

export const fileOf = (path: string) => path.split(/[\\/]/).pop() || path;
/** "weft-pwa-phone.mp4" reads "Weft pwa phone". The name of a file with code is what it is. */
export function named(path: string): string {
  const file = fileOf(path);
  if (!seems(file) && !/\.(pdf|docx?|xlsx?|pptx?|zip|csv)$/i.test(file)) return file;
  const plain = file.replace(/\.[^.]+$/, "").replace(/[-_\s]+/g, " ").trim();
  return plain ? plain[0].toUpperCase() + plain.slice(1) : file;
}
export function bytes(n: number): string {
  if (n < 1024) return `${n} B`;
  if (n < 1023.5 * 1024) return `${Math.round(n / 1024)} KB`;
  return n < 1024 ** 3 ? `${(n / 1024 ** 2).toFixed(1)} MB` : `${(n / 1024 ** 3).toFixed(1)} GB`;
}
/** "MP4 · 2.5 MB" */
export function kindOf(path: string, size?: number): string {
  const ext = /\.([a-z\d]{1,8})$/i.exec(fileOf(path))?.[1]?.toUpperCase() ?? "File";
  return size === undefined ? ext : `${ext} · ${bytes(size)}`;
}
/** What the agent says with the files. */
export function caption(t: Pick<Tool, "input">): string {
  const s = (t.input as { caption?: unknown } | undefined)?.caption;
  return typeof s === "string" ? s.trim() : "";
}
/** "0:05" or "1:02:09" */
export function clock(seconds: number): string {
  const s = Number.isFinite(seconds) ? Math.max(0, Math.floor(seconds)) : 0;
  const mm = Math.floor(s / 60) % 60, ss = `${s % 60}`.padStart(2, "0");
  return s < 3600 ? `${mm}:${ss}` : `${Math.floor(s / 3600)}:${`${mm}`.padStart(2, "0")}:${ss}`;
}
/** The same for who listens: "1 minute 5 seconds". */
export function spoken(seconds: number): string {
  const s = Number.isFinite(seconds) ? Math.max(0, Math.floor(seconds)) : 0;
  const of = (n: number, one: string) => (n ? `${n} ${one}${n === 1 ? "" : "s"}` : "");
  return [of(Math.floor(s / 3600), "hour"), of(Math.floor(s / 60) % 60, "minute"), of(s % 60, "second")].filter(Boolean).join(" ") || "0 seconds";
}

const known = new Map<string, Promise<About>>();
export class Gone extends Error {}
/** Asks once. What could not be had is asked for again the next time. */
export function about(url: string): Promise<About> {
  let p = known.get(url);
  if (!p) {
    p = fetch(`${url}&about=1`).then(async (r) => {
      const a = await r.json().catch(() => ({}));
      if (!r.ok) throw new (r.status === 404 || r.status === 403 ? Gone : Error)(a.error ?? "Could not look at the file.");
      return a as About;
    });
    known.set(url, p);
    p.catch(() => known.delete(url));
    if (known.size > 300) known.delete(known.keys().next().value!);
  }
  return p;
}
