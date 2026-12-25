import assert from 'node:assert/strict';
import { test } from 'node:test';
import { needed, needsOf, rhythm } from './words';

test('when a group meets, in words', () => {
  const s = { starts_on: '2026-12-30', time: '14:00', repeats: 'week', every: 1 } as const;
  assert.equal(rhythm(s), 'Every week on Wednesday, 14:00');
  assert.equal(rhythm({ ...s, every: 2 }), 'Every second week on Wednesday, 14:00');
  assert.equal(rhythm({ ...s, repeats: 'day', every: 3 }), 'Every 3 days, 14:00');
  assert.equal(rhythm({ ...s, repeats: 'month', starts_on: '2027-01-13' }), 'Every month on day 13, 14:00');
  assert.equal(rhythm({ ...s, repeats: 'month', starts_on: '2027-01-13', same_weekday: true }), 'Every month on the second Wednesday, 14:00');
  assert.equal(rhythm({ ...s, repeats: 'month', same_weekday: true }), 'Every month on the last Wednesday, 14:00');
});

test('what a new client needs', () => {
  const rules = { version: 1, adult_age: 18, person: ['gender'], company: [], least_person: 2, least_company: 1, owner_share: 25, paper_days: 30, old_level_days: 365, group_least: 3, group_most: 30,
    levels: [{ name: 'Basic', person: ['phone'], company: ['owners'] }, { name: 'Normal', person: ['phone', 'identity'] }] } as const;
  assert.deepEqual(needed(rules as never, 'person'), ['gender', 'phone', 'identity']);
  assert.deepEqual(needed(rules as never, 'company'), ['owners']);
  assert.ok(needsOf('person').includes('family') && !needsOf('person').includes('owners') && !needsOf('company').includes('gender'));
});
