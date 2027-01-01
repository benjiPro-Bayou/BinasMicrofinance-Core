'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, Card, CheckField, Details, Fields, Note, PageHead, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { isNothing, money } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { doneNow, useSaving } from '@binas/staff-web/data';
import { Form, fullDay, fullTime, SentForApproval } from '@binas/staff-web/parts';
import { problemOf, type Problem } from '@binas/staff-web/problems';
import { useMyDrawer } from '../../../../shared/cash/data';
import { WithDrawer } from '../../../../shared/cash/drawer';

const right = 'payments.cash.give';
type Payment = Schemas['PartnerPayment'];

/** A visitor fetches the cash for a bill that was not paid, in any branch, with the receipt and the ID. */
export function GiveBack() {
  const mine = useMyDrawer();
  const [receipt, setReceipt] = useState('');
  const [found, setFound] = useState<Payment>();
  const [problem, setProblem] = useState<Problem>();
  const [asking, setAsking] = useState(false);
  /** The payment whose cash this teller asked to give, until the next search. */
  const [waits, setWaits] = useState<string>();
  async function find(text = receipt) {
    setFound(undefined);
    if (!text.trim()) return setProblem({ ...problemOf({ code: 'field_missing' }), field: 'receipt' });
    setAsking(true);
    let answer: { data?: Payment; error?: unknown };
    try { answer = await core.GET('/bills/cash', { params: { query: { receipt: text.trim() } } }); } catch { answer = { error: {} }; }
    setAsking(false);
    setFound(answer.data);
    setProblem(answer.data ? undefined : problemOf(answer.error));
  }
  return (
    <>
      <PageHead title="Give cash back" crumb={<Link href="/teller/bills">Bills</Link>} />
      <WithDrawer from={mine}>{() => (
        <>
          <Card title="Receipt of the payer">
            <Fields><TextField label="Number of the receipt or the reference" required maxLength={60} autoComplete="off" value={receipt} onChange={(e) => setReceipt(e.target.value)} onKeyDown={(e) => { if (e.key === 'Enter') { setWaits(undefined); void find(); } }} problem={problem?.field === 'receipt' ? problem.text : undefined} /></Fields>
            {problem && problem.field !== 'receipt' && <Note tone="bad">{problem.text}</Note>}
            <div className="row"><Button look="main" disabled={asking} onClick={() => { setWaits(undefined); void find(); }}>{asking ? 'Looking' : 'Look for it'}</Button></div>
          </Card>
          {found?.visitor && <Give key={`${found.id} ${found.version}`} of={found} who={found.visitor} waited={waits === found.id} wait={() => setWaits(found.id)} again={() => find()} />}
        </>
      )}</WithDrawer>
    </>
  );
}

function Give({ of: p, who, waited, wait, again }: { of: Payment; who: NonNullable<Payment['visitor']>; waited: boolean; wait: () => void; again: () => void }) {
  const [seen, setSeen] = useState(false);
  const [given, setGiven] = useState<{ receipt: string; amount: string } | undefined>(() => (waited ? who.fetched.at(-1) : undefined));
  const saving = useSaving(right, p.id);
  const sum = (amount: string) => money({ currency: p.cost.currency, amount });
  const about = <Details items={[['Payer', who.name], ['Biller', p.bank.name], ['Paid', fullTime(p.at)], ['Branch', p.office.name], ['Cash taken', <span key="c" className="num">{sum(p.cost.total)}</span>], ...who.fetched.map((x): [string, string] => ['Given back', `${sum(x.amount)}, ${fullDay(x.date)}, ${x.office.name}, receipt ${x.receipt}`])]} />;
  if (given) return <Card title="Give the cash now"><p className="figure"><strong className="num">{sum(given.amount)}</strong></p><Note tone="good">It is booked. The receipt is {given.receipt}.</Note>{about}</Card>;
  if (saving.sent) {
    return (
      <Card title={`Give ${sum(who.to_fetch)}`}>
        {about}
        <Note tone="wait"><SentForApproval of={saving.sent} /> Do not pay the cash yet.</Note>
        <div className="row"><Button look="main" onClick={() => { wait(); again(); }}>Look again</Button><Button onClick={saving.back}>Back to the form</Button></div>
      </Card>
    );
  }
  if (isNothing(who.to_fetch)) {
    return <Card title="Nothing to give">{about}<Note tone={p.state === 'paid' ? 'good' : 'wait'}>{who.fetched.length ? 'This cash was given back already.' : p.state === 'paid' ? 'The biller got this money.' : 'The biller has not answered yet. Do not give anything.'}</Note></Card>;
  }
  return (
    <Form title={`Give ${sum(who.to_fetch)}`} right={right} saving={saving} fields={['seen', 'amount']} onSave={async () => {
      const body = { version: p.version, amount: who.to_fetch, seen };
      let done: Schemas['CashGiven'] | undefined;
      if (await saving.save(body, async (header) => { const got = await core.POST('/partner-payments/{id}/cash', { params: { path: { id: p.id }, header }, body }); done = doneNow(got); return got; }) && done) setGiven({ receipt: done.receipt, amount: who.to_fetch });
    }}>
      {about}
      <CheckField label="I have the receipt, and the name on the ID is the name of the payer" checked={seen} onChange={(e) => setSeen(e.target.checked)} />
      {saving.at('seen') && <span className="field-problem" role="alert">{saving.at('seen')}</span>}
    </Form>
  );
}
