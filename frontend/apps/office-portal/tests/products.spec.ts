import type { Page } from '@playwright/test';
import { approve, change, sent } from '../../../tests/people';
import { expect, phone, test } from '../../../tests/quiet';

// Both screen sizes run at once on one database, so each has its own names.
const mine = (name: string) => `${name} ${phone() ? 'P' : 'C'}`;
const choose = async (page: Page, label: string, code: string) => {
  const field = page.getByRole('combobox', { name: label });
  await field.fill(code);
  await page.getByRole('listbox', { name: label }).getByRole('option').first().click();
};
const next = (page: Page, name: string) => page.getByRole('button', { name: `Next: ${name}` }).click();

test('a loan product is built in steps, tried and approved', async ({ page }) => {
  await page.goto('/office/administration/all-products/charge/new');
  await page.getByLabel('Name', { exact: false }).first().fill(mine('Processing fee'));
  // Another test adds a second currency, so none is chosen by itself.
  await page.getByRole('combobox', { name: 'Currency' }).selectOption('ETB');
  await page.getByLabel('Type', { exact: false }).selectOption({ label: 'Percent of amount' });
  await page.getByLabel('Percent', { exact: false }).last().fill('1');
  await page.getByRole('button', { name: 'Send for approval' }).click();
  await expect(page.getByText('Try it on a sample account first, and again after each change.')).toBeVisible();
  await page.getByRole('button', { name: 'Try it' }).click();
  await expect(page.getByText('To pay')).toBeVisible();
  await change(page);

  await page.goto('/office/administration/loans');
  await page.getByRole('link', { name: 'New loan product' }).click();
  await page.getByLabel('Product name').fill(mine('Small business loan'));
  await page.getByLabel('Short name').fill(phone() ? 'SBP' : 'SBC');
  await next(page, 'Currency');
  await page.getByRole('combobox', { name: 'Currency' }).selectOption('ETB');
  await next(page, 'Terms');
  await page.getByLabel('Smallest amount').fill('5,000');
  await page.getByLabel('Usual amount').fill('40,000');
  await page.getByLabel('Largest amount').fill('100,000');
  await page.getByLabel('Usual installments').fill('12');
  await page.getByLabel('Usual %').fill('18');
  await next(page, 'Settings');
  await page.getByLabel('Groups of late days').selectOption({ label: 'Standard 4 ranges' });
  await next(page, 'Payment order');
  await next(page, 'Charges');
  await page.getByRole('checkbox', { name: mine('Processing fee') }).check();
  await next(page, 'Accounting');
  await choose(page, 'Fund source', '10200');
  await next(page, 'Who can get it');
  await next(page, 'Credit policy');
  await next(page, 'Test and send');
  // An empty account: the form goes to its step and says which one.
  await page.getByRole('button', { name: 'Try it' }).click();
  await expect(page.getByText('Fill in this field.')).toBeVisible();
  for (const [label, code] of [['Loan portfolio', '12100'], ['Interest receivable', '13100'], ['Fees receivable', '13200'], ['Penalties receivable', '13300'], ['Transfers in suspense', '10900'],
    ['Interest income', '41100'], ['Fee income', '41200'], ['Penalty income', '41400'], ['Recovery income', '41500'], ['Losses written off', '53200'], ['Goodwill', '53300'], ['Overpayment', '21800']] as const) await choose(page, label, code);
  await page.getByRole('button', { name: /Test and send/ }).click();
  await page.getByRole('button', { name: 'Try it' }).click();
  await expect(page.getByText('3,667.20').first()).toBeVisible();
  await expect(page.getByText('4,406.38')).toBeVisible();
  await expect(page.getByLabel('Sample account', { exact: true }).locator('tbody tr')).toHaveCount(12);
  await change(page);
  await page.goto('/office/administration/loans');
  await page.getByRole('link', { name: mine('Small business loan') }).click();
  await expect(page.getByText('12100 Loans to clients')).toBeVisible();
  await expect(page.getByText('Tested on a sample account')).toBeVisible();
});

test('a range that would leave a gap in a bucket is refused', async ({ page }) => {
  await page.goto('/office/administration/all-products');
  await page.getByRole('link', { name: 'Ranges of late days' }).click();
  await page.getByRole('link', { name: 'Middle' }).click();
  await page.getByRole('tab', { name: 'Edit' }).click();
  await page.getByLabel('To day').fill('50');
  await page.getByRole('button', { name: 'Try it' }).click();
  await expect(page.getByText('In this range')).toBeVisible();
  await page.getByRole('button', { name: 'Send for approval' }).click();
  await expect(page.getByText(/Standard 4 ranges uses this record and would not fit any more/)).toBeVisible();
});

test('an extra field of an office appears without a new version of the program', async ({ page }) => {
  const field = mine('Rent');
  await page.goto('/office/administration/data-tables');
  await page.getByRole('link', { name: 'New data table' }).click();
  await page.getByLabel('Name', { exact: false }).first().fill(mine('Building'));
  await page.getByRole('button', { name: 'Add to columns' }).click();
  await page.getByLabel('Column name').fill(field);
  await page.getByLabel('Type', { exact: false }).last().selectOption('decimal');
  await page.getByLabel('Show in the list').check();
  await change(page);
  await page.goto('/office/administration/offices');
  const office = phone() ? 'Branch 302' : 'Branch 303';
  await page.getByLabel('Office name or code').fill(office);
  await page.getByRole('link', { name: office, exact: true }).click();
  await page.getByRole('tab', { name: 'Extra fields' }).click();
  await page.getByLabel(field).fill('15,000.50');
  await page.locator('form', { hasText: mine('Building') }).getByRole('button', { name: 'Send for approval' }).click();
  await approve(await sent(page));
  await page.goto('/office/administration/offices');
  await page.getByLabel('Office name or code').fill(office);
  await expect(page.getByLabel('Offices', { exact: true }).getByText('15000.5')).toBeVisible();
});
