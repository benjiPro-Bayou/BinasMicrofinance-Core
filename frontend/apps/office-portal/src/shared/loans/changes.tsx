'use client';

import { useState } from 'react';
import { CheckField, Details, Fields, Note, SelectField, Table, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount, typed } from '@binas/staff-web/amounts';
import { FilesField, type FileFacts } from '@binas/staff-web/clients/files';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { useCalm, useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { Form, fullDay, Loaded } from '@binas/staff-web/parts';
import type { Known } from './loan';
import { zero } from '@binas/staff-web/loans/parts';
import { AccountChoice, NoAccount, nobody, Signers, usePreview, usual, type Preview, type Signed } from './payments';
import { loanUnits, read, some } from '@binas/staff-web/loans/words';

type Figures = Schemas['LoanPlanFigures'];
const digits = (text: string) => text.replace(/\D/g, '').slice(0, 3);

/** New days, another rate or more time. The plan of now and the new one stand side by side before it is sent. */
export function NewTerms({ a, done }: Known) {
  const right = 'loans.change.make';
  const id = a.loan.id;
  const left = a.payments - a.paid_payments;
  const { f, set } = useForm({ count: String(left), first_on: a.loan.next_on ?? '', rate: '', every: String(a.every), grace: '', everything: true, reason: '' }, right);
  const [files, setFiles] = useState<FileFacts[]>(() => corrected(right)?.files ?? []);
  const saving = useSaving();
  const terms = { count: Number(f.count) || 0, first_on: f.first_on, rate: typed(f.rate) || undefined, every: Number(f.every) || undefined, grace: f.grace === '' ? undefined : Number(f.grace), everything: f.everything };
  const asked = JSON.parse(useCalm(JSON.stringify(terms))) as typeof terms;
  const good = asked.count > 0 && !!asked.first_on && (!asked.rate || /^\d+(\.\d+)?$/.test(asked.rate));
  const then = useLoad(`terms of ${id} ${JSON.stringify(asked)}`, async (signal): Promise<{ data?: Schemas['LoanTermsPreview']; error?: unknown }> => (good ? core.GET('/loans/{id}/terms', { params: { path: { id }, query: asked }, signal }) : {}));
  const late = !zero(a.loan.late);
  return (
    <Form title="New terms" right={right} saving={saving} fields={['count', 'first_on', 'rate', 'every', 'grace', 'reason', 'files']} onSave={async () => {
      const body = { version: a.version, ...terms, reason: f.reason.trim(), files: files.map((x) => x.id) };
      if (await saving.save({ id, ...body }, (header) => core.POST('/loans/{id}/terms', { params: { path: { id }, header }, body }))) done();
    }}>
      <Note>The loan stays the same and keeps its history{a.loan.group_days ? `. Its ${some(a.loan.group_days, 'late day')} count for the risk group until it is paid well again` : ''}. The client gets a message.</Note>
      <Fields>
        <TextField label="Payments from now on" required inputMode="numeric" autoComplete="off" value={f.count} onChange={(e) => set('count', digits(e.target.value))} problem={saving.at('count')} hint={`Now: ${left}`} />
        <TextField label="Next payment" type="date" required value={f.first_on} onChange={(e) => set('first_on', e.target.value)} problem={saving.at('first_on')} />
        <TextField label={`Every how many ${loanUnits[a.unit][1]}`} required inputMode="numeric" autoComplete="off" value={f.every} onChange={(e) => set('every', digits(e.target.value))} problem={saving.at('every')} />
        <TextField label="Interest % a year" inputMode="decimal" autoComplete="off" value={f.rate} onChange={(e) => set('rate', e.target.value)} problem={saving.at('rate')} hint={`Empty: ${a.rate}, as now`} />
        <TextField label="First payments with interest only" inputMode="numeric" autoComplete="off" value={f.grace} onChange={(e) => set('grace', digits(e.target.value))} problem={saving.at('grace')} hint="Empty: as the product says" />
        <TextField label="Reason" required maxLength={200} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={saving.at('reason')} />
        <FilesField label="What the client signed" value={files} onChange={setFiles} problem={saving.at('files')} hint="A photo or a PDF" />
      </Fields>
      <CheckField label={late ? 'What is late goes into the new plan' : 'The interest until today goes into the new plan'} checked={f.everything} onChange={(e) => set('everything', e.target.checked)} />
      {late && !f.everything && <Note tone="wait">{a.loan.currency} {amount(a.loan.late)} stays late beside the new payments.</Note>}
      {then.data?.problem ? <Note tone="bad">{read(then.data.problem)}.</Note> : then.data?.then && <Compared now={then.data.now} then={then.data.then} moved={then.data.moved} plan={then.data.plan} />}
    </Form>
  );
}

function Compared({ now, then, moved, plan }: { now: Figures; then: Figures; moved?: string; plan: Schemas['LoanSchedulePayment'][] }) {
  const rows: { name: string; cell: (f: Figures) => string }[] = [
    { name: 'Payments', cell: (f) => String(f.payments) }, { name: 'Next payment', cell: (f) => (f.next_on ? `${amount(f.next_amount ?? '0')} on ${fullDay(f.next_on)}` : '') }, { name: 'Last payment', cell: (f) => (f.last_on ? fullDay(f.last_on) : '') },
    { name: 'Interest of the whole loan', cell: (f) => amount(f.interest) }, { name: 'Still to pay', cell: (f) => amount(f.open) },
  ];
  return (
    <section aria-label="What the new terms do" className="stack">
      <Table label="Now and then" rows={rows} rowKey={(r) => r.name} columns={[{ name: '', cell: (r) => r.name }, { name: 'Now', right: true, cell: (r) => r.cell(now) }, { name: 'New', right: true, cell: (r) => <strong>{r.cell(then)}</strong> }]} />
      {moved && !zero(moved) && <Details items={[['Due until now, goes into the new plan', amount(moved)]]} />}
      <details>
        <summary>All new payments</summary>
        <Table label="New payments" rows={plan} rowKey={(p) => String(p.number)} columns={[{ name: 'Due', cell: (p) => fullDay(p.due) }, { name: 'Principal', right: true, cell: (p) => amount(p.amounts.principal) }, { name: 'Interest', right: true, cell: (p) => amount(p.amounts.interest) }, { name: 'Payment', right: true, cell: (p) => amount(p.open) }]} />
      </details>
    </section>
  );
}

type Loss = Schemas['LoanLossInput']['what'];
const losses: Record<Loss, [name: string, says: string]> = {
  charge_off: ['Charge it off', 'Nobody expects this loan back. From now on its interest is income only when it is paid. For the client nothing changes.'],
  resume: ['It is a good loan again', 'Its interest is income again from day to day.'],
  write_off: ['Write it off', 'The loan leaves the books, and what is open is a loss. The client still owes it. What comes later is booked as recovered. This cannot be taken back.'],
  sale: ['It was sold', 'Somebody else owns the loan now. What the price does not cover is a loss. This cannot be taken back.'],
};

/** A loan that is not paid as agreed: charged off, written off or sold. */
export function Lose({ a, done }: Known) {
  const right = 'loans.loss.make';
  const id = a.loan.id;
  const can = (Object.keys(losses) as Loss[]).filter((x) => x !== (a.charged_off_on ? 'charge_off' : 'resume'));
  const { f, set } = useForm({ what: can[0]!, price: '', buyer: '', reason: '' }, right);
  const [files, setFiles] = useState<FileFacts[]>(() => corrected(right)?.files ?? []);
  const saving = useSaving();
  const sold = f.what === 'sale';
  return (
    <Form title="Loss or sale" right={right} saving={saving} fields={['what', 'price', 'buyer', 'reason', 'files']} onSave={async () => {
      const body = { version: a.version, what: f.what, reason: f.reason.trim(), files: files.map((x) => x.id), ...(sold ? { price: typed(f.price), buyer: f.buyer.trim() } : {}) };
      if (await saving.save({ id, ...body }, (header) => core.POST('/loans/{id}/loss', { params: { path: { id }, header }, body }))) done();
    }}>
      <Fields>
        <SelectField label="What happens" value={f.what} onChange={(e) => set('what', e.target.value as Loss)} problem={saving.at('what')} options={can.map((value) => ({ value, name: losses[value][0] }))} />
        {sold && <TextField label="Price" required inputMode="decimal" autoComplete="off" value={f.price} onChange={(e) => set('price', e.target.value)} problem={saving.at('price')} hint={`Balance: ${amount(a.loan.balance)}`} />}
        {sold && <TextField label="Buyer" required maxLength={120} value={f.buyer} onChange={(e) => set('buyer', e.target.value)} problem={saving.at('buyer')} />}
        <TextField label="Reason" required maxLength={200} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={saving.at('reason')} />
        <FilesField label="Papers" value={files} onChange={setFiles} problem={saving.at('files')} />
      </Fields>
      <Note tone={f.what === 'write_off' || sold ? 'wait' : undefined}>{losses[f.what][1]}</Note>
    </Form>
  );
}

/** Money for a loan that was written off. */
export function Recover(known: Known) {
  const p = usePreview(known.a.loan.id);
  return <Loaded from={p}>{(now) => (now.accounts.length ? <RecoverForm {...known} p={now} /> : <NoAccount currency={known.a.loan.currency} />)}</Loaded>;
}

function RecoverForm({ a, done, p }: Known & { p: Preview }) {
  const right = 'loans.payment.make';
  const id = a.loan.id;
  const { f, set } = useForm({ amount: '', account_id: usual(p, a.account?.id), note: '' }, right);
  const [signed, setSigned] = useState<Signed>(nobody);
  const saving = useSaving();
  return (
    <Form title="Money for a lost loan" right={right} saving={saving} wrong={signed.missing} fields={['amount', 'account_id', 'signed_by', 'note']} onSave={async () => {
      const body = { version: a.version, amount: typed(f.amount), account_id: f.account_id, signed_by: signed.ids, note: f.note.trim() || undefined };
      if (await saving.save({ id, ...body }, (header) => core.POST('/loans/{id}/recoveries', { params: { path: { id }, header }, body }))) done();
    }}>
      <Fields>
        <TextField label="Amount" required inputMode="decimal" autoComplete="off" value={f.amount} onChange={(e) => set('amount', e.target.value)} problem={saving.at('amount')} hint={`Still owed: ${amount(a.claim ?? '0')}`} />
        <AccountChoice p={p} value={f.account_id} onChange={(v) => { setSigned(nobody); set('account_id', v); }} problem={saving.at('account_id')} />
        <TextField label="Note" maxLength={200} value={f.note} onChange={(e) => set('note', e.target.value)} problem={saving.at('note')} />
      </Fields>
      {f.account_id && <Signers key={f.account_id} id={f.account_id} sum={typed(f.amount)} onChange={setSigned} />}
    </Form>
  );
}
