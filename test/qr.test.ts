import assert from "node:assert/strict";
import { test } from "node:test";
import { encodeQR, formatBitsForMask, qrPixelSize, versionBitsForVersion } from "../ui/src/live/qr.ts";

const VERSIONS = [
  { version: 1, size: 21, dataCodewords: 16, ecPerBlock: 10, blockData: [16], maxBytes: 14, align: [] as number[] },
  { version: 2, size: 25, dataCodewords: 28, ecPerBlock: 16, blockData: [28], maxBytes: 26, align: [6, 18] },
  { version: 3, size: 29, dataCodewords: 44, ecPerBlock: 26, blockData: [44], maxBytes: 42, align: [6, 22] },
  { version: 4, size: 33, dataCodewords: 64, ecPerBlock: 18, blockData: [32, 32], maxBytes: 62, align: [6, 26] },
  { version: 5, size: 37, dataCodewords: 86, ecPerBlock: 24, blockData: [43, 43], maxBytes: 84, align: [6, 30] },
  { version: 6, size: 41, dataCodewords: 108, ecPerBlock: 16, blockData: [27, 27, 27, 27], maxBytes: 106, align: [6, 34] },
  { version: 7, size: 45, dataCodewords: 124, ecPerBlock: 18, blockData: [31, 31, 31, 31], maxBytes: 122, align: [6, 22, 38] },
  { version: 8, size: 49, dataCodewords: 154, ecPerBlock: 22, blockData: [38, 38, 39, 39], maxBytes: 152, align: [6, 24, 42] },
  { version: 9, size: 53, dataCodewords: 182, ecPerBlock: 22, blockData: [36, 36, 36, 37, 37], maxBytes: 180, align: [6, 26, 46] },
  { version: 10, size: 57, dataCodewords: 216, ecPerBlock: 26, blockData: [43, 43, 43, 43, 44], maxBytes: 213, align: [6, 28, 50] },
];

// Independent GF(256) helpers for Reed-Solomon syndrome verification.
const EXP = new Uint8Array(512);
const LOG = new Uint8Array(256);
{
  let x = 1;
  for (let i = 0; i < 255; i++) {
    EXP[i] = x;
    LOG[x] = i;
    x <<= 1;
    if (x & 0x100) x ^= 0x11d;
  }
  for (let i = 255; i < 512; i++) EXP[i] = EXP[i - 255];
}
const gfMul = (a: number, b: number) => (a === 0 || b === 0 ? 0 : EXP[LOG[a] + LOG[b]]);

function rsSyndromeZero(block: number[], ecCount: number): boolean {
  for (let i = 0; i < ecCount; i++) {
    const root = EXP[i];
    let acc = 0;
    for (const coef of block) acc = gfMul(acc, root) ^ coef;
    if (acc !== 0) return false;
  }
  return true;
}

function bchRemainder(bits: number, startBit: number, stopBit: number, poly: number): number {
  let rem = bits;
  for (let i = startBit; i >= stopBit; i--) {
    if ((rem >>> i) & 1) rem ^= poly << (i - stopBit);
  }
  return rem;
}

function isReserved(version: number, size: number, align: number[], r: number, c: number): boolean {
  if (r <= 8 && c <= 8) return true;
  if (r <= 8 && c >= size - 8) return true;
  if (r >= size - 8 && c <= 8) return true;
  if (r === 6 || c === 6) return true;
  if (version >= 7) {
    if (r < 6 && c >= size - 11 && c <= size - 9) return true;
    if (c < 6 && r >= size - 11 && r <= size - 9) return true;
  }
  for (const ar of align) {
    for (const ac of align) {
      const overlapsFinder = (ar < 9 && ac < 9) || (ar < 9 && ac >= size - 8) || (ar >= size - 8 && ac < 9);
      if (overlapsFinder) continue;
      if (Math.abs(r - ar) <= 2 && Math.abs(c - ac) <= 2) return true;
    }
  }
  return false;
}

function maskBit(mask: number, r: number, c: number): boolean {
  switch (mask) {
    case 0: return (r + c) % 2 === 0;
    case 1: return r % 2 === 0;
    case 2: return c % 3 === 0;
    case 3: return (r + c) % 3 === 0;
    case 4: return (Math.floor(r / 2) + Math.floor(c / 3)) % 2 === 0;
    case 5: return ((r * c) % 2) + ((r * c) % 3) === 0;
    case 6: return (((r * c) % 2) + ((r * c) % 3)) % 2 === 0;
    case 7: return (((r + c) % 2) + ((r * c) % 3)) % 2 === 0;
    default: throw new Error(`bad mask ${mask}`);
  }
}

