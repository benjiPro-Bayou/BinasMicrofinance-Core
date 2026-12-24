'use client';

import { usePathname } from 'next/navigation';
import { useEffect, useState, type ReactNode } from 'react';
import { Card, Note, Shell } from '@binas/ui-web';
import { type Schemas } from '@binas/api-client';
import { core } from '../core';
import type { Environment } from '../environment';
import { shownMenus } from '../menus';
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
      <Shell portal="Office portal" brand={{ name: 'Binas Core' }} workspaces={shownMenus(environment === 'live', me?.rights)}
        person={me && { name: me.name, role: me.roles[0] ? (me.roles.length > 1 ? `${me.roles[0]} and ${me.roles.length - 1} more` : me.roles[0]) : me.office.name }} unread={me?.unread}
        businessDate={system?.business_date} copy={copies[environment]}>
        {/* Nothing is read before it is clear who asks. */}
        {me ? children : problem ? <Note tone="bad">{problem.text}</Note> : <Card><span className="loading-line" /><span className="loading-line" /></Card>}
      </Shell>
    </MeProvider>
  );
}
