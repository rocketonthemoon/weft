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
