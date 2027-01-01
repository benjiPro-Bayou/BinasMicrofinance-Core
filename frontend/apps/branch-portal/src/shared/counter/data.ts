import type { Schemas } from '@binas/api-client';
import type { Choice, Tone } from '@binas/ui-web';
import { amount, isNothing, typed } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { useCalm, useLoad } from '@binas/staff-web/data';

export type Served = Schemas['CounterAccount'];
export type Payment = Schemas['CounterPayment'];

const asChoice = ({ account: a, elsewhere }: Schemas['CounterChoice']): Choice => ({
  id: a.id, name: `${a.number}, ${a.client.name}`, note: `${a.product.name}, ${a.currency} ${amount(a.available)} free, ${elsewhere ? `client of ${a.office.name}` : a.office.name}`,
});

/** Accounts for whoever stands at the counter. Those of other branches are found only by their whole number. */
export const findAtCounter = (not?: string) => async (text: string, signal: AbortSignal): Promise<Choice[]> => {
  if (!text) return [];
  const { data } = await core.GET('/counter/accounts', { params: { query: { text } }, signal });
  if (!data) throw new Error('no answer');
  return data.items.filter((c) => c.account.id !== not).map(asChoice);
};

const readAccount = async (id?: string, signal?: AbortSignal) => (id ? core.GET('/counter/accounts/{id}', { params: { path: { id } }, signal }) : { data: undefined });
export const useServed = (id?: string) => useLoad(`served ${id}`, (signal) => readAccount(id, signal));

/** Loans that somebody wants to pay. Those of other branches are found only by their whole number. */
export async function findLoan(text: string, signal: AbortSignal): Promise<Choice[]> {
  if (!text) return [];
  const { data } = await core.GET('/counter/loans', { params: { query: { text } }, signal });
  if (!data) throw new Error('no answer');
  return data.items.map(loanChoice);
}
export const loanChoice = ({ loan: l, elsewhere }: Schemas['CounterLoanChoice']): Choice => ({
  id: l.id, name: `${l.number}, ${l.client.name}`, note: `${l.product.name}, ${l.currency} ${amount(l.balance)} left, ${elsewhere ? `loan of ${l.office.name}` : l.office.name}`,
});

/** What was sent before, with the names of its accounts, when a request comes back to be corrected. */
export function useSentBefore<T extends { account_id?: string }>(right: string) {
  return useLoad('sent before', async () => {
    const sent = corrected(right)?.content as (T & { to_id?: string }) | undefined;
    const [from, to] = await Promise.all([sent?.account_id, sent?.to_id].map(async (id) => (await readAccount(id)).data));
    return { data: { sent, from: from && asChoice(from), to: to && asChoice(to) } };
  });
}

/** What can go out at this counter now, while somebody types. */
export function usePossible(id: string, cash: boolean, sum: string) {
  const calm = useCalm(typed(sum));
  const asked = /^\d{1,15}(\.\d{1,6})?$/.test(calm) && !isNothing(calm) ? calm : undefined;
  const { data } = useLoad(`possible ${id} ${cash} ${asked}`, (signal) => core.GET('/counter/accounts/{id}/possible', { params: { path: { id }, query: { cash, amount: asked } }, signal }));
  return { data, asked };
}

export const kinds: Record<Payment['kind'], string> = { deposit: 'Deposit', withdrawal: 'Withdrawal', transfer: 'Transfer', loan: 'Loan payment' };
export const nameOf = (p: Payment) => (p.undoes ? `${kinds[p.kind]}, taken back` : p.cheque ? `${kinds[p.kind]} by cheque` : kinds[p.kind]);
export const paymentOf = (request: string, signal: AbortSignal): Promise<{ data?: { items: { id: string }[] }; error?: unknown }> => core.GET('/counter/payments', { params: { query: { request } }, signal });
export const remittanceOf: typeof paymentOf = (request, signal) => core.GET('/remittances', { params: { query: { request } }, signal });
export const remittancePage = (id: string) => `/teller/remittance/${id}`;
export const bankPaymentOf: typeof paymentOf = (request, signal) => core.GET('/partner-payments', { params: { query: { request } }, signal });
export const bankPaymentPage = (id: string) => `/teller/other-bank/${id}`;
export const billPage = (id: string) => `/teller/bills/${id}`;
export const receiptPage = (id: string) => `/teller/transactions/${id}`;
/** Whether cash came into the drawer. A deposit that is taken back goes out. */
export const cameIn = (p: Payment) => (p.kind === 'deposit' || p.kind === 'loan') !== p.amount.startsWith('-');
export const plain = (sum: string) => sum.replace('-', '');

export const chequeStates: Record<Schemas['ChequeState'], [string, Tone]> = { waiting: ['Waits for the bank', 'wait'], paid: ['Paid', 'good'], returned: ['Came back', 'bad'] };
