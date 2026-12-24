import { approve, sent } from '../../../tests/people';
import { expect, phone, test } from '../../../tests/quiet';

test('the wizard says what is missing, and a step is confirmed by two people', async ({ page }) => {
  await page.goto('/office/administration');
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Administration');
  await expect(page.getByText('Setup is not finished')).toBeVisible();
  await expect(page.getByLabel('Latest changes', { exact: true }).locator('tbody tr')).toHaveCount(5);
  await page.getByRole('link', { name: 'Setup wizard' }).last().click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Setup wizard');
  const steps = page.getByLabel('Steps', { exact: true }).locator('tbody tr');
  await expect(steps).toHaveCount(19);
  const row = (name: string) => steps.filter({ hasText: name });
  await expect(row('Create offices')).toContainText('Completed');
  await expect(row('Choose country and rules')).toContainText('Ethiopia has no tax and pension rates.');
  await expect(row('Choose country and rules')).toContainText('Pending');

  // The two screen sizes run side by side, so each confirms its own step.
  const mine = phone() ? 'Create roles' : 'Nightly jobs';
  await expect(row(mine)).toContainText('To confirm');
  await page.getByRole('button', { name: `Confirm: ${mine}` }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Send for approval' }).click();
  const request = await sent(page);
  await expect(row(mine)).toContainText('Waits for approval');
  await approve(request);
  await page.reload();
  await expect(row(mine)).toContainText('Completed');
  await expect(row(mine)).toContainText(`${test.info().project.name} screen said on`);

  await page.getByRole('link', { name: 'Open: Create roles' }).click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Roles and role matrix');
});

test('a new user can be added from the home of the administration', async ({ page }) => {
  await page.goto('/office/administration');
  await page.getByRole('link', { name: 'New user' }).click();
  await expect(page.getByRole('tab', { name: 'New user' })).toHaveAttribute('aria-selected', 'true');
});
