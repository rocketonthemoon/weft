// Zero-dependency ISO/IEC 18004 QR Code encoder: byte mode, versions 1–10, ECC level M (up to 213 UTF-8 bytes).

export interface QRCode {
  version: number;
  size: number;
  mask: number;
  modules: boolean[][];
  svgPath: string;
}

interface VersionSpec {
  version: number;
  dataCodewords: number;
  ecPerBlock: number;
  /** Data codeword length of each error-correction block (supports unequal blocks in v8–v10). */
  blockData: readonly number[];
  maxBytes: number;
  align: readonly number[];
}

// ISO/IEC 18004 Table 7 & Table 9 for error correction level M (versions 1–10).
// Note: versions 1–9 use an 8-bit byte-mode count; version 10+ uses a 16-bit byte-mode count.
const VERSIONS: readonly VersionSpec[] = [
  { version: 1, dataCodewords: 16, ecPerBlock: 10, blockData: [16], maxBytes: 14, align: [] },
  { version: 2, dataCodewords: 28, ecPerBlock: 16, blockData: [28], maxBytes: 26, align: [6, 18] },
  { version: 3, dataCodewords: 44, ecPerBlock: 26, blockData: [44], maxBytes: 42, align: [6, 22] },
  { version: 4, dataCodewords: 64, ecPerBlock: 18, blockData: [32, 32], maxBytes: 62, align: [6, 26] },
  { version: 5, dataCodewords: 86, ecPerBlock: 24, blockData: [43, 43], maxBytes: 84, align: [6, 30] },
  { version: 6, dataCodewords: 108, ecPerBlock: 16, blockData: [27, 27, 27, 27], maxBytes: 106, align: [6, 34] },
  { version: 7, dataCodewords: 124, ecPerBlock: 18, blockData: [31, 31, 31, 31], maxBytes: 122, align: [6, 22, 38] },
  { version: 8, dataCodewords: 154, ecPerBlock: 22, blockData: [38, 38, 39, 39], maxBytes: 152, align: [6, 24, 42] },
  { version: 9, dataCodewords: 182, ecPerBlock: 22, blockData: [36, 36, 36, 37, 37], maxBytes: 180, align: [6, 26, 46] },
  { version: 10, dataCodewords: 216, ecPerBlock: 26, blockData: [43, 43, 43, 43, 44], maxBytes: 213, align: [6, 28, 50] },
];

// ECC level M format indicator = 00 (ISO/IEC 18004 Table 12).
const ECC_M_FORMAT = 0b00;
const FORMAT_MASK = 0x5412;
const FORMAT_POLY = 0x537;
const VERSION_POLY = 0x1f25;

// GF(256) with primitive polynomial x^8 + x^4 + x^3 + x^2 + 1 (0x11d).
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

function rsGenerator(degree: number): Uint8Array {
  let poly = new Uint8Array([1]);
  for (let i = 0; i < degree; i++) {
    const next = new Uint8Array(poly.length + 1);
    const root = EXP[i];
    for (let j = 0; j < poly.length; j++) {
      next[j] ^= poly[j];
      next[j + 1] ^= gfMul(poly[j], root);
    }
    poly = next;
  }
  return poly;
}

function rsRemainder(data: Uint8Array, ecCount: number): Uint8Array {
  const gen = rsGenerator(ecCount);
  const rem = new Uint8Array(data.length + ecCount);
  rem.set(data);
  for (let i = 0; i < data.length; i++) {
    const factor = rem[i];
    if (factor === 0) continue;
    for (let j = 0; j < gen.length; j++) {
      rem[i + j] ^= gfMul(gen[j], factor);
    }
  }
  return rem.subarray(data.length);
}

