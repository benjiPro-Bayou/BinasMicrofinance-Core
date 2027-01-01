import type { Tone } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';

export const home = '/back-office/complaints';
export type Complaint = Schemas['Complaint'];

export const about: Record<Schemas['ComplaintAbout'], string> = { payment: 'A payment', loan: 'A loan', fee: 'A fee', account: 'An account', person: 'A person', other: 'Something else' };
export const came: Record<Schemas['ComplaintCame'], string> = { branch: 'At the branch', phone: 'Phone', letter: 'Letter', other_person: 'Somebody else for the client', app: 'Client app' };
export const ways: Record<Schemas['ComplaintWay'], string> = { sms: 'SMS', phone: 'Phone', letter: 'Letter' };
export const results: Record<Schemas['ComplaintResult'], [string, Tone]> = { right: ['Client is right', 'good'], partly: ['Partly right', 'wait'], not_right: ['Client is not right', 'off'] };
export const events: Record<Schemas['ComplaintEvent']['what'], string> = { taken: 'Written down', passed: 'Passed on', answered: 'Answered' };

export function stateOf(c: Complaint): [string, Tone] {
  if (c.state === 'answered') return ['Answered', 'good'];
  return c.late ? ['Late', 'bad'] : c.waits ? ['Answer waits', 'wait'] : ['Open', 'wait'];
}
export const options = <T extends string>(of: Record<T, string>) => (Object.entries(of) as [T, string][]).map(([value, name]) => ({ value, name }));
