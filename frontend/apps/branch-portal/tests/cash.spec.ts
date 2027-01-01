import { newRequestNumber } from '@binas/api-client';
import type { Page } from '@playwright/test';
import { addAccount, addSavings, plainSavings, get } from '../../../tests/accounts';
import { addCompany, addPerson, branch, newFamily, open, pick } from '../../../tests/clients';
import { addPapers, closeDrawer, openDrawer } from '../../../tests/counter';
import { ownBranch } from '../../../tests/limits';
import { runs } from '../../../tests/loans';
import { approve, change, put, second, send, sendBack } from '../../../tests/people';
import { expect, readable, test } from '../../../tests/quiet';

const site = 'http://127.0.0.1:3101';
// One person has one open drawer at a time, so these run one after the other.
test.describe.configure({ mode: 'default' });

/** One day of a drawer, from the bank to the closed office. Each run has its own office. */
test('a teller opens a drawer, counts, brings cash back and closes with a difference', async ({ page, browser }) => {
  test.setTimeout(120_000);
  const office = await ownBranch(page, 13); // its closed day would stop the other tests
  const choose = async () => {
    const field = page.getByRole('combobox', { name: 'Office' });
    await field.fill(office.name);
    await page.getByRole('option').filter({ hasText: office.name }).first().click();
    await expect(page.locator('.crumb')).toContainText(office.name);
  };

  // The supervisor adds a drawer with a limit, and gives it to a cashier.
  const name = `Window ${Date.now() % 100_000}`;
  await page.goto('/branch/supervisor/tellers');
  await choose();
  await page.getByRole('button', { name: 'New drawer' }).click();
  await page.getByLabel('Name').fill(name);
  await page.getByRole('button', { name: 'Set the most cash' }).click();
  await page.getByLabel('Most cash in the drawer').fill('3,000.00');
  await change(page);
  await page.getByRole('link', { name }).click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText(name);
  const drawer = page.url().split('/').at(-1)!;
  const { id: me } = await (await page.request.get('/v1/me')).json() as { id: string };
  const given = await page.request.put(`/v1/drawers/${drawer}/cashiers/${newRequestNumber()}`, {
    data: { version: 0, user_id: me, starts_on: '2026-12-01', ends_on: '2027-12-31' }, headers: { 'Request-Number': newRequestNumber(), Origin: site },
  });
  await approve((await given.json() as { request_id: string }).request_id);
  await expect(page.getByRole('table', { name: 'Cashiers' }).getByRole('button', { name: /^Change the days of/ })).toBeVisible();

  await closeDrawer(page);
  await page.goto('/branch/supervisor/vault');
  await page.getByRole('tab', { name: 'With the bank' }).click();
  await page.getByRole('textbox', { name: 'Pieces of 200', exact: true }).fill('20');
  await expect(page.getByText('ETB 4,000.00')).toBeVisible();
  await change(page);
  await page.getByRole('tab', { name: 'Now' }).click();
  await expect(page.getByRole('table', { name: 'Cash of the office' }).getByText('4,000.00').first()).toBeVisible();

  // The drawer opens, and the cash counts only after the teller has accepted it.
  await page.goto('/branch/teller');
  await page.getByLabel('Drawer').selectOption({ label: name });
  await page.getByRole('button', { name: 'Ask for cash from the vault' }).click();
  await page.getByLabel('Cash from the vault').fill('2,000');
  await change(page);
  await page.getByRole('link', { name: 'Count and accept it' }).click();
  await page.getByRole('button', { name: 'Count', exact: true }).click();
  await page.getByRole('textbox', { name: 'Pieces of 200', exact: true }).fill('9');
  await page.getByRole('button', { name: 'Accept ETB 2,000.00' }).click();
  await expect(page.getByText('Your count is not the same as what was sent.')).toBeVisible();
  await page.getByRole('textbox', { name: 'Pieces of 200', exact: true }).fill('10');
  await page.getByRole('button', { name: 'Accept ETB 2,000.00' }).click();
  await expect(page.getByText('ETB 2,000.00 is in your drawer now.')).toBeVisible();

  await page.goto('/branch/teller/cash-count');
  await page.getByRole('textbox', { name: 'Pieces of 200', exact: true }).fill('9');
  await page.getByRole('button', { name: 'Save count' }).click();
  await expect(page.getByText('The count is saved with a difference of -200.00')).toBeVisible();

  await page.goto('/branch/teller/vault-requests');
  await page.getByRole('tab', { name: 'Bring cash back' }).click();
  await page.getByRole('textbox', { name: 'Pieces of 200', exact: true }).fill('1');
  await change(page);

  // One note is missing at the end. The supervisor sends the request back, and it is corrected.
  await page.goto('/branch/teller/end-of-day');
  await page.getByRole('textbox', { name: 'Pieces of 200', exact: true }).fill('8');
  await page.getByRole('button', { name: 'Send for approval', exact: true }).click();
  await expect(page.getByLabel('Reason for the difference')).toHaveAttribute('aria-invalid', 'true');
  await page.getByLabel('Reason for the difference').fill('One note');
  const id = await send(page);
  const other = await (await browser.newContext({ storageState: second() })).newPage();
  await other.goto(`/branch/supervisor/to-check/${id}`);
  await other.getByLabel('Reason, for reject and send back').fill('Write more about it');
  await other.getByRole('button', { name: 'Send back' }).click();
  await expect(other.getByText('Sent back', { exact: true }).first()).toBeVisible();
  await other.context().close();
  await page.goto(`/branch/teller/to-check/${id}`);
  await page.getByRole('button', { name: 'Correct it' }).click();
  await expect(page).toHaveURL(/\/teller\/end-of-day$/);
  await expect(page.getByRole('textbox', { name: 'Pieces of 200', exact: true })).toHaveValue('8');
  await page.getByLabel('Reason for the difference').fill('One note was given by mistake');
  await change(page);
  await expect(page.getByText('Your drawer is closed. Open it first.')).toBeVisible();

  // The office closes its day, and the cash book shows the difference.
  await page.goto('/branch/supervisor/vault');
  await page.getByRole('tab', { name: 'Close the day' }).click();
  await page.getByRole('textbox', { name: 'Pieces of 200', exact: true }).fill('19');
  await change(page);
  await expect(page.getByText(/is closed by/)).toBeVisible();
  await page.goto('/branch/supervisor/cash-book');
  const book = page.getByRole('table', { name: 'Cash book' });
  await expect(book.getByRole('row').filter({ hasText: name })).toContainText('-200.00');
  await page.getByRole('tab', { name: 'Counts' }).click();
  await page.getByRole('button', { name: 'With a difference' }).click();
  await expect(page.getByText('One note was given by mistake')).toBeVisible();
  await noProblems(page);
});

