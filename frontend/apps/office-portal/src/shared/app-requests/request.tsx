'use client';

import Link from 'next/link';
import { useState } from 'react';
import { ButtonLink, Card, Chip, Details, Fields, FindField, Note, PageHead, SelectField, Tabs, TextArea, TextField, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { correctedHere } from '@binas/staff-web/correcting';
import { findStaff, useForm, useFresh, useLoad, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form, fullDay, fullTime, Loaded, SentForApproval } from '@binas/staff-web/parts';
import { fields, home, stateOf, whats, workOf } from './words';

type Full = Schemas['ClientRequestFull'];
type Known = { of: Full; done: () => void };
const loan = 'requests.request.loan';
const answer = 'requests.request.answer';

export function AppRequestPage({ id }: { id: string }) {
  const one = useLoad(id, (signal) => core.GET('/client-requests/{id}', { params: { path: { id } }, signal }));
  useFresh(one.again);
  return <Loaded from={one}>{(r) => <One key={r.request.version} of={r} done={one.again} />}</Loaded>;
}

function One({ of, done }: Known) {
  const { makes } = useRights();
  const r = of.request;
  const d = of.details;
  const [state, tone] = stateOf(r);
  const open = r.state === 'open' && !r.waits;
  const work = workOf(r);
  const tabs = [
    ...(open && r.what === 'loan' && makes(loan) ? [{ name: 'Make the application', content: <Start of={of} done={done} /> }] : []),
    ...(open && makes(answer) ? [{ name: 'Answer', content: <Answer of={of} done={done} /> }] : []),
  ];
  const [tab, setTab] = useState(() => (correctedHere()?.action === answer ? tabs.length - 1 : 0));
  const money = (x?: string) => (x === undefined ? '' : `${of.currency} ${amount(x)}`);
  const facts: [string, string | undefined][] = [
    ['Product', r.product?.name], ['Amount', money(d.amount)], [r.what === 'loan' ? 'Installments' : 'Time', d.count && String(d.count)], ['Shares', d.shares && String(d.shares)], ['For', d.purpose],
    ['Income in a month', money(d.income)], ['Expenses in a month', money(d.expenses)], ['What is wrong', d.field && fields[d.field]], [r.what === 'data' ? 'How it is right' : 'Note', d.note],
  ].map(([a, b]) => [a as string, b || undefined]);
  return (
    <>
      <PageHead title={`Request ${r.number}`} crumb={<><Link href={home}>Requests from the app</Link> / <span className="num">{r.number}</span></>}>
        <Chip tone={tone}>{state}</Chip>
        {open && work && <ButtonLink href={work[1]}>{work[0]}</ButtonLink>}
        {r.result_id && <ButtonLink look="main" href={`/back-office/loan-applications/${r.result_id}`}>Open the application</ButtonLink>}
      </PageHead>
      {r.waits && <Note tone="wait"><SentForApproval of={r.waits} /></Note>}
      <Card title={whats[r.what]}>
        <Details items={[
          ['Client', <Link key="client" href={`/back-office/clients/${r.client.id}`}>{r.client.name}</Link>], ['Office', r.office.name], ['Asked', fullTime(r.asked_at)],
          ...facts.filter((x): x is [string, string] => x[1] !== undefined),
        ]} />
        {open && r.what !== 'loan' && <p className="soft">Do the work first, with its own checker. Then answer here, so that the client sees that it is done.</p>}
      </Card>
      {r.answered_on && <Card title="Answer to the client"><Details items={[['Answered on', fullDay(r.answered_on)]]} /><p>{r.answer ?? 'Done'}</p></Card>}
      {tabs.length > 0 && <Tabs label="Request" open={Math.min(tab, tabs.length - 1)} onOpen={setTab} items={tabs} />}
    </>
  );
}

/** The application gets what the client wrote. Everything else is added on its own page. */
function Start({ of, done }: Known) {
  const { id, version } = of.request;
  const { f, set } = useForm({ officer: of.officer as Choice | undefined, payout_on: '' }, loan);
  const saving = useSaving(loan);
  return (
    <Form right={loan} saving={saving} fields={['officer_id', 'payout_on']} onSave={async () => {
      if (!f.officer) return saving.miss('officer_id');
      if (!f.payout_on) return saving.miss('payout_on');
      const body = { version, officer_id: f.officer.id, payout_on: f.payout_on };
      if (await saving.save(body, (header) => core.POST('/client-requests/{id}/loan', { params: { path: { id }, header }, body }))) done();
    }}>
      <Fields>
        <FindField label="Loan officer" required value={f.officer} onChange={(c) => set('officer', c)} find={findStaff} problem={saving.at('officer_id')} />
        <TextField label="Payout on" type="date" required value={f.payout_on} onChange={(e) => set('payout_on', e.target.value)} problem={saving.at('payout_on')} />
      </Fields>
      <p className="soft">The application begins with what the client wrote. Guarantors, securities and papers are added there.</p>
    </Form>
  );
}

function Answer({ of, done }: Known) {
  const { id, version } = of.request;
  const { f, set } = useForm({ done: '' as boolean | '', answer: '' }, answer);
  const saving = useSaving(answer);
  return (
    <Form right={answer} saving={saving} fields={['done', 'answer']} onSave={async () => {
      if (f.done === '') return saving.miss('done');
      const words = f.answer.trim();
      if (!f.done && !words) return saving.miss('answer');
      const body = { version, done: f.done, answer: words || undefined };
      if (await saving.save(body, (header) => core.POST('/client-requests/{id}/answer', { params: { path: { id }, header }, body }))) done();
    }}>
      <Fields><SelectField label="Result" required value={String(f.done)} onChange={(e) => set('done', e.target.value === '' ? '' : e.target.value === 'true')} options={[{ value: '', name: 'Choose' }, { value: 'true', name: 'It is done' }, { value: 'false', name: 'We refuse it' }]} problem={saving.at('done')} /></Fields>
      <TextArea label="Words for the client" required={f.done === false} maxLength={500} value={f.answer} onChange={(e) => set('answer', e.target.value)} problem={saving.at('answer')} hint="The client reads them in the app" />
    </Form>
  );
}
