import { newRequestNumber } from '@binas/api-client';
import type { Page } from '@playwright/test';
import { addPerson, branch } from '../../../tests/clients';
import { approve, put, send, sendBack } from '../../../tests/people';
import { expect, readable, test } from '../../../tests/quiet';

const place = '/office/back-office/bulk-notifications';
const some = () => Math.random().toString(36).slice(2, 8);

/** A group of three, so that no other client gets the messages of a test. */
async function group(page: Page) {
  const members = [(await addPerson(page, 'Hana')).id, (await addPerson(page, 'Liya')).id, (await addPerson(page, 'Sara')).id];
  const name = `Tsehay ${some()}`;
  await put(page, `/groups/${newRequestNumber()}`, { version: 0, kind: 'group', name, office_id: await branch(page), members, roles: [] });
  return name;
}

async function write(page: Page, name: string, to: string) {
  await page.goto(place);
  await page.getByRole('button', { name: 'Write a message' }).click();
  await page.getByLabel(/^Name for staff/).fill(name);
  await page.getByLabel('To', { exact: true }).selectOption({ label: 'Members of some groups' });
  await page.getByLabel(/^Add a group/).fill(to);
  await page.getByRole('option', { name: to }).click();
  await expect(page.getByRole('button', { name: `Leave out ${to}` })).toBeVisible();
  await page.getByLabel(/^Title/).fill('New hours');
  await page.getByRole('textbox', { name: /^Text/ }).fill('From Monday our offices open at 8 in the morning.');
  await page.getByLabel('By SMS').check();
}

const row = (page: Page, name: string) => page.getByRole('row').filter({ hasText: name });

test('a message to many is counted, agreed to by a second person and followed', async ({ page }) => {
  const [name, members] = [`Hours ${some()}`, await group(page)];
  await write(page, name, members);
  await expect(page.getByRole('button', { name: 'Send for approval' })).toHaveCount(0);
  await page.getByRole('button', { name: 'SMS to my phone' }).click();
  await expect(page.getByText('The test sender took this text. Nothing was sent.')).toBeVisible();
  await page.getByRole('button', { name: 'Count people and cost' }).click();
  await expect(page.locator('strong', { hasText: 'ETB 0.75' })).toBeVisible();
  await readable(page);
  // Another text has another price, so the count before does not hold any more.
  await page.getByRole('textbox', { name: /^Text/ }).fill('ከሰኞ ጀምሮ ቢሮዎቻችን ከጠዋቱ 2 ሰዓት ይከፈታሉ። ስለ አገልግሎታችን ለመጠየቅ ወደ ቅርብ ቢሮ ይምጡ ወይም ይደውሉልን።');
  await expect(page.getByRole('button', { name: 'Send for approval' })).toHaveCount(0);
  await page.getByRole('button', { name: 'Count people and cost' }).click();
  await expect(page.locator('strong', { hasText: 'ETB 1.50' })).toBeVisible();
  const id = await send(page);
  await page.goto(place);
  await expect(page.getByRole('table', { name: 'Messages to many clients' })).toBeVisible();
  await expect(row(page, name)).toHaveCount(0);
  await approve(id);
  await page.goto(place);
  await expect(row(page, name).getByText('3 of 3')).toBeVisible({ timeout: 20_000 });
  await expect(row(page, name).getByText('Done')).toBeVisible({ timeout: 20_000 });
  await page.getByRole('button', { name: `Look at ${name}` }).click();
  const results = page.getByRole('table', { name: `What became of ${name}` });
  await expect(results.getByRole('row').filter({ hasText: 'In the app' }).getByRole('cell').nth(2)).toHaveText('3', { timeout: 30_000 });
  await readable(page);
});

