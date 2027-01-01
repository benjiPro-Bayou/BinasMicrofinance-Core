import type { Tone } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount } from '../amounts';
import { fullDay } from '../parts';

export { some } from '@binas/staff-web/requests';

export type Stage = Schemas['LoanStage'];
export const stages: Record<Stage, [name: string, tone: Tone]> = {
  contact: ['First talk', 'info'], documents: ['Papers', 'info'], checks: ['Checks and decision', 'wait'], offer: ['Client reads the facts', 'wait'], ready: ['Ready to pay out', 'good'],
  rejected: ['Rejected', 'bad'], withdrawn: ['Withdrawn', 'off'], paid: ['Paid out', 'good'],
};
/** The stages that somebody can choose. The others come by a decision or an answer. */
export const early = ['contact', 'documents', 'checks'] as const;
export const isOpen = (stage: Stage) => stage !== 'rejected' && stage !== 'withdrawn' && stage !== 'paid';

export const checkNames: Record<Schemas['LoanCheck']['what'], string> = {
  client: 'Client', cycle: 'Number of the loan', active_loans: 'Loans at the same time', product_mix: 'Products together', age: 'Age', employer: 'Employer', guarantors: 'Guarantors', security: 'Security', income: 'Income',
  debt: 'Share of debt', capital: 'Own capital', one_client: 'Limit for one client', connected: 'Limit for connected clients', staff: 'Limit for staff and directors', sector: 'Limit for the business sector',
  committee: 'Credit committee', bureau: 'Credit bureau', score: 'Score', replaces: 'Older loans', losses: 'Lost loans', savings: 'Savings held',
};
export const results: Record<Schemas['LoanCheck']['result'], [name: string, tone: Tone]> = { stops: ['Stops', 'bad'], higher: ['Committee decides', 'wait'], look: ['Please look', 'info'], fine: ['Fine', 'good'] };
export const answers: Record<Schemas['LoanGuarantorAnswer'], [name: string, tone: Tone]> = { waiting: ['No answer yet', 'wait'], yes: ['Said yes', 'good'], no: ['Said no', 'bad'] };
export const whys: Record<Schemas['ClientConnectionWhy'], string> = { same_owner: 'The same owner', family: 'Family', same_money: 'Live on the same money', guarantee: 'Pay for each other', director: 'Director of the institution' };
export const limitNames: Record<Schemas['LoanLimitUse']['what'], string> = { one_client: 'One client', connected: 'Connected clients together', staff: 'Staff and directors together', sector: 'One business sector' };

export const loanHome = '/back-office/loans';
export const placeOfLoan = (id: string) => `${loanHome}/${id}`;
export const loanStates: Record<Schemas['LoanStatus'], [name: string, tone: Tone]> = { active: ['Running', 'good'], closed: ['Paid back', 'off'], cancelled: ['Given back', 'off'], written_off: ['Written off', 'bad'], sold: ['Sold', 'off'] };
/** How late a loan is, in the groups of the portfolio at risk. */
export const daysLate = (from: number, to?: number) => (to === undefined ? `Over ${from - 1} days` : `${from} to ${to} days`);
export const partStates: Record<Schemas['LoanPart']['status'], [name: string, tone: Tone]> = { waiting: ['Waits', 'wait'], paid: ['Paid out', 'good'], dropped: ['Not needed', 'off'] };
export const loanMoves: Record<Schemas['LoanMovementKind'], string> = { payout: 'Paid out into', part: 'Next part paid out into', cancelled: 'Given back from', applied: 'Money paid ahead was used',
  payment: 'Payment from', closing: 'Last payment, before the end, from', goodwill: 'Paid by the institution as goodwill', waiver: 'Not asked any more', refund: 'Given back into', undoing: 'Taken back',
  terms: 'New terms', written_off: 'Written off', sold: 'Sold', recovery: 'Paid after the loss, from', brought: 'From the old system', stopped: 'The client died, nothing is added', charge: 'Added by hand' };
/** Cash has no account that it came from, but a receipt. */
export const moveName = (m: Schemas['LoanMovement']) => (m.receipt ? `${loanMoves[m.kind].replace(/,? from$/, '')}${m.kind === 'undoing' ? '' : ' in cash'}, receipt ${m.receipt}` : loanMoves[m.kind]);
export const extras: Record<Schemas['LoanExtra'], string> = { next: 'Pays the next payments', last: 'Ends the loan sooner', all: 'Makes the payments smaller', hold: 'Waits for the next days', refund: 'Is not taken' };
export const loanUnits: Record<Schemas['LoanUnit'], [one: string, many: string]> = { days: ['day', 'days'], weeks: ['week', 'weeks'], months: ['month', 'months'] };

export const days = (n: number) => (n === 0 ? 'Since today' : n === 1 ? '1 day' : `${n} days`);

/** Days and amounts stand in a text as the core writes them. */
export const read = (text: string) => text.replace(/\b\d{4}-\d\d-\d\d\b/g, (d) => fullDay(d)).replace(/\b([A-Z]{3}) (\d+(?:\.\d+)?)/g, (_, currency: string, sum: string) => `${currency} ${amount(sum)}`);

/** What stops an application first, what is fine last. */
export function bySeverity(checks: Schemas['LoanCheck'][]) {
  const order = Object.keys(results);
  return [...checks].sort((a, b) => order.indexOf(a.result) - order.indexOf(b.result));
}
