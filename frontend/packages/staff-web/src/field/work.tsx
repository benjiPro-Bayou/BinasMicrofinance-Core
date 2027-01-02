'use client';

import { useState } from 'react';
import { Button, Chip, Fields, FindField, Note, PageHead, SelectField, Table, Tabs, TextField, Tools, type Choice, type Tone } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { money, typed } from '../amounts';
import { clientsOf, findClients } from '../clients/find';
import { core } from '../core';
import { corrected } from '../correcting';
import { useForm, useFresh, useLoad, usePages, useSaving, useToday } from '../data';
import { useRights } from '../me';
import { Form, fullDay, fullTime, NewestFirst } from '../parts';

type Entry = Schemas['FieldCollection'];
const right = 'field.cash.correct';
const states: Record<Schemas['FieldCollectionState'], [string, Tone]> = {
  held: ['With the officer', 'wait'], handed: ['On a sheet for the teller', 'wait'], booked: ['Booked', 'good'], cancelled: ['Taken away', 'off'],
};
const visitStates: Record<Schemas['FieldVisitState'], [string, Tone]> = { planned: ['Planned', 'wait'], done: ['Done', 'good'], missed: ['Nobody was there', 'bad'] };
const choices = <T extends string>(of: Record<T, [string, Tone]>, all: string) => [{ value: '', name: all }, ...(Object.entries(of) as [T, [string, Tone]][]).map(([value, [name]]) => ({ value, name }))];

/** What loan officers do outside: the cash that they carry, what they took, and their visits. */
export function FieldWork() {
  const { sees } = useRights();
  const [who, setWho] = useState<Choice>();
  const [open, setOpen] = useState(() => (corrected(right) ? 1 : 0));
  const tabs = [
    ...(sees('field.cash.view') ? [{ name: 'Cash of officers', content: <Cash show={(c) => { setWho(c); setOpen(1); }} /> }, { name: 'What they took', content: <Entries who={who} everybody={() => setWho(undefined)} /> }] : []),
    ...(sees('field.visit.view') ? [{ name: 'Visits', content: <Visits /> }] : []),
  ];
  return (
    <>
      <PageHead title="Field work" crumb="Loan officers" />
      <Tabs label="Field work" open={open} onOpen={setOpen} items={tabs} />
    </>
  );
}

function Cash({ show }: { show: (who: Choice) => void }) {
  const list = useLoad('field cash', (signal) => core.GET('/field-cash', { signal }));
  useFresh(list.again);
  return (
    <>
      <Table label="Cash of officers" rows={list.data?.items} rowKey={(c) => c.user.id + c.currency} problem={list.problem?.text} empty="No officer carries cash of clients now." columns={[
        { name: 'Loan officer', cell: (c) => <strong>{c.user.name}</strong> },
        { name: 'Took from clients', right: true, cell: (c) => money({ currency: c.currency, amount: c.collected }) },
        { name: 'Paid to clients', right: true, cell: (c) => money({ currency: c.currency, amount: c.paid_out }) },
        { name: 'Carries now', right: true, cell: (c) => <><strong>{money({ currency: c.currency, amount: c.holds })}</strong>{c.over && <><br /><Chip tone="bad">More than allowed</Chip></>}</> },
        { name: 'On a sheet', right: true, cell: (c) => money({ currency: c.currency, amount: c.handed }) },
        { name: 'Since', cell: (c) => c.since && fullTime(c.since) },
        { name: '', cell: (c) => <Button aria-label={`What ${c.user.name} took`} onClick={() => show(c.user)}>{c.problems > 0 ? `${c.problems} to correct` : 'Show'}</Button> },
      ]} />
      <p className="soft">This is what the phones have sent. An officer without a connection can carry more than is shown here. The money is booked when a teller has counted it.</p>
    </>
  );
}

function Entries({ who, everybody }: { who?: Choice; everybody: () => void }) {
  const { makes } = useRights();
  const [state, setState] = useState<Schemas['FieldCollectionState'] | ''>('');
  const [problem, setProblem] = useState(false);
  const query = { user: who?.id, state: state || undefined, problem: problem || undefined, limit: 25 };
  const key = `field entries ${JSON.stringify(query)}`;
  const pages = usePages(key);
  const list = useLoad(`${key} ${pages.cursor}`, (signal) => core.GET('/field-collections', { params: { query: { ...query, cursor: pages.cursor } }, signal }));
  useFresh(list.again);
  const [chosen, setChosen] = useState<Entry>();
  const back = corrected(right);
  const now = chosen ?? list.data?.items.find((e) => back?.address.includes(e.id));
  return (
    <>
      <Tools>
        <SelectField hideLabel label="State" value={state} onChange={(e) => setState(e.target.value as typeof state)} options={choices(states, 'All states')} />
        <SelectField hideLabel label="Which ones" value={problem ? 'wrong' : ''} onChange={(e) => setProblem(e.target.value === 'wrong')} options={[{ value: '', name: 'All entries' }, { value: 'wrong', name: 'Only those to correct' }]} />
        {who && <Button onClick={everybody}>Only {who.name}. Show everybody</Button>}
      </Tools>
      {now && <Correct key={now.id} of={now} close={() => setChosen(undefined)} done={() => { setChosen(undefined); list.again(); }} />}
      <Table label="What officers took" rows={list.data?.items} rowKey={(e) => e.id} problem={list.problem?.text} empty="No entry here." columns={[
        { name: 'Receipt', cell: (e) => <><span className="num">{e.receipt}</span><br /><span className="soft">{fullTime(e.taken_at)}</span></> },
        { name: 'Client', cell: (e) => <>{e.client.name}<br /><span className="num soft">{e.number}</span>{e.paid_by && <><br /><span className="soft">Given by {e.paid_by}</span></>}</> },
        { name: 'Amount', right: true, cell: (e) => <strong>{money({ currency: e.currency, amount: e.amount })}</strong> },
        { name: 'Loan officer', cell: (e) => e.user.name },
        { name: 'State', cell: (e) => <><Chip tone={e.problem ? 'bad' : states[e.state][1]}>{e.problem ? 'To correct' : states[e.state][0]}</Chip>{(e.problem ?? e.reason) && <><br /><span className="soft">{e.problem ?? e.reason}</span></>}</> },
        { name: '', cell: (e) => e.state === 'held' && makes(right) && <Button aria-label={`Correct ${e.receipt}`} onClick={() => setChosen(e)}>Correct</Button> },
      ]} />
      {list.data && <NewestFirst pages={pages} next={list.data.next} />}
    </>
  );
}

