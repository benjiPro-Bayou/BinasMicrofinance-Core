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

export const money = (l: { amount: string; currency: string }) => `${l.currency} ${amount(l.amount)}`;
