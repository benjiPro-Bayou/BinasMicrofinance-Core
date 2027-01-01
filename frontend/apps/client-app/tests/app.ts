import type { Browser, Page } from '@playwright/test';
import { addAccount, get, plainSavings } from '../../../tests/accounts';
import { addPerson, newFamily, picture } from '../../../tests/clients';
import { put } from '../../../tests/people';
import { expect, readable } from '../../../tests/quiet';

export const password = 'green-Coffee-41';
export const pin = '738204';

/** Another phone: a browser with nothing in it. */
export async function phone(browser: Browser) {
  const context = await browser.newContext({ baseURL: 'http://127.0.0.1:3105', viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true, storageState: undefined, reducedMotion: 'reduce' });
  const page = await context.newPage();
  await page.goto('/');
  return page;
}
/** Pages behind the one on top are still there, so the last one counts. */
export const tap = (app: Page, name: string | RegExp) => app.getByRole('button', { name, exact: true }).filter({ visible: true }).last().click();
export const types = async (app: Page, what: string) => { for (const d of what) await tap(app, d); };
export const title = (app: Page, text: string) => expect(app.getByText(text, { exact: true }).filter({ visible: true }).first()).toBeVisible();
export async function readsCode(app: Page, button = 'Confirm') {
  const shown = app.getByText(/This is a test copy\. The code is \d{6}\./);
  await app.getByLabel('Code from SMS').fill((await shown.innerText()).match(/\d{6}/)![0]);
  await tap(app, button);
}

/** A client whom the branch knows, and who opens the app for the first time. */
export async function joins(page: Page, browser: Browser, first: string) {
  const family = newFamily();
  const client = await addPerson(page, first, family);
  return fills(browser, client, await addAccount(page, client.id, await plainSavings(page), '500'));
}
type Known = Awaited<ReturnType<typeof addPerson>>;
/** Fills in the first page of a client who wants to join. */
export async function fills(browser: Browser, client: Known, account: { id: string; number: string }) {
  const [first = '', family = ''] = client.name.split(' ');
  const app = await phone(browser);
  await app.getByRole('radio', { name: 'English' }).click();
  await tap(app, 'Continue');
  await tap(app, 'Create an access');
  const username = `${first}.${family}`.toLowerCase();
  for (const [field, value] of [['Account number', account.number], ['First name', first], ['Last name', family], ['Mobile number', client.mobile], ['Username', username], ['Password', password], ['Repeat password', password]] as const) await app.getByLabel(field, { exact: true }).filter({ visible: true }).fill(value);
  return { ...client, app, account, username, family };
}
/** What staff do after they looked at the pictures. */
export async function staffSay(page: Page, client: string, decision: string) {
  const { items } = await get<{ items: { id: string; version: number; state: string }[] }>(page, `/clients/${client}/phones`);
  const r = items.find((x) => x.state === 'waiting')!;
  await put(page, `/phone-registrations/${r.id}/decision`, { version: r.version, decision, note: 'We compared the face' }, 'POST');
}
export async function sendsPictures(page: Page, app: Page) {
  for (const what of ['Front of your ID', 'Back of your ID', 'Your face']) {
    const chooser = app.waitForEvent('filechooser');
    await tap(app, `${what}: take a picture`);
    await (await chooser).setFiles(await picture(page, 'photo.png'));
    await expect(app.getByRole('button', { name: `${what}: taken, tap to take it again` })).toBeVisible();
  }
  await tap(app, 'Send');
}

/** The client is in the app, with the accounts on the page. */
export async function enters(page: Page, browser: Browser, client: Known, account: { id: string; number: string }) {
  const { app } = await fills(browser, client, account);
  await app.getByRole('checkbox').last().click();
  await tap(app, 'Continue');
  await readsCode(app);
  await types(app, pin);
  await title(app, 'Write it once more');
  await types(app, pin);
  await sendsPictures(page, app);
  await title(app, 'We check your pictures now.');
  await staffSay(page, client.id, 'allow');
  await tap(app, 'Open the app');
  await types(app, pin);
  await title(app, client.name);
  return app;
}
/** Ready for a screen reader. The title is white on a drawn sky, which the checker takes for the page behind it, and a page first has to fade in. */
export async function looks(app: Page) {
  await app.waitForTimeout(600);
  await readable(app, 'h1');
}
