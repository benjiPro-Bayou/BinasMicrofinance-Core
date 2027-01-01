'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Play } from 'lucide-react';
import { Button, Card, CheckField, Fields, Note, PageHead, SelectField, TextArea, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { newId } from '@binas/staff-web/new-id';
import { Form, Loaded } from '@binas/staff-web/parts';
import { problemOf, type Problem } from '@binas/staff-web/problems';
import { areas, Choices, choicesOf, kinds, Shown, start, useReports, type Result } from '@binas/staff-web/reports';

type Definition = Schemas['ReportDefinition'];
const right = 'reports.definition.save';
const options = (names: Record<string, string>) => Object.entries(names).map(([value, name]) => ({ value, name }));
const listed = (text: string) => text.split(',').map((t) => t.trim()).filter(Boolean);
const dates = { none: 'No day', day: 'One day', period: 'A first and a last day' };
const columnTypes: Record<Schemas['ReportColumn']['type'], string> = { text: 'text', whole: 'whole number', number: 'number', date: 'day', time: 'day and time', yes_no: 'yes or no' };

export function NewReport() {
  const [id, setId] = useState(newId);
  const list = useLoad('definitions', (signal) => core.GET('/report-definitions', { signal }));
  return (
    <>
      <PageHead title="New report" crumb={<Link href="/administration/reports">Reports</Link>} />
      <Loaded from={list}>{({ roles }) => <ReportForm key={id} id={id} roles={roles} done={() => setId(newId())} />}</Loaded>
    </>
  );
}

/** How a report is made: its query, what it asks for and who sees it. */
export function ReportForm({ id, report, roles, done }: { id: string; report?: Definition; roles: Schemas['Named'][]; done: () => void }) {
  const { f, set } = useForm({
    name: report?.name ?? '', description: report?.description ?? '', area: report?.area ?? ('offices' as const), kind: report?.kind ?? ('table' as const), on_home: report?.on_home ?? false,
    dates: report?.dates ?? ('none' as const), by_currency: report?.by_currency ?? false, by_account: report?.by_account ?? false, by_staff: report?.by_staff ?? false,
    totals: report?.totals ?? [], hidden: report?.hidden ?? [], query: report?.query ?? '', letter: report?.letter ?? '', roles: report?.roles.map((r) => r.id) ?? [], status: report?.status ?? ('active' as const),
  }, right);
  // Typed text stays as it is until it is sent, or a comma could not be typed.
  const [totals, setTotals] = useState(() => f.totals.join(', '));
  const [hidden, setHidden] = useState(() => f.hidden.join(', '));
  const saving = useSaving(right);
  const { at } = saving;
  const { sees } = useRights();
  const letter = f.kind === 'letter' ? f.letter : undefined;
  const content = { ...f, letter, totals: listed(totals), hidden: listed(hidden) };
  return (
    <div className="stack">
      <Form right={right} title={report ? 'Change the report' : 'The report'} saving={saving} fields={['name', 'description', 'area', 'kind', 'dates', 'totals', 'hidden', 'query', 'letter', 'roles', 'status']} onSave={async () => {
        const body = { ...content, version: report?.version ?? 0 };
        if (await saving.save({ id, ...body }, (header) => core.PUT('/report-definitions/{id}', { params: { path: { id }, header }, body }))) done();
      }}>
        <Fields>
          <TextField label="Report name" required maxLength={100} value={f.name} onChange={(e) => set('name', e.target.value)} problem={at('name')} />
          <SelectField label="About" required value={f.area} onChange={(e) => set('area', e.target.value as Definition['area'])} problem={at('area')} options={options(areas)} />
          <SelectField label="Kind" required value={f.kind} onChange={(e) => set('kind', e.target.value as Definition['kind'])} problem={at('kind')} options={options(kinds)} />
          {report && <SelectField label="Status" value={f.status} onChange={(e) => set('status', e.target.value as Definition['status'])} problem={at('status')} options={[{ value: 'active', name: 'Active' }, { value: 'off', name: 'Off' }]} />}
          <TextField label="What it shows" wide required maxLength={300} value={f.description} onChange={(e) => set('description', e.target.value)} problem={at('description')} />
          <SelectField label="It asks for" required value={f.dates} onChange={(e) => set('dates', e.target.value as Definition['dates'])} problem={at('dates')} options={options(dates)} />
          <TextField label="Columns with a total" value={totals} onChange={(e) => setTotals(e.target.value)} hint="Names with a comma between them" problem={at('totals')} />
          <TextField label="Columns with hidden digits" value={hidden} onChange={(e) => setHidden(e.target.value)} hint="Such as account numbers. Only the last four digits show, unless a role may see whole numbers." problem={at('hidden')} />
        </Fields>
        <div className="choices">
          <CheckField label="Asks for a currency" checked={f.by_currency} onChange={(e) => set('by_currency', e.target.checked)} />
          <CheckField label="Asks for a ledger account" checked={f.by_account} onChange={(e) => set('by_account', e.target.checked)} />
          <CheckField label="Asks for a member of staff" checked={f.by_staff} onChange={(e) => set('by_staff', e.target.checked)} />
          <CheckField label="Stands on the first page" checked={f.on_home} onChange={(e) => set('on_home', e.target.checked)} />
        </div>
        <TextArea label="Query" required rows={10} spellCheck={false} value={f.query} onChange={(e) => set('query', e.target.value)} problem={at('query')}
          hint="It only reads. Write :day, :from, :to, :currency, :account and :staff where the choices belong. Names after AS stand above the columns. The system adds the offices of the reader." />
        {f.kind === 'letter' && <TextArea label="Text of the letter" required rows={10} value={f.letter} onChange={(e) => set('letter', e.target.value)} problem={at('letter')} hint="Write a column in brackets where its value belongs, such as {First name}." />}
        <fieldset>
          <legend className="label">Who sees it</legend>
          <div className="choices">
            {roles.map((r) => <CheckField key={r.id} label={r.name} checked={f.roles.includes(r.id)} onChange={(e) => set('roles', e.target.checked ? [...f.roles, r.id] : f.roles.filter((x) => x !== r.id))} />)}
          </div>
          <p className="soft">{f.roles.length ? 'Only the marked roles see it.' : 'Without a mark, every role that opens reports sees it.'}</p>
          {at('roles') && <Note tone="bad">{at('roles')}</Note>}
        </fieldset>
      </Form>
      {sees('reports.query.try') && <Try content={content} />}
      {sees('reports.query.try') && <Sources />}
    </div>
  );
}

function Try({ content }: { content: Omit<Schemas['ReportDefinitionInput'], 'version'> }) {
  const reports = useReports();
  return <Loaded from={reports}>{(list) => <Trial content={content} date={list.business_date} currency={list.base_currency} />}</Loaded>;
}

function Trial({ content, date, currency }: { content: Omit<Schemas['ReportDefinitionInput'], 'version'>; date: string; currency: string }) {
  const [chosen, setChosen] = useState(() => start(date, currency));
  const [got, setGot] = useState<{ result?: Result; problem?: Problem }>({});
  const [busy, setBusy] = useState(false);
  const { name, kind, totals, query, letter } = content;
  const run = async () => {
    setBusy(true);
    setGot({});
    let answer: { data?: Result; error?: unknown };
    try { answer = await core.POST('/report-tries', { body: { name: name || 'New report', kind, totals, query, letter, choices: choicesOf(content, chosen) } }); } catch { answer = { error: {} }; }
    setBusy(false);
    setGot({ result: answer.data, problem: answer.error === undefined ? undefined : problemOf(answer.error) });
  };
  return (
    <Card title="Try it">
      <p className="soft">Shows at most 100 rows of your offices. Nothing is saved, but the try is written down.</p>
      <Choices asks={content} chosen={chosen} onChange={setChosen} problem={got.problem} />
      <div className="row"><Button icon={Play} disabled={busy || !query.trim()} onClick={() => void run()}>{busy ? 'Working it out' : 'Try the query'}</Button></div>
      {got.problem && !got.problem.field?.startsWith('choices.') && <Note tone="bad">{got.problem.text}</Note>}
      {got.result && <Shown of={got.result} />}
    </Card>
  );
}

/** What a query can read. Everything else in the database is closed for reports. */
function Sources() {
  const sources = useLoad('sources', (signal) => core.GET('/report-sources', { signal }));
  return (
    <Card title="What a query can read">
      <Loaded from={sources}>{({ items }) => (
        <div className="stack">
          {items.map((s) => (
            <details key={s.name}>
              <summary><code>report.{s.name.replace(/^report\./, '')}</code></summary>
              <p className="soft">{s.columns.map((c) => `${c.name} (${columnTypes[c.type]})`).join(', ')}</p>
            </details>
          ))}
        </div>
      )}</Loaded>
    </Card>
  );
}
