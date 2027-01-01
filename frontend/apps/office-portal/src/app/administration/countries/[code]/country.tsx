'use client';

import { useRouter } from 'next/navigation';
import { useState, type ReactNode } from 'react';
import { Button, CheckField, Fields, Note, PageHead, SelectField, Table, Tabs, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { Form, fullDay, Loaded } from '@binas/staff-web/parts';

type Country = Schemas['Country'];
type Rules = Schemas['CountryRules'];
type Tax = Schemas['Tax'];

export function Country({ code }: { code: string }) {
  const list = useLoad('countries', (signal) => core.GET('/countries', { signal }));
  return (
    <Loaded from={list}>
      {({ items }) => {
        if (code === 'new') return <Edit countries={items} again={list.again} />;
        const c = items.find((x) => x.code === code);
        return c ? <Edit key={c.version} country={c} countries={items} again={list.again} /> : <Note tone="bad">This country is not set up.</Note>;
      }}
    </Loaded>
  );
}

const start: Rules = {
  time_zone: 'UTC', calendar: 'gregorian', date_format: 'day_month_year', number_format: 'comma_point', week_start: 'monday', year_start: '01-01', phone_code: '', phone_length: 9,
  languages: [{ code: 'en', name: 'English', own_name: 'English', default: true, client_app: true, staff: true }], id_types: [], address_levels: [],
  working_days: [true, true, true, true, true, false, false], day_off: 'next_working_day', extend_daily_loans: false,
};

/** Every region the browser knows by name, so any country of the world can be chosen without a list in this program. */
function worldCountries() {
  const names = new Intl.DisplayNames('en', { type: 'region', fallback: 'none' });
  const letters = [...'ABCDEFGHIJKLMNOPQRSTUVWXYZ'];
  const not = new Set(['EU', 'EZ', 'UN', 'XA', 'XB', 'ZZ', 'QO']);
  return letters.flatMap((a) => letters.map((b) => a + b)).flatMap((code) => {
    const name = names.of(code);
    return name && !not.has(code) ? [{ value: code, name }] : [];
  }).sort((a, b) => a.name.localeCompare(b.name));
}

const choose = (...list: [string, string][]) => list.map(([value, name]) => ({ value, name }));

function Edit({ country: c, countries, again }: { country?: Country; countries: Country[]; again: () => void }) {
  const router = useRouter();
  const [code, setCode] = useState(c?.code ?? '');
  const [like, setLike] = useState('');
  const { f, set, setForm } = useForm({ name: c?.name ?? '', base_currency: c?.base_currency ?? '', status: c?.status ?? ('draft' as const), rules: c?.rules ?? start }, 'organisation.country.save');
  const [world] = useState(() => c ? [] : worldCountries().filter((w) => !countries.some((x) => x.code === w.value)));
  const [zones] = useState(() => ['UTC', ...Intl.supportedValuesOf('timeZone')]);
  const currencies = useLoad('currencies', (signal) => core.GET('/currencies', { signal })).data?.items ?? [];
  const saving = useSaving();
  const { at } = saving;
  const r = f.rules;
  const rule = <K extends keyof Rules>(key: K, value: Rules[K]) => setForm((now) => ({ ...now, rules: { ...now.rules, [key]: value } }));
  const inList = <K extends 'languages' | 'id_types'>(key: K, i: number, value: Partial<Rules[K][number]>) =>
    rule(key, r[key].map((old, n) => n === i ? { ...old, ...value } : old) as Rules[K]);
  const without = <K extends 'languages' | 'id_types'>(key: K, i: number) => rule(key, r[key].filter((_, n) => n !== i) as Rules[K]);
  const save = async () => {
    const body = { version: c?.version ?? 0, ...f };
    if (await saving.save({ code, ...body }, (header) => core.PUT('/countries/{country}', { params: { path: { country: code }, header }, body }))) {
      if (c) again(); else router.push(`/administration/countries/${code}`);
    }
  };
  const form = (title: string, fields: string[], content: ReactNode) => <Form right="organisation.country.save" title={title} saving={saving} fields={fields} onSave={save}>{content}</Form>;
  return (
    <>
      <PageHead title={c?.name ?? 'New country'} crumb="Countries" />
      <Tabs label="Country" items={[
        { name: 'General', content: form('General', ['code', 'name', 'base_currency', 'status', 'rules.time_zone', 'rules.year_start', 'rules.phone_code', 'rules.phone_length'], (
          <Fields>
            {!c && <SelectField label="Country" required value={code} problem={at('code')} options={[{ value: '', name: 'Choose' }, ...world]}
              onChange={(e) => { setCode(e.target.value); set('name', world.find((w) => w.value === e.target.value)?.name ?? ''); }} />}
            {!c && <SelectField label="Copy the rules of" value={like} options={[{ value: '', name: 'No country' }, ...countries.map((x) => ({ value: x.code, name: x.name }))]}
              onChange={(e) => { setLike(e.target.value); set('rules', countries.find((x) => x.code === e.target.value)?.rules ?? start); }} />}
            <TextField label="Name" required maxLength={60} value={f.name} onChange={(e) => set('name', e.target.value)} problem={at('name')} />
            <SelectField label="Base currency" required value={f.base_currency} disabled={!!c?.offices} onChange={(e) => set('base_currency', e.target.value)} problem={at('base_currency')}
              hint={c?.offices ? 'It stays, because this country has offices' : 'Add the currency first'}
              options={[{ value: '', name: 'Choose' }, ...currencies.map((x) => ({ value: x.code, name: `${x.name}, ${x.code}` }))]} />
            <SelectField label="Status" value={f.status} onChange={(e) => set('status', e.target.value as 'draft')} problem={at('status')} options={choose(['draft', 'Draft'], ['active', 'Active'])} />
            <SelectField label="Time zone" required value={r.time_zone} onChange={(e) => rule('time_zone', e.target.value)} problem={at('rules.time_zone')}
              options={(zones.includes(r.time_zone) ? zones : [r.time_zone, ...zones]).map((z) => ({ value: z, name: z.replaceAll('_', ' ') }))} />
            <SelectField label="Calendar shown" value={r.calendar} onChange={(e) => rule('calendar', e.target.value as Rules['calendar'])} options={choose(['gregorian', 'Gregorian'], ['ethiopian', 'Ethiopian'], ['both', 'Both'])} />
            <SelectField label="Date format" value={r.date_format} onChange={(e) => rule('date_format', e.target.value as Rules['date_format'])} options={choose(['day_month_year', '23 Dec 2026'], ['year_month_day', '2026-12-23'])} />
            <SelectField label="Number format" value={r.number_format} onChange={(e) => rule('number_format', e.target.value as Rules['number_format'])} options={choose(['comma_point', '1,234.56'], ['space_comma', '1 234,56'], ['point_comma', '1.234,56'])} />
            <SelectField label="First day of the week" value={r.week_start} onChange={(e) => rule('week_start', e.target.value as Rules['week_start'])} options={choose(['monday', 'Monday'], ['saturday', 'Saturday'], ['sunday', 'Sunday'])} />
            <TextField label="Financial year starts" required hint="Month and day, for example 07-08" value={r.year_start} onChange={(e) => rule('year_start', e.target.value)} problem={at('rules.year_start')} />
            <TextField label="Phone code" required inputMode="numeric" value={r.phone_code} onChange={(e) => rule('phone_code', e.target.value)} problem={at('rules.phone_code')} />
            <TextField label="Phone number length" required inputMode="numeric" hint="Digits after the code" value={r.phone_length || ''} onChange={(e) => rule('phone_length', Number(e.target.value.replace(/\D/g, '')))} problem={at('rules.phone_length')} />
          </Fields>
        )) },
        { name: 'Languages', content: form('Languages', [], <>
          {r.languages.map((l, i) => (
            <Fields key={i}>
              <TextField label="Language" required maxLength={60} value={l.name} onChange={(e) => inList('languages', i, { name: e.target.value })} problem={at(`rules.languages.${i}.name`)} />
              <TextField label="Name in the app" required maxLength={60} value={l.own_name} onChange={(e) => inList('languages', i, { own_name: e.target.value })} problem={at(`rules.languages.${i}.own_name`)} />
              <TextField label="Code" required maxLength={11} value={l.code} onChange={(e) => inList('languages', i, { code: e.target.value })} problem={at(`rules.languages.${i}.code`)} />
              <div className="row">
                <CheckField label="Default" checked={l.default} onChange={() => rule('languages', r.languages.map((old, n) => ({ ...old, default: n === i })))} />
                <CheckField label="Client app" checked={l.client_app} onChange={(e) => inList('languages', i, { client_app: e.target.checked })} />
                <CheckField label="Staff portals" checked={l.staff} onChange={(e) => inList('languages', i, { staff: e.target.checked })} />
              </div>
              <Button disabled={l.default} onClick={() => without('languages', i)}>Remove {l.name || 'this language'}</Button>
            </Fields>
          ))}
          <div className="row"><Button onClick={() => rule('languages', [...r.languages, { code: '', name: '', own_name: '', default: false, client_app: true, staff: false }])}>Add language</Button></div>
        </>) },
        { name: 'ID and address', content: form('ID types and address', ['rules.address_levels'], <>
          {r.id_types.map((t, i) => (
            <Fields key={i}>
              <TextField label="ID type" required maxLength={60} value={t.name} onChange={(e) => inList('id_types', i, { name: e.target.value })} problem={at(`rules.id_types.${i}.name`)} />
              <TextField label="Format" maxLength={40} hint="9 is a digit, A a letter, * both. Empty takes all" value={t.format} onChange={(e) => inList('id_types', i, { format: e.target.value })} />
              <SelectField label="Needed for" value={t.needed_for} onChange={(e) => inList('id_types', i, { needed_for: e.target.value as 'any_client' })}
                options={choose(['any_client', 'Any client'], ['foreign_clients', 'Foreign clients'], ['companies', 'Companies'])} />
              <Button onClick={() => without('id_types', i)}>Remove {t.name || 'this type'}</Button>
            </Fields>
          ))}
          <div className="row"><Button onClick={() => rule('id_types', [...r.id_types, { name: '', format: '', needed_for: 'any_client' }])}>Add ID type</Button></div>
          <TextField label="Address levels" hint="From the largest to the smallest, with commas between" problem={at('rules.address_levels')}
            defaultValue={r.address_levels.join(', ')} onBlur={(e) => rule('address_levels', e.target.value.split(',').map((x) => x.trim()).filter(Boolean))} />
        </>) },
        { name: 'Tax and pension', content: c ? <Taxes country={c.code} /> : <Note>Save the country first.</Note> },
        { name: 'Payments', content: <Note>Payment partners of a country are set up under Partners in a later stage.</Note> },
        { name: 'Reports to the regulator', content: <Note>These come with the report base (piece 1M).</Note> },
      ]} />
    </>
  );
}

function Taxes({ country }: { country: string }) {
  const list = useLoad(`taxes ${country}`, (signal) => core.GET('/countries/{country}/taxes', { params: { path: { country } }, signal }));
  const [edit, setEdit] = useState<Tax | 'new'>();
  return (
    <Loaded from={list}>
      {({ items }) => (
        <>
          <Table label="Tax and pension" rows={items} rowKey={(t) => t.from!} empty="No rates yet. Your tax adviser confirms them before the first day with real clients." columns={[
            { name: 'Valid from', cell: (t) => fullDay(t.from!) },
            { name: 'Tax on interest', right: true, cell: (t) => `${t.rules.interest_tax}%` },
            { name: 'Pension, staff', right: true, cell: (t) => `${t.rules.pension_staff}%` },
            { name: 'Pension, company', right: true, cell: (t) => `${t.rules.pension_company}%` },
            { name: 'Income tax', cell: (t) => t.rules.income_bands.map((b) => `${b.rate}% above ${b.above}`).join(', ') },
          ]} />
          {edit
            ? <TaxForm country={country} like={items[0]?.rules} done={() => { setEdit(undefined); list.again(); }} cancel={() => setEdit(undefined)} />
            : <div className="row"><Button onClick={() => setEdit('new')}>New rates from a date</Button></div>}
        </>
      )}
    </Loaded>
  );
}

function TaxForm({ country, like, done, cancel }: { country: string; like?: Schemas['TaxRules']; done: () => void; cancel: () => void }) {
  const [from, setFrom] = useState('');
  const { f, set } = useForm(like ?? { interest_tax: '', pension_staff: '', pension_company: '', income_bands: [{ above: '0', rate: '0' }] });
  const saving = useSaving();
  const { at } = saving;
  const band = (i: number, b: Partial<Schemas['TaxBand']>) => set('income_bands', f.income_bands.map((old, n) => n === i ? { ...old, ...b } : old));
  return (
    <Form right="organisation.country_tax.save" title="New rates" saving={saving} fields={['from', 'rules.interest_tax', 'rules.pension_staff', 'rules.pension_company']} onCancel={cancel} onSave={async () => {
      const body = { version: 0, rules: f };
      if (await saving.save({ country, from, ...body }, (header) => core.PUT('/countries/{country}/taxes/{from}', { params: { path: { country, from }, header }, body }))) done();
    }}>
      <Fields>
        <TextField label="Valid from" type="date" required value={from} onChange={(e) => setFrom(e.target.value)} problem={at('from')} />
        <TextField label="Tax on interest, %" required inputMode="decimal" value={f.interest_tax} onChange={(e) => set('interest_tax', e.target.value)} problem={at('rules.interest_tax')} />
        <TextField label="Pension, staff part, %" required inputMode="decimal" value={f.pension_staff} onChange={(e) => set('pension_staff', e.target.value)} problem={at('rules.pension_staff')} />
        <TextField label="Pension, company part, %" required inputMode="decimal" value={f.pension_company} onChange={(e) => set('pension_company', e.target.value)} problem={at('rules.pension_company')} />
      </Fields>
      <h3>Income tax of staff</h3>
      {f.income_bands.map((b, i) => (
        <Fields key={i}>
          <TextField label="Monthly income above" inputMode="decimal" value={b.above} onChange={(e) => band(i, { above: e.target.value })} problem={at(`rules.income_bands.${i}.above`)} />
          <TextField label="Rate, %" inputMode="decimal" value={b.rate} onChange={(e) => band(i, { rate: e.target.value })} problem={at(`rules.income_bands.${i}.rate`)} />
          <Button disabled={i === 0} onClick={() => set('income_bands', f.income_bands.filter((_, n) => n !== i))}>Remove band {i + 1}</Button>
        </Fields>
      ))}
      <div className="row"><Button onClick={() => set('income_bands', [...f.income_bands, { above: '', rate: '' }])}>Add a band</Button></div>
    </Form>
  );
}
