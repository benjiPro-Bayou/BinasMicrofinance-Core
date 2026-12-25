import type { Browser, Page } from '@playwright/test';
import { newRequestNumber } from '@binas/api-client';
import { addPerson, branch, newBirthday, newFamily, newMobile, open, pick, picture } from '../../../tests/clients';
import { approve, change, put, second, send, sent } from '../../../tests/people';
import { expect, phone, readable, readableTabs, test } from '../../../tests/quiet';

const home = '/office/back-office/clients';
const next = (page: Page, name: string) => page.getByRole('button', { name: `Next: ${name}` }).click();
const step = (page: Page, name: string) => page.getByRole('list', { name: 'Steps' }).getByRole('button', { name }).click();

type New = { first: string; family: string; mobile: string; born: string; paper: string };
const somebody = (first: string): New => ({ first, family: newFamily(), mobile: newMobile(), born: newBirthday(), paper: `K-${newMobile()}` });

/** Both pictures are seen, and both sides of the paper are there. */
async function uploaded(page: Page) {
  for (const name of ['Photo', 'Signature']) await expect(page.getByRole('img', { name })).toBeVisible();
  await expect(page.getByRole('button', { name: /^Remove .*\.png$/ })).toHaveCount(2);
}

/** The form of a new client, up to the last step. */
async function fill(page: Page, who: New) {
  await open(page, `${home}/new`);
  await pick(page, 'Office of the client', 'Bole', /^Bole/);
  await page.getByLabel('First name').fill(who.first);
  await page.getByLabel('Last name').fill(who.family);
  await page.getByLabel('Date of birth').fill(who.born);
  await page.getByLabel('Gender').selectOption('Female');
  await page.getByLabel('Mobile number').fill(who.mobile);
  await next(page, 'Family');
  await page.getByRole('button', { name: 'Add a member of the family' }).click();
  await page.getByLabel('Full name').fill(`Bekele ${who.family}`);
  await page.getByLabel('Relationship').selectOption({ index: 1 });
  await next(page, 'Address');
  await page.getByLabel('Town or city').fill('Addis Ababa');
  await next(page, 'Identity and documents');
  // At the same time, as somebody does who does not wait for the first one.
  await page.getByLabel('Photo').setInputFiles(await picture(page, 'photo.png'));
  await page.getByLabel('Signature').setInputFiles(await picture(page, 'signature.png'));
  await page.getByLabel('Type of the paper').selectOption('Kebele ID');
  await page.getByLabel('Number', { exact: false }).fill(who.paper);
  await page.getByLabel('Valid until').fill('2029-05-01');
  await page.getByLabel('Front and back').setInputFiles([await picture(page, 'front.png'), await picture(page, 'back.png')]);
  await uploaded(page);
}

/** The second administrator sends the request back. */
async function sendBack(browser: Browser, id: string, reason: string) {
  const other = await (await browser.newContext({ storageState: second() })).newPage();
  await open(other, `/office/back-office/to-check/${id}`);
  await other.getByLabel('Reason, for reject and send back').fill(reason);
  await other.getByRole('button', { name: 'Send back' }).click();
  await expect(other.getByText('Sent back', { exact: true }).first()).toBeVisible();
  await other.context().close();
}

