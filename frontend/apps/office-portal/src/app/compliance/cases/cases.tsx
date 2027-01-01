'use client';

import Link from 'next/link';
import { useSearchParams } from 'next/navigation';
import { useState } from 'react';
import { Button, ButtonLink, Card, Chip, Details, Fields, Figures, FindField, Note, PageHead, SearchBox, SelectField, Table, Tabs, TextArea, Tools, type Choice, type Tone } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { money } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { corrected, keyAfter } from '@binas/staff-web/correcting';
import { findOffices, useCalm, useForm, useFresh, useLoad, usePages, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form, fullDay, fullTime, NewestFirst, SentForApproval } from '@binas/staff-web/parts';
import { alertRules, alertState, caseState, choices, heldState, home, largeState, options, paymentName, rules, type RuleKind } from './words';

const decidesHeld = 'monitoring.payment.decide';

export function Cases() {
  const { sees, makes } = useRights();
  const alerts = sees('monitoring.alert.view');
  const tabs = [
    ...(alerts ? [{ name: 'Alerts', content: <Alerts /> }] : []),
    ...(sees('monitoring.case.view') ? [{ name: 'Cases', content: <List /> }] : []),
    ...(sees('monitoring.payment.view') ? [{ name: 'Payments that wait', content: <Held /> }] : []),
    ...(sees('monitoring.large.view') ? [{ name: 'Large cash', content: <Large /> }] : []),
  ];
  const [open, setOpen] = useState(() => (corrected(decidesHeld) ? Math.max(0, tabs.findIndex((t) => t.name === 'Payments that wait')) : 0));
  return (
    <>
      <PageHead title="Cases">{makes('monitoring.case.open') && <ButtonLink look="main" href={`${home}/new`}>New case</ButtonLink>}</PageHead>
      {alerts && <Numbers />}
      <Tabs label="Cases" open={open} onOpen={setOpen} items={tabs} />
      <p className="soft">Never tell a client, or anybody outside compliance, that an alert or a case exists.</p>
    </>
  );
}

function Numbers() {
  const { data: n, again } = useLoad('monitoring numbers', (signal) => core.GET('/monitoring/numbers', { signal }));
  useFresh(again);
  const late = (count: number) => (count ? `${count} late` : undefined);
  return (
    <Figures items={[
      { name: 'Alerts to decide', value: n ? String(n.alerts) : '…', note: n && (late(n.alerts_late) ?? `${n.alerts_mine} are yours`) },
      { name: 'Open cases', value: n ? String(n.cases) : '…', note: n && (late(n.cases_late) ?? `${n.cases_mine} are yours`) },
      { name: 'Payments that wait', value: n ? String(n.payments) : '…' },
      { name: 'Large cash to report', value: n ? String(n.large) : '…', note: n && late(n.large_late) },
    ]} />
  );
}

/** What all four lists share: a search, an office, and one client from the address. */
function useSearch(which: string) {
  const client = useSearchParams().get('client') ?? undefined;
  const [text, setText] = useState('');
  const [office, setOffice] = useState<Choice>();
  const query = { client, search: useCalm(text) || undefined, office: office?.id, limit: 25 };
  const pages = usePages(JSON.stringify([which, query]));
  const tools = (
    <>
      <SearchBox label="Number or client" value={text} onChange={setText} />
      <FindField hideLabel label="Office" placeholder="All offices" value={office} onChange={setOffice} find={findOffices} />
    </>
  );
  return { query: { ...query, cursor: pages.cursor }, pages, tools };
}
const State = ({ of: [name, tone] }: { of: [string, Tone] }) => <Chip tone={tone}>{name}</Chip>;
const Which = ({ value, onChange, of }: { value: string; onChange: (v: never) => void; of: Record<string, string> }) => <SelectField hideLabel label="Which" value={value} onChange={(e) => onChange(e.target.value as never)} options={Object.entries(of).map(([value, name]) => ({ value, name }))} />;
const toDo = 'Those to answer first on top';

