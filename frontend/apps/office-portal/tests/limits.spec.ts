import { addAccount, addSavings, get } from '../../../tests/accounts';
import { addPerson, open, pick, picture } from '../../../tests/clients';
import { helpNumber, ownBranch } from '../../../tests/limits';
import { approve, change, send, sendBack, sent } from '../../../tests/people';
import { expect, phone, readable, readableTabs, test } from '../../../tests/quiet';

const home = '/office/administration/office-limits';
/** A day and time from now, as a field takes it. */
const later = (days: number) => new Date(Date.now() + days * 86_400_000).toISOString().slice(0, 16);
const today = async (page: Parameters<typeof get>[0]) => (await get<{ business_date: string }>(page, '/system')).business_date;
const inDays = (from: string, days: number) => new Date(Date.parse(from) + days * 86_400_000).toISOString().slice(0, 10);

test('a limit of a branch stops a withdrawal, and is ended', async ({ page }) => {
  test.setTimeout(90_000);
  const office = await ownBranch(page, 1);
  const client = await addPerson(page, 'Limited', undefined, { office: office.id });
  const account = await addAccount(page, client.id, await addSavings(page, `Savings under a limit ${Date.now()}`), '5000');
  await page.goto(home);
  await page.getByRole('link', { name: 'New limit' }).click();
  await pick(page, 'Offices', office.name);
  await page.getByLabel('Kind').selectOption({ label: 'Clients of the branch' });
  await page.getByLabel('One payment').fill('1,000');
  await page.getByLabel('One client, one day').fill('1,500');
  await page.getByLabel(/^Transfers to others/).check();
  await page.getByLabel('Look at it again on').fill(inDays(await today(page), 60));
  await page.getByRole('button', { name: 'What would it have stopped?' }).click();
  await expect(page.getByLabel('What it would have stopped')).toContainText('Payments above it');
  await readable(page);
  await change(page);

  await page.goto(home);
  await pick(page, 'Office', office.name);
  await expect(page.getByRole('table', { name: 'Limits of offices' })).toContainText('1,500.00');

  // The form says at once what is possible, and the core refuses more.
  await open(page, `/office/back-office/savings/${account.id}`, 'Actions');
  await page.getByRole('button', { name: 'Withdraw', exact: true }).click();
  await page.getByLabel('Amount in ETB').fill('1,200');
  await expect(page.getByText(/1,200 is too much\. Up to ETB 1,000\.00 is possible now/)).toBeVisible();
  await page.getByLabel('How the money goes').selectOption({ label: 'Bank transfer' });
  await page.getByRole('button', { name: 'Send for approval' }).click();
  await expect(page.getByText(/is above a limit\. .*1000\.00 is possible now/)).toBeVisible();
  await page.getByLabel('Amount in ETB').fill('900');
  await change(page);

  await open(page, `/office/back-office/clients/${client.id}`, 'Limits');
  await page.getByRole('button', { name: 'Transfer to somebody else' }).click();
  await expect(page.getByText(/Up to ETB 600\.00 is possible now/)).toBeVisible();

  await page.goto(home);
  await pick(page, 'Office', office.name);
  await page.getByRole('link', { name: office.name }).click();
  await expect(page.getByRole('table', { name: 'Stopped payments' })).toContainText('1,200.00');
  await page.getByRole('button', { name: 'End it now' }).click();
  await page.getByLabel('Reason').fill('There is enough money again');
  await change(page);
  await page.reload();
  await expect(page.locator('.page-head').getByText('Ended')).toBeVisible();
});

test('a client with a permit gets a special limit, and head office stops it', async ({ page }) => {
  const client = await addPerson(page, 'Exporting');
  const day = await today(page);
  await open(page, `/office/back-office/clients/${client.id}`, 'Actions');
  await page.getByRole('button', { name: 'Ask for a special limit' }).click();
  const number = `NBE-${Date.now()}`;
  await page.getByLabel('Number of the permit').fill(number);
  await page.getByLabel('Permit from').fill(inDays(day, -3));
  await page.getByLabel('Last day of the permit').fill(inDays(day, 90));
  await page.getByLabel(/^One day/).fill('500,000');
  await page.getByLabel(/^One month/).fill('3,000,000');
  await page.getByLabel(/^The scanned permit/).setInputFiles(await picture(page, 'permit.png'));
  await expect(page.getByRole('button', { name: 'permit.png', exact: true })).toBeVisible();
  await change(page);

  await open(page, `/office/back-office/clients/${client.id}`, 'Limits');
  await expect(page.getByText(`with the permit ${number}`)).toBeVisible();
  await page.goto(home);
  await page.getByRole('tab', { name: 'Special limits' }).click();
  const found = page.waitForResponse(/special-limits\?.*search=/);
  await page.getByLabel('Client or number').fill(client.name);
  await found;
  await page.getByRole('button', { name: `Show the special limit of ${client.name}, ${number}` }).click();
  await page.getByRole('button', { name: 'permit.png', exact: true }).click();
  await expect(page.getByRole('dialog').getByRole('img')).toBeVisible();
  await page.keyboard.press('Escape');
  await page.getByRole('button', { name: `Stop the special limit of ${client.name}, ${number}` }).click();
  await page.getByLabel('Reason').fill('The permit was taken back');
  await page.getByRole('button', { name: 'Stop it now' }).click();
  await expect(page.getByText('No client has a special limit here.')).toBeVisible();
});

