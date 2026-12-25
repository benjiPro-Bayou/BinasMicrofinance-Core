'use client';

import { useState } from 'react';
import Link from 'next/link';
import { Chip, PageHead, Pills, SearchBox, Table, Tools } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { money } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { useCalm, useFresh, useLoad, usePages } from '@binas/staff-web/data';
import { fullDay, NewestFirst } from '@binas/staff-web/parts';
import { chequeStates } from '../../../shared/counter/data';

export function Cheques() {
  const [state, setState] = useState<Schemas['ChequeState'] | 'all'>('waiting');
  const [search, setSearch] = useState('');
  const text = useCalm(search.trim());
  const key = `cheques ${state} ${text}`;
  const pages = usePages(key);
  const list = useLoad(`${key} ${pages.cursor}`, (signal) => core.GET('/cheques', { params: { query: { state: state === 'all' ? undefined : state, text: text || undefined, cursor: pages.cursor, limit: 20 } }, signal }));
  useFresh(list.again);
  return (
    <>
      <PageHead title="Returned cheques" />
      <Tools><SearchBox label="Cheque, receipt, account or client" value={search} onChange={setSearch} /></Tools>
      <Pills label="Which cheques" value={state} onChange={setState} options={[...Object.entries(chequeStates).map(([value, [name]]) => ({ value: value as typeof state, name })), { value: 'all' as const, name: 'All' }]} />
      <Table label="Cheques" rows={list.data?.items} rowKey={(c) => c.id} problem={list.problem?.text} empty="No cheques here." columns={[
        { name: 'Cheque', cell: (c) => <Link className="num" href={`/teller/returned-cheques/${c.id}`}>{c.number}</Link> },
        { name: 'Bank', cell: (c) => c.bank },
        { name: 'Paid in', cell: (c) => fullDay(c.day) },
        { name: 'Client', cell: (c) => <>{c.account.name}<small>, {c.account.number}</small></> },
        { name: 'Amount', right: true, cell: (c) => money(c) },
        { name: 'Status', cell: (c) => <><Chip tone={chequeStates[c.state][1]}>{chequeStates[c.state][0]}</Chip>{c.waits && <small> Request {c.waits.number} waits</small>}{c.reason && <small> {c.reason}</small>}</> },
      ]} />
      <NewestFirst pages={pages} next={list.data?.next} />
      <p className="soft">The money of a cheque waits until the bank has paid it. Say here what the bank answered.</p>
    </>
  );
}
