'use client';

import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { Card, Chip, Fields, Note, PageHead, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { money } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { doneNow, useForm, useSaving } from '@binas/staff-web/data';
import { Form, Loaded } from '@binas/staff-web/parts';
import { useMyDrawer } from '../../../../shared/cash/data';
import { WithDrawer } from '../../../../shared/cash/drawer';
import { Waiting, type Way } from '../../../../shared/counter/after';
import { nameOf, receiptPage, type Payment } from '../../../../shared/counter/data';
import { Facts, usePayment } from '../../../../shared/counter/receipt';

const right = 'counter.payment.undo';
const page = (id: string) => `/teller/reversals/${id}`;

export function TakeBack({ id }: { id: string }) {
  const payment = usePayment(id);
  const mine = useMyDrawer();
  return (
    <>
      <PageHead title="Take a payment back" crumb={<Link href="/teller/reversals">Reversals</Link>} />
      <Loaded from={payment}>{(p) => (
        <div className="home">
          <Card title={`${nameOf(p)}, ${money(p)}`} right={p.undone_by ? <Chip tone="off">Taken back</Chip> : undefined}><Facts of={p} page={page} /></Card>
          <div className="stack">
            {p.cheque ? <Note>A cheque is not taken back here. Say at <Link href={`/teller/returned-cheques/${p.id}`}>Returned cheques</Link> that it came back.</Note>
              : p.undone_by || p.undoes ? <Note>There is nothing left to take back.</Note>
                : <WithDrawer from={mine}>{() => <Ask of={p} />}</WithDrawer>}
          </div>
        </div>
      )}</Loaded>
    </>
  );
}

function Ask({ of: p }: { of: Payment }) {
  const router = useRouter();
  const { f, set } = useForm({ reason: '' }, right, p.id);
  const saving = useSaving(undefined, p.id);
  const way: Way = !p.cash ? 'none' : p.kind === 'deposit' ? 'out' : 'in';
  if (saving.sent) return <Waiting sent={saving.sent} way={way} back={saving.back} next={() => router.push('/teller')} />;
  return (
    <Form title="Ask to take it back" right={right} saving={saving} fields={['reason']} onSave={async () => {
      const body = { reason: f.reason.trim() };
      if (!body.reason) return saving.miss('reason');
      let done: Schemas['CounterDone'] | undefined;
      if (await saving.save({ id: p.id, ...body }, async (header) => { const got = await core.POST('/counter/payments/{id}/undoing', { params: { path: { id: p.id }, header }, body }); done = doneNow(got); return got; }) && done) router.push(receiptPage(done.id));
    }}>
      <Fields><TextField label="Reason" required wide maxLength={300} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={saving.at('reason')} hint="For example: the wrong amount, or the wrong client" /></Fields>
      <ol className="changes">
        <li>You send the request. The client and the receipt are with you.</li>
        <li>Your supervisor checks it on their own screen.</li>
        <li>The money moves back, and a new receipt names the first one.</li>
      </ol>
      <Note tone="wait">A supervisor never types a password on your computer.</Note>
    </Form>
  );
}
