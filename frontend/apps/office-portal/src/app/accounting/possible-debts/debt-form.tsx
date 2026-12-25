'use client';

import { useState } from 'react';
import { Fields, FindField, SelectField, TextField, type Choice } from '@binas/ui-web';
import { typed } from '@binas/staff-web/amounts';
import { findClients } from '@binas/staff-web/clients/find';
import { core } from '@binas/staff-web/core';
import { corrected, keyAfter } from '@binas/staff-web/correcting';
import { useForm, useSaving } from '@binas/staff-web/data';
import { CurrencyField, useCurrencies } from '@binas/staff-web/ledger';
import { newId } from '@binas/staff-web/new-id';
import { Form } from '@binas/staff-web/parts';
import { kinds, named, type Debt } from './possible-debts';

export const save = 'possible.debt.save';

/** Writes one down, or changes what can change later. */
export function DebtForm({ of: d, done, cancel }: { of?: Debt; done: () => void; cancel?: () => void }) {
  const [id] = useState(() => d?.id ?? keyAfter(corrected(save)?.address, 'possible-debts') ?? newId());
  const { f, set } = useForm({
    kind: d?.kind ?? 'guarantee' as Debt['kind'], client: d?.client as Choice | undefined, beneficiary: d?.beneficiary ?? '', currency: d?.currency ?? '', amount: d?.amount ?? '', security: d?.security ?? '', security_is: d?.security_is ?? '',
    starts_on: d?.starts_on ?? '', ends_on: d?.ends_on ?? '', note: d?.note ?? '',
  }, save);
  const currencies = useCurrencies();
  const currency = f.currency || currencies.items[0]?.code || '';
  const saving = useSaving();
  const { at } = saving;
  return (
    <Form right={save} title={d ? 'Change it' : undefined} saving={saving} onCancel={cancel} fields={['kind', 'client_id', 'beneficiary', 'currency', 'amount', 'security', 'security_is', 'starts_on', 'ends_on', 'note']} onSave={async () => {
      const line = f.kind === 'credit_line';
      const missing = !f.client ? 'client_id' : !line && !f.beneficiary.trim() ? 'beneficiary' : !f.amount ? 'amount' : !f.starts_on ? 'starts_on' : !f.ends_on ? 'ends_on' : undefined;
      if (missing) return saving.miss(missing);
      const { client, ...rest } = f;
      const body = { ...rest, version: d?.version ?? 0, client_id: client!.id, currency, beneficiary: line ? client!.name : f.beneficiary, amount: typed(f.amount), security: typed(f.security) || '0' };
      if (await saving.save({ id, ...body }, (header) => core.PUT('/possible-debts/{id}', { params: { path: { id }, header }, body }))) done();
    }}>
      <Fields>
        {!d && (
          <>
            <SelectField label="Kind" value={f.kind} onChange={(e) => set('kind', e.target.value as Debt['kind'])} problem={at('kind')} options={named(kinds)} />
            <FindField label="Client" required value={f.client} onChange={(c) => set('client', c)} find={findClients()} problem={at('client_id')} placeholder="Name, number or phone" hint="Who would owe the money to us" />
            <CurrencyField of={currencies} value={currency} onChange={(c) => set('currency', c)} problem={at('currency')} />
          </>
        )}
        {f.kind !== 'credit_line' && <TextField label="Who can ask for the money" required maxLength={150} value={f.beneficiary} onChange={(e) => set('beneficiary', e.target.value)} problem={at('beneficiary')} />}
        <TextField label="Amount" required inputMode="decimal" autoComplete="off" value={f.amount} onChange={(e) => set('amount', e.target.value)} problem={at('amount')} hint="The most that it can become" />
        <TextField label="First day" type="date" required value={f.starts_on} onChange={(e) => set('starts_on', e.target.value)} problem={at('starts_on')} />
        <TextField label="Last day" type="date" required value={f.ends_on} onChange={(e) => set('ends_on', e.target.value)} problem={at('ends_on')} />
        <TextField label="Worth of the security" inputMode="decimal" autoComplete="off" value={f.security} onChange={(e) => set('security', e.target.value)} problem={at('security')} hint="Empty when there is none" />
        <TextField label="What the security is" maxLength={200} value={f.security_is} onChange={(e) => set('security_is', e.target.value)} problem={at('security_is')} />
        <TextField label="Note" wide maxLength={300} value={f.note} onChange={(e) => set('note', e.target.value)} problem={at('note')} />
      </Fields>
    </Form>
  );
}
