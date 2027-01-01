'use client';

import Link from 'next/link';
import { useState } from 'react';
import { ButtonLink, Fields, FindField, PageHead, SelectField, Table, TextField, Tools, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { money } from '@binas/staff-web/amounts';
import { findOffices, useCalm, useLoad, usePages } from '@binas/staff-web/data';
import { AccountField, accountName, entryKinds, useChart } from '@binas/staff-web/ledger';
import { useRights } from '@binas/staff-web/me';
import { fullDay, NewestFirst } from '@binas/staff-web/parts';

type Kind = Schemas['LedgerEntryKind'];

export function Entries() {
  const { makes } = useRights();
  const chart = useChart();
  const [number, setNumber] = useState('');
  const [below, setBelow] = useState<Choice>();
  const [account, setAccount] = useState<string>();
  const [kind, setKind] = useState<Kind | ''>('');
  const [from, setFrom] = useState('');
  const [until, setUntil] = useState('');
  const digits = useCalm(number).replace(/\D/g, '').slice(0, 15);
  const query = { number: digits ? Number(digits) : undefined, below: below?.id, account, kind: kind || undefined, from: from || undefined, until: until || undefined, limit: 20 };
  const key = JSON.stringify(query);
  const pages = usePages(key);
  const list = useLoad(`${key}${pages.cursor}`, (signal) => core.GET('/ledger/entries', { params: { query: { ...query, cursor: pages.cursor } }, signal }));
  return (
    <>
      <PageHead title="Journal entries" crumb="Journal">{makes('ledger.entry.book') && <ButtonLink look="main" href="/accounting/new-entry">New entry</ButtonLink>}</PageHead>
      <Tools>
        <label><span className="vh">Entry number</span><input type="search" inputMode="numeric" className="input" placeholder="Entry number" value={number} onChange={(e) => setNumber(e.target.value)} /></label>
        <FindField hideLabel label="Office" placeholder="All offices" value={below} onChange={setBelow} find={findOffices} />
        <AccountField hideLabel label="Account" placeholder="All accounts" accounts={chart.data?.items ?? []} value={account} onChange={setAccount} />
      </Tools>
      <Fields>
        <SelectField label="Kind" value={kind} onChange={(e) => setKind(e.target.value as Kind)} options={[{ value: '', name: 'All entries' }, ...(Object.keys(entryKinds) as Kind[]).map((k) => ({ value: k, name: entryKinds[k][0] }))]} />
        <TextField label="From" type="date" value={from} onChange={(e) => setFrom(e.target.value)} />
        <TextField label="To" type="date" value={until} onChange={(e) => setUntil(e.target.value)} />
      </Fields>
      <Table label="Journal entries" rows={list.data?.items.flatMap((e) => e.lines.map((l) => ({ e, l })))} rowKey={({ e, l }) => `${e.id} ${l.number}`} problem={list.problem?.text}
        empty="No entry fits. Entries come from the work of the system, and from what is booked by hand." columns={[
          { name: 'Entry', cell: ({ e, l }) => <Link href={`/accounting/entries/${e.id}`}>{e.number}-{l.number}</Link> },
          { name: 'Date', cell: ({ e }) => fullDay(e.date) },
          { name: 'Office', cell: ({ l }) => l.office.name },
          { name: 'Account', cell: ({ l }) => accountName(l.account) },
          { name: 'Debit', right: true, cell: ({ l }) => l.side === 'debit' && money(l) },
          { name: 'Credit', right: true, cell: ({ l }) => l.side === 'credit' && money(l) },
          { name: 'Kind', cell: ({ e }) => e.reversed_by ? 'Reversed' : entryKinds[e.kind][0] },
          { name: 'By', cell: ({ e }) => e.by },
        ]} />
      {list.data && <NewestFirst pages={pages} next={list.data.next} />}
    </>
  );
}
