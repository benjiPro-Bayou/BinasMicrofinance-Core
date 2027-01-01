/** What a page of a company may ask for. Everything else is not heard. */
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
