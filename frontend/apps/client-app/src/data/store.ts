import AsyncStorage from '@react-native-async-storage/async-storage';
import { useSyncExternalStore } from 'react';
import { money, shortDay, type Day, type Minor } from '@binas/format';
import type { LanguageId } from '@binas/languages';
import type { AppLook, IconName, LookName } from '@binas/ui-mobile';
import { CLIENT } from './client';
import { budgetState } from './rules';
import { ACCOUNTS, CATEGORIES, DAY_LIMIT, DAY_USED, LINES, MINIMUM, PEOPLE, PHONE, SCHEDULE, TODAY, category, type AccountId, type CategoryId, type Line, type Person } from './sample';

export type Outcome = 'paid' | 'pending' | 'failed' | 'refund';
export type IntentKind = 'send' | 'bank' | 'bill' | 'mini' | 'shop' | 'charge' | 'repay' | 'move' | 'exchange';
/** A payment that waits for the PIN. Total = amount + fee. */
export type Intent = {
  kind: IntentKind; amount: Minor; fee: Minor; from?: AccountId; category?: CategoryId;
  /** Name for the line in the account. */
  title: string; icon: IconName; to: string;
  big?: string; sub: string; rows: [string, string][];
  button: string; done: string; doneText: string;
  into?: AccountId; into_amount?: Minor; repay?: 'next' | 'whole' | 'other'; order?: Record<string, number>; note?: string; biller?: string; miniApp?: string;
};
export type Receipt = Intent & { id: string; status: Outcome; reference: string; time: string; from: AccountId };

export type AppNotice = { id: string; icon: IconName; title: string; sub: string; day: Day; to?: 'Repay' | 'BudgetAlerts' | 'Activity' | 'Orders' | 'Applications'; unread?: boolean; news?: boolean };
export type Application = { id: string; title: string; status: 'Pending' | 'Approved' | 'Withdrawn'; day: string; kind: 'loan' | 'other' };
export type Order = { id: string; items: Record<string, number>; total: Minor; time: string };
export type Alias = { name: string; into: AccountId };

export type State = {
  signedUp: boolean; name: string; appLook: AppLook; language: LanguageId; languageChosen: boolean;
  balances: Record<AccountId, Minor>; lines: Line[]; seq: number; sentToday: Minor;
  main: AccountId; ask: boolean; order: AccountId[]; hidden: AccountId[]; blocked: AccountId[]; nick: Partial<Record<AccountId, string>>; look: Record<AccountId, LookName>;
  limits: Record<CategoryId, Minor>; remind: Partial<Record<CategoryId, number>>;
  loanPaid: number; charge: boolean; people: Person[]; aliases: Alias[]; cart: Record<string, number>; orders: Order[]; applications: Application[]; notices: AppNotice[]; pocket: AccountId[];
  guarantee: 'waiting' | 'yes' | 'no'; askedGuarantors: string[]; report: boolean;
  settings: { hide: boolean; finger: boolean; fingerPay: boolean; larger: boolean; remind: boolean; read: boolean; pictures: boolean; lock: boolean; offers: boolean; sms: boolean; otherLoans: boolean; location: boolean; shareName: boolean };
  /** Preview only: how the next payment ends. */
  outcome: Outcome;
};

