import assert from 'node:assert/strict';
import { test } from 'node:test';
import { above, every, rateFor, signaturesFor, time, worth } from './words';

test('amounts are compared as they are written', () => {
  assert.equal(above('10,000.01', '10000'), true);
  assert.equal(above('10000', '10000.00'), false);
  assert.equal(above('9', '10'), false);
  assert.equal(above('words', '1'), false);
});

test('how many must sign', () => {
  const who = (id: string, kind: 'person' | 'group' = 'person') => ({ id, name: id, number: id, kind });
  const of = (kind: 'person' | 'group', people: string[], signing: 'any' | 'two' | 'all', all_above?: string) =>
    ({ account: { client: who('owner', kind) } as never, people: people.map((id) => ({ client: who(id), role: 'signer' as const, from_on: '2026-01-01' })), signing, all_above });
  assert.equal(signaturesFor(of('person', ['b', 'c'], 'any')), 1);
  assert.equal(signaturesFor(of('person', ['b', 'c'], 'two')), 2);
  assert.equal(signaturesFor(of('person', ['b', 'c'], 'all')), 3);
  assert.equal(signaturesFor(of('person', [], 'two')), 1);
  assert.equal(signaturesFor(of('group', ['b', 'c'], 'all')), 2);
  assert.equal(signaturesFor(of('person', ['b', 'c'], 'any', '1000'), '1,000.50'), 3);
});

test('times in words', () => {
  assert.equal(time(1, 'months'), '1 month');
  assert.equal(every(0, 'days'), 'Once');
  assert.equal(every(1, 'weeks'), 'Every week');
  assert.equal(every(3, 'months'), 'Every 3 months');
});

test('the interest of a chart', () => {
  const chart = [{ term_from: 1, term_to: 5, amount_from: '0', rate: '8' }, { term_from: 6, amount_from: '0', amount_to: '50000', rate: '9' }, { term_from: 6, amount_from: '50000.01', rate: '10' }];
  assert.equal(rateFor(chart, 5, '100'), '8');
  assert.equal(rateFor(chart, 6, '50,000'), '9');
  assert.equal(rateFor(chart, 12, '60000'), '10');
  assert.equal(rateFor(chart, 0, '60000'), undefined);
});

test('what shares are worth, to the cent', () => {
  assert.equal(worth('100.00', 25), '2500.00');
  assert.equal(worth('0.35', '3'), '1.05');
  assert.equal(worth('100', '7'), '700');
  assert.equal(worth('100.00', '2.5'), undefined);
  assert.equal(worth('100.00', ''), undefined);
});
