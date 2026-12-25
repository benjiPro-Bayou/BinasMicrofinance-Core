'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Chip, FindField, Note, Pager, Pills, SearchBox, Table, Tools, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { findOffices, useCalm, useLoad, usePages } from '@binas/staff-web/data';
import { fullTime } from '@binas/staff-web/parts';
import { answers, differs, home } from './words';

type State = Schemas['WatchHitState'];
const views: { value: State; name: string }[] = [{ value: 'open', name: 'Not decided' }, { value: 'cleared', name: 'Somebody else' }, { value: 'confirmed', name: 'The same' }];

export function Hits() {
  const [text, setText] = useState('');
  const [state, setState] = useState<State>('open');
  const [below, setBelow] = useState<Choice>();
  const search = useCalm(text);
  const query = { state, search, below: below?.id, limit: 25 };
  const key = JSON.stringify(query);
  const pages = usePages(key);
  const list = useLoad(`${key}${pages.cursor}`, (signal) => core.GET('/watch-hits', { params: { query: { ...query, cursor: pages.cursor } }, signal }));
  return (
    <>
      <Tools>
        <Pills label="Which ones" value={state} onChange={setState} options={views} />
        <SearchBox label="Name" value={text} onChange={setText} />
        <FindField hideLabel label="Office" placeholder="All offices" value={below} onChange={setBelow} find={findOffices} />
      </Tools>
      <Table label="Names like those on a list" rows={list.data?.items} rowKey={(h) => h.id} problem={list.problem?.text} empty={state === 'open' ? 'Nothing waits. Every client was compared.' : 'Nobody was decided like this.'} columns={[
        { name: 'Name', cell: (h) => <><Link href={`${home}/${h.id}`}>{h.name}</Link>{h.owner && <span className="soft"> owner of {h.client}</span>}</> },
        { name: 'On the list', cell: (h) => h.alike.name.names[0] },
        { name: 'List', cell: (h) => h.alike.list.name },
        { name: 'Alike', right: true, cell: (h) => `${h.alike.percent}%` },
        { name: 'What differs', cell: (h) => h.alike.differs.map((d) => differs[d]).join(', ') || 'Nothing' },
        { name: 'Office', cell: (h) => h.office?.name },
        { name: 'Found', cell: (h) => fullTime(h.found_at) },
        { name: 'Status', cell: (h) => (h.waits ? <Chip tone="info">Waits for the second person</Chip> : <Chip tone={answers[h.state][1]}>{answers[h.state][0]}</Chip>) },
      ]} />
      {list.data && <Pager from={pages.page * 25 + 1} shown={list.data.items.length} count={list.data.count > 1000 ? undefined : list.data.count} thing="names" onPrevious={pages.previous} onNext={pages.next(list.data.next)} />}
      <Note>Every new client, every changed name and each real owner of a company is compared at once, and everybody again when a list changes. People at the branches only see that the compliance office looks at the client. They must not tell the client why.</Note>
    </>
  );
}