test('a person becomes a client step by step', async ({ page, browser }) => {
  test.slow();
  const who = somebody('Almaz');
  await fill(page, who);
  await readable(page);
  await next(page, 'Review');
  await expect(page.getByText('Checked by the system')).toBeVisible();
  await readable(page);
  await page.getByLabel('Note for the second person').fill('Came to the counter with the papers');
  const id = await send(page);

  // The second person sees the pictures and what is written on the papers.
  const other = await (await browser.newContext({ storageState: second() })).newPage();
  await open(other, `/office/back-office/to-check/${id}`);
  await expect(other.getByText('Came to the counter with the papers')).toBeVisible();
  await expect(other.getByLabel('What changes').getByText(who.family).first()).toBeVisible();
  await readable(other);
  await other.getByRole('button', { name: 'Approve', exact: true }).click();
  await expect(other.getByText('Approved', { exact: true }).first()).toBeVisible();
  await other.context().close();

  // The list finds the client by the phone.
  await open(page, home);
  await page.getByRole('searchbox', { name: 'Name, number, phone or paper' }).fill(who.mobile);
  await expect(page.getByLabel('Clients', { exact: true }).locator('tbody tr')).toHaveCount(1);
  await page.getByRole('link', { name: new RegExp(who.family) }).click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText(`${who.first} ${who.family}`);
  await expect(page.getByText('Active', { exact: true }).first()).toBeVisible();
  const photo = page.getByRole('img', { name: `Photo of ${who.first} ${who.family}` });
  await expect(photo).toBeVisible();
  expect(await photo.evaluate((i: HTMLImageElement) => i.naturalWidth)).toBeGreaterThan(0);

  // Phone and paper numbers are hidden until somebody asks.
  const full = `+251${who.mobile.slice(1)}`;
  await expect(page.getByText(full)).toHaveCount(0);
  await page.getByRole('button', { name: 'Show all digits' }).click();
  await expect(page.getByText(full)).toBeVisible();
  await expect(page.getByText(who.paper)).toBeVisible();
  await expect(page.getByText('The audit trail keeps that you looked at these numbers.')).toBeVisible();
  await page.getByRole('tab', { name: 'History' }).click();
  await expect(page.locator('summary').first()).toBeVisible();
  await readableTabs(page);
});

test('the same person is found before there is a second record', async ({ page }) => {
  const born_on = newBirthday();
  const there = await addPerson(page, 'Tigist', undefined, { born_on });
  const who = { ...somebody('Tigist'), family: there.name.split(' ')[1]!, born: born_on };
  await fill(page, who);
  await next(page, 'Review');
  const alike = page.getByRole('table', { name: 'Clients who may be the same' });
  await expect(alike.locator('tbody tr')).toHaveCount(1);
  await expect(alike).toContainText(there.name);
  await expect(page.getByRole('button', { name: 'Send for approval' })).toBeDisabled();
  await page.getByRole('checkbox', { name: /is somebody else$/ }).check();
  await change(page);
});

test('a form is kept, goes on another day, is sent back and corrected', async ({ page, browser }) => {
  test.slow();
  const who = somebody('Helen');
  await fill(page, who);
  await page.getByRole('button', { name: 'Save and go on later' }).click();
  await expect(page.getByText(/^Kept\. You find it on the list of clients/)).toBeVisible();
  await open(page, home);
  await page.getByRole('link', { name: `${who.first} ${who.family}` }).click();
  await step(page, 'Identity and documents');
  await uploaded(page);
  await step(page, 'Review');
  const id = await send(page);
  await open(page, home);
  await expect(page.getByRole('link', { name: `${who.first} ${who.family}` })).toHaveCount(0); // the kept form is gone, the client is not there yet

  await sendBack(browser, id, 'The street is missing');
  await open(page, `/office/back-office/to-check/${id}`);
  await page.getByRole('button', { name: 'Correct it' }).click();
  await expect(page.getByText('You are correcting')).toBeVisible();
  await step(page, 'Address');
  await page.getByLabel('Street and house').fill('Lake road 4');
  await step(page, 'Identity and documents');
  await uploaded(page);
  await step(page, 'Review');
  await change(page);
  await open(page, home);
  await page.getByRole('searchbox', { name: 'Name, number, phone or paper' }).fill(who.paper);
  await page.getByRole('link', { name: new RegExp(who.family) }).click();
  await page.getByRole('tab', { name: /^Address/ }).click();
  await expect(page.getByText('Lake road 4')).toBeVisible();
});

test('the data of a client change, and a saved number is never shown whole', async ({ page }) => {
  const { id, name, mobile } = await addPerson(page, 'Meron');
  await open(page, `${home}/${id}`);
  await page.getByRole('link', { name: 'Change the data' }).click();
  await expect(page.getByText(/^Saved: .*Leave it empty to keep it\.$/)).toBeVisible();
  await expect(page.locator('main')).not.toContainText(mobile.slice(1));
  await page.getByLabel('Marital status').selectOption('Married');
  await page.getByLabel('Middle name').fill('Abebe');
  await readable(page);
  await change(page);
  await open(page, `${home}/${id}`);
  await expect(page.getByRole('heading', { level: 1 })).toHaveText(name.replace(' ', ' Abebe '));
  await expect(page.getByText('Married')).toBeVisible();
  await page.getByRole('button', { name: 'Show all digits' }).click();
  await expect(page.getByText(`+251${mobile.slice(1)}`)).toBeVisible(); // it stayed
});

