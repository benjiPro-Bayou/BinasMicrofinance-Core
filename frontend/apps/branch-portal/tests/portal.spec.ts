import type { Page } from '@playwright/test';
import { givePassword, password, second, send, shownCode } from '../../../tests/people';
import { expect, phone, readable, test } from '../../../tests/quiet';

/** Opens the list of the kinds of work, on top of the menu. */
async function openSwitch(page: Page) {
  if (phone()) await page.getByRole('button', { name: 'Menu', exact: true }).click();
  await page.getByRole('button', { name: /change workspace/ }).click();
}

test('one sign in opens both portals, and the switch leads from one to the other', async ({ page }) => {
  await page.goto('/office/administration');
  await openSwitch(page);
  await page.getByRole('group', { name: 'Branch portal' }).getByRole('link', { name: 'Teller' }).click();
  await expect(page).toHaveURL(/\/branch\/teller$/);
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('My drawer');
  await expect(page.getByText('Test copy. Samples only.')).toBeVisible();
  await openSwitch(page);
  await page.getByRole('link', { name: 'Branch manager' }).click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Overview');
  await page.goto('/branch'); // opens with the work of the last time
  await expect(page).toHaveURL(/\/branch\/branch-manager$/);
  await openSwitch(page);
  await page.getByRole('group', { name: 'Office portal' }).getByRole('link', { name: 'Accounting' }).click();
  await expect(page).toHaveURL(/\/office\/accounting$/);
});

test('without a sign in, the branch portal asks for it and goes on to the page', async ({ browser }) => {
  const context = await browser.newContext({ storageState: { cookies: [], origins: [] } });
  const page = await context.newPage();
  await page.goto('/branch/supervisor/to-check');
  await expect(page).toHaveURL(/\/branch\/sign-in\?to=%2Fsupervisor%2Fto-check$/);
  await givePassword(page, `${phone() ? 'phone' : 'computer'}.second`, password);
  await page.getByLabel('Code').fill(await shownCode(page, 6));
  await page.getByRole('button', { name: 'Go on' }).click();
  await expect(page).toHaveURL(/\/branch\/supervisor\/to-check$/);
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('To check and my requests');
  await context.close();
});

test('the menu of a teller shows what is still to come', async ({ page }) => {
  await page.goto('/branch/teller/bills');
  await page.getByRole('link', { name: 'Cash salary' }).last().click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Cash salary');
  await expect(page.getByText('It comes with: Salaries.')).toBeVisible();
  const tabs = page.getByRole('navigation', { name: 'Counter' });
  await expect(tabs.getByRole('link', { name: 'Cash salary' })).toHaveAttribute('aria-current', 'page');
  await tabs.getByRole('link', { name: 'Exchange' }).click();
  await expect(page).toHaveURL(/\/branch\/teller\/exchange$/);
  if (phone()) await page.getByRole('button', { name: 'Search', exact: true }).click();
  const box = page.getByRole('combobox', { name: 'Search clients, accounts and the menu' });
  await box.fill('late');
  await expect(page.getByText('Nothing found')).toBeVisible();
  await box.fill('portfolio risk');
  await box.press('Enter');
  await expect(page).toHaveURL(/branch-manager\/portfolio-at-risk$/);
  await page.goto('/branch/teller/nothing');
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Page not found');
});

