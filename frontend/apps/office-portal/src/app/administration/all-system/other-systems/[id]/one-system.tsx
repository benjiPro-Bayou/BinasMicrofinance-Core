'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Card, Details, Note, PageHead, Tabs } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '../../../../../core';
import { useLoad } from '../../../../../shared/data';
import { fullDay, fullTime, Loaded } from '../../../../../shared/parts';
import { Warnings } from '../../../../../shared/rights';
import { UserRoles } from '../../../users/[id]/user-roles';
import { home, StateOf } from '../other-systems';
import { SystemForm } from '../system-form';
import { Keys } from './keys';
import { Services } from './services';

export function OneSystem({ id }: { id: string }) {
  const system = useLoad(id, (signal) => core.GET('/systems/{id}', { params: { path: { id } }, signal }));
  return <Loaded from={system}>{(s) => <Known system={s} again={system.again} />}</Loaded>;
}

function Known({ system: s, again }: { system: Schemas['OtherSystemFull']; again: () => void }) {
  const [open, setOpen] = useState(0);
  const [done, setDone] = useState(false);
  const [warnings, setWarnings] = useState<Schemas['Together'][]>();
  const finish = () => { setDone(true); setWarnings(undefined); setOpen(0); again(); };
  return (
    <>
      <PageHead title={s.name} crumb={<Link href={home}>Other systems</Link>}><StateOf state={s.state} /></PageHead>
      {done && <Note tone="good">Saved.</Note>}
      <Warnings of={warnings} />
      <Tabs label="System" open={open} onOpen={setOpen} items={[
        { name: 'System', content: (
          <Card>
            <Details items={[
              ['Purpose', s.purpose], ['Short name', s.username], ['Office', s.office.name], ['Answers for it', s.responsible.name],
              ['Roles', s.roles.map((r) => `${r.role.name}${r.office ? `, ${r.office.name}` : ''}`).join('; ') || 'None yet'],
              ['Comes from', s.networks.join(', ') || 'Everywhere'], ['Requests in one minute', `At most ${s.requests_a_minute}`],
              ['Access', `${fullDay(s.starts_on)} to ${s.ends_on ? fullDay(s.ends_on) : 'no end'}`], ['Last used', s.last_used ? fullTime(s.last_used) : 'Never'],
            ]} />
          </Card>
        ) },
        { name: 'Keys', content: <Keys system={s} again={again} /> },
        { name: 'Roles', content: (
          <>
            <Note>Rights to check, and rights over users and rules for checkers, never count for another system, whatever its role says.</Note>
            <UserRoles key={s.version} user={s} system done={(answer) => { finish(); setWarnings(answer.warnings); }} />
          </>
        ) },
        { name: 'Services', content: <Services system={s} /> },
        { name: 'Edit', content: <SystemForm key={s.version} id={s.id} system={s} done={finish} /> },
      ]} />
    </>
  );
}
