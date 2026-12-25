import type { Browser, Page } from '@playwright/test';
import { newRequestNumber } from '@binas/api-client';
import { addPerson, branch, newFamily, open, pick, picture } from '../../../tests/clients';
import { approve, change, put, second, send } from '../../../tests/people';
import { expect, readableTabs, test } from '../../../tests/quiet';

const home = '/office/back-office/loan-applications';
const get = async <T>(page: Page, path: string) => await (await page.request.get(`/v1${path}`)).json() as T;
const figure = (page: Page, name: string) => page.locator('.figures > div', { hasText: name });

/** An institution with own capital, a loan officer and a product that only this test has. */
async function lends(page: Page) {
  const office_id = await branch(page);
  const word = newFamily();
  const account = async (number: string) => (await get<{ items: { id: string; code: string }[] }>(page, `/ledger/accounts?search=${number}&limit=5`)).items.find((a) => a.code === number)!.id;
  await put(page, '/ledger/entries', { office_id, currency: 'ETB', comment: 'New own capital', debit: [{ account_id: await account('10200'), amount: '3000000' }], credit: [{ account_id: await account('31100'), amount: '3000000' }] }, 'POST');
  const officer = newRequestNumber();
  await put(page, `/employees/${officer}`, { version: 0, first_name: 'Selam', last_name: word, office_id, loan_officer: true, joined_on: '2020-01-01', status: 'active' });
  const buckets = await get<{ items: { id: string; name: string }[] }>(page, '/risk-rules/delinquency_bucket?limit=20');
  const content: Record<string, unknown> = {
    currency: 'ETB', amount_least: '5000', amount_usual: '40000', amount_most: '500000', count_least: 3, count_usual: 12, count_most: 24, every: 1, unit: 'months', rate_kind: 'fixed', rate_least: '12', rate_usual: '18', rate_most: '24', rate_per: 'year',
    amortization: 'installments', method: 'declining', calculated: 'period', days_year: '365', days_month: '30', schedule: 'cumulative', order: 'penalty_fee_interest_principal', extra_money: 'next', bucket: buckets.items.find((b) => b.name === 'Standard 4 ranges')!.id,
    method_accounting: 'accrual', changeable: true,
  };
  for (const [field, number] of Object.entries({ fund_source: '10200', portfolio: '12100', interest_receivable: '13100', fees_receivable: '13200', penalties_receivable: '13300', suspense: '10900', interest_income: '41100', fee_income: '41200', penalty_income: '41400', recovery_income: '41500', losses: '53200', goodwill: '53300', overpayment: '21800' })) content[field] = await account(number);
  const sample = { date: '2026-12-23', amount: '40000' };
  const tried = await page.request.post('/v1/products/loan/try', { data: { content, sample }, headers: { 'Request-Number': newRequestNumber(), Origin: 'http://127.0.0.1:3101' } });
  const result = await tried.json() as unknown;
  const product = `Loan ${word}`;
  const id = newRequestNumber();
  await put(page, `/products/loan/${id}`, { name: product, short_name: word.slice(-4), status: 'active', content, version: 0, tested: { sample, result } });
  return { office_id, officer, officerName: `Selam ${word}`, product, id };
}

const next = (page: Page, name: string) => page.getByRole('button', { name: `Next: ${name}` }).click();
const at = (page: Page) => new URL(page.url()).pathname;
async function act(page: Page, path: string, name: string) {
  await open(page, path, 'Actions');
  await page.getByRole('button', { name, exact: true }).click();
}

/** The second administrator sends the request back, and the first one opens it to correct it. */
async function correctIt(page: Page, browser: Browser, id: string, reason: string, loan = false) {
  const other = await (await browser.newContext({ storageState: second() })).newPage();
  await open(other, `/office/back-office/to-check/${id}`);
  if (loan) await expect(other.getByRole('link', { name: 'The checks and payments' })).toBeVisible();
  await other.getByLabel('Reason, for reject and send back').fill(reason);
  await other.getByRole('button', { name: 'Send back' }).click();
  await expect(other.getByText('Sent back', { exact: true }).first()).toBeVisible();
  await other.context().close();
  await open(page, `/office/back-office/to-check/${id}`);
  await page.getByRole('button', { name: 'Correct it' }).click();
  await expect(page.getByText(reason).first()).toBeVisible();
}

