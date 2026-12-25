import { change, sent } from '../../../tests/people';
import { expect, phone, test } from '../../../tests/quiet';

test('somebody looks at the last night and at the order of the day end', async ({ page }) => {
  await page.goto('/office/administration/jobs');
  await expect(page.getByRole('link', { name: 'Day end' })).toBeVisible();
  await page.getByRole('tab', { name: 'Last night' }).click();
  await expect(page.getByText('Business date 23 Dec 2026')).toBeVisible();
  await expect(page.getByText(/^(\d+) of \1$/)).toBeVisible(); // every office is a part of its own
  const interest = page.getByLabel('Steps and parts').locator('tbody tr').filter({ hasText: 'Calculate and book interest with tax' });
  await expect(interest).toHaveCount(1); // hundreds of parts that are ready are one line
  await expect(interest).toContainText(/\d+ parts/);
  await interest.getByRole('button', { name: 'Show all parts' }).click();
  await expect(interest.filter({ hasText: 'Head office' })).toBeVisible();
  await page.getByRole('tab', { name: 'Order' }).click();
  await expect(page.getByText(/^[0-9]+[.] Move to the next business date$/)).toBeVisible();
  await page.getByRole('tab', { name: 'Catch up' }).click();
  await expect(page.getByText('Days to end')).toBeVisible();
  await page.goto('/office/administration/jobs/day_end');
  await page.getByRole('tab', { name: 'Runs' }).click();
  await page.getByRole('link', { name: '23 Dec 2026' }).click();
  await expect(page.getByRole('heading', { name: 'One run' })).toBeVisible();
});

test('a job gets another time, and starts by hand only with a second person', async ({ page }) => {
  test.skip(phone(), 'both sizes would change the same job');
  await page.goto('/office/administration/jobs/day_end');
  await page.getByRole('tab', { name: 'Edit' }).click();
  await page.getByLabel('Runs at').fill('07:00');
  await page.getByRole('button', { name: 'Send for approval' }).click();
  await expect(page.getByText('The day end starts between 00:00 and 05:59, when the day is over.')).toBeVisible();
  await page.getByLabel('Runs at').fill('01:15');
  await change(page);
  await page.goto('/office/administration/jobs/day_end');
  await expect(page.getByText('Every day at 01:15, time of the head office')).toBeVisible();

  await page.goto('/office/administration/jobs');
  await page.getByRole('button', { name: 'Run now: Day end' }).click();
  await expect(page.getByText('This ends 24 Dec 2026.')).toBeVisible();
  await page.getByRole('button', { name: 'Ask to run' }).click();
  await sent(page); // nobody approves it here, because the other tests need this day
});
