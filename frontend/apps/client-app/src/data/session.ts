import { Platform } from 'react-native';
import * as SecureStore from 'expo-secure-store';
import { isLanguage } from '@binas/languages';
import app from '../../app.json';
import { phoneKey } from '../../modules/phone-key';
import { No, ask, type Input, type Me, type PayCategory, type PhoneOfClient, type Question, type Receipt, type Start, type Try } from './server';
import { getState, hideAgain, set, withUser, type Way } from './store';

export const VERSION = app.expo.version;

// ---------- what the phone signs
type About = { what: 'join' | 'new-phone' | 'sign-in' | 'forgot' | 'question' | 'answer' | 'pay'; about: string[] };
/** The same text as in platform/inside/phones.go of the backend. Each proof is good once and for one thing. */
async function proof({ what, about }: About) {
  const { nonce } = await ask<{ nonce: string }>('POST', '/challenge');
  const start = getState().start ?? await begin();
  return { nonce, signature: await phoneKey.sign(['binas-core', start.institution, what, nonce, ...about].join('\n')) };
}
function facts() {
  const f = phoneKey.facts();
  return { ...f, hint: f.hint || undefined, app_version: VERSION };
}

// ---------- before the sign in
/** Asks what the institution looks like. Without a connection the last answer counts. */
export async function begin(): Promise<Start> {
  try {
    const start = await ask<Start>('GET', '/start');
    const s = getState();
    const offered = start.languages.map((l) => l.code);
    const language = s.languageChosen && offered.includes(s.language) ? s.language : isLanguage(start.main_language) ? start.main_language : 'en';
    set({ start, language });
    return start;
  } catch (e) {
    const kept = getState().start;
    if (kept) return kept;
    throw e;
  }
}
export const tooOld = (start: Start | null) => {
  const part = (v: string, n: number) => parseInt(v.split('.')[n] ?? '0', 10) || 0;
  if (!start) return false;
  for (const n of [0, 1, 2]) { const d = part(VERSION, n) - part(start.oldest_app, n); if (d) return d < 0; }
  return false;
};

/** Remembers a try, so that the client can close the app while the branch looks. */
function goesOn(t: Try): Way {
  const before = getState().way;
  const way = { ...t, token: t.token ?? before?.token ?? '', asked: t.token ? new Date().toISOString() : before?.asked ?? '' };
  set({ way, number: t.number });
  return way;
}
export type Joining = Omit<Input['join'], 'key' | 'phone' | 'proof' | 'language'>;
export async function join(f: Joining) {
  const key = await phoneKey.make();
  return goesOn(await ask<Try>('POST', '/join', null, { ...f, key, phone: facts(), language: getState().language, proof: await proof({ what: 'join', about: [f.account, f.username] }) } satisfies Input['join']));
}
export async function newPhone(username: string, password: string) {
  const key = await phoneKey.make();
  return goesOn(await ask<Try>('POST', '/new-phone', null, { username, password, key, phone: facts(), language: getState().language, proof: await proof({ what: 'new-phone', about: [username] }) } satisfies Input['newPhone']));
}
/** With the PIN for a new password, and with the password for a new PIN. The code by SMS is the second proof. */
export async function forgot(what: 'pin' | 'password', other: string) {
  const { number, user } = getState();
  if (!number || !user) throw new No('phone_unknown');
  return goesOn(await ask<Try>('POST', '/forgot', null, { number, client: user, what, other, proof: await proof({ what: 'forgot', about: [number, user, what] }) } satisfies Input['forgot']));
}
const step = async (path: string, body?: object) => goesOn(await ask<Try>(path ? 'POST' : 'GET', `/try${path}`, getState().way?.token, body));
export const giveCode = (code: string) => step('/code', { code });
export const codeAgain = () => step('/code-again');
export const givePin = (pin: string) => step('/pin', { pin });
export const givePassword = (password: string) => step('/password', { password });
export const giveProof = (p: NonNullable<Try['proof']>, papers?: { name: string; content: string }[]) => step('/proof', { proof: p, papers });
export const lookAgain = () => step('');
/** The way in is over, well or badly. */
export const endWay = (done: boolean) => {
  const { way } = getState();
  if (done && way) set({ users: withUser(getState(), { client: way.client, name: getState().users.find((u) => u.client === way.client)?.name ?? '' }), user: way.client, way: null });
  else set({ way: null });
};