function encodeData(bytes: Uint8Array, spec: VersionSpec): number[] {
  const bits: number[] = [];
  const push = (val: number, len: number) => {
    for (let i = len - 1; i >= 0; i--) bits.push((val >>> i) & 1);
  };

  // Byte mode indicator (0100) + character count (8 bits for v1–v9, 16 bits for v10+).
  push(0b0100, 4);
  push(bytes.length, spec.version >= 10 ? 16 : 8);
  for (const b of bytes) push(b, 8);

  const maxBits = spec.dataCodewords * 8;
  // Terminator (up to 4 zero bits).
  const term = Math.min(4, maxBits - bits.length);
  push(0, term);
  // Pad to byte boundary.
  while (bits.length % 8 !== 0) bits.push(0);

  const data: number[] = [];
  for (let i = 0; i < bits.length; i += 8) {
    let byte = 0;
    for (let j = 0; j < 8; j++) byte = (byte << 1) | bits[i + j];
    data.push(byte);
  }
  // Alternate pad codewords 0xec, 0x11.
  let padToggle = 0;
  while (data.length < spec.dataCodewords) {
    data.push(padToggle === 0 ? 0xec : 0x11);
    padToggle ^= 1;
  }

  // Split into ISO-defined blocks (supports unequal sizes), compute EC, interleave.
  const dataBlocks: Uint8Array[] = [];
  const ecBlocks: Uint8Array[] = [];
  let offset = 0;
  for (const len of spec.blockData) {
    const slice = Uint8Array.from(data.slice(offset, offset + len));
    offset += len;
    dataBlocks.push(slice);
    ecBlocks.push(rsRemainder(slice, spec.ecPerBlock));
  }

  const maxBlockLen = Math.max(...spec.blockData);
  const interleaved: number[] = [];
  for (let i = 0; i < maxBlockLen; i++) {
    for (const blk of dataBlocks) {
      if (i < blk.length) interleaved.push(blk[i]);
    }
  }
  for (let i = 0; i < spec.ecPerBlock; i++) {
    for (const blk of ecBlocks) interleaved.push(blk[i]);
  }
  return interleaved;
}

function makeMatrix(size: number) {
  const modules: boolean[][] = Array.from({ length: size }, () => Array<boolean>(size).fill(false));
  const reserved: boolean[][] = Array.from({ length: size }, () => Array<boolean>(size).fill(false));
  const set = (r: number, c: number, dark: boolean, lock = true) => {
    if (r < 0 || r >= size || c < 0 || c >= size) return;
    modules[r][c] = dark;
    if (lock) reserved[r][c] = true;
  };
  return { modules, reserved, set };
}

export function versionBitsForVersion(version: number): number {
  let rem = version << 12;
  for (let i = 17; i >= 12; i--) {
    if ((rem >>> i) & 1) rem ^= VERSION_POLY << (i - 12);
  }
  return (version << 12) | rem;
}

function drawFunctionPatterns(spec: VersionSpec, size: number) {
  const { modules, reserved, set } = makeMatrix(size);

  const finder = (top: number, left: number) => {
    for (let dr = -1; dr <= 7; dr++) {
      for (let dc = -1; dc <= 7; dc++) {
        const inside = dr >= 0 && dr <= 6 && dc >= 0 && dc <= 6;
        const border = dr === 0 || dr === 6 || dc === 0 || dc === 6;
        const center = dr >= 2 && dr <= 4 && dc >= 2 && dc <= 4;
        set(top + dr, left + dc, inside && (border || center));
      }
    }
  };
  finder(0, 0);
  finder(0, size - 7);
  finder(size - 7, 0);

  // Timing patterns.
  for (let i = 8; i < size - 8; i++) {
    const dark = i % 2 === 0;
    if (!reserved[6][i]) set(6, i, dark);
    if (!reserved[i][6]) set(i, 6, dark);
  }

  // Alignment patterns (skip only the three corners overlapping finder patterns).
  for (const ar of spec.align) {
    for (const ac of spec.align) {
      const overlapsFinder = (ar < 9 && ac < 9) || (ar < 9 && ac >= size - 8) || (ar >= size - 8 && ac < 9);
      if (overlapsFinder) continue;
      for (let dr = -2; dr <= 2; dr++) {
        for (let dc = -2; dc <= 2; dc++) {
          const dark = Math.max(Math.abs(dr), Math.abs(dc)) !== 1;
          set(ar + dr, ac + dc, dark);
        }
      }
    }
  }

  // Dark module at (4*v + 9, 8) = (size - 8, 8).
  set(size - 8, 8, true);

  // Reserve format info modules.
  for (let i = 0; i <= 8; i++) {
    if (!reserved[8][i]) set(8, i, false);
    if (!reserved[i][8]) set(i, 8, false);
  }
  for (let i = 0; i < 8; i++) {
    set(8, size - 1 - i, false);
    if (i < 7) set(size - 1 - i, 8, false);
  }

  // Version info blocks (18-bit BCH(18,6)) for versions 7–10.
  if (spec.version >= 7) {
    const bits = versionBitsForVersion(spec.version);
    for (let i = 0; i < 18; i++) {
      const dark = ((bits >>> i) & 1) === 1;
      const a = size - 11 + (i % 3);
      const b = Math.floor(i / 3);
      set(b, a, dark); // top-right (6×3)
      set(a, b, dark); // bottom-left (3×6)
    }
  }

  return { modules, reserved, set };
}

