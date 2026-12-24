'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, Chip, PageHead, Table, type Tone } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { core } from '../../../../core';
import { useLoad } from '../../../../shared/data';
import { Can } from '../../../../shared/me';
import { newId } from '../../../../shared/new-id';
import { fullDay, fullTime } from '../../../../shared/parts';
import { SystemForm } from './system-form';

type State = Schemas['SystemState'];
export const home = '/administration/all-system/other-systems';
const states: Record<State, [string, Tone]> = { active: ['Active', 'good'], new: ['No key', 'wait'], disabled: ['Disabled', 'off'] };
export const StateOf = ({ state }: { state: State }) => <Chip tone={states[state][1]}>{states[state][0]}</Chip>;

export function OtherSystems() {
  const [add, setAdd] = useState<string>();
  const list = useLoad('systems', (signal) => core.GET('/systems', { signal }));
  return (
    <>
      <PageHead title="Other systems" crumb="All system"><Can make="access.system.save"><Button look="main" onClick={() => setAdd(newId())}>New system</Button></Can></PageHead>
      <p>Another program, for example for salaries, asks here with its own key. It can do only what its roles allow, and what it asks to change waits for a person.</p>
      {add && <SystemForm key={add} id={add} cancel={() => setAdd(undefined)} done={() => { setAdd(undefined); list.again(); }} />}
      <Table label="Other systems" rows={list.data?.items} rowKey={(s) => s.id} problem={list.problem?.text} empty="No other system yet." columns={[
        { name: 'Name', cell: (s) => <Link href={`${home}/${s.id}`}>{s.name}</Link> },
        { name: 'Purpose', cell: (s) => s.purpose },
        { name: 'Answers for it', cell: (s) => s.responsible.name },
        { name: 'Roles', cell: (s) => s.roles.join(', ') || 'None yet' },
        { name: 'Last used', cell: (s) => (s.last_used ? fullTime(s.last_used) : 'Never') },
        { name: 'Next key ends', cell: (s) => s.key_ends_on && fullDay(s.key_ends_on) },
        { name: 'Status', cell: (s) => <StateOf state={s.state} /> },
      ]} />
    </>
  );
}
