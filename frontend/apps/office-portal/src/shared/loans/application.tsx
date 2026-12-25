'use client';

import Link from 'next/link';
import { useState } from 'react';
import { ButtonLink, Card, Chip, Details, Fields, Figures, FindField, Note, PageHead, SelectField, Table, Tabs, TextArea, TextField, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount, money, typed } from '@binas/staff-web/amounts';
import { FileList } from '@binas/staff-web/clients/files';
import { placeOfClient, staffOf } from '@binas/staff-web/clients/find';
import { core } from '@binas/staff-web/core';
import { corrected, correctedHere } from '@binas/staff-web/correcting';
import { findStaff, useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form, fullDay, Loaded, SentForApproval } from '@binas/staff-web/parts';
import { Actions, type Action } from '../clients/actions';
import { home, homeLink } from './edit';
import { Checks, Debt, Loans, Schedule } from '@binas/staff-web/loans/parts';
import { answers, days, early, isOpen, loanStates, placeOfLoan, some, stages } from '@binas/staff-web/loans/words';

type Full = Schemas['LoanApplicationFull'];
type Known = { a: Full; done: () => void };

export function ApplicationPage({ id }: { id: string }) {
  const one = useLoad(id, (signal) => core.GET('/loan-applications/{id}', { params: { path: { id } }, signal }));
  return <Loaded from={one}>{(a) => <One key={a.version} a={a} done={one.again} />}</Loaded>;
}

function One({ a, done }: Known) {
  const { makes, sees } = useRights();
  const { application: h } = a;
  const decided = h.stage === 'offer' || h.stage === 'ready';
  const actions = ([
    ...(h.stage === 'checks' ? [
      ...(a.committee ? [] : [['loans.decision.approve', 'Ask for the decision', <Decide key="one" a={a} done={done} />]]),
      ['loans.committee.approve', 'Ask the credit committee', <Decide key="all" a={a} done={done} committee />],
    ] : []),
    ...(isOpen(h.stage) ? [
      ['loans.stage.change', decided ? 'Take back the yes or give it to somebody' : 'Stage and who works on it', <Move key="move" a={a} done={done} />],
      ['loans.application.end', 'Reject or withdraw', <End key="end" a={a} done={done} />],
    ] : []),
  ] as Action[]).filter(([right]) => makes(right));
  const facts = (client: string) => `${home}/${h.id}/facts/${client}`;
  const approved = a.members.some((m) => m.approved);
  const tabs = [
    { name: 'Overview', content: <Overview a={a} facts={approved ? facts : undefined} /> },
    { name: 'Payments', content: <Payments a={a} /> },
    { name: 'Guarantors and security', content: <Behind a={a} /> },
    { name: 'Papers', content: a.files.length ? <Card title="Papers"><FileList from={{ application: h.id }} files={a.files} /></Card> : <Note>There are no papers yet.</Note> },
    { name: 'History', content: <Steps a={a} /> },
    ...(actions.length ? [{ name: 'Actions', content: <Actions items={actions} /> }] : []),
  ];
  const [open, setOpen] = useState(() => (correctedHere() ? tabs.length - 1 : 0));
  return (
    <>
      <PageHead title={h.client.name} crumb={<>{homeLink} / <span className="num">{h.number}</span></>}>
        <Chip tone={stages[h.stage][1]}>{stages[h.stage][0]}</Chip>
        {h.stage === 'ready' && makes('loans.payout.make') && <ButtonLink look="main" href={`${home}/${h.id}/payout`}>Pay out</ButtonLink>}
        {h.stage === 'paid' && sees('loans.account.view') && <ButtonLink href={`${home}/${h.id}/payout`}>The loans</ButtonLink>}
        {a.may_change && makes('loans.application.save') && <ButtonLink href={`${home}/${h.id}/edit`}>Change</ButtonLink>}
      </PageHead>
      <Figures items={[
        { name: approved ? 'Approved' : 'Asked for', value: amount(h.amount), note: h.members > 1 ? `${h.currency}, ${h.members} loans` : h.currency },
        { name: 'In this stage', value: days(h.days), note: h.days ? `Since ${fullDay(h.stage_since)}` : undefined },
        { name: 'Works on it', value: h.owner.name, note: h.owner.id === h.officer.id ? undefined : `Loan officer: ${h.officer.name}` },
        ...(a.offer_until && isOpen(h.stage) ? [{ name: 'Client can accept until', value: fullDay(a.offer_until) }] : []),
      ]} />
      {h.waits && <Note tone="wait"><SentForApproval of={h.waits} /></Note>}
      {a.reason && <Note tone="wait">{stages[h.stage][0]}: {a.reason}</Note>}
      {a.condition && <Note tone="wait">Condition: {a.condition}</Note>}
      {a.problem && <Note tone="bad">The payments cannot be worked out now: {a.problem}. Change the application.</Note>}
      <Tabs label="Application" open={Math.min(open, tabs.length - 1)} onOpen={setOpen} items={tabs} />
    </>
  );
}

