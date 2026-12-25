// Pictures that are put under each other keep every pixel, whatever way their lines are written.
import assert from "node:assert/strict";
import { test } from "node:test";
import zlib from "node:zlib";
import { stack } from "../src/stack.mjs";

const START = Buffer.from("\x89PNG\r\n\x1a\n", "latin1");
const near = (a, b, c) => { const p = a + b - c, [x, y, z] = [a, b, c].map((v) => Math.abs(p - v)); return x <= y && x <= z ? a : y <= z ? b : c; };
const guess = (how, a, b, c) => [0, a, b, (a + b) >> 1, near(a, b, c)][how];
const chunk = (name, body) => { const b = Buffer.concat([Buffer.alloc(4), Buffer.from(name), body, Buffer.alloc(4)]); b.writeUInt32BE(body.length); b.writeUInt32BE(zlib.crc32(b.subarray(4, -4)), b.length - 4); return b; };

const put = (list) => stack(list.length, async (i) => list[i]);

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
    const got = pixelsOf(await put(parts.map((p) => png(width, p.pixels, p.rows, bytes))), bytes);
    assert.deepEqual([got.width, got.height], [width, 25]);
    assert.ok(got.out.equals(Buffer.concat(parts.map((p) => p.pixels))));
  }
});

test("pictures that do not fit together are left alone", async () => {
  const p = (width, bytes) => png(width, Buffer.alloc(width * bytes), [0], bytes);
  assert.equal(await put([p(3, 4), p(3, 3)]), null);
  assert.equal(await put([p(3, 4), p(4, 4)]), null);
  assert.equal(await put([Buffer.from("no picture at all")]), null);
});

test("a part that is packed in many pieces is one picture, and the next is asked for meanwhile", async () => {
  // Each part is larger than what one thread packs at a time. The lines are as they are, so the test need not work them out.
  const [width, height, bytes] = [3000, 1000, 3];
  const line = width * bytes + 1;
  const parts = [1, 2, 3].map((k) => {
    const raw = Buffer.alloc(line * height);
    for (let i = 0, s = k; i < raw.length; i += 4) { s = (s * 48271) % 2147483647; raw.writeUInt32LE(i % 40000 < 12000 ? s : i >> 9, Math.min(i, raw.length - 4)); }
    for (let y = 0; y < height; y++) raw[y * line] = 0;
    return raw;
  });
  const head = Buffer.from([0, 0, 0, 0, 0, 0, 0, 0, 8, 2, 0, 0, 0]);
  head.writeUInt32BE(width, 0);
  head.writeUInt32BE(height, 4);
  const files = parts.map((raw) => Buffer.concat([START, chunk("IHDR", head), chunk("IDAT", zlib.deflateSync(raw, { level: 1 })), chunk("IEND", Buffer.alloc(0))]));
  let [open, most] = [0, 0];
  const out = await stack(3, async (i) => { most = Math.max(most, ++open); await new Promise((r) => setTimeout(r, 5)); open--; return files[i]; });
  assert.equal(most, 1, "one after the other");
  const data = [];
  for (let at = 8; at < out.length;) { const n = out.readUInt32BE(at); if (out.toString("latin1", at + 4, at + 8) === "IDAT") data.push(out.subarray(at + 8, at + 8 + n)); at += n + 12; }
  assert.ok(zlib.inflateSync(Buffer.concat(data)).equals(Buffer.concat(parts))); // it also checks the checksum
});

test("what breaks off or is damaged gives no half picture", async () => {
  const p = png(3, Buffer.alloc(9), [0], 3);
  await assert.rejects(stack(3, async (i) => { if (i === 1) throw new Error("the page is gone"); return p; }), /the page is gone/);
  const bad = Buffer.from(p);
  bad[45] ^= 0xff; // in the packed pixels
  await assert.rejects(put([p, bad]));
});
