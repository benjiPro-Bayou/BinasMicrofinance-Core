'use client';

import { Button, CheckField, Fields, SelectField, TextField, type Tone } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount } from '@binas/staff-web/amounts';
import type { Saving } from '@binas/staff-web/data';
import { AccountField, type Account } from '@binas/staff-web/ledger';

export const ratiosHome = '/compliance/limits-and-ratios';
export const reportsHome = '/compliance/reports';
export type RatioInput = Schemas['RatioInput'];
export type Figure = Schemas['RatioFigure'];
export type Part = Schemas['AuthorityPart'];
export type Every = Schemas['AuthorityFormInput']['every'];

export const ratioStates: Record<Schemas['RatioState'], [string, Tone]> = { fine: ['Healthy', 'good'], warning: ['Close to the limit', 'wait'], broken: ['Past the limit', 'bad'], unknown: ['No figure', 'off'] };
export const percent = (of?: string) => (of === undefined ? 'None' : `${amount(of)}%`);
export const rule = (r: Pick<RatioInput, 'at_least' | 'limit'>) => `At ${r.at_least ? 'least' : 'most'} ${percent(r.limit)}`;
export const every: Record<Every, string> = { week: 'Every week', month: 'Every month', quarter: 'Every quarter', year: 'Every year' };

const sources: Record<Part['source'], string> = {
  account: 'A ledger account', equity: 'Own capital', loans: 'Loans, all that is owed', late_loans: 'Loans that are late', largest_client: 'The client who owes the most', ratio: 'A ratio of the last day',
};
export const emptyPart = (): Part => ({ source: 'account' });

/** What one sum is made of. The core says which part does not fit. */
export function Parts({ label, at, value, onChange, accounts, ratios, saving }: {
  label: string; at: string; value: Part[]; onChange: (parts: Part[]) => void; accounts: Account[];
  /** Only for lines of a report. Without them the parts belong to a ratio. */
  ratios?: Schemas['Ratio'][];
  saving: Saving;
}) {
  const kinds = (Object.keys(sources) as Part['source'][]).filter((s) => (ratios ? !['loans', 'late_loans', 'largest_client'].includes(s) : s !== 'ratio'));
  const change = (n: number, next: Partial<Part>) => onChange(value.map((p, i) => (i === n ? { ...p, ...next } : p)));
  const number = (text: string) => { const n = Number.parseInt(text.replace(/\D/g, ''), 10); return Number.isNaN(n) ? undefined : n; };
  return (
    <fieldset aria-label={label}>
      <h3>{label}</h3>
      {value.map((p, n) => (
        <div key={n} className="part">
          <Fields>
            <SelectField label={`${label}, part ${n + 1}`} value={p.source} onChange={(e) => change(n, { source: e.target.value as Part['source'], account_id: undefined, ratio_id: undefined, days: undefined })} options={kinds.map((s) => ({ value: s, name: sources[s] }))} problem={saving.at(`${at}.${n}.source`)} />
            {p.source === 'account' && <AccountField label="Account, with all below it" required accounts={accounts} value={p.account_id} onChange={(id) => change(n, { account_id: id })} problem={saving.at(`${at}.${n}.account_id`)} />}
            {p.source === 'late_loans' && <TextField label="Late for more than" required inputMode="numeric" value={p.days ?? ''} onChange={(e) => change(n, { days: number(e.target.value) })} problem={saving.at(`${at}.${n}.days`)} hint="Days" />}
            {p.source === 'ratio' && <SelectField label="Ratio" required value={p.ratio_id ?? ''} onChange={(e) => change(n, { ratio_id: e.target.value || undefined })} options={[{ value: '', name: 'Choose' }, ...(ratios ?? []).map((r) => ({ value: r.id, name: r.content.name }))]} problem={saving.at(`${at}.${n}.ratio_id`)} />}
            {p.source !== 'ratio' && <TextField label="How much of it counts" inputMode="numeric" value={p.percent ?? ''} onChange={(e) => change(n, { percent: number(e.target.value) })} problem={saving.at(`${at}.${n}.percent`)} hint="Percent. Empty for all" />}
          </Fields>
          <div className="row">
            {p.source !== 'ratio' && <CheckField label={`Take part ${n + 1} away from the sum`} checked={!!p.minus} onChange={(e) => change(n, { minus: e.target.checked || undefined })} />}
            {value.length > 1 && <Button aria-label={`Remove part ${n + 1} of ${label}`} onClick={() => onChange(value.filter((_, i) => i !== n))}>Remove</Button>}
          </div>
        </div>
      ))}
      <div className="row"><Button onClick={() => onChange([...value, emptyPart()])}>Add a part</Button></div>
    </fieldset>
  );
}
