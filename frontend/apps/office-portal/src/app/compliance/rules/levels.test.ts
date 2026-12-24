import assert from 'node:assert/strict';
import { test } from 'node:test';
import { firstForCompanies, fromsOf, withFroms } from './levels';

const rules = {
  version: 1, adult_age: 18, person: ['gender' as const], company: ['owners' as const], least_person: 1, least_company: 2, owner_share: 25, paper_days: 30, old_level_days: 365, group_least: 5, group_most: 30,
  levels: [
    { name: 'Phone', person: ['phone' as const], most: '30000' },
    { name: 'Identity', person: ['phone' as const, 'identity' as const], company: ['identity' as const] },
    { name: 'Full', person: ['phone' as const, 'identity' as const, 'address' as const], company: ['identity' as const, 'address' as const] },
  ],
};

test('the rules say from which level on something is needed, and come back the same', () => {
  const [person, company] = [fromsOf(rules, 'person'), fromsOf(rules, 'company')];
  assert.deepEqual([person.gender, person.phone, person.identity, person.address, person.email], ['all', '1', '2', '3', '']);
  assert.equal(firstForCompanies(rules), 2);
  const again = withFroms(rules, person, company, 2);
  assert.deepEqual([again.person, again.company], [rules.person, rules.company]);
  assert.deepEqual(again.levels.map((l) => [[...l.person].sort(), l.company && [...l.company].sort()]), rules.levels.map((l) => [[...l.person].sort(), l.company && [...l.company].sort()]));
});

test('a higher level needs what a lower one needs', () => {
  const next = withFroms(rules, { ...fromsOf(rules, 'person'), photo: '2' }, fromsOf(rules, 'company'), 2);
  assert.deepEqual(next.levels.map((l) => l.person.includes('photo')), [false, true, true]);
  assert.equal(next.levels[0]!.most, '30000');
});
