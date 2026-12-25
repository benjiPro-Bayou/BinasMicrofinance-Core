import type { Browser, Page } from '@playwright/test';
import { newRequestNumber } from '@binas/api-client';
import { addPerson, newFamily, open, pick } from '../../../tests/clients';
import { ownBranch } from '../../../tests/limits';
import { accepted, lends, runs } from '../../../tests/loans';
import { approve, change, put, second, send, sendBack } from '../../../tests/people';
import { expect, readable, readableTabs, test } from '../../../tests/quiet';

const home = '/branch/branch-manager';
const get = async <T>(page: Page, path: string) => await (await page.request.get(`/v1${path}`)).json() as T;
const figure = (page: Page, name: string) => page.locator('.figures > *', { hasText: name });
const other = async (browser: Browser) => (await browser.newContext({ storageState: second() })).newPage();

/** Two loan officers who only this test has, in a branch of its own. */
async function officers(page: Page, office_id: string) {
  const both = [], last_name = newFamily();
  for (const first_name of ['Selam', 'Kidist']) {
    const id = newRequestNumber();
    await put(page, `/employees/${id}`, { version: 0, first_name, last_name, office_id, loan_officer: true, joined_on: '2020-01-01', status: 'active' });
    both.push({ id, name: `${first_name} ${last_name}` });
  }
  return both as [{ id: string; name: string }, { id: string; name: string }];
}

test('the overview shows what waits and the figures of the branches', async ({ page }) => {
  await open(page, home);
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Overview');
  for (const name of ['For you', 'About clients', 'About loans', 'My requests']) await expect(figure(page, name)).toContainText(/\d/);
  await expect(figure(page, 'Savings and deposits')).toContainText(/\d\.\d\d/);
  const table = page.getByRole('table', { name: 'Branch by branch' });
  await expect(table.locator('tbody tr')).toHaveCount(10);
  await expect(table).toContainText('All branches');
  await readable(page);
  await page.getByRole('button', { name: /^Show / }).click();
  await expect(table.locator('tbody tr').nth(15)).toBeVisible();
  await figure(page, 'About loans').click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Loans to approve');
});

test('a manager moves clients from one loan officer to another', async ({ page }) => {
  const office = await ownBranch(page, 7);
  const [selam, kidist] = await officers(page, office.id);
  const stays = await addPerson(page, 'Staying', undefined, { office: office.id });
  const goes = await addPerson(page, 'Going', undefined, { office: office.id });
  await open(page, `${home}/move-clients`);
  await pick(page, 'Office', office.name);
  await page.getByLabel('From').selectOption('Nobody');
  await page.getByLabel('To').selectOption(selam.name);
  await page.getByLabel('Reason').fill('Selam starts here');
  for (const c of [stays, goes]) await page.getByLabel(`Move ${c.name}`).check();
  await expect(page.getByText('2 lines chosen')).toBeVisible();
  await readable(page);
  await change(page);

  await open(page, `${home}/loan-officers`);
  await pick(page, 'Office', office.name);
  const row = page.getByRole('row').filter({ hasText: selam.name });
  await expect(row.getByRole('cell').first()).toHaveText('2');
  await readable(page);
  await row.getByRole('link', { name: 'Move clients' }).click();
  await expect(page.getByLabel('From')).toHaveValue(selam.id);
  await page.getByLabel('To').selectOption(kidist.name);
  await page.getByLabel('Reason').fill('Lives near Kidist');
  await page.getByLabel(`Move ${goes.name}`).check();
  const id = await send(page);

  // The second person wants a better reason. The form opens with what was in it.
  await sendBack(id, 'Say who agreed');
  await open(page, `${home}/to-check/${id}`);
  await page.getByRole('button', { name: 'Correct it' }).click();
  await expect(page.getByLabel(`Move ${goes.name}`)).toBeChecked();
  await expect(page.getByLabel(`Move ${stays.name}`)).not.toBeChecked();
  await page.getByLabel('Reason').fill('Lives near Kidist, the client agreed');
  await change(page);
  const now = await get<{ client: { staff?: { id: string } } }>(page, `/clients/${goes.id}`);
  expect(now.client.staff?.id).toBe(kidist.id);
});

