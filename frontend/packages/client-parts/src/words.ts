import { t } from '@binas/languages';
import type { Account, Card, Line, Product, Request } from './server';
import { addAmounts } from './amounts';
import { dayText } from './say';

export type Tone = 'good' | 'bad' | 'wait' | 'info';
/** The colors of a card. */
export type LookName = 'Sapphire' | 'Midnight' | 'Pearl' | 'Gold' | 'Emerald' | 'Wine';

export type Kind = Account['kind'];
export const kindName = (kind: Kind) => ({ savings: () => t('Savings account'), fixed_deposit: () => t('Fixed deposit'), recurring_deposit: () => t('Recurring deposit'), share: () => t('Shares'), loan: () => t('Loan') })[kind]();
export const kindIcon = { savings: 'piggy-bank', fixed_deposit: 'lock-keyhole', recurring_deposit: 'calendar-sync', share: 'pie-chart', loan: 'hand-coins' } as const;

/** The same names stand on the PDF, see kinds in backend/client/internal/paper. A test there compares them. */
const MOVES: Record<string, () => string> = {
  deposit: () => t('Money in'), withdrawal: () => t('Money out'), transfer: () => t('Transfer'), interest: () => t('Interest'), tax: () => t('Tax'), overdraft: () => t('Interest on the overdraft'), charge: () => t('Fee'), charge_tax: () => t('Tax on a fee'),
  opening: () => t('Balance brought over'), unclaimed: () => t('Moved to unclaimed money'), shares: () => t('Shares'), dividend: () => t('Dividend'), loan: () => t('Loan paid out'), loan_payment: () => t('Loan payment'), money_back: () => t('Money given back'), security_sale: () => t('Sale of a security'),
  loan_payout: () => t('Loan paid out'), loan_part: () => t('Part of the loan paid out'), loan_cancelled: () => t('Loan given back'), loan_applied: () => t('Loan payment'), loan_closing: () => t('Loan paid back early'),
  loan_goodwill: () => t('Relief'), loan_waiver: () => t('Relief'), loan_refund: () => t('Money given back'), loan_undoing: () => t('Correction'), loan_terms: () => t('New terms'), loan_written_off: () => t('Written off'), loan_sold: () => t('Loan sold'), loan_recovery: () => t('Loan payment'),
  loan_brought: () => t('Balance brought over'), loan_stopped: () => t('Correction'), loan_charge: () => t('Fee'),
  share_purchase: () => t('Shares bought'), share_return: () => t('Shares given back'), share_opening: () => t('Balance brought over'),
};
export const lineTitle = (l: Line) => { const name = MOVES[l.kind]?.() ?? l.kind; return l.undoes ? `${t('Correction')}: ${name}` : name; };
export function lineIcon({ kind }: Line) {
  if (kind === 'deposit') return 'arrow-down-to-line';
  if (kind === 'withdrawal') return 'arrow-up-from-line';
  if (kind === 'transfer') return 'arrow-left-right';
  if (kind === 'interest' || kind === 'dividend') return 'percent';
  if (kind === 'tax' || kind === 'overdraft' || kind.startsWith('charge') || kind === 'loan_charge') return 'badge-percent';
  if (kind === 'loan' || kind.startsWith('loan_')) return 'hand-coins';
  if (kind.startsWith('share')) return 'pie-chart';
  return 'receipt';
}

export const COLORS: { id: NonNullable<Card['color']>; look: LookName; name: () => string }[] = [
  { id: 'blue', look: 'Sapphire', name: () => t('Blue') }, { id: 'dark', look: 'Midnight', name: () => t('Dark blue') }, { id: 'light', look: 'Pearl', name: () => t('Light') },
  { id: 'gold', look: 'Gold', name: () => t('Gold') }, { id: 'green', look: 'Emerald', name: () => t('Green') }, { id: 'red', look: 'Wine', name: () => t('Red') },
];
/** The color that the client chose. Otherwise cards of one kind have one color, and several savings accounts take turns. */
export function lookOf(a: Account & { card?: Card }, all: Account[]): LookName {
  const chosen = COLORS.find((c) => c.id === a.card?.color);
  if (chosen) return chosen.look;
  if (a.kind === 'fixed_deposit') return 'Emerald';
  if (a.kind === 'recurring_deposit') return 'Pearl';
  if (a.kind === 'share') return 'Gold';
  if (a.kind === 'loan') return 'Wine';
  return all.filter((x) => x.kind === 'savings').findIndex((x) => x.id === a.id) % 2 ? 'Midnight' : 'Sapphire';
}
/** What the accounts of the chosen ones come to, in one currency. */
export const sumOf = (list: Account[], currency: string, what: 'balance' | 'free') => addAmounts(['0.00', ...list.filter((a) => a.currency === currency).map((a) => a[what])]);

type Unit = NonNullable<Product['unit']>;
export function timeText(n: number, unit: Unit = 'months') {
  if (n === 1) return { days: () => t('1 day'), weeks: () => t('1 week'), months: () => t('1 month'), years: () => t('1 year') }[unit]();
  return { days: () => t('{n} days', { n }), weeks: () => t('{n} weeks', { n }), months: () => t('{n} months', { n }), years: () => t('{n} years', { n }) }[unit]();
}
export function oftenText(every = 1, unit: Unit = 'months') {
  if (every !== 1) return t('Every {time}', { time: timeText(every, unit) });
  return { days: () => t('Every day'), weeks: () => t('Every week'), months: () => t('Every month'), years: () => t('Every year') }[unit]();
}

/** How far a request is, in words of a client. */
export function requestState(r: Request): [Tone, string] {
  if (r.state === 'done') return ['good', t('Done')];
  if (r.state === 'refused') return ['bad', t('Refused')];
  if (r.state === 'withdrawn') return ['info', t('Taken back')];
  if (r.state === 'open') return ['wait', t('Waiting')];
  switch (r.stage) {
    case 'contact': case 'documents': return ['wait', t('In work')];
    case 'checks': return ['wait', t('Being checked')];
    case 'offer': return ['good', t('Approved')];
    case 'ready': return ['good', t('Ready to pay out')];
    case 'paid': return ['good', t('Paid out')];
    case 'rejected': return ['bad', t('Refused')];
    case 'withdrawn': return ['info', t('Taken back')];
    default: return ['wait', t('In work')];
  }
}
export const requestGoesOn = (r: Request) => r.state === 'open' || (r.state === 'working' && ['contact', 'documents', 'checks'].includes(r.stage ?? 'contact'));
export const requestTitle = (r: Request) => (r.what === 'data' ? t('A correction of my data') : r.product ?? kindName(r.what));
export const fields = (): { id: NonNullable<Request['details']['field']>; label: string }[] => [
  { id: 'address', label: t('Address') }, { id: 'email', label: t('Email') }, { id: 'name', label: t('Name') }, { id: 'paper', label: t('ID or another paper') }, { id: 'mobile', label: t('Mobile number') }, { id: 'other', label: t('Something else') },
];
export const until = (day: string) => t('until {when}', { when: dayText(day) });
