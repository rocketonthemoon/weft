import test from "node:test";
import assert from "node:assert/strict";
import { MOST_NOTE, cleanNote, noteLine, placeBeside, placeTitle, setNote } from "../ui/src/live/markNotes.ts";
import type { Mark, Request } from "../ui/src/live/agentTypes.ts";

test("a note is kept without the space around it, and cut where the core cuts it", () => {
  assert.equal(cleanNote("  make it 8px \n"), "make it 8px");
  assert.equal(cleanNote(undefined), "");
  assert.equal(cleanNote("   "), "");
  const long = cleanNote("é".repeat(MOST_NOTE + 20));
  assert.equal([...long].length, MOST_NOTE);
});

test("a mark gets its note, and loses it when the note is empty", () => {
  const m: Mark = { page: "/trips", label: "Row", element: "row 1043" };
  assert.equal(setNote(m, "  too tight  "), m);
  assert.equal(m.note, "too tight");
  setNote(m, "   ");
  assert.ok(!("note" in m), "an empty note is not in the message");
  assert.equal(JSON.stringify(m), JSON.stringify({ page: "/trips", label: "Row", element: "row 1043" }));
});

test("the notes go out beside their places, and only the ones that were written", () => {
  const marks: Mark[] = [
    { page: "/a", label: "Title", key: 1 },
    { page: "/b", label: "Row", key: 2 },
    { page: "/c", label: "Area", key: 3 },
  ];
  setNote(marks[0], "bigger");
  setNote(marks[2], "x");
  setNote(marks[2], "");
  const r: Request = { text: "fix", images: [], about: null, marks, files: [] };
  // as agents.svelte.ts sends them
  const sent = JSON.parse(JSON.stringify(r.marks.map(({ at: _, key: _k, ...m }) => m))) as Mark[];
  assert.deepEqual(sent.map((m) => m.note), ["bigger", undefined, undefined]);
  assert.ok(sent.every((m) => !("key" in m)));
});

test("a note is one line in a title, and the title says what to do without one", () => {
  assert.equal(noteLine("first\n  second\nthird"), "first second third");
  assert.equal(noteLine("x".repeat(100), 10), "xxxxxxxxx…");
  assert.equal(noteLine(undefined), "");
  assert.equal(placeTitle(2, "Row", "too tight\nmake it 8px"), "2. Row: too tight make it 8px");
  assert.equal(placeTitle(2, "Row"), "2. Row. Click to add a note");
});

test("the field stays inside the window, beside its number", () => {
  const box = { width: 288, height: 132 };
  const room = { width: 1000, height: 700 };
  const inside = (p: { left: number; top: number }) => p.left >= 8 && p.top >= 8 && p.left + box.width <= room.width - 8 && p.top + box.height <= room.height - 8;
  // below it, when there is room
  assert.deepEqual(placeBeside({ left: 100, top: 100, right: 120, bottom: 120 }, box, room), { left: 100, top: 126 });
  // at the right edge it moves in
  const edge = placeBeside({ left: 980, top: 100, right: 1000, bottom: 120 }, box, room);
  assert.ok(inside(edge));
  // at the bottom it goes above
  const low = placeBeside({ left: 100, top: 680, right: 120, bottom: 700 }, box, room);
  assert.equal(low.top, 680 - 6 - box.height);
  // in a small window, still in it as far as it can be
  for (const a of [{ left: 0, top: 0, right: 20, bottom: 20 }, { left: 280, top: 160, right: 300, bottom: 180 }]) {
    const p = placeBeside(a, box, { width: 320, height: 200 });
    assert.ok(p.left >= 8 && p.top >= 8, JSON.stringify(p));
  }
  // with no room above or below, it goes aside and still fits the window
  assert.ok(inside(placeBeside({ left: 400, top: 300, right: 420, bottom: 320 }, { width: 288, height: 400 }, { width: 700, height: 420 })));
});
