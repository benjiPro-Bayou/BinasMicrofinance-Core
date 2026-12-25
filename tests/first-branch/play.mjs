// Plays the first weeks of an institution on a new test copy: staff, products,
// the clients of the old system, new clients, loans, cash, and every night.
//   play.mjs <file for the password> <code of abel> <code of hana>
// The copy begins some weeks ago and its nights wait for a person, see
// new-copy.sh. The names, phones and papers are invented. BINAS_AT is the
// address, usually http://localhost:8080. A live copy is safe from it: there no
// answer holds a code.
import { randomInt } from 'node:crypto';
import { existsSync, readFileSync, writeFileSync } from 'node:fs';
import { setUp } from './setup.mjs';
import { weeks } from './weeks.mjs';

const [secret, abel, hana] = process.argv.slice(2);
if (!hana) throw new Error('play.mjs <file for the password> <code of abel> <code of hana>');
const start = Date.now();
const say = (text) => console.log(`${String(Math.round((Date.now() - start) / 1000)).padStart(5)} s  ${text}`);
if (!existsSync(secret)) writeFileSync(secret, `Coffee-${randomInt(1000, 9999)}-river\n`, { mode: 0o600 });
const list = readFileSync(new URL('../../deploy/environments/sample-watch-list.csv', import.meta.url));
await weeks(await setUp(readFileSync(secret, 'utf8').trim(), { abel, hana }, list, say), say);
