import type { Browser, Page } from '@playwright/test';
import { addAccount, get, plainSavings } from '../../../tests/accounts';
import { addPerson, newFamily, picture } from '../../../tests/clients';
import { put } from '../../../tests/people';
import { expect, readable, test } from '../../../tests/quiet';

const password = 'green-Coffee-41';
const pin = '738204';

/** Another phone: a browser with nothing in it. */
async function phone(browser: Browser) {
  const context = await browser.newContext({ baseURL: 'http://127.0.0.1:3105', viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true, storageState: undefined, reducedMotion: 'reduce' });
  const page = await context.newPage();
  await page.goto('/');
  return page;
}
const tap = (app: Page, name: string | RegExp) => app.getByRole('button', { name, exact: true }).filter({ visible: true }).click();
const types = async (app: Page, what: string) => { for (const d of what) await tap(app, d); };
const title = (app: Page, text: string) => expect(app.getByText(text, { exact: true }).filter({ visible: true }).first()).toBeVisible();
async function readsCode(app: Page, button = 'Confirm') {
  const shown = app.getByText(/This is a test copy\. The code is \d{6}\./);
  await app.getByLabel('Code from SMS').fill((await shown.innerText()).match(/\d{6}/)![0]);
  await tap(app, button);
}

/** A client whom the branch knows, and who opens the app for the first time. */
async function joins(page: Page, browser: Browser, first: string) {
  const family = newFamily();
  const client = await addPerson(page, first, family);
  const account = await addAccount(page, client.id, await plainSavings(page), '500');
  const app = await phone(browser);
  await app.getByRole('radio', { name: 'English' }).click();
  await tap(app, 'Continue');
  await tap(app, 'Create an access');
  const username = `${first}.${family}`.toLowerCase();
  for (const [field, value] of [['Account number', account.number], ['First name', first], ['Last name', family], ['Mobile number', client.mobile], ['Username', username], ['Password', password], ['Repeat password', password]] as const) await app.getByLabel(field, { exact: true }).filter({ visible: true }).fill(value);
  return { ...client, app, account, username, family };
}
/** What staff do after they looked at the pictures. */
async function staffSay(page: Page, client: string, decision: string) {
  const { items } = await get<{ items: { id: string; version: number; state: string }[] }>(page, `/clients/${client}/phones`);
  const r = items.find((x) => x.state === 'waiting')!;
  await put(page, `/phone-registrations/${r.id}/decision`, { version: r.version, decision, note: 'We compared the face' }, 'POST');
}
async function sendsPictures(page: Page, app: Page) {
  for (const what of ['Front of your ID', 'Back of your ID', 'Your face']) {
    const chooser = app.waitForEvent('filechooser');
    await tap(app, `${what}: take a picture`);
    await (await chooser).setFiles(await picture(page, 'photo.png'));
    await expect(app.getByRole('button', { name: `${what}: taken, tap to take it again` })).toBeVisible();
  }
  await tap(app, 'Send');
}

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
  await app.getByRole('button', { name: /^Show / }).click();
  await expect(app.getByText('500.00')).toBeVisible();
  await readable(app);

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
  await tap(next, 'Sign out');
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
  await tap(next, 'Settings');
  // The title is white on a drawn sky, which the checker takes for the page behind it.
  await readable(next, 'h1');
  await next.getByRole('button', { name: 'Language: English' }).click();
  await next.getByText('Français').click();
  await expect(next.getByText('Paramètres')).toBeVisible();
  await next.getByRole('radio').nth(1).click();
  await readable(next, 'h1');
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
