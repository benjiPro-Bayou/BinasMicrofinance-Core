import type { Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { newId } from '../new-id';
import { toSend, type Values } from '../settings/kinds';
import type { FileFacts } from './files';

type Input = Schemas['ClientInput'];
type Table = Schemas['ExtraTableValues'];
export type Kind = 'person' | 'company';
export type PaperKind = Schemas['ClientPaperKind'];

/** Fields as somebody types them, by their name in the contract: "person.first_name", "areas.1". A ticked box is "yes". */
export type Row = Record<string, string>;
/** An address, a member of the family or an owner. An owner can be a client too. */
export type Line = { id: string; row: Row; client?: Choice };
export type Paper = { id: string; kind: PaperKind; row: Row; files: FileFacts[] };
export type Extra = { table: string; id: string; values: Values };

/** The form of a client while somebody fills it in. It can be kept as it is, however little is there. */
export type Entry = {
  kind: Kind;
  office?: Choice;
  staff?: Choice;
  /** The client also works here. */
  employee?: Choice;
  about: Row;
  addresses: Line[];
  family: Line[];
  owners: Line[];
  papers: Paper[];
  extra: Extra[];
  /** Clients who look alike, but are somebody else. */
  seen: string[];
};

export const newAddress = (): Line => ({ id: newId(), row: { type: 'home', current: 'yes' } });
export const newLine = (): Line => ({ id: newId(), row: {} });
export const newPaper = (kind: PaperKind): Paper => ({ id: newId(), kind, row: {}, files: [] });
export const emptyEntry = (): Entry => ({ kind: 'person', about: {}, addresses: [newAddress()], family: [], owners: [], papers: [newPaper('identity')], extra: [], seen: [] });

const boxes = new Set(['dependent', 'controls', 'current', 'much_cash']);

/** Puts the fields together the way the contract has them. What is empty stays out. */
export function build(row: Row): Record<string, unknown> {
  const out: Record<string, unknown> = {};
  for (const [path, text] of Object.entries(row)) {
    const names = path.split('.');
    const last = names.pop()!;
    if (!boxes.has(last) && !text.trim()) continue;
    let place = out;
    for (const name of names) place = (place[name] ??= {}) as Record<string, unknown>;
    place[last] = boxes.has(last) ? text === 'yes' : last === 'years' ? Number(text) : text.trim();
  }
  // An area can be left out in the middle.
  if (out.areas) {
    const areas = out.areas as Record<string, string>;
    out.areas = Array.from({ length: Math.max(...Object.keys(areas).map(Number)) + 1 }, (_, n) => areas[n] ?? '');
  }
  return out;
}

/** The way back: a record of the contract as fields. */
export const spread = (record: object, path = ''): Row => Object.fromEntries(Object.entries(record).flatMap(([name, v]: [string, unknown]) => {
  if (v === undefined || v === null) return [];
  if (typeof v === 'object') return Object.entries(spread(v, `${path}${name}.`));
  return [[path + name, typeof v === 'boolean' ? (v ? 'yes' : '') : String(v)]];
}));

/** Whether somebody wrote more than the form had by itself. */
const written = ({ row, client }: Line) => client !== undefined || Object.entries(row).some(([name, text]) => !['type', 'current', 'country'].includes(name) && text.trim());
const given = (p: Paper) => p.files.length > 0 || Object.values(p.row).some((text) => text.trim());

/** The lines that are sent. Their places are the numbers in the answer of the core. */
export const sentLines = (lines: Line[]) => lines.filter(written);
export const sentPapers = (papers: Paper[]) => papers.filter(given);

/** What the core gets. Country is the one of the office: it counts for a new client where nobody chose another one. */
export function toInput(e: Entry, country: string, version = 0): Input {
  const person = e.kind === 'person';
  const about = Object.fromEntries(Object.entries(e.about).filter(([path]) => !path.startsWith(person ? 'company.' : 'person.')));
  if (person && !version) about['person.citizenship'] ??= country;
  const out = { [e.kind]: {}, ...build(about) } as Partial<Input>;
  if (person && e.employee) out.person!.employee_id = e.employee.id;
  const lines = <T>(list: Line[], more: (l: Line) => object) => sentLines(list).map((l) => ({ ...build(l.row), ...more(l) }) as T);
  return {
    ...out, version, office_id: e.office?.id ?? '', staff_id: e.staff?.id,
    addresses: lines(e.addresses, ({ row }) => ({ current: row.current === 'yes', country: row.country || country, ...(row.country && row.country !== country ? { areas: undefined } : {}) })),
    family: person ? lines(e.family, ({ row }) => ({ dependent: row.dependent === 'yes' })) : undefined,
    owners: person ? undefined : lines(e.owners, ({ id, row, client }) => ({ id, controls: row.controls === 'yes', client_id: client?.id })),
  };
}

export const paperInput = (p: Paper, version = 0): Schemas['ClientPaperInput'] => ({ version, kind: p.kind, status: 'active', ...build(p.row), files: p.files.map((f) => f.id) });

/** The tables of extra fields that this client has. */
export const tablesFor = (form: Schemas['ClientForm'], kind: Kind) => form.tables.filter((t) => t.kind === 'all' || t.kind === kind).map((t) => t.table);

/** The whole registration. A table with one row has the number of the client as its row. */
export function toRegistration(e: Entry, id: string, country: string, tables: Table[]): Schemas['ClientRegistration'] {
  const extra = e.extra.flatMap((x) => {
    const table = tables.find((t) => t.id === x.table);
    const content = table && toSend(table.fields, x.values);
    const needed = !table?.many && table?.fields.some((f) => f.required);
    return content && (needed || Object.values(content).some((v) => v !== false)) ? [{ table: table.id, row: table.many ? x.id : id, content }] : [];
  });
  return { client: toInput(e, country), papers: sentPapers(e.papers).map((p) => ({ id: p.id, paper: paperInput(p) })), extra, seen: e.seen };
}

type Names = { office?: Choice; staff?: Choice; employee?: Choice; clients?: Record<string, Choice>; files?: FileFacts[] };

/** A client as fields again: one who is there already, or one whose request was sent back. The core gives keys, so the names come along. */
export function fromInput(input: Input, names: Names): Entry {
  const { person, company, addresses, family, owners, work, version: _, office_id: __, staff_id: ___, ...rest } = input;
  const lines = (list: object[] = []): Line[] => list.map((one) => ({ id: newId(), row: spread(one) }));
  const { employee_id: _works, ...self } = person ?? { employee_id: undefined };
  return {
    ...emptyEntry(), kind: company ? 'company' : 'person', office: names.office, staff: names.staff, employee: names.employee,
    about: spread({ ...rest, work, ...(company ? { company } : { person: self }) }),
    addresses: lines(addresses), family: lines(family), papers: [],
    owners: (owners ?? []).map(({ id, client_id, ...one }) => ({ id, row: spread(one), client: client_id ? names.clients?.[client_id] ?? { id: client_id, name: one.name } : undefined })),
  };
}

export function fromRegistration({ client, papers, extra, seen }: Schemas['ClientRegistration'], names: Names): Entry {
  const files = new Map(names.files?.map((f) => [f.id, f]));
  return {
    ...fromInput(client, names),
    papers: papers.map(({ id, paper: { kind, files: ids, version: _, status: __, ...row } }) => ({ id, kind, row: spread(row), files: ids.flatMap((f) => files.get(f) ?? []) })),
    extra: (extra ?? []).map((x) => ({ table: x.table, id: x.row, values: x.content })),
    seen: seen ?? [],
  };
}

export type Part = 'general' | 'people' | 'address' | 'papers' | 'extra';

/** Without these the core cannot look at the form at all. */
export function gaps({ kind, office, about }: Entry): [field: string, name: string][] {
  const must: [string, string][] = kind === 'person'
    ? [['person.first_name', 'First name'], ['person.last_name', 'Last name'], ['person.born_on', 'Date of birth']]
    : [['company.name', 'Name of the company']];
  return [...(office ? [] : [['office_id', 'Office'] as [string, string]]), ...must.filter(([field]) => !about[field]?.trim())];
}

/** The part of the form in which a field of the contract stands. */
export function partOf(field: string): Part {
  if (field.startsWith('papers')) return 'papers';
  if (field.startsWith('extra')) return 'extra';
  if (/^(client\.)?addresses/.test(field)) return 'address';
  return /^(client\.)?(family|owners)/.test(field) ? 'people' : 'general';
}

/** What stands in a place of what was sent, for example "client.family.0.name". */
export const valueAt = (body: unknown, field: string): unknown => field.split('.').reduce<unknown>((v, name) => (v as Record<string, unknown> | undefined)?.[name], body);

export const nameOf = ({ kind, about }: Entry) => (kind === 'person' ? ['person.first_name', 'person.middle_name', 'person.last_name'] : ['company.name']).map((f) => about[f]?.trim()).filter(Boolean).join(' ');
