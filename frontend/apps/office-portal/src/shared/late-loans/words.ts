import type { Tone } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';

export const home = '/back-office/late-loans';
export type LateLoan = Schemas['LateLoan'];
export type Full = Schemas['LateLoanFull'];
export type Known = { a: Full; done: () => void };
export type LateEvent = Schemas['LateEvent'];

export const steps: Record<Schemas['RecoveryStepWhat'], string> = { message: 'Message', call: 'Call', visit: 'Visit and written promise', letter: 'Letter', notice: 'New terms, or last letter', decision: 'Decision' };
export const whos: Record<Schemas['RecoveryStepWho'], string> = { system: 'The system', officer: 'Loan officer', manager: 'Branch manager', committee: 'Committee' };
export const promiseStates: Record<Schemas['PromiseState'], [string, Tone]> = { waiting: ['Waits', 'wait'], kept: ['Kept', 'good'], broken: ['Not kept', 'bad'], replaced: ['New promise since', 'off'] };
export const letters: Record<Schemas['LateLetterKind'], string> = { first: 'First reminder', second: 'Second reminder', guarantor: 'To the guarantor', last: 'Last letter before court' };
export const ways: Record<Schemas['LateLetterWay'], string> = { paper: 'On paper, signed', sms: 'SMS' };
export const hows: Record<Schemas['ContactHow'], string> = { call: 'Call', visit: 'Visit', branch: 'At the branch' };
export const spoke: Record<Schemas['ContactWho'], string> = { client: 'The client', guarantor: 'A guarantor', family: 'Family, who hears nothing about the loan', nobody: 'Nobody' };
export const reasons: Record<Schemas['DelayReason'], string> = { illness: 'Illness', bad_sales: 'Bad sales', lost_job: 'Lost job', harvest: 'Harvest is late', disagrees: 'Does not agree', moved: 'Moved away', other: 'Something else' };
export const decisions: Record<Schemas['LateDecision'], string> = { new_terms: 'New terms', guarantor: 'Ask the guarantor to pay', security: 'Take the security', court: 'Go to court', write_off: 'Write off', wait: 'Wait' };
export const courts: Record<Schemas['CourtState'], [string, Tone]> = { open: ['Open', 'wait'], won: ['Won', 'good'], lost: ['Lost', 'bad'], settled: ['Agreed with the client', 'good'] };
export const securities: Record<Schemas['LateSecurity']['state'], [string, Tone]> = { here: ['With the owner', 'off'], taken: ['Taken', 'wait'], sold: ['Sold', 'good'], returned: ['Given back', 'off'] };
export const events: Record<LateEvent['what'], string> = {
  late: 'The loan became late', message: 'Reminder by the system', contact: 'Contact', letter: 'Letter', decision: 'Decision', promise_kept: 'Promise kept', promise_broken: 'Promise not kept', over: 'Not late any more',
  court: 'Court', taken: 'Security taken', sold: 'Security sold', returned: 'Security given back',
};

export const options = <T extends string>(of: Record<T, string | [string, Tone]>) => (Object.entries(of) as [T, string | [string, Tone]][]).map(([value, name]) => ({ value, name: typeof name === 'string' ? name : name[0] }));
