import assert from 'node:assert/strict';
import { test } from 'node:test';
import { readCode, squares, written } from './qr';

test('a code gives back what was written', () => {
  for (const code of [{ institution: 'demo', to: '0001010000017', amount: undefined }, { institution: 'demo', to: 'almaz|&é', amount: '150.50' }]) assert.deepEqual(readCode(written(code)), code);
  assert.ok(squares(written({ institution: 'demo', to: '0001010000017' })).size >= 21);
});
test('another code is none of ours', () => {
  for (const no of ['', 'https://example.org', 'binas-pay%3A1|demo', 'binas-pay%3A1|demo|', 'binas-pay%3A1|demo|x|-5', 'binas-pay%3A1|demo|x|1e9', 'binas-pay%3A1|demo|x|5|more', '%']) assert.equal(readCode(no), null);
});
