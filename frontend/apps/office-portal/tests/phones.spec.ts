import type { Page } from '@playwright/test';
import { addAccount, get, plainSavings } from '../../../tests/accounts';
import { addPerson, newFamily, open, picture } from '../../../tests/clients';
import { approve, change, send, sendBack } from '../../../tests/people';
import { expect, readable, readableTabs, test } from '../../../tests/quiet';

const home = '/office/administration/client-phones';
const pin = '738204';

/** What a client does in the app, which belongs to another program. */
const inApp = async (page: Page, more: Record<string, string>) => expect(await (await page.request.get(`/v1/test/phone?${new URLSearchParams(more).toString()}`)).text()).toBe('');

/** A client who joined the app with this phone and waits for a person. */
async function joins(page: Page, first: string, phone: string, proof = 'papers') {
  const family = newFamily();
  const client = await addPerson(page, first, family);
  const account = await addAccount(page, client.id, await plainSavings(page), '500');
  await inApp(page, { phone, proof, account: account.number, first, last: family, mobile: client.mobile, username: `${first}.${family}` });
  const { items } = await get<{ items: { id: string; phone_id: string; last4: string }[] }>(page, `/clients/${client.id}/phones`);
  return { ...client, phone, registration: items[0]! };
}

const signsIn = (page: Page, client: { id: string; phone: string }, more: Record<string, string> = {}) => inApp(page, { phone: client.phone, client: client.id, signs: 'in', pin, ...more });

test('a new phone is allowed, blocked at once, and opened again with the ID', async ({ page }) => {
  const client = await joins(page, 'Hirut', `hirut ${Date.now()}`);
  await open(page, `/office/back-office/clients/${client.id}`, 'Phones');
  await expect(page.getByText(client.registration.last4)).toBeVisible();
  await readable(page);
  await page.getByRole('link', { name: 'Galaxy A15' }).click();

  await expect(page.getByRole('heading', { level: 1 })).toHaveText(`Phone of ${client.name}`);
  await expect(page.getByAltText('face.png')).toBeVisible();
  await readableTabs(page);
  await page.getByRole('tab', { name: 'Decide' }).click();
  await page.getByRole('button', { name: 'Send for approval' }).click();
  await expect(page.getByLabel('Decision')).toHaveAttribute('aria-invalid', 'true');
  await page.getByLabel('Decision').selectOption('Allow');
  await page.getByLabel('Reason').fill('The face fits');
  const first = await send(page);
  await sendBack(first, 'Look at the back of the ID too');
  await open(page, `/office/administration/to-check/${first}`);
  await page.getByRole('button', { name: 'Correct it' }).click();
  await expect(page.getByLabel('Decision')).toHaveValue('allow');
  await page.getByLabel('Reason').fill('The face and the ID fit');
  await change(page);
  await signsIn(page, client);

  await page.reload();
  await expect(page.getByText('Active', { exact: true }).first()).toBeVisible();
  await page.getByRole('tab', { name: 'Use' }).click();
  await expect(page.getByRole('table', { name: 'Use' })).toContainText('Sign in');
  await page.getByRole('tab', { name: 'Block' }).click();
  await page.getByRole('button', { name: 'Block this phone' }).click();
  await expect(page.getByLabel('What happened')).toHaveAttribute('aria-invalid', 'true');
  await page.getByLabel('What happened').selectOption('Lost');
  await page.getByLabel('How the client was checked').selectOption('Control questions');
  await readable(page);
  await page.getByRole('button', { name: 'Block this phone' }).click();
  await expect(page.getByText(/^Lost, .* Checked with: control questions\.$/)).toBeVisible();
  await expect(page.getByText(/^Blocked/).first()).toBeVisible();

  // The second person said that the block was right, so the phone is free for the next step.
  const { registration } = await get<{ registration: { waits?: { request_id: string } } }>(page, `/phone-registrations/${client.registration.id}`);
  if (registration.waits) await approve(registration.waits.request_id);
  await page.reload();
  await page.getByRole('tab', { name: 'Open again' }).click();
  await page.getByRole('button', { name: 'Send for approval' }).click();
  await expect(page.getByLabel('Photo of the ID')).toHaveAttribute('aria-invalid', 'true');
  await page.getByLabel('Photo of the ID').setInputFiles(await picture(page, 'id.png'));
  await expect(page.getByAltText('Photo of the ID')).toBeVisible();
  await page.getByLabel('Photo of the client').setInputFiles(await picture(page, 'client.png'));
  await expect(page.getByAltText('Photo of the client')).toBeVisible();
  await readable(page);
  await change(page);
  await signsIn(page, client);

  await open(page, `/office/back-office/clients/${client.id}`, 'Phones');
  await page.getByLabel('Why').fill('The client forgot everything');
  await change(page);
  await page.reload();
  await page.getByRole('tab', { name: 'Phones' }).click();
  await expect(page.getByText(/^This client does not use the client app/)).toBeVisible();
  await expect(page.getByRole('table', { name: 'Phones' })).toContainText('The access to the app was taken away');
});

