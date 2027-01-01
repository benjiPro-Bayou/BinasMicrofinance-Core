import assert from 'node:assert/strict';
import { test } from 'node:test';
import { against, earlier, whole } from './periods';

test('the end of a month stays the end of a month', () => {
  assert.equal(earlier('2026-12-31', 1), '2026-11-30');
  assert.equal(earlier('2026-02-28', 1), '2026-01-31');
  assert.equal(earlier('2028-02-29', 12), '2027-02-28');
  assert.equal(earlier('2026-01-15', 1), '2025-12-15');
  assert.equal(earlier('2026-03-30', 1), '2026-02-28');
});

test('a period is compared with the one before it', () => {
  const of = { from: '2026-12-01', until: '2026-12-24' };
  assert.equal(against('nothing', of, of), undefined);
  assert.deepEqual(against('month', of, of), { from: '2026-11-01', until: '2026-11-24' });
  assert.deepEqual(against('year', of, of), { from: '2025-12-01', until: '2025-12-24' });
  assert.deepEqual(against('own', of, { from: '2026-07-08', until: '2026-08-08' }), { from: '2026-07-08', until: '2026-08-08' });
});

test('a year that is still typed is no day', () => {
  assert.ok(whole('2026-12-24') && !whole('0002-12-24') && !whole(''));
});
