import { t } from '@binas/languages';
import type { IconName, Tone } from '@binas/ui-mobile';
import type { PayAsked, PayCategory, Receipt } from '../../data/server';

export const CATEGORIES: { id: PayCategory; name: () => string; icon: IconName }[] = [
  { id: 'food', name: () => t('Food'), icon: 'fork-knife' }, { id: 'transport', name: () => t('Transport'), icon: 'car' }, { id: 'bills', name: () => t('Bills'), icon: 'receipt' },
  { id: 'shopping', name: () => t('Shopping'), icon: 'shopping-bag' }, { id: 'family', name: () => t('Family'), icon: 'users' }, { id: 'health', name: () => t('Health'), icon: 'heart-pulse' },
  { id: 'school', name: () => t('School'), icon: 'graduation-cap' }, { id: 'fun', name: () => t('Fun'), icon: 'gamepad-2' }, { id: 'other', name: () => t('Other'), icon: 'ellipsis' },
];
export const category = (id: PayCategory) => CATEGORIES.find((c) => c.id === id)!;

type Kind = PayAsked['kind'];
export const payIcon: Record<Kind, IconName> = { own: 'repeat', person: 'user', bank: 'landmark', bill: 'receipt', loan: 'hand-coins' };
/** What became of a payment. "Being checked" is never "paid". */
export const payState = (r: Receipt): [Tone, string] => (r.state === 'paid' ? ['good', t('Paid')] : r.state === 'returned' ? ['info', t('Came back')] : ['wait', t('Being checked')]);
