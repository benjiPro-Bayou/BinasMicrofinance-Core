import { readFile } from 'node:fs/promises';
import { newRequestNumber } from '@binas/api-client';
import type { Page } from '@playwright/test';
import { change, send, sendBack } from '../../../tests/people';
import { expect, phone, test } from '../../../tests/quiet';

const run = (page: Page) => page.getByRole('button', { name: 'Run report' }).click();

/** A required field, whose label ends with a star. */
const day = (page: Page, name: string) => page.getByLabel(new RegExp(`^${name} \\*$`));

test('the trial balance is made, and says who made it and from when', async ({ page }) => {
  await page.goto('/office/accounting/trial-balance');
  await page.getByRole('tab', { name: 'Files and printing' }).click();
  await expect(day(page, 'To')).toHaveValue(/^\d{4}-\d\d-\d\d$/);
  await run(page);
  await expect(page.getByText(/Made .* by .*, number RP-\d+\. The last day is still open/)).toBeVisible();
  const table = page.getByLabel('Trial balance', { exact: true });
  await expect(table).toBeVisible();
  await day(page, 'From').fill('2026-12-02');
  await expect(page.getByText('The choices changed. Run the report again.')).toBeVisible();
  await expect(table).toBeHidden();
  await day(page, 'To').fill('2026-12-01');
  await run(page);
  await expect(page.getByText('The end comes after the start.')).toBeVisible();
});

test('a report leaves the system as a file, and the list of runs shows it', async ({ page }) => {
  await page.goto('/office/back-office/reports');
  await page.getByLabel('Report name').fill('offices and');
  await page.getByRole('link', { name: 'Offices and staff' }).click();
  await run(page);
  const [file] = await Promise.all([page.waitForEvent('download'), page.getByRole('button', { name: 'CSV' }).click()]);
  expect(file.suggestedFilename()).toMatch(/\.csv$/);
  const text = await readFile(await file.path(), 'utf8');
  expect(text).toContain('District');
  const number = /RP-\d+/.exec(text)![0];
  const [book] = await Promise.all([page.waitForEvent('download'), page.getByRole('button', { name: 'Excel' }).click()]);
  expect((await readFile(await book.path())).subarray(0, 2).toString()).toBe('PK');

  // The browser of the test has no printer; the page asks for it only when all rows are there.
  await page.evaluate(() => { window.print = () => document.body.setAttribute('data-printed', 'yes'); });
  await page.getByRole('button', { name: 'Print or PDF' }).click();
  await expect(page.locator('body')).toHaveAttribute('data-printed', 'yes');

  await page.goto('/office/administration/reports');
  await page.getByRole('tab', { name: 'Made and exported' }).click();
  await page.getByLabel('What').selectOption('CSV');
  await expect(page.getByLabel('Made and exported').locator('tbody').getByText(number, { exact: true })).toBeVisible();
});

test('the first page shows figures that are worked out already', async ({ page }) => {
  await page.goto('/office/back-office');
  const offices = page.locator('.card', { has: page.getByRole('heading', { name: 'Open offices' }) });
  await expect(offices.locator('.figure')).toHaveText(/^\d+$/);
  await expect(page.locator('.bars li').first()).toBeVisible();
});

test('a new report is tried, sent, approved and then open to others', async ({ page }) => {
  const name = `Levels ${phone() ? 'on a phone' : 'on a computer'}`;
  await page.goto('/office/administration/reports');
  await page.getByRole('link', { name: 'New report' }).click();
  await expect(page.getByRole('heading', { name: 'New report' })).toBeVisible();
  await page.getByLabel('Report name').fill(name);
  await page.getByLabel('What it shows').fill('Offices of each level');
  const query = page.getByLabel('Query', { exact: false }).first();
  await query.fill('DELETE FROM report.organisation_offices');
  await page.getByRole('button', { name: 'Try the query' }).click();
  await expect(page.locator('.note.bad')).toBeVisible();
  await query.fill('SELECT level AS "Level", count(*) AS "Offices" FROM report.organisation_offices GROUP BY 1 ORDER BY 1');
  await page.getByLabel('Columns with a total').fill('Offices');
  await page.getByRole('button', { name: 'Try the query' }).click();
  await expect(page.getByLabel(name, { exact: true }).getByText('Total')).toBeVisible();

  await page.getByLabel('Stands on the first page').check();
  await change(page);
  await page.goto('/office/back-office/one-report');
  await page.getByLabel('Report', { exact: true }).selectOption(name);
  await run(page);
  await expect(page.getByLabel(name, { exact: true }).getByText('Total')).toBeVisible();
});

