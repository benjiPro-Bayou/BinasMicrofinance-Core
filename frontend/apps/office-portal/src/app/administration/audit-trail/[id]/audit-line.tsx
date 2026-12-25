'use client';

import Link from 'next/link';
import type { ReactNode } from 'react';
import { Card, Chip, Details, PageHead } from '@binas/ui-web';
import { core } from '@binas/staff-web/core';
import { useLoad } from '@binas/staff-web/data';
import { fullTime, Loaded } from '@binas/staff-web/parts';
import { Changes } from '@binas/staff-web/changes';
import { recordName } from '@binas/staff-web/records';
import { kinds } from '../audit-trail';

const reasons: Record<string, string> = {
  installation: 'No, this was the start of the system', server_work: 'No, the server did it', own_account: 'No, it was the own account',
  approvals_not_built: 'No, this was before maker and checker', approval_step: 'No, this is itself a step of maker and checker', stop_first: 'Checked afterwards',
};

export function AuditLine({ id }: { id: string }) {
  const line = useLoad(id, (signal) => core.GET('/audit-trail/{id}', { params: { path: { id } }, signal }));
  return (
    <Loaded from={line}>{({ line: l, values, origin, reason, request_id, approved_by }) => (
      <>
        <PageHead title={l.action_text} crumb={<Link href="/administration/audit-trail">Audit trail</Link>}><Chip tone={kinds[l.kind][1]}>{kinds[l.kind][0]}</Chip></PageHead>
        <Card title="Entry">
          <Details items={[
            ['User', l.by_id ? <Link key="user" href={`/administration/users/${l.by_id}`}>{l.by}</Link> : l.by], ['Time', fullTime(l.at)], ['Record', recordName(l.record, l.action)], ['Name', l.name ?? 'None'],
            ['Office', l.office?.name ?? 'Whole institution'], ['From', origin ?? 'The server'], ...(l.kind === 'change' ? [['Second person', <span key="second">{approved_by?.length ? approved_by.join(', ') : reasons[reason ?? ''] ?? 'Yes'}{request_id && <>, <Link href={`/administration/to-check/${request_id}`}>see the request</Link></>}</span>] as [string, ReactNode]] : []),
          ]} />
        </Card>
        <Card title="What changed"><Changes values={values} empty="This entry has no values." /></Card>
      </>
    )}</Loaded>
  );
}