function placeData(modules: boolean[][], reserved: boolean[][], codewords: number[], size: number) {
  let bitIdx = 0;
  const totalBits = codewords.length * 8;
  let up = true;
  for (let right = size - 1; right >= 1; right -= 2) {
    if (right === 6) right = 5;
    for (let step = 0; step < size; step++) {
      const r = up ? size - 1 - step : step;
      for (const offset of [0, 1]) {
        const c = right - offset;
        if (reserved[r][c]) continue;
        let dark = false;
        if (bitIdx < totalBits) {
          dark = ((codewords[bitIdx >>> 3] >>> (7 - (bitIdx & 7))) & 1) === 1;
          bitIdx++;
        }
        modules[r][c] = dark;
      }
    }
    up = !up;
  }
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
    default: return false;
  }
}

export function formatBitsForMask(mask: number): number {
  const data = (ECC_M_FORMAT << 3) | (mask & 7);
  let rem = data << 10;
  for (let i = 14; i >= 10; i--) {
    if ((rem >>> i) & 1) rem ^= FORMAT_POLY << (i - 10);
  }
  return ((data << 10) | rem) ^ FORMAT_MASK;
}

function writeFormatInfo(modules: boolean[][], size: number, mask: number) {
  const bits = formatBitsForMask(mask);
  const bit = (i: number) => ((bits >>> i) & 1) === 1;

  // Top-left copy (MSB=14 -> LSB=0).
  for (let i = 0; i <= 5; i++) modules[8][i] = bit(14 - i);
  modules[8][7] = bit(8);
  modules[8][8] = bit(7);
  modules[7][8] = bit(6);
  for (let i = 0; i <= 5; i++) modules[5 - i][8] = bit(5 - i);

  // Split copy: top-right row 8 (bits 7..0) & bottom-left col 8 (bits 14..8).
  for (let i = 0; i < 8; i++) modules[8][size - 1 - i] = bit(i);
  for (let i = 0; i < 7; i++) modules[size - 1 - i][8] = bit(14 - i);
}

function applyMask(base: boolean[][], reserved: boolean[][], size: number, mask: number): boolean[][] {
  const out = base.map((row) => row.slice());
  for (let r = 0; r < size; r++) {
    for (let c = 0; c < size; c++) {
      if (!reserved[r][c] && maskBit(mask, r, c)) out[r][c] = !out[r][c];
    }
  }
  writeFormatInfo(out, size, mask);
  return out;
}

