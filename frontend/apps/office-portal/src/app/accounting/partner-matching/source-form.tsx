'use client';

import { useState } from 'react';
import { CheckField, Fields, FindField, Note, SelectField, TextField, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { corrected, keyAfter } from '@binas/staff-web/correcting';
import { findOffices, findStaff, useForm, useSaving } from '@binas/staff-web/data';
import { newId } from '@binas/staff-web/new-id';
import { AccountField, CurrencyField, useChart, useCurrencies } from '@binas/staff-web/ledger';
import { Form, Loaded } from '@binas/staff-web/parts';

type Source = Schemas['MatchingSource'];
export const save = 'matching.source.save';
export const kinds: Record<Schemas['MatchingKind'], string> = { bank: 'Bank', mobile_money: 'Mobile money', switch: 'Payment switch' };
const named = (rows: Record<string, string>) => Object.entries(rows).map(([value, name]) => ({ value, name }));

/** Adds an account, or changes what can change later. */
export function SourceForm({ of: s, done, cancel }: { of?: Source; done: () => void; cancel?: () => void }) {
  // A corrected request keeps the key that the account has already.
  const [id] = useState(() => s?.id ?? keyAfter(corrected(save)?.address, 'sources') ?? newId());
  const { f, set } = useForm({
    name: s?.name ?? '', kind: s?.kind ?? 'bank' as Source['kind'], account_id: s?.account.id ?? '', office: s?.office as Choice | undefined, below: s?.below ?? true, currency: s?.currency ?? '',
    starts_on: s?.starts_on ?? '', owner: s?.owner as Choice | undefined, days: String(s?.days ?? 3), status: s?.status ?? 'active' as Source['status'],
  }, save);
  const chart = useChart();
  const currencies = useCurrencies();
  const currency = f.currency || currencies.items[0]?.code || '';
  const saving = useSaving();
  const { at } = saving;
  return (
    <Form right={save} title={s ? 'Settings of this account' : 'Account at a bank or a company'} saving={saving} onCancel={cancel}
      fields={['name', 'kind', 'account_id', 'office_id', 'currency', 'starts_on', 'owner_id', 'days', 'status']} onSave={async () => {
        const missing = !f.name.trim() ? 'name' : !f.account_id ? 'account_id' : !f.office ? 'office_id' : !f.starts_on ? 'starts_on' : !f.owner ? 'owner_id' : !Number(f.days) ? 'days' : undefined;
        if (missing) return saving.miss(missing);
        const { office, owner, ...rest } = f;
        const body = { ...rest, version: s?.version ?? 0, office_id: office!.id, owner_id: owner!.id, currency, days: Number(f.days) };
        if (await saving.save({ id, ...body }, (header) => core.PUT('/matching/sources/{id}', { params: { path: { id }, header }, body }))) done();
      }}>
      <Fields>
        <TextField label="Name" required maxLength={80} value={f.name} onChange={(e) => set('name', e.target.value)} problem={at('name')} hint="The file of a statement names the account like this" />
        <SelectField label="Kind" value={f.kind} onChange={(e) => set('kind', e.target.value as Source['kind'])} problem={at('kind')} options={named(kinds)} />
        <FindField label="Who looks after its lines" required value={f.owner} onChange={(c) => set('owner', c)} find={findStaff} problem={at('owner_id')} hint="From this office or one above it" />
        <TextField label="Days to find out what a line is" required inputMode="numeric" value={f.days} onChange={(e) => set('days', e.target.value)} problem={at('days')} hint="1 to 365" />
        {s ? <SelectField label="State" value={f.status} onChange={(e) => set('status', e.target.value as Source['status'])} problem={at('status')} options={named({ active: 'In use', closed: 'Closed' })} /> : (
          <>
            <Loaded from={chart}>{({ items }) => (
              <AccountField label="Account in the ledger" required accounts={items.filter((a) => !a.header && a.status === 'active' && (a.kind === 'asset' || a.kind === 'liability'))}
                value={f.account_id} onChange={(a) => set('account_id', a ?? '')} problem={at('account_id')} />
            )}</Loaded>
            <CurrencyField of={currencies} value={currency} onChange={(c) => set('currency', c)} problem={at('currency')} />
            <FindField label="Office" required value={f.office} onChange={(c) => set('office', c)} find={findOffices} problem={at('office_id')} hint="Whose entries belong to this account" />
            <TextField label="First day" type="date" required value={f.starts_on} onChange={(e) => set('starts_on', e.target.value)} problem={at('starts_on')} hint="Earlier entries are left out" />
            <CheckField label="With all offices below it" checked={f.below} onChange={(e) => set('below', e.target.checked)} />
          </>
        )}
      </Fields>
      {!s && <Note>The ledger account, office, currency and first day cannot change later.</Note>}
    </Form>
  );
}
