import { newRequestNumber } from '@binas/api-client';
import { get } from '../../../tests/accounts';
import { addPerson, branch, open, pick } from '../../../tests/clients';
import { closeDrawer, openDrawer } from '../../../tests/counter';
import { runs } from '../../../tests/loans';
import { put, second } from '../../../tests/people';
import { expect, readable, test } from '../../../tests/quiet';

const sheets = '/office/back-office/collection-sheets';

// The second administrator collects, and the first one is the teller.
test('a loan officer collects from a group, and the teller counts the cash', async ({ page, browser }, info) => {
  test.setTimeout(120_000);
  const { loan, almaz, account } = await runs(page);
  const [eden, sara] = [await addPerson(page, 'Eden'), await addPerson(page, 'Sara')];
  const office = { id: await branch(page) };
  const group = newRequestNumber();
  const name = `Selam ${almaz.name.split(' ')[1]}`;
  await put(page, `/groups/${group}`, { version: 0, kind: 'group', name, office_id: office.id, members: [almaz.id, eden.id, sara.id] });
  await openDrawer(page, office, 10);
  const { viewport, isMobile, hasTouch } = info.project.use;
  const officer = await browser.newContext({ storageState: second(), baseURL: 'http://127.0.0.1:3101', viewport, isMobile, hasTouch });
  const his = await officer.newPage();

  // On the day of the first payment that one is due. The empty sheet is printed before.
  await open(his, sheets);
  await readable(his);
  await his.getByRole('link', { name: 'New sheet' }).click();
  await pick(his, 'Group', name);
  const { next_on, next_amount, number } = (await get<{ loan: { next_on: string; next_amount: string; number: string } }>(page, `/loans/${loan}`)).loan;
  const shown = Number(next_amount).toLocaleString('en', { minimumFractionDigits: 2 });
  await his.getByLabel(/^Day/).fill(next_on);
  await expect(his.getByRole('table', { name: 'Empty sheet' })).toContainText(shown);
  await expect(his.getByRole('button', { name: 'Print' })).toBeVisible();
  await readable(his);

  // Today, with one who is absent and an amount that is too high at first.
  const { business_date } = await get<{ business_date: string }>(page, '/system');
  await his.getByLabel(/^Day/).fill(business_date);
  const forLoan = his.getByLabel(`Paid by ${almaz.name} for ${number}`);
  await forLoan.fill('90,000');
  await his.getByLabel(new RegExp(`^Paid by ${almaz.name} for (?!${number})`)).fill('150.50');
  await his.getByLabel(`How ${sara.name} came`).selectOption('Absent');
  const hand = his.getByRole('button', { name: 'Hand over to the teller' });
  await hand.click();
  await expect(his.getByText('This payment can be at most')).toBeVisible();
  await forLoan.fill('1,000');
  await expect(his.getByText('ETB 1,150.50').first()).toBeVisible();
  await readable(his);
  await hand.click();
  await expect(his.getByRole('heading', { level: 1, name })).toBeVisible();
  await expect(his.getByText('Bring the cash to a teller.')).toBeVisible();
  await expect(his.getByRole('table', { name: 'Payments' })).toContainText('Absent');
  await readable(his);

  // The teller finds less cash and gives the sheet back.
  await open(page, '/branch/teller/collection-sheets');
  await page.getByRole('link', { name }).click();
  const cash = page.getByLabel('Cash that you counted');
  await cash.fill('1,150');
  await expect(page.getByText('This is not what the sheet says')).toBeVisible();
  await readable(page);
  await page.getByRole('button', { name: 'Give the sheet back' }).click();
  await page.getByLabel('Reason').fill('50 cents are missing');
  await page.getByRole('button', { name: 'Give it back' }).click();
  await expect(page.getByText('Given back', { exact: true })).toBeVisible();

  // The officer corrects it.
  await his.reload();
  await expect(his.getByText('The teller gave this sheet back: 50 cents are missing')).toBeVisible();
  await his.getByRole('button', { name: 'Change', exact: true }).click();
  await expect(his.getByLabel(`How ${sara.name} came`)).toHaveValue('absent');
  await his.getByLabel(new RegExp(`^Paid by ${almaz.name} for (?!${number})`)).fill('150');
  await readable(his);
  await hand.click();
  await expect(his.getByText('Bring the cash to a teller.')).toBeVisible();

  // All of it is booked, and every amount leads to its receipt.
  await page.reload();
  await cash.fill('1,150');
  await page.getByRole('button', { name: 'Take the cash and book it' }).click();
  await expect(page.getByText('ETB 1,150.00 was counted')).toBeVisible();
  await readable(page);
  expect((await get<{ account: { balance: string } }>(page, `/accounts/${account.id}`)).account.balance).toBe('20250.00');
  await page.getByRole('table', { name: 'Payments' }).getByRole('link', { name: '1,000.00' }).click();
  await expect(page.getByText(/^Collection sheet of /)).toBeVisible();
  await open(his, `/office/back-office/groups/${group}`, 'Meetings');
  await expect(his.getByRole('table', { name: 'Meetings that took place' })).toContainText('1');
  await expect(his.getByRole('link', { name: 'Collection sheet' })).toHaveAttribute('href', new RegExp(group));

  // A sheet that was written by mistake.
  await his.getByRole('link', { name: 'Collection sheet' }).click();
  await his.getByLabel(`Paid by ${almaz.name} for ${number}`).fill('10');
  await hand.click();
  await his.getByRole('button', { name: 'Give up' }).click();
  await his.getByLabel('Reason').fill('Written twice');
  await his.getByRole('button', { name: 'Give it up' }).click();
  await expect(his.getByText('Given up', { exact: true })).toBeVisible();
  await officer.close();
  await closeDrawer(page);
});
