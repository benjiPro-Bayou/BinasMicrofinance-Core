/** Money is always a whole number of the smallest unit (santim, cent), never a float. */
export type Minor = number;

const group = (whole: string) => whole.replace(/\B(?=(\d{3})+(?!\d))/g, ',');

export function money(minor: Minor): string {
  const abs = Math.abs(Math.trunc(minor));
  const text = `${group(String(Math.trunc(abs / 100)))}.${String(abs % 100).padStart(2, '0')}`;
  return minor < 0 ? `-${text}` : text;
}

/** With + or - in front, for lines of an account. */
export const signed = (minor: Minor) => (minor > 0 ? `+${money(minor)}` : money(minor));

/** With the currency in front, only when it is not the home currency. */
export const inCurrency = (minor: Minor, currency: string, home = 'ETB') =>
  currency === home ? money(minor) : `${currency} ${money(minor)}`;

/** Reads what a person typed. Works on the digits, so nothing is lost in a float. Empty or wrong text gives 0. */
export function parseMoney(text: string): Minor {
  const clean = text.replace(/[^\d.]/g, '');
  const [whole = '', part = ''] = clean.split('.');
  if (!whole && !part) return 0;
  return Number(whole.slice(0, 12) || '0') * 100 + Number(`${part}00`.slice(0, 2));
}

/** Keeps a typed amount readable: thousands separators, one dot, two places at most. */
export function typedMoney(text: string): string {
  const clean = text.replace(/[^\d.]/g, '');
  const dot = clean.indexOf('.');
  const whole = (dot < 0 ? clean : clean.slice(0, dot)).replace(/^0+(?=\d)/, '').slice(0, 12);
  if (dot < 0) return group(whole);
  return `${group(whole || '0')}.${clean.slice(dot + 1).replace(/\./g, '').slice(0, 2)}`;
}

const MONTHS = [
  'January', 'February', 'March', 'April', 'May', 'June',
  'July', 'August', 'September', 'October', 'November', 'December',
];

/** Days are texts such as 2026-12-23, so a time zone can never move them. */
export type Day = string;
const parts = (day: Day) => day.split('-').map(Number) as [number, number, number];

export const monthName = (month: string) => {
  const [y, m] = month.split('-').map(Number) as [number, number];
  return `${MONTHS[m - 1]} ${y}`;
};
export const shortDay = (day: Day) => {
  const [, m, d] = parts(day);
  return `${d} ${MONTHS[m - 1]!.slice(0, 3)}`;
};
export const fullDay = (day: Day) => `${shortDay(day)} ${day.slice(0, 4)}`;

export const dayNumber = (day: Day) => {
  const [y, m, d] = parts(day);
  return Date.UTC(y, m - 1, d) / 86_400_000;
};
export const dayFromNumber = (n: number): Day => new Date(n * 86_400_000).toISOString().slice(0, 10);
export const addMonths = (month: string, by: number): string => {
  const [y, m] = month.split('-').map(Number) as [number, number];
  return new Date(Date.UTC(y, m - 1 + by, 1)).toISOString().slice(0, 7);
};
/** The same day some months later, or the last day of that month when it is shorter. */
export const addMonthsToDay = (day: Day, by: number): Day => {
  const month = addMonths(day.slice(0, 7), by);
  const last = daysInMonth(month);
  return `${month}-${String(Math.min(Number(day.slice(8)), last)).padStart(2, '0')}`;
};
export const daysInMonth = (month: string) => dayNumber(`${addMonths(month, 1)}-01`) - dayNumber(`${month}-01`);
/** 0 = Monday. */
export const weekday = (day: Day) => (((dayNumber(day) + 3) % 7) + 7) % 7;
