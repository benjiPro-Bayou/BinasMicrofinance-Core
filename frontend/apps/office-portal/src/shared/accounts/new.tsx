'use client';

import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useState } from 'react';
import { Card, Details, Fields, FindField, Note, PageHead, SelectField, Table, TextField, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount, isNothing, typed } from '@binas/staff-web/amounts';
import { ends, every, homeOf, kinds, rateFor, signings, sum, time, units, type Kind } from '@binas/staff-web/accounts/words';
import { clientsOf, findClients, staffOf } from '@binas/staff-web/clients/find';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { findStaff, useLoad, useSaving } from '@binas/staff-web/data';
import { newId } from '@binas/staff-web/new-id';
import { Form, Loaded } from '@binas/staff-web/parts';
import { PeopleFields, type Group, type Person } from './people';

const right = 'accounts.account.open';
type Input = Schemas['AccountOpening'];
type Product = Schemas['AccountChoice'];
type Start = { kind: Kind; client?: Choice; staff?: Choice; people: Person[]; sent?: Input };

async function begin(kind: Kind, client?: string): Promise<Start> {
  const sent = corrected(right)?.content as Input | undefined;
  if (!sent) return { kind, client: client ? (await clientsOf([client]))[0] : undefined, people: [] };
  const [owner, staff, people, forms] = await Promise.all([
    clientsOf([sent.client_id]), staffOf(sent.staff_id), clientsOf(sent.people.map((p) => p.client_id)),
    // The request names only the product, and the product tells the kind.
    Promise.all(Object.keys(kinds).map(async (k) => ({ kind: k as Kind, form: (await core.GET('/account-form', { params: { query: { client: sent.client_id, kind: k as Kind } } })).data }))),
  ]);
  return {
    kind: forms.find((f) => f.form?.items.some((p) => p.id === sent.product_id))?.kind ?? kind, client: owner[0], staff, sent,
    people: people.map((p) => ({ ...p, role: sent.people.find((x) => x.client_id === p.id)!.role })),
  };
}

export function NewAccount({ kind, client }: { kind: Kind; client?: string }) {
  const start = useLoad('start', async () => ({ data: await begin(kind, client) }));
  const now = start.data?.kind ?? kind;
  return (
    <>
      <PageHead title={`New ${kinds[now][0].toLowerCase()}`} crumb={<Link href={homeOf(now)}>{kinds[now][1]}</Link>} />
      <Loaded from={start}>{(s) => <Choose start={s} />}</Loaded>
    </>
  );
}

/** First the client, because the client decides which products there are. */
function Choose({ start }: { start: Start }) {
  const { kind, sent } = start;
  const [client, setClient] = useState(start.client);
  const [product, setProduct] = useState(sent?.product_id ?? '');
  const form = useLoad(`${client?.id} ${kind}`, async (signal) => (client ? core.GET('/account-form', { params: { query: { client: client.id, kind } }, signal }) : { data: undefined }));
  const items = form.data?.items;
  const chosen = items?.find((p) => p.id === product);
  return (
    <>
      <Card title="Client and product">
        <Fields>
          <FindField label={kind === 'savings' ? 'Client, company or group' : 'Client'} required value={client} onChange={(c) => { setClient(c); setProduct(''); }} find={findAnybody} placeholder="Name, number or phone" />
          {items && items.length > 0 && <SelectField label="Product" required value={product} onChange={(e) => setProduct(e.target.value)} options={[{ value: '', name: 'Choose' }, ...items.map((p) => ({ value: p.id, name: p.why_not.length ? `${p.name} (not possible now)` : p.name }))]} />}
        </Fields>
        {form.problem && <Note tone="bad">{form.problem.text}</Note>}
        {items?.length === 0 && <Note>There is no active product of this kind. The administration adds one.</Note>}
        {chosen && <About p={chosen} />}
        {chosen && chosen.why_not.length > 0 && <Note tone="bad">This client cannot have it now: {chosen.why_not.join('; ')}.</Note>}
      </Card>
      {client && chosen && chosen.why_not.length === 0 && <Fill key={`${client.id} ${chosen.id}`} kind={kind} client={client} p={chosen} start={product === sent?.product_id && client.id === sent.client_id ? start : { ...start, sent: undefined, people: [] }} />}
    </>
  );
}

const findAnybody = async (text: string, signal: AbortSignal): Promise<Choice[]> => {
  const [clients, groups] = await Promise.all([findClients()(text, signal), core.GET('/groups', { params: { query: { kind: 'group', search: text, limit: 4 } }, signal })]);
  return [...clients, ...(text ? groups.data?.items ?? [] : []).map((g) => ({ id: g.id, name: g.name, note: `Group ${g.number}, ${g.office.name}` }))];
};

