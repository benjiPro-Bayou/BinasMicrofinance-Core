'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Card, Chip, Details, Fields, Figures, Note, PageHead, SelectField, Table, Tabs, TextArea, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { money } from '@binas/staff-web/amounts';
import { FileList, FilesField, type FileFacts } from '@binas/staff-web/clients/files';
import { core } from '@binas/staff-web/core';
import { correctedHere } from '@binas/staff-web/correcting';
import { useForm, useFresh, useLoad, useSaving, useToday } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form, fullDay, fullTime, Loaded, SentForApproval } from '@binas/staff-web/parts';
import { PassOn, Receipt } from '../people';
import { alertState, caseState, choices, events, home, options, rules } from '../words';

const decide = 'monitoring.case.decide', pass = 'monitoring.case.pass', note = 'monitoring.case.note', receipt = 'monitoring.case.receipt';
type Full = Schemas['CaseFull'];
type Known = { of: Full; done: () => void };
/** The tabs come and go with the state of the case, so the open one is known by its name. */
type OpenTab = { tab?: string; onTab: (name?: string) => void };

export function CasePage({ id }: { id: string }) {
  const one = useLoad(id, (signal) => core.GET('/monitoring/cases/{id}', { params: { path: { id } }, signal }));
  useFresh(one.again);
  const [tab, setTab] = useState(() => ({ [pass]: 'Pass on', [note]: 'Notes and papers' } as Record<string, string>)[correctedHere()?.action ?? '']);
  return <Loaded from={one}>{(c) => <One key={`${c.case.version} ${c.history.length}`} of={c} done={one.again} tab={tab} onTab={setTab} />}</Loaded>;
}

function One({ of, done, tab, onTab }: Known & OpenTab) {
  const { makes } = useRights();
  const today = useToday();
  const c = of.case;
  const [state, tone] = caseState(c);
  const free = !c.waits;
  const tabs = [
    ...(c.state === 'open' && free && of.may_decide ? [{ name: 'Decision', content: <Decide of={of} done={done} /> }] : []),
    ...(c.state === 'reporting' && free && makes(receipt) ? [{ name: 'Receipt', content: <Receipt right={receipt} version={c.version} today={today ?? ''} done={done} send={(body, header) => core.POST('/monitoring/cases/{id}/receipt', { params: { path: { id: c.id }, header }, body })} /> }] : []),
    { name: 'History', content: <History of={of} /> },
    ...(c.state !== 'closed' && makes(note) ? [{ name: 'Notes and papers', content: <AddNote of={of} done={done} /> }] : []),
    ...(c.state !== 'closed' && free && makes(pass) ? [{ name: 'Pass on', content: <PassOn right={pass} office={c.office.id} owner={c.owner?.id} version={c.version} done={done} send={(body, header) => core.POST('/monitoring/cases/{id}/owner', { params: { path: { id: c.id }, header }, body })} /> }] : []),
  ];
  return (
    <>
      <PageHead title={`Case ${c.number}`} crumb={<><Link href={home}>Cases</Link> / <span className="num">{c.number}</span></>}><Chip tone={tone}>{state}</Chip></PageHead>
      <Figures items={[
        { name: 'Client', value: c.client.name, note: of.client_number },
        { name: 'Who looks at it', value: c.owner?.name ?? 'Nobody yet' },
        { name: c.state === 'closed' ? 'Was open until' : 'Until', value: fullDay(c.due_on), note: c.late ? 'Too late' : undefined },
      ]} />
      {c.waits && <Note tone="wait"><SentForApproval of={c.waits} /></Note>}
      <Card title="What this is about">
        <p>{of.reason}</p>
        <Details items={[
          ['Client', <Link key="client" href={`/back-office/clients/${c.client.id}`}>{c.client.name}</Link>], ['Office', c.office.name], ['Opened on', fullDay(c.opened_on)],
          ...(c.choice ? [['Last decision', choices[c.choice]] as [string, string]] : []),
          ...(of.receipt && of.sent_on ? [['Sent to the authority', `${fullDay(of.sent_on)}, receipt ${of.receipt}`] as [string, string]] : []),
          ...(of.made_by ? [['Report made by', of.made_by] as [string, string]] : []), ...(of.approved_by ? [['Report approved by', of.approved_by] as [string, string]] : []),
        ]} />
      </Card>
      {of.report && <Card title="Report for the authority"><p className="prose">{of.report}</p></Card>}
      {of.alerts.length > 0 && (
        <Table label="Alerts of this case" rows={of.alerts} rowKey={(a) => a.id} columns={[
          { name: 'Number', cell: (a) => <Link href={`${home}/alerts/${a.id}`} className="num">{a.number}</Link> }, { name: 'What the rule found', cell: (a) => rules[a.rule] }, { name: 'Moved', right: true, cell: (a) => money(a) },
          { name: 'Days', cell: (a) => (a.from === a.until ? fullDay(a.from) : `${fullDay(a.from)} to ${fullDay(a.until)}`) }, { name: 'State', cell: (a) => { const [name, look] = alertState(a); return <Chip tone={look}>{name}</Chip>; } },
        ]} />
      )}
      <Tabs label="Case" open={Math.max(0, tabs.findIndex((t) => t.name === tab))} onOpen={(n) => onTab(tabs[n]?.name)} items={tabs} />
    </>
  );
}

