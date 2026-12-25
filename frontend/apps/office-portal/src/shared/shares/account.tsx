'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Card, Chip, Details, Fields, Figures, Note, PageHead, SelectField, Table, Tabs, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount } from '@binas/staff-web/amounts';
import { homeOf, sum, worth, type Full } from '@binas/staff-web/accounts/words';
import { placeOfClient } from '@binas/staff-web/clients/find';
import { core } from '@binas/staff-web/core';
import { correctedHere } from '@binas/staff-web/correcting';
import { useForm, useLoad, usePages, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form, fullDay, Loaded, NewestFirst, SentForApproval } from '@binas/staff-web/parts';
import { useOwnSavings } from '../accounts/actions';
import { useEnding } from '../accounts/ending';
import { useSigned } from '@binas/staff-web/accounts/people';
import { Actions, type Action } from '../clients/actions';
import { ShareState } from './list';
import { home, moves, payouts } from './words';

type Shares = Schemas['ShareAccountFull'];
type Known = { a: Shares; done: () => void };

export function SharePage({ id }: { id: string }) {
  const one = useLoad(id, (signal) => core.GET('/share-accounts/{id}', { params: { path: { id } }, signal }));
  return <Loaded from={one}>{(a) => <One key={`${a.version} ${a.account.shares}`} a={a} done={one.again} />}</Loaded>;
}

function One({ a, done }: Known) {
  const { makes } = useRights();
  const { account: h } = a;
  const known = { a, done };
  const actions = (h.status === 'closed' ? [] : [
    ['shares.trade.make', 'Buy more', <Trade key="buy" {...known} />, 'purchases'],
    ['shares.trade.make', 'Give back', <Trade key="sell" {...known} back />, 'sales'],
    ['shares.account.save', 'Change the savings account', <Money key="money" {...known} />],
  ] as Action[]).filter(([right]) => makes(right));
  const tabs = [
    { name: 'Overview', content: <Overview {...known} /> },
    { name: 'Movements', content: <Movements id={h.id} done={done} /> },
    { name: 'Dividends', content: <Got {...known} /> },
    ...(actions.length ? [{ name: 'Actions', content: <Actions items={actions} /> }] : []),
  ];
  const [at, setAt] = useState(() => { const back = correctedHere(); return !back ? 0 : back.action === 'shares.trade.undo' ? 1 : tabs.length - 1; });
  return (
    <>
      <PageHead title={h.product.name} crumb={<><Link href={home}>Shares</Link> / <Link href={placeOfClient(h.client)}>{h.client.name}</Link> / <span className="num">{h.number}</span></>}><ShareState of={h.status} /></PageHead>
      <Figures items={[
        { name: 'Shares', value: String(h.shares) }, { name: 'Price today', value: amount(h.price), note: h.currency }, { name: 'Worth today', value: amount(h.value), note: `Paid ${amount(a.paid)}` },
        { name: 'Can be given back', value: String(a.free), note: a.free_from ? `More from ${fullDay(a.free_from)}` : undefined },
      ]} />
      {a.waits.map((w) => <Note key={w.request_id} tone="wait"><SentForApproval of={w} /></Note>)}
      <Tabs label="Share account" open={Math.min(at, tabs.length - 1)} onOpen={setAt} items={tabs} />
    </>
  );
}

const Overview = ({ a }: Known) => (
  <Card title="Account"><Details items={[
    ['Owner', <Link key="owner" href={placeOfClient(a.account.client)}>{a.account.client.name}</Link>], ['Office', a.account.office.name], ['Opened on', fullDay(a.account.opened_on)], ...(a.account.closed_on ? [['Closed on', fullDay(a.account.closed_on)] as [string, string]] : []),
    ['Paid from, and dividends to', a.money_account ? <Link key="money" href={`${homeOf('savings')}/${a.money_account.id}`}>{a.money_account.number}</Link> : 'No account'],
  ]} /></Card>
);

function Movements({ id, done }: { id: string; done: () => void }) {
  const pages = usePages(id);
  const list = useLoad(`moves ${id} ${pages.cursor}`, (signal) => core.GET('/share-accounts/{id}/movements', { params: { path: { id }, query: { cursor: pages.cursor, limit: 25 } }, signal }));
  const undo = useEnding('shares.trade.undo', 'share-movements', (item, reason) => (header) => core.POST('/share-movements/{id}/undoing', { params: { path: { id: item }, header }, body: { reason } }), () => { list.again(); done(); });
  // Only the newest one that still counts is taken back.
  const newest = pages.cursor ? undefined : list.data?.items.find((m) => !m.undone && !m.undoes && m.kind !== 'opening')?.id;
  return (
    <>
      {undo.form('Take back this purchase or return', 'The money and the charges go back too.')}
      <Table label="Shares bought and given back" rows={list.data?.items} rowKey={(m) => m.id} problem={list.problem?.text} columns={[
        { name: 'Date', cell: (m) => fullDay(m.date) }, { name: 'What', cell: (m) => <>{m.undoes ? 'Taken back: ' : ''}{moves[m.kind]}{m.undone && <span className="soft"> (taken back)</span>}{m.note && <><br /><span className="soft">{m.note}</span></>}</> },
        { name: 'Shares', right: true, cell: (m) => m.shares }, { name: 'Price', right: true, cell: (m) => amount(m.price) }, { name: 'Amount', right: true, cell: (m) => amount(m.amount) }, { name: 'Charges', right: true, cell: (m) => amount(m.charges) },
        { name: '', cell: (m) => (m.id === newest ? undo.button(m, `${moves[m.kind]} ${Math.abs(m.shares)}`, 'Take back') : null) },
      ]} />
      {list.data && <NewestFirst pages={pages} next={list.data.next} />}
    </>
  );
}

