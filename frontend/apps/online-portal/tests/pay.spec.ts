import { readFileSync } from 'node:fs';
import type { Page } from '@playwright/test';
import { addAccount, plainSavings } from '../../../tests/accounts';
import { addPerson } from '../../../tests/clients';
import { expect, readable, test } from '../../../tests/quiet';
import { enters as entersApp, pin, tap, title, types } from '../../client-app/tests/app';
import { code, computer, enters, errors, field, goes, nameOf, press, signsIn } from './online';

test.afterEach(() => expect(errors.splice(0)).toEqual([]));
const isPdf = async (web: Page, button: string) => { const file = web.waitForEvent('download'); await press(web, button); expect(readFileSync(await (await file).path()).subarray(0, 5).toString()).toBe('%PDF-'); };

test('a client pays in online banking: own accounts without a code, others with one, and a new receiver gets less', async ({ page, browser }) => {
  test.setTimeout(240_000);
  const product = await plainSavings(page);
  const client = await addPerson(page, 'Hanna');
  const account = await addAccount(page, client.id, product, '9000');
  const second = await addAccount(page, client.id, product, '200');
  const sara = await addPerson(page, 'Sara');
  const hers = await addAccount(page, sara.id, product, '50');
  const web = await enters(page, browser, client, account);

  await goes(web, '/send/own');
  await field(web, 'From').selectOption(account.id);
  await field(web, 'Amount, ETB').fill('100');
  await press(web, 'Continue');
  await readable(web);
  await press(web, 'Pay ETB 100.00');
  await web.getByRole('heading', { name: 'Receipt' }).waitFor();
  await web.getByText('Paid', { exact: true }).waitFor();
  await readable(web);

  // Somebody else: the name first, less for somebody new, and a code.
  await goes(web, '/send');
  await field(web, 'Phone, chosen name or account number').fill(hers.number);
  await press(web, 'Find the receiver');
  await web.getByText(/^Sara /).waitFor();
  await field(web, 'From').selectOption(account.id);
  await field(web, 'Amount, ETB').fill('5500');
  await press(web, 'Continue');
  await web.getByText(/^You pay this receiver for the first time/).waitFor();
  await readable(web);
  await field(web, 'Amount, ETB').fill('300');
  await press(web, 'Continue');
  await press(web, 'Continue');
  await web.getByText(/^This is a test copy\. The code/).waitFor();
  await readable(web);
  await field(web, 'Code').fill('000000');
  await press(web, 'Pay ETB 300.00');
  await web.getByText('This code is wrong or too old. Take a new one.').waitFor();
  await code(web, 'Pay ETB 300.00');
  await web.getByText('Paid', { exact: true }).waitFor();
  await isPdf(web, 'Save as PDF');
  await press(web, 'Keep this person');
  await field(web, 'Name').fill('Sister Sara');
  await press(web, 'Keep');
  await web.getByText('Sister Sara is in your list now.').waitFor();

  // A bill: who, how much and until when before the payment, and never a second time.
  const bill = async () => {
    await goes(web, '/bills');
    await press(web, /^Biller SCHOOL/);
    for (const box of await web.locator('form .field input').all()) await box.fill((await box.getAttribute('inputmode')) === 'decimal' ? '150' : number);
    for (const box of await web.locator('form .field select').all()) await box.selectOption({ index: 1 });
  };
  const number = `${String(Date.now() % 10_000_000).padStart(7, '0')}1`;
  await bill();
  await readable(web);
  await web.getByRole('button', { name: /^(Look for the bill|Continue)$/ }).click();
  await web.getByRole('heading', { name: 'Check and pay' }).waitFor();
  await readable(web);
  await press(web, 'Continue');
  await code(web, /^Pay ETB /);
  await web.getByText('Paid', { exact: true }).waitFor({ timeout: 40_000 });
  await bill();
  await web.getByRole('button', { name: /^(Look for the bill|Continue)$/ }).click();
  await web.getByText(/paid already/).waitFor();

  // No answer is never "paid".
  await goes(web, '/send/bank');
  await field(web, 'From').selectOption(account.id);
  await field(web, 'Bank or wallet').selectOption({ label: 'Sample Bank' });
  await field(web, 'Number there').fill('1000123456789');
  await field(web, 'Amount, ETB').fill('50');
  await press(web, 'Continue');
  await press(web, 'Continue');
  await code(web, /^Pay ETB /);
  await web.getByText('Being checked', { exact: true }).waitFor();
  await readable(web);

  // A payment that repeats itself can be stopped.
  await goes(web, '/repeating');
  await press(web, 'Add one');
  await field(web, 'Name').fill('For the school');
  await field(web, 'From').selectOption(account.id);
  await field(web, 'Amount, ETB').fill('25');
  await readable(web);
  await press(web, 'Add it');
  const row = web.getByRole('row', { name: /For the school/ });
  await row.getByRole('button', { name: 'Stop' }).click();
  await row.getByRole('button', { name: 'Yes, stop it' }).click();
  await row.getByText('Stopped').waitFor();
  await readable(web);

  await goes(web, `/accounts/${second.id}`);
  await web.getByText('300.00').first().waitFor();
  await readable(web);
  await goes(web, '/statements');
  await press(web, 'Statement as PDF');
  await field(web, 'Password for the file').fill('paper-7');
  await readable(web);
  await isPdf(web, 'Download');
  await press(web, 'Close');
  await goes(web, '/payments');
  await expect(web.getByRole('row')).toHaveCount(5);
  await readable(web);
  await press(web, 'Hide amounts');
  await expect(web.getByText(/300\.00/)).toHaveCount(0);

  // The same on a phone: the menu opens, and nothing is wider than the screen.
  await web.setViewportSize({ width: 390, height: 844 });
  for (const path of ['', '/send', '/statements', '/budgets', '/payments', '/alias', '/profile']) { await goes(web, path); await expect(web.getByText('One moment')).toHaveCount(0); await readable(web); }
  await press(web, 'Menu');
  await readable(web);
});