const About = ({ p }: { p: Product }) => (
  <Details items={[
    ...(p.description ? [['About', p.description] as [string, string]] : []),
    ...(p.deposit ? [] : [['Interest', `${p.rate}% a year`], ['First deposit, at the least', sum(p.currency, p.opening_least)], ['Always stays in the account', sum(p.currency, p.balance_least)]] as [string, string][]),
    ...(p.owners_most > 1 ? [['Owners', `${p.owners_least} to ${p.owners_most}, ${signings[p.signing].toLowerCase()} sign`] as [string, string]] : []),
    ...(p.deposit?.every ? [['Deposits', every(p.deposit.every, p.deposit.every_unit ?? 'months')] as [string, string]] : []),
  ]} />
);

function Chart({ p }: { p: Product }) {
  const d = p.deposit!;
  return (
    <Table label="Interest for this client" rows={d.chart.map((r, n) => ({ ...r, key: String(n) }))} rowKey={(r) => r.key} columns={[
      { name: 'Time', cell: (r) => (r.term_to ? `${r.term_from} to ${time(r.term_to, d.unit)}` : `From ${time(r.term_from, d.unit)}`) },
      { name: 'Amount', cell: (r) => (r.amount_to ? `${amount(r.amount_from)} to ${amount(r.amount_to)}` : `From ${amount(r.amount_from)}`) },
      { name: 'Interest a year', right: true, cell: (r) => `${r.rate}%` },
    ]} />
  );
}

