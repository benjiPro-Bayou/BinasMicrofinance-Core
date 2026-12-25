'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, Card, Chip, Details, Fields, Figures, Note, Pills, SelectField, Table, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount, typed } from '@binas/staff-web/amounts';
import { sum } from '@binas/staff-web/accounts/words';
import { placeOfClient } from '@binas/staff-web/clients/find';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { useForm, useLoad, usePages, useSaving } from '@binas/staff-web/data';
import { AccountField, useChart } from '@binas/staff-web/ledger';
import { useRights } from '@binas/staff-web/me';
import { newId } from '@binas/staff-web/new-id';
import { Form, fullDay, Loaded, NewestFirst } from '@binas/staff-web/parts';
import { problemOf } from '@binas/staff-web/problems';
import { useEnding } from '../accounts/ending';
import { dividends, home, payouts } from './words';

type Dividend = Schemas['Dividend'];
const right = 'shares.dividend.declare';

export function Dividends() {
  const may = useRights().makes(right);
  const [fresh, setFresh] = useState(() => { const back = corrected(right); return back !== undefined && !back.address.endsWith('/end'); });
  const [open, setOpen] = useState<string>();
  const pages = usePages('dividends');
  const list = useLoad(`dividends ${pages.cursor}`, (signal) => core.GET('/dividends', { params: { query: { cursor: pages.cursor, limit: 25 } }, signal }));
  const end = useEnding(right, 'dividends', (item, reason) => (header) => core.PUT('/dividends/{id}/end', { params: { path: { id: item }, header }, body: { reason } }), list.again);
  const shown = list.data?.items.find((d) => d.id === open);
  if (fresh) return <Declare close={() => setFresh(false)} done={() => { setFresh(false); list.again(); }} />;
  return (
    <>
      {may && <div className="row"><Button look="main" onClick={() => setFresh(true)}>Declare a dividend</Button></div>}
      {end.form('Take this dividend back')}
      <Table label="Dividends" rows={list.data?.items} rowKey={(d) => d.id} problem={list.problem?.text} empty="No dividend was declared yet." columns={[
        { name: 'Shares', cell: (d) => d.product.name }, { name: 'For', cell: (d) => `${fullDay(d.from_on)} to ${fullDay(d.until_on)}` },
        { name: 'Dividend', right: true, cell: (d) => (d.each ? <>{sum(d.currency, d.each)}<br /><span className="soft">for one share</span></> : <>{sum(d.currency, d.pool ?? '0')}<br /><span className="soft">for all together</span></>) },
        { name: 'Members get', right: true, cell: (d) => (d.figures ? amount(d.figures.net) : '') }, { name: 'Declared on', cell: (d) => fullDay(d.declared_on) },
        { name: 'Status', cell: (d) => <><Chip tone={dividends[d.status][1]}>{dividends[d.status][0]}</Chip>{d.waiting > 0 && <> <Chip tone="wait">{d.waiting} wait</Chip></>}{d.reason && <span className="soft"> {d.reason}</span>}</> },
        { name: '', cell: (d) => (d.status === 'declared' ? end.button(d, d.product.name, 'Take back') : d.status === 'ended' ? null : <Button aria-label={`Who gets what: ${d.product.name}, ${fullDay(d.from_on)}`} onClick={() => setOpen(open === d.id ? undefined : d.id)}>Who gets what</Button>) },
      ]} />
      {list.data && <NewestFirst pages={pages} next={list.data.next} />}
      {shown && <Payouts key={shown.id} of={shown} />}
    </>
  );
}

function Payouts({ of }: { of: Dividend }) {
  const [status, setStatus] = useState<Schemas['PayoutStatus'] | ''>(of.waiting ? 'waits' : '');
  const pages = usePages(`${of.id} ${status}`);
  const list = useLoad(`${of.id} ${status} ${pages.cursor}`, (signal) => core.GET('/dividends/{id}/payouts', { params: { path: { id: of.id }, query: { status: status || undefined, cursor: pages.cursor, limit: 25 } }, signal }));
  return (
    <Card title={`${of.product.name}, ${fullDay(of.from_on)} to ${fullDay(of.until_on)}`}>
      {of.figures && <FiguresOf of={of.figures} />}
      <Details items={[['Paid from', of.paid_from.name]]} />
      <Pills label="Which payouts" value={status || 'all'} onChange={(v) => setStatus(v === 'all' ? '' : v as Schemas['PayoutStatus'])} options={[{ value: 'all', name: 'All' }, ...Object.entries(payouts).map(([value, [name]]) => ({ value, name }))]} />
      <Table label="Payouts" rows={list.data?.items} rowKey={(p) => p.id} problem={list.problem?.text} columns={[
        { name: 'Client', cell: (p) => <Link href={placeOfClient(p.client)}>{p.client.name}</Link> }, { name: 'Account', cell: (p) => <Link href={`${home}/${p.account.id}`}><span className="num">{p.account.number}</span></Link> },
        { name: 'Before tax', right: true, cell: (p) => amount(p.gross) }, { name: 'Tax', right: true, cell: (p) => amount(p.tax) }, { name: 'The client gets', right: true, cell: (p) => amount(p.net) },
        { name: 'Status', cell: (p) => <><Chip tone={payouts[p.status][1]}>{payouts[p.status][0]}</Chip>{p.paid_on && <span className="soft"> {fullDay(p.paid_on)}</span>}{p.note && <><br /><span className="soft">{p.note}</span></>}</> },
      ]} />
      {list.data && <NewestFirst pages={pages} next={list.data.next} />}
    </Card>
  );
}

