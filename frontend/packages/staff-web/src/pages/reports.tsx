'use client';

import Link from 'next/link';
import { useState } from 'react';
import { ButtonLink, Note, PageHead, SearchBox, Tabs, Tools } from '@binas/ui-web';
import { useRights } from '../me';
import { Loaded } from '../parts';
import { OneReport, ReportList, useReports } from '../reports';
import { KeptReports, Sendings } from '../reports-kept';

/** The reports of this person, those that were made for them, and those that are sent by time. The page of one report is at `one`. */
export function Reports({ at, tab, one = (id) => `${at}/${id}` }: { at: string; tab?: string; one?: (id: string) => string }) {
  const { sees, makes } = useRights();
  const [open, setOpen] = useState(tab);
  const items = [
    { key: 'reports', name: 'Reports', content: <All one={one} /> },
    { key: 'kept', name: 'Made for me', content: <KeptReports at={at} /> },
    ...(sees('reports.schedule.view') ? [{ key: 'by-time', name: 'Sent by time', content: <Sendings at={at} /> }] : []),
  ];
  return (
    <>
      <PageHead title="Reports" crumb="Reports">{makes('reports.schedule.save') && <ButtonLink href={`${at}/by-time/new`}>Send a report by time</ButtonLink>}</PageHead>
      <Tabs label="Reports" items={items} open={Math.max(0, items.findIndex((t) => t.key === open))} onOpen={(n) => { setOpen(items[n]!.key); history.replaceState(null, '', `?tab=${items[n]!.key}`); }} />
    </>
  );
}

function All({ one }: { one: (id: string) => string }) {
  const reports = useReports();
  const [search, setSearch] = useState('');
  const words = search.toLowerCase().split(/\s+/);
  return (
    <>
      <Tools><SearchBox label="Report name" value={search} onChange={setSearch} /></Tools>
      <Loaded from={reports}>{(list) => (
        <ReportList list={list.items.filter((r) => words.every((w) => `${r.name} ${r.description}`.toLowerCase().includes(w)))} href={(r) => one(r.id)} />
      )}</Loaded>
    </>
  );
}

/** One report on its own page, below the list at `home`. */
export function ReportById({ id, home, name }: { id: string; home: string; name: string }) {
  const reports = useReports();
  return (
    <Loaded from={reports}>{(list) => {
      const report = list.items.find((r) => r.id === id);
      return (
        <>
          <PageHead title={report?.name ?? 'Report'} crumb={<Link href={home}>{name}</Link>} />
          {report ? <OneReport report={report} date={list.business_date} currency={list.base_currency} /> : <Note tone="bad">This report does not exist, or it is not for your role.</Note>}
        </>
      );
    }}</Loaded>
  );
}
