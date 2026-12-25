'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, CheckField, Chip, Fields, Note, Pills, Table, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount } from '@binas/staff-web/amounts';
import { every, homeOf, orders, runs, signersOf, standings, stopSources, stopWhats, sum } from '@binas/staff-web/accounts/words';
import { core } from '@binas/staff-web/core';
import { corrected, keyAfter } from '@binas/staff-web/correcting';
import { useForm, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form, fullDay, SentForApproval } from '@binas/staff-web/parts';
import type { Known } from './account';
import { useEnding } from './ending';

type Reason = { reason: string };
const at = (id: string, item: string) => ({ id, item });

export function Blocks({ a, done }: Known) {
  const id = a.account.id;
  const branch = useEnding('accounts.block.change', 'blocks', (item, reason) => (header) => core.PUT('/accounts/{id}/blocks/{item}/end', { params: { path: at(id, item), header }, body: { reason } }), done);
  const order = useEnding('accounts.order.change', 'orders', (item, reason) => (header) => core.PUT('/accounts/{id}/orders/{item}/end', { params: { path: at(id, item), header }, body: { reason } }), done);
  return (
    <>
      {branch.form('End this block')}
      {order.form('End the block of a court or an authority')}
      <Table label="Blocks and held money" rows={a.stops} rowKey={(s) => s.id} empty="Nothing blocks this account." columns={[
        { name: 'What', cell: (s) => <>{stopWhats[s.what]}{s.amount && <>: {sum(a.account.currency, s.amount)}</>}</> }, { name: 'Set by', cell: (s) => stopSources[s.source] }, { name: 'Reason', cell: (s) => s.reason },
        { name: 'From', cell: (s) => fullDay(s.from_on) }, { name: 'Until', cell: (s) => (s.ended_on ? <>{fullDay(s.ended_on)}{s.end_reason && <><br /><span className="soft">{s.end_reason}</span></>}</> : s.until_on ? fullDay(s.until_on) : 'No end') },
        { name: 'Status', cell: (s) => <Chip tone={s.ended_on ? 'off' : 'bad'}>{s.ended_on ? 'Ended' : 'Counts now'}</Chip> },
        { name: '', cell: (s) => (s.ended_on ? null : s.source === 'order' ? order.button(s, s.reason) : s.source === 'client' || s.source === 'system' ? branch.button(s, s.reason) : null) },
      ]} />
    </>
  );
}

const chargeStates: Record<Schemas['AccountCharge']['status'], [string, 'wait' | 'good' | 'off']> = { open: ['Not paid', 'wait'], paid: ['Paid', 'good'], waived: ['Let off', 'off'] };

export function Charges({ a, done }: Known) {
  const id = a.account.id;
  const right = 'accounts.charge.change';
  const { makes } = useRights();
  const back = corrected(right, '/charges/');
  const [chosen, setChosen] = useState(back?.address.endsWith('/end') ? keyAfter(back.address, 'charges') : undefined);
  const charge = a.charges.find((c) => c.id === chosen);
  return (
    <>
      {charge && <EndCharge key={charge.id} id={id} charge={charge} currency={a.account.currency} close={() => setChosen(undefined)} done={done} />}
      <Table label="Charges" rows={a.charges} rowKey={(c) => c.id} empty="No charge was asked yet." columns={[
        { name: 'Charge', cell: (c) => <>{c.name}{c.note && <><br /><span className="soft">{c.note}</span></>}</> }, { name: 'Due on', cell: (c) => fullDay(c.due_on) }, { name: 'Amount', right: true, cell: (c) => amount(c.amount) }, { name: 'With tax', right: true, cell: (c) => amount(c.total) },
        { name: 'Status', cell: (c) => <><Chip tone={chargeStates[c.status][1]}>{chargeStates[c.status][0]}</Chip>{c.ended_on && <span className="soft"> {fullDay(c.ended_on)}</span>}</> },
        { name: '', cell: (c) => (c.waits ? <SentForApproval of={c.waits} /> : c.status === 'open' && makes(right) && c.id !== chosen && <Button aria-label={`Take or let off: ${c.name}`} onClick={() => setChosen(c.id)}>Take or let off</Button>) },
      ]} />
    </>
  );
}

