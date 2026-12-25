import type { Locator, Page } from '@playwright/test';
import { newRequestNumber } from '@binas/api-client';
import { change, put, second, send } from '../../../tests/people';
import { expect, phone, test } from '../../../tests/quiet';

const base = 'http://127.0.0.1:3101';
const headers = () => ({ 'Request-Number': newRequestNumber(), Origin: base });
const open = (page: Page, path = '') => page.goto(`/office/accounting/partner-matching${path}`);
const choose = async (page: Page, box: Page | Locator, field: string | RegExp, text: string) => {
  await box.getByRole('combobox', { name: field }).fill(text);
  await page.getByRole('listbox').getByRole('option').filter({ hasText: text }).first().click();
};
const formOf = (page: Page, title: string) => page.locator('form').filter({ has: page.getByRole('heading', { name: title }) });

/** Loads the file of a bank as the import page does it. */
async function load(page: Page, lines: string[], records: string, moneyIn: string, moneyOut: string) {
  const content = `Account,Line,Date,Money in,Money out,Balance,Reference,Description\n${lines.join('\n')}\n`;
  const file = await (await page.request.post(`/v1/import-kinds/bank_statement/files?name=${newRequestNumber()}.csv`, { data: content, headers: { ...headers(), 'Content-Type': 'application/octet-stream' } })).json() as { id: string };
  const until = (state: string) => expect.poll(async () => (await (await page.request.get(`/v1/imports/${file.id}`)).json() as { file: { state: string } }).file.state, { timeout: 30_000 }).toBe(state);
  await until('tried');
  await put(page, `/imports/${file.id}/load`, { old: [{ name: 'Records', value: records }, { name: 'Money in', value: moneyIn }, { name: 'Money out', value: moneyOut }] }, 'POST');
  await until('done');
}

