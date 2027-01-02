import { useCallback, useEffect, useState } from 'react';
import { No } from '@binas/client-parts';
import { asks } from './session';
import type { S } from './server';
import { getState, set, useStore, type Own } from './store';
import * as vault from './vault';

/** An answer of the office and when it came. */
export type Kept<T> = { at: string; data: T };
const name = (path: string) => `read ${path}`;
export const kept = <T>(path: string) => vault.take<Kept<T>>(name(path));
export async function fetchNow<T>(path: string): Promise<Kept<T>> {
  const { body } = await asks<T>({ method: 'GET', path });
  const fresh = { at: new Date().toISOString(), data: body };
  await vault.keep(name(path), fresh);
  return fresh;
}
export type Read<T> = { data?: T; at?: string; /** It comes from the phone, not from the office. */ old: boolean; error: unknown; busy: boolean; again: () => void };
/** What the phone has at once, and what the office says as soon as it answers. */
export function useRead<T>(path: string | null): Read<T> {
  const [now, setNow] = useState<{ path: string | null; kept?: Kept<T>; old: boolean; error: unknown; busy: boolean }>({ path: null, old: true, error: null, busy: true });
  const [turn, setTurn] = useState(0);
  const turns = useStore((s) => s.line.filter((e) => e.state === 'sent').length);
  useEffect(() => {
    if (!path) return;
    let here = true;
    (async () => {
      const old = await kept<T>(path);
      if (here) setNow((n) => ({ path, kept: old ?? undefined, old: n.path === path ? n.old : true, error: null, busy: true }));
      try { const fresh = await fetchNow<T>(path); if (here) setNow({ path, kept: fresh, old: false, error: null, busy: false }); } catch (error) { if (here) setNow({ path, kept: old ?? undefined, old: true, error, busy: false }); }
    })().catch(() => {});
    return () => { here = false; };
  }, [path, turn, turns]);
  const mine = now.path === path;
  return { data: mine ? now.kept?.data : undefined, at: mine ? now.kept?.at : undefined, old: !mine || now.old, error: mine ? now.error : null, busy: !mine || now.busy, again: useCallback(() => setTurn((n) => n + 1), []) };
}