function Alerts() {
  const [list, setList] = useState<'open' | 'mine' | 'decided'>('open');
  const [rule, setRule] = useState<RuleKind | ''>('');
  const { query, pages, tools } = useSearch(`${list}${rule}`);
  const got = useLoad(JSON.stringify(['alerts', list, rule, query]), (signal) => core.GET('/monitoring/alerts', { params: { query: { ...query, list, rule: rule || undefined } }, signal }));
  return (
    <>
      <Tools>{tools}<Which value={list} onChange={setList} of={{ open: 'Not decided', mine: 'Mine', decided: 'Decided' }} />
        <SelectField hideLabel label="Rule" value={rule} onChange={(e) => setRule(e.target.value as RuleKind | '')} options={[{ value: '', name: 'All rules' }, ...options(rules, alertRules)]} /></Tools>
      <Table label="Alerts" rows={got.data?.items} rowKey={(a) => a.id} problem={got.problem?.text} empty="No alert fits this search." columns={[
        { name: 'Number', cell: (a) => <Link href={`${home}/alerts/${a.id}`} className="num">{a.number}</Link> },
        { name: 'Client', cell: (a) => a.client.name }, { name: 'What the rule found', cell: (a) => rules[a.rule] }, { name: 'Moved', right: true, cell: (a) => money(a) },
        { name: 'Office', cell: (a) => a.office.name }, { name: 'Who decides', cell: (a) => a.owner?.name ?? 'Nobody yet' }, { name: 'Decide until', cell: (a) => fullDay(a.due_on) }, { name: 'State', cell: (a) => <State of={alertState(a)} /> },
      ]} />
      {got.data && <NewestFirst pages={pages} next={got.data.next} order={list === 'decided' ? undefined : toDo} />}
    </>
  );
}

function List() {
  const [list, setList] = useState<'open' | 'mine' | 'closed'>('open');
  const { query, pages, tools } = useSearch(list);
  const got = useLoad(JSON.stringify(['cases', list, query]), (signal) => core.GET('/monitoring/cases', { params: { query: { ...query, list } }, signal }));
  return (
    <>
      <Tools>{tools}<Which value={list} onChange={setList} of={{ open: 'Not over', mine: 'Mine', closed: 'Closed' }} /></Tools>
      <Table label="Cases" rows={got.data?.items} rowKey={(c) => c.id} problem={got.problem?.text} empty="No case fits this search." columns={[
        { name: 'Number', cell: (c) => <Link href={`${home}/${c.id}`} className="num">{c.number}</Link> },
        { name: 'Client', cell: (c) => c.client.name }, { name: 'Office', cell: (c) => c.office.name }, { name: 'Alerts', right: true, cell: (c) => c.alerts }, { name: 'Last decision', cell: (c) => c.choice && choices[c.choice] },
        { name: 'Who looks at it', cell: (c) => c.owner?.name ?? 'Nobody yet' }, { name: 'Until', cell: (c) => fullDay(c.due_on) }, { name: 'State', cell: (c) => <State of={caseState(c)} /> },
      ]} />
      {got.data && <NewestFirst pages={pages} next={got.data.next} order={list === 'closed' ? undefined : toDo} />}
    </>
  );
}

function Large() {
  const [list, setList] = useState<'open' | 'ready' | 'sent'>('open');
  const { query, pages, tools } = useSearch(list);
  const got = useLoad(JSON.stringify(['large', list, query]), (signal) => core.GET('/monitoring/large-cash', { params: { query: { ...query, list } }, signal }));
  return (
    <>
      <p className="soft">Cash of one client on one day, over all branches, from the amount on. Cash in and cash out count each by itself. The amount stands under Rules.</p>
      <Tools>{tools}<Which value={list} onChange={setList} of={{ open: 'Facts are missing', ready: 'To send', sent: 'Sent' }} /></Tools>
      <Table label="Large cash" rows={got.data?.items} rowKey={(l) => l.id} problem={got.problem?.text} empty="No day fits this search." columns={[
        { name: 'Client', cell: (l) => <Link href={`${home}/large-cash/${l.id}`}>{l.client.name}</Link> }, { name: 'Day', cell: (l) => fullDay(l.day) },
        { name: 'Cash in', right: true, cell: (l) => money({ amount: l.cash_in, currency: l.currency }) }, { name: 'Cash out', right: true, cell: (l) => money({ amount: l.cash_out, currency: l.currency }) },
        { name: 'Office', cell: (l) => l.office.name }, { name: 'Send until', cell: (l) => fullDay(l.due_on) }, { name: 'State', cell: (l) => <State of={largeState(l)} /> },
      ]} />
      {got.data && <NewestFirst pages={pages} next={got.data.next} order={list === 'sent' ? undefined : toDo} />}
    </>
  );
}

