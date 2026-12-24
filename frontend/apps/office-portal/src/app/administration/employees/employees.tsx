'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, Chip, FindField, PageHead, Pager, Pills, SearchBox, Table, Tabs, Tools, type Choice } from '@binas/ui-web';
import { core } from '@binas/staff-web/core';
import { findOffices, useCalm, useLoad, usePages } from '@binas/staff-web/data';
import { fullDay } from '@binas/staff-web/parts';
import { newId } from '@binas/staff-web/new-id';
import { StaffForm } from './staff-form';
import { Can } from '@binas/staff-web/me';

export function Employees() {
  const [open, setOpen] = useState(0);
  const [id, setId] = useState(newId);
  return (
    <>
      <PageHead title="Employees" crumb="Organization"><Can make="organisation.employee.save"><Button look="main" onClick={() => setOpen(1)}>New employee</Button></Can></PageHead>
      <Tabs label="Employees" open={open} onOpen={setOpen} items={[
        { name: 'All employees', content: <List /> },
        { name: 'New employee', content: <StaffForm key={id} id={id} done={() => { setId(newId()); setOpen(0); }} /> },
      ]} />
    </>
  );
}

function List() {
  const [text, setText] = useState('');
  const [below, setBelow] = useState<Choice>();
  const [status, setStatus] = useState<'active' | 'inactive' | 'all'>('active');
  const search = useCalm(text);
  const query = { search, below: below?.id, status: status === 'all' ? undefined : status, limit: 25 };
  const key = JSON.stringify(query);
  const pages = usePages(key);
  const list = useLoad(`${key}${pages.cursor}`, (signal) => core.GET('/employees', { params: { query: { ...query, cursor: pages.cursor } }, signal }));
  return (
    <>
      <Pills label="Status" value={status} onChange={setStatus} options={[{ value: 'active', name: 'Active' }, { value: 'inactive', name: 'Inactive' }, { value: 'all', name: 'All' }]} />
      <Tools>
        <SearchBox label="Name, code or full mobile number" value={text} onChange={setText} />
        <FindField hideLabel label="Office" placeholder="All offices" value={below} onChange={setBelow} find={findOffices} />
      </Tools>
      <Table label="Employees" rows={list.data?.items} rowKey={(e) => e.id} problem={list.problem?.text} empty="Nobody fits this search." columns={[
        { name: 'Name', cell: (e) => <Link href={`/administration/employees/${e.id}`}>{e.first_name} {e.last_name}</Link> },
        { name: 'Office', cell: (e) => e.office.name },
        { name: 'Loan officer', cell: (e) => e.loan_officer ? 'Yes' : 'No' },
        { name: 'Mobile', cell: (e) => <span className="num">{e.mobile}</span> },
        { name: 'Joined', cell: (e) => fullDay(e.joined_on) },
        { name: 'Status', cell: (e) => e.status === 'active' ? <Chip tone="good">Active</Chip> : <Chip tone="off">Inactive</Chip> },
      ]} />
      {list.data && <Pager from={pages.page * 25 + 1} shown={list.data.items.length} count={list.data.count > 1000 ? undefined : list.data.count} thing="employees"
        onPrevious={pages.previous} onNext={pages.next(list.data.next)} />}
    </>
  );
}
