// The pictures in the project's folders.
import { call } from "./api.ts";

export interface Picture { path: string; size: number; rev: string }

export const readPictures = (project: number) => call<Picture[]>("POST", `/live/images?project=${project}`, {});
export const pictureAddress = (project: number, p: Picture) => `/live/image?project=${project}&path=${encodeURIComponent(p.path)}&rev=${p.rev}`;

/** Adds a picture, or puts it in the place of the one that is there. */
export async function putPicture(project: number, path: string, file: File, instead = false) {
  const r = await fetch(`/live/image?project=${project}&path=${encodeURIComponent(path)}${instead ? "&over=1" : ""}`, { method: "POST", headers: { "Content-Type": "application/octet-stream" }, body: file });
  const a = await r.json().catch(() => ({}));
  if (!r.ok) throw new Error(a.error ?? `${file.name} could not be added.`);
  return a.path as string;
}

/** Which of these files a page shows at an address. Tools add letters to the name: hvar-Bq2x9TkL.jpg. Nothing, if several could be it. */
export function pictureOf<T extends { path: string }>(address: string, list: T[]): T | undefined {
  let way: string;
  try {
    const u = new URL(address, "http://x");
    way = decodeURIComponent(u.searchParams.get("url") ?? u.pathname); // some tools give the address of the file as a part of theirs
  } catch {
    return;
  }
  const parts = way.split("/").filter(Boolean);
  const name = parts.pop() ?? "";
  let best: T[] = [];
  let most = -1;
  for (const p of list) {
    const dirs = p.path.split("/");
    const own = dirs.pop()!;
    const dot = own.lastIndexOf(".");
    const hashed = name.startsWith(own.slice(0, dot)) && name.endsWith(own.slice(dot)) && /^[.-][\w-]{6,}$/.test(name.slice(dot, name.length - (own.length - dot)));
    if (name !== own && !hashed) continue;
    // The more folders are the same, the better.
    let n = 0;
    while (n < dirs.length && dirs[dirs.length - 1 - n] === parts[parts.length - 1 - n]) n++;
    if (n > most) [best, most] = [[p], n];
    else if (n === most) best.push(p);
  }
  return best.length === 1 ? best[0] : undefined;
}