test('a phone of many clients is decided about and blocked for all', async ({ page }) => {
  const phone = `many ${Date.now()}`;
  const clients = [];
  for (const first of ['Abeba', 'Bontu', 'Chala', 'Derartu']) clients.push(await joins(page, first, phone, 'branch'));
  const { phone_id, last4 } = clients[0]!.registration;
  await open(page, home, 'All phones');
  await page.getByLabel('Client, phone or last 4 of the number').fill(last4);
  await expect(page.getByRole('row').filter({ hasText: clients[3]!.name })).toHaveCount(1);
  await readable(page);
  await open(page, `${home}/${phone_id}`);
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Phone with 4 clients');
  await readable(page);
  await page.getByRole('button', { name: 'Show the whole number' }).click();
  await expect(page.getByText(new RegExp(`\\w{6,}.*${last4}$`))).toBeVisible();
  await page.getByRole('button', { name: 'Block for all clients' }).click();
  await page.getByLabel('What happened').selectOption('Suspected fraud');
  await page.getByLabel('Reason').fill('Four clients who do not know this phone');
  await readable(page);
  await change(page);
  await page.reload();
  await expect(page.getByRole('table', { name: 'Clients on this phone' }).getByText('Blocked')).toHaveCount(4);
});

test('an alert is looked at, and the rules are changed', async ({ page }) => {
  const client = await joins(page, 'Lensa', `lensa ${Date.now()}`);
  await open(page, `/office/back-office/clients/phones/${client.registration.id}`);
  await page.getByLabel('Decision').selectOption('Allow');
  await page.getByLabel('Reason').fill('The face fits');
  await change(page);
  await signsIn(page, client, { changed: 'system' });
  await open(page, home);
  await readableTabs(page);
  await page.getByRole('tab', { name: 'Alerts' }).click();
  const button = page.getByRole('button', { name: `Looked at Changed system ${client.registration.last4}` });
  await button.click();
  await page.getByLabel('What was found').fill('Called the client, who tries new systems');
  await readable(page);
  await change(page);
  await page.reload();
  await expect(page.getByRole('tab', { name: 'Alerts' })).toBeVisible();
  await expect(button).toHaveCount(0);
  await page.getByLabel('Show those that were looked at').check();
  await expect(page.getByText('Called the client, who tries new systems').first()).toBeVisible();

  await page.getByRole('tab', { name: 'Rules' }).click();
  const months = page.getByLabel('Delete phones that are not used after');
  await months.fill('0');
  await page.getByRole('button', { name: 'Send for approval' }).click();
  await expect(months).toHaveAttribute('aria-invalid', 'true');
  await months.fill('36');
  await change(page);
  await page.reload();
  await page.getByRole('tab', { name: 'Rules' }).click();
  await expect(months).toHaveValue('36');

  // What counts only in online banking stands beside them.
  await page.getByRole('tab', { name: 'Online banking' }).click();
  const days = page.getByLabel('A receiver is new for how many days');
  await days.fill('');
  await page.getByRole('button', { name: 'Send for approval' }).click();
  await expect(days).toHaveAttribute('aria-invalid', 'true');
  await days.fill('4');
  await readable(page);
  await change(page);
  await page.reload();
  await page.getByRole('tab', { name: 'Online banking' }).click();
  await expect(days).toHaveValue('4');
});
