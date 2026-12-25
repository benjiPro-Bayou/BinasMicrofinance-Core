/** Amounts as the core writes them: digits with a point. They are never made into a float, so nothing is lost. */

/** With separators, for reading: 18,000.00 */
export function amount(text: string) {
  const [whole = '', part] = text.replace('-', '').split('.');
  return `${text.startsWith('-') ? '-' : ''}${whole.replace(/\B(?=(\d{3})+(?!\d))/g, ',')}${part === undefined ? '' : `.${part}`}`;
}

/** What somebody typed, as the core wants it. Text that is no amount stays as it is, so the core can say so. */
export const typed = (text: string) => text.replace(/[\s,]/g, '');

const places = 6;
const units = (text: string) => {
  const [, whole, part = ''] = /^(\d*)(?:\.(\d{0,6}))?$/.exec(typed(text)) ?? [];
  return whole || part ? BigInt((whole || '0') + part.padEnd(places, '0')) : 0n;
};
const text = (units: bigint, decimals: number) => {
  const digits = String(units < 0n ? -units : units).padStart(places + 1, '0');
  const part = digits.slice(-places).replace(/0+$/, '').padEnd(decimals, '0');
  return amount(`${units < 0n ? '-' : ''}${digits.slice(0, -places)}${part && `.${part}`}`);
};

/** The sum of both sides and what is missing, while somebody types. Text that is no amount counts as nothing. */
export function sides(debit: string[], credit: string[], decimals = 2) {
  const add = (list: string[]) => list.reduce((sum, t) => sum + units(t), 0n);
  const [d, c] = [add(debit), add(credit)];
  return { debit: text(d, decimals), credit: text(c, decimals), difference: text(d > c ? d - c : c - d, decimals), equal: d === c && d > 0n };
}

/** What notes and coins are worth together, such as { '200': 15 }. */
export const worth = (notes: Record<string, number>, decimals = 2) => text(Object.entries(notes).reduce((sum, [note, pieces]) => sum + units(note) * BigInt(pieces), 0n), decimals);

/** The first amount less the second one. Below zero: something is missing. */
export const minus = (a: string, b: string, decimals = 2) => text(units(a) - units(b), decimals);
/** The next amount that notes and coins can pay. */
export function payable(a: string, step?: string) {
  const [all, one] = [units(a), units(step ?? '')];
  return one ? text(((all + one - 1n) / one) * one, placesOf(a)) : amount(a);
}
export const isNothing = (amount: string) => !/[1-9]/.test(amount);

export const money = (l: { amount: string; currency: string }) => `${l.currency} ${amount(l.amount)}`;

/** Of amounts that the core wrote, which can be below zero. What somebody types never is. */
const signed = (text: string) => (text.startsWith('-') ? -units(text.slice(1)) : units(text));
const placesOf = (amount: string) => amount.split('.')[1]?.length ?? 0;
export const plus = (first: string, ...more: string[]) => text(more.reduce((sum, a) => sum + signed(a), signed(first)), placesOf(first));
/** What changed between two times. */
export const change = (now: string, before: string) => text(signed(now) - signed(before), placesOf(now));
