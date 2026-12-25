import type { Browser, Page } from '@playwright/test';
import { pick } from '../../../tests/clients';
import { ownBranch } from '../../../tests/limits';
import { change, second, send } from '../../../tests/people';
import { expect, phone, readable, test } from '../../../tests/quiet';

const own = (name: string) => `${name} ${test.info().project.name} ${Date.now() % 1_000_000}`;
const checker = async (browser: Browser) => (await browser.newContext({ storageState: second() })).newPage();
const funds = '/office/administration/all-organization/funds';

async function askFund(page: Page, name: string, note = '') {
  await page.goto(funds);
  await page.getByRole('button', { name: 'New fund' }).click();
  await page.getByLabel('Fund name').fill(name);
  await page.getByLabel('Note for the second person').fill(note);
  return send(page);
}

test('a change waits, is sent back, corrected and approved', async ({ page, browser }) => {
  const name = own('School');
  const id = await askFund(page, name, 'New gift for schools');
  await page.reload();
  await expect(page.getByText(name)).toHaveCount(0); // nothing changed yet

  // The maker cannot answer the own request.
  await page.goto(`/office/administration/to-check/${id}`);
  await expect(page.getByText('You cannot check your own request.')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Approve' })).toHaveCount(0);

  const other = await checker(browser);
  await other.goto('/office/administration/to-check');
  await other.getByRole('searchbox', { name: 'Number, record or maker' }).fill(name);
  await expect(other.getByLabel('To check', { exact: true }).locator('tbody tr')).toHaveCount(1);
  await other.getByLabel('To check', { exact: true }).locator('tbody tr', { hasText: name }).getByRole('link', { name: 'Check', exact: true }).click();
  await expect(other.getByText('New gift for schools')).toBeVisible();
  await expect(other.getByLabel('What changes').getByText(name)).toBeVisible();
  await other.getByRole('button', { name: 'Send back' }).click();
  await expect(other.getByText('Fill in this field.')).toBeVisible();
  await other.getByLabel('Reason, for reject and send back').fill('Write the year too');
  await other.getByRole('button', { name: 'Send back' }).click();
  await expect(other.getByText('Sent back', { exact: true }).first()).toBeVisible();

  // The page of the maker hears it without a click.
  await expect(page.getByText(/wrote: Write the year too/)).toBeVisible();
  await page.getByRole('button', { name: 'Correct it' }).click();
  await expect(page.getByText('You are correcting')).toBeVisible();
  await page.getByRole('button', { name: 'New fund' }).click();
  await expect(page.getByLabel('Fund name')).toHaveValue(name);
  await page.getByLabel('Fund name').fill(`${name} 2027`);
  const again = await send(page);
  await expect(page.getByText('You are correcting')).toHaveCount(0);

  await other.goto(`/office/administration/to-check/${again}`);
  await expect(other.getByRole('link', { name: 'The request that was sent back' })).toBeVisible();
  await other.getByRole('button', { name: 'Approve', exact: true }).click();
  await expect(other.getByText('Approved', { exact: true }).first()).toBeVisible();
  await page.goto(funds);
  await expect(page.getByText(`${name} 2027`)).toBeVisible();
  await other.context().close();
});

test('several requests are approved together, and one is taken back', async ({ page, browser }) => {
  const word = own('Pump');
  await askFund(page, `${word} a`);
  await askFund(page, `${word} b`);
  const late = await askFund(page, `${word} c`);
  await page.goto(`/office/administration/to-check/${late}`);
  await page.getByRole('button', { name: 'Take back' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Take it back' }).click();
  await expect(page.getByText('Taken back', { exact: true }).first()).toBeVisible();

  const other = await checker(browser);
  await other.goto('/office/administration/to-check');
  await other.getByRole('searchbox', { name: 'Number, record or maker' }).fill(word);
  const boxes = other.getByRole('checkbox', { name: /^Choose request/ });
  await expect(boxes).toHaveCount(2);
  for (const box of await boxes.all()) await box.check();
  await other.getByRole('button', { name: 'Approve selected' }).click();
  await expect(other.getByRole('dialog').getByRole('listitem')).toHaveCount(2);
  await other.getByRole('dialog').getByRole('button', { name: 'Approve' }).click();
  await expect(other.getByRole('dialog').getByText('Approved')).toHaveCount(2);
  await other.getByRole('dialog').getByRole('button', { name: 'Close' }).click();
  await expect(other.getByText('Nothing waits for you.')).toBeVisible();
  await other.getByRole('tab', { name: 'Done' }).click();
  await other.getByRole('searchbox', { name: 'Number, record or maker' }).fill(word);
  await expect(other.getByLabel('Done', { exact: true }).locator('tbody tr')).toHaveCount(2);
  await other.context().close();
});

test('who checks is changed for one office, with a reason', async ({ page }) => {
  await page.goto('/office/administration/maker-and-checker');
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Maker and checker');
  await page.getByRole('button', { name: 'Organization', exact: true }).last().click();
  await page.getByRole('link', { name: /^Change who checks: .*money source/ }).first().click();
  await page.getByRole('button', { name: 'New rule' }).click();
  await page.getByRole('combobox', { name: 'Office' }).fill(phone() ? 'district 21' : 'district 22');
  await page.getByRole('listbox', { name: 'Office' }).getByRole('option').first().click();
  await page.getByRole('combobox', { name: /^Checker/ }).selectOption('A role');
  await page.getByRole('combobox', { name: /^Role/ }).selectOption({ label: 'Administrator' });
  await page.getByRole('button', { name: 'Send for approval' }).click();
  await expect(page.getByText('Fill in this field.')).toBeVisible();
  await page.getByLabel('Reason').fill('Head office wants to know');
  await change(page);
  await page.reload();
  await expect(page.getByLabel('Rules', { exact: true }).getByRole('row').filter({ hasText: phone() ? 'District 21' : 'District 22' })).toContainText('Administrator');
});

test('the waiting time is a setting', async ({ page }) => {
  test.skip(phone(), 'one record for the whole institution, so only one of the two changes it');
  await page.goto('/office/administration/maker-and-checker');
  await page.getByRole('tab', { name: 'Waiting time' }).click();
  await page.getByLabel('Reminder after').fill('45');
  await change(page);
  await page.reload();
  await page.getByRole('tab', { name: 'Waiting time' }).click();
  await expect(page.getByLabel('Reminder after')).toHaveValue('45');
});

test('a new color and logo are seen by everybody after the approval', async ({ page, browser }) => {
  test.skip(phone(), 'one look for the whole institution');
  await page.goto('/office/administration/theme');
  await page.getByLabel('Main color').fill('#0B5D44');
  const picture = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==', 'base64');
  await page.getByLabel('Logo').setInputFiles({ name: 'logo.png', mimeType: 'image/png', buffer: picture });
  await expect(page.getByAltText('Your logo')).toBeVisible();
  const id = await send(page);
  const other = await checker(browser);
  await other.goto(`/office/administration/to-check/${id}`);
  await expect(other.getByAltText('The new logo')).toBeVisible();
  await other.getByRole('button', { name: 'Approve', exact: true }).click();
  await expect(other.getByText('Approved', { exact: true }).first()).toBeVisible();
  const outside = await (await browser.newContext({ storageState: { cookies: [], origins: [] } })).newPage();
  await outside.goto('/office/sign-in');
  await expect(outside.locator('.gate > header')).toHaveCSS('background-color', 'rgb(11, 93, 68)');
  await expect(outside.locator('.gate-brand img')).toBeVisible();
  await outside.context().close();
  await other.context().close();
});

test('one office gets its own amounts for the counter, and loses them again', async ({ page }) => {
  const office = await ownBranch(page, 11);
  const open = async () => { await page.goto('/office/administration/maker-and-checker'); await page.getByRole('tab', { name: 'At the counter' }).click(); };
  await open();
  await page.getByRole('button', { name: 'Rule for one office' }).click();
  await pick(page, 'Branch or district', office.name);
  await page.getByLabel(/^Without a second person/).fill('3,000');
  await page.getByLabel(/^Clients of other branches/).fill('7,500');
  await page.getByLabel('Reason').fill('A small branch');
  await readable(page);
  await change(page);
  await open();
  const row = page.getByRole('table', { name: 'Amounts of the counter' }).getByRole('row').filter({ hasText: office.name });
  await expect(row).toContainText('ETB 3,000.00');
  await page.getByRole('button', { name: `End the rule for ${office.name}` }).click();
  await page.getByLabel('Reason').fill('Like all others');
  await change(page);
  await open();
  await expect(page.getByRole('table', { name: 'Amounts of the counter' })).toBeVisible();
  await expect(row).toHaveCount(0);
});
