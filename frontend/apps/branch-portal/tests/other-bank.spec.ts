import { addAccount, addSavings, get } from '../../../tests/accounts';
import { addPerson, pick } from '../../../tests/clients';
import { addPapers, closeDrawer, openDrawer } from '../../../tests/counter';
import { ownBranch } from '../../../tests/limits';
import { approve, change } from '../../../tests/people';
import { expect, readable, test } from '../../../tests/quiet';

test('money goes to another bank, comes back, and waits on hold when the bank is silent', async ({ page }) => {
  test.setTimeout(120_000);
  const office = await ownBranch(page, 9);
  const client = await addPerson(page, 'Paying', undefined, { office: office.id });
  await addPapers(page, client.id);
  const account = await addAccount(page, client.id, await addSavings(page, `Savings ${Date.now()}`), '9000');
  await openDrawer(page, office, 20);
  const fill = async (number: string, amount: string) => {
    await page.goto('/branch/teller/other-bank/send');
    await pick(page, 'Client or account', account.number, client.name);
    await page.getByLabel(/^Bank or wallet/).selectOption({ label: 'Sample Bank' });
    await page.getByLabel(/^Account or phone there/).fill(number);
    await page.getByLabel(/^Amount in ETB/).fill(amount);
    await page.getByRole('button', { name: 'Ask for the name and the fee' }).click();
  };
  const pay = async (number: string, amount: string) => {
    await fill(number, amount);
    await expect(page.getByText('Dawit Bekele')).toBeVisible();
    await page.getByLabel(/^The client said yes/).check();
    await page.getByRole('button', { name: 'Send for approval', exact: true }).click();
    const link = page.getByRole('link', { name: 'Look at it or take it back' });
    await approve((await link.getAttribute('href'))!.split('/').at(-1)!);
    await page.getByRole('link', { name: 'Receipt', exact: true }).click();
  };
  const balance = async () => (await get<{ account: { balance: string } }>(page, `/accounts/${account.id}`)).account.balance;

  await fill('100012345675', '700');
  await expect(page.getByText(/^No account there has this number/)).toBeVisible();
  await expect(page.getByRole('button', { name: 'Send for approval' })).toHaveCount(0);

  // The name and the total come first. Another amount needs a new question.
  await fill('100012345671', '600');
  await expect(page.getByRole('heading', { name: 'Read this to the client' })).toBeVisible();
  await page.getByLabel(/^Amount in ETB/).fill('700');
  await expect(page.getByText('Dawit Bekele')).toHaveCount(0);
  await page.getByRole('button', { name: 'Ask for the name and the fee' }).click();
  await expect(page.getByText('ETB 705.75').first()).toBeVisible();
  await readable(page);
  await page.getByRole('button', { name: 'Send for approval', exact: true }).click();
  await expect(page.getByText(/^Compare the ID paper/)).toBeVisible();

  await pay('100012345671', '700');
  await expect(page.getByText('Paid', { exact: true })).toBeVisible();
  await readable(page);
  expect(await balance()).toBe('8294.25');

  await pay('100012345677', '700');
  await expect(page.getByText('Came back', { exact: true })).toBeVisible();
  await expect(page.getByText(/The money is back in the account\.$/).first()).toBeVisible();
  expect(await balance()).toBe('8294.25');

  // No answer: the money stays away until somebody knows what happened.
  await pay('100012345679', '700');
  await expect(page.getByText('No answer yet, on hold')).toBeVisible();
  expect(await balance()).toBe('7588.50');
  await page.getByRole('button', { name: 'Write down what the partner said' }).click();
  await page.getByLabel(/^What became of it/).selectOption('failed');
  await page.getByLabel(/^Who said it/).fill('Letter of the help desk');
  await readable(page);
  await change(page);
  await page.reload();
  await expect(page.getByText('Came back', { exact: true })).toBeVisible();
  expect(await balance()).toBe('8294.25');

  await page.goto('/branch/teller/other-bank');
  await expect(page.getByRole('table', { name: 'Payments to other banks' })).toContainText('Sample Bank');
  await closeDrawer(page);
});
