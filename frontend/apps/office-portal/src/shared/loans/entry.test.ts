import assert from 'node:assert/strict';
import { test } from 'node:test';
import { emptyEntry, fromInput, newMember, partOf, toInput, withMembers, type Entry } from './entry';

const [a, b] = [{ id: 'a', name: 'Almaz' }, { id: 'b', name: 'Betty' }];
const entry: Entry = {
  ...emptyEntry('2026-12-28'), kind: 'group', client: { id: 'g', name: 'Abeba' }, officer: { id: 'o', name: 'Selam' }, product: 'p', count: '12',
  members: [{ ...newMember(a), amount: '10,000.50', income: '30 000' }, { ...newMember(b), takes: false, amount: '5' }], guarantors: [{ client: b, amount: '1,000', relationship: 'Family', answer: 'yes' }], security: [{ owner: a, item: 'x', amount: '7' }],
};

test('only members who take a loan are sent, with amounts as the core writes them', () => {
  const sent = toInput(entry, 3);
  assert.deepEqual(sent.members, [{ client_id: 'a', amount: '10000.50', purpose: undefined, income: '30000', expenses: undefined, other_loans: undefined, bureau_agreed_on: undefined, bureau_asked_on: undefined, bureau_says: undefined }]);
  assert.deepEqual([sent.version, sent.count, sent.rate, sent.first_on, sent.note], [3, 12, undefined, undefined, undefined]);
});

test('what was sent comes back into the form', () => {
  const sent = toInput(entry, 0);
  const back = fromInput(sent, 'group', new Map([a, b, entry.client!].map((c) => [c.id, c])), entry.officer, []);
  assert.deepEqual(toInput(back, 0), sent);
  // Somebody who was left out stays left out, and an amount stays.
  const all = withMembers(back, [a, b]);
  assert.deepEqual(all.map((m) => [m.client.name, m.takes, m.amount]), [['Almaz', true, '10000.50'], ['Betty', false, '']]);
  assert.deepEqual(withMembers(emptyEntry(''), [a, b]).every((m) => m.takes), true);
});

test('each problem of the core has a place in the form', () => {
  assert.deepEqual(['client_id', 'members.2.amount', 'security.0.item_id', 'files', 'amounts'].map(partOf), ['client', 'terms', 'security', 'more', 'review']);
});
