import { t } from '@binas/languages';
import { amountText } from './amounts';
import type { PayAsked, PayCategory, PayQuestion, Receipt } from './server';
import type { Tone } from './words';

export const CATEGORIES = [
  { id: 'food', name: () => t('Food'), icon: 'fork-knife' }, { id: 'transport', name: () => t('Transport'), icon: 'car' }, { id: 'bills', name: () => t('Bills'), icon: 'receipt' },
  { id: 'shopping', name: () => t('Shopping'), icon: 'shopping-bag' }, { id: 'family', name: () => t('Family'), icon: 'users' }, { id: 'health', name: () => t('Health'), icon: 'heart-pulse' },
  { id: 'school', name: () => t('School'), icon: 'graduation-cap' }, { id: 'fun', name: () => t('Fun'), icon: 'gamepad-2' }, { id: 'other', name: () => t('Other'), icon: 'ellipsis' },
] as const satisfies { id: PayCategory; name: () => string; icon: string }[];
export const category = (id: PayCategory) => CATEGORIES.find((c) => c.id === id)!;

type Kind = PayAsked['kind'];
export const payIcon = { own: 'repeat', person: 'user', bank: 'landmark', bill: 'receipt', loan: 'hand-coins' } as const satisfies Record<Kind, string>;
/** What became of a payment. "Being checked" is never "paid". */
export const payState = (r: Receipt): [Tone, string] => (r.state === 'paid' ? ['good', t('Paid')] : r.state === 'returned' ? ['info', t('Came back')] : ['wait', t('Being checked')]);
/** Why a payment cannot be asked for now. */
export const problemText = (q?: PayQuestion) => (!q?.problem ? '' : q.why ?? { not_found: t('This number is not known there.'), no_answer: t('There is no answer at the moment. Nothing was paid. Try again in a few minutes.'), nothing: t('There is nothing to pay.'), name_missing: t('This bank tells us no name. Write who gets the money.'), new_receiver: t('You pay this receiver for the first time. At most {amount} in the first days.', { amount: `${q.currency} ${amountText(q.new_most ?? '0')}` }) }[q.problem]);