function Held() {
  const { makes } = useRights();
  const [list, setList] = useState<'waiting' | 'decided'>('waiting');
  const { query, pages, tools } = useSearch(list);
  const got = useLoad(JSON.stringify(['held', list, query]), (signal) => core.GET('/monitoring/payments', { params: { query: { ...query, list } }, signal }));
  useFresh(got.again);
  const [chosen, setChosen] = useState(() => keyAfter(corrected(decidesHeld)?.address, 'payments'));
  const one = got.data?.items.find((p) => p.id === chosen);
  return (
    <>
      <p className="soft">A rule stopped these before any money left. Without an answer in 4 hours a payment is refused. The teller does not see why it waits.</p>
      <Tools>{tools}<Which value={list} onChange={(v) => { setList(v); setChosen(undefined); }} of={{ waiting: 'Waiting', decided: 'Answered' }} /></Tools>
      <Table label="Payments that wait" rows={got.data?.items} rowKey={(p) => p.id} problem={got.problem?.text} empty="No payment waits." columns={[
        { name: 'Client', cell: (p) => <Link href={`/back-office/clients/${p.client.id}`}>{p.client.name}</Link> }, { name: 'Payment', cell: (p) => paymentName(p.kind) }, { name: 'To', cell: (p) => p.to?.name },
        { name: 'Amount', right: true, cell: (p) => money(p) }, { name: 'Why', cell: (p) => rules[p.rule] }, { name: 'Office', cell: (p) => p.office.name },
        { name: list === 'waiting' ? 'Answer until' : 'Stopped', cell: (p) => fullTime(list === 'waiting' ? p.until : p.held_at) }, { name: 'State', cell: (p) => <State of={heldState(p)} /> },
        list === 'waiting'
          ? { name: '', cell: (p) => makes(decidesHeld) && !p.waits && <Button aria-label={`Answer ${p.client.name}`} onClick={() => setChosen(p.id)}>Answer</Button> }
          : { name: 'Reason', cell: (p) => p.reason },
      ]} />
      {got.data && <NewestFirst pages={pages} next={got.data.next} order={list === 'decided' ? undefined : 'The oldest first'} />}
      {one && list === 'waiting' && <Answer key={one.id} of={one} done={() => { setChosen(undefined); got.again(); }} close={() => setChosen(undefined)} />}
    </>
  );
}

function Answer({ of: p, done, close }: { of: Schemas['HeldPayment']; done: () => void; close: () => void }) {
  const { f, set } = useForm({ let_go: undefined as boolean | undefined, reason: '' }, decidesHeld);
  const saving = useSaving(decidesHeld);
  if (p.waits) return <Card title={p.client.name}><Note tone="wait"><SentForApproval of={p.waits} /></Note></Card>;
  return (
    <Form title={`${p.client.name}, ${money(p)}`} right={decidesHeld} saving={saving} fields={['let_go', 'reason']} onCancel={close} onSave={async () => {
      if (f.let_go === undefined) return saving.miss('let_go');
      const body = { version: p.version, let_go: f.let_go, reason: f.reason.trim() };
      if (await saving.save({ id: p.id, ...body }, (header) => core.POST('/monitoring/payments/{id}/decision', { params: { path: { id: p.id }, header }, body }))) done();
    }}>
      <Details items={[['Payment', paymentName(p.kind)], ...(p.account ? [['Account', p.account] as [string, string]] : []), ['Asked by', p.asked_by ?? 'A payment order at night'], ['Stopped', fullTime(p.held_at)]]} />
      <Fields><SelectField label="Answer" required value={f.let_go === undefined ? '' : String(f.let_go)} onChange={(e) => set('let_go', e.target.value === '' ? undefined : e.target.value === 'true')} options={[{ value: '', name: 'Choose' }, { value: 'true', name: 'Let it go' }, { value: 'false', name: 'Refuse it' }]} problem={saving.at('let_go')} /></Fields>
      <TextArea label="Why" required maxLength={500} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={saving.at('reason')} hint="Only compliance reads this" />
      <p className="soft">Letting it go pays nothing. The teller does the same payment again today with the client.</p>
    </Form>
  );
}