test('a statement lies beside the books until every line has its answer', async ({ page, browser }) => {
  test.slow();
  const run = String(Date.now() % 1_000_000);
  const [name, owner] = [`Awash ${run}`, `Keeper${run}`];
  // Each run works in an office where nobody else books.
  const { items } = await (await page.request.get(`/v1/offices?search=B-${100 + (Date.now() % 90) + (phone() ? 100 : 0)}`)).json() as { items: { id: string; name: string }[] };
  const office = items[0]!;
  const chart = await (await page.request.get('/v1/ledger/accounts')).json() as { items: { id: string; code: string }[] };
  const of = (code: string) => chart.items.find((a) => a.code === code)!.id;
  await put(page, `/employees/${newRequestNumber()}`, { version: 0, first_name: owner, last_name: 'Haile', office_id: office.id, loan_officer: false, joined_on: '2020-01-01', status: 'active' });
  for (const [amount, reference] of [['1000.00', `T-${run}`], ['60.00', 'One'], ['40.00', 'Two']]) {
    await put(page, '/ledger/entries', { office_id: office.id, currency: 'ETB', date: '2026-12-21', reference, debit: [{ account_id: of('10200'), amount }], credit: [{ account_id: of('54200'), amount }] }, 'POST');
  }

  await open(page);
  await page.getByRole('button', { name: 'Add an account' }).click();
  const form = formOf(page, 'Account at a bank or a company');
  await form.getByRole('button', { name: 'Send for approval' }).click();
  await expect(form.getByText('Fill in this field.')).toBeVisible();
  await form.getByLabel(/^Name/).fill(name);
  await choose(page, form, /^Who looks after/, owner);
  await choose(page, form, /^Account in the ledger/, '10200');
  await choose(page, form, /^Office/, office.name);
  await form.getByLabel('First day').fill('2026-12-20');
  await change(page, form);

  await load(page, [`${name},1,2026-12-22,1000.00,,1000.00,t ${run},Transfer`, `${name},2,2026-12-22,100.00,,1100.00,,Two together`, `${name},3,2026-12-22,,15.00,1085.00,,Fee`, `${name},4,2026-12-22,300.00,,1385.00,,No name`], '4', '1400.00', '15.00');
  await open(page);
  await page.getByRole('link', { name }).click();
  await page.getByRole('button', { name: 'Match what fits' }).click();
  await expect(page.getByText('3 new lines came from the books. 1 pair matched.')).toBeVisible();
  await expect(page.getByText('The open lines explain the whole difference.')).toBeVisible();

  // Three lines belong together. The second person sends it back, and the same lines are chosen again.
  const statement = page.getByRole('region', { name: 'On the statement' }).or(page.getByLabel('On the statement', { exact: true })).first();
  await expect(statement.locator('tbody tr')).toHaveCount(3);
  await page.getByRole('checkbox', { name: 'Choose Line 2' }).check();
  const books = page.getByLabel('In the books', { exact: true }).first();
  await books.getByRole('checkbox').first().check();
  const match = formOf(page, 'Match what you chose');
  await expect(match.getByText(/The difference is (40|60)\.00\./)).toBeVisible();
  await expect(match.getByRole('button', { name: 'Send for approval' })).toBeDisabled();
  await books.getByRole('checkbox').nth(1).check();
  await expect(match.getByText('Both sides are equal.')).toBeVisible();
  await match.getByLabel('Why they belong together').fill('Paid in');
  const request = await send(page, match);
  const other = await browser.newContext({ storageState: second(), baseURL: base });
  expect((await other.request.post(`/v1/requests/${request}/answer`, { data: { answer: 'send_back', reason: 'By whom?' }, headers: headers() })).status()).toBe(200);
  await other.close();
  await page.goto(`/office/accounting/to-check/${request}`);
  await page.getByRole('button', { name: 'Correct it' }).click();
  await expect(match.getByText('Both sides are equal.')).toBeVisible();
  await match.getByLabel('Why they belong together').fill('Paid in together by Abebe');
  await change(page, match);
  await page.reload();
  await expect(statement.locator('tbody tr')).toHaveCount(2);

  // The fee goes to the books, and money without a name goes to suspense.
  await page.getByRole('link', { name: 'Line 3' }).click();
  const book = formOf(page, 'Book it, because the books do not have it');
  await choose(page, book, /^Other account/, '54200');
  await book.getByLabel('What it was').fill('Fee of the bank');
  await change(page, book);
  await page.reload();
  await page.getByRole('link', { name: 'See both sides' }).click();
  await expect(page.getByLabel('Lines of both sides').locator('tbody tr')).toHaveCount(2);
  await page.getByRole('link', { name }).click();
  await page.getByRole('link', { name: 'Line 4' }).click();
  await expect(page.getByText('No line on the other side has this amount.')).toBeVisible();
  await book.getByLabel('What it is').selectOption({ label: 'Nobody knows yet, keep it under Suspense' });
  await book.getByLabel('What is known').fill(`Nobody knows ${run}`);
  await change(page, book);
  await page.goto('/office/accounting/suspense');
  await page.getByRole('searchbox').first().fill(run);
  await expect(page.getByRole('link', { name: `Nobody knows ${run}` })).toBeVisible();
  await open(page);
  await expect(page.getByRole('row').filter({ hasText: name })).toContainText('All matched');

  // A match that was wrong is undone, and stays open until a person decides.
  await page.getByRole('link', { name }).click();
  await page.getByLabel('State on the statement').selectOption('matched');
  await page.getByRole('row').filter({ hasText: 'Line 1' }).getByRole('link', { name: 'See both sides' }).click();
  await expect(page.getByText('By itself, because the lines fit')).toBeVisible();
  await page.getByLabel('Why they do not belong together').fill('Another client');
  await change(page);
  await page.getByRole('link', { name }).click();
  await page.getByRole('button', { name: 'Match what fits' }).click();
  await expect(page.getByText('Nothing more fits by itself.')).toBeVisible();
  await page.getByRole('link', { name: 'Line 1', exact: true }).click();
  const keep = formOf(page, 'Who looks after it');
  await keep.getByLabel('Last day').fill('2027-01-31');
  await change(page, keep);
  await page.reload();
  await expect(page.getByText('31 Jan 2027')).toBeVisible();
  await formOf(page, 'Match it with a line of the same amount').getByLabel('Why they belong together').fill('It was the same after all');
  await change(page, formOf(page, 'Match it with a line of the same amount'));
  await page.reload();
  await expect(page.getByText('Matched', { exact: true }).first()).toBeVisible();
});
