import { readFileSync } from 'node:fs';
import { open } from '../../../tests/clients';
import { runs } from '../../../tests/loans';
import { approve, send } from '../../../tests/people';
import { expect, readable, test } from '../../../tests/quiet';
import { enters, looks, pin, tap, title, types } from './app';

const DOTS = '••••••';

test('a client sees accounts and a loan, makes a statement, and amounts stay hidden', async ({ page, browser }) => {
  test.slow();
  const { almaz, account } = await runs(page);
  const app = await enters(page, browser, almaz, account);
  const tab = (name: string) => app.getByRole('tab', { name, exact: true }).filter({ visible: true }).click();
  const here = (text: string | RegExp) => app.getByText(text, { exact: true }).filter({ visible: true }).last();
  await expect(app.getByRole('button', { name: new RegExp(`${account.number}, Hidden$`) })).toBeVisible();
  // Each eye opens only its own part, and does not open the card.
  await expect(here(/20,100\.00/)).toHaveCount(0);
  await tap(app, 'Show the total');
  await expect(here('20,100.00')).toBeVisible();
  await app.getByRole('button', { name: new RegExp(`^Show the amount of .*${account.number}`) }).click();
  await expect(here('ETB 20,100.00')).toBeVisible();
  await expect(here('ETB 20,000.00')).toHaveCount(0);
  await looks(app);

  await tab('Accounts');
  await looks(app);
  await expect(here('ETB 20,100.00')).toBeVisible();
  await expect(here('ETB 20,000.00')).toHaveCount(0);
  await tap(app, /^Loan \w+ Loan, /);
  await title(app, 'You owe');
  await title(app, '0 of 12');
  await looks(app);
  await tap(app, 'Plan');
  await title(app, 'Plan of payments');
  await expect(app.getByText('Next', { exact: true }).filter({ visible: true })).toBeVisible();
  await looks(app);
  await tap(app, 'Back');
  await tap(app, 'Back');

  await tap(app, /^Mini statement/);
  await title(app, 'Payments');
  await expect(here('20,000.00')).toHaveCount(0);
  await tap(app, 'Show the amounts of the statement');
  await expect(here('+20,000.00')).toBeVisible();
  await expect(here('ETB 20,100.00')).toBeVisible();
  await looks(app);
  await app.getByRole('button', { name: /^From, / }).click();
  // The account was opened today, so no other day can be chosen.
  await expect(app.locator('[aria-label$="2026"][aria-disabled="true"], [aria-label$="2027"][aria-disabled="true"]').first()).toBeVisible();
  await app.getByRole('button', { name: /^From, / }).click();
  await tap(app, 'Save or share as PDF');
  await app.getByLabel('Password for the file').fill('blue-41');
  const file = app.waitForEvent('download');
  await tap(app, 'Save on this phone');
  const bytes = readFileSync(await (await file).path());
  expect(bytes.subarray(0, 5).toString()).toBe('%PDF-');
  expect(bytes.includes(account.number)).toBe(false);
  const number = (await app.getByText(/^Its number is /).innerText()).match(/[A-Z0-9-]{16,}/)![0];
  const check = await app.request.get(`http://127.0.0.1:3105/app/check?number=${number}`);
  expect(check.ok()).toBe(true);

  // After the lock everything is hidden again.
  await app.reload();
  await types(app, pin);
  await title(app, almaz.name);
  await expect(here(DOTS)).toBeVisible();
  await expect(here('20,100.00')).toHaveCount(0);

  // The pocket and the order of the cards stay on the phone, and the light look fits all pages.
  await tab('More');
  await tap(app, /^Pocket/);
  await tap(app, 'Put it into the pocket');
  await title(app, 'Total in the pocket');
  await expect(here('ETB 20,100.00')).toHaveCount(0);
  await tap(app, 'Back');
  await tap(app, /^Settings/);
  await app.getByRole('switch', { name: 'Hide amounts when the app opens' }).click();
  await app.getByRole('radio', { name: 'Light' }).click();
  await looks(app);
  await app.reload();
  await types(app, pin);
  await expect(here('ETB 20,100.00')).toBeVisible();
  await looks(app);
  await tab('More');
  await looks(app);
  await tap(app, /^Pocket/);
  await title(app, 'Total in the pocket');
  await expect(here('ETB 20,100.00')).toBeVisible();
  await looks(app);
});