function decodeBytePayload(qr: ReturnType<typeof encodeQR>): { text: string; syndromesOk: boolean } {
  const spec = VERSIONS.find((v) => v.version === qr.version)!;
  const bits: number[] = [];
  let up = true;
  for (let right = qr.size - 1; right >= 1; right -= 2) {
    if (right === 6) right = 5;
    for (let step = 0; step < qr.size; step++) {
      const r = up ? qr.size - 1 - step : step;
      for (const offset of [0, 1]) {
        const c = right - offset;
        if (isReserved(qr.version, qr.size, spec.align, r, c)) continue;
        const raw = qr.modules[r][c] !== maskBit(qr.mask, r, c);
        bits.push(raw ? 1 : 0);
      }
    }
    up = !up;
  }

  const totalCodewords = spec.dataCodewords + spec.ecPerBlock * spec.blockData.length;
  const codewords: number[] = [];
  for (let i = 0; i < totalCodewords; i++) {
    let b = 0;
    for (let j = 0; j < 8; j++) b = (b << 1) | bits[i * 8 + j];
    codewords.push(b);
  }

  const dataBlocks: number[][] = spec.blockData.map(() => []);
  const ecBlocks: number[][] = spec.blockData.map(() => []);
  const maxBlockLen = Math.max(...spec.blockData);
  let idx = 0;
  for (let i = 0; i < maxBlockLen; i++) {
    for (let b = 0; b < spec.blockData.length; b++) {
      if (i < spec.blockData[b]) dataBlocks[b].push(codewords[idx++]);
    }
  }
  for (let i = 0; i < spec.ecPerBlock; i++) {
    for (let b = 0; b < spec.blockData.length; b++) ecBlocks[b].push(codewords[idx++]);
  }

  let syndromesOk = true;
  for (let b = 0; b < spec.blockData.length; b++) {
    if (!rsSyndromeZero([...dataBlocks[b], ...ecBlocks[b]], spec.ecPerBlock)) syndromesOk = false;
  }

  const dataStream = dataBlocks.flat();
  const dataBits: number[] = [];
  for (const byte of dataStream) {
    for (let i = 7; i >= 0; i--) dataBits.push((byte >>> i) & 1);
  }
  const read = (pos: number, len: number) => {
    let v = 0;
    for (let i = 0; i < len; i++) v = (v << 1) | dataBits[pos + i];
    return v;
  };
  assert.equal(read(0, 4), 0b0100, "mode must be byte (0100)");
  const countBits = qr.version >= 10 ? 16 : 8;
  const count = read(4, countBits);
  const out = new Uint8Array(count);
  for (let i = 0; i < count; i++) out[i] = read(4 + countBits + i * 8, 8);
  return { text: new TextDecoder().decode(out), syndromesOk };
}

function assertFinder(modules: boolean[][], top: number, left: number) {
  for (let r = 0; r < 7; r++) {
    for (let c = 0; c < 7; c++) {
      const expect = r === 0 || r === 6 || c === 0 || c === 6 || (r >= 2 && r <= 4 && c >= 2 && c <= 4);
      assert.equal(modules[top + r][left + c], expect, `finder mismatch at (${top + r},${left + c})`);
    }
  }
}

