import { No, newId } from '@binas/client-parts';
import { phoneKey } from '../../../client-app/modules/phone-key';
import { Refused, ask, forget, signedIn, type Answer, type Asks, type S } from './server';
import { SHUT, getState, set, type Own } from './store';
import * as vault from './vault';

export const VERSION = '1.0.0';
/** What the phone signs: the same words as proof in backend/core/internal/field. */
async function proof(what: 'field-add' | 'field-enter', about: string) {
  const { body: c } = await ask<S['FieldChallenge']>({ method: 'POST', path: '/field-challenge', number: newId() });
  return { nonce: c.nonce, signature: await phoneKey.sign(['binas-core', c.institution, what, c.nonce, about].join('\n')) };
}

// ---------- the first time: password and a code, and a yes of the office to this phone
let store = ''; // the key of the data, between the sign in and the choice of a PIN
export type Next = 'Code' | 'Setup' | 'Waiting' | 'ChoosePin';
const after = async (step: S['SignInStep']): Promise<Next> => {
  set({ step });
  return step.step === 'code' ? 'Code' : step.step === 'setup' ? 'Setup' : register();
};
export async function signIn(username: string, password: string): Promise<Next> {
  forget();
  const { body } = await ask<S['SignInStep']>({ method: 'POST', path: '/sign-in', body: { username, password } });
  set({ username });
  return after(body);
}
export const code = async (typed: string) => after((await ask<S['SignInStep']>({ method: 'POST', path: '/sign-in/code', body: { code: typed } })).body);
export const codeAgain = async () => set({ step: (await ask<S['SignInStep']>({ method: 'POST', path: '/sign-in/again' })).body });
export async function register(): Promise<Next> {
  const key = await phoneKey.publicKey() ?? await phoneKey.make();
  const f = phoneKey.facts();
  await ask({ method: 'POST', path: '/field-own', number: newId(), body: { key, ...await proof('field-add', getState().username), model: f.model, system: `${f.system} ${f.system_version}`, app: VERSION } satisfies S['FieldPhoneInput'] });
  return allowed();
}
/** Asks whether the office let this phone in. */
export async function allowed(): Promise<Next> {
  const { body: own } = await ask<Own>({ method: 'GET', path: '/field-own' });
  if (own.phone) set({ phone: { id: own.phone.id, number: own.phone.number } });
  if (!own.store_key) return 'Waiting';
  store = own.store_key;
  return 'ChoosePin';
}
export async function choosePin(pin: string) {
  await vault.setPin(pin, store || undefined);
  store = '';
  await begins();
}

// ---------- every other time: the PIN, also without a connection
const opened = new Set<() => Promise<unknown>>();
/** Runs when the data opened. */
export const onOpen = (what: () => Promise<unknown>) => { opened.add(what); };
async function begins() {
  const [me, own, seen] = [await vault.take<S['Me']>('me'), await vault.take<Own>('own'), await vault.take<string>('seen')];
  set({ open: true, me, own, seen, why: '' });
  touched();
  await Promise.all([...opened].map((what) => what()));
}
/** The tries that are left, or nothing when the PIN was right. */
export async function unlock(pin: string) {
  const left = await vault.openWith(pin);
  if (left === null) await begins();
  return left;
}
export const mustSignIn = async () => !await vault.hasPin();
const locked = new Set<() => void>();
export const onLocked = (l: () => void) => { locked.add(l); return () => { locked.delete(l); }; };
export function lock(why = '') { vault.shut(); forget(); set({ ...SHUT, why }); locked.forEach((l) => l()); }
let last = Date.now();
export const touched = () => { last = Date.now(); };
export const idle = () => getState().open && Date.now() - last > (getState().own?.rule.lock_minutes ?? 5) * 60_000;
export async function signOut() {
  if (signedIn()) await ask({ method: 'POST', path: '/me/sign-out', number: newId() }).catch(() => {});
  await vault.forgetPin();
  lock();
}

// ---------- the phone shows itself with its key
let entering: Promise<void> | null = null;
const enter = () => (entering ??= (async () => {
  const { phone } = getState();
  if (!phone) throw new No('not_signed_in');
  try { await ask({ method: 'POST', path: '/field-enter', body: { phone_id: phone.id, ...await proof('field-enter', phone.id) } satisfies S['FieldEnter'] }); } catch (e) { await ended(e); throw e; }
})().finally(() => { entering = null; }));
/** A no that ends more than one question. */
async function ended(e: unknown) {
  if (!(e instanceof Refused)) return;
  if (e.code === 'phone_blocked' || e.code === 'phone_unknown') { await vault.eraseAll(); set({ phone: null }); lock('phone_blocked'); }
  // The data stays on the phone. The key comes back with the password and a code.
  else if (e.code === 'password_again') { await vault.forgetPin(); lock('password_again'); }
}
const OVER = ['not_signed_in', 'signed_out', 'session_over'];
/** Asks the office as the officer of this phone. */
export async function asks<T>(what: Asks): Promise<Answer<T>> {
  if (!getState().open) throw new No('shut');
  try {
    if (!signedIn()) await enter();
    let answer: Answer<T>;
    try { answer = await ask<T>(what); } catch (e) {
      if (!(e instanceof Refused) || !OVER.includes(e.code)) { await ended(e); throw e; }
      forget();
      await enter();
      answer = await ask<T>(what);
    }
    heard();
    return answer;
  } catch (e) {
    if (e instanceof Refused) heard(); else if (getState().online) set({ online: false });
    throw e;
  }
}
let noted = 0;
function heard() {
  if (!getState().open) return;
  const now = new Date();
  if (getState().online && now.getTime() - noted < 15_000) return;
  noted = now.getTime();
  set({ online: true, seen: now.toISOString() });
  vault.keep('seen', now.toISOString()).catch(() => {});
}
