'use client';

import { useState } from 'react';
import { Fields, SearchBox, SelectField, TextField, Tools } from '@binas/ui-web';
import { core } from '@binas/staff-web/core';
import { useCalm, useFresh, useLoad, usePages } from '@binas/staff-web/data';
import { NewestFirst } from '@binas/staff-web/parts';
import { kinds, type Payment } from './data';
import { Payments } from './payments';

/** The payments of these days, of one office or only my own ones. */
export function PaymentList({ label, day, office, page }: { label: string; day: string; office?: string; page: (id: string) => string }) {
  const [f, setF] = useState({ from: day, until: day, kind: '' as Payment['kind'] | '', text: '' });
  const text = useCalm(f.text.trim());
  const key = `payments ${office} ${f.from} ${f.until} ${f.kind} ${text}`;
  const pages = usePages(key);
  const list = useLoad(`${key} ${pages.cursor}`, (signal) => core.GET('/counter/payments', { params: { query: {
    office, mine: office ? undefined : true, from: f.from || undefined, until: f.until || undefined, kind: f.kind || undefined, text: text || undefined, cursor: pages.cursor, limit: 25,
  } }, signal }));
  useFresh(list.again);
  return (
    <>
      <Tools><SearchBox label="Receipt, account or client" value={f.text} onChange={(t) => setF({ ...f, text: t })} /></Tools>
      <Fields>
        <TextField label="From" type="date" value={f.from} onChange={(e) => setF({ ...f, from: e.target.value })} />
        <TextField label="To" type="date" value={f.until} onChange={(e) => setF({ ...f, until: e.target.value })} />
        <SelectField label="What" value={f.kind} onChange={(e) => setF({ ...f, kind: e.target.value as typeof f.kind })} options={[{ value: '', name: 'All payments' }, ...Object.entries(kinds).map(([value, name]) => ({ value, name }))]} />
      </Fields>
      <Payments label={label} from={list} page={page} office={!!office} empty="No payments fit." />
      <NewestFirst pages={pages} next={list.data?.next} />
    </>
  );
}
