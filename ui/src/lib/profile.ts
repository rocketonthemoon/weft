// The user's display name, kept in this browser/app (localStorage). Shown in place of "You" on comments and
// history, and on the dashboard's profile row. Changing it fires "profile" on window.weft.events.
import { store } from "./storage.ts";

const KEY = "weft:user-name";
export const MAX_NAME = 40;

export function userName(): string {
  return (store.get(KEY) || "").trim().slice(0, MAX_NAME);
}

export function setUserName(name: string) {
  const clean = name.replace(/\s+/g, " ").trim().slice(0, MAX_NAME);
  if (clean) store.set(KEY, clean);
  else store.remove(KEY);
  // Re-render everything that shows the name or avatar.
  for (const type of ["profile", "comments", "comment-pins", "comment-thread"]) window.weft?.events.dispatchEvent(new Event(type));
}

/** The label used for the user's own actions: their name, or "You" when none is set. */
export function youLabel(): string {
  return userName() || "You";
}

/** One or two letters for the user's avatar. */
export function userInitials(): string {
  const parts = userName().split(" ").filter(Boolean);
  if (!parts.length) return "Y";
  const first = parts[0].match(/[\p{L}\p{N}]/u)?.[0] || "Y";
  const last = parts.length > 1 ? parts[parts.length - 1].match(/[\p{L}\p{N}]/u)?.[0] || "" : "";
  return (first + last).toUpperCase();
}
