'use client';

import { useState } from 'react';
import { useRouter } from 'next/navigation';
import { Card, Chip, Details, Fields, FindField, Note, PageHead, SelectField, TextField, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount, payable, typed } from '@binas/staff-web/amounts';
import { sum } from '@binas/staff-web/accounts/words';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { doneNow, useCalm, useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { PaymentResult } from '@binas/staff-web/loans/payment';
import { zero } from '@binas/staff-web/loans/parts';
import { days, extras, loanStates, read } from '@binas/staff-web/loans/words';
import { Form, fullDay, Loaded } from '@binas/staff-web/parts';
import { useMyDrawer, type Money } from '../../../shared/cash/data';
import { WithDrawer } from '../../../shared/cash/drawer';
import { Waiting } from '../../../shared/counter/after';
import { findLoan, loanChoice, receiptPage } from '../../../shared/counter/data';
import { OnTheTable } from '../../../shared/counter/serve';

const right = 'counter.loan.make';
type Input = Schemas['CounterLoanPayment'];
type Full = Schemas['CounterLoan'];
type Extra = Schemas['LoanExtra'];

const readLoan = (id: string, signal?: AbortSignal) => core.GET('/counter/loans/{id}', { params: { path: { id } }, signal });

/** Cash for a loan. The money does not go through the savings of the client. */
export function LoanPayment() {
  const mine = useMyDrawer();
  const before = useLoad('sent before', async () => {
    const sent = corrected(right)?.content as Input | undefined;
    const { data } = sent ? await readLoan(sent.loan_id) : { data: undefined };
    return { data: { sent, loan: data && loanChoice(data) } };
  });
  const [round, setRound] = useState(0);
  return (
    <>
      <PageHead title="Loan payment" />
      <WithDrawer from={mine}>{(_, { currencies }) => (
        <Loaded from={before}>{({ sent, loan }) => <Find key={round} first={round ? undefined : loan} sent={round ? undefined : sent} currencies={currencies} next={() => setRound((n) => n + 1)} />}</Loaded>
      )}</WithDrawer>
    </>
  );
}

type Serving = { currencies: Money[]; next: () => void; sent?: Input };

function Find({ first, sent, ...more }: Serving & { first?: Choice }) {
  const [chosen, setChosen] = useState(first);
  return (
    <>
      <Card title="Loan">
        <Fields>
          <FindField label="Client or loan" required wide value={chosen} onChange={setChosen} find={findLoan} placeholder="Name, number or phone" hint="A loan of another branch: the whole loan number" />
        </Fields>
      </Card>
      {chosen && <Chosen key={chosen.id} id={chosen.id} sent={sent?.loan_id === chosen.id ? sent : undefined} {...more} />}
    </>
  );
}

function Chosen({ id, ...more }: Serving & { id: string }) {
  const loan = useLoad(`loan ${id}`, (signal) => readLoan(id, signal));
  return <Loaded from={loan}>{(of) => <div className="stack"><Facts of={of} /><Fill of={of} {...more} /></div>}</Loaded>;
}

function Facts({ of: { loan: l, elsewhere, payment: p, cash_step: step } }: { of: Full }) {
  const [state, tone] = loanStates[l.status];
  const lost = l.status === 'written_off';
  return (
    <Card title={l.client.name} right={l.late_days > 0 && !lost ? <Chip tone="bad">{days(l.late_days)} late</Chip> : <Chip tone={tone}>{state}</Chip>}>
      {elsewhere && <Note>This is a loan of {l.office.name}. You can take the payment here.</Note>}
      {lost && <Note tone="wait">This loan was written off. The client still owes the money, and what comes in now lowers it.</Note>}
      <Details items={[
        ['Loan', <span key="n" className="num">{l.number}</span>], ['Product', l.product.name], ...(l.group ? [['Group', l.group.name] as [string, string]] : []),
        [lost ? 'Still owed' : 'Due now', <strong key="d" className="num">{sum(l.currency, p.due.total)}</strong>],
        ...(lost ? [] : [['Principal left', sum(l.currency, l.balance)] as [string, string]]),
        ...(l.next_on && l.next_amount && !lost ? [['Next payment', `${amount(l.next_amount)} on ${fullDay(l.next_on)}`] as [string, string]] : []),
        ...(zero(p.held) ? [] : [['Paid ahead', sum(l.currency, p.held)] as [string, string]]),
        ...(p.close ? [['To end the loan today', sum(l.currency, payable(p.close, step))] as [string, string]] : []),
      ]} />
    </Card>
  );
}

function Fill({ of: { loan: l, payment: p, cash_step: step }, sent, currencies, next }: Serving & { of: Full }) {
  const router = useRouter();
  const { f, set } = useForm({ what: 'pay' as Input['what'], amount: zero(p.due.total) || l.status === 'written_off' ? '' : payable(p.due.total, step), extra: '', person: '', note: '' }, sent && right);
  const saving = useSaving();
  const { at } = saving;
  const runs = l.status === 'active';
  const closes = f.what === 'close';
  const calm = useCalm(JSON.stringify([f.what, closes ? '' : typed(f.amount), f.extra]));
  const [what, paid, extra] = JSON.parse(calm) as [Input['what'], string, string];
  const good = /^\d+(\.\d+)?$/.test(paid) && !zero(paid);
  const then = useLoad<Full>(`payment of ${l.id} ${calm}`, async (signal) => (runs && (what === 'close' || good) ? core.GET('/counter/loans/{id}', { params: { path: { id: l.id }, query: { what, amount: what === 'pay' ? paid : undefined, extra: what === 'pay' ? (extra || undefined) as Extra | undefined : undefined } }, signal }) : {}));
  const now = then.data?.payment;
  const all = now?.close ?? p.close;
  const last = !closes ? f.amount : all ? payable(all, step) : '';
  if (saving.sent) return <Waiting sent={saving.sent} way="in" back={saving.back} next={next} />;
  return (
    <div className="home">
      <Form title="Payment in cash" right={right} saving={saving} wrong={closes && !last} fields={['amount', 'extra', 'person', 'note']} onSave={async () => {
        const body: Input = { loan_id: l.id, what: f.what, amount: typed(last), extra: closes || !runs ? undefined : (f.extra || undefined) as Extra | undefined, person: f.person.trim() || undefined, note: f.note.trim() || undefined };
        if (!body.amount) return saving.miss('amount');
        let done: Schemas['CounterDone'] | undefined;
        if (await saving.save(body, async (header) => { const got = await core.POST('/counter/loans', { params: { header }, body }); done = doneNow(got); return got; }) && done) router.push(receiptPage(done.id));
      }}>
        <Fields>
          {runs && <SelectField label="What to pay" value={f.what} onChange={(e) => set('what', e.target.value as Input['what'])} options={[{ value: 'pay', name: 'An amount' }, { value: 'close', name: 'Everything, the loan ends' }]} />}
          {closes ? <TextField label={`Amount in ${l.currency}`} readOnly value={last} problem={at('amount')} />
            : <TextField label={`Amount in ${l.currency}`} required inputMode="decimal" autoComplete="off" value={f.amount} onChange={(e) => set('amount', e.target.value)} problem={at('amount')} />}
          {runs && !closes && <SelectField label="More than what is due" value={f.extra} onChange={(e) => set('extra', e.target.value)} problem={at('extra')} options={[{ value: '', name: `As the product says: ${extras[p.extra].toLowerCase()}` }, ...Object.entries(extras).filter(([key]) => key !== p.extra).map(([value, name]) => ({ value, name }))]} />}
          <TextField label="Paid in by" maxLength={120} value={f.person} onChange={(e) => set('person', e.target.value)} problem={at('person')} hint="Only when it is not the client" />
          <TextField label="Note" maxLength={200} value={f.note} onChange={(e) => set('note', e.target.value)} problem={at('note')} />
        </Fields>
        {now?.problem ? <Note tone="bad">{read(now.problem)}{/[.?!]$/.test(now.problem) ? '' : '.'}</Note> : now?.result && <PaymentResult r={now.result} saves={closes ? now.close_saves : undefined} fee={closes ? now.close_fee : undefined} />}
        <p className="soft">Keep the cash and the slip in front of you until your supervisor approves. Then the receipt can be printed.</p>
      </Form>
      <div className="stack"><OnTheTable currency={l.currency} sum={typed(last)} currencies={currencies} /></div>
    </div>
  );
}
