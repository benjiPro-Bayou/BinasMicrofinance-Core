import AsyncStorage from '@react-native-async-storage/async-storage';
import { useSyncExternalStore } from 'react';
import { isLanguage, setLanguage, type LanguageId } from '@binas/languages';
import type { Entry } from './line';
import type { S } from './server';

/** What the phone remembers in the open: nothing about clients or money. */
type Kept = { language: LanguageId; languageChosen: boolean; larger: boolean; username: string; phone: { id: string; number: number } | null; institution: string };
export type Own = S['FieldOwn'];
/** What is gone when the app closes or locks. */
type Open = { open: boolean; me: S['Me'] | null; own: Own | null; /** When the office answered last. */ seen: string | null; online: boolean; line: Entry[]; sending: boolean; loading: { done: number; all: number } | null; step: S['SignInStep'] | null; /** Why the officer has to sign in again. */ why: string };
export type State = Kept & Open;
export const SHUT = { open: false, me: null, own: null, seen: null, line: [], sending: false, loading: null } satisfies Partial<State>;

const first: State = { language: 'en', languageChosen: false, larger: false, username: '', phone: null, institution: '', ...SHUT, online: false, step: null, why: '' };
const KEY = 'binas.field.1';
let state = first;
const listeners = new Set<() => void>();
const say = () => listeners.forEach((l) => l());
export const getState = () => state;
export function set(change: Partial<State>) {
  state = { ...state, ...change };
  setLanguage(state.language);
  say();
  const { language, languageChosen, larger, username, phone, institution } = state;
  AsyncStorage.setItem(KEY, JSON.stringify({ language, languageChosen, larger, username, phone, institution } satisfies Kept)).catch(() => {});
}
export async function load() {
  try { const text = await AsyncStorage.getItem(KEY); if (text) state = { ...first, ...JSON.parse(text) as Kept }; } catch { state = first; }
  if (!isLanguage(state.language)) state = { ...state, language: 'en' };
  setLanguage(state.language);
  say();
}
export const useStore = <T>(pick: (s: State) => T): T => pick(useSyncExternalStore((l) => { listeners.add(l); return () => listeners.delete(l); }, () => state, () => state));
