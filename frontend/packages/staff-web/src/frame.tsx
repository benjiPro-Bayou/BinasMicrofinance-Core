'use client';

import { usePathname } from 'next/navigation';
import Link from 'next/link';
import { useEffect, useMemo, useState, type ReactNode } from 'react';
import { Button, Card, findPlace, Note, Shell, type FindRecords } from '@binas/ui-web';
import { type Schemas } from '@binas/api-client';
import { core, newNotice } from './core';
import type { Environment } from './environment';
import { kinds, placeOfAccount, statuses as accountStatuses } from './accounts/words';
import { placeOfClient } from './clients/find';
import { kindNames, statuses } from './clients/words';
import { isClosed, otherPortals, portalOf, portals, shownMenus, type MyMenus, type PortalId } from './menus';
import { correct, useCorrecting } from './correcting';
import { useLook } from './look';
import { MeProvider, useSignedIn } from './me';
import { keepWork, PortalProvider } from './portal';
import { ownRequests } from './requests';
import { useLargeText } from './text-size';

const copies: Record<Environment, string | undefined> = {
  dev: 'Copy for building. Samples only.',
  test: 'Test copy. Samples only.',
  training: 'Training copy. Samples only.',
  live: undefined,
};

const none = { toCheck: 0, mine: 0 };

/** The search on top also finds clients, groups and centers, and with a number also accounts and shares. Their pages can be in another portal. */
const findRecords = (portal: PortalId, may: { clients: boolean; accounts: boolean; shares: boolean }): FindRecords => async (text, signal) => {
  const number = /\d{3}/.test(text);
  const query = { search: text, limit: 5 };
  const [clients, accounts, shares] = await Promise.all([
    may.clients ? core.GET('/search', { params: { query: { search: text } }, signal }) : undefined,
    may.accounts && number ? core.GET('/accounts', { params: { query }, signal }) : undefined,
    may.shares && number ? core.GET('/share-accounts', { params: { query }, signal }) : undefined,
  ]);
  if ([clients, accounts, shares].some((a) => a && !a.data)) throw new Error('no answer');
  const found = (name: string, what: string, office: string, status: string | undefined, path: string) => {
    const home = portalOf(path);
    return { name, where: [what, office, ...(status ? [status.toLowerCase()] : [])].join(', '), path, base: home && home.id !== portal ? home.base : undefined };
  };
  return {
    more: [clients?.data?.more, accounts?.data?.next, shares?.data?.next].some(Boolean),
    items: [
      ...(accounts?.data?.items ?? []).map((a) => found(a.client.name, `${kinds[a.kind][0]} ${a.number}`, a.office.name, a.status === 'active' ? undefined : accountStatuses[a.status][0], placeOfAccount(a))),
      ...(shares?.data?.items ?? []).map((a) => found(a.client.name, `Shares ${a.number}`, a.office.name, a.status === 'active' ? undefined : 'Closed', `/back-office/shares/${a.id}`)),
      ...(clients?.data?.items ?? []).map((c) => found(c.name, `${kindNames[c.kind as keyof typeof kindNames] ?? c.kind} ${c.number}`, c.office, c.status === 'active' ? undefined : statuses[c.status as keyof typeof statuses]?.[0] ?? c.status, placeOfClient(c))),
    ],
  };
};