const first = (): State => ({
  signedUp: false, name: CLIENT.name, appLook: 'fancy', language: 'en', languageChosen: false,
  balances: Object.fromEntries(ACCOUNTS.map((a) => [a.id, a.balance])) as State['balances'], lines: LINES, seq: 91911, sentToday: DAY_USED,
  main: 'day', ask: false, order: ACCOUNTS.map((a) => a.id), hidden: ['usd', 'sch'], blocked: [], nick: {}, look: Object.fromEntries(ACCOUNTS.map((a) => [a.id, a.look])) as State['look'],
  limits: Object.fromEntries(CATEGORIES.map((c) => [c.id, c.limit])) as State['limits'], remind: {},
  loanPaid: 5, charge: true, people: PEOPLE, aliases: [{ name: CLIENT.alias, into: 'sav' }, { name: PHONE, into: 'sav' }], cart: { coffee: 2, honey: 1 }, orders: [],
  applications: [{ id: 'a1', title: 'Small business loan, 40,000.00', status: 'Pending', day: '23 Dec 2026, 12:20', kind: 'loan' }],
  notices: [
    { id: 'n1', icon: 'bell', title: 'Longer hours in Merkato', sub: 'News from us', day: TODAY, news: true, unread: true },
    { id: 'n2', icon: 'hand-coins', title: 'Payment due on 15 Jan', sub: '5,500.80 for loan 000000457', day: TODAY, to: 'Repay', unread: true },
    { id: 'n3', icon: 'arrow-down-to-line', title: '2,000.00 received', sub: 'Savings 000000812', day: '2026-12-21', to: 'Activity' },
    { id: 'n4', icon: 'gauge', title: 'School budget is used up', sub: '2,500.00 of 2,500.00', day: '2026-12-01', to: 'BudgetAlerts' },
    { id: 'n5', icon: 'percent', title: 'Interest of 32,640.00 added', sub: 'Savings 000000812', day: '2026-11-30', to: 'Activity' },
  ],
  pocket: ['sav', 'sch'], guarantee: 'waiting', askedGuarantors: [], report: false,
  settings: { hide: true, finger: true, fingerPay: false, larger: false, remind: true, read: false, pictures: false, lock: true, offers: false, sms: false, otherLoans: true, location: true, shareName: false },
  outcome: 'paid',
});

// ---------- the store
// A new number each time the samples change, so that a phone with an older preview gets the new ones.
const KEY = 'binas.preview.2';
let state = first();
const listeners = new Set<() => void>();
let saving: ReturnType<typeof setTimeout> | undefined;

export const getState = () => state;
export function set(change: Partial<State> | ((s: State) => Partial<State>)) {
  state = { ...state, ...(typeof change === 'function' ? change(state) : change) };
  listeners.forEach((l) => l());
  clearTimeout(saving);
  saving = setTimeout(() => { AsyncStorage.setItem(KEY, JSON.stringify(state)).catch(() => {}); }, 250);
}
export const setSetting = (change: Partial<State['settings']>) => { if ('hide' in change) hideAgain(); set((s) => ({ settings: { ...s.settings, ...change } })); };
export async function load() {
  try {
    const text = await AsyncStorage.getItem(KEY);
    if (text) {
      const saved = JSON.parse(text) as State;
      state = { ...first(), ...saved, settings: { ...first().settings, ...saved.settings } };
    }
  } catch {
    state = first();
  }
  listeners.forEach((l) => l());
}
/** Back to the sample data, still signed in and in the same language. */
export const reset = () => { hideAgain(); set((s) => ({ ...first(), signedUp: s.signedUp, name: s.name, appLook: s.appLook, language: s.language, languageChosen: s.languageChosen })); };

export function useStore<T>(pick: (s: State) => T): T {
  const s = useSyncExternalStore((l) => { listeners.add(l); return () => listeners.delete(l); }, () => state, () => state);
  return pick(s);
}

// ---------- hidden amounts: what was opened with an eye button is never written to the phone
export type SeenKey = AccountId | 'total' | 'latest' | 'activity' | 'statement' | 'pocket' | `lines-${AccountId}`;
let turned: SeenKey[] = [];
const eyeListeners = new Set<() => void>();
const turn = (keys: SeenKey[]) => { turned = keys; eyeListeners.forEach((l) => l()); };
export const hideAgain = () => turn([]);
/** Amounts start hidden, or start open when the setting says so. Each eye button turns only its own part. */
export function useSeen() {
  const hide = useStore((s) => s.settings.hide);
  const now = useSyncExternalStore((l) => { eyeListeners.add(l); return () => eyeListeners.delete(l); }, () => turned, () => turned);
  return { seen: (k: SeenKey) => now.includes(k) === hide, flip: (k: SeenKey) => turn(now.includes(k) ? now.filter((x) => x !== k) : [...now, k]) };
}

