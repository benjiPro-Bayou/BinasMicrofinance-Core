import type { Page } from '@playwright/test';
import { get } from '../../../tests/accounts';
import { open, picture } from '../../../tests/clients';
import { accepted } from '../../../tests/loans';
import { change } from '../../../tests/people';
import { expect, readable, readableTabs, test } from '../../../tests/quiet';

const back = '/office/back-office';
const figure = (page: Page, name: string) => page.locator('.figures > div', { hasText: name });
const what = (page: Page, name: string) => page.getByText(name, { exact: true }).first();

test('a loan is paid out and given back', async ({ page }) => {
  test.slow();
  const { id, almaz, account } = await accepted(page, { savings_percent: '10' });
  await open(page, `${back}/loan-applications/${id}`);
  await page.getByRole('link', { name: 'Pay out', exact: true }).click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Pay the loan out');
  await expect(page.getByText('20,000.00').first()).toBeVisible();
  await readable(page);
  await change(page);

  await open(page, `${back}/loans`);
  await page.getByLabel('Client or number of the loan').fill(almaz.name);
  const row = page.getByRole('row', { name: almaz.name });
  await expect(row).toContainText('On time');
  await row.getByRole('link').click();
  await expect(figure(page, 'Balance')).toContainText('20,000.00');
  await expect(figure(page, 'Next payment')).toContainText('1,833.60');
  await expect(figure(page, 'Payments made')).toContainText('0 of 12');
  const path = new URL(page.url()).pathname;
  await readableTabs(page);
  // A tenth of the loan stays in the savings.
  await open(page, `${back}/savings/${account.id}`);
  await expect(figure(page, 'Can be taken out')).toContainText('18,100.00');

  await open(page, path, 'Movements');
  await expect(page.getByRole('table', { name: 'Movements' })).toContainText('Paid out into');
  await open(page, path, 'Actions');
  await what(page, 'Give the loan back').click();
  await page.getByLabel(/^Reason/).fill('Does not need it');
  await change(page);
  await open(page, path);
  await expect(page.getByText('Given back', { exact: true }).first()).toBeVisible();
  await expect(figure(page, 'Balance')).toContainText('0.00');
});

test('a building loan is paid out in parts', async ({ page }) => {
  test.slow();
  const { id, almaz } = await accepted(page, { tranches: true, tranches_most: 3 });
  await open(page, `${back}/loan-applications/${id}/payout`);
  await page.getByRole('button', { name: 'Pay it out in parts' }).click();
  const { business_date: today } = await get<{ business_date: string }>(page, '/jobs');
  const soon = new Date(Date.parse(today) + 40 * 86_400_000).toISOString().slice(0, 10);
  await page.getByLabel('Part 2 on').fill(soon);
  await page.getByLabel('Amount of part 2').fill('20,000');
  await page.getByRole('button', { name: 'Send for approval', exact: true }).click();
  await expect(page.getByLabel('Amount of part 2')).toHaveAccessibleDescription(/All parts together/);
  await page.getByLabel('Amount of part 2').fill('8,000');
  await readable(page);
  await change(page);
  await open(page, `${back}/loans`);
  await page.getByLabel('Client or number of the loan').fill(almaz.name);
  await page.getByRole('row', { name: almaz.name }).getByRole('link').click();
  await expect(figure(page, 'Balance')).toContainText('12,000.00');
  const path = new URL(page.url()).pathname;
  await open(page, path, 'Actions');
  await what(page, 'Next part of the loan').click();
  await page.getByLabel('What was checked').fill('The walls stand');
  await page.getByLabel('Photos and papers').setInputFiles(await picture(page, 'walls.png'));
  await change(page);
  await open(page, path, 'Parts');
  await expect(page.getByRole('table', { name: 'Parts of the loan' })).toContainText('The walls stand');
  await expect(figure(page, 'Balance')).toContainText('20,000.00');
});
