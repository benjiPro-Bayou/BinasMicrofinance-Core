import { get } from '../../../tests/accounts';
import { open, picture } from '../../../tests/clients';
import { approve, change, send, sendBack } from '../../../tests/people';
import { expect, phone, readable, readableTabs, test } from '../../../tests/quiet';

const home = '/office/back-office/late-loans';

// The core of these tests has one loan for each size of screen that nobody paid for three days.
test('a late loan is followed up from the call to the sale of its security', async ({ page }) => {
  const [first, friend] = phone() ? ['Lomi', 'Genet'] : ['Birke', 'Chaltu'];
  await open(page, home);
  await readableTabs(page);
  await page.getByRole('tab', { name: 'Loans' }).click();
  await page.getByLabel('Loan or client').fill(first);
  const row = page.getByRole('row').filter({ hasText: first });
  await expect(row).toContainText('3 days');
  await expect(row).toContainText('Call');
  await row.getByRole('link', { name: new RegExp(first) }).click();

  // A call outside of the hours, with a promise.
  await expect(page.getByRole('heading', { level: 1, name: new RegExp(first) })).toBeVisible();
  await readable(page);
  await page.getByRole('button', { name: 'Save' }).click();
  await expect(page.getByLabel('Time')).toHaveAttribute('aria-invalid', 'true');
  await page.getByLabel('Time').fill('21:30');
  await expect(page.getByText('This is not in the allowed hours.')).toBeVisible();
  await page.getByLabel('Why the client pays late').selectOption('Bad sales');
  await page.getByLabel('What was said').fill('The market was closed.');
  await page.getByLabel('Promises to pay').fill('5,000');
  await page.getByRole('button', { name: 'Save' }).click();
  await expect(page.getByLabel('On which day')).toHaveAttribute('aria-invalid', 'true');
  const { business_date } = await get<{ business_date: string }>(page, '/system');
  await page.getByLabel('On which day').fill(business_date);
  await readable(page);
  await page.getByRole('button', { name: 'Save' }).click();
  await expect(page.getByLabel('What was said')).toHaveValue('');
  await page.getByRole('tab', { name: 'History' }).click();
  const history = page.getByRole('table', { name: 'History' });
  await expect(history).toContainText('The market was closed.');
  await expect(history).toContainText('Not in the allowed hours');
  await expect(history).toContainText('Promised ETB 5,000.00');
  await readable(page);

  // A letter to the guarantor, which can be printed again.
  await page.getByRole('tab', { name: 'Letter', exact: true }).click();
  await page.getByLabel('Which letter').selectOption('To the guarantor');
  await expect(page.getByLabel('To', { exact: true })).toContainText(friend);
  await expect(page.getByRole('article')).toContainText(/\d/);
  await readable(page);
  await change(page);
  await page.reload();
  await page.getByRole('tab', { name: 'History' }).click();
  await page.getByRole('button', { name: 'Read the letter' }).click();
  await expect(page.getByRole('article')).toContainText(friend);
  await expect(page.getByRole('button', { name: 'Print' })).toBeVisible();
  await readable(page);

  // The decision is sent back once.
  await page.getByRole('tab', { name: 'Decision' }).click();
  await page.getByLabel('What we do').selectOption('Take the security');
  await page.getByLabel('Why').fill('Nobody answers');
  await readable(page);
  const asked = await send(page);
  await sendBack(asked, 'Say what the guarantor said');
  await open(page, `/office/administration/to-check/${asked}`);
  await page.getByRole('button', { name: 'Correct it' }).click();
  await expect(page.getByLabel('Why')).toHaveValue('Nobody answers');
  await page.getByLabel('Why').fill('The guarantor cannot pay');
  await change(page);
  await page.reload();

  // Taken, sold, and the loan is paid.
  await page.getByRole('tab', { name: 'Security' }).click();
  await page.getByRole('button', { name: 'Take it' }).click();
  await page.getByLabel(/^Where it is/).fill('In the safe, seen by two');
  await page.getByLabel('Photos and papers').setInputFiles(await picture(page, 'chain.png'));
  await expect(page.getByText('chain.png')).toBeVisible();
  await readable(page);
  await change(page);
  await page.reload();
  await page.getByRole('tab', { name: 'Security' }).click();
  await page.getByRole('button', { name: 'Sell it' }).click();
  await page.getByLabel('Buyer').fill('Abebe Gold Shop');
  await page.getByLabel('Price').fill('30,000');
  await page.getByLabel(/^Costs of the sale/).fill('40000');
  await page.getByRole('button', { name: 'Send for approval' }).click();
  await expect(page.getByLabel(/^Costs of the sale/)).toHaveAttribute('aria-invalid', 'true');
  await page.getByLabel(/^Costs of the sale/).fill('500');
  await expect(page.getByText('Goes back to the owner')).toBeVisible();
  await readable(page);
  await change(page);
  await page.reload();
  await page.getByRole('tab', { name: 'Security' }).click();
  await expect(page.getByText('Sold on')).toBeVisible();
  await expect(page.getByText('Abebe Gold Shop')).toBeVisible();
  await page.getByRole('link', { name: 'Daily market loan' }).or(page.locator('a.num').first()).first().click();
  await expect(page.getByText('Paid back').first()).toBeVisible();
});

test('the steps by days late are changed with a second person', async ({ page }) => {
  test.skip(phone(), 'both sizes would change the same steps');
  await open(page, home, 'Steps by days late');
  const days = page.getByRole('textbox', { name: 'Days late' });
  await days.nth(2).fill('2');
  await page.getByRole('button', { name: 'Send for approval' }).click();
  await expect(page.getByText('Each step comes later than the one before.')).toBeVisible();
  await days.nth(2).fill('15');
  await page.getByLabel('Note for the second person').fill('As it was');
  await approve(await send(page));
  await open(page, home, 'Steps by days late');
  await expect(days.nth(2)).toHaveValue('15');
});
