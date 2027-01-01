'use client';

import { useState } from 'react';
import { useRouter } from 'next/navigation';
import { Card, CheckField, Details, Fields, FindField, Note, Pills, SelectField, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { typed } from '@binas/staff-web/amounts';
import { useSigned } from '@binas/staff-web/accounts/people';
import { sum } from '@binas/staff-web/accounts/words';
import { core } from '@binas/staff-web/core';
import { doneNow, useForm, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form, Loaded } from '@binas/staff-web/parts';
import { AliasField, aliasRight, useAlias, WhoGetsIt } from '../../../shared/counter/alias';
import { Waiting } from '../../../shared/counter/after';
import { Room } from '../../../shared/counter/client';
import { findAtCounter, receiptPage, usePossible, useServed } from '../../../shared/counter/data';
import { Serve, type Serving } from '../../../shared/counter/serve';

const right = 'counter.transfer.make';
type Input = Schemas['CounterTransfer'];

export const Transfer = () => <Serve<Input> title="Transfer" right={right}>{(serving) => <Fill {...serving} />}</Serve>;

function Fill({ of, sent, to: before, next }: Serving<Input>) {
  const { account, orders } = of;
  const router = useRouter();
  const { f, set } = useForm({ amount: '', order_id: '', note: '' }, sent && right);
  const [found, setFound] = useState(sent && before);
  const { sees } = useRights();
  const [way, setWay] = useState<'account' | 'alias'>(sent?.alias_id ? 'alias' : 'account');
  const alias = useAlias(account.currency);
  const [seen, setSeen] = useState(false);
  const ready = orders.filter((o) => o.kind === 'transfer' && o.status === 'ready');
  const order = ready.find((o) => o.id === f.order_id);
  // The paper that was signed before also names the receiver.
  const to = order?.to ? { id: order.to.id, name: `${order.to.number}, ${order.to.name}` } : found;
  const byAlias = way === 'alias' && !order;
  const who = byAlias ? alias.found : undefined;
  const receiver = useServed(byAlias ? undefined : to?.id);
  const amount = order?.amount ?? f.amount;
  const signed = useSigned(of, amount, { always: true, first: sent?.signed_by });
  const possible = usePossible(account.id, false, amount);
  const saving = useSaving();
  const { at } = saving;
  if (saving.sent) return <Waiting sent={saving.sent} way="none" back={saving.back} next={next} />;
  return (
    <div className="home">
      <Form title="Transfer" right={right} saving={saving} fields={['to_id', 'alias_id', 'amount', 'note', 'seen', 'signed_by', 'order_id']} onSave={async () => {
        if (byAlias ? !who : !to) return saving.miss(byAlias ? 'alias_id' : 'to_id');
        const body: Input = { account_id: account.id, ...(who ? { alias_id: who.id } : { to_id: to?.id }), amount: typed(amount), seen, note: f.note.trim() || undefined, ...(order ? { order_id: order.id } : { signed_by: signed.signed_by }) };
        if (!body.amount) return saving.miss('amount');
        let done: Schemas['CounterDone'] | undefined;
        if (await saving.save(body, async (header) => { const got = await core.POST('/counter/transfers', { params: { header }, body }); done = doneNow(got); return got; }) && done) router.push(receiptPage(done.id));
      }}>
        {!order && sees(aliasRight) && <Pills label="Where it goes" value={way} onChange={setWay} options={[{ value: 'account', name: 'To an account' }, { value: 'alias', name: 'To an alias' }]} />}
        <Fields>
          {ready.length > 0 && <SelectField label="Signatures" value={f.order_id} onChange={(e) => set('order_id', e.target.value)} problem={at('order_id')}
            options={[{ value: '', name: 'They sign now' }, ...ready.map((o) => ({ value: o.id, name: `Signed before: ${sum(account.currency, o.amount)}${o.to ? ` to ${o.to.name}` : ''}` }))]} />}
          {byAlias ? <AliasField of={alias} problem={at('alias_id')} /> : !order && <FindField label="To the account" required value={found} onChange={setFound} find={findAtCounter(account.id)} problem={at('to_id')} placeholder="Name, number or phone" hint="A client of another branch: the whole account number" />}
          <TextField label={`Amount in ${account.currency}`} required inputMode="decimal" autoComplete="off" value={amount} readOnly={!!order} onChange={(e) => set('amount', e.target.value)} problem={at('amount')} />
          <TextField label="What for" maxLength={300} value={f.note} onChange={(e) => set('note', e.target.value)} problem={at('note')} />
        </Fields>
        {!order && signed.field}
        {at('signed_by') && <Note tone="bad">{at('signed_by')}</Note>}
        <CheckField label="I compared the ID paper, the photo and the signature" checked={seen} onChange={(e) => setSeen(e.target.checked)} />
        {at('seen') && <span className="field-problem" role="alert">{at('seen')}</span>}
      </Form>
      <div className="stack">
        {who && <WhoGetsIt of={who} />}
        {!byAlias && to && <Loaded from={receiver}>{({ account: r }) => (
          <Card title="Who gets it">
            <Details items={[['Name', r.client.name], ['Account', <span key="n" className="num">{r.number}</span>], ['Product', r.product.name], ['Branch', r.office.name]]} />
            <p className="soft">Read the name to the client before you send it.</p>
          </Card>
        )}</Loaded>}
        <Room of={possible} currency={account.currency} />
      </div>
    </div>
  );
}
