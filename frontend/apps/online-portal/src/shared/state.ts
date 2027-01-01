import { useSyncExternalStore } from 'react';
import { askServer, No, type Input, type Me, type Start } from '@binas/client-parts';
import { isLanguage, setLanguage, type LanguageId } from '@binas/languages';

/** What is known while the page is open. This browser keeps only the language. The session lies in a cookie that no script can read. */
export type State = {
  start?: Start; me?: Me; language: LanguageId; /** Amounts are hidden. */ hide: boolean;
  /** Why somebody has to sign in again. */ left?: 'idle' | 'over' | 'out'; ready: boolean;
};
const KEY = 'binas-online-language';
let state: State = { language: 'en', hide: false, ready: false };
const listeners = new Set<() => void>();
export const getState = () => state;
export function set(change: Partial<State>) {
  state = { ...state, ...change };
  setLanguage(state.language);
  listeners.forEach((l) => l());
}
const listen = (l: () => void) => { listeners.add(l); return () => { listeners.delete(l); }; };
export const useBank = () => useSyncExternalStore(listen, getState, getState);

type Method = 'GET' | 'POST' | 'PUT';
/** Asks as somebody who is not signed in. `token` is the one of a way in. */
export const ask = <T>(method: Method, path: string, body?: object, token?: string) => askServer<T>(`/app/v1${path}`, { method, body, token, cookies: true });
const OVER = ['signed_out', 'not_signed_in', 'phone_blocked', 'phone_replaced'];

// What was read stays until the sign out, so that a page opens at once.
let kept = new Map<string, unknown>();
export const keep = { get: (path: string) => kept.get(path), set: (path: string, value: unknown) => { kept.set(path, value); } };

/** Asks as the client who is signed in. */
export async function mine<T>(method: Method, path: string, body?: object): Promise<T> {
  try { return await ask<T>(method, path, body); } catch (e) {
    if (e instanceof No && OVER.includes(e.code) && state.me) leaves('over');
    throw e;
  }
}
export function leaves(left: State['left']) {
  kept = new Map();
  set({ me: undefined, left });
}
export async function signOut(left: State['left'] = 'out') {
  await ask('POST', '/sign-out').catch(() => {});
  leaves(left);
}
export function enters(me: Me) {
  const { language, hide_amounts } = me.settings;
  kept = new Map();
  set({ me, left: undefined, hide: !!hide_amounts, ...(language && isLanguage(language) ? { language } : null) });
}
/** Changes the language here, and for the client who is signed in also at the server and on the phone. */
export async function speaks(language: LanguageId) {
  localStorage.setItem(KEY, language);
  set({ language });
  kept = new Map();
  if (state.me) await mine('PUT', '/me/settings', { language } satisfies Input['settings']);
}

let begun: Promise<void> | undefined;
/** Asks once what the institution looks like, and whether this browser is still signed in. */
export const begin = () => begun ??= (async () => {
  try {
    const start = await ask<Start>('GET', '/start');
    const own = localStorage.getItem(KEY) ?? '';
    const offered = (id: string) => isLanguage(id) && start.languages.some((l) => l.code === id);
    set({ start, language: offered(own) ? own as LanguageId : isLanguage(start.main_language) ? start.main_language : 'en' });
    const me = await ask<Me>('GET', '/me').catch((e: unknown) => { if (e instanceof No && (OVER.includes(e.code) || e.code.startsWith('phone_'))) return undefined; throw e; });
    if (me?.web) enters(me);
    set({ ready: true });
  } catch (e) { begun = undefined; throw e; }
})();
