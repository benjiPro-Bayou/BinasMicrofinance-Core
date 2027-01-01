import type { components } from '@binas/api-client/src/client.gen';

type S = components['schemas'];
export type Start = S['Start'];
export type Try = S['Try'];
export type Me = S['Me'];
export type Account = S['Account'];
export type Question = S['Question'];
export type PhoneOfClient = S['PhoneOfClient'];
export type Paper = S['Paper'];
export type ProofKind = S['ProofKind'];
export type SecretKind = S['SecretKind'];
export type Input = { join: S['JoinInput']; newPhone: S['NewPhoneInput']; forgot: S['ForgotInput']; signIn: S['SignInInput']; settings: S['Settings']; secret: S['SecretInput']; stop: S['StopInput'] };

/** A no of the server with its code. `no_connection` is ours: nothing came back. */
export class No extends Error {
  constructor(readonly code: string, readonly reference = '') { super(code); }
}

// Where the program for clients answers. It is fixed when the app is built. In a browser it is the address of the page.
const SERVER = process.env.EXPO_PUBLIC_SERVER ?? '';
const WAIT = 25_000;

export async function ask<T>(method: 'GET' | 'POST' | 'PUT', path: string, token?: string | null, body?: object): Promise<T> {
  const stop = new AbortController();
  const late = setTimeout(() => stop.abort(), body && 'papers' in body ? 4 * WAIT : WAIT);
  try {
    const answer = await fetch(`${SERVER}/app/v1${path}`, {
      method, signal: stop.signal, credentials: 'omit', cache: 'no-store',
      headers: { ...(body ? { 'Content-Type': 'application/json' } : null), ...(token ? { Authorization: `Bearer ${token}` } : null) },
      body: body ? JSON.stringify(body) : undefined,
    }).catch(() => { throw new No('no_connection'); });
    const text = await answer.json().catch(() => null) as (T & { code?: string; reference?: string }) | null;
    if (answer.ok && text) return text;
    throw new No(text?.code ?? (answer.status >= 500 ? 'later' : 'not_readable'), text?.reference);
  } finally { clearTimeout(late); }
}
