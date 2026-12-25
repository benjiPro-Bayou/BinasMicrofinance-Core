'use client';

import type { ReactNode } from 'react';
import { Card, Chip, Fields, Note, Table, TextField } from '@binas/ui-web';
import { money } from '../amounts';
import { core } from '../core';
import { useForm, useFresh, useLoad, useSaving } from '../data';
import { useLook } from '../look';
import { Form, fullDay, fullTime, SentForApproval } from '../parts';
import { progress, type Remittance } from './words';

export function useRemittance(id: string) {
  const one = useLoad(`remittance ${id}`, (signal) => core.GET('/remittances/{id}', { params: { path: { id } }, signal }));
  useFresh(one.again);
  return one;
}

/** One remittance, on the screen and on paper. Only the branch that took the money sees the whole reference. */
export function RemittanceReceipt({ of: r }: { of: Remittance }) {
  const look = useLook();
  const [state, tone] = progress(r);
  const num = (key: string, text: string) => <span key={key} className="num">{text}</span>;
  const rows: [string, ReactNode][] = [
    ['Reference', <strong key="ref" className="num">{r.reference}</strong>], ['Receiver', r.receiver], ...(r.phone ? [['Phone', num('p', r.phone)] as [string, ReactNode]] : []), ...(r.with_id ? [['ID paper', 'The sender gave its number'] as [string, ReactNode]] : []),
    ['Fetch it until', fullDay(r.last_day)], ['Sender', r.sender.name], ['Fee', num('f', `${r.currency} ${r.fee}`)], ['Receipt', num('r', r.receipt)], ['Sent', fullTime(r.at)], ['Branch', `${r.office.name}, ${r.teller.name}`], ...(r.note ? [['Note', r.note] as [string, ReactNode]] : []),
  ];
  const e = r.end;
  const ended: [string, ReactNode][] = e ? [
    [r.state === 'paid' ? 'Paid' : 'Given back', fullTime(e.at)], ['Branch', `${e.office.name}, ${e.teller.name}`], ['Receipt', num('e', e.receipt)],
    ...(e.name ? [['Paid to', e.name], ['ID paper', `${e.id_type}, ${e.id_number}`]] as [string, ReactNode][] : []), ...(e.reason ? [['Reason', e.reason] as [string, ReactNode]] : []), ...(e.fee_back ? [['Fee given back', num('b', `${r.currency} ${e.fee_back}`)] as [string, ReactNode]] : []),
  ] : [];
  const columns = [{ name: 'What', cell: (x: [string, ReactNode]) => x[0] }, { name: 'Value', cell: (x: [string, ReactNode]) => x[1] }];
  return (
    <Card title={look.name} right={<Chip tone={tone}>{state}</Chip>}>
      <p className="figure"><strong className="num">{money(r)}</strong></p>
      {e && <Table label="How it ended" rows={ended} rowKey={(x) => x[0]} columns={columns} />}
      <Table label="Remittance" rows={rows} rowKey={(x) => x[0]} columns={columns} />
      {r.state === 'ready' && <p className="soft">Give the reference only to the receiver. Whoever knows it and shows an ID paper with this name gets the money at every branch.</p>}
    </Card>
  );
}

/** Shows who already asked for a change, or the form for the next one. */
export const Unless = ({ of: { waits }, children }: { of: Remittance; children: ReactNode }) => (waits ? <Note tone="wait"><SentForApproval of={waits} /></Note> : children);

type Receiver = { name: string; phone: string; id_number: string };
export const receiverOf = (f: Receiver) => ({ name: f.name.trim(), phone: f.phone.trim() || undefined, id_number: f.id_number.trim() || undefined });
export const receiverFields = ['receiver.name', 'receiver.phone', 'receiver.id_number'];

export const ReceiverFields = ({ f, set, at }: { f: Receiver; set: (key: keyof Receiver, value: string) => void; at: (field: string) => string | undefined }) => (
  <>
    <TextField label="Name of the receiver" required maxLength={200} autoComplete="off" value={f.name} onChange={(e) => set('name', e.target.value)} problem={at('receiver.name')} hint="At least two names, as on the ID paper" />
    <TextField label="Phone of the receiver" maxLength={30} inputMode="tel" autoComplete="off" value={f.phone} onChange={(e) => set('phone', e.target.value)} problem={at('receiver.phone')} />
    <TextField label="ID number of the receiver" maxLength={60} autoComplete="off" value={f.id_number} onChange={(e) => set('id_number', e.target.value)} problem={at('receiver.id_number')} hint="If you know it. Then only this ID paper gets the money" />
  </>
);

export function CorrectReceiver({ of: r, done, close }: { of: Remittance; done: () => void; close: () => void }) {
  const right = 'remittances.receiver.save';
  const { f, set } = useForm({ name: r.receiver, phone: '', id_number: '', reason: '' }, right, r.id);
  const saving = useSaving(undefined, r.id);
  return (
    <Form title="Correct the receiver" right={right} saving={saving} fields={[...receiverFields, 'reason']} onCancel={close} onSave={async () => {
      const body = { version: r.version, receiver: receiverOf(f), reason: f.reason.trim() };
      if (!body.receiver.name) return saving.miss('receiver.name');
      if (await saving.save({ id: r.id, ...body }, (header) => core.PUT('/remittances/{id}/receiver', { params: { path: { id: r.id }, header }, body }))) done();
    }}>
      <Fields>
        <ReceiverFields f={f} set={set} at={saving.at} />
        <TextField label="Reason" required maxLength={300} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={saving.at('reason')} />
      </Fields>
      <Note>Write the phone and the ID number again. What is empty here is taken away.</Note>
    </Form>
  );
}
