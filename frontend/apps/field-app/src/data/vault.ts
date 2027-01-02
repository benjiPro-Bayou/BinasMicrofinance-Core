import { getRandomBytes } from 'expo-crypto';
import { erase, get, put, remove, safe } from './disk';
import { base64, bytes, keyOfPin, seal, unseal } from './seal';

// The data on the phone lies under one key. The server made it and gives it only after the password and a code. Here
// it is kept sealed with the PIN. After 5 wrong PINs that sealed key goes; what was not sent yet stays and opens again
// with the key from the server.
export const TRIES = 5;
let key: Uint8Array | null = null;
export const isOpen = () => key !== null;
export const shut = () => { key = null; };

export const hasPin = async () => (await safe.get('box')) !== null;
export async function setPin(pin: string, store?: string) {
  const open = store ? bytes(store) : key;
  if (!open) throw new Error('the vault is shut');
  const secret = base64(getRandomBytes(32));
  await safe.put('secret', secret);
  await safe.put('box', seal(keyOfPin(pin, secret), 'box', base64(open), getRandomBytes));
  await safe.remove('wrong');
  key = open;
}
/** The number of tries that are left after a wrong one, or nothing when the PIN was right. A try is counted before it is looked at. */
export async function openWith(pin: string): Promise<number | null> {
  const [box, secret, before] = [await safe.get('box'), await safe.get('secret'), Number(await safe.get('wrong') ?? 0)];
  if (!box || !secret || before >= TRIES) { await forgetPin(); return 0; }
  await safe.put('wrong', String(before + 1));
  try { key = bytes(unseal(keyOfPin(pin, secret), 'box', box)); } catch {
    const left = TRIES - before - 1;
    if (left === 0) await forgetPin();
    return left;
  }
  await safe.remove('wrong');
  return null;
}
export async function forgetPin() { key = null; await safe.remove('box'); await safe.remove('secret'); await safe.remove('wrong'); }

export async function keep(name: string, value: unknown) {
  if (!key) throw new Error('the vault is shut');
  await put(name, seal(key, name, JSON.stringify(value), getRandomBytes));
}
export async function take<T>(name: string): Promise<T | null> {
  const text = key ? await get(name) : null;
  if (!text || !key) return null;
  try { return JSON.parse(unseal(key, name, text)) as T; } catch { return null; }
}
export const drop = remove;
/** A blocked phone: nothing is left that anybody could read. */
export async function eraseAll() { await forgetPin(); await erase(); }
