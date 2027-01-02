import assert from "node:assert/strict";
import { test } from "node:test";
import { addPage, canvasOf, emptyCanvas, fit, keep, markBadges, MAX_QUERY_VARIANTS, moved, pageKey, pagePath, reload, removeArtboard, standing } from "../ui/src/live/canvas.ts";

test("pages stand in a square, so that all of them show as large as they can", () => {
  const c = emptyCanvas("http://localhost:3000");
  for (let i = 0; i < 12; i++) addPage(c, `http://localhost:3000/page-${i}`);
  const spots = new Set(c.artboards.map((a) => `${a.x} ${a.y}`));
  assert.equal(spots.size, 12, "none lies on another");
  assert.equal(new Set(c.artboards.map((a) => a.x)).size, 4);
  assert.equal(new Set(c.artboards.map((a) => a.y)).size, 3);
  assert.ok(fit(c.artboards, 900, 700).z > 0.14, "twice as large as in two columns");
});

test("markBadges keeps numbers off their own elements and off each other", () => {
  assert.deepEqual(markBadges([{ x: 100, y: 200, width: 200, height: 60 }], 0.5), [{ under: false, right: false, inside: false }]);
  assert.deepEqual(markBadges([{ x: 100, y: 0, width: 200, height: 60 }], 0.5), [{ under: true, right: false, inside: false }]);
  assert.deepEqual(markBadges([{ x: 0, y: 0, width: 1280, height: 800 }], 0.5), [{ under: false, right: false, inside: true }]);

  const z = 0.3;
  const s = 20 / z;
  const pad = 2 / z;
  const marks = [{ x: 400, y: 300, width: 240, height: 14 }, { x: 400, y: 320, width: 240, height: 60 }];
  const badges = markBadges(marks, z);
  const boxes = marks.map((m, i) => {
    const b = badges[i];
    return {
      x: b.right ? m.x + m.width - s : m.x,
      y: b.under ? m.y + m.height + pad : m.y - s - pad,
      w: s,
      h: s,
    };
  });
  assert.ok(badges.every((b) => !b.inside));
  assert.notDeepEqual(badges[0], badges[1]);
  const overlaps = boxes[0].x < boxes[1].x + boxes[1].w && boxes[0].x + boxes[0].w > boxes[1].x && boxes[0].y < boxes[1].y + boxes[1].h && boxes[0].y + boxes[0].h > boxes[1].y;
  assert.equal(overlaps, false);
});

test("pageKey keeps route-pattern matching by default and query strings in exact mode", () => {
  const routes = ["/trips/[id]"];
  assert.equal(pagePath("http://localhost:3000/?v=1#top", routes), "/");
  assert.equal(pageKey("http://localhost:3000/?v=1#top", routes), "/");
  assert.equal(pageKey("http://localhost:3000/?v=1#top", routes, "path"), "/");
  assert.equal(pageKey("http://localhost:3000/?v=1#top", routes, "exact"), "/?v=1");
  assert.equal(pageKey("http://localhost:3000/?#top", routes, "exact"), "/");
  assert.equal(pageKey("http://localhost:3000/trips/42?tab=map", routes, "exact"), "/trips/[id]?tab=map");
  assert.equal(pageKey("http://localhost:3000/about/", routes, "exact"), "/about");
});

test("addPage exact mode lets / and /?v=1 coexist and caps query variants", () => {
  const origin = "http://localhost:3000";
  const c = emptyCanvas(origin);
  const home = addPage(c, `${origin}/`);
  const v1 = addPage(c, `${origin}/?v=1`, true, "exact");
  const samePath = addPage(c, `${origin}/?v=1`, true, "path");
  const v1Again = addPage(c, `${origin}/?v=1`, true, "exact");
  assert.notEqual(home.id, v1.id);
  assert.equal(home.path, "/");
  assert.equal(v1.path, "/?v=1");
  assert.equal(v1.kept, "/?v=1");
  assert.equal(samePath.id, home.id);
  assert.equal(v1Again.id, v1.id);
  assert.equal(c.artboards.length, 2);
  assert.equal(c.frames.length, 2);

  for (let i = 2; i <= MAX_QUERY_VARIANTS + 3; i++) {
    addPage(c, `${origin}/?v=${i}`, true, "exact");
  }
  const variants = c.artboards.filter((a) => a.path.includes("?"));
  assert.equal(variants.length, MAX_QUERY_VARIANTS);
  const overflow = addPage(c, `${origin}/?v=999`, true, "exact");
  assert.equal(overflow.id, home.id);
});

