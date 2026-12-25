import assert from "node:assert/strict";
import { test } from "node:test";
import { pictureOf } from "../ui/src/live/pictureOf.ts";

const at = (address: string, ...paths: string[]) => pictureOf(address, paths.map((path) => ({ path })))?.path;

test("the file of a picture on a page", () => {
  assert.equal(at("http://localhost:3000/img/hvar.jpg?v=2", "public/img/hvar.jpg", "public/split.jpg"), "public/img/hvar.jpg");
  assert.equal(at("/assets/hvar-Bq2x9TkL.jpg", "src/hvar.jpg", "src/hvar-old.jpg"), "src/hvar.jpg");
  assert.equal(at("/_next/static/media/hvar.1a2b3c4d.jpg", "public/hvar.jpg"), "public/hvar.jpg");
  assert.equal(at("/_next/image?url=%2Fimg%2Fhvar.jpg&w=640", "public/img/hvar.jpg"), "public/img/hvar.jpg");
  assert.equal(at("/a%20b.png", "a b.png"), "a b.png");
});

test("of several files with one name, the one in the same folders, or none", () => {
  assert.equal(at("/b/logo.svg", "public/a/logo.svg", "public/b/logo.svg"), "public/b/logo.svg");
  assert.equal(at("/x/logo.svg", "a/logo.svg", "b/logo.svg"), undefined);
});

test("what is no file of the project has none", () => {
  assert.equal(at("https://example.com/other.jpg", "hvar.jpg"), undefined);
  assert.equal(at("data:image/png;base64,AAAA", "hvar.jpg"), undefined);
  assert.equal(at("/%zz.jpg", "zz.jpg"), undefined);
  assert.equal(at("", "hvar.jpg"), undefined);
});
