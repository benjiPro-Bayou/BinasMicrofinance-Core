import { createHmac } from 'node:crypto';
import { newRequestNumber } from '@binas/api-client';
import { request, type Locator, type Page } from '@playwright/test';
import { expect, test } from './quiet';

export const password = 'Correct-horse-7-battery';

/** The code that the test copy shows, because it sends no SMS. */
export async function shownCode(page: Page, digits: number) {
  const shown = page.getByText('The code is').locator('strong');
  await expect(shown).toHaveText(new RegExp(`^\\d{${digits}}$`));
  return shown.innerText();
}

export async function givePassword(page: Page, name: string, secret: string) {
  await page.getByLabel('Username').fill(name);
  await page.getByLabel('Password').fill(secret);
  await page.getByRole('button', { name: 'Sign in' }).click();
}

export async function signIn(page: Page, name: string, secret: string) {
  await givePassword(page, name, secret);
  await page.getByLabel('Code').fill(await shownCode(page, 6));
  await page.getByRole('button', { name: 'Go on' }).click();
}

/** What an authenticator app shows for a key (RFC 6238). */
export function appCode(key: string, steps = 0) {
  const bits = [...key.replace(/\s/g, '')].map((c) => 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567'.indexOf(c).toString(2).padStart(5, '0')).join('');
  const secret = Buffer.from(bits.match(/.{8}/g)!.map((b) => parseInt(b, 2)));
  const count = Buffer.alloc(8);
  count.writeBigUInt64BE(BigInt(Math.floor(Date.now() / 30_000) + steps));
  const sum = createHmac('sha1', secret).update(count).digest();
  const at = sum[19]! & 15;
  return String((sum.readUInt32BE(at) & 0x7fffffff) % 1_000_000).padStart(6, '0');
}

/** The other administrator of this screen size, who approves what the first one asks. */
export const second = () => `test-results/${test.info().project.name.replace(/^app$/, 'computer')}-second.json`;

/** Sends a form for approval and gives the id of the request. */
export async function send(page: Page, form: Page | Locator = page) {
  await form.getByRole('button', { name: 'Send for approval', exact: true }).click();
  return sent(page);
}

/** The id of the request that the page tells about. */
export async function sent(page: Page) {
  const link = page.getByText(/^Sent for approval as/).getByRole('link', { name: /^request \d+$/ });
  await expect(link).toBeVisible();
  return (await link.getAttribute('href'))!.split('/').at(-1)!;
}

/** The second administrator approves without a look at the screen. Tests of the screen "To check" do it by hand. */
export async function approve(id: string) {
  const context = await request.newContext({ storageState: second(), baseURL: 'http://127.0.0.1:3101' });
  const answer = await context.post(`/v1/requests/${id}/answer`, { data: { answer: 'approve' }, headers: { 'Request-Number': newRequestNumber(), Origin: 'http://127.0.0.1:3101' } });
  const body = await answer.json() as { state?: string; test_code?: string };
  expect(body).toMatchObject({ state: 'approved' });
  await context.dispose();
  return body;
}

/** The second administrator sends a request back, so that it can be corrected. */
export async function sendBack(id: string, reason: string) {
  const context = await request.newContext({ storageState: second(), baseURL: 'http://127.0.0.1:3101' });
  const answer = await context.post(`/v1/requests/${id}/answer`, { data: { answer: 'send_back', reason }, headers: { 'Request-Number': newRequestNumber(), Origin: 'http://127.0.0.1:3101' } });
  expect(await answer.json()).toMatchObject({ state: 'sent_back' });
  await context.dispose();
}
export const change = async (page: Page, form?: Page | Locator) => approve(await send(page, form));

/** Changes a record without the screens, for tests that only need it to be there. */
export async function put(page: Page, path: string, data: object, method = 'PUT') {
  const answer = await page.request.fetch(`/v1${path}`, { method, data, headers: { 'Request-Number': newRequestNumber(), Origin: 'http://127.0.0.1:3101' } });
  const body = await answer.json() as { request_id: string };
  expect(answer.status(), JSON.stringify(body)).toBe(202);
  return approve(body.request_id);
}
