import type { Browser, Page } from '@playwright/test';
import { newRequestNumber } from '@binas/api-client';
import { addPerson, newFamily, open, pick, picture } from '../../../tests/clients';
import { lends } from '../../../tests/loans';
import { approve, change, put, second, send } from '../../../tests/people';
import { expect, readableTabs, test } from '../../../tests/quiet';

const home = '/office/back-office/loan-applications';
const get = async <T>(page: Page, path: string) => await (await page.request.get(`/v1${path}`)).json() as T;
const figure = (page: Page, name: string) => page.locator('.figures > div', { hasText: name });

const next = (page: Page, name: string) => page.getByRole('button', { name: `Next: ${name}` }).click();
const at = (page: Page) => new URL(page.url()).pathname;
async function act(page: Page, path: string, name: string) {
  await open(page, path, 'Actions');
  await page.getByRole('button', { name, exact: true }).click();
}

/** The second administrator sends the request back, and the first one opens it to correct it. */
async function correctIt(page: Page, browser: Browser, id: string, reason: string, loan = false) {
  const other = await (await browser.newContext({ storageState: second() })).newPage();
  await open(other, `/office/back-office/to-check/${id}`);
  if (loan) await expect(other.getByRole('link', { name: 'The checks and payments' })).toBeVisible();
  await other.getByLabel('Reason, for reject and send back').fill(reason);
  await other.getByRole('button', { name: 'Send back' }).click();
  await expect(other.getByText('Sent back', { exact: true }).first()).toBeVisible();
  await other.context().close();
  await open(page, `/office/back-office/to-check/${id}`);
  await page.getByRole('button', { name: 'Correct it' }).click();
  await expect(page.getByText(reason).first()).toBeVisible();
}

test('a loan goes from the first talk to the yes of the client', async ({ page, browser }) => {
  test.slow();
  const l = await lends(page, { bureau_check: true });
  const { business_date: today } = await get<{ business_date: string }>(page, '/jobs');
  const almaz = await addPerson(page, 'Almaz'), hana = await addPerson(page, 'Hana');
  await open(page, home);
  await page.getByRole('link', { name: 'New application' }).click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('New loan application');
  await pick(page, /^Client$/, almaz.name);
  await page.getByLabel('Product').selectOption({ label: `${l.product}, ETB` });
  await pick(page, 'Loan officer', l.officerName);
  await next(page, 'Amount and income');
  // An amount outside the product: the check says so, and one button leads to the field.
  await page.getByLabel(/^Amount/).fill('900,000');
  await page.getByLabel('Income a month').fill('10,000');
  await page.getByLabel('Expenses a month').fill('4,000');
  await page.getByRole('button', { name: /Check and send/ }).click();
  await page.getByRole('button', { name: 'Go to the field' }).click();
  await expect(page.getByLabel(/^Amount/)).toHaveAccessibleDescription(/500,?000/);
  await page.getByLabel(/^Amount/).fill('40,000');
  // The bureau is asked only after the client said yes.
  await page.getByLabel('Client allows the credit bureau on').fill(today);
  await page.getByLabel('Credit bureau answered on').fill(today);
  await page.getByLabel('Answer of the credit bureau').fill('One loan, paid well');
  await next(page, 'Guarantors and security');
  await page.getByRole('button', { name: 'Add a guarantor' }).click();
  await pick(page, /^Guarantor$/, hana.name);
  await page.getByLabel('Guarantees').fill('10,000');
  await page.getByLabel('Relationship').selectOption({ index: 1 });
  await page.getByLabel('Answer of the guarantor').selectOption('Said yes');
  await next(page, 'Papers');
  await page.getByLabel('Papers of this application').setInputFiles(await picture(page, 'licence.png'));
  await page.getByLabel('Note', { exact: true }).fill('Sells vegetables');
  await next(page, 'Check and send');
  await expect(figure(page, 'Who decides')).toContainText('One person');
  await expect(page.getByRole('table', { name: 'Payments' }).locator('tbody tr')).toHaveCount(12);
  await page.getByRole('button', { name: /checks? that (is|are) fine/ }).click();
  await expect(page.getByRole('table', { name: 'Checks' })).toContainText('36.67% of the income');
  await change(page);

  await open(page, home);
  await page.getByRole('searchbox').fill(almaz.name);
  await page.getByRole('link', { name: almaz.name }).click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText(almaz.name);
  const path = at(page);
  await expect(page.getByRole('table', { name: 'Credit bureau' })).toContainText('One loan, paid well');
  await readableTabs(page);

  await act(page, path, 'Stage and who works on it');
  await page.getByLabel('Stage', { exact: false }).first().selectOption('Checks and decision');
  await change(page);
  await act(page, path, 'Ask for the decision');
  await page.getByLabel(`Amount for ${almaz.name}`).fill('35,000');
  await correctIt(page, browser, await send(page), 'A little less', true);
  await expect(page.getByLabel(`Amount for ${almaz.name}`)).toHaveValue(/^35,?000/);
  await page.getByLabel(`Amount for ${almaz.name}`).fill('30,000');
  await page.getByLabel('Condition').fill('Bring the licence of the shop');
  await change(page);
  await open(page, path);
  await expect(figure(page, 'Approved')).toContainText('30,000.00');
  await expect(page.getByText('Bring the licence of the shop')).toBeVisible();

  await page.getByRole('link', { name: 'Facts sheet' }).click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText(`Loan facts for ${almaz.name}`);
  await expect(page.getByRole('table', { name: 'All payments' }).locator('tbody tr')).toHaveCount(12);
  const sheet = at(page);
  await readableTabs(page);
  await page.getByLabel('Signed sheet').setInputFiles(await picture(page, 'signed.png'));
  await change(page);
  await open(page, sheet);
  await expect(page.getByText(`${almaz.name} accepted on`)).toBeVisible();
  await open(page, path);
  await expect(page.getByText('Ready to pay out')).toBeVisible();
  await expect(page.getByRole('link', { name: 'Change', exact: true })).toHaveCount(0);
});