function Correct({ of, close, done }: { of: Entry; close: () => void; done: () => void }) {
  const { f, set } = useForm<{ cancel: boolean; client_id: string; loan_id?: string; account_id?: string; amount: string; reason: string }>({ cancel: false, client_id: of.client.id, loan_id: of.loan_id, account_id: of.account_id, amount: of.amount, reason: '' }, right, of.id);
  const named = useLoad(`client ${f.client_id}`, async () => ({ data: (await clientsOf([f.client_id]))[0] }));
  const saving = useSaving(right, of.id);
  const into = useLoad(`pays for ${f.client_id} ${of.currency}`, async (signal) => {
    const query = { client: f.client_id, currency: of.currency, limit: 50 };
    const [loans, saved] = await Promise.all([core.GET('/loans', { params: { query }, signal }), core.GET('/accounts', { params: { query: { ...query, kind: 'savings' } }, signal })]);
    if (!loans.data || !saved.data) return { error: loans.error ?? saved.error };
    return { data: [
      ...loans.data.items.filter((l) => l.status === 'active').map((l) => ({ value: `loan ${l.id}`, name: `Loan ${l.number}, ${l.product.name}` })),
      ...saved.data.items.filter((a) => a.status !== 'closed').map((a) => ({ value: `account ${a.id}`, name: `${a.product.name} ${a.number}` })),
    ] };
  });
  const value = f.loan_id ? `loan ${f.loan_id}` : f.account_id ? `account ${f.account_id}` : '';
  return (
    <Form title={`Correct receipt ${of.receipt}`} right={right} saving={saving} fields={['client_id', 'loan_id', 'amount', 'reason']} onCancel={close} onSave={async () => {
      if (!f.cancel && !value) return saving.miss('loan_id');
      if (!f.reason.trim()) return saving.miss('reason');
      const body = { version: of.version, reason: f.reason.trim(), ...(f.cancel ? { cancel: true } : { client_id: f.client_id, loan_id: f.loan_id, account_id: f.account_id, amount: typed(f.amount) }) };
      if (await saving.save({ id: of.id, ...body }, (header) => core.POST('/field-collections/{id}/correct', { params: { path: { id: of.id }, header }, body }))) done();
    }}>
      {of.problem && <Note tone="bad">{of.problem}</Note>}
      <p>The client has a receipt for {money({ currency: of.currency, amount: of.amount })} from {of.user.name}. Tell the client what is changed.</p>
      <Fields>
        <SelectField label="What is wrong" value={f.cancel ? 'cancel' : 'change'} onChange={(e) => set('cancel', e.target.value === 'cancel')} options={[{ value: 'change', name: 'The client, the account or the amount' }, { value: 'cancel', name: 'No money was taken. Take the entry away' }]} />
        {!f.cancel && <>
          <FindField label="Client" value={named.data} onChange={(c) => { if (c) { set('client_id', c.id); set('loan_id', undefined); set('account_id', undefined); } }} find={findClients()} problem={saving.at('client_id')} />
          <SelectField label="For" required value={value} onChange={(e) => { const [kind, id] = e.target.value.split(' '); set('loan_id', kind === 'loan' ? id : undefined); set('account_id', kind === 'account' ? id : undefined); }} options={[{ value: '', name: into.data ? 'Choose' : 'Loading' }, ...(into.data ?? [])]} problem={saving.at('loan_id') ?? into.problem?.text} />
          <TextField label={`Amount, ${of.currency}`} required inputMode="decimal" autoComplete="off" value={f.amount} onChange={(e) => set('amount', e.target.value)} problem={saving.at('amount')} />
        </>}
        <TextField label="Reason" required wide maxLength={300} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={saving.at('reason')} />
      </Fields>
    </Form>
  );
}

function Visits() {
  const today = useToday();
  const [day, setDay] = useState('');
  const from = day || today;
  const list = useLoad<Schemas['FieldVisitList']>(`visits ${from}`, async (signal) => (from ? core.GET('/field-visits', { params: { query: { from, to: from } }, signal }) : {}));
  return (
    <>
      <Tools><TextField label="Day" type="date" value={from ?? ''} onChange={(e) => setDay(e.target.value)} /></Tools>
      <Table label="Visits" rows={list.data?.items} rowKey={(v) => v.id} problem={list.problem?.text} empty="No visit on this day." columns={[
        { name: 'Loan officer', cell: (v) => v.user.name },
        { name: 'Client', cell: (v) => v.client.name },
        { name: 'Day', cell: (v) => fullDay(v.day) },
        { name: 'For', cell: (v) => v.purpose },
        { name: 'State', cell: (v) => <Chip tone={visitStates[v.state][1]}>{visitStates[v.state][0]}</Chip> },
        { name: 'What came out', cell: (v) => v.note },
      ]} />
    </>
  );
}
