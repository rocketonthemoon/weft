interface Said { id: string; v: number }

/**
 * What the core says about threads comes in two ways: as answers, and by itself. An answer can come after something newer,
 * so each has a number that only grows, also after the core started again.
 */
export function newest<T extends Said>(had: T[], said: T[]): T[] {
  return said.map((t) => had.find((x) => x.id === t.id && x.v > t.v) ?? t);
}
