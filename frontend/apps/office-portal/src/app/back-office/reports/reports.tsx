'use client';

import { useState } from 'react';
import { PageHead, SearchBox, Tools } from '@binas/ui-web';
import { Loaded } from '@binas/staff-web/parts';
import { ReportList, useReports } from '@binas/staff-web/reports';

export function Reports() {
  const reports = useReports();
  const [search, setSearch] = useState('');
  const words = search.toLowerCase().split(/\s+/);
  return (
    <>
      <PageHead title="Reports" crumb="Reports" />
      <Tools><SearchBox label="Report name" value={search} onChange={setSearch} /></Tools>
      <Loaded from={reports}>{(list) => (
        <ReportList list={list.items.filter((r) => words.every((w) => `${r.name} ${r.description}`.toLowerCase().includes(w)))} href={(r) => `/back-office/one-report?report=${r.id}`} />
      )}</Loaded>
    </>
  );
}
