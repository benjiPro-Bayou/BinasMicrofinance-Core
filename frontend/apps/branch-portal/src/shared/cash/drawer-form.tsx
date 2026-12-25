'use client';

import { useState } from 'react';
import { Button, Fields, SelectField, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { typed } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { useForm, useSaving } from '@binas/staff-web/data';
import { newId } from '@binas/staff-web/new-id';
import { Form } from '@binas/staff-web/parts';
import type { Money } from './data';
import { CurrencyField } from './notes';

const right = 'cash.drawer.save';

/** A drawer and the most cash in it for each currency. */
export function DrawerForm({ drawer, office, currencies, cancel, done }: { drawer?: Schemas['CashDrawer']; office: string; currencies: Money[]; cancel: () => void; done: () => void }) {
  const [id] = useState(() => drawer?.id ?? newId());
  const { f, set } = useForm({ name: drawer?.name ?? '', note: drawer?.note ?? '', most: drawer?.most ?? [], status: drawer?.status ?? ('active' as const) }, right);
  const saving = useSaving();
  const free = currencies.filter((c) => !f.most.some((m) => m.currency === c.code));
  const change = (n: number, to: Partial<Schemas['CashMost']>) => set('most', f.most.map((m, i) => (i === n ? { ...m, ...to } : m)));
  return (
    <Form right={right} title={drawer ? `Edit ${drawer.name}` : 'New drawer'} saving={saving} fields={['name', 'note', 'status', ...f.most.map((_, n) => `most.${n}.most`)]} onCancel={cancel} onSave={async () => {
      const body = { version: drawer?.version ?? 0, office_id: office, name: f.name.trim(), note: f.note.trim() || undefined, most: f.most.map((m) => ({ ...m, most: typed(m.most) })), status: f.status };
      if (await saving.save({ id, ...body }, (header) => core.PUT('/drawers/{id}', { params: { path: { id }, header }, body }))) done();
    }}>
      <Fields>
        <TextField label="Name" required maxLength={60} value={f.name} onChange={(e) => set('name', e.target.value)} problem={saving.at('name')} hint="Such as Teller 1" />
        <TextField label="Description" maxLength={300} value={f.note} onChange={(e) => set('note', e.target.value)} problem={saving.at('note')} />
        <SelectField label="Status" value={f.status} onChange={(e) => set('status', e.target.value as 'active')} options={[{ value: 'active', name: 'Active' }, { value: 'disabled', name: 'Switched off' }]} problem={saving.at('status')} />
      </Fields>
      {f.most.map((m, n) => (
        <div key={n} className="entry-line">
          <CurrencyField currencies={currencies} value={m.currency} onChange={(currency) => change(n, { currency })} />
          <TextField label="Most cash in the drawer" inputMode="decimal" value={m.most} onChange={(e) => change(n, { most: e.target.value })} problem={saving.at(`most.${n}.most`)} />
          <Button onClick={() => set('most', f.most.filter((_, i) => i !== n))}>Take out</Button>
        </div>
      ))}
      {free[0] && <div className="row"><Button onClick={() => set('most', [...f.most, { currency: free[0]!.code, most: '' }])}>Set the most cash</Button></div>}
    </Form>
  );
}
