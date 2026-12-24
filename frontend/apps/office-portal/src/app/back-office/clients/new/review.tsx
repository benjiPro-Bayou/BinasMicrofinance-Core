'use client';

import Link from 'next/link';
import { CheckField, Chip, Details, Note, Table } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { gaps, nameOf, partOf, sentLines, sentPapers, type Entry, type Part } from '@binas/staff-web/clients/entry';
import type { ClientForm } from '@binas/staff-web/clients/form';
import { kindNames, needs, paperKinds, risks, same, statuses } from '@binas/staff-web/clients/words';
import { core } from '@binas/staff-web/core';
import { useLoad } from '@binas/staff-web/data';
import { fullDay, Loaded } from '@binas/staff-web/parts';
import { problemOf } from '@binas/staff-web/problems';

type Whole = Schemas['ClientChecked'];
/** A field that nobody can read, such as "abc" as a share, stops the check. Then only this is known. */
export type Checked = Pick<Whole, 'alike' | 'missing' | 'wrong'> & { found?: Whole };
type Registration = Schemas['ClientRegistration'];

/** The last step: what the core says about the form before it is sent. */
export function Review({ e, change, form, body, onChecked, open, nameOfPart }: {
  e: Entry; change: (next: Partial<Entry>) => void; form: ClientForm; body: Registration;
  onChecked: (result: Checked) => void; open: (part: Part) => void; nameOfPart: (part: Part) => string;
}) {
  const missing = gaps(e);
  const plain = { ...body, seen: [] };
  const check = useLoad<Checked>(missing.length ? '' : JSON.stringify(plain), async (signal) => {
    if (missing.length) return {};
    const { data, error } = await core.POST('/clients/check', { body: plain, signal });
    const { field, code, text } = problemOf(error);
    if (!data && !field) return { error };
    const result: Checked = data ? { ...data, found: data } : { alike: [], missing: [], wrong: [{ field: field!, code, text }] };
    onChecked(result);
    return { data: result };
  });
  const lines = (items: [part: Part, text: string][]) => (
    <ul className="changes">{items.map(([part, text]) => <li key={text}>{text}. <button type="button" className="text-button" onClick={() => open(part)}>Go to {nameOfPart(part)}</button></li>)}</ul>
  );
  return (
    <>
      <Summary e={e} />
      {missing.length > 0 ? <Note tone="wait"><strong>Fill this in first</strong>{lines(missing.map(([field, name]) => [partOf(field), name]))}</Note> : (
        <Loaded from={check}>{(c) => (
          <>
            {c.missing.length > 0 && <Note tone="bad"><strong>This is missing</strong>{lines(c.missing.map((m) => [needs[m.need][1], m.text.charAt(0).toUpperCase() + m.text.slice(1)]))}</Note>}
            {c.wrong.length > 0 && <Note tone="bad"><strong>This is not right yet</strong>{lines(c.wrong.map((w) => [partOf(w.field), problemOf({ ...w, message: w.text }).text.replace(/\.$/, '')]))}</Note>}
            {c.alike.length > 0 && <Alike e={e} change={change} items={c.alike} />}
            {c.found && <Found of={c.found} rules={form.rules} />}
          </>
        )}</Loaded>
      )}
    </>
  );
}

const Found = ({ of: c, rules }: { of: Whole; rules: ClientForm['rules'] }) => (
  <>
    <h3>Checked by the system</h3>
    <Details items={[
      ['Clients who may be the same', c.alike.length ? `${c.alike.length} to look at` : 'None'],
      ...(c.age === undefined ? [] : [[`Age, at least ${rules.adult_age}`, `${c.age} years`] as [string, string]]),
      ['Level', c.level ? rules.levels[c.level - 1]?.name ?? c.level : 'None yet'],
      ...(c.level && c.next_level.length ? [['For the next level', c.next_level.map((m) => m.text).join(', ')] as [string, string]] : []),
      ['Risk, by the rules', <><Chip tone={risks[c.risk][1]}>{risks[c.risk][0]}</Chip>{c.reasons.length > 0 && <span className="soft"> {c.reasons.join(', ')}</span>}</>],
    ]} />
    {c.review && <Note tone="wait">The compliance office looks at this client first. Until then the client is pending and cannot have an account.</Note>}
  </>
);

/** What was typed, to read once more. */
function Summary({ e }: { e: Entry }) {
  const { about } = e;
  const files = (n: number) => `${n} ${n === 1 ? 'file' : 'files'}`;
  const address = sentLines(e.addresses)[0]?.row;
  const people = sentLines(e.kind === 'person' ? e.family : e.owners);
  return (
    <Details items={[
      ['Name', nameOf(e) || 'Not given'], ['Kind', kindNames[e.kind]], ['Office', e.office?.name ?? 'Not given'], ['Looked after by', e.staff?.name ?? 'Nobody yet'],
      ...(e.kind === 'person' ? [['Date of birth', about['person.born_on'] ? fullDay(about['person.born_on']) : 'Not given'] as [string, string]] : []),
      ['Mobile number', about.mobile || 'Not given'],
      ['Address', address ? [address.street, address['areas.3'], address['areas.2'], address['areas.1'], address['areas.0'], address.city].filter(Boolean).join(', ') : 'Not given'],
      ['Papers', sentPapers(e.papers).map((p) => `${p.row.type || paperKinds[p.kind]}, ${files(p.files.length)}`).join('; ') || 'None'],
      [e.kind === 'person' ? 'Family' : 'Owners', people.map((l) => l.row.name).filter(Boolean).join(', ') || 'None'],
    ]} />
  );
}

/** Clients who may be the same person. Each needs a look before a second record is made. */
const Alike = ({ e, change, items }: { e: Entry; change: (next: Partial<Entry>) => void; items: Checked['alike'] }) => (
  <>
    <Note tone="wait">Look at {items.length === 1 ? 'this client' : 'these clients'} first. A person is a client only once.</Note>
    <Table label="Clients who may be the same" rows={items} rowKey={(a) => a.id} columns={[
      { name: 'Client', cell: (a) => <Link href={`/back-office/clients/${a.id}`} target="_blank">{a.name}</Link> },
      { name: 'Number', cell: (a) => <span className="num">{a.number}</span> },
      { name: 'Office', cell: (a) => a.office },
      { name: 'Status', cell: (a) => <Chip tone={statuses[a.status][1]}>{statuses[a.status][0]}</Chip> },
      { name: 'What is the same', cell: (a) => a.same.map((s) => same[s]).join(', ') },
      { name: '', cell: (a) => (a.same.includes('paper') ? 'This client has the paper already.'
        : <CheckField label="Somebody else" aria-label={`${a.name}, ${a.number} is somebody else`} checked={e.seen.includes(a.id)} onChange={(x) => change({ seen: x.target.checked ? [...e.seen, a.id] : e.seen.filter((id) => id !== a.id) })} />) },
    ]} />
  </>
);