/** Sends a payment of the counter and gives the request that the page waits for. */
async function ask(page: Page) {
  await page.getByRole('button', { name: 'Send for approval', exact: true }).click();
  const link = page.getByRole('link', { name: 'Look at it or take it back' });
  await expect(link).toBeVisible();
  return (await link.getAttribute('href'))!.split('/').at(-1)!;
}
const receipt = (page: Page) => page.getByRole('table', { name: 'Receipt' });
const compared = (page: Page) => page.getByLabel('I compared the ID paper, the photo and the signature').check();

test('money comes in and goes out at the counter, and the page tells when to pay', async ({ page, browser }) => {
  test.setTimeout(120_000);
  const office = await ownBranch(page, 8);
  const [client, product] = [await addPerson(page, 'Counter', undefined, { office: office.id }), await plainSavings(page)];
  await addPapers(page, client.id);
  const account = await addAccount(page, client.id, product, '30000');
  await openDrawer(page, office, 100);

  // A deposit: the notes on the table give the change, and the page itself says when it is booked.
  await page.goto('/branch/teller');
  await page.locator('main').getByRole('link', { name: 'Deposit' }).click();
  await pick(page, 'Client or account', account.number, client.name);
  await expect(page.getByRole('heading', { name: client.name })).toBeVisible();
  await expect(page.getByRole('img', { name: 'Signature' })).toBeVisible();
  await expect(page.getByText('Kebele ID')).toBeVisible();
  await page.getByLabel('Amount in ETB').fill('1,500');
  await page.getByRole('textbox', { name: 'Pieces of 200', exact: true }).fill('8');
  await expect(page.getByText('Change to give')).toBeVisible();
  await readable(page);
  const paidIn = await ask(page);
  await expect(page.getByText('Keep the cash and the slip in front of you.')).toBeVisible();
  await approve(paidIn);
  await expect(page.getByText('It is booked. Print the receipt now.')).toBeVisible();
  await page.getByRole('link', { name: 'Receipt', exact: true }).click();
  await expect(page.getByText('ETB 1,500.00').first()).toBeVisible();
  await expect(receipt(page)).toContainText('ETB 31,500.00');
  await readable(page);

  // A small withdrawal needs no second person, but a look at the ID.
  await page.goto('/branch/teller/withdrawal');
  await pick(page, 'Client or account', account.number, client.name);
  await page.getByLabel('Amount in ETB').fill('300');
  await page.getByRole('button', { name: 'Book the withdrawal' }).click();
  await expect(page.getByText('Compare the ID paper, the photo and the signature first.')).toBeVisible();
  await compared(page);
  await page.getByRole('button', { name: 'Book the withdrawal' }).click();
  await expect(page.getByText('It is booked. Pay ETB 300.00 now.')).toBeVisible();

  // Above it somebody checks. The request comes back once and is corrected.
  await page.goto('/branch/teller/withdrawal');
  await pick(page, 'Client or account', account.number, client.name);
  await page.getByLabel('Amount in ETB').fill('12,000');
  await expect(page.getByText('A second person must approve this before you pay.')).toBeVisible();
  await compared(page);
  await readable(page);
  const paidOut = await ask(page);
  await expect(page.getByText('Do not pay the cash yet.')).toBeVisible();
  await sendBack(paidOut, 'The signature is not clear');
  await expect(page.getByText('Reason: The signature is not clear')).toBeVisible();
  await page.getByRole('link', { name: 'Correct it' }).click();
  await page.getByRole('button', { name: 'Correct it' }).click();
  await expect(page).toHaveURL(/\/teller\/withdrawal$/);
  await expect(page.getByLabel('Amount in ETB')).toHaveValue('12000');
  await compared(page);
  await approve(await ask(page));
  await expect(page.getByText('Pay the cash now and print the receipt.')).toBeVisible();

  // The list of the day has only the small one. The teller cannot confirm it, somebody else does.
  await page.goto('/branch/teller/transactions');
  await expect(page.getByRole('table', { name: 'My transactions' }).locator('tbody tr')).toHaveCount(3);
  const list = async (who: Page) => { await who.goto('/branch/supervisor/small-withdrawals'); await pick(who, 'Office', office.name); };
  await list(page);
  await expect(page.getByRole('table', { name: 'Withdrawals that nobody checked' })).toContainText('ETB 300.00');
  await expect(page.getByText('One of these is your own, so somebody else reads the list.')).toBeVisible();
  const other = await (await browser.newContext({ storageState: second() })).newPage();
  await list(other);
  await other.getByRole('button', { name: 'I read this list' }).click();
  await expect(other.getByText('Read', { exact: true }).first()).toBeVisible();
  await readable(other);
  await other.context().close();
  await closeDrawer(page);
});

