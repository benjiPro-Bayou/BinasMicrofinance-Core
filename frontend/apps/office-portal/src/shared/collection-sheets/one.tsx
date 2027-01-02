'use client';

import { useState } from 'react';
import { Printer } from 'lucide-react';
import { Button, Fields, Note, PageHead, TextField } from '@binas/ui-web';
import { SheetView, from, type SheetFull } from '@binas/staff-web/collections/sheet';
import { core } from '@binas/staff-web/core';
import { useFresh, useLoad, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form, Loaded } from '@binas/staff-web/parts';
import { ChangeSheet } from './write';

const right = 'collections.sheet.save';

export function SheetPage({ id }: { id: string }) {
  const one = useLoad(`sheet ${id}`, (signal) => core.GET('/collection-sheets/{id}', { params: { path: { id } }, signal }));
  useFresh(one.again);
  return <Loaded from={one}>{(of) => <One key={of.sheet.version} of={of} again={one.again} />}</Loaded>;
}

function One({ of, again }: { of: SheetFull; again: () => void }) {
  const [open, setOpen] = useState<'change' | 'end'>();
  const may = useRights().makes(right) && !of.sheet.from_field && (of.sheet.state === 'open' || of.sheet.state === 'returned');
  return (
    <>
      <PageHead title={from(of.sheet)} crumb="Collection sheets">
        {may && !open && <><Button onClick={() => setOpen('change')}>Change</Button><Button onClick={() => setOpen('end')}>Give up</Button></>}
        <Button icon={Printer} onClick={() => window.print()}>Print</Button>
      </PageHead>
      {of.sheet.state === 'returned' && <Note tone="wait">The teller gave this sheet back: {of.sheet.reason}</Note>}
      {of.sheet.from_field && of.sheet.state !== 'received' && <Note>This sheet comes from the field app. Mistakes are corrected under &quot;Field work&quot;.</Note>}
      {of.sheet.state === 'open' && <Note>Bring the cash to a teller. Nothing is booked before the teller has counted it.</Note>}
      {open === 'end' && <End of={of} close={() => setOpen(undefined)} done={again} />}
      {open === 'change' ? <ChangeSheet of={of} close={() => setOpen(undefined)} done={again} /> : <SheetView of={of} client="/back-office/clients" />}
    </>
  );
}

function End({ of: { sheet }, close, done }: { of: SheetFull; close: () => void; done: () => void }) {
  const [reason, setReason] = useState('');
  const saving = useSaving(right);
  return (
    <Form title="Give up this sheet" right={right} atOnce action="Give it up" saving={saving} fields={['reason']} onCancel={close} onSave={async () => {
      const body = { version: sheet.version, reason: reason.trim() };
      if (!body.reason) return saving.miss('reason');
      if (await saving.save({ id: sheet.id, ...body }, (header) => core.POST('/collection-sheets/{id}/end', { params: { path: { id: sheet.id }, header }, body }))) done();
    }}>
      <Fields><TextField label="Reason" required wide maxLength={300} value={reason} onChange={(e) => setReason(e.target.value)} problem={saving.at('reason')} hint="For a sheet that was written by mistake. It stays in the list" /></Fields>
    </Form>
  );
}