test('a client of the app says yes on the phone, asks for a loan in the browser, and goes on in the app', async ({ page, browser }) => {
  test.setTimeout(240_000);
  const client = await addPerson(page, 'Meron');
  const account = await addAccount(page, client.id, await plainSavings(page), '2500');
  const app = await entersApp(page, browser, client, account);
  app.setDefaultTimeout(20_000);
  const web = await computer(browser);
  await signsIn(web, nameOf(client));
  await code(web, 'Continue');
  await press(web, 'Ask my phone');
  await web.getByRole('heading', { name: 'Look at your phone' }).waitFor();
  await readable(web);
  const shown = await web.locator('.figure').innerText();
  await app.reload();
  await title(app, 'Somebody wants to open online banking for your accounts');
  await title(app, shown);
  await tap(app, 'Yes, it is me');
  await types(app, pin);
  await web.getByText('Online banking is open. Sign in now.').waitFor({ timeout: 40_000 });
  await signsIn(web, nameOf(client));
  await code(web, 'Sign in');

  await web.getByRole('navigation').first().waitFor();
  await goes(web, '/apply/loan');
  await web.getByRole('link', { name: /^Loan for small shops/ }).click();
  await field(web, 'Amount, ETB').fill('30000');
  await press(web, 'See the cost');
  await web.getByText('You pay back in all').waitFor();
  await readable(web);
  await field(web, 'What is it for?').fill('A new oven');
  await press(web, 'Send the request');
  await web.getByRole('heading', { name: 'My requests' }).waitFor();
  await press(web, /^Loan for small shops/);
  await web.getByText('A new oven').waitFor();
  await readable(web);

  await app.getByRole('tab', { name: 'More', exact: true }).filter({ visible: true }).click();
  await tap(app, /^My requests/);
  await tap(app, /^Loan for small shops/);
  await title(app, 'A new oven');
  await tap(app, 'Change it');
  await expect(app.getByLabel('Amount, ETB').filter({ visible: true }).last()).toHaveValue('30,000');
});
