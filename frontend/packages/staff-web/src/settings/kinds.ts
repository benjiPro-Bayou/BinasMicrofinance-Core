import type { Schemas } from '@binas/api-client';

export type Item = Schemas['Item'];
export type Field = Schemas['ItemField'];
export type Description = Schemas['ItemDescription'];
export type Result = Schemas['ItemResult'];
export type Values = Record<string, unknown>;
export type Group = 'product' | 'price' | 'risk' | 'form';

/** All kinds of settings that are described by the core. The fields come from there. */
export const kinds: Record<string, [group: Group, name: string, note: string]> = {
  loan: ['product', 'Loan products', 'Amounts, interest, repayments and accounts'],
  savings: ['product', 'Savings products', 'Interest, tax and rules for balances'],
  fixed_deposit: ['product', 'Fixed deposits', 'Terms and the interest chart'],
  recurring_deposit: ['product', 'Recurring deposits', 'The same amount, again and again'],
  share: ['product', 'Share products', 'Price, limits and market price'],
  charge: ['price', 'Charges', 'Fees and penalties'],
  calculation_rule: ['price', 'Calculation rules', 'How interest is counted, with its tests'],
  tax_component: ['price', 'Tax components', 'One tax and its account'],
  tax_group: ['price', 'Tax groups', 'Taxes that are taken together'],
  floating_rate: ['price', 'Floating rates', 'Rates that change on a day'],
  transfer_fee: ['price', 'Transfer fees', 'By receiver, channel and amount'],
  delinquency_range: ['risk', 'Ranges of late days', 'For example 31 to 60 days'],
  delinquency_bucket: ['risk', 'Buckets', 'Ranges together, for a loan product'],
  provisioning: ['risk', 'Provisioning criteria', 'What is set aside for late loans'],
  collateral_type: ['risk', 'Collateral types', 'What a client can pledge'],
  breach_rule: ['risk', 'Breach rules', 'When a contract is broken'],
  product_mix: ['risk', 'Product mix', 'Loans that cannot run together'],
  loan_originator: ['risk', 'Loan originators', 'Agents and shops that bring loans'],
  credit_bureau: ['risk', 'Credit bureaus', 'When a check is needed'],
  data_table: ['form', 'Data tables', 'Your own extra fields'],
  code_list: ['form', 'Codes', 'Values to choose from'],
  survey: ['form', 'Surveys', 'Questions with a score'],
};
export const kindsOf = (...groups: Group[]) => Object.keys(kinds).filter((k) => groups.includes(kinds[k]![0]));
export const placeOfKind = (kind: string) => `/administration/${kinds[kind]?.[0] === 'form' ? 'all-system/lists' : 'all-products'}/${kind}`;
export const rightOf = (kind: string, what: 'view' | 'save') => `products.${kinds[kind]![0]}.${what}`;

const text = (v: unknown) => (typeof v === 'string' || typeof v === 'number' || typeof v === 'boolean' ? String(v) : '');

/** Whether a condition such as "unit=days,weeks" is true for these values. */
export function fits(condition: string | undefined, values: Values) {
  if (!condition) return true;
  const [name = '', list = ''] = condition.split('=');
  return list.split(',').includes(text(values[name]) || (values[name] === undefined ? 'false' : ''));
}
export const shown = (fields: Field[], values: Values) => fields.filter((f) => f.type !== 'hidden' && fits(f.when, values));

/** What an empty form begins with. */
export function begin(fields: Field[]): Values {
  const out: Values = {};
  for (const f of fields) {
    if (f.type === 'yes_no') out[f.name] = f.start === 'true';
    else if (f.start !== undefined) out[f.name] = f.start;
    // An order of all choices, such as what is paid first, begins complete.
    else if (f.type === 'rows' && f.fields?.length === 1 && f.fields[0]!.type === 'choice') out[f.name] = f.fields[0]!.choices!.map((c) => ({ [f.fields![0]!.name]: c.value }));
  }
  return out;
}

/** Only what somebody can see and what has a value is sent. */
export function toSend(fields: Field[], values: Values): Values {
  const out: Values = {};
  for (const f of fields) {
    const v = values[f.name];
    if ((f.when && !fits(f.when, values)) || v === undefined || v === '' || (Array.isArray(v) && !v.length)) continue;
    out[f.name] = f.type === 'rows' ? (v as Values[]).map((row) => toSend(f.fields!, row)) : v;
  }
  return out;
}

/** The step in which a field with a problem stands. */
export const stepOf = (d: Description, field: string) => {
  const name = /^content\.([^.]+)/.exec(field)?.[1];
  return d.sections.findIndex((s) => s.fields.some((f) => f.name === name));
};