function EndCharge({ id, charge, currency, close, done }: { id: string; charge: Schemas['AccountCharge']; currency: string; close: () => void; done: () => void }) {
  const right = 'accounts.charge.change';
  const { f, set } = useForm({ what: 'pay' as Schemas['AccountChargeEnd']['what'], reason: '' }, right, `/${charge.id}/end`);
  const saving = useSaving();
  return (
    <Form title={`${charge.name}, ${sum(currency, charge.total)}`} right={right} saving={saving} fields={['reason']} onCancel={close} onSave={async () => {
      const body = { what: f.what, reason: f.reason.trim() || undefined };
      if (await saving.save({ item: charge.id, ...body }, (header) => core.PUT('/accounts/{id}/charges/{item}/end', { params: { path: at(id, charge.id), header }, body }))) { close(); done(); }
    }}>
      <Pills label="What to do" value={f.what} onChange={(what) => set('what', what)} options={[{ value: 'pay', name: 'Take it from the account now' }, { value: 'waive', name: 'Let the client off' }]} />
      {f.what === 'waive' && <Fields><TextField label="Reason" required maxLength={300} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={saving.at('reason')} /></Fields>}
    </Form>
  );
}

export function Notices({ a, done }: Known) {
  const id = a.account.id;
  const end = useEnding('accounts.notice.change', 'notices', (item, reason) => (header) => core.PUT('/accounts/{id}/notices/{item}/end', { params: { path: at(id, item), header }, body: { reason } }), done);
  const states = { open: ['Open', 'good'], used: ['Used', 'off'], ended: ['Ended', 'off'] } as const;
  return (
    <>
      {end.form('The client does not want the money any more')}
      <Table label="Notices" rows={a.notices} rowKey={(n) => n.id} columns={[
        { name: 'Given on', cell: (n) => fullDay(n.given_on) }, { name: 'Amount', right: true, cell: (n) => amount(n.amount) }, { name: 'Taken out', right: true, cell: (n) => amount(n.used) }, { name: 'Free from', cell: (n) => fullDay(n.free_on) },
        { name: 'Status', cell: (n) => <><Chip tone={states[n.status][1]}>{states[n.status][0]}</Chip>{n.reason && <span className="soft"> {n.reason}</span>}</> }, { name: '', cell: (n) => (n.status === 'open' ? end.button(n, amount(n.amount)) : null) },
      ]} />
    </>
  );
}

/** Payments that wait until everybody signed who must. */
export function Orders({ a, done }: Known) {
  const id = a.account.id;
  const right = 'accounts.payment_order.change';
  const { makes } = useRights();
  const back = corrected(right, '/payment-orders/');
  const [signing, setSigning] = useState(back?.address.endsWith('/signatures') ? keyAfter(back.address, 'payment-orders') : undefined);
  const end = useEnding(right, 'payment-orders', (item, reason) => (header) => core.PUT('/accounts/{id}/payment-orders/{item}/end', { params: { path: at(id, item), header }, body: { reason } }), done);
  const order = a.payment_orders.find((o) => o.id === signing);
  return (
    <>
      {order && <Sign key={order.id} a={a} order={order} close={() => setSigning(undefined)} done={done} />}
      {end.form('This payment is not wanted any more')}
      <Table label="Payments that wait for signatures" rows={a.payment_orders} rowKey={(o) => o.id} columns={[
        { name: 'Payment', cell: (o) => <>{o.kind === 'transfer' ? <>Transfer to {o.to && <Link href={`${homeOf('savings')}/${o.to.id}`}>{o.to.number}</Link>}, {o.to?.name}</> : 'Withdrawal'}{o.note && <><br /><span className="soft">{o.note}</span></>}</> },
        { name: 'Amount', right: true, cell: (o) => amount(o.amount) }, { name: 'Written on', cell: (o) => fullDay(o.written_on) }, { name: 'Until', cell: (o) => o.until_on && fullDay(o.until_on) },
        { name: 'Signed', cell: (o) => <>{o.signed.length} of {o.needed}{o.signed.length > 0 && <><br /><span className="soft">{o.signed.map((s) => s.client.name).join(', ')}</span></>}</> },
        { name: 'Status', cell: (o) => <><Chip tone={orders[o.status][1]}>{orders[o.status][0]}</Chip>{o.reason && <span className="soft"> {o.reason}</span>}</> },
        { name: '', cell: (o) => (o.status === 'paid' || o.status === 'ended' ? null : <div className="row">
          {!o.waits && o.status === 'waiting' && makes(right) && o.id !== signing && <Button aria-label={`Add signatures: ${amount(o.amount)}`} onClick={() => setSigning(o.id)}>Add signatures</Button>}
          {end.button(o, amount(o.amount))}
        </div>) },
      ]} />
      <Note>When enough people signed, choose the payment under Actions, Withdraw or Transfer.</Note>
    </>
  );
}

