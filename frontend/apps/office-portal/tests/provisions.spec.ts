import { change, send, sendBack } from '../../../tests/people';
import { expect, phone, readable, test } from '../../../tests/quiet';

test('the provisions of a month show both ways, the loans behind them, and go to a second person', async ({ page }) => {
  test.slow();
  // Each kind of screen has its own month.
  await page.goto('/office/accounting/provisions');
  await page.getByRole('link', { name: phone() ? '31 Oct 2026' : '30 Nov 2026' }).click();
  const late = page.getByRole('table', { name: 'By days late, as the regulator says' });
  await expect(late).toContainText('Substandard');
  await expect(late).toContainText('91 to 180');
  await readable(page);
  await page.getByRole('tab', { name: 'Expected loss' }).click();
  await page.getByRole('button', { name: 'Stage 3, in default' }).click();
  const loans = page.getByRole('table', { name: 'Loans behind the sum' });
  await expect(loans).toContainText('Stage 3, in default');
  await expect(loans).not.toContainText('Stage 1');
  await page.getByLabel('Worked out').selectOption('regulator');
  await page.getByLabel('Category').selectOption({ label: 'Loss' });
  await expect(loans).toContainText('400');
  await readable(page);
  await page.getByRole('tab', { name: 'Offices' }).click();
  await expect(page.getByRole('table', { name: 'Provisions by office' })).toContainText('Bole');

  await page.getByRole('button', { name: 'Book the provisions' }).click();
  await expect(page.getByText('A month is booked once and cannot be undone.')).toBeVisible();
  await readable(page);
  const id = await send(page);
  await sendBack(id, 'Look at the late loans of Bole first');
  await page.goto(`/office/accounting/to-check/${id}`);
  await page.getByRole('button', { name: 'Correct it' }).click();
  await expect(page.getByRole('button', { name: 'Send for approval' })).toBeVisible();
  await send(page);
  await page.getByRole('button', { name: 'Close' }).click();
  await expect(page.getByText(/^Sent for approval as/)).toBeVisible();
  await expect(page.getByRole('button', { name: 'Work out again' })).toHaveCount(0);
});

test('the institution chooses what is booked', async ({ page }) => {
  test.skip(phone(), 'There is only one rule, so one kind of screen changes it.');
  await page.goto('/office/accounting/provisions');
  await page.getByRole('tab', { name: 'What is booked' }).click();
  const taken = page.getByLabel('Take the entry back on the first day of the next month');
  const now = await taken.isChecked();
  await taken.setChecked(!now);
  await expect(page.getByText(now ? 'only the change since the last month' : 'taken back one day later')).toBeVisible();
  await readable(page);
  await change(page);
  await page.reload();
  await page.getByRole('tab', { name: 'What is booked' }).click();
  await expect(taken).toBeChecked({ checked: !now });
});
