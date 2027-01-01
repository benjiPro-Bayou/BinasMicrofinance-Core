import { newRequestNumber } from '@binas/api-client';
import type { Page } from '@playwright/test';
import { addProduct, addSavings, get, inLedger } from './accounts';
import { lends } from './loans';
import { put } from './people';

const some = () => Math.random().toString().slice(2, 5);

/** A mobile wallet with its own ledger account, and an account for the money that is held for it. */
export async function addWallet(page: Page) {
  const end = some();
  const account = async (code: string, name: string, kind: string, parent: string) => {
    const id = newRequestNumber();
    await put(page, `/ledger/accounts/${id}`, { version: 0, code, name, kind, header: false, parent_id: await inLedger(page, parent), manual: 'none', description: '', status: 'active' });
    return id;
  };
  const control = await account(`27${end}`, `Mobile wallets ${end}`, 'liability', '20000');
  await account(`17${end}`, `Bank for wallets ${end}`, 'asset', '10000');
  const type = await addProduct(page, '/products/account_type', `Wallet ${end}`, { family: 'everyday', owners_least: 1, owners_most: 1, signing: 'any', person: true, withdraw: 'any', wallet: true, balance_most: '30000' }, { owners: 1 });
  const name = `Phone wallet ${end}`;
  return { product: await addSavings(page, name, { rate: '0', control, account_type: type, description: 'Money that lives on your phone' }), name, held: `Bank for wallets ${end}` };
}

/** Somebody in the head office who looks after loans. */
export async function headOfficer(page: Page) {
  const { items } = await get<{ items: { id: string; belongs_to?: object }[] }>(page, '/offices?search=Head%20office&limit=20');
  const officer = newRequestNumber();
  const name = `Head${some()}`;
  await put(page, `/employees/${officer}`, { version: 0, first_name: 'Selam', last_name: name, office_id: items.find((o) => !o.belongs_to)!.id, loan_officer: true, joined_on: '2020-01-01', status: 'active' });
  return { id: officer, name: `Selam ${name}` };
}

/** A product for loans that clients take on the phone. */
export const smallLoans = async (page: Page) => lends(page, { amount_least: '100', amount_usual: '1000', amount_most: '5000', count_least: 1, count_usual: 1, count_most: 3 }, '1000');

export async function addPhoneLoan(page: Page, kind: 'cash' | 'pay_later' | 'advance', name: string, product: string, officer: string, more: object = {}) {
  const id = newRequestNumber();
  await put(page, `/phone-loans/${id}`, { version: 0, kind, names: { en: name }, texts: { en: 'For small things that cannot wait' }, product_id: product, officer_id: officer, least: '100', first: '2000', step: 50, most: '4000', counts: [1, 2, 3], income_percent: 100, months: 1, days_least: 0, level_least: 1, position: 1, active: true, ...more });
  return id;
}
