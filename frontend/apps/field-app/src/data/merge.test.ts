import assert from 'node:assert/strict';
import { test } from 'node:test';
import { choose, merge } from './merge';

const base = { mobile: '0911', email: '', person: { first_name: 'Hanna', profession: 'Trader' }, addresses: [{ city: 'Bole' }] };
test('what only one side changed is kept from both', () => {
  const r = merge(base, { ...base, mobile: '0922', person: { ...base.person, profession: 'Tailor' } }, { ...base, email: 'a@b.c', person: { ...base.person, first_name: 'Hana' } });
  assert.deepEqual(r, { merged: { mobile: '0922', email: 'a@b.c', person: { first_name: 'Hana', profession: 'Tailor' }, addresses: [{ city: 'Bole' }] }, clashes: [] });
});
test('the same thing changed twice is a question, and both answers work', () => {
  const r = merge(base, { ...base, person: { ...base.person, profession: 'Tailor' } }, { ...base, person: { ...base.person, profession: 'Baker' } });
  assert.deepEqual(r.clashes, [{ at: 'person.profession', mine: 'Tailor', theirs: 'Baker' }]);
  const at = (mine: boolean) => (choose(r.merged, r.clashes[0]!, mine) as typeof base).person.profession;
  assert.deepEqual([at(true), at(false)], ['Tailor', 'Baker']);
});
test('the same change on both sides, and nothing beside empty, are no question', () => {
  assert.deepEqual(merge(base, { ...base, mobile: '1', email: undefined }, { ...base, mobile: '1' }).clashes, []);
});
test('something taken away on the phone goes', () => {
  assert.equal('mobile' in merge(base, { ...base, mobile: undefined }, base).merged, false);
});
