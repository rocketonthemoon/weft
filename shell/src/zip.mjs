// Writes a ZIP. Small, because it only has to write ordinary files.
import { crc32, deflateRawSync } from "node:zlib";

/** @param {{ name: string, data: Buffer }[]} files */
export function zip(files, when = new Date()) {
  const time = (when.getHours() << 11) | (when.getMinutes() << 5) | (when.getSeconds() >> 1);
  const date = ((when.getFullYear() - 1980) << 9) | ((when.getMonth() + 1) << 5) | when.getDate();
  const out = [];
  const list = [];
  let at = 0;
  for (const f of files) {
    const name = Buffer.from(f.name, "utf8");
    const small = deflateRawSync(f.data);
    const packed = small.length < f.data.length;
    const data = packed ? small : f.data;
    const h = Buffer.alloc(26);
    h.writeUInt16LE(20, 0);
    h.writeUInt16LE(0x800, 2); // names are UTF-8
    h.writeUInt16LE(packed ? 8 : 0, 4);
    h.writeUInt16LE(time, 6);
    h.writeUInt16LE(date, 8);
    h.writeUInt32LE(crc32(f.data), 10);
    h.writeUInt32LE(data.length, 14);
    h.writeUInt32LE(f.data.length, 18);
    h.writeUInt16LE(name.length, 22);
    out.push(Buffer.from("PK\x03\x04", "latin1"), h, name, data);
    const tail = Buffer.alloc(14);
    tail.writeUInt32LE(at, 10);
    list.push(Buffer.from("PK\x01\x02\x14\x00", "latin1"), h, tail, name);
    at += 30 + name.length + data.length;
  }
  const size = list.reduce((n, b) => n + b.length, 0);
  const end = Buffer.alloc(22);
  end.write("PK\x05\x06", "latin1");
  end.writeUInt16LE(files.length, 8);
  end.writeUInt16LE(files.length, 10);
  end.writeUInt32LE(size, 12);
  end.writeUInt32LE(at, 16);
  return Buffer.concat([...out, ...list, end]);
}
