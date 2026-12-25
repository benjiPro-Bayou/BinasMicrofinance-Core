'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, Fields, Note, PageHead, TextField } from '@binas/ui-web';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { useForm, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form, Loaded } from '@binas/staff-web/parts';
import { CorrectReceiver, RemittanceReceipt, Unless, useRemittance } from '@binas/staff-web/remittances/one';
import type { Remittance } from '@binas/staff-web/remittances/words';

const right = 'remittances.release.save';
const correcting = 'remittances.receiver.save';

export function One({ id }: { id: string }) {
  const one = useRemittance(id);
  const { makes } = useRights();
  const [open, setOpen] = useState(() => !!corrected(correcting));
  return (
    <>
      <PageHead title="Remittance" crumb={<Link href="/back-office/remittances">Remittances</Link>} />
      <Loaded from={one}>{(r) => (
        <div className="receipt">
          <RemittanceReceipt of={r} />
          {r.state === 'ready' && (
            <Unless of={r}>
              {r.held && <Release key={r.version} of={r} done={one.again} />}
              {!open && makes(correcting) && <div className="row"><Button onClick={() => setOpen(true)}>Correct the receiver</Button></div>}
              {open && <CorrectReceiver key={r.version} of={r} done={() => { setOpen(false); one.again(); }} close={() => setOpen(false)} />}
            </Unless>
          )}
        </div>
      )}</Loaded>
    </>
  );
}

function Release({ of: r, done }: { of: Remittance; done: () => void }) {
  const { f, set } = useForm({ reason: '' }, right, r.id);
  const saving = useSaving(undefined, r.id);
  return (
    <Form title="Let it go" right={right} saving={saving} fields={['reason']} onSave={async () => {
      const body = { version: r.version, reason: f.reason.trim() };
      if (!body.reason) return saving.miss('reason');
      if (await saving.save({ id: r.id, ...body }, (header) => core.PUT('/remittances/{id}/release', { params: { path: { id: r.id }, header }, body }))) done();
    }}>
      <Note tone="wait">The name of the sender or the receiver is like one on a watch list. Compare them on the page &quot;Watch list&quot;. If it is the same person, do not let it go.</Note>
      <Fields><TextField label="Why it is another person" required maxLength={300} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={saving.at('reason')} /></Fields>
    </Form>
  );
}
