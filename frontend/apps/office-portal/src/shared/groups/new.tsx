'use client';

import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useState } from 'react';
import { Button, CheckField, Fields, FindField, Note, PageHead, SelectField, Table, TextField, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { clientsOf, findClients, findGroups, officeOf, placeOfClient, staffOf } from '@binas/staff-web/clients/find';
import { useClientForm } from '@binas/staff-web/clients/form';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { findOffices, findStaff, useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { useMe } from '@binas/staff-web/me';
import { newId } from '@binas/staff-web/new-id';
import { Form, Loaded } from '@binas/staff-web/parts';
import { plural } from './list';
import { newSchedule, ScheduleFields, toSchedule } from './schedule';

const right = 'groups.group.save';
type Kind = Schemas['GroupKind'];
type Start = { office?: Choice; staff?: Choice; center?: Choice; members: Choice[]; roles: Record<string, string>; schedule?: Schemas['GroupSchedule'] };

/** An empty form for the own branch, or what was sent back. */
async function begin(kind: Kind, own?: Choice): Promise<Start> {
  const sent = corrected(right)?.content as Schemas['GroupInput'] | undefined;
  if (!sent) {
    // Head office and districts have no groups.
    const { data } = own ? await core.GET('/client-form', { params: { query: { office: own.id } } }) : { data: undefined };
    return { office: data && own, members: [], roles: {} };
  }
  const [office, staff, center, members] = await Promise.all([officeOf(sent.office_id), staffOf(sent.staff_id), clientsOf(sent.center_id ? [sent.center_id] : [], true), clientsOf(sent.members, kind === 'center')]);
  return { office, staff, center: center[0], members, roles: Object.fromEntries((sent.roles ?? []).map((r) => [r.member_id, r.role])), schedule: sent.schedule };
}

export function NewGroup({ kind }: { kind: Kind }) {
  const own = useMe().me?.office;
  const start = useLoad('start', async () => ({ data: await begin(kind, own) }));
  return (
    <>
      <PageHead title={`New ${kind}`} crumb={<Link href={`/back-office/${plural[kind].toLowerCase()}`}>{plural[kind]}</Link>} />
      <Loaded from={start}>{(first) => <Fill kind={kind} first={first} />}</Loaded>
    </>
  );
}

function Fill({ kind, first }: { kind: Kind; first: Start }) {
  const router = useRouter();
  const group = kind === 'group';
  const { f, set } = useForm({ name: '', external_id: '' }, right);
  const [id] = useState(newId);
  const [office, setOffice] = useState(first.office);
  const [staff, setStaff] = useState(first.staff);
  const [center, setCenter] = useState(first.center);
  const [members, setMembers] = useState(first.members);
  const [roles, setRoles] = useState(first.roles);
  const [meets, setMeets] = useState(first.schedule !== undefined);
  const [schedule, setSchedule] = useState(() => newSchedule(first.schedule));
  const { data: form } = useClientForm(office?.id);
  const saving = useSaving();
  const { at, within } = saving;
  const list = form?.lists.group_role;
  return (
    <Form right={right} saving={saving} fields={['name', 'office_id', 'staff_id', 'center_id', 'external_id', 'members', 'members.', ...['starts_on', 'time', 'every', 'place'].map((n) => `schedule.${n}`)]}
      onCancel={() => router.push(`/back-office/${plural[kind].toLowerCase()}`)} onSave={async () => {
        const body = {
          version: 0, kind, name: f.name, external_id: f.external_id.trim() || undefined, office_id: office?.id ?? '', staff_id: staff?.id, center_id: center?.id, members: members.map((m) => m.id),
          roles: Object.entries(roles).filter(([member, role]) => role && members.some((m) => m.id === member)).map(([member_id, role]) => ({ member_id, role })), schedule: meets ? toSchedule(schedule) : undefined,
        };
        if (await saving.save({ id, ...body }, (header) => core.PUT('/groups/{id}', { params: { path: { id }, header }, body }))) router.push(placeOfClient({ kind, id }));
      }}>
      <Fields>
        <TextField label={`Name of the ${kind}`} required maxLength={100} value={f.name} onChange={(e) => set('name', e.target.value)} problem={at('name')} />
        <FindField label="Office" required value={office} onChange={setOffice} find={findOffices} problem={at('office_id')} hint="A branch" />
        <FindField label="Looked after by" value={staff} onChange={setStaff} find={findStaff} problem={at('staff_id')} />
        {group && <FindField label="Center" value={center} onChange={setCenter} find={findGroups('center')} problem={at('center_id')} hint="Empty when the group belongs to none" />}
        <TextField label="Number in another system" maxLength={60} value={f.external_id} onChange={(e) => set('external_id', e.target.value)} problem={at('external_id')} />
      </Fields>
      <h3>{group ? 'Members' : 'Groups'}</h3>
      <Fields>
        <FindField label={group ? 'Add a client' : 'Add a group'} value={undefined} onChange={(c) => c && !members.some((m) => m.id === c.id) && setMembers([...members, c])} find={group ? findClients('person') : findGroups('group', { center: 'none' })} problem={within('members')}
          hint={group && form ? `A group has ${form.rules.group_least} to ${form.rules.group_most} members of the same branch` : 'Of the same branch'} />
      </Fields>
      {members.length > 0 && <Table label={group ? 'Members' : 'Groups'} rows={members} rowKey={(m) => m.id} columns={[
        { name: 'Name', cell: (m) => m.name }, { name: 'Number and office', cell: (m) => m.note },
        ...(group && list ? [{ name: 'Role', cell: (m: Choice) => <SelectField hideLabel label={`Role of ${m.name}`} value={roles[m.id] ?? ''} onChange={(e) => setRoles({ ...roles, [m.id]: e.target.value })} options={[{ value: '', name: 'Member' }, ...list.map((value) => ({ value, name: value }))]} /> }] : []),
        { name: '', cell: (m) => <Button aria-label={`Remove ${m.name}`} onClick={() => setMembers(members.filter((o) => o.id !== m.id))}>Remove</Button> },
      ]} />}
      <h3>Meetings</h3>
      <CheckField label={`The ${kind} has its own meetings`} checked={meets} onChange={(e) => setMeets(e.target.checked)} />
      {meets ? <ScheduleFields value={schedule} onChange={setSchedule} at={(name) => at(`schedule.${name}`)} /> : group && <Note>A group of a center meets when its center does.</Note>}
    </Form>
  );
}
