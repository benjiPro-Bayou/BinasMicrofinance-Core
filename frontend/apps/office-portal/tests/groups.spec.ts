import type { Page } from '@playwright/test';
import { newRequestNumber } from '@binas/api-client';
import { addPerson, branch, newFamily, open, pick } from '../../../tests/clients';
import { change, put } from '../../../tests/people';
import { expect, readableTabs, test } from '../../../tests/quiet';

const groups = '/office/back-office/groups';
/** Some people of the same family name, so that a search finds only them. */
async function people(page: Page, ...first: string[]) {
  const family = newFamily();
  const all = [];
  for (const name of first) all.push(await addPerson(page, name, family));
  return { family, all };
}

test('a group gets members, a leader and a meeting plan, and writes down who came', async ({ page }) => {
  test.slow();
  const { family } = await people(page, 'Abel', 'Betty', 'Caleb', 'Dina');
  const name = `Sunrise ${family}`;
  await open(page, groups);
  await page.getByRole('link', { name: 'New group' }).click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('New group'); // the list has a field Office too
  await pick(page, 'Office', 'Bole', /^Bole/);
  await page.getByLabel('Name of the group').fill(name);
  for (const first of ['Abel', 'Betty', 'Caleb']) await pick(page, 'Add a client', `${first} ${family}`);
  await page.getByRole('combobox', { name: `Role of Abel ${family}` }).selectOption('Leader');
  await page.getByLabel('The group has its own meetings').check();
  await page.getByLabel('First meeting').fill('2026-12-10');
  await page.getByLabel('Place').fill('School of Bole');
  await expect(page.getByText(/^Every week on Thursday, 09:00/)).toBeVisible();
  await change(page);

  await open(page, groups);
  await page.getByRole('searchbox', { name: 'Name or number' }).fill(name);
  await page.getByRole('link', { name }).click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText(name);
  const at = new URL(page.url()).pathname;
  const members = page.getByRole('table', { name: 'Members' });
  await expect(members.getByRole('row').filter({ hasText: 'Abel' })).toContainText('Leader');

  // One comes and one goes.
  await pick(page, 'Add a client', `Dina ${family}`);
  await change(page);
  await open(page, at);
  await page.getByRole('button', { name: 'Take out' }).click();
  await page.getByRole('checkbox', { name: `Caleb ${family}` }).check();
  await page.getByLabel('Reason').fill('Moved to another town');
  await change(page);
  await open(page, at);
  await expect(members).toContainText('Dina');
  await expect(members).not.toContainText('Caleb');

  await open(page, at, 'Committee');
  await page.getByRole('button', { name: 'Add a role' }).click();
  const role = page.getByRole('group', { name: 'Role 2' });
  await role.getByRole('combobox', { name: 'Role' }).selectOption('Treasurer');
  await role.getByRole('combobox', { name: 'Member' }).selectOption({ label: `Betty ${family}` });
  await change(page);

  // Most people come, so only the others need a touch.
  await open(page, at, 'Meetings');
  await page.getByText('Who came is not written down yet').getByRole('button').first().click();
  await page.getByRole('group', { name: `How Betty ${family} came` }).getByRole('button', { name: 'Late' }).click();
  await page.getByLabel('Note', { exact: true }).fill('Betty came at ten');
  await change(page);
  await open(page, at, 'Meetings');
  await expect(page.getByRole('table', { name: 'Meetings that took place' })).toContainText('Betty came at ten');

  // The plan goes on from the next meeting, not from one that is over.
  await page.getByRole('button', { name: 'Change', exact: true }).click();
  await expect(page.getByLabel('First meeting')).not.toHaveValue('2026-12-10');
  await page.getByLabel('Time').fill('10:30');
  await change(page);
  await open(page, at, 'Meetings');
  await expect(page.getByText(/10:30/).first()).toBeVisible();
  await readableTabs(page);
});

test('a center has groups, and its meetings stand on the list of the day', async ({ page }) => {
  test.slow();
  const { family, all } = await people(page, 'Aster', 'Belay', 'Chaltu');
  const office_id = await branch(page);
  const group = newRequestNumber(), place = `Hall of ${family}`;
  await put(page, `/groups/${group}`, { version: 0, kind: 'group', name: `Abay ${family}`, office_id, members: all.map((c) => c.id), roles: [] });
  await open(page, '/office/back-office/centers/new');
  await pick(page, 'Office', 'Bole', /^Bole/);
  await page.getByLabel('Name of the center').fill(`Center ${family}`);
  await pick(page, 'Add a group', family, new RegExp(family));
  await page.getByLabel('The center has its own meetings').check();
  await page.getByLabel('First meeting').fill('2027-01-05');
  await page.getByLabel('Place').fill(place);
  await change(page);

  await open(page, groups, 'Meetings of a day');
  await page.getByLabel('Day', { exact: true }).fill('2027-01-05');
  const line = page.getByRole('table', { name: /^Meetings on Tuesday/ }).getByRole('row').filter({ hasText: place });
  await expect(line).toContainText(`Center ${family}`);
  await line.getByRole('link', { name: `Abay ${family}` }).click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText(`Abay ${family}`);
  await page.getByRole('main').getByRole('link', { name: `Center ${family}` }).first().click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText(`Center ${family}`);
  await expect(page.getByRole('table', { name: 'Groups' })).toContainText(`Abay ${family}`);
  await readableTabs(page);
});
