// The note that a person writes beside the number of a marked place. The agent gets it right with that place (the core says it).

/** The most characters of a note. The core cuts at the same number. */
export const MOST_NOTE = 1000;

/** A note as it is kept: without the space around it, and not longer than it may be. Empty if there is nothing in it. */
export function cleanNote(text: string | undefined | null): string {
  const s = (text ?? "").trim();
  const chars = [...s];
  return chars.length > MOST_NOTE ? chars.slice(0, MOST_NOTE).join("").trimEnd() : s;
}

/** Gives a mark this note, in place, or takes its note away if there is nothing in it, so that the message holds no empty note. */
export function setNote<T extends { note?: string }>(mark: T, text: string | undefined | null): T {
  const note = cleanNote(text);
  if (note) mark.note = note;
  else delete mark.note;
  return mark;
}

/** What a note says in one line, for a title: short, with its line breaks as spaces. */
export function noteLine(note: string | undefined, most = 80): string {
  const s = cleanNote(note).replace(/\s*\n\s*/g, " ");
  const chars = [...s];
  return chars.length > most ? `${chars.slice(0, most - 1).join("").trimEnd()}…` : s;
}

/** The number of a place, with its note, for a tooltip or a label. */
export function placeTitle(n: number, label: string, note?: string): string {
  const line = noteLine(note);
  return line ? `${n}. ${label}: ${line}` : `${n}. ${label}. Click to add a note`;
}

/** Where a box of this size goes beside an anchor (right, below, above, left; kept within the room), as left and top. */
export function placeBeside(anchor: { left: number; top: number; right: number; bottom: number }, box: { width: number; height: number }, room: { width: number; height: number }, gap = 6, edge = 8): { left: number; top: number } {
  const clamp = (n: number, size: number, whole: number) => Math.max(edge, Math.min(n, whole - size - edge));
  const below = anchor.bottom + gap;
  if (below + box.height + edge <= room.height) return { left: clamp(anchor.left, box.width, room.width), top: below };
  const above = anchor.top - gap - box.height;
  if (above >= edge) return { left: clamp(anchor.left, box.width, room.width), top: above };
  const right = anchor.right + gap;
  if (right + box.width + edge <= room.width) return { left: right, top: clamp(anchor.top, box.height, room.height) };
  const left = anchor.left - gap - box.width;
  if (left >= edge) return { left, top: clamp(anchor.top, box.height, room.height) };
  return { left: clamp(anchor.left, box.width, room.width), top: clamp(anchor.bottom + gap, box.height, room.height) };
}
