'use client';

import { useEffect, useState, type ReactNode } from 'react';
import { Button, Card, Chip, Fields, Note, SelectField, Table, TextField } from '@binas/ui-web';
import { isNothing, money } from '../amounts';
import { core } from '../core';
import { corrected } from '../correcting';
import { useForm, useFresh, useLoad, useSaving } from '../data';
import { useLook } from '../look';
import { useRights } from '../me';
import { Form, fullDay, fullTime, SentForApproval } from '../parts';
import { states, steps, why, type Payment } from './words';

const deciding = 'payments.payment.decide';

export function usePayment(id: string) {
  const one = useLoad(`partner payment ${id}`, (signal) => core.GET('/partner-payments/{id}', { params: { path: { id } }, signal }));
  const { again, data } = one;
  useFresh(again);
  // The partner usually answers within seconds, so the page looks again until then.
  useEffect(() => {
    if (data?.state !== 'approved' && data?.state !== 'sending') return;
    const wait = setTimeout(again, 1500);
    return () => clearTimeout(wait);
  }, [data, again]);
  return one;
}

/** One payment to another bank, on the screen and on paper. */
export function PaymentReceipt({ of: p }: { of: Payment }) {
  const look = useLook();
  const [state, tone] = states[p.state];
  const num = (text: string) => <span className="num">{text}</span>;
  const sum = (amount: string) => num(money({ currency: p.cost.currency, amount }));
  const b = p.bill;
  const to: [string, ReactNode][] = b ? [
    ['Biller', p.bank.name], ['Number there', num(p.number)], ...(p.name === p.bank.name ? [] : [['Name on the bill', p.name] as [string, ReactNode]]), ...(b.reference ? [['Bill', num(b.reference)] as [string, ReactNode]] : []), ...(b.period ? [['For', b.period] as [string, ReactNode]] : []),
    ...(b.due_on ? [['Due', fullDay(b.due_on)] as [string, ReactNode]] : []), ...(isNothing(b.late_charge) ? [] : [['Charge for a late bill, in the amount', sum(b.late_charge)] as [string, ReactNode]]), ...(b.filled_in ?? []).map((x): [string, ReactNode] => [x.name, x.value]),
  ] : [['To', `${p.name}, ${p.bank.name}`], p.alias ? ['Alias', p.alias] : ['Account there', num(p.number)]];
  const rows: [string, ReactNode][] = [
    ['Reference', <strong key="r" className="num">{p.reference}</strong>], ...(p.partner_reference ? [['Reference of the partner', num(p.partner_reference)] as [string, ReactNode]] : []),
    ...to, ...(p.account ? [['From', p.account.name], ['Account here', num(p.account.number)]] as [string, ReactNode][] : [['Paid in cash by', p.visitor?.name], ['Receipt', num(p.visitor?.receipt ?? '')]] as [string, ReactNode][]),
    [b ? 'For the biller' : 'Arrives', sum(p.cost.arrives)], ['Fee', sum(p.cost.fee)], ['Tax', sum(p.cost.tax)], [p.account ? 'Taken from the account' : 'Cash taken', sum(p.cost.total)], ['Time', fullTime(p.at)], ['Branch', p.office.name], ...(isNothing(p.returned) ? [] : [['Came back later', sum(p.returned)] as [string, ReactNode]]), ...(p.note ? [['What for', p.note] as [string, ReactNode]] : []),
  ];
  return (
    <Card title={look.name} right={<Chip tone={tone}>{state}</Chip>}>
      <p className="figure"><strong className="num">{money(p.cost)}</strong></p>
      {b?.code && <p className="figure">Code <strong className="num">{b.code}</strong></p>}
      {p.state === 'paid' && b?.wants_code && !b.code && <Note tone="wait">The biller took the money but sent no code. Ask the biller for it with the reference.</Note>}
      {p.arrival && <Note>This sends money back that came from there.</Note>}
      {p.state === 'unknown' && <Note tone="wait">The partner gave no clear answer, so the money is on hold. {p.ask_at ? 'We ask the partner again by ourselves.' : 'Somebody has to call the partner.'} Do not send the payment again.</Note>}
      {p.state === 'failed' && <Note tone="bad">{p.why ?? 'It did not arrive'}. {p.account ? 'The money is back in the account.' : isNothing(p.visitor?.to_fetch ?? '0') ? 'The cash was given back.' : 'The payer can fetch the cash with the fee in any branch, with this receipt and the ID.'}</Note>}
      {p.visitor && (p.state === 'approved' || p.state === 'sending' || p.state === 'unknown') && <Note tone="wait">This is being checked. It is not paid yet. The payer gets the final answer by SMS.</Note>}
      <Table label="Payment" rows={rows} rowKey={(x) => x[0]} columns={[{ name: 'What', cell: (x) => x[0] }, { name: 'Value', cell: (x) => x[1] }]} />
    </Card>
  );
}

/** What happened to a payment, and for staff the answer that the partner gave on the phone. */
export function PaymentStory({ of: p, again }: { of: Payment; again: () => void }) {
  const { makes } = useRights();
  const [open, setOpen] = useState(() => !!corrected(deciding));
  return (
    <div className="no-print stack">
      <Table label="What happened" rows={p.steps} rowKey={(s) => `${s.at} ${s.what}`} columns={[
        { name: 'Time', cell: (s) => <span className="whole">{fullTime(s.at)}</span> },
        { name: 'What', cell: (s) => <>{steps[s.what]}{s.about && <small>. {why(s.about)}</small>}</> },
        { name: 'Partner', cell: (s) => s.partner },
      ]} />
      {p.waits ? <Note tone="wait"><SentForApproval of={p.waits} /></Note> : p.state === 'unknown' && makes(deciding) && (
        open ? <Decide key={p.version} of={p} done={() => { setOpen(false); again(); }} close={() => setOpen(false)} /> : <div><Button onClick={() => setOpen(true)}>Write down what the partner said</Button></div>
      )}
    </div>
  );
}

function Decide({ of: p, done, close }: { of: Payment; done: () => void; close: () => void }) {
  const { f, set } = useForm({ result: '', partner_reference: '', reason: '' }, deciding, p.id);
  const saving = useSaving(deciding, p.id);
  return (
    <Form title="What the partner said" right={deciding} saving={saving} fields={['result', 'partner_reference', 'reason']} onCancel={close} onSave={async () => {
      if (!f.result) return saving.miss('result');
      if (!f.reason.trim()) return saving.miss('reason');
      const body = { version: p.version, result: f.result as 'paid' | 'failed', partner_reference: f.partner_reference.trim() || undefined, reason: f.reason };
      if (await saving.save(body, (header) => core.POST('/partner-payments/{id}/answer', { params: { path: { id: p.id }, header }, body }))) done();
    }}>
      <Fields>
        <SelectField label="What became of it" required value={f.result} onChange={(e) => set('result', e.target.value)} problem={saving.at('result')} options={[{ value: '', name: 'Choose' }, { value: 'paid', name: 'It was paid' }, { value: 'failed', name: 'It was not paid, the money goes back' }]} />
        <TextField label="Reference of the partner" maxLength={60} value={f.partner_reference} onChange={(e) => set('partner_reference', e.target.value)} problem={saving.at('partner_reference')} />
        <TextField label="Who said it, and how" required wide maxLength={300} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={saving.at('reason')} hint="For example: letter of 24 Dec from the help desk" />
      </Fields>
      <Note>Only write that it was not paid when the partner has confirmed it. If it arrives later all the same, the money went out twice.</Note>
    </Form>
  );
}