export function Frame({ portal, environment, children }: { portal: PortalId; environment: Environment; children: ReactNode }) {
  useLargeText();
  const [system, setSystem] = useState<Schemas['System']>();
  useEffect(() => {
    let stop = false;
    // Read again now and then: the business date moves at the day end.
    const read = () => void core.GET('/system').then(({ data }) => { if (!stop && data) setSystem(data); }, () => undefined);
    read();
    const every = setInterval(read, 5 * 60_000);
    return () => { stop = true; clearInterval(every); };
  }, []);
  const path = usePathname();
  const outside = path.startsWith('/sign-in');
  const { me, problem, again } = useSignedIn(!outside);
  const look = useLook();
  const waiting = useWaiting(me !== undefined);
  const mine = useMyMenus(!outside);
  const live = environment === 'live';
  const menus = useMemo(() => shownMenus(portal, live, me?.rights, mine).map((w) => ({
    ...w, color: look.color ?? w.color,
    sections: w.sections.map((s) => ({ ...s, pages: s.pages.map((p) => p.path.endsWith('/to-check') ? { ...p, badge: ownRequests(w.id) ? waiting.mine : waiting.toCheck } : p) })),
  })), [portal, live, me?.rights, mine, look.color, waiting]);
  const others = useMemo(() => me && otherPortals(portal, live, me.rights, mine), [portal, live, me, mine]);
  const find = useMemo(() => {
    const sees = (right: string) => me?.rights[right] !== undefined;
    const may = { clients: sees('clients.client.view'), accounts: sees('accounts.account.view'), shares: sees('shares.account.view') };
    return may.clients || may.accounts || may.shares ? findRecords(portal, may) : undefined;
  }, [me, portal]);
  const work = me && menus.find((w) => path.split('/')[1] === w.id)?.id;
  useEffect(() => { if (work) keepWork(portal, work); }, [portal, work]);
  if (outside) {
    return (
      <>
        {copies[environment] && <div className="copy-mark">{copies[environment]}</div>}
        {children}
      </>
    );
  }
  const closed = isClosed(portal, mine, path) ? 'This page is not in your menu. The back office decides who sees it.' : findPlace(menus, path)?.page.off;
  return (
    <MeProvider value={{ me, again }}>
      <PortalProvider value={{ id: portal, menus }}>
        <Shell portal={portals[portal].name} brand={look} workspaces={menus} others={others} find={find}
          person={me && { name: me.name, role: me.roles[0] ? (me.roles.length > 1 ? `${me.roles[0]} and ${me.roles.length - 1} more` : me.roles[0]) : me.office.name }} unread={me?.unread}
          businessDate={system?.business_date} copy={copies[environment]}>
          {/* Nothing is read before it is clear who asks. */}
          {me && <Correcting />}
          {me && mine ? closed ? <Note tone="wait">{closed}</Note> : children : problem ? <Note tone="bad">{problem.text}</Note> : <Card><span className="loading-line" /><span className="loading-line" /></Card>}
        </Shell>
      </PortalProvider>
    </MeProvider>
  );
}

/** The menus that were published, as this person sees them. They are read again each minute: a new one begins at its time, and a service that stops is off. */
function useMyMenus(on: boolean) {
  const [mine, setMine] = useState<MyMenus>();
  useEffect(() => {
    if (!on) return;
    let stop = false;
    const show = (now: MyMenus) => setMine((was) => (JSON.stringify(was) === JSON.stringify(now) ? was : now));
    // Without an answer the menus stay as they are.
    const read = () => void core.GET('/my-menus').then(({ data }) => { if (!stop && data) show(data.items); else if (!stop) setMine((was) => was ?? []); }, () => { if (!stop) setMine((was) => was ?? []); });
    read();
    const every = setInterval(read, 60_000);
    addEventListener(newNotice, read);
    return () => { stop = true; clearInterval(every); removeEventListener(newNotice, read); };
  }, [on]);
  return mine;
}

/** How many requests wait for this person, and how many of the own ones are not finished. The core counts to 100 at most. */
function useWaiting(on: boolean) {
  const [count, setCount] = useState(none);
  useEffect(() => {
    if (!on) return setCount(none);
    let stop = false;
    const read = () => void core.GET('/requests/numbers').then(({ data }) => { if (!stop && data) setCount({ toCheck: data.to_check, mine: data.waiting + data.sent_back }); }, () => undefined);
    read();
    addEventListener(newNotice, read);
    return () => { stop = true; removeEventListener(newNotice, read); };
  }, [on]);
  return count;
}

/** Stays on top while the maker corrects a request that was sent back. */
function Correcting() {
  const now = useCorrecting();
  const here = usePathname().split('/')[1];
  if (!now) return null;
  return (
    <Note tone="wait">
      <span className="row">
        <span>You are correcting <Link href={`/${here}/to-check/${now.id}`}>request {now.number}</Link>{now.reason && <>: {now.reason}</>}</span>
        <Button onClick={() => correct(undefined)}>Stop correcting</Button>
      </span>
    </Note>
  );
}
