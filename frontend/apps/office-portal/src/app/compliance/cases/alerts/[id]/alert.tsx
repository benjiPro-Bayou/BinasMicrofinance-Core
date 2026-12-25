'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Card, Chip, Details, Fields, Figures, Note, PageHead, SelectField, Tabs, TextArea } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { money } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { correctedHere } from '@binas/staff-web/correcting';
import { useForm, useFresh, useLoad, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { newId } from '@binas/staff-web/new-id';
import { Form, fullDay, fullTime, Loaded, SentForApproval } from '@binas/staff-web/parts';
import { PassOn, Payments } from '../../people';
import { alertState, home, rules } from '../../words';

const decide = 'monitoring.alert.decide', pass = 'monitoring.alert.pass';
type Full = Schemas['AlertFull'];

export function AlertPage({ id }: { id: string }) {
  const one = useLoad(id, (signal) => core.GET('/monitoring/alerts/{id}', { params: { path: { id } }, signal }));
  useFresh(one.again);
  return <Loaded from={one}>{(a) => <One key={a.alert.version} of={a} done={one.again} />}</Loaded>;
}

function One({ of, done }: { of: Full; done: () => void }) {
  const { makes } = useRights();
  const a = of.alert;
  const [state, tone] = alertState(a);
  const open = a.state === 'open' && !a.waits;
  const tabs = [
    ...(open && of.may_decide ? [{ name: 'Decide', content: <Decide of={of} done={done} /> }] : []),
    ...(open && makes(pass) ? [{ name: 'Pass on', content: <PassOn right={pass} office={a.office.id} owner={a.owner?.id} version={a.version} done={done} send={(body, header) => core.POST('/monitoring/alerts/{id}/owner', { params: { path: { id: a.id }, header }, body })} /> }] : []),
  ];
  const [tab, setTab] = useState(() => (correctedHere()?.action === pass ? tabs.length - 1 : 0));
  return (
    <>
      <PageHead title={`Alert ${a.number}`} crumb={<><Link href={home}>Cases</Link> / <span className="num">{a.number}</span></>}><Chip tone={tone}>{state}</Chip></PageHead>
      <Figures items={[
        { name: 'Moved in these days', value: money(a), note: a.usual === undefined ? undefined : `A usual day is ${money({ amount: a.usual, currency: a.currency })}` },
        { name: 'Payments', value: String(a.payments) },
        { name: 'Who decides', value: a.owner?.name ?? 'Nobody yet' },
        { name: 'Decide until', value: fullDay(a.due_on), note: a.late ? 'Too late' : undefined },
      ]} />
      {a.waits && <Note tone="wait"><SentForApproval of={a.waits} /></Note>}
      <Card title={rules[a.rule]}>
        <Details items={[
          ['Client', <Link key="client" href={`/back-office/clients/${a.client.id}`}>{a.client.name}</Link>], ['Office', a.office.name], ['Days', a.from === a.until ? fullDay(a.from) : `${fullDay(a.from)} to ${fullDay(a.until)}`], ['Found', fullTime(a.found_at)],
          ...(a.reason ? [['Decision', `${a.reason} (${a.decided_by})`] as [string, string]] : []),
          ...(a.case ? [['Case', <Link key="case" href={`${home}/${a.case.id}`}>{a.case.name}</Link>] as [string, React.ReactNode]] : []),
        ]} />
      </Card>
      {tabs.length > 0 && <Tabs label="Alert" open={Math.min(tab, tabs.length - 1)} onOpen={setTab} items={tabs} />}
      {open && !of.may_decide && <Note>Only the one who has this alert decides about it.</Note>}
      <Payments of={of.payments} more={of.more} />
    </>
  );
}

function Decide({ of, done }: { of: Full; done: () => void }) {
  const [fresh] = useState(newId);
  const { f, set } = useForm({ state: '' as Schemas['AlertDecision']['state'] | '', case_id: of.cases[0]?.id ?? '', reason: '' }, decide);
  const saving = useSaving(decide);
  const inCase = of.cases.some((c) => c.id === f.case_id) ? f.case_id : '';
  return (
    <Form right={decide} saving={saving} fields={['state', 'case_id', 'reason']} onSave={async () => {
      if (!f.state) return saving.miss('state');
      const body = { version: of.alert.version, state: f.state, case_id: f.state === 'case' ? inCase || fresh : undefined, reason: f.reason.trim() };
      if (await saving.save(body, (header) => core.POST('/monitoring/alerts/{id}/decision', { params: { path: { id: of.alert.id }, header }, body }))) done();
    }}>
      <Fields>
        <SelectField label="Decision" required value={f.state} onChange={(e) => set('state', e.target.value as typeof f.state)} options={[{ value: '', name: 'Choose' }, { value: 'nothing', name: 'Nothing wrong' }, { value: 'case', name: 'Look deeper, in a case' }]} problem={saving.at('state')} />
        {f.state === 'case' && <SelectField label="Case" value={inCase} onChange={(e) => set('case_id', e.target.value)} options={[...of.cases.map((c) => ({ value: c.id, name: c.name })), { value: '', name: 'A new case' }]} problem={saving.at('case_id')} />}
      </Fields>
      <TextArea label="Why" required maxLength={500} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={saving.at('reason')} />
    </Form>
  );
}
