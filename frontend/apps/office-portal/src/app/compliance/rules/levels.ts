import type { Schemas } from '@binas/api-client';
import { needsOf, type Need } from '@binas/staff-web/clients/words';

type Rules = Schemas['ClientRules'];
export type Kind = 'person' | 'company';
/** From when on something is needed: never, of everybody, or from a level on. A higher level always needs what the lower one needs. */
export type From = '' | 'all' | '1' | '2' | '3';
export type Froms = Partial<Record<Need, From>>;

export const fromsOf = (rules: Rules, kind: Kind): Froms => Object.fromEntries(needsOf(kind).map((need) => {
  if (rules[kind].includes(need)) return [need, 'all'];
  const n = rules.levels.findIndex((l) => l[kind]?.includes(need));
  return [need, n < 0 ? '' : String(n + 1) as From];
}));

/** The first level that a company can have. */
export const firstForCompanies = (rules: Rules) => rules.levels.findIndex((l) => l.company) + 1;

const list = (froms: Froms, fits: (from: From) => boolean) => (Object.entries(froms) as [Need, From][]).filter(([, from]) => fits(from)).map(([need]) => need);

/** The rules with what is needed from which level on. */
export function withFroms(rules: Rules, person: Froms, company: Froms, companiesFrom: number): Rules {
  const upTo = (level: number) => (from: From) => from !== '' && from !== 'all' && Number(from) <= level;
  return {
    ...rules, person: list(person, (f) => f === 'all'), company: list(company, (f) => f === 'all'),
    levels: rules.levels.map((l, n) => ({ ...l, person: list(person, upTo(n + 1)), company: n + 1 >= companiesFrom ? list(company, upTo(n + 1)) : undefined })),
  };
}
