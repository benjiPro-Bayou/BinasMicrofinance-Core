import type { Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { typed } from '@binas/staff-web/amounts';
import type { FileFacts } from '@binas/staff-web/clients/files';

export type Input = Schemas['LoanApplicationInput'];
type Answer = Schemas['LoanGuarantorAnswer'];
/** One loan: of the client alone or of one member of a group. A member can be left out. */
export type Member = { client: Choice; takes: boolean; amount: string; purpose: string; income: string; expenses: string; other_loans: string; bureau_agreed_on: string; bureau_asked_on: string; bureau_says: string };
export type Guarantor = { client?: Choice; amount: string; relationship: string; answer: Answer };
export type Security = { owner?: Choice; item: string; amount: string };
export type Kind = 'person' | 'company' | 'group';
export type Entry = {
  kind: Kind; client?: Choice; officer?: Choice; product: string; count: string; rate: string; payout: string; first: string; sector: string; employer: string; note: string;
  members: Member[]; guarantors: Guarantor[]; security: Security[]; files: FileFacts[]; replaces: string[];
};

export const newMember = (client: Choice): Member => ({ client, takes: true, amount: '', purpose: '', income: '', expenses: '', other_loans: '', bureau_agreed_on: '', bureau_asked_on: '', bureau_says: '' });
export const emptyEntry = (payout: string): Entry => ({ kind: 'person', product: '', count: '', rate: '', payout, first: '', sector: '', employer: '', note: '', members: [], guarantors: [], security: [], files: [], replaces: [] });

const some = (text: string) => typed(text) || undefined;
const words = (text: string) => text.trim() || undefined;

/** The form as the core wants it. Empty fields are left out, and the core says when one is needed. */
export function toInput(e: Entry, version: number): Input {
  return {
    version, client_id: e.client?.id ?? '', product_id: e.product, officer_id: e.officer?.id ?? '', payout_on: e.payout, first_on: e.first || undefined, count: /^\d+$/.test(e.count) ? Number(e.count) : undefined, rate: some(e.rate),
    sector: words(e.sector), employer: words(e.employer), note: words(e.note), files: e.files.map((f) => f.id),
    members: e.members.filter((m) => m.takes).map((m) => ({ client_id: m.client.id, amount: typed(m.amount), purpose: words(m.purpose), income: some(m.income), expenses: some(m.expenses), other_loans: some(m.other_loans),
      bureau_agreed_on: m.bureau_agreed_on || undefined, bureau_asked_on: m.bureau_asked_on || undefined, bureau_says: words(m.bureau_says) })),
    guarantors: e.guarantors.map((g) => ({ client_id: g.client?.id ?? '', amount: typed(g.amount), relationship: g.relationship, answer: g.answer })),
    replaces: e.replaces.length ? e.replaces : undefined,
    security: e.security.map((s) => ({ client_id: s.owner?.id ?? '', item_id: s.item, amount: typed(s.amount) })),
  };
}

/** A saved application, or one that was sent back, as the form has it. */
export function fromInput(input: Input, kind: Kind, names: Map<string, Choice>, officer: Choice | undefined, files: FileFacts[]): Entry {
  const who = (id: string): Choice => names.get(id) ?? { id, name: 'Unknown client' };
  return {
    kind, client: who(input.client_id), officer, product: input.product_id, count: input.count ? String(input.count) : '', rate: input.rate ?? '', payout: input.payout_on, first: input.first_on ?? '',
    sector: input.sector ?? '', employer: input.employer ?? '', note: input.note ?? '', files, replaces: input.replaces ?? [],
    members: input.members.map((m) => ({ client: who(m.client_id), takes: true, amount: m.amount, purpose: m.purpose ?? '', income: m.income ?? '', expenses: m.expenses ?? '', other_loans: m.other_loans ?? '',
      bureau_agreed_on: m.bureau_agreed_on ?? '', bureau_asked_on: m.bureau_asked_on ?? '', bureau_says: m.bureau_says ?? '' })),
    guarantors: input.guarantors.map((g) => ({ client: who(g.client_id), amount: g.amount, relationship: g.relationship, answer: g.answer })),
    security: input.security.map((s) => ({ owner: who(s.client_id), item: s.item_id, amount: s.amount })),
  };
}

export type Part = 'client' | 'terms' | 'security' | 'more' | 'review';
/** Where a field of the core stands in the form. */
export function partOf(field: string): Part {
  const name = field.split('.')[0]!;
  if (['client_id', 'product_id', 'officer_id'].includes(name)) return 'client';
  if (['members', 'count', 'rate', 'payout_on', 'first_on', 'replaces'].includes(name)) return 'terms';
  if (['guarantors', 'security'].includes(name)) return 'security';
  return ['sector', 'employer', 'note', 'files'].includes(name) ? 'more' : 'review';
}

/** Puts the members of a group into the form and keeps what is written already. */
export function withMembers(e: Entry, all: Choice[]): Member[] {
  const known = new Map(e.members.map((m) => [m.client.id, m]));
  const fresh = e.members.length === 0;
  return all.map((c) => (known.has(c.id) ? { ...known.get(c.id)!, client: c } : { ...newMember(c), takes: fresh }));
}
