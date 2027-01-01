import { asn1 } from './asn1';
import type { PhoneKey } from './types';

export type { PhoneFacts, PhoneKey } from './types';

// The app in a browser is for our tests and for looking at it while building. The key lies in the
// browser and cannot be read out, but a browser is no phone: no institution gives this to clients.
const open = () => new Promise<IDBDatabase>((good, bad) => {
  const ask = indexedDB.open('binas.phone', 1);
  ask.onupgradeneeded = () => ask.result.createObjectStore('key');
  ask.onsuccess = () => good(ask.result);
  ask.onerror = () => bad(ask.error);
});
async function work<T>(mode: IDBTransactionMode, what: (s: IDBObjectStore) => IDBRequest<T>): Promise<T> {
  const db = await open();
  try {
    return await new Promise<T>((good, bad) => {
      const ask = what(db.transaction('key', mode).objectStore('key'));
      ask.onsuccess = () => good(ask.result);
      ask.onerror = () => bad(ask.error);
    });
  } finally { db.close(); }
}
const pair = () => work<CryptoKeyPair | undefined>('readonly', (s) => s.get('pair'));
const text = (bytes: ArrayBuffer | Uint8Array) => btoa(String.fromCharCode(...new Uint8Array(bytes)));
const shown = async (p: CryptoKeyPair) => text(await crypto.subtle.exportKey('spki', p.publicKey));

export const phoneKey: PhoneKey = {
  publicKey: async () => { const p = await pair(); return p ? shown(p) : null; },
  make: async () => {
    const there = await pair();
    if (there) return shown(there);
    const fresh = await crypto.subtle.generateKey({ name: 'ECDSA', namedCurve: 'P-256' }, false, ['sign', 'verify']) as CryptoKeyPair;
    await work('readwrite', (s) => s.put(fresh, 'pair'));
    return shown(fresh);
  },
  sign: async (what) => {
    const p = await pair();
    if (!p) throw new Error('there is no key');
    return text(asn1(new Uint8Array(await crypto.subtle.sign({ name: 'ECDSA', hash: 'SHA-256' }, p.privateKey, new TextEncoder().encode(what)))));
  },
  facts: () => ({ model: 'Browser', system: 'android', system_version: '1', hint: '', changed_system: false }),
};
