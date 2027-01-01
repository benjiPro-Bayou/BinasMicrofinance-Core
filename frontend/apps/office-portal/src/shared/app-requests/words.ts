import type { Tone } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { stages } from '@binas/staff-web/loans/words';

export const home = '/back-office/app-requests';
export type Request = Schemas['ClientRequest'];

export const whats: Record<Schemas['ClientRequestWhat'], string> = { loan: 'A loan', savings: 'A savings account', fixed_deposit: 'A fixed deposit', recurring_deposit: 'A recurring deposit', share: 'Shares', data: 'A correction' };
export const fields: Record<NonNullable<Schemas['ClientRequestDetails']['field']>, string> = { name: 'The name', mobile: 'The phone number', email: 'The email address', address: 'The address', paper: 'A paper', other: 'Something else' };
const states: Record<Schemas['ClientRequestState'], [string, Tone]> = { open: ['Open', 'wait'], working: ['Application made', 'info'], done: ['Done', 'good'], refused: ['Refused', 'bad'], withdrawn: ['Taken back by the client', 'off'] };

/** After an application was made, its stage says how far it is. */
export const stateOf = (r: Request): [string, Tone] => (r.waits ? ['Waits for approval', 'wait'] : r.state === 'working' && r.stage ? stages[r.stage] : states[r.state]);
/** Where staff do the work that a client asked for. */
export const workOf = (r: Request): [string, string] | undefined => ({
  loan: undefined,
  savings: ['Open the account', `/back-office/savings/new?client=${r.client.id}`],
  fixed_deposit: ['Open the deposit', `/back-office/fixed-deposits/new?client=${r.client.id}`],
  recurring_deposit: ['Open the deposit', `/back-office/recurring-deposits/new?client=${r.client.id}`],
  share: ['Open the share account', `/back-office/shares/new?client=${r.client.id}`],
  data: ['Change the data', `/back-office/clients/${r.client.id}/edit`],
} satisfies Record<Schemas['ClientRequestWhat'], [string, string] | undefined>)[r.what];