// ---------- the PIN lives only while the app is open, it is never written to the phone
let chosenPin: string | null = null;
let wrongTries = 0;
export const pin = {
  choose: (p: string) => { chosenPin = p; wrongTries = 0; },
  isChosen: () => chosenPin !== null,
  matches: (p: string) => chosenPin !== null && p === chosenPin,
  chosen: () => chosenPin,
  wrong: () => ++wrongTries,
  right: () => { wrongTries = 0; },
  forget: () => { chosenPin = null; wrongTries = 0; },
};

// ---------- questions about the state
export const accountOf = (id: AccountId) => ACCOUNTS.find((a) => a.id === id)!;
export const nameOf = (s: State, id: AccountId) => s.nick[id]?.trim() || accountOf(id).name;
export const usable = (s: State, id: AccountId): Minor => (accountOf(id).use === 'no' ? 0 : Math.max(0, s.balances[id] - (id === 'usd' ? 5_00 : MINIMUM)));
export const canPay = (s: State, id: AccountId) => accountOf(id).use === 'pay' && !s.blocked.includes(id);
export const payers = (s: State) => s.order.filter((id) => accountOf(id).use === 'pay');
export const totalMoney = (s: State) => ACCOUNTS.filter((a) => a.currency === 'ETB' && a.id !== 'loan').reduce((t, a) => t + s.balances[a.id], 0);
export const spent = (s: State, id: CategoryId) => s.lines.reduce((t, l) => (l.category === id && l.amount < 0 && l.day.startsWith('2026-12') ? t - l.amount : t), 0);
export const budget = (s: State, id: CategoryId, more: Minor = 0) => budgetState(s.limits[id], spent(s, id) + more, s.remind[id] ?? 80);
export const budgetTotals = (s: State) => CATEGORIES.reduce((t, c) => (s.limits[c.id] ? { limit: t.limit + s.limits[c.id], spent: t.spent + spent(s, c.id) } : t), { limit: 0, spent: 0 });
export const nextPayment = (s: State) => SCHEDULE[s.loanPaid];
export const leftToday = (s: State) => Math.max(0, DAY_LIMIT - s.sentToday);
export const cartSum = (s: State) => Object.values(s.cart).reduce((t, n) => t + n, 0);
export const now = () => { const d = new Date(); return `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`; };

// ---------- a message that slides in from the top
export type Banner = { id: number; title: string; text: string; icon: IconName };
let banner: Banner | null = null;
const bannerListeners = new Set<() => void>();
export const showBanner = (title: string, text: string, icon: IconName = 'bell') => { banner = { id: Date.now(), title, text, icon }; bannerListeners.forEach((l) => l()); };
export const hideBanner = () => { banner = null; bannerListeners.forEach((l) => l()); };
export const useBanner = () => useSyncExternalStore((l) => { bannerListeners.add(l); return () => bannerListeners.delete(l); }, () => banner, () => banner);

let noticeId = 0;
export const notify = (n: Omit<AppNotice, 'id' | 'day'>) => set((s) => ({ notices: [{ ...n, id: `new${Date.now()}${noticeId++}`, day: TODAY, unread: true }, ...s.notices] }));