test('transfers, a new account, a cheque that comes back and a payment that is taken back', async ({ page }) => {
  test.setTimeout(120_000);
  const office = await ownBranch(page, 9);
  const name = `Second savings ${Date.now()}`;
  const [from, to, product] = [await addPerson(page, 'Sending', undefined, { office: office.id }), await addPerson(page, 'Getting', undefined, { office: office.id }), await addSavings(page, name)];
  const [mine, theirs] = [await addAccount(page, from.id, product, '9000'), await addAccount(page, to.id, product, '100')];
  await openDrawer(page, office, 50);

  // The name of the receiver is on the page before anything is sent.
  await page.goto('/branch/teller/transfer');
  await pick(page, 'Client or account', mine.number, from.name);
  await pick(page, 'To the account', theirs.number, to.name);
  await expect(page.getByRole('heading', { name: 'Who gets it' })).toBeVisible();
  await page.getByLabel('Amount in ETB').fill('700');
  await compared(page);
  await readable(page);
  await approve(await ask(page));
  await page.getByRole('link', { name: 'Receipt', exact: true }).click();
  await expect(receipt(page)).toContainText(to.name);

  // A new account with its first deposit.
  await page.goto('/branch/teller/new-savings');
  await pick(page, 'Client, company or group', from.mobile, from.name);
  await page.getByLabel('Product').selectOption({ label: name });
  await page.getByLabel('First deposit, in cash').fill('500');
  await readable(page);
  await approve(await ask(page));
  await page.getByRole('link', { name: 'Receipt', exact: true }).click();
  await expect(receipt(page)).toContainText('ETB 500.00');
  const number = (await receipt(page).innerText()).match(/\d{15}/)![0];

  // It was a mistake: a reason, a yes, and a new receipt that names the first one.
  await page.goto('/branch/teller/reversals');
  await page.getByRole('link', { name: `Take back ${number}` }).click();
  await page.getByRole('button', { name: 'Send for approval', exact: true }).click();
  await expect(page.getByLabel('Reason')).toHaveAttribute('aria-invalid', 'true');
  await page.getByLabel('Reason').fill('The wrong client');
  await readable(page);
  await approve(await ask(page));
  await expect(page.getByText('Pay the cash now and print the receipt.')).toBeVisible();
  await page.getByRole('link', { name: 'Paid, now the receipt' }).click();
  await expect(receipt(page)).toContainText(number);

  // A cheque: the money waits for the bank, and goes away again when it comes back.
  await page.goto('/branch/teller/deposit');
  await pick(page, 'Client or account', theirs.number, to.name);
  await page.getByRole('button', { name: 'Cheque', exact: true }).click();
  await page.getByLabel('Amount in ETB').fill('4000');
  const cheque = `${Date.now()}`;
  await page.getByLabel('Number of the cheque').fill(cheque);
  await page.getByRole('textbox', { name: /^Bank/ }).fill('Bank of Abyssinia');
  await approve(await ask(page));
  await page.goto('/branch/teller/returned-cheques');
  await page.getByRole('searchbox').fill(cheque);
  await page.getByRole('link', { name: cheque }).click();
  await page.getByLabel('Why it came back').fill('No money on it');
  await readable(page);
  await change(page);
  await page.reload();
  await expect(page.getByText('Came back', { exact: true })).toBeVisible();
  const { account } = await get<{ account: { balance: string; available: string } }>(page, `/accounts/${theirs.id}`);
  expect([account.balance, account.available]).toEqual(['800.00', '800.00']);
  await closeDrawer(page);
});

test('a loan is paid in cash, corrected once and taken back', async ({ page }) => {
  test.setTimeout(120_000);
  const office = await ownBranch(page, 12);
  const { loan, almaz } = await runs(page);
  const { loan: { number } } = await get<{ loan: { number: string } }>(page, `/loans/${loan}`);
  await openDrawer(page, office, 100);
  const choose = () => pick(page, 'Client or loan', number, almaz.name);
  const does = page.getByRole('region', { name: 'What this payment does' });

  // The page says what the payment does, before the cash is taken.
  await page.goto('/branch/teller');
  await page.locator('main').getByRole('link', { name: 'Loan payment' }).click();
  await choose();
  await expect(page.getByRole('heading', { name: almaz.name })).toBeVisible();
  await expect(page.getByText('You can take the payment here.')).toBeVisible();
  await page.getByLabel('Amount in ETB').fill('90,000');
  await expect(page.getByText('this payment can be at most', { exact: false })).toBeVisible();
  await page.getByLabel('Amount in ETB').fill('5,000');
  await expect(does).toContainText('payments left');
  await page.getByRole('textbox', { name: 'Pieces of 200', exact: true }).fill('25');
  await expect(page.getByText('This is the amount.')).toBeVisible();
  await readable(page);

  // It comes back once, with all that was typed.
  await page.getByLabel('Paid in by').fill('Her brother');
  await sendBack(await ask(page), 'The slip is missing');
  await page.getByRole('link', { name: 'Correct it' }).click();
  await page.getByRole('button', { name: 'Correct it' }).click();
  await expect(page).toHaveURL(/\/teller\/loan-payment$/);
  await expect(page.getByLabel('Amount in ETB')).toHaveValue('5000');
  await expect(page.getByLabel('Paid in by')).toHaveValue('Her brother');
  await approve(await ask(page));
  await expect(page.getByText('It is booked. Print the receipt now.')).toBeVisible();
  await page.getByRole('link', { name: 'Receipt', exact: true }).click();
  await expect(receipt(page)).toContainText(number);
  await expect(receipt(page)).toContainText('Principal left after it');
  await readable(page);

  // The end before its time is only looked at.
  await page.goto('/branch/teller/loan-payment');
  await choose();
  await page.getByLabel('What to pay').selectOption('close');
  await expect(does).toContainText('The loan is paid back');

  // The payment is taken back, and the client gets the cash.
  await page.goto('/branch/teller/reversals');
  await page.getByRole('link', { name: 'Take back' }).first().click();
  await page.getByLabel('Reason').fill('The wrong loan');
  await approve(await ask(page));
  await expect(page.getByText('Pay the cash now and print the receipt.')).toBeVisible();
  await page.goto('/branch/teller/transactions');
  await expect(page.getByRole('table', { name: 'My transactions' })).toContainText('Loan payment, taken back');
  await readable(page);
  await closeDrawer(page);
});

