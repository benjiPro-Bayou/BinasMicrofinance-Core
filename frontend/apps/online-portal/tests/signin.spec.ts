import { addAccount, plainSavings } from '../../../tests/accounts';
import { addPerson } from '../../../tests/clients';
import { appCode } from '../../../tests/people';
import { expect, readable, test } from '../../../tests/quiet';
import { code, enters, errors, field, goes, nameOf, places, press, signsIn } from './online';

test.afterEach(() => expect(errors.splice(0)).toEqual([]));

test('a client opens online banking, looks at every page, and signs in with an app and with a recovery code', async ({ page, browser }) => {
  test.setTimeout(240_000);
  const client = await addPerson(page, 'Almaz');
  const product = await plainSavings(page);
  const account = await addAccount(page, client.id, product, '5000');
  await addAccount(page, client.id, product, '200');
  const web = await enters(page, browser, client, account);
  await readable(web);
  await expect(web.getByText('5,200.00').first()).toBeVisible();

  const all = await places(web);
  expect(all.length).toBeGreaterThan(20);
  for (const path of all) {
    await web.goto(path);
    await web.getByRole('heading', { level: 1 }).waitFor();
    await expect(web.getByText('One moment')).toHaveCount(0);
    await readable(web);
  }

  // The authenticator app in place of the SMS.
  await goes(web, '/profile');
  await press(web, 'Use an authenticator app');
  await press(web, 'Show the picture');
  const key = (await web.locator('.key').innerText()).replace(/\s/g, '');
  await readable(web);
  await field(web, 'Code that the app shows now').fill(appCode(key));
  await code(web, 'Use this app', 'Code from the SMS');
  const listed = web.getByRole('region', { name: 'Recovery codes' }).getByRole('listitem');
  await expect(listed).toHaveCount(10);
  const codes = await listed.allInnerTexts();
  await readable(web);
  await press(web, 'I have written them down');
  await press(web, 'Sign out');
  await web.getByText(/^You are signed out\./).waitFor();
  expect((await web.context().cookies()).filter((c) => c.name.includes('binas_client'))).toEqual([]);

  await signsIn(web, nameOf(client));
  await web.getByText('Write the code that your authenticator app shows now.').waitFor();
  await field(web, 'Code').fill('000000');
  await press(web, 'Sign in');
  await web.getByText('This code is wrong or too old. Take a new one.').waitFor();
  await press(web, 'I do not have my phone');
  await field(web, 'Recovery code').fill(codes[0]!);
  await readable(web);
  await press(web, 'Sign in');
  await web.getByRole('link', { name: 'Profile and safety' }).waitFor();

  // Nobody reads the session from a script, and it ends when nothing happens.
  expect(await web.evaluate(() => document.cookie)).toBe('');
  expect((await web.context().cookies()).find((c) => c.name.includes('binas_client'))).toMatchObject({ httpOnly: true, secure: true, sameSite: 'Strict' });
  await web.route('**/app/v1/me', async (route) => { const got = await route.fetch(); await route.fulfill({ response: got, json: { ...await got.json(), idle_seconds: 16 } }); });
  await goes(web, '');
  await web.getByText('You were signed out because nothing happened for some minutes.').waitFor();

  // A forgotten password needs a recovery code and an SMS.
  await web.unroute('**/app/v1/me');
  await press(web, 'Forgot password?');
  await field(web, 'Username').fill(nameOf(client));
  await field(web, 'Code from the app, or a recovery code').fill(codes[1]!);
  await press(web, 'Continue');
  await code(web, 'Continue');
  await field(web, 'New password').fill('blue-Coffee-42');
  await field(web, 'Repeat new password').fill('blue-Coffee-42');
  await press(web, 'Set new password');
  await web.getByText('Your new password works now. Sign in with it.').waitFor();
  await signsIn(web, nameOf(client), 'blue-Coffee-42');
  await field(web, 'Code').waitFor();
});
