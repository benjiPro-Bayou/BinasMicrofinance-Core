import assert from 'node:assert/strict';
import { test } from 'node:test';
import { amount, sides, typed } from './amounts';

test('amounts are written for reading, also very large ones', () => {
  assert.equal(amount('1234567890123456.78'), '1,234,567,890,123,456.78');
  assert.equal(amount('-1000.00'), '-1,000.00');
  assert.equal(amount('500'), '500');
  assert.equal(typed(' 18,000.00'), '18000.00');
});

test('both sides are added without losing a cent', () => {
  assert.deepEqual(sides(['0.10', '0.20'], ['0.30']), { debit: '0.30', credit: '0.30', difference: '0.00', equal: true });
  assert.deepEqual(sides(['900,719,925,474,099,300.01'], ['900719925474099300.02']), { debit: '900,719,925,474,099,300.01', credit: '900,719,925,474,099,300.02', difference: '0.01', equal: false });
  assert.equal(sides([''], ['abc']).equal, false);
  assert.equal(sides(['5'], ['5'], 0).debit, '5');
});
