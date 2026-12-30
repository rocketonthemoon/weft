import assert from "node:assert/strict";
import { test } from "node:test";
import { encodeQR, formatBitsForMask } from "../ui/src/live/qr.ts";

const VERSIONS = [
  { version: 1, size: 21, dataCodewords: 16, ecPerBlock: 10, blocks: 1, maxBytes: 14, align: [] as number[] },
  { version: 2, size: 25, dataCodewords: 28, ecPerBlock: 16, blocks: 1, maxBytes: 26, align: [6, 18] },
  { version: 3, size: 29, dataCodewords: 44, ecPerBlock: 26, blocks: 1, maxBytes: 42, align: [6, 22] },
  { version: 4, size: 33, dataCodewords: 64, ecPerBlock: 18, blocks: 2, maxBytes: 62, align: [6, 26] },
  { version: 5, size: 37, dataCodewords: 86, ecPerBlock: 24, blocks: 2, maxBytes: 84, align: [6, 30] },
  { version: 6, size: 41, dataCodewords: 108, ecPerBlock: 16, blocks: 4, maxBytes: 106, align: [6, 34] },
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

function bchRemainder(bits: number): number {
  let rem = bits;
  for (let i = 14; i >= 10; i--) {
    if ((rem >>> i) & 1) rem ^= 0x537 << (i - 10);
  }
  return rem;
}

function isReserved(size: number, align: number[], r: number, c: number): boolean {
  if (r <= 8 && c <= 8) return true;
  if (r <= 8 && c >= size - 8) return true;
  if (r >= size - 8 && c <= 8) return true;
  if (r === 6 || c === 6) return true;
  if (align.length === 2) {
    const [a0, a1] = align;
    for (const ar of [a0, a1]) {
      for (const ac of [a0, a1]) {
        if ((ar === a0 && ac === a0) || (ar === a0 && ac === a1) || (ar === a1 && ac === a0)) continue;
        if (Math.abs(r - ar) <= 2 && Math.abs(c - ac) <= 2) return true;
      }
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
        if (isReserved(qr.size, spec.align, r, c)) continue;
        const raw = qr.modules[r][c] !== maskBit(qr.mask, r, c);
        bits.push(raw ? 1 : 0);
      }
    }
    up = !up;
  }

  const totalCodewords = spec.dataCodewords + spec.ecPerBlock * spec.blocks;
  const codewords: number[] = [];
  for (let i = 0; i < totalCodewords; i++) {
    let b = 0;
    for (let j = 0; j < 8; j++) b = (b << 1) | bits[i * 8 + j];
    codewords.push(b);
  }

  const blockLen = spec.dataCodewords / spec.blocks;
  const dataBlocks: number[][] = Array.from({ length: spec.blocks }, () => []);
  const ecBlocks: number[][] = Array.from({ length: spec.blocks }, () => []);
  let idx = 0;
  for (let i = 0; i < blockLen; i++) {
    for (let b = 0; b < spec.blocks; b++) dataBlocks[b].push(codewords[idx++]);
  }
  for (let i = 0; i < spec.ecPerBlock; i++) {
    for (let b = 0; b < spec.blocks; b++) ecBlocks[b].push(codewords[idx++]);
  }

  let syndromesOk = true;
  for (let b = 0; b < spec.blocks; b++) {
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
  const count = read(4, 8);
  const out = new Uint8Array(count);
  for (let i = 0; i < count; i++) out[i] = read(12 + i * 8, 8);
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

test("encodes versions 1–6 with valid finder, timing, alignment, format, and RS syndromes", () => {
  for (const spec of VERSIONS) {
    const sample = `v${spec.version}-` + "a".repeat(spec.maxBytes - 3);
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

    // Timing patterns.
    for (let i = 8; i < spec.size - 8; i++) {
      assert.equal(qr.modules[6][i], i % 2 === 0);
      assert.equal(qr.modules[i][6], i % 2 === 0);
    }

    // Alignment pattern center for v2–v6.
    if (spec.align.length === 2) {
      const a = spec.align[1];
      assert.equal(qr.modules[a][a], true);
      assert.equal(qr.modules[a - 1][a - 1], false);
      assert.equal(qr.modules[a - 2][a - 2], true);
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
    assert.equal(bchRemainder(unmasked), 0, "BCH(15,5) format check must be 0");
    assert.equal((unmasked >>> 13) & 3, 0, "ECC level must be M (00)");
    assert.equal((unmasked >>> 10) & 7, qr.mask);

    // Full decode + Reed-Solomon syndrome verification.
    const decoded = decodeBytePayload(qr);
    assert.equal(decoded.syndromesOk, true, `RS syndrome must be zero for v${spec.version}`);
    assert.equal(decoded.text, sample);
  }
});

test("encodes realistic Tailscale fragment pairing URL deterministically", () => {
  const url = "https://rocket-macbook.tail12345.ts.net/#code=K7M4-P9Q2";
  const a = encodeQR(url);
  const b = encodeQR(url);
  assert.deepEqual(a, b);
  assert.ok(a.version >= 4 && a.version <= 6);
  assert.match(a.svgPath, /^(M\d+ \d+h\d+v1h-\d+z)+$/);
  const decoded = decodeBytePayload(a);
  assert.equal(decoded.syndromesOk, true);
  assert.equal(decoded.text, url);
});

test("rejects empty input and payloads exceeding 106 UTF-8 bytes", () => {
  assert.throws(() => encodeQR(""), /empty/i);
  assert.throws(() => encodeQR("x".repeat(107)), /too long/i);
  assert.throws(() => encodeQR("é".repeat(54)), /too long/i); // 108 UTF-8 bytes
});
