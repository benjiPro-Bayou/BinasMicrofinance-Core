'use client';

import Link from 'next/link';
import { Note, PageHead } from '@binas/ui-web';
import { Loaded } from '../../../../shared/parts';
import { OneReport, useReports } from '../../../../shared/reports';

export function Report({ id }: { id: string }) {
  const reports = useReports();
  return (
    <Loaded from={reports}>{(list) => {
      const report = list.items.find((r) => r.id === id);
      return (
        <>
          <PageHead title={report?.name ?? 'Report'} crumb={<Link href="/accounting/all-reports">All reports</Link>} />
          {report ? <OneReport report={report} date={list.business_date} currency={list.base_currency} /> : <Note tone="bad">This report does not exist, or it is not for your role.</Note>}
        </>
      );
    }}</Loaded>
  );
}
