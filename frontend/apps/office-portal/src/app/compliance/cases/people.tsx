'use client';

import { useState } from 'react';
import { Card, Fields, Note, SelectField, Table, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { useForm, useLoad, useSaving, type Header } from '@binas/staff-web/data';
import { Form, fullDay } from '@binas/staff-web/parts';
import { paymentName } from './words';

/** Gives an alert or a case to somebody else who can decide in this office. */
export function PassOn({ right, office, owner, version, send, done }: { right: string; office: string; owner?: string; version: number; send: (body: Schemas['MonitoringPass'], header: Header) => ReturnType<Parameters<ReturnType<typeof useSaving>['save']>[1]>; done: () => void }) {
  const { f, set } = useForm({ owner_id: '', note: '' }, right);
  const saving = useSaving(right);
  const people = useLoad(`compliance people ${office}`, (signal) => core.GET('/monitoring/people', { params: { query: { office } }, signal }));
  return (
    <Form right={right} saving={saving} fields={['owner_id', 'note']} onSave={async () => {
      if (!f.owner_id) return saving.miss('owner_id');
      const body = { version, owner_id: f.owner_id, note: f.note.trim() };
      if (await saving.save(body, (header) => send(body, header))) done();
    }}>
      <Fields>
        <SelectField label="Give it to" required value={f.owner_id} onChange={(e) => set('owner_id', e.target.value)} options={[{ value: '', name: 'Choose' }, ...(people.data?.items ?? []).filter((p) => p.id !== owner).map((p) => ({ value: p.id, name: p.name }))]} problem={saving.at('owner_id') ?? people.problem?.text} />
        <TextField label="Why, or a question" required wide maxLength={300} value={f.note} onChange={(e) => set('note', e.target.value)} problem={saving.at('note')} />
      </Fields>
      <p className="soft">The last day stays the same.</p>
    </Form>
  );
}

/** Writes down that the authority has a report. Somebody sent it outside of this program. */
type ReceiptOf = { right: string; version: number; today: string; send: (body: Schemas['CaseReceipt'], header: Header) => ReturnType<Parameters<ReturnType<typeof useSaving>['save']>[1]>; done: () => void };
export const Receipt = (of: ReceiptOf) => of.today && <ReceiptForm {...of} />;
function ReceiptForm({ right, version, today, send, done }: ReceiptOf) {
  const { f, set } = useForm({ sent_on: today, receipt: '' }, right);
  const saving = useSaving(right);
  return (
    <Form right={right} saving={saving} fields={['sent_on', 'receipt']} onSave={async () => {
      if (!f.sent_on) return saving.miss('sent_on');
      const body = { version, sent_on: f.sent_on, receipt: f.receipt.trim() };
      if (await saving.save(body, (header) => send(body, header))) done();
    }}>
      <Note>This program sends nothing. Send the report to the authority yourself, then write its receipt here.</Note>
      <Fields>
        <TextField label="Sent on" type="date" required value={f.sent_on} onChange={(e) => set('sent_on', e.target.value)} problem={saving.at('sent_on')} />
        <TextField label="Receipt of the authority" required maxLength={60} value={f.receipt} onChange={(e) => set('receipt', e.target.value)} problem={saving.at('receipt')} />
      </Fields>
    </Form>
  );
}

export function Payments({ of, more }: { of: Schemas['AlertPayment'][]; more: boolean }) {
  const [all, setAll] = useState(false);
  return (
    <Card title="Payments that the rule looked at">
      <Table label="Payments" rows={(all ? of : of.slice(0, 20)).map((p, n) => ({ ...p, key: String(n) }))} rowKey={(p) => p.key} empty="No payment counts any more." columns={[
        { name: 'Day', cell: (p) => fullDay(p.day) }, { name: 'Payment', cell: (p) => `${paymentName(p.kind)}${p.cash && p.kind !== 'deposit' && p.kind !== 'withdrawal' ? ', cash' : ''}` }, { name: 'Office', cell: (p) => p.office },
        { name: 'Account', cell: (p) => p.account && <span className="num">{p.account}</span> }, { name: 'Receipt', cell: (p) => p.receipt && <span className="num">{p.receipt}</span> }, { name: 'Amount', right: true, cell: (p) => amount(p.amount) },
      ]} />
      {!all && of.length > 20 && <button type="button" className="text-button" onClick={() => setAll(true)}>Show all {of.length}</button>}
      {more && <p className="soft">There are more payments than this page shows.</p>}
    </Card>
  );
}
