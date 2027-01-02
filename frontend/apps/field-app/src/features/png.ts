import { base64 } from '../data/seal';

export type Point = [x: number, y: number];
const WIDE = 600;
const HIGH = 240;
const u32 = (n: number) => [n >>> 24, (n >>> 16) & 255, (n >>> 8) & 255, n & 255];
function crc(data: number[] | Uint8Array): number {
  let c = ~0;
  for (const b of data) { c ^= b; for (let i = 0; i < 8; i++) c = (c >>> 1) ^ (c & 1 ? 0xedb88320 : 0); }
  return ~c >>> 0;
}
const part = (name: string, data: number[] | Uint8Array) => { const body = [...name].map((x) => x.charCodeAt(0)).concat(...[Array.from(data)]); return [...u32(data.length), ...body, ...u32(crc(body))]; };
/** A signature as a picture in black and white. Points go from 0 to 1. It is small enough to need no packing. */
export function signaturePng(strokes: Point[][]): string {
  const row = WIDE / 8 + 1;
  const dots = new Uint8Array(row * HIGH).fill(255);
  for (let y = 0; y < HIGH; y++) dots[y * row] = 0; // no filter
  const dot = (x: number, y: number) => { if (x >= 0 && y >= 0 && x < WIDE && y < HIGH) dots[y * row + 1 + (x >> 3)]! &= ~(128 >> (x & 7)); };
  const pen = (x: number, y: number) => { for (let dx = -2; dx <= 2; dx++) for (let dy = -2; dy <= 2; dy++) if (dx * dx + dy * dy <= 5) dot(Math.round(x) + dx, Math.round(y) + dy); };
  for (const s of strokes) for (const [i, [x, y]] of s.entries()) {
    const [fx, fy] = s[i - 1] ?? [x, y];
    const steps = Math.max(1, Math.ceil(Math.hypot((x - fx) * WIDE, (y - fy) * HIGH)));
    for (let k = 0; k <= steps; k++) pen((fx + ((x - fx) * k) / steps) * (WIDE - 1), (fy + ((y - fy) * k) / steps) * (HIGH - 1));
  }
  let a = 1; let b = 0;
  for (const d of dots) { a = (a + d) % 65521; b = (b + a) % 65521; }
  const size = dots.length;
  const packed = [0x78, 1, 1, size & 255, size >> 8, ~size & 255, (~size >> 8) & 255, ...dots, ...u32(((b << 16) | a) >>> 0)];
  return base64(Uint8Array.from([137, 80, 78, 71, 13, 10, 26, 10, ...part('IHDR', [...u32(WIDE), ...u32(HIGH), 1, 0, 0, 0, 0]), ...part('IDAT', packed), ...part('IEND', [])]));
}
