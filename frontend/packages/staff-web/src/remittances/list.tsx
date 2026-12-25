'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Chip, Pills, Table } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { money } from '../amounts';
import { core } from '../core';
import { useFresh, useLoad, usePages } from '../data';
import { fullDay, NewestFirst } from '../parts';
import { progress } from './words';

type Which = Schemas['RemittanceState'] | 'all' | 'held';
const names: Record<Which, string> = { ready: 'Waits for the receiver', held: 'Held', paid: 'Paid', returned: 'Given back', all: 'All' };

/** What the offices within reach sent and paid. */
export function RemittanceList({ page, office, first = 'all', which = ['ready', 'paid', 'returned', 'all'] }: { page: (id: string) => string; office?: string; first?: Which; which?: Which[] }) {
  const [state, setState] = useState(first);
  const key = `remittances ${office} ${state}`;
  const pages = usePages(key);
  const list = useLoad(`${key} ${pages.cursor}`, (signal) => core.GET('/remittances', { params: { query: {
    office, state: state === 'all' || state === 'held' ? undefined : state, held: state === 'held' || undefined, cursor: pages.cursor, limit: 20,
  } }, signal }));
  useFresh(list.again);
  return (
    <>
      <Pills label="Which ones" value={state} onChange={setState} options={which.map((value) => ({ value, name: names[value] }))} />
      <Table label="Remittances" rows={list.data?.items} rowKey={(r) => r.id} problem={list.problem?.text} empty="None here." columns={[
        { name: 'Receipt', cell: (r) => <Link className="num" href={page(r.id)}>{r.receipt}</Link> },
        { name: 'Sent', cell: (r) => <span className="whole">{fullDay(r.day)}</span> },
        { name: 'From', cell: (r) => <>{r.sender.name}<small>, {r.office.name}</small></> },
        { name: 'To', cell: (r) => <>{r.receiver}{r.end && r.state === 'paid' && <small>, {r.end.office.name}</small>}</> },
        { name: 'Amount', right: true, cell: (r) => money(r) },
        { name: 'Status', cell: (r) => { const [name, tone] = progress(r); return <><Chip tone={tone}>{name}</Chip>{r.waits && <small> Request {r.waits.number} waits</small>}</>; } },
      ]} />
      <NewestFirst pages={pages} next={list.data?.next} />
    </>
  );
}
