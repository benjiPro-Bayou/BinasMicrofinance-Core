'use client';

import { useEffect, useState } from 'react';
import { Button, CheckField, Fields, FindField, Pills, SelectField, TextField, type Option } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { typed } from '../amounts';
import { core } from '../core';
import { findOffices, findStaff } from '../data';
import { problemOf, type Problem } from '../problems';
import { FieldsOf, type Choices } from '../settings/fields';
import { begin, type Values } from '../settings/kinds';
import { countries } from './countries';
import { newAddress, newLine, newPaper, sentLines, sentPapers, tablesFor, type Entry, type Extra, type Kind, type Line, type Paper, type PaperKind, type Row } from './entry';
import { FilesField, type FileFacts, type From } from './files';
import { findClients } from './find';
import { addressTypes, kindNames, paperKinds, settlements, type Need } from './words';

export type ClientForm = Schemas['ClientForm'];

/** What an office needs of its clients. When somebody chooses another office, the form of the one before stays until the new one is there. */
export function useClientForm(office?: string) {
  const [state, setState] = useState<{ data?: ClientForm; problem?: Problem }>({});
  useEffect(() => {
    if (!office) return;
    const stop = new AbortController();
    const done = (data?: ClientForm, error?: unknown) => { if (!stop.signal.aborted) setState((old) => (data ? { data } : { data: old.data, problem: problemOf(error) })); };
    core.GET('/client-form', { params: { query: { office } }, signal: stop.signal }).then(({ data, error }) => done(data, error), () => done(undefined, {}));
    return () => stop.abort();
  }, [office]);
  return state;
}

/** New values, or what makes them out of those of the moment. */
export type Change = (next: Partial<Entry> | ((now: Entry) => Partial<Entry>)) => void;
export const changed = (now: Entry, next: Parameters<Change>[0]): Entry => ({ ...now, ...(typeof next === 'function' ? next(now) : next) });

export type Reach = 'mobile' | 'email';
/** What all parts of the form share. */
export type Work = {
  e: Entry;
  change: Change;
  form: ClientForm;
  /** What this client must have. */
  needs: Need[];
  /** What is wrong with a field, by its name in the contract. */
  at: (field: string) => string | undefined;
  /** Phone and email that are saved already and shown only in part. An empty field keeps them, so somebody says it when one is gone. */
  saved?: Partial<Record<Reach, string>> & { gone: Reach[]; onGone: (gone: Reach[]) => void };
};

/** One field. It is a choice when it has some or the institution has a list with this name, and a free text when not. */
type One = { path: string; label: string; need?: Need; must?: boolean; type?: 'date' | 'country' | 'language' | 'amount' | 'number' | 'tel' | 'yes'; list?: string; choices?: Record<string, string>; longest?: number; hint?: string };

