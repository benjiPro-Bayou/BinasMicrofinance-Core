'use client';

import { usePathname } from 'next/navigation';
import Link from 'next/link';
import { useEffect, useMemo, useState, type ReactNode } from 'react';
import { Button, Card, Note, Shell } from '@binas/ui-web';
import { type Schemas } from '@binas/api-client';
import { core, newNotice } from '../core';
import type { Environment } from '../environment';
import { shownMenus } from '../menus';
import { correct, useCorrecting } from '../shared/correcting';
import { useLook } from '../shared/look';
import { MeProvider, useSignedIn } from '../shared/me';

const copies: Record<Environment, string | undefined> = {
  dev: 'Copy for building. Samples only.',
  test: 'Test copy. Samples only.',
  training: 'Training copy. Samples only.',
  live: undefined,
};

export function Frame({ environment, children }: { environment: Environment; children: ReactNode }) {
  const [system, setSystem] = useState<Schemas['System']>();
  useEffect(() => {
    let stop = false;
    // Read again now and then: the business date moves at the day end.
    const read = () => void core.GET('/system').then(({ data }) => { if (!stop && data) setSystem(data); }, () => undefined);
    read();
    const every = setInterval(read, 5 * 60_000);
    return () => { stop = true; clearInterval(every); };
  }, []);
  const outside = usePathname().startsWith('/sign-in');
  const { me, problem, again } = useSignedIn(!outside);
  const look = useLook();
  const toCheck = useToCheck(me !== undefined);
  const menus = useMemo(() => shownMenus(environment === 'live', me?.rights).map((w) => ({
    ...w, color: look.color ?? w.color,
    sections: w.sections.map((s) => ({ ...s, pages: s.pages.map((p) => p.path.endsWith('/to-check') ? { ...p, badge: toCheck } : p) })),
  })), [environment, me?.rights, look.color, toCheck]);
  if (outside) {
    return (
      <>
        {copies[environment] && <div className="copy-mark">{copies[environment]}</div>}
        {children}
      </>
    );
  }
  return (
    <MeProvider value={{ me, again }}>
      <Shell portal="Office portal" brand={look} workspaces={menus}
        person={me && { name: me.name, role: me.roles[0] ? (me.roles.length > 1 ? `${me.roles[0]} and ${me.roles.length - 1} more` : me.roles[0]) : me.office.name }} unread={me?.unread}
        businessDate={system?.business_date} copy={copies[environment]}>
        {/* Nothing is read before it is clear who asks. */}
        {me && <Correcting />}
        {me ? children : problem ? <Note tone="bad">{problem.text}</Note> : <Card><span className="loading-line" /><span className="loading-line" /></Card>}
      </Shell>
    </MeProvider>
  );
}

/** How many requests wait for this person. The core counts to 100 at most. */
function useToCheck(on: boolean) {
  const [count, setCount] = useState(0);
  useEffect(() => {
    if (!on) return setCount(0);
    let stop = false;
    const read = () => void core.GET('/requests/numbers').then(({ data }) => { if (!stop && data) setCount(data.to_check); }, () => undefined);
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
