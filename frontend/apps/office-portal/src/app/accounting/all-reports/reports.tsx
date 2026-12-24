'use client';

import { PageHead } from '@binas/ui-web';
import { Loaded } from '@binas/staff-web/parts';
import { ReportList, useReports } from '@binas/staff-web/reports';

export function Reports() {
  const reports = useReports();
  return (
    <>
      <PageHead title="Accounting reports" crumb="Reports" />
      <Loaded from={reports}>{(list) => <ReportList list={list.items.filter((r) => r.area === 'accounting')} href={(r) => `/accounting/all-reports/${r.id}`} />}</Loaded>
    </>
  );
}
