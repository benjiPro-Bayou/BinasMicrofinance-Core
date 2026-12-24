'use client';

import { Button, CheckField, Fields, SelectField, Table, TextArea, TextField, type Option } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '../../core';
import { amount, typed } from '../amounts';
import { useLoad } from '../data';
import { AccountField, type Account } from '../ledger';
import { fullDay } from '../parts';
import { begin, fits, shown, type Field, type Item, type Values } from './kinds';

/** What the fields of a form can point to. */
export type Choices = {
  accounts: Account[];
  currencies: Option[];
  funds: Option[];
  paymentTypes: Option[];
  items: Record<string, Item[]>;
};

const all = (fields: Field[]): Field[] => fields.flatMap((f) => [f, ...all(f.fields ?? [])]);
const paths = { product: '/products/{kind}', price: '/prices/{kind}', risk: '/risk-rules/{kind}', form: '/forms/{kind}' } as const;

/** Loads only the lists that these fields need. */
export function useChoices(key: string, fields: Field[]) {
  return useLoad<Choices>(`choices ${key}`, async (signal) => {
    const list = all(fields);
    const needs = (type: Field['type']) => list.some((f) => f.type === type);
    const kinds = [...new Map(list.filter((f) => f.of && f.group).map((f) => [f.of!, f.group!])).entries()];
    const [accounts, currencies, funds, types, ...items] = await Promise.all([
      needs('account') ? core.GET('/ledger/accounts', { signal }) : undefined,
      needs('currency') ? core.GET('/currencies', { signal }) : undefined,
      needs('fund') ? core.GET('/funds', { signal }) : undefined,
      needs('payment_type') ? core.GET('/payment-types', { signal }) : undefined,
      ...kinds.map(([kind, group]) => core.GET(paths[group as keyof typeof paths] as '/products/{kind}', { params: { path: { kind } }, signal })),
    ]);
    const bad = [accounts, currencies, funds, types, ...items].find((a) => a?.error !== undefined);
    if (bad) return { error: bad.error };
    return { data: {
      accounts: accounts?.data?.items ?? [],
      currencies: (currencies?.data?.items ?? []).filter((c) => c.status === 'active').map((c) => ({ value: c.code, name: `${c.code} ${c.name}` })),
      funds: (funds?.data?.items ?? []).map((f) => ({ value: f.id, name: f.name })),
      paymentTypes: (types?.data?.items ?? []).map((p) => ({ value: p.id, name: p.name })),
      items: Object.fromEntries(kinds.map(([kind], n) => [kind, items[n]!.data?.items ?? []])),
    } };
  });
}

type Place = { path: string; at: (field: string) => string | undefined; choices: Choices };

export function FieldsOf({ fields, values, onChange, ...place }: Place & { fields: Field[]; values: Values; onChange: (values: Values) => void }) {
  const seen = shown(fields, values);
  const one = (f: Field) => <One key={f.name} f={f} value={values[f.name]} values={values} onChange={(v) => onChange({ ...values, [f.name]: v })} {...place} />;
  // Lists of rows need the whole width, so the fields between them stand together.
  const parts: Field[][] = [];
  for (const f of seen) {
    const last = parts.at(-1);
    if (!last || f.type === 'rows' || last[0]!.type === 'rows') parts.push([f]); else last.push(f);
  }
  return <>{parts.map((p) => (p[0]!.type === 'rows' ? one(p[0]!) : <Fields key={p[0]!.name}>{p.map(one)}</Fields>))}</>;
}

function One({ f, value, values, onChange, ...place }: Place & { f: Field; value: unknown; values: Values; onChange: (v: unknown) => void }) {
  const { path, at, choices } = place;
  const text = value === undefined || value === null ? '' : String(value);
  const named = { label: f.label, hint: f.hint, problem: at(path + f.name), required: f.required };
  const select = (options: Option[]) => (
    <SelectField {...named} value={text} onChange={(e) => onChange(e.target.value)} options={f.type === 'choice' && f.required && f.start !== undefined ? options : [{ value: '', name: f.required ? 'Choose' : 'None' }, ...options]} />
  );
  switch (f.type) {
    case 'yes_no': return <CheckField label={f.label} checked={value === true} onChange={(e) => onChange(e.target.checked)} />;
    case 'long_text': return <TextArea {...named} maxLength={f.longest} value={text} onChange={(e) => onChange(e.target.value)} />;
    case 'date': return <TextField {...named} type="date" value={text} onChange={(e) => onChange(e.target.value)} />;
    case 'number': return <TextField {...named} inputMode={Number(f.least) < 0 ? 'text' : 'numeric'} value={text} onChange={(e) => onChange(typed(e.target.value))} />;
    case 'decimal': case 'percent': case 'amount':
      return <TextField {...named} inputMode="decimal" autoComplete="off" value={text} onChange={(e) => onChange(typed(e.target.value))} />;
    case 'choice': case 'list': {
      const options = (f.choices ?? []) as Option[];
      // A value that is not in the list any more still shows.
      return select(text && !options.some((o) => o.value === text) ? [...options, { value: text, name: text }] : options);
    }
    case 'currency': return select(choices.currencies);
    case 'fund': return select(choices.funds);
    case 'payment_type': return select(choices.paymentTypes);
    case 'item': return select(usable(f, choices, [text]).map((i) => ({ value: i.id, name: i.name })));
    case 'account': return <AccountField {...named} accounts={choices.accounts.filter((a) => !a.header && a.status === 'active' && f.accounts!.includes(a.kind))} value={text} onChange={(id) => onChange(id ?? '')} />;
    case 'items': {
      const chosen = (value ?? []) as string[];
      const list = usable(f, choices, chosen).filter((i) => chosen.includes(i.id) || !i.content.currency || !values.currency || i.content.currency === values.currency);
      return (
        <fieldset className="field wide choose">
          <legend>{f.label}{f.required && <span className="must" aria-hidden> *</span>}</legend>
          {list.length ? <div className="row">{list.map((i) => <CheckField key={i.id} label={i.name} checked={chosen.includes(i.id)} onChange={(e) => onChange(e.target.checked ? [...chosen, i.id] : chosen.filter((id) => id !== i.id))} />)}</div> : <span>There is nothing to choose yet.</span>}
          {f.hint && <span>{f.hint}</span>}
          {named.problem && <span className="field-problem" role="alert">{named.problem}</span>}
        </fieldset>
      );
    }
    case 'rows': return <Rows f={f} rows={(value ?? []) as Values[]} onChange={onChange} {...place} />;
    default: return <TextField {...named} maxLength={f.longest} value={text} onChange={(e) => onChange(e.target.value)} />;
  }
}

