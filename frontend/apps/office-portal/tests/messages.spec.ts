import { change } from '../../../tests/people';
import { expect, phone, test } from '../../../tests/quiet';

// The real message program runs beside the core here, with the test sender.
const texts = '/office/administration/message-texts';

test('a text gets a second language, and the older version stays', async ({ page }) => {
  const [kind, language, body] = phone()
    ? ['Password, code or PIN changed', 'French', 'Votre mot de passe a été changé le [time].']
    : ['New phone or browser used', 'Amharic', 'አዲስ ስልክ በ [time] ጥቅም ላይ ውሏል።'];
  await page.goto(texts);
  await page.getByRole('searchbox', { name: 'Name or event' }).fill('security');
  await page.getByRole('link', { name: kind }).click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText(kind);
  await page.getByRole('button', { name: new RegExp(`^${language}`) }).click();
  await expect(page.getByText(`No ${language} text yet.`)).toBeVisible();
  await page.getByRole('textbox', { name: 'Title' }).fill(language);
  await page.getByRole('textbox', { name: 'Text' }).fill('Look at www.example.com');
  await page.getByRole('button', { name: 'Send for approval' }).click();
  await expect(page.getByText('A message never holds a link')).toBeVisible();
  // The problem is found again from the text of another language.
  await page.getByRole('button', { name: 'English', exact: true }).click();
  await expect(page.getByText(`Look at the ${language} text.`)).toBeVisible();
  await page.getByRole('button', { name: language, exact: true }).click();
  await page.getByRole('textbox', { name: 'Text' }).fill(body);
  await expect(page.getByLabel('SMS', { exact: true }).getByRole('row').filter({ hasText: language })).toContainText('1');
  await change(page);
  await page.reload();
  await page.getByRole('button', { name: new RegExp(`^${language}`) }).click();
  await page.getByRole('textbox', { name: 'Text' }).fill(`${body} 2`);
  await change(page);
  await page.reload();
  await page.getByRole('button', { name: new RegExp(`^${language}`) }).click();
  await page.getByRole('tab', { name: 'Older versions' }).click();
  await page.getByRole('button', { name: 'Use version 1 again' }).click();
  await expect(page.getByRole('textbox', { name: 'Text' })).toHaveValue(body);
});

test('a message about payments can be switched off', async ({ page }) => {
  await page.goto(texts);
  const kind = phone() ? 'Money given back to the sender' : 'Money given to the receiver';
  await page.getByRole('searchbox', { name: 'Name or event' }).fill('sent by name');
  await page.getByRole('link', { name: kind }).click();
  await page.getByLabel('First').selectOption('Do not send');
  await expect(page.getByLabel('If it does not arrive')).toHaveCount(0);
  await change(page);
  await page.goto(texts);
  await page.getByRole('searchbox', { name: 'Name or event' }).fill(kind);
  await expect(page.getByText('Not sent')).toBeVisible();
});

test('a code goes by SMS only and its text needs the code', async ({ page }) => {
  await page.goto(`${texts}/access.sign_in_code`);
  await expect(page.getByLabel('First')).toBeDisabled();
  await page.getByRole('textbox', { name: 'Text' }).fill('Welcome');
  await page.getByRole('button', { name: 'Send for approval' }).click();
  await expect(page.getByText('The text needs the field [code] once.')).toBeVisible();
});

test('a test message shows its text on the screen', async ({ page }) => {
  await page.goto(`${texts}/access.sign_in_code`);
  await page.getByRole('button', { name: 'Send a test' }).click();
  await expect(page.getByText(/TEST 482913 is your code/)).toBeVisible();
  await expect(page.getByText('Nothing was sent.')).toBeVisible();
});

test('the quiet hours are changed', async ({ page }) => {
  test.skip(phone(), 'one record for the whole institution, so only one of the two changes it');
  await page.goto(texts);
  await page.getByRole('tab', { name: 'Quiet hours' }).click();
  await page.getByLabel('From').fill('20:30');
  await change(page);
  await page.reload();
  await page.getByRole('tab', { name: 'Quiet hours' }).click();
  await expect(page.getByLabel('From')).toHaveValue('20:30');
});

test('a mail server is set up, and its password stays in the Vault', async ({ page }) => {
  test.skip(phone(), 'one record for the whole institution, so only one of the two changes it');
  await page.goto('/office/administration/all-system/external-services');
  await page.getByRole('combobox', { name: 'Sender' }).selectOption('Mail server');
  await page.getByLabel('Host').fill('mail.example.com');
  await page.getByLabel('From email').fill('nobody');
  await page.getByRole('button', { name: 'Send for approval' }).click();
  await expect(page.getByText('This is not an email address.')).toBeVisible();
  await page.getByLabel('From email').fill('binas@example.com');
  await change(page);
  await page.reload();
  await page.getByRole('combobox', { name: 'Sender' }).selectOption('Mail server');
  await expect(page.getByRole('link', { name: 'In the secrets vault' })).toHaveAttribute('href', '/office/administration/secrets-vault/email');
  await expect(page.locator('input[type=password]')).toHaveCount(0);
});

test('a hook is added', async ({ page }) => {
  const name = `Staff system ${test.info().project.name}`;
  await page.goto('/office/administration/all-system/hooks');
  await page.getByRole('button', { name: 'New hook' }).click();
  await page.getByLabel('Name').fill(name);
  await page.getByLabel('Address').fill('ftp://hooks.example.com');
  await page.getByRole('checkbox').first().check();
  await page.getByRole('button', { name: 'Send for approval' }).click();
  await expect(page.getByText('This address is not complete.')).toBeVisible();
  await page.getByLabel('Address').fill('https://hooks.example.com/staff');
  await page.getByLabel('Status').selectOption('Inactive');
  await change(page);
  await page.reload();
  await page.getByRole('button', { name: `Edit ${name}` }).click();
  await page.getByRole('link', { name: 'secrets vault' }).click();
  await expect(page.getByRole('heading', { name: `Signature for ${name}` })).toBeVisible();
  await expect(page.getByText('Not needed yet')).toBeVisible(); // it is not active
});