test('papers, securities, surveys and notes belong to a client', async ({ page }) => {
  test.slow();
  const { id, mobile } = await addPerson(page, 'Hana');
  const own = mobile.slice(2);
  const gold = { quality: '21 carat', unit: 'gram', currency: 'ETB', price: '9200', share: '80' };
  const poor = { key: `home_${own}`, country: 'Ethiopia', questions: [{ question: 'What fuel do you cook with?', answers: [{ answer: 'Electricity', score: 40 }, { answer: 'Wood', score: 0 }] }], readings: [{ from: 0, reading: 'Poor' }, { from: 40, reading: 'Improving' }] };
  for (const [path, name, content, sample] of [['/risk-rules/collateral_type', `Gold ${own}`, gold, { quantity: '10' }], ['/forms/survey', `Home ${own}`, poor, undefined]] as const) {
    let tested;
    if (sample) {
      const answer = await page.request.post(`/v1${path}/try`, { data: { content, sample }, headers: { 'Request-Number': newRequestNumber(), Origin: 'http://127.0.0.1:3101' } });
      tested = { sample, result: await answer.json() as unknown };
    }
    await put(page, `${path}/${newRequestNumber()}`, { name, status: 'active', content, version: 0, tested });
  }
  const at = `${home}/${id}`;

  await open(page, at, 'Papers');
  await page.getByRole('button', { name: 'New photo' }).click();
  await page.getByLabel('Photo').setInputFiles(await picture(page, 'photo.png'));
  await change(page);
  await open(page, at, 'Papers');
  await page.getByRole('button', { name: 'Add a paper' }).click();
  await page.getByLabel('Type of the paper').selectOption('Kebele ID');
  const number = `P-${newMobile()}`;
  await page.getByRole('textbox', { name: /^Number/ }).fill(number);
  await page.getByLabel('Front and back').setInputFiles(await picture(page, 'front.png'));
  await change(page);
  await open(page, at, 'Papers');
  await expect(page.getByRole('table', { name: 'Papers' })).toContainText('Kebele ID');
  await expect(page.locator('main')).not.toContainText(number);

  await open(page, at, 'Securities');
  await page.getByRole('button', { name: 'Add a security' }).click();
  await page.getByLabel('Type').selectOption({ label: `Gold ${own}, 21 carat` });
  await page.getByLabel('What it is').fill('Gold chain');
  await page.getByLabel(/^Quantity/).fill('12.5');
  await change(page);
  await open(page, at, 'Securities');
  const chain = page.getByRole('table', { name: 'Securities' }).getByRole('row').filter({ hasText: 'Gold chain' });
  await expect(chain).toContainText('115,000.00');
  await expect(chain).toContainText('92,000.00');

  await open(page, at, 'Surveys');
  await page.getByLabel('Take a survey').selectOption({ label: `Home ${own}` });
  await expect(page.getByText('Every question needs an answer.')).toBeVisible();
  await page.getByLabel('What fuel do you cook with?').selectOption({ label: 'Electricity' });
  await change(page);
  await open(page, at, 'Surveys');
  await expect(page.getByRole('table', { name: 'Surveys' })).toContainText('Improving');

  await open(page, at, 'Notes');
  await page.getByLabel('Text').fill('Visited at the market. The stand is well kept.');
  await change(page);
  await open(page, at, 'Notes');
  await expect(page.getByText('The stand is well kept.')).toBeVisible();
  await readableTabs(page);
});

