import { capital } from '../../../tests/loans';
import { addPerson, open, pick } from '../../../tests/clients';
import { approve, change, send, sendBack } from '../../../tests/people';
import { expect, readable, test } from '../../../tests/quiet';

const home = '/office/accounting/possible-debts';

test('a guarantee is written down, used in part, ended, and stands under the balance sheet', async ({ page }) => {
  test.slow();
  await capital(page);
  const client = await addPerson(page, 'Meron');
  await page.goto(`${home}/new`);
  await pick(page, /^Client/, client.name);
  await page.getByLabel(/^Who can ask/).fill('Road authority');
  await page.getByLabel(/^Amount/).fill('5,000');
  await page.getByLabel(/^First day/).fill('2026-12-01');
  await page.getByLabel(/^Last day/).fill('2027-06-30');
  await page.getByLabel(/^Worth of the security/).fill('1,000');
  await page.getByRole('button', { name: 'Send for approval' }).click();
  await expect(page.getByText('Fill in this field.')).toBeVisible();
  await page.getByLabel(/^What the security is/).fill('A blocked account');
  await readable(page);
  const first = await send(page);
  await sendBack(first, 'The amount is 6,000');
  await page.goto(`/office/accounting/to-check/${first}`);
  await page.getByRole('button', { name: 'Correct it' }).click();
  await expect(page.getByLabel(/^Who can ask/)).toHaveValue('Road authority');
  await pick(page, /^Client/, client.name);
  await page.getByLabel(/^Amount/).fill('6000');
  await approve(await send(page));

  await open(page, `${home}?client=${client.id}`);
  await page.getByRole('table', { name: 'Possible debts' }).getByRole('link', { name: /^P-/ }).click();
  await page.getByRole('button', { name: 'It was used' }).click();
  await page.getByLabel(/^Amount used/).fill('2000');
  await page.getByRole('textbox', { name: 'What happened' }).fill('The road is late');
  await readable(page);
  await change(page);
  await page.reload();
  await expect(page.locator('.figures > div', { hasText: 'Can still become a debt' })).toContainText('4,000.00');
  await expect(page.getByRole('table', { name: 'What happened' })).toContainText('The road is late');

  await page.goto('/office/accounting/balance-sheet');
  const outside = page.getByRole('table', { name: 'Outside the balance sheet' });
  await expect(outside).toContainText('Guarantees');
  await expect(outside).toContainText('Parts of loans that are not paid out yet');
  await readable(page);

  await page.goBack();
  await page.getByRole('button', { name: 'It ended' }).click();
  await page.getByLabel(/^Why nothing/).fill('The letter came back');
  await change(page);
  await page.reload();
  await expect(page.getByText('Ended', { exact: true }).first()).toBeVisible();
});