test('one payment above the limits is allowed once', async ({ page }) => {
  const client = await addPerson(page, 'Urgent');
  await page.goto(home);
  await page.getByRole('tab', { name: 'Exceptions' }).click();
  await page.getByRole('button', { name: 'Ask for an exception' }).click();
  await pick(page, /^Client/, client.name);
  await page.getByLabel('Amount in ETB').fill('70,000');
  await page.getByRole('textbox', { name: 'On', exact: true }).fill(await today(page));
  await change(page);
  await page.getByRole('button', { name: 'Close' }).click();
  await page.getByLabel('Client or number').fill(client.name);
  await expect(page.getByRole('table', { name: 'Exceptions' })).toContainText('Not used yet');
});

test('an amount is tried, and the National Bank sets new amounts', async ({ page }) => {
  const office = await ownBranch(page, 2);
  await page.goto(home);
  await page.getByRole('tab', { name: 'Try an amount' }).click();
  await pick(page, 'Home branch of the client', office.name);
  await page.getByLabel('Level of the client').selectOption({ index: 1 });
  await page.getByLabel(/^Amount/).fill('9,000,000');
  await page.getByRole('button', { name: 'Try', exact: true }).click();
  await expect(page.getByText(/9,000,000 is too much/)).toBeVisible();
  await expect(page.getByRole('table', { name: 'Limits that count' })).toBeVisible();

  await page.getByRole('tab', { name: 'National Bank' }).click();
  await page.getByRole('button', { name: 'Enter new amounts' }).click();
  await page.getByLabel(/^Person, one day/).fill('200,000');
  await page.getByLabel(/^Person, one month/).fill('1,000,000');
  await page.getByLabel(/^Company, one day/).fill('300,000');
  await page.getByLabel(/^Company, one month/).fill('2,500,000');
  await page.getByRole('textbox', { name: 'Directive' }).fill('FIS/03/2020');
  // Far away, so that it stops no other test.
  await page.getByLabel('Works from').fill(inDays(await today(page), (phone() ? 400 : 500) + (Math.floor(Date.now() / 1000) % 90)));
  await change(page);
  await page.reload();
  await page.getByRole('tab', { name: 'National Bank' }).click();
  await expect(page.getByRole('table', { name: 'Limits of the National Bank' })).toContainText('2,500,000.00');
});

test('the clients of a branch are blocked, one is left out, and the block ends', async ({ page }) => {
  test.setTimeout(90_000);
  await helpNumber(page);
  const office = await ownBranch(page, 3);
  const [client, left] = [await addPerson(page, 'Blocked', undefined, { office: office.id }), await addPerson(page, 'Hospital', undefined, { office: office.id })];
  const at = '/office/administration/client-blocks';
  await page.goto(at);
  await page.getByRole('link', { name: 'New block' }).click();
  await pick(page, 'Offices', office.name);
  await pick(page, 'Leave out by name', left.name);
  await page.getByLabel(`Why ${left.name} is left out`).fill('Buys medicine');
  await page.getByRole('button', { name: 'Next: What is stopped' }).click();
  await page.getByLabel('Block', { exact: false }).selectOption({ label: 'No money out' });
  await expect(page.getByRole('table', { name: 'What the client can do' })).toContainText('Repay a loan');
  await page.getByRole('button', { name: 'Next: Reason and time' }).click();
  await page.getByRole('textbox', { name: 'Ends' }).fill(later(40));
  await page.getByRole('button', { name: 'Next: Check' }).click();
  await expect(page.getByText(/at most 14 days/i).first()).toBeVisible();
  await page.getByRole('textbox', { name: 'Ends' }).fill(later(3));
  await page.getByRole('button', { name: 'Next: Check' }).click();
  await expect(page.getByText('1 left out')).toBeVisible();
  await readable(page);
  await page.getByRole('button', { name: 'Change the texts' }).click();
  const text = page.getByLabel('Text, English');
  await text.fill('No money until [until].');
  await page.getByRole('button', { name: 'Use these texts' }).click();
  await expect(page.getByText(/write \[phone\]/i).first()).toBeVisible();
  await text.fill('We cannot pay out until [until]. Call [phone].');
  await page.getByRole('button', { name: 'Use these texts' }).click();
  await expect(page.getByText(/^We cannot pay out until .* Call the help number\.$/)).toBeVisible();
  await change(page);

  await open(page, `/office/back-office/clients/${client.id}`, 'Limits');
  await expect(page.getByText(/^We cannot pay out until .*\+251111000000\.$/)).toBeVisible();
  await open(page, `/office/back-office/clients/${left.id}`, 'Limits');
  await expect(page.getByRole('table', { name: 'Limits that count' })).toBeVisible();
  await expect(page.getByText(/^We cannot pay out/)).toHaveCount(0);

  await page.goto(at);
  await pick(page, 'Office', office.name);
  await page.getByRole('link', { name: office.name }).click();
  await expect(page.getByRole('table', { name: 'Left out by name' })).toContainText('Buys medicine');
  await page.getByRole('tab', { name: 'Channels' }).click();
  await expect(page.getByRole('table', { name: 'Channels' })).toContainText('Do not run');
  await page.getByRole('tab', { name: 'Change' }).click();
  await page.getByRole('button', { name: 'End it now' }).first().click();
  await page.getByLabel('Reason').fill('The road is safe again');
  await change(page);
  await page.reload();
  await expect(page.locator('.page-head').getByText('Ended')).toBeVisible();
});

