'use client';

import { useState, type ReactNode } from 'react';
import { Button, Note, TextField, Fields } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { corrected, keyAfter } from '@binas/staff-web/correcting';
import { useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form, SentForApproval } from '@binas/staff-web/parts';

export type Send = Parameters<ReturnType<typeof useSaving>['save']>[1];
type Item = { id: string; waits?: Schemas['Waits'] };

/** Ends one line of a list with a reason, such as a block or a notice. A request that was sent back opens its line again. */
export function useEnding(right: string, word: string, send: (item: string, reason: string) => Send, done: () => void) {
  const { makes } = useRights();
  const back = corrected(right, `/${word}/`);
  const [item, setItem] = useState(back?.address.match(/\/(end|undoing)$/) ? keyAfter(back.address, word) : undefined);
  return {
    /** The button of a line, or the request that waits for it. */
    button: (of: Item, name: string, what = 'End'): ReactNode => (of.waits ? <SentForApproval of={of.waits} /> : makes(right) && of.id !== item && <Button aria-label={`${what}: ${name}`} onClick={() => setItem(of.id)}>{what}</Button>),
    form: (title: string, note?: ReactNode): ReactNode => item && <End key={item} title={title} note={note} right={right} item={item} send={send} done={() => { setItem(undefined); done(); }} close={() => setItem(undefined)} />,
    item,
  };
}

function End({ title, note, right, item, send, done, close }: { title: string; note?: ReactNode; right: string; item: string; send: (item: string, reason: string) => Send; done: () => void; close: () => void }) {
  const { f, set } = useForm({ reason: '' }, right, `/${item}/`);
  const saving = useSaving();
  return (
    <Form title={title} right={right} saving={saving} fields={['reason']} onCancel={close} onSave={async () => { if (await saving.save({ item, reason: f.reason }, send(item, f.reason))) done(); }}>
      {note && <Note>{note}</Note>}
      <Fields><TextField label="Reason" required maxLength={300} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={saving.at('reason')} /></Fields>
    </Form>
  );
}

/** Ways to pay. Cash is taken and given at the counter only. */
export function usePaymentTypes() {
  const { data } = useLoad('payment types', (signal) => core.GET('/payment-types', { signal }));
  const items = (data?.items ?? []).filter((t) => t.status === 'active' && !t.is_cash);
  return { items, options: [{ value: '', name: 'Choose' }, ...items.map((t) => ({ value: t.id, name: t.name }))] };
}
