import type { Page } from '@playwright/test';
import { addPerson, open, pick } from '../../../tests/clients';
import { approve, change, send, sendBack } from '../../../tests/people';
import { expect, phone, readable, readableTabs, test } from '../../../tests/quiet';

const home = '/office/compliance';
const main = (page: Page) => page.locator('main');

test('a case is opened, gets notes and ends with a report and its receipt', async ({ page }) => {
  const client = await addPerson(page, 'Kidist');
  await open(page, `${home}/cases`);
  await readableTabs(page);
  await page.getByRole('tab', { name: 'Cases', exact: true }).click();
  await page.getByRole('link', { name: 'New case' }).click();
  await page.getByRole('button', { name: 'Send for approval', exact: true }).click();
  await expect(page.getByRole('combobox', { name: 'Client', exact: true })).toHaveAttribute('aria-invalid', 'true');
  await pick(page, /^Client$/, client.name);
  await page.getByLabel(/^Why/).fill('A neighbour called and said that the shop does not exist.');
  await readable(page);
  await change(page);
  await open(page, `${home}/cases`);
  await page.getByRole('tab', { name: 'Cases', exact: true }).click();
  await page.getByRole('row').filter({ hasText: client.name }).getByRole('link').first().click();
  await expect(page.getByText('the shop does not exist')).toBeVisible();
  await readableTabs(page);

  await page.getByRole('tab', { name: 'Notes and papers' }).click();
  await page.getByRole('textbox', { name: /^Note(?! for)/ }).fill('The branch went there. The shop is closed.');
  await page.getByRole('button', { name: 'Add note' }).click();
  await page.getByRole('tab', { name: 'History' }).click();
  await expect(page.getByRole('table', { name: 'History' })).toContainText('The shop is closed.');

  // A decision that was sent back is corrected and keeps every word.
  await page.getByRole('tab', { name: 'Decision' }).click();
  await page.getByRole('combobox', { name: /^Decision/ }).selectOption({ index: 5 });
  await page.getByLabel('Why').fill('Nobody could explain the money.');
  await page.getByRole('button', { name: 'Send for approval', exact: true }).click();
  await expect(page.getByLabel(/in words for the authority/)).toHaveAttribute('aria-invalid', 'true');
  await page.getByLabel(/in words for the authority/).fill('The client says that the money is from a shop.');
  await readable(page);
  const first = await send(page);
  await sendBack(first, 'Say that the shop is closed');
  await open(page, `/office/administration/to-check/${first}`);
  await page.getByRole('button', { name: 'Correct it' }).click();
  await page.getByLabel(/in words for the authority/).fill('The client says that the money is from a shop. The shop is closed.');
  await change(page);
  await page.reload();
  await page.getByRole('tab', { name: 'Receipt' }).click();
  await page.getByLabel(/^Receipt of/).fill('FIS-77');
  await readable(page);
  await change(page);
  await page.reload();
  await expect(main(page)).toContainText('receipt FIS-77');
  await expect(page.getByRole('tab', { name: 'Decision' })).toHaveCount(0);
  await readable(page);
});

test('a rule about payments and the days to answer change with a second person', async ({ page }) => {
  await open(page, `${home}/rules`);
  await page.getByRole('tab', { name: 'Payments' }).click();
  await readable(page);
  // Another screen size changes another rule at the same time.
  await page.getByRole('button', { name: phone() ? /^Change .*: .*slept/i : /^Change .*: .*small/i }).first().click();
  await page.getByLabel('Why it changes').fill('The board wants it');
  await page.getByLabel(/^(Within so many days|So many days)/).fill('9');
  await readable(page);
  const form = page.locator('form').filter({ hasText: 'Why it changes' });
  await change(page, form);
  await expect(page.getByRole('table', { name: 'Look afterwards' })).toContainText('9 days');
  const days = page.locator('form').filter({ hasText: 'To finish a case' });
  await days.getByLabel('To finish a case').fill('0');
  await days.getByRole('button', { name: 'Send for approval' }).click();
  await expect(days.getByLabel('To finish a case')).toHaveAttribute('aria-invalid', 'true');
});

