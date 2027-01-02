import { Directory, File, Paths } from 'expo-file-system';
import * as SecureStore from 'expo-secure-store';

// Everything that is written here was sealed before, see vault.ts. Backups of the phone leave it out (app.json).
const place = () => { const d = new Directory(Paths.document, 'field'); if (!d.exists) d.create(); return d; };
const file = (name: string) => new File(place(), encodeURIComponent(name));

/** Writes beside the old one first, so that a phone that stops in the middle keeps one of them. */
export async function put(name: string, text: string) {
  const fresh = file(`${name}.new`);
  if (fresh.exists) fresh.delete();
  fresh.create();
  fresh.write(text);
  const old = file(name);
  if (old.exists) old.delete();
  fresh.move(old);
}
export async function get(name: string): Promise<string | null> {
  const f = file(name);
  if (f.exists) return f.text();
  const half = file(`${name}.new`);
  return half.exists ? half.text() : null;
}
export async function remove(name: string) { for (const f of [file(name), file(`${name}.new`)]) if (f.exists) f.delete(); }
export async function erase() { const d = place(); if (d.exists) d.delete(); }

/** The safe part of the phone, which the system guards with its own key. */
export const safe = {
  get: (name: string) => SecureStore.getItemAsync(`binas.field.${name}`),
  put: (name: string, text: string) => SecureStore.setItemAsync(`binas.field.${name}`, text, { keychainAccessible: SecureStore.WHEN_UNLOCKED_THIS_DEVICE_ONLY }),
  remove: (name: string) => SecureStore.deleteItemAsync(`binas.field.${name}`),
};
