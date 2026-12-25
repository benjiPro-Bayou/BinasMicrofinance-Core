'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Card, Chip, Details, Fields, Figures, Note, PageHead, SelectField, Table, Tabs, TextArea, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount, typed } from '@binas/staff-web/amounts';
import { FileList } from '@binas/staff-web/clients/files';
import { placeOfClient } from '@binas/staff-web/clients/find';
import { core } from '@binas/staff-web/core';
import { correctedHere } from '@binas/staff-web/correcting';
import { useForm, useFresh, useLoad, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form, fullDay, fullTime, Loaded, SentForApproval } from '@binas/staff-web/parts';
import { about, came, events, home, options, results, stateOf, ways } from './words';

type Full = Schemas['ComplaintFull'];
type Known = { of: Full; done: () => void };

export function ComplaintPage({ id }: { id: string }) {
  const one = useLoad(id, (signal) => core.GET('/complaints/{id}', { params: { path: { id } }, signal }));
  useFresh(one.again);
  return <Loaded from={one}>{(c) => <One key={c.complaint.version} of={c} done={one.again} />}</Loaded>;
}

function One({ of, done }: Known) {
  const { makes } = useRights();
  const c = of.complaint;
  const [state, tone] = stateOf(c);
  const open = c.state === 'open' && !c.waits;
  const tabs = [
    ...(open && of.may_answer && makes('complaints.complaint.answer') ? [{ name: 'Answer', content: <Answer of={of} done={done} /> }] : []),
    ...(open && makes('complaints.complaint.pass') ? [{ name: 'Pass on', content: <Pass of={of} done={done} /> }] : []),
    { name: 'History', content: <History of={of} /> },
  ];
  const first = correctedHere()?.action === 'complaints.complaint.pass' ? 'Pass on' : 'Answer';
  const [tab, setTab] = useState(() => (tabs.some((t) => t.name === first) ? tabs.findIndex((t) => t.name === first) : tabs.length - 1));
  return (
    <>
      <PageHead title={`Complaint ${c.number}`} crumb={<><Link href={home}>Complaints</Link> / <span className="num">{c.number}</span></>}><Chip tone={tone}>{state}</Chip></PageHead>
      <Figures items={[
        { name: c.state === 'open' ? 'Answer until' : 'Answered on', value: fullDay(c.answered_on ?? c.due_on), note: c.late ? 'Too late' : undefined },
        { name: 'Who answers', value: c.owner.name },
        { name: 'Client wants the answer by', value: ways[c.way] },
      ]} />
      {c.waits && <Note tone="wait"><SentForApproval of={c.waits} /></Note>}
      {of.answer && c.result && (
        <Card title="Answer" right={<Chip tone={results[c.result][1]}>{results[c.result][0]}</Chip>}>
          <p>{of.answer}</p>
          {c.way !== 'sms' && <Note tone="wait">The client wants the answer by {ways[c.way].toLowerCase()}, so no SMS went out. Please tell the client.</Note>}
          <Details items={[
            ...(of.money_back ? [['Money back', `${of.currency} ${amount(of.money_back)}, to account ${of.account}`] as [string, string]] : []),
            ...(of.lesson ? [['What changes', of.lesson] as [string, string]] : []),
          ]} />
        </Card>
      )}
      <Card title="In the words of the client">
        <p>{of.said}</p>
        <Details items={[
          ['Client', <Link key="client" href={placeOfClient({ kind: 'person', id: c.client.id })}>{c.client.name}</Link>], ['About', c.person ? `${about[c.about]}: ${c.person.name}` : about[c.about]], ['Came by', came[c.came]],
          ['Office', c.office.name], ['Written down', fullTime(c.taken_at)],
        ]} />
        {of.files.length > 0 && <FileList from={{ complaint: c.id }} files={of.files} />}
      </Card>
      <Tabs label="Complaint" open={Math.min(tab, tabs.length - 1)} onOpen={setTab} items={tabs} />
    </>
  );
}

const History = ({ of }: { of: Full }) => (
  <Table label="History" rows={of.history.map((h, n) => ({ ...h, key: String(n) }))} rowKey={(h) => h.key} columns={[
    { name: 'What', cell: (h) => events[h.what] }, { name: 'When', cell: (h) => fullTime(h.at) }, { name: 'By', cell: (h) => h.by }, { name: 'Who answers then', cell: (h) => h.to }, { name: 'Note', cell: (h) => h.note },
  ]} />
);

