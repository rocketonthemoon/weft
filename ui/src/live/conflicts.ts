// The conflicts that git marked in a text.

export interface Conflict {
  from: number; to: number; // its lines, with the marks, counted from 1
  first: string[]; second: string[];
  mine: "first" | "second";
  parts: { first: [number, number]; second: [number, number] }; // the lines of each side, for the colours. The second number is smaller if there are none
}

/** doing is what git is in the middle of. In a rebase, and when work that was set aside comes back, the second side is the person's. */
export function conflicts(text: string, doing = ""): Conflict[] {
  const out: Conflict[] = [];
  const lines = text.split(/\r\n?|\n/);
  let start = -1, base = -1, middle = -1;
  lines.forEach((l, i) => {
    if (l.startsWith("<<<<<<< ")) [start, base, middle] = [i, -1, -1];
    else if (start >= 0 && middle < 0 && base < 0 && l.startsWith("||||||| ")) base = i;
    else if (start >= 0 && middle < 0 && l === "=======") middle = i;
    else if (middle >= 0 && l.startsWith(">>>>>>> ")) {
      const end = base < 0 ? middle : base;
      out.push({
        from: start + 1, to: i + 1, first: lines.slice(start + 1, end), second: lines.slice(middle + 1, i),
        mine: doing === "rebase" || lines[start].startsWith("<<<<<<< Updated upstream") ? "second" : "first",
        parts: { first: [start + 2, end], second: [middle + 2, i] },
      });
      start = base = middle = -1;
    }
  });
  return out;
}

/** The lines that stay. */
export function kept(c: Conflict, what: "mine" | "theirs" | "both") {
  if (what === "both") return [...c.first, ...c.second];
  return (what === "mine") === (c.mine === "first") ? c.first : c.second;
}
