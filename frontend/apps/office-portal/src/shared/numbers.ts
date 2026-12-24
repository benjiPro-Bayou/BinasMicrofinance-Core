import type { Schemas } from '@binas/api-client';

export type Kind = Schemas['NumberKind'];
export type Format = Schemas['NumberFormatInput'];
export type Part = Schemas['NumberPart'];

export const kinds: Record<Kind, string> = { savings: 'Savings account', loan: 'Loan account', share: 'Share account', client: 'Client', company: 'Company', virtual: 'Virtual account', receipt: 'Receipt' };
export const partNames: Record<Part['kind'], string> = {
  office: 'Office', product: 'Product', company: 'Company', running: 'Running number', check: 'Check digit', fixed: 'Fixed text', currency: 'Currency', country: 'Country', year: 'Year', date: 'Date',
};
export const checks: Record<Format['check'], string> = { luhn: 'Luhn, mod 10', mod97: 'Mod 97', none: 'None' };
export const hides: Record<Format['hide'], string> = { middle: 'Middle 4 digits', all_but_last: 'All but last 4', nothing: 'Nothing' };
export const runnings: Record<Format['running'], string> = {
  never: 'One for all', office: 'New for each office', office_product: 'New for each office and product', office_day: 'New for each office and day', company: 'New for each company',
};

const account: Part['kind'][] = ['office', 'product', 'running', 'check', 'fixed', 'currency', 'country', 'year'];
const client: Part['kind'][] = ['office', 'running', 'check', 'fixed', 'country', 'year'];
/** The parts that make sense for a kind of number. */
export const mayHold: Record<Kind, Part['kind'][]> = {
  savings: account, loan: account, share: account, client, company: client, virtual: ['company', 'running', 'check', 'fixed'], receipt: ['office', 'date', 'running', 'check', 'fixed'],
};
export const mayRun: Record<Kind, Format['running'][]> = {
  savings: ['office_product', 'office', 'never'], loan: ['office_product', 'office', 'never'], share: ['office_product', 'office', 'never'], client: ['never', 'office'], company: ['never', 'office'], virtual: ['company', 'never'], receipt: ['office_day'],
};
export const usualLength: Record<Part['kind'], number> = { office: 4, product: 2, company: 6, running: 6, check: 1, fixed: 2, currency: 3, country: 2, year: 4, date: 6 };

export const sum = (list: number[]) => list.reduce((a, b) => a + (b || 0), 0);
const running = (f: Pick<Format, 'parts'>) => f.parts.find((p) => p.kind === 'running')?.length ?? 0;
/** So many numbers fit before the running number starts again. */
export const room = (f: Pick<Format, 'parts' | 'first'>) => Math.max(10 ** running(f) - (f.first || 1), 0);

function mod97(text: string) {
  let left = 0;
  for (const sign of text) {
    const value = parseInt(sign, 36);
    left = (left * (value > 9 ? 100 : 10) + value) % 97;
  }
  return left;
}

function luhn(text: string) {
  const total = sum([...text].reverse().map((d, n) => (n % 2 ? Number(d) : Number(d) * 2 > 9 ? Number(d) * 2 - 9 : Number(d) * 2)));
  return String((10 - (total % 10)) % 10);
}

/** The pieces of an example, while somebody still builds the number. The core makes the real ones. */
export function example(f: Pick<Format, 'parts' | 'first' | 'check'>, today: string): string[] {
  const pieces = f.parts.map((p) => {
    const count = (n: number) => String(n).padStart(p.length || 0, '0').slice(-(p.length || 1));
    switch (p.kind) {
      case 'office': case 'product': case 'company': return count(1);
      case 'running': return count(f.first || 1);
      case 'fixed': return p.text || '?';
      case 'currency': return 'ETB';
      case 'country': return 'ET';
      case 'year': return today.slice(4 - p.length, 4);
      case 'date': return today.slice(8, 10) + today.slice(5, 7) + today.slice(8 - p.length, 4);
      case 'check': return '';
    }
  });
  const rest = pieces.join('');
  const check = f.check === 'mod97' ? String(98 - mod97(`${rest}00`)).padStart(2, '0') : f.check === 'luhn' && /^\d+$/.test(rest) ? luhn(rest) : '?';
  return pieces.map((piece, n) => (f.parts[n]!.kind === 'check' ? check : piece));
}

export const partsText = (parts: Part[]) => parts.map((p) => partNames[p.kind].toLowerCase()).join(', ').replace(/^./, (c) => c.toUpperCase());

export function inGroups(number: string, groups: number[]) {
  const out: string[] = [];
  for (const g of groups) { if (!number) break; out.push(number.slice(0, g)); number = number.slice(g); }
  return [...out, ...(number ? [number] : [])].join(' ');
}