test('money is sent by name, paid to the person with the reference, and given back', async ({ page }) => {
  test.setTimeout(120_000);
  const office = await ownBranch(page, 10);
  const [client, product] = [await addPerson(page, 'Remitting', undefined, { office: office.id }), await plainSavings(page)];
  await addPapers(page, client.id);
  const account = await addAccount(page, client.id, product, '500');
  await openDrawer(page, office, 50);
  const seen = page.getByLabel(/^I compared/);
  const reading = page.getByRole('table', { name: 'Remittance', exact: true });
  const sending = async (amount: string, name: string) => {
    await page.goto('/branch/teller/remittance');
    await page.getByRole('link', { name: 'Send money' }).click();
    await pick(page, 'Client or account', account.number, client.name);
    await page.getByLabel('Name of the receiver').fill(name);
    await page.getByLabel('Amount in ETB').fill(amount);
    await seen.check();
  };

  // The page says what to collect, and one name is not enough.
  await sending('2,000', 'Lulit');
  await expect(page.getByText('ETB 2,020.00')).toBeVisible();
  await page.getByRole('button', { name: 'Send for approval', exact: true }).click();
  await expect(page.getByText('Write at least two names, as on the ID paper.')).toBeVisible();
  await page.getByLabel('Name of the receiver').fill('Lulit Abera Haile');
  await readable(page);
  await approve(await ask(page));
  await page.getByRole('link', { name: 'Receipt', exact: true }).click();
  await expect(reading).toContainText('Lulit Abera Haile');
  await readable(page);
  const reference = (await reading.innerText()).match(/\d{4} \d{4} \d{4}/)![0];

  // The teller who pays reads the name from the ID paper, because the page hides it.
  await page.goto('/branch/teller/remittance');
  const search = page.getByLabel('Reference number');
  await search.fill('1111 2222 3333');
  await page.getByRole('button', { name: 'Find it' }).click();
  await expect(page.getByText('There is no money with this reference.')).toBeVisible();
  await search.fill(reference);
  await page.getByRole('button', { name: 'Find it' }).click();
  await expect(page.getByText('L•••• A•••• H••••')).toBeVisible();
  await page.getByLabel('Name on the ID paper').fill('Lulit Bekele');
  await page.getByLabel('Number of the ID paper').fill('AA-4471');
  await seen.check();
  await page.getByRole('button', { name: 'Send for approval', exact: true }).click();
  await expect(page.getByText('does not fit what the sender said. Do not pay.')).toBeVisible();
  await page.getByLabel('Name on the ID paper').fill('Lulit Abera');
  await readable(page);
  await approve(await ask(page));
  await expect(page.getByText('Pay the cash now and print the receipt.')).toBeVisible();
  await page.getByRole('link', { name: 'Paid, now the receipt' }).click();
  await expect(page.getByRole('table', { name: 'How it ended' })).toContainText('Lulit Abera');
  await expect(reading).not.toContainText(reference);

  // Another one: the receiver is corrected, then the sender takes the money back with the fee.
  await sending('400', 'Yonas Tadese');
  await approve(await ask(page));
  await page.getByRole('link', { name: 'Receipt', exact: true }).click();
  await page.getByRole('button', { name: 'Correct the receiver' }).click();
  await page.getByLabel('Name of the receiver').fill('Yonas Tadesse');
  await page.getByLabel('Reason').fill('Written wrong');
  await readable(page);
  await change(page);
  await page.reload();
  await expect(reading).toContainText('Yonas Tadesse');
  await page.getByRole('button', { name: 'Give the money back' }).click();
  await page.getByLabel('Reason').fill('Nobody came');
  await seen.check();
  await readable(page);
  await change(page);
  await page.reload();
  await expect(page.getByText('Given back', { exact: true }).first()).toBeVisible();
  await expect(page.getByRole('table', { name: 'How it ended' })).toContainText('ETB 12.00');

  // Head office sees all of them, with the amounts and the fee.
  await page.goto('/office/back-office/remittances');
  await page.getByRole('button', { name: 'All', exact: true }).click();
  await expect(page.getByRole('table', { name: 'Remittances' })).toContainText('Yonas Tadesse');
  await readable(page);
  await page.getByRole('tab', { name: 'Amounts and fee' }).click();
  await page.getByRole('button', { name: 'Send for approval', exact: true }).click();
  await expect(page.getByLabel('Reason')).toHaveAttribute('aria-invalid', 'true');
  await readable(page);
  await closeDrawer(page);
});

test('a cashier is found by name, and the days are sent for approval', async ({ page }) => {
  await page.goto('/branch/supervisor/tellers');
  await expect(page.getByRole('table', { name: 'Drawers' })).toBeVisible();
  await page.getByRole('button', { name: 'New drawer' }).click();
  await page.getByLabel('Name').fill(`Head ${Date.now() % 100_000}`);
  await change(page);
  await page.goto('/branch/supervisor/cashiers');
  await page.getByRole('tab', { name: 'Assign a cashier' }).click();
  await page.getByRole('button', { name: 'Send for approval', exact: true }).click();
  await expect(page.getByRole('combobox', { name: 'Cashier' })).toHaveAttribute('aria-invalid', 'true');
  await page.getByRole('combobox', { name: 'Cashier' }).fill('phone');
  await page.getByRole('listbox', { name: 'Cashier' }).getByRole('option').first().click();
  await page.getByLabel(/^From/).fill('2027-01-01');
  await page.getByLabel(/^To/).fill('2027-01-31');
  await send(page);
});

