'use client';

import { useState } from 'react';
import { useRouter } from 'next/navigation';
import { Card, CheckField, Details, Fields, Note, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { money, typed } from '@binas/staff-web/amounts';
import { sum } from '@binas/staff-web/accounts/words';
import { core } from '@binas/staff-web/core';
import { doneNow, useCalm, useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { Form, Loaded } from '@binas/staff-web/parts';
import { receiverFields, ReceiverFields, receiverOf } from '@binas/staff-web/remittances/one';
import { Waiting } from '../../../../shared/counter/after';
import { remittanceOf, remittancePage } from '../../../../shared/counter/data';
import { OnTheTable, Serve, type Serving } from '../../../../shared/counter/serve';

const right = 'remittances.sending.make';
type Input = Schemas['RemittanceSending'];

export const Send = () => <Serve<Input> title="Send money by name" crumb={['Remittance', '/teller/remittance']} right={right}>{(serving) => <Fill {...serving} />}</Serve>;

function Fill({ of: { account }, sent, currencies, next }: Serving<Input>) {
  const router = useRouter();
  const rules = useLoad('remittance rules', (signal) => core.GET('/remittance-rules', { signal }));
  const { f, set } = useForm({ amount: '', note: '' }, sent && right);
  const calm = useCalm(typed(f.amount));
  const asked = /^\d{1,15}(\.\d{1,6})?$/.test(calm) && calm === typed(f.amount) ? calm : undefined;
  const cost = useLoad(`remittance cost ${asked}`, (signal) => core.GET('/remittance-rules', { params: { query: { amount: asked } }, signal })).data?.cost;
  const [to, setTo] = useState({ name: sent?.receiver.name ?? '', phone: sent?.receiver.phone ?? '', id_number: sent?.receiver.id_number ?? '' });
  const [seen, setSeen] = useState(false);
  const saving = useSaving();
  const { at } = saving;
  if (saving.sent) return <Waiting sent={saving.sent} way="in" back={saving.back} next={next} find={remittanceOf} page={remittancePage} />;
  return (
    <Loaded from={rules}>{(r) => r.version === 0 ? <Note tone="wait">Head office has not set the amounts and the fee yet, so nothing can be sent.</Note> : (
      <div className="home">
        <Form title="Who gets it" right={right} saving={saving} fields={['amount', 'note', 'seen', ...receiverFields]} onSave={async () => {
          const body: Input = { account_id: account.id, amount: typed(f.amount), seen, receiver: receiverOf(to), note: f.note.trim() || undefined };
          if (!body.receiver.name) return saving.miss('receiver.name');
          if (!body.amount) return saving.miss('amount');
          let done: Schemas['RemittanceDone'] | undefined;
          if (await saving.save(body, async (header) => { const got = await core.POST('/remittances', { params: { header }, body }); done = doneNow(got); return got; }) && done) router.push(remittancePage(done.id));
        }}>
          <Fields>
            <ReceiverFields f={to} set={(key, value) => setTo({ ...to, [key]: value })} at={at} />
            <TextField label={`Amount in ${r.currency}`} required inputMode="decimal" autoComplete="off" value={f.amount} onChange={(e) => set('amount', e.target.value)} problem={at('amount')} hint="Without the fee" />
            <TextField label="Note" maxLength={300} value={f.note} onChange={(e) => set('note', e.target.value)} problem={at('note')} />
          </Fields>
          <CheckField label="I compared the ID paper and the photo of the sender" checked={seen} onChange={(e) => setSeen(e.target.checked)} />
          {at('seen') && <span className="field-problem" role="alert">{at('seen')}</span>}
          <p className="soft">The client brings cash. The reference for the receiver stands on the receipt, after your supervisor has approved.</p>
        </Form>
        <div className="stack">
          <Card title="To collect">
            {asked && cost ? <><p className="figure"><strong className="num">{money({ currency: r.currency, amount: cost.total })}</strong></p><Details items={[['Amount', sum(r.currency, asked)], ['Fee', sum(r.currency, cost.fee)]]} /></> : <p className="soft">Write the amount first.</p>}
          </Card>
          <OnTheTable currency={r.currency} currencies={currencies} sum={asked && cost ? cost.total : ''} />
          <Card title="Rules">
            <Details items={[['Fee', `${sum(r.currency, r.fee)} and ${r.percent}%`], ['Most for one', sum(r.currency, r.most)], ['Most in a day', sum(r.currency, r.most_day)], ['Time to fetch it', r.days === 1 ? '1 day' : `${r.days} days`]]} />
          </Card>
        </div>
      </div>
    )}</Loaded>
  );
}