test('a message is corrected, paused, goes on and is stopped', async ({ page }) => {
  const [name, members] = [`Later ${some()}`, await group(page)];
  await write(page, name, members);
  const tomorrow = new Date(Date.now() + 86_400_000).toISOString().slice(0, 16);
  await page.getByLabel(/^Starts/).fill(tomorrow);
  await page.getByRole('button', { name: 'Count people and cost' }).click();
  const back = await send(page);
  await sendBack(back, 'Write who it is for');
  await page.goto(`/office/administration/to-check/${back}`);
  await page.getByRole('button', { name: 'Correct it' }).click();
  await expect(page.getByLabel(/^Name for staff/)).toHaveValue(name);
  await expect(page.getByRole('button', { name: `Leave out ${members}` })).toBeVisible();
  await expect(page.getByLabel(/^Starts/)).toHaveValue(tomorrow);
  await page.getByRole('button', { name: 'Count people and cost' }).click();
  await approve(await send(page));

  await page.goto(place);
  await expect(row(page, name).getByText('Waits for its time')).toBeVisible();
  await page.getByRole('button', { name: `Look at ${name}` }).click();
  await page.getByRole('button', { name: 'Pause', exact: true }).click();
  await page.getByLabel(/^Reason/).fill('A wrong hour');
  await page.getByRole('button', { name: 'Pause it now' }).click();
  await expect(row(page, name).getByText('Paused')).toBeVisible();
  await page.getByRole('button', { name: 'Ask to go on' }).click();
  const link = page.getByText(/^Sent for approval as/).getByRole('link', { name: /^request \d+$/ });
  await expect(link).toBeVisible();
  await approve((await link.getAttribute('href'))!.split('/').at(-1)!);
  await page.goto(place);
  await expect(row(page, name).getByText('Waits for its time')).toBeVisible();
  await page.getByRole('button', { name: `Look at ${name}` }).click();
  await page.getByRole('button', { name: 'Stop for good' }).click();
  await page.getByLabel(/^Reason/).fill('Not needed any more');
  await readable(page);
  await page.getByRole('button', { name: 'Stop it now' }).click();
  await expect(row(page, name).getByText('Not needed any more')).toBeVisible();
});

test('an automatic message is added, changed and stopped', async ({ page }) => {
  const name = `Payment soon ${some()}`;
  await page.goto(`${place}?tab=automatic`);
  await page.getByRole('button', { name: 'Add an automatic message' }).click();
  await page.getByLabel(/^Name for staff/).fill(name);
  await page.getByLabel(/^Days before/).fill('59');
  await page.getByLabel(/^Title/).fill('Your payment');
  await page.getByRole('textbox', { name: /^Text/ }).fill('Pay [sum] soon.');
  await page.getByRole('button', { name: 'Send for approval' }).click();
  await expect(page.getByText('This message does not have the field in brackets.')).toBeVisible();
  await page.getByRole('textbox', { name: /^Text/ }).fill('Please pay');
  await page.getByRole('button', { name: 'Add the amount' }).click();
  await readable(page);
  await approve(await send(page));
  await page.goto(`${place}?tab=automatic`);
  await expect(row(page, name).getByText('Before a loan payment, 59 days, from 09:00')).toBeVisible();
  await page.getByRole('button', { name: `Change ${name}` }).click();
  await page.getByLabel('When', { exact: true }).selectOption({ label: 'Each year' });
  await page.getByLabel(/^Day of the month/).fill('31');
  await page.getByRole('textbox', { name: /^Text/ }).fill('A happy new year.');
  await approve(await send(page));
  await page.goto(`${place}?tab=automatic`);
  await expect(row(page, name).getByText('Each year on 31 January, from 09:00')).toBeVisible();
  await page.getByRole('button', { name: `Stop ${name}` }).click();
  await page.getByLabel(/^Reason/).fill('Wrong day');
  await page.getByRole('button', { name: 'Stop it now' }).click();
  await expect(row(page, name).getByText('Wrong day')).toBeVisible();
  await readable(page);
});

test('the price and the speed are changed by two persons', async ({ page }) => {
  test.skip(test.info().project.name !== 'computer', 'there is one rule for all');
  await page.goto(`${place}?tab=rule`);
  await page.getByLabel(/^Clients in a minute/).fill('10');
  await page.getByRole('button', { name: 'Send for approval' }).click();
  await expect(page.getByLabel(/^Clients in a minute/)).toHaveAttribute('aria-invalid', 'true');
  await page.getByLabel(/^Clients in a minute/).fill('12000');
  await approve(await send(page));
  await page.goto(`${place}?tab=rule`);
  await expect(page.getByLabel(/^Clients in a minute/)).toHaveValue('12000');
  await readable(page);
});
