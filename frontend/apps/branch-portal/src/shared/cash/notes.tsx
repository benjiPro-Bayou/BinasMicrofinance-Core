'use client';

import { Card, Details, Note, SelectField, TextField } from '@binas/ui-web';
import { amount, isNothing, minus, typed, worth } from '@binas/staff-web/amounts';
import type { Counted, Money, Notes } from './data';

const most = 1_000_000;

/** How many of each note and coin. The sum is worked out while somebody types. */
export function Pieces({ money, notes, onChange, problem }: { money?: Money; notes: Notes; onChange: (notes: Notes) => void; problem?: string }) {
  if (!money) return null;
  if (money.notes.length === 0) return <Note tone="wait">{money.code} has no notes yet. An administrator writes them at Currencies.</Note>;
  return (
    <div className="stack">
      <div className="pieces" role="group" aria-label={`Notes and coins, ${money.code}`}>
        {money.notes.map((n) => (
          <label key={n}>
            <span><span className="vh">Pieces of </span>{amount(n)}</span>
            <input className="input" inputMode="numeric" autoComplete="off" value={notes[n] ?? ''} placeholder="0" onChange={(e) => {
              const digits = e.target.value.replace(/\D/g, '');
              const { [n]: _, ...rest } = notes;
              onChange(digits ? { ...rest, [n]: Math.min(most, Number(digits)) } : rest);
            }} />
            <span aria-hidden>{worth({ [n]: notes[n] ?? 0 }, money.decimals)}</span>
          </label>
        ))}
        <p aria-live="polite"><span>Together</span><span>{money.code} {worth(notes, money.decimals)}</span></p>
      </div>
      {problem && <span className="field-problem" role="alert">{problem}</span>}
    </div>
  );
}

export const CurrencyField = ({ currencies, value, onChange }: { currencies: Money[]; value: string; onChange: (code: string) => void }) => (
  <SelectField label="Currency" value={value} onChange={(e) => onChange(e.target.value)} options={currencies.map((c) => ({ value: c.code, name: c.code }))} />
);

/** The currency that is used first: the one of a corrected request, or the one with the cash. */
export const firstOf = (currencies: Money[], cash: { currency: string }[] = []) => cash[0]?.currency ?? currencies[0]?.code ?? '';

export type Should = { currency: string; amount: string };

/** Counts one currency after the other and compares with what should be there. A difference needs a reason. */
export function Count({ of, money, count, onChange, at }: { of: Should; money?: Money; count: Counted; onChange: (count: Counted) => void; at: (field: string) => string | undefined }) {
  const decimals = money?.decimals ?? 2;
  const difference = minus(worth(count.notes, decimals), of.amount, decimals);
  return (
    <Card title={`Cash in ${of.currency}`}>
      <Pieces money={money} notes={count.notes} onChange={(notes) => onChange({ ...count, notes })} problem={at('notes')} />
      <Details items={[['Should be there', <span key="s" className="num">{amount(of.amount)}</span>], ['Counted', <span key="c" className="num">{worth(count.notes, decimals)}</span>], ['Difference', <span key="d" className="num">{difference}</span>]]} />
      {at('expected') && <Note tone="bad">{at('expected')}</Note>}
      {!isNothing(difference) && Object.keys(count.notes).length > 0 && (
        <>
          <Note tone="wait">{difference.startsWith('-') ? 'Cash is missing.' : 'There is too much cash.'} Count again. If it stays so, write why.</Note>
          <TextField label="Reason for the difference" required wide maxLength={300} value={count.reason ?? ''} onChange={(e) => onChange({ ...count, reason: e.target.value })} problem={at('reason')} />
        </>
      )}
    </Card>
  );
}

/** The counts as the core wants them, one for each currency that should be there. */
export function countsFor(should: Should[], counts: Counted[]): Counted[] {
  return should.map(({ currency, amount: expected }) => {
    const one = counts.find((c) => c.currency === currency);
    return { currency, expected: typed(expected), notes: one?.notes ?? {}, reason: one?.reason?.trim() || undefined };
  });
}

export function Counts({ should, currencies, counts, onChange, at }: {
  should: Should[]; currencies: Money[]; counts: Counted[]; onChange: (counts: Counted[]) => void; at: (field: string) => string | undefined;
}) {
  return should.map((s, n) => {
    const count = counts.find((c) => c.currency === s.currency) ?? { currency: s.currency, expected: s.amount, notes: {} };
    return <Count key={s.currency} of={s} money={currencies.find((c) => c.code === s.currency)} count={count} at={(field) => at(`counts.${n}.${field}`)}
      onChange={(one) => onChange([...counts.filter((c) => c.currency !== s.currency), one])} />;
  });
}
export const countFields = (n: number) => Array.from({ length: n }, (_, i) => ['notes', 'expected', 'reason'].map((f) => `counts.${i}.${f}`)).flat();