test('compliance stops a payment, answers the alert and tells about large cash', async ({ page }) => {
  test.setTimeout(150_000);
  const office = await ownBranch(page, 11);
  const [client, product] = [await addPerson(page, 'Watched', undefined, { office: office.id }), await plainSavings(page)];
  await addPapers(page, client.id);
  const account = await addAccount(page, client.id, product);
  await openDrawer(page, office, 20);
  const pay = (path: string, data: object) => page.request.post(`/v1/counter/${path}`, { data: { account_id: account.id, ...data }, headers: { 'Request-Number': newRequestNumber(), Origin: site } });
  const booked = async (answer: Awaited<ReturnType<typeof pay>>) => {
    const body = await answer.json() as { request_id?: string };
    expect(answer.ok(), JSON.stringify(body)).toBe(true);
    if (body.request_id) await approve(body.request_id);
  };
  await booked(await pay('deposits', { amount: '45000', person: 'Her brother' }));
  const out = { amount: '40000', seen: true };
  const stopped = await pay('withdrawals', out);
  expect(await stopped.json()).toMatchObject({ code: 'payment_waits' });

  // Compliance lets it go. Only then does the money leave.
  await page.goto('/office/compliance/cases');
  await page.getByRole('tab', { name: 'Payments that wait' }).click();
  await readable(page);
  await page.getByRole('row').filter({ hasText: client.name }).getByRole('button', { name: /^Answer/ }).click();
  await page.getByRole('combobox', { name: /^Answer/ }).selectOption('Let it go');
  await page.getByLabel(/^Why/).fill('She called us and explained it');
  await readable(page);
  await change(page);
  await booked(await pay('withdrawals', out));

  // Seconds later the rule about money that comes and goes has found it.
  const alert = page.getByRole('row').filter({ hasText: client.name }).getByRole('link').first();
  await expect(async () => {
    await page.goto('/office/compliance/cases');
    await expect(alert).toBeVisible({ timeout: 2_000 });
  }).toPass({ timeout: 30_000 });
  await alert.click();
  // Alerts go around in the compliance office, so it may belong to somebody else.
  await expect(page.getByRole('heading', { name: /^Alert A-/ })).toBeVisible();
  const at = `/monitoring/alerts/${page.url().split('/').at(-1)}`;
  const [me, one] = [await get<{ id: string }>(page, '/me'), await get<{ alert: { version: number }; may_decide: boolean }>(page, at)];
  if (!one.may_decide) await put(page, `${at}/owner`, { version: one.alert.version, owner_id: me.id, note: 'I know her' }, 'POST');
  await page.reload();
  await expect(page.getByRole('table', { name: /ayments/ })).toContainText('45,000.00');
  await readable(page);
  await page.getByRole('combobox', { name: /^Decision/ }).selectOption({ index: 1 });
  await page.getByLabel(/^Why/).fill('She sold a cow');
  await change(page);

  await page.goto('/office/compliance/cases');
  await page.getByRole('tab', { name: 'Large cash' }).click();
  await readable(page);
  await page.getByRole('link', { name: client.name }).click();
  await expect(page.getByRole('table', { name: 'Cash of this day' })).toContainText('Her brother');
  await expect(page.getByText(/^Nobody wrote down/)).toBeVisible();
  await readable(page);
  await closeDrawer(page);
});

const noProblems = async (page: Page) => expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0);

const sheets = '/office/back-office/collection-sheets';

// The second administrator collects, and the first one is the teller.
test('a loan officer collects from a group, and the teller counts the cash', async ({ page, browser }, info) => {
  test.setTimeout(120_000);
  const { loan, almaz, account } = await runs(page);
  const [eden, sara] = [await addPerson(page, 'Eden'), await addPerson(page, 'Sara')];
  const office = { id: await branch(page) };
  const group = newRequestNumber();
  const name = `Selam ${almaz.name.split(' ')[1]}`;
  await put(page, `/groups/${group}`, { version: 0, kind: 'group', name, office_id: office.id, members: [almaz.id, eden.id, sara.id] });
  await openDrawer(page, office, 10);
  const { viewport, isMobile, hasTouch } = info.project.use;
  const officer = await browser.newContext({ storageState: second(), baseURL: 'http://127.0.0.1:3101', viewport, isMobile, hasTouch });
  const his = await officer.newPage();

  // On the day of the first payment that one is due. The empty sheet is printed before.
  await open(his, sheets);
  await readable(his);
  await his.getByRole('link', { name: 'New sheet' }).click();
  await pick(his, 'Group', name);
  const { next_on, next_amount, number } = (await get<{ loan: { next_on: string; next_amount: string; number: string } }>(page, `/loans/${loan}`)).loan;
  const shown = Number(next_amount).toLocaleString('en', { minimumFractionDigits: 2 });
  await his.getByLabel(/^Day/).fill(next_on);
  await expect(his.getByRole('table', { name: 'Empty sheet' })).toContainText(shown);
  await expect(his.getByRole('button', { name: 'Print' })).toBeVisible();
  await readable(his);

  // Today, with one who is absent and an amount that is too high at first.
  const { business_date } = await get<{ business_date: string }>(page, '/system');
  await his.getByLabel(/^Day/).fill(business_date);
  const forLoan = his.getByLabel(`Paid by ${almaz.name} for ${number}`);
  await forLoan.fill('90,000');
  await his.getByLabel(new RegExp(`^Paid by ${almaz.name} for (?!${number})`)).fill('150.50');
  await his.getByLabel(`How ${sara.name} came`).selectOption('Absent');
  const hand = his.getByRole('button', { name: 'Hand over to the teller' });
  await hand.click();
  await expect(his.getByText('This payment can be at most')).toBeVisible();
  await forLoan.fill('1,000');
  await expect(his.getByText('ETB 1,150.50').first()).toBeVisible();
  await readable(his);
  await hand.click();
  await expect(his.getByRole('heading', { level: 1, name })).toBeVisible();
  await expect(his.getByText('Bring the cash to a teller.')).toBeVisible();
  await expect(his.getByRole('table', { name: 'Payments' })).toContainText('Absent');
  await readable(his);

  // The teller finds less cash and gives the sheet back.
  await open(page, '/branch/teller/collection-sheets');
  await page.getByRole('link', { name }).click();
  const cash = page.getByLabel('Cash that you counted');
  await cash.fill('1,150');
  await expect(page.getByText('This is not what the sheet says')).toBeVisible();
  await readable(page);
  await page.getByRole('button', { name: 'Give the sheet back' }).click();
  await page.getByLabel('Reason').fill('50 cents are missing');
  await page.getByRole('button', { name: 'Give it back' }).click();
  await expect(page.getByText('Given back', { exact: true })).toBeVisible();

  // The officer corrects it.
  await his.reload();
  await expect(his.getByText('The teller gave this sheet back: 50 cents are missing')).toBeVisible();
  await his.getByRole('button', { name: 'Change', exact: true }).click();
  await expect(his.getByLabel(`How ${sara.name} came`)).toHaveValue('absent');
  await his.getByLabel(new RegExp(`^Paid by ${almaz.name} for (?!${number})`)).fill('150');
  await readable(his);
  await hand.click();
  await expect(his.getByText('Bring the cash to a teller.')).toBeVisible();

  // All of it is booked, and every amount leads to its receipt.
  await page.reload();
  await cash.fill('1,150');
  await page.getByRole('button', { name: 'Take the cash and book it' }).click();
  await expect(page.getByText('ETB 1,150.00 was counted')).toBeVisible();
  await readable(page);
  expect((await get<{ account: { balance: string } }>(page, `/accounts/${account.id}`)).account.balance).toBe('20250.00');
  await page.getByRole('table', { name: 'Payments' }).getByRole('link', { name: '1,000.00' }).click();
  await expect(page.getByText(/^Collection sheet of /)).toBeVisible();
  await open(his, `/office/back-office/groups/${group}`, 'Meetings');
  await expect(his.getByRole('table', { name: 'Meetings that took place' })).toContainText('1');
  await expect(his.getByRole('link', { name: 'Collection sheet' })).toHaveAttribute('href', new RegExp(group));

  // A sheet that was written by mistake.
  await his.getByRole('link', { name: 'Collection sheet' }).click();
  await his.getByLabel(`Paid by ${almaz.name} for ${number}`).fill('10');
  await hand.click();
  await his.getByRole('button', { name: 'Give up' }).click();
  await his.getByLabel('Reason').fill('Written twice');
  await his.getByRole('button', { name: 'Give it up' }).click();
  await expect(his.getByText('Given up', { exact: true })).toBeVisible();
  await officer.close();
  await closeDrawer(page);
});

