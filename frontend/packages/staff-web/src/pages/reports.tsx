'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Note, PageHead, SearchBox, Tools } from '@binas/ui-web';
import { Loaded } from '../parts';
import { OneReport, ReportList, useReports } from '../reports';

/** The reports of this person. The page of one report is below `at`. */
export function Reports({ at }: { at: string }) {
  const reports = useReports();
  const [search, setSearch] = useState('');
  const words = search.toLowerCase().split(/\s+/);
  return (
    <>
      <PageHead title="Reports" crumb="Reports" />
      <Tools><SearchBox label="Report name" value={search} onChange={setSearch} /></Tools>
      <Loaded from={reports}>{(list) => (
        <ReportList list={list.items.filter((r) => words.every((w) => `${r.name} ${r.description}`.toLowerCase().includes(w)))} href={(r) => `${at}/${r.id}`} />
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
