import { type Page } from '@playwright/test';
import { get } from '../../../tests/accounts';
import { open } from '../../../tests/clients';
import { runs } from '../../../tests/loans';
import { change } from '../../../tests/people';
import { expect, readable, test } from '../../../tests/quiet';

const figure = (page: Page, name: string) => page.locator('.figures > div', { hasText: name });
const what = (page: Page, name: string) => page.getByText(name, { exact: true }).first();

test('a loan is paid from savings, and a payment is taken back', async ({ page }) => {
  test.slow();
  const { loan } = await runs(page);
  const path = `/office/back-office/loans/${loan}`;
  await open(page, path, 'Actions');
  const does = page.getByRole('region', { name: 'What this payment does' });
  await page.getByLabel('Amount', { exact: false }).first().fill('5,000');
  await expect(does).toContainText('Principal');
  await expect(does).toContainText('4,169.35');
  await page.getByLabel('More than what is due').selectOption('last');
  await expect(does).toContainText('payments left');
  await readable(page);
  await change(page);
  await open(page, path, 'Movements');
  await expect(figure(page, 'Balance')).toContainText('15,160.99');
  await page.getByRole('button', { name: /^Take back: Payment/ }).click();
  await page.getByLabel(/^Reason/).fill('Wrong client');
  await readable(page);
  await change(page);
  await open(page, path, 'Movements');
  await expect(figure(page, 'Balance')).toContainText('20,000.00');
  await expect(page.getByRole('table', { name: 'Movements' })).toContainText('(taken back)');
});

test('a loan ends before its time, and is paid by itself until then', async ({ page }) => {
  test.slow();
  const { loan } = await runs(page);
  const path = `/office/back-office/loans/${loan}`;
  await open(page, path, 'Actions');
  await what(page, 'How it is paid').click();
  await page.getByLabel('Take each payment from this account on its day').check();
  await readable(page);
  await change(page);
  await open(page, path);
  await expect(page.getByText('pays by itself')).toBeVisible();
  await open(page, path, 'Actions');
  await what(page, 'Help the client').click();
  await expect(page.getByText('nothing to let go of')).toBeVisible();
  await what(page, 'Pay from savings').click();
  await page.getByLabel('What to pay').selectOption('close');
  await expect(page.getByText('The loan is paid back')).toBeVisible();
  await change(page);
  await open(page, path);
  await expect(figure(page, 'Balance')).toContainText('0.00');
  expect((await get<{ loan: { status: string } }>(page, `/loans/${loan}`)).loan.status).toBe('closed');
});