function Overview({ a, facts }: { a: Full; facts?: (client: string) => string }) {
  const { application: h, details: d } = a;
  const alone = a.members.length === 1 ? a.members[0] : undefined;
  return (
    <>
      {a.checks.length > 0 && <Checks of={a.checks} />}
      <Loans of={a.members} currency={h.currency} more={facts && ((m) => (
        <>{m.answer ? <Chip tone={m.answer === 'yes' ? 'good' : 'bad'}>{m.answer === 'yes' ? 'Accepted' : 'Said no'}</Chip> : <Chip tone="wait">Not yet</Chip>} <Link href={facts(m.client.id)}>Facts sheet</Link></>
      ))} />
      {a.replaces && <Table label="Older loans that this one pays back" rows={a.replaces} rowKey={(r) => r.id} columns={[
        { name: 'Loan', cell: (r) => <Link className="num" href={placeOfLoan(r.id)}>{r.number}</Link> }, { name: 'Client', cell: (r) => r.client.name }, { name: 'Late', cell: (r) => (r.late_days ? some(r.late_days, 'day') : '') },
        { name: 'Ends today with', right: true, cell: (r) => (r.status === 'active' ? r.problem ?? amount(r.amount) : loanStates[r.status][0]) },
      ]} />}
      {a.members.some((m) => m.bureau_agreed_on) && <Table label="Credit bureau" rows={a.members.filter((m) => m.bureau_agreed_on)} rowKey={(m) => m.client.id} columns={[
        { name: 'Client', cell: (m) => m.client.name }, { name: 'The client allowed it on', cell: (m) => fullDay(m.bureau_agreed_on!) },
        { name: 'Answered on', cell: (m) => (m.bureau_asked_on ? fullDay(m.bureau_asked_on) : 'Not yet') }, { name: 'Answer', cell: (m) => m.bureau_says ?? '' },
      ]} />}
      {alone?.debt && <Card title="Income and debt, each month"><Debt of={alone.debt} /></Card>}
      <Card title="About"><Details items={[
        ['Client', <Link key="client" href={placeOfClient({ kind: h.kind, id: h.client.id })}>{h.client.name}</Link>], ['Product', h.product.name], ['Office', h.office.name], ['Loan officer', h.officer.name], ['Asked on', fullDay(h.asked_on)], ['Paid out on', fullDay(d.payout_on)],
        ['Business sector', d.sector ?? 'Not given'], ...(d.employer ? [['Employer', d.employer] as [string, string]] : []), ...(d.note ? [['Note', d.note] as [string, string]] : []),
        ...(a.approved_on ? [['Approved on', `${fullDay(a.approved_on)}${a.committee ? ', by the credit committee' : ''}`] as [string, string]] : []),
      ]} /></Card>
    </>
  );
}

function Payments({ a }: { a: Full }) {
  const [who, setWho] = useState(a.members[0]!.client.id);
  const m = a.members.find((x) => x.client.id === who)!;
  if (!m.terms.installments.length) return <Note>There are no payments to show.</Note>;
  return (
    <>
      {a.members.length > 1 && <Fields><SelectField label="Member" value={who} onChange={(e) => setWho(e.target.value)} options={a.members.map((x) => ({ value: x.client.id, name: x.client.name }))} /></Fields>}
      <Figures items={[{ name: 'The client gets', value: amount(m.terms.payout), note: m.terms.currency }, { name: 'Interest', value: amount(m.terms.interest) }, { name: 'Total cost', value: amount(m.terms.cost), note: 'Interest, fees and taxes' }, { name: 'True cost % a year', value: `${m.terms.true_rate}%` }]} />
      <Schedule of={m.terms} />
      {a.may_change && <Note>These are the terms of today. They stay as they are from the approval on.</Note>}
    </>
  );
}

