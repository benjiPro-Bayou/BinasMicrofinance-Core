import { newId } from '@binas/staff-web/new-id';

export type MadeKey = { id: string; key: string; fingerprint: string };

const hex = (b: Uint8Array) => Array.from(b, (x) => x.toString(16).padStart(2, '0')).join('');

/** Makes the key of another system in this browser. Only its number and its fingerprint are sent to the core. */
export async function makeKey(): Promise<MadeKey> {
  const id = newId();
  const secret = btoa(String.fromCharCode(...crypto.getRandomValues(new Uint8Array(32)))).replaceAll('+', '-').replaceAll('/', '_').replaceAll('=', '');
  const print = new Uint8Array(await crypto.subtle.digest('SHA-256', new TextEncoder().encode(secret)));
  return { id, key: `binas_${id.replaceAll('-', '')}_${secret}`, fingerprint: hex(print) };
}
