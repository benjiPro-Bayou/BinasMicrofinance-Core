import { createHmac } from 'node:crypto';
import type { Page } from '@playwright/test';
import { expect } from './quiet';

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