function penalty(modules: boolean[][], size: number): number {
  let score = 0;

  // N1: runs of 5+ same-color modules in rows and columns.
  for (let r = 0; r < size; r++) {
    let run = 1;
    for (let c = 1; c < size; c++) {
      if (modules[r][c] === modules[r][c - 1]) {
        run++;
      } else {
        if (run >= 5) score += 3 + (run - 5);
        run = 1;
      }
    }
    if (run >= 5) score += 3 + (run - 5);
  }
  for (let c = 0; c < size; c++) {
    let run = 1;
    for (let r = 1; r < size; r++) {
      if (modules[r][c] === modules[r - 1][c]) {
        run++;
      } else {
        if (run >= 5) score += 3 + (run - 5);
        run = 1;
      }
    }
    if (run >= 5) score += 3 + (run - 5);
  }

  // N2: 2x2 blocks of same color.
  for (let r = 0; r < size - 1; r++) {
    for (let c = 0; c < size - 1; c++) {
      const v = modules[r][c];
      if (v === modules[r][c + 1] && v === modules[r + 1][c] && v === modules[r + 1][c + 1]) score += 3;
    }
  }

  // N3: finder-like 1:1:3:1:1 pattern with 4 light modules on either side.
  const matchFinder = (line: boolean[]) => {
    let hits = 0;
    for (let i = 0; i <= line.length - 11; i++) {
      const p1 =
        line[i] && !line[i + 1] && line[i + 2] && line[i + 3] && line[i + 4] && !line[i + 5] && line[i + 6] &&
        !line[i + 7] && !line[i + 8] && !line[i + 9] && !line[i + 10];
      const p2 =
        !line[i] && !line[i + 1] && !line[i + 2] && !line[i + 3] &&
        line[i + 4] && !line[i + 5] && line[i + 6] && line[i + 7] && line[i + 8] && !line[i + 9] && line[i + 10];
      if (p1 || p2) hits++;
    }
    return hits * 40;
  };
  for (let r = 0; r < size; r++) score += matchFinder(modules[r]);
  const col = new Array<boolean>(size);
  for (let c = 0; c < size; c++) {
    for (let r = 0; r < size; r++) col[r] = modules[r][c];
    score += matchFinder(col);
  }

  // N4: dark module ratio deviation from 50%.
  let dark = 0;
  for (let r = 0; r < size; r++) {
    for (let c = 0; c < size; c++) if (modules[r][c]) dark++;
  }
  const pct = (dark * 100) / (size * size);
  const k = Math.floor(Math.abs(pct - 50) / 5);
  score += k * 10;

  return score;
}

function buildSvgPath(modules: boolean[][], size: number): string {
  const parts: string[] = [];
  for (let r = 0; r < size; r++) {
    let c = 0;
    while (c < size) {
      if (!modules[r][c]) {
        c++;
        continue;
      }
      const start = c;
      while (c < size && modules[r][c]) c++;
      parts.push(`M${start} ${r}h${c - start}v1h-${c - start}z`);
    }
  }
  return parts.join("");
}

/** Return an exact integer pixel-per-module rendered size (including 4-module quiet zone on all sides). */
export function qrPixelSize(moduleCount: number, targetPx: number): number {
  const total = moduleCount + 8;
  return Math.max(2, Math.floor(targetPx / total)) * total;
}

/** Encode a UTF-8 string into an ISO/IEC 18004 QR matrix (byte mode, v1–v10, ECC M). */
export function encodeQR(text: string): QRCode {
  if (!text) throw new Error("Cannot encode an empty QR value.");
  const bytes = new TextEncoder().encode(text);
  const spec = VERSIONS.find((v) => bytes.length <= v.maxBytes);
  if (!spec) {
    throw new Error(`QR payload is too long (${bytes.length} bytes; max ${VERSIONS[VERSIONS.length - 1].maxBytes} bytes).`);
  }

  const size = 17 + 4 * spec.version;
  const codewords = encodeData(bytes, spec);
  const { modules: base, reserved } = drawFunctionPatterns(spec, size);
  placeData(base, reserved, codewords, size);

  let bestMask = 0;
  let bestScore = Infinity;
  let bestModules = base;
  for (let mask = 0; mask < 8; mask++) {
    const candidate = applyMask(base, reserved, size, mask);
    const s = penalty(candidate, size);
    if (s < bestScore) {
      bestScore = s;
      bestMask = mask;
      bestModules = candidate;
    }
  }

  return {
    version: spec.version,
    size,
    mask: bestMask,
    modules: bestModules,
    svgPath: buildSvgPath(bestModules, size),
  };
}
