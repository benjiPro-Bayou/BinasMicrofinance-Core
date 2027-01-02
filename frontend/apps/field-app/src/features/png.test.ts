import assert from 'node:assert/strict';
import { test } from 'node:test';
import { inflateSync } from 'node:zlib';
import { signaturePng } from './png';

test('a signature is a picture that others can read, with the line in it', () => {
  const png = Buffer.from(signaturePng([[[0, 0.5], [1, 0.5]]]), 'base64');
  assert.equal(png.subarray(1, 4).toString(), 'PNG');
  const at = png.indexOf('IDAT');
  const dots = inflateSync(png.subarray(at + 4, at + 4 + png.readUInt32BE(at - 4)));
  assert.equal(dots.length, 76 * 240);
  assert.equal(dots[120 * 76 + 40], 0); // black in the middle
  assert.equal(dots[10 * 76 + 40], 255); // white above
});