function History({ of }: { of: Full }) {
  return (
    <>
      <Table label="History" rows={of.history.map((h, n) => ({ ...h, key: String(n) }))} rowKey={(h) => h.key} columns={[
        { name: 'What', cell: (h) => events[h.what] }, { name: 'When', cell: (h) => fullTime(h.at) }, { name: 'By', cell: (h) => h.by }, { name: 'To', cell: (h) => h.to }, { name: 'Decision', cell: (h) => h.choice && choices[h.choice] }, { name: 'Note', cell: (h) => h.note },
      ]} />
      {of.files.length > 0 && <Card title="Papers"><FileList from={{ case: of.case.id }} files={of.files} /></Card>}
    </>
  );
}

function AddNote({ of, done }: Known) {
  const { f, set } = useForm({ note: '' }, note);
  const [files, setFiles] = useState<FileFacts[]>([]);
  const saving = useSaving(note);
  return (
    <Form right={note} atOnce action="Add note" saving={saving} fields={['note', 'files']} onSave={async () => {
      const body = { note: f.note.trim(), files: files.map((x) => x.id) };
      if (await saving.save(body, (header) => core.POST('/monitoring/cases/{id}/notes', { params: { path: { id: of.case.id }, header }, body }))) done();
    }}>
      <TextArea label="Note" required maxLength={2000} value={f.note} onChange={(e) => set('note', e.target.value)} problem={saving.at('note')} />
      <Fields><FilesField label="Papers" value={files} onChange={setFiles} problem={saving.within('files')} /></Fields>
      <p className="soft">A note is never changed or taken away.</p>
    </Form>
  );
}

const hints: Record<Schemas['CaseChoice'], string> = {
  nothing: 'The case is closed.', papers: 'The case stays open until the day you choose. Do not tell the client why you ask.', risk: 'The case is closed. Change the risk on the page of the client.',
  block: 'The case is closed. Block the client under Administration, Client blocks.', report: 'The report is kept here. After the second person agreed, somebody sends it and writes down the receipt.',
};

function Decide({ of, done }: Known) {
  const { f, set } = useForm({ choice: '' as Schemas['CaseChoice'] | '', reason: '', until: '', report: of.report ?? '' }, decide);
  const saving = useSaving(decide);
  return (
    <Form right={decide} saving={saving} fields={['choice', 'reason', 'until', 'report']} onSave={async () => {
      if (!f.choice) return saving.miss('choice');
      if (f.choice === 'papers' && !f.until) return saving.miss('until');
      if (f.choice === 'report' && !f.report.trim()) return saving.miss('report');
      const body = { version: of.case.version, choice: f.choice, reason: f.reason.trim(), until: f.choice === 'papers' ? f.until : undefined, report: f.choice === 'report' ? f.report.trim() : undefined };
      if (await saving.save(body, (header) => core.POST('/monitoring/cases/{id}/decision', { params: { path: { id: of.case.id }, header }, body }))) done();
    }}>
      <Fields>
        <SelectField label="Decision" required value={f.choice} onChange={(e) => set('choice', e.target.value as typeof f.choice)} options={[{ value: '', name: 'Choose' }, ...options(choices)]} problem={saving.at('choice')} />
        {f.choice === 'papers' && <TextField label="Until" type="date" required value={f.until} onChange={(e) => set('until', e.target.value)} problem={saving.at('until')} />}
      </Fields>
      {f.choice && <Note>{hints[f.choice]}</Note>}
      <TextArea label="Why" required maxLength={2000} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={saving.at('reason')} />
      {f.choice === 'report' && <TextArea label="What happened, in words for the authority" required maxLength={5000} value={f.report} onChange={(e) => set('report', e.target.value)} problem={saving.at('report')} />}
    </Form>
  );
}