const self: Record<Kind, One[]> = {
  person: [
    { path: 'person.first_name', label: 'First name', must: true, longest: 60, hint: 'In Latin letters, as on the paper' },
    { path: 'person.middle_name', label: 'Middle name', need: 'middle_name', longest: 60 },
    { path: 'person.last_name', label: 'Last name', must: true, longest: 60 },
    { path: 'person.local_name', label: 'Name in its own letters', need: 'local_name', longest: 180 },
    { path: 'person.born_on', label: 'Date of birth', must: true, type: 'date' },
    { path: 'person.gender', label: 'Gender', need: 'gender', list: 'gender' },
    { path: 'person.citizenship', label: 'Citizenship', need: 'citizenship', type: 'country' },
    { path: 'person.marital_status', label: 'Marital status', need: 'marital_status', list: 'marital_status' },
    { path: 'person.education', label: 'Education', need: 'education', list: 'education' },
    { path: 'person.profession', label: 'Profession', need: 'profession', list: 'profession' },
  ],
  company: [
    { path: 'company.name', label: 'Name of the company', must: true, longest: 120, hint: 'In Latin letters, as in its registration' },
    { path: 'company.local_name', label: 'Name in its own letters', need: 'local_name', longest: 180 },
    { path: 'company.legal_form', label: 'Legal form', need: 'legal_form', list: 'legal_form' },
    { path: 'company.business_line', label: 'Business line', need: 'business_line', list: 'business_line' },
    { path: 'company.founded_on', label: 'Founded on', need: 'founded_on', type: 'date' },
  ],
};
const contact: One[] = [
  { path: 'mobile', label: 'Mobile number', need: 'phone', type: 'tel', longest: 30 },
  { path: 'email', label: 'Email address', need: 'email', longest: 200 },
  { path: 'language', label: 'Language for messages', need: 'language', type: 'language' },
  { path: 'classification', label: 'Classification', need: 'classification', list: 'classification' },
  { path: 'external_id', label: 'Number in another system', longest: 34 },
];
const work: One[] = [
  { path: 'work.income_source', label: 'Source of the money', need: 'income_source', list: 'income_source' },
  { path: 'work.business', label: 'Business or employer', longest: 120 },
  { path: 'work.years', label: 'Since how many years', type: 'number' },
  { path: 'work.monthly_income', label: 'Monthly income', need: 'monthly_income', type: 'amount' },
  { path: 'work.monthly_expenses', label: 'Monthly expenses', type: 'amount' },
  { path: 'work.much_cash', label: 'Takes in much cash', type: 'yes' },
];
const relative: One[] = [
  { path: 'name', label: 'Full name', must: true, longest: 180 },
  { path: 'relationship', label: 'Relationship', must: true, list: 'relationship', longest: 60 },
  { path: 'gender', label: 'Gender', list: 'gender' },
  { path: 'born_on', label: 'Date of birth', type: 'date' },
  { path: 'education', label: 'Education', list: 'education' },
  { path: 'profession', label: 'Profession', list: 'profession' },
  { path: 'marital_status', label: 'Marital status', list: 'marital_status' },
  { path: 'dependent', label: 'Lives on the money of the client', type: 'yes' },
];
const owner: One[] = [
  { path: 'name', label: 'Full name', must: true, longest: 180, hint: 'In Latin letters' },
  { path: 'born_on', label: 'Date of birth', type: 'date' },
  { path: 'country', label: 'Citizenship', type: 'country' },
  { path: 'share', label: 'Share in percent', type: 'amount' },
  { path: 'controls', label: 'Decides, also without a share', type: 'yes' },
];

const choose = (options: Option[], value: string, must?: boolean) => [
  { value: '', name: must ? 'Choose' : 'Not given' }, ...options,
  // A value that is not in the list any more still shows.
  ...(value && !options.some((o) => o.value === value) ? [{ value, name: value }] : []),
];

function OneField({ f, row, start = '', form, needs, problem, hint, onChange }: { f: One; row: Row; start?: string; problem?: string; hint?: string; onChange: (value: string) => void } & Pick<Work, 'form' | 'needs'>) {
  const value = row[f.path] ?? start;
  const must = f.must || (f.need !== undefined && needs.includes(f.need));
  const named = { label: f.label, required: must, problem, hint: hint ?? f.hint };
  const select = (options: Option[]) => <SelectField {...named} value={value} onChange={(e) => onChange(e.target.value)} options={choose(options, value, must)} />;
  const list = f.list && form.lists[f.list];
  if (list) return select(list.map((name) => ({ value: name, name })));
  if (f.choices) return select(Object.entries(f.choices).map(([choice, name]) => ({ value: choice, name })));
  switch (f.type) {
    case 'yes': return <CheckField label={f.label} checked={value === 'yes'} onChange={(e) => onChange(e.target.checked ? 'yes' : '')} />;
    case 'country': return select(countries());
    case 'language': return select(form.languages.map((l) => ({ value: l.code, name: l.name })));
    case 'date': return <TextField {...named} type="date" max={form.today} value={value} onChange={(e) => onChange(e.target.value)} />;
    case 'amount': return <TextField {...named} inputMode="decimal" autoComplete="off" value={value} onChange={(e) => onChange(typed(e.target.value))} />;
    case 'number': return <TextField {...named} inputMode="numeric" autoComplete="off" value={value} onChange={(e) => onChange(e.target.value.replace(/\D/g, '').slice(0, 3))} />;
    default: return <TextField {...named} type={f.type === 'tel' ? 'tel' : 'text'} autoComplete="off" maxLength={f.longest} value={value} onChange={(e) => onChange(e.target.value)} />;
  }
}

const keeps = (text?: string) => (text ? `Saved: ${text}. Leave it empty to keep it.` : undefined);

