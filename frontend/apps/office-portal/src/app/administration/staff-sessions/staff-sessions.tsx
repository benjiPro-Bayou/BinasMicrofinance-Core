'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, Chip, Confirm, FindField, Note, PageHead, Pager, SearchBox, Table, Tabs, Tools, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { findOffices, useCalm, useLoad, usePages, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Went, fullTime } from '@binas/staff-web/parts';
import { EmergencyAccess } from './emergency';

export function StaffSessions() {
  const { sees } = useRights();
  return (
    <>
      <PageHead title="Staff sessions" crumb="Security" />
      <Tabs label="Staff sessions" items={[
        ...(sees('access.session.view') ? [{ name: 'Signed in now', content: <Sessions /> }] : []),
        ...(sees('access.emergency.view') ? [{ name: 'Emergency access', content: <EmergencyAccess /> }] : []),
      ]} />
    </>
  );
}

function Sessions() {
  const { makes } = useRights();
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
      <div className="row"><Button onClick={list.again}>Read again</Button></div>
      <Tools>
        <SearchBox label="Name or username" value={text} onChange={setText} />
        <FindField hideLabel label="Office" placeholder="All offices" value={below} onChange={setBelow} find={findOffices} />
      </Tools>
      <Went saving={saving} />
      <Table label="Sessions" rows={list.data?.items} rowKey={(s) => s.id} problem={list.problem?.text} empty="Nobody fits this search." columns={[
        { name: 'User', cell: (s) => <Link href={`/administration/users/${s.user.id}`}>{s.user.name}</Link> },
        { name: 'Office', cell: (s) => s.office.name },
        { name: 'Device', cell: (s) => s.device },
        { name: 'Network address', cell: (s) => <span className="num">{s.origin}</span> },
        { name: 'Since', cell: (s) => fullTime(s.since) },
        { name: 'Last action', cell: (s) => fullTime(s.last_at) },
        { name: '', cell: (s) => s.own ? <Chip>This is you</Chip> : makes('access.session.end') && <Button aria-label={`Sign out ${s.user.name}`} onClick={() => setAsk(s)}>Sign out</Button> },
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
