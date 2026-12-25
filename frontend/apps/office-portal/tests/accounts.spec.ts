import type { Browser, Page } from '@playwright/test';
import { addAccount, addDeposit, addProduct, addSavings, addShares, get } from '../../../tests/accounts';
import { addPerson, newFamily, open, pick } from '../../../tests/clients';
import { change, second, send, sendBack } from '../../../tests/people';
import { expect, phone, readable, readableTabs, test } from '../../../tests/quiet';

const back = '/office/back-office';
const figure = (page: Page, name: string) => page.locator('.figures > div', { hasText: name });

async function act(page: Page, path: string, name: string) {
  await open(page, path, 'Actions');
  await page.getByRole('button', { name, exact: true }).click();
}

/** The second administrator sends the request back, and the first one opens it to correct it. */
async function correctIt(page: Page, browser: Browser, id: string) {
  const other = await (await browser.newContext({ storageState: second() })).newPage();
  await open(other, `/office/back-office/to-check/${id}`);
  await other.getByLabel('Reason, for reject and send back').fill('Please look at the amount again');
  await other.getByRole('button', { name: 'Send back' }).click();
  await expect(other.getByText('Sent back', { exact: true }).first()).toBeVisible();
  await other.context().close();
  await open(page, `/office/back-office/to-check/${id}`);
  await page.getByRole('button', { name: 'Correct it' }).click();
  await expect(page.getByText('Please look at the amount again').first()).toBeVisible();
}

test('a savings account from the opening to the closing', async ({ page, browser }) => {
  test.slow();
  const product = `Savings ${newFamily()}`;
  await addSavings(page, product);
  const almaz = await addPerson(page, 'Almaz');
  await open(page, `${back}/savings`);
  await page.getByRole('link', { name: 'New savings account' }).click();
  await pick(page, /^Client, company/, almaz.name);
  await page.getByLabel('Product').selectOption({ label: product });
  await readable(page);
  // Sent back once, and everything that was chosen is still there.
  await correctIt(page, browser, await send(page));
  await expect(page).toHaveURL(/back-office\/savings\/new/);
  await expect(page.getByLabel('Product')).toHaveValue(/.{36}/);
  await change(page);

  await open(page, `${back}/savings`);
  await page.getByLabel('Client or account number').fill(almaz.name);
  await page.getByRole('row', { name: almaz.name }).getByRole('link').click();
  await expect(page.getByText('This account waits for the first deposit.')).toBeVisible();
  const path = new URL(page.url()).pathname;
  await act(page, path, 'Deposit');
  await page.getByLabel('Amount in ETB').fill('1,500.50');
  await page.getByLabel('How the money came').selectOption({ label: 'Bank transfer' });
  await change(page);
  await act(page, path, 'Withdraw');
  await expect(figure(page, 'Balance')).toContainText('1,500.50');
  await page.getByLabel('Amount in ETB').fill('2000');
  await page.getByLabel('How the money goes').selectOption({ label: 'Bank transfer' });
  await page.getByRole('button', { name: 'Send for approval', exact: true }).click();
  await expect(page.getByText('There is not enough money on this account.')).toBeVisible();
  await page.getByLabel('Amount in ETB').fill('500.50');
  await correctIt(page, browser, await send(page));
  await expect(page.getByLabel('Amount in ETB')).toHaveValue('500.50');
  await change(page);

  // A mistake is taken back from the list of movements.
  await open(page, path, 'Movements');
  await page.getByRole('button', { name: /^Take back: Withdrawal/ }).click();
  await page.getByLabel('Reason').fill('Wrong client');
  await change(page);
  await open(page, path);
  await expect(figure(page, 'Balance')).toContainText('1,500.50');

  await act(page, path, 'Block or hold');
  await page.getByLabel('What', { exact: true }).selectOption({ label: 'Hold an amount' });
  await page.getByLabel('Amount in ETB').fill('300');
  await page.getByLabel('Reason').fill('Lost the savings book');
  await change(page);
  await open(page, path, 'Blocks');
  await expect(figure(page, 'Can be taken out')).toContainText('1,200.50');
  await page.getByRole('button', { name: 'End: Lost the savings book' }).click();
  await page.getByLabel('Reason').fill('Found again');
  await change(page);
  await open(page, path);
  await readableTabs(page);

  // The search on top finds the account by its number.
  const number = (await page.locator('.crumb .num').first().innerText()).trim();
  if (phone()) await page.getByRole('button', { name: 'Search', exact: true }).click();
  await page.getByRole('combobox', { name: 'Search clients, accounts and the menu' }).fill(number);
  await expect(page.getByText(`Savings account ${number}`)).toBeVisible();

  await act(page, path, 'Close');
  await page.getByLabel('Reason').fill('Moves to another town');
  await page.getByLabel('It is paid out by').selectOption({ label: 'Bank transfer' });
  await change(page);
  await open(page, path);
  await expect(page.getByText(/^Closed on/)).toBeVisible();
  await open(page, `${back}/clients/${almaz.id}`, 'Accounts');
  await expect(page.getByRole('row', { name: product })).toContainText('Closed');
});

