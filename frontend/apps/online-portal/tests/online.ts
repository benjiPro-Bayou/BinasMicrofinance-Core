import type { Browser, Page } from '@playwright/test';
import { get } from '../../../tests/accounts';
import type { addPerson } from '../../../tests/clients';
import { picture } from '../../../tests/clients';
import { expect } from '../../../tests/quiet';
import { password, staffSay } from '../../client-app/tests/app';

export { password };
export type Known = Awaited<ReturnType<typeof addPerson>>;
/** What went wrong in the browsers of the clients. Each test ends with none. */
export const errors: string[] = [];

/** Another computer: a browser with nothing in it. */
export async function computer(browser: Browser, size = { width: 1280, height: 900 }) {
  const context = await browser.newContext({ baseURL: 'http://127.0.0.1:3105', viewport: size, storageState: undefined, reducedMotion: 'reduce' });
  const web = await context.newPage();
  web.setDefaultTimeout(20_000);
  web.on('pageerror', (e) => errors.push(e.message));
  web.on('console', (m) => { if (m.type() === 'error' && !/status of (4\d\d)/.test(m.text())) errors.push(m.text()); });
  await web.goto('/online');
  return web;
}
export const press = (web: Page, name: string | RegExp) => web.getByRole('button', { name, exact: true }).click();
/** A field by its name. What is needed has a star behind it. */
export const field = (web: Page, name: string) => web.getByLabel(new RegExp(`^${name.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}\\W*$`));
/** The code that a test copy shows, in the field for it. */
export async function code(web: Page, button: string | RegExp, name = 'Code') {
  const shown = web.getByText(/This is a test copy\. The code is \d{6}\./);
  await field(web, name).fill((await shown.innerText()).match(/\d{6}/)![0]);
  await press(web, button);
}
export async function signsIn(web: Page, name: string, word = password) {
  await field(web, 'Username').fill(name);
  await field(web, 'Password').fill(word);
  await press(web, 'Sign in');
}
export const nameOf = (client: Known) => client.name.replace(' ', '.').toLowerCase();

/** A client whom the branch knows creates an access here, shows the papers, and staff allow it. */
export async function joins(page: Page, browser: Browser, client: Known, account: { number: string }, size?: { width: number; height: number }) {
  const web = await computer(browser, size);
  const [first = '', family = ''] = client.name.split(' ');
  await press(web, 'Create an access');
  for (const [name, value] of [['Account number', account.number], ['First name', first], ['Last name', family], ['Mobile number', client.mobile], ['Username', nameOf(client)], ['Password', password], ['Repeat password', password]] as const) await field(web, name).fill(value);
  await press(web, 'Continue');
  await code(web, 'Continue');
  for (const what of ['Front of your ID', 'Back of your ID', 'Your face']) { await web.getByLabel(what).setInputFiles(await picture(page, 'photo.png')); await expect(web.getByLabel(what)).toHaveAccessibleDescription(/ready/); }
  await press(web, 'Send');
  await web.getByText(/^We check your pictures now/).waitFor();
  await staffSay(page, client.id, 'allow');
  await web.getByText('Online banking is open. Sign in now.').waitFor({ timeout: 40_000 });
  return web;
}
/** Signed in with the password and the code by SMS. */
export async function enters(page: Page, browser: Browser, client: Known, account: { number: string }, size?: { width: number; height: number }) {
  const web = await joins(page, browser, client, account, size);
  await signsIn(web, nameOf(client));
  await code(web, 'Sign in');
  await web.getByRole('heading', { level: 1 }).waitFor();
  await web.getByRole('navigation').first().waitFor();
  return web;
}
/** Every page of the menu that is open, by its address. */
export const places = async (web: Page) => [...new Set(await web.locator('#menu a[href^="/online"]').evaluateAll((all) => all.map((a) => a.getAttribute('href')!)))];
export const goes = async (web: Page, path: string) => { await web.goto(`/online${path}`); await web.getByRole('heading', { level: 1 }).waitFor(); };
export const registrations = (page: Page, client: string) => get<{ items: { id: string; version: number; state: string; web?: boolean }[] }>(page, `/clients/${client}/phones`);
