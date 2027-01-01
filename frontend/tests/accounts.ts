import { newRequestNumber } from '@binas/api-client';
import type { Page } from '@playwright/test';
import { put } from './people';
import { expect } from './quiet';

type Items = { items: { id: string; name: string; code: string }[] };
export const get = async <T>(page: Page, path: string) => await (await page.request.get(`/v1${path}`)).json() as T;
export const inLedger = async (page: Page, code: string) => (await get<Items>(page, `/ledger/accounts?search=${code}&limit=5`)).items.find((a) => a.code === code)!.id;

/** Adds a product, a charge or a type of account, tried out as the core wants it. */
export async function addProduct(page: Page, path: string, name: string, content: Record<string, unknown>, sample: object) {
  const answer = await page.request.post(`/v1${path}/try`, { data: { content, sample }, headers: { 'Request-Number': newRequestNumber(), Origin: 'http://127.0.0.1:3101' } });
  const result = await answer.json() as unknown;
  expect(answer.ok(), JSON.stringify(result)).toBe(true);
  const id = newRequestNumber();
  await put(page, `${path}/${id}`, { name, ...(path.startsWith('/products/') ? { short_name: id.slice(-10) } : {}), status: 'active', content, version: 0, tested: { sample, result } });
  return id;
}

const books = async (page: Page) => ({
  control: await inLedger(page, '21100'), reference: await inLedger(page, '10200'), interest_expense: await inLedger(page, '51100'), interest_payable: await inLedger(page, '21500'), fee_income: await inLedger(page, '41200'),
});

export const addSavings = async (page: Page, name: string, more: object = {}) => addProduct(page, '/products/savings', name, {
  currency: 'ETB', rate: '7', compounding: 'monthly', posted: 'monthly', calculated_on: 'daily', days_year: '365', method_accounting: 'accrual', ...await books(page), ...more,
}, { balance: '10000', date: '2027-01-01', months: 1 });

let plain: Promise<string> | undefined;
/** Savings as most clients have them. Account numbers have room for 99 products,
 * so tests that need nothing special share one. */
export const plainSavings = (page: Page) => (plain ??= addSavings(page, `Plain savings ${Date.now()} ${Math.random().toString(36).slice(2, 6)}`));

/** 14 to 28 days for 8 percent, or 10 from three weeks on. */
export const addDeposit = async (page: Page, kind: 'fixed_deposit' | 'recurring_deposit', name: string, more: object = {}) => addProduct(page, `/products/${kind}`, name, {
  currency: 'ETB', compounding: 'monthly', posted: 'end', days_year: '365', method_accounting: 'accrual', ...await books(page), deposit_usual: '10000', deposit_least: '100', term_least: 14, term_multiple: 7, term_most: 28, term_unit: 'days',
  chart: [{ term_from: 1, term_to: 20, amount_from: '0', rate: '8' }, { term_from: 21, amount_from: '0', rate: '10' }], ...more,
}, { term: 14, date: '2027-01-01' });

export const addShares = async (page: Page, name: string, more: object = {}) => addProduct(page, '/products/share', name, {
  currency: 'ETB', total: 1000, to_issue: 1000, price: '100', least: 2, usual: 10, most: 50, reference: await inLedger(page, '14100'), equity: await inLedger(page, '31100'), difference: await inLedger(page, '32100'), fee_income: await inLedger(page, '41200'), ...more,
}, { shares: 10, date: '2027-01-01' });

/** Money that did not come in cash. */
export const bank = async (page: Page) => (await get<Items>(page, '/payment-types')).items.find((t) => t.name === 'Bank transfer')!.id;

/** An account that is there already, with some money. */
export async function addAccount(page: Page, client_id: string, product_id: string, amount?: string, more: object = {}) {
  const id = newRequestNumber();
  await put(page, `/accounts/${id}/opening`, { client_id, product_id, people: [], ...more });
  if (amount) await put(page, `/accounts/${id}/deposits`, { amount, payment_type_id: await bank(page) }, 'POST');
  const { account } = await get<{ account: { number: string } }>(page, `/accounts/${id}`);
  return { id, number: account.number };
}