/** Active records that a field may point to, and those that are chosen already. */
const usable = (f: Field, choices: Choices, chosen: string[]) => (choices.items[f.of!] ?? []).filter((i) => chosen.includes(i.id) || (i.status === 'active' && fits(f.only, i.content)));

function Rows({ f, rows, onChange, path, at, choices }: Place & { f: Field; rows: Values[]; onChange: (v: unknown) => void }) {
  const single = f.fields!.length === 1 && f.fields![0]!.type === 'choice' ? f.fields![0]! : undefined;
  const free = single?.choices?.find((c) => !rows.some((r) => r[single.name] === c.value));
  const problem = at(path + f.name);
  return (
    <fieldset className="rows">
      <legend>{f.label}{f.required && <span className="must" aria-hidden> *</span>}</legend>
      {f.hint && <p className="soft">{f.hint}</p>}
      {rows.map((row, n) => (
        <div className="rows-one" role="group" aria-label={`${f.label}, ${n + 1}`} key={n}>
          <FieldsOf fields={f.fields!} values={row} onChange={(v) => onChange(rows.map((r, i) => (i === n ? v : r)))} path={`${path}${f.name}.${n}.`} at={at} choices={choices} />
          <div className="row">
            <Button disabled={n === 0} aria-label={`Move ${n + 1} up`} onClick={() => onChange(rows.map((r, i) => (i === n - 1 ? row : i === n ? rows[n - 1]! : r)))}>Up</Button>
            <Button aria-label={`Remove ${n + 1}`} onClick={() => onChange(rows.filter((_, i) => i !== n))}>Remove</Button>
          </div>
        </div>
      ))}
      {problem && <span className="field-problem" role="alert">{problem}</span>}
      <div className="row"><Button disabled={rows.length >= (f.longest ?? 100) || (!!single && !free)} onClick={() => onChange([...rows, single ? { [single.name]: free!.value } : begin(f.fields!)])}>Add to {f.label.charAt(0).toLowerCase() + f.label.slice(1)}</Button></div>
    </fieldset>
  );
}

/** One value as people read it. */
export function inWords(f: Field, v: unknown, names: Record<string, string>): string {
  if (f.type === 'yes_no') return v ? 'Yes' : 'No';
  if (v === undefined || v === null || v === '') return '';
  if (f.type === 'rows') return `${(v as unknown[]).length}`;
  if (Array.isArray(v)) return v.map((id) => names[String(id)] ?? String(id)).join(', ');
  const text = String(v);
  switch (f.type) {
    case 'choice': return f.choices?.find((c) => c.value === text)?.name ?? text;
    case 'percent': return `${text}%`;
    case 'amount': case 'number': case 'decimal': return amount(text);
    case 'date': return fullDay(text);
    default: return names[text] ?? text;
  }
}

/** The rows of a list, as a table to read. */
export const RowsTable = ({ f, rows, names }: { f: Field; rows: Values[]; names: Record<string, string> }) => (
  <Table label={f.label} rows={rows.map((row, n) => ({ row, n }))} rowKey={({ n }) => String(n)} columns={f.fields!.filter((c) => c.type !== 'hidden').map((c) => ({
    name: c.label, right: ['amount', 'percent', 'number'].includes(c.type), cell: ({ row }: { row: Values }) => (c.type === 'rows' ? ((row[c.name] ?? []) as Values[]).map((r) => c.fields!.map((x) => inWords(x, r[x.name], names)).join(': ')).join('; ') : inWords(c, row[c.name], names)),
  }))} />
);

export type ExtraTable = Schemas['ExtraTableValues'];
