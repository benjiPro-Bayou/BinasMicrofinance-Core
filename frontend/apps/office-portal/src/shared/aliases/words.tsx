import { Chip, type Tone } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';

export type Alias = Schemas['Alias'];
export type Kind = Schemas['AliasKind'];
type Step = Schemas['AliasStep']['what'];

export const placeOfAlias = (id: string) => `/back-office/clients/aliases/${id}`;
export const kinds: Record<Kind, string> = { phone: 'Phone number', name: 'Chosen name', email: 'Email', national_id: 'National ID', merchant: 'Merchant number', qr: 'QR code' };
/** How a client shows that it is the own one. */
export const proofs: Record<Kind, string> = { phone: 'Code by SMS', name: 'None, first come', email: 'Code by email', national_id: 'A valid ID in the papers', merchant: 'Only for companies', qr: 'None, made by the system' };
export const states: Record<Alias['state'], [string, Tone]> = { waiting: ['Waits for the code', 'wait'], active: ['Active', 'good'], paused: ['Paused', 'bad'], deleted: ['Deleted', 'off'] };
export const listed: Record<Schemas['AliasListedState'], [string, Tone]> = { waiting: ['Will be told', 'wait'], listed: ['On the list', 'good'], problem: ['Not taken', 'bad'], off: ['Not on the list', 'off'] };
export const steps: Record<Step, string> = {
  made: 'Given', proved: 'Proved with a code', accounts: 'Pays into another account', paused: 'Paused', opened: 'Opened again', deleted: 'Deleted', wide: 'The client lets other banks find it', not_wide: 'Other banks do not find it any more',
  listed: 'The national list has it', taken_off: 'Taken off the national list', not_listed: 'The national list did not take it', elsewhere: 'The client took it to another institution',
};
export const options = <T extends string>(of: Record<T, string>) => (Object.entries(of) as [T, string][]).map(([value, name]) => ({ value, name }));
export const AliasState = ({ of }: { of: Alias }) => <><Chip tone={states[of.state][1]}>{states[of.state][0]}</Chip>{of.waits && <small> Request {of.waits.number} waits</small>}</>;
export const Listed = ({ of }: { of: Alias }) => (of.listed && of.listed.state !== 'off' ? <Chip tone={listed[of.listed.state][1]}>{listed[of.listed.state][0]}</Chip> : <>{of.wide ? 'Not yet' : 'No'}</>);
export const paysInto = (of: Alias) => of.accounts.map((a) => `${a.currency} ${a.account.number}`).join(', ');
