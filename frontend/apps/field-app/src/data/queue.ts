import { No, addAmounts, less, newId } from '@binas/client-parts';
import { sendAll, type Entry, type Way } from './line';
import { choose, type Clash, type Plain } from './merge';
import { fetchDay, own, paths } from './reads';
import type { S } from './server';
import { asks, onOpen } from './session';
import { bytes } from './seal';
import { getState, set } from './store';
import * as vault from './vault';

const KEEP_DAYS = 7;
const LINE = 'line';
let writing: Promise<unknown> = Promise.resolve();
/** One change of the list after another, and on the disk before the officer reads that it is saved. */
function change(next: (line: Entry[]) => Entry[]): Promise<void> {
  const turn = writing.then(async () => { const line = next(getState().line); await vault.keep(LINE, line); set({ line }); });
  writing = turn.catch(() => {});
  return turn;
}
onOpen(async () => {
  const old = Date.now() - KEEP_DAYS * 86_400_000;
  const line = await vault.take<Entry[]>(LINE) ?? [];
  const gone = (e: Entry) => (e.state === 'sent' || e.state === 'asked') && Date.parse(e.done_at ?? e.at) < old && (!e.money || e.money.counted);
  for (const e of line.filter(gone)) for (const f of e.files) await vault.drop(`file ${f.key}`);
  set({ line: line.filter((e) => !gone(e)) });
  void sync();
});

export type Draft = Omit<Entry, 'id' | 'number' | 'state' | 'at' | 'files'> & { id?: string; files?: { key: string; name: string; content: string }[] };
/** Writes an entry on the phone. It is safe there before anything is sent. */
export async function add({ id = newId(), files = [], ...draft }: Draft): Promise<string> {
  for (const f of files) await vault.keep(`file ${f.key}`, f.content);
  await change((line) => [...line, { ...draft, id, number: newId(), state: 'waits', at: new Date().toISOString(), files: files.map(({ key, name }) => ({ key, name })) }]);
  poke();
  return id;
}
/** Takes back what was not sent. Money that somebody gave is never taken away here: a correction goes over the office. */
export async function takeBack(id: string) {
  await change((line) => line.filter((e) => e.id !== id || !!e.money || !['waits', 'refused', 'clash'].includes(e.state)));
}
export async function again(id: string, body?: Plain) { await change((line) => line.map((e) => (e.id === id ? { ...e, state: 'waits', error: undefined, field: undefined, clashes: undefined, number: newId(), body: body ?? e.body } : e))); poke(); }
export async function answerClash(e: Entry, mine: Record<string, boolean>) {
  const chosen = (e.clashes ?? []).reduce<Plain>((r, c: Clash) => choose(r, c, mine[c.at] ?? false), e.theirs ?? {});
  await again(e.id, { ...chosen, version: e.body.version });
}

