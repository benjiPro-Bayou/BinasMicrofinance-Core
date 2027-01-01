/** An amount comes as text, such as 5000.00, and is never turned into a number. */
export const amountText = (amount: string) => { const [whole = '', part] = amount.split('.'); const g = whole.replace(/\B(?=(\d{3})+(?!\d))/g, ','); return part ? `${g}.${part}` : g; };
/** With + in front when the balance went up. */
export const signedText = (amount: string) => (/^-|^0(\.0*)?$/.test(amount) ? amountText(amount) : `+${amountText(amount)}`);
export const isZero = (amount: string) => /^-?0*(\.0*)?$/.test(amount);
/** What was typed with separators, as the server wants it. */
export const plainAmount = (typed: string) => typed.replace(/,/g, '').replace(/\.$/, '');
/** A sum without any number that could round. */
export function addAmounts(amounts: string[]): string {
  const places = Math.max(0, ...amounts.map((a) => a.split('.')[1]?.length ?? 0));
  const all = amounts.reduce((sum, a) => { const [whole = '0', part = ''] = a.split('.'); return sum + BigInt(whole + part.padEnd(places, '0')); }, BigInt(0));
  const text = String(all < 0 ? -all : all).padStart(places + 1, '0');
  return `${all < 0 ? '-' : ''}${places ? `${text.slice(0, -places)}.${text.slice(-places)}` : text}`;
}
