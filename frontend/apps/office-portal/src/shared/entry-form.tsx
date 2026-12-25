'use client';

import { useEffect } from 'react';
import { Button, Card, Details, Fields, FindField, SelectField, TextField, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { sides, typed } from '@binas/staff-web/amounts';
import { findOffices, useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { AccountField, CurrencyField, paymentFields, takes, useCurrencies, type Account } from '@binas/staff-web/ledger';
import { Form } from '@binas/staff-web/parts';

type Part = Schemas['LedgerPart'];
type Rule = Schemas['LedgerRule'];
const line: Part = { account_id: '', amount: '' };
const first = { office: undefined as Choice | undefined, currency: '', date: '', reference: '', comment: '', payment: { payment_type_id: '' } as Schemas['LedgerPayment'], debit: [line], credit: [line] };

/** Which accounts a side may use: those of the rule, or all that take it by hand. */
const allowed = (accounts: Account[], side: 'debit' | 'credit', rule?: Rule) =>
  accounts.filter(takes(side)).filter((a) => !rule || rule[side].accounts.includes(a.id) || (a.tag !== undefined && a.tag === rule[side].tag));

/** An entry by hand, freely or after a rule. */
export function EntryForm({ accounts, rule }: { accounts: Account[]; rule?: Rule }) {
  const { f, set, setForm } = useForm(first, 'ledger.entry.book');
  const currencies = useCurrencies();
  const currency = f.currency || currencies.items[0]?.code || '';
  const types = useLoad('payment types', (signal) => core.GET('/payment-types', { signal }));
  const saving = useSaving();
  const { at } = saving;
  const list = { debit: allowed(accounts, 'debit', rule), credit: allowed(accounts, 'credit', rule) };
  const only = { debit: rule && list.debit.length === 1 ? list.debit[0]!.id : undefined, credit: rule && list.credit.length === 1 ? list.credit[0]!.id : undefined };
  // A rule with one line on each side needs the amount once.
  const once = !!rule && !rule.debit.many && !rule.credit.many;
  const parts = (side: 'debit' | 'credit') => f[side].map((p) => ({ account_id: p.account_id || only[side] || '', amount: once && side === 'credit' ? f.debit[0]!.amount : p.amount }));
  const sum = sides(parts('debit').map((p) => p.amount), parts('credit').map((p) => p.amount), currencies.decimals(currency));
  // After it was sent, the next entry starts with empty lines.
  useEffect(() => { if (saving.sent) setForm((now) => ({ ...first, office: now.office, currency: now.currency, date: now.date })); }, [saving.sent, setForm]);
  const both = ['debit', 'credit'] as const;
  return (
    <Form right="ledger.entry.book" title={rule ? rule.name : 'Entry'} saving={saving}
      fields={['office_id', 'currency', 'date', 'reference', 'comment', 'payment', ...both.flatMap((s) => f[s].flatMap((_, n) => [`${s}.${n}.account_id`, `${s}.${n}.amount`]))]} onSave={async () => {
        const send = (side: 'debit' | 'credit') => parts(side).map((p) => ({ account_id: p.account_id, amount: typed(p.amount) }));
        const wrong = both.flatMap((s) => send(s).flatMap((p, n) => p.account_id ? [] : [`${s}.${n}.account_id`]))[0];
        const missing = !f.office ? 'office_id' : wrong ?? both.flatMap((s) => send(s).flatMap((p, n) => p.amount ? [] : [`${s}.${n}.amount`]))[0];
        if (missing) return saving.miss(missing);
        const text = (t?: string) => t?.trim() || undefined;
        const body = {
          office_id: f.office!.id, currency, date: f.date || undefined, rule_id: rule?.id, reference: text(f.reference), comment: text(f.comment), debit: send('debit'), credit: send('credit'),
          payment: f.payment.payment_type_id ? Object.fromEntries(Object.entries(f.payment).filter(([, v]) => v)) as typeof f.payment : undefined,
        };
        await saving.save(body, (header) => core.POST('/ledger/entries', { params: { header }, body }));
      }}>
      {rule?.description && <p>{rule.description}</p>}
      <Fields>
        <FindField label="Office" required value={f.office} onChange={(c) => set('office', c)} find={findOffices} problem={at('office_id')} />
        <CurrencyField of={currencies} value={currency} onChange={(c) => set('currency', c)} problem={at('currency')} />
        <TextField label="Date" type="date" value={f.date} onChange={(e) => set('date', e.target.value)} hint="Empty for the business date. Earlier days only while they are open" problem={at('date')} />
        <TextField label="Reference number" maxLength={60} value={f.reference} onChange={(e) => set('reference', e.target.value)} problem={at('reference')} />
      </Fields>
      {both.map((side) => (
        <fieldset key={side} className="line">
          <legend>{side === 'debit' ? 'Debit' : 'Credit'}</legend>
          {f[side].map((p, n) => {
            const change = (more: Partial<Part>) => set(side, f[side].map((x, i) => i === n ? { ...x, ...more } : x));
            const name = f[side].length > 1 ? ` ${n + 1}` : '';
            return (
              <div key={n} className="entry-line">
                <AccountField label={`Account${name}`} required accounts={list[side]} value={p.account_id || only[side]} onChange={(id) => change({ account_id: id ?? '' })} problem={at(`${side}.${n}.account_id`)} />
                {!(once && side === 'credit') && <TextField label={`Amount${name}`} required inputMode="decimal" autoComplete="off" value={p.amount} onChange={(e) => change({ amount: e.target.value })} problem={at(`${side}.${n}.amount`)} />}
                {f[side].length > 1 && <Button onClick={() => set(side, f[side].filter((_, i) => i !== n))} aria-label={`Take out ${side} line ${n + 1}`}>Take out</Button>}
              </div>
            );
          })}
          {(!rule || rule[side].many) && <div className="row"><Button onClick={() => set(side, [...f[side], line])}>Add {side} line</Button></div>}
        </fieldset>
      ))}
      <Fields>
        <SelectField label="Payment type" value={f.payment.payment_type_id} onChange={(e) => set('payment', { ...f.payment, payment_type_id: e.target.value })} problem={at('payment')}
          options={[{ value: '', name: 'None' }, ...(types.data?.items ?? []).filter((t) => t.status === 'active').map((t) => ({ value: t.id, name: t.name }))]} />
        {f.payment.payment_type_id && paymentFields.map(([key, name]) => <TextField key={key} label={name} maxLength={40} value={f.payment[key] ?? ''} onChange={(e) => set('payment', { ...f.payment, [key]: e.target.value })} />)}
        <TextField label="Comment" maxLength={300} value={f.comment} onChange={(e) => set('comment', e.target.value)} problem={at('comment')} />
      </Fields>
      <Card><div aria-live="polite"><Details items={[['Debit', sum.debit], ['Credit', sum.credit], ['Difference', `${sum.difference}${sum.equal ? ', balanced' : ''}`]]} /></div></Card>
    </Form>
  );
}
