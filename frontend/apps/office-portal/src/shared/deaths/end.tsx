'use client';

import { Note, TextArea } from '@binas/ui-web';
import { core } from '@binas/staff-web/core';
import { useForm, useSaving } from '@binas/staff-web/data';
import { Form } from '@binas/staff-web/parts';
import type { Known } from './words';

const right = 'deaths.case.record';

/** Closes the client when nothing is left. */
export function Finish({ d, done }: Known) {
  const saving = useSaving(right, '/end');
  const { id } = d.death;
  if (d.holds.length) {
    return <Note tone="wait">The client can be closed when nothing is left. Still open: {d.holds.join(', ')}.</Note>;
  }
  return (
    <Form title="Close the client" right={right} saving={saving} fields={[]} onSave={async () => {
      const body = { version: d.version };
      if (await saving.save({ id, what: 'end', ...body }, (header) => core.POST('/deaths/{id}/end', { params: { path: { id }, header }, body }))) done();
    }}>
      <Note>Nothing is left. The client is closed as deceased, and the record stays.</Note>
    </Form>
  );
}

export function Mistake({ d, done }: Known) {
  const { f, set } = useForm({ reason: '' }, right, '/withdrawal');
  const saving = useSaving(right, '/withdrawal');
  const { id } = d.death;
  return (
    <Form title="The client lives" right={right} saving={saving} fields={['reason']} onSave={async () => {
      const body = { version: d.version, reason: f.reason.trim() };
      if (await saving.save({ id, what: 'withdrawal', ...body }, (header) => core.POST('/deaths/{id}/withdrawal', { params: { path: { id }, header }, body }))) done();
    }}>
      <Note tone="wait">Loans and accounts go on as if nothing had been written down, and the interest of the days between is added. Standing orders do not come back: write them again.</Note>
      <TextArea label="Why it was a mistake" required maxLength={300} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={saving.at('reason')} />
    </Form>
  );
}
