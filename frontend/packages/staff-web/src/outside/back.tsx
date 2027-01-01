'use client';

import { useState } from 'react';
import { Button, Fields, Note, Table, TextField } from '@binas/ui-web';
import { useSigned } from '../accounts/people';
import { amount, isNothing, minus, money, typed } from '../amounts';
import { core } from '../core';
import { corrected } from '../correcting';
import { useForm, useLoad, useSaving } from '../data';
import { useRights } from '../me';
import { Form, fullTime, Loaded } from '../parts';
import type { Arrival, Payment } from './words';

const right = 'payments.return.make';

/** What a partner gave back for a payment that was paid, and the form for what it told us in a letter. */
export function GivenBack({ of: p, again }: { of: Payment; again: () => void }) {
  const { makes } = useRights();
  const [open, setOpen] = useState(() => !!corrected(right));
  const left = minus(p.cost.arrives, p.returned);
  if (p.state !== 'paid' || p.arrival) return null;
  return (
    <div className="no-print stack">
      {p.given_back.length > 0 && (
        <Table label="Given back by the partner" rows={p.given_back} rowKey={(b) => b.id} columns={[
          { name: 'Time', cell: (b) => <span className="whole">{fullTime(b.at)}</span> },
          { name: 'Reference', cell: (b) => <span className="num">{b.reference}</span> },
          { name: 'Why', cell: (b) => <>{b.reason}<small>, {b.by ?? 'the partner said it'}</small></> },
          { name: 'Amount', right: true, cell: (b) => money({ currency: p.cost.currency, amount: b.amount }) },
        ]} />
      )}
      {!p.waits && !isNothing(left) && makes(right) && (open
        ? <Bring key={p.version} of={p} left={left} done={() => { setOpen(false); again(); }} close={() => setOpen(false)} />
        : <div><Button onClick={() => setOpen(true)}>Write down money that came back</Button></div>)}
    </div>
  );
}

function Bring({ of: p, left, done, close }: { of: Payment; left: string; done: () => void; close: () => void }) {
  const { f, set } = useForm({ amount: left, reference: '', reason: '' }, right, p.id);
  const saving = useSaving(right, p.id);
  return (
    <Form title="Money that came back" right={right} saving={saving} fields={['amount', 'reference', 'reason']} onCancel={close} onSave={async () => {
      for (const field of ['amount', 'reference', 'reason'] as const) if (!f[field].trim()) return saving.miss(field);
      const body = { amount: typed(f.amount), reference: f.reference.trim(), reason: f.reason };
      if (await saving.save(body, (header) => core.POST('/partner-payments/{id}/returns', { params: { path: { id: p.id }, header }, body }))) done();
    }}>
      <Fields>
        <TextField label={`Amount in ${p.cost.currency}`} required inputMode="decimal" value={f.amount} onChange={(e) => set('amount', e.target.value)} problem={saving.at('amount')} hint={`At most ${amount(left)}`} />
        <TextField label="Reference of the partner" required maxLength={60} value={f.reference} onChange={(e) => set('reference', e.target.value)} problem={saving.at('reference')} hint="It counts once" />
        <TextField label="Why it came back" required wide maxLength={300} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={saving.at('reason')} />
      </Fields>
      <Note>The client gets this amount. The fee of the payment stays as it was.</Note>
    </Form>
  );
}

/** Sends money that came from another bank back to where it came from. */
export function SendBack({ of: a, again }: { of: Arrival; again: () => void }) {
  const { makes } = useRights();
  const [open, setOpen] = useState(() => !!corrected(right));
  const left = minus(a.amount, a.returned);
  if (a.waits || isNothing(left) || !makes(right)) return null;
  return open ? <Send of={a} left={left} done={() => { setOpen(false); again(); }} close={() => setOpen(false)} /> : <div><Button onClick={() => setOpen(true)}>Send it back</Button></div>;
}

type Props = { of: Arrival; left: string; done: () => void; close: () => void };
function Send(props: Props) {
  const { id } = props.of.account;
  const account = useLoad(id, (signal) => core.GET('/accounts/{id}', { params: { path: { id } }, signal }));
  return <Loaded from={account}>{(full) => <SendForm {...props} account={full} />}</Loaded>;
}

function SendForm({ of: a, left, done, close, account }: Props & { account: Parameters<typeof useSigned>[0] }) {
  const { f, set } = useForm({ amount: left, reason: '' }, right, a.id);
  const sent = corrected(right, a.id)?.content as { signed_by?: string[] } | undefined;
  const saving = useSaving(right, a.id);
  const signed = useSigned(account, f.amount, { always: true, first: sent?.signed_by });
  return (
    <Form title="Send it back" right={right} saving={saving} fields={['amount', 'reason', 'signed_by']} onCancel={close} onSave={async () => {
      for (const field of ['amount', 'reason'] as const) if (!f[field].trim()) return saving.miss(field);
      const body = { amount: typed(f.amount), reason: f.reason, signed_by: signed.signed_by };
      if (await saving.save(body, (header) => core.POST('/partner-arrivals/{id}/returns', { params: { path: { id: a.id }, header }, body }))) done();
    }}>
      <Fields>
        <TextField label={`Amount in ${a.currency}`} required inputMode="decimal" value={f.amount} onChange={(e) => set('amount', e.target.value)} problem={saving.at('amount')} hint={`At most ${amount(left)}`} />
        <TextField label="Why" required wide maxLength={140} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={saving.at('reason')} hint="The partner reads it too" />
        {signed.field}
      </Fields>
      {saving.at('signed_by') && <Note tone="bad">{saving.at('signed_by')}</Note>}
      <Note>The money is taken from the account of the client and goes to {a.from_name}. It costs the client nothing.</Note>
    </Form>
  );
}
