import { t } from '@binas/languages';
import type { PhoneLoan } from './server';

/** Why a client cannot have a loan today, and what helps. */
export const whyNot = (no: NonNullable<PhoneLoan['why_not']>) => ({
  level: t('Your branch has to know more about you first. Take your ID there.'),
  new_client: t('This is for people who have been with us for some time.'),
  new_phone: t('This phone is new. You can take a loan with it in a few days.'),
  late: t('One of your loans is late. Pay it first.'),
  running: t('You have this loan already. Pay it back first.'),
  income: t('Too little money came into your accounts in the last months.'),
}[no]);
export const countText = (of: PhoneLoan, n: number) => {
  const each = of.every ?? 1;
  if (n === 1) return t('One payment');
  if (each === 1) return of.unit === 'days' ? t('{n} payments, one each day', { n }) : of.unit === 'weeks' ? t('{n} payments, one each week', { n }) : t('{n} payments, one each month', { n });
  return of.unit === 'days' ? t('{n} payments, one every {each} days', { n, each }) : of.unit === 'weeks' ? t('{n} payments, one every {each} weeks', { n, each }) : t('{n} payments, one every {each} months', { n, each });
};