test('a group gets a loan for each member who wants one', async ({ page, browser }) => {
  test.slow();
  const l = await lends(page);
  const family = newFamily();
  const members = [];
  for (const first of ['Abel', 'Betty', 'Caleb']) members.push(await addPerson(page, first, family));
  const group = `Savers ${family}`;
  await put(page, `/groups/${newRequestNumber()}`, { version: 0, kind: 'group', name: group, office_id: l.office_id, members: members.map((m) => m.id), roles: [] });
  await open(page, `${home}/new`);
  await page.getByRole('button', { name: 'Group', exact: true }).click();
  await pick(page, /^Group$/, group);
  await page.getByLabel('Product').selectOption({ label: `${l.product}, ETB` });
  await pick(page, 'Loan officer', l.officerName);
  await next(page, 'Amount and income');
  await page.getByLabel(`Caleb ${family} takes a loan`).uncheck();
  for (const first of ['Abel', 'Betty']) {
    const one = page.getByRole('group', { name: `${first} ${family}` });
    await one.getByLabel(/^Amount/).fill('20,000');
    await one.getByLabel('Income a month').fill('12,000');
  }
  await page.getByRole('button', { name: /Check and send/ }).click();
  await expect(figure(page, 'In all')).toContainText('40,000.00');
  await correctIt(page, browser, await send(page), 'The interest is wrong');
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('New loan application');
  await page.getByRole('button', { name: /Amount and income/ }).first().click();
  await expect(page.getByLabel(`Abel ${family} takes a loan`)).toBeChecked();
  await page.getByLabel('Interest % a year').fill('20');
  await page.getByRole('button', { name: /Check and send/ }).click();
  await expect(figure(page, 'In all')).toContainText('40,000.00');
  await approve(await send(page));
  await open(page, home);
  await page.getByRole('searchbox').fill(group);
  await page.getByRole('link', { name: group }).click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText(group);
  const path = at(page);

  // What is there comes back into the form.
  await page.getByRole('link', { name: 'Change', exact: true }).click();
  await page.getByRole('button', { name: /Amount and income/ }).first().click();
  await expect(page.getByLabel(`Caleb ${family} takes a loan`)).not.toBeChecked();
  await page.getByRole('group', { name: `Betty ${family}` }).getByLabel(/^Amount/).fill('25,000');
  await page.getByRole('button', { name: /Check and send/ }).click();
  await expect(figure(page, 'In all')).toContainText('45,000.00');
  await change(page);
  await act(page, path, 'Reject or withdraw');
  await page.getByLabel('Who does not want it').selectOption('The client withdraws it');
  await page.getByLabel('Reason').fill('They found other money');
  await change(page);
  await open(page, path);
  await expect(page.getByText('Withdrawn: They found other money')).toBeVisible();
});

test('connected clients count as one borrower, and the limits are on one page', async ({ page }) => {
  const [almaz, dawit] = [await addPerson(page, 'Almaz'), await addPerson(page, 'Dawit')];
  await open(page, home, 'Connected clients');
  await pick(page, /^Client$/, almaz.name);
  await page.getByRole('button', { name: 'Add a connection' }).click();
  await page.getByLabel('Why').first().selectOption('The same owner');
  await pick(page, 'Connected with', dawit.name);
  await change(page);
  await open(page, home, 'Connected clients');
  await pick(page, /^Client$/, dawit.name);
  await expect(page.getByText(`One borrower for the limits: ${dawit.name}, ${almaz.name}.`)).toBeVisible();
  await readableTabs(page);
  await page.getByRole('tab', { name: 'Lending limits' }).click();
  await expect(page.getByRole('table', { name: 'Lending limits' })).toContainText('Connected clients together');
  await expect(page.getByLabel('Days to accept')).toHaveValue('14');
});