function Sign({ a, order, close, done }: Known & { order: Schemas['PaymentOrder']; close: () => void }) {
  const right = 'accounts.payment_order.change';
  const { f, set } = useForm({ signed_by: [] as string[] }, right, `/${order.id}/signatures`);
  const saving = useSaving();
  const id = a.account.id;
  const left = signersOf(a).filter((c) => !order.signed.some((s) => s.client.id === c.id));
  return (
    <Form title={`Who signed the payment of ${sum(a.account.currency, order.amount)}`} right={right} saving={saving} wrong={!f.signed_by.length} fields={[]} onCancel={close} onSave={async () => {
      if (await saving.save({ item: order.id, ...f }, (header) => core.PUT('/accounts/{id}/payment-orders/{item}/signatures', { params: { path: at(id, order.id), header }, body: f }))) { close(); done(); }
    }}>
      <Note>Compare the signatures with the ones in the papers of the clients.</Note>
      {left.map((c) => <CheckField key={c.id} label={c.name} checked={f.signed_by.includes(c.id)} onChange={(e) => set('signed_by', e.target.checked ? [...f.signed_by, c.id] : f.signed_by.filter((x) => x !== c.id))} />)}
    </Form>
  );
}

export function Standings({ a, done }: Known) {
  return <StandingTable rows={a.standing} done={done} empty="There are no standing instructions. A new one is under Actions." />;
}

/** Standing instructions of one account or of many. */
export function StandingTable({ rows, problem, done, empty, from }: { rows?: Schemas['Standing'][]; problem?: string; done: () => void; empty: string; from?: boolean }) {
  // The page of all instructions has none of the accounts in its address.
  const account = (item: string) => rows?.find((s) => s.id === item)?.from.id ?? '';
  const end = useEnding('accounts.instruction.change', 'instructions', (item, reason) => (header) => core.PUT('/accounts/{id}/instructions/{item}/end', { params: { path: at(account(item), item), header }, body: { reason } satisfies Reason }), done);
  const [open, setOpen] = useState<string>();
  const shown = rows?.find((s) => s.id === open);
  return (
    <>
      {end.form('End this standing instruction', 'Nothing is paid by it any more. What was paid stays.')}
      <Table label="Standing instructions" rows={rows} rowKey={(s) => s.id} problem={problem} empty={empty} columns={[
        { name: 'Name', cell: (s) => s.name }, ...(from ? [{ name: 'From', cell: (s: Schemas['Standing']) => <><Link href={`${homeOf('savings')}/${s.from.id}`}>{s.from.number}</Link><br /><span className="soft">{s.from.name}</span></> }] : []),
        { name: 'To', cell: (s) => <><Link href={`${homeOf('savings')}/${s.to.id}`}>{s.to.number}</Link><br /><span className="soft">{s.to.name}</span></> }, { name: 'Amount', right: true, cell: (s) => sum(s.currency, s.amount) },
        { name: 'Repeats', cell: (s) => <>{every(s.every, s.unit)}{s.until_on && <><br /><span className="soft">Until {fullDay(s.until_on)}</span></>}</> }, { name: 'Next', cell: (s) => s.next_on && fullDay(s.next_on) },
        { name: 'Last time', cell: (s) => { const last = s.runs[0]; return last ? <Button aria-label={`Times of ${s.name}`} onClick={() => setOpen(open === s.id ? undefined : s.id)}>{runs[last.status][0]}, {fullDay(last.due_on)}</Button> : <span className="soft">Not yet</span>; } },
        { name: 'Status', cell: (s) => <><Chip tone={standings[s.status][1]}>{standings[s.status][0]}</Chip>{s.reason && <span className="soft"> {s.reason}</span>}</> }, { name: '', cell: (s) => (s.status === 'active' ? end.button(s, s.name) : null) },
      ]} />
      {shown && <Table label={`Times of ${shown.name}`} rows={shown.runs} rowKey={(r) => r.due_on} columns={[
        { name: 'Due on', cell: (r) => fullDay(r.due_on) }, { name: 'Result', cell: (r) => <Chip tone={runs[r.status][1]}>{runs[r.status][0]}</Chip> }, { name: 'Tries', right: true, cell: (r) => r.tries }, { name: 'Last tried', cell: (r) => fullDay(r.last_on) }, { name: 'Why', cell: (r) => r.why },
      ]} />}
    </>
  );
}
