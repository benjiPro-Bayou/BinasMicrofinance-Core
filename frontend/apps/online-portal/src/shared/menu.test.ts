import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';
import { allowed, given, grouped, screens } from './menu';

type Page = { screen?: string; name: string; pages?: Page[] };
const menus = JSON.parse(readFileSync(new URL('../../../../../contracts/menus/menus.json', import.meta.url), 'utf8')) as { menu: string; sections: Page[] }[];
const pagesOf = (menu: string) => { const all: Page[] = []; const walk = (x: Page) => { if (x.screen) all.push(x); x.pages?.forEach(walk); }; menus.find((m) => m.menu === menu)!.sections.forEach(walk); return all; };

test('every page of the menu is there, with its name', () => {
  const online = pagesOf('online-banking');
  assert.deepEqual(online.map((p) => p.screen).sort(), Object.keys(screens).sort());
  assert.deepEqual(Object.fromEntries(online.map((p) => [p.screen, p.name])), given);
});

// What the app has is also here (A9.5), unless the menu builder turns it off.
test('every service of the app is here', () => {
  /** What has another name here, and what only a phone can do. */
  const as: Record<string, string> = { airtime: 'bills', 'send-alias': 'send-here', 'my-qr': 'alias' };
  const onlyPhone = ['scan', 'exchange'];
  const missing = pagesOf('client-app').map((p) => p.screen!).filter((s) => !onlyPhone.includes(s) && !screens[as[s] ?? s]);
  assert.deepEqual(missing, []);
});

test('a page that the menu builder took away stays closed', () => {
  const item = (key: string, screen: string, off?: string) => ({ key, opens: 'screen' as const, name: given[screen]!, icon: 'Wallet', screen, off });
  const menu = { refused: [], items: [{ key: 'a', opens: 'group' as const, name: 'Accounts', icon: 'Wallet', items: [item('b', 'accounts'), item('c', 'statement', 'Closed tonight')] }] };
  assert.equal(grouped(menu)[0]!.items.length, 2);
  for (const [path, yes] of [['/', true], ['/profile', true], ['/accounts', true], ['/accounts/1', true], ['/statements', false], ['/send', false], ['/apply/product/1', false], ['/unknown', false]] as const) assert.equal(allowed(menu, path), yes, path);
});
