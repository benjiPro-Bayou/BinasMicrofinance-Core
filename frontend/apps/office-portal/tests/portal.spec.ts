import AxeBuilder from '@axe-core/playwright';
import { expect, phone, test } from '../../../tests/quiet';

test('the menu leads to a page and shows where one is', async ({ page }) => {
  await page.goto('/office');
  await expect(page).toHaveURL(/\/office\/back-office$/);
  await expect(page.getByText('Test copy. Samples only.')).toBeVisible();
  if (phone()) {
    await page.getByRole('button', { name: 'Menu', exact: true }).click();
    await page.getByRole('button', { name: /change workspace/ }).click();
    await page.getByRole('link', { name: 'Administration' }).click();
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('Administration');
    await page.getByRole('button', { name: 'Menu', exact: true }).click();
    await page.getByRole('button', { name: 'Organization' }).click();
    await page.locator('.fly.open').getByRole('link', { name: 'Employees' }).click();
    await expect(page.locator('.side')).toBeHidden();
  } else {
    await expect(page.getByText('24 Dec 2026')).toBeVisible();
    await page.getByRole('button', { name: /change workspace/ }).click();
    await page.getByRole('link', { name: 'Administration' }).click();
    await page.getByRole('link', { name: 'Organization' }).hover();
    await page.locator('.fly').getByRole('link', { name: 'Employees' }).click();
  }
  await expect(page).toHaveURL(/administration\/employees$/);
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Employees');
  const tabs = page.getByRole('navigation', { name: 'Organization' });
  await expect(tabs.getByRole('link', { name: 'Employees' })).toHaveAttribute('aria-current', 'page');
  await tabs.getByRole('link', { name: 'Office limits' }).click();
  await expect(page.getByText('It comes with: a later stage.')).toBeVisible();
});

test('the search finds a page with the keyboard', async ({ page }) => {
  await page.goto('/office/back-office');
  if (phone()) await page.getByRole('button', { name: 'Search', exact: true }).click();
  const box = page.getByRole('combobox', { name: 'Search the menu' });
  await box.fill('zzz');
  await expect(page.getByText('Nothing found')).toBeVisible();
  await box.fill('trial');
  await box.press('Enter');
  await expect(page).toHaveURL(/accounting\/trial-balance$/);
});

test('one of 800 offices is found by typing', async ({ page }) => {
  await page.goto('/office/parts');
  await page.getByRole('tab', { name: 'Form' }).click();
  const office = page.getByRole('combobox', { name: 'Office' });
  await office.fill('branch 742');
  await expect(page.getByRole('listbox', { name: 'Office' }).getByRole('option')).toHaveCount(1);
  await office.press('ArrowDown');
  await office.press('Enter');
  await expect(office).toHaveValue('Branch 742');
  await page.getByRole('button', { name: 'Ask to block' }).first().click();
  await expect(page.getByRole('button', { name: 'Go back' })).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(page.getByRole('dialog')).toBeHidden();
});

test('a list filters, and is a list of cards on a phone', async ({ page }) => {
  await page.goto('/office/parts');
  const list = page.getByLabel('Clients', { exact: true });
  await expect(list.locator('tbody tr')).toHaveCount(6);
  await page.getByRole('button', { name: 'Pending' }).click();
  await expect(list.locator('tbody tr')).toHaveCount(1);
  await expect(list.locator('thead')).toBeVisible({ visible: !phone() });
  await page.getByRole('searchbox', { name: 'Name, account or phone' }).fill('nobody');
  await expect(page.getByText('No client fits this search.')).toBeVisible();
});

test('a color that hides the words is refused', async ({ page }) => {
  await page.goto('/office/administration/theme');
  const color = page.getByLabel('Main color');
  const action = page.getByTestId('preview').getByRole('button', { name: 'Main action' });
  await color.fill('#0B5D44');
  await expect(action).toHaveCSS('background-color', 'rgb(11, 93, 68)');
  await color.fill('#E07B00');
  await expect(page.getByText('White words cannot be read well')).toBeVisible();
  await expect(action).not.toHaveCSS('background-color', 'rgb(224, 123, 0)');
  await expect(page.getByRole('button', { name: 'Send for approval' })).toBeDisabled();
});

test('an unknown address says so', async ({ page }) => {
  await page.goto('/office/administration/nothing');
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Page not found');
});

test('only our own scripts run', async ({ page, request }) => {
  const one = (await request.get('/office/back-office')).headers()['content-security-policy']!;
  const two = (await request.get('/office/back-office')).headers()['content-security-policy']!;
  expect(one).not.toContain("script-src 'self' 'unsafe-inline'");
  expect(one).not.toBe(two);
  await page.goto('/office/back-office');
  await page.evaluate(() => {
    const s = document.createElement('div');
    s.innerHTML = '<img src="data:," onerror="window.slipped = true">';
    document.body.append(s);
  });
  await page.waitForTimeout(300);
  expect(await page.evaluate(() => 'slipped' in window)).toBe(false);
});

for (const path of ['back-office', 'administration', 'administration/setup-wizard', 'administration/message-texts', 'administration/message-texts/access.sign_in_code', 'administration/all-system/external-services', 'administration/all-system/hooks', 'administration/all-system/other-systems', 'administration/secrets-vault', 'administration/secrets-vault/email', 'administration/theme', 'parts', 'administration/offices', 'administration/employees', 'administration/countries/ET', 'administration/currencies',
  'administration/currencies/new', 'administration/all-organization', 'administration/all-organization/calendar', 'administration/all-system/configuration',
  'administration/users', 'administration/staff-sessions', 'administration/security-settings', 'administration/all-organization/password-rules', 'administration/profile', 'administration/notifications',
  'back-office/loan-calculator', 'administration/calculation', 'administration/all-products/calculation_rule/new', 'administration/roles', 'administration/access-review', 'administration/audit-trail', 'administration/to-check', 'administration/maker-and-checker', 'administration/maker-and-checker/organisation.fund.save',
  'accounting/entries', 'accounting/new-entry', 'accounting/frequent-postings', 'accounting/chart-of-accounts', 'accounting/accounting-rules', 'accounting/activity-mappings', 'accounting/opening-balances', 'administration/account-numbers', 'administration/account-numbers/savings',
  'administration/loans', 'administration/all-products/loan/new', 'administration/deposits', 'administration/all-products', 'administration/all-products/provisioning', 'administration/all-products/provisioning/new',
  'administration/data-tables', 'administration/all-system/lists/code_list', 'administration/all-system/lists/survey/new', 'administration/jobs', 'administration/jobs/day_end',
  'accounting', 'accounting/all-reports', 'accounting/trial-balance', 'back-office/reports', 'back-office/one-report', 'administration/reports', 'administration/reports/new']) {
  test(`${path} can be used with a screen reader and does not scroll sideways`, async ({ page }) => {
    await page.goto(`/office/${path}`);
    await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
    if (path !== 'parts') await expect(page.locator('.loading-line')).toHaveCount(0);
    const views = await page.getByRole('tablist').first().getByRole('tab').allTextContents();
    for (const view of views.length ? views : [undefined]) {
      if (view) await page.getByRole('tab', { name: view, exact: true }).click();
      if (path !== 'parts') await expect(page.locator('.loading-line')).toHaveCount(0);
      const { violations } = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).analyze();
      expect(violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target).join(', ')}`)).toEqual([]);
      expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0);
    }
  });
}