const FiguresOf = ({ of }: { of: Schemas['DividendFigures'] }) => (
  <Figures items={[
    { name: 'Members', value: String(of.holders), note: of.left_out ? `${of.left_out} get nothing by the rules of the product` : undefined }, { name: 'Costs together', value: amount(of.gross), note: of.currency },
    { name: 'Tax', value: amount(of.tax) }, { name: 'Members get', value: amount(of.net) },
  ]} />
);

function Declare({ close, done }: { close: () => void; done: () => void }) {
  const sent = corrected(right)?.content as Schemas['DividendInput'] | undefined;
  const { f, set, setForm } = useForm({ product_id: '', from_on: '', until_on: '', each: '', pool: '', paid_from: '' }, right);
  const [way, setWay] = useState<'each' | 'pool'>(sent?.pool ? 'pool' : 'each');
  const [id] = useState(newId);
  const products = useLoad('share products', (signal) => core.GET('/products/{kind}', { params: { path: { kind: 'share' } }, signal }));
  const chart = useChart();
  const saving = useSaving();
  const { at } = saving;
  const share = typed(f[way]);
  const [asked, setAsked] = useState<{ key: string; figures?: Schemas['DividendFigures']; problem?: string }>();
  const key = JSON.stringify([f.product_id, f.from_on, f.until_on, way, share]);
  const ready = f.product_id && f.from_on && f.until_on && share;
  const work = async () => {
    const { data, error } = await core.GET('/dividend-figures', { params: { query: { product: f.product_id, from: f.from_on, until: f.until_on, [way]: share } } });
    setAsked({ key, figures: data, problem: error === undefined ? undefined : problemOf(error).text });
  };
  const now = asked?.key === key ? asked : undefined;
  return (
    <Form title="Declare a dividend" right={right} saving={saving} wrong={!now?.figures} fields={['product_id', 'from_on', 'until_on', 'each', 'pool', 'paid_from']} onCancel={close} onSave={async () => {
      const body = { product_id: f.product_id, from_on: f.from_on, until_on: f.until_on, [way]: share, paid_from: f.paid_from };
      if (await saving.save({ id, ...body }, (header) => core.PUT('/dividends/{id}', { params: { path: { id }, header }, body }))) done();
    }}>
      <Fields>
        <SelectField label="Shares" required value={f.product_id} onChange={(e) => set('product_id', e.target.value)} problem={at('product_id')} options={[{ value: '', name: 'Choose' }, ...(products.data?.items ?? []).map((p) => ({ value: p.id, name: p.name }))]} />
        <TextField label="From" required type="date" value={f.from_on} onChange={(e) => set('from_on', e.target.value)} problem={at('from_on')} />
        <TextField label="To" required type="date" value={f.until_on} onChange={(e) => set('until_on', e.target.value)} problem={at('until_on')} hint="The last day counts too" />
      </Fields>
      <Pills label="How it is worked out" value={way} onChange={(v) => { setWay(v); setForm({ ...f, each: '', pool: '' }); }} options={[{ value: 'each', name: 'An amount for each share' }, { value: 'pool', name: 'One amount for all together' }]} />
      <Fields>
        <TextField label={way === 'each' ? 'For one share that was held all the time' : 'For all together'} required inputMode="decimal" autoComplete="off" value={f[way]} onChange={(e) => set(way, e.target.value)} problem={at(way)} />
        <Loaded from={chart}>{(c) => <AccountField label="Paid from" required accounts={c.items.filter((a) => !a.header && a.status === 'active' && (a.kind === 'equity' || a.kind === 'expense'))} value={f.paid_from} onChange={(v) => set('paid_from', v ?? '')} problem={at('paid_from')} hint="Such as retained earnings" />}</Loaded>
      </Fields>
      <div className="row"><Button disabled={!ready} onClick={() => void work()}>Work it out</Button></div>
      {now?.problem && <Note tone="bad">{now.problem}</Note>}
      {now?.figures ? <><FiguresOf of={now.figures} /><Note>Each share counts for the days on which the client had it. The next day end pays it into the savings accounts.</Note></> : <Note>Work it out first, then it can be sent for approval.</Note>}
    </Form>
  );
}
