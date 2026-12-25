import { newRequestNumber } from '@binas/api-client';
import { request, type Page } from '@playwright/test';
import { addAccount, addSavings, get } from '../../../tests/accounts';
import { addPerson, newFamily, open, picture } from '../../../tests/clients';
import { lends } from '../../../tests/loans';
import { change, put, second } from '../../../tests/people';
import { expect, readable, readableTabs, test } from '../../../tests/quiet';

const back = '/office/back-office';
const figure = (page: Page, name: string) => page.locator('.figures > div', { hasText: name });
const Origin = 'http://127.0.0.1:3101';

/** The second administrator asks and the first one approves, because who asks for the yes cannot pay the loan out. */
async function theOther(page: Page, path: string, data: object) {
  const context = await request.newContext({ storageState: second(), baseURL: Origin });
  const asked = await context.post(`/v1${path}`, { data, headers: { 'Request-Number': newRequestNumber(), Origin } });
  const { request_id } = await asked.json() as { request_id: string };
  expect(asked.status()).toBe(202);
  await context.dispose();
  const answer = await page.request.post(`/v1/requests/${request_id}/answer`, { data: { answer: 'approve' }, headers: { 'Request-Number': newRequestNumber(), Origin } });
  expect(await answer.json()).toMatchObject({ state: 'approved' });
}

type Application = { version: number };

/** An application that the client accepted, without the screens. */
async function accepted(page: Page, product: object = {}) {
  const l = await lends(page, product);
  const almaz = await addPerson(page, 'Almaz');
  const savings = `Savings ${newFamily()}`;
  await addAccount(page, almaz.id, await addSavings(page, savings), '100');
  const { business_date: today } = await get<{ business_date: string }>(page, '/jobs');
  const id = newRequestNumber();
  const path = `/loan-applications/${id}`;
  await put(page, path, { version: 0, client_id: almaz.id, product_id: l.id, officer_id: l.officer, payout_on: today, members: [{ client_id: almaz.id, amount: '20000', income: '30000' }], guarantors: [], security: [], files: [] });
  const version = async () => (await get<Application>(page, path)).version;
  await put(page, `${path}/stage`, { version: await version(), stage: 'checks', owner_id: l.officer }, 'POST');
  await theOther(page, `${path}/approve`, { version: await version(), amounts: [{ client_id: almaz.id, amount: '20000' }], payout_on: today });
  const file = await page.request.post('/v1/files?name=signed.png', { data: (await picture(page, 'signed.png')).buffer, headers: { 'Content-Type': 'application/octet-stream', 'Request-Number': newRequestNumber(), Origin } });
  const signed = await file.json() as { id: string };
  await put(page, `${path}/facts/${almaz.id}`, { version: await version(), answer: 'yes', language: 'en', read_out: false, files: [signed.id] }, 'POST');
  return { id, almaz };
}

test('a loan is paid out and given back', async ({ page }) => {
  test.slow();
  const { id, almaz } = await accepted(page);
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

  await open(page, path, 'Movements');
  await expect(page.getByRole('table', { name: 'Movements' })).toContainText('Paid out into');
  await open(page, path, 'Actions');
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
  await page.getByLabel('What was checked').fill('The walls stand');
  await page.getByLabel('Photos and papers').setInputFiles(await picture(page, 'walls.png'));
  await change(page);
  await open(page, path, 'Parts');
  await expect(page.getByRole('table', { name: 'Parts of the loan' })).toContainText('The walls stand');
  await expect(figure(page, 'Balance')).toContainText('20,000.00');
});
