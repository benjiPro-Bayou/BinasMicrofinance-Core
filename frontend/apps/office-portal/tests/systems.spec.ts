import AxeBuilder from '@axe-core/playwright';
import { newRequestNumber } from '@binas/api-client';
import { request } from '@playwright/test';
import { approve, change, sent } from '../../../tests/people';
import { expect, phone, test } from '../../../tests/quiet';

const checked = async (page: import('@playwright/test').Page) => {
  expect((await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).analyze()).violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target).join(', ')}`)).toEqual([]);
  expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0);
};

test('another system gets a role and a key, and does only what its role allows', async ({ page }) => {
  const own = phone() ? 'Phone' : 'Computer';
  await page.goto('/office/administration/all-system');
  await page.getByRole('link', { name: /^Other systems/ }).click();
  await expect(page.getByRole('heading', { name: 'Other systems' })).toBeVisible();
  await page.getByRole('button', { name: 'New system' }).click();
  await page.getByRole('textbox', { name: 'Name', exact: true }).fill(`Payroll ${own}`);
  await page.getByLabel('Short name').fill(`payroll-${own.toLowerCase()}`);
  await page.getByLabel('Purpose').fill('Sends the salaries every month');
  await page.getByRole('combobox', { name: 'Office' }).fill('Head');
  await page.getByRole('option', { name: /^Head office/i }).click();
  await page.getByRole('combobox', { name: 'Who answers for it' }).fill(`${own.toLowerCase()} screen`);
  await page.getByRole('option').first().click();
  await expect(page.getByText('Without an address the key works from everywhere.')).toBeVisible();
  await page.getByLabel('Network addresses it comes from').fill('everywhere');
  await page.getByRole('button', { name: 'Send for approval' }).click();
  await expect(page.getByText('This is not an address range, for example 10.1.0.0/16.')).toBeVisible();
  await page.getByLabel('Network addresses it comes from').fill('10.0.0.0/8\n127.0.0.1\n::1');
  await change(page);
  await page.reload();
  await page.getByRole('link', { name: `Payroll ${own}` }).click();
  await expect(page.getByRole('heading', { name: `Payroll ${own}` })).toBeVisible();
  await expect(page.getByText('No key', { exact: true })).toBeVisible();

  await page.getByRole('tab', { name: 'Roles' }).click();
  await page.getByRole('button', { name: 'Add a role' }).click();
  await page.getByRole('combobox', { name: 'Role', exact: true }).selectOption({ label: 'Back office' });
  await checked(page);
  await change(page);

  await page.reload();
  await page.getByRole('tab', { name: 'Keys' }).click();
  await page.getByRole('button', { name: 'Make a key' }).click();
  const field = page.getByRole('textbox', { name: 'Key', exact: true });
  await expect(field).toHaveValue(/^binas_[0-9a-f]{32}_[\w-]{43}$/);
  const key = await field.inputValue();
  await checked(page);
  const other = await request.newContext({ baseURL: 'http://127.0.0.1:3101', extraHTTPHeaders: { Authorization: `Bearer ${key}` } });
  expect((await other.get('/v1/funds')).status()).toBe(401); // nobody approved it yet
  await approve(await sent(page));
  await page.getByRole('button', { name: 'I have it' }).click();
  await expect(page.getByText('Works', { exact: true })).toBeVisible();
  await expect(page.getByRole('textbox', { name: 'Key', exact: true })).toHaveCount(0);

  expect((await other.get('/v1/funds')).status()).toBe(200);
  expect((await other.get('/v1/users')).status()).toBe(403);
  const fund = newRequestNumber();
  const asked = await other.put(`/v1/funds/${fund}`, { data: { version: 0, name: `From ${own}`, status: 'active' }, headers: { 'Request-Number': newRequestNumber() } });
  expect(asked.status()).toBe(202);

  await page.getByRole('tab', { name: 'Services' }).click();
  await page.getByLabel('Service or address').fill('funds');
  await expect(page.getByText('GET /funds')).toBeVisible();
  const download = page.waitForEvent('download');
  await page.getByRole('link', { name: 'Download as OpenAPI file' }).click();
  expect((await download).suggestedFilename()).toBe(`payroll-${own.toLowerCase()}.json`);
  await checked(page);
  await page.getByRole('row', { name: /PUT \/funds/ }).getByRole('button').click();
  await expect(page.getByLabel('Content to send').getByText('version', { exact: true })).toBeVisible();
  await expect(page.getByText('Authorization: Bearer')).toBeVisible();
  await checked(page);

  await page.getByRole('tab', { name: 'Keys' }).click();
  await page.getByRole('button', { name: /^Stop the key/ }).click();
  await page.getByRole('button', { name: 'Yes, stop it' }).click();
  await expect(page.getByText('Stopped', { exact: true })).toBeVisible();
  expect((await other.get('/v1/funds')).status()).toBe(401);
  await other.dispose();

  // A link to a user leads to the system when it is one.
  const id = page.url().split('/').at(-1);
  await page.goto(`/office/administration/users/${id}`);
  await expect(page.getByRole('heading', { name: `Payroll ${own}` })).toBeVisible();
});
