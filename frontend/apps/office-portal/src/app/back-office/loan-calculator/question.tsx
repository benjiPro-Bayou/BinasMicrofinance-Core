'use client';

import { Fields, FindField, SelectField, TextField, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount, typed } from '@binas/staff-web/amounts';
import { findOffices } from '@binas/staff-web/data';

export type Products = Schemas['CalculatorProductList'];
export type Question = Schemas['LoanQuestion'];
type Own = Schemas['LoanOwnTerms'];
export type Way = Own['amortization'] | 'flat';

/** The ways to pay back, in the order of the approved screen. */
export const ways: { value: Way; name: string }[] = [
  { value: 'installments', name: 'Equal installments' }, { value: 'principal', name: 'Equal principal' }, { value: 'flat', name: 'Flat interest' },
  { value: 'balloon', name: 'Balloon at the end' }, { value: 'interest', name: 'Only interest, principal at the end' }, { value: 'end', name: 'One payment at the end' },
];
export const often = [
  { value: '1 weeks', name: 'Weekly' }, { value: '2 weeks', name: 'Every 2 weeks' }, { value: '1 months', name: 'Monthly' }, { value: '3 months', name: 'Quarterly' }, { value: '12 months', name: 'Yearly' },
];

export type Asked = {
  product: string; office?: Choice; amount: string; count: string; rate: string; date: string; first: string;
  currency: string; often: string; way: Way; balloon: string; grace: string; fee: string; feeFrom: Own['fee_from'];
};

export const productOf = (all: Products, asked: Asked) => all.items.find((p) => p.id === asked.product);

/** A product fills in its usual terms. */
export function take(all: Products, asked: Asked, id: string): Asked {
  const p = all.items.find((x) => x.id === id);
  return p ? { ...asked, product: id, amount: amount(p.amount_usual), count: String(p.count_usual), rate: p.rate_usual ?? '' } : { ...asked, product: '' };
}

export function begin(all: Products): Asked {
  const empty: Asked = { product: '', amount: '40,000.00', count: '12', rate: '18', date: all.today, first: '', currency: all.currencies[0] ?? '', often: '1 months', way: 'installments', balloon: '30', grace: '', fee: '', feeFrom: 'apart' };
  return all.items[0] ? take(all, empty, all.items[0].id) : empty;
}

/** What is asked, as the core wants it. Empty fields are left out, and the core says when one is needed. */
export function send(all: Products, a: Asked, change: Partial<Asked> = {}): Question {
  const f = { ...a, ...change };
  const p = productOf(all, f);
  const text = (t: string) => typed(t) || undefined;
  const number = (t: string) => (/^\d{1,3}$/.test(typed(t)) ? Number(typed(t)) : undefined);
  const [every, unit] = f.often.split(' ') as [string, Own['unit']];
  return {
    ...(p ? { product_id: p.id } : { own: {
      currency: f.currency, days_year: '360', days_month: '30', every: Number(every), unit, method: f.way === 'flat' ? 'flat' : 'declining', amortization: f.way === 'flat' ? 'installments' : f.way,
      balloon_percent: f.way === 'balloon' ? text(f.balloon) : undefined, grace_principal: number(f.grace), fee: text(f.fee), fee_from: f.feeFrom,
    } }),
    office_id: f.office?.id, amount: text(f.amount), count: number(f.count), rate: p && p.rate_kind !== 'fixed' ? undefined : text(f.rate), date: f.date || all.today, first: f.first || undefined,
  };
}

/** The terms of a loan. A product sets most of them itself. */
export function AskFor({ all, asked, onChange, at, without = [] }: {
  all: Products; asked: Asked; onChange: (a: Asked) => void;
  /** The problem of a field, by its name in the question. */
  at: (field: string) => string | undefined;
  without?: ('amount' | 'count' | 'way')[];
}) {
  const p = productOf(all, asked);
  const set = <K extends keyof Asked>(key: K, value: Asked[K]) => onChange({ ...asked, [key]: value });
  const between = (least?: string | number, most?: string | number) => (least !== undefined && most !== undefined ? `${amount(String(least))} to ${amount(String(most))}` : most !== undefined ? `At most ${amount(String(most))}` : least !== undefined ? `At least ${amount(String(least))}` : undefined);
  return (
    <Fields>
      <SelectField label="Product" value={asked.product} onChange={(e) => onChange(take(all, asked, e.target.value))} problem={at('product_id')} options={[...all.items.map((x) => ({ value: x.id, name: x.name })), { value: '', name: 'No product, own terms' }]} />
      {!without.includes('amount') && <TextField label={`Amount${p ? `, ${p.currency}` : ''}`} required inputMode="decimal" autoComplete="off" value={asked.amount} onChange={(e) => set('amount', e.target.value)} hint={p && between(p.amount_least, p.amount_most)} problem={at('amount')} />}
      {!p && <SelectField label="Currency" required value={asked.currency} onChange={(e) => set('currency', e.target.value)} options={all.currencies.map((value) => ({ value, name: value }))} problem={at('own.currency')} />}
      {!without.includes('count') && <TextField label="Number of payments" required inputMode="numeric" autoComplete="off" value={asked.count} onChange={(e) => set('count', e.target.value)} hint={p && between(p.count_least, p.count_most)} problem={at('count')} />}
      {(!p || p.rate_kind === 'fixed') && <TextField label={p?.rate_per === 'month' ? 'Interest % a month' : 'Interest % a year'} required inputMode="decimal" autoComplete="off" value={asked.rate} onChange={(e) => set('rate', e.target.value)} hint={p && between(p.rate_least, p.rate_most)} problem={at('rate')} />}
      {!p && (
        <>
          {!without.includes('way') && <SelectField label="Way to pay back" required value={asked.way} onChange={(e) => set('way', e.target.value as Way)} options={ways} problem={at('own.amortization')} />}
          {asked.way === 'balloon' && !without.includes('way') && <TextField label="Paid at the end, %" required inputMode="decimal" value={asked.balloon} onChange={(e) => set('balloon', e.target.value)} problem={at('own.balloon_percent')} />}
          <SelectField label="How often" required value={asked.often} onChange={(e) => set('often', e.target.value)} options={often} />
          {!without.includes('way') && <TextField label="No principal for" inputMode="numeric" value={asked.grace} onChange={(e) => set('grace', e.target.value)} hint="So many payments at the start" problem={at('own.grace_principal')} />}
          <TextField label="Fee" inputMode="decimal" autoComplete="off" value={asked.fee} onChange={(e) => set('fee', e.target.value)} problem={at('own.fee')} />
          {typed(asked.fee) && <SelectField label="The fee is" value={asked.feeFrom} onChange={(e) => set('feeFrom', e.target.value as Asked['feeFrom'])} options={[{ value: 'apart', name: 'Paid apart' }, { value: 'deducted', name: 'Taken from the loan' }, { value: 'added', name: 'Added to the loan' }]} />}
        </>
      )}
      <TextField label="Paid out on" type="date" required value={asked.date} onChange={(e) => set('date', e.target.value)} problem={at('date')} />
      <TextField label="First payment" type="date" value={asked.first} onChange={(e) => set('first', e.target.value)} hint="Empty: one period later" problem={at('first')} />
      <FindField label="Office" value={asked.office} onChange={(c) => set('office', c)} find={findOffices} placeholder="No holidays" problem={at('office_id')} />
    </Fields>
  );
}
