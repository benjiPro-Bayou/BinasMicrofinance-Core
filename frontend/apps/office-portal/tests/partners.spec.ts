import { newRequestNumber } from '@binas/api-client';
import { addAccount, plainSavings, get } from '../../../tests/accounts';
import { addPerson, branch, pick } from '../../../tests/clients';
import { approve, change, put, send, sendBack } from '../../../tests/people';
import { expect, phone, readable, test } from '../../../tests/quiet';

const home = '/office/administration/integrations';
const word = () => Math.random().toString(36).replace(/[^a-z]/g, '').slice(0, 6).padEnd(6, 'x');

test('a partner is written down, gets its settings, and an older version can be opened again', async ({ page }) => {
  test.slow();
  const name = `Switch ${word()}`;
  await page.goto(`${home}/new`);
  await page.getByLabel(/^Name/).fill(name);
  await page.getByLabel(/^Short code/).fill(word());
  await page.getByLabel(/^Type/).selectOption('national_switch');
  await page.getByRole('button', { name: 'Send for approval' }).click();
  await expect(page.getByText('Fill in this field.')).toBeVisible();
  await page.getByLabel(/^Contact for technical/).fill('Help desk, 0110000000');
  await page.getByLabel(/^Contact for money/).fill('Money desk, 0110000001');
  await page.getByLabel(/^Contract from/).fill('2026-12-01');
  await readable(page);
  const first = await send(page);
  await sendBack(first, 'The contract has an end');
  await page.goto(`/office/administration/to-check/${first}`);
  await page.getByRole('button', { name: 'Correct it' }).click();
  await expect(page.getByLabel(/^Name/)).toHaveValue(name);
  await page.getByLabel(/^Contract until/).fill('2028-11-30');
  await approve(await send(page));

  await page.goto(home);
  await page.getByLabel('Partner name or code').fill(name);
  await page.getByRole('link', { name }).click();
  await expect(page.getByText('All settings', { exact: true })).toBeVisible();
  await readable(page);

  await page.getByRole('tab', { name: 'Settings' }).click();
  await page.getByLabel(/^Connection type/).selectOption('json');
  await page.getByLabel(/^Test address/).fill('http://test.switch.example');
  await page.getByLabel(/^Live address/).fill('https://live.switch.example');
  await page.getByLabel(/^Networks/).fill('196.188.0.0/24\n');
  const part = page.getByLabel(/^Part$|^Part\b/).first();
  await part.selectOption('services');
  await page.getByLabel(/^Add a service/).selectOption('send');
  await page.getByLabel('Client app').check();
  await page.getByLabel(/^Path/).fill('/payments/{reference}');
  await page.getByRole('button', { name: 'Add a field', exact: true }).click();
  await page.getByLabel(/^Our field 1/).selectOption('amount');
  await page.getByLabel(/^Partner field 1/).fill('payment.amount');
  await page.getByRole('button', { name: 'Add a code' }).click();
  await page.getByLabel(/^Code 1/).fill('00');
  await page.getByLabel(/^Means 1/).selectOption('paid');
  await readable(page);
  await part.selectOption('money');
  await pick(page, /^Clearing, money out/, '22310');
  await pick(page, /^Settlement bank account/, '10200');
  await pick(page, /^Fee income/, '41200');
  await readable(page);
  await part.selectOption('limits');
  await page.getByLabel(/^Largest payment/).fill('50,000');
  await page.getByLabel(/^One client, one day/).fill('100,000');
  await page.getByLabel(/^Whole partner/).fill('5,000,000');
  await readable(page);
  await part.selectOption('fees');
  await page.getByRole('button', { name: 'Add a step' }).click();
  await page.getByLabel('Step 1, payments up to').fill('50,000');
  await page.getByLabel(/^Client pays/).fill('10');
  await readable(page);
  await page.getByLabel(/^What changes/).fill('As in the contract');
  await page.getByRole('button', { name: 'Send for approval' }).click();
  await expect(page.getByText(/^Connection: This address does not fit/)).toBeVisible();
  await part.selectOption('connection');
  await page.getByLabel(/^Test address/).fill('https://test.switch.example');
  await change(page);
  await page.reload();
  await expect(page.getByText('Ledger accounts that these payments need')).toBeVisible();
  await expect(page.getByText('Version 1', { exact: true })).toBeVisible();

  await page.getByRole('tab', { name: 'Settings' }).click();
  await part.selectOption('money');
  await pick(page, /^Differences/, '19900');
  await page.getByLabel(/^What changes/).fill('The account for differences');
  await change(page);
  await page.reload();
  await expect(page.getByText('Everything is filled in.')).toBeVisible();
  await page.getByRole('tab', { name: 'Versions' }).click();
  await readable(page);
  await page.getByRole('button', { name: 'Open version 1' }).click();
  await expect(page.getByText(/^These are the settings of version 1/)).toBeVisible();

  // The settings go to another partner, as they go from the test system to the
  // live one. That partner takes files.
  await page.getByRole('tab', { name: 'Versions' }).click();
  const coming = page.waitForEvent('download');
  await page.getByRole('button', { name: 'Save version 2 as a file' }).click();
  const file = await (await coming).path();
  const id = newRequestNumber();
  await put(page, `/partners/${id}`, { version: 0, code: word().toUpperCase(), name: `Files ${word()}`, type: 'bank', country: 'ET', contact_technical: 'Help desk', contact_money: 'Money desk' });
  await page.goto(`${home}/${id}`);
  await page.getByRole('tab', { name: 'Settings' }).click();
  await page.getByText('Take the settings from a file').click();
  const field = page.getByLabel('File with settings');
  await field.setInputFiles({ name: 'other.json', mimeType: 'application/json', buffer: Buffer.from('{}') });
  await expect(page.getByText('This is no file with settings of a partner.')).toBeVisible();
  await field.setInputFiles(file);
  await expect(page.getByText(/^These are the settings of \w+, version 2, from the file/)).toBeVisible();
  await expect(page.getByLabel(/^Live address/)).toHaveValue('https://live.switch.example');
  await page.getByLabel(/^Connection type/).selectOption('files');
  await page.getByLabel(/^Test address/).fill('sftp://test.bank.example/binas');
  await page.getByLabel(/^Live address/).fill('sftp://live.bank.example/binas');
  await page.getByLabel(/^Sign in method/).selectOption('password');
  await page.getByLabel(/^Public key of the server/).fill('ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl');
  await page.getByLabel(/^File of their report/).fill('/out/{date}.csv');
  await readable(page);
  await part.selectOption('services');
  await page.getByLabel(/^Path(?! of)/).fill('/in/{reference}.csv');
  await page.getByLabel(/^Path of the answer/).fill('/out/{reference}.csv');
  await readable(page);
  await page.getByLabel(/^What changes/).fill('Files, as in the contract');
  await change(page);
  await page.reload();
  await expect(page.getByText('Version 1', { exact: true })).toBeVisible();
});

