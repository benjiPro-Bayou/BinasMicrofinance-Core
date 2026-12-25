'use client';

import Link from 'next/link';
import { useState } from 'react';
import { ButtonLink, Chip, Figures, Note, PageHead, SelectField, Table, Tabs, Tools, type Tone } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { useFresh, useLoad, usePages, useToday } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { fullDay, NewestFirst, SentForApproval } from '@binas/staff-web/parts';
import { some } from '@binas/staff-web/requests';
import { every, reportsHome } from '../authority';

type Report = Schemas['AuthorityReport'];

export function stateOf(r: Report, today = ''): [string, Tone] {
  if (r.waits) return ['Waits for a second person', 'wait'];
  if (r.state === 'sent') return r.correcting ? ['Sent, being corrected', 'wait'] : ['Sent', 'good'];
  if (r.late) return ['Late', 'bad'];
  if (r.state === 'ready') return ['To send', 'wait'];
  return r.until < today ? ['Open', 'wait'] : ['Not due', 'off'];
}

export function AuthorityReports() {
  const { sees, makes } = useRights();
  const { data: n, again } = useLoad('authority numbers', (signal) => core.GET('/authority/numbers', { signal }));
  useFresh(again);
  const forms = sees('authority.form.view');
  return (
    <>
      <PageHead title="Reports for the authority">{makes('authority.form.save') && <ButtonLink href={`${reportsHome}/forms/new`}>New report</ButtonLink>}</PageHead>
      <Figures items={[
        { name: 'Late', value: n ? String(n.late) : '…' }, { name: 'To send', value: n ? String(n.open) : '…', note: 'The period is over' }, { name: 'Sent in 90 days', value: n ? String(n.sent) : '…' },
        { name: 'Ratios past a limit', value: n ? String(n.broken) : '…', note: n && n.warnings ? `${n.warnings} more close to one` : undefined, href: sees('authority.ratio.view') ? '/compliance/limits-and-ratios' : undefined },
      ]} />
      <Tabs label="Reports" items={[
        { name: 'To send', content: <List which="open" /> }, { name: 'Sent', content: <List which="sent" /> }, ...(forms ? [{ name: 'Forms and dates', content: <FormList /> }] : []),
      ]} />
      <Note>The reports, their dates and their figures are samples. Compliance sets them to the rules that are valid today. This program sends nothing to the authority by itself.</Note>
      <p className="soft">Days with large cash and reports about clients stand under <Link href="/compliance/cases">Cases</Link>.</p>
    </>
  );
}

function List({ which }: { which: 'open' | 'sent' }) {
  const today = useToday();
  const { sees } = useRights();
  const [form, setForm] = useState('');
  const forms = useLoad('authority forms', (signal) => (sees('authority.form.view') ? core.GET('/authority/forms', { signal }) : Promise.resolve({ data: { items: [] } })));
  const pages = usePages(`${which}${form}`);
  const list = useLoad(`authority reports ${which} ${form} ${pages.cursor}`, (signal) => core.GET('/authority/reports', { params: { query: { list: which, form: form || undefined, cursor: pages.cursor, limit: 25 } }, signal }));
  useFresh(list.again);
  return (
    <>
      <Tools><SelectField hideLabel label="Report" value={form} onChange={(e) => setForm(e.target.value)} options={[{ value: '', name: 'All reports' }, ...(forms.data?.items ?? []).map((f) => ({ value: f.id, name: f.content.name }))]} /></Tools>
      <Table label={which === 'open' ? 'Reports to send' : 'Reports that were sent'} rows={list.data?.items} rowKey={(r) => r.id} problem={list.problem?.text} empty={which === 'open' ? 'Nothing has to be sent.' : 'Nothing was sent yet.'} columns={[
        { name: 'Report', cell: (r) => <Link href={`${reportsHome}/${r.id}`}>{r.form.name}</Link> }, { name: 'Period', cell: (r) => `${fullDay(r.from)} to ${fullDay(r.until)}` }, { name: 'Goes to', cell: (r) => r.goes_to },
        { name: 'Send until', cell: (r) => fullDay(r.due_on) }, { name: 'Versions', right: true, cell: (r) => r.versions || '' }, { name: 'State', cell: (r) => { const [name, tone] = stateOf(r, today); return <Chip tone={tone}>{name}</Chip>; } },
      ]} />
      {list.data && <NewestFirst pages={pages} next={list.data.next} order={which === 'open' ? 'The first last day on top' : undefined} />}
    </>
  );
}

function FormList() {
  const list = useLoad('authority forms', (signal) => core.GET('/authority/forms', { signal }));
  useFresh(list.again);
  return (
    <Table label="Forms and dates" rows={list.data?.items} rowKey={(f) => f.id} problem={list.problem?.text} columns={[
      { name: 'Report', cell: (f) => <Link href={`${reportsHome}/forms/${f.id}`}>{f.content.name}</Link> }, { name: 'Goes to', cell: (f) => f.content.goes_to }, { name: 'How often', cell: (f) => every[f.content.every] },
      { name: 'Last day', cell: (f) => `${some(f.content.days, 'day')} after the period` }, { name: 'Reminder', cell: (f) => `${some(f.content.remind_days, 'day')} before, then every day` }, { name: 'Figures from', cell: (f) => f.report ?? some(f.content.lines.length, 'own line') },
      { name: 'State', cell: (f) => (f.waits ? <SentForApproval of={f.waits} /> : <Chip tone={f.content.active ? 'good' : 'off'}>{f.content.active ? 'Works' : 'Off'}</Chip>) },
    ]} />
  );
}