test('money moves between accounts, once and again and again', async ({ page }) => {
  test.slow();
  const word = newFamily();
  const product = await addSavings(page, `Savings ${word}`);
  const type = await addProduct(page, '/products/account_type', `Two sign ${word}`, { family: 'everyday', owners_least: 1, owners_most: 3, signing: 'all', person: true, withdraw: 'any' }, { owners: 1 });
  const joint = await addSavings(page, `Joint ${word}`, { account_type: type });
  const hana = await addPerson(page, 'Hana'), yonas = await addPerson(page, 'Yonas');
  const from = await addAccount(page, hana.id, joint, '5000', { people: [{ client_id: yonas.id, role: 'owner' }], signing: 'all' });
  const to = await addAccount(page, yonas.id, product, '100');

  await open(page, `${back}/transfers`);
  await pick(page, 'Account that pays', from.number);
  await pick(page, 'To account', to.number);
  await page.getByLabel('Amount in ETB').fill('750');
  await expect(page.getByRole('button', { name: 'Send for approval', exact: true })).toBeDisabled();
  await page.getByRole('checkbox', { name: hana.name }).check();
  await page.getByRole('checkbox', { name: yonas.name }).check();
  await readable(page);
  await change(page);
  await open(page, `${back}/savings/${to.id}`, 'Movements');
  await expect(figure(page, 'Balance')).toContainText('850.00');
  await expect(page.getByRole('link', { name: from.number })).toBeVisible();

  // A payment that waits until both signed.
  await act(page, `${back}/savings/${from.id}`, 'Collect signatures');
  await page.getByLabel('Amount in ETB').fill('250');
  await page.getByRole('checkbox', { name: hana.name }).check();
  await change(page);
  await open(page, `${back}/savings/${from.id}`, 'Signatures');
  await expect(page.getByRole('row', { name: 'Withdrawal' })).toContainText('1 of 2');
  await page.getByRole('button', { name: 'Add signatures: 250.00' }).click();
  await page.getByRole('checkbox', { name: yonas.name }).check();
  await change(page);
  await act(page, `${back}/savings/${from.id}`, 'Withdraw');
  await page.getByLabel('Payment with its signatures').selectOption({ index: 1 });
  await expect(page.getByLabel('Amount in ETB')).toHaveValue('250.00');
  await page.getByLabel('How the money goes').selectOption({ label: 'Bank transfer' });
  await change(page);
  await open(page, `${back}/savings/${from.id}`);
  await expect(figure(page, 'Balance')).toContainText('4,000.00');

  await open(page, `${back}/standing-instructions`);
  await page.getByRole('button', { name: 'New instruction' }).click();
  await pick(page, 'Account that pays', to.number);
  await page.getByLabel(/^Name\b(?! account)/).fill(`Rent ${word}`);
  await pick(page, 'To account', from.number);
  await page.getByLabel('Amount in ETB').fill('200');
  await page.getByLabel('The first time on').fill('2027-01-05');
  await change(page);
  await open(page, `${back}/standing-instructions`);
  await page.getByLabel('Client or account number').fill(to.number);
  const line = page.getByRole('row', { name: `Rent ${word}` });
  await expect(line).toContainText('Every month');
  await readable(page);
  await line.getByRole('button', { name: `End: Rent ${word}` }).click();
  await page.getByLabel('Reason').fill('Moved out');
  await change(page);
  await open(page, `${back}/savings/${to.id}`, 'Standing instructions');
  await expect(page.getByRole('row', { name: `Rent ${word}` })).toContainText('Moved out');
});