test('one person starts an urgent block, and a second one confirms it', async ({ page }) => {
  await helpNumber(page);
  const office = await ownBranch(page, 4);
  await page.goto('/office/administration/client-blocks/new');
  await pick(page, 'Offices', office.name);
  await page.getByRole('button', { name: 'Reason and time' }).first().click();
  await page.getByLabel(/^Urgent: start it now/).check();
  await page.getByRole('textbox', { name: 'Ends' }).fill(later(2));
  await page.getByRole('button', { name: 'Next: Check' }).click();
  await page.getByRole('button', { name: 'Start the block now' }).click();
  await expect(page.getByText(/^One person started this block/)).toBeVisible();
  const { items } = await get<{ items: { id: string; action: string; name: string }[] }>(page, '/requests?list=mine&limit=20');
  await approve(items.find((r) => r.action === 'limits.block.start' && r.name.includes(office.name))!.id);
  await page.reload();
  await expect(page.locator('.page-head').getByText('Active')).toBeVisible();
  await readableTabs(page);
  await expect(page.getByText(/^One person started this block/)).toHaveCount(0);
  await page.getByRole('tab', { name: 'Change' }).click();
  await page.getByRole('button', { name: 'End it now' }).first().click();
  await page.getByLabel('Reason').fill('It was a false alarm');
  await page.getByRole('button', { name: 'Send for approval' }).click();
  await approve(await sent(page));
});

test('what was sent back is corrected where it was made', async ({ page }) => {
  await helpNumber(page);
  const office = await ownBranch(page, 5);
  const back = async (id: string) => {
    await sendBack(id, 'Please look at the amounts again');
    await page.goto(`/office/administration/to-check/${id}`);
    await page.getByRole('button', { name: 'Correct it' }).click();
  };
  await page.goto(`${home}/new`);
  await pick(page, 'Offices', office.name);
  await page.getByLabel('One payment').fill('30,000');
  await page.getByRole('button', { name: 'Temporary' }).click();
  await page.getByRole('textbox', { name: 'Ends' }).fill(later(5));
  await page.getByLabel('All channels, also new ones').uncheck();
  await back(await send(page));
  await expect(page.getByLabel('Offices: chosen')).toContainText(office.name);
  await expect(page.getByLabel('One payment')).toHaveValue('30000');
  await expect(page.getByRole('textbox', { name: 'Ends' })).toHaveValue(/T/);
  await expect(page.getByLabel('Branch staff')).toBeChecked();
  await page.getByLabel('One payment').fill('20,000');
  await change(page);

  const left = await addPerson(page, 'Spared', undefined, { office: office.id });
  await page.goto('/office/administration/client-blocks/new');
  await pick(page, 'Offices', office.name);
  await pick(page, 'Leave out by name', left.name);
  await page.getByLabel(`Why ${left.name} is left out`).fill('Sells water');
  await page.getByRole('button', { name: 'Reason and time' }).first().click();
  await page.getByRole('textbox', { name: 'Ends' }).fill(later(2));
  await page.getByRole('button', { name: 'Next: Check' }).click();
  await back(await send(page));
  await expect(page.getByLabel(`Why ${left.name} is left out`)).toHaveValue('Sells water');
  await page.getByRole('button', { name: 'Check', exact: false }).last().click();
  await change(page);
});
