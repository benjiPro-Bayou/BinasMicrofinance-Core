import assert from 'node:assert/strict';
import { test } from 'node:test';
import { build, emptyEntry, fromInput, fromRegistration, gaps, newAddress, newLine, newPaper, partOf, sentLines, spread, toInput, toRegistration, valueAt, type Entry } from './entry';

const file = { id: 'f1', name: 'front.jpg', type: 'image/jpeg' as const, size: 900 };
const marta: Entry = {
  ...emptyEntry(), office: { id: 'o1', name: 'Bole' }, staff: { id: 's1', name: 'Selam Bekele' },
  about: { 'person.first_name': ' Marta ', 'person.last_name': 'Girma', 'person.born_on': '1992-03-14', 'person.middle_name': ' ', 'company.name': 'left from before', mobile: '0911234905', 'work.years': '9', 'work.monthly_income': '24000.00' },
};

test('fields become a record of the contract and come back', () => {
  assert.deepEqual(build({ 'areas.2': 'Kebele 5', 'areas.0': 'Addis Ababa', city: '', current: 'yes', dependent: '' }), { areas: ['Addis Ababa', '', 'Kebele 5'], current: true, dependent: false });
  assert.deepEqual(spread({ person: { first_name: 'Marta', middle_name: undefined }, work: { years: 9, much_cash: false }, areas: ['a', ''] }), { 'person.first_name': 'Marta', 'work.years': '9', 'work.much_cash': '', 'areas.0': 'a', 'areas.1': '' });
});

test('only what somebody wrote is sent', () => {
  const input = toInput(marta, 'ET');
  assert.deepEqual(input.person, { first_name: 'Marta', last_name: 'Girma', born_on: '1992-03-14', citizenship: 'ET' });
  assert.deepEqual([input.company, input.owners, input.addresses, input.family], [undefined, undefined, [], []]);
  assert.deepEqual(input.work, { years: 9, monthly_income: '24000.00' });
  assert.deepEqual(toRegistration(marta, 'c1', 'ET', []).papers, []);
});

test('an address abroad has no areas of this country', () => {
  const home = { ...newAddress(), row: { type: 'home', current: 'yes', 'areas.0': 'Oromia', city: 'Adama' } };
  const abroad = { ...newAddress(), row: { ...home.row, country: 'KE', current: '' } };
  const [a, b] = toInput({ ...marta, addresses: [newAddress(), home, abroad] }, 'ET').addresses!;
  assert.deepEqual([a!.country, a!.areas, a!.current], ['ET', ['Oromia'], true]);
  assert.deepEqual([b!.country, b!.areas, b!.current], ['KE', undefined, false]);
  assert.equal(sentLines([newAddress(), home]).indexOf(home), 0); // the number of the core
});

test('a company has owners and no family', () => {
  const owner = { ...newLine(), row: { name: 'Gebre Tadesse', share: '60' }, client: { id: 'c9', name: 'Gebre Tadesse' } };
  const input = toInput({ ...marta, kind: 'company', owners: [owner], family: [{ ...newLine(), row: { name: 'x' } }] }, 'ET');
  assert.deepEqual([input.person, input.family], [undefined, undefined]);
  assert.deepEqual(input.owners, [{ name: 'Gebre Tadesse', share: '60', id: owner.id, controls: false, client_id: 'c9' }]);
});

test('extra fields: a table with one row has the number of the client', () => {
  const field = (required: boolean) => ({ name: 'size', label: 'Household size', type: 'number' as const, required });
  const tables = [{ id: 't1', name: 'Household', many: false, fields: [field(true)], rows: [] }, { id: 't2', name: 'Shops', many: true, fields: [field(false)], rows: [] }];
  const extra = [{ table: 't1', id: 'x', values: { size: '' } }, { table: 't2', id: 'r1', values: { size: '4' } }, { table: 't2', id: 'r2', values: {} }];
  assert.deepEqual(toRegistration({ ...marta, extra }, 'c1', 'ET', tables).extra, [{ table: 't1', row: 'c1', content: {} }, { table: 't2', row: 'r1', content: { size: '4' } }]);
});

test('a request that was sent back fills the form again', () => {
  const sent = toRegistration({ ...marta, papers: [{ ...newPaper('identity'), row: { type: 'Kebele ID', number: 'AA 12' }, files: [file] }], seen: ['c5'] }, 'c1', 'ET', []);
  const back = fromRegistration(sent, { office: marta.office, staff: marta.staff, files: [file] });
  assert.deepEqual(toRegistration(back, 'c1', 'ET', []), sent);
  assert.equal(back.office?.name, 'Bole');
});

test('a client who is there keeps what the form does not show', () => {
  const e = fromInput({ version: 3, office_id: 'o1', person: { first_name: 'Almaz', last_name: 'Tesfaye', born_on: '1984-08-12', employee_id: 'e1' } }, { employee: { id: 'e1', name: 'Almaz Tesfaye' } });
  const again = toInput(e, 'ET', 3);
  assert.deepEqual([again.version, again.mobile, again.person?.employee_id], [3, undefined, 'e1']);
});

test('what is missing and where a field stands', () => {
  assert.deepEqual(gaps(emptyEntry()).map(([field]) => field), ['office_id', 'person.first_name', 'person.last_name', 'person.born_on']);
  assert.deepEqual(gaps(marta), []);
  assert.deepEqual(['client.person.born_on', 'client.addresses.0.city', 'client.owners', 'papers.0.paper.number', 'extra'].map(partOf), ['general', 'address', 'people', 'papers', 'extra']);
  assert.equal(valueAt({ client: { family: [{ name: 'Mimi' }] } }, 'client.family.0.name'), 'Mimi');
  assert.equal(valueAt({ client: {} }, 'client.family.0.name'), undefined);
});
