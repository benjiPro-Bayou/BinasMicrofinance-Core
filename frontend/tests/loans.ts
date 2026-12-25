import { newRequestNumber } from '@binas/api-client';
import { expect, request, type Page } from '@playwright/test';
import { addAccount, addSavings, get } from './accounts';
import { addPerson, branch, newFamily, picture } from './clients';
import { put, second } from './people';

const Origin = 'http://127.0.0.1:3101';

const accountOf = (page: Page) => async (number: string) => (await get<{ items: { id: string; code: string }[] }>(page, `/ledger/accounts?search=${number}&limit=5`)).items.find((a) => a.code === number)!.id;

/** Own capital in the books, because the lending limits are a part of it. */
export async function capital(page: Page) {
  const account = accountOf(page);
  const office_id = await branch(page);
  await put(page, '/ledger/entries', { office_id, currency: 'ETB', comment: 'New own capital', debit: [{ account_id: await account('10200'), amount: '3000000' }], credit: [{ account_id: await account('31100'), amount: '3000000' }] }, 'POST');
}

/** An institution with own capital, a loan officer and a product that only this test has. */
export async function lends(page: Page, more: object = {}) {
  const office_id = await branch(page);
  const word = newFamily();
  const account = accountOf(page);
  await capital(page);
  const officer = newRequestNumber();
  await put(page, `/employees/${officer}`, { version: 0, first_name: 'Selam', last_name: word, office_id, loan_officer: true, joined_on: '2020-01-01', status: 'active' });
  const buckets = await get<{ items: { id: string; name: string }[] }>(page, '/risk-rules/delinquency_bucket?limit=20');
  const content: Record<string, unknown> = {
    currency: 'ETB', amount_least: '5000', amount_usual: '40000', amount_most: '500000', count_least: 3, count_usual: 12, count_most: 24, every: 1, unit: 'months', rate_kind: 'fixed', rate_least: '12', rate_usual: '18', rate_most: '24', rate_per: 'year',
    amortization: 'installments', method: 'declining', calculated: 'period', days_year: '365', days_month: '30', schedule: 'cumulative', order: 'penalty_fee_interest_principal', extra_money: 'next', bucket: buckets.items.find((b) => b.name === 'Standard 4 ranges')!.id,
    method_accounting: 'accrual', changeable: true,
  };
  for (const [field, number] of Object.entries({ fund_source: '10200', portfolio: '12100', interest_receivable: '13100', fees_receivable: '13200', penalties_receivable: '13300', suspense: '10900', interest_income: '41100', fee_income: '41200', penalty_income: '41400', recovery_income: '41500', losses: '53200', goodwill: '53300', overpayment: '21800' })) content[field] = await account(number);
  Object.assign(content, more);
  const sample = { date: '2026-12-23', amount: '40000' };
  const tried = await page.request.post('/v1/products/loan/try', { data: { content, sample }, headers: { 'Request-Number': newRequestNumber(), Origin: 'http://127.0.0.1:3101' } });
  const result = await tried.json() as unknown;
  const product = `Loan ${word}`;
  const id = newRequestNumber();
  await put(page, `/products/loan/${id}`, { name: product, short_name: word.slice(-10), status: 'active', content, version: 0, tested: { sample, result } });
  return { office_id, officer, officerName: `Selam ${word}`, product, id };
}

/** The second administrator asks and the first one approves, because who asks for the yes cannot pay the loan out. */
export async function theOther(page: Page, path: string, data: object) {
  const context = await request.newContext({ storageState: second(), baseURL: Origin });
  const asked = await context.post(`/v1${path}`, { data, headers: { 'Request-Number': newRequestNumber(), Origin } });
  const { request_id } = await asked.json() as { request_id: string };
  expect(asked.status()).toBe(202);
  await context.dispose();
  const answer = await page.request.post(`/v1/requests/${request_id}/answer`, { data: { answer: 'approve' }, headers: { 'Request-Number': newRequestNumber(), Origin } });
  expect(await answer.json()).toMatchObject({ state: 'approved' });
}

type Application = { version: number };

/** An application that the client accepted, without the screens. */
export async function accepted(page: Page, product: object = {}) {
  const l = await lends(page, product);
  const almaz = await addPerson(page, 'Almaz');
  const savings = `Savings ${newFamily()}`;
  const account = await addAccount(page, almaz.id, await addSavings(page, savings), '100');
  const { business_date: today } = await get<{ business_date: string }>(page, '/jobs');
  const id = newRequestNumber();
  const path = `/loan-applications/${id}`;
  await put(page, path, { version: 0, client_id: almaz.id, product_id: l.id, officer_id: l.officer, payout_on: today, members: [{ client_id: almaz.id, amount: '20000', income: '30000' }], guarantors: [], security: [], files: [] });
  const version = async () => (await get<Application>(page, path)).version;
  await put(page, `${path}/stage`, { version: await version(), stage: 'checks', owner_id: l.officer }, 'POST');
  await theOther(page, `${path}/approve`, { version: await version(), amounts: [{ client_id: almaz.id, amount: '20000' }], payout_on: today });
  const file = await page.request.post('/v1/files?name=signed.png', { data: (await picture(page, 'signed.png')).buffer, headers: { 'Content-Type': 'application/octet-stream', 'Request-Number': newRequestNumber(), Origin } });
  const signed = await file.json() as { id: string };
  await put(page, `${path}/facts/${almaz.id}`, { version: await version(), answer: 'yes', language: 'en', read_out: false, files: [signed.id] }, 'POST');
  return { id, almaz, account, version };
}

/** A loan of 20,000 that was paid out today, without the screens. */
export async function runs(page: Page, product: object = {}) {
  const { id, almaz, account, version } = await accepted(page, product);
  const loan = newRequestNumber();
  await put(page, `/loan-applications/${id}/payout`, { version: await version(), members: [{ client_id: almaz.id, loan_id: loan, account_id: account.id, later: [] }] }, 'POST');
  return { loan, almaz, account };
}
