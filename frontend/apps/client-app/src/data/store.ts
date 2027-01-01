import AsyncStorage from '@react-native-async-storage/async-storage';
import { useSyncExternalStore } from 'react';
import { isLanguage, setLanguage, type LanguageId } from '@binas/languages';
import type { AppLook, IconName } from '@binas/ui-mobile';
import type { Account, Me, Start, Try } from './server';

/** A client who uses the app on this phone. Up to the number that the institution allows. */
export type User = { client: string; name: string; finger?: boolean };
/** Somebody on the way in. The token is good for some days while the branch looks at the papers. */
export type Way = Try & { token: string; asked: string };

/** What the phone remembers. Never a PIN, a password, an amount or an account number. */
type Kept = {
  start: Start | null; language: LanguageId; languageChosen: boolean; look: AppLook; larger: boolean; hide: boolean;
  users: User[]; user: string | null; /** The name of this phone, such as BC-… */ number: string | null; way: Way | null;
  /** Accounts by their id: how they stand on Home, which are not there, and which are in the pocket. */
  order: string[]; hidden: string[]; pocket: string[];
};
/** What is gone when the app closes. */
type Open = { token: string | null; me: Me | null; idleAt: number };
export type State = Kept & Open;

const first: State = {
  start: null, language: 'en', languageChosen: false, look: 'fancy', larger: false, hide: true, users: [], user: null, number: null, way: null, order: [], hidden: [], pocket: [],
  token: null, me: null, idleAt: 0,
};
const KEY = 'binas.app.1';
let state = first;
const listeners = new Set<() => void>();
const say = () => listeners.forEach((l) => l());

export const getState = () => state;
export function set(change: Partial<State>) {
  state = { ...state, ...change };
  setLanguage(state.language);
  say();
  const { token: _t, me: _m, idleAt: _i, ...kept } = state;
  AsyncStorage.setItem(KEY, JSON.stringify(kept)).catch(() => {});
}
export async function load() {
  try {
    const text = await AsyncStorage.getItem(KEY);
    if (text) state = { ...first, ...JSON.parse(text) as Kept };
  } catch { state = first; }
  if (!isLanguage(state.language)) state = { ...state, language: 'en' };
  setLanguage(state.language);
  say();
}
export const useStore = <T>(pick: (s: State) => T): T => pick(useSyncExternalStore((l) => { listeners.add(l); return () => listeners.delete(l); }, () => state, () => state));
export const userNow = (s: State) => s.users.find((u) => u.client === s.user);
/** Puts somebody into the list of this phone, or changes the one who is there. */
export const withUser = (s: State, u: User) => [...s.users.filter((x) => x.client !== u.client), { ...s.users.find((x) => x.client === u.client), ...u }];

// ---------- hidden amounts: what was opened with an eye button is never written to the phone
let turned: string[] = [];
const eyes = new Set<() => void>();
const turn = (keys: string[]) => { turned = keys; eyes.forEach((l) => l()); };
export const hideAgain = () => turn([]);
/** Amounts start hidden, or open when the setting says so. Each eye button turns only its own part. */
export function useSeen() {
  const hide = useStore((s) => s.hide);
  const now = useSyncExternalStore((l) => { eyes.add(l); return () => eyes.delete(l); }, () => turned, () => turned);
  return { seen: (k: string) => now.includes(k) === hide, flip: (k: string) => turn(now.includes(k) ? now.filter((x) => x !== k) : [...now, k]) };
}

// ---------- a message that slides in from the top
export type Banner = { id: number; title: string; text: string; icon: IconName };
let banner: Banner | null = null;
const readers = new Set<() => void>();
const show = (b: Banner | null) => { banner = b; readers.forEach((l) => l()); };
export const showBanner = (title: string, text = '', icon: IconName = 'bell') => show({ id: Date.now(), title, text, icon });
export const hideBanner = () => show(null);
export const useBanner = () => useSyncExternalStore((l) => { readers.add(l); return () => readers.delete(l); }, () => banner, () => banner);
