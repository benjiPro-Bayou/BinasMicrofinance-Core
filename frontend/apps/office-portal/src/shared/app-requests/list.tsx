'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Chip, PageHead, SearchBox, SelectField, Table, Tools } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { useCalm, useFresh, useLoad, usePages } from '@binas/staff-web/data';
import { fullDay, fullTime, NewestFirst } from '@binas/staff-web/parts';
import { home, stateOf, whats } from './words';

type Which = 'open' | 'working' | 'over';
const lists: Record<Which, string> = { open: 'Waiting for us', working: 'Application made', over: 'Finished' };
const options = <T extends string>(of: Record<T, string>) => (Object.entries(of) as [T, string][]).map(([value, name]) => ({ value, name }));

/** What clients asked for in the app, from the branches that this person works for. */
export function AppRequests() {
  const [text, setText] = useState('');
  const [which, setWhich] = useState<Which>('open');
  const [what, setWhat] = useState<Schemas['ClientRequestWhat'] | ''>('');
  const query = { list: which, search: useCalm(text) || undefined, what: what || undefined, limit: 25 };
  const key = JSON.stringify(query);
  const pages = usePages(key);
  const list = useLoad(`${key}${pages.cursor}`, (signal) => core.GET('/client-requests', { params: { query: { ...query, cursor: pages.cursor } }, signal }));
  useFresh(list.again);
  return (
    <>
      <PageHead title="Requests from the app" crumb="Clients" />
      <Tools>
        <SearchBox label="Number or client" value={text} onChange={setText} />
        <SelectField hideLabel label="Which" value={which} onChange={(e) => setWhich(e.target.value as Which)} options={options(lists)} />
        <SelectField hideLabel label="What" value={what} onChange={(e) => setWhat(e.target.value as typeof what)} options={[{ value: '', name: 'Anything' }, ...options(whats)]} />
      </Tools>
      <Table label="Requests from the app" rows={list.data?.items} rowKey={(r) => r.id} problem={list.problem?.text} empty="No request fits this search." columns={[
        { name: 'Number', cell: (r) => <Link href={`${home}/${r.id}`} className="num">{r.number}</Link> },
        { name: 'Client', cell: (r) => r.client.name },
        { name: 'Asks for', cell: (r) => whats[r.what] },
        { name: 'Product', cell: (r) => r.product?.name },
        { name: 'Office', cell: (r) => r.office.name },
        which === 'over' ? { name: 'Answered on', cell: (r) => r.answered_on && fullDay(r.answered_on) } : { name: 'Asked', cell: (r) => fullTime(r.asked_at) },
        { name: 'State', cell: (r) => { const [name, tone] = stateOf(r); return <Chip tone={tone}>{name}</Chip>; } },
      ]} />
      {list.data && <NewestFirst pages={pages} next={list.data.next} order={which === 'open' ? 'The oldest first' : undefined} />}
    </>
  );
}
