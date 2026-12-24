'use client';

import { Fields, FindField, Note, PageHead, Table, TextField, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { sides, typed } from '@binas/staff-web/amounts';
import { findOffices, useForm, useSaving } from '@binas/staff-web/data';
import { accountName, CurrencyField, kinds, useChart, useCurrencies, type Account } from '@binas/staff-web/ledger';
import { Form, Loaded } from '@binas/staff-web/parts';

type Part = Schemas['LedgerPart'];

export function OpeningBalances() {
  const chart = useChart();
  return (
    <>
      <PageHead title="Opening balances" crumb="Ledger" />
      <Loaded from={chart}>{({ items }) => <Opening accounts={items.filter((a) => !a.header && a.status === 'active')} />}</Loaded>
    </>
  );
}

function Opening({ accounts }: { accounts: Account[] }) {
  const { f, set } = useForm({ office: undefined as Choice | undefined, currency: '', date: '', debit: [] as Part[], credit: [] as Part[] }, 'ledger.opening.book');
  const currencies = useCurrencies();
  const currency = f.currency || currencies.items[0]?.code || '';
  const saving = useSaving();
  const { at } = saving;
  const sum = sides(f.debit.map((p) => p.amount), f.credit.map((p) => p.amount), currencies.decimals(currency));
  const field = (side: 'debit' | 'credit', a: Account) => {
    const n = f[side].findIndex((p) => p.account_id === a.id);
    const wrong = n >= 0 && (at(`${side}.${n}.amount`) ?? at(`${side}.${n}.account_id`));
    return (
      <>
        <input className="input amount" inputMode="decimal" autoComplete="off" aria-label={`${side === 'debit' ? 'Debit' : 'Credit'} of ${accountName(a)}`} aria-invalid={wrong ? true : undefined} value={f[side][n]?.amount ?? ''}
          onChange={(e) => { const rest = f[side].filter((p) => p.account_id !== a.id); set(side, e.target.value ? [...rest, { account_id: a.id, amount: e.target.value }] : rest); }} />
        {wrong && <span className="field-problem" role="alert">{wrong}</span>}
      </>
    );
  };
  return (
    <Form right="ledger.opening.book" title="Balances of the old system" saving={saving} fields={['office_id', 'currency', 'date', ...(['debit', 'credit'] as const).flatMap((s) => f[s].flatMap((_, n) => [`${s}.${n}.account_id`, `${s}.${n}.amount`]))]}
      onSave={async () => {
        if (!f.office) return saving.miss('office_id');
        const clean = (list: Part[]) => list.map((p) => ({ ...p, amount: typed(p.amount) }));
        const body = { office_id: f.office.id, currency, date: f.date, debit: clean(f.debit), credit: clean(f.credit) };
        await saving.save(body, (header) => core.POST('/ledger/opening-balances', { params: { header }, body }));
      }}>
      <Note>For one office and one currency at a time. They are booked only when debit and credit are equal. A wrong list is reversed on its entry, and then booked again.</Note>
      <Fields>
        <FindField label="Office" required value={f.office} onChange={(c) => set('office', c)} find={findOffices} problem={at('office_id')} />
        <CurrencyField of={currencies} value={currency} onChange={(c) => set('currency', c)} problem={at('currency')} />
        <TextField label="Opening date" type="date" required value={f.date} onChange={(e) => set('date', e.target.value)} problem={at('date')} />
      </Fields>
      <Table label="Opening balances" rows={accounts} rowKey={(a) => a.id} total={['Total', sum.equal ? 'Balanced' : `Difference ${sum.difference}`, sum.debit, sum.credit]} columns={[
        { name: 'Account', cell: accountName },
        { name: 'Kind', cell: (a) => kinds[a.kind] },
        { name: 'Debit', right: true, cell: (a) => field('debit', a) },
        { name: 'Credit', right: true, cell: (a) => field('credit', a) },
      ]} />
    </Form>
  );
}
