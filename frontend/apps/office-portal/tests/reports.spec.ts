import { readFile } from 'node:fs/promises';
import type { Page } from '@playwright/test';
import { change, send } from '../../../tests/people';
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
