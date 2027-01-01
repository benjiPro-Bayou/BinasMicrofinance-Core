import type { Tone } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';

export type Payment = Schemas['PartnerPayment'];
type What = Schemas['PartnerPaymentStep']['what'];

export const states: Record<Payment['state'], [string, Tone]> = {
  approved: ['Approved', 'wait'], sending: ['On its way', 'wait'], unknown: ['No answer yet, on hold', 'wait'], paid: ['Paid', 'good'], failed: ['Came back', 'bad'],
};
export const steps: Record<What, string> = {
  booked: 'Taken from the account', sent: 'Sent to the partner', no_answer: 'No clear answer, the money is on hold', not_sent: 'The partner did not get it', asked: 'Asked the partner again, no answer', other_partner: 'Given to the second partner',
  paid: 'The partner paid it', failed: 'The money is back in the account', decided: 'Decided by staff',
};
const problems: Record<string, string> = {
  no_connection: 'No connection', no_access: 'The access did not work', wrong_setting: 'A setting is wrong', no_answer: 'No answer in time', answer_unreadable: 'The answer could not be read', code_not_known: 'A code that we do not know', stopped: 'The partner was stopped',
};
/** What we say about a message that went wrong, or the words of somebody. */
export const why = (text: string) => problems[text] ?? text;
