'use client';

import { useEffect, useState, type ReactNode } from 'react';
import { Shell } from '@binas/ui-web';
import { type Schemas } from '@binas/api-client';
import { core } from '../core';
import type { Environment } from '../environment';
import { shownMenus } from '../menus';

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
  return (
    <Shell portal="Office portal" brand={{ name: 'Binas Core' }} workspaces={shownMenus(environment === 'live')}
      businessDate={system?.business_date} copy={copies[environment]}>
      {children}
    </Shell>
  );
}
