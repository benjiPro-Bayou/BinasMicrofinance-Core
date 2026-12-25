import { newRequestNumber } from '@binas/api-client';
import { type Page } from '@playwright/test';
import { get } from '../../../tests/accounts';
import { open } from '../../../tests/clients';
import { runs } from '../../../tests/loans';
import { change, put } from '../../../tests/people';
import { expect, readable, test } from '../../../tests/quiet';

const figure = (page: Page, name: string) => page.locator('.figures > div', { hasText: name });
const what = (page: Page, name: string) => page.getByText(name, { exact: true }).first();
const later = (day: string, days: number) => new Date(Date.parse(day) + days * 86_400_000).toISOString().slice(0, 10);

test('a loan gets new terms, which are compared with the old ones', async ({ page }) => {
  test.slow();
  const { loan } = await runs(page);
  const { business_date: today } = await get<{ business_date: string }>(page, '/jobs');
  const path = `/office/back-office/loans/${loan}`;
  await open(page, path, 'Actions');
  await what(page, 'New terms').click();
  const does = page.getByRole('region', { name: 'What the new terms do' });
  await page.getByLabel('Payments from now on').fill('24');
  await page.getByLabel('Next payment', { exact: false }).last().fill(today);
  await expect(page.getByText('the next payment is after today', { exact: false })).toBeVisible();
  await page.getByLabel('Next payment', { exact: false }).last().fill(later(today, 90));
  await page.getByLabel('Interest % a year').fill('12');
  await expect(does.getByRole('row', { name: /^Payments/ })).toContainText('24');
  await page.getByLabel(/^Reason/).fill('The harvest came late');
  await readable(page);
  await change(page);
  await open(page, path);
  await expect(figure(page, 'Payments made')).toContainText('0 of 24');
  await open(page, path, 'Terms and security');
  await expect(page.getByRole('table', { name: 'New terms, the newest first' })).toContainText('The harvest came late');
  await readable(page);
});

test('a loan is written off, and money comes later', async ({ page }) => {
  test.slow();
  const { loan } = await runs(page);
  const path = `/office/back-office/loans/${loan}`;
  await open(page, path, 'Actions');
  await what(page, 'Loss or sale').click();
  await page.getByLabel('What happens').selectOption('write_off');
  await expect(page.getByText('The client still owes it', { exact: false })).toBeVisible();
  await page.getByLabel(/^Reason/).fill('Nobody can pay');
  await readable(page);
  await change(page);
  await open(page, path);
  await expect(page.getByText('This loan is written off. The client still owes ETB 20,000.00.')).toBeVisible();
  await open(page, path, 'Actions');
  await page.getByLabel(/^Amount/).fill('5,000');
  await readable(page);
  await change(page);
  await open(page, path, 'Movements');
  await expect(page.getByText('The client still owes ETB 15,000.00.', { exact: false })).toBeVisible();
  await expect(page.getByRole('table', { name: 'Movements' })).toContainText('Paid after the loss, from');
});

test('a new loan pays the old one back', async ({ page }) => {
  test.slow();
  const { loan, almaz } = await runs(page);
  const { loan: l } = await get<{ loan: { number: string; product: { id: string }; officer: { id: string } } }>(page, `/loans/${loan}`);
  const { business_date: today } = await get<{ business_date: string }>(page, '/jobs');
  const id = newRequestNumber();
  await put(page, `/loan-applications/${id}`, { version: 0, client_id: almaz.id, product_id: l.product.id, officer_id: l.officer.id, payout_on: today, members: [{ client_id: almaz.id, amount: '30000', income: '30000' }], guarantors: [], security: [], files: [] });
  const path = `/office/back-office/loan-applications/${id}`;
  await open(page, `${path}/edit`);
  await page.getByRole('button', { name: /Amount and income/ }).first().click();
  await page.getByRole('group', { name: 'Older loans that this one pays back' }).getByLabel(new RegExp(l.number)).check();
  await readable(page);
  await page.getByRole('button', { name: /Check and send/ }).click();
  await page.getByRole('button', { name: /checks that are fine/ }).click();
  await expect(page.getByText(`Pays back the loan ${l.number}`, { exact: false }).first()).toBeVisible();
  await change(page);
  await open(page, path);
  await expect(page.getByRole('table', { name: 'Older loans that this one pays back' })).toContainText('20,000.00');
  await readable(page);
});