/** Names, contact and work. For a new client also the office and who looks after the client. */
export function General({ fresh, ...w }: Work & { fresh?: boolean }) {
  const { e, change, form, needs, at, saved } = w;
  const field = (f: One) => (
    <OneField key={f.path} f={f} row={e.about} form={form} needs={saved?.[f.path as Reach] ? [] : needs} problem={at(f.path)} start={fresh && f.path === 'person.citizenship' ? form.country : ''}
      hint={f.path === 'mobile' ? keeps(saved?.mobile) ?? `Without a country it begins with ${form.phone_code}` : f.path === 'email' ? keeps(saved?.email) : undefined}
      onChange={(value) => change({ about: { ...e.about, [f.path]: value } })} />
  );
  return (
    <>
      {fresh && <Pills label="Kind of client" value={e.kind} onChange={(kind) => change({ kind })} options={(['person', 'company'] as const).map((value) => ({ value, name: kindNames[value] }))} />}
      <Fields>
        {fresh && <FindField label="Office" required value={e.office} onChange={(office) => change({ office, staff: undefined })} find={findOffices} problem={at('office_id')} />}
        {fresh && <FindField label="Looked after by" required={needs.includes('staff')} value={e.staff} onChange={(staff) => change({ staff })} find={findStaff} problem={at('staff_id')} />}
        {self[e.kind].map(field)}
      </Fields>
      <h3>Contact</h3>
      <Fields>{contact.map(field)}</Fields>
      {saved && (['mobile', 'email'] as const).filter((what) => saved[what] && !e.about[what]).map((what) => (
        <CheckField key={what} label={what === 'mobile' ? 'The client has no mobile number any more' : 'The client has no email address any more'} checked={saved.gone.includes(what)}
          onChange={(x) => saved.onGone(x.target.checked ? [...saved.gone, what] : saved.gone.filter((o) => o !== what))} />
      ))}
      <h3>Work and income</h3>
      <Fields>{work.map(field)}</Fields>
      {e.kind === 'person' && (
        <>
          <h3>Special cases</h3>
          <Fields>
            <TextField label="High public office" maxLength={120} value={e.about['person.public_office'] ?? ''} onChange={(x) => change({ about: { ...e.about, 'person.public_office': x.target.value } })} problem={at('person.public_office')}
              hint="Of the client or of a close relative, for example a minister, a judge or a general" />
            <FindField label="Works here too" value={e.employee} onChange={(employee) => change({ employee })} find={findStaff} problem={at('person.employee_id')} hint="Only when the client is also a member of staff" />
          </Fields>
        </>
      )}
    </>
  );
}

/** A list of lines with the same fields, such as the family. */
function Lines({ title, one, lines, fields, most, field, more, start, onChange, onAdd, form, needs, at }: Pick<Work, 'form' | 'needs' | 'at'> & {
  title: string; one: string; lines: Line[]; fields: (l: Line) => One[]; most: number;
  /** The name of the list in the contract. */
  field: string;
  more?: (l: Line, set: (next: Partial<Line>) => void, at: (name: string) => string | undefined) => React.ReactNode;
  start?: (path: string) => string;
  onChange: (lines: Line[]) => void; onAdd: () => Line;
}) {
  const sent = sentLines(lines);
  const problem = at(field);
  return (
    <fieldset className="rows">
      <legend>{title}</legend>
      {lines.map((l, n) => {
        const set = (next: Partial<Line>) => onChange(lines.map((o) => (o.id === l.id ? { ...o, ...next } : o)));
        const here = (name: string) => at(`${field}.${sent.indexOf(l)}.${name}`);
        return (
          <div className="rows-one" role="group" aria-label={`${title}, ${n + 1}`} key={l.id}>
            <Fields>
              {more?.(l, set, here)}
              {fields(l).map((f) => <OneField key={f.path} f={f} row={l.row} start={start?.(f.path)} form={form} needs={needs} problem={here(f.path)} onChange={(value) => set({ row: { ...l.row, [f.path]: value } })} />)}
            </Fields>
            <div className="row"><Button aria-label={`Remove ${one} ${n + 1}`} onClick={() => onChange(lines.filter((o) => o.id !== l.id))}>Remove</Button></div>
          </div>
        );
      })}
      {problem && <span className="field-problem" role="alert">{problem}</span>}
      <div className="row"><Button disabled={lines.length >= most} onClick={() => onChange([...lines, onAdd()])}>Add {one}</Button></div>
    </fieldset>
  );
}

