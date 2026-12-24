import assert from 'node:assert/strict';
import { test } from 'node:test';
import { readable } from '@binas/ui-web/color';
import { menus, shownMenus } from './menus';

const pages = menus.flatMap((w) => w.sections.flatMap((s) => s.pages.map((p) => ({ workspace: w, ...p }))));

test('every page has its own address, under its workspace', () => {
  assert.equal(new Set(pages.map((p) => p.path)).size, pages.length);
  for (const p of pages) assert.match(p.path, new RegExp(`^/${p.workspace.id}(/[a-z0-9-]+)?$`));
});

test('white words can be read on the color of every workspace', () => {
  for (const w of menus) assert.ok(readable(w.color), w.name);
});

test('a page is shown to those who may see something on it', () => {
  const paths = (rights: Record<string, string>) => shownMenus(true, rights).flatMap((w) => w.sections.flatMap((s) => s.pages.map((p) => p.path)));
  assert.deepEqual(paths({ 'organisation.office.view': 'see' }), ['/back-office/to-check', '/administration', '/administration/offices', '/administration/to-check']);
});

test('live shows only finished pages', () => {
  const live = shownMenus(true).flatMap((w) => w.sections.flatMap((s) => s.pages));
  assert.ok(live.length > 0 && live.every((p) => !p.waits));
});
