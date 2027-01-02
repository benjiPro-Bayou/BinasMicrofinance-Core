// The app in a browser is for our tests and for looking at it while building. It keeps the same sealed texts.
const open = () => new Promise<IDBDatabase>((good, bad) => {
  const ask = indexedDB.open('binas.field', 1);
  ask.onupgradeneeded = () => ask.result.createObjectStore('kept');
  ask.onsuccess = () => good(ask.result);
  ask.onerror = () => bad(ask.error);
});
async function work<T>(mode: IDBTransactionMode, what: (s: IDBObjectStore) => IDBRequest<T>): Promise<T> {
  const db = await open();
  try {
    return await new Promise<T>((good, bad) => {
      const turn = db.transaction('kept', mode);
      const ask = what(turn.objectStore('kept'));
      turn.oncomplete = () => good(ask.result);
      turn.onerror = () => bad(turn.error);
    });
  } finally { db.close(); }
}
export const put = async (name: string, text: string) => { await work('readwrite', (s) => s.put(text, name)); };
export const get = async (name: string) => await work('readonly', (s) => s.get(name)) as string | undefined ?? null;
export const remove = async (name: string) => { await work('readwrite', (s) => s.delete(name)); };
export const erase = async () => { await work('readwrite', (s) => s.clear()); };
export const safe = { get: (name: string) => get(`safe.${name}`), put: (name: string, text: string) => put(`safe.${name}`, text), remove: (name: string) => remove(`safe.${name}`) };