test('a bill is shown before the money is taken, and is paid once', async ({ page }) => {
  test.setTimeout(120_000);
  const office = await ownBranch(page, 15);
  const client = await addPerson(page, 'Bill', undefined, { office: office.id });
  await addPapers(page, client.id);
  const account = await addAccount(page, client.id, await plainSavings(page), '9000');
  await openDrawer(page, office, 20);
  await page.goto('/branch/teller/bills');
  await page.getByRole('link', { name: 'Pay a bill' }).click();
  await pick(page, 'Client or account', account.number, client.name);
  await page.getByRole('button', { name: 'Look for the bill' }).click();
  await expect(page.getByText('Fill in this field.')).toBeVisible();
  await page.getByLabel(/^Biller/).selectOption({ label: 'Biller POWER' });
  const meter = `${Date.now() % 1_000_000_00}1`.padStart(9, '4');
  await page.getByLabel(/^Meter number/).fill('12');
  await page.getByRole('button', { name: 'Look for the bill' }).click();
  await expect(page.getByText('Biller POWER has no Meter number like this.')).toBeVisible();
  await page.getByLabel(/^Meter number/).fill(meter);
  await page.getByRole('button', { name: 'Look for the bill' }).click();
  await expect(page.getByText('This bill is late.')).toBeVisible();
  await expect(page.getByText('ETB 665.75').first()).toBeVisible();
  await readable(page);

  // Another amount needs a new total, and more than the bill is refused before any money moves.
  await page.getByLabel(/^Amount in ETB/).fill('661');
  await expect(page.getByRole('button', { name: 'Send for approval' })).toHaveCount(0);
  await page.getByRole('button', { name: 'Ask for the total' }).click();
  await expect(page.getByText(/^At most the whole bill can be paid, that is ETB 660\.00/)).toBeVisible();
  await page.getByLabel(/^Amount in ETB/).fill('660');
  await page.getByRole('button', { name: 'Ask for the total' }).click();
  await page.getByLabel(/^The client said yes/).check();
  await page.getByRole('button', { name: 'Send for approval', exact: true }).click();
  const link = page.getByRole('link', { name: 'Look at it or take it back' });
  await approve((await link.getAttribute('href'))!.split('/').at(-1)!);
  await page.getByRole('link', { name: 'Receipt', exact: true }).click();
  await expect(page.getByText('1111 2222 3333 4444')).toBeVisible();
  await expect(page.getByText('November 2026')).toBeVisible();
  await readable(page);
  expect((await get<{ account: { balance: string } }>(page, `/accounts/${account.id}`)).account.balance).toBe('8334.25');

  await page.goto('/branch/teller/bills/pay');
  await pick(page, 'Client or account', account.number, client.name);
  await page.getByLabel(/^Biller/).selectOption({ label: 'Biller POWER' });
  await page.getByLabel(/^Meter number/).fill(meter);
  await page.getByRole('button', { name: 'Look for the bill' }).click();
  await expect(page.getByText('This bill is paid already.')).toBeVisible();

  // A biller with a form: nothing is asked before the form is complete.
  const { items: forms } = await get<{ items: { id: string; name: string }[] }>(page, '/menu-forms');
  await page.goto(`/branch/teller/bills/form/${forms.find((x) => x.name === 'School fee')!.id}`);
  await pick(page, 'Client or account', account.number, client.name);
  await page.getByLabel(/^Student number/).fill('123');
  await page.getByRole('button', { name: 'Look for the bill' }).click();
  await expect(page.getByText('Student number has exactly 8 signs.')).toBeVisible();
  await page.getByLabel(/^Student number/).fill(`${Date.now() % 10_000_000}`.padStart(7, '3') + '1');
  await page.getByRole('button', { name: 'Look for the bill' }).click();
  await expect(page.getByText('Fill in this field.')).toBeVisible();
  await page.getByLabel(/^School year/).selectOption('Second year');
  await page.getByRole('button', { name: 'Look for the bill' }).click();
  await expect(page.getByText(/^Pay ETB 640\.00 for student \d{8}, Second year\?$/)).toBeVisible();
  await readable(page);
  await page.getByLabel(/^The client said yes/).check();
  await page.getByRole('button', { name: 'Send for approval', exact: true }).click();
  await expect(link).toBeVisible();
  await approve((await link.getAttribute('href'))!.split('/').at(-1)!);
  await page.getByRole('link', { name: 'Receipt', exact: true }).click();
  await expect(page.getByRole('table', { name: 'Payment' })).toContainText('School year');

  await page.goto('/office/accounting/billers');
  const row = page.getByRole('table', { name: 'Billers' }).getByRole('row').filter({ hasText: 'Biller POWER' });
  await expect(row).toContainText('Asked live');
  await row.getByRole('link').click();
  await expect(page.getByText(/^We keep ETB/)).toBeVisible();
});

