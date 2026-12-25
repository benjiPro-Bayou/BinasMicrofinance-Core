import { addAccount, addSavings } from '../../../tests/accounts';
import { addPerson, open, picture, pick } from '../../../tests/clients';
import { runs } from '../../../tests/loans';
import { approve, change, send, sendBack } from '../../../tests/people';
import { expect, readable, readableTabs, test } from '../../../tests/quiet';

const home = '/office/back-office/deaths';

test('a client dies: the savings pay the loan, the family gets the rest', async ({ page }) => {
  test.slow();
  const { almaz, account, loan } = await runs(page);
  const son = await addPerson(page, 'Dawit');
  const heir = await addAccount(page, son.id, await addSavings(page, `Family savings ${Date.now()}`));
  const { business_date: today } = await (await page.request.get('/v1/jobs')).json() as { business_date: string };

  await open(page, `/office/back-office/clients/${almaz.id}`, 'Actions');
  await page.getByRole('button', { name: 'The client died' }).click();
  await page.getByRole('link', { name: 'Go on' }).click();
  await expect(page.getByRole('combobox', { name: 'Client', exact: true })).toHaveValue(almaz.name);
  await page.getByRole('button', { name: 'Send for approval' }).click();
  await expect(page.getByLabel('Died on')).toHaveAttribute('aria-invalid', 'true');
  await page.getByLabel('Died on').fill(today);
  await page.getByLabel('Paper about the death').setInputFiles(await picture(page, 'death.png'));
  await expect(page.getByRole('button', { name: 'death.png', exact: true })).toBeVisible();
  await page.getByLabel('Who told us').fill('The son');
  await page.getByLabel('Who speaks for the family').fill('Dawit, 0911');
  await readable(page);
  const first = await send(page);
  await sendBack(first, 'The whole phone number, please');
  await open(page, `/office/administration/to-check/${first}`);
  await page.getByRole('button', { name: 'Correct it' }).click();
  await expect(page.getByRole('combobox', { name: 'Client', exact: true })).toHaveValue(almaz.name);
  await expect(page.getByRole('button', { name: 'death.png', exact: true })).toBeVisible();
  await page.getByLabel('Who speaks for the family').fill('Dawit, 0911223344');
  await approve(await send(page));

  await open(page, `/office/back-office/clients/${almaz.id}`);
  await expect(page.getByText('Deceased', { exact: true })).toBeVisible();
  await open(page, `/office/back-office/loans/${loan}`);
  await expect(page.getByText('The client died. Nothing is added since')).toBeVisible();
  await open(page, `/office/back-office/savings/${account.id}`);
  await readableTabs(page);

  await open(page, home);
  await page.getByRole('link', { name: almaz.name }).click();
  await expect(page.getByText('Waits for the insurer')).toBeVisible();
  await readableTabs(page);
  await page.getByRole('tab', { name: 'Loans', exact: true }).click();
  await page.getByRole('button', { name: 'Answer of the insurer' }).click();
  await page.getByLabel('What the insurer said').selectOption('It pays nothing');
  await readable(page);
  await change(page);
  await expect(page.getByText('Say who pays', { exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Pay with the savings' }).click();
  await page.getByLabel(/^Amount/).fill('20,000');
  await readable(page);
  await change(page);
  await expect(page.getByText('Nothing is left', { exact: true })).toBeVisible();

  await page.getByRole('tab', { name: 'Accounts', exact: true }).click();
  await page.getByRole('button', { name: 'Give it to the family' }).click();
  await pick(page, 'Savings account of the family', heir.number);
  await page.getByLabel('Paper that says who inherits').setInputFiles(await picture(page, 'court.png'));
  await expect(page.getByRole('button', { name: 'court.png', exact: true })).toBeVisible();
  await readable(page);
  await change(page);
  await expect(page.getByText('Everything is done.')).toBeVisible();
  await page.getByRole('tab', { name: 'Finish' }).click();
  await change(page);
  await expect(page.getByText('Finished', { exact: true })).toBeVisible();
  await open(page, `/office/back-office/savings/${heir.id}`);
  await expect(page.getByText(/^1\d\d\.\d\d$/).first()).toBeVisible();
});

test('a death that was a mistake is taken back', async ({ page }) => {
  const client = await addPerson(page, 'Hana');
  const { business_date: today } = await (await page.request.get('/v1/jobs')).json() as { business_date: string };
  await open(page, `${home}/new`);
  await pick(page, /^Client$/, client.name);
  await page.getByLabel('Died on').fill(today);
  await page.getByLabel('Paper about the death').setInputFiles(await picture(page, 'death.png'));
  await expect(page.getByRole('button', { name: 'death.png', exact: true })).toBeVisible();
  await page.getByLabel('Who told us').fill('A neighbour');
  await page.getByLabel('Who speaks for the family').fill('Nobody yet');
  await page.getByLabel('Who pays the loans').selectOption('Nobody knows yet');
  await approve(await send(page));
  await open(page, home);
  await page.getByRole('link', { name: client.name }).click();
  await page.getByRole('tab', { name: 'It was a mistake' }).click();
  await page.getByLabel('Why it was a mistake').fill('Another person with the same name');
  await change(page);
  await expect(page.getByText('Was a mistake', { exact: true })).toBeVisible();
  await open(page, `/office/back-office/clients/${client.id}`);
  await expect(page.getByText('Active', { exact: true })).toBeVisible();
});