/** The family of a person, or the people behind a company. */
export const People = ({ e, change, ...w }: Work) => (e.kind === 'person' ? (
  <Lines {...w} title="Family" one="a member of the family" field="family" most={30} lines={e.family} fields={() => relative} onChange={(family) => change({ family })} onAdd={newLine} />
) : (
  <>
    <p className="soft">Name everybody who owns {w.form.rules.owner_share} percent or more, and those who decide without a share.</p>
    <Lines {...w} title="Real owners" one="an owner" field="owners" most={50} lines={e.owners} fields={() => owner} onChange={(owners) => change({ owners })} onAdd={newLine}
      more={(l, set, at) => (
        <FindField label="Is a client already" value={l.client} find={findClients('person')} problem={at('client_id')} hint="Only when it is so"
          onChange={(client) => set({ client, ...(client && !l.row.name ? { row: { ...l.row, name: client.name } } : {}) })} />
      )} />
  </>
));

export function Addresses({ e, change, ...w }: Work) {
  const { country, address_levels: levels } = w.form;
  const fields = ({ row }: Line): One[] => [
    { path: 'country', label: 'Country', type: 'country', must: true },
    // The levels are those of this country.
    ...((row.country || country) === country ? levels.map((label, n) => ({ path: `areas.${n}`, label, longest: 60 })) : []),
    { path: 'city', label: 'Town or city', longest: 60 }, { path: 'street', label: 'Street and house', longest: 120 }, { path: 'postal_code', label: 'Postal code', longest: 20 },
    { path: 'settlement', label: 'Town or countryside', choices: settlements },
    { path: 'latitude', label: 'Latitude', type: 'amount' }, { path: 'longitude', label: 'Longitude', type: 'amount' },
    { path: 'current', label: 'The current address', type: 'yes' },
  ];
  return (
    <Lines {...w} title="Addresses" one="an address" field="addresses" most={10} lines={e.addresses} fields={fields} start={(path) => (path === 'country' ? country : '')} onChange={(addresses) => change({ addresses })} onAdd={newAddress}
      more={(l, set) => <SelectField label="Type" required value={l.row.type} onChange={(x) => set({ row: { ...l.row, type: x.target.value } })} options={Object.entries(addressTypes).map(([value, name]) => ({ value, name }))} />} />
  );
}

/** The fields of one paper that proves something. */
export function PaperFields({ paper: p, company, form, at, place, saved, onChange }: {
  paper: Paper; company: boolean; form: ClientForm;
  at: (name: string) => string | undefined;
  /** Where a file is read, for the papers that a client has already. */
  place?: (file: FileFacts) => From;
  /** The last signs of the number that is saved. */
  saved?: string;
  onChange: (change: (now: Paper) => Paper) => void;
}) {
  const set = (name: string, value: string) => onChange((now) => ({ ...now, row: { ...now.row, [name]: value } }));
  const types = form.id_types.filter((t) => (t.needed_for === 'companies') === company);
  const looks = types.find((t) => t.name === p.row.type)?.format;
  const alone = p.kind === 'photo' || p.kind === 'signature';
  const date = (name: string, label: string, more?: object) => <TextField label={label} type="date" value={p.row[name] ?? ''} onChange={(e) => set(name, e.target.value)} problem={at(name)} {...more} />;
  return (
    <Fields>
      {p.kind === 'identity' && (
        <>
          <SelectField label="Type of the paper" required value={p.row.type ?? ''} onChange={(e) => set('type', e.target.value)} problem={at('type')} options={choose(types.map(({ name }) => ({ value: name, name })), p.row.type ?? '', true)} />
          <TextField label="Number" required={!saved} autoComplete="off" maxLength={60} value={p.row.number ?? ''} onChange={(e) => set('number', e.target.value)} problem={at('number')}
            hint={keeps(saved) ?? (looks ? `It looks like ${looks}: 9 is a digit, A a letter, * both` : undefined)} />
          <SelectField label="Country that gave it" value={p.row.country ?? form.country} onChange={(e) => set('country', e.target.value)} problem={at('country')} options={countries()} />
          {date('issued_on', 'Issued on', { max: form.today })}
        </>
      )}
      {!alone && date('valid_until', 'Valid until', { hint: 'Empty when it never ends' })}
      {p.kind !== 'identity' && !alone && <TextField label="What it is" maxLength={200} value={p.row.note ?? ''} onChange={(e) => set('note', e.target.value)} problem={at('note')} hint="For example an electricity bill" />}
      <FilesField label={p.kind === 'identity' ? 'Front and back' : alone ? paperKinds[p.kind] : 'Pictures or PDF'} required picture={alone} value={p.files} place={place} onChange={(change) => onChange((now) => ({ ...now, files: change(now.files) }))} problem={at('files')} />
    </Fields>
  );
}

