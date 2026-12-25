import assert from 'node:assert/strict';
import { test } from 'node:test';
import { amount, change, isNothing, minus, payable, plus, sides, typed, worth } from './amounts';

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

test('notes and coins are added without losing a cent', () => {
  assert.equal(worth({ 200: 15, 50: 1, '0.05': 3 }), '3,050.15');
  assert.equal(worth({}), '0.00');
  assert.equal(worth({ 1000: 2 }, 0), '2,000');
  assert.equal(minus('2,000.00', '2000.50'), '-0.50');
  assert.equal(minus('2000.50', '2000.5'), '0.00');
  assert.equal(payable('6688.32', '0.05'), '6,688.35');
  assert.equal(payable('6688.30', '0.05'), '6,688.30');
  assert.equal(payable('6688.32'), '6,688.32');
  assert.ok(isNothing('0.00') && !isNothing('-0.05'));
});

test('amounts below zero are compared too', () => {
  assert.equal(change('-10.00', '5.50'), '-15.50');
  assert.equal(change('1200.00', '-300.25'), '1,500.25');
  assert.equal(change('7', '7'), '0');
  assert.equal(plus('100.00', '-30.10', '5.00'), '74.90');
});