// ---------- signed in
function enters(me: Me) {
  const s = getState();
  const { language, look, hide_amounts } = me.settings;
  hideAgain();
  set({
    me, token: me.token ?? s.token, idleAt: Date.now(), users: withUser(s, { client: me.client, name: me.name }), user: me.client, number: me.number,
    // What the client chose lies at the server, so that it comes back on another phone.
    ...(language && isLanguage(language) ? { language, languageChosen: true } : null), ...(look ? { look } : null), ...(hide_amounts === undefined ? null : { hide: hide_amounts }),
  });
  // A choice on this phone before the first sign in goes to the server now.
  if (!language && s.languageChosen) void saveSettings({ language: s.language }).catch(() => {});
}
export async function signIn(pin: string) {
  const { number, user } = getState();
  if (!number || !user) throw new No('phone_unknown');
  enters(await ask<Me>('POST', '/sign-in', null, { number, client: user, pin, phone: facts(), proof: await proof({ what: 'sign-in', about: [number, user] }) } satisfies Input['signIn']));
}
const leave = new Set<() => void>();
/** The app shows the PIN page again when this is called. */
export const onLocked = (f: () => void) => { leave.add(f); return () => { leave.delete(f); }; };
export function lock() {
  hideAgain();
  if (!getState().token) return;
  set({ token: null, me: null });
  leave.forEach((f) => f());
}
export async function signOut() {
  const { token } = getState();
  lock();
  if (token) await ask('POST', '/sign-out', token).catch(() => {});
}
/** A question of somebody who is signed in. When the session is over, the PIN page comes. */
export async function mine<T>(method: 'GET' | 'POST' | 'PUT', path: string, body?: object): Promise<T> {
  const { token } = getState();
  try {
    return await ask<T>(method, path, token, body);
  } catch (e) {
    if (e instanceof No && ['signed_out', 'not_signed_in', 'phone_blocked', 'phone_replaced'].includes(e.code) && token === getState().token) lock();
    throw e;
  }
}
/** Each touch counts. The server counts on its own, so the app is a little earlier. */
export const touched = () => { const s = getState(); if (s.token) s.idleAt = Date.now(); };
export const idle = () => { const s = getState(); return !!s.token && !!s.me && Date.now() - s.idleAt > (s.me.idle_seconds - 15) * 1000; };

export const saveSettings = (s: Input['settings']) => mine('PUT', '/me/settings', s);
export const changeSecret = (what: 'pin' | 'password', old: string, fresh: string) => mine('PUT', '/me/secret', { what, old, new: fresh } satisfies Input['secret']);
/** The yes to a payment. This phone signs what it is and how much. The same yes twice pays once. */
export const pay = async (id: string, total: string, pin: string, category?: PayCategory, later?: Input['yes']['later']) => mine<Receipt>('POST', '/pay', { id, total, pin, category, later, proof: await proof({ what: 'pay', about: [id, total, ...(later ? [later.loan_id, later.terms] : [])] }) } satisfies Input['yes']);
/** The yes to a loan. This phone signs which facts the client read. */
export const takeLoan = async (offer: string, yes: Omit<Input['loan'], 'pin' | 'proof'>, pin: string) => mine('POST', `/phone-loans/${offer}/take`, { ...yes, pin, proof: await proof({ what: 'pay', about: [yes.loan_id, yes.terms] }) } satisfies Input['loan']);
export const phones = async () => (await mine<{ items: PhoneOfClient[] }>('GET', '/me/phones')).items;
export async function stopPhone(p: PhoneOfClient, reason: Input['stop']['reason'], pin: string) {
  await mine('POST', `/me/phones/${p.registration}/stop`, { reason, pin } satisfies Input['stop']);
  if (!p.this) return;
  const s = getState();
  await fingerOff();
  set({ users: s.users.filter((u) => u.client !== s.user), user: null });
  lock();
}

// ---------- another phone wants to come in
export async function questions(): Promise<Question[]> {
  const { number } = getState();
  if (!number) return [];
  return (await ask<{ items: Question[] }>('POST', '/questions', null, { number, proof: await proof({ what: 'question', about: [number] }) })).items;
}
export async function answer(q: Question, yes: boolean) {
  const number = getState().number!;
  await ask('POST', `/questions/${q.id}/answer`, null, { number, yes, proof: await proof({ what: 'answer', about: [number, q.id, yes ? 'yes' : 'no'] }) });
}

// ---------- fingerprint or face: the PIN lies in the safe part of the phone and comes out only for them
const safe = (client: string) => `binas.pin.${client}`;
export const fingerCan = () => Platform.OS !== 'web' && SecureStore.canUseBiometricAuthentication();
export async function fingerOn(pin: string, ask: string) {
  const s = getState();
  if (!s.user) return;
  await SecureStore.setItemAsync(safe(s.user), pin, { requireAuthentication: true, authenticationPrompt: ask, keychainAccessible: SecureStore.WHEN_PASSCODE_SET_THIS_DEVICE_ONLY });
  set({ users: s.users.map((u) => (u.client === s.user ? { ...u, finger: true } : u)) });
}
export async function fingerOff() {
  const s = getState();
  if (!s.user) return;
  if (Platform.OS !== 'web') await SecureStore.deleteItemAsync(safe(s.user)).catch(() => {});
  set({ users: s.users.map((u) => (u.client === s.user ? { ...u, finger: false } : u)) });
}
/** Nothing when the client stopped it, or when a new finger was added to the phone: then the PIN is asked. */
export const fingerPin = (ask: string) => {
  const { user } = getState();
  return user ? SecureStore.getItemAsync(safe(user), { requireAuthentication: true, authenticationPrompt: ask }).catch(() => null) : Promise.resolve(null);
};
