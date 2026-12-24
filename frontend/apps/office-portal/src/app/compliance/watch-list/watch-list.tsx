'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Chip, Figures, Note, PageHead, Tabs } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { useLoad } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { fullTime } from '@binas/staff-web/parts';
import { CheckName } from './check-name';
import { Hits } from './hits';
import { Lists } from './lists';
import { PublicOffice } from './public-office';
import { count, home, some } from './words';

export function WatchList({ tab }: { tab?: string }) {
  const { sees } = useRights();
  const [open, setOpen] = useState<string | undefined>(tab === 'lists' ? 'Lists' : undefined);
  const may = sees('watch.list.view');
  const lists = useLoad<Schemas['WatchLists']>(`watch lists ${may}`, async (signal) => (may ? core.GET('/watch-lists', { signal }) : {}));
  const tabs = [
    ...(sees('watch.hit.view') ? [{ name: 'To look at', content: <Hits /> }] : []),
    ...(may ? [{ name: 'Lists', content: <Lists from={lists} /> }] : []),
    ...(sees('clients.client.view') ? [{ name: 'People with a public office', content: <PublicOffice /> }] : []),
    ...(sees('watch.hit.view') ? [{ name: 'Check a name', content: <CheckName /> }] : []),
  ];
  return (
    <>
      <PageHead title="Watch list" />
      {lists.data && <Known lists={lists.data} />}
      <Tabs label="Watch list" open={Math.max(0, tabs.findIndex((t) => t.name === open))} onOpen={(at) => setOpen(tabs[at]?.name)} items={tabs} />
    </>
  );
}

function Known({ lists: { items, round, open } }: { lists: Schemas['WatchLists'] }) {
  const inUse = items.filter((l) => l.status === 'active');
  const last = inUse.map((l) => l.loaded_at ?? '').sort().at(-1);
  const empty = inUse.filter((l) => l.needed && !l.names);
  return (
    <>
      <Figures items={[
        { name: 'To look at', value: some(open) },
        { name: 'Names on the lists', value: count(inUse.reduce((sum, l) => sum + l.names, 0)), note: `${inUse.length} ${inUse.length === 1 ? 'list' : 'lists'} in use` },
        { name: 'Last change of a list', value: last ? fullTime(last) : 'Never' },
        { name: 'Clients compared', value: !round ? 'None yet' : round.ended_at ? 'All' : count(round.checked), note: !round ? 'All are compared when a list changes' : round.ended_at ? `${count(round.checked)} again on ${fullTime(round.ended_at)}` : 'Goes on in the background' },
      ]} />
      {empty.length > 0 && <Note tone="bad">No client becomes active, because these lists have no names yet: {empty.map((l, n) => <span key={l.id}>{n > 0 && ', '}<Link href={`${home}/lists/${l.id}`}>{l.name}</Link></span>)}. <Chip tone="bad">Load a file</Chip></Note>}
    </>
  );
}
