import { get } from '../../../tests/accounts';
import { open } from '../../../tests/clients';
import { approve, change, send, sendBack } from '../../../tests/people';
import { expect, phone, readable, readableTabs, test } from '../../../tests/quiet';

const home = '/office/administration/all-system/menus';
// Each size of screen has its own menu, so that two tests do not publish the same one.
const ofClients = () => (phone() ? 'online-banking' : 'client-app');
const ofStaff = (): [menu: string, page: string] => (phone() ? ['compliance', 'Cases'] : ['supervisor', 'To check']);

test('an item is added to the menu of clients, corrected, published, and taken out again', async ({ page }) => {
  await open(page, home);
  await expect(page.getByRole('table', { name: 'Menus' })).toContainText('USSD');
  await readableTabs(page);
  await page.goto(`${home}/${ofClients()}`);
  const preview = page.getByRole('group', { name: /^Preview/ });
  await expect(preview).toContainText('Accounts');
  await expect(page.getByRole('button', { name: 'Send for approval' })).toBeDisabled();
  await page.getByRole('button', { name: 'Add a group' }).click();
  await page.getByLabel(/^Name, English/).fill('Our help');
  await page.getByRole('button', { name: 'Add an item to Our help' }).click();
  await page.getByLabel(/^Name, English/).fill('Opening hours');
  await page.getByRole('button', { name: /^Show other languages of name/ }).click();
  await page.getByLabel(/^Name, Amharic/).fill('የሥራ ሰዓት');
  await page.getByLabel('Opens').selectOption('A web page outside');
  await page.getByLabel(/^Address/).fill('http://example.org/hours');
  await expect(page.getByText('A link starts with https:// and the name of a website.').first()).toBeVisible();
  await page.getByRole('tab', { name: 'Who sees it' }).click();
  await page.getByLabel('Citizens of').fill('et');
  await page.getByLabel(/^What changes and why/).fill('Clients ask for the hours');
  await page.getByRole('button', { name: 'Send for approval' }).click();
  await expect(page.getByText(/^Opening hours: A link starts with/)).toBeVisible();
  await page.getByRole('tab', { name: 'Item', exact: true }).click();
  await page.getByLabel(/^Address/).fill('https://example.org/hours');
  await expect(preview).toContainText('Opening hours');
  await page.getByLabel('Language of the preview').selectOption('Amharic');
  await expect(preview).toContainText('የሥራ ሰዓት');

  // What was not sent is still there after the page was closed.
  await page.reload();
  await expect(page.getByText(/^Nobody else sees your changes yet/)).toBeVisible();
  await expect(page.getByRole('button', { name: /^Opening hours/ })).toBeVisible();
  await readable(page);
  await page.getByLabel(/^What changes and why/).fill('Clients ask for the hours');
  const first = await send(page);
  await sendBack(first, 'The name is too long');
  await open(page, `/office/administration/to-check/${first}`);
  await page.getByRole('button', { name: 'Correct it' }).click();
  await page.getByRole('button', { name: /^Opening hours/ }).click();
  await page.getByLabel(/^Name, English/).fill('Hours');
  await change(page);
  await page.goto(`${home}/${ofClients()}`);
  await expect(page.getByRole('button', { name: /^Hours/ })).toBeVisible();

  // The older one comes back with one action.
  await page.getByRole('button', { name: 'Use the first version again' }).click();
  await approve((await page.getByRole('link', { name: /^request \d+$/ }).first().getAttribute('href'))!.split('/').at(-1)!);
  await page.reload();
  await expect(page.getByText('Back to the menu as it came')).toBeVisible();
  await expect(page.getByRole('button', { name: /^Hours/ })).toHaveCount(0);
});

