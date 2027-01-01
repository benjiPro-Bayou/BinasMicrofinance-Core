import { readFileSync } from 'node:fs';
import { addAccount, plainSavings } from '../../../tests/accounts';
import { addPerson } from '../../../tests/clients';
import { expect, test } from '../../../tests/quiet';
import { enters, looks, pin, tap, title, types } from './app';

const DOTS = '••••••';

test('a client arranges the cards and pays people, a bill and another bank', async ({ page, browser }) => {
  test.setTimeout(240_000);
  const product = await plainSavings(page);
  const almaz = await addPerson(page, 'Almaz');
  const account = await addAccount(page, almaz.id, product, '5000');
  const second = await addAccount(page, almaz.id, product, '200');
  const sara = await addPerson(page, 'Sara');
  const hers = await addAccount(page, sara.id, product, '50');
  const app = await enters(page, browser, almaz, account);
  app.setDefaultTimeout(20_000);
  const here = (text: string | RegExp) => app.getByText(text, { exact: true }).filter({ visible: true }).last();
  const tab = (name: string) => app.getByRole('tab', { name, exact: true }).filter({ visible: true }).click();
  const field = (name: string | RegExp) => app.getByLabel(name, { exact: true }).filter({ visible: true }).last();
  const radio = (name: string | RegExp) => app.getByRole('radio', { name, exact: true }).filter({ visible: true }).last();
  const pays = async (amount: string) => { await tap(app, `Pay ETB ${amount}`); await title(app, 'Enter your PIN'); await types(app, pin); await title(app, 'Receipt'); };
  await looks(app);

  // Names, colors and order, and no card that pays by itself yet.
  await tab('More');
  await tap(app, /^My cards/);
  await looks(app);
  await tap(app, new RegExp(`^Change .*${second.number}$`));
  await field('Name').fill('House money');
  await radio('Green').click();
  await app.getByRole('switch', { name: 'Show it on Home' }).filter({ visible: true }).click();
  await looks(app);
  await tap(app, 'Save');
  await here('House money').waitFor();
  await title(app, 'Not on Home');
  await tap(app, new RegExp(`^Move House money ${second.number} up$`));
  await expect(app.getByRole('button', { name: `Move House money ${second.number} up` }).filter({ visible: true }).last()).toBeDisabled();
  await tap(app, 'Back');
  await tab('Home');
  await expect(app.getByRole('button', { name: new RegExp(`${second.number}, Hidden$`) }).filter({ visible: true })).toHaveCount(0);

  // Without a card that pays by itself nothing goes on before one is chosen.
  await tap(app, 'Send money');
  await looks(app);
  await field('Phone, chosen name or account number').fill(hers.number);
  await tap(app, 'Find the receiver');
  await here(/^Sara /).waitFor();
  await field('Amount').fill('1000');
  await expect(app.getByRole('button', { name: 'Continue', exact: true }).filter({ visible: true }).last()).toBeDisabled();
  await tap(app, /^Choose a card/);
  await here(`${second.number}, Not enough`).waitFor();
  await app.getByRole('switch', { name: 'Always pay from the card I choose' }).filter({ visible: true }).click();
  await looks(app);
  await app.getByRole('button', { name: new RegExp(`${account.number}`) }).filter({ visible: true }).last().click();
  await field('Note').fill('Rent');
  await looks(app);
  await tap(app, 'Continue');
  await title(app, 'Check and pay');
  await looks(app);
  await tap(app, /What it is for/);
  await radio('Family').click();
  await pays('1,000.00');
  await title(app, 'Paid');
  await looks(app);
  const file = app.waitForEvent('download');
  await tap(app, 'Save as PDF');
  expect(readFileSync(await (await file).path()).subarray(0, 5).toString()).toBe('%PDF-');
  await expect(app.getByText('Your receipt is ready')).toBeHidden(); // it lies over the buttons of the bar
  await tap(app, 'Keep this person');
  await field('Name').fill('Sister Sara');
  await looks(app);
  await tap(app, 'Keep');
  await tap(app, 'Back to Home');

  // A budget for the family. The payment of before counts already.
  await tap(app, 'Budget');
  await tap(app, /^Family/);
  await field('Limit in a month, ETB').fill('1200');
  await looks(app);
  await tap(app, 'Save');
  await here(/^Sara /).waitFor();
  await looks(app);
  await tap(app, 'Back');
  await expect(app.getByText(/^1,000\.00/).filter({ visible: true })).toHaveCount(0);
  await tap(app, 'Show the amounts of the budget');
  await here('1,000.00 of 1,200.00').waitFor();
  await looks(app);
  await tap(app, 'Back');

  // The kept person, with the card that pays by itself. The budget warns and does not stop.
  await tap(app, 'Send money');
  await tap(app, /Sister Sara/);
  await field('Amount').fill('300');
  await tap(app, 'Continue');
  await tap(app, /What it is for/);
  await radio('Family').click();
  await here(/^This goes 100\.00 over your budget for Family\./).waitFor();
  await looks(app);
  await pays('300.00');
  await tap(app, 'Back to Home');

  // A code with an amount, read on another page.
  await tap(app, 'Receive money');
  await app.getByLabel(/^Amount, ETB/).filter({ visible: true }).last().fill('75.5');
  await expect(app.getByRole('img', { name: 'My QR code' })).toBeVisible();
  await looks(app);
  await tap(app, 'Back');
  const { institution } = await (await app.request.get('http://127.0.0.1:3105/app/v1/start')).json() as { institution: string };
  const code = (to: string, of = institution) => ['binas-pay:1', of, to, '75.50'].map(encodeURIComponent).join('|');
  await tap(app, 'Scan to pay');
  await field('What stands in the code').fill(code(hers.number, 'another'));
  await tap(app, 'Read it');
  await here(/^This code is from another institution/).waitFor();
  await looks(app);
  await field('What stands in the code').fill(code(hers.number));
  await tap(app, 'Read it');
  await here(/^Sara /).waitFor();
  await expect(field('Amount')).toHaveValue('75.50');
  await tap(app, 'Back');

  // Power on a prepaid meter: the code is on the receipt and can be opened again.
  await tap(app, 'Bills and airtime');
  await looks(app);
  await tap(app, /^Biller POWER/);
  await field('Meter number').fill(`${Date.now() % 100_000_000}1`.padStart(9, '5'));
  await looks(app);
  await tap(app, 'Look for the bill');
  await title(app, 'Check and pay');
  await here('November 2026').waitFor();
  await looks(app);
  await app.getByRole('button', { name: /^Pay ETB / }).filter({ visible: true }).last().click();
  await types(app, pin);
  await here('1111 2222 3333 4444').waitFor({ timeout: 40_000 });
  await looks(app);
  await tap(app, 'Back to Home');

  // Another bank that gives no answer is never "paid".
  await tap(app, 'Another bank');
  await app.getByRole('button', { name: /^Bank or wallet/ }).filter({ visible: true }).last().click();
  await app.getByRole('radio', { name: /Sample Bank/ }).or(app.getByRole('button', { name: /^Sample Bank/ })).filter({ visible: true }).last().click();
  await field('Number there').fill('1000123456789');
  await field('Amount').fill('50');
  await looks(app);
  await tap(app, 'Continue');
  await app.getByRole('button', { name: /^Pay ETB / }).filter({ visible: true }).last().click();
  await types(app, pin);
  await title(app, 'Being checked');
  await expect(app.getByText('Paid', { exact: true }).filter({ visible: true })).toHaveCount(0);
  await looks(app);
  await tap(app, 'Back to Home');

  await tab('More');
  await tap(app, /^My payments/);
  await here(DOTS).waitFor();
  await looks(app);
  await tap(app, 'Back');

  // A chosen name leads to the account.
  await tap(app, /^My short names/);
  await looks(app);
  await tap(app, 'Add a short name');
  await radio('Chosen name').or(app.getByRole('tab', { name: 'Chosen name' })).filter({ visible: true }).last().click();
  await field('The name you want').fill(`almaz.${Date.now().toString(36)}`);
  await looks(app);
  await tap(app, 'Continue');
  await types(app, pin);
  await title(app, 'In use');
  await looks(app);
  await tap(app, 'Pause it');
  await title(app, 'Paused');
});
