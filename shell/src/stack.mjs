// Puts pictures (PNG) of the same width under each other. The pixels of a long page take hundreds of megabytes, so they are
// never all there at once, and the work is done beside weft's own, which goes on meanwhile.
import { once } from "node:events";
import { promisify } from "node:util";
import zlib from "node:zlib";

const inflate = promisify(zlib.inflate);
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

/** @param {Buffer[]} pngs @returns {Promise<Buffer | null>} null if they are not of one kind */
export async function stack(pngs) {
  const parts = pngs.map(read);
  const [first] = parts;
  const bytes = { 2: 3, 6: 4 }[first?.kind[1]]; // plain colours, with or without see-through
  if (!bytes || first.kind[0] !== 8 || first.kind[4] || parts.some((p) => p?.width !== first.width || !p.kind.equals(first.kind))) return null;
  const out = [];
  const zip = zlib.createDeflate({ level: 4 });
  const ends = once(zip, "end");
  zip.on("data", (b) => out.push(b));
  const line = first.width * bytes + 1;
  for (const p of parts) {
    const raw = await inflate(p.data);
    if (raw.length !== line * p.height) {
      zip.destroy();
      ends.catch(() => {});
      return null;
    }
    alone(raw.subarray(0, line), bytes);
    if (!zip.write(raw)) await once(zip, "drain");
  }
  zip.end();
  await ends;
  const head = Buffer.alloc(13);
  head.writeUInt32BE(first.width, 0);
  head.writeUInt32BE(parts.reduce((n, p) => n + p.height, 0), 4);
  first.kind.copy(head, 8);
  return Buffer.concat([START, chunk("IHDR", head), chunk("IDAT", Buffer.concat(out)), chunk("IEND", Buffer.alloc(0))]);
}
