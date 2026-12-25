import type { Tone } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount } from '../amounts';

export type Account = Schemas['Account'];
export type Full = Schemas['AccountFull'];
export type Kind = Schemas['AccountKind'];

export const kinds: Record<Kind, [one: string, many: string, path: string]> = {
  savings: ['Savings account', 'Savings', 'savings'], fixed_deposit: ['Fixed deposit', 'Fixed deposits', 'fixed-deposits'], recurring_deposit: ['Recurring deposit', 'Recurring deposits', 'recurring-deposits'],
};
export const homeOf = (kind: Kind) => `/back-office/${kinds[kind][2]}`;
export const placeOfAccount = ({ kind, id }: { kind: Kind; id: string }) => `${homeOf(kind)}/${id}`;

export const statuses: Record<Schemas['AccountStatus'], [name: string, tone: Tone]> = {
  pending: ['Waits for the first deposit', 'wait'], active: ['Active', 'good'], dormant: ['Dormant', 'wait'], unclaimed: ['Unclaimed', 'bad'], closed: ['Closed', 'off'], withdrawn: ['Withdrawn', 'off'],
};
export const isOver = (status: Schemas['AccountStatus']) => status === 'closed' || status === 'withdrawn';

export const moves: Record<Schemas['MovementKind'], string> = {
  deposit: 'Deposit', withdrawal: 'Withdrawal', transfer: 'Transfer', interest: 'Interest', tax: 'Tax on interest', overdraft: 'Overdraft interest', charge: 'Charge', charge_tax: 'Tax on a charge',
  opening: 'From the old system', unclaimed: 'Unclaimed money', shares: 'Shares', dividend: 'Dividend', loan: 'Loan', loan_payment: 'Loan payment', money_back: 'Money back after a complaint', security_sale: 'Sale of a security',
};
export const signings: Record<Schemas['SigningRule'], string> = { any: 'Any one of them', two: 'Any two of them', all: 'All of them' };
export const roles: Record<Schemas['AccountRole'], string> = { owner: 'Owner', signer: 'May sign' };
export const stopWhats: Record<Schemas['StopWhat'], string> = { debit: 'No money out', credit: 'No money in', all: 'No money in or out', amount: 'An amount is held' };
export const stopSources: Record<Schemas['StopSource'], string> = { client: 'Branch or client', order: 'Court or authority', payment: 'A payment', loan: 'A loan', system: 'The day end', death: 'The client died' };
export const takeRules: Record<Schemas['AccountRules']['withdraw'], string> = { any: 'At any time', notice: 'After a notice', loan: 'When no loan is open', goal: 'When the goal is reached' };
export const chargeTimes: Record<string, string> = {
  opening: 'On opening', monthly: 'Each month', yearly: 'Each year', withdrawal: 'Each withdrawal', overdraft: 'Overdraft', missed: 'Missed deposit', closing: 'On closing',
};
export const posted: Record<string, string> = { monthly: 'Each month', quarterly: 'Each quarter', yearly: 'Each year', end: 'At the end' };
export const ends: Record<Schemas['TermEnd'], string> = { pay_out: 'Pay back', renew_amount: 'Renew without the interest', renew_all: 'Renew with the interest' };
export const terms: Record<Schemas['TermStatus'], [name: string, tone: Tone]> = {
  pending: ['Waits for the money', 'wait'], open: ['Runs', 'good'], waits: ['Paid on the next working day', 'wait'], ended: ['Over, waits for the client', 'wait'], renewed: ['Renewed', 'info'], early: ['Ended early', 'off'], withdrawn: ['Withdrawn', 'off'],
};
export const orders: Record<Schemas['PaymentOrder']['status'], [name: string, tone: Tone]> = { waiting: ['Signatures missing', 'wait'], ready: ['Ready to pay', 'good'], paid: ['Paid', 'good'], ended: ['Ended', 'off'] };
export const standings: Record<Schemas['StandingStatus'], [name: string, tone: Tone]> = { active: ['Active', 'good'], done: ['Done', 'off'], ended: ['Ended', 'off'] };
export const runs: Record<Schemas['StandingRun']['status'], [name: string, tone: Tone]> = { paid: ['Paid', 'good'], again: ['Tries again', 'wait'], failed: ['Not paid', 'bad'] };

type Unit = Schemas['AccountUnit'];
export const units: Record<Unit, string> = { days: 'Days', weeks: 'Weeks', months: 'Months' };
export const time = (n: number, unit: Unit) => `${n} ${n === 1 ? unit.slice(0, -1) : unit}`;
/** How often something repeats. */
export const every = (n: number, unit: Unit) => (n === 0 ? 'Once' : n === 1 ? `Every ${unit.slice(0, -1)}` : `Every ${n} ${unit}`);

/** Who can sign for an account. A company or a group cannot hold a pen, so only the people named count there. */
export function signersOf({ account, people }: Pick<Full, 'account' | 'people'>) {
  const named = people.map((p) => p.client);
  return account.client.kind === 'person' || named.length === 0 ? [account.client, ...named] : named;
}
/** How many must sign for an amount. Without an amount, at the least. */
export function signaturesFor(a: Pick<Full, 'account' | 'people' | 'signing' | 'all_above'>, sum = '') {
  const can = signersOf(a).length;
  if (a.signing === 'all' || (a.all_above && above(sum, a.all_above))) return can;
  return a.signing === 'two' ? Math.min(2, can) : 1;
}
/** Compares two amounts without making a float of them. */
export function above(a: string, b: string) {
  const parts = (text: string) => { const [whole = '', part = ''] = text.replace(/[\s,]/g, '').split('.'); return BigInt(/^\d+$/.test(whole + part) ? whole + part.padEnd(6, '0').slice(0, 6) : '0'); };
  return parts(a) > parts(b);
}

/** The interest that a chart gives for this time and amount. */
export const rateFor = (chart: Schemas['TermRate'][], term: number, amount: string) =>
  chart.find((r) => term >= r.term_from && (!r.term_to || term <= r.term_to) && !above(r.amount_from, amount) && (!r.amount_to || !above(amount, r.amount_to)))?.rate;

export const sum = (currency: string, text: string) => `${currency} ${amount(text)}`;

/** A price times a number of shares, exact. */
export function worth(price: string, shares: string | number) {
  const count = String(shares).trim();
  if (!/^\d+$/.test(count) || !/^\d+(\.\d+)?$/.test(price)) return undefined;
  const [whole = '', part = ''] = price.split('.');
  const digits = String(BigInt(whole + part) * BigInt(count)).padStart(part.length + 1, '0');
  return part ? `${digits.slice(0, -part.length)}.${digits.slice(-part.length)}` : digits;
}
