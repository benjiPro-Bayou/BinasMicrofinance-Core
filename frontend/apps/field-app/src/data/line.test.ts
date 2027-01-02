import assert from 'node:assert/strict';
import { test } from 'node:test';
import { No } from '@binas/client-parts';
import { sendAll, type Entry, type Way } from './line';

const entry = (id: string, more: Partial<Entry> = {}): Entry => ({ id, number: `n-${id}`, kind: 'collection', state: 'waits', at: '', title: '', sub: '', method: 'PUT', path: `/x/${id}`, body: { a: id }, files: [], ...more });
function office(start: Entry[], change: Partial<Way> = {}) {
  let list = start;
  const got: string[] = [];
  const books = new Map<string, string>();
  const way: Way = {
    send: async (e) => { got.push(e.id); books.set(e.number, JSON.stringify(e.body)); return null; },
    upload: async (key) => { got.push(`file ${key}`); return `id-${key}`; },
    again: async () => ({ version: 2, now: {} }), known: async () => true, newNumber: () => `fresh-${got.length}`,
    keep: async (e) => { list = list.map((x) => (x.id === e.id ? e : x)); }, ...change,
  };
  return { way, got, books, list: () => list, states: () => list.map((e) => e.state).join() };
}

test('a whole day is sent once and in order, also when the connection breaks at every step', async () => {
  const day = Array.from({ length: 40 }, (_, i) => entry(String(i), i % 5 ? {} : { files: [{ key: `p${i}`, name: 'a.jpg' }], body: { files: [`file:p${i}`] } }));
  const o = office(day);
  const order: string[] = [];
  let step = 0;
  const { send, upload } = o.way;
  // Every third step breaks before the office heard it, and every third one after it booked it.
  const breaks = async <T>(what: () => Promise<T>) => { step++; if (step % 3 === 1) throw new No('no_connection'); const r = await what(); if (step % 3 === 2) throw new No('no_connection'); return r; };
  o.way.send = (e) => breaks(async () => { if (!o.books.has(e.number)) order.push(e.id); return send(e); });
  o.way.upload = (k, n, x) => breaks(() => upload(k, n, x));
  let turns = 0;
  while (await sendAll(o.list, o.way) === 'stopped') assert.ok(++turns < 500);
  assert.deepEqual(order, day.map((e) => e.id));
  assert.equal(o.books.size, 40);
  assert.equal(o.books.get('n-5'), '{"files":["id-p5"]}');
  assert.ok(o.list().every((e) => e.state === 'sent'));
});
test('a no stops only its own entry, and what needs it waits', async () => {
  const o = office([entry('a'), entry('b', { needs: 'a', client: 'c' }), entry('c')]);
  const { send } = o.way;
  o.way.send = async (e) => { if (e.id === 'a') throw new No('field_missing'); return send(e); };
  assert.equal(await sendAll(o.list, o.way), 'done');
  assert.equal(o.states(), 'refused,waits,sent');
  assert.equal(o.list()[0]!.error, 'field_missing');
});
test('a loan for a new client waits until the office said yes to the client', async () => {
  let yes = false;
  const o = office([entry('a', { kind: 'client' }), entry('b', { needs: 'a', client: 'c' })], { known: async () => yes });
  const { send } = o.way;
  o.way.send = async (e) => { await send(e); return 'r'; };
  await sendAll(o.list, o.way);
  assert.equal(o.states(), 'asked,waits');
  yes = true;
  await sendAll(o.list, o.way);
  assert.equal(o.states(), 'asked,asked');
});
test('somebody changed the same record: both changes stay, and a clash is a question', async () => {
  const now = { mobile: '1', email: 'new' };
  const o = office([entry('a', { kind: 'change', seen: { mobile: '1', email: '' }, body: { version: 1, mobile: '2', email: '' } }), entry('b', { kind: 'change', seen: { mobile: '1', email: '' }, body: { version: 1, mobile: '1', email: 'mine' } })], { again: async () => ({ version: 7, now }) });
  const { send } = o.way;
  o.way.send = async (e) => { if (e.body.version !== 7) throw new No('changed_meanwhile'); return send(e); };
  await sendAll(o.list, o.way);
  assert.equal(o.states(), 'sent,clash');
  assert.deepEqual(o.list()[0]!.body, { mobile: '2', email: 'new', version: 7 });
  assert.deepEqual(o.list()[1]!.clashes, [{ at: 'email', mine: 'mine', theirs: 'new' }]);
});
test('two phones note who came: no mark is lost', async () => {
  const members = (x: Record<string, string>) => Object.entries(x).map(([id, came]) => ({ id, came }));
  const o = office([entry('m', { kind: 'meeting', seen: {}, body: { version: 0, members: members({ a: 'present' }) } })], { again: async () => ({ version: 1, now: { b: 'late' } }) });
  const { send } = o.way;
  o.way.send = async (e) => { if (e.body.version !== 1) throw new No('changed_meanwhile'); return send(e); };
  await sendAll(o.list, o.way);
  assert.deepEqual(o.list()[0]!.body, { version: 1, members: members({ b: 'late', a: 'present' }) });
});
test('a phone number that the office shows only in part is never sent back, and a change of it is seen', async () => {
  const seen = { mobile: '+•••11', email: 'a•••@x.com', city: 'A' };
  const o = office([entry('a', { kind: 'change', seen, body: { version: 1, city: 'B' } }), entry('b', { kind: 'change', seen, body: { version: 1, city: 'A', email: 'mine@x.com' } })], { again: async () => ({ version: 7, now: { mobile: '+•••22', email: 'n•••@x.com', city: 'A' } }) });
  const { send } = o.way;
  o.way.send = async (e) => { if (e.body.version !== 7) throw new No('changed_meanwhile'); return send(e); };
  await sendAll(o.list, o.way);
  assert.equal(o.states(), 'sent,clash');
  assert.deepEqual([...o.books.values()].map((b) => JSON.parse(b) as unknown), [{ city: 'B', version: 7 }]);
  assert.deepEqual(o.list()[1]!.clashes, [{ at: 'email', mine: 'mine@x.com', theirs: 'n•••@x.com' }]);
});