test('somebody without an account pays a bill in cash, and fetches the cash when it was not paid', async ({ page }) => {
  test.setTimeout(120_000);
  const office = await ownBranch(page, 17);
  await openDrawer(page, office, 20);
  await page.goto('/branch/teller/bills');
  await page.getByRole('link', { name: 'Pay in cash' }).click();
  await page.getByLabel(/^Biller/).selectOption({ label: 'Biller POWER' });
  await page.getByLabel(/^Meter number/).fill(`${Date.now() % 1_000_000_00}7`.padStart(9, '5'));
  await page.getByRole('button', { name: 'Look for the bill' }).click();
  await expect(page.getByText('Cash to take')).toBeVisible();
  await expect(page.getByText('ETB 665.75').first()).toBeVisible();
  await page.getByLabel(/^The payer said yes/).check();
  await page.getByRole('button', { name: 'Send for approval', exact: true }).click();
  await expect(page.getByText('Fill in this field.')).toBeVisible();
  await page.getByLabel(/^Name of the payer/).fill('Lulit Abera');
  await page.getByLabel(/^Mobile phone of the payer/).fill('0911223344');
  await readable(page);
  await page.getByRole('button', { name: 'Send for approval', exact: true }).click();
  const link = page.getByRole('link', { name: 'Look at it or take it back' });
  await approve((await link.getAttribute('href'))!.split('/').at(-1)!);
  await page.getByRole('link', { name: 'Receipt', exact: true }).click();
  await expect(page.getByText(/The payer can fetch the cash with the fee/)).toBeVisible();
  const table = page.getByRole('table', { name: 'Payment' });
  await expect(table).toContainText('Lulit Abera');
  const receipt = (await table.getByRole('row').filter({ hasText: /^Receipt/ }).getByRole('cell').last().textContent())!;
  await readable(page);

  await page.goto('/branch/teller/bills/give-back');
  const number = page.getByLabel(/^Number of the receipt/);
  await number.fill('000');
  await page.getByRole('button', { name: 'Look for it' }).click();
  await expect(page.getByText('No payment in cash has this receipt.')).toBeVisible();
  await number.fill(receipt);
  await page.getByRole('button', { name: 'Look for it' }).click();
  await page.getByLabel(/^I have the receipt/).check();
  await readable(page);
  await change(page);
  await page.getByRole('button', { name: 'Look again' }).click();
  await expect(page.getByText(/^It is booked\. The receipt is/)).toBeVisible();
  await readable(page);
  await page.getByRole('button', { name: 'Look for it' }).click();
  await expect(page.getByText('This cash was given back already.')).toBeVisible();
  await expect(page.getByText(/ETB 665\.75, .*receipt/)).toBeVisible();
  await readable(page);
  await closeDrawer(page);
});

// Here and not in a file of its own, because a teller has one drawer and the tests of a file take turns.
test('money goes to another bank, comes back, and waits on hold when the bank is silent', async ({ page }) => {
  test.setTimeout(120_000);
  const office = await ownBranch(page, 14);
  const client = await addPerson(page, 'Paying', undefined, { office: office.id });
  await addPapers(page, client.id);
  const account = await addAccount(page, client.id, await plainSavings(page), '9000');
  await openDrawer(page, office, 20);
  const fill = async (number: string, amount: string) => {
    await page.goto('/branch/teller/other-bank/send');
    await pick(page, 'Client or account', account.number, client.name);
    await page.getByLabel(/^Bank or wallet/).selectOption({ label: 'Sample Bank' });
    await page.getByLabel(/^Account or phone there/).fill(number);
    await page.getByLabel(/^Amount in ETB/).fill(amount);
    await page.getByRole('button', { name: 'Ask for the name and the fee' }).click();
  };
  const pay = async (number: string, amount: string) => {
    await fill(number, amount);
    await expect(page.getByText('Dawit Bekele')).toBeVisible();
    await page.getByLabel(/^The client said yes/).check();
    await page.getByRole('button', { name: 'Send for approval', exact: true }).click();
    const link = page.getByRole('link', { name: 'Look at it or take it back' });
    await approve((await link.getAttribute('href'))!.split('/').at(-1)!);
    await page.getByRole('link', { name: 'Receipt', exact: true }).click();
  };
  const balance = async () => (await get<{ account: { balance: string } }>(page, `/accounts/${account.id}`)).account.balance;

  await fill('100012345675', '700');
  await expect(page.getByText(/^No account there has this number/)).toBeVisible();
  await expect(page.getByRole('button', { name: 'Send for approval' })).toHaveCount(0);

  // The name and the total come first. Another amount needs a new question.
  await fill('100012345671', '600');
  await expect(page.getByRole('heading', { name: 'Read this to the client' })).toBeVisible();
  await page.getByLabel(/^Amount in ETB/).fill('700');
  await expect(page.getByText('Dawit Bekele')).toHaveCount(0);
  await page.getByRole('button', { name: 'Ask for the name and the fee' }).click();
  await expect(page.getByText('ETB 705.45').first()).toBeVisible();
  await readable(page);
  await page.getByRole('button', { name: 'Send for approval', exact: true }).click();
  await expect(page.getByText(/^Compare the ID paper/)).toBeVisible();

  await pay('100012345671', '700');
  await expect(page.getByText('Paid', { exact: true })).toBeVisible();
  await readable(page);
  expect(await balance()).toBe('8294.55');

  // The partner gives a part back, and the accountant writes it down.
  await page.goto(page.url().replace('/branch/teller/other-bank/', '/office/accounting/partner-payments/'));
  await page.getByRole('button', { name: 'Write down money that came back' }).click();
  await expect(page.getByLabel(/^Amount in ETB/)).toHaveValue('700.00');
  await page.getByLabel(/^Amount in ETB/).fill('200');
  await page.getByLabel(/^Reference of the partner/).fill(`BACK-${Date.now()}`);
  await page.getByLabel(/^Why it came back/).fill('Letter of the help desk');
  await readable(page);
  await change(page);
  await page.reload();
  await expect(page.getByRole('table', { name: 'Given back by the partner' })).toContainText('200.00');
  expect(await balance()).toBe('8494.55');

  await pay('100012345677', '700');
  await expect(page.getByText('Came back', { exact: true })).toBeVisible();
  await expect(page.getByText(/The money is back in the account\.$/).first()).toBeVisible();
  expect(await balance()).toBe('8494.55');

  // No answer: the money stays away until somebody knows what happened.
  await pay('100012345679', '700');
  await expect(page.getByText('No answer yet, on hold')).toBeVisible();
  expect(await balance()).toBe('7789.10');
  await page.getByRole('button', { name: 'Write down what the partner said' }).click();
  await page.getByLabel(/^What became of it/).selectOption('failed');
  await page.getByLabel(/^Who said it/).fill('Letter of the help desk');
  await readable(page);
  await change(page);
  await page.reload();
  await expect(page.getByText('Came back', { exact: true })).toBeVisible();
  expect(await balance()).toBe('8494.55');

  await page.goto('/branch/teller/other-bank');
  await expect(page.getByRole('table', { name: 'Payments to other banks' })).toContainText('Sample Bank');
  await closeDrawer(page);
});

