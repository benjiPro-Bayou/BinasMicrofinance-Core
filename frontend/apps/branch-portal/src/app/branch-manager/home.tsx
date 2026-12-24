'use client';

import { ButtonLink, Figures, Note, PageHead } from '@binas/ui-web';
import { core } from '@binas/staff-web/core';
import { useLoad } from '@binas/staff-web/data';
import { useMe, useRights } from '@binas/staff-web/me';
import { ReportTiles } from '@binas/staff-web/reports';
import { waitingFor } from '@binas/staff-web/requests';

const requests = '/branch-manager/to-check';

/** The first page of a branch manager: what waits, and the reports that stand on a first page. The core gives only the own branch. */
export function Home() {
  const { me } = useMe();
  const seesReports = useRights().sees('reports.report.view');
  const { data: n, problem } = useLoad('numbers', (signal) => core.GET('/requests/numbers', { signal }));
  const loading = '…';
  return (
    <>
      <PageHead title="Overview" crumb={me?.office.name}>
        <ButtonLink look="main" href={requests}>To check</ButtonLink>
        {seesReports && <ButtonLink href="/branch-manager/reports">Reports</ButtonLink>}
      </PageHead>
      {problem ? <Note tone="bad">{problem.text}</Note> : (
        <Figures items={[
          { name: 'Waiting for you', value: n ? n.to_check >= 100 ? '100 or more' : String(n.to_check) : loading, note: n?.oldest ? `Oldest: ${waitingFor(n.oldest)}` : 'Made by others', href: requests },
          { name: 'My requests', value: n ? String(n.waiting + n.sent_back) : loading, note: n?.sent_back ? `${n.sent_back} sent back` : 'Waiting or sent back', href: requests },
        ]} />
      )}
      {seesReports && <ReportTiles fits={() => true} />}
    </>
  );
}
