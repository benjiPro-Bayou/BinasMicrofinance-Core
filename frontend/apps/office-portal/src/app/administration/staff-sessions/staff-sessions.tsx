'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, Chip, Confirm, FindField, Note, PageHead, Pager, SearchBox, Table, Tools, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '../../../core';
import { findOffices, useCalm, useLoad, usePages, useSaving } from '../../../shared/data';
import { fullTime } from '../../../shared/parts';

export function StaffSessions() {
  const [text, setText] = useState('');
  const [below, setBelow] = useState<Choice>();
  const [ask, setAsk] = useState<Schemas['Session']>();
  const saving = useSaving();
  const search = useCalm(text);
  const query = { search, below: below?.id, limit: 25 };
  const key = JSON.stringify(query);
  const pages = usePages(key);
  const list = useLoad(`${key}${pages.cursor}`, (signal) => core.GET('/sessions', { params: { query: { ...query, cursor: pages.cursor } }, signal }));
  return (
    <>
      <PageHead title="Staff sessions"><Button onClick={list.again}>Read again</Button></PageHead>
      <Tools>
        <SearchBox label="Name or username" value={text} onChange={setText} />
        <FindField hideLabel label="Office" placeholder="All offices" value={below} onChange={setBelow} find={findOffices} />
      </Tools>
      {saving.problem && <Note tone="bad">{saving.problem.text}</Note>}
      <Table label="Sessions" rows={list.data?.items} rowKey={(s) => s.id} problem={list.problem?.text} empty="Nobody fits this search." columns={[
        { name: 'User', cell: (s) => <Link href={`/administration/users/${s.user.id}`}>{s.user.name}</Link> },
        { name: 'Office', cell: (s) => s.office.name },
        { name: 'Device', cell: (s) => s.device },
        { name: 'Network address', cell: (s) => <span className="num">{s.origin}</span> },
        { name: 'Since', cell: (s) => fullTime(s.since) },
        { name: 'Last action', cell: (s) => fullTime(s.last_at) },
        { name: '', cell: (s) => s.own ? <Chip>This is you</Chip> : <Button aria-label={`Sign out ${s.user.name}`} onClick={() => setAsk(s)}>Sign out</Button> },
      ]} />
      {list.data && <Pager from={pages.page * 25 + 1} shown={list.data.items.length} count={list.data.count > 1000 ? undefined : list.data.count} thing="sessions"
        onPrevious={pages.previous} onNext={pages.next(list.data.next)} />}
      <Confirm open={ask !== undefined} title="End this session?" action="Sign out" danger busy={saving.busy} onClose={() => setAsk(undefined)} onConfirm={() => {
        if (!ask) return;
        void saving.save({ id: ask.id }, (header) => core.POST('/sessions/{id}/end', { params: { path: { id: ask.id }, header } })).then(() => { setAsk(undefined); list.again(); });
      }}>
        <p>{ask?.user.name} is signed out at once. What is typed but not saved is lost.</p>
      </Confirm>
    </>
  );
}
