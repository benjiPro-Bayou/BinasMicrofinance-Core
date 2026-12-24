import assert from 'node:assert/strict';
import { test } from 'node:test';
import { contrast, readable } from './color';
import { findPlace, searchMenu, type Workspace } from './menu';

const icon = null as never;
const menus: Workspace[] = [
  { id: 'administration', name: 'Administration', color: '#27507F', sections: [
    { name: 'Home', icon, pages: [{ name: 'Home', path: '/administration' }] },
    { name: 'Organization', icon, pages: [{ name: 'Offices', path: '/administration/offices' }, { name: 'Office limits', path: '/administration/office-limits' }, { name: 'All', path: '/administration/organization' }] },
  ] },
  { id: 'accounting', name: 'Accounting', color: '#3538A5', sections: [
    { name: 'Ledger', icon, pages: [{ name: 'Chart of accounts', path: '/accounting/chart' }, { name: 'Rules', path: '/accounting/rules' }] },
  ] },
];

test('a page below another page belongs to it', () => {
  assert.equal(findPlace(menus, '/administration/offices/42/edit')?.page.name, 'Offices');
  assert.equal(findPlace(menus, '/administration')?.page.name, 'Home');
  assert.equal(findPlace(menus, '/administration/office-limits')?.page.name, 'Office limits');
  assert.equal(findPlace(menus, '/accountingx'), undefined);
});

test('the search needs every word and puts names that start with it first', () => {
  assert.deepEqual(searchMenu(menus, 'off').map((r) => r.name), ['Offices', 'Office limits']);
  assert.deepEqual(searchMenu(menus, ' accounts CHART ').map((r) => r.path), ['/accounting/chart']);
  assert.deepEqual(searchMenu(menus, 'all org').map((r) => r.name), ['All organization']);
  assert.deepEqual(searchMenu(menus, '  '), []);
  assert.deepEqual(searchMenu(menus, 'zebra'), []);
});

test('a main color must carry white words', () => {
  assert.equal(contrast('#000000', '#ffffff'), 21);
  assert.ok(readable('#1D4ED8'));
  assert.ok(!readable('#E07B00'));
  assert.ok(!readable('blue'));
});
