import AxeBuilder from '@axe-core/playwright';
import type { Browser, Page } from '@playwright/test';
import { appCode, givePassword, password, shownCode, signIn } from './people';
import { expect, phone, test } from './quiet';

const nobody = { cookies: [], origins: [] };

/** Adds a user in the portal and gives the code for the first password. */
async function addUser(page: Page, first: string, administrator = false) {
  const name = `${first}.${test.info().project.name}${Date.now() % 1_000_000}`;
  await page.goto('/office/administration/users');
  await page.getByRole('button', { name: 'New user' }).click();
  await page.getByLabel('Username').fill(name);
  await page.getByLabel('Phone number for codes').fill('0911 22 33 44');
  await page.getByLabel('First name').fill(first);
  await page.getByLabel('Last name').fill(test.info().project.name);
  await page.getByRole('combobox', { name: 'Office' }).fill('BLE');
  await page.getByRole('listbox', { name: 'Office' }).getByRole('option').first().click();
  if (administrator) await page.getByLabel('Administrator').check();
  await page.getByRole('button', { name: 'Save' }).click();
  return { name, code: await shownCode(page, 8) };
}

async function openUser(page: Page, name: string) {
  await page.goto('/office/administration/users');
  await page.getByRole('searchbox', { name: 'Name or username' }).fill(name);
  await expect(page.getByLabel('Users', { exact: true }).locator('tbody tr')).toHaveCount(1);
  await page.getByLabel('Users', { exact: true }).locator('tbody a').click();
}

/** Another browser, where nobody is signed in. It goes the whole way of a new user. */
async function firstSignIn(browser: Browser, { name, code }: { name: string; code: string }) {
  const page = await (await browser.newContext({ storageState: nobody })).newPage();
  await page.goto('/office');
  await page.getByRole('link', { name: 'Forgot password or first sign in?' }).click();
  await page.getByRole('tab', { name: 'I have a code' }).click();
  await page.getByLabel('Username').fill(name);
  await page.getByLabel('Code from the SMS').fill(code);
  await page.getByLabel(/^New password/).fill('Password-2026!!');
  await page.getByLabel('Repeat the new password').fill('Password-2026!!');
  await page.getByRole('button', { name: 'Save the password' }).click();
  await expect(page.getByText('Too many people use this password.')).toBeVisible();
  await page.getByLabel(/^New password/).fill(password);
  await page.getByLabel('Repeat the new password').fill(password);
  await page.getByRole('button', { name: 'Save the password' }).click();
  await page.getByRole('link', { name: 'Sign in', exact: true }).click();
  await signIn(page, name, password);
  await page.getByRole('button', { name: 'Make my recovery codes' }).click();
  const list = page.getByLabel('Recovery codes').getByRole('listitem');
  await expect(list).toHaveCount(10);
  const codes = await list.allInnerTexts();
  await page.getByLabel(/I keep these codes/).check();
  await page.getByRole('button', { name: 'Finish' }).click();
  await expect(page).toHaveURL(/\/office\/back-office$/);
  return { page, codes };
}

test('a new user chooses a password, links an app, and is reset and signed out by an administrator', async ({ page, browser }) => {
  test.setTimeout(90_000);
  const user = await addUser(page, 'sara');
  const { page: theirs, codes } = await firstSignIn(browser, user);

  // Without rights a user sees only the own account.
  await theirs.goto('/office/administration/users');
  await expect(theirs.getByText('You do not have the right for this.')).toBeVisible();

  // The authenticator app: scan or type the key, and prove both ways.
  await theirs.goto('/office/back-office/profile');
  await theirs.getByRole('button', { name: 'Link an authenticator app' }).click();
  await expect(theirs.getByRole('img', { name: 'Picture for your authenticator app' })).toBeVisible();
  const key = await theirs.locator('.key').innerText();
  await theirs.getByLabel('Code from your authenticator app').fill(appCode(key));
  await theirs.getByRole('button', { name: 'Turn it on' }).click();
  await expect(theirs.getByRole('alert').first()).toBeVisible();
  const card = theirs.locator('section').filter({ hasText: 'Code at sign in' });
  await card.getByRole('button', { name: 'Get a code' }).click();
  await card.getByRole('textbox', { name: 'Code', exact: true }).fill(await shownCode(theirs, 6));
  await theirs.getByLabel('Code from your authenticator app').fill(appCode(key));
  await theirs.getByRole('button', { name: 'Turn it on' }).click();
  await expect(theirs.getByText('From now on the code comes from your app.')).toBeVisible();

  await theirs.getByRole('button', { name: 'Sign out', exact: true }).click();
  await expect(theirs).toHaveURL(/sign-in/);
  await givePassword(theirs, user.name, password);
  await expect(theirs.getByRole('heading', { name: 'Code from your app' })).toBeVisible();
  await theirs.getByLabel('Code').fill(codes[0]!); // the phone is at home
  await theirs.getByRole('button', { name: 'Go on' }).click();
  await expect(theirs.getByRole('link', { name: 'My profile' })).toBeVisible();
  await expect(theirs).not.toHaveURL(/sign-in/);

  // The reset ends the session of the user at once, without a click there.
  await openUser(page, user.name);
  await page.getByRole('tab', { name: 'Help with the sign in' }).click();
  await expect(page.getByRole('button', { name: 'Reset the password' })).toBeDisabled();
  await page.getByLabel('How you checked the person').selectOption('Face to face');
  await page.getByRole('button', { name: 'Reset the password' }).click();
  await page.getByRole('button', { name: 'Yes, do it' }).click();
  await shownCode(page, 8);
  await expect(theirs).toHaveURL(/sign-in/);
  await givePassword(theirs, user.name, password);
  await expect(theirs.getByText('The username or the password is wrong.')).toBeVisible();
  await openUser(page, user.name);
  await page.getByRole('tab', { name: 'Signed in' }).click();
  await expect(page.getByLabel('Sign in tries').getByText('Wrong password')).toBeVisible();
  await theirs.context().close();
});

