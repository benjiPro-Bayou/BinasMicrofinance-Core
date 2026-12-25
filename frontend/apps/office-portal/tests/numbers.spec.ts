import { approve, change, sent } from '../../../tests/people';
import { expect, phone, test } from '../../../tests/quiet';

test('a new format is built, checked and used from its day', async ({ page }) => {
  // Each screen size has its own kind of number, because both run at once.
  const [kind, title] = phone() ? ['loan', 'Loan account'] : ['share', 'Share account'];
  await page.goto('/office/administration/account-numbers');
  const list = page.getByLabel('Account numbers', { exact: true });
  await expect(list.locator('tbody tr')).toHaveCount(7);
  await page.getByRole('link', { name: title }).click();
  await expect(page).toHaveURL(new RegExp(`${kind}$`));
  await expect(page.getByText('0001 01 000001 4')).toBeVisible();
  await expect(page.getByText('13 of 13')).toBeVisible();

  // One digit less, so nothing adds up any more.
  await page.getByRole('group', { name: 'Part 3, Running number' }).getByLabel('Length').fill('5');
  await expect(page.getByText('12 of 13')).toBeVisible();
  await page.getByRole('button', { name: 'Send for approval' }).click();
  await expect(page.getByText('The parts do not add up to this length.')).toBeVisible();
  await page.getByLabel('Length', { exact: false }).last().fill('12');
  await page.getByRole('button', { name: 'Send for approval' }).click();
  await expect(page.getByText('The groups do not add up to the length.')).toBeVisible();
  await page.getByLabel('Show in groups').fill('4 4 4');
  await page.getByRole('button', { name: 'Send for approval' }).click();
  await expect(page.getByText('There is no room for so many numbers.', { exact: false })).toBeVisible();
  await page.getByLabel('Planned numbers').fill('50000');
  await page.getByLabel('Warn when left').fill('10000');
  await page.getByRole('button', { name: 'Move Product to the left' }).click();
  await expect(page.getByText('0100 0100 0016')).toBeVisible();
  await page.getByLabel('Use from').fill('2030-01-01');
  await change(page);
  await page.reload();
  await expect(page.getByText(/A new format begins on 1 Jan 2030/)).toBeVisible();
  await page.getByRole('tab', { name: 'All formats' }).click();
  await expect(page.getByLabel('All formats', { exact: true }).locator('tbody tr')).toHaveCount(2);

  await page.getByRole('tab', { name: 'Try a number' }).click();
  const tries = async (number: string, says: string | RegExp) => {
    await page.getByRole('textbox', { name: 'Number' }).fill(number);
    await page.getByRole('button', { name: 'Check it' }).click();
    await expect(page.getByText(says)).toBeVisible();
  };
  await tries('0001 01 000812 4', /This number is right. Nobody has it yet./);
  await tries('0001 01 000812 5', 'The check digit does not fit. A digit is wrong.');
  await tries('0001 01', 'This number does not have the right length.');
});

test('an office gets a code for its account numbers', async ({ page }) => {
  const office = phone() ? 'Branch 301' : 'Bole';
  await page.goto('/office/administration/offices');
  await page.getByLabel('Office name or code').fill(office);
  await page.getByRole('link', { name: office, exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Code in account numbers' })).toBeVisible();
  await page.getByLabel('One more code').fill('1');
  await page.getByRole('button', { name: 'Ask for one more code' }).click();
  await expect(page.getByText('An office has or had this code. A code is never used again.')).toBeVisible();
  const code = phone() ? '4301' : '4001';
  await page.getByLabel('One more code').fill(code);
  await page.getByRole('button', { name: 'Ask for one more code' }).click();
  await approve(await sent(page));
  await page.reload();
  // Next to the code that the office got with its first account, if a test opened one.
  await expect(page.getByText(new RegExp(`^(\\d{4}, )*${code}(, \\d{4})*$`))).toBeVisible();
});