test('a request made in the office is checked in the branch and corrected where it was made', async ({ page, browser }) => {
  const name = `Well ${test.info().project.name} ${Date.now() % 1_000_000}`;
  await page.goto('/office/administration/all-organization/funds');
  await page.getByRole('button', { name: 'New fund' }).click();
  await page.getByLabel('Fund name').fill(name);
  const id = await send(page);

  const other = await (await browser.newContext({ storageState: second() })).newPage();
  await other.goto('/branch/supervisor/to-check');
  await other.getByRole('searchbox', { name: 'Number, record or maker' }).fill(name);
  const list = other.getByLabel('To check', { exact: true });
  await expect(list.locator('tbody tr')).toHaveCount(1);
  await expect(list.locator('thead')).toBeVisible({ visible: !phone() }); // rows are cards on a phone
  await list.locator('tbody tr', { hasText: name }).getByRole('link', { name: 'Check', exact: true }).click();
  await expect(other).toHaveURL(/\/branch\/supervisor\/to-check\/.+/);
  await other.getByLabel('Reason, for reject and send back').fill('Write the year too');
  await other.getByRole('button', { name: 'Send back' }).click();
  await expect(other.getByText('Sent back', { exact: true }).first()).toBeVisible();
  await other.context().close();

  await page.goto('/branch/teller/to-check');
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('My requests');
  await page.goto(`/branch/teller/to-check/${id}`);
  await expect(page.getByRole('link', { name: 'My requests', exact: true }).last()).toBeVisible();
  await page.getByRole('button', { name: 'Correct it' }).click();
  await expect(page).toHaveURL(/\/office\/administration\/all-organization\/funds$/);
  await expect(page.getByText('You are correcting')).toBeVisible();
  await page.getByRole('button', { name: 'New fund' }).click();
  await expect(page.getByLabel('Fund name')).toHaveValue(name);
  await page.goto(`/branch/teller/to-check/${id}`);
  await page.getByRole('button', { name: 'Take back' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Take it back' }).click();
  await expect(page.getByText('Taken back', { exact: true }).first()).toBeVisible();
});

test('a branch manager opens a report', async ({ page }) => {
  await page.goto('/branch/branch-manager/reports');
  await page.getByRole('searchbox', { name: 'Report name' }).fill('open offices');
  await page.getByRole('link', { name: 'Open offices' }).click();
  await expect(page).toHaveURL(/\/branch\/branch-manager\/reports\/.+/);
  await page.getByRole('button', { name: 'Run report' }).click();
  await expect(page.getByText(/number RP-\d+/)).toBeVisible();
});

test('a branch manager finds the reports that were made, and those sent by time', async ({ page }) => {
  await page.goto('/branch/branch-manager/reports?tab=kept');
  await expect(page.getByRole('table', { name: 'Made for me' })).toBeVisible();
  await page.getByRole('tab', { name: 'Sent by time' }).click();
  await expect(page.getByRole('table', { name: 'Sent by time' })).toBeVisible();
  await page.getByRole('link', { name: 'Send a report by time' }).click();
  await expect(page).toHaveURL(/\/branch\/branch-manager\/reports\/by-time\/new$/);
  await expect(page.getByRole('combobox', { name: /^Report/ })).toBeVisible();
});

test('only our own scripts run', async ({ request }) => {
  const policy = async () => (await request.get('/branch/teller')).headers()['content-security-policy']!;
  const one = await policy();
  expect(one).not.toContain("script-src 'self' 'unsafe-inline'");
  expect(one).not.toBe(await policy());
  expect((await request.get('/branch')).headers()['content-security-policy']).toContain('strict-dynamic');
});

for (const path of ['teller', 'teller/to-check', 'supervisor/field-work', 'branch-manager/field-work', 'branch-manager/field-phones', 'teller/deposit', 'teller/profile', 'teller/notifications', 'teller/cash-count', 'teller/to-accept', 'teller/vault-requests', 'teller/teller-to-teller', 'teller/end-of-day', 'supervisor/to-check', 'supervisor/tellers', 'supervisor/cashiers', 'supervisor/vault', 'supervisor/cash-book', 'branch-manager/branch-cash', 'supervisor/reports', 'branch-manager', 'branch-manager/to-check', 'branch-manager/reports', 'branch-manager/reports?tab=kept', 'branch-manager/reports/by-time/new']) {
  test(`${path} can be used with a screen reader and does not scroll sideways`, async ({ page }) => {
    await page.goto(`/branch/${path}`);
    await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
    await expect(page.locator('.loading-line')).toHaveCount(0);
    await openSwitch(page);
    await readable(page, '.side nav'); // the open switch lies over a part of the menu
    await page.keyboard.press('Escape');
    await readable(page);
  });
}

test('the counter can be used with very large letters', async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem('binas-text-size', '150'));
  for (const path of ['teller', 'teller/deposit', 'teller/withdrawal', 'teller/remittance', 'teller/other-bank', 'teller/bills', 'supervisor/vault']) {
    await page.goto(`/branch/${path}`);
    await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
    await expect(page.locator('.loading-line')).toHaveCount(0);
    expect(await page.evaluate(() => getComputedStyle(document.documentElement).fontSize)).toBe('24px');
    await readable(page);
  }
});
