import assert from 'node:assert/strict';
import { test } from 'node:test';
import { samePortal } from './same-portal';

test('after the sign in only a page of this portal opens', () => {
  assert.equal(samePortal('/teller/deposit'), '/teller/deposit');
  for (const to of [undefined, ['/teller', '/x'], '//evil.example', 'https://evil.example', '/\\evil.example', '/sign-in/forgot', '/teller?x=1']) assert.equal(samePortal(to), '/');
});