function Behind({ a }: { a: Full }) {
  return (
    <>
      <Table label="Guarantors" rows={a.guarantors} rowKey={(g) => g.client.id} empty="There are no guarantors." columns={[
        { name: 'Guarantor', cell: (g) => <Link href={placeOfClient({ kind: 'person', id: g.client.id })}>{g.client.name}</Link> }, { name: 'Number', cell: (g) => <span className="num">{g.number}</span> },
        { name: 'Relationship', cell: (g) => g.relationship }, { name: 'Guarantees', right: true, cell: (g) => amount(g.amount) }, { name: 'Answer', cell: (g) => <Chip tone={answers[g.answer][1]}>{answers[g.answer][0]}</Chip> },
      ]} />
      <Table label="Security" rows={a.security} rowKey={(s) => s.item_id} empty="There is no security." columns={[
        { name: 'Thing', cell: (s) => s.name }, { name: 'Owner', cell: (s) => <Link href={placeOfClient({ kind: 'person', id: s.owner.id })}>{s.owner.name}</Link> }, { name: 'Worth', right: true, cell: (s) => s.value && amount(s.value) },
        { name: 'Can be lent', right: true, cell: (s) => s.lending && amount(s.lending) }, { name: 'For other loans', right: true, cell: (s) => amount(s.other_loans) }, { name: 'For this loan', right: true, cell: (s) => <strong>{amount(s.amount)}</strong> },
        { name: 'Insured until', cell: (s) => s.insured_until && fullDay(s.insured_until) },
      ]} />
    </>
  );
}

const Steps = ({ a }: { a: Full }) => (
  <Table label="Stages" rows={a.steps.map((s, n) => ({ ...s, key: String(n) }))} rowKey={(s) => s.key} columns={[
    { name: 'Stage', cell: (s) => <Chip tone={stages[s.stage][1]}>{stages[s.stage][0]}</Chip> }, { name: 'On', cell: (s) => fullDay(s.on) }, { name: 'Who works on it', cell: (s) => s.owner.name }, { name: 'Sent by', cell: (s) => s.by }, { name: 'Why', cell: (s) => s.reason },
  ]} />
);

function Decide({ a, done, committee }: Known & { committee?: boolean }) {
  const id = a.application.id;
  const right = committee ? 'loans.committee.approve' : 'loans.decision.approve';
  const { f, set } = useForm({ amounts: a.members.map((m) => ({ client_id: m.client.id, amount: m.asked })), payout_on: a.details.payout_on, first_on: a.details.first_on ?? '', condition: '' }, right);
  const saving = useSaving();
  const stops = a.checks.some((c) => c.result === 'stops');
  const name = (client: string) => a.members.find((m) => m.client.id === client)?.client.name ?? '';
  return (
    <Form title={committee ? 'Ask the credit committee' : 'Ask for the decision'} right={right} saving={saving} wrong={stops} fields={['amounts.', 'payout_on', 'first_on', 'condition']} onSave={async () => {
      const body = { version: a.version, amounts: f.amounts.map((x) => ({ ...x, amount: typed(x.amount) })), payout_on: f.payout_on, first_on: f.first_on || undefined, condition: f.condition.trim() || undefined };
      const params = (header: { 'Request-Number': string }) => ({ params: { path: { id }, header }, body });
      if (await saving.save({ id, committee, ...body }, (header) => (committee ? core.POST('/loan-applications/{id}/committee', params(header)) : core.POST('/loan-applications/{id}/approve', params(header))))) done();
    }}>
      <Note>{committee ? 'At least two persons of the credit committee must say yes.' : 'Who checks this says yes or no to the loan.'} All checks run again at that moment, and from then on the terms stay.</Note>
      {stops && <Note tone="bad">Something is still in the way. Look at the checks on the overview.</Note>}
      <Fields>
        {f.amounts.map((x, n) => <TextField key={x.client_id} label={`Amount for ${name(x.client_id)}`} required inputMode="decimal" autoComplete="off" value={x.amount} onChange={(e) => set('amounts', f.amounts.map((o, i) => (i === n ? { ...o, amount: e.target.value } : o)))} problem={saving.at(`amounts.${n}.amount`)} hint={`Asked for ${money({ currency: a.application.currency, amount: a.members[n]?.asked ?? '' })}`} />)}
        <TextField label="Paid out on" type="date" required value={f.payout_on} onChange={(e) => set('payout_on', e.target.value)} problem={saving.at('payout_on')} />
        <TextField label="First payment" type="date" value={f.first_on} onChange={(e) => set('first_on', e.target.value)} problem={saving.at('first_on')} hint="Empty: one period later" />
      </Fields>
      <TextArea label="Condition" maxLength={500} value={f.condition} onChange={(e) => set('condition', e.target.value)} problem={saving.at('condition')} hint="What the client must do before the money is paid out" />
    </Form>
  );
}