test('a bank is added and a partner is chosen for it', async ({ page }) => {
  test.slow();
  const [partner, bank] = [`Gateway ${word()}`, `Bank ${word()}`];
  await page.goto(`${home}/new`);
  await page.getByLabel(/^Name/).fill(partner);
  await page.getByLabel(/^Short code/).fill(word());
  await page.getByLabel(/^Contact for technical/).fill('Help desk');
  await page.getByLabel(/^Contact for money/).fill('Money desk');
  await change(page);

  await page.goto(`${home}/banks`);
  await page.getByRole('button', { name: 'Add a bank' }).click();
  await page.getByLabel(/^Name/).fill(bank);
  await page.getByLabel(/^Short name/).fill(bank);
  await page.getByLabel(/^Code/).fill(word());
  await readable(page);
  await change(page);
  await page.reload();
  await expect(page.getByRole('table', { name: 'Banks and wallets' })).toContainText(bank);

  await page.goto(`${home}/partner-choice`);
  await page.getByRole('button', { name: 'Add a line' }).click();
  await page.getByLabel(/^To/).last().selectOption('one');
  await page.getByLabel(/^Bank or wallet/).last().selectOption({ label: bank });
  await page.getByLabel(/^First partner/).last().selectOption({ label: partner });
  await readable(page);
  await change(page);
  await page.reload();
  await expect(page.getByLabel(/^Bank or wallet/).last().locator('option:checked')).toHaveText(bank);
});