test('deposits with a term', async ({ page }) => {
  test.slow();
  const word = newFamily();
  await addDeposit(page, 'fixed_deposit', `Fixed ${word}`);
  await addDeposit(page, 'recurring_deposit', `Monthly ${word}`, { every: 7, unit: 'days', deposit_usual: '500' });
  const savings = await addSavings(page, `Savings ${word}`);
  const marta = await addPerson(page, 'Marta');
  const own = await addAccount(page, marta.id, savings, '100');

  await open(page, `${back}/fixed-deposits/new?client=${marta.id}`);
  await page.getByLabel('Product').selectOption({ label: `Fixed ${word}` });
  await expect(page.getByText('Interest: 8% a year.')).toBeVisible();
  await page.getByLabel(/^Days\b(?! account)/).fill('21');
  await expect(page.getByText('Interest: 10% a year.')).toBeVisible();
  await page.getByLabel('At the end').selectOption({ label: 'Pay back' });
  await page.getByLabel('The money goes to').selectOption({ index: 1 });
  await readable(page);
  await change(page);
  await open(page, `${back}/clients/${marta.id}`, 'Accounts');
  await expect(page.getByRole('row', { name: own.number })).toBeVisible();
  await page.getByRole('row', { name: `Fixed ${word}` }).getByRole('link').click();
  await expect(page).toHaveURL(/fixed-deposits\/.{36}$/);
  const fixed = new URL(page.url()).pathname;
  await act(page, fixed, 'Deposit');
  await expect(page.getByLabel('Amount in ETB')).toHaveValue('10000.00');
  await page.getByLabel('How the money came').selectOption({ label: 'Bank transfer' });
  await change(page);
  await open(page, fixed);
  await expect(figure(page, 'Interest')).toContainText('10%');
  await readableTabs(page);
  await act(page, fixed, 'End early');
  const figures = page.getByRole('table', { name: 'What the client gets' });
  await expect(figures).toContainText('At the end');
  await page.getByLabel('Reason').fill('Needs the money');
  await readable(page);

  await open(page, `${back}/recurring-deposits/new?client=${marta.id}`);
  await page.getByLabel('Product').selectOption({ label: `Monthly ${word}` });
  await page.getByLabel(/^Days\b(?! account)/).fill('28');
  await change(page);
  await open(page, `${back}/recurring-deposits`);
  await page.getByLabel('Client or account number').fill(marta.name);
  await page.getByRole('row', { name: marta.name }).getByRole('link').click();
  await expect(page.getByText('This account waits for the first deposit of ETB 500.00.')).toBeVisible();
  await readableTabs(page);
});

test('member shares are bought and given back', async ({ page }) => {
  test.slow();
  const word = newFamily();
  await addShares(page, `Shares ${word}`);
  const savings = await addSavings(page, `Savings ${word}`);
  const dawit = await addPerson(page, 'Dawit');
  const own = await addAccount(page, dawit.id, savings, '5000');

  await open(page, `${back}/shares`);
  await page.getByRole('link', { name: 'New share account' }).click();
  await pick(page, /^Client$/, dawit.name);
  await page.getByRole('combobox', { name: 'Shares', exact: true }).selectOption({ label: `Shares ${word}` });
  await page.getByLabel('Paid from the account').selectOption({ index: 1 });
  await page.getByLabel('Number of shares').fill('12');
  await expect(page.getByText('Together ETB 1,200.00.')).toBeVisible();
  await readable(page);
  await change(page);
  await open(page, `${back}/shares`);
  await page.getByLabel('Client or account number').fill(dawit.name);
  await readable(page);
  await page.getByRole('row', { name: dawit.name }).getByRole('link').click();
  await expect(figure(page, 'Worth today')).toContainText('1,200.00');
  const path = new URL(page.url()).pathname;
  await act(page, path, 'Buy more');
  await page.getByLabel('Number of shares').fill('3');
  await change(page);
  await act(page, path, 'Give back');
  await page.getByLabel('Number of shares').fill('5');
  await expect(page.getByLabel('Number of shares')).toHaveAccessibleDescription(/500\.00/);
  await change(page);
  await open(page, path, 'Movements');
  await page.getByRole('button', { name: 'Take back: Given back 5' }).click();
  await page.getByLabel('Reason').fill('Wrong number');
  await change(page);
  await open(page, path);
  await expect(figure(page, 'Worth today')).toContainText('1,500.00');
  await readableTabs(page);
  await open(page, `${back}/savings/${own.id}`);
  await expect(figure(page, 'Balance')).toContainText('3,500.00');
});

