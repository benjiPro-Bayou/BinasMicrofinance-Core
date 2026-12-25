// Invented people, pictures and days. Nobody here is a real person.
import { deflateSync, crc32 } from 'node:zlib';

// The same numbers in every run, so that two runs can be compared.
let seed = 20261123;
export const chance = () => {
  seed = (Math.imul(seed, 1664525) + 1013904223) >>> 0;
  return seed / 2 ** 32;
};
export const between = (from, to) => from + Math.floor(chance() * (to - from + 1));
export const one = (list) => list[between(0, list.length - 1)];

export const plus = (day, days) => new Date(Date.parse(`${day}T00:00:00Z`) + days * 86400000).toISOString().slice(0, 10);
export const isSunday = (day) => new Date(`${day}T00:00:00Z`).getUTCDay() === 0;
export const birr = (n) => (Math.round(n * 100) / 100).toFixed(2);

const women = ['Almaz', 'Tigist', 'Hiwot', 'Meron', 'Selamawit', 'Aster', 'Bethlehem', 'Rahel', 'Lemlem', 'Genet', 'Senait', 'Tsehay', 'Zewditu', 'Mekdes', 'Eden', 'Yeshi'];
const men = ['Dawit', 'Yonas', 'Kebede', 'Girma', 'Tesfaye', 'Mulugeta', 'Haile', 'Bekele', 'Solomon', 'Getachew', 'Abraham', 'Tadesse', 'Worku', 'Fikru', 'Ermias', 'Natnael'];
const fathers = ['Abebe', 'Alemu', 'Assefa', 'Desta', 'Gebre', 'Kassa', 'Lemma', 'Mengistu', 'Negash', 'Tekle', 'Wolde', 'Zeleke', 'Ayele', 'Tadele', 'Mamo', 'Birhanu', 'Shiferaw'];
let count = 0;

// person gives each time another one, half of them women.
export function person() {
  const n = count++;
  const female = n % 2 === 0;
  const names = female ? women : men;
  return {
    first_name: names[(n >> 1) % names.length],
    middle_name: fathers[(n * 5 + (n >> 5)) % fathers.length],
    last_name: fathers[(n * 7 + 3 + (n >> 4)) % fathers.length],
    born_on: `${1962 + (n * 13) % 40}-${String(1 + (n * 7) % 12).padStart(2, '0')}-${String(1 + (n * 11) % 28).padStart(2, '0')}`,
    gender: female ? 'Female' : 'Male',
    citizenship: 'ET',
  };
}
// Numbers that belong to nobody. The test sender refuses the ending 0000 and
// never says how 0001 ended.
let phones = 100;
export const phone = () => `09000${String(phones++).padStart(5, '0')}`;

const part = (name, data) => {
  const body = Buffer.concat([Buffer.from(name), data]);
  const out = Buffer.alloc(body.length + 8);
  out.writeUInt32BE(data.length);
  body.copy(out, 4);
  out.writeUInt32BE(crc32(body), body.length + 4);
  return out;
};

// picture is a drawing in place of a photo: a head and shoulders for a face,
// a line for a signature, a card for a paper. Every one is different.
export function picture(kind) {
  const [wide, high] = kind === 'photo' ? [160, 200] : [240, 150];
  const n = count++;
  const tone = [90 + (n * 37) % 90, 110 + (n * 53) % 80, 150 + (n * 29) % 90];
  const rows = [];
  for (let y = 0; y < high; y++) {
    const row = Buffer.alloc(1 + wide * 3, 255);
    row[0] = 0;
    for (let x = 0; x < wide; x++) {
      const head = (x - 80) ** 2 + (y - 75) ** 2 < 38 ** 2;
      const body = ((x - 80) / 62) ** 2 + ((y - 200) / 78) ** 2 < 1;
      const line = Math.abs(y - 75 - 28 * Math.sin((x + n * 9) / (9 + (n % 7)))) < 2 && x > 25 && x < 215;
      const card = x > 8 && x < 232 && y > 8 && y < 142;
      const text = card && x > 90 && y % 22 < 5 && y > 28 && x < 130 + ((y * 7 + n * 31) % 90);
      let color = [255, 255, 255];
      if (kind === 'photo') color = head ? [150, 105, 75] : body ? tone : [226, 232, 240];
      else if (kind === 'signature') color = line ? [20, 40, 110] : color;
      else if (card) color = text ? [70, 80, 95] : x < 78 && x > 20 && y > 28 && y < 112 ? tone : [235, 241, 250];
      row.set(color, 1 + x * 3);
    }
    rows.push(row);
  }
  const head = Buffer.alloc(13);
  head.writeUInt32BE(wide);
  head.writeUInt32BE(high, 4);
  head.set([8, 2, 0, 0, 0], 8);
  // The number inside makes each file another one.
  return Buffer.concat([Buffer.from('89504e470d0a1a0a', 'hex'), part('IHDR', head), part('tEXt', Buffer.from(`Comment\0sample ${n}`)), part('IDAT', deflateSync(Buffer.concat(rows))), part('IEND', Buffer.alloc(0))]);
}

const notes = [200, 100, 50, 10, 5, 1, 0.5, 0.25, 0.1, 0.05];

// inNotes counts an amount into notes and coins.
export function inNotes(amount) {
  let left = Math.round(Number(amount) * 100);
  const out = {};
  for (const n of notes) {
    const many = Math.floor(left / Math.round(n * 100));
    if (many) out[n < 1 ? n.toFixed(2) : String(n)] = many;
    left -= many * Math.round(n * 100);
  }
  if (left) throw new Error(`${amount} cannot be paid in cash`);
  return out;
}