test('a published menu of staff changes the portal, and a page that is not for somebody is closed', async ({ page }) => {
  const [menu, kept] = ofStaff();
  await page.goto(`${home}/${menu}`);
  const { items, screens, newest } = await get<{ items: { names: { en: string } }[]; screens: { screen: string; name: string }[]; newest: number }>(page, `/menus/${menu}`);
  const closed = screens.find((s) => s.name === kept)!;
  const group = items.find((g) => g.names.en === kept)!;
  await page.getByRole('button', { name: kept, exact: true }).first().click();
  await page.getByRole('button', { name: `Add an item to ${kept}` }).click();
  await page.getByLabel(/^Name, English/).fill('Rules of the bank');
  await page.getByLabel('Opens').selectOption('A web page outside');
  await page.getByLabel(/^Address/).fill('https://example.org/rules');
  await page.getByRole('button', { name: kept, exact: true }).last().click();
  await page.getByRole('tab', { name: 'Who sees it' }).click();
  await page.getByRole('checkbox', { name: 'Teller', exact: true }).check();
  await page.getByLabel(/^What changes and why/).fill('Trial');
  await change(page);
  const portal = menu === 'supervisor' ? '/branch' : '/office';
  await page.goto(portal + closed.screen);
  await expect(page.getByText(/^This page is not in your menu/)).toBeVisible();
  if (phone()) await page.getByRole('button', { name: 'Menu', exact: true }).click();
  await expect(page.locator('#menu').getByRole('link', { name: kept, exact: true })).toHaveAttribute('href', 'https://example.org/rules');

  await page.goto(`${home}/${menu}`);
  await page.getByRole('button', { name: newest ? `Use version ${newest} again` : 'Use the first version again' }).click();
  await approve((await page.getByRole('link', { name: /^request \d+$/ }).first().getAttribute('href'))!.split('/').at(-1)!);
  await page.goto(portal + closed.screen);
  await expect(page.getByText(/^This page is not in your menu/)).toHaveCount(0);
  expect(group).toBeDefined();
});

test('a menu for simple phones shows its pages and how long they are', async ({ page }) => {
  await page.goto(`${home}/ussd`);
  await expect(page.getByText(/^\d+ of 160 signs$/)).toBeVisible();
  await page.getByRole('button', { name: /^Balance/ }).click();
  await page.getByRole('button', { name: /^Show other languages of name/ }).click();
  await page.getByLabel(/^Name, Amharic/).fill('በሂሳቤ ውስጥ ያለው ገንዘብ');
  await expect(page.getByText(/^In Amharic the page USSD has \d+ signs, and 70 fit\.$/)).toBeVisible();
  await page.getByRole('button', { name: 'Throw them away' }).click();
  await expect(page.getByText(/^\d+ of 160 signs$/)).toBeVisible();
});

test('a form for a biller is built and tried', async ({ page }) => {
  const name = `Exam ${Date.now() % 1_000_000}`;
  await open(page, '/office/administration/all-system/forms');
  await page.getByRole('link', { name: 'New form' }).click();
  await page.getByRole('button', { name: 'Send for approval' }).click();
  await expect(page.getByLabel(/^Name for staff/)).toHaveAttribute('aria-invalid', 'true');
  await page.getByLabel(/^Name for staff/).fill(name);
  await page.getByLabel(/^Biller/).selectOption({ label: 'Biller SCHOOL' });
  await page.getByLabel(/^Title, English/).fill('Exam');
  await page.getByLabel(/^Label, English/).fill('Exam number');
  await page.getByLabel(/^Question before the yes, English/).fill('Pay {amount} for {number}, {field_2}?');
  await page.getByRole('button', { name: 'Add a field' }).click();
  const field = page.getByRole('group', { name: /^Field 2/ });
  await field.getByLabel(/^Label, English/).fill('Term');
  await field.getByLabel('Kind').selectOption('Choose from a list');
  await field.getByLabel(/^Where it stands/).fill('data.term');
  await field.getByRole('button', { name: 'Add a choice' }).click();
  await field.getByLabel(/^Choice 1, English/).fill('Autumn');
  await field.getByLabel(/^What the partner gets for choice 1/).fill('A');
  await page.getByRole('button', { name: 'Check the form' }).click();
  await expect(page.getByLabel(/^Exam number/)).toHaveAttribute('aria-invalid', 'true');
  await page.getByLabel(/^Exam number/).fill('12345678');
  await page.getByLabel(/^Term/).selectOption('Autumn');
  await page.getByRole('button', { name: 'Check the form' }).click();
  await expect(page.getByText('Pay … for 12345678, Autumn?')).toBeVisible();
  await readable(page);
  await page.getByLabel('In use').uncheck();
  await change(page);
  await page.goto('/office/administration/all-system/forms');
  await page.getByRole('link', { name }).click();
  await expect(page.getByLabel(/^Name for staff/)).toHaveValue(name);
  await expect(page.getByLabel('In use')).not.toBeChecked();
});
