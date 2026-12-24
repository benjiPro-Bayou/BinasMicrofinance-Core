'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Card, Chip, Details, Note, PageHead, Table, Tabs } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '../../../../core';
import { useLoad } from '../../../../shared/data';
import { useRights } from '../../../../shared/me';
import { Loaded } from '../../../../shared/parts';
import { reaches, useMatrix, Warnings } from '../../../../shared/rights';
import { StateChip } from '../../users/users';
import { MatrixTable } from '../matrix';
import { RoleForm } from '../role-form';

export function Role({ id }: { id: string }) {
  const matrix = useMatrix();
  const [open, setOpen] = useState(0);
  const [saved, setSaved] = useState<Schemas['RightsSaved']>();
  const { sees } = useRights();
  return (
    <Loaded from={matrix}>{(m) => {
      const r = m.roles.find((x) => x.id === id);
      if (!r) return <Note tone="bad">This role does not exist.</Note>;
      return (
        <>
          <PageHead title={r.name} crumb={<Link href="/administration/roles">Roles</Link>}><Chip tone={r.status === 'active' ? 'good' : 'off'}>{r.status === 'active' ? 'Active' : 'Disabled'}</Chip></PageHead>
          {r.own && <Note>You have this role. You cannot make its limits looser for yourself.</Note>}
          {saved && <Note tone="good">Saved.</Note>}
          <Warnings of={saved?.warnings} />
          <Tabs label="Role" open={open} onOpen={setOpen} items={[
            { name: 'Rights', content: (
              <>
                {r.rights.length === 0 && <Note tone="wait">This role has no rights yet. Choose them here.</Note>}
                <MatrixTable key={m.version} matrix={m} roles={[r]} again={matrix.again} />
              </>
            ) },
            { name: 'Where it applies', content: (
              <Card>
                <Details items={[
                  ['Offices', reaches[r.offices]], ['Hours', r.working_hours ? 'Working hours only' : 'Always'], ['Network', r.known_network ? 'Only from a network of the institution' : 'Every allowed network'],
                  ['Authenticator app', r.needs_app ? 'Needed' : 'The user chooses'], ['Files', r.exports ? 'Can take data out' : 'Cannot take data out'], ['Description', r.description || 'Not described'],
                ]} />
              </Card>
            ) },
            { name: 'Edit', content: <RoleForm key={r.version} id={r.id} role={r} roles={m.roles} done={(answer) => { setSaved(answer); matrix.again(); setOpen(1); }} /> },
            ...(sees('access.user.view') ? [{ name: 'Users', content: <Users role={r.id} /> }] : []),
          ]} />
        </>
      );
    }}</Loaded>
  );
}

function Users({ role }: { role: string }) {
  const list = useLoad(role, (signal) => core.GET('/users', { params: { query: { role, limit: 50 } }, signal }));
  return (
    <>
      <Table label="Users with this role" rows={list.data?.items} rowKey={(u) => u.id} problem={list.problem?.text} empty="Nobody has this role." columns={[
        { name: 'Name', cell: (u) => <Link href={`/administration/users/${u.id}`}>{u.name}</Link> },
        { name: 'Office', cell: (u) => u.office.name },
        { name: 'Status', cell: (u) => <StateChip state={u.state} /> },
      ]} />
      {list.data?.next && <p className="soft">These are the first 50 of {list.data.count > 1000 ? 'more than 1,000' : list.data.count}.</p>}
    </>
  );
}
