'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Printer } from 'lucide-react';
import { Button, ButtonLink, CheckField, Fields, Note, PageHead, TextField } from '@binas/ui-web';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { useForm, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form, Loaded } from '@binas/staff-web/parts';
import { CorrectReceiver, RemittanceReceipt, Unless, useRemittance } from '@binas/staff-web/remittances/one';
import type { Remittance } from '@binas/staff-web/remittances/words';

const giving = 'remittances.return.make';
const correcting = 'remittances.receiver.save';

export function One({ id }: { id: string }) {
  const one = useRemittance(id);
  const { makes } = useRights();
  const [open, setOpen] = useState<'back' | 'receiver' | undefined>(() => (corrected(giving) ? 'back' : corrected(correcting) ? 'receiver' : undefined));
  const done = () => { setOpen(undefined); one.again(); };
  return (
    <>
      <PageHead title="Remittance" crumb={<Link href="/teller/remittance">Remittance</Link>}>
        <Button icon={Printer} onClick={() => print()}>Print receipt</Button>
        {makes('remittances.payout.make') && <ButtonLink look="main" href="/teller">Next client</ButtonLink>}
      </PageHead>
      <Loaded from={one}>{(r) => (
        <div className="receipt">
          <RemittanceReceipt of={r} />
          {r.state === 'ready' && (
            <div className="no-print stack">
              <Unless of={r}>
                {!open && <div className="row">
                  {makes(correcting) && <Button onClick={() => setOpen('receiver')}>Correct the receiver</Button>}
                  {makes(giving) && <Button onClick={() => setOpen('back')}>Give the money back</Button>}
                </div>}
                {open === 'receiver' && <CorrectReceiver key={r.version} of={r} done={done} close={() => setOpen(undefined)} />}
                {open === 'back' && <GiveBack key={r.version} of={r} done={done} close={() => setOpen(undefined)} />}
              </Unless>
            </div>
          )}
        </div>
      )}</Loaded>
    </>
  );
}

function GiveBack({ of: r, done, close }: { of: Remittance; done: () => void; close: () => void }) {
  const { f, set } = useForm({ reason: '' }, giving, r.id);
  const [seen, setSeen] = useState(false);
  const saving = useSaving(undefined, r.id);
  return (
    <Form title="Give the money back to the sender" right={giving} saving={saving} fields={['reason', 'seen']} onCancel={close} onSave={async () => {
      const body = { reason: f.reason.trim(), seen };
      if (!body.reason) return saving.miss('reason');
      if (await saving.save({ id: r.id, ...body }, (header) => core.POST('/remittances/{id}/return', { params: { path: { id: r.id }, header }, body }))) done();
    }}>
      <Fields><TextField label="Reason" required maxLength={300} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={saving.at('reason')} hint="For example: nobody came to fetch it" /></Fields>
      <CheckField label="I compared the ID paper and the photo of the sender" checked={seen} onChange={(e) => setSeen(e.target.checked)} />
      {saving.at('seen') && <span className="field-problem" role="alert">{saving.at('seen')}</span>}
      <Note>On the day it was sent the fee comes back too. Later the fee stays. Pay the cash only after the approval.</Note>
    </Form>
  );
}