test('a partner is tested, started, stopped and started again, and the money there is loaded', async ({ page }) => {
  test.slow();
  const partner = `Played ${word()}`;
  await page.goto(`${home}/new`);
  await page.getByLabel(/^Name/).fill(partner);
  await page.getByLabel(/^Short code/).fill(word());
  await page.getByLabel(/^Contact for technical/).fill('Help desk');
  await page.getByLabel(/^Contact for money/).fill('Money desk');
  await page.getByLabel(/^Contract from/).fill('2026-12-01');
  await change(page);
  // Its settings are those of the sample partner.
  const { items } = await get<{ items: { id: string; name: string }[] }>(page, '/partners');
  const [mine, sample] = [items.find((p) => p.name === partner)!, items.find((p) => p.name === 'Switch SAMPLE')!];
  const { settings } = await get<{ settings: object }>(page, `/partners/${sample.id}`);
  await put(page, `/partners/${mine.id}/settings`, { number: 0, note: 'As the sample', settings }, 'POST');

  await page.goto(`${home}/${mine.id}`);
  await expect(page.getByText('6 tests have not passed yet.')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Start real payments' })).toBeDisabled();
  await page.getByRole('tab', { name: 'Settings' }).click();
  await page.getByLabel(/^Part\b/).first().selectOption('services');
  await page.getByLabel('Show the message of').selectOption('send');
  await page.getByRole('button', { name: 'Show the message' }).click();
  await expect(page.getByText('POST /payments/{reference}')).toBeVisible();
  await readable(page);
  await page.getByLabel(/^Part\b/).first().selectOption('tests');
  await page.getByRole('button', { name: 'Run: Name of a receiver' }).click();
  await expect(page.getByText('Passed', { exact: true })).toBeVisible();
  await page.getByRole('tab', { name: 'Tests' }).click();
  for (const kind of ['Name of a receiver', 'A payment that is paid', 'A payment that is refused', 'A payment without an answer', 'A payment that the partner sends to us', 'Such a payment that we send back']) await page.getByRole('button', { name: `Run: ${kind}` }).click();
  await expect(page.getByText('Passed', { exact: true })).toHaveCount(6);
  await readable(page);
  await page.getByRole('tab', { name: 'Overview' }).click();
  await expect(page.getByText('All tests have passed.')).toBeVisible();
  await page.getByRole('button', { name: 'Start real payments' }).click();
  await readable(page);
  await change(page);
  await page.reload();
  await expect(page.getByText('Working', { exact: true })).toBeVisible();
  await expect(page.getByText('Payments today')).toBeVisible();
  await readable(page);

  await page.getByRole('tab', { name: 'Messages' }).click();
  await page.getByRole('button', { name: /^Open the message/ }).first().click();
  await expect(page.getByRole('dialog')).toContainText('What we sent');
  await readable(page);
  await page.keyboard.press('Escape');

  // Stopping needs nobody else, starting again does.
  await page.getByRole('tab', { name: 'Overview' }).click();
  await page.getByRole('button', { name: 'Stop this partner' }).click();
  await page.getByRole('button', { name: 'Stop it now' }).click();
  await expect(page.getByText('Fill in this field.')).toBeVisible();
  await page.getByLabel(/^Reason/).fill('They do not answer');
  await page.getByRole('button', { name: 'Stop it now' }).click();
  await expect(page.getByText('Stopped', { exact: true })).toBeVisible();
  await expect(page.getByText(/They do not answer/)).toBeVisible();

  await page.goto('/office/accounting/prefunded-accounts');
  await page.getByRole('link', { name: partner }).click();
  await expect(page.getByRole('heading', { level: 1, name: partner })).toBeVisible();
  await expect(page.getByText('No more payments')).toBeVisible();
  await page.getByRole('button', { name: 'Load money' }).click();
  await page.getByLabel(/^Amount in ETB/).fill('25,000');
  await page.getByLabel(/^Number of the transfer/).fill(`T-${word()}`);
  await readable(page);
  await change(page);
  await page.reload();
  await expect(page.getByText('Enough', { exact: true })).toBeVisible();
  await expect(page.getByRole('table', { name: 'Loads' })).toContainText('25,000.00');
  await readable(page);
});

test('a report of a partner shows what does not fit, and what is open is settled', async ({ page }) => {
  test.slow();
  const code = phone() ? 'NETB' : 'NETA';
  const client = await addPerson(page, 'Settling');
  const account = await addAccount(page, client.id, await plainSavings(page), '100');
  const [fits, other, missing] = ['A', 'B', 'C'].map((x) => `${x}-${word()}`);
  for (const [reference, amount] of [[fits, '100'], [other, '200'], [missing, '300']]) expect(await (await page.request.get(`/v1/test/partner-brings?partner=${code}&reference=${reference}&number=${account.number}&amount=${amount}`)).text()).toBe('');

  // The report comes in like every other file.
  const headers = { 'Request-Number': newRequestNumber(), Origin: 'http://127.0.0.1:3101', 'Content-Type': 'application/octet-stream' };
  const extra = `D-${word()}`;
  const data = `Partner,Reference,Date,Money in,Money out\n${code},${fits},2026-12-24,100,\n${code},${other},2026-12-24,190,\n${code},${extra},2026-12-24,,50\n`;
  const file = await (await page.request.post(`/v1/import-kinds/partner_report/files?name=${newRequestNumber()}.csv`, { data, headers })).json() as { id: string };
  const until = (state: string) => expect.poll(async () => (await get<{ file: { state: string } }>(page, `/imports/${file.id}`)).file.state, { timeout: 30_000 }).toBe(state);
  await until('tried');
  await put(page, `/imports/${file.id}/load`, { old: [{ name: 'Records', value: '3' }, { name: 'Money in', value: '290' }, { name: 'Money out', value: '50' }] }, 'POST');
  await until('done');

  await page.goto('/office/accounting/partner-settlement');
  await page.getByRole('link', { name: `Switch ${code}` }).first().click();
  const table = page.getByRole('table', { name: 'Differences' });
  const line = (reference: string) => table.getByRole('row').filter({ hasText: reference });
  await expect(line(missing!)).toContainText('Not in their report');
  await expect(line(other!)).toContainText('Another amount');
  await expect(line(extra)).toContainText('Not with us');
  await expect(line(fits!)).toHaveCount(0);
  await readable(page);
  for (const reference of [missing!, other!, extra]) {
    await line(reference).getByRole('button', { name: `Solve ${reference}` }).click();
    await page.getByRole('button', { name: 'Send for approval' }).click();
    await expect(page.getByText('Fill in this field.')).toBeVisible();
    await page.getByLabel(/^Often it is/).selectOption('They correct it in the next report');
    await change(page);
    await page.reload();
  }
  await expect(page.getByText('Everything fits.')).toBeVisible();

  await expect(page.getByText('The partner pays ETB 600.00')).toBeVisible();
  await page.getByRole('button', { name: 'Settle it' }).click();
  await page.getByLabel(/^What the bank moved/).fill('590');
  const transfer = `FT-${word()}`;
  await page.getByLabel(/^Number of the transfer/).fill(transfer);
  await readable(page);
  await change(page);
  await page.reload();
  await expect(page.getByText('Nothing is open.')).toBeVisible();
  await page.getByRole('link', { name: transfer }).click();
  await expect(page.getByText('The partner paid ETB 590.00')).toBeVisible();
  await expect(page.getByText('On the account for differences')).toBeVisible();
  await expect(page.getByRole('table', { name: 'Money from other banks' })).toContainText(missing!);
  await readable(page);
});

test('money that came from another bank is in the list', async ({ page }) => {
  const client = await addPerson(page, 'Receiving');
  const account = await addAccount(page, client.id, await plainSavings(page), '100');
  const reference = `IN-${word()}`;
  // The partner sends it twice, and it counts once.
  for (let n = 0; n < 2; n++) expect(await (await page.request.get(`/v1/test/partner-brings?reference=${reference}&number=${account.number}&amount=250.50`)).text()).toBe('');
  expect((await get<{ account: { balance: string } }>(page, `/accounts/${account.id}`)).account.balance).toBe('350.50');
  await page.goto('/office/accounting/partner-payments');
  await page.getByRole('button', { name: 'Money that came in' }).click();
  await page.getByLabel('Our reference or that of the partner').fill(reference);
  const row = page.getByRole('table', { name: 'Money from other banks' }).getByRole('row').filter({ hasText: reference });
  await expect(row).toContainText('Dawit Bekele, Sample Bank, ••7890');
  await expect(row).toContainText('ETB 250.50');
  await expect(row).toContainText('The partner owes it');
  await readable(page);

  // A part of it goes back to its sender. Never more than came.
  await row.getByRole('link').click();
  await page.getByRole('button', { name: 'Send it back' }).click();
  await page.getByLabel(/^Amount in ETB/).fill('250.51');
  await page.getByLabel(/^Why/).fill('Wrong account');
  await page.getByRole('button', { name: 'Send for approval', exact: true }).click();
  await expect(page.getByText('Only ETB 250.50 of this payment is left to give back.')).toBeVisible();
  await page.getByLabel(/^Amount in ETB/).fill('100');
  await readable(page);
  await change(page);
  await page.reload();
  await expect(page.getByText('ETB 150.50')).toBeVisible();
  expect((await get<{ account: { balance: string } }>(page, `/accounts/${account.id}`)).account.balance).toBe('250.50');

  // The partner asks about the rest. The dispute has a last day.
  const keeper = `Keeper${Date.now() % 1_000_000}`;
  await put(page, `/employees/${newRequestNumber()}`, { version: 0, first_name: keeper, last_name: 'Haile', office_id: await branch(page), loan_officer: false, joined_on: '2020-01-01', status: 'active' });
  await page.getByRole('button', { name: 'Open a dispute' }).click();
  await page.getByLabel(/^Raised by/).selectOption('partner');
  await page.getByLabel(/^What it is about/).selectOption('not_allowed');
  await page.getByLabel(/^Last day/).fill('2030-01-10');
  await pick(page, /^Looks after it/, keeper, keeper);
  await page.getByLabel(/^What happened/).fill('The sender says that somebody else sent it');
  await readable(page);
  const first = await send(page);
  await sendBack(first, 'Write the reference of the partner too');
  await page.goto(`/office/administration/to-check/${first}`);
  await page.getByRole('button', { name: 'Correct it' }).click();
  await expect(page.getByLabel(/^What happened/)).toHaveValue('The sender says that somebody else sent it');
  await pick(page, /^Looks after it/, keeper, keeper);
  const theirs = `CASE-${word()}`;
  await page.getByLabel(/^Reference of the partner/).fill(theirs);
  await change(page);
  await page.goto('/office/accounting/partner-payments');
  await page.getByRole('button', { name: 'Disputes' }).click();
  await expect(page.getByRole('table', { name: 'Disputes' })).toContainText(keeper);
  await readable(page);
  await page.getByRole('row').filter({ hasText: keeper }).getByRole('link').click();
  await expect(page.getByText(theirs)).toBeVisible();
  await page.getByLabel(/^What became of it/).selectOption('refused');
  await page.getByLabel(/^What was agreed/).fill('The sender was wrong');
  await readable(page);
  await change(page, page.locator('form').filter({ hasText: 'How it ended' }));
  await page.reload();
  await expect(page.getByText('It was refused').first()).toBeVisible();
  await expect(page.getByRole('button', { name: 'Send for approval' })).toHaveCount(0);
});
