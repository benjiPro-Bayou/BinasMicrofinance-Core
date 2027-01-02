// Plays the first weeks of an institution on a new test copy: staff, products,
// the clients of the old system, new clients, loans, cash, and every night.
//   play.mjs <file for the password> <code of abel> <code of hana>
// The copy begins some weeks ago and its nights wait for a person, see
// new-copy.sh. The names, phones and papers are invented. BINAS_AT is the
// address, usually http://localhost:8080. A live copy is safe from it: there no
// answer holds a code.
import { randomInt } from 'node:crypto';
import { existsSync, readFileSync, writeFileSync } from 'node:fs';
import { dirname } from 'node:path';
import { setUp } from './setup.mjs';
import { weeks } from './weeks.mjs';

const [secret, abel, hana] = process.argv.slice(2);
if (!hana) throw new Error('play.mjs <file for the password> <code of abel> <code of hana>');
const start = Date.now();
const say = (text) => console.log(`${String(Math.round((Date.now() - start) / 1000)).padStart(5)} s  ${text}`);
if (!existsSync(secret)) writeFileSync(secret, `Coffee-${randomInt(1000, 9999)}-river\n`, { mode: 0o600 });
const list = readFileSync(new URL('../../deploy/environments/sample-watch-list.csv', import.meta.url));
const s = await setUp(readFileSync(secret, 'utf8').trim(), { abel, hana }, list, say);
await weeks(s, say);
// What a client writes to join the app. Staff see these numbers only in part.
const clients = [];
for (const c of s.forTheApp) {
  const { items } = await s.abel.read(`/accounts?kind=savings&search=${encodeURIComponent(`${c.first} ${c.last}`)}&limit=5`);
  clients.push(`${items[0].number}  ${c.first}  ${c.last}  ${c.mobile}`);
}
writeFileSync(`${dirname(secret)}/clients-for-the-app`, `${clients.join('\n')}\n`, { mode: 0o600 });
