import type { Locator, Page } from '@playwright/test';
import { newRequestNumber } from '@binas/api-client';
import { change, put, second, send } from '../../../tests/people';
import { expect, phone, test } from '../../../tests/quiet';

const open = (page: Page, path: string) => page.goto(`/office/accounting/${path}`);
const choose = async (page: Page, box: Page | Locator, field: string | RegExp, text: string) => {
  await box.getByRole('combobox', { name: field }).fill(text);
  await page.getByRole('listbox').getByRole('option').filter({ hasText: text }).first().click();
};
/** Each run works in an office where nobody else books. */
const officeOf = async (page: Page, from: number) => {
  const { items } = await (await page.request.get(`/v1/offices?search=B-${from + (Date.now() % 90) + (phone() ? 100 : 0)}`)).json() as { items: { id: string; name: string }[] };
  return items[0]!;
};
const accounts = async (page: Page) => {
  const { items } = await (await page.request.get('/v1/ledger/accounts')).json() as { items: { id: string; code: string }[] };
  return (code: string) => items.find((a) => a.code === code)!.id;
};

test('the books of an office are closed, corrected on the way, and opened again', async ({ page, browser }) => {
  const office = await officeOf(page, 200);
  await open(page, 'closures');
  await page.getByRole('button', { name: 'Close books' }).click();
  await page.getByRole('button', { name: 'Send for approval' }).click();
  await expect(page.getByText('Fill in this field.')).toBeVisible();
  await choose(page, page, /^Office/, office.name);
  await page.getByLabel('Close until').fill('2026-11-30');
  await page.getByLabel('Comment').fill('November');
  const request = await send(page);

  // The second person sends it back, and the form opens with what was sent.
  const other = await browser.newContext({ storageState: second(), baseURL: 'http://127.0.0.1:3101' });
  const said = await other.request.post(`/v1/requests/${request}/answer`, { data: { answer: 'send_back', reason: 'Which year?' }, headers: { 'Request-Number': newRequestNumber(), Origin: 'http://127.0.0.1:3101' } });
  expect(said.status()).toBe(200);
  await other.close();
  await open(page, `to-check/${request}`);
  await page.getByRole('button', { name: 'Correct it' }).click();
  await expect(page.getByLabel('Comment')).toHaveValue('November');
  await expect(page.getByLabel('Close until')).toHaveValue('2026-11-30');
  await choose(page, page, /^Office/, office.name);
  await page.getByLabel('Comment').fill('November 2026');
  await change(page);

  await open(page, 'closures');
  await page.getByRole('searchbox', { name: 'Office name or code' }).fill(office.name);
  const list = page.getByLabel('Closures', { exact: true }).locator('tbody tr').filter({ hasText: office.name });
  await expect(list).toContainText('30 Nov 2026');
  await expect(list).toContainText('November 2026');

  // Nobody books on a closed day.
  const of = await accounts(page);
  const refused = await page.request.post('/v1/ledger/entries', { data: { office_id: office.id, currency: 'ETB', date: '2026-11-30', debit: [{ account_id: of('54200'), amount: '5.00' }], credit: [{ account_id: of('10200'), amount: '5.00' }] }, headers: { 'Request-Number': newRequestNumber(), Origin: 'http://127.0.0.1:3101' } });
  expect(await refused.json()).toMatchObject({ code: 'period_closed' });

  await page.getByRole('button', { name: `Open ${office.name} again` }).click();
  await page.getByLabel('Open again from').fill('2026-11-01');
  await page.getByLabel('Comment').fill('A forgotten bill');
  await change(page);
  await page.reload();
  await page.getByRole('searchbox', { name: 'Office name or code' }).fill(office.name);
  await expect(list).toContainText('31 Oct 2026');

  await page.getByRole('tab', { name: 'Year end' }).click();
  await expect(page.getByText('Every office is closed until the last day')).toBeVisible();
});