test('a client asks for a loan, staff answer, and a report gets a number', async ({ page, browser }) => {
  test.slow();
  const { almaz, account } = await runs(page);
  const app = await enters(page, browser, almaz, account);
  await app.getByRole('tab', { name: 'Apply' }).filter({ visible: true }).click();
  await looks(app);
  await tap(app, /^Loan [A-Z]\w+ 18%/);
  await app.getByLabel(/^Amount, ETB/).fill('30000');
  await app.getByLabel('What is it for?').fill('Buy stock');
  await looks(app);
  await tap(app, 'See the cost');
  await title(app, 'The loan costs you');
  await title(app, 'You pay back in all');
  await looks(app);
  await tap(app, 'Go on');
  await app.getByLabel('Your income in a month').fill('30000');
  await tap(app, 'Send the request');
  await title(app, 'A person at your branch looks at it.');
  const number = await app.getByText(/^R-\d+$/).filter({ visible: true }).innerText();
  await looks(app);

  await open(page, '/office/back-office/app-requests');
  await page.getByLabel('Number or client').fill(number);
  await page.getByRole('link', { name: number, exact: true }).click();
  await expect(page.getByText('Buy stock')).toBeVisible();
  await expect(page.getByText('ETB 30,000', { exact: true }).first()).toBeVisible();
  await readable(page);
  await page.getByRole('tab', { name: 'Answer' }).click();
  await page.getByLabel('Result').selectOption('We refuse it');
  await page.getByLabel('Words for the client').fill('Please pay the first loan for three months first.');
  await readable(page);
  await approve(await send(page));

  await tap(app, 'Back');
  await app.getByRole('tab', { name: 'More' }).filter({ visible: true }).click();
  await looks(app);
  await tap(app, /^My requests/);
  await tap(app, new RegExp(number));
  await title(app, 'Please pay the first loan for three months first.');
  await tap(app, 'Back');
  await tap(app, 'Back');
  await tap(app, /^Messages/);
  await title(app, 'Answer to your request');
  await title(app, 'We have your request');
  await looks(app);
  await tap(app, 'Back');

  // A report has a number at once, and the staff find it.
  await tap(app, /^Help/);
  await looks(app);
  await tap(app, /^Report a problem/);
  await app.getByLabel('What happened?').fill('A fee of 20 was taken twice on Monday.');
  await tap(app, 'Send');
  const report = (await app.getByText(/^Report C-\d+$/).filter({ visible: true }).innerText()).replace('Report ', '');
  await looks(app);
  await open(page, '/office/back-office/complaints');
  await page.getByLabel('Number or client').fill(report);
  await expect(page.getByRole('link', { name: report, exact: true })).toBeVisible();
  await expect(page.getByRole('row', { name: new RegExp(`^${report} `) })).toContainText('Client app');

  // What the client allows, and a correction.
  await app.goto('/');
  await types(app, pin);
  await title(app, almaz.name);
  await tap(app, 'My data');
  await app.getByRole('switch', { name: 'Offers' }).click();
  await expect(app.getByRole('switch', { name: 'Offers' })).toBeChecked();
  await looks(app);
  await tap(app, 'Something is wrong');
  await app.getByLabel('How is it right?').fill('House 114, Bole');
  await tap(app, 'Send');
  await title(app, 'A correction of my data');
  await open(page, `/office/back-office/clients/${almaz.id}`);
  await page.getByRole('tab', { name: 'Phones' }).click();
  await expect(page.getByRole('row', { name: /Messages with offers/ })).toContainText('Yes');
  await readable(page);
});
