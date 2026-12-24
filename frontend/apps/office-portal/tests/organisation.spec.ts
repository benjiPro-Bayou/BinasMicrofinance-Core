import type { Page } from '@playwright/test';
import { expect, phone, test } from './quiet';

// These tests share one institution, with 40 districts, 800 branches and 200
// staff. Each test makes its own records, so the order does not matter.
const own = (name: string) => `${name} ${test.info().project.name} ${Date.now() % 1_000_000}`;

/** Types in a search field and takes the first proposal. The list of a field is not one of the choices of a select. */
async function find(page: Page, field: string | RegExp, text: string) {
  await page.getByRole('combobox', { name: field, exact: true }).fill(text);
  await page.getByRole('listbox').getByRole('option').first().click();
}

test('a branch is opened below a district, edited and moved from a date', async ({ page }) => {
  const name = own('Adama');
  const code = `A${Date.now() % 10_000_000}${phone() ? 'P' : 'C'}`;
  await page.goto('/office/administration/offices');
  await expect(page.getByText(/of 84\d offices/)).toBeVisible();
  await page.getByRole('button', { name: 'New office' }).click();
  const form = page.getByRole('tabpanel');
  await form.getByRole('button', { name: 'Save' }).click();
  await expect(form.getByText('Fill in this field.').first()).toBeVisible();

  await form.getByLabel('Office name').fill(name);
  await form.getByLabel('Code').fill(code);
  await form.getByLabel('Opened on').fill('2025-01-01');
  await find(page, 'Belongs to', 'district 07');
  await form.getByRole('button', { name: 'Save' }).click();
  await expect(form.getByText('Saved.')).toBeVisible();

  await page.getByRole('tab', { name: 'All offices' }).click();
  await page.getByRole('searchbox', { name: 'Office name or code' }).fill(code);
  await expect(page.getByLabel('Offices', { exact: true }).locator('tbody tr')).toHaveCount(1);
  await page.getByRole('link', { name }).click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText(name);
  await expect(page.getByText('District 07')).toBeVisible();

  await page.getByRole('tab', { name: 'Edit' }).click();
  await page.getByLabel('Street').fill('Main road');
  await page.getByLabel('Latitude').fill('98');
  await page.getByRole('button', { name: 'Save' }).click();
  await expect(page.getByText('Write degrees, for example 8.9950.')).toBeVisible();
  await page.getByLabel('Latitude').fill('8.54');
  await page.getByRole('button', { name: 'Add a service' }).click();
  await page.getByLabel('Service', { exact: true }).fill('Teller');
  await page.getByRole('button', { name: 'Save' }).click();
  await page.getByRole('tab', { name: 'General' }).click();
  await expect(page.getByText('Main road')).toBeVisible();
  await expect(page.getByText('08:00 to 17:00')).toBeVisible();

  await page.goto('/office/administration/offices');
  await page.getByRole('tab', { name: 'Move an office' }).click();
  await find(page, 'Office', code);
  await expect(page.getByText('Belongs to District 07')).toBeVisible();
  await find(page, /New district/, 'district 08');
  await page.getByLabel('From').fill('2026-12-24');
  await page.getByRole('button', { name: 'Save' }).click();
  await expect(page.getByText('Choose a date after the business date.')).toBeVisible();
  await page.getByLabel('From').fill('2027-01-01');
  await page.getByRole('button', { name: 'Save' }).click();
  await expect(page.getByText('Saved.')).toBeVisible();
});

test('800 branches are read page by page, and one district on its own', async ({ page }) => {
  await page.goto('/office/administration/offices');
  const list = page.getByLabel('Offices', { exact: true }).locator('tbody tr');
  await expect(list).toHaveCount(25);
  const first = await list.first().textContent();
  await page.getByRole('button', { name: 'Next' }).click();
  await expect(page.getByText(/^26 to 50 of/)).toBeVisible();
  expect(await list.first().textContent()).not.toBe(first);
  await page.getByRole('button', { name: 'Previous' }).click();
  await expect(page.getByText(/^1 to 25 of/)).toBeVisible();
  await find(page, 'District or other office', 'district 11');
  await expect(page.getByText('1 to 21 of 21 offices')).toBeVisible();
});

