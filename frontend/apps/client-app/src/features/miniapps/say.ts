/** What a page of a company may ask the app for. Everything else is not heard. */
export function wants(text: unknown): string | undefined {
  if (typeof text !== 'string' || text.length > 500) return undefined;
  try {
    const x = JSON.parse(text) as { type?: unknown; order?: unknown } | null;
    return x && x.type === 'pay' && typeof x.order === 'string' && /^[A-Za-z0-9._-]{1,40}$/.test(x.order) ? x.order : undefined;
  } catch { return undefined; }
}

export type Told = { type: 'paid'; order: string; state: 'paid' | 'checking' | 'refused' | 'closed' };
/** The server and the port of an address. Only a page from there is heard. */
export const originOf = (address: string) => { try { return new URL(address).origin; } catch { return ''; } };

// The page of the payment tells the page of the company, which is still open behind it.
type Result = { order: string; id: string };
let listens: ((x: Result) => void) | undefined;
export const onPaid = (f: (x: Result) => void) => { listens = f; return () => { if (listens === f) listens = undefined; }; };
export const paid = (x: Result) => listens?.(x);
