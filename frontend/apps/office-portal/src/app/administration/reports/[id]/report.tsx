'use client';

import Link from 'next/link';
import { Chip, PageHead, Table, Tabs } from '@binas/ui-web';
import { core } from '@binas/staff-web/core';
import { useLoad } from '@binas/staff-web/data';
import { Loaded } from '@binas/staff-web/parts';
import { ReportForm } from '../form';

export function Report({ id }: { id: string }) {
  const report = useLoad(id, (signal) => core.GET('/report-definitions/{id}', { params: { path: { id } }, signal }));
  return (
    <Loaded from={report}>{({ versions, roles }) => {
      const now = versions[0]!;
      return (
        <>
          <PageHead title={now.name} crumb={<Link href="/administration/reports">Reports</Link>} />
          <Tabs label={now.name} items={[
            { name: 'Report', content: <ReportForm key={now.version} id={id} report={now} roles={roles} done={report.again} /> },
            { name: 'Versions', content: (
              <Table label="Versions" rows={versions} rowKey={(v) => String(v.version)} columns={[
                { name: 'Version', cell: (v) => v.version },
                { name: 'Name', cell: (v) => v.name },
                { name: 'Who sees it', cell: (v) => v.roles.map((r) => r.name).join(', ') || 'Every role with reports' },
                { name: 'Status', cell: (v) => <Chip tone={v.status === 'active' ? 'good' : 'off'}>{v.status === 'active' ? 'Active' : 'Off'}</Chip> },
                { name: 'Query', cell: (v) => <details><summary>Show</summary><pre className="query">{v.query}</pre></details> },
              ]} />
            ) },
          ]} />
        </>
      );
    }}</Loaded>
  );
}
