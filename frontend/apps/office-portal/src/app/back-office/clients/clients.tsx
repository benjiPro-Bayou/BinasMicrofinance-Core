'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, ButtonLink, Card, Chip, FindField, PageHead, Pager, Pills, SearchBox, SelectField, Table, Tools, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { statuses, type Client } from '@binas/staff-web/clients/words';
import { core } from '@binas/staff-web/core';
import { findOffices, findStaff, useCalm, useLoad, usePages } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { fullTime } from '@binas/staff-web/parts';
import { ClientFigures } from '../../../shared/clients/figures';

const home = '/back-office/clients';
type Query = { status?: Schemas['ClientStatus']; due?: 'check' | 'paper' | 'data'; staff?: string; risk?: Schemas['RiskLevel']; public_office?: boolean };
const views: Record<string, [name: string, query: Query]> = {
  all: ['Active and pending', {}], pending: ['Pending', { status: 'pending' }], check: ['To check again', { due: 'check' }], paper: ['Papers that end', { due: 'paper' }], data: ['Data missing', { due: 'data' }],
  nobody: ['With nobody', { staff: 'nobody' }], risk: ['High risk', { risk: 'high' }], office: ['Public office', { public_office: true }],
  closed: ['Closed', { status: 'closed' }], rejected: ['Rejected', { status: 'rejected' }], withdrawn: ['Withdrawn', { status: 'withdrawn' }],
};

export function Clients({ view: first = 'all' }: { view?: string }) {
  const { makes, sees } = useRights();
  const [below, setBelow] = useState<Choice>();
  return (
    <>
      <PageHead title="Clients">
        {makes('clients.client.register') && <ButtonLink look="main" href={`${home}/new`}>New client</ButtonLink>}
        {sees('imports.file.view') && <ButtonLink href="/administration/all-organization/bulk-import">Import</ButtonLink>}
      </PageHead>
      <ClientFigures below={below?.id} />
      <Kept />
      <List first={views[first] ? first : 'all'} below={below} setBelow={setBelow} />
    </>
  );
}

/** Forms that this person began and has not sent yet. */
function Kept() {
  const list = useLoad('drafts', (signal) => core.GET('/drafts', { params: { query: { kind: 'client' } }, signal }));
  if (!list.data?.items.length) return null;
  return (
    <Card title="Forms to go on with">
      <ul className="file-list">{list.data.items.map((d) => (
        <li key={d.id}>
          <Link href={`${home}/new?draft=${d.id}`}>{d.title}</Link>
          <span className="soft">Kept {fullTime(d.saved_at)}</span>
          <Button aria-label={`Throw the form ${d.title} away`} onClick={() => void core.DELETE('/drafts/{id}', { params: { path: { id: d.id } } }).then(list.again)}>Throw away</Button>
        </li>
      ))}</ul>
    </Card>
  );
}

function List({ first, below, setBelow }: { first: string; below?: Choice; setBelow: (office?: Choice) => void }) {
  const [text, setText] = useState('');
  const [view, setView] = useState(first);
  const [staff, setStaff] = useState<Choice>();
  const [kind, setKind] = useState<'' | 'person' | 'company'>('');
  const search = useCalm(text);
  const query = { staff: staff?.id, ...views[view]![1], search, below: below?.id, kind: kind || undefined, limit: 25 };
  const key = JSON.stringify(query);
  const pages = usePages(key);
  const list = useLoad(`${key}${pages.cursor}`, (signal) => core.GET('/clients', { params: { query: { ...query, cursor: pages.cursor } }, signal }));
  return (
    <>
      <Pills label="Which clients" value={view} onChange={setView} options={Object.entries(views).map(([value, [name]]) => ({ value, name }))} />
      <Tools>
        <SearchBox label="Name, number, phone or paper" value={text} onChange={setText} />
        <FindField hideLabel label="Office" placeholder="All offices" value={below} onChange={setBelow} find={findOffices} />
        {view !== 'nobody' && <FindField hideLabel label="Looked after by" placeholder="All staff" value={staff} onChange={setStaff} find={findStaff} />}
        <SelectField hideLabel label="Kind" value={kind} onChange={(e) => setKind(e.target.value as '')} options={[{ value: '', name: 'Persons and companies' }, { value: 'person', name: 'Persons' }, { value: 'company', name: 'Companies' }]} />
      </Tools>
      <Table label="Clients" rows={list.data?.items} rowKey={(c) => c.id} problem={list.problem?.text} empty="No client fits this search." columns={[
        { name: 'Client', cell: (c) => <><Link href={`${home}/${c.id}`}>{c.name}</Link>{c.local_name && <span className="soft"> {c.local_name}</span>}</> },
        { name: 'Number', cell: (c) => <span className="num">{c.number}</span> },
        { name: 'Office', cell: (c) => c.office.name },
        { name: 'Looked after by', cell: (c) => c.staff?.name ?? <span className="soft">Nobody</span> },
        { name: 'Mobile', cell: (c) => <span className="num">{c.mobile}</span> },
        ...(list.data?.extra_columns ?? []).map((x) => ({ name: x.name, cell: (c: Client) => String(c.extra?.[x.key] ?? '') })),
        { name: 'Status', cell: (c) => <Chip tone={statuses[c.status][1]}>{statuses[c.status][0]}</Chip> },
      ]} />
      {list.data && <Pager from={pages.page * 25 + 1} shown={list.data.items.length} count={list.data.count > 1000 ? undefined : list.data.count} thing="clients"
        onPrevious={pages.previous} onNext={pages.next(list.data.next)} />}
    </>
  );
}
