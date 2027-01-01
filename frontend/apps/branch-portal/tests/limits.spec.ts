import { addPerson, pick } from '../../../tests/clients';
import { ownBranch } from '../../../tests/limits';
import { change } from '../../../tests/people';
import { expect, readable, test } from '../../../tests/quiet';

test('a branch manager sees the limits of the branch and asks for a stricter one', async ({ page }) => {
  const office = await ownBranch(page, 6);
  const client = await addPerson(page, 'Asking', undefined, { office: office.id });
  await page.goto('/branch/branch-manager/limits-and-blocks');
  await pick(page, 'Office', office.name);
  await expect(page.locator('.crumb')).toContainText(office.name);
  await expect(page.getByText(`None in ${office.name}`)).toBeVisible();
  await page.getByRole('button', { name: 'Ask for a stricter limit' }).click();
  await page.getByLabel('One payment').fill('20,000');
  await page.getByRole('textbox', { name: 'Ends' }).fill(new Date(Date.now() + 3 * 86_400_000).toISOString().slice(0, 16));
  await readable(page);
  await change(page);
  await page.reload();
  await pick(page, 'Office', office.name);
  await expect(page.getByRole('table', { name: 'Limits of offices' })).toContainText('20,000.00');

  await page.getByRole('tab', { name: 'Exceptions' }).click();
  await page.getByRole('button', { name: 'Ask for an exception' }).click();
  await pick(page, /^Client/, client.name);
  await page.getByLabel('Amount in ETB').fill('25,000');
  const { business_date } = await (await page.request.get('/v1/system')).json() as { business_date: string };
  await page.getByRole('textbox', { name: 'On', exact: true }).fill(business_date);
  await change(page);
  await page.getByRole('button', { name: 'Close' }).click();
  await expect(page.getByRole('table', { name: 'Exceptions' })).toContainText(client.name);
  // The client is a page of the other portal.
  await expect(page.getByRole('link', { name: client.name })).toHaveAttribute('href', `/office/back-office/clients/${client.id}`);
});
