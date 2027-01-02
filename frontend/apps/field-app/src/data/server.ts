import type { components } from '@binas/api-client/src/core.gen';
import { No } from '@binas/client-parts';
export { No } from '@binas/client-parts';

export type S = components['schemas'];

// Where the entry for field officers answers. It is fixed when the app is built. In a browser it is the address of the page.
const SERVER = process.env.EXPO_PUBLIC_SERVER ?? '';
const WAIT = 25_000;

/** What the server said no to, with its own words and the field that is wrong. */
export class Refused extends No {
  constructor(code: string, readonly words: string, readonly field: string, reference?: string) { super(code, reference); }
}
export type Answer<T> = { status: number; body: T };
export type Asks = { method: 'GET' | 'PUT' | 'POST'; path: string; body?: object; number?: string; file?: { name: string; content: Uint8Array } };
let token = '';
export const signedIn = () => token !== '';
export const forget = () => { token = ''; };

export async function ask<T>({ method, path, body, number, file }: Asks): Promise<Answer<T>> {
  const stop = new AbortController();
  const late = setTimeout(() => stop.abort(), file ? 4 * WAIT : WAIT);
  try {
    const answer = await fetch(`${SERVER}/field/v1${path}`, {
      method, signal: stop.signal, credentials: 'omit', cache: 'no-store',
      headers: { ...(file ? { 'Content-Type': 'application/octet-stream' } : body ? { 'Content-Type': 'application/json' } : null), ...(token ? { 'Field-Token': token } : null), ...(number ? { 'Request-Number': number } : null) },
      body: file ? file.content as BodyInit : body ? JSON.stringify(body) : undefined,
    }).catch(() => { throw new No('no_connection'); });
    const fresh = answer.headers.get('Field-Token');
    const text = await answer.json().catch(() => null) as (T & { code?: string; message?: string; field?: string; reference?: string }) | null;
    if (answer.ok && text) { if (fresh) token = fresh; return { status: answer.status, body: text }; }
    if (!text?.code) throw new No(answer.status >= 500 ? 'later' : answer.status === 429 ? 'too_many_requests' : 'not_readable');
    throw new Refused(text.code, text.message ?? '', text.field ?? '', text.reference);
  } finally { clearTimeout(late); }
}
