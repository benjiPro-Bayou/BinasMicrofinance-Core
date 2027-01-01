import { Chip, type Tone } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';

export const phones = '/administration/client-phones';
export const placeOfPhone = (registration: string) => `/back-office/clients/phones/${registration}`;
export type Registration = Schemas['PhoneRegistration'];
type State = Schemas['PhoneState'];

export const states: Record<State, [string, Tone]> = { started: ['Not finished', 'off'], waiting: ['Waiting', 'wait'], active: ['Active', 'good'], blocked: ['Blocked', 'bad'], removed: ['Removed', 'off'], refused: ['Refused', 'bad'] };
export const proofs: Record<Schemas['PhoneProofKind'], string> = { old_phone: 'Yes on the old phone', papers: 'Pictures of the ID and the face', branch: 'At a branch' };
export const ends: Record<Schemas['PhoneEnd'], string> = {
  lost: 'Lost', stolen: 'Stolen', sold: 'Sold or given away', not_me: 'The client did not register it', fraud: 'Suspected fraud', by_client: 'Taken out by the client', replaced: 'Another phone took its place', old_phone_said_no: 'The old phone said no',
  not_finished: 'Not finished in time', decided: 'Refused by staff', reset: 'The access to the app was taken away', joined: 'The client joined again',
};
export const blocks: Record<Schemas['PhoneBlock']['reason'], string> = { lost: ends.lost, stolen: ends.stolen, sold: ends.sold, not_me: ends.not_me, fraud: ends.fraud };
export const checks: Record<Schemas['PhoneChecked'], string> = { questions: 'Control questions', id_at_branch: 'ID at the branch' };
export const uses: Record<Schemas['PhoneUse']['what'], string> = { join: 'Joined the app', new_phone: 'New phone', sign_in: 'Sign in', sign_out: 'Sign out', change: 'PIN or password changed', payment: 'Payment', answer: 'Answer for another phone', forgot: 'Forgotten PIN or password' };
export const results: Record<Schemas['PhoneUse']['result'], [string, Tone]> = { done: ['Done', 'good'], wrong: ['Wrong', 'bad'], locked: ['Locked', 'bad'], refused: ['Refused', 'bad'] };
export const alerts: Record<Schemas['PhoneAlert']['kind'], string> = { many_clients: 'Many clients on one phone', changed_system: 'Changed system', changed_app: 'Changed app', stopped_by_client: 'Stopped by the client', pin_locked: 'PIN locked three times' };
export const happened: Record<Schemas['PhoneAlert']['happened'], string> = { waits: 'The new registration waits', refused: 'The app was refused', lower_limit: 'Lower limit', nothing: 'Only this alert', locked: 'The client needs a new PIN' };

export const options = <T extends string>(of: Record<T, string>) => (Object.entries(of) as [T, string][]).map(([value, name]) => ({ value, name }));
/** Staff see only the last signs of the number of a phone. */
export const Number = ({ last4 }: { last4: string }) => <span className="num">•••• {last4}</span>;
export const PhoneState = ({ of }: { of: Registration }) => <><Chip tone={states[of.state][1]}>{states[of.state][0]}</Chip>{of.waits && <small> Request {of.waits.number} waits</small>}</>;
export const systemOf = (p: { system: string; system_version: string }) => (p.system === 'web' ? 'Online banking' : `${p.system === 'ios' ? 'iOS' : 'Android'} ${p.system_version}`.trim());
export const safetyOf = (p: { changed_system: boolean; changed_app: boolean }): [string, Tone] => (p.changed_app ? ['The app is changed', 'bad'] : p.changed_system ? ['The system is changed', 'bad'] : ['Passed', 'good']);
