'use client';

import { Chip, Fields, Figures, Note, SelectField, Table, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount, typed } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { Form, Loaded } from '@binas/staff-web/parts';
import { limitNames } from '@binas/staff-web/loans/words';

type Rules = Schemas['LoanRules'];
const right = 'loans.rule.save';
const shares = { debt_most: 'All loans of a client, % of the income', one_client: 'One client, % of the own capital', connected: 'Connected clients, % of the own capital', staff: 'Staff and directors, % of the own capital', sector: 'One business sector, % of all loans', sector_from: 'The limit of a sector counts above' } as const;

export function Limits() {
  const limits = useLoad('limits', (signal) => core.GET('/loan-limits', { signal }));
  const rules = useLoad('loan rules', (signal) => core.GET('/loan-rules', { signal }));
  return (
    <>
      <Loaded from={limits}>{(l) => (
        <>
          <Figures items={[{ name: 'Own capital in the books', value: amount(l.capital), note: l.currency }, { name: 'Approved loans', value: amount(l.loans), note: l.currency }]} />
          <Table label="Lending limits" rows={l.items} rowKey={(i) => i.what} empty="There are no limits." columns={[
            { name: 'Limit', cell: (i) => limitNames[i.what] },
            { name: 'Percent', right: true, cell: (i) => `${i.limit}%` },
            { name: l.currency, right: true, cell: (i) => i.money && amount(i.money) },
            { name: 'Most used now', right: true, cell: (i) => i.used && amount(i.used) },
            { name: 'By', cell: (i) => i.by },
            // Only for the colour: the core compares the exact amounts. A sector has no limit while there are few loans.
            { name: 'State', cell: (i) => (i.what === 'sector' && Number(l.loans) <= Number(rules.data?.sector_from ?? 0) ? <Chip>Does not count yet</Chip> : Number(i.used ?? 0) > Number(i.money ?? 0) ? <Chip tone="bad">Above</Chip> : <Chip tone="good">Within</Chip>) },
          ]} />
          <Note>Only approved applications count until loans are paid out in this system.</Note>
        </>
      )}</Loaded>
      <Loaded from={rules}>{(r) => <RulesForm key={r.version} rules={r} done={() => { rules.again(); limits.again(); }} />}</Loaded>
    </>
  );
}

function RulesForm({ rules, done }: { rules: Rules; done: () => void }) {
  const { f, set } = useForm({ debt_most: '', one_client: '', connected: '', staff: '', sector: '', sector_from: '', ...rules }, right);
  const saving = useSaving();
  const names = Object.keys(shares) as (keyof typeof shares)[];
  const whole = (name: 'offer_days' | 'cooling_off_days', label: string, hint: string) => (
    <TextField label={label} required inputMode="numeric" value={Number.isNaN(f[name]) ? '' : String(f[name])} onChange={(e) => set(name, Number.parseInt(e.target.value.replace(/\D/g, ''), 10))} problem={saving.at(name)} hint={hint} />
  );
  return (
    <Form title="Rules" right={right} saving={saving} fields={[...names, 'offer_days', 'cooling_off_days']} onSave={async () => {
      const body: Rules = { version: rules.version, debt_above: f.debt_above, offer_days: f.offer_days, cooling_off_days: f.cooling_off_days, ...Object.fromEntries(names.map((n) => [n, typed(f[n] ?? '') || undefined])) };
      if (await saving.save(body, (header) => core.PUT('/loan-rules', { params: { header }, body }))) done();
    }}>
      {rules.version === 0 && <Note tone="wait">These are samples. The compliance office must compare them with the rules of the central bank.</Note>}
      <Fields>
        {names.map((n) => <TextField key={n} label={shares[n]} inputMode="decimal" autoComplete="off" value={f[n] ?? ''} onChange={(e) => set(n, e.target.value)} problem={saving.at(n)} hint="Empty: no limit" />)}
        <SelectField label="Above the share of debt" value={f.debt_above} onChange={(e) => set('debt_above', e.target.value as Rules['debt_above'])} options={[{ value: 'committee', name: 'The credit committee decides' }, { value: 'refuse', name: 'There is no loan' }]} />
        {whole('offer_days', 'Days to accept', 'So long the client can say yes')}
        {whole('cooling_off_days', 'Days to change the mind', 'After the money is paid out')}
      </Fields>
    </Form>
  );
}
