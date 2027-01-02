import assert from "node:assert/strict";
import { test } from "node:test";
import { bytes, caption, clock, kindOf, named, seems, spoken } from "../ui/src/live/given.ts";

test("a file that was handed over is called what a person would call it", () => {
  assert.equal(named("shots/weft-pwa-phone.mp4"), "Weft pwa phone");
  assert.equal(named("C:\\out\\front_page.png"), "Front page");
  assert.equal(named("src/index.html"), "index.html", "code keeps its name");
  assert.equal(named("-.png"), "-.png");
});

test("the card says what it is and how large", () => {
  assert.equal(kindOf("a/tour.mp4", 2.5 * 1024 ** 2), "MP4 · 2.5 MB");
  assert.equal(kindOf("a.b/Makefile"), "File");
  assert.deepEqual([0, 1023, 1024, 1024 ** 2 - 1, 1024 ** 3].map(bytes), ["0 B", "1023 B", "1 KB", "1.0 MB", "1.0 GB"]);
  assert.deepEqual(["a.PNG", "a.mov", "a.svg", "a.ts"].map(seems), ["image/", "video/", "", ""]);
  assert.equal(caption({ input: { caption: " Done. " } }), "Done.");
  assert.equal(caption({ input: undefined }), "");
});

test("the player's time is read and heard", () => {
  assert.deepEqual([0, 5.9, 65, 3729, NaN, Infinity].map(clock), ["0:00", "0:05", "1:05", "1:02:09", "0:00", "0:00"]);
  assert.deepEqual([0, 61, 3600].map(spoken), ["0 seconds", "1 minute 1 second", "1 hour"]);
});
