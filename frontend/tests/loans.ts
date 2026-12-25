import { newRequestNumber } from '@binas/api-client';
import type { Page } from '@playwright/test';
import { get } from './accounts';
import { branch, newFamily } from './clients';
import { put } from './people';

/** An institution with own capital, a loan officer and a product that only this test has. */
export async function lends(page: Page, more: object = {}) {
  const office_id = await branch(page);
  const word = newFamily();
  const account = async (number: string) => (await get<{ items: { id: string; code: string }[] }>(page, `/ledger/accounts?search=${number}&limit=5`)).items.find((a) => a.code === number)!.id;
  await put(page, '/ledger/entries', { office_id, currency: 'ETB', comment: 'New own capital', debit: [{ account_id: await account('10200'), amount: '3000000' }], credit: [{ account_id: await account('31100'), amount: '3000000' }] }, 'POST');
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
  await put(page, `/products/loan/${id}`, { name: product, short_name: word.slice(-4), status: 'active', content, version: 0, tested: { sample, result } });
  return { office_id, officer, officerName: `Selam ${word}`, product, id };
}