test('a loan goes from the first talk to the yes of the client', async ({ page, browser }) => {
  test.slow();
  const l = await lends(page);
  const almaz = await addPerson(page, 'Almaz'), hana = await addPerson(page, 'Hana');
  await open(page, home);
  await page.getByRole('link', { name: 'New application' }).click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('New loan application');
  await pick(page, /^Client$/, almaz.name);
  await page.getByLabel('Product').selectOption({ label: `${l.product}, ETB` });
  await pick(page, 'Loan officer', l.officerName);
  await next(page, 'Amount and income');
  // An amount outside the product: the check says so, and one button leads to the field.
  await page.getByLabel(/^Amount/).fill('900,000');
  await page.getByLabel('Income a month').fill('10,000');
  await page.getByLabel('Expenses a month').fill('4,000');
  await page.getByRole('button', { name: /Check and send/ }).click();
  await page.getByRole('button', { name: 'Go to the field' }).click();
  await expect(page.getByLabel(/^Amount/)).toHaveAccessibleDescription(/500,?000/);
  await page.getByLabel(/^Amount/).fill('40,000');
  await next(page, 'Guarantors and security');
  await page.getByRole('button', { name: 'Add a guarantor' }).click();
  await pick(page, /^Guarantor$/, hana.name);
  await page.getByLabel('Guarantees').fill('10,000');
  await page.getByLabel('Relationship').selectOption({ index: 1 });
  await page.getByLabel('Answer of the guarantor').selectOption('Said yes');
  await next(page, 'Papers');
  await page.getByLabel('Papers of this application').setInputFiles(await picture(page, 'licence.png'));
  await page.getByLabel('Note', { exact: true }).fill('Sells vegetables');
  await next(page, 'Check and send');
  await expect(figure(page, 'Who decides')).toContainText('One person');
  await expect(page.getByRole('table', { name: 'Payments' }).locator('tbody tr')).toHaveCount(12);
  await page.getByRole('button', { name: /checks? that (is|are) fine/ }).click();
  await expect(page.getByRole('table', { name: 'Checks' })).toContainText('36.67% of the income');
  await change(page);

  await open(page, home);
  await page.getByRole('searchbox').fill(almaz.name);
  await page.getByRole('link', { name: almaz.name }).click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText(almaz.name);
  const path = at(page);
  await readableTabs(page);

  await act(page, path, 'Stage and who works on it');
  await page.getByLabel('Stage', { exact: false }).first().selectOption('Checks and decision');
  await change(page);
  await act(page, path, 'Ask for the decision');
  await page.getByLabel(`Amount for ${almaz.name}`).fill('35,000');
  await correctIt(page, browser, await send(page), 'A little less', true);
  await expect(page.getByLabel(`Amount for ${almaz.name}`)).toHaveValue(/^35,?000/);
  await page.getByLabel(`Amount for ${almaz.name}`).fill('30,000');
  await page.getByLabel('Condition').fill('Bring the licence of the shop');
  await change(page);
  await open(page, path);
  await expect(figure(page, 'Approved')).toContainText('30,000.00');
  await expect(page.getByText('Bring the licence of the shop')).toBeVisible();

  await page.getByRole('link', { name: 'Facts sheet' }).click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText(`Loan facts for ${almaz.name}`);
  await expect(page.getByRole('table', { name: 'All payments' }).locator('tbody tr')).toHaveCount(12);
  const sheet = at(page);
  await readableTabs(page);
  await page.getByLabel('Signed sheet').setInputFiles(await picture(page, 'signed.png'));
  await change(page);
  await open(page, sheet);
  await expect(page.getByText(`${almaz.name} accepted on`)).toBeVisible();
  await open(page, path);
  await expect(page.getByText('Ready to pay out')).toBeVisible();
  await expect(page.getByRole('link', { name: 'Change', exact: true })).toHaveCount(0);
});

