'use client';

import { useRouter } from 'next/navigation';
import { useState } from 'react';
import { CheckField, Fields, Note, PageHead, SelectField, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { Form, Loaded } from '@binas/staff-web/parts';
import { uses } from '../currencies';

type Currency = Schemas['Currency'];
type Use = Schemas['CurrencyUse'];

export function Currency({ code }: { code: string }) {
  const list = useLoad('currencies', (signal) => core.GET('/currencies', { signal }));
  return (
    <Loaded from={list}>
      {({ items }) => {
        if (code === 'new') return <Edit known={items} again={list.again} />;
        const c = items.find((x) => x.code === code);
        return c ? <Edit key={c.version} currency={c} known={items} again={list.again} /> : <Note tone="bad">This currency is not set up.</Note>;
      }}
    </Loaded>
  );
}

function Edit({ currency: c, known, again }: { currency?: Currency; known: Currency[]; again: () => void }) {
  const router = useRouter();
  const [code, setCode] = useState(c?.code ?? '');
  const { f, set, setForm } = useForm({
    name: c?.name ?? '', symbol: c?.symbol ?? '', decimals: c?.decimals ?? 2, rounding: c?.rounding ?? ('half_up' as const), cash_step: c?.cash_step ?? '',
    uses: c?.uses ?? ([] as Use[]), notes: c?.notes.join(' ') ?? '', status: c?.status ?? ('draft' as const),
  }, 'organisation.currency.save');
  // The names and decimals come from the browser as a proposal. A currency it does not know can be typed.
  const [world] = useState(() => {
    const names = new Intl.DisplayNames('en', { type: 'currency' });
    return Intl.supportedValuesOf('currency').filter((x) => !known.some((k) => k.code === x)).map((x) => ({ value: x, name: `${names.of(x)}, ${x}` })).sort((a, b) => a.name.localeCompare(b.name));
  });
  const choose = (value: string) => {
    const x = value.toUpperCase().slice(0, 3);
    setCode(x);
    if (!world.some((w) => w.value === x)) return;
    const part = (type: string, currencyDisplay: 'narrowSymbol' | 'name') => new Intl.NumberFormat('en', { style: 'currency', currency: x, currencyDisplay }).formatToParts(1).find((p) => p.type === type)?.value ?? '';
    const decimals = new Intl.NumberFormat('en', { style: 'currency', currency: x }).resolvedOptions().maximumFractionDigits ?? 2;
    setForm((now) => ({ ...now, name: new Intl.DisplayNames('en', { type: 'currency' }).of(x) ?? '', symbol: part('currency', 'narrowSymbol'), decimals }));
  };
  const saving = useSaving();
  const { at } = saving;
  const lasting = !!c && c.status !== 'draft';
  return (
    <>
      <PageHead title={c?.name ?? 'New currency'} crumb="Currencies" />
      <Form right="organisation.currency.save" title={c?.code} saving={saving} fields={['code', 'name', 'decimals', 'cash_step', 'notes', 'status']} onSave={async () => {
        const body = { ...f, version: c?.version ?? 0, cash_step: f.cash_step || undefined, notes: f.notes.split(/[\s,]+/).filter(Boolean) };
        if (await saving.save({ code, ...body }, (header) => core.PUT('/currencies/{currency}', { params: { path: { currency: code }, header }, body }))) {
          if (c) again(); else router.push(`/administration/currencies/${code}`);
        }
      }}>
        <Fields>
          {!c && <SelectField label="Currency" value={world.some((w) => w.value === code) ? code : ''} onChange={(e) => choose(e.target.value)} options={[{ value: '', name: 'Choose, or type a code' }, ...world]} />}
          {!c && <TextField label="Code" required hint="Three letters, ISO 4217" value={code} onChange={(e) => choose(e.target.value)} problem={at('code')} />}
          <TextField label="Name" required maxLength={60} value={f.name} onChange={(e) => set('name', e.target.value)} problem={at('name')} />
          <TextField label="Symbol" maxLength={8} value={f.symbol} onChange={(e) => set('symbol', e.target.value)} />
          <SelectField label="Decimals" required disabled={lasting} hint="They stay once it is active" value={String(f.decimals)} onChange={(e) => set('decimals', Number(e.target.value))} problem={at('decimals')}
            options={[0, 1, 2, 3, 4, 5, 6].map((n) => ({ value: String(n), name: String(n) }))} />
          <SelectField label="Rounding" disabled={lasting} value={f.rounding} onChange={(e) => set('rounding', e.target.value as 'half_up')}
            options={[{ value: 'half_up', name: '0.125 becomes 0.13' }, { value: 'half_even', name: '0.125 becomes 0.12 (even)' }]} />
          <TextField label="Round cash to" inputMode="decimal" hint="The smallest amount paid in cash" value={f.cash_step} onChange={(e) => set('cash_step', e.target.value)} problem={at('cash_step')} />
          <SelectField label="Status" value={f.status} onChange={(e) => set('status', e.target.value as 'draft')} problem={at('status')}
            options={[...(lasting ? [] : [{ value: 'draft', name: 'Draft' }]), { value: 'active', name: 'Active' }, { value: 'inactive', name: 'Inactive' }]} />
          <TextField wide label="Notes and coins for the cash count" hint="With a space between, for example 200 100 50 0.50" value={f.notes} onChange={(e) => set('notes', e.target.value)} problem={at('notes')} />
        </Fields>
        <h3>What it is used for</h3>
        <div className="row">
          {(Object.keys(uses) as Use[]).map((u) => (
            <CheckField key={u} label={uses[u]} checked={f.uses.includes(u)} onChange={(e) => set('uses', e.target.checked ? [...f.uses, u] : f.uses.filter((x) => x !== u))} />
          ))}
        </div>
      </Form>
    </>
  );
}
