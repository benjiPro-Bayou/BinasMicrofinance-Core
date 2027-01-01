'use client';

import { useState } from 'react';
import { Fields, FindField, SelectField, TextField, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { useForm, useSaving } from '@binas/staff-web/data';
import { newId } from '@binas/staff-web/new-id';
import { Form } from '@binas/staff-web/parts';

const right = 'cash.drawer.assign';

/** Who works at a drawer on which days. To take a drawer back, the last day is set earlier. */
export function CashierForm({ drawers, office, row, cancel, done }: {
  drawers: { id: string; name: string }[]; office: string; row?: Schemas['CashCashierRow']; cancel?: () => void; done: () => void;
}) {
  const [id, setId] = useState(() => row?.id ?? newId());
  const [who, setWho] = useState<Choice | undefined>(row?.user);
  const [chosen, setChosen] = useState(drawers[0]?.id ?? '');
  const { f, set } = useForm({ starts_on: row?.starts_on ?? '', ends_on: row?.ends_on ?? '', note: row?.note ?? '' }, right);
  const saving = useSaving();
  return (
    <Form right={right} title={row ? `Days of ${row.user.name}` : 'Give a cashier a drawer'} saving={saving} fields={['user_id', 'starts_on', 'ends_on', 'note']} onCancel={cancel} onSave={async () => {
      if (!who) return saving.miss('user_id');
      if (!f.starts_on) return saving.miss('starts_on');
      if (!f.ends_on) return saving.miss('ends_on');
      const body = { version: row?.version ?? 0, user_id: who.id, starts_on: f.starts_on, ends_on: f.ends_on, note: f.note.trim() || undefined };
      if (await saving.save({ chosen, id, ...body }, (header) => core.PUT('/drawers/{id}/cashiers/{cashier}', { params: { path: { id: chosen, cashier: id }, header }, body }))) { setId(newId()); done(); }
    }}>
      <Fields>
        {drawers.length > 1 && <SelectField label="Drawer" value={chosen} onChange={(e) => setChosen(e.target.value)} options={drawers.map((d) => ({ value: d.id, name: d.name }))} />}
        {!row && <FindField label="Cashier" required value={who} onChange={setWho} problem={saving.at('user_id')} placeholder="Type a name" find={async (search, signal) => {
          const { data } = await core.GET('/offices/{id}/cashier-choices', { params: { path: { id: office }, query: { search } }, signal });
          if (!data) throw new Error('no answer');
          return data.items;
        }} />}
        <TextField label="From" type="date" required value={f.starts_on} onChange={(e) => set('starts_on', e.target.value)} problem={saving.at('starts_on')} />
        <TextField label="To" type="date" required value={f.ends_on} onChange={(e) => set('ends_on', e.target.value)} problem={saving.at('ends_on')} />
        <TextField label="Note" wide maxLength={300} value={f.note} onChange={(e) => set('note', e.target.value)} problem={saving.at('note')} />
      </Fields>
    </Form>
  );
}
