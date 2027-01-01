import assert from 'node:assert/strict';
import { createPublicKey, verify, webcrypto } from 'node:crypto';
import test from 'node:test';
import { asn1 } from './asn1';

test('a signature of a browser can be read by everybody', async () => {
  const pair = await webcrypto.subtle.generateKey({ name: 'ECDSA', namedCurve: 'P-256' }, true, ['sign', 'verify']);
  const key = createPublicKey({ key: Buffer.from(await webcrypto.subtle.exportKey('spki', pair.publicKey)), format: 'der', type: 'spki' });
  // Many, because a number that begins with zeros or with a high bit is written in another way.
  for (let n = 0; n < 600; n++) {
    const what = Buffer.from(`text ${n}`);
    const sign = asn1(new Uint8Array(await webcrypto.subtle.sign({ name: 'ECDSA', hash: 'SHA-256' }, pair.privateKey, what)));
    assert.ok(verify('sha256', what, key, sign), `signature ${n}`);
  }
});
