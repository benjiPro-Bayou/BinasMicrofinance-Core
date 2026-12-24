import { fullDay } from '@binas/format';
import type { Tone } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { countryName } from '@binas/staff-web/clients/countries';

export type Hit = Schemas['WatchHit'];
export type List = Schemas['WatchList'];
export type Load = Schemas['WatchLoad'];
type Name = Schemas['WatchName'];

export const home = '/compliance/watch-list';
export const listKinds: Record<Schemas['WatchListKind'], [name: string, what: string]> = {
  sanctions: ['Sanctions', 'Who is on it cannot become a client'], public_office: ['Public office', 'May become a client, with a closer look'], own: ['Own list', 'Names that this institution keeps out'],
};
export const answers: Record<Schemas['WatchHitState'], [string, Tone]> = { open: ['Not decided', 'wait'], cleared: ['Somebody else', 'good'], confirmed: ['The same', 'bad'] };
export const loadStates: Record<Schemas['WatchLoadState'], [string, Tone]> = { ready: ['Not in use yet', 'wait'], in_use: ['In use', 'good'], replaced: ['Used before', 'off'], old: ['Out of date', 'off'] };
export const differs: Record<Schemas['WatchAlike']['differs'][number], string> = { spelling: 'Spelling', birth: 'Birth', country: 'Country', kind: 'Person or company' };
export const nameKinds: Record<Name['kind'], string> = { person: 'Person', company: 'Company', unknown: 'Not known' };

/** Lists give days or only years of birth. */
export const born = (n: Name) => (n.born ?? []).map((b) => (b.length === 10 ? fullDay(b) : b)).join(', ');
export const from = (n: Name) => (n.countries ?? []).map((c) => (c.length === 2 ? countryName(c) : c)).join(', ');
export const count = (n: number) => n.toLocaleString('en');
export const some = (n: number) => (n > 1000 ? 'Over 1,000' : count(n));
