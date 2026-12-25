import assert from "node:assert/strict";
import { test } from "node:test";
import { conflicts, kept } from "../ui/src/live/conflicts.ts";

const text = "a\n<<<<<<< HEAD\nmine 1\nmine 2\n=======\ntheirs\n>>>>>>> other\nb\n";

test("each side of a conflict is found, and what stays of it", () => {
  const [c, ...more] = conflicts(text);
  assert.equal(more.length, 0);
  assert.deepEqual([c.from, c.to, c.parts], [2, 7, { first: [3, 4], second: [6, 6] }]);
  assert.deepEqual(kept(c, "mine"), ["mine 1", "mine 2"]);
  assert.deepEqual(kept(c, "theirs"), ["theirs"]);
  assert.deepEqual(kept(c, "both"), ["mine 1", "mine 2", "theirs"]);
});

test("in a rebase, and with work that was set aside, the second side is the person's", () => {
  assert.deepEqual(kept(conflicts(text, "rebase")[0], "mine"), ["theirs"]);
  assert.deepEqual(kept(conflicts(text.replace("HEAD", "Updated upstream"))[0], "mine"), ["theirs"]);
});

test("the text before both changes is left out, and a side can be empty", () => {
  const [c] = conflicts("<<<<<<< HEAD\r\n||||||| abc\r\nold\r\n=======\r\nnew\r\n>>>>>>> x");
  assert.deepEqual([kept(c, "mine"), kept(c, "theirs")], [[], ["new"]]);
});

test("a line of = signs is no conflict", () => {
  assert.equal(conflicts("Title\n=======\ntext\n>>>>>>> quoted\n").length, 0);
});