test('a dividend is worked out, declared and taken back', async ({ page }) => {
  test.slow();
  const word = newFamily();
  await addShares(page, `Shares ${word}`);
  const savings = await addSavings(page, `Savings ${word}`);
  const ruth = await addPerson(page, 'Ruth');
  const own = await addAccount(page, ruth.id, savings, '100');
  const { client } = await get<{ client: { number: string } }>(page, `/clients/${ruth.id}`);
  // Shares from the old system, because a dividend counts only days that are over.
  await page.goto('/office/administration/all-organization/bulk-import/share_accounts');
  await page.getByLabel('Excel or CSV file').setInputFiles({ name: 'shares.csv', mimeType: 'text/csv', buffer: Buffer.from(`Number;Client;Product;Currency;Savings account;Shares;Price paid;Bought on\nOLD-${word};${client.number};Shares ${word};ETB;${own.number};30;100;2020-01-01\n`) });
  await page.getByRole('button', { name: 'Upload', exact: true }).click();
  await expect(page.getByText('Tried, nothing added yet')).toBeVisible();
  // The old system says the same as the file.
  await expect(page.getByLabel(/in the old system/).first()).toBeVisible();
  for (const field of await page.getByLabel(/in the old system/).all()) {
    const says = await field.evaluate((e) => e.getAttribute('aria-describedby')!.split(' ').map((id) => document.getElementById(id)!.textContent).join(' '));
    await field.fill(says.match(/The file says ([\d.,]+)/)![1]!);
  }
  await change(page);
  await expect(page.getByText('Completed')).toBeVisible({ timeout: 15_000 });

  const fill = async (each: string) => {
    await page.getByRole('combobox', { name: 'Shares', exact: true }).selectOption({ label: `Shares ${word}` });
    await page.getByLabel(/^From/).fill('2026-01-01');
    await page.getByLabel(/^To\b/).fill('2026-06-30');
    await page.getByLabel('For one share that was held all the time').fill(each);
  };
  await open(page, `${back}/shares`, 'Dividends');
  await page.getByRole('button', { name: 'Declare a dividend' }).click();
  await fill('5');
  await expect(page.getByRole('button', { name: 'Send for approval', exact: true })).toBeDisabled();
  await page.getByRole('button', { name: 'Work it out' }).click();
  await expect(figure(page, 'Costs together')).toContainText('150.00');
  await pick(page, /^Paid from/, '31100');
  await readable(page);
  await change(page);
  await open(page, `${back}/shares`, 'Dividends');
  const line = page.getByRole('row', { name: `Shares ${word}` });
  await expect(line).toContainText('Paid with the next day end');
  await readable(page);
  await line.getByRole('button', { name: `Take back: Shares ${word}` }).click();
  await page.getByLabel('Reason').fill('The meeting decided again');
  await change(page);
  await open(page, `${back}/shares`, 'Dividends');
  await expect(line).toContainText('Taken back');
});

test('the rule for unclaimed money is changed with a second person', async ({ page }) => {
  await open(page, '/office/back-office/unclaimed-money');
  await expect(page.getByText('No account is old enough.')).toBeVisible();
  await page.getByRole('tab', { name: 'Rule' }).click();
  await page.getByLabel('Years without use').fill('many');
  await page.getByRole('button', { name: 'Send for approval' }).click();
  await expect(page.getByLabel('Years without use')).toHaveAttribute('aria-invalid', 'true');
  await page.getByLabel('Years without use').fill('15');
  await page.getByLabel('Days after the notice').fill('90');
  await sendBack(await send(page), 'Ask the compliance office');
});
