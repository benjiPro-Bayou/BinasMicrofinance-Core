import AxeBuilder from '@axe-core/playwright';
import type { Page } from '@playwright/test';
import { approve, change, sent } from '../../../tests/people';
import { expect, phone, test } from '../../../tests/quiet';

const checked = async (page: Page) => {
  expect((await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).analyze()).violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target).join(', ')}`)).toEqual([]);
  expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(0);
};

// The two screen sizes run side by side, so each has its own secret and key.
const mine = () => (phone() ? { secret: 'Key of the second SMS company', key: 'Messages' } : { secret: 'Key of the SMS company', key: 'Audit trail' });

test('a password goes into the vault, and only its dates come back', async ({ page }) => {
  const seen: string[] = [];
  page.on('response', async (r) => { if (r.url().includes('/v1/')) seen.push(await r.text().catch(() => '')); });
  await page.goto('/office/administration/security-settings');
  await page.goto('/office/administration/secrets-vault');
  await expect(page.getByText('Never leave the vault')).toBeVisible();
  await expect(page.getByLabel('Secrets', { exact: true }).getByRole('link', { name: mine().secret, exact: true })).toBeVisible();
  await checked(page);
  await page.getByRole('link', { name: mine().secret, exact: true }).click();
  await expect(page.getByRole('heading', { name: mine().secret })).toBeVisible();

  const value = `the-first-key-${test.info().project.name}`;
  await page.getByRole('textbox', { name: 'New value', exact: true }).fill(value);
  await page.getByLabel('Repeat: new value').fill('another');
  await page.getByRole('button', { name: 'Send for approval' }).click();
  await expect(page.getByText('These two are not the same.')).toBeVisible();
  await page.getByLabel('Repeat: new value').fill(value);
  await checked(page);
  await change(page);
  await page.reload();
  await expect(page.getByText('Healthy')).toBeVisible();
  await expect(page.getByRole('main').getByText(`${test.info().project.name} screen`)).toBeVisible();

  await page.getByRole('textbox', { name: 'New value', exact: true }).fill(`${value}-2`);
  await page.getByLabel('Repeat: new value').fill(`${value}-2`);
  await page.getByLabel('Reason').selectOption({ label: 'It may be known to others' });
  await change(page);
  await page.reload();
  await expect(page.getByText(/^The one before is kept until/)).toBeVisible();
  await checked(page);
  await page.getByRole('button', { name: 'Use the one before again' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Send for approval' }).click();
  await approve(await sent(page));
  await page.reload();
  await expect(page.getByText('Healthy')).toBeVisible();
  await expect(page.getByText(/^The one before is kept until/)).toHaveCount(0);
  expect(seen.length).toBeGreaterThan(3);
  expect(seen.filter((text) => text.includes('the-first-key'))).toEqual([]);
});

test('an encryption key gets a new version, and the page says who may do what', async ({ page }) => {
  await page.goto('/office/administration/secrets-vault');
  await page.getByRole('tab', { name: 'Encryption keys' }).click();
  await checked(page);
  await page.getByRole('button', { name: `New version: ${mine().key}` }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Send for approval' }).click();
  await approve(await sent(page));
  await page.getByRole('tab', { name: 'Access' }).click();
  await expect(page.getByText('Signs the audit trail')).toBeVisible();
  await checked(page);
  await page.getByRole('tab', { name: 'Activity' }).click();
  await expect(page.getByLabel('Activity').getByText('Make a new version of an encryption key').first()).toBeVisible();
  await checked(page);
  await page.getByRole('tab', { name: 'Connection' }).click();
  await expect(page.getByText('1 of 1 parts of its key')).toBeVisible();
  await checked(page);
});
