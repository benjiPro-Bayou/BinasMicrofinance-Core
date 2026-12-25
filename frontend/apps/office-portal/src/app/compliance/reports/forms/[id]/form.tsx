'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, CheckField, Fields, Note, PageHead, SelectField, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { useForm, useFresh, useLoad, useSaving, useToday } from '@binas/staff-web/data';
import { useChart, type Account } from '@binas/staff-web/ledger';
import { newId } from '@binas/staff-web/new-id';
import { Form, Loaded, SentForApproval } from '@binas/staff-web/parts';
import { useGo } from '@binas/staff-web/portal';
import { useReports, type Report } from '@binas/staff-web/reports';
import { emptyPart, every, Parts, reportsHome, type Every } from '../../../authority';

const right = 'authority.form.save';
type Input = Schemas['AuthorityFormInput'];

export function FormPage({ id }: { id: string }) {
  const list = useLoad('authority forms', (signal) => core.GET('/authority/forms', { signal }));
  useFresh(list.again);
  const chart = useChart();
  const reports = useReports();
  const ratios = useLoad('ratios', (signal) => core.GET('/authority/ratios', { signal }));
  const today = useToday();
  return (
    <Loaded from={list}>{({ items }) => {
      const found = items.find((f) => f.id === id);
      if (!found && id !== 'new') return <Note tone="bad">This report does not exist.</Note>;
      return (
        <>
          <PageHead title={found?.content.name ?? 'New report for the authority'} crumb={<><Link href={reportsHome}>Reports for the authority</Link> / Forms and dates</>} />
          {found?.waits && <Note tone="wait"><SentForApproval of={found.waits} /></Note>}
          <Loaded from={chart}>{({ items: accounts }) => <Loaded from={reports}>{({ items: ready }) => <Loaded from={ratios}>{({ items: known }) => today && (
            <Edit key={found?.content.version} id={found?.id} of={found?.content ?? fresh(today)} accounts={accounts} ready={ready} ratios={known} done={list.again} />
          )}</Loaded>}</Loaded>}</Loaded>
        </>
      );
    }}</Loaded>
  );
}

const fresh = (today: string): Input => ({ version: 0, name: '', goes_to: 'National Bank', active: true, every: 'month', days: 15, remind_days: 5, first_on: today, file: 'excel', lines: [], closed: true, equal: [], questions: [], basis: '' });

