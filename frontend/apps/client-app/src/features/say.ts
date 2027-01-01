import { useState } from 'react';
import { codeOf, why } from '@binas/client-parts';
import { buzz } from '@binas/ui-mobile';
export { addAmounts, amountText, codeOf, dayText, isZero, less, momentText, monthText, percentOf, plainAmount, reaches, signedText, why } from '@binas/client-parts';

/** Runs one thing at a time and keeps what went wrong. */
export function useWork() {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const run = async (what: () => Promise<unknown>, otherwise?: (code: string) => boolean | void) => {
    if (busy) return;
    setBusy(true);
    setError('');
    try { await what(); } catch (e) {
      if (!otherwise?.(codeOf(e))) { setError(why(e)); buzz('error'); }
    } finally { setBusy(false); }
  };
  return { busy, error, setError, run };
}
