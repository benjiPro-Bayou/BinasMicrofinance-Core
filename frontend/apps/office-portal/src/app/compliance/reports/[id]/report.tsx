'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, Card, CheckField, Chip, Details, Figures, Note, PageHead, Table, TextArea, type Tone } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { useFresh, useLoad, useSaving, useToday } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form, fullDay, fullTime, Loaded, SentForApproval } from '@binas/staff-web/parts';
import { problemOf } from '@binas/staff-web/problems';
import { keepBlob } from '@binas/staff-web/reports';
import { reportsHome } from '../../authority';
import { Receipt } from '../../cases/people';
import { stateOf } from '../reports';

const makes = 'authority.report.make', approves = 'authority.report.approve', receipt = 'authority.report.receipt';
type Full = Schemas['AuthorityReportFull'];
type Version = Schemas['AuthorityVersion'];
type Known = { of: Full; done: () => void };

const states: Record<Version['state'], [string, Tone]> = { draft: ['Not approved', 'wait'], approved: ['Approved, to send', 'wait'], sent: ['Sent', 'good'], replaced: ['Replaced', 'off'] };
const checkNames: Record<Schemas['AuthorityCheck']['kind'], string> = { period_over: 'The period is over', books_closed: 'All offices closed the books', lines_equal: 'Both lines are equal', question: 'Question' };

export function ReportOfPeriod({ id }: { id: string }) {
  const one = useLoad(id, (signal) => core.GET('/authority/reports/{id}', { params: { path: { id } }, signal }));
  useFresh(one.again);
  return <Loaded from={one}>{(r) => <One key={r.report.version} of={r} done={one.again} />}</Loaded>;
}

function One({ of, done }: Known) {
  const today = useToday();
  const { makes: may } = useRights();
  const r = of.report;
  const [state, tone] = stateOf(r, today);
  const draft = of.versions.find((v) => v.state === 'draft');
  const ready = of.versions.find((v) => v.state === 'approved');
  const free = !r.waits;
  return (
    <>
      <PageHead title={r.form.name} crumb={<><Link href={reportsHome}>Reports for the authority</Link> / {fullDay(r.until)}</>}><Chip tone={tone}>{state}</Chip></PageHead>
      <Figures items={[{ name: 'Period', value: fullDay(r.until), note: `From ${fullDay(r.from)}` }, { name: 'Goes to', value: r.goes_to }, { name: 'Send until', value: fullDay(r.due_on), note: r.late ? 'Too late' : undefined }]} />
      {r.waits && <Note tone="wait"><SentForApproval of={r.waits} /></Note>}
      {draft && <Draft of={of} version={draft} done={done} />}
      {ready && free && may(receipt) && (
        <Receipt key={ready.number} right={receipt} version={r.version} today={today ?? ''} done={done}
          send={(body, header) => core.POST('/authority/reports/{id}/versions/{number}/receipt', { params: { path: { id: r.id, number: ready.number }, header }, body })} />
      )}
      {free && may(makes) && <Make of={of} again={!!draft || !!ready} done={done} />}
      <Versions of={of} />
    </>
  );
}

function Checks({ of }: { of: Version }) {
  return (
    <Table label="Checks" rows={of.checks.map((c, n) => ({ ...c, key: String(n) }))} rowKey={(c) => c.key} columns={[
      { name: 'Check', cell: (c) => (c.kind === 'question' ? c.text : <>{checkNames[c.kind]}{c.text && <span className="soft"> {c.text}</span>}</>) }, { name: 'Result', cell: (c) => <Chip tone={c.ok ? 'good' : 'bad'}>{c.ok ? 'Yes' : 'No'}</Chip> },
    ]} />
  );
}