test("encodes versions 1–10 with valid finder, timing, alignment, format, version info, and RS syndromes", () => {
  for (const spec of VERSIONS) {
    const sample = `v${spec.version}-` + "a".repeat(spec.maxBytes - `v${spec.version}-`.length);
    assert.equal(sample.length, spec.maxBytes);
    const qr = encodeQR(sample);
    assert.equal(qr.version, spec.version);
    assert.equal(qr.size, spec.size);
    assert.equal(qr.modules.length, spec.size);

    // Finder patterns.
    assertFinder(qr.modules, 0, 0);
    assertFinder(qr.modules, 0, spec.size - 7);
    assertFinder(qr.modules, spec.size - 7, 0);

    // Dark module.
    assert.equal(qr.modules[spec.size - 8][8], true);

    // Alignment patterns (including timing-overlapping ones for v7–v10).
    for (const ar of spec.align) {
      for (const ac of spec.align) {
        const overlapsFinder = (ar < 9 && ac < 9) || (ar < 9 && ac >= spec.size - 8) || (ar >= spec.size - 8 && ac < 9);
        if (overlapsFinder) continue;
        assert.equal(qr.modules[ar][ac], true, `align center (${ar},${ac})`);
        assert.equal(qr.modules[ar - 1][ac - 1], false, `align ring (${ar},${ac})`);
        assert.equal(qr.modules[ar - 2][ac - 2], true, `align border (${ar},${ac})`);
      }
    }

    // Format info BCH check & ECC M bits (00).
    const readBit = (r: number, c: number) => (qr.modules[r][c] ? 1 : 0);
    let fmt = 0;
    for (let i = 0; i <= 5; i++) fmt = (fmt << 1) | readBit(8, i);
    fmt = (fmt << 1) | readBit(8, 7);
    fmt = (fmt << 1) | readBit(8, 8);
    fmt = (fmt << 1) | readBit(7, 8);
    for (let i = 5; i >= 0; i--) fmt = (fmt << 1) | readBit(i, 8);
    assert.equal(fmt, formatBitsForMask(qr.mask));
    const unmasked = fmt ^ 0x5412;
    assert.equal(bchRemainder(unmasked, 14, 10, 0x537), 0, "BCH(15,5) format check must be 0");
    assert.equal((unmasked >>> 13) & 3, 0, "ECC level must be M (00)");
    assert.equal((unmasked >>> 10) & 7, qr.mask);

    // Version info BCH(18,6) check for v7–v10.
    if (spec.version >= 7) {
      let verTR = 0;
      let verBL = 0;
      for (let i = 0; i < 18; i++) {
        const a = spec.size - 11 + (i % 3);
        const b = Math.floor(i / 3);
        verTR |= readBit(b, a) << i;
        verBL |= readBit(a, b) << i;
      }
      assert.equal(verTR, versionBitsForVersion(spec.version));
      assert.equal(verBL, versionBitsForVersion(spec.version));
      assert.equal(bchRemainder(verTR, 17, 12, 0x1f25), 0, `BCH(18,6) version check must be 0 for v${spec.version}`);
      assert.equal((verTR >>> 12) & 0x3f, spec.version);
    }

    // Full decode + Reed-Solomon syndrome verification.
    const decoded = decodeBytePayload(qr);
    assert.equal(decoded.syndromesOk, true, `RS syndrome must be zero for v${spec.version}`);
    assert.equal(decoded.text, sample);
  }
});

test("encodes realistic short and very long Tailscale fragment pairing URLs deterministically", () => {
  const shortUrl = "https://rocket-macbook.tail12345.ts.net/#code=K7M4-P9Q2";
  const a = encodeQR(shortUrl);
  const b = encodeQR(shortUrl);
  assert.deepEqual(a, b);
  assert.ok(a.version >= 4 && a.version <= 6);
  assert.match(a.svgPath, /^(M\d+ \d+h\d+v1h-\d+z)+$/);
  const decodedShort = decodeBytePayload(a);
  assert.equal(decodedShort.syndromesOk, true);
  assert.equal(decodedShort.text, shortUrl);

  const longUrl = "https://very-long-development-macbook-pro-hostname.organization-engineering-tailnet.ts.net:8443/#code=K7M4-P9Q2";
  assert.ok(longUrl.length > 106 && longUrl.length <= 213);
  const longQR = encodeQR(longUrl);
  assert.ok(longQR.version >= 7 && longQR.version <= 10);
  const decodedLong = decodeBytePayload(longQR);
  assert.equal(decodedLong.syndromesOk, true);
  assert.equal(decodedLong.text, longUrl);
});

test("computes integer pixel-per-module QR render size including 4-module quiet zone", () => {
  assert.equal(qrPixelSize(41, 148), 147); // 49 * 3px
  assert.equal(qrPixelSize(41, 136), 98);  // 49 * 2px
  assert.equal(qrPixelSize(29, 148), 148); // 37 * 4px
  assert.equal(qrPixelSize(57, 136), 130); // 65 * 2px
});

test("rejects empty input and payloads exceeding 213 UTF-8 bytes", () => {
  assert.throws(() => encodeQR(""), /empty/i);
  assert.throws(() => encodeQR("x".repeat(214)), /too long/i);
  assert.throws(() => encodeQR("é".repeat(107)), /too long/i); // 214 UTF-8 bytes
});