test("moved preserves exact query artboard identity and prefers exact matches", () => {
  const origin = "http://localhost:3000";
  const c = emptyCanvas(origin);
  const home = addPage(c, `${origin}/`);
  const v1 = addPage(c, `${origin}/?v=1`, true, "exact");
  const homeFrame = c.frames.find((f) => f.artboard === home.id)!;
  const v1Frame = c.frames.find((f) => f.artboard === v1.id)!;

  // Navigating from / to /?v=1 prefers exact /?v=1 artboard instead of clobbering /.
  const switched = moved(c, homeFrame.name, `${origin}/?v=1`, "V1", true);
  assert.equal(switched?.id, v1.id);
  assert.equal(home.address, `${origin}/`);
  assert.equal(v1.title, "V1");

  // App redirect or person click to an untracked query /?v=2 on exact artboard keeps v1 identity.
  const freshV1Frame = c.frames.find((f) => f.artboard === v1.id)!;
  assert.notEqual(freshV1Frame.name, v1Frame.name);
  assert.equal(moved(c, freshV1Frame.name, `${origin}/?v=2`, "V2", false), undefined);
  assert.equal(v1.address, `${origin}/?v=1`);
  assert.equal(v1.title, "V1");
  assert.equal(moved(c, freshV1Frame.name, `${origin}/?v=2`, "V2", true), undefined);
  assert.equal(v1.address, `${origin}/?v=1`);
  assert.equal(v1.title, "V1");

  // Navigating back to / from the exact artboard moves to /.
  const backHome = moved(c, freshV1Frame.name, `${origin}/`, "Home", true);
  assert.equal(backHome?.id, home.id);
  assert.equal(v1.address, `${origin}/?v=1`);
});

test("removeArtboard, keep, and canvasOf round-trip query-keyed artboards cleanly", () => {
  const origin = "http://localhost:3000";
  const c = emptyCanvas(origin);
  const home = addPage(c, `${origin}/`);
  const v1 = addPage(c, `${origin}/?v=1`, true, "exact");
  const v2 = addPage(c, `${origin}/?v=2`, true, "exact");
  v1.x = 5000;
  v1.y = 0;

  const saved = keep(c, v1.id, null);
  assert.equal(saved.active, "/?v=1");
  assert.deepEqual(saved.spots["/?v=1"], [5000, 0]);
  assert.ok(saved.added.includes("/?v=1"));
  assert.ok(saved.added.includes("/?v=2"));

  const restored = canvasOf(origin, [], saved);
  const rHome = restored.artboards.find((a) => a.path === "/");
  const rV1 = restored.artboards.find((a) => a.path === "/?v=1");
  const rV2 = restored.artboards.find((a) => a.path === "/?v=2");
  assert.ok(rHome && rV1 && rV2);
  assert.equal(rV1.x, 5000);
  assert.equal(rV1.y, 0);

  removeArtboard(c, v1.id);
  assert.ok(c.artboards.some((a) => a.id === home.id));
  assert.ok(c.artboards.some((a) => a.id === v2.id));
  assert.ok(!c.artboards.some((a) => a.id === v1.id));
  assert.ok(c.removed.includes("/?v=1"));
  assert.ok(!c.removed.includes("/"));
  assert.equal(c.more.filter((p) => p.path === "/?v=1").length, 1);

  removeArtboard(c, v1.id);
  assert.equal(c.more.filter((p) => p.path === "/?v=1").length, 1);
});

test("moved does not corrupt frame.path on automatic redirect", () => {
  const origin = "http://localhost:3000";
  const c = emptyCanvas(origin);
  const home = addPage(c, `${origin}/`);
  const about = addPage(c, `${origin}/about`);
  const homeFrame = c.frames.find((f) => f.artboard === home.id)!;

  assert.equal(moved(c, homeFrame.name, `${origin}/about`, "About", false), undefined);
  assert.equal(homeFrame.path, "/");

  const switched = moved(c, homeFrame.name, `${origin}/about`, "About", true);
  assert.equal(switched?.id, about.id);
  assert.equal(homeFrame.path, "/about");
});

test("what a page showed stays until it has loaded afresh, and goes with the page", () => {
  const c = emptyCanvas("http://localhost:3000");
  const [a, b] = [addPage(c, "http://localhost:3000/a"), addPage(c, "http://localhost:3000/b")];
  const names = c.frames.map((f) => f.name);
  reload(c, a);
  assert.deepEqual(standing(c).map((f) => f.name).slice(0, 2), names, "the old ones keep their places in the document");
  assert.equal(standing(c).length, 3);
  removeArtboard(c, a.id);
  assert.deepEqual(standing(c).map((f) => f.artboard), [b.id]);
});

test("pages that were found through links are there at once the next time", () => {
  const c = emptyCanvas("http://localhost:3000");
  addPage(c, "http://localhost:3000/", false);
  addPage(c, "http://localhost:3000/found", false);
  const kept = keep(c, 1, null);
  assert.deepEqual(kept.found, ["/", "/found"]);
  const next = canvasOf("http://localhost:3000", [], kept);
  assert.deepEqual(next.artboards.map((a) => a.path), ["/", "/found"]);
  assert.deepEqual(keep(next, 1, null).found, ["/"], "one that is not found again is not kept");
});