test('a report that is changed waits for a second person', async ({ page }) => {
  test.skip(phone(), 'both sizes would change the same report');
  await page.goto('/office/administration/reports');
  await page.getByRole('link', { name: 'Employment letter' }).click();
  await expect(page.getByLabel('Text of the letter')).toHaveValue(/To whom it may concern/);
  await page.getByLabel('What it shows').fill('Says that somebody works with us.');
  await send(page);
  await page.goto('/office/back-office/reports');
  await expect(page.getByText('Says that somebody works here')).toBeVisible();
});

test('a report is made in the background, kept, and opened again', async ({ page }) => {
  await page.goto('/office/back-office/reports');
  await page.getByLabel('Report name').fill('offices and');
  await page.getByRole('link', { name: 'Offices and staff' }).click();
  await page.getByRole('button', { name: 'Make it in the background' }).click();
  await expect(page.getByRole('link', { name: 'Made for me' })).toBeVisible();
  // The same report to read in the portal, as those get it who may not take files out.
  const id = new URL(page.url()).searchParams.get('report');
  const asked = await page.request.post(`/v1/reports/${id}/kept`, { data: { choices: {}, form: 'screen' }, headers: { 'Request-Number': newRequestNumber(), Origin: 'http://127.0.0.1:3101' } });
  expect(asked.ok(), await asked.text()).toBe(true);
  await page.goto('/office/back-office/reports?tab=kept');
  const rows = page.getByLabel('Made for me', { exact: true }).locator('tbody tr').filter({ hasText: /Offices and staff RP-\d+/ });
  const toRead = rows.nth(0).getByRole('link', { name: 'Open' });
  const asFile = rows.nth(1).getByRole('button', { name: /^Take the file/ });
  await expect(toRead).toBeVisible({ timeout: 30_000 });
  await expect(asFile).toBeVisible({ timeout: 30_000 });
  const [file] = await Promise.all([page.waitForEvent('download'), asFile.click()]);
  expect((await readFile(await file.path())).subarray(0, 2).toString()).toBe('PK');
  await toRead.click();
  await expect(page.getByRole('heading', { name: 'Offices and staff' })).toBeVisible();
  await expect(page.getByLabel('Offices and staff', { exact: true })).toBeVisible();
});

test('a report is sent by time once a second person says yes, and a correction keeps the choices', async ({ page }) => {
  await page.goto('/office/back-office/reports?tab=by-time');
  await page.getByRole('link', { name: 'Send a report by time' }).click();
  await page.getByRole('combobox', { name: /^Report/ }).selectOption({ label: 'Offices and staff' });
  await page.getByLabel('How often').selectOption('Every week');
  await page.getByLabel('Day of the week').selectOption('Friday');
  await page.getByLabel(/^Hour/).fill('06:30');
  await page.getByRole('button', { name: 'Send for approval', exact: true }).click();
  await expect(page.getByText('Fill in this field.')).toBeVisible();
  await page.getByRole('checkbox', { name: 'Accountant' }).check();
  const id = await send(page);
  await sendBack(id, 'Please send it on Monday.');
  await page.goto(`/office/back-office/to-check/${id}`);
  await page.getByRole('button', { name: 'Correct it' }).click();
  await expect(page.getByLabel('Day of the week')).toHaveValue('5');
  await expect(page.getByLabel(/^Hour/)).toHaveValue('06:30');
  await expect(page.getByRole('checkbox', { name: 'Accountant' })).toBeChecked();
  await page.getByLabel('Day of the week').selectOption('Monday');
  await change(page);
  await page.goto('/office/back-office/reports?tab=by-time');
  const row = page.getByLabel('Sent by time', { exact: true }).locator('tbody tr').filter({ hasText: 'Every Monday, 06:30' }).first();
  await expect(row).toContainText('Accountant');
  await row.getByRole('link', { name: 'Offices and staff' }).click();
  await expect(page.getByText('It was not sent yet.')).toBeVisible();
});
