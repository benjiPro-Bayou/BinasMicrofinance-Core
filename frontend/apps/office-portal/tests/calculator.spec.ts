import type { Page } from '@playwright/test';
import { change } from '../../../tests/people';
import { expect, phone, test } from '../../../tests/quiet';

// The figures are the ones of calculation/testdata, worked out apart from the program.
const figure = (page: Page, name: string) => page.locator('.figures > div', { hasText: name });
const calculate = (page: Page) => page.getByRole('button', { name: 'Calculate', exact: true }).click();
const own = async (page: Page) => {
  await page.goto('/office/back-office/loan-calculator');
  await page.getByLabel('Product', { exact: true }).selectOption({ label: 'No product, own terms' });
  await page.getByLabel('Currency').selectOption('ETB');
  await page.getByLabel(/^Amount/).fill('40,000');
  await page.getByLabel(/^Number of payments/).fill('12');
  await page.getByLabel(/^Interest % a year/).fill('18');
};

test('the calculator shows the whole cost and the schedule', async ({ page }) => {
  await own(page);
  await page.getByLabel(/^Amount/).fill('');
  await calculate(page);
  await expect(page.getByText('Fill in this field.')).toBeVisible();
  await page.getByLabel(/^Amount/).fill('40,000');
  await page.getByLabel('Fee', { exact: true }).fill('400');
  await page.getByLabel('The fee is').selectOption({ label: 'Taken from the loan' });
  await calculate(page);
  await expect(figure(page, 'Each month')).toContainText('3,667.20');
  await expect(figure(page, 'Total interest')).toContainText('4,006.38');
  await expect(figure(page, 'Total cost')).toContainText('4,406.38');
  await expect(page.getByText('39,600.00')).toBeVisible();
  await expect(page.getByLabel('Payments', { exact: true }).locator('tbody tr')).toHaveCount(12);
  // An old answer never stands beside new terms.
  await page.getByLabel(/^Number of payments/).fill('6');
  await expect(page.getByLabel('Payments', { exact: true })).toHaveCount(0);
});

test('ways to pay back are compared, and an early payment shows its effect first', async ({ page }) => {
  await own(page);
  await page.getByRole('tab', { name: 'Compare' }).click();
  await page.getByRole('button', { name: 'Compare', exact: true }).click();
  const compared = page.getByLabel('Compared loans', { exact: true }).locator('tbody tr');
  await expect(compared).toHaveCount(6);
  await expect(compared.filter({ hasText: 'Equal installments' })).toContainText('4,006.38');
  await expect(compared.filter({ hasText: 'Flat interest' })).toContainText('7,200.00');

  await page.getByRole('tab', { name: 'How much can the client borrow' }).click();
  await page.getByLabel(/^Income/).fill('20,000');
  await page.getByLabel(/^Expenses/).fill('10,000');
  await calculate(page);
  await expect(page.getByText('Most for this loan, each month')).toBeVisible();
  await expect(page.getByText('4,000.00').first()).toBeVisible();

  await page.getByRole('tab', { name: 'Pay early' }).click();
  await page.getByLabel(/^Extra amount/).fill('10,000');
  await calculate(page);
  await expect(figure(page, 'Interest saved')).toBeVisible();
  await expect(page.getByLabel('Before and after', { exact: true }).locator('tbody tr')).toHaveCount(6);
});

test('a calculation rule starts only when its known results match', async ({ page }) => {
  const name = `Monthly rule ${phone() ? 'P' : 'C'}`;
  const next = (to: string) => page.getByRole('button', { name: `Next: ${to}` }).click();
  await page.goto('/office/administration/calculation');
  await page.getByRole('link', { name: 'New calculation rule' }).click();
  await page.getByLabel('Name', { exact: false }).first().fill(name);
  await page.getByLabel('Method', { exact: false }).selectOption('declining');
  await next('Payments');
  await page.getByLabel('Payment method').selectOption('installments');
  await next('Grace');
  await next('Payment order');
  await page.getByLabel('Paid first').selectOption('penalty_fee_interest_principal');
  await page.getByLabel('Extra money').selectOption('last');
  await next('Early and late');
  await page.getByLabel(/^After an early or a late payment/).selectOption('daily');
  await next('Known results');
  const known = [['Small business', '40,000', '12', '18', '3,667.21', '3,667.18', '4,006.38'], ['Without interest', '1,000', '4', '0', '250', '250', '0'], ['Two payments', '1,000', '2', '12', '507.51', '507.51', '15.02']];
  for (const [n, row] of known.entries()) {
    await page.getByRole('button', { name: 'Add to known results' }).click();
    const one = page.getByRole('group', { name: `Known results, ${n + 1}` });
    for (const [at, label] of [/^Name/, /^Amount/, /^Installments/, /^Interest % a year/, /^First payment/, /^Last payment/, /^All interest/].entries()) await one.getByLabel(label).fill(row[at]!);
    await one.getByLabel(/^Paid out on/).fill('2026-12-23');
    await one.getByLabel(/^Where the results come from/).fill('Worked out by hand');
  }
  await next('Test and send');
  await page.getByRole('button', { name: 'Try it' }).click();
  await expect(page.getByText('8 of 9')).toBeVisible();
  await page.getByRole('button', { name: 'Send for approval' }).click();
  // The core refuses it, and the form goes to the row.
  await expect(page.getByText('Small business: 3667.21 expected, the program gives 3667.20')).toBeVisible();
  await page.getByRole('group', { name: 'Known results, 1' }).getByLabel(/^First payment/).fill('3,667.20');
  await next('Test and send');
  await page.getByRole('button', { name: 'Try it' }).click();
  await expect(page.getByText('9 of 9')).toBeVisible();
  await change(page);

  await page.goto('/office/administration/calculation');
  await page.getByRole('button', { name: 'Run all tests' }).click();
  await expect(page.getByLabel('All tests', { exact: true }).getByRole('row', { name: new RegExp(name) })).toContainText('9 of 9');
});
