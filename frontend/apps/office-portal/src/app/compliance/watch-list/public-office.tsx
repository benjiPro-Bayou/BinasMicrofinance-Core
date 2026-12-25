'use client';

import Link from 'next/link';
import { Chip, Note, Pager, Table } from '@binas/ui-web';
import { risks, statuses } from '@binas/staff-web/clients/words';
import { core } from '@binas/staff-web/core';
import { useLoad, usePages } from '@binas/staff-web/data';
import { fullDay } from '@binas/staff-web/parts';

export function PublicOffice() {
  const pages = usePages('public office');
  const list = useLoad(`public office ${pages.cursor}`, (signal) => core.GET('/clients', { params: { query: { public_office: true, cursor: pages.cursor, limit: 25 } }, signal }));
  return (
    <>
      <Table label="People with a public office" rows={list.data?.items} rowKey={(c) => c.id} problem={list.problem?.text} empty="No client has a high public office." columns={[
        { name: 'Client', cell: (c) => <Link href={`/back-office/clients/${c.id}`}>{c.name}</Link> },
        { name: 'Number', cell: (c) => <span className="num">{c.number}</span> },
        { name: 'Office', cell: (c) => c.office.name },
        { name: 'Risk', cell: (c) => c.risk && <Chip tone={risks[c.risk][1]}>{risks[c.risk][0]}</Chip> },
        { name: 'Check again', cell: (c) => c.check_on && fullDay(c.check_on) },
        { name: 'Status', cell: (c) => <Chip tone={statuses[c.status][1]}>{statuses[c.status][0]}</Chip> },
      ]} />
      {list.data && <Pager from={pages.page * 25 + 1} shown={list.data.items.length} count={list.data.count > 1000 ? undefined : list.data.count} thing="clients" onPrevious={pages.previous} onNext={pages.next(list.data.next)} />}
      <Note>These are clients who are on a list of public offices, when you said that it is the same person. What a client says about an office stands on the page of the client.</Note>
    </>
  );
}
