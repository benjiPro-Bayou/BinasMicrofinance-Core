'use client';

import { useState } from 'react';
import { Button, CheckField, Fields, FindField, Note, Pills, TextField, type Choice } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { findClients, findGroups } from '@binas/staff-web/clients/find';
import { core } from '@binas/staff-web/core';
import { corrected } from '@binas/staff-web/correcting';
import { useForm, useLoad, useSaving } from '@binas/staff-web/data';
import { Form, Loaded } from '@binas/staff-web/parts';
import type { Full } from './group';

type What = 'add' | 'remove' | 'move';

type Props = { g: Full; rules: Schemas['ClientRules']; done: () => void };
type Start = { what: What; added: Choice[]; chosen: string[]; to?: Choice };
const right = 'groups.member.change';

/** What was sent before, with the names of the clients and groups. */
async function sentBack(center: boolean): Promise<Start> {
  const back = corrected(right, 'members');
  const sent = back?.content as { add?: string[]; remove?: string[]; members?: string[]; to?: string } | undefined;
  const named = (ids: string[] = [], groups: boolean) => Promise.all(ids.map(async (id): Promise<Choice[]> => {
    const path = { params: { path: { id } } };
    const found = groups ? (await core.GET('/groups/{id}', path)).data?.group : (await core.GET('/clients/{id}', path)).data?.client;
    return found ? [{ id, name: found.name, note: found.number }] : [];
  }));
  const [added, to] = await Promise.all([named(sent?.add, center), named(sent?.to ? [sent.to] : [], true)]);
  return { what: sent?.members ? 'move' : sent?.remove?.length ? 'remove' : 'add', added: added.flat(), chosen: sent?.members ?? sent?.remove ?? [], to: to.flat()[0] };
}

/** Adds members, takes them out or moves them. For a center its groups are the members. */
export function ChangeMembers(props: Props) {
  const start = useLoad('members', async () => ({ data: await sentBack(props.g.group.kind === 'center') }));
  return <Loaded from={start}>{(first) => <Change {...props} first={first} />}</Loaded>;
}

function Change({ g, rules, done, first }: Props & { first: Start }) {
  const { group: { id, kind, name }, members } = g;
  const center = kind === 'center';
  const thing = center ? 'group' : 'member';
  const { f, set } = useForm({ reason: '' }, right, 'members');
  const [what, setWhat] = useState(first.what);
  const [added, setAdded] = useState(first.added);
  const [chosen, setChosen] = useState(() => first.chosen.filter((x) => members.some((m) => m.id === x)));
  const [to, setTo] = useState(first.to);
  const saving = useSaving(undefined, 'members');
  const { at } = saving;
  const save = async () => {
    const path = { id };
    const ok = what === 'move'
      ? await saving.save({ id, what, to, chosen, ...f }, (header) => core.POST('/groups/{id}/moved-members', { params: { path, header }, body: { version: g.version, to: to?.id ?? '', members: chosen, reason: f.reason } }))
      : await saving.save({ id, what, added, chosen, ...f }, (header) => core.POST('/groups/{id}/members', { params: { path, header }, body: what === 'add'
        ? { version: g.version, add: added.map((c) => c.id), remove: [] } : { version: g.version, add: [], remove: chosen, reason: f.reason } }));
    if (ok) done();
  };
  return (
    <Form title={center ? 'Change the groups' : 'Change the members'} right={right} saving={saving} wrong={what === 'add' ? !added.length : !chosen.length} fields={['add', 'remove', 'members', 'to', 'reason']} onSave={() => void save()}>
      <Pills label="What to do" value={what} onChange={(next) => { setWhat(next); setChosen([]); }} options={[
        { value: 'add', name: center ? 'Add groups' : 'Add members' }, ...(members.length ? [{ value: 'remove' as const, name: 'Take out' }, { value: 'move' as const, name: `Move to another ${kind}` }] : []),
      ]} />
      {what === 'add' ? (
        <>
          <Fields><FindField label={center ? 'Add a group' : 'Add a client'} value={undefined} find={center ? findGroups('group', { center: 'none' }) : findClients('person')} problem={at('add')}
            onChange={(c) => c && !added.some((a) => a.id === c.id) && setAdded([...added, c])} hint={center ? 'Of the same branch, and of no other center' : `At most ${rules.group_most} members, all of the same branch`} /></Fields>
          {added.length > 0 && <ul className="file-list">{added.map((c) => <li key={c.id}><span>{c.name}</span><span className="soft">{c.note}</span><Button aria-label={`Do not add ${c.name}`} onClick={() => setAdded(added.filter((a) => a.id !== c.id))}>Remove</Button></li>)}</ul>}
        </>
      ) : (
        <>
          <fieldset className="choose">
            <legend>Which {thing}s</legend>
            <div className="choices">{members.map((m) => <CheckField key={m.id} label={m.name} checked={chosen.includes(m.id)} onChange={(e) => setChosen(e.target.checked ? [...chosen, m.id] : chosen.filter((x) => x !== m.id))} />)}</div>
            {(at('remove') ?? at('members')) && <span className="field-problem" role="alert">{at('remove') ?? at('members')}</span>}
          </fieldset>
          <Fields>
            {what === 'move' && <FindField label={`New ${kind}`} required value={to} onChange={setTo} find={findGroups(center ? 'center' : 'group')} problem={at('to')} />}
            <TextField label="Reason" required maxLength={200} value={f.reason} onChange={(e) => set('reason', e.target.value)} problem={at('reason')} />
          </Fields>
          {what === 'remove' && <Note>They leave {name}, but stay {center ? 'groups' : 'clients'} of the branch.</Note>}
        </>
      )}
    </Form>
  );
}
