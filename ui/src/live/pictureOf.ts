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