test('a group gets a loan for each member who wants one', async ({ page, browser }) => {
  test.slow();
  const l = await lends(page);
  const family = newFamily();
  const members = [];
  for (const first of ['Abel', 'Betty', 'Caleb']) members.push(await addPerson(page, first, family));
  const group = `Savers ${family}`;
  await put(page, `/groups/${newRequestNumber()}`, { version: 0, kind: 'group', name: group, office_id: l.office_id, members: members.map((m) => m.id), roles: [] });
  await open(page, `${home}/new`);
  await page.getByRole('button', { name: 'Group', exact: true }).click();
  await pick(page, /^Group$/, group);
  await page.getByLabel('Product').selectOption({ label: `${l.product}, ETB` });
  await pick(page, 'Loan officer', l.officerName);
  await next(page, 'Amount and income');
  await page.getByLabel(`Caleb ${family} takes a loan`).uncheck();
  for (const first of ['Abel', 'Betty']) {
    const one = page.getByRole('group', { name: `${first} ${family}` });
    await one.getByLabel(/^Amount/).fill('20,000');
    await one.getByLabel('Income a month').fill('12,000');
  }
  await page.getByRole('button', { name: /Check and send/ }).click();
  await expect(figure(page, 'In all')).toContainText('40,000.00');
  await correctIt(page, browser, await send(page), 'The interest is wrong');
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('New loan application');
  await page.getByRole('button', { name: /Amount and income/ }).first().click();
  await expect(page.getByLabel(`Abel ${family} takes a loan`)).toBeChecked();
  await page.getByLabel('Interest % a year').fill('20');
  await page.getByRole('button', { name: /Check and send/ }).click();
  await expect(figure(page, 'In all')).toContainText('40,000.00');
  await approve(await send(page));
  await open(page, home);
  await page.getByRole('searchbox').fill(group);
  await page.getByRole('link', { name: group }).click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText(group);
  const path = at(page);

  // What is there comes back into the form.
  await page.getByRole('link', { name: 'Change', exact: true }).click();
  await page.getByRole('button', { name: /Amount and income/ }).first().click();
  await expect(page.getByLabel(`Caleb ${family} takes a loan`)).not.toBeChecked();
  await page.getByRole('group', { name: `Betty ${family}` }).getByLabel(/^Amount/).fill('25,000');
  await page.getByRole('button', { name: /Check and send/ }).click();
  await expect(figure(page, 'In all')).toContainText('45,000.00');
  await change(page);
  await act(page, path, 'Reject or withdraw');
  await page.getByLabel('Who does not want it').selectOption('The client withdraws it');
  await page.getByLabel('Reason').fill('They found other money');
  await change(page);
  await open(page, path);
  await expect(page.getByText('Withdrawn: They found other money')).toBeVisible();
});

test('connected clients count as one borrower, and the limits are on one page', async ({ page }) => {
  const [almaz, dawit] = [await addPerson(page, 'Almaz'), await addPerson(page, 'Dawit')];
  await open(page, home, 'Connected clients');
  await pick(page, /^Client$/, almaz.name);
  await page.getByRole('button', { name: 'Add a connection' }).click();
  await page.getByLabel('Why').first().selectOption('The same owner');
  await pick(page, 'Connected with', dawit.name);
  await change(page);
  await open(page, home, 'Connected clients');
  await pick(page, /^Client$/, dawit.name);
  await expect(page.getByText(`One borrower for the limits: ${dawit.name}, ${almaz.name}.`)).toBeVisible();
  await readableTabs(page);
  await page.getByRole('tab', { name: 'Lending limits' }).click();
  await expect(page.getByRole('table', { name: 'Lending limits' })).toContainText('Connected clients together');
  await expect(page.getByLabel('Days to accept')).toHaveValue('14');
});