const Got = ({ a }: Known) => (
  <Table label="Dividends" rows={a.dividends} rowKey={(d) => d.dividend_id} empty="No dividend was paid for these shares yet." columns={[
    { name: 'For', cell: (d) => `${fullDay(d.from_on)} to ${fullDay(d.until_on)}` }, { name: 'Before tax', right: true, cell: (d) => amount(d.gross) }, { name: 'Tax', right: true, cell: (d) => amount(d.tax) }, { name: 'The client gets', right: true, cell: (d) => amount(d.net) },
    { name: 'Status', cell: (d) => <><Chip tone={payouts[d.status][1]}>{payouts[d.status][0]}</Chip>{d.paid_on && <span className="soft"> {fullDay(d.paid_on)}</span>}{d.note && <><br /><span className="soft">{d.note}</span></>}</> },
  ]} />
);

function Trade(known: Known & { back?: boolean }) {
  const { money_account: from } = known.a;
  const account = useLoad(`money ${from?.id}`, async (signal) => (from ? core.GET('/accounts/{id}', { params: { path: { id: from.id } }, signal }) : { data: undefined }));
  if (!from) return <Note tone="bad">These shares have no savings account now. Choose one first.</Note>;
  return <Loaded from={account}>{(m) => <TradeForm {...known} money={m} />}</Loaded>;
}
function TradeForm({ a, done, back, money }: Known & { back?: boolean; money: Full }) {
  const right = 'shares.trade.make';
  const { id, price, currency, shares: has } = a.account;
  const { f, set } = useForm({ shares: '' as string | number, note: '' }, right, back ? '/sales' : '/purchases');
  const total = worth(price, f.shares);
  // Money that comes in needs no signature of the savings account.
  const signed = useSigned(money, back ? '' : total);
  const saving = useSaving(right, back ? '/sales' : '/purchases');
  return (
    <Form title={back ? 'Give shares back' : 'Buy more shares'} right={right} saving={saving} wrong={signed.missing} fields={['shares', 'note']} onSave={async () => {
      const body = { shares: Number(f.shares) || 0, note: f.note.trim() || undefined, signed_by: signed.signed_by };
      const send = (header: { 'Request-Number': string }) => ({ params: { path: { id }, header }, body });
      if (await saving.save({ id, back, ...body }, (header) => (back ? core.POST('/share-accounts/{id}/sales', send(header)) : core.POST('/share-accounts/{id}/purchases', send(header))))) done();
    }}>
      <Note>{back ? `${a.free} of ${has} shares can go back today. When all go, the account closes.` : `The money comes from ${money.account.number}, where ${sum(money.account.currency, money.account.available)} is free.`}</Note>
      <Fields>
        <TextField label="Number of shares" required type="number" min={1} max={back ? a.free : undefined} value={f.shares} onChange={(e) => set('shares', e.target.value)} problem={saving.at('shares')} hint={total && `${currency} ${amount(total)}, ${back ? 'less' : 'and'} the charges of the product`} />
        <TextField label="Note" maxLength={300} value={f.note} onChange={(e) => set('note', e.target.value)} problem={saving.at('note')} />
      </Fields>
      {signed.field}
    </Form>
  );
}

function Money({ a, done }: Known) {
  const right = 'shares.account.save';
  const { id, client, currency } = a.account;
  const { f, set } = useForm({ money_account_id: a.money_account?.id ?? '' }, right);
  const own = useOwnSavings(client.id, currency);
  const saving = useSaving();
  return (
    <Form title="Savings account of these shares" right={right} saving={saving} fields={['money_account_id']} onSave={async () => {
      const body = { version: a.version, money_account_id: f.money_account_id };
      if (await saving.save({ id, ...body }, (header) => core.PUT('/share-accounts/{id}/account', { params: { path: { id }, header }, body }))) done();
    }}>
      <Fields><SelectField label="Account" required value={f.money_account_id} onChange={(e) => set('money_account_id', e.target.value)} problem={saving.at('money_account_id')} options={own} hint="Dividends that wait are paid into it with the next day end" /></Fields>
    </Form>
  );
}
