import { readFile } from 'node:fs/promises';
import { newFamily, newMobile, open } from '../../../tests/clients';
import { change } from '../../../tests/people';
import { expect, phone, readable, test } from '../../../tests/quiet';

const home = '/office/administration/all-organization/bulk-import';
const upload = async (page: import('@playwright/test').Page, name: string, text: string) => {
  await page.getByLabel('Excel or CSV file').setInputFiles({ name, mimeType: 'text/csv', buffer: Buffer.from(text) });
  await page.getByRole('button', { name: 'Upload', exact: true }).click();
};

test('staff from an old system: every row is tried, and the good ones are added', async ({ page }) => {
  const own = phone() ? 'P' : 'C';
  await page.goto('/office/administration/all-organization');
  await page.getByRole('link', { name: 'Bulk import' }).click();
  await expect(page.getByRole('heading', { name: 'Bulk import' })).toBeVisible(); // the page before has a link Employees too
  await page.getByRole('main').getByRole('link', { name: /^Employees/ }).click();
  await expect(page.getByRole('heading', { name: 'Import: employees' })).toBeVisible();
  const download = page.waitForEvent('download');
  await page.getByRole('button', { name: 'Template as CSV' }).click();
  const template = await download;
  expect(template.suggestedFilename()).toBe('employees.csv');
  expect(await readFile(await template.path(), 'utf8')).toContain('First name');

  await page.getByRole('button', { name: 'Upload', exact: true }).click();
  await expect(page.getByText('Choose a file.')).toBeVisible();
  await upload(page, 'wrong.csv', 'Code,First name\nX,Y\n');
  await expect(page.getByText(/^These columns are missing: Last name, Office, First day/)).toBeVisible();
  await upload(page, 'staff.csv', `Code,First name,Last name,Office,First day,Shoes\nIM-${own}1,Lidya,Import${own},HO,2021-05-01,41\nIM-${own}2,Yonas,Import${own},NOWHERE,2021-05-01,43\n`);
  await expect(page.getByText('Tried, nothing added yet')).toBeVisible();
  await expect(page.getByText('There is no office with the code NOWHERE')).toBeVisible();
  await expect(page.getByText('Shoes')).toBeVisible();
  await readable(page);

  await page.getByRole('button', { name: 'Send for approval' }).click();
  await expect(page.getByText('Fill in this field')).toBeVisible();
  await page.getByLabel('Records in the old system').fill('3');
  await expect(page.getByText('The file and the old system are not equal.')).toBeVisible();
  await page.getByLabel('Records in the old system').fill('2');
  await change(page);
  await expect(page.getByText('Completed')).toBeVisible({ timeout: 15_000 });
  await expect(page.getByLabel('Comparison').getByText('Not equal')).toBeVisible();
  const result = page.waitForEvent('download');
  await page.getByRole('link', { name: 'Only the rows with an error' }).click();
  const file = await result;
  expect(file.suggestedFilename()).toBe('staff-result.csv');
  const text = await readFile(await file.path(), 'utf8');
  expect(text).toContain('Yonas');
  expect(text).not.toContain('Lidya');
  await page.goto('/office/administration/employees');
  await page.getByRole('searchbox').fill(`Import${own}`);
  await expect(page.getByText(`Lidya Import${own}`)).toBeVisible();
});

test('opening balances show the old system, the file and this system', async ({ page }) => {
  test.skip(phone(), 'an office has its opening balances once');
  await page.goto('/office/accounting/chart-of-accounts');
  await page.goto(`${home}/opening_balances`);
  await upload(page, 'balances.csv', 'Office,Date,Currency,Account,Debit,Credit\nHO,2026-12-01,ETB,10200,"250,000.00",\nHO,2026-12-01,ETB,10100,50000,\nHO,2026-12-01,ETB,32900,,300000\n');
  await expect(page.getByText('Tried, nothing added yet')).toBeVisible();
  await page.getByLabel('Records in the old system').fill('1');
  await page.getByLabel('Debit ETB in the old system').fill('300,000.00');
  await page.getByLabel('Credit ETB in the old system').fill('300000');
  await change(page);
  await expect(page.getByText('Completed')).toBeVisible({ timeout: 15_000 });
  await expect(page.getByLabel('Comparison').getByText('Equal', { exact: true })).toHaveCount(3);
  await page.goto(home);
  await expect(page.getByLabel('Uploaded files').getByRole('link', { name: 'balances.csv' })).toBeVisible();
});

test('old clients, their groups and the members come from files', async ({ page }) => {
  test.slow();
  const own = `${phone() ? 'P' : 'C'}${Date.now() % 1_000_000}`, family = newFamily();
  const load = async (kind: string, text: string, counts: Record<string, string>) => {
    await page.goto(`${home}/${kind}`);
    await upload(page, `${kind}.csv`, text);
    await expect(page.getByText('Tried, nothing added yet')).toBeVisible({ timeout: 15_000 });
    for (const [name, count] of Object.entries(counts)) await page.getByLabel(`${name} in the old system`).fill(count);
    await change(page);
    await expect(page.getByText('Completed')).toBeVisible({ timeout: 15_000 });
    await expect(page.getByLabel('Comparison').getByText('Equal', { exact: true })).toHaveCount(Object.keys(counts).length);
  };
  const person = (n: number, first: string) => `O-${own}-${n},BLE,${first},${family},19${60 + n}-04-11,Female,${newMobile()},2019-05-20`;
  await load('persons', ['Number,Office,First name,Last name,Born on,Gender,Mobile,Since', person(1, 'Zewdu'), person(2, 'Wubit'), person(3, 'Genet')].join('\n'), { Persons: '3' });
  await load('groups', `Number,Kind,Name,Office,Since\nG-${own},group,Old friends ${family},BLE,2019-06-01\n`, { 'Centers and groups': '1' });
  await load('members', `Group,Client,Since,Role\nG-${own},O-${own}-1,2019-06-01,Leader\nG-${own},O-${own}-2,2019-06-01,\n`, { Groups: '1', Members: '2' });

  // The number of the old system still finds the client.
  await open(page, '/office/back-office/clients');
  await page.getByRole('searchbox', { name: 'Name, number, phone or paper' }).fill(`O-${own}-1`);
  await page.getByRole('link', { name: `Zewdu ${family}` }).click();
  await expect(page.getByRole('table', { name: 'Groups' })).toContainText(`Old friends ${family}`);
});
