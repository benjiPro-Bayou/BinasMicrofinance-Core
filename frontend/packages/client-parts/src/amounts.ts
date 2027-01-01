/** An amount comes as text, such as 5000.00, and is never turned into a number. */
export const amountText = (amount: string) => { const [whole = '', part] = amount.split('.'); const g = whole.replace(/\B(?=(\d{3})+(?!\d))/g, ','); return part ? `${g}.${part}` : g; };
/** With + in front when the balance went up. */
export const signedText = (amount: string) => (/^-|^0(\.0*)?$/.test(amount) ? amountText(amount) : `+${amountText(amount)}`);
export const isZero = (amount: string) => /^-?0*(\.0*)?$/.test(amount);
/** An amount as a whole number of its ten thousandths, to compare. */
const parts = (a: string) => { const [whole = '0', part = ''] = a.split('.'); return BigInt(whole + part.padEnd(4, '0').slice(0, 4)); };
export const less = (a: string, b: string) => parts(a) < parts(b);
/** Whether `some` is at least so many percent of `all`. */
export const reaches = (some: string, all: string, percent: number) => parts(some) * BigInt(100) >= parts(all) * BigInt(percent);
/** Whole percent, never more than it is. */
export const percentOf = (some: string, all: string) => (parts(all) > 0 ? Number((parts(some) * BigInt(100)) / parts(all)) : 0);
/** What was typed with separators, as the server wants it. */
export const plainAmount = (typed: string) => typed.replace(/,/g, '').replace(/\.$/, '');
/** A sum without any number that could round. */
export function addAmounts(amounts: string[]): string {
  const places = Math.max(0, ...amounts.map((a) => a.split('.')[1]?.length ?? 0));
  const all = amounts.reduce((sum, a) => { const [whole = '0', part = ''] = a.split('.'); return sum + BigInt(whole + part.padEnd(places, '0')); }, BigInt(0));
  const text = String(all < 0 ? -all : all).padStart(places + 1, '0');
  return `${all < 0 ? '-' : ''}${places ? `${text.slice(0, -places)}.${text.slice(-places)}` : text}`;
}
