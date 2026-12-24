'use client';

import { useState } from 'react';
import { Fields, Note, PageHead, SelectField } from '@binas/ui-web';
import { Loaded } from '@binas/staff-web/parts';
import { OneReport, useReports } from '@binas/staff-web/reports';

export function Choose({ id }: { id?: string }) {
  const reports = useReports();
  const [chosen, setChosen] = useState(id ?? '');
  return (
    <Loaded from={reports}>{(list) => {
      const report = list.items.find((r) => r.id === chosen);
      return (
        <>
          <PageHead title={report?.name ?? 'Report'} crumb="Reports" />
          <div className="no-print">
            <Fields><SelectField label="Report" value={report?.id ?? ''} onChange={(e) => setChosen(e.target.value)} options={[{ value: '', name: 'Choose a report' }, ...list.items.map((r) => ({ value: r.id, name: r.name }))]} /></Fields>
          </div>
          {id && !list.items.some((r) => r.id === id) && !report && <Note tone="bad">This report does not exist, or it is not for your role.</Note>}
          {report && <OneReport key={report.id} report={report} date={list.business_date} currency={list.base_currency} />}
        </>
      );
    }}</Loaded>
  );
}