const provers = ['address', 'income', 'other'] as const;

export function Papers({ e, change, form, needs, at }: Work) {
  const sent = sentPapers(e.papers);
  const set = (id: string) => (how: (now: Paper) => Paper) => change(({ papers }) => ({ papers: papers.map((p) => (p.id === id ? how(p) : p)) }));
  const problem = (p: Paper) => (name: string) => at(`papers.${sent.indexOf(p)}.paper.${name}`);
  const picture = (kind: PaperKind) => {
    const now = e.papers.find((p) => p.kind === kind);
    return (
      <FilesField label={paperKinds[kind]} picture required={needs.includes(kind as Need)} value={now?.files ?? []} problem={now && problem(now)('files')}
        onChange={(how) => change(({ papers }) => {
          const old = papers.find((p) => p.kind === kind);
          const next = { ...(old ?? newPaper(kind)), files: how(old?.files ?? []) };
          return { papers: old ? papers.map((p) => (p === old ? next : p)) : [...papers, next] };
        })} />
    );
  };
  const some = (title: string, one: string, kinds: readonly PaperKind[], next: PaperKind) => (
    <fieldset className="rows">
      <legend>{title}</legend>
      {e.papers.filter((p) => kinds.includes(p.kind)).map((p, n) => (
        <div className="rows-one" role="group" aria-label={`${title}, ${n + 1}`} key={p.id}>
          {kinds.length > 1 && <Pills label="What it proves" value={p.kind} onChange={(kind) => set(p.id)((now) => ({ ...now, kind }))} options={kinds.map((value) => ({ value, name: paperKinds[value] }))} />}
          <PaperFields paper={p} company={e.kind === 'company'} form={form} at={problem(p)} onChange={set(p.id)} />
          <div className="row"><Button aria-label={`Remove ${one} ${n + 1}`} onClick={() => change(({ papers }) => ({ papers: papers.filter((o) => o.id !== p.id) }))}>Remove this paper</Button></div>
        </div>
      ))}
      <div className="row"><Button onClick={() => change({ papers: [...e.papers, newPaper(next)] })}>Add {one}</Button></div>
    </fieldset>
  );
  return (
    <>
      <Fields>{picture('photo')}{picture('signature')}</Fields>
      {some(e.kind === 'person' ? 'Identity' : 'Registration of the company', 'an identity paper', ['identity'], 'identity')}
      {some('Other papers', 'another paper', provers, provers.find((k) => needs.includes(`${k}_paper` as Need) && !e.papers.some((p) => p.kind === k)) ?? 'other')}
    </>
  );
}

const nothing: Choices = { accounts: [], currencies: [], funds: [], paymentTypes: [], items: {} };

/** The extra fields of the institution. */
export function ExtraTables({ e, change, form, at, sent }: Work & { sent: Schemas['ClientNewExtra'][] }) {
  return tablesFor(form, e.kind).map((t) => {
    const mine = e.extra.filter((x) => x.table === t.id);
    const rows: Extra[] = mine.length || t.many ? mine : [{ table: t.id, id: t.id, values: begin(t.fields) }];
    const save = (next: Extra[]) => change({ extra: [...e.extra.filter((x) => x.table !== t.id), ...next] });
    const fields = (x: Extra) => {
      const n = sent.findIndex((s) => s.table === t.id && (!t.many || s.row === x.id));
      return <FieldsOf fields={t.fields} values={x.values} onChange={(values: Values) => save(rows.map((o) => (o.id === x.id ? { ...o, values } : o)))} path={`extra.${n}.content.`} at={at} choices={nothing} />;
    };
    if (!t.many) return <div className="stack" key={t.id}><h3>{t.name}</h3>{fields(rows[0]!)}</div>;
    return (
      <fieldset className="rows" key={t.id}>
        <legend>{t.name}</legend>
        {rows.map((x, n) => (
          <div className="rows-one" role="group" aria-label={`${t.name}, ${n + 1}`} key={x.id}>
            {fields(x)}
            <div className="row"><Button aria-label={`Remove ${n + 1} of ${t.name}`} onClick={() => save(rows.filter((o) => o.id !== x.id))}>Remove</Button></div>
          </div>
        ))}
        <div className="row"><Button onClick={() => save([...rows, { table: t.id, id: newLine().id, values: begin(t.fields) }])}>Add to {t.name}</Button></div>
      </fieldset>
    );
  });
}