test('a member of staff is added, and the number is hidden', async ({ page }) => {
  const last = own('Tola');
  await page.goto('/office/administration/employees');
  await page.getByRole('button', { name: 'New employee' }).click();
  await page.getByLabel('First name').fill('Selam');
  await page.getByLabel('Last name').fill(last);
  await find(page, 'Office', 'bole');
  await page.getByLabel('Joined on').fill('2024-02-01');
  await page.getByLabel('Mobile number').fill('0911');
  await page.getByRole('button', { name: 'Save' }).click();
  await expect(page.getByText('This is not a complete phone number.')).toBeVisible();
  await page.getByLabel('Mobile number').fill('0911 234 567');
  await page.getByRole('button', { name: 'Save' }).click();
  await page.getByRole('searchbox', { name: /Name, code/ }).fill(last);
  await expect(page.getByText('•4567')).toBeVisible();
  await page.getByRole('link', { name: `Selam ${last}` }).click();
  await page.getByLabel('Last name').fill(`${last} B`);
  await page.getByRole('button', { name: 'Save' }).click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText(`Selam ${last} B`);
  await expect(page.getByText(/Saved: .*4567/)).toBeVisible();
});

// Criterion A5.2, from the screen.
test('a new currency and country are added without a new version', async ({ page }) => {
  const [currency, country, name] = phone() ? ['UGX', 'UG', 'Uganda'] : ['KES', 'KE', 'Kenya'];
  await page.goto('/office/administration/currencies/new');
  await page.getByLabel('Code').fill(currency);
  await expect(page.getByLabel('Name')).not.toHaveValue('');
  await page.getByLabel('Notes and coins').fill('1000 500 200');
  await page.getByLabel('Status').selectOption('active');
  await page.getByRole('button', { name: 'Save' }).click();
  await expect(page).toHaveURL(new RegExp(`currencies/${currency}$`));
  await expect(page.getByLabel('Decimals')).toBeDisabled();

  await page.goto('/office/administration/countries/new');
  await page.getByRole('combobox', { name: 'Country' }).selectOption(country);
  await expect(page.getByRole('textbox', { name: 'Name' })).toHaveValue(name);
  await page.getByLabel('Copy the rules of').selectOption('ET');
  await page.getByLabel('Base currency').selectOption(currency);
  await page.getByLabel('Phone code').fill('');
  await page.getByRole('button', { name: 'Save' }).click();
  await expect(page.getByText('Write the digits only, for example 251.')).toBeVisible();
  await page.getByLabel('Phone code').fill(phone() ? '256' : '254');
  await page.getByLabel('Status').selectOption('active');
  await page.getByRole('button', { name: 'Save' }).click();
  await expect(page).toHaveURL(new RegExp(`countries/${country}$`));
  await page.goto('/office/administration/countries');
  await expect(page.getByRole('link', { name })).toBeVisible();
});

test('a holiday is added and made inactive', async ({ page }) => {
  const name = own('Holiday');
  await page.goto('/office/administration/all-organization/calendar');
  await page.getByRole('button', { name: 'New holiday' }).click();
  await page.getByLabel('Name').fill(name);
  await page.getByLabel('From').fill('2027-01-07');
  await find(page, 'Office', 'head');
  await page.getByRole('button', { name: 'Save' }).click();
  await page.getByRole('button', { name: `Edit ${name}` }).click();
  await page.getByLabel('Status').selectOption('inactive');
  await page.getByRole('button', { name: 'Save' }).click();
  await expect(page.getByRole('row').filter({ hasText: name }).getByText('Inactive')).toBeVisible();
});

test('two people at the same form: the second one is told', async ({ page, context }) => {
  const name = own('Fund');
  const address = '/office/administration/all-organization/funds';
  await page.goto(address);
  await page.getByRole('button', { name: 'New fund' }).click();
  await page.getByLabel('Fund name').fill(name);
  await page.getByRole('button', { name: 'Save' }).click();
  const other = await context.newPage();
  await other.goto(address);
  for (const p of [page, other]) await p.getByRole('button', { name: `Edit ${name}` }).click();
  await page.getByLabel('Fund name').fill(`${name} one`);
  await page.getByRole('button', { name: 'Save' }).click();
  await expect(page.getByText(`${name} one`)).toBeVisible();
  await other.getByLabel('Fund name').fill(`${name} two`);
  await other.getByRole('button', { name: 'Save' }).click();
  await expect(other.getByText('Somebody else changed this meanwhile.')).toBeVisible();
});

test('what is always on has no button', async ({ page }) => {
  await page.goto('/office/administration/all-system/configuration');
  const row = page.getByRole('row').filter({ hasText: 'Every change needs a second person' });
  await expect(row).toContainText('Always on');
  await expect(row.getByRole('button')).toHaveCount(0);
});
