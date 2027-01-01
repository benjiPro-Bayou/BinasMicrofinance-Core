'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, ButtonLink, Chip, FindField, Note, PageHead, Pager, SearchBox, SelectField, Table, Tabs, TextField, Tools, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { placeOfClient } from '@binas/staff-web/clients/find';
import { dayName, statuses } from '@binas/staff-web/clients/words';
import { core } from '@binas/staff-web/core';
import { findOffices, findStaff, useCalm, useLoad, usePages } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Loaded } from '@binas/staff-web/parts';

type Kind = Schemas['GroupKind'];
export const plural: Record<Kind, string> = { group: 'Groups', center: 'Centers' };
type Status = Schemas['ClientStatus'];

export function Groups({ kind }: { kind: Kind }) {
  const { makes } = useRights();
  return (
    <>
      <PageHead title={plural[kind]}>{makes('groups.group.save') && <ButtonLink look="main" href={`/back-office/${plural[kind].toLowerCase()}/new`}>New {kind}</ButtonLink>}</PageHead>
      <Tabs label={plural[kind]} items={[{ name: `All ${plural[kind].toLowerCase()}`, content: <List kind={kind} /> }, { name: 'Meetings of a day', content: <Meetings /> }]} />
    </>
  );
}

function List({ kind }: { kind: Kind }) {
  const [text, setText] = useState('');
  const [below, setBelow] = useState<Choice>();
  const [staff, setStaff] = useState<Choice>();
  const [status, setStatus] = useState<Status>('active');
  const search = useCalm(text);
  const query = { kind, search, below: below?.id, staff: staff?.id, status, limit: 25 };
  const key = JSON.stringify(query);
  const pages = usePages(key);
  const list = useLoad(`${key}${pages.cursor}`, (signal) => core.GET('/groups', { params: { query: { ...query, cursor: pages.cursor } }, signal }));
  const group = kind === 'group';
  return (
    <>
      <Tools>
        <SearchBox label="Name or number" value={text} onChange={setText} />
        <FindField hideLabel label="Office" placeholder="All offices" value={below} onChange={setBelow} find={findOffices} />
        <FindField hideLabel label="Looked after by" placeholder="All staff" value={staff} onChange={setStaff} find={findStaff} />
        <SelectField hideLabel label="Status" value={status} onChange={(e) => setStatus(e.target.value as Status)} options={[{ value: 'active', name: 'Active' }, { value: 'closed', name: 'Closed' }]} />
      </Tools>
      <Table label={plural[kind]} rows={list.data?.items} rowKey={(g) => g.id} problem={list.problem?.text} empty={`No ${kind} fits this search.`} columns={[
        { name: group ? 'Group' : 'Center', cell: (g) => <Link href={placeOfClient(g)}>{g.name}</Link> },
        { name: 'Number', cell: (g) => <span className="num">{g.number}</span> },
        { name: 'Office', cell: (g) => g.office.name },
        ...(group ? [{ name: 'Center', cell: (g: Schemas['Group']) => g.center?.name }] : [{ name: 'Groups', right: true, cell: (g: Schemas['Group']) => g.groups }]),
        { name: 'Members', right: true, cell: (g) => g.members },
        { name: 'Looked after by', cell: (g) => g.staff?.name ?? <span className="soft">Nobody</span> },
        { name: 'Next meeting', cell: (g) => (g.next_meeting ? `${dayName(g.next_meeting)}, ${g.time}` : 'Not set') },
        { name: 'Status', cell: (g) => <Chip tone={statuses[g.status][1]}>{statuses[g.status][0]}</Chip> },
      ]} />
      {list.data && <Pager from={pages.page * 25 + 1} shown={list.data.items.length} count={list.data.count > 1000 ? undefined : list.data.count} thing={plural[kind].toLowerCase()} onPrevious={pages.previous} onNext={pages.next(list.data.next)} />}
    </>
  );
}

/** Where somebody has to go on a day. */
function Meetings() {
  const [day, setDay] = useState('');
  const [below, setBelow] = useState<Choice>();
  const [staff, setStaff] = useState<Choice>();
  const query = { day: day || undefined, below: below?.id, staff: staff?.id };
  const list = useLoad(`meetings ${JSON.stringify(query)}`, (signal) => core.GET('/meetings', { params: { query }, signal }));
  const shown = list.data?.day;
  const next = (by: number) => { const at = new Date(`${shown}T12:00:00Z`); at.setUTCDate(at.getUTCDate() + by); setDay(at.toISOString().slice(0, 10)); };
  return (
    <>
      <Tools>
        <TextField label="Day" type="date" value={day || shown || ''} onChange={(e) => setDay(e.target.value)} />
        <FindField label="Office" placeholder="All offices" value={below} onChange={setBelow} find={findOffices} />
        <FindField label="Looked after by" placeholder="All staff" value={staff} onChange={setStaff} find={findStaff} />
      </Tools>
      <Loaded from={list}>{({ items, more, day: of }) => (
        <>
          <div className="row"><Button onClick={() => next(-1)}>Day before</Button><strong>{dayName(of)}</strong><Button onClick={() => next(1)}>Next day</Button></div>
          {more && <Note tone="wait">There are more meetings than one page shows. Choose an office or a member of staff.</Note>}
          <Table label={`Meetings on ${dayName(of)}`} rows={items} rowKey={(m) => m.group.id} empty="Nobody meets on this day." columns={[
            { name: 'Group', cell: (m) => <Link href={`${placeOfClient(m.group)}?day=${of}`}>{m.group.name}</Link> },
            { name: 'Time', cell: (m) => <span className="num">{m.time}</span> },
            { name: 'Place', cell: (m) => m.place },
            { name: 'Center', cell: (m) => m.group.center?.name },
            { name: 'Office', cell: (m) => m.group.office.name },
            { name: 'Looked after by', cell: (m) => m.group.staff?.name ?? 'Nobody' },
            { name: 'Members', right: true, cell: (m) => m.group.members },
            { name: 'Who came', cell: (m) => (m.has_list ? <Chip tone="good">Written down</Chip> : <Chip tone="wait">Not yet</Chip>) },
          ]} />
        </>
      )}</Loaded>
    </>
  );
}
