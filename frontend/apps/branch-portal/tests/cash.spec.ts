import { newRequestNumber } from '@binas/api-client';
import type { Page } from '@playwright/test';
import { approve, change, second, send } from '../../../tests/people';
import { expect, test } from '../../../tests/quiet';

const site = 'http://127.0.0.1:3101';

/** One day of a drawer, from the bank to the closed office. Each run has its own office. */
test('a teller opens a drawer, counts, brings cash back and closes with a difference', async ({ page, browser }) => {
  test.setTimeout(120_000);
  const offices = await (await page.request.get(`/v1/offices?search=B-${2 + (Date.now() % 700)}`)).json() as { items: { id: string; name: string }[] };
  const office = offices.items[0]!;
  const choose = async () => {
    const field = page.getByRole('combobox', { name: 'Office' });
    await field.fill(office.name);
    await page.getByRole('option').filter({ hasText: office.name }).first().click();
    await expect(page.locator('.crumb')).toContainText(office.name);
  };

  // The supervisor adds a drawer with a limit, and gives it to a cashier.
  const name = `Window ${Date.now() % 100_000}`;
  await page.goto('/branch/supervisor/tellers');
  await choose();
  await page.getByRole('button', { name: 'New drawer' }).click();
  await page.getByLabel('Name').fill(name);
  await page.getByRole('button', { name: 'Set the most cash' }).click();
  await page.getByLabel('Most cash in the drawer').fill('3,000.00');
  await change(page);
  await page.getByRole('link', { name }).click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText(name);
  const drawer = page.url().split('/').at(-1)!;
  const { id: me } = await (await page.request.get('/v1/me')).json() as { id: string };
  const given = await page.request.put(`/v1/drawers/${drawer}/cashiers/${newRequestNumber()}`, {
    data: { version: 0, user_id: me, starts_on: '2026-12-01', ends_on: '2027-12-31' }, headers: { 'Request-Number': newRequestNumber(), Origin: site },
  });
  await approve((await given.json() as { request_id: string }).request_id);
  await expect(page.getByRole('table', { name: 'Cashiers' }).getByRole('button', { name: /^Change the days of/ })).toBeVisible();

  await page.goto('/branch/supervisor/vault');
  await page.getByRole('tab', { name: 'With the bank' }).click();
  await page.getByRole('textbox', { name: 'Pieces of 200', exact: true }).fill('20');
  await expect(page.getByText('ETB 4,000.00')).toBeVisible();
  await change(page);
  await page.getByRole('tab', { name: 'Now' }).click();
  await expect(page.getByRole('table', { name: 'Cash of the office' }).getByText('4,000.00').first()).toBeVisible();

  // The drawer opens, and the cash counts only after the teller has accepted it.
  await page.goto('/branch/teller');
  await page.getByLabel('Drawer').selectOption({ label: name });
  await page.getByRole('button', { name: 'Ask for cash from the vault' }).click();
  await page.getByLabel('Cash from the vault').fill('2,000');
  await change(page);
  await page.getByRole('link', { name: 'Count and accept it' }).click();
  await page.getByRole('button', { name: 'Count', exact: true }).click();
  await page.getByRole('textbox', { name: 'Pieces of 200', exact: true }).fill('9');
  await page.getByRole('button', { name: 'Accept ETB 2,000.00' }).click();
  await expect(page.getByText('Your count is not the same as what was sent.')).toBeVisible();
  await page.getByRole('textbox', { name: 'Pieces of 200', exact: true }).fill('10');
  await page.getByRole('button', { name: 'Accept ETB 2,000.00' }).click();
  await expect(page.getByText('ETB 2,000.00 is in your drawer now.')).toBeVisible();

  await page.goto('/branch/teller/cash-count');
  await page.getByRole('textbox', { name: 'Pieces of 200', exact: true }).fill('9');
  await page.getByRole('button', { name: 'Save count' }).click();
  await expect(page.getByText('The count is saved with a difference of -200.00')).toBeVisible();

  await page.goto('/branch/teller/vault-requests');
  await page.getByRole('tab', { name: 'Bring cash back' }).click();
  await page.getByRole('textbox', { name: 'Pieces of 200', exact: true }).fill('1');
  await change(page);

  // One note is missing at the end. The supervisor sends the request back, and it is corrected.
  await page.goto('/branch/teller/end-of-day');
  await page.getByRole('textbox', { name: 'Pieces of 200', exact: true }).fill('8');
  await page.getByRole('button', { name: 'Send for approval', exact: true }).click();
  await expect(page.getByLabel('Reason for the difference')).toHaveAttribute('aria-invalid', 'true');
  await page.getByLabel('Reason for the difference').fill('One note');
  const id = await send(page);
  const other = await (await browser.newContext({ storageState: second() })).newPage();
  await other.goto(`/branch/supervisor/to-check/${id}`);
  await other.getByLabel('Reason, for reject and send back').fill('Write more about it');
  await other.getByRole('button', { name: 'Send back' }).click();
  await expect(other.getByText('Sent back', { exact: true }).first()).toBeVisible();
  await other.context().close();
  await page.goto(`/branch/teller/to-check/${id}`);
  await page.getByRole('button', { name: 'Correct it' }).click();
  await expect(page).toHaveURL(/\/teller\/end-of-day$/);
  await expect(page.getByRole('textbox', { name: 'Pieces of 200', exact: true })).toHaveValue('8');
  await page.getByLabel('Reason for the difference').fill('One note was given by mistake');
  await change(page);
  await expect(page.getByText('Your drawer is closed. Open it first.')).toBeVisible();

  // The office closes its day, and the cash book shows the difference.
  await page.goto('/branch/supervisor/vault');
  await page.getByRole('tab', { name: 'Close the day' }).click();
  await page.getByRole('textbox', { name: 'Pieces of 200', exact: true }).fill('19');
  await change(page);
  await expect(page.getByText(/is closed by/)).toBeVisible();
  await page.goto('/branch/supervisor/cash-book');
  const book = page.getByRole('table', { name: 'Cash book' });
  await expect(book.getByRole('row').filter({ hasText: name })).toContainText('-200.00');
  await page.getByRole('tab', { name: 'Counts' }).click();
  await page.getByRole('button', { name: 'With a difference' }).click();
  await expect(page.getByText('One note was given by mistake')).toBeVisible();
  await noProblems(page);
});

test('a cashier is found by name, and the days are sent for approval', async ({ page }) => {
  await page.goto('/branch/supervisor/tellers');
  await expect(page.getByRole('table', { name: 'Drawers' })).toBeVisible();
  await page.getByRole('button', { name: 'New drawer' }).click();
  await page.getByLabel('Name').fill(`Head ${Date.now() % 100_000}`);
  await change(page);
  await page.goto('/branch/supervisor/cashiers');
  await page.getByRole('tab', { name: 'Assign a cashier' }).click();
  await page.getByRole('button', { name: 'Send for approval', exact: true }).click();
  await expect(page.getByRole('combobox', { name: 'Cashier' })).toHaveAttribute('aria-invalid', 'true');
  await page.getByRole('combobox', { name: 'Cashier' }).fill('phone');
  await page.getByRole('listbox', { name: 'Cashier' }).getByRole('option').first().click();
  await page.getByLabel(/^From/).fill('2027-01-01');
  await page.getByLabel(/^To/).fill('2027-01-31');
  await send(page);
});

const noProblems = async (page: Page) => expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0);