function Fill({ kind, client, p, start: { sent, staff: first, people } }: { kind: Kind; client: Choice; p: Product; start: Start }) {
  const router = useRouter();
  const d = p.deposit;
  const [id] = useState(newId);
  const [staff, setStaff] = useState(first);
  const [group, setGroup] = useState<Group>({ people, signing: sent?.signing ?? p.signing, all_above: sent?.all_above ?? p.all_above ?? '' });
  const [f, setF] = useState(() => ({
    amount: sent?.deposit?.amount ?? d?.usual ?? '', term: String(sent?.deposit?.term ?? d?.term_least ?? ''), on_end: sent?.deposit?.on_end ?? d?.on_end ?? 'pay_out', to: sent?.deposit?.to_id ?? '', interest_to: sent?.deposit?.interest_to ?? '',
    child: sent?.child?.name ?? '', born: sent?.child?.born_on ?? '', gender: sent?.child?.gender ?? '', goal: sent?.goal?.name ?? '', goal_amount: sent?.goal?.amount ?? '', goal_until: sent?.goal?.until ?? '', overdraft: sent?.overdraft ?? '',
  }));
  const set = (more: Partial<typeof f>) => setF((now) => ({ ...now, ...more }));
  const saving = useSaving();
  const { at, within } = saving;
  const own = useLoad(`own ${client.id}`, async (signal) => (d ? core.GET('/accounts', { params: { query: { client: client.id, kind: 'savings', limit: 50 } }, signal }) : { data: undefined }));
  const targets = [{ value: '', name: 'None' }, ...(own.data?.items ?? []).filter((a) => a.client.id === client.id && a.currency === p.currency && (a.status === 'active' || a.status === 'pending')).map((a) => ({ value: a.id, name: `${a.number}, ${a.product.name}` }))];
  const rate = d && rateFor(d.chart, Number(f.term), f.amount);
  const part = kind === 'recurring_deposit';
  const send = async () => {
    const body: Input = {
      client_id: client.id, product_id: p.id, staff_id: staff?.id, people: group.people.map((x) => ({ client_id: x.id, role: x.role })),
      ...(group.people.length ? { signing: group.signing, all_above: group.signing === 'all' ? undefined : typed(group.all_above) || undefined } : {}),
      child: p.child ? { name: f.child, born_on: f.born, gender: f.gender.trim() || undefined } : undefined,
      goal: p.goal ? { name: f.goal, amount: typed(f.goal_amount), until: f.goal_until || undefined } : undefined,
      overdraft: typed(f.overdraft) || undefined,
      deposit: d ? { amount: typed(f.amount), term: Number(f.term) || 0, on_end: f.on_end, to_id: f.to || undefined, interest_to: f.interest_to || undefined } : undefined,
    };
    if (await saving.save({ id, ...body }, (header) => core.PUT('/accounts/{id}/opening', { params: { path: { id }, header }, body }))) router.push(`${homeOf(kind)}/${id}`);
  };
  return (
    <Form title="Terms" right={right} saving={saving} onCancel={() => router.push(homeOf(kind))} onSave={() => void send()}
      fields={['deposit.amount', 'deposit.term', 'deposit.on_end', 'deposit.to_id', 'deposit.interest_to', 'people', 'people.', 'signing', 'all_above', 'child.name', 'child.born_on', 'child.gender', 'goal.name', 'goal.amount', 'goal.until', 'overdraft', 'staff_id']}>
      {d && (
        <>
          <Fields>
            <TextField label={part ? 'Each deposit' : 'Deposit'} required inputMode="decimal" autoComplete="off" value={f.amount} onChange={(e) => set({ amount: e.target.value })} problem={at('deposit.amount')}
              hint={d.least || d.most ? `${d.least ? `At the least ${amount(d.least)}` : ''}${d.least && d.most ? ', ' : ''}${d.most ? `at the most ${amount(d.most)}` : ''}` : p.currency} />
            <TextField label={`${units[d.unit]}`} required type="number" min={d.term_least} max={d.term_most} step={d.term_step ?? 1} value={f.term} onChange={(e) => set({ term: e.target.value })} problem={at('deposit.term')}
              hint={`${d.term_least} to ${d.term_most}${d.term_step && d.term_step > 1 ? `, in steps of ${d.term_step}` : ''}`} />
            {!part && <SelectField label="At the end" value={f.on_end} onChange={(e) => set({ on_end: e.target.value as typeof f.on_end })} problem={at('deposit.on_end')} options={Object.entries(ends).map(([value, name]) => ({ value, name }))} />}
            {f.on_end !== 'renew_all' && <SelectField label={f.on_end === 'pay_out' ? 'The money goes to' : 'The interest goes to, at the end'} value={f.to} onChange={(e) => set({ to: e.target.value })} problem={at('deposit.to_id')} options={targets} hint="Without one, the money waits here for the client" />}
            <SelectField label="Interest before the end goes to" value={f.interest_to} onChange={(e) => set({ interest_to: e.target.value })} problem={at('deposit.interest_to')} options={targets} hint="None: it stays in the deposit" />
          </Fields>
          <Note tone={rate ? 'good' : 'wait'}>{rate ? `Interest: ${rate}% a year.` : 'The chart has no interest for this time and amount.'}</Note>
          <Chart p={p} />
        </>
      )}
      {p.child && (
        <>
          <h3>Child</h3>
          <Fields>
            <TextField label="Name of the child" required maxLength={120} value={f.child} onChange={(e) => set({ child: e.target.value })} problem={at('child.name')} hint="The client is the parent or guardian" />
            <TextField label="Born on" required type="date" value={f.born} onChange={(e) => set({ born: e.target.value })} problem={at('child.born_on')} />
            <TextField label="Gender" maxLength={40} value={f.gender} onChange={(e) => set({ gender: e.target.value })} problem={at('child.gender')} />
          </Fields>
        </>
      )}
      {p.goal && (
        <>
          <h3>What the client saves for</h3>
          <Fields>
            <TextField label="Goal" required maxLength={60} value={f.goal} onChange={(e) => set({ goal: e.target.value })} problem={at('goal.name')} hint="For example: school fees" />
            <TextField label="Amount of the goal" required inputMode="decimal" autoComplete="off" value={f.goal_amount} onChange={(e) => set({ goal_amount: e.target.value })} problem={at('goal.amount')} />
            <TextField label="Until" type="date" value={f.goal_until} onChange={(e) => set({ goal_until: e.target.value })} problem={at('goal.until')} />
          </Fields>
        </>
      )}
      <PeopleFields value={group} onChange={setGroup} owners={p.owners_most} signers={p.signers} within={within('people')} at={at} />
      <h3>More</h3>
      <Fields>
        {!isNothing(p.overdraft_most) && <TextField label="May go below zero, up to" inputMode="decimal" autoComplete="off" value={f.overdraft} onChange={(e) => set({ overdraft: e.target.value })} problem={at('overdraft')} hint={`At the most ${sum(p.currency, p.overdraft_most)}. Empty: never`} />}
        <FindField label="Looked after by" value={staff} onChange={setStaff} find={findStaff} problem={at('staff_id')} hint="Empty: who looks after the client" />
      </Fields>
      <Note>The account gets its number when a second person approves. It becomes active with the first deposit.</Note>
    </Form>
  );
}