// ---------- payments
/** Does the payment on the samples. Nothing leaves the phone. */
export function pay(intent: Intent, from: AccountId): Receipt {
  const s = state;
  const status = s.outcome;
  const reference = intent.kind === 'mini' || intent.kind === 'shop' ? `BC-2312-00${s.seq % 10000}` : String(s.seq);
  const receipt: Receipt = { ...intent, from, id: `r${s.seq}`, status, reference, time: `23 Dec 2026, ${now()}` };
  if (status === 'failed' || status === 'refund') {
    set({ outcome: 'paid', seq: s.seq + 1 });
    return receipt;
  }
  const total = intent.amount + intent.fee;
  if (total > usable(s, from)) throw new Error('Not enough money on the card');
  const line = (account: AccountId, amount: Minor, title: string, note: string, cat?: CategoryId): Line => ({ id: `p${s.seq}${account}`, account, day: TODAY, time: now(), icon: intent.icon, title, note, amount, category: cat, reference, hold: status === 'pending' });
  const lines: Line[] = [line(from, -total, intent.title, intent.category ? category(intent.category).name : intent.kind === 'move' ? 'Own transfer' : intent.kind === 'repay' ? 'Loan •••• 457' : intent.kind === 'exchange' ? 'Exchange' : 'Payment', intent.category)];
  const balances = { ...s.balances, [from]: s.balances[from] - total };
  const change: Partial<State> = { outcome: 'paid', seq: s.seq + 1 };
  if (intent.into && intent.kind !== 'repay') {
    const add = intent.into_amount ?? intent.amount;
    balances[intent.into] += add;
    lines.unshift(line(intent.into, add, `From ${nameOf(s, from)}`, intent.kind === 'exchange' ? 'Exchange' : 'Own transfer'));
  }
  if (intent.kind === 'repay') {
    const less = intent.repay === 'next' ? s.balances.loan - SCHEDULE[s.loanPaid]!.left : intent.repay === 'whole' ? s.balances.loan : Math.min(intent.amount, s.balances.loan);
    balances.loan -= less;
    lines.unshift(line('loan', -less, intent.repay === 'next' ? `Payment ${s.loanPaid + 1}` : 'Payment', 'from the app'));
    change.loanPaid = intent.repay === 'whole' ? SCHEDULE.length : intent.repay === 'next' ? s.loanPaid + 1 : s.loanPaid;
  }
  if (intent.kind === 'send' || intent.kind === 'bank') change.sentToday = s.sentToday + intent.amount;
  if (intent.kind === 'charge') change.charge = false;
  if (intent.order) {
    change.orders = [{ id: `[ORDER ${s.orders.length + 1}]`, items: intent.order, total: intent.amount, time: now() }, ...s.orders];
    const same = JSON.stringify(intent.order) === JSON.stringify(s.cart);
    if (same) change.cart = {};
  }
  const before = intent.category ? budget(s, intent.category) : null;
  set({ ...change, balances, lines: [...lines, ...s.lines] });
  if (intent.category && before) remindBudget(intent.category, before.level);
  return receipt;
}

function remindBudget(id: CategoryId, before: string) {
  const b = budget(state, id);
  const rank = { none: 0, ok: 0, near: 1, full: 2, over: 3 } as Record<string, number>;
  if (rank[b.level]! <= rank[before]!) return;
  const n = category(id).name;
  const title = b.level === 'over' ? `${n} is over the budget` : b.level === 'full' ? `${n} budget is used up` : `${n} is at ${b.percent}%`;
  notify({ icon: 'gauge', title, sub: `${money(b.spent)} of ${money(b.limit)}`, to: 'BudgetAlerts' });
  if (state.settings.remind) setTimeout(() => showBanner('Budget', b.level === 'over' ? `You are over your ${n} budget.` : b.level === 'full' ? `Your ${n} budget is used up.` : `Your ${n} budget is close to its limit.`, 'bell'), 1300);
}

export const setLineCategory = (id: string, cat: CategoryId) => set((s) => ({ lines: s.lines.map((l) => (l.id === id ? { ...l, category: cat, note: category(cat).name } : l)) }));
export const cartAdd = (id: string, by: number) => set((s) => { const n = Math.max(0, (s.cart[id] ?? 0) + by); const cart = { ...s.cart }; if (n) cart[id] = n; else delete cart[id]; return { cart }; });
export const lineSub = (l: Line, tail = true) => `${l.day === TODAY ? 'Today' : shortDay(l.day)}, ${l.note}${tail ? `, ${accountOf(l.account).tail}` : ''}`;
