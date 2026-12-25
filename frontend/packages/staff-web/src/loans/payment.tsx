import { Details } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount } from '../amounts';
import { fullDay } from '../parts';
import { zero } from './parts';
import { some } from './words';

export const duties = [['penalties', 'Penalties'], ['fees', 'Fees'], ['tax', 'Taxes'], ['interest', 'Interest'], ['principal', 'Principal']] as const;

/** What a payment does to a loan, before it is booked. */
export function PaymentResult({ r, saves, fee }: { r: Schemas['LoanPaymentResult']; saves?: string; fee?: string }) {
  return (
    <section aria-label="What this payment does" className="stack">
      <Details items={[
        ...duties.filter(([key]) => !zero(r.amounts[key])).map(([key, name]) => [name, amount(r.amounts[key])] as [string, string]),
        ...(zero(r.held) ? [] : [['Waits for the next payment', amount(r.held)] as [string, string]]),
        ...(fee && !zero(fee) ? [['Of it for ending early', amount(fee)] as [string, string]] : []),
        ...(saves && !zero(saves) ? [['Interest that is not paid any more', amount(saves)] as [string, string]] : []),
        ...(r.rounded ? [['Rounded up, no coin is smaller', amount(r.rounded)] as [string, string]] : []),
        ['After it', r.closes ? 'The loan is paid back' : `${some(r.payments, 'payment')} left${r.next_on ? `, the next one ${amount(r.next_amount ?? '0')} on ${fullDay(r.next_on)}` : ''}${r.last_on ? `, the last one on ${fullDay(r.last_on)}` : ''}`],
      ]} />
    </section>
  );
}
