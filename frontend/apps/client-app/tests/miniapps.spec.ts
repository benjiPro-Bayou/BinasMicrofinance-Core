import { newRequestNumber } from '@binas/api-client';
import { addAccount, get, plainSavings } from '../../../tests/accounts';
import { addPerson } from '../../../tests/clients';
import { put } from '../../../tests/people';
import { expect, test } from '../../../tests/quiet';
import { enters, looks, pin, tap, title, types } from './app';

test('a client opens an app of another company, pays in it, and it is turned off', async ({ page, browser }) => {
  test.setTimeout(240_000);
  const { items: partners } = await get<{ items: { id: string; code: string }[] }>(page, '/partners');
  const name = `Rides ${Math.random().toString(36).slice(2, 7)}`;
  const id = newRequestNumber();
  await put(page, `/mini-apps/${id}`, { version: 0, partner_id: partners.find((p) => p.code === 'RIDES')!.id, names: { en: name }, texts: { en: 'Call a car in your city' }, icon: 'Car', address: 'http://127.0.0.1:3102/v1/test/rides', category: 'transport', asks: ['name', 'phone'], position: 1, active: true });
  const almaz = await addPerson(page, 'Almaz');
  const account = await addAccount(page, almaz.id, await plainSavings(page), '1000');
  const app = await enters(page, browser, almaz, account);
  app.setDefaultTimeout(20_000);
  const here = (text: string | RegExp) => app.getByText(text, { exact: true }).filter({ visible: true }).last();

  // What the company may know is asked before its page opens.
  await tap(app, 'Mini apps');
  await looks(app);
  await tap(app, name);
  await here('The company asks for this').waitFor();
  await app.getByRole('switch', { name: 'Your name' }).filter({ visible: true }).click();
  await looks(app);
  await tap(app, `Open ${name}`);
  const ride = app.frameLocator('iframe');
  await expect(ride.getByText(`Hello ${almaz.name}`)).toBeVisible();

  // The page asks, and our own page shows the amount before the PIN.
  await ride.getByRole('button', { name: 'Order for ETB 120.00' }).click();
  await here('Ride from Bole to Piassa').waitFor();
  await looks(app);
  await tap(app, 'Do not pay');
  await expect(ride.getByRole('status')).toHaveText('The app says closed, our server says open');
  await ride.getByRole('button', { name: 'Order for ETB 120.00' }).click();
  await here('Ride from Bole to Piassa').waitFor();
  await tap(app, /^Pay ETB /);
  await title(app, 'Enter your PIN');
  await types(app, pin);
  await expect(ride.getByRole('status')).toHaveText('The app says paid, our server says paid', { timeout: 40_000 });
  await ride.getByRole('button', { name: 'Order a car that is full' }).click();
  await here('Ride from Bole to Piassa').waitFor();
  await app.waitForTimeout(4000); // the banner of before goes
  await tap(app, /^Pay ETB /);
  await title(app, 'Enter your PIN');
  await types(app, pin);
  await expect(ride.getByRole('status')).toHaveText('The app says refused, our server says refused', { timeout: 40_000 });

  // Turned off: gone from the page that is open within a minute.
  const off = await page.request.post(`/v1/mini-apps/${id}/stop`, { data: { reason: 'No cars today' }, headers: { 'Request-Number': newRequestNumber(), Origin: 'http://127.0.0.1:3101' } });
  expect(off.status()).toBe(200);
  await expect(here('This mini app is switched off now.')).toBeVisible({ timeout: 60_000 });
  await expect(app.locator('iframe')).toHaveCount(0);
  await looks(app);
});
