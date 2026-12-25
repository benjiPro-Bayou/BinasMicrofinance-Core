'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Fields, SelectField, Table, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { amount } from '@binas/staff-web/amounts';
import { homeOf, moves } from '@binas/staff-web/accounts/words';
import { core } from '@binas/staff-web/core';
import { useLoad, usePages } from '@binas/staff-web/data';
import { fullDay, NewestFirst } from '@binas/staff-web/parts';
import { useEnding } from './ending';

type Movement = Schemas['Movement'];
const side = (m: Movement, out: boolean) => (m.amount.startsWith('-') === out ? amount(m.amount.replace('-', '')) : '');

export function Movements({ id, done }: { id: string; done: () => void }) {
  const [f, setF] = useState({ from: '', until: '', kind: '' });
  const query = { from: f.from || undefined, until: f.until || undefined, kind: (f.kind || undefined) as Movement['kind'] | undefined, limit: 25 };
  const key = JSON.stringify([id, query]);
  const pages = usePages(key);
  const list = useLoad(`${key}${pages.cursor}`, (signal) => core.GET('/accounts/{id}/movements', { params: { path: { id }, query: { ...query, cursor: pages.cursor } }, signal }));
  const undo = useEnding('accounts.movement.undo', 'account-entries', (entry, reason) => (header) => core.POST('/account-entries/{id}/undoing', { params: { path: { id: entry }, header }, body: { reason } }), () => { list.again(); done(); });
  // Charges of a payment belong to its entry, so only its first line has the button.
  const first = (m: Movement) => !list.data?.items.some((o) => o.entry_id === m.entry_id && o.id < m.id && o.may_undo);
  const chosen = list.data?.items.filter((m) => m.entry_id === undo.item).at(-1);
  return (
    <>
      <Fields>
        <TextField label="From" type="date" value={f.from} onChange={(e) => setF({ ...f, from: e.target.value })} />
        <TextField label="To" type="date" value={f.until} onChange={(e) => setF({ ...f, until: e.target.value })} />
        <SelectField label="What" value={f.kind} onChange={(e) => setF({ ...f, kind: e.target.value })} options={[{ value: '', name: 'Everything' }, ...Object.entries(moves).map(([value, name]) => ({ value, name }))]} />
      </Fields>
      {undo.form('Take back a payment', <>{chosen && <>{chosen.text}, {amount(chosen.amount.replace('-', ''))}, {fullDay(chosen.date)}. </>}The opposite is booked, with its charges, and the interest is worked out again.</>)}
      <Table label="Movements" rows={list.data?.items} rowKey={(m) => m.id} problem={list.problem?.text} empty="Nothing moved in this time." columns={[
        { name: 'Date', cell: (m) => <>{fullDay(m.date)}{m.value_on !== m.date && <><br /><span className="soft">Counts from {fullDay(m.value_on)}</span></>}</> },
        { name: 'What', cell: (m) => <>{m.text}{m.other && <> <Link href={`${homeOf('savings')}/${m.other.id}`}>{m.other.number}</Link></>}{m.undone && <span className="soft"> (taken back)</span>}{m.note && <><br /><span className="soft">{m.note}</span></>}</> },
        { name: 'Paper', cell: (m) => <span className="num">{[m.receipt, m.reference].filter(Boolean).join(', ')}</span> },
        { name: 'In', right: true, cell: (m) => side(m, false) }, { name: 'Out', right: true, cell: (m) => side(m, true) }, { name: 'Balance', right: true, cell: (m) => m.balance && amount(m.balance) },
        { name: '', cell: (m) => (m.may_undo && first(m) ? undo.button({ id: m.entry_id }, `${m.text} ${m.amount}`, 'Take back') : null) },
      ]} />
      {list.data && <NewestFirst pages={pages} next={list.data.next} />}
    </>
  );
}