/** The version that nobody approved yet. Its maker looks at it and asks for the approval. */
function Draft({ of, version: v, done }: Known & { version: Version }) {
  const r = of.report;
  const saving = useSaving(approves);
  const good = v.checks.every((c) => c.ok);
  const parts = (
    <>
      <Details items={[['Made by', v.made_by], ['Made at', fullTime(v.made_at)], ...(v.reason ? [['Corrects because', v.reason] as [string, string]] : [])]} />
      <div className="row"><Take of={r} version={v} /></div>
      <Checks of={v} />
    </>
  );
  if (r.waits || !v.mine || !good) {
    return (
      <Card title={`Version ${v.number}, not approved`}>
        {parts}
        {!r.waits && <Note tone="wait">{good ? `Only ${v.made_by} can send this version for approval. You can make a new one.` : 'Nobody can approve it while a check says no. Make it again when everything is done.'}</Note>}
      </Card>
    );
  }
  return (
    <Form title={`Version ${v.number}, not approved`} right={approves} saving={saving} fields={[]} onSave={async () => {
      const body = { version: r.version };
      if (await saving.save({ number: v.number, ...body }, (header) => core.POST('/authority/reports/{id}/versions/{number}/approval', { params: { path: { id: r.id, number: v.number }, header }, body }))) done();
    }}>
      {parts}
      <p className="soft">Take the file out and look at it before you send it to the second person.</p>
    </Form>
  );
}

function Make({ of, again, done }: Known & { again: boolean }) {
  const r = of.report;
  const [answers, setAnswers] = useState<boolean[]>(of.questions.map(() => false));
  const [reason, setReason] = useState('');
  const saving = useSaving(makes);
  const sent = r.state === 'sent';
  return (
    <Form title={sent ? 'Make a corrected version' : again ? 'Make it again' : 'Make the report'} right={makes} atOnce action="Make the file" saving={saving} fields={['reason']} onSave={async () => {
      if (sent && !reason.trim()) return saving.miss('reason');
      const body = { version: r.version, answers, reason: reason.trim() || undefined };
      if (await saving.save(body, (header) => core.POST('/authority/reports/{id}/versions', { params: { path: { id: r.id }, header }, body }))) done();
    }}>
      <p>The file is made from the books as they are now and kept like that. Then you look at it and send it for approval.</p>
      {of.questions.map((q, n) => <CheckField key={n} label={q} checked={answers[n]} onChange={(e) => setAnswers(answers.map((a, i) => (i === n ? e.target.checked : a)))} />)}
      {sent && <TextArea label="Why it is corrected" required maxLength={300} value={reason} onChange={(e) => setReason(e.target.value)} problem={saving.at('reason')} hint="The version that was sent stays as it is" />}
    </Form>
  );
}

function Take({ of, version: v }: { of: Full['report']; version: Version }) {
  const { sees } = useRights();
  const [problem, setProblem] = useState<string>();
  if (!sees('authority.report.file')) return null;
  const take = async () => {
    setProblem(undefined);
    const { data, error } = await core.GET('/authority/reports/{id}/versions/{number}/file', { params: { path: { id: of.id, number: v.number } }, parseAs: 'blob' });
    if (data) keepBlob(data as unknown as Blob, `${v.state === 'draft' || !v.approved_by ? 'NOT APPROVED ' : ''}${v.file}`); else setProblem(problemOf(error).text);
  };
  return <><Button aria-label={`Take out version ${v.number}`} onClick={() => void take()}>Take out the file</Button>{problem && <span role="alert">{problem}</span>}</>;
}

const Versions = ({ of }: { of: Full }) => of.versions.length > 0 && (
  <Table label="All versions" rows={of.versions} rowKey={(v) => String(v.number)} columns={[
    { name: 'Version', cell: (v) => `Version ${v.number}` }, { name: 'State', cell: (v) => <Chip tone={states[v.state][1]}>{states[v.state][0]}</Chip> }, { name: 'Made by', cell: (v) => v.made_by }, { name: 'Made at', cell: (v) => fullTime(v.made_at) },
    { name: 'Approved by', cell: (v) => v.approved_by }, { name: 'Sent on', cell: (v) => v.sent_on && fullDay(v.sent_on) }, { name: 'Receipt', cell: (v) => v.receipt }, { name: 'Why corrected', cell: (v) => v.reason }, { name: '', cell: (v) => v.state !== 'draft' && <Take of={of.report} version={v} /> },
  ]} />
);
