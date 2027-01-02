// Where a link leads to, and with what it opens.
import { shell } from "./api.ts";

/** Whether an address is one of the very computer that opens it. */
export const isHere = (host: string) => /^(localhost|.+\.localhost|127(\.\d+){3}|0\.0\.0\.0|\[::1?\])$/i.test(host);

/** A page on weft's computer can't be opened from another device. */
export function reaches(to: string, from = globalThis.location?.hostname ?? "localhost"): boolean {
  const u = URL.parse(to);
  return !!u && (!isHere(u.hostname) || isHere(from));
}

/** A page of the web opens in the person's own browser, where they are signed in: some sign-in pages refuse to work elsewhere. An app on this computer opens in a window of weft. */
export function openAway(address: string): boolean {
  const u = URL.parse(address);
  if (!shell?.openWeb || !u || !/^https?:$/.test(u.protocol) || isHere(u.hostname)) return false;
  void shell.openWeb(u.href);
  return true;
}
