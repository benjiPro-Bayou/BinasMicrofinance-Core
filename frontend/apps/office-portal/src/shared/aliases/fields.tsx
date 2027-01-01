'use client';

import { Note, SelectField } from '@binas/ui-web';
import { amount } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { useLoad } from '@binas/staff-web/data';

/** The savings accounts of a client that an alias can pay into, and the choice: one for each currency, the main one first. */
export function usePaysInto(client: string, value: string[], onChange: (value: string[]) => void, problem?: string) {
  const { data, problem: wrong } = useLoad(`accounts for an alias ${client}`, (signal) => core.GET('/accounts', { params: { query: { client, kind: 'savings', limit: 100 } }, signal }));
  const usable = (data?.items ?? []).filter((a) => a.status === 'active' || a.status === 'dormant');
  const currencies = [...new Set(usable.map((a) => a.currency))];
  const of = (currency: string) => usable.find((a) => a.currency === currency && value.includes(a.id))?.id ?? '';
  const chosen = currencies.filter(of);
  const main = usable.find((a) => a.id === value[0])?.currency;
  const choose = (currency: string, id: string) => {
    const others = value.filter((v) => v !== of(currency));
    onChange(!id ? others : main === currency ? [id, ...others] : [...others, id]);
  };
  return (
    <>
      {wrong && <Note tone="bad">{wrong.text}</Note>}
      {data && !usable.length && <Note tone="wait">This client has no savings account in use yet.</Note>}
      {currencies.map((c, n) => (
        <SelectField key={c} label={currencies.length > 1 ? `Pays into, for ${c}` : 'Pays into'} required={currencies.length === 1} value={of(c)} onChange={(e) => choose(c, e.target.value)} problem={n === 0 ? problem : undefined}
          options={[{ value: '', name: currencies.length > 1 ? `No money in ${c}` : 'Choose' }, ...usable.filter((a) => a.currency === c).map((a) => ({ value: a.id, name: `${a.number}, ${a.product.name}, ${a.currency} ${amount(a.balance)}` }))]} />
      ))}
      {chosen.length > 1 && <SelectField label="Main account" value={main ?? ''} onChange={(e) => onChange([of(e.target.value), ...value.filter((v) => v !== of(e.target.value))])} options={chosen.map((c) => ({ value: c, name: c }))} />}
    </>
  );
}
