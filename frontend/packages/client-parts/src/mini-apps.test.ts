import { test } from 'node:test';
import assert from 'node:assert/strict';
import { originOf, wants } from './mini-apps';

test('only an order is heard from the page of a company', () => {
  assert.equal(wants('{"type":"pay","order":"R-1"}'), 'R-1');
  for (const no of ['', 'x', 'null', '5', '{"type":"pay"}', '{"type":"pay","order":5}', '{"type":"pay","order":"a b"}', '{"type":"pin","order":"R-1"}', `{"type":"pay","order":"${'1'.repeat(41)}"}`, { type: 'pay', order: 'R-1' }]) assert.equal(wants(no), undefined);
});

test('the server of an address', () => {
  assert.equal(originOf('https://rides.example/start?ticket=1'), 'https://rides.example');
  assert.equal(originOf('rides'), '');
});