test('ratios are worked out now, and a new one is written', async ({ page }) => {
  await open(page, `${home}/limits-and-ratios`);
  await expect(page.getByRole('table', { name: 'Ratios' })).toContainText('Cash and bank to savings');
  await readable(page);
  await page.getByRole('button', { name: 'Work out now' }).click();
  await expect(page.getByText('The day is still open')).toBeVisible();
  await page.getByRole('link', { name: 'New ratio' }).click();
  const name = `Cash to all assets ${Date.now()}`;
  await page.getByLabel(/^Name/).fill(name);
  await page.getByLabel(/^Limit/).fill('10');
  await page.getByLabel('Warning at').fill('5');
  await page.getByLabel('Where the limit stands').fill('Our own rule');
  const upper = page.getByRole('group', { name: 'Upper part' });
  const lower = page.getByRole('group', { name: 'Lower part' });
  await upper.getByRole('combobox', { name: /^Account/ }).fill('10100');
  await page.getByRole('option').filter({ hasText: '10100' }).first().click();
  await lower.getByRole('combobox', { name: /^Account/ }).fill('10000');
  await page.getByRole('option').filter({ hasText: '10000' }).first().click();
  await page.getByRole('button', { name: 'Send for approval', exact: true }).click();
  await expect(page.getByLabel('Warning at')).toHaveAttribute('aria-invalid', 'true');
  await page.getByLabel('Warning at').fill('12');
  await lower.getByRole('button', { name: 'Add a part' }).click();
  await readable(page);
  await lower.getByRole('button', { name: 'Remove part 2 of Lower part' }).click();
  const first = await send(page);
  await sendBack(first, 'Write a better name');
  await open(page, `/office/administration/to-check/${first}`);
  await page.getByRole('button', { name: 'Correct it' }).click();
  await expect(page.getByLabel(/^Name/)).toHaveValue(name);
  await page.getByLabel(/^Name/).fill(`${name} b`);
  await change(page);
  await open(page, `${home}/limits-and-ratios`);
  await page.getByRole('link', { name: `${name} b` }).click();
  await readableTabs(page);
});

test('a report for the authority is written down, made, checked, sent and corrected', async ({ page }) => {
  test.setTimeout(90_000);
  await open(page, `${home}/reports`);
  await readableTabs(page);
  await page.getByRole('link', { name: 'New report' }).click();
  const name = `Money of the week ${Date.now()}`;
  await page.getByLabel(/^Name/).fill(name);
  await page.getByLabel('How often').selectOption('Every week');
  await page.getByLabel('Days after the period').fill('3');
  await page.getByLabel('Remind before the last day').fill('1');
  await page.getByLabel('First period with this day').fill('2026-12-10');
  await page.getByLabel('Where the duty stands').fill('A test');
  await page.getByLabel('Come from').selectOption('Own lines');
  await page.getByLabel('File', { exact: true }).selectOption('CSV');
  for (const [n, code] of [[1, '10000'], [2, '10100']] as const) {
    if (n === 2) await page.getByRole('button', { name: 'Add a line' }).click();
    await page.getByLabel(`Text of line ${n}`).fill(`Line of ${code}`);
    await page.getByRole('group', { name: `Line ${n}`, exact: true }).getByRole('combobox', { name: /^Account/ }).fill(code);
    await page.getByRole('option').filter({ hasText: code }).first().click();
  }
  await page.getByLabel('All offices closed the books of the period').uncheck();
  await page.getByRole('button', { name: 'Add a question' }).click();
  await page.getByLabel(/^Question 1/).fill('Somebody compared the figures');
  await readable(page);
  await change(page);

  await open(page, `${home}/reports`);
  await page.getByLabel('Report', { exact: true }).selectOption(name);
  await page.getByRole('link', { name }).first().click();
  await readable(page);
  const makes = async () => {
    await page.getByRole('button', { name: 'Make the file' }).click();
    await expect(page.getByRole('table', { name: 'Checks' })).toBeVisible();
  };
  await makes();
  await expect(page.getByText('Nobody can approve it while a check says no')).toBeVisible();
  await readable(page);
  await page.getByLabel('Somebody compared the figures').check();
  await page.getByRole('button', { name: 'Make the file' }).click();
  await expect(page.getByRole('table', { name: 'Checks' })).not.toContainText('No');
  const got = page.waitForEvent('download');
  await page.getByRole('button', { name: /^Take out version/ }).first().click();
  expect((await got).suggestedFilename()).toContain('NOT APPROVED');
  await change(page);
  await page.reload();
  await page.getByLabel(/^Receipt of/).fill('NBE-1');
  await change(page);
  await page.reload();
  await expect(page.getByRole('table', { name: 'All versions' })).toContainText('NBE-1');

  // A correction is a new version, and the one that was sent stays.
  await page.getByLabel('Why it is corrected').fill('One payment was missing');
  await page.getByLabel('Somebody compared the figures').check();
  await makes();
  await approve(await send(page));
  await page.reload();
  const versions = page.getByRole('table', { name: 'All versions' });
  await expect(versions).toContainText('NBE-1');
  await expect(versions).toContainText('One payment was missing');
  await readable(page);
});
