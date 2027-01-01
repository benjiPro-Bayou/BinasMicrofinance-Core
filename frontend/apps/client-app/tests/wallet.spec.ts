import { addAccount, get, plainSavings } from '../../../tests/accounts';
import { addPerson } from '../../../tests/clients';
import { put } from '../../../tests/people';
import { expect, test } from '../../../tests/quiet';
import { addPhoneLoan, addWallet, headOfficer, smallLoans } from '../../../tests/wallets';
import { enters, looks, pin, tap, title, types } from './app';

test('a client opens a wallet, takes a loan, gives it back, and pays a bill later', async ({ page, browser }) => {
  test.setTimeout(280_000);
  // A phone that is new gets no loan. Here the days for that are none.
  const rule = await get<{ version: number }>(page, '/client-phones/rule');
  await put(page, '/client-phones/rule', { ...rule, lower_days: 0 });
  const w = await addWallet(page);
  const l = await smallLoans(page);
  const officer = await headOfficer(page);
  const word = Math.random().toString(36).slice(2, 6);
  const [quick, later] = [`Quick ${word}`, `Later ${word}`];
  await addPhoneLoan(page, 'cash', quick, l.id, officer.id);
  await addPhoneLoan(page, 'pay_later', later, l.id, officer.id);
  const offers = async () => (await get<{ items: { kind: string; names: { en: string }; given: number; running: number }[] }>(page, '/phone-loans')).items;
  const running = async (kind: string) => (await offers()).filter((x) => x.kind === kind).reduce((sum, x) => sum + x.running, 0);
  const before = await running('pay_later');
  const almaz = await addPerson(page, 'Almaz');
  const account = await addAccount(page, almaz.id, await plainSavings(page), '3000');
  const app = await enters(page, browser, almaz, account);
  app.setDefaultTimeout(20_000);
  const here = (text: string | RegExp) => app.getByText(text, { exact: true }).filter({ visible: true }).last();
  const row = (text: string | RegExp) => app.getByRole('button', { name: text }).filter({ visible: true }).last();

  // The wallet.
  await app.getByRole('tab', { name: /^More/ }).filter({ visible: true }).last().click();
  await row(/Mobile wallet/).click();
  await here(w.name).waitFor();
  await looks(app);
  await app.getByText(w.name).filter({ visible: true }).last().locator('xpath=following::*[@role="button"][1]').click();
  await title(app, 'Enter your PIN');
  await types(app, pin);
  await here('Mobile wallet').waitFor();
  await app.waitForTimeout(4500); // the banner lies over the page for some seconds
  await looks(app);
  await app.goto('/');
  await types(app, pin);
  await title(app, almaz.name);

  // A loan, with its facts first.
  await tap(app, 'Ask for a loan');
  await row(new RegExp(quick)).waitFor();
  await looks(app);
  await row(new RegExp(quick)).click();
  await app.getByLabel('Amount', { exact: true }).filter({ visible: true }).fill('9000');
  await expect(here('Choose an amount from 100.00 to 2,000.00.')).toBeVisible();
  await app.getByLabel('Amount', { exact: true }).filter({ visible: true }).fill('1000');
  await looks(app);
  await tap(app, 'See what it costs');
  await here('is what you pay back in all').waitFor();
  await looks(app);
  await tap(app, 'Take this loan');
  await title(app, 'Enter your PIN');
  await types(app, pin);
  await here('Give the loan back').waitFor();
  await app.waitForTimeout(4500);
  await looks(app);
  await tap(app, 'Give the loan back');
  await here('goes back from your account').waitFor();
  await looks(app);
  await tap(app, 'Give it back');
  await title(app, 'Enter your PIN');
  await types(app, pin);
  await title(app, almaz.name);

  // A bill that a loan pays.
  await app.waitForTimeout(4000);
  await tap(app, 'Bills and airtime');
  await row(/^Biller POWER/).click();
  await app.getByLabel('Meter number').filter({ visible: true }).fill(`${Date.now() % 100_000_000}1`.padStart(9, '5'));
  await row(/^Choose a card/).click(); // with two cards, none pays by itself before the client says so
  await row(new RegExp(account.number)).click();
  await tap(app, 'Look for the bill');
  await here('Check and pay').waitFor();
  await tap(app, 'Pay later');
  await here('is what you pay back in all').waitFor();
  await looks(app);
  await tap(app, 'Pay with this loan');
  await title(app, 'Enter your PIN');
  await types(app, pin);
  await here('1111 2222 3333 4444').waitFor({ timeout: 40_000 });
  expect(await running('pay_later')).toBe(before + 1);
  expect((await offers()).find((x) => x.names.en === quick)).toMatchObject({ given: 1, running: 0 });
});