test('money goes to an alias and to an extra number, and nobody learns the account', async ({ page }) => {
  test.slow();
  const office = await ownBranch(page, 16);
  const sender = await addPerson(page, 'Sending', undefined, { office: office.id });
  await addPapers(page, sender.id);
  const from = await addAccount(page, sender.id, await plainSavings(page), '9000');
  const friend = await addPerson(page, 'Abebech', undefined, { office: office.id });
  const to = await addAccount(page, friend.id, await plainSavings(page), '100');
  const short = `${newFamily().toLowerCase()}a`;
  await put(page, `/aliases/${newRequestNumber()}`, { version: 0, client_id: friend.id, kind: 'name', value: short, accounts: [to.id], wide: false });
  const school = await addCompany(page, 'School', office.id);
  const fees = await addAccount(page, school.id, await plainSavings(page), '100');
  await put(page, `/accounts/${fees.id}/extra-numbers`, { payers: [{ payer: 'S-7', name: 'Hanna Ayele' }] }, 'POST');
  const { items } = await get<{ items: { number: string }[] }>(page, `/accounts/${fees.id}/extra-numbers`);
  const number = items[0]!.number;
  await openDrawer(page, office, 20);
  const agreed = async () => {
    await page.getByRole('button', { name: 'Send for approval', exact: true }).click();
    await approve((await page.getByRole('link', { name: 'Look at it or take it back' }).getAttribute('href'))!.split('/').at(-1)!);
    await page.getByRole('link', { name: 'Receipt', exact: true }).click();
  };
  const balance = async (id: string) => (await get<{ account: { balance: string } }>(page, `/accounts/${id}`)).account.balance;
  const receipt = page.getByRole('table', { name: /^(Receipt|Payment)$/ });

  await page.goto('/branch/teller/transfer');
  await pick(page, 'Client or account', from.number, sender.name);
  await page.getByRole('button', { name: 'To an alias' }).click();
  await page.getByRole('textbox', { name: /^Alias/ }).fill(`${short}5`);
  await page.getByRole('button', { name: 'Find who gets it' }).click();
  await expect(page.getByRole('textbox', { name: /^Alias/ })).toHaveAttribute('aria-invalid', 'true');
  await page.getByRole('textbox', { name: /^Alias/ }).fill(short);
  await page.getByRole('button', { name: 'Find who gets it' }).click();
  await expect(page.getByText(/^Abebech .•+$/)).toBeVisible();
  await expect(page.getByText(to.number)).toHaveCount(0);
  await readable(page);
  await page.getByLabel(/^Amount in ETB/).fill('250');
  await page.getByLabel(/^I compared/).check();
  await agreed();
  await expect(receipt).toContainText(short);
  await expect(receipt).not.toContainText(to.number);
  expect(await balance(to.id)).toBe('350.00');

  await page.goto('/branch/teller/deposit');
  await page.getByRole('button', { name: 'To an alias or extra number' }).click();
  await page.getByRole('textbox', { name: /^Alias or extra number/ }).fill(number);
  await page.getByRole('button', { name: 'Find who gets it' }).click();
  await expect(page.getByText('S-7, Hanna Ayele')).toBeVisible();
  await page.getByLabel(/^Amount in ETB/).fill('400');
  await page.getByRole('button', { name: 'Send for approval', exact: true }).click();
  await expect(page.getByLabel(/^Paid in by/)).toHaveAttribute('aria-invalid', 'true');
  await page.getByLabel(/^Paid in by/).fill('Dawit Ayele');
  await readable(page);
  await agreed();
  await expect(receipt).toContainText(number);
  await expect(receipt).not.toContainText(fees.number);
  await readable(page);
  expect(await balance(fees.id)).toBe('500.00');

  // Nobody here has this one, but the national list knows it at another bank.
  await page.goto('/branch/teller/other-bank/send');
  await pick(page, 'Client or account', from.number, sender.name);
  await page.getByRole('button', { name: 'To an alias' }).click();
  await page.getByRole('textbox', { name: /^Alias/ }).fill(newFamily().toLowerCase());
  await page.getByRole('button', { name: 'Find who gets it' }).click();
  await page.getByLabel(/^Amount in ETB/).fill('700');
  await page.getByRole('button', { name: 'Ask for the fee' }).click();
  await expect(page.getByText('ETB 705.45').first()).toBeVisible();
  await expect(page.getByText(/^Dawit B•+$/)).toBeVisible();
  await readable(page);
  await page.getByLabel(/^The client said yes/).check();
  await agreed();
  await expect(page.getByText('Paid', { exact: true })).toBeVisible();
  await expect(receipt).toContainText('Alias');
  await closeDrawer(page);
});
