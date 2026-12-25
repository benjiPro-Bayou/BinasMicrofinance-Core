import type { Tone } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';

export type Limit = Schemas['OfficeLimit'];
export type Special = Schemas['SpecialLimit'];
export type Exception = Schemas['LimitException'];
export type Block = Schemas['ClientBlock'];
export type State = Schemas['LimitState'];
export type Level = Schemas['BlockLevel'];
type Channel = Schemas['PayChannel'];

export const states: Record<State, [name: string, tone: Tone]> = { active: ['Active', 'good'], waiting: ['Starts later', 'wait'], ended: ['Ended', 'off'] };
export const kinds: Record<Schemas['LimitKind'], [name: string, note: string]> = {
  cash_at: ['Cash at the branch', 'Counts the cash that the branch pays out, also to clients of other branches'],
  clients_of: ['Clients of the branch', 'Counts what its own clients take out, in every branch and channel'],
};
export const reasons: Record<Schemas['LimitReason'], string> = {
  security: 'Security problem in the area', little_cash: 'Branch has little cash', fraud: 'Suspected fraud', authority: 'Request of an authority', system: 'System problem', other: 'Other, with a note',
};
export const specialReasons: Record<Schemas['SpecialReason'], string> = { tax_payer: 'High tax payer', exporter: 'Exporter', public_body: 'Public body', other: 'Other, with a note' };
export const exceptionReasons: Record<Schemas['ExceptionReason'], string> = { hospital: 'Hospital bill', funeral: 'Funeral', business: 'Business payment', other: 'Other, with a note' };
export const exceptionStates: Record<Exception['status'], [name: string, tone: Tone]> = { open: ['Not used yet', 'good'], used: ['Used', 'off'], over: ['Day is over', 'off'] };
export const hours: Record<Schemas['LimitHours'], string> = { all: 'All day', outside: 'Outside working hours' };

/** Ways to pay, and whether they are in use already. */
export const channels: Record<Channel, [name: string, works: boolean]> = {
  teller: ['Branch staff', true], standing: ['Standing instructions', true], app: ['Client app', false], web: ['Online banking', false], field: ['Field officer app', false], agent: ['Agents', false], card: ['Cards', false], partner: ['Partners', false],
};

export const levels: Record<Level, string> = { services: 'No new services', money: 'No money out', access: 'No access' };
/** What clients can still do, for each level of a block. */
export const clientCan: [what: string, ...can: [services: boolean, money: boolean, access: boolean]][] = [
  ['Repay a loan', true, true, true], ['Receive money and salary', true, true, true], ['Complain and get help', true, true, true], ['Open the app and online banking', true, true, false],
  ['Take out cash, transfer, pay bills', true, false, false], ['Get a new loan or account', false, false, false],
];
export const whos: Record<Schemas['BlockWho'], string> = { all: 'All clients', product: 'Clients with one product', level: 'Clients of one level', companies: 'Companies only' };
export const whoOf = (b: Pick<Block, 'who' | 'product' | 'client_level'>) =>
  b.who === 'product' && b.product ? `Clients with ${b.product.name}` : b.who === 'level' && b.client_level ? `Clients with the level ${b.client_level}` : whos[b.who];

export const options = <K extends string>(words: Record<K, string | readonly [string, ...unknown[]]>) =>
  (Object.entries(words) as [K, string | readonly [string, ...unknown[]]][]).map(([value, name]) => ({ value, name: typeof name === 'string' ? name : name[0] }));

/** The names of some offices. Many of them become a number. */
export const placesOf = (offices: { name: string }[], most = 3) => (offices.length <= most ? offices.map((o) => o.name).join(', ') : `${offices.slice(0, most - 1).map((o) => o.name).join(', ')} and ${offices.length - most + 1} more`);
export const channelsOf = (some?: Channel[]) => (some ? some.map((c) => channels[c][0]).join(', ') : 'All channels');

const two = (n: number) => String(n).padStart(2, '0');
/** A moment as a field for day and time shows it, by the clock of this computer, and back. */
export function toField(moment?: string) {
  if (!moment) return '';
  const at = new Date(moment);
  return `${at.getFullYear()}-${two(at.getMonth() + 1)}-${two(at.getDate())}T${two(at.getHours())}:${two(at.getMinutes())}`;
}
export function fromField(text: string) {
  const at = new Date(text);
  return Number.isNaN(at.getTime()) ? undefined : at.toISOString();
}

/** What clients read, with the end and the help number in their places. */
export const filled = (text: string, until: string, phone = 'the help number') => text.replaceAll('[until]', until).replaceAll('[phone]', phone);

const languages = new Intl.DisplayNames(['en'], { type: 'language' });
export const languageName = (code: string) => { try { return languages.of(code) ?? code; } catch { return code; } };
