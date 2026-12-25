'use client';

import Link from 'next/link';
import { Card, Chip, Details, Fields, Note, PageHead, Pills, SelectField, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { money } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { useFresh, useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { Form, fullDay, Loaded, SentForApproval } from '@binas/staff-web/parts';
import { chequeStates, receiptPage } from '../../../../shared/counter/data';

const right = 'counter.cheque.end';
type One = Schemas['Cheque'];

export function Cheque({ id }: { id: string }) {
  const cheque = useLoad(`cheque ${id}`, (signal) => core.GET('/cheques/{id}', { params: { path: { id } }, signal }));
  useFresh(cheque.again);
  return (
    <>
      <PageHead title="Cheque" crumb={<Link href="/teller/returned-cheques">Returned cheques</Link>} />
      <Loaded from={cheque}>{(c) => (
        <>
          <Card title={`${c.number}, ${c.bank}`} right={<Chip tone={chequeStates[c.state][1]}>{chequeStates[c.state][0]}</Chip>}>
            <Details items={[
              ['Client', c.account.name], ['Account', <span key="n" className="num">{c.account.number}</span>], ['Amount', <span key="a" className="num">{money(c)}</span>], ['Paid in', fullDay(c.day)], ['Office', c.office.name],
              ['Receipt', <Link key="r" className="num" href={receiptPage(c.id)}>{c.receipt}</Link>],
              ...(c.ended_on ? [['The bank answered', fullDay(c.ended_on)] as [string, string]] : []), ...(c.reason ? [['Reason', c.reason] as [string, string]] : []), ...(c.charge ? [['Charge', c.charge] as [string, string]] : []),
            ]} />
          </Card>
          {c.state === 'waiting' && (c.waits ? <Note tone="wait"><SentForApproval of={c.waits} /></Note> : <End of={c} done={cheque.again} />)}
        </>
      )}</Loaded>
    </>
  );
}

function End({ of: c, done }: { of: One; done: () => void }) {
  const { f, set } = useForm({ state: 'returned' as Schemas['ChequeEnd']['state'], reason: '', charge_id: '' }, right, c.id);
  const account = useLoad(`charges ${c.account.id}`, (signal) => core.GET('/accounts/{id}', { params: { path: { id: c.account.id } }, signal }));
  const charges = account.data?.rules.charges ?? [];
  const saving = useSaving(undefined, c.id);
  const { at } = saving;
  const back = f.state === 'returned';
  return (
    <Form title="What the bank answered" right={right} saving={saving} fields={['reason', 'charge_id']} onSave={async () => {
      const body: Schemas['ChequeEnd'] = back ? { state: f.state, reason: f.reason.trim() || undefined, charge_id: f.charge_id || undefined } : { state: f.state };
      if (back && !body.reason) return saving.miss('reason');
      if (await saving.save({ id: c.id, ...body }, (header) => core.PUT('/cheques/{id}/end', { params: { path: { id: c.id }, header }, body }))) done();
    }}>
      <Pills label="What the bank answered" value={f.state} onChange={(v) => set('state', v)} options={[{ value: 'returned', name: 'It came back' }, { value: 'paid', name: 'It was paid' }]} />
      {back ? (
        <>
          <Fields>
            <TextField label="Why it came back" required maxLength={300} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={at('reason')} hint="For example: no money on it, or the signature" />
            {charges.length > 0 && <SelectField label="Charge for the client" value={f.charge_id} onChange={(e) => set('charge_id', e.target.value)} problem={at('charge_id')} options={[{ value: '', name: 'None' }, ...charges.map((x) => ({ value: x.id, name: x.name }))]} />}
          </Fields>
          <Note>{money(c)} goes out of the account again.</Note>
        </>
      ) : <Note tone="good">The client can use the {money(c)} after the approval.</Note>}
    </Form>
  );
}
