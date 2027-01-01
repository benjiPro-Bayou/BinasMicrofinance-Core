'use client';

import { Button, CheckField, Fields, SelectField, TextField } from '@binas/ui-web';
import { named, type Settings } from '../words';

type Fees = Settings['fees'];

/** Fees by the amount of the payment. */
export function Steps({ of: f, change, at }: { of: Fees; change: (next: Partial<Fees>) => void; at: (path: string) => string | undefined }) {
  const step = (n: number, next: Partial<Fees['steps'][number]>) => change({ steps: f.steps.map((s, i) => (i === n ? { ...s, ...next } : s)) });
  const text = (n: number, name: keyof Fees['steps'][number]) => ({ required: true, inputMode: 'decimal' as const, autoComplete: 'off', value: f.steps[n]![name], onChange: (e: { target: { value: string } }) => step(n, { [name]: e.target.value }), problem: at(`fees.steps.${n}.${name}`) });
  return (
    <>
      {f.steps.map((_, n) => (
        <fieldset key={n} aria-label={`Step ${n + 1}`}>
          <Fields>
            <TextField label={`Step ${n + 1}, payments up to`} {...text(n, 'until')} />
            <TextField label="Client pays" {...text(n, 'client')} />
            <TextField label="Partner takes" {...text(n, 'partner')} />
          </Fields>
          <div className="row"><Button onClick={() => change({ steps: f.steps.filter((_, i) => i !== n) })}>Remove step {n + 1}</Button></div>
        </fieldset>
      ))}
      <div className="row"><Button onClick={() => change({ steps: [...f.steps, { until: '', client: '0', partner: '0' }] })}>Add a step</Button></div>
      <p className="soft">Without a step there is no fee. The last step counts for all payments above it.</p>
      <Fields>
        <SelectField label="Who pays the fee" value={f.payer} onChange={(e) => change({ payer: e.target.value as Fees['payer'] })} options={named({ sender: 'Sender', receiver: 'Receiver', shared: 'Shared' })} />
        <SelectField label="If the payment fails" value={f.if_failed} onChange={(e) => change({ if_failed: e.target.value as Fees['if_failed'] })} options={named({ give_back: 'Give the fee back', keep: 'Keep the fee' })} />
        <TextField label="Tax on our part, percent" required inputMode="decimal" value={f.tax_percent} onChange={(e) => change({ tax_percent: e.target.value.trim() })} problem={at('fees.tax_percent')} />
        <TextField label="Commission that the biller leaves to us, percent" required inputMode="decimal" value={f.commission_percent} onChange={(e) => change({ commission_percent: e.target.value.trim() })} problem={at('fees.commission_percent')} />
      </Fields>
      <CheckField label="We keep the commission at the settlement" checked={f.commission_kept} onChange={(e) => change({ commission_kept: e.target.checked })} />
    </>
  );
}
