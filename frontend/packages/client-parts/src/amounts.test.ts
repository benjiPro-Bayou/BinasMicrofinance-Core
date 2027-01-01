import assert from 'node:assert/strict';
import { test } from 'node:test';
import { addAmounts, isZero, less, percentOf, reaches, signedText } from './amounts';

test('amounts are added without losing a cent', () => {
  assert.equal(addAmounts(['0.00', '0.10', '0.20']), '0.30');
  assert.equal(addAmounts(['9007199254740993.01', '0.99']), '9007199254740994.00');
  assert.equal(addAmounts(['100.00', '-250.50']), '-150.50');
});
test('a payment has its sign', () => {
  assert.equal(signedText('1234.50'), '+1,234.50');
  assert.equal(signedText('-20.00'), '-20.00');
  assert.ok(isZero('0.00') && !isZero('0.01'));
});
test('amounts are compared without rounding', () => {
  assert.ok(less('99.99', '100.00') && !less('100', '100.00') && less('-1.00', '0.00'));
  assert.ok(reaches('50.00', '100.00', 50) && !reaches('49.99', '100.00', 50) && reaches('100.01', '100.00', 100));
  assert.equal(percentOf('99.99', '100.00'), 99);
  assert.equal(percentOf('5.00', '0'), 0);
});
