import { useState } from 'react';
import { No, codeOf, dayText, momentText } from '@binas/client-parts';
import { t } from '@binas/languages';
import { buzz } from '@binas/ui-mobile';
import { Refused } from '../data/server';
export { addAmounts, amountText, codeOf, dayText, isZero, less, momentText, newId, plainAmount } from '@binas/client-parts';

/** What a no of the office means for an officer. */
export function why(e: unknown, field = ''): string {
  const no = typeof e === 'string' ? new No(e) : e instanceof No ? e : new No('');
  switch (no.code) {
    case 'no_connection': case 'later': case 'shut': return t('There is no connection to the office. What you write stays on this phone and goes later.');
    case 'sign_in_wrong': return t('The user name or the password is wrong.');
    case 'code_wrong': return t('This code is wrong or too old. Look at the last SMS.');
    case 'too_many_requests': case 'too_many_tries': case 'too_many_codes': return t('There were too many tries. Wait some minutes.');
    case 'not_in_field': return t('This is done in the branch, not in this app.');
    case 'forbidden': case 'not_allowed': return t('You have no right for this. Ask your branch manager.');
    case 'phone_taken': return t('Somebody else uses this app on this phone. Install it again to begin with your own user.');
    case 'phone_waits': return t('The office has not let this phone in yet.');
    case 'phone_blocked': return t('This phone was blocked by the office. The data on it was erased.');
    case 'password_again': return t('For safety, sign in with your password and a code again. What you wrote is still here.');
    case 'changed_meanwhile': return t('Somebody else changed this in the meantime. Open it again.');
    case 'not_found': return t('The office does not have this any more.');
    case 'field_missing': return t('Something is not filled in.');
    case 'file_broken': case 'file_type': case 'file_large': return t('A picture is not clear or too large. Take it again.');
    case 'said_no': return t('Somebody at the office looked at this and said no, or gave it back. The reason stands under Checks, My requests.');
    case 'nothing_held': return t('You hold no cash to hand over.');
    default: return e instanceof Refused && e.words ? e.words : field ? t('The office said no: {code} ({field})', { code: no.code, field }) : no.code ? t('The office said no: {code}', { code: no.code }) : t('This did not work. Please try again.');
  }
}
/** Runs one thing at a time and keeps what went wrong. */
export function useWork() {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const run = async (what: () => Promise<unknown>, otherwise?: (code: string) => boolean | void) => {
    if (busy) return;
    setBusy(true);
    setError('');
    try { await what(); } catch (e) { if (!otherwise?.(codeOf(e))) { setError(why(e)); buzz('error'); } } finally { setBusy(false); }
  };
  return { busy, error, setError, run };
}
const isToday = (at: string) => new Date(at).toDateString() === new Date().toDateString();
export const since = (at: string) => (isToday(at) ? t('today, {time}', { time: momentText(at).split(', ')[1]! }) : momentText(at));
export const dayOr = (day?: string) => (day ? dayText(day) : '');
