/** How a file or a page stands in a message, as people write it to their agents. */
export const mention = (path: string): string => (/\s/.test(path) ? `@"${path}"` : `@${path}`);

/** Whether a message names it: "@app.ts" is not in "@app.tsx", and is in "(see @app.ts)." */
export function mentions(text: string, path: string): boolean {
  const m = mention(path);
  for (let at = text.indexOf(m); at >= 0; at = text.indexOf(m, at + 1)) if (m.endsWith('"') || !/^[\w\-/[]|^\.\w/.test(text.slice(at + m.length))) return true;
  return false;
}

/** The commands that fit what is typed: first the one with that name, then those that begin with it, then those with a word that does. */
export function fitting<T extends { name: string }>(list: T[], typed: string): T[] {
  const q = typed.toLowerCase();
  const rank = (name: string) => (name === q ? 0 : name.startsWith(q) ? 1 : name.split(/[^a-z0-9]+/).some((w) => w.startsWith(q)) ? 2 : name.includes(q) ? 3 : 4);
  return list.map((c) => ({ c, r: rank(c.name.toLowerCase()) })).filter((x) => x.r < 4).sort((a, b) => a.r - b.r).map((x) => x.c);
}
