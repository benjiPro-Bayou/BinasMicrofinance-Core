'use client';

import Link from 'next/link';
import { useEffect, useState } from 'react';
import { CheckField, Details, Fields, Note, SelectField, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount, typed } from '@binas/staff-web/amounts';
import { above, homeOf } from '@binas/staff-web/accounts/words';
import { core } from '@binas/staff-web/core';
import { useCalm, useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { Form, fullDay, Loaded } from '@binas/staff-web/parts';
import { useSigned } from '@binas/staff-web/accounts/people';
import type { Known } from './loan';
import { zero } from '@binas/staff-web/loans/parts';
import { duties as names, PaymentResult } from '@binas/staff-web/loans/payment';
import { extras, read, some } from '@binas/staff-web/loans/words';

export type Preview = Schemas['LoanPaymentPreview'];
export type Signed = { ids?: string[]; missing: boolean };
export const nobody: Signed = { missing: true };

export const usePreview = (id: string) => useLoad(`payment of ${id}`, (signal) => core.GET('/loans/{id}/payment', { params: { path: { id } }, signal }));

/** Who signed, for an account with several people. It is read when an account is chosen. */
export function Signers({ id, sum, onChange }: { id: string; sum: string; onChange: (s: Signed) => void }) {
  const account = useLoad(`account ${id}`, (signal) => core.GET('/accounts/{id}', { params: { path: { id } }, signal }));
  return <Loaded from={account}>{(of) => <SignersOf account={of} sum={sum} onChange={onChange} />}</Loaded>;
}

function SignersOf({ account, sum, onChange }: { account: Schemas['AccountFull']; sum: string; onChange: (s: Signed) => void }) {
  const { field, signed_by, missing } = useSigned(account, sum);
  const all = signed_by?.join(' ');
  useEffect(() => onChange({ ids: all === undefined ? undefined : all.split(' ').filter(Boolean), missing }), [all, missing, onChange]);
  return field;
}

export function AccountChoice({ p, value, onChange, problem, label = 'Savings account' }: { p: Preview; value: string; onChange: (id: string) => void; problem?: string; label?: string }) {
  return <SelectField label={label} required value={value} onChange={(e) => onChange(e.target.value)} problem={problem} options={[{ value: '', name: 'Choose' }, ...p.accounts.map((a) => ({ value: a.id, name: `${a.number}, ${a.owner}, ${amount(a.available)}` }))]} />;
}

export const usual = (p: Preview, id?: string) => p.accounts.find((a) => a.id === id)?.id ?? p.accounts[0]?.id ?? '';
export const NoAccount = ({ currency }: { currency: string }) => <Note tone="wait">Nobody of this loan has an active savings account in {currency}. <Link href="/back-office/savings/new">Open one</Link></Note>;

/** A payment from savings. What it does is shown before it is sent. */
export function PayLoan(known: Known) {
  const p = usePreview(known.a.loan.id);
  return <Loaded from={p}>{(now) => (now.accounts.length ? <PayForm {...known} p={now} /> : <NoAccount currency={known.a.loan.currency} />)}</Loaded>;
}

function PayForm({ a, done, p }: Known & { p: Preview }) {
  const right = 'loans.payment.make';
  const id = a.loan.id;
  const due = p.due.total;
  const { f, set, setForm } = useForm({ what: 'pay' as Schemas['LoanPaymentWhat'], on: p.on, amount: zero(due) ? '' : due, account_id: usual(p, a.account?.id), extra: '', note: '' }, right);
  const [signed, setSigned] = useState<Signed>(nobody);
  const saving = useSaving();
  const closes = f.what === 'close';
  const calm = useCalm(JSON.stringify([f.on, f.what, closes ? '' : typed(f.amount), f.extra]));
  const [on, what, sum, extra] = JSON.parse(calm) as [string, Schemas['LoanPaymentWhat'], string, string];
  const good = /^\d+(\.\d+)?$/.test(sum) && !zero(sum);
  const then = useLoad(`payment of ${id} ${calm}`, (signal) => core.GET('/loans/{id}/payment', { params: { path: { id }, query: { on: on || undefined, what, amount: what === 'pay' && good ? sum : undefined, extra: (extra || undefined) as Schemas['LoanExtra'] | undefined } }, signal }));
  const last = closes ? then.data?.close : f.amount;
  return (
    <Form title="Pay from savings" right={right} saving={saving} wrong={signed.missing || (closes && !last)} fields={['on', 'amount', 'account_id', 'signed_by', 'extra', 'note']} onSave={async () => {
      const body = { version: a.version, what: f.what, on: f.on, amount: typed(last ?? ''), account_id: f.account_id, extra: closes ? undefined : (f.extra || undefined) as Schemas['LoanExtra'] | undefined, signed_by: signed.ids, note: f.note.trim() || undefined };
      if (await saving.save({ id, ...body }, (header) => core.POST('/loans/{id}/payments', { params: { path: { id }, header }, body }))) done();
    }}>
      <Details items={[['Due now', <strong key="due">{amount(due)}</strong>], ...(zero(p.held) ? [] : [['Paid ahead', amount(p.held)] as [string, string]]), ...(p.close ? [['To end the loan today', amount(p.close)] as [string, string]] : [])]} />
      <Fields>
        <SelectField label="What to pay" value={f.what} onChange={(e) => set('what', e.target.value as 'pay')} options={[{ value: 'pay', name: 'An amount' }, { value: 'close', name: 'Everything, the loan ends' }]} />
        {closes ? <TextField label="Amount" readOnly value={last ? amount(last) : ''} problem={saving.at('amount')} />
          : <TextField label="Amount" required inputMode="decimal" autoComplete="off" value={f.amount} onChange={(e) => set('amount', e.target.value)} problem={saving.at('amount')} />}
        <TextField label="Counts from" type="date" required max={p.on} value={f.on} onChange={(e) => set('on', e.target.value)} problem={saving.at('on')} hint="An earlier day when the client was here in time" />
        <AccountChoice p={p} value={f.account_id} onChange={(account_id) => { setSigned(nobody); setForm((now) => ({ ...now, account_id })); }} problem={saving.at('account_id')} />
        {!closes && <SelectField label="More than what is due" value={f.extra} onChange={(e) => set('extra', e.target.value)} problem={saving.at('extra')} options={[{ value: '', name: `As the product says: ${extras[p.extra].toLowerCase()}` }, ...Object.entries(extras).filter(([key]) => key !== p.extra).map(([value, name]) => ({ value, name }))]} />}
        <TextField label="Note" maxLength={200} value={f.note} onChange={(e) => set('note', e.target.value)} problem={saving.at('note')} />
      </Fields>
      {f.account_id && <Signers key={f.account_id} id={f.account_id} sum={typed(last ?? '')} onChange={setSigned} />}
      {then.data?.problem ? <Note tone="bad">{read(then.data.problem)}{/[.?!]$/.test(then.data.problem) ? '' : '.'}</Note> : then.data?.result && <PaymentResult r={then.data.result} saves={closes ? then.data.close_saves : undefined} fee={closes ? then.data.close_fee : undefined} />}
    </Form>
  );
}

/** Goodwill of the institution, or a waiver of what is due. */
export function Relieve({ a, done }: Known) {
  const right = 'loans.payment.relieve';
  const id = a.loan.id;
  const now = usePreview(id);
  const { f, set } = useForm({ what: 'waive' as Schemas['LoanReliefInput']['what'], amount: '', interest: '', fees: '', penalties: '', tax: '', reason: '' }, right);
  const saving = useSaving();
  const waives = f.what === 'waive';
  const sum = (text: string) => typed(text) || undefined;
  return (
    <Loaded from={now}>{(p) => {
      const can = names.filter(([key]) => key !== 'principal' && !zero(p.due[key])) as unknown as ['penalties' | 'fees' | 'tax' | 'interest', string][];
      return (
        <Form title="Help the client" right={right} saving={saving} wrong={waives && !can.length} fields={['amount', 'interest', 'fees', 'penalties', 'tax', 'reason']} onSave={async () => {
          const body = { version: a.version, what: f.what, reason: f.reason.trim(), ...(waives ? { interest: sum(f.interest), fees: sum(f.fees), penalties: sum(f.penalties), tax: sum(f.tax) } : { amount: sum(f.amount) }) };
          if (await saving.save({ id, ...body }, (header) => core.POST('/loans/{id}/reliefs', { params: { path: { id }, header }, body }))) done();
        }}>
          <Note>{waives ? (can.length ? 'What is due now is not asked any more. It is no income then.' : 'No interest, fee or penalty is due now, so there is nothing to let go of.') : 'The institution pays for the client. It is a cost of the institution.'}</Note>
          <Fields>
            <SelectField label="How" value={f.what} onChange={(e) => set('what', e.target.value as 'waive')} options={[{ value: 'waive', name: 'Let go of what is due' }, { value: 'goodwill', name: 'Pay for the client' }]} />
            {waives ? can.map(([key, name]) => <TextField key={key} label={name} inputMode="decimal" autoComplete="off" value={f[key]} onChange={(e) => set(key, e.target.value)} problem={saving.at(key)} hint={`Due: ${amount(p.due[key])}`} />)
              : <TextField label="Amount" required inputMode="decimal" autoComplete="off" value={f.amount} onChange={(e) => set('amount', e.target.value)} problem={saving.at('amount')} hint={`Due: ${amount(p.due.total)}`} />}
            <TextField label="Reason" required maxLength={200} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={saving.at('reason')} />
          </Fields>
        </Form>
      );
    }}</Loaded>
  );
}

/** A fee or a penalty that no rule adds, such as the cost of a court. */
export function Charge({ a, done }: Known) {
  const right = 'loans.payment.charge';
  const id = a.loan.id;
  const { f, set } = useForm({ what: 'fee' as Schemas['LoanChargeInput']['what'], amount: '', reason: '' }, right);
  const saving = useSaving();
  return (
    <Form title="Add a charge" right={right} saving={saving} fields={['amount', 'reason']} onSave={async () => {
      const body = { version: a.version, what: f.what, amount: typed(f.amount), reason: f.reason.trim() };
      if (await saving.save({ id, ...body }, (header) => core.POST('/loans/{id}/charges', { params: { path: { id }, header }, body }))) done();
    }}>
      <Note>The client owes it from today on, and the next payment pays it. No tax comes on top.</Note>
      <Fields>
        <SelectField label="What" value={f.what} onChange={(e) => set('what', e.target.value as 'fee')} options={[{ value: 'fee', name: 'A fee' }, { value: 'penalty', name: 'A penalty' }]} />
        <TextField label="Amount" required inputMode="decimal" autoComplete="off" value={f.amount} onChange={(e) => set('amount', e.target.value)} problem={saving.at('amount')} hint={a.loan.currency} />
        <TextField label="Reason" required maxLength={200} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={saving.at('reason')} />
      </Fields>
    </Form>
  );
}

/** Money of the client that the loan did not need goes back. */
export function Refund(known: Known) {
  const p = usePreview(known.a.loan.id);
  return <Loaded from={p}>{(now) => (now.accounts.length ? <RefundForm {...known} p={now} /> : <NoAccount currency={known.a.loan.currency} />)}</Loaded>;
}

function RefundForm({ a, done, p }: Known & { p: Preview }) {
  const right = 'loans.payment.refund';
  const id = a.loan.id;
  const { f, set } = useForm({ amount: p.held, account_id: usual(p, a.account?.id), reason: '' }, right);
  const saving = useSaving();
  return (
    <Form title="Give money back" right={right} saving={saving} fields={['amount', 'account_id', 'reason']} onSave={async () => {
      const body = { version: a.version, amount: typed(f.amount), account_id: f.account_id, reason: f.reason.trim() };
      if (await saving.save({ id, ...body }, (header) => core.POST('/loans/{id}/refunds', { params: { path: { id }, header }, body }))) done();
    }}>
      <Note>{a.loan.currency} {amount(p.held)} of the client is here{a.loan.status === 'active' ? ' and waits for the next payment' : ', more than the loan needed'}.</Note>
      <Fields>
        <TextField label="Amount" required inputMode="decimal" autoComplete="off" value={f.amount} onChange={(e) => set('amount', e.target.value)} problem={saving.at('amount')} />
        <AccountChoice label="Into the savings account" p={p} value={f.account_id} onChange={(v) => set('account_id', v)} problem={saving.at('account_id')} />
        <TextField label="Reason" required maxLength={200} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={saving.at('reason')} />
      </Fields>
    </Form>
  );
}

/** From which account the loan is paid, and whether by itself. */
export function HowPaid(known: Known) {
  const p = usePreview(known.a.loan.id);
  return <Loaded from={p}>{(now) => (now.accounts.length ? <HowPaidForm {...known} p={now} /> : <NoAccount currency={known.a.loan.currency} />)}</Loaded>;
}

function HowPaidForm({ a, done, p }: Known & { p: Preview }) {
  const right = 'loans.account.paying';
  const id = a.loan.id;
  const { f, set } = useForm({ account_id: usual(p, a.account?.id), automatic: a.automatic }, right);
  const [signed, setSigned] = useState<Signed>(nobody);
  const saving = useSaving();
  const next = a.plan.map((x) => x.open).reduce((most, x) => (above(x, most) ? x : most), '0');
  return (
    <Form title="How the loan is paid" right={right} saving={saving} wrong={f.automatic && signed.missing} fields={['account_id', 'signed_by']} onSave={async () => {
      const body = { version: a.version, account_id: f.account_id, automatic: f.automatic, signed_by: f.automatic ? signed.ids : undefined };
      if (await saving.save({ id, ...body }, (header) => core.PUT('/loans/{id}/paying', { params: { path: { id }, header }, body }))) done();
    }}>
      <Fields><AccountChoice p={p} value={f.account_id} onChange={(v) => { setSigned(nobody); set('account_id', v); }} problem={saving.at('account_id')} /></Fields>
      <CheckField label="Take each payment from this account on its day" checked={f.automatic} onChange={(e) => set('automatic', e.target.checked)} />
      <Note>{f.automatic ? 'The client agreed to this. With too little money a part is taken, and the rest on the next days.' : 'Each payment needs somebody who books it.'} {a.account && <>Now: <Link className="num" href={`${homeOf('savings')}/${a.account.id}`}>{a.account.name}</Link>, {a.automatic ? 'by itself' : 'not by itself'}.</>}</Note>
      {f.automatic && f.account_id && <Signers key={f.account_id} id={f.account_id} sum={next} onChange={setSigned} />}
    </Form>
  );
}