test('somebody looks after a client, the risk is set, and the client leaves and comes back', async ({ page }) => {
  test.slow();
  const { id } = await addPerson(page, 'Ruth');
  const officer = newFamily();
  await put(page, `/employees/${newRequestNumber()}`, { version: 0, first_name: 'Selam', last_name: officer, office_id: await branch(page), loan_officer: true, joined_on: '2020-01-01', status: 'active' });
  const act = async (name: string) => { await open(page, `${home}/${id}`, 'Actions'); await page.getByRole('button', { name, exact: true }).click(); };
  await act('Who looks after');
  await pick(page, 'Member of staff', officer, new RegExp(officer));
  await change(page);
  await act('Set the risk');
  await page.getByRole('combobox', { name: 'Risk' }).selectOption('High');
  await page.getByLabel('Reason').fill('Deals with much cash from abroad');
  await change(page);
  await act('Checked again');
  await page.getByLabel('What was checked').fill('Visited the shop, same phone');
  await change(page);
  await open(page, `${home}/${id}`);
  await expect(page.getByText(`Selam ${officer}`).first()).toBeVisible();
  await expect(page.getByText('Set by hand')).toBeVisible();

  await act('Close');
  await page.getByLabel('Reason').selectOption({ index: 1 });
  await change(page);
  await open(page, `${home}/${id}`);
  await expect(page.getByText('Closed', { exact: true }).first()).toBeVisible();
  await act('Open again');
  await page.getByLabel('Reason').fill('Came back to save');
  await change(page);
  await open(page, `${home}/${id}`);
  await expect(page.getByText('Active', { exact: true }).first()).toBeVisible();
});

test('two records of one person are joined', async ({ page }) => {
  const stays = await addPerson(page, 'Kidane'), ends = await addPerson(page, 'Kidan');
  await open(page, `${home}/${ends.id}`, 'Actions');
  await page.getByRole('button', { name: 'Join two records' }).click();
  await pick(page, 'Record that stays', stays.mobile, new RegExp(stays.name));
  await page.getByLabel('Reason').fill('Registered twice');
  await change(page);
  await open(page, `${home}/${ends.id}`);
  await page.getByText(/^This record was joined with/).getByRole('link', { name: stays.name }).click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText(stays.name);
  await expect(page.getByText('Joined with')).toBeVisible();
});

test('a company comes with its owners', async ({ page }) => {
  test.slow();
  const owner = await addPerson(page, 'Samuel');
  const name = `${newFamily()} Bakery`;
  await open(page, `${home}/new`);
  await pick(page, 'Office of the client', 'Bole', /^Bole/);
  await page.getByRole('button', { name: 'Company', exact: true }).click();
  await page.getByLabel('Name of the company').fill(name);
  await page.getByLabel('Legal form').selectOption({ index: 1 });
  await page.getByLabel('Business line').selectOption({ index: 1 });
  await page.getByLabel('Founded on').fill('2018-03-01');
  await page.getByLabel('Mobile number').fill(newMobile());
  await next(page, 'Owners');
  await page.getByRole('button', { name: 'Add an owner' }).click();
  await pick(page, 'Is a client already', owner.mobile, new RegExp(owner.name));
  await expect(page.getByLabel('Full name')).toHaveValue(owner.name);
  await page.getByLabel('Share in percent').fill('100');
  await next(page, 'Address');
  await page.getByLabel('Town or city').fill('Adama');
  await next(page, 'Identity and documents');
  await page.getByLabel('Type of the paper').selectOption('Tax number');
  await page.getByRole('textbox', { name: /^Number/ }).fill(newMobile().padStart(10, '0'));
  await page.getByLabel('Front and back').setInputFiles(await picture(page, 'tax.png'));
  await next(page, 'Review');
  await change(page);
  await open(page, home);
  await page.getByRole('searchbox', { name: 'Name, number, phone or paper' }).fill(name);
  await page.getByRole('link', { name }).click();
  await page.getByRole('tab', { name: /owners/i }).click();
  await expect(page.getByRole('table', { name: 'Real owners' }).getByRole('link', { name: owner.name })).toBeVisible();
  await expect(page.getByRole('table', { name: 'Real owners' })).toContainText('100%');
});

test('the search on top finds a client by name, phone and number', async ({ page }) => {
  const { id, name, mobile } = await addPerson(page, 'Lemlem');
  await open(page, `${home}/${id}`);
  const number = await page.locator('.num').first().innerText();
  for (const words of [name, mobile, number]) {
    await open(page, '/office/accounting');
    if (phone()) await page.getByRole('button', { name: 'Search', exact: true }).click();
    const box = page.getByRole('combobox', { name: 'Search clients, accounts and the menu' });
    await box.fill(words);
    await expect(page.getByRole('option', { name: new RegExp(name) })).toBeVisible();
    await box.press('ArrowDown');
    await box.press('Enter');
    await expect(page).toHaveURL(new RegExp(`${id}$`));
  }
});