function Edit({ id: known, of, accounts, ready, ratios, done }: { id?: string; of: Input; accounts: Account[]; ready: Report[]; ratios: Schemas['Ratio'][]; done: () => void }) {
  const [id] = useState(known ?? newId);
  const go = useGo();
  const { f, set } = useForm({ ...of, report_id: of.report_id ?? '' }, right);
  const [own, setOwn] = useState(f.lines.length > 0);
  const saving = useSaving(right);
  const text = (name: 'name' | 'goes_to' | 'basis') => ({ required: true, value: f[name], onChange: (e: { target: { value: string } }) => set(name, e.target.value), problem: saving.at(name) });
  const number = (name: 'days' | 'remind_days') => ({ required: true, inputMode: 'numeric' as const, value: Number.isNaN(f[name]) ? '' : String(f[name]), onChange: (e: { target: { value: string } }) => set(name, Number.parseInt(e.target.value.replace(/\D/g, ''), 10)), problem: saving.at(name) });
  const lines = f.lines.map((l, n) => ({ value: String(n + 1), name: `${n + 1} ${l.text}` }));
  const line = (n: number, next: Partial<Input['lines'][number]>) => set('lines', f.lines.map((l, i) => (i === n ? { ...l, ...next } : l)));
  return (
    <Form right={right} saving={saving} fields={['name', 'goes_to', 'basis', 'days', 'remind_days', 'first_on', 'report_id', 'lines.', 'questions.', 'equal.']} onSave={async () => {
      const empty = (['name', 'goes_to', 'basis', 'first_on'] as const).find((n) => !f[n].trim()) ?? (['days', 'remind_days'] as const).find((n) => Number.isNaN(f[n]));
      if (empty) return saving.miss(empty);
      const body = { ...f, version: of.version, report_id: own ? undefined : f.report_id || undefined, lines: own ? f.lines : [], equal: own ? f.equal : [] };
      if (await saving.save(known ? body : { id, ...body }, (header) => core.PUT('/authority/forms/{id}', { params: { path: { id }, header }, body }))) { if (known) done(); else go(reportsHome); }
    }}>
      <Fields>
        <TextField label="Name" maxLength={100} {...text('name')} />
        <TextField label="Goes to" maxLength={100} {...text('goes_to')} />
        <SelectField label="How often" value={f.every} onChange={(e) => set('every', e.target.value as Every)} options={(Object.keys(every) as Every[]).map((value) => ({ value, name: every[value] }))} />
        <TextField label="Days after the period" hint="The last day to send it" {...number('days')} />
        <TextField label="Remind before the last day" hint="Days. After the last day a reminder comes every day" {...number('remind_days')} />
        <TextField label="First period with this day" type="date" required value={f.first_on} onChange={(e) => set('first_on', e.target.value)} problem={saving.at('first_on')} />
        <TextField label="Where the duty stands" wide maxLength={300} hint="Such as the number of the directive" {...text('basis')} />
      </Fields>
      <h3>The figures</h3>
      <Fields>
        <SelectField label="Come from" value={own ? 'own' : 'ready'} onChange={(e) => { setOwn(e.target.value === 'own'); if (e.target.value === 'own' && !f.lines.length) set('lines', [{ text: '', parts: [emptyPart()] }]); }} options={[{ value: 'ready', name: 'A ready report' }, { value: 'own', name: 'Own lines' }]} />
        {!own && <SelectField label="Ready report" required value={f.report_id} onChange={(e) => set('report_id', e.target.value)} options={[{ value: '', name: 'Choose' }, ...ready.filter((r) => !r.by_account && !r.by_staff && r.kind !== 'letter').map((r) => ({ value: r.id, name: r.name }))]} problem={saving.at('report_id')} />}
        <SelectField label="File" value={f.file} onChange={(e) => set('file', e.target.value as Input['file'])} options={[{ value: 'excel', name: 'Excel' }, { value: 'csv', name: 'CSV' }]} />
      </Fields>
      {own && f.lines.map((l, n) => (
        <fieldset key={n} aria-label={`Text and parts of line ${n + 1}`}>
          <Fields><TextField label={`Text of line ${n + 1}`} required wide maxLength={200} value={l.text} onChange={(e) => line(n, { text: e.target.value })} problem={saving.at(`lines.${n}.text`)} /></Fields>
          <Parts label={`Line ${n + 1}`} at={`lines.${n}.parts`} value={l.parts} onChange={(parts) => line(n, { parts })} accounts={accounts} ratios={ratios} saving={saving} />
          {f.lines.length > 1 && <div className="row"><Button onClick={() => { set('lines', f.lines.filter((_, i) => i !== n)); set('equal', []); }}>Remove line {n + 1}</Button></div>}
        </fieldset>
      ))}
      {own && <div className="row"><Button onClick={() => set('lines', [...f.lines, { text: '', parts: [emptyPart()] }])}>Add a line</Button></div>}
      <h3>Checks before anybody can approve it</h3>
      <p className="soft">The period must always be over.</p>
      <CheckField label="All offices closed the books of the period" checked={f.closed} onChange={(e) => set('closed', e.target.checked)} />
      {own && f.equal.map((q, n) => (
        <Fields key={n}>
          <SelectField label={`Line that must be equal, ${n + 1}`} value={String(q.first)} onChange={(e) => set('equal', f.equal.map((x, i) => (i === n ? { ...x, first: Number(e.target.value) } : x)))} options={lines} problem={saving.at(`equal.${n}`)} />
          <SelectField label={`To this line, ${n + 1}`} value={String(q.second)} onChange={(e) => set('equal', f.equal.map((x, i) => (i === n ? { ...x, second: Number(e.target.value) } : x)))} options={lines} />
          <Button onClick={() => set('equal', f.equal.filter((_, i) => i !== n))}>Remove</Button>
        </Fields>
      ))}
      {own && f.lines.length > 1 && <div className="row"><Button onClick={() => set('equal', [...f.equal, { first: 1, second: 2 }])}>Two lines must be equal</Button></div>}
      {f.questions.map((q, n) => (
        <Fields key={n}>
          <TextField label={`Question ${n + 1}, the maker says yes`} required wide maxLength={200} value={q} onChange={(e) => set('questions', f.questions.map((x, i) => (i === n ? e.target.value : x)))} problem={saving.at(`questions.${n}`)} />
          <Button aria-label={`Remove question ${n + 1}`} onClick={() => set('questions', f.questions.filter((_, i) => i !== n))}>Remove</Button>
        </Fields>
      ))}
      <div className="row"><Button onClick={() => set('questions', [...f.questions, ''])}>Add a question</Button></div>
      <CheckField label="Works" checked={f.active} onChange={(e) => set('active', e.target.checked)} />
    </Form>
  );
}
