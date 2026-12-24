'use client';

import Link from 'next/link';
import { Card, Chip, Details, PageHead, Table } from '@binas/ui-web';
import { core } from '../../../../core';
import { useLoad } from '../../../../shared/data';
import { fullTime, Loaded } from '../../../../shared/parts';
import { kinds, recordName } from '../audit-trail';

const reasons: Record<string, string> = {
  installation: 'No, this was the start of the system', server_work: 'No, the server did it', own_account: 'No, it was the own account', approvals_not_built: 'No, maker and checker comes with piece 1H',
};
const fieldName = (field: string) => { const text = field.replaceAll('_', ' ').replaceAll('.', ', '); return text.charAt(0).toUpperCase() + text.slice(1); };

export function AuditLine({ id }: { id: string }) {
  const line = useLoad(id, (signal) => core.GET('/audit-trail/{id}', { params: { path: { id } }, signal }));
  return (
    <Loaded from={line}>{({ line: l, values, origin, reason }) => (
      <>
        <PageHead title={l.action_text} crumb={<Link href="/administration/audit-trail">Audit trail</Link>}><Chip tone={kinds[l.kind][1]}>{kinds[l.kind][0]}</Chip></PageHead>
        <Card title="Entry">
          <Details items={[
            ['User', l.by_id ? <Link key="user" href={`/administration/users/${l.by_id}`}>{l.by}</Link> : l.by], ['Time', fullTime(l.at)], ['Record', recordName(l.record)], ['Name', l.name ?? 'None'],
            ['Office', l.office?.name ?? 'Whole institution'], ['From', origin ?? 'The server'], ...(l.kind === 'change' ? [['Second person', reasons[reason ?? ''] ?? 'Yes'] as [string, string]] : []),
          ]} />
        </Card>
        <Table label="What changed" rows={values} rowKey={(v) => v.field} empty="This entry has no values." columns={[
          { name: 'Field', cell: (v) => fieldName(v.field) },
          { name: 'Before', cell: (v) => v.old ?? 'Nothing' },
          { name: 'After', cell: (v) => v.new ?? 'Nothing' },
        ]} />
      </>
    )}</Loaded>
  );
}
