'use client';

import Link from 'next/link';
import { useState } from 'react';
import { Button, Card, Chip, Details, Fields, Figures, Note, PageHead, SelectField, Table, Tabs, TextField } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { placeOfClient } from '@binas/staff-web/clients/find';
import { useClientForm, type ClientForm } from '@binas/staff-web/clients/form';
import { dayName, statuses } from '@binas/staff-web/clients/words';
import { core } from '@binas/staff-web/core';
import { correctedHere } from '@binas/staff-web/correcting';
import { useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { useRights } from '@binas/staff-web/me';
import { Form, fullDay, Loaded, SentForApproval } from '@binas/staff-web/parts';
import { ExtraFields } from '@binas/staff-web/settings/extra';
import { AccountsOfClient } from '../accounts/list';
import { Actions, useActions } from '../clients/actions';
import { History } from '../clients/history';
import { Notes } from '../clients/notes';
import { plural } from './list';
import { Meetings } from './meetings';
import { ChangeMembers } from './members';

export type Full = Schemas['GroupFull'];
export type Known = { g: Full; form: ClientForm; again: () => void };

export function GroupPage({ id, day }: { id: string; day?: string }) {
  const group = useLoad(id, (signal) => core.GET('/groups/{id}', { params: { path: { id } }, signal }));
  const form = useClientForm(group.data?.group.office.id);
  return <Loaded from={group}>{(g) => <Loaded from={form}>{(f) => <One key={g.version} g={g} form={f} again={group.again} day={day} />}</Loaded>}</Loaded>;
}

/** The tab of a request that was sent back. The end of its address says what it changes. */
function tabOf(action: string, address: string) {
  if (action === 'groups.meeting.save' || address.endsWith('/schedule')) return 'Meetings';
  if (address.endsWith('/roles')) return 'Committee';
  if (action === 'groups.member.change') return 'Members';
  return { 'clients.note.add': 'Notes', 'clients.client.save': 'Extra information' }[action] ?? 'Actions';
}

function One({ day, ...known }: Known & { day?: string }) {
  const { g, form, again } = known;
  const { group, schedule } = g;
  const { sees } = useRights();
  const center = group.kind === 'center';
  const of = { id: group.id, version: g.version, kind: group.kind, status: group.status, office: group.office, staff: group.staff, lists: form.lists };
  const actions = useActions({ of, done: again }, group.status === 'active' ? [['groups.group.save', 'Change the name', <Rename key="name" {...known} />]] : []);
  const tabs = [
    { name: center ? 'Groups' : 'Members', content: <Members {...known} /> },
    ...(center ? [] : [{ name: 'Committee', content: <Committee {...known} /> }]),
    { name: 'Meetings', content: <Meetings {...known} day={day} /> },
    ...(!center && sees('accounts.account.view') ? [{ name: 'Accounts', content: <AccountsOfClient id={group.id} open={group.status === 'active'} /> }] : []),
    { name: 'Notes', content: <Notes id={group.id} /> },
    { name: 'Extra information', content: <ExtraFields of="clients" id={group.id} /> },
    { name: 'History', content: <History id={group.id} periods={g.staff_history} /> },
    ...(actions.length ? [{ name: 'Actions', content: <Actions items={actions} /> }] : []),
  ];
  const [at, setAt] = useState(() => {
    const back = correctedHere();
    return Math.max(0, tabs.findIndex((t) => t.name === (day ? 'Meetings' : back && tabOf(back.action, back.address))));
  });
  const home = `/back-office/${plural[group.kind as 'group'].toLowerCase()}`;
  return (
    <>
      <PageHead title={group.name} crumb={<><Link href={home}>{plural[group.kind as 'group']}</Link> / {group.office.name} / <span className="num">{group.number}</span></>}>
        <Chip tone={statuses[group.status][1]}>{statuses[group.status][0]}</Chip>
      </PageHead>
      <Figures items={[
        ...(center ? [{ name: 'Groups', value: String(group.groups ?? 0) }] : []),
        { name: 'Members', value: String(group.members), note: g.few_members ? 'Too few by the rules' : undefined },
        { name: 'Next meeting', value: group.next_meeting ? dayName(group.next_meeting) : 'Not set', note: group.next_meeting ? `${group.time}${schedule?.place ? `, ${schedule.place}` : ''}` : undefined },
        { name: 'Looked after by', value: group.staff?.name ?? 'Nobody' },
        ...(group.center ? [{ name: 'Center', value: group.center.name, href: placeOfClient({ kind: 'center', id: group.center.id }) }] : []),
      ]} />
      {g.waits && <Note tone="wait"><SentForApproval of={g.waits} /></Note>}
      {g.few_members && <Note tone="wait">This group has fewer than {form.rules.group_least} members. A group loan needs more.</Note>}
      {g.closed_on && <Note tone="wait">Closed on {fullDay(g.closed_on)}. {g.reason}</Note>}
      <Tabs label={center ? 'Center' : 'Group'} open={Math.min(at, tabs.length - 1)} onOpen={setAt} items={tabs} />
    </>
  );
}

function Members({ g, form, again }: Known) {
  const { group, members } = g;
  const center = group.kind === 'center';
  const may = useRights().makes('groups.member.change') && g.may_change;
  return (
    <>
      <Table label={center ? 'Groups' : 'Members'} rows={members} rowKey={(m) => m.id} empty={center ? 'No group belongs to this center yet.' : 'This group has no members yet.'} columns={[
        { name: center ? 'Group' : 'Client', cell: (m) => <Link href={placeOfClient({ kind: center ? 'group' : 'person', id: m.id })}>{m.name}</Link> },
        { name: 'Number', cell: (m) => <span className="num">{m.number}</span> },
        ...(center ? [{ name: 'Members', right: true, cell: (m: Schemas['GroupMember']) => m.members }] : [{ name: 'Role', cell: (m: Schemas['GroupMember']) => m.roles.join(', ') || 'Member' }]),
        { name: 'Since', cell: (m) => fullDay(m.since) },
        { name: 'Status', cell: (m) => <Chip tone={statuses[m.status][1]}>{statuses[m.status][0]}</Chip> },
      ]} />
      <Card title="About"><Details items={[
        ['Registered on', fullDay(g.registered_on)], ['Office', group.office.name], ['Number in another system', g.external_id ?? 'None'],
        ...(center ? [] : [['Center', group.center ? <Link key="center" href={placeOfClient({ kind: 'center', id: group.center.id })}>{group.center.name}</Link> : 'None'] as [string, React.ReactNode]]),
      ]} /></Card>
      {may && <ChangeMembers g={g} rules={form.rules} done={again} />}
    </>
  );
}

function Rename({ g, again }: Known) {
  const right = 'groups.group.save';
  const { id, name, kind, office } = g.group;
  const { f, set } = useForm({ name, external_id: g.external_id ?? '' }, right);
  const saving = useSaving();
  return (
    <Form title="Change the name" right={right} saving={saving} fields={['name', 'external_id']} onSave={async () => {
      const body = { version: g.version, kind: kind as Schemas['GroupKind'], office_id: office.id, name: f.name, external_id: f.external_id.trim() || undefined };
      if (await saving.save({ id, ...body }, (header) => core.PUT('/groups/{id}', { params: { path: { id }, header }, body }))) again();
    }}>
      <Fields>
        <TextField label="Name" required maxLength={100} value={f.name} onChange={(e) => set('name', e.target.value)} problem={saving.at('name')} />
        <TextField label="Number in another system" maxLength={60} value={f.external_id} onChange={(e) => set('external_id', e.target.value)} problem={saving.at('external_id')} />
      </Fields>
    </Form>
  );
}

/** Who leads a group. All roles are sent together. */
function Committee({ g, form, again }: Known) {
  const right = 'groups.member.change';
  const { group: { id }, members } = g;
  const now = members.flatMap((m) => m.roles.map((role) => ({ member_id: m.id, role })));
  const { f: { roles }, set: put } = useForm({ roles: now }, right, '/roles');
  const setRoles = (next: typeof now) => put('roles', next);
  const saving = useSaving(undefined, '/roles');
  const list = form.lists.group_role;
  const set = (n: number, next: Partial<(typeof roles)[number]>) => setRoles(roles.map((r, i) => (i === n ? { ...r, ...next } : r)));
  const problem = (n: number, name: string) => saving.at(`roles.${n}.${name}`);
  const may = useRights().makes(right) && g.may_change;
  if (!may) {
    return <Table label="Committee" rows={now} rowKey={(r) => `${r.member_id} ${r.role}`} empty="Nobody has a role yet." columns={[{ name: 'Role', cell: (r) => r.role }, { name: 'Member', cell: (r) => members.find((m) => m.id === r.member_id)?.name }]} />;
  }
  return (
    <Form title="Committee" right={right} saving={saving} fields={roles.flatMap((_, n) => [`roles.${n}.role`, `roles.${n}.member_id`])} onSave={async () => {
      const body = { version: g.version, roles };
      if (await saving.save({ id, ...body }, (header) => core.PUT('/groups/{id}/roles', { params: { path: { id }, header }, body }))) again();
    }}>
      {!roles.length && <p className="soft">Nobody has a role yet.</p>}
      {roles.map((r, n) => (
        <div className="rows-one" role="group" aria-label={`Role ${n + 1}`} key={n}>
          <Fields>
            {list ? <SelectField label="Role" required value={r.role} onChange={(e) => set(n, { role: e.target.value })} problem={problem(n, 'role')} options={[{ value: '', name: 'Choose' }, ...list.map((value) => ({ value, name: value })), ...(r.role && !list.includes(r.role) ? [{ value: r.role, name: r.role }] : [])]} />
              : <TextField label="Role" required maxLength={60} value={r.role} onChange={(e) => set(n, { role: e.target.value })} problem={problem(n, 'role')} />}
            <SelectField label="Member" required value={r.member_id} onChange={(e) => set(n, { member_id: e.target.value })} problem={problem(n, 'member_id')} options={[{ value: '', name: 'Choose' }, ...members.map((m) => ({ value: m.id, name: m.name }))]} />
          </Fields>
          <div className="row"><Button aria-label={`Remove role ${n + 1}`} onClick={() => setRoles(roles.filter((_, i) => i !== n))}>Remove</Button></div>
        </div>
      ))}
      <div className="row"><Button disabled={roles.length >= 20 || !members.length} onClick={() => setRoles([...roles, { role: '', member_id: '' }])}>Add a role</Button></div>
    </Form>
  );
}
