'use client';

import { useState } from 'react';
import { Chip, Fields, PageHead, Pills, Table, Tabs, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount, isNothing, money } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { useLoad, usePages } from '@binas/staff-web/data';
import { fullDay, fullTime, Loaded, NewestFirst } from '@binas/staff-web/parts';
import { useOffice } from '../../../shared/cash/data';
import { OfficeTools } from '../../../shared/cash/lists';
import { CurrencyField, firstOf } from '../../../shared/cash/notes';
import { useVault } from '../../../shared/cash/vault-now';

export function CashBook() {
  const { office, choose } = useOffice();
  const vault = useVault(office?.id);
  return (
    <>
      <PageHead title="Cash book" crumb={office?.name} />
      <OfficeTools office={office} choose={choose} />
      <Loaded from={vault}>{(v) => <Books key={v.office.id} vault={v} />}</Loaded>
    </>
  );
}

function Books({ vault: { office, date, currencies, cash } }: { vault: Schemas['CashVault'] }) {
  const [from, setFrom] = useState(date);
  const [until, setUntil] = useState(date);
  const [currency, setCurrency] = useState(firstOf(currencies, cash));
  return (
    <>
      <Fields>
        <TextField label="From" type="date" value={from} onChange={(e) => e.target.value && setFrom(e.target.value)} />
        <TextField label="To" type="date" value={until} onChange={(e) => e.target.value && setUntil(e.target.value)} />
        <CurrencyField currencies={currencies} value={currency} onChange={setCurrency} />
      </Fields>
      <Tabs label="Cash book" items={[
        { name: 'Day by day', content: <Days office={office.id} from={from} until={until} currency={currency} /> },
        { name: 'Counts', content: <CountList office={office.id} from={from} until={until} /> },
      ]} />
    </>
  );
}

type Of = { office: string; from: string; until: string };

function Days({ office, currency, ...query }: Of & { currency: string }) {
  const book = useLoad(`${office} ${currency} ${query.from} ${query.until}`, (signal) => core.GET('/offices/{id}/cash-book', { params: { path: { id: office }, query: { currency, ...query } }, signal }));
  return (
    <>
      <Table label="Cash book" rows={book.data?.items} rowKey={(r) => `${r.date} ${r.place} ${r.cashier} ${r.start} ${r.end}`} problem={book.problem?.text} empty="No cash moved on these days." columns={[
        { name: 'Place', cell: (r) => <>{r.place}{r.cashier && `, ${r.cashier}`}</> },
        { name: 'Day', cell: (r) => fullDay(r.date) },
        { name: 'At the start', right: true, cell: (r) => amount(r.start) },
        { name: 'In', right: true, cell: (r) => amount(r.in) },
        { name: 'Out', right: true, cell: (r) => amount(r.out) },
        { name: 'Difference', right: true, cell: (r) => isNothing(r.difference) ? amount(r.difference) : <Chip tone="bad">{amount(r.difference)}</Chip> },
        { name: 'Counted', right: true, cell: (r) => r.counted ? amount(r.counted) : 'Not yet' },
        { name: 'Back to the vault', right: true, cell: (r) => r.cashier ? amount(r.returned) : '' },
        { name: 'At the end', right: true, cell: (r) => amount(r.end) },
      ]} />
      <p className="soft">Start and in, less out, is what should be there. The difference shows what the count found.</p>
    </>
  );
}

function CountList({ office, ...query }: Of) {
  const [which, setWhich] = useState<'all' | 'wrong'>('all');
  const key = `${office} ${query.from} ${query.until} ${which}`;
  const pages = usePages(key);
  const list = useLoad(`${key} ${pages.cursor}`, (signal) => core.GET('/offices/{id}/cash-counts', { params: { path: { id: office }, query: { ...query, only_wrong: which === 'wrong' || undefined, cursor: pages.cursor, limit: 20 } }, signal }));
  return (
    <>
      <Pills label="Which counts" value={which} onChange={setWhich} options={[{ value: 'all', name: 'All' }, { value: 'wrong', name: 'With a difference' }]} />
      <Table label="Counts" rows={list.data?.items} rowKey={(c) => c.id} problem={list.problem?.text} empty="Nothing was counted." columns={[
        { name: 'Place', cell: (c) => c.place },
        { name: 'Time', cell: (c) => fullTime(c.at) },
        { name: 'Should be there', right: true, cell: (c) => money({ currency: c.currency, amount: c.expected }) },
        { name: 'Counted', right: true, cell: (c) => amount(c.counted) },
        { name: 'Difference', right: true, cell: (c) => isNothing(c.difference) ? amount(c.difference) : <Chip tone="bad">{amount(c.difference)}</Chip> },
        { name: 'Notes', cell: (c) => Object.entries(c.notes).sort(([a], [b]) => Number(b) - Number(a)).map(([note, n]) => `${n} x ${amount(note)}`).join(', ') },
        { name: 'By', cell: (c) => <>{c.by}{!c.booked && <small>, only counted</small>}{c.reason && <small>, {c.reason}</small>}</> },
      ]} />
      <NewestFirst pages={pages} next={list.data?.next} />
    </>
  );
}