test('the credit committee votes and plans its meeting', async ({ page, browser }) => {
  test.slow();
  const l = await lends(page, { committee_above: '20000' });
  const client = await addPerson(page, 'Voted');
  const id = newRequestNumber();
  await put(page, `/loan-applications/${id}`, { version: 0, client_id: client.id, product_id: l.id, officer_id: l.officer, payout_on: '2027-01-15', members: [{ client_id: client.id, amount: '30000', income: '40000', expenses: '9000', purpose: 'Buy stock' }], guarantors: [], security: [], files: [] });
  await put(page, `/loan-applications/${id}/stage`, { version: (await get<{ version: number }>(page, `/loan-applications/${id}`)).version, stage: 'checks', owner_id: l.officer }, 'POST');
  const { version } = await get<{ version: number }>(page, `/loan-applications/${id}`);
  const asked = await page.request.post(`/v1/loan-applications/${id}/committee`, { data: { version, amounts: [{ client_id: client.id, amount: '30000' }], payout_on: '2027-01-15' }, headers: { 'Request-Number': newRequestNumber(), Origin: 'http://127.0.0.1:3101' } });
  expect(asked.status(), await asked.text()).toBe(202);

  const member = await other(browser);
  await open(member, `${home}/committee`);
  await member.getByRole('row').filter({ hasText: client.name }).getByRole('link', { name: 'Vote', exact: true }).click();
  await expect(member.getByRole('heading', { name: 'Your vote' })).toBeVisible();
  await readable(member);
  await member.getByRole('button', { name: 'No', exact: true }).click();
  await expect(member.getByLabel(/^Reason, for no/)).toHaveAccessibleDescription(/\S/);
  await member.getByLabel(/^Reason, for no/).fill('The shop is too young');
  await member.getByRole('button', { name: 'No', exact: true }).click();
  await expect(member.getByText('The shop is too young')).toBeVisible();
  await open(member, `${home}/committee`, 'You voted');
  await expect(member.getByRole('row').filter({ hasText: client.name })).toContainText('0 yes, 1 no, 2 needed');
  await member.context().close();

  await open(page, `${home}/committee`);
  await readableTabs(page);
  await page.getByRole('button', { name: 'New meeting' }).click();
  const place = `Room of ${client.name}`;
  const { business_date } = await get<{ business_date: string }>(page, '/system');
  await page.getByLabel('Day').fill(business_date);
  await page.getByLabel('Place').fill(place);
  await expect(page.getByRole('group', { name: 'Members' }).getByRole('checkbox').first()).toBeChecked();
  await readable(page);
  await approve(await send(page));
  await open(page, `${home}/committee`, 'Meetings');
  const row = page.getByRole('row').filter({ hasText: place });
  await expect(row).toContainText('Planned');
  await row.getByRole('button', { name: 'Change' }).click();
  await page.getByLabel('State').selectOption('Held');
  await page.getByLabel('What was decided').fill('One loan, not agreed');
  await change(page);
  await open(page, `${home}/committee`, 'Meetings');
  await expect(row).toContainText('One loan, not agreed');
});

test('a manager sees which loans are late, what is ready to pay out, and new terms beside the old ones', async ({ page, browser }) => {
  test.slow();
  const ready = await accepted(page);
  const { loan } = await runs(page);
  await open(page, home);
  for (const name of ['Loans to pay out', 'New terms and losses', 'Loans', 'Portfolio at risk']) await expect(figure(page, name).first()).toContainText(/\d/);

  await open(page, `${home}/portfolio-at-risk`);
  await expect(figure(page, 'Late loans')).toContainText(/Of \d+ loans?/);
  await expect(page.getByRole('table', { name: 'Loan officers' })).toContainText('Selam');
  await page.getByRole('button', { name: '31 to 60 days' }).click();
  await expect(page.getByRole('heading', { name: 'Late loans, 31 to 60 days' })).toBeVisible();
  await expect(page.getByText('No loan is late here.')).toBeVisible();
  await readable(page);

  await open(page, `${home}/payouts`);
  await page.getByRole('tab', { name: 'Ready to pay out' }).click();
  await expect(page.getByRole('table', { name: 'Ready to pay out' })).toContainText(ready.almaz.name);
  await readable(page);

  // Twice as long: the client pays more in all.
  const { version } = await get<{ version: number }>(page, `/loans/${loan}`);
  const { business_date: today } = await get<{ business_date: string }>(page, '/jobs');
  const first = new Date(`${today}T00:00:00Z`);
  first.setUTCMonth(first.getUTCMonth() + 1);
  const asked = await page.request.post(`/v1/loans/${loan}/terms`, { data: { version, count: 24, first_on: first.toISOString().slice(0, 10), everything: true, reason: 'The harvest was late', files: [] }, headers: { 'Request-Number': newRequestNumber(), Origin: 'http://127.0.0.1:3101' } });
  expect(asked.status(), await asked.text()).toBe(202);
  const { request_id: id } = await asked.json() as { request_id: string };
  const checker = await other(browser);
  await open(checker, `${home}/new-terms`);
  await checker.getByRole('row').filter({ has: checker.getByRole('link', { name: 'Check' }) }).last().waitFor();
  await open(checker, `${home}/to-check/${id}`);
  const terms = checker.getByRole('region', { name: 'What the new terms do' });
  await expect(terms.getByRole('table', { name: 'Now and then' })).toContainText('24');
  await expect(terms).toContainText(/\d more than now/);
  await readable(checker);
  await checker.context().close();
  await approve(id);
});
