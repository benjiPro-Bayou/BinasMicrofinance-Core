'use client';

import { useState } from 'react';
import { Button, Fields, FindField, Note, Pills, SelectField, Table, TextField, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount, isNothing, typed } from '../amounts';
import { core } from '../core';
import { findOffices, useCalm, useLoad } from '../data';
import { useRights } from '../me';
import { Loaded, fullDay } from '../parts';
import { problemOf } from '../problems';
import { useNational } from './forms';
import { Exceptions, SpecialLimits } from './lists';
import { channels, options } from './words';

type Answer = Schemas['LimitAnswer'];

/** What can go out now and what holds it. */
export function Says({ of: a, asked }: { of: Answer; asked?: string }) {
  const closed = a.blocks.filter((b) => !b.money);
  return (
    <>
      {a.blocks.map((b) => <Note key={b.id} tone={b.money ? 'wait' : 'bad'}>{b.text}</Note>)}
      {closed.length === 0 && (
        a.most === undefined ? <Note tone="good">No limit holds this.</Note>
          : asked && !a.fits ? <Note tone="bad">{amount(asked)} is too much. {a.possible ? <>Up to <b>{a.currency} {amount(a.most)}</b> is possible now.</> : 'Nothing more is possible now.'} It is held by: {a.by}.</Note>
            : <Note tone={a.possible ? 'good' : 'bad'}>{a.possible ? <>Up to <b>{a.currency} {amount(a.most)}</b> is possible now.</> : `Nothing more is possible now. It is held by: ${a.by}.`}</Note>
      )}
      {a.special && <Note tone="good">Special limit until {fullDay(a.special.last_on)}, with the permit {a.special.permit_number}.</Note>}
      {a.exception && <Note tone="good">An exception for today was approved, once and up to {a.currency} {amount(a.exception)}.</Note>}
    </>
  );
}

export const Lines = ({ of }: { of: Answer }) => (
  <Table label="Limits that count" rows={of.lines} rowKey={(l) => `${l.by} ${l.span} ${l.id} ${l.name}`} empty="No limit counts here." columns={[
    { name: 'Limit', cell: (l) => <>{l.name}{l.temporary && <span className="soft">, temporary</span>}</> }, { name: 'Set to', right: true, cell: (l) => amount(l.set) }, { name: 'Used', right: true, cell: (l) => (isNothing(l.used) ? '' : amount(l.used)) }, { name: 'Still possible', right: true, cell: (l) => amount(l.left) },
  ]} />
);

/** What limits say about a payment that somebody is typing. It says nothing while no limit is in the way. */
export function LimitsNow({ client, account, sum, cash = false }: { client: string; account: string; sum: string; cash?: boolean }) {
  const { sees } = useRights();
  const calm = useCalm(typed(sum));
  const asked = /^\d{1,15}(\.\d{1,6})?$/.test(calm) && !isNothing(calm) ? calm : undefined;
  const may = sees('limits.client.view');
  const { data } = useLoad<Answer>(`now ${client} ${account} ${cash} ${asked}`, async (signal) => (may ? core.GET('/clients/{id}/limits', { params: { path: { id: client }, query: { account, cash, amount: asked } }, signal }) : {}));
  return data && (!data.fits || data.blocks.length > 0 || data.most !== undefined) ? <Says of={data} asked={asked} /> : null;
}

/** The tab "Limits" of a client. */
export function LimitsOfClient({ id }: { id: string }) {
  const { sees } = useRights();
  const [way, setWay] = useState<'cash' | 'transfer'>('cash');
  const now = useLoad(`limits of ${id} ${way}`, (signal) => core.GET('/clients/{id}/limits', { params: { path: { id }, query: { cash: way === 'cash' } }, signal }));
  return (
    <>
      <Pills label="What goes out" value={way} onChange={setWay} options={[{ value: 'cash', name: 'Cash' }, { value: 'transfer', name: 'Transfer to somebody else' }]} />
      <Loaded from={now}>{(a) => <><Says of={a} /><Lines of={a} /></>}</Loaded>
      {sees('limits.special.view') && <><h2>Special limits</h2><SpecialLimits client={id} /></>}
      {sees('limits.exception.view') && <><h2>Exceptions</h2><Exceptions client={id} /></>}
    </>
  );
}

/** Answers for a client who is made up, so that a limit can be tried before anybody comes. */
export function TryLimits({ levels }: { levels: string[] }) {
  const currency = useNational().data?.currency;
  const [home, setHome] = useState<Choice>();
  const [office, setOffice] = useState<Choice>();
  const [f, setF] = useState({ kind: 'person' as Schemas['LimitTrial']['kind'], level: '', way: 'cash', channel: 'teller' as Schemas['PayChannel'], amount: '', taken: '' });
  const set = (next: Partial<typeof f>) => { setF({ ...f, ...next }); setGot(undefined); };
  const [got, setGot] = useState<{ data?: Answer; problem?: string }>();
  const ready = home && currency && typed(f.amount);
  const run = async () => {
    const body: Schemas['LimitTrial'] = { home_id: home!.id, office_id: office?.id, kind: f.kind, client_level: f.level ? Number(f.level) : undefined, currency: currency!, cash: f.way === 'cash', channel: f.channel, amount: typed(f.amount), taken: typed(f.taken) || '0' };
    let a: { data?: Answer; error?: unknown };
    try { a = await core.POST('/limit-trial', { body }); } catch { a = { error: {} }; }
    setGot({ data: a.data, problem: a.error === undefined ? undefined : problemOf(a.error).text });
  };
  return (
    <form className="stack" noValidate onSubmit={(e) => { e.preventDefault(); if (ready) void run(); }}>
      <Fields>
        <FindField label="Home branch of the client" required value={home} onChange={(c) => { setHome(c); setGot(undefined); }} find={findOffices} />
        <FindField label="Paid out at" value={office} onChange={(c) => { setOffice(c); setGot(undefined); }} find={findOffices} hint="Empty: the home branch" />
        <SelectField label="Client" value={f.kind} onChange={(e) => set({ kind: e.target.value as typeof f.kind })} options={[{ value: 'person', name: 'Person' }, { value: 'company', name: 'Company' }]} />
        <SelectField label="Level of the client" value={f.level} onChange={(e) => set({ level: e.target.value })} options={[{ value: '', name: 'Not counted' }, ...levels.map((name, n) => ({ value: String(n + 1), name }))]} />
        <SelectField label="What" value={f.way} onChange={(e) => set({ way: e.target.value })} options={[{ value: 'cash', name: 'Cash' }, { value: 'transfer', name: 'Transfer to somebody else' }]} />
        <SelectField label="Channel" value={f.channel} onChange={(e) => set({ channel: e.target.value as typeof f.channel })} options={options(channels)} />
        <TextField label={`Amount${currency ? ` in ${currency}` : ''}`} required inputMode="decimal" autoComplete="off" value={f.amount} onChange={(e) => set({ amount: e.target.value })} />
        <TextField label="Taken out today already" inputMode="decimal" autoComplete="off" value={f.taken} onChange={(e) => set({ taken: e.target.value })} />
      </Fields>
      <div className="row"><Button look="main" type="submit" disabled={!ready}>Try</Button></div>
      {got?.problem && <Note tone="bad">{got.problem}</Note>}
      {got?.data && <><Says of={got.data} asked={typed(f.amount)} /><Lines of={got.data} /></>}
    </form>
  );
}