/** When it was sent back, the person who was chosen is read by the key. */
function Move(known: Known) {
  const owner = corrected('loans.stage.change')?.content.owner_id as string | undefined;
  const start = useLoad(`owner ${owner}`, async () => ({ data: { owner: await staffOf(owner) } }));
  return <Loaded from={start}>{(s) => <MoveForm {...known} owner={s.owner ?? known.a.application.owner} />}</Loaded>;
}

function MoveForm({ a, done, owner: first }: Known & { owner: Choice }) {
  const right = 'loans.stage.change';
  const { id, stage } = a.application;
  const back = !a.may_change;
  const { f, set } = useForm({ stage: (back ? 'checks' : stage) as (typeof early)[number], reason: '' }, right);
  const [owner, setOwner] = useState<Choice | undefined>(first);
  const saving = useSaving();
  return (
    <Form title={back ? 'Take back the yes' : 'Stage and who works on it'} right={right} saving={saving} fields={['stage', 'owner_id', 'reason']} onSave={async () => {
      const body = { version: a.version, stage: f.stage, owner_id: owner?.id ?? '', reason: f.reason.trim() || undefined };
      if (await saving.save({ id, ...body }, (header) => core.POST('/loan-applications/{id}/stage', { params: { path: { id }, header }, body }))) done();
    }}>
      {back && <Note tone="wait">The approved amounts and the answers of the client are over. The loan needs a new decision.</Note>}
      <Fields>
        <SelectField label="Stage" required value={f.stage} onChange={(e) => set('stage', e.target.value as 'checks')} problem={saving.at('stage')} options={early.map((value) => ({ value, name: stages[value][0] }))} />
        <FindField label="Who works on it" required value={owner} onChange={setOwner} find={findStaff} problem={saving.at('owner_id')} />
        <TextField label="Reason" required={back} maxLength={300} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={saving.at('reason')} />
      </Fields>
    </Form>
  );
}

function End({ a, done }: Known) {
  const right = 'loans.application.end';
  const { id } = a.application;
  const { f, set } = useForm({ how: 'rejected' as 'rejected' | 'withdrawn', reason: '' }, right);
  const saving = useSaving();
  return (
    <Form title="Reject or withdraw" right={right} saving={saving} fields={['reason']} onSave={async () => {
      const body = { version: a.version, ...f };
      if (await saving.save({ id, ...body }, (header) => core.POST('/loan-applications/{id}/end', { params: { path: { id }, header }, body }))) done();
    }}>
      <Note>The application stays readable, and nobody can go on with it.</Note>
      <Fields>
        <SelectField label="Who does not want it" value={f.how} onChange={(e) => set('how', e.target.value as 'rejected')} options={[{ value: 'rejected', name: 'The institution rejects it' }, { value: 'withdrawn', name: 'The client withdraws it' }]} />
        <TextField label="Reason" required maxLength={300} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={saving.at('reason')} />
      </Fields>
    </Form>
  );
}
