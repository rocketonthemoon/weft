// Puts pictures (PNG) of the same width under each other. The pixels of a long page take hundreds of megabytes, so they are
// never all there at once, and the work is done beside weft's own, which goes on meanwhile.
import { promisify } from "node:util";
import zlib from "node:zlib";

const deflate = promisify(zlib.deflateRaw);
const LEVEL = 5;
const START = Buffer.from("\x89PNG\r\n\x1a\n", "latin1");

function read(png) {
  if (!png.subarray(0, 8).equals(START)) return null;
  let head;
  const data = [];
  for (let at = 8; at + 12 <= png.length;) {
    const size = png.readUInt32BE(at);
    const name = png.toString("latin1", at + 4, at + 8);
    const body = png.subarray(at + 8, at + 8 + size);
    if (name === "IHDR") head = body;
    else if (name === "IDAT") data.push(body);
    else if (name === "PLTE" || name === "tRNS") return null;
    at += size + 12;
  }
  return head && data.length ? { width: head.readUInt32BE(0), height: head.readUInt32BE(4), kind: head.subarray(8, 13), data: Buffer.concat(data) } : null;
}

const chunk = (name, body) => {
  const out = Buffer.alloc(body.length + 12);
  out.writeUInt32BE(body.length, 0);
  out.write(name, 4, "latin1");
  body.copy(out, 8);
  out.writeUInt32BE(zlib.crc32(out.subarray(4, body.length + 8)), body.length + 8);
  return out;
};

/** A line can be written as the difference to the one above. The first of a picture has none above; here it gets one. */
function alone(row, bytes) {
  if (row[0] === 2) row[0] = 0;
  else if (row[0] === 4) row[0] = 1;
  else if (row[0] === 3) {
    for (let i = 1 + bytes; i < row.length; i++) row[i] += row[i - bytes] >> 1;
    row[0] = 0;
  }
}

const BASE = 65521;
/** The checksum of two pieces one after the other, from the checksum of each. size: of the second. */
function joined(one, two, size) {
  const [a, b, c, d] = [one & 0xffff, one >>> 16, two & 0xffff, two >>> 16];
  return (((b + d + (size % BASE) * (a + BASE - 1)) % BASE) * 0x10000 + ((a + c + BASE - 1) % BASE)) >>> 0;
}
/** The checksum of data after its start was changed from was to now. */
function mended(sum, was, now, size) {
  let [a, b] = [sum & 0xffff, sum >>> 16];
  for (let i = 0; i < was.length; i++) {
    const d = now[i] - was[i];
    if (!d) continue;
    a = (a + d + BASE) % BASE;
    b = (b + (((size - i) % BASE) * ((d + BASE) % BASE))) % BASE;
  }
  return (b * 0x10000 + a) >>> 0;
}

const PIECE = 8 << 20; // what one thread packs at a time
const BACK = 32 << 10; // how far back a packed piece may point
const MAX_DEFLATE = 2; // leave headroom on Node's 4-thread libuv pool for file I/O
let activeDeflate = 0;
const deflateWaiters = [];
function runDeflate(buf, opts) {
  return new Promise((resolve, reject) => {
    const start = () => {
      activeDeflate++;
      deflate(buf, opts).then(resolve, reject).finally(() => {
        activeDeflate--;
        deflateWaiters.shift()?.();
      });
    };
    if (activeDeflate < MAX_DEFLATE) start();
    else deflateWaiters.push(start);
  });
}

/**
 * Puts pictures under each other that come one after the other: the next is asked for while the last one is packed.
 * @param {number} count
 * @param {(i: number) => Promise<Buffer>} get
 * @returns {Promise<Buffer | null>} null if they are not of one kind
 */
export async function stack(count, get) {
  const out = [];
  let [first, bytes, height, sum, end] = [null, 0, 0, 1, null];
  const pack = async (png) => {
    const p = read(png);
    first ??= p;
    bytes ||= { 2: 3, 6: 4 }[p?.kind[1]]; // plain colours, with or without see-through
    if (!p || !bytes || p.kind[0] !== 8 || p.kind[4] || p.width !== first.width || !p.kind.equals(first.kind)) return false;
    const line = p.width * bytes + 1;
    const raw = Buffer.allocUnsafe(line * p.height);
    let was = null;
    const pieces = [];
    const before = end; // the pieces point back into what comes before them, as if they were packed in one go
    const go = () => {
      const at = pieces.length * PIECE;
      const dictionary = at ? raw.subarray(at - BACK, at) : before;
      const piece = runDeflate(raw.subarray(at, at + PIECE), { level: LEVEL, finishFlush: zlib.constants.Z_SYNC_FLUSH, ...(dictionary && { dictionary }) });
      piece.catch(() => {}); // it is waited for below
      pieces.push(piece);
    };
    // Each piece is packed as soon as it is unpacked.
    let size = 0;
    const unzip = zlib.createInflate({ chunkSize: 4 << 20 });
    unzip.end(p.data);
    for await (const some of unzip) {
      if (size + some.length > raw.length) return false;
      some.copy(raw, size);
      size += some.length;
      if (!was && size >= line) {
        was = Buffer.from(raw.subarray(0, line));
        alone(raw.subarray(0, line), bytes);
      }
      while (was && size >= (pieces.length + 1) * PIECE) go();
    }
    if (size !== raw.length) return false;
    if (pieces.length * PIECE < size) go();
    // Its checksum is known already: it is read from the picture, and only the first line changed since.
    sum = joined(sum, mended(p.data.readUInt32BE(p.data.length - 4), was, raw.subarray(0, line), size), size);
    height += p.height;
    end = Buffer.from(raw.subarray(-BACK));
    out.push(...await Promise.all(pieces));
    return true;
  };
  let packed = Promise.resolve(true);
  for (let i = 0; i < count; i++) {
    const next = get(i);
    next.catch(() => {}); // it is waited for below
    if (!await packed) { await next.catch(() => {}); return null; }
    packed = pack(await next);
    packed.catch(() => {});
  }
  if (!await packed) return null;
  const head = Buffer.alloc(13);
  head.writeUInt32BE(first.width, 0);
  head.writeUInt32BE(height, 4);
  first.kind.copy(head, 8);
  const ihdr = chunk("IHDR", head);
  const last = Buffer.from([3, 0, 0, 0, 0, 0]); // an empty block that says it is the last, and the checksum
  last.writeUInt32BE(sum, 2);
  let idatLen = 2 + last.length;
  for (let i = 0; i < out.length; i++) idatLen += out[i].length;
  const iend = chunk("IEND", Buffer.alloc(0));
  const result = Buffer.allocUnsafe(START.length + ihdr.length + idatLen + 12 + iend.length);
  let offset = 0;
  START.copy(result, offset); offset += START.length;
  ihdr.copy(result, offset); offset += ihdr.length;
  result.writeUInt32BE(idatLen, offset); offset += 4;
  const crcStart = offset;
  result.write("IDAT", offset, "latin1"); offset += 4;
  result[offset++] = 0x78;
  result[offset++] = 0x5e;
  for (let i = 0; i < out.length; i++) {
    out[i].copy(result, offset);
    offset += out[i].length;
    out[i] = null;
  }
  last.copy(result, offset); offset += last.length;
  result.writeUInt32BE(zlib.crc32(result.subarray(crcStart, offset)), offset); offset += 4;
  iend.copy(result, offset);
  return result;
}
