'use client';

import Link from 'next/link';
import { useState } from 'react';
import { ButtonLink, Card, Chip, Details, Fields, Note, PageHead, SearchBox, SelectField, Table, Tabs, Tools } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '@binas/staff-web/core';
import { amount } from '@binas/staff-web/amounts';
import { useCalm, useLoad, usePages } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { fullTime, NewestFirst } from '@binas/staff-web/parts';
import { areas, did, factOf, kinds } from '@binas/staff-web/reports';

export function Reports() {
  const { makes, sees } = useRights();
  return (
    <>
      <PageHead title="Reports" crumb="System">{makes('reports.definition.save') && <ButtonLink look="main" href="/administration/reports/new">New report</ButtonLink>}</PageHead>
      <Tabs label="Reports" items={[
        ...(sees('reports.definition.view') ? [{ name: 'All reports', content: <All /> }] : []),
        ...(sees('reports.run.view') ? [{ name: 'Made and exported', content: <Made /> }] : []),
        { name: 'Rules', content: <Rules /> },
      ]} />
    </>
  );
}

function All() {
  const [search, setSearch] = useState('');
  const [area, setArea] = useState('');
  const list = useLoad('definitions', (signal) => core.GET('/report-definitions', { signal }));
  const words = search.toLowerCase().split(/\s+/);
  return (
    <>
      <Tools><SearchBox label="Report name" value={search} onChange={setSearch} /></Tools>
      <Fields><SelectField label="About" value={area} onChange={(e) => setArea(e.target.value)} options={[{ value: '', name: 'Everything' }, ...Object.entries(areas).map(([value, name]) => ({ value, name }))]} /></Fields>
      <Table label="All reports" rows={list.data?.items.filter((r) => (!area || r.area === area) && words.every((w) => r.name.toLowerCase().includes(w)))} rowKey={(r) => r.id} problem={list.problem?.text} empty="No report fits." columns={[
        { name: 'Report', cell: (r) => <Link href={`/administration/reports/${r.id}`}>{r.name}</Link> },
        { name: 'About', cell: (r) => areas[r.area] },
        { name: 'Kind', cell: (r) => kinds[r.kind] },
        { name: 'Who sees it', cell: (r) => r.roles.map((x) => x.name).join(', ') || 'Every role with reports' },
        { name: 'First page', cell: (r) => (r.on_home ? 'Yes' : 'No') },
        { name: 'Version', right: true, cell: (r) => r.version },
        { name: 'Status', cell: (r) => <Chip tone={r.status === 'active' ? 'good' : 'off'}>{r.status === 'active' ? 'Active' : 'Off'}</Chip> },
      ]} />
    </>
  );
}

function Made() {
  const [search, setSearch] = useState('');
  const [what, setWhat] = useState<Schemas['ReportWhat'] | ''>('');
  const query = { search: useCalm(search) || undefined, what: what || undefined, limit: 20 };
  const key = JSON.stringify(query);
  const pages = usePages(key);
  const list = useLoad(`runs ${key} ${pages.cursor}`, (signal) => core.GET('/report-runs', { params: { query: { ...query, cursor: pages.cursor } }, signal }));
  return (
    <>
      <Tools><SearchBox label="Report name" value={search} onChange={setSearch} /></Tools>
      <Fields><SelectField label="What" value={what} onChange={(e) => setWhat(e.target.value as typeof what)} options={[{ value: '', name: 'Everything' }, ...Object.entries(did).map(([value, name]) => ({ value, name }))]} /></Fields>
      <Table label="Made and exported" rows={list.data?.items} rowKey={(r) => r.id} problem={list.problem?.text} empty="Nobody opened a report yet." columns={[
        { name: 'Report', cell: (r) => r.report },
        { name: 'Number', cell: (r) => `RP-${r.number}` },
        { name: 'Time', cell: (r) => fullTime(r.started_at) },
        { name: 'Person', cell: (r) => r.who },
        { name: 'Choices', cell: (r) => r.choices.map(factOf).join(', ') },
        { name: 'What', cell: (r) => did[r.what] },
        { name: 'Rows', right: true, cell: (r) => (r.problem ? <Chip tone="bad">Failed</Chip> : r.rows === undefined ? '' : amount(String(r.rows))) },
      ]} />
      {list.data && <NewestFirst pages={pages} next={list.data.next} />}
      <Note>Every file holds its number, the name of the person and the time. So a lost file leads back to its maker.</Note>
    </>
  );
}

const Rules = () => (
  <Card title="Rules for every report">
    <Details items={[
      ['Changes', 'A report only reads. It cannot change data.'], ['Time', 'It stops after 2 minutes.'], ['Rows on the screen', 'At most 1,000; the total is of all rows.'], ['Rows in a file', 'At most 20,000. With a second person, at most 200,000.'],
      ['Offices', 'Only those of the role. The system adds them; a query cannot widen them.'], ['New and changed reports', 'Nobody can use them before a second person approves.'], ['Out of the system', 'Only with a role that may take data out.'],
      ['Sent by time', 'Three tries, then the administrators hear it.'], ['Kept', '400 days, for the person it was made for.'],
    ]} />
    <Note>These numbers are part of the program. Reports are sent by time under Back office, Reports.</Note>
  </Card>
);
