'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, Card, Chip, Fields, Figures, Note, PageHead, Table, Tabs, TextArea, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount, money } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { correctedHere } from '@binas/staff-web/correcting';
import { useForm, useFresh, useLoad, useSaving, useToday } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form, fullDay, fullTime, Loaded, SentForApproval } from '@binas/staff-web/parts';
import { problemOf } from '@binas/staff-web/problems';
import { keepBlob } from '@binas/staff-web/reports';
import { Receipt } from '../../people';
import { home, largeState, missing, paymentName } from '../../words';

const facts = 'monitoring.large.save', receipt = 'monitoring.large.receipt';
type Full = Schemas['LargeCashFull'];

export function LargePage({ id }: { id: string }) {
  const one = useLoad(id, (signal) => core.GET('/monitoring/large-cash/{id}', { params: { path: { id } }, signal }));
  useFresh(one.again);
  return <Loaded from={one}>{(l) => <One key={l.large.version} of={l} done={one.again} />}</Loaded>;
}

function One({ of, done }: { of: Full; done: () => void }) {
  const { makes } = useRights();
  const today = useToday();
  const l = of.large;
  const [state, tone] = largeState(l);
  const todo = (l.state === 'open' || l.state === 'ready') && !l.waits;
  const tabs = [
    ...(todo && l.state === 'ready' && makes(receipt) ? [{ name: 'Receipt', content: <Receipt right={receipt} version={l.version} today={today ?? ''} done={done} send={(body, header) => core.POST('/monitoring/large-cash/{id}/receipt', { params: { path: { id: l.id }, header }, body })} /> }] : []),
    ...(todo && makes(facts) ? [{ name: 'Facts', content: <Facts of={of} done={done} /> }] : []),
  ];
  const [tab, setTab] = useState(() => (correctedHere()?.action === facts ? tabs.length - 1 : 0));
  return (
    <>
      <PageHead title={l.client.name} crumb={<><Link href={home}>Cases</Link> / Large cash</>}><Chip tone={tone}>{state}</Chip></PageHead>
      <Figures items={[
        { name: 'Day', value: fullDay(l.day), note: l.office.name },
        { name: 'Cash in', value: money({ amount: l.cash_in, currency: l.currency }) }, { name: 'Cash out', value: money({ amount: l.cash_out, currency: l.currency }) },
        { name: 'Send until', value: fullDay(l.due_on), note: l.late ? 'Too late' : undefined },
      ]} />
      {l.waits && <Note tone="wait"><SentForApproval of={l.waits} /></Note>}
      {todo && of.missing.length > 0 && <Note tone="wait">Nobody wrote down {of.missing.map((m) => missing[m]).join(' and ')} of <Link href={`/back-office/clients/${l.client.id}`}>{l.client.name}</Link>. The authority wants to know it.</Note>}
      {l.state === 'dropped' && <Note>A payment was taken back, so nothing has to be told about this day.</Note>}
      {tabs.length > 0 && <Tabs label="Large cash" open={Math.min(tab, tabs.length - 1)} onOpen={setTab} items={tabs} />}
      <Files of={of} />
      <Table label="Cash of this day" rows={of.payments.map((p, n) => ({ ...p, key: String(n) }))} rowKey={(p) => p.key} columns={[
        { name: 'Time', cell: (p) => fullTime(p.at) }, { name: 'Payment', cell: (p) => paymentName(p.what) }, { name: 'Office', cell: (p) => p.office }, { name: 'Paid in by', cell: (p) => p.person },
        { name: 'Receipt', cell: (p) => <span className="num">{p.receipt}</span> }, { name: 'Cash in', right: true, cell: (p) => p.in && amount(p.amount) }, { name: 'Cash out', right: true, cell: (p) => !p.in && amount(p.amount) },
      ]} />
    </>
  );
}

function Files({ of }: { of: Full }) {
  const { sees } = useRights();
  const [problem, setProblem] = useState<string>();
  if (!of.files.length) return null;
  const take = async (number: number) => {
    setProblem(undefined);
    const { data, error } = await core.GET('/monitoring/large-cash/{id}/files/{number}', { params: { path: { id: of.large.id, number } }, parseAs: 'blob' });
    if (data) keepBlob(data as unknown as Blob, `large-cash-${of.client_number}-${of.large.day}-v${number}.csv`); else setProblem(problemOf(error).text);
  };
  return (
    <Card title="Files for the authority">
      {problem && <Note tone="bad">{problem}</Note>}
      <Table label="Files" rows={of.files} rowKey={(f) => String(f.number)} columns={[
        { name: 'File', cell: (f) => `Version ${f.number}` }, { name: 'Where the money comes from', cell: (f) => f.origin }, { name: 'Purpose', cell: (f) => f.purpose }, { name: 'Made by', cell: (f) => f.made_by }, { name: 'Approved by', cell: (f) => f.approved_by },
        { name: 'Sent', cell: (f) => f.sent_on && `${fullDay(f.sent_on)}, ${f.receipt}` }, { name: '', cell: (f) => sees('monitoring.large.file') && <Button aria-label={`Take out version ${f.number}`} onClick={() => void take(f.number)}>Take out</Button> },
      ]} />
    </Card>
  );
}

function Facts({ of, done }: { of: Full; done: () => void }) {
  const last = of.files[0];
  const { f, set } = useForm({ origin: last?.origin ?? '', purpose: last?.purpose ?? '', person: last?.person ?? of.payments.find((p) => p.person)?.person ?? '' }, facts);
  const saving = useSaving(facts);
  return (
    <Form right={facts} saving={saving} fields={['origin', 'purpose', 'person']} onSave={async () => {
      const body = { version: of.large.version, origin: f.origin.trim(), purpose: f.purpose.trim(), person: f.person.trim() || undefined };
      if (await saving.save(body, (header) => core.POST('/monitoring/large-cash/{id}/facts', { params: { path: { id: of.large.id }, header }, body }))) done();
    }}>
      <TextArea label="Where the money comes from" required maxLength={500} value={f.origin} onChange={(e) => set('origin', e.target.value)} problem={saving.at('origin')} />
      <TextArea label="What it is for" required maxLength={500} value={f.purpose} onChange={(e) => set('purpose', e.target.value)} problem={saving.at('purpose')} />
      <Fields><TextField label="Who came instead of the client" maxLength={200} value={f.person} onChange={(e) => set('person', e.target.value)} problem={saving.at('person')} hint="Empty when the client came" /></Fields>
      <p className="soft">When the second person agrees, the file is made with the client, the ID, the address and every payment of this day.</p>
    </Form>
  );
}
