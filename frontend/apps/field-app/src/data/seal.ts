import { xchacha20poly1305 } from '@noble/ciphers/chacha.js';
import { scrypt } from '@noble/hashes/scrypt.js';

const utf8 = (text: string) => new TextEncoder().encode(text);
export function base64(bytes: Uint8Array): string {
  let text = '';
  for (let at = 0; at < bytes.length; at += 0x8000) text += String.fromCharCode(...bytes.subarray(at, at + 0x8000));
  return btoa(text);
}
export const bytes = (text: string) => Uint8Array.from(atob(text), (c) => c.charCodeAt(0));

export type Random = (n: number) => Uint8Array;
const NONCE = 24;
/** Seals a text. Its name goes into the seal, so two sealed texts cannot change places. */
export function seal(key: Uint8Array, name: string, text: string, random: Random): string {
  const nonce = random(NONCE);
  const body = xchacha20poly1305(key, nonce, utf8(name)).encrypt(utf8(text));
  const all = new Uint8Array(NONCE + body.length);
  all.set(nonce);
  all.set(body, NONCE);
  return base64(all);
}
/** Throws when the key is another one, or when somebody changed the text. */
export function unseal(key: Uint8Array, name: string, sealed: string): string {
  const all = bytes(sealed);
  return new TextDecoder().decode(xchacha20poly1305(key, all.subarray(0, NONCE), utf8(name)).decrypt(all.subarray(NONCE)));
}
/** The key from a PIN. Six digits alone are few, so half of it is a secret that never leaves the safe part of the phone. */
export const keyOfPin = (pin: string, secret: string) => scrypt(utf8(pin), utf8(secret), { N: 2 ** 13, r: 8, p: 1, dkLen: 32 });
/** Too easy to guess: the same digit, a row, or two digits again and again. */
export const easyPin = (pin: string) => /^(\d)\1{5}$/.test(pin) || '01234567890'.includes(pin) || '09876543210'.includes(pin) || /^(\d\d)\1\1$/.test(pin) || /^(\d{3})\1$/.test(pin);
