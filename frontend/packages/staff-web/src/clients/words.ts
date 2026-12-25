import { shortDay, weekday } from '@binas/format';
import type { Tone } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';

export type Client = Schemas['Client'];
export type Need = Schemas['ClientNeed'];
type Status = Schemas['ClientStatus'];

export const statuses: Record<Status, [string, Tone]> = {
  pending: ['Pending', 'wait'], active: ['Active', 'good'], closed: ['Closed', 'off'], rejected: ['Rejected', 'bad'], withdrawn: ['Withdrawn', 'off'], merged: ['Joined', 'off'], deceased: ['Deceased', 'off'],
};
export const kindNames: Record<Schemas['ClientKind'], string> = { person: 'Person', company: 'Company', group: 'Group', center: 'Center' };
export const risks: Record<Schemas['RiskLevel'], [string, Tone]> = { low: ['Low', 'good'], medium: ['Medium', 'wait'], high: ['High', 'bad'] };

export const paperKinds: Record<Schemas['ClientPaperKind'], string> = {
  identity: 'Identity', photo: 'Photo', signature: 'Signature', address: 'Proof of the address', income: 'Proof of the income', other: 'Other paper',
};
export const addressTypes: Record<Schemas['ClientAddress']['type'], string> = { home: 'Home', business: 'Business', other: 'Other' };
export const settlements: Record<NonNullable<Schemas['ClientAddress']['settlement']>, string> = { town: 'Town', countryside: 'Countryside' };
export const same: Record<Schemas['ClientAlike']['same'][number], string> = {
  paper: 'the same paper', phone: 'the same phone', birth_and_name: 'the same birthday and a name that sounds alike', name: 'a name that sounds alike',
};

/** What a client can need, and in which part of the form it stands. */
export const needs: Record<Need, [name: string, part: 'general' | 'people' | 'address' | 'papers']> = {
  middle_name: ['Middle name', 'general'], local_name: ['Name in its own letters', 'general'], gender: ['Gender', 'general'], citizenship: ['Citizenship', 'general'], marital_status: ['Marital status', 'general'],
  education: ['Education', 'general'], profession: ['Profession', 'general'], classification: ['Classification', 'general'], language: ['Language', 'general'], staff: ['Somebody who looks after the client', 'general'],
  phone: ['Mobile number', 'general'], email: ['Email address', 'general'], income_source: ['Source of the money', 'general'], monthly_income: ['Monthly income', 'general'], founded_on: ['Day of the foundation', 'general'],
  legal_form: ['Legal form', 'general'], business_line: ['Business line', 'general'], family: ['Family', 'people'], owners: ['Real owners', 'people'], address: ['Address', 'address'],
  identity: ['Paper that proves the identity', 'papers'], photo: ['Photo', 'papers'], signature: ['Signature', 'papers'], address_paper: ['Proof of the address', 'papers'], income_paper: ['Proof of the income', 'papers'],
};
const ofCompanies: Need[] = ['owners', 'founded_on', 'legal_form', 'business_line'];
const ofPersons: Need[] = ['middle_name', 'gender', 'citizenship', 'marital_status', 'education', 'profession', 'family'];
export const needsOf = (kind: 'person' | 'company') => (Object.keys(needs) as Need[]).filter((n) => !(kind === 'company' ? ofPersons : ofCompanies).includes(n));

/** What every new client of this kind must have: the rules for all, and the lowest level that is allowed. */
export function needed(rules: Schemas['ClientRules'], kind: 'person' | 'company'): Need[] {
  const lowest = rules.levels[(kind === 'company' ? rules.least_company : rules.least_person) - 1];
  return [...rules[kind], ...(lowest?.[kind] ?? [])];
}

const days = ['Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday', 'Sunday'];
const places = ['first', 'second', 'third', 'fourth', 'last'];
/** When a group meets, in words. */
export function rhythm(s: Schemas['GroupSchedule']) {
  const thing = { day: 'day', week: 'week', month: 'month' }[s.repeats];
  const every = s.every === 1 ? `Every ${thing}` : s.every === 2 ? `Every second ${thing}` : `Every ${s.every} ${thing}s`;
  const on = days[weekday(s.starts_on)];
  const which = s.repeats === 'week' ? ` on ${on}` : s.repeats === 'day' ? '' : s.same_weekday ? ` on the ${places[Math.floor((Number(s.starts_on.slice(8)) - 1) / 7)]} ${on}` : ` on day ${Number(s.starts_on.slice(8))}`;
  return `${every}${which}, ${s.time}`;
}
/** A day with its weekday, such as "Wednesday 30 Dec". */
export const dayName = (day: string) => `${days[weekday(day)]} ${shortDay(day)}`;
