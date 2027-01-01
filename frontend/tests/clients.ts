import { newRequestNumber } from '@binas/api-client';
import type { Locator, Page } from '@playwright/test';
import { put } from './people';
import { expect, test } from './quiet';

let count = Date.now() % 1_000_000;
/** Eight digits that no other test has, also when two of them run at the same time. */
const digits = () => String(test.info().workerIndex % 100).padStart(2, '0') + String(count++ % 1_000_000).padStart(6, '0');
export const newMobile = () => `09${digits()}`;
/** A family name in letters, because a name has no digits. */
export const newFamily = () => `T${[...digits()].map((d) => 'aeioubcdfg'[Number(d)]).join('')}`;
/** A day that no other test has. The core takes two persons with a similar name and the same birthday for one. */
export const newBirthday = () => new Date(Date.UTC(1946, 0, 1 + (test.info().workerIndex % 30) * 730 + (count++ % 730))).toISOString().slice(0, 10);

/** A small picture: a piece of the page of the moment. */
export const picture = async (page: Page, name: string) => ({ name, mimeType: 'image/png', buffer: await page.screenshot({ clip: { x: 0, y: 0, width: 160, height: 200 } }) });

/** Types into a search field and takes the first record that fits. */
export async function pick(form: Page | Locator, field: string | RegExp, words: string, name: string | RegExp = words) {
  await form.getByRole('combobox', { name: field }).fill(words);
  await form.getByRole('option', { name }).first().click();
}

/** The branch where the clients of the tests are. */
export async function branch(page: Page) {
  const answer = await page.request.get('/v1/offices?search=Bole&limit=5');
  const { items } = await answer.json() as { items: { id: string; name: string }[] };
  return items.find((o) => o.name === 'Bole')!.id;
}

/** A client who is there already. */
export async function addPerson(page: Page, first: string, family = newFamily(), more: { mobile?: string; born_on?: string; citizenship?: string; middle_name?: string; office?: string } = {}) {
  const id = newRequestNumber();
  const { mobile = newMobile(), office, ...person } = more;
  await put(page, `/clients/${id}/registration`, { client: { version: 0, office_id: office ?? await branch(page), mobile, person: { first_name: first, last_name: family, born_on: newBirthday(), gender: 'Female', ...person } }, papers: [] }, 'POST');
  return { id, name: [first, person.middle_name, family].filter(Boolean).join(' '), mobile };
}

/** A company that is there already, with its tax paper and its owner. */
export async function addCompany(page: Page, kind: string, office?: string) {
  const id = newRequestNumber();
  const name = `${newFamily()} ${kind}`;
  const file = await page.request.post('/v1/files?name=tax.png', { data: (await picture(page, 'tax.png')).buffer, headers: { 'Content-Type': 'application/octet-stream', 'Request-Number': newRequestNumber(), Origin: 'http://127.0.0.1:3101' } });
  await put(page, `/clients/${id}/registration`, {
    client: { version: 0, office_id: office ?? await branch(page), mobile: newMobile(), company: { name, legal_form: 'Partnership', business_line: 'Trade' }, addresses: [{ type: 'business', current: true, city: 'Adama' }], owners: [{ id: newRequestNumber(), name: 'Almaz Ayele', share: '100', controls: false }] },
    papers: [{ id: newRequestNumber(), paper: { version: 0, kind: 'identity', type: 'Tax number', number: newMobile(), files: [(await file.json() as { id: string }).id], status: 'active' } }],
  }, 'POST');
  return { id, name };
}

/** Opens a page and waits until it shows its data. */
export async function open(page: Page, path: string, tab?: string) {
  await page.goto(path);
  await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
  if (tab) await page.getByRole('tab', { name: tab, exact: true }).click();
  await expect(page.locator('.loading-line')).toHaveCount(0);
}
