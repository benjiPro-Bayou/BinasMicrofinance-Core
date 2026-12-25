'use client';

import Link from 'next/link';
import { useState } from 'react';
import { ButtonLink, Chip, Figures, FindField, PageHead, Pager, SearchBox, SelectField, Table, Tabs, Tools, type Choice } from '@binas/ui-web';
import { money } from '@binas/staff-web/amounts';
import { core } from '@binas/staff-web/core';
import { useCorrecting } from '@binas/staff-web/correcting';
import { findOffices, findStaff, useCalm, useLoad, usePages } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Connections } from './connections';
import { home } from './edit';
import { Limits } from './limits';
import { days, stages, type Stage } from '@binas/staff-web/loans/words';

export function Applications() {
  const { makes, sees } = useRights();
  const back = useCorrecting()?.address;
  const tabs = [
    { name: 'Applications', content: <List /> },
    ...(sees('loans.rule.view') ? [{ name: 'Lending limits', content: <Limits /> }] : []),
    ...(sees('loans.connection.view') ? [{ name: 'Connected clients', content: <Connections /> }] : []),
  ];
  const [open, setOpen] = useState<number>();
  const first = tabs.findIndex((t) => (back?.endsWith('/loan-rules') ? t.name === 'Lending limits' : back?.includes('/connections/') && t.name === 'Connected clients'));
  return (
    <>
      <PageHead title="Loan applications" crumb="Loans">{makes('loans.application.save') && <ButtonLink look="main" href={`${home}/new`}>New application</ButtonLink>}</PageHead>
      {tabs.length > 1 ? <Tabs label="Loan applications" open={open ?? Math.max(0, first)} onOpen={setOpen} items={tabs} /> : tabs[0]!.content}
    </>
  );
}

function List() {
  const [text, setText] = useState('');
  const [below, setBelow] = useState<Choice>();
  const [owner, setOwner] = useState<Choice>();
  const [stage, setStage] = useState<Stage | ''>('');
  const search = useCalm(text);
  const query = { search: search || undefined, below: below?.id, owner: owner?.id, stage: stage || undefined, limit: 25 };
  const key = JSON.stringify(query);
  const pages = usePages(key);
  const list = useLoad(`${key}${pages.cursor}`, (signal) => core.GET('/loan-applications', { params: { query: { ...query, cursor: pages.cursor } }, signal }));
  const sums = useLoad(`stages ${below?.id}`, (signal) => core.GET('/loan-applications/summary', { params: { query: { below: below?.id } }, signal }));
  return (
    <>
      {sums.data && <Figures items={sums.data.stages.map((s) => ({ name: stages[s.stage][0], value: s.count > 1000 ? 'More than 1,000' : String(s.count), note: s.longest ? `Longest ${days(s.longest)}` : undefined }))} />}
      <Tools>
        <SearchBox label="Client or number of the application" value={text} onChange={setText} />
        <SelectField hideLabel label="Stage" value={stage} onChange={(e) => setStage(e.target.value as Stage)} options={[{ value: '', name: 'All that are open' }, ...Object.entries(stages).map(([value, [name]]) => ({ value, name }))]} />
        <FindField hideLabel label="Office" placeholder="All offices" value={below} onChange={setBelow} find={findOffices} />
        <FindField hideLabel label="Who works on it" placeholder="All staff" value={owner} onChange={setOwner} find={findStaff} />
      </Tools>
      <Table label="Loan applications" rows={list.data?.items} rowKey={(a) => a.id} problem={list.problem?.text} empty="No application fits this search." columns={[
        { name: 'Client', cell: (a) => <Link href={`${home}/${a.id}`}>{a.client.name}</Link> },
        { name: 'Number', cell: (a) => <span className="num">{a.number}</span> },
        { name: 'Product', cell: (a) => a.product.name },
        { name: 'Amount', right: true, cell: (a) => <>{money(a)}{a.members > 1 && <><br /><span className="soft">{a.members} loans</span></>}</> },
        { name: 'Stage', cell: (a) => <Chip tone={stages[a.stage][1]}>{stages[a.stage][0]}</Chip> },
        { name: 'In this stage', cell: (a) => days(a.days) },
        { name: 'Waits for', cell: (a) => (a.waits ? `Second person, request ${a.waits.number}` : a.owner.name) },
        { name: 'Office', cell: (a) => a.office.name },
      ]} />
      {list.data && <Pager from={pages.page * 25 + 1} shown={list.data.items.length} count={list.data.count > 1000 ? undefined : list.data.count} thing="applications" onPrevious={pages.previous} onNext={pages.next(list.data.next)} />}
    </>
  );
}
