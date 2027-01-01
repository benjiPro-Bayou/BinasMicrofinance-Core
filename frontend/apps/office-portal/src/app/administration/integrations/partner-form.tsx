'use client';

import { useState } from 'react';
import { Fields, Note, SelectField, TextField } from '@binas/ui-web';
import { core } from '@binas/staff-web/core';
import { corrected, keyAfter } from '@binas/staff-web/correcting';
import { useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { newId } from '@binas/staff-web/new-id';
import { Form } from '@binas/staff-web/parts';
import { named, types, type Partner } from './words';

const save = 'partners.partner.save';

/** Who the partner is. How it works is set afterwards, on its page. */
export function PartnerForm({ of: p, done, cancel }: { of?: Partner; done: (id: string) => void; cancel?: () => void }) {
  const [id] = useState(() => p?.id ?? keyAfter(corrected(save)?.address, 'partners') ?? newId());
  const { f, set } = useForm({
    code: p?.code ?? '', name: p?.name ?? '', type: p?.type ?? 'bank' as Partner['type'], country: p?.country ?? '', contact_technical: p?.contact_technical ?? '', contact_money: p?.contact_money ?? '',
    contract_from: p?.contract_from ?? '', contract_until: p?.contract_until ?? '',
  }, save);
  const countries = useLoad('countries', (signal) => core.GET('/countries', { signal }));
  const country = f.country || countries.data?.items[0]?.code || '';
  const saving = useSaving();
  const text = (name: 'code' | 'name' | 'contact_technical' | 'contact_money' | 'contract_from' | 'contract_until') => ({ value: f[name], onChange: (e: { target: { value: string } }) => set(name, e.target.value), problem: saving.at(name) });
  return (
    <Form right={save} title={p ? 'Who it is' : undefined} saving={saving} onCancel={cancel} fields={['code', 'name', 'type', 'country', 'contact_technical', 'contact_money', 'contract_from', 'contract_until']} onSave={async () => {
      const empty = (['name', 'code', 'contact_technical', 'contact_money'] as const).find((n) => !f[n].trim());
      if (empty) return saving.miss(empty);
      const body = { ...f, version: p?.version ?? 0, code: f.code.trim().toUpperCase(), country, contract_from: f.contract_from || undefined, contract_until: f.contract_until || undefined };
      if (await saving.save({ id, ...body }, (header) => core.PUT('/partners/{id}', { params: { path: { id }, header }, body }))) done(id);
    }}>
      <Fields>
        <TextField label="Name" required maxLength={100} {...text('name')} />
        <TextField label="Short code" required maxLength={12} disabled={!!p} hint="2 to 12 capital letters or digits. It stays" {...text('code')} />
        <SelectField label="Type" value={f.type} onChange={(e) => set('type', e.target.value as Partner['type'])} options={named(types)} />
        <SelectField label="Country" value={country} onChange={(e) => set('country', e.target.value)} problem={saving.at('country')} options={(countries.data?.items ?? []).map((c) => ({ value: c.code, name: c.name }))} />
        <TextField label="Contact for technical questions" required maxLength={200} hint="Who, and the phone or email" {...text('contact_technical')} />
        <TextField label="Contact for money" required maxLength={200} hint="Who answers when a payment is missing" {...text('contact_money')} />
        <TextField label="Contract from" type="date" {...text('contract_from')} />
        <TextField label="Contract until" type="date" hint="Empty when it has no end" {...text('contract_until')} />
      </Fields>
      {!p && <Note>Once the partner is written down, set its connection, services, accounts, limits and fees on its page.</Note>}
    </Form>
  );
}
