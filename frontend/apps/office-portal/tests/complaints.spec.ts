import type { Page } from '@playwright/test';
import { addAccount, addSavings, get, inLedger } from '../../../tests/accounts';
import { addPerson, open, picture, pick } from '../../../tests/clients';
import { approve, change, put, send, sendBack } from '../../../tests/people';
import { expect, readable, readableTabs, test } from '../../../tests/quiet';

const home = '/office/back-office/complaints';

/** The account that pays money back. The same test on the other screen can be the one that chooses it. */
async function costs(page: Page) {
  const now = async () => (await get<{ items: { activity: string; account?: object; version: number }[] }>(page, '/ledger/activities')).items.find((a) => a.activity === 'money_back')!;
  const { account, version } = await now();
  if (!account) await put(page, '/ledger/activities/money_back', { version, account_id: await inLedger(page, '53100') }).catch(async (why: unknown) => { if (!(await now()).account) throw why; });
}

/** Writes down a complaint of a client and gives its number. */
async function complain(page: Page, client: { id: string; name: string }, about: string, said: string) {
  await open(page, `${home}/new?client=${client.id}`);
  await expect(page.getByRole('combobox', { name: 'Client', exact: true })).toHaveValue(client.name);
  await page.getByLabel('About').selectOption(about);
  await page.getByLabel(/^What happened/).fill(said);
  await page.getByRole('button', { name: 'Write it down' }).click();
  const written = page.getByRole('heading', { name: /^Complaint C-\d+/ });
  await expect(written).toBeVisible();
  return (await written.innerText()).replace('Complaint ', '');
}

test('a client complains, gets money back and an answer', async ({ page }) => {
  await costs(page);
  const client = await addPerson(page, 'Rahel');
  const account = await addAccount(page, client.id, await addSavings(page, `Complaint savings ${Date.now()}`), '500');
  await open(page, home);
  await readableTabs(page);
  await page.getByRole('link', { name: 'New complaint' }).click();
  await page.getByRole('button', { name: 'Write it down' }).click();
  await expect(page.getByText('Choose the client first')).toBeAttached();
  await expect(page.getByRole('combobox', { name: 'Client', exact: true })).toHaveAttribute('aria-invalid', 'true');
  await pick(page, /^Client$/, client.name);
  await page.getByLabel('Came by').selectOption('Phone');
  await page.getByLabel('About').selectOption('A fee');
  await page.getByLabel(/^What happened/).fill('A fee of 20 was taken twice on Monday.');
  await page.getByLabel('Papers').setInputFiles(await picture(page, 'letter.png'));
  await expect(page.getByText('letter.png')).toBeVisible();
  await readable(page);
  await page.getByRole('button', { name: 'Write it down' }).click();
  await expect(page.getByText(new RegExp(`Tell ${client.name} the number C-\\d+`))).toBeVisible();
  await readable(page);
  await page.getByRole('link', { name: 'Open it' }).click();

  await expect(page.getByText('A fee of 20 was taken twice on Monday.')).toBeVisible();
  await expect(page.getByText('letter.png')).toBeVisible();
  await readable(page);
  await page.getByLabel('Result').selectOption('Client is right');
  await page.getByLabel('Answer to the client').fill('You are right. We give the 20 back.');
  await page.getByLabel('Money back').fill('20');
  await expect(page.getByLabel('To the account')).toContainText('Complaint savings');
  const first = await send(page);
  await sendBack(first, 'Say sorry first');
  await open(page, `/office/administration/to-check/${first}`);
  await page.getByRole('button', { name: 'Correct it' }).click();
  await expect(page.getByLabel('Money back')).toHaveValue('20');
  await page.getByLabel('Answer to the client').fill('We are sorry. You are right. We give the 20 back.');
  await change(page);

  await page.reload();
  await expect(page.getByText('ETB 20.00')).toBeVisible();
  await expect(page.getByRole('table', { name: 'History' })).toContainText('Answered');
  await readable(page);
  await open(page, `/office/back-office/savings/${account.id}`);
  await expect(page.getByText('520.00').first()).toBeVisible();
});

test('a complaint is passed on, and the list finds it', async ({ page }) => {
  const client = await addPerson(page, 'Saba');
  const number = await complain(page, client, 'Something else', 'Nobody opened the door at two.');
  await page.getByRole('link', { name: 'Open it' }).click();
  await page.getByRole('tab', { name: 'Pass on' }).click();
  await readable(page);
  await page.getByLabel('Give it to').selectOption({ index: 1 });
  await page.getByLabel(/^Why/).fill('Please ask the guard');
  await change(page);
  await open(page, home);
  await page.getByLabel('Number or client').fill(number);
  await expect(page.getByRole('row').filter({ hasText: client.name })).toHaveCount(1);
  await page.getByRole('link', { name: number, exact: true }).click();
  await page.getByRole('tab', { name: 'History' }).click();
  await expect(page.getByRole('table', { name: 'History' })).toContainText('Please ask the guard');
});

test('the days to answer are changed with a second person', async ({ page }) => {
  await open(page, home, 'Days to answer');
  const days = page.getByLabel('Working days');
  await days.fill('0');
  await page.getByRole('button', { name: 'Send for approval' }).click();
  await expect(days).toHaveAttribute('aria-invalid', 'true');
  await days.fill('10');
  await page.getByLabel('Note for the second person').fill('As the rule says');
  await approve(await send(page));
});
