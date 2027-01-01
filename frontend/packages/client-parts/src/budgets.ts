import { t } from '@binas/languages';
import { addAmounts, amountText, isZero, less, percentOf, reaches } from './amounts';
import type { Budget } from './server';

/** What a budget looks like with one payment more. */
export function budgetNow(b: Budget | undefined, more = '0') {
  if (!b?.limit || !b.level) return null;
  const spent = addAmounts([b.spent, more]);
  const left = addAmounts([b.limit, `-${spent}`]);
  return {
    spent, left, limit: b.limit, percent: percentOf(spent, b.limit), over: left.startsWith('-'), full: reaches(spent, b.limit, 100), near: reaches(spent, b.limit, b.level),
    /** This payment goes past the level or the limit. */
    passes: !isZero(more) && ((reaches(spent, b.limit, b.level) && !reaches(b.spent, b.limit, b.level)) || (reaches(spent, b.limit, 100) && !reaches(b.spent, b.limit, 100)) || less(b.limit, spent)),
  };
}
export const plus = (amount: string) => amount.replace('-', '');

export const leftText = (b: NonNullable<ReturnType<typeof budgetNow>>) => (b.over ? t('{amount} over', { amount: amountText(plus(b.left)) }) : b.full ? t('Used up') : t('{amount} left', { amount: amountText(b.left) }));
