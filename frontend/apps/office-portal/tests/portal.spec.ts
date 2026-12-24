import AxeBuilder from '@axe-core/playwright';
import { expect, test as base } from '@playwright/test';

// Every test also fails on an error in the browser, such as a script that the
// security rules of the page refuse.
const test = base.extend<{ quiet: void }>({
  quiet: [async ({ page }, use) => {
    const errors: string[] = [];
    page.on('pageerror', (e) => errors.push(e.message));
    page.on('console', (m) => { if (m.type() === 'error' && !/404|inline event handler/.test(m.text())) errors.push(m.text()); });
    await page.route('**/v1/system', (r) => r.fulfill({ json: { institution: 'sample', business_date: '2026-12-24', environment: 'test', server_time: '2026-12-24T06:00:00Z' } }));
    await use();
    expect(errors).toEqual([]);
  }, { auto: true }],
});
const phone = () => test.info().project.name === 'phone';

test('the menu leads to a page and shows where one is', async ({ page }) => {
  await page.goto('/office');
  await expect(page).toHaveURL(/\/office\/back-office$/);
  await expect(page.getByText('Test copy. Samples only.')).toBeVisible();
  if (phone()) {
    await page.getByRole('button', { name: 'Menu', exact: true }).click();
    await page.getByRole('button', { name: /change workspace/ }).click();
    await page.getByRole('link', { name: 'Administration' }).click();
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('Home');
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
  await tabs.getByRole('link', { name: 'Offices' }).click();
  await expect(page.getByText('Institution and offices (piece 1D)')).toBeVisible();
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
  await expect(action).toHaveCSS('background-color', 'rgb(29, 78, 216)');
  await expect(page.getByRole('button', { name: 'Send for approval' })).toBeDisabled();
});

test('an unknown address says so', async ({ page }) => {
  const answer = await page.goto('/office/administration/nothing');
  expect(answer?.status()).toBe(404);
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

for (const path of ['back-office', 'administration/theme', 'parts']) {
  test(`${path} can be used with a screen reader and does not scroll sideways`, async ({ page }) => {
    await page.goto(`/office/${path}`);
    const views = path === 'parts' ? ['List', 'Form', 'Other'] : [undefined];
    for (const view of views) {
      if (view) await page.getByRole('tab', { name: view }).click();
      const { violations } = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).analyze();
      expect(violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target).join(', ')}`)).toEqual([]);
      expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0);
    }
  });
}
