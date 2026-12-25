'use client';

import { useState } from 'react';
import Link from 'next/link';
import { Note, PageHead, SearchBox, Tools } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { useCalm, useFresh, useLoad, usePages } from '@binas/staff-web/data';
import { NewestFirst } from '@binas/staff-web/parts';
import { useMyDrawer } from '../../../shared/cash/data';
import { WithDrawer } from '../../../shared/cash/drawer';
import { Payments } from '../../../shared/counter/payments';

export function Reversals() {
  const mine = useMyDrawer();
  return (
    <>
      <PageHead title="Reversals" />
      <WithDrawer from={mine}>{(turn) => <Today turn={turn} />}</WithDrawer>
    </>
  );
}

const page = (id: string) => `/teller/reversals/${id}`;
function Today({ turn }: { turn: Schemas['CashTurn'] }) {
  const [search, setSearch] = useState('');
  const text = useCalm(search.trim());
  const pages = usePages(text);
  const list = useLoad(`today ${text} ${pages.cursor}`, (signal) => core.GET('/counter/payments', { params: { query: { office: turn.office.id, from: turn.date, until: turn.date, text: text || undefined, cursor: pages.cursor, limit: 20 } }, signal }));
  useFresh(list.again);
  return (
    <>
      <Note>Only payments of today are taken back here. For an older one, ask the back office.</Note>
      <Tools><SearchBox label="Receipt, account or client" value={search} onChange={setSearch} /></Tools>
      <Payments label="Payments of today" from={list} page={page} office empty="No payments fit." right={{
        name: '', cell: (p) => (p.undone_by || p.undoes || p.cheque ? null : <Link className="button" aria-label={`Take back ${p.receipt}`} href={page(p.id)}>Take back</Link>),
      }} />
      <NewestFirst pages={pages} next={list.data?.next} />
    </>
  );
}