const way: Way = {
  newNumber: newId,
  keep: (e) => change((line) => line.map((x) => (x.id === e.id ? e : x))),
  send: async (e) => { const { status, body } = await asks<{ request_id?: string }>({ method: e.method, path: e.path, body: e.body, number: e.number }); return status === 202 ? body.request_id ?? 'asked' : null; },
  upload: async (key, name, number) => {
    const content = await vault.take<string>(`file ${key}`);
    if (!content) throw new No('file_broken');
    return (await asks<S['File']>({ method: 'POST', path: `/files?name=${encodeURIComponent(name)}`, number, file: { name, content: bytes(content) } })).body.id;
  },
  known: async (client) => { try { return (await asks<S['ClientFull']>({ method: 'GET', path: paths.client(client) })).body.client.status === 'active'; } catch (e) { if (e instanceof No && e.code === 'not_found') return false; throw e; } },
  again: async (e) => {
    if (e.kind === 'change') { const { body } = await asks<S['ClientFull']>({ method: 'GET', path: e.from! }); const { version, ...now } = body.details; return { version, now: { ...now, mobile: body.client.mobile, email: body.email } }; }
    if (e.kind === 'meeting') { const { body } = await asks<S['GroupMeetingFull']>({ method: 'GET', path: e.from! }); return { version: body.version, now: Object.fromEntries(body.members.filter((m) => m.came).map((m) => [m.id, m.came])) }; }
    const { body } = await asks<S['FieldVisitList']>({ method: 'GET', path: e.from! });
    const v = body.items.find((x) => `/field-visits/${x.id}` === e.path);
    if (!v) throw new No('not_found');
    return { version: v.version, now: { client_id: v.client.id, day: v.day, purpose: v.purpose, state: v.state, note: v.note } };
  },
};
/** What became of the entries that a second person looks at. */
async function answers() {
  for (const e of getState().line.filter((x) => x.state === 'asked' && x.request).slice(0, 20)) {
    const { state } = (await asks<S['ApprovalFull']>({ method: 'GET', path: paths.request(e.request!) })).body.request;
    if (state === 'waiting') continue;
    const yes = state === 'approved' || state === 'corrected';
    await way.keep({ ...e, state: yes ? 'sent' : 'refused', error: yes ? undefined : 'said_no', request: undefined });
  }
}
let running: Promise<void> | null = null;
/** Sends what waits, asks how much cash the office counts, and brings the day when it is not here yet. */
export const sync = (day = false) => (running ??= (async () => {
  if (!getState().open) return;
  set({ sending: true });
  try {
    if (await sendAll(() => getState().line, way) === 'stopped') return;
    const counted = new Set((await own()).map((e) => e.id));
    if (counted.size) await change((line) => line.map((e) => (counted.has(e.id) && e.money ? { ...e, money: { ...e.money, counted: true } } : e)));
    if (await vault.take<number>('receipt') === null) await vault.keep('receipt', await lastReceipt());
    await answers();
    const have = await vault.take<string>('day');
    if (day || have !== new Date().toLocaleDateString('sv')) void fetchDay().catch(() => {});
  } catch { /* the next turn tries again */ } finally { set({ sending: false }); }
})().finally(() => { running = null; }));

/** Something new to send: now, or right after the turn that runs. */
const poke = () => { if (running) void running.then(() => sync()); else void sync(); };

// ---------- the cash of the officer
/** What the officer holds: what the office counted, and what it does not know yet. */
export function holds(s = getState()): { currency: string; amount: string } {
  const currency = s.own?.rule.currency ?? 'ETB';
  const known = s.own?.cash.find((c) => c.currency === currency)?.holds ?? '0';
  return { currency, amount: addAmounts([known, ...s.line.filter((e) => e.money && !e.money.counted && e.money.currency === currency).map((e) => e.money!.amount)]) };
}
/** Why no more cash may be taken now, or nothing. */
export function mayNot(amount: string, s = getState()): 'most' | 'long' | null {
  const rule = s.own?.rule;
  if (!rule || !s.seen || Date.now() - Date.parse(s.seen) > rule.offline_hours * 3_600_000) return 'long';
  return less(rule.most_cash, addAmounts([holds(s).amount, amount || '0'])) ? 'most' : null;
}
/** A phone that lost its data asks the office which receipt was its last one. */
async function lastReceipt(): Promise<number> {
  const { body } = await asks<S['FieldCollectionList']>({ method: 'GET', path: '/field-own/collections?limit=100' });
  return Math.max(0, ...body.items.filter((c) => c.receipt.startsWith(`F${getState().phone?.number}-`)).map((c) => Number(c.receipt.split('-')[1])));
}
/** The next receipt of this phone. The number is used up before the receipt is shown, so that no two clients get the same one. */
export async function nextReceipt(): Promise<{ n: number; text: string }> {
  const phone = getState().phone;
  const own = getState().line.map((e) => Number(e.body.receipt ?? 0));
  let n = Math.max(await vault.take<number>('receipt') ?? await lastReceipt(), ...own);
  n += 1;
  await vault.keep('receipt', n);
  return { n, text: `F${phone?.number}-${n}` };
}
