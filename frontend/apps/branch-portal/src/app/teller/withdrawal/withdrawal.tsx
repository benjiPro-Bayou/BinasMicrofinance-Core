'use client';

import { useState } from 'react';
import { useRouter } from 'next/navigation';
import { CheckField, Fields, Note, SelectField, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { typed } from '@binas/staff-web/amounts';
import { useSigned } from '@binas/staff-web/accounts/people';
import { above, sum } from '@binas/staff-web/accounts/words';
import { core } from '@binas/staff-web/core';
import { doneNow, useForm, useSaving } from '@binas/staff-web/data';
import { Form } from '@binas/staff-web/parts';
import { Waiting } from '../../../shared/counter/after';
import { Room } from '../../../shared/counter/client';
import { receiptPage, usePossible } from '../../../shared/counter/data';
import { OnTheTable, Serve, type Serving } from '../../../shared/counter/serve';

const right = 'counter.withdrawal.make';
type Input = Schemas['CounterWithdrawal'];

export const Withdrawal = () => <Serve<Input> title="Withdrawal" right={right}>{(serving) => <Fill {...serving} />}</Serve>;

function Fill({ of, sent, currencies, next }: Serving<Input>) {
  const { account, orders } = of;
  const router = useRouter();
  const { f, set, setForm } = useForm({ amount: '', order_id: '', note: '' }, sent && right);
  const [seen, setSeen] = useState(false);
  const ready = orders.filter((o) => o.kind === 'withdrawal' && o.status === 'ready');
  const order = ready.find((o) => o.id === f.order_id);
  const signed = useSigned(of, f.amount, { always: true, first: sent?.signed_by });
  const possible = usePossible(account.id, true, f.amount);
  const saving = useSaving();
  const { at } = saving;
  if (saving.sent) return <Waiting sent={saving.sent} way="out" back={saving.back} next={next} />;
  const left = possible.data?.alone_left;
  const alone = possible.asked !== undefined && left !== undefined && !above(possible.asked, left);
  return (
    <div className="home">
      <Form title="Withdrawal" right={right} saving={saving} action={alone ? 'Book the withdrawal' : undefined} atOnce={alone} fields={['amount', 'note', 'seen', 'signed_by', 'order_id']} onSave={async () => {
        const body: Input = { account_id: account.id, amount: typed(f.amount), seen, note: f.note.trim() || undefined, ...(order ? { order_id: order.id } : { signed_by: signed.signed_by }) };
        if (!body.amount) return saving.miss('amount');
        let done: Schemas['CounterDone'] | undefined;
        if (await saving.save(body, async (header) => { const got = await core.POST('/counter/withdrawals', { params: { header }, body }); done = doneNow(got); return got; }) && done) router.push(`${receiptPage(done.id)}?pay=1`);
      }}>
        <Fields>
          {ready.length > 0 && <SelectField label="Signatures" value={f.order_id} onChange={(e) => { const o = ready.find((x) => x.id === e.target.value); setForm((now) => ({ ...now, order_id: e.target.value, amount: o?.amount ?? now.amount })); }} problem={at('order_id')}
            options={[{ value: '', name: 'They sign now' }, ...ready.map((o) => ({ value: o.id, name: `Signed before: ${sum(account.currency, o.amount)}` }))]} />}
          <TextField label={`Amount in ${account.currency}`} required inputMode="decimal" autoComplete="off" value={f.amount} readOnly={!!order} onChange={(e) => set('amount', e.target.value)} problem={at('amount')} />
          <TextField label="Note" maxLength={300} value={f.note} onChange={(e) => set('note', e.target.value)} problem={at('note')} />
        </Fields>
        {!order && signed.field}
        {at('signed_by') && <Note tone="bad">{at('signed_by')}</Note>}
        <CheckField label="I compared the ID paper, the photo and the signature" checked={seen} onChange={(e) => setSeen(e.target.checked)} />
        {at('seen') && <span className="field-problem" role="alert">{at('seen')}</span>}
        {possible.asked !== undefined && left !== undefined && (alone
          ? <Note tone="good">This is a small withdrawal, so nobody has to check it. Your supervisor reads it in the list of the day.</Note>
          : <Note tone="wait">A second person must approve this before you pay.</Note>)}
      </Form>
      <div className="stack">
        <Room of={possible} cash currency={account.currency} />
        <OnTheTable out currency={account.currency} sum={typed(f.amount)} currencies={currencies} />
      </div>
    </div>
  );
}
