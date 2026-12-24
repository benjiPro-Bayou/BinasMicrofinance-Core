import assert from 'node:assert/strict';
import { test } from 'node:test';
import { example, inGroups, room, type Part } from './numbers';

const parts: Part[] = [{ kind: 'office', length: 4 }, { kind: 'product', length: 2 }, { kind: 'running', length: 6 }, { kind: 'check', length: 1 }];

test('the example has the same check digit as the core', () => {
  assert.equal(example({ parts, first: 812, check: 'luhn' }, '2026-12-23').join(''), '0001010008124');
  assert.equal(example({ parts: [{ kind: 'office', length: 3 }, { kind: 'product', length: 2 }, { kind: 'running', length: 7 }, { kind: 'check', length: 1 }], first: 812, check: 'luhn' }, '').join(''), '0010100008126');
  assert.equal(example({ parts: [{ kind: 'office', length: 4 }, { kind: 'date', length: 6 }, { kind: 'running', length: 5 }], first: 412, check: 'none' }, '2026-12-23').join(''), '000123122600412');
  // ISO 7064: the whole number leaves 1 when divided by 97.
  const long = example({ parts: [{ kind: 'fixed', length: 3, text: '900' }, { kind: 'company', length: 6 }, { kind: 'running', length: 5 }, { kind: 'check', length: 2 }], first: 1, check: 'mod97' }, '').join('');
  assert.equal(BigInt(long) % 97n, 1n);
});

test('room and groups', () => {
  assert.equal(room({ parts, first: 1 }), 999_999);
  assert.equal(room({ parts, first: 100_000 }), 900_000);
  assert.equal(inGroups('0001010008124', [4, 2, 6, 1]), '0001 01 000812 4');
  assert.equal(inGroups('000123', [4]), '0001 23');
});
