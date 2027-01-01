'use client';

import { useState, type ReactNode } from 'react';
import { useRouter } from 'next/navigation';
import { Details, Fields, Note, PageHead, Pills, SelectField, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { typed } from '@binas/staff-web/amounts';
import { sum } from '@binas/staff-web/accounts/words';
import { core } from '@binas/staff-web/core';
import { doneNow, useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { corrected } from '@binas/staff-web/correcting';
import { useRights } from '@binas/staff-web/me';
import { Form } from '@binas/staff-web/parts';
import { useMyDrawer, type Money } from '../../../shared/cash/data';
import { WithDrawer } from '../../../shared/cash/drawer';
import { AliasField, aliasRight, useAlias, WhoGetsIt } from '../../../shared/counter/alias';
import { Waiting } from '../../../shared/counter/after';
import { receiptPage } from '../../../shared/counter/data';
import { OnTheTable, Serve, type Serving } from '../../../shared/counter/serve';

const right = 'counter.deposit.make';
type Input = Schemas['CounterDeposit'];

export function Deposit() {
  const { sees } = useRights();
  const [way, setWay] = useState<'client' | 'alias'>(() => ((corrected(right)?.content as Input | undefined)?.alias_id ? 'alias' : 'client'));
  const choose = sees(aliasRight) && <Pills label="Where it goes" value={way} onChange={setWay} options={[{ value: 'client', name: 'To a client' }, { value: 'alias', name: 'To an alias or extra number' }]} />;
  return way === 'alias' ? <ByAlias choose={choose} /> : <Serve<Input> title="Deposit" right={right} choose={choose}>{(serving) => <Fill {...serving} />}</Serve>;
}

/** Somebody pays in cash for another person or a company, and knows only the short name or the extra number. */
function ByAlias({ choose }: { choose: ReactNode }) {
  const mine = useMyDrawer();
  const [round, setRound] = useState(0);
  return (
    <>
      <PageHead title="Deposit" />
      <WithDrawer from={mine}>{(_, { currencies }) => <>{choose}<FillAlias key={round} currencies={currencies} next={() => setRound((n) => n + 1)} /></>}</WithDrawer>
    </>
  );
}

function FillAlias({ currencies, next }: { currencies: Money[]; next: () => void }) {
  const router = useRouter();
  const [currency, setCurrency] = useState(currencies[0]?.code ?? '');
  const alias = useAlias(currency);
  const { f, set } = useForm({ amount: '', person: '', note: '' }, right);
  const saving = useSaving(right);
  const { at } = saving;
  const who = alias.found;
  if (saving.sent) return <Waiting sent={saving.sent} way="in" back={saving.back} next={next} />;
  return (
    <div className="home">
      <Form title="Deposit" right={right} saving={saving} hideSend={!who?.here} fields={['alias_id', 'value', 'amount', 'person', 'note']} onSave={async () => {
        if (!who) return saving.miss('alias_id');
        const body: Input = { alias_id: who.id, amount: typed(f.amount), person: f.person.trim() || undefined, note: f.note.trim() || undefined };
        if (!body.amount) return saving.miss('amount');
        if (!body.person) return saving.miss('person');
        let done: Schemas['CounterDone'] | undefined;
        if (await saving.save(body, async (header) => { const got = await core.POST('/counter/deposits', { params: { header }, body }); done = doneNow(got); return got; }) && done) router.push(receiptPage(done.id));
      }}>
        <Fields>
          {currencies.length > 1 && <SelectField label="Currency" value={currency} onChange={(e) => setCurrency(e.target.value)} options={currencies.map((c) => ({ value: c.code, name: c.code }))} />}
          <AliasField of={alias} label="Alias or extra number" problem={at('alias_id')} />
          <TextField label={`Amount in ${currency}`} required inputMode="decimal" autoComplete="off" value={f.amount} onChange={(e) => set('amount', e.target.value)} problem={at('amount')} />
          <TextField label="Paid in by" required maxLength={120} value={f.person} onChange={(e) => set('person', e.target.value)} problem={at('person')} />
          <TextField label="Note" maxLength={300} value={f.note} onChange={(e) => set('note', e.target.value)} problem={at('note')} />
        </Fields>
        {who && !who.here && <Note tone="wait">This alias belongs to another bank, so cash cannot go there. A client can send it with &quot;To another bank&quot;.</Note>}
        <p className="soft">Keep the cash and the slip in front of you until your supervisor approves. Then the receipt can be printed.</p>
      </Form>
      <div className="stack">
        {who && <WhoGetsIt of={who} />}
        <OnTheTable currency={currency} sum={typed(f.amount)} currencies={currencies} />
      </div>
    </div>
  );
}

function Fill({ of: { account }, sent, currencies, next }: Serving<Input>) {
  const router = useRouter();
  const { f, set } = useForm({ amount: '', person: '', note: '' }, sent && right);
  const [by, setBy] = useState<'cash' | 'cheque'>(sent?.cheque ? 'cheque' : 'cash');
  const [cheque, setCheque] = useState(sent?.cheque ?? { payment_type_id: '', number: '', bank: '' });
  const types = useLoad('payment types', (signal) => core.GET('/payment-types', { signal }));
  const papers = (types.data?.items ?? []).filter((t) => !t.is_cash && t.status === 'active');
  const type = cheque.payment_type_id || (papers.find((t) => t.code === 'CHQ') ?? papers[0])?.id || '';
  const saving = useSaving();
  const { at } = saving;
  if (saving.sent) return <Waiting sent={saving.sent} way="in" back={saving.back} next={next} />;
  return (
    <div className="home">
      <Form title="Deposit" right={right} saving={saving} fields={['amount', 'person', 'note', 'cheque.payment_type_id', 'cheque.number', 'cheque.bank']} onSave={async () => {
        const body: Input = { account_id: account.id, amount: typed(f.amount), person: f.person.trim() || undefined, note: f.note.trim() || undefined, cheque: by === 'cheque' ? { ...cheque, payment_type_id: type } : undefined };
        if (!body.amount) return saving.miss('amount');
        let done: Schemas['CounterDone'] | undefined;
        if (await saving.save(body, async (header) => { const got = await core.POST('/counter/deposits', { params: { header }, body }); done = doneNow(got); return got; }) && done) router.push(receiptPage(done.id));
      }}>
        <Pills label="What the client brings" value={by} onChange={setBy} options={[{ value: 'cash', name: 'Cash' }, { value: 'cheque', name: 'Cheque' }]} />
        <Fields>
          <TextField label={`Amount in ${account.currency}`} required inputMode="decimal" autoComplete="off" value={f.amount} onChange={(e) => set('amount', e.target.value)} problem={at('amount')} />
          {by === 'cheque' && (
            <>
              <TextField label="Number of the cheque" required maxLength={40} autoComplete="off" value={cheque.number} onChange={(e) => setCheque({ ...cheque, number: e.target.value })} problem={at('cheque.number')} />
              <TextField label="Bank" required maxLength={80} value={cheque.bank} onChange={(e) => setCheque({ ...cheque, bank: e.target.value })} problem={at('cheque.bank')} />
              {papers.length > 1 && <SelectField label="Kind of payment" value={type} onChange={(e) => setCheque({ ...cheque, payment_type_id: e.target.value })} problem={at('cheque.payment_type_id')} options={papers.map((t) => ({ value: t.id, name: t.name }))} />}
            </>
          )}
          <TextField label="Paid in by" maxLength={120} value={f.person} onChange={(e) => set('person', e.target.value)} problem={at('person')} hint="Only when it is not the client" />
          <TextField label="Note" maxLength={300} value={f.note} onChange={(e) => set('note', e.target.value)} problem={at('note')} />
        </Fields>
        {by === 'cheque' && <Note>The client can use the money of a cheque only when the bank has paid it. You say so at &quot;Returned cheques&quot;.</Note>}
        <p className="soft">Keep the {by === 'cash' ? 'cash' : 'cheque'} and the slip in front of you until your supervisor approves. Then the receipt can be printed.</p>
      </Form>
      <div className="stack">
        {by === 'cash' ? <OnTheTable currency={account.currency} sum={typed(f.amount)} currencies={currencies} /> : <Details items={[['Balance now', sum(account.currency, account.balance)]]} />}
      </div>
    </div>
  );
}
