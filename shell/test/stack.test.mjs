// Pictures that are put under each other keep every pixel, whatever way their lines are written.
import assert from "node:assert/strict";
import { test } from "node:test";
import zlib from "node:zlib";
import { stack } from "../src/stack.mjs";

const START = Buffer.from("\x89PNG\r\n\x1a\n", "latin1");
const near = (a, b, c) => { const p = a + b - c, [x, y, z] = [a, b, c].map((v) => Math.abs(p - v)); return x <= y && x <= z ? a : y <= z ? b : c; };
const guess = (how, a, b, c) => [0, a, b, (a + b) >> 1, near(a, b, c)][how];
const chunk = (name, body) => { const b = Buffer.concat([Buffer.alloc(4), Buffer.from(name), body, Buffer.alloc(4)]); b.writeUInt32BE(body.length); b.writeUInt32BE(zlib.crc32(b.subarray(4, -4)), b.length - 4); return b; };

/** rows: how each line is written, 0 to 4. */
function png(width, pixels, rows, bytes) {
  const line = width * bytes;
  const raw = Buffer.concat(rows.map((how, y) => Buffer.from([how, ...Array.from({ length: line }, (_, i) => {
    const at = (dx, dy) => (i - dx < 0 || y - dy < 0 ? 0 : pixels[(y - dy) * line + i - dx]);
    return (at(0, 0) - guess(how, at(bytes, 0), at(0, 1), at(bytes, 1))) & 255;
  })])));
  const head = Buffer.from([0, 0, 0, 0, 0, 0, 0, 0, 8, bytes === 4 ? 6 : 2, 0, 0, 0]);
  head.writeUInt32BE(width, 0);
  head.writeUInt32BE(rows.length, 4);
  const data = zlib.deflateSync(raw);
  return Buffer.concat([START, chunk("IHDR", head), chunk("IDAT", data.subarray(0, 9)), chunk("IDAT", data.subarray(9)), chunk("IEND", Buffer.alloc(0))]);
}

function pixelsOf(file, bytes) {
  const data = [];
  let width, height;
  for (let at = 8; at < file.length;) {
    const size = file.readUInt32BE(at);
    const name = file.toString("latin1", at + 4, at + 8);
    const body = file.subarray(at + 8, at + 8 + size);
    assert.equal(file.readUInt32BE(at + 8 + size), zlib.crc32(file.subarray(at + 4, at + 8 + size)));
    if (name === "IHDR") [width, height] = [body.readUInt32BE(0), body.readUInt32BE(4)];
    if (name === "IDAT") data.push(body);
    at += size + 12;
  }
  const raw = zlib.inflateSync(Buffer.concat(data));
  const line = width * bytes;
  const out = Buffer.alloc(line * height);
  for (let y = 0; y < height; y++) for (let i = 0; i < line; i++) {
    const at = (dx, dy) => (i - dx < 0 || y - dy < 0 ? 0 : out[(y - dy) * line + i - dx]);
    out[y * line + i] = raw[y * (line + 1) + 1 + i] + guess(raw[y * (line + 1)], at(bytes, 0), at(0, 1), at(bytes, 1));
  }
  return { width, height, out };
}

test("every way to write a line survives, also at the top of a part", async () => {
  for (const bytes of [3, 4]) {
    const width = 7;
    const parts = [0, 1, 2, 3, 4].map((how) => ({ rows: [how, 4, 2, 3, how], pixels: Buffer.from(Array.from({ length: width * bytes * 5 }, (_, i) => (i * i * 31 + how * 77 + (i >> 3)) & 255)) }));
    const got = pixelsOf(await stack(parts.map((p) => png(width, p.pixels, p.rows, bytes))), bytes);
    assert.deepEqual([got.width, got.height], [width, 25]);
    assert.ok(got.out.equals(Buffer.concat(parts.map((p) => p.pixels))));
  }
});

test("pictures that do not fit together are left alone", async () => {
  const p = (width, bytes) => png(width, Buffer.alloc(width * bytes), [0], bytes);
  assert.equal(await stack([p(3, 4), p(3, 3)]), null);
  assert.equal(await stack([p(3, 4), p(4, 4)]), null);
  assert.equal(await stack([Buffer.from("no picture at all")]), null);
});
