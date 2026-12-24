import { expect, phone, test } from './quiet';
import { password, signIn } from './people';

test('an administrator signs in with a password and a code', async ({ page }) => {
  const size = phone() ? 'phone' : 'computer';
  // A page asked for before the sign in opens after it.
  await page.goto('/office/administration/employees');
  await expect(page).toHaveURL(/\/office\/sign-in\?to=/);
  await signIn(page, `${size}.screen`, password);
  await expect(page).toHaveURL(/administration\/employees$/);
  await expect(page.getByLabel('Employees', { exact: true }).locator('tbody tr')).toHaveCount(25);
  await page.context().storageState({ path: `test-results/${size}.json` });
});

test('the second administrator signs in too', async ({ page }) => {
  const size = phone() ? 'phone' : 'computer';
  await page.goto('/office');
  await signIn(page, `${size}.second`, password);
  await expect(page).toHaveURL(/back-office$/);
  await page.context().storageState({ path: `test-results/${size}-second.json` });
});