test('a user changes the password and forgets it later', async ({ page, browser }) => {
  test.setTimeout(90_000);
  const user = await addUser(page, 'dawit');
  const { page: theirs } = await firstSignIn(browser, user);
  await theirs.goto('/office/back-office/profile');
  const card = theirs.locator('section').filter({ hasText: 'Change password' });
  await card.getByRole('button', { name: 'Get a code' }).click();
  await card.getByRole('textbox', { name: 'Code', exact: true }).fill(await shownCode(theirs, 6));
  await card.getByLabel('Current password').fill('wrong');
  await card.getByLabel(/^New password/).fill(`${password}-2`);
  await card.getByLabel('Repeat the new password').fill(`${password}-2`);
  await card.getByRole('button', { name: 'Change password' }).click();
  await expect(card.getByText('This is not your current password.')).toBeVisible();
  await card.getByLabel('Current password').fill(password);
  await card.getByRole('button', { name: 'Change password' }).click();
  await expect(theirs.getByText('Your password is changed.')).toBeVisible();

  // The message about it arrives while the page is open.
  await expect(theirs.getByRole('link', { name: /Notifications, \d+ new/ })).toBeVisible();
  await theirs.getByRole('link', { name: /Notifications/ }).click();
  await expect(theirs.locator('.notices li').first()).toBeVisible();
  await theirs.getByRole('button', { name: 'Mark all as read' }).click();
  await expect(theirs.getByRole('link', { name: 'Notifications', exact: true })).toBeVisible();

  await theirs.getByRole('link', { name: 'My profile' }).click();
  await theirs.getByRole('button', { name: 'Sign out', exact: true }).click();
  await theirs.getByRole('link', { name: 'Forgot password or first sign in?' }).click();
  await theirs.getByRole('tab', { name: 'Code to my phone' }).click();
  await theirs.getByLabel('Username').fill(user.name);
  await theirs.getByRole('button', { name: 'Send the code' }).click();
  await theirs.getByLabel('Code from the SMS').fill(await shownCode(theirs, 8));
  await theirs.getByLabel(/^New password/).fill(`${password}-3`);
  await theirs.getByLabel('Repeat the new password').fill(`${password}-3`);
  await theirs.getByRole('button', { name: 'Save the password' }).click();
  await theirs.getByRole('link', { name: 'Sign in', exact: true }).click();
  await signIn(theirs, user.name, `${password}-3`);
  await expect(theirs).toHaveURL(/back-office$/);
  await theirs.context().close();
});

test('an unknown user hears the same as everybody', async ({ browser }) => {
  const context = await browser.newContext({ storageState: nobody });
  const page = await context.newPage();
  await page.goto('/office/sign-in?to=//example.com');
  await givePassword(page, 'nobody.here', 'something');
  await expect(page.getByText('The username or the password is wrong.')).toBeVisible();
  await context.close();
});

for (const path of ['sign-in', 'sign-in/forgot']) {
  test(`${path} can be used with a screen reader and does not scroll sideways`, async ({ browser }) => {
    const context = await browser.newContext({ storageState: nobody });
    const page = await context.newPage();
    await page.goto(`/office/${path}`);
    await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
    const { violations } = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).analyze();
    expect(violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target).join(', ')}`)).toEqual([]);
    expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0);
    await context.close();
  });
}

test('the own access stays, and a session of somebody else is ended', async ({ page, browser }) => {
  const user = await addUser(page, 'hana');
  const { page: theirs } = await firstSignIn(browser, user);
  await page.goto('/office/administration/staff-sessions');
  await page.getByRole('searchbox', { name: 'Name or username' }).fill(user.name);
  await expect(page.getByLabel('Sessions', { exact: true }).locator('tbody tr')).toHaveCount(1);
  await page.getByRole('button', { name: /^Sign out / }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Sign out' }).click();
  await expect(theirs).toHaveURL(/sign-in/);
  await openUser(page, `${phone() ? 'phone' : 'computer'}.screen`);
  await expect(page.getByText('This is you.')).toBeVisible();
  await expect(page.getByRole('tab', { name: 'Edit' })).toHaveCount(0);
  await theirs.context().close();
});

test('the security settings are changed, but nobody locks everybody out', async ({ page }) => {
  test.skip(phone(), 'one record for the whole institution, so only one of the two changes it');
  await page.goto('/office/administration/security-settings');
  await page.getByRole('tab', { name: 'Network' }).click();
  await page.getByRole('button', { name: 'Add a network' }).click();
  await page.getByLabel('Name of network 1').fill('Head office');
  await page.getByLabel('Address range 1').fill('10.1.0.0/16');
  await page.getByRole('button', { name: 'Save' }).click();
  await expect(page.getByText('You would lock yourself out')).toBeVisible();
  await page.getByRole('button', { name: 'Remove network 1' }).click();
  await page.getByRole('tab', { name: 'Sessions' }).click();
  await page.getByLabel('Longest session, hours').fill('11');
  await page.getByRole('button', { name: 'Save' }).click();
  await expect(page.getByText('Saved.')).toBeVisible();
  await page.goto('/office/administration/all-organization/password-rules');
  await page.getByLabel('Ends after, days').fill('900');
  await expect(page.getByText('From 0 to 730')).toBeVisible();
  await page.getByLabel('Ends after, days').fill('120');
  await page.getByRole('button', { name: 'Save' }).click();
  await expect(page.getByText('Saved.')).toBeVisible();
});
