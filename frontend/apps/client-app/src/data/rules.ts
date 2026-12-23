/** Small calculations of the preview, kept apart from the screens so that they can be tested. */
import { addMonthsToDay, type Day, type Minor } from '@binas/format';
import type { AccountId, Line } from './sample';

/** Whole santim, half goes up. */
export const divide = (a: number, b: number) => Math.floor((2 * a + b) / (2 * b));

export type LoanCost = { each: Minor; interest: Minor; fee: Minor; total: Minor; rows: { day: Day; amount: Minor; left: Minor }[] };
/** Equal payments. `rate` is the interest of a year in percent. The interest of a month counts its days. */
export function loanCost(principal: Minor, months: number, rate: number, start: Day): LoanCost {
  const n = Math.max(1, Math.min(60, Math.trunc(months)));
  const i = rate / 1200;
  const each = Math.round((principal * i) / (1 - Math.pow(1 + i, -n)));
  let left = principal;
  let interest = 0;
  const rows: LoanCost['rows'] = [];
  for (let k = 1; k <= n; k++) {
    const add = divide(left * rate, 1200);
    const pay = k === n ? left + add : Math.min(each, left + add);
    interest += add;
    left = left + add - pay;
    rows.push({ day: addMonthsToDay(start, k), amount: pay, left });
  }
  const fee = divide(principal, 100);
  return { each, interest, fee, total: principal + interest + fee, rows };
}

export type Statement = { open: Minor; close: Minor; in: Minor; out: Minor; rows: (Line & { after: Minor })[] };
/** Lines of one account from a day to a day. `lines` is newest first, `balance` is the balance of today. */
export function statement(lines: Line[], account: AccountId, balance: Minor, from: Day, to: Day): Statement {
  let after = balance;
  let close = balance;
  let open = balance;
  const out: Statement = { open: 0, close: 0, in: 0, out: 0, rows: [] };
  for (const l of lines) {
    if (l.account !== account) continue;
    if (l.day > to) close -= l.amount;
    if (l.day >= from) open -= l.amount;
    if (l.day >= from && l.day <= to) {
      out.rows.push({ ...l, after });
      if (l.amount > 0) out.in += l.amount;
      else out.out -= l.amount;
    }
    after -= l.amount;
  }
  return { ...out, open, close };
}

/** Easy PINs that everybody tries first. */
export const isEasyPin = (pin: string) => /^(\d)\1+$/.test(pin) || '01234567890123'.includes(pin) || '98765432109876'.includes(pin);

export type BudgetState = { limit: Minor; spent: Minor; left: Minor; percent: number; level: 'none' | 'ok' | 'near' | 'full' | 'over' };
export function budgetState(limit: Minor, spent: Minor, remindAt: number): BudgetState {
  if (!limit) return { limit, spent, left: 0, percent: 0, level: 'none' };
  const percent = Math.round((spent / limit) * 100);
  const level = spent > limit ? 'over' : spent === limit ? 'full' : spent * 100 >= limit * remindAt ? 'near' : 'ok';
  return { limit, spent, left: limit - spent, percent, level };
}
