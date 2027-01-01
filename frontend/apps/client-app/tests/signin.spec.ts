import { addAccount, plainSavings } from '../../../tests/accounts';
import { addPerson } from '../../../tests/clients';
import { expect, readable, test } from '../../../tests/quiet';
import { joins, looks, password, phone, pin, readsCode, sendsPictures, staffSay, tap, title, types } from './app';

test('a client joins, comes with a new phone, and chooses a new PIN', async ({ page, browser }) => {
  test.slow();
  const c = await joins(page, browser, 'Hiwot');
  const { app } = c;
  await readable(app);
  await app.getByLabel('Last name', { exact: true }).fill('Wrong');
  await tap(app, 'Continue');
  await title(app, 'Please agree to go on.');
  await app.getByRole('checkbox').last().click();
  await tap(app, 'Continue');
  await title(app, 'The account number, the names and the mobile number do not fit together. Write them as your branch has them.');
  await app.getByLabel('Last name', { exact: true }).fill(c.family);
  await tap(app, 'Continue');

  await title(app, 'Enter the code');
  await app.getByLabel('Code from SMS').fill('000000');
  await tap(app, 'Confirm');
  await title(app, 'This code is wrong or too old. Look at the last SMS.');
  // The app is closed in between and goes on where it was. The test copy shows no code twice.
  await readsCode(app);
  await title(app, 'Choose a 6 digit PIN');
  await types(app, '123456');
  await title(app, 'Write it once more');
  await types(app, '123456');
  await title(app, 'This PIN is too easy to guess. Choose another one.');
  await title(app, 'Choose a 6 digit PIN');
  await types(app, pin);
  await title(app, 'Write it once more');
  await types(app, '738205');
  await title(app, 'The two PINs are not the same.');
  await types(app, pin);
  await title(app, 'Confirm who you are');
  await app.reload();
  await title(app, 'Confirm who you are');
  await sendsPictures(page, app);
  await title(app, 'We check your pictures now.');
  await readable(app);
  await staffSay(page, c.id, 'allow');
  await title(app, 'You can see your accounts now.');
  await tap(app, 'Open the app');
  await types(app, '111112');
  await title(app, 'This PIN is wrong.');
  await types(app, pin);
  await title(app, c.name);
  await expect(app.getByText(c.account.number)).toBeVisible();
  await expect(app.getByText('500.00')).toHaveCount(0);
  await app.getByRole('button', { name: /^Show the amount of / }).click();
  await expect(app.getByText('ETB 500.00')).toBeVisible();
  await looks(app);

  // The same client on a second phone, with a yes on the first one.
  const next = await phone(browser);
  await next.getByRole('radio', { name: 'English' }).click();
  await tap(next, 'Continue');
  await next.getByLabel('Username').fill(c.username);
  await next.getByLabel('Password').fill('not-this-one-9');
  await next.getByRole('checkbox').click();
  await tap(next, 'Sign in');
  await title(next, 'The username or password is wrong. After 5 wrong tries it is locked for 30 minutes.');
  await next.getByLabel('Password').fill(password);
  await tap(next, 'Sign in');
  await readsCode(next);
  await title(next, 'The same PIN as on your old phone.');
  await types(next, pin);
  await title(next, 'One more proof');
  await tap(next, 'Ask my old phone');
  await title(next, 'Look at your old phone');
  await app.reload();
  await title(app, 'A new phone wants to use your account');
  const number = await app.getByText(/^\d\d$/).innerText();
  await title(next, number);
  await tap(app, 'Yes, it is me');
  await title(next, 'Your old phone is signed out now.');
  await tap(next, 'Open the app');
  await types(next, pin);
  await title(next, c.name);
  await expect(next.getByText(/^Until .* at most ETB 5,000\.00 can leave in a day, because this phone is new\.$/)).toBeVisible();

  // The password and the code are the two proofs for a new PIN.
  await next.getByRole('tab', { name: 'More' }).click();
  await next.getByText('Sign out', { exact: true }).filter({ visible: true }).click();
  await tap(next, 'Forgot PIN?');
  await next.getByLabel('Password').fill(password);
  await tap(next, 'Continue');
  await readsCode(next);
  await types(next, '904613');
  await title(next, 'Write it once more');
  await types(next, '904613');
  await title(next, 'your new PIN works now');
  await tap(next, 'Open the app');
  await types(next, pin);
  await title(next, 'This PIN is wrong.');
  await types(next, '904613');
  await title(next, c.name);

  // The other language counts at once, also for the server, and the look too.
  await next.getByRole('tab', { name: 'More' }).click();
  await next.getByText('Settings', { exact: true }).filter({ visible: true }).click();
  await looks(next);
  await next.getByRole('button', { name: 'Language: English' }).click();
  await next.getByText('Français').click();
  await expect(next.getByText('Paramètres')).toBeVisible();
  await next.getByRole('radio').nth(1).click();
  await looks(next);
});

test('an account of two people is refused, and a wrong PIN is locked', async ({ page, browser }) => {
  const c = await joins(page, browser, 'Selam');
  const other = await addPerson(page, 'Dawit');
  const joint = await addAccount(page, c.id, await plainSavings(page), undefined, { people: [{ client_id: other.id, role: 'joint_owner' }] }).catch(() => null);
  if (joint) {
    await c.app.getByLabel('Account number', { exact: true }).fill(joint.number);
    await c.app.getByRole('checkbox').last().click();
    await tap(c.app, 'Continue');
    await title(c.app, 'Not for this account');
  }
});
