/** Days as the core writes them: 2026-12-24. */
export type Period = { from: string; until: string };
export type Against = 'nothing' | 'month' | 'year' | 'own';

const lastOf = (year: number, month: number) => new Date(Date.UTC(year, month, 0)).getUTCDate();

/** The same day some months earlier. The last day of a month stays the last day. */
export function earlier(day: string, months: number) {
  const [year = 0, month = 1, date = 1] = day.split('-').map(Number);
  const at = year * 12 + month - 1 - months;
  const [y, m] = [Math.floor(at / 12), at % 12 + 1];
  const last = lastOf(y, m);
  return `${String(y).padStart(4, '0')}-${String(m).padStart(2, '0')}-${String(date === lastOf(year, month) ? last : Math.min(date, last)).padStart(2, '0')}`;
}

/** The time that figures are compared with. */
export function against(kind: Against, { from, until }: Period, own: Period): Period | undefined {
  if (kind === 'nothing') return undefined;
  if (kind === 'own') return own;
  const months = kind === 'year' ? 12 : 1;
  return { from: from && earlier(from, months), until: until && earlier(until, months) };
}

/** A day that is written completely, and not the year 2 while somebody types 2026. */
export const whole = (day: string) => /^[12]\d{3}-\d\d-\d\d$/.test(day);
