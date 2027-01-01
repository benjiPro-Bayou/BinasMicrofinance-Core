import type { Tone } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';

export type Payment = Schemas['PartnerPayment'];
export type Arrival = Schemas['PartnerArrival'];
export type Dispute = Schemas['PartnerDispute'];
type What = Schemas['PartnerPaymentStep']['what'];

export const states: Record<Payment['state'], [string, Tone]> = {
  approved: ['Approved', 'wait'], sending: ['On its way', 'wait'], unknown: ['No answer yet, on hold', 'wait'], paid: ['Paid', 'good'], failed: ['Came back', 'bad'],
};
export const steps: Record<What, string> = {
  booked: 'Taken from the account', sent: 'Sent to the partner', no_answer: 'No clear answer, the money is on hold', not_sent: 'The partner did not get it', asked: 'Asked the partner again, no answer', other_partner: 'Given to the second partner',
  paid: 'The partner paid it', failed: 'The money is back in the account', decided: 'Decided by staff', returned: 'The partner gave money back',
};
export const reasons: Record<Dispute['reason'], string> = { wrong_account: 'Paid into a wrong account', twice: 'Paid twice', not_received: 'The receiver got nothing', not_allowed: 'The client did not allow it', other: 'Something else' };
export const outcomes: Record<NonNullable<Dispute['outcome']>, string> = { given_back: 'All of it was given back', partly: 'A part was given back', refused: 'It was refused', withdrawn: 'It was withdrawn' };
/** Pages of the office portal. */
const home = '/accounting/partner-payments';
export const pages = { payment: (id: string) => `${home}/${id}`, arrival: (id: string) => `${home}/came/${id}`, dispute: (id: string) => `${home}/disputes/${id}` };
const problems: Record<string, string> = {
  no_connection: 'No connection', no_access: 'The access did not work', wrong_setting: 'A setting is wrong', no_answer: 'No answer in time', answer_unreadable: 'The answer could not be read', code_not_known: 'A code that we do not know', stopped: 'The partner was stopped',
};
/** What we say about a message that went wrong, or the words of somebody. */
export const why = (text: string) => problems[text] ?? text;
