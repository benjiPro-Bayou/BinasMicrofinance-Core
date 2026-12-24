import assert from 'node:assert/strict';
import { test } from 'node:test';
import { filled, smsSize } from './sms';

test('an SMS has the same parts here and in the message program', () => {
  assert.deepEqual(smsSize('a'.repeat(160)), { letters: 160, parts: 1 });
  assert.deepEqual(smsSize('a'.repeat(161)), { letters: 161, parts: 2 });
  assert.deepEqual(smsSize('a'.repeat(307)), { letters: 307, parts: 3 });
  assert.deepEqual(smsSize('€'.repeat(80)), { letters: 160, parts: 1 });
  assert.deepEqual(smsSize('ሰ'.repeat(70)), { letters: 70, parts: 1 });
  assert.deepEqual(smsSize('ሰ'.repeat(71)), { letters: 71, parts: 2 });
  assert.deepEqual(smsSize(`${'a'.repeat(69)}ê`), { letters: 70, parts: 1 });
});

test('a field without a sample stays readable', () => {
  assert.equal(filled('[code] and [other]', [{ name: 'code', sample: '1' }]), '1 and [other]');
});
