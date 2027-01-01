import type { Locator, Page } from '@playwright/test';
import { approve, change, send, sent } from '../../../tests/people';
import { expect, phone, test } from '../../../tests/quiet';

const own = (name: string) => `${name} ${test.info().project.name} ${Date.now() % 1_000_000}`;

async function find(page: Page, box: Page | Locator, field: string | RegExp, text: string) {
  await box.getByRole('combobox', { name: field }).fill(text);
  await page.getByRole('listbox').getByRole('option').first().click();
}
const side = (page: Page, name: 'Debit' | 'Credit') => page.getByRole('group', { name, exact: true });
const open = (page: Page, path: string) => page.goto(`/office/accounting/${path}`);

test('an entry is booked by hand, found in the journal, and reversed', async ({ page }) => {
  const reference = own('INV');
  await open(page, 'new-entry');
  await page.getByRole('button', { name: 'Send for approval' }).click();
  await expect(page.getByText('Fill in this field.')).toBeVisible();
  await find(page, page, /^Office/, 'bole');
  await find(page, side(page, 'Debit'), /^Account/, 'rent');
  await side(page, 'Debit').getByLabel('Amount').fill('18,000.00');
  await find(page, side(page, 'Credit'), /^Account/, '10200');
  await side(page, 'Credit').getByLabel('Amount').fill('17000');
  await expect(page.getByText('1,000.00', { exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Send for approval' }).click();
  await expect(page.getByText('Debit and credit are not equal.')).toBeVisible();
  await page.getByRole('button', { name: 'Add credit line' }).click();
  await find(page, side(page, 'Credit'), 'Account 2', '10100');
  await side(page, 'Credit').getByLabel('Amount 2').fill('1000');
  await expect(page.getByText('0.00, balanced')).toBeVisible();
  await page.getByLabel('Reference number').fill(reference);
  await page.getByLabel('Payment type').selectOption('Cash');
  await page.getByLabel('Receipt number').fill('R 77');
  await page.getByLabel('Comment').fill('Rent of December');
  const request = await send(page);

  // The second person reads names and amounts, not keys.
  await page.goto(`/office/accounting/to-check/${request}`);
  await expect(page.getByText('54100 Rent and admin 18000.00')).toBeVisible();
  await expect(page.getByText(/[0-9a-f]{8}-[0-9a-f]{4}-7/)).toHaveCount(0);
  await approve(request);

  await open(page, 'entries');
  const list = page.getByLabel('Journal entries', { exact: true });
  await find(page, page, /^Account$/, 'rent');
  await list.locator('tbody').getByRole('link').first().click();
  await expect(page.getByText(reference)).toBeVisible();
  await expect(page.getByText('R 77', { exact: true })).toBeVisible();
  const title = await page.getByRole('heading', { level: 1 }).innerText();
  await expect(page.getByLabel('Lines', { exact: true }).locator('tfoot')).toContainText('ETB 18,000.00');

  await page.getByRole('button', { name: 'Ask to reverse' }).click();
  await page.getByLabel('Why', { exact: false }).first().fill('Booked twice');
  await change(page);
  await page.reload();
  await expect(page.getByText('Reversed', { exact: true })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Ask to reverse' })).toBeHidden();
  await page.getByRole('link', { name: /^Entry \d+$/ }).click();
  await expect(page.getByRole('link', { name: title })).toBeVisible();
});

test('an account is added, found, changed and deleted', async ({ page }) => {
  const code = `${phone() ? 'P' : 'C'}${Date.now() % 10_000_000}`;
  await open(page, 'chart-of-accounts');
  const list = page.getByLabel('Accounts', { exact: true });
  await expect(list.locator('tbody tr').first()).toContainText('10000 Assets');
  await page.getByRole('tab', { name: 'Tree' }).click();
  await expect(page.getByRole('listitem').filter({ hasText: '20000 Liabilities' }).getByRole('link', { name: '21100 Client savings' })).toBeVisible();
  await page.getByRole('button', { name: 'New account' }).click();
  await page.getByLabel('Kind').selectOption('Expense');
  await page.getByLabel('Account name').fill('Travel');
  await page.getByLabel('Code').fill('54100');
  await find(page, page, 'Belongs to', '50000');
  await page.getByRole('button', { name: 'Send for approval' }).click();
  await expect(page.getByText(/This code is used already/)).toBeVisible();
  await page.getByLabel('Code').fill(code);
  await change(page);

  await page.reload();
  await page.getByRole('searchbox', { name: 'Account name, code or tag' }).fill(code);
  await list.getByRole('link', { name: `${code} Travel` }).click();
  await expect(page.getByText('Nothing was booked on this account yet.')).toBeVisible();
  await page.getByRole('tab', { name: 'Account', exact: true }).click();
  await page.getByLabel('Entries by hand').selectOption('Debit only');
  await change(page);
  await page.reload();
  await page.getByRole('button', { name: 'Ask to delete' }).click();
  await page.getByRole('button', { name: 'Yes, ask for it' }).click();
  await approve(await sent(page));
  await page.reload();
  await expect(page.getByText('This account does not exist.')).toBeVisible();
});

test('a rule keeps the accounts, so a posting needs only the amount', async ({ page }) => {
  const name = own('Pay rent');
  await open(page, 'accounting-rules');
  await page.getByRole('button', { name: 'New rule' }).click();
  await page.getByLabel('Rule name').fill(name);
  await page.getByRole('button', { name: 'Send for approval' }).click();
  await expect(page.getByText('Choose accounts, or one tag.').first()).toBeVisible();
  await side(page, 'Debit').getByLabel('Rule type').selectOption('All accounts with a tag');
  await side(page, 'Debit').getByLabel('Debit tag').selectOption('Office cost');
  await find(page, side(page, 'Credit'), /Add an account/, 'bank');
  await expect(side(page, 'Credit').getByRole('button', { name: 'Take out 10200 Bank' })).toBeVisible();
  await change(page);

  await open(page, 'frequent-postings');
  await page.getByLabel('Accounting rule').selectOption(name);
  await find(page, page, /^Office/, 'bole');
  await side(page, 'Debit').getByRole('combobox', { name: /^Account/ }).fill('');
  await expect(page.getByRole('listbox').getByRole('option')).toHaveCount(2);
  await page.getByRole('option', { name: /Fuel/ }).click();
  await side(page, 'Debit').getByLabel('Amount').fill('250.50');
  await expect(side(page, 'Credit').getByRole('combobox')).toHaveValue('10200 Bank');
  await change(page);
  await open(page, 'entries');
  await find(page, page, /^Account$/, 'fuel');
  await page.getByLabel('Journal entries', { exact: true }).locator('tbody').getByRole('link').first().click();
  await expect(page.getByText(name)).toBeVisible();
});

test('an activity gets another account of its kind', async ({ page }) => {
  await open(page, 'activity-mappings');
  await page.getByRole('button', { name: 'Edit Dividend to pay' }).click();
  await page.getByRole('combobox', { name: /^Account/ }).fill('cash at the vault');
  await expect(page.getByText('Nothing found.')).toBeVisible();
  await find(page, page, /^Account/, phone() ? '22900' : '22330');
  await change(page);
});

test('opening balances are booked when both sides are equal', async ({ page }) => {
  await open(page, 'opening-balances');
  await find(page, page, /^Office/, phone() ? 'branch 301' : 'branch 302');
  await page.getByLabel('Opening date').fill('2026-07-07');
  await page.getByLabel('Debit of 10200 Bank').fill('1,000');
  await page.getByLabel('Credit of 31100 Share capital').fill('999.99');
  await expect(page.getByText('Difference 0.01')).toBeVisible();
  await page.getByRole('button', { name: 'Send for approval' }).click();
  await expect(page.getByText('Debit and credit are not equal.')).toBeVisible();
  await page.getByLabel('Credit of 31100 Share capital').fill('1000');
  await expect(page.getByText('Balanced', { exact: true })).toBeVisible();
  await change(page);
});