// ---------- the day on the phone
export const paths = {
  sheet: (me: string) => `/collection-sheets/start?officer=${me}`,
  groupSheet: (group: string) => `/collection-sheets/start?group=${group}`,
  visits: (user: string, from: string, to: string) => `/field-visits?user=${user}&from=${from}&to=${to}`,
  clients: '/clients', client: (id: string) => `/clients/${id}`, notes: (id: string) => `/clients/${id}/notes`,
  groups: (kind: 'group' | 'center', staff: string) => `/groups?kind=${kind}&staff=${staff}&limit=100`, group: (id: string) => `/groups/${id}`,
  loansOf: (client: string) => `/loans?client=${client}`, loan: (id: string) => `/loans/${id}`, accountsOf: (client: string) => `/accounts?client=${client}`,
  late: (staff: string) => `/late-loans?list=late&officer=${staff}`, lateLoan: (id: string) => `/late-loans/${id}`,
  clientForm: () => `/client-form?office=${getState().me?.office.id ?? ''}`, surveys: '/surveys', calculator: '/loan-calculator', savings: (client: string) => `/account-form?kind=savings&client=${client}`, loanForm: '/loan-applications/form',
  check: '/requests?list=to_check', mine: '/requests?list=mine', request: (id: string) => `/requests/${id}`, reports: '/reports', applications: (staff: string) => `/loan-applications?owner=${staff}`,
};
export const plusDays = (day: string, n: number) => new Date(Date.parse(`${day}T12:00:00Z`) + n * 86_400_000).toISOString().slice(0, 10);
export const today = () => { const d = new Date(); return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`; };
export const staffId = () => getState().own?.employee_id ?? '';

/** All clients of the officer, in one list for searching on the phone. */
export const MY_CLIENTS = 'my clients';
/** The products for an account are asked for one client. The same ones are right for a new client, who has no number yet. */
export const someClient = (all: S['Client'][]) => all.find((c) => c.status === 'active' && c.kind === 'person')?.id;
const wait = (ms: number) => new Promise((done) => { setTimeout(done, ms); });
/** The office takes 120 questions a minute from one person. Some stay free for the officer's own steps. */
const PACE = 650;
async function calm<T>(path: string): Promise<Kept<T> | null> {
  for (let tries = 0; ; tries++) {
    try { return await fetchNow<T>(path); } catch (e) {
      const no = e instanceof No ? e.code : 'later';
      if (no === 'too_many_requests' && tries < 5) { await wait(15_000); continue; }
      // No right to see it, or it is not there any more: the others still come.
      if (['no_connection', 'later', 'too_many_requests', 'shut', 'not_signed_in'].includes(no)) throw e;
      return null;
    }
  }
}
export async function own() {
  const before = getState().line.filter((e) => e.state === 'sent' && e.money && !e.money.counted);
  const { data } = await fetchNow<Own>('/field-own');
  const { store_key: _, ...rest } = data;
  await vault.keep('own', rest);
  set({ own: rest });
  return before;
}
let running: Promise<void> | null = null;
/** Brings the work of the day to the phone. Details of a client come again only when they changed in the list, or after a day. */
export const fetchDay = () => (running ??= day().finally(() => { running = null; set({ loading: null }); }));
async function day() {
  const me = (await fetchNow<S['Me']>('/me')).data;
  await vault.keep('me', me);
  set({ me });
  const staff = staffId();
  const from = today();
  const base = [paths.visits(me.id, from, plusDays(from, 7)), paths.clientForm(), paths.surveys, paths.calculator, paths.loanForm, paths.check, paths.reports, '/offices?limit=100'];
  if (staff) base.push(paths.sheet(staff), paths.groups('group', staff), paths.groups('center', staff), paths.late(staff));
  for (const p of base) await calm(p);
  if (!staff) return;
  const before = new Map(((await vault.take<Kept<S['Client'][]>>(MY_CLIENTS))?.data ?? []).map((c) => [c.id, JSON.stringify(c)]));
  const all: S['Client'][] = [];
  for (let next: string | undefined = ''; next !== undefined;) {
    const page: Kept<S['ClientList']> | null = await calm<S['ClientList']>(`${paths.clients}?staff=${staff}&limit=100${next ? `&cursor=${encodeURIComponent(next)}` : ''}`);
    all.push(...page?.data.items ?? []);
    next = page?.data.next || undefined;
  }
  await vault.keep(MY_CLIENTS, { at: new Date().toISOString(), data: all });
  const one = someClient(all);
  if (one) await calm(paths.savings(one));
  const groups = [...(await kept<S['GroupList']>(paths.groups('group', staff)))?.data.items ?? [], ...(await kept<S['GroupList']>(paths.groups('center', staff)))?.data.items ?? []];
  const due = new Set((await kept<S['CollectionStart']>(paths.sheet(staff)))?.data.clients.map((c) => c.client.id) ?? []);
  const more: string[] = groups.flatMap((g) => [paths.group(g.id), ...(g.kind === 'group' ? [paths.groupSheet(g.id)] : [])]);
  // Those who pay today come first, so that a short connection in the morning brings what matters.
  for (const c of [...all].sort((a, b) => Number(due.has(b.id)) - Number(due.has(a.id)))) {
    const have = await kept(paths.client(c.id));
    if (have && before.get(c.id) === JSON.stringify(c) && !due.has(c.id) && Date.now() - Date.parse(have.at) < 86_400_000) continue;
    more.push(paths.client(c.id), paths.loansOf(c.id), paths.accountsOf(c.id));
  }
  for (const [i, p] of more.entries()) {
    set({ loading: { done: i, all: more.length } });
    const got = await calm<S['LoanList']>(p);
    await wait(PACE);
    if (!p.startsWith('/loans?')) continue;
    for (const l of got?.data.items ?? []) if (l.status === 'active') { await calm(paths.loan(l.id)); await wait(PACE); }
  }
  await vault.keep('day', from);
}