const answer = 'complaints.complaint.answer';
function Answer({ of, done }: Known) {
  const { id, version, client, way } = of.complaint;
  const { f, set } = useForm({ result: '' as Schemas['ComplaintResult'] | '', answer: '', lesson: '', money_back: '', account_id: '' }, answer);
  const saving = useSaving(answer);
  const accounts = useLoad(`accounts of ${client.id}`, (signal) => core.GET('/accounts', { params: { query: { client: client.id, kind: 'savings', status: 'active', limit: 50 } }, signal }));
  const mayPay = f.result === 'right' || f.result === 'partly';
  const to = accounts.data?.items ?? [];
  return (
    <Form right={answer} saving={saving} fields={['result', 'answer', 'lesson', 'money_back', 'account_id']} onSave={async () => {
      if (!f.result) return saving.miss('result');
      const back = mayPay && f.money_back.trim() ? typed(f.money_back) : undefined;
      const body = { version, result: f.result, answer: f.answer.trim(), lesson: f.lesson.trim() || undefined, money_back: back, account_id: back ? f.account_id || to[0]?.id : undefined };
      if (await saving.save(body, (header) => core.POST('/complaints/{id}/answer', { params: { path: { id }, header }, body }))) done();
    }}>
      <Fields>
        <SelectField label="Result" required value={f.result} onChange={(e) => set('result', e.target.value as typeof f.result)} options={[{ value: '', name: 'Choose' }, ...options(results as never).map(({ value }) => ({ value, name: results[value as Schemas['ComplaintResult']][0] }))]} problem={saving.at('result')} />
      </Fields>
      <TextArea label="Answer to the client" required maxLength={500} value={f.answer} onChange={(e) => set('answer', e.target.value)} problem={saving.at('answer')} hint={way === 'sms' ? 'The client gets these words by SMS when a second person agreed' : `The client wants to hear it by ${ways[way].toLowerCase()}, so tell it yourself`} />
      {mayPay && (
        <Fields>
          <TextField label="Money back" inputMode="decimal" value={f.money_back} onChange={(e) => set('money_back', e.target.value)} problem={saving.at('money_back')} hint="Empty for none" />
          <SelectField label="To the account" value={f.account_id || to[0]?.id || ''} onChange={(e) => set('account_id', e.target.value)} options={to.length ? to.map((a) => ({ value: a.id, name: `${a.number}, ${a.product.name}, ${a.currency}` })) : [{ value: '', name: 'The client has no savings account' }]} problem={saving.at('account_id')} />
        </Fields>
      )}
      <TextArea label="What changes, so that it does not happen again" maxLength={500} value={f.lesson} onChange={(e) => set('lesson', e.target.value)} problem={saving.at('lesson')} />
    </Form>
  );
}

const pass = 'complaints.complaint.pass';
function Pass({ of, done }: Known) {
  const { id, version, office, person, owner } = of.complaint;
  const { f, set } = useForm({ owner_id: '', note: '' }, pass);
  const saving = useSaving(pass);
  const people = useLoad(`people of ${id}`, (signal) => core.GET('/complaints/people', { params: { query: { office: office.id, about: person?.id } }, signal }));
  return (
    <Form right={pass} saving={saving} fields={['owner_id', 'note']} onSave={async () => {
      if (!f.owner_id) return saving.miss('owner_id');
      const body = { version, owner_id: f.owner_id, note: f.note.trim() };
      if (await saving.save(body, (header) => core.POST('/complaints/{id}/owner', { params: { path: { id }, header }, body }))) done();
    }}>
      <Fields>
        <SelectField label="Give it to" required value={f.owner_id} onChange={(e) => set('owner_id', e.target.value)} options={[{ value: '', name: 'Choose' }, ...(people.data?.items ?? []).filter((p) => p.id !== owner.id).map((p) => ({ value: p.id, name: p.name }))]} problem={saving.at('owner_id') ?? people.problem?.text} />
        <TextField label="Why, or a question" required wide maxLength={300} value={f.note} onChange={(e) => set('note', e.target.value)} problem={saving.at('note')} />
      </Fields>
      <p className="soft">The last day for the answer stays the same.</p>
    </Form>
  );
}
