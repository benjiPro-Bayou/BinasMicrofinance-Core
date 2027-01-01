'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, Chip, FindField, PageHead, Pager, Pills, SearchBox, Table, Tabs, Tools, type Choice, type Tone } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { findOffices, useCalm, useLoad, usePages } from '@binas/staff-web/data';
import { newId } from '@binas/staff-web/new-id';
import { fullTime } from '@binas/staff-web/parts';
import { CodeWent } from './code-went';
import { UserForm } from './user-form';
import { Can } from '@binas/staff-web/me';

type State = Schemas['UserState'];
const states: Record<State, [string, Tone]> = { active: ['Active', 'good'], new: ['No password yet', 'wait'], locked: ['Locked', 'bad'], disabled: ['Disabled', 'off'] };
export const StateChip = ({ state }: { state: State }) => <Chip tone={states[state][1]}>{states[state][0]}</Chip>;

export function Users({ add }: { add?: boolean }) {
  const [open, setOpen] = useState(add ? 1 : 0);
  const [id, setId] = useState(newId);
  const [sent, setSent] = useState<Schemas['CodeSent']>();
  return (
    <>
      <PageHead title="Users"><Can make="access.user.save"><Button look="main" onClick={() => setOpen(1)}>New user</Button></Can></PageHead>
      {sent && <CodeWent sent={sent} />}
      <Tabs label="Users" open={open} onOpen={setOpen} items={[
        { name: 'Staff', content: <List /> },
        { name: 'New user', content: <UserForm key={id} id={id} done={(answer) => { setSent(answer); setId(newId()); setOpen(0); }} /> },
      ]} />
    </>
  );
}

function List() {
  const [text, setText] = useState('');
  const [below, setBelow] = useState<Choice>();
  const [state, setState] = useState<State | 'all'>('all');
  const search = useCalm(text);
  const query = { search, below: below?.id, state: state === 'all' ? undefined : state, limit: 25 };
  const key = JSON.stringify(query);
  const pages = usePages(key);
  const list = useLoad(`${key}${pages.cursor}`, (signal) => core.GET('/users', { params: { query: { ...query, cursor: pages.cursor } }, signal }));
  return (
    <>
      <Pills label="Status" value={state} onChange={setState} options={[{ value: 'all', name: 'All' }, ...(Object.keys(states) as State[]).map((s) => ({ value: s, name: states[s][0] }))]} />
      <Tools>
        <SearchBox label="Name or username" value={text} onChange={setText} />
        <FindField hideLabel label="Office" placeholder="All offices" value={below} onChange={setBelow} find={findOffices} />
      </Tools>
      <Table label="Users" rows={list.data?.items} rowKey={(u) => u.id} problem={list.problem?.text} empty="Nobody fits this search." columns={[
        { name: 'Name', cell: (u) => <Link href={`/administration/users/${u.id}`}>{u.name}</Link> },
        { name: 'Username', cell: (u) => u.username },
        { name: 'Office', cell: (u) => u.office.name },
        { name: 'Roles', cell: (u) => u.roles.join(', ') || 'None yet' },
        { name: 'Code from', cell: (u) => u.by === 'app' ? 'App' : 'SMS' },
        { name: 'Last sign in', cell: (u) => u.last_sign_in ? fullTime(u.last_sign_in) : 'Never' },
        { name: 'Status', cell: (u) => <StateChip state={u.state} /> },
      ]} />
      {list.data && <Pager from={pages.page * 25 + 1} shown={list.data.items.length} count={list.data.count > 1000 ? undefined : list.data.count} thing="users"
        onPrevious={pages.previous} onNext={pages.next(list.data.next)} />}
    </>
  );
}