test('money that nobody can match gets an owner, and is divided when it is known', async ({ page }) => {
  const office = await officeOf(page, 400);
  const owner = `Owner${Date.now() % 1_000_000}`;
  await put(page, `/employees/${newRequestNumber()}`, { version: 0, first_name: owner, last_name: 'Haile', office_id: office.id, loan_officer: false, joined_on: '2020-01-01', status: 'active' });
  const known = `Transfer ${Date.now() % 1_000_000} without a name`;
  await open(page, 'suspense');
  await page.getByRole('button', { name: 'Add an amount' }).click();
  const form = page.locator('form');
  await choose(page, form, /^Office/, office.name);
  await form.getByLabel('Amount').fill('1,500.00');
  await choose(page, form, /^Where the money lies/, '10200');
  await form.getByLabel('Came on').fill('2026-12-20');
  await choose(page, form, /^Who looks after it/, owner);
  await form.getByLabel('Last day').fill('2027-01-31');
  await form.getByLabel('What is known').fill(known);
  await change(page);

  await page.reload();
  await page.getByRole('searchbox', { name: 'Reference, amount or what is known' }).fill(known);
  await page.getByLabel('Suspense items', { exact: true }).getByRole('link', { name: known }).click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('ETB 1,500.00');
  await choose(page, page, /^Account/, '31100');
  await page.getByLabel('Amount').fill('1000');
  await expect(page.getByText('so 500.00 is still open')).toBeVisible();
  await page.getByRole('button', { name: 'Divide the amount' }).click();
  await choose(page, page, 'Account 2', '22100');
  await page.getByLabel('Amount 2').fill('500');
  await page.getByLabel('What it was').fill('Capital and a loan');
  await change(page, page.locator('form').filter({ hasText: 'Move it to where it belongs' }));
  await page.reload();
  await expect(page.getByText('Matched', { exact: true })).toBeVisible();
  await expect(page.getByText('Capital and a loan')).toBeVisible();
});

test('statements follow the office and the days, and compare them', async ({ page }) => {
  const office = await officeOf(page, 600);
  const of = await accounts(page);
  for (const [date, amount] of [['2026-11-15', '300.00'], ['2026-12-15', '450.00']]) {
    await put(page, '/ledger/entries', { office_id: office.id, currency: 'ETB', date, debit: [{ account_id: of('54200'), amount }], credit: [{ account_id: of('10200'), amount }] }, 'POST');
  }
  const pick = async () => {
    await choose(page, page, 'Office', office.name);
    await page.getByLabel('Compare with').selectOption('One month earlier');
  };
  await open(page, 'income-statement');
  await pick();
  const expense = page.getByLabel('Expense', { exact: true }).getByRole('table');
  await expect(expense.locator('tbody tr')).toContainText('54200 Fuel');
  await expect(expense.locator('tfoot')).toContainText(/450\.00.*300\.00.*150\.00/);
  await expect(page.getByText('One office is not closed until')).toBeVisible();
  await page.getByRole('tab', { name: 'By branch' }).click();
  await expect(page.getByLabel('Result by branch').locator('tbody tr').filter({ hasText: office.name })).toContainText('-450.00');

  await open(page, 'balance-sheet');
  await pick();
  await expect(page.getByLabel('Assets', { exact: true }).getByRole('table').locator('tfoot')).toContainText(/-750\.00.*-300\.00.*-450\.00/);
  await expect(page.getByText('Assets are not equal')).toBeHidden();
  await page.getByRole('tab', { name: 'Cash flow' }).click();
  await expect(page.getByText('Cash at the end')).toBeVisible();

  await open(page, 'trial-balance');
  await pick();
  await expect(page.getByLabel('Trial balance', { exact: true }).locator('tfoot')).toContainText('750.00');
  await open(page, 'suspense?tab=between');
  await expect(page.getByLabel('Money between branches')).toBeVisible();
});
