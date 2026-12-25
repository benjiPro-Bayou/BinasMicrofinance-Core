'use client';

import Link from 'next/link';
import { useState } from 'react';
import { ButtonLink, Chip, FindField, PageHead, SearchBox, SelectField, Table, Tabs, Tools, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { sum } from '@binas/staff-web/accounts/words';
import { core } from '@binas/staff-web/core';
import { useCorrecting } from '@binas/staff-web/correcting';
import { findOffices, useCalm, useLoad, usePages } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { NewestFirst } from '@binas/staff-web/parts';
import { Dividends } from './dividends';
import { home } from './words';

export const ShareState = ({ of }: { of: Schemas['ShareStatus'] }) => <Chip tone={of === 'active' ? 'good' : 'off'}>{of === 'active' ? 'Active' : 'Closed'}</Chip>;

export function SharesPage() {
  const { makes, sees } = useRights();
  const back = useCorrecting()?.action === 'shares.dividend.declare';
  const [open, setOpen] = useState<number>();
  const tabs = [{ name: 'Share accounts', content: <List /> }, ...(sees('shares.dividend.view') ? [{ name: 'Dividends', content: <Dividends /> }] : [])];
  return (
    <>
      <PageHead title="Shares">{makes('shares.trade.make') && <ButtonLink look="main" href={`${home}/new`}>New share account</ButtonLink>}</PageHead>
      <Tabs label="Shares" open={open ?? (back ? tabs.length - 1 : 0)} onOpen={setOpen} items={tabs} />
    </>
  );
}

function List() {
  const [text, setText] = useState('');
  const [below, setBelow] = useState<Choice>();
  const [status, setStatus] = useState<Schemas['ShareStatus'] | ''>('active');
  const search = useCalm(text);
  const query = { search: search || undefined, below: below?.id, status: status || undefined, limit: 25 };
  const key = JSON.stringify(query);
  const pages = usePages(key);
  const list = useLoad(`${key}${pages.cursor}`, (signal) => core.GET('/share-accounts', { params: { query: { ...query, cursor: pages.cursor } }, signal }));
  return (
    <>
      <Tools>
        <SearchBox label="Client or account number" value={text} onChange={setText} />
        <SelectField hideLabel label="Status" value={status} onChange={(e) => setStatus(e.target.value as Schemas['ShareStatus'])} options={[{ value: 'active', name: 'Active' }, { value: 'closed', name: 'Closed' }, { value: '', name: 'All' }]} />
        <FindField hideLabel label="Office" placeholder="All offices" value={below} onChange={setBelow} find={findOffices} />
      </Tools>
      <Table label="Share accounts" rows={list.data?.items} rowKey={(a) => a.id} problem={list.problem?.text} empty="No share account fits this search." columns={[
        { name: 'Account', cell: (a) => <Link href={`${home}/${a.id}`}><span className="num">{a.number}</span></Link> }, { name: 'Client', cell: (a) => a.client.name }, { name: 'Product', cell: (a) => a.product.name },
        { name: 'Shares', right: true, cell: (a) => a.shares }, { name: 'Price today', right: true, cell: (a) => sum(a.currency, a.price) }, { name: 'Worth today', right: true, cell: (a) => sum(a.currency, a.value) }, { name: 'Office', cell: (a) => a.office.name },
        { name: 'Status', cell: (a) => <ShareState of={a.status} /> },
      ]} />
      {list.data && <NewestFirst pages={pages} next={list.data.next} />}
    </>
  );
}
