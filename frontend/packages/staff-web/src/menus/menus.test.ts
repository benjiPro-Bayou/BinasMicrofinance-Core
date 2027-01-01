import assert from 'node:assert/strict';
import { test } from 'node:test';
import { readable } from '@binas/ui-web/color';
import type { Workspace } from '@binas/ui-web';
import { otherPortals, portalOf, portals, shownMenus } from './index';

const all = Object.values(portals);
const work = all.flatMap((p) => p.menus);
const pagesOf = (menus: Workspace[]) => menus.flatMap((w) => w.sections.flatMap((s) => s.pages));
const pages = work.flatMap((w) => pagesOf([w]).map((p) => ({ workspace: w, ...p })));
const paths = (menus: Workspace[]) => pagesOf(menus).map((p) => p.path);

test('every page has its own address, under its workspace', () => {
  assert.equal(new Set(work.map((w) => w.id)).size, work.length);
  assert.equal(new Set(pages.map((p) => p.path)).size, pages.length);
  for (const p of pages) assert.match(p.path, new RegExp(`^/${p.workspace.id}(/[a-z0-9-]+)?$`));
});

test('white words can be read on the color of every workspace', () => {
  for (const w of work) assert.ok(readable(w.color), w.name);
});

test('a page is shown to those who may see something on it', () => {
  assert.deepEqual(paths(shownMenus('office', true, { 'organisation.office.view': 'see' })), ['/back-office/to-check', '/administration', '/administration/offices', '/administration/to-check']);
  assert.deepEqual(paths(shownMenus('branch', true, {})), ['/teller', '/teller/to-check']);
  assert.deepEqual(paths(shownMenus('branch', true, { 'cash.counter.view': 'both' })), ['/teller', '/teller/cash-count', '/teller/to-accept', '/teller/vault-requests', '/teller/teller-to-teller', '/teller/to-check', '/teller/end-of-day']);
  assert.deepEqual(shownMenus('branch', true, { 'reports.report.view': 'see' }).map((w) => w.id), ['teller', 'supervisor', 'branch-manager']);
});

test('live shows only finished pages', () => {
  for (const p of all) {
    const live = pagesOf(shownMenus(p.id, true));
    assert.ok(live.length > 0 && live.every((x) => !x.waits));
  }
});

test('the switch offers another portal only to those who have work there', () => {
  assert.deepEqual(otherPortals('branch', true, {}), []);
  assert.deepEqual(otherPortals('branch', true, { 'organisation.office.view': 'see' }).map((p) => [p.base, p.menus.map((w) => w.id)]), [['/office', ['administration']]]);
  assert.deepEqual(otherPortals('office', false, {}).map((p) => p.menus.map((w) => w.id)), [['teller', 'branch-manager']]);
});

test('a page is found in its portal', () => {
  assert.equal(portalOf('/administration/offices/x')?.id, 'office');
  assert.equal(portalOf('/branch-manager')?.id, 'branch');
  assert.equal(portalOf('/tellers'), undefined);
});
