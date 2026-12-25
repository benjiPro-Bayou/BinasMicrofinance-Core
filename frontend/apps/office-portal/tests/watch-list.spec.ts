import { addPerson, newFamily, open } from '../../../tests/clients';
import { change } from '../../../tests/people';
import { expect, phone, readable, readableTabs, test } from '../../../tests/quiet';

const home = '/office/compliance/watch-list';

test('a client with a name like one on a list waits for the compliance office', async ({ page }) => {
  test.slow();
  // Each screen size has another name of the sample list.
  const [first, middle_name, family, born_on, citizenship] = phone() ? ['Bekele', 'Danger', 'Sampel', '1980-05-05', 'ET'] : ['Oscar', 'Example', 'Badmann', '1957-03-10', 'SY'];
  const { id, name } = await addPerson(page, first!, family, { middle_name, born_on, citizenship });
  await open(page, `/office/back-office/clients/${id}`);
  await expect(page.getByText('The compliance office looks at this client first.', { exact: false })).toBeVisible();
  await expect(page.locator('main')).not.toContainText('watch'); // the branch does not hear why

  await open(page, home);
  await page.getByRole('searchbox', { name: 'Name' }).fill(name);
  await page.getByRole('link', { name, exact: true }).first().click();
  await expect(page.getByRole('heading', { name: 'Is it the same person or company?' })).toBeVisible();
  await expect(page.getByRole('table', { name: 'Both names' })).toBeVisible();
  await readable(page);
  await page.getByRole('button', { name: 'Send for approval' }).click();
  await expect(page.getByText('Fill in this field.')).toBeVisible();
  await page.getByLabel('Reason').fill('The passport shows another birth place');
  await change(page);
  await open(page, `/office/back-office/clients/${id}`);
  await expect(page.getByText('Active', { exact: true }).first()).toBeVisible();
});

test('one name is compared with all lists', async ({ page }) => {
  await open(page, home, 'Check a name');
  await page.getByRole('textbox', { name: /^Name/ }).fill('Evil Trading Company');
  await page.getByRole('button', { name: 'Check', exact: true }).click();
  await expect(page.getByRole('table', { name: 'Names alike' })).toContainText('100%');
  await page.getByRole('textbox', { name: /^Name/ }).fill('Quiet Garden');
  await page.getByRole('button', { name: 'Check', exact: true }).click();
  await expect(page.getByText('No list has a name like this one.')).toBeVisible();
});

test('an own list gets its names from a file, after a second person says yes', async ({ page }) => {
  test.slow();
  const list = `Own list ${newFamily()}`, somebody = `Zz${newFamily()} Unwanted`;
  await open(page, home, 'Lists');
  await page.getByRole('button', { name: 'New list' }).click();
  await page.getByRole('textbox', { name: /^Name/ }).fill(list);
  await change(page, page.locator('form').filter({ hasText: 'New list' }));
  await open(page, `${home}?tab=lists`);
  await page.getByRole('link', { name: list }).click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText(list);
  await page.getByLabel('XML, Excel or CSV file').setInputFiles({ name: 'own.csv', mimeType: 'text/csv', buffer: Buffer.from(`Number;Name;Other names;Kind;Born;Country;Note\nO-1;${somebody};;person;;ET;Own\n`) });
  await page.getByRole('button', { name: 'Read the file' }).click();
  await expect(page).toHaveURL(/watch-list\/files\//);
  await change(page);
  await open(page, home, 'Check a name');
  await page.getByRole('textbox', { name: /^Name/ }).fill(somebody);
  await page.getByRole('button', { name: 'Check', exact: true }).click();
  await expect(page.getByRole('table', { name: 'Names alike' })).toContainText(list);
});

test('the rules for levels change with a second person', async ({ page }) => {
  test.skip(phone(), 'one set of rules for the whole institution, so only one of the two changes it');
  await open(page, '/office/compliance/rules', 'Client levels');
  await page.getByLabel('Tell before a paper ends').fill('45');
  await change(page);
  await open(page, '/office/compliance/rules', 'Client levels');
  await expect(page.getByLabel('Tell before a paper ends')).toHaveValue('45');
  await readableTabs(page);
});
